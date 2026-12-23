package agentrules

import (
	"strconv"
	"strings"
	"unicode"

	"mvdan.cc/sh/v3/syntax"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// ErrCodexRules は、Codex の rules を読めないこと。
var ErrCodexRules = xerrors.New("Codex の rules を読めません")

// CodexRule は、Codex の rules の1つの prefix_rule。Pattern の各要素は、argv のその位置に当たる字句の選択肢である。
type CodexRule struct {
	Pattern       [][]string
	Decision      string
	Justification string
	Match         [][]string
}

// ParseCodexRules は、Codex の rules のファイルの中身を読みます。
//
// 読むのは、このリポジトリが書く形だけである: `#` のコメントと、`prefix_rule(` に `pattern`・`decision`・
// `justification`・`match` のキーワード引数を並べた呼び出し。値は二重引用の文字列と、文字列か文字列の list を
// 要素に持つ list。ほかの形は ErrCodexRules で落とす。
func ParseCodexRules(src string) ([]CodexRule, error) {
	pos := 0
	peek := func() byte {
		for pos < len(src) {
			switch c := src[pos]; c {
			case '#':
				for pos < len(src) && src[pos] != '\n' {
					pos++
				}
			case ' ', '\t', '\n', '\r':
				pos++
			default:
				return c
			}
		}

		return 0
	}
	ident := func() string {
		peek()
		start := pos
		for pos < len(src) && (src[pos] == '_' || unicode.IsLetter(rune(src[pos])) || unicode.IsDigit(rune(src[pos]))) {
			pos++
		}

		return src[start:pos]
	}
	expect := func(c byte) error {
		if peek() != c {
			return xerrors.Wrapf(ErrCodexRules, "%q が要る位置: %d", c, pos)
		}
		pos++

		return nil
	}
	str := func() (string, error) {
		start := pos
		for pos++; pos < len(src) && src[pos] != '\n'; pos++ {
			switch src[pos] {
			case '\\':
				pos++
			case '"':
				pos++
				s, err := strconv.Unquote(src[start:pos])
				if err != nil {
					return "", xerrors.Wrap(ErrCodexRules, "文字列のエスケープを外せない")
				}

				return s, nil
			}
		}

		return "", xerrors.Wrap(ErrCodexRules, "閉じていない文字列")
	}
	var value func() (any, error)
	value = func() (any, error) {
		switch peek() {
		case '"':
			return str()
		case '[':
			pos++
			out := []any{}
			for peek() != ']' {
				if pos >= len(src) {
					return nil, xerrors.Wrap(ErrCodexRules, "閉じていない list")
				}
				v, err := value()
				if err != nil {
					return nil, err
				}
				out = append(out, v)
				if peek() == ',' {
					pos++
				}
			}
			pos++

			return out, nil
		default:
			return nil, xerrors.Wrapf(ErrCodexRules, "文字列か list の要る位置: %d", pos)
		}
	}

	var rules []CodexRule
	for peek() != 0 {
		if name := ident(); name != "prefix_rule" {
			return nil, xerrors.Wrapf(ErrCodexRules, "prefix_rule でない呼び出し: %q", name)
		}
		if err := expect('('); err != nil {
			return nil, err
		}
		var r CodexRule
		for peek() != ')' {
			if pos >= len(src) {
				return nil, xerrors.Wrap(ErrCodexRules, "閉じていない prefix_rule")
			}
			key := ident()
			if err := expect('='); err != nil {
				return nil, err
			}
			v, err := value()
			if err != nil {
				return nil, err
			}
			if err := assignRuleArg(&r, key, v); err != nil {
				return nil, err
			}
			if peek() == ',' {
				pos++
			}
		}
		pos++
		if len(r.Pattern) == 0 || r.Decision == "" {
			return nil, xerrors.Wrap(ErrCodexRules, "pattern か decision の無い prefix_rule")
		}
		rules = append(rules, r)
	}

	return rules, nil
}

// assignRuleArg は、キーワード引数 key の値 v を r へ置きます。
func assignRuleArg(r *CodexRule, key string, v any) error {
	switch key {
	case "pattern":
		pat, ok := toPattern(v)
		if !ok {
			return xerrors.Wrap(ErrCodexRules, "pattern が文字列か文字列の list の list でない")
		}
		r.Pattern = pat
	case "decision", "justification":
		s, ok := v.(string)
		if !ok {
			return xerrors.Wrapf(ErrCodexRules, "%s が文字列でない", key)
		}
		if key == "decision" {
			r.Decision = s
		} else {
			r.Justification = s
		}
	case "match":
		list, ok := v.([]any)
		if !ok {
			return xerrors.Wrap(ErrCodexRules, "match が list でない")
		}
		for _, e := range list {
			argv, ok := toStrings(e)
			if !ok {
				return xerrors.Wrap(ErrCodexRules, "match の要素が文字列の list でない")
			}
			r.Match = append(r.Match, argv)
		}
	default:
		return xerrors.Wrapf(ErrCodexRules, "知らないキーワード引数: %q", key)
	}

	return nil
}

// toPattern は、pattern の値を、位置ごとの選択肢の並びへ写します。
func toPattern(v any) ([][]string, bool) {
	list, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([][]string, 0, len(list))
	for _, e := range list {
		if s, ok := e.(string); ok {
			out = append(out, []string{s})

			continue
		}
		alts, ok := toStrings(e)
		if !ok || len(alts) == 0 {
			return nil, false
		}
		out = append(out, alts)
	}

	return out, true
}

// toStrings は、文字列の list を []string へ写します。
func toStrings(v any) ([]string, bool) {
	list, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(list))
	for _, e := range list {
		s, ok := e.(string)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}

	return out, true
}

// CodexMatches は、argv が rule の pattern に先頭から当たるかを返します。
func CodexMatches(rule CodexRule, argv []string) bool {
	if len(argv) < len(rule.Pattern) {
		return false
	}
	for i, alts := range rule.Pattern {
		hit := false
		for _, a := range alts {
			if argv[i] == a {
				hit = true

				break
			}
		}
		if !hit {
			return false
		}
	}

	return true
}

// CodexVerdict は、command を Codex の rules で判定した結果（Forbidden か None）を返します。
//
// Codex の実物の読み方の写しであって、境界ではない。command を bash として読み、`&&`・`||`・`;`・`|` で
// 区切った各起動の argv を rules に当て、どれかが forbidden の rule に当たれば forbidden とする。起動の前の
// 代入は外す。字面で決まらない語は、それより前の語だけで当てる（決まらない語はどの字句とも等しくない）。
// bash として読めないコマンドは、どの rule にも当てない。
func CodexVerdict(rules []CodexRule, command string) Verdict {
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(command), "")
	if err != nil {
		return None
	}
	verdict := None
	syntax.Walk(f, func(n syntax.Node) bool {
		ce, ok := n.(*syntax.CallExpr)
		if !ok || len(ce.Args) == 0 {
			return true
		}
		var argv []string
		for _, w := range ce.Args {
			s, lit := wordText(w)
			if !lit {
				break
			}
			argv = append(argv, s)
		}
		for _, r := range rules {
			if r.Decision == string(Forbidden) && CodexMatches(r, argv) {
				verdict = Forbidden
			}
		}

		return true
	})

	return verdict
}

// wordText は、語の引用を外した値と、字面で決まるか（変数・コマンド置換・算術を含まないか）を返します。
func wordText(w *syntax.Word) (string, bool) {
	var b strings.Builder
	var walk func(parts []syntax.WordPart) bool
	walk = func(parts []syntax.WordPart) bool {
		for _, part := range parts {
			switch x := part.(type) {
			case *syntax.Lit:
				b.WriteString(unescapeLit(x.Value))
			case *syntax.SglQuoted:
				b.WriteString(x.Value)
			case *syntax.DblQuoted:
				if !walk(x.Parts) {
					return false
				}
			default:
				return false
			}
		}

		return true
	}
	if !walk(w.Parts) {
		return "", false
	}

	return b.String(), true
}

// unescapeLit は、引用の外の字句の `\` を外します。
func unescapeLit(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
		}
		b.WriteByte(s[i])
	}

	return b.String()
}
