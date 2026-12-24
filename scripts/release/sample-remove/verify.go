package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"scripts/lib/atomicwrite"
	"scripts/lib/checkcallers"
	"scripts/lib/checksdecl"
	"scripts/lib/releasecheckdecl"
	"scripts/lib/removedtree"
	"scripts/lib/xerrors"
)

// leftover は、domain.leftovers の1件です。
type leftover struct {
	// glob は、checksdecl.MatchGlob の形のパス。
	glob   string
	reason string
}

var (
	errLeftover = xerrors.New("❌ 取り除いた後の木に、取り除いたものの名前が残ります")
	// errNoLeftoverTargets: 何も照らさない照合は、残りが無いことと区別できない。
	errNoLeftoverTargets = xerrors.New("❌ 取り除いた後の木で、照らすファイルか取り除いたものの名前が0件です")
	errStaleLeftover     = xerrors.New("❌ 取り除いた後の木の残りの許しが、どの残りにも当たりません")
	errDerivedPaths      = xerrors.New("❌ 取り除いた後の木の線の検証の検査の paths が、manifest と印から導いたものと違います（make sample-remove-paths-apply で書き直します）")
)

// leftoverTerms は、取り除いたものの名前です。manifest の領域の名前と、消すパスと、外す検査の名前。
func leftoverTerms(ds []domain) []string {
	var terms []string
	for _, d := range ds {
		for _, t := range append(append([]string{d.name}, d.paths...), d.checks...) {
			if !slices.Contains(terms, t) {
				terms = append(terms, t)
			}
		}
	}
	return terms
}

// afterContent は、取り除いた後の木での f の中身を返します。印を持つファイルは p の書き換えの後の中身、ほかは今の中身。
func afterContent(root, f string, p plan) (string, error) {
	if c, ok := p.writes[f]; ok {
		return c, nil
	}
	b, err := os.ReadFile(filepath.Clean(filepath.Join(root, f)))
	if err != nil {
		return "", readErr(f, err)
	}
	return string(b), nil
}

// checkLeftovers は、取り除いた後の木（消すパスを除いた files の、p の書き換えの後の中身）に、取り除いたものの名前が
// 大文字小文字を問わずに残らないことを確かめます。manifest の領域の [domain.leftovers] に当たるファイルは許し、当たりの
// 無い許しは誤りにする —— 消えた残りの許しが、後で足された残りを黙って通す。取り除いた後に作り直す生成物は、作り直す前の
// 中身で照らす（作り直しは宣言から決まるので、許しで扱う）。
func checkLeftovers(root string, ds []domain, files []string, p plan) error {
	if len(leftoverTerms(ds)) == 0 {
		return xerrors.Wrap(errNoLeftoverTargets, "取り除いたものの名前")
	}
	// 許しは、それを持つ domain の名前だけを許す。別の domain の名前の当たりで使ったことにすると、消えた残りの許しが残る。
	var allows []ownedLeftover
	for i, d := range ds {
		for _, l := range d.leftovers {
			allows = append(allows, ownedLeftover{leftover: l, owner: i})
		}
	}
	var found []string
	scanned := 0
	for _, f := range files {
		if under(f, p.deletes) {
			continue
		}
		scanned++
		content, err := afterContent(root, f, p)
		if err != nil {
			return err
		}
		content, err = withoutCallerRegions(f, content)
		if err != nil {
			return err
		}
		if unallowed := unallowedHits(f, content, ds, allows); len(unallowed) > 0 {
			found = append(found, f+"（"+strings.Join(slices.Compact(unallowed), "・")+"）")
		}
	}
	if scanned == 0 {
		return xerrors.Wrap(errNoLeftoverTargets, "照らすファイル")
	}
	if len(found) > 0 {
		return xerrors.Wrap(errLeftover, strings.Join(found, "、"))
	}
	ls := make([]leftover, 0, len(allows))
	used := make([]bool, 0, len(allows))
	for _, a := range allows {
		ls = append(ls, a.leftover)
		used = append(used, a.used)
	}
	if stale := staleAllows(ls, used); len(stale) > 0 {
		return xerrors.Wrap(errStaleLeftover, strings.Join(stale, "、"))
	}
	return nil
}

// ownedLeftover は、許しと、それを持つ domain の ds での添字と、どれかのファイルに当たったか。
type ownedLeftover struct {
	leftover
	owner int
	used  bool
}

// unallowedHits は、ファイル f の中身 content に残る ds の名前のうち、その名前の domain の許しが f に当たらないものを
// 返します。当たった許しの used を立てる。
func unallowedHits(f, content string, ds []domain, allows []ownedLeftover) []string {
	var out []string
	for di, d := range ds {
		hits := termHits(content, leftoverTerms([]domain{d}))
		if len(hits) == 0 {
			continue
		}
		allowed := false
		for i := range allows {
			if a := &allows[i]; a.owner == di && checksdecl.MatchGlob(a.glob, canonicalDoc(f)) {
				a.used, allowed = true, true
			}
		}
		if !allowed {
			out = append(out, hits...)
		}
	}
	return out
}

// withoutCallerRegions は、f が check-callers の書き換える workflow なら、その印の間を空にした content を返します。印の間は
// 取り除いた後に make check-callers-apply が、取り除いた後の検査の宣言から作り直す。印の外は照らす。
func withoutCallerRegions(f, content string) (string, error) {
	for _, t := range checkcallers.Targets() {
		if f != ".github/workflows/"+t.File {
			continue
		}
		out, err := t.Replace([]byte(content), checkcallers.Regions{})
		if err != nil {
			return "", xerrors.Join(errRead, xerrors.Wrap(err, f))
		}
		return string(out), nil
	}
	return content, nil
}

func normalizeTerm(s string) string { return strings.ReplaceAll(strings.ToLower(s), "_", "-") }

func staleAllows(allows []leftover, used []bool) []string {
	var stale []string
	for i, u := range used {
		if !u {
			stale = append(stale, allows[i].glob)
		}
	}
	return stale
}

// termHits は、content が大文字小文字とハイフン・アンダースコアの違いを問わずに含む terms を、terms の順で返します。
// 名前は、パスや検査ではハイフンで、Terraform の型や識別子ではアンダースコアで区切られる。
func termHits(content string, terms []string) []string {
	norm := normalizeTerm(content)
	var hits []string
	for _, t := range terms {
		if strings.Contains(norm, normalizeTerm(t)) {
			hits = append(hits, t)
		}
	}
	return hits
}

// derivedPaths は、取り除いた後の木で線の検証の検査を走らせる検査（[removedtree.Check]）の paths を返します。規則は
// [treeCoverage] と同じで、呼ぶ検査（[removedtree.Checks]）のどれかが常に走る（paths が空）なら空を返す —— 取り除いた後の
// 木の結果は、元の検査を走らせる変更のどれでも変わりうる。そうでなければ、呼ぶ検査の paths、自身の workflow、消すパス
// （ディレクトリは配下の全部）、印を持つファイル、取り除き方と検査の集合を決める [treeExtras] と宣言のファイルを、字の順に
// 重ねずに返す。
func derivedPaths(root string, p plan, decl checksdecl.Decl) ([]string, error) {
	// select で選ぶ検査は paths を持たない（gate は取り除きに関わるかで選ぶ）。
	if i := slices.IndexFunc(decl.Checks, func(c checksdecl.Check) bool { return c.Name == removedtree.Check }); i >= 0 && decl.Checks[i].Select != "" {
		return []string{}, nil
	}
	checks, err := removedtree.Checks(decl)
	if err != nil {
		return nil, err
	}
	out := []string{".github/workflows/" + removedtree.Workflow}
	for _, c := range checks {
		if len(c.Paths) == 0 {
			return []string{}, nil
		}
		out = append(out, c.Paths...)
	}
	for _, d := range p.deletes {
		info, err := os.Lstat(filepath.Join(root, d))
		if err != nil {
			return nil, xerrors.Wrapf(errMissingPath, "%s", d)
		}
		if info.IsDir() {
			d += "/**"
		}
		out = append(out, d)
	}
	out = append(out, p.markedFiles...)
	out = append(out, treeExtras...)
	out = append(out, checksdecl.File, pinFile, releasecheckdecl.File)
	slices.Sort(out)
	return slices.Compact(out), nil
}

// checkDerivedPaths は、宣言の [removedtree.Check] の paths が [derivedPaths] とちょうど同じであることを確かめます。
func checkDerivedPaths(root string, p plan) error {
	decl, err := readChecksDecl(root)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(decl.Checks, func(c checksdecl.Check) bool { return c.Name == removedtree.Check })
	if i < 0 {
		return xerrors.Wrap(errMissingCheck, removedtree.Check)
	}
	want, err := derivedPaths(root, p, decl)
	if err != nil {
		return err
	}
	got := decl.Checks[i].Paths
	var missing, extra []string
	for _, w := range want {
		if !slices.Contains(got, w) {
			missing = append(missing, w)
		}
	}
	for _, g := range got {
		if !slices.Contains(want, g) {
			extra = append(extra, g)
		}
	}
	switch {
	case len(missing) > 0 || len(extra) > 0:
		return xerrors.Wrapf(errDerivedPaths, "足りない: %s / 余分: %s", orNone(missing), orNone(extra))
	case !slices.Equal(got, want):
		return xerrors.Wrap(errDerivedPaths, "並びが字の順ではありません")
	}
	return nil
}

func orNone(xs []string) string {
	if len(xs) == 0 {
		return "なし"
	}
	return strings.Join(xs, "・")
}

func readChecksDecl(root string) (checksdecl.Decl, error) {
	b, err := os.ReadFile(filepath.Clean(filepath.Join(root, checksdecl.File)))
	if err != nil {
		return checksdecl.Decl{}, readErr(checksdecl.File, err)
	}
	decl, err := checksdecl.Parse(b)
	if err != nil {
		return checksdecl.Decl{}, xerrors.Join(errRead, xerrors.Wrap(err, checksdecl.File))
	}
	return decl, nil
}

// writeDerivedPaths は、宣言の [removedtree.Check] の paths を [derivedPaths] に書き直します。ほかの字面は変えない。
func writeDerivedPaths(root string, p plan) error {
	path := filepath.Join(root, checksdecl.File)
	raw, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return readErr(checksdecl.File, err)
	}
	decl, err := checksdecl.Parse(raw)
	if err != nil {
		return xerrors.Join(errRead, xerrors.Wrap(err, checksdecl.File))
	}
	if !slices.ContainsFunc(decl.Checks, func(c checksdecl.Check) bool { return c.Name == removedtree.Check }) {
		return xerrors.Wrap(errMissingCheck, removedtree.Check)
	}
	want, err := derivedPaths(root, p, decl)
	if err != nil {
		return err
	}
	out, err := replacePaths(raw, removedtree.Check, want)
	if err != nil {
		return err
	}
	if _, err := checksdecl.Parse(out); err != nil {
		return xerrors.Join(errRead, xerrors.Wrap(err, checksdecl.File))
	}
	if err := atomicwrite.Apply(map[string]string{path: string(out)}, 0o644); err != nil {
		return xerrors.Wrap(err, "❌ 書き換えに失敗しました")
	}
	return nil
}

// replacePaths は、宣言 raw の検査 name の "paths" の値を、paths を1行1つで並べた配列に替えます。
func replacePaths(raw []byte, name string, paths []string) ([]byte, error) {
	elems, err := checkElems(raw)
	if err != nil {
		return nil, err
	}
	for _, e := range elems {
		var c struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(e.raw, &c); err != nil {
			return nil, xerrors.Wrap(checksdecl.ErrDecl, err.Error())
		}
		if c.Name != name {
			continue
		}
		off, pv, err := pathsAt(e.raw)
		if err != nil {
			return nil, err
		}
		if pv == nil {
			return nil, xerrors.Wrapf(checksdecl.ErrDecl, "検査 %s が paths を持ちません", name)
		}
		at := e.at + off
		return slices.Concat(raw[:at], []byte(formatPaths(paths)), raw[at+len(pv):]), nil
	}
	return nil, xerrors.Wrap(errMissingCheck, name)
}

// pathsAt は、検査の項 obj の "paths" の値の、obj の中での位置と元の字面を返します。キーが無ければ値は nil。位置は
// キーの後に読んだ値から決める —— 同じ字面の値がほかのキーに在っても取り違えない。"paths" が2つあれば ErrDecl にする
// —— 読み手は最後の値を採るので、最初の値を書き換えても効かない。
func pathsAt(obj json.RawMessage) (int, json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(obj))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return 0, nil, xerrors.Wrap(checksdecl.ErrDecl, "検査の項が object ではありません")
	}
	var (
		at    int
		found json.RawMessage
	)
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return 0, nil, xerrors.Wrap(checksdecl.ErrDecl, err.Error())
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return 0, nil, xerrors.Wrap(checksdecl.ErrDecl, err.Error())
		}
		if t != "paths" {
			continue
		}
		if found != nil {
			return 0, nil, xerrors.Wrap(checksdecl.ErrDecl, "検査の項が paths を2つ持ちます")
		}
		at, found = int(dec.InputOffset())-len(v), v
	}
	return at, found, nil
}

// checkElem は、宣言の checks の1つの項の元の字面と、raw の中での位置。
type checkElem struct {
	at  int
	raw json.RawMessage
}

// checkElems は、宣言 raw の checks の項を、元の字面と位置とともに書かれた順で返します。
func checkElems(raw []byte) ([]checkElem, error) {
	fields, err := topLevelFields(raw)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(fields, func(f rawField) bool { return f.key == "checks" })
	if i < 0 {
		return nil, xerrors.Wrap(checksdecl.ErrDecl, "checks がありません")
	}
	checks := fields[i].value
	var raws []json.RawMessage
	if err := json.Unmarshal(checks, &raws); err != nil {
		return nil, xerrors.Wrap(checksdecl.ErrDecl, err.Error())
	}
	off := bytes.Index(raw, checks)
	out := make([]checkElem, 0, len(raws))
	for _, e := range raws {
		at := bytes.Index(raw[off:], e)
		if at < 0 {
			return nil, xerrors.Wrap(checksdecl.ErrDecl, "検査の項の位置を決められません")
		}
		out = append(out, checkElem{at: off + at, raw: e})
		off += at + len(e)
	}
	return out, nil
}

// formatPaths は、paths を宣言の字下げ（要素は8つ）で1行1つの配列に書きます。空なら []。
func formatPaths(paths []string) string {
	if len(paths) == 0 {
		return "[]"
	}
	lines := make([]string, len(paths))
	for i, p := range paths {
		lines[i] = "        " + quote(p)
	}
	return "[\n" + strings.Join(lines, ",\n") + "\n      ]"
}

// canonicalDoc は、日本語の訳（`X.ja.md`。ADR-0701 決定7）を正本のパス `X.md` に読み替えます。訳は正本と同じ名前を
// 持つので、正本への許しを訳にも当てる。訳でなければそのまま返す。
func canonicalDoc(f string) string {
	if base, ok := strings.CutSuffix(f, translationSuffix); ok {
		return base + ".md"
	}
	return f
}
