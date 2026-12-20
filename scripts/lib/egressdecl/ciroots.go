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

	"terraform-aws-boilerplate/scripts/lib/cientry"
	"terraform-aws-boilerplate/scripts/lib/workflow"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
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
		root := ""
		if !e.Kind.EnvOnly() {
			root = e.Root.Dir(e.Env)
		}
		targets[e.Target] = ciEntry{root: root, terraform: e.Kind.Terraform}
	}
	return targets
}

func ranRoots(repo *os.Root, names []string, targets map[string]ciEntry) (map[string]RootRuns, error) {
	ran := map[string]RootRuns{}
	for _, name := range names {
		f := path.Join(".github", "workflows", name)
		data, err := repo.ReadFile(f)
		if err != nil {
			return nil, xerrors.Wrap(err, "read "+f)
		}
		split := workflow.SplitJobs(string(data))
		for _, l := range split.Preamble {
			if toks := entryTokens(l); len(toks) > 0 {
				return nil, xerrors.Wrap(errCIOutsideJob, fmt.Sprintf("%s %d 行目: %s", name, l.Number, toks[0]))
			}
		}
		for _, job := range split.Jobs {
			key := name + ":" + job.ID
			for _, l := range job.Lines {
				for _, tok := range entryTokens(l) {
					e, ok := targets[tok]
					if !ok {
						return nil, xerrors.Wrap(errCITargetUnknown, fmt.Sprintf("%s %d 行目: %s（%s）", key, l.Number, tok, cientry.Makefile))
					}
					if e.root == "" && !runsEntry(l, tok) {
						continue
					}
					if ran[key] == nil {
						ran[key] = RootRuns{}
					}
					if e.root == "" {
						continue
					}
					ran[key][e.root] = ran[key][e.root] || e.terraform
				}
			}
		}
	}
	return ran, nil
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
		matched, err := filepath.Glob(filepath.Join(repo, ".github", "workflows", ext))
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

// jobNameRe は job の直下の name: の行。
var jobNameRe = regexp.MustCompile(`^ {4}name[ \t]*:[ \t]*(.*?)[ \t]*$`)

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
	// Name は、GitHub の REST の job の一覧に現れる名前。job の直下の name: のリテラル、無ければ job id。name: が式か
	// コメントを持ち、名前を字面から決められなければ空。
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
		f := path.Join(".github", "workflows", name)
		data, err := r.ReadFile(f)
		if err != nil {
			return nil, xerrors.Wrap(err, "read "+f)
		}
		split := workflow.SplitJobs(string(data))
		for _, l := range split.Preamble {
			if toks := entryTokens(l); len(toks) > 0 {
				return nil, xerrors.Wrap(errCIOutsideJob, fmt.Sprintf("%s %d 行目: %s", name, l.Number, toks[0]))
			}
		}
		for _, job := range split.Jobs {
			key := name + ":" + job.ID
			var uses []EntryUse
			for _, l := range job.Lines {
				for _, tok := range entryTokens(l) {
					e, ok := targets[tok]
					if !ok {
						return nil, xerrors.Wrap(errCITargetUnknown, fmt.Sprintf("%s %d 行目: %s（%s）", key, l.Number, tok, cientry.Makefile))
					}
					root := ""
					if !e.Kind.EnvOnly() {
						root = e.Root.Dir(e.Env)
					}
					uses = append(uses, EntryUse{Target: tok, Root: root, Kind: e.Kind.Name, Run: runsEntry(l, tok)})
				}
			}
			if len(uses) > 0 {
				out[key] = CIJob{Name: jobName(job), Entries: uses}
			}
		}
	}
	return out, nil
}

// jobName は、job の CIJob.Name を返す。
func jobName(job workflow.Job) string {
	for _, l := range job.Lines {
		m := jobNameRe.FindStringSubmatch(l.Text)
		if m == nil {
			continue
		}
		v := m[1]
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		}
		if v == "" || strings.ContainsAny(v, "#\"'") || strings.Contains(v, "${{") {
			return ""
		}
		return v
	}
	return job.ID
}
