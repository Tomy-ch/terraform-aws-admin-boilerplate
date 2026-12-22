package releaserecord

import (
	"io/fs"
	"path"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"terraform-aws-boilerplate/scripts/lib/releasecheckdecl"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// ErrTargets は、木から対象を数えられないこと。
var ErrTargets = xerrors.New("固定した commit の木から対象を数えられません")

// VerifyWorkflow は、記録が読む検査の run の workflow（リポジトリ直下からの位置）。宣言の検査ごとに `call-<検査>` の
// job で、検査の workflow を呼ぶ。
const VerifyWorkflow = ".github/workflows/scheduled-verify.yaml"

// ReadTargets は、fsys（固定した commit の木のリポジトリ直下）から、宣言の対象の usecase ごとの対象を数える。
// Terraform のディレクトリは、`.tf` を直下に持つディレクトリで、`.terraform` と `tests` の下を数えない
// （scripts/tf-gates の対象の数え方と同じ）。usecase を呼ぶ root は releasecheckdecl.CallingRoots が数える。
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
		return nil, xerrors.Wrapf(ErrTargets, "%s: %v", root, err)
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
			return false, xerrors.Wrapf(ErrTargets, "%s: %v", d, err)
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
		Uses string `yaml:"uses"`
		Name string `yaml:"name"`
	} `yaml:"jobs"`
}

func readJobs(fsys fs.FS, p string) (workflowJobs, error) {
	raw, err := fs.ReadFile(fsys, p)
	if err != nil {
		return workflowJobs{}, xerrors.Wrapf(ErrTargets, "%s: %v", p, err)
	}
	var w workflowJobs
	if err := yaml.Unmarshal(raw, &w); err != nil {
		return workflowJobs{}, xerrors.Wrapf(ErrTargets, "%s: %v", p, err)
	}
	if len(w.Jobs) == 0 {
		return workflowJobs{}, xerrors.Wrapf(ErrTargets, "%s に job がありません", p)
	}

	return w, nil
}

// checkJobs は、検査ごとに、scheduled-verify の `call-<検査>` が呼ぶ workflow の job の表示名（`name` があればそれ、
// 無ければ job の id）を辞書順で返す。呼び出しの job が無い、リポジトリの中の workflow を呼ばない、呼ばれる
// workflow に job が無い、は ErrTargets。
func checkJobs(fsys fs.FS, checks []string) (map[string][]string, error) {
	verify, err := readJobs(fsys, VerifyWorkflow)
	if err != nil {
		return nil, err
	}

	out := map[string][]string{}
	for _, c := range checks {
		caller, ok := verify.Jobs["call-"+c]
		if !ok {
			return nil, xerrors.Wrapf(ErrTargets, "%s に検査 %s を呼ぶ job call-%s がありません", VerifyWorkflow, c, c)
		}
		called, ok := strings.CutPrefix(caller.Uses, "./")
		if !ok || !strings.HasPrefix(called, ".github/workflows/") {
			return nil, xerrors.Wrapf(ErrTargets, "%s の call-%s がリポジトリの中の workflow を呼びません（%q）", VerifyWorkflow, c, caller.Uses)
		}
		w, err := readJobs(fsys, called)
		if err != nil {
			return nil, err
		}
		names := make([]string, 0, len(w.Jobs))
		for id, j := range w.Jobs {
			name := id
			if j.Name != "" {
				name = j.Name
			}
			names = append(names, name)
		}
		slices.Sort(names)
		out[c] = names
	}

	return out, nil
}
