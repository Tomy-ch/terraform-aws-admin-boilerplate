package agentrules

import (
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// ErrClaudeRule は、Claude の規則の形が読めないこと。
var ErrClaudeRule = xerrors.New("Claude の規則の形が読めません")

// Permissions は、Claude の settings.json の permissions の3つの list。
type Permissions struct {
	Allow []string `json:"allow,omitempty"`
	Ask   []string `json:"ask,omitempty"`
	Deny  []string `json:"deny,omitempty"`
}

// claudeRuleRe は、`Tool(spec)` の形の規則。
var claudeRuleRe = regexp.MustCompile(`^([A-Za-z]+)\((.+)\)$`)

// ParseClaudeRule は、規則 `Tool(spec)` を道具の名前と中身に分けます。形が違えば ErrClaudeRule。
func ParseClaudeRule(rule string) (tool, spec string, err error) {
	m := claudeRuleRe.FindStringSubmatch(rule)
	if m == nil {
		return "", "", xerrors.Wrap(ErrClaudeRule, rule)
	}

	return m[1], m[2], nil
}

// ClaudeVerdict は、道具 tool への入力 input（Bash ならコマンド、Edit なら木の直下からの相対の path）を、
// 静的な規則 p で判定した結果を返します。
//
// Claude Code の公式の文書の写しであって、実物の照合そのものではない。
// deny ＞ ask ＞ allow の順に、最初に当たったものが決める。Bash は複合のコマンドを起動ごとに分け、deny と ask は
// どれか1つの起動に当たれば効き、allow はすべての起動に当たったときだけ効く。形の読めない規則は当てない。
func ClaudeVerdict(p Permissions, tool, input string) Verdict {
	var parts []string
	if tool == "Bash" {
		parts = bashParts(input)
	} else {
		parts = []string{input}
	}
	switch {
	case slices.ContainsFunc(parts, func(part string) bool { return anyRuleMatches(p.Deny, tool, part) }):
		return Deny
	case slices.ContainsFunc(parts, func(part string) bool { return anyRuleMatches(p.Ask, tool, part) }):
		return Ask
	case len(parts) == 0:
		return None
	}
	for _, part := range parts {
		if !anyRuleMatches(p.Allow, tool, part) {
			return None
		}
	}

	return Allow
}

// anyRuleMatches は、規則 rules のどれかが道具 tool の入力の1つの部分 part に当たるかを返します。
func anyRuleMatches(rules []string, tool, part string) bool {
	for _, r := range rules {
		if claudeRuleMatches(r, tool, part) {
			return true
		}
	}

	return false
}

// claudeRuleMatches は、規則 rule が道具 tool の入力の1つの部分 part に当たるかを返します。
func claudeRuleMatches(rule, tool, part string) bool {
	rt, spec, err := ParseClaudeRule(rule)
	if err != nil || rt != tool {
		return false
	}
	if tool == "Bash" {
		return bashSpecRe(spec).MatchString(part)
	}

	return pathSpecMatches(spec, part)
}

// bashSpecRe は、Bash の規則の中身を正規表現へ写します。
//
// `*` は空白をまたいで何にでも当たる。末尾の「空白 + `*`」と、末尾の `:*` は、後ろに何も無い形にも当たる語の境目
// である（`ls *` は `ls` と `ls -la` に当たり、`lsof` に当たらない）。
func bashSpecRe(spec string) *regexp.Regexp {
	tail := ""
	switch {
	case strings.HasSuffix(spec, ":*"):
		spec = strings.TrimSuffix(spec, ":*")
		tail = "(?: .*)?"
	case strings.HasSuffix(spec, " *"):
		spec = strings.TrimSuffix(spec, " *")
		tail = "(?: .*)?"
	}
	parts := strings.Split(spec, "*")
	for i, p := range parts {
		parts[i] = regexp.QuoteMeta(p)
	}

	return regexp.MustCompile(`(?s)^` + strings.Join(parts, ".*") + tail + `$`)
}

// pathSpecMatches は、Edit の規則の中身（gitignore の書き方）が、木の直下からの相対の path に当たるかを返します。
// `/` で始まる中身は木の直下から、`**/` はどの深さにも当たる。`//` で始まる絶対の path は相対の path に当てない。
func pathSpecMatches(spec, path string) bool {
	if strings.HasPrefix(spec, "//") {
		return false
	}
	spec = strings.TrimPrefix(spec, "/")
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(spec); i++ {
		switch {
		case strings.HasPrefix(spec[i:], "**/"):
			b.WriteString("(?:.*/)?")
			i += 2
		case strings.HasPrefix(spec[i:], "**"):
			b.WriteString(".*")
			i++
		case spec[i] == '*':
			b.WriteString("[^/]*")
		case spec[i] == '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(spec[i : i+1]))
		}
	}
	b.WriteString("$")

	return regexp.MustCompile(b.String()).MatchString(path)
}

// bashParts は、コマンドを起動ごとの文字列に分けます。各起動から、先頭の代入と、公式の文書が剥がすと書く包み
// （timeout・time・nice・nohup・stdbuf・command・builtin・noglob）を除く。bash として読めなければ、コマンド全体を
// 1つの部分として返す。
func bashParts(command string) []string {
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(command), "")
	if err != nil {
		return []string{strings.TrimSpace(command)}
	}
	var parts []string
	syntax.Walk(f, func(n syntax.Node) bool {
		ce, ok := n.(*syntax.CallExpr)
		if !ok || len(ce.Args) == 0 {
			return true
		}
		words := make([]string, len(ce.Args))
		for i, w := range ce.Args {
			words[i], _ = wordText(w)
		}
		k := skipWrappers(words)
		if k >= len(ce.Args) {
			return true
		}
		start := ce.Args[k].Pos().Offset()
		end := ce.Args[len(ce.Args)-1].End().Offset()
		parts = append(parts, command[start:end])

		return true
	})

	return parts
}

// skipWrappers は、words の先頭の包みとその option を読み飛ばした位置を返します。
func skipWrappers(words []string) int {
	k := 0
	for k < len(words) {
		switch words[k] {
		case "nohup", "builtin", "noglob":
			k++
		case "command", "time":
			k++
			for k < len(words) && words[k] == "-p" {
				k++
			}
		case "timeout":
			k = skipOptions(words, k+1, map[string]bool{"-s": true, "-k": true, "--signal": true, "--kill-after": true}) + 1
		case "nice":
			k = skipOptions(words, k+1, map[string]bool{"-n": true, "--adjustment": true})
		case "stdbuf":
			k = skipOptions(words, k+1, map[string]bool{"-i": true, "-o": true, "-e": true})
		default:
			return k
		}
	}

	return k
}

// skipOptions は、i から続く `-` で始まる語を読み飛ばした位置を返します。takesValue に在る option は次の語も飛ばす。
// 位置は語の数を超えない。
func skipOptions(words []string, i int, takesValue map[string]bool) int {
	for i < len(words) && strings.HasPrefix(words[i], "-") {
		if takesValue[words[i]] {
			i++
		}
		i++
	}

	return min(i, len(words))
}
