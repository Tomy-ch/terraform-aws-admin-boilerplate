package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/checksdecl"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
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
		".github/workflows/ext.yaml": "steps:\n  - run: make ext\n",
		"ext.mk":                     "ext:\n\tscan --config .ext.yaml dir\n",
	})
}

var extCheck = external{
	check:   "ext",
	recipes: []recipe{{"ext.mk", "scan --config .ext.yaml dir"}},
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
		assert.Contains(t, got[0], "前提の字面")
	})

	t.Run("理由の無い空の paths を落とす", func(t *testing.T) {
		t.Parallel()
		got, err := judgeOf(t, fixture(t, `[]`), tracked)
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "検査 ext の paths が空です")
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
		err := run([]string{"-repo", repo}, &out, ls("dir/a"), []external{extCheck})
		require.ErrorIs(t, err, errFindings)
		assert.Contains(t, out.String(), "❌ check-paths-lint: ")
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
	if err != nil {
		t.Skipf("追跡しているファイルを得られません: %v", err)
	}
	f, err := judge(repo, decl, tracked, externals)
	require.NoError(t, err)
	for _, x := range f {
		t.Errorf("%s: %s", x.File, x.Message)
	}
}
