package checksdecl

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// partsDecl は、部分を持つ検査 bundle と、部分を持たない検査 solo の宣言。bundle の paths は部分の paths の和。
const partsDecl = `{"checks": [
	{"name": "solo", "workflow": "solo.yaml", "paths": ["s/**"], "scope": "tree", "required": true},
	{"name": "bundle", "workflow": "bundle.yaml", "paths": ["a/**", "b/**", "shared"], "scope": "tree", "required": true, "parts": [
		{"name": "pa", "paths": ["a/**", "shared"]},
		{"name": "pb", "paths": ["b/**", "shared"]}
	]}
]}`

func TestParse_parts(t *testing.T) {
	t.Parallel()

	t.Run("部分を宣言の順に読む", func(t *testing.T) {
		t.Parallel()
		d, err := Parse([]byte(partsDecl))
		require.NoError(t, err)
		assert.Equal(t, []Part{{Name: "pa", Paths: []string{"a/**", "shared"}}, {Name: "pb", Paths: []string{"b/**", "shared"}}}, d.Checks[1].Parts)
	})

	t.Run("検査の paths は和と順が違っても集合が同じなら通す", func(t *testing.T) {
		t.Parallel()
		_, err := Parse([]byte(strings.Replace(partsDecl, `"paths": ["a/**", "b/**", "shared"]`, `"paths": ["shared", "b/**", "a/**"]`, 1)))
		require.NoError(t, err)
	})

	t.Run("常に走る部分があれば検査の paths は空", func(t *testing.T) {
		t.Parallel()
		src := strings.Replace(partsDecl, `{"name": "pb", "paths": ["b/**", "shared"]}`, `{"name": "pb", "paths": []}`, 1)
		_, err := Parse([]byte(src))
		require.ErrorIs(t, err, ErrDecl, "空の部分があるのに和を書いた")
		_, err = Parse([]byte(strings.Replace(src, `"paths": ["a/**", "b/**", "shared"]`, `"paths": []`, 1)))
		require.NoError(t, err)
	})

	for name, edit := range map[string][3]string{
		"検査の paths が和より狭い":     {`"paths": ["a/**", "b/**", "shared"]`, `"paths": ["a/**", "shared"]`, "部分の paths の和"},
		"検査の paths が和より広い":     {`"paths": ["a/**", "b/**", "shared"]`, `"paths": ["a/**", "b/**", "shared", "c"]`, "部分の paths の和"},
		"部分の name が規則に合わない":    {`{"name": "pa",`, `{"name": "PA",`, "部分の name"},
		"部分の paths が無い":        {`{"name": "pa", "paths": ["a/**", "shared"]}`, `{"name": "pa"}`, "部分 pa の paths がありません"},
		"部分の path を解釈できない":     {`{"name": "pa", "paths": ["a/**", "shared"]}`, `{"name": "pa", "paths": ["!a"]}`, "部分 pa:"},
		"部分の名前が検査の名前と重なる":      {`{"name": "pa",`, `{"name": "solo",`, "重なっています"},
		"部分の名前が束の検査の名前と重なる":    {`{"name": "pa",`, `{"name": "bundle",`, "重なっています"},
		"部分の名前が他の部分と重なる":       {`{"name": "pb",`, `{"name": "pa",`, "重なっています"},
		"部分の未知のキー":             {`{"name": "pa",`, `{"x": 1, "name": "pa",`, `キー "x"`},
		"部分に検査のキー":             {`{"name": "pa",`, `{"scope": "tree", "name": "pa",`, "unknown field"},
		"plan_env を持つ検査に部分を置く": {`"required": true, "parts"`, `"required": true, "plan_env": "dev", "contexts": ["x"], "parts"`, "plan_env を持たない検査にだけ"},
	} {
		t.Run(name+"なら ErrDecl", func(t *testing.T) {
			t.Parallel()
			src := strings.Replace(partsDecl, edit[0], edit[1], 1)
			require.NotEqual(t, partsDecl, src)
			_, err := Parse([]byte(src))
			require.ErrorIs(t, err, ErrDecl)
			assert.Contains(t, err.Error(), edit[2])
		})
	}

	t.Run("parts が空の配列なら ErrDecl", func(t *testing.T) {
		t.Parallel()
		_, err := Parse([]byte(`{"checks": [{"name": "a", "workflow": "a.yaml", "paths": [], "scope": "tree", "required": true, "parts": []}]}`))
		require.ErrorIs(t, err, ErrDecl)
		assert.Contains(t, err.Error(), "1つ以上")
	})

	t.Run("別の束の部分と名前が重なれば落とす", func(t *testing.T) {
		t.Parallel()
		src := `{"checks": [
			{"name": "b1", "workflow": "b1.yaml", "paths": ["a/**"], "scope": "tree", "required": true, "parts": [{"name": "dup", "paths": ["a/**"]}]},
			{"name": "b2", "workflow": "b2.yaml", "paths": ["b/**"], "scope": "tree", "required": true, "parts": [{"name": "dup", "paths": ["b/**"]}]}
		]}`
		_, err := Parse([]byte(src))
		require.ErrorIs(t, err, ErrDecl)
		assert.Contains(t, err.Error(), "検査 b2 の部分 dup: 名前が検査か他の部分と重なっています")
	})

	t.Run("部分の glob の誤りは、和の不一致より先に部分を名指す", func(t *testing.T) {
		t.Parallel()
		src := strings.Replace(partsDecl, `"paths": ["a/**", "b/**", "shared"]`, `"paths": ["!a", "b/**", "shared"]`, 1)
		_, err := Parse([]byte(strings.Replace(src, `{"name": "pa", "paths": ["a/**", "shared"]}`, `{"name": "pa", "paths": ["!a", "shared"]}`, 1)))
		require.ErrorIs(t, err, ErrDecl)
		assert.NotContains(t, err.Error(), "部分 pa:", "検査の paths の glob が先に落ちる")
		_, err = Parse([]byte(strings.Replace(partsDecl, `{"name": "pa", "paths": ["a/**", "shared"]}`, `{"name": "pa", "paths": ["a/**", "shared", "!x"]}`, 1)))
		require.ErrorIs(t, err, ErrDecl)
		assert.Contains(t, err.Error(), "部分 pa:")
		assert.NotContains(t, err.Error(), "部分の paths の和")
	})

	t.Run("部分の名前が後ろの検査の名前と重なっても落とす", func(t *testing.T) {
		t.Parallel()
		src := `{"checks": [
			{"name": "bundle", "workflow": "bundle.yaml", "paths": ["a/**"], "scope": "tree", "required": true, "parts": [{"name": "later", "paths": ["a/**"]}]},
			{"name": "later", "workflow": "later.yaml", "paths": [], "scope": "tree", "required": true}
		]}`
		_, err := Parse([]byte(src))
		require.ErrorIs(t, err, ErrDecl)
	})
}

func TestUnionPaths(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []string{"a", "s", "b"}, UnionPaths([]Part{{Paths: []string{"a", "s"}}, {Paths: []string{"b", "s"}}}))
	assert.Equal(t, []string{}, UnionPaths([]Part{{Paths: []string{"a"}}, {Paths: []string{}}}), "空の部分は和を空にする")
}

func TestDecl_SelectParts(t *testing.T) {
	t.Parallel()
	d, err := Parse([]byte(strings.Replace(strings.Replace(partsDecl,
		`{"name": "pb", "paths": ["b/**", "shared"]}`, `{"name": "pb", "paths": ["b/**", "shared"]}, {"name": "pc", "paths": []}`, 1),
		`"paths": ["a/**", "b/**", "shared"]`, `"paths": []`, 1)))
	require.NoError(t, err)

	for name, tc := range map[string]struct {
		files  []string
		checks []string
		want   []string
	}{
		"入力に当たる部分と常に走る部分を宣言の順に返す": {[]string{"b/x"}, []string{"bundle"}, []string{"bundle:pb", "bundle:pc"}},
		"共有の入力は両方の部分を選ぶ":          {[]string{"shared"}, []string{"bundle", "solo"}, []string{"bundle:pa", "bundle:pb", "bundle:pc"}},
		"変更が0件でも常に走る部分は選ぶ":        {nil, []string{"bundle"}, []string{"bundle:pc"}},
		"走らない検査の部分は選ばない":          {[]string{"a/x"}, []string{"solo"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, d.SelectParts(tc.files, tc.checks))
		})
	}
}

func TestDecl_Unit(t *testing.T) {
	t.Parallel()
	d, err := Parse([]byte(partsDecl))
	require.NoError(t, err)

	paths, wf, ok := d.Unit("pb")
	require.True(t, ok)
	assert.Equal(t, []string{"b/**", "shared"}, paths)
	assert.Equal(t, "bundle.yaml", wf, "部分は束の workflow で走る")

	paths, wf, ok = d.Unit("solo")
	require.True(t, ok)
	assert.Equal(t, []string{"s/**"}, paths)
	assert.Equal(t, "solo.yaml", wf)

	_, _, ok = d.Unit("none")
	assert.False(t, ok)
}

func TestUncovered_part(t *testing.T) {
	t.Parallel()
	d, err := Parse([]byte(partsDecl))
	require.NoError(t, err)

	got, err := Uncovered(d, "pa", PathInputs("a/x", "b/x"))
	require.NoError(t, err)
	assert.Equal(t, PathInputs("b/x"), got, "部分の paths で覆いを見る。束の paths の和では見ない")
}

func TestDecl_Units(t *testing.T) {
	t.Parallel()
	d, err := Parse([]byte(partsDecl))
	require.NoError(t, err)
	assert.Equal(t, []Part{{Name: "solo", Paths: []string{"s/**"}}, {Name: "pa", Paths: []string{"a/**", "shared"}}, {Name: "pb", Paths: []string{"b/**", "shared"}}}, d.Units())
}

func Test_alwaysRunFindings_parts(t *testing.T) {
	t.Parallel()
	d, err := Parse([]byte(strings.Replace(strings.Replace(partsDecl,
		`{"name": "pb", "paths": ["b/**", "shared"]}`, `{"name": "pb", "paths": []}`, 1),
		`"paths": ["a/**", "b/**", "shared"]`, `"paths": []`, 1)))
	require.NoError(t, err)

	assert.Empty(t, alwaysRunFindings(d, []AlwaysRunCheck{{Name: "pb", Reason: "r"}}), "空の paths の部分が理由を持てば、束の空の paths は問わない")
	assert.Equal(t, []string{"検査 pb の paths が空です。読む入力を paths に書くか、常に走らせる理由を checksdecl.AlwaysRun に書いてください"},
		alwaysRunFindings(d, nil))
	assert.Equal(t, []string{"検査 pa は常に走らせる検査です（r）。paths を空にしてください"},
		alwaysRunFindings(d, []AlwaysRunCheck{{Name: "pa", Reason: "r"}, {Name: "pb", Reason: "r"}}))
}

func TestSelection(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "needs.select.outputs.run == '' || contains(fromJSON(needs.select.outputs.run), 'b')", Selection("b"), "選びが空なら真")
}

func TestPartSelection(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "(needs.select.outputs.run == '' || contains(fromJSON(needs.select.outputs.run), 'b:p'))", PartSelection("b", "p"))
}

func Test_validParts(t *testing.T) {
	t.Parallel()
	at := func(string, ...any) error { return ErrDecl }
	assert.NoError(t, validParts(Check{Paths: []string{"a"}}, at), "部分を持たない検査は見ない")
	assert.NoError(t, validParts(Check{Paths: []string{"a"}, Parts: []Part{{Name: "p", Paths: []string{"a"}}}}, at))
	assert.ErrorIs(t, validParts(Check{Paths: []string{}, Parts: []Part{{Name: "p", Paths: []string{"a"}}}}, at), ErrDecl)
}

func Test_sameSet(t *testing.T) {
	t.Parallel()
	assert.True(t, sameSet([]string{"a", "b"}, []string{"b", "a", "a"}))
	assert.True(t, sameSet(nil, []string{}))
	assert.False(t, sameSet([]string{"a"}, []string{"a", "b"}))
	assert.False(t, sameSet([]string{"a", "c"}, []string{"a", "b"}))
}

func TestPartRef(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "b:p", PartRef("b", "p"))
}

func Test_uniquePartNames(t *testing.T) {
	t.Parallel()
	d := Decl{Checks: []Check{{Name: "b", Parts: []Part{{Name: "p"}, {Name: "q"}}}}}
	seen := map[string]bool{"b": true}
	require.NoError(t, uniquePartNames(d, seen))
	assert.True(t, seen["p"] && seen["q"], "部分の名前を足す")
	require.ErrorIs(t, uniquePartNames(d, map[string]bool{"q": true}), ErrDecl)
}
