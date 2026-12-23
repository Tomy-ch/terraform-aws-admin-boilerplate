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
		return nil, xerrors.Wrapf(errCollect, "%s: %v", line, err)
	}
	children := newNeeds()
	own := newNeeds()
	found := false
	for _, raw := range calls {
		c, wrapped, cleared, err := unwrapCallEnv(raw)
		if err != nil {
			return nil, xerrors.Wrapf(errCollect, "%s: %v", line, err)
		}
		// $(MAKE) は make 自身のパスに展開される（PATH で探したパスと同じとは限らない）。名前の末尾が make の起動を子の
		// make とする。
		if name := c.Name(); name != "" && path.Base(name) == "make" {
			if slices.Contains(wrapped, "env") {
				own.Names["env"] = true
			}
			if cleared {
				return nil, xerrors.Wrapf(errCollect, "env -i か変数を消す置換の後ろの子の make は、env を写せないので読めません: %s", line)
			}
			args := make([]string, 0, len(c.Words)-1)
			for i := 1; i < len(c.Words); i++ {
				if !c.Literal[i] {
					return nil, xerrors.Wrapf(errCollect, "子の make の引数が字面で決まりません: %s", line)
				}
				args = append(args, c.Words[i])
			}
			if err := checkChildArgs(args); err != nil {
				return nil, xerrors.Wrapf(errCollect, "%s: %v", line, err)
			}
			inv := childInvocation(parent, args)
			// 前置きの代入（env A=1 $(MAKE) ... を含む）は、子の make の env になる。
			if len(c.Assigns) > 0 {
				env := maps.Clone(inv.Env)
				if env == nil {
					env = map[string]string{}
				}
				for k, v := range c.Assigns {
					if v == shcall.DynamicValue {
						return nil, xerrors.Wrapf(errCollect, "子の make の前置きの %s の値が字面で決まりません: %s", k, line)
					}
					env[k] = v
				}
				inv.Env = env
			}
			child, err := a.walk(ctx, inv, depth+1)
			if err != nil {
				return nil, err
			}
			children.merge(child)
			found = true
			continue
		}
		if err := collectCalls([]shCall{raw}, nil, own); err != nil {
			return nil, err
		}
	}
	n.merge(own)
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
			return nil, xerrors.Wrapf(errCollect, "%s: %v", line, err)
		}
		child, err := a.walk(ctx, childInvocation(parent, checkset.ChildArgs(checkSetDir, targets)), depth+1)
		if err != nil {
			return nil, err
		}
		children.merge(child)
		found = true
	}
	if !found {
		return nil, xerrors.Wrapf(errCollect, "-n でも実行される行のうち、子の make も check-set も起動しない行は読めません: %s", line)
	}
	return children, nil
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
