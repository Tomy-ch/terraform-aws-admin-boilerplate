package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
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
	// background は、切り離して起動した下位コマンドの引数。
	background [][]string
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
	e.onEvent = func(ctx context.Context, repo string, ev closedloop.Event) error {
		r.mu.Lock()
		r.events = append(r.events, ev)
		r.mu.Unlock()

		return storeEvent(ctx, repo, ev)
	}
	e.spawnSend = func(_ context.Context, repo string) error {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.spawns = append(r.spawns, repo)

		return nil
	}
	e.spawnBackground = func(_ context.Context, args ...string) error {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.background = append(r.background, args)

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
	return []string{"-agent", agent}
}

func sessionStartInput(cwd string) map[string]any {
	return map[string]any{"cwd": cwd, "hook_event_name": "SessionStart", "session_id": "s1", "source": "startup"}
}

func Test_prepare(t *testing.T) {
	t.Parallel()

	root, id := hookTree(t)

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for name, tc := range map[string]struct {
			agent, project, cwd string
			lookup              func(context.Context) func(string) (string, error)
		}{
			"Claude Code は CLAUDE_PROJECT_DIR の木の binary を照らし、hook の cwd を見ない": {agent: agentrules.AgentClaude, project: root, cwd: "/elsewhere"},
			"Claude Code で CLAUDE_PROJECT_DIR が作業ツリーの下なら、直下の binary を照らす":      {agent: agentrules.AgentClaude, project: filepath.Join(root, "docs"), cwd: "/elsewhere"},
			"Claude Code で CLAUDE_PROJECT_DIR の直下を問えなければ、そのディレクトリの binary を照らす": {agent: agentrules.AgentClaude, project: root, cwd: "/elsewhere",
				lookup: func(context.Context) func(string) (string, error) {
					return func(string) (string, error) { return "", errLookup }
				}},
			"Codex は CLAUDE_PROJECT_DIR を読まず、cwd の作業ツリーの直下の binary を照らす": {agent: agentrules.AgentCodex, cwd: filepath.Join(root, "docs")},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				e, _, _, _ := hookEnv(tc.project, id)
				e.lookup = treeLookup(root)
				if tc.lookup != nil {
					e.lookup = tc.lookup
				}
				agent, got, msg := prepare(t.Context(), "x", hookFlags(tc.agent), hookInput(t, sessionStartInput(tc.cwd)), e)
				assert.Empty(t, msg)
				assert.Equal(t, tc.agent, agent)
				assert.Equal(t, root, got)
			})
		}
	})

	t.Run("異常系", func(t *testing.T) { checkPrepareErrors(t, root, id) })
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
				e.executable = ownExe(t, root)
				assert.Equal(t, 0, runSessionStart(t.Context(), hookFlags(agent), hookInput(t, in), e))
				event, text := contextOf(t, out.String())
				assert.Equal(t, "SessionStart", event)
				assert.Equal(t, "checkout=main", text)
				assert.Equal(t, []string{filepath.Join(root, "docs")}, r.notices)
				assert.Equal(t, [][]string{{"fetch-release", "-root", root}}, r.background, "resume では fetch を1回切り離す")
				assert.Empty(t, errb.String())
			})
		}

		t.Run("走る binary が別の木の binary なら fetch を起動しない", func(t *testing.T) {
			t.Parallel()
			other, _ := hookTree(t)
			e, r, _, _ := hookEnv(root, id)
			e.executable = ownExe(t, other)
			assert.Equal(t, 0, runSessionStart(t.Context(), hookFlags(agentrules.AgentClaude), hookInput(t, in), e))
			assert.Empty(t, r.background)
		})

		t.Run("source が clear・compact なら fetch を起動しない", func(t *testing.T) {
			t.Parallel()

			for _, source := range []string{"clear", "compact"} {
				e, r, _, _ := hookEnv(root, id)
				e.executable = ownExe(t, root)
				in := map[string]any{"cwd": root, "hook_event_name": "SessionStart", "session_id": "s1", "source": source}
				assert.Equal(t, 0, runSessionStart(t.Context(), hookFlags(agentrules.AgentClaude), hookInput(t, in), e))
				assert.Empty(t, r.background, source)
			}
		})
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
			assert.Empty(t, r.background, "binary が木の binary でなければ作り直しも fetch も起動しない")
			assert.Empty(t, errb.String())
		})

		t.Run("確かめに落ち、走る binary が木の binary なら、作り直しを切り離して起動し、そのことを添える", func(t *testing.T) {
			t.Parallel()
			e, r, out, _ := hookEnv(root, "stale")
			e.executable = ownExe(t, root)
			assert.Equal(t, 0, runSessionStart(t.Context(), hookFlags(agentrules.AgentClaude), hookInput(t, in), e))
			_, text := contextOf(t, out.String())
			assert.Equal(t, msgRebuild, text, "作り直しを起動したら、手で build を打たせる文を出さない")
			assert.Equal(t, [][]string{{"rebuild", "-root", root}}, r.background)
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
			{name: "Codex の apply_patch の編集先を、patch の順に1度ずつ知らせ、木の外へ出る .. の編集先は引かずに添える", agent: agentrules.AgentCodex, in: patch(root,
				"*** Begin Patch\n*** Update File: docs/a.md\n@@\n-x\n+y\n*** Add File: x.txt\n+z\n*** Delete File: ../out.md\n*** Update File: docs/a.md\n*** End Patch\n"),
				want: []string{docsA, "- x.txt: README.md", dotDotLine}},
			{name: "Codex の apply_patch の .. を含む編集先は引かず、引かなかったことを添える", agent: agentrules.AgentCodex, in: patch(root, "*** Update File: docs/../docs/a.md\n*** Update File: docs/b.md\n"),
				want: []string{"- docs/b.md: docs/README.md, docs/adr/README.md", dotDotLine}},
			{name: "Codex の apply_patch の .. の編集先が複数でも、引かなかったことを1度だけ添える", agent: agentrules.AgentCodex, in: patch(root, "*** Update File: ../a.md\n*** Update File: docs/../b.md\n"),
				want: []string{dotDotLine}},
			{name: "Claude Code の Edit の .. を含む編集先は引かず、引かなかったことだけを添える", agent: agentrules.AgentClaude, in: edit("Edit", filepath.Join(root, "docs"), "../docs/a.md"), want: []string{dotDotLine}},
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
			{name: "apply_patch の patch に編集先の見出しが無い", root: root, id: id, agent: agentrules.AgentCodex, in: patch(root, "*** Begin Patch\n*** End Patch\n"), msg: msgPayload},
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
			"木の中の絶対パス":                {cwd: "/", p: filepath.Join(tree, "a", "b.md"), want: "a/b.md", ok: true},
			"まだ無いディレクトリの下":            {cwd: "/", p: filepath.Join(tree, "x", "y", "z.md"), want: "x/y/z.md", ok: true},
			"相対パスは cwd から":            {cwd: filepath.Join(tree, "a"), p: "b/c.md", want: "a/b/c.md", ok: true},
			"相対パスの .. は木の外とする":        {cwd: filepath.Join(tree, "a"), p: "../c.md", ok: false},
			"絶対パスの .. も木の外とする":        {cwd: "/", p: filepath.Join(tree, "a") + "/../c.md", ok: false},
			"名前に .. を含むだけのファイルは木の中":   {cwd: "/", p: filepath.Join(tree, "a", "a..b.md"), want: "a/a..b.md", ok: true},
			"名前に .. を含むだけのディレクトリも木の中": {cwd: "/", p: filepath.Join(tree, "x..y", "z.md"), want: "x..y/z.md", ok: true},
			"木の直下そのもの":                {cwd: "/", p: tree, ok: false},
			"木の外":                     {cwd: tree, p: "../x.md", ok: false},
			"名前が木の直下で始まる隣のディレクトリ":     {cwd: "/", p: tree + "x/a.md", ok: false},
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

		t.Run("hook の表のどの行も、hook の入力を読む実在の下位コマンドを指し、その期限は行の timeout より短い", checkHookRowsHaveHandlers)

		t.Run("hook の入力を読む下位コマンドは、どれも表の行から起動される", checkHandlersInTable)

		t.Run("closed-loop は、どちらのエージェントでも、打刻するすべての event に表の行をちょうど1つ持ち、どの行の event も打刻の事象へ写る", checkClosedLoopRows)
	})
}

func Test_deadlineFor(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for name, tc := range map[string]struct {
			h    handler
			e    env
			want time.Duration
		}{
			"外界の指定が最も先":                {h: handler{deadline: time.Second}, e: env{deadline: time.Millisecond}, want: time.Millisecond},
			"次に下位コマンドの期限":              {h: handler{deadline: time.Second}, want: time.Second},
			"どちらも無ければ既定の期限":            {want: hookDeadline},
			"closed-loop は既定より短い期限を持つ": {h: handlers["closed-loop"], want: closedLoopDeadline},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, tc.want, deadlineFor(tc.h, tc.e))
			})
		}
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

		t.Run("session-start: 期限までに読み終えなければ、固定の1行を文脈へ足して 0", func(t *testing.T) {
			t.Parallel()
			e, _, out, _ := hookEnv(t.TempDir(), "")
			r, w := io.Pipe()
			t.Cleanup(func() { _ = w.Close() })
			e.stdin = r
			e.deadline = 50 * time.Millisecond
			assert.Equal(t, 0, execute(append([]string{"session-start"}, hookFlags(agentrules.AgentClaude)...), e))
			_, text := contextOf(t, out.String())
			assert.Equal(t, msgDeadline, text)
		})

		t.Run("closed-loop: panic は、stdout に何も出さず、固定の1行を stderr に出して 0", func(t *testing.T) {
			t.Parallel()
			e, _, out, errb := hookEnv(t.TempDir(), "")
			e.stdin = strings.NewReader(`{"cwd":"/w","hook_event_name":"SessionEnd","session_id":"s1"}`)
			e.getenv = func(string) string { panic(marker) }
			assert.Equal(t, 0, execute(append([]string{"closed-loop"}, hookFlags(agentrules.AgentClaude)...), e))
			assert.Empty(t, out.String())
			assert.Equal(t, msgInternal+"\n", errb.String())
		})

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

// codexTree は、本物の起動部、agent-hook として走るテストの binary、doc-router の表と README、送出の target だけの
// Makefile を置いた git の木を建て、直下と、その木の source の hash を返します。送出の target は sent を書く。
func codexTree(t *testing.T) (string, string) {
	t.Helper()
	root := launchTree(t)
	for rel, body := range map[string]string{
		"scripts/go.mod": "module x\n", docrouter.File: testRoutes, "docs/README.md": "# d\n", "docs/adr/README.md": "# a\n",
		"Makefile": "closed-loop-send:\n\t@echo ok > sent\n",
	} {
		p := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o750))
		require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
	}
	self, err := os.ReadFile(os.Args[0])
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(root, "tmp", "bin", "agent-hook"), self, 0o700))
	require.NoError(t, exec.CommandContext(t.Context(), "git", "init", "-q", root).Run())
	id, err := sourceHash(t.Context(), root)
	require.NoError(t, err)

	return root, id
}

// runCodexHook は、生成した Codex の command を、cwd を hook の cwd にし、CLAUDE_PROJECT_DIR を外して走らせ、出力を返します。
func runCodexHook(t *testing.T, command, cwd, id, stdin string) (string, string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "sh", "-c", command)
	cmd.Dir = cwd
	var environ []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "CLAUDE_PROJECT_DIR=") {
			environ = append(environ, kv)
		}
	}
	environ = append(environ, "AGENT_HOOK_TEST_EXEC=1", "AGENT_HOOK_TEST_BUILD_ID="+id)
	cmd.Env = environ
	cmd.Stdin = strings.NewReader(stdin)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	require.NoError(t, cmd.Run(), errb.String())

	return out.String(), errb.String()
}

func TestGeneratedCodexHookCommand(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("Codex の doc-router は、session の cwd の木の本物の起動部を通って、編集先の文書を文脈へ足して 0", func(t *testing.T) {
			t.Parallel()
			root, id := codexTree(t)
			cwd := filepath.Join(root, "docs")
			out, errOut := runCodexHook(t, generatedCodexCommand(t, "PreToolUse", "apply_patch", "doc-router"), cwd, id,
				`{"cwd":"`+cwd+`","hook_event_name":"PreToolUse","session_id":"s1","tool_name":"apply_patch",`+
					`"tool_input":{"command":"*** Begin Patch\n*** Update File: a.md\n*** End Patch\n"},"transcript_path":null}`)
			event, text := contextOf(t, out)
			assert.Equal(t, "PreToolUse", event)
			assert.Equal(t, docsHeader+"\n- docs/a.md: docs/README.md, docs/adr/README.md", text)
			assert.Empty(t, errOut)
		})

		t.Run("Codex の closed-loop は、本物の起動部と git を通って窓を開き、送出を起動し、stdout に何も出さずに 0", func(t *testing.T) {
			t.Parallel()
			root, id := codexTree(t)
			cwd := filepath.Join(root, "docs")
			out, errOut := runCodexHook(t, generatedCodexCommand(t, "SessionStart", "", "closed-loop"), cwd, id,
				`{"cwd":"`+cwd+`","hook_event_name":"SessionStart","session_id":"s1","source":"startup","transcript_path":null}`)
			assert.Empty(t, out)
			assert.Empty(t, errOut)
			ws := windows(t, root)
			require.Len(t, ws, 1)
			assert.Equal(t, agentrules.AgentCodex, ws[0].Agent)
			assert.Eventually(t, func() bool {
				_, err := os.Stat(filepath.Join(root, "sent"))
				return err == nil
			}, 10*time.Second, 50*time.Millisecond)
		})
	})
}

// checkHookRowsHaveHandlers は、Test_hookTable の「hook の表のどの行も、hook の入力を読む実在の下位コマンドを指し、その期限は行の timeout より短い」を確かめます。
func checkHookRowsHaveHandlers(t *testing.T) {
	t.Parallel()
	rows := agentrules.HookTable()
	require.NotEmpty(t, rows)
	for _, row := range rows {
		h, ok := handlers[row.Sub]
		require.True(t, ok, "%+v", row)
		assert.True(t, h.payload, "%+v", row)
		assert.Less(t, deadlineFor(h, env{}), time.Duration(row.Timeout)*time.Second, "%+v", row)
	}
}

// checkHandlersInTable は、Test_hookTable の「hook の入力を読む下位コマンドは、どれも表の行から起動される」を確かめます。
func checkHandlersInTable(t *testing.T) {
	t.Parallel()
	used := map[string]bool{}
	for _, row := range agentrules.HookTable() {
		used[row.Sub] = true
	}
	for name, h := range handlers {
		if h.payload {
			assert.True(t, used[name], name)
		}
	}
}

// checkClosedLoopRows は、Test_hookTable の「closed-loop は、どちらのエージェントでも、打刻するすべての event に表の行をちょうど1つ持ち、どの行の event も打刻の事象へ写る」を確かめます。
func checkClosedLoopRows(t *testing.T) {
	t.Parallel()
	count := map[string]int{}
	for _, row := range agentrules.HookTable() {
		if row.Sub != "closed-loop" {
			continue
		}
		_, ok := closedLoopKinds[row.Event]
		assert.True(t, ok, "closed-loop の行の event は打刻の事象へ写る: %+v", row)
		count[row.Agent+" "+row.Event]++
	}
	for _, agent := range []string{agentrules.AgentClaude, agentrules.AgentCodex} {
		for event := range closedLoopKinds {
			assert.Equal(t, 1, count[agent+" "+event], agent+" "+event)
		}
	}
}

// checkPrepareErrors は、Test_prepare の「異常系」を、木 root と、その source の hash id で確かめます。
func checkPrepareErrors(t *testing.T, root, id string) {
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
		{name: "-agent が無い", args: nil, cwd: root, msg: msgUsage},
		{name: "知らないエージェント", args: []string{"-agent", "gemini"}, cwd: root, msg: msgUsage},
		{name: "-contract（宣言の表を読む command-guard だけの引数）", args: []string{"-agent", agentrules.AgentClaude, "-contract", agentrules.Contract()}, cwd: root, msg: msgUsage},
		{name: "余計な引数", args: append(hookFlags(agentrules.AgentClaude), "y"), cwd: root, msg: msgUsage},
		{name: "知らない flag", args: append([]string{"-x"}, hookFlags(agentrules.AgentClaude)...), cwd: root, msg: msgUsage},
		{name: "cwd が無い", args: hookFlags(agentrules.AgentClaude), cwd: "", msg: msgPayload},
		{name: "Claude Code で CLAUDE_PROJECT_DIR が無い", project: "-", args: hookFlags(agentrules.AgentClaude), cwd: root, msg: msgProject},
		{name: "Codex で cwd が作業ツリーの外", args: hookFlags(agentrules.AgentCodex), cwd: t.TempDir(), msg: msgLookup},
		{name: "Codex で期限が切れて直下を問えない", ctx: canceled, args: hookFlags(agentrules.AgentCodex), cwd: t.TempDir(), msg: msgDeadline},
		{name: "期限が切れて source を読めない", ctx: canceled, args: hookFlags(agentrules.AgentClaude), cwd: root, msg: msgDeadline},
		{name: "binary だけ古い", id: "stale", args: hookFlags(agentrules.AgentClaude), cwd: root, msg: msgStale},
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
			agent, got, msg := prepare(ctx, "x", tc.args, hookInput(t, sessionStartInput(tc.cwd)), e)
			assert.Equal(t, tc.msg, msg)
			assert.Empty(t, agent)
			assert.Empty(t, got)
		})
	}
}

func Test_handler_failWith(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("知らせ方が無ければ、固定の1行を stderr に出して 1", func(t *testing.T) {
			t.Parallel()
			e, _, out, errb := hookEnv(t.TempDir(), "")
			assert.Equal(t, exitError, handler{}.failWith(e, msgPayload))
			assert.Empty(t, out.String())
			assert.Equal(t, msgPayload+"\n", errb.String())
		})

		t.Run("知らせ方が在れば、それに任せて終了値を返す", func(t *testing.T) {
			t.Parallel()
			e, _, out, errb := hookEnv(t.TempDir(), "")
			assert.Equal(t, exitOK, handler{fail: contextFail(eventSessionStart)}.failWith(e, msgPayload))
			_, text := contextOf(t, out.String())
			assert.Equal(t, msgPayload, text)
			assert.Empty(t, errb.String())
		})
	})
}

func Test_writeContext(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("event の文脈へ文を足す JSON を1行出し、0 を返す", func(t *testing.T) {
			t.Parallel()
			var out strings.Builder
			assert.Equal(t, exitOK, writeContext(&out, eventPreToolUse, "a\n<b>"))
			assert.JSONEq(t, `{"hookSpecificOutput":{"hookEventName":"PreToolUse","additionalContext":"a\n<b>"}}`, out.String())
			assert.Equal(t, 1, strings.Count(out.String(), "\n"))
		})
	})
}

func Test_contextFail(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("固定の1行を event の文脈へ足し、stderr に何も出さずに 0", func(t *testing.T) {
			t.Parallel()
			e, _, out, errb := hookEnv(t.TempDir(), "")
			assert.Equal(t, exitOK, contextFail(eventSessionStart)(e, msgStale))
			event, text := contextOf(t, out.String())
			assert.Equal(t, "SessionStart", event)
			assert.Equal(t, msgStale, text)
			assert.Empty(t, errb.String())
		})
	})
}

func Test_quietFail(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("固定の1行を stderr に出し、stdout に何も出さずに 0", func(t *testing.T) {
			t.Parallel()
			e, _, out, errb := hookEnv(t.TempDir(), "")
			assert.Equal(t, exitOK, quietFail(e, msgStale))
			assert.Empty(t, out.String())
			assert.Equal(t, msgStale+"\n", errb.String())
		})
	})
}

func Test_parseHookArgs(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for _, agent := range []string{agentrules.AgentClaude, agentrules.AgentCodex} {
			t.Run(agent+" を受ける", func(t *testing.T) {
				t.Parallel()
				got, ok := parseHookArgs("x", []string{"-agent", agent})
				assert.True(t, ok)
				assert.Equal(t, agent, got)
			})
		}
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, args := range map[string][]string{
			"-agent が無い":   nil,
			"知らないエージェント":   {"-agent", "gemini"},
			"余計な引数":        {"-agent", "codex", "x"},
			"知らない flag":    {"-agent", "codex", "-contract", "x"},
			"-agent の値が無い": {"-agent"},
		} {
			t.Run(name+"なら受けない", func(t *testing.T) {
				t.Parallel()
				got, ok := parseHookArgs("x", args)
				assert.False(t, ok)
				assert.Empty(t, got)
			})
		}
	})
}

func Test_binaryRoot(t *testing.T) {
	t.Parallel()

	root, _ := hookTree(t)
	failing := func(context.Context) func(string) (string, error) {
		return func(string) (string, error) { return "", errLookup }
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for name, tc := range map[string]struct {
			agent, project, cwd string
			lookup              func(context.Context) func(string) (string, error)
			want                string
		}{
			"Claude Code は CLAUDE_PROJECT_DIR の作業ツリーの直下":     {agent: agentrules.AgentClaude, project: filepath.Join(root, "docs"), cwd: "/elsewhere", want: root},
			"Claude Code で直下を問えなければ CLAUDE_PROJECT_DIR そのもの": {agent: agentrules.AgentClaude, project: filepath.Join(root, "docs"), cwd: "/elsewhere", lookup: failing, want: filepath.Join(root, "docs")},
			"Codex は hook の cwd の作業ツリーの直下":                   {agent: agentrules.AgentCodex, cwd: filepath.Join(root, "docs"), want: root},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				e, _, _, _ := hookEnv(tc.project, "")
				e.lookup = treeLookup(root)
				if tc.lookup != nil {
					e.lookup = tc.lookup
				}
				got, msg := binaryRoot(t.Context(), tc.agent, tc.cwd, e)
				assert.Empty(t, msg)
				assert.Equal(t, tc.want, got)
			})
		}
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("Claude Code で CLAUDE_PROJECT_DIR が無ければ msgProject", func(t *testing.T) {
			t.Parallel()
			e, _, _, _ := hookEnv("", "")
			got, msg := binaryRoot(t.Context(), agentrules.AgentClaude, root, e)
			assert.Equal(t, msgProject, msg)
			assert.Empty(t, got)
		})

		t.Run("Codex で cwd の直下を問えなければ msgLookup", func(t *testing.T) {
			t.Parallel()
			e, _, _, _ := hookEnv("", "")
			e.lookup = failing
			got, msg := binaryRoot(t.Context(), agentrules.AgentCodex, root, e)
			assert.Equal(t, msgLookup, msg)
			assert.Empty(t, got)
		})
	})
}

func Test_lookupMsg(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("期限が生きていれば、問えないことを知らせる", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, msgLookup, lookupMsg(t.Context()))
		})

		t.Run("期限が切れていれば、期限切れを知らせる", func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			assert.Equal(t, msgDeadline, lookupMsg(ctx))
		})
	})
}

func Test_docLines(t *testing.T) {
	t.Parallel()

	root, _ := hookTree(t)
	routes, err := docrouter.Load(root)
	require.NoError(t, err)

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for name, tc := range map[string]struct {
			targets []string
			want    []string
		}{
			"木の中の編集先ごとに1行":          {targets: []string{"docs/a.md", "x.txt"}, want: []string{docsA, "- x.txt: README.md"}},
			"木の外の編集先は行にしない":         {targets: []string{filepath.Join(t.TempDir(), "a.md")}, want: nil},
			".. を含む編集先は、1度だけ1行で添える": {targets: []string{"../a.md", "docs/../b.md", "x.txt"}, want: []string{"- x.txt: README.md", dotDotLine}},
			"編集先が無ければ行も無い":          {targets: nil, want: nil},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				got, err := docLines(root, root, tc.targets, routes)
				require.NoError(t, err)
				assert.Equal(t, tc.want, got)
			})
		}
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("編集先の README を調べられなければ誤りを返す", func(t *testing.T) {
			t.Parallel()
			testenv.RequireNonRoot(t, "特権実行では読めないディレクトリも読めるため検証できない")
			tree, _ := hookTree(t)
			locked := filepath.Join(tree, "docs", "locked")
			require.NoError(t, os.MkdirAll(locked, 0o750))
			require.NoError(t, os.Chmod(locked, 0))
			t.Cleanup(func() { _ = os.Chmod(locked, 0o750) }) //nolint:gosec // G302: テストの後片付けで、元の権限へ戻す
			_, err := docLines(tree, tree, []string{"docs/locked/a.md"}, routes)
			require.ErrorIs(t, err, fs.ErrPermission)
		})
	})
}

func Test_hasDotDot(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for name, tc := range map[string]struct {
			p    string
			want bool
		}{
			"先頭の段の ..":        {p: "../a.md", want: true},
			"途中の段の ..":        {p: "a/../b.md", want: true},
			"末尾の段の ..":        {p: "/w/a/..", want: true},
			".. だけ":           {p: "..", want: true},
			"名前の一部の .. は段でない": {p: "a..b.md", want: false},
			"ディレクトリ名の一部の .. も段でない": {p: "x..y/z.md", want: false},
			".. を含まない": {p: "/w/docs/a.md", want: false},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, tc.want, hasDotDot(tc.p))
			})
		}
	})
}

func Test_editTargets(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for name, tc := range map[string]struct {
			agent string
			in    map[string]any
			want  []string
			edit  bool
		}{
			"Claude Code の Edit は file_path":        {agent: agentrules.AgentClaude, in: edit("Edit", "/w", "/w/a.md"), want: []string{"/w/a.md"}, edit: true},
			"Claude Code の Write も file_path":       {agent: agentrules.AgentClaude, in: edit("Write", "/w", "b.md"), want: []string{"b.md"}, edit: true},
			"Codex の apply_patch は patch の見出し":      {agent: agentrules.AgentCodex, in: patch("/w", "*** Add File: a\n*** Delete File: b\n"), want: []string{"a", "b"}, edit: true},
			"Codex の apply_patch の見出しが無ければ空":        {agent: agentrules.AgentCodex, in: patch("/w", "x\n"), want: nil, edit: true},
			"編集の道具でなければ edit でない":                   {agent: agentrules.AgentClaude, in: edit("Read", "/w", "/w/a.md"), want: nil, edit: false},
			"Codex の Edit は Claude Code の道具として読まない": {agent: agentrules.AgentCodex, in: edit("Edit", "/w", "/w/a.md"), want: nil, edit: false},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				got, isEdit, err := editTargets(tc.agent, hookInput(t, tc.in))
				require.NoError(t, err)
				assert.Equal(t, tc.edit, isEdit)
				assert.Equal(t, tc.want, got)
			})
		}
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, tc := range map[string]struct {
			agent string
			in    map[string]any
		}{
			"Edit の file_path が空":       {agent: agentrules.AgentClaude, in: edit("Edit", "/w", "")},
			"apply_patch の command が無い": {agent: agentrules.AgentCodex, in: edit("apply_patch", "/w", "x")},
		} {
			t.Run(name+"なら ErrPayload", func(t *testing.T) {
				t.Parallel()
				_, isEdit, err := editTargets(tc.agent, hookInput(t, tc.in))
				require.ErrorIs(t, err, hookpayload.ErrPayload)
				assert.True(t, isEdit)
			})
		}
	})
}

func Test_resolveExisting(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("在る祖先の symlink を解き、まだ無い残りをつなぐ", func(t *testing.T) {
			t.Parallel()
			target := t.TempDir()
			link := filepath.Join(t.TempDir(), "link")
			require.NoError(t, os.Symlink(target, link))
			want, err := filepath.EvalSymlinks(target)
			require.NoError(t, err)
			assert.Equal(t, filepath.Join(want, "x", "y.md"), resolveExisting(filepath.Join(link, "x", "y.md")))
		})

		t.Run("在るパスはそのまま解く", func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			want, err := filepath.EvalSymlinks(dir)
			require.NoError(t, err)
			assert.Equal(t, want, resolveExisting(dir))
		})
	})
}
