package main

import (
	"bytes"
	"encoding/json"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"scripts/lib/atomicwrite"
	"scripts/lib/checksdecl"
	"scripts/lib/releasecheckdecl"
	"scripts/lib/removaltouch"
	"scripts/lib/removedtree"
	"scripts/lib/xerrors"
)

// egressFile は、job の外向きの通信の宣言。取り除きは印で書き換え、取り除いた後の木の検査の job もここで通信先が決まる。
const egressFile = ".github/egress.toml"

// selectChecks は、select: removal で選ぶ検査（取り除いた後の木を検査する検査）。ほかの検査に select を付けると、取り除きと
// 関わらない入力の変更でその検査を省く。
var selectChecks = []string{"sample-remove-scan", "sample-remove-tree", removedtree.Check}

var (
	errSelectChecks = xerrors.New("❌ select: removal を持つ検査が、取り除いた後の木を検査する検査と違います")
	errScopeDrift   = xerrors.New("❌ 取り除きの範囲の宣言が、manifest から導いたものと違います（make sample-remove-paths-apply で書き直します）")
	errImports      = xerrors.New("❌ 取り除く道具が import する package を辿れません")
)

// deriveScope は、残っている domain rest と、それをすべて取り除く plan p から、取り除きの範囲の宣言を導きます（ADR-0603
// 決定17）。名前空間と名前は rest の印の名前空間と [leftoverTerms]。パスは、消すパス（ディレクトリは配下の全部）、取り除く
// 道具が import する scripts の package、取り除きが書き換える宣言（検査の宣言・pin・usecase ごとの必須の検査・jsonKeys の
// ファイル・取り除いた後の木の検査の job の外向きの通信の宣言）と、この宣言自身を、字の順に重ねずに並べる。
func deriveScope(root string, rest []domain, p plan) (removaltouch.Scope, error) {
	var paths []string
	for _, d := range p.deletes {
		info, err := os.Lstat(filepath.Join(root, d))
		if err != nil {
			return removaltouch.Scope{}, xerrors.Wrapf(errMissingPath, "%s", d)
		}
		if info.IsDir() {
			d += "/**"
		}
		paths = append(paths, d)
	}
	tools, err := toolPackages(root, rest)
	if err != nil {
		return removaltouch.Scope{}, err
	}
	deps, err := importClosure(root, tools)
	if err != nil {
		return removaltouch.Scope{}, err
	}
	for _, dep := range deps {
		paths = append(paths, dep+"/**")
	}
	paths = append(paths, checksdecl.File, pinFile, releasecheckdecl.File, removaltouch.File, egressFile)
	for _, d := range rest {
		for _, k := range d.jsonKeys {
			paths = append(paths, k.file)
		}
	}
	slices.Sort(paths)
	terms := leftoverTerms(rest)
	slices.Sort(terms)
	return removaltouch.Scope{Namespaces: namespaces(rest), Terms: slices.Compact(terms), Paths: slices.Compact(paths)}, nil
}

// toolPackages は、rest の取り除く道具の domain が消すパスのうち、テストでない Go のファイルを持つ scripts の下の
// ディレクトリ（取り除く道具の package）の import path を返します。取り除く道具が取り除き済みなら空。消すパスのディレクトリを
// 読めなければ errImports —— 起点が黙って落ちると、その import の全体が範囲から消える。
func toolPackages(root string, rest []domain) ([]string, error) {
	var out []string
	for _, d := range rest {
		if d.classOf() != classRemover {
			continue
		}
		for _, p := range d.paths {
			if !strings.HasPrefix(p, "scripts/") {
				continue
			}
			ok, err := hasGoFiles(filepath.Join(root, filepath.FromSlash(p)))
			if err != nil {
				return nil, xerrors.Wrapf(errImports, "%s: %v", p, err)
			}
			if ok {
				out = append(out, p)
			}
		}
	}
	return out, nil
}

// hasGoFiles は、path がテストでない Go のファイルを持つディレクトリかを返します。ディレクトリでないファイルは false。
func hasGoFiles(path string) (bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		return false, nil
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(entries, func(e os.DirEntry) bool {
		return !e.IsDir() && strings.HasSuffix(e.Name(), ".go") && !strings.HasSuffix(e.Name(), "_test.go")
	}), nil
}

// importClosure は、package pkgs が（テストを除いて）直接・間接に import する scripts の package の、リポジトリ直下からの
// ディレクトリを字の順に返します。pkgs 自身は含めない（消すパスとして範囲に入る）。辿った package に Go のファイルが無いとき、
// 読めないときは errImports —— 閉包が縮むと、道具の入力の変更で取り除いた後の木を検査しない。
func importClosure(root string, pkgs []string) ([]string, error) {
	seen := map[string]bool{}
	for _, p := range pkgs {
		seen[p] = true
	}
	queue := slices.Clone(pkgs)
	var out []string
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		imports, err := packageImports(root, cur)
		if err != nil {
			return nil, err
		}
		for _, imp := range imports {
			if !strings.HasPrefix(imp, "scripts/") || seen[imp] {
				continue
			}
			seen[imp] = true
			queue = append(queue, imp)
			out = append(out, imp)
		}
	}
	slices.Sort(out)
	return out, nil
}

// packageImports は、package pkg の、テストでない Go のファイルの import path を返します。
func packageImports(root, pkg string) ([]string, error) {
	dir := filepath.Join(root, filepath.FromSlash(pkg))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, xerrors.Wrapf(errImports, "%s: %v", pkg, err)
	}
	var out []string
	files := 0
	fset := token.NewFileSet()
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		files++
		f, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, parser.ImportsOnly)
		if err != nil {
			return nil, xerrors.Wrapf(errImports, "%s/%s: %v", pkg, name, err)
		}
		for _, s := range f.Imports {
			p, err := strconv.Unquote(s.Path.Value)
			if err != nil {
				return nil, xerrors.Wrapf(errImports, "%s/%s: %v", pkg, name, err)
			}
			out = append(out, p)
		}
	}
	if files == 0 {
		return nil, xerrors.Wrapf(errImports, "%s に Go のファイルがありません", pkg)
	}
	return out, nil
}

// renderScope は、宣言の字面（2つの空白で字下げした JSON と、末尾の改行）を返します。
func renderScope(s removaltouch.Scope) ([]byte, error) {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return nil, xerrors.Wrap(err, "取り除きの範囲の宣言の組み立て")
	}
	return append(b, '\n'), nil
}

// checkScope は、宣言の字面が [deriveScope] から作ったものとちょうど同じで、[removaltouch.ParseScope] で読めることと、
// 取り除く道具が残る木では select を持つ検査がちょうど [selectChecks] であること（[checkSelectChecks]）を確かめます。
func checkScope(root string, rest []domain, p plan) error {
	if slices.ContainsFunc(rest, func(d domain) bool { return d.classOf() == classRemover }) {
		decl, err := readChecksDecl(root)
		if err != nil {
			return err
		}
		if err := checkSelectChecks(decl); err != nil {
			return err
		}
	}
	want, err := deriveScope(root, rest, p)
	if err != nil {
		return err
	}
	wantRaw, err := renderScope(want)
	if err != nil {
		return err
	}
	got, err := os.ReadFile(filepath.Clean(filepath.Join(root, removaltouch.File)))
	if err != nil {
		return readErr(removaltouch.File, err)
	}
	if _, err := removaltouch.ParseScope(got); err != nil {
		return xerrors.Join(errRead, xerrors.Wrap(err, removaltouch.File))
	}
	if !bytes.Equal(got, wantRaw) {
		return xerrors.Wrap(errScopeDrift, removaltouch.File)
	}
	return nil
}

// writeScope は、[deriveScope] で導いた宣言 s を書きます。
func writeScope(root string, s removaltouch.Scope) error {
	raw, err := renderScope(s)
	if err != nil {
		return err
	}
	if _, err := removaltouch.ParseScope(raw); err != nil {
		return xerrors.Join(errRead, xerrors.Wrap(err, removaltouch.File))
	}
	if err := atomicwrite.Apply(map[string]string{filepath.Join(root, removaltouch.File): string(raw)}, 0o644); err != nil {
		return xerrors.Wrap(err, "❌ 書き換えに失敗しました")
	}
	return nil
}

// checkSelectChecks は、宣言で select を持つ検査が、ちょうど [selectChecks] であることを確かめます。
func checkSelectChecks(decl checksdecl.Decl) error {
	var got []string
	for _, c := range decl.Checks {
		if c.Select != "" {
			got = append(got, c.Name)
		}
	}
	want := slices.Clone(selectChecks)
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		return xerrors.Wrapf(errSelectChecks, "select を持つ検査: %s / 持つべき検査: %s", orNone(got), orNone(want))
	}
	return nil
}
