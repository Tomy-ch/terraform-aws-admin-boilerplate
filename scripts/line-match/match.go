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

// Result は、1つの push の照合の結果です。LineRunID・LineRunAttempt は、この照合を記録した線の検証の run で、その run の
// 全検査の job の結果と、Children（gate の run の、再利用する検査の子 job の結果）を、後から突き合わせられる。
type Result struct {
	Version        int                 `json:"version"`
	SHA            string              `json:"sha"`
	Ref            string              `json:"ref"`
	Category       string              `json:"category"`
	Detail         string              `json:"detail,omitempty"`
	LineRunID      int64               `json:"line_run_id,omitempty"`
	LineRunAttempt int                 `json:"line_run_attempt,omitempty"`
	PR             int                 `json:"pr,omitempty"`
	RunID          int64               `json:"run_id,omitempty"`
	RunAttempt     int                 `json:"run_attempt,omitempty"`
	RunBaseSHA     string              `json:"run_base_sha,omitempty"`
	TreeMatch      *bool               `json:"tree_match,omitempty"`
	ParentMatch    *bool               `json:"parent_match,omitempty"`
	Definition     []string            `json:"definition_paths,omitempty"`
	Checks         map[string]string   `json:"checks,omitempty"`
	Children       map[string][]string `json:"children,omitempty"`
}

// matchInput は、照合の入力です。workflow は、push の commit の木の workflow の定義を読む（子 job の期待の集合を組む）。
// sleep と waitTries は、gate の run が終わるのを待つ間隔と回数。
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

// defaultWaitTries は、gate の run が終わるのを待つ回数です（30 秒ごと、約 10 分）。required の gate が緑になって
// すぐ merge すると、gate の後の gate-evidence がまだ走っていることがある。
const defaultWaitTries = 20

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

	pr, head, err := mergedPR(a, in.sha, in.branch)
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

	run, err := waitGateRun(a, head, pr, in)
	switch {
	case xerrors.Is(err, errNotFound):
		return fail(catNoRun, "%v", err)
	case xerrors.Is(err, errAmbiguous):
		return fail(catRunAmbiguous, "%v", err)
	case err != nil:
		return fail(catAPIError, "%v", err)
	}
	r.RunID, r.RunAttempt, r.RunBaseSHA = run.ID, run.RunAttempt, run.baseSHA(pr)
	switch {
	case run.Status != "completed":
		return fail(catRunInProgress, "run %d の attempt %d が、待つ上限まで終わりませんでした（%s）", run.ID, run.RunAttempt, run.Status)
	case run.Conclusion != "success":
		return fail(catRunNotSuccess, "run %d の attempt %d は %s/%s です", run.ID, run.RunAttempt, run.Status, run.Conclusion)
	}

	ev, err := evidenceOf(a, run)
	switch {
	case xerrors.Is(err, errNotFound):
		return fail(catNoEvidence, "%v", err)
	case err != nil:
		return fail(catAPIError, "%v", err)
	}
	if why := evidenceMismatch(ev, repo, run, pr, head, in.branch); why != "" {
		return fail(catEvidenceBroken, "%s", why)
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

	jobs, err := runJobs(a, run)
	if err != nil {
		return fail(catAPIError, "%v", err)
	}
	r.Checks, r.Children = map[string]string{}, map[string][]string{}
	for _, c := range in.reuse {
		want, err := expectedChildren(in.workflow, c)
		if err != nil {
			return fail(catAPIError, "%v", err)
		}
		status, seen := judgeChildren(checksdecl.CallerJob(c.Name), want, jobs, run.RunAttempt)
		r.Checks[c.Name], r.Children[c.Name] = status, seen
	}

	again, err := latestGateRun(a, head, pr, in.branch)
	switch {
	case err != nil:
		return fail(catRunReread, "照合の最後に run の一覧を読み直せません: %v", err)
	case again.ID != run.ID || again.RunAttempt != run.RunAttempt:
		return fail(catRunChanged, "照合の間に、最新の run か attempt が %d・%d から %d・%d に変わりました", run.ID, run.RunAttempt, again.ID, again.RunAttempt)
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

// waitGateRun は、gate の run の最新の attempt が終わるまで、間隔を置いて読み直します。上限の回数で終わらなければ、
// 最後に読んだ run を返す（呼び手が未完了として分類する）。
func waitGateRun(a ghactions.API, head string, pr int, in matchInput) (gateRun, error) {
	run, err := latestGateRun(a, head, pr, in.branch)
	for i := 0; err == nil && run.Status != "completed" && i < in.waitTries; i++ {
		in.sleep(waitInterval)
		run, err = latestGateRun(a, head, pr, in.branch)
	}
	return run, err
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

// pages は、u から次の頁を辿って、各頁を decode させます。次の頁の URL は、同じリポジトリの REST（Base か、Root の
// /repositories/<id>）だけを辿る。それ以外へは token を付けた要求を送らない。
func pages(a ghactions.API, u string, page func() any) error {
	for u != "" {
		next, err := a.Page(u, page())
		if err != nil {
			return err
		}
		if next != "" && !strings.HasPrefix(next, a.Base+"/") && (a.Root == "" || !strings.HasPrefix(next, a.Root+"/repositories/")) {
			return xerrors.Wrapf(ghactions.ErrAPI, "%s: 次の頁 %s が、このリポジトリの REST ではありません", u, next)
		}
		u = next
	}
	return nil
}

// mergedPR は、M を merge した、この線を base とする Pull Request の番号と、merge の時の head を返します。全頁を読む。
func mergedPR(a ghactions.API, sha, branch string) (int, string, error) {
	type pull struct {
		Number         int     `json:"number"`
		MergedAt       *string `json:"merged_at"`
		MergeCommitSHA string  `json:"merge_commit_sha"`
		Base           struct {
			Ref string `json:"ref"`
		} `json:"base"`
		Head struct {
			SHA string `json:"sha"`
		} `json:"head"`
	}
	var all []pull
	var cur []pull
	err := pages(a, a.Base+"/commits/"+url.PathEscape(sha)+"/pulls?per_page=100", func() any {
		all = append(all, cur...)
		cur = nil
		return &cur
	})
	all = append(all, cur...)
	if err != nil {
		return 0, "", err
	}
	var hits []int
	var head string
	for _, p := range all {
		if p.MergedAt != nil && p.MergeCommitSHA == sha && p.Base.Ref == branch {
			hits = append(hits, p.Number)
			head = p.Head.SHA
		}
	}
	switch {
	case len(hits) == 0:
		return 0, "", xerrors.Wrapf(errNotFound, "%s を %s へ merge した Pull Request がありません", sha, branch)
	case len(hits) > 1:
		return 0, "", xerrors.Wrapf(ghactions.ErrAPI, "%s を merge した Pull Request が %d 件あります", sha, len(hits))
	case !ghactions.FullSHA.MatchString(head):
		return 0, "", xerrors.Wrapf(ghactions.ErrAPI, "Pull Request #%d の head を読めません", hits[0])
	}
	return hits[0], head, nil
}

// gateRun は、gate の workflow の run の、照合に使う欄です。
type gateRun struct {
	ID           int64  `json:"id"`
	RunAttempt   int    `json:"run_attempt"`
	HeadSHA      string `json:"head_sha"`
	Event        string `json:"event"`
	Path         string `json:"path"`
	Status       string `json:"status"`
	Conclusion   string `json:"conclusion"`
	CreatedAt    string `json:"created_at"`
	PullRequests []struct {
		Number int `json:"number"`
		Base   struct {
			Ref string `json:"ref"`
			SHA string `json:"sha"`
		} `json:"base"`
	} `json:"pull_requests"`
}

// baseSHA は、run の Pull Request pr の base の sha です（記録のため。照合の条件には使わない）。
func (r gateRun) baseSHA(pr int) string {
	for _, p := range r.PullRequests {
		if p.Number == pr {
			return p.Base.SHA
		}
	}
	return ""
}

// latestGateRun は、head の、Pull Request pr の、この線を base とする gate の run のうち、作られた時刻の最後のものを返します。
// 全頁を読み、読んだ run の数が total_count と合わない、同じ id が2回出る、作られた時刻を読めないときは誤り。最後が2つ以上
// あれば errAmbiguous、無ければ errNotFound。
func latestGateRun(a ghactions.API, head string, pr int, branch string) (gateRun, error) {
	q := url.Values{"event": {"pull_request"}, "head_sha": {head}, "per_page": {"100"}}
	u := a.Base + "/actions/workflows/" + gateWorkflowFile + "/runs?" + q.Encode()
	type page struct {
		TotalCount *int       `json:"total_count"`
		Runs       *[]gateRun `json:"workflow_runs"`
	}
	var got []page
	if err := pages(a, u, func() any { got = append(got, page{}); return &got[len(got)-1] }); err != nil {
		return gateRun{}, err
	}
	seen := map[int64]bool{}
	read, total := 0, -1
	var cands []gateRun
	for _, p := range got {
		if p.TotalCount == nil || p.Runs == nil || (total >= 0 && *p.TotalCount != total) {
			return gateRun{}, xerrors.Wrapf(ghactions.ErrAPI, "%s: run の一覧を読めません", u)
		}
		total = *p.TotalCount
		for _, r := range *p.Runs {
			if seen[r.ID] {
				return gateRun{}, xerrors.Wrapf(ghactions.ErrAPI, "%s: run %d が2回出ます", u, r.ID)
			}
			seen[r.ID] = true
			read++
			if r.Path != gateWorkflow || r.Event != "pull_request" || r.HeadSHA != head || r.RunAttempt < 1 {
				continue
			}
			for _, pr0 := range r.PullRequests {
				if pr0.Number == pr && pr0.Base.Ref == branch {
					if _, err := time.Parse(time.RFC3339, r.CreatedAt); err != nil {
						return gateRun{}, xerrors.Wrapf(ghactions.ErrAPI, "run %d の作られた時刻 %q を読めません", r.ID, r.CreatedAt)
					}
					cands = append(cands, r)
					break
				}
			}
		}
	}
	if read != total {
		return gateRun{}, xerrors.Wrapf(ghactions.ErrAPI, "%s: run を読み切れません（%d / %d）", u, read, total)
	}
	if len(cands) == 0 {
		return gateRun{}, xerrors.Wrapf(errNotFound, "head %s の Pull Request #%d の gate の run がありません", head, pr)
	}
	sort.SliceStable(cands, func(i, j int) bool { return created(cands[i]).After(created(cands[j])) })
	if len(cands) > 1 && created(cands[0]).Equal(created(cands[1])) {
		return gateRun{}, xerrors.Wrapf(errAmbiguous, "最後に作られた gate の run が %d と %d の2つあります", cands[0].ID, cands[1].ID)
	}
	return cands[0], nil
}

// created は、run の作られた時刻です（latestGateRun が読める形を確かめた後に使う）。
func created(r gateRun) time.Time {
	t, _ := time.Parse(time.RFC3339, r.CreatedAt)
	return t
}

// evidenceOf は、run の attempt の証拠の artifact を読みます。名前は gate-evidence-<attempt> で、全頁を読んでちょうど1つ、
// 期限切れでなく、大きさが上限の内であることを求める。
func evidenceOf(a ghactions.API, run gateRun) (Evidence, error) {
	name := evidencePrefix + strconv.Itoa(run.RunAttempt)
	type artifact struct {
		ID          int64  `json:"id"`
		Name        string `json:"name"`
		Expired     bool   `json:"expired"`
		SizeInBytes int64  `json:"size_in_bytes"`
	}
	type page struct {
		TotalCount *int        `json:"total_count"`
		Artifacts  *[]artifact `json:"artifacts"`
	}
	var got []page
	u := fmt.Sprintf("%s/actions/runs/%d/artifacts?per_page=100&name=%s", a.Base, run.ID, url.QueryEscape(name))
	if err := pages(a, u, func() any { got = append(got, page{}); return &got[len(got)-1] }); err != nil {
		return Evidence{}, err
	}
	var hits []artifact
	for _, p := range got {
		if p.TotalCount == nil || p.Artifacts == nil {
			return Evidence{}, xerrors.Wrapf(ghactions.ErrAPI, "%s: artifact の一覧を読めません", u)
		}
		for _, x := range *p.Artifacts {
			if x.Name == name && !x.Expired {
				hits = append(hits, x)
			}
		}
	}
	if len(hits) != 1 {
		return Evidence{}, xerrors.Wrapf(errNotFound, "run %d に有効な %s が %d 件あります", run.ID, name, len(hits))
	}
	if hits[0].SizeInBytes <= 0 || hits[0].SizeInBytes > maxArtifactBytes {
		return Evidence{}, xerrors.Wrapf(errNotFound, "%s の大きさ %d バイトは、上限 %d の外です", name, hits[0].SizeInBytes, maxArtifactBytes)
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
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	RunAttempt int    `json:"run_attempt"`
}

// runJobs は、run の attempt の job を全頁読みます。読んだ数が total_count と合わなければ誤り。
func runJobs(a ghactions.API, run gateRun) ([]job, error) {
	type page struct {
		TotalCount *int   `json:"total_count"`
		Jobs       *[]job `json:"jobs"`
	}
	var got []page
	u := fmt.Sprintf("%s/actions/runs/%d/attempts/%d/jobs?per_page=100", a.Base, run.ID, run.RunAttempt)
	if err := pages(a, u, func() any { got = append(got, page{}); return &got[len(got)-1] }); err != nil {
		return nil, err
	}
	var jobs []job
	total := -1
	for _, p := range got {
		if p.TotalCount == nil || p.Jobs == nil {
			return nil, xerrors.Wrapf(ghactions.ErrAPI, "%s: job の一覧を読めません", u)
		}
		total = *p.TotalCount
		jobs = append(jobs, *p.Jobs...)
	}
	if total != len(jobs) {
		return nil, xerrors.Wrapf(ghactions.ErrAPI, "run %d の job を読み切れません（%d / %d）", run.ID, len(jobs), total)
	}
	return jobs, nil
}

// childSpec は、検査の呼び出しの子 job の期待の1つです。Name は表示の名前、Matrix は matrix の shard（名前の後ろに
// " (…)" が付き、1つ以上）、Nested は呼ぶ workflow の中の再利用の呼び出し（名前の後ろに " / …" が付き、1つ以上）、
// Optional は if: を持ち、skipped を許すもの。
type childSpec struct {
	Name     string
	Matrix   bool
	Nested   bool
	Optional bool
}

// expectedChildren は、検査の workflow の定義（push の commit の木のもの）から、呼び出しの子 job の期待の集合を組みます。
// 表示の名前が式で決まる job は、名前を読めないので誤り。
func expectedChildren(read func(string) ([]byte, error), c checksdecl.Check) ([]childSpec, error) {
	raw, err := read(c.Workflow)
	if err != nil {
		return nil, xerrors.Wrapf(errUsage, "検査 %s の workflow %s: %v", c.Name, c.Workflow, err)
	}
	var wf struct {
		Jobs map[string]struct {
			Name     string         `yaml:"name"`
			If       any            `yaml:"if"`
			Uses     string         `yaml:"uses"`
			Strategy map[string]any `yaml:"strategy"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(raw, &wf); err != nil || len(wf.Jobs) == 0 {
		return nil, xerrors.Wrapf(errUsage, "検査 %s の workflow %s の job を読めません: %v", c.Name, c.Workflow, err)
	}
	var out []childSpec
	for id, j := range wf.Jobs {
		name := id
		if j.Name != "" {
			if strings.Contains(j.Name, "${{") {
				return nil, xerrors.Wrapf(errUsage, "検査 %s の job %s の名前が式で決まります", c.Name, id)
			}
			name = j.Name
		}
		_, matrix := j.Strategy["matrix"]
		out = append(out, childSpec{Name: name, Matrix: matrix, Nested: j.Uses != "", Optional: j.If != nil})
	}
	sort.Slice(out, func(i, k int) bool { return out[i].Name < out[k].Name })
	return out, nil
}

// judgeChildren は、呼び出し caller の子 job を、期待の集合と一対一で照らします。結果は success か、成り立たない理由。
// seen は、見た子 job の「名前=結論」の並び（記録のため）。
func judgeChildren(caller string, want []childSpec, jobs []job, attempt int) (string, []string) {
	var mine []job
	var seen []string
	for _, j := range jobs {
		if strings.HasPrefix(j.Name, caller+" / ") {
			mine = append(mine, j)
			c := j.Conclusion
			if j.Status != "completed" {
				c = j.Status
			}
			seen = append(seen, j.Name+"="+c)
		}
	}
	sort.Strings(seen)
	used := make([]bool, len(mine))
	status := "success"
	for _, w := range want {
		n := 0
		for i, j := range mine {
			rest, ok := strings.CutPrefix(j.Name, caller+" / "+w.Name)
			hit := ok && ((rest == "" && !w.Matrix && !w.Nested) || (w.Matrix && strings.HasPrefix(rest, " (")) || (w.Nested && strings.HasPrefix(rest, " / ")))
			if !hit {
				continue
			}
			used[i] = true
			n++
			switch {
			case j.RunAttempt != attempt:
				status = firstBad(status, "other-attempt:"+j.Name)
			case j.Status != "completed":
				status = firstBad(status, j.Status+":"+j.Name)
			case j.Conclusion == "skipped" && w.Optional:
			case j.Conclusion != "success":
				status = firstBad(status, j.Conclusion+":"+j.Name)
			}
		}
		if n == 0 || (!w.Matrix && !w.Nested && n > 1) {
			status = firstBad(status, fmt.Sprintf("count-%d:%s / %s", n, caller, w.Name))
		}
	}
	for i, u := range used {
		if !u {
			status = firstBad(status, "unexpected:"+mine[i].Name)
		}
	}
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
	if len(r.Checks) > 0 {
		b.WriteString("\n| 検査 | gate の run の結果 |\n| --- | --- |\n")
		names := make([]string, 0, len(r.Checks))
		for n := range r.Checks {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			fmt.Fprintf(&b, "| %s | %s |\n", n, r.Checks[n])
		}
	}
	return b.String()
}
