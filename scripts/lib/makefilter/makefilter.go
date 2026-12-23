// Package makefilter は、make の filter 関数のパターンの意味で名前を照らします。
package makefilter

import "strings"

// Match は、name が p に当たるかを返します。`%` は最初の1つだけが任意の1文字以上の並びに当たり、`%` の無い
// パターンは完全一致です。
func Match(p, name string) bool {
	before, after, ok := strings.Cut(p, "%")
	if !ok {
		return p == name
	}

	return len(name) > len(before)+len(after) && strings.HasPrefix(name, before) && strings.HasSuffix(name, after)
}

// Any は、name が patterns のどれかに当たるかを返します。
func Any(patterns []string, name string) bool {
	for _, p := range patterns {
		if Match(p, name) {
			return true
		}
	}

	return false
}
