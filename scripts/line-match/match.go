package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"terraform-aws-boilerplate/scripts/lib/checksdecl"
	"terraform-aws-boilerplate/scripts/lib/ghactions"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const (
	gateWorkflow     = ".github/workflows/pr-gate.yaml"
	gateWorkflowFile = "pr-gate.yaml"
	workflowsDir     = ".github/workflows"
	evidencePrefix   = "gate-evidence-"
	evidenceFile     = "evidence.json"
	checksFile       = ".github/settings/checks.json"
	resultVersion    = 1
	// maxArtifactBytes は、証拠の artifact の zip の大きさの上限です。証拠は数百バイトで、これを超えるものは読まない。
	maxArtifactBytes = 64 << 10
	// maxEvidenceBytes は、zip の中の evidence.json の、展開した後の大きさの上限です。
	maxEvidenceBytes = 64 << 10
)

// 照合の分類。match だけが、gate の検査を再利用できることを表す。
const (
	catMatch          = "match"
	catLineCreated    = "line-created"
	catDefinition     = "definition-change"
	catDiffTooLarge   = "diff-too-large"
	catNoPR           = "no-pr"
	catHeadMismatch   = "head-mismatch"
	catNoRun          = "no-run"
	catRunAmbiguous   = "run-ambiguous"
	catRunInProgress  = "run-in-progress"
	catRunNotSuccess  = "run-not-success"
	catNoEvidence     = "no-evidence"
	catEvidenceBroken = "evidence-mismatch"
	catBaseMismatch   = "base-mismatch"
	catTreeMismatch   = "tree-mismatch"
	catParentMismatch = "parent-mismatch"
	catChecksMissing  = "checks-incomplete"
	catRunChanged     = "run-changed"
	catRunReread      = "run-reread-failed"
	catAPIError       = "api-error"
)

// nonReusable は、線への push で範囲が変わるので、gate の結果を再利用できない検査です（影の段の固定の一覧。段3 で宣言の
// reuse の印に移す）。secret-scan は、線への push では届く履歴の全体を走査する（ADR-0302 決定6）。
var nonReusable = []string{"secret-scan"}

// definitionPaths は、gate の証拠の発行・検査の選択・照合・判定を決めるファイルと、そのディレクトリです。これに当たる
// 変更の merge は、gate の定義が base と違うので、照合を使わない。
var definitionPaths = []string{
	".github/workflows/",
	".github/actions/",
	".github/settings/checks.json",
	".github/settings/branches.json",
	".github/CODEOWNERS",
	"scripts/ci-gate/",
	"scripts/line-match/",
	"scripts/lib/checksdecl/",
	"scripts/lib/branchdecl/",
	"scripts/lib/ghactions/",
	"scripts/go.mod",
	"scripts/go.sum",
	"Makefile",
	".makefiles/",
}

// Result は、1つの push の照合の結果です。Checks・Children は gate の run の、LineChecks・LineChildren はこの照合を
// 記録した線の検証の run（LineRunID・LineRunAttempt）の、再利用する検査ごとの結果と子 job の結果。Diverge は、両方の
// run に在る検査のうち、成否が食い違うもの。
type Result struct {
	Version          int                 `json:"version"`
	SHA              string              `json:"sha"`
	Ref              string              `json:"ref"`
	Category         string              `json:"category"`
	Detail           string              `json:"detail,omitempty"`
	LineRunID        int64               `json:"line_run_id,omitempty"`
	LineRunAttempt   int                 `json:"line_run_attempt,omitempty"`
	PR               int                 `json:"pr,omitempty"`
	RunID            int64               `json:"run_id,omitempty"`
	RunAttempt       int                 `json:"run_attempt,omitempty"`
	PRBaseSHA        string              `json:"pr_base_sha,omitempty"`
	TreeMatch        *bool               `json:"tree_match,omitempty"`
	ParentMatch      *bool               `json:"parent_match,omitempty"`
	Definition       []string            `json:"definition_paths,omitempty"`
	Checks           map[string]string   `json:"checks,omitempty"`
	Children         map[string][]string `json:"children,omitempty"`
	LineChecks       map[string]string   `json:"line_checks,omitempty"`
	LineChildren     map[string][]string `json:"line_children,omitempty"`
	Diverge          []string            `json:"diverge,omitempty"`
	LineCompareError string              `json:"line_compare_error,omitempty"`
}

// matchInput は、照合の入力です。workflow は、push の commit の木の workflow の定義を読む（子 job の期待の集合を組む）。
// sleep と waitTries は、gate の run が終わるのを待つ間隔と回数。lineRun・lineTry は、この照合を走らせている線の検証の run。
type matchInput struct {
	sha       string
	branch    string
	created   bool
	reuse     []checksdecl.Check
	workflow  func(name string) ([]byte, error)
	sleep     func(time.Duration)
	waitTries int
	lineRun   int64
	lineTry   int
}

const waitInterval = 30 * time.Second

// defaultWaitTries は、gate の run が終わるのを待つ回数です（30 秒ごと、約 5 分。REST の期限 apiBudget の内に収める）。
const defaultWaitTries = 10

func runMatch(args []string, d deps) error {
	fs := flag.NewFlagSet("match", flag.ContinueOnError)
	fs.SetOutput(d.stdout)
	sha := fs.String("sha", "", "線へ push された commit")
	ref := fs.String("ref", "", "push の ref（refs/heads/<線>）")
	created := fs.Bool("created", false, "push が線を作った（github.event.created）")
	out := fs.String("out", "", "結果を書くファイル")
	summary := fs.String("summary", "", "判定の表を追記するファイル（GITHUB_STEP_SUMMARY）")
	if err := fs.Parse(args); err != nil {
		return xerrors.Wrapf(errUsage, "%v", err)
	}
	branch, ok := strings.CutPrefix(*ref, "refs/heads/")
	if !ghactions.FullSHA.MatchString(*sha) || !ok || branch == "" || *out == "" || fs.NArg() > 0 {
		return xerrors.Wrap(errUsage, "match には --sha・--ref（refs/heads/<線>）・--out が要ります")
	}
	raw, err := os.ReadFile(checksFile)
	if err != nil {
		return xerrors.Wrapf(errUsage, "%s: %v", checksFile, err)
	}
	decl, err := checksdecl.Parse(raw)
	if err != nil {
		return err
	}
	a, repo, err := apiOf(d)
	if err != nil {
		return err
	}
	lineRun, _ := strconv.ParseInt(d.getenv("GITHUB_RUN_ID"), 10, 64)
	lineTry, _ := strconv.Atoi(d.getenv("GITHUB_RUN_ATTEMPT"))
	in := matchInput{sha: *sha, branch: branch, created: *created, reuse: reusable(decl),
		workflow: func(name string) ([]byte, error) {
			return os.ReadFile(filepath.Join(workflowsDir, filepath.Base(name)))
		},
		sleep: time.Sleep, waitTries: defaultWaitTries, lineRun: lineRun, lineTry: lineTry}
	r := matchPush(a, repo, in)
	compareLine(a, in, &r)
	body, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return xerrors.Wrapf(errWrite, "%v", err)
	}
	if err := writeFile(*out, append(body, '\n')); err != nil {
		return err
	}
	fmt.Fprintf(d.stdout, "line-match: %s %s（%s）\n", r.Category, r.SHA, r.Detail)
	return appendFile(*summary, summaryOf(r))
}

// reusable は、木だけで決まる検査のうち、gate の結果を再利用できるものを返します。
func reusable(d checksdecl.Decl) []checksdecl.Check {
	tree := d.TreeChecks()
	var out []checksdecl.Check
	for _, c := range d.Checks {
		if slices.Contains(tree, c.Name) && !slices.Contains(nonReusable, c.Name) {
			out = append(out, c)
		}
	}
	return out
}

// matchPush は、push の commit M を照合し、分類を返します。照合が成り立たないことは誤りにせず、分類と理由で返す。
func matchPush(a ghactions.API, repo string, in matchInput) Result {
	r := Result{Version: resultVersion, SHA: in.sha, Ref: "refs/heads/" + in.branch, LineRunID: in.lineRun, LineRunAttempt: in.lineTry}
	fail := func(cat, format string, args ...any) Result {
		r.Category, r.Detail = cat, fmt.Sprintf(format, args...)
		return r
	}
	if in.created {
		return fail(catLineCreated, "線を作った push です")
	}

	m, err := ghactions.CommitOf(a, in.sha)
	if err != nil {
		return fail(catAPIError, "%v", err)
	}
	if len(m.Parents) != 2 {
		return fail(catNoPR, "push の commit %s は merge ではありません（親 %d 件）", in.sha, len(m.Parents))
	}
	parent := m.Parents[0]
	files, err := changedFiles(a, parent, in.sha)
	switch {
	case xerrors.Is(err, errTooLarge):
		return fail(catDiffTooLarge, "%v", err)
	case err != nil:
		return fail(catAPIError, "%v", err)
	}
	if hit := definitionHits(files); len(hit) > 0 {
		r.Definition = hit
		return fail(catDefinition, "gate と照合の定義を変える変更です")
	}

	pr, head, prBase, err := mergedPR(a, in.sha, in.branch)
	if err != nil {
		if xerrors.Is(err, errNotFound) {
			return fail(catNoPR, "%v", err)
		}
		return fail(catAPIError, "%v", err)
	}
	r.PR = pr
	if m.Parents[1] != head {
		return fail(catHeadMismatch, "push の commit の第2親 %s が、Pull Request #%d の head %s と違います", m.Parents[1], pr, head)
	}

	cache := evidenceCache{}
	picked, err := waitGateRun(a, repo, head, pr, in, cache)
	switch {
	case xerrors.Is(err, errNotFound):
		return fail(catNoRun, "%v", err)
	case xerrors.Is(err, errAmbiguous):
		return fail(catRunAmbiguous, "%v", err)
	case err != nil:
		return fail(catAPIError, "%v", err)
	}
	run := picked.run
	r.RunID, r.RunAttempt, r.PRBaseSHA = run.ID, run.RunAttempt, prBase
	switch {
	case run.Status != "completed":
		return fail(catRunInProgress, "run %d の attempt %d が、待つ上限まで終わりませんでした（%s）", run.ID, run.RunAttempt, run.Status)
	case run.Conclusion != "success":
		return fail(catRunNotSuccess, "run %d の attempt %d は %s/%s です", run.ID, run.RunAttempt, run.Status, run.Conclusion)
	case picked.ev == nil && xerrors.Is(picked.evErr, errUnattributed):
		return fail(catEvidenceBroken, "%v", picked.evErr)
	case picked.ev == nil:
		return fail(catNoEvidence, "%v", picked.evErr)
	}
	ev := *picked.ev
	if why := evidenceMismatch(ev, repo, run, pr, head, in.branch); why != "" {
		return fail(catEvidenceBroken, "%s", why)
	}
	if prBase != ev.BaseSHA {
		return fail(catBaseMismatch, "Pull Request #%d の base %q と、証拠の base %s が違います", pr, prBase, ev.BaseSHA)
	}
	checked, err := ghactions.CommitOf(a, ev.CheckedSHA)
	if err != nil {
		return fail(catNoEvidence, "検査した commit を読めません: %v", err)
	}
	if len(checked.Parents) != 2 || checked.Parents[1] != head || checked.Parents[0] != ev.Parent || checked.Tree != ev.CheckedTree {
		return fail(catEvidenceBroken, "検査した commit %s の木と親が、証拠と合いません", ev.CheckedSHA)
	}
	checkedParent, err := ghactions.CommitOf(a, ev.Parent)
	if err != nil {
		return fail(catNoEvidence, "検査した commit の第1親を読めません: %v", err)
	}
	if checkedParent.Tree != ev.ParentTree {
		return fail(catEvidenceBroken, "検査した commit の第1親 %s の木が、証拠と合いません", ev.Parent)
	}

	p, err := ghactions.CommitOf(a, parent)
	if err != nil {
		return fail(catAPIError, "%v", err)
	}
	tm, pm := m.Tree == ev.CheckedTree, p.Tree == ev.ParentTree
	r.TreeMatch, r.ParentMatch = &tm, &pm

	jobs, err := runJobs(a, run.ID, run.RunAttempt)
	if err != nil {
		return fail(catAPIError, "%v", err)
	}
	r.Checks, r.Children = map[string]string{}, map[string][]string{}
	for _, c := range in.reuse {
		want, err := expectedChildren(in.workflow, c)
		if err != nil {
			return fail(catAPIError, "%v", err)
		}
		r.Checks[c.Name], r.Children[c.Name] = judgeChildren(checksdecl.CallerJob(c.Name), want, jobs, run.RunAttempt)
	}

	again, err := pickGateRun(a, repo, head, pr, in.branch, cache)
	switch {
	case err != nil:
		return fail(catRunReread, "照合の最後に run を選び直せません: %v", err)
	case again.run.ID != run.ID || again.run.RunAttempt != run.RunAttempt:
		return fail(catRunChanged, "照合の間に、最新の run か attempt が %d・%d から %d・%d に変わりました", run.ID, run.RunAttempt, again.run.ID, again.run.RunAttempt)
	case again.ev == nil:
		return fail(catRunReread, "照合の最後に選び直した run %d の証拠を読めません: %v", again.run.ID, again.evErr)
	}

	switch {
	case !tm:
		return fail(catTreeMismatch, "検査した木 %s と push の木 %s が違います", ev.CheckedTree, m.Tree)
	case !pm:
		return fail(catParentMismatch, "検査した第1親の木 %s と push の第1親の木 %s が違います", ev.ParentTree, p.Tree)
	}
	for _, c := range in.reuse {
		if r.Checks[c.Name] != "success" {
			return fail(catChecksMissing, "再利用する検査 %s が gate の run で揃って success ではありません（%s）", c.Name, r.Checks[c.Name])
		}
	}
	r.Category = catMatch
	return r
}

// lineWorkflow は、線の検証の workflow のファイルの名前です。
const lineWorkflow = "line-verify.yaml"

// compareLine は、gate の run の子 job の結果を読めた照合について、線の検証の run（この照合を走らせている run）の同じ
// 検査の子 job の結果を読み、成否の食い違いを記録します。線の検証の workflow が呼び出しの job を持たない検査は
// not-called で、比べない。呼び出しを持つのに子 job が1つも無い検査は absent で、gate の側の成否と比べる。線の検証の
// run の中では、線の検査が終わった後に走る（影の段）。読めなければ理由を残し、分類は変えない。
func compareLine(a ghactions.API, in matchInput, r *Result) {
	if r.Children == nil || in.lineRun < 1 || in.lineTry < 1 {
		return
	}
	called, err := workflowJobIDs(in.workflow, lineWorkflow)
	if err != nil {
		r.LineCompareError = err.Error()
		return
	}
	jobs, err := runJobs(a, in.lineRun, in.lineTry)
	if err != nil {
		r.LineCompareError = err.Error()
		return
	}
	r.LineChecks, r.LineChildren = map[string]string{}, map[string][]string{}
	for _, c := range in.reuse {
		caller := checksdecl.CallerJob(c.Name)
		if !called[caller] {
			r.LineChecks[c.Name] = "not-called"
			continue
		}
		want, err := expectedChildren(in.workflow, c)
		if err != nil {
			r.LineCompareError = err.Error()
			return
		}
		status, seen := judgeChildren(caller, want, jobs, in.lineTry)
		if len(seen) == 0 {
			status = "absent"
		}
		r.LineChecks[c.Name], r.LineChildren[c.Name] = status, seen
		if (status == "success") != (r.Checks[c.Name] == "success") {
			r.Diverge = append(r.Diverge, c.Name)
		}
	}
}

// workflowJobIDs は、workflow の job の id の集合を返します。読めない、job が0件は誤り。
func workflowJobIDs(read func(string) ([]byte, error), name string) (map[string]bool, error) {
	raw, err := read(name)
	if err != nil {
		return nil, xerrors.Wrapf(errUsage, "workflow %s: %v", name, err)
	}
	var wf struct {
		Jobs map[string]any `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(raw, &wf); err != nil || len(wf.Jobs) == 0 {
		return nil, xerrors.Wrapf(errUsage, "workflow %s の job を読めません: %v", name, err)
	}
	ids := map[string]bool{}
	for id := range wf.Jobs {
		ids[id] = true
	}
	return ids, nil
}

// waitGateRun は、選んだ gate の run の最新の attempt が終わるまで、間隔を置いて選び直します。1つに絞れなくなったこと
// （errAmbiguous）は初回と同じく誤りとして返す。上限の回数で終わらないか、ほかの理由で選び直せなければ、最後に選べた
// run を返す（呼び手が未完了として分類する）。
func waitGateRun(a ghactions.API, repo, head string, pr int, in matchInput, cache evidenceCache) (pickedRun, error) {
	p, err := pickGateRun(a, repo, head, pr, in.branch, cache)
	if err != nil {
		return p, err
	}
	for i := 0; p.run.Status != "completed" && i < in.waitTries; i++ {
		in.sleep(waitInterval)
		next, ok, err := rereadRun(a, repo, head, pr, in.branch, cache)
		if err != nil {
			return pickedRun{}, err
		}
		if !ok {
			break
		}
		p = next
	}
	return p, nil
}

// rereadRun は、待つ間の選び直しです。1つに絞れなくなったこと（errAmbiguous）だけを誤りとして返す。ほかの理由で選べ
// なければ ok が false で、呼び手は最後に選べた run を使う。
func rereadRun(a ghactions.API, repo, head string, pr int, branch string, cache evidenceCache) (pickedRun, bool, error) {
	p, err := pickGateRun(a, repo, head, pr, branch, cache)
	if xerrors.Is(err, errAmbiguous) {
		return pickedRun{}, false, err
	}
	return p, err == nil, nil
}

// definitionHits は、files のうち definitionPaths に当たるものを返します。
func definitionHits(files []string) []string {
	var out []string
	for _, f := range files {
		for _, p := range definitionPaths {
			if f == p || (strings.HasSuffix(p, "/") && strings.HasPrefix(f, p)) {
				out = append(out, f)
				break
			}
		}
	}
	sort.Strings(out)
	return slices.Compact(out)
}

var (
	errNotFound  = xerrors.New("照合の相手が見つかりません")
	errAmbiguous = xerrors.New("照合の相手が1つに決まりません")
	errTooLarge  = xerrors.New("差分が大きく、変更の path を読み切れません")
	// errUnattributed は、run の証拠を読めたが、どの run・Pull Request・線のものかが決まらないことです。
	errUnattributed = xerrors.New("証拠の帰属が決まりません")
)

// compareFileLimit は、compare の REST が返す files の上限です。これに届いた差分は、読み切れたと数えない。
const compareFileLimit = 300

// changedFiles は、base から head への差分の path を、compare の REST から読みます。改名は前と後の両方の path を返す。
// files が上限に届けば errTooLarge。
func changedFiles(a ghactions.API, baseSHA, headSHA string) ([]string, error) {
	var c struct {
		Files *[]struct {
			Filename         string `json:"filename"`
			PreviousFilename string `json:"previous_filename"`
		} `json:"files"`
	}
	if err := a.One("/compare/"+url.PathEscape(baseSHA)+"..."+url.PathEscape(headSHA), &c); err != nil {
		return nil, err
	}
	if c.Files == nil {
		return nil, xerrors.Wrapf(ghactions.ErrAPI, "%s...%s の差分を読めません", baseSHA, headSHA)
	}
	if len(*c.Files) >= compareFileLimit {
		return nil, xerrors.Wrapf(errTooLarge, "%s...%s の変更が %d 件です", baseSHA, headSHA, len(*c.Files))
	}
	var out []string
	for _, f := range *c.Files {
		if f.Filename == "" {
			return nil, xerrors.Wrapf(ghactions.ErrAPI, "%s...%s の差分の path が空です", baseSHA, headSHA)
		}
		out = append(out, f.Filename)
		if f.PreviousFilename != "" {
			out = append(out, f.PreviousFilename)
		}
	}
	return out, nil
}

// listAll は、rel の一覧を、すべての頁を読んで返します。field が空なら頁は配列、そうでなければ total_count と field の
// 配列を持つ。次は読み切れない応答として失敗にする: 形が違う、頁の間で total_count が変わる、同じ id が2回現れる、id が
// 無い、件数が total_count と合わない、次の頁の URL が同じ一覧の問いでない（このリポジトリの REST か、同じ id の
// /repositories/<id> の、同じ path で、page の外の問いが同じ）・既に読んだ URL である・行の無い頁や件数に達した後に次の
// 頁がある。
func listAll[T any](a ghactions.API, rel string, q url.Values, field string, id func(T) int64) ([]T, error) {
	q.Set("per_page", "100")
	first := q.Encode()
	prefix := a.Base + rel + "?"
	idPrefix := ""
	var all []T
	seen, visited := map[int64]bool{}, map[string]bool{}
	total := -1
	page := 1
	for u := prefix + first; u != ""; page++ {
		if idPrefix == "" && a.Root != "" && strings.HasPrefix(u, a.Root+"/repositories/") {
			b, err := a.IDBase()
			if err != nil {
				return nil, err
			}
			idPrefix = b + rel + "?"
		}
		same := sameList(u, prefix, first, page) || (idPrefix != "" && sameList(u, idPrefix, first, page))
		if visited[u] || !same {
			return nil, xerrors.Wrapf(ghactions.ErrAPI, "%s の次の頁の URL を使えません: %s", rel, u)
		}
		visited[u] = true
		items, n, next, err := listPage[T](a, u, field)
		if err != nil {
			return nil, err
		}
		if n >= 0 {
			if total >= 0 && n != total {
				return nil, xerrors.Wrapf(ghactions.ErrAPI, "%s の total_count が頁の間で変わります", rel)
			}
			total = n
		}
		for _, it := range items {
			k := id(it)
			if k < 1 || seen[k] {
				return nil, xerrors.Wrapf(ghactions.ErrAPI, "%s の行 %d の id が欠けているか重なっています", rel, k)
			}
			seen[k] = true
			all = append(all, it)
		}
		if next != "" && (len(items) == 0 || (total >= 0 && len(all) >= total)) {
			return nil, xerrors.Wrapf(ghactions.ErrAPI, "%s が、読み切った後か行の無い頁で次の頁を示します", rel)
		}
		u = next
	}
	if total >= 0 && total != len(all) {
		return nil, xerrors.Wrapf(ghactions.ErrAPI, "%s を読み切れません（%d 件のうち %d 件）", rel, total, len(all))
	}
	return all, nil
}

// listPage は、一覧の1頁を読みます。n は total_count（field が空なら -1）。
func listPage[T any](a ghactions.API, u, field string) ([]T, int, string, error) {
	var items []T
	if field == "" {
		next, err := a.Page(u, &items)
		return items, -1, next, err
	}
	var p map[string]json.RawMessage
	next, err := a.Page(u, &p)
	if err != nil {
		return nil, 0, "", err
	}
	tc, ok1 := p["total_count"]
	rows, ok2 := p[field]
	var n *int
	if !ok1 || !ok2 || json.Unmarshal(tc, &n) != nil || n == nil || *n < 0 || json.Unmarshal(rows, &items) != nil || items == nil {
		return nil, 0, "", xerrors.Wrapf(ghactions.ErrAPI, "%s: 一覧の形が違います", u)
	}
	return items, *n, next, nil
}

// sameList は、u が prefix の一覧の URL で、頁の番号（page）を除く問いが first と同じで、頁の番号が page（1頁目は
// 番号を持たない）かを返します。頁を飛ばす次の頁の URL を受けない。
func sameList(u, prefix, first string, page int) bool {
	if !strings.HasPrefix(u, prefix) || strings.Contains(u, "#") {
		return false
	}
	parsed, err := url.Parse(u)
	if err != nil {
		return false
	}
	q, err := url.ParseQuery(parsed.RawQuery)
	if err != nil {
		return false
	}
	nums := q["page"]
	switch {
	case page == 1 && len(nums) != 0:
		return false
	case page > 1 && (len(nums) != 1 || nums[0] != strconv.Itoa(page)):
		return false
	}
	q.Del("page")
	return q.Encode() == first
}

// mergedPR は、M を merge した、この線を base とする Pull Request の番号と、merge の後に取得した Pull Request の head と
// base の sha を返します。全頁を読む。
func mergedPR(a ghactions.API, sha, branch string) (int, string, string, error) {
	type pull struct {
		Number         int     `json:"number"`
		MergedAt       *string `json:"merged_at"`
		MergeCommitSHA string  `json:"merge_commit_sha"`
		Base           struct {
			Ref string `json:"ref"`
			SHA string `json:"sha"`
		} `json:"base"`
		Head struct {
			SHA string `json:"sha"`
		} `json:"head"`
	}
	all, err := listAll(a, "/commits/"+url.PathEscape(sha)+"/pulls", url.Values{}, "", func(p pull) int64 { return int64(p.Number) })
	if err != nil {
		return 0, "", "", err
	}
	var hits []int
	var head, base string
	for _, p := range all {
		if p.MergedAt != nil && p.MergeCommitSHA == sha && p.Base.Ref == branch {
			hits = append(hits, p.Number)
			head, base = p.Head.SHA, p.Base.SHA
		}
	}
	switch {
	case len(hits) == 0:
		return 0, "", "", xerrors.Wrapf(errNotFound, "%s を %s へ merge した Pull Request がありません", sha, branch)
	case len(hits) > 1:
		return 0, "", "", xerrors.Wrapf(ghactions.ErrAPI, "%s を merge した Pull Request が %d 件あります", sha, len(hits))
	case !ghactions.FullSHA.MatchString(head) || !ghactions.FullSHA.MatchString(base):
		return 0, "", "", xerrors.Wrapf(ghactions.ErrAPI, "Pull Request #%d の head か base を読めません", hits[0])
	}
	return hits[0], head, base, nil
}

// gateRun は、gate の workflow の run の、照合に使う欄です。run の pull_requests は読まない: Pull Request の head の
// ブランチが merge で消えると、GitHub はその run の pull_requests を空にする。Pull Request と線との結び付きは、run が置いた
// 証拠（PR・base_ref）で照らす。
type gateRun struct {
	ID         int64  `json:"id"`
	RunAttempt int    `json:"run_attempt"`
	HeadSHA    string `json:"head_sha"`
	Event      string `json:"event"`
	Path       string `json:"path"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	CreatedAt  string `json:"created_at"`
}

// pickedRun は、選んだ gate の run と、その最新の attempt の証拠です。証拠を読めなかったときは ev が nil で、evErr が理由。
type pickedRun struct {
	run   gateRun
	ev    *Evidence
	evErr error
}

// pickGateRun は、head の gate の run から、Pull Request pr とこの線の検査をした run を1つ選びます。
//   - 一覧は listAll の検証を通し、作られた時刻を読めない run は誤り
//   - success で終わった run は証拠を読み、PR と base_ref が合えば候補、違えば別の Pull Request の run として外す
//   - 証拠の無い run（未完了・失敗・証拠の欠け）は、どの Pull Request の run か分からないので候補に残す
//   - 候補のうち作られた時刻の最後のものを選ぶ。最後が2つ以上あるか、最後が証拠の無い run で、同じ head に別の
//     Pull Request の run があれば、1つに絞れないので errAmbiguous（判定不能（複数））
//   - 候補が無ければ errNotFound
func pickGateRun(a ghactions.API, repo, head string, pr int, branch string, cache evidenceCache) (pickedRun, error) {
	q := url.Values{"event": {"pull_request"}, "head_sha": {head}}
	runs, err := listAll(a, "/actions/workflows/"+gateWorkflowFile+"/runs", q, "workflow_runs", func(r gateRun) int64 { return r.ID })
	if err != nil {
		return pickedRun{}, err
	}
	var cands []pickedRun
	others := 0
	for _, r := range runs {
		if r.Path != gateWorkflow || r.Event != "pull_request" || r.HeadSHA != head || r.RunAttempt < 1 {
			continue
		}
		if _, err := time.Parse(time.RFC3339, r.CreatedAt); err != nil {
			return pickedRun{}, xerrors.Wrapf(ghactions.ErrAPI, "run %d の作られた時刻 %q を読めません", r.ID, r.CreatedAt)
		}
		p := pickedRun{run: r}
		if r.Status == "completed" && r.Conclusion == "success" {
			ev, err := cache.read(a, r)
			switch {
			case xerrors.Is(err, errNotFound):
				p.evErr = err
			case err != nil:
				return pickedRun{}, err
			case !attributable(ev, r, head):
				p.evErr = xerrors.Wrapf(errUnattributed, "run %d の証拠の帰属（版・run・attempt・head・PR・線・リポジトリ）が決まりません", r.ID)
			case ev.PR != pr || ev.BaseRef != branch || ev.Repository != repo:
				others++
				continue
			default:
				p.ev = &ev
			}
		} else {
			p.evErr = xerrors.Wrapf(errNotFound, "run %d の attempt %d は %s/%s で、証拠を読まない", r.ID, r.RunAttempt, r.Status, r.Conclusion)
		}
		cands = append(cands, p)
	}
	if len(cands) == 0 {
		return pickedRun{}, xerrors.Wrapf(errNotFound, "head %s の Pull Request #%d の gate の run がありません（別の Pull Request の run %d 件）", head, pr, others)
	}
	sort.SliceStable(cands, func(i, j int) bool { return created(cands[i].run).After(created(cands[j].run)) })
	switch {
	case len(cands) > 1 && created(cands[0].run).Equal(created(cands[1].run)):
		return pickedRun{}, xerrors.Wrapf(errAmbiguous, "最後に作られた gate の run が %d と %d の2つあります", cands[0].run.ID, cands[1].run.ID)
	case cands[0].ev == nil && others > 0:
		return pickedRun{}, xerrors.Wrapf(errAmbiguous, "最後の gate の run %d は証拠が無く、同じ head に別の Pull Request の run が %d 件あるので、どの Pull Request の run か決まりません", cands[0].run.ID, others)
	}
	return cands[0], nil
}

// attributable は、証拠が、読んだ run・attempt・head のものとして読め、帰属の欄（PR・線・リポジトリ）を持つかを返します。
// 帰属が決まらない証拠の run を別の Pull Request の run として外すと、古い success へ戻り得るので、候補に残すために使う。
func attributable(e Evidence, r gateRun, head string) bool {
	return e.Version == evidenceVersion && e.RunID == r.ID && e.RunAttempt == r.RunAttempt && e.HeadSHA == head &&
		e.PR > 0 && validBranch(e.BaseRef) && repoShape.MatchString(e.Repository)
}

// validBranch は、name がブランチの名前として成り立つかを返します。文字は英数字と `._-`、要素の区切りは `/` に限り、
// そのうえで git check-ref-format の規則（`..` を持たない、要素が `.` で始まらず `.lock` で終わらない、`.` で終わらない）
// を照らす。
func validBranch(name string) bool {
	if !branchName.MatchString(name) || strings.Contains(name, "..") || strings.HasSuffix(name, ".") {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}

var (
	// branchName は、証拠の base_ref として受けるブランチの名前の文字と区切りです（残りの規則は validBranch が照らす）。
	branchName = regexp.MustCompile(`^[A-Za-z0-9._-]+(/[A-Za-z0-9._-]+)*$`)
	// repoShape は、証拠の repository として受ける owner/repo の形です。
	repoShape = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
)

// evidenceCache は、1回の照合の中で読めた証拠を run と attempt ごとに持ちます。待つ間と最後の選び直しで読み直さない。
// 「無い」と分かった結果と API の誤りは持たない（待つ間に artifact が置かれることがある）。
type evidenceCache map[string]evidenceRead

type evidenceRead struct {
	ev  Evidence
	err error
}

// read は、run の最新の attempt の証拠を、持っていなければ読み、持っていればそれを返します。
func (c evidenceCache) read(a ghactions.API, r gateRun) (Evidence, error) {
	k := fmt.Sprintf("%d/%d", r.ID, r.RunAttempt)
	if got, ok := c[k]; ok {
		return got.ev, got.err
	}
	ev, err := evidenceOf(a, r)
	if err == nil {
		c[k] = evidenceRead{ev: ev}
	}
	return ev, err
}

// created は、run の作られた時刻です（pickGateRun が読める形を確かめた後に使う）。
func created(r gateRun) time.Time {
	t, _ := time.Parse(time.RFC3339, r.CreatedAt)
	return t
}

// evidenceOf は、run の attempt の証拠の artifact を読みます。名前は gate-evidence-<attempt> で、全頁を読んでちょうど1つ、
// 期限切れでなく、大きさが上限の内であることを求める。zip は上限を超えて受け取らない。
func evidenceOf(a ghactions.API, run gateRun) (Evidence, error) {
	name := evidencePrefix + strconv.Itoa(run.RunAttempt)
	type artifact struct {
		ID          int64  `json:"id"`
		Name        string `json:"name"`
		Expired     bool   `json:"expired"`
		SizeInBytes int64  `json:"size_in_bytes"`
	}
	all, err := listAll(a, fmt.Sprintf("/actions/runs/%d/artifacts", run.ID), url.Values{"name": {name}}, "artifacts",
		func(x artifact) int64 { return x.ID })
	if err != nil {
		return Evidence{}, err
	}
	var hits []artifact
	for _, x := range all {
		if x.Name == name && !x.Expired {
			hits = append(hits, x)
		}
	}
	if len(hits) != 1 {
		return Evidence{}, xerrors.Wrapf(errNotFound, "run %d に有効な %s が %d 件あります", run.ID, name, len(hits))
	}
	if hits[0].SizeInBytes <= 0 || hits[0].SizeInBytes > maxArtifactBytes {
		return Evidence{}, xerrors.Wrapf(errNotFound, "%s の大きさ %d バイトは、上限 %d の外です", name, hits[0].SizeInBytes, maxArtifactBytes)
	}
	if h, ok := a.G.(ghactions.HTTPGetter); ok {
		h.MaxBody = maxArtifactBytes
		a.G = h
	}
	raw, err := a.Raw(fmt.Sprintf("/actions/artifacts/%d/zip", hits[0].ID))
	if err != nil {
		return Evidence{}, err
	}
	if len(raw) > maxArtifactBytes {
		return Evidence{}, xerrors.Wrapf(errNotFound, "%s の zip が上限 %d バイトを超えます", name, maxArtifactBytes)
	}
	return parseEvidenceZip(raw)
}

// parseEvidenceZip は、artifact の zip から evidence.json だけを読みます。ほかのファイルを持つ、無い、展開した大きさが
// 上限を超える、JSON の値の後ろに続きがある、読めないは誤り。
func parseEvidenceZip(raw []byte) (Evidence, error) {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return Evidence{}, xerrors.Wrapf(errNotFound, "証拠の zip を読めません: %v", err)
	}
	if len(zr.File) != 1 || path.Clean(zr.File[0].Name) != evidenceFile {
		return Evidence{}, xerrors.Wrapf(errNotFound, "証拠の zip は %s だけを持ちます（%d 件）", evidenceFile, len(zr.File))
	}
	if zr.File[0].UncompressedSize64 > maxEvidenceBytes {
		return Evidence{}, xerrors.Wrapf(errNotFound, "%s の大きさが上限 %d バイトを超えます", evidenceFile, maxEvidenceBytes)
	}
	f, err := zr.File[0].Open()
	if err != nil {
		return Evidence{}, xerrors.Wrapf(errNotFound, "%v", err)
	}
	defer func() { _ = f.Close() }()
	body, err := io.ReadAll(io.LimitReader(f, maxEvidenceBytes+1))
	if err != nil {
		return Evidence{}, xerrors.Wrapf(errNotFound, "%v", err)
	}
	if len(body) > maxEvidenceBytes {
		return Evidence{}, xerrors.Wrapf(errNotFound, "%s の大きさが上限 %d バイトを超えます", evidenceFile, maxEvidenceBytes)
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	var e Evidence
	if err := dec.Decode(&e); err != nil {
		return Evidence{}, xerrors.Wrapf(errNotFound, "証拠を読めません: %v", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return Evidence{}, xerrors.Wrapf(errNotFound, "証拠の JSON の値の後ろに続きがあります")
	}
	return e, nil
}

// evidenceMismatch は、証拠が、照合の相手（リポジトリ・run・attempt・Pull Request・head・線）と合わないか、検査の時点の
// base（BaseSHA）と検査した commit の第1親が違えば、理由を返します。
func evidenceMismatch(e Evidence, repo string, run gateRun, pr int, head, branch string) string {
	switch {
	case e.Version != evidenceVersion:
		return fmt.Sprintf("証拠の版 %d を読めません", e.Version)
	case e.Repository != repo:
		return fmt.Sprintf("証拠のリポジトリ %q が違います", e.Repository)
	case e.RunID != run.ID || e.RunAttempt != run.RunAttempt:
		return fmt.Sprintf("証拠の run %d・attempt %d が、照合の相手 %d・%d と違います", e.RunID, e.RunAttempt, run.ID, run.RunAttempt)
	case e.PR != pr || e.HeadSHA != head || e.BaseRef != branch:
		return fmt.Sprintf("証拠の Pull Request #%d・head %s・base %s が、照合の相手と違います", e.PR, e.HeadSHA, e.BaseRef)
	}
	for _, s := range []string{e.CheckedSHA, e.CheckedTree, e.Parent, e.ParentTree, e.BaseSHA} {
		if !ghactions.FullSHA.MatchString(s) {
			return fmt.Sprintf("証拠の OID %q を読めません", s)
		}
	}
	if e.BaseSHA != e.Parent {
		return fmt.Sprintf("証拠の base %s と、検査した commit の第1親 %s が違います", e.BaseSHA, e.Parent)
	}
	return ""
}

// job は、run の attempt の job の一覧の1行です。
type job struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	RunAttempt int    `json:"run_attempt"`
}

// runJobs は、run の attempt の job を、listAll の検証を通して全頁読みます。
func runJobs(a ghactions.API, id int64, attempt int) ([]job, error) {
	return listAll(a, fmt.Sprintf("/actions/runs/%d/attempts/%d/jobs", id, attempt), url.Values{}, "jobs", func(j job) int64 { return j.ID })
}

// expr は、workflow の式（${{ … }}）の1つです。
var expr = regexp.MustCompile(`\$\{\{\s*([^}]*?)\s*\}\}`)

// expectedChildren は、検査の workflow の定義（push の commit の木のもの）から、呼び出しの子 job の表示の名前の期待の
// 集合を組みます。matrix は、1つの key の値の列だけを展開し、名前の中の matrix.<key>・strategy.job-index・
// strategy.job-total の式を置き換える（式を持たない名前には GitHub と同じく " (<値>)" を付ける）。それ以外の式・matrix の
// 形・入れ子の再利用の呼び出しは、名前を組めないので誤り。
func expectedChildren(read func(string) ([]byte, error), c checksdecl.Check) ([]string, error) {
	raw, err := read(c.Workflow)
	if err != nil {
		return nil, xerrors.Wrapf(errUsage, "検査 %s の workflow %s: %v", c.Name, c.Workflow, err)
	}
	var wf struct {
		Jobs map[string]struct {
			Name     string `yaml:"name"`
			Uses     string `yaml:"uses"`
			Strategy struct {
				Matrix map[string]any `yaml:"matrix"`
			} `yaml:"strategy"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(raw, &wf); err != nil || len(wf.Jobs) == 0 {
		return nil, xerrors.Wrapf(errUsage, "検査 %s の workflow %s の job を読めません: %v", c.Name, c.Workflow, err)
	}
	var out []string
	for id, j := range wf.Jobs {
		if j.Uses != "" {
			return nil, xerrors.Wrapf(errUsage, "検査 %s の job %s は再利用の呼び出しで、子 job の名前を組めません", c.Name, id)
		}
		names, err := jobNames(id, j.Name, j.Strategy.Matrix)
		if err != nil {
			return nil, xerrors.Wrapf(errUsage, "検査 %s の job %s: %v", c.Name, id, err)
		}
		out = append(out, names...)
	}
	sort.Strings(out)
	for i := 1; i < len(out); i++ {
		if out[i] == out[i-1] {
			return nil, xerrors.Wrapf(errUsage, "検査 %s の子 job の名前 %q が2つの job で重なり、一対一で照らせません", c.Name, out[i])
		}
	}
	return out, nil
}

// jobNames は、1つの job の表示の名前を、matrix の shard ごとに返します。
func jobNames(id, name string, matrix map[string]any) ([]string, error) {
	if name == "" {
		name = id
	}
	if matrix == nil {
		if expr.MatchString(name) {
			return nil, xerrors.Wrapf(errUsage, "名前 %q が式で決まります", name)
		}
		return []string{name}, nil
	}
	if len(matrix) != 1 {
		return nil, xerrors.Wrapf(errUsage, "matrix の key が %d 個あります（1つだけを読む）", len(matrix))
	}
	var key string
	var values []any
	for k, v := range matrix {
		key = k
		list, ok := v.([]any)
		if !ok || len(list) == 0 {
			return nil, xerrors.Wrapf(errUsage, "matrix の %s が値の列ではありません", k)
		}
		values = list
	}
	total := strconv.Itoa(len(values))
	var out []string
	for i, v := range values {
		switch v.(type) {
		case string, int, float64, bool:
		default:
			return nil, xerrors.Wrapf(errUsage, "matrix の %s の値 %v を名前にできません", key, v)
		}
		val := fmt.Sprint(v)
		if !expr.MatchString(name) {
			out = append(out, name+" ("+val+")")
			continue
		}
		var bad string
		n := expr.ReplaceAllStringFunc(name, func(s string) string {
			switch e := expr.FindStringSubmatch(s)[1]; e {
			case "matrix." + key:
				return val
			case "strategy.job-index":
				return strconv.Itoa(i)
			case "strategy.job-total":
				return total
			default:
				bad = e
				return s
			}
		})
		if bad != "" {
			return nil, xerrors.Wrapf(errUsage, "名前の式 %q を読めません", bad)
		}
		out = append(out, n)
	}
	return out, nil
}

// judgeChildren は、呼び出し caller の子 job を、期待の名前の集合と一対一で照らします。期待の名前ごとにちょうど1つ、
// 同じ attempt で completed・success であり、期待に無い子 job が無ければ success、そうでなければ最初の理由。
// seen は、見た子 job の「名前=結論」の並び（記録のため）。
func judgeChildren(caller string, want []string, jobs []job, attempt int) (string, []string) {
	count := map[string]int{}
	var seen []string
	status := "success"
	for _, j := range jobs {
		child, ok := strings.CutPrefix(j.Name, caller+" / ")
		if !ok {
			continue
		}
		c := j.Conclusion
		if j.Status != "completed" {
			c = j.Status
		}
		seen = append(seen, j.Name+"="+c)
		count[child]++
		switch {
		case !slices.Contains(want, child):
			status = firstBad(status, "unexpected:"+j.Name)
		case j.RunAttempt != attempt:
			status = firstBad(status, "other-attempt:"+j.Name)
		case j.Status != "completed":
			status = firstBad(status, j.Status+":"+j.Name)
		case j.Conclusion != "success":
			status = firstBad(status, j.Conclusion+":"+j.Name)
		}
	}
	for _, w := range want {
		if count[w] != 1 {
			status = firstBad(status, fmt.Sprintf("count-%d:%s / %s", count[w], caller, w))
		}
	}
	sort.Strings(seen)
	return status, seen
}

func firstBad(cur, bad string) string {
	if cur != "success" {
		return cur
	}
	return bad
}

// summaryOf は、判定の表（Markdown）を返します。
func summaryOf(r Result) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## 線の照合（影の段。判定には使いません）\n\n- commit: `%s`\n- 分類: **%s**\n", r.SHA, r.Category)
	if r.Detail != "" {
		fmt.Fprintf(&b, "- 理由: %s\n", r.Detail)
	}
	if r.PR > 0 {
		fmt.Fprintf(&b, "- Pull Request: #%d（gate の run %d・attempt %d）\n", r.PR, r.RunID, r.RunAttempt)
	}
	if len(r.Diverge) > 0 {
		fmt.Fprintf(&b, "- gate と線で成否が食い違う検査: %s\n", strings.Join(r.Diverge, "、"))
	}
	if r.LineCompareError != "" {
		fmt.Fprintf(&b, "- 線の検査の結果を読めません: %s\n", r.LineCompareError)
	}
	if len(r.Checks) > 0 {
		b.WriteString("\n| 検査 | gate の run の結果 | 線の検証の run の結果 |\n| --- | --- | --- |\n")
		names := make([]string, 0, len(r.Checks))
		for n := range r.Checks {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			fmt.Fprintf(&b, "| %s | %s | %s |\n", n, r.Checks[n], r.LineChecks[n])
		}
	}
	return b.String()
}
