package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/toolrun/tooltest"
)

const canaryWarningJSON = `{"format_version":"1.0","valid":true,"error_count":0,"warning_count":1,"diagnostics":[
{"severity":"warning","summary":"Argument is deprecated","detail":"managed_policy_arns is deprecated.","address":"aws_iam_role.this",
"range":{"filename":"main.tf","start":{"line":4,"column":25,"byte":90},"end":{"line":4,"column":27,"byte":92}},
"snippet":{"context":"resource \"aws_iam_role\" \"this\"","code":"  managed_policy_arns = []","start_line":4,"highlight_start_offset":24,"highlight_end_offset":26,"values":[]}}]}`

// 偽の道具は書いた直後のファイルを exec せず、/bin/sh に読ませて起動する（理由は fakeTool）。
// canaryTool は、main.tf が非推奨の引数を持てば警告を、持たなければ警告の無い結果を出す偽の terraform を作る。
// behaves が "silent" なら、非推奨の引数を書いても警告を出さない（Provider が警告をやめた形）。
func canaryTool(t *testing.T, behaves string) toolFunc {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "warn.json"), []byte(canaryWarningJSON), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "clean.json"), []byte(cleanJSON), 0o600))
	script := filepath.Join(dir, "terraform")
	body := `#!/bin/sh
[ "$1" = validate ] || exit 0
if [ "` + behaves + `" != silent ] && grep -q managed_policy_arns main.tf; then cat '` + filepath.Join(dir, "warn.json") + `'; else cat '` + filepath.Join(dir, "clean.json") + `'; fi
`
	require.NoError(t, os.WriteFile(script, []byte(body), 0o600))
	return func(ctx context.Context, d string, env []string, step string, _ ...string) *exec.Cmd {
		c := exec.CommandContext(ctx, "/bin/sh", script, step)
		c.Dir, c.Env = d, env
		return c
	}
}

func canaryArgs(t *testing.T, work string) []string {
	t.Helper()
	ref := tree(t, map[string]string{"versions.tf": "terraform {}\n", ".terraform.lock.hcl": "# lock\n"})
	return []string{"-data", t.TempDir(), "-work", work, "-reference", ref}
}

// inCaseDir は、d が canary のケース name の基点の下かを返す。
func inCaseDir(d, name string) bool {
	sep := string(filepath.Separator)
	return strings.Contains(d, sep+name+sep)
}

// missingIn は、ケース name の下では起動できない道具を返し、それ以外は next へ渡す。
func missingIn(next toolFunc, name string) toolFunc {
	return func(ctx context.Context, d string, env []string, step string, _ ...string) *exec.Cmd {
		if inCaseDir(d, name) {
			return tooltest.Missing(ctx, d, env, step)
		}
		return next(ctx, d, env, step)
	}
}

// missingOnValidate は、ケース name の下の validate を *count に数え、n 回目だけ起動できない道具を返す。
func missingOnValidate(next toolFunc, name string, n int, count *int) toolFunc {
	return func(ctx context.Context, d string, env []string, step string, _ ...string) *exec.Cmd {
		if step != stepValidate || !inCaseDir(d, name) {
			return next(ctx, d, env, step)
		}
		*count++
		if *count == n {
			return tooltest.Missing(ctx, d, env, step)
		}
		return next(ctx, d, env, step)
	}
}

// failingIn は、ケース name の下では終了コード 1 で終わる道具を返し、それ以外は next へ渡す。
func failingIn(next toolFunc, name string) toolFunc {
	return func(ctx context.Context, d string, env []string, step string, _ ...string) *exec.Cmd {
		if inCaseDir(d, name) {
			return exec.CommandContext(ctx, "/bin/sh", "-c", "exit 1")
		}
		return next(ctx, d, env, step)
	}
}

// assertCanaryWorkRejected は、-work が work のとき、何も消さず道具も起動せずに -work を名指す errUsage で
// 終わることを確かめる。work が "<root>/keep" なら root の下の keep の絶対パスに読み替える。
func assertCanaryWorkRejected(t *testing.T, work string) {
	t.Helper()
	world, root, _ := workWorld(t)
	if work == "<root>/keep" {
		work = filepath.Join(root, "keep")
	}
	before := snapshot(t, world)
	tool, calls := fakeTool(t)
	err := runValidateCanary(canaryArgs(t, work), &bytes.Buffer{}, tool, root)
	require.ErrorIs(t, err, errUsage)
	assert.Equal(t, 2, exitCode(err))
	if work != "" {
		assert.Contains(t, err.Error(), fmt.Sprintf("-work %q", work))
	}
	assert.Empty(t, calls())
	assert.Equal(t, before, snapshot(t, world))
}

// assertUnchangedOutside は、prefix の下を除くファイルが before と after で同じことを確かめる。
func assertUnchangedOutside(t *testing.T, before, after map[string]string, prefix string) {
	t.Helper()
	for rel, sum := range before {
		if !strings.HasPrefix(rel, prefix) {
			assert.Equal(t, sum, after[rel], rel)
		}
	}
}

func Test_runValidateCanary(t *testing.T) {
	t.Parallel()

	t.Run("非推奨の引数で落ち、抑止の宣言ときれいな構成で通れば成功する", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		require.NoError(t, runValidateCanary(canaryArgs(t, "tmp/w"), &out, canaryTool(t, ""), tree(t, nil)))
		assert.Contains(t, out.String(), "✅ tf-validate は AWS Provider の非推奨の引数で落ち")
	})

	t.Run("非推奨の引数で警告が出なければ失敗する", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		err := runValidateCanary(canaryArgs(t, "tmp/w"), &out, canaryTool(t, "silent"), tree(t, nil))
		require.ErrorIs(t, err, errCanary)
		assert.Contains(t, err.Error(), "deprecated detail")
	})

	t.Run("init が落ちれば失敗する", func(t *testing.T) {
		t.Parallel()
		broken := func(ctx context.Context, d string, env []string, _ string, _ ...string) *exec.Cmd {
			c := exec.CommandContext(ctx, "false")
			c.Dir, c.Env = d, env
			return c
		}
		require.ErrorIs(t, runValidateCanary(canaryArgs(t, "tmp/w"), &bytes.Buffer{}, broken, tree(t, nil)), errCanary)
	})

	t.Run("道具を起動できなければ、ケースの不成立に畳まずに errTool で終了コードは 2", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		err := runValidateCanary(canaryArgs(t, "tmp/w"), &out, tooltest.Missing, tree(t, nil))
		require.ErrorIs(t, err, errTool)
		require.NotErrorIs(t, err, errCanary)
		assert.Equal(t, 2, exitCode(err))
		assert.NotContains(t, out.String(), "--- canary")
	})

	t.Run("落ちることを期待するケースで道具を起動できなくても、期待どおりに落ちたと数えずに errTool", func(t *testing.T) {
		t.Parallel()
		tool := missingIn(canaryTool(t, ""), "deprecated")
		var out bytes.Buffer
		err := runValidateCanary(canaryArgs(t, "tmp/w"), &out, tool, tree(t, nil))
		require.ErrorIs(t, err, errTool)
		require.NotErrorIs(t, err, errCanary)
		assert.Equal(t, 2, exitCode(err))
		assert.NotContains(t, out.String(), "--- canary deprecated")
		assert.NotContains(t, err.Error(), "それまでに落ちたケース")
	})

	t.Run("抑止の宣言を当てた validate だけを起動できなければ、errTool で終了コードは 2", func(t *testing.T) {
		t.Parallel()
		validates := 0
		tool := missingOnValidate(canaryTool(t, ""), "deprecated", 2, &validates)
		var out bytes.Buffer
		err := runValidateCanary(canaryArgs(t, "tmp/w"), &out, tool, tree(t, nil))
		require.ErrorIs(t, err, errTool)
		require.NotErrorIs(t, err, errCanary)
		assert.Equal(t, 2, exitCode(err))
		assert.Equal(t, 2, validates, "deprecated の validate は、警告を見る1回目と抑止を当てる2回目")
		assert.NotContains(t, out.String(), "--- canary")
	})

	t.Run("clean が期待どおりでなく、抑止を当てる validate だけを起動できなければ、clean を文面にだけ名指して errTool", func(t *testing.T) {
		t.Parallel()
		validates := 0
		tool := failingIn(missingOnValidate(canaryTool(t, ""), "deprecated", 2, &validates), "clean")
		err := runValidateCanary(canaryArgs(t, "tmp/w"), &bytes.Buffer{}, tool, tree(t, nil))
		require.ErrorIs(t, err, errTool)
		require.NotErrorIs(t, err, errCanary)
		assert.Equal(t, 2, exitCode(err))
		assert.Contains(t, err.Error(), "canary ignored で打ち切りました（それまでに落ちたケース: clean）")
	})

	t.Run("先のケースが期待どおりでなく、後のケースで道具を起動できなければ、先のケースを文面にだけ名指して errTool", func(t *testing.T) {
		t.Parallel()
		tool := failingIn(missingIn(canaryTool(t, ""), "deprecated"), "clean")
		var out bytes.Buffer
		err := runValidateCanary(canaryArgs(t, "tmp/w"), &out, tool, tree(t, nil))
		require.ErrorIs(t, err, errTool)
		require.NotErrorIs(t, err, errCanary)
		assert.Equal(t, 2, exitCode(err))
		assert.Contains(t, err.Error(), "canary deprecated で打ち切りました（それまでに落ちたケース: clean）")
		assert.Contains(t, out.String(), "--- canary clean の出力")
	})

	t.Run("reference の lock が無ければ失敗する", func(t *testing.T) {
		t.Parallel()
		ref := tree(t, map[string]string{"versions.tf": ""})
		args := []string{"-data", t.TempDir(), "-work", "tmp/w", "-reference", ref}
		err := runValidateCanary(args, &bytes.Buffer{}, canaryTool(t, ""), tree(t, nil))
		require.Error(t, err)
		require.NotErrorIs(t, err, errCanary)
	})

	t.Run("引数の誤りは errUsage", func(t *testing.T) {
		t.Parallel()
		for name, args := range map[string][]string{
			"-data が相対": {"-data", "d", "-work", "tmp/w", "-reference", "r"},
			"-work が無い": {"-data", "/d", "-reference", "r"},
			"余計な引数":     {"-data", "/d", "-work", "tmp/w", "-reference", "r", "x"},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				require.ErrorIs(t, runValidateCanary(args, &bytes.Buffer{}, canaryTool(t, ""), tree(t, nil)), errUsage)
			})
		}
	})

	t.Run("-work が tmp/ の下の相対パスでなければ、何も消さず道具も起動せずに、-work を名指す errUsage で終了コードは 2", func(t *testing.T) {
		t.Parallel()
		for _, work := range []string{
			"", ".", "tmp", "tmp/", "tmp/.", "<root>/keep", "keep", "tmp/../keep", "../x", "TMP/x",
			"tmp/out", "tmp/out/w", "tmp/self",
		} {
			t.Run(work, func(t *testing.T) {
				t.Parallel()
				assertCanaryWorkRejected(t, work)
			})
		}
	})

	t.Run("-work を2度渡せば後の値を使う", func(t *testing.T) {
		t.Parallel()
		world, root, _ := workWorld(t)
		before := snapshot(t, world)
		tool, calls := fakeTool(t)
		args := append(canaryArgs(t, "tmp/c/work"), "-work", "../x")
		err := runValidateCanary(args, &bytes.Buffer{}, tool, root)
		require.ErrorIs(t, err, errUsage)
		assert.Contains(t, err.Error(), `-work "../x"`)
		assert.Empty(t, calls())
		assert.Equal(t, before, snapshot(t, world))

		args = append(canaryArgs(t, "../x"), "-work", "tmp/c/work")
		require.NoError(t, runValidateCanary(args, &bytes.Buffer{}, canaryTool(t, ""), root))
		assert.DirExists(t, filepath.Join(root, "tmp", "c", "work", "clean"))
	})

	t.Run("-work だけを作り直し、tmp/ 自身・兄弟・tmp/ の外を残す", func(t *testing.T) {
		t.Parallel()
		for _, work := range []string{"tmp/c/work", "./tmp/c/work"} {
			t.Run(work, func(t *testing.T) {
				t.Parallel()
				world, root, _ := workWorld(t)
				before := snapshot(t, world)
				require.NoError(t, runValidateCanary(canaryArgs(t, work), &bytes.Buffer{}, canaryTool(t, ""), root))
				after := snapshot(t, world)
				assertUnchangedOutside(t, before, after, filepath.Join("root", "tmp", "c", "work"))
				assert.NotContains(t, after, filepath.Join("root", "tmp", "c", "work", "old"), "前回の中身は消す")
				assert.Contains(t, after, filepath.Join("root", "tmp", "c", "work", "clean"))
			})
		}
	})

	t.Run("root に tmp/ が無ければ作って通る", func(t *testing.T) {
		t.Parallel()
		root := tree(t, map[string]string{"keep/f": "keep"})
		require.NoError(t, runValidateCanary(canaryArgs(t, "tmp/c/work"), &bytes.Buffer{}, canaryTool(t, ""), root))
		assert.DirExists(t, filepath.Join(root, "tmp", "c", "work", "clean"))
		assert.FileExists(t, filepath.Join(root, "keep", "f"))
	})

	t.Run("workdir.Resolve が通す字面は、整えた tmp/ の下のパスに建てる", func(t *testing.T) {
		t.Parallel()
		for _, c := range []struct{ work, want string }{
			{"tmp//x", "tmp/x"}, {"tmp/x/", "tmp/x"}, {"tmp/x ", "tmp/x "}, {"tmp/self/w", "tmp/self/w"},
		} {
			t.Run(c.work, func(t *testing.T) {
				t.Parallel()
				_, root, _ := workWorld(t)
				require.NoError(t, runValidateCanary(canaryArgs(t, c.work), &bytes.Buffer{}, canaryTool(t, ""), root))
				assert.DirExists(t, filepath.Join(root, filepath.FromSlash(c.want), "clean"))
			})
		}
	})

	git := func(t *testing.T, dir string, args ...string) {
		t.Helper()
		c := exec.CommandContext(t.Context(), "git", append([]string{"-c", "core.hooksPath=/dev/null"}, args...)...)
		c.Dir = dir
		out, err := c.CombinedOutput()
		require.NoError(t, err, string(out))
	}

	t.Run("tmp/ 自身が git の追跡している外への symlink なら使い方の誤りで、先を消さない", func(t *testing.T) {
		t.Parallel()
		world := tree(t, map[string]string{"root/keep/f": "keep", "elsewhere/c/work/old": "old", "elsewhere/stale.txt": "stale"})
		root, elsewhere := filepath.Join(world, "root"), filepath.Join(world, "elsewhere")
		require.NoError(t, os.Symlink(elsewhere, filepath.Join(root, "tmp")))
		git(t, root, "init", "-q")
		git(t, root, "add", "tmp")
		before := snapshot(t, elsewhere)
		tool, calls := fakeTool(t)
		err := runValidateCanary(canaryArgs(t, "tmp/c/work"), &bytes.Buffer{}, tool, root)
		require.ErrorIs(t, err, errUsage)
		assert.Empty(t, calls())
		assert.Equal(t, before, snapshot(t, elsewhere))
	})

	t.Run("tmp/ 自身が git の追跡していない外への symlink なら、その先を tmp/ として通し、先の兄弟を残す", func(t *testing.T) {
		t.Parallel()
		world := tree(t, map[string]string{"root/keep/f": "keep", "elsewhere/c/data/f": "data", "elsewhere/stale.txt": "stale"})
		root, elsewhere := filepath.Join(world, "root"), filepath.Join(world, "elsewhere")
		require.NoError(t, os.Symlink(elsewhere, filepath.Join(root, "tmp")))
		git(t, root, "init", "-q")
		require.NoError(t, runValidateCanary(canaryArgs(t, "tmp/c/work"), &bytes.Buffer{}, canaryTool(t, ""), root))
		assert.DirExists(t, filepath.Join(elsewhere, "c", "work", "clean"))
		assert.FileExists(t, filepath.Join(elsewhere, "c", "data", "f"))
		assert.FileExists(t, filepath.Join(elsewhere, "stale.txt"))
		assert.FileExists(t, filepath.Join(root, "keep", "f"))
	})
}

func Test_canaryRun_check(t *testing.T) {
	t.Parallel()

	t.Run("期待どおりなら何も足さず、何も書かない", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		r := &canaryRun{w: &out}
		r.check("clean", true, "x")
		assert.Empty(t, r.failed)
		assert.Empty(t, out.String())
	})

	t.Run("期待どおりでなければ名前を順に足し、出力を書く", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		r := &canaryRun{w: &out}
		r.check("clean", false, "a")
		r.check("deprecated", false, "b")
		assert.Equal(t, []string{"clean", "deprecated"}, r.failed)
		assert.Equal(t, "--- canary clean の出力:\na\n--- canary deprecated の出力:\nb\n", out.String())
	})
}

func Test_canaryRun_aborted(t *testing.T) {
	t.Parallel()

	t.Run("落ちたケースが無ければ、誤りをそのまま返す", func(t *testing.T) {
		t.Parallel()
		r := &canaryRun{w: &bytes.Buffer{}}
		err := r.aborted("clean", errTool)
		require.ErrorIs(t, err, errTool)
		assert.Equal(t, errTool.Error(), err.Error())
	})

	t.Run("落ちたケースがあれば、文面にだけ添える", func(t *testing.T) {
		t.Parallel()
		r := &canaryRun{w: &bytes.Buffer{}, failed: []string{"clean", "deprecated"}}
		err := r.aborted("ignored", errTool)
		require.ErrorIs(t, err, errTool)
		require.NotErrorIs(t, err, errCanary)
		assert.Contains(t, err.Error(), "canary ignored で打ち切りました（それまでに落ちたケース: clean deprecated）")
	})
}

func Test_canaryRun_ignoredCase(t *testing.T) {
	t.Parallel()

	// deprecated は、deprecated のケースを建てて validate を1回走らせ、その引数と基点を返す。
	deprecated := func(t *testing.T, tool toolFunc) (canaryOptions, string) {
		t.Helper()
		opts, err := parseValidateCanary(canaryArgs(t, "tmp/w"), &bytes.Buffer{}, tree(t, nil))
		require.NoError(t, err)
		base, err := canaryCase(opts.workDir, "deprecated", opts.reference, canaryDeprecated)
		require.NoError(t, err)
		_, _ = validateFixture(base, opts.data, opts.empty, tool)

		return opts, base
	}

	t.Run("警告の detail で抑止した validate が通れば、何も落とさない", func(t *testing.T) {
		t.Parallel()
		tool := canaryTool(t, "")
		opts, base := deprecated(t, tool)
		var out bytes.Buffer
		r := &canaryRun{w: &out}
		require.NoError(t, r.ignoredCase(opts, base, tool))
		assert.Empty(t, r.failed)
		assert.FileExists(t, filepath.Join(opts.workDir, "ignore-aws.yaml"))
	})

	t.Run("警告の detail を取れなければ detail を落とし、誤りは返さない", func(t *testing.T) {
		t.Parallel()
		tool := canaryTool(t, "silent")
		opts, base := deprecated(t, tool)
		r := &canaryRun{w: &bytes.Buffer{}}
		require.NoError(t, r.ignoredCase(opts, base, tool))
		assert.Equal(t, []string{"detail"}, r.failed)
		assert.NoFileExists(t, filepath.Join(opts.workDir, "ignore-aws.yaml"))
	})

	t.Run("抑止を当てた validate で道具を起動できなければ errTool", func(t *testing.T) {
		t.Parallel()
		opts, base := deprecated(t, canaryTool(t, ""))
		r := &canaryRun{w: &bytes.Buffer{}}
		require.ErrorIs(t, r.ignoredCase(opts, base, tooltest.Missing), errTool)
		assert.Empty(t, r.failed)
	})
}

func Test_validateCanary(t *testing.T) {
	t.Parallel()

	t.Run("root を runValidateCanary へ渡す", func(t *testing.T) {
		t.Parallel()
		world, root, _ := workWorld(t)
		before := snapshot(t, world)
		tool, calls := fakeTool(t)
		err := validateCanary(root)(canaryArgs(t, "tmp/out/w"), &bytes.Buffer{}, tool)
		require.ErrorIs(t, err, errUsage, "root の tmp/out は外を指す")
		assert.Empty(t, calls())
		assert.Equal(t, before, snapshot(t, world))

		require.NoError(t, validateCanary(root)(canaryArgs(t, "tmp/c/work"), &bytes.Buffer{}, canaryTool(t, "")))
		assert.DirExists(t, filepath.Join(root, "tmp", "c", "work", "clean"))
	})
}

func Test_parseValidateCanary(t *testing.T) {
	t.Parallel()

	t.Run("引数を解き、-work を作り直して空の抑止の宣言を置く", func(t *testing.T) {
		t.Parallel()
		root := tree(t, map[string]string{"tmp/c/work/old": "old"})
		data := t.TempDir()
		opts, err := parseValidateCanary([]string{"-data", data, "-work", "tmp/c/work", "-reference", "r"}, &bytes.Buffer{}, root)
		require.NoError(t, err)
		assert.Equal(t, data, opts.data)
		assert.Equal(t, "r", opts.reference)
		assert.NoFileExists(t, filepath.Join(opts.workDir, "old"))
		assert.Equal(t, filepath.Join(opts.workDir, "ignore-empty.yaml"), opts.empty)
		raw, err := os.ReadFile(opts.empty)
		require.NoError(t, err)
		assert.Equal(t, "warnings: []\n", string(raw))
	})

	t.Run("引数の誤りと tmp/ の下でない -work は errUsage", func(t *testing.T) {
		t.Parallel()
		for name, args := range map[string][]string{
			"知らない flag":      {"-x"},
			"-data が相対":      {"-data", "d", "-work", "tmp/w", "-reference", "r"},
			"-reference が無い": {"-data", "/d", "-work", "tmp/w"},
			"-work が外":       {"-data", "/d", "-work", "../x", "-reference", "r"},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				_, err := parseValidateCanary(args, &bytes.Buffer{}, tree(t, nil))
				require.ErrorIs(t, err, errUsage)
			})
		}
	})
}

func Test_canaryCase(t *testing.T) {
	t.Parallel()

	t.Run("reference の版を写した root を建て、構成に引数を足す", func(t *testing.T) {
		t.Parallel()
		ref := tree(t, map[string]string{"versions.tf": "v\n", ".terraform.lock.hcl": "l\n"})
		base, err := canaryCase(t.TempDir(), "c", ref, "  x = 1\n")
		require.NoError(t, err)
		root := filepath.Join(base, "usecases/x/reference")
		for f, want := range map[string]string{"versions.tf": "v\n", ".terraform.lock.hcl": "l\n"} {
			got, err := os.ReadFile(filepath.Join(root, f))
			require.NoError(t, err)
			assert.Equal(t, want, string(got))
		}
		main, err := os.ReadFile(filepath.Join(root, "main.tf"))
		require.NoError(t, err)
		assert.Contains(t, string(main), "  assume_role_policy = \"{}\"\n  x = 1\n}\n")
	})
}

func Test_validateFixture(t *testing.T) {
	t.Parallel()

	t.Run("構成が無ければ errNoTargets", func(t *testing.T) {
		t.Parallel()
		base := tree(t, map[string]string{"usecases/.keep": ""})
		_, err := validateFixture(base, "/d", "i.yaml", canaryTool(t, ""))
		require.ErrorIs(t, err, errNoTargets)
	})
}

func Test_onlyWarningDetail(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		body, want string
		ok         bool
	}{
		"警告がちょうど1件": {body: canaryWarningJSON, want: "managed_policy_arns is deprecated.", ok: true},
		"警告が0件":     {body: cleanJSON},
		"警告が2件":     {body: awsWarningJSON},
		"JSON でない":  {body: "x"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := filepath.Join(t.TempDir(), "1.json")
			require.NoError(t, os.WriteFile(p, []byte(c.body), 0o600))
			got, err := onlyWarningDetail(p)
			if !c.ok {
				require.ErrorIs(t, err, errCanary)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, c.want, got)
		})
	}

	t.Run("読めなければ errCanary", func(t *testing.T) {
		t.Parallel()
		_, err := onlyWarningDetail(filepath.Join(t.TempDir(), "missing.json"))
		require.ErrorIs(t, err, errCanary)
	})
}

func Test_writeIgnore(t *testing.T) {
	t.Parallel()

	t.Run("loadIgnore が読める宣言を書く", func(t *testing.T) {
		t.Parallel()
		p := filepath.Join(t.TempDir(), "i.yaml")
		require.NoError(t, writeIgnore(p, "d: with \"quotes\"\nand lines"))
		got, err := loadIgnore(p)
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, "d: with \"quotes\"\nand lines", got[0].Detail)
		assert.Equal(t, 1, got[0].Occurrences)
	})
}

func Test_writeText(t *testing.T) {
	t.Parallel()

	t.Run("親のディレクトリを作って書く", func(t *testing.T) {
		t.Parallel()
		p := filepath.Join(t.TempDir(), "a", "b.txt")
		require.NoError(t, writeText(p, "x"))
		got, err := os.ReadFile(p)
		require.NoError(t, err)
		assert.Equal(t, "x", string(got))
	})

	t.Run("親がファイルなら失敗する", func(t *testing.T) {
		t.Parallel()
		f := filepath.Join(t.TempDir(), "f")
		require.NoError(t, os.WriteFile(f, nil, 0o600))
		require.Error(t, writeText(filepath.Join(f, "b.txt"), "x"))
	})
}
