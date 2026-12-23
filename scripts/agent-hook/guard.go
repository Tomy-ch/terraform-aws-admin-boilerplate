package main

import (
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
}

// guard は command-guard の判定。project は起動部と行の表の木の直下（S）、tree は hook の入力の cwd の木の直下（T。
// git の作業ツリーの外なら空）、toplevel は `git -C` の先のディレクトリから、その木の直下を返す。
type guard struct {
	project  string
	tree     string
	cwd      string
	toplevel func(dir string) (string, error)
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
	decMakeUnknown = agentrules.Decision{
		Verdict: agentrules.Ask, ID: "make.unknown",
		Reason: "make のゴール・ディレクトリ・ファイルが字面で決まらず、判定できない", Basis: "計画 7.1",
	}
	decMakeDeny = agentrules.Decision{
		Verdict: agentrules.Deny, ID: "make.deny",
		Reason: "実環境か GitHub に触れる、CI だけ・所有者だけが走らせる make target は走らせない",
		Basis:  "make target の宣言の分類（scripts/lib/agentrules）",
	}
	decMakeAsk = agentrules.Decision{
		Verdict: agentrules.Ask, ID: "make.ask",
		Reason: "実環境を読む確認の入口は確かめてから走らせる", Basis: "ask の名指し（scripts/lib/agentrules）",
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
	calls, ok := parseShell(command)
	if !ok {
		if mentionsTool(command) {
			return decUnparsable
		}

		return none
	}

	return g.calls(calls, cwd, 0)
}

// parseShell は、command を bash として読み、読めなければ zsh として読みます。
func parseShell(command string) ([]shcall.Call, bool) {
	for _, lang := range []syntax.LangVariant{syntax.LangBash, syntax.LangZsh} {
		if calls, err := shcall.Parse(command, lang); err == nil {
			return calls, true
		}
	}

	return nil, false
}

// toolNameRe は、監視する道具の名前を語として含むかを見る。
var toolNameRe = regexp.MustCompile(`(?:^|[^A-Za-z0-9_.-])(` + strings.Join(append(agentrules.Tools(), "make"), "|") + `)(?:$|[^A-Za-z0-9_.-])`)

// mentionsTool は、command が監視する道具の名前を語として含むかを返します。
func mentionsTool(command string) bool {
	return toolNameRe.MatchString(command)
}

// calls は、起動の並びの判定のうち強い方を返します。
func (g guard) calls(calls []shcall.Call, cwd string, depth int) agentrules.Decision {
	best := none
	for _, c := range calls {
		ws := make([]word, len(c.Words))
		for i := range c.Words {
			ws[i] = word{text: c.Words[i], prefix: c.Prefix[i], literal: c.Literal[i]}
		}
		assigns := map[string]word{}
		for k, v := range c.Assigns {
			assigns[k] = word{text: v, prefix: c.AssignPrefix[k], literal: v != shcall.DynamicValue}
		}
		best = agentrules.StrongerDecision(best, g.call(ws, assigns, cwd, depth))
	}

	return best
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

// judge は、表の行で判定します。git と gh は、コマンドが走る木の保護ブランチの宣言を読む。
func (g guard) judge(tool string, args []word, cwd string) agentrules.Decision {
	var ctx agentrules.MatchContext
	if tool == "git" || tool == "gh" {
		dir := cwd
		if tool == "git" {
			dir = gitDir(args, cwd)
		}
		b, ok := g.branches(dir)
		if !ok {
			return decTree
		}
		ctx.Branches = b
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

// branches は、dir の木の branches.json を読みます。木に無ければ S のものを、S にも無ければ空の宣言を使う。在るが
// 読めなければ ok が false。
func (g guard) branches(dir string) (branchdecl.Branches, bool) {
	var candidates []string
	switch {
	case dir == g.cwd && g.tree != "":
		candidates = append(candidates, g.tree)
	case dir != g.cwd:
		if top, err := g.toplevel(dir); err == nil {
			candidates = append(candidates, top)
		}
	}
	candidates = append(candidates, g.project)
	for _, root := range candidates {
		p := filepath.Join(root, branchdecl.File)
		if _, err := os.Stat(p); err != nil {
			continue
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
		out[i] = agentrules.Arg{Text: w.text, Literal: w.literal}
	}

	return out
}

// joinDir は、cwd から見た dir を返します。
func joinDir(cwd, dir string) string {
	if filepath.IsAbs(dir) {
		return filepath.Clean(dir)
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
		calls, ok := parseShell(args[i+1].text)
		if !ok {
			if mentionsTool(args[i+1].text) {
				return decUnparsable
			}

			return none
		}

		return g.calls(calls, cwd, depth+1)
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
// ディレクトリが字面で決まらない・別の Makefile を指すときは ask。ゴールが無ければ既定のゴールで、当てない。
func (g guard) makeCall(args []word, assigns map[string]word, cwd string) agentrules.Decision {
	dir, vars, goals, err := makeArgs(args, assigns, cwd)
	if err != nil {
		return decMakeUnknown
	}
	if len(goals) == 0 {
		return none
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
		v, ok := verdicts[strings.TrimPrefix(goal, info.Prefix)]
		if !ok {
			continue
		}
		dec := decMakeDeny
		if v.Claude == agentrules.Ask {
			dec = decMakeAsk
			for _, name := range v.Unmask {
				if w, has := vars[name]; has && unmasks(w) {
					dec = decMakeUnmask
				}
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
