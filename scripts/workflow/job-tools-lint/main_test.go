package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/lintreport"
)

const e2eMakefile = `include .makefiles/x.mk
fmt mixed dyn:
	@sh -c 'set -eu; mkdir -p tmp/bin; go -C scripts build -o "$$PWD/tmp/bin/tool" ./g/tool; exec "./tmp/bin/tool" $@'
both:
	@$(MAKE) --no-print-directory fmt && typos --version
`

func e2eWorkflow(tools string) string {
	return lines(
		"name: t",
		"on: pull_request",
		"jobs:",
		"  fmt:",
		"    runs-on: ubuntu-24.04",
		"    steps:",
		"      - uses: ./.github/actions/setup-mise",
		"        with:",
		"          tools: "+tools,
		"      - run: make fmt RUNNER_MODE=host",
	)
}

const e2eDecl = `{
	"commands": {"sh": {"from": "runner"}, "mkdir": {"from": "runner"}, "go": {"from": "go"}, "terraform": {"from": "mise:aqua:hashicorp/terraform"}}
}`

// e2eRepo は、Makefile・workflow・宣言・scripts/ の Go module を持つ小さな木を作ります。
func e2eRepo(t *testing.T, workflow, declJSON string) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"Makefile":                      e2eMakefile,
		".makefiles/x.mk":               "",
		".github/workflows/a.yaml":      workflow,
		".github/job-tools.json":        declJSON,
		"scripts/go.mod":                "module " + modulePath + "\n\ngo 1.22\n",
		"scripts/g/tool/main.go":        fixtureTool,
		"scripts/lib/hook/hook.go":      fixtureHook,
		"scripts/lib/hook/hook_test.go": "package hook\nfunc TestX(t *testing.T) { testenv.RequireShellcheck(t) }\n",
	}
	for p, c := range files {
		full := filepath.Join(dir, p)
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o750))
		require.NoError(t, os.WriteFile(full, []byte(c), 0o600))
	}
	return dir
}

func e2eEnv(t *testing.T, repo string) env {
	t.Helper()
	_, err := exec.LookPath("make")
	require.NoError(t, err)
	self, err := os.Executable()
	require.NoError(t, err)
	return env{repo: repo, self: self, emptyDir: t.TempDir()}
}

func Test_run(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		repo := e2eRepo(t, e2eWorkflow("go aqua:hashicorp/terraform"), e2eDecl)
		var out bytes.Buffer
		require.NoError(t, run(context.Background(), e2eEnv(t, repo), &out))
		assert.Contains(t, out.String(), "make の起動 1 件")
		assert.Contains(t, out.String(), "exclusions 0 件")
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		// 端から端まで: workflow → make の展開 → Go の道具の導出 → 足りない指定、の順に辿って落ちる。
		t.Run("Go の道具が起動する道具が tools に無い", func(t *testing.T) {
			t.Parallel()
			repo := e2eRepo(t, e2eWorkflow("go"), e2eDecl)
			var out bytes.Buffer
			err := run(context.Background(), e2eEnv(t, repo), &out)
			require.ErrorIs(t, err, errViolations)
			assert.Contains(t, out.String(), "terraform（tool fmt）")
		})

		// 退化した入力: 既知と解けない値が混ざる関数値の先の起動（opa）を供給しない job は、過大近似で落ちる。
		t.Run("解けない関数値の先の道具が tools に無い", func(t *testing.T) {
			t.Parallel()
			wf := strings.Replace(e2eWorkflow("go aqua:hashicorp/terraform"), "make fmt", "make mixed", 1)
			d := strings.Replace(e2eDecl, `"go": {"from": "go"}`, `"go": {"from": "go"}, "opa": {"from": "mise:aqua:open-policy-agent/opa"}, "git": {"from": "runner"}, "docker": {"from": "runner"}, "tflint": {"from": "mise:aqua:terraform-linters/tflint"}, "aws": {"from": "mise:aqua:aws/aws-cli"}`, 1)
			var out bytes.Buffer
			err := run(context.Background(), e2eEnv(t, e2eRepo(t, wf, d)), &out)
			require.ErrorIs(t, err, errViolations)
			assert.Contains(t, out.String(), "opa（tool mixed）")
		})

		t.Run("名前を解けない起動が dynamic に無ければ落ちる", func(t *testing.T) {
			t.Parallel()
			wf := strings.Replace(e2eWorkflow("go aqua:hashicorp/terraform"), "make fmt", "make dyn", 1)
			err := run(context.Background(), e2eEnv(t, e2eRepo(t, wf, e2eDecl)), &bytes.Buffer{})
			require.ErrorIs(t, err, errDynMissing)
		})

		// 読める前置き（env）を経た job の供給不足は、正常な job と同居しても、その job の位置で落ちる。
		t.Run("env を経た make の job が tools を欠く", func(t *testing.T) {
			t.Parallel()
			wf := e2eWorkflow("go aqua:hashicorp/terraform") + lines(
				"  wrapped:",
				"    runs-on: ubuntu-24.04",
				"    steps:",
				"      - uses: ./.github/actions/setup-mise",
				"        with:",
				"          tools: go",
				"      - run: env A=1 make fmt RUNNER_MODE=host",
			)
			var out bytes.Buffer
			err := run(context.Background(), e2eEnv(t, e2eRepo(t, wf, e2eDecl)), &out)
			require.ErrorIs(t, err, errViolations)
			assert.Contains(t, out.String(), "job wrapped の make fmt が起動する terraform")
			assert.NotContains(t, out.String(), "job fmt の")
		})

		t.Run("子の make と同じ行の後ろの道具が tools に無い", func(t *testing.T) {
			t.Parallel()
			wf := strings.Replace(e2eWorkflow("go aqua:hashicorp/terraform"), "make fmt", "make both", 1)
			d := strings.Replace(e2eDecl, `"go": {"from": "go"}`, `"go": {"from": "go"}, "typos": {"from": "mise:aqua:crate-ci/typos"}`, 1)
			var out bytes.Buffer
			err := run(context.Background(), e2eEnv(t, e2eRepo(t, wf, d)), &out)
			require.ErrorIs(t, err, errViolations)
			assert.Contains(t, out.String(), "typos（recipe）")
		})

		// 1つの job が読めない make の起動を持てば、ほかの job が正常でも、黙って外さずに落ちる。
		t.Run("読めない make の起動の job は、正常な job と同居しても落ちる", func(t *testing.T) {
			t.Parallel()
			wf := e2eWorkflow("go aqua:hashicorp/terraform") + lines(
				"  wrapped:",
				"    runs-on: ubuntu-24.04",
				"    steps:",
				"      - run: timeout 60 make fmt RUNNER_MODE=host",
			)
			err := run(context.Background(), e2eEnv(t, e2eRepo(t, wf, e2eDecl)), &bytes.Buffer{})
			require.ErrorIs(t, err, errMakeArgs)
		})

		t.Run("古い除外は落ちる", func(t *testing.T) {
			t.Parallel()
			stale := strings.Replace(e2eDecl, "\n}", `, "exclusions": [{"tool": "tool", "sub": "fmt", "name": "opa", "at": "tool.command", "reason": "fmt の導出に出ない"}]`+"\n}", 1)
			repo := e2eRepo(t, e2eWorkflow("go aqua:hashicorp/terraform"), stale)
			err := run(context.Background(), e2eEnv(t, repo), &bytes.Buffer{})
			require.ErrorIs(t, err, errStale)
		})

		t.Run("make を走らせる job が無ければ0件のエラー", func(t *testing.T) {
			t.Parallel()
			wf := lines("jobs:", "  a:", "    steps:", "      - run: echo make x")
			err := run(context.Background(), e2eEnv(t, e2eRepo(t, wf, e2eDecl)), &bytes.Buffer{})
			require.ErrorIs(t, err, errNoTarget)
		})

		t.Run("宣言が無ければ落ちる", func(t *testing.T) {
			t.Parallel()
			repo := e2eRepo(t, e2eWorkflow("go"), e2eDecl)
			require.NoError(t, os.Remove(filepath.Join(repo, ".github", "job-tools.json")))
			require.ErrorIs(t, run(context.Background(), e2eEnv(t, repo), &bytes.Buffer{}), errDecl)
		})

		t.Run("make の定義に展開できない形があれば落ちる", func(t *testing.T) {
			t.Parallel()
			repo := e2eRepo(t, e2eWorkflow("go"), e2eDecl)
			require.NoError(t, os.WriteFile(filepath.Join(repo, ".makefiles", "x.mk"), []byte(".ONESHELL:\n"), 0o600))
			require.ErrorIs(t, run(context.Background(), e2eEnv(t, repo), &bytes.Buffer{}), errPrecheck)
		})

		t.Run("壊れた workflow が1つでもあれば落ちる", func(t *testing.T) {
			t.Parallel()
			repo := e2eRepo(t, e2eWorkflow("go"), e2eDecl)
			require.NoError(t, os.WriteFile(filepath.Join(repo, ".github", "workflows", "b.yml"), []byte("jobs: [\n"), 0o600))
			require.ErrorIs(t, run(context.Background(), e2eEnv(t, repo), &bytes.Buffer{}), errRead)
		})

		t.Run("入口を展開できなければ落ちる", func(t *testing.T) {
			t.Parallel()
			wf := strings.Replace(e2eWorkflow("go"), "make fmt", "make no-such-target", 1)
			require.ErrorIs(t, run(context.Background(), e2eEnv(t, e2eRepo(t, wf, e2eDecl)), &bytes.Buffer{}), errExpand)
		})
	})
}

func Test_runMain(t *testing.T) {
	t.Skip("作業ディレクトリ・自分自身のパス・PATH の make から run の引数を組むだけで、判断を持たない")
}

func Test_report(t *testing.T) {
	t.Parallel()

	t.Run("何も無ければ確認の行を書いて成功する", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		require.NoError(t, report(&out, "S", nil, nil, nil))
		assert.Equal(t, "✅ job-tools-lint: S を確認しました\n", out.String())
	})

	t.Run("違反があれば、ファイルと行の順に並べて書き errViolations を返す", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		findings := []lintreport.Finding{{File: "b.yaml", Line: 1, Message: "m2"}, {File: "a.yaml", Line: 3, Message: "m1"}}
		err := report(&out, "S", findings, []string{"dyn"}, []string{"old"})
		require.ErrorIs(t, err, errViolations)
		assert.Equal(t, "❌ job-tools-lint: S\n\n  a.yaml\n    :3  m1\n\n  b.yaml\n    :1  m2\n❌ dyn\n❌ old\n", out.String())
	})

	t.Run("違反が無く dynamic に無い起動があれば errDynMissing", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		require.ErrorIs(t, report(&out, "S", nil, []string{"dyn"}, []string{"old"}), errDynMissing)
		assert.Equal(t, "❌ job-tools-lint: S\n\n❌ dyn\n❌ old\n", out.String())
	})

	t.Run("使われない宣言だけなら errStale", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		require.ErrorIs(t, report(&out, "S", nil, nil, []string{"old"}), errStale)
		assert.Equal(t, "❌ job-tools-lint: S\n\n❌ old\n", out.String())
	})
}

func Test_collectMakes(t *testing.T) {
	t.Parallel()
	f, err := readWorkflow("w.yaml", []byte(lines(
		"jobs:",
		"  a:",
		"    steps:",
		"      - run: make x",
		"      - run: make y && make z",
		"  b:",
		"    steps:",
		"      - run: echo hi",
		"  c:",
		"    uses: ./o.yaml",
	)))
	require.NoError(t, err)
	makes, jobs, err := collectMakes([]wfFile{f})
	require.NoError(t, err)
	assert.Len(t, makes, 3)
	assert.Equal(t, 1, jobs, "make を走らせる job だけを数える")

	bad, err := readWorkflow("w.yaml", []byte(lines("jobs:", "  a:", "    steps:", "      - run: make \"$t\"")))
	require.NoError(t, err)
	_, _, err = collectMakes([]wfFile{bad})
	require.ErrorIs(t, err, errMakeArgs)
}

func Test_readWorkflows(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.yaml"), []byte(lines("jobs:", "  a:", "    steps:", "      - run: make x")), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "README.md"), []byte("x"), 0o600))
	require.NoError(t, os.Mkdir(filepath.Join(dir, "sub"), 0o750))
	files, err := readWorkflows(dir, ".github/workflows")
	require.NoError(t, err)
	require.Len(t, files, 1)
	assert.Equal(t, ".github/workflows/a.yaml", files[0].Path, "位置は木からの相対パス")

	_, err = readWorkflows(t.TempDir(), "x")
	require.ErrorIs(t, err, errRead, "workflow が無い")
	_, err = readWorkflows(filepath.Join(dir, "missing"), "x")
	require.ErrorIs(t, err, errRead, "ディレクトリが無い")
}

func Test_sortedKeys(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []string{"a", "b"}, sortedKeys(map[string]int{"b": 1, "a": 2}))
	assert.Empty(t, sortedKeys(map[string]bool{}))
}

func Test_goTools(t *testing.T) {
	t.Parallel()
	inv := func(goal string) []stepMake {
		return []stepMake{{Point: runPoint{Job: &wfJob{File: "w.yaml", ID: "j"}}, Line: 4, Inv: makeInvocation{Args: []string{goal}}}}
	}

	t.Run("make の起動の Go の道具と dynamic の tool: の名前を並べて返す", func(t *testing.T) {
		t.Parallel()
		d := &decl{Dynamic: []dynamicDecl{{Runs: "tool:b"}, {Runs: "tool:"}, {Runs: "make"}, {Runs: "name:a"}}}
		got, err := goTools(context.Background(), fixtureAnalyzer(t), inv("iac-scan"), d)
		require.NoError(t, err)
		assert.Equal(t, []string{"b", "check-set"}, got)
	})

	t.Run("展開の誤りは make の起動の位置つきで返す", func(t *testing.T) {
		t.Parallel()
		_, err := goTools(context.Background(), fixtureAnalyzer(t), inv("query"), &decl{})
		require.ErrorIs(t, err, errCollect)
		assert.Contains(t, err.Error(), "w.yaml:4")
	})
}
