package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeClock は、sleep のたびに now を進めます。onSleep があれば、進めた後に呼ぶ。
type fakeClock struct {
	t       time.Time
	slept   int
	onSleep func(n int)
}

func (c *fakeClock) now() time.Time { return c.t }

func (c *fakeClock) sleep(d time.Duration) {
	c.t = c.t.Add(d)
	c.slept++
	if c.onSleep != nil {
		c.onSleep(c.slept)
	}
}

// fakeBuild は、組み立ての段を script の sh に差し替え、受けた operand を記録します。
type fakeBuild struct {
	script   string
	calls    int
	operands []string
}

func (b *fakeBuild) tool(ctx context.Context, _ string, _ []string, step string, operands ...string) *exec.Cmd {
	if step != stepBuild {
		panic(step)
	}
	b.calls++
	b.operands = operands
	return exec.CommandContext(ctx, "sh", "-c", b.script)
}

// holdLock は、別に開いた fd で lock の錠を取り、外す関数を返します。flock は開いたファイルごとの錠なので、同じ
// プロセスの中でも run の側と競る。
func holdLock(t *testing.T, lock string) func() {
	t.Helper()
	f, err := os.OpenFile(lock, os.O_CREATE|os.O_RDWR, 0o600)
	require.NoError(t, err)
	require.NoError(t, syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB))
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}
}

// lockFree は、lock の錠をいま取れるか（誰も持っていないか）を返します。
func lockFree(t *testing.T, lock string) bool {
	t.Helper()
	f, err := os.OpenFile(lock, os.O_CREATE|os.O_RDWR, 0o600)
	require.NoError(t, err)
	defer func() { _ = f.Close() }()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return false
	}
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return true
}

func newDeps(b *fakeBuild, c *fakeClock, stderr *bytes.Buffer, execTool func(argv, env []string) error) deps {
	return deps{tool: b.tool, execTool: execTool, now: c.now, sleep: c.sleep, stderr: stderr}
}

func noExec(t *testing.T) func(argv, env []string) error {
	return func(argv, _ []string) error {
		t.Errorf("起動してはいけない: %v", argv)
		return nil
	}
}

func Test_run(t *testing.T) {
	t.Parallel()

	t.Run("錠を取って組み立て、錠を返してから service で道具を起動する", func(t *testing.T) {
		t.Parallel()
		lock := filepath.Join(t.TempDir(), "tmp", "compose-build.lock")
		b := &fakeBuild{script: "echo building"}
		var stderr bytes.Buffer
		var argv []string
		freeAtExec := false
		d := newDeps(b, &fakeClock{}, &stderr, func(a, _ []string) error {
			argv = a
			freeAtExec = lockFree(t, lock)
			return nil
		})

		code, err := run(context.Background(), []string{"-lock", lock, "go_tool_runner", "sh", "-c", "x y"}, d)

		require.NoError(t, err)
		assert.Equal(t, 0, code)
		assert.Equal(t, 1, b.calls)
		assert.Equal(t, []string{"go_tool_runner"}, b.operands)
		assert.Equal(t, []string{"docker", "compose", "run", "--rm", "-T", "go_tool_runner", "sh", "-c", "x y"}, argv)
		assert.True(t, freeAtExec, "起動の時点で錠を持ったままだと、起動した道具が終わるまで次の組み立てが待つ")
		assert.Empty(t, stderr.String(), "組み立てが通ったときは出力を見せない")
	})

	t.Run("組み立てが落ちれば、出力を見せて組み立ての終了コードで戻り、起動しない", func(t *testing.T) {
		t.Parallel()
		lock := filepath.Join(t.TempDir(), "compose-build.lock")
		b := &fakeBuild{script: "echo 'failed to solve: already exists' >&2; exit 17"}
		var stderr bytes.Buffer

		code, err := run(context.Background(), []string{"-lock", lock, "go_tool_runner", "true"}, newDeps(b, &fakeClock{}, &stderr, noExec(t)))

		require.NoError(t, err)
		assert.Equal(t, 17, code)
		assert.Contains(t, stderr.String(), "failed to solve: already exists")
		assert.True(t, lockFree(t, lock), "落ちた後も錠を返す")
	})

	t.Run("組み立ての道具を起動できなければ 2 で戻り、起動しない", func(t *testing.T) {
		t.Parallel()
		lock := filepath.Join(t.TempDir(), "compose-build.lock")
		d := newDeps(&fakeBuild{}, &fakeClock{}, &bytes.Buffer{}, noExec(t))
		d.tool = func(ctx context.Context, _ string, _ []string, _ string, _ ...string) *exec.Cmd {
			return exec.CommandContext(ctx, filepath.Join(t.TempDir(), "no-such-tool"))
		}

		code, err := run(context.Background(), []string{"-lock", lock, "go_tool_runner"}, d)

		require.Error(t, err)
		assert.Equal(t, 2, code)
	})

	for name, args := range map[string][]string{
		"-lock が無い":    {"go_tool_runner"},
		"-lock が相対パス":  {"-lock", "tmp/compose-build.lock", "go_tool_runner"},
		"service が無い":  {"-lock", "/abs/compose-build.lock"},
		"知らないフラグを渡された": {"-x", "go_tool_runner"},
	} {
		t.Run(name+"なら、組み立てずに使い方の誤りで戻る", func(t *testing.T) {
			t.Parallel()
			b := &fakeBuild{script: "true"}

			code, err := run(context.Background(), args, newDeps(b, &fakeClock{}, &bytes.Buffer{}, noExec(t)))

			require.ErrorIs(t, err, errUsage)
			assert.Equal(t, 2, code)
			assert.Zero(t, b.calls)
		})
	}
}

func Test_acquireLock(t *testing.T) {
	t.Parallel()

	t.Run("錠を持つ相手が上限まで返さなければ、固定の文で戻り、組み立てを始めない", func(t *testing.T) {
		t.Parallel()
		lock := filepath.Join(t.TempDir(), "compose-build.lock")
		defer holdLock(t, lock)()
		b := &fakeBuild{script: "true"}
		c := &fakeClock{t: time.Unix(0, 0)}

		code, err := run(context.Background(), []string{"-lock", lock, "go_tool_runner"}, newDeps(b, c, &bytes.Buffer{}, noExec(t)))

		require.ErrorIs(t, err, errLockBusy)
		assert.Equal(t, 2, code)
		assert.Zero(t, b.calls)
		assert.Equal(t, "イメージの組み立ての錠を30分待っても取れません。同じ worktree で docker compose build が動いたままでないか確かめてください", errLockBusy.Error())
		assert.Contains(t, errLockBusy.Error(), fmt.Sprintf("%d分", int(lockWait.Minutes())), "文の待ち時間が lockWait とずれている")
		assert.Equal(t, int(lockWait/lockPoll), c.slept, "上限までだけ待つ")
	})

	t.Run("相手が待ちの間に錠を返せば、取って組み立てる", func(t *testing.T) {
		t.Parallel()
		lock := filepath.Join(t.TempDir(), "compose-build.lock")
		release := holdLock(t, lock)
		b := &fakeBuild{script: "true"}
		c := &fakeClock{onSleep: func(n int) {
			if n == 3 {
				release()
			}
		}}
		executed := false

		code, err := run(context.Background(), []string{"-lock", lock, "go_tool_runner"}, newDeps(b, c, &bytes.Buffer{}, func(_, _ []string) error {
			executed = true
			return nil
		}))

		require.NoError(t, err)
		assert.Equal(t, 0, code)
		assert.Equal(t, 1, b.calls)
		assert.Equal(t, 3, c.slept)
		assert.True(t, executed)
	})

	t.Run("待ちの間にシグナルを受ければ、中断で戻る", func(t *testing.T) {
		t.Parallel()
		lock := filepath.Join(t.TempDir(), "compose-build.lock")
		defer holdLock(t, lock)()
		ctx, cancel := context.WithCancel(context.Background())
		b := &fakeBuild{script: "true"}
		c := &fakeClock{onSleep: func(int) { cancel() }}

		_, err := run(ctx, []string{"-lock", lock, "go_tool_runner"}, newDeps(b, c, &bytes.Buffer{}, noExec(t)))

		require.ErrorIs(t, err, errInterrupted)
		assert.Zero(t, b.calls)
	})
}
