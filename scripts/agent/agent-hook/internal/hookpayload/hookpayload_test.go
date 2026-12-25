package hookpayload

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_Parse(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("欄をすべて読み、知らない欄は読み飛ばす", func(t *testing.T) {
			t.Parallel()
			got, err := Parse([]byte(`{"session_id":"s","cwd":"/w","hook_event_name":"PreToolUse","tool_name":"Bash",` +
				`"tool_input":{"command":"ls"},"transcript_path":"/t","permission_mode":"auto","extra":1}`))
			require.NoError(t, err)
			assert.Equal(t, Payload{
				SessionID: "s", Cwd: "/w", HookEventName: "PreToolUse", ToolName: "Bash",
				ToolInput: json.RawMessage(`{"command":"ls"}`), TranscriptPath: "/t",
			}, got)
		})

		t.Run("欄が無くても読み、必須かは見ない", func(t *testing.T) {
			t.Parallel()
			got, err := Parse([]byte(`{"tool_name":"Read"}`))
			require.NoError(t, err)
			assert.Equal(t, Payload{ToolName: "Read"}, got)
			got, err = Parse([]byte(`{"cwd":"/w","hook_event_name":"SessionStart","source":"startup"}`))
			require.NoError(t, err)
			assert.Equal(t, "startup", got.Source)
		})

		t.Run("trigger を読み、transcript_path の null だけは空として受ける", func(t *testing.T) {
			t.Parallel()
			got, err := Parse([]byte(`{"hook_event_name":"PreCompact","trigger":"manual","transcript_path":null}`))
			require.NoError(t, err)
			assert.Equal(t, Payload{HookEventName: "PreCompact", Trigger: "manual"}, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		cases := map[string]string{
			"JSON でない":                `{`,
			"object でない":              `[]`,
			"null":                    `null`,
			"cwd が文字列でない":             `{"cwd":1}`,
			"tool_name が文字列でない":       `{"tool_name":1}`,
			"任意の欄が文字列でない":             `{"session_id":[]}`,
			"任意の欄が null":              `{"tool_name":"Bash","session_id":null}`,
			"cwd が null":              `{"cwd":null}`,
			"tool_input が null":       `{"tool_input":null}`,
			"trigger が null":          `{"trigger":null}`,
			"trigger が文字列でない":         `{"trigger":1}`,
			"transcript_path が文字列でない": `{"transcript_path":1}`,
			"tool_input が object でない": `{"tool_input":"ls"}`,
		}
		for name, in := range cases {
			t.Run(name+"なら ErrPayload", func(t *testing.T) {
				t.Parallel()
				_, err := Parse([]byte(in))
				require.ErrorIs(t, err, ErrPayload)
			})
		}
	})
}

func Test_Payload_RequireTool(t *testing.T) {
	t.Parallel()

	full := Payload{HookEventName: "PreToolUse", Cwd: "/w", ToolName: "Bash", ToolInput: json.RawMessage(`{}`)}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("必須の欄が揃えば通る", func(t *testing.T) {
			t.Parallel()
			require.NoError(t, full.RequireTool())
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, change := range map[string]func(*Payload){
			"hook_event_name が無い": func(p *Payload) { p.HookEventName = "" },
			"cwd が無い":             func(p *Payload) { p.Cwd = "" },
			"tool_name が無い":       func(p *Payload) { p.ToolName = "" },
			"tool_input が無い":      func(p *Payload) { p.ToolInput = nil },
		} {
			t.Run(name+"なら ErrPayload", func(t *testing.T) {
				t.Parallel()
				p := full
				change(&p)
				require.ErrorIs(t, p.RequireTool(), ErrPayload)
			})
		}
	})
}

func Test_Payload_BashCommand(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("command を返す", func(t *testing.T) {
			t.Parallel()
			got, err := Payload{ToolInput: json.RawMessage(`{"command":"git status","timeout":1}`)}.BashCommand()
			require.NoError(t, err)
			assert.Equal(t, "git status", got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, in := range map[string]string{
			"command が無い":     `{}`,
			"command が空":      `{"command":""}`,
			"command が文字列でない": `{"command":1}`,
			"tool_input が無い":  ``,
		} {
			t.Run(name+"なら ErrPayload", func(t *testing.T) {
				t.Parallel()
				_, err := Payload{ToolInput: json.RawMessage(in)}.BashCommand()
				require.ErrorIs(t, err, ErrPayload)
			})
		}
	})
}

func Test_Payload_ToolString(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("名指した欄を返す", func(t *testing.T) {
			t.Parallel()
			got, err := Payload{ToolInput: json.RawMessage(`{"file_path":"/w/a.md","content":"x"}`)}.ToolString("file_path")
			require.NoError(t, err)
			assert.Equal(t, "/w/a.md", got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, in := range map[string]string{
			"欄が無い":           `{"command":"x"}`,
			"欄が空":            `{"file_path":""}`,
			"欄が null":        `{"file_path":null}`,
			"欄が文字列でない":       `{"file_path":["a"]}`,
			"tool_input が無い": ``,
		} {
			t.Run(name+"なら ErrPayload", func(t *testing.T) {
				t.Parallel()
				_, err := Payload{ToolInput: json.RawMessage(in)}.ToolString("file_path")
				require.ErrorIs(t, err, ErrPayload)
			})
		}
	})
}
