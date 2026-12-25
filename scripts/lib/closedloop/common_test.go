package closedloop

import (
	"os"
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

// repoAndTree は、git のリポジトリと、その linked worktree の直下を返します。
func repoAndTree(t *testing.T) (repo, tree string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	repo, tree = filepath.Join(root, "repo"), filepath.Join(root, "tree")
	runGit(t, root, "init", "-q", repo)
	runGit(t, repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null",
		"commit", "-q", "--allow-empty", "-m", "x")
	runGit(t, repo, "worktree", "add", "-q", "--detach", tree)
	return repo, tree
}

func TestOpen(t *testing.T) {
	t.Parallel()
	repo, tree := repoAndTree(t)
	require.NoError(t, os.MkdirAll(filepath.Join(tree, ".agents/closed-loop"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(tree, ConfigFile), []byte(testConfig), 0o600))
	st, err := Open(t.Context(), repo)
	require.NoError(t, err)
	require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "startup", ""), false))
	other, err := Open(t.Context(), tree)
	require.NoError(t, err)
	require.NoError(t, other.Mark("s1", "commitAt"))
	assert.Len(t, windows(t, st)[0].Marks["commitAt"], 1, "worktree からの打刻が、本体で開いた窓に入る")
	_, err = Open(t.Context(), t.TempDir())
	require.ErrorIs(t, err, ErrStore)
}

func TestCommonDir(t *testing.T) {
	repo, tree := repoAndTree(t)
	other, _ := repoAndTree(t)
	// post-commit の hook の中と同じに、外側の git の位置が環境にある。
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	for _, dir := range []string{repo, tree} {
		got, err := CommonDir(t.Context(), dir)
		require.NoError(t, err)
		assert.Equal(t, filepath.Join(repo, ".git"), got)
	}
	_, err := CommonDir(t.Context(), t.TempDir())
	require.ErrorIs(t, err, ErrStore)
}
