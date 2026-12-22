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

	t.Run("base の commit を checkout する job が無ければ理由にする（0件で通さない）", func(t *testing.T) {
		t.Parallel()
		files := edited(t, "deploy-gate-admin.yaml", "ref: ${{ github.event.pull_request.base.sha }}", "ref: ${{ github.sha }}")
		got := makeReasons(makeDir(t, makeMK), "admin", wfOf(files))
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "base の commit を checkout する job がありません")
	})

	t.Run("式の空白が違っても base の commit の checkout と読み、ほかの job が通っても読めない ref は理由にする", func(t *testing.T) {
		t.Parallel()
		files := edited(t, "deploy-gate-admin.yaml", "ref: ${{ github.event.pull_request.base.sha }}", "ref: ${{github.event.pull_request.base.sha}}")
		files["deploy-gate-admin.yaml"] += "  judge:\n    runs-on: x\n    steps:\n      - uses: actions/checkout@abc\n        with:\n          ref: ${{ github.event.pull_request.base.ref }}\n      - run: make deploy-source-check\n"
		got := makeReasons(makeDir(t, makeMK), "admin", wfOf(files))
		require.Len(t, got, 1, got)
		assert.Contains(t, got[0], "job judge の checkout の ref")
	})

	t.Run("base の commit を checkout して make を読めない job は、ほかの job が通っても理由にする", func(t *testing.T) {
		t.Parallel()
		files := okFiles()
		files["deploy-gate-admin.yaml"] += "  judge:\n    runs-on: x\n    steps:\n      - uses: actions/checkout@abc\n        with:\n          ref: ${{ github.event.pull_request.base.sha }}\n      - run: $(MAKE) x\n"
		got := makeReasons(makeDir(t, makeMK), "admin", wfOf(files))
		require.Len(t, got, 1, got)
		assert.Contains(t, got[0], "job judge は base の commit を checkout するのに")
	})

	t.Run("同じ行の2つ目の make の入口も照らす", func(t *testing.T) {
		t.Parallel()
		files := edited(t, "deploy-gate-admin.yaml", "run: make deploy-source-check RUNNER_MODE=host", "run: make deploy-source-check && make not-in-base")
		got := makeReasons(makeDir(t, makeMK), "admin", wfOf(files))
		require.Len(t, got, 1, got)
		assert.Contains(t, got[0], "not-in-base")
	})

	t.Run("環境変数を前に置いた make も照らす", func(t *testing.T) {
		t.Parallel()
		files := edited(t, "deploy-gate-admin.yaml", "run: make deploy-source-check RUNNER_MODE=host", "run: |\n          make deploy-source-check\n          RUNNER_MODE=host make missing-target")
		got := makeReasons(makeDir(t, makeMK), "admin", wfOf(files))
		require.Len(t, got, 1, got)
		assert.Contains(t, got[0], "missing-target")
	})

	t.Run("path へ別の木を checkout しても、直下の木は base のまま照らす", func(t *testing.T) {
		t.Parallel()
		files := edited(t, "deploy-gate-admin.yaml", "      - run: echo", "      - uses: actions/checkout@abc\n        with:\n          path: helper\n      - run: make after-helper\n      - run: echo")
		got := makeReasons(makeDir(t, makeMK), "admin", wfOf(files))
		require.Len(t, got, 1, got)
		assert.Contains(t, got[0], "after-helper")
	})

	t.Run("working-directory で make を呼ぶ step は、どの木か読めないので理由にする", func(t *testing.T) {
		t.Parallel()
		files := edited(t, "deploy-gate-admin.yaml", "      - run: echo", "      - working-directory: helper\n        run: make deploy-source-check\n      - run: echo")
		got := makeReasons(makeDir(t, makeMK), "admin", wfOf(files))
		require.Len(t, got, 1, got)
		assert.Contains(t, got[0], "working-directory")
	})

	t.Run("引用を持つ make の呼び出しは、ほかの呼び出しが通っても理由にする", func(t *testing.T) {
		t.Parallel()
		files := edited(t, "deploy-gate-admin.yaml", "run: make deploy-source-check RUNNER_MODE=host", "run: |\n          make deploy-source-check\n          LABEL='a b' make missing-target")
		got := makeReasons(makeDir(t, makeMK), "admin", wfOf(files))
		require.Len(t, got, 1, got)
		assert.Contains(t, got[0], "make の呼び出しを読めません")
	})

	t.Run("base の commit を path へ checkout する形は理由にする", func(t *testing.T) {
		t.Parallel()
		files := okFiles()
		files["deploy-gate-admin.yaml"] += "  helper:\n    runs-on: x\n    steps:\n      - uses: actions/checkout@abc\n      - uses: actions/checkout@abc\n        with:\n          ref: ${{ github.event.pull_request.base.sha }}\n          path: helper\n      - working-directory: helper\n        run: make missing\n"
		got := makeReasons(makeDir(t, makeMK), "admin", wfOf(files))
		require.Len(t, got, 1, got)
		assert.Contains(t, got[0], `path "helper"`)
	})

	t.Run("path が . の checkout は直下の木として読む", func(t *testing.T) {
		t.Parallel()
		files := edited(t, "deploy-gate-admin.yaml", "          ref: ${{ github.event.pull_request.base.sha }}\n", "          ref: ${{ github.event.pull_request.base.sha }}\n          path: .\n")
		assert.Empty(t, makeReasons(makeDir(t, makeMK), "admin", wfOf(files)))
	})

	t.Run("後で merge の木を checkout し直した後の make は照らさない", func(t *testing.T) {
		t.Parallel()
		files := edited(t, "deploy-gate-admin.yaml", "      - run: echo", "      - uses: actions/checkout@abc\n      - run: make head-only\n      - run: echo")
		assert.Empty(t, makeReasons(makeDir(t, makeMK), "admin", wfOf(files)))
	})

	t.Run("workflow か Makefile を読めなければ理由にする", func(t *testing.T) {
		t.Parallel()
		assert.Len(t, makeReasons(makeDir(t, makeMK), "stg", wfOf(okFiles())), 1)
		assert.Contains(t, makeReasons(t.TempDir(), "admin", wfOf(okFiles()))[0], "Makefile を読めません")
		assert.Contains(t, makeReasons(makeDir(t, ".PHONY: a ## x\n.PHONY: a ## y\n"), "admin", wfOf(okFiles()))[0], "宣言を読めません")
	})
}

func Test_mentionsMake(t *testing.T) {
	t.Parallel()
	assert.True(t, mentionsMake("make x"))
	assert.True(t, mentionsMake("X=1 make x"))
	assert.False(t, mentionsMake("makefile-lint"))
	assert.False(t, mentionsMake("cmake x"))
}

func Test_makeTargets(t *testing.T) {
	t.Parallel()
	got := func(run string) []string {
		out, ok := makeTargets(run)
		require.True(t, ok, run)
		return out
	}
	assert.Equal(t, []string{"a", "b"}, got("make -k a b RUNNER_MODE=host"))
	assert.Equal(t, []string{"x", "y", "z"}, got("set -e\nmake x && make y\ncd d; make z || true"))
	assert.Equal(t, []string{"m"}, got("X=1 env Y=2 make m"))
	assert.Empty(t, got("echo make"))
	assert.Empty(t, got(""))
	for _, run := range []string{`LABEL='a b' make missing-target`, `echo "x; make b" && make a`, "make a \\"} {
		_, ok := makeTargets(run)
		assert.False(t, ok, run)
	}
}
