package tooldir

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/testenv"
)

func TestValid(t *testing.T) {
	t.Parallel()

	for name, s := range map[string]string{
		"区分と道具":      "workflow/required-check-lint",
		"数字を含む":      "lint2/a1",
		"同じ名前の区分と道具": "release/release",
	} {
		t.Run("受ける: "+name, func(t *testing.T) {
			t.Parallel()
			assert.True(t, Valid(s))
		})
	}
	for name, s := range map[string]string{
		"区分が無い":    "required-check-lint",
		"3段":       "a/b/c",
		"空":        "",
		"先頭の区切り":   "/a",
		"末尾の区切り":   "a/",
		"親へ出る":     "../a",
		"大文字":      "Workflow/a",
		"ハイフンで始まる": "-a/b",
		"下線":       "a/b_c",
		"空白":       "a/b c",
	} {
		t.Run("拒む: "+name, func(t *testing.T) {
			t.Parallel()
			assert.False(t, Valid(s))
		})
	}
}

func TestName(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"workflow/required-check-lint": "required-check-lint",
		"release/release":              "release",
	} {
		t.Run(in, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, Name(in))
		})
	}
}

func TestExpr(t *testing.T) {
	t.Parallel()
	re := regexp.MustCompile(`call RUN_SCRIPT,(` + Expr + `)\)`)
	m := re.FindStringSubmatch("$(call RUN_SCRIPT,agent/agent-hook)")
	require.Len(t, m, 2)
	assert.Equal(t, "agent/agent-hook", m[1])
	assert.Nil(t, re.FindStringSubmatch("$(call RUN_SCRIPT,agent-hook)"), "区分の無い名前は埋め込んだ式に当たらない")
}

func TestScan(t *testing.T) {
	t.Parallel()
	mk := func(t *testing.T, files ...string) string {
		t.Helper()
		dir := t.TempDir()
		for _, f := range files {
			p := filepath.Join(dir, filepath.FromSlash(f))
			require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o750))
			require.NoError(t, os.WriteFile(p, []byte("package main\n"), 0o600))
		}
		return dir
	}

	t.Run("区分の下の道具を数え、lib と直下のファイルは数えない", func(t *testing.T) {
		t.Parallel()
		n, bad, err := Scan(mk(t, "a/x/main.go", "a/y/main.go", "b/z/main.go", "lib/p/p.go", "go.mod", "README.md"))
		require.NoError(t, err)
		assert.Empty(t, bad)
		assert.Equal(t, 3, n)
	})

	t.Run("binary の名前が別の区分で重なれば崩れ", func(t *testing.T) {
		t.Parallel()
		n, bad, err := Scan(mk(t, "a/x/main.go", "b/x/main.go"))
		require.NoError(t, err)
		assert.Equal(t, 1, n)
		assert.Equal(t, []string{"b/x: binary の名前が a/x と重なる"}, bad)
	})

	t.Run("区分の直下のファイルは崩れ", func(t *testing.T) {
		t.Parallel()
		_, bad, err := Scan(mk(t, "a/x/main.go", "a/stray.go"))
		require.NoError(t, err)
		assert.Equal(t, []string{"a/stray.go: 区分の直下に道具でないファイルがある"}, bad)
	})

	t.Run("形に合わない置き場は崩れ", func(t *testing.T) {
		t.Parallel()
		_, bad, err := Scan(mk(t, "a/x/main.go", "a/Bad_Name/main.go"))
		require.NoError(t, err)
		assert.Equal(t, []string{"a/Bad_Name: 置き場が <区分>/<道具> の形でない"}, bad)
	})

	t.Run("Go のファイルを直下に持たない置き場は、道具が1段深い形として崩れ", func(t *testing.T) {
		t.Parallel()
		n, bad, err := Scan(mk(t, "a/x/main.go", "a/extra/probe/main.go", "a/x/internal/i/i.go"))
		require.NoError(t, err)
		assert.Equal(t, 1, n)
		assert.Equal(t, []string{"a/extra: 置き場の直下にテストでない Go のファイルが無い"}, bad)
	})

	t.Run("直下にテストのファイルしか無い置き場も、道具が1段深い形として崩れ", func(t *testing.T) {
		t.Parallel()
		n, bad, err := Scan(mk(t, "a/x/main.go", "a/extra/placeholder_test.go", "a/extra/probe/main.go"))
		require.NoError(t, err)
		assert.Equal(t, 1, n, "崩れた置き場は数えない")
		assert.Equal(t, []string{"a/extra: 置き場の直下にテストでない Go のファイルが無い"}, bad)
	})

	t.Run("シンボリックリンクの区分と置き場は崩れ", func(t *testing.T) {
		t.Parallel()
		dir := mk(t, "a/x/main.go")
		require.NoError(t, os.Symlink("a", filepath.Join(dir, "h")))
		require.NoError(t, os.Symlink("x", filepath.Join(dir, "a", "y")))
		n, bad, err := Scan(dir)
		require.NoError(t, err)
		assert.Equal(t, 1, n, "崩れた置き場は数えない")
		assert.Equal(t, []string{"a/y: 置き場がシンボリックリンク", "h: 区分がシンボリックリンク"}, bad)
	})

	t.Run("道具が0件なら ErrNoTool", func(t *testing.T) {
		t.Parallel()
		_, _, err := Scan(mk(t, "lib/p/p.go", "go.mod"))
		require.ErrorIs(t, err, ErrNoTool)
	})

	t.Run("正しい区分があっても、読めない区分があれば誤り", func(t *testing.T) {
		t.Parallel()
		testenv.RequireNonRoot(t, "root は権限を落としたディレクトリも読めるので、読めない区分を作れない")
		dir := mk(t, "a/x/main.go", "b/y/main.go")
		require.NoError(t, os.Chmod(filepath.Join(dir, "b"), 0o000))
		t.Cleanup(func() { _ = os.Chmod(filepath.Join(dir, "b"), 0o750) })
		_, _, err := Scan(dir)
		require.ErrorIs(t, err, fs.ErrPermission)
	})

	t.Run("木を読めなければ誤り", func(t *testing.T) {
		t.Parallel()
		_, _, err := Scan(filepath.Join(t.TempDir(), "missing"))
		require.Error(t, err)
		require.NotErrorIs(t, err, ErrNoTool)
	})
}

func Test_hasGo(t *testing.T) {
	t.Parallel()
	mk := func(t *testing.T, files map[string]bool) string {
		t.Helper()
		dir := t.TempDir()
		for name, isDir := range files {
			if isDir {
				require.NoError(t, os.Mkdir(filepath.Join(dir, name), 0o750))
				continue
			}
			require.NoError(t, os.WriteFile(filepath.Join(dir, name), nil, 0o600))
		}
		return dir
	}

	t.Run("空なら無い", func(t *testing.T) {
		t.Parallel()
		assert.False(t, hasGo(mk(t, nil)))
	})
	t.Run("Go でないファイルと、.go の名前のディレクトリだけなら無い", func(t *testing.T) {
		t.Parallel()
		assert.False(t, hasGo(mk(t, map[string]bool{"README.md": false, "x.go": true})))
	})
	t.Run("テストのファイルだけなら無い", func(t *testing.T) {
		t.Parallel()
		assert.False(t, hasGo(mk(t, map[string]bool{"x_test.go": false})))
	})
	t.Run(".go の名前のシンボリックリンクだけなら無い", func(t *testing.T) {
		t.Parallel()
		dir := mk(t, map[string]bool{"real.txt": false})
		require.NoError(t, os.Symlink("real.txt", filepath.Join(dir, "main.go")))
		assert.False(t, hasGo(dir))
	})
	t.Run(".go のファイルがあれば在る", func(t *testing.T) {
		t.Parallel()
		assert.True(t, hasGo(mk(t, map[string]bool{"main.go": false})))
	})
	t.Run("読めなければ無い", func(t *testing.T) {
		t.Parallel()
		assert.False(t, hasGo(filepath.Join(t.TempDir(), "missing")))
	})
}
