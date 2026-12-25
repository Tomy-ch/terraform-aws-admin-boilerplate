package tflock

import (
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/zclconf/go-cty/cty"
)

func blockOf(t *testing.T, src string) *hclsyntax.Block {
	t.Helper()
	file, diags := hclsyntax.ParseConfig([]byte(src), "x", hcl.InitialPos)
	require.False(t, diags.HasErrors(), diags.Error())
	body, ok := file.Body.(*hclsyntax.Body)
	require.True(t, ok)
	require.Len(t, body.Blocks, 1)

	return body.Blocks[0]
}

func Test_providerOf(t *testing.T) {
	t.Parallel()

	t.Run("version と hashes を読み、constraints は読み捨てる", func(t *testing.T) {
		t.Parallel()
		got, err := providerOf(blockOf(t, "provider \"p\" {\n  version = \"1.0.0\"\n  constraints = \"1.0.0\"\n  hashes = [\"zh:1\"]\n}\n"), "x")
		require.NoError(t, err)
		assert.Equal(t, Provider{Addr: "p", Version: "1.0.0", Hashes: []string{"zh:1"}}, got)
	})

	for name, src := range map[string]string{
		"見出しが2つ":       "provider \"p\" \"q\" {\n  version = \"1.0.0\"\n  hashes = [\"zh:1\"]\n}\n",
		"見出しが無い":       "provider {\n  version = \"1.0.0\"\n  hashes = [\"zh:1\"]\n}\n",
		"provider でない": "module \"p\" {\n  version = \"1.0.0\"\n  hashes = [\"zh:1\"]\n}\n",
		"評価できない式":      "provider \"p\" {\n  version = var.x\n  hashes = [\"zh:1\"]\n}\n",
		"hashes が文字列":  "provider \"p\" {\n  version = \"1.0.0\"\n  hashes = \"zh:1\"\n}\n",
	} {
		t.Run(name+"はエラー", func(t *testing.T) {
			t.Parallel()
			_, err := providerOf(blockOf(t, src), "x")
			require.ErrorIs(t, err, ErrInvalidLock)
		})
	}
}

func Test_stringList(t *testing.T) {
	t.Parallel()

	t.Run("文字列の並びを返す", func(t *testing.T) {
		t.Parallel()
		got, err := stringList(cty.TupleVal([]cty.Value{cty.StringVal("a"), cty.StringVal("b")}))
		require.NoError(t, err)
		assert.Equal(t, []string{"a", "b"}, got)
	})

	t.Run("並びでなければエラー", func(t *testing.T) {
		t.Parallel()
		_, err := stringList(cty.StringVal("a"))
		require.Error(t, err)
	})

	t.Run("文字列でない要素があればエラー", func(t *testing.T) {
		t.Parallel()
		_, err := stringList(cty.TupleVal([]cty.Value{cty.StringVal("a"), cty.NumberIntVal(1)}))
		require.Error(t, err)
	})
}

func Test_hashCounts(t *testing.T) {
	t.Parallel()

	a, b := "h1:"+strings.Repeat("a", 43)+"=", "h1:"+strings.Repeat("b", 43)+"="
	z := "zh:" + strings.Repeat("0", 64)
	h1, zh, bad := hashCounts([]string{a, a, b, z, z, "x:1", "x:1"})
	assert.Equal(t, 2, h1, "重複は数えない")
	assert.Equal(t, 1, zh)
	assert.Equal(t, []string{"x:1"}, bad, "形の違うものは重複を除いて返す")
}

func Test_sortedKeys(t *testing.T) {
	t.Parallel()

	assert.Equal(t, []string{"a", "b", "c"}, sortedKeys(map[string]int{"c": 1, "a": 2, "b": 3}))
}

func Test_declParser_line(t *testing.T) {
	t.Parallel()

	t.Run("節の見出しと key の行を読む", func(t *testing.T) {
		t.Parallel()
		p := declParser{seen: map[string]bool{}}
		require.NoError(t, p.line(`[aws]`, "1"))
		require.NoError(t, p.line(`source = "hashicorp/aws"`, "2"))
		require.NoError(t, p.line(`version = "6.0.0"`, "3"))
		assert.Equal(t, []Decl{{Name: "aws", Source: "hashicorp/aws", Version: "6.0.0"}}, p.decls)
	})

	t.Run("最初の節より前の key の行は ErrInvalidDecl", func(t *testing.T) {
		t.Parallel()
		p := declParser{seen: map[string]bool{}}
		require.ErrorIs(t, p.line(`source = "hashicorp/aws"`, "1"), ErrInvalidDecl)
	})

	t.Run("節の見出しでも key の行でもない行は ErrInvalidDecl", func(t *testing.T) {
		t.Parallel()
		p := declParser{seen: map[string]bool{}}
		require.NoError(t, p.line(`[aws]`, "1"))
		require.ErrorIs(t, p.line(`source = hashicorp/aws`, "2"), ErrInvalidDecl)
	})
}

func Test_declParser_section(t *testing.T) {
	t.Parallel()

	t.Run("節を開き、節の中で見た key を新しくする", func(t *testing.T) {
		t.Parallel()
		p := declParser{seen: map[string]bool{}, fields: map[string]bool{"source": true}}
		require.NoError(t, p.section("aws", "1"))
		assert.Equal(t, []Decl{{Name: "aws"}}, p.decls)
		assert.Empty(t, p.fields)
	})

	t.Run("同じ名前の2つ目の節は ErrInvalidDecl", func(t *testing.T) {
		t.Parallel()
		p := declParser{seen: map[string]bool{}}
		require.NoError(t, p.section("aws", "1"))
		require.ErrorIs(t, p.section("aws", "2"), ErrInvalidDecl)
	})
}

func Test_declParser_field(t *testing.T) {
	t.Parallel()

	open := func(t *testing.T) *declParser {
		t.Helper()
		p := &declParser{seen: map[string]bool{}}
		require.NoError(t, p.section("aws", "1"))
		return p
	}

	t.Run("source と version を読んでいる節に書く", func(t *testing.T) {
		t.Parallel()
		p := open(t)
		require.NoError(t, p.field("source", "hashicorp/aws", "2"))
		require.NoError(t, p.field("version", "6.0.0", "3"))
		assert.Equal(t, Decl{Name: "aws", Source: "hashicorp/aws", Version: "6.0.0"}, p.decls[0])
	})

	for name, kv := range map[string][2]string{
		"<namespace>/<type> でない source": {"source", "aws"},
		"完全一致でない version":               {"version", "~> 6.0"},
		"知らない key":                      {"alias", "x"},
	} {
		t.Run(name+"は ErrInvalidDecl", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, open(t).field(kv[0], kv[1], "2"), ErrInvalidDecl)
		})
	}

	t.Run("節の中の key の重複は ErrInvalidDecl", func(t *testing.T) {
		t.Parallel()
		p := open(t)
		require.NoError(t, p.field("source", "hashicorp/aws", "2"))
		require.ErrorIs(t, p.field("source", "hashicorp/aws", "3"), ErrInvalidDecl)
	})
}

func Test_checkDecls(t *testing.T) {
	t.Parallel()

	t.Run("source と version の揃った、source の重ならない宣言は誤りを返さない", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, checkDecls([]Decl{{Name: "aws", Source: "hashicorp/aws", Version: "6.0.0"}, {Name: "tls", Source: "hashicorp/tls", Version: "4.0.0"}}))
	})

	t.Run("version の無い宣言は ErrInvalidDecl", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, checkDecls([]Decl{{Name: "aws", Source: "hashicorp/aws"}}), ErrInvalidDecl)
	})

	t.Run("source の重複は ErrInvalidDecl", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, checkDecls([]Decl{{Name: "a", Source: "hashicorp/aws", Version: "6.0.0"}, {Name: "b", Source: "hashicorp/aws", Version: "6.0.0"}}), ErrInvalidDecl)
	})
}
