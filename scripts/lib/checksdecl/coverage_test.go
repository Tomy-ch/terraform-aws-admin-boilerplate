package checksdecl

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
		{"ファイルは当たらない glob で覆わない", []string{"mise.lock"}, PathInput("mise.toml"), false},
		{"ディレクトリは dir/** で覆う", []string{"scripts/egress/**"}, PathInput("scripts/egress/"), true},
		{"ディレクトリは dir/* で覆わない", []string{"scripts/egress/*"}, PathInput("scripts/egress/"), false},
		{"どこでもの名前は **/*字面 で覆う", []string{"**/*.tf"}, Input{Name: "*.tf", Kind: InputAnywhere, Target: ".tf"}, true},
		{"どこでもの名前は見本の名前で覆わない", []string{"**/x.tf"}, Input{Name: "*.tf", Kind: InputAnywhere, Target: ".tf"}, false},
		{"空の名前は覆わない", []string{"**"}, Input{Name: "空", Kind: InputAnywhere}, false},
		{"どこでものディレクトリは **/dir/** で覆う", []string{"**/.terraform/**"}, Input{Name: ".terraform", Kind: InputAnywhereTree, Target: ".terraform"}, true},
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
			File, ".github/workflows/pr-gate.yaml", ".github/workflows/x.yaml",
			".github/actions/setup-mise/", ".github/actions/upsert-pr-comment/", ".github/actions/go-modules/",
			"Makefile", ".makefiles/", "mise.toml", "mise.lock", "scripts/go.mod", "scripts/go.sum",
		), got)
	})

	t.Run("actions/setup-go を呼ぶなら go の module の宣言を返す", func(t *testing.T) {
		t.Parallel()
		repo := writeRepo(t, map[string]string{".github/workflows/x.yaml": "      - uses: actions/setup-go@abc # v7\n"})
		got, err := RunInputs(repo, "x.yaml")
		require.NoError(t, err)
		assert.Contains(t, got, PathInput("scripts/go.sum"))
		assert.NotContains(t, got, PathInput("mise.toml"))
		assert.NotContains(t, got, PathInput("Makefile"), "make を起動しない workflow は make の定義を読まない")
	})

	t.Run("workflow を読めなければ ErrCoverage", func(t *testing.T) {
		t.Parallel()
		_, err := RunInputs(t.TempDir(), "x.yaml")
		require.ErrorIs(t, err, ErrCoverage)
	})

	t.Run("呼ぶ action の定義が無ければ ErrCoverage", func(t *testing.T) {
		t.Parallel()
		repo := writeRepo(t, map[string]string{".github/workflows/x.yaml": "      - uses: ./.github/actions/none\n"})
		_, err := RunInputs(repo, "x.yaml")
		require.ErrorIs(t, err, ErrCoverage)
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

func TestGlobInputs(t *testing.T) {
	t.Parallel()

	t.Run("glob の記号が無ければファイル", func(t *testing.T) {
		t.Parallel()
		got, err := GlobInputs(t.TempDir(), "a/b.toml")
		require.NoError(t, err)
		assert.Equal(t, PathInputs("a/b.toml"), got)
	})

	t.Run("記号を含む segment より前のディレクトリの木", func(t *testing.T) {
		t.Parallel()
		got, err := GlobInputs(t.TempDir(), ".github/actions/**/action.yml")
		require.NoError(t, err)
		assert.Equal(t, PathInputs(".github/actions/"), got)
	})

	t.Run("直下の glob は、いま当たるファイル", func(t *testing.T) {
		t.Parallel()
		repo := writeRepo(t, map[string]string{"x-a.yaml": "", "y.yaml": ""})
		got, err := GlobInputs(repo, "x-*.yaml")
		require.NoError(t, err)
		assert.Equal(t, PathInputs("x-a.yaml"), got)
	})

	t.Run("解釈できない直下の glob は誤り", func(t *testing.T) {
		t.Parallel()
		_, err := GlobInputs(t.TempDir(), "[")
		require.ErrorIs(t, err, filepath.ErrBadPattern)
	})
}

func TestGoToolInputs(t *testing.T) {
	t.Parallel()

	assert.Equal(t, PathInputs("scripts/egress/", "scripts/lib/", "scripts/go.mod", "scripts/go.sum"), GoToolInputs("egress"))
}

func TestCheckInputs(t *testing.T) {
	t.Parallel()

	repo := writeRepo(t, map[string]string{".github/workflows/x.yaml": "steps: []\n"})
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

	wf := "steps:\n  - run: make c\n"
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
