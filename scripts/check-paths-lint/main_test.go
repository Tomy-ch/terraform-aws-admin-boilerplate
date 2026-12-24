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
	"mvdan.cc/sh/v3/syntax"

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
		"Makefile":                   "docker-lint:\n\t@scan --config .ext.yaml dir\n",
	})
}

var extCheck = external{
	check:   "ext",
	dryRuns: []dryRun{{target: "docker-lint", line: "scan --config .ext.yaml dir"}},
	inputs: func(tracked []string) []checksdecl.Input {
		return append(checksdecl.PathInputs("dir/"), present(tracked, []string{".ext.yaml", "ext.yml", ""})...)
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
	bundle := checksdecl.Decl{Checks: []checksdecl.Check{{Name: "b", Paths: []string{}, Parts: []checksdecl.Part{{Name: "p", Paths: []string{}}, {Name: "q", Paths: []string{}}, {Name: "r", Paths: []string{"x"}}}}}}
	assert.Equal(t, 2, countEmpty(bundle), "部分を持つ検査は、自分ではなく空の部分を数える")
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
		require.NoError(t, os.WriteFile(filepath.Join(repo, "Makefile"), []byte("docker-lint:\n\t@scan dir other\n"), 0o600))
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
		require.NoError(t, os.Remove(filepath.Join(repo, "Makefile")))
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
		require.NoError(t, os.WriteFile(filepath.Join(repo, "Makefile"), []byte("docker-lint:\n\t@scan other\n"), 0o600))
		err := run([]string{"-repo", repo}, &out, ls("dir/a"), []external{extCheck})
		require.ErrorIs(t, err, errFindings)
		assert.Contains(t, out.String(), "❌ check-paths-lint: 2 件\n")
		assert.Contains(t, out.String(), "検査 ext の paths が空です")
		assert.Contains(t, out.String(), "make -n docker-lint の展開が")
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

// assertLockCheckTail は、リポジトリ repo の本物の make -n の展開で、末尾を照らす登録 d が前置きの変化を通し、
// lockCheckMutants の変異をどれも落とすことを確かめます。
func assertLockCheckTail(t *testing.T, repo string, d dryRun) {
	t.Helper()
	require.NotEmpty(t, d.tail, d.target)
	require.Contains(t, d.tail, " lock-check ", d.target)
	lines, err := makeDryRun(repo, d.target)
	require.NoError(t, err)
	require.Len(t, lines, 1, d.target)
	expanded := lines[0]
	e := external{check: "versions-check", dryRuns: []dryRun{d}}
	check := func(line string) []lintreport.Finding {
		r := writeRepo(t, map[string]string{"Makefile": d.target + ":\n\t@" + strings.ReplaceAll(line, "$", "$$") + "\n"})
		got, err := premiseFindings(r, e)
		require.NoError(t, err)
		return got
	}
	assert.Empty(t, check(expanded), "本物の展開: %s", d.target)
	assert.Empty(t, check("echo other-prefix; "+expanded), "前置きの変化は照らさない: %s", d.target)
	for _, mutant := range lockCheckMutants(t, expanded, d) {
		require.NotEqual(t, expanded, mutant, d.target)
		got := check(mutant)
		require.Len(t, got, 1, "%s: %s", d.target, mutant)
		assert.Equal(t, "Makefile", got[0].File)
		assert.Contains(t, got[0].Message, "make -n "+d.target+" の展開が `…"+d.tail+"` で終わる1行ではありません")
		assert.Contains(t, got[0].Message, "（"+mutant+"）", "実際の展開を文に出す")
	}
}

// lockCheckMutants は、展開 expanded の lock-check の引数を足す・末尾に足す・道具の名前を変える変異と、引数の値を
// 1つずつ、ほかを保ったまま書き換える変異を返します。
func lockCheckMutants(t *testing.T, expanded string, d dryRun) []string {
	t.Helper()
	_, args, _ := strings.Cut(strings.TrimSuffix(d.tail, "'"), " lock-check ")
	fields := strings.Fields(args)
	mutants := []string{
		strings.Replace(expanded, " lock-check "+args, " lock-check -extra "+args, 1),
		strings.TrimSuffix(expanded, "'") + " -extra'",
		strings.Replace(expanded, "-tools\" lock-check", "-other\" lock-check", 1),
	}
	values := 0
	for k, f := range fields {
		if strings.HasPrefix(f, "-") {
			continue
		}
		changed := slices.Clone(fields)
		changed[k] = f + ".other"
		mutants = append(mutants, strings.Replace(expanded, " lock-check "+args, " lock-check "+strings.Join(changed, " "), 1))
		values++
	}
	require.Equal(t, len(fields)/2, values, "%s: 引数の値をすべて書き換える", d.target)
	return mutants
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
		// github-code-security:replace-begin
		assert.ElementsMatch(t, []string{"docker-lint", "zizmor", "trivy-fs", "versions-check", "dependency-review"}, names)
		// github-code-security:replace-with
		// = assert.ElementsMatch(t, []string{"docker-lint", "zizmor", "trivy-fs", "versions-check"}, names)
		// github-code-security:replace-end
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
		// github-code-security:begin
		{"x/requirements.txt", "dependency-review", "x/requirements.txt"},
		// github-code-security:end
	} {
		t.Run("候補 "+c.cand+" を足すと "+c.check+" が落ちる", func(t *testing.T) {
			t.Parallel()
			f, err := judge(repo, decl, append(slices.Clone(tracked), c.cand), externals)
			require.NoError(t, err)
			prefix := "検査 " + c.check + " の走査器が読む " + c.want + " の変化"
			assert.True(t, slices.ContainsFunc(f, func(x lintreport.Finding) bool { return strings.HasPrefix(x.Message, prefix) }), "%s を探す: %v", prefix, f)
		})
	}

	t.Run("本物の lock-check の登録は、本物の展開の末尾の道具と引数を照らす", func(t *testing.T) {
		t.Parallel()
		i := slices.IndexFunc(externals, func(e external) bool { return e.check == "versions-check" })
		require.GreaterOrEqual(t, i, 0)
		var targets []string
		for _, d := range externals[i].dryRuns {
			targets = append(targets, d.target)
			assertLockCheckTail(t, repo, d)
		}
		assert.Equal(t, []string{"py-lock-check", "node-tools-lock-check"}, targets)
	})

	t.Run("本物の versions-check の登録は、起動の行を書き換えると落とす", func(t *testing.T) {
		t.Parallel()
		i := slices.IndexFunc(externals, func(e external) bool { return e.check == "versions-check" })
		require.GreaterOrEqual(t, i, 0)
		require.Len(t, externals[i].runLines, 1)
		e := external{check: "versions-check", runLines: externals[i].runLines}
		wf := e.runLines[0].file
		raw, err := os.ReadFile(filepath.Join(repo, filepath.FromSlash(wf)))
		require.NoError(t, err)

		got, err := premiseFindings(writeRepo(t, map[string]string{wf: string(raw)}), e)
		require.NoError(t, err)
		assert.Empty(t, got, "写した木では前提のとおり")

		for name, edit := range map[string]func(string) string{
			"前提の字面の途中に target を足す": func(s string) string {
				return strings.Replace(s, "python-tools-image-check RUNNER_MODE=host 2>&1", "python-tools-image-check RUNNER_MODE=host md-lint 2>&1", 1)
			},
			"前提の字面を全部残して後ろに足す": func(s string) string {
				return strings.Replace(s, e.runLines[0].text, e.runLines[0].text+" && :", 1)
			},
		} {
			edited := edit(string(raw))
			require.NotEqual(t, string(raw), edited, name)
			got, err := premiseFindings(writeRepo(t, map[string]string{wf: edited}), e)
			require.NoError(t, err)
			require.NotEmpty(t, got, name)
			for _, x := range got {
				assert.Equal(t, wf, x.File, name)
			}
		}
	})
}

func Test_workflowRuns(t *testing.T) {
	t.Parallel()

	got, err := workflowRuns("w", "jobs:\n  b:\n    steps:\n      - name: make t\n        run: echo b\n  a:\n    steps:\n      - uses: x\n      - run: make t\n", "")
	require.NoError(t, err)
	assert.Equal(t, []string{"make t", "echo b"}, got, "job の名前の順に run だけを返し、name の字面は返さない")

	src := "jobs:\n  j:\n    steps:\n      - if: \"x && contains(fromJSON(inputs.selected), 'c:a')\"\n        run: make a\n" +
		"      - if: \"x && contains(fromJSON(inputs.selected), 'c:b')\"\n        run: make b\n      - run: make all\n"
	got, err = workflowRuns("w", src, "c:a")
	require.NoError(t, err)
	assert.Equal(t, []string{"make a"}, got, "部分 c:a を選ぶ step の run だけを返し、他の部分と選びの無い step を返さない")
	got, err = workflowRuns("w", src, "c:z")
	require.NoError(t, err)
	assert.Empty(t, got)
	_, err = workflowRuns("w", "jobs:\n  j:\n    steps:\n      - if: \"contains(fromJSON(inputs.selected), 'c:a')\"\n        run: [x]\n", "c:a")
	require.ErrorIs(t, err, errUnreadable)

	_, err = workflowRuns("w", "jobs: [\n", "")
	require.ErrorIs(t, err, errUnreadable)
	_, err = workflowRuns("w", "jobs:\n  a:\n    steps:\n      - run: [x]\n", "")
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

func Test_readRel(t *testing.T) {
	t.Parallel()

	repo := writeRepo(t, map[string]string{"a/b": "c"})
	got, err := readRel(repo, "a/b")
	require.NoError(t, err)
	assert.Equal(t, "c", got)
	_, err = readRel(repo, "none")
	require.ErrorIs(t, err, errUnreadable)
}

func Test_childEnv(t *testing.T) {
	t.Parallel()

	in := []string{"PATH=/bin", "GH_TOKEN=x", "GITHUB_TOKEN=y", "HOST_GITHUB_TOKEN=z", "MAKEFLAGS=-k", "MFLAGS=-k", "MAKELEVEL=1", "HOME=/h"}
	assert.Equal(t, []string{"PATH=/bin", "HOME=/h"}, childEnv(in))
	assert.Len(t, in, 8, "元の環境は書き換えない")
}

func Test_makeDryRun(t *testing.T) {
	t.Parallel()

	t.Run("target の展開の空でない行を返す", func(t *testing.T) {
		t.Parallel()
		repo := writeRepo(t, map[string]string{"Makefile": "V := a b\nzizmor: V := c\nzizmor:\n\t@scan $(V) $(RUNNER_MODE)\n\n"})
		got, err := makeDryRun(repo, "zizmor")
		require.NoError(t, err)
		assert.Equal(t, []string{"scan c host"}, got, "target ごとの代入と RUNNER_MODE を make が展開する")
	})

	t.Run("知らない target は errUnreadable", func(t *testing.T) {
		t.Parallel()
		_, err := makeDryRun(t.TempDir(), "other")
		require.ErrorIs(t, err, errUnreadable)
	})

	t.Run("make が失敗すれば errUnreadable", func(t *testing.T) {
		t.Parallel()
		_, err := makeDryRun(t.TempDir(), "docker-lint")
		require.ErrorIs(t, err, errUnreadable)
	})

	for key, target := range map[string]string{
		"docker-lint": "docker-lint", "zizmor-sarif": "zizmor-sarif", "py-lock-check": "py-lock-check",
		"node-tools-lock-check": "node-tools-lock-check", "trivy-fs TRIVY_FORMAT=json": "trivy-fs",
		"trivy-fs TRIVY_FORMAT=sarif": "trivy-fs", "trivy-license TRIVY_FORMAT=json": "trivy-license",
	} {
		t.Run(key+" を起動する", func(t *testing.T) {
			t.Parallel()
			recipe, want := "\t@echo "+target+"\n", "echo "+target
			if _, v, ok := strings.Cut(key, "TRIVY_FORMAT="); ok {
				recipe, want = "\t@echo "+target+" $(TRIVY_FORMAT)\n", want+" "+v
			}
			repo := writeRepo(t, map[string]string{"Makefile": target + ":\n" + recipe})
			got, err := makeDryRun(repo, key)
			require.NoError(t, err)
			require.Len(t, got, 1)
			assert.Equal(t, strings.TrimSpace(want), strings.TrimSpace(got[0]), "workflow が渡す変数のまま展開する")
		})
	}
}

func Test_expansionMatches(t *testing.T) {
	t.Parallel()

	whole := dryRun{target: "t", line: "a b"}
	tail := dryRun{target: "t", tail: `tools" lock-check -in x'`}
	for name, c := range map[string]struct {
		line string
		d    dryRun
		want bool
	}{
		"line は字面が一致すれば当たる":                   {"a b", whole, true},
		"line は字面が違えば外れる":                     {"a b c", whole, false},
		"tail は前置きが違っても末尾が一致すれば当たる":           {`sh -c 'd=$(mktemp -d); exec "$d/tools" lock-check -in x'`, tail, true},
		"tail は引数が違えば外れる":                     {`sh -c 'exec "./tools" lock-check -in y'`, tail, false},
		"tail の後ろに引数を足せば外れる":                  {`sh -c 'exec "./tools" lock-check -in x -extra'`, tail, false},
		"tail を2度含めば外れる":                      {`sh -c 'echo tools" lock-check -in x'; exec "./tools" lock-check -in x'`, tail, false},
		"tail は道具の名前が違えば外れる":                  {`sh -c 'exec "./other" lock-check -in x'`, tail, false},
		"line と tail の両方があれば tail で照らす":       {`x; exec "./tools" lock-check -in x'`, dryRun{target: "t", line: "never", tail: tail.tail}, true},
		"line と tail の両方があれば line の一致では当たらない": {"never", dryRun{target: "t", line: "never", tail: tail.tail}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, expansionMatches(c.line, c.d))
		})
	}
}

func Test_dryRun_want(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "`a b` の", dryRun{line: "a b"}.want())
	assert.Equal(t, "`…x'` で終わる", dryRun{line: "ignored", tail: "x'"}.want())
}

func Test_premiseFindings(t *testing.T) {
	t.Parallel()

	repo := writeRepo(t, map[string]string{
		"Makefile":                       "trivy-fs:\n\t@trivy fs a $(TRIVY_FORMAT) .\npy-lock-check:\n\t@cd x; exec \"./tmp/bin/python-tools\" lock-check -in x\n",
		".github/workflows/w.yaml":       "jobs:\n  a:\n    steps:\n      - run: |\n          # make t\n          make t RUNNER_MODE=host\n",
		".github/workflows/comment.yaml": "jobs:\n  a:\n    steps:\n      - name: make t RUNNER_MODE=host\n        run: |\n          # make t RUNNER_MODE=host\n          echo\n",
	})
	e := external{
		check: "c",
		dryRuns: []dryRun{
			{target: "trivy-fs TRIVY_FORMAT=json", line: "trivy fs a json ."},
			{target: "py-lock-check", line: `cd x; exec "./tmp/bin/python-tools" lock-check -in x`},
		},
		runLines: []runLine{{".github/workflows/w.yaml", "make t RUNNER_MODE=host", ""}},
	}

	t.Run("前提のとおりなら違反なし", func(t *testing.T) {
		t.Parallel()
		got, err := premiseFindings(repo, e)
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("展開と起動の行が違えば、それぞれ落とす", func(t *testing.T) {
		t.Parallel()
		bad := e
		// 末尾を同じに保ったまま前半を変えても落とす。
		bad.dryRuns = []dryRun{{target: "trivy-fs TRIVY_FORMAT=json", line: "trivy fs b json ."}, {target: "py-lock-check", line: `exec "./tmp/bin/python-tools" lock-check -in x`}}
		bad.runLines = []runLine{{".github/workflows/comment.yaml", "make t RUNNER_MODE=host", ""}}
		got, err := premiseFindings(repo, bad)
		require.NoError(t, err)
		require.Len(t, got, 3)
		assert.Contains(t, got[0].Message, "make -n trivy-fs TRIVY_FORMAT=json の展開が `trivy fs b json .`")
		assert.Contains(t, got[1].Message, "make -n py-lock-check の展開が")
		assert.Equal(t, ".github/workflows/comment.yaml", got[2].File, "name とコメントの字面は起動ではない")
	})

	t.Run("末尾を照らす展開は、前置きが変わっても通し、道具の引数がずれれば落とす", func(t *testing.T) {
		t.Parallel()
		d := []dryRun{{target: "py-lock-check", tail: `python-tools" lock-check -in x`}}
		for recipe, ok := range map[string]bool{
			`cd x; exec "./tmp/bin/python-tools" lock-check -in x`:         true,
			`d=$$(mktemp -d); exec "$$d/python-tools" lock-check -in x`:    true,
			`cd x; exec "./tmp/bin/python-tools" lock-check -in y`:         false,
			`cd x; exec "./tmp/bin/python-tools" lock-check -in x -more z`: false,
			`cd x; exec "./tmp/bin/node-tools" lock-check -in x`:           false,
		} {
			r := writeRepo(t, map[string]string{"Makefile": "py-lock-check:\n\t@" + recipe + "\n"})
			got, err := premiseFindings(r, external{check: "c", dryRuns: d})
			require.NoError(t, err)
			if ok {
				assert.Empty(t, got, recipe)
				continue
			}
			require.Len(t, got, 1, recipe)
			assert.Equal(t, "Makefile", got[0].File)
			assert.Contains(t, got[0].Message, "make -n py-lock-check の展開が `…python-tools\" lock-check -in x` で終わる1行ではありません", recipe)
		}

		for name, c := range map[string]struct{ body, shown string }{
			"正しい末尾の行の後にもう1行続く":         {"py-lock-check:\n\t@exec \"./python-tools\" lock-check -in x\n\t@echo more\n", `（exec "./python-tools" lock-check -in x / echo more）`},
			"展開が0行（recipe の無い target）": {"py-lock-check:\n", "（）"},
		} {
			r := writeRepo(t, map[string]string{"Makefile": c.body})
			got, err := premiseFindings(r, external{check: "c", dryRuns: d})
			require.NoError(t, err, name)
			require.Len(t, got, 1, name)
			assert.Equal(t, "Makefile", got[0].File, name)
			assert.Contains(t, got[0].Message, "で終わる1行ではありません"+c.shown, name)
		}
	})

	t.Run("展開が2行なら落とす", func(t *testing.T) {
		t.Parallel()
		r := writeRepo(t, map[string]string{"Makefile": "trivy-fs:\n\t@trivy fs a .\n\t@trivy fs extra .\n"})
		got, err := premiseFindings(r, external{check: "c", dryRuns: []dryRun{{target: "trivy-fs TRIVY_FORMAT=json", line: "trivy fs a ."}}})
		require.NoError(t, err)
		require.Len(t, got, 1)
	})

	t.Run("起動の行の前後の空白は字面に数えない", func(t *testing.T) {
		t.Parallel()
		r := writeRepo(t, map[string]string{"w.yaml": "jobs:\n  a:\n    steps:\n      - run: |\n          set -e\n            make t RUNNER_MODE=host  \n"})
		got, err := premiseFindings(r, external{check: "c", runLines: []runLine{{"w.yaml", "make t RUNNER_MODE=host", ""}}})
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("起動の行に target を足すと落とす", func(t *testing.T) {
		t.Parallel()
		r := writeRepo(t, map[string]string{"w.yaml": "jobs:\n  a:\n    steps:\n      - run: make t RUNNER_MODE=host md-lint\n"})
		got, err := premiseFindings(r, external{check: "c", runLines: []runLine{{"w.yaml", "make t RUNNER_MODE=host", ""}}})
		require.NoError(t, err)
		require.Len(t, got, 2)
		assert.Contains(t, got[0].Message, "`make t RUNNER_MODE=host` の行から make を起動するのが1回ではありません（0 回）")
		assert.Contains(t, got[1].Message, "前提としない make の起動 `make t RUNNER_MODE=host md-lint`")
	})

	t.Run("cd を前に置く make の起動を足すと落とす", func(t *testing.T) {
		t.Parallel()
		r := writeRepo(t, map[string]string{"w.yaml": "jobs:\n  a:\n    steps:\n      - run: |\n          make t RUNNER_MODE=host\n          cd sub && make t RUNNER_MODE=host\n"})
		got, err := premiseFindings(r, external{check: "c", runLines: []runLine{{"w.yaml", "make t RUNNER_MODE=host", ""}}})
		require.NoError(t, err)
		require.NotEmpty(t, got)
		assert.Contains(t, got[len(got)-1].Message, "前提としない make の起動 `cd sub && make t RUNNER_MODE=host`")
	})

	t.Run("同じ起動の行が2つあるか、二重に登録すれば落とす", func(t *testing.T) {
		t.Parallel()
		r := writeRepo(t, map[string]string{"w.yaml": "jobs:\n  a:\n    steps:\n      - run: make t RUNNER_MODE=host\n  b:\n    steps:\n      - run: make t RUNNER_MODE=host\n"})
		got, err := premiseFindings(r, external{check: "c", runLines: []runLine{{"w.yaml", "make t RUNNER_MODE=host", ""}}})
		require.NoError(t, err)
		require.NotEmpty(t, got)
		assert.Contains(t, got[0].Message, "1回ではありません（2 回）")
		ok := writeRepo(t, map[string]string{"w.yaml": "jobs:\n  a:\n    steps:\n      - run: make t RUNNER_MODE=host\n"})
		got, err = premiseFindings(ok, external{check: "c", runLines: []runLine{{"w.yaml", "make t RUNNER_MODE=host", ""}, {"w.yaml", "make t RUNNER_MODE=host", ""}}})
		require.NoError(t, err)
		assert.True(t, slices.ContainsFunc(got, func(x lintreport.Finding) bool { return strings.Contains(x.Message, "二重に登録") }), "%v", got)
	})

	t.Run("登録した行をヒアドキュメントへ移し別の make を起動すると落とす", func(t *testing.T) {
		t.Parallel()
		r := writeRepo(t, map[string]string{"w.yaml": "jobs:\n  a:\n    steps:\n      - run: |\n          cat <<'EOF'\n          make t RUNNER_MODE=host\n          EOF\n          /usr/bin/make other\n"})
		got, err := premiseFindings(r, external{check: "c", runLines: []runLine{{"w.yaml", "make t RUNNER_MODE=host", ""}}})
		require.NoError(t, err)
		require.Len(t, got, 2)
		assert.Contains(t, got[0].Message, "（0 回）")
		assert.Contains(t, got[1].Message, "`/usr/bin/make other`")
	})

	t.Run("登録した行と同じ字面のヒアドキュメントの本文は数えない", func(t *testing.T) {
		t.Parallel()
		r := writeRepo(t, map[string]string{"w.yaml": "jobs:\n  a:\n    steps:\n      - run: |\n          make t RUNNER_MODE=host\n          cat <<'EOF'\n          make t RUNNER_MODE=host\n          EOF\n"})
		got, err := premiseFindings(r, external{check: "c", runLines: []runLine{{"w.yaml", "make t RUNNER_MODE=host", ""}}})
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("同じ行に make が2回あれば2回と数える", func(t *testing.T) {
		t.Parallel()
		r := writeRepo(t, map[string]string{"w.yaml": "jobs:\n  a:\n    steps:\n      - run: make a; make b\n"})
		got, err := premiseFindings(r, external{check: "c", runLines: []runLine{{"w.yaml", "make a; make b", ""}}})
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "（2 回）")
	})

	t.Run("ヒアドキュメントの本文の make は起動に数えない", func(t *testing.T) {
		t.Parallel()
		r := writeRepo(t, map[string]string{"w.yaml": "jobs:\n  a:\n    steps:\n      - run: |\n          make t RUNNER_MODE=host\n          cat <<'EOF'\n          make help\n          EOF\n"})
		got, err := premiseFindings(r, external{check: "c", runLines: []runLine{{"w.yaml", "make t RUNNER_MODE=host", ""}}})
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("登録の無い make の起動を足すと落とす", func(t *testing.T) {
		t.Parallel()
		r := writeRepo(t, map[string]string{"w.yaml": "jobs:\n  a:\n    steps:\n      - run: make t RUNNER_MODE=host\n  b:\n    steps:\n      - run: |\n          echo\n          /usr/bin/make other\n"})
		got, err := premiseFindings(r, external{check: "c", runLines: []runLine{{"w.yaml", "make t RUNNER_MODE=host", ""}}})
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "前提としない make の起動 `/usr/bin/make other`")
	})

	t.Run("make が失敗すれば errUnreadable", func(t *testing.T) {
		t.Parallel()
		_, err := premiseFindings(t.TempDir(), external{check: "c", dryRuns: []dryRun{{target: "docker-lint", line: "x"}}})
		require.ErrorIs(t, err, errUnreadable)
	})

	t.Run("workflow を読めないか YAML でなければ errUnreadable", func(t *testing.T) {
		t.Parallel()
		_, err := premiseFindings(t.TempDir(), external{check: "c", runLines: []runLine{{"none.yaml", "make t", ""}}})
		require.ErrorIs(t, err, errUnreadable)
		r := writeRepo(t, map[string]string{"w.yaml": "jobs: [\n"})
		_, err = premiseFindings(r, external{check: "c", runLines: []runLine{{"w.yaml", "make t", ""}}})
		require.ErrorIs(t, err, errUnreadable)
	})
}

func Test_countOf(t *testing.T) {
	t.Parallel()

	assert.Equal(t, 2, countOf([]string{"a", "b", "a"}, "a"))
	assert.Zero(t, countOf(nil, "a"))
}

func Test_invokesMakeWords(t *testing.T) {
	t.Parallel()

	assert.True(t, invokesMakeWords([]string{"command", "-p", "make"}))
	assert.False(t, invokesMakeWords([]string{"command", "-v", "make"}))
	assert.False(t, invokesMakeWords(nil))
}

func Test_skipExecOptions(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		words []string
		want  int
	}{
		"オプションが無ければ動かない":    {[]string{"exec", "make"}, 1},
		"オプションを読み飛ばす":       {[]string{"exec", "-c", "-l", "make"}, 3},
		"-a は次の語を値に取る":      {[]string{"exec", "-a", "name", "make"}, 3},
		"語が尽きれば末尾の位置を返す":    {[]string{"exec", "-c"}, 2},
		"-a の値が無ければ末尾の先を返す": {[]string{"exec", "-a"}, 3},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, skipExecOptions(c.words, 1))
		})
	}
}

func Test_skipCommandOptions(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		words []string
		next  int
		query bool
	}{
		"オプションが無ければ動かない":      {[]string{"command", "make"}, 1, false},
		"-p は読み飛ばす":           {[]string{"command", "-p", "make"}, 2, false},
		"-v は問い合わせ":           {[]string{"command", "-v", "make"}, 1, true},
		"連結の中の V も問い合わせ":      {[]string{"command", "-pV", "make"}, 1, true},
		"連結の中の v も問い合わせ":      {[]string{"command", "-pv", "make"}, 1, true},
		"問い合わせの前のオプションは読み進める": {[]string{"command", "-p", "-v", "make"}, 2, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			next, query := skipCommandOptions(c.words, 1)
			assert.Equal(t, c.next, next)
			assert.Equal(t, c.query, query)
		})
	}
}

func Test_envInvokesMake(t *testing.T) {
	t.Parallel()

	assert.True(t, envInvokesMake([]string{"-u", "C", "A=b", "make"}))
	assert.False(t, envInvokesMake([]string{"A=b", "-u", "C", "make"}), "代入の後ろの -u はコマンドである")
	assert.True(t, envInvokesMake([]string{"-S", "printf %s"}), "-S を使う env は値によらず起動に数える")
	assert.True(t, envInvokesMake([]string{"--split-string=x"}), "値を連結した形も同じ")
	assert.False(t, envInvokesMake([]string{"-", "A=b"}))
}

func Test_envShortCluster(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		a       string
		rest    int
		next    int
		invoked bool
	}{
		{"-i0", 1, 1, false},
		{"-iu", 2, 2, false},
		{"-iu123u", 1, 1, false},
		{"-iuS", 1, 1, false},
		{"-iS", 1, 0, true},
		{"-iu", 0, 0, true},
		{"-iC", 3, 2, false},
	} {
		next, invoked := envShortCluster(c.a, c.rest)
		assert.Equal(t, c.next, next, c.a)
		assert.Equal(t, c.invoked, invoked, c.a)
	}
}

func Test_envAfterOptions(t *testing.T) {
	t.Parallel()

	assert.True(t, envAfterOptions([]string{"A=b", "make"}))
	assert.True(t, envAfterOptions([]string{"A=b", ""}), "字面で決まらないコマンドは起動に数える")
	assert.False(t, envAfterOptions([]string{"A=b"}))
	assert.False(t, envAfterOptions([]string{"-Shelper"}), "オプションの後ろの - で始まる語はコマンドである")
}

func Test_invokesMake(t *testing.T) {
	t.Parallel()

	words := func(cmd string) []*syntax.Word {
		f, err := syntax.NewParser().Parse(strings.NewReader(cmd), "")
		require.NoError(t, err)
		return f.Stmts[0].Cmd.(*syntax.CallExpr).Args
	}
	for cmd, want := range map[string]bool{
		"make t": true, "/usr/bin/make t": true, "/opt/tools=v1/bin/make t": true,
		"exec make t": true, "exec -a x make t": true, "builtin make t": true,
		"command make t": true, "command -p make t": true, "command -v make": false, "command -V make": false,
		"env make t": true, "env -i make t": true, "env -u C A=b make t": true, "env A=b -u C make t": false, "env -C dir make t": true, "env A=b": false,
		"env -S 'make other'": true, "env -S '\"make\" other'": true, "env --split-string='make other'": true, "env -S'make' x": true,
		"env -S 'printf %s' make": true, "env -i -S ''": true, "env -i /opt/tools=v1/bin/make": false,
		"env -S\"$SPEC\"": true, "env --split-string=\"$SPEC\"": true, "env \"$X\" t": true, "env -- -Shelper": false, "env -- make t": true, "env -iu -- -S 'make t'": true, "env -iS 'make t'": true, "env -iC dir make t": true, "env -iu X true": false,
		"env -iu123u /usr/bin/make t": true, "env -u": true, "env --chdir": true, "env -i -u FOO": false, "env -iu FOO": false, "env -iuS true": false, "env -iu": true, "env -iuX make t": true,
		"remake t": false, "echo make": false, "$MAKE t": false, "command -p": false,
	} {
		t.Run(cmd, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, invokesMake(words(cmd)))
		})
	}
}

func Test_wordLit(t *testing.T) {
	t.Parallel()

	word := func(src string) *syntax.Word {
		f, err := syntax.NewParser().Parse(strings.NewReader("x "+src), "")
		require.NoError(t, err)
		return f.Stmts[0].Cmd.(*syntax.CallExpr).Args[1]
	}
	for src, want := range map[string]string{"make": "make", "'a b'": "a b", `"a b"`: "a b", `a"b"'c'`: "abc", "$X": "", `"$X"`: "", "$(x)": ""} {
		assert.Equal(t, want, wordLit(word(src)), src)
	}
}

func Test_makeCallLines(t *testing.T) {
	t.Parallel()

	for run, want := range map[string][]string{
		"make t RUNNER_MODE=host":                    {"make t RUNNER_MODE=host"},
		"set -e\ncd sub && make -s t\n":              {"cd sub && make -s t"},
		"FOO=1 /usr/bin/make t; echo make":           {"FOO=1 /usr/bin/make t; echo make"},
		"cat <<'EOF'\nmake help\nEOF\n":              nil,
		"echo \"make t\"\nremake t\n# make t\n":      nil,
		"make a | tee x\nif true; then make b; fi\n": {"make a | tee x", "if true; then make b; fi"},
		"  command make t > out  ":                   {"command make t > out"},
	} {
		t.Run(run, func(t *testing.T) {
			t.Parallel()
			got, err := makeCallLines("w", run)
			require.NoError(t, err)
			assert.Equal(t, want, got)
		})
	}

	_, err := makeCallLines("w", "if then fi (")
	require.ErrorIs(t, err, errUnreadable)
}

func Test_workflowMakeCalls(t *testing.T) {
	t.Parallel()

	t.Run("各 job の step の run が make を起動する行を返す", func(t *testing.T) {
		t.Parallel()
		repo := writeRepo(t, map[string]string{".github/workflows/x.yaml": "jobs:\n  b:\n    steps:\n      - run: make b RUNNER_MODE=host\n  a:\n    steps:\n      - run: |\n          echo make\n          make a RUNNER_MODE=host\n"})
		got, err := workflowMakeCalls(repo, ".github/workflows/x.yaml", "")
		require.NoError(t, err)
		assert.Equal(t, []string{"make a RUNNER_MODE=host", "make b RUNNER_MODE=host"}, got)
	})

	for name, files := range map[string]map[string]string{
		"workflow が無い": {},
		"YAML として読めない": {".github/workflows/x.yaml": "jobs: [\n"},
	} {
		t.Run(name+"なら errUnreadable", func(t *testing.T) {
			t.Parallel()
			_, err := workflowMakeCalls(writeRepo(t, files), ".github/workflows/x.yaml", "")
			require.ErrorIs(t, err, errUnreadable)
			assert.Contains(t, err.Error(), ".github/workflows/x.yaml")
		})
	}

	t.Run("読めた run の後に Bash として読めない run があれば、途中の行を返さず errUnreadable", func(t *testing.T) {
		t.Parallel()
		repo := writeRepo(t, map[string]string{".github/workflows/x.yaml": "jobs:\n  a:\n    steps:\n      - run: make a\n      - run: \"if then\"\n"})
		got, err := workflowMakeCalls(repo, ".github/workflows/x.yaml", "")
		require.ErrorIs(t, err, errUnreadable)
		assert.Contains(t, err.Error(), "Bash として読めません")
		assert.Nil(t, got)
	})
}

func Test_runLineMessages(t *testing.T) {
	t.Parallel()

	t.Run("二重の登録の行から2回起動すれば、1つ目の登録は回数を、2つ目は二重を報告する", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{
			"step の run で `make a` の行から make を起動するのが1回ではありません（2 回）",
			"起動の行 `make a` を二重に登録しています",
		}, runLineMessages([]string{"make a", "make a"}, []string{"make a", "make a"}))
	})

	t.Run("登録した行から1回ずつ起動し、登録の無い起動が無ければ空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, runLineMessages([]string{"make a", "make b"}, []string{"make b", "make a"}))
	})

	for name, c := range map[string]struct {
		want, calls []string
		msg         string
	}{
		"登録が二重":         {[]string{"make a", "make a"}, []string{"make a"}, "起動の行 `make a` を二重に登録しています"},
		"登録した行から起動しない":  {[]string{"make a"}, nil, "`make a` の行から make を起動するのが1回ではありません（0 回）"},
		"登録した行から2回起動する": {[]string{"make a"}, []string{"make a", "make a"}, "`make a` の行から make を起動するのが1回ではありません（2 回）"},
		"登録の無い起動がある":    {[]string{"make a"}, []string{"make a", "make c"}, "前提としない make の起動 `make c`"},
	} {
		t.Run(name+"なら1件", func(t *testing.T) {
			t.Parallel()
			got := runLineMessages(c.want, c.calls)
			require.Len(t, got, 1)
			assert.Contains(t, got[0], c.msg)
		})
	}
}

func Test_isEnvOption(t *testing.T) {
	t.Parallel()

	for a, want := range map[string]bool{"": true, "-i": true, "--": true, "--unset": true, "-": false, "make": false, "A=b": false} {
		t.Run("語 "+strconvQuote(a), func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, isEnvOption(a))
		})
	}
}

func Test_envOption(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		words   []string
		next    int
		invoked bool
	}{
		"字面で決まらない語は起動に数える":       {[]string{""}, 0, true},
		"-S は起動に数える":             {[]string{"-Smake x"}, 0, true},
		"--split-string は起動に数える": {[]string{"--split-string=make x"}, 0, true},
		"値を取るオプションは次の語まで読む":      {[]string{"-u", "FOO", "make"}, 2, false},
		"値を取るオプションの値が無ければ起動に数える": {[]string{"--chdir"}, 0, true},
		"短いオプションの連結は連結の規則で読む":    {[]string{"-iu", "FOO", "make"}, 2, false},
		"短いオプションの連結の S は起動に数える":  {[]string{"-iS", "make"}, 0, true},
		"値を取らないオプションは1語":         {[]string{"-i", "make"}, 1, false},
		"長いオプションは1語":             {[]string{"--ignore-environment", "make"}, 1, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			next, invoked := envOption(c.words)
			assert.Equal(t, c.next, next)
			assert.Equal(t, c.invoked, invoked)
		})
	}
}

// strconvQuote は、語 a をケース名に出す形にします。
func strconvQuote(a string) string {
	return "`" + a + "`"
}
