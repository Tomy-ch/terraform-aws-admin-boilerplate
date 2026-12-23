package main

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/checksdecl"
)

func Test_ciCovers(t *testing.T) {
	t.Parallel()

	t.Run("paths に当たる変更があれば走り、workflow を返す", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		writeDecl(t, root, testChecks, "go-test.yaml", "terraform-gates.yaml")

		ok, wf, err := ciCovers(root, "terraform-gates", []string{"docs/a.md", "usecases/x/main.tf"})
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, "terraform-gates.yaml", wf)
	})

	t.Run("paths に当たる変更が無ければ走らない", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		writeDecl(t, root, testChecks, "go-test.yaml", "terraform-gates.yaml")

		ok, wf, err := ciCovers(root, "terraform-gates", []string{"docs/a.md", "scripts/a.go"})
		require.NoError(t, err)
		assert.False(t, ok)
		assert.Equal(t, "terraform-gates.yaml", wf)
	})

	t.Run("変更が0件なら走らない", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		writeDecl(t, root, testChecks, "go-test.yaml", "terraform-gates.yaml")

		ok, _, err := ciCovers(root, "go-test", nil)
		require.NoError(t, err)
		assert.False(t, ok)
	})

	t.Run("paths が空の検査は常に走る", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		writeDecl(t, root, `{"checks": [{"name": "go-test", "workflow": "go-test.yaml", "paths": [], "scope": "tree", "required": true}]}`, "go-test.yaml")

		ok, _, err := ciCovers(root, "go-test", nil)
		require.NoError(t, err)
		assert.True(t, ok)
	})

	t.Run("宣言に検査が無ければ誤り", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		writeDecl(t, root, testChecks, "go-test.yaml", "terraform-gates.yaml")

		_, _, err := ciCovers(root, "tf-lint", []string{"usecases/x/main.tf"})
		require.ErrorIs(t, err, errCheckUndeclared)
	})

	t.Run("宣言のファイルが無ければ誤り", func(t *testing.T) {
		t.Parallel()

		_, _, err := ciCovers(t.TempDir(), "go-test", []string{"scripts/a.go"})
		require.ErrorIs(t, err, fs.ErrNotExist)
	})

	t.Run("宣言を解釈できなければ誤り", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		writeDecl(t, root, `{"checks": [{"name": "go-test"}]}`, "go-test.yaml")

		_, _, err := ciCovers(root, "go-test", []string{"scripts/a.go"})
		require.ErrorIs(t, err, checksdecl.ErrDecl)
	})

	t.Run("workflow のファイルが無ければ誤り", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		writeDecl(t, root, testChecks, "terraform-gates.yaml")

		_, _, err := ciCovers(root, "go-test", []string{"scripts/a.go"})
		require.ErrorIs(t, err, errWorkflowMissing)
	})

	t.Run("宣言が symlink なら辿らずに誤り", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		writeDecl(t, root, testChecks, "go-test.yaml")
		decl := filepath.Join(root, ".github", "settings", "checks.json")
		require.NoError(t, os.Rename(decl, filepath.Join(root, "real.json")))
		require.NoError(t, os.Symlink("../../real.json", decl))

		_, _, err := ciCovers(root, "go-test", []string{"scripts/a.go"})
		require.ErrorIs(t, err, errNotRegular)
	})

	t.Run("workflow が symlink なら辿らずに誤り", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		writeDecl(t, root, testChecks, "terraform-gates.yaml")
		require.NoError(t, os.Symlink("terraform-gates.yaml", filepath.Join(root, ".github", "workflows", "go-test.yaml")))

		_, _, err := ciCovers(root, "go-test", []string{"scripts/a.go"})
		require.ErrorIs(t, err, errWorkflowMissing)
	})

	t.Run("workflow がディレクトリなら誤り", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		writeDecl(t, root, testChecks, "terraform-gates.yaml")
		require.NoError(t, os.MkdirAll(filepath.Join(root, ".github", "workflows", "go-test.yaml"), 0o755))

		_, _, err := ciCovers(root, "go-test", []string{"scripts/a.go"})
		require.ErrorIs(t, err, errWorkflowMissing)
	})
}

func Test_lstatUnder(t *testing.T) {
	t.Parallel()

	t.Run("symlink を辿らずにその情報を返す", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(root, "f"), nil, 0o644))
		require.NoError(t, os.Symlink("f", filepath.Join(root, "l")))

		info, err := lstatUnder(root, "l")
		require.NoError(t, err)
		assert.Equal(t, os.ModeSymlink, info.Mode()&os.ModeSymlink)
	})

	t.Run("root の外へは辿らない", func(t *testing.T) {
		t.Parallel()

		base := t.TempDir()
		root := filepath.Join(base, "root")
		require.NoError(t, os.MkdirAll(root, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(base, "out"), nil, 0o644))

		_, err := lstatUnder(root, "../out")
		require.Error(t, err)
	})

	t.Run("root が無ければ誤り", func(t *testing.T) {
		t.Parallel()

		_, err := lstatUnder(filepath.Join(t.TempDir(), "missing"), "f")
		require.ErrorIs(t, err, fs.ErrNotExist)
	})
}

// gitIn は、dir で git を起動し、失敗したらテストを落とします。
func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()

	out, err := exec.CommandContext(context.Background(), "git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	require.NoError(t, err, string(out))
}

// GIT_INDEX_FILE を差し替えるケースがあるので、親は並行に走らせない（t.Setenv）。
func Test_stagedFiles(t *testing.T) {
	t.Run("hook が渡す GIT_INDEX_FILE の一時の index を読む（`git commit <path>` の形）", func(t *testing.T) {
		dir := t.TempDir()
		gitIn(t, dir, "init", "-q")
		gitIn(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "--allow-empty", "-m", "init")
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "scripts"), 0o755))
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "usecases"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "scripts", "a.go"), []byte("x"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "usecases", "x.tf"), []byte("x"), 0o644))
		// 通常の index には scripts/a.go を、一時の index には usecases/x.tf だけを置く。
		gitIn(t, dir, "add", "scripts/a.go")

		tmpIndex := filepath.Join(t.TempDir(), "index")
		cmd := exec.CommandContext(context.Background(), "git", "-C", dir, "add", "usecases/x.tf")
		cmd.Env = append(os.Environ(), "GIT_INDEX_FILE="+tmpIndex)
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))

		t.Setenv("GIT_INDEX_FILE", tmpIndex)

		got, err := stagedFiles(dir)
		require.NoError(t, err)
		assert.Equal(t, []string{"usecases/x.tf"}, got)
	})

	t.Run("index と HEAD の差のファイルを、空白を含む名前も含めて返す", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		gitIn(t, dir, "init", "-q")
		gitIn(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "--allow-empty", "-m", "init")
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "usecases"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "usecases", "a b.tf"), []byte("x"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "unstaged.md"), []byte("x"), 0o644))
		gitIn(t, dir, "add", "usecases/a b.tf")

		got, err := stagedFiles(dir)
		require.NoError(t, err)
		assert.Equal(t, []string{"usecases/a b.tf"}, got)
	})

	t.Run("改名は元と先の両方を返す", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		gitIn(t, dir, "init", "-q")
		require.NoError(t, os.MkdirAll(filepath.Join(dir, ".github", "settings"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, ".github", "settings", "checks.json"), []byte(testChecks), 0o644))
		gitIn(t, dir, "add", ".")
		gitIn(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "-m", "init")
		gitIn(t, dir, "mv", ".github/settings/checks.json", "moved.json")

		got, err := stagedFiles(dir)
		require.NoError(t, err)
		assert.ElementsMatch(t, []string{".github/settings/checks.json", "moved.json"}, got)
	})

	t.Run("何も staged していなければ0件", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		gitIn(t, dir, "init", "-q")
		gitIn(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "--allow-empty", "-m", "init")

		got, err := stagedFiles(dir)
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("リポジトリでなければ誤り", func(t *testing.T) {
		t.Parallel()

		_, err := stagedFiles(t.TempDir())
		require.Error(t, err)
	})
}
