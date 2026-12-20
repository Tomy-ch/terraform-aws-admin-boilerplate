package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const declOK = `{
	"commands": {"git": {"from": "runner"}, "go": {"from": "go"}, "opa": {"from": "mise:aqua:open-policy-agent/opa"}, "p": {"from": "built"}},
	"dynamic": [{"at": "t.f", "runs": "tool:x", "reason": "r"}, {"at": "t.g", "runs": "name:aws", "reason": "r"}],
	"exclusions": [{"tool": "t", "sub": "s", "name": "opa", "at": "t.command", "reason": "r"}]
}`

func Test_readDecl(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		d, err := readDecl([]byte(declOK))
		require.NoError(t, err)
		assert.Equal(t, "mise:aqua:open-policy-agent/opa", d.Commands["opa"].From)
		assert.Len(t, d.Dynamic, 2)
		assert.Equal(t, "opa", d.Exclusions[0].Name)
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		cases := map[string]string{
			"壊れた JSON":               `{"commands":`,
			"未知の key":                `{"commands": {"git": {"from": "runner"}}, "extra": 1}`,
			"重複した key":               `{"commands": {"git": {"from": "runner"}, "git": {"from": "go"}}}`,
			"後ろに続きがある":               `{"commands": {"git": {"from": "runner"}}} {}`,
			"commands が空":            `{"commands": {}}`,
			"読めない名前":                 `{"commands": {"a b": {"from": "runner"}}}`,
			"知らない from":              `{"commands": {"git": {"from": "apt"}}}`,
			"dynamic の reason が空":    `{"commands": {"git": {"from": "runner"}}, "dynamic": [{"at": "f", "runs": "self", "reason": " "}]}`,
			"dynamic の at が重複":       `{"commands": {"git": {"from": "runner"}}, "dynamic": [{"at": "f", "runs": "self", "reason": "r"}, {"at": "f", "runs": "make", "reason": "r"}]}`,
			"dynamic の runs が知らない":   `{"commands": {"git": {"from": "runner"}}, "dynamic": [{"at": "f", "runs": "tool:", "reason": "r"}]}`,
			"exclusions の reason が空": `{"commands": {"git": {"from": "runner"}}, "exclusions": [{"tool": "t", "name": "n", "at": "f", "reason": ""}]}`,
			"exclusions の at が無い":    `{"commands": {"git": {"from": "runner"}}, "exclusions": [{"tool": "t", "name": "n", "reason": "r"}]}`,
			"exclusions が重複":         `{"commands": {"git": {"from": "runner"}}, "exclusions": [{"tool": "t", "name": "n", "at": "f", "reason": "r"}, {"tool": "t", "name": "n", "at": "f", "reason": "r"}]}`,
		}
		for name, src := range cases {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				_, err := readDecl([]byte(src))
				require.ErrorIs(t, err, errDecl)
			})
		}
	})
}

func Test_noDuplicateKeys(t *testing.T) {
	t.Parallel()
	require.NoError(t, noDuplicateKeys([]byte(`{"a": {"x": 1}, "b": [{"x": 1}, {"x": 2}]}`)), "別の object の同じ key は重複ではない")
	require.ErrorIs(t, noDuplicateKeys([]byte(`{"a": [{"x": 1, "x": 2}]}`)), errDecl, "列の中の object の重複")
	require.ErrorIs(t, noDuplicateKeys([]byte(`{"a": `)), errDecl)
}
