package main

import (
	"fmt"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func lex(t *testing.T, src string) hclsyntax.Tokens {
	t.Helper()
	toks, diags := hclsyntax.LexConfig([]byte(src), "x.tf", hcl.InitialPos)
	require.False(t, diags.HasErrors(), diags.Error())
	return toks
}

func Test_lexDecls(t *testing.T) {
	t.Parallel()

	t.Run("トップレベルの一覧の型・terraform の backend と required_providers・要求を、行とともに拾う", func(t *testing.T) {
		t.Parallel()
		src := "terraform {\n  required_providers {\n    aws = {\n      source = \"hashicorp/aws\"\n    }\n  }\n  backend s3 {}\n}\n\n" +
			"data \"aws_ssm_parameter\" \"p\" {\n  name = \"a\"\n}\n\nresource aws_route53_zone z {\n  name = \"b\"\n}\n\nresource \"aws_s3_bucket\" \"b\" {}\n"
		got, err := lexDecls("x.tf", []byte(src))
		require.NoError(t, err)
		assert.Equal(t, []decl{
			{What: "required_providers", Line: 2}, {What: kindProvider, Line: 3}, {What: "backend", Line: 7},
			{What: "data aws_ssm_parameter", Line: 10}, {What: "resource aws_route53_zone", Line: 14},
		}, got)
	})

	t.Run("入れ子の中の同名の block、object の中の鍵、コメントと文字列の中は拾わない", func(t *testing.T) {
		t.Parallel()
		src := "module \"m\" {\n  backend \"s3\" {}\n  resource \"aws_route53_zone\" \"z\" {}\n}\n" +
			"locals {\n  x = {\n    source = \"a\"\n  }\n  y = \"resource \\\"aws_route53_zone\\\" \\\"q\\\" {\"\n}\n" +
			"// resource \"aws_route53_zone\" \"c\" {\n/* backend \"s3\" { */\n"
		got, err := lexDecls("x.tf", []byte(src))
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("行の中の /* */ の後の識別子は行の頭として読まない", func(t *testing.T) {
		t.Parallel()
		got, err := lexDecls("x.tf", []byte("locals {} /* c */ resource \"aws_route53_zone\" \"z\" {}\n"))
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("行のコメントの後の行と、行の頭の /* */ の後の宣言は拾う", func(t *testing.T) {
		t.Parallel()
		src := "locals {} # c\nresource \"aws_route53_zone\" \"a\" {}\n/* c */ resource \"aws_route53_zone\" \"b\" {}\n"
		got, err := lexDecls("x.tf", []byte(src))
		require.NoError(t, err)
		assert.Equal(t, []decl{{What: "resource aws_route53_zone", Line: 2}, {What: "resource aws_route53_zone", Line: 3}}, got)
	})

	t.Run("字句として読めない入力は errRead", func(t *testing.T) {
		t.Parallel()
		_, err := lexDecls("x.tf", []byte("x = \"\xff\"\n"))
		require.ErrorIs(t, err, errRead)
	})
}

func Test_headerLabels(t *testing.T) {
	t.Parallel()

	t.Run("識別子と引用符のラベルの並びと { の添字を返す", func(t *testing.T) {
		t.Parallel()
		toks := lex(t, "resource \"a\" b {\n}\n")
		labels, j, ok := headerLabels(toks, 1)
		require.True(t, ok)
		assert.Equal(t, []string{"a", "b"}, labels)
		assert.Equal(t, hclsyntax.TokenOBrace, toks[j].Type)
	})

	t.Run("ラベルの無い block は空のラベルで通す", func(t *testing.T) {
		t.Parallel()
		labels, _, ok := headerLabels(lex(t, "locals {\n}\n"), 1)
		require.True(t, ok)
		assert.Empty(t, labels)
	})

	t.Run("{ の前に token が尽きれば block の頭ではない", func(t *testing.T) {
		t.Parallel()
		_, _, ok := headerLabels(hclsyntax.Tokens{{Type: hclsyntax.TokenIdent, Bytes: []byte("a")}}, 0)
		assert.False(t, ok)
	})

	t.Run("属性・補間を含む引用符・途中で終わる並びは block の頭ではない", func(t *testing.T) {
		t.Parallel()
		for _, src := range []string{"x = 1\n", "resource \"a${b}\" {\n}\n", "resource \"a\""} {
			_, _, ok := headerLabels(lex(t, src), 1)
			assert.False(t, ok, src)
		}
	})
}

func Test_quotedLabel(t *testing.T) {
	t.Parallel()

	t.Run("閉じの引用符までの字面と次の添字を返す", func(t *testing.T) {
		t.Parallel()
		toks := lex(t, "\"abc\" {\n")
		label, next, ok := quotedLabel(toks, 1)
		require.True(t, ok)
		assert.Equal(t, "abc", label)
		assert.Equal(t, hclsyntax.TokenOBrace, toks[next].Type)
	})

	t.Run("空のラベルは空の字面で通す", func(t *testing.T) {
		t.Parallel()
		label, _, ok := quotedLabel(lex(t, "\"\" {\n"), 1)
		require.True(t, ok)
		assert.Empty(t, label)
	})

	t.Run("閉じの引用符の前に token が尽きれば誤り", func(t *testing.T) {
		t.Parallel()
		_, _, ok := quotedLabel(hclsyntax.Tokens{{Type: hclsyntax.TokenQuotedLit, Bytes: []byte("a")}}, 0)
		assert.False(t, ok)
	})

	t.Run("補間と閉じない引用符は誤り", func(t *testing.T) {
		t.Parallel()
		_, _, ok := quotedLabel(lex(t, "\"a${b}\" {\n"), 1)
		assert.False(t, ok)
		_, _, ok = quotedLabel(lex(t, "\"abc"), 1)
		assert.False(t, ok)
	})
}

func Test_lexedDecl(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		stack  []string
		name   string
		labels []string
		want   string
	}{
		{nil, "resource", []string{"aws_route53_zone", "z"}, "resource aws_route53_zone"},
		{nil, "data", []string{"aws_ssm_parameter", "p"}, "data aws_ssm_parameter"},
		{nil, "data", []string{"aws_route53_zone", "z"}, ""},
		{nil, "resource", []string{"aws_route53_zone"}, ""},
		{[]string{"module"}, "resource", []string{"aws_route53_zone", "z"}, ""},
		{[]string{"terraform"}, "backend", []string{"s3"}, "backend"},
		{[]string{"terraform"}, "required_providers", nil, "required_providers"},
		{nil, "backend", []string{"s3"}, ""},
		{[]string{"terraform", "required_providers"}, "backend", []string{"s3"}, ""},
	} {
		t.Run(fmt.Sprintf("%v %s %v", c.stack, c.name, c.labels), func(t *testing.T) {
			t.Parallel()
			d, ok := lexedDecl(c.stack, c.name, c.labels, 7)
			if c.want == "" {
				assert.False(t, ok)
				return
			}
			require.True(t, ok)
			assert.Equal(t, decl{What: c.want, Line: 7}, d)
		})
	}
}

func Test_unquote(t *testing.T) {
	t.Parallel()

	t.Run("エスケープを戻した字面を返す", func(t *testing.T) {
		t.Parallel()
		got, ok := unquote([]byte(`"\u0061ws_x\t"`))
		require.True(t, ok)
		assert.Equal(t, "aws_x\t", got)
	})

	t.Run("文字列の式でないものは誤り", func(t *testing.T) {
		t.Parallel()
		for _, src := range []string{`"a`, `"${x}"`} {
			_, ok := unquote([]byte(src))
			assert.False(t, ok, src)
		}
	})
}

func Test_skipInlineComments(t *testing.T) {
	t.Parallel()

	t.Run("行の中の /* */ だけを飛ばし、改行を含むコメントでは止まる", func(t *testing.T) {
		t.Parallel()
		toks := lex(t, "a /* b */ /* c */ = 1 # d\n")
		i := skipInlineComments(toks, 1)
		assert.Equal(t, hclsyntax.TokenEqual, toks[i].Type)
		j := skipInlineComments(toks, i+2)
		assert.Equal(t, hclsyntax.TokenComment, toks[j].Type)
		assert.Equal(t, len(toks), skipInlineComments(toks, len(toks)))
	})
}

func Test_lexState_step(t *testing.T) {
	t.Parallel()

	t.Run("改行と行のコメントは行の頭にし、行の中の /* */ は行の頭かどうかを変えない", func(t *testing.T) {
		t.Parallel()
		toks := lex(t, "x\n# c\n/* d */")
		st := lexState{}
		assert.Equal(t, 1, st.step(toks, 1))
		assert.True(t, st.lineStart)
		st.lineStart = false
		st.step(toks, 2)
		assert.True(t, st.lineStart)
		st.step(toks, 3)
		assert.True(t, st.lineStart)
	})

	t.Run("式の括弧は空の名前で階層を足し引きし、行の頭を終える", func(t *testing.T) {
		t.Parallel()
		toks := lex(t, "{}")
		st := lexState{lineStart: true}
		st.step(toks, 0)
		assert.Equal(t, []string{""}, st.stack)
		assert.False(t, st.lineStart)
		st.step(toks, 1)
		assert.Empty(t, st.stack)
		st.step(toks, 1)
		assert.Empty(t, st.stack)
	})

	t.Run("行の頭でない識別子は宣言として読まない", func(t *testing.T) {
		t.Parallel()
		toks := lex(t, "resource \"aws_route53_zone\" \"z\" {\n}\n")
		st := lexState{}
		assert.Equal(t, 0, st.step(toks, 0))
		assert.Empty(t, st.ds)
		assert.Empty(t, st.stack)
	})
}

func Test_lexState_ident(t *testing.T) {
	t.Parallel()

	t.Run("block の頭は宣言を拾い、階層を足して { の添字を返す", func(t *testing.T) {
		t.Parallel()
		toks := lex(t, "resource \"aws_route53_zone\" \"z\" {\n}\n")
		st := lexState{lineStart: true}
		j := st.ident(toks, 0)
		assert.Equal(t, hclsyntax.TokenOBrace, toks[j].Type)
		assert.Equal(t, []decl{{What: "resource aws_route53_zone", Line: 1}}, st.ds)
		assert.Equal(t, []string{"resource"}, st.stack)
		assert.True(t, st.lineStart)
	})

	t.Run("required_providers の中の <名前> = だけを要求として拾う", func(t *testing.T) {
		t.Parallel()
		toks := lex(t, "aws = {}\n")
		st := lexState{stack: []string{"terraform", "required_providers"}, lineStart: true}
		assert.Equal(t, 0, st.ident(toks, 0))
		assert.Equal(t, []decl{{What: kindProvider, Line: 1}}, st.ds)
		assert.False(t, st.lineStart)
		other := lexState{stack: []string{"locals"}, lineStart: true}
		other.ident(toks, 0)
		assert.Empty(t, other.ds)
	})
}
