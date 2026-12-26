package main

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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

// lingerTurns は、linger の子孫が待つ回数の上限です（1回は 0.02 秒以上）。freeSoon の2秒より十分に長く置く。
const lingerTurns = 3000

// linger は、段が終わった後も錠の fd を持って残る子孫です。script はそれを起こす sh の台本で、子孫は end が在るか、
// 一時ディレクトリが消えるか、上限の回数を待ち切れば抜ける。待ち切ったときは expired を残す。
type linger struct {
	script, end, expired string
}

func newLinger(t *testing.T, turns int) linger {
	t.Helper()
	dir := t.TempDir()
	l := linger{end: filepath.Join(dir, "end"), expired: filepath.Join(dir, "expired")}
	t.Cleanup(func() { _ = os.WriteFile(l.end, nil, 0o600) }) // 途中で落ちても、待つ子孫を残さない
	l.script = fmt.Sprintf("(i=0; while [ -d '%s' ] && [ ! -e '%s' ]; do "+
		"[ \"$i\" -lt %d ] || { : > '%s'; exit 1; }; i=$((i+1)); sleep 0.02; done) >/dev/null 2>&1 &", dir, l.end, turns, l.expired)

	return l
}

// release は、子孫を終わらせ、lock の錠が取れるようになることと、子孫が待ちの上限で抜けたのではないことを確かめます。
// 上限の印は錠が外れた後に見る。先に見ると、見た直後に上限に達した子孫を見落とす。
func (l linger) release(t *testing.T, lock string) {
	t.Helper()
	require.NoError(t, os.WriteFile(l.end, nil, 0o600))
	require.Eventually(t, func() bool { return lockFree(t, lock) }, 10*time.Second, 20*time.Millisecond)
	assert.NoFileExists(t, l.expired, "子孫が、終わらせる前に待ちの上限に達した")
}

func Test_linger(t *testing.T) {
	t.Parallel()

	t.Run("終わらせなくても、上限の回数を待ち切れば印を残して抜ける", func(t *testing.T) {
		t.Parallel()
		l := newLinger(t, 1)

		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		require.NoError(t, exec.CommandContext(ctx, "sh", "-c", l.script+" wait").Run())

		assert.FileExists(t, l.expired)
		assert.NoFileExists(t, l.end)
	})
}

// fakeDocker は、起動した段と operand を記録します。images はイメージの名前から label のハッシュへの写しで、既定の
// 組み立てでは lose が偽なら登録し、appear が真なら台本の終わり方によらず登録する。
type fakeDocker struct {
	images map[string]string
	// platform・inspect・build・remove は、段の代わりに走らせる sh の台本です。空なら実物と同じ形で答える。
	platform, inspect, build, remove string
	// broken は、起動できない段です。
	broken string
	lose   bool
	appear bool
	steps  []string
	args   []string
	envs   map[string][]string
	onStep func(step string)
}

func (f *fakeDocker) tool(ctx context.Context, _ string, env []string, step string, operands ...string) *exec.Cmd {
	f.steps = append(f.steps, step)
	if f.envs == nil {
		f.envs = map[string][]string{}
	}
	f.envs[step] = append(f.envs[step], env...)
	if f.onStep != nil {
		f.onStep(step)
	}
	sh := func(script string, args ...string) *exec.Cmd {
		return exec.CommandContext(ctx, "sh", append([]string{"-c", script, "sh"}, args...)...)
	}
	if step == f.broken {
		return exec.CommandContext(ctx, "/no-such-docker")
	}
	switch step {
	case stepPlatform:
		return sh(cmp.Or(f.platform, "echo linux/arm64"))
	case stepInspect:
		key, ok := f.images[operands[0]]
		if !ok {
			return sh(cmp.Or(f.inspect, `echo "Error response from daemon: No such image: $1" >&2; exit 1`), operands[0])
		}
		return sh(cmp.Or(f.inspect, `printf 'linux/arm64 {"tool-image.key":"%s"}\n' "$1"`), key)
	case stepBuild:
		f.args = operands
		if (f.build == "" && !f.lose) || f.appear {
			f.images[option(operands, "--tag=")] = option(operands, "--label="+keyLabel+"=")
		}
		return sh("cat >/dev/null; " + cmp.Or(f.build, "true"))
	case stepRemove:
		f.args = append(f.args, operands...)
		return sh(cmp.Or(f.remove, "true"))
	}
	panic(step)
}

// option は、operands の中の prefix で始まる引数の残りを返します。無ければ空です。
func option(operands []string, prefix string) string {
	for _, a := range operands {
		if v, ok := strings.CutPrefix(a, prefix); ok {
			return v
		}
	}
	return ""
}

func (f *fakeDocker) count(step string) int {
	n := 0
	for _, s := range f.steps {
		if s == step {
			n++
		}
	}
	return n
}

const (
	testDockerfile = "FROM alpine:3@sha256:0 AS builder\nCOPY tools/a.txt b.txt ./\nRUN --mount=type=secret,id=github_token true\n" +
		"FROM alpine:3@sha256:0 AS go_tools\nCOPY --from=builder /out/ /usr/local/bin/\n"
	testCompose = "services:\n  go_tool_runner:\n    pull_policy: build\n    build:\n      context: ./tmp/run-via-make\n" +
		"      dockerfile: docker/Dockerfile\n      target: go_tools\n      secrets: [github_token]\n" +
		"  node_tool_runner:\n    pull_policy: build\n    build:\n      context: ./tmp/run-via-make\n" +
		"      dockerfile: docker/Dockerfile\n      target: builder\n" +
		"secrets:\n  github_token:\n    environment: GITHUB_TOKEN\n"
)

func write(t *testing.T, root, name, body string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(name))
	require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o700))
	require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
}

// newDeps は、組める木と空の置き場を持つ deps を返します。起動は失敗として扱う。
func newDeps(t *testing.T, f *fakeDocker, c *fakeClock) deps {
	t.Helper()
	root, cache := t.TempDir(), t.TempDir()
	write(t, root, composeFile, testCompose)
	write(t, root, "docker/Dockerfile", testDockerfile)
	write(t, root, "tools/a.txt", "a")
	write(t, root, "b.txt", "b")
	if f.images == nil {
		f.images = map[string]string{}
	}
	return deps{
		root: root,
		tool: f.tool,
		execTool: func(argv, _ []string) error {
			t.Errorf("起動してはいけない: %v", argv)
			return nil
		},
		environ:  func() []string { return []string{"PATH=/bin", "GITHUB_TOKEN=t1", "GH_TOKEN=t2", "RUNNER_UID=501"} },
		cacheDir: func() (string, error) { return cache, nil },
		now:      c.now,
		sleep:    c.sleep,
		stdout:   &bytes.Buffer{},
		stderr:   &bytes.Buffer{},
	}
}

func Test_runEnv(t *testing.T) {
	t.Parallel()

	got := runEnv([]string{"GITHUB_TOKEN=a", "PATH=/bin", "GH_TOKEN=b", "GITHUB_TOKEN_X=c", "X=GITHUB_TOKEN=d"})

	assert.Equal(t, []string{"PATH=/bin", "GITHUB_TOKEN_X=c", "X=GITHUB_TOKEN=d"}, got, "名前が一致する変数だけを外す")
}

func Test_acquireLock(t *testing.T) {
	t.Parallel()

	t.Run("錠を持つ相手が上限まで返さなければ、固定の文で戻る", func(t *testing.T) {
		t.Parallel()
		lock := filepath.Join(t.TempDir(), "compose-build.lock")
		defer holdLock(t, lock)()
		c := &fakeClock{t: time.Unix(0, 0)}

		f, err := acquireLock(context.Background(), lock, syscall.LOCK_EX, newDeps(t, &fakeDocker{}, c))

		require.ErrorIs(t, err, errLockBusy)
		assert.Nil(t, f)
		assert.Equal(t, "イメージの錠を30分待っても取れません。同じイメージの docker build が動いたままでないか確かめてください", errLockBusy.Error())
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

		_, err := acquireLock(context.Background(), lock, syscall.LOCK_EX, newDeps(t, &fakeDocker{}, c))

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

		_, err := acquireLock(context.Background(), lock, syscall.LOCK_EX, newDeps(t, &fakeDocker{}, c))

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

		f, err := acquireLock(context.Background(), lock, syscall.LOCK_EX, newDeps(t, &fakeDocker{}, c))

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

		_, err := acquireLock(ctx, lock, syscall.LOCK_EX, newDeps(t, &fakeDocker{}, c))

		require.ErrorIs(t, err, errInterrupted)
	})

	t.Run("錠の置き場を作れなければ、錠を取れないとして戻る", func(t *testing.T) {
		t.Parallel()
		file := filepath.Join(t.TempDir(), "file")
		require.NoError(t, os.WriteFile(file, nil, 0o600))

		_, err := acquireLock(context.Background(), filepath.Join(file, "compose-build.lock"), syscall.LOCK_EX, newDeps(t, &fakeDocker{}, &fakeClock{}))

		require.ErrorIs(t, err, errLock)
	})
}

func Test_releaseLock(t *testing.T) {
	t.Parallel()

	lock := filepath.Join(t.TempDir(), "compose-build.lock")
	f, err := acquireLock(context.Background(), lock, syscall.LOCK_EX, newDeps(t, &fakeDocker{}, &fakeClock{}))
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

	cmd := command(ctx, "", nil, stepBuild)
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
