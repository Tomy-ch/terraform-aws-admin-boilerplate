package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"go/ast"
	"go/constant"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"mvdan.cc/sh/v3/syntax"

	"terraform-aws-boilerplate/scripts/lib/gitenv"
	"terraform-aws-boilerplate/scripts/lib/misetoml"
	"terraform-aws-boilerplate/scripts/lib/shcall"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// agentTools は、エージェントが作業の中で直接呼ぶ道具（ADR-0501 決定33 の但し書き）。鍵は mise.toml の [tools] の鍵、
// 値はコマンドの名前。
var agentTools = map[string]string{
	"aqua:rtk-ai/rtk": "rtk",
}

// agentScanRoots は、エージェント専用の道具を呼んではならない経路（build・test・CI と必須の検査、ローカルの hook）。
// agentScanSelf は、その中で表そのものを持つファイル。Markdown は文書なので照らさない。
var (
	agentScanRoots = []string{"Makefile", ".makefiles", ".github", "docker", "docker-compose.yaml", ".lefthook.yaml", "scripts"}
	agentScanSelf  = map[string]bool{
		"scripts/versions/agenttools.go":      true,
		"scripts/versions/agenttools_test.go": true,
	}
)

// agentRuleDirs は、エージェントの道具（rtk）の規則の正本を持つディレクトリ —— 命令を拒む・許す形の表と、それで
// 命令を照らすガードと、それらのテスト。道具の名前を字句として持つが、道具を呼ぶ経路ではないので、字句の検査からは
// 外し、拡張子ごとに閉じた扱い（ruleFileKind）で照らす。末尾の / までを接頭辞として照らし、名前が前方一致する隣の
// ディレクトリを巻き込まない。改名や移動で除外が宙に浮かないよう、各々に追跡されたファイルが無ければ落とす。
var agentRuleDirs = []string{"scripts/agent-hook/", "scripts/lib/agentrules/"}

// ruleExecAllow は、規則の正本の中で、起動するプログラムが静的に決まらない呼び出しを許す1件。file と、呼び出しを
// 囲む関数の宣言の名前（関数リテラルの中なら、それを囲む宣言）で名指す。
type ruleExecAllow struct {
	file, fn, reason string
}

// renderClaudeTest は、hook の command を走らせるテストを複数持つ、規則の正本の中のファイル。
const renderClaudeTest = "scripts/lib/agentrules/render_claude_test.go"

// agentRuleExecAllow は、ruleExecAllow の閉じた一覧。どの呼び出しにも当たらない項目は落とす。
var agentRuleExecAllow = []ruleExecAllow{
	{file: "scripts/agent-hook/launch_test.go", fn: "runLaunchInput", reason: "一時ディレクトリに組んだ木の起動部（launch.sh）を走らせる。木の場所は実行時に決まる"},
	{file: "scripts/agent-hook/main_test.go", fn: "Test_main", reason: "テストのバイナリ自身（os.Args[0]）を子として起動し直す"},
	{file: "scripts/agent-hook/launch_test.go", fn: "TestGeneratedHookCommand", reason: "生成した設定から読んだ hook の command を sh -c で走らせる。本文は生成物から実行時に読む"},
	{file: renderClaudeTest, fn: "Test_hookCommand", reason: "hookCommand が組む command を sh -c で走らせる。本文は被テスト関数の戻り値"},
	{file: renderClaudeTest, fn: "checkHookCommandFallback", reason: "hookCommand が組む知らせと打刻の行の command を sh -c で走らせる。本文は被テスト関数の戻り値"},
	{file: renderClaudeTest, fn: "checkHookCommandCodex", reason: "hookCommand が組む Codex の行の command を sh -c で走らせる。本文は被テスト関数の戻り値"},
	{file: "scripts/agent-hook/notify_test.go", fn: "runCodexHook", reason: "RenderCodexHooks で生成した Codex の hook の command を sh -c で走らせる。本文は被テスト関数の戻り値"},
	{file: "scripts/agent-hook/internal/sessionstart/notice_test.go", fn: "exitErr", reason: "指定の終了値で終わる子の誤りを作る。本文は引数の終了値から組む"},
}

// ruleScope は、規則の正本のディレクトリと、その中の許可の一覧。
type ruleScope struct {
	dirs  []string
	allow []ruleExecAllow
}

// ruleKind は、規則の正本の中のファイルの扱い。
type ruleKind int

const (
	ruleGo   ruleKind = iota // 構文木と型で、道具を起動する形を照らす
	ruleData                 // 実行されないデータ。照らさない
	ruleText                 // 外と同じ字句の検査に掛ける（hook が実行する .sh）
)

// ruleDataExts と ruleTextExts は、規則の正本の中の拡張子の閉じた一覧。testdata/ の下はどれもデータ。
var (
	ruleDataExts = map[string]bool{".rules": true, ".jsonl": true}
	ruleTextExts = map[string]bool{".sh": true}
)

// execSpec は、コマンドを起動する関数の、プログラムを受ける引数の位置と、その後ろの引数が始まる位置（-1 は無い）。
// argvSlice は、後ろの引数を []string の1つの引数で受けること —— その先頭（argv[0]）は表示の名前で、起動する
// プログラムではない。
type execSpec struct {
	name, argv int
	argvSlice  bool
}

// osExecPath は、os/exec の import のパス。
const osExecPath = "os/exec"

// execFuncs は、import のパスごとの、コマンドを起動する関数。
var execFuncs = map[string]map[string]execSpec{
	osExecPath: {"Command": {name: 0, argv: 1}, "CommandContext": {name: 1, argv: 2}, "LookPath": {name: 0, argv: -1}},
	"syscall":  {"Exec": {name: 0, argv: 1, argvSlice: true}},
	"os":       {"StartProcess": {name: 0, argv: 1, argvSlice: true}},
}

// shellNames は、-c の次の引数を本文として実行するシェル。shellCFlag は、-c を含む短い option の塊（-c・-ec など）。
// shellOptArg は、値を次の引数で受ける option。shellPassThrough は、本文の中で次の語をコマンドとして実行する builtin。
var (
	shellNames       = map[string]bool{"sh": true, "bash": true, "zsh": true}
	shellCFlag       = regexp.MustCompile(`^-[A-Za-z]*c[A-Za-z]*$`)
	shellOptArg      = map[string]bool{"-o": true, "+o": true}
	shellPassThrough = map[string]bool{"exec": true, "command": true}
)

// index の項目の mode。
const (
	modeFile    = "100644"
	modeExec    = "100755"
	modeSymlink = "120000"
	modeGitlink = "160000"
)

// indexTimeout は、1つの経路の index を列挙して読むまでの上限。
const indexTimeout = 60 * time.Second

var (
	errNoAgentTool     = xerrors.New("エージェント専用の道具の表が空です")
	errAgentToolOrphan = xerrors.New("エージェント専用の道具が mise.toml に宣言されていません")
	errAgentScanEmpty  = xerrors.New("エージェント専用の道具を探す経路に、追跡されたファイルが1つもありません")
	errAgentScanBinary = xerrors.New("エージェント専用の道具を探す経路に、文字でないファイルがあります")
	errAgentScanLink   = xerrors.New("エージェント専用の道具を探す経路に、追跡された symlink があります")
	errAgentToolUsed   = xerrors.New("build・test・CI の経路がエージェント専用の道具を呼んでいます")
	errAgentScanIndex  = xerrors.New("エージェント専用の道具を探す経路の index を読めません")

	errAgentRuleExt        = xerrors.New("規則の正本のディレクトリに、扱いを決めていない拡張子のファイルがあります")
	errAgentRuleParse      = xerrors.New("規則の正本のディレクトリに、Go として読めない .go のファイルがあります")
	errAgentRuleTypes      = xerrors.New("規則の正本の .go の型を調べるのに要る、起動する関数のパッケージを読めません")
	errAgentRuleDynamic    = xerrors.New("規則の正本のディレクトリに、起動するプログラムが静的に決まらない呼び出しがあります")
	errAgentRuleAllowStale = xerrors.New("規則の正本の許可の一覧に、どの呼び出しにも当たらない項目があります")
)

// agentScan は、字句を照らしたファイルの数と、規則の正本の中で型を調べた .go の数。
type agentScan struct {
	text, goFiles int
}

// ruleScan は、規則の正本の中で型を調べた .go の数と、字句を照らしたファイルの数。
type ruleScan struct {
	goFiles, textFiles int
}

// indexFile は、git の index の1件。body は index の blob の中身（gitlink は読まないので nil）。
type indexFile struct {
	path, mode string
	body       []byte
}

// indexReader は、root の index のうち path の下にある項目を、中身ごと返します。列挙と読みを同じ index から取る
// —— 作業ツリーから読むと、消えて index に残るファイル（commit に入りうる）を開けずに落ちるか、黙って見落とす。
type indexReader func(root, path string) ([]indexFile, error)

// checkAgentTools は、tools の各道具が mise.toml に宣言され、roots の下の index のどのファイルにも、その鍵と
// コマンドの名前が現れないことを確かめます。rules.dirs の下は checkRuleDirs が照らす。照らしたファイルの数を返す。
func checkAgentTools(entries []misetoml.Entry, tools map[string]string, roots []string, rules ruleScope, read indexReader, root string) (agentScan, error) {
	var none agentScan
	patterns, err := agentPatterns(entries, tools)
	if err != nil {
		return none, err
	}
	files, err := readRoots(root, roots, read)
	if err != nil {
		return none, err
	}
	n, err := scanAgentFiles(files, patterns, rules.dirs)
	if err != nil {
		return none, err
	}
	names := make(map[string]bool, len(tools))
	for _, name := range tools {
		names[name] = true
	}
	r, err := checkRuleDirs(root, rules, read, names, patterns)
	if err != nil {
		return none, err
	}

	return agentScan{text: n + r.textFiles, goFiles: r.goFiles}, nil
}

// agentPatterns は、tools の各道具の鍵とコマンドの名前に当たる式を返します。表が空か、表の道具が mise.toml に
// 無ければ誤り。
func agentPatterns(entries []misetoml.Entry, tools map[string]string) ([]*regexp.Regexp, error) {
	if len(tools) == 0 {
		return nil, errNoAgentTool
	}
	keys := make([]string, 0, len(tools))
	for k := range tools {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	patterns := make([]*regexp.Regexp, 0, 2*len(keys))
	for _, k := range keys {
		if _, ok := misetoml.Lookup(entries, k); !ok {
			return nil, xerrors.Wrapf(errAgentToolOrphan, "%s", k)
		}
		patterns = append(patterns, regexp.MustCompile(regexp.QuoteMeta(k)), commandPattern(tools[k]))
	}

	return patterns, nil
}

// readRoots は、roots の各経路の index の項目を返します。経路の宣言が空か、index に項目が1つも無い経路があれば
// 誤り —— 探す範囲が黙って縮む。
func readRoots(root string, roots []string, read indexReader) ([]indexFile, error) {
	if len(roots) == 0 {
		return nil, xerrors.Wrapf(errAgentScanEmpty, "探す経路の宣言が空です")
	}
	var files []indexFile
	for _, r := range roots {
		got, err := read(root, r)
		if err != nil {
			return nil, err
		}
		if len(got) == 0 {
			return nil, xerrors.Wrapf(errAgentScanEmpty, "%s", r)
		}
		files = append(files, got...)
	}

	return files, nil
}

// scanAgentFiles は、files のうち Markdown と表そのものと ruleDirs の下を除いた通常のファイルを patterns で照らし、
// 照らした数を返します。symlink、通常のファイルでない項目、当たった行があれば誤り。照らすものが残らなければ誤り。
func scanAgentFiles(files []indexFile, patterns []*regexp.Regexp, ruleDirs []string) (int, error) {
	var hits []string
	scanned := 0
	for _, f := range files {
		if agentScanSelf[f.path] || strings.HasSuffix(f.path, ".md") || underDirs(f.path, ruleDirs) {
			continue
		}
		if err := regularFile(f); err != nil {
			return 0, err
		}
		found, err := grepBytes(f.path, f.body, patterns)
		if err != nil {
			return 0, err
		}
		scanned++
		for _, line := range found {
			hits = append(hits, fmt.Sprintf("%s:%d", f.path, line))
		}
	}
	if len(hits) > 0 {
		return 0, xerrors.Wrapf(errAgentToolUsed, "%s", strings.Join(hits, ", "))
	}
	if scanned == 0 {
		return 0, xerrors.Wrapf(errAgentScanEmpty, "除外の後に照らすファイルが残りません")
	}

	return scanned, nil
}

// underDirs は、p が dirs のどれかを接頭辞に持つかを返します。
func underDirs(p string, dirs []string) bool {
	for _, d := range dirs {
		if strings.HasPrefix(p, d) {
			return true
		}
	}

	return false
}

// regularFile は、f が通常のファイル（実行の mode を含む）でなければ誤りを返します。symlink は指す先が木の外で
// ありうるので読まない。
func regularFile(f indexFile) error {
	switch f.mode {
	case modeFile, modeExec:
		return nil
	case modeSymlink:
		return xerrors.Wrapf(errAgentScanLink, "%s", f.path)
	}

	return xerrors.Wrapf(errAgentScanIndex, "%s は通常のファイルではありません（mode %s）", f.path, f.mode)
}

// checkRuleDirs は、rules.dirs の下の index の項目を ruleFileKind の扱いで照らします。.sh は patterns で字句を照らし、
// .go は型を調べて names の道具を起動する形（fileExecFindings）を拒み、起動するプログラムが静的に決まらない呼び出しは
// rules.allow に無ければ拒む。ディレクトリの宣言が空、追跡されたファイルが無いディレクトリ、.go が1つも無い、の
// どれも errAgentScanEmpty。
func checkRuleDirs(root string, rules ruleScope, read indexReader, names map[string]bool, patterns []*regexp.Regexp) (ruleScan, error) {
	var none ruleScan
	files, err := readRoots(root, rules.dirs, read)
	if err != nil {
		return none, err
	}
	gos, texts, hits, err := classifyRuleFiles(files, patterns)
	if err != nil {
		return none, err
	}
	if len(gos) == 0 {
		return none, xerrors.Wrapf(errAgentScanEmpty, "規則の正本のディレクトリに .go のファイルが1つもありません")
	}
	findings, err := inspectRuleGo(gos, names)
	if err != nil {
		return none, err
	}
	used, dynamic, err := splitRuleFindings(findings, rules.allow)
	if err != nil {
		return none, err
	}
	if hits = append(hits, used...); len(hits) > 0 {
		return none, xerrors.Wrapf(errAgentToolUsed, "%s", strings.Join(hits, ", "))
	}
	if len(dynamic) > 0 {
		return none, xerrors.Wrapf(errAgentRuleDynamic, "%s", strings.Join(dynamic, ", "))
	}

	return ruleScan{goFiles: len(gos), textFiles: texts}, nil
}

// classifyRuleFiles は、規則の正本の中の files を扱いごとに分けます。.go を返し、.sh は patterns で照らして数と
// 当たった行を返し、データは飛ばす。通常のファイルでない項目と、扱いを決めていない拡張子は誤り。
func classifyRuleFiles(files []indexFile, patterns []*regexp.Regexp) ([]indexFile, int, []string, error) {
	var gos []indexFile
	var hits []string
	texts := 0
	for _, f := range files {
		if err := regularFile(f); err != nil {
			return nil, 0, nil, err
		}
		kind, err := ruleFileKind(f.path)
		if err != nil {
			return nil, 0, nil, err
		}
		switch kind {
		case ruleGo:
			gos = append(gos, f)
		case ruleText:
			found, err := grepBytes(f.path, f.body, patterns)
			if err != nil {
				return nil, 0, nil, err
			}
			texts++
			for _, line := range found {
				hits = append(hits, fmt.Sprintf("%s:%d", f.path, line))
			}
		case ruleData:
		}
	}

	return gos, texts, hits, nil
}

// ruleFileKind は、規則の正本の中のファイル p の扱いを返します。testdata/ の下はデータ、.go は ruleGo、
// ruleDataExts はデータ、ruleTextExts は ruleText。それ以外は扱いを決めていないので errAgentRuleExt。
func ruleFileKind(p string) (ruleKind, error) {
	ext := path.Ext(p)
	switch {
	case strings.Contains("/"+p, "/testdata/"), ruleDataExts[ext]:
		return ruleData, nil
	case ext == ".go":
		return ruleGo, nil
	case ruleTextExts[ext]:
		return ruleText, nil
	}

	return 0, xerrors.Wrapf(errAgentRuleExt, "%s", p)
}

// ruleFinding は、規則の正本の .go の中の1件。used は道具を起動すること、why は起動するプログラムが静的に決まらない
// 理由。fn は呼び出しを囲む関数の宣言の名前（パッケージの水準なら空）。
type ruleFinding struct {
	file string
	line int
	fn   string
	used bool
	why  string
}

// inspectRuleGo は、gos を index の中身から Go として読み、ディレクトリとパッケージの名前の組ごとに型を調べて、
// 道具を起動する形と静的に決まらない呼び出しを返します。読めない .go は errAgentRuleParse —— 黙って飛ばすと、
// そのファイルの起動の形を照らさないまま通る。
func inspectRuleGo(gos []indexFile, names map[string]bool) ([]ruleFinding, error) {
	fset := token.NewFileSet()
	pkgs := map[string][]*ast.File{}
	paths := map[*ast.File]string{}
	var keys []string
	for _, g := range gos {
		f, err := parser.ParseFile(fset, g.path, g.body, parser.SkipObjectResolution)
		if err != nil {
			return nil, xerrors.Wrapf(errAgentRuleParse, "%s: %v", g.path, err)
		}
		k := path.Dir(g.path) + " " + f.Name.Name
		if _, ok := pkgs[k]; !ok {
			keys = append(keys, k)
		}
		pkgs[k] = append(pkgs[k], f)
		paths[f] = g.path
	}
	sort.Strings(keys)
	imp := newRuleImporter()
	var findings []ruleFinding
	for _, k := range keys {
		got, err := checkRulePackage(fset, pkgs[k], paths, imp, names)
		if err != nil {
			return nil, err
		}
		findings = append(findings, got...)
	}

	return findings, nil
}

// checkRulePackage は、1つのパッケージの files の型を調べ、各ファイルの fileExecFindings を返します。型の誤りは
// 落とさない —— 起動する関数のパッケージのほかは依存を読まないので、依存の名前は型の誤りになる。起動する関数の
// パッケージを読めなければ、呼び出しを見分けられないので errAgentRuleTypes。
func checkRulePackage(fset *token.FileSet, files []*ast.File, paths map[*ast.File]string, imp *ruleImporter, names map[string]bool) ([]ruleFinding, error) {
	info := newRuleInfo()
	conf := types.Config{Importer: imp, Error: func(error) {
		// 型の誤りは上の理由で落とさないので、受け取って捨てる。
	}}
	_, _ = conf.Check(files[0].Name.Name, fset, files, info) // 誤りは上の理由で落とさない
	if len(imp.failed) > 0 {
		return nil, xerrors.Wrapf(errAgentRuleTypes, "%s", strings.Join(imp.failed, ", "))
	}
	var findings []ruleFinding
	for _, f := range files {
		findings = append(findings, fileExecFindings(fset, paths[f], f, info, names)...)
	}

	return findings, nil
}

// ruleImporter は、execFuncs のパッケージだけを std から読み、ほかは中身の無いパッケージで代える Importer。依存を
// 読まないので速く、index の外（作業ツリーや module の cache）に依らない。読めなかった execFuncs のパッケージを
// failed に積む。
type ruleImporter struct {
	std    types.Importer
	fakes  map[string]*types.Package
	failed []string
}

// newRuleImporter は、std をコンパイラの export data から読む ruleImporter を返します。
func newRuleImporter() *ruleImporter {
	return &ruleImporter{std: importer.Default(), fakes: map[string]*types.Package{}}
}

// Import は、p が execFuncs のパッケージなら std から読み、そうでなければ（読めなかったときも）中身の無い
// パッケージを返します。
func (r *ruleImporter) Import(p string) (*types.Package, error) {
	if _, ok := execFuncs[p]; ok {
		pkg, err := r.std.Import(p)
		if err == nil {
			return pkg, nil
		}
		r.failed = append(r.failed, fmt.Sprintf("%s: %v", p, err))
	}
	if pkg, ok := r.fakes[p]; ok {
		return pkg, nil
	}
	pkg := types.NewPackage(p, path.Base(p))
	pkg.MarkComplete()
	r.fakes[p] = pkg

	return pkg, nil
}

// newRuleInfo は、fileExecFindings が読む型の情報の入れ物を返します。
func newRuleInfo() *types.Info {
	return &types.Info{
		Types:      map[ast.Expr]types.TypeAndValue{},
		Uses:       map[*ast.Ident]types.Object{},
		Defs:       map[*ast.Ident]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{},
	}
}

// fileExecFindings は、f の中の execNodeVerdicts を、囲む関数の宣言の名前と rel:line で返します。
func fileExecFindings(fset *token.FileSet, rel string, f *ast.File, info *types.Info, names map[string]bool) []ruleFinding {
	callees := execCallees(f)
	var out []ruleFinding
	for _, d := range f.Decls {
		fn := ""
		if fd, ok := d.(*ast.FuncDecl); ok {
			fn = fd.Name.Name
		}
		ast.Inspect(d, func(n ast.Node) bool {
			for _, v := range execNodeVerdicts(n, callees, info, names) {
				out = append(out, ruleFinding{file: rel, line: fset.Position(v.pos).Line, fn: fn, used: v.used, why: v.why})
			}

			return true
		})
	}

	return out
}

// execCallees は、n の中の呼び出しの呼び先の名前（括弧を外し、選択式なら選んだ名前）を返します。ここに無い
// 起動する関数への参照は、値として持ち回されていて静的に追えない。
func execCallees(n ast.Node) map[*ast.Ident]bool {
	callees := map[*ast.Ident]bool{}
	ast.Inspect(n, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			if id := execFuncIdent(call.Fun); id != nil {
				callees[id] = true
			}
		}

		return true
	})

	return callees
}

// execFuncIdent は、呼び先の式 e の括弧を外し、名前ならそれを、選択式なら選んだ名前を返します。ほかは nil。
func execFuncIdent(e ast.Expr) *ast.Ident {
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		return x
	case *ast.SelectorExpr:
		return x.Sel
	}

	return nil
}

// execSpecOfObj は、obj が execFuncs の関数（メソッドでない）なら、その execSpec を返します。宣言で見るので、
// import の別名・dot import・同じ名前のローカルの名前を区別する。
func execSpecOfObj(obj types.Object) (execSpec, bool) {
	fn, ok := obj.(*types.Func)
	if !ok || fn.Pkg() == nil {
		return execSpec{}, false
	}
	if sig, ok := fn.Type().(*types.Signature); !ok || sig.Recv() != nil {
		return execSpec{}, false
	}
	spec, ok := execFuncs[fn.Pkg().Path()][fn.Name()]

	return spec, ok
}

// execVerdict は、起動の形の1件の判定。used は道具を起動すること、why は起動するプログラムが静的に決まらない理由。
type execVerdict struct {
	pos  token.Pos
	used bool
	why  string
}

// execNodeVerdicts は、n が道具を起動する形か、起動するプログラムが静的に決まらない形なら、その判定を返します。
// 見るのは、execFuncs の呼び出し、Path を持つ exec.Cmd の literal、exec.Cmd の Path への代入、呼び出しの外での
// execFuncs の参照（callees に無いもの）。
func execNodeVerdicts(n ast.Node, callees map[*ast.Ident]bool, info *types.Info, names map[string]bool) []execVerdict {
	switch x := n.(type) {
	case *ast.CallExpr:
		id := execFuncIdent(x.Fun)
		if id == nil {
			return nil
		}
		if spec, ok := execSpecOfObj(info.Uses[id]); ok {
			prog, args, known := callExecArgs(x, spec, info)

			return judgeExec(x.Pos(), prog, args, known, info, names)
		}
	case *ast.CompositeLit:
		if prog, args, known, ok := cmdLiteralArgs(x, info); ok {
			return judgeExec(x.Pos(), prog, args, known, info, names)
		}
	case *ast.AssignStmt:
		var out []execVerdict
		for _, rhs := range cmdPathAssign(x, info) {
			out = append(out, judgeExec(rhs.Pos(), rhs, nil, false, info, names)...)
		}

		return out
	case *ast.Ident:
		if _, ok := execSpecOfObj(info.Uses[x]); ok && !callees[x] {
			return []execVerdict{{pos: x.Pos(), why: "起動する関数を呼び出しの外で参照しています（静的に追えません）"}}
		}
	}

	return nil
}

// callExecArgs は、spec の関数の呼び出し call から、起動するプログラムの式と、その後ろの引数と、後ろの引数が静的に
// 並べられるかを返します。可変長の引数と argv は、[]string の literal なら要素へ展開し、そうでなければ並べられない。
// argv の先頭は表示の名前なので外す。
func callExecArgs(call *ast.CallExpr, spec execSpec, info *types.Info) (ast.Expr, []ast.Expr, bool) {
	if spec.name >= len(call.Args) {
		return nil, nil, false
	}
	prog := call.Args[spec.name]
	if spec.argv < 0 {
		return prog, nil, true
	}
	if spec.argv >= len(call.Args) {
		return prog, nil, false
	}
	if spec.argvSlice {
		elems, ok := sliceElems(call.Args[spec.argv], info)
		if !ok {
			return prog, nil, false
		}

		return prog, dropArgv0(elems), true
	}
	rest := call.Args[spec.argv:]
	if !call.Ellipsis.IsValid() {
		return prog, rest, true
	}
	elems, ok := sliceElems(rest[len(rest)-1], info)
	if !ok {
		return prog, nil, false
	}

	return prog, append(append([]ast.Expr{}, rest[:len(rest)-1]...), elems...), true
}

// dropArgv0 は、argv の先頭（表示の名前）を外した残りを返します。
func dropArgv0(argv []ast.Expr) []ast.Expr {
	if len(argv) == 0 {
		return nil
	}

	return argv[1:]
}

// cmdLiteralArgs は、lit が Path を持つ exec.Cmd の literal なら、Path の式と、Args の先頭を外した残りと、Args が
// 静的に並べられるかを返します。Path の無い literal は、後の代入（cmdPathAssign）が見るので対象にしない。
func cmdLiteralArgs(lit *ast.CompositeLit, info *types.Info) (ast.Expr, []ast.Expr, bool, bool) {
	if !isExecCmd(info.Types[lit].Type) {
		return nil, nil, false, false
	}
	var prog, argv ast.Expr
	for _, el := range lit.Elts {
		kv, ok := el.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		if key, ok := kv.Key.(*ast.Ident); ok && key.Name == "Path" {
			prog = kv.Value
		} else if ok && key.Name == "Args" {
			argv = kv.Value
		}
	}
	if prog == nil {
		return nil, nil, false, false
	}
	if argv == nil {
		return prog, nil, true, true
	}
	elems, ok := sliceElems(argv, info)

	return prog, dropArgv0(elems), ok, true
}

// cmdPathAssign は、as のうち exec.Cmd の Path へ代入する右辺を返します。左辺と右辺の数が違う（多値の）代入は、
// 右辺を対にできないので返さない。
func cmdPathAssign(as *ast.AssignStmt, info *types.Info) []ast.Expr {
	if len(as.Lhs) != len(as.Rhs) {
		return nil
	}
	var out []ast.Expr
	for i, l := range as.Lhs {
		sel, ok := l.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Path" {
			continue
		}
		if s := info.Selections[sel]; s != nil && isExecCmd(s.Recv()) {
			out = append(out, as.Rhs[i])
		}
	}

	return out
}

// isExecCmd は、t が os/exec の Cmd かその pointer かを返します。
func isExecCmd(t types.Type) bool {
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	named, ok := t.(*types.Named)
	if !ok {
		return false
	}
	obj := named.Obj()

	return obj.Pkg() != nil && obj.Pkg().Path() == osExecPath && obj.Name() == "Cmd"
}

// sliceElems は、e が slice の literal なら、要素を添字の順に返します（添字の欠けたところは nil）。添字を定数で
// 決められないか、literal でなければ false。
func sliceElems(e ast.Expr, info *types.Info) ([]ast.Expr, bool) {
	lit, ok := ast.Unparen(e).(*ast.CompositeLit)
	if !ok {
		return nil, false
	}
	byIndex := map[int64]ast.Expr{}
	next, size := int64(0), int64(0)
	for _, el := range lit.Elts {
		if kv, ok := el.(*ast.KeyValueExpr); ok {
			i, exact := constant.Int64Val(constant.ToInt(info.Types[kv.Key].Value))
			if !exact || i < 0 {
				return nil, false
			}
			next, el = i, kv.Value
		}
		byIndex[next] = el
		next++
		size = max(size, next)
	}
	var out []ast.Expr
	for i := range size {
		out = append(out, byIndex[i])
	}

	return out, true
}

// stringValue は、e の文字列の定数の値を返します。型を調べた結果の定数の値を使うので、literal・定数・連結・
// string の変換を解き、同じ名前の引数や変数（実行時に決まるもの）は解かない。nil（添字の欠けた要素）は空の文字列。
func stringValue(e ast.Expr, info *types.Info) (string, bool) {
	if e == nil {
		return "", true
	}
	tv, ok := info.Types[ast.Unparen(e)]
	if !ok || tv.Value == nil || tv.Value.Kind() != constant.String {
		return "", false
	}

	return constant.StringVal(tv.Value), true
}

// judgeExec は、起動するプログラム prog とその後ろの引数 args の判定を返します。prog の base name が道具なら起動。
// シェルなら、-c の本文（shellBody）のコマンド語に道具があれば起動。prog が静的に決まらない、シェルの引数が並べ
// られない、本文が実行時に決まる、本文を shell として読めない、のどれも静的に決まらない。
func judgeExec(pos token.Pos, prog ast.Expr, args []ast.Expr, known bool, info *types.Info, names map[string]bool) []execVerdict {
	name, ok := stringValue(prog, info)
	if prog == nil || !ok {
		return []execVerdict{{pos: pos, why: "起動する名前が静的に決まりません"}}
	}
	base := path.Base(name)
	if names[base] {
		return []execVerdict{{pos: pos, used: true}}
	}
	if !shellNames[base] {
		return nil
	}
	if !known {
		return []execVerdict{{pos: pos, why: "シェルの引数が静的に決まりません"}}
	}
	body, found, why := shellBody(args, info)
	if why != "" {
		return []execVerdict{{pos: pos, why: why}}
	}
	if !found {
		return nil
	}
	hit, err := shellBodyHit(body, names)
	if err != nil {
		return []execVerdict{{pos: pos, why: "-c の本文を shell として読めません"}}
	}
	if hit {
		return []execVerdict{{pos: pos, used: true}}
	}

	return nil
}

// shellBody は、シェルの引数 args から -c の本文（-c を含む option の次のちょうど1つの引数）を返します。本文より
// 後ろは位置引数（$0・$1…）で、本文ではない。最初の operand（- でも + でも始まらない引数）より前に -c が無ければ、
// operand はスクリプトのファイルなので found は false。-c より前の option か本文が静的に決まらなければ why。
func shellBody(args []ast.Expr, info *types.Info) (string, bool, string) {
	for i := 0; i < len(args); i++ {
		v, ok := stringValue(args[i], info)
		switch {
		case !ok:
			return "", false, "シェルの option が静的に決まりません"
		case shellCFlag.MatchString(v):
			if i+1 >= len(args) {
				return "", false, ""
			}
			body, ok := stringValue(args[i+1], info)
			if !ok {
				return "", false, "-c の本文が静的に決まりません"
			}

			return body, true, ""
		case shellOptArg[v]:
			i++
		case !strings.HasPrefix(v, "-") && !strings.HasPrefix(v, "+"):
			return "", false, ""
		}
	}

	return "", false, ""
}

// shellBodyHit は、シェルの本文 body の各コマンドのコマンド語（; && || | の後ろを含み、引用を外した値。exec・
// command は次の語）の base name が names のどれかなら true を返します。echo の引数などの語は見ない。
func shellBodyHit(body string, names map[string]bool) (bool, error) {
	calls, err := shcall.Parse(body, syntax.LangBash)
	if err != nil {
		return false, err
	}
	for _, c := range calls {
		i := 0
		for i < len(c.Words)-1 && c.Literal[i] && shellPassThrough[c.Words[i]] {
			i++
		}
		if c.Literal[i] && names[path.Base(c.Words[i])] {
			return true, nil
		}
	}

	return false, nil
}

// splitRuleFindings は、findings を道具を起動するものと静的に決まらないものに分けて rel:line で返します。静的に
// 決まらないもののうち、allow のファイルと関数に当たるものは外す。どれにも当たらない allow の項目は
// errAgentRuleAllowStale —— 許可が宙に浮いたまま、同じ関数へ後から入った呼び出しを黙って通さないため。
func splitRuleFindings(findings []ruleFinding, allow []ruleExecAllow) ([]string, []string, error) {
	var used, dynamic []string
	matched := make([]bool, len(allow))
findings:
	for _, f := range findings {
		at := fmt.Sprintf("%s:%d", f.file, f.line)
		if f.used {
			used = append(used, at)

			continue
		}
		for i, a := range allow {
			if a.file == f.file && a.fn == f.fn {
				matched[i] = true

				continue findings
			}
		}
		dynamic = append(dynamic, fmt.Sprintf("%s（%s・%s）", at, f.fn, f.why))
	}
	for i, a := range allow {
		if !matched[i] {
			return nil, nil, xerrors.Wrapf(errAgentRuleAllowStale, "%s の %s", a.file, a.fn)
		}
	}

	return used, dynamic, nil
}

// commandPattern は、name をコマンドとして呼ぶ字句に当たる式を返します。前は行頭・語でない文字・tab で始まる行
// （make のレシピ）の接頭辞（`-`・`@`・`+`）で、後ろは行末か語でない文字。`x-rtk-y`・`-rtk`（引数）・`foo.rtk`・
// `rtk.json` は名前の一部とみなす。
func commandPattern(name string) *regexp.Regexp {
	return regexp.MustCompile(`(^\t[-@+ \t]*|^|[^A-Za-z0-9_.-])` + regexp.QuoteMeta(name) + `($|[^A-Za-z0-9_.-])`)
}

// grepBytes は、name の中身 b の行のうち patterns のどれかに当たる行の番号を返します。NUL を含む中身は文字として
// 照らせないので errAgentScanBinary。
func grepBytes(name string, b []byte, patterns []*regexp.Regexp) ([]int, error) {
	if bytes.IndexByte(b, 0) >= 0 {
		return nil, xerrors.Wrapf(errAgentScanBinary, "%s", name)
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
		return nil, xerrors.Wrapf(err, "%s", name)
	}

	return lines, nil
}

// gitIndexFiles は、root の index のうち path の下にある項目を、index の blob の中身ごと返します。手元で入れた依存や
// 組んだバイナリのような追跡されないファイルは返さない。git には hook が渡す GIT_DIR・GIT_INDEX_FILE を外した env を
// 渡す（継ぐと root でない index を読む）。
func gitIndexFiles(root, path string) ([]indexFile, error) {
	env, err := gitenv.Env(os.Environ())
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), indexTimeout)
	defer cancel()
	ls := exec.CommandContext(ctx, "git", "-c", "core.hooksPath=/dev/null", "-c", "core.quotepath=false", //nolint:gosec // G204: path は agentScanRoots の固定の経路
		"ls-files", "-s", "-z", "--", path)
	ls.Dir = root
	ls.Env = env
	out, err := ls.Output()
	if err != nil {
		return nil, xerrors.Wrapf(err, "git ls-files -s -- %s", path)
	}
	files, err := parseLsFiles(out)
	if err != nil {
		return nil, err
	}
	var oids []string
	var idx []int
	for i, f := range files {
		if f.mode != modeGitlink {
			oids = append(oids, f.oid)
			idx = append(idx, i)
		}
	}
	result := make([]indexFile, len(files))
	for i, f := range files {
		result[i] = indexFile{path: f.path, mode: f.mode}
	}
	if len(oids) == 0 {
		return result, nil
	}
	cat := exec.CommandContext(ctx, "git", "--no-replace-objects", "-c", "core.hooksPath=/dev/null", "cat-file", "--batch")
	cat.Dir = root
	cat.Env = env
	cat.Stdin = strings.NewReader(strings.Join(oids, "\n") + "\n")
	body, err := cat.Output()
	if err != nil {
		return nil, xerrors.Wrapf(err, "git cat-file --batch（%s）", path)
	}
	blobs, err := parseCatFile(body, oids)
	if err != nil {
		return nil, xerrors.Wrapf(err, "%s", path)
	}
	for k, i := range idx {
		result[i].body = blobs[k]
	}

	return result, nil
}

// lsEntry は、`git ls-files -s` の1件。
type lsEntry struct {
	mode, oid, path string
}

// parseLsFiles は、`git ls-files -s -z` の出力（`<mode> <oid> <stage>\t<path>` を NUL で区切る）を読みます。解決して
// いない項目（stage が 0 でない）は、どの版を照らすか決まらないので errAgentScanIndex。
func parseLsFiles(out []byte) ([]lsEntry, error) {
	var entries []lsEntry
	for _, rec := range strings.Split(string(out), "\x00") {
		if rec == "" {
			continue
		}
		meta, path, ok := strings.Cut(rec, "\t")
		fields := strings.Fields(meta)
		if !ok || path == "" || len(fields) != 3 {
			return nil, xerrors.Wrapf(errAgentScanIndex, "ls-files の項目を読めません: %q", rec)
		}
		if fields[2] != "0" {
			return nil, xerrors.Wrapf(errAgentScanIndex, "%s は解決していません（stage %s）", path, fields[2])
		}
		entries = append(entries, lsEntry{mode: fields[0], oid: fields[1], path: path})
	}

	return entries, nil
}

// parseCatFile は、`git cat-file --batch` に oids を順に渡した出力から、各 blob の中身を同じ順で返します。見出しが
// 欠ける、blob でない、名前が食い違う、中身が短い、余りがある、のどれも errAgentScanIndex —— 読めない blob を
// 飛ばすと、その中身を照らさないまま件数だけが減る。
func parseCatFile(out []byte, oids []string) ([][]byte, error) {
	r := bufio.NewReader(bytes.NewReader(out))
	blobs := make([][]byte, 0, len(oids))
	for _, oid := range oids {
		header, err := r.ReadString('\n')
		if err != nil {
			return nil, xerrors.Wrapf(errAgentScanIndex, "%s の見出しがありません", oid)
		}
		fields := strings.Fields(header)
		if len(fields) != 3 || fields[0] != oid || fields[1] != "blob" {
			return nil, xerrors.Wrapf(errAgentScanIndex, "%s を blob として読めません: %q", oid, strings.TrimSpace(header))
		}
		size, err := strconv.Atoi(fields[2])
		if err != nil || size < 0 {
			return nil, xerrors.Wrapf(errAgentScanIndex, "%s の大きさを読めません: %q", oid, strings.TrimSpace(header))
		}
		body := make([]byte, size)
		if _, err := io.ReadFull(r, body); err != nil {
			return nil, xerrors.Wrapf(errAgentScanIndex, "%s の中身が短すぎます", oid)
		}
		if b, err := r.ReadByte(); err != nil || b != '\n' {
			return nil, xerrors.Wrapf(errAgentScanIndex, "%s の中身の後に改行がありません", oid)
		}
		blobs = append(blobs, body)
	}
	if _, err := r.ReadByte(); !xerrors.Is(err, io.EOF) {
		return nil, xerrors.Wrapf(errAgentScanIndex, "cat-file の出力に余りがあります")
	}

	return blobs, nil
}

// indexMise は、照らすファイルと同じ index から mise.toml を読みます。作業ツリーから読むと、1回の起動の中で表は
// 作業ツリー、照らす中身は index と、読む元が割れる。
func indexMise(root string, read indexReader) ([]misetoml.Entry, error) {
	got, err := read(root, miseFile)
	if err != nil {
		return nil, err
	}
	if len(got) != 1 || got[0].path != miseFile || (got[0].mode != modeFile && got[0].mode != modeExec) {
		return nil, xerrors.Wrapf(errAgentScanIndex, "%s が index に通常のファイルとして1件ありません", miseFile)
	}

	return misetoml.Parse(got[0].body)
}

// runAgentCheck は、root の index の mise.toml を読み、エージェント専用の道具の検査を走らせて結果を out へ出します。
func runAgentCheck(root string, out io.Writer, tools map[string]string, roots []string, rules ruleScope, read indexReader) error {
	entries, err := indexMise(root, read)
	if err != nil {
		return err
	}
	n, err := checkAgentTools(entries, tools, roots, rules, read, root)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "✅ versions: エージェント専用の道具 %d 件を、%s の下の追跡されたファイル %d 件（Markdown と表そのものと、規則の正本の %s の .go とデータを除く）のどれも呼んでおらず、規則の正本の .go %d 件に、対象の起動の形を検出しませんでした\n",
		len(tools), strings.Join(roots, "・"), n.text, strings.Join(rules.dirs, "・"), n.goFiles)

	return nil
}
