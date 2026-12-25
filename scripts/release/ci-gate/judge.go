package main

import (
	"encoding/json"
	"slices"
	"sort"

	"scripts/lib/branchdecl"
	"scripts/lib/checksdecl"
	"scripts/lib/xerrors"
)

// changesJob は、gate の workflow で走るべき検査を決める job の id。
const changesJob = "changes"

func callerJob(name string) string { return checksdecl.CallerJob(name) }

func callerJobs(names []string) []string {
	out := make([]string, 0, len(names))
	for _, n := range names {
		out = append(out, callerJob(n))
	}
	return out
}

var (
	errNeeds  = xerrors.New("gate が受け取った job の集合が宣言と合いません")
	errFailed = xerrors.New("gate の判定が合格ではありません")
)

type need struct {
	Result  string            `json:"result"`
	Outputs map[string]string `json:"outputs"`
}

// row は、判定の表の1行。job summary に全件を出す。
type row struct {
	Name     string
	Required bool
	Should   bool
	Result   string
	OK       bool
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

// sameSet は、want と got の key の集合が一致するかを両方向で見る。optional は got に在っても無くてもよい key。
func sameSet(want, optional []string, got map[string]need) error {
	var missing, extra []string
	for _, w := range want {
		if _, ok := got[w]; !ok {
			missing = append(missing, w)
		}
	}
	for g := range got {
		if !slices.Contains(want, g) && !slices.Contains(optional, g) {
			extra = append(extra, g)
		}
	}
	if len(missing) > 0 || len(extra) > 0 {
		sort.Strings(extra)
		return xerrors.Wrapf(errNeeds, "宣言にあり needs に無い: [%s] / needs にあり宣言に無い: [%s]", checksdecl.JoinNames(missing), checksdecl.JoinNames(extra))
	}
	return nil
}

// changesRow は、changes の job の結果 ch の判定の行を返します。success で、出力の run が run と一致するときだけ合格。
func changesRow(ch need, run []string) row {
	if ch.Result != "success" {
		return row{Name: changesJob, Required: true, Should: true, Result: ch.Result}
	}
	var got []string
	if err := json.Unmarshal([]byte(ch.Outputs["run"]), &got); err != nil || !slices.Equal(got, run) {
		return row{Name: changesJob + "（出力の照合）", Required: true, Should: true, Result: "mismatch"}
	}
	return row{Name: changesJob, Required: true, Should: true, Result: ch.Result, OK: true}
}

// mergeDecls は、base の commit の宣言 base、base と Pull Request の head の merge-base の宣言 mb、Pull Request の木の宣言
// head から、その Pull Request で判定する検査と、宣言から外した検査の名前を返す。外したかは、Pull Request が実際に変えた
// もの（mb から head への差）で決める —— base と head だけを比べると、分岐の後に base が足した検査を Pull Request が外したと
// 読み、判定から落とす。
//
//   - base と head の両方に在る検査は、base の値で判定する。Pull Request の側で paths や required を緩めても効かない。
//   - base に在り head に無い検査は、mb に在れば Pull Request が外した検査として判定しない（外したことは宣言の差分に現れる）。
//     mb に無ければ分岐の後に base が足した検査で、base の値で判定する。
//   - head に在り base に無い検査は、head の値で判定する（ADR-0603 決定17）。分岐の後に base が外した検査なら、gate の
//     workflow はその job を呼ばないので、needs の照合で落ち、base の取り込みを求める。
//   - 部分の扱いは [mergeParts] が決める。
//
// 判定する検査の順は、base の宣言の順のあとに、head にだけ在る検査を head の順で並べる。
func mergeDecls(base, mb, head checksdecl.Decl) (checksdecl.Decl, []string) {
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
	var (
		judged  checksdecl.Decl
		skipped []string
	)
	for _, c := range base.Checks {
		inBase[c.Name] = true
		h, ok := inHead[c.Name]
		switch {
		case ok:
			judged.Checks = append(judged.Checks, mergeParts(&c, h, units))
		case inMB[c.Name]:
			skipped = append(skipped, c.Name)
		default:
			judged.Checks = append(judged.Checks, c)
		}
	}
	for _, c := range head.Checks {
		if !inBase[c.Name] {
			judged.Checks = append(judged.Checks, mergeParts(nil, c, units))
		}
	}
	return judged, skipped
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

// judgePR は、Pull Request の gate の判定。d は [mergeDecls] が決めた判定する検査、removed は宣言から外した検査。
// should は gate が自分で決め直した走るべき検査、run はそれに走る部分を足した並び（[runList]）で、changes の job の出力
// （run）は run と一致しなければならない。changes の出力を信じて判定すると、それが過小なときに検査や部分を省いたまま合格する。
//
// 合格の条件:
//   - needs の job の集合が、判定する検査と changes の job に一致する。外した検査の job は在っても無くてもよい。
//   - changes の job が success で、出力が run と一致する。
//   - required の検査のうち、走るべきものは success、走るべきでないものは skipped か success。
//
// required でない検査と外した検査は表に載せるが、合否に数えない。合否に数える検査が無ければ ErrNoChecks にする。
func judgePR(d checksdecl.Decl, removed, should, run []string, needs map[string]need) ([]row, error) {
	if err := sameSet(append([]string{changesJob}, callerJobs(d.Names())...), callerJobs(removed), needs); err != nil {
		return nil, err
	}
	rows := []row{changesRow(needs[changesJob], run)}
	failed := 0
	if !rows[0].OK {
		failed++
	}
	counted := 0
	for _, c := range d.Checks {
		r := row{Name: c.Name, Required: c.IsRequired(), Should: slices.Contains(should, c.Name), Result: needs[callerJob(c.Name)].Result}
		switch {
		case r.Should:
			r.OK = r.Result == "success"
		default:
			r.OK = r.Result == "skipped" || r.Result == "success"
		}
		if !r.Required {
			rows = append(rows, r)
			continue
		}
		counted++
		if !r.OK {
			failed++
		}
		rows = append(rows, r)
	}
	for _, name := range removed {
		result := removedResult
		if n, ok := needs[callerJob(name)]; ok {
			result += "（" + n.Result + "）"
		}
		rows = append(rows, row{Name: name, Result: result, OK: true})
	}
	if counted == 0 {
		return rows, xerrors.Wrap(checksdecl.ErrNoChecks, "合否に数える検査がありません")
	}
	if failed > 0 {
		return rows, xerrors.Wrapf(errFailed, "%d 件", failed)
	}
	return rows, nil
}

const removedResult = "宣言から外した"

func treeChecks(d checksdecl.Decl) []string { return d.TreeChecks() }

// judgeLine は、線の検証の判定。needs の集合が treeChecks と一致し、すべて success のときだけ合格する。
func judgeLine(d checksdecl.Decl, needs map[string]need) ([]row, error) {
	want := treeChecks(d)
	if len(want) == 0 {
		return nil, xerrors.Wrap(checksdecl.ErrNoChecks, "scope が tree の required の検査がありません")
	}
	if err := sameSet(callerJobs(want), nil, needs); err != nil {
		return nil, err
	}
	var rows []row
	failed := 0
	for _, name := range want {
		r := row{Name: name, Required: true, Should: true, Result: needs[callerJob(name)].Result}
		r.OK = r.Result == "success"
		if !r.OK {
			failed++
		}
		rows = append(rows, r)
	}
	if failed > 0 {
		return rows, xerrors.Wrapf(errFailed, "%d 件", failed)
	}
	return rows, nil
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
		r.OK = r.Result == "success"
		if !r.OK {
			failed++
		}
		rows = append(rows, r)
	}
	if failed > 0 {
		return rows, xerrors.Wrapf(errFailed, "%d 件", failed)
	}
	return rows, nil
}
