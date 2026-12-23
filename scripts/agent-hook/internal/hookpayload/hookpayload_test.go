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

		t.Run("道具の event の欄をすべて読み、知らない欄は読み飛ばす", func(t *testing.T) {
			t.Parallel()
			got, err := Parse([]byte(`{"session_id":"s","cwd":"/w","hook_event_name":"PreToolUse","tool_name":"Bash",` +
				`"tool_input":{"command":"ls"},"transcript_path":"/t","permission_mode":"auto","extra":1}`))
			require.NoError(t, err)
			assert.Equal(t, Payload{
				SessionID: "s", Cwd: "/w", HookEventName: "PreToolUse", ToolName: "Bash",
				ToolInput: json.RawMessage(`{"command":"ls"}`), TranscriptPath: "/t",
			}, got)
		})

		t.Run("道具の無い event は tool_name を求めず、source を読む", func(t *testing.T) {
			t.Parallel()
			got, err := Parse([]byte(`{"cwd":"/w","hook_event_name":"SessionStart","source":"startup"}`))
			require.NoError(t, err)
			assert.Equal(t, "startup", got.Source)
			assert.Empty(t, got.ToolName)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		cases := map[string]string{
			"JSON でない":                  `{`,
			"object でない":                `[]`,
			"null":                      `null`,
			"hook_event_name が無い":       `{"cwd":"/w"}`,
			"cwd が無い":                   `{"hook_event_name":"SessionStart"}`,
			"cwd が空":                    `{"cwd":"","hook_event_name":"SessionStart"}`,
			"cwd が文字列でない":               `{"cwd":1,"hook_event_name":"SessionStart"}`,
			"任意の欄が文字列でない":               `{"cwd":"/w","hook_event_name":"SessionStart","session_id":[]}`,
			"道具の event に tool_name が無い": `{"cwd":"/w","hook_event_name":"PreToolUse","tool_input":{}}`,
			"tool_input が object でない":   `{"cwd":"/w","hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":"ls"}`,
			"tool_input が無い":            `{"cwd":"/w","hook_event_name":"PreToolUse","tool_name":"Bash"}`,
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
