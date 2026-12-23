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
	root := t.TempDir()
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

	t.Run("linked worktree と detached を見分ける", func(t *testing.T) {
		t.Parallel()
		_, git := gitRepo(t)
		head := git("rev-parse", "HEAD")
		git("update-ref", "refs/remotes/origin/release/v1.0.0", head)
		wt := filepath.Join(t.TempDir(), "wt")
		git("worktree", "add", "-q", "--detach", wt, head)

		got := Notice(t.Context(), wt)
		assert.True(t, strings.HasPrefix(got, "checkout=worktree detached="), got)
		assert.True(t, strings.HasSuffix(got, "進み=0 遅れ=0"), got)
	})

	t.Run("版は数で比べ、hotfix の線は base にしない", func(t *testing.T) {
		t.Parallel()
		root, git := gitRepo(t)
		head := git("rev-parse", "HEAD")
		for _, l := range []string{"release/v1.9.0", "release/v1.10.0", "hotfix/v9.0.0", "release/notaversion"} {
			git("update-ref", "refs/remotes/origin/"+l, head)
		}

		assert.Contains(t, Notice(t.Context(), root), "base=origin/release/v1.10.0（ローカル参照）")
	})

	t.Run("リリースの線の ref が無ければ、base を不明とし理由を書く", func(t *testing.T) {
		t.Parallel()
		root, _ := gitRepo(t)

		assert.Equal(t, "checkout=main branch=topic base=不明（手元にリリースの線の ref がありません）", Notice(t.Context(), root))
	})

	t.Run("git のリポジトリでなければ、どの欄も不明とし理由を書く", func(t *testing.T) {
		t.Parallel()
		got := Notice(t.Context(), t.TempDir())
		assert.Contains(t, got, "checkout=不明")
		assert.Contains(t, got, "branch=不明")
		assert.Contains(t, got, "base=不明（git のリポジトリを読めません）")
	})
}

func Test_notice(t *testing.T) {
	t.Parallel()

	t.Run("差を読めなければ 0 で埋めず不明と書く", func(t *testing.T) {
		t.Parallel()
		root, git := gitRepo(t)
		git("update-ref", "refs/remotes/origin/release/v1.0.0", git("rev-parse", "HEAD"))
		failRevList := func(ctx context.Context, dir string, args ...string) (string, error) {
			if args[0] == "rev-list" {
				return "", xerrors.New("浅い履歴")
			}

			return runGit(ctx, dir, args...)
		}

		got := notice(t.Context(), root, failRevList)
		assert.Contains(t, got, "差=不明")
		assert.NotContains(t, got, "進み=0")
	})
}

func Test_checkout(t *testing.T) {
	t.Parallel()

	t.Run("git-dir と common-dir が同じなら main", func(t *testing.T) {
		t.Parallel()
		root, _ := gitRepo(t)
		assert.Equal(t, "checkout=main", checkout(t.Context(), root, runGit))
	})
}

func Test_branch(t *testing.T) {
	t.Parallel()

	t.Run("branch の上なら名前を返す", func(t *testing.T) {
		t.Parallel()
		root, _ := gitRepo(t)
		assert.Equal(t, "branch=topic", branch(t.Context(), root, runGit))
	})
}

func Test_baseLine(t *testing.T) {
	t.Parallel()

	t.Run("分岐の宣言を読めなければ理由を返す", func(t *testing.T) {
		t.Parallel()
		root, git := gitRepo(t)
		require.NoError(t, os.Remove(filepath.Join(root, ".github", "settings", "branches.json")))
		git("update-ref", "refs/remotes/origin/release/v1.0.0", git("rev-parse", "HEAD"))
		_, err := baseLine(t.Context(), root, runGit)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "branches.json を読めません")
	})
}

func Test_runGit(t *testing.T) {
	t.Parallel()

	t.Run("標準出力を返し、失敗はエラー", func(t *testing.T) {
		t.Parallel()
		root, _ := gitRepo(t)
		out, err := runGit(t.Context(), root, "rev-parse", "--is-inside-work-tree")
		require.NoError(t, err)
		assert.Equal(t, "true\n", out)

		_, err = runGit(t.Context(), t.TempDir(), "rev-parse", "HEAD")
		require.Error(t, err)
	})
}
