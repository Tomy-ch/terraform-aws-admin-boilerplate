package egressdecl

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"scripts/lib/cientry"
	"scripts/lib/workflow"
	"scripts/lib/xerrors"
)

var (
	errCITargetUnknown = xerrors.New("workflow が呼ぶ CI の入口が ci.mk にありません")
	// ErrRootUnbound はジョブが実行する root を、宣言の root がそのジョブとして名指していないエラー。
	ErrRootUnbound = xerrors.New("ジョブが実行する root を、SSOT の root がそのジョブとして名指していません")
	errRootJobIdle = xerrors.New("SSOT の root が名指すジョブが、その root を実行していません")
	// errCIOutsideJob は job の外（jobs: より前の env: など）に入口の名前がある workflow のエラー。
	// どの job がそれを実行するかを読めない。
	errCIOutsideJob = xerrors.New("workflow の job の外に CI の入口の名前があります")
)

var (
	// ciTokenRe は workflow の行を名前の字で切ったトークン。登録簿の種別の ci-<種別>- で始まるトークンを
	// CI の入口の呼び出しとみなし、make を介さない書き方でも拾う。ci.mk に無いもの（式で組んだ名前、
	// 名前に使わない字が続くもの）は、切り詰めずにそのまま未知の入口として落とす。
	ciTokenRe = regexp.MustCompile(`[A-Za-z0-9_-]+`)
	// stepNameLineRe は step の名前の行。名前に入口の名前が在っても、それを実行しているとは数えない。
	stepNameLineRe = regexp.MustCompile(`^\s+(?:- )?name:`)
	// entryRunRe は、step の run: の値が、make・-k（任意）・入口1つ・前後どちらかの RUNNER_MODE=host だけで成る行。1つ目の
	// 部分一致が実行する入口である。oidc-job-lint の makeRun（入口の run: として受ける形）と同じ形に保つ。コメントを持つ行は
	// 当たらない。
	entryRunRe = regexp.MustCompile(`^ {6}(?:- | {2})["']?run["']?[ \t]*:[ \t]*make(?:\s+-k)?(?:\s+RUNNER_MODE=host)?\s+(ci-[a-z0-9-]+)(?:\s+RUNNER_MODE=host)?[ \t]*$`)
)

// githubDir は、workflow を置くディレクトリの、リポジトリ直下の親。
const githubDir = ".github"

var entryPrefixes = func() []string {
	kinds := cientry.Kinds()
	out := make([]string, len(kinds))
	for i, k := range kinds {
		out[i] = "ci-" + k.Name + "-"
	}
	return out
}()

// ciEntry は ci.mk の入口 1 件。terraform は、その入口が root で Terraform を実行するか（cientry.Kind.Terraform）。
type ciEntry struct {
	root      string
	terraform bool
}

// RootRuns は 1 ジョブが入口を通して触れる root ごとに、その root で Terraform を実行するかを持つ。
type RootRuns map[string]bool

// CheckCIRoots は ci.mk と workflow を読み、ジョブが実行する root と SSOT の root の名指しを突き合わせ、
// ジョブごとの RootRuns を返す。CI の入口を呼ばないジョブは返す map に無く、root に触れない入口（env を対象とする種別）
// だけを run: で呼ぶジョブは空の RootRuns を持つ。names は .github/workflows の下のファイル名。
func (s *Decl) CheckCIRoots(repo string, names []string) (map[string]RootRuns, error) {
	entries, err := cientry.ParseRepo(repo)
	if err != nil {
		return nil, err
	}
	r, err := os.OpenRoot(repo)
	if err != nil {
		return nil, xerrors.Wrap(err, "open "+repo)
	}
	defer func() { _ = r.Close() }()
	ran, err := ranRoots(r, names, ciEntries(entries))
	if err != nil {
		return nil, err
	}
	if err := s.checkBindings(ran); err != nil {
		return nil, err
	}
	return ran, nil
}

// ciEntries は ci.mk の入口ごとに、それが実行する root のパスと Terraform を実行するかを返す。env を対象とする種別
// （cientry.Kind.EnvOnly）の入口は root に触れないので、root を空にする。
func ciEntries(entries []cientry.Entry) map[string]ciEntry {
	targets := make(map[string]ciEntry, len(entries))
	for _, e := range entries {
		targets[e.Target] = ciEntry{root: entryRoot(e), terraform: e.Kind.Terraform}
	}
	return targets
}

// entryRoot は、入口 e が実行する root のパスを返します。env を対象とする種別（cientry.Kind.EnvOnly）の入口は root に
// 触れないので空。
func entryRoot(e cientry.Entry) string {
	if e.Kind.EnvOnly() {
		return ""
	}
	return e.Root.Dir(e.Env)
}

// readWorkflowJobs は、repo の .github/workflows の下の name を読み、本文と job ごとの行を返します。job の外の行に CI の
// 入口の名前があれば errCIOutsideJob。
func readWorkflowJobs(repo *os.Root, name string) ([]byte, []workflow.Job, error) {
	f := path.Join(githubDir, "workflows", name)
	data, err := repo.ReadFile(f)
	if err != nil {
		return nil, nil, xerrors.Wrap(err, "read "+f)
	}
	split := workflow.SplitJobs(string(data))
	for _, l := range split.Preamble {
		if toks := entryTokens(l); len(toks) > 0 {
			return nil, nil, xerrors.Wrap(errCIOutsideJob, fmt.Sprintf("%s %d 行目: %s", name, l.Number, toks[0]))
		}
	}
	return data, split.Jobs, nil
}

func ranRoots(repo *os.Root, names []string, targets map[string]ciEntry) (map[string]RootRuns, error) {
	ran := map[string]RootRuns{}
	for _, name := range names {
		_, jobs, err := readWorkflowJobs(repo, name)
		if err != nil {
			return nil, err
		}
		for _, job := range jobs {
			if err := addJobRuns(ran, name+":"+job.ID, job.Lines, targets); err != nil {
				return nil, err
			}
		}
	}
	return ran, nil
}

// addJobRuns は、ジョブ key の行 lines が呼ぶ入口の root を ran[key] に足します。root に触れない入口は、run: で実行する
// ときだけ ran[key] を作ります。ci.mk に無い入口は errCITargetUnknown。
func addJobRuns(ran map[string]RootRuns, key string, lines []workflow.Line, targets map[string]ciEntry) error {
	for _, l := range lines {
		for _, tok := range entryTokens(l) {
			e, ok := targets[tok]
			if !ok {
				return xerrors.Wrap(errCITargetUnknown, fmt.Sprintf("%s %d 行目: %s（%s）", key, l.Number, tok, cientry.Makefile))
			}
			if e.root == "" && !runsEntry(l, tok) {
				continue
			}
			markRun(ran, key, e)
		}
	}
	return nil
}

// markRun は、ran[key] を作り、入口 e が root に触れるなら、その root で Terraform を実行するかを足します。
func markRun(ran map[string]RootRuns, key string, e ciEntry) {
	if ran[key] == nil {
		ran[key] = RootRuns{}
	}
	if e.root == "" {
		return
	}
	ran[key][e.root] = ran[key][e.root] || e.terraform
}

func runsEntry(l workflow.Line, tok string) bool {
	m := entryRunRe.FindStringSubmatch(l.Text)
	return m != nil && m[1] == tok
}

// entryTokens は 1 行のうち CI の入口の名前とみなすトークンを返す。コメントと step の名前の行は読まない。
func entryTokens(l workflow.Line) []string {
	if commentRe.MatchString(l.Text) || stepNameLineRe.MatchString(l.Text) {
		return nil
	}
	var toks []string
	for _, tok := range ciTokenRe.FindAllString(l.Text, -1) {
		if slices.ContainsFunc(entryPrefixes, func(p string) bool { return strings.HasPrefix(tok, p) }) {
			toks = append(toks, tok)
		}
	}
	return toks
}

// checkBindings は、ジョブが実際に実行する root と、SSOT の root が名指すジョブが一致することを見る。
// 宣言だけを起点にすると、名指したジョブが別の root も実行し始めたとき、その root の型は突き合わせを受けない。
func (s *Decl) checkBindings(ran map[string]RootRuns) error {
	keys := make([]string, 0, len(ran))
	for key := range ran {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		for _, dir := range sortedKeys(ran[key]) {
			if r, ok := s.roots[dir]; !ok || !slices.Contains(r.jobs, key) {
				return xerrors.Wrap(ErrRootUnbound, fmt.Sprintf("%s は %s を実行します（%s の root の jobs へ追加してください）", key, dir, File))
			}
		}
	}
	for _, name := range s.rootOrder {
		for _, key := range s.roots[name].jobs {
			if _, ok := ran[key][name]; !ok {
				return xerrors.Wrap(errRootJobIdle, fmt.Sprintf("root %s: %s（%s の入口を呼んでいません）", name, key, cientry.Makefile))
			}
		}
	}
	return nil
}

// WorkflowFiles は repo の .github/workflows の下の *.yaml と *.yml のパスを整列して返す。
func WorkflowFiles(repo string) ([]string, error) {
	var files []string
	for _, ext := range []string{"*.yaml", "*.yml"} {
		matched, err := filepath.Glob(filepath.Join(repo, githubDir, "workflows", ext))
		if err != nil {
			return nil, xerrors.Wrap(err, "glob workflows")
		}
		files = append(files, matched...)
	}
	sort.Strings(files)
	return files, nil
}

// Runners は repo の workflow（WorkflowFiles）と ci.mk を読み、宣言の root ごとに、その root で Terraform を実行する
// ジョブを root の jobs の順で返す。lock の解除の入口だけを呼ぶジョブは含めない。ジョブが実行する root と宣言の
// 名指しの一致は CheckCIRoots が確かめ、一致しなければエラー。
func (s *Decl) Runners(repo string) (map[string][]string, error) {
	files, err := WorkflowFiles(repo)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(files))
	for _, f := range files {
		names = append(names, filepath.Base(f))
	}
	ran, err := s.CheckCIRoots(repo, names)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]string, len(s.rootOrder))
	for _, name := range s.rootOrder {
		out[name] = slices.DeleteFunc(slices.Clone(s.roots[name].jobs), func(key string) bool { return !ran[key][name] })
	}
	return out, nil
}

// EntryUse は、ジョブの1行が名指す CI の入口1件。
type EntryUse struct {
	// Target は入口の名前（ci-<種別>-<env>-<root> か ci-<種別>-<env>）。
	Target string
	// Root は入口が触れる root のディレクトリ。env を対象とする種別の入口では空。
	Root string
	// Kind は入口の種別の名前（cientry.Kind.Name）。
	Kind string
	// Run は、その行が step の run: で、その入口だけを実行するか（oidc-job-lint の makeRun と同じ形）。
	Run bool
}

// CIJob は、CI の入口を名指すジョブ1件。
type CIJob struct {
	// Name は、GitHub の REST の job の一覧に現れる名前（jobNames）。字面から1つに決められないか、同じ workflow のほかの
	// job の名前と重なりうるときは空。
	Name string
	// Entries は、ジョブの行が名指す入口を、行の順に並べたもの。
	Entries []EntryUse
}

// CIJobs は repo の workflow（WorkflowFiles）と ci.mk を読み、CI の入口を名指すジョブごとに、名指す入口と、その行が入口を
// run: で実行するかを返す。鍵は `<workflow ファイル名>:<job id>`。CheckCIRoots と違い、種別を Terraform を実行するかに
// 縮めないので、plan と apply を区別できる。ci.mk に無い入口と job の外の入口の名前はエラー。
func CIJobs(repo string) (map[string]CIJob, error) {
	entries, err := cientry.ParseRepo(repo)
	if err != nil {
		return nil, err
	}
	files, err := WorkflowFiles(repo)
	if err != nil {
		return nil, err
	}
	r, err := os.OpenRoot(repo)
	if err != nil {
		return nil, xerrors.Wrap(err, "open "+repo)
	}
	defer func() { _ = r.Close() }()
	targets := make(map[string]cientry.Entry, len(entries))
	for _, e := range entries {
		targets[e.Target] = e
	}
	out := map[string]CIJob{}
	for _, file := range files {
		name := filepath.Base(file)
		data, jobs, err := readWorkflowJobs(r, name)
		if err != nil {
			return nil, err
		}
		names := jobNames(data)
		for _, job := range jobs {
			key := name + ":" + job.ID
			uses, err := jobEntryUses(key, job.Lines, targets)
			if err != nil {
				return nil, err
			}
			if len(uses) > 0 {
				out[key] = CIJob{Name: names[job.ID], Entries: uses}
			}
		}
	}
	return out, nil
}

// jobEntryUses は、ジョブ key の行 lines が名指す入口を、行の順に返します。ci.mk に無い入口は errCITargetUnknown。
func jobEntryUses(key string, lines []workflow.Line, targets map[string]cientry.Entry) ([]EntryUse, error) {
	var uses []EntryUse
	for _, l := range lines {
		for _, tok := range entryTokens(l) {
			e, ok := targets[tok]
			if !ok {
				return nil, xerrors.Wrap(errCITargetUnknown, fmt.Sprintf("%s %d 行目: %s（%s）", key, l.Number, tok, cientry.Makefile))
			}
			uses = append(uses, EntryUse{Target: tok, Root: entryRoot(e), Kind: e.Kind.Name, Run: runsEntry(l, tok)})
		}
	}
	return uses, nil
}

// jobPattern は、job 1つが REST の job の一覧に現れうる名前。exact はその名前そのもの、prefix は reusable workflow の
// 呼び出しの job が現れる名前の頭（`<呼び出しの名前> / `）。どちらも空なら名前を字面から決められない。
type jobPattern struct {
	exact  string
	prefix string
}

// mayBe は、p の job が REST の job の一覧に名前 n で現れうるかを返します。名前を字面から決められない job は、どの名前でも
// 現れうる。
func (p jobPattern) mayBe(n string) bool {
	return (p.exact == "" && p.prefix == "") || p.exact == n || (p.prefix != "" && strings.HasPrefix(n, p.prefix))
}

// JobNames は、jobNames を外へ出す。REST の job の一覧で名前がただ1つに決まる job だけを、job id → 名前で返す。
func JobNames(data []byte) map[string]string { return jobNames(data) }

// jobNames は workflow の本文から、job id ごとの REST の名前を返します。名前を持てるのは、block の mapping で、キーがすべて
// 素の字面で、matrix を持たず、reusable workflow を呼ばない job だけで、名前は直下の素の文字列の name:（式を持たない）か、
// name: が無ければ job id。そのうえで、同じ workflow のどの job（CI の入口を呼ばない job も含む）とも名前が重なりえない
// ときだけ返し、そうでなければ空にする。本文を YAML として読めなければ、どの job も空。
func jobNames(data []byte) map[string]string {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil || len(doc.Content) != 1 {
		return nil
	}
	jobs := yamlValue(doc.Content[0], "jobs")
	if jobs == nil || jobs.Kind != yaml.MappingNode {
		return nil
	}
	pats := map[string]jobPattern{}
	var ids []string
	for i := 0; i+1 < len(jobs.Content); i += 2 {
		id := jobs.Content[i].Value
		ids = append(ids, id)
		pats[id] = patternOf(id, jobs.Content[i+1])
	}
	out := map[string]string{}
	for _, id := range ids {
		if n := pats[id].exact; n != "" && nameUnique(id, n, ids, pats) {
			out[id] = n
		}
	}
	return out
}

// nameUnique は、ids のうち id でないどの job も、REST の job の一覧に名前 n で現れえないかを返します。
func nameUnique(id, n string, ids []string, pats map[string]jobPattern) bool {
	return !slices.ContainsFunc(ids, func(other string) bool { return other != id && pats[other].mayBe(n) })
}

// patternOf は、job id と job の本体の node から、その job が REST に現れうる名前を返します。
func patternOf(id string, job *yaml.Node) jobPattern {
	if job.Kind != yaml.MappingNode || job.Style&yaml.FlowStyle != 0 {
		return jobPattern{}
	}
	name, uses, ok := scanJobKeys(job)
	if !ok {
		return jobPattern{}
	}
	n := id
	if name != nil {
		if !plainName(name) {
			return jobPattern{}
		}
		n = name.Value
	}
	if uses {
		return jobPattern{prefix: n + " / "}
	}
	return jobPattern{exact: n}
}

// scanJobKeys は、job の mapping の name: の値と、uses: を持つかを返します。キーが素の字面でない・マージキー・name: の
// 重複・matrix を持つ strategy: のどれかがあれば、名前を決められないとして ok を偽にする。
func scanJobKeys(job *yaml.Node) (*yaml.Node, bool, bool) {
	var name *yaml.Node
	uses := false
	for i := 0; i+1 < len(job.Content); i += 2 {
		k, v := job.Content[i], job.Content[i+1]
		if k.Kind != yaml.ScalarNode || k.Style != 0 || k.Value == "<<" {
			return nil, false, false
		}
		switch k.Value {
		case "name":
			if name != nil {
				return nil, false, false
			}
			name = v
		case "strategy":
			if v.Kind != yaml.MappingNode || yamlValue(v, "matrix") != nil {
				return nil, false, false
			}
		case "uses":
			uses = true
		}
	}
	return name, uses, true
}

// plainName は、name: の値が式を持たない空でない素の文字列かを返します。
func plainName(name *yaml.Node) bool {
	return name.Kind == yaml.ScalarNode && name.Style == 0 && name.Tag == "!!str" && name.Value != "" && !strings.Contains(name.Value, "${{")
}

// yamlValue は、mapping の node から key の値を返します。node が mapping でないか key が無ければ nil。
func yamlValue(node *yaml.Node, key string) *yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}
