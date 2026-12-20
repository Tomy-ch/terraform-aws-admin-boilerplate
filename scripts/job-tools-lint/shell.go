package main

import (
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

var errShell = xerrors.New("shell を読めません")

// shCall は、shell のコマンドの位置の1つの起動です。Words は引数を含む語の並びで、Literal[i] は Words[i] が字面で決まる
// （変数・コマンド置換・算術を含まない）かを表します。Assigns は起動の前置きの代入です。Line は src の中の行（1始まり）。
type shCall struct {
	Words   []string
	Literal []bool
	// Prefix[i] は、Words[i] の先頭の、字面で決まる部分です（Literal[i] なら Words[i] と同じ）。
	Prefix []string
	// Params[i] は、Words[i] がちょうど1つの位置引数か特殊な引数（$0・$1・"$@" など）なら、その名前です。
	Params  []string
	Assigns map[string]string
	// AssignPrefix は、Assigns の値の先頭の、字面で決まる部分です（PATH="/x/tmp/bin:$PATH" の /x/tmp/bin:）。
	AssignPrefix map[string]string
	Line         int
}

// Name は、起動するコマンドの名前です。字面で決まらなければ空です。
func (c shCall) Name() string {
	if len(c.Words) == 0 || !c.Literal[0] {
		return ""
	}
	return c.Words[0]
}

// parseCalls は、src を bash として読み、コマンドの位置の起動をすべて返します。パイプの両辺、&&・||・; の後、case の枝、
// 関数の本文、コマンド置換・プロセス置換の中を含みます。echo の引数などの語の中の文字列は、起動に数えません。
func parseCalls(src string) ([]shCall, error) {
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(src), "")
	if err != nil {
		return nil, xerrors.Wrapf(errShell, "%v", err)
	}
	var calls []shCall
	syntax.Walk(f, func(n syntax.Node) bool {
		ce, ok := n.(*syntax.CallExpr)
		if !ok || len(ce.Args) == 0 {
			return true
		}
		c := shCall{Line: int(ce.Pos().Line())}
		for _, w := range ce.Args {
			s, lit := wordLiteral(w)
			c.Words = append(c.Words, s)
			c.Literal = append(c.Literal, lit)
			c.Prefix = append(c.Prefix, wordPrefix(w))
			c.Params = append(c.Params, wordParam(w))
		}
		for _, a := range ce.Assigns {
			if c.Assigns == nil {
				c.Assigns = map[string]string{}
				c.AssignPrefix = map[string]string{}
			}
			v, prefix := "", ""
			if a.Value != nil {
				s, lit := wordLiteral(a.Value)
				prefix = wordPrefix(a.Value)
				if !lit {
					s = dynamicValue
				} else {
					prefix = s
				}
				v = s
			}
			c.Assigns[a.Name.Value] = v
			c.AssignPrefix[a.Name.Value] = prefix
		}
		calls = append(calls, c)
		return true
	})
	return calls, nil
}

// dynamicValue は、字面で決まらない代入の値の印です。
const dynamicValue = "\x00dynamic"

// wordLiteral は、語が字面で決まるなら、引用を外した値と true を返します。
func wordLiteral(w *syntax.Word) (string, bool) {
	var b strings.Builder
	for _, p := range w.Parts {
		switch x := p.(type) {
		case *syntax.Lit:
			b.WriteString(x.Value)
		case *syntax.SglQuoted:
			b.WriteString(x.Value)
		case *syntax.DblQuoted:
			for _, q := range x.Parts {
				switch y := q.(type) {
				case *syntax.Lit:
					b.WriteString(y.Value)
				case *syntax.ParamExp:
					if !isPWD(y) {
						return "", false
					}
					b.WriteString("$PWD")
				default:
					return "", false
				}
			}
		case *syntax.ParamExp:
			if !isPWD(x) {
				return "", false
			}
			b.WriteString("$PWD")
		default:
			return "", false
		}
	}
	return b.String(), true
}

// isPWD は、$PWD をそのまま参照する形かを返します。作業ディレクトリからのパス（"$PWD/tmp/bin/<道具>"）は、字面で
// 決まるものとして $PWD の字のまま読む。
func isPWD(pe *syntax.ParamExp) bool {
	return pe.Param != nil && pe.Param.Value == "PWD" && pe.Exp == nil && pe.Repl == nil && pe.Slice == nil &&
		pe.Index == nil && !pe.Length && !pe.Excl
}

// wordPrefix は、語の先頭から、字面で決まる部分を返します。
func wordPrefix(w *syntax.Word) string {
	var b strings.Builder
	for _, p := range w.Parts {
		switch x := p.(type) {
		case *syntax.Lit:
			b.WriteString(x.Value)
		case *syntax.SglQuoted:
			b.WriteString(x.Value)
		case *syntax.DblQuoted:
			for _, q := range x.Parts {
				l, ok := q.(*syntax.Lit)
				if !ok {
					return b.String()
				}
				b.WriteString(l.Value)
			}
		default:
			return b.String()
		}
	}
	return b.String()
}

// wordParam は、語がちょうど $N・$@・"$@"・"$N" のどれかなら、その名前を返します。
func wordParam(w *syntax.Word) string {
	parts := w.Parts
	if len(parts) == 1 {
		if dq, ok := parts[0].(*syntax.DblQuoted); ok {
			parts = dq.Parts
		}
	}
	if len(parts) != 1 {
		return ""
	}
	pe, ok := parts[0].(*syntax.ParamExp)
	if !ok || pe.Param == nil || pe.Exp != nil || pe.Repl != nil || pe.Slice != nil || pe.Index != nil || pe.Length || pe.Excl {
		return ""
	}
	v := pe.Param.Value
	if v == "@" || v == "*" || (len(v) == 1 && v[0] >= '0' && v[0] <= '9') {
		return v
	}
	return ""
}
