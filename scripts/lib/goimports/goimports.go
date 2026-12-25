// Package goimports は、scripts の Go の package が、テストを除いて直接・間接に import する scripts の package を辿る。
// 道具が読む入力を、import から導くために使う（検査の paths、取り除きの範囲の宣言）。
package goimports

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"scripts/lib/xerrors"
)

// ErrImports は、辿った package を読めないか、Go のファイルが無いことを表す。
var ErrImports = xerrors.New("import する package を辿れません")

// Closure は、package pkgs が（テストを除いて）直接・間接に import する scripts の package の、リポジトリ直下からの
// ディレクトリを字の順に返します。pkgs 自身は含めない。辿った package に Go のファイルが無いとき、
// 読めないときは ErrImports —— 閉包が縮むと、道具の入力の変更で検査が走らない。
func Closure(root string, pkgs []string) ([]string, error) {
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
		return nil, xerrors.Wrapf(ErrImports, "%s: %v", pkg, err)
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
			return nil, xerrors.Wrapf(ErrImports, "%s/%s: %v", pkg, name, err)
		}
		for _, s := range f.Imports {
			p, err := strconv.Unquote(s.Path.Value)
			if err != nil {
				return nil, xerrors.Wrapf(ErrImports, "%s/%s: %v", pkg, name, err)
			}
			out = append(out, p)
		}
	}
	if files == 0 {
		return nil, xerrors.Wrapf(ErrImports, "%s に Go のファイルがありません", pkg)
	}
	return out, nil
}
