package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"

	"scripts/lib/branchdecl"
	"scripts/lib/checksdecl"
	"scripts/lib/xerrors"
)

var (
	errNeeds  = xerrors.New("needs を読めません")
	errFailed = xerrors.New("gate の判定が合格ではありません")
)

type need struct {
	Result string `json:"result"`
}

// row は、判定の表の1行。job summary に全件を出す。
type row struct {
	Name     string
	Required bool
	Should   bool
	Result   string
	State    runState
	// RunID・Attempt・URL は、結果を受け取った run の試行。run が無いか、run を問い合わせない判定では零。
	RunID   int64
	Attempt int
	URL     string
	// Failed は、失敗した run の中で失敗した job と step の一覧（[addFailedJobs]）。
	Failed []string
}

func parseNeeds(raw string) (map[string]need, error) {
	if raw == "" {
		return nil, xerrors.Wrap(errNeeds, "needs が空です")
	}
	var n map[string]need
	if err := json.Unmarshal([]byte(raw), &n); err != nil {
		return nil, xerrors.Wrapf(errNeeds, "%v", err)
	}
	if len(n) == 0 {
		return nil, xerrors.Wrap(errNeeds, "needs に job がありません")
	}
	return n, nil
}

// errRemoved は、base の宣言に在る検査を、外してよい印の無いまま Pull Request が外すことを表す。
var errRemoved = xerrors.New("検査の宣言から外してよい印の無い検査が外れています")

// removedChecks は、base の宣言に在り merge の結果の木の宣言 tree に無い検査を、base の宣言の順に返す。
func removedChecks(base, tree checksdecl.Decl) []checksdecl.Check {
	var out []checksdecl.Check
	for _, c := range base.Checks {
		if !slices.Contains(tree.Names(), c.Name) {
			out = append(out, c)
		}
	}
	return out
}

// judgeRemoved は、外れた検査 removed のそれぞれに添える行と、外してよい印の無いものが在れば errRemoved を返す。印は base の
// 宣言のものなので、同じ Pull Request で足しても効かない。
func judgeRemoved(removed []checksdecl.Check) ([]string, error) {
	var notes, unmarked []string
	for _, c := range removed {
		if c.Removable == nil {
			unmarked = append(unmarked, c.Name)
			continue
		}
		notes = append(notes, fmt.Sprintf("⚠️ この Pull Request は検査 %s を外します（base の宣言の理由: %s）", c.Name, *c.Removable))
	}
	if len(unmarked) > 0 {
		return notes, xerrors.Wrapf(errRemoved, "%s（removable を足す Pull Request を先に入れてください）", checksdecl.JoinNames(unmarked))
	}
	return notes, nil
}

// mergeDecls は、base の commit の宣言 base と merge の結果の木の宣言 tree から、その Pull Request で判定する検査を、tree の順に
// 返す。検査の workflow は merge の結果の木のものが走るので、workflow とまとめ方は tree の値を使う。合否に数えるかは、
// どちらかが数えるなら数える。部分の扱いは [mergedParts] が決める。tree に無い検査は [removedChecks] が受け持つ。
func mergeDecls(base, tree checksdecl.Decl) checksdecl.Decl {
	units := map[string][]string{}
	for _, u := range base.Units() {
		units[u.Name] = u.Paths
	}
	required := map[string]bool{}
	for _, c := range base.Checks {
		required[c.Name] = c.IsRequired()
	}
	var judged checksdecl.Decl
	for _, c := range tree.Checks {
		if required[c.Name] {
			yes := true
			c.Required = &yes
		}
		if len(c.Parts) > 0 {
			c.Parts = mergedParts(c.Parts, units)
			c.Paths = checksdecl.UnionPaths(c.Parts)
		}
		judged.Checks = append(judged.Checks, c)
	}
	return judged
}

// mergedParts は、head の部分 parts を、base の宣言の同じ名前の単位 units（部分か、部分を持たない検査）の paths との和にして返します
// （どちらかが空なら空）。部分を別の検査へ移しても、検査を束の部分にしても、Pull Request の側で paths を狭められない。
func mergedParts(parts []checksdecl.Part, units map[string][]string) []checksdecl.Part {
	out := make([]checksdecl.Part, 0, len(parts))
	for _, p := range parts {
		if bp, ok := units[p.Name]; ok {
			p = checksdecl.Part{Name: p.Name, Paths: widen(bp, p.Paths)}
		}
		out = append(out, p)
	}
	return out
}

// widen は、base の paths と head の paths の和を、base の順のあとに head にだけ在るものを続けて返します。どちらかが空なら
// 空（常に走る）。
func widen(base, head []string) []string {
	if len(base) == 0 || len(head) == 0 {
		return []string{}
	}
	out := slices.Clone(base)
	for _, g := range head {
		if !slices.Contains(out, g) {
			out = append(out, g)
		}
	}
	return out
}

// selector は、検査を選ぶ宣言の組。検査の宣言と分岐の宣言は、同じ木のものを組にする —— 足したデプロイブランチの env を
// plan_env に持つ検査を、その env を知らない分岐の宣言で選ぶと [checksdecl.ErrPlanEnv] になる。
type selector struct {
	checks   checksdecl.Decl
	branches branchdecl.Branches
}

// selectChecks は、[mergeDecls] が決めた検査 judged のうち、sels のどれかの宣言で走るべき検査の名前を judged の順に返す
// （ADR-0603 決定17）。Pull Request の木の側の宣言には judged を渡す —— 別の検査から移した部分は、base の paths でも走る。
func selectChecks(judged checksdecl.Decl, ch checksdecl.Change, baseRef string, sels ...selector) ([]string, error) {
	should := map[string]bool{}
	for _, s := range sels {
		for _, c := range s.checks.Checks {
			ok, err := c.Selected(ch, baseRef, s.branches)
			if err != nil {
				return nil, err
			}
			should[c.Name] = should[c.Name] || ok
		}
	}
	var out []string
	for _, name := range judged.Names() {
		if should[name] {
			out = append(out, name)
		}
	}
	return out, nil
}

// judgeNeeds は、needs のすべての job の判定。どの job も success のときだけ合格する。行は job の名前の順に並べる。
// needs が空なら、何も判定していないので errNeeds を返す。
func judgeNeeds(needs map[string]need) ([]row, error) {
	if len(needs) == 0 {
		return nil, xerrors.Wrap(errNeeds, "needs に job がありません")
	}
	names := make([]string, 0, len(needs))
	for name := range needs {
		names = append(names, name)
	}
	sort.Strings(names)
	rows := make([]row, 0, len(names))
	failed := 0
	for _, name := range names {
		r := row{Name: name, Required: true, Should: true, Result: needs[name].Result}
		if r.Result == "success" {
			r.State = stateOK
		} else {
			failed++
		}
		rows = append(rows, r)
	}
	if failed > 0 {
		return rows, xerrors.Wrapf(errFailed, "%d 件", failed)
	}
	return rows, nil
}
