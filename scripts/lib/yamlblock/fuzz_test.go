package yamlblock

import (
	"strings"
	"testing"
)

// FuzzContentLines は、ContentLines が panic せずに返り、返す行番号が 1 から入力の行数までの中にあることを見る。
func FuzzContentLines(f *testing.F) {
	for _, s := range []string{"", "a: |\n  b\nc: d\n", "run: >-2\n   x\n\n   y\n", "a: | # c\n b\n", "- |\n\tx\n"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, data string) {
		n := strings.Count(data, "\n") + 1
		for no := range ContentLines(data) {
			if no < 1 || no > n {
				t.Fatalf("行番号 %d が範囲の外です（行数 %d）", no, n)
			}
		}
	})
}
