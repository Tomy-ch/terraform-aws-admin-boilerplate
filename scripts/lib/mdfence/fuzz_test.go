package mdfence

import (
	"strings"
	"testing"
)

// FuzzFor は、For が panic せずに返り、返すフェンスが3つ以上の backtick だけから成り、text の中に現れないことを見る
// （text の中の backtick の並びより長いので、text がフェンスを閉じない）。
func FuzzFor(f *testing.F) {
	for _, s := range []string{"", "a", "```", "a `b` ``c``", "````\n```"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, text string) {
		got := For(text)
		if len(got) < minLen || strings.Trim(got, "`") != "" {
			t.Fatalf("フェンスの形ではありません: %q", got)
		}
		if strings.Contains(text, got) {
			t.Fatalf("text の中にフェンス %q が現れます", got)
		}
	})
}
