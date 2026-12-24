package makedecl

import (
	"strings"
	"testing"
)

// FuzzLines は、Lines と Statements が panic せずに返り、Lines の行番号が 1 から入力の行数までの中で増えていくことを見る。
// DefineName も、各行について panic せずに返ることを見る。
func FuzzLines(f *testing.F) {
	for _, s := range []string{"", "a := b\n", "x = a \\\n  b\n", "define X\nbody\nendef\n", ".PHONY: a ## 説明\na:\n\t@echo\n", "\\"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, content string) {
		n := strings.Count(content, "\n") + 1
		prev := 0
		for _, l := range Lines(content) {
			if l.No <= prev || l.No > n {
				t.Fatalf("行番号 %d が範囲の外か、増えていません（前 %d、行数 %d）", l.No, prev, n)
			}
			prev = l.No
			DefineName(l.Text)
		}
		Statements("f.mk", content)
	})
}
