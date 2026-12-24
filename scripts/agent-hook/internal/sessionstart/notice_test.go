package sessionstart

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
	"terraform-aws-boilerplate/scripts/lib/fakeexec"
	"terraform-aws-boilerplate/scripts/lib/gitenv"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const branchesJSON = `{
	"deploy": [
		{ "branch": "production", "env": "prd", "from": ["release/"], "release_base": true }
	],
	"lines": { "release": "release/", "hotfix": "hotfix/" },
	"line_version": "v<major>.<minor>.<patch>",
	"revert": "revert/"
}
`

// gitRepo は、分岐の宣言を持つ1 commit のリポジトリを作り、root と git を打つ関数を返します。
func gitRepo(t *testing.T) (string, func(args ...string) string) {
	t.Helper()

	return gitRepoAt(t, t.TempDir())
}

// gitRepoAt は、gitRepo を root に作ります。
func gitRepoAt(t *testing.T, root string) (string, func(args ...string) string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(root, 0o700))
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", append([]string{"-c", "core.hooksPath=/dev/null",
			"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))

		return strings.TrimSpace(string(out))
	}
	git("init", "-q", "-b", "topic")
	require.NoError(t, os.MkdirAll(filepath.Join(root, ".github", "settings"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(root, ".github", "settings", "branches.json"), []byte(branchesJSON), 0o600))
	git("add", "-A")
	git("commit", "-q", "-m", "init")

	return root, git
}

func TestNotice(t *testing.T) {
	t.Parallel()

	t.Run("main の checkout で、base との前後の数を出す", func(t *testing.T) {
		t.Parallel()
		root, git := gitRepo(t)
		base := git("rev-parse", "HEAD")
		git("commit", "-q", "--allow-empty", "-m", "a")
		git("update-ref", "refs/remotes/origin/release/v1.0.0", base)

		assert.Equal(t, "checkout=main branch=topic base=origin/release/v1.0.0（ローカル参照） 進み=1 遅れ=0", Notice(t.Context(), root))
	})

	t.Run("main の checkout が base より遅れていれば、その意味を言う1文を添える", func(t *testing.T) {
		t.Parallel()
		root, git := gitRepo(t)
		git("commit", "-q", "--allow-empty", "-m", "a")
		git("update-ref", "refs/remotes/origin/release/v1.0.0", git("rev-parse", "HEAD"))
		git("reset", "-q", "--hard", "HEAD~1")

		assert.Equal(t, "checkout=main branch=topic base=origin/release/v1.0.0（ローカル参照） 進み=0 遅れ=1\n"+
			"本体の checkout が origin/release/v1.0.0 より 1 commit 遅れています。この checkout から起動した窓の hook は、遅れた source の規則で判定します。本体を進めるのは所有者です。",
			Notice(t.Context(), root))
	})

	t.Run("空白を含む場所でも、linked worktree と detached を見分ける", func(t *testing.T) {
		t.Parallel()
		_, git := gitRepoAt(t, filepath.Join(t.TempDir(), "My Projects", "repo"))
		head := git("rev-parse", "HEAD")
		git("update-ref", "refs/remotes/origin/release/v1.0.0", head)
		wt := filepath.Join(t.TempDir(), "my wt")
		git("worktree", "add", "-q", "--detach", wt, head)

		assert.Equal(t, "checkout=worktree detached="+git("rev-parse", "--short", "HEAD")+
			" base=origin/release/v1.0.0（ローカル参照） 進み=0 遅れ=0", Notice(t.Context(), wt))
	})

	t.Run("浅い履歴では差を数えず、理由を書く", func(t *testing.T) {
		t.Parallel()
		root, git := gitRepo(t)
		git("commit", "-q", "--allow-empty", "-m", "a")
		git("branch", "release/v1.0.0")
		shallow := filepath.Join(t.TempDir(), "shallow")
		git("clone", "-q", "--depth", "1", "--no-single-branch", "file://"+root, shallow)

		got := Notice(t.Context(), shallow)
		assert.Equal(t, "checkout=main branch=topic base=origin/release/v1.0.0（ローカル参照） 差=不明（浅い履歴）", got)
	})

	t.Run("分岐の宣言を読めなくても、checkout と branch の欄は残す", func(t *testing.T) {
		t.Parallel()
		root, git := gitRepo(t)
		require.NoError(t, os.Remove(filepath.Join(root, ".github", "settings", "branches.json")))
		git("update-ref", "refs/remotes/origin/release/v1.0.0", git("rev-parse", "HEAD"))

		assert.Equal(t, "checkout=main branch=topic base=不明（.github/settings/branches.json を読めません）", Notice(t.Context(), root))
	})

	t.Run("最初の commit の前の branch でも、checkout と branch の欄を出す", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		cmd := exec.CommandContext(t.Context(), "git", "init", "-q", "-b", "fresh", root)
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
		require.NoError(t, os.MkdirAll(filepath.Join(root, ".github", "settings"), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(root, ".github", "settings", "branches.json"), []byte(branchesJSON), 0o600))

		assert.Equal(t, "checkout=main branch=fresh base=不明（手元にリリースの線の ref がありません）", Notice(t.Context(), root))
	})

	t.Run("git のリポジトリでなければ、checkout を不明とし理由を書く", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "checkout=不明（git のリポジトリを読めません）", Notice(t.Context(), t.TempDir()))
	})

	t.Run("呼び手が取り消していれば、期限切れと言わず取り消しと書く", func(t *testing.T) {
		t.Parallel()
		root, _ := gitRepo(t)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		assert.Equal(t, "checkout=不明（呼び手が取り消しました）", Notice(ctx, root))
	})

}

func Test_noticeWithin(t *testing.T) {
	t.Parallel()

	t.Run("全体の期限を過ぎれば、読めない理由と取り違えず期限切れと書く", func(t *testing.T) {
		t.Parallel()
		root, _ := gitRepo(t)
		assert.Equal(t, "checkout=不明（期限の内に読めません）", noticeWithin(t.Context(), root, time.Nanosecond, gitenv.EnvContext))
	})

	t.Run("env の照会が止まっても、全体の期限で戻る", func(t *testing.T) {
		t.Parallel()
		root, _ := gitRepo(t)
		stuck := func(ctx context.Context, _ []string) ([]string, error) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(5 * time.Second):
				return nil, xerrors.New("期限が env の照会に渡っていない")
			}
		}
		begin := time.Now()
		assert.Equal(t, "checkout=不明（期限の内に読めません）", noticeWithin(t.Context(), root, 10*time.Millisecond, stuck))
		assert.Less(t, time.Since(begin), 2*time.Second)
	})

	t.Run("期限の内なら1行を作る", func(t *testing.T) {
		t.Parallel()
		root, _ := gitRepo(t)
		assert.Equal(t, "checkout=main branch=topic base=不明（手元にリリースの線の ref がありません）", noticeWithin(t.Context(), root, noticeTimeout, gitenv.EnvContext))
	})
}

// TestNotice_外側のgit環境 は t.Setenv を使うので並行にしない。
func TestNotice_外側のgit環境(t *testing.T) {
	t.Run("外側の GIT_DIR と GIT_INDEX_FILE があっても、指定した木を読む", func(t *testing.T) {
		root, git := gitRepo(t)
		git("update-ref", "refs/remotes/origin/release/v1.0.0", git("rev-parse", "HEAD"))
		outer, outerGit := gitRepo(t)
		outerGit("switch", "-q", "-c", "outer-branch")
		t.Setenv("GIT_DIR", filepath.Join(outer, ".git"))
		t.Setenv("GIT_INDEX_FILE", filepath.Join(outer, ".git", "index"))

		assert.Equal(t, "checkout=main branch=topic base=origin/release/v1.0.0（ローカル参照） 進み=0 遅れ=0", Notice(t.Context(), root))
	})

	t.Run("呼び手が設定した GIT_CEILING_DIRECTORIES を保ち、上の別のリポジトリを読まない", func(t *testing.T) {
		outer, _ := gitRepo(t)
		inner := filepath.Join(outer, "plain", "dir")
		require.NoError(t, os.MkdirAll(inner, 0o700))
		t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Join(outer, "plain"))
		assert.Equal(t, "checkout=不明（git のリポジトリを読めません）", Notice(t.Context(), inner))
	})
}

// fakeGit は、照会の先頭の語ごとに出力とエラーを返す gitFunc です。
func fakeGit(out map[string]string, fail map[string]bool) gitFunc {
	return fakeGitErr(out, func(cmd string) error {
		if fail[cmd] {
			return xerrors.New("git の失敗")
		}

		return nil
	})
}

// fakeGitErr は、照会の先頭の語ごとに errFor が返すエラーを返す gitFunc です。
func fakeGitErr(out map[string]string, errFor func(cmd string) error) gitFunc {
	return func(_ context.Context, _ string, args ...string) (string, error) {
		if err := errFor(args[0]); err != nil {
			return "", err
		}

		return out[args[0]], nil
	}
}

// killedErr は、シグナルで殺されたときの *exec.ExitError（終了コード -1）を返します。期限で殺された git と同じ形。
func killedErr(t *testing.T) error {
	t.Helper()
	err := exec.CommandContext(t.Context(), "sh", "-c", "kill -9 $$").Run()
	var ee *exec.ExitError
	require.ErrorAs(t, err, &ee)
	require.Equal(t, -1, ee.ExitCode())

	return xerrors.Wrapf(err, "git")
}

func exitErr(t *testing.T, code int) error {
	t.Helper()
	err := exec.CommandContext(t.Context(), "sh", "-c", "exit "+strconv.Itoa(code)).Run()
	var ee *exec.ExitError
	require.ErrorAs(t, err, &ee)

	return xerrors.Wrapf(err, "git")
}

func Test_notice(t *testing.T) {
	t.Parallel()

	for at, field := range map[string]string{"rev-parse": "checkout=", "symbolic-ref": "branch=", "for-each-ref": "base=", "rev-list": "差="} {
		t.Run(at+" の照会の中で取り消されたら、その欄を読めない理由と取り違えず取り消しと書く", func(t *testing.T) {
			t.Parallel()
			root, _ := gitRepo(t)
			ctx, cancel := context.WithCancel(t.Context())
			t.Cleanup(cancel)
			out := map[string]string{
				"rev-parse":    root + "/.git\n" + root + "/.git\n" + root + "\nfalse\n",
				"symbolic-ref": "topic\n",
				"for-each-ref": "refs/remotes/origin/release/v1.0.0\n",
				"rev-list":     "0\t0\n",
			}
			git := func(_ context.Context, _ string, args ...string) (string, error) {
				if args[0] == at {
					cancel()

					return "", xerrors.New("git の失敗")
				}

				return out[args[0]], nil
			}
			got := notice(ctx, root, git)
			assert.Contains(t, got, field+"不明（呼び手が取り消しました）")
			assert.NotContains(t, got, "読めません")
		})
	}

	t.Run("差を読めなければ 0 で埋めず不明と書く", func(t *testing.T) {
		t.Parallel()
		root, git := gitRepo(t)
		git("update-ref", "refs/remotes/origin/release/v1.0.0", git("rev-parse", "HEAD"))
		failRevList := func(ctx context.Context, dir string, args ...string) (string, error) {
			if args[0] == "rev-list" {
				return "", xerrors.New("git の失敗")
			}

			return runGit(ctx, dir, nil, args...)
		}

		assert.Equal(t, "checkout=main branch=topic base=origin/release/v1.0.0（ローカル参照） 差=不明（git rev-list を読めません）",
			notice(t.Context(), root, failRevList))
	})
}

func Test_readState(t *testing.T) {
	t.Parallel()

	t.Run("4行を欄に読み、パスの空白を保つ", func(t *testing.T) {
		t.Parallel()
		st, err := readState(t.Context(), "", fakeGit(map[string]string{"rev-parse": "/a b/.git\n/a b/.git\n/a b\ntrue\n"}, nil))
		require.NoError(t, err)
		assert.Equal(t, state{gitDir: "/a b/.git", commonDir: "/a b/.git", top: "/a b", shallow: true}, st)
	})

	for name, out := range map[string]string{
		"空の出力":     "",
		"行が足りない":   "/a/.git\n/a/.git\n/a\n",
		"行が多い":     "/a/.git\n/a/.git\n/a\nfalse\nx\n",
		"浅いかが読めない": "/a/.git\n/a/.git\n/a\nmaybe\n",
	} {
		t.Run(name+"なら ErrRepo", func(t *testing.T) {
			t.Parallel()
			_, err := readState(t.Context(), "", fakeGit(map[string]string{"rev-parse": out}, nil))
			require.ErrorIs(t, err, ErrRepo)
		})
	}

	t.Run("git が失敗すれば ErrRepo", func(t *testing.T) {
		t.Parallel()
		_, err := readState(t.Context(), "", fakeGit(nil, map[string]bool{"rev-parse": true}))
		require.ErrorIs(t, err, ErrRepo)
	})
}

func Test_checkoutField(t *testing.T) {
	t.Parallel()

	t.Run("git-dir と common-dir が同じなら main、違えば worktree", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "checkout=main", checkoutField(state{gitDir: "/r/.git/", commonDir: "/r/.git"}))
		assert.Equal(t, "checkout=worktree", checkoutField(state{gitDir: "/r/.git/worktrees/w", commonDir: "/r/.git"}))
	})
}

func Test_branchField(t *testing.T) {
	t.Parallel()

	t.Run("branch の上なら名前を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "branch=topic", branchField(t.Context(), "", fakeGit(map[string]string{"symbolic-ref": "topic\n"}, nil)))
	})

	t.Run("symbolic-ref が終了コード 1 なら detached とし、短い SHA を返す", func(t *testing.T) {
		t.Parallel()
		one := exitErr(t, 1)
		git := fakeGitErr(map[string]string{"rev-parse": "abc1234\n"}, func(cmd string) error {
			if cmd == "symbolic-ref" {
				return one
			}

			return nil
		})
		assert.Equal(t, "detached=abc1234", branchField(t.Context(), "", git))
	})

	t.Run("detached の SHA の照会の中で取り消されたら、読めない理由と取り違えず取り消しと書く", func(t *testing.T) {
		t.Parallel()
		one := exitErr(t, 1)
		ctx, cancel := context.WithCancel(t.Context())
		t.Cleanup(cancel)
		git := func(ctx context.Context, _ string, args ...string) (string, error) {
			if args[0] == "symbolic-ref" {
				return "", one
			}
			cancel()

			return "", ctx.Err()
		}
		assert.Equal(t, "detached=不明（呼び手が取り消しました）", branchField(ctx, "", git))
	})

	t.Run("detached の SHA を読めなければ不明と書く", func(t *testing.T) {
		t.Parallel()
		one := exitErr(t, 1)
		git := fakeGitErr(nil, func(cmd string) error {
			if cmd == "symbolic-ref" {
				return one
			}

			return xerrors.New("git の失敗")
		})
		assert.Equal(t, "detached=不明（HEAD を読めません）", branchField(t.Context(), "", git))
	})

	for name, errFn := range map[string]func(t *testing.T) error{
		"終了コード 128 の失敗": func(t *testing.T) error { return exitErr(t, 128) },
		"終了コード 2 の失敗":   func(t *testing.T) error { return exitErr(t, 2) },
		"期限で殺された git":   killedErr,
		"起動できない失敗":      func(*testing.T) error { return xerrors.New("起動の失敗") },
		"成功だが出力が空":      func(*testing.T) error { return nil },
	} {
		t.Run(name+"を detached と読まず、branch を不明と書く", func(t *testing.T) {
			t.Parallel()
			e := errFn(t)
			git := fakeGitErr(map[string]string{"rev-parse": "abc1234\n"}, func(cmd string) error {
				if cmd == "symbolic-ref" {
					return e
				}

				return nil
			})
			assert.Equal(t, "branch=不明（HEAD の branch を読めません）", branchField(t.Context(), "", git))
		})
	}
}

func Test_baseLine(t *testing.T) {
	t.Parallel()

	for name, refs := range map[string]string{
		"小さい版が先": "refs/remotes/origin/release/v1.9.0\nrefs/remotes/origin/release/v1.10.0\nrefs/remotes/origin/hotfix/v9.0.0\nrefs/remotes/origin/release/notaversion\n",
		"大きい版が先": "refs/remotes/origin/hotfix/v9.0.0\nrefs/remotes/origin/release/v1.10.0\nrefs/remotes/origin/release/notaversion\nrefs/remotes/origin/release/v1.9.0\n",
	} {
		t.Run(name+"でも版を数で比べ、hotfix の線と版でない名前は base にしない", func(t *testing.T) {
			t.Parallel()
			root, _ := gitRepo(t)
			got, err := baseLine(t.Context(), "", root, fakeGit(map[string]string{"for-each-ref": refs}, nil))
			require.NoError(t, err)
			assert.Equal(t, "release/v1.10.0", got)
		})
	}

	t.Run("分岐の宣言が FIFO なら、読まずに ErrDecl", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(root, ".github", "settings"), 0o700))
		require.NoError(t, syscall.Mkfifo(filepath.Join(root, ".github", "settings", "branches.json"), 0o600))
		_, err := baseLine(t.Context(), "", root, fakeGit(nil, nil))
		require.ErrorIs(t, err, ErrDecl)
	})

	t.Run("分岐の宣言を読めなければ ErrDecl", func(t *testing.T) {
		t.Parallel()
		_, err := baseLine(t.Context(), "", t.TempDir(), fakeGit(nil, nil))
		require.ErrorIs(t, err, ErrDecl)
	})

	t.Run("ref を読めなければ ErrRefs", func(t *testing.T) {
		t.Parallel()
		root, _ := gitRepo(t)
		_, err := baseLine(t.Context(), "", root, fakeGit(nil, map[string]bool{"for-each-ref": true}))
		require.ErrorIs(t, err, ErrRefs)
	})

	t.Run("リリースの線の ref が無ければ ErrNoReleaseRef", func(t *testing.T) {
		t.Parallel()
		root, _ := gitRepo(t)
		_, err := baseLine(t.Context(), "", root, fakeGit(map[string]string{"for-each-ref": "refs/remotes/origin/topic\n"}, nil))
		require.ErrorIs(t, err, ErrNoReleaseRef)
	})
}

func Test_readDecl(t *testing.T) {
	t.Parallel()

	t.Run("通常のファイルの宣言を読む", func(t *testing.T) {
		t.Parallel()
		root, _ := gitRepo(t)
		_, err := readDecl(t.Context(), filepath.Join(root, ".github", "settings", "branches.json"), branchdecl.Read)
		require.NoError(t, err)
	})

	t.Run("読み取りが止まっても、期限で戻る", func(t *testing.T) {
		t.Parallel()
		root, _ := gitRepo(t)
		block := make(chan struct{})
		t.Cleanup(func() { close(block) })
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
		t.Cleanup(cancel)
		stuck := func(string) (branchdecl.Branches, error) {
			select {
			case <-block:
			case <-time.After(5 * time.Second):
			}

			return branchdecl.Branches{}, nil
		}
		_, err := readDecl(ctx, filepath.Join(root, ".github", "settings", "branches.json"), stuck)
		require.ErrorIs(t, err, ErrTimeout)
	})

	t.Run("読めなければ ErrDecl", func(t *testing.T) {
		t.Parallel()
		root, _ := gitRepo(t)
		bad := func(string) (branchdecl.Branches, error) {
			return branchdecl.Branches{}, xerrors.New("壊れた宣言")
		}
		_, err := readDecl(t.Context(), filepath.Join(root, ".github", "settings", "branches.json"), bad)
		require.ErrorIs(t, err, ErrDecl)
	})
}

func Test_counts(t *testing.T) {
	t.Parallel()

	t.Run("左右の数を返す", func(t *testing.T) {
		t.Parallel()
		a, b, err := counts(t.Context(), "", "release/v1.0.0", false, fakeGit(map[string]string{"rev-list": "2\t1\n"}, nil))
		require.NoError(t, err)
		assert.Equal(t, []string{"2", "1"}, []string{a, b})
	})

	t.Run("浅い履歴なら git を呼ばず ErrShallow", func(t *testing.T) {
		t.Parallel()
		calls := 0
		git := func(context.Context, string, ...string) (string, error) { calls++; return "2\t1\n", nil }
		_, _, err := counts(t.Context(), "", "release/v1.0.0", true, git)
		require.ErrorIs(t, err, ErrShallow)
		assert.Zero(t, calls)
	})

	for name, out := range map[string]string{"空の出力": "", "1欄": "2\n", "数でない": "a\tb\n"} {
		t.Run("git が成功しても"+name+"なら ErrCount", func(t *testing.T) {
			t.Parallel()
			_, _, err := counts(t.Context(), "", "release/v1.0.0", false, fakeGit(map[string]string{"rev-list": out}, nil))
			require.ErrorIs(t, err, ErrCount)
		})
	}

	t.Run("git が失敗すれば ErrCount", func(t *testing.T) {
		t.Parallel()
		_, _, err := counts(t.Context(), "", "release/v1.0.0", false, fakeGit(nil, map[string]bool{"rev-list": true}))
		require.ErrorIs(t, err, ErrCount)
	})
}

func Test_reason(t *testing.T) {
	t.Parallel()

	t.Run("期限切れなら ErrTimeout、取り消しなら ErrCanceled、どちらでもなければ元のエラー", func(t *testing.T) {
		t.Parallel()
		canceled, cancel := context.WithCancel(t.Context())
		cancel()
		expired, cancel2 := context.WithTimeout(t.Context(), 0)
		t.Cleanup(cancel2)
		require.ErrorIs(t, reason(expired, ErrRepo), ErrTimeout)
		require.ErrorIs(t, reason(canceled, ErrRepo), ErrCanceled)
		require.ErrorIs(t, reason(t.Context(), ErrRepo), ErrRepo)
	})
}

// Test_runGit_止めた子孫 は t.Setenv を使うので並行にしない。
func Test_runGit_止めた子孫(t *testing.T) {
	t.Run("取り消した後、子孫がパイプを開いたままでも戻る", func(t *testing.T) {
		bin := t.TempDir()
		started := filepath.Join(bin, "started")
		fakeexec.Write(t, filepath.Join(bin, "git"), "#!/bin/sh\nsleep 30 &\nsleep 30 &\n: > '"+started+"'\nwait\n", 0o700)
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go func() {
			defer cancel()
			for range 500 {
				if _, err := os.Stat(started); err == nil {
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
		}()

		begin := time.Now()
		_, err := runGit(ctx, t.TempDir(), nil, "rev-parse")
		require.Error(t, err)
		assert.FileExists(t, started)
		assert.Less(t, time.Since(begin), 10*time.Second)
	})
}

func Test_runGit(t *testing.T) {
	t.Parallel()

	t.Run("標準出力を返し、失敗はエラー", func(t *testing.T) {
		t.Parallel()
		root, _ := gitRepo(t)
		out, err := runGit(t.Context(), root, nil, "rev-parse", "--is-inside-work-tree")
		require.NoError(t, err)
		assert.Equal(t, "true\n", out)

		_, err = runGit(t.Context(), t.TempDir(), nil, "rev-parse", "HEAD")
		require.Error(t, err)
	})
}

func Test_mainBehind(t *testing.T) {
	t.Parallel()

	main := state{gitDir: "/r/.git", commonDir: "/r/.git"}
	wt := state{gitDir: "/r/.git/worktrees/w", commonDir: "/r/.git"}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		assert.Contains(t, mainBehind(main, "release/v1.0.0", "3"), "origin/release/v1.0.0 より 3 commit 遅れています")
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, mainBehind(main, "release/v1.0.0", "0"), "遅れていなければ添えない")
		assert.Empty(t, mainBehind(wt, "release/v1.0.0", "3"), "worktree の遅れは本体の遅れではない")
	})
}
