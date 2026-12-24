package tooldir

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValid(t *testing.T) {
	t.Parallel()

	for name, s := range map[string]string{
		"区分と道具":      "workflow/required-check-lint",
		"数字を含む":      "lint2/a1",
		"同じ名前の区分と道具": "release/release",
	} {
		assert.True(t, Valid(s), name)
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
		assert.False(t, Valid(s), name)
	}
}

func TestName(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "required-check-lint", Name("workflow/required-check-lint"))
	assert.Equal(t, "release", Name("release/release"))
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
		assert.Equal(t, []string{"a/extra: 置き場の直下に Go のファイルが無い"}, bad)
	})

	t.Run("道具が0件なら ErrNoTool", func(t *testing.T) {
		t.Parallel()
		_, _, err := Scan(mk(t, "lib/p/p.go", "go.mod"))
		require.ErrorIs(t, err, ErrNoTool)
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
	dir := t.TempDir()
	assert.False(t, hasGo(dir), "空")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "README.md"), nil, 0o600))
	require.NoError(t, os.Mkdir(filepath.Join(dir, "x.go"), 0o750))
	assert.False(t, hasGo(dir), "Go でないファイルと、.go の名前のディレクトリだけ")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), nil, 0o600))
	assert.True(t, hasGo(dir))
	assert.False(t, hasGo(filepath.Join(dir, "missing")), "読めなければ無い")
}
