package docrouter

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/testenv"
)

func tree(t *testing.T, files ...string) string {
	t.Helper()
	root := t.TempDir()
	for _, f := range files {
		p := filepath.Join(root, filepath.FromSlash(f))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o700))
		require.NoError(t, os.WriteFile(p, []byte("x\n"), 0o600))
	}

	return root
}

func TestResolve(t *testing.T) {
	t.Parallel()

	routes := []Route{
		{Glob: "env/*/identity/main.tf", Docs: []string{"docs/adr/b.md"}},
		{Glob: "env/*", Docs: []string{"docs/adr/a.md", "docs/adr/b.md"}},
	}

	t.Run("最も近い README の後に、当たった行の文書を宣言の順に、重ねずに返す", func(t *testing.T) {
		t.Parallel()
		root := tree(t, "README.md", "env/README.md", "env/dev/identity/main.tf")
		got, err := Resolve(root, "env/dev/identity/main.tf", routes)
		require.NoError(t, err)
		assert.Equal(t, []string{"env/README.md", "docs/adr/b.md", "docs/adr/a.md"}, got)
	})

	t.Run("まだ無いファイルとディレクトリでも、上へ辿って README を返す", func(t *testing.T) {
		t.Parallel()
		root := tree(t, "README.md")
		got, err := Resolve(root, "new/deep/x.tf", routes)
		require.NoError(t, err)
		assert.Equal(t, []string{"README.md"}, got)
	})

	t.Run("README がどこにも無く、表にも当たらなければ空", func(t *testing.T) {
		t.Parallel()
		got, err := Resolve(t.TempDir(), "a/b.tf", routes)
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("./ を付けたパスも同じに読む", func(t *testing.T) {
		t.Parallel()
		root := tree(t, "README.md")
		got, err := Resolve(root, "./env/x.tf", routes)
		require.NoError(t, err)
		assert.Equal(t, []string{"README.md", "docs/adr/a.md", "docs/adr/b.md"}, got)
	})

	t.Run("木の外を指すパスは ErrPath", func(t *testing.T) {
		t.Parallel()
		for _, p := range []string{"/etc/passwd", "../x", "a/../../x"} {
			_, err := Resolve(t.TempDir(), p, routes)
			require.ErrorIs(t, err, ErrPath, p)
		}
	})
}

func Test_nearestReadme(t *testing.T) {
	t.Parallel()

	t.Run("ディレクトリの README.md は README ではない", func(t *testing.T) {
		t.Parallel()
		root := tree(t, "README.md")
		require.NoError(t, os.MkdirAll(filepath.Join(root, "a", "README.md"), 0o700))
		got, ok, err := nearestReadme(root, "a/x.tf")
		require.NoError(t, err)
		require.True(t, ok)
		assert.Equal(t, "README.md", got)
	})

	t.Run("直下のファイルは直下の README", func(t *testing.T) {
		t.Parallel()
		root := tree(t, "README.md")
		got, ok, err := nearestReadme(root, "mise.toml")
		require.NoError(t, err)
		require.True(t, ok)
		assert.Equal(t, "README.md", got)
	})

	t.Run("親がファイルの道も、無いものとして上へ進む", func(t *testing.T) {
		t.Parallel()
		root := tree(t, "README.md", "a")
		got, ok, err := nearestReadme(root, "a/b/x.tf")
		require.NoError(t, err)
		require.True(t, ok)
		assert.Equal(t, "README.md", got)
	})

	t.Run("symlink の README と、symlink のディレクトリの下の README は数えない", func(t *testing.T) {
		t.Parallel()
		root := tree(t, "README.md", "real/README.md", "a/x.tf")
		require.NoError(t, os.Symlink(filepath.Join(root, "real", "README.md"), filepath.Join(root, "a", "README.md")))
		require.NoError(t, os.Symlink(filepath.Join(root, "real"), filepath.Join(root, "b")))
		for _, p := range []string{"a/x.tf", "b/x.tf"} {
			got, ok, err := nearestReadme(root, p)
			require.NoError(t, err, p)
			require.True(t, ok, p)
			assert.Equal(t, "README.md", got, p)
		}
	})

	t.Run("下の段を調べられなければ、上の README を返さずにエラー", func(t *testing.T) {
		t.Parallel()
		testenv.RequireNonRoot(t, "root はディレクトリの権限を無視する")
		root := tree(t, "README.md", "a/x.tf")
		require.NoError(t, os.Chmod(filepath.Join(root, "a"), 0o000))
		t.Cleanup(func() { _ = os.Chmod(filepath.Join(root, "a"), 0o700) })
		_, ok, err := nearestReadme(root, "a/x.tf")
		require.ErrorIs(t, err, fs.ErrPermission)
		assert.False(t, ok)
		_, err = Resolve(root, "a/x.tf", nil)
		require.ErrorIs(t, err, fs.ErrPermission)
	})
}
