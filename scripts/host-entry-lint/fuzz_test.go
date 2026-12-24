package main

import (
	"strings"
	"testing"
)

// FuzzShellWords は、shellWords が panic せずに返り、エラーでないとき、コマンドの終わりの位置が 0 から入力の長さまでの
// 中にあることを見る。callSpan も、前置きの呼び出し（`$(call <前置き>,`）が現れる位置から読んで panic せずに返り、
// エラーでないとき、返す字面がその位置から始まる入力の頭で、外側の括弧の閉じる位置で終わる（_ARGS はそこまでを含む）
// ことを見る。
func FuzzShellWords(f *testing.F) {
	for _, s := range []string{
		"",
		"a b; c",
		"\"a\\$b\" 'c d' e | f",
		"x >&2 # y",
		"'open",
		"$(call RUN_SCRIPT_HOST_ARGS,tool) sub -x \"y\"; z",
		"$(call RUN_SCRIPT_HOST,tool,arg",
		"x; $(call RUN_SCRIPT_HOST,tool,sub -a \"b\") && y",
		"$(call RUN_SCRIPT_HOST,t,$(X) -y) z",
		"$(call RUN_SCRIPT_HOST_ARGS,t) a $(B) \"c\"; d",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if _, n, err := shellWords(s); err == nil && (n < 0 || n > len(s)) {
			t.Fatalf("終わりの位置 %d が範囲の外です（長さ %d）", n, len(s))
		}
		for _, prefix := range []string{"RUN_SCRIPT_HOST", "RUN_SCRIPT_HOST_ARGS"} {
			start := strings.Index(s, "$(call "+prefix+",")
			if start < 0 {
				continue
			}
			got, err := callSpan(s, start, prefix)
			if err != nil {
				continue
			}
			if !strings.HasPrefix(s[start:], got) || !strings.HasPrefix(got, "$(call "+prefix+",") {
				t.Fatalf("callSpan の字面 %q が、位置 %d から始まる呼び出しではありません", got, start)
			}
			// 外側の括弧が閉じる位置（深さが初めて 0 に戻る所）。_ARGS でない前置きはそこで終わり、_ARGS はそこまでを含む。
			depth, closed := 0, -1
			for i := 0; i < len(got) && closed < 0; i++ {
				switch got[i] {
				case '(':
					depth++
				case ')':
					depth--
					if depth == 0 {
						closed = i + 1
					}
				}
			}
			if closed < 0 || (!strings.HasSuffix(prefix, "_ARGS") && closed != len(got)) {
				t.Fatalf("callSpan の字面 %q が外側の括弧の閉じる位置で終わっていません（閉じる位置 %d）", got, closed)
			}
		}
	})
}
