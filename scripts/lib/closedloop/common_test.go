package closedloop

import (
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
}

func TestCommonDir(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	repo, other := filepath.Join(root, "repo"), filepath.Join(root, "other")
	runGit(t, root, "init", "-q", repo)
	runGit(t, root, "init", "-q", other)
	runGit(t, repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "x")
	tree := filepath.Join(root, "tree")
	runGit(t, repo, "worktree", "add", "-q", "--detach", tree)
	// post-commit の hook の中と同じに、外側の git の位置が環境にある。
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	for _, dir := range []string{repo, tree} {
		got, err := CommonDir(t.Context(), dir)
		require.NoError(t, err)
		assert.Equal(t, filepath.Join(repo, ".git"), got)
	}
	_, err = CommonDir(t.Context(), root)
	require.ErrorIs(t, err, ErrStore)
}
