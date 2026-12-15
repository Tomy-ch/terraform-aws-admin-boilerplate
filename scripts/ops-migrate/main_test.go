package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

var testNow = time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)

const soundControl = `{"version":1,"rules":[
{"id":"read-key","match":["kms","describe-key","--key-id","*"],"action":"allow","reason":"鍵の状態を読む"}
]}`

// writeControl は、一時ディレクトリに制御ファイルを置き、そのディレクトリと名前を返す。
func writeControl(t *testing.T, body string) (dir, name string) {
	t.Helper()

	dir = t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "control.json"), []byte(body), 0o600))

	return dir, "control.json"
}

func Test_run(t *testing.T) {
	t.Parallel()

	t.Run("通る制御ファイルは 0 で、stderr に何も書かない", func(t *testing.T) {
		t.Parallel()

		dir, name := writeControl(t, soundControl)
		var out, errOut bytes.Buffer
		assert.Equal(t, 0, run([]string{"check", "-control", name}, &out, &errOut, dir, testNow))
		assert.Contains(t, out.String(), "ルール 1 件を検査しました")
		assert.Empty(t, errOut.String())
	})

	t.Run("違反は 1 で、stderr に1行で書く", func(t *testing.T) {
		t.Parallel()

		dir, name := writeControl(t, `{"version":1,"rules":[{"id":"a","match":["kms","describe-key","--key-id","*"],"action":"allow","reason":""}]}`)
		var out, errOut bytes.Buffer
		assert.Equal(t, 1, run([]string{"check", "-control", name}, &out, &errOut, dir, testNow))
		assert.Contains(t, errOut.String(), "❌ ops-migrate: control.json: 1 件: 制御ファイルの検査が落ちました")
	})

	t.Run("使い方の誤りは 2", func(t *testing.T) {
		t.Parallel()

		var out, errOut bytes.Buffer
		assert.Equal(t, 2, run(nil, &out, &errOut, t.TempDir(), testNow))
		assert.Contains(t, errOut.String(), errUsage.Error())
	})
}

func Test_dispatch(t *testing.T) {
	t.Parallel()

	for name, args := range map[string][]string{
		"サブコマンドが無い":    nil,
		"知らないサブコマンド":   {"plan"},
		"知らない flag":    {"check", "-no-such-flag"},
		"-control が無い": {"check"},
		"-control が空":  {"check", "-control", ""},
		"余分な位置の引数が在る":  {"check", "-control", "a.json", "b.json"},
	} {
		t.Run(name+"なら errUsage", func(t *testing.T) {
			t.Parallel()

			require.ErrorIs(t, dispatch(args, &bytes.Buffer{}, t.TempDir(), testNow), errUsage)
		})
	}

	t.Run("check は作業ディレクトリから相対の path を読む", func(t *testing.T) {
		t.Parallel()

		dir, name := writeControl(t, soundControl)
		require.NoError(t, dispatch([]string{"check", "-control", name}, &bytes.Buffer{}, dir, testNow))
	})
}

func Test_exitCode(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		err  error
		want int
	}{
		"成功は 0":           {nil, 0},
		"違反は 1":           {xerrors.Wrap(errViolation, "x"), 1},
		"canary の不成立は 1":  {xerrors.Wrap(errCanary, "x"), 1},
		"使い方の誤りは 2":       {xerrors.Wrap(errUsage, "x"), 2},
		"読めない入力は 2":       {xerrors.Wrap(errRead, "x"), 2},
		"解釈できない制御ファイルは 2": {xerrors.Wrap(errShape, "x"), 2},
		"ルール0件は 2":        {xerrors.Wrap(errNoRules, "x"), 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, c.want, exitCode(c.err))
		})
	}
}
