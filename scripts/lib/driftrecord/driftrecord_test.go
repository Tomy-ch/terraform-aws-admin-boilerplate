package driftrecord

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	sha  = strings.Repeat("a", 40)
	tree = strings.Repeat("b", 40)
)

func TestWrite(t *testing.T) {
	t.Parallel()

	t.Run("書いた記録を Read で読み戻す", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "records", "r.json")
		require.NoError(t, Write(path, Record{State: "prd-identity", SHA: sha, Tree: tree, Result: Clean}))
		got, err := Read(path)
		require.NoError(t, err)
		assert.Equal(t, Record{Version: 1, State: "prd-identity", SHA: sha, Tree: tree, Result: Clean}, got)
	})

	invalid := map[string]Record{
		"state の形が違う": {State: "prd", SHA: sha, Tree: tree, Result: Clean},
		"sha が短い":     {State: "prd-identity", SHA: "abc", Tree: tree, Result: Clean},
		"tree が無い":    {State: "prd-identity", SHA: sha, Result: Clean},
		"知らない判定":      {State: "prd-identity", SHA: sha, Tree: tree, Result: "skipped"},
	}
	for name, r := range invalid {
		t.Run(name+"なら、書かずに ErrRecord を返す", func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "r.json")
			require.ErrorIs(t, Write(path, r), ErrRecord)
			_, err := os.Stat(path)
			require.ErrorIs(t, err, fs.ErrNotExist)
		})
	}
}

func TestRead(t *testing.T) {
	t.Parallel()

	t.Run("ファイルが無ければ ErrNotExist を返す", func(t *testing.T) {
		t.Parallel()
		_, err := Read(filepath.Join(t.TempDir(), "none.json"))
		require.ErrorIs(t, err, fs.ErrNotExist)
	})

	ok := `"state": "prd-workload", "sha": "` + sha + `", "tree": "` + tree + `", "result": "drift"`
	for name, body := range map[string]string{
		"JSON でない":   `{`,
		"版が違う":       `{"version": 2, ` + ok + `}`,
		"未知のキー":      `{"version": 1, ` + ok + `, "extra": 1}`,
		"後ろに余分な値を持つ": `{"version": 1, ` + ok + `}{}`,
		"判定が無い":      `{"version": 1, "state": "prd-workload", "sha": "` + sha + `", "tree": "` + tree + `"}`,
	} {
		t.Run(name+"なら ErrRecord を返す", func(t *testing.T) {
			t.Parallel()
			p := filepath.Join(t.TempDir(), "r.json")
			require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
			_, err := Read(p)
			require.ErrorIs(t, err, ErrRecord)
		})
	}
}

func Test_check(t *testing.T) {
	t.Parallel()

	t.Run("SHA-256 の object の名前も受ける", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, check(Record{State: "admin-identity", SHA: strings.Repeat("c", 64), Tree: strings.Repeat("d", 64), Result: Failed}))
	})
}
