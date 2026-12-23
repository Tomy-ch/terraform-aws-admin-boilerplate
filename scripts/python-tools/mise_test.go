package main

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"terraform-aws-boilerplate/scripts/lib/misetoml"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_declaredPython(t *testing.T) {
	t.Parallel()

	withWd := func(dir string) deps {
		d := testDeps(&fakeTools{}, io.Discard)
		d.wd = func() (string, error) { return dir, nil }

		return d
	}
	t.Run("作業ディレクトリの mise.toml の python の版と major.minor を返す", func(t *testing.T) {
		t.Parallel()
		exact, minor, err := declaredPython(withWd(miseDir(t, "3.14.10")))
		require.NoError(t, err)
		assert.Equal(t, "3.14.10", exact)
		assert.Equal(t, "3.14", minor)
	})
	t.Run("python の宣言が無ければ落ちる", func(t *testing.T) {
		t.Parallel()
		_, _, err := declaredPython(withWd(miseDir(t, "")))
		require.ErrorIs(t, err, errMisePython)
	})
	for _, v := range []string{"3.14", "3", "latest", "3.14.10rc1", "v3.14.10"} {
		t.Run("完全な版でない "+v+" は落ちる", func(t *testing.T) {
			t.Parallel()
			_, _, err := declaredPython(withWd(miseDir(t, v)))
			require.ErrorIs(t, err, errMisePython)
		})
	}
	t.Run("mise.toml が無ければ落ちる", func(t *testing.T) {
		t.Parallel()
		_, _, err := declaredPython(withWd(t.TempDir()))
		require.ErrorIs(t, err, fs.ErrNotExist)
	})
	t.Run("mise.toml の [tools] を解釈できなければ落ちる", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "mise.toml"), []byte("[tools]\npython 3.14.10\n"), 0o600))
		_, _, err := declaredPython(withWd(dir))
		require.ErrorIs(t, err, misetoml.ErrInvalidLine)
	})
	t.Run("作業ディレクトリを取れなければ落ちる", func(t *testing.T) {
		t.Parallel()
		sentinel := errors.New("wd")
		d := testDeps(&fakeTools{}, io.Discard)
		d.wd = func() (string, error) { return "", sentinel }
		_, _, err := declaredPython(d)
		require.ErrorIs(t, err, sentinel)
	})
}
