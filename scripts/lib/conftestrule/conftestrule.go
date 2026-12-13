// Package conftestrule は、Conftest が判定の規則として評価する規則の名前を持ちます。正本は Conftest の
// policy/engine.go の warningRegex と failureRegex で、版は mise.toml の aqua:open-policy-agent/conftest です。
package conftestrule

import (
	"regexp"
	"strings"
)

// Names は、Conftest が判定に読む規則の名前の接頭辞を、正規表現の選択肢として並べたものです。
const Names = "deny|violation|warn"

// head は、字下げの無い行で、Conftest が判定の規則として評価する名前（接頭辞と、`_` に英数字が続く段の0個以上）
// の規則を宣言する行の頭です。名前は英数字と `_` でない文字か行末で終わる。
var head = regexp.MustCompile(`^(?:default[ \t]+)?(?:` + Names + `)(?:_[A-Za-z0-9]+)*(?:[^A-Za-z0-9_]|$)`)

// HeadLines は、src のうち、Conftest が判定の規則として評価する名前の規則を宣言する行の番号（1始まり）を返します。
func HeadLines(src string) []int {
	var lines []int
	for i, line := range strings.Split(src, "\n") {
		if head.MatchString(line) {
			lines = append(lines, i+1)
		}
	}

	return lines
}
