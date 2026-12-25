package main

import (
	"go/ast"
	"go/token"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func compositeLit(t *testing.T, src string) *ast.CompositeLit {
	t.Helper()
	lit, ok := parseExpr(t, src).(*ast.CompositeLit)
	require.True(t, ok, "fixture の式が合成リテラルでない")

	return lit
}

func Test_partitionsOf(t *testing.T) {
	t.Parallel()

	consts := map[string]string{"AwsPartitionID": "aws", "UsEast1RegionID": "us-east-1"}

	t.Run("partition ごとの region の集合を返す", func(t *testing.T) {
		t.Parallel()
		got, err := partitionsOf(compositeLit(t, `map[string]P{AwsPartitionID: {regions: map[string]R{UsEast1RegionID: {}, "eu-west-1": {}}}, "aws-x": {regions: map[string]R{}}}`), consts)
		require.NoError(t, err)
		assert.Equal(t, partitionSet{"aws": {"eu-west-1", "us-east-1"}, "aws-x": {}}, got)
	})

	cases := map[string]struct {
		src  string
		want error
	}{
		"要素がキーと値の組でない":    {src: `[]P{{}}`, want: errEndpointsShape},
		"キーの const が無い":   {src: `map[string]P{AwsCnPartitionID: {regions: map[string]R{}}}`, want: errEndpointsShape},
		"partition が2度ある": {src: `map[string]P{AwsPartitionID: {regions: map[string]R{}}, "aws": {regions: map[string]R{}}}`, want: errEndpointsShape},
		"regions が無い":     {src: `map[string]P{AwsPartitionID: {}}`, want: errEndpointsShape},
		"要素が無い":           {src: `map[string]P{}`, want: errNoPartitions},
	}
	for name, tc := range cases {
		t.Run(name+"なら失敗する", func(t *testing.T) {
			t.Parallel()
			_, err := partitionsOf(compositeLit(t, tc.src), consts)
			require.ErrorIs(t, err, tc.want)
		})
	}
}

func Test_checkConsts(t *testing.T) {
	t.Parallel()

	set := partitionSet{"aws": {"us-east-1"}, "aws-cn": {"cn-north-1"}}

	t.Run("partition と region の ID が const と一致すれば通る", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, checkConsts(set, []string{"aws", "aws-cn"}, []string{"cn-north-1", "us-east-1"}))
	})

	cases := map[string]struct{ partitions, regions []string }{
		"partition の const が足りない": {[]string{"aws"}, []string{"cn-north-1", "us-east-1"}},
		"region の const が多い":      {[]string{"aws", "aws-cn"}, []string{"cn-north-1", "eu-west-1", "us-east-1"}},
		"region の値が違う":            {[]string{"aws", "aws-cn"}, []string{"cn-south-9", "us-east-1"}},
	}
	for name, tc := range cases {
		t.Run(name+"なら一致しない", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, checkConsts(set, tc.partitions, tc.regions), errConstMismatch)
		})
	}
}

func Test_specNames(t *testing.T) {
	t.Parallel()

	t.Run("指定した種類の宣言の名前だけを、ソースの順に返す", func(t *testing.T) {
		t.Parallel()
		f := parseGo(t, "package p\n\nconst A, B = 1, 2\n\nvar V = 1\n\ntype T int\n\nconst (\n\tC = 3\n)\n\nfunc F() {}\n")
		var got []string
		for _, n := range specNames(f, token.CONST) {
			got = append(got, n.name())
		}
		assert.Equal(t, []string{"A", "B", "C"}, got)
		names := specNames(f, token.VAR)
		require.Len(t, names, 1)
		assert.Equal(t, "V", names[0].name())
	})

	t.Run("宣言が無ければ空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, specNames(parseGo(t, "package p\n"), token.CONST))
	})
}

func Test_specName_name(t *testing.T) {
	t.Parallel()

	t.Run("index 番目の名前を返す", func(t *testing.T) {
		t.Parallel()
		vs := &ast.ValueSpec{Names: []*ast.Ident{ast.NewIdent("A"), ast.NewIdent("B")}}
		assert.Equal(t, "B", specName{spec: vs, index: 1}.name())
	})
}

func Test_constValue(t *testing.T) {
	t.Parallel()

	last := func(t *testing.T, src string) specName {
		t.Helper()
		names := specNames(parseGo(t, "package p\n\n"+src+"\n"), token.CONST)
		require.NotEmpty(t, names)

		return names[len(names)-1]
	}

	t.Run("文字列のリテラルの値を返す", func(t *testing.T) {
		t.Parallel()
		got, err := constValue(last(t, `const AwsPartitionID, UsEast1RegionID = "aws", "us-east-1"`))
		require.NoError(t, err)
		assert.Equal(t, "us-east-1", got)
	})

	for name, src := range map[string]string{
		"値が無い":        "const (\n\tAPartitionID = \"a\"\n\tBPartitionID\n)",
		"値が名前と揃っていない": `const APartitionID, BPartitionID = "a"`,
		"文字列のリテラルでない": `const APartitionID = 1`,
	} {
		t.Run(name+"なら失敗する", func(t *testing.T) {
			t.Parallel()
			_, err := constValue(last(t, src))
			require.ErrorIs(t, err, errEndpointsShape)
		})
	}
}

func Test_regionsLiteral(t *testing.T) {
	t.Parallel()

	t.Run("regions の欄の合成リテラルを返し、ほかの欄とキーと値の組でない要素は読まない", func(t *testing.T) {
		t.Parallel()
		got, err := regionsLiteral(parseExpr(t, `P{id: "aws", regions: map[string]R{"us-east-1": {}}}`))
		require.NoError(t, err)
		assert.Len(t, got.Elts, 1)

		got, err = regionsLiteral(parseExpr(t, `P{"x", regions: R{}}`))
		require.NoError(t, err)
		assert.Empty(t, got.Elts)
	})

	for name, src := range map[string]string{
		"値が合成リテラルでない":        `f()`,
		"regions が無い":        `P{id: "aws"}`,
		"regions が2度ある":      `P{regions: R{}, regions: R{}}`,
		"regions が合成リテラルでない": `P{regions: f()}`,
	} {
		t.Run(name+"なら失敗する", func(t *testing.T) {
			t.Parallel()
			_, err := regionsLiteral(parseExpr(t, src))
			require.ErrorIs(t, err, errEndpointsShape)
		})
	}
}
