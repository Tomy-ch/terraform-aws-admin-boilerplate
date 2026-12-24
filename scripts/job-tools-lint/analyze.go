package main

import (
	"context"
	"maps"
	"path"
	"slices"
	"sort"
	"strings"
	"terraform-aws-boilerplate/scripts/lib/shcall"

	"terraform-aws-boilerplate/scripts/lib/checkset"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// checkSetDir は、check-set の子の make を展開するときに CHECK_SET_DIR に置く記号の値です。
const checkSetDir = "job-tools-lint-check-set-dir"

// maxDepth は、再帰の make を辿る深さの上限です。循環を止める。
const maxDepth = 8

// lineErrFormat は、読めなかった make の行と、その理由を並べる誤りの形です。
const lineErrFormat = "%s: %v"

// analyzer は、make の起動を展開し、要るものを集めます。同じ引数と env の起動は1回だけ展開する。
type analyzer struct {
	exp  *expander
	memo map[string]*needs
}

func newAnalyzer(exp *expander) *analyzer {
	return &analyzer{exp: exp, memo: map[string]*needs{}}
}

func invKey(inv makeInvocation) string {
	keys := make([]string, 0, len(inv.Env))
	for k := range inv.Env {
		keys = append(keys, k+"="+inv.Env[k])
	}
	sort.Strings(keys)
	return strings.Join(inv.Args, "\x1f") + "\x1e" + strings.Join(keys, "\x1f")
}

func (a *analyzer) needsOf(ctx context.Context, inv makeInvocation) (*needs, error) {
	return a.walk(ctx, inv, 0)
}

func (a *analyzer) walk(ctx context.Context, inv makeInvocation, depth int) (*needs, error) {
	if depth > maxDepth {
		return nil, xerrors.Wrapf(errCollect, "再帰の make が %d 段を超えます: make %s", maxDepth, strings.Join(inv.Args, " "))
	}
	key := invKey(inv)
	if n, ok := a.memo[key]; ok {
		return n, nil
	}
	x, err := a.exp.expand(ctx, inv)
	if err != nil {
		return nil, err
	}
	n := newNeeds()
	lines := map[string]bool{}
	for _, l := range x.Lines {
		lines[l] = true
	}
	recursive := map[string]bool{}
	for _, r := range x.Records {
		if lines[strings.TrimSpace(r)] {
			recursive[strings.TrimSpace(r)] = true
			continue
		}
		if err := collectQuery(r, n); err != nil {
			return nil, err
		}
	}
	for _, l := range x.Lines {
		if recursive[l] {
			child, err := a.recursiveLine(ctx, inv, l, n, depth)
			if err != nil {
				return nil, err
			}
			n.merge(child)
			continue
		}
		if err := collectLine(l, n); err != nil {
			return nil, err
		}
	}
	a.memo[key] = n
	return n, nil
}

// recursiveLine は、-n でも make が実行する行（$(MAKE) を含む行）を読みます。行の中の全部の起動を読み、子の make は辿り直し、
// check-set の組の入口は組の子の make を辿り直し、ほかの起動はその行の要求として n に足す。子の make も check-set も起動しない
// 行は落とす（$(MAKE) を文字として使う形は、-n が実行するかが読めない）。返すのは子の make の要求の和。
func (a *analyzer) recursiveLine(ctx context.Context, parent makeInvocation, line string, n *needs, depth int) (*needs, error) {
	calls, err := parseCalls(line)
	if err != nil {
		return nil, xerrors.Wrapf(errCollect, lineErrFormat, line, err)
	}
	children := newNeeds()
	own := newNeeds()
	found := false
	for _, raw := range calls {
		child, isMake, err := a.lineCall(ctx, parent, raw, line, own, depth)
		if err != nil {
			return nil, err
		}
		if isMake {
			children.merge(child)
			found = true
		}
	}
	n.merge(own)
	sets, err := a.checkSetChildren(ctx, parent, own, line, depth)
	if err != nil {
		return nil, err
	}
	if sets != nil {
		children.merge(sets)
		found = true
	}
	if !found {
		return nil, xerrors.Wrapf(errCollect, "-n でも実行される行のうち、子の make も check-set も起動しない行は読めません: %s", line)
	}
	return children, nil
}

// lineCall は、行 line の1つの起動 raw を読みます。子の make なら辿り直した要求と true を返し、ほかの起動はその行の要求
// として own に足す。$(MAKE) は make 自身のパスに展開される（PATH で探したパスと同じとは限らない）ので、名前の末尾が make の
// 起動を子の make とする。
func (a *analyzer) lineCall(ctx context.Context, parent makeInvocation, raw shCall, line string, own *needs, depth int) (*needs, bool, error) {
	c, wrapped, cleared, err := unwrapCallEnv(raw)
	if err != nil {
		return nil, false, xerrors.Wrapf(errCollect, lineErrFormat, line, err)
	}
	if name := c.Name(); name == "" || path.Base(name) != "make" {
		return nil, false, collectCalls([]shCall{raw}, nil, own)
	}
	if slices.Contains(wrapped, "env") {
		own.Names["env"] = true
	}
	child, err := a.childMake(ctx, parent, c, cleared, line, depth)
	return child, true, err
}

// childMake は、行 line の子の make の起動 c を、親 parent から引き継いで辿り直した要求を返します。cleared は、前置きが
// env を写せない形で変えたか（env -i、変数を消す置換）で、その後ろの子の make は読めない。
func (a *analyzer) childMake(ctx context.Context, parent makeInvocation, c shCall, cleared bool, line string, depth int) (*needs, error) {
	if cleared {
		return nil, xerrors.Wrapf(errCollect, "env -i か変数を消す置換の後ろの子の make は、env を写せないので読めません: %s", line)
	}
	inv, err := childMakeInvocation(parent, c, line)
	if err != nil {
		return nil, err
	}
	return a.walk(ctx, inv, depth+1)
}

// childMakeInvocation は、行 line の子の make の起動 c を、親 parent から引き継いだ起動に組みます。引数はすべて字面で
// 決まり、checkChildArgs を通ることを要する。前置きの代入（env A=1 $(MAKE) ... を含む）は、子の make の env になる。
func childMakeInvocation(parent makeInvocation, c shCall, line string) (makeInvocation, error) {
	args := make([]string, 0, len(c.Words)-1)
	for i := 1; i < len(c.Words); i++ {
		if !c.Literal[i] {
			return makeInvocation{}, xerrors.Wrapf(errCollect, "子の make の引数が字面で決まりません: %s", line)
		}
		args = append(args, c.Words[i])
	}
	if err := checkChildArgs(args); err != nil {
		return makeInvocation{}, xerrors.Wrapf(errCollect, lineErrFormat, line, err)
	}
	inv := childInvocation(parent, args)
	if len(c.Assigns) == 0 {
		return inv, nil
	}
	env := maps.Clone(inv.Env)
	if env == nil {
		env = map[string]string{}
	}
	for k, v := range c.Assigns {
		if v == shcall.DynamicValue {
			return makeInvocation{}, xerrors.Wrapf(errCollect, "子の make の前置きの %s の値が字面で決まりません: %s", k, line)
		}
		env[k] = v
	}
	inv.Env = env
	return inv, nil
}

// checkSetChildren は、行 line の要求 own のうち check-set の組の入口ごとに、組の子の make を辿り直した要求の和を返します。
// check-set の起動が無ければ nil。
func (a *analyzer) checkSetChildren(ctx context.Context, parent makeInvocation, own *needs, line string, depth int) (*needs, error) {
	var out *needs
	for _, t := range own.Tools {
		if t.Tool != "check-set" {
			continue
		}
		set, ok := flagValue(t.Args, "-set")
		if !ok || len(t.Args) == 0 || t.Args[0] != "run" {
			return nil, xerrors.Wrapf(errCollect, "check-set の起動を読めません: %s", line)
		}
		targets, err := checkset.Targets(set)
		if err != nil {
			return nil, xerrors.Wrapf(errCollect, lineErrFormat, line, err)
		}
		child, err := a.walk(ctx, childInvocation(parent, checkset.ChildArgs(checkSetDir, targets)), depth+1)
		if err != nil {
			return nil, err
		}
		if out == nil {
			out = newNeeds()
		}
		out.merge(child)
	}
	return out, nil
}

// childInvocation は、子の make の起動を、親の env と、親の引数の変数の代入を引き継いで組みます。
func childInvocation(parent makeInvocation, args []string) makeInvocation {
	var vars []string
	for _, a := range parent.Args {
		if makeVarAssign.MatchString(a) {
			vars = append(vars, a)
		}
	}
	return makeInvocation{Args: slices.Concat(vars, args), Env: parent.Env}
}

func flagValue(args []string, name string) (string, bool) {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == name {
			return args[i+1], true
		}
	}
	return "", false
}

// collectQuery は、$(shell ...) の問い合わせを読みます。閉じた一覧の、1つの単純な起動の形（queryWords）だけを受け、ほかは
// 落とします。
func collectQuery(cmd string, n *needs) error {
	f, ok := queryWords(cmd)
	switch {
	case !ok:
		return xerrors.Wrapf(errCollect, "$(shell ...) の問い合わせが1つの単純な起動ではありません: %s", cmd)
	case len(f) == 3 && f[0] == "mise" && f[1] == "where":
		n.Names["mise"] = true
		n.MiseWhere = append(n.MiseWhere, f[2])
	case slices.Equal(f, []string{"git", "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD"}):
		n.Names["git"] = true
	case slices.Equal(f, []string{"gh", "repo", "view", "--json", "nameWithOwner", "-q", ".nameWithOwner"}):
		n.Names["gh"] = true
	default:
		return xerrors.Wrapf(errCollect, "$(shell ...) の問い合わせの一覧に無いものです: %s", cmd)
	}
	return nil
}

func (n *needs) merge(o *needs) {
	if o == nil {
		return
	}
	for k := range o.Names {
		n.Names[k] = true
	}
	n.Tools = append(n.Tools, o.Tools...)
	n.MiseWhere = append(n.MiseWhere, o.MiseWhere...)
	n.GoTest = n.GoTest || o.GoTest
	for t := range o.Built {
		n.Built[t] = true
	}
}
