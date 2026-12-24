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

// maxDepth は、包みと `-c` の入れ子を剥がす深さの上限。超えれば ask。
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
	decTooDeep = agentrules.Decision{
		Verdict: agentrules.Ask, ID: "guard.too-deep",
		Reason: "包みの入れ子が深く、中身を判定できない", Basis: "計画 9.2",
	}
	decOpaque = agentrules.Decision{
		Verdict: agentrules.Ask, ID: "guard.opaque",
		Reason: "包んだコマンドの中身が字面で決まらず、判定できない", Basis: "計画 9.2",
	}
	decTree = agentrules.Decision{
		Verdict: agentrules.Ask, ID: "guard.tree",
		Reason: "コマンドが走る木の宣言を読めず、判定できない", Basis: "計画 9.2",
	}
	decInternal = agentrules.Decision{
		Verdict: agentrules.Ask, ID: "guard.internal",
		Reason: "判定の途中で内部の誤りが起き、この起動を判定できない", Basis: "計画 9.3",
	}
	decDeadline = agentrules.Decision{
		Verdict: agentrules.Ask, ID: "guard.deadline",
		Reason: "hook の期限までに判定を終えられない", Basis: "計画 9.3",
	}
	decCwd = agentrules.Decision{
		Verdict: agentrules.Ask, ID: "guard.cwd",
		Reason: "走るディレクトリが字面で決まらず、木の宣言に依る判定ができない", Basis: "計画 9.2",
	}
	decMakeUnknown = agentrules.Decision{
		Verdict: agentrules.Ask, ID: "make.unknown",
		Reason: "make のゴール・ディレクトリ・ファイルが字面で決まらず、判定できない", Basis: "計画 7.1",
	}
	decMakeDeny = agentrules.Decision{
		Verdict: agentrules.Deny, ID: "make.deny",
		Reason: "実環境へ apply する make target は走らせない",
		Basis:  "make の入口の分類（scripts/lib/agentrules）",
	}
	decMakeAsk = agentrules.Decision{
		Verdict: agentrules.Ask, ID: "make.ask",
		Reason: "実環境か GitHub に書く、CI だけ・所有者だけが走らせる make target は確かめてから走らせる",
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
	out := map[int]string{}
	merge := func(a, b string) string {
		if a == b {
			return a
		}

		return ""
	}
	var stmts func([]*syntax.Stmt, string) (string, string)
	var stmt func(*syntax.Stmt, string) (string, string)
	var cmd func(syntax.Command, string) (string, string)
	inner := func(n syntax.Node, dir string) {
		syntax.Walk(n, func(m syntax.Node) bool {
			switch x := m.(type) {
			case *syntax.CmdSubst:
				stmts(x.Stmts, dir)

				return false
			case *syntax.ProcSubst:
				stmts(x.Stmts, dir)

				return false
			}

			return true
		})
	}
	// branch は、走るかが決まらない本文を dir で読み、本文がディレクトリを変えうるなら空を返す。
	branch := func(body []*syntax.Stmt, dir string) string {
		ok, fail := stmts(body, dir)
		if ok != dir || fail != dir {
			return ""
		}

		return dir
	}
	stmts = func(list []*syntax.Stmt, dir string) (string, string) {
		ok, fail := dir, dir
		for i, st := range list {
			if i > 0 {
				dir = merge(ok, fail)
			}
			ok, fail = stmt(st, dir)
		}

		return ok, fail
	}
	stmt = func(st *syntax.Stmt, dir string) (string, string) {
		for _, r := range st.Redirs {
			if r.Word != nil {
				inner(r.Word, dir)
			}
		}
		if st.Background || st.Coprocess {
			cmd(st.Cmd, dir)

			return dir, dir
		}
		ok, fail := cmd(st.Cmd, dir)
		if st.Negated {
			return fail, ok
		}

		return ok, fail
	}
	cmd = func(c syntax.Command, dir string) (string, string) {
		switch x := c.(type) {
		case *syntax.CallExpr:
			for _, a := range x.Assigns {
				inner(a, dir)
			}
			for _, w := range x.Args {
				inner(w, dir)
			}
			if len(x.Args) == 0 {
				return dir, dir
			}
			out[int(x.Args[0].Pos().Offset())] = dir

			return afterCd(x.Args, dir), dir
		case *syntax.BinaryCmd:
			switch x.Op {
			case syntax.AndStmt:
				leftOK, leftFail := stmt(x.X, dir)
				rightOK, rightFail := stmt(x.Y, leftOK)

				return rightOK, merge(leftFail, rightFail)
			case syntax.OrStmt:
				leftOK, leftFail := stmt(x.X, dir)
				rightOK, rightFail := stmt(x.Y, leftFail)

				return merge(leftOK, rightOK), rightFail
			default:
				stmt(x.X, dir)
				stmt(x.Y, dir)

				return dir, dir
			}
		case *syntax.Subshell:
			stmts(x.Stmts, dir)

			return dir, dir
		case *syntax.Block:
			return stmts(x.Stmts, dir)
		case *syntax.IfClause:
			cok, cfail := stmts(x.Cond, dir)
			then := branch(x.Then, cok)
			alt := cfail
			if x.Else != nil {
				eok, efail := cmd(x.Else, cfail)
				alt = merge(eok, efail)
			}
			d := merge(then, alt)

			return d, d
		case *syntax.WhileClause:
			c := branch(x.Cond, dir)
			d := merge(c, branch(x.Do, c))

			return d, d
		case *syntax.ForClause:
			inner(x.Loop, dir)
			d := branch(x.Do, dir)

			return d, d
		case *syntax.CaseClause:
			// `;&`・`;;&` で続く節へ進む case は、どの節がどのディレクトリで走るかを追わず、続く節と case の後ろを
			// 決まらないとする。
			inner(x.Word, dir)
			d := dir
			start := dir
			for _, item := range x.Items {
				d = merge(d, branch(item.Stmts, start))
				if item.Op != syntax.Break {
					start, d = "", ""
				}
			}

			return d, d
		case *syntax.FuncDecl:
			stmt(x.Body, dir)

			return dir, dir
		case *syntax.TimeClause:
			if x.Stmt != nil {
				return stmt(x.Stmt, dir)
			}

			return dir, dir
		default:
			if c != nil {
				inner(c, dir)
			}

			return dir, dir
		}
	}
	stmts(f.Stmts, cwd)

	return out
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
func (g guard) calls(calls []shcall.Call, dirs map[int]string, depth int) agentrules.Decision {
	best := none
	for _, c := range calls {
		cwd := dirs[c.Start]
		ws := make([]word, len(c.Words))
		for i := range c.Words {
			ws[i] = word{text: c.Words[i], prefix: c.Prefix[i], literal: c.Literal[i], single: c.Literal[i]}
			if i < len(c.Nodes) {
				ws[i].single = shcall.SingleField(c.Nodes[i])
			}
			if !c.Literal[i] || i >= len(c.Nodes) {
				continue
			}
			if probe, _ := shcall.ExpandPWD(c.Nodes[i], "\x00"); strings.Contains(probe, "\x00") {
				if cwd == "" {
					ws[i] = word{prefix: strings.SplitN(probe, "\x00", 2)[0], single: shcall.SingleField(c.Nodes[i])}

					continue
				}
				ws[i].text, _ = shcall.ExpandPWD(c.Nodes[i], cwd)
				ws[i].prefix = ws[i].text
			}
		}
		assigns := map[string]word{}
		for k, v := range c.Assigns {
			assigns[k] = word{text: v, prefix: c.AssignPrefix[k], literal: v != shcall.DynamicValue}
		}
		if g.expired != nil && g.expired() {
			return agentrules.StrongerDecision(best, decDeadline)
		}
		best = agentrules.StrongerDecision(best, protect(func() agentrules.Decision { return g.call(ws, assigns, cwd, depth) }))
	}

	return best
}

// protect は、f の判定を返します。f が panic すれば ask（decInternal）にし、ほかの起動の判定を失わない。
func protect(f func() agentrules.Decision) (dec agentrules.Decision) {
	defer func() {
		if r := recover(); r != nil {
			dec = decInternal
		}
	}()

	return f()
}

// call は、1つの起動の判定を返します。包み（env・command・sudo・xargs・`sh -c` ほか、rtk、mise exec）を剥がして中身を
// 判定し、make は宣言から、ほかの道具は表から判定する。argv の先頭が字面で決まらなければ道具が分からないので当てない。
func (g guard) call(ws []word, assigns map[string]word, cwd string, depth int) agentrules.Decision {
	if depth > maxDepth {
		return decTooDeep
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
		dec := agentrules.Judge("rtk", toArgs(args), agentrules.MatchContext{})
		inner := args
		if len(args) > 0 && args[0].literal && rtkPassthrough[args[0].text] {
			inner = args[1:]
		}

		return agentrules.StrongerDecision(dec, g.call(inner, assigns, cwd, depth+1))
	case "mise":
		for i, a := range args {
			if a.literal && a.text == "--" && i > 0 && args[0].literal && (args[0].text == "exec" || args[0].text == "x") {
				return g.call(args[i+1:], assigns, cwd, depth+1)
			}
		}

		return g.judge("mise", args, cwd)
	case "make", "gmake":
		return g.makeCall(args, assigns, cwd)
	default:
		return g.judge(tool, args, cwd)
	}
}

// rtkPassthrough は、rtk の、後ろの語を実体のコマンドとして起動する下位コマンド。ほかの下位コマンドは、その名前の道具を
// 起動する（`rtk git push` は `git push`）。
var rtkPassthrough = map[string]bool{"bypass": true, "proxy": true, "err": true, "test": true, "run": true, "pipe": true}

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

// branches は、dir の木の branches.json を読みます。木がその宣言を持たないときだけ S のものを、S も持たなければ空の宣言を
// 使う。ディレクトリが決まらないか、宣言が在るが読めないか、在るかを確かめられなければ ok が false。
func (g guard) branches(dir string) (branchdecl.Branches, bool) {
	if dir == "" {
		return branchdecl.Branches{}, false
	}
	top, err := g.tree, g.treeErr
	if dir != g.cwd {
		top, err = g.toplevel(dir)
	}
	var candidates []string
	switch {
	case err == nil && top != "":
		candidates = append(candidates, top)
	case err != nil && !xerrors.Is(err, errNoToplevel):
		return branchdecl.Branches{}, false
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

// env は、env の option と代入を読み、後ろのコマンドを判定します。`-S` と `--split-string` は中身を判定できないので ask。
func (g guard) env(args []word, assigns map[string]word, cwd string, depth int) agentrules.Decision {
	vars := map[string]word{}
	for k, v := range assigns {
		vars[k] = v
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, value, isAssign := strings.Cut(a.prefix, "=")
		switch {
		case !a.literal && (!isAssign || !envNameRe.MatchString(name)):
			return decOpaque
		case a.literal && (a.text == "-S" || strings.HasPrefix(a.text, "--split-string")):
			return decOpaque
		case a.literal && (a.text == "-u" || a.text == "--unset" || a.text == "-C" || a.text == "--chdir"):
			if i+1 < len(args) && (a.text == "-C" || a.text == "--chdir") {
				if !args[i+1].literal {
					return decOpaque
				}
				cwd = joinDir(cwd, args[i+1].text)
			}
			i++
		case a.literal && strings.HasPrefix(a.text, "-"):
		case isAssign && envNameRe.MatchString(name):
			if a.literal {
				_, value, _ = strings.Cut(a.text, "=")
			}
			vars[name] = word{text: value, literal: a.literal}
		default:
			return g.call(args[i:], vars, cwd, depth+1)
		}
	}

	return none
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
// 決まらなければ ask。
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
			return decOpaque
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
		switch {
		case t == "-C" || t == "--directory":
			if i+1 >= len(args) || !args[i+1].literal {
				return "", nil, nil, errMakeUnknown
			}
			i++
			dir = joinDir(dir, args[i].text)
		case strings.HasPrefix(t, "--directory="):
			dir = joinDir(dir, strings.TrimPrefix(t, "--directory="))
		case strings.HasPrefix(t, "-C") && !strings.HasPrefix(t, "--"):
			dir = joinDir(dir, t[2:])
		case t == "-f" || t == "--file" || t == "--makefile" || strings.HasPrefix(t, "--file=") || strings.HasPrefix(t, "--makefile=") ||
			strings.HasPrefix(t, "--eval") || t == "-E" || (strings.HasPrefix(t, "-") && !strings.HasPrefix(t, "--") && strings.ContainsAny(t[1:], "fCE")):
			return "", nil, nil, errMakeUnknown
		case makeValued[t]:
			i++
		case t == "-j" || t == "-l":
			if i+1 < len(args) && args[i+1].literal && isDigits(args[i+1].text) {
				i++
			}
		case strings.HasPrefix(t, "-"):
		default:
			if m := makeAssignRe.FindStringSubmatch(t); m != nil {
				vars[m[1]] = word{text: m[2], literal: true}

				continue
			}
			goals = append(goals, normalizeGoal(t))
		}
	}

	return dir, vars, goals, nil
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
// ディレクトリが字面で決まらない・別の Makefile を指すときは ask。ゴールが無ければ既定のゴールで、当てない。判定の表に
// 無いゴール（パターン規則が作る名前・改名の前の名前）は名前で判定する。
func (g guard) makeCall(args []word, assigns map[string]word, cwd string) agentrules.Decision {
	dir, vars, goals, err := makeArgs(args, assigns, cwd)
	if err != nil {
		return decMakeUnknown
	}
	if len(goals) == 0 {
		return none
	}
	if dir == "" {
		return decCwd
	}
	stmts, err := makedecl.Read(dir)
	if err != nil {
		return decTree
	}
	recipes, err := makedecl.Recipes(dir)
	if err != nil {
		return decTree
	}
	info, err := agentrules.ReadMake(stmts)
	if err != nil {
		return decTree
	}
	verdicts, err := agentrules.GuardMakeVerdicts(info, recipes)
	if err != nil {
		return decTree
	}
	best := none
	for _, goal := range goals {
		name := strings.TrimPrefix(goal, info.Prefix)
		v, ok := verdicts[name]
		if !ok && !info.Has(name) {
			v = agentrules.MakeVerdict{Claude: agentrules.UnlistedVerdict(name)}
		}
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
		best = agentrules.StrongerDecision(best, dec)
	}

	return best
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
