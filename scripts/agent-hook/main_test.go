package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/agent-hook/internal/hookpayload"
	"terraform-aws-boilerplate/scripts/lib/agentrules"
	"terraform-aws-boilerplate/scripts/lib/testenv"
)

// marker は、コマンド・入力・テスト用の Makefile に置く目印。出力のどこにも出てはならない。
const marker = "MARKER-7f3a-not-a-secret"

// project は、テスト用の木 S に、目印を含む target と binary の入力の一部（go.mod）を足した木を建て、その直下を返します。
func project(t *testing.T) string {
	t.Helper()

	root := buildTrees(t)
	s := filepath.Join(root, "S")
	mk, err := os.ReadFile(filepath.Join(s, "Makefile"))
	require.NoError(t, err)
	mk = append(mk, []byte("\n.PHONY: ci-apply-"+marker+" ## "+marker+"\n")...)
	require.NoError(t, os.WriteFile(filepath.Join(s, "Makefile"), mk, 0o600))
	require.NoError(t, os.MkdirAll(filepath.Join(s, "scripts"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(s, "scripts", "go.mod"), []byte("module x\n"), 0o600))

	return s
}

// payload は、PreToolUse の Bash の入力。
func payload(cwd, command string) string {
	b, err := json.Marshal(map[string]any{
		"session_id": marker, "cwd": cwd, "hook_event_name": "PreToolUse", "tool_name": "Bash",
		"tool_input": map[string]string{"command": command}, "transcript_path": "/x/" + marker,
	})
	if err != nil {
		panic(err)
	}

	return string(b)
}

// notTree は、どの木の中でもないとする toplevel。
func notTree(string) (string, error) { return "", errNoToplevel }

// testEnv は、dir を木の直下とし、id を埋め込んだとする外界。
func testEnv(dir, id, stdin string) (env, *bytes.Buffer, *bytes.Buffer) {
	var out, errb bytes.Buffer

	return env{
		stdin: strings.NewReader(stdin), stdout: &out, stderr: &errb, lookup: func(context.Context) func(string) (string, error) { return notTree }, buildID: id,
		executable:      func() (string, error) { return "", os.ErrNotExist },
		spawnBackground: func(context.Context, ...string) error { return nil },
		getenv: func(k string) string {
			if k == "CLAUDE_PROJECT_DIR" {
				return dir
			}

			return ""
		},
	}, &out, &errb
}

func Test_main(t *testing.T) {
	t.Parallel()

	dir := project(t)
	contract := agentrules.Contract()
	run := func(t *testing.T, stdin string, extraEnv []string, args ...string) (int, string, string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), os.Args[0], args...)
		cmd.Env = append(os.Environ(), "AGENT_HOOK_TEST_EXEC=1", "CLAUDE_PROJECT_DIR="+dir)
		cmd.Env = append(cmd.Env, extraEnv...)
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
	guardArgs := []string{"command-guard", "-contract", contract}

	cases := []struct {
		name  string
		stdin string
		env   []string
		args  []string
		code  int
		ask   bool
		// stderr は、固定の1行の期待（空なら照らさない）。notice が在れば、stderr は1行目の頭の期待で、2行目が notice。
		stderr string
		notice string
	}{
		{name: "deny に当たれば 2", stdin: payload(dir, "git rebase "+marker), args: guardArgs, code: 2},
		{name: "目印を含む make の deny も 2", stdin: payload(dir, "make ci-apply-"+marker), args: guardArgs, code: 2},
		{name: "ask に当たれば 0 で ask の JSON", stdin: payload(dir, "aws ec2 delete-vpc --vpc-id "+marker), args: guardArgs, code: 0, ask: true},
		{name: "aws の読み取りは規則なしで 0", stdin: payload(dir, "aws s3 ls "+marker), args: guardArgs, code: 0},
		{name: "当たらなければ 0", stdin: payload(dir, "git status "+marker), args: guardArgs, code: 0},
		{name: "Bash でない道具は、event に要る欄を見る前に 0", stdin: `{"tool_name":"Read"}`, args: guardArgs, code: 0},
		{name: "Bash でない道具は 0", stdin: `{"cwd":"/w","hook_event_name":"PreToolUse","tool_name":"Edit","tool_input":{"file_path":"` + marker + `"}}`, args: guardArgs, code: 0},
		{name: "shell として読めず、監視する道具の名前を含めば 2", stdin: payload(dir, `terraform apply "`+marker), args: guardArgs, code: 2},
		{name: "shell として読めず、含まなければ 0", stdin: payload(dir, `echo "`+marker), args: guardArgs, code: 0},
		{name: "任意の欄が null なら 1", stdin: `{"session_id":null,"cwd":"/w","hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"` + marker + `"}}`, args: guardArgs, code: 1, stderr: "agent-hook: hook の入力が読めません\n"},
		{name: "cwd が文字列でなければ 1", stdin: `{"cwd":1,"hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"` + marker + `"}}`, args: guardArgs, code: 1, stderr: "agent-hook: hook の入力が読めません\n"},
		{name: "下位コマンドが panic すれば 1", stdin: payload(dir, "git status "+marker), env: []string{"AGENT_HOOK_TEST_PANIC=1"}, args: guardArgs, code: 1, stderr: "agent-hook: 内部の誤り\n"},
		{name: "JSON として読めなければ 1", stdin: `{"` + marker, args: guardArgs, code: 1},
		{name: "tool_name が無ければ 1", stdin: `{"cwd":"/w","hook_event_name":"PreToolUse","tool_input":{}}`, args: guardArgs, code: 1},
		{name: "tool_name が文字列でなければ 1", stdin: `{"cwd":"/w","hook_event_name":"PreToolUse","tool_name":1,"tool_input":{}}`, args: guardArgs, code: 1},
		{name: "command が無ければ 1", stdin: `{"cwd":"/w","hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{}}`, args: guardArgs, code: 1},
		{name: "command が空なら 1", stdin: payload(dir, ""), args: guardArgs, code: 1},
		{name: "command が文字列でなければ 1", stdin: `{"cwd":"/w","hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":1}}`, args: guardArgs, code: 1},
		{name: "cwd が無ければ 1", stdin: `{"hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"x"}}`, args: guardArgs, code: 1},
		{name: "cwd が空なら 1", stdin: payload("", "git status"), args: guardArgs, code: 1},
		{name: "下位コマンドが無ければ 1", stdin: payload(dir, "git status"), code: 1},
		{name: "知らない下位コマンドは 1", stdin: payload(dir, "git status"), args: []string{"session-" + marker}, code: 1},
		{name: "-contract が無ければ 1", stdin: payload(dir, "git status"), args: []string{"command-guard"}, code: 1},
		{name: "設定だけ古い（契約の版が違う）なら binary の表で判定し、deny の1行に古いことを添えて 2", stdin: payload(dir, "git rebase "+marker), args: []string{"command-guard", "-contract", "x" + contract}, code: 2, stderr: "command-guard: git.rebase: ", notice: msgGuardContract},
		{name: "識別も契約も違えば、deny の2行目は契約の知らせ", stdin: payload(dir, "git rebase "+marker), env: []string{"AGENT_HOOK_TEST_BUILD_ID=stale"}, args: []string{"command-guard", "-contract", "x" + contract}, code: 2, stderr: "command-guard: git.rebase: ", notice: msgGuardContract},
		{name: "binary だけ古い（埋め込んだ識別が違う）なら binary の表で判定し、deny の1行に古いことを添えて 2", stdin: payload(dir, "git rebase "+marker), env: []string{"AGENT_HOOK_TEST_BUILD_ID=stale"}, args: guardArgs, code: 2, stderr: "command-guard: git.rebase: ", notice: msgGuardStale},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			code, out, errOut := run(t, tc.stdin, tc.env, tc.args...)
			assert.Equal(t, tc.code, code, "stderr: %s", errOut)
			assert.NotContains(t, out, marker)
			assert.NotContains(t, errOut, marker)
			assert.NotContains(t, out, dir)
			assert.NotContains(t, errOut, dir)
			if tc.ask {
				var got map[string]map[string]string
				require.NoError(t, json.Unmarshal([]byte(out), &got))
				assert.Equal(t, "ask", got["hookSpecificOutput"]["permissionDecision"])
				assert.Equal(t, "PreToolUse", got["hookSpecificOutput"]["hookEventName"])
			} else {
				assert.Empty(t, out)
			}
			switch {
			case tc.notice != "":
				lines := strings.Split(strings.TrimSuffix(errOut, "\n"), "\n")
				require.Len(t, lines, 2, errOut)
				assert.True(t, strings.HasPrefix(lines[0], tc.stderr), errOut)
				assert.Equal(t, tc.notice, lines[1])
			case tc.stderr != "":
				assert.Equal(t, tc.stderr, errOut)
			}
			if tc.code == 1 {
				assert.Equal(t, 1, strings.Count(errOut, "\n"), errOut)
			}
		})
	}
}

func Test_execute(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("hook の入力を読む下位コマンドへ入力を渡す", func(t *testing.T) {
			t.Parallel()
			dir := project(t)
			id, err := sourceHash(t.Context(), dir)
			require.NoError(t, err)
			e, _, errb := testEnv(dir, id, payload(dir, "git rebase main"))
			assert.Equal(t, 2, execute([]string{"command-guard", "-contract", agentrules.Contract()}, e))
			assert.Contains(t, errb.String(), "command-guard: git.rebase: ")
		})

		t.Run("入力を読まない下位コマンドは stdin を読まない", func(t *testing.T) {
			t.Parallel()
			dir := project(t)
			e, out, _ := testEnv(dir, "", "")
			e.stdin = failingReader{}
			assert.Equal(t, 0, execute([]string{"identity", "-root", dir}, e))
			assert.NotEmpty(t, out.String())
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("stdin を読めなければ 1", func(t *testing.T) {
			t.Parallel()
			e, _, errb := testEnv(t.TempDir(), "", "")
			e.stdin = failingReader{}
			assert.Equal(t, 1, execute([]string{"command-guard", "-contract", "x"}, e))
			assert.Equal(t, msgPayload+"\n", errb.String())
		})

		t.Run("hook の入力を期限までに読み終えなければ、固定の1行で 1", func(t *testing.T) {
			t.Parallel()
			e, _, errb := testEnv(t.TempDir(), "", "")
			r, w := io.Pipe()
			t.Cleanup(func() { _ = w.Close() })
			e.stdin = r
			e.deadline = 50 * time.Millisecond
			assert.Equal(t, 1, execute([]string{"command-guard", "-contract", "x"}, e))
			assert.Equal(t, msgDeadline+"\n", errb.String())
		})

		t.Run("panic は固定の1行で 1", func(t *testing.T) {
			t.Parallel()
			e, _, errb := testEnv(t.TempDir(), "", payload("/w", "git status"))
			e.getenv = func(string) string { panic("x") }
			assert.Equal(t, 1, execute([]string{"command-guard", "-contract", "x"}, e))
			assert.Equal(t, msgInternal+"\n", errb.String())
		})

		t.Run("下位コマンドが無いか知らなければ 1", func(t *testing.T) {
			t.Parallel()
			e, _, errb := testEnv(t.TempDir(), "", "")
			assert.Equal(t, 1, execute(nil, e))
			assert.Equal(t, 1, execute([]string{"x"}, e))
			assert.Equal(t, strings.Repeat(msgUsage+"\n", 2), errb.String())
		})
	})
}

// errTestRead は、failingReader が返す誤り。
var errTestRead = errors.New("読めない")

// failingReader は、読むと errTestRead を返す。
type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errTestRead }

func Test_newFlags(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("知らない flag は誤りを返し、何も出さない", func(t *testing.T) {
			t.Parallel()
			fs := newFlags("x")
			require.Error(t, fs.Parse([]string{"-nope"}))
		})
	})
}

func Test_runCommandGuard(t *testing.T) {
	t.Parallel()

	bash := func(cwd, command string) hookpayload.Payload {
		p, err := hookpayload.Parse([]byte(payload(cwd, command)))
		if err != nil {
			panic(err)
		}

		return p
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("判定を返し、木の直下は CLAUDE_PROJECT_DIR の直下とする", func(t *testing.T) {
			t.Parallel()
			dir := project(t)
			id, err := sourceHash(t.Context(), dir)
			require.NoError(t, err)
			e, out, _ := testEnv(dir, id, "")
			assert.Equal(t, 0, runCommandGuard(t.Context(), []string{"-contract", agentrules.Contract()}, bash(dir, "terraform import a b"), e))
			assert.Contains(t, out.String(), `"permissionDecision":"ask"`)
		})

		t.Run("binary か設定が古くても判定し、古いことを添える", func(t *testing.T) {
			t.Parallel()
			dir := project(t)
			id, err := sourceHash(t.Context(), dir)
			require.NoError(t, err)
			cases := []struct {
				name    string
				id      string
				args    []string
				command string
				code    int
				notice  string
				ask     bool
			}{
				{name: "埋め込んだ識別が無いとき、当たらなければ 0 で知らせを文脈へ", id: "", args: []string{"-contract", agentrules.Contract()}, command: "git status", notice: msgGuardStale},
				{name: "契約の版が違うとき、当たらなければ 0 で知らせを文脈へ", id: id, args: []string{"-contract", "x"}, command: "git status", notice: msgGuardContract},
				{name: "埋め込んだ識別が無いとき、ask は確認に知らせを添える", id: "", args: []string{"-contract", agentrules.Contract()}, command: "terraform import a b", notice: msgGuardStale, ask: true},
				{name: "契約の版が違うとき、ask は確認に知らせを添える", id: id, args: []string{"-contract", "x"}, command: "terraform import a b", notice: msgGuardContract, ask: true},
				{name: "識別も契約も違うとき、契約の知らせを優先する", id: "", args: []string{"-contract", "x"}, command: "git status", notice: msgGuardContract},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					t.Parallel()
					e, out, errb := testEnv(dir, tc.id, "")
					assert.Equal(t, 0, runCommandGuard(t.Context(), tc.args, bash(dir, tc.command), e))
					assert.Empty(t, errb.String())
					var got map[string]map[string]string
					require.NoError(t, json.Unmarshal(out.Bytes(), &got))
					assert.Equal(t, tc.notice, got["hookSpecificOutput"]["additionalContext"])
					assert.Equal(t, "PreToolUse", got["hookSpecificOutput"]["hookEventName"])
					if tc.ask {
						assert.Equal(t, "ask", got["hookSpecificOutput"]["permissionDecision"])
					} else {
						assert.NotContains(t, got["hookSpecificOutput"], "permissionDecision")
					}
				})
			}
		})

		t.Run("表が渡す -agent claude を受ける", func(t *testing.T) {
			t.Parallel()
			dir := project(t)
			id, err := sourceHash(t.Context(), dir)
			require.NoError(t, err)
			e, out, _ := testEnv(dir, id, "")
			assert.Equal(t, 0, runCommandGuard(t.Context(), []string{"-agent", "claude", "-contract", agentrules.Contract()}, bash(dir, "terraform import a b"), e))
			assert.Contains(t, out.String(), `"permissionDecision":"ask"`)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		dir := project(t)
		id, err := sourceHash(t.Context(), dir)
		require.NoError(t, err)
		cases := []struct {
			name string
			dir  string
			id   string
			args []string
			msg  string
		}{
			{name: "CLAUDE_PROJECT_DIR が無い", dir: "", id: id, args: []string{"-contract", agentrules.Contract()}, msg: msgProject},
			{name: "余計な引数", dir: dir, id: id, args: []string{"-contract", "x", "y"}, msg: msgUsage},
			{name: "Claude Code でないエージェント", dir: dir, id: id, args: []string{"-agent", "codex", "-contract", agentrules.Contract()}, msg: msgUsage},
		}
		t.Run("binary の入力の source を読めなければ、判定せずに固定の1行で 1", func(t *testing.T) {
			t.Parallel()
			testenv.RequireNonRoot(t, "特権実行では読めないファイルも読めるため検証できない")
			dir := project(t)
			id, err := sourceHash(t.Context(), dir)
			require.NoError(t, err)
			require.NoError(t, os.Chmod(filepath.Join(dir, "scripts", "go.mod"), 0o000))
			e, out, errb := testEnv(dir, id, "")
			assert.Equal(t, 1, runCommandGuard(t.Context(), []string{"-contract", agentrules.Contract()}, bash(dir, "git status"), e))
			assert.Equal(t, msgSource+"\n", errb.String())
			assert.Empty(t, out.String())
		})

		for _, tc := range cases {
			t.Run(tc.name+"なら固定の1行で 1", func(t *testing.T) {
				t.Parallel()
				e, _, errb := testEnv(tc.dir, tc.id, "")
				assert.Equal(t, 1, runCommandGuard(t.Context(), tc.args, bash(dir, "git commit --amend"), e))
				assert.Equal(t, tc.msg+"\n", errb.String())
			})
		}
	})
}

func Test_report(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		dec := agentrules.Decision{ID: "x.y", Reason: "理由", Basis: "根拠"}
		t.Run("deny は stderr に ID・理由・根拠の1行で 2", func(t *testing.T) {
			t.Parallel()
			e, out, errb := testEnv("", "", "")
			d := dec
			d.Verdict = agentrules.Deny
			assert.Equal(t, 2, report(d, "", e))
			assert.Equal(t, "command-guard: x.y: 理由（根拠）\n", errb.String())
			assert.Empty(t, out.String())
		})

		t.Run("ask は stdout に JSON で 0", func(t *testing.T) {
			t.Parallel()
			e, out, errb := testEnv("", "", "")
			d := dec
			d.Verdict = agentrules.Ask
			assert.Equal(t, 0, report(d, "", e))
			assert.JSONEq(t, `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"ask","permissionDecisionReason":"command-guard: x.y: 理由"}}`, out.String())
			assert.Empty(t, errb.String())
		})

		t.Run("deny に知らせを添えると、stderr の2行目に出して 2", func(t *testing.T) {
			t.Parallel()
			e, out, errb := testEnv("", "", "")
			d := dec
			d.Verdict = agentrules.Deny
			assert.Equal(t, 2, report(d, msgGuardStale, e))
			assert.Equal(t, "command-guard: x.y: 理由（根拠）\n"+msgGuardStale+"\n", errb.String())
			assert.Empty(t, out.String())
		})

		t.Run("ask に知らせを添えると、JSON の additionalContext に出して 0", func(t *testing.T) {
			t.Parallel()
			e, out, errb := testEnv("", "", "")
			d := dec
			d.Verdict = agentrules.Ask
			assert.Equal(t, 0, report(d, msgGuardStale, e))
			assert.JSONEq(t, `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"ask","permissionDecisionReason":"command-guard: x.y: 理由","additionalContext":"`+msgGuardStale+`"}}`, out.String())
			assert.Empty(t, errb.String())
		})

		t.Run("当たらないときに知らせを添えると、判定の欄の無い JSON で 0", func(t *testing.T) {
			t.Parallel()
			e, out, errb := testEnv("", "", "")
			assert.Equal(t, 0, report(agentrules.Decision{Verdict: agentrules.None}, msgGuardContract, e))
			assert.JSONEq(t, `{"hookSpecificOutput":{"hookEventName":"PreToolUse","additionalContext":"`+msgGuardContract+`"}}`, out.String())
			assert.Empty(t, errb.String())
		})

		t.Run("当たらなければ何も出さず 0", func(t *testing.T) {
			t.Parallel()
			e, out, errb := testEnv("", "", "")
			assert.Equal(t, 0, report(agentrules.Decision{Verdict: agentrules.None}, "", e))
			assert.Empty(t, out.String()+errb.String())
		})
	})
}

func Test_runIdentity(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("-root の木の入力の hash を1行で出す", func(t *testing.T) {
			t.Parallel()
			dir := project(t)
			want, err := sourceHash(t.Context(), dir)
			require.NoError(t, err)
			e, out, _ := testEnv("", "", "")
			assert.Equal(t, 0, runIdentity(t.Context(), []string{"-root", dir}, hookpayload.Payload{}, e))
			assert.Equal(t, want+"\n", out.String())
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("余計な引数は 1", func(t *testing.T) {
			t.Parallel()
			e, _, errb := testEnv("", "", "")
			assert.Equal(t, 1, runIdentity(t.Context(), []string{"x"}, hookpayload.Payload{}, e))
			assert.Equal(t, msgUsage+"\n", errb.String())
		})

		t.Run("入力を読めなければ 1", func(t *testing.T) {
			t.Parallel()
			testenv.RequireNonRoot(t, "特権実行では読めないファイルも読めるため検証できない")
			dir := t.TempDir()
			require.NoError(t, os.MkdirAll(filepath.Join(dir, "scripts", "lib"), 0o750))
			require.NoError(t, os.WriteFile(filepath.Join(dir, "scripts", "lib", "x.go"), []byte("package x\n"), 0o000))
			e, _, errb := testEnv("", "", "")
			assert.Equal(t, 1, runIdentity(t.Context(), []string{"-root", dir}, hookpayload.Payload{}, e))
			assert.Equal(t, msgInternal+"\n", errb.String())
		})
	})
}

func Test_newGitLookup(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("同じディレクトリは1度だけ問い、結果を使い回す", func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			require.NoError(t, exec.CommandContext(t.Context(), "git", "init", "-q", dir).Run())
			lookup := newGitLookup(t.Context())
			first, err := lookup(dir)
			require.NoError(t, err)
			testenv.RemoveUnder(t, dir, ".git")
			second, err := lookup(dir)
			require.NoError(t, err)
			assert.Equal(t, first, second)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("期限を過ぎていれば、木の外と区別して errLookup", func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			_, err := newGitLookup(ctx)(t.TempDir())
			require.ErrorIs(t, err, errLookup)
		})
	})
}

func Test_gitToplevel(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("作業ツリーの中なら直下を返す", func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			require.NoError(t, exec.CommandContext(t.Context(), "git", "init", "-q", dir).Run())
			sub := filepath.Join(dir, "a", "b")
			require.NoError(t, os.MkdirAll(sub, 0o750))
			got, err := gitToplevel(t.Context(), os.Environ(), sub)
			require.NoError(t, err)
			want, err := filepath.EvalSymlinks(dir)
			require.NoError(t, err)
			gotReal, err := filepath.EvalSymlinks(got)
			require.NoError(t, err)
			assert.Equal(t, want, gotReal)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("git が作業ツリーの外と答えれば errNoToplevel", func(t *testing.T) {
			t.Parallel()
			_, err := gitToplevel(t.Context(), os.Environ(), t.TempDir())
			require.ErrorIs(t, err, errNoToplevel)
		})

		t.Run("git が作業ツリーの外と答えたのでなければ（設定が壊れた木）errLookup", func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			require.NoError(t, exec.CommandContext(t.Context(), "git", "init", "-q", dir).Run())
			require.NoError(t, os.WriteFile(filepath.Join(dir, ".git", "config"), []byte("[core\n壊れた"), 0o600))
			_, err := gitToplevel(t.Context(), os.Environ(), dir)
			require.ErrorIs(t, err, errLookup)
		})

		t.Run("期限を過ぎているか git を起動できなければ errLookup", func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			_, err := gitToplevel(ctx, os.Environ(), t.TempDir())
			require.ErrorIs(t, err, errLookup)
			_, err = gitToplevel(t.Context(), os.Environ(), filepath.Join(t.TempDir(), "missing"))
			require.ErrorIs(t, err, errLookup)
		})
	})
}

func Test_readAll(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("読み終えれば中身を返す", func(t *testing.T) {
			t.Parallel()
			got, err := readAll(t.Context(), strings.NewReader("abc"))
			require.NoError(t, err)
			assert.Equal(t, "abc", string(got))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("期限を過ぎれば context.DeadlineExceeded", func(t *testing.T) {
			t.Parallel()
			r, w := io.Pipe()
			t.Cleanup(func() { _ = w.Close() })
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
			defer cancel()
			_, err := readAll(ctx, r)
			require.ErrorIs(t, err, context.DeadlineExceeded)
		})

		t.Run("読めなければその誤り", func(t *testing.T) {
			t.Parallel()
			_, err := readAll(t.Context(), failingReader{})
			require.ErrorIs(t, err, errTestRead)
		})
	})
}
