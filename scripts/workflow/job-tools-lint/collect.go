package main

import (
	"path"
	"scripts/lib/shcall"
	"slices"
	"strings"

	"scripts/lib/tooldir"
	"scripts/lib/xerrors"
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
	// Built は、tmp/bin にビルドした道具です。runner.mk の形（一時ディレクトリへの go -C scripts build と、tmp/bin/<道具>
	// への mv -f）の組で数える。staged は、同じ shell の中で一時ディレクトリへビルドした道具から、その出力の原文への対応です。
	// mv -f の置き換える元の原文が出力の原文と同じときだけ組にする。shell が別になる（recipe の別の行、sh -c の本文）と空に戻す。
	Built  map[string]bool
	staged map[string]string
}

func newNeeds() *needs {
	return &needs{Names: map[string]bool{}, Built: map[string]bool{}, staged: map[string]string{}}
}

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
	n.staged = map[string]string{} // recipe の行ごとに別の shell で走る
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
	if !found && rest == "" && c.Assigns["PATH"] == shcall.DynamicValue {
		return false // 先頭の要素が字面で決まらない
	}
	return strings.HasSuffix(path.Clean(first), "/"+scriptBinDir)
}

func collectCall(c shCall, n *needs, pathBin bool) error {
	pathBin = pathBin || pathHasBin(c)
	u, wrapped, err := unwrapCall(c)
	if err != nil {
		return xerrors.Wrapf(errCollect, "%s: %v", strings.Join(c.Words, " "), err)
	}
	if slices.Contains(wrapped, "env") {
		n.Names["env"] = true
	}
	if len(u.Words) == 0 {
		return nil
	}
	c = u
	pathBin = pathBin || pathHasBin(c)
	name := c.Name()
	if t, ok := builtRunTool(c, n); ok {
		return collectToolRun(c, n, pathBin, t)
	}
	switch {
	case name == "":
		return xerrors.Wrapf(errCollect, "起動の名前が字面で決まりません: %s", strings.Join(c.Words, " "))
	case slices.Contains(unreadableBuiltins, name):
		return xerrors.Wrapf(errCollect, "%s の中身は読めません: %s", name, strings.Join(c.Words, " "))
	case name == "trap":
		return collectTrap(c, n)
	case slices.Contains(shellBuiltins, name):
		return nil
	case name == "sh" || name == "bash":
		return collectShC(c, n, pathBin)
	case strings.Contains(name, "/"):
		return collectPathRun(c, n, pathBin)
	}
	n.Names[name] = true
	if name == "go" && slices.Contains(c.Words, "test") {
		n.GoTest = true
	}
	stageBuild(c, n)
	return nil
}

// collectTrap は、trap の本文を起動として読みます。本文は後で実行される（後始末の rm など）。本文の無い形と、option の形は
// 読まない。本文が字面で決まらなければ誤り。
func collectTrap(c shCall, n *needs) error {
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
}

// stageBuild は、起動 c が一時ディレクトリへのビルド（goBuild）なら n.staged に入れ、tmp/bin への置き換え（installBin）で
// 置き換える元がそのビルドの出力の原文なら、その道具を n.Built に入れます。
func stageBuild(c shCall, n *needs) {
	if t, out, ok := goBuild(c); ok {
		// 同じ出力へ別の道具をビルドし直したら、その出力は後の道具のものになる。
		for prev, o := range n.staged {
			if o == out {
				delete(n.staged, prev)
			}
		}
		n.staged[t] = out
	}
	if t, src, ok := installBin(c); ok && n.staged[t] == src {
		n.Built[t] = true
	}
}

// goBuild は、go -C scripts build -o <出力> ./<区分>/<道具> の形で、出力が字面で決まらない（runner.mk が mktemp -d で
// 作った一時ディレクトリの下）なら、道具の名前（置き場の basename。lib/tooldir）と出力の原文を返します。原文が取れないか、
// 置き場が <区分>/<道具> の形でなければ読みません。
func goBuild(c shCall) (tool, out string, ok bool) {
	w := c.Words
	if len(w) != 7 || w[0] != "go" || w[1] != "-C" || w[2] != "scripts" || w[3] != "build" || w[4] != "-o" || c.Literal[5] ||
		!strings.HasPrefix(w[6], "./") || len(c.Raw) != len(w) || c.Raw[5] == "" {
		return "", "", false
	}
	dir := strings.TrimPrefix(w[6], "./")
	if !tooldir.Valid(dir) {
		return "", "", false
	}
	return tooldir.Name(dir), c.Raw[5], true
}

// installBin は、mv -f <一時の出力> <tmp/bin/<道具>> の形で、置き換える元が字面で決まらず、先が tmp/bin の直下なら、
// 道具の名前と置き換える元の原文を返します。原文が取れなければ読みません。
func installBin(c shCall) (tool, src string, ok bool) {
	w := c.Words
	if len(w) != 4 || w[0] != "mv" || w[1] != "-f" || c.Literal[2] || !c.Literal[3] || len(c.Raw) != len(w) || c.Raw[2] == "" {
		return "", "", false
	}
	p := path.Clean(strings.TrimPrefix(w[3], "$PWD/"))
	if path.Dir(p) != scriptBinDir {
		return "", "", false
	}
	return path.Base(p), c.Raw[2], true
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
	// 本文は別の shell で走るので、外のビルドと本文の置き換えを組にしない。本文の中のビルドも外へ持ち出さない。
	outerStaged := n.staged
	n.staged = map[string]string{}
	defer func() { n.staged = outerStaged }()
	return collectCalls(calls, pos, n)
}

// collectPathRun は、パスで起動するものを読みます。runner.mk がビルドした scripts/ の道具だけを読み、ほかは落とします。
func collectPathRun(c shCall, n *needs, pathBin bool) error {
	p := path.Clean(strings.TrimPrefix(c.Words[0], "$PWD/"))
	if path.Dir(p) != scriptBinDir {
		return xerrors.Wrapf(errCollect, "パスで起動するものは %s/ の道具だけを読みます: %s", scriptBinDir, c.Words[0])
	}
	return collectToolRun(c, n, pathBin, path.Base(p))
}

// builtRunTool は、起動の名前の語が、同じ shell の中で一時ディレクトリへビルドした出力の原文と同じなら、その道具の
// 名前を返します（runner.mk の前置きが、自分でビルドした binary を exec する形）。
func builtRunTool(c shCall, n *needs) (string, bool) {
	if len(c.Words) == 0 || c.Literal[0] || len(c.Raw) == 0 || c.Raw[0] == "" {
		return "", false
	}
	for t, out := range n.staged {
		if out == c.Raw[0] {
			return t, true
		}
	}
	return "", false
}

// collectToolRun は、scripts/ の道具 tool の起動を読みます。
func collectToolRun(c shCall, n *needs, pathBin bool, tool string) error {
	// サブコマンド（最初の引数）だけは字面で決まらなければならない。ほかの引数は、字面で決まらなければ空にする
	// （道具の中で、起動を選ぶ値として使われていれば、Go の導出がそれを解けずに落とす）。
	if len(c.Words) > 1 && !c.Literal[1] {
		return xerrors.Wrapf(errCollect, "%s のサブコマンドが字面で決まりません", tool)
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
	n.Tools = append(n.Tools, toolRun{Tool: tool, Args: args, PathBin: pathBin, Built: built})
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
				out.add(a, p.lit[j], "", "")
			}
			continue
		case prm == "0":
			out.add(p.zero, true, "", "")
			continue
		case len(prm) == 1 && prm[0] >= '1' && prm[0] <= '9':
			k := int(prm[0] - '1')
			if k < len(p.args) {
				out.add(p.args[k], p.lit[k], "", "")
			} else {
				out.add("", true, "", "")
			}
			continue
		}
		raw := ""
		if i < len(c.Raw) {
			raw = c.Raw[i]
		}
		out.add(w, c.Literal[i], c.Params[i], raw)
	}
	return out
}

// add は、語を1つ足します。raw は語の原文で、外側の引数に置き換えた語では空です。
func (c *shCall) add(w string, lit bool, param, raw string) {
	c.Raw = append(c.Raw, raw)
	c.Subst = append(c.Subst, false)
	c.Words = append(c.Words, w)
	c.Literal = append(c.Literal, lit)
	if lit {
		c.Prefix = append(c.Prefix, w)
	} else {
		c.Prefix = append(c.Prefix, "")
	}
	c.Params = append(c.Params, param)
}
