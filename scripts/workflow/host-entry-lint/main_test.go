package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/makedecl"
)

func Test_run(t *testing.T) {
	t.Parallel()
	t.Run("印と証拠が揃えば 0 で、件数を出す", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, soundTree())
		var out bytes.Buffer
		code, err := run([]string{"check"}, root, fakeDeps(t, map[string]string{"g/dk": dockerSrc, "g/mk": plainSrc}), nil, &out)
		require.NoError(t, err)
		assert.Equal(t, 0, code)
		assert.Contains(t, out.String(), "呼び出し 2 件（道具 2 個）")
	})
	t.Run("前提を要さない道具の入口を RUN_SCRIPT_HOST に替えると、印が無いので 1", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		tree := soundTree()
		tree[".makefiles/a.mk"] = strings.Replace(tree[".makefiles/a.mk"], "$(call RUN_SCRIPT,g/dk,run)", "$(call RUN_SCRIPT_HOST,g/dk,run)", 1)
		writeTree(t, root, tree)
		code, err := run([]string{"check"}, root, fakeDeps(t, map[string]string{"g/dk": dockerSrc, "g/mk": plainSrc}), nil, &bytes.Buffer{})
		require.ErrorIs(t, err, errUnmarked)
		assert.Equal(t, 1, code)
	})
	t.Run("印の区分の前提を道具が使わなければ 1", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, soundTree())
		code, err := run([]string{"check"}, root, fakeDeps(t, map[string]string{"g/dk": plainSrc, "g/mk": plainSrc}), nil, &bytes.Buffer{})
		require.ErrorIs(t, err, errEvidence)
		assert.Equal(t, 1, code)
	})
	t.Run("report は道具ごとに証拠の在る区分を出す", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, soundTree())
		var out bytes.Buffer
		code, err := run([]string{"report"}, root, fakeDeps(t, map[string]string{"g/dk": dockerSrc, "g/mk": plainSrc}), nil, &out)
		require.NoError(t, err)
		assert.Equal(t, 0, code)
		assert.Equal(t, "g/dk: docker\ng/mk: \n", out.String())
	})
	t.Run("使い方の誤りは 2", func(t *testing.T) {
		t.Parallel()
		code, err := run(nil, t.TempDir(), fakeDeps(t, nil), nil, &bytes.Buffer{})
		require.ErrorIs(t, err, errUsage)
		assert.Equal(t, 2, code)
	})
	t.Run("include の先が読めなければ ErrRead で 2", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		tree := soundTree()
		tree["Makefile"] += "include .makefiles/missing.mk\n"
		writeTree(t, root, tree)
		code, err := run([]string{"check"}, root, fakeDeps(t, map[string]string{"g/dk": dockerSrc, "g/mk": plainSrc}), nil, &bytes.Buffer{})
		require.ErrorIs(t, err, makedecl.ErrRead)
		assert.Equal(t, 2, code)
	})
	t.Run("道具を辿れなければ、どの誤りでも errDeps で 2", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, soundTree())
		deps := func(string) ([]pkgFiles, error) { return nil, os.ErrPermission }
		code, err := run([]string{"check"}, root, deps, nil, &bytes.Buffer{})
		require.ErrorIs(t, err, errDeps)
		assert.Equal(t, 2, code)
	})
	t.Run("道具の Go のファイルを開けなければ errShape で 2", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, soundTree())
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "a.go"), []byte(dockerSrc), 0o600))
		deps := func(string) ([]pkgFiles, error) {
			return []pkgFiles{{Dir: dir, Files: []string{"a.go", "missing.go"}}}, nil
		}
		code, err := run([]string{"check"}, root, deps, nil, &bytes.Buffer{})
		require.ErrorIs(t, err, errShape)
		assert.Equal(t, 2, code)
	})
	t.Run("hook の設定が読めなければ errHooks で 2", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, soundTree())
		require.NoError(t, os.Remove(filepath.Join(root, hookFile)))
		code, err := run([]string{"check"}, root, fakeDeps(t, map[string]string{"g/dk": dockerSrc, "g/mk": plainSrc}), nil, &bytes.Buffer{})
		require.ErrorIs(t, err, errHooks)
		assert.Equal(t, 2, code)
	})
	t.Run("規則の target のどれかを hook が呼ばなければ agent-hook は落ち、すべてを呼べば通る", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		tree := soundTree()
		tree[".makefiles/a.mk"] = strings.Replace(tree[".makefiles/a.mk"], "\nmark:\n", "\nmark other:\n", 1)
		writeTree(t, root, tree)
		deps := fakeDeps(t, map[string]string{"g/dk": dockerSrc, "g/mk": plainSrc})
		_, err := run([]string{"check"}, root, deps, nil, &bytes.Buffer{})
		require.ErrorIs(t, err, errEvidence)
		writeTree(t, root, map[string]string{hookFile: "post-commit:\n  commands:\n    m:\n      run: make -s mark\n    o:\n      run: make -s other\n"})
		code, err := run([]string{"check"}, root, deps, nil, &bytes.Buffer{})
		require.NoError(t, err)
		assert.Equal(t, 0, code)
	})
	t.Run("GITHUB の前置きは github の印と証拠で通り、ほかの区分だけなら errGitHub", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		tree := soundTree()
		tree[".makefiles/a.mk"] += "\n# host(g/gt): github — r\ngh-entry:\n\t@$(call RUN_SCRIPT_HOST_GITHUB_ARGS,g/gt) list\n"
		writeTree(t, root, tree)
		ghSrc := "package main\nimport \"os/exec\"\nfunc f() { _ = exec.Command(\"gh\", \"api\") }\n"
		code, err := run([]string{"check"}, root, fakeDeps(t, map[string]string{"g/dk": dockerSrc, "g/mk": plainSrc, "g/gt": ghSrc}), nil, &bytes.Buffer{})
		require.NoError(t, err)
		assert.Equal(t, 0, code)
		tree[".makefiles/a.mk"] = strings.Replace(tree[".makefiles/a.mk"], "# host(g/gt): github — r", "# host(g/gt): docker — r", 1)
		writeTree(t, root, tree)
		_, err = run([]string{"check"}, root, fakeDeps(t, map[string]string{"g/dk": dockerSrc, "g/mk": plainSrc, "g/gt": dockerSrc}), nil, &bytes.Buffer{})
		require.ErrorIs(t, err, errGitHub)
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
		assert.Equal(t, call{File: ".makefiles/a.mk", Line: 5, Prefix: "RUN_SCRIPT_HOST", Tool: "g/dk", text: "$(call RUN_SCRIPT_HOST,g/dk,run)", owner: "target:scan", targets: []string{"scan"}}, calls[0])
		assert.Len(t, markers, 2)
	})
	t.Run("ホストの呼び出しが1つも無ければ errNoCalls", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, map[string]string{"Makefile": "a:\n\t@$(call RUN_SCRIPT,g/x,y)\n"})
		_, _, err := scanAll(root)
		require.ErrorIs(t, err, errNoCalls)
	})
	t.Run("字面の数と解釈した数が食い違えば errCount", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, map[string]string{"Makefile": "# host(g/x): docker — r\na:\n\t@$(RUN_SCRIPT_HOST) x\n"})
		_, _, err := scanAll(root)
		require.ErrorIs(t, err, errCount)
		root = t.TempDir()
		writeTree(t, root, map[string]string{"Makefile": "# host(g/x): docker — r\na:\n\t@$(call RUN_SCRIPT_HOST,g/x,run)\n\t@$(RUN_SCRIPT_HOST) x\n"})
		_, _, err = scanAll(root)
		require.ErrorIs(t, err, errCount, "字面2件・解釈1件")
	})
}

func Test_check(t *testing.T) {
	t.Parallel()
	docker := map[string]facts{"g/dk": {callArgs: []string{"docker"}}}
	mk := func(cats []string, owners ...string) *marker {
		return &marker{File: "a.mk", Line: 1, Tool: "g/dk", Categories: cats, owners: owners}
	}
	at := func(owner string, targets ...string) []call {
		return []call{{File: "a.mk", Line: 3, Tool: "g/dk", owner: owner, Prefix: "RUN_SCRIPT_HOST", targets: targets}}
	}
	t.Run("持ち主の印があれば通り、使われた印として数える", func(t *testing.T) {
		t.Parallel()
		m := mk([]string{"docker"}, "target:a")
		assert.Empty(t, check(at("target:a"), []*marker{m}, docker, nil, nil))
		assert.True(t, m.used)
	})
	t.Run("別の持ち主・別の道具・別のファイルの印には当たらない", func(t *testing.T) {
		t.Parallel()
		for _, m := range []*marker{mk([]string{"docker"}, "target:b"), {File: "a.mk", Tool: "other", Categories: []string{"docker"}, owners: []string{"target:a"}}, {File: "b.mk", Tool: "g/dk", Categories: []string{"docker"}, owners: []string{"target:a"}}} {
			errs := check(at("target:a"), []*marker{m}, docker, nil, nil)
			require.NotEmpty(t, errs)
			assert.ErrorIs(t, errs[0], errUnmarked)
		}
	})
	t.Run("呼び出しの無い印は errStale", func(t *testing.T) {
		t.Parallel()
		errs := check(nil, []*marker{mk([]string{"docker"}, "target:a")}, docker, nil, nil)
		require.Len(t, errs, 1)
		assert.ErrorIs(t, errs[0], errStale)
	})
	t.Run("証拠の無い区分は、印ごとに1つの errEvidence", func(t *testing.T) {
		t.Parallel()
		m := mk([]string{"docker", "terraform"}, "target:a")
		errs := check(append(at("target:a"), at("target:a")...), []*marker{m}, docker, nil, nil)
		require.Len(t, errs, 1)
		assert.ErrorIs(t, errs[0], errEvidence)
	})
	t.Run("GITHUB の前置きの入口は github の区分を要する", func(t *testing.T) {
		t.Parallel()
		c := at("target:a")
		c[0].Prefix = "RUN_SCRIPT_HOST_GITHUB"
		errs := check(c, []*marker{mk([]string{"docker"}, "target:a")}, docker, nil, nil)
		require.Len(t, errs, 1)
		assert.ErrorIs(t, errs[0], errGitHub)
	})
	t.Run("agent-hook は、呼び出しの入口の target を hook の設定が呼ぶときだけ通り、印の別の持ち主を借りない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, check(at("target:a", "a"), []*marker{mk([]string{"agent-hook"}, "target:a")}, docker, []string{"a"}, nil))
		errs := check(at("target:a", "a"), []*marker{mk([]string{"agent-hook"}, "target:a", "target:b")}, docker, []string{"b"}, nil)
		require.Len(t, errs, 1)
		assert.ErrorIs(t, errs[0], errEvidence)
		errs = check(at("target:mark", "mark", "manual"), []*marker{mk([]string{"agent-hook"}, "target:mark", "target:manual")}, docker, []string{"mark"}, nil)
		require.Len(t, errs, 1, "規則のほかの target から起動できるなら、毎回の hook の起動でない")
		assert.ErrorIs(t, errs[0], errEvidence)
		errs = check(at("define:D@1"), []*marker{mk([]string{"agent-hook"}, "define:D@1")}, docker, []string{"D"}, nil)
		require.Len(t, errs, 1, "target でない持ち主は hook で呼ばれない")
	})
	t.Run("ci-runner は、呼び出しの行か道具のコードが CI の runner の環境変数を使うときだけ通る", func(t *testing.T) {
		t.Parallel()
		c := at("target:a")
		c[0].text = `$(call RUN_SCRIPT_HOST,g/dk,a --base "$${BASE_SHA:-}" --summary "$${GITHUB_STEP_SUMMARY:-}")`
		assert.Empty(t, check(c, []*marker{mk([]string{"ci-runner"}, "target:a")}, docker, nil, nil))
		errs := check(at("target:a"), []*marker{mk([]string{"ci-runner"}, "target:a")}, docker, nil, nil)
		require.Len(t, errs, 1)
		assert.ErrorIs(t, errs[0], errEvidence)
	})
	t.Run("証拠を問わない表は、呼び出しの入口の target と表の区分にだけ効き、使われない行は errExempt", func(t *testing.T) {
		t.Parallel()
		ex := map[[2]string]exemption{{"g/dk", "help"}: {Categories: []string{"terminal"}}}
		assert.Empty(t, check(at("target:help", "help"), []*marker{mk([]string{"terminal"}, "target:help")}, docker, nil, ex))
		errs := check(at("target:help", "help"), []*marker{mk([]string{"aws"}, "target:help")}, docker, nil, ex)
		require.Len(t, errs, 2, "表に無い区分は証拠を問い、表の行は使われない")
		assert.ErrorIs(t, errs[0], errEvidence)
		assert.ErrorIs(t, errs[1], errExempt)
		errs = check(at("target:other", "other"), []*marker{mk([]string{"terminal"}, "target:help", "target:other")}, docker, nil, ex)
		require.Len(t, errs, 2, "印が help も持っていても、other の呼び出しは表を借りない")
		assert.ErrorIs(t, errs[0], errEvidence)
		assert.ErrorIs(t, errs[1], errExempt)
		errs = check(at("target:help", "help", "other"), []*marker{mk([]string{"terminal"}, "target:help")}, docker, nil, ex)
		require.Len(t, errs, 2, "規則が他の target も持てば、表は効かない")
		assert.ErrorIs(t, errs[0], errEvidence)
		assert.ErrorIs(t, errs[1], errExempt)
		ex2 := map[[2]string]exemption{{"g/dk", "help"}: {Categories: []string{"terminal", "aws"}}}
		errs = check(at("target:help", "help"), []*marker{mk([]string{"terminal"}, "target:help")}, docker, nil, ex2)
		require.Len(t, errs, 1, "表の行の区分のうち使われないものは落とす")
		assert.ErrorIs(t, errs[0], errExempt)
	})
}

func Test_targetOf(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "a", targetOf("target:a"))
	assert.Empty(t, targetOf("define:a@1"))
	assert.Empty(t, targetOf("line:3"))
}

func Test_hookTargets(t *testing.T) {
	t.Parallel()
	t.Run("条件を持たない commands の run の先頭の make の target を、option を飛ばして返す", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, map[string]string{hookFile: "post-commit:\n  commands:\n    a:\n      run: make -s mark NAME=x || true\n" +
			"pre-commit:\n  commands:\n    b:\n      glob: '*.go'\n      run: make lint\n    c:\n      run: echo ok # make -s other\n    d:\n      skip: true\n      run: make skipped\n    e:\n      run: make -n dry\n    g:\n      files: git diff\n      run: make files-only\n    h:\n      only: [ref: main]\n      run: make only-only\n    f:\n      run: make mark.extra\n"})
		got, err := hookTargets(root)
		require.NoError(t, err)
		assert.Equal(t, []string{"mark"}, got, "条件つき・コメントの中・skip・-n・語の途中は毎回の起動でない")
	})
	t.Run("読めないか解釈できなければ errHooks", func(t *testing.T) {
		t.Parallel()
		_, err := hookTargets(t.TempDir())
		require.ErrorIs(t, err, errHooks)
		root := t.TempDir()
		writeTree(t, root, map[string]string{hookFile: "a: [\n"})
		_, err = hookTargets(root)
		require.ErrorIs(t, err, errHooks)
		root = t.TempDir()
		writeTree(t, root, map[string]string{hookFile: "post-commit:\n  commands:\n    a:\n      run: [make, mark]\n"})
		_, err = hookTargets(root)
		require.ErrorIs(t, err, errHooks, "run が文字列でなければ読めない")
		root = t.TempDir()
		writeTree(t, root, map[string]string{hookFile: "pre-commit:\n  commands:\n    a:\n      glob: '*.go'\n      run: [make, mark]\n"})
		_, err = hookTargets(root)
		require.ErrorIs(t, err, errHooks, "条件つきでも run が文字列でなければ読めない")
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
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{
			"go.mod":            "module m\n\ngo 1.21\n",
			"tool/main.go":      "package main\nimport (\n\t\"fmt\"\n\t\"m/lib\"\n)\nfunc main() { fmt.Println(lib.X) }\n",
			"tool/main_test.go": "package main\n",
			"lib/lib.go":        "package lib\nconst X = 1\n",
			"other/o.go":        "package other\n",
		})
		pkgs, err := listDeps(dir, "tool")
		require.NoError(t, err)
		got := map[string][]string{}
		for _, p := range pkgs {
			got[filepath.Base(p.Dir)] = p.Files
		}
		assert.Equal(t, map[string][]string{"tool": {"main.go"}, "lib": {"lib.go"}}, got, "標準ライブラリ・テスト・辿れない package は含めない")
	})
	t.Run("無い道具は誤り", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"go.mod": "module m\n\ngo 1.21\n"})
		_, err := listDeps(dir, "no-such-tool")
		require.Error(t, err)
	})
}

func Test_hookMakeTarget(t *testing.T) {
	t.Parallel()
	for run, want := range map[string]string{
		"make -s closed-loop-mark NAME=commitAt >/dev/null 2>&1 || true": "closed-loop-mark",
		"make lint":                        "lint",
		"make -s closed-loop-mark -n":      "",
		"make -n closed-loop-mark":         "",
		"make mark.extra":                  "",
		"make mark NAME=-x":                "",
		"echo make mark":                   "",
		"make":                             "",
		"make -s a b":                      "",
		"make -s mark >/dev/null -n":       "",
		"make -s mark NAME=\"a;b\" -n":     "",
		"make -s mark > out NAME=x":        "",
		"make mark '>' -n":                 "",
		"make -s mark >/dev/null":          "mark",
		"make -s mark 2>/dev/null || true": "mark",
		`"ma\ke" mark`:                     "",
	} {
		got, ok := hookMakeTarget(run)
		assert.Equal(t, want, got, run)
		assert.Equal(t, want != "", ok, run)
	}
}
