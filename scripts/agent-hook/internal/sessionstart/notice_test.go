package sessionstart

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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

	t.Run("git のリポジトリでなければ、checkout を不明とし理由を書く", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "checkout=不明（git のリポジトリを読めません）", Notice(t.Context(), t.TempDir()))
	})

	t.Run("期限が切れていれば、待たずに理由を返す", func(t *testing.T) {
		t.Parallel()
		root, _ := gitRepo(t)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		assert.True(t, strings.HasPrefix(Notice(ctx, root), "checkout=不明（"), Notice(ctx, root))
	})
}

// TestNotice_外側のgit環境 は、hook が渡す GIT_DIR・GIT_INDEX_FILE を継いでも、指定した木を読むことを固定します。
// t.Setenv を使うので並行にしない。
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
}

// fakeGit は、照会の先頭の語ごとに出力とエラーを返す gitFunc です。
func fakeGit(out map[string]string, fail map[string]bool) gitFunc {
	return func(_ context.Context, _ string, args ...string) (string, error) {
		if fail[args[0]] {
			return "", xerrors.New("git の失敗")
		}

		return out[args[0]], nil
	}
}

func Test_notice(t *testing.T) {
	t.Parallel()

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

	t.Run("5行を欄に読み、パスの空白を保つ", func(t *testing.T) {
		t.Parallel()
		st, err := readState(t.Context(), "", fakeGit(map[string]string{"rev-parse": "/a b/.git\n/a b/.git\n/a b\nfalse\ntopic\n"}, nil))
		require.NoError(t, err)
		assert.Equal(t, state{gitDir: "/a b/.git", commonDir: "/a b/.git", top: "/a b", head: "topic"}, st)
	})

	for name, out := range map[string]string{
		"空の出力":     "",
		"行が足りない":   "/a/.git\n/a/.git\n/a\nfalse\n",
		"浅いかが読めない": "/a/.git\n/a/.git\n/a\nmaybe\ntopic\n",
		"HEAD が空":  "/a/.git\n/a/.git\n/a\nfalse\n\n",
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

	t.Run("branch の上なら名前を返し、git を呼ばない", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "branch=topic", branchField(t.Context(), "", state{head: "topic"}, fakeGit(nil, map[string]bool{"rev-parse": true})))
	})

	t.Run("detached なら短い SHA を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "detached=abc1234", branchField(t.Context(), "", state{head: "HEAD"}, fakeGit(map[string]string{"rev-parse": "abc1234\n"}, nil)))
	})

	t.Run("detached の SHA を読めなければ、branch と言わず不明と書く", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "detached=不明（HEAD を読めません）", branchField(t.Context(), "", state{head: "HEAD"}, fakeGit(nil, map[string]bool{"rev-parse": true})))
	})
}

func Test_baseLine(t *testing.T) {
	t.Parallel()

	t.Run("版は数で比べ、hotfix の線と版でない名前は base にしない", func(t *testing.T) {
		t.Parallel()
		root, _ := gitRepo(t)
		refs := "refs/remotes/origin/release/v1.9.0\nrefs/remotes/origin/release/v1.10.0\nrefs/remotes/origin/hotfix/v9.0.0\nrefs/remotes/origin/release/notaversion\n"
		got, err := baseLine(t.Context(), "", root, fakeGit(map[string]string{"for-each-ref": refs}, nil))
		require.NoError(t, err)
		assert.Equal(t, "release/v1.10.0", got)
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
		_, _, err := counts(t.Context(), "", "release/v1.0.0", true, fakeGit(map[string]string{"rev-list": "2\t1\n"}, nil))
		require.ErrorIs(t, err, ErrShallow)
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

func Test_isolatedEnv(t *testing.T) {
	t.Parallel()

	t.Run("env の照会の結果をそのまま返す", func(t *testing.T) {
		t.Parallel()
		got, err := isolatedEnv(t.Context(), func([]string) ([]string, error) { return []string{"A=1"}, nil })
		require.NoError(t, err)
		assert.Equal(t, []string{"A=1"}, got)
	})

	t.Run("env の照会が止まっても、期限で戻る", func(t *testing.T) {
		t.Parallel()
		block := make(chan struct{})
		t.Cleanup(func() { close(block) })
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err := isolatedEnv(ctx, func([]string) ([]string, error) { <-block; return nil, nil })
		require.ErrorIs(t, err, context.Canceled)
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
