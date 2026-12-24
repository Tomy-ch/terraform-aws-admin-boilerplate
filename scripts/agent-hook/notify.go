package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"terraform-aws-boilerplate/scripts/agent-hook/internal/hookpayload"
	"terraform-aws-boilerplate/scripts/lib/agentrules"
	"terraform-aws-boilerplate/scripts/lib/docrouter"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// hook の event の名前（出力の hookEventName）。
const (
	eventSessionStart = agentrules.EventSessionStart
	eventPreToolUse   = agentrules.EventPreToolUse
)

// doc-router の固定の1行。
const (
	msgRoutes  = "agent-hook: doc-router の表（" + docrouter.File + "）を読めません"
	msgResolve = "agent-hook: doc-router: 編集先を統べる文書を引けません"
	docsHeader = "doc-router: 編集の前に、次の文書を読んでください（編集先: 文書）。"
	dotDotLine = "- （.. を含む編集先は、統べる文書を引きません）"
)

// writeContext は、hook の出力として、event の文脈へ text を足す JSON を1行出し、exit 0 を返します。
func writeContext(w io.Writer, event, text string) int {
	b, err := json.Marshal(map[string]any{"hookSpecificOutput": map[string]string{
		"hookEventName": event, "additionalContext": text,
	}})
	if err != nil {
		panic(err)
	}
	fmt.Fprintln(w, string(b))

	return exitOK
}

// contextFail は、固定の1行を event の文脈へ足して exit 0 で終わる知らせ方を返します。
func contextFail(event string) func(e env, msg string) int {
	return func(e env, msg string) int { return writeContext(e.stdout, event, msg) }
}

// quietFail は、固定の1行を stderr に出し、stdout に何も出さずに exit 0 で終わる知らせ方です。
func quietFail(e env, msg string) int {
	fmt.Fprintln(e.stderr, msg)

	return exitOK
}

// prepare は、表から起動した下位コマンドの引数（-agent）を読み、binary が source に合うかを確かめて、エージェントと、binary
// を照らした木の直下を返します。合わなければ、知らせる固定の1行を返す。宣言の表を読まないので、契約の版は照らさない。
func prepare(ctx context.Context, name string, args []string, p hookpayload.Payload, e env) (string, string, string) {
	agent, ok := parseHookArgs(name, args)
	if !ok {
		return "", "", msgUsage
	}
	if p.Cwd == "" {
		return "", "", msgPayload
	}
	root, msg := binaryRoot(ctx, agent, p.Cwd, e)
	if msg != "" {
		return "", "", msg
	}
	if err := checkIdentity(ctx, root, e.buildID); err != nil {
		if ctx.Err() != nil {
			return "", "", msgDeadline
		}

		return "", "", healStale(ctx, e, root, msgStale, msgRebuild)
	}

	return agent, root, ""
}

// parseHookArgs は、-agent（claude か codex）だけを読みます。
func parseHookArgs(name string, args []string) (string, bool) {
	fs := newFlags(name)
	agent := fs.String("agent", "", "")
	if fs.Parse(args) != nil || fs.NArg() != 0 || (*agent != agentrules.AgentClaude && *agent != agentrules.AgentCodex) {
		return "", false
	}

	return *agent, true
}

// binaryRoot は、binary を照らす木（起動部を起動した木）の直下を返します。Claude Code では $CLAUDE_PROJECT_DIR の作業
// ツリーの直下（問えなければそのまま）、Codex では hook の cwd の作業ツリーの直下（hook の表の command と同じ解き方）。
// 取れなければ、知らせる固定の1行を返す。
func binaryRoot(ctx context.Context, agent, cwd string, e env) (string, string) {
	toplevel := e.lookup(ctx)
	if agent == agentrules.AgentCodex {
		top, err := toplevel(cwd)
		if err != nil {
			return "", lookupMsg(ctx)
		}

		return top, ""
	}
	root := e.getenv("CLAUDE_PROJECT_DIR")
	if root == "" {
		return "", msgProject
	}
	if top, err := toplevel(root); err == nil {
		return top, ""
	}

	return root, ""
}

// lookupMsg は、作業ツリーの直下を問えなかったときの固定の1行を返します。期限切れを、問えない理由と取り違えない。
func lookupMsg(ctx context.Context) string {
	if ctx.Err() != nil {
		return msgDeadline
	}

	return msgLookup
}

// runSessionStart は、hook の cwd の checkout の状態の1行を、SessionStart の文脈へ足します。
func runSessionStart(ctx context.Context, args []string, p hookpayload.Payload, e env) int {
	_, root, msg := prepare(ctx, "session-start", args, p, e)
	if msg != "" {
		return writeContext(e.stdout, eventSessionStart, msg)
	}
	if startedSession(p.Source) && ownBinary(e, root) {
		_ = e.spawnBackground(ctx, "fetch-release", "-root", root)
	}

	return writeContext(e.stdout, eventSessionStart, e.notice(ctx, p.Cwd))
}

// runDocRouter は、編集先を統べる文書（docrouter.Resolve）を、書く前に PreToolUse の文脈へ足します。編集の道具でない、
// 編集先が hook の cwd の作業ツリーの外（`..` を含まないもの）、どの編集先にも文書が当たらない、のどれかなら何も出さない。編集の道具なのに編集先を
// 1つも読めなければ（apply_patch の patch の見出しの形が変わったときなど）、読めないことを知らせる。
func runDocRouter(ctx context.Context, args []string, p hookpayload.Payload, e env) int {
	agent, _, msg := prepare(ctx, "doc-router", args, p, e)
	if msg == "" && p.RequireTool() != nil {
		msg = msgPayload
	}
	if msg != "" {
		return writeContext(e.stdout, eventPreToolUse, msg)
	}
	targets, edit, err := editTargets(agent, p)
	switch {
	case err != nil || (edit && len(targets) == 0):
		return writeContext(e.stdout, eventPreToolUse, msgPayload)
	case !edit:
		return exitOK
	}
	tree, err := e.lookup(ctx)(p.Cwd)
	switch {
	case xerrors.Is(err, errNoToplevel):
		return exitOK
	case err != nil:
		return writeContext(e.stdout, eventPreToolUse, lookupMsg(ctx))
	}
	routes, err := docrouter.Load(tree)
	if err != nil {
		return writeContext(e.stdout, eventPreToolUse, msgRoutes)
	}
	lines, err := docLines(tree, p.Cwd, targets, routes)
	if err != nil {
		return writeContext(e.stdout, eventPreToolUse, msgResolve)
	}
	if len(lines) == 0 {
		return exitOK
	}

	return writeContext(e.stdout, eventPreToolUse, docsHeader+"\n"+strings.Join(lines, "\n"))
}

// docLines は、作業ツリーの直下 tree の中の編集先ごとに、統べる文書を並べた1行を返します。木の外の編集先と、文書の当たらない
// 編集先は行にしない。`..` を含む編集先は、木の内外を判定せずに引かず、引かなかったことを1度だけ1行で添える（黙って落と
// さない）。
func docLines(tree, cwd string, targets []string, routes []docrouter.Route) ([]string, error) {
	var lines []string
	dotDot := false
	for _, t := range targets {
		if hasDotDot(t) {
			dotDot = true

			continue
		}
		rel, ok := relInTree(tree, cwd, t)
		if !ok {
			continue
		}
		docs, err := docrouter.Resolve(tree, rel, routes)
		if err != nil {
			return nil, err
		}
		if len(docs) > 0 {
			lines = append(lines, "- "+rel+": "+strings.Join(docs, ", "))
		}
	}
	if dotDot {
		lines = append(lines, dotDotLine)
	}

	return lines, nil
}

// hasDotDot は、パス p が `..` の段を含むかを返します。`a..b` のような名前の一部は段ではない。
func hasDotDot(p string) bool {
	return slices.Contains(strings.Split(filepath.ToSlash(p), "/"), "..")
}

// editTargets は、編集の道具の hook の入力から編集先のパスを返します。edit は、それが編集の道具（Claude Code の Edit・Write、
// Codex の apply_patch）の入力だったか。編集の道具なのに編集先の欄が空でない文字列でなければ ErrPayload。
func editTargets(agent string, p hookpayload.Payload) ([]string, bool, error) {
	switch {
	case agent == agentrules.AgentClaude && (p.ToolName == "Edit" || p.ToolName == "Write"):
		f, err := p.ToolString("file_path")
		if err != nil {
			return nil, true, err
		}

		return []string{f}, true, nil
	case agent == agentrules.AgentCodex && p.ToolName == "apply_patch":
		patch, err := p.ToolString("command")
		if err != nil {
			return nil, true, err
		}

		return patchPaths(patch), true, nil
	default:
		return nil, false, nil
	}
}

// patchHeaders は、apply_patch の patch で、編集先のパスを持つ行の接頭辞。
var patchHeaders = []string{"*** Add File: ", "*** Update File: ", "*** Delete File: ", "*** Move to: "}

// patchPaths は、apply_patch の patch の本文から、編集先のパスを書かれた順に1度ずつ返します。読める行が無ければ空。
func patchPaths(patch string) []string {
	var out []string
	for _, line := range strings.Split(patch, "\n") {
		line = strings.TrimRight(line, "\r")
		for _, h := range patchHeaders {
			if rest, ok := strings.CutPrefix(line, h); ok {
				if p := strings.TrimSpace(rest); p != "" && !slices.Contains(out, p) {
					out = append(out, p)
				}
			}
		}
	}

	return out
}

// relInTree は、編集先 p（相対なら cwd から）の、作業ツリーの直下 tree からの相対パスを返します。tree の外か tree そのもの
// なら false。symlink は、在る祖先まで解いて比べる（まだ無いファイルも書ける）。`..` を含む p は、symlink を解く前に字面で
// 畳むと指す先と食い違うので、木の外として扱う。
func relInTree(tree, cwd, p string) (string, bool) {
	if hasDotDot(p) {
		return "", false
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(cwd, p)
	}
	rel, err := filepath.Rel(resolveExisting(filepath.Clean(tree)), resolveExisting(filepath.Clean(p)))
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}

	return filepath.ToSlash(rel), true
}

// resolveExisting は、p の在る最も深い祖先の symlink を解き、残りをつないだパスを返します。どの祖先も解けなければ p。
func resolveExisting(p string) string {
	for d := p; ; d = filepath.Dir(d) {
		if r, err := filepath.EvalSymlinks(d); err == nil {
			rest, err := filepath.Rel(d, p)
			if err != nil {
				return p
			}

			return filepath.Join(r, rest)
		}
		if filepath.Dir(d) == d {
			return p
		}
	}
}
