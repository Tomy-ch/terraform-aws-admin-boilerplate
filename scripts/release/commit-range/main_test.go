package main

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/toolrun"
	"scripts/lib/xerrors"
)

// t.Setenv はプロセスの env を変えるので、このテストは並行に走らせない。
func Test_gitEnv(t *testing.T) {
	t.Run("このプロセスの env から GIT_DIR を外し、PATH を残す", func(t *testing.T) {
		t.Setenv("GIT_DIR", "/x")
		env, err := gitEnv()
		require.NoError(t, err)
		for _, kv := range env {
			assert.False(t, strings.HasPrefix(kv, "GIT_DIR="), kv)
		}
		assert.Contains(t, env, "PATH="+os.Getenv("PATH"))
	})
}

func Test_run(t *testing.T) {
	t.Parallel()

	t.Run("サブコマンドが無いか知らなければ errUsage", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, run(nil, &bytes.Buffer{}, command, noEnv), errUsage)
		require.ErrorIs(t, run([]string{"count"}, &bytes.Buffer{}, command, noEnv), errUsage)
	})

	t.Run("check へ渡す", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		require.ErrorIs(t, run([]string{"check", "-no-such-flag"}, &out, command, noEnv), errUsage)
		assert.Contains(t, out.String(), "-no-such-flag", "check の flag の解釈に届いている")
	})

	for name, c := range map[string]struct {
		step, suffix, body string
		want               error
	}{
		"実行形式が無ければ成功":          {stepRead, "out", shaB + " blob 1\nx\n", nil},
		"実行形式が在れば errFound":    {stepRead, "out", shaB + " blob 8\n" + elf + "\n", errFound},
		"git が rc≠0 なら errGit": {stepObjects, "rc", "128", errGit},
	} {
		t.Run("blobs の結果をそのまま返す: "+name, func(t *testing.T) {
			t.Parallel()
			f := fakeRange(t)
			f.Set(c.step, c.suffix, c.body)
			require.ErrorIs(t, run([]string{"blobs", "-from", "a", "-to", "b"}, new(bytes.Buffer), f.Tool(), environ), c.want)
		})
	}
}

func Test_report(t *testing.T) {
	t.Parallel()

	t.Run("成功なら何も書かず 0", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		assert.Equal(t, 0, report(nil, &out))
		assert.Empty(t, out.String())
	})

	for name, err := range map[string]error{
		"使い方の誤り":    xerrors.Wrap(errUsage, "x"),
		"起点が空":      errNoBase,
		"解決できない":    xerrors.Wrap(errUnresolved, "x"),
		"git の失敗":   xerrors.Wrap(errGit, "x"),
		"浅い取得":      xerrors.Wrap(errShallow, "x"),
		"0件":        xerrors.Wrap(errNoCommits, "x"),
		"道具を起動できない": xerrors.Wrap(toolrun.ErrTool, "x"),
	} {
		t.Run(name+"は1行で書き、終了コード 2（commitlint の違反の 1 と分ける）", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			assert.Equal(t, 2, report(err, &out))
			assert.True(t, strings.HasPrefix(out.String(), "❌ commit-range: "), out.String())
			assert.Equal(t, 1, strings.Count(out.String(), "\n"))
		})
	}

	t.Run("-allow-empty の0件だけは終了コード 3 で、失敗として報告しない", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		assert.Equal(t, 3, report(errEmptyRange, &out))
		assert.Empty(t, out.String())
	})

	t.Run("実行形式の所見だけは終了コード 1", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		assert.Equal(t, 1, report(xerrors.Wrap(errFound, "3 件"), &out))
		assert.Equal(t, "❌ commit-range: 3 件: "+errFound.Error()+"\n", out.String())
	})
}
