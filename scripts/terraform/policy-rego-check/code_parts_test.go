package main

import (
	"go/ast"
	"go/parser"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/regotest"
)

// atX は、どのノードの位置も "x" と書く。
func atX(ast.Node) string { return "x" }

// funcDecl は、src の最初の関数の宣言を返す。
func funcDecl(t *testing.T, src string) *ast.FuncDecl {
	t.Helper()
	_, f := parse(t, src)
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok {
			return fd
		}
	}
	require.FailNow(t, "関数の宣言がありません")
	return nil
}

func Test_appendUnseen(t *testing.T) {
	t.Parallel()

	t.Run("見ていないものだけを、並びの順に足して記す", func(t *testing.T) {
		t.Parallel()
		seen := map[string]bool{"a": true}
		got := appendUnseen([]string{"q"}, seen, []string{"a", "b", "b", "c"})
		assert.Equal(t, []string{"q", "b", "c"}, got)
		assert.Equal(t, map[string]bool{"a": true, "b": true, "c": true}, seen)
	})
}

func Test_checkPackage(t *testing.T) {
	t.Parallel()

	t.Run("ファイルを数え、たどる先をリポジトリ直下からの相対で返す", func(t *testing.T) {
		t.Parallel()
		got, err := checkPackage(fixture(t, nil), "scripts/terraform/policy-rego", "example.com/m")
		require.NoError(t, err)
		assert.Empty(t, got.violations)
		assert.Equal(t, 2, got.files)
		assert.True(t, got.sawTool)
		assert.Equal(t, []string{"scripts/lib/helper"}, got.deps)
	})

	t.Run("Go 以外のビルドの入力は違反にし、tool.go の無いパッケージは sawTool にしない", func(t *testing.T) {
		t.Parallel()
		got, err := checkPackage(fixture(t, map[string]string{"scripts/lib/helper/x.s": ""}), "scripts/lib/helper", "example.com/m")
		require.NoError(t, err)
		assert.Equal(t, []string{"scripts/lib/helper/x.s: Go 以外のビルドの入力は、この検査が読めません"}, got.violations)
		assert.False(t, got.sawTool)
	})

	t.Run("置き場が無いか、Go のファイルが無いか、解釈できなければ ErrRead", func(t *testing.T) {
		t.Parallel()
		root := fixture(t, map[string]string{"scripts/lib/empty/x_test.go": "package empty\n", "scripts/lib/bad/b.go": "package bad\n\nfunc {\n"})
		for _, dir := range []string{"scripts/lib/none", "scripts/lib/empty", "scripts/lib/bad"} {
			_, err := checkPackage(root, dir, "example.com/m")
			require.ErrorIs(t, err, regotest.ErrRead, dir)
		}
	})
}

func Test_checkDirectives(t *testing.T) {
	t.Parallel()

	t.Run("//go:linkname と //go:cgo_ だけを違反にする", func(t *testing.T) {
		t.Parallel()
		_, f := parse(t, "package p\n\n//go:linkname a b\n//go:cgo_import_dynamic x\n//go:generate x\n// ふつうのコメント\nfunc a()\n")
		assert.Equal(t, []string{"x: //go:linkname は使えません", "x: //go:cgo_import_dynamic は使えません"}, checkDirectives(f, atX))
	})
}

func Test_checkImports(t *testing.T) {
	t.Parallel()

	t.Run("os/exec と os の名前と、たどる先を返す", func(t *testing.T) {
		t.Parallel()
		_, f := parse(t, "package p\n\nimport (\n\tx \"os/exec\"\n\t\"os\"\n\t\"example.com/m/lib/a\"\n)\n")
		got := checkImports(f, atX, toolFile, "example.com/m")
		assert.Empty(t, got.violations)
		assert.Equal(t, "x", got.execName)
		assert.Equal(t, "os", got.osName)
		assert.Equal(t, []string{"lib/a"}, got.deps)
	})

	t.Run("os/exec と os を2回 import するのは違反。ほかのパッケージは2回でも違反にしない", func(t *testing.T) {
		t.Parallel()
		_, f := parse(t, "package p\n\nimport (\n\t\"os\"\n\ty \"os\"\n\t\"strings\"\n\ts \"strings\"\n)\n")
		got := checkImports(f, atX, toolFile, "example.com/m")
		assert.Equal(t, []string{"x: os を2回 import しています（別名で検査を逃れられる）"}, got.violations)
		assert.Equal(t, "y", got.osName)
	})
}

func Test_importScan_classify(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		p, alias, rel string
		want          importScan
	}{
		"tool.go の os/exec":     {"os/exec", "", toolFile, importScan{execName: "exec"}},
		"tool.go のほかの os/exec":  {"os/exec", "", "a.go", importScan{violations: []string{"x: os/exec は " + toolFile + " のほかで使えません"}, execName: "exec"}},
		"_ で import する os/exec": {"os/exec", "_", toolFile, importScan{violations: []string{"x: os/exec を _ や . で import しています"}, execName: "_"}},
		". で import する os":      {"os", ".", "a.go", importScan{violations: []string{"x: os を . で import しています"}, osName: "."}},
		"禁止のパッケージ":              {"unsafe", "", "a.go", importScan{violations: []string{"x: unsafe は使えません（os/exec を通らずに起動できるか、この検査が読めないコードを持ち込む）"}}},
		"module 直下":             {"example.com/m", "", "a.go", importScan{deps: []string{"."}}},
		"module の下":             {"example.com/m/lib/a", "", "a.go", importScan{deps: []string{"lib/a"}}},
		"決めた外部の module の下":      {"golang.org/x/mod/modfile", "", "a.go", importScan{}},
		"決めていない外部の module":      {"golang.org/x/modx", "", "a.go", importScan{violations: []string{"x: 決めていない外部の module です: golang.org/x/modx"}}},
		"標準のパッケージ":              {"strings", "", "a.go", importScan{}},
	} {
		t.Run(name+"を記す", func(t *testing.T) {
			t.Parallel()
			var s importScan
			s.classify("x", c.p, c.alias, c.rel, "example.com/m")
			assert.Equal(t, c.want, s)
		})
	}
}

func Test_checkVarInit(t *testing.T) {
	t.Parallel()

	t.Run("var の初期化の、決めていない呼び出しを違反にする", func(t *testing.T) {
		t.Parallel()
		_, f := parse(t, "package p\n\nvar a, b = run(), len(\"x\")\n")
		assert.Equal(t, []string{"x: パッケージの変数の初期化で run を呼べません（検査より先に走る）", "x: パッケージの変数の初期化で len を呼べません（検査より先に走る）"},
			checkVarInit(f.Decls[0].(*ast.GenDecl), atX, map[string]string{}))
	})

	t.Run("var でない宣言は見ない", func(t *testing.T) {
		t.Parallel()
		_, f := parse(t, "package p\n\nconst a = len(\"x\")\n")
		assert.Empty(t, checkVarInit(f.Decls[0].(*ast.GenDecl), atX, map[string]string{}))
	})
}

func Test_initCallViolations(t *testing.T) {
	t.Parallel()

	expr := func(t *testing.T, s string) ast.Expr {
		t.Helper()
		e, err := parser.ParseExpr(s)
		require.NoError(t, err)
		return e
	}

	t.Run("決めた構築のほかの呼び出しを、入れ子も含めて違反にし、関数リテラルの中は見ない", func(t *testing.T) {
		t.Parallel()
		imports := map[string]string{"regexp": "regexp"}
		assert.Equal(t, []string{"x: パッケージの変数の初期化で run を呼べません（検査より先に走る）"},
			initCallViolations(expr(t, `regexp.MustCompile(run())`), atX, imports))
		assert.Equal(t, []string{"x: パッケージの変数の初期化で 関数 を呼べません（検査より先に走る）", "x: パッケージの変数の初期化で f を呼べません（検査より先に走る）"},
			initCallViolations(expr(t, `f()()`), atX, imports))
		assert.Empty(t, initCallViolations(expr(t, `func() int { return run() }`), atX, imports))
		assert.Empty(t, initCallViolations(expr(t, `regexp.MustCompile("x")`), atX, imports))
	})
}

func Test_outputParamTypes(t *testing.T) {
	t.Parallel()

	t.Run("パッケージの関数 output の引数の型（* を外したもの）だけを集める", func(t *testing.T) {
		t.Parallel()
		_, f := parse(t, "package p\n\nfunc output(c *exec.Cmd, d string) {}\n\nfunc other(e *exec.Cmd) {}\n\ntype s struct{}\n\nfunc (s) output(g *exec.Cmd) {}\n")
		got := outputParamTypes(f)
		require.Len(t, got, 2)
		params := f.Decls[0].(*ast.FuncDecl).Type.Params.List
		assert.True(t, got[params[0].Type.(*ast.StarExpr).X])
		assert.True(t, got[params[1].Type])
	})
}

func Test_derefType(t *testing.T) {
	t.Parallel()

	t.Run("* の型はその先を、ほかはそのまま返す", func(t *testing.T) {
		t.Parallel()
		id := ast.NewIdent("T")
		assert.Same(t, id, derefType(&ast.StarExpr{X: id}))
		assert.Same(t, id, derefType(id))
	})
}

func Test_isCommandSel(t *testing.T) {
	t.Parallel()

	t.Run("execName の Command と CommandContext だけに当たる", func(t *testing.T) {
		t.Parallel()
		for s, want := range map[string]bool{"exec.Command": true, "exec.CommandContext": true, "exec.LookPath": false, "os.Command": false} {
			e, err := parser.ParseExpr(s)
			require.NoError(t, err)
			assert.Equal(t, want, isCommandSel(e.(*ast.SelectorExpr), "exec"), s)
		}
	})
}

func Test_execCallViolations(t *testing.T) {
	t.Parallel()

	call := func(t *testing.T, s string) *ast.CallExpr {
		t.Helper()
		e, err := parser.ParseExpr(s)
		require.NoError(t, err)
		return e.(*ast.CallExpr)
	}

	t.Run("許した道具の呼び出しは記すだけで違反なし", func(t *testing.T) {
		t.Parallel()
		c := call(t, `exec.CommandContext(ctx, "opa", "test")`)
		checked := map[ast.Expr]bool{}
		assert.Empty(t, execCallViolations(c, atX, "exec", checked))
		assert.True(t, checked[c.Fun])
	})

	t.Run("許していない道具の呼び出しは記して違反", func(t *testing.T) {
		t.Parallel()
		c := call(t, `exec.Command("terraform", "init")`)
		checked := map[ast.Expr]bool{}
		assert.Equal(t, []string{"x: terraform init は起動してよい道具ではありません（opa version・opa test・opa parse・conftest --version だけ）"}, execCallViolations(c, atX, "exec", checked))
		assert.True(t, checked[c.Fun])
	})

	t.Run("exec.Command のほかの呼び出しは記さず違反なし", func(t *testing.T) {
		t.Parallel()
		checked := map[ast.Expr]bool{}
		assert.Empty(t, execCallViolations(call(t, `run("terraform")`), atX, "exec", checked))
		assert.Empty(t, execCallViolations(call(t, `exec.LookPath("terraform")`), atX, "exec", checked))
		assert.Empty(t, checked)
	})
}

func Test_cmdAssignViolations(t *testing.T) {
	t.Parallel()

	t.Run("決めた欄のほかの欄への代入だけを違反にする", func(t *testing.T) {
		t.Parallel()
		fd := funcDecl(t, "package p\n\nfunc f() { c.Dir, c.Path, v = a, b, d }\n")
		x := fd.Body.List[0].(*ast.AssignStmt)
		assert.Equal(t, []string{"x: Path への代入は使えません（Dir・Stdin・Stdout・Stderr だけ）"}, cmdAssignViolations(x, atX))
	})
}

func Test_execSelectorCheck_violations(t *testing.T) {
	t.Parallel()

	sel := func(t *testing.T, s string) *ast.SelectorExpr {
		t.Helper()
		e, err := parser.ParseExpr(s)
		require.NoError(t, err)
		return e.(*ast.SelectorExpr)
	}
	base := execSelectorCheck{at: atX, execName: "exec", osName: "os", paramCmd: map[ast.Expr]bool{}, checked: map[ast.Expr]bool{}}

	t.Run("tool では、参照してはならない欄を違反にする", func(t *testing.T) {
		t.Parallel()
		c := base
		c.tool = true
		assert.Equal(t, []string{"x: Env は参照できません（起動するものを変えうる）"}, c.violations(sel(t, "cmd.Env")))
		assert.Empty(t, base.violations(sel(t, "cmd.Env")))
	})

	t.Run("exec.Cmd は tool の output の引数の型のほかで違反", func(t *testing.T) {
		t.Parallel()
		x := sel(t, "exec.Cmd")
		assert.Equal(t, []string{"x: exec.Cmd は output の引数の型のほかで使えません"}, base.violations(x))
		c := base
		c.tool = true
		c.paramCmd = map[ast.Expr]bool{x: true}
		assert.Empty(t, c.violations(x))
	})

	t.Run("呼び出しとして見ていない exec.Command は違反", func(t *testing.T) {
		t.Parallel()
		x := sel(t, "exec.Command")
		assert.Equal(t, []string{"x: exec.Command を呼び出しのほかで使っています"}, base.violations(x))
		c := base
		c.checked = map[ast.Expr]bool{x: true}
		assert.Empty(t, c.violations(x))
	})

	t.Run("決めていない os/exec の名前と os.StartProcess は違反", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"x: exec.LookPath は使えません"}, base.violations(sel(t, "exec.LookPath")))
		assert.Empty(t, base.violations(sel(t, "exec.ExitError")))
		assert.Equal(t, []string{"x: os.StartProcess は使えません"}, base.violations(sel(t, "os.StartProcess")))
		assert.Empty(t, base.violations(sel(t, "os.Args")))
	})
}

func Test_commandFlowViolations(t *testing.T) {
	t.Parallel()

	t.Run("output の第1引数に直接書いた exec.Command だけを許す", func(t *testing.T) {
		t.Parallel()
		_, f := parse(t, "package p\n\nfunc f() { output(exec.Command(\"opa\", \"version\")); output(nil, exec.Command(\"opa\", \"version\")); keep(exec.CommandContext(ctx, \"opa\", \"test\")) }\n")
		assert.Equal(t, []string{"x: exec.Command の戻り値は output の第1引数に直接渡してください", "x: exec.CommandContext の戻り値は output の第1引数に直接渡してください"},
			commandFlowViolations(f, atX, "exec"))
	})
}

func Test_outputRedeclarations(t *testing.T) {
	t.Parallel()

	t.Run("パッケージの関数のほかで output を宣言すると違反", func(t *testing.T) {
		t.Parallel()
		_, f := parse(t, "package p\n\nfunc output() {}\n\nfunc f(output int) { output = 1 }\n")
		assert.Len(t, outputRedeclarations(f, atX), 2)
		_, f = parse(t, "package p\n\nfunc output() {}\n\nfunc f() { output() }\n")
		assert.Empty(t, outputRedeclarations(f, atX))
	})
}

func Test_declaredNames(t *testing.T) {
	t.Parallel()

	names := func(ids []*ast.Ident) []string {
		var out []string
		for _, id := range ids {
			out = append(out, id.Name)
		}
		return out
	}

	t.Run("代入・var・欄・型・:= の range が宣言する名前を返す", func(t *testing.T) {
		t.Parallel()
		fd := funcDecl(t, "package p\n\nfunc f(a, b int) {\n\tc, d.e = 1, 2\n\tvar g int\n\ttype h int\n\tfor i, j := range x {}\n\tfor k, l = range x {}\n}\n")
		body := fd.Body.List
		assert.Equal(t, []string{"a", "b"}, names(declaredNames(fd.Type.Params.List[0])))
		assert.Equal(t, []string{"c"}, names(declaredNames(body[0])))
		assert.Equal(t, []string{"g"}, names(declaredNames(body[1].(*ast.DeclStmt).Decl.(*ast.GenDecl).Specs[0])))
		assert.Equal(t, []string{"h"}, names(declaredNames(body[2].(*ast.DeclStmt).Decl.(*ast.GenDecl).Specs[0])))
		assert.Equal(t, []string{"i", "j"}, names(declaredNames(body[3])))
		assert.Empty(t, declaredNames(body[4]))
		assert.Empty(t, declaredNames(fd))
	})
}

func Test_identsOf(t *testing.T) {
	t.Parallel()

	t.Run("識別子だけを並びの順に返す", func(t *testing.T) {
		t.Parallel()
		a, b := ast.NewIdent("a"), ast.NewIdent("b")
		assert.Equal(t, []*ast.Ident{a, b}, identsOf([]ast.Expr{a, &ast.BasicLit{}, nil, b}))
	})
}

func Test_outputDecls(t *testing.T) {
	t.Parallel()

	t.Run("本体を持つパッケージの関数 output だけを返す", func(t *testing.T) {
		t.Parallel()
		_, f := parse(t, "package p\n\nfunc output() {}\n\nfunc output2() {}\n\ntype s struct{}\n\nfunc (s) output() {}\n\nfunc output()\n")
		got := outputDecls(f)
		require.Len(t, got, 1)
		assert.Same(t, f.Decls[0], got[0])
	})
}

func Test_outputParamViolations(t *testing.T) {
	t.Parallel()

	t.Run("*exec.Cmd の引数を決めた欄とメソッドだけに使えば違反なし", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, outputParamViolations(funcDecl(t, "package p\n\nfunc output(cmd *exec.Cmd) error { cmd.Dir = \"\"; return cmd.Run() }\n"), atX, "exec"))
	})

	t.Run("第1引数が *exec.Cmd でなければ違反", func(t *testing.T) {
		t.Parallel()
		for _, src := range []string{"func output() {}", "func output(*exec.Cmd) {}", "func output(c any) {}"} {
			assert.Equal(t, []string{"x: output の第1引数は *exec.Cmd に限ります"}, outputParamViolations(funcDecl(t, "package p\n\n"+src+"\n"), atX, "exec"), src)
		}
	})

	t.Run("引数をほかに使うと違反", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"x: output の中で cmd を使えるのは Dir・Stdin・Stdout・Stderr・Run だけです"},
			outputParamViolations(funcDecl(t, "package p\n\nfunc output(cmd *exec.Cmd) { keep(cmd) }\n"), atX, "exec"))
	})
}

func Test_cmdParamNames(t *testing.T) {
	t.Parallel()

	t.Run("exec.Cmd か *exec.Cmd の引数の名前だけを返す", func(t *testing.T) {
		t.Parallel()
		fd := funcDecl(t, "package p\n\nfunc f(a, b *exec.Cmd, c exec.Cmd, d string, e *other.Cmd) {}\n")
		assert.Equal(t, map[string]bool{"a": true, "b": true, "c": true}, cmdParamNames(fd, "exec"))
	})
}
