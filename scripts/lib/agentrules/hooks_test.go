package agentrules

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// localCodexHooks は、.codex/hooks.json を、本体の型に依らずテスト自身のキーで読んだもの（Codex が読むキー）。
type localCodexHooks struct {
	Hooks map[string][]struct {
		Matcher string `json:"matcher"`
		Hooks   []struct {
			Type                   string `json:"type"`
			Command                string `json:"command"`
			Timeout                int    `json:"timeout"`
			StatusMessage          string `json:"statusMessage"`
			AdditionalContextLimit int    `json:"additionalContextLimit"`
		} `json:"hooks"`
	} `json:"hooks"`
}

// readLocalCodexHooks は、hooks.json を localCodexHooks で読み、知らないキーを誤りにします。
func readLocalCodexHooks(t *testing.T, s string) localCodexHooks {
	t.Helper()
	var got localCodexHooks
	dec := json.NewDecoder(strings.NewReader(s))
	dec.DisallowUnknownFields()
	require.NoError(t, dec.Decode(&got))

	return got
}

// assertProductionCodexHooks は、hooks.json が、SessionStart の先頭に CODEX.md を渡す固定の hook を、続けて本番の表の
// Codex の行を event ごとに表の順で1つずつ置くことを確かめます。Claude の行は置かない。
func assertProductionCodexHooks(t *testing.T, s, contract string) {
	t.Helper()
	got := readLocalCodexHooks(t, s)
	want := map[string][]HookRow{}
	for _, h := range HookTable() {
		if h.Agent == AgentCodex {
			want[h.Event] = append(want[h.Event], h)
		}
	}
	require.Len(t, got.Hooks, len(want))
	start := got.Hooks["SessionStart"]
	require.NotEmpty(t, start)
	assert.Equal(t, "startup|resume|clear|compact|fork", start[0].Matcher)
	require.Len(t, start[0].Hooks, 1)
	assert.True(t, strings.HasSuffix(start[0].Hooks[0].Command, `/.codex/hooks/load-codex-instructions.sh`), start[0].Hooks[0].Command)
	assert.Equal(t, 8000, start[0].Hooks[0].AdditionalContextLimit)
	assert.Equal(t, "CODEX.md を読み込んでいます", start[0].Hooks[0].StatusMessage)
	for event, rows := range want {
		groups := got.Hooks[event]
		if event == "SessionStart" {
			groups = groups[1:]
		}
		require.Len(t, groups, len(rows), event)
		for i, h := range rows {
			assert.Equal(t, h.Matcher, groups[i].Matcher)
			require.Len(t, groups[i].Hooks, 1)
			e := groups[i].Hooks[0]
			assert.Equal(t, "command", e.Type)
			assert.Equal(t, h.Timeout, e.Timeout)
			assert.True(t, strings.HasPrefix(e.Command, `d=$(git rev-parse --show-toplevel 2>/dev/null) || d=''; `), e.Command)
			assertRowCommand(t, e.Command, h, contract)
		}
	}
}

func Test_HookTable(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("本番の表は、宣言した hook の行をちょうど持つ", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, []HookRow{
				{Agent: AgentClaude, Event: "PreToolUse", Matcher: "Bash", Sub: "command-guard", Timeout: 10, OnFailure: "block"},
				{Agent: AgentClaude, Event: "PreToolUse", Matcher: "Edit|Write", Sub: "doc-router", Timeout: 10},
				{Agent: AgentClaude, Event: "SessionStart", Sub: "session-start", Timeout: 10},
				{Agent: AgentClaude, Event: "SessionStart", Sub: "closed-loop", Timeout: 10},
				{Agent: AgentClaude, Event: "PreCompact", Sub: "closed-loop", Timeout: 10},
				{Agent: AgentClaude, Event: "SessionEnd", Sub: "closed-loop", Timeout: 3},
				{Agent: AgentCodex, Event: "PreToolUse", Matcher: "apply_patch", Sub: "doc-router", Timeout: 10},
				{Agent: AgentCodex, Event: "SessionStart", Sub: "session-start", Timeout: 10},
				{Agent: AgentCodex, Event: "SessionStart", Sub: "closed-loop", Timeout: 10},
				{Agent: AgentCodex, Event: "PreCompact", Sub: "closed-loop", Timeout: 10},
				{Agent: AgentCodex, Event: "SessionEnd", Sub: "closed-loop", Timeout: 3},
			}, HookTable())
		})

		t.Run("本番の表は形の検査を通り、写しを書き換えても表は変わらない", func(t *testing.T) {
			t.Parallel()
			require.NoError(t, validateHooks(hookTable))
			got := HookTable()
			require.NotEmpty(t, got)
			got[0].Sub = "x"
			assert.NotEqual(t, "x", hookTable[0].Sub)
		})

		t.Run("SessionEnd の行は timeout を3秒にちょうど収める", func(t *testing.T) {
			t.Parallel()
			require.NoError(t, validateHooks([]HookRow{{Agent: AgentCodex, Event: "SessionEnd", Sub: "x", Timeout: sessionEndTimeout}}))
			require.ErrorIs(t, validateHooks([]HookRow{{Agent: AgentCodex, Event: "SessionEnd", Sub: "x", Timeout: sessionEndTimeout + 1}}), ErrTable)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("知らない event の行は ErrTable", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, validateHooks([]HookRow{{Agent: AgentClaude, Event: "Sessionstart", Sub: "x", Timeout: 1}}), ErrTable)
		})
	})
}

func Test_RenderCodexHooks(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("本番の表から、固定の hook と Codex の行を置き、HTML の文字を逃がさず、末尾に改行を置く", func(t *testing.T) {
			t.Parallel()
			got, err := RenderCodexHooks(hookTable, "abcd")
			require.NoError(t, err)
			assert.True(t, strings.HasSuffix(got, "}\n"))
			assert.NotContains(t, got, "\\u0026")
			assert.NotContains(t, got, "-agent claude")
			assert.NotContains(t, got, `"matcher": ""`)
			assertProductionCodexHooks(t, got, "abcd")
		})

		t.Run("表に Codex の行が無くても、CODEX.md を渡す固定の hook だけを置く", func(t *testing.T) {
			t.Parallel()
			got, err := RenderCodexHooks([]HookRow{{Agent: AgentClaude, Event: "PreToolUse", Matcher: "Bash", Sub: "command-guard", Timeout: 10}}, "abcd")
			require.NoError(t, err)
			h := readLocalCodexHooks(t, got)
			require.Len(t, h.Hooks, 1)
			require.Len(t, h.Hooks["SessionStart"], 1)
			assert.Equal(t, codexInstructionsHook.Hooks[0].Command, h.Hooks["SessionStart"][0].Hooks[0].Command)
		})
	})

	t.Run("契約の版が変わっても、hooks.json の字面は変わらない", func(t *testing.T) {
		t.Parallel()
		a, err := RenderCodexHooks(hookTable, "aaaa")
		require.NoError(t, err)
		b, err := RenderCodexHooks(hookTable, "bbbb")
		require.NoError(t, err)
		assert.Equal(t, a, b)
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("Claude の行だけが壊れていても ErrTable", func(t *testing.T) {
			t.Parallel()
			_, err := RenderCodexHooks([]HookRow{{Agent: AgentClaude, Event: "PreToolUse", Matcher: "Bash", Timeout: 1}}, "abcd")
			require.ErrorIs(t, err, ErrTable)
		})
	})
}

func Test_launchFailOutput(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for _, event := range events {
			t.Run(event+" の文脈へ、固定の1行を JSON で渡す printf の1文", func(t *testing.T) {
				t.Parallel()
				got := launchFailOutput(event)
				body, ok := strings.CutPrefix(got, `printf '%s\n' '`)
				require.True(t, ok, got)
				body, ok = strings.CutSuffix(body, "'")
				require.True(t, ok, got)
				var out map[string]map[string]string
				require.NoError(t, json.Unmarshal([]byte(body), &out))
				assert.Equal(t, map[string]map[string]string{"hookSpecificOutput": {"hookEventName": event, "additionalContext": msgLaunchFail}}, out)
			})
		}
	})
}

func Test_validateHooks(t *testing.T) {
	t.Parallel()

	ok := HookRow{Agent: AgentClaude, Event: EventSessionStart, Sub: "x", Timeout: 1}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("matcher の無い行と、event と matcher が同じで下位コマンドの違う行を受ける", func(t *testing.T) {
			t.Parallel()
			other := ok
			other.Sub = "y"
			require.NoError(t, validateHooks([]HookRow{ok, other}))
		})

		t.Run("matcher だけ違う行を受ける", func(t *testing.T) {
			t.Parallel()
			other := ok
			other.Matcher = "startup"
			require.NoError(t, validateHooks([]HookRow{ok, other}))
		})

		t.Run("Claude の command-guard の行の onFailure の block を受ける", func(t *testing.T) {
			t.Parallel()
			row := HookRow{Agent: AgentClaude, Event: EventPreToolUse, Matcher: "Bash", Sub: subCommandGuard, Timeout: 1, OnFailure: OnFailureBlock}
			require.NoError(t, validateHooks([]HookRow{row}))
		})

		t.Run("行が無くても受ける", func(t *testing.T) {
			t.Parallel()
			require.NoError(t, validateHooks(nil))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, row := range map[string]HookRow{
			"知らないエージェント":                    {Agent: "x", Event: EventSessionStart, Sub: "x", Timeout: 1},
			"event が無い":                     {Agent: AgentClaude, Sub: "x", Timeout: 1},
			"知らない event":                    {Agent: AgentClaude, Event: "Stop", Sub: "x", Timeout: 1},
			"下位コマンドが無い":                     {Agent: AgentClaude, Event: EventSessionStart, Timeout: 1},
			"timeout が無い":                   {Agent: AgentClaude, Event: EventSessionStart, Sub: "x"},
			"SessionEnd の timeout が上限を超える":  {Agent: AgentCodex, Event: EventSessionEnd, Sub: "x", Timeout: sessionEndTimeout + 1},
			"onFailure が block でない":         {Agent: AgentClaude, Event: EventPreToolUse, Sub: subCommandGuard, Timeout: 1, OnFailure: "continue"},
			"Codex の行に onFailure":           {Agent: AgentCodex, Event: EventPreToolUse, Sub: subCommandGuard, Timeout: 1, OnFailure: OnFailureBlock},
			"command-guard でない行に onFailure": {Agent: AgentClaude, Event: EventPreToolUse, Sub: subDocRouter, Timeout: 1, OnFailure: OnFailureBlock},
		} {
			t.Run(name+"なら ErrTable", func(t *testing.T) {
				t.Parallel()
				require.ErrorIs(t, validateHooks([]HookRow{row}), ErrTable)
			})
		}

		t.Run("同じ行が2つなら ErrTable", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, validateHooks([]HookRow{ok, ok}), ErrTable)
		})

		t.Run("timeout だけ違う同じ行も ErrTable", func(t *testing.T) {
			t.Parallel()
			other := ok
			other.Timeout = ok.Timeout + 1
			require.ErrorIs(t, validateHooks([]HookRow{ok, other}), ErrTable)
		})
	})
}

func Test_hookGroups(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("エージェントの行だけを、event ごとに表の順で1行1つの組にする", func(t *testing.T) {
			t.Parallel()
			rows := []HookRow{
				{Agent: AgentCodex, Event: EventSessionStart, Sub: "a", Timeout: 1},
				{Agent: AgentClaude, Event: EventSessionStart, Sub: "b", Timeout: 2},
				{Agent: AgentCodex, Event: EventSessionStart, Matcher: "startup", Sub: "c", Timeout: 3},
			}
			got, err := hookGroups(rows, AgentCodex, "v")
			require.NoError(t, err)
			require.Len(t, got, 1)
			require.Len(t, got[EventSessionStart], 2)
			assert.Empty(t, got[EventSessionStart][0].Matcher)
			assert.Equal(t, []hookEntry{{Type: "command", Command: hookCommand(rows[0], "v"), Timeout: 1}}, got[EventSessionStart][0].Hooks)
			assert.Equal(t, "startup", got[EventSessionStart][1].Matcher)
			assert.Equal(t, 3, got[EventSessionStart][1].Hooks[0].Timeout)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("ほかのエージェントの行が壊れていても ErrTable", func(t *testing.T) {
			t.Parallel()
			_, err := hookGroups([]HookRow{{Agent: AgentClaude, Event: EventSessionStart, Timeout: 1}}, AgentCodex, "v")
			require.ErrorIs(t, err, ErrTable)
		})
	})
}

func Test_checkRecovery(t *testing.T) {
	t.Parallel()

	read := func(t *testing.T, decl string) MakeInfo {
		t.Helper()
		info, err := ReadMake(stmtsOf([]mf{{name: "a.mk", content: quietDecl + decl}}))
		require.NoError(t, err)

		return info
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("build の入口の target がすべて宣言に在れば受ける", func(t *testing.T) {
			t.Parallel()
			require.NoError(t, checkRecovery(read(t, ".PHONY: agent-hook-build ## b\n.PHONY: agent-rules-apply ## a\n")))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, decl := range map[string]string{
			"agent-hook-build が無い":  ".PHONY: agent-rules-apply ## a\n.PHONY: lint ## l\n",
			"agent-rules-apply が無い": ".PHONY: agent-hook-build ## b\n",
			"宣言の無い規則だけ在る":           ".PHONY: lint ## l\nagent-hook-build:\nagent-rules-apply:\n",
			"改名した target だけ在る":      ".PHONY: agent-hook-rebuild ## b\n.PHONY: agent-rules-apply ## a\n",
		} {
			t.Run(name+"なら ErrRecovery", func(t *testing.T) {
				t.Parallel()
				require.ErrorIs(t, checkRecovery(read(t, decl)), ErrRecovery)
			})
		}
	})
}
