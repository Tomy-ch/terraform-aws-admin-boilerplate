package checksdecl

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

// writeRepo は、files（リポジトリ直下からの path と中身）を持つ一時のリポジトリを作って返します。
func writeRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for p, body := range files {
		full := filepath.Join(dir, filepath.FromSlash(p))
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o750))
		require.NoError(t, os.WriteFile(full, []byte(body), 0o600))
	}
	return dir
}

func declOf(checks ...Check) Decl { return Decl{Checks: checks} }

func TestPathInput(t *testing.T) {
	t.Parallel()

	assert.Equal(t, Input{Name: "a/b", Kind: InputFile, Target: "a/b"}, PathInput("a/b"))
	assert.Equal(t, Input{Name: "a/b/", Kind: InputTree, Target: "a/b"}, PathInput("a/b/"))
}

func TestPathInputs(t *testing.T) {
	t.Parallel()

	assert.Equal(t, []Input{PathInput("x"), PathInput("d/")}, PathInputs("x", "d/"))
	assert.Empty(t, PathInputs())
}

func TestCovered(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		name  string
		paths []string
		in    Input
		want  bool
	}{
		{"ファイルは当たる glob で覆う", []string{"mise.toml"}, PathInput("mise.toml"), true},
		{"ファイルはワイルドカードの glob でも覆う", []string{"mise.*"}, PathInput("mise.lock"), true},
		{"ファイルは当たらない glob で覆わない", []string{"mise.lock"}, PathInput("mise.toml"), false},
		{"ディレクトリは dir/** で覆う", []string{"scripts/toolchain/egress/**"}, PathInput("scripts/toolchain/egress/"), true},
		{"ディレクトリは dir/* で覆わない", []string{"scripts/toolchain/egress/*"}, PathInput("scripts/toolchain/egress/"), false},
		{"どこでもの名前は **/*字面 で覆う", []string{"**/*.tf"}, Input{Name: "*.tf", Kind: InputAnywhere, Target: ".tf"}, true},
		{"どこでもの名前は見本の名前で覆わない", []string{"**/x.tf"}, Input{Name: "*.tf", Kind: InputAnywhere, Target: ".tf"}, false},
		{"空の名前は覆わない", []string{"**"}, Input{Name: "空", Kind: InputAnywhere}, false},
		{"どこでものディレクトリは **/dir/** で覆う", []string{"**/.terraform/**"}, Input{Name: ".terraform", Kind: InputAnywhereTree, Target: ".terraform"}, true},
		{"直下の glob は同じ glob で覆う", []string{"x-*.yaml"}, GlobInput("x-*.yaml"), true},
		{"直下の glob は ** で覆う", []string{"**"}, GlobInput("x-*.yaml"), true},
		{"直下の glob は、いま当たるファイルだけでは覆わない", []string{"x-a.yaml"}, GlobInput("x-*.yaml"), false},
		{"知らない形は覆わない", []string{"**"}, Input{Name: "?", Kind: InputKind(99), Target: "x"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, Covered(c.paths, c.in))
		})
	}
}

func TestUncovered(t *testing.T) {
	t.Parallel()

	inputs := PathInputs("a", "b/", "a")

	t.Run("覆わない入力だけを、名前の重複を除いて返す", func(t *testing.T) {
		t.Parallel()
		got, err := Uncovered(declOf(Check{Name: "c", Paths: []string{"x"}}), "c", inputs)
		require.NoError(t, err)
		assert.Equal(t, PathInputs("a", "b/"), got)
	})

	t.Run("paths が空なら常に走るので覆う", func(t *testing.T) {
		t.Parallel()
		got, err := Uncovered(declOf(Check{Name: "c", Paths: []string{}}), "c", inputs)
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("検査が宣言に無ければ ErrCoverage", func(t *testing.T) {
		t.Parallel()
		_, err := Uncovered(declOf(Check{Name: "other"}), "c", inputs)
		require.ErrorIs(t, err, ErrCoverage)
	})

	t.Run("入力が0件なら ErrCoverage（確かめる相手が無い）", func(t *testing.T) {
		t.Parallel()
		_, err := Uncovered(declOf(Check{Name: "c", Paths: []string{"**"}}), "c", nil)
		require.ErrorIs(t, err, ErrCoverage)
	})
}

func TestCoverageError(t *testing.T) {
	t.Parallel()

	t.Run("すべて覆えば nil", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, CoverageError(declOf(Check{Name: "c", Paths: []string{"a", "b/**"}}), "c", PathInputs("a", "b/")))
	})

	t.Run("覆わない入力を名指して ErrCoverage", func(t *testing.T) {
		t.Parallel()
		err := CoverageError(declOf(Check{Name: "c", Paths: []string{"a"}}), "c", PathInputs("a", "b/"))
		require.ErrorIs(t, err, ErrCoverage)
		assert.Contains(t, err.Error(), "b/")
		assert.NotContains(t, err.Error(), "a・")
	})

	t.Run("検査が無いことを ErrCoverage で返す", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, CoverageError(declOf(), "c", PathInputs("a")), ErrCoverage)
	})
}

func TestRunInputs(t *testing.T) {
	t.Parallel()

	t.Run("gate の定義・workflow・入れ子の action・版の宣言を返す", func(t *testing.T) {
		t.Parallel()
		repo := writeRepo(t, map[string]string{
			".github/workflows/x.yaml":                      "jobs:\n  a:\n    steps:\n      - run: make x RUNNER_MODE=host\n      - uses: ./.github/actions/setup-mise\n      - name: c\n        uses: './.github/actions/upsert-pr-comment' # 注記\n",
			".github/actions/setup-mise/action.yaml":        "runs:\n  steps:\n    - uses: ./.github/actions/go-modules\n",
			".github/actions/go-modules/action.yml":         "runs: {}\n",
			".github/actions/upsert-pr-comment/action.yaml": "runs:\n  steps:\n    - uses: ./.github/actions/setup-mise\n",
		})
		got, err := RunInputs(repo, "x.yaml")
		require.NoError(t, err)
		assert.Equal(t, PathInputs(
			File, ".github/workflows/x.yaml",
			".github/actions/setup-mise/", ".github/actions/upsert-pr-comment/", ".github/actions/go-modules/",
			"Makefile", ".makefiles/", "mise.toml", "mise.lock", "scripts/go.mod", "scripts/go.sum",
		), got)
	})

	t.Run("actions/setup-go を呼ぶなら go の module の宣言を返す", func(t *testing.T) {
		t.Parallel()
		repo := writeRepo(t, map[string]string{".github/workflows/x.yaml": "jobs:\n  a:\n    steps:\n      - uses: actions/setup-go@abc # v7\n      - run: |\n          # make はコメントでは起動しない\n          echo make-ish\n"})
		got, err := RunInputs(repo, "x.yaml")
		require.NoError(t, err)
		assert.Contains(t, got, PathInput("scripts/go.sum"))
		assert.NotContains(t, got, PathInput("mise.toml"))
		assert.NotContains(t, got, PathInput("Makefile"), "make を起動しない workflow は make の定義を読まない")
	})

	t.Run("job が呼ぶ再利用の workflow と、path の付いた make の起動を辿る", func(t *testing.T) {
		t.Parallel()
		repo := writeRepo(t, map[string]string{
			".github/workflows/x.yaml": "jobs:\n  a:\n    uses: ./.github/workflows/y.yaml\n",
			".github/workflows/y.yaml": "jobs:\n  b:\n    steps:\n      - run: /usr/bin/make y\n",
		})
		got, err := RunInputs(repo, "x.yaml")
		require.NoError(t, err)
		assert.Contains(t, got, PathInput(".github/workflows/y.yaml"))
		assert.Contains(t, got, PathInput("Makefile"))
	})

	t.Run("折り畳みの uses も読む", func(t *testing.T) {
		t.Parallel()
		repo := writeRepo(t, map[string]string{
			".github/workflows/x.yaml":     "jobs:\n  a:\n    steps:\n      - uses: >-\n          ./.github/actions/a\n",
			".github/actions/a/action.yml": "runs:\n  using: composite\n  steps: []\n",
		})
		got, err := RunInputs(repo, "x.yaml")
		require.NoError(t, err)
		assert.Contains(t, got, PathInput(".github/actions/a/"))
	})

	t.Run("workflow を読めなければ ErrCoverage", func(t *testing.T) {
		t.Parallel()
		_, err := RunInputs(t.TempDir(), "x.yaml")
		require.ErrorIs(t, err, ErrCoverage)
	})

	t.Run("job の無い workflow は ErrCoverage", func(t *testing.T) {
		t.Parallel()
		repo := writeRepo(t, map[string]string{".github/workflows/x.yaml": "on: push\n"})
		_, err := RunInputs(repo, "x.yaml")
		require.ErrorIs(t, err, ErrCoverage)
	})

	t.Run("YAML として読めなければ ErrCoverage", func(t *testing.T) {
		t.Parallel()
		repo := writeRepo(t, map[string]string{".github/workflows/x.yaml": "jobs: [\n"})
		_, err := RunInputs(repo, "x.yaml")
		require.ErrorIs(t, err, ErrCoverage)
	})

	t.Run("uses が文字列でなければ ErrCoverage", func(t *testing.T) {
		t.Parallel()
		repo := writeRepo(t, map[string]string{".github/workflows/x.yaml": "jobs:\n  a:\n    steps:\n      - uses: [a]\n"})
		_, err := RunInputs(repo, "x.yaml")
		require.ErrorIs(t, err, ErrCoverage)
	})

	t.Run("呼ぶ action の定義が無ければ ErrCoverage", func(t *testing.T) {
		t.Parallel()
		repo := writeRepo(t, map[string]string{".github/workflows/x.yaml": "jobs:\n  a:\n    steps:\n      - uses: ./.github/actions/none\n"})
		_, err := RunInputs(repo, "x.yaml")
		require.ErrorIs(t, err, ErrCoverage)
		assert.Contains(t, err.Error(), ".github/actions/none に action.yaml も action.yml もありません")
	})
}

func Test_actionFile(t *testing.T) {
	t.Parallel()

	repo := writeRepo(t, map[string]string{".github/actions/a/action.yml": "", ".github/actions/b/action.yaml": "", ".github/actions/b/action.yml": ""})
	got, err := actionFile(repo, ".github/actions/a")
	require.NoError(t, err)
	assert.Equal(t, ".github/actions/a/action.yml", got)
	got, err = actionFile(repo, ".github/actions/b")
	require.NoError(t, err)
	assert.Equal(t, ".github/actions/b/action.yaml", got)
	_, err = actionFile(repo, ".github/actions/c")
	require.ErrorIs(t, err, ErrCoverage)
}

func TestGlobInput(t *testing.T) {
	t.Parallel()

	assert.Equal(t, PathInput("a/b.toml"), GlobInput("a/b.toml"), "glob の記号が無ければファイル")
	assert.Equal(t, PathInput(".github/actions/"), GlobInput(".github/actions/**/action.yml"), "記号を含む segment より前のディレクトリの木")
	assert.Equal(t, Input{Name: "x-*.yaml", Kind: InputGlob, Target: "x-*.yaml"}, GlobInput("x-*.yaml"), "直下の glob は glob そのもの")
}

func TestGoToolInputs(t *testing.T) {
	t.Parallel()

	assert.Equal(t, PathInputs("scripts/toolchain/egress/", "scripts/lib/", "scripts/go.mod", "scripts/go.sum"), GoToolInputs("toolchain/egress"))
}

func TestCheckInputs(t *testing.T) {
	t.Parallel()

	repo := writeRepo(t, map[string]string{".github/workflows/x.yaml": "jobs:\n  a:\n    steps: []\n"})
	decl := declOf(Check{Name: "c", Workflow: "x.yaml"})

	got, err := CheckInputs(repo, decl, "c", PathInput("tool.toml"))
	require.NoError(t, err)
	assert.Contains(t, got, PathInput(".github/workflows/x.yaml"))
	assert.Equal(t, PathInput("tool.toml"), got[len(got)-1])

	_, err = CheckInputs(repo, decl, "none")
	require.ErrorIs(t, err, ErrCoverage)
}

func TestReadDecl(t *testing.T) {
	t.Parallel()

	repo := writeRepo(t, map[string]string{File: validDecl})
	d, err := ReadDecl(repo)
	require.NoError(t, err)
	assert.Len(t, d.Checks, 4)

	_, err = ReadDecl(t.TempDir())
	require.ErrorIs(t, err, ErrDecl)
}

func TestCheckCoverage(t *testing.T) {
	t.Parallel()

	wf := "jobs:\n  a:\n    steps:\n      - run: make c\n"
	body := func(paths string) string {
		return `{"checks": [{"name": "c", "workflow": "x.yaml", "paths": ` + paths + `, "scope": "tree", "required": true}]}`
	}

	t.Run("gate の定義と道具の入力を覆えば nil", func(t *testing.T) {
		t.Parallel()
		repo := writeRepo(t, map[string]string{
			".github/workflows/x.yaml": wf,
			File:                       body(`[".github/settings/checks.json", ".github/workflows/**", "Makefile", ".makefiles/**", "tool.toml"]`),
		})
		require.NoError(t, CheckCoverage(repo, "c", PathInput("tool.toml")))
	})

	t.Run("道具の入力を覆わなければ ErrCoverage", func(t *testing.T) {
		t.Parallel()
		repo := writeRepo(t, map[string]string{
			".github/workflows/x.yaml": wf,
			File:                       body(`[".github/settings/checks.json", ".github/workflows/**", "Makefile", ".makefiles/**"]`),
		})
		err := CheckCoverage(repo, "c", PathInput("tool.toml"))
		require.ErrorIs(t, err, ErrCoverage)
		assert.Contains(t, err.Error(), "tool.toml")
	})

	t.Run("gate の定義を覆わなければ ErrCoverage", func(t *testing.T) {
		t.Parallel()
		repo := writeRepo(t, map[string]string{
			".github/workflows/x.yaml": wf,
			File:                       body(`[".github/workflows/**", "tool.toml"]`),
		})
		err := CheckCoverage(repo, "c", PathInput("tool.toml"))
		require.ErrorIs(t, err, ErrCoverage)
		assert.Contains(t, err.Error(), "Makefile")
	})

	t.Run("workflow のパスは自分のファイルだけを覆えば足りる", func(t *testing.T) {
		t.Parallel()
		repo := writeRepo(t, map[string]string{
			".github/workflows/x.yaml": wf,
			File:                       body(`[".github/settings/checks.json", ".github/workflows/x.yaml", "Makefile", ".makefiles/**"]`),
		})
		require.NoError(t, CheckCoverage(repo, "c"))
	})

	t.Run("検査の宣言だけを覆わなければ、それを名指す ErrCoverage", func(t *testing.T) {
		t.Parallel()
		repo := writeRepo(t, map[string]string{
			".github/workflows/x.yaml": wf,
			File:                       body(`[".github/workflows/x.yaml", "Makefile", ".makefiles/**"]`),
		})
		err := CheckCoverage(repo, "c")
		require.ErrorIs(t, err, ErrCoverage)
		assert.Contains(t, err.Error(), File)
	})

	t.Run("宣言を読めなければ ErrDecl", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, CheckCoverage(t.TempDir(), "c"), ErrDecl)
	})

	t.Run("workflow を読めなければ ErrCoverage", func(t *testing.T) {
		t.Parallel()
		repo := writeRepo(t, map[string]string{File: body(`["**"]`)})
		require.ErrorIs(t, CheckCoverage(repo, "c", PathInput("x")), ErrCoverage)
	})
}

func TestAlwaysRunFindings(t *testing.T) {
	t.Parallel()

	all := func(extra ...Check) Decl {
		var cs []Check
		for _, a := range AlwaysRun {
			cs = append(cs, Check{Name: a.Name, Paths: []string{}})
		}
		return declOf(append(cs, extra...)...)
	}

	t.Run("理由を持つ空の paths と、paths を持つ検査は通す", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, AlwaysRunFindings(all(Check{Name: "go-lint", Paths: []string{"**/*.go"}})))
	})

	t.Run("理由の無い空の paths を落とす", func(t *testing.T) {
		t.Parallel()
		got := AlwaysRunFindings(all(Check{Name: "new-check", Paths: []string{}}))
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "new-check")
	})

	t.Run("常に走らせる検査が paths を持てば落とす", func(t *testing.T) {
		t.Parallel()
		d := all()
		for i := range d.Checks {
			if d.Checks[i].Name == "hygiene" {
				d.Checks[i].Paths = []string{"**/*.md"}
			}
		}
		got := AlwaysRunFindings(d)
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "hygiene")
	})

	t.Run("一覧の検査が宣言に無ければ落とす", func(t *testing.T) {
		t.Parallel()
		got := AlwaysRunFindings(declOf())
		assert.Len(t, got, len(AlwaysRun))
	})
}

func Test_scalar(t *testing.T) {
	t.Parallel()

	got, err := scalar("f", &yaml.Node{}, "uses")
	require.NoError(t, err)
	assert.Empty(t, got, "欄が無ければ空")
	got, err = scalar("f", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "./a"}, "uses")
	require.NoError(t, err)
	assert.Equal(t, "./a", got)
	_, err = scalar("f", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: "1"}, "uses")
	require.ErrorIs(t, err, ErrCoverage)
	_, err = scalar("f", &yaml.Node{Kind: yaml.SequenceNode}, "uses")
	require.ErrorIs(t, err, ErrCoverage)
}

func Test_readSteps(t *testing.T) {
	t.Parallel()

	str := func(v string) yaml.Node { return yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v} }
	job := str("./.github/workflows/y.yaml")
	got, err := readSteps("f", []step{
		{Uses: str("./.github/actions/a/")},
		{Uses: str("actions/setup-go@x")},
		{Run: str("echo a\n# make b\nmake c")},
	}, []*yaml.Node{&job})
	require.NoError(t, err)
	assert.Equal(t, runFacts{uses: []string{".github/workflows/y.yaml", ".github/actions/a"}, usesGo: true, usesMk: true}, got)

	got, err = readSteps("f", []step{{Run: str("# make b\necho remake")}}, nil)
	require.NoError(t, err)
	assert.False(t, got.usesMk, "コメントの行と語の一部の make は起動ではない")

	_, err = readSteps("f", []step{{Run: yaml.Node{Kind: yaml.SequenceNode}}}, nil)
	require.ErrorIs(t, err, ErrCoverage)
}

func Test_readRunFile(t *testing.T) {
	t.Parallel()

	repo := writeRepo(t, map[string]string{
		".github/workflows/x.yaml":     "jobs:\n  a:\n    steps:\n      - run: make x\n",
		".github/actions/a/action.yml": "runs:\n  using: node20\n  main: index.js\n",
		".github/actions/b/action.yml": "runs: [\n",
	})
	got, err := readRunFile(repo, ".github/workflows/x.yaml", true)
	require.NoError(t, err)
	assert.True(t, got.usesMk)

	got, err = readRunFile(repo, ".github/actions/a/action.yml", false)
	require.NoError(t, err)
	assert.Equal(t, runFacts{}, got, "composite でない action は step を持たない")

	_, err = readRunFile(repo, ".github/actions/b/action.yml", false)
	require.ErrorIs(t, err, ErrCoverage)
	_, err = readRunFile(repo, ".github/workflows/none.yaml", true)
	require.ErrorIs(t, err, ErrCoverage)
}

func Test_alwaysRunFindings(t *testing.T) {
	t.Parallel()

	decl := declOf(Check{Name: "a", Paths: []string{}})
	assert.Empty(t, alwaysRunFindings(decl, []AlwaysRunCheck{{Name: "a", Reason: "全体を読む"}}))
	got := alwaysRunFindings(decl, []AlwaysRunCheck{{Name: "a", Reason: " \t"}})
	require.Len(t, got, 1)
	assert.Contains(t, got[0], "検査 a の理由が空です")
	for _, a := range AlwaysRun {
		assert.NotEmpty(t, strings.TrimSpace(a.Reason), a.Name)
	}
}

func Test_runWalk_visit(t *testing.T) {
	t.Parallel()

	newWalk := func(repo string) *runWalk {
		return &runWalk{repo: repo, seen: map[string]bool{}}
	}

	t.Run("再利用の workflow はファイルとして加え、workflow として読む定義に積む", func(t *testing.T) {
		t.Parallel()
		w := newWalk(t.TempDir())
		require.NoError(t, w.visit(".github/workflows/r.yaml"))
		assert.Equal(t, []string{".github/workflows/r.yaml"}, w.ps)
		assert.Equal(t, []runFile{{".github/workflows/r.yaml", true}}, w.queue)
	})

	t.Run("action はディレクトリとして加え、定義ファイルを積み、setup-mise と go-modules を覚える", func(t *testing.T) {
		t.Parallel()
		repo := writeRepo(t, map[string]string{
			".github/actions/setup-mise/action.yaml": "runs: {}\n",
			".github/actions/go-modules/action.yml":  "runs: {}\n",
		})
		w := newWalk(repo)
		require.NoError(t, w.visit(".github/actions/setup-mise"))
		assert.True(t, w.usesMise)
		assert.False(t, w.usesGo, "setup-mise の訪問は go-modules を覚えない")
		require.NoError(t, w.visit(".github/actions/go-modules"))
		assert.Equal(t, []string{".github/actions/setup-mise/", ".github/actions/go-modules/"}, w.ps)
		assert.Equal(t, []runFile{{".github/actions/setup-mise/action.yaml", false}, {".github/actions/go-modules/action.yml", false}}, w.queue)
		assert.True(t, w.usesMise)
		assert.True(t, w.usesGo)
	})

	t.Run("辿った呼び先は2度加えない", func(t *testing.T) {
		t.Parallel()
		w := newWalk(t.TempDir())
		require.NoError(t, w.visit(".github/workflows/r.yaml"))
		require.NoError(t, w.visit(".github/workflows/r.yaml"))
		assert.Len(t, w.ps, 1)
		assert.Len(t, w.queue, 1)
	})

	t.Run("action の定義ファイルが無ければ ErrCoverage", func(t *testing.T) {
		t.Parallel()
		err := newWalk(t.TempDir()).visit(".github/actions/missing")
		require.ErrorIs(t, err, ErrCoverage)
		assert.Contains(t, err.Error(), ".github/actions/missing")
	})
}
