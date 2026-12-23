package main

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"terraform-aws-boilerplate/scripts/lib/testenv"
	"terraform-aws-boilerplate/scripts/lib/toolrun"
	"terraform-aws-boilerplate/scripts/lib/toolrun/tooltest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeLockScript は、uv pip compile の代わりに body を -o（$2）へ書く台本です。
func writeLockScript(body string) string {
	return "cat > \"$2\" <<'EOF'\n" + body + "EOF\necho 'Resolved 3 packages' >&2\necho stdout-copy\n"
}

func Test_runLock(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	type env struct {
		d      deps
		f      *fakeTools
		stderr *bytes.Buffer
		wd     string
		in     string
		out    string
	}
	setup := func(t *testing.T, script, in string) env {
		t.Helper()
		wd := miseDir(t, "3.14.10")
		inPath := filepath.Join(wd, "graphify.in")
		require.NoError(t, os.WriteFile(inPath, []byte(in), 0o600))
		f := &fakeTools{scripts: map[string]string{stepCompile: script}}
		var stderr bytes.Buffer
		d := testDeps(f, &stderr)
		d.wd = func() (string, error) { return wd, nil }

		return env{d: d, f: f, stderr: &stderr, wd: wd, in: inPath, out: filepath.Join(wd, "pylock.graphify.toml")}
	}
	assertNoTempLeft := func(t *testing.T, wd string) {
		t.Helper()
		left, err := os.ReadDir(filepath.Join(wd, "tmp"))
		require.NoError(t, err)
		assert.Empty(t, left)
	}

	t.Run("uv に窓と直接の依存の除外を渡し、照合を通った lockfile を -out へ置く", func(t *testing.T) {
		t.Parallel()
		e := setup(t, writeLockScript(fixtureBody), fixtureIn)
		require.NoError(t, runLock(ctx, []string{"-in", e.in, "-out", e.out}, e.d))
		got, err := os.ReadFile(e.out)
		require.NoError(t, err)
		assert.Equal(t, fixtureLock, string(got))
		c := e.f.call(t, stepCompile)
		require.Len(t, c.operands, 5)
		assert.Equal(t, filepath.Join(filepath.Dir(c.operands[1]), stagedInName), c.operands[0])
		assert.Equal(t, "pylock.graphify.toml", filepath.Base(c.operands[1]))
		assert.Equal(t, filepath.Join(e.wd, "tmp"), filepath.Dir(filepath.Dir(c.operands[1])))
		assert.Equal(t, []string{"3.14", "2026-12-16T00:00:00Z", "graphifyy=2026-12-23T00:00:00Z"}, c.operands[2:])
		assert.Equal(t, "UV_PYTHON_DOWNLOADS=never", c.env[len(c.env)-1])
		assert.Contains(t, e.stderr.String(), "Resolved 3 packages")
		assert.NotContains(t, e.stderr.String(), "stdout-copy")
		assert.Contains(t, e.stderr.String(), "✅ py-lock: "+e.out+" に 3 件")
		assertNoTempLeft(t, e.wd)
	})
	t.Run("相対パスの -in も読み、uv には読んだ宣言の写しを渡す", func(t *testing.T) {
		t.Parallel()
		e := setup(t, `cp "$1" "$(dirname "$2")/../in-seen"`+"\n"+writeLockScript(fixtureBody), fixtureIn)
		rel, err := filepath.Rel(mustGetwd(t), e.in)
		require.NoError(t, err)
		require.NoError(t, runLock(ctx, []string{"-in", rel, "-out", e.out}, e.d))
		in := e.f.call(t, stepCompile).operands[0]
		assert.Equal(t, stagedInName, filepath.Base(in))
		assert.Equal(t, filepath.Dir(e.f.call(t, stepCompile).operands[1]), filepath.Dir(in))
		got, err := os.ReadFile(filepath.Join(e.wd, "tmp", "in-seen"))
		require.NoError(t, err)
		assert.Equal(t, fixtureIn, string(got))
	})
	t.Run("読んだ後に -in が書き換わっても、uv は requirements の行を作った宣言を解く", func(t *testing.T) {
		t.Parallel()
		e := setup(t, `grep -qx 'graphifyy\[terraform\]==0.9.130' "$1" || exit 8`+"\n"+writeLockScript(fixtureBody), fixtureIn)
		f := e.f
		e.d.tool = func(c context.Context, dir string, env []string, step string, operands ...string) *exec.Cmd {
			require.NoError(t, os.WriteFile(e.in, []byte("graphifyy[sql]==0.9.130\n"), 0o600))

			return f.tool(c, dir, env, step, operands...)
		}
		require.NoError(t, runLock(ctx, []string{"-in", e.in, "-out", e.out}, e.d))
		got, err := os.ReadFile(e.out)
		require.NoError(t, err)
		assert.Equal(t, fixtureLock, string(got))
	})
	t.Run("既存の lockfile を uv の出力先へ写してから uv を起動する", func(t *testing.T) {
		t.Parallel()
		e := setup(t, `grep -q PRIOR "$2" || exit 5`+"\n"+writeLockScript(fixtureBody), fixtureIn)
		require.NoError(t, os.WriteFile(e.out, []byte("# PRIOR\n"), 0o644)) //nolint:gosec // 追跡するファイルと同じモード
		require.NoError(t, runLock(ctx, []string{"-in", e.in, "-out", e.out}, e.d))
		got, err := os.ReadFile(e.out)
		require.NoError(t, err)
		assert.Equal(t, fixtureLock, string(got))
	})
	t.Run("uv が非0で終われば -out を書き換えず errCompile で不成立（2）", func(t *testing.T) {
		t.Parallel()
		e := setup(t, "echo 'No solution found' >&2; exit 1", fixtureIn)
		require.NoError(t, os.WriteFile(e.out, []byte("# PRIOR\n"), 0o600))
		err := runLock(ctx, []string{"-in", e.in, "-out", e.out}, e.d)
		require.ErrorIs(t, err, errCompile)
		assert.Equal(t, 2, exitCode(err))
		assert.Contains(t, e.stderr.String(), "No solution found")
		got, rerr := os.ReadFile(e.out)
		require.NoError(t, rerr)
		assert.Equal(t, "# PRIOR\n", string(got))
		assertNoTempLeft(t, e.wd)
	})
	t.Run("uv が書いた lockfile が照合を通らなければ -out を書き換えない", func(t *testing.T) {
		t.Parallel()
		bad := strings.Replace(fixtureBody, "version = \"3.7\"\n", "version = \"3.7\"\n"+canarySdist+"\n", 1)
		e := setup(t, writeLockScript(bad), fixtureIn)
		err := runLock(ctx, []string{"-in", e.in, "-out", e.out}, e.d)
		require.ErrorIs(t, err, errNotWheel)
		assert.NoFileExists(t, e.out)
		assertNoTempLeft(t, e.wd)
	})
	t.Run("uv が書いた lockfile が照合を通らなければ、既存の -out は元のバイトのまま", func(t *testing.T) {
		t.Parallel()
		bad := strings.Replace(fixtureBody, "version = \"3.7\"\n", "version = \"3.7\"\n"+canarySdist+"\n", 1)
		e := setup(t, writeLockScript(bad), fixtureIn)
		require.NoError(t, os.WriteFile(e.out, []byte(fixtureLock), 0o600))
		require.ErrorIs(t, runLock(ctx, []string{"-in", e.in, "-out", e.out}, e.d), errNotWheel)
		got, err := os.ReadFile(e.out)
		require.NoError(t, err)
		assert.Equal(t, fixtureLock, string(got))
	})
	t.Run("uv の途中で中断されたら、既存の -out は元のバイトのまま", func(t *testing.T) {
		t.Parallel()
		cctx, cancel := context.WithCancel(ctx)
		e := setup(t, writeLockScript(fixtureBody), fixtureIn)
		require.NoError(t, os.WriteFile(e.out, []byte("# PRIOR\n"), 0o600))
		f := e.f
		e.d.tool = func(c context.Context, dir string, env []string, step string, operands ...string) *exec.Cmd {
			cmd := f.tool(c, dir, env, step, operands...)
			cancel()

			return cmd
		}
		require.ErrorIs(t, runLock(cctx, []string{"-in", e.in, "-out", e.out}, e.d), errInterrupted)
		got, err := os.ReadFile(e.out)
		require.NoError(t, err)
		assert.Equal(t, "# PRIOR\n", string(got))
	})
	t.Run("照合が通っても -out を書けなければ、既存の -out は元のバイトのまま", func(t *testing.T) {
		t.Parallel()
		testenv.RequireNonRoot(t, "特権実行では書けないディレクトリにも書けるため検証できない")
		e := setup(t, writeLockScript(fixtureBody), fixtureIn)
		outDir := filepath.Join(t.TempDir(), "o")
		require.NoError(t, os.Mkdir(outDir, 0o750))
		out := filepath.Join(outDir, "pylock.graphify.toml")
		require.NoError(t, os.WriteFile(out, []byte("# PRIOR\n"), 0o600))
		require.NoError(t, os.Chmod(outDir, 0o500))       //nolint:gosec // 書けないディレクトリにする
		t.Cleanup(func() { _ = os.Chmod(outDir, 0o700) }) //nolint:gosec // 片付けのため戻す
		err := runLock(ctx, []string{"-in", e.in, "-out", out}, e.d)
		require.ErrorIs(t, err, fs.ErrPermission)
		assert.Equal(t, []string{stepCompile}, e.f.called())
		got, rerr := os.ReadFile(out) //nolint:gosec // t.TempDir 配下
		require.NoError(t, rerr)
		assert.Equal(t, "# PRIOR\n", string(got))
		assertNoTempLeft(t, e.wd)
	})
	t.Run("uv が何も書かずに 0 で終われば -out を書き換えずに落ちる", func(t *testing.T) {
		t.Parallel()
		e := setup(t, "true", fixtureIn)
		err := runLock(ctx, []string{"-in", e.in, "-out", e.out}, e.d)
		require.ErrorIs(t, err, fs.ErrNotExist)
		assert.NoFileExists(t, e.out)
	})
	t.Run("uv を起動できなければ ErrTool で不成立（2）", func(t *testing.T) {
		t.Parallel()
		e := setup(t, "", fixtureIn)
		e.d.tool = tooltest.Missing
		err := runLock(ctx, []string{"-in", e.in, "-out", e.out}, e.d)
		require.ErrorIs(t, err, toolrun.ErrTool)
		assert.Equal(t, 2, exitCode(err))
	})
	t.Run("uv の途中で中断されたら中断として落ち、-out を書き換えない", func(t *testing.T) {
		t.Parallel()
		cctx, cancel := context.WithCancel(ctx)
		e := setup(t, writeLockScript(fixtureBody), fixtureIn)
		f := e.f
		e.d.tool = func(c context.Context, dir string, env []string, step string, operands ...string) *exec.Cmd {
			cmd := f.tool(c, dir, env, step, operands...)
			cancel()

			return cmd
		}
		require.ErrorIs(t, runLock(cctx, []string{"-in", e.in, "-out", e.out}, e.d), errInterrupted)
		assert.NoFileExists(t, e.out)
	})
	t.Run(".in に宣言が無ければ uv を起動しない", func(t *testing.T) {
		t.Parallel()
		e := setup(t, writeLockScript(fixtureBody), "# none\n")
		require.ErrorIs(t, runLock(ctx, []string{"-in", e.in, "-out", e.out}, e.d), errNoDirect)
		assert.Empty(t, e.f.called())
	})
	t.Run(".in を読めなければ落ちる", func(t *testing.T) {
		t.Parallel()
		e := setup(t, writeLockScript(fixtureBody), fixtureIn)
		err := runLock(ctx, []string{"-in", filepath.Join(t.TempDir(), "none"), "-out", e.out}, e.d)
		require.ErrorIs(t, err, fs.ErrNotExist)
		assert.Empty(t, e.f.called())
	})
	t.Run("mise.toml が python を宣言しなければ uv を起動しない", func(t *testing.T) {
		t.Parallel()
		e := setup(t, writeLockScript(fixtureBody), fixtureIn)
		noPython := miseDir(t, "")
		e.d.wd = func() (string, error) { return noPython, nil }
		require.ErrorIs(t, runLock(ctx, []string{"-in", e.in, "-out", e.out}, e.d), errMisePython)
		assert.Empty(t, e.f.called())
	})
	t.Run("既存の -out を読めなければ uv を起動しない", func(t *testing.T) {
		t.Parallel()
		e := setup(t, writeLockScript(fixtureBody), fixtureIn)
		require.NoError(t, os.Mkdir(e.out, 0o750))
		err := runLock(ctx, []string{"-in", e.in, "-out", e.out}, e.d)
		require.ErrorIs(t, err, syscall.EISDIR)
		assert.Empty(t, e.f.called())
	})
	t.Run("PEP 751 の名前でない -out は uv を起動せずに落ちる", func(t *testing.T) {
		t.Parallel()
		e := setup(t, writeLockScript(fixtureBody), fixtureIn)
		out := filepath.Join(e.wd, "graphify.pylock.toml")
		err := runLock(ctx, []string{"-in", e.in, "-out", out}, e.d)
		require.ErrorIs(t, err, errLockfileName)
		assert.Empty(t, e.f.called())
		assert.NoFileExists(t, out)
	})
	for name, args := range map[string][]string{
		"-in が無い":  {"-out", "o"},
		"-out が無い": {"-in", "i"},
		"余分な引数":    {"-in", "i", "-out", "o", "x"},
		"知らないフラグ":  {"-x", "-in", "i", "-out", "o"},
	} {
		t.Run(name+"なら usage で落ちる", func(t *testing.T) {
			t.Parallel()
			f := &fakeTools{}
			require.ErrorIs(t, runLock(ctx, args, testDeps(f, io.Discard)), errLockUsage)
			assert.Empty(t, f.called())
		})
	}
}

func mustGetwd(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	require.NoError(t, err)

	return wd
}

func Test_writeIn(t *testing.T) {
	t.Parallel()

	t.Run("dir の中に name を書く", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, writeIn(dir, "pylock.toml", []byte("x")))
		got, err := os.ReadFile(filepath.Join(dir, "pylock.toml")) //nolint:gosec // t.TempDir 配下
		require.NoError(t, err)
		assert.Equal(t, "x", string(got))
	})
	t.Run("dir の外を指す name は書かない", func(t *testing.T) {
		t.Parallel()
		parent := t.TempDir()
		dir := filepath.Join(parent, "d")
		require.NoError(t, os.Mkdir(dir, 0o750))
		require.Error(t, writeIn(dir, "../escaped", []byte("x")))
		assert.NoFileExists(t, filepath.Join(parent, "escaped"))
	})
	t.Run("dir が無ければ落ちる", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, writeIn(filepath.Join(t.TempDir(), "none"), "f", []byte("x")), fs.ErrNotExist)
	})
}
