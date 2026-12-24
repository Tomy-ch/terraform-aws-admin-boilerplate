package agentrules

import (
	"bytes"
	"encoding/json"
	"slices"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// CodexHooksFile は、Codex の hook の設定の生成物の path。ファイルの全体を生成器が持つ。
const CodexHooksFile = ".codex/hooks.json"

// launcher は、hook の起動部の、木の直下からの相対の path。
const launcher = "scripts/agent-hook/launch.sh"

// hook の表の行が名指すエージェント。scripts/agent-hook の下位コマンドへ -agent で渡す。
const (
	AgentClaude = "claude"
	AgentCodex  = "codex"
)

// hook の event の名前。
const (
	EventPreToolUse   = "PreToolUse"
	EventSessionStart = "SessionStart"
	EventPreCompact   = "PreCompact"
	EventSessionEnd   = "SessionEnd"
)

// hook の表の下位コマンドの名前（scripts/agent-hook の handlers）と、行の timeout（秒）。
const (
	subClosedLoop = "closed-loop"
	subDocRouter  = "doc-router"
	hookTimeout   = 10
)

// sessionEndTimeout は、SessionEnd の行の timeout の上限（秒）。Codex は SessionEnd の hook に3秒までしか与えない。
const sessionEndTimeout = 3

// HookRow は、hook の表の1行。
type HookRow struct {
	// Agent は、行を置く設定（AgentClaude は .claude/settings.json、AgentCodex は .codex/hooks.json）。
	Agent string
	Event string
	// Matcher は空でよい（その event のすべてに当たる）。
	Matcher string
	// Sub は、scripts/agent-hook の下位コマンド。
	Sub string
	// Timeout は秒。
	Timeout int
}

// hookTable は、Claude Code と Codex に登録する hook。同じ event に複数の行を置くと、それぞれ別の hook として並ぶ。
var hookTable = []HookRow{
	{Agent: AgentClaude, Event: EventPreToolUse, Matcher: "Bash", Sub: "command-guard", Timeout: hookTimeout},
	{Agent: AgentClaude, Event: EventPreToolUse, Matcher: "Edit|Write", Sub: subDocRouter, Timeout: hookTimeout},
	{Agent: AgentClaude, Event: EventSessionStart, Sub: "session-start", Timeout: hookTimeout},
	{Agent: AgentClaude, Event: EventSessionStart, Sub: subClosedLoop, Timeout: hookTimeout},
	{Agent: AgentClaude, Event: EventPreCompact, Sub: subClosedLoop, Timeout: hookTimeout},
	{Agent: AgentClaude, Event: EventSessionEnd, Sub: subClosedLoop, Timeout: sessionEndTimeout},
	{Agent: AgentCodex, Event: EventPreToolUse, Matcher: "apply_patch", Sub: subDocRouter, Timeout: hookTimeout},
	{Agent: AgentCodex, Event: EventSessionStart, Sub: "session-start", Timeout: hookTimeout},
	{Agent: AgentCodex, Event: EventSessionStart, Sub: subClosedLoop, Timeout: hookTimeout},
	{Agent: AgentCodex, Event: EventPreCompact, Sub: subClosedLoop, Timeout: hookTimeout},
	{Agent: AgentCodex, Event: EventSessionEnd, Sub: subClosedLoop, Timeout: sessionEndTimeout},
}

// HookTable は、hook の表の写しを返します。
func HookTable() []HookRow { return slices.Clone(hookTable) }

// codexInstructionsHook は、Codex の SessionStart で CODEX.md を渡す、表の外の固定の hook。agent-hook を通さない。
var codexInstructionsHook = hookGroup{
	Matcher: "startup|resume|clear|compact|fork",
	Hooks: []hookEntry{{
		Type:                   "command",
		Command:                `"$(git rev-parse --show-toplevel 2>/dev/null || pwd)"/.codex/hooks/load-codex-instructions.sh`,
		StatusMessage:          "CODEX.md を読み込んでいます",
		AdditionalContextLimit: 8000,
	}},
}

// hookGroup は、hooks の event の下の1つの matcher。
type hookGroup struct {
	Matcher string      `json:"matcher,omitempty"`
	Hooks   []hookEntry `json:"hooks"`
}

// hookEntry は、hookGroup の下の1つの command。
type hookEntry struct {
	Type                   string `json:"type"`
	Command                string `json:"command"`
	Timeout                int    `json:"timeout,omitempty"`
	StatusMessage          string `json:"statusMessage,omitempty"`
	AdditionalContextLimit int    `json:"additionalContextLimit,omitempty"`
}

// validateHooks は、表の行の形を確かめます。欄の欠けた行、知らないエージェント、上限を超える SessionEnd の timeout、
// エージェント・event・matcher・下位コマンドが同じ2行は ErrTable —— 後から hook を足す変更が、先の登録を黙って重ねないため。
func validateHooks(rows []HookRow) error {
	seen := map[HookRow]bool{}
	for _, h := range rows {
		key := HookRow{Agent: h.Agent, Event: h.Event, Matcher: h.Matcher, Sub: h.Sub}
		switch {
		case h.Agent != AgentClaude && h.Agent != AgentCodex:
			return xerrors.Wrapf(ErrTable, "知らないエージェントの hook の行: %+v", h)
		case h.Event == "" || h.Sub == "" || h.Timeout <= 0:
			return xerrors.Wrapf(ErrTable, "欄の欠けた hook の行: %+v", h)
		case h.Event == EventSessionEnd && h.Timeout > sessionEndTimeout:
			return xerrors.Wrapf(ErrTable, "SessionEnd の timeout は %d 秒まで: %+v", sessionEndTimeout, h)
		case seen[key]:
			return xerrors.Wrapf(ErrTable, "同じ hook の行が2つある: %+v", h)
		}
		seen[key] = true
	}

	return nil
}

// hookGroups は、表の agent の行を、event ごとに表の順で1行1つの hookGroup にします。
func hookGroups(rows []HookRow, agent, contract string) (map[string][]hookGroup, error) {
	if err := validateHooks(rows); err != nil {
		return nil, err
	}
	out := map[string][]hookGroup{}
	for _, h := range rows {
		if h.Agent != agent {
			continue
		}
		out[h.Event] = append(out[h.Event], hookGroup{
			Matcher: h.Matcher,
			Hooks:   []hookEntry{{Type: "command", Command: hookCommand(h, contract), Timeout: h.Timeout}},
		})
	}

	return out, nil
}

// hookCommand は、hook の command を返します。木の直下を取れないか、起動部が読める通常のファイルでなければ、固定の1行を
// 出して exit 1 で終わる（エージェントは止めずに続け、静的な規則だけが効く）。起動部は sh で1度だけ起動し（実行ビットや
// interpreter に依らない）、その終了値と出力をそのまま返す。木の直下は、Claude Code では $CLAUDE_PROJECT_DIR、Codex では
// hook が走る session の cwd の git の作業ツリーの直下。
func hookCommand(h HookRow, contract string) string {
	l := `"$d/` + launcher + `"`
	root := `d="${CLAUDE_PROJECT_DIR:-}"; `
	if h.Agent == AgentCodex {
		root = `d=$(git rev-parse --show-toplevel 2>/dev/null) || d=''; `
	}

	return root + `if [ -z "$d" ] || [ ! -f ` + l + ` ] || [ ! -r ` + l + ` ]; then ` +
		`echo 'agent-hook: 起動部（` + launcher + `）が見つかりません' >&2; exit 1; fi; ` +
		`exec sh ` + l + ` ` + h.Sub + ` -agent ` + h.Agent + ` -contract ` + contract
}

// RenderCodexHooks は、.codex/hooks.json の中身を返します。SessionStart の先頭に CODEX.md を渡す固定の hook を置き、続けて
// 表の Codex の行を置く。
func RenderCodexHooks(rows []HookRow, contract string) (string, error) {
	hooks, err := hookGroups(rows, AgentCodex, contract)
	if err != nil {
		return "", err
	}
	hooks[EventSessionStart] = append([]hookGroup{codexInstructionsHook}, hooks[EventSessionStart]...)
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(struct {
		Hooks map[string][]hookGroup `json:"hooks"`
	}{hooks}); err != nil {
		return "", xerrors.Wrap(err, CodexHooksFile)
	}

	return b.String(), nil
}
