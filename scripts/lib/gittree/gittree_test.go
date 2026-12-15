package gittree

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// tarOf の各項目は名前と内容の組です。内容が空ならディレクトリ、先頭が "->" なら残りをリンク先とする symlink になります。
func tarOf(t *testing.T, entries ...[2]string) []byte {
	t.Helper()

	var b bytes.Buffer
	w := tar.NewWriter(&b)
	for _, e := range entries {
		h := &tar.Header{Name: e[0], Mode: 0o644, Typeflag: tar.TypeReg, Size: int64(len(e[1]))}
		switch {
		case e[1] == "":
			h.Typeflag, h.Size, h.Mode = tar.TypeDir, 0, 0o755
		case strings.HasPrefix(e[1], "->"):
			h.Typeflag, h.Size, h.Linkname = tar.TypeSymlink, 0, strings.TrimPrefix(e[1], "->")
		}
		require.NoError(t, w.WriteHeader(h))
		if h.Typeflag == tar.TypeReg {
			_, err := w.Write([]byte(e[1]))
			require.NoError(t, err)
		}
	}
	require.NoError(t, w.Close())

	return b.Bytes()
}

// withGlobalHeader は、git archive が先頭に置く pax の global header を body の tar の前へ足します。
func withGlobalHeader(t *testing.T, body []byte) []byte {
	t.Helper()

	var b bytes.Buffer
	w := tar.NewWriter(&b)
	require.NoError(t, w.WriteHeader(&tar.Header{Typeflag: tar.TypeXGlobalHeader, Name: "pax_global_header", PAXRecords: map[string]string{"comment": "0123456789abcdef"}}))
	require.NoError(t, w.Flush())

	return append(b.Bytes(), body...)
}

func TestUntar(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("ディレクトリと通常のファイルを置く", func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			require.NoError(t, Untar(tarOf(t, [2]string{"env/", ""}, [2]string{"env/a.tf", "x"}), dir))
			raw, err := os.ReadFile(filepath.Join(dir, "env", "a.tf"))
			require.NoError(t, err)
			assert.Equal(t, "x", string(raw))
		})

		t.Run("git archive の global header を読み飛ばして、ファイルを置く", func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			require.NoError(t, Untar(withGlobalHeader(t, tarOf(t, [2]string{"a.tf", "x"})), dir))
			got, err := os.ReadFile(filepath.Join(dir, "a.tf"))
			require.NoError(t, err)
			assert.Equal(t, "x", string(got))
		})

		t.Run("親のディレクトリの行が無くても置く", func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			require.NoError(t, Untar(tarOf(t, [2]string{"a/b/c.tf", "y"}), dir))
			assert.FileExists(t, filepath.Join(dir, "a", "b", "c.tf"))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, data := range map[string]func(t *testing.T) []byte{
			"外を指す名前":           func(t *testing.T) []byte { return tarOf(t, [2]string{"../x", "y"}) },
			"絶対パス":             func(t *testing.T) []byte { return tarOf(t, [2]string{"/x", "y"}) },
			"symlink":          func(t *testing.T) []byte { return tarOf(t, [2]string{"a", "->/etc/passwd"}) },
			"ファイルが無い":          func(t *testing.T) []byte { return tarOf(t, [2]string{"env/", ""}) },
			"tar として読めない":      func(*testing.T) []byte { return []byte("not a tar") },
			"同じ名前が2度在る":        func(t *testing.T) []byte { return tarOf(t, [2]string{"a", "x"}, [2]string{"a", "y"}) },
			"global header だけ": func(t *testing.T) []byte { return withGlobalHeader(t, tarOf(t)) },
			"ファイルの本文が途中で切れている": func(t *testing.T) []byte {
				full := tarOf(t, [2]string{"a.tf", strings.Repeat("x", 2048)})

				return full[:512+100]
			},
		} {
			t.Run(name+"なら落とす", func(t *testing.T) {
				t.Parallel()
				require.ErrorIs(t, Untar(data(t), t.TempDir()), ErrTree)
			})
		}
	})
}

func Test_writeEntry(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	require.NoError(t, err)
	t.Cleanup(func() { _ = root.Close() })

	require.NoError(t, writeEntry(root, "a", strings.NewReader("x"), 0o755))
	info, err := os.Stat(filepath.Join(dir, "a"))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o700), info.Mode().Perm(), "group と other の権限を落とす")

	require.ErrorIs(t, writeEntry(root, "a", strings.NewReader("y"), 0o644), ErrTree, "同じ名前を2度書かない")
}

func Test_mkdirAllIn(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	require.NoError(t, err)
	t.Cleanup(func() { _ = root.Close() })

	require.NoError(t, mkdirAllIn(root, filepath.Join("a", "b")))
	assert.DirExists(t, filepath.Join(dir, "a", "b"))
	require.NoError(t, mkdirAllIn(root, filepath.Join("a", "b")), "在るディレクトリは作り直さない")
	require.NoError(t, mkdirAllIn(root, "."))
	require.ErrorIs(t, mkdirAllIn(root, ".."), ErrTree, "根の外へ出ない")
}
