package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/toolrun/tooltest"
)

func applyTree(t *testing.T) string {
	t.Helper()
	return tree(t, map[string]string{
		"a.rego":           "package plan.a\n\ndeny contains \"a\" if false\n",
		"a_test.rego":      "package plan.a_test\n\ntest_pass_a if true\n",
		"env_x.rego":       "package plan.env_x\n\ndeny contains \"x\" if false\n",
		"lib/plan.rego":    "package plan.lib\n\nx := 1\n",
		"lib/input.rego":   "package plan.input\n\ndeny contains \"i\" if false\n",
		"lib/README.md":    "x",
		"lib/fixture.rego": "package plan.fixture\n\ny := 1\n",
	})
}

func Test_selectPolicy(t *testing.T) {
	t.Parallel()

	t.Run("一覧の package と規則を持たない rego だけを写し、テストの rego を写さない", func(t *testing.T) {
		t.Parallel()
		dst := filepath.Join(t.TempDir(), "rego")
		require.NoError(t, selectPolicy(applyTree(t), dst, []string{"plan.env_x"}))
		got := snapshot(t, dst)
		assert.ElementsMatch(t, []string{".", "lib", "env_x.rego", filepath.Join("lib", "plan.rego"), filepath.Join("lib", "fixture.rego")}, keys(got))
	})

	t.Run("reference の一覧なら lib の規則を持つ rego も写す", func(t *testing.T) {
		t.Parallel()
		dst := filepath.Join(t.TempDir(), "rego")
		require.NoError(t, selectPolicy(applyTree(t), dst, []string{"plan.a", "plan.input"}))
		assert.ElementsMatch(t, []string{".", "lib", "a.rego", filepath.Join("lib", "plan.rego"), filepath.Join("lib", "input.rego"), filepath.Join("lib", "fixture.rego")}, keys(snapshot(t, dst)))
	})

	t.Run("規則を持たなくても package が plan.env_ で始まる rego は、一覧に無ければ写さない", func(t *testing.T) {
		t.Parallel()
		src := applyTree(t)
		require.NoError(t, writeText(filepath.Join(src, "lib", "env_helper.rego"), "package plan.env_helper\n\nz := 1\n"))
		dst := filepath.Join(t.TempDir(), "rego")
		require.NoError(t, selectPolicy(src, dst, []string{"plan.a", "plan.input"}))
		assert.NoFileExists(t, filepath.Join(dst, "lib", "env_helper.rego"))
		assert.FileExists(t, filepath.Join(dst, "lib", "plan.rego"))
	})

	t.Run("一覧に木に無い package が混ざれば、名指して errFailed", func(t *testing.T) {
		t.Parallel()
		err := selectPolicy(applyTree(t), filepath.Join(t.TempDir(), "rego"), []string{"plan.env_x", "plan.env_none"})
		require.ErrorIs(t, err, errFailed)
		assert.Contains(t, err.Error(), "plan.env_none")
		assert.NotContains(t, err.Error(), "plan.env_x ")
	})

	t.Run("読めない rego が混ざれば、ほかを写し終えても errRead", func(t *testing.T) {
		t.Parallel()
		src := applyTree(t)
		require.NoError(t, os.Symlink(filepath.Join(src, "none.rego"), filepath.Join(src, "broken.rego")))
		require.ErrorIs(t, selectPolicy(src, filepath.Join(t.TempDir(), "rego"), []string{"plan.a"}), errRead)
	})

	t.Run("package の行の無い rego があれば errRead", func(t *testing.T) {
		t.Parallel()
		src := tree(t, map[string]string{"a.rego": "deny contains \"a\" if false\n"})
		require.ErrorIs(t, selectPolicy(src, filepath.Join(t.TempDir(), "rego"), []string{"plan.a"}), errRead)
	})

	t.Run("木が無ければ errRead", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, selectPolicy(filepath.Join(t.TempDir(), "none"), filepath.Join(t.TempDir(), "rego"), []string{"plan.a"}), errRead)
	})
}

func Test_copyInputs(t *testing.T) {
	t.Parallel()

	t.Run("直下の .json だけを写して数える", func(t *testing.T) {
		t.Parallel()
		src := tree(t, map[string]string{"a.json": "{}", "b.txt": "", "d.json/x": ""})
		dst := filepath.Join(t.TempDir(), "in")
		n, err := copyInputs(src, dst)
		require.NoError(t, err)
		assert.Equal(t, 1, n)
		assert.Equal(t, "{}", readText(t, filepath.Join(dst, "a.json")))
	})

	t.Run("読めない .json が混ざれば errRead", func(t *testing.T) {
		t.Parallel()
		src := tree(t, map[string]string{"a.json": "{}"})
		require.NoError(t, os.Symlink(filepath.Join(src, "none"), filepath.Join(src, "b.json")))
		_, err := copyInputs(src, filepath.Join(t.TempDir(), "in"))
		require.ErrorIs(t, err, errRead)
	})

	t.Run("置き場が無ければ errRead", func(t *testing.T) {
		t.Parallel()
		_, err := copyInputs(filepath.Join(t.TempDir(), "none"), t.TempDir())
		require.ErrorIs(t, err, errRead)
	})
}

var canaryOutputs = map[string]string{
	"case-ok":        `[{"namespace":"plan.a","successes":1}]`,
	"case-violation": `[{"namespace":"plan.a","successes":0,"failures":[{"msg":"[CANARY-A] a"}]}]`,
	"case-env":       `[{"namespace":"plan.env_b","successes":0,"failures":[{"msg":"[CANARY-B] b"}]}]`,
}

// conftestTool は、起動した作業ディレクトリと段を got に足し、canary のケースの置き場ならその結果を、ほかの置き場なら
// outs の置き場の名前の結果を stdout に出す偽の conftest を返す。layouts には起動のときの配置の写しを置き場の名前で書く。
func conftestTool(t *testing.T, got *[]string, layouts map[string]map[string]string, outs map[string]string) toolFunc {
	var mu sync.Mutex
	return func(ctx context.Context, d string, env []string, step string, _ ...string) *exec.Cmd {
		mu.Lock()
		defer mu.Unlock()
		*got = append(*got, filepath.Base(d)+" "+step)
		if layouts != nil {
			layouts[filepath.Base(d)] = snapshot(t, d)
		}
		out, ok := canaryOutputs[filepath.Base(d)]
		if !ok {
			out = outs[filepath.Base(d)]
		}
		c := exec.CommandContext(ctx, "/bin/sh", "-c", `printf '%s' "$1"; exit 1`, "sh", out)
		c.Env = env

		return c
	}
}

func Test_applyCanary(t *testing.T) {
	t.Parallel()

	t.Run("3つのケースが、一覧の package だけを評価し違反のある入力で落ちれば通る", func(t *testing.T) {
		t.Parallel()
		var got []string
		var w bytes.Buffer
		require.NoError(t, applyCanary(filepath.Join(t.TempDir(), "canary"), &w, conftestTool(t, &got, nil, nil)))
		assert.Equal(t, []string{"case-ok conftest", "case-violation conftest", "case-env conftest"}, got)
		assert.Contains(t, w.String(), "✅ conftest は、一覧の package だけを評価し、違反のある入力で落ちる（3 ケース）")
	})

	for name, out := range map[string]string{
		"一覧に無い package も評価した": `[{"namespace":"plan.a","successes":1},{"namespace":"plan.env_b","successes":1}]`,
		"違反のある入力で違反を返さない":     `[{"namespace":"plan.a","successes":1}]`,
		"結果が JSON でない":        "x",
	} {
		t.Run(name+"なら errCanary", func(t *testing.T) {
			t.Parallel()
			dir := filepath.Join(t.TempDir(), "canary")
			tool := func(ctx context.Context, d string, _ []string, _ string, _ ...string) *exec.Cmd {
				o := canaryOutputs[filepath.Base(d)]
				switch name {
				case "一覧に無い package も評価した":
					if filepath.Base(d) == "case-ok" {
						o = out
					}
				case "違反のある入力で違反を返さない":
					if filepath.Base(d) == "case-violation" {
						o = out
					}
				default:
					o = out
				}
				return exec.CommandContext(ctx, "/bin/sh", "-c", `printf '%s' "$1"`, "sh", o)
			}
			err := applyCanary(dir, &bytes.Buffer{}, tool)
			require.ErrorIs(t, err, errCanary)
			assert.Equal(t, 1, exitCode(err))
		})
	}

	t.Run("conftest を起動できなければ errTool で終了コードは 2", func(t *testing.T) {
		t.Parallel()
		err := applyCanary(filepath.Join(t.TempDir(), "canary"), &bytes.Buffer{}, tooltest.Missing)
		require.ErrorIs(t, err, errTool)
		assert.Equal(t, 2, exitCode(err))
	})
}

func Test_runApply(t *testing.T) {
	t.Parallel()

	setup := func(t *testing.T) (string, []string) {
		t.Helper()
		root := tree(t, map[string]string{
			"run/inputs/a.json": `{"r":1}`, "run/namespaces.txt": "plan.a\nplan.input\n",
			"run/env/inputs/env-x.json": `{"e":1}`, "run/env/namespaces.txt": "plan.env_x\n",
			"d.json": "D", "l.json": "L", "s.json": "S",
		})
		return root, []string{
			"-run", filepath.Join(root, "run"), "-policy", applyTree(t), "-decl", filepath.Join(root, "d.json"), "-layer", filepath.Join(root, "l.json"),
			"-schema", filepath.Join(root, "s.json"), "-work", "tmp/w", "-result", filepath.Join(root, "r.json"), "-env-result", filepath.Join(root, "e.json"),
		}
	}
	outs := map[string]string{"reference": `[{"namespace":"plan.a"}]`, "env": `[{"namespace":"plan.env_x"}]`}

	t.Run("canary を本走査の前に走らせ、reference と env のそれぞれに一覧の package だけを掛けて、結果を2つ書く", func(t *testing.T) {
		t.Parallel()
		root, args := setup(t)
		var got []string
		layouts := map[string]map[string]string{}
		require.NoError(t, runApply(args, &bytes.Buffer{}, conftestTool(t, &got, layouts, outs), root))
		assert.Equal(t, []string{"case-ok conftest", "case-violation conftest", "case-env conftest", "reference conftest", "env conftest"}, got)
		assert.ElementsMatch(t, []string{
			".", "rego", "out", filepath.Join("out", "inputs"), filepath.Join("out", "inputs", "a.json"), filepath.Join("out", "provider-schema.json"),
			"data.json", "layer.json", filepath.Join("rego", "a.rego"), filepath.Join("rego", "lib"), filepath.Join("rego", "lib", "plan.rego"),
			filepath.Join("rego", "lib", "input.rego"), filepath.Join("rego", "lib", "fixture.rego"),
		}, keys(layouts["reference"]))
		assert.ElementsMatch(t, []string{
			".", "rego", "out", filepath.Join("out", "inputs"), filepath.Join("out", "inputs", "env-x.json"), filepath.Join("out", "provider-schema.json"),
			"data.json", "layer.json", filepath.Join("rego", "env_x.rego"), filepath.Join("rego", "lib"), filepath.Join("rego", "lib", "plan.rego"),
			filepath.Join("rego", "lib", "fixture.rego"),
		}, keys(layouts["env"]))
		assert.Equal(t, "S", readText(t, filepath.Join(root, "tmp", "w", "reference", "out", "provider-schema.json")))
		assert.Equal(t, "{}\n", readText(t, filepath.Join(root, "tmp", "w", "env", "out", "provider-schema.json")), "env の入力には schema を渡さない")
		assert.Equal(t, outs["reference"], readText(t, filepath.Join(root, "r.json")))
		assert.Equal(t, outs["env"], readText(t, filepath.Join(root, "e.json")))
	})

	t.Run("canary が落ちれば、本走査を行わず結果を書かない", func(t *testing.T) {
		t.Parallel()
		root, args := setup(t)
		var got []string
		tool := func(ctx context.Context, d string, _ []string, _ string, _ ...string) *exec.Cmd {
			got = append(got, filepath.Base(d))
			return exec.CommandContext(ctx, "/bin/sh", "-c", `printf '[]'`)
		}
		err := runApply(args, &bytes.Buffer{}, tool, root)
		require.ErrorIs(t, err, errCanary)
		assert.Contains(t, err.Error(), "canary が落ちたので、本走査を行いません")
		assert.NotContains(t, got, "reference")
		assert.NoFileExists(t, filepath.Join(root, "r.json"))
		assert.NoFileExists(t, filepath.Join(root, "e.json"))
	})

	t.Run("-work に前の配置が残っていても、作り直して今回の入力と package だけを置く", func(t *testing.T) {
		t.Parallel()
		root, args := setup(t)
		require.NoError(t, writeText(filepath.Join(root, "tmp", "w", "env", "out", "inputs", "old.json"), "{}"))
		require.NoError(t, writeText(filepath.Join(root, "tmp", "w", "env", "rego", "a.rego"), "package plan.a\n"))
		var got []string
		layouts := map[string]map[string]string{}
		require.NoError(t, runApply(args, &bytes.Buffer{}, conftestTool(t, &got, layouts, outs), root))
		assert.NotContains(t, layouts["env"], filepath.Join("out", "inputs", "old.json"))
		assert.NotContains(t, layouts["env"], filepath.Join("rego", "a.rego"))
	})

	for name, c := range map[string]struct {
		mutate func(root string)
		want   error
	}{
		"reference の一覧が空": {func(root string) { require.NoError(t, writeText(filepath.Join(root, "run", "namespaces.txt"), "\n")) }, errFailed},
		"env の一覧が空": {func(root string) {
			require.NoError(t, writeText(filepath.Join(root, "run", "env", "namespaces.txt"), ""))
		}, errFailed},
		"env の一覧の package が木に無い": {func(root string) {
			require.NoError(t, writeText(filepath.Join(root, "run", "env", "namespaces.txt"), "plan.env_none\n"))
		}, errFailed},
		"env の一覧が無い": {func(root string) { require.NoError(t, os.Remove(filepath.Join(root, "run", "env", "namespaces.txt"))) }, errRead},
		"env の入力の置き場が無い": {func(root string) {
			require.NoError(t, os.Rename(filepath.Join(root, "run", "env", "inputs"), filepath.Join(root, "run", "env", "gone")))
		}, errRead},
		"env の入力の置き場に .json が無い": {func(root string) {
			require.NoError(t, os.Remove(filepath.Join(root, "run", "env", "inputs", "env-x.json")))
		}, errNoInput},
	} {
		t.Run(name+"なら、結果を書かない", func(t *testing.T) {
			t.Parallel()
			root, args := setup(t)
			c.mutate(root)
			var got []string
			require.ErrorIs(t, runApply(args, &bytes.Buffer{}, conftestTool(t, &got, nil, outs), root), c.want)
			assert.NoFileExists(t, filepath.Join(root, "r.json"))
			assert.NoFileExists(t, filepath.Join(root, "e.json"))
		})
	}

	t.Run("conftest を起動できなければ、結果を書かずに errTool で終了コードは 2", func(t *testing.T) {
		t.Parallel()
		root, args := setup(t)
		err := runApply(args, &bytes.Buffer{}, tooltest.Missing, root)
		require.ErrorIs(t, err, errTool)
		assert.Equal(t, 2, exitCode(err))
		assert.NoFileExists(t, filepath.Join(root, "r.json"))
	})

	t.Run("-work が tmp/ の下の相対パスでなければ、何も建てずに errUsage", func(t *testing.T) {
		t.Parallel()
		root, args := setup(t)
		args[slices.Index(args, "-work")+1] = "../w"
		var got []string
		require.ErrorIs(t, runApply(args, &bytes.Buffer{}, conftestTool(t, &got, nil, outs), root), errUsage)
		assert.Nil(t, got)
		assert.NoDirExists(t, filepath.Join(root, "tmp"))
	})

	for _, c := range []struct{ name, flag, rel string }{
		{"相対の run", "-run", "tmp/w/run"},
		{"絶対の run", "-run", "<root>/tmp/w/run"},
		{"Policy の木", "-policy", "<root>/tmp/w/rego"},
		{"宣言", "-decl", "<root>/tmp/w/d.json"},
		{"層の宣言", "-layer", "<root>/tmp/w/l.json"},
		{"schema", "-schema", "<root>/tmp/w/s.json"},
		{"結果", "-result", "<root>/tmp/w/r.json"},
		{"env の結果", "-env-result", "<root>/tmp/w/e.json"},
		{"まだ無い結果を、-work を指す symlink の下に", "-result", "<root>/link/new.json"},
	} {
		t.Run("-work が"+c.name+"を含めば、何も消さずに errUsage", func(t *testing.T) {
			t.Parallel()
			root, args := setup(t)
			require.NoError(t, writeText(filepath.Join(root, "tmp", "w", "keep"), "old"))
			require.NoError(t, os.Symlink(filepath.Join(root, "tmp", "w"), filepath.Join(root, "link")))
			args[slices.Index(args, c.flag)+1] = strings.Replace(c.rel, "<root>", root, 1)
			before := snapshot(t, root)
			var got []string
			err := runApply(args, &bytes.Buffer{}, conftestTool(t, &got, nil, outs), root)
			require.ErrorIs(t, err, errUsage)
			assert.Contains(t, err.Error(), "が重なります（作り直すと消えます）")
			assert.Nil(t, got)
			assert.Equal(t, before, snapshot(t, root), "何も消さない")
		})
	}

	t.Run("-work が -run の下の入力の置き場の中なら、何も消さずに errUsage", func(t *testing.T) {
		t.Parallel()
		root, args := setup(t)
		args[slices.Index(args, "-run")+1] = "tmp/p/run"
		require.NoError(t, writeText(filepath.Join(root, "tmp", "p", "run", "inputs", "a.json"), "{}"))
		args[slices.Index(args, "-work")+1] = "tmp/p/run/inputs/w"
		before := snapshot(t, root)
		var got []string
		require.ErrorIs(t, runApply(args, &bytes.Buffer{}, conftestTool(t, &got, nil, outs), root), errUsage)
		assert.Nil(t, got)
		assert.Equal(t, before, snapshot(t, root))
	})

	for name, c := range map[string]struct {
		mutate func(root string, args []string)
		want   string
	}{
		"-result と -env-result が同じファイル": {func(root string, args []string) {
			args[slices.Index(args, "-env-result")+1] = filepath.Join(root, "r.json")
		}, "が同じファイル"},
		"結果のファイルが、-work の下のまだ無い先を指す symlink": {func(root string, _ []string) {
			require.NoError(t, os.Symlink(filepath.Join(root, "tmp", "w", "reference", "out", "inputs", "a.json"), filepath.Join(root, "r.json")))
		}, "が symlink です"},
		"env の結果を置くディレクトリが無い": {func(root string, args []string) {
			args[slices.Index(args, "-env-result")+1] = filepath.Join(root, "none", "e.json")
		}, "を置くディレクトリがありません"},
	} {
		t.Run(name+"なら、何も起動せず結果を書かずに errUsage", func(t *testing.T) {
			t.Parallel()
			root, args := setup(t)
			c.mutate(root, args)
			var got []string
			err := runApply(args, &bytes.Buffer{}, conftestTool(t, &got, nil, outs), root)
			require.ErrorIs(t, err, errUsage)
			assert.Contains(t, err.Error(), c.want)
			assert.Nil(t, got)
			assert.NoFileExists(t, filepath.Join(root, "e.json"))
		})
	}

	for _, flag := range []string{"-run", "-policy", "-decl", "-layer", "-schema", "-work", "-result", "-env-result"} {
		t.Run(flag+" が無ければ、使い方を示して errUsage", func(t *testing.T) {
			t.Parallel()
			root, args := setup(t)
			i := slices.Index(args, flag)
			dropped := append(append([]string{}, args[:i]...), args[i+2:]...)
			var got []string
			err := runApply(dropped, &bytes.Buffer{}, conftestTool(t, &got, nil, outs), root)
			require.ErrorIs(t, err, errUsage)
			assert.Contains(t, err.Error(), "tf-policy conftest -run <dir>")
			assert.Nil(t, got)
		})
	}
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func Test_applyPolicy(t *testing.T) {
	t.Parallel()

	t.Run("dir に配置を建て、固定の引数の conftest の stdout を返す", func(t *testing.T) {
		t.Parallel()
		src := tree(t, map[string]string{"inputs/a.json": "{}", "d.json": "D", "l.json": "L"})
		dir := filepath.Join(t.TempDir(), "apply")
		var got []string
		layouts := map[string]map[string]string{}
		out, err := applyPolicy(dir, applyShared{policy: applyTree(t), decl: filepath.Join(src, "d.json"), layer: filepath.Join(src, "l.json")}, []string{"plan.a", "plan.input"}, filepath.Join(src, "inputs"), "", &bytes.Buffer{}, conftestTool(t, &got, layouts, map[string]string{"apply": `[{"namespace":"plan.a"}]`}))
		require.NoError(t, err)
		assert.Equal(t, `[{"namespace":"plan.a"}]`, string(out))
		assert.Equal(t, []string{"apply " + stepConftest}, got)
		layout := layouts["apply"]
		assert.Equal(t, "D", readText(t, filepath.Join(dir, "data.json")))
		assert.Equal(t, "{}\n", readText(t, filepath.Join(dir, "out", "provider-schema.json")))
		assert.Contains(t, layout, filepath.Join("rego", "lib", "input.rego"))
		assert.NotContains(t, layout, filepath.Join("rego", "env_x.rego"))
	})

	t.Run("宣言を読めなければ、conftest を起動せずに errRead", func(t *testing.T) {
		t.Parallel()
		src := tree(t, map[string]string{"inputs/a.json": "{}", "l.json": "L"})
		var got []string
		_, err := applyPolicy(filepath.Join(t.TempDir(), "apply"), applyShared{policy: applyTree(t), decl: filepath.Join(src, "none.json"), layer: filepath.Join(src, "l.json")}, []string{"plan.a"}, filepath.Join(src, "inputs"), "", &bytes.Buffer{}, conftestTool(t, &got, nil, nil))
		require.ErrorIs(t, err, errRead)
		assert.Nil(t, got)
	})
}

func Test_within(t *testing.T) {
	t.Parallel()

	t.Run("dir 自身とその下を真、外と兄弟を偽と読む", func(t *testing.T) {
		t.Parallel()
		assert.True(t, within("/a/b", "/a/b"))
		assert.True(t, within("/a/b", "/a/b/c/d"))
		assert.False(t, within("/a/b", "/a/bc"))
		assert.False(t, within("/a/b", "/a"))
	})
}

func Test_realPath(t *testing.T) {
	t.Parallel()

	t.Run("symlink を解き、無いパスはそのまま返す", func(t *testing.T) {
		t.Parallel()
		base := tree(t, map[string]string{"real/f": ""})
		link := filepath.Join(base, "link")
		require.NoError(t, os.Symlink(filepath.Join(base, "real"), link))
		assert.Equal(t, filepath.Join(base, "real"), realPath(link))
		assert.Equal(t, filepath.Join(base, "none"), realPath(filepath.Join(base, "none")))
	})
}

func Test_overlaps(t *testing.T) {
	t.Parallel()

	for name, rel := range map[string]string{"相対": "tmp/w/in", "絶対": "<root>/tmp/w/in", "外から中を指す symlink": "<root>/link"} {
		t.Run(name+"のパスを、空のパスを飛ばして含むと読む", func(t *testing.T) {
			t.Parallel()
			root := tree(t, map[string]string{"tmp/w/in/a.json": ""})
			require.NoError(t, os.Symlink(filepath.Join(root, "tmp", "w", "in"), filepath.Join(root, "link")))
			p := strings.Replace(rel, "<root>", root, 1)
			got, ok := overlaps(root, "tmp/w", "", p)
			assert.True(t, ok)
			assert.Equal(t, p, got)
		})
	}

	t.Run("外のパスと、字面の似た兄弟は含まないと読む", func(t *testing.T) {
		t.Parallel()
		root := tree(t, map[string]string{"tmp/w/in/a.json": "", "keep/x": ""})
		_, ok := overlaps(root, "tmp/w", filepath.Join(root, "keep"), "tmp/ww")
		assert.False(t, ok)
	})
}

func Test_absPath(t *testing.T) {
	t.Parallel()

	t.Run("相対パスは root から、絶対パスはそのまま絶対パスにする", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "/r/a/b", absPath("/r", "a/b"))
		assert.Equal(t, "/x/y", absPath("/r", "/x/y"))
	})
}

func Test_checkWorkOverlap(t *testing.T) {
	t.Parallel()

	targets := []applyTarget{{inputs: "run/inputs", namespaces: "run/namespaces.txt", name: "reference"}}

	t.Run("どれとも重ならなければ通る", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, checkWorkOverlap(tree(t, nil), "tmp/w", []string{"policy"}, targets))
	})

	t.Run("fixed のパスと重なれば、それを名指して errUsage", func(t *testing.T) {
		t.Parallel()
		err := checkWorkOverlap(tree(t, nil), "tmp/w", []string{"tmp/w/policy"}, targets)
		require.ErrorIs(t, err, errUsage)
		assert.Contains(t, err.Error(), `-work "tmp/w" と tmp/w/policy が重なります`)
	})

	t.Run("target の一覧と重なれば、それを名指して errUsage", func(t *testing.T) {
		t.Parallel()
		err := checkWorkOverlap(tree(t, nil), "run", []string{"policy"}, targets)
		require.ErrorIs(t, err, errUsage)
		assert.Contains(t, err.Error(), "run/inputs")
	})
}

func Test_checkResultFiles(t *testing.T) {
	t.Parallel()

	t.Run("別のファイルで、置くディレクトリがあれば通る", func(t *testing.T) {
		t.Parallel()
		root := tree(t, map[string]string{"out/.keep": ""})
		require.NoError(t, checkResultFiles(root, filepath.Join(root, "out", "a.json"), filepath.Join(root, "out", "b.json")))
	})

	t.Run("同じファイルを指せば errUsage", func(t *testing.T) {
		t.Parallel()
		root := tree(t, map[string]string{"out/.keep": ""})
		err := checkResultFiles(root, "out/a.json", filepath.Join(root, "out", "a.json"))
		require.ErrorIs(t, err, errUsage)
		assert.Contains(t, err.Error(), "-result と -env-result が同じファイル")
	})

	t.Run("symlink なら errUsage", func(t *testing.T) {
		t.Parallel()
		root := tree(t, map[string]string{"out/x": ""})
		link := filepath.Join(root, "out", "a.json")
		require.NoError(t, os.Symlink(filepath.Join(root, "out", "x"), link))
		err := checkResultFiles(root, link, filepath.Join(root, "out", "b.json"))
		require.ErrorIs(t, err, errUsage)
		assert.Contains(t, err.Error(), "が symlink です")
	})

	t.Run("置くディレクトリが無ければ errUsage", func(t *testing.T) {
		t.Parallel()
		root := tree(t, map[string]string{"out/.keep": ""})
		err := checkResultFiles(root, filepath.Join(root, "out", "a.json"), filepath.Join(root, "none", "b.json"))
		require.ErrorIs(t, err, errUsage)
		assert.Contains(t, err.Error(), "を置くディレクトリがありません")
	})
}

func Test_readNamespaceLists(t *testing.T) {
	t.Parallel()

	t.Run("各 target の一覧を target の順に返す", func(t *testing.T) {
		t.Parallel()
		dir := tree(t, map[string]string{"a.txt": "plan.a\nplan.b\n", "b.txt": "plan.env_x\n"})
		got, err := readNamespaceLists([]applyTarget{{namespaces: filepath.Join(dir, "a.txt")}, {namespaces: filepath.Join(dir, "b.txt")}})
		require.NoError(t, err)
		assert.Equal(t, [][]string{{"plan.a", "plan.b"}, {"plan.env_x"}}, got)
	})

	t.Run("一覧が空なら errFailed", func(t *testing.T) {
		t.Parallel()
		dir := tree(t, map[string]string{"a.txt": "\n"})
		_, err := readNamespaceLists([]applyTarget{{namespaces: filepath.Join(dir, "a.txt")}})
		require.ErrorIs(t, err, errFailed)
	})

	t.Run("一覧を読めなければ errRead", func(t *testing.T) {
		t.Parallel()
		_, err := readNamespaceLists([]applyTarget{{namespaces: filepath.Join(t.TempDir(), "none")}})
		require.ErrorIs(t, err, errRead)
	})
}

func Test_applyTargets(t *testing.T) {
	t.Parallel()

	setup := func(t *testing.T) (string, []applyTarget) {
		t.Helper()
		src := tree(t, map[string]string{"in/a.json": "{}", "d.json": "D", "l.json": "L", "res/.keep": ""})
		return src, []applyTarget{
			{inputs: filepath.Join(src, "in"), result: filepath.Join(src, "res", "ref.json"), name: "reference"},
			{inputs: filepath.Join(src, "in"), result: filepath.Join(src, "res", "env.json"), name: "env"},
		}
	}
	lists := [][]string{{"plan.a"}, {"plan.env_x"}}

	t.Run("各 target に掛けてから、結果を各 result に書く", func(t *testing.T) {
		t.Parallel()
		src, targets := setup(t)
		var got []string
		tool := conftestTool(t, &got, nil, map[string]string{"reference": "R", "env": "E"})
		work := t.TempDir()
		require.NoError(t, applyTargets(work, applyShared{policy: applyTree(t), decl: filepath.Join(src, "d.json"), layer: filepath.Join(src, "l.json")}, targets, lists, &bytes.Buffer{}, tool))
		assert.Equal(t, []string{"reference " + stepConftest, "env " + stepConftest}, got)
		assert.Equal(t, "R", readText(t, filepath.Join(src, "res", "ref.json")))
		assert.Equal(t, "E", readText(t, filepath.Join(src, "res", "env.json")))
		for _, name := range []string{"reference", "env"} {
			assert.Equal(t, "D", readText(t, filepath.Join(work, name, layoutDeclFile)), name)
			assert.Equal(t, "L", readText(t, filepath.Join(work, name, layoutLayerFile)), name)
		}
	})

	t.Run("後の target が落ちれば、どの結果も書かずに名指す", func(t *testing.T) {
		t.Parallel()
		src, targets := setup(t)
		targets[1].inputs = filepath.Join(src, "none")
		var got []string
		err := applyTargets(t.TempDir(), applyShared{policy: applyTree(t), decl: filepath.Join(src, "d.json"), layer: filepath.Join(src, "l.json")}, targets, lists, &bytes.Buffer{}, conftestTool(t, &got, nil, nil))
		require.ErrorIs(t, err, errRead)
		assert.Contains(t, err.Error(), "env の入力")
		assert.NoFileExists(t, filepath.Join(src, "res", "ref.json"))
	})

	t.Run("結果を書けなければ失敗する", func(t *testing.T) {
		t.Parallel()
		src, targets := setup(t)
		targets[0].result = filepath.Join(src, "none", "ref.json")
		var got []string
		err := applyTargets(t.TempDir(), applyShared{policy: applyTree(t), decl: filepath.Join(src, "d.json"), layer: filepath.Join(src, "l.json")}, targets, lists, &bytes.Buffer{}, conftestTool(t, &got, nil, nil))
		require.ErrorIs(t, err, os.ErrNotExist)
		assert.Contains(t, err.Error(), "の書き込み")
		assert.Equal(t, []string{"reference " + stepConftest, "env " + stepConftest}, got)
		assert.NoFileExists(t, filepath.Join(src, "res", "env.json"))
	})
}
