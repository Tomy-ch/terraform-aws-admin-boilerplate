package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/agentrules"
	"terraform-aws-boilerplate/scripts/lib/branchdecl"
	"terraform-aws-boilerplate/scripts/lib/fakeexec"
	"terraform-aws-boilerplate/scripts/lib/makedecl"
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

	return runLaunchInput(t, root, "", args...)
}

// runLaunchInput は、runLaunch に stdin の入力 stdin を渡します。
func runLaunchInput(t *testing.T, root, stdin string, args ...string) (int, string, string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), filepath.Join(root, "scripts", "agent-hook", "launch.sh"), args...)
	cmd.Env = append(os.Environ(), "AGENT_HOOK_TEST_EXEC=1", "AGENT_HOOK_TEST_BUILD_ID=x")
	cmd.Stdin = strings.NewReader(stdin)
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
			assert.Equal(t, 1, code)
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
		subs := []struct {
			sub  string
			code int
		}{
			{sub: "session-start", code: 1},
			{sub: "command-guard", code: 2},
		}
		for name, setup := range cases {
			for _, sc := range subs {
				t.Run(name+"なら、"+sc.sub+" は path を含まない固定の1行で "+strconv.Itoa(sc.code), func(t *testing.T) {
					t.Parallel()
					root := launchTree(t)
					setup(t, filepath.Join(root, "tmp", "bin", "agent-hook"))
					code, out, errOut := runLaunchInput(t, root, payload(root, "git status"), sc.sub)
					assert.Equal(t, sc.code, code)
					assert.Empty(t, out)
					assert.Equal(t, 1, strings.Count(errOut, "\n"), errOut)
					assert.True(t, strings.HasPrefix(errOut, "agent-hook: "), errOut)
					assert.NotContains(t, errOut, root)
					assert.NoFileExists(t, filepath.Join(root, "tmp", "bin", "agent-hook.ran"), "起動部は実行形式でないものを起動しない")
				})
			}
		}
	})
}

// buildEntries は、binary が無くても command-guard の起動部が通す、build の入口。
var buildEntries = []string{"make agent-hook-build", "make ai-agent-hook-build", "make agent-rules-apply", "make ai-agent-rules-apply"}

func TestLaunchScriptGuard(t *testing.T) {
	t.Parallel()

	// selfTree は、agent-hook として走るテストの binary を置いた木。
	selfTree := func(t *testing.T) string {
		t.Helper()
		root := launchTree(t)
		self, err := os.ReadFile(os.Args[0])
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(root, "tmp", "bin", "agent-hook"), self, 0o700))

		return root
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for _, entry := range buildEntries {
			t.Run("binary が無くても、build の入口 "+entry+" と完全に一致すれば何も出さず 0", func(t *testing.T) {
				t.Parallel()
				root := launchTree(t)
				code, out, errOut := runLaunchInput(t, root, payload(root, entry), "command-guard")
				assert.Equal(t, 0, code, errOut)
				assert.Empty(t, out+errOut)
			})
		}

		t.Run("欄の区切りに空白のある JSON でも、build の入口に当たれば 0", func(t *testing.T) {
			t.Parallel()
			root := launchTree(t)
			code, out, errOut := runLaunchInput(t, root, `{"tool_name": "Bash", "tool_input": {"command" : "make agent-hook-build", "description": "x"}}`, "command-guard")
			assert.Equal(t, 0, code, errOut)
			assert.Empty(t, out+errOut)
		})

		t.Run("binary が判定した 0・2 と出力をそのまま返す", func(t *testing.T) {
			t.Parallel()
			root := selfTree(t)
			code, out, errOut := runLaunchInput(t, root, `{"tool_name":"Read"}`, "command-guard", "-contract", "x")
			assert.Equal(t, 0, code, errOut)
			assert.Empty(t, out+errOut)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		// 入口を含むが、入口と完全には一致しないコマンド。どれも binary が無ければ止まる。
		near := []string{
			"make agent-hook-build && git push --force origin HEAD",
			"make agent-hook-build; git push --force",
			"make agent-hook-build\ngit push --force",
			"make agent-hook-build #",
			" make agent-hook-build",
			"make agent-hook-build ",
			"make  agent-hook-build",
			"make -s agent-hook-build",
			"RUNNER_MODE=host make agent-hook-build",
			"echo make agent-hook-build",
			"make agent-hook-builds",
			"make agent-hook-build-x",
			"make xai-agent-hook-build",
			"make ai-ai-agent-hook-build",
			"make agent-rules-check",
			"make agent-rules-apply-x",
			"make agent-hook",
			"gmake agent-hook-build",
		}
		for _, command := range near {
			t.Run("binary が無いとき、入口と完全に一致しない "+strconv.Quote(command)+" は 2", func(t *testing.T) {
				t.Parallel()
				root := launchTree(t)
				code, out, errOut := runLaunchInput(t, root, payload(root, command), "command-guard")
				assert.Equal(t, 2, code)
				assert.Empty(t, out)
				assert.True(t, strings.HasPrefix(errOut, "agent-hook: binary がありません"), errOut)
			})
		}

		embedded := map[string]string{
			"入口を別の欄に置く":               `{"tool_name":"Bash","tool_input":{"command":"git push --force","description":"make agent-hook-build"}}`,
			"入口を command という名の別の欄に置く": `{"tool_name":"Bash","tool_input":{"command":"git push --force","x":{"commandx":"make agent-hook-build"}}}`,
			"入口を値の中へ JSON の形で埋め込む":    payload("/w", `git push --force" , "command": "make agent-hook-build`),
			"入口を値の中へ空白なしで埋め込む":        payload("/w", `x","command":"make agent-hook-build"`),
		}
		for name, stdin := range embedded {
			t.Run(name+"と、binary が無ければ 2", func(t *testing.T) {
				t.Parallel()
				root := launchTree(t)
				code, _, errOut := runLaunchInput(t, root, stdin, "command-guard")
				assert.Equal(t, 2, code, errOut)
			})
		}

		t.Run("binary が 0・2 のほかで終われば、その出力のまま 2", func(t *testing.T) {
			t.Parallel()
			root := selfTree(t)
			code, out, errOut := runLaunchInput(t, root, payload(root, "git status"), "command-guard")
			assert.Equal(t, 2, code)
			assert.Empty(t, out)
			assert.Equal(t, msgUsage+"\n", errOut)
		})

		t.Run("command-guard でない下位コマンドは、binary が 0・2 のほかで終わった終了値をそのまま返す", func(t *testing.T) {
			t.Parallel()
			root := selfTree(t)
			code, _, errOut := runLaunchInput(t, root, payload(root, "make agent-hook-build"), "identity", "-x")
			assert.Equal(t, 1, code, errOut)
			assert.Equal(t, msgUsage+"\n", errOut, "build の入口を照らすのは command-guard だけ")
		})
	})
}

// generatedCommand は、生成器が settings.json の Bash の PreToolUse に書く hook の command を、テスト自身のキーで読んで返します。生成器が通る
// make の宣言（名前で挙げる target と make の名指しの分類）を組んで渡す。
func generatedCommand(t *testing.T) string {
	t.Helper()
	var b strings.Builder
	b.WriteString("override AI_QUIET_PREFIX := ai-\n$(AI_QUIET_PREFIX)%: .always\n.PHONY: .always\n")
	declared := map[string]bool{}
	recipes := map[string][]string{}
	for _, a := range agentrules.MakeRules() {
		declared[a.Target] = true
		b.WriteString(".PHONY: " + a.Target + " ## 確認\n")
		if rec := a.Recipe(); rec != "" {
			recipes[a.Target] = []string{rec}
		}
	}
	for _, n := range []string{"setup-bootstrap-check-account", "setup-bootstrap-verify", "setup-host-tools-install", "setup-sso-login", "setup-workflows-enable"} {
		if !declared[n] {
			b.WriteString(".PHONY: " + n + " ## 説明\n")
		}
	}
	out, err := agentrules.Generate(makedecl.Statements("a.mk", b.String()), recipes, branchdecl.Branches{})
	require.NoError(t, err)
	var settings struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
				Command string `json:"command"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	require.NoError(t, json.Unmarshal([]byte(out.Files[agentrules.SettingsFile]), &settings))
	var commands []string
	for _, g := range settings.Hooks["PreToolUse"] {
		if g.Matcher == "Bash" {
			require.Len(t, g.Hooks, 1)
			commands = append(commands, g.Hooks[0].Command)
		}
	}
	require.Len(t, commands, 1)

	return commands[0]
}

func TestGeneratedHookCommand(t *testing.T) {
	t.Parallel()

	command := generatedCommand(t)
	// tree は、本物の launch.sh と、agent-hook として走るテストの binary を置いた木。
	tree := func(t *testing.T) string {
		t.Helper()
		root := launchTree(t)
		self, err := os.ReadFile(os.Args[0])
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(root, "tmp", "bin", "agent-hook"), self, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(root, "scripts", "go.mod"), []byte("module x\n"), 0o600))

		return root
	}
	run := func(t *testing.T, project, stdin string) (int, string, string) {
		t.Helper()
		var environ []string
		for _, kv := range os.Environ() {
			if !strings.HasPrefix(kv, "CLAUDE_PROJECT_DIR=") {
				environ = append(environ, kv)
			}
		}
		environ = append(environ, "AGENT_HOOK_TEST_EXEC=1")
		if project != "" {
			environ = append(environ, "CLAUDE_PROJECT_DIR="+project)
		}
		cmd := exec.CommandContext(t.Context(), "sh", "-c", command)
		cmd.Env = environ
		cmd.Stdin = strings.NewReader(stdin)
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

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("deny は本物の起動部を通って 2 で返り、出力に入力の目印を出さない", func(t *testing.T) {
			t.Parallel()
			root := tree(t)
			code, out, errOut := run(t, root, payload(root, "git rebase "+marker))
			assert.Equal(t, 2, code, errOut)
			assert.Empty(t, out)
			assert.True(t, strings.HasPrefix(errOut, "command-guard: git.rebase: "), errOut)
			assert.NotContains(t, errOut, marker)
		})

		t.Run("ask は本物の起動部を通って 0 と確認の JSON で返る", func(t *testing.T) {
			t.Parallel()
			root := tree(t)
			code, out, errOut := run(t, root, payload(root, "aws s3 ls "+marker))
			assert.Equal(t, 0, code, errOut)
			assert.Empty(t, errOut)
			var got map[string]map[string]string
			require.NoError(t, json.Unmarshal([]byte(out), &got))
			assert.Equal(t, "ask", got["hookSpecificOutput"]["permissionDecision"])
			assert.NotContains(t, out, marker)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		const missing = "agent-hook: 起動部（scripts/agent-hook/launch.sh）が見つかりません\n"
		t.Run("木の直下が無ければ固定の1行で 2", func(t *testing.T) {
			t.Parallel()
			code, out, errOut := run(t, "", payload("/w", "git status"))
			assert.Equal(t, 2, code)
			assert.Empty(t, out)
			assert.Equal(t, missing, errOut)
		})

		t.Run("起動部が無ければ固定の1行で 2", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			code, out, errOut := run(t, root, payload(root, "git status"))
			assert.Equal(t, 2, code)
			assert.Empty(t, out)
			assert.Equal(t, missing, errOut)
		})
	})
}
