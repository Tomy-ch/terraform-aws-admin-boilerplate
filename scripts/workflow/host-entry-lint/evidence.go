package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"scripts/lib/xerrors"
)

// category は、ADR-0503 決定4 のホストの行の1つの区分と、道具がその前提を使うことの証拠。証拠は、道具の package から
// 辿れる非テストのコードに、次のどれかが在ること。
//   - cmds: 呼び出しの引数に字面で渡すコマンドの名前（exec や起動の helper に渡す名前）
//   - substrs: 文字列の字面の部分文字列（API の宛先、読む入力のパス）
//   - imports: import のパス（`/` で終わるものは、その下の package も当たる）
//   - stdin: os.Stdin を参照すること
//
// with を持つ区分は、cmds の証拠に加えて、with のどれかを呼び出しの引数に字面で渡すことも要する。hook を持つ区分は、道具の
// コードではなく入口で見る: 印の入口の target を、git の hook の設定（hookFile）が make で呼ぶこと。ci を持つ区分は、
// runner の環境変数（GITHUB_ で始まるものか ciVars）から入力を取り、かつ作業木の外の出力のファイル（ciOutputs）へ書く
// こと。どちらも、呼び出しの字面がその変数を `$${…}` で参照するか、道具のコードが環境の読み出し（Getenv など）に
// その名前を字面で渡すことで見る。
type category struct {
	hook    bool
	ci      bool
	cmds    []string
	with    []string
	substrs []string
	imports []string
	stdin   bool
}

// agentHook は、hook が起動する入口の区分の名前。
const agentHook = "agent-hook"

// categories は、区分の語彙（閉じた一覧）。行ごとの根拠は Pull Request の本文の表が持つ。
var categories = map[string]category{
	"aws": {cmds: []string{"aws"}, imports: []string{"github.com/aws/aws-sdk-go-v2/"}},
	"git": {cmds: []string{"git"}, with: []string{
		"fetch", "push", "pull", "clone", "ls-remote", "commit", "update-ref", "merge", "merge-tree", "checkout", "switch", "reset",
	}},
	"github":          {cmds: []string{"gh"}, substrs: []string{"api.github.com"}},
	"agent-cli":       {cmds: []string{"codex", "claude"}},
	"docker":          {cmds: []string{"docker"}},
	"terraform":       {cmds: []string{"terraform"}},
	"make":            {cmds: []string{"make", "MAKE"}},
	"toolchain-input": {cmds: []string{"mise"}, substrs: []string{"mise.toml", "mise.lock", "docker/tools/", "Dockerfile", "docker-compose.yaml"}},
	"terminal":        {stdin: true, imports: []string{"golang.org/x/term"}},
	"lockfile":        {cmds: []string{"pnpm", "uv"}},
	"host-state":      {cmds: []string{"sysctl"}, substrs: []string{"/proc/loadavg"}, imports: []string{"scripts/lib/closedloop"}},
	agentHook:         {hook: true},
	"ci-runner":       {ci: true},
}

// ciVars は、CI の runner が置く環境変数のうち、GITHUB_ で始まらない、workflow が宣言して渡すもの。
var ciVars = []string{"BASE_SHA", "HEAD_SHA", "MERGE_SHA", "NEEDS"}

// ciOutputs は、runner が作業木の外に置く出力のファイルの環境変数。
var ciOutputs = []string{"GITHUB_OUTPUT", "GITHUB_STEP_SUMMARY", "GITHUB_ENV", "GITHUB_PATH"}

// ciRefRe は、呼び出しの字面の、シェルの環境変数の参照 `$${NAME…}`。名前はシェルの変数名として丸ごと取り出す。
var ciRefRe = regexp.MustCompile(`\$\$\{([A-Za-z_][A-Za-z0-9_]*)`)

// osEnvReaders は、環境変数の名前を引数に取る os の関数。injectedEnvReader は、道具が os.Getenv を注入する引数の名前。
var (
	osEnvReaders      = []string{"Getenv", "LookupEnv"}
	injectedEnvReader = "getenv"
)

// ciInput と ciOutput は、名前が runner の入力の環境変数か、出力のファイルの環境変数かを返します。
func ciInput(name string) bool {
	return slices.Contains(ciVars, name) || strings.HasPrefix(name, "GITHUB_") && !ciOutput(name)
}
func ciOutput(name string) bool { return slices.Contains(ciOutputs, name) }

// usesCI は、呼び出しの字面 text と道具の事実 fa が、runner の環境変数から入力を取り、作業木の外の出力のファイルへ書く
// ことを示すかを返します。
func usesCI(text string, fa facts) bool {
	refs := ciRefRe.FindAllStringSubmatch(text, -1)
	names := make([]string, 0, len(refs)+len(fa.envReads))
	for _, m := range refs {
		names = append(names, m[1])
	}
	names = append(names, fa.envReads...)
	return slices.ContainsFunc(names, ciInput) && slices.ContainsFunc(names, ciOutput)
}

// exemption は、証拠を問わない区分とその理由。
type exemption struct {
	Categories []string
	Reason     string
}

// noEvidence は、証拠を問わない入口（道具と入口の target の組）と区分。区分の前提がコードの字面に現れない入口に限る。
// 印は要し、表の組の呼び出しで使われない行は落とす。表に無い区分の証拠は問う。
var noEvidence = map[[2]string]exemption{
	{"lint/makefiles-readme", "help"}: {Categories: []string{"terminal"}, Reason: "一覧の表示だけを扱う（決定4）。表示だけであることは道具のコードの字面に現れない"},
	{"agent/agent-hook", "agent-hook-build"}: {
		Categories: []string{agentHook},
		Reason:     "エージェントの hook から毎回起動する（決定4）。起動するのは Claude Code と Codex の hook（.claude/settings.json と .codex/hooks.json から scripts/agent/agent-hook/launch.sh）で、.lefthook.yaml の command ではないので、区分の証拠に現れない",
	},
}

var errEvidence = xerrors.New("印の区分の前提を、道具のコードが使っていません")

// pkgFiles は、道具の package から辿れる、このモジュールの1つの package の非テストの Go のファイル。
type pkgFiles struct {
	Dir   string
	Files []string
}

// depsFunc は、道具の名前から、辿れるこのモジュールの package を返します。
type depsFunc func(tool string) ([]pkgFiles, error)

// facts は、道具のコードから集めた、証拠になりうる事実。
type facts struct {
	callArgs []string
	envReads []string
	substrs  []string
	imports  []string
	stdin    bool
}

// collect は、package の Go のファイルを読み、証拠になりうる事実を集めます。読めないファイルは誤りにする。呼び出しの引数の
// 名前は、同じ package の文字列の定数なら、その値として数える（コマンドの名前を定数に置いた起動を拾う）。
func collect(pkgs []pkgFiles) (facts, error) {
	var fa facts
	fset := token.NewFileSet()
	for _, p := range pkgs {
		files, err := parsePkg(fset, p)
		if err != nil {
			return facts{}, err
		}
		consts := stringConsts(files)
		for _, f := range files {
			fa.addFile(f, consts)
		}
	}
	return fa, nil
}

// parsePkg は、package p の Go のファイルを読みます。読めないファイルがあれば errShape です。
func parsePkg(fset *token.FileSet, p pkgFiles) ([]*ast.File, error) {
	files := make([]*ast.File, 0, len(p.Files))
	for _, name := range p.Files {
		f, err := parser.ParseFile(fset, filepath.Join(p.Dir, name), nil, 0)
		if err != nil {
			return nil, xerrors.Wrapf(errShape, "%s を Go として読めません", name)
		}
		files = append(files, f)
	}
	return files, nil
}

// addFile は、ファイル f の import と、構文木の各節から集めた事実を fa に足します。consts は同じ package の文字列の定数。
func (fa *facts) addFile(f *ast.File, consts map[string]string) {
	osName := importName(f, "os")
	params := paramFields(f)
	for _, im := range f.Imports {
		if v, err := strconv.Unquote(im.Path.Value); err == nil {
			fa.imports = append(fa.imports, v)
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		fa.addNode(n, osName, params, consts)
		return true
	})
}

// addNode は、節 n が示す事実（呼び出しの引数と環境の読み出し、文字列の字面、os.Stdin の参照）を fa に足します。
func (fa *facts) addNode(n ast.Node, osName string, params map[*ast.Field]bool, consts map[string]string) {
	switch x := n.(type) {
	case *ast.CallExpr:
		fa.addCall(x, osName, params, consts)
	case *ast.BasicLit:
		if v, ok := stringLit(x); ok {
			fa.substrs = append(fa.substrs, v)
		}
	case *ast.SelectorExpr:
		if osStdin(x, osName) {
			fa.stdin = true
		}
	}
}

// addCall は、呼び出し x の文字列の字面か定数の引数を callArgs に、環境の読み出しの第1引数の字面を envReads に足します。
func (fa *facts) addCall(x *ast.CallExpr, osName string, params map[*ast.Field]bool, consts map[string]string) {
	for _, a := range x.Args {
		if v, ok := callArgValue(a, consts); ok {
			fa.callArgs = append(fa.callArgs, v)
		}
	}
	if envReader(x.Fun, osName, params) && len(x.Args) > 0 {
		if v, ok := stringLit(x.Args[0]); ok {
			fa.envReads = append(fa.envReads, v)
		}
	}
}

// callArgValue は、呼び出しの引数 a が文字列の字面か package の水準の文字列の定数なら、その値を返します。
func callArgValue(a ast.Expr, consts map[string]string) (string, bool) {
	if v, ok := stringLit(a); ok {
		return v, true
	}
	return constValue(a, consts)
}

// osStdin は、x が import した os（ファイルの中での名前は osName）の Stdin の参照かを返します。ローカルの同名の名前は数えない。
func osStdin(x *ast.SelectorExpr, osName string) bool {
	id, ok := x.X.(*ast.Ident)
	return ok && osName != "" && id.Name == osName && id.Obj == nil && x.Sel.Name == "Stdin"
}

// stringConsts は、files の package の水準の、文字列の字面を値に持つ定数を返します。
func stringConsts(files []*ast.File) map[string]string {
	out := map[string]string{}
	for _, f := range files {
		for _, d := range f.Decls {
			addStringConsts(out, d)
		}
	}
	return out
}

// addStringConsts は、d が定数の宣言なら、文字列の字面を値に持つ名前とその値を out に足します。
func addStringConsts(out map[string]string, d ast.Decl) {
	g, ok := d.(*ast.GenDecl)
	if !ok || g.Tok != token.CONST {
		return
	}
	for _, sp := range g.Specs {
		vs, ok := sp.(*ast.ValueSpec)
		if !ok || len(vs.Names) != len(vs.Values) {
			continue
		}
		for i, n := range vs.Names {
			if v, ok := stringLit(vs.Values[i]); ok {
				out[n.Name] = v
			}
		}
	}
}

// constValue は、e が package の水準の文字列の定数を参照する名前なら、その値を返します。同じファイルの中で解けた名前は、
// 宣言が定数のときだけ数え（ローカルの変数による隠しを数えない）、解けない名前（別のファイルの package の水準の宣言）は
// consts から引く。
func constValue(e ast.Expr, consts map[string]string) (string, bool) {
	id, ok := e.(*ast.Ident)
	if !ok {
		return "", false
	}
	if id.Obj != nil {
		if id.Obj.Kind != ast.Con {
			return "", false
		}
		vs, ok := id.Obj.Decl.(*ast.ValueSpec)
		if !ok {
			return "", false
		}
		for i, n := range vs.Names {
			if n.Name == id.Name && i < len(vs.Values) {
				return stringLit(vs.Values[i])
			}
		}
		return "", false
	}
	v, ok := consts[id.Name]
	return v, ok
}

// envReader は、呼び出しの関数が環境変数の読み出しかを返します。数えるのは、import した os（名前は osName）の関数と、関数の
// 引数として注入した getenv だけで、ローカルに宣言した同名の名前と、同名の関数・メソッドは数えない。
func envReader(fun ast.Expr, osName string, params map[*ast.Field]bool) bool {
	switch f := fun.(type) {
	case *ast.Ident:
		if f.Name != injectedEnvReader || f.Obj == nil || f.Obj.Kind != ast.Var {
			return false
		}
		field, ok := f.Obj.Decl.(*ast.Field)
		return ok && params[field]
	case *ast.SelectorExpr:
		id, ok := f.X.(*ast.Ident)
		return ok && osName != "" && id.Name == osName && id.Obj == nil && slices.Contains(osEnvReaders, f.Sel.Name)
	}
	return false
}

// paramFields は、f の関数（宣言とリテラル）の引数の宣言を返します。名前付きの戻り値と構造体の欄は含めない。
func paramFields(f *ast.File) map[*ast.Field]bool {
	out := map[*ast.Field]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		if ft, ok := n.(*ast.FuncType); ok && ft.Params != nil {
			for _, fl := range ft.Params.List {
				out[fl] = true
			}
		}
		return true
	})
	return out
}

// importName は、f が path を import するときの、ファイルの中での名前を返します。import しなければ空です。
func importName(f *ast.File, path string) string {
	for _, im := range f.Imports {
		if v, err := strconv.Unquote(im.Path.Value); err != nil || v != path {
			continue
		}
		if im.Name != nil {
			return im.Name.Name
		}
		return filepath.Base(path)
	}
	return ""
}

func stringLit(e ast.Expr) (string, bool) {
	b, ok := e.(*ast.BasicLit)
	if !ok || b.Kind != token.STRING {
		return "", false
	}
	v, err := strconv.Unquote(b.Value)
	return v, err == nil
}

// has は、事実が区分 c の証拠を含むかを返します。
func (fa facts) has(c category) bool {
	if c.ci {
		return usesCI("", fa)
	}
	if c.stdin && fa.stdin {
		return true
	}
	if slices.ContainsFunc(c.cmds, func(cmd string) bool { return slices.Contains(fa.callArgs, cmd) }) &&
		(len(c.with) == 0 || slices.ContainsFunc(c.with, func(w string) bool { return slices.Contains(fa.callArgs, w) })) {
		return true
	}
	if slices.ContainsFunc(c.substrs, func(l string) bool {
		return slices.ContainsFunc(fa.substrs, func(v string) bool { return strings.Contains(v, l) })
	}) {
		return true
	}
	return slices.ContainsFunc(c.imports, func(im string) bool {
		return slices.ContainsFunc(fa.imports, func(v string) bool { return v == im || strings.HasSuffix(im, "/") && strings.HasPrefix(v, im) })
	})
}
