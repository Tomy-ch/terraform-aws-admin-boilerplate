// Package agentrules は、AI エージェントに走らせない・確かめてから走らせる操作の宣言を1つに持ち、そこから
// Claude Code の設定（.claude/settings.json）と Codex CLI の rules（.codex/rules/*.rules）を生成する。
//
// 宣言は歯止めであって境界ではない。資格情報を持たせないことに代わるものではない。
package agentrules

// Verdict は、1つの操作への判定。
type Verdict string

const (
	// None は、当たる規則が無いこと。
	None Verdict = "none"
	// Allow は、Claude の静的な allow。
	Allow Verdict = "allow"
	// Ask は、Claude で確かめてから走らせること。
	Ask Verdict = "ask"
	// Deny は、Claude で走らせないこと。
	Deny Verdict = "deny"
	// Forbidden は、Codex で走らせないこと。
	Forbidden Verdict = "forbidden"
)

// rank は、Claude の判定の強さを返します。知らない判定は -1。
func rank(v Verdict) int {
	switch v {
	case None:
		return 0
	case Allow:
		return 1
	case Ask:
		return 2
	case Deny:
		return 3
	default:
		return -1
	}
}

// Stronger は、a と b のうち強い方（deny ＞ ask ＞ allow ＞ none）を返します。
func Stronger(a, b Verdict) Verdict {
	if rank(b) > rank(a) {
		return b
	}

	return a
}
