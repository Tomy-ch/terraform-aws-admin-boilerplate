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
		"$(call RUN_SCRIPT_HOST_ARGS,g/tool) sub -x \"y\"; z",
		"$(call RUN_SCRIPT_HOST,g/tool,arg",
		"x; $(call RUN_SCRIPT_HOST,g/tool,sub -a \"b\") && y",
		"$(call RUN_SCRIPT_HOST,g/t,$(X) -y) z",
		"$(call RUN_SCRIPT_HOST_ARGS,g/t) a $(B) \"c\"; d",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if _, n, err := shellWords(s); err == nil && (n < 0 || n > len(s)) {
			t.Fatalf("終わりの位置 %d が範囲の外です（長さ %d）", n, len(s))
		}
		for _, prefix := range []string{"RUN_SCRIPT_HOST", "RUN_SCRIPT_HOST_ARGS"} {
			checkCallSpan(t, s, prefix)
		}
	})
}

// checkCallSpan は、s の中の最初の `$(call <prefix>,` から読んだ callSpan が、エラーでないとき、その位置から始まる入力の頭で、
// 外側の括弧の閉じる位置で終わる（_ARGS はそこまでを含む）ことを見ます。
func checkCallSpan(t *testing.T, s, prefix string) {
	t.Helper()
	start := strings.Index(s, "$(call "+prefix+",")
	if start < 0 {
		return
	}
	got, err := callSpan(s, start, prefix)
	if err != nil {
		return
	}
	if !strings.HasPrefix(s[start:], got) || !strings.HasPrefix(got, "$(call "+prefix+",") {
		t.Fatalf("callSpan の字面 %q が、位置 %d から始まる呼び出しではありません", got, start)
	}
	closed := outerClose(got)
	if closed < 0 || (!strings.HasSuffix(prefix, "_ARGS") && closed != len(got)) {
		t.Fatalf("callSpan の字面 %q が外側の括弧の閉じる位置で終わっていません（閉じる位置 %d）", got, closed)
	}
}

// outerClose は、s の括弧の深さが初めて 0 に戻る位置の次の添字を返します。閉じなければ -1 です。
func outerClose(s string) int {
	depth := 0
	for i := range len(s) {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return -1
}
