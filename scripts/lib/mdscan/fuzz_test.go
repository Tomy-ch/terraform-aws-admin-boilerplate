package mdscan

import (
	"strings"
	"testing"
)

// FuzzLines は、Lines・VisibleLines・InlineCodes が panic せずに返り、返す行の番号が 1 から入力の行数までの中で増えて
// いくことを見る。VisibleLines はエラーのときも行を返す。
func FuzzLines(f *testing.F) {
	for _, s := range []string{"", "a", "```go\nx\n```\n", "~~~\n", "<!-- a\nb -->c", "<!--", "`a` ``b`` `", "    ```\n"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, content string) {
		n := strings.Count(content, "\n") + 1
		check := func(name string, ls []Line) {
			prev := 0
			for _, l := range ls {
				if l.Number <= prev || l.Number > n {
					t.Fatalf("%s: 行番号 %d が範囲の外か、増えていません（前 %d、行数 %d）", name, l.Number, prev, n)
				}
				prev = l.Number
			}
		}
		check("Lines", Lines([]byte(content)))
		vis, _ := VisibleLines([]byte(content))
		check("VisibleLines", vis)
		for _, l := range strings.Split(content, "\n") {
			InlineCodes(l)
		}
	})
}
