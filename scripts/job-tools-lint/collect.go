package main

import (
	"path"
	"slices"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

var errCollect = xerrors.New("展開した行から起動を読めません")

// scriptBinDir は、runner.mk の前置きが scripts/ の道具をビルドして置くディレクトリです。
const scriptBinDir = "tmp/bin"

// toolRun は、scripts/ の Go の道具の1つの起動です。Args はサブコマンドを含む引数です。
type toolRun struct {
	Tool string
	Args []string
	// PathBin は、起動の PATH の先頭に tmp/bin を置いたかを表します。Built は、この起動より前の行で tmp/bin にビルドした
	// 道具です。木の中でビルドした道具を PATH から探す起動（tf-policy plan の provider-schema）は、両方が揃って足りる。
	PathBin bool
	Built   map[string]bool
}

// needs は、1つの make の起動が要るものです。Names は PATH から探す名前、Tools は木の中でビルドして起動する Go の道具、
// MiseWhere は $(shell mise where <指定>) が問い合わせた mise の指定です。
type needs struct {
	Names     map[string]bool
	Tools     []toolRun
	MiseWhere []string
	// GoTest は、go test を起動することを表します。テストが起動する本物の道具は testNeeds が導く。
	GoTest bool
	// Built は、go -C scripts build で tmp/bin にビルドした道具です。
	Built map[string]bool
}

func newNeeds() *needs { return &needs{Names: map[string]bool{}, Built: map[string]bool{}} }

// shellBuiltins は、shell の組み込みと予約の、起動に数えない名前です。eval と source は中身を読めないので落とす。
var shellBuiltins = []string{
	"set", "export", "unset", "cd", "test", "[", "echo", "printf", "true", "false", ":", "local",
	"read", "wait", "return", "exit", "shift", "command", "type", "umask", "ulimit",
}

var unreadableBuiltins = []string{"eval", "source", "."}

// collectLine は、展開した recipe の1行を読み、要るものを n に足します。
func collectLine(line string, n *needs) error {
	calls, err := parseCalls(line)
	if err != nil {
		return xerrors.Wrapf(errCollect, "%s: %v", line, err)
	}
	return collectCalls(calls, nil, n)
}

// collectCalls は、起動の並びを読みます。outer は、sh -c の本文を読むときの $0 と位置引数（$@）です。
func collectCalls(calls []shCall, outer *positional, n *needs) error {
	for _, c := range calls {
		pathBin := outer != nil && outer.pathBin
		c = outer.bind(c)
		if err := collectCall(c, n, pathBin); err != nil {
			return err
		}
	}
	return nil
}

// pathHasBin は、起動の前置きの PATH が tmp/bin を先頭に置くかを返します。
func pathHasBin(c shCall) bool {
	p, ok := c.AssignPrefix["PATH"]
	if !ok {
		return false
	}
	first, rest, found := strings.Cut(p, ":")
	if !found && rest == "" && c.Assigns["PATH"] == dynamicValue {
		return false // 先頭の要素が字面で決まらない
	}
	return strings.HasSuffix(path.Clean(first), "/"+scriptBinDir)
}

func collectCall(c shCall, n *needs, pathBin bool) error {
	pathBin = pathBin || pathHasBin(c)
	name := c.Name()
	switch {
	case name == "":
		return xerrors.Wrapf(errCollect, "起動の名前が字面で決まりません: %s", strings.Join(c.Words, " "))
	case slices.Contains(unreadableBuiltins, name):
		return xerrors.Wrapf(errCollect, "%s の中身は読めません: %s", name, strings.Join(c.Words, " "))
	case name == "exec":
		if len(c.Words) < 2 {
			return nil
		}
		return collectCall(shCall{Words: c.Words[1:], Literal: c.Literal[1:], Prefix: c.Prefix[1:], Params: c.Params[1:], Assigns: c.Assigns, AssignPrefix: c.AssignPrefix, Line: c.Line}, n, pathBin)
	case name == "trap":
		// trap の本文は後で実行される（後始末の rm など）。字面で決まる本文を、起動として読む。
		if len(c.Words) < 2 || c.Words[1] == "-" || strings.HasPrefix(c.Words[1], "-") {
			return nil
		}
		if !c.Literal[1] {
			return xerrors.Wrapf(errCollect, "trap の本文が字面で決まりません: %s", strings.Join(c.Words, " "))
		}
		calls, err := parseCalls(c.Words[1])
		if err != nil {
			return xerrors.Wrapf(errCollect, "trap の本文: %v", err)
		}
		return collectCalls(calls, nil, n)
	case slices.Contains(shellBuiltins, name):
		return nil
	case name == "env":
		// env [option]... [VAR=値]... <コマンド> の、後ろのコマンドを起動として読む。option は -i と、字面で決まらない語
		// （$(env | sed ... -u X) のように、展開して -u の並びになるもの）を読み飛ばす。字面で決まらない語の中の起動は、
		// 構文木の走査が別に集める。コマンドそのものは字面で決まらなければ落ちる（collectCall の名前の判定）。
		n.Names[name] = true
		i := 1
		for i < len(c.Words) && (!c.Literal[i] || c.Words[i] == "-i" || makeVarAssign.MatchString(c.Words[i]) || makeVarAssign.MatchString(c.Prefix[i])) {
			i++
		}
		if i < len(c.Words) && strings.HasPrefix(c.Words[i], "-") {
			return xerrors.Wrapf(errCollect, "env の option %s は読めません: %s", c.Words[i], strings.Join(c.Words, " "))
		}
		if i == len(c.Words) {
			return nil
		}
		return collectCall(shCall{Words: c.Words[i:], Literal: c.Literal[i:], Prefix: c.Prefix[i:], Params: c.Params[i:], Assigns: c.Assigns, AssignPrefix: c.AssignPrefix, Line: c.Line}, n, pathBin)
	case name == "sh" || name == "bash":
		return collectShC(c, n, pathBin)
	case strings.Contains(name, "/"):
		return collectPathRun(c, n, pathBin)
	}
	n.Names[name] = true
	if name == "go" && slices.Contains(c.Words, "test") {
		n.GoTest = true
	}
	if t, ok := goBuild(c); ok {
		n.Built[t] = true
	}
	return nil
}

// goBuild は、go -C scripts build -o <出力> ./<道具> の形で、出力が tmp/bin/<道具> なら、道具の名前を返します。
func goBuild(c shCall) (string, bool) {
	w := c.Words
	if len(w) != 7 || w[1] != "-C" || w[2] != "scripts" || w[3] != "build" || w[4] != "-o" || !strings.HasPrefix(w[6], "./") {
		return "", false
	}
	tool := strings.TrimPrefix(w[6], "./")
	if path.Clean(strings.TrimPrefix(w[5], "$PWD/")) != scriptBinDir+"/"+tool {
		return "", false
	}
	return tool, true
}

// collectShC は、sh -c '<本文>' [$0 [引数...]] の本文を、$0 と位置引数を外側の引数に束ねて読みます。
func collectShC(c shCall, n *needs, pathBin bool) error {
	n.Names[c.Words[0]] = true
	if len(c.Words) < 3 || c.Words[1] != "-c" || !c.Literal[2] {
		return xerrors.Wrapf(errCollect, "%s は、字面で決まる -c の本文の形だけを読みます: %s", c.Words[0], strings.Join(c.Words, " "))
	}
	calls, err := parseCalls(c.Words[2])
	if err != nil {
		return xerrors.Wrapf(errCollect, "%s -c の本文: %v", c.Words[0], err)
	}
	pos := &positional{pathBin: pathBin}
	if len(c.Words) > 3 {
		pos.zero = c.Words[3]
		for i := 4; i < len(c.Words); i++ {
			pos.args = append(pos.args, c.Words[i])
			pos.lit = append(pos.lit, c.Literal[i])
		}
	}
	return collectCalls(calls, pos, n)
}

// collectPathRun は、パスで起動するものを読みます。runner.mk がビルドした scripts/ の道具だけを読み、ほかは落とします。
func collectPathRun(c shCall, n *needs, pathBin bool) error {
	p := path.Clean(strings.TrimPrefix(c.Words[0], "$PWD/"))
	if path.Dir(p) != scriptBinDir {
		return xerrors.Wrapf(errCollect, "パスで起動するものは %s/ の道具だけを読みます: %s", scriptBinDir, c.Words[0])
	}
	// サブコマンド（最初の引数）だけは字面で決まらなければならない。ほかの引数は、字面で決まらなければ空にする
	// （道具の中で、起動を選ぶ値として使われていれば、Go の導出がそれを解けずに落とす）。
	if len(c.Words) > 1 && !c.Literal[1] {
		return xerrors.Wrapf(errCollect, "%s のサブコマンドが字面で決まりません", c.Words[0])
	}
	args := slices.Clone(c.Words[1:])
	for i := range args {
		if !c.Literal[i+1] {
			args[i] = ""
		}
	}
	built := map[string]bool{}
	for t := range n.Built {
		built[t] = true
	}
	n.Tools = append(n.Tools, toolRun{Tool: path.Base(p), Args: args, PathBin: pathBin, Built: built})
	return nil
}

// positional は、sh -c の本文の $0 と位置引数です。
type positional struct {
	// pathBin は、sh -c の起動の PATH が tmp/bin を先頭に置いたかで、本文の起動に引き継ぐ。
	pathBin bool
	zero    string
	args    []string
	lit     []bool
}

// bind は、起動の語のうち、ちょうど $0・$1…・"$@" であるものを、外側の引数に置き換えます。
func (p *positional) bind(c shCall) shCall {
	if p == nil {
		return c
	}
	out := shCall{Assigns: c.Assigns, Line: c.Line}
	for i, w := range c.Words {
		switch prm := c.Params[i]; {
		case prm == "@":
			for j, a := range p.args {
				out.add(a, p.lit[j], "")
			}
			continue
		case prm == "0":
			out.add(p.zero, true, "")
			continue
		case len(prm) == 1 && prm[0] >= '1' && prm[0] <= '9':
			k := int(prm[0] - '1')
			if k < len(p.args) {
				out.add(p.args[k], p.lit[k], "")
			} else {
				out.add("", true, "")
			}
			continue
		}
		out.add(w, c.Literal[i], c.Params[i])
	}
	return out
}

func (c *shCall) add(w string, lit bool, param string) {
	c.Words = append(c.Words, w)
	c.Literal = append(c.Literal, lit)
	if lit {
		c.Prefix = append(c.Prefix, w)
	} else {
		c.Prefix = append(c.Prefix, "")
	}
	c.Params = append(c.Params, param)
}
