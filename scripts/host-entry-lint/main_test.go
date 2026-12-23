package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_run(t *testing.T) {
	t.Parallel()
	t.Run("印と証拠が揃えば 0 で、件数を出す", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, soundTree())
		var out bytes.Buffer
		code, err := run([]string{"check"}, root, fakeDeps(t, map[string]string{"dk": dockerSrc, "mk": plainSrc}), nil, &out)
		require.NoError(t, err)
		assert.Equal(t, 0, code)
		assert.Contains(t, out.String(), "呼び出し 2 件（道具 2 個）")
	})
	t.Run("前提を要さない道具の入口を RUN_SCRIPT_HOST に替えると、印が無いので 1", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		tree := soundTree()
		tree[".makefiles/a.mk"] = strings.Replace(tree[".makefiles/a.mk"], "$(call RUN_SCRIPT,dk,run)", "$(call RUN_SCRIPT_HOST,dk,run)", 1)
		writeTree(t, root, tree)
		code, err := run([]string{"check"}, root, fakeDeps(t, map[string]string{"dk": dockerSrc, "mk": plainSrc}), nil, &bytes.Buffer{})
		require.ErrorIs(t, err, errUnmarked)
		assert.Equal(t, 1, code)
	})
	t.Run("印の区分の前提を道具が使わなければ 1", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, soundTree())
		code, err := run([]string{"check"}, root, fakeDeps(t, map[string]string{"dk": plainSrc, "mk": plainSrc}), nil, &bytes.Buffer{})
		require.ErrorIs(t, err, errEvidence)
		assert.Equal(t, 1, code)
	})
	t.Run("report は道具ごとに証拠の在る区分を出す", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, soundTree())
		var out bytes.Buffer
		code, err := run([]string{"report"}, root, fakeDeps(t, map[string]string{"dk": dockerSrc, "mk": plainSrc}), nil, &out)
		require.NoError(t, err)
		assert.Equal(t, 0, code)
		assert.Equal(t, "dk: docker\nmk: \n", out.String())
	})
	t.Run("使い方の誤り・読めない木・辿れない道具・読めない hook の設定は 2", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, soundTree())
		deps := fakeDeps(t, map[string]string{"dk": dockerSrc, "mk": plainSrc})
		code, err := run(nil, root, deps, nil, &bytes.Buffer{})
		require.ErrorIs(t, err, errUsage)
		assert.Equal(t, 2, code)
		code, err = run([]string{"check"}, t.TempDir(), deps, nil, &bytes.Buffer{})
		require.Error(t, err)
		assert.Equal(t, 2, code)
		code, err = run([]string{"check"}, root, fakeDeps(t, map[string]string{"dk": dockerSrc}), nil, &bytes.Buffer{})
		require.ErrorIs(t, err, errDeps)
		assert.Equal(t, 2, code)
		require.NoError(t, os.Remove(filepath.Join(root, hookFile)))
		code, err = run([]string{"check"}, root, deps, nil, &bytes.Buffer{})
		require.ErrorIs(t, err, errHooks)
		assert.Equal(t, 2, code)
	})
}

func Test_scanAll(t *testing.T) {
	t.Parallel()
	t.Run("include を辿った各ファイルの呼び出しと印を返す", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, soundTree())
		calls, markers, err := scanAll(root)
		require.NoError(t, err)
		require.Len(t, calls, 2)
		assert.Equal(t, call{File: ".makefiles/a.mk", Line: 7, Prefix: "RUN_SCRIPT_HOST", Tool: "dk", owner: "target:scan"}, calls[0])
		assert.Len(t, markers, 2)
	})
	t.Run("ホストの呼び出しが1つも無ければ errNoCalls", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, map[string]string{"Makefile": "a:\n\t@$(call RUN_SCRIPT,x,y)\n"})
		_, _, err := scanAll(root)
		require.ErrorIs(t, err, errNoCalls)
	})
	t.Run("字面の数と解釈した数が食い違えば errCount", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, map[string]string{"Makefile": "# host(x): docker — r\na:\n\t@$(RUN_SCRIPT_HOST) x\n"})
		_, _, err := scanAll(root)
		require.ErrorIs(t, err, errCount)
	})
}

func Test_check(t *testing.T) {
	t.Parallel()
	docker := map[string]facts{"dk": {callArgs: []string{"docker"}}}
	mk := func(owners ...string) *marker {
		return &marker{File: "a.mk", Line: 1, Tool: "dk", Categories: []string{"docker"}, owners: owners}
	}
	t.Run("持ち主の印があれば通り、印に使われた印として数える", func(t *testing.T) {
		t.Parallel()
		m := mk("target:a")
		errs := check([]call{{File: "a.mk", Tool: "dk", owner: "target:a", Prefix: "RUN_SCRIPT_HOST"}}, []*marker{m}, docker, nil, nil)
		assert.Empty(t, errs)
		assert.True(t, m.used)
	})
	t.Run("別の持ち主・別の道具・別のファイルの印には当たらない", func(t *testing.T) {
		t.Parallel()
		for _, m := range []*marker{mk("target:b"), {File: "a.mk", Tool: "other", Categories: []string{"docker"}, owners: []string{"target:a"}}, {File: "b.mk", Tool: "dk", Categories: []string{"docker"}, owners: []string{"target:a"}}} {
			errs := check([]call{{File: "a.mk", Tool: "dk", owner: "target:a"}}, []*marker{m}, docker, nil, nil)
			require.NotEmpty(t, errs)
			assert.ErrorIs(t, errs[0], errUnmarked)
		}
	})
	t.Run("呼び出しの無い印は errStale", func(t *testing.T) {
		t.Parallel()
		errs := check(nil, []*marker{mk("target:a")}, docker, nil, nil)
		require.Len(t, errs, 1)
		assert.ErrorIs(t, errs[0], errStale)
	})
	t.Run("GITHUB の前置きの入口は github の区分を要する", func(t *testing.T) {
		t.Parallel()
		errs := check([]call{{File: "a.mk", Tool: "dk", owner: "target:a", Prefix: "RUN_SCRIPT_HOST_GITHUB"}}, []*marker{mk("target:a")}, docker, nil, nil)
		require.Len(t, errs, 1)
		assert.ErrorIs(t, errs[0], errGitHub)
	})
	t.Run("agent-hook は、印の入口を hook の設定が呼ぶときだけ通る", func(t *testing.T) {
		t.Parallel()
		m := &marker{File: "a.mk", Tool: "dk", Categories: []string{"agent-hook"}, owners: []string{"target:a"}}
		c := []call{{File: "a.mk", Tool: "dk", owner: "target:a"}}
		assert.Empty(t, check(c, []*marker{m}, docker, []string{"a"}, nil))
		m.used = false
		errs := check(c, []*marker{m}, docker, []string{"b"}, nil)
		require.Len(t, errs, 1)
		assert.ErrorIs(t, errs[0], errEvidence)
	})
	help := map[[2]string]string{{"makefiles-readme", "help"}: "r"}
	t.Run("証拠を問わない表の組は証拠を見ず、組に印のある入口が無ければ errExempt", func(t *testing.T) {
		t.Parallel()
		m := &marker{File: "Makefile", Tool: "makefiles-readme", Categories: []string{"terminal"}, owners: []string{"target:help"}}
		c := []call{{File: "Makefile", Tool: "makefiles-readme", owner: "target:help"}}
		assert.Empty(t, check(c, []*marker{m}, map[string]facts{"makefiles-readme": {}}, nil, help))
		errs := check(nil, nil, nil, nil, help)
		require.Len(t, errs, 1)
		assert.ErrorIs(t, errs[0], errExempt)
	})
}

func Test_exempt(t *testing.T) {
	t.Parallel()
	help := map[[2]string]string{{"makefiles-readme", "help"}: "r"}
	assert.True(t, exempt(&marker{Tool: "makefiles-readme", owners: []string{"target:help"}}, help))
	assert.False(t, exempt(&marker{Tool: "makefiles-readme", owners: []string{"target:other"}}, help))
	assert.False(t, exempt(&marker{Tool: "other", owners: []string{"target:help"}}, help))
}

func Test_hookTargets(t *testing.T) {
	t.Parallel()
	t.Run("hook の設定が make で呼ぶ target を、option を飛ばして返す", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, map[string]string{hookFile: "a:\n  run: make -s mark NAME=x\nb:\n  run: make lint\nc:\n  run: echo make\n"})
		got, err := hookTargets(root)
		require.NoError(t, err)
		assert.Equal(t, []string{"mark", "lint"}, got)
	})
	t.Run("読めなければ errHooks", func(t *testing.T) {
		t.Parallel()
		_, err := hookTargets(t.TempDir())
		require.ErrorIs(t, err, errHooks)
	})
}

func Test_report(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	report(&out, map[string]facts{"b": {callArgs: []string{"git", "fetch", "gh"}}, "a": {stdin: true}})
	assert.Equal(t, "a: terminal\nb: git,github\n", out.String())
}

func Test_listDeps(t *testing.T) {
	t.Parallel()
	t.Run("道具から辿れるこのモジュールの package と非テストのファイルを返す", func(t *testing.T) {
		t.Parallel()
		pkgs, err := listDeps("..", "host-entry-lint")
		require.NoError(t, err)
		var dirs []string
		for _, p := range pkgs {
			dirs = append(dirs, filepath.Base(p.Dir))
			if filepath.Base(p.Dir) == "host-entry-lint" {
				assert.Contains(t, p.Files, "main.go")
				assert.NotContains(t, p.Files, "main_test.go")
			}
		}
		assert.Contains(t, dirs, "makedecl")
		assert.NotContains(t, dirs, "testify", "モジュールの外は含めない")
	})
	t.Run("無い道具は誤り", func(t *testing.T) {
		t.Parallel()
		_, err := listDeps("..", "no-such-tool")
		require.Error(t, err)
	})
}
