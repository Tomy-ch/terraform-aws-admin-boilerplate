package main

import (
	"bytes"
	"slices"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
)

// lexDecls は、構文の木を組み立てずに、字句の並びから突き合わせに使う宣言を拾います（ADR-0702 決定15 の別の経路）。
// 行の頭の識別子にラベルが続き `{` で終わるものを block の頭とし、括弧の入れ子で block の階層を追います。拾うのは、
// トップレベルの kinds の resource・data、terraform の中の backend と required_providers、required_providers の中の
// 要求（行の頭の `<名前> =`）。コメント・文字列・ヒアドキュメントは字句が別の種類の token にするので、中の宣言に似た
// 行は拾わず、字下げにもよらない。
func lexDecls(rel string, src []byte) ([]decl, error) {
	toks, diags := hclsyntax.LexConfig(src, rel, hcl.InitialPos)
	if diags.HasErrors() {
		return nil, readErr(rel, diags)
	}
	st := lexState{lineStart: true}
	for i := 0; i < len(toks); i++ {
		i = st.step(toks, i)
	}

	return st.ds, nil
}

// lexState は、字句の走査の途中の状態。ds は拾った宣言、stack は block の階層（式の括弧は空の名前）、lineStart は
// 次の token が行の頭か。
type lexState struct {
	ds        []decl
	stack     []string
	lineStart bool
}

// step は toks[i] を読み、読み終えた最後の token の添字を返します。
func (st *lexState) step(toks hclsyntax.Tokens, i int) int {
	t := toks[i]
	switch t.Type {
	case hclsyntax.TokenNewline:
		st.lineStart = true
		return i
	case hclsyntax.TokenComment:
		// 行のコメントは改行を含む token になる。行の中の /* */ は行の頭かどうかを変えない。
		if bytes.HasSuffix(t.Bytes, []byte("\n")) {
			st.lineStart = true
		}
		return i
	case hclsyntax.TokenOBrace:
		st.stack = append(st.stack, "")
	case hclsyntax.TokenCBrace:
		if len(st.stack) > 0 {
			st.stack = st.stack[:len(st.stack)-1]
		}
	case hclsyntax.TokenIdent:
		if st.lineStart {
			return st.ident(toks, i)
		}
	}
	st.lineStart = false

	return i
}

// ident は、行の頭の識別子 toks[i] を読みます。block の頭なら宣言を拾って階層を1つ深くし、`{` の添字を返します。
// required_providers の中の `<名前> =` なら要求を拾います。
func (st *lexState) ident(toks hclsyntax.Tokens, i int) int {
	t := toks[i]
	name := string(t.Bytes)
	if labels, j, ok := headerLabels(toks, i+1); ok {
		if d, ok := lexedDecl(st.stack, name, labels, t.Range.Start.Line); ok {
			st.ds = append(st.ds, d)
		}
		// 1行の block（`required_providers { aws = {...} }`）の最初の項目も、行の頭と同じに読む。
		st.stack = append(st.stack, name)
		st.lineStart = true
		return j
	}
	if next := skipInlineComments(toks, i+1); next < len(toks) && toks[next].Type == hclsyntax.TokenEqual && slices.Equal(st.stack, []string{"terraform", "required_providers"}) {
		st.ds = append(st.ds, decl{What: kindProvider, Line: t.Range.Start.Line})
	}
	st.lineStart = false

	return i
}

// headerLabels は、toks[i:] が block の頭のラベル（識別子か引用符の文字列）の並びと `{` なら、ラベルと `{` の添字を
// 返します。
func headerLabels(toks hclsyntax.Tokens, i int) ([]string, int, bool) {
	var labels []string
	for i = skipInlineComments(toks, i); i < len(toks); i = skipInlineComments(toks, i) {
		switch toks[i].Type {
		case hclsyntax.TokenOBrace:
			return labels, i, true
		case hclsyntax.TokenIdent:
			labels = append(labels, string(toks[i].Bytes))
			i++
		case hclsyntax.TokenOQuote:
			label, next, ok := quotedLabel(toks, i+1)
			if !ok {
				return nil, 0, false
			}
			labels = append(labels, label)
			i = next
		default:
			return nil, 0, false
		}
	}

	return nil, 0, false
}

// quotedLabel は、toks[i:] が引用符の中の字面と閉じの引用符なら、エスケープを HCL の規則で戻した字面と次の
// 添字を返します。補間を含むものはラベルではない。
func quotedLabel(toks hclsyntax.Tokens, i int) (string, int, bool) {
	raw := []byte{'"'}
	for i < len(toks) {
		switch toks[i].Type {
		case hclsyntax.TokenQuotedLit:
			raw = append(raw, toks[i].Bytes...)
			i++
		case hclsyntax.TokenCQuote:
			label, ok := unquote(append(raw, '"'))
			return label, i + 1, ok
		default:
			return "", 0, false
		}
	}

	return "", 0, false
}

// unquote は、引用符で囲んだ字面 quoted を HCL の文字列の式として評価した値を返します。
func unquote(quoted []byte) (string, bool) {
	e, diags := hclsyntax.ParseExpression(quoted, "label", hcl.InitialPos)
	if diags.HasErrors() {
		return "", false
	}
	v, diags := e.Value(nil)
	if diags.HasErrors() || !v.IsKnown() || v.IsNull() || v.Type() != cty.String {
		return "", false
	}

	return v.AsString(), true
}

// skipInlineComments は、toks[i:] の先頭の `/* */` のコメント（中に改行を含むものも）を飛ばした添字を返します。
// 宣言の名前とラベルと `{`・`=` の間に置ける。行のコメント（`#`・`//`）は行を終えるので飛ばさない。
func skipInlineComments(toks hclsyntax.Tokens, i int) int {
	for i < len(toks) && toks[i].Type == hclsyntax.TokenComment && bytes.HasPrefix(toks[i].Bytes, []byte("/*")) {
		i++
	}

	return i
}

// lexedDecl は、階層 stack の中の block の頭 name labels が、突き合わせに使う宣言なら、それを返します。
func lexedDecl(stack []string, name string, labels []string, line int) (decl, bool) {
	switch {
	case len(stack) == 0 && (name == "resource" || name == "data") && len(labels) == 2:
		for _, k := range kinds {
			if k.Block == name && k.Type == labels[0] {
				return decl{What: name + " " + labels[0], Line: line}, true
			}
		}
	case slices.Equal(stack, []string{"terraform"}) && (name == "backend" || name == "required_providers"):
		return decl{What: name, Line: line}, true
	}

	return decl{}, false
}
