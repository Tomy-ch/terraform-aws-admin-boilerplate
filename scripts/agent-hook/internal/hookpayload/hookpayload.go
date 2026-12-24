// Package hookpayload は、Claude Code と Codex の hook が stdin に渡す JSON を読む。scripts/agent-hook の下位コマンドが共有する。
//
// 誤りの文は入力の断片を含まない（hook の出力は会話に戻る）。
package hookpayload

import (
	"bytes"
	"encoding/json"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// ErrPayload は、入力が hook の JSON として読めないか、必須の欄が欠けるか、欄の型が違うこと。
var ErrPayload = xerrors.New("hook の入力が読めません")

// Payload は、hook の入力のうち agent-hook が読む欄。
type Payload struct {
	SessionID      string
	Cwd            string
	HookEventName  string
	ToolName       string
	ToolInput      json.RawMessage
	Source         string
	Trigger        string
	TranscriptPath string
}

// Parse は、hook の入力を読みます。JSON の object でなければならず、読む欄（hook_event_name・cwd・session_id・tool_name・
// source・trigger・transcript_path）は、在れば文字列（null は transcript_path だけ受け、空として読む。Codex は transcript の
// 無い session で null を渡す）、tool_input は在れば object でなければならない。知らない欄は読み飛ばす。
// どれかに外れれば ErrPayload。どの欄が必須かは event と下位コマンドで違うので、RequireTool ほかで確かめる。
func Parse(b []byte) (Payload, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil || raw == nil {
		return Payload{}, xerrors.Wrap(ErrPayload, "JSON の object でない")
	}
	var p Payload
	fields := []struct {
		key      string
		dst      *string
		nullable bool
	}{
		{key: "hook_event_name", dst: &p.HookEventName},
		{key: "cwd", dst: &p.Cwd},
		{key: "session_id", dst: &p.SessionID},
		{key: "tool_name", dst: &p.ToolName},
		{key: "source", dst: &p.Source},
		{key: "trigger", dst: &p.Trigger},
		{key: "transcript_path", dst: &p.TranscriptPath, nullable: true},
	}
	for _, f := range fields {
		v, ok := raw[f.key]
		if !ok {
			continue
		}
		if bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			if f.nullable {
				continue
			}

			return Payload{}, xerrors.Wrapf(ErrPayload, "%s が null", f.key)
		}
		if err := json.Unmarshal(v, f.dst); err != nil {
			return Payload{}, xerrors.Wrapf(ErrPayload, "%s が文字列でない", f.key)
		}
	}
	if in, ok := raw["tool_input"]; ok {
		if !bytes.HasPrefix(bytes.TrimSpace(in), []byte("{")) {
			return Payload{}, xerrors.Wrap(ErrPayload, "tool_input が object でない")
		}
		p.ToolInput = in
	}

	return p, nil
}

// RequireTool は、道具の event の必須の欄（空でない hook_event_name・cwd・tool_name と、object の tool_input）を確かめます。
// 欠ければ ErrPayload。
func (p Payload) RequireTool() error {
	switch {
	case p.HookEventName == "":
		return xerrors.Wrap(ErrPayload, "hook_event_name が無いか空")
	case p.Cwd == "":
		return xerrors.Wrap(ErrPayload, "cwd が無いか空")
	case p.ToolName == "":
		return xerrors.Wrap(ErrPayload, "tool_name が無いか空")
	case p.ToolInput == nil:
		return xerrors.Wrap(ErrPayload, "tool_input が無い")
	}

	return nil
}

// BashCommand は、tool_input の command を返します。空でない文字列でなければ ErrPayload。
func (p Payload) BashCommand() (string, error) {
	return p.ToolString("command")
}

// ToolString は、tool_input の欄 key を返します。空でない文字列でなければ ErrPayload。
func (p Payload) ToolString(key string) (string, error) {
	var in map[string]json.RawMessage
	var v *string
	if err := json.Unmarshal(p.ToolInput, &in); err != nil || json.Unmarshal(in[key], &v) != nil || v == nil || *v == "" {
		return "", xerrors.Wrapf(ErrPayload, "tool_input.%s が空でない文字列でない", key)
	}

	return *v, nil
}
