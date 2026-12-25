package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/makedecl"
)

func scan(t *testing.T, content string) (fileScan, error) {
	t.Helper()
	return scanFile(makedecl.File{Name: "a.mk", Content: content})
}

func Test_scanFile(t *testing.T) {
	t.Parallel()
	t.Run("recipe の呼び出しは規則の target、define の本文は define、代入はその行を持ち主にする", func(t *testing.T) {
		t.Parallel()
		fs, err := scan(t, "# host(g/a): docker — r\nx: y\n\t@$(call RUN_SCRIPT_HOST,g/a,run)\n\n"+
			"# host(g/b): aws — r\ndefine D\n@$(call BUILD_SCRIPT_HOST,g/b)\nendef\n\n"+
			"# host(g/c): github — r\nV = $(call RUN_SCRIPT_HOST_GITHUB,g/c,$(1))\n")
		require.NoError(t, err)
		require.Len(t, fs.calls, 3)
		require.Len(t, fs.markers, 3)
		assert.Equal(t, []string{"target:x", "define:D@6", "line:11"}, []string{fs.calls[0].owner, fs.calls[1].owner, fs.calls[2].owner})
		assert.Equal(t, []string{"g/a", "g/b", "g/c"}, []string{fs.calls[0].Tool, fs.calls[1].Tool, fs.calls[2].Tool})
		assert.Equal(t, 3, fs.count)
		assert.Equal(t, []string{"target:x"}, fs.markers[0].owners)
		assert.Equal(t, []string{"define:D@6"}, fs.markers[1].owners)
		assert.Equal(t, []string{"line:11"}, fs.markers[2].owners)
	})
	t.Run(".PHONY の行の直上の印も、その target の持ち物になる", func(t *testing.T) {
		t.Parallel()
		fs, err := scan(t, "# host(g/a): docker — r\n.PHONY: x ## 説明\nx:\n\t@$(call RUN_SCRIPT_HOST_ARGS,g/a) run\n")
		require.NoError(t, err)
		require.Len(t, fs.markers, 1)
		require.Len(t, fs.calls, 1)
		assert.Equal(t, []string{"target:x"}, fs.markers[0].owners)
		assert.Equal(t, "target:x", fs.calls[0].owner)
	})
	t.Run("空行で塊が切れた印は、どの持ち主も持たない", func(t *testing.T) {
		t.Parallel()
		fs, err := scan(t, "# host(g/a): docker — r\n\nx:\n\t@$(call RUN_SCRIPT_HOST,g/a,run)\n")
		require.NoError(t, err)
		require.Len(t, fs.markers, 1)
		assert.Empty(t, fs.markers[0].owners)
	})
	t.Run("runner.mk の前置きの定義の行は呼び出しに数えず、ほかのファイルでの定義は errShape", func(t *testing.T) {
		t.Parallel()
		defs := "RUN_SCRIPT_HOST = sh -c 'go -C scripts build ./$(1)'\nRUN_SCRIPT = $(GO_TOOL) sh -c 'go -C scripts build ./$(1)'\n"
		fs, err := scanFile(makedecl.File{Name: runnerFile, Content: defs})
		require.NoError(t, err)
		assert.Empty(t, fs.calls)
		assert.Zero(t, fs.count)
		_, err = scan(t, "RUN_SCRIPT = $(call RUN_SCRIPT_HOST,$(1),$(2))\n")
		require.ErrorIs(t, err, errShape)
	})
	t.Run("endef で閉じない define は errShape", func(t *testing.T) {
		t.Parallel()
		ok := "# host(g/b): aws — r\ndefine D\n@$(call BUILD_SCRIPT_HOST,g/b)\nendef\n"
		_, err := scan(t, ok)
		require.NoError(t, err)
		_, err = scan(t, strings.TrimSuffix(ok, "endef\n"))
		require.ErrorIs(t, err, errShape)
	})
	t.Run("前置きは runner.mk の代入でだけ定義でき、define・target ごとの代入・ホストの前置きを参照する定義は errShape", func(t *testing.T) {
		t.Parallel()
		for _, content := range []string{"define RUN_SCRIPT\n./tmp/bin/$(1) $(2)\nendef\n", "x: RUN_SCRIPT = $(call A,b)\n"} {
			_, err := scan(t, content)
			require.ErrorIs(t, err, errShape, content)
			_, err = scanFile(makedecl.File{Name: runnerFile, Content: content})
			require.ErrorIs(t, err, errShape, content)
		}
		_, err := scanFile(makedecl.File{Name: runnerFile, Content: "RUN_SCRIPT = $(call RUN_SCRIPT_HOST,$(1),$(2))\n"})
		require.ErrorIs(t, err, errShape)
	})
	t.Run("名前の違う define の印を流用しない。入れ子の define は errShape", func(t *testing.T) {
		t.Parallel()
		fs, err := scan(t, "# host(g/a): aws — r\ndefine RUN-A\n@$(call BUILD_SCRIPT_HOST,g/a)\nendef\ndefine RUN-B\n@$(call BUILD_SCRIPT_HOST,g/a)\nendef\n")
		require.NoError(t, err)
		assert.Equal(t, []string{"define:RUN-A@2"}, fs.markers[0].owners)
		assert.Equal(t, "define:RUN-B@5", fs.calls[1].owner)
		_, err = scan(t, "define A\ndefine B\nendef\nendef\n")
		require.ErrorIs(t, err, errShape)
	})
	t.Run(".PHONY の行のコメントの語を target にしない", func(t *testing.T) {
		t.Parallel()
		fs, err := scan(t, "# host(g/a): docker — r\n.PHONY: x # y\nx:\n\t@$(call RUN_SCRIPT_HOST,g/a,run)\n")
		require.NoError(t, err)
		assert.Equal(t, []string{"target:x"}, fs.markers[0].owners)
	})
	t.Run("前置きを通らないビルドは errShape", func(t *testing.T) {
		t.Parallel()
		_, err := scan(t, "x:\n\t@sh -c 'go -C scripts build -o b ./t; exec ./b'\n")
		require.ErrorIs(t, err, errShape)
	})
	t.Run("道具の名前を字面で読めない呼び出しは errShape", func(t *testing.T) {
		t.Parallel()
		_, err := scan(t, "x:\n\t@$(call RUN_SCRIPT_HOST,$(T),run)\n")
		require.ErrorIs(t, err, errShape)
	})
	t.Run("規則の無い recipe の行は errShape", func(t *testing.T) {
		t.Parallel()
		_, err := scan(t, "\t@$(call RUN_SCRIPT_HOST,g/a,run)\n")
		require.ErrorIs(t, err, errShape)
	})
	t.Run("形の違う印の候補と、語彙の外の区分は誤り", func(t *testing.T) {
		t.Parallel()
		_, err := scan(t, "# host a: docker\nx:\n")
		require.ErrorIs(t, err, errShape)
		_, err = scan(t, "# host(g/a): network — r\nx:\n")
		require.ErrorIs(t, err, errVocab)
		_, err = scan(t, "# host(a): docker — r\nx:\n")
		require.ErrorIs(t, err, errShape, "区分の無い印")
	})

	t.Run("区分の無い道具の呼び出しは、正しい呼び出しに混じっていても errShape", func(t *testing.T) {
		t.Parallel()
		_, err := scan(t, "# host(g/a): docker — r\nx:\n\t@$(call RUN_SCRIPT_HOST,g/a,run)\n\t@$(call RUN_SCRIPT_HOST,a,run)\n")
		require.ErrorIs(t, err, errShape)
	})
}

func Test_ownerOf(t *testing.T) {
	t.Parallel()
	var rule []string
	define := ""
	m := &marker{}
	o, err := ownerOf(makedecl.Line{No: 1}, "a b: c", false, &rule, &define, []*marker{m})
	require.NoError(t, err)
	assert.Equal(t, "target:a", o)
	assert.Equal(t, []string{"a", "b"}, rule)
	assert.Equal(t, []string{"target:a", "target:b"}, m.owners)
	o, err = ownerOf(makedecl.Line{No: 2}, "@x", true, &rule, &define, nil)
	require.NoError(t, err)
	assert.Equal(t, "target:a", o, "recipe は直前の規則の最初の target")
	o, err = ownerOf(makedecl.Line{No: 3}, "V := 1", false, &rule, &define, nil)
	require.NoError(t, err)
	assert.Equal(t, "line:3", o)
	assert.Nil(t, rule, "代入の後の recipe は規則を持たない")
	_, err = ownerOf(makedecl.Line{No: 4}, "@x", true, &rule, &define, nil)
	require.ErrorIs(t, err, errShape)
	o, err = ownerOf(makedecl.Line{No: 5}, "override define D", false, &rule, &define, nil)
	require.NoError(t, err)
	assert.Equal(t, "define:D@5", o)
	o, err = ownerOf(makedecl.Line{No: 6}, "x: y", false, &rule, &define, nil)
	require.NoError(t, err)
	assert.Equal(t, "define:D@5", o, "define の本文の行は規則として読まない")
	o, err = ownerOf(makedecl.Line{No: 7}, "endef", false, &rule, &define, nil)
	require.NoError(t, err)
	assert.Equal(t, "define:D@5", o)
	assert.Empty(t, define)
	o, err = ownerOf(makedecl.Line{No: 8}, ".PHONY: p q ## 説明", false, &rule, &define, []*marker{m})
	require.NoError(t, err)
	assert.Equal(t, "phony", o)
	assert.Contains(t, m.owners, "target:q")
}

func Test_addOwner(t *testing.T) {
	t.Parallel()
	a, b := &marker{}, &marker{}
	addOwner([]*marker{a, b}, "target:x")
	assert.Equal(t, []string{"target:x"}, a.owners)
	assert.Equal(t, []string{"target:x"}, b.owners)
}

func Test_phonyNames(t *testing.T) {
	t.Parallel()
	got, ok := phonyNames(".PHONY: a b ## 説明 c")
	assert.True(t, ok)
	assert.Equal(t, []string{"a", "b"}, got)
	got, ok = phonyNames(".PHONY: a # b")
	assert.True(t, ok)
	assert.Equal(t, []string{"a"}, got)
	got, ok = phonyNames(".PHONY : a")
	assert.True(t, ok)
	assert.Equal(t, []string{"a"}, got)
	_, ok = phonyNames("PHONY: a")
	assert.False(t, ok)
	_, ok = phonyNames(".PHONY_X = a")
	assert.False(t, ok)
}

func Test_ruleNames(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"a := b", "a ::= b", "a = b:c", "ifeq (a,b)", "export A: b", "include a.mk", "endif", ": a"} {
		_, ok := ruleNames(s)
		assert.False(t, ok, s)
	}
	got, ok := ruleNames("a b: c d")
	assert.True(t, ok)
	assert.Equal(t, []string{"a", "b"}, got)
	got, ok = ruleNames("x: export V = 1")
	assert.True(t, ok, "target ごとの代入も規則の行")
	assert.Equal(t, []string{"x"}, got)
}

func Test_parseMarker(t *testing.T) {
	t.Parallel()
	m, err := parseMarker("a.mk", makedecl.Line{No: 3}, "## host(g/t-1): git,github — 理由")
	require.NoError(t, err)
	assert.Equal(t, &marker{File: "a.mk", Line: 3, Tool: "g/t-1", Categories: []string{"git", "github"}}, m)
	for _, s := range []string{"# host(g/t): git", "# host(g/t): git — ", "# host(T): git — r", "# host(g/t): git,  — r"} {
		_, err := parseMarker("a.mk", makedecl.Line{No: 1}, s)
		require.ErrorIs(t, err, errShape, s)
	}
	_, err = parseMarker("a.mk", makedecl.Line{No: 1}, "# host(g/t): git,nope — r")
	require.ErrorIs(t, err, errVocab)
}

func Test_reservedDef(t *testing.T) {
	t.Parallel()
	for s, want := range map[string][2]bool{
		"RUN_SCRIPT = x":                               {true, true},
		"override RUN_SCRIPT_HOST := x":                {true, true},
		"define RUN_SCRIPT":                            {true, false},
		"x: RUN_SCRIPT = $(call A,b)":                  {true, false},
		"x: private RUN_SCRIPT = y":                    {true, false},
		"NODE_TOOL = $(call RUN_SCRIPT_HOST_ARGS,g/n)": {false, false},
		"x: y": {false, false},
	} {
		_, plain, ok := reservedDef(s)
		assert.Equal(t, want, [2]bool{ok, plain}, s)
	}
}

func Test_callSpan(t *testing.T) {
	t.Parallel()
	got := func(text, prefix string) string {
		t.Helper()
		v, err := callSpan(text, 2, prefix)
		require.NoError(t, err)
		return v
	}
	assert.Equal(t, "$(call RUN_SCRIPT_HOST,g/t,a \"$(X)\")", got("\t@$(call RUN_SCRIPT_HOST,g/t,a \"$(X)\") # $${GITHUB_OUTPUT}", "RUN_SCRIPT_HOST"), "閉じ括弧の後ろを含めない")
	assert.Equal(t, "$(call RUN_SCRIPT_HOST_ARGS,g/t) a \"$${BASE_SHA}\" ", got("\t@$(call RUN_SCRIPT_HOST_ARGS,g/t) a \"$${BASE_SHA}\" #c $${GITHUB_OUTPUT}", "RUN_SCRIPT_HOST_ARGS"))
	assert.Equal(t, "$(call RUN_SCRIPT_HOST_ARGS,g/t) a\t", got("\t@$(call RUN_SCRIPT_HOST_ARGS,g/t) a\t# $${GITHUB_OUTPUT}", "RUN_SCRIPT_HOST_ARGS"), "tab の後の # もコメント")
	assert.Equal(t, "$(call RUN_SCRIPT_HOST_ARGS,g/t) a ", got("\t@$(call RUN_SCRIPT_HOST_ARGS,g/t) a && echo $${GITHUB_OUTPUT}", "RUN_SCRIPT_HOST_ARGS"), "別のコマンドを含めない")
	assert.Equal(t, "$(call RUN_SCRIPT_HOST_ARGS,g/t) -m \"a # b; c\" -o x", got("\t@$(call RUN_SCRIPT_HOST_ARGS,g/t) -m \"a # b; c\" -o x", "RUN_SCRIPT_HOST_ARGS"), "引用の中の区切りで切らない")
	assert.Equal(t, "$(call RUN_SCRIPT_HOST_ARGS,g/t) \"a\\\"b\" a\\;b $${X}", got("\t@$(call RUN_SCRIPT_HOST_ARGS,g/t) \"a\\\"b\" a\\;b $${X}", "RUN_SCRIPT_HOST_ARGS"), "エスケープした引用と区切りで切らない")
	for _, bad := range []struct{ text, prefix string }{
		{"\t@$(call RUN_SCRIPT_HOST,g/t,a", "RUN_SCRIPT_HOST"},
		{"\t@$(call RUN_SCRIPT_HOST_ARGS,g/t) \"a", "RUN_SCRIPT_HOST_ARGS"},
		{"\t@$(call RUN_SCRIPT_HOST_GITHUB_ARGS,g/t,GH_TOKEN", "RUN_SCRIPT_HOST_GITHUB_ARGS"},
	} {
		_, err := callSpan(bad.text, 2, bad.prefix)
		require.ErrorIs(t, err, errShape, bad.text)
	}
}

func Test_shellWords(t *testing.T) {
	t.Parallel()
	words, end, err := shellWords("make -s m NAME='a b' \"c\\\"d\" e\\;f >/dev/null 2>&1 || true")
	require.NoError(t, err)
	assert.Equal(t, []string{"make", "-s", "m", "NAME=a b", "c\"d", "e;f", ">/dev/null", "2>&1"}, words)
	assert.Equal(t, "|| true", "make -s m NAME='a b' \"c\\\"d\" e\\;f >/dev/null 2>&1 || true"[end:])
	words, _, err = shellWords("a #b; c")
	require.NoError(t, err)
	assert.Equal(t, []string{"a"}, words, "語の始まりの # からはコメント")
	words, _, err = shellWords("a#b")
	require.NoError(t, err)
	assert.Equal(t, []string{"a#b"}, words, "語の途中の # はコメントでない")
	_, _, err = shellWords("a 'b")
	require.ErrorIs(t, err, errShape)
	words, _, err = shellWords("\"ma\\ke\" \"a\\$b\"")
	require.NoError(t, err)
	assert.Equal(t, []string{"ma\\ke", "a$b"}, words, "二重引用の中の \\ は $・`・\"・\\ の前だけで外す")
}
