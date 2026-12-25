package releaserecord

import (
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"scripts/lib/releasecheckdecl"
	"scripts/lib/xerrors"
)

// ErrTargets は、木から対象を数えられないこと。
var ErrTargets = xerrors.New("固定した commit の木から対象を数えられません")

// pathErrFormat は、誤りに対象の位置と下の誤りを添える書式。
const pathErrFormat = "%s: %v"

// VerifyWorkflow は、記録が読む検査の run の workflow（リポジトリ直下からの位置）。宣言の検査ごとに `call-<検査>` の
// job で、検査の workflow を呼ぶ。
const VerifyWorkflow = ".github/workflows/scheduled-verify.yaml"

// ReadTargets は、fsys（固定した commit の木のリポジトリ直下）から、宣言の対象の usecase ごとの対象を数える。
// Terraform のディレクトリは、`.tf` を直下に持つディレクトリで、`.terraform` と `tests` の下を数えない
// （scripts/terraform/tf-gates の対象の数え方と同じ）。usecase を呼ぶ root は releasecheckdecl.CallingRoots が数える。
// usecase のディレクトリが無い、Terraform のディレクトリが0件、は ErrTargets。宣言の検査の job は checkJobs が数える。
func ReadTargets(fsys fs.FS, d releasecheckdecl.Decl) (Targets, error) {
	roots, err := releasecheckdecl.CallingRoots(fsys)
	if err != nil {
		return Targets{}, err
	}

	jobs, err := checkJobs(fsys, d.CommonChecks)
	if err != nil {
		return Targets{}, err
	}

	t := Targets{
		Dirs: map[string][]string{}, TestDirs: map[string][]string{}, Roots: map[string][]string{}, RootTests: map[string]bool{},
		CheckJobs: jobs,
	}

	for _, name := range d.TargetNames() {
		dirs, err := terraformDirs(fsys, "usecases/"+name)
		if err != nil {
			return Targets{}, err
		}
		if len(dirs) == 0 {
			return Targets{}, xerrors.Wrapf(ErrTargets, "usecases/%s に Terraform のディレクトリがありません", name)
		}
		t.Dirs[name] = dirs

		for _, dir := range dirs {
			ok, err := hasTests(fsys, dir)
			if err != nil {
				return Targets{}, err
			}
			if ok {
				t.TestDirs[name] = append(t.TestDirs[name], dir)
			}
		}

		t.Roots[name] = roots[name]
		for _, r := range roots[name] {
			ok, err := hasTests(fsys, r)
			if err != nil {
				return Targets{}, err
			}
			t.RootTests[r] = ok
		}
	}

	return t, nil
}

func terraformDirs(fsys fs.FS, root string) ([]string, error) {
	seen := map[string]bool{}
	err := fs.WalkDir(fsys, root, func(p string, e fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case e.IsDir() && (e.Name() == ".terraform" || e.Name() == "tests"):
			return fs.SkipDir
		case e.IsDir() || !strings.HasSuffix(e.Name(), ".tf"):
			return nil
		}
		seen[path.Dir(p)] = true

		return nil
	})
	if err != nil {
		return nil, xerrors.Wrapf(ErrTargets, pathErrFormat, root, err)
	}

	out := make([]string, 0, len(seen))
	for d := range seen {
		out = append(out, d)
	}
	slices.Sort(out)

	return out, nil
}

// hasTests は、dir が直下か tests/ に *.tftest.hcl を持つかを返す。
func hasTests(fsys fs.FS, dir string) (bool, error) {
	for _, d := range []string{dir, path.Join(dir, "tests")} {
		entries, err := fs.ReadDir(fsys, d)
		switch {
		case xerrors.Is(err, fs.ErrNotExist):
			continue
		case err != nil:
			return false, xerrors.Wrapf(ErrTargets, pathErrFormat, d, err)
		}
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".tftest.hcl") {
				return true, nil
			}
		}
	}

	return false, nil
}

type workflowJobs struct {
	Jobs map[string]struct {
		Uses     string `yaml:"uses"`
		Name     string `yaml:"name"`
		Strategy *struct {
			Matrix yaml.Node `yaml:"matrix"`
		} `yaml:"strategy"`
	} `yaml:"jobs"`
}

// matrixExpr は、job の名前の中の、matrix の値か job の数を指す式。
var matrixExpr = regexp.MustCompile(`\$\{\{\s*(?:matrix\.([A-Za-z0-9_-]+)|(strategy\.job-total))\s*\}\}`)

// jobNames は、job id の、GitHub が付ける名前を返す。matrix を持たなければ1つで、名前（無ければ id）。matrix を
// 持てば、展開ごとに1つで、名前の中の `${{ matrix.<キー> }}` と `${{ strategy.job-total }}` を値で置き換えたもの
// （名前が無ければ `<id> (<値>, ...)`）。matrix は、キーごとに字面の列を持つ map に限る。include・exclude・式の
// matrix、置き換えられない式を持つ名前、展開して重なる名前は ErrTargets（決めずに通すと、展開の欠けを見落とす）。
func jobNames(p, id, name string, m *yaml.Node) ([]string, error) {
	if m == nil || m.IsZero() {
		return plainJobName(p, id, name)
	}
	if m.Kind != yaml.MappingNode || len(m.Content) == 0 {
		return nil, xerrors.Wrapf(ErrTargets, "%s の %s の matrix は、キーごとの列を持つ map ではありません", p, id)
	}
	keys, values, err := matrixValues(p, id, m)
	if err != nil {
		return nil, err
	}

	combos := matrixCombos(keys, values)
	total := strconv.Itoa(len(combos))
	out := make([]string, 0, len(combos))
	seen := map[string]bool{}
	for _, c := range combos {
		got, err := expandJobName(p, id, name, keys, c, total)
		if err != nil {
			return nil, err
		}
		if seen[got] {
			return nil, xerrors.Wrapf(ErrTargets, "%s の %s の展開した名前 %q が重なります", p, id, got)
		}
		seen[got] = true
		out = append(out, got)
	}

	return out, nil
}

// plainJobName は、matrix を持たない job id の名前（無ければ id）を1つ返す。名前が式を持てば ErrTargets。
func plainJobName(p, id, name string) ([]string, error) {
	if strings.Contains(name, "${{") {
		return nil, xerrors.Wrapf(ErrTargets, "%s の %s の名前 %q の式を決められません", p, id, name)
	}
	if name == "" {
		name = id
	}

	return []string{name}, nil
}

// matrixValues は、matrix の map の node（m）のキーを書かれた順に、キーごとの値の字面の列とともに返す。include・exclude、
// 空か列でない値、整数か文字列の字面でない値は ErrTargets。
func matrixValues(p, id string, m *yaml.Node) ([]string, map[string][]string, error) {
	var keys []string
	values := map[string][]string{}
	for i := 0; i+1 < len(m.Content); i += 2 {
		key, val := m.Content[i].Value, m.Content[i+1]
		if key == "include" || key == "exclude" || val.Kind != yaml.SequenceNode || len(val.Content) == 0 {
			return nil, nil, xerrors.Wrapf(ErrTargets, "%s の %s の matrix の %s から展開を決められません", p, id, key)
		}
		for _, v := range val.Content {
			// 名前に出る字面が決まる、整数と文字列に限る（小数や真偽値は、名前での表し方が変わりうる）。
			if v.Kind != yaml.ScalarNode || (v.Tag != "!!int" && v.Tag != "!!str") || strings.Contains(v.Value, "${{") {
				return nil, nil, xerrors.Wrapf(ErrTargets, "%s の %s の matrix の %s に、整数か文字列の字面でない値 %q があります", p, id, key, v.Value)
			}
			values[key] = append(values[key], v.Value)
		}
		keys = append(keys, key)
	}

	return keys, values, nil
}

// matrixCombos は、keys の順に values の値を組み合わせた展開を、前のキーほど外側に回して返す。
func matrixCombos(keys []string, values map[string][]string) [][]string {
	combos := [][]string{{}}
	for _, k := range keys {
		var next [][]string
		for _, c := range combos {
			for _, v := range values[k] {
				next = append(next, append(slices.Clone(c), v))
			}
		}
		combos = next
	}

	return combos
}

// expandJobName は、展開 c（keys の順の値）の job の名前を返す。名前が無ければ `<id> (<値>, ...)`、在れば
// `${{ matrix.<キー> }}` を値に、`${{ strategy.job-total }}` を展開の数 total に置き換えたもの。matrix に無いキーを
// 指す式と、置き換えられない式は ErrTargets。
func expandJobName(p, id, name string, keys, c []string, total string) (string, error) {
	if name == "" {
		return id + " (" + strings.Join(c, ", ") + ")", nil
	}
	var bad error
	got := matrixExpr.ReplaceAllStringFunc(name, func(e string) string {
		sub := matrixExpr.FindStringSubmatch(e)
		if sub[2] != "" {
			return total
		}
		i := slices.Index(keys, sub[1])
		if i < 0 {
			bad = xerrors.Wrapf(ErrTargets, "%s の %s の名前が matrix に無いキー %s を指します", p, id, sub[1])

			return e
		}

		return c[i]
	})
	if bad != nil {
		return "", bad
	}
	if strings.Contains(got, "${{") {
		return "", xerrors.Wrapf(ErrTargets, "%s の %s の名前 %q の式を決められません", p, id, name)
	}

	return got, nil
}

func readJobs(fsys fs.FS, p string) (workflowJobs, error) {
	raw, err := fs.ReadFile(fsys, p)
	if err != nil {
		return workflowJobs{}, xerrors.Wrapf(ErrTargets, pathErrFormat, p, err)
	}
	var w workflowJobs
	if err := yaml.Unmarshal(raw, &w); err != nil {
		return workflowJobs{}, xerrors.Wrapf(ErrTargets, pathErrFormat, p, err)
	}
	if len(w.Jobs) == 0 {
		return workflowJobs{}, xerrors.Wrapf(ErrTargets, "%s に job がありません", p)
	}

	return w, nil
}

// checkJobs は、検査ごとに、scheduled-verify の `call-<検査>` が呼ぶ workflow の job の名前（jobNames）を辞書順で返す。
// 呼び出しの job が無い、リポジトリの中の workflow を呼ばない、呼ばれる workflow に job が無い、名前を決められない、
// 2つの job が同じ名前になる（1つの job の結果を2つに数えてしまう）、は ErrTargets。
func checkJobs(fsys fs.FS, checks []string) (map[string][]string, error) {
	verify, err := readJobs(fsys, VerifyWorkflow)
	if err != nil {
		return nil, err
	}

	out := map[string][]string{}
	for _, c := range checks {
		called, err := calledWorkflow(verify, c)
		if err != nil {
			return nil, err
		}
		want, err := workflowJobNames(fsys, called)
		if err != nil {
			return nil, err
		}
		out[c] = want
	}

	return out, nil
}

// calledWorkflow は、scheduled-verify の `call-<c>` が呼ぶリポジトリの中の workflow の位置を返す。呼び出しの job が
// 無いか、リポジトリの中の workflow を呼ばなければ ErrTargets。
func calledWorkflow(verify workflowJobs, c string) (string, error) {
	caller, ok := verify.Jobs["call-"+c]
	if !ok {
		return "", xerrors.Wrapf(ErrTargets, "%s に検査 %s を呼ぶ job call-%s がありません", VerifyWorkflow, c, c)
	}
	called, ok := strings.CutPrefix(caller.Uses, "./")
	if !ok || !strings.HasPrefix(called, ".github/workflows/") {
		return "", xerrors.Wrapf(ErrTargets, "%s の call-%s がリポジトリの中の workflow を呼びません（%q）", VerifyWorkflow, c, caller.Uses)
	}

	return called, nil
}

// workflowJobNames は、workflow（called）の job の名前（jobNames）を辞書順で返す。読めない、job が無い、名前を
// 決められない、2つの job が同じ名前になる、は ErrTargets。
func workflowJobNames(fsys fs.FS, called string) ([]string, error) {
	w, err := readJobs(fsys, called)
	if err != nil {
		return nil, err
	}
	var want []string
	for id, j := range w.Jobs {
		var m *yaml.Node
		if j.Strategy != nil && !j.Strategy.Matrix.IsZero() {
			m = &j.Strategy.Matrix
		}
		names, err := jobNames(called, id, j.Name, m)
		if err != nil {
			return nil, err
		}
		want = append(want, names...)
	}
	slices.Sort(want)
	for i := 1; i < len(want); i++ {
		if want[i] == want[i-1] {
			return nil, xerrors.Wrapf(ErrTargets, "%s の2つの job が同じ名前 %q になります", called, want[i])
		}
	}

	return want, nil
}
