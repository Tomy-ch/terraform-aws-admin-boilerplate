package main

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/fakeexec"
)

func Test_runMake(t *testing.T) {
	t.Parallel()

	t.Run("標準出力と標準エラーを out へ書き、終了コードを返す。標準入力は空", func(t *testing.T) {
		t.Parallel()
		mk := filepath.Join(t.TempDir(), "make")
		fakeexec.Write(t, mk, "#!/bin/sh\necho \"out $*\"\necho err >&2\nif read -r line; then echo \"stdin=$line\"; else echo stdin-eof; fi\nexit 4\n", 0o700)
		var out bytes.Buffer

		code, err := runMake(mk, []string{"--", "go-test"}, &out)

		require.NoError(t, err)
		assert.Equal(t, 4, code)
		assert.Contains(t, out.String(), "out -- go-test\n")
		assert.Contains(t, out.String(), "err\n")
		assert.Contains(t, out.String(), "stdin-eof\n")
	})

	t.Run("起動できなければ errTool", func(t *testing.T) {
		t.Parallel()
		_, err := runMake(filepath.Join(t.TempDir(), "無い"), nil, &bytes.Buffer{})

		assert.ErrorIs(t, err, errTool)
	})
}

func Test_lockFile(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "go-test.lock")
	unlock, err := lockFile(path)
	require.NoError(t, err)

	_, err = lockFile(path)
	require.ErrorIs(t, err, errBusy, "取ったままなら2つ目は待たずに errBusy")

	unlock()
	again, err := lockFile(path)
	require.NoError(t, err, "外した後は取れる")
	again()

	_, err = lockFile(filepath.Join(t.TempDir(), "無い", "x.lock"))
	assert.Error(t, err)
	assert.NotErrorIs(t, err, errBusy)
}
