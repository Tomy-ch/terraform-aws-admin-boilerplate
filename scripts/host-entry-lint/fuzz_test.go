package main

import (
	"strings"
	"testing"
)

// FuzzShellWords は、shellWords が panic せずに返り、エラーでないとき、コマンドの終わりの位置が 0 から入力の長さまでの
// 中にあることを見る。callSpan も、前置きの名前が現れる位置から読んで panic せずに返り、エラーでないとき、返す字面が
// その位置から始まる入力の頭であることを見る。
func FuzzShellWords(f *testing.F) {
	for _, s := range []string{
		"",
		"a b; c",
		"\"a\\$b\" 'c d' e | f",
		"x >&2 # y",
		"'open",
		"$(call RUN_SCRIPT_HOST_ARGS,tool) sub -x \"y\"; z",
		"$(call RUN_SCRIPT_HOST,tool,arg",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if _, n, err := shellWords(s); err == nil && (n < 0 || n > len(s)) {
			t.Fatalf("終わりの位置 %d が範囲の外です（長さ %d）", n, len(s))
		}
		for _, prefix := range []string{"RUN_SCRIPT_HOST", "RUN_SCRIPT_HOST_ARGS"} {
			start := strings.Index(s, "$(call "+prefix)
			if start < 0 {
				continue
			}
			if got, err := callSpan(s, start, prefix); err == nil && !strings.HasPrefix(s[start:], got) {
				t.Fatalf("callSpan の字面 %q が入力の頭ではありません", got)
			}
		}
	})
}
