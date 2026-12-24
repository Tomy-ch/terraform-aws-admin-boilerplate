package main

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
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

	t.Run("成功なら 0", func(t *testing.T) {
		t.Parallel()
		mk := filepath.Join(t.TempDir(), "make")
		fakeexec.Write(t, mk, "#!/bin/sh\nexit 0\n", 0o700)

		code, err := runMake(mk, nil, &bytes.Buffer{})

		require.NoError(t, err)
		assert.Equal(t, 0, code)
	})

	t.Run("シグナルで終わったら 128 にシグナルの番号を足した終了コード", func(t *testing.T) {
		t.Parallel()
		mk := filepath.Join(t.TempDir(), "make")
		fakeexec.Write(t, mk, "#!/bin/sh\nkill -9 $$\n", 0o700)

		code, err := runMake(mk, nil, &bytes.Buffer{})

		require.NoError(t, err)
		assert.Equal(t, 137, code)
	})

	t.Run("起動できなければ errTool", func(t *testing.T) {
		t.Parallel()
		_, err := runMake(filepath.Join(t.TempDir(), "無い"), nil, &bytes.Buffer{})

		require.ErrorIs(t, err, errTool)
	})
}

func Test_lockFile(t *testing.T) {
	t.Parallel()

	t.Run("取ったままなら2つ目は待たずに errBusy、外した後は取れる", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "go-test.lock")
		unlock, err := lockFile(path)
		require.NoError(t, err)

		_, err = lockFile(path)
		require.ErrorIs(t, err, errBusy)

		unlock()
		again, err := lockFile(path)
		require.NoError(t, err)
		again()
	})

	t.Run("ロックが symlink なら ELOOP で、指す先を作らない", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, os.Symlink(filepath.Join(dir, "target"), filepath.Join(dir, "go-test.lock")))

		_, err := lockFile(filepath.Join(dir, "go-test.lock"))

		require.ErrorIs(t, err, syscall.ELOOP)
		require.NotErrorIs(t, err, errBusy)
		assert.NoFileExists(t, filepath.Join(dir, "target"))
	})

	t.Run("ロックのファイルを開けなければ、errBusy ではなく開けない理由を返す", func(t *testing.T) {
		t.Parallel()
		_, err := lockFile(filepath.Join(t.TempDir(), "無い", "x.lock"))

		require.ErrorIs(t, err, fs.ErrNotExist)
		require.NotErrorIs(t, err, errBusy)
	})
}
