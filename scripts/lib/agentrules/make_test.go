package agentrules

import (
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/makedecl"
)

// mf は、フィクスチャの1つの make のファイル。
type mf struct {
	name    string
	content string
}

func stmtsOf(files []mf) []makedecl.Statement {
	var out []makedecl.Statement
	for _, f := range files {
		out = append(out, makedecl.Statements(f.name, f.content)...)
	}

	return out
}

// quietDecl は、静かに走らせる入口の宣言。
const quietDecl = "override AI_QUIET_PREFIX := ai-\n$(AI_QUIET_PREFIX)%: .always\n.PHONY: .always\n"

func Test_collectVars(t *testing.T) {
	t.Parallel()

	files := []mf{
		{name: "a.mk", content: "" +
			"A := a # コメント\n" +
			"B = b\n" +
			"export C ?= c\n" +
			"override D ::= d\n" +
			"E := e1 \\\n  e2\n" +
			"\tR := recipe\n" +
			"S := s\n" +
			"S := s\n" +
			"T := t1\n" +
			"P := p\n" +
			"P += q\n" +
			"H != echo h\n" +
			"define M\n" +
			"N := in-define\n" +
			"endef\n" +
			"x: export V = y\n" +
			"  I := i\n" +
			".DG := g\n" +
			"J := $(subst #,x,y) # コメント\n" +
			"define O\n" +
			"define Q\n" +
			"endef\n" +
			"K := in-nested-define\n" +
			"endef\n"},
		{name: "b.mk", content: "T := t2\n"},
	}

	got := collectVars(stmtsOf(files))
	assert.Equal(t, map[string]varDef{
		"A":   {value: "a", ok: true},
		"B":   {value: "b", ok: true},
		"C":   {value: "c", ok: true},
		"D":   {value: "d", ok: true},
		"E":   {value: "e1 e2", ok: true},
		"S":   {value: "s", ok: true},
		"T":   {},
		"P":   {},
		"H":   {},
		"M":   {},
		"I":   {value: "i", ok: true},
		".DG": {value: "g", ok: true},
		"J":   {value: "$(subst #,x,y)", ok: true},
		"O":   {},
	}, got)
}

func Test_expand(t *testing.T) {
	t.Parallel()

	vars := map[string]varDef{
		"A":     {value: "a", ok: true},
		"B":     {value: "pre-${A}-$(A)", ok: true},
		"MULTI": {value: "x y", ok: true},
		"AMB":   {},
		"LOOP":  {value: "$(LOOP2)", ok: true},
		"LOOP2": {value: "$(LOOP)", ok: true},
		"BAD":   {value: "$(shell echo x)", ok: true},
	}

	t.Run("参照の無い文字列はそのまま", func(t *testing.T) {
		t.Parallel()

		got, err := expand(" d e ", vars, map[string]bool{})
		require.NoError(t, err)
		assert.Equal(t, " d e ", got)
	})

	t.Run("$(VAR) と ${VAR} を、値の中の参照まで展開する", func(t *testing.T) {
		t.Parallel()

		got, err := expand("$(B) $(MULTI) ${A}", vars, map[string]bool{})
		require.NoError(t, err)
		assert.Equal(t, "pre-a-a x y a", got)
	})

	failures := []struct {
		name string
		s    string
	}{
		{name: "関数の呼び出しは errShape", s: "$(call f,x)"},
		{name: "入れ子の参照は errShape", s: "$(A$(A))"},
		{name: "括弧で囲まない参照は errShape", s: "$@"},
		{name: "`$$` は errShape", s: "$$A"},
		{name: "末尾の `$` は errShape", s: "a$"},
		{name: "閉じていない参照は errShape", s: "$(A"},
		{name: "定義の無い変数は errShape", s: "$(NONE)"},
		{name: "値が1つに決まらない変数は errShape", s: "$(AMB)"},
		{name: "循環する参照は errShape", s: "$(LOOP)"},
		{name: "値の中の展開できない参照も errShape", s: "$(BAD)"},
	}
	for _, tc := range failures {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := expand(tc.s, vars, map[string]bool{})
			require.ErrorIs(t, err, errShape)
		})
	}
}

func Test_parseDecls(t *testing.T) {
	t.Parallel()

	t.Run("make help と同じ形の宣言と、規則の行の prerequisite を集める", func(t *testing.T) {
		t.Parallel()
		files := []mf{
			{name: "a.mk", content: ".PHONY: a ## 説明 A \n" +
				".PHONY: help\n" +
				"a b: d $(FILE) | e # コメント f\n" +
				"z:\n" +
				"\tg: h\n" +
				"x: export V = y\n" +
				"V := w\n" +
				"y: \\\n\tk \\\n\tl\n"},
			{name: "b.mk", content: ".PHONY: d ##説明 D\nFILE := tmp-$(SUB).txt\nSUB := s\n"},
		}

		targets, prereqs, err := parseDecls(stmtsOf(files))
		require.NoError(t, err)
		assert.Equal(t, []target{{name: "a", desc: "説明 A"}, {name: "d", desc: "説明 D"}}, targets)
		assert.Equal(t, map[string][]string{
			"a": {"d", "tmp-s.txt", "e"},
			"b": {"d", "tmp-s.txt", "e"},
			"z": nil,
			"y": {"k", "l"},
		}, prereqs)
	})

	t.Run("形を問わない target・`;` の recipe・target 固有の変数・パターン規則を読み分ける", func(t *testing.T) {
		t.Parallel()
		files := []mf{{name: "a.mk", content: "" +
			".PHONY: run-x ## 走らせる\n" +
			"TGZ := tmp/rules-$(C).tar.gz\n" +
			"C := c1\n" +
			"$(TGZ): dl.sh\n" +
			"lint: apply-x ; @X=1 true\n" +
			"w: a b=c\n" +
			"v1: VAR = x\n" +
			"v2: VAR := x\n" +
			"v3: export VAR = x\n" +
			"v4: override VAR += x\n" +
			"v5: VAR ?= a;b\n" +
			"v6-%: export VAR = $(call f,x)\n" +
			"run-%: apply-% ; @true\n" +
			"dc:: e\n" +
			"g1 g2 &: h\n" +
			".SUFFIXES:\n" +
			"ifeq ($(C),c1)\n" +
			"  IND := i\n" +
			"else ifdef C\n" +
			"endif\n" +
			"export E\n" +
			"vpath %.c src:lib\n" +
			"define BODY\n" +
			"hidden: apply-y\n" +
			"endef\n" +
			"include x.mk\n"}}

		_, prereqs, err := parseDecls(stmtsOf(files))
		require.NoError(t, err)
		assert.Equal(t, map[string][]string{
			"tmp/rules-c1.tar.gz": {"dl.sh"},
			"lint":                {"apply-x"},
			"w":                   {"a", "b=c"},
			"run-x":               {"apply-x"},
			"dc":                  {"e"},
			"g1":                  {"h"},
			"g2":                  {"h"},
		}, prereqs)
	})

	t.Run("同じ名前を2度宣言すれば makedecl.ErrDuplicate", func(t *testing.T) {
		t.Parallel()

		_, _, err := parseDecls(stmtsOf([]mf{{name: "a.mk", content: ".PHONY: a ## x\n"}, {name: "b.mk", content: ".PHONY: a ## y\n"}}))
		require.ErrorIs(t, err, makedecl.ErrDuplicate)
		assert.Contains(t, err.Error(), "b.mk:1")
	})

	empties := []struct {
		name  string
		files []mf
	}{
		{name: "ファイルが無ければ makedecl.ErrNoTargets", files: nil},
		{name: "空のファイルだけなら makedecl.ErrNoTargets", files: []mf{{name: "a.mk"}}},
		{name: "`##` を持たない .PHONY と規則だけなら makedecl.ErrNoTargets", files: []mf{{name: "a.mk", content: ".PHONY: help\nhelp:\n"}}},
	}
	for _, tc := range empties {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, _, err := parseDecls(stmtsOf(tc.files))
			require.ErrorIs(t, err, makedecl.ErrNoTargets)
		})
	}

	shapes := []struct {
		name    string
		content string
		at      string
	}{
		{name: "名前を2つ並べた宣言は errShape", content: ".PHONY: a b ## x\n", at: "a.mk:2"},
		{name: "`:` の後の空白が2つの宣言は errShape", content: ".PHONY:  a ## x\n", at: "a.mk:2"},
		{name: "`##` の前に空白の無い宣言は errShape", content: ".PHONY: a## x\n", at: "a.mk:2"},
		{name: "`:` の前に空白のある宣言は errShape", content: ".PHONY : a ## x\n", at: "a.mk:2"},
		{name: "行頭に空白のある宣言は errShape", content: " .PHONY: a ## x\n", at: "a.mk:2"},
		{name: "継続でつないだ宣言も形が違えば errShape", content: ".PHONY: a \\\n b ## x\n", at: "a.mk:2"},
		{name: "展開できない prerequisite は errShape", content: "a: $(call f,x)\n", at: "a.mk:2"},
		{name: "定義の無い変数の prerequisite は errShape", content: "a: $(NONE)\n", at: "a.mk:2"},
		{name: "値の決まらない変数の prerequisite は errShape", content: "X := 1\nX := 2\na: $(X)\n", at: "a.mk:4"},
		{name: "継続した行の prerequisite の展開できない参照も errShape", content: "a: b \\\n\t$@\n", at: "a.mk:2"},
		{name: "規則でも代入でも指令でもない行は errShape", content: "apply-x\n", at: "a.mk:2"},
		{name: "行の関数の呼び出しは errShape", content: "$(eval x: apply-x)\n", at: "a.mk:2"},
		{name: "展開できない target は errShape", content: "$(NONE): apply-x\n", at: "a.mk:2"},
		{name: "`.` と `/` を含む target の展開できない prerequisite は errShape", content: "tmp/x.txt: $(NONE)\n", at: "a.mk:2"},
		{name: "パターン規則の展開できない prerequisite は errShape", content: "x-%: $(NONE)\n", at: "a.mk:2"},
		{name: "静的パターン規則は errShape", content: "a b: %: %.c\n", at: "a.mk:2"},
		{name: "関数の中の `=` は target 固有の変数とせず、関数を errShape", content: "safe: $(filter-out a=b,$(LIST))\n", at: "a.mk:2"},
		{name: "`;` の後に `=` を持つ規則も prerequisite を展開し、errShape", content: "lint: $(NONE) ; @X=1 true\n", at: "a.mk:2"},
		{name: "target の無い規則は errShape", content: ": apply-x\n", at: "a.mk:2"},
	}
	for _, tc := range shapes {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, _, err := parseDecls(stmtsOf([]mf{{name: "a.mk", content: ".PHONY: ok ## 説明\n" + tc.content}}))
			require.ErrorIs(t, err, errShape)
			assert.Contains(t, err.Error(), tc.at)
		})
	}
}

func Test_scanTop(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		s    string
		want int
	}{
		{name: "参照の外の最初の文字の位置", s: "a: b: c", want: 1},
		{name: "無ければ -1", s: "a b", want: -1},
		{name: "$(...) の中は飛ばす", s: "$(x:a=b): c", want: 8},
		{name: "${...} の中は飛ばす", s: "${x:a=b}: c", want: 8},
		{name: "入れ子の括弧も数える", s: "$(f (a:b)):", want: 10},
		{name: "`$$` は参照の始まりとしない", s: "$$(a:b", want: 4},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, scanTop(tc.s, ":"))
		})
	}
}

func Test_stripComment(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		s    string
		want string
	}{
		{name: "`#` から行末を除く", s: "a: b # c", want: "a: b "},
		{name: "参照の中の `#` は残す", s: "a: $(subst #,x,y) # c", want: "a: $(subst #,x,y) "},
		{name: "`#` が無ければそのまま", s: "a: b", want: "a: b"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, stripComment(tc.s))
		})
	}
}

func Test_parseRule(t *testing.T) {
	t.Parallel()

	vars := map[string]varDef{"T": {value: "tmp/x.json", ok: true}, "P": {value: "p1 p2", ok: true}}
	cases := []struct {
		name  string
		text  string
		names []string
		deps  []string
		ok    bool
	}{
		{name: "target と prerequisite を返す", text: "a b: c | d", names: []string{"a", "b"}, deps: []string{"c", "d"}, ok: true},
		{name: "prerequisite の無い規則は空の prerequisite", text: "a:", names: []string{"a"}, deps: []string{}, ok: true},
		{name: "target と prerequisite の先頭の ./ を外す", text: ".//a ./b: ./c d", names: []string{"a", "b"}, deps: []string{"c", "d"}, ok: true},
		{name: "target と prerequisite の参照を展開する", text: "$(T): $(P)", names: []string{"tmp/x.json"}, deps: []string{"p1", "p2"}, ok: true},
		{name: "`;` より後は recipe として捨てる", text: "a: b ; @X=1 c", names: []string{"a"}, deps: []string{"b"}, ok: true},
		{name: "`::` の規則も読む", text: "a:: b", names: []string{"a"}, deps: []string{"b"}, ok: true},
		{name: "`&:` の規則も読む", text: "a b &: c", names: []string{"a", "b"}, deps: []string{"c"}, ok: true},
		{name: "最初の語の後に `=` の無い右辺は規則", text: "a: b c=d", names: []string{"a"}, deps: []string{"b", "c=d"}, ok: true},
		{name: "`=` の target 固有の変数は規則としない", text: "a: V = x"},
		{name: "`:=` の target 固有の変数は規則としない", text: "a: V := x"},
		{name: "`::=` の target 固有の変数は規則としない", text: "a: V ::= x"},
		{name: "`?=` の target 固有の変数は規則としない", text: "a: V ?= x"},
		{name: "`+=` の target 固有の変数は規則としない", text: "a: V += x"},
		{name: "`!=` の target 固有の変数は規則としない", text: "a: V != x"},
		{name: "export を前に置いた target 固有の変数は規則としない", text: "a: export V = $(call f,x)"},
		{name: "`;` を値に持つ target 固有の変数は規則としない", text: "a: V = x;y"},
		{name: "特別な target は規則としない", text: ".SUFFIXES: .c"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			names, deps, ok, err := parseRule(tc.text, vars)
			require.NoError(t, err)
			assert.Equal(t, tc.ok, ok)
			assert.Equal(t, tc.names, names)
			assert.Equal(t, tc.deps, deps)
		})
	}

	failures := []struct {
		name string
		text string
	}{
		{name: "`:` の無い行は errShape", text: "apply-x"},
		{name: "参照の中にしか `:` の無い行は errShape", text: "$(eval a: b)"},
		{name: "静的パターン規則は errShape", text: "a: %: %.c"},
		{name: "target の無い規則は errShape", text: ": a"},
		{name: "展開できない target は errShape", text: "$(NONE): a"},
		{name: "展開できない prerequisite は errShape", text: "a: $(filter-out a=b,$(P))"},
	}
	for _, tc := range failures {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, _, _, err := parseRule(tc.text, vars)
			require.ErrorIs(t, err, errShape)
		})
	}
}

func Test_applyPatterns(t *testing.T) {
	t.Parallel()

	t.Run("宣言・規則・prerequisite の名前に当たるパターン規則の prerequisite を、連鎖まで足す", func(t *testing.T) {
		t.Parallel()
		patterns := []patternRule{
			{target: "run-%", prereqs: []string{"step-%"}},
			{target: "step-%", prereqs: []string{"apply-%", "plain"}},
		}
		prereqs := map[string][]string{"lint": {"run-b"}}

		require.NoError(t, applyPatterns(patterns, []target{{name: "run-a"}}, prereqs))
		assert.Equal(t, map[string][]string{
			"lint":   {"run-b"},
			"run-a":  {"step-a"},
			"run-b":  {"step-b"},
			"step-a": {"apply-a", "plain"},
			"step-b": {"apply-b", "plain"},
		}, prereqs)
	})

	t.Run("1つの連鎖に同じパターン規則を2度使わない", func(t *testing.T) {
		t.Parallel()
		prereqs := map[string][]string{}

		require.NoError(t, applyPatterns([]patternRule{{target: "%", prereqs: []string{"%.x"}}}, []target{{name: "a"}}, prereqs))
		assert.Equal(t, map[string][]string{"a": {"a.x"}}, prereqs)
	})

	t.Run("パターン規則が無ければ何も足さない", func(t *testing.T) {
		t.Parallel()
		prereqs := map[string][]string{"a": nil}

		require.NoError(t, applyPatterns(nil, []target{{name: "b"}}, prereqs))
		assert.Equal(t, map[string][]string{"a": nil}, prereqs)
	})

	t.Run("得る prerequisite が上限を超えれば errShape", func(t *testing.T) {
		t.Parallel()
		var patterns []patternRule
		for _, s := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m", "n"} {
			patterns = append(patterns, patternRule{target: "%", prereqs: []string{"%." + s + "1", "%." + s + "2"}})
		}

		err := applyPatterns(patterns, []target{{name: "x"}}, map[string][]string{})
		require.ErrorIs(t, err, errShape)
	})

	t.Run("単一の規則で上限を超えれば、超えた1つを足した時点で errShape", func(t *testing.T) {
		t.Parallel()
		deps := make([]string, 0, maxPatternNames+2)
		want := make([]string, 0, maxPatternNames+1)
		for i := range maxPatternNames + 2 {
			deps = append(deps, "p-%-"+strconv.Itoa(i))
			if i <= maxPatternNames {
				want = append(want, "p-x-"+strconv.Itoa(i))
			}
		}
		prereqs := map[string][]string{}

		err := applyPatterns([]patternRule{{target: "%", prereqs: deps}}, []target{{name: "x"}}, prereqs)
		require.ErrorIs(t, err, errShape)
		assert.Equal(t, map[string][]string{"x": want}, prereqs)
	})
}

func Test_matchPattern(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		pattern string
		s       string
		stem    string
		ok      bool
	}{
		{name: "接頭辞と接尾辞に当たれば stem を返す", pattern: "run-%.log", s: "run-a.log", stem: "a", ok: true},
		{name: "`%` だけなら名前全体が stem", pattern: "%", s: "a", stem: "a", ok: true},
		{name: "stem が空なら当たらない", pattern: "run-%", s: "run-"},
		{name: "接頭辞が違えば当たらない", pattern: "run-%", s: "go-a"},
		{name: "接尾辞が違えば当たらない", pattern: "%.log", s: "a.txt"},
		{name: "接頭辞と接尾辞が重なる名前は当たらない", pattern: "ab%ba", s: "aba"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			stem, ok := matchPattern(tc.pattern, tc.s)
			assert.Equal(t, tc.ok, ok)
			assert.Equal(t, tc.stem, stem)
		})
	}
}

func Test_classify(t *testing.T) {
	t.Parallel()

	names := map[string]string{"enable-x": "理由"}
	cases := []struct {
		name string
		t    target
		want bool
	}{
		{name: "説明が [CI] で始まれば禁止", t: target{name: "x", desc: "[CI] plan する"}, want: true},
		{name: "説明が [所有者] で始まれば禁止", t: target{name: "x", desc: "[所有者] apply する"}, want: true},
		{name: "説明が 管理者 を含めば禁止", t: target{name: "x", desc: "作る（管理者が1回）"}, want: true},
		{name: "説明の途中の [CI] は禁止しない", t: target{name: "x", desc: "結果を [CI] へ"}, want: false},
		{name: "名前の一覧に在れば禁止", t: target{name: "enable-x", desc: "有効化"}, want: true},
		{name: "apply- で始まれば禁止", t: target{name: "apply-revert"}, want: true},
		{name: "branch- で始まれば禁止", t: target{name: "branch-minor"}, want: true},
		{name: "hotfix- で始まれば禁止", t: target{name: "hotfix-patch"}, want: true},
		{name: "tag- で始まれば禁止", t: target{name: "tag-version"}, want: true},
		{name: "create- で始まれば禁止", t: target{name: "create-x"}, want: true},
		{name: "delete- で始まれば禁止", t: target{name: "delete-x"}, want: true},
		{name: "setup- で始まれば禁止", t: target{name: "setup-repo"}, want: true},
		{name: "ci- で始まれば禁止", t: target{name: "ci-trail"}, want: true},
		{name: "init- で始まれば禁止", t: target{name: "init-x"}, want: true},
		{name: "ファイルだけを書く egress-apply は許す", t: target{name: "egress-apply", desc: "反映"}, want: false},
		{name: "ファイルだけを書く pin-actions-apply は許す", t: target{name: "pin-actions-apply"}, want: false},
		{name: "ファイルだけを書く tf-lock-apply は許す", t: target{name: "tf-lock-apply"}, want: false},
		{name: "ファイルだけを書く repo-settings-apply は許す", t: target{name: "repo-settings-apply"}, want: false},
		{name: "接頭辞が途中に在るだけなら許す", t: target{name: "x-ci-apply-y"}, want: false},
		{name: "local- で始まれば禁止", t: target{name: "local-other"}, want: true},
		{name: "名前の一覧に無ければ許す", t: target{name: "x-login"}, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, classify(tc.t, names))
		})
	}
}

func Test_directClass(t *testing.T) {
	t.Parallel()

	names := map[string]string{"enable-x": "理由"}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("分類に当たる宣言と、名前で分類に当たる宣言の無い規則を Deny にし、伝播はしない", func(t *testing.T) {
			t.Parallel()
			targets := []target{{name: "tag-x"}, {name: "enable-x"}, {name: "plan-y"}, {name: "go-test"}}
			prereqs := map[string][]string{"plan-y": {"init-z"}, "ci-hidden": nil, "tf-init": {"go-test"}}

			got, err := directClass(targets, prereqs, names)
			require.NoError(t, err)
			assert.Equal(t, map[string]Verdict{"tag-x": Deny, "enable-x": Deny, "ci-hidden": Deny}, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("名前の一覧の target が宣言に無ければ ErrUnknownName", func(t *testing.T) {
			t.Parallel()
			_, err := directClass([]target{{name: "tag-x"}}, nil, names)
			require.ErrorIs(t, err, ErrUnknownName)
		})
	})
}

func Test_propagate(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("prerequisite を辿って届く判定のうち強い方を足し、direct は書き換えない", func(t *testing.T) {
			t.Parallel()
			direct := map[string]Verdict{"init-z": Deny, "check-a": Ask}
			prereqs := map[string][]string{
				"plan-y":  {"hidden"},
				"hidden":  {"init-z"},
				"both":    {"check-a", "plan-y"},
				"asks":    {"check-a"},
				"check-a": {"init-z"},
				"lint":    {"go-test"},
			}

			got := propagate(direct, prereqs)
			assert.Equal(t, map[string]Verdict{
				"init-z": Deny, "check-a": Deny, "plan-y": Deny, "hidden": Deny, "both": Deny, "asks": Deny,
			}, got)
			assert.Equal(t, map[string]Verdict{"init-z": Deny, "check-a": Ask}, direct)
		})

		t.Run("ask にだけ届く target は ask", func(t *testing.T) {
			t.Parallel()
			got := propagate(map[string]Verdict{"check-a": Ask}, map[string][]string{"parent": {"check-a"}, "lint": nil})
			assert.Equal(t, map[string]Verdict{"check-a": Ask, "parent": Ask}, got)
		})
	})
}

func Test_MakeInfo_TargetCount(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("宣言した target の数を返し、宣言の無い規則は数えない", func(t *testing.T) {
			t.Parallel()
			info, err := ReadMake(stmtsOf([]mf{{name: "a.mk", content: quietDecl + ".PHONY: a ## a\n.PHONY: b ## b\nhidden: a\n"}}))
			require.NoError(t, err)
			assert.Equal(t, 2, info.TargetCount())
		})
	})
}

func Test_MakeInfo_Has(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("宣言と規則の target は在り、prerequisite にだけ現れる名前と知らない名前は無い", func(t *testing.T) {
			t.Parallel()
			info, err := ReadMake(stmtsOf([]mf{{name: "a.mk", content: quietDecl + ".PHONY: a ## a\nhidden: dep\n"}}))
			require.NoError(t, err)
			assert.True(t, info.Has("a"))
			assert.True(t, info.Has("hidden"))
			assert.False(t, info.Has("dep"), "prerequisite にだけ現れる名前は無い")
			assert.False(t, info.Has("no-such"))
		})
	})
}

func Test_MakeInfo_declared(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("宣言した target の名前を返し、宣言の無い規則と prerequisite は含めない", func(t *testing.T) {
			t.Parallel()
			info, err := ReadMake(stmtsOf([]mf{{name: "a.mk", content: quietDecl + ".PHONY: a ## a\nhidden: b\n"}}))
			require.NoError(t, err)
			assert.Equal(t, map[string]bool{"a": true}, info.declared())
		})
	})
}

func Test_ReadMake(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("宣言・prerequisite・接頭辞を返す", func(t *testing.T) {
			t.Parallel()
			info, err := ReadMake(stmtsOf([]mf{{name: "a.mk", content: quietDecl + ".PHONY: lint ## 検査\nlint: tag-x\n"}}))
			require.NoError(t, err)
			assert.Equal(t, "ai-", info.Prefix)
			assert.Equal(t, []target{{name: "lint", desc: "検査"}}, info.targets)
			assert.Equal(t, []string{"tag-x"}, info.prereqs["lint"])
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name    string
			content string
			want    error
		}{
			{name: "宣言が無ければ makedecl.ErrNoTargets", content: quietDecl, want: makedecl.ErrNoTargets},
			{name: "入口が無ければ ErrNoQuiet", content: ".PHONY: lint ## 検査\n", want: ErrNoQuiet},
			{name: "接頭辞で始まる宣言は ErrQuietName", content: quietDecl + ".PHONY: ai-lint ## 検査\n", want: ErrQuietName},
			{name: "接頭辞で始まる宣言の無い prerequisite も ErrQuietName", content: quietDecl + ".PHONY: lint ## 検査\nlint: ai-x\n", want: ErrQuietName},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				_, err := ReadMake(stmtsOf([]mf{{name: "a.mk", content: tc.content}}))
				require.ErrorIs(t, err, tc.want)
			})
		}
	})
}

// wantForbiddenNames は forbiddenNames の名前の期待。本体の一覧から作らないのは、本体から名前を
// 消したときにテストが緑のまま残らないようにするためである。
var wantForbiddenNames = []string{
	"setup-bootstrap-check-account",
	"setup-bootstrap-verify",
	"setup-host-tools-install",
	"setup-sso-login",
	"setup-workflows-enable",
}

func Test_ForbiddenTargets(t *testing.T) {
	t.Parallel()

	var b strings.Builder
	for _, n := range wantForbiddenNames {
		b.WriteString(".PHONY: " + n + " ## 説明\n")
	}
	names := b.String()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("直の分類と prerequisite で届く target を昇順で返し、名前で挙げた target を含める", func(t *testing.T) {
			t.Parallel()
			info, err := ReadMake(stmtsOf([]mf{{name: "a.mk", content: quietDecl + names + ".PHONY: lint ## 検査\n.PHONY: plan-y ## plan\nplan-y: init-z\n.PHONY: init-z ## init\n"}}))
			require.NoError(t, err)

			got, err := ForbiddenTargets(info)
			require.NoError(t, err)
			assert.Equal(t, []string{"init-z", "plan-y", "setup-bootstrap-check-account", "setup-bootstrap-verify", "setup-host-tools-install", "setup-sso-login", "setup-workflows-enable"}, got)
		})

		t.Run("forbiddenNames は期待の名前をちょうど持つ", func(t *testing.T) {
			t.Parallel()
			got := make([]string, 0, len(forbiddenNames))
			for name := range forbiddenNames {
				got = append(got, name)
			}
			sort.Strings(got)
			assert.Equal(t, wantForbiddenNames, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("名前の一覧の target が宣言に無ければ ErrUnknownName", func(t *testing.T) {
			t.Parallel()
			info, err := ReadMake(stmtsOf([]mf{{name: "a.mk", content: quietDecl + ".PHONY: tag-x ## x\n"}}))
			require.NoError(t, err)
			_, err = ForbiddenTargets(info)
			require.ErrorIs(t, err, ErrUnknownName)
		})
	})
}

func Test_forbiddenFrom(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("names に挙げた target と、それへ届く target を昇順で返す", func(t *testing.T) {
			t.Parallel()
			info := MakeInfo{targets: []target{{name: "go-test"}, {name: "lint"}}, prereqs: map[string][]string{"lint": {"go-test"}}}
			got, err := forbiddenFrom(info, map[string]string{"go-test": "理由"})
			require.NoError(t, err)
			assert.Equal(t, []string{"go-test", "lint"}, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("禁止が1件も無ければ ErrNoForbidden", func(t *testing.T) {
			t.Parallel()
			_, err := forbiddenFrom(MakeInfo{targets: []target{{name: "go-test"}}, prereqs: map[string][]string{"go-test": {"lint"}}}, nil)
			require.ErrorIs(t, err, ErrNoForbidden)
		})
	})
}

func Test_quietPrefix(t *testing.T) {
	t.Parallel()

	t.Run("override の代入と <接頭辞>% の規則から接頭辞を返す", func(t *testing.T) {
		t.Parallel()
		got, err := quietPrefix(stmtsOf([]mf{{name: "q.mk", content: quietDecl}}))
		require.NoError(t, err)
		assert.Equal(t, "ai-", got)
	})

	t.Run("値が1つに決まらなければ、規則が両方在っても ErrNoQuiet", func(t *testing.T) {
		t.Parallel()
		_, err := quietPrefix(stmtsOf([]mf{{name: "q.mk", content: "override AI_QUIET_PREFIX := ai-\noverride AI_QUIET_PREFIX := q-\nai-%:\nq-%:\n"}}))
		require.ErrorIs(t, err, ErrNoQuiet)
	})

	for name, content := range map[string]string{
		"接頭辞の % の規則が無ければ入口ではない":    "override AI_QUIET_PREFIX := ai-\nx: y\n",
		"値が変数の参照なら読まない":            "P := ai-\noverride AI_QUIET_PREFIX := $(P)\nai-%:\n",
		"+= の代入なら読まない":             "override AI_QUIET_PREFIX += ai-\nai-%:\n",
		"override で代入していない":        "AI_QUIET_PREFIX := ai-\nai-%:\n",
		"define の本体にだけ在る規則は入口ではない": "override AI_QUIET_PREFIX := ai-\ndefine BODY\nai-%:\nendef\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := quietPrefix(stmtsOf([]mf{{name: "q.mk", content: content}}))
			require.ErrorIs(t, err, ErrNoQuiet)
		})
	}

	for name, rule := range map[string]string{
		"接頭辞で始まるほかのパターン規則":       "ai-report-%:\n",
		"% の前が無く接頭辞つきの名前にも当たる規則": "%-lint:\n",
		"% の前が接頭辞の頭に収まる規則":       "a%:\n",
	} {
		t.Run(name+"は ErrQuietName", func(t *testing.T) {
			t.Parallel()
			_, err := quietPrefix(stmtsOf([]mf{{name: "q.mk", content: quietDecl + rule}}))
			require.ErrorIs(t, err, ErrQuietName)
		})
	}

	t.Run("% の前が接頭辞と食い違うパターン規則は入口とぶつからない", func(t *testing.T) {
		t.Parallel()
		got, err := quietPrefix(stmtsOf([]mf{{name: "q.mk", content: quietDecl + "check-set-passed/%: %\n"}}))
		require.NoError(t, err)
		assert.Equal(t, "ai-", got)
	})
}

// askDecls は、静かな入口と、書き込みの分類の例に使う forbiddenNames の target に、渡した宣言を足した make のファイル。
func askDecls(extra string) []makedecl.Statement {
	var b strings.Builder
	b.WriteString(quietDecl)
	for _, n := range wantForbiddenNames {
		b.WriteString(".PHONY: " + n + " ## 説明\n")
	}
	b.WriteString(extra)

	return stmtsOf([]mf{{name: "a.mk", content: b.String()}})
}

// verdictDecls は、MakeVerdicts の例の宣言。読み取り・書き込み・規則なし・接頭辞の deny・Codex の禁止に当たるだけの
// target・名指しの deny と、それらへ prerequisite で届く親を持つ。
const verdictDecls = ".PHONY: setup-x-check ## 確認\n.PHONY: setup-x-delete ## 削除\n.PHONY: lint ## 検査\n" +
	"ci-trail: \n.PHONY: ci-trail ## 引く\n.PHONY: parent ## 親\nparent: setup-x-check\n" +
	".PHONY: both ## 両方\nboth: setup-x-check setup-x-delete\n" +
	".PHONY: ci-apply-dev ## [CI] apply\n.PHONY: ci-gate ## [CI] 判定\n.PHONY: owner-op ## [所有者] 操作\n" +
	".PHONY: chain ## 連鎖\nchain: ci-apply-dev\n.PHONY: ops-x ## 実行\n"

// verdictRules は、verdictDecls の名指しの分類に、書き込みの分類の例として forbiddenNames の target を足したもの。
func verdictRules(extra ...MakeRule) []MakeRule {
	rules := append([]MakeRule(nil), extra...)
	for _, n := range wantForbiddenNames {
		rules = append(rules, MakeRule{Target: n, Claude: Ask})
	}

	return rules
}

func Test_MakeVerdicts(t *testing.T) {
	t.Parallel()

	recipes := map[string][]string{
		"setup-x-check": {`$(call SETUP_RUN,x-check,-usecase "$(U)")`},
		"ci-trail":      {`@$(call RUN_SCRIPT_HOST_ARGS,release/ci-trail) -run "$(RUN)"`},
	}
	rules := verdictRules(
		MakeRule{Target: "setup-x-check", Claude: None, Entry: "x-check", Args: `-usecase "$(U)"`, Reason: "r"},
		MakeRule{Target: "setup-x-delete", Claude: Ask},
		MakeRule{Target: "ci-trail", Claude: None, Program: "release/ci-trail", Pre: "@", Args: ` -run "$(RUN)"`, Reason: "r"},
		MakeRule{Target: "ops-x", Claude: Deny, Reason: "r"},
	)
	unmask := map[string][]string{"setup-x-check": {"IDS"}, "ci-trail": {"RAW"}, "setup-x-delete": {"IDS"}}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("読み取りは規則なしで伏せを外す代入だけを持ち、書き込みは ask、接頭辞と名指しの deny と、そこへ届く親は deny", func(t *testing.T) {
			t.Parallel()
			info, err := ReadMake(askDecls(verdictDecls))
			require.NoError(t, err)

			got, err := MakeVerdicts(info, recipes, rules, unmask)
			require.NoError(t, err)
			assert.Equal(t, MakeVerdict{Claude: None, Unmask: []string{"IDS"}}, got["setup-x-check"])
			assert.Equal(t, MakeVerdict{Claude: None, Unmask: []string{"RAW"}}, got["ci-trail"])
			assert.Equal(t, MakeVerdict{Claude: None, Unmask: []string{"IDS"}}, got["parent"])
			assert.Equal(t, MakeVerdict{Claude: Ask, Unmask: []string{"IDS"}}, got["both"])
			assert.Equal(t, MakeVerdict{Claude: Ask, Unmask: []string{"IDS"}}, got["setup-x-delete"], "伏せを外す代入は書き込みの target にも、通常の判定と独立に効く")
			assert.Equal(t, MakeVerdict{Claude: Ask}, got["setup-sso-login"], "テストの分類で ask に名指した target")
			assert.Equal(t, MakeVerdict{Claude: Deny}, got["ci-apply-dev"])
			for _, n := range []string{"ci-gate", "owner-op"} {
				assert.NotContains(t, got, n, "ask の接頭辞に当たらない ci-・Codex の禁止に当たるだけの target は規則なし")
			}
			assert.Equal(t, MakeVerdict{Claude: Deny}, got["chain"])
			assert.Equal(t, MakeVerdict{Claude: Deny}, got["ops-x"])
			assert.NotContains(t, got, "lint")
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name    string
			extra   string
			rules   []MakeRule
			recipes map[string][]string
			unmask  map[string][]string
			want    error
		}{
			{name: "分類の target が宣言に無ければ ErrUnknownName", rules: append(slices.Clone(rules), MakeRule{Target: "setup-y-check", Claude: Ask}), recipes: recipes, want: ErrUnknownName},
			{name: "分類の無い setup- の target が在れば ErrUnclassified", extra: ".PHONY: setup-y-new ## 新しい\n", rules: rules, recipes: recipes, want: ErrUnclassified},
			{name: "読み取りの recipe が名指しと違えば ErrReadRecipe", rules: rules, recipes: map[string][]string{"setup-x-check": {"$(call SETUP_RUN,x-check, -apply)"}, "ci-trail": recipes["ci-trail"]}, want: ErrReadRecipe},
			{name: "Program の読み取りの recipe が名指しと違えば ErrReadRecipe", rules: rules, recipes: map[string][]string{"setup-x-check": recipes["setup-x-check"], "ci-trail": {`@$(call RUN_SCRIPT_HOST_ARGS,release/ci-trail) -run "$(RUN)" -raw`}}, want: ErrReadRecipe},
			{name: "Program の読み取りの recipe が無ければ ErrReadRecipe", rules: rules, recipes: map[string][]string{"setup-x-check": recipes["setup-x-check"]}, want: ErrReadRecipe},
			{name: "宣言に無い target の伏せを外す代入は ErrUnknownName", rules: rules, recipes: recipes, unmask: map[string][]string{"setup-gone": {"IDS"}}, want: ErrUnknownName},
			{name: "宣言の無い明示の setup- の規則は ErrUnclassified", extra: "setup-example: ; @true\n", rules: rules, recipes: recipes, want: ErrUnclassified},
			{name: "setup- に重なるパターン規則は ErrUnclassified", extra: "setup-example-%: ; @true\n", rules: rules, recipes: recipes, want: ErrUnclassified},
			{name: "ask の接頭辞に重なるパターン規則は ErrUnclassified", extra: "ci-unlock-x-%: ; @true\n", rules: rules, recipes: recipes, want: ErrUnclassified},
			{name: "setup- の頭の字面のパターン規則は ErrUnclassified", extra: "se%: ; @true\n", rules: rules, recipes: recipes, want: ErrUnclassified},
			{name: "左辺に ./ を付けた setup- の規則は ErrUnclassified", extra: "./setup-example: ; @true\n", rules: rules, recipes: recipes, want: ErrUnclassified},
			{name: "左辺に ./ を付けた setup- のパターン規則は ErrUnclassified", extra: "./setup-example-%: ; @true\n", rules: rules, recipes: recipes, want: ErrUnclassified},
			{name: "形の誤りの分類は ErrTable", rules: append(slices.Clone(rules), MakeRule{Target: "lint", Claude: Allow}), recipes: recipes, want: ErrTable},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				info, err := ReadMake(askDecls(verdictDecls + tc.extra))
				require.NoError(t, err)
				_, err = MakeVerdicts(info, tc.recipes, tc.rules, tc.unmask)
				require.ErrorIs(t, err, tc.want)
			})
		}
	})
}

func Test_validateMakeRules(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("本物の分類は通る", func(t *testing.T) {
			t.Parallel()
			require.NoError(t, validateMakeRules(makeRules, makePrefixes))
		})

		t.Run("Confirm の行は、規則なしで入口と端末の確認の根拠を持てば通る", func(t *testing.T) {
			t.Parallel()
			require.NoError(t, validateMakeRules([]MakeRule{{Target: "x", Claude: None, Confirm: true, Entry: "e", Reason: confirmOnTerminal}}, nil))
		})

		t.Run("道具を名指さない規則なしは、根拠を持てば通る（recipe を照らさない）", func(t *testing.T) {
			t.Parallel()
			require.NoError(t, validateMakeRules([]MakeRule{{Target: "x", Claude: None, Reason: "r"}}, nil))
		})

		t.Run("書き込みの分類は根拠を持たなくてよい", func(t *testing.T) {
			t.Parallel()
			require.NoError(t, validateMakeRules([]MakeRule{{Target: "x", Claude: Ask}}, nil))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		good := MakeRule{Target: "x", Claude: None, Entry: "x", Reason: "r"}
		cases := []struct {
			name     string
			rules    []MakeRule
			prefixes []MakePrefix
		}{
			{name: "target の無い分類", rules: []MakeRule{{Claude: Ask}}},
			{name: "分類の重複", rules: []MakeRule{good, good}},
			{name: "知らない分類", rules: []MakeRule{{Target: "x", Claude: Allow, Reason: "r"}}},
			{name: "根拠の無い読み取り", rules: []MakeRule{{Target: "x", Claude: None, Entry: "x"}}},
			{name: "根拠の無い deny", rules: []MakeRule{{Target: "x", Claude: Deny}}},
			{name: "入口を持つ書き込み", rules: []MakeRule{{Target: "x", Claude: Ask, Entry: "x"}}},
			{name: "道具を持つ書き込み", rules: []MakeRule{{Target: "x", Claude: Ask, Program: "x"}}},
			{name: "根拠の無い、道具を名指さない規則なし", rules: []MakeRule{{Target: "x", Claude: None}}},
			{name: "道具を名指さない規則なしの前置き", rules: []MakeRule{{Target: "x", Claude: None, Pre: "@", Reason: "r"}}},
			{name: "道具を名指さない規則なしの引数", rules: []MakeRule{{Target: "x", Claude: None, Args: " -x", Reason: "r"}}},
			{name: "入口を名指さない Confirm", rules: []MakeRule{{Target: "x", Claude: None, Confirm: true, Reason: confirmOnTerminal}}},
			{name: "ask の Confirm", rules: []MakeRule{{Target: "x", Claude: Ask, Confirm: true, Entry: "e"}}},
			{name: "端末の確認の根拠を持たない Confirm", rules: []MakeRule{{Target: "x", Claude: None, Confirm: true, Entry: "e", Reason: "r"}}},
			{name: "入口と道具の両方を持つ読み取り", rules: []MakeRule{{Target: "x", Claude: None, Entry: "e", Program: "p", Reason: "r"}}},
			{name: "前置きを持つ入口の読み取り", rules: []MakeRule{{Target: "x", Claude: None, Entry: "e", Pre: "@", Reason: "r"}}},
			{name: "空の接頭辞", prefixes: []MakePrefix{{Claude: Ask, Reason: "r"}}},
			{name: "接頭辞の重複", prefixes: []MakePrefix{{Prefix: "a-", Claude: Ask, Reason: "r"}, {Prefix: "a-", Claude: Deny, Reason: "r"}}},
			{name: "規則なしの接頭辞", prefixes: []MakePrefix{{Prefix: "a-", Claude: None, Reason: "r"}}},
			{name: "理由の無い接頭辞", prefixes: []MakePrefix{{Prefix: "a-", Claude: Ask}}},
		}
		for _, tc := range cases {
			t.Run(tc.name+"なら ErrTable", func(t *testing.T) {
				t.Parallel()
				require.ErrorIs(t, validateMakeRules(tc.rules, tc.prefixes), ErrTable)
			})
		}
	})
}

func Test_claudeDirect(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		rules := map[string]MakeRule{"ci-trail": {Target: "ci-trail", Claude: None}, "x-op": {Target: "x-op", Claude: Deny}}
		cases := []struct {
			name   string
			target string
			want   Verdict
		}{
			{name: "名指しは接頭辞より先", target: "ci-trail", want: None},
			{name: "名指しの deny", target: "x-op", want: Deny},
			{name: "ci-apply- は deny", target: "ci-apply-dev", want: Deny},
			{name: "ci-opsapply- は deny", target: "ci-opsapply-dev", want: Deny},
			{name: "ci-unlock- は ask", target: "ci-unlock-dev-workload", want: Ask},
			{name: "ci-hold- は ask", target: "ci-hold-dev-workload", want: Ask},
			{name: "ci-reimport- は ask", target: "ci-reimport-dev-workload", want: Ask},
			{name: "ほかの ci- は規則なし", target: "ci-gate", want: None},
			{name: "Codex の禁止に当たるだけの target は規則なし", target: "promotion-lock-gate", want: None},
			{name: "どれにも当たらなければ規則なし", target: "lint", want: None},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, tc.want, claudeDirect(tc.target, rules))
			})
		}
	})
}

func Test_checkReadRecipe(t *testing.T) {
	t.Parallel()

	a := MakeRule{Target: "setup-x-check", Entry: "x-check", Args: `-usecase "$(U)"$(if $(filter 1,$(IDS)), -ids)`}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("1行の SETUP*_RUN の呼び出しで、入口と固定の引数が等しければ通る", func(t *testing.T) {
			t.Parallel()
			require.NoError(t, checkReadRecipe(a, []string{`  $(call SETUP_ORG_RUN,x-check,-usecase "$(U)"$(if $(filter 1,$(IDS)), -ids))`}))
		})

		t.Run("Program の行は、前置き・道具・下位コマンド・引数を並べた1行と等しければ通る", func(t *testing.T) {
			t.Parallel()
			p := MakeRule{Target: "t", Program: "tool", Pre: "@pre ", Sub: "sub", Args: " -x"}
			require.NoError(t, checkReadRecipe(p, []string{"@pre $(call RUN_SCRIPT_HOST_ARGS,tool) sub -x"}))
			for _, bad := range []string{
				"@pre $(call RUN_SCRIPT_HOST_ARGS,tool) sub -x -y", "@pre $(call RUN_SCRIPT_HOST_ARGS,other) sub -x",
				"@pre $(call RUN_SCRIPT_HOST_ARGS,tool) write -x", "@other $(call RUN_SCRIPT_HOST_ARGS,tool) sub -x", "@echo x",
			} {
				require.ErrorIs(t, checkReadRecipe(p, []string{bad}), ErrReadRecipe, bad)
			}
			require.ErrorIs(t, checkReadRecipe(p, nil), ErrReadRecipe)
		})

		t.Run("固定の引数の無い呼び出しと、空の固定の引数は同じ", func(t *testing.T) {
			t.Parallel()
			b := MakeRule{Target: "t", Entry: "y-check"}
			require.NoError(t, checkReadRecipe(b, []string{"$(call SETUP_RUN,y-check)"}))
			require.NoError(t, checkReadRecipe(b, []string{"$(call SETUP_RUN,y-check,)"}))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		cases := map[string][]string{
			"recipe が無い":            nil,
			"recipe が2行":            {"$(call SETUP_RUN,x-check,)", "@true"},
			"SETUP*_RUN でない呼び出し":    {"$(call RUN_SCRIPT,x-check,)"},
			"入口が違う":                 {`$(call SETUP_RUN,x-delete,-usecase "$(U)"$(if $(filter 1,$(IDS)), -ids))`},
			"固定の引数が違う（-apply を足した）": {`$(call SETUP_RUN,x-check,-usecase "$(U)"$(if $(filter 1,$(IDS)), -ids) -apply)`},
			"後ろの引数を足した（/identity）":  {`$(call SETUP_RUN,x-check,-usecase "$(U)"$(if $(filter 1,$(IDS)), -ids),/identity)`},
		}
		for name, lines := range cases {
			t.Run(name+"なら ErrReadRecipe", func(t *testing.T) {
				t.Parallel()
				require.ErrorIs(t, checkReadRecipe(a, lines), ErrReadRecipe)
			})
		}
	})
}

func Test_splitCallArgs(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			in   string
			want []string
		}{
			{in: "a", want: []string{"a"}},
			{in: "a,", want: []string{"a", ""}},
			{in: "a,b $(if $(filter 1,$(X)), -x),c", want: []string{"a", "b $(if $(filter 1,$(X)), -x)", "c"}},
			{in: `a,"$$V",${B,C}`, want: []string{"a", `"$$V"`, "${B,C}"}},
		}
		for _, tc := range cases {
			t.Run(tc.in+" を分ける", func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, tc.want, splitCallArgs(tc.in))
			})
		}
	})
}

// rulesByClass は、make の名指しの分類のうち、判定が v の target を昇順で返します。
func rulesByClass(v Verdict) []string {
	var out []string
	for _, r := range MakeRules() {
		if r.Claude == v && (v != None || r.read()) {
			out = append(out, r.Target)
		}
	}
	sort.Strings(out)

	return out
}

func Test_MakeRules(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("分類の写しを返し、写しを変えても分類は変わらない", func(t *testing.T) {
			t.Parallel()
			got := MakeRules()
			require.Len(t, got, len(makeRules))
			got[0].Target = "x"
			assert.NotEqual(t, "x", makeRules[0].Target)
		})

		t.Run("読み取りの target は、宣言から独立に書いた50件の期待とちょうど同じ", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, wantReadTargets, rulesByClass(None))
		})

		t.Run("改名の前の名前は分類に無く、今の名前はすべて分類に在る", checkMakeRulesRenamed)

		t.Run("規則なしの ci-trail は、ci-trail を -raw の条件つきで呼ぶ1行に限る", checkMakeRulesCITrail)

		t.Run("名指しの deny は ops-migrate-local-apply だけ", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, []string{"ops-migrate-local-apply"}, rulesByClass(Deny))
		})

		t.Run("確かめずに規則なしにした target は、宣言から独立に書いた期待とちょうど同じ", func(t *testing.T) {
			t.Parallel()
			var got []string
			for _, r := range MakeRules() {
				if r.Claude == None && !r.read() && r.Reason != confirmOnTerminal {
					assert.NotEmpty(t, r.Reason, r.Target)
					got = append(got, r.Target)
				}
			}
			sort.Strings(got)
			assert.Equal(t, wantFreeTargets, got)
		})

		t.Run("確認を端末からだけ読むので規則なしにした target は、宣言から独立に書いた期待とちょうど同じ", func(t *testing.T) {
			t.Parallel()
			var got []string
			for _, r := range MakeRules() {
				if r.Reason == confirmOnTerminal {
					assert.Equal(t, None, r.Claude, r.Target)
					got = append(got, r.Target)
				}
			}
			sort.Strings(got)
			assert.Equal(t, wantTerminalTargets, got)
		})

		t.Run("ask の target は、宣言から独立に書いた期待とちょうど同じ", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, wantAskTargets, rulesByClass(Ask))
		})

		t.Run("setup-service-handoff-check は service-handoff-check を -since の固定の引数で呼ぶ読み取り", checkMakeRulesHandoff)

		t.Run("読み取りの setup- の入口は、bootstrap-check の2つのほか、scripts/aws/setup の入口を名指す", checkMakeRulesReadSetup)
	})
}

// checkMakeRulesRenamed は、Test_MakeRules の「改名の前の名前は分類に無く、今の名前はすべて分類に在る」を確かめます。
func checkMakeRulesRenamed(t *testing.T) {
	t.Parallel()
	byName := map[string]bool{}
	for _, r := range MakeRules() {
		byName[r.Target] = true
	}
	assert.Equal(t, wantRenamed, renamedTargets)
	for old, now := range renamedTargets {
		assert.False(t, byName[old], old)
		assert.True(t, byName[now], now)
	}
}

// checkMakeRulesCITrail は、Test_MakeRules の「規則なしの ci-trail は、ci-trail を -raw の条件つきで呼ぶ1行に限る」を確かめます。
func checkMakeRulesCITrail(t *testing.T) {
	t.Parallel()
	for _, r := range MakeRules() {
		if r.Target == "ci-trail" {
			assert.Equal(t, "release/ci-trail", r.Program)
			assert.Empty(t, r.Sub)
			assert.Contains(t, r.Args, "$(if $(filter 1,$(RAW)), -raw)")
		}
	}
}

// checkMakeRulesHandoff は、Test_MakeRules の「setup-service-handoff-check は service-handoff-check を -since の固定の引数で呼ぶ読み取り」を確かめます。
func checkMakeRulesHandoff(t *testing.T) {
	t.Parallel()
	for _, r := range MakeRules() {
		if r.Target == "setup-service-handoff-check" {
			assert.Equal(t, MakeRule{Target: r.Target, Claude: None, Entry: "service-handoff-check", Args: `-since "$$SETUP_SINCE"`, Reason: r.Reason}, r)
		}
	}
}

// checkMakeRulesReadSetup は、Test_MakeRules の「読み取りの setup- の入口は、bootstrap-check の2つのほか、scripts/aws/setup の入口を名指す」を確かめます。
func checkMakeRulesReadSetup(t *testing.T) {
	t.Parallel()
	for _, r := range MakeRules() {
		if r.Claude != None || !r.read() || !strings.HasPrefix(r.Target, "setup-") {
			continue
		}
		if r.Target == "setup-bootstrap-check-account" || r.Target == "setup-bootstrap-verify" {
			assert.Empty(t, r.Entry, r.Target)
			assert.Equal(t, "aws/bootstrap-check", r.Program, r.Target)
			assert.Equal(t, readBootstrapCheck, r.Reason, r.Target)

			continue
		}
		assert.NotEmpty(t, r.Entry, r.Target)
		assert.True(t, strings.HasPrefix(r.Reason, readSetup), r.Target)
	}
}

// wantFreeTargets は、読み取りと確かめないまま規則なしにした target の期待。
// 本体の一覧から作らない。
var wantFreeTargets = []string{
	"setup-account-baseline-default-vpc-check", "setup-aws-login", "setup-bootstrap-admin-identity-plan", "setup-gh-login",
	"setup-labels-create", "setup-organization-baseline-ec2-report", "setup-organization-baseline-ec2-report-cancel",
	"setup-remove-all",      // remover:line
	"setup-remove-licensed", // remover:line
	"setup-remove-samples",  // remover:line
	"setup-security-tooling-dlq-read", "setup-sso-login",
}

// wantAskTargets は、名指しで ask に残す、実環境と GitHub の設定を変える取り消しにくい書き込みの target の期待。本体の
// 一覧から作らない。
var wantAskTargets = []string{
	"apply-revert", "branch-major", "branch-minor", "branch-patch", "ci-revert-push", "hotfix-patch",
	"ops-migrate-local-outside-request", "ops-migrate-local-plan",
	"setup-bootstrap-admin-identity-init", "setup-branch-protection-apply", "setup-deploy-branch-create",
	"setup-environments-apply", "setup-host-tools-install", "setup-labels-delete-all",
	"setup-ops-notification-us-east-1-retire", "setup-repo", "setup-ruleset-delete-undeclared",
	"setup-vulnerability-reporting-apply", "setup-workflows-enable",
	"tag-line-resume", "tag-major", "tag-minor", "tag-patch", "tag-resume", "tag-version",
}

// wantTerminalTargets は、確認を端末からだけ読むので規則なしにした setup- の書き込みの入口（Confirm の行）の期待。本体の
// 一覧から作らない。recipe が名指した入口を呼ぶことは生成が、入口が書き込みを持つことは scripts/aws/setup の Test_entries が
// 照らす。端末でなければ errNotTerminal で止まり書かないことは、入口の関数ごとのテストが確かめる。
var wantTerminalTargets = []string{
	"setup-account-baseline-default-vpc-delete", "setup-account-baseline-security-contact",
	"setup-audit-evidence-config-replication-retry", "setup-audit-evidence-guardduty-replication-backfill",
	"setup-audit-evidence-guardduty-replication-retry", "setup-bootstrap-anomaly-tag", "setup-bootstrap-contacts",
	"setup-bootstrap-env-secrets", "setup-dns-zone-ksk-activate", "setup-dns-zone-registrar-ds",
	"setup-dns-zone-registrar-ns", "setup-ops-ledger-env-secrets", "setup-ops-notification-resubscribe",
	"setup-organization-baseline-account-ids-restore", "setup-organization-baseline-break-glass-login",
	"setup-organization-baseline-identity-center-principals", "setup-organization-baseline-member-email-update",
	"setup-organization-baseline-member-emails", "setup-organization-baseline-member-env-secrets",
	"setup-organization-baseline-ram-sharing", "setup-organization-baseline-service-access",
	"setup-organization-baseline-stack-instance-region-probe", "setup-organization-baseline-stacksets-access",
	"setup-security-tooling-alarm-notify", "setup-security-tooling-macie-members",
	"setup-security-tooling-retired-regions-disable", "setup-security-tooling-sample-findings",
	"setup-service-handoff-set", "setup-state-backend-output-key-retire",
}

// wantRenamed は、setup- へ改名する前の名前の期待。本体の表から作らない（改名の commit の差分を読んで挙げた）。
var wantRenamed = map[string]string{
	"gh-login":                      "setup-gh-login",
	"create-default-labels":         "setup-labels-create",
	"delete-all-labels":             "setup-labels-delete-all",
	"apply-branch-protection":       "setup-branch-protection-apply",
	"apply-environments":            "setup-environments-apply",
	"apply-vulnerability-reporting": "setup-vulnerability-reporting-apply",
	"create-deploy-branch":          "setup-deploy-branch-create",
	"delete-undeclared-ruleset":     "setup-ruleset-delete-undeclared",
	"enable-workflows":              "setup-workflows-enable",
	"host-tools-install":            "setup-host-tools-install",
	"aws-login":                     "setup-aws-login",
	"init-admin-identity":           "setup-bootstrap-admin-identity-init",
	"plan-admin-identity":           "setup-bootstrap-admin-identity-plan",
	"bootstrap-check-account":       "setup-bootstrap-check-account",
	"sso-login":                     "setup-sso-login",
	"bootstrap-verify":              "setup-bootstrap-verify",
}

// wantReadTargets は、読み取り（規則なし）の target の期待。本体の一覧から作らないのは、分類を外したときにテストが緑の
// まま残らないようにするためである（.makefiles/ の recipe と、それが呼ぶ道具の書き込みの検査を読んで挙げた）。
var wantReadTargets = []string{
	"ci-trail",
	"setup-account-baseline-preflight-check",
	"setup-audit-evidence-config-replication-retry-check",
	"setup-audit-evidence-describe-key-check",
	"setup-audit-evidence-guardduty-replication-backfill-check",
	"setup-audit-evidence-guardduty-replication-retry-check",
	"setup-audit-evidence-guardduty-retire-drain-check",
	"setup-audit-evidence-guardduty-retire-removal-check",
	"setup-audit-evidence-vault-check",
	"setup-audit-evidence-writer-check",
	"setup-bootstrap-check-account",
	"setup-bootstrap-verify",
	"setup-dns-zone-delegation-values",
	"setup-dns-zone-signing-check",
	"setup-finops-preflight-check",
	"setup-ops-ledger-stage2-check",
	"setup-ops-notification-chatbot-role-check",
	"setup-ops-notification-subscriptions-check",
	"setup-ops-notification-workspace-check",
	"setup-organization-baseline-account-quota-check",
	"setup-organization-baseline-break-glass-check",
	"setup-organization-baseline-break-glass-usage-check",
	"setup-organization-baseline-delegated-admin-check",
	"setup-organization-baseline-ec2-defaults-check",
	"setup-organization-baseline-ec2-impact",
	"setup-organization-baseline-ec2-report-check",
	"setup-organization-baseline-guardduty-check",
	"setup-organization-baseline-guardduty-member-check",
	"setup-organization-baseline-identity-center-check",
	"setup-organization-baseline-identity-center-user-check",
	"setup-organization-baseline-inspector-check",
	"setup-organization-baseline-inspector-member-status",
	"setup-organization-baseline-inspector-preflight-check",
	"setup-organization-baseline-inspector-status",
	"setup-organization-baseline-member-accounts-check",
	"setup-organization-baseline-member-emails-check",
	"setup-organization-baseline-organization-check",
	"setup-organization-baseline-output-read-check",
	"setup-organization-baseline-ram-sharing-check",
	"setup-organization-baseline-service-access-check",
	"setup-organization-baseline-stack-instances-check",
	"setup-organization-baseline-stacksets-access-check",
	"setup-security-tooling-access-analyzer-check",
	"setup-security-tooling-aggregator-check",
	"setup-security-tooling-export-check",
	"setup-security-tooling-macie-check",
	"setup-security-tooling-notification-check",
	"setup-security-tooling-retired-regions-check",
	"setup-service-handoff-check",
	"setup-state-backend-output-key-versions",
}

func Test_UnmaskVars(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("ci-trail の RAW と、ID を伏せない読み取り4つと書き込み3つの入口の IDS の写しを返す", func(t *testing.T) {
			t.Parallel()
			got := UnmaskVars()
			assert.Equal(t, map[string][]string{
				"ci-trail":                         {"RAW"},
				"setup-dns-zone-delegation-values": {"IDS"},
				"setup-organization-baseline-member-accounts-check": {"IDS"},
				"setup-organization-baseline-ec2-report-check":      {"IDS"},
				"setup-organization-baseline-ec2-impact":            {"IDS"},
				"setup-organization-baseline-account-ids-restore":   {"IDS"},
				"setup-organization-baseline-ec2-report":            {"IDS"},
				"setup-organization-baseline-ec2-report-cancel":     {"IDS"},
			}, got)
			got["ci-trail"][0] = "X"
			assert.Equal(t, "RAW", unmaskVars["ci-trail"][0])
		})
	})
}

func Test_GuardMakeVerdicts(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("宣言に無い名前は外し、recipe の合わない読み取りは ask、伏せを外す代入は残し、旧名は ask、分類の無い setup- は Codex の分類に倒す", checkGuardMakeVerdictsTree)

		for _, explicit := range []bool{false, true} {
			name := "説明つきの宣言"
			if explicit {
				name = "説明の無い明示の規則"
			}
			t.Run("改名の前の16の名前は、"+name+"でも、それを prerequisite に持つ親でも、今の名前と同じ判定", func(t *testing.T) {
				t.Parallel()
				checkGuardRenamed(t, explicit)
			})
		}
	})
}

// checkGuardRenamed は、改名の前の16の名前を、説明つきの宣言（explicit なら説明の無い明示の規則）で持つ木で、それぞれと
// それを prerequisite に持つ親が、今の名前の判定（取り消しにくい書き込みは ask、ほかは規則なし）になることを確かめます。
func checkGuardRenamed(t *testing.T, explicit bool) {
	t.Helper()
	var b strings.Builder
	b.WriteString(quietDecl + ".PHONY: lint ## 検査\n")
	for old := range wantRenamed {
		if explicit {
			b.WriteString(old + ": ; @true\n")
		} else {
			b.WriteString(".PHONY: " + old + " ## 改名の前\n")
		}
		b.WriteString(".PHONY: parent-" + old + " ## 親\nparent-" + old + ": " + old + "\n")
	}
	info, err := ReadMake(stmtsOf([]mf{{name: "a.mk", content: b.String()}}))
	require.NoError(t, err)
	got, err := GuardMakeVerdicts(info, nil)
	require.NoError(t, err)
	for old := range wantRenamed {
		want := None
		if wantRenamedAsk[old] {
			want = Ask
		}
		assert.Equal(t, want, normalize(got[old].Claude), old)
		assert.Equal(t, want, normalize(got["parent-"+old].Claude), old)
	}
}

// wantRenamedAsk は、改名の前の名前のうち、今の名前が取り消しにくい書き込みとして ask に残るもの。
var wantRenamedAsk = map[string]bool{
	"delete-all-labels": true, "apply-branch-protection": true, "apply-environments": true,
	"apply-vulnerability-reporting": true, "create-deploy-branch": true, "delete-undeclared-ruleset": true,
	"enable-workflows": true, "host-tools-install": true, "init-admin-identity": true,
}

// checkGuardMakeVerdictsTree は、Test_GuardMakeVerdicts の、別の木の宣言の読み方を確かめます。
func checkGuardMakeVerdictsTree(t *testing.T) {
	t.Parallel()
	content := quietDecl + ".PHONY: setup-bootstrap-verify ## 読む\n.PHONY: ci-trail ## 引く\n" +
		".PHONY: setup-dns-zone-signing-check ## 確認\nsetup-dns-zone-signing-check:\n\t$(call SETUP_DNS_RUN,dns-signing-check, -apply)\n" +
		".PHONY: setup-finops-preflight-check ## 確認\nsetup-finops-preflight-check:\n\t$(call SETUP_FINOPS_RUN,finops-preflight-check)\n.PHONY: lint ## 検査\n" +
		".PHONY: setup-service-handoff-check ## 確認\n.PHONY: setup-new-entry ## 新しい\n.PHONY: ci-apply-dev ## [CI] apply\n" +
		".PHONY: setup-organization-baseline-member-accounts-check ## 確認\n.PHONY: setup-organization-baseline-ec2-report ## 書く\n" +
		".PHONY: enable-workflows ## 改名の前\n.PHONY: parent ## 親\nparent: setup-organization-baseline-member-accounts-check\n" +
		"setup-organization-baseline-ec2-report-cancel: ; @true\ngh-login: ; @true\n.PHONY: parent-of-old ## 親\nparent-of-old: gh-login\n" +
		".PHONY: parent-of-cancel ## 親\nparent-of-cancel: setup-organization-baseline-ec2-report-cancel\n"
	info, err := ReadMake(stmtsOf([]mf{{name: "a.mk", content: content}}))
	require.NoError(t, err)
	trail := MakeRules()[0]
	for _, r := range MakeRules() {
		if r.Target == "ci-trail" {
			trail = r
		}
	}
	recipes := map[string][]string{
		"setup-dns-zone-signing-check":                      {"$(call SETUP_DNS_RUN,dns-signing-check, -apply)"},
		"setup-finops-preflight-check":                      {"$(call SETUP_FINOPS_RUN,finops-preflight-check)"},
		"setup-service-handoff-check":                       {`$(call SETUP_HANDOFF_RUN,service-handoff-check,-since "$$SETUP_SINCE")`},
		"ci-trail":                                          {trail.Recipe()},
		"setup-organization-baseline-member-accounts-check": {`$(call SETUP_RUN,member-accounts-check,-usecase "$(SETUP_USECASE)"$(if $(filter 1,$(IDS)), -ids))`, "@true"},
	}
	got, err := GuardMakeVerdicts(info, recipes)
	require.NoError(t, err)
	assert.Equal(t, MakeVerdict{Claude: None, Unmask: []string{"RAW"}}, got["ci-trail"])
	assert.Equal(t, MakeVerdict{Claude: None, Unmask: []string{"IDS"}}, got["setup-organization-baseline-member-accounts-check"], "recipe が合わなくても IDS の deny は残る")
	assert.Equal(t, MakeVerdict{Claude: None, Unmask: []string{"IDS"}}, got["parent"], "親にも届く")
	assert.Equal(t, MakeVerdict{Claude: None, Unmask: []string{"IDS"}}, got["setup-organization-baseline-ec2-report"])
	assert.Equal(t, MakeVerdict{Claude: Ask}, got["enable-workflows"], "今の名前が ask の旧名は ask")
	assert.Equal(t, MakeVerdict{Claude: None, Unmask: []string{"IDS"}}, got["setup-organization-baseline-ec2-report-cancel"], "説明の無い明示の規則にも伏せの解除が効く")
	assert.Equal(t, MakeVerdict{Claude: None, Unmask: []string{"IDS"}}, got["parent-of-cancel"], "伏せの解除は親へ届く")
	assert.Equal(t, MakeVerdict{Claude: Deny}, got["ci-apply-dev"])
	for _, n := range []string{
		"setup-bootstrap-verify", "setup-dns-zone-signing-check", "setup-new-entry", "gh-login", "parent-of-old",
	} {
		assert.NotContains(t, got, n, "recipe の合わない読み取り・分類の無い setup-・今の名前が規則なしの旧名は規則なし")
	}
	for _, n := range []string{"setup-finops-preflight-check", "setup-service-handoff-check", "lint"} {
		assert.NotContains(t, got, n)
	}
}

func Test_UnlistedVerdict(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := map[string]Verdict{
			"setup-example-x": None, "ci-apply-x": Deny, "ci-x": None, "ci-unlock-x": Ask, "enable-workflows": Ask,
			"bootstrap-verify": None, "host-tools-install": Ask, "no-such": None, "lint": None,
		}
		for name, want := range cases {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, want, UnlistedVerdict(name))
			})
		}
	})
}

func Test_patternTargets(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("`%` を含む規則の target を返し、target 固有の変数の代入は数えない", func(t *testing.T) {
			t.Parallel()
			content := quietDecl + "setup-x-%: export A = 1\nsetup-y-%: ; @true\n%-lint: x\n.PHONY: a ## a\n"
			assert.Equal(t, []string{"ai-%", "setup-y-%", "%-lint"}, patternTargets(stmtsOf([]mf{{name: "a.mk", content: content}})))
		})
	})
}

func Test_overlapsClassified(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := map[string]bool{
			"setup-%": true, "setup-x-%": true, "set%": true, "%": true, "%-lint": true, "ci-%": true, "ci-apply-%-x": true, "c%": true,
			"ai-%": false, "tf-%": false, "check-set-passed/%": false,
		}
		for pat, want := range cases {
			t.Run(pat, func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, want, overlapsClassified(pat))
			})
		}
	})
}

func Test_checkClassified(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("setup- の宣言と規則がすべて名指され、重なるパターンが無ければ通る", func(t *testing.T) {
			t.Parallel()
			info, err := ReadMake(stmtsOf([]mf{{name: "a.mk", content: quietDecl + ".PHONY: setup-a ## a\nsetup-a: lint\n.PHONY: lint ## x\n"}}))
			require.NoError(t, err)
			require.NoError(t, checkClassified(info, map[string]MakeRule{"setup-a": {Target: "setup-a", Claude: Ask}}))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, content := range map[string]string{
			"宣言の無い setup- の target": ".PHONY: setup-a ## a\n",
			"宣言の無い明示の setup- の規則":   "setup-b: ; @true\n",
			"setup- に重なるパターン規則":     "setup-b-%: ; @true\n",
		} {
			t.Run(name+"は ErrUnclassified", func(t *testing.T) {
				t.Parallel()
				info, err := ReadMake(stmtsOf([]mf{{name: "a.mk", content: quietDecl + ".PHONY: lint ## x\n" + content}}))
				require.NoError(t, err)
				require.ErrorIs(t, checkClassified(info, nil), ErrUnclassified)
			})
		}
	})
}

func Test_MakeRule_Recipe(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, "$(call SETUP_RUN,x-check)", MakeRule{Entry: "x-check"}.Recipe())
		assert.Equal(t, `$(call SETUP_RUN,x-check,-usecase "$(U)")`, MakeRule{Entry: "x-check", Args: `-usecase "$(U)"`}.Recipe())
		assert.Equal(t, "@pre $(call RUN_SCRIPT_HOST_ARGS,tool) sub -x", MakeRule{Program: "tool", Pre: "@pre ", Sub: "sub", Args: " -x"}.Recipe())
		assert.Equal(t, "$(call RUN_SCRIPT_HOST_ARGS,tool) -x", MakeRule{Program: "tool", Args: " -x"}.Recipe())
		assert.Empty(t, MakeRule{Claude: Ask}.Recipe())
	})
}

func Test_makeVerdicts(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("strict でなければ、宣言に無い分類を外し、分類の無い setup- を誤りにしない", func(t *testing.T) {
			t.Parallel()
			info, err := ReadMake(stmtsOf([]mf{{name: "a.mk", content: quietDecl + ".PHONY: setup-new ## x\n"}}))
			require.NoError(t, err)
			got, err := makeVerdicts(info, nil, []MakeRule{{Target: "setup-gone", Claude: Ask}}, nil, false)
			require.NoError(t, err)
			assert.Empty(t, got, "分類の無い setup- は規則なし")
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("strict なら、宣言に無い分類は ErrUnknownName、分類の無い setup- は ErrUnclassified", func(t *testing.T) {
			t.Parallel()
			info, err := ReadMake(stmtsOf([]mf{{name: "a.mk", content: quietDecl + ".PHONY: setup-new ## x\n"}}))
			require.NoError(t, err)
			_, err = makeVerdicts(info, nil, []MakeRule{{Target: "setup-new", Claude: Ask}, {Target: "setup-gone", Claude: Ask}}, nil, true)
			require.ErrorIs(t, err, ErrUnknownName)
			_, err = makeVerdicts(info, nil, nil, nil, true)
			require.ErrorIs(t, err, ErrUnclassified)
		})
	})
}

func Test_trimDotSlash(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for in, want := range map[string]string{"./a": "a", ".//./a": "a", "a/b": "a/b", ".a": ".a", "./": ""} {
			t.Run(in, func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, want, trimDotSlash(in))
			})
		}
	})
}

func Test_ruleVerdict(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := map[string]Verdict{
			"setup-branch-protection-apply": Ask,
			"setup-gh-login":                None,
			"ops-migrate-local-apply":       Deny,
			"ci-unlock-dev-workload":        Ask,
			"ci-gate":                       None,
			"lint":                          None,
		}
		for name, want := range cases {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, want, ruleVerdict(name))
			})
		}
	})
}

func Test_MakeRule_recipe(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		assert.True(t, MakeRule{Entry: "x"}.recipe())
		assert.True(t, MakeRule{Entry: "x", Confirm: true}.recipe(), "Confirm の行も recipe を照らす")
		assert.False(t, MakeRule{Claude: None, Reason: "r"}.recipe())
	})
}

func Test_MakeRule_read(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		assert.False(t, MakeRule{Entry: "x", Confirm: true}.read(), "Confirm の行は読み取りでない")
		assert.True(t, MakeRule{Entry: "x"}.read())
		assert.True(t, MakeRule{Program: "x"}.read())
		assert.False(t, MakeRule{Claude: None, Reason: "r"}.read(), "入口を名指さない規則なしは読み取りでない")
	})
}

func Test_validateMakeRule(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, validateMakeRule(MakeRule{Target: "x", Claude: Ask}))
		require.NoError(t, validateMakeRule(MakeRule{Target: "x", Claude: None, Entry: "e", Reason: "r"}))
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, validateMakeRule(MakeRule{Claude: Ask}), ErrTable, "target が無い")
		require.ErrorIs(t, validateMakeRule(MakeRule{Target: "x", Claude: None, Confirm: true, Reason: confirmOnTerminal}), ErrTable, "入口の無い Confirm")
	})
}

func Test_validateMakePrefixes(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, validateMakePrefixes(makePrefixes))
		require.NoError(t, validateMakePrefixes(nil))
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, validateMakePrefixes([]MakePrefix{{Prefix: "a-", Claude: Ask, Reason: "r"}, {Prefix: "a-", Claude: Deny, Reason: "r"}}), ErrTable, "重複")
		require.ErrorIs(t, validateMakePrefixes([]MakePrefix{{Prefix: "a-", Claude: None, Reason: "r"}}), ErrTable, "規則なしの接頭辞")
	})
}
