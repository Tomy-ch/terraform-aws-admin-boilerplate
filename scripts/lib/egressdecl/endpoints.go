package egressdecl

import (
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"

	"scripts/lib/xerrors"
)

var (
	// ErrNoTerraform は module のディレクトリに *.tf が無いエラー。
	ErrNoTerraform     = xerrors.New("Terraform の設定ファイル（*.tf）が無いディレクトリがあります")
	errTerraformSyntax = xerrors.New("Terraform の設定を解釈できません")
	errModuleSource    = xerrors.New("module の source が相対パスのリテラルではありません")
	// ErrNoTypes は root から型を 1 件も集められなかったエラー（ADR-0702 決定13）。
	ErrNoTypes = xerrors.New("root から resource / data source の型が 1 件も見つかりません")
	// ErrTypeUnmapped は root の型に当たる type が宣言に無いエラー。
	ErrTypeUnmapped = xerrors.New("SSOT の type に当たらない resource / data source の型があります")
	errSymlink      = xerrors.New("Terraform の設定に symlink があります")
	// ErrRegionUnknown は root の aws の provider が無いか、その region をリテラルとして読めないエラー。
	ErrRegionUnknown = xerrors.New("root の aws の provider の region をリテラルとして読めません")
	// ErrRegionMismatch は type を置く region の宛先が type に無いエラー。
	ErrRegionMismatch = xerrors.New("type を置く region に、その region の宛先がありません")
	// ErrBlockRegion はブロックの region 引数を region のリテラルとして読めないエラー。
	ErrBlockRegion = xerrors.New("ブロックの region 引数が region の形のリテラルではありません")
	// ErrRegionNotOne は aws の provider の region が 2 つ以上の root のエラー。resource がどの provider を
	// 使うかを読まないので、region ごとの宛先の過不足を判定できない。
	ErrRegionNotOne = xerrors.New("root の aws の provider の region が 1 つではありません")
	errBlockCount   = xerrors.New("Terraform のブロックの件数が字面と解析で一致しません")
	// ErrNoReferenceRoots は usecase の reference の root が 1 件も無いエラー。
	ErrNoReferenceRoots = xerrors.New("usecases/*/reference の root が 1 件もありません")
	// errReferenceMissing は reference の root を持たない usecase のエラー（ADR-0401 決定9）。持たない usecase は、
	// region の解決の事前の検査から黙って外れる。
	errReferenceMissing = xerrors.New("reference の root を持たない usecase があります")
)

var typeBlocks = map[string]bool{"resource": true, "data": true, "ephemeral": true, "action": true}

// blockLineRe は check の中の data を数えるため、字下げを許す。
var blockLineRe = regexp.MustCompile(`(?m)^[ \t]*(?:resource|data|ephemeral|action|module)[ \t]+"`)

// regionLabelRe は AWS の region の形。regionSuffixRe は宛先のラベルの末尾にある region で、
// `s3-us-west-2` のように `-` で続く形も拾う。
var (
	regionLabelRe  = regexp.MustCompile(`^[a-z]{2}(?:-[a-z]+)+-[0-9]+$`)
	regionSuffixRe = regexp.MustCompile(`(?:^|-)([a-z]{2}(?:-[a-z]+)+-[0-9]+)$`)
)

// globalEndpoints は、名前に region を含むが、AWS がその region に固定した global のサービスの宛先。
// provider の region に依らずこの宛先を呼ぶので、region の突き合わせから外す。
var globalEndpoints = map[string]bool{
	"organizations.us-east-1.amazonaws.com": true,
	"ce.us-east-1.amazonaws.com":            true,
	"account.us-east-1.amazonaws.com":       true,
}

// typeRegions は型ごとの、その型のブロックを置く region の集合。region 引数を持たないブロックは空文字列で
// 表し、root の aws の provider の region に置かれる。
type typeRegions map[string]map[string]bool

// typeUse は root が使う 1 つの type の宛先と、その type に当たる型のブロックを置く region の集合。
type typeUse struct {
	hosts   []string
	regions map[string]bool
}

// RootHosts は root が module を辿って使う resource / data source の型を集め、型が当たった type ごとに、その root で
// その type が呼ぶ宛先を返す。返す map の key は、root の型が当たった type のすべてである。返す宛先は、region を
// 持たない宛先、AWS が region を固定した global の宛先、type を置く region の宛先で、type を置かない region の宛先は
// 返さない（別の root が呼ぶ）。type を置く region に宛先が無ければエラー。root は repo 直下からのスラッシュ区切りの
// パスで、読み取りは repo の中に閉じる。
func (s *Decl) RootHosts(repo, root string) (map[string][]string, error) {
	types, dirs, err := collectTypes(repo, root)
	if err != nil {
		return nil, xerrors.Wrap(err, "root "+root)
	}
	uses := map[string]typeUse{}
	for _, t := range sortedKeys(types) {
		prefix, ok := s.matchType(t)
		if !ok {
			return nil, xerrors.Wrap(ErrTypeUnmapped, fmt.Sprintf("root %s: %s（%s へ type を追加してください）", root, t, File))
		}
		u, ok := uses[prefix]
		if !ok {
			u = typeUse{hosts: s.types[prefix].hosts, regions: map[string]bool{}}
			uses[prefix] = u
		}
		maps.Copy(u.regions, types[t])
	}
	hosts, err := checkRegions(repo, dirs, uses)
	if err != nil {
		return nil, xerrors.Wrap(err, "root "+root)
	}
	return hosts, nil
}

// ModuleDirs は、root が module を辿って読むディレクトリ（root 自身を含む）を、repo 直下からのスラッシュ区切りの
// パスで返す。RootHosts と同じ辿り方で、読み取りは repo の中に閉じる。
func ModuleDirs(repo, root string) ([]string, error) {
	_, dirs, err := collectTypes(repo, root)
	if err != nil {
		return nil, xerrors.Wrap(err, "root "+root)
	}
	return dirs, nil
}

// ReferenceDirs は、usecase の reference の root が module を辿って読むディレクトリを、repo 直下からのスラッシュ区切りの
// パスで重複なく返す。CheckReferenceRegions と同じ root を同じ辿り方で読む。reference の root が無ければ
// ErrNoReferenceRoots。
func ReferenceDirs(repo string) ([]string, error) {
	roots, err := filepath.Glob(filepath.Join(repo, "usecases", "*", "reference"))
	if err != nil {
		return nil, xerrors.Wrap(err, "glob reference")
	}
	if len(roots) == 0 {
		return nil, ErrNoReferenceRoots
	}
	seen := map[string]bool{}
	for _, d := range roots {
		rel := filepath.ToSlash(filepath.Join("usecases", filepath.Base(filepath.Dir(d)), "reference"))
		_, dirs, err := collectTypes(repo, rel)
		if err != nil {
			return nil, xerrors.Wrap(err, "reference "+rel)
		}
		for _, dir := range dirs {
			seen[dir] = true
		}
	}
	return sortedKeys(seen), nil
}

// CheckReferenceRegions は usecase の reference の root を辿り、どのブロックの region も読めることを確かめる。宛先は
// 求めない（ADR-0702 決定20）。
func CheckReferenceRegions(repo string) error {
	dirs, err := filepath.Glob(filepath.Join(repo, "usecases", "*", "reference"))
	if err != nil {
		return xerrors.Wrap(err, "glob reference")
	}
	if len(dirs) == 0 {
		return ErrNoReferenceRoots
	}
	usecases, err := filepath.Glob(filepath.Join(repo, "usecases", "*", "*.tf"))
	if err != nil {
		return xerrors.Wrap(err, "glob usecases")
	}
	has := map[string]bool{}
	for _, d := range dirs {
		has[filepath.Dir(d)] = true
	}
	for _, f := range usecases {
		if u := filepath.Dir(f); !has[u] {
			return xerrors.Wrap(errReferenceMissing, filepath.ToSlash(relTo(repo, u)))
		}
	}
	for _, d := range dirs {
		rel := filepath.ToSlash(filepath.Join("usecases", filepath.Base(filepath.Dir(d)), "reference"))
		if _, _, err := collectTypes(repo, rel); err != nil {
			return xerrors.Wrap(err, "reference "+rel)
		}
	}
	return nil
}

func (s *Decl) matchType(t string) (string, bool) {
	best := ""
	for _, name := range s.typeOrder {
		if (name == t || strings.HasSuffix(name, "_") && strings.HasPrefix(t, name)) && len(name) > len(best) {
			best = name
		}
	}
	return best, best != ""
}

// Covers は許可リスト allowed が宛先 h へ通すかを、bullfrog と同じく path.Match の意味で判定する。
// `*.example.com` は apex を含まず、`*` は `.` をまたいで深いサブドメインにも当たる。
func Covers(allowed []string, h string) bool {
	return slices.ContainsFunc(allowed, func(a string) bool {
		if a == h {
			return true
		}
		ok, err := path.Match(a, h)
		return err == nil && ok
	})
}

// collectTypes は root から相対パスの module を辿り、使われる resource / data source の型とそれを置く region、
// 読んだディレクトリを整列して返す。読み取りは repo の中に閉じる。型が 1 件も無い root は拒む（ADR-0702 決定13）。
func collectTypes(repo, root string) (typeRegions, []string, error) {
	r, err := os.OpenRoot(repo)
	if err != nil {
		return nil, nil, xerrors.Wrap(err, "open "+repo)
	}
	defer func() { _ = r.Close() }()
	w := newWalker(r, root)
	found, visited := typeRegions{}, map[string]bool{}
	rootMod, err := w.load(root)
	if err != nil {
		return nil, nil, err
	}
	if err := w.walk(&scope{mod: rootMod}, found, visited, map[string]bool{}); err != nil {
		return nil, nil, err
	}
	if len(found) == 0 {
		return nil, nil, ErrNoTypes
	}
	return found, sortedKeys(visited), nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// checkRegions は RootHosts の返す宛先を組み立てる。region 引数を持たないブロックは dirs の aws の provider の
// ただ 1 つの region に置かれる。provider は、その region が要る type があるときだけ読む。
func checkRegions(repo string, dirs []string, uses map[string]typeUse) (map[string][]string, error) {
	provider := &soleProvider{repo: repo, dirs: dirs}
	called := map[string][]string{}
	for _, name := range sortedKeys(uses) {
		u := uses[name]
		hosts := regionalHosts(u.hosts)
		if len(hosts) == 0 {
			called[name] = slices.Clone(u.hosts)
			continue
		}
		placed, err := placedRegions(u.regions, provider)
		if err != nil {
			return nil, err
		}
		c, err := hostsInRegions(name, u.hosts, hosts, placed)
		if err != nil {
			return nil, err
		}
		if c != nil {
			called[name] = c
		}
	}
	return called, nil
}

// soleProvider は、dirs の aws の provider のただ 1 つの region を、初めて要るときに読んで覚える。
type soleProvider struct {
	repo   string
	dirs   []string
	region string
}

// get は、dirs の aws の provider のただ 1 つの region を返します。region が 1 つでなければ ErrRegionNotOne。
func (p *soleProvider) get() (string, error) {
	if p.region != "" {
		return p.region, nil
	}
	regions, err := providerRegions(p.repo, p.dirs)
	if err != nil {
		return "", err
	}
	if len(regions) != 1 {
		return "", xerrors.Wrap(ErrRegionNotOne, strings.Join(regions, ", "))
	}
	p.region = regions[0]
	return p.region, nil
}

// regionalHosts は、hosts のうち region を持ち global でない宛先から、その region への対応を返します。
func regionalHosts(hosts []string) map[string]string {
	out := map[string]string{}
	for _, h := range hosts {
		if r := hostRegion(h); r != "" && !globalEndpoints[h] {
			out[h] = r
		}
	}
	return out
}

// placedRegions は、type を置く region の集合 regions を返します。region 引数を持たないブロック（空の region）は provider
// のただ 1 つの region に置く。
func placedRegions(regions map[string]bool, provider *soleProvider) (map[string]bool, error) {
	placed := map[string]bool{}
	for r := range regions {
		if r == "" {
			var err error
			if r, err = provider.get(); err != nil {
				return nil, err
			}
		}
		placed[r] = true
	}
	return placed, nil
}

// hostsInRegions は、type name の宛先 hosts のうち、region を持たないか global の宛先と、置く region（placed）の宛先を、
// hosts の順で返します。regional は region を持つ宛先の region。置く region の宛先が無ければ ErrRegionMismatch。
func hostsInRegions(name string, hosts []string, regional map[string]string, placed map[string]bool) ([]string, error) {
	var out []string
	declared := map[string]bool{}
	for _, h := range hosts {
		r, ok := regional[h]
		if !ok || placed[r] {
			out = append(out, h)
		}
		if ok {
			declared[r] = true
		}
	}
	for _, r := range sortedKeys(placed) {
		if !declared[r] {
			return nil, xerrors.Wrap(ErrRegionMismatch, fmt.Sprintf("%s: %s の宛先がありません（宛先の region: %s）", name, r, strings.Join(sortedKeys(declared), ", ")))
		}
	}
	return out, nil
}

func hostRegion(h string) string {
	for label := range strings.SplitSeq(h, ".") {
		if m := regionSuffixRe.FindStringSubmatch(label); m != nil {
			return m[1]
		}
	}
	return ""
}

// providerRegions は dirs の *.tf にある aws の provider の region を整列して返す。region を持たない
// provider は環境変数の region で動くので、宛先と突き合わせられず拒む。
func providerRegions(repo string, dirs []string) ([]string, error) {
	r, err := os.OpenRoot(repo)
	if err != nil {
		return nil, xerrors.Wrap(err, "open "+repo)
	}
	defer func() { _ = r.Close() }()
	found := map[string]bool{}
	for _, dir := range dirs {
		if err := dirRegions(r, dir, found); err != nil {
			return nil, err
		}
	}
	if len(found) == 0 {
		return nil, xerrors.Wrap(ErrRegionUnknown, "aws の provider がありません")
	}
	return sortedKeys(found), nil
}

// dirRegions は dir の *.tf にある aws の provider の region を found へ足す。
func dirRegions(repo *os.Root, dir string, found map[string]bool) error {
	files, err := fs.Glob(repo.FS(), path.Join(dir, "*.tf"))
	if err != nil {
		return xerrors.Wrap(err, "glob "+dir)
	}
	for _, f := range files {
		if err := fileRegions(repo, f, found); err != nil {
			return xerrors.Wrap(err, f)
		}
	}
	return nil
}

// fileRegionsIn は dir の *.tf にある aws の provider の region を整列して返す。
func fileRegionsIn(repo *os.Root, dir string) ([]string, error) {
	found := map[string]bool{}
	if err := dirRegions(repo, dir, found); err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, xerrors.Wrap(ErrRegionUnknown, dir+": aws の provider がありません")
	}
	return sortedKeys(found), nil
}

func fileRegions(repo *os.Root, file string, found map[string]bool) error {
	src, err := repo.ReadFile(file)
	if err != nil {
		return xerrors.Wrap(err, "read")
	}
	parsed, diags := hclsyntax.ParseConfig(src, file, hcl.InitialPos)
	if diags.HasErrors() {
		return xerrors.Wrap(errTerraformSyntax, diags.Error())
	}
	body, ok := parsed.Body.(*hclsyntax.Body)
	if !ok {
		return xerrors.Wrap(errTerraformSyntax, "本体を読めません")
	}
	for _, b := range body.Blocks {
		if b.Type != "provider" || len(b.Labels) != 1 || b.Labels[0] != "aws" {
			continue
		}
		line := fmt.Sprintf("%d 行目", b.TypeRange.Start.Line)
		attr, ok := b.Body.Attributes["region"]
		if !ok {
			return xerrors.Wrap(ErrRegionUnknown, line+": region がありません")
		}
		region, ok := regionLiteral(attr)
		if !ok {
			return xerrors.Wrap(ErrRegionUnknown, line+": region が region の形のリテラルではありません")
		}
		found[region] = true
	}
	return nil
}

func regionLiteral(attr *hclsyntax.Attribute) (string, bool) {
	value, diags := attr.Expr.Value(nil)
	if diags.HasErrors() || !value.IsKnown() || value.IsNull() || value.Type() != cty.String || !regionLabelRe.MatchString(value.AsString()) {
		return "", false
	}
	return value.AsString(), true
}

type parsedFile struct {
	name string
	src  []byte
	body *hclsyntax.Body
}

// walker は module のディレクトリを 1 回だけ読み、呼び出しごとに辿る。同じ module を別の引数で呼ぶと、
// for_each の集合が呼び出しごとに違いうるからである。
type walker struct {
	repo   *os.Root
	files  map[string][]parsedFile
	mods   map[string]*moduleInfo
	region regionEvaluator
}

func newWalker(repo *os.Root, root string) *walker {
	w := &walker{repo: repo, files: map[string][]parsedFile{}, mods: map[string]*moduleInfo{}}
	provider := ""
	w.region = regionEvaluator{
		load:   w.load,
		active: map[string]bool{},
		rootRegion: func() (string, error) {
			if provider != "" {
				return provider, nil
			}
			regions, err := fileRegionsIn(repo, root)
			if err != nil {
				return "", err
			}
			if len(regions) != 1 {
				return "", xerrors.Wrap(ErrRegionNotOne, strings.Join(regions, ", "))
			}
			provider = regions[0]
			return provider, nil
		},
	}
	return w
}

// load は dir の *.tf を読んで解析する。dir は repo 直下からのスラッシュ区切りのパス。*.tf.json は読まないので、
// 在れば拒む。symlink は宣言した木の外を読ませるので拒む。
func (w *walker) load(dir string) (*moduleInfo, error) {
	if m, ok := w.mods[dir]; ok {
		return m, nil
	}
	if !filepath.IsLocal(dir) {
		return nil, xerrors.Wrap(errModuleSource, dir+"（リポジトリの外を指します）")
	}
	if err := rejectSymlink(w.repo, dir); err != nil {
		return nil, xerrors.Wrap(err, dir)
	}
	jsons, err := fs.Glob(w.repo.FS(), path.Join(dir, "*.tf.json"))
	if err != nil {
		return nil, xerrors.Wrap(err, "glob "+dir)
	}
	if len(jsons) > 0 {
		return nil, xerrors.Wrap(errTerraformSyntax, jsons[0]+"（*.tf.json は読めません）")
	}
	names, err := fs.Glob(w.repo.FS(), path.Join(dir, "*.tf"))
	if err != nil {
		return nil, xerrors.Wrap(err, "glob "+dir)
	}
	if len(names) == 0 {
		return nil, xerrors.Wrap(ErrNoTerraform, dir)
	}
	var files []parsedFile
	var bodies []*hclsyntax.Body
	for _, f := range names {
		if err := rejectSymlink(w.repo, f); err != nil {
			return nil, xerrors.Wrap(err, f)
		}
		src, err := w.repo.ReadFile(f)
		if err != nil {
			return nil, xerrors.Wrap(err, f+": read")
		}
		parsed, diags := hclsyntax.ParseConfig(src, f, hcl.InitialPos)
		if diags.HasErrors() {
			return nil, xerrors.Wrap(errTerraformSyntax, f+": "+diags.Error())
		}
		body, ok := parsed.Body.(*hclsyntax.Body)
		if !ok {
			return nil, xerrors.Wrap(errTerraformSyntax, f+": 本体を読めません")
		}
		files = append(files, parsedFile{name: f, src: src, body: body})
		bodies = append(bodies, body)
	}
	m, err := readModuleInfo(dir, bodies)
	if err != nil {
		return nil, err
	}
	w.files[dir], w.mods[dir] = files, m
	return m, nil
}

// walk は sc の module の型を found へ足し、呼ぶ module へ呼び出しの文脈ごとに降りる。stack は呼び出しの循環を拒む。
func (w *walker) walk(sc *scope, found typeRegions, visited, stack map[string]bool) error {
	dir := sc.mod.dir
	if stack[dir] {
		return xerrors.Wrap(errModuleSource, dir+"（module の呼び出しが循環しています）")
	}
	stack[dir] = true
	defer delete(stack, dir)
	visited[dir] = true
	for _, f := range w.files[dir] {
		calls, err := w.scanFile(f, sc, found)
		if err != nil {
			return xerrors.Wrap(err, f.name)
		}
		for _, name := range calls {
			call := sc.mod.calls[name]
			child, err := w.load(path.Join(dir, call.source))
			if err != nil {
				return xerrors.Wrap(err, f.name)
			}
			if err := w.walk(&scope{mod: child, args: call.args, caller: sc}, found, visited, stack); err != nil {
				return err
			}
		}
	}
	return nil
}

// rejectSymlink は repo の中の name の各要素のどれかが symlink なら拒む。os.Root は途中の要素の
// symlink を repo の中に限って辿るので、最後の要素だけを見ると宣言と違う木を読む。
// 存在しない要素は後続の glob が 0 件として扱う。
func rejectSymlink(repo *os.Root, name string) error {
	cur := ""
	for _, elem := range strings.Split(name, "/") {
		cur = path.Join(cur, elem)
		info, err := repo.Lstat(cur)
		if xerrors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return xerrors.Wrap(err, "lstat")
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return xerrors.Wrap(errSymlink, cur)
		}
	}
	return nil
}

// scanFile は 1 ファイルの resource / data / ephemeral / action の型（check の中の data を含む）を found へ足し、
// module の呼び出しの名前を返す。解析で数えたブロックを字面の件数と突き合わせる。
func (w *walker) scanFile(f parsedFile, sc *scope, found typeRegions) ([]string, error) {
	var calls []string
	counted := 0
	for _, b := range f.body.Blocks {
		switch {
		case typeBlocks[b.Type]:
			if err := w.addType(b, sc, found); err != nil {
				return nil, err
			}
			counted++
		case b.Type == "check":
			for _, nested := range b.Body.Blocks {
				if nested.Type != "data" {
					continue
				}
				if err := w.addType(nested, sc, found); err != nil {
					return nil, err
				}
				counted++
			}
		case b.Type == "module":
			if len(b.Labels) != 1 || sc.mod.calls[b.Labels[0]] == nil {
				return nil, xerrors.Wrap(errModuleSource, fmt.Sprintf("%d 行目: module %q", b.TypeRange.Start.Line, strings.Join(b.Labels, ".")))
			}
			calls = append(calls, b.Labels[0])
			counted++
		}
	}
	if lines := len(blockLineRe.FindAllIndex(f.src, -1)); lines != counted {
		return nil, xerrors.Wrap(errBlockCount, fmt.Sprintf("解析 %d 件 / 字面 %d 件", counted, lines))
	}
	return calls, nil
}

// addType は型を持つブロックのラベルの先頭と、ブロックを置く region を found へ足す。region は region 引数の
// リテラルで、無ければ空文字列。`region = each.key` だけは、for_each を解いた集合の各 region とする。
func (w *walker) addType(b *hclsyntax.Block, sc *scope, found typeRegions) error {
	if len(b.Labels) != 2 {
		return xerrors.Wrap(errTerraformSyntax, fmt.Sprintf("%d 行目: %s のラベルが 2 つではありません", b.TypeRange.Start.Line, b.Type))
	}
	at := fmt.Sprintf("%d 行目: %s.%s", b.TypeRange.Start.Line, b.Labels[0], b.Labels[1])
	attr, ok, err := regionAttribute(b)
	if err != nil {
		return xerrors.Wrap(err, at)
	}
	regions := []string{""}
	switch {
	case ok && isEachKey(attr.Expr):
		if regions, err = w.region.forEachRegions(b, sc); err != nil {
			return xerrors.Wrap(err, at)
		}
	case ok:
		region, literal := regionLiteral(attr)
		if !literal {
			return xerrors.Wrap(ErrBlockRegion, at)
		}
		regions = []string{region}
	}
	if found[b.Labels[0]] == nil {
		found[b.Labels[0]] = map[string]bool{}
	}
	for _, r := range regions {
		found[b.Labels[0]][r] = true
	}
	return nil
}

// regionAttribute はブロックの region 引数を返す。action は引数を config ブロックの中に持つので、config の外の
// region、2 つ以上の config、dynamic の config は、置く region を読めない形として拒む。
func regionAttribute(b *hclsyntax.Block) (*hclsyntax.Attribute, bool, error) {
	if b.Type != "action" {
		attr, ok := b.Body.Attributes["region"]
		return attr, ok, nil
	}
	if _, ok := b.Body.Attributes["region"]; ok {
		return nil, false, xerrors.Wrap(ErrBlockRegion, "action の region が config の外にあります")
	}
	var config *hclsyntax.Block
	for _, nested := range b.Body.Blocks {
		switch {
		case nested.Type == "dynamic" && len(nested.Labels) == 1 && nested.Labels[0] == "config":
			return nil, false, xerrors.Wrap(ErrBlockRegion, "action の config が dynamic です")
		case nested.Type == "config" && config != nil:
			return nil, false, xerrors.Wrap(ErrBlockRegion, "action の config が 2 つ以上あります")
		case nested.Type == "config":
			config = nested
		}
	}
	if config == nil {
		return nil, false, nil
	}
	attr, ok := config.Body.Attributes["region"]
	return attr, ok, nil
}

// moduleSource は module の source を、`./` か `../` で始まるリテラルの文字列として読む。
// registry や VCS の module は宛先を持ち込むうえ、ここからは中の型を辿れない。
func moduleSource(body *hclsyntax.Body) (string, error) {
	attr, ok := body.Attributes["source"]
	if !ok {
		return "", xerrors.Wrap(errModuleSource, "source がありません")
	}
	value, diags := attr.Expr.Value(nil)
	if diags.HasErrors() || !value.IsKnown() || value.IsNull() || value.Type() != cty.String {
		return "", xerrors.Wrap(errModuleSource, "source がリテラルの文字列ではありません")
	}
	source := value.AsString()
	if !strings.HasPrefix(source, "./") && !strings.HasPrefix(source, "../") {
		return "", xerrors.Wrap(errModuleSource, source)
	}
	return source, nil
}

func relTo(root, p string) string {
	if r, err := filepath.Rel(root, p); err == nil {
		return r
	}
	return p
}
