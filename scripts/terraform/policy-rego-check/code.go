package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/mod/modfile"

	"scripts/lib/regotest"
	"scripts/lib/xerrors"
)

const (
	moduleFile = "scripts/go.mod"
	toolFile   = "scripts/terraform/policy-rego/tool.go"
	// pathErrFormat は、読めなかったファイルや置き場のパスと、その原因の誤りを並べる書式です。
	pathErrFormat = "%s: %v"
	// execPrefix は、os/exec の名前を名指す違反の、位置に続く前置きです。
	execPrefix = ": exec."
)

var (
	// commandDirs は、CI の Rego のテストの job がビルドして起動する2つのコマンドです。この検査自身も入れる。
	commandDirs = []string{"scripts/terraform/policy-rego", "scripts/terraform/policy-rego-check"}
	// allowedTools は、tool.go が起動してよい道具と、その最初の引数です。
	allowedTools = map[string][]string{"opa": {"version", "test", "parse"}, "conftest": {"--version"}}
	// allowedExternal は、届くコードが import してよい、標準でもこのリポジトリでもない module です。その中までは読まない。
	allowedExternal = []string{"github.com/cockroachdb/errors", "gopkg.in/yaml.v3", "golang.org/x/mod"}
	// forbiddenImports は、os/exec を通らずに子プロセスを起動できるか、検査が読めないコードを持ち込むパッケージです。
	forbiddenImports = []string{"C", "unsafe", "reflect", "syscall", "plugin", "golang.org/x/sys/unix", "golang.org/x/sys/windows"}
	// execSelectors は、tool.go が exec.Command・exec.CommandContext の呼び出しのほかに使ってよい os/exec の名前です。
	execSelectors = []string{"Cmd", "ExitError", "ErrNotFound"}
	// cmdFields は、tool.go が代入してよい exec.Cmd の欄です。Path・Args を書き換えると、許した道具と別のものを起動する。
	cmdFields = []string{"Dir", "Stdin", "Stdout", "Stderr"}
	// buildInputs は、Go のパッケージのうち、この検査が読まないビルドの入力です。
	buildInputs = []string{".s", ".S", ".c", ".cc", ".cpp", ".cxx", ".h", ".hh", ".hpp", ".m", ".f", ".F", ".for", ".f90", ".syso", ".swig", ".swigcxx"}
	// cmdFieldsBanned は、tool.go が参照もしてはならない exec.Cmd の欄です。参照を持ち出せば、要素の書き換えでも起動する
	// ものを変えられる。
	cmdFieldsBanned = []string{"Path", "Args", "Env", "SysProcAttr", "ExtraFiles", "Process", "Cancel", "WaitDelay"}
	// initCalls は、パッケージの変数の初期化で呼んでよい関数です（<import のパス>.<名前>。このリポジトリのパッケージは
	// <module>/ で始める）。初期化は検査の main より先に
	// 走るので、関数を受け取らない、副作用の無い構築だけを許す。
	initCalls = []string{"regexp.MustCompile", "errors.New", "strings.Join", "strings.ReplaceAll", "<module>/lib/xerrors.New"}
	directive = regexp.MustCompile(`^//go:(linkname|cgo_)`)
)

func modulePath(root string) (string, error) {
	raw, err := os.ReadFile(filepath.Clean(filepath.Join(root, moduleFile)))
	if err != nil {
		return "", xerrors.Wrapf(regotest.ErrRead, pathErrFormat, moduleFile, err)
	}
	mf, err := modfile.Parse(moduleFile, raw, nil)
	if err != nil || mf.Module == nil {
		return "", xerrors.Wrapf(regotest.ErrRead, "%s を module として読めません: %v", moduleFile, err)
	}
	// replace は、import が指すパッケージを、この検査が読む置き場の外へ向けうる。
	if len(mf.Replace) > 0 {
		return "", xerrors.Wrapf(regotest.ErrRead, "%s の replace は、この検査が読めない置き場を指しうるので使えません", moduleFile)
	}

	return mf.Module.Mod.Path, nil
}

// checkCode は、commandDirs から import でたどれるリポジトリのパッケージ（テストを除く .go）を読み、子プロセスを起動
// しうる書き方を違反として返します。読んだファイルの数も返す。
func checkCode(root string) ([]string, int, error) {
	module, err := modulePath(root)
	if err != nil {
		return nil, 0, err
	}
	queue := slices.Clone(commandDirs)
	seen := map[string]bool{}
	for _, d := range commandDirs {
		seen[d] = true
	}
	var violations []string
	files := 0
	sawTool := false
	for len(queue) > 0 {
		dir := queue[0]
		queue = queue[1:]
		pkg, err := checkPackage(root, dir, module)
		if err != nil {
			return nil, 0, err
		}
		violations = append(violations, pkg.violations...)
		files += pkg.files
		sawTool = sawTool || pkg.sawTool
		queue = appendUnseen(queue, seen, pkg.deps)
	}

	// tool.go が無ければ、output の形も exec.Cmd の流れも見ないまま通る。
	if !sawTool {
		violations = append(violations, toolFile+" がありません（子プロセスの起動を置く1つのファイル）")
	}

	return violations, files, nil
}

// appendUnseen は、dirs のうち seen に無いものを seen に記し、queue の後ろへ足した並びを返します。
func appendUnseen(queue []string, seen map[string]bool, dirs []string) []string {
	for _, d := range dirs {
		if !seen[d] {
			seen[d] = true
			queue = append(queue, d)
		}
	}

	return queue
}

// pkgScan は、1つのパッケージを読んだ結果です。deps は、たどる先のパッケージのリポジトリ直下からの相対パスです。
type pkgScan struct {
	violations []string
	deps       []string
	files      int
	sawTool    bool
}

// checkPackage は、リポジトリ直下からの相対パス dir のパッケージの、テストを除く .go を名前の順に読み、違反とたどる先を
// 返します。Go のファイルが無いか読めなければ ErrRead です。
func checkPackage(root, dir, module string) (pkgScan, error) {
	var out pkgScan
	names, others, err := packageFiles(filepath.Join(root, dir))
	if err != nil {
		return out, err
	}
	if len(names) == 0 {
		return out, xerrors.Wrapf(regotest.ErrRead, "%s に Go のファイルがありません", dir)
	}
	for _, o := range others {
		out.violations = append(out.violations, dir+"/"+o+": Go 以外のビルドの入力は、この検査が読めません")
	}
	scriptsDir := filepath.Dir(moduleFile)
	for _, name := range names {
		rel := filepath.ToSlash(filepath.Join(dir, name))
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, filepath.Join(root, rel), nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return out, xerrors.Wrapf(regotest.ErrRead, pathErrFormat, rel, err)
		}
		out.files++
		out.sawTool = out.sawTool || rel == toolFile
		v, deps := checkFile(rel, fset, f, module)
		out.violations = append(out.violations, v...)
		for _, d := range deps {
			out.deps = append(out.deps, filepath.ToSlash(filepath.Join(scriptsDir, d)))
		}
	}

	return out, nil
}

// packageFiles は、dir の、テストを除く .go の名前と、Go 以外のビルドの入力の名前を、それぞれ名前の順に返します。
func packageFiles(dir string) ([]string, []string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, xerrors.Wrapf(regotest.ErrRead, pathErrFormat, dir, err)
	}
	var names, others []string
	for _, e := range entries {
		switch {
		case e.IsDir():
		case strings.HasSuffix(e.Name(), "_test.go"):
		case strings.HasSuffix(e.Name(), ".go"):
			names = append(names, e.Name())
		case slices.Contains(buildInputs, filepath.Ext(e.Name())):
			others = append(others, e.Name())
		}
	}
	slices.Sort(names)
	slices.Sort(others)

	return names, others, nil
}

// checkFile は、1つのファイルの違反と、たどる先のリポジトリのパッケージ（module からの相対パス）を返します。
func checkFile(rel string, fset *token.FileSet, f *ast.File, module string) ([]string, []string) {
	at := func(n ast.Node) string { return fmt.Sprintf("%s:%d", rel, fset.Position(n.Pos()).Line) }
	violations := checkDirectives(f, at)
	imports := checkImports(f, at, rel, module)
	violations = append(violations, imports.violations...)
	violations = append(violations, checkExec(f, at, imports.execName, imports.osName, rel == toolFile)...)
	violations = append(violations, checkInit(f, at, importPaths(f, module))...)

	return violations, imports.deps
}

// checkDirectives は、コメントに置いた //go:linkname と //go:cgo_ の指示を違反として返します。
func checkDirectives(f *ast.File, at func(ast.Node) string) []string {
	var violations []string
	for _, g := range f.Comments {
		for _, c := range g.List {
			if directive.MatchString(c.Text) {
				violations = append(violations, at(c)+": "+strings.Fields(c.Text)[0]+" は使えません")
			}
		}
	}

	return violations
}

// importScan は、1つのファイルの import を読んだ結果です。execName・osName は os/exec・os を参照する名前で、import
// していなければ空です。deps は、たどる先のリポジトリのパッケージの module からの相対パスです。
type importScan struct {
	violations []string
	deps       []string
	execName   string
	osName     string
}

// checkImports は、ファイルの import を並びの順に見て、違反と、たどる先と、os/exec・os を参照する名前を返します。
func checkImports(f *ast.File, at func(ast.Node) string, rel, module string) importScan {
	var s importScan
	seenImport := map[string]bool{}
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		name := ""
		if imp.Name != nil {
			name = imp.Name.Name
		}
		if (p == "os/exec" || p == "os") && seenImport[p] {
			s.violations = append(s.violations, at(imp)+": "+p+" を2回 import しています（別名で検査を逃れられる）")
		}
		seenImport[p] = true
		s.classify(at(imp), p, name, rel, module)
	}

	return s
}

// classify は、位置 pos の、パス p を名前 name で import する1つの import を、違反・たどる先・os/exec と os の名前の
// どれかとして s に記します。
func (s *importScan) classify(pos, p, name, rel, module string) {
	switch {
	case p == "os/exec":
		if rel != toolFile {
			s.violations = append(s.violations, pos+": os/exec は "+toolFile+" のほかで使えません")
		}
		if name == "_" || name == "." {
			s.violations = append(s.violations, pos+": os/exec を _ や . で import しています")
		}
		s.execName = cmpOr(name, "exec")
	case p == "os":
		if name == "." {
			s.violations = append(s.violations, pos+": os を . で import しています")
		}
		s.osName = cmpOr(name, "os")
	case slices.Contains(forbiddenImports, p):
		s.violations = append(s.violations, pos+": "+p+" は使えません（os/exec を通らずに起動できるか、この検査が読めないコードを持ち込む）")
	case p == module:
		s.deps = append(s.deps, ".")
	case strings.HasPrefix(p, module+"/"):
		s.deps = append(s.deps, strings.TrimPrefix(p, module+"/"))
	case strings.Contains(strings.SplitN(p, "/", 2)[0], "."):
		if !slices.ContainsFunc(allowedExternal, func(a string) bool { return p == a || strings.HasPrefix(p, a+"/") }) {
			s.violations = append(s.violations, pos+": 決めていない外部の module です: "+p)
		}
	}
}

// importPaths は、ファイルの import の名前から import のパスへの写しを返します。このリポジトリのパッケージは
// `<module>/` に続けて module からの相対で表す。
func importPaths(f *ast.File, module string) map[string]string {
	out := map[string]string{}
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		name := p[strings.LastIndex(p, "/")+1:]
		if imp.Name != nil {
			name = imp.Name.Name
		}
		// このリポジトリのパッケージは <module>/ の印を付け、同じ名前の標準のパッケージと取り違えない。
		if strings.HasPrefix(p, module+"/") {
			p = "<module>/" + strings.TrimPrefix(p, module+"/")
		}
		out[name] = p
	}

	return out
}

// initAllowed は、パッケージの変数の初期化での呼び出しが initCalls に当たるかを返します。名前は import のパスに解いて
// 比べる。同じ名前の別のパッケージを許さないため。
func initAllowed(fun ast.Expr, imports map[string]string) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	p, ok := imports[id.Name]

	return ok && slices.Contains(initCalls, p+"."+sel.Sel.Name)
}

// checkInit は、init 関数と、パッケージの変数の初期化での initCalls のほかの関数の呼び出しを落とします。
// どちらも検査の main より先に走る。
func checkInit(f *ast.File, at func(ast.Node) string, imports map[string]string) []string {
	var violations []string
	for _, d := range f.Decls {
		switch x := d.(type) {
		case *ast.FuncDecl:
			if x.Recv == nil && x.Name.Name == "init" {
				violations = append(violations, at(x)+": init 関数は使えません（検査より先に走る）")
			}
		case *ast.GenDecl:
			violations = append(violations, checkVarInit(x, at, imports)...)
		}
	}

	return violations
}

// checkVarInit は、var の宣言の初期化の式での initCalls のほかの関数の呼び出しを違反として返します。var でない宣言は
// 見ない。
func checkVarInit(d *ast.GenDecl, at func(ast.Node) string, imports map[string]string) []string {
	if d.Tok != token.VAR {
		return nil
	}
	var violations []string
	for _, s := range d.Specs {
		for _, v := range s.(*ast.ValueSpec).Values {
			violations = append(violations, initCallViolations(v, at, imports)...)
		}
	}

	return violations
}

// initCallViolations は、初期化の式 v の中の initCalls のほかの関数の呼び出しを違反として返します。関数リテラルの中は
// 初期化では走らないので見ない。
func initCallViolations(v ast.Expr, at func(ast.Node) string, imports map[string]string) []string {
	var violations []string
	ast.Inspect(v, func(n ast.Node) bool {
		if _, ok := n.(*ast.FuncLit); ok {
			return false
		}
		if c, ok := n.(*ast.CallExpr); ok && !initAllowed(c.Fun, imports) {
			violations = append(violations, at(c)+": パッケージの変数の初期化で "+cmpOr(callName(c.Fun), "関数")+" を呼べません（検査より先に走る）")
		}

		return true
	})

	return violations
}

// callName は、呼び出す関数の名前を `<import の名前>.<名前>` か組み込みの名前で返します。それ以外の形は空です。
func callName(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		if id, ok := x.X.(*ast.Ident); ok {
			return id.Name + "." + x.Sel.Name
		}
	}

	return ""
}

// checkExec は、os/exec と os.StartProcess の使い方を見ます。tool では、exec.Cmd の型を output の引数のほかで書く
// ことと、決めた欄のほかへの代入も落とす。
func checkExec(f *ast.File, at func(ast.Node) string, execName, osName string, tool bool) []string {
	var violations []string
	checked := map[ast.Expr]bool{}
	paramCmd := outputParamTypes(f)
	if tool {
		violations = append(violations, checkCmdFlow(f, at, execName)...)
	}
	selCheck := execSelectorCheck{at: at, execName: execName, osName: osName, tool: tool, paramCmd: paramCmd, checked: checked}
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CallExpr:
			violations = append(violations, execCallViolations(x, at, execName, checked)...)
		case *ast.AssignStmt:
			if tool {
				violations = append(violations, cmdAssignViolations(x, at)...)
			}
		case *ast.SelectorExpr:
			violations = append(violations, selCheck.violations(x)...)
		}

		return true
	})

	return violations
}

// outputParamTypes は、パッケージの関数 output の引数の型の式（* を外したもの）の集まりを返します。exec.Cmd の型を
// 書けるのはここだけ。返す・変数や欄に持つ・別名を付ける・コンテナに入れると、同じパッケージの別のファイルが os/exec を
// import せずに欄を書き換えられる。
func outputParamTypes(f *ast.File) map[ast.Expr]bool {
	paramCmd := map[ast.Expr]bool{}
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Recv != nil || fd.Name.Name != "output" {
			continue
		}
		for _, p := range fd.Type.Params.List {
			paramCmd[derefType(p.Type)] = true
		}
	}

	return paramCmd
}

// derefType は、e が * の型ならその先の型の式を、そうでなければ e を返します。
func derefType(e ast.Expr) ast.Expr {
	if s, ok := e.(*ast.StarExpr); ok {
		return s.X
	}

	return e
}

// isCommandSel は、sel が execName の Command か CommandContext を指すかを返します。
func isCommandSel(sel *ast.SelectorExpr, execName string) bool {
	return isPkg(sel.X, execName) && (sel.Sel.Name == "Command" || sel.Sel.Name == "CommandContext")
}

// execCallViolations は、x が exec.Command(Context) の呼び出しなら、その関数の式を checked に記し、許した道具の
// 呼び出しでなければ違反を返します。
func execCallViolations(x *ast.CallExpr, at func(ast.Node) string, execName string, checked map[ast.Expr]bool) []string {
	sel, ok := x.Fun.(*ast.SelectorExpr)
	if !ok || !isCommandSel(sel, execName) {
		return nil
	}
	checked[x.Fun] = true
	if v := checkToolCall(x, sel.Sel.Name == "CommandContext"); v != "" {
		return []string{at(x) + ": " + v}
	}

	return nil
}

// cmdAssignViolations は、代入の左辺の欄のうち cmdFields のほかへの代入を違反として返します。
func cmdAssignViolations(x *ast.AssignStmt, at func(ast.Node) string) []string {
	var violations []string
	for _, l := range x.Lhs {
		if sel, ok := l.(*ast.SelectorExpr); ok && !slices.Contains(cmdFields, sel.Sel.Name) {
			violations = append(violations, at(l)+": "+sel.Sel.Name+" への代入は使えません（"+strings.Join(cmdFields, "・")+" だけ）")
		}
	}

	return violations
}

// execSelectorCheck は、1つのファイルのセレクタの式を見るための文脈です。checked は、呼び出しとして見た
// exec.Command(Context) の関数の式で、セレクタより先に記されていなければならない。
type execSelectorCheck struct {
	at       func(ast.Node) string
	execName string
	osName   string
	tool     bool
	paramCmd map[ast.Expr]bool
	checked  map[ast.Expr]bool
}

// violations は、セレクタ x が、tool で参照してはならない exec.Cmd の欄、output の引数の型のほかの exec.Cmd、呼び出しの
// ほかの exec.Command(Context)、execSelectors のほかの os/exec の名前、os.StartProcess のどれかなら違反を返します。
func (c execSelectorCheck) violations(x *ast.SelectorExpr) []string {
	var violations []string
	if c.tool && slices.Contains(cmdFieldsBanned, x.Sel.Name) {
		violations = append(violations, c.at(x)+": "+x.Sel.Name+" は参照できません（起動するものを変えうる）")
	}
	inExec := isPkg(x.X, c.execName)
	switch {
	case inExec && x.Sel.Name == "Cmd":
		if !c.tool || !c.paramCmd[x] {
			violations = append(violations, c.at(x)+": exec.Cmd は output の引数の型のほかで使えません")
		}
	case isCommandSel(x, c.execName):
		if !c.checked[x] {
			violations = append(violations, c.at(x)+execPrefix+x.Sel.Name+" を呼び出しのほかで使っています")
		}
	case inExec && !slices.Contains(execSelectors, x.Sel.Name):
		violations = append(violations, c.at(x)+execPrefix+x.Sel.Name+" は使えません")
	case isPkg(x.X, c.osName) && x.Sel.Name == "StartProcess":
		violations = append(violations, c.at(x)+": os.StartProcess は使えません")
	}

	return violations
}

func isCmdPtr(e ast.Expr, execName string) bool {
	s, ok := e.(*ast.StarExpr)
	if !ok {
		return false
	}
	sel, ok := s.X.(*ast.SelectorExpr)

	return ok && isPkg(sel.X, execName) && sel.Sel.Name == "Cmd"
}

// cmdUses は、output の中で exec.Cmd の引数に使ってよい欄とメソッドです。
var cmdUses = []string{"Dir", "Stdin", "Stdout", "Stderr", "Run"}

// checkCmdFlow は、tool.go の exec.Cmd の流れを見ます。exec.Command(Context) の戻り値は output の第1引数に直接渡す形
// だけで、output の中で引数の cmd を使えるのは cmdUses の欄とメソッドだけです。別の関数に渡せば、型も欄の名前も
// 書かずに中身を書き換えられる。
func checkCmdFlow(f *ast.File, at func(ast.Node) string, execName string) []string {
	violations := commandFlowViolations(f, at, execName)
	violations = append(violations, outputRedeclarations(f, at)...)
	// output は tool.go に本体を持つパッケージの関数としてちょうど1つ置く。別のファイルへ移せば、その宣言の型と本体を
	// ここで見られない。
	outputs := outputDecls(f)
	if len(outputs) != 1 {
		violations = append(violations, fmt.Sprintf("%s: 本体を持つパッケージの関数 output がちょうど1つ要ります（%d 個）", toolFile, len(outputs)))
	}
	for _, fd := range outputs {
		violations = append(violations, outputParamViolations(fd, at, execName)...)
	}

	return violations
}

// commandFlowViolations は、exec.Command(Context) の呼び出しのうち、output の呼び出しの第1引数に直接書いていないものを
// 違反として返します。
func commandFlowViolations(f *ast.File, at func(ast.Node) string, execName string) []string {
	direct := map[ast.Expr]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok {
			if id, ok := c.Fun.(*ast.Ident); ok && id.Name == "output" && len(c.Args) > 0 {
				direct[c.Args[0]] = true
			}
		}

		return true
	})
	var violations []string
	ast.Inspect(f, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if sel, ok := c.Fun.(*ast.SelectorExpr); ok && isCommandSel(sel, execName) && !direct[c] {
			violations = append(violations, at(c)+execPrefix+sel.Sel.Name+" の戻り値は output の第1引数に直接渡してください")
		}

		return true
	})

	return violations
}

// outputRedeclarations は、output という名前のパッケージの関数のほかの宣言を違反として返します。呼び出しの綴りが output
// でも、ローカルに同じ名前を宣言すれば、受け取る関数が変わる。
func outputRedeclarations(f *ast.File, at func(ast.Node) string) []string {
	var violations []string
	ast.Inspect(f, func(n ast.Node) bool {
		for _, id := range declaredNames(n) {
			if id.Name == "output" {
				violations = append(violations, at(id)+": output という名前は tool.go のパッケージの関数のほかに宣言できません")
			}
		}

		return true
	})

	return violations
}

// declaredNames は、ノード n が宣言する名前（代入の左辺の識別子、var・const の名前、欄と引数、型、:= の range の
// 鍵と値）を返します。パッケージの関数の名前は含まない。
func declaredNames(n ast.Node) []*ast.Ident {
	switch x := n.(type) {
	case *ast.AssignStmt:
		return identsOf(x.Lhs)
	case *ast.ValueSpec:
		return x.Names
	case *ast.Field:
		return x.Names
	case *ast.TypeSpec:
		return []*ast.Ident{x.Name}
	case *ast.RangeStmt:
		if x.Tok == token.DEFINE {
			return identsOf([]ast.Expr{x.Key, x.Value})
		}
	}

	return nil
}

// identsOf は、exprs のうち識別子であるものを並びの順に返します。
func identsOf(exprs []ast.Expr) []*ast.Ident {
	var out []*ast.Ident
	for _, e := range exprs {
		if id, ok := e.(*ast.Ident); ok {
			out = append(out, id)
		}
	}

	return out
}

// outputDecls は、本体を持つパッケージの関数 output の宣言を並びの順に返します。
func outputDecls(f *ast.File) []*ast.FuncDecl {
	var out []*ast.FuncDecl
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv == nil && fd.Name.Name == "output" && fd.Body != nil {
			out = append(out, fd)
		}
	}

	return out
}

// outputParamViolations は、output の第1引数が *exec.Cmd でないことと、output の中で exec.Cmd の引数を cmdUses の欄と
// メソッドのほかに使うことを違反として返します。
func outputParamViolations(fd *ast.FuncDecl, at func(ast.Node) string, execName string) []string {
	var violations []string
	// 第1引数が *exec.Cmd でなければ（インターフェースなど）、下の追跡が空になる。
	if ps := fd.Type.Params.List; len(ps) == 0 || len(ps[0].Names) == 0 || !isCmdPtr(ps[0].Type, execName) {
		violations = append(violations, at(fd)+": output の第1引数は *exec.Cmd に限ります")
	}
	params := cmdParamNames(fd, execName)
	allowed := map[*ast.Ident]bool{}
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok && params[id.Name] && slices.Contains(cmdUses, sel.Sel.Name) {
				allowed[id] = true
			}
		}

		return true
	})
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && params[id.Name] && !allowed[id] {
			violations = append(violations, at(id)+": output の中で "+id.Name+" を使えるのは "+strings.Join(cmdUses, "・")+" だけです")
		}

		return true
	})

	return violations
}

// cmdParamNames は、関数の引数のうち型が exec.Cmd か *exec.Cmd であるものの名前の集まりを返します。
func cmdParamNames(fd *ast.FuncDecl, execName string) map[string]bool {
	params := map[string]bool{}
	for _, p := range fd.Type.Params.List {
		if sel, ok := derefType(p.Type).(*ast.SelectorExpr); !ok || !isPkg(sel.X, execName) || sel.Sel.Name != "Cmd" {
			continue
		}
		for _, name := range p.Names {
			params[name.Name] = true
		}
	}

	return params
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}

	return b
}

func isPkg(e ast.Expr, name string) bool {
	id, ok := e.(*ast.Ident)

	return ok && name != "" && id.Name == name
}

// checkToolCall は、exec.Command(Context) の呼び出しが、許した道具と最初の引数を文字列で書いているかを見て、違反の文を
// 返します。
func checkToolCall(call *ast.CallExpr, withContext bool) string {
	i := 0
	if withContext {
		i = 1
	}
	if len(call.Args) < i+2 || (call.Ellipsis.IsValid() && len(call.Args) <= i+2) {
		return "道具と最初の引数を、それぞれ文字列で書いてください"
	}
	prog, ok1 := stringLit(call.Args[i])
	first, ok2 := stringLit(call.Args[i+1])
	if !ok1 || !ok2 {
		return "道具と最初の引数を、それぞれ文字列で書いてください"
	}
	if !slices.Contains(allowedTools[prog], first) {
		return fmt.Sprintf("%s %s は起動してよい道具ではありません（opa version・opa test・opa parse・conftest --version だけ）", prog, first)
	}

	return ""
}

func stringLit(e ast.Expr) (string, bool) {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)

	return s, err == nil
}
