package main

import (
	"archive/tar"
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/testenv"
	"scripts/lib/toolrun"
	"scripts/lib/xerrors"
)

func resolved(t *testing.T, d deps) image {
	t.Helper()
	img, err := resolveImage(context.Background(), "go_tool_runner", d)
	require.NoError(t, err)
	return img
}

func testStore(t *testing.T, d deps) store {
	t.Helper()
	st, err := openStore(d)
	require.NoError(t, err)
	return st
}

func Test_runService(t *testing.T) {
	t.Parallel()

	t.Run("無ければ組み、入力のハッシュの名前を上書きで渡し、token を外した環境で起動する", func(t *testing.T) {
		t.Parallel()
		f := &fakeDocker{}
		d := newDeps(t, f, &fakeClock{t: time.Unix(1000, 0)})
		img := resolved(t, d)
		st := testStore(t, d)
		var argv, env []string
		useHeld, buildFree := false, false
		d.execTool = func(a, e []string) error {
			argv, env = a, e
			useHeld = !lockFree(t, st.path(img, useSuffix))
			buildFree = freeSoon(t, st.path(img, ".build"))
			return nil
		}

		code, err := run(context.Background(), []string{"run", "go_tool_runner", "sh", "-c", "x y"}, d)

		require.NoError(t, err)
		assert.Equal(t, 0, code)
		assert.Equal(t, 1, f.count(stepBuild))
		override := st.path(img, ".go_tool_runner.yaml")
		assert.Equal(t, []string{"docker", "compose", "-f", "docker-compose.yaml", "-f", override, "run", "--rm", "-T", "go_tool_runner", "sh", "-c", "x y"}, argv)
		assert.Equal(t, []string{"PATH=/bin", "RUNNER_UID=501"}, env)
		body, err := os.ReadFile(override)
		require.NoError(t, err)
		assert.Equal(t, "services:\n  go_tool_runner:\n    image: localhost/tool-image/go_tools:"+img.key+"\n    platform: linux/arm64\n    pull_policy: never\n", string(body))
		assert.True(t, useHeld, "起動の時点で使用中の錠を持っていないと、prune が消しうる")
		assert.True(t, buildFree, "起動の時点で組み立ての錠を持ったままだと、次の組み立てが道具の終わりまで待つ")
		assert.Empty(t, d.stderr.(*bytes.Buffer).String(), "組み立てが通ったときは出力を見せない")
	})

	t.Run("同じ入力のイメージが在れば、組まずに起動する", func(t *testing.T) {
		t.Parallel()
		f := &fakeDocker{}
		d := newDeps(t, f, &fakeClock{})
		img := resolved(t, d)
		f.images[img.ref()] = img.key
		ran := 0
		d.execTool = func(_, _ []string) error { ran++; return nil }

		_, err := run(context.Background(), []string{"run", "go_tool_runner"}, d)

		require.NoError(t, err)
		assert.Equal(t, 1, ran)
		assert.Zero(t, f.count(stepBuild))
	})

	t.Run("使用中の錠は、イメージが在るかを見る前に取る", func(t *testing.T) {
		t.Parallel()
		f := &fakeDocker{}
		d := newDeps(t, f, &fakeClock{})
		img := resolved(t, d)
		f.images[img.ref()] = img.key
		use := testStore(t, d).path(img, useSuffix)
		var held []bool
		f.onStep = func(step string) {
			if step == stepInspect {
				held = append(held, !lockFree(t, use))
			}
		}
		d.execTool = func(_, _ []string) error { return nil }

		_, err := run(context.Background(), []string{"run", "go_tool_runner"}, d)

		require.NoError(t, err)
		assert.Equal(t, []bool{true}, held, "在ると確かめた後に取ると、その間に prune が消しうる")
	})

	t.Run("組み立ての docker を起動できなければ、2 で戻り、service を起動しない", func(t *testing.T) {
		t.Parallel()
		d := newDeps(t, &fakeDocker{broken: stepBuild}, &fakeClock{})

		code, err := run(context.Background(), []string{"run", "go_tool_runner"}, d)

		require.ErrorIs(t, err, toolrun.ErrTool)
		assert.Equal(t, 2, code)
	})

	t.Run("組み立てが落ちれば、出力を見せて組み立ての終了コードで戻り、起動しない", func(t *testing.T) {
		t.Parallel()
		f := &fakeDocker{build: "echo 'failed to solve' >&2; exit 17"}
		d := newDeps(t, f, &fakeClock{})

		code, err := run(context.Background(), []string{"run", "go_tool_runner"}, d)

		require.NoError(t, err)
		assert.Equal(t, 17, code)
		assert.Contains(t, d.stderr.(*bytes.Buffer).String(), "failed to solve")
	})

	t.Run("起動の直前に中断されていれば、起動せず中断で戻る", func(t *testing.T) {
		t.Parallel()
		f := &fakeDocker{}
		d := newDeps(t, f, &fakeClock{})
		img := resolved(t, d)
		f.images[img.ref()] = img.key
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		environ, canceled := d.environ, false
		d.environ = func() []string {
			// 上書きのファイルは、起動の環境を作る直前に書く。
			if _, err := os.Stat(testStore(t, d).path(img, ".go_tool_runner.yaml")); err == nil {
				canceled = true
				cancel()
			}
			return environ()
		}

		code, err := run(ctx, []string{"run", "go_tool_runner"}, d)

		require.ErrorIs(t, err, errInterrupted)
		assert.Equal(t, 130, code)
		assert.True(t, canceled)
	})

	t.Run("docker へ置き換えられなければ、道具を起動できないとして 2 で戻る", func(t *testing.T) {
		t.Parallel()
		d := newDeps(t, &fakeDocker{}, &fakeClock{})
		d.execTool = func(_, _ []string) error { return xerrors.New("exec format error") }

		code, err := run(context.Background(), []string{"run", "go_tool_runner"}, d)

		require.ErrorIs(t, err, toolrun.ErrTool)
		assert.Equal(t, 2, code)
	})
}

// Test_runService_exec は、process を実際に置き換えた後も、使用中の錠が残ることを確かめます。置き換えるのは、このテストを
// 起動し直した子である。
func Test_runService_exec(t *testing.T) {
	t.Parallel()
	if root := os.Getenv("COMPOSE_RUN_TEST_ROOT"); root != "" {
		d := newDeps(t, &fakeDocker{}, &fakeClock{t: time.Now()})
		d.cacheDir = func() (string, error) { return root, nil }
		d.execTool = func(_, env []string) error {
			return syscall.Exec("/bin/sh", []string{"sh", "-c", "echo ready; read -r _ || :"}, env)
		}
		_, err := run(context.Background(), []string{"run", "go_tool_runner"}, d)
		require.NoError(t, err)
		return
	}
	d := newDeps(t, &fakeDocker{}, &fakeClock{})
	cache, err := d.cacheDir()
	require.NoError(t, err)
	use := testStore(t, d).path(resolved(t, d), useSuffix)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^Test_runService_exec$")
	child.Env = append(os.Environ(), "COMPOSE_RUN_TEST_ROOT="+cache, "TMPDIR="+t.TempDir())
	stdin, err := child.StdinPipe()
	require.NoError(t, err)
	stdout, err := child.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, child.Start())
	line, err := bufio.NewReader(stdout).ReadString('\n')
	require.NoError(t, err)
	require.Equal(t, "ready\n", line)

	assert.False(t, lockFree(t, use), "置き換えた後の process が錠を持っていないと、道具の途中で prune が消しうる")

	require.NoError(t, stdin.Close())
	require.NoError(t, child.Wait())
	assert.True(t, freeSoon(t, use), "道具が終われば外れる")
}

func Test_run(t *testing.T) {
	t.Parallel()

	t.Run("組み立ての途中で中断されれば、docker の終了コードによらず 130 で戻り、錠を返す", func(t *testing.T) {
		t.Parallel()
		for name, args := range map[string][]string{
			"run":         {"run", "go_tool_runner"},
			"check-build": {"check-build", "-target", "go_tools", "-tag", "t", "go_tool_runner"},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				started := filepath.Join(t.TempDir(), "started")
				f := &fakeDocker{build: "trap 'exit 17' TERM; : > '" + started + "'; while :; do sleep 0.05; done"}
				d := newDeps(t, f, &fakeClock{})
				// SIGTERM を受けて 17 で終わる docker にする。CommandContext の既定は SIGKILL である。
				d.tool = func(ctx context.Context, dir string, env []string, step string, operands ...string) *exec.Cmd {
					cmd := f.tool(ctx, dir, env, step, operands...)
					cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
					return cmd
				}
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				go func() {
					for range 1000 {
						if _, err := os.Stat(started); err == nil {
							break
						}
						time.Sleep(10 * time.Millisecond)
					}
					cancel()
				}()

				code, err := run(ctx, args, d)

				require.ErrorIs(t, err, errInterrupted)
				assert.Equal(t, 130, code)
				assert.FileExists(t, started, "組み立てが始まる前に中断した")
				assert.True(t, freeSoon(t, testStore(t, d).path(resolved(t, d), ".build")))
			})
		}
	})

	for name, args := range map[string][]string{
		"サブコマンドが無い":                 nil,
		"知らないサブコマンド":                {"build", "go_tool_runner"},
		"run に service が無い":         {"run"},
		"run の service が option":    {"run", "-x", "go_tool_runner"},
		"check-build に -target が無い": {"check-build", "-tag", "x", "go_tool_runner"},
		"check-build に -tag が無い":    {"check-build", "-target", "x", "go_tool_runner"},
		"check-build に service が無い": {"check-build", "-target", "x", "-tag", "x"},
		"check-build の service が2つ": {"check-build", "-target", "x", "-tag", "x", "a", "b"},
		"check-build に知らないフラグ":      {"check-build", "-x", "a"},
		"prune に引数が在る":              {"prune", "x"},
	} {
		t.Run(name+"なら、docker を起動せずに使い方の誤りで戻る", func(t *testing.T) {
			t.Parallel()
			f := &fakeDocker{}

			code, err := run(context.Background(), args, newDeps(t, f, &fakeClock{}))

			require.ErrorIs(t, err, errUsage)
			assert.Equal(t, 2, code)
			assert.Empty(t, f.steps)
		})
	}
}

func Test_runCheckBuild(t *testing.T) {
	t.Parallel()

	t.Run("在っても層の cache を使わずに組み、出力をそのまま見せる", func(t *testing.T) {
		t.Parallel()
		f := &fakeDocker{build: "echo building; echo warn >&2"}
		d := newDeps(t, f, &fakeClock{})
		img := resolved(t, d)
		f.images[img.ref()] = img.key

		code, err := run(context.Background(), []string{"check-build", "-target", "go_tools", "-tag", "t", "-iidfile", "tmp/x.iid", "go_tool_runner"}, d)

		require.NoError(t, err)
		assert.Equal(t, 0, code)
		assert.Equal(t, []string{"--platform=linux/arm64", "--target=go_tools", "--label=tool-image.key=" + img.key, "--tag=t", "--secret=id=github_token,env=GITHUB_TOKEN", "--no-cache", "--iidfile=tmp/x.iid"}, f.args)
		assert.Equal(t, "building\n", d.stdout.(*bytes.Buffer).String())
		assert.Equal(t, "warn\n", d.stderr.(*bytes.Buffer).String())
	})

	t.Run("中断されていれば、組まずに 130 で戻る", func(t *testing.T) {
		t.Parallel()
		f := &fakeDocker{}
		d := newDeps(t, f, &fakeClock{})
		ctx, cancel := context.WithCancel(context.Background())
		f.onStep = func(string) { cancel() }

		code, err := run(ctx, []string{"check-build", "-target", "go_tools", "-tag", "t", "go_tool_runner"}, d)

		require.ErrorIs(t, err, errInterrupted)
		assert.Equal(t, 130, code)
		assert.Zero(t, f.count(stepBuild))
	})

	t.Run("組み立てが落ちれば、その終了コードで戻る", func(t *testing.T) {
		t.Parallel()
		d := newDeps(t, &fakeDocker{build: "exit 17"}, &fakeClock{})

		code, err := run(context.Background(), []string{"check-build", "-target", "go_tools", "-tag", "t", "go_tool_runner"}, d)

		require.NoError(t, err)
		assert.Equal(t, 17, code)
	})

	t.Run("secret を宣言した service の組み立てには、token の値を渡す", func(t *testing.T) {
		t.Parallel()
		f := &fakeDocker{}

		_, err := run(context.Background(), []string{"check-build", "-target", "go_tools", "-tag", "t", "go_tool_runner"}, newDeps(t, f, &fakeClock{}))

		require.NoError(t, err)
		assert.Contains(t, f.envs[stepBuild], "GITHUB_TOKEN=t1")
	})

	t.Run("service が別の段を組むなら、組まずに落とす", func(t *testing.T) {
		t.Parallel()
		f := &fakeDocker{}

		code, err := run(context.Background(), []string{"check-build", "-target", "go_tools", "-tag", "t", "node_tool_runner"}, newDeps(t, f, &fakeClock{}))

		require.ErrorIs(t, err, errTarget)
		assert.Equal(t, 2, code)
		assert.Zero(t, f.count(stepBuild))
	})

	t.Run("secret を宣言しない service は、token が在っても渡さずに組む", func(t *testing.T) {
		t.Parallel()
		f := &fakeDocker{}

		code, err := run(context.Background(), []string{"check-build", "-target", "builder", "-tag", "t", "node_tool_runner"}, newDeps(t, f, &fakeClock{}))

		require.NoError(t, err)
		assert.Equal(t, 0, code)
		assert.NotContains(t, strings.Join(f.args, " "), "--secret")
		assert.NotContains(t, strings.Join(f.args, " "), "--iidfile", "-iidfile を渡していない")
		for _, step := range []string{stepPlatform, stepBuild} {
			assert.Equal(t, []string{"PATH=/bin", "RUNNER_UID=501"}, f.envs[step], step)
		}
	})

	t.Run("入力を読めなければ、組まずに 2 で戻る", func(t *testing.T) {
		t.Parallel()
		f := &fakeDocker{}
		d := newDeps(t, f, &fakeClock{})
		require.NoError(t, os.Remove(filepath.Join(d.root, "b.txt")))

		code, err := run(context.Background(), []string{"check-build", "-target", "go_tools", "-tag", "t", "go_tool_runner"}, d)

		require.ErrorIs(t, err, errInput)
		assert.Equal(t, 2, code)
		assert.Zero(t, f.count(stepBuild))
	})
}

func Test_image_buildCommand(t *testing.T) {
	t.Parallel()
	f := &fakeDocker{}
	d := newDeps(t, f, &fakeClock{})
	img := resolved(t, d)

	cmd, err := img.buildCommand(context.Background(), d, nil)

	require.NoError(t, err)
	got, err := io.ReadAll(cmd.Stdin)
	require.NoError(t, err)
	assert.Equal(t, img.context, got, "ハッシュを作ったときに読んだ中身を、そのまま文脈として渡す")
}

func Test_image_buildArgs(t *testing.T) {
	t.Parallel()

	const flag = "--secret=id=github_token,env=GITHUB_TOKEN"
	declared := []secret{{id: "github_token", env: "GITHUB_TOKEN"}}
	for name, tt := range map[string]struct {
		secrets []secret
		environ string
		want    bool
	}{
		"宣言した secret の値が在れば渡す": {secrets: declared, environ: "GITHUB_TOKEN=v", want: true},
		"値が空なら渡さない":            {secrets: declared, environ: "GITHUB_TOKEN="},
		"宣言に無い secret は渡さない":   {environ: "GITHUB_TOKEN=v"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := image{target: "t", key: "k", platform: "p", secrets: tt.secrets}.buildArgs("x", []string{tt.environ})

			assert.Equal(t, tt.want, slices.Contains(got, flag))
			assert.NotContains(t, strings.Join(got, " "), "=v", "値そのものを引数に書かない")
		})
	}
}

func Test_ensureImage(t *testing.T) {
	t.Parallel()

	setup := func(t *testing.T, f *fakeDocker) (deps, image, store) {
		t.Helper()
		d := newDeps(t, f, &fakeClock{})
		return d, resolved(t, d), testStore(t, d)
	}

	t.Run("在るかを聞く子に token を渡さない", func(t *testing.T) {
		t.Parallel()
		f := &fakeDocker{}
		d, img, st := setup(t, f)

		_, err := ensureImage(context.Background(), st, img, d)

		require.NoError(t, err)
		got := strings.Join(f.envs[stepInspect], "\n")
		assert.Contains(t, got, "PATH=/bin")
		assert.NotContains(t, got, "TOKEN=", "組み立ての前と後の、どの問い合わせにも渡さない")
	})

	t.Run("在れば、別の組み立てが錠を持っていても待たない", func(t *testing.T) {
		t.Parallel()
		c := &fakeClock{}
		f := &fakeDocker{}
		d := newDeps(t, f, c)
		img, st := resolved(t, d), testStore(t, d)
		f.images[img.ref()] = img.key
		defer holdLock(t, st.path(img, ".build"))()

		code, err := ensureImage(context.Background(), st, img, d)

		require.NoError(t, err)
		assert.Equal(t, 0, code)
		assert.Zero(t, c.slept)
	})

	t.Run("錠を待つ間に別の起動が組んでいれば、組まない", func(t *testing.T) {
		t.Parallel()
		f := &fakeDocker{}
		c := &fakeClock{}
		d := newDeps(t, f, c)
		img, st := resolved(t, d), testStore(t, d)
		release := holdLock(t, st.path(img, ".build"))
		c.onSleep = func(int) {
			f.images[img.ref()] = img.key
			release()
		}

		code, err := ensureImage(context.Background(), st, img, d)

		require.NoError(t, err)
		assert.Equal(t, 0, code)
		assert.Equal(t, 1, c.slept)
		assert.Zero(t, f.count(stepBuild))
	})

	t.Run("組み立てが落ちても、錠の届かない相手が同じ入力で組んでいれば成功とする", func(t *testing.T) {
		t.Parallel()
		f := &fakeDocker{build: "echo 'already exists' >&2; exit 1", appear: true}
		d, img, st := setup(t, f)

		code, err := ensureImage(context.Background(), st, img, d)

		require.NoError(t, err)
		assert.Equal(t, 0, code)
		assert.Contains(t, d.stderr.(*bytes.Buffer).String(), "already exists", "落ちたことは見せる")
	})

	t.Run("組み立てが通ったのにイメージが無ければ、成功としない", func(t *testing.T) {
		t.Parallel()
		d, img, st := setup(t, &fakeDocker{lose: true})

		_, err := ensureImage(context.Background(), st, img, d)

		require.ErrorIs(t, err, errImage)
	})

	t.Run("daemon に問い合わせられなければ、無いとみなして組まない", func(t *testing.T) {
		t.Parallel()
		f := &fakeDocker{inspect: "echo 'failed to connect to the docker API' >&2; exit 1"}
		d, img, st := setup(t, f)

		_, err := ensureImage(context.Background(), st, img, d)

		require.ErrorIs(t, err, errDaemon)
		assert.Zero(t, f.count(stepBuild))
	})

	t.Run("組み立ての後の問い合わせが落ちれば、イメージが無いとは言わない", func(t *testing.T) {
		t.Parallel()
		f := &fakeDocker{}
		d, img, st := setup(t, f)
		f.onStep = func(step string) {
			if step == stepBuild {
				f.inspect = "echo 'failed to connect to the docker API' >&2; exit 1"
			}
		}

		_, err := ensureImage(context.Background(), st, img, d)

		require.ErrorIs(t, err, errDaemon)
		require.NotErrorIs(t, err, errImage)
	})

	t.Run("組み立ての子は錠の fd を継ぎ、残る子孫が終わるまで錠を手放さない", func(t *testing.T) {
		t.Parallel()
		// 継がないと、この process だけが落ちたときに、子の組み立ての途中で錠が外れる。
		end := filepath.Join(t.TempDir(), "end")
		t.Cleanup(func() { _ = os.WriteFile(end, nil, 0o600) }) // 途中で落ちても、待つ子孫を残さない
		f := &fakeDocker{appear: true, build: "(while [ -d '" + filepath.Dir(end) + "' ] && [ ! -e '" + end + "' ]; do sleep 0.02; done) >/dev/null 2>&1 &"}
		d, img, st := setup(t, f)

		_, err := ensureImage(context.Background(), st, img, d)

		require.NoError(t, err)
		lock := st.path(img, ".build")
		assert.False(t, freeSoon(t, lock), "子孫がまだ組み立てているのに、次の組み立てが錠を取れる")
		require.NoError(t, os.WriteFile(end, nil, 0o600))
		assert.Eventually(t, func() bool { return lockFree(t, lock) }, 10*time.Second, 20*time.Millisecond)
	})
}

func Test_present(t *testing.T) {
	t.Parallel()

	img := image{target: "t", key: "k", platform: "linux/arm64/v8"}
	for name, tt := range map[string]struct {
		inspect string
		want    bool
		err     error
	}{
		"label と platform が一致する": {inspect: `echo 'linux/arm64 {"tool-image.key":"k"}'`, want: true},
		"label のハッシュが違う":         {inspect: `echo 'linux/arm64 {"tool-image.key":"other"}'`},
		"label が無い":              {inspect: `echo 'linux/arm64 null'`},
		"platform が違う":           {inspect: `echo 'linux/amd64 {"tool-image.key":"k"}'`},
		"platform の頭だけが同じ":       {inspect: `echo 'linux/arm {"tool-image.key":"k"}'`},
		"イメージが無い":                {inspect: `echo 'Error: No such image: x' >&2; exit 1`},
		"出力を読めない":                {inspect: `echo linux/arm64`, err: errDaemon},
		"docker が別の理由で落ちる":       {inspect: `echo 'permission denied' >&2; exit 1`, err: errDaemon},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := present(context.Background(), img, newDeps(t, &fakeDocker{inspect: tt.inspect}, &fakeClock{}))

			require.ErrorIs(t, err, tt.err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func Test_resolvePlatform(t *testing.T) {
	t.Parallel()

	t.Run("variant の付いた platform を受け入れる", func(t *testing.T) {
		t.Parallel()

		got, err := resolvePlatform(context.Background(), newDeps(t, &fakeDocker{platform: "echo linux/arm64/v8"}, &fakeClock{}))

		require.NoError(t, err)
		assert.Equal(t, "linux/arm64/v8", got)
	})

	t.Run("DOCKER_DEFAULT_PLATFORM が在れば、daemon に聞かずに使う", func(t *testing.T) {
		t.Parallel()
		f := &fakeDocker{}
		d := newDeps(t, f, &fakeClock{})
		d.environ = func() []string { return []string{"DOCKER_DEFAULT_PLATFORM=linux/amd64"} }

		got, err := resolvePlatform(context.Background(), d)

		require.NoError(t, err)
		assert.Equal(t, "linux/amd64", got)
		assert.Empty(t, f.steps)
	})

	for name, script := range map[string]string{
		"アーキテクチャが無い": "echo linux",
		"2行に渡る":      "echo linux/arm64; echo '    privileged: true'",
		"空":          "true",
		"答えを出した後に docker が落ちる": "echo linux/arm64; exit 1",
	} {
		t.Run(name+"なら落とす", func(t *testing.T) {
			t.Parallel()

			_, err := resolvePlatform(context.Background(), newDeps(t, &fakeDocker{platform: script}, &fakeClock{}))

			require.ErrorIs(t, err, errDaemon)
		})
	}
}

func Test_runPrune(t *testing.T) {
	t.Parallel()

	start := time.Unix(1_700_000_000, 0)
	used := func(t *testing.T, f *fakeDocker, age time.Duration) (deps, string) {
		t.Helper()
		c := &fakeClock{t: start}
		d := newDeps(t, f, c)
		img, st := resolved(t, d), testStore(t, d)
		use, err := st.hold(context.Background(), img, d)
		require.NoError(t, err)
		releaseLock(use)
		require.True(t, freeSoon(t, st.path(img, useSuffix)))
		c.t = start.Add(age)
		return d, st.path(img, useSuffix)
	}
	out := func(d deps) string { return d.stdout.(*bytes.Buffer).String() }

	t.Run("14日ちょうど使われていないものを、記録した名前で消す", func(t *testing.T) {
		t.Parallel()
		f := &fakeDocker{}
		d, use := used(t, f, pruneAfter)

		code, err := run(context.Background(), []string{"prune"}, d)

		require.NoError(t, err)
		assert.Equal(t, 0, code)
		assert.Equal(t, []string{resolved(t, d).ref()}, f.args)
		assert.Contains(t, out(d), "1 件を消しました。使用中か、最後の起動から 14 日以内の記録 0 件")
		assert.FileExists(t, use, "錠のファイルを消すと、新しいファイルの錠と並び立つ")
	})

	t.Run("14日に届かないものは残す", func(t *testing.T) {
		t.Parallel()
		f := &fakeDocker{}
		d, _ := used(t, f, pruneAfter-time.Second)

		_, err := run(context.Background(), []string{"prune"}, d)

		require.NoError(t, err)
		assert.Zero(t, f.count(stepRemove))
		assert.Contains(t, out(d), "0 件を消しました。使用中か、最後の起動から 14 日以内の記録 1 件")
	})

	t.Run("使用中のものは、古くても残す", func(t *testing.T) {
		t.Parallel()
		f := &fakeDocker{}
		d, use := used(t, f, pruneAfter*2)
		h, err := os.Open(use)
		require.NoError(t, err)
		defer func() { _ = h.Close() }()
		require.NoError(t, syscall.Flock(int(h.Fd()), syscall.LOCK_SH|syscall.LOCK_NB))

		_, err = run(context.Background(), []string{"prune"}, d)

		require.NoError(t, err)
		assert.Zero(t, f.count(stepRemove))
	})

	t.Run("消す間は使用中の錠を持ち、起動を待たせる", func(t *testing.T) {
		t.Parallel()
		f := &fakeDocker{}
		d, use := used(t, f, pruneAfter)
		held := false
		f.onStep = func(string) { held = !lockFree(t, use) }

		_, err := run(context.Background(), []string{"prune"}, d)

		require.NoError(t, err)
		assert.True(t, held)
	})

	for name, tt := range map[string]struct{ remove, want string }{
		"コンテナが使っている": {remove: "echo 'conflict: unable to delete' >&2; exit 1", want: "0 件を消しました。使用中か、最後の起動から 14 日以内の記録 1 件"},
		"既に消えている":    {remove: "echo 'No such image: x' >&2; exit 1", want: "0 件を消しました。使用中か、最後の起動から 14 日以内の記録 0 件"},
	} {
		t.Run(name+"なら、失敗としない", func(t *testing.T) {
			t.Parallel()
			d, _ := used(t, &fakeDocker{remove: tt.remove}, pruneAfter)

			_, err := run(context.Background(), []string{"prune"}, d)

			require.NoError(t, err)
			assert.Contains(t, out(d), tt.want)
		})
	}

	t.Run("docker が落ちれば失敗とする", func(t *testing.T) {
		t.Parallel()
		d, _ := used(t, &fakeDocker{remove: "echo 'cannot connect' >&2; exit 1"}, pruneAfter)

		code, err := run(context.Background(), []string{"prune"}, d)

		require.ErrorIs(t, err, errDaemon)
		assert.Equal(t, 2, code)
	})

	t.Run("先の削除が失敗しても残りを処理し、件数と失敗の両方を返す", func(t *testing.T) {
		t.Parallel()
		first := filepath.Join(t.TempDir(), "first")
		f := &fakeDocker{remove: "[ -e '" + first + "' ] && exit 0; : > '" + first + "'; echo 'cannot connect' >&2; exit 1"}
		d, _ := used(t, f, pruneAfter)
		other := testStore(t, d).path(image{target: "zz", key: strings.Repeat("0", 64)}, useSuffix)
		require.NoError(t, os.WriteFile(other, nil, 0o600))
		require.NoError(t, os.Chtimes(other, start, start))

		code, err := run(context.Background(), []string{"prune"}, d)

		require.ErrorIs(t, err, errDaemon)
		assert.Equal(t, 2, code)
		assert.Equal(t, 2, f.count(stepRemove))
		assert.Contains(t, out(d), "1 件を消しました")
	})

	t.Run("消す子にも錠を継がせる", func(t *testing.T) {
		t.Parallel()
		end := filepath.Join(t.TempDir(), "end")
		t.Cleanup(func() { _ = os.WriteFile(end, nil, 0o600) }) // 途中で落ちても、待つ子孫を残さない
		f := &fakeDocker{remove: "(while [ -d '" + filepath.Dir(end) + "' ] && [ ! -e '" + end + "' ]; do sleep 0.02; done) >/dev/null 2>&1 &"}
		d, use := used(t, f, pruneAfter)

		_, err := run(context.Background(), []string{"prune"}, d)

		require.NoError(t, err)
		assert.False(t, freeSoon(t, use), "prune だけが先に落ちると、消し終わる前に次の起動が始まる")
		require.NoError(t, os.WriteFile(end, nil, 0o600))
		assert.Eventually(t, func() bool { return lockFree(t, use) }, 10*time.Second, 20*time.Millisecond)
	})

	t.Run("消す子に token を渡さない", func(t *testing.T) {
		t.Parallel()
		f := &fakeDocker{}
		d, _ := used(t, f, pruneAfter)

		_, err := run(context.Background(), []string{"prune"}, d)

		require.NoError(t, err)
		assert.Equal(t, []string{"PATH=/bin", "RUNNER_UID=501"}, f.envs[stepRemove])
	})

	t.Run("中断されれば、残りを消さずに 130 で戻る", func(t *testing.T) {
		t.Parallel()
		f := &fakeDocker{}
		d, _ := used(t, f, pruneAfter)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		code, err := run(ctx, []string{"prune"}, d)

		require.ErrorIs(t, err, errInterrupted)
		assert.Equal(t, 130, code)
		assert.Zero(t, f.count(stepRemove))
	})

	t.Run("起動の記録でないファイルは読まない", func(t *testing.T) {
		t.Parallel()
		f := &fakeDocker{}
		d := newDeps(t, f, &fakeClock{t: start})
		st := testStore(t, d)
		key := resolved(t, d).key
		for _, name := range []string{"x.use", "go_tools.zz.use", "go_tools." + key + ".build", "go_tools." + key + ".use.bak", "x.go_tools." + key + ".use", "go_tools." + key + "0.use", "go_tools." + key[1:] + ".use"} {
			p := filepath.Join(st.dir, name)
			require.NoError(t, os.WriteFile(p, nil, 0o600))
			require.NoError(t, os.Chtimes(p, start, start.Add(-pruneAfter)))
		}

		_, err := run(context.Background(), []string{"prune"}, d)

		require.NoError(t, err)
		assert.Zero(t, f.count(stepRemove))
		assert.Contains(t, out(d), "以内の記録 0 件")
	})
}

func Test_store_hold(t *testing.T) {
	t.Parallel()
	c := &fakeClock{t: time.Unix(1_700_000_000, 0)}
	d := newDeps(t, &fakeDocker{}, c)
	img, st := resolved(t, d), testStore(t, d)

	first, err := st.hold(context.Background(), img, d)
	require.NoError(t, err)
	defer releaseLock(first)
	c.t = c.t.Add(time.Hour)
	second, err := st.hold(context.Background(), img, d)

	require.NoError(t, err, "同じイメージを使う起動どうしは待たない")
	defer releaseLock(second)
	assert.Zero(t, c.slept)
	info, err := os.Stat(st.path(img, useSuffix))
	require.NoError(t, err)
	assert.Equal(t, c.t, info.ModTime(), "最後の起動の時刻を記録する")
}

func Test_openStore(t *testing.T) {
	t.Parallel()
	d := newDeps(t, &fakeDocker{}, &fakeClock{})
	d.cacheDir = func() (string, error) { return "", xerrors.New("HOME がありません") }

	_, err := openStore(d)

	require.ErrorIs(t, err, errLock)
}

func Test_command(t *testing.T) {
	t.Parallel()

	for step, tt := range map[string]struct{ operands, want []string }{
		stepPlatform: {want: []string{"docker", "version", "--format={{.Server.Os}}/{{.Server.Arch}}"}},
		stepInspect:  {operands: []string{"r"}, want: []string{"docker", "image", "inspect", "--format={{.Os}}/{{.Architecture}} {{json .Config.Labels}}", "--", "r"}},
		stepBuild:    {operands: []string{"--tag=r"}, want: []string{"docker", "build", "--load", "--progress=plain", "--file=Dockerfile", "--tag=r", "-"}},
		stepRemove:   {operands: []string{"r"}, want: []string{"docker", "image", "rm", "--", "r"}},
	} {
		t.Run(step, func(t *testing.T) {
			t.Parallel()

			cmd := command(context.Background(), "", []string{"A=b"}, step, tt.operands...)

			assert.Equal(t, tt.want, cmd.Args)
			assert.Equal(t, []string{"A=b"}, cmd.Env, "受け取った環境だけを子へ渡す")
			assert.Equal(t, stopGrace, cmd.WaitDelay)
		})
	}

	t.Run("知らない段は panic する", func(t *testing.T) {
		t.Parallel()

		assert.Panics(t, func() { command(context.Background(), "", nil, "run") })
	})
}

func Test_image_ref(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "localhost/tool-image/go_tools:k", image{target: "go_tools", key: "k"}.ref(), "localhost で始めないと、無いときに Docker Hub を引きうる")
}

func Test_resolveImage(t *testing.T) {
	t.Parallel()

	t.Run("木の場所が違っても、入力が同じなら同じ名前になる", func(t *testing.T) {
		t.Parallel()
		f := &fakeDocker{}

		assert.Equal(t, resolved(t, newDeps(t, f, &fakeClock{})), resolved(t, newDeps(t, f, &fakeClock{})))
	})

	t.Run("COPY の元の中身が変われば別の名前になり、写さないファイルでは変わらない", func(t *testing.T) {
		t.Parallel()
		d := newDeps(t, &fakeDocker{}, &fakeClock{})
		base := resolved(t, d).key

		write(t, d.root, "other.txt", "x")
		assert.Equal(t, base, resolved(t, d).key)
		write(t, d.root, "tools/a.txt", "changed")
		assert.NotEqual(t, base, resolved(t, d).key)
	})

	for name, tt := range map[string]struct {
		file, body string
		want       error
	}{
		"compose を解釈できない":    {file: composeFile, body: "services: [", want: errCompose},
		".dockerignore が在る":  {file: ".dockerignore", body: "b.txt", want: errInput},
		"Dockerfile を読み取れない": {file: "docker/Dockerfile", body: "FROM a:1 AS go_tools\nADD x /\n", want: errDockerfile},
	} {
		t.Run(name+"なら落とす", func(t *testing.T) {
			t.Parallel()
			d := newDeps(t, &fakeDocker{}, &fakeClock{})
			write(t, d.root, tt.file, tt.body)

			_, err := resolveImage(context.Background(), "go_tool_runner", d)

			require.ErrorIs(t, err, tt.want)
		})
	}

	t.Run("compose の secret の宣言が変われば、名前も変わる", func(t *testing.T) {
		t.Parallel()
		d := newDeps(t, &fakeDocker{}, &fakeClock{})
		before := resolved(t, d).key

		write(t, d.root, composeFile, strings.ReplaceAll(testCompose, "environment: GITHUB_TOKEN", "environment: OTHER_TOKEN"))

		assert.NotEqual(t, before, resolved(t, d).key)
	})

	t.Run("token の値が変わっても、名前は変わらない", func(t *testing.T) {
		t.Parallel()
		d := newDeps(t, &fakeDocker{}, &fakeClock{})
		before := resolved(t, d).key

		d.environ = func() []string { return []string{"GITHUB_TOKEN=other"} }

		assert.Equal(t, before, resolved(t, d).key)
	})

	t.Run("文脈の tar には、ハッシュに入れた Dockerfile と全てのファイルが同じ中身で入る", func(t *testing.T) {
		t.Parallel()
		d := newDeps(t, &fakeDocker{}, &fakeClock{})

		img := resolved(t, d)

		names, err := dockerfileInputs([]byte(testDockerfile), "go_tools")
		require.NoError(t, err)
		want := map[string]string{contextDockerfile: testDockerfile}
		for _, name := range names {
			body, err := os.ReadFile(filepath.Join(d.root, filepath.FromSlash(name)))
			require.NoError(t, err)
			want[name] = string(body)
		}
		got := map[string]string{}
		for r := tar.NewReader(bytes.NewReader(img.context)); ; {
			h, err := r.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			require.NoError(t, err)
			body, err := io.ReadAll(r)
			require.NoError(t, err)
			got[h.Name] = string(body)
		}
		assert.Equal(t, want, got)
	})

	for _, name := range []string{composeFile, "docker/Dockerfile", "tools/a.txt"} {
		t.Run(name+" が無ければ、docker を起動せずに errInput で落とす", func(t *testing.T) {
			t.Parallel()
			f := &fakeDocker{}
			d := newDeps(t, f, &fakeClock{})
			require.NoError(t, os.Remove(filepath.Join(d.root, filepath.FromSlash(name))))

			_, err := resolveImage(context.Background(), "go_tool_runner", d)

			require.ErrorIs(t, err, errInput)
			assert.Empty(t, f.steps)
		})
	}
}

func Test_noSuchImage(t *testing.T) {
	t.Parallel()

	assert.True(t, noSuchImage("Error response from daemon: No such image: x"))
	assert.True(t, noSuchImage("error: no such image: x"))
	assert.False(t, noSuchImage("Cannot connect to the Docker daemon"))
}

func Test_lookupEnv(t *testing.T) {
	t.Parallel()

	environ := []string{"A=1", "AB=2", "A=3=4", "C="}
	assert.Equal(t, "3=4", lookupEnv(environ, "A"), "重なれば最後を採り、値の = を残す")
	assert.Empty(t, lookupEnv(environ, "C"))
	assert.Empty(t, lookupEnv(environ, "Z"))
}

func Test_cutService(t *testing.T) {
	t.Parallel()

	service, command, ok := cutService([]string{"s", "-c", "x"})
	assert.True(t, ok)
	assert.Equal(t, "s", service)
	assert.Equal(t, []string{"-c", "x"}, command)
	for _, bad := range [][]string{nil, {""}, {"-x", "s"}} {
		_, _, ok := cutService(bad)
		assert.False(t, ok, "%q", bad)
	}
}

func Test_store_path(t *testing.T) {
	t.Parallel()

	assert.Equal(t, filepath.Join("d", "t.k.use"), store{dir: "d"}.path(image{target: "t", key: "k"}, useSuffix))
}

func Test_store_writeOverride(t *testing.T) {
	t.Parallel()

	t.Run("前の中身を置き換え、書きかけのファイルを残さない", func(t *testing.T) {
		t.Parallel()
		st := store{dir: t.TempDir()}
		_, err := st.writeOverride("s", image{target: "t", key: "k", platform: "linux/amd64"})
		require.NoError(t, err)

		name, err := st.writeOverride("s", image{target: "t", key: "k", platform: "linux/arm64"})

		require.NoError(t, err)
		body, err := os.ReadFile(name)
		require.NoError(t, err)
		assert.Contains(t, string(body), "platform: linux/arm64\n")
		es, err := os.ReadDir(st.dir)
		require.NoError(t, err)
		assert.Len(t, es, 1)
	})

	t.Run("一時ファイルを作れなければ、前の中身を残す", func(t *testing.T) {
		t.Parallel()
		testenv.RequireNonRoot(t, "書けない置き場")
		st, img := store{dir: t.TempDir()}, image{target: "t", key: "k", platform: "linux/amd64"}
		name, err := st.writeOverride("s", img)
		require.NoError(t, err)
		before, err := os.ReadFile(name)
		require.NoError(t, err)
		require.NoError(t, os.Chmod(st.dir, 0o500))       //nolint:gosec // 書けない置き場にする
		t.Cleanup(func() { _ = os.Chmod(st.dir, 0o700) }) //nolint:gosec // 後始末のために戻す

		_, err = st.writeOverride("s", image{target: "t", key: "k", platform: "linux/arm64"})

		require.ErrorIs(t, err, errLock)
		after, err := os.ReadFile(name)
		require.NoError(t, err)
		assert.Equal(t, string(before), string(after))
	})

	t.Run("置き換えられなければ落とし、書きかけのファイルを残さない", func(t *testing.T) {
		t.Parallel()
		st, img := store{dir: t.TempDir()}, image{target: "t", key: "k"}
		require.NoError(t, os.Mkdir(st.path(img, ".s.yaml"), 0o700))

		_, err := st.writeOverride("s", img)

		require.ErrorIs(t, err, errLock)
		es, err := os.ReadDir(st.dir)
		require.NoError(t, err)
		assert.Len(t, es, 1)
	})

	t.Run("置き場が無ければ落とす", func(t *testing.T) {
		t.Parallel()

		_, err := store{dir: filepath.Join(t.TempDir(), "missing")}.writeOverride("s", image{target: "t", key: "k"})

		require.ErrorIs(t, err, errLock)
	})
}

func Test_store_recorded(t *testing.T) {
	t.Parallel()

	t.Run("記録から target とハッシュを戻す", func(t *testing.T) {
		t.Parallel()
		d := newDeps(t, &fakeDocker{}, &fakeClock{})
		st, img := testStore(t, d), resolved(t, d)
		require.NoError(t, os.WriteFile(st.path(img, useSuffix), nil, 0o600))

		got, err := st.recorded()

		require.NoError(t, err)
		assert.Equal(t, []image{{target: img.target, key: img.key}}, got)
	})

	t.Run("置き場を読めなければ、0件とせずに落とす", func(t *testing.T) {
		t.Parallel()

		_, err := store{dir: filepath.Join(t.TempDir(), "missing")}.recorded()

		require.ErrorIs(t, err, errLock)
	})
}

func Test_pruneOne(t *testing.T) {
	t.Parallel()

	t.Run("錠を取った後の時刻で判定する", func(t *testing.T) {
		t.Parallel()
		f := &fakeDocker{}
		at := time.Unix(1_700_000_000, 0)
		d := newDeps(t, f, &fakeClock{t: at})
		img, st := resolved(t, d), testStore(t, d)
		use := st.path(img, useSuffix)
		require.NoError(t, os.WriteFile(use, nil, 0o600))
		require.NoError(t, os.Chtimes(use, at, at.Add(-pruneAfter)))
		// 錠を取る直前に、別の起動が時刻を進めて終わった形。now は錠を取った後に呼ばれる。
		d.now = func() time.Time {
			assert.False(t, lockFree(t, use), "錠を取る前に時計を読んだ")
			assert.NoError(t, os.Chtimes(use, at, at))
			return at
		}

		got, err := pruneOne(context.Background(), st, img, d)

		require.NoError(t, err)
		assert.Equal(t, pruneKept, got)
		assert.Zero(t, f.count(stepRemove))
	})

	t.Run("記録のファイルが無ければ落とす", func(t *testing.T) {
		t.Parallel()
		d := newDeps(t, &fakeDocker{}, &fakeClock{})

		_, err := pruneOne(context.Background(), testStore(t, d), resolved(t, d), d)

		require.ErrorIs(t, err, errLock)
	})
}

func Test_tryLock(t *testing.T) {
	t.Parallel()
	lock := filepath.Join(t.TempDir(), "l")
	release := holdLock(t, lock)
	f, err := os.Open(lock)
	require.NoError(t, err)

	ok, err := tryLock(f, syscall.LOCK_SH)
	require.NoError(t, err)
	assert.False(t, ok, "相手が持つ間は、待たずに取れないと返す")

	release()
	require.True(t, freeSoon(t, lock))
	ok, err = tryLock(f, syscall.LOCK_SH)
	require.NoError(t, err)
	assert.True(t, ok)

	require.NoError(t, f.Close())
	_, err = tryLock(f, syscall.LOCK_SH)
	require.ErrorIs(t, err, errLock, "取れないこと以外の失敗を、取れないに丸めない")
}
