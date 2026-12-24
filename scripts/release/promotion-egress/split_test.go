package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_unionAllowed(t *testing.T) {
	t.Parallel()

	base := treeFacts{allowed: map[string]allowance{
		"a": {hosts: []string{"x.example.com", "y.example.com"}},
		"b": {hosts: []string{"y.example.com", "z.example.com"}},
		"c": {hosts: []string{"w.example.com"}, audit: true},
	}}

	t.Run("job の許可の宛先の和を、重ねずに現れた順で返す", func(t *testing.T) {
		t.Parallel()
		hosts, audit := unionAllowed(base, []string{"a", "b"})
		assert.Equal(t, []string{"x.example.com", "y.example.com", "z.example.com"}, hosts)
		assert.False(t, audit)
	})

	t.Run("どれかの job が audit なら audit を真にする", func(t *testing.T) {
		t.Parallel()
		hosts, audit := unionAllowed(base, []string{"a", "c"})
		assert.Equal(t, []string{"x.example.com", "y.example.com", "w.example.com"}, hosts)
		assert.True(t, audit)
	})

	t.Run("job が無ければ空で、audit は偽", func(t *testing.T) {
		t.Parallel()
		hosts, audit := unionAllowed(base, nil)
		assert.Empty(t, hosts)
		assert.False(t, audit)
	})
}

func Test_treeBlobs(t *testing.T) {
	t.Parallel()

	t.Run("通常のファイルの blob の項目を、path ごとの mode とハッシュにする", func(t *testing.T) {
		t.Parallel()
		got, err := treeBlobs("S", []byte("100644 blob aaaa\ta/b.tf\x00100755 blob bbbb\tx.sh\x00"))
		require.NoError(t, err)
		assert.Equal(t, map[string][2]string{"a/b.tf": {"100644", "aaaa"}, "x.sh": {"100755", "bbbb"}}, got)
	})

	t.Run("blob でない項目、通常のファイルでない mode、読めない項目は errTree を返す", func(t *testing.T) {
		t.Parallel()
		for _, raw := range []string{"160000 commit aaaa\tsub\x00", "120000 blob aaaa\tlink\x00", "100644 blob aaaa a\x00", ""} {
			_, err := treeBlobs("S", []byte(raw))
			require.ErrorIs(t, err, errTree, raw)
		}
	})
}

func Test_matchBlob(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.tf"), []byte("x\n"), 0o600))
	root, err := os.OpenRoot(dir)
	require.NoError(t, err)
	t.Cleanup(func() { _ = root.Close() })
	es, err := fs.ReadDir(root.FS(), ".")
	require.NoError(t, err)
	require.Len(t, es, 1)
	d := es[0]
	hash := blobHash([]byte("x\n"), 40)

	t.Run("一覧に在り、mode とハッシュが一致すれば誤りなし", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, matchBlob(root, "S", "a.tf", d, map[string][2]string{"a.tf": {"100644", hash}}))
	})

	t.Run("一覧に無いか、mode かハッシュが違えば errTree を返す", func(t *testing.T) {
		t.Parallel()
		for _, want := range []map[string][2]string{
			{},
			{"a.tf": {"100755", hash}},
			{"a.tf": {"100644", blobHash([]byte("y\n"), 40)}},
		} {
			require.ErrorIs(t, matchBlob(root, "S", "a.tf", d, want), errTree)
		}
	})
}
