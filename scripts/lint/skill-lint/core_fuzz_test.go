package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 読めた宣言は、空行と注釈のほかのすべての行を、1行1件で持つ。
func FuzzParseCoreDecl(f *testing.F) {
	sound := "\"" + coreDoc + "\" = \"" + coreSum + "\"\n"
	for _, seed := range []string{"", "# 注釈\n", sound, sound + sound, "[sha256]\n" + sound, sound + "x", "\r\n" + sound} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, content string) {
		declared, err := parseCoreDecl([]byte(content))
		if err != nil {
			require.ErrorIs(t, err, errCoreDecl)
			assert.Nil(t, declared)
			return
		}
		lines := 0
		for _, l := range strings.Split(content, "\n") {
			if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
				lines++
			}
		}
		assert.Len(t, declared, lines)
		for doc, sum := range declared {
			assert.Len(t, sum, 64)
			assert.Empty(t, strings.Trim(sum, "0123456789abcdef"), doc)
		}
	})
}

// SKILL.md の本文は、1行目の `---` と、その後の最初の `---` の行までを除いた残りで、ほかの文書は全体である。
func FuzzCoreBody(f *testing.F) {
	for _, seed := range []string{"", "---", "---\n", "---\n---", "---\n---\n", "---\na\n---\n本文\n---\n後\n", "---\r\na\r\n---\r\n本文", "本文\n---\n"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, content string) {
		text := strings.ReplaceAll(content, "\r\n", "\n")
		assert.Equal(t, text, string(coreBody([]byte(content), false)))

		want := text
		if lines := strings.Split(text, "\n"); lines[0] == "---" {
			for i, l := range lines[1:] {
				if l == "---" {
					want = strings.Join(lines[i+2:], "\n")
					break
				}
			}
		}
		assert.Equal(t, want, string(coreBody([]byte(content), true)))
	})
}
