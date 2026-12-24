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

	"terraform-aws-boilerplate/scripts/lib/xerrors"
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
// process の中でも run の側と競る。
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

// freeSoon は、lock の錠が2秒の間に取れるようになるかを返します。並行のテストの fork は、exec までの間、閉じた fd の
// open file description も持つので、閉じた直後の一瞬は錠が残りうる。
func freeSoon(t *testing.T, lock string) bool {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if lockFree(t, lock) {
			return true
		}
	}
	return lockFree(t, lock)
}

func newDeps(b *fakeBuild, c *fakeClock, stderr *bytes.Buffer, execTool func(argv, env []string) error) deps {
	return deps{
		tool:     b.tool,
		execTool: execTool,
		environ:  func() []string { return []string{"PATH=/bin", "GITHUB_TOKEN=t1", "GH_TOKEN=t2", "RUNNER_UID=501"} },
		now:      c.now,
		sleep:    c.sleep,
		stderr:   stderr,
	}
}

func noExec(t *testing.T) func(argv, env []string) error {
	return func(argv, _ []string) error {
		t.Errorf("起動してはいけない: %v", argv)
		return nil
	}
}

func Test_run(t *testing.T) {
	t.Parallel()

	t.Run("錠を取って組み立て、錠を返してから token を外した環境で service の道具を起動する", func(t *testing.T) {
		t.Parallel()
		lock := filepath.Join(t.TempDir(), "tmp", "compose-build.lock")
		b := &fakeBuild{script: "echo building"}
		var stderr bytes.Buffer
		var argv, env []string
		freeAtExec := false
		d := newDeps(b, &fakeClock{}, &stderr, func(a, e []string) error {
			argv, env = a, e
			freeAtExec = freeSoon(t, lock)
			return nil
		})

		code, err := run(context.Background(), []string{"-lock", lock, "go_tool_runner", "sh", "-c", "x y"}, d)

		require.NoError(t, err)
		assert.Equal(t, 0, code)
		assert.Equal(t, 1, b.calls)
		assert.Equal(t, []string{"go_tool_runner"}, b.operands)
		assert.Equal(t, []string{"docker", "compose", "run", "--rm", "-T", "go_tool_runner", "sh", "-c", "x y"}, argv)
		assert.Equal(t, []string{"PATH=/bin", "RUNNER_UID=501"}, env)
		assert.True(t, freeAtExec, "起動の時点で錠を持ったままだと、起動した道具が終わるまで次の組み立てが待つ")
		assert.Empty(t, stderr.String(), "組み立てが通ったときは出力を見せない")
	})

	t.Run("組み立てが落ちれば、組み立ての終了コードで戻り、起動しない", func(t *testing.T) {
		t.Parallel()
		lock := filepath.Join(t.TempDir(), "compose-build.lock")
		b := &fakeBuild{script: "exit 17"}

		code, err := run(context.Background(), []string{"-lock", lock, "go_tool_runner", "true"}, newDeps(b, &fakeClock{}, &bytes.Buffer{}, noExec(t)))

		require.NoError(t, err)
		assert.Equal(t, 17, code)
	})

	t.Run("組み立ての後、起動の直前に中断されていれば、起動せず中断で戻る", func(t *testing.T) {
		t.Parallel()
		lock := filepath.Join(t.TempDir(), "compose-build.lock")
		ctx, cancel := context.WithCancel(context.Background())
		d := newDeps(&fakeBuild{script: "true"}, &fakeClock{}, &bytes.Buffer{}, noExec(t))
		d.environ = func() []string {
			cancel()
			return nil
		}

		code, err := run(ctx, []string{"-lock", lock, "go_tool_runner"}, d)

		require.ErrorIs(t, err, errInterrupted)
		assert.Equal(t, interruptedExit, code)
	})

	t.Run("docker へ置き換えられなければ、道具を起動できないとして 2 で戻る", func(t *testing.T) {
		t.Parallel()
		lock := filepath.Join(t.TempDir(), "compose-build.lock")
		d := newDeps(&fakeBuild{script: "true"}, &fakeClock{}, &bytes.Buffer{}, func(_, _ []string) error {
			return xerrors.New("exec format error")
		})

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

func Test_runEnv(t *testing.T) {
	t.Parallel()

	got := runEnv([]string{"GITHUB_TOKEN=a", "PATH=/bin", "GH_TOKEN=b", "GITHUB_TOKEN_X=c", "X=GITHUB_TOKEN=d"})

	assert.Equal(t, []string{"PATH=/bin", "GITHUB_TOKEN_X=c", "X=GITHUB_TOKEN=d"}, got, "名前が一致する変数だけを外す")
}

func Test_buildLocked(t *testing.T) {
	t.Parallel()

	t.Run("組み立ての子は錠の fd を継ぐ", func(t *testing.T) {
		t.Parallel()
		lock := filepath.Join(t.TempDir(), "compose-build.lock")
		// 継がないと、この process だけが落ちたときに、子の組み立ての途中で錠が外れる。
		b := &fakeBuild{script: `[ -e /dev/fd/3 ] || { echo 'fd 3 がありません' >&2; exit 9; }`}
		var stderr bytes.Buffer

		code, err := buildLocked(context.Background(), lock, "go_tool_runner", newDeps(b, &fakeClock{}, &stderr, noExec(t)))

		require.NoError(t, err)
		assert.Equal(t, 0, code, stderr.String())
		assert.True(t, freeSoon(t, lock))
	})

	t.Run("組み立ての子が終わっても、fd を継いだ子孫が残る間は錠を手放さない", func(t *testing.T) {
		t.Parallel()
		lock := filepath.Join(t.TempDir(), "compose-build.lock")
		b := &fakeBuild{script: "sleep 1 >/dev/null 2>&1 &"}

		code, err := buildLocked(context.Background(), lock, "go_tool_runner", newDeps(b, &fakeClock{}, &bytes.Buffer{}, noExec(t)))

		require.NoError(t, err)
		assert.Equal(t, 0, code)
		assert.False(t, lockFree(t, lock), "子孫がまだ組み立てているのに、次の組み立てが錠を取れる")
		assert.Eventually(t, func() bool { return lockFree(t, lock) }, 5*time.Second, 50*time.Millisecond, "最後の子孫が閉じたら錠が外れる")
	})

	t.Run("組み立てが落ちれば、出力を見せて組み立ての終了コードで戻り、錠を返す", func(t *testing.T) {
		t.Parallel()
		lock := filepath.Join(t.TempDir(), "compose-build.lock")
		b := &fakeBuild{script: "echo 'failed to solve: already exists' >&2; exit 17"}
		var stderr bytes.Buffer

		code, err := buildLocked(context.Background(), lock, "go_tool_runner", newDeps(b, &fakeClock{}, &stderr, noExec(t)))

		require.NoError(t, err)
		assert.Equal(t, 17, code)
		assert.Contains(t, stderr.String(), "failed to solve: already exists")
		assert.True(t, freeSoon(t, lock))
	})

	t.Run("組み立ての道具を起動できなければ 2 で戻る", func(t *testing.T) {
		t.Parallel()
		lock := filepath.Join(t.TempDir(), "compose-build.lock")
		d := newDeps(&fakeBuild{}, &fakeClock{}, &bytes.Buffer{}, noExec(t))
		missing := filepath.Join(t.TempDir(), "no-such-tool")
		d.tool = func(ctx context.Context, _ string, _ []string, _ string, _ ...string) *exec.Cmd {
			return exec.CommandContext(ctx, missing)
		}

		code, err := buildLocked(context.Background(), lock, "go_tool_runner", d)

		require.Error(t, err)
		assert.Equal(t, 2, code)
	})

	t.Run("組み立ての途中で中断されれば、中断の終了コードで戻り、錠を返す", func(t *testing.T) {
		t.Parallel()
		lock := filepath.Join(t.TempDir(), "compose-build.lock")
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		b := &fakeBuild{script: "sleep 10"}

		code, err := buildLocked(ctx, lock, "go_tool_runner", newDeps(b, &fakeClock{}, &bytes.Buffer{}, noExec(t)))

		require.ErrorIs(t, err, errInterrupted)
		assert.Equal(t, interruptedExit, code)
		assert.True(t, freeSoon(t, lock))
	})

	t.Run("錠を待つ間に中断されても、同じ中断の終了コードで戻る", func(t *testing.T) {
		t.Parallel()
		lock := filepath.Join(t.TempDir(), "compose-build.lock")
		defer holdLock(t, lock)()
		ctx, cancel := context.WithCancel(context.Background())
		b := &fakeBuild{script: "true"}
		c := &fakeClock{onSleep: func(int) { cancel() }}

		code, err := buildLocked(ctx, lock, "go_tool_runner", newDeps(b, c, &bytes.Buffer{}, noExec(t)))

		require.ErrorIs(t, err, errInterrupted)
		assert.Equal(t, interruptedExit, code)
		assert.Zero(t, b.calls)
	})
}

func Test_acquireLock(t *testing.T) {
	t.Parallel()

	t.Run("錠を持つ相手が上限まで返さなければ、固定の文で戻る", func(t *testing.T) {
		t.Parallel()
		lock := filepath.Join(t.TempDir(), "compose-build.lock")
		defer holdLock(t, lock)()
		c := &fakeClock{t: time.Unix(0, 0)}

		f, err := acquireLock(context.Background(), lock, newDeps(&fakeBuild{}, c, &bytes.Buffer{}, noExec(t)))

		require.ErrorIs(t, err, errLockBusy)
		assert.Nil(t, f)
		assert.Equal(t, "イメージの組み立ての錠を30分待っても取れません。同じ worktree で docker compose build が動いたままでないか確かめてください", errLockBusy.Error())
		assert.Contains(t, errLockBusy.Error(), fmt.Sprintf("%d分", int(lockWait.Minutes())), "文の待ち時間が lockWait とずれている")
		assert.Equal(t, int(lockWait/lockPoll), c.slept, "上限までだけ待つ")
	})

	t.Run("上限に達した後は、相手が錠を返していても取りに行かない", func(t *testing.T) {
		t.Parallel()
		lock := filepath.Join(t.TempDir(), "compose-build.lock")
		release := holdLock(t, lock)
		c := &fakeClock{t: time.Unix(0, 0)}
		c.onSleep = func(n int) {
			if n == int(lockWait/lockPoll) {
				release()
			}
		}

		_, err := acquireLock(context.Background(), lock, newDeps(&fakeBuild{}, c, &bytes.Buffer{}, noExec(t)))

		require.ErrorIs(t, err, errLockBusy)
	})

	t.Run("最後の待ちは上限までで切る", func(t *testing.T) {
		t.Parallel()
		lock := filepath.Join(t.TempDir(), "compose-build.lock")
		defer holdLock(t, lock)()
		start := time.Unix(0, 0)
		c := &fakeClock{t: start}
		c.onSleep = func(n int) {
			if n == 1 {
				// 1回目の待ちの後に、残りが lockPoll に満たない所まで時計を進める。
				c.t = start.Add(lockWait - lockPoll/2)
			}
		}

		_, err := acquireLock(context.Background(), lock, newDeps(&fakeBuild{}, c, &bytes.Buffer{}, noExec(t)))

		require.ErrorIs(t, err, errLockBusy)
		assert.Equal(t, start.Add(lockWait), c.t, "上限を越えて眠らない")
	})

	t.Run("相手が待ちの間に錠を返せば、取る", func(t *testing.T) {
		t.Parallel()
		lock := filepath.Join(t.TempDir(), "compose-build.lock")
		release := holdLock(t, lock)
		c := &fakeClock{onSleep: func(n int) {
			if n == 3 {
				release()
			}
		}}

		f, err := acquireLock(context.Background(), lock, newDeps(&fakeBuild{}, c, &bytes.Buffer{}, noExec(t)))

		require.NoError(t, err)
		defer releaseLock(f)
		assert.Equal(t, 3, c.slept)
		assert.False(t, lockFree(t, lock))
	})

	t.Run("待ちの間にシグナルを受ければ、中断で戻る", func(t *testing.T) {
		t.Parallel()
		lock := filepath.Join(t.TempDir(), "compose-build.lock")
		defer holdLock(t, lock)()
		ctx, cancel := context.WithCancel(context.Background())
		c := &fakeClock{onSleep: func(int) { cancel() }}

		_, err := acquireLock(ctx, lock, newDeps(&fakeBuild{}, c, &bytes.Buffer{}, noExec(t)))

		require.ErrorIs(t, err, errInterrupted)
	})

	t.Run("錠の置き場を作れなければ、錠を取れないとして戻る", func(t *testing.T) {
		t.Parallel()
		file := filepath.Join(t.TempDir(), "file")
		require.NoError(t, os.WriteFile(file, nil, 0o600))

		_, err := acquireLock(context.Background(), filepath.Join(file, "compose-build.lock"), newDeps(&fakeBuild{}, &fakeClock{}, &bytes.Buffer{}, noExec(t)))

		require.ErrorIs(t, err, errLock)
	})
}

func Test_releaseLock(t *testing.T) {
	t.Parallel()

	lock := filepath.Join(t.TempDir(), "compose-build.lock")
	f, err := acquireLock(context.Background(), lock, newDeps(&fakeBuild{}, &fakeClock{}, &bytes.Buffer{}, noExec(t)))
	require.NoError(t, err)
	// 子孫へ継いだ fd の代わりに、同じ open file description を指す fd を複製して持つ。
	dup, err := syscall.Dup(int(f.Fd()))
	require.NoError(t, err)

	releaseLock(f)

	assert.False(t, lockFree(t, lock), "同じ錠を持つ fd が残る間に外れると、子孫の組み立ての途中で次の組み立てが始まる")
	require.NoError(t, syscall.Close(dup))
	assert.True(t, freeSoon(t, lock))
	assert.FileExists(t, lock, "ファイルを消すと、別の process が開いた新しいファイルの錠と並び立つ")
}

func Test_command(t *testing.T) {
	t.Parallel()

	t.Run("docker compose build を、service を境の後ろに置いて組む", func(t *testing.T) {
		t.Parallel()

		cmd := command(context.Background(), "", nil, stepBuild, "go_tool_runner")

		assert.Equal(t, []string{"docker", "compose", "build", "--progress=plain", "--", "go_tool_runner"}, cmd.Args)
		assert.Equal(t, stopGrace, cmd.WaitDelay)
	})

	t.Run("知らない段は panic する", func(t *testing.T) {
		t.Parallel()

		assert.Panics(t, func() { command(context.Background(), "", nil, "run") })
	})
}

func Test_command_sigterm(t *testing.T) { //nolint:paralleltest // PATH を差し替える
	dir := t.TempDir()
	ready, mark := filepath.Join(dir, "ready"), filepath.Join(dir, "mark")
	// SIGTERM を受けたら印を書いて終わる偽の docker。SIGKILL なら印は書かれない。
	fake := "#!/bin/sh\ntrap 'echo term > \"$MARK\"; exit 0' TERM\n: > \"$READY\"\nwhile :; do sleep 0.1; done\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "docker"), []byte(fake), 0o700)) //nolint:gosec // 実行する台本
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("READY", ready)
	t.Setenv("MARK", mark)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cmd := command(ctx, "", nil, stepBuild, "go_tool_runner")
	require.NoError(t, cmd.Start())
	require.Eventually(t, func() bool { _, err := os.Stat(ready); return err == nil }, 5*time.Second, 20*time.Millisecond)
	cancel()
	_ = cmd.Wait()

	body, err := os.ReadFile(mark)
	require.NoError(t, err, "中断で SIGTERM が届いていない")
	assert.Equal(t, "term\n", string(body))
}

func Test_execDocker(t *testing.T) { //nolint:paralleltest // PATH を差し替える
	t.Setenv("PATH", t.TempDir())

	err := execDocker([]string{"docker", "compose", "run"}, nil)

	require.ErrorIs(t, err, exec.ErrNotFound, "PATH に docker が無ければ、置き換えずに戻る")
}
