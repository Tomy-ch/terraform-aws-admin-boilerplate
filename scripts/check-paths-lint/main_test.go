package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/checksdecl"
	"terraform-aws-boilerplate/scripts/lib/lintreport"
	"terraform-aws-boilerplate/scripts/lib/testenv"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

func TestMain(m *testing.M) {
	os.Exit(testenv.RunGitIsolated(m))
}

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

// alwaysRunChecks は、checksdecl.AlwaysRun の検査を paths が空で並べた宣言の JSON の項目です。
func alwaysRunChecks() string {
	var b bytes.Buffer
	for _, a := range checksdecl.AlwaysRun {
		b.WriteString(`{"name": "` + a.Name + `", "workflow": "x.yaml", "paths": [], "scope": "tree", "required": true},`)
	}
	return b.String()
}

// fixture は、検査 ext を1つ持つ宣言と workflow と make の定義のリポジトリを返します。
func fixture(t *testing.T, paths string) string {
	t.Helper()
	return writeRepo(t, map[string]string{
		checksdecl.File:              `{"checks": [` + alwaysRunChecks() + `{"name": "ext", "workflow": "ext.yaml", "paths": ` + paths + `, "scope": "tree", "required": true}]}`,
		".github/workflows/ext.yaml": "jobs:\n  a:\n    steps:\n      - run: make ext\n",
		"ext.mk":                     "ext:\n\tscan --config .ext.yaml dir\n",
	})
}

var extCheck = external{
	check:   "ext",
	recipes: []recipe{{"ext.mk", "ext", "scan --config .ext.yaml dir"}},
	inputs: func(tracked []string) []checksdecl.Input {
		return append(checksdecl.PathInputs("dir/"), present(tracked, []string{".ext.yaml", "ext.yml"})...)
	},
}

const covering = `[".github/settings/checks.json", ".github/workflows/**", "Makefile", ".makefiles/**", "dir/**", ".ext.yaml"]`

func Test_isTrivyLock(t *testing.T) {
	t.Parallel()

	for base, want := range map[string]bool{
		"go.mod": true, "pnpm-lock.yaml": true, "requirements.txt": true, "pylock.toml": true,
		"pylock.graphify.toml": true, "x.egg": true,
		"requirements-dev.txt": false, "graphify.in": false, "package.json": false,
		"pylock..toml": false, "pylock.a.b.toml": false, "pylock.toml.bak": false,
	} {
		t.Run(base, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, isTrivyLock(base))
		})
	}
}

func Test_present(t *testing.T) {
	t.Parallel()

	assert.Equal(t, checksdecl.PathInputs(".github/zizmor.yml"), present([]string{"a", ".github/zizmor.yml"}, zizmorConfigs))
	assert.Empty(t, present([]string{"a"}, zizmorConfigs))
}

func Test_byName(t *testing.T) {
	t.Parallel()

	got := byName([]string{"scripts/go.mod", "docs/go.mod.md", "python/pylock.graphify.toml"}, isTrivyLock)
	assert.Equal(t, checksdecl.PathInputs("scripts/go.mod", "python/pylock.graphify.toml"), got)
}

func Test_gitLsFiles(t *testing.T) {
	t.Parallel()

	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git がありません")
	}

	t.Run("追跡しているファイルを返す", func(t *testing.T) {
		t.Parallel()
		repo := writeRepo(t, map[string]string{"a.txt": "a", "d/b.txt": "b"})
		for _, args := range [][]string{{"init", "-q"}, {"add", "."}} {
			cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", repo}, args...)...)
			require.NoError(t, cmd.Run())
		}
		got, err := gitLsFiles(repo)
		require.NoError(t, err)
		assert.ElementsMatch(t, []string{"a.txt", "d/b.txt"}, got)
	})

	t.Run("追跡しているファイルが0件なら errUnreadable", func(t *testing.T) {
		t.Parallel()
		repo := t.TempDir()
		require.NoError(t, exec.CommandContext(t.Context(), "git", "-C", repo, "init", "-q").Run())
		_, err := gitLsFiles(repo)
		require.ErrorIs(t, err, errUnreadable)
	})

	t.Run("リポジトリでなければ errUnreadable", func(t *testing.T) {
		t.Parallel()
		_, err := gitLsFiles(filepath.Join(t.TempDir(), "none"))
		require.ErrorIs(t, err, errUnreadable)
	})
}

func Test_countEmpty(t *testing.T) {
	t.Parallel()

	d := checksdecl.Decl{Checks: []checksdecl.Check{{Name: "a", Paths: []string{}}, {Name: "b", Paths: []string{"x"}}, {Name: "c"}}}
	assert.Equal(t, 2, countEmpty(d))
}

func Test_judge(t *testing.T) {
	t.Parallel()

	tracked := []string{"dir/a", ".ext.yaml"}
	judgeOf := func(t *testing.T, repo string, tr []string) ([]string, error) {
		t.Helper()
		decl, err := checksdecl.ReadDecl(repo)
		require.NoError(t, err)
		f, err := judge(repo, decl, tr, []external{extCheck})
		msgs := make([]string, 0, len(f))
		for _, x := range f {
			msgs = append(msgs, x.Message)
		}
		return msgs, err
	}

	t.Run("paths が入力を覆えば違反なし", func(t *testing.T) {
		t.Parallel()
		got, err := judgeOf(t, fixture(t, covering), tracked)
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("走査器の入力を覆わなければ落とす", func(t *testing.T) {
		t.Parallel()
		got, err := judgeOf(t, fixture(t, `[".github/settings/checks.json", ".github/workflows/**", "Makefile", ".makefiles/**", ".ext.yaml"]`), tracked)
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "dir/")
	})

	t.Run("木に在る候補の名前を覆わなければ落とす", func(t *testing.T) {
		t.Parallel()
		got, err := judgeOf(t, fixture(t, covering), append(tracked, "ext.yml"))
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "ext.yml")
	})

	t.Run("workflow の入力を覆わなければ落とす", func(t *testing.T) {
		t.Parallel()
		got, err := judgeOf(t, fixture(t, `["dir/**", ".ext.yaml"]`), tracked)
		require.NoError(t, err)
		assert.NotEmpty(t, got)
		assert.Contains(t, got[0], ".github/settings/checks.json")
	})

	t.Run("make の字面が前提から外れれば落とす", func(t *testing.T) {
		t.Parallel()
		repo := fixture(t, covering)
		require.NoError(t, os.WriteFile(filepath.Join(repo, "ext.mk"), []byte("ext:\n\tscan dir other\n"), 0o600))
		got, err := judgeOf(t, repo, tracked)
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "前提が崩れています")
	})

	t.Run("理由の無い空の paths を落とす", func(t *testing.T) {
		t.Parallel()
		got, err := judgeOf(t, fixture(t, `[]`), tracked)
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "検査 ext の paths が空です")
	})

	t.Run("走査器の入力が0件なら errUnreadable", func(t *testing.T) {
		t.Parallel()
		repo := fixture(t, covering)
		decl, err := checksdecl.ReadDecl(repo)
		require.NoError(t, err)
		none := extCheck
		none.inputs = func([]string) []checksdecl.Input { return nil }
		_, err = judge(repo, decl, tracked, []external{none})
		require.ErrorIs(t, err, errUnreadable)
	})

	t.Run("make の定義を読めなければ errUnreadable", func(t *testing.T) {
		t.Parallel()
		repo := fixture(t, covering)
		require.NoError(t, os.Remove(filepath.Join(repo, "ext.mk")))
		_, err := judgeOf(t, repo, tracked)
		require.ErrorIs(t, err, errUnreadable)
	})

	t.Run("workflow を読めなければ errUnreadable", func(t *testing.T) {
		t.Parallel()
		repo := fixture(t, covering)
		require.NoError(t, os.Remove(filepath.Join(repo, ".github/workflows/ext.yaml")))
		_, err := judgeOf(t, repo, tracked)
		require.ErrorIs(t, err, errUnreadable)
	})
}

func Test_run(t *testing.T) {
	t.Parallel()

	ls := func(tracked ...string) lsFunc {
		return func(string) ([]string, error) { return tracked, nil }
	}

	t.Run("宣言を読めなければ errUnreadable", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		err := run([]string{"-repo", t.TempDir()}, &out, ls("a"), []external{extCheck})
		require.ErrorIs(t, err, errUnreadable)
	})

	t.Run("一覧を得られなければその誤りを返す", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		repo := fixture(t, covering)
		err := run([]string{"-repo", repo}, &out, func(string) ([]string, error) { return nil, xerrors.Wrap(errUnreadable, "x") }, []external{extCheck})
		require.ErrorIs(t, err, errUnreadable)
	})

	t.Run("違反があれば件数とともに errFindings", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		repo := fixture(t, `[]`)
		require.NoError(t, os.WriteFile(filepath.Join(repo, "ext.mk"), []byte("ext:\n\tscan other\n"), 0o600))
		err := run([]string{"-repo", repo}, &out, ls("dir/a"), []external{extCheck})
		require.ErrorIs(t, err, errFindings)
		assert.Contains(t, out.String(), "❌ check-paths-lint: 2 件\n")
		assert.Contains(t, out.String(), "検査 ext の paths が空です")
		assert.Contains(t, out.String(), "target ext の recipe に")
	})

	t.Run("違反が無ければ成功を報告する", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		repo := fixture(t, covering)
		require.NoError(t, run([]string{"-repo", repo}, &out, ls("dir/a", ".ext.yaml"), []external{extCheck}))
		assert.Contains(t, out.String(), "✅ check-paths-lint")
	})

	t.Run("余分な flag は誤り", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		require.Error(t, run([]string{"-none"}, &out, ls("a"), []external{extCheck}))
	})
}

func Test_externals(t *testing.T) {
	t.Parallel()

	// 本物の木に対して、各検査の make の字面が前提のままで、paths が入力を覆うことを確かめる。
	repo, err := filepath.Abs("../..")
	require.NoError(t, err)
	decl, err := checksdecl.ReadDecl(repo)
	require.NoError(t, err)
	tracked, err := gitLsFiles(repo)
	require.NoError(t, err)

	t.Run("登録は、道具の外の走査器の検査と versions-check の候補である", func(t *testing.T) {
		t.Parallel()
		names := make([]string, 0, len(externals))
		for _, e := range externals {
			names = append(names, e.check)
		}
		// sample:replace-begin
		assert.ElementsMatch(t, []string{"docker-lint", "zizmor", "trivy-fs", "versions-check", "dependency-review"}, names)
		// sample:replace-with
		// = assert.ElementsMatch(t, []string{"docker-lint", "zizmor", "trivy-fs", "versions-check"}, names)
		// sample:replace-end
	})

	t.Run("本物の木で、前提のとおりで paths が入力を覆う", func(t *testing.T) {
		t.Parallel()
		f, err := judge(repo, decl, tracked, externals)
		require.NoError(t, err)
		for _, x := range f {
			t.Errorf("%s: %s", x.File, x.Message)
		}
	})

	// 木に無い候補の名前を足すと、本物の登録の、その候補を読む検査がそれを名指して落とす。
	for _, c := range []struct{ cand, check, want string }{
		{".mise.toml", "versions-check", ".mise.toml"},
		{".dockerignore", "versions-check", ".dockerignore"},
		{".mise/conf.d/a.toml", "versions-check", ".mise/conf.d/"},
		{"zizmor.yaml", "zizmor", "zizmor.yaml"},
		{"trivy.yaml", "trivy-fs", "trivy.yaml"},
		{".trivyignore", "trivy-fs", ".trivyignore"},
		{"x/uv.lock", "trivy-fs", "x/uv.lock"},
		{"web/yarn.lock", "trivy-fs", "web/"},
		{"x/requirements.txt", "trivy-fs", "x/requirements.txt"},
		// sample:begin
		{"x/requirements.txt", "dependency-review", "x/requirements.txt"},
		// sample:end
	} {
		t.Run("候補 "+c.cand+" を足すと "+c.check+" が落ちる", func(t *testing.T) {
			t.Parallel()
			f, err := judge(repo, decl, append(slices.Clone(tracked), c.cand), externals)
			require.NoError(t, err)
			prefix := "検査 " + c.check + " の走査器が読む " + c.want + " の変化"
			assert.True(t, slices.ContainsFunc(f, func(x lintreport.Finding) bool { return strings.HasPrefix(x.Message, prefix) }), "%s を探す: %v", prefix, f)
		})
	}

	t.Run("本物の versions-check の登録は、起動の行に target を足すと落とす", func(t *testing.T) {
		t.Parallel()
		i := slices.IndexFunc(externals, func(e external) bool { return e.check == "versions-check" })
		require.GreaterOrEqual(t, i, 0)
		e := externals[i]
		require.Len(t, e.runLines, 1)
		files := map[string]string{}
		for _, f := range append(makeFiles(tracked), e.runLines[0].file) {
			raw, err := os.ReadFile(filepath.Join(repo, filepath.FromSlash(f)))
			require.NoError(t, err)
			files[f] = string(raw)
		}
		ok := writeRepo(t, files)
		got, err := premiseFindings(ok, makeFiles(tracked), e)
		require.NoError(t, err)
		assert.Empty(t, got, "写した木では前提のとおり")

		wf := e.runLines[0].file
		// 前提の字面を部分として残したまま、後ろに target を足す。
		files[wf] = strings.Replace(files[wf], " RUNNER_MODE=host 2>&1", " RUNNER_MODE=host md-lint 2>&1", 1)
		require.Contains(t, files[wf], " RUNNER_MODE=host md-lint 2>&1", "起動の行を書き換えられた")
		bad := writeRepo(t, files)
		got, err = premiseFindings(bad, makeFiles(tracked), e)
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, wf, got[0].File)
	})
}

func Test_workflowRuns(t *testing.T) {
	t.Parallel()

	got, err := workflowRuns("w", "jobs:\n  b:\n    steps:\n      - name: make t\n        run: echo b\n  a:\n    steps:\n      - uses: x\n      - run: make t\n")
	require.NoError(t, err)
	assert.Equal(t, []string{"make t", "echo b"}, got, "job の名前の順に run だけを返し、name の字面は返さない")

	_, err = workflowRuns("w", "jobs: [\n")
	require.ErrorIs(t, err, errUnreadable)
	_, err = workflowRuns("w", "jobs:\n  a:\n    steps:\n      - run: [x]\n")
	require.ErrorIs(t, err, errUnreadable)
}

func Test_trivyInputs(t *testing.T) {
	t.Parallel()

	got := trivyInputs([]string{"scripts/go.mod", "web/yarn.lock", "web/package.json", "trivy.yaml", "README.md"})
	assert.Equal(t, checksdecl.PathInputs("scripts/go.mod", "web/yarn.lock", "web/", "trivy.yaml"), got)

	root := trivyInputs([]string{"yarn.lock"})
	assert.Contains(t, root, checksdecl.Input{Name: "直下の yarn.lock の隣（リポジトリの全体）", Kind: checksdecl.InputGlob, Target: "**"},
		"直下の yarn.lock の隣はリポジトリの全体で、** だけが覆う")
}

func Test_versionsCandidates(t *testing.T) {
	t.Parallel()

	got := versionsCandidates([]string{"mise.toml", ".dockerignore", ".mise/conf.d/a.toml", "x"})
	assert.Equal(t, checksdecl.PathInputs("mise.toml", ".dockerignore", ".mise/conf.d/"), got)
}

func Test_recipeLines(t *testing.T) {
	t.Parallel()

	raw := "a:\n\t@one\n\n# 注記\n\ttwo\nV := x\n\tnot-a\nb: a\n\tthree\n# a:\n"
	got, found := recipeLines(raw, "a")
	assert.True(t, found)
	assert.Equal(t, []string{"one", "two"}, got, "空行とコメントは recipe を終わらせず、宣言で終わる")

	got, _ = recipeLines("a:\n\tone\n# 続くコメント \\\n\tin-comment \\\n\talso-comment\n\ttwo\n", "a")
	assert.Equal(t, []string{"one", "two"}, got, "\\ で続くコメントの中の行は recipe に数えない")
	_, found = recipeLines(raw, "c")
	assert.False(t, found)
}

func Test_assignRe(t *testing.T) {
	t.Parallel()

	re := assignRe("X_Y")
	for _, l := range []string{"X_Y := a", "X_Y=a", "override X_Y += b", "export X_Y ?= c", "  X_Y ::= d", "t: X_Y := e", "%.o: override X_Y = f", "t: private X_Y := g"} {
		assert.True(t, re.MatchString(l), l)
	}
	for _, l := range []string{"X_YZ := a", "# X_Y := a", "\t$(X_Y) run", "\t@echo \"lock: X_Y=value\""} {
		assert.False(t, re.MatchString(l), l)
	}
}

func Test_makeFiles(t *testing.T) {
	t.Parallel()

	assert.Equal(t, []string{"Makefile", ".makefiles/a/b.mk"}, makeFiles([]string{"Makefile", ".makefiles/a/b.mk", ".makefiles/README.md", "x.mk"}))
}

func Test_readRel(t *testing.T) {
	t.Parallel()

	repo := writeRepo(t, map[string]string{"a/b": "c"})
	got, err := readRel(repo, "a/b")
	require.NoError(t, err)
	assert.Equal(t, "c", got)
	_, err = readRel(repo, "none")
	require.ErrorIs(t, err, errUnreadable)
}

func Test_premiseFindings(t *testing.T) {
	t.Parallel()

	repo := writeRepo(t, map[string]string{
		"Makefile":                       "include .makefiles/x.mk\n",
		".makefiles/x.mk":                "V := a b\nt:\n\t@run $(V)\n",
		".makefiles/y.mk":                "",
		".github/workflows/w.yaml":       "jobs:\n  a:\n    steps:\n      - run: |\n          # make t\n          make t RUNNER_MODE=host\n",
		".github/workflows/comment.yaml": "jobs:\n  a:\n    steps:\n      - name: make t RUNNER_MODE=host\n        run: |\n          # make t RUNNER_MODE=host\n          echo\n",
	})
	tracked := []string{"Makefile", ".makefiles/x.mk", ".makefiles/y.mk"}
	e := external{
		check:    "c",
		recipes:  []recipe{{".makefiles/x.mk", "t", "run $(V)"}},
		assigns:  []assign{{"V", "a b"}},
		runLines: []runLine{{".github/workflows/w.yaml", "make t RUNNER_MODE=host"}},
	}

	t.Run("前提のとおりなら違反なし", func(t *testing.T) {
		t.Parallel()
		got, err := premiseFindings(repo, tracked, e)
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("recipe の行・変数の値・起動の行が違えば落とす", func(t *testing.T) {
		t.Parallel()
		bad := e
		bad.recipes = []recipe{{".makefiles/x.mk", "t", "run other"}}
		bad.assigns = []assign{{"V", "a"}}
		bad.runLines = []runLine{{".github/workflows/comment.yaml", "make t RUNNER_MODE=host"}}
		got, err := premiseFindings(repo, tracked, bad)
		require.NoError(t, err)
		require.Len(t, got, 3)
		assert.Equal(t, ".makefiles/x.mk", got[0].File)
		assert.Contains(t, got[0].Message, "target t の recipe に `run other`")
		assert.Contains(t, got[1].Message, "変数 V への代入")
		assert.Equal(t, ".github/workflows/comment.yaml", got[2].File, "name とコメントの字面は起動ではない")
	})

	t.Run("target ごとの代入も数えて落とす", func(t *testing.T) {
		t.Parallel()
		r := writeRepo(t, map[string]string{".makefiles/x.mk": "V := a b\nt: V := other\nt:\n\t@run $(V)\n"})
		got, err := premiseFindings(r, []string{".makefiles/x.mk"}, external{check: "c", assigns: []assign{{"V", "a b"}}})
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "2 件")
	})

	t.Run("起動の行の前後の空白は字面に数えない", func(t *testing.T) {
		t.Parallel()
		r := writeRepo(t, map[string]string{"w.yaml": "jobs:\n  a:\n    steps:\n      - run: |\n          set -e\n            make t RUNNER_MODE=host  \n"})
		got, err := premiseFindings(r, nil, external{check: "c", runLines: []runLine{{"w.yaml", "make t RUNNER_MODE=host"}}})
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("起動の行に target を足すと落とす", func(t *testing.T) {
		t.Parallel()
		r := writeRepo(t, map[string]string{"w.yaml": "jobs:\n  a:\n    steps:\n      - run: make t RUNNER_MODE=host md-lint\n"})
		got, err := premiseFindings(r, nil, external{check: "c", runLines: []runLine{{"w.yaml", "make t RUNNER_MODE=host"}}})
		require.NoError(t, err)
		require.Len(t, got, 1)
	})

	t.Run("変数への代入が2つなら落とす", func(t *testing.T) {
		t.Parallel()
		r := writeRepo(t, map[string]string{".makefiles/x.mk": "V := a b\nt:\n\t@run $(V)\n", ".makefiles/y.mk": "V += c\n"})
		got, err := premiseFindings(r, []string{".makefiles/x.mk", ".makefiles/y.mk"}, external{check: "c", assigns: []assign{{"V", "a b"}}})
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "2 件")
	})

	t.Run("make の定義を読めなければ errUnreadable", func(t *testing.T) {
		t.Parallel()
		_, err := premiseFindings(t.TempDir(), nil, external{check: "c", recipes: []recipe{{"none.mk", "t", "x"}}})
		require.ErrorIs(t, err, errUnreadable)
	})

	t.Run("変数を探す make の定義を読めなければ errUnreadable", func(t *testing.T) {
		t.Parallel()
		_, err := premiseFindings(t.TempDir(), []string{"Makefile"}, external{check: "c", assigns: []assign{{"V", "a"}}})
		require.ErrorIs(t, err, errUnreadable)
	})

	t.Run("workflow を読めないか YAML でなければ errUnreadable", func(t *testing.T) {
		t.Parallel()
		_, err := premiseFindings(t.TempDir(), nil, external{check: "c", runLines: []runLine{{"none.yaml", "make t"}}})
		require.ErrorIs(t, err, errUnreadable)
		r := writeRepo(t, map[string]string{"w.yaml": "jobs: [\n"})
		_, err = premiseFindings(r, nil, external{check: "c", runLines: []runLine{{"w.yaml", "make t"}}})
		require.ErrorIs(t, err, errUnreadable)
	})
}
