package atomicwrite

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 引き継ぎが起きたかを見るため、既存ファイルのモードとは必ず異なる値にします。
const fallbackPerm fs.FileMode = 0o644

func Test_modeOf(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		tests := map[string]fs.FileMode{
			"所有者だけが読み書きできる": 0o600,
			"実行ビットが立っている":   0o755,
			"誰も書き込めない":      0o444,
		}

		for name, perm := range tests {
			t.Run(name+"場合、fallback ではなく既存のモードを返す", func(t *testing.T) {
				t.Parallel()

				path := filepath.Join(t.TempDir(), "f")
				require.NoError(t, os.WriteFile(path, []byte("x"), perm))
				// umask が落とすビットがあるため、作成時の perm だけには頼りません。
				require.NoError(t, os.Chmod(path, perm))

				assert.Equal(t, perm, modeOf(path, fallbackPerm))
			})
		}

		// 型ビットを落としているのはここだけが見られます。通常ファイルでは
		// Mode() と Perm() が一致するため、`.Perm()` を外しても緑のままになります。
		t.Run("ディレクトリの場合、型ビットを落とした許可ビットだけを返す", func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			require.NoError(t, os.Chmod(dir, 0o700))

			assert.Equal(t, fs.FileMode(0o700), modeOf(dir, fallbackPerm))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("存在しないパスの場合、fallback を返す", func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, fallbackPerm, modeOf(filepath.Join(t.TempDir(), "missing"), fallbackPerm))
		})

		t.Run("空のパスの場合、fallback を返す", func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, fallbackPerm, modeOf("", fallbackPerm))
		})
	})
}

func Test_sortedPaths(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		tests := map[string]struct {
			changes map[string]string
			want    []string
		}{
			"複数件の場合、昇順で返す": {
				changes: map[string]string{"z.yaml": "", "a.yaml": "", "m.yaml": ""},
				want:    []string{"a.yaml", "m.yaml", "z.yaml"},
			},
			"大文字と小文字が混ざる場合、バイト順で返す": {
				changes: map[string]string{"a": "", "B": "", "1": ""},
				want:    []string{"1", "B", "a"},
			},
			"1件の場合、その1件を返す": {
				changes: map[string]string{"only": ""},
				want:    []string{"only"},
			},
		}

		for name, tt := range tests {
			t.Run(name, func(t *testing.T) {
				t.Parallel()

				assert.Equal(t, tt.want, sortedPaths(tt.changes))
			})
		}

		t.Run("空の場合、長さ0のスライスを返す", func(t *testing.T) {
			t.Parallel()

			got := sortedPaths(map[string]string{})

			assert.NotNil(t, got, "呼び出し側は range で回すだけだが、nil と空を区別できる形を保つ")
			assert.Empty(t, got)
		})

		t.Run("nil の場合、長さ0のスライスを返す", func(t *testing.T) {
			t.Parallel()

			assert.Empty(t, sortedPaths(nil))
		})
	})
}

// errInjected は、テストが差し込んだ失敗です。
var errInjected = errors.New("差し込んだ失敗")

// failingFile は、本物の一時ファイルへ書きつつ、指定した段で失敗を返します。
// 本物を作るので、後始末が消したかをディレクトリの中身で確かめられます。
type failingFile struct {
	f         *os.File
	failWrite bool
	failClose bool
}

func (w failingFile) WriteString(s string) (int, error) {
	if w.failWrite {
		// 途中まで書いてから落ちる形にし、中身のある一時ファイルを残しうる経路を踏む。
		n, _ := w.f.WriteString(s[:len(s)/2])

		return n, errInjected
	}

	return w.f.WriteString(s)
}

func (w failingFile) Close() error {
	err := w.f.Close()
	if w.failClose {
		return errInjected
	}

	return err
}

type stage int

const (
	stageCreate stage = iota + 1
	stageWrite
	stageClose
	stageRename
)

// opsFailingAt は、名前が target で終わるファイルの stage だけで失敗する fileOps を返します。
func opsFailingAt(target string, at stage) fileOps {
	return fileOps{
		create: func(name string, perm fs.FileMode) (tempFile, error) {
			hit := filepath.Base(name) == target+tmpSuffix
			if hit && at == stageCreate {
				return nil, errInjected
			}

			f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm) //nolint:gosec // G304: t.TempDir() 配下のみ
			if err != nil {
				return nil, err
			}

			return failingFile{f: f, failWrite: hit && at == stageWrite, failClose: hit && at == stageClose}, nil
		},
		rename: func(oldpath, newpath string) error {
			if filepath.Base(newpath) == target && at == stageRename {
				return errInjected
			}

			return os.Rename(oldpath, newpath)
		},
	}
}

func dirEntries(t *testing.T, dir string) []string {
	t.Helper()

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)

	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}

	return names
}

func readFile(t *testing.T, path string) string {
	t.Helper()

	body, err := os.ReadFile(path) //nolint:gosec // G304: t.TempDir() 配下のみ
	require.NoError(t, err)

	return string(body)
}

func Test_apply(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("失敗を差し込まなければ、すべてのファイルへ反映し一時ファイルを残さない", func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			a := filepath.Join(dir, "a.txt")
			b := filepath.Join(dir, "b.txt")

			require.NoError(t, apply(map[string]string{a: "new-a", b: "new-b"}, fallbackPerm, opsFailingAt("none", stageWrite)))

			assert.Equal(t, "new-a", readFile(t, a))
			assert.Equal(t, "new-b", readFile(t, b))
			assert.ElementsMatch(t, []string{"a.txt", "b.txt"}, dirEntries(t, dir))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		// 各段で b.txt を落とす。a.txt は先に一時ファイルまで進むので、
		// 「作った一時ファイルを消す」は a・b の両方について見られる。
		// 落ちた後、同じ引数で失敗の無い ops を当て直し、O_EXCL に止められないことを見る。
		tests := map[string]stage{
			"一時ファイルの作成": stageCreate,
			"書き込み":      stageWrite,
			"close":     stageClose,
			"rename":    stageRename,
		}

		for name, at := range tests {
			t.Run(name+"で失敗した場合、作った一時ファイルを残さず、再実行が通る", func(t *testing.T) {
				t.Parallel()

				dir := t.TempDir()
				a := filepath.Join(dir, "a.txt")
				b := filepath.Join(dir, "b.txt")
				require.NoError(t, os.WriteFile(a, []byte("old-a"), fallbackPerm))
				require.NoError(t, os.WriteFile(b, []byte("old-b"), fallbackPerm))
				changes := map[string]string{a: "new-a", b: "new-b"}

				err := apply(changes, fallbackPerm, opsFailingAt("b.txt", at))

				require.ErrorIs(t, err, errInjected)
				assert.ElementsMatch(t, []string{"a.txt", "b.txt"}, dirEntries(t, dir), "一時ファイルが残っている")
				assert.Equal(t, "old-b", readFile(t, b), "落ちたファイルが書き換わっている")
				if at != stageRename {
					assert.Equal(t, "old-a", readFile(t, a), "rename の前に落ちたのに、先のファイルが書き換わっている")
				}

				require.NoError(t, apply(changes, fallbackPerm, osOps), "再実行が通らない")
				assert.Equal(t, "new-a", readFile(t, a))
				assert.Equal(t, "new-b", readFile(t, b))
				assert.ElementsMatch(t, []string{"a.txt", "b.txt"}, dirEntries(t, dir))
			})
		}

		t.Run("1件目の書き込みで失敗した場合も、その一時ファイルを残さない", func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			a := filepath.Join(dir, "a.txt")

			err := apply(map[string]string{a: "new-a"}, fallbackPerm, opsFailingAt("a.txt", stageWrite))

			require.ErrorIs(t, err, errInjected)
			assert.Empty(t, dirEntries(t, dir), "一時ファイルが残っている")
		})

		t.Run("呼び出し前から在った一時ファイルは消さず、この呼び出しが作ったものだけを消す", func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			a := filepath.Join(dir, "a.txt")
			b := filepath.Join(dir, "b.txt")
			stale := b + tmpSuffix
			require.NoError(t, os.WriteFile(stale, []byte("stale"), fallbackPerm))

			err := apply(map[string]string{a: "new-a", b: "new-b"}, fallbackPerm, osOps)

			require.ErrorIs(t, err, fs.ErrExist)
			assert.ElementsMatch(t, []string{"b.txt" + tmpSuffix}, dirEntries(t, dir), "a.txt の一時ファイルが残っているか、残骸を消している")
			assert.Equal(t, "stale", readFile(t, stale))
		})
	})
}

func Test_createExclusive(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("無いパスなら、渡したモードで作って書ける", func(t *testing.T) {
			t.Parallel()

			path := filepath.Join(t.TempDir(), "f")

			f, err := createExclusive(path, 0o600)
			require.NoError(t, err)
			_, err = f.WriteString("x")
			require.NoError(t, err)
			require.NoError(t, f.Close())

			info, err := os.Stat(path)
			require.NoError(t, err)
			assert.Equal(t, fs.FileMode(0o600), info.Mode().Perm())
			assert.Equal(t, "x", readFile(t, path))
		})
		// 0o600 だけでは、perm を無視して固定のモードで作る退行を見分けられない。
		// umask を変えずに見るため、同じモードで作った対照のファイルと比べる。
		t.Run("渡したモードが既定と違っても、そのモードで作る", func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			path := filepath.Join(dir, "f")
			control := filepath.Join(dir, "control")
			c, err := os.OpenFile(control, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o400) //nolint:gosec // G304: t.TempDir() 配下のみ
			require.NoError(t, err)
			require.NoError(t, c.Close())

			f, err := createExclusive(path, 0o400)
			require.NoError(t, err)
			require.NoError(t, f.Close())

			got, err := os.Stat(path)
			require.NoError(t, err)
			want, err := os.Stat(control)
			require.NoError(t, err)
			assert.Equal(t, want.Mode().Perm(), got.Mode().Perm())
			assert.NotEqual(t, fs.FileMode(0o600), got.Mode().Perm())
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("既に在れば、上書きせずに fs.ErrExist で落ちる", func(t *testing.T) {
			t.Parallel()

			path := filepath.Join(t.TempDir(), "f")
			require.NoError(t, os.WriteFile(path, []byte("old"), 0o600))

			_, err := createExclusive(path, 0o600)

			require.ErrorIs(t, err, fs.ErrExist)
			assert.Equal(t, "old", readFile(t, path))
		})

		t.Run("symlink が在れば、辿らずに fs.ErrExist で落ちる", func(t *testing.T) {
			t.Parallel()

			outside := filepath.Join(t.TempDir(), "victim")
			require.NoError(t, os.WriteFile(outside, []byte("untouched"), 0o600))
			path := filepath.Join(t.TempDir(), "link")
			require.NoError(t, os.Symlink(outside, path))

			_, err := createExclusive(path, 0o600)

			require.ErrorIs(t, err, fs.ErrExist)
			assert.Equal(t, "untouched", readFile(t, outside))
		})
	})
}
