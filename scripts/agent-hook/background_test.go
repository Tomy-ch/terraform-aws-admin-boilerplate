package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/agent-hook/internal/hookpayload"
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

		t.Run("木の binary が走っていれば、作り直しを切り離して起動し、起動したことを返す", func(t *testing.T) {
			t.Parallel()
			root, _ := hookTree(t)
			e, r, _, _ := hookEnv(root, "stale")
			e.executable = ownExe(t, root)
			assert.Equal(t, msgRebuildStarted, healStale(t.Context(), e, root))
			assert.Equal(t, [][]string{{"rebuild", "-root", root}}, r.background)
		})

		t.Run("失敗の記録が別の hash なら、起動する", func(t *testing.T) {
			t.Parallel()
			root, _ := hookTree(t)
			e, r, _, _ := hookEnv(root, "stale")
			e.executable = ownExe(t, root)
			require.NoError(t, writeBuildState(root, buildState{Hash: "old", Result: buildFailed}))
			assert.Equal(t, msgRebuildStarted, healStale(t.Context(), e, root))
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
			assert.Equal(t, msgRebuildFailed, healStale(t.Context(), e, root))
			assert.Empty(t, r.background)
		})

		t.Run("走る binary が別の木の binary なら、起動せず空", func(t *testing.T) {
			t.Parallel()
			root, _ := hookTree(t)
			other, _ := hookTree(t)
			e, r, _, _ := hookEnv(root, "stale")
			e.executable = ownExe(t, other)
			assert.Empty(t, healStale(t.Context(), e, root))
			assert.Empty(t, r.background)
		})

		t.Run("起動に失敗すれば空", func(t *testing.T) {
			t.Parallel()
			root, _ := hookTree(t)
			e, _, _, _ := hookEnv(root, "stale")
			e.executable = ownExe(t, root)
			e.spawnBackground = func(context.Context, ...string) error { return errFake }
			assert.Empty(t, healStale(t.Context(), e, root))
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

func Test_fetchRelease(t *testing.T) {
	t.Parallel()

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		require.Error(t, fetchRelease(t.Context(), t.TempDir()), "origin の無い木では誤り")
	})
}

func Test_spawnBackground(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, spawnBackground(t.Context(), "-test.run=^$"))
	})
}

func Test_startedSession(t *testing.T) {
	t.Parallel()

	for source, want := range map[string]bool{"startup": true, "resume": true, "clear": false, "compact": false, "": false} {
		assert.Equal(t, want, startedSession(source), source)
	}
}

func Test_withHeal(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "a", withHeal("a", ""))
	assert.Equal(t, "a b", withHeal("a", "b"))
}
