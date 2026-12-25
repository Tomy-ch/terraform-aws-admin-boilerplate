package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"scripts/lib/checksdecl"
	"scripts/lib/xerrors"
)

// treeCheck は、取り除いた後の木で terraform validate・terraform test・Policy を走らせる検査の、検査の宣言での名前です。
const treeCheck = "sample-remove-tree"

// treeSources は、treeCheck が取り除いた後の木で走らせる検査を、Pull Request の木で走らせる検査です。取り除いた後の木での
// 結果は同じ入力で決まるので、treeCheck の paths はこれらの paths をすべて持つ。
var treeSources = []string{"terraform-gates"}

// treeExtras は、treeSources の paths の外で、取り除いた後の木を変えるものです。取り除く道具とそれが import する
// パッケージ、取り除く手順の起動の定義、job の封じ込めの宣言。treeCheck の workflow 自身は宣言の workflow から足す。
var treeExtras = []string{"scripts/release/sample-remove/**", "scripts/lib/**", ".makefiles/**", "Makefile", ".github/egress.toml"}

// sourceInputs は、treeSources の検査が読むファイルのうち、元の検査の paths が覆わなければならない見本です。treeCheck の
// paths は元の検査の paths の字面を写すので、元の検査が狭まれば両方が同じ入力を落とす。tf-validate-test の
// check-plan-expected（scripts/aws/bootstrap-check）は check-plan.expected と check-plan-*.expected を読む。
var sourceInputs = map[string][]string{
	"terraform-gates": {
		"docs/setup/scripts/check-plan.expected",
		"docs/setup/scripts/check-plan-identity-center.expected",
		"docs/setup/scripts/check-plan-Probe_9-z.expected",
	},
}

var (
	// errSourcePaths は、treeSources の検査の paths が sourceInputs を覆わないことを表す。
	errSourcePaths = xerrors.New("❌ 取り除いた後の木で走らせる検査の元の検査の paths が、それが読むファイルを覆いません")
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
// 検査が走らない（ADR-0603 決定17）。paths が空の treeCheck は、常に走るか、select で取り除きに関わる変更で走るので確かめない。treeCheck か treeSources の検査が
// 宣言に無ければ errMissingCheck —— 確かめる相手が無いまま通さない。元の検査の paths が sourceInputs を覆わなければ
// errSourcePaths にする。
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
		if err := sourceCoverage(name, c, tree); err != nil {
			return err
		}
		want = append(want, c.Paths...)
	}
	if len(tree.Paths) == 0 {
		return nil
	}
	if missing := missingPaths(tree.Paths, append(want, treeExtras...)); len(missing) > 0 {
		return xerrors.Wrapf(errTreePaths, "%s の paths に %s がありません", treeCheck, strings.Join(missing, "・"))
	}
	return nil
}

// sourceCoverage は、treeSources の検査 name（宣言は c）が常に走るなら treeCheck の検査 tree も常に走り、c の paths が
// name の sourceInputs をすべて覆うことを確かめます。
func sourceCoverage(name string, c, tree checksdecl.Check) error {
	if len(c.Paths) == 0 && len(tree.Paths) > 0 {
		return xerrors.Wrapf(errTreeAlways, "%s は常に走るのに、%s は paths を持ちます", name, treeCheck)
	}
	for _, f := range sourceInputs[name] {
		if len(c.Paths) > 0 && !slices.ContainsFunc(c.Paths, func(g string) bool { return checksdecl.MatchGlob(g, f) }) {
			return xerrors.Wrapf(errSourcePaths, "%s の paths が %s に当たりません", name, f)
		}
	}
	return nil
}

// missingPaths は、want のうち have に無い path を、重ねずに現れた順で返します。
func missingPaths(have, want []string) []string {
	var missing []string
	for _, p := range want {
		if !slices.Contains(have, p) && !slices.Contains(missing, p) {
			missing = append(missing, p)
		}
	}
	return missing
}
