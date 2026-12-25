package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/agent/agent-hook/internal/hookpayload"
	"scripts/lib/fakeexec"
)

// errFake は、差し替えた外界が返す誤り。
var errFake = errors.New("fake")

// ownExe は、root の binary（root/tmp/bin/agent-hook）を置き、それを走っている binary と答える executable を返します。
func ownExe(t *testing.T, root string) func() (string, error) {
	t.Helper()
	bin := filepath.Join(root, filepath.FromSlash(binaryRel))
	require.NoError(t, os.MkdirAll(filepath.Dir(bin), 0o750))
	if _, err := os.Stat(bin); err != nil {
		require.NoError(t, os.WriteFile(bin, []byte("bin"), 0o700)) //nolint:gosec // G306: テストの binary の置き場
	}

	return func() (string, error) { return bin, nil }
}

// builds は、作り直しの呼び出しを記録する build。
type builds struct {
	mu    sync.Mutex
	roots []string
	err   error
}

func (b *builds) build(_ context.Context, root string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.roots = append(b.roots, root)

	return b.err
}

// rebuildEnv は、root の source の hash と違う id を埋め込み、root の binary が走っているとする外界と、作り直しの記録を返します。
func rebuildEnv(t *testing.T, root string) (env, *builds) {
	t.Helper()
	e, _, _ := testEnv(root, "stale", "")
	e.executable = ownExe(t, root)
	b := &builds{}
	e.build = b.build

	return e, b
}

func Test_ownBinary(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("走る binary が木の binary なら true", func(t *testing.T) {
			t.Parallel()
			root, _ := hookTree(t)
			assert.True(t, ownBinary(env{executable: ownExe(t, root)}, root))
		})

		t.Run("木の binary への symlink を通して走っていても true", func(t *testing.T) {
			t.Parallel()
			root, _ := hookTree(t)
			bin, err := ownExe(t, root)()
			require.NoError(t, err)
			link := filepath.Join(t.TempDir(), "agent-hook")
			require.NoError(t, os.Symlink(bin, link))
			assert.True(t, ownBinary(env{executable: func() (string, error) { return link, nil }}, root))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("走る binary が別の木の binary なら false", func(t *testing.T) {
			t.Parallel()
			root, _ := hookTree(t)
			other, _ := hookTree(t)
			ownExe(t, root)
			assert.False(t, ownBinary(env{executable: ownExe(t, other)}, root))
		})

		t.Run("木に binary が無ければ false", func(t *testing.T) {
			t.Parallel()
			root, _ := hookTree(t)
			other, _ := hookTree(t)
			assert.False(t, ownBinary(env{executable: ownExe(t, other)}, root))
		})

		t.Run("走る binary の path を読めなければ false", func(t *testing.T) {
			t.Parallel()
			root, _ := hookTree(t)
			ownExe(t, root)
			assert.False(t, ownBinary(env{executable: func() (string, error) { return "", errFake }}, root))
		})

		t.Run("走る binary の path が在らなければ false", func(t *testing.T) {
			t.Parallel()
			root, _ := hookTree(t)
			ownExe(t, root)
			missing := filepath.Join(t.TempDir(), "agent-hook")
			assert.False(t, ownBinary(env{executable: func() (string, error) { return missing, nil }}, root))
		})

		t.Run("木の直下が空なら false", func(t *testing.T) {
			t.Parallel()
			root, _ := hookTree(t)
			assert.False(t, ownBinary(env{executable: ownExe(t, root)}, ""))
		})
	})
}

func Test_readBuildState(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		root, _ := hookTree(t)
		ownExe(t, root)
		want := buildState{Hash: "h1", Result: buildFailed}
		require.NoError(t, writeBuildState(root, want))
		assert.Equal(t, want, readBuildState(root))
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("記録が無ければ空", func(t *testing.T) {
			t.Parallel()
			root, _ := hookTree(t)
			assert.Equal(t, buildState{}, readBuildState(root))
		})

		t.Run("記録が JSON でなければ空", func(t *testing.T) {
			t.Parallel()
			root, _ := hookTree(t)
			ownExe(t, root)
			require.NoError(t, os.WriteFile(filepath.Join(root, filepath.FromSlash(buildStateRel)), []byte("{"), 0o600))
			assert.Equal(t, buildState{}, readBuildState(root))
		})
	})
}

func Test_writeBuildState(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		root, _ := hookTree(t)
		ownExe(t, root)
		require.NoError(t, writeBuildState(root, buildState{Hash: "h", Result: buildOK}))
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(buildStateRel)))
		require.NoError(t, err)
		assert.JSONEq(t, `{"hash":"h","result":"ok"}`, string(b))
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		root, _ := hookTree(t)
		require.Error(t, writeBuildState(root, buildState{Hash: "h"}), "tmp/bin が無ければ書けない")
	})
}

func Test_healStale(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("木の binary が走っていれば、作り直しを切り離して起動し、起動したときの知らせを返す", func(t *testing.T) {
			t.Parallel()
			root, _ := hookTree(t)
			e, r, _, _ := hookEnv(root, "stale")
			e.executable = ownExe(t, root)
			assert.Equal(t, "started", healStale(t.Context(), e, root, "stale", "started"))
			assert.Equal(t, [][]string{{"rebuild", "-root", root}}, r.background)
		})

		t.Run("別の build の印が在れば、起動せずに待つよう添える", func(t *testing.T) {
			t.Parallel()
			root, _ := hookTree(t)
			e, r, _, _ := hookEnv(root, "stale")
			e.executable = ownExe(t, root)
			require.NoError(t, os.WriteFile(filepath.Join(root, filepath.FromSlash(buildRunningRel)), nil, 0o600))
			assert.Equal(t, "stale "+msgBuilding, healStale(t.Context(), e, root, "stale", "started"))
			assert.Empty(t, r.background)
		})

		t.Run("失敗の記録が別の hash なら、起動する", func(t *testing.T) {
			t.Parallel()
			root, _ := hookTree(t)
			e, r, _, _ := hookEnv(root, "stale")
			e.executable = ownExe(t, root)
			require.NoError(t, writeBuildState(root, buildState{Hash: "old", Result: buildFailed}))
			assert.Equal(t, "started", healStale(t.Context(), e, root, "stale", "started"))
			assert.Len(t, r.background, 1)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("同じ hash で失敗していれば、起動せずに失敗を返す", func(t *testing.T) {
			t.Parallel()
			root, id := hookTree(t)
			e, r, _, _ := hookEnv(root, "stale")
			e.executable = ownExe(t, root)
			require.NoError(t, writeBuildState(root, buildState{Hash: id, Result: buildFailed}))
			assert.Equal(t, "stale "+msgRebuildFailed, healStale(t.Context(), e, root, "stale", "started"))
			assert.Empty(t, r.background)
		})

		t.Run("走る binary が別の木の binary なら、起動せず古いことの知らせだけを返す", func(t *testing.T) {
			t.Parallel()
			root, _ := hookTree(t)
			other, _ := hookTree(t)
			e, r, _, _ := hookEnv(root, "stale")
			e.executable = ownExe(t, other)
			assert.Equal(t, "stale", healStale(t.Context(), e, root, "stale", "started"))
			assert.Empty(t, r.background)
		})

		t.Run("起動に失敗すれば、古いことの知らせだけを返す", func(t *testing.T) {
			t.Parallel()
			root, _ := hookTree(t)
			e, _, _, _ := hookEnv(root, "stale")
			e.executable = ownExe(t, root)
			e.spawnBackground = func(context.Context, ...string) error { return errFake }
			assert.Equal(t, "stale", healStale(t.Context(), e, root, "stale", "started"))
		})
	})
}

func Test_runRebuild(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("source が binary と合わなければ、木で作り直し、hash と成功を記録する", func(t *testing.T) {
			t.Parallel()
			root, id := hookTree(t)
			e, b := rebuildEnv(t, root)
			assert.Equal(t, exitOK, runRebuild(t.Context(), []string{"-root", root}, hookpayload.Payload{}, e))
			assert.Equal(t, []string{root}, b.roots)
			assert.Equal(t, buildState{Hash: id, Result: buildOK}, readBuildState(root))
		})

		t.Run("作り直しが落ちれば、hash と失敗を記録して 0", func(t *testing.T) {
			t.Parallel()
			root, id := hookTree(t)
			e, b := rebuildEnv(t, root)
			b.err = errFake
			assert.Equal(t, exitOK, runRebuild(t.Context(), []string{"-root", root}, hookpayload.Payload{}, e))
			assert.Equal(t, buildState{Hash: id, Result: buildFailed}, readBuildState(root))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("走る binary が別の木の binary なら、どちらの木も作り直さず、何も書かない", func(t *testing.T) {
			t.Parallel()
			project, _ := hookTree(t)
			other, _ := hookTree(t)
			e, b := rebuildEnv(t, other)
			assert.Equal(t, exitOK, runRebuild(t.Context(), []string{"-root", project}, hookpayload.Payload{}, e))
			assert.Empty(t, b.roots)
			assert.NoDirExists(t, filepath.Join(project, "tmp"), "-root の木に何も書かない")
			assert.NoFileExists(t, filepath.Join(other, filepath.FromSlash(buildStateRel)))
		})

		t.Run("source が既に binary に合えば作り直さない", func(t *testing.T) {
			t.Parallel()
			root, id := hookTree(t)
			e, b := rebuildEnv(t, root)
			e.buildID = id
			runRebuild(t.Context(), []string{"-root", root}, hookpayload.Payload{}, e)
			assert.Empty(t, b.roots)
		})

		t.Run("同じ hash で失敗していれば作り直さない", func(t *testing.T) {
			t.Parallel()
			root, id := hookTree(t)
			e, b := rebuildEnv(t, root)
			require.NoError(t, writeBuildState(root, buildState{Hash: id, Result: buildFailed}))
			runRebuild(t.Context(), []string{"-root", root}, hookpayload.Payload{}, e)
			assert.Empty(t, b.roots)
		})

		t.Run("手で打った build が走っていれば（印が在れば）作り直さず、失敗も記録しない", func(t *testing.T) {
			t.Parallel()
			root, _ := hookTree(t)
			e, b := rebuildEnv(t, root)
			require.NoError(t, os.WriteFile(filepath.Join(root, filepath.FromSlash(buildRunningRel)), nil, 0o600))
			runRebuild(t.Context(), []string{"-root", root}, hookpayload.Payload{}, e)
			assert.Empty(t, b.roots)
			assert.Equal(t, buildState{}, readBuildState(root))
		})

		t.Run("作り直しが落ちた後に別の build の印が在れば、その build に拒まれたとみて失敗を記録しない", func(t *testing.T) {
			t.Parallel()
			root, _ := hookTree(t)
			e, _ := rebuildEnv(t, root)
			called := false
			e.build = func(context.Context, string) error {
				called = true
				require.NoError(t, os.WriteFile(filepath.Join(root, filepath.FromSlash(buildRunningRel)), nil, 0o600))

				return errFake
			}
			runRebuild(t.Context(), []string{"-root", root}, hookpayload.Payload{}, e)
			assert.True(t, called, "作り直しを試みた")
			assert.Equal(t, buildState{}, readBuildState(root))
		})

		t.Run("錠を別の作り直しが持っていれば作り直さない", func(t *testing.T) {
			t.Parallel()
			root, _ := hookTree(t)
			e, b := rebuildEnv(t, root)
			unlock, ok := tryLock(filepath.Join(root, filepath.FromSlash(buildLockRel)))
			require.True(t, ok)
			defer unlock()
			runRebuild(t.Context(), []string{"-root", root}, hookpayload.Payload{}, e)
			assert.Empty(t, b.roots)
		})

		for name, args := range map[string][]string{
			"-root が無い": nil,
			"-root が空":  {"-root", ""},
			"余分な引数がある":  {"-root", "x", "y"},
			"知らない flag": {"-x"},
		} {
			t.Run("引数の誤り（"+name+"）なら作り直さず 0", func(t *testing.T) {
				t.Parallel()
				root, _ := hookTree(t)
				e, b := rebuildEnv(t, root)
				assert.Equal(t, exitOK, runRebuild(t.Context(), args, hookpayload.Payload{}, e))
				assert.Empty(t, b.roots)
			})
		}
	})
}

func Test_tryLock(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		p := filepath.Join(t.TempDir(), "lock")
		unlock, ok := tryLock(p)
		require.True(t, ok)
		unlock()
		unlock, ok = tryLock(p)
		require.True(t, ok, "外した後は取り直せる")
		unlock()
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("持ち主がいれば待たずに false", func(t *testing.T) {
			t.Parallel()
			p := filepath.Join(t.TempDir(), "lock")
			unlock, ok := tryLock(p)
			require.True(t, ok)
			defer unlock()
			_, ok = tryLock(p)
			assert.False(t, ok)
		})

		t.Run("開けなければ false", func(t *testing.T) {
			t.Parallel()
			_, ok := tryLock(filepath.Join(t.TempDir(), "missing", "lock"))
			assert.False(t, ok)
		})
	})
}

func Test_buildTree(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		if _, err := exec.LookPath("make"); err != nil {
			t.Skip("make が PATH に無いので、作り直しの起動を確かめられない")
		}
		root := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(root, "tmp", "bin"), 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(root, "Makefile"), []byte(buildTarget+":\n\t@echo built-in-$(CURDIR)\n"), 0o600))
		require.NoError(t, buildTree(t.Context(), root))
		log, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(buildLogRel)))
		require.NoError(t, err)
		assert.Contains(t, string(log), "built-in-", "木の直下で target を走らせ、出力をログへ書く")
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("target が落ちれば誤り", func(t *testing.T) {
			t.Parallel()
			if _, err := exec.LookPath("make"); err != nil {
				t.Skip("make が PATH に無いので、作り直しの起動を確かめられない")
			}
			root := t.TempDir()
			require.NoError(t, os.MkdirAll(filepath.Join(root, "tmp", "bin"), 0o750))
			require.Error(t, buildTree(t.Context(), root))
		})

		t.Run("期限を過ぎれば recipe の子まで止め、build の印を外す", func(t *testing.T) {
			t.Parallel()
			if _, err := exec.LookPath("make"); err != nil {
				t.Skip("make が PATH に無いので、作り直しの起動を確かめられない")
			}
			root := t.TempDir()
			bin := filepath.Join(root, "tmp", "bin")
			require.NoError(t, os.MkdirAll(bin, 0o750))
			// recipe は印を置き、孤児になりうる子（sleep の後に late を書く）を走らせて待つ。
			recipe := buildTarget + ":\n\t@touch tmp/bin/.agent-hook.build.running; (sleep 2; touch late) & touch ready; wait\n"
			require.NoError(t, os.WriteFile(filepath.Join(root, filepath.FromSlash(buildPrevRel)), []byte("prev"), 0o600))
			require.NoError(t, os.WriteFile(filepath.Join(root, filepath.FromSlash(binaryRel)), []byte("half"), 0o600))
			require.NoError(t, os.WriteFile(filepath.Join(root, "Makefile"), []byte(recipe), 0o600))
			require.Error(t, buildStopped(t, root, filepath.Join(root, "ready")))
			assert.NoFileExists(t, filepath.Join(root, filepath.FromSlash(buildRunningRel)))
			got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(binaryRel)))
			require.NoError(t, err)
			assert.Equal(t, "prev", string(got), "build の前の binary を戻す")
			time.Sleep(3 * time.Second)
			assert.NoFileExists(t, filepath.Join(root, "late"), "make だけでなく recipe の子も止める")
		})

		t.Run("期限の後でも、印が後から置き直されていれば（手の build のもの）binary と印に触れない", func(t *testing.T) {
			t.Parallel()
			if _, err := exec.LookPath("make"); err != nil {
				t.Skip("make が PATH に無いので、作り直しの起動を確かめられない")
			}
			root := t.TempDir()
			require.NoError(t, os.MkdirAll(filepath.Join(root, "tmp", "bin"), 0o750))
			require.NoError(t, os.WriteFile(filepath.Join(root, filepath.FromSlash(buildPrevRel)), []byte("prev"), 0o600))
			require.NoError(t, os.WriteFile(filepath.Join(root, filepath.FromSlash(binaryRel)), []byte("manual"), 0o600))
			// recipe は、起動より先の時刻（手の build が後から置き直した印）を印に付けて待つ。
			recipe := buildTarget + ":\n\t@touch -t 203001010000 tmp/bin/.agent-hook.build.running; touch ready; sleep 5\n"
			require.NoError(t, os.WriteFile(filepath.Join(root, "Makefile"), []byte(recipe), 0o600))
			require.Error(t, buildStopped(t, root, filepath.Join(root, "ready")))
			got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(binaryRel)))
			require.NoError(t, err)
			assert.Equal(t, "manual", string(got))
			assert.FileExists(t, filepath.Join(root, filepath.FromSlash(buildRunningRel)))
		})

		t.Run("期限の前に hash を埋め込んだ binary の build を終えていれば、前の binary へ戻さず、build の印を外す", func(t *testing.T) {
			t.Parallel()
			if _, err := exec.LookPath("make"); err != nil {
				t.Skip("make が PATH に無いので、作り直しの起動を確かめられない")
			}
			root := builtTree(t)
			bin := filepath.Join(root, filepath.FromSlash(binaryRel))
			want, err := os.ReadFile(bin)
			require.NoError(t, err)
			require.NoError(t, os.Rename(bin, filepath.Join(root, "built")))
			require.NoError(t, os.WriteFile(bin, []byte("prev"), 0o600))
			prev := filepath.Join(root, filepath.FromSlash(buildPrevRel))
			require.NoError(t, os.WriteFile(prev, []byte("prev"), 0o600))
			// recipe は、印を置き、前の binary を新しい binary に替えてから、終わらずに待つ。
			recipe := buildTarget + ":\n\t@touch tmp/bin/.agent-hook.build.running; mv -f built " + binaryRel + "; touch ready; sleep 5\n"
			require.NoError(t, os.WriteFile(filepath.Join(root, "Makefile"), []byte(recipe), 0o600))
			require.Error(t, buildStopped(t, root, filepath.Join(root, "ready")))
			got, err := os.ReadFile(bin)
			require.NoError(t, err)
			assert.True(t, bytes.Equal(want, got), "作り終えた binary を残す")
			assert.FileExists(t, prev)
			assert.NoFileExists(t, filepath.Join(root, filepath.FromSlash(buildRunningRel)))
		})

		t.Run("ログを開けなければ誤り", func(t *testing.T) {
			t.Parallel()
			require.Error(t, buildTree(t.Context(), t.TempDir()))
		})
	})
}

func Test_runFetchRelease(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		var got []string
		e := env{fetch: func(_ context.Context, root string) error { got = append(got, root); return errFake }}
		assert.Equal(t, exitOK, runFetchRelease(t.Context(), []string{"-root", "/r"}, hookpayload.Payload{}, e), "fetch の誤りも黙って 0")
		assert.Equal(t, []string{"/r"}, got)
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		for name, args := range map[string][]string{"-root が無い": nil, "余分な引数がある": {"-root", "/r", "x"}} {
			called := false
			e := env{fetch: func(context.Context, string) error { called = true; return nil }}
			assert.Equal(t, exitOK, runFetchRelease(t.Context(), args, hookpayload.Payload{}, e), name)
			assert.False(t, called, name)
		}
	})
}

// fetchWorld は、手元の bare の origin（release/v1.0.0 と topic を持つ）を指す clone を作り、clone の直下と、clone の外の
// git を起動する関数を返します。上の木を見つけないよう、GIT_CEILING_DIRECTORIES を一時の置き場に掛ける。
func fetchWorld(t *testing.T) (string, func(dir string, args ...string) string) {
	t.Helper()
	base := t.TempDir()
	git := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CEILING_DIRECTORIES="+base)
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))

		return string(out)
	}
	src := filepath.Join(base, "src")
	require.NoError(t, os.MkdirAll(src, 0o750))
	git(src, "init", "-q", "-b", "release/v1.0.0")
	git(src, "commit", "-q", "--allow-empty", "-m", "a")
	git(src, "branch", "topic")
	origin := filepath.Join(base, "origin.git")
	git(base, "clone", "-q", "--bare", src, origin)
	clone := filepath.Join(base, "clone")
	git(base, "clone", "-q", origin, clone)
	git(src, "commit", "-q", "--allow-empty", "-m", "b")
	git(src, "push", "-q", origin, "release/v1.0.0", "topic")

	return clone, git
}

func Test_fetchRelease(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		clone, git := fetchWorld(t)
		refs := func() string {
			return git(clone, "for-each-ref", "--format=%(refname) %(if)%(symref)%(then)%(symref)%(else)%(objectname)%(end)")
		}
		before, head, status := refs(), git(clone, "rev-parse", "HEAD"), git(clone, "status", "--porcelain")
		require.NoError(t, fetchRelease(t.Context(), clone))
		after := refs()
		assert.NotEqual(t, before, after, "release の線の ref を取り直す")
		for _, pair := range [][2]string{{after, before}, {before, after}} {
			for _, line := range strings.Split(strings.TrimSpace(pair[0]), "\n") {
				if !strings.HasPrefix(line, "refs/remotes/origin/release/") {
					assert.Contains(t, pair[1], line, "release の線の ref のほかは足さず、消さず、動かさない")
				}
			}
		}
		assert.Equal(t, head, git(clone, "rev-parse", "HEAD"), "HEAD を動かさない")
		assert.Equal(t, status, git(clone, "status", "--porcelain"), "作業ツリーと index に触れない")
		assert.NoFileExists(t, filepath.Join(clone, ".git", "FETCH_HEAD"), "FETCH_HEAD を書かない")
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		clone, git := fetchWorld(t)
		git(clone, "remote", "remove", "origin")
		require.Error(t, fetchRelease(t.Context(), clone), "origin の無い木では誤り")
	})
}

func Test_spawnBackground(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		bin := filepath.Join(root, filepath.FromSlash(binaryRel))
		require.NoError(t, os.MkdirAll(filepath.Dir(bin), 0o750))
		fakeexec.Write(t, bin, "#!/bin/sh\ntouch \"$PWD/ran-$1\"\n", 0o700)
		require.NoError(t, spawnBackground(t.Context(), "x", "-root", root))
		require.Eventually(t, func() bool {
			_, err := os.Stat(filepath.Join(root, "ran-x"))

			return err == nil
		}, 10*time.Second, 10*time.Millisecond, "木の binary を、木の直下で起動する")
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, spawnBackground(t.Context(), "x"), errSpawnArgs)
		require.ErrorIs(t, spawnBackground(t.Context(), "x", "-y", "/r"), errSpawnArgs)
		require.ErrorIs(t, spawnBackground(t.Context(), "x", "-root", "rel"), errSpawnArgs, "相対の木は子で二重に解かれる")
		require.Error(t, spawnBackground(t.Context(), "x", "-root", t.TempDir()), "木に binary が無い")
	})
}

func Test_startedSession(t *testing.T) {
	t.Parallel()

	for source, want := range map[string]bool{"startup": true, "resume": true, "clear": false, "compact": false, "": false} {
		assert.Equal(t, want, startedSession(source), source)
	}
}

func Test_building(t *testing.T) {
	t.Parallel()

	marker := func(t *testing.T, age time.Duration) string {
		t.Helper()
		root, _ := hookTree(t)
		ownExe(t, root)
		p := filepath.Join(root, filepath.FromSlash(buildRunningRel))
		require.NoError(t, os.WriteFile(p, nil, 0o600))
		at := time.Now().Add(-age)
		require.NoError(t, os.Chtimes(p, at, at))

		return root
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		assert.True(t, building(marker(t, rebuildTimeout-time.Minute)), "上限の内の印は走っている")
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		assert.False(t, building(marker(t, rebuildTimeout+time.Minute)), "上限を過ぎた印は、落ちた build の残り")
		root, _ := hookTree(t)
		assert.False(t, building(root), "印が無い")
	})
}

func Test_ownMarker(t *testing.T) {
	t.Parallel()

	put := func(t *testing.T, at time.Time) string {
		t.Helper()
		root := t.TempDir()
		p := filepath.Join(root, filepath.FromSlash(buildRunningRel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o750))
		require.NoError(t, os.WriteFile(p, nil, 0o600))
		require.NoError(t, os.Chtimes(p, at, at))

		return root
	}
	start := time.Now()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		assert.True(t, ownMarker(put(t, start.Add(time.Second)), start), "起動の直後に置いた印は自分のもの")
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		assert.False(t, ownMarker(put(t, start.Add(markerGrace+time.Second)), start), "後から置き直された印は別の build のもの")
		assert.False(t, ownMarker(t.TempDir(), start), "印が無い")
	})
}

// builtTree は、source の hash を ldflags で埋め込んで build した本物の binary を置いた木を建て、その直下を返します。
func builtTree(t *testing.T) string {
	t.Helper()
	root, id := hookTree(t)
	src := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(src, "go.mod"), []byte("module x\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(src, "main.go"), []byte("package main\n\nvar buildID string\n\nfunc main() { println(buildID) }\n"), 0o600))
	cmd := exec.CommandContext(t.Context(), "go", "build", "-ldflags", "-X main.buildID="+id, "-o", filepath.Join(root, filepath.FromSlash(binaryRel)), ".") //nolint:gosec // G204: 引数は固定の option と、テストの木の path
	cmd.Dir = src
	// GOFLAGS（環境と、go env -w のファイル）の -trimpath は ldflags の記録を消し、-modfile と GOWORK は別の module を指しうる。
	cmd.Env = append(os.Environ(), "GOENV=off", "GOFLAGS=", "GOWORK=off")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))

	return root
}

func Test_builtFresh(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		root := builtTree(t)
		assert.True(t, builtFresh(t.Context(), root), "今の source の hash を埋め込んで build を終えている")
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		assert.True(t, builtFresh(ctx, root), "期限の後に呼ばれるので、切れた ctx でも hash を計算する")
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("hash を埋め込まずに build した本物の binary なら偽", func(t *testing.T) {
			t.Parallel()
			root, _ := hookTree(t)
			exe, err := os.Executable()
			require.NoError(t, err)
			b, err := os.ReadFile(exe)
			require.NoError(t, err)
			bin := filepath.Join(root, filepath.FromSlash(binaryRel))
			require.NoError(t, os.MkdirAll(filepath.Dir(bin), 0o750))
			require.NoError(t, os.WriteFile(bin, b, 0o700)) //nolint:gosec // G306: テストの binary の置き場
			assert.False(t, builtFresh(t.Context(), root), "今の source の hash を計算して答える binary でも、埋め込んでいなければ build を終えていない")
		})

		t.Run("build の後に source が変わっていれば偽", func(t *testing.T) {
			t.Parallel()
			root := builtTree(t)
			require.NoError(t, os.WriteFile(filepath.Join(root, "scripts", "go.mod"), []byte("module y\n"), 0o600))
			assert.False(t, builtFresh(t.Context(), root))
		})

		t.Run("実行形式でなければ偽", func(t *testing.T) {
			t.Parallel()
			root, _ := hookTree(t)
			bin := filepath.Join(root, filepath.FromSlash(binaryRel))
			require.NoError(t, os.MkdirAll(filepath.Dir(bin), 0o750))
			require.NoError(t, os.WriteFile(bin, []byte("half"), 0o600))
			assert.False(t, builtFresh(t.Context(), root))
		})
	})
}

func Test_embeddedID(t *testing.T) {
	t.Parallel()

	setting := func(v string) *debug.BuildInfo {
		return &debug.BuildInfo{Settings: []debug.BuildSetting{{Key: "CGO_ENABLED", Value: "0"}, {Key: "-ldflags", Value: v}}}
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "ab12", embeddedID(setting("-X main.buildID=ab12")))
		assert.Equal(t, "ab12", embeddedID(setting("-s -X=main.buildID=ab12 -w")))
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, embeddedID(setting("-s -w")), "埋め込んでいない")
		assert.Empty(t, embeddedID(setting("-X main.buildID=")), "空の値")
		assert.Empty(t, embeddedID(&debug.BuildInfo{}), "-ldflags が無い")
	})
}

// buildStopped は、木 root で buildTree を走らせ、recipe が started を置いた（走り出した）のを見てから取り消し、buildTree の誤りを
// 返します。期限の長さで待たないので、重い機械でも recipe が走る前に止めることはない。
func buildStopped(t *testing.T, root, started string) error {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- buildTree(ctx, root) }()
	require.Eventually(t, func() bool {
		_, err := os.Stat(started)

		return err == nil
	}, 30*time.Second, 10*time.Millisecond, "recipe が走り出さない")
	cancel()

	return <-done
}
