package main

import (
	"slices"

	"terraform-aws-boilerplate/scripts/lib/checksdecl"
)

// pathsCheck は、gate と audit を走らせる検査の、検査の宣言（checks.json）での名前です。paths が覆うべき理由は
// checksdecl.CheckCoverage。
const pathsCheck = "tool-cooldown"

// pathsInputs は、gate と audit が読む入力です。道具の宣言（declarationPaths）とバイパス lockfile と、道具そのものを返す。
var pathsInputs = slices.Concat(
	checksdecl.PathInputs(append(declarationPaths(), bypassFile)...),
	checksdecl.GoToolInputs("tool-cooldown"),
)

// checkPaths は、リポジトリ root の検査の宣言で、pathsCheck の paths が pathsInputs と workflow の入力を覆うことを
// 確かめます。覆わない入力があれば、それを名指す checksdecl.ErrCoverage を返す。
func checkPaths(root string) error {
	return checksdecl.CheckCoverage(root, pathsCheck, pathsInputs...)
}
