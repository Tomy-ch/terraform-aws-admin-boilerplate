package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/agentrules"
	"terraform-aws-boilerplate/scripts/lib/testenv"
)

// sourceTree は、binary の入力とそうでないファイルを持つ木を建てます。
func sourceTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for rel, body := range map[string]string{
		"scripts/agent-hook/main.go":      "package main\n",
		"scripts/agent-hook/main_test.go": "package main\n",
		"scripts/lib/x/x.go":              "package x\n",
		"scripts/lib/x/README.md":         "x\n",
		"scripts/go.mod":                  "module m\n",
		"scripts/other/y.go":              "package y\n",
	} {
		p := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o750))
		require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
	}

	return root
}

func Test_sourceHash(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("入力が変われば変わり、入力でないファイルが変わっても変わらない", func(t *testing.T) {
			t.Parallel()
			root := sourceTree(t)
			base, err := sourceHash(t.Context(), root)
			require.NoError(t, err)
			assert.Regexp(t, `^[0-9a-f]{64}$`, base)

			for _, rel := range []string{"scripts/agent-hook/main_test.go", "scripts/lib/x/README.md", "scripts/other/y.go"} {
				require.NoError(t, os.WriteFile(filepath.Join(root, filepath.FromSlash(rel)), []byte("changed\n"), 0o600))
			}
			same, err := sourceHash(t.Context(), root)
			require.NoError(t, err)
			assert.Equal(t, base, same)

			require.NoError(t, os.WriteFile(filepath.Join(root, "scripts", "go.sum"), []byte("x\n"), 0o600))
			changed, err := sourceHash(t.Context(), root)
			require.NoError(t, err)
			assert.NotEqual(t, base, changed)
		})

		t.Run("中身を別のファイルへ移せば変わる", func(t *testing.T) {
			t.Parallel()
			a, b := sourceTree(t), sourceTree(t)
			require.NoError(t, os.Rename(filepath.Join(b, "scripts", "lib", "x", "x.go"), filepath.Join(b, "scripts", "lib", "x", "z.go")))
			ha, err := sourceHash(t.Context(), a)
			require.NoError(t, err)
			hb, err := sourceHash(t.Context(), b)
			require.NoError(t, err)
			assert.NotEqual(t, ha, hb)
		})

		t.Run("入力の無い木も hash を返す", func(t *testing.T) {
			t.Parallel()
			_, err := sourceHash(t.Context(), t.TempDir())
			require.NoError(t, err)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("期限を過ぎていれば誤り", func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			_, err := sourceHash(ctx, sourceTree(t))
			require.ErrorIs(t, err, context.Canceled)
		})

		t.Run("入力を読めなければ誤り", func(t *testing.T) {
			t.Parallel()
			testenv.RequireNonRoot(t, "特権実行では読めないファイルも読めるため検証できない")
			root := sourceTree(t)
			require.NoError(t, os.Chmod(filepath.Join(root, "scripts", "lib", "x", "x.go"), 0o000))
			_, err := sourceHash(t.Context(), root)
			require.Error(t, err)
		})
	})
}

func Test_checkIdentity(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("埋め込んだ識別が今の source と同じなら通る", func(t *testing.T) {
			t.Parallel()
			root := sourceTree(t)
			h, err := sourceHash(t.Context(), root)
			require.NoError(t, err)
			require.NoError(t, checkIdentity(t.Context(), root, h))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("違うか空なら errStaleBinary", func(t *testing.T) {
			t.Parallel()
			root := sourceTree(t)
			require.ErrorIs(t, checkIdentity(t.Context(), root, "x"), errStaleBinary)
			require.ErrorIs(t, checkIdentity(t.Context(), root, ""), errStaleBinary)
		})

		t.Run("source を読めなければ errSourceRead", func(t *testing.T) {
			t.Parallel()
			testenv.RequireNonRoot(t, "特権実行では読めないファイルも読めるため検証できない")
			root := sourceTree(t)
			require.NoError(t, os.Chmod(filepath.Join(root, "scripts", "go.mod"), 0o000))
			err := checkIdentity(t.Context(), root, "x")
			require.ErrorIs(t, err, errSourceRead)
			require.NotErrorIs(t, err, errStaleBinary)
		})
	})
}

func Test_checkContract(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("表の版と同じなら通る", func(t *testing.T) {
			t.Parallel()
			require.NoError(t, checkContract(agentrules.Contract()))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("違えば errContract", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, checkContract("x"), errContract)
		})
	})
}
