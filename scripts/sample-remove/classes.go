package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/markers"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// 区分は、派生リポジトリが別々に決めることの単位。サンプル（classSample）はどの派生リポジトリも取り除き、
// 費用の掛かる道具（classLicensed）は private で使う派生リポジトリだけが取り除く。取り除く道具そのもの
// （classRemover）は、ほかの区分がすべて取り除かれたときに一緒に消える。
const (
	classSample   = "sample"
	classLicensed = "licensed"
	classRemover  = "remover"
)

var (
	errUnknownClass = xerrors.New("❌ --class は sample か licensed です")
	errUnknownOnly  = xerrors.New("❌ --only の名前が licensed の区分の domain にありません")
)

// applyArgs は、apply の引数を解釈したもの。
type applyArgs struct {
	class  string
	only   []string
	dryRun bool
}

// parseApplyArgs は、apply に続く引数を解釈します。--only は licensed の区分の domain の名前をカンマで並べたもので、
// --class=sample とは併せられない。
func parseApplyArgs(args []string, ds []domain) (applyArgs, error) {
	var a applyArgs
	for _, arg := range args {
		switch {
		case arg == "--dry-run":
			a.dryRun = true
		case strings.HasPrefix(arg, "--class="):
			a.class = strings.TrimPrefix(arg, "--class=")
			if a.class != classSample && a.class != classLicensed {
				return applyArgs{}, xerrors.Wrap(errUnknownClass, a.class)
			}
		case strings.HasPrefix(arg, "--only="):
			only, err := parseOnly(strings.TrimPrefix(arg, "--only="))
			if err != nil {
				return applyArgs{}, err
			}
			a.only = append(a.only, only...)
		default:
			return applyArgs{}, errUsage
		}
	}
	if err := checkOnly(a, ds); err != nil {
		return applyArgs{}, err
	}
	return a, nil
}

// parseOnly は、--only の値をカンマで分けた名前を返します。空の名前を捨てると、ONLY=, が何も絞らない（licensed を
// すべて取り除く）指定になるので、空の名前は errUnknownOnly にする。
func parseOnly(v string) ([]string, error) {
	var out []string
	for _, n := range strings.Split(v, ",") {
		if n = strings.TrimSpace(n); n == "" {
			return nil, xerrors.Wrap(errUnknownOnly, "空の名前があります")
		}
		out = append(out, n)
	}
	return out, nil
}

// checkOnly は、--only の名前がどれも licensed の domain で、--class=sample と併せていないことを確かめます。
func checkOnly(a applyArgs, ds []domain) error {
	if len(a.only) > 0 && a.class == classSample {
		return xerrors.Wrap(errUnknownOnly, "--class=sample と --only は併せられません")
	}
	for _, n := range a.only {
		if !slices.ContainsFunc(ds, func(d domain) bool { return d.name == n && d.class == classLicensed }) {
			return xerrors.Wrap(errUnknownOnly, n)
		}
	}
	return nil
}

// classOf は、domain の区分を返します。区分を書かない domain はサンプルである。
func (d domain) classOf() string {
	if d.class == "" {
		return classSample
	}
	return d.class
}

// namespace は、domain の印の名前空間を返します。licensed の区分は domain ごとに名前空間を持ち、--only で選べる。
// サンプルは1つの名前空間を分け合い、まとめて取り除く。
func (d domain) namespace() string {
	if d.classOf() == classLicensed {
		return d.name
	}
	return d.classOf()
}

// namespaces は、ds の印の名前空間を、重ねずに ds の順で返します。
func namespaces(ds []domain) []string {
	var out []string
	for _, d := range ds {
		if ns := d.namespace(); !slices.Contains(out, ns) {
			out = append(out, ns)
		}
	}
	return out
}

// markerCounts は、files のうち skip の外にある印の数を、名前空間ごとに返します。消すパスの中は解釈しない（build と同じ）。
func markerCounts(root string, nss, files, skip []string) (map[string]int, error) {
	counts := map[string]int{}
	for _, f := range files {
		if under(f, skip) {
			continue
		}
		b, err := os.ReadFile(filepath.Clean(filepath.Join(root, f)))
		if err != nil {
			return nil, readErr(f, err)
		}
		for _, ns := range nss {
			n, err := markers.New(ns).Count(string(b))
			if err != nil {
				return nil, xerrors.Join(errBadMarker, xerrors.Wrap(err, f))
			}
			counts[ns] += n
		}
	}
	return counts, nil
}

// present は、まだ取り除かれていない domain を ds の順で返します。消すパスのどれかが在るか、名前空間の印が在れば
// 残っている。取り除く道具の domain は、動いている以上いつも残っている。
func present(root string, ds []domain, files []string) ([]domain, error) {
	skip := make([]string, 0, len(ds))
	for _, d := range ds {
		skip = append(skip, withTranslations(d.paths)...)
	}
	counts, err := markerCounts(root, namespaces(ds), files, skip)
	if err != nil {
		return nil, err
	}
	var out []domain
	for _, d := range ds {
		has, err := anyPath(root, d.paths)
		if err != nil {
			return nil, err
		}
		if d.classOf() == classRemover || counts[d.namespace()] > 0 || has {
			out = append(out, d)
		}
	}
	return out, nil
}

// anyPath は、paths のどれかがパスそのものとして在るかを返します。リンク先をたどらない —— 先の無いリンクも、残った
// パスである。在るか無いか以外の失敗は返す。
func anyPath(root string, paths []string) (bool, error) {
	for _, p := range paths {
		_, err := os.Lstat(filepath.Join(root, p))
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return false, readErr(p, err)
		}
	}
	return false, nil
}

// nsWithout は、nss から drop の名前空間を除いたものを返します。
func nsWithout(nss, drop []string) []string {
	var out []string
	for _, ns := range nss {
		if !slices.Contains(drop, ns) {
			out = append(out, ns)
		}
	}
	return out
}

// selection は、残っている domain から、区分と --only で選んだものを返します。選んだ後に区分の domain が1つも
// 残らなければ、取り除く道具の domain も加える。何も選ばれなければ空を返す（取り除き済み）。
func selection(rest []domain, a applyArgs) []domain {
	var sel, left []domain
	for _, d := range rest {
		switch {
		case d.classOf() == classRemover:
		case a.picks(d):
			sel = append(sel, d)
		default:
			left = append(left, d)
		}
	}
	if len(sel) == 0 {
		return nil
	}
	if len(left) == 0 {
		sel = append(sel, groupByClass(rest)[classRemover]...)
	}
	return sel
}

// picks は、domain d が区分と --only の指定に当たるかを返します。指定の無い側は、すべてに当たる。
func (a applyArgs) picks(d domain) bool {
	return (a.class == "" || d.classOf() == a.class) && (len(a.only) == 0 || slices.Contains(a.only, d.name))
}

// groupByClass は、ds を区分ごとに、ds の順のまま分けます。
func groupByClass(ds []domain) map[string][]domain {
	out := map[string][]domain{}
	for _, d := range ds {
		out[d.classOf()] = append(out[d.classOf()], d)
	}
	return out
}

// scenario は、check が取り除いた後の木を照らす1つの選び方。terms は名前の残りを照らす domain、removed は
// その木を作るために取り除く domain（terms に取り除く道具を加えたもの）。
type scenario struct {
	label   string
	terms   []domain
	removed []domain
}

// scenarios は、残っている domain から、check が照らす取り除き方を返します。全部を取り除く木のほか、区分が2つ
// 残っていれば区分ごとの木、licensed の domain が2つ以上残っていれば domain ごとの木も照らす。区分ごとと
// domain ごとの木では取り除く道具は残るが、その印の間とパスは最後に消えるので、取り除いたものとして照らす。
func scenarios(rest []domain) []scenario {
	byClass := groupByClass(rest)
	with := func(ds []domain) []domain { return append(slices.Clone(ds), byClass[classRemover]...) }
	out := []scenario{{label: "全部", terms: rest, removed: rest}}
	if len(byClass[classSample]) > 0 && len(byClass[classLicensed]) > 0 {
		for _, c := range []string{classSample, classLicensed} {
			out = append(out, scenario{label: c + " だけ", terms: byClass[c], removed: with(byClass[c])})
		}
	}
	if licensed := byClass[classLicensed]; len(licensed) > 1 {
		for _, d := range licensed {
			out = append(out, scenario{label: d.name + " だけ", terms: []domain{d}, removed: with([]domain{d})})
		}
	}
	return out
}
