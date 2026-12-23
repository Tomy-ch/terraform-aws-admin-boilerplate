package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"terraform-aws-boilerplate/scripts/lib/toolrun"
	"terraform-aws-boilerplate/scripts/lib/xerrors"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// asPythonTools が立っていると、テストのバイナリは python-tools として振る舞う。uv とインタプリタだけを fakeUv の
// 台本に差し替え、排他・同期の判定・syscall.Exec は本物を通す（execProcess の確認に使う）。
const asPythonTools = "PYTHON_TOOLS_TEST_AS_MAIN"

// fakeUv は、段ごとに uv とインタプリタの振る舞いを真似る台本です。$0 は段、$1 以降は operand。
//   - py-version は宣言どおりの版を出す
//   - venv は venv/bin/python を置く
//   - sync は venv/bin に、引数と X_TEST と stdin と pid を出す道具 graphify を置く
const fakeUv = `case "$0" in
py-version) echo 3.14.10 ;;
venv) mkdir -p "$2/bin" && : > "$2/bin/python" ;;
sync) bin=$(dirname "$1")
	printf '#!/bin/sh\nread -r in || in=\necho launched "$@" "x=$X_TEST" "in=$in" "pid=$$"\nexit "${X_EXIT:-0}"\n' > "$bin/graphify"
	chmod +x "$bin/graphify" ;;
*) exit 99 ;;
esac
`

func TestMain(m *testing.M) {
	if os.Getenv(asPythonTools) != "" {
		d := deps{
			tool: func(ctx context.Context, dir string, env []string, step string, operands ...string) *exec.Cmd {
				cmd := exec.CommandContext(ctx, "sh", append([]string{"-c", fakeUv, step}, operands...)...)
				cmd.Dir, cmd.Env = dir, env

				return cmd
			},
			execTool: execProcess,
			lookPath: func(string) (string, error) { return "/fake/python3.14", nil },
			wd:       os.Getwd,
			now:      func() time.Time { return fixedNow },
			sleep:    time.Sleep,
			stderr:   os.Stderr,
		}
		if err := run(context.Background(), os.Args[1:], d); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

var fixedNow = time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)

type toolCall struct {
	step     string
	operands []string
	env      []string
}

// fakeTools は、段ごとのシェルの台本で外部コマンドを差し替え、起動した段と operand と環境を記録します。
// 台本は operand を $1 以降で受ける。台本の無い段は exit 99 で落ちる（台本の付け忘れを成功として通さない）。
type fakeTools struct {
	mu      sync.Mutex
	scripts map[string]string
	calls   []toolCall
}

func (f *fakeTools) tool(ctx context.Context, dir string, env []string, step string, operands ...string) *exec.Cmd {
	f.mu.Lock()
	f.calls = append(f.calls, toolCall{step: step, operands: operands, env: env})
	script, ok := f.scripts[step]
	f.mu.Unlock()
	if !ok {
		script = "exit 99"
	}
	cmd := exec.CommandContext(ctx, "sh", append([]string{"-c", script, step}, operands...)...)
	cmd.Dir = dir
	if env != nil {
		cmd.Env = env
	}
	// 呼び出し側が stdin を外さなければ、台本はこれを読める。
	cmd.Stdin = strings.NewReader("payload\n")

	return cmd
}

func (f *fakeTools) called() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	steps := make([]string, 0, len(f.calls))
	for _, c := range f.calls {
		steps = append(steps, c.step)
	}

	return steps
}

func (f *fakeTools) call(t *testing.T, step string) toolCall {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if c.step == step {
			return c
		}
	}
	t.Fatalf("段 %s は起動されていません", step)

	return toolCall{}
}

// testDeps の execTool・lookPath・wd は呼ばれると panic する。必要なテストだけが差し替える。
func testDeps(f *fakeTools, stderr io.Writer) deps {
	return deps{
		tool: f.tool,
		execTool: func(string, []string, []string) error {
			panic("execTool は呼ばれない想定")
		},
		lookPath: func(string) (string, error) { panic("lookPath は呼ばれない想定") },
		wd:       func() (string, error) { panic("wd は呼ばれない想定") },
		now:      func() time.Time { return fixedNow },
		sleep:    func(time.Duration) {},
		stderr:   stderr,
	}
}

// miseDir は、python の版 python を宣言する mise.toml を置いた一時ディレクトリを返します。空なら python を宣言しない。
func miseDir(t *testing.T, python string) string {
	t.Helper()
	dir := t.TempDir()
	body := "[tools]\nterraform = \"1.15.0\"\n"
	if python != "" {
		body += "python = \"" + python + "\"\n"
	}
	require.NoError(t, os.WriteFile(filepath.Join(dir, "mise.toml"), []byte(body), 0o600))

	return dir
}

func Test_run(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	t.Run("サブコマンドが無ければ usage で落ちる", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, run(ctx, nil, testDeps(&fakeTools{}, io.Discard)), errUsage)
	})
	t.Run("知らないサブコマンドは usage で落ちる", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, run(ctx, []string{"sync"}, testDeps(&fakeTools{}, io.Discard)), errUsage)
	})
	t.Run("lock へ渡る", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, run(ctx, []string{"lock"}, testDeps(&fakeTools{}, io.Discard)), errLockUsage)
	})
	t.Run("lock-check へ渡る", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, run(ctx, []string{"lock-check"}, testDeps(&fakeTools{}, io.Discard)), errLockCheckUsage)
	})
	t.Run("exec へ渡る", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, run(ctx, []string{"exec"}, testDeps(&fakeTools{}, io.Discard)), errExecUsage)
	})
}

func Test_exitCode(t *testing.T) {
	t.Parallel()

	t.Run("中断は 130 で終わる", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, 130, exitCode(xerrors.Wrap(errInterrupted, "x")))
	})
	for name, c := range map[string]struct {
		err  error
		want int
	}{
		"name か version の欠けは 1":   {errPackageField, 1},
		"wheel の無いパッケージは 1":       {errNoWheels, 1},
		"wheel 以外の配布物は 1":         {errNotWheel, 1},
		"ハッシュの欠けは 1":              {errNoHash, 1},
		"公開時刻の欠けは 1":              {errNoUploadTime, 1},
		"宣言とのずれは 1":               {errLockDrift, 1},
		"requirements の行のずれは 1":   {errRequirementsDrift, 1},
		"canary のケースと種類の不対応は 2":   {errCanaryCoverage, 2},
		"lockfile の名前の誤りは 2":      {errLockfileName, 2},
		"窓より新しい推移的な依存は 1":         {errTooNew, 1},
		"canary が期待の理由で落ちないのは 1":  {errCanaryMissed, 1},
		"集めた違反の中に検査の失敗があれば 1":     {xerrors.Join(errNoHash, errTooNew), 1},
		"解釈できない行は 2":              {errLockLine, 2},
		"パッケージが0件なのは 2":           {errNoPackages, 2},
		".in の宣言が0件なのは 2":         {errNoDirect, 2},
		"canary の写しを書き換えられないのは 2": {errCanaryShape, 2},
		"canary のケースが0件なのは 2":     {errCanaryNoCases, 2},
		"uv pip compile の失敗は 2":   {errCompile, 2},
		"同期の失敗は 2":                {errSync, 2},
		"インタプリタの版の不一致は 2":         {errPythonVersion, 2},
		"道具を起動できないのは 2":           {toolrun.ErrTool, 2},
		"使い方の誤りは 2":               {errUsage, 2},
		"成功は 0":                   {nil, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, exitCode(c.err))
		})
	}
}

func Test_command(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	for name, c := range map[string]struct {
		step     string
		operands []string
		want     []string
	}{
		"compile は利用者の設定を読まず、wheel だけ・全 platform・窓を掛け、直接の依存を窓から外し、.in を境の後ろに置く": {
			step:     stepCompile,
			operands: []string{"/r/g.in", "/t/pylock.toml", "3.14", "2026-12-16T00:00:00Z", "a=2026-12-23T00:00:00Z", "b=2026-12-23T00:00:00Z"},
			want: []string{"uv", "pip", "compile", "--no-config", "--format", "pylock.toml", "--universal", "--only-binary", ":all:", "--no-header",
				"--python-version", "3.14", "--exclude-newer", "2026-12-16T00:00:00Z",
				"--exclude-newer-package", "a=2026-12-23T00:00:00Z", "--exclude-newer-package", "b=2026-12-23T00:00:00Z",
				"-o", "/t/pylock.toml", "--", "/r/g.in"},
		},
		"compile は窓から外す名前が無くても組める": {
			step:     stepCompile,
			operands: []string{"/r/g.in", "/t/pylock.toml", "3.14", "C"},
			want: []string{"uv", "pip", "compile", "--no-config", "--format", "pylock.toml", "--universal", "--only-binary", ":all:", "--no-header",
				"--python-version", "3.14", "--exclude-newer", "C", "-o", "/t/pylock.toml", "--", "/r/g.in"},
		},
		"venv は利用者の設定を読まず、渡したインタプリタで作り直し、venv を境の後ろに置く": {
			step:     stepVenv,
			operands: []string{"/bin/python3.14", "/v"},
			want:     []string{"uv", "venv", "--no-config", "--clear", "--no-project", "--python", "/bin/python3.14", "--", "/v"},
		},
		"sync は利用者の設定を読まず、ハッシュと wheel を必須にし、lockfile を境の後ろに置く": {
			step:     stepSync,
			operands: []string{"/v/bin/python", "/t/pylock.toml"},
			want:     []string{"uv", "pip", "sync", "--no-config", "--require-hashes", "--only-binary", ":all:", "--python", "/v/bin/python", "--", "/t/pylock.toml"},
		},
		"py-version はインタプリタを隔離して起動する": {
			step:     stepPyVersion,
			operands: []string{"/bin/python3.14"},
			want:     []string{"/bin/python3.14", "-I", "-c", "import platform; print(platform.python_version())"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cmd := command(ctx, "/x/d", []string{"A=1"}, c.step, c.operands...)
			assert.Equal(t, c.want, cmd.Args)
			assert.Equal(t, "/x/d", cmd.Dir)
			assert.Equal(t, []string{"A=1"}, cmd.Env)
			assert.Equal(t, stopGrace, cmd.WaitDelay)
		})
	}
	for name, c := range map[string]struct {
		step     string
		operands []string
	}{
		"知らない段":                    {"unknown-step", nil},
		"compile の operand が足りない":  {stepCompile, []string{"a", "b", "c"}},
		"venv の operand が多い":       {stepVenv, []string{"a", "b", "c"}},
		"sync の operand が足りない":     {stepSync, []string{"a"}},
		"py-version の operand が無い": {stepPyVersion, nil},
	} {
		t.Run(name+"は別の道具へ落とさず panic する", func(t *testing.T) {
			t.Parallel()
			assert.Panics(t, func() { command(ctx, "", nil, c.step, c.operands...) })
		})
	}
}

func Test_uvEnv(t *testing.T) {
	t.Parallel()

	t.Run("環境を引き継ぎ、uv に Python を取らせない設定を最後に足す", func(t *testing.T) {
		t.Parallel()
		env := uvEnv()
		require.NotEmpty(t, env)
		assert.Equal(t, "UV_PYTHON_DOWNLOADS=never", env[len(env)-1])
		assert.Equal(t, os.Environ(), env[:len(env)-1])
	})
}

func Test_stopGently(t *testing.T) {
	t.Parallel()

	t.Run("中断で子へ SIGTERM を送り、子が片付けてから終わるのを待ち、待ちには上限を置く", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		out := filepath.Join(t.TempDir(), "out")
		cmd := exec.CommandContext(ctx, "sh", "-c", `trap 'echo term > "$0"; exit 0' TERM; echo ready; while :; do sleep 0.1; done`, out)
		stopGently(cmd)
		assert.Equal(t, stopGrace, cmd.WaitDelay)
		stdout, err := cmd.StdoutPipe()
		require.NoError(t, err)
		require.NoError(t, cmd.Start())
		buf := make([]byte, 6)
		_, err = io.ReadFull(stdout, buf)
		require.NoError(t, err)
		cancel()
		_ = cmd.Wait()
		got, err := os.ReadFile(out) //nolint:gosec // t.TempDir 配下
		require.NoError(t, err)
		assert.Equal(t, "term\n", string(got))
	})
}

func Test_execProcess(t *testing.T) {
	t.Parallel()

	t.Run("bin が無ければ置き換わらずにエラーを返す", func(t *testing.T) {
		t.Parallel()
		err := execProcess(filepath.Join(t.TempDir(), "none"), []string{"none"}, os.Environ())
		require.ErrorIs(t, err, syscall.ENOENT)
	})
	t.Run("同期の後に venv の道具へ置き換わり、引数と環境と stdin がそのまま届く", func(t *testing.T) {
		t.Parallel()
		wd := miseDir(t, "3.14.10")
		lockfile := filepath.Join(t.TempDir(), "pylock.graphify.toml")
		require.NoError(t, os.WriteFile(lockfile, []byte(fixtureLock), 0o600))
		self, err := os.Executable()
		require.NoError(t, err)
		venv := filepath.Join(t.TempDir(), "venv")
		in := filepath.Join(t.TempDir(), "graphify.in")
		require.NoError(t, os.WriteFile(in, []byte(fixtureIn), 0o600))
		cmd := exec.CommandContext(t.Context(), self, "exec", "-in", in, "-lockfile", lockfile, "-venv", venv,
			"-lock", filepath.Join(t.TempDir(), "l"), "graphify", "--x", "a b")
		cmd.Dir = wd
		cmd.Env = append(os.Environ(), asPythonTools+"=1", "X_TEST=v", "X_EXIT=7")
		cmd.Stdin = strings.NewReader("payload\n")
		var out bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &out
		err = cmd.Run()
		// 道具の終了コードがそのまま返り、stdin が道具へ届き、道具の pid が起動した process の pid と同じ（置き換わった）。
		var exitErr *exec.ExitError
		require.ErrorAs(t, err, &exitErr, out.String())
		assert.Equal(t, 7, exitErr.ExitCode())
		assert.Equal(t, fmt.Sprintf("launched --x a b x=v in=payload pid=%d\n", cmd.Process.Pid), out.String())
	})
}
