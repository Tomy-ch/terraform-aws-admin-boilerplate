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

	"scripts/lib/testenv"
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

	t.Run("知識グラフに機械の絶対パスがあれば、どちらのファイルも書かない", func(t *testing.T) {
		t.Parallel()

		parent := t.TempDir()
		graph := `{"nodes":[{"id":"a","source_file":"/home/runner/work/main.tf"}]}`
		require.ErrorIs(t, writeShared(filepath.Join(parent, "publish"), []byte(graph), validMeta), errMachinePath)
		assert.Empty(t, entryNames(t, parent))
	})

	t.Run("メタデータが取得側の検査に通らなければ書かない", func(t *testing.T) {
		t.Parallel()

		dir := filepath.Join(t.TempDir(), "publish")
		bad := validMeta
		bad.SourceCommit = "abc"
		require.ErrorIs(t, writeShared(dir, []byte(validGraph), bad), errBadMetadata)
		assert.NoDirExists(t, dir)
	})

	t.Run("出力先に中身があれば書かずに落とし、中身と親を元のまま保つ", func(t *testing.T) {
		t.Parallel()

		parent := t.TempDir()
		dir := filepath.Join(parent, "publish")
		old := `{"nodes":[{"id":"old"}]}`
		require.NoError(t, os.Mkdir(dir, 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(dir, graphFile), []byte(old), 0o600))
		require.ErrorIs(t, writeShared(dir, []byte(validGraph), validMeta), errOutNotEmpty)

		got, err := os.ReadFile(filepath.Join(dir, graphFile)) //nolint:gosec // テストの一時ファイル
		require.NoError(t, err)
		assert.Equal(t, old, string(got))
		assert.NoFileExists(t, filepath.Join(dir, metadataFile))
		assert.Equal(t, []string{"publish"}, entryNames(t, parent))
	})

	t.Run("空の出力先には書く", func(t *testing.T) {
		t.Parallel()

		parent := t.TempDir()
		dir := filepath.Join(parent, "publish")
		require.NoError(t, os.Mkdir(dir, 0o750))
		require.NoError(t, writeShared(dir, []byte(validGraph), validMeta))
		assert.Equal(t, []string{graphFile, metadataFile}, entryNames(t, dir))
		assert.Equal(t, []string{"publish"}, entryNames(t, parent))
	})

	t.Run("知識グラフを書いた後にメタデータを書けなければ、出力先を作らず一時ディレクトリも残さない", func(t *testing.T) {
		t.Parallel()

		parent := t.TempDir()
		dir := filepath.Join(parent, "publish")
		var stagedIn string
		failMeta := func(name string, data []byte, perm fs.FileMode) error {
			stagedIn = filepath.Dir(filepath.Dir(name))
			if filepath.Base(name) == metadataFile {
				return fs.ErrPermission
			}

			return os.WriteFile(name, data, perm)
		}
		require.ErrorIs(t, writeSharedWith(dir, []byte(validGraph), validMeta, publishOps{write: failMeta, rename: os.Rename}), fs.ErrPermission)
		assert.Equal(t, parent, stagedIn, "一時ディレクトリは出力先と同じ親に作る（rename をファイルシステムの中に収める）")
		assert.NoDirExists(t, dir)
		assert.Empty(t, entryNames(t, parent))
	})

	t.Run("出力先の末尾に / があっても、親に一時ディレクトリを作って書く", func(t *testing.T) {
		t.Parallel()

		parent := t.TempDir()
		require.NoError(t, writeShared(filepath.Join(parent, "publish")+string(filepath.Separator), []byte(validGraph), validMeta))
		assert.Equal(t, []string{"publish"}, entryNames(t, parent))
		assert.Equal(t, []string{graphFile, metadataFile}, entryNames(t, filepath.Join(parent, "publish")))
	})

	t.Run("書いている間に出力先へファイルが置かれたら、それを消さずに落とし、一時ディレクトリを残さない", writeSharedIntruded)

	t.Run("親を作れなければ落とし、何も作らない", func(t *testing.T) {
		t.Parallel()
		testenv.RequireNonRoot(t, "root は書き込みの権限の無いディレクトリにも作れる")

		ro := t.TempDir()
		require.NoError(t, os.Chmod(ro, 0o500))       //nolint:gosec // テストの一時ディレクトリを読み取りだけにする
		t.Cleanup(func() { _ = os.Chmod(ro, 0o700) }) //nolint:gosec // 消せるように戻す
		require.ErrorIs(t, writeShared(filepath.Join(ro, "sub", "publish"), []byte(validGraph), validMeta), fs.ErrPermission)
		assert.Empty(t, entryNames(t, ro))
	})

	t.Run("一時ディレクトリを作れなければ落とし、何も作らない", func(t *testing.T) {
		t.Parallel()
		testenv.RequireNonRoot(t, "root は書き込みの権限の無いディレクトリにも作れる")

		ro := t.TempDir()
		require.NoError(t, os.Chmod(ro, 0o500))       //nolint:gosec // テストの一時ディレクトリを読み取りだけにする
		t.Cleanup(func() { _ = os.Chmod(ro, 0o700) }) //nolint:gosec // 消せるように戻す
		require.ErrorIs(t, writeShared(filepath.Join(ro, "publish"), []byte(validGraph), validMeta), fs.ErrPermission)
		assert.Empty(t, entryNames(t, ro))
	})

	for name, out := range map[string]string{
		"途中の ..": "link/../publish",
		"末尾の /.": "publish/.",
		"途中の .":  "a/./publish",
	} {
		t.Run(name+"を持つ出力先は、何も作らずに落とす", func(t *testing.T) {
			t.Parallel()

			base := t.TempDir()
			require.ErrorIs(t, writeShared(base+string(filepath.Separator)+filepath.FromSlash(out), []byte(validGraph), validMeta), errOutPath)
			assert.Empty(t, entryNames(t, base))
		})
	}

	t.Run("出力先にできず一時ディレクトリも消せなければ、残ったことをエラーに含める", func(t *testing.T) {
		t.Parallel()

		parent := t.TempDir()
		dir := filepath.Join(parent, "publish")
		var staging string
		write := func(name string, data []byte, perm fs.FileMode) error {
			staging = filepath.Dir(name)
			if filepath.Base(name) == metadataFile {
				if err := os.WriteFile(filepath.Join(staging, "stray"), []byte("x"), 0o600); err != nil {
					return err
				}
			}

			return os.WriteFile(name, data, perm)
		}
		fail := func(string, string) error { return fs.ErrPermission }
		err := writeSharedWith(dir, []byte(validGraph), validMeta, publishOps{write: write, rename: fail})
		require.ErrorIs(t, err, fs.ErrPermission)
		assert.Contains(t, err.Error(), staging)
		assert.Equal(t, []string{"stray"}, entryNames(t, staging))
		assert.NoDirExists(t, dir)
	})

	t.Run("出力先の形", writeSharedOutPaths)
}

func writeSharedIntruded(t *testing.T) {
	t.Parallel()

	parent := t.TempDir()
	dir := filepath.Join(parent, "publish")
	intrude := func(name string, data []byte, perm fs.FileMode) error {
		if filepath.Base(name) == metadataFile {
			if err := os.WriteFile(dir, []byte("other"), 0o600); err != nil {
				return err
			}
		}

		return os.WriteFile(name, data, perm)
	}
	require.Error(t, writeSharedWith(dir, []byte(validGraph), validMeta, publishOps{write: intrude, rename: os.Rename}))
	got, err := os.ReadFile(dir) //nolint:gosec // テストの一時ファイル
	require.NoError(t, err)
	assert.Equal(t, "other", string(got))
	assert.Equal(t, []string{"publish"}, entryNames(t, parent))
}

// entryNames は、dir の直下の名前を名前の順で返します。
func entryNames(t *testing.T, dir string) []string {
	t.Helper()

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)

	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}

	return names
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

	t.Run("同じ成果物に、問い合わせが作った cache のディレクトリが在っても、それを使う", func(t *testing.T) {
		t.Parallel()

		parent := t.TempDir()
		target := filepath.Join(parent, "7")
		require.NoError(t, writeShared(target, []byte(validGraph), validMeta))
		require.NoError(t, os.Mkdir(filepath.Join(target, queryCacheDir), 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(target, queryCacheDir, "last_query_stamp"), []byte("1"), 0o600))
		staging := staged(t, parent)
		require.NoError(t, place(staging, target))
		assert.FileExists(t, filepath.Join(target, queryCacheDir, "last_query_stamp"))
	})

	t.Run("同じ成果物でも cache の中に通常のファイルでないものがあれば使わずに落とす", func(t *testing.T) {
		t.Parallel()

		parent := t.TempDir()
		target := filepath.Join(parent, "7")
		require.NoError(t, writeShared(target, []byte(validGraph), validMeta))
		require.NoError(t, os.MkdirAll(filepath.Join(target, queryCacheDir, "last_query_stamp"), 0o750))
		require.ErrorIs(t, place(staged(t, parent), target), errStale)
	})

	t.Run("正しい cache があっても、知識グラフが違う置き場は使わずに落とす", func(t *testing.T) {
		t.Parallel()

		parent := t.TempDir()
		target := filepath.Join(parent, "7")
		require.NoError(t, writeShared(target, []byte(`{"nodes":[{"id":"other"}]}`), validMeta))
		require.NoError(t, os.Mkdir(filepath.Join(target, queryCacheDir), 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(target, queryCacheDir, "last_query_stamp"), []byte("1"), 0o600))
		require.ErrorIs(t, place(staged(t, parent), target), errStale)
	})

	t.Run("同じ成果物でも cache が通常のファイルなら使わずに落とす", func(t *testing.T) {
		t.Parallel()

		parent := t.TempDir()
		target := filepath.Join(parent, "7")
		require.NoError(t, writeShared(target, []byte(validGraph), validMeta))
		require.NoError(t, os.WriteFile(filepath.Join(target, queryCacheDir), []byte("x"), 0o600))
		require.ErrorIs(t, place(staged(t, parent), target), errStale)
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
		require.NoError(t, onlySharedFiles(dir, false))
	})

	t.Run("余分なファイルがあれば落とす", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		require.NoError(t, writeShared(dir, []byte(validGraph), validMeta))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "extra.sh"), []byte("x"), 0o600))
		require.ErrorIs(t, onlySharedFiles(dir, false), errExtraFiles)
	})

	t.Run("取得の後の置き場なら、問い合わせの cache のディレクトリを許す", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		require.NoError(t, writeShared(dir, []byte(validGraph), validMeta))
		require.NoError(t, os.Mkdir(filepath.Join(dir, queryCacheDir), 0o750))
		require.NoError(t, onlySharedFiles(dir, true))
		require.ErrorIs(t, onlySharedFiles(dir, false), errExtraFiles)
	})

	t.Run("cache の名前でも通常のファイルなら、取得の後の置き場でも落とす", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		require.NoError(t, writeShared(dir, []byte(validGraph), validMeta))
		require.NoError(t, os.WriteFile(filepath.Join(dir, queryCacheDir), []byte("x"), 0o600))
		require.ErrorIs(t, onlySharedFiles(dir, true), errExtraFiles)
	})

	t.Run("片方が欠ければ落とす", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, graphFile), []byte(validGraph), 0o600))
		require.ErrorIs(t, onlySharedFiles(dir, false), errExtraFiles)
	})

	t.Run("symlink は通常のファイルとして数えない", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, graphFile), []byte(validGraph), 0o600))
		require.NoError(t, os.Symlink(filepath.Join(dir, graphFile), filepath.Join(dir, metadataFile)))
		require.ErrorIs(t, onlySharedFiles(dir, false), errExtraFiles)
	})

	t.Run("置き場が無ければ落とす", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, onlySharedFiles(filepath.Join(t.TempDir(), "none"), false), fs.ErrNotExist)
	})
}

func Test_writeSharedWith(t *testing.T) {
	t.Parallel()

	t.Run("差し込んだ操作で2つのファイルを書き、出力先にする", func(t *testing.T) {
		t.Parallel()

		dir := filepath.Join(t.TempDir(), "publish")
		var wrote []string
		write := func(name string, data []byte, perm fs.FileMode) error {
			wrote = append(wrote, filepath.Base(name))
			return os.WriteFile(name, data, perm)
		}
		require.NoError(t, writeSharedWith(dir, []byte(validGraph), validMeta, publishOps{write: write, rename: os.Rename}))
		assert.Equal(t, []string{graphFile, metadataFile}, wrote)
		got, err := readShared(dir)
		require.NoError(t, err)
		assert.Equal(t, validMeta, got)
	})

	t.Run("最初のファイルを書けなければ、出力先を作らず一時ディレクトリも残さない", func(t *testing.T) {
		t.Parallel()

		parent := t.TempDir()
		dir := filepath.Join(parent, "publish")
		fail := func(string, []byte, fs.FileMode) error { return fs.ErrPermission }
		require.ErrorIs(t, writeSharedWith(dir, []byte(validGraph), validMeta, publishOps{write: fail, rename: os.Rename}), fs.ErrPermission)
		assert.NoDirExists(t, dir)
		assert.Empty(t, entryNames(t, parent))
	})

	t.Run("一時ディレクトリを出力先にできなければ落とし、出力先を作らず一時ディレクトリも残さない", func(t *testing.T) {
		t.Parallel()

		parent := t.TempDir()
		dir := filepath.Join(parent, "publish")
		fail := func(string, string) error { return fs.ErrPermission }
		require.ErrorIs(t, writeSharedWith(dir, []byte(validGraph), validMeta, publishOps{write: os.WriteFile, rename: fail}), fs.ErrPermission)
		assert.NoDirExists(t, dir)
		assert.Empty(t, entryNames(t, parent))
	})
}

func Test_removeStaging(t *testing.T) {
	t.Parallel()

	t.Run("公開の2つのファイルと一時ディレクトリを消す", func(t *testing.T) {
		t.Parallel()

		parent := t.TempDir()
		dir := filepath.Join(parent, ".graphify-publish-x")
		require.NoError(t, os.Mkdir(dir, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(dir, graphFile), []byte("x"), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(dir, metadataFile), []byte("x"), 0o600))
		require.NoError(t, removeStaging(dir))
		assert.Empty(t, entryNames(t, parent))
	})

	t.Run("知らないファイルがあれば、それとディレクトリを残す", func(t *testing.T) {
		t.Parallel()

		dir := filepath.Join(t.TempDir(), ".graphify-publish-x")
		require.NoError(t, os.Mkdir(dir, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "other"), []byte("x"), 0o600))
		err := removeStaging(dir)
		require.Error(t, err)
		assert.Contains(t, err.Error(), dir)
		assert.Equal(t, []string{"other"}, entryNames(t, dir))
	})

	t.Run("無いディレクトリには何もしない", func(t *testing.T) {
		t.Parallel()

		parent := t.TempDir()
		require.NoError(t, removeStaging(filepath.Join(parent, "gone")))
		assert.Empty(t, entryNames(t, parent))
	})
}

func Test_checkOutDir(t *testing.T) {
	t.Parallel()

	t.Run("無い出力先と空のディレクトリは通す", func(t *testing.T) {
		t.Parallel()

		parent := t.TempDir()
		require.NoError(t, checkOutDir(filepath.Join(parent, "missing")))
		require.NoError(t, checkOutDir(parent))
	})

	t.Run("中身のあるディレクトリは落とす", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "x"), []byte("x"), 0o600))
		require.ErrorIs(t, checkOutDir(dir), errOutNotEmpty)
	})

	for name, setup := range map[string]func(t *testing.T, path string){
		"ファイル": func(t *testing.T, path string) {
			t.Helper()
			require.NoError(t, os.WriteFile(path, []byte("x"), 0o600))
		},
		"空のディレクトリを指す symlink": func(t *testing.T, path string) {
			t.Helper()
			require.NoError(t, os.Symlink(t.TempDir(), path))
		},
		"切れた symlink": func(t *testing.T, path string) {
			t.Helper()
			require.NoError(t, os.Symlink(filepath.Join(t.TempDir(), "gone"), path))
		},
	} {
		t.Run(name+"は、書かずに落とし、元のまま残す", func(t *testing.T) {
			t.Parallel()

			parent := t.TempDir()
			path := filepath.Join(parent, "publish")
			setup(t, path)
			before := describe(t, path)
			require.ErrorIs(t, checkOutDir(path), errOutNotDir)
			require.ErrorIs(t, writeShared(path, []byte(validGraph), validMeta), errOutNotDir)
			assert.Equal(t, before, describe(t, path))
			assert.Equal(t, []string{"publish"}, entryNames(t, parent))
		})
	}

	t.Run("中身を読めないディレクトリは、空とせずに落とす", func(t *testing.T) {
		t.Parallel()

		testenv.RequireNonRoot(t, "root は権限の無いディレクトリも読める")

		dir := filepath.Join(t.TempDir(), "publish")
		require.NoError(t, os.Mkdir(dir, 0o000))
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) //nolint:gosec // テストの一時ディレクトリを消せるように戻す
		err := checkOutDir(dir)
		require.ErrorIs(t, err, fs.ErrPermission)
		assert.NotErrorIs(t, err, errOutNotEmpty)
	})

	t.Run("読めない親の下の出力先は、無いとせずに落とす", func(t *testing.T) {
		t.Parallel()

		parent := filepath.Join(t.TempDir(), "file")
		require.NoError(t, os.WriteFile(parent, []byte("x"), 0o600))
		err := checkOutDir(filepath.Join(parent, "publish"))
		require.Error(t, err)
		assert.NotErrorIs(t, err, errOutNotDir)
	})
}

// describe は、path の種類と中身（ファイルなら本文、symlink なら指す先）を1行で返します。
func describe(t *testing.T, path string) string {
	t.Helper()

	info, err := os.Lstat(path)
	require.NoError(t, err)

	if info.Mode()&fs.ModeSymlink != 0 {
		dest, err := os.Readlink(path)
		require.NoError(t, err)

		return "symlink " + dest
	}

	body, err := os.ReadFile(path) //nolint:gosec // テストの一時ファイル
	require.NoError(t, err)

	return "file " + string(body)
}

func Test_trimTrailingSeparators(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{
		"a/b/":    "a/b",
		"a/b//":   "a/b",
		"a/../b/": "a/../b",
		"/":       "/",
		"a":       "a",
		"":        "",
	} {
		t.Run(in+" は "+want, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, trimTrailingSeparators(in))
		})
	}
}

func Test_checkOutPath(t *testing.T) {
	t.Parallel()

	for _, ok := range []string{"tmp/graphify/publish", "./tmp/publish", "/abs/publish", "a..b/publish", ".hidden/publish"} {
		t.Run(ok+" は通す", func(t *testing.T) {
			t.Parallel()
			require.NoError(t, checkOutPath(filepath.FromSlash(ok)))
		})
	}

	for _, bad := range []string{"../publish", "a/../publish", "a/./publish", "publish/.", "publish/..", ".", ".."} {
		t.Run(bad+" は落とす", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, checkOutPath(filepath.FromSlash(bad)), errOutPath)
		})
	}
}

func Test_onlyRegularFiles(t *testing.T) {
	t.Parallel()

	t.Run("通常のファイルだけなら通す", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "a"), []byte("x"), 0o600))
		require.NoError(t, onlyRegularFiles(dir))
	})

	t.Run("ディレクトリがあれば落とす", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		require.NoError(t, os.Mkdir(filepath.Join(dir, "d"), 0o750))
		require.ErrorIs(t, onlyRegularFiles(dir), errExtraFiles)
	})

	t.Run("通常のファイルを指す symlink があれば落とす", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		target := filepath.Join(t.TempDir(), "f")
		require.NoError(t, os.WriteFile(target, []byte("x"), 0o600))
		require.NoError(t, os.Symlink(target, filepath.Join(dir, "last_query_stamp")))
		require.ErrorIs(t, onlyRegularFiles(dir), errExtraFiles)
	})

	t.Run("読めなければ落とす", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, onlyRegularFiles(filepath.Join(t.TempDir(), "none")), fs.ErrNotExist)
	})
}

func writeSharedOutPaths(t *testing.T) {
	t.Parallel()

	for _, out := range []string{".", "./", ".//"} {
		t.Run(out+" は入口で落とす", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, writeShared(filepath.FromSlash(out), []byte(validGraph), validMeta), errOutPath)
		})
	}
}
