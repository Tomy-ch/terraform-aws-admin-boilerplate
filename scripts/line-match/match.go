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
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"terraform-aws-boilerplate/scripts/lib/checksdecl"
	"terraform-aws-boilerplate/scripts/lib/ghactions"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const (
	gateWorkflow     = ".github/workflows/pr-gate.yaml"
	gateWorkflowFile = "pr-gate.yaml"
	evidencePrefix   = "gate-evidence-"
	evidenceFile     = "evidence.json"
	checksFile       = ".github/settings/checks.json"
	resultVersion    = 1
)

// 照合の分類。match だけが、gate の検査を再利用できることを表す。
const (
	catMatch          = "match"
	catLineCreated    = "line-created"
	catDefinition     = "definition-change"
	catNoPR           = "no-pr"
	catNoRun          = "no-run"
	catRunAmbiguous   = "run-ambiguous"
	catRunNotSuccess  = "run-not-success"
	catNoEvidence     = "no-evidence"
	catEvidenceBroken = "evidence-mismatch"
	catTreeMismatch   = "tree-mismatch"
	catParentMismatch = "parent-mismatch"
	catChecksMissing  = "checks-incomplete"
	catRunChanged     = "run-changed"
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

// Result は、1つの push の照合の結果です。
type Result struct {
	Version     int               `json:"version"`
	SHA         string            `json:"sha"`
	Ref         string            `json:"ref"`
	Category    string            `json:"category"`
	Detail      string            `json:"detail,omitempty"`
	PR          int               `json:"pr,omitempty"`
	RunID       int64             `json:"run_id,omitempty"`
	RunAttempt  int               `json:"run_attempt,omitempty"`
	TreeMatch   *bool             `json:"tree_match,omitempty"`
	ParentMatch *bool             `json:"parent_match,omitempty"`
	Definition  []string          `json:"definition_paths,omitempty"`
	Checks      map[string]string `json:"checks,omitempty"`
}

type matchInput struct {
	sha     string
	branch  string
	created bool
	reuse   []string
}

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
	in := matchInput{sha: *sha, branch: branch, created: *created, reuse: reusable(decl)}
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
func reusable(d checksdecl.Decl) []string {
	var out []string
	for _, n := range d.TreeChecks() {
		if !slices.Contains(nonReusable, n) {
			out = append(out, n)
		}
	}
	return out
}

// matchPush は、push の commit M を照合し、分類を返します。照合が成り立たないことは誤りにせず、分類と理由で返す。
func matchPush(a ghactions.API, repo string, in matchInput) Result {
	r := Result{Version: resultVersion, SHA: in.sha, Ref: "refs/heads/" + in.branch}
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
		return fail(catDefinition, "%v", err)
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

	run, err := latestGateRun(a, head, pr, in.branch)
	switch {
	case xerrors.Is(err, errNotFound):
		return fail(catNoRun, "%v", err)
	case xerrors.Is(err, errAmbiguous):
		return fail(catRunAmbiguous, "%v", err)
	case err != nil:
		return fail(catAPIError, "%v", err)
	}
	r.RunID, r.RunAttempt = run.ID, run.RunAttempt
	if run.Status != "completed" || run.Conclusion != "success" {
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
	mTree, pTree := m.Tree, p.Tree
	tm, pm := mTree == ev.CheckedTree, pTree == ev.ParentTree
	r.TreeMatch, r.ParentMatch = &tm, &pm

	checks, err := checkResults(a, run, in.reuse)
	if err != nil {
		return fail(catAPIError, "%v", err)
	}
	r.Checks = checks

	again, err := latestGateRun(a, head, pr, in.branch)
	if err != nil || again.ID != run.ID || again.RunAttempt != run.RunAttempt {
		return fail(catRunChanged, "照合の間に、最新の run か attempt が変わりました")
	}

	switch {
	case !tm:
		return fail(catTreeMismatch, "検査した木 %s と push の木 %s が違います", ev.CheckedTree, mTree)
	case !pm:
		return fail(catParentMismatch, "検査した第1親の木 %s と push の第1親の木 %s が違います", ev.ParentTree, pTree)
	}
	for _, n := range in.reuse {
		if checks[n] != "success" {
			return fail(catChecksMissing, "再利用する検査 %s が gate の run で success ではありません（%s）", n, checks[n])
		}
	}
	r.Category = catMatch
	return r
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

// mergedPR は、M を merge した、この線を base とする Pull Request の番号と、merge の時の head を返します。
func mergedPR(a ghactions.API, sha, branch string) (int, string, error) {
	var prs []struct {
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
	if _, err := a.Page(a.Base+"/commits/"+url.PathEscape(sha)+"/pulls?per_page=100", &prs); err != nil {
		return 0, "", err
	}
	var hits []int
	var head string
	for _, p := range prs {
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

// latestGateRun は、head の、Pull Request pr の、この線を base とする gate の run のうち、作られた時刻の最後のものを返します。
// 最後が2つ以上あれば errAmbiguous、無ければ errNotFound。
func latestGateRun(a ghactions.API, head string, pr int, branch string) (gateRun, error) {
	q := url.Values{"event": {"pull_request"}, "head_sha": {head}, "per_page": {"100"}}
	u := a.Base + "/actions/workflows/" + gateWorkflowFile + "/runs?" + q.Encode()
	var cands []gateRun
	for u != "" {
		var page struct {
			TotalCount *int       `json:"total_count"`
			Runs       *[]gateRun `json:"workflow_runs"`
		}
		next, err := a.Page(u, &page)
		if err != nil {
			return gateRun{}, err
		}
		if page.TotalCount == nil || page.Runs == nil {
			return gateRun{}, xerrors.Wrapf(ghactions.ErrAPI, "%s: run の一覧を読めません", u)
		}
		for _, r := range *page.Runs {
			if r.Path != gateWorkflow || r.Event != "pull_request" || r.HeadSHA != head || r.RunAttempt < 1 {
				continue
			}
			for _, p := range r.PullRequests {
				if p.Number == pr && p.Base.Ref == branch {
					cands = append(cands, r)
					break
				}
			}
		}
		u = next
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

func created(r gateRun) time.Time {
	t, err := time.Parse(time.RFC3339, r.CreatedAt)
	if err != nil {
		return time.Time{}
	}
	return t
}

// evidenceOf は、run の attempt の証拠の artifact を読みます。名前は gate-evidence-<attempt> で、ちょうど1つ、期限切れでない
// ことを求める。
func evidenceOf(a ghactions.API, run gateRun) (Evidence, error) {
	name := evidencePrefix + strconv.Itoa(run.RunAttempt)
	var page struct {
		TotalCount *int `json:"total_count"`
		Artifacts  *[]struct {
			ID      int64  `json:"id"`
			Name    string `json:"name"`
			Expired bool   `json:"expired"`
		} `json:"artifacts"`
	}
	u := fmt.Sprintf("%s/actions/runs/%d/artifacts?per_page=100&name=%s", a.Base, run.ID, url.QueryEscape(name))
	if _, err := a.Page(u, &page); err != nil {
		return Evidence{}, err
	}
	if page.TotalCount == nil || page.Artifacts == nil {
		return Evidence{}, xerrors.Wrapf(ghactions.ErrAPI, "%s: artifact の一覧を読めません", u)
	}
	var ids []int64
	for _, x := range *page.Artifacts {
		if x.Name == name && !x.Expired {
			ids = append(ids, x.ID)
		}
	}
	if len(ids) != 1 {
		return Evidence{}, xerrors.Wrapf(errNotFound, "run %d に有効な %s が %d 件あります", run.ID, name, len(ids))
	}
	raw, err := a.Raw(fmt.Sprintf("/actions/artifacts/%d/zip", ids[0]))
	if err != nil {
		return Evidence{}, err
	}
	return parseEvidenceZip(raw)
}

// parseEvidenceZip は、artifact の zip から evidence.json だけを読みます。ほかのファイルを持つ、無い、読めないは誤り。
func parseEvidenceZip(raw []byte) (Evidence, error) {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return Evidence{}, xerrors.Wrapf(errNotFound, "証拠の zip を読めません: %v", err)
	}
	if len(zr.File) != 1 || path.Clean(zr.File[0].Name) != evidenceFile {
		return Evidence{}, xerrors.Wrapf(errNotFound, "証拠の zip は %s だけを持ちます（%d 件）", evidenceFile, len(zr.File))
	}
	f, err := zr.File[0].Open()
	if err != nil {
		return Evidence{}, xerrors.Wrapf(errNotFound, "%v", err)
	}
	defer func() { _ = f.Close() }()
	body, err := io.ReadAll(io.LimitReader(f, 1<<20))
	if err != nil {
		return Evidence{}, xerrors.Wrapf(errNotFound, "%v", err)
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	var e Evidence
	if err := dec.Decode(&e); err != nil {
		return Evidence{}, xerrors.Wrapf(errNotFound, "証拠を読めません: %v", err)
	}
	return e, nil
}

// evidenceMismatch は、証拠が、照合の相手（リポジトリ・run・attempt・Pull Request・head・線）と合わなければ理由を返します。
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
	return ""
}

// checkResults は、run の attempt の job から、再利用する各検査の結果を返します。検査の job は、呼び出しの job の名前
// （call-<検査>）か、その子 job（call-<検査> / <job>）で、すべてが completed/success のときだけ success、子 job が1つも
// 無ければ missing、それ以外は最初に見つけた結論。
func checkResults(a ghactions.API, run gateRun, reuse []string) (map[string]string, error) {
	u := fmt.Sprintf("%s/actions/runs/%d/attempts/%d/jobs?per_page=100", a.Base, run.ID, run.RunAttempt)
	type job struct {
		Name       string `json:"name"`
		Status     string `json:"status"`
		Conclusion string `json:"conclusion"`
		RunAttempt int    `json:"run_attempt"`
	}
	var jobs []job
	total := -1
	for u != "" {
		var page struct {
			TotalCount *int   `json:"total_count"`
			Jobs       *[]job `json:"jobs"`
		}
		next, err := a.Page(u, &page)
		if err != nil {
			return nil, err
		}
		if page.TotalCount == nil || page.Jobs == nil {
			return nil, xerrors.Wrapf(ghactions.ErrAPI, "%s: job の一覧を読めません", u)
		}
		total = *page.TotalCount
		jobs = append(jobs, *page.Jobs...)
		u = next
	}
	if total != len(jobs) {
		return nil, xerrors.Wrapf(ghactions.ErrAPI, "run %d の job を読み切れません（%d / %d）", run.ID, len(jobs), total)
	}
	out := map[string]string{}
	for _, n := range reuse {
		caller := checksdecl.CallerJob(n)
		status := "missing"
		for _, j := range jobs {
			if j.Name != caller && !strings.HasPrefix(j.Name, caller+" / ") {
				continue
			}
			if j.RunAttempt != run.RunAttempt {
				status = "other-attempt"
				break
			}
			c := j.Conclusion
			if j.Status != "completed" {
				c = j.Status
			}
			if c != "success" {
				status = c
				break
			}
			status = "success"
		}
		out[n] = status
	}
	return out, nil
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
