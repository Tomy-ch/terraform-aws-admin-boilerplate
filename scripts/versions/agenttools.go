package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/gitenv"
	"terraform-aws-boilerplate/scripts/lib/misetoml"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// agentTools は、エージェントが作業の中で直接呼ぶ道具（ADR-0501 決定33 の但し書き）。鍵は mise.toml の [tools] の鍵、
// 値はコマンドの名前。
var agentTools = map[string]string{
	"aqua:rtk-ai/rtk": "rtk",
}

// agentScanRoots は、エージェント専用の道具を呼んではならない経路（build・test・CI と必須の検査、ローカルの hook）。
// agentScanSelf は、その中で表そのものを持つファイル。Markdown は文書なので照らさない。
//
// agentRuleDirs は、エージェントの道具（rtk）の規則の正本を持つディレクトリ —— 命令を拒む・許す形の表と、それで
// 命令を照らすガードと、それらのテスト。道具の名前を字句として持つが、道具を呼ぶ経路ではないので、字句は照らさない。
// 代わりに .go のファイルを構文木で読み、道具を実際に起動する形だけを拒む（execCallHits）。.go 以外（testdata・
// .rules・.jsonl）は実行されないデータなので、どちらでも照らさない。末尾の / までを接頭辞として照らし、名前が前方
// 一致する隣のディレクトリを巻き込まない。改名や移動で除外が宙に浮かないよう、各々に追跡されたファイルが無ければ落とす。
var (
	agentScanRoots = []string{"Makefile", ".makefiles", ".github", "docker", "docker-compose.yaml", ".lefthook.yaml", "scripts"}
	agentScanSelf  = map[string]bool{
		"scripts/versions/agenttools.go":      true,
		"scripts/versions/agenttools_test.go": true,
	}
	agentRuleDirs = []string{"scripts/agent-hook/", "scripts/lib/agentrules/"}
)

// execSpec は、コマンドを起動する関数の、名前を受ける引数の位置と、その後ろの引数が始まる位置（-1 は無い）。
// argvSlice は、後ろの引数を []string の1つの引数で受け、その先頭も名前として照らすこと。
type execSpec struct {
	name, argv int
	argvSlice  bool
}

// execFuncs は、import のパスごとの、コマンドを起動する関数。
var execFuncs = map[string]map[string]execSpec{
	"os/exec": {"Command": {name: 0, argv: 1}, "CommandContext": {name: 1, argv: 2}, "LookPath": {name: 0, argv: -1}},
	"syscall": {"Exec": {name: 0, argv: 1, argvSlice: true}},
	"os":      {"StartProcess": {name: 0, argv: 1, argvSlice: true}},
}

// shellNames は、-c の後ろの文を実行するシェル。shellCFlag は、-c を含む短い option の塊（-c・-ec など）。
var (
	shellNames = map[string]bool{"sh": true, "bash": true, "zsh": true}
	shellCFlag = regexp.MustCompile(`^-[A-Za-z]*c[A-Za-z]*$`)
)

var (
	errNoAgentTool     = xerrors.New("エージェント専用の道具の表が空です")
	errAgentToolOrphan = xerrors.New("エージェント専用の道具が mise.toml に宣言されていません")
	errAgentScanEmpty  = xerrors.New("エージェント専用の道具を探す経路に、追跡されたファイルが1つもありません")
	errAgentScanBinary = xerrors.New("エージェント専用の道具を探す経路に、文字でないファイルがあります")
	errAgentScanLink   = xerrors.New("エージェント専用の道具を探す経路に、追跡された symlink があります")
	errAgentToolUsed   = xerrors.New("build・test・CI の経路がエージェント専用の道具を呼んでいます")
	errAgentRuleParse  = xerrors.New("規則の正本のディレクトリに、Go として読めない .go のファイルがあります")
)

// agentScan は、字句を照らしたファイルの数と、規則の正本の中で構文木を読んだ .go の数。
type agentScan struct {
	text, goFiles int
}

// lister は、root の下で git が追跡するファイルのうち、path の下にあるものを root からの相対パスで返します。
type lister func(root, path string) ([]string, error)

// checkAgentTools は、tools の各道具が mise.toml に宣言され、roots の下の追跡されたどのファイルにも、その鍵と
// コマンドの名前が現れないことを確かめます。ruleDirs の下は字句を照らさず、.go が道具を起動する形だけを拒む。
// 照らしたファイルの数を返す。追跡されたファイルが1つも無い経路・規則の正本のディレクトリがあれば誤り —— 探す範囲が
// 黙って縮むか、除外が宙に浮く。
func checkAgentTools(root string, entries []misetoml.Entry, tools map[string]string, roots, ruleDirs []string, ls lister) (agentScan, error) {
	var none agentScan
	if len(tools) == 0 {
		return none, errNoAgentTool
	}
	keys := make([]string, 0, len(tools))
	names := make(map[string]bool, len(tools))
	for k, name := range tools {
		keys = append(keys, k)
		names[name] = true
	}
	sort.Strings(keys)
	patterns := make([]*regexp.Regexp, 0, 2*len(keys))
	for _, k := range keys {
		if _, ok := misetoml.Lookup(entries, k); !ok {
			return none, xerrors.Wrapf(errAgentToolOrphan, "%s", k)
		}
		patterns = append(patterns, regexp.MustCompile(regexp.QuoteMeta(k)), commandPattern(tools[k]))
	}

	if len(roots) == 0 {
		return none, xerrors.Wrapf(errAgentScanEmpty, "探す経路の宣言が空です")
	}
	var files []string
	for _, r := range roots {
		got, err := ls(root, r)
		if err != nil {
			return none, err
		}
		if len(got) == 0 {
			return none, xerrors.Wrapf(errAgentScanEmpty, "%s", r)
		}
		files = append(files, got...)
	}

	if len(ruleDirs) == 0 {
		return none, xerrors.Wrapf(errAgentScanEmpty, "規則の正本のディレクトリの宣言が空です")
	}
	var ruleFiles []string
	for _, d := range ruleDirs {
		got, err := ls(root, d)
		if err != nil {
			return none, err
		}
		if len(got) == 0 {
			return none, xerrors.Wrapf(errAgentScanEmpty, "規則の正本のディレクトリ %s", d)
		}
		ruleFiles = append(ruleFiles, got...)
	}
	for _, rel := range ruleFiles {
		if info, err := os.Lstat(filepath.Join(root, rel)); err == nil && info.Mode()&os.ModeSymlink != 0 {
			return none, xerrors.Wrapf(errAgentScanLink, "%s", rel)
		}
	}
	hits, parsed, err := checkRuleGoFiles(root, ruleFiles, names)
	if err != nil {
		return none, err
	}
	if parsed == 0 {
		return none, xerrors.Wrapf(errAgentScanEmpty, "規則の正本のディレクトリに .go のファイルが1つもありません")
	}

	scanned := 0
files:
	for _, rel := range files {
		if agentScanSelf[rel] || strings.HasSuffix(rel, ".md") {
			continue
		}
		for _, d := range ruleDirs {
			if strings.HasPrefix(rel, d) {
				continue files
			}
		}
		p := filepath.Join(root, rel)
		if info, err := os.Lstat(p); err == nil && info.Mode()&os.ModeSymlink != 0 {
			return none, xerrors.Wrapf(errAgentScanLink, "%s", rel) // 指す先は木の外でありうるので読まない
		}
		found, err := grepFile(p, patterns)
		if err != nil {
			return none, err
		}
		scanned++
		for _, line := range found {
			hits = append(hits, fmt.Sprintf("%s:%d", rel, line))
		}
	}
	if len(hits) > 0 {
		return none, xerrors.Wrapf(errAgentToolUsed, "%s", strings.Join(hits, ", "))
	}
	if scanned == 0 {
		return none, xerrors.Wrapf(errAgentScanEmpty, "除外の後に照らすファイルが残りません")
	}

	return agentScan{text: scanned, goFiles: parsed}, nil
}

// checkRuleGoFiles は、files のうち .go のものを構文木で読み、names の道具を起動する呼び出しを file:line で返します。
// 読んだ .go の数も返す。定数は同じディレクトリの同じパッケージの中で解く。読めない .go は errAgentRuleParse ——
// 黙って飛ばすと、そのファイルの起動の形を照らさないまま通る。
func checkRuleGoFiles(root string, files []string, names map[string]bool) ([]string, int, error) {
	type goFile struct {
		rel string
		f   *ast.File
	}
	fset := token.NewFileSet()
	pkgs := map[string][]goFile{}
	var keys []string
	for _, rel := range files {
		if !strings.HasSuffix(rel, ".go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(root, rel), nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, 0, xerrors.Wrapf(errAgentRuleParse, "%s: %v", rel, err)
		}
		k := path.Dir(rel) + " " + f.Name.Name
		if _, ok := pkgs[k]; !ok {
			keys = append(keys, k)
		}
		pkgs[k] = append(pkgs[k], goFile{rel: rel, f: f})
	}
	sort.Strings(keys)

	var hits []string
	n := 0
	for _, k := range keys {
		asts := make([]*ast.File, 0, len(pkgs[k]))
		for _, g := range pkgs[k] {
			asts = append(asts, g.f)
		}
		consts := stringConsts(asts)
		for _, g := range pkgs[k] {
			hits = append(hits, execCallHits(fset, g.rel, g.f, consts, names)...)
			n++
		}
	}

	return hits, n, nil
}

// stringConsts は、files の中の定数（関数の中のものを含む）の名前ごとに、値の式を返します。値を省いた行は、同じ
// 宣言の前の行の値を繰り返す。名前の有効範囲は見ない —— 同じ名前の定数が複数あれば、その値のどれもを候補にする。
func stringConsts(files []*ast.File) map[string][]ast.Expr {
	m := map[string][]ast.Expr{}
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			d, ok := n.(*ast.GenDecl)
			if !ok || d.Tok != token.CONST {
				return true
			}
			var last []ast.Expr
			for _, s := range d.Specs {
				vs, ok := s.(*ast.ValueSpec)
				if !ok {
					continue
				}
				vals := vs.Values
				if len(vals) == 0 {
					vals = last
				} else {
					last = vals
				}
				for i, id := range vs.Names {
					if id.Name != "_" && i < len(vals) {
						m[id.Name] = append(m[id.Name], vals[i])
					}
				}
			}

			return false
		})
	}

	return m
}

// resolveStrings は、e が取りうる文字列の値を返します。文字列の literal、consts の定数、それらの + の連結と括弧だけを
// 解き、それ以外（変数・関数の呼び出し・添字など、実行時に決まるもの）は nil。
func resolveStrings(e ast.Expr, consts map[string][]ast.Expr, depth int) []string {
	if depth > 32 {
		return nil // 自分を指す定数
	}
	switch x := e.(type) {
	case *ast.BasicLit:
		if x.Kind != token.STRING {
			return nil
		}
		v, err := strconv.Unquote(x.Value)
		if err != nil {
			return nil
		}

		return []string{v}
	case *ast.ParenExpr:
		return resolveStrings(x.X, consts, depth+1)
	case *ast.Ident:
		var out []string
		for _, v := range consts[x.Name] {
			out = append(out, resolveStrings(v, consts, depth+1)...)
		}

		return out
	case *ast.BinaryExpr:
		if x.Op != token.ADD {
			return nil
		}
		var out []string
		for _, l := range resolveStrings(x.X, consts, depth+1) {
			for _, r := range resolveStrings(x.Y, consts, depth+1) {
				out = append(out, l+r)
			}
		}

		return out
	}

	return nil
}

// importLocals は、f が import する execFuncs のパッケージを、ファイルの中での名前からパスへ引く表で返します。
// 別名はその名前、dot import は "." とパスをつないだ鍵で持つ。_ の import は呼べないので持たない。
func importLocals(f *ast.File) map[string]string {
	m := map[string]string{}
	for _, imp := range f.Imports {
		p, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		if _, ok := execFuncs[p]; !ok {
			continue
		}
		local := path.Base(p)
		if imp.Name != nil {
			switch imp.Name.Name {
			case "_":
				continue
			case ".":
				local = "." + p
			default:
				local = imp.Name.Name
			}
		}
		m[local] = p
	}

	return m
}

// execTarget は、call が execFuncs の関数の呼び出しなら、名前として照らす引数と、その後ろの引数を返します。可変長の
// 引数と argv は、[]string の literal なら要素へ展開し、そうでなければ（実行時に決まるので）落とす。
func execTarget(call *ast.CallExpr, locals map[string]string) ([]ast.Expr, []ast.Expr, bool) {
	var pkg, fn string
	switch f := call.Fun.(type) {
	case *ast.SelectorExpr:
		x, ok := f.X.(*ast.Ident)
		if !ok {
			return nil, nil, false
		}
		if pkg, ok = locals[x.Name]; !ok {
			return nil, nil, false
		}
		fn = f.Sel.Name
	case *ast.Ident:
		for local, p := range locals {
			if _, ok := execFuncs[p][f.Name]; ok && local == "."+p {
				pkg = p
			}
		}
		fn = f.Name
	default:
		return nil, nil, false
	}
	spec, ok := execFuncs[pkg][fn]
	if !ok || spec.name >= len(call.Args) {
		return nil, nil, false
	}
	names := []ast.Expr{call.Args[spec.name]}
	if spec.argv < 0 || spec.argv >= len(call.Args) {
		return names, nil, true
	}
	rest := call.Args[spec.argv:]
	if spec.argvSlice {
		rest = rest[:1]
	}
	var args []ast.Expr
	for i, a := range rest {
		if spec.argvSlice || (call.Ellipsis.IsValid() && i == len(rest)-1) {
			if lit, ok := a.(*ast.CompositeLit); ok {
				args = append(args, lit.Elts...)
			}

			continue
		}
		args = append(args, a)
	}
	if spec.argvSlice && len(args) > 0 {
		names = append(names, args[0])
		args = args[1:]
	}

	return names, args, true
}

// execCallHits は、f の中で names の道具を起動する呼び出しを rel:line で返します。起動とみなすのは、execFuncs の
// 関数の名前の引数の値の base name が道具の名前であるものと、名前がシェル（shellNames）で、-c より後ろの引数の値が
// 道具の名前を語として含むもの。値は literal と同じパッケージの定数から解く（resolveStrings）。実行時に決まる名前と
// 文（変数・filepath.Join・os.Args[0]・関数の戻り値）は照らさない —— 静的には判じられない、残る範囲である。
func execCallHits(fset *token.FileSet, rel string, f *ast.File, consts map[string][]ast.Expr, names map[string]bool) []string {
	locals := importLocals(f)
	if len(locals) == 0 {
		return nil
	}
	words := make([]*regexp.Regexp, 0, len(names))
	for name := range names {
		words = append(words, commandPattern(name))
	}
	var hits []string
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		nameExprs, args, ok := execTarget(call, locals)
		if !ok {
			return true
		}
		hit, shell := false, false
		for _, e := range nameExprs {
			for _, v := range resolveStrings(e, consts, 0) {
				hit = hit || names[path.Base(v)]
				shell = shell || shellNames[path.Base(v)]
			}
		}
		afterC := false
		for _, a := range args {
			for _, v := range resolveStrings(a, consts, 0) {
				for _, re := range words {
					hit = hit || (shell && afterC && re.MatchString(v))
				}
				afterC = afterC || shellCFlag.MatchString(v)
			}
		}
		if hit {
			hits = append(hits, fmt.Sprintf("%s:%d", rel, fset.Position(call.Pos()).Line))
		}

		return true
	})

	return hits
}

// commandPattern は、name をコマンドとして呼ぶ字句に当たる式を返します。前は行頭・語でない文字・tab で始まる行
// （make のレシピ）の接頭辞（`-`・`@`・`+`）で、後ろは行末か語でない文字。`x-rtk-y`・`-rtk`（引数）・`foo.rtk`・
// `rtk.json` は名前の一部とみなす。
func commandPattern(name string) *regexp.Regexp {
	return regexp.MustCompile(`(^\t[-@+ \t]*|^|[^A-Za-z0-9_.-])` + regexp.QuoteMeta(name) + `($|[^A-Za-z0-9_.-])`)
}

// grepFile は、path の行のうち patterns のどれかに当たる行の番号を返します。NUL を含むファイルは文字として照らせない
// ので errAgentScanBinary。
func grepFile(path string, patterns []*regexp.Regexp) ([]int, error) {
	b, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return nil, xerrors.Wrapf(err, "%s", path)
	}
	if bytes.IndexByte(b, 0) >= 0 {
		return nil, xerrors.Wrapf(errAgentScanBinary, "%s", path)
	}
	var lines []int
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 0, 64*1024), len(b)+1)
	for n := 1; sc.Scan(); n++ {
		for _, re := range patterns {
			if re.Match(sc.Bytes()) {
				lines = append(lines, n)

				break
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, xerrors.Wrapf(err, "%s", path)
	}

	return lines, nil
}

// gitLsFiles は、root の下で git が追跡するファイルのうち path の下にあるものを返します。手元で入れた依存や組んだ
// バイナリのような追跡されないファイルは返さない。
func gitLsFiles(root, path string) ([]string, error) {
	cmd := exec.CommandContext(context.Background(), "git", "-c", "core.hooksPath=/dev/null", "-c", "core.quotepath=false", //nolint:gosec // G204: path は agentScanRoots の固定の経路
		"ls-files", "-z", "--", path)
	cmd.Dir = root
	env, err := gitenv.Env(os.Environ())
	if err != nil {
		return nil, err
	}
	cmd.Env = env // hook が渡す GIT_DIR・GIT_INDEX_FILE を継ぐと、root でない index を読む
	out, err := cmd.Output()
	if err != nil {
		return nil, xerrors.Wrapf(err, "git ls-files -- %s", path)
	}
	var files []string
	for _, f := range strings.Split(string(out), "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}

	return files, nil
}

// runAgentCheck は、root の mise.toml を読み、エージェント専用の道具の検査を走らせて結果を out へ出します。
func runAgentCheck(root string, out io.Writer, tools map[string]string, roots, ruleDirs []string, ls lister) error {
	entries, err := misetoml.ParseFile(filepath.Join(root, miseFile))
	if err != nil {
		return err
	}
	n, err := checkAgentTools(root, entries, tools, roots, ruleDirs, ls)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "✅ versions: エージェント専用の道具 %d 件を、%s の下の追跡されたファイル %d 件（Markdown と表そのもの、規則の正本の %s を除く）のどれも呼んでおらず、規則の正本の .go %d 件のどれも起動していません\n",
		len(tools), strings.Join(roots, "・"), n.text, strings.Join(ruleDirs, "・"), n.goFiles)

	return nil
}
