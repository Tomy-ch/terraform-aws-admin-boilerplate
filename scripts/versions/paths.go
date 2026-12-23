package main

import (
	"os"
	"path"
	"path/filepath"
	"slices"

	"terraform-aws-boilerplate/scripts/lib/checksdecl"
	"terraform-aws-boilerplate/scripts/lib/misetoml"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// pathsCheck は、check を走らせる検査の、検査の宣言（checks.json）での名前です。paths が覆うべき理由は checksdecl.CheckCoverage。
const pathsCheck = "versions-check"

// pathsTools は、pathsCheck の workflow が走らせる Go の道具です。workflow は versions-check（check・lock-check・
// agent-check）と並べて、mise-npm-disabled-check・node-tools-lock-check（node-tools）、pin-mise-check（pin-mise）、
// pin-pnpm-check（pin-pnpm）、py-lock-check（python-tools）と、道具のイメージの build（node-tools-image-check・
// python-tools-image-check）を走らせる。
var pathsTools = []string{"versions", "pin-mise", "pin-pnpm", "node-tools", "python-tools"}

// dockerIgnore は、イメージの build が context（リポジトリの直下）から読む除外の宣言です。在るときだけ入力にする。
const dockerIgnore = ".dockerignore"

// pathsInputs は、リポジトリ root で pathsCheck の workflow が読む入力を返します。check の rule の写し先と宣言、
// lock-check の mise.lock と MISE_LOCKED を確かめる先、agent-check の agentScanRoots、node-tools と python-tools の
// 宣言のディレクトリ、イメージの build の Dockerfile のディレクトリ、在る mise の設定と dockerIgnore、pathsTools の
// 道具を返す。在るかを確かめられなければエラーにする —— 読む入力を決められないまま覆いを確かめない。
func pathsInputs(root string) ([]checksdecl.Input, error) {
	return pathsInputsWith(root, rules(declared{}))
}

// pathsInputsWith は、写しの規則 rs で [pathsInputs] を組みます。
func pathsInputsWith(root string, rs []rule) ([]checksdecl.Input, error) {
	files := []string{miseFile, misetoml.LockFile, pyToolsReqs, layerDeclFile, nodeToolsPkg, pnpmWorkspace,
		setupMiseAction, toolsDockerfile, hostToolsMake}
	files = append(files, ruleFiles(rs)...)
	files = append(files, path.Dir(nodeToolsPkg)+"/", path.Dir(pyToolsReqs)+"/", path.Dir(path.Dir(toolsDockerfile))+"/")
	for _, r := range agentScanRoots {
		_, dir, err := statPath(root, r)
		if err != nil {
			return nil, err
		}
		if dir {
			r += "/"
		}
		files = append(files, r)
	}
	for _, f := range append(slices.Clone(misetoml.LocalConfigFiles), dockerIgnore) {
		exists, dir, err := statPath(root, f)
		if err != nil {
			return nil, err
		}
		if exists && !dir {
			files = append(files, f)
		}
	}
	for _, d := range misetoml.LocalConfDirs {
		_, dir, err := statPath(root, d)
		if err != nil {
			return nil, err
		}
		if dir {
			files = append(files, d+"/")
		}
	}
	out := checksdecl.PathInputs(files...)
	for _, tool := range pathsTools {
		out = append(out, checksdecl.GoToolInputs(tool)...)
	}
	return out, nil
}

// ruleFiles は、写しの規則 rs の写し先を返します。規則に写し先を足せば、入力にも足される。
func ruleFiles(rs []rule) []string {
	out := make([]string, 0, len(rs))
	for _, r := range rs {
		out = append(out, r.file)
	}
	return out
}

// statPath は、root からの相対パス p が在るかと、ディレクトリかを返します。無いことは失敗にせず、それ以外の失敗は
// checksdecl.ErrCoverage にする。
func statPath(root, p string) (exists, dir bool, err error) {
	info, err := os.Stat(filepath.Join(root, filepath.FromSlash(p)))
	switch {
	case err == nil:
		return true, info.IsDir(), nil
	case xerrors.Is(err, os.ErrNotExist):
		return false, false, nil
	default:
		return false, false, xerrors.Wrapf(checksdecl.ErrCoverage, "%s: %v", p, err)
	}
}

// checkPaths は、リポジトリ root の検査の宣言で、pathsCheck の paths が pathsInputs と workflow の入力を覆うことを
// 確かめます。覆わない入力があれば、それを名指す checksdecl.ErrCoverage を返す。
func checkPaths(root string) error {
	inputs, err := pathsInputs(root)
	if err != nil {
		return err
	}
	return checksdecl.CheckCoverage(root, pathsCheck, inputs...)
}
