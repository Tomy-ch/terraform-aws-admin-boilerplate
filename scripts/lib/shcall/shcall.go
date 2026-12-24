// Package shcall は、shell のコマンド列を mvdan.cc/sh の構文木として読み、コマンドの位置の起動を語の並びとして返す。
// 語ごとに、引用を外した値と、字面で決まるか（変数・コマンド置換・算術を含まないか）を持つ。
package shcall

import (
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// ErrShell は、shell として読めないこと。
var ErrShell = xerrors.New("shell を読めません")

// DynamicValue は、字面で決まらない代入の値の印です。
const DynamicValue = "\x00dynamic"

// Call は、shell のコマンドの位置の1つの起動です。Words は引数を含む語の並びで、Literal[i] は Words[i] が字面で決まる
// かを表します。Assigns は起動の前置きの代入です。Line は src の中の行（1始まり）、Start と End は最初の語の始まりと
// 最後の語の終わりの src の中の位置（バイト）、Nodes は語の構文木です。
type Call struct {
	Words   []string
	Literal []bool
	// Prefix[i] は、Words[i] の先頭の、字面で決まる部分です（Literal[i] なら Words[i] と同じ）。
	Prefix []string
	// Params[i] は、Words[i] がちょうど1つの位置引数か特殊な引数（$0・$1・"$@" など）なら、その名前です。
	Params  []string
	Nodes   []*syntax.Word
	Assigns map[string]string
	// AssignPrefix は、Assigns の値の先頭の、字面で決まる部分です（PATH="/x/tmp/bin:$PATH" の /x/tmp/bin:）。
	AssignPrefix map[string]string
	Line         int
	Start        int
	End          int
}

// Parse は、src を lang の shell として読み、コマンドの位置の起動をすべて返します。パイプの両辺、&&・||・; の後、case の枝、
// 関数の本文、コマンド置換・プロセス置換の中を含みます。echo の引数などの語の中の文字列は、起動に数えません。読めなければ
// ErrShell。
func Parse(src string, lang syntax.LangVariant) ([]Call, error) {
	f, err := syntax.NewParser(syntax.Variant(lang)).Parse(strings.NewReader(src), "")
	if err != nil {
		return nil, xerrors.Wrapf(ErrShell, "%v", err)
	}
	var calls []Call
	syntax.Walk(f, func(n syntax.Node) bool {
		if ce, ok := n.(*syntax.CallExpr); ok && len(ce.Args) > 0 {
			calls = append(calls, newCall(ce))
		}
		return true
	})
	return calls, nil
}

// newCall は、語を持つ起動 ce を Call にします。
func newCall(ce *syntax.CallExpr) Call {
	c := Call{Line: int(ce.Pos().Line()), Start: int(ce.Args[0].Pos().Offset()), End: int(ce.Args[len(ce.Args)-1].End().Offset())}
	for _, w := range ce.Args {
		s, lit := WordLiteral(w)
		c.Words = append(c.Words, s)
		c.Literal = append(c.Literal, lit)
		c.Prefix = append(c.Prefix, WordPrefix(w))
		c.Params = append(c.Params, WordParam(w))
		c.Nodes = append(c.Nodes, w)
	}
	if len(ce.Assigns) > 0 {
		c.Assigns = map[string]string{}
		c.AssignPrefix = map[string]string{}
	}
	for _, a := range ce.Assigns {
		c.Assigns[a.Name.Value], c.AssignPrefix[a.Name.Value] = assignValue(a)
	}
	return c
}

// assignValue は、前置きの代入 a の値と、その先頭の字面で決まる部分を返します。値が字面で決まらないか、外の値に依る
// （VAR+=値）なら、値は DynamicValue。
func assignValue(a *syntax.Assign) (string, string) {
	if a.Append {
		return DynamicValue, ""
	}
	if a.Value == nil {
		return "", ""
	}
	s, lit := WordLiteral(a.Value)
	if !lit {
		return DynamicValue, WordPrefix(a.Value)
	}
	return s, s
}

// WordLiteral は、語が字面で決まるなら、引用を外した値と true を返します。$PWD の参照は `$PWD` の字のまま読む。
func WordLiteral(w *syntax.Word) (string, bool) {
	return ExpandPWD(w, "$PWD")
}

// ExpandPWD は、WordLiteral と同じく語を読み、$PWD の参照（一重引用の中の字は除く）を pwd に置き換えた値を返します。
func ExpandPWD(w *syntax.Word, pwd string) (string, bool) {
	var b strings.Builder
	for _, p := range w.Parts {
		if !expandPart(&b, p, pwd) {
			return "", false
		}
	}
	return b.String(), true
}

// expandPart は、語の部分 p を b へ書きます。字の部分と、引用の中の字と $PWD の参照（pwd に置き換える）だけを書け、
// ほかの部分を含めば false。
func expandPart(b *strings.Builder, p syntax.WordPart, pwd string) bool {
	switch x := p.(type) {
	case *syntax.Lit:
		b.WriteString(x.Value)
	case *syntax.SglQuoted:
		b.WriteString(x.Value)
	case *syntax.DblQuoted:
		for _, q := range x.Parts {
			if !expandQuotedPart(b, q, pwd) {
				return false
			}
		}
	case *syntax.ParamExp:
		if !isPWD(x) {
			return false
		}
		b.WriteString(pwd)
	default:
		return false
	}
	return true
}

// expandQuotedPart は、二重引用の中の部分 q を b へ書きます。字と $PWD の参照だけを書け、ほかの部分を含めば false。
func expandQuotedPart(b *strings.Builder, q syntax.WordPart, pwd string) bool {
	switch q.(type) {
	case *syntax.Lit, *syntax.ParamExp:
		return expandPart(b, q, pwd)
	default:
		return false
	}
}

// isPWD は、$PWD をそのまま参照する形かを返します。作業ディレクトリからのパス（"$PWD/tmp/bin/<道具>"）は、字面で
// 決まるものとして $PWD の字のまま読む。
func isPWD(pe *syntax.ParamExp) bool {
	return pe.Param != nil && pe.Param.Value == "PWD" && pe.Exp == nil && pe.Repl == nil && pe.Slice == nil &&
		pe.Index == nil && !pe.Length && !pe.Excl
}

// WordPrefix は、語の先頭から、字面で決まる部分を返します。
func WordPrefix(w *syntax.Word) string {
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

// WordParam は、語がちょうど $N・$@・"$@"・"$N" のどれかなら、その名前を返します。
func WordParam(w *syntax.Word) string {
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

// SingleField は、語が展開の後も1つの語に留まることが構文から決まるかを返します。引用の外の展開（変数・コマンド置換・
// 算術）と、二重引用の中の全要素の展開は false。
func SingleField(w *syntax.Word) bool {
	for _, p := range w.Parts {
		switch x := p.(type) {
		case *syntax.Lit, *syntax.SglQuoted:
		case *syntax.DblQuoted:
			for _, q := range x.Parts {
				if pe, ok := q.(*syntax.ParamExp); ok && allElements(pe) {
					return false
				}
			}
		default:
			return false
		}
	}

	return true
}

// allElements は、展開が位置引数か配列の全要素（`$@`・`$*`・`${a[@]}`・`${a[*]}`・`${!p@}`）かを返します。二重引用の中でも
// 語に分かれうるものと、つないだ1語になるものがあるが、どちらも1語とは数えない。
func allElements(pe *syntax.ParamExp) bool {
	if pe.Param != nil && (pe.Param.Value == "@" || pe.Param.Value == "*") {
		return true
	}
	if pe.Names != 0 {
		return true
	}
	if pe.Index != nil {
		if w, ok := pe.Index.(*syntax.Word); ok {
			if v, lit := WordLiteral(w); lit && (v == "@" || v == "*") {
				return true
			}
		}
	}

	return false
}
