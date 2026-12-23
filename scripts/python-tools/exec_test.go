package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"terraform-aws-boilerplate/scripts/lib/testenv"
	"terraform-aws-boilerplate/scripts/lib/toolrun"
	"terraform-aws-boilerplate/scripts/lib/toolrun/tooltest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	// pyVersionScript は、venv の python なら VENV_PY（無ければ 3.14.10）を、それ以外（PATH のインタプリタ）なら 3.14.10 を出す。
	pyVersionScript = `case "$1" in */venv/bin/python) echo "${VENV_PY:-3.14.10}" ;; *) echo 3.14.10 ;; esac`
	venvScript      = `mkdir -p "$2/bin" && : > "$2/bin/python"`
	// syncScript は、lockfile を読めることを確かめ、渡された lockfile を venv/bin/synced-lock へ控えてから venv/bin に道具を置く。
	syncScript = `grep -q 'lock-version' "$2" || exit 7
bin=$(dirname "$1") && cp "$2" "$bin/synced-lock" && printf '#!/bin/sh\n' > "$bin/graphify" && chmod +x "$bin/graphify" && echo synced`
)

type execEnv struct {
	d        deps
	f        *fakeTools
	stderr   *bytes.Buffer
	in       string
	lockfile string
	venv     string
	lock     string
	call     *execCall
}

type execCall struct {
	bin        string
	argv       []string
	env        []string
	lockExists bool
}

// execSetup は、mise.toml・lockfile・venv の置き場と、段ごとの台本の偽の道具を用意します。lookPath は
// /fake/python3.14 を返し、引いた名前を lookups に控える。
func execSetup(t *testing.T, scripts map[string]string) (*execEnv, *[]string) {
	t.Helper()
	wd := miseDir(t, "3.14.10")
	in := filepath.Join(t.TempDir(), "graphify.in")
	require.NoError(t, os.WriteFile(in, []byte(fixtureIn), 0o600))
	lockfile := filepath.Join(t.TempDir(), "pylock.graphify.toml")
	require.NoError(t, os.WriteFile(lockfile, []byte(fixtureLock), 0o600))
	root := t.TempDir()
	e := &execEnv{
		f:        &fakeTools{scripts: scripts},
		stderr:   &bytes.Buffer{},
		in:       in,
		lockfile: lockfile,
		venv:     filepath.Join(root, "python-tools", "venv"),
		lock:     filepath.Join(root, "locks", "l"),
		call:     &execCall{},
	}
	e.d = testDeps(e.f, e.stderr)
	e.d.wd = func() (string, error) { return wd, nil }
	var lookups []string
	e.d.lookPath = func(file string) (string, error) {
		lookups = append(lookups, file)

		return "/fake/" + file, nil
	}
	e.d.execTool = func(bin string, argv, env []string) error {
		e.call.bin, e.call.argv, e.call.env = bin, argv, env
		_, err := os.Stat(e.lock)
		e.call.lockExists = err == nil

		return nil
	}

	return e, &lookups
}

func allScripts() map[string]string {
	return map[string]string{stepPyVersion: pyVersionScript, stepVenv: venvScript, stepSync: syncScript}
}

func Test_runExec(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	args := func(e *execEnv, rest ...string) []string {
		return append([]string{"-in", e.in, "-lockfile", e.lockfile, "-venv", e.venv, "-lock", e.lock}, rest...)
	}
	t.Run("venv を作って同期してから venv の道具を引数と環境ごと起動し、lock は起動の前に返す", func(t *testing.T) {
		t.Parallel()
		e, lookups := execSetup(t, allScripts())
		require.NoError(t, runExec(ctx, args(e, "graphify", "extract", "."), e.d))
		bin := filepath.Join(e.venv, "bin", "graphify")
		assert.Equal(t, bin, e.call.bin)
		assert.Equal(t, []string{bin, "extract", "."}, e.call.argv)
		assert.Equal(t, os.Environ(), e.call.env)
		assert.False(t, e.call.lockExists)
		assert.Equal(t, []string{"python3.14"}, *lookups)
		assert.Equal(t, []string{stepPyVersion, stepVenv, stepPyVersion, stepSync}, e.f.called())
		sync := e.f.call(t, stepSync)
		assert.Equal(t, filepath.Join(e.venv, "bin", "python"), sync.operands[0])
		assert.Equal(t, filepath.Base(e.lockfile), filepath.Base(sync.operands[1]))
		assert.Equal(t, filepath.Dir(e.venv), filepath.Dir(filepath.Dir(sync.operands[1])))
		assert.NoFileExists(t, sync.operands[1])
		assert.Equal(t, "UV_PYTHON_DOWNLOADS=never", sync.env[len(sync.env)-1])
		assert.Contains(t, e.stderr.String(), "synced")
	})
	t.Run("照合の後に lockfile が差し替わっても、照合した中身で同期する", func(t *testing.T) {
		t.Parallel()
		e, _ := execSetup(t, allScripts())
		f := e.f
		var once bool
		e.d.tool = func(c context.Context, dir string, env []string, step string, operands ...string) *exec.Cmd {
			// 照合は済み、排他を取った後の最初の段で、lockfile を壊れたものに差し替える。
			if !once {
				once = true
				require.NoError(t, os.WriteFile(e.lockfile, []byte("swapped = true\n"), 0o600))
			}

			return f.tool(c, dir, env, step, operands...)
		}
		require.NoError(t, runExec(ctx, args(e, "graphify"), e.d))
		got, err := os.ReadFile(filepath.Join(e.venv, "bin", "synced-lock")) //nolint:gosec // t.TempDir 配下
		require.NoError(t, err)
		assert.Equal(t, fixtureLock, string(got))
	})
	t.Run("同期が落ちたら道具を起動せず、uv の出力を stderr へ流し、lock を返す", func(t *testing.T) {
		t.Parallel()
		s := allScripts()
		s[stepSync] = "echo 'hash mismatch' >&2; exit 2"
		e, _ := execSetup(t, s)
		e.d.execTool = func(string, []string, []string) error { t.Fatal("起動された"); return nil }
		err := runExec(ctx, args(e, "graphify"), e.d)
		require.ErrorIs(t, err, errSync)
		assert.Equal(t, 2, exitCode(err))
		assert.Contains(t, e.stderr.String(), "hash mismatch")
		assert.NoDirExists(t, e.lock)
	})
	t.Run("同期の後に道具が無ければ PATH を引かずに落ちる", func(t *testing.T) {
		t.Parallel()
		s := allScripts()
		s[stepSync] = "true"
		e, lookups := execSetup(t, s)
		e.d.execTool = func(string, []string, []string) error { t.Fatal("起動された"); return nil }
		require.ErrorIs(t, runExec(ctx, args(e, "graphify"), e.d), errNoTool)
		assert.Equal(t, []string{"python3.14"}, *lookups)
	})
	t.Run("道具の名前がディレクトリなら落ちる", func(t *testing.T) {
		t.Parallel()
		s := allScripts()
		s[stepSync] = `mkdir -p "$(dirname "$1")/graphify"`
		e, _ := execSetup(t, s)
		require.ErrorIs(t, runExec(ctx, args(e, "graphify"), e.d), errNoTool)
	})
	t.Run("同期の間に中断されたら道具を起動しない", func(t *testing.T) {
		t.Parallel()
		cctx, cancel := context.WithCancel(ctx)
		e, _ := execSetup(t, allScripts())
		f := e.f
		e.d.tool = func(c context.Context, dir string, env []string, step string, operands ...string) *exec.Cmd {
			cmd := f.tool(c, dir, env, step, operands...)
			if step == stepSync {
				cancel()
			}

			return cmd
		}
		e.d.execTool = func(string, []string, []string) error { t.Fatal("起動された"); return nil }
		require.ErrorIs(t, runExec(cctx, args(e, "graphify"), e.d), errInterrupted)
	})
	for name, c := range map[string]struct {
		in, lock string
		want     error
	}{
		"lockfile に wheel 以外の配布物がある": {fixtureIn, strings.Replace(fixtureLock, "version = \"3.7\"\n", "version = \"3.7\"\n"+canarySdist+"\n", 1), errNotWheel},
		"直接の依存の版が .in とずれている":        {"graphifyy[terraform]==0.9.131\n", fixtureLock, errLockDrift},
		".in の extras だけが変わった":       {"graphifyy[sql,terraform]==0.9.130\n", fixtureLock, errRequirementsDrift},
		"推移的な依存が窓の内":                 {fixtureIn, strings.Replace(fixtureLock, "upload-time = 2026-09-21T16:45:14Z", "upload-time = 2026-12-20T00:00:00Z", 1), errTooNew},
		"lockfile を解釈できない":           {fixtureIn, fixtureLock + "unknown = 1\n", errLockLine},
		".in に宣言が無い":                 {"# none\n", fixtureLock, errNoDirect},
		"lockfile のパッケージが0件":         {fixtureIn, requirementsLine(fixtureRequirements) + "\nlock-version = \"1.0\"\npackages = []\n", errNoPackages},
		".in に解釈できない行がある":            {"graphifyy>=0.9\n", fixtureLock, errInLine},
		"wheel に sha256 が無い":         {fixtureIn, strings.Replace(fixtureLock, ", hashes = { sha256 = \""+hashB+"\" }", "", 1), errNoHash},
		"推移的な依存に wheel が無い":          {fixtureIn, strings.Replace(fixtureLock, "wheels = [{ url = \"https://files.pythonhosted.org/packages/bb/networkx-3.7-py3-none-any.whl\", upload-time = 2026-09-21T16:45:14Z, size = 20, hashes = { sha256 = \""+hashB+"\" } }]", "wheels = []", 1), errNoWheels},
		"推移的な依存の wheel に公開時刻が無い":     {fixtureIn, strings.Replace(fixtureLock, "upload-time = 2026-09-21T16:45:14Z, ", "", 1), errNoUploadTime},
		"推移的な依存に version が無い":        {fixtureIn, strings.Replace(fixtureLock, "version = \"3.7\"\n", "", 1), errPackageField},
	} {
		t.Run(name+"なら排他も同期も起動もせずに落ちる", func(t *testing.T) {
			t.Parallel()
			require.False(t, c.in == fixtureIn && c.lock == fixtureLock, "書き換えが当たっていない")
			e, lookups := execSetup(t, allScripts())
			require.NoError(t, os.WriteFile(e.in, []byte(c.in), 0o600))
			require.NoError(t, os.WriteFile(e.lockfile, []byte(c.lock), 0o600))
			e.d.execTool = func(string, []string, []string) error { t.Fatal("起動された"); return nil }
			require.ErrorIs(t, runExec(ctx, args(e, "graphify"), e.d), c.want)
			assert.Empty(t, e.f.called())
			assert.Empty(t, *lookups)
			assert.NoDirExists(t, filepath.Dir(e.lock))
		})
	}
	t.Run(".in を読めなければ同期せずに落ちる", func(t *testing.T) {
		t.Parallel()
		e, _ := execSetup(t, allScripts())
		e.in = filepath.Join(t.TempDir(), "none")
		require.ErrorIs(t, runExec(ctx, args(e, "graphify"), e.d), fs.ErrNotExist)
		assert.Empty(t, e.f.called())
	})
	t.Run("lockfile を読めなければ同期せずに落ちる", func(t *testing.T) {
		t.Parallel()
		e, _ := execSetup(t, allScripts())
		e.lockfile = filepath.Join(t.TempDir(), "pylock.toml")
		require.ErrorIs(t, runExec(ctx, args(e, "graphify"), e.d), fs.ErrNotExist)
		assert.Empty(t, e.f.called())
	})
	t.Run("同期が通り道具も在るが、起動の直前に中断を見たら起動せず lock を返す", func(t *testing.T) {
		t.Parallel()
		e, _ := execSetup(t, allScripts())
		f := e.f
		var staged string
		e.d.tool = func(c context.Context, dir string, env []string, step string, operands ...string) *exec.Cmd {
			if step == stepSync {
				staged = operands[1]
			}

			return f.tool(c, dir, env, step, operands...)
		}
		// 同期の写しが片付いた後（syncLocked が中断を見終えた後）に初めて中断を報告する ctx。
		cctx := withLateCancel(ctx, func() bool {
			if staged == "" {
				return false
			}
			_, err := os.Stat(filepath.Dir(staged))

			return os.IsNotExist(err)
		})
		calls := 0
		e.d.execTool = func(string, []string, []string) error { calls++; return nil }
		require.ErrorIs(t, runExec(cctx, args(e, "graphify"), e.d), errInterrupted)
		assert.Equal(t, 0, calls)
		assert.Equal(t, stepSync, e.f.called()[len(e.f.called())-1])
		assert.FileExists(t, filepath.Join(e.venv, "bin", "graphify"))
		assert.NoDirExists(t, e.lock)
	})
	t.Run("起動に失敗したらそのエラーを返す", func(t *testing.T) {
		t.Parallel()
		e, _ := execSetup(t, allScripts())
		sentinel := errors.New("exec failed")
		e.d.execTool = func(string, []string, []string) error { return sentinel }
		require.ErrorIs(t, runExec(ctx, args(e, "graphify"), e.d), sentinel)
	})
	for name, a := range map[string][]string{
		"-in が無い":         {"-lockfile", "/p", "-venv", "/v", "-lock", "/l", "t"},
		"-in が相対パス":       {"-in", "i", "-lockfile", "/p", "-venv", "/v", "-lock", "/l", "t"},
		"-lockfile が無い":   {"-in", "/i", "-venv", "/v", "-lock", "/l", "t"},
		"-lockfile が相対パス": {"-in", "/i", "-lockfile", "p", "-venv", "/v", "-lock", "/l", "t"},
		"-venv が無い":       {"-in", "/i", "-lockfile", "/p", "-lock", "/l", "t"},
		"-venv が相対パス":     {"-in", "/i", "-lockfile", "/p", "-venv", "v", "-lock", "/l", "t"},
		"-lock が無い":       {"-in", "/i", "-lockfile", "/p", "-venv", "/v", "t"},
		"-lock が相対パス":     {"-in", "/i", "-lockfile", "/p", "-venv", "/v", "-lock", "l", "t"},
		"道具の名前が無い":        {"-in", "/i", "-lockfile", "/p", "-venv", "/v", "-lock", "/l"},
		"知らないフラグ":         {"-x", "-in", "/i", "-lockfile", "/p", "-venv", "/v", "-lock", "/l", "t"},
	} {
		t.Run(name+"なら usage で落ちる", func(t *testing.T) {
			t.Parallel()
			f := &fakeTools{}
			require.ErrorIs(t, runExec(ctx, a, testDeps(f, io.Discard)), errExecUsage)
			assert.Empty(t, f.called())
		})
	}
	t.Run("PEP 751 の名前でない -lockfile は写さずに同期の前に落ちる", func(t *testing.T) {
		t.Parallel()
		f := &fakeTools{}
		err := runExec(ctx, []string{"-in", "/i", "-lockfile", "/r/graphify.pylock.toml", "-venv", "/v", "-lock", "/l", "graphify"}, testDeps(f, io.Discard))
		require.ErrorIs(t, err, errLockfileName)
		assert.Equal(t, 2, exitCode(err))
		assert.Empty(t, f.called())
	})
	for _, tool := range []string{"../x", "a/b", ".", "..", ""} {
		t.Run("道具の名前 "+tool+" は同期の前に落ちる", func(t *testing.T) {
			t.Parallel()
			f := &fakeTools{}
			require.ErrorIs(t, runExec(ctx, []string{"-in", "/i", "-lockfile", "/pylock.toml", "-venv", "/v", "-lock", "/l", "--", tool}, testDeps(f, io.Discard)), errToolName)
			assert.Empty(t, f.called())
		})
	}
}

func Test_syncLocked(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	withVenv := func(t *testing.T, e *execEnv) {
		t.Helper()
		require.NoError(t, os.MkdirAll(filepath.Join(e.venv, "bin"), 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(e.venv, "bin", "python"), nil, 0o600))
	}
	t.Run("宣言の版の venv が在れば作り直さずに同期し、uv の出力は stderr へ流し、stdin を渡さない", func(t *testing.T) {
		t.Parallel()
		s := allScripts()
		s[stepSync] = "echo out; echo err >&2; if read x; then echo got-$x; fi"
		e, lookups := execSetup(t, s)
		withVenv(t, e)
		require.NoError(t, syncLocked(ctx, "pylock.graphify.toml", []byte(fixtureLock), e.venv, e.lock, e.d))
		assert.Equal(t, []string{stepPyVersion, stepSync}, e.f.called())
		assert.Empty(t, *lookups)
		assert.Contains(t, e.stderr.String(), "out")
		assert.Contains(t, e.stderr.String(), "err")
		assert.NotContains(t, e.stderr.String(), "got-payload")
		assert.NoDirExists(t, e.lock)
	})
	t.Run("lock を取れなければ venv にも uv にも触れない", func(t *testing.T) {
		t.Parallel()
		e, _ := execSetup(t, allScripts())
		require.NoError(t, os.MkdirAll(e.lock, 0o750))
		require.ErrorIs(t, syncLocked(ctx, "pylock.graphify.toml", []byte(fixtureLock), e.venv, e.lock, e.d), errLockBusy)
		assert.Empty(t, e.f.called())
		assert.NoDirExists(t, e.venv)
	})
	t.Run("mise.toml が python を宣言しなければ lock を取らずに落ちる", func(t *testing.T) {
		t.Parallel()
		e, _ := execSetup(t, allScripts())
		noPython := miseDir(t, "")
		e.d.wd = func() (string, error) { return noPython, nil }
		require.ErrorIs(t, syncLocked(ctx, "pylock.graphify.toml", []byte(fixtureLock), e.venv, e.lock, e.d), errMisePython)
		assert.Empty(t, e.f.called())
		assert.NoDirExists(t, filepath.Dir(e.lock))
	})
	t.Run("渡した中身を venv の親の下の写しにして uv へ渡し、写しを消す", func(t *testing.T) {
		t.Parallel()
		e, _ := execSetup(t, allScripts())
		withVenv(t, e)
		require.NoError(t, syncLocked(ctx, "pylock.graphify.toml", []byte(fixtureLock), e.venv, e.lock, e.d))
		staged := e.f.call(t, stepSync).operands[1]
		assert.Equal(t, "pylock.graphify.toml", filepath.Base(staged))
		assert.Equal(t, filepath.Dir(e.venv), filepath.Dir(filepath.Dir(staged)))
		got, err := os.ReadFile(filepath.Join(e.venv, "bin", "synced-lock")) //nolint:gosec // t.TempDir 配下
		require.NoError(t, err)
		assert.Equal(t, fixtureLock, string(got))
		assert.NoDirExists(t, filepath.Dir(staged))
	})
	t.Run("同期が落ちても写しを消し、lock を返す", func(t *testing.T) {
		t.Parallel()
		s := allScripts()
		s[stepSync] = "exit 2"
		e, _ := execSetup(t, s)
		withVenv(t, e)
		err := syncLocked(ctx, "pylock.graphify.toml", []byte(fixtureLock), e.venv, e.lock, e.d)
		require.ErrorIs(t, err, errSync)
		assert.NoDirExists(t, filepath.Dir(e.f.call(t, stepSync).operands[1]))
		assert.NoDirExists(t, e.lock)
	})
	t.Run("venv を用意できなければ写しを作らない", func(t *testing.T) {
		t.Parallel()
		s := allScripts()
		s[stepVenv] = "exit 3"
		e, _ := execSetup(t, s)
		require.ErrorIs(t, syncLocked(ctx, "pylock.graphify.toml", []byte(fixtureLock), e.venv, e.lock, e.d), errVenv)
		left, err := filepath.Glob(filepath.Join(filepath.Dir(e.venv), "sync.*"))
		require.NoError(t, err)
		assert.Empty(t, left)
	})
	t.Run("同期の写しを作れなければ同期せず、lock を返す", func(t *testing.T) {
		t.Parallel()
		testenv.RequireNonRoot(t, "特権実行では書けないディレクトリにも書けるため検証できない")
		e, _ := execSetup(t, allScripts())
		withVenv(t, e)
		parent := filepath.Dir(e.venv)
		require.NoError(t, os.Chmod(parent, 0o500))       //nolint:gosec // 写しを作れないディレクトリにする
		t.Cleanup(func() { _ = os.Chmod(parent, 0o700) }) //nolint:gosec // 片付けのため戻す
		err := syncLocked(ctx, "pylock.graphify.toml", []byte(fixtureLock), e.venv, e.lock, e.d)
		require.ErrorIs(t, err, fs.ErrPermission)
		assert.Equal(t, []string{stepPyVersion}, e.f.called())
		assert.NoDirExists(t, e.lock)
	})
	t.Run("PATH のインタプリタの版を読めなければ venv を作らず、lock を返す", func(t *testing.T) {
		t.Parallel()
		e, _ := execSetup(t, allScripts())
		f := e.f
		e.d.tool = func(c context.Context, dir string, env []string, step string, operands ...string) *exec.Cmd {
			cmd := f.tool(c, dir, env, step, operands...)
			if step == stepPyVersion && operands[0] == "/fake/python3.14" {
				return tooltest.Missing(c, dir, env, step)
			}

			return cmd
		}
		err := syncLocked(ctx, "pylock.graphify.toml", []byte(fixtureLock), e.venv, e.lock, e.d)
		require.ErrorIs(t, err, toolrun.ErrTool)
		require.NotErrorIs(t, err, errPythonVersion)
		assert.Equal(t, []string{stepPyVersion}, e.f.called())
		assert.NoDirExists(t, e.venv)
		assert.NoDirExists(t, e.lock)
	})
	t.Run("作った venv の python の版を読めなければ同期しない", func(t *testing.T) {
		t.Parallel()
		e, _ := execSetup(t, allScripts())
		f := e.f
		venvPython := filepath.Join(e.venv, "bin", "python")
		e.d.tool = func(c context.Context, dir string, env []string, step string, operands ...string) *exec.Cmd {
			cmd := f.tool(c, dir, env, step, operands...)
			if step == stepPyVersion && operands[0] == venvPython {
				return tooltest.Missing(c, dir, env, step)
			}

			return cmd
		}
		err := syncLocked(ctx, "pylock.graphify.toml", []byte(fixtureLock), e.venv, e.lock, e.d)
		require.ErrorIs(t, err, toolrun.ErrTool)
		require.NotErrorIs(t, err, errPythonVersion)
		assert.Equal(t, []string{stepPyVersion, stepVenv, stepPyVersion}, e.f.called())
		assert.Equal(t, venvPython, e.f.calls[len(e.f.calls)-1].operands[0])
		assert.NoDirExists(t, e.lock)
	})
	t.Run("uv venv を起動できなければ ErrTool で、同期しない", func(t *testing.T) {
		t.Parallel()
		e, _ := execSetup(t, allScripts())
		f := e.f
		e.d.tool = func(c context.Context, dir string, env []string, step string, operands ...string) *exec.Cmd {
			cmd := f.tool(c, dir, env, step, operands...)
			if step == stepVenv {
				return tooltest.Missing(c, dir, env, step)
			}

			return cmd
		}
		err := syncLocked(ctx, "pylock.graphify.toml", []byte(fixtureLock), e.venv, e.lock, e.d)
		require.ErrorIs(t, err, toolrun.ErrTool)
		require.NotErrorIs(t, err, errInterrupted)
		assert.Equal(t, []string{stepPyVersion, stepVenv}, e.f.called())
		assert.NoDirExists(t, e.lock)
	})
	t.Run("uv venv の途中で中断されたら中断として落ち、同期しない", func(t *testing.T) {
		t.Parallel()
		cctx, cancel := context.WithCancel(ctx)
		e, _ := execSetup(t, allScripts())
		f := e.f
		e.d.tool = func(c context.Context, dir string, env []string, step string, operands ...string) *exec.Cmd {
			cmd := f.tool(c, dir, env, step, operands...)
			if step == stepVenv {
				cancel()
			}

			return cmd
		}
		err := syncLocked(cctx, "pylock.graphify.toml", []byte(fixtureLock), e.venv, e.lock, e.d)
		require.ErrorIs(t, err, errInterrupted)
		require.NotErrorIs(t, err, toolrun.ErrTool)
		assert.Equal(t, []string{stepPyVersion, stepVenv}, e.f.called())
		assert.NoDirExists(t, e.lock)
	})
	t.Run("uv を起動できなければ ErrTool で不成立（2）", func(t *testing.T) {
		t.Parallel()
		e, _ := execSetup(t, allScripts())
		withVenv(t, e)
		f := e.f
		e.d.tool = func(c context.Context, dir string, env []string, step string, operands ...string) *exec.Cmd {
			if step == stepSync {
				return tooltest.Missing(c, dir, env, step)
			}

			return f.tool(c, dir, env, step, operands...)
		}
		err := syncLocked(ctx, "pylock.graphify.toml", []byte(fixtureLock), e.venv, e.lock, e.d)
		require.ErrorIs(t, err, toolrun.ErrTool)
		assert.Equal(t, 2, exitCode(err))
	})
	t.Run("同期の途中で中断されたら uv を止め、lock を返して中断として落ちる", func(t *testing.T) {
		t.Parallel()
		cctx, cancel := context.WithCancel(ctx)
		s := allScripts()
		s[stepSync] = `touch "$(dirname "$1")/started"; exec sleep 30`
		e, _ := execSetup(t, s)
		withVenv(t, e)
		go func() {
			for {
				if _, err := os.Stat(filepath.Join(e.venv, "bin", "started")); err == nil {
					cancel()

					return
				}
				time.Sleep(10 * time.Millisecond)
			}
		}()
		start := time.Now()
		require.ErrorIs(t, syncLocked(cctx, "pylock.graphify.toml", []byte(fixtureLock), e.venv, e.lock, e.d), errInterrupted)
		assert.Less(t, time.Since(start), 10*time.Second)
		assert.NoDirExists(t, e.lock)
	})
}

func Test_ensureVenv(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	t.Run("venv の python が宣言の版なら PATH を引かず作り直さない", func(t *testing.T) {
		t.Parallel()
		e, lookups := execSetup(t, allScripts())
		require.NoError(t, os.MkdirAll(filepath.Join(e.venv, "bin"), 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(e.venv, "bin", "python"), nil, 0o600))
		require.NoError(t, ensureVenv(ctx, e.venv, "3.14.10", "3.14", e.d))
		assert.Equal(t, []string{stepPyVersion}, e.f.called())
		assert.Empty(t, *lookups)
	})
	t.Run("venv が無ければ PATH の python<major.minor> を確かめてから、その絶対パスで作る", func(t *testing.T) {
		t.Parallel()
		e, lookups := execSetup(t, allScripts())
		require.NoError(t, ensureVenv(ctx, e.venv, "3.14.10", "3.14", e.d))
		assert.Equal(t, []string{"python3.14"}, *lookups)
		assert.Equal(t, []string{stepPyVersion, stepVenv, stepPyVersion}, e.f.called())
		v := e.f.call(t, stepVenv)
		assert.Equal(t, []string{"/fake/python3.14", e.venv}, v.operands)
		assert.Equal(t, "UV_PYTHON_DOWNLOADS=never", v.env[len(v.env)-1])
		assert.Equal(t, []string{"/fake/python3.14"}, e.f.call(t, stepPyVersion).operands)
		assert.FileExists(t, filepath.Join(e.venv, "bin", "python"))
	})
	t.Run("venv の python の版が違えば作り直す", func(t *testing.T) {
		t.Parallel()
		s := allScripts()
		// 作り直した後は宣言の版を返す。
		s[stepPyVersion] = `if [ -e "$(dirname "$1")/recreated" ]; then echo 3.14.10; else ` + pyVersionScript + `; fi`
		s[stepVenv] = venvScript + ` && : > "$2/bin/recreated"`
		e, lookups := execSetup(t, s)
		require.NoError(t, os.MkdirAll(filepath.Join(e.venv, "bin"), 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(e.venv, "bin", "python"), nil, 0o600))
		e.d.tool = withEnv(e.f, "VENV_PY=3.14.9")
		require.NoError(t, ensureVenv(ctx, e.venv, "3.14.10", "3.14", e.d))
		assert.Equal(t, []string{"python3.14"}, *lookups)
		assert.Equal(t, []string{stepPyVersion, stepPyVersion, stepVenv, stepPyVersion}, e.f.called())
	})
	t.Run("PATH にインタプリタが無ければ venv を作らずに落ちる", func(t *testing.T) {
		t.Parallel()
		e, _ := execSetup(t, allScripts())
		e.d.lookPath = func(string) (string, error) { return "", exec.ErrNotFound }
		err := ensureVenv(ctx, e.venv, "3.14.10", "3.14", e.d)
		require.ErrorIs(t, err, errNoInterpreter)
		assert.Contains(t, err.Error(), "python3.14")
		assert.Empty(t, e.f.called())
	})
	t.Run("PATH のインタプリタの版が宣言と違えば venv を作らずに落ちる", func(t *testing.T) {
		t.Parallel()
		s := allScripts()
		s[stepPyVersion] = "echo 3.14.9"
		e, _ := execSetup(t, s)
		err := ensureVenv(ctx, e.venv, "3.14.10", "3.14", e.d)
		require.ErrorIs(t, err, errPythonVersion)
		assert.Contains(t, err.Error(), "/fake/python3.14 は 3.14.9、宣言は 3.14.10")
		assert.NotContains(t, e.f.called(), stepVenv)
	})
	t.Run("uv venv が落ちれば errVenv で不成立（2）", func(t *testing.T) {
		t.Parallel()
		s := allScripts()
		s[stepVenv] = "exit 3"
		e, _ := execSetup(t, s)
		err := ensureVenv(ctx, e.venv, "3.14.10", "3.14", e.d)
		require.ErrorIs(t, err, errVenv)
		assert.Contains(t, err.Error(), "exit status 3")
		assert.Equal(t, 2, exitCode(err))
	})
	t.Run("作った venv の python の版が宣言と違えば落ちる", func(t *testing.T) {
		t.Parallel()
		e, _ := execSetup(t, allScripts())
		e.d.tool = withEnv(e.f, "VENV_PY=3.14.9")
		err := ensureVenv(ctx, e.venv, "3.14.10", "3.14", e.d)
		require.ErrorIs(t, err, errPythonVersion)
		assert.Contains(t, err.Error(), "作った venv の python は 3.14.9")
	})
	t.Run("venv の親を作れなければ落ちる", func(t *testing.T) {
		t.Parallel()
		e, _ := execSetup(t, allScripts())
		file := filepath.Join(t.TempDir(), "f")
		require.NoError(t, os.WriteFile(file, nil, 0o600))
		err := ensureVenv(ctx, filepath.Join(file, "venv"), "3.14.10", "3.14", e.d)
		require.ErrorIs(t, err, syscall.ENOTDIR)
		assert.NotContains(t, e.f.called(), stepVenv)
	})
	t.Run("venv の python の版を確かめる途中で中断されたら中断として落ちる", func(t *testing.T) {
		t.Parallel()
		cctx, cancel := context.WithCancel(ctx)
		e, lookups := execSetup(t, allScripts())
		require.NoError(t, os.MkdirAll(filepath.Join(e.venv, "bin"), 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(e.venv, "bin", "python"), nil, 0o600))
		f := e.f
		e.d.tool = func(c context.Context, dir string, env []string, step string, operands ...string) *exec.Cmd {
			cmd := f.tool(c, dir, env, step, operands...)
			cancel()

			return cmd
		}
		require.ErrorIs(t, ensureVenv(cctx, e.venv, "3.14.10", "3.14", e.d), errInterrupted)
		assert.Empty(t, *lookups)
	})
}

// withEnv は、f の台本に環境変数 kv を足して起動する toolFunc を返します。
func withEnv(f *fakeTools, kv string) toolFunc {
	return func(c context.Context, dir string, env []string, step string, operands ...string) *exec.Cmd {
		cmd := f.tool(c, dir, env, step, operands...)
		if cmd.Env == nil {
			cmd.Env = os.Environ()
		}
		cmd.Env = append(cmd.Env, kv)

		return cmd
	}
}

func Test_pythonVersion(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	t.Run("インタプリタを operand で渡し、報告した版の前後の空白を落として返し、stdin を渡さない", func(t *testing.T) {
		t.Parallel()
		f := &fakeTools{scripts: map[string]string{stepPyVersion: `if read x; then echo got-$x; fi; printf '  3.14.10\n\n'`}}
		got, err := pythonVersion(ctx, "/x/python3.14", testDeps(f, io.Discard))
		require.NoError(t, err)
		assert.Equal(t, "3.14.10", got)
		assert.Equal(t, []string{"/x/python3.14"}, f.call(t, stepPyVersion).operands)
	})
	t.Run("インタプリタが非0で終われば出力を添えて落ちる", func(t *testing.T) {
		t.Parallel()
		f := &fakeTools{scripts: map[string]string{stepPyVersion: "echo broken >&2; exit 1"}}
		_, err := pythonVersion(ctx, "/x/python3.14", testDeps(f, io.Discard))
		require.ErrorIs(t, err, errPythonVersion)
		assert.Contains(t, err.Error(), "broken")
	})
	t.Run("インタプリタを起動できなければ ErrTool", func(t *testing.T) {
		t.Parallel()
		d := testDeps(&fakeTools{}, io.Discard)
		d.tool = tooltest.Missing
		_, err := pythonVersion(ctx, "/x/python3.14", d)
		require.ErrorIs(t, err, toolrun.ErrTool)
	})
	t.Run("途中で中断されたら中断として落ちる", func(t *testing.T) {
		t.Parallel()
		cctx, cancel := context.WithCancel(ctx)
		f := &fakeTools{scripts: map[string]string{stepPyVersion: "exec sleep 30"}}
		d := testDeps(f, io.Discard)
		d.tool = func(c context.Context, dir string, env []string, step string, operands ...string) *exec.Cmd {
			cmd := f.tool(c, dir, env, step, operands...)
			cancel()

			return cmd
		}
		_, err := pythonVersion(cctx, "/x/python3.14", d)
		require.ErrorIs(t, err, errInterrupted)
	})
}

func Test_acquireLock(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	t.Run("lock を作り、release で消す。release は2回呼んでよい", func(t *testing.T) {
		t.Parallel()
		lock := filepath.Join(t.TempDir(), "a", "b", "l")
		release, err := acquireLock(ctx, lock, testDeps(&fakeTools{}, io.Discard))
		require.NoError(t, err)
		assert.DirExists(t, lock)
		release()
		release()
		assert.NoDirExists(t, lock)
	})
	t.Run("errLockBusy の文言の2分と待ちの合計が合う", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, 2*time.Minute, lockPoll*lockTries)
	})
	t.Run("他が持つ lock は 599 回待ってから落ち、他の lock を消さない", func(t *testing.T) {
		t.Parallel()
		lock := filepath.Join(t.TempDir(), "l")
		require.NoError(t, os.Mkdir(lock, 0o750))
		d := testDeps(&fakeTools{}, io.Discard)
		var waits int
		d.sleep = func(p time.Duration) {
			assert.Equal(t, lockPoll, p)
			waits++
		}
		_, err := acquireLock(ctx, lock, d)
		require.ErrorIs(t, err, errLockBusy)
		assert.Equal(t, lockTries-1, waits)
		assert.DirExists(t, lock)
	})
	t.Run("最後の試行の前に他が lock を返せば取れる", func(t *testing.T) {
		t.Parallel()
		lock := filepath.Join(t.TempDir(), "l")
		require.NoError(t, os.Mkdir(lock, 0o750))
		d := testDeps(&fakeTools{}, io.Discard)
		var waits int
		d.sleep = func(time.Duration) {
			waits++
			if waits == lockTries-1 {
				require.NoError(t, os.Remove(lock))
			}
		}
		release, err := acquireLock(ctx, lock, d)
		require.NoError(t, err)
		assert.Equal(t, lockTries-1, waits)
		release()
		assert.NoDirExists(t, lock)
	})
	t.Run("待ちの間に中断されたら、他の lock を消さずに中断として落ちる", func(t *testing.T) {
		t.Parallel()
		lock := filepath.Join(t.TempDir(), "l")
		require.NoError(t, os.Mkdir(lock, 0o750))
		cctx, cancel := context.WithCancel(ctx)
		d := testDeps(&fakeTools{}, io.Discard)
		var waits int
		d.sleep = func(time.Duration) {
			waits++
			if waits == 3 {
				cancel()
			}
		}
		_, err := acquireLock(cctx, lock, d)
		require.ErrorIs(t, err, errInterrupted)
		assert.Equal(t, 3, waits)
		assert.DirExists(t, lock)
	})
	t.Run("lock の親を作れなければ落ちる", func(t *testing.T) {
		t.Parallel()
		file := filepath.Join(t.TempDir(), "f")
		require.NoError(t, os.WriteFile(file, nil, 0o600))
		_, err := acquireLock(ctx, filepath.Join(file, "l"), testDeps(&fakeTools{}, io.Discard))
		require.ErrorIs(t, err, syscall.ENOTDIR)
	})
	t.Run("lock の場所に作れない理由が在れば待たずに落ちる", func(t *testing.T) {
		t.Parallel()
		testenv.RequireNonRoot(t, "特権実行では書けないディレクトリにも書けるため検証できない")
		dir := t.TempDir()
		require.NoError(t, os.Chmod(dir, 0o500))       //nolint:gosec // 書けないディレクトリを作る
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) //nolint:gosec // 片付けのため戻す
		d := testDeps(&fakeTools{}, io.Discard)
		d.sleep = func(time.Duration) { t.Fatal("待った") }
		_, err := acquireLock(ctx, filepath.Join(dir, "l"), d)
		require.ErrorIs(t, err, fs.ErrPermission)
	})
}

func Test_stageLockfile(t *testing.T) {
	t.Parallel()

	t.Run("parent の下の一時ディレクトリへ name で書き、後片付けで消す", func(t *testing.T) {
		t.Parallel()
		parent := filepath.Join(t.TempDir(), "a", "b")
		staged, cleanup, err := stageLockfile([]byte(fixtureLock), "pylock.graphify.toml", parent)
		require.NoError(t, err)
		assert.Equal(t, "pylock.graphify.toml", filepath.Base(staged))
		assert.Equal(t, parent, filepath.Dir(filepath.Dir(staged)))
		got, err := os.ReadFile(staged) //nolint:gosec // t.TempDir 配下
		require.NoError(t, err)
		assert.Equal(t, fixtureLock, string(got))
		cleanup()
		assert.NoDirExists(t, filepath.Dir(staged))
		assert.DirExists(t, parent)
	})
	t.Run("一時ディレクトリの外を指す name なら書かずに一時ディレクトリを消す", func(t *testing.T) {
		t.Parallel()
		parent := t.TempDir()
		_, _, err := stageLockfile([]byte("x"), "../escaped", parent)
		require.Error(t, err)
		assert.NoFileExists(t, filepath.Join(parent, "escaped"))
		left, gerr := filepath.Glob(filepath.Join(parent, "sync.*"))
		require.NoError(t, gerr)
		assert.Empty(t, left)
	})
	t.Run("parent を作れなければ落ちる", func(t *testing.T) {
		t.Parallel()
		file := filepath.Join(t.TempDir(), "f")
		require.NoError(t, os.WriteFile(file, nil, 0o600))
		_, _, err := stageLockfile([]byte("x"), "pylock.toml", filepath.Join(file, "p"))
		require.ErrorIs(t, err, syscall.ENOTDIR)
	})
}

// lateCancelCtx は、canceled が真を返すようになってから Err で中断を報告する ctx です。Done は閉じない
// （起動中の子を止めない）ので、中断が初めて観測される箇所を選べる。
type lateCancelCtx struct {
	context.Context
	canceled func() bool
}

// withLateCancel は、parent を引き継ぎ、canceled が真を返すようになってから中断を報告する ctx を返します。
func withLateCancel(parent context.Context, canceled func() bool) context.Context {
	return &lateCancelCtx{Context: parent, canceled: canceled}
}

func (c *lateCancelCtx) Err() error {
	if c.canceled() {
		return context.Canceled
	}

	return nil
}
