// Package hookpayload は、Claude Code の hook が stdin に渡す JSON を読む。scripts/agent-hook の下位コマンドが共有する。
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
	TranscriptPath string
}

// toolEvents は、tool_name と tool_input を必須とする event。
var toolEvents = map[string]bool{"PreToolUse": true, "PostToolUse": true, "PostToolUseFailure": true, "PermissionRequest": true}

// Parse は、hook の入力を読みます。hook_event_name と cwd は空でない文字列、道具の event では tool_name も空でない
// 文字列で tool_input は object でなければならない。ほかの欄は、在れば文字列でなければならない。知らない欄は読み飛ばす。
// どれかに外れれば ErrPayload。
func Parse(b []byte) (Payload, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil || raw == nil {
		return Payload{}, xerrors.Wrap(ErrPayload, "JSON の object でない")
	}
	var p Payload
	fields := []struct {
		key      string
		dst      *string
		required bool
	}{
		{key: "hook_event_name", dst: &p.HookEventName, required: true},
		{key: "cwd", dst: &p.Cwd, required: true},
		{key: "session_id", dst: &p.SessionID},
		{key: "tool_name", dst: &p.ToolName},
		{key: "source", dst: &p.Source},
		{key: "transcript_path", dst: &p.TranscriptPath},
	}
	for _, f := range fields {
		v, ok := raw[f.key]
		if !ok {
			if f.required {
				return Payload{}, xerrors.Wrapf(ErrPayload, "%s が無い", f.key)
			}

			continue
		}
		if err := json.Unmarshal(v, f.dst); err != nil {
			return Payload{}, xerrors.Wrapf(ErrPayload, "%s が文字列でない", f.key)
		}
		if f.required && *f.dst == "" {
			return Payload{}, xerrors.Wrapf(ErrPayload, "%s が空", f.key)
		}
	}
	if toolEvents[p.HookEventName] {
		if p.ToolName == "" {
			return Payload{}, xerrors.Wrap(ErrPayload, "tool_name が無いか空")
		}
		in, ok := raw["tool_input"]
		if !ok || !bytes.HasPrefix(bytes.TrimSpace(in), []byte("{")) {
			return Payload{}, xerrors.Wrap(ErrPayload, "tool_input が object でない")
		}
		p.ToolInput = in
	}

	return p, nil
}

// BashCommand は、tool_input の command を返します。空でない文字列でなければ ErrPayload。
func (p Payload) BashCommand() (string, error) {
	var in struct {
		Command *string `json:"command"`
	}
	if err := json.Unmarshal(p.ToolInput, &in); err != nil || in.Command == nil || *in.Command == "" {
		return "", xerrors.Wrap(ErrPayload, "tool_input.command が空でない文字列でない")
	}

	return *in.Command, nil
}
