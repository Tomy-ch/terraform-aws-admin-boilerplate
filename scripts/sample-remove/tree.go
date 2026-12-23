package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/checksdecl"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// treeCheck は、取り除いた後の木で Terraform の検査と Security の道具を走らせる検査の、検査の宣言での名前です。
const treeCheck = "sample-remove-tree"

// treeSources は、treeCheck が取り除いた後の木で走らせる検査を、Pull Request の木で走らせる検査です。取り除いた後の木での
// 結果は同じ入力で決まるので、treeCheck の paths はこれらの paths をすべて持つ。
var treeSources = []string{"terraform-gates", "checkov", "kics", "semgrep", "trivy-config"}

// treeExtras は、treeSources の paths の外で、取り除いた後の木を変えるものです。取り除く道具とそれが import する
// パッケージ、取り除く手順の起動の定義、job の封じ込めの宣言。treeCheck の workflow 自身は宣言の workflow から足す。
var treeExtras = []string{"scripts/sample-remove/**", "scripts/lib/**", ".makefiles/**", "Makefile", ".github/egress.toml"}

var (
	// errTreePaths は、treeCheck の paths が、取り除いた後の木での結果を変える path を欠くことを表す。
	errTreePaths = xerrors.New("❌ 取り除いた後の木の検査の paths が、結果を変える path を欠いています")
	// errTreeAlways は、treeSources のどれかが常に走るのに、treeCheck が paths で絞られていることを表す。
	errTreeAlways = xerrors.New("❌ 常に走る検査を取り除いた後の木で走らせる検査が、paths で絞られています")
)

// checkTree は、root の検査の宣言を読み、treeCoverage で確かめます。
func checkTree(root string) error {
	b, err := os.ReadFile(filepath.Clean(filepath.Join(root, checksdecl.File)))
	if err != nil {
		return xerrors.Wrapf(errRead, "%s: %v", checksdecl.File, err)
	}
	decl, err := checksdecl.Parse(b)
	if err != nil {
		return xerrors.Join(errRead, xerrors.Wrap(err, checksdecl.File))
	}
	return treeCoverage(decl)
}

// treeCoverage は、検査 treeCheck の paths が、treeSources の各検査の paths と treeExtras と自身の workflow をすべて字面で
// 持つことを確かめます。gate は paths に当たる変更でだけ treeCheck を呼ぶので、欠けた path の変更で取り除いた後の木の
// 検査が走らない（ADR-0603 決定17）。paths が空の treeCheck は常に走るので確かめない。treeCheck か treeSources の検査が
// 宣言に無ければ errMissingCheck —— 確かめる相手が無いまま通さない。
func treeCoverage(decl checksdecl.Decl) error {
	byName := map[string]checksdecl.Check{}
	for _, c := range decl.Checks {
		byName[c.Name] = c
	}
	tree, ok := byName[treeCheck]
	if !ok {
		return xerrors.Wrap(errMissingCheck, treeCheck)
	}
	want := []string{".github/workflows/" + tree.Workflow}
	for _, name := range treeSources {
		c, ok := byName[name]
		if !ok {
			return xerrors.Wrap(errMissingCheck, name)
		}
		if len(c.Paths) == 0 && len(tree.Paths) > 0 {
			return xerrors.Wrapf(errTreeAlways, "%s は常に走るのに、%s は paths を持ちます", name, treeCheck)
		}
		want = append(want, c.Paths...)
	}
	if len(tree.Paths) == 0 {
		return nil
	}
	var missing []string
	for _, p := range append(want, treeExtras...) {
		if !slices.Contains(tree.Paths, p) && !slices.Contains(missing, p) {
			missing = append(missing, p)
		}
	}
	if len(missing) > 0 {
		return xerrors.Wrapf(errTreePaths, "%s の paths に %s がありません", treeCheck, strings.Join(missing, "・"))
	}
	return nil
}
