package main

import (
	"encoding/json"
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

// mergeDecls は、base の commit の宣言 base、base と Pull Request の head の merge-base の宣言 mb、Pull Request の木の宣言
// head から、その Pull Request で判定する検査を返す。外したかは、Pull Request が実際に変えた
// もの（mb から head への差）で決める —— base と head だけを比べると、分岐の後に base が足した検査を Pull Request が外したと
// 読み、判定から落とす。
//
//   - base と head の両方に在る検査は、base の値で判定する。Pull Request の側で paths や required を緩めても効かない。
//   - base に在り head に無い検査は、mb に在れば Pull Request が外した検査として判定しない（外したことは宣言の差分に現れる）。
//     mb に無ければ分岐の後に base が足した検査で、base の値で判定する。
//   - head に在り base に無い検査は、head の値で判定する（ADR-0603 決定17）。
//   - 部分の扱いは [mergeParts] が決める。
//
// 判定する検査の順は、base の宣言の順のあとに、head にだけ在る検査を head の順で並べる。
func mergeDecls(base, mb, head checksdecl.Decl) checksdecl.Decl {
	inHead := map[string]checksdecl.Check{}
	for _, c := range head.Checks {
		inHead[c.Name] = c
	}
	inMB := map[string]bool{}
	for _, c := range mb.Checks {
		inMB[c.Name] = true
	}
	units := map[string][]string{}
	for _, u := range base.Units() {
		units[u.Name] = u.Paths
	}
	inBase := map[string]bool{}
	var judged checksdecl.Decl
	for _, c := range base.Checks {
		inBase[c.Name] = true
		h, ok := inHead[c.Name]
		switch {
		case ok:
			judged.Checks = append(judged.Checks, mergeParts(&c, h, units))
		case !inMB[c.Name]:
			judged.Checks = append(judged.Checks, c)
		}
	}
	for _, c := range head.Checks {
		if !inBase[c.Name] {
			judged.Checks = append(judged.Checks, mergeParts(nil, c, units))
		}
	}
	return judged
}

// mergeParts は、Pull Request の木の宣言の検査 head と、base の宣言の同じ名前の検査 base（無ければ nil）から、判定に使う
// 宣言を返す。units は base の宣言の、paths を自分で持つ単位（[checksdecl.Decl.Units]）の名前ごとの paths。
//
//   - 部分は head の並びで、base の宣言に同じ名前の単位（部分か、部分を持たない検査）が在れば、その paths と head の paths の
//     和を使う（どちらかが空なら空）。部分を別の検査へ移しても、検査を束の部分にしても、Pull Request の側で paths を狭められず、
//     同じ Pull Request で足した入力でも走る
//   - base に無い部分（足した部分）は head の paths を使う。head に無い部分（外した部分）は使わない —— その step は Pull
//     Request の木の workflow に無い
//   - 検査の paths は、base に在る検査なら base の paths に部分の paths の和を加え、足した検査なら部分の paths の和にする。
//     どれかが空なら空
//
// 部分を持たない head の検査は、base に在れば base の値を、無ければ head の値をそのまま使う。
func mergeParts(base *checksdecl.Check, head checksdecl.Check, units map[string][]string) checksdecl.Check {
	if len(head.Parts) == 0 {
		if base == nil {
			return head
		}
		out := *base
		out.Parts = nil
		return out
	}
	parts := mergedParts(head.Parts, units)
	union := checksdecl.UnionPaths(parts)
	if base == nil {
		head.Parts, head.Paths = parts, union
		return head
	}
	out := *base
	out.Parts, out.Paths = parts, widen(base.Paths, union)
	return out
}

// mergedParts は、head の部分 parts を、base の宣言の同じ名前の単位 units の paths と合わせて返します（[mergeParts]）。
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

// selectChecks は、[mergeDecls] が決めた検査 judged のうち、その Pull Request で走るべき検査の名前を judged の順に返す。
// base の宣言 base に在る検査は base の commit の分岐の宣言 b で、Pull Request の木の宣言にだけ在る検査は
// Pull Request の木の分岐の宣言で選ぶ（ADR-0603 決定17）。足した検査を base の分岐の宣言で選ぶと、同じ変更が
// 足したデプロイブランチの env を plan_env に持つ検査が、その env を知らない宣言で [checksdecl.ErrPlanEnv] になる。
// Pull Request の木の分岐の宣言は、足した検査があるときにだけ headBranches で読む。
func selectChecks(judged, base checksdecl.Decl, ch checksdecl.Change, baseRef string, b branchdecl.Branches, headBranches func() (branchdecl.Branches, error)) ([]string, error) {
	inBase := map[string]bool{}
	for _, c := range base.Checks {
		inBase[c.Name] = true
	}
	var (
		head   branchdecl.Branches
		loaded bool
		out    []string
	)
	for _, c := range judged.Checks {
		decl := b
		if !inBase[c.Name] {
			if !loaded {
				hb, err := headBranches()
				if err != nil {
					return nil, xerrors.Wrap(err, "Pull Request の木の分岐の宣言")
				}
				head, loaded = hb, true
			}
			decl = head
		}
		ok, err := c.Selected(ch, baseRef, decl)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, c.Name)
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
