package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/fakeexec"
)

// launchTree は、起動部を写した木を建て、その直下を返します。bin は tmp/bin/agent-hook に置くもの（空なら置かない）。
func launchTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	src, err := os.ReadFile("launch.sh")
	require.NoError(t, err)
	dir := filepath.Join(root, "scripts", "agent-hook")
	require.NoError(t, os.MkdirAll(dir, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "launch.sh"), src, 0o700))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "tmp", "bin"), 0o750))

	return root
}

// runLaunch は、木 root の起動部を引数 args で走らせ、終了値と出力を返します。
func runLaunch(t *testing.T, root string, args ...string) (int, string, string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), filepath.Join(root, "scripts", "agent-hook", "launch.sh"), args...)
	cmd.Env = append(os.Environ(), "AGENT_HOOK_TEST_EXEC=1", "AGENT_HOOK_TEST_BUILD_ID=x")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	code := 0
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		code = exit.ExitCode()
	} else {
		require.NoError(t, err)
	}

	return code, out.String(), errb.String()
}

func TestLaunchScript(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("実行形式の binary を1度だけ起動し、終了値と出力をそのまま返す", func(t *testing.T) {
			t.Parallel()
			root := launchTree(t)
			self, err := os.ReadFile(os.Args[0])
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(filepath.Join(root, "tmp", "bin", "agent-hook"), self, 0o700))
			code, out, errOut := runLaunch(t, root, "no-such-subcommand")
			assert.Equal(t, exitError, code)
			assert.Empty(t, out)
			assert.Equal(t, msgUsage+"\n", errOut)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		cases := map[string]func(t *testing.T, bin string){
			"binary が無い":                       func(*testing.T, string) {},
			"binary の置き場がディレクトリ":               func(t *testing.T, bin string) { require.NoError(t, os.MkdirAll(bin, 0o750)) },
			"binary が実行できない":                   func(t *testing.T, bin string) { require.NoError(t, os.WriteFile(bin, []byte("x"), 0o600)) },
			"binary の起動に失敗する（interpreter が無い）": func(t *testing.T, bin string) { fakeexec.Write(t, bin, "#!/nonexistent/interpreter\n", 0o700) },
			"binary の置き場に shebang の無い実行ビットつきのテキスト": func(t *testing.T, bin string) {
				require.NoError(t, os.WriteFile(bin, []byte("echo started > \"$0.ran\"; this is ( not a binary\n"), 0o700))
			},
			"binary の置き場に shell の script": func(t *testing.T, bin string) { fakeexec.Write(t, bin, "#!/bin/sh\nexit 2\n", 0o700) },
		}
		for name, setup := range cases {
			t.Run(name+"なら、path を含まない固定の1行で 1", func(t *testing.T) {
				t.Parallel()
				root := launchTree(t)
				setup(t, filepath.Join(root, "tmp", "bin", "agent-hook"))
				code, out, errOut := runLaunch(t, root, "command-guard")
				assert.Equal(t, 1, code)
				assert.Empty(t, out)
				assert.Equal(t, 1, strings.Count(errOut, "\n"), errOut)
				assert.True(t, strings.HasPrefix(errOut, "agent-hook: "), errOut)
				assert.NotContains(t, errOut, root)
				assert.NoFileExists(t, filepath.Join(root, "tmp", "bin", "agent-hook.ran"), "起動部は実行形式でないものを起動しない")
			})
		}
	})
}
