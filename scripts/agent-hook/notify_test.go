package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/agent-hook/internal/hookpayload"
	"terraform-aws-boilerplate/scripts/lib/agentrules"
	"terraform-aws-boilerplate/scripts/lib/closedloop"
	"terraform-aws-boilerplate/scripts/lib/docrouter"
	"terraform-aws-boilerplate/scripts/lib/testenv"
)

// testRoutes は、hookTree の doc-router の表。
const testRoutes = "docs/* = docs/adr/README.md # 決定の一覧\n"

// hookTree は、binary の入力の一部（go.mod）、doc-router の表、直下と docs/ の README を置いた木を建て、直下と、その木の
// source の hash を返します。
func hookTree(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	for rel, body := range map[string]string{
		"scripts/go.mod":     "module x\n",
		docrouter.File:       testRoutes,
		"README.md":          "# r\n",
		"docs/README.md":     "# d\n",
		"docs/adr/README.md": "# a\n",
	} {
		p := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o750))
		require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
	}
	id, err := sourceHash(t.Context(), root)
	require.NoError(t, err)

	return root, id
}

// treeLookup は、root とその下のディレクトリの作業ツリーの直下を root と答え、ほかは木の外と答える toplevel。
func treeLookup(root string) func(context.Context) func(string) (string, error) {
	return func(context.Context) func(string) (string, error) {
		return func(dir string) (string, error) {
			if dir == root || strings.HasPrefix(dir, root+string(filepath.Separator)) {
				return root, nil
			}

			return "", errNoToplevel
		}
	}
}

// recorder は、env の notice・onEvent・spawnSend の呼び出しを記録する。
type recorder struct {
	mu      sync.Mutex
	notices []string
	events  []closedloop.Event
	spawns  []string
}

// hookEnv は、root を Claude Code の木の直下（CLAUDE_PROJECT_DIR）とし、id を埋め込んだとする外界と、その記録を返します。
// onEvent は実物の置き場に書く。
func hookEnv(root, id string) (env, *recorder, *strings.Builder, *strings.Builder) {
	e, _, _ := testEnv(root, id, "")
	var out, errb strings.Builder
	e.stdout, e.stderr = &out, &errb
	e.lookup = treeLookup(root)
	r := &recorder{}
	e.notice = func(_ context.Context, dir string) string {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.notices = append(r.notices, dir)

		return "checkout=main"
	}
	e.onEvent = func(repo string, ev closedloop.Event) error {
		r.mu.Lock()
		r.events = append(r.events, ev)
		r.mu.Unlock()

		return storeEvent(repo, ev)
	}
	e.spawnSend = func(_ context.Context, repo string) error {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.spawns = append(r.spawns, repo)

		return nil
	}

	return e, r, &out, &errb
}

// hookInput は、hook の入力を JSON にして読みます。
func hookInput(t *testing.T, fields map[string]any) hookpayload.Payload {
	t.Helper()
	b, err := json.Marshal(fields)
	require.NoError(t, err)
	p, err := hookpayload.Parse(b)
	require.NoError(t, err)

	return p
}

// contextOf は、hook の出力の JSON から event の名前と、文脈へ足す文を返します。
func contextOf(t *testing.T, out string) (string, string) {
	t.Helper()
	require.Equal(t, 1, strings.Count(out, "\n"), out)
	var got map[string]map[string]string
	require.NoError(t, json.Unmarshal([]byte(out), &got))
	require.Len(t, got, 1)
	require.Len(t, got["hookSpecificOutput"], 2)

	return got["hookSpecificOutput"]["hookEventName"], got["hookSpecificOutput"]["additionalContext"]
}

// hookFlags は、表から起動した下位コマンドの引数。
func hookFlags(agent string) []string {
	return []string{"-agent", agent, "-contract", agentrules.Contract()}
}

func Test_prepare(t *testing.T) {
	t.Parallel()

	root, id := hookTree(t)
	start := func(cwd string) map[string]any {
		return map[string]any{"cwd": cwd, "hook_event_name": "SessionStart", "session_id": "s1", "source": "startup"}
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("Claude Code は CLAUDE_PROJECT_DIR の木の binary を照らし、エージェントを返す", func(t *testing.T) {
			t.Parallel()
			e, _, _, _ := hookEnv(root, id)
			e.lookup = treeLookup(root)
			agent, msg := prepare(t.Context(), "x", hookFlags(agentrules.AgentClaude), hookInput(t, start("/elsewhere")), e)
			assert.Empty(t, msg)
			assert.Equal(t, agentrules.AgentClaude, agent)
		})

		t.Run("Codex は CLAUDE_PROJECT_DIR を読まず、cwd の作業ツリーの直下の binary を照らす", func(t *testing.T) {
			t.Parallel()
			e, _, _, _ := hookEnv("", id)
			e.lookup = treeLookup(root)
			agent, msg := prepare(t.Context(), "x", hookFlags(agentrules.AgentCodex), hookInput(t, start(filepath.Join(root, "docs"))), e)
			assert.Empty(t, msg)
			assert.Equal(t, agentrules.AgentCodex, agent)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		canceled, cancel := context.WithCancel(t.Context())
		cancel()
		cases := []struct {
			name    string
			ctx     context.Context
			project string
			id      string
			args    []string
			cwd     string
			msg     string
		}{
			{name: "-agent が無い", args: []string{"-contract", agentrules.Contract()}, cwd: root, msg: msgUsage},
			{name: "知らないエージェント", args: []string{"-agent", "gemini", "-contract", agentrules.Contract()}, cwd: root, msg: msgUsage},
			{name: "-contract が無い", args: []string{"-agent", agentrules.AgentClaude}, cwd: root, msg: msgUsage},
			{name: "余計な引数", args: append(hookFlags(agentrules.AgentClaude), "y"), cwd: root, msg: msgUsage},
			{name: "知らない flag", args: append([]string{"-x"}, hookFlags(agentrules.AgentClaude)...), cwd: root, msg: msgUsage},
			{name: "cwd が無い", args: hookFlags(agentrules.AgentClaude), cwd: "", msg: msgPayload},
			{name: "Claude Code で CLAUDE_PROJECT_DIR が無い", project: "-", args: hookFlags(agentrules.AgentClaude), cwd: root, msg: msgProject},
			{name: "Codex で cwd が作業ツリーの外", args: hookFlags(agentrules.AgentCodex), cwd: t.TempDir(), msg: msgLookup},
			{name: "Codex で期限が切れて直下を問えない", ctx: canceled, args: hookFlags(agentrules.AgentCodex), cwd: t.TempDir(), msg: msgDeadline},
			{name: "期限が切れて source を読めない", ctx: canceled, args: hookFlags(agentrules.AgentClaude), cwd: root, msg: msgDeadline},
			{name: "binary だけ古い", id: "stale", args: hookFlags(agentrules.AgentClaude), cwd: root, msg: msgStale},
			{name: "設定だけ古い", args: []string{"-agent", agentrules.AgentCodex, "-contract", "x"}, cwd: root, msg: msgContract},
		}
		for _, tc := range cases {
			t.Run(tc.name+"なら固定の1行を返す", func(t *testing.T) {
				t.Parallel()
				project, bid, ctx := root, id, tc.ctx
				if tc.project == "-" {
					project = ""
				}
				if tc.id != "" {
					bid = tc.id
				}
				if ctx == nil {
					ctx = t.Context()
				}
				e, _, _, _ := hookEnv(project, bid)
				e.lookup = treeLookup(root)
				agent, msg := prepare(ctx, "x", tc.args, hookInput(t, start(tc.cwd)), e)
				assert.Equal(t, tc.msg, msg)
				assert.Empty(t, agent)
			})
		}
	})
}

func Test_runSessionStart(t *testing.T) {
	t.Parallel()

	root, id := hookTree(t)
	in := map[string]any{"cwd": filepath.Join(root, "docs"), "hook_event_name": "SessionStart", "session_id": "s1", "source": "resume"}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for _, agent := range []string{agentrules.AgentClaude, agentrules.AgentCodex} {
			t.Run(agent+": hook の cwd の checkout の1行を、SessionStart の文脈へ足して 0", func(t *testing.T) {
				t.Parallel()
				e, r, out, errb := hookEnv(root, id)
				assert.Equal(t, 0, runSessionStart(t.Context(), hookFlags(agent), hookInput(t, in), e))
				event, text := contextOf(t, out.String())
				assert.Equal(t, "SessionStart", event)
				assert.Equal(t, "checkout=main", text)
				assert.Equal(t, []string{filepath.Join(root, "docs")}, r.notices)
				assert.Empty(t, errb.String())
			})
		}
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("確かめに落ちれば、checkout を読まず、固定の1行を文脈へ足して 0", func(t *testing.T) {
			t.Parallel()
			e, r, out, errb := hookEnv(root, "stale")
			assert.Equal(t, 0, runSessionStart(t.Context(), hookFlags(agentrules.AgentClaude), hookInput(t, in), e))
			event, text := contextOf(t, out.String())
			assert.Equal(t, "SessionStart", event)
			assert.Equal(t, msgStale, text)
			assert.Empty(t, r.notices)
			assert.Empty(t, errb.String())
		})
	})
}

// edit は、Claude Code の編集の道具の PreToolUse の入力。
func edit(tool, cwd, file string) map[string]any {
	return map[string]any{
		"cwd": cwd, "hook_event_name": "PreToolUse", "session_id": "s1", "tool_name": tool,
		"tool_input": map[string]any{"file_path": file, "old_string": "a", "new_string": "b"},
	}
}

// patch は、Codex の apply_patch の PreToolUse の入力。
func patch(cwd, body string) map[string]any {
	return map[string]any{
		"cwd": cwd, "hook_event_name": "PreToolUse", "session_id": "s1", "tool_name": "apply_patch",
		"tool_input": map[string]any{"command": body},
	}
}

// docsA は、hookTree の docs/a.md の編集で知らせる行。
const docsA = "- docs/a.md: docs/README.md, docs/adr/README.md"

func Test_runDocRouter(t *testing.T) {
	t.Parallel()

	root, id := hookTree(t)

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		link := filepath.Join(t.TempDir(), "link")
		require.NoError(t, os.Symlink(root, link))
		cases := []struct {
			name  string
			agent string
			in    map[string]any
			want  []string
		}{
			{name: "Claude Code の Edit の絶対パスに、最も近い README と表の文書を知らせる", agent: agentrules.AgentClaude, in: edit("Edit", root, filepath.Join(root, "docs", "a.md")), want: []string{docsA}},
			{name: "Claude Code の Write の相対パスは cwd から解く", agent: agentrules.AgentClaude, in: edit("Write", filepath.Join(root, "docs"), "new/b.md"), want: []string{"- docs/new/b.md: docs/README.md, docs/adr/README.md"}},
			{name: "symlink を通る編集先も、解いて木の中と読む", agent: agentrules.AgentClaude, in: edit("Edit", root, filepath.Join(link, "docs", "a.md")), want: []string{docsA}},
			{name: "Codex の apply_patch の編集先を、patch の順に1度ずつ知らせ、木の外は飛ばす", agent: agentrules.AgentCodex, in: patch(root,
				"*** Begin Patch\n*** Update File: docs/a.md\n@@\n-x\n+y\n*** Add File: x.txt\n+z\n*** Delete File: ../out.md\n*** Update File: docs/a.md\n*** End Patch\n"),
				want: []string{docsA, "- x.txt: README.md"}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				e, _, out, errb := hookEnv(root, id)
				assert.Equal(t, 0, runDocRouter(t.Context(), hookFlags(tc.agent), hookInput(t, tc.in), e))
				event, text := contextOf(t, out.String())
				assert.Equal(t, "PreToolUse", event)
				assert.Equal(t, docsHeader+"\n"+strings.Join(tc.want, "\n"), text)
				assert.Empty(t, errb.String())
			})
		}

		t.Run("何も出さない場合", func(t *testing.T) {
			t.Parallel()
			checkDocRouterSilent(t, root, id)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		noRoutes := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(noRoutes, "scripts"), 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(noRoutes, "scripts", "go.mod"), []byte("module x\n"), 0o600))
		noRoutesID, err := sourceHash(t.Context(), noRoutes)
		require.NoError(t, err)
		cases := []struct {
			name   string
			root   string
			id     string
			agent  string
			in     map[string]any
			lookup func(context.Context) func(string) (string, error)
			msg    string
		}{
			{name: "binary が古い", root: root, id: "stale", agent: agentrules.AgentClaude, in: edit("Edit", root, filepath.Join(root, "a.md")), msg: msgStale},
			{name: "tool_input が無い", root: root, id: id, agent: agentrules.AgentClaude, in: map[string]any{"cwd": root, "hook_event_name": "PreToolUse", "tool_name": "Edit"}, msg: msgPayload},
			{name: "Edit の file_path が空", root: root, id: id, agent: agentrules.AgentClaude, in: edit("Edit", root, ""), msg: msgPayload},
			{name: "apply_patch の command が無い", root: root, id: id, agent: agentrules.AgentCodex, in: edit("apply_patch", root, "x"), msg: msgPayload},
			{name: "作業ツリーの直下を問えない", root: root, id: id, agent: agentrules.AgentClaude, in: edit("Edit", root, filepath.Join(root, "a.md")), msg: msgLookup,
				lookup: func(context.Context) func(string) (string, error) {
					return func(dir string) (string, error) {
						if dir == root {
							return root, nil
						}

						return "", errLookup
					}
				}},
			{name: "doc-router の表が無い", root: noRoutes, id: noRoutesID, agent: agentrules.AgentClaude, in: edit("Edit", noRoutes, filepath.Join(noRoutes, "a.md")), msg: msgRoutes},
		}
		for _, tc := range cases {
			t.Run(tc.name+"なら、固定の1行を文脈へ足して 0", func(t *testing.T) {
				t.Parallel()
				e, _, out, errb := hookEnv(tc.root, tc.id)
				in := hookInput(t, tc.in)
				if tc.lookup != nil {
					e.lookup = tc.lookup
					in.Cwd = filepath.Join(root, "docs")
				}
				assert.Equal(t, 0, runDocRouter(t.Context(), hookFlags(tc.agent), in, e))
				event, text := contextOf(t, out.String())
				assert.Equal(t, "PreToolUse", event)
				assert.Equal(t, tc.msg, text)
				assert.Empty(t, errb.String())
			})
		}

		t.Run("編集先の README を調べられなければ、上の README を返さず、固定の1行を文脈へ足して 0", func(t *testing.T) {
			t.Parallel()
			testenv.RequireNonRoot(t, "特権実行では読めないディレクトリも読めるため検証できない")
			tree, tid := hookTree(t)
			locked := filepath.Join(tree, "docs", "locked")
			require.NoError(t, os.MkdirAll(locked, 0o750))
			require.NoError(t, os.Chmod(locked, 0))
			t.Cleanup(func() { _ = os.Chmod(locked, 0o750) }) //nolint:gosec // G302: テストの後片付けで、元の権限へ戻す
			e, _, out, _ := hookEnv(tree, tid)
			assert.Equal(t, 0, runDocRouter(t.Context(), hookFlags(agentrules.AgentClaude), hookInput(t, edit("Write", tree, filepath.Join(locked, "a.md"))), e))
			_, text := contextOf(t, out.String())
			assert.Equal(t, msgResolve, text)
		})
	})
}

// checkDocRouterSilent は、Test_runDocRouter の、何も出さずに 0 で終わる場合を確かめます。
func checkDocRouterSilent(t *testing.T, root, id string) {
	t.Helper()
	bare := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(bare, filepath.Dir(docrouter.File)), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(bare, docrouter.File), []byte(testRoutes), 0o600))
	require.NoError(t, os.MkdirAll(filepath.Join(bare, "scripts"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(bare, "scripts", "go.mod"), []byte("module x\n"), 0o600))
	bareID, err := sourceHash(t.Context(), bare)
	require.NoError(t, err)
	silent := []struct {
		name  string
		root  string
		id    string
		agent string
		in    map[string]any
	}{
		{name: "編集先が木の外", root: root, id: id, agent: agentrules.AgentClaude, in: edit("Edit", root, filepath.Join(t.TempDir(), "a.md"))},
		{name: "編集先が木の直下そのもの", root: root, id: id, agent: agentrules.AgentClaude, in: edit("Write", root, root)},
		{name: "hook の cwd が作業ツリーの外", root: root, id: id, agent: agentrules.AgentClaude, in: edit("Edit", t.TempDir(), filepath.Join(root, "docs", "a.md"))},
		{name: "編集の道具でない", root: root, id: id, agent: agentrules.AgentClaude, in: edit("Read", root, filepath.Join(root, "docs", "a.md"))},
		{name: "Codex の道具の名前の Edit は、Claude Code の道具として読まない", root: root, id: id, agent: agentrules.AgentCodex, in: edit("Edit", root, filepath.Join(root, "docs", "a.md"))},
		{name: "Claude Code の apply_patch は、Codex の道具として読まない", root: root, id: id, agent: agentrules.AgentClaude, in: patch(root, "*** Update File: docs/a.md\n")},
		{name: "patch に編集先の行が無い", root: root, id: id, agent: agentrules.AgentCodex, in: patch(root, "*** Begin Patch\n*** End Patch\n")},
		{name: "README も表の行も当たらない", root: bare, id: bareID, agent: agentrules.AgentClaude, in: edit("Edit", bare, filepath.Join(bare, "src", "a.go"))},
	}
	for _, tc := range silent {
		t.Run(tc.name+"なら何も出さずに 0", func(t *testing.T) {
			t.Parallel()
			e, _, out, errb := hookEnv(tc.root, tc.id)
			assert.Equal(t, 0, runDocRouter(t.Context(), hookFlags(tc.agent), hookInput(t, tc.in), e))
			assert.Empty(t, out.String())
			assert.Empty(t, errb.String())
		})
	}
}

func Test_patchPaths(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for name, tc := range map[string]struct {
			patch string
			want  []string
		}{
			"追加・更新・削除・移動先を書かれた順に": {
				patch: "*** Begin Patch\n*** Add File: a\n+x\n*** Update File: b\n*** Move to: c\n*** Delete File: d\n*** End Patch",
				want:  []string{"a", "b", "c", "d"},
			},
			"同じパスは1度だけ":         {patch: "*** Update File: a\n*** Update File: a\n", want: []string{"a"}},
			"CRLF の行も読む":        {patch: "*** Update File: a\r\n*** Add File: b\r\n", want: []string{"a", "b"}},
			"空のパスと見出しでない行は読まない": {patch: "*** Update File: \n  *** Add File: a\n+*** Add File: b\n", want: nil},
			"本文が空":              {patch: "", want: nil},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, tc.want, patchPaths(tc.patch))
			})
		}
	})
}

func Test_relInTree(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		tree := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(tree, "a"), 0o750))
		for name, tc := range map[string]struct {
			cwd, p string
			want   string
			ok     bool
		}{
			"木の中の絶対パス":            {cwd: "/", p: filepath.Join(tree, "a", "b.md"), want: "a/b.md", ok: true},
			"まだ無いディレクトリの下":        {cwd: "/", p: filepath.Join(tree, "x", "y", "z.md"), want: "x/y/z.md", ok: true},
			"相対パスは cwd から":        {cwd: filepath.Join(tree, "a"), p: "../c.md", want: "c.md", ok: true},
			"木の直下そのもの":            {cwd: "/", p: tree, ok: false},
			"木の外":                 {cwd: tree, p: "../x.md", ok: false},
			"名前が木の直下で始まる隣のディレクトリ": {cwd: "/", p: tree + "x/a.md", ok: false},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				got, ok := relInTree(tree, tc.cwd, tc.p)
				assert.Equal(t, tc.ok, ok)
				assert.Equal(t, tc.want, got)
			})
		}
	})
}

func Test_hookTable(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("hook の表のどの行も、hook の入力を読む実在の下位コマンドを指し、その期限は行の timeout より短い", func(t *testing.T) {
			t.Parallel()
			rows := agentrules.HookTable()
			require.NotEmpty(t, rows)
			for _, row := range rows {
				h, ok := handlers[row.Sub]
				assert.True(t, ok, "%+v", row)
				assert.True(t, h.payload, "%+v", row)
				deadline := h.deadline
				if deadline == 0 {
					deadline = hookDeadline
				}
				assert.Less(t, deadline, time.Duration(row.Timeout)*time.Second, "期限が hook の timeout より短い: %+v", row)
			}
		})
	})
}

func Test_execute_notify(t *testing.T) {
	t.Parallel()

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			sub   string
			event string
		}{{"session-start", "SessionStart"}, {"doc-router", "PreToolUse"}} {
			t.Run(tc.sub+": hook の入力を読めなければ、固定の1行を文脈へ足して 0", func(t *testing.T) {
				t.Parallel()
				e, _, out, errb := hookEnv(t.TempDir(), "")
				e.stdin = failingReader{}
				assert.Equal(t, 0, execute(append([]string{tc.sub}, hookFlags(agentrules.AgentClaude)...), e))
				event, text := contextOf(t, out.String())
				assert.Equal(t, tc.event, event)
				assert.Equal(t, msgPayload, text)
				assert.Empty(t, errb.String())
			})

			t.Run(tc.sub+": panic は、固定の1行を文脈へ足して 0", func(t *testing.T) {
				t.Parallel()
				e, _, out, _ := hookEnv(t.TempDir(), "")
				e.stdin = strings.NewReader(`{"cwd":"/w","hook_event_name":"` + tc.event + `","tool_name":"Edit","tool_input":{"file_path":"/w/a"}}`)
				e.getenv = func(string) string { panic(marker) }
				assert.Equal(t, 0, execute(append([]string{tc.sub}, hookFlags(agentrules.AgentClaude)...), e))
				_, text := contextOf(t, out.String())
				assert.Equal(t, msgInternal, text)
			})
		}

		t.Run("closed-loop: hook の入力を読めなければ、stdout に何も出さず、固定の1行を stderr に出して 0", func(t *testing.T) {
			t.Parallel()
			e, _, out, errb := hookEnv(t.TempDir(), "")
			e.stdin = strings.NewReader(`{"` + marker)
			assert.Equal(t, 0, execute(append([]string{"closed-loop"}, hookFlags(agentrules.AgentCodex)...), e))
			assert.Empty(t, out.String())
			assert.Equal(t, msgPayload+"\n", errb.String())
		})

		t.Run("closed-loop: 期限までに読み終えなければ、固定の1行を stderr に出して 0", func(t *testing.T) {
			t.Parallel()
			e, _, out, errb := hookEnv(t.TempDir(), "")
			r, w := io.Pipe()
			t.Cleanup(func() { _ = w.Close() })
			e.stdin = r
			e.deadline = 50 * time.Millisecond
			assert.Equal(t, 0, execute(append([]string{"closed-loop"}, hookFlags(agentrules.AgentCodex)...), e))
			assert.Empty(t, out.String())
			assert.Equal(t, msgDeadline+"\n", errb.String())
		})
	})
}

// generatedCodexCommand は、生成器が .codex/hooks.json に書く、event と matcher の hook の command を返します。
func generatedCodexCommand(t *testing.T, event, matcher, sub string) string {
	t.Helper()
	s, err := agentrules.RenderCodexHooks(agentrules.HookTable(), agentrules.Contract())
	require.NoError(t, err)
	var got struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
				Command string `json:"command"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	require.NoError(t, json.Unmarshal([]byte(s), &got))
	var commands []string
	for _, g := range got.Hooks[event] {
		if g.Matcher == matcher && strings.Contains(g.Hooks[0].Command, `launch.sh" `+sub+` `) {
			commands = append(commands, g.Hooks[0].Command)
		}
	}
	require.Len(t, commands, 1)

	return commands[0]
}

func TestGeneratedCodexHookCommand(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("Codex の doc-router は、session の cwd の木の本物の起動部を通って、編集先の文書を文脈へ足して 0", func(t *testing.T) {
			t.Parallel()
			root := launchTree(t)
			for rel, body := range map[string]string{
				"scripts/go.mod": "module x\n", docrouter.File: testRoutes, "docs/README.md": "# d\n", "docs/adr/README.md": "# a\n",
			} {
				p := filepath.Join(root, filepath.FromSlash(rel))
				require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o750))
				require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
			}
			self, err := os.ReadFile(os.Args[0])
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(filepath.Join(root, "tmp", "bin", "agent-hook"), self, 0o700))
			require.NoError(t, exec.CommandContext(t.Context(), "git", "init", "-q", root).Run())
			cwd := filepath.Join(root, "docs")
			cmd := exec.CommandContext(t.Context(), "sh", "-c", generatedCodexCommand(t, "PreToolUse", "apply_patch", "doc-router"))
			cmd.Dir = cwd
			var environ []string
			for _, kv := range os.Environ() {
				if !strings.HasPrefix(kv, "CLAUDE_PROJECT_DIR=") {
					environ = append(environ, kv)
				}
			}
			id, err := sourceHash(t.Context(), root)
			require.NoError(t, err)
			environ = append(environ, "AGENT_HOOK_TEST_EXEC=1", "AGENT_HOOK_TEST_BUILD_ID="+id)
			cmd.Env = environ
			cmd.Stdin = strings.NewReader(`{"cwd":"` + cwd + `","hook_event_name":"PreToolUse","session_id":"s1","tool_name":"apply_patch",` +
				`"tool_input":{"command":"*** Begin Patch\n*** Update File: a.md\n*** End Patch\n"},"transcript_path":null}`)
			var out, errb bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &errb
			require.NoError(t, cmd.Run(), errb.String())
			event, text := contextOf(t, out.String())
			assert.Equal(t, "PreToolUse", event)
			assert.Equal(t, docsHeader+"\n- docs/a.md: docs/README.md, docs/adr/README.md", text)
			assert.Empty(t, errb.String())
		})
	})
}
