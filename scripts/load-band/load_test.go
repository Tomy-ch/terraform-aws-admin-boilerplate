package main

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/fakeexec"
	"terraform-aws-boilerplate/scripts/lib/testenv"
)

func Test_resolveBand(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		load float64
		cpus int
		ok   bool
		want band
	}{
		{"使用率 0.75 の直前は normal", 11.99, 16, true, bandNormal},
		{"使用率 0.75 ちょうどは limited", 12, 16, true, bandLimited},
		{"使用率 1 の直前は limited", 15.99, 16, true, bandLimited},
		{"使用率 1 ちょうどは defer", 16, 16, true, bandDefer},
		{"使用率 1 を超えれば defer", 246, 16, true, bandDefer},
		{"load 0 は normal", 0, 16, true, bandNormal},
		{"1 CPU で load 1 は defer", 1, 1, true, bandDefer},
		{"読めなければ load が高くても normal", 246, 16, false, bandNormal},
		{"CPU の数が 0 なら normal", 246, 0, true, bandNormal},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, resolveBand(tc.load, tc.cpus, tc.ok))
		})
	}
}

func Test_jobsFor(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		cpus   int
		active int
		want   int
	}{
		{"CPU に余裕があっても上限 2", 16, 6, 2},
		{"CPU ÷ worktree が 1 なら 1", 16, 16, 1},
		{"worktree が CPU より多くても 1 を下回らない", 16, 479, 1},
		{"worktree が 0 なら 1 として割る", 16, 0, 2},
		{"数えられなければ 1", 16, -1, 1},
		{"CPU の数が 0 なら 1", 0, 1, 1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, jobsFor(tc.cpus, tc.active))
		})
	}
}

func Test_readLoad(t *testing.T) {
	t.Parallel()

	noSysctl := func() ([]byte, error) { return nil, errors.New("sysctl を呼ぶべきでない") }

	t.Run("darwin は sysctl の出力を読む", func(t *testing.T) {
		t.Parallel()

		got, err := readLoad("darwin", func() ([]byte, error) { return []byte("{ 6.94 7.43 9.82 }\n"), nil }, "")
		require.NoError(t, err)
		assert.InDelta(t, 6.94, got, 1e-9)
	})

	t.Run("darwin で sysctl が落ちれば誤り", func(t *testing.T) {
		t.Parallel()

		boom := errors.New("boom")
		_, err := readLoad("darwin", func() ([]byte, error) { return nil, boom }, "")
		require.ErrorIs(t, err, boom)
	})

	t.Run("linux は procFile を読む", func(t *testing.T) {
		t.Parallel()

		p := filepath.Join(t.TempDir(), "loadavg")
		require.NoError(t, os.WriteFile(p, []byte("16.00 7.43 9.82 3/1200 4567\n"), 0o644))

		got, err := readLoad("linux", noSysctl, p)
		require.NoError(t, err)
		assert.InDelta(t, 16, got, 1e-9)
	})

	t.Run("linux で procFile が無ければ誤り", func(t *testing.T) {
		t.Parallel()

		_, err := readLoad("linux", noSysctl, filepath.Join(t.TempDir(), "missing"))
		require.ErrorIs(t, err, fs.ErrNotExist)
	})

	t.Run("壊れた出力は誤り", func(t *testing.T) {
		t.Parallel()

		_, err := readLoad("darwin", func() ([]byte, error) { return []byte(""), nil }, "")
		require.ErrorIs(t, err, errLoadFormat)
	})

	t.Run("ほかの OS は誤り", func(t *testing.T) {
		t.Parallel()

		_, err := readLoad("windows", noSysctl, "")
		require.ErrorIs(t, err, errLoadUnsupported)
	})
}

// PATH を差し替えるので、ケースは並行に走らせない（t.Setenv）。
func Test_sysctlLoad(t *testing.T) {
	fake := func(t *testing.T, body string) string {
		t.Helper()

		dir := t.TempDir()
		fakeexec.Write(t, filepath.Join(dir, "sysctl"), "#!/bin/sh\n"+body+"\n", 0o755)
		t.Setenv("PATH", dir)

		return dir
	}

	t.Run("sysctl を -n vm.loadavg で起動し、その出力を返す", func(t *testing.T) {
		dir := fake(t, `printf '%s\n' "$*" > "${0%/*}/args"; echo '{ 6.94 7.43 9.82 }'`)

		out, err := sysctlLoad()
		require.NoError(t, err)
		assert.Equal(t, "{ 6.94 7.43 9.82 }\n", string(out))

		args, err := readUnder(dir, "args")
		require.NoError(t, err)
		assert.Equal(t, "-n vm.loadavg\n", string(args))
	})

	t.Run("sysctl が非ゼロで終われば誤り", func(t *testing.T) {
		fake(t, "exit 1")

		var exitErr *exec.ExitError
		_, err := sysctlLoad()
		require.ErrorAs(t, err, &exitErr)
	})
}

func Test_parseLoad(t *testing.T) {
	t.Parallel()

	ok := []struct {
		name string
		in   string
		want float64
	}{
		{"sysctl の形の先頭を読む", "{ 6.94 7.43 9.82 }\n", 6.94},
		{"/proc/loadavg の形の先頭を読む", "16.00 7.43 9.82 3/1200 4567\n", 16},
		{"0 を読む", "{ 0.00 0.00 0.00 }", 0},
	}

	for _, tc := range ok {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := parseLoad(tc.in)
			require.NoError(t, err)
			assert.InDelta(t, tc.want, got, 1e-9)
		})
	}

	bad := []struct {
		name string
		in   string
	}{
		{"空は誤り", ""},
		{"括弧だけは誤り", "{ }"},
		{"数でなければ誤り", "{ abc 1 2 }"},
		{"負の値は誤り", "-1 0 0"},
		{"NaN は誤り", "NaN 0 0"},
		{"無限大は誤り", "+Inf 0 0"},
	}

	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := parseLoad(tc.in)
			require.ErrorIs(t, err, errLoadFormat)
		})
	}
}

// repoFixture は、主の .git と linked worktree の管理領域を持つリポジトリを作り、主の checkout の root を返します。
func repoFixture(t *testing.T, linked ...string) (root, common string) {
	t.Helper()

	root = t.TempDir()
	common = filepath.Join(root, ".git")
	require.NoError(t, os.MkdirAll(common, 0o755))

	for _, name := range linked {
		require.NoError(t, os.MkdirAll(filepath.Join(common, "worktrees", name), 0o755))
	}

	return root, common
}

// touch は、path を作り、mtime を at にします。
func touch(t *testing.T, path string, at time.Time) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, nil, 0o644))
	require.NoError(t, os.Chtimes(path, at, at))
}

func Test_countActive(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	t.Run("窓の内の index だけを、主と linked の両方から数える", func(t *testing.T) {
		t.Parallel()

		root, common := repoFixture(t, "a", "b", "c", "d")
		touch(t, filepath.Join(common, "index"), now.Add(-time.Minute))
		touch(t, filepath.Join(common, "worktrees", "a", "index"), now.Add(-activeWindow))
		touch(t, filepath.Join(common, "worktrees", "b", "index"), now.Add(-activeWindow-time.Second))
		touch(t, filepath.Join(common, "worktrees", "c", "index"), now.Add(time.Minute))
		// d は index を持たない（動いていないものとして数える）。

		got, err := countActive(root, now)
		require.NoError(t, err)
		assert.Equal(t, 3, got, "主・窓の端ちょうどの a・未来の c の3件。窓の外の b と index の無い d は数えない")
	})

	window := []struct {
		name string
		at   time.Time
		want int
	}{
		{"窓の端の1秒内側は数える", now.Add(-activeWindow + time.Second), 1},
		{"窓の端ちょうどは数える", now.Add(-activeWindow), 1},
		{"窓の端の1秒外側は数えない", now.Add(-activeWindow - time.Second), 0},
	}

	for _, tc := range window {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			root, common := repoFixture(t)
			touch(t, filepath.Join(common, "index"), tc.at)

			got, err := countActive(root, now)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}

	t.Run("worktree が無く主の index も無ければ 0 件", func(t *testing.T) {
		t.Parallel()

		root, _ := repoFixture(t)

		got, err := countActive(root, now)
		require.NoError(t, err)
		assert.Equal(t, 0, got)
	})

	t.Run("linked worktree の root からも同じリポジトリを数える", func(t *testing.T) {
		t.Parallel()

		_, common := repoFixture(t, "w", "v")
		touch(t, filepath.Join(common, "index"), now)
		touch(t, filepath.Join(common, "worktrees", "w", "index"), now)
		touch(t, filepath.Join(common, "worktrees", "v", "index"), now)
		require.NoError(t, os.WriteFile(filepath.Join(common, "worktrees", "w", "commondir"), []byte("../..\n"), 0o644))

		wt := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: "+filepath.Join(common, "worktrees", "w")+"\n"), 0o644))

		got, err := countActive(wt, now)
		require.NoError(t, err)
		assert.Equal(t, 3, got, "commondir を辿って、主・w・v の共有の側を全部数える")
	})

	t.Run(".git が無ければ誤り", func(t *testing.T) {
		t.Parallel()

		_, err := countActive(t.TempDir(), now)
		require.ErrorIs(t, err, fs.ErrNotExist)
	})

	t.Run("worktree の一覧が読めなければ誤り", func(t *testing.T) {
		t.Parallel()

		root, common := repoFixture(t)
		require.NoError(t, os.WriteFile(filepath.Join(common, "worktrees"), nil, 0o644))

		_, err := countActive(root, now)
		require.ErrorIs(t, err, syscall.ENOTDIR)
	})

	t.Run("index が読めなければ誤り", func(t *testing.T) {
		t.Parallel()

		root, common := repoFixture(t, "x")
		// index の置き場がファイルなので、その下の index の stat は ENOTDIR で落ちる。
		testenv.RemoveUnder(t, common, "worktrees/x")
		require.NoError(t, os.WriteFile(filepath.Join(common, "worktrees", "x"), nil, 0o644))

		_, err := countActive(root, now)
		require.ErrorIs(t, err, syscall.ENOTDIR)
	})
}

func Test_commonDir(t *testing.T) {
	t.Parallel()

	t.Run(".git がディレクトリならそれ自身", func(t *testing.T) {
		t.Parallel()

		root, common := repoFixture(t)

		got, err := commonDir(root)
		require.NoError(t, err)
		assert.Equal(t, common, got)
	})

	t.Run("相対の gitdir と相対の commondir を辿る", func(t *testing.T) {
		t.Parallel()

		base := t.TempDir()
		admin := filepath.Join(base, "repo", ".git", "worktrees", "w")
		require.NoError(t, os.MkdirAll(admin, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(admin, "commondir"), []byte("../..\n"), 0o644))

		wt := filepath.Join(base, "wt")
		require.NoError(t, os.MkdirAll(wt, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: ../repo/.git/worktrees/w\n"), 0o644))

		got, err := commonDir(wt)
		require.NoError(t, err)
		assert.Equal(t, filepath.Join(base, "repo", ".git"), got)
	})

	t.Run("commondir が無ければ gitdir 自身", func(t *testing.T) {
		t.Parallel()

		base := t.TempDir()
		gitdir := filepath.Join(base, "g")
		require.NoError(t, os.MkdirAll(gitdir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(base, ".git"), []byte("gitdir: "+gitdir), 0o644))

		got, err := commonDir(base)
		require.NoError(t, err)
		assert.Equal(t, gitdir, got)
	})

	t.Run("gitdir の指し先が無ければ誤り（0件と読ませない）", func(t *testing.T) {
		t.Parallel()

		base := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(base, ".git"), []byte("gitdir: "+filepath.Join(base, "missing")), 0o644))

		_, err := commonDir(base)
		require.ErrorIs(t, err, fs.ErrNotExist)
	})

	t.Run("空の gitdir: は誤り", func(t *testing.T) {
		t.Parallel()

		base := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(base, ".git"), []byte("gitdir:  \n"), 0o644))

		_, err := commonDir(base)
		require.ErrorIs(t, err, errGitPointer)
	})

	t.Run("空の commondir は誤り（gitdir 自身と読ませない）", func(t *testing.T) {
		t.Parallel()

		base := t.TempDir()
		gitdir := filepath.Join(base, "g")
		require.NoError(t, os.MkdirAll(gitdir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(gitdir, "commondir"), []byte("\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(base, ".git"), []byte("gitdir: "+gitdir), 0o644))

		_, err := commonDir(base)
		require.ErrorIs(t, err, errGitPointer)
	})

	t.Run("commondir の指し先が無ければ誤り（0件と読ませない）", func(t *testing.T) {
		t.Parallel()

		base := t.TempDir()
		gitdir := filepath.Join(base, "g")
		require.NoError(t, os.MkdirAll(gitdir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(gitdir, "commondir"), []byte("../missing\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(base, ".git"), []byte("gitdir: "+gitdir), 0o644))

		_, err := commonDir(base)
		require.ErrorIs(t, err, fs.ErrNotExist)
	})

	t.Run(".git が通常のファイルでもディレクトリでもなければ、読まずに誤り", func(t *testing.T) {
		t.Parallel()

		base := t.TempDir()
		require.NoError(t, syscall.Mkfifo(filepath.Join(base, ".git"), 0o644))

		_, err := commonDir(base)
		require.ErrorIs(t, err, errNotRegular)
	})

	t.Run("gitdir: で始まらなければ誤り", func(t *testing.T) {
		t.Parallel()

		base := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(base, ".git"), []byte("something else"), 0o644))

		_, err := commonDir(base)
		require.ErrorIs(t, err, errGitPointer)
	})

	t.Run("commondir が読めなければ誤り", func(t *testing.T) {
		t.Parallel()

		base := t.TempDir()
		gitdir := filepath.Join(base, "g")
		require.NoError(t, os.MkdirAll(filepath.Join(gitdir, "commondir"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(base, ".git"), []byte("gitdir: "+gitdir), 0o644))

		_, err := commonDir(base)
		require.ErrorIs(t, err, errNotRegular)
	})

	t.Run(".git が無ければ誤り", func(t *testing.T) {
		t.Parallel()

		_, err := commonDir(t.TempDir())
		require.ErrorIs(t, err, fs.ErrNotExist)
	})
}

func Test_requireDir(t *testing.T) {
	t.Parallel()

	t.Run("ディレクトリなら nil", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, requireDir(t.TempDir()))
	})

	t.Run("ファイルなら誤り", func(t *testing.T) {
		t.Parallel()

		p := filepath.Join(t.TempDir(), "f")
		require.NoError(t, os.WriteFile(p, nil, 0o644))
		require.ErrorIs(t, requireDir(p), errGitPointer)
	})

	t.Run("無ければ誤り", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, requireDir(filepath.Join(t.TempDir(), "missing")), fs.ErrNotExist)
	})
}

func Test_readRegular(t *testing.T) {
	t.Parallel()

	t.Run("通常のファイルを読む", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "f"), []byte("gitdir: x"), 0o644))

		got, err := readRegular(dir, "f", maxPointer)
		require.NoError(t, err)
		assert.Equal(t, "gitdir: x", string(got))
	})

	t.Run("上限ちょうどは読み、1バイト超えれば誤り", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "ok"), make([]byte, maxPointer), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "big"), make([]byte, maxPointer+1), 0o644))

		got, err := readRegular(dir, "ok", maxPointer)
		require.NoError(t, err)
		assert.Len(t, got, maxPointer)

		_, err = readRegular(dir, "big", maxPointer)
		require.ErrorIs(t, err, errNotRegular)
	})

	t.Run("FIFO は読まずに誤り", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		require.NoError(t, syscall.Mkfifo(filepath.Join(dir, "p"), 0o644))

		_, err := readRegular(dir, "p", maxPointer)
		require.ErrorIs(t, err, errNotRegular)
	})

	t.Run("symlink は辿らずに誤り", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "f"), []byte("x"), 0o644))
		require.NoError(t, os.Symlink("f", filepath.Join(dir, "l")))

		_, err := readRegular(dir, "l", maxPointer)
		require.ErrorIs(t, err, errNotRegular)
	})

	t.Run("無ければ ErrNotExist", func(t *testing.T) {
		t.Parallel()

		_, err := readRegular(t.TempDir(), "missing", maxPointer)
		require.ErrorIs(t, err, fs.ErrNotExist)
	})

	t.Run("dir が無ければ誤り", func(t *testing.T) {
		t.Parallel()

		_, err := readRegular(filepath.Join(t.TempDir(), "missing"), "f", maxPointer)
		require.ErrorIs(t, err, fs.ErrNotExist)
	})
}

func Test_readUnder(t *testing.T) {
	t.Parallel()

	t.Run("dir の中のファイルを読む", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "f"), []byte("x"), 0o644))

		got, err := readUnder(dir, "f")
		require.NoError(t, err)
		assert.Equal(t, "x", string(got))
	})

	t.Run("dir の外へは辿らない", func(t *testing.T) {
		t.Parallel()

		base := t.TempDir()
		dir := filepath.Join(base, "in")
		require.NoError(t, os.MkdirAll(dir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(base, "out"), []byte("x"), 0o644))

		_, err := readUnder(dir, "../out")
		require.Error(t, err)
	})

	t.Run("dir が無ければ誤り", func(t *testing.T) {
		t.Parallel()

		_, err := readUnder(filepath.Join(t.TempDir(), "missing"), "f")
		require.ErrorIs(t, err, fs.ErrNotExist)
	})
}

func Test_resolveFrom(t *testing.T) {
	t.Parallel()

	t.Run("相対なら base からのパス", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, filepath.Join("/a", "b", "c"), resolveFrom("/a/b", "c"))
	})

	t.Run("絶対ならそのまま整える", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "/x/y", resolveFrom("/a", "/x/./y"))
	})
}
