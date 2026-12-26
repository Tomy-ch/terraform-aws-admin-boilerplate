package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_locateRegion(t *testing.T) {
	t.Parallel()

	t.Run("include の配列の範囲と字下げを返す", func(t *testing.T) {
		t.Parallel()
		span, err := locateRegion([]byte(staleRelease), includePath)
		require.NoError(t, err)
		assert.Equal(t, "[\n        \"refs/heads/old\"\n      ]", staleRelease[span.start:span.end])
		assert.Equal(t, "      ", span.indent)
	})

	t.Run("配列の要素の下に在る required の一覧の範囲と字下げを返す", func(t *testing.T) {
		t.Parallel()
		span, err := locateRegion([]byte(releaseFixture), contextsPath)
		require.NoError(t, err)
		got := releaseFixture[span.start:span.end]
		assert.True(t, strings.HasPrefix(got, "[\n          {") && strings.HasSuffix(got, "}\n        ]"), got)
		assert.Equal(t, "        ", span.indent)
	})

	t.Run("空の配列と、要素が文字列でない配列も範囲として返す", func(t *testing.T) {
		t.Parallel()
		for _, list := range []string{`[]`, `[1, {"a": []}]`} {
			src := "{\"conditions\": {\"ref_name\": {\n\t\"include\": " + list + "\n}}}"
			span, err := locateRegion([]byte(src), includePath)
			require.NoError(t, err)
			assert.Equal(t, list, src[span.start:span.end])
			assert.Equal(t, "\t", span.indent)
		}
	})

	cases := []struct {
		name string
		src  string
	}{
		{"include が無ければ失敗する", `{"conditions": {"ref_name": {"exclude": []}}}`},
		{"別の階層の include は数えない", `{"include": ["x"], "conditions": {"ref_name": {}}}`},
		{"include が文字列なら失敗する", `{"conditions": {"ref_name": {"include": "x"}}}`},
		{"include が object なら失敗する", `{"conditions": {"ref_name": {"include": {}}}}`},
		{"include が null なら失敗する", `{"conditions": {"ref_name": {"include": null}}}`},
		{"同じ階層のキーの重複は失敗する", `{"conditions": {"ref_name": {"include": ["a"], "include": ["b"]}}}`},
		{"深い階層のキーの重複も失敗する", `{"conditions": {"ref_name": {"include": ["a"]}}, "rules": [{"type": "a", "type": "b"}]}`},
		{"include の要素の中のキーの重複も失敗する", `{"conditions": {"ref_name": {"include": [{"a": 1, "a": 2}]}}}`},
		{"値の後の余分な内容は失敗する", `{"conditions": {"ref_name": {"include": ["a"]}}} {}`},
		{"値の後の不正なトークンも失敗する", `{"conditions": {"ref_name": {"include": ["a"]}}} x`},
		{"入れ子の conditions.ref_name の include は数えない", `{"x": {"conditions": {"ref_name": {"include": ["a"]}}}}`},
		{"配列の要素の下の conditions.ref_name の include は数えない", `[{"conditions": {"ref_name": {"include": ["a"]}}}]`},
		{"`.` を含むキー名の include は数えない", `{"conditions.ref_name": {"include": ["a"]}}`},
		{"壊れた JSON は失敗する", `{"conditions": {"ref_name": {"include": ["a"]}`},
		{"include の値が無ければ失敗する", `{"conditions": {"ref_name": {"include":`},
		{"include の配列が閉じていなければ失敗する", `{"conditions": {"ref_name": {"include": ["a"`},
		{"スカラーだけなら失敗する", `"x"`},
		{"空の入力は失敗する", ``},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := locateRegion([]byte(tc.src), includePath)
			require.ErrorIs(t, err, errRegion)
		})
	}

	for _, key := range []string{"Enforcement", "enforcemenT", "bypaſs_actors", "x-y"} {
		t.Run("字面の違うキー "+key+" は、区間の外に在っても名指して失敗する", func(t *testing.T) {
			t.Parallel()
			_, err := locateRegion([]byte(`{"`+key+`": 1, "conditions": {"ref_name": {"include": ["a"]}}}`), includePath)
			require.ErrorIs(t, err, errRegion)
			assert.ErrorContains(t, err, `"`+key+`"`)
		})
	}

	t.Run("required の一覧を持つルールが2件あれば失敗する", func(t *testing.T) {
		t.Parallel()
		rule := `{"type": "required_status_checks", "parameters": {"required_status_checks": []}}`
		_, err := locateRegion([]byte(`{"rules": [`+rule+`, `+rule+`]}`), contextsPath)
		require.ErrorIs(t, err, errRegion)
		assert.ErrorContains(t, err, "rules.[].parameters.required_status_checks が 2 件")
	})
}

func newWalker(src string, target ...string) *regionWalker {
	return &regionWalker{dec: json.NewDecoder(strings.NewReader(src)), src: []byte(src), target: target}
}

func Test_regionWalker_token(t *testing.T) {
	t.Parallel()

	t.Run("次のトークンを返す", func(t *testing.T) {
		t.Parallel()
		tok, err := newWalker(`["a"]`).token()
		require.NoError(t, err)
		assert.Equal(t, json.Delim('['), tok)
	})

	for name, src := range map[string]string{"入力が尽きていれば": ``, "不正な文字なら": `x`} {
		t.Run(name+"errRegion", func(t *testing.T) {
			t.Parallel()
			_, err := newWalker(src).token()
			require.ErrorIs(t, err, errRegion)
		})
	}
}

func Test_regionWalker_walkValue(t *testing.T) {
	t.Parallel()

	t.Run("path が target の配列なら範囲を集める", func(t *testing.T) {
		t.Parallel()
		w := newWalker(`[1]`, "a")
		require.NoError(t, w.walkValue([]string{"a"}))
		assert.Equal(t, []regionSpan{{start: 0, end: 3}}, w.spans)
	})

	t.Run("path が target でなければ、読むだけで集めない", func(t *testing.T) {
		t.Parallel()
		w := newWalker(`[1]`, "a")
		require.NoError(t, w.walkValue([]string{"b"}))
		assert.Empty(t, w.spans)
		assert.False(t, w.dec.More())
	})

	for name, src := range map[string]string{"target が配列でなければ": `{}`, "target の配列が閉じていなければ": `[1`} {
		t.Run(name+"集めずに errRegion", func(t *testing.T) {
			t.Parallel()
			w := newWalker(src, "a")
			require.ErrorIs(t, w.walkValue([]string{"a"}), errRegion)
			assert.Empty(t, w.spans)
		})
	}
}

func Test_regionWalker_walkObject(t *testing.T) {
	t.Parallel()

	walk := func(t *testing.T, src string) (*regionWalker, error) {
		t.Helper()
		w := newWalker(src, "a", "b")
		_, err := w.token()
		require.NoError(t, err)
		return w, w.walkObject([]string{"a"})
	}

	t.Run("キーを path に足して値を読む", func(t *testing.T) {
		t.Parallel()
		w, err := walk(t, `{"x": 1, "b": []}`)
		require.NoError(t, err)
		assert.Equal(t, []regionSpan{{start: 14, end: 16}}, w.spans)
	})

	for name, src := range map[string]string{
		"区間の後でキーが重複すれば": `{"b": [], "x": 1, "x": 2}`,
		"区間の後に不正な値が在れば": `{"b": [], "x": y}`,
		"字面の違うキーが在れば":   `{"b": [], "X": 1}`,
		"キーの途中で入力が尽きれば": `{"b": [], "x`,
	} {
		t.Run(name+" errRegion", func(t *testing.T) {
			t.Parallel()
			_, err := walk(t, src)
			require.ErrorIs(t, err, errRegion)
		})
	}
}

func Test_regionWalker_walkArray(t *testing.T) {
	t.Parallel()

	walk := func(t *testing.T, src string) (*regionWalker, error) {
		t.Helper()
		w := newWalker(src, "a", arrayElement, "b")
		_, err := w.token()
		require.NoError(t, err)
		return w, w.walkArray([]string{"a"})
	}

	t.Run("どの要素も同じ path として読む", func(t *testing.T) {
		t.Parallel()
		w, err := walk(t, `[{"b": []}, 1, {"b": []}]`)
		require.NoError(t, err)
		assert.Equal(t, []regionSpan{{start: 7, end: 9}, {start: 21, end: 23}}, w.spans)
	})

	for name, src := range map[string]string{"区間の後の要素が不正なら": `[{"b": []}, x]`, "要素の途中で入力が尽きれば": `[{"b": []}, {"b"`} {
		t.Run(name+" errRegion", func(t *testing.T) {
			t.Parallel()
			_, err := walk(t, src)
			require.ErrorIs(t, err, errRegion)
		})
	}
}

func Test_lineIndent(t *testing.T) {
	t.Parallel()

	src := []byte("{\n \t\"a\": 1}")

	t.Run("行の頭の空白とタブを返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, " \t", lineIndent(src, len(src)-3))
	})

	t.Run("字下げの無い先頭の行なら空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, lineIndent(src, 1))
	})
}

func Test_renderRegion(t *testing.T) {
	t.Parallel()

	t.Run("区間だけを書き換え、区間の外のバイトを変えない", func(t *testing.T) {
		t.Parallel()
		got, err := renderRegion([]byte(staleRelease), includePath, []string{"refs/heads/a", "refs/heads/b/**/*"})
		require.NoError(t, err)
		want := strings.Replace(staleRelease,
			"[\n        \"refs/heads/old\"\n      ]",
			"[\n        \"refs/heads/a\",\n        \"refs/heads/b/**/*\"\n      ]", 1)
		assert.Equal(t, want, string(got))
	})

	t.Run("同じ値なら入力と同じバイト列を返す", func(t *testing.T) {
		t.Parallel()
		got, err := renderRegion([]byte(staleRelease), includePath, []string{"refs/heads/old"})
		require.NoError(t, err)
		assert.Equal(t, staleRelease, string(got))
	})

	t.Run("文字を HTML のために書き換えない", func(t *testing.T) {
		t.Parallel()
		got, err := renderRegion([]byte(releaseFixture), contextsPath, statusChecks([]string{"a<b>&c"}))
		require.NoError(t, err)
		assert.Contains(t, string(got), `"a<b>&c"`)
	})

	t.Run("区間を定められなければ失敗する", func(t *testing.T) {
		t.Parallel()
		_, err := renderRegion([]byte(`{}`), includePath, []string{"refs/heads/a"})
		require.ErrorIs(t, err, errRegion)
	})
}

func Test_verifyRegions(t *testing.T) {
	t.Parallel()

	include, checks := []string{"refs/heads/main"}, statusChecks(mainContexts)

	t.Run("対象と required の一覧が一致すれば通る", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, verifyRegions([]byte(mainFixture), include, checks))
	})

	other := statusChecks(mainContexts)
	other[0].IntegrationID = 1
	for name, c := range map[string]struct {
		src     string
		include []string
		checks  []statusCheck
		want    string
	}{
		"余分な対象があれば":                {mustReplace(t, mainFixture, `"refs/heads/main"`, `"refs/heads/main", "refs/heads/x"`), include, checks, "書き換えた include"},
		"required の一覧が配列でなければ":     {`{"conditions": {"ref_name": {"include": ["refs/heads/main"]}}, "rules": [{"type": "required_status_checks", "parameters": {"required_status_checks": {}}}]}`, include, checks, "書き換えた内容"},
		"対象の先頭が同じでも件数が違えば":         {mainFixture, []string{"refs/heads/main", "refs/heads/x"}, checks, "書き換えた include"},
		"対象が違えば":                   {mainFixture, []string{"refs/heads/new"}, checks, "書き換えた include"},
		"required の件数が違えば":         {mainFixture, include, checks[:3], "書き換えた required"},
		"required の順が違えば":          {mainFixture, include, []statusCheck{checks[1], checks[0], checks[2], checks[3]}, "書き換えた required"},
		"required の報告元が違えば":        {mainFixture, include, other, "書き換えた required"},
		"JSON でなければ":               {`x`, include, checks, "書き換えた内容"},
		"required のルールの type が違えば": {strings.Replace(mainFixture, `"type": "required_status_checks"`, `"type": "other"`, 1), include, checks, "書き換えた required"},
	} {
		t.Run(name+"失敗する", func(t *testing.T) {
			t.Parallel()
			err := verifyRegions([]byte(c.src), c.include, c.checks)
			require.ErrorIs(t, err, errRegion)
			assert.ErrorContains(t, err, c.want)
		})
	}
}

func Test_checkRuleset(t *testing.T) {
	t.Parallel()

	t.Run("ADR-0603 の項目をすべて持つ宣言は通る", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, checkRuleset([]byte(releaseFixture), releaseSpec))
		require.NoError(t, checkRuleset([]byte(mainFixture), mainSpec))
	})

	t.Run("承認者数が2以上でも通る", func(t *testing.T) {
		t.Parallel()
		src := strings.Replace(mainFixture, `"required_approving_review_count": 1`, `"required_approving_review_count": 2`, 1)
		require.NotEqual(t, mainFixture, src)
		require.NoError(t, checkRuleset([]byte(src), mainSpec))
	})

	t.Run("生成する区間がずれていても、ここでは見ない", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, checkRuleset([]byte(staleRelease), releaseSpec))
	})

	t.Run("満たさない項目をすべて挙げる", func(t *testing.T) {
		t.Parallel()
		err := checkRuleset([]byte(`{"rules": [{"type": "deletion"}, {"type": "deletion"}, {"type": "pull_request"}]}`), mainSpec)
		require.ErrorIs(t, err, errRulesetPolicy)
		for _, want := range []string{
			`name が "main" ではありません`, "target", "enforcement", "conditions.ref_name.exclude", "bypass_actors", "ルール deletion が2件以上あります",
			"ルール non_fast_forward がありません", "ルール required_status_checks がありません", "required_approving_review_count",
		} {
			assert.ErrorContains(t, err, want)
		}
	})

	t.Run("JSON でなければ拒む", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, checkRuleset([]byte(`x`), releaseSpec), errRulesetPolicy)
	})
}
