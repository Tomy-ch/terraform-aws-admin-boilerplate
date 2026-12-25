package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/makedecl"
)

func parseSrc(t *testing.T, src string) *ast.File {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), "a.go", src, 0)
	require.NoError(t, err)
	return f
}

// firstNode は、f の中で最初に見つかる型 T の節を返します。
func firstNode[T ast.Node](t *testing.T, f *ast.File) T {
	t.Helper()
	var found T
	ok := false
	ast.Inspect(f, func(n ast.Node) bool {
		if x, is := n.(T); is && !ok {
			found, ok = x, true
		}
		return !ok
	})
	require.True(t, ok)
	return found
}

func Test_parsePkg(t *testing.T) {
	t.Parallel()
	t.Run("一覧のファイルを順に読む", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "a.go"), []byte(plainSrc), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "b.go"), []byte(dockerSrc), 0o600))
		files, err := parsePkg(token.NewFileSet(), pkgFiles{Dir: dir, Files: []string{"a.go", "b.go"}})
		require.NoError(t, err)
		assert.Len(t, files, 2)
	})
	t.Run("読めないファイルがあれば errShape", func(t *testing.T) {
		t.Parallel()
		_, err := parsePkg(token.NewFileSet(), pkgFiles{Dir: t.TempDir(), Files: []string{"missing.go"}})
		require.ErrorIs(t, err, errShape)
	})
}

func Test_facts_addFile(t *testing.T) {
	t.Parallel()
	f := parseSrc(t, "package p\nimport (\n\t\"os\"\n\t\"os/exec\"\n)\nfunc g() { _ = exec.Command(bin, \"run\"); _ = os.Stdin }\n")
	var fa facts
	fa.addFile(f, map[string]string{"bin": "docker"})
	assert.Equal(t, []string{"os", "os/exec"}, fa.imports)
	assert.Equal(t, []string{"docker", "run"}, fa.callArgs)
	assert.True(t, fa.stdin)
}

func Test_facts_addNode(t *testing.T) {
	t.Parallel()
	t.Run("文字列の字面は substrs に足す", func(t *testing.T) {
		t.Parallel()
		var fa facts
		fa.addNode(&ast.BasicLit{Kind: token.STRING, Value: `"x"`}, "os", nil, nil)
		assert.Equal(t, []string{"x"}, fa.substrs)
	})
	t.Run("os.Stdin の参照で stdin を立て、ほかの節は何も足さない", func(t *testing.T) {
		t.Parallel()
		var fa facts
		fa.addNode(firstNode[*ast.SelectorExpr](t, parseSrc(t, "package p\nvar _ = os.Stdin\n")), "os", nil, nil)
		assert.True(t, fa.stdin)
		var other facts
		other.addNode(&ast.Ident{Name: "x"}, "os", nil, nil)
		assert.Equal(t, facts{}, other)
	})
	t.Run("呼び出しは引数を callArgs に足す", func(t *testing.T) {
		t.Parallel()
		var fa facts
		fa.addNode(firstNode[*ast.CallExpr](t, parseSrc(t, "package p\nvar _ = f(\"a\")\n")), "os", nil, nil)
		assert.Equal(t, []string{"a"}, fa.callArgs)
	})
}

func Test_facts_addCall(t *testing.T) {
	t.Parallel()
	f := parseSrc(t, "package p\nimport \"os\"\nvar _ = os.Getenv(\"NEEDS\", k, 1)\n")
	var fa facts
	fa.addCall(firstNode[*ast.CallExpr](t, f), "os", paramFields(f), map[string]string{"k": "v"})
	assert.Equal(t, []string{"NEEDS", "v"}, fa.callArgs, "字面と定数の引数だけを数える")
	assert.Equal(t, []string{"NEEDS"}, fa.envReads)
	var none facts
	none.addCall(firstNode[*ast.CallExpr](t, parseSrc(t, "package p\nvar _ = os.Getenv(name)\n")), "os", nil, nil)
	assert.Empty(t, none.envReads, "環境の読み出しの第1引数が字面でなければ数えない")
}

func Test_callArgValue(t *testing.T) {
	t.Parallel()
	v, ok := callArgValue(&ast.BasicLit{Kind: token.STRING, Value: `"git"`}, nil)
	assert.True(t, ok)
	assert.Equal(t, "git", v)
	v, ok = callArgValue(&ast.Ident{Name: "bin"}, map[string]string{"bin": "docker"})
	assert.True(t, ok)
	assert.Equal(t, "docker", v)
	_, ok = callArgValue(&ast.Ident{Name: "x"}, nil)
	assert.False(t, ok)
}

func Test_osStdin(t *testing.T) {
	t.Parallel()
	sel := firstNode[*ast.SelectorExpr](t, parseSrc(t, "package p\nvar _ = os.Stdin\n"))
	assert.True(t, osStdin(sel, "os"))
	assert.False(t, osStdin(sel, ""), "os を import しないファイルでは数えない")
	assert.False(t, osStdin(sel, "sysos"))
	assert.False(t, osStdin(firstNode[*ast.SelectorExpr](t, parseSrc(t, "package p\nvar _ = os.Args\n")), "os"))
}

func Test_addStringConsts(t *testing.T) {
	t.Parallel()
	f := parseSrc(t, "package p\nconst (\n\tA = \"a\"\n\tB, C = \"b\", 1\n\tD, E = \"d\"\n)\nvar V = \"v\"\n")
	out := map[string]string{}
	for _, d := range f.Decls {
		addStringConsts(out, d)
	}
	assert.Equal(t, map[string]string{"A": "a", "B": "b"}, out, "変数と、名前と値の数が合わない宣言は数えない")
}

func Test_checker_call(t *testing.T) {
	t.Parallel()
	newChecker := func() *checker {
		return &checker{tools: map[string]facts{"g/dk": {callArgs: []string{"docker"}}}, seen: map[string]bool{}, usedExempt: map[[3]string]bool{}}
	}
	c := call{File: "a.mk", Line: 3, Tool: "g/dk", owner: "target:a", Prefix: "RUN_SCRIPT_HOST_GITHUB"}
	t.Run("持ち主の印が無ければ errUnmarked", func(t *testing.T) {
		t.Parallel()
		ck := newChecker()
		ck.call(c, nil)
		require.Len(t, ck.errs, 1)
		assert.ErrorIs(t, ck.errs[0], errUnmarked)
	})
	t.Run("印を使われたことにし、GITHUB の前置きに github の区分が無ければ errGitHub", func(t *testing.T) {
		t.Parallel()
		ck := newChecker()
		m := &marker{File: "a.mk", Tool: "g/dk", Categories: []string{"docker"}, owners: []string{"target:a"}}
		ck.call(c, []*marker{m})
		assert.True(t, m.used)
		require.Len(t, ck.errs, 1)
		assert.ErrorIs(t, ck.errs[0], errGitHub)
	})
}

func Test_checker_category(t *testing.T) {
	t.Parallel()
	c := call{File: "a.mk", Line: 3, Tool: "g/dk", owner: "target:help", targets: []string{"help"}}
	m := &marker{File: "a.mk", Line: 1, Tool: "g/dk"}
	t.Run("証拠の欠けは同じ印・区分・target につき1度だけ errEvidence", func(t *testing.T) {
		t.Parallel()
		ck := &checker{tools: map[string]facts{}, seen: map[string]bool{}, usedExempt: map[[3]string]bool{}}
		ck.category(c, m, "aws")
		ck.category(c, m, "aws")
		require.Len(t, ck.errs, 1)
		assert.ErrorIs(t, ck.errs[0], errEvidence)
	})
	t.Run("表の組に当たれば証拠を問わず、使われたことにする", func(t *testing.T) {
		t.Parallel()
		ck := &checker{tools: map[string]facts{}, seen: map[string]bool{}, usedExempt: map[[3]string]bool{},
			exempts: map[[2]string]exemption{{"g/dk", "help"}: {Categories: []string{"terminal"}}}}
		ck.category(c, m, "terminal")
		assert.Empty(t, ck.errs)
		assert.True(t, ck.usedExempt[[3]string{"g/dk", "help", "terminal"}])
	})
}

func Test_markersFor(t *testing.T) {
	t.Parallel()
	c := call{File: "a.mk", Tool: "g/dk", owner: "target:a"}
	hit := &marker{File: "a.mk", Tool: "g/dk", owners: []string{"target:b", "target:a"}}
	ms := []*marker{
		hit,
		{File: "b.mk", Tool: "g/dk", owners: []string{"target:a"}},
		{File: "a.mk", Tool: "g/x", owners: []string{"target:a"}},
		{File: "a.mk", Tool: "g/dk", owners: []string{"target:b"}},
	}
	assert.Equal(t, []*marker{hit}, markersFor(c, ms))
	assert.Empty(t, markersFor(c, nil))
}

func Test_callHasEvidence(t *testing.T) {
	t.Parallel()
	docker := facts{callArgs: []string{"docker"}}
	assert.True(t, callHasEvidence(call{}, docker, nil, "docker"))
	assert.False(t, callHasEvidence(call{}, docker, nil, "aws"))
	assert.True(t, callHasEvidence(call{targets: []string{"a"}}, facts{}, []string{"a"}, agentHook))
	assert.False(t, callHasEvidence(call{targets: []string{"a", "b"}}, facts{}, []string{"a"}, agentHook), "どの target も hook が呼ぶことを要する")
	assert.False(t, callHasEvidence(call{}, facts{}, []string{"a"}, agentHook), "target の無い呼び出しは hook で呼ばれない")
	assert.True(t, callHasEvidence(call{text: `"$${BASE_SHA}" "$${GITHUB_OUTPUT}"`}, facts{}, nil, "ci-runner"))
	assert.False(t, callHasEvidence(call{}, facts{envReads: []string{"GITHUB_OUTPUT"}}, nil, "ci-runner"))
}

func Test_fileScanner_line(t *testing.T) {
	t.Parallel()
	t.Run("印の後の規則の行と recipe の呼び出しを読み、空行で塊を切る", func(t *testing.T) {
		t.Parallel()
		s := &fileScanner{name: "a.mk"}
		for i, text := range []string{"# host(g/a): docker — r", "x:", "\t@$(call RUN_SCRIPT_HOST,g/a,run)", "", "# host(g/a): docker — r"} {
			require.NoError(t, s.line(makedecl.Line{No: i + 1, Text: text}))
		}
		require.Len(t, s.fs.calls, 1)
		assert.Equal(t, "target:x", s.fs.calls[0].owner)
		assert.Equal(t, []string{"target:x"}, s.fs.markers[0].owners)
		assert.Len(t, s.block, 1)
		require.NoError(t, s.line(makedecl.Line{No: 6, Text: ""}))
		assert.Empty(t, s.block)
	})
	t.Run("規則の無い recipe と、runner.mk の外の前置きの定義は errShape", func(t *testing.T) {
		t.Parallel()
		err := (&fileScanner{name: "a.mk"}).line(makedecl.Line{No: 1, Text: "\t@x"})
		require.ErrorIs(t, err, errShape)
		assert.Contains(t, err.Error(), "a.mk:1")
		require.ErrorIs(t, (&fileScanner{name: "a.mk"}).line(makedecl.Line{No: 1, Text: "RUN_SCRIPT = x"}), errShape)
	})
}

func Test_fileScanner_comment(t *testing.T) {
	t.Parallel()
	s := &fileScanner{name: "a.mk"}
	require.NoError(t, s.comment(makedecl.Line{No: 1}, "# 説明"))
	assert.Empty(t, s.fs.markers, "印の候補でないコメントは読まない")
	require.NoError(t, s.comment(makedecl.Line{No: 2}, "# host(g/a): docker — r"))
	require.Len(t, s.fs.markers, 1)
	assert.Equal(t, s.fs.markers, s.block)
	require.ErrorIs(t, s.comment(makedecl.Line{No: 3}, "# host(g/a): docker"), errShape)
	require.ErrorIs(t, s.comment(makedecl.Line{No: 4}, "# host(g/a): nope — r"), errVocab)
}

func Test_fileScanner_calls(t *testing.T) {
	t.Parallel()
	t.Run("recipe の呼び出しは規則の target を持ち、define の中では持たない", func(t *testing.T) {
		t.Parallel()
		s := &fileScanner{name: "a.mk", rule: []string{"x", "y"}}
		require.NoError(t, s.calls(makedecl.Line{No: 2, Text: "\t@$(call RUN_SCRIPT_HOST,g/a,run)"}, true, "target:x"))
		s.define = "define:D@1"
		require.NoError(t, s.calls(makedecl.Line{No: 3, Text: "\t@$(call RUN_SCRIPT_HOST,g/a,run)"}, true, "define:D@1"))
		require.Len(t, s.fs.calls, 2)
		assert.Equal(t, []string{"x", "y"}, s.fs.calls[0].targets)
		assert.Nil(t, s.fs.calls[1].targets)
		assert.Equal(t, 2, s.fs.count)
	})
	t.Run("前置きを通らないビルド・読めない道具の名前・閉じない呼び出しは errShape", func(t *testing.T) {
		t.Parallel()
		for _, text := range []string{"\tgo -C scripts build ./x", "\t$(call RUN_SCRIPT_HOST,$(T),run)", "\t$(call RUN_SCRIPT_HOST,g/a,run"} {
			require.ErrorIs(t, (&fileScanner{name: "a.mk"}).calls(makedecl.Line{No: 1, Text: text}, true, "target:x"), errShape, text)
		}
	})
}

func Test_checkReservedDef(t *testing.T) {
	t.Parallel()
	require.NoError(t, checkReservedDef(runnerFile, makedecl.Line{No: 1}, "RUN_SCRIPT = x", "RUN_SCRIPT", true))
	require.ErrorIs(t, checkReservedDef("a.mk", makedecl.Line{No: 1}, "RUN_SCRIPT = x", "RUN_SCRIPT", true), errShape)
	require.ErrorIs(t, checkReservedDef(runnerFile, makedecl.Line{No: 1}, "define RUN_SCRIPT", "RUN_SCRIPT", false), errShape)
	err := checkReservedDef(runnerFile, makedecl.Line{No: 1}, "RUN_SCRIPT = $(call RUN_SCRIPT_HOST,a)", "RUN_SCRIPT", true)
	require.ErrorIs(t, err, errShape)
	assert.Contains(t, err.Error(), "参照しています")
}

func Test_quotedByte(t *testing.T) {
	t.Parallel()
	read := func(s string, i int, quote byte) (byte, int, string) {
		var cur strings.Builder
		q, j := quotedByte(s, i, quote, &cur)
		return q, j, cur.String()
	}
	q, j, w := read(`'`, 0, '\'')
	assert.Equal(t, []any{byte(0), 0, ""}, []any{q, j, w}, "同じ引用で閉じる")
	q, j, w = read(`"`, 0, '\'')
	assert.Equal(t, []any{byte('\''), 0, `"`}, []any{q, j, w}, "一重引用の中の二重引用は文字")
	q, j, w = read(`\$`, 0, '"')
	assert.Equal(t, []any{byte('"'), 1, "$"}, []any{q, j, w}, "二重引用の中の \\$ は外す")
	q, j, w = read(`\k`, 0, '"')
	assert.Equal(t, []any{byte('"'), 0, `\`}, []any{q, j, w}, "二重引用の中の \\ は特別な文字の前でなければ文字")
	q, j, w = read(`\$`, 0, '\'')
	assert.Equal(t, []any{byte('\''), 0, `\`}, []any{q, j, w}, "一重引用の中の \\ は文字")
}

func Test_endsCommand(t *testing.T) {
	t.Parallel()
	assert.True(t, endsCommand("a;", 1, true))
	assert.True(t, endsCommand("|", 0, false))
	assert.True(t, endsCommand("&", 0, false))
	assert.True(t, endsCommand("a &", 2, false))
	assert.False(t, endsCommand("2>&1", 2, true), ">& の & は終えない")
	assert.True(t, endsCommand("#", 0, false))
	assert.False(t, endsCommand("a#", 1, true), "語の途中の # は終えない")
	assert.False(t, endsCommand("a", 0, false))
}
