package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/fakeexec"
)

func Test_runMake(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("引数をそのまま渡し、出力をそのまま出し、0 以外の終了コードもエラーにせずに返す", func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			log := filepath.Join(dir, "args")
			fake := filepath.Join(dir, "make")
			fakeexec.Write(t, fake, "#!/bin/sh\nprintf '%s\\n' \"$@\" > '"+log+"'\necho out\necho err >&2\nexit 3\n", 0o700)
			var stdout, stderr bytes.Buffer
			code, err := runMake(fake, []string{"-k", "a b"}, &stdout, &stderr)
			require.NoError(t, err)
			assert.Equal(t, 3, code)
			assert.Equal(t, "out\n", stdout.String())
			assert.Equal(t, "err\n", stderr.String())
			got, err := os.ReadFile(log)
			require.NoError(t, err)
			assert.Equal(t, "-k\na b\n", string(got))
		})

		t.Run("子が 0 で終われば、0 とエラー無しを返す", func(t *testing.T) {
			t.Parallel()
			fake := filepath.Join(t.TempDir(), "make")
			fakeexec.Write(t, fake, "#!/bin/sh\nexit 0\n", 0o700)
			code, err := runMake(fake, nil, &bytes.Buffer{}, &bytes.Buffer{})
			require.NoError(t, err)
			assert.Zero(t, code)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("起動できなければ errTool", func(t *testing.T) {
			t.Parallel()
			_, err := runMake(filepath.Join(t.TempDir(), "missing"), nil, &bytes.Buffer{}, &bytes.Buffer{})
			require.ErrorIs(t, err, errTool)
		})

		t.Run("シグナルで終われば errTool", func(t *testing.T) {
			t.Parallel()
			fake := filepath.Join(t.TempDir(), "make")
			fakeexec.Write(t, fake, "#!/bin/sh\nkill -TERM $$\n", 0o700)
			_, err := runMake(fake, nil, &bytes.Buffer{}, &bytes.Buffer{})
			require.ErrorIs(t, err, errTool)
		})
	})
}
