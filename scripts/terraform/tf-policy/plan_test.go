package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/toolrun/tooltest"
	"scripts/lib/xerrors"
)

const planOK = `{"@level":"info","type":"test_plan","test_plan":{"format_version":"1.2","provider_format_version":"1.0","provider_schemas":{"x":{}},"resource_changes":[]}}` + "\n"

const envDeclJSON = `{"policy_plan":{"env_mock_roots":{"env-x":{"dir":"env/x","namespaces":["plan.env_x"]}}}}`

func Test_readEnvMockRoots(t *testing.T) {
	t.Parallel()

	t.Run("名前ごとの dir と namespaces を読む", func(t *testing.T) {
		t.Parallel()
		got, err := readEnvMockRoots([]byte(envDeclJSON))
		require.NoError(t, err)
		assert.Equal(t, map[string]envMockRoot{"env-x": {Dir: "env/x", Namespaces: []string{"plan.env_x"}}}, got)
	})

	t.Run("root ごとの namespaces が並びの順だけ違えば、両方の root を読む", func(t *testing.T) {
		t.Parallel()
		got, err := readEnvMockRoots([]byte(`{"policy_plan":{"env_mock_roots":{"env-x":{"dir":"env/x","namespaces":["plan.env_a","plan.env_b"]},"env-y":{"dir":"env/y","namespaces":["plan.env_b","plan.env_a"]}}}}`))
		require.NoError(t, err)
		assert.Equal(t, map[string]envMockRoot{
			"env-x": {Dir: "env/x", Namespaces: []string{"plan.env_a", "plan.env_b"}},
			"env-y": {Dir: "env/y", Namespaces: []string{"plan.env_b", "plan.env_a"}},
		}, got)
	})

	for name, decl := range map[string]string{
		"宣言が無い":                         `{"policy_plan":{}}`,
		"宣言が空":                          `{"policy_plan":{"env_mock_roots":{}}}`,
		"名前に大文字":                        `{"policy_plan":{"env_mock_roots":{"Env-x":{"dir":"env/x","namespaces":["plan.env_x"]}}}}`,
		"dir が空":                        `{"policy_plan":{"env_mock_roots":{"env-x":{"dir":"","namespaces":["plan.env_x"]}}}}`,
		"dir が基点の外":                     `{"policy_plan":{"env_mock_roots":{"env-x":{"dir":"../x","namespaces":["plan.env_x"]}}}}`,
		"dir が絶対パス":                     `{"policy_plan":{"env_mock_roots":{"env-x":{"dir":"/x","namespaces":["plan.env_x"]}}}}`,
		"namespaces が空":                 `{"policy_plan":{"env_mock_roots":{"env-x":{"dir":"env/x","namespaces":[]}}}}`,
		"namespaces に空の文字列":             `{"policy_plan":{"env_mock_roots":{"env-x":{"dir":"env/x","namespaces":[""]}}}}`,
		"namespaces が plan.env_ で始まらない": `{"policy_plan":{"env_mock_roots":{"env-x":{"dir":"env/x","namespaces":["plan.x"]}}}}`,
		"namespaces が plan.env_ だけ":     `{"policy_plan":{"env_mock_roots":{"env-x":{"dir":"env/x","namespaces":["plan.env_"]}}}}`,
		"namespaces が重なる":               `{"policy_plan":{"env_mock_roots":{"env-x":{"dir":"env/x","namespaces":["plan.env_x","plan.env_x"]}}}}`,
		"root ごとの namespaces がそろわない":    `{"policy_plan":{"env_mock_roots":{"env-x":{"dir":"env/x","namespaces":["plan.env_x"]},"env-y":{"dir":"env/y","namespaces":["plan.env_x","plan.env_y"]}}}}`,
	} {
		t.Run(name+"なら errFailed", func(t *testing.T) {
			t.Parallel()
			_, err := readEnvMockRoots([]byte(decl))
			require.ErrorIs(t, err, errFailed)
		})
	}

	t.Run("JSON でなければ errRead", func(t *testing.T) {
		t.Parallel()
		_, err := readEnvMockRoots([]byte("x"))
		require.ErrorIs(t, err, errRead)
	})
}

func Test_listEnvRoots(t *testing.T) {
	t.Parallel()

	decl := map[string]envMockRoot{"env-b": {Dir: "env/b", Namespaces: []string{"plan.env_x"}}, "env-a": {Dir: "env/a", Namespaces: []string{"plan.env_x"}}}

	t.Run("名前の辞書順に返す", func(t *testing.T) {
		t.Parallel()
		base := tree(t, map[string]string{"env/a/tests/policy-input.tftest.hcl": "", "env/b/tests/policy-input.tftest.hcl": ""})
		got, err := listEnvRoots(base, decl, nil)
		require.NoError(t, err)
		assert.Equal(t, []root{
			{name: "env-a", rel: "env/a", path: filepath.Join(base, "env/a")},
			{name: "env-b", rel: "env/b", path: filepath.Join(base, "env/b")},
		}, got)
	})

	t.Run("ディレクトリか policy-input.tftest.hcl を持たない root と、reference と重なる名前を、すべて名指して errFailed", func(t *testing.T) {
		t.Parallel()
		base := tree(t, map[string]string{"env/b/main.tf": "", "env/c/tests/policy-input.tftest.hcl": ""})
		d := map[string]envMockRoot{"env-a": decl["env-a"], "env-b": decl["env-b"], "c": {Dir: "env/c", Namespaces: []string{"plan.env_x"}}}
		_, err := listEnvRoots(base, d, []root{{name: "c"}})
		require.ErrorIs(t, err, errFailed)
		assert.Contains(t, err.Error(), "c（reference の root と名前が重なる）")
		assert.Contains(t, err.Error(), "env-a（"+filepath.Join(base, "env/a")+" に tests/policy-input.tftest.hcl が無い）")
		assert.Contains(t, err.Error(), "env-b（"+filepath.Join(base, "env/b")+" に tests/policy-input.tftest.hcl が無い）")
	})

	t.Run("policy-input.tftest.hcl がディレクトリなら errFailed", func(t *testing.T) {
		t.Parallel()
		base := tree(t, map[string]string{"env/a/tests/policy-input.tftest.hcl/x": "", "env/b/tests/policy-input.tftest.hcl": ""})
		_, err := listEnvRoots(base, decl, nil)
		require.ErrorIs(t, err, errFailed)
	})
}

func Test_fileExists(t *testing.T) {
	t.Parallel()

	t.Run("通常のファイルだけを在ると読み、ディレクトリと無いパスを無いと読む", func(t *testing.T) {
		t.Parallel()
		base := tree(t, map[string]string{"f": "", "d/x": ""})
		assert.True(t, fileExists(filepath.Join(base, "f")))
		assert.False(t, fileExists(filepath.Join(base, "d")))
		assert.False(t, fileExists(filepath.Join(base, "none")))
	})
}

func Test_command(t *testing.T) {
	t.Parallel()

	for step, want := range map[string][]string{
		stepInit:          {"terraform", "init", "-backend=false", "-input=false", "-lockfile=readonly"},
		stepPlan:          {"terraform", "test", "-filter=tests/policy-input.tftest.hcl", "-json", "-verbose"},
		stepVerify:        {"opa", "test", "rego", "layer-decl.json", "-f", "json", "--timeout", "60s"},
		stepVerifyTimeout: {"opa", "test", "rego", "layer-decl.json", "-f", "json", "--timeout", "1ns"},
		stepConftest:      {"conftest", "test", "--combine", "--all-namespaces", "--no-color", "-o", "json", "--policy", "rego", "--data", "data.json", "--data", "layer.json", "--data", "out/provider-schema.json", "out/inputs"},
	} {
		t.Run(step, func(t *testing.T) {
			t.Parallel()
			c := command(context.Background(), "/x", []string{"A=1"}, step)
			assert.Equal(t, want, c.Args)
			assert.Equal(t, "/x", c.Dir)
			assert.Equal(t, []string{"A=1"}, c.Env)
		})
	}

	t.Run("deprecated は PATH の provider-schema を起動する", func(t *testing.T) {
		t.Parallel()
		c := command(context.Background(), "/x", nil, stepDeprecated)
		assert.Equal(t, []string{"provider-schema", "plan-deprecated", "-out", "out/provider-schema.json", "-list", "out/plans.txt"}, c.Args)
	})
}

func Test_listRoots(t *testing.T) {
	t.Parallel()

	t.Run("policy-input を持つ reference の root を名前の順に返す", func(t *testing.T) {
		t.Parallel()
		base := tree(t, map[string]string{
			"usecases/b/reference/tests/policy-input.tftest.hcl": "", "usecases/a/reference/tests/policy-input.tftest.hcl": "",
			"usecases/c/main.tf": "", "usecases/README.md": "",
		})
		got, err := listRoots(base)
		require.NoError(t, err)
		assert.Equal(t, []root{
			{name: "a", rel: "usecases/a/reference", path: filepath.Join(base, "usecases/a/reference")},
			{name: "b", rel: "usecases/b/reference", path: filepath.Join(base, "usecases/b/reference")},
		}, got)
	})

	t.Run("reference の root が0件なら errNoInput", func(t *testing.T) {
		t.Parallel()
		_, err := listRoots(tree(t, map[string]string{"modules/a/main.tf": ""}))
		require.ErrorIs(t, err, errNoInput)
		assert.Contains(t, err.Error(), "reference の root が0件")
	})

	t.Run("policy-input を持たない root があれば errFailed", func(t *testing.T) {
		t.Parallel()
		base := tree(t, map[string]string{"usecases/a/reference/main.tf": "", "usecases/b/reference/tests/policy-input.tftest.hcl": ""})
		_, err := listRoots(base)
		require.ErrorIs(t, err, errFailed)
		assert.Contains(t, err.Error(), "tests/policy-input.tftest.hcl を持たない reference の root: "+filepath.Join(base, "usecases/a/reference"))
	})

	t.Run("usecases を読めなければ errRead", func(t *testing.T) {
		t.Parallel()
		base := tree(t, map[string]string{"usecases": ""})
		_, err := listRoots(base)
		require.ErrorIs(t, err, errRead)
	})
}

func Test_errorMessages(t *testing.T) {
	t.Parallel()

	t.Run("error の行の本文だけを返す", func(t *testing.T) {
		t.Parallel()
		got := errorMessages([]byte(`{"@level":"info","@message":"a"}` + "\nnot json\n" + `{"@level":"error","@message":"b"}` + "\n"))
		assert.Equal(t, []string{"b"}, got)
	})
}

func Test_planRoots(t *testing.T) {
	t.Parallel()

	t.Run("root ごとに出力を置き、一覧を書き、落ちた root を最後まで走らせてから名指す", func(t *testing.T) {
		t.Parallel()
		base := tree(t, map[string]string{
			"usecases/a/reference/plan.out": planOK, "usecases/b/reference/fail-plan": "",
			"usecases/b/reference/plan.out": `{"@level":"error","@message":"b の誤り"}` + "\n",
		})
		roots := []root{
			{name: "a", rel: "usecases/a/reference", path: filepath.Join(base, "usecases/a/reference")},
			{name: "b", rel: "usecases/b/reference", path: filepath.Join(base, "usecases/b/reference")},
		}
		tool, calls := fakeTool(t)
		out := filepath.Join(t.TempDir(), "run")
		var w bytes.Buffer
		require.ErrorIs(t, planRoots(roots, "/d", out, &w, tool), errFailed)
		assert.Equal(t, []string{roots[0].path + " plan /d/usecases__a__reference", roots[1].path + " plan /d/usecases__b__reference"}, calls())
		assert.Equal(t, filepath.Join(out, "runs", "a.jsonl")+"\n", readText(t, filepath.Join(out, "plans.txt")))
		assert.Equal(t, planOK, readText(t, filepath.Join(out, "runs", "a.jsonl")))
		assert.Contains(t, w.String(), "b の誤り")
		assert.Contains(t, w.String(), "❌ tf-policy が落ちたディレクトリ: "+roots[1].path)
	})

	// files のキーは基点からの相対パス。
	threeRoots := func(t *testing.T, files map[string]string) []root {
		t.Helper()
		base := tree(t, files)
		var roots []root
		for _, n := range []string{"a", "b", "c"} {
			rel := "usecases/" + n + "/reference"
			roots = append(roots, root{name: n, rel: rel, path: filepath.Join(base, rel)})
		}
		return roots
	}
	unstartableAt := func(tool toolFunc, path string) toolFunc {
		return func(ctx context.Context, d string, env []string, step string, _ ...string) *exec.Cmd {
			if d == path {
				return tooltest.Missing(ctx, d, env, step)
			}
			return tool(ctx, d, env, step)
		}
	}

	t.Run("最初の root で道具を起動できなければ、残りを起動せず plans.txt を書かずに errTool で終了コードは 2", func(t *testing.T) {
		t.Parallel()
		roots := threeRoots(t, map[string]string{"usecases/a/reference/.keep": "", "usecases/b/reference/plan.out": planOK, "usecases/c/reference/.keep": ""})
		tool, calls := fakeTool(t)
		out := filepath.Join(t.TempDir(), "run")
		err := planRoots(roots, "/d", out, &bytes.Buffer{}, unstartableAt(tool, roots[0].path))
		require.ErrorIs(t, err, errTool)
		require.NotErrorIs(t, err, errFailed)
		assert.Equal(t, 2, exitCode(err))
		assert.Contains(t, err.Error(), roots[0].path+" の plan で打ち切りました")
		assert.NotContains(t, err.Error(), "それまでに落ちた")
		assert.Empty(t, calls(), "残りの root を起動しない")
		assert.NoFileExists(t, filepath.Join(out, "plans.txt"))
		assert.NoFileExists(t, filepath.Join(out, "runs", "a.jsonl"))
	})

	t.Run("先の root が 1 で落ち、次で道具を起動できなければ、先の失敗を文面にだけ名指し、plans.txt を書かずに errTool で終了コードは 2", func(t *testing.T) {
		t.Parallel()
		roots := threeRoots(t, map[string]string{
			"usecases/a/reference/fail-plan": "", "usecases/a/reference/plan.out": `{"@level":"error","@message":"a の誤り"}` + "\n",
			"usecases/c/reference/.keep": "",
		})
		tool, calls := fakeTool(t)
		out := filepath.Join(t.TempDir(), "run")
		var w bytes.Buffer
		err := planRoots(roots, "/d", out, &w, unstartableAt(tool, roots[1].path))
		require.ErrorIs(t, err, errTool)
		assert.False(t, errors.Is(err, errFailed), "落ちた root の sentinel を包まない（包むと終了コードが 1 になる）")
		assert.Equal(t, 2, exitCode(err))
		assert.Contains(t, err.Error(), roots[1].path+" の plan で打ち切りました（それまでに落ちた root: "+roots[0].path+"）")
		assert.Equal(t, []string{roots[0].path + " plan /d/usecases__a__reference"}, calls(), "打ち切った後の root を起動しない")
		assert.NoFileExists(t, filepath.Join(out, "plans.txt"))
		assert.FileExists(t, filepath.Join(out, "runs", "a.jsonl"), "0 以外の終了コードの root の出力は書く")
		assert.NoFileExists(t, filepath.Join(out, "runs", "b.jsonl"))
		assert.Contains(t, w.String(), "a の誤り")
		assert.NotContains(t, w.String(), "❌", "先の失敗は文面にだけ名指す")
	})

	t.Run("道具がシグナルで終われば、残りを起動せず plans.txt を書かずに errTool で終了コードは 2", func(t *testing.T) {
		t.Parallel()
		roots := threeRoots(t, map[string]string{"usecases/a/reference/.keep": "", "usecases/b/reference/.keep": "", "usecases/c/reference/.keep": ""})
		f := tooltest.New(t)
		f.Set(stepPlan, "kill", "")
		out := filepath.Join(t.TempDir(), "run")
		err := planRoots(roots, "/d", out, &bytes.Buffer{}, f.Tool())
		require.ErrorIs(t, err, errTool)
		assert.Contains(t, err.Error(), "がシグナルで終わりました")
		assert.Equal(t, 2, exitCode(err))
		assert.Len(t, f.Calls(), 1)
		assert.NoFileExists(t, filepath.Join(out, "plans.txt"))
	})
}

var canaryFlags = []string{"-canary-data", "/cd", "-canary-work", "tmp/cw", "-policy", "p", "-decl", "d.json", "-layer", "l.json", "-reference", "r"}

func passCanary(got *[]string) canaryFunc {
	return func(args []string, _ io.Writer, _ toolFunc) error {
		*got = args

		return nil
	}
}

func Test_runPlan(t *testing.T) {
	t.Parallel()

	planBase := func(t *testing.T) string {
		t.Helper()
		return tree(t, map[string]string{
			"usecases/a/reference/tests/policy-input.tftest.hcl": "", "usecases/a/reference/plan.out": planOK,
			"env/x/tests/policy-input.tftest.hcl": "", "env/x/plan.out": planOK, "decl.json": envDeclJSON,
		})
	}
	// -decl は後に渡した値を使うので、canaryFlags の -decl を基点の宣言で上書きする。
	planArgs := func(base, out string) []string {
		return append(append([]string{"-base", base, "-data", "/d", "-out", out}, canaryFlags...), "-decl", filepath.Join(base, "decl.json"))
	}

	t.Run("canary を本走査の前に走らせ、reference の root と宣言の env の root で plan を起動する", func(t *testing.T) {
		t.Parallel()
		root := tree(t, nil)
		base := planBase(t)
		tool, calls := fakeTool(t)
		var canaryArgs []string
		require.NoError(t, runPlan(planArgs(base, "tmp/run"), &bytes.Buffer{}, tool, passCanary(&canaryArgs), root))
		assert.Equal(t, []string{"-data", "/cd", "-work", "tmp/cw", "-policy", "p", "-decl", filepath.Join(base, "decl.json"), "-layer", "l.json", "-reference", "r"}, canaryArgs, "-canary-work は検証した元の値のまま渡す")
		assert.Equal(t, []string{filepath.Join(base, "usecases/a/reference") + " plan /d/usecases__a__reference", filepath.Join(base, "env/x") + " plan /d/env__x"}, calls())
		assert.Equal(t, filepath.Join(root, "tmp", "run", "runs", "a.jsonl")+"\n", readText(t, filepath.Join(root, "tmp", "run", "plans.txt")))
		assert.Equal(t, filepath.Join(root, "tmp", "run", "env", "runs", "env-x.jsonl")+"\n", readText(t, filepath.Join(root, "tmp", "run", "env", "plans.txt")))
	})

	t.Run("宣言の env の root が policy-input.tftest.hcl を持たなければ、本走査を起動せず名指して errFailed", func(t *testing.T) {
		t.Parallel()
		base := tree(t, map[string]string{"usecases/a/reference/tests/policy-input.tftest.hcl": "", "env/x/main.tf": "", "decl.json": envDeclJSON})
		tool, calls := fakeTool(t)
		var canaryArgs []string
		err := runPlan(planArgs(base, "tmp/run"), &bytes.Buffer{}, tool, passCanary(&canaryArgs), tree(t, nil))
		require.ErrorIs(t, err, errFailed)
		assert.Contains(t, err.Error(), "env-x（"+filepath.Join(base, "env/x")+" に tests/policy-input.tftest.hcl が無い）")
		assert.Empty(t, calls())
	})

	t.Run("宣言を読めなければ、本走査を起動せず errRead", func(t *testing.T) {
		t.Parallel()
		base := tree(t, map[string]string{"usecases/a/reference/tests/policy-input.tftest.hcl": ""})
		tool, calls := fakeTool(t)
		var canaryArgs []string
		require.ErrorIs(t, runPlan(planArgs(base, "tmp/run"), &bytes.Buffer{}, tool, passCanary(&canaryArgs), tree(t, nil)), errRead)
		assert.Empty(t, calls())
	})

	t.Run("reference の root と env の root の両方で落ちれば、両方を走らせてから両方を名指して errFailed", func(t *testing.T) {
		t.Parallel()
		base := tree(t, map[string]string{
			"usecases/a/reference/tests/policy-input.tftest.hcl": "", "usecases/a/reference/fail-plan": "",
			"env/x/tests/policy-input.tftest.hcl": "", "env/x/fail-plan": "", "decl.json": envDeclJSON,
		})
		tool, calls := fakeTool(t)
		var canaryArgs []string
		var w bytes.Buffer
		err := runPlan(planArgs(base, "tmp/run"), &w, tool, passCanary(&canaryArgs), tree(t, nil))
		require.ErrorIs(t, err, errFailed)
		assert.Len(t, calls(), 2)
		assert.Contains(t, w.String(), "❌ tf-policy が落ちたディレクトリ: "+filepath.Join(base, "usecases/a/reference"))
		assert.Contains(t, w.String(), "❌ tf-policy が落ちたディレクトリ: "+filepath.Join(base, "env/x"))
	})

	t.Run("reference の root だけが落ちても、env の root を走らせて errFailed", func(t *testing.T) {
		t.Parallel()
		base := tree(t, map[string]string{
			"usecases/a/reference/tests/policy-input.tftest.hcl": "", "usecases/a/reference/fail-plan": "",
			"env/x/tests/policy-input.tftest.hcl": "", "env/x/plan.out": planOK, "decl.json": envDeclJSON,
		})
		tool, calls := fakeTool(t)
		var canaryArgs []string
		root := tree(t, nil)
		require.ErrorIs(t, runPlan(planArgs(base, "tmp/run"), &bytes.Buffer{}, tool, passCanary(&canaryArgs), root), errFailed)
		assert.Len(t, calls(), 2)
		assert.Equal(t, filepath.Join(root, "tmp", "run", "env", "runs", "env-x.jsonl")+"\n", readText(t, filepath.Join(root, "tmp", "run", "env", "plans.txt")))
	})

	t.Run("reference の root が落ちた後に env の root で道具を起動できなければ、errTool で終了コードは 2", func(t *testing.T) {
		t.Parallel()
		base := tree(t, map[string]string{
			"usecases/a/reference/tests/policy-input.tftest.hcl": "", "usecases/a/reference/fail-plan": "",
			"env/x/tests/policy-input.tftest.hcl": "", "decl.json": envDeclJSON,
		})
		fake, _ := fakeTool(t)
		envPath := filepath.Join(base, "env/x")
		tool := missingWhere(fake, func(d, _ string) bool { return d == envPath })
		var canaryArgs []string
		err := runPlan(planArgs(base, "tmp/run"), &bytes.Buffer{}, tool, passCanary(&canaryArgs), tree(t, nil))
		require.ErrorIs(t, err, errTool)
		assert.Equal(t, 2, exitCode(err))
	})

	t.Run("env の root だけが落ちても errFailed", func(t *testing.T) {
		t.Parallel()
		base := tree(t, map[string]string{
			"usecases/a/reference/tests/policy-input.tftest.hcl": "", "usecases/a/reference/plan.out": planOK,
			"env/x/tests/policy-input.tftest.hcl": "", "env/x/fail-plan": "", "decl.json": envDeclJSON,
		})
		tool, _ := fakeTool(t)
		var canaryArgs []string
		root := tree(t, nil)
		require.ErrorIs(t, runPlan(planArgs(base, "tmp/run"), &bytes.Buffer{}, tool, passCanary(&canaryArgs), root), errFailed)
		assert.Empty(t, readText(t, filepath.Join(root, "tmp", "run", "env", "plans.txt")))
	})

	t.Run("前の出力を消してから書く", func(t *testing.T) {
		t.Parallel()
		root := tree(t, map[string]string{"tmp/run/stale.txt": ""})
		tool, _ := fakeTool(t)
		var canaryArgs []string
		require.NoError(t, runPlan(planArgs(planBase(t), "tmp/run"), &bytes.Buffer{}, tool, passCanary(&canaryArgs), root))
		assert.NoFileExists(t, filepath.Join(root, "tmp", "run", "stale.txt"))
		assert.FileExists(t, filepath.Join(root, "tmp", "run", "plans.txt"))
	})

	t.Run("canary が落ちれば本走査を行わずに失敗する", func(t *testing.T) {
		t.Parallel()
		base := tree(t, map[string]string{"usecases/a/reference/tests/policy-input.tftest.hcl": ""})
		tool, calls := fakeTool(t)
		fail := func([]string, io.Writer, toolFunc) error { return xerrors.Wrap(errCanary, "x") }
		err := runPlan(planArgs(base, "tmp/run"), &bytes.Buffer{}, tool, fail, tree(t, nil))
		require.ErrorIs(t, err, errCanary)
		assert.Contains(t, err.Error(), "canary が落ちたので、本走査を行いません")
		assert.Empty(t, calls())
	})

	t.Run("canary を root の列挙より先に走らせ、root が0件か列挙できなければ本走査を起動しない", func(t *testing.T) {
		t.Parallel()
		for name, c := range map[string]struct {
			files map[string]string
			want  error
		}{
			"root が0件なら errNoInput":    {map[string]string{"x": ""}, errNoInput},
			"usecases を読めなければ errRead": {map[string]string{"usecases": ""}, errRead},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				tool, calls := fakeTool(t)
				var canaryArgs []string
				require.ErrorIs(t, runPlan(planArgs(tree(t, c.files), "tmp/run"), &bytes.Buffer{}, tool, passCanary(&canaryArgs), tree(t, nil)), c.want)
				assert.NotNil(t, canaryArgs, "canary は走った")
				assert.Empty(t, calls())
			})
		}
	})

	t.Run("本走査で道具を起動できなければ、plans.txt を書かずに errTool で終了コードは 2 で、errFailed を包まない", func(t *testing.T) {
		t.Parallel()
		root := tree(t, nil)
		var got []string
		err := runPlan(planArgs(planBase(t), "tmp/run"), &bytes.Buffer{}, tooltest.Missing, passCanary(&got), root)
		require.ErrorIs(t, err, errTool)
		assert.False(t, errors.Is(err, errFailed))
		assert.Equal(t, 2, exitCode(err))
		assert.NotNil(t, got, "canary は走った")
		assert.NoFileExists(t, filepath.Join(root, "tmp", "run", "plans.txt"))
	})

	t.Run("canary が落ちた理由の sentinel と終了コードを保ち、本走査を行わないことを添える", func(t *testing.T) {
		t.Parallel()
		for name, c := range map[string]struct {
			cause error
			code  int
		}{
			"canary の不成立は 1":        {errCanary, 1},
			"canary の引数の誤りは 2":      {errUsage, 2},
			"canary が読めないのは 2":      {errRead, 2},
			"canary の道具を起動できないのは 2": {errTool, 2},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				tool, calls := fakeTool(t)
				fail := func([]string, io.Writer, toolFunc) error { return xerrors.Wrap(c.cause, "x") }
				err := runPlan(planArgs(planBase(t), "tmp/run"), &bytes.Buffer{}, tool, fail, tree(t, nil))
				require.ErrorIs(t, err, c.cause)
				assert.Equal(t, c.code, exitCode(err))
				assert.Contains(t, err.Error(), "canary が落ちたので、本走査を行いません")
				assert.Empty(t, calls())
			})
		}
	})

	t.Run("必須の引数が1つでも無ければ、canary も道具も起動せず何も消さずに errUsage で終了コードは 2", func(t *testing.T) {
		t.Parallel()
		for _, drop := range []string{"-canary-data", "-canary-work", "-policy", "-decl", "-layer", "-reference"} {
			t.Run(drop, func(t *testing.T) {
				t.Parallel()
				world, root, _ := workWorld(t)
				args := append([]string{"-base", planBase(t), "-data", "/d", "-out", "tmp/c/work"}, canaryFlagsWithout(drop)...)
				before := snapshot(t, world)
				tool, calls := fakeTool(t)
				var canaryArgs []string
				err := runPlan(args, &bytes.Buffer{}, tool, passCanary(&canaryArgs), root)
				require.ErrorIs(t, err, errUsage)
				assert.Equal(t, 2, exitCode(err))
				assert.Nil(t, canaryArgs, "canary を起動しない")
				assert.Empty(t, calls())
				assert.Equal(t, before, snapshot(t, world))
			})
		}
	})

	t.Run("引数の誤りは、canary も本走査も起動せずに errUsage", func(t *testing.T) {
		t.Parallel()
		tool, calls := fakeTool(t)
		var canaryArgs []string
		require.ErrorIs(t, runPlan(append([]string{"-base", ".", "-data", "rel", "-out", "tmp/o"}, canaryFlags...), &bytes.Buffer{}, tool, passCanary(&canaryArgs), tree(t, nil)), errUsage)
		require.ErrorIs(t, runPlan([]string{"-base", ".", "-data", "/d", "-out", "tmp/o"}, &bytes.Buffer{}, tool, passCanary(&canaryArgs), tree(t, nil)), errUsage)
		assert.Nil(t, canaryArgs)
		assert.Empty(t, calls())
	})

	badValues := []string{
		"", ".", "tmp", "tmp/", "tmp/.", "<root>/keep", "<outside>", "keep", "tmp/../keep", "../x", "TMP/x",
		"tmp/out", "tmp/out/w", "tmp/self",
	}

	t.Run("-out だけが tmp/ の下の相対パスでなければ、canary も道具も起動せず何も消さずに、-out を名指す errUsage で終了コードは 2", func(t *testing.T) {
		t.Parallel()
		for _, v := range badValues {
			t.Run(v, func(t *testing.T) {
				t.Parallel()
				assertBadPlanFlag(t, "-out", v, func(string, string) []string {
					return append([]string{"-base", planBase(t), "-data", "/d", "-out", "<bad>"}, canaryFlags...)
				})
			})
		}
	})

	t.Run("-canary-work だけが tmp/ の下の相対パスでなければ、canary も道具も起動せず何も消さずに、-canary-work を名指す errUsage で終了コードは 2", func(t *testing.T) {
		t.Parallel()
		for _, v := range badValues {
			t.Run(v, func(t *testing.T) {
				t.Parallel()
				assertBadPlanFlag(t, "-canary-work", v, func(string, string) []string {
					return []string{"-base", planBase(t), "-data", "/d", "-out", "tmp/c/work", "-canary-data", "/cd", "-canary-work", "<bad>",
						"-policy", "p", "-decl", "d.json", "-layer", "l.json", "-reference", "r"}
				})
			})
		}
	})

	t.Run("-out を2度渡せば後の値を使う", func(t *testing.T) {
		t.Parallel()
		world, root, _ := workWorld(t)
		before := snapshot(t, world)
		tool, calls := fakeTool(t)
		var canaryArgs []string
		err := runPlan(append(planArgs(planBase(t), "tmp/c/work"), "-out", "../x"), &bytes.Buffer{}, tool, passCanary(&canaryArgs), root)
		require.ErrorIs(t, err, errUsage)
		assert.Contains(t, err.Error(), `-out "../x"`)
		assert.Nil(t, canaryArgs)
		assert.Empty(t, calls())
		assert.Equal(t, before, snapshot(t, world))

		require.NoError(t, runPlan(append(planArgs(planBase(t), "../x"), "-out", "tmp/c/work"), &bytes.Buffer{}, tool, passCanary(&canaryArgs), root))
		assert.FileExists(t, filepath.Join(root, "tmp", "c", "work", "plans.txt"))
	})

	t.Run("-out だけを作り直し、tmp/ 自身・兄弟・tmp/ の外を残す", func(t *testing.T) {
		t.Parallel()
		for _, out := range []string{"tmp/c/work", "./tmp/c/work"} {
			t.Run(out, func(t *testing.T) {
				t.Parallel()
				world, root, _ := workWorld(t)
				before := snapshot(t, world)
				tool, _ := fakeTool(t)
				var canaryArgs []string
				require.NoError(t, runPlan(planArgs(planBase(t), out), &bytes.Buffer{}, tool, passCanary(&canaryArgs), root))
				after := snapshot(t, world)
				for rel, sum := range before {
					if !strings.HasPrefix(rel, filepath.Join("root", "tmp", "c", "work")) {
						assert.Equal(t, sum, after[rel], rel)
					}
				}
				assert.NotContains(t, after, filepath.Join("root", "tmp", "c", "work", "old"), "前回の中身は消す")
				assert.Contains(t, after, filepath.Join("root", "tmp", "c", "work", "plans.txt"))
			})
		}
	})

	t.Run("root に tmp/ が無ければ作って通る", func(t *testing.T) {
		t.Parallel()
		root := tree(t, map[string]string{"keep/f": "keep"})
		tool, _ := fakeTool(t)
		var canaryArgs []string
		require.NoError(t, runPlan(planArgs(planBase(t), "tmp/run"), &bytes.Buffer{}, tool, passCanary(&canaryArgs), root))
		assert.FileExists(t, filepath.Join(root, "tmp", "run", "plans.txt"))
		assert.FileExists(t, filepath.Join(root, "keep", "f"))
	})
}

func Test_joinLines(t *testing.T) {
	t.Parallel()

	t.Run("行ごとに改行で終え、空なら空", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "a\nb\n", joinLines([]string{"a", "b"}))
		assert.Empty(t, joinLines(nil))
	})
}

func Test_readLines(t *testing.T) {
	t.Parallel()

	t.Run("空の行を除いて読む", func(t *testing.T) {
		t.Parallel()
		dir := tree(t, map[string]string{"l.txt": "a\n\nb\n"})
		got, err := readLines(filepath.Join(dir, "l.txt"))
		require.NoError(t, err)
		assert.Equal(t, []string{"a", "b"}, got)
	})

	t.Run("読めなければ errRead", func(t *testing.T) {
		t.Parallel()
		_, err := readLines(filepath.Join(t.TempDir(), "none"))
		require.ErrorIs(t, err, errRead)
	})
}

// canaryFlagsWithout は、canaryFlags から引数 drop とその値を除いた写しを返す。
func canaryFlagsWithout(drop string) []string {
	var args []string
	for i := 0; i < len(canaryFlags); i += 2 {
		if canaryFlags[i] != drop {
			args = append(args, canaryFlags[i], canaryFlags[i+1])
		}
	}
	return args
}

// assertBadPlanFlag は、mk が組む引数の "<bad>" を value にした runPlan が、canary も道具も起動せず何も消さずに、flag を
// 名指す errUsage で終了コード 2 を返すことを確かめる。value の "<root>/keep" と "<outside>" は、root の下の keep と
// root の外の絶対パスに読み替える。
func assertBadPlanFlag(t *testing.T, flag, value string, mk func(root, outside string) []string) {
	t.Helper()
	world, root, outside := workWorld(t)
	switch value {
	case "<root>/keep":
		value = filepath.Join(root, "keep")
	case "<outside>":
		value = outside
	}
	before := snapshot(t, world)
	tool, calls := fakeTool(t)
	var canaryArgs []string
	args := mk(root, outside)
	for i := range args {
		if args[i] == "<bad>" {
			args[i] = value
		}
	}
	err := runPlan(args, &bytes.Buffer{}, tool, passCanary(&canaryArgs), root)
	require.ErrorIs(t, err, errUsage)
	assert.Equal(t, 2, exitCode(err))
	if value != "" {
		assert.Contains(t, err.Error(), fmt.Sprintf("%s %q", flag, value))
	}
	assert.Nil(t, canaryArgs, "canary を起動しない")
	assert.Empty(t, calls())
	assert.Equal(t, before, snapshot(t, world))
}
