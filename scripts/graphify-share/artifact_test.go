package main

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const validGraph = `{"nodes":[{"id":"usecases/state-backend"}],"links":[]}`

var (
	shaA = strings.Repeat("a", 40)
	shaB = strings.Repeat("b", 40)
)

var validMeta = metadata{Branch: "production", SourceCommit: shaA, RunID: "42", RunAttempt: "1", GeneratedAt: "2026-12-23T00:00:00Z", Graphify: "graphifyy[terraform]==0.9.130"}

func Test_checkGraph(t *testing.T) {
	t.Parallel()

	t.Run("nodes を持つ知識グラフは通す", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, checkGraph([]byte(validGraph)))
	})

	for name, body := range map[string]string{
		"nodes が空":     `{"nodes":[]}`,
		"nodes が無い":    `{"links":[]}`,
		"JSON でない":     `nodes`,
		"nodes が配列でない": `{"nodes":{}}`,
	} {
		t.Run(name+"は落とす", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, checkGraph([]byte(body)), errBadGraph)
		})
	}
}

func Test_readMetadata(t *testing.T) {
	t.Parallel()

	t.Run("揃ったメタデータを返す", func(t *testing.T) {
		t.Parallel()

		data, err := json.Marshal(validMeta)
		require.NoError(t, err)

		got, err := readMetadata(data)
		require.NoError(t, err)
		assert.Equal(t, validMeta, got)
	})

	for name, body := range map[string]string{
		"ブランチが欠ける":           `{"source_commit":"` + strings.Repeat("a", 40) + `"}`,
		"commit が40桁の16進でない": `{"branch":"production","source_commit":"abc"}`,
		"commit が41桁":        `{"branch":"production","source_commit":"` + strings.Repeat("a", 41) + `"}`,
		"commit が大文字の16進":    `{"branch":"production","source_commit":"` + strings.Repeat("A", 40) + `"}`,
		"commit が欠ける":        `{"branch":"production"}`,
		"JSON でない":           `{`,
	} {
		t.Run(name+"は落とす", func(t *testing.T) {
			t.Parallel()

			_, err := readMetadata([]byte(body))
			require.ErrorIs(t, err, errBadMetadata)
		})
	}
}

func Test_graphifyPin(t *testing.T) {
	t.Parallel()

	write := func(t *testing.T, body string) string {
		t.Helper()

		p := filepath.Join(t.TempDir(), "graphify.in")
		require.NoError(t, os.WriteFile(p, []byte(body), 0o600))

		return p
	}

	t.Run("graphify の要求の行を返す", func(t *testing.T) {
		t.Parallel()

		got, err := graphifyPin(write(t, "# 注記\n\n  graphifyy[terraform]==0.9.130  \n"))
		require.NoError(t, err)
		assert.Equal(t, "graphifyy[terraform]==0.9.130", got)
	})

	t.Run("要求の行が無ければ落とす", func(t *testing.T) {
		t.Parallel()

		_, err := graphifyPin(write(t, "# 注記だけ\nother==1.0\n"))
		require.ErrorIs(t, err, errNoPin)
	})

	t.Run("宣言が無ければ落とす", func(t *testing.T) {
		t.Parallel()

		_, err := graphifyPin(filepath.Join(t.TempDir(), "missing.in"))
		require.ErrorIs(t, err, fs.ErrNotExist)
	})
}

func Test_writeShared(t *testing.T) {
	t.Parallel()

	t.Run("知識グラフとメタデータを書き、読み戻せる", func(t *testing.T) {
		t.Parallel()

		dir := filepath.Join(t.TempDir(), "publish")
		require.NoError(t, writeShared(dir, []byte(validGraph), validMeta))

		got, err := readShared(dir)
		require.NoError(t, err)
		assert.Equal(t, validMeta, got)
	})

	t.Run("知識グラフが壊れていれば、どちらのファイルも書かない", func(t *testing.T) {
		t.Parallel()

		dir := filepath.Join(t.TempDir(), "publish")
		require.ErrorIs(t, writeShared(dir, []byte(`{"nodes":[]}`), validMeta), errBadGraph)
		assert.NoDirExists(t, dir)
	})

	t.Run("メタデータが取得側の検査に通らなければ書かない", func(t *testing.T) {
		t.Parallel()

		dir := filepath.Join(t.TempDir(), "publish")
		bad := validMeta
		bad.SourceCommit = "abc"
		require.ErrorIs(t, writeShared(dir, []byte(validGraph), bad), errBadMetadata)
		assert.NoDirExists(t, dir)
	})

	// 2つの一時ファイルを書き終えてから置き換えるので、メタデータを書けなければ知識グラフも置き換えない。
	t.Run("メタデータの一時ファイルを書けなければ既存の知識グラフを保つ", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		old := `{"nodes":[{"id":"old"}]}`
		require.NoError(t, os.WriteFile(filepath.Join(dir, graphFile), []byte(old), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(dir, metadataFile+".atomicwrite.tmp"), []byte("x"), 0o600))
		require.ErrorIs(t, writeShared(dir, []byte(validGraph), validMeta), fs.ErrExist)

		got, err := os.ReadFile(filepath.Join(dir, graphFile)) //nolint:gosec // テストの一時ファイル
		require.NoError(t, err)
		assert.Equal(t, old, string(got))
	})
}

func Test_readShared(t *testing.T) {
	t.Parallel()

	write := func(t *testing.T, files map[string]string) string {
		t.Helper()

		dir := t.TempDir()
		for name, body := range files {
			require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600))
		}

		return dir
	}

	meta, err := json.Marshal(validMeta)
	require.NoError(t, err)

	t.Run("揃った成果物のメタデータを返す", func(t *testing.T) {
		t.Parallel()

		got, err := readShared(write(t, map[string]string{graphFile: validGraph, metadataFile: string(meta)}))
		require.NoError(t, err)
		assert.Equal(t, validMeta, got)
	})

	t.Run("graph.json が無ければ落とす", func(t *testing.T) {
		t.Parallel()

		_, err := readShared(write(t, map[string]string{metadataFile: string(meta)}))
		require.ErrorIs(t, err, fs.ErrNotExist)
	})

	t.Run("metadata.json が無ければ落とす", func(t *testing.T) {
		t.Parallel()

		_, err := readShared(write(t, map[string]string{graphFile: validGraph}))
		require.ErrorIs(t, err, fs.ErrNotExist)
	})

	t.Run("壊れた知識グラフは落とす", func(t *testing.T) {
		t.Parallel()

		_, err := readShared(write(t, map[string]string{graphFile: `{}`, metadataFile: string(meta)}))
		require.ErrorIs(t, err, errBadGraph)
	})
}

func Test_place(t *testing.T) {
	t.Parallel()

	staged := func(t *testing.T, parent string) string {
		t.Helper()

		dir, err := os.MkdirTemp(parent, ".download-")
		require.NoError(t, err)
		require.NoError(t, writeShared(dir, []byte(validGraph), validMeta))

		return dir
	}

	t.Run("staging を target へ移す", func(t *testing.T) {
		t.Parallel()

		parent := t.TempDir()
		target := filepath.Join(parent, "7")
		staging := staged(t, parent)
		require.NoError(t, place(staging, target))
		assert.FileExists(t, filepath.Join(target, graphFile))
		assert.NoDirExists(t, staging)
	})

	t.Run("同じ成果物が既に在れば、それを使う", func(t *testing.T) {
		t.Parallel()

		parent := t.TempDir()
		target := filepath.Join(parent, "7")
		require.NoError(t, writeShared(target, []byte(validGraph), validMeta))
		staging := staged(t, parent)
		require.NoError(t, place(staging, target))

		got, err := readShared(target)
		require.NoError(t, err)
		assert.Equal(t, validMeta, got)
	})

	t.Run("既存の置き場が壊れていれば、上書きせずに置き場を名指して落とす", func(t *testing.T) {
		t.Parallel()

		parent := t.TempDir()
		target := filepath.Join(parent, "7")
		require.NoError(t, os.MkdirAll(target, 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(target, "other"), []byte("x"), 0o600))
		err := place(staged(t, parent), target)
		require.ErrorIs(t, err, errStale)
		assert.Contains(t, err.Error(), target)
		assert.FileExists(t, filepath.Join(target, "other"))
	})

	t.Run("同じ中身でも余分なファイルを持つ置き場は使わずに落とす", func(t *testing.T) {
		t.Parallel()

		parent := t.TempDir()
		target := filepath.Join(parent, "7")
		require.NoError(t, writeShared(target, []byte(validGraph), validMeta))
		require.NoError(t, os.WriteFile(filepath.Join(target, "extra"), []byte("x"), 0o600))
		require.ErrorIs(t, place(staged(t, parent), target), errStale)
		assert.FileExists(t, filepath.Join(target, "extra"))
	})

	t.Run("置き場がディレクトリでなければ落とす", func(t *testing.T) {
		t.Parallel()

		parent := t.TempDir()
		target := filepath.Join(parent, "7")
		require.NoError(t, os.WriteFile(target, []byte("x"), 0o600))
		require.ErrorIs(t, place(staged(t, parent), target), errStale)
		assert.FileExists(t, target)
	})

	t.Run("検証は通るが中身が違う置き場は使わずに落とす", func(t *testing.T) {
		t.Parallel()

		parent := t.TempDir()
		target := filepath.Join(parent, "7")
		other := validMeta
		other.SourceCommit = shaB
		require.NoError(t, writeShared(target, []byte(validGraph), other))
		require.ErrorIs(t, place(staged(t, parent), target), errStale)

		got, err := readShared(target)
		require.NoError(t, err)
		assert.Equal(t, shaB, got.SourceCommit, "既存の中身を上書きしない")
	})

	t.Run("メタデータが同じでも知識グラフだけが違う置き場は使わずに落とす", func(t *testing.T) {
		t.Parallel()

		parent := t.TempDir()
		target := filepath.Join(parent, "7")
		otherGraph := `{"nodes":[{"id":"other"}]}`
		require.NoError(t, writeShared(target, []byte(otherGraph), validMeta))
		require.ErrorIs(t, place(staged(t, parent), target), errStale)

		got, err := os.ReadFile(filepath.Join(target, graphFile)) //nolint:gosec // テストの一時ファイル
		require.NoError(t, err)
		assert.Equal(t, otherGraph, string(got))
	})
}

func Test_onlySharedFiles(t *testing.T) {
	t.Parallel()

	t.Run("2つのファイルだけなら通す", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		require.NoError(t, writeShared(dir, []byte(validGraph), validMeta))
		require.NoError(t, onlySharedFiles(dir))
	})

	t.Run("余分なファイルがあれば落とす", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		require.NoError(t, writeShared(dir, []byte(validGraph), validMeta))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "extra.sh"), []byte("x"), 0o600))
		require.ErrorIs(t, onlySharedFiles(dir), errExtraFiles)
	})

	t.Run("片方が欠ければ落とす", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, graphFile), []byte(validGraph), 0o600))
		require.ErrorIs(t, onlySharedFiles(dir), errExtraFiles)
	})

	t.Run("symlink は通常のファイルとして数えない", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, graphFile), []byte(validGraph), 0o600))
		require.NoError(t, os.Symlink(filepath.Join(dir, graphFile), filepath.Join(dir, metadataFile)))
		require.ErrorIs(t, onlySharedFiles(dir), errExtraFiles)
	})

	t.Run("置き場が無ければ落とす", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, onlySharedFiles(filepath.Join(t.TempDir(), "none")), fs.ErrNotExist)
	})
}
