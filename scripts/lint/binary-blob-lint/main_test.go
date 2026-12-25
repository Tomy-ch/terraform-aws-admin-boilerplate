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
		require.ErrorIs(t, run(nil, &bytes.Buffer{}, command, environ), errUsage)
		require.ErrorIs(t, run([]string{"scan"}, &bytes.Buffer{}, command, environ), errUsage)
	})

	t.Run("check へ渡す", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		require.ErrorIs(t, run([]string{"check", "-no-such-flag"}, &out, command, environ), errUsage)
		assert.Contains(t, out.String(), "-no-such-flag", "check の flag の解釈に届いている")
	})
}

func Test_report(t *testing.T) {
	t.Parallel()

	t.Run("成功なら何も書かず 0", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		assert.Equal(t, 0, report(nil, &out))
		assert.Empty(t, out.String())
	})

	for name, c := range map[string]struct {
		err  error
		want int
	}{
		"実行形式が在る":   {errFound, 1},
		"使い方の誤り":    {errUsage, 2},
		"起点が空":      {errNoBase, 2},
		"解決できない":    {errUnresolved, 2},
		"git の失敗":   {errGit, 2},
		"0件":        {errNoCommits, 2},
		"道具を起動できない": {toolrun.ErrTool, 2},
	} {
		t.Run(name+"を1行で書き、違反だけを 1 にする", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			assert.Equal(t, c.want, report(xerrors.Wrap(c.err, "x"), &out))
			assert.True(t, strings.HasPrefix(out.String(), "❌ binary-blob-lint: "), out.String())
			assert.Equal(t, 1, strings.Count(out.String(), "\n"))
		})
	}
}
