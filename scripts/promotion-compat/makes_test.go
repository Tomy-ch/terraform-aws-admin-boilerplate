package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// makeDir は、Makefile と .makefiles/a.mk を mk の本文で置いたディレクトリを返します。
func makeDir(t *testing.T, mk string) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, ".makefiles"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Makefile"), []byte(makefile), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".makefiles", "a.mk"), []byte(mk), 0o600))
	return dir
}

func Test_makeReasons(t *testing.T) {
	t.Parallel()

	t.Run("base の commit を checkout した後の make の入口が先頭に在れば理由なし", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, makeReasons(makeDir(t, makeMK), "admin", wfOf(okFiles())))
	})

	t.Run("先頭の Makefile に無い入口を呼べば理由にする", func(t *testing.T) {
		t.Parallel()
		mk := strings.Replace(makeMK, ".PHONY: promotion-lock-gate ## b\npromotion-lock-gate:\n\t@true\n", "", 1)
		require.NotEqual(t, makeMK, mk)
		got := makeReasons(makeDir(t, mk), "admin", wfOf(okFiles()))
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "make の入口 promotion-lock-gate")
	})

	t.Run("checkout の前の step の make は照らさない", func(t *testing.T) {
		t.Parallel()
		files := okFiles()
		files["deploy-gate-admin.yaml"] = strings.Replace(files["deploy-gate-admin.yaml"], "      - uses: actions/checkout@abc", "      - run: make not-in-base\n      - uses: actions/checkout@abc", 1)
		assert.Empty(t, makeReasons(makeDir(t, makeMK), "admin", wfOf(files)))
	})

	t.Run("base の commit を checkout して make を呼ぶ step が無ければ理由にする（0件で通さない）", func(t *testing.T) {
		t.Parallel()
		files := okFiles()
		files["deploy-gate-admin.yaml"] = strings.Replace(files["deploy-gate-admin.yaml"], "ref: ${{ github.event.pull_request.base.sha }}", "ref: ${{ github.sha }}", 1)
		got := makeReasons(makeDir(t, makeMK), "admin", wfOf(files))
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "make を呼ぶ step がありません")
	})

	t.Run("workflow か Makefile を読めなければ理由にする", func(t *testing.T) {
		t.Parallel()
		assert.Len(t, makeReasons(makeDir(t, makeMK), "stg", wfOf(okFiles())), 1)
		assert.Contains(t, makeReasons(t.TempDir(), "admin", wfOf(okFiles()))[0], "Makefile を読めません")
		assert.Contains(t, makeReasons(makeDir(t, ".PHONY: a ## x\n.PHONY: a ## y\n"), "admin", wfOf(okFiles()))[0], "宣言を読めません")
	})
}

func Test_makeTargets(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []string{"a", "b"}, makeTargets("make -k a b RUNNER_MODE=host"))
	assert.Equal(t, []string{"x", "y"}, makeTargets("set -e\nmake x && echo ok\ncd d; make y"))
	assert.Empty(t, makeTargets("echo make"))
	assert.Empty(t, makeTargets(""))
}
