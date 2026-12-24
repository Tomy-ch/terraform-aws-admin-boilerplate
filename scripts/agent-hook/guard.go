package main

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"terraform-aws-boilerplate/scripts/lib/agentrules"
	"terraform-aws-boilerplate/scripts/lib/branchdecl"
	"terraform-aws-boilerplate/scripts/lib/makedecl"
	"terraform-aws-boilerplate/scripts/lib/shcall"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// maxDepth は、包みと `-c` の入れ子を剥がす深さの上限。超えれば判定しない（規則なし）。
const maxDepth = 8

// word は、guard が読む1つの語。prefix は語の先頭の字面で決まる部分（代入の名前を読むため）。
type word struct {
	text    string
	prefix  string
	literal bool
	// single は、展開の後も1語に留まることが構文から決まるか。
	single bool
}

// guard は command-guard の判定。project は起動部と行の表の木の直下（S）、tree は hook の入力の cwd の木の直下（T。
// git の作業ツリーの外なら空）、toplevel は `git -C` の先のディレクトリから、その木の直下を返す。
type guard struct {
	project string
	tree    string
	// treeErr は、cwd の木の直下を問うたときの誤り。errNoToplevel は木の外であること。
	treeErr  error
	cwd      string
	toplevel func(dir string) (string, error)
	// expired は、hook の期限を過ぎたか。nil なら期限を見ない。
	expired func() bool
}

// 決まった判定の行。表の外の判定（make・読めないコマンド）の ID と理由。
var (
	decUnparsable = agentrules.Decision{
		Verdict: agentrules.Deny, ID: "guard.unparsable",
		Reason: "shell として読めず、監視する道具の名前を含むコマンドは走らせない", Basis: "計画 D10",
	}
	decMakeDeny = agentrules.Decision{
		Verdict: agentrules.Deny, ID: "make.deny",
		Reason: "実環境へ apply する make target は走らせない",
		Basis:  "make の入口の分類（scripts/lib/agentrules）",
	}
	decMakeAsk = agentrules.Decision{
		Verdict: agentrules.Ask, ID: "make.ask",
		Reason: "実環境か GitHub の設定に書く、取り消しにくい make target は確かめてから走らせる",
		Basis:  "make の入口の分類（scripts/lib/agentrules）",
	}
	decMakeUnmask = agentrules.Decision{
		Verdict: agentrules.Deny, ID: "make.unmask",
		Reason: "伏せた出力を伏せずに出す代入を付けて走らせない（所有者が端末で読む）", Basis: "計画 7.2",
	}
)

// none は、当たる判定の無いこと。
var none = agentrules.Decision{Verdict: agentrules.None}

// decide は、command（cwd で走る）への判定を返します。
func (g guard) decide(command, cwd string) agentrules.Decision {
	return g.script(command, cwd, 0)
}

// script は、shell のコマンド列 src（cwd で走り始める）の判定を返します。読めなければ、監視する道具の名前を含むときだけ deny。
func (g guard) script(src, cwd string, depth int) agentrules.Decision {
	calls, file, ok := parseShell(src)
	if !ok {
		if mentionsTool(src) {
			return decUnparsable
		}

		return none
	}

	return g.calls(calls, cwdMap(file, cwd), depth)
}

// parseShell は、command を bash として読み、読めなければ zsh として読みます。起動の並びと構文木を返す。
func parseShell(command string) ([]shcall.Call, *syntax.File, bool) {
	for _, lang := range []syntax.LangVariant{syntax.LangBash, syntax.LangZsh} {
		calls, err := shcall.Parse(command, lang)
		if err != nil {
			continue
		}
		file, err := syntax.NewParser(syntax.Variant(lang)).Parse(strings.NewReader(command), "")
		if err != nil {
			continue
		}

		return calls, file, true
	}

	return nil, nil, false
}

// cwdMap は、構文木の各起動（最初の語の位置）が走るディレクトリを返します。
//
// 字面で決まる `cd <dir>` は、成り立てば移った先、失敗すれば元のディレクトリのまま後ろへ進む。`&&` の右は左が成り立った
// 経路、`||` の右は左が失敗した経路で走り、2つの経路は次の文へ進むときにだけ合わさる（違えば空＝決まらない）。subshell・
// パイプの両辺・コマンド置換・`&`・関数の本文の中の cd は外へ及ばない。分岐と繰り返しの中で cd したか、cd の先が字面で
// 決まらなければ、その後ろのディレクトリは空とする。
func cwdMap(f *syntax.File, cwd string) map[int]string {
	w := cwdWalker{out: map[int]string{}}
	w.stmts(f.Stmts, cwd)

	return w.out
}

// mergeDir は、2つの経路のディレクトリを合わせます。違えば空（決まらない）。
func mergeDir(a, b string) string {
	if a == b {
		return a
	}

	return ""
}

// cwdWalker は、cwdMap の走査の状態。out は起動の位置から走るディレクトリへの map。各メソッドは、成り立った経路と
// 失敗した経路の、後ろへ進むディレクトリを返す。
type cwdWalker struct {
	out map[int]string
}

// inner は、語や式の中のコマンド置換・プロセス置換を dir で読みます（中の cd は外へ及ばない）。
func (w cwdWalker) inner(n syntax.Node, dir string) {
	syntax.Walk(n, func(m syntax.Node) bool {
		switch x := m.(type) {
		case *syntax.CmdSubst:
			w.stmts(x.Stmts, dir)

			return false
		case *syntax.ProcSubst:
			w.stmts(x.Stmts, dir)

			return false
		}

		return true
	})
}

// branch は、走るかが決まらない本文を dir で読み、本文がディレクトリを変えうるなら空を返します。
func (w cwdWalker) branch(body []*syntax.Stmt, dir string) string {
	ok, fail := w.stmts(body, dir)
	if ok != dir || fail != dir {
		return ""
	}

	return dir
}

// stmts は、文の列を順に読みます。2つ目からの文は、前の文の2つの経路を合わせたディレクトリで走る。
func (w cwdWalker) stmts(list []*syntax.Stmt, dir string) (string, string) {
	ok, fail := dir, dir
	for i, st := range list {
		if i > 0 {
			dir = mergeDir(ok, fail)
		}
		ok, fail = w.stmt(st, dir)
	}

	return ok, fail
}

// stmt は、1つの文を読みます。`&` と coproc の中の cd は外へ及ばず、`!` は2つの経路を入れ替える。
func (w cwdWalker) stmt(st *syntax.Stmt, dir string) (string, string) {
	for _, r := range st.Redirs {
		if r.Word != nil {
			w.inner(r.Word, dir)
		}
	}
	if st.Background || st.Coprocess {
		w.cmd(st.Cmd, dir)

		return dir, dir
	}
	ok, fail := w.cmd(st.Cmd, dir)
	if st.Negated {
		return fail, ok
	}

	return ok, fail
}

// cmd は、コマンドの種類ごとに読みます。
func (w cwdWalker) cmd(c syntax.Command, dir string) (string, string) {
	switch x := c.(type) {
	case *syntax.CallExpr:
		return w.callExpr(x, dir)
	case *syntax.BinaryCmd:
		return w.binary(x, dir)
	case *syntax.Subshell:
		w.stmts(x.Stmts, dir)

		return dir, dir
	case *syntax.Block:
		return w.stmts(x.Stmts, dir)
	case *syntax.IfClause:
		d := w.ifClause(x, dir)

		return d, d
	case *syntax.WhileClause:
		c := w.branch(x.Cond, dir)
		d := mergeDir(c, w.branch(x.Do, c))

		return d, d
	case *syntax.ForClause:
		w.inner(x.Loop, dir)
		d := w.branch(x.Do, dir)

		return d, d
	case *syntax.CaseClause:
		d := w.caseClause(x, dir)

		return d, d
	case *syntax.FuncDecl:
		w.stmt(x.Body, dir)

		return dir, dir
	case *syntax.TimeClause:
		if x.Stmt != nil {
			return w.stmt(x.Stmt, dir)
		}

		return dir, dir
	default:
		if c != nil {
			w.inner(c, dir)
		}

		return dir, dir
	}
}

// callExpr は、単純な起動を読み、最初の語の位置に dir を記録します。cd なら成り立った経路は移った先へ進む。
func (w cwdWalker) callExpr(x *syntax.CallExpr, dir string) (string, string) {
	for _, a := range x.Assigns {
		w.inner(a, dir)
	}
	for _, a := range x.Args {
		w.inner(a, dir)
	}
	if len(x.Args) == 0 {
		return dir, dir
	}
	w.out[int(x.Args[0].Pos().Offset())] = dir

	return afterCd(x.Args, dir), dir
}

// binary は、`&&`・`||` とパイプを読みます。`&&` の右は左が成り立った経路、`||` の右は左が失敗した経路で走る。パイプの
// 両辺の cd は外へ及ばない。
func (w cwdWalker) binary(x *syntax.BinaryCmd, dir string) (string, string) {
	switch x.Op {
	case syntax.AndStmt:
		leftOK, leftFail := w.stmt(x.X, dir)
		rightOK, rightFail := w.stmt(x.Y, leftOK)

		return rightOK, mergeDir(leftFail, rightFail)
	case syntax.OrStmt:
		leftOK, leftFail := w.stmt(x.X, dir)
		rightOK, rightFail := w.stmt(x.Y, leftFail)

		return mergeDir(leftOK, rightOK), rightFail
	default:
		w.stmt(x.X, dir)
		w.stmt(x.Y, dir)

		return dir, dir
	}
}

// ifClause は、if を読み、後ろへ進むディレクトリを返します。本文がディレクトリを変えうるなら空。
func (w cwdWalker) ifClause(x *syntax.IfClause, dir string) string {
	cok, cfail := w.stmts(x.Cond, dir)
	then := w.branch(x.Then, cok)
	alt := cfail
	if x.Else != nil {
		eok, efail := w.cmd(x.Else, cfail)
		alt = mergeDir(eok, efail)
	}

	return mergeDir(then, alt)
}

// caseClause は、case を読み、後ろへ進むディレクトリを返します。`;&`・`;;&` で続く節へ進む case は、どの節がどの
// ディレクトリで走るかを追わず、続く節と case の後ろを決まらないとする。
func (w cwdWalker) caseClause(x *syntax.CaseClause, dir string) string {
	w.inner(x.Word, dir)
	d := dir
	start := dir
	for _, item := range x.Items {
		d = mergeDir(d, w.branch(item.Stmts, start))
		if item.Op != syntax.Break {
			start, d = "", ""
		}
	}

	return d
}

// afterCd は、起動 args が cd なら移った先のディレクトリを、cd でなければ dir を返します。先が字面で決まらない cd
// （`cd`・`cd -`・変数、dir が決まらないときの相対の先と $PWD に依る先）は空を返す。
func afterCd(args []*syntax.Word, dir string) string {
	name, ok := shcall.WordLiteral(args[0])
	if !ok || name != "cd" {
		return dir
	}
	rest := args[1:]
	for len(rest) > 0 {
		v, lit := shcall.WordLiteral(rest[0])
		if !lit || (v != "-P" && v != "-L" && v != "-e" && v != "-@" && v != "--") {
			break
		}
		rest = rest[1:]
		if v == "--" {
			break
		}
	}
	if len(rest) != 1 {
		return ""
	}
	if probe, _ := shcall.ExpandPWD(rest[0], "\x00"); dir == "" && strings.Contains(probe, "\x00") {
		return ""
	}
	target, ok := shcall.ExpandPWD(rest[0], dir)
	if !ok || target == "-" || target == "" || strings.HasPrefix(target, "~") || dir == "" && !filepath.IsAbs(target) {
		return ""
	}

	return joinDir(dir, target)
}

var toolNameRe = regexp.MustCompile(`(?:^|[^A-Za-z0-9_.-])(` + strings.Join(append(agentrules.Tools(), "make"), "|") + `)(?:$|[^A-Za-z0-9_.-])`)

// mentionsTool は、command が監視する道具の名前を語として含むかを返します。
func mentionsTool(command string) bool {
	return toolNameRe.MatchString(command)
}

// calls は、起動の並びの判定のうち強い方を返します。dirs は起動ごとの走るディレクトリ（cwdMap）。$PWD の参照はそこで解く。
// 期限を過ぎたら、それまでの判定を返し、残りの起動は判定しない。
func (g guard) calls(calls []shcall.Call, dirs map[int]string, depth int) agentrules.Decision {
	best := none
	for _, c := range calls {
		cwd := dirs[c.Start]
		ws := callWords(c, cwd)
		assigns := map[string]word{}
		for k, v := range c.Assigns {
			assigns[k] = word{text: v, prefix: c.AssignPrefix[k], literal: v != shcall.DynamicValue}
		}
		if g.expired != nil && g.expired() {
			return best
		}
		best = agentrules.StrongerDecision(best, protect(func() agentrules.Decision { return g.call(ws, assigns, cwd, depth) }))
	}

	return best
}

// callWords は、起動 c の語を、走るディレクトリ cwd で $PWD を解いた語にします。cwd が決まらなければ、$PWD を含む語は
// 字面で決まらない語（$PWD より前の字面を接頭辞に持つ）にする。
func callWords(c shcall.Call, cwd string) []word {
	ws := make([]word, len(c.Words))
	for i := range c.Words {
		ws[i] = word{text: c.Words[i], prefix: c.Prefix[i], literal: c.Literal[i], single: c.Literal[i]}
		if i >= len(c.Nodes) {
			continue
		}
		ws[i].single = shcall.SingleField(c.Nodes[i])
		if c.Literal[i] {
			ws[i] = resolvePWD(ws[i], c.Nodes[i], cwd)
		}
	}

	return ws
}

// resolvePWD は、字面で決まる語 w（構文木 n）が $PWD を参照するなら、cwd で解いた語を返します。cwd が決まらなければ
// 字面で決まらない語にする。$PWD を参照しなければ w のまま。
func resolvePWD(w word, n *syntax.Word, cwd string) word {
	probe, _ := shcall.ExpandPWD(n, "\x00")
	if !strings.Contains(probe, "\x00") {
		return w
	}
	if cwd == "" {
		return word{prefix: strings.SplitN(probe, "\x00", 2)[0], single: shcall.SingleField(n)}
	}
	w.text, _ = shcall.ExpandPWD(n, cwd)
	w.prefix = w.text

	return w
}

// protect は、f の判定を返します。f が panic すればその起動を判定せず（規則なし）、ほかの起動の判定を失わない。
func protect(f func() agentrules.Decision) (dec agentrules.Decision) {
	defer func() {
		if r := recover(); r != nil {
			dec = none
		}
	}()

	return f()
}

// call は、1つの起動の判定を返します。包み（env・command・sudo・xargs・`sh -c` ほか、rtk、mise exec）を剥がして中身を
// 判定し、make は宣言から、ほかの道具は表から判定する。argv の先頭が字面で決まらなければ道具が分からないので当てない。
func (g guard) call(ws []word, assigns map[string]word, cwd string, depth int) agentrules.Decision {
	if depth > maxDepth {
		return none
	}
	if len(ws) == 0 || !ws[0].literal {
		return none
	}
	tool, args := path.Base(ws[0].text), ws[1:]
	switch tool {
	case "env":
		return g.env(args, assigns, cwd, depth)
	case "command", "builtin", "exec", "nohup", "noglob", "nice", "time", "timeout", "stdbuf", "sudo", "xargs":
		rest, ok := skipWrapper(tool, args)
		if !ok {
			return none
		}

		return g.call(rest, assigns, cwd, depth+1)
	case "sh", "bash", "zsh", "dash":
		return g.shellC(args, cwd, depth)
	case "rtk":
		return g.rtkCall(args, assigns, cwd, depth)
	case "mise":
		if rest, ok := miseExec(args); ok {
			return g.call(rest, assigns, cwd, depth+1)
		}

		return g.judge("mise", args, cwd)
	case "make", "gmake":
		return g.makeCall(args, assigns, cwd)
	default:
		return g.judge(tool, args, cwd)
	}
}

// rtkCall は、rtk の起動を、rtk の行と、剥がした中身の判定のうち強い方で判定します。下位コマンドより前の rtk の
// global option（`-v`・`--verbose`・`--skip-env` ほか）は剥がしてから当てる。
func (g guard) rtkCall(args []word, assigns map[string]word, cwd string, depth int) agentrules.Decision {
	args = rtkGlobals(args)
	dec := agentrules.Judge("rtk", toArgs(args), agentrules.MatchContext{})
	if len(args) == 0 || !args[0].literal || !rtkPassthrough[args[0].text] {
		return agentrules.StrongerDecision(dec, g.call(args, assigns, cwd, depth+1))
	}
	if rtkScripted[args[0].text] {
		// `-c` が rtk の option か、プログラムへ渡る引数かは位置で決まるので、値の文字列と後ろの語の両方を判定して強い方を取る。
		if script, found := rtkScript(args[1:]); found && script.literal {
			dec = agentrules.StrongerDecision(dec, g.script(script.text, cwd, depth+1))
		}
	}
	inner, script := rtkInner(args[1:])
	if script != "" {
		return agentrules.StrongerDecision(dec, g.script(script, cwd, depth+1))
	}

	return agentrules.StrongerDecision(dec, g.call(inner, assigns, cwd, depth+1))
}

// rtkGlobals は、rtk の下位コマンドより前の option（`-` で始まる字面の語）を剥がした語を返します。
func rtkGlobals(args []word) []word {
	for len(args) > 0 && args[0].literal && strings.HasPrefix(args[0].text, "-") {
		args = args[1:]
	}

	return args
}

// rtkScript は、shell の文字列を値に取る option（`-c`・`--command`・`--command=<値>`、npx の `--call`）を、位置に依らず
// 探し、その値の語と、見つけたかを返します。
func rtkScript(args []word) (word, bool) {
	for i, a := range args {
		if !a.literal {
			continue
		}
		switch {
		case a.text == "-c" || a.text == "--command" || a.text == "--call":
			if i+1 < len(args) {
				return args[i+1], true
			}

			return word{literal: true}, true
		case strings.HasPrefix(a.text, "--command=") || strings.HasPrefix(a.text, "--call="):
			_, v, _ := strings.Cut(a.text, "=")

			return word{text: v, literal: true}, true
		}
	}

	return word{}, false
}

// rtkInner は、rtk の、後ろを起動する下位コマンドの引数から、先頭に続く rtk 自身の option（値を取るのは `--shell`）を
// 剥がし、起動するコマンドの語か、shell の文字列（字面の1語）を返します。
func rtkInner(args []word) (inner []word, script string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !a.literal || !strings.HasPrefix(a.text, "-") || a.text == "-" {
			return rtkRest(args[i:])
		}
		if a.text == "--shell" {
			i++
		}
	}

	return nil, ""
}

// rtkRest は、rtk の option の後ろの語を返します。字面の1語だけなら、shell の文字列として返す（rtk は1語を sh -c で
// 走らせる）。
func rtkRest(rest []word) ([]word, string) {
	if len(rest) == 1 && rest[0].literal {
		return nil, rest[0].text
	}

	return rest, ""
}

// miseExec は、`mise exec|x ... -- <コマンド>` なら `--` の後ろの語と true を返します。
func miseExec(args []word) ([]word, bool) {
	if len(args) == 0 || !args[0].literal || (args[0].text != "exec" && args[0].text != "x") {
		return nil, false
	}
	for i, a := range args {
		if i > 0 && a.literal && a.text == "--" {
			return args[i+1:], true
		}
	}

	return nil, false
}

// rtkPassthrough は、rtk の、後ろの語を実体のコマンドとして起動する下位コマンド。ほかの下位コマンドは、その名前の道具を
// 起動する（`rtk git push` は `git push`）。
var rtkPassthrough = map[string]bool{
	"bypass": true, "proxy": true, "err": true, "test": true, "run": true, "pipe": true, "summary": true, "npx": true,
}

// rtkScripted は、rtkPassthrough のうち、shell の文字列を option の値に取る下位コマンド。
var rtkScripted = map[string]bool{"run": true, "npx": true}

// judge は、表の行で判定します。git と gh は、コマンドが走る木の保護ブランチの宣言を読む。読めなければ、宣言を要る行だけが
// その行の Unknown になり、ほかの行はそのまま判定する。
func (g guard) judge(tool string, args []word, cwd string) agentrules.Decision {
	var ctx agentrules.MatchContext
	if tool == "git" || tool == "gh" {
		dir := cwd
		if tool == "git" {
			dir = gitDir(args, cwd)
		}
		b, ok := g.branches(dir)
		ctx.Branches, ctx.BranchesUnknown = b, !ok
	}

	return agentrules.Judge(tool, toArgs(args), ctx)
}

// gitDir は、git の先頭の `-C <dir>` を重ねて解いたディレクトリを返します。字面で決まらなければ cwd。
func gitDir(args []word, cwd string) string {
	dir := cwd
	for i := 0; i+1 < len(args) && args[i].literal && args[i].text == "-C"; i += 2 {
		if !args[i+1].literal {
			return cwd
		}
		dir = joinDir(dir, args[i+1].text)
	}

	return dir
}

// branches は、dir の木の branches.json を読みます。木がその宣言を持たないときと、ディレクトリが字面で決まらないときは
// S のものを、S も持たなければ空の宣言を使う。宣言が在るが読めないか、在るかを確かめられなければ ok が false。
func (g guard) branches(dir string) (branchdecl.Branches, bool) {
	var candidates []string
	if dir != "" {
		top, err := g.tree, g.treeErr
		if dir != g.cwd {
			top, err = g.toplevel(dir)
		}
		switch {
		case err == nil && top != "":
			candidates = append(candidates, top)
		case err != nil && !xerrors.Is(err, errNoToplevel):
			return branchdecl.Branches{}, false
		}
	}
	candidates = append(candidates, g.project)
	for _, root := range candidates {
		p := filepath.Join(root, branchdecl.File)
		_, err := os.Stat(p)
		switch {
		case xerrors.Is(err, fs.ErrNotExist):
			continue
		case err != nil:
			return branchdecl.Branches{}, false
		}
		b, err := branchdecl.Read(p)
		if err != nil {
			return branchdecl.Branches{}, false
		}

		return b, true
	}

	return branchdecl.Branches{}, true
}

// toArgs は、語を表が読む形にします。
func toArgs(ws []word) []agentrules.Arg {
	out := make([]agentrules.Arg, len(ws))
	for i, w := range ws {
		out[i] = agentrules.Arg{Text: w.text, Literal: w.literal, Prefix: w.prefix, Single: w.single || w.literal}
	}

	return out
}

// joinDir は、cwd から見た dir を返します。cwd が決まらず dir が相対なら空（決まらない）。
func joinDir(cwd, dir string) string {
	if filepath.IsAbs(dir) {
		return filepath.Clean(dir)
	}
	if cwd == "" {
		return ""
	}

	return filepath.Join(cwd, dir)
}

// envNameRe は、代入の名前。
var envNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// env は、env の option と代入を読み、後ろのコマンドを判定します。`-S` と `--split-string` は中身を判定できないので判定しない。
func (g guard) env(args []word, assigns map[string]word, cwd string, depth int) agentrules.Decision {
	vars := map[string]word{}
	for k, v := range assigns {
		vars[k] = v
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, w, isAssign := envAssignWord(a)
		switch {
		case envOpaque(a, isAssign):
			return none
		case a.literal && envValued[a.text]:
			next, ok := envValuedOption(args, i, cwd)
			if !ok {
				return none
			}
			cwd = next
			i++
		case a.literal && strings.HasPrefix(a.text, "-"):
		case isAssign:
			vars[name] = w
		default:
			return g.call(args[i:], vars, cwd, depth+1)
		}
	}

	return none
}

// envValued は、env の、次の語を値に取る option。
var envValued = map[string]bool{"-u": true, "--unset": true, "-C": true, "--chdir": true}

// envAssignWord は、語 a が env の代入（名前が変数の名前の形の NAME=値）なら、名前と値の語と true を返します。字面で
// 決まらない語は、名前と = が字面で決まるときだけ代入と読み、値は字面で決まらない。
func envAssignWord(a word) (string, word, bool) {
	name, value, isAssign := strings.Cut(a.prefix, "=")
	if !isAssign || !envNameRe.MatchString(name) {
		return "", word{}, false
	}
	if a.literal {
		_, value, _ = strings.Cut(a.text, "=")
	}

	return name, word{text: value, literal: a.literal}, true
}

// envOpaque は、env の語 a が、中身を判定できない形（代入でない字面で決まらない語、`-S`・`--split-string`）かを返します。
// isAssign は、a が代入か（envAssignWord）。
func envOpaque(a word, isAssign bool) bool {
	if !a.literal {
		return !isAssign
	}

	return a.text == "-S" || strings.HasPrefix(a.text, "--split-string")
}

// envValuedOption は、args[i] が値を取る env の option（-u・--unset・-C・--chdir）のとき、後ろのコマンドが走る
// ディレクトリを返します。-C・--chdir の値が字面で決まらなければ ok が false。
func envValuedOption(args []word, i int, cwd string) (string, bool) {
	if i+1 >= len(args) || (args[i].text != "-C" && args[i].text != "--chdir") {
		return cwd, true
	}
	if !args[i+1].literal {
		return "", false
	}

	return joinDir(cwd, args[i+1].text), true
}

// wrapperValued は、包みごとの、次の語を値に取る option。
var wrapperValued = map[string]map[string]bool{
	"exec":    {"-a": true},
	"nice":    {"-n": true, "--adjustment": true},
	"timeout": {"-s": true, "--signal": true, "-k": true, "--kill-after": true},
	"stdbuf":  {"-i": true, "-o": true, "-e": true},
	"sudo":    {"-u": true, "-g": true, "-h": true, "-p": true, "-C": true, "-U": true, "-r": true, "-t": true, "-T": true, "-D": true},
	"xargs":   {"-n": true, "-I": true, "-L": true, "-P": true, "-d": true, "-E": true, "-s": true, "-a": true},
}

// skipWrapper は、包み tool の option（と timeout の期間）を除いた後ろの語を返します。`command -v` のような問い合わせは
// 起動ではないので ok が false。
func skipWrapper(tool string, args []word) ([]word, bool) {
	i := 0
	for i < len(args) && args[i].literal && strings.HasPrefix(args[i].text, "-") && args[i].text != "-" {
		if tool == "command" && (args[i].text == "-v" || args[i].text == "-V") {
			return nil, false
		}
		if args[i].text == "--" {
			i++

			break
		}
		if wrapperValued[tool][args[i].text] {
			i++
		}
		i++
	}
	if tool == "timeout" && i < len(args) {
		i++
	}
	if i > len(args) {
		i = len(args)
	}

	return args[i:], true
}

// shellC は、`sh -c '<コマンド>'` の中を読んで判定します。`-c` が無ければスクリプトの起動で、中は読まない。中身が字面で
// 決まらなければ判定しない。
func (g guard) shellC(args []word, cwd string, depth int) agentrules.Decision {
	for i, a := range args {
		if !a.literal || !strings.HasPrefix(a.text, "-") || strings.HasPrefix(a.text, "--") {
			return none
		}
		if !strings.Contains(a.text[1:], "c") {
			continue
		}
		if i+1 >= len(args) {
			return none
		}
		if !args[i+1].literal {
			return none
		}
		return g.script(args[i+1].text, cwd, depth+1)
	}

	return none
}

// makeAssignRe は、make の引数の変数の代入。
var makeAssignRe = regexp.MustCompile(`^([A-Za-z_.][A-Za-z0-9_.]*)[ \t]*(?::{1,3}=|\+=|\?=|!=|=)(.*)$`)

// makeValued は、make の、次の語を値に取る option（-C と -f は別に読む）。
var makeValued = map[string]bool{"-I": true, "-o": true, "-W": true, "--include-dir": true, "--old-file": true, "--what-if": true, "--new-file": true, "--assume-old": true, "--assume-new": true}

// errMakeUnknown は、make の引数が字面で決まらないか、別の Makefile を指すこと。
var errMakeUnknown = xerrors.New("make の引数を判定できません")

// makeArgs は、make の引数を、走るディレクトリ・代入・ゴールに分けます。
func makeArgs(args []word, assigns map[string]word, cwd string) (string, map[string]word, []string, error) {
	vars := map[string]word{}
	for k, v := range assigns {
		vars[k] = v
	}
	dir := cwd
	var goals []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !a.literal {
			m := makeAssignRe.FindStringSubmatch(a.prefix)
			if m == nil {
				return "", nil, nil, errMakeUnknown
			}
			vars[m[1]] = word{literal: false}

			continue
		}
		t := a.text
		if strings.HasPrefix(t, "-") {
			next, skip, err := makeOption(args, i, dir)
			if err != nil {
				return "", nil, nil, err
			}
			dir = next
			i += skip

			continue
		}
		if m := makeAssignRe.FindStringSubmatch(t); m != nil {
			vars[m[1]] = word{text: m[2], literal: true}

			continue
		}
		goals = append(goals, normalizeGoal(t))
	}

	return dir, vars, goals, nil
}

// makeOption は、make の option args[i] を読み、走るディレクトリと、値として読み飛ばす後ろの語の数を返します。別の
// Makefile か式を読む option と、字面で決まらない -C の値は errMakeUnknown。
func makeOption(args []word, i int, dir string) (string, int, error) {
	t := args[i].text
	switch {
	case t == "-C" || t == "--directory":
		if i+1 >= len(args) || !args[i+1].literal {
			return "", 0, errMakeUnknown
		}

		return joinDir(dir, args[i+1].text), 1, nil
	case strings.HasPrefix(t, "--directory="):
		return joinDir(dir, strings.TrimPrefix(t, "--directory=")), 0, nil
	case strings.HasPrefix(t, "-C") && !strings.HasPrefix(t, "--"):
		return joinDir(dir, t[2:]), 0, nil
	case otherMakefile(t):
		return "", 0, errMakeUnknown
	case makeValued[t]:
		return dir, 1, nil
	case (t == "-j" || t == "-l") && i+1 < len(args) && args[i+1].literal && isDigits(args[i+1].text):
		return dir, 1, nil
	default:
		return dir, 0, nil
	}
}

// otherMakefile は、make の option t が、別の Makefile か式（-f・--file・--makefile・--eval・-E と、それを含むまとめた
// 1文字の option）を読むかを返します。
func otherMakefile(t string) bool {
	return t == "-f" || t == "--file" || t == "--makefile" || strings.HasPrefix(t, "--file=") || strings.HasPrefix(t, "--makefile=") ||
		strings.HasPrefix(t, "--eval") || t == "-E" || (strings.HasPrefix(t, "-") && !strings.HasPrefix(t, "--") && strings.ContainsAny(t[1:], "fCE"))
}

// isDigits は、s が空でない数字の並びかを返します。
func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}

	return true
}

// normalizeGoal は、make がゴールの先頭から落とす `./`（と続く `/`）を外します。
func normalizeGoal(goal string) string {
	for strings.HasPrefix(goal, "./") {
		goal = strings.TrimLeft(goal[2:], "/")
	}

	return goal
}

// makeCall は、make の起動を、走る木の宣言から判定します。ゴールのうち強い方を取る。走る木の宣言を読めない・ゴールや
// ディレクトリが字面で決まらない・別の Makefile を指すときは判定しない。ゴールが無ければ既定のゴールで、当てない。判定の表に
// 無いゴール（パターン規則が作る名前・改名の前の名前）は名前で判定する。
func (g guard) makeCall(args []word, assigns map[string]word, cwd string) agentrules.Decision {
	dir, vars, goals, err := makeArgs(args, assigns, cwd)
	if err != nil {
		return none
	}
	if len(goals) == 0 {
		return none
	}
	if dir == "" {
		return none
	}
	info, verdicts, ok := treeVerdicts(dir)
	if !ok {
		return none
	}
	best := none
	for _, goal := range goals {
		name := strings.TrimPrefix(goal, info.Prefix)
		v, ok := verdicts[name]
		if !ok && !info.Has(name) {
			v = agentrules.MakeVerdict{Claude: agentrules.UnlistedVerdict(name)}
		}
		best = agentrules.StrongerDecision(best, goalDecision(v, vars))
	}

	return best
}

// treeVerdicts は、木 dir の make の宣言と recipe を読み、guard が使う判定の表を返します。読めなければ ok が false。
func treeVerdicts(dir string) (agentrules.MakeInfo, map[string]agentrules.MakeVerdict, bool) {
	stmts, err := makedecl.Read(dir)
	if err != nil {
		return agentrules.MakeInfo{}, nil, false
	}
	recipes, err := makedecl.Recipes(dir)
	if err != nil {
		return agentrules.MakeInfo{}, nil, false
	}
	info, err := agentrules.ReadMake(stmts)
	if err != nil {
		return agentrules.MakeInfo{}, nil, false
	}
	verdicts, err := agentrules.GuardMakeVerdicts(info, recipes)
	if err != nil {
		return agentrules.MakeInfo{}, nil, false
	}

	return info, verdicts, true
}

// goalDecision は、1つのゴールの判定 v と、make の起動の代入 vars から、そのゴールの判定を返します。伏せを外す代入が
// 伏せを外す値なら、通常の判定と独立に deny にする。
func goalDecision(v agentrules.MakeVerdict, vars map[string]word) agentrules.Decision {
	dec := none
	switch v.Claude {
	case agentrules.Deny:
		dec = decMakeDeny
	case agentrules.Ask:
		dec = decMakeAsk
	}
	for _, name := range v.Unmask {
		if w, has := vars[name]; has && unmasks(w) {
			dec = agentrules.StrongerDecision(dec, decMakeUnmask)
		}
	}

	return dec
}

// unmasks は、代入の値が伏せを外すか（recipe の `$(filter 1,...)` と同じく、語に 1 を持つか）を返します。値が字面で
// 決まらなければ外すとみなす。
func unmasks(w word) bool {
	if !w.literal {
		return true
	}
	for _, f := range strings.Fields(w.text) {
		if f == "1" {
			return true
		}
	}

	return false
}
