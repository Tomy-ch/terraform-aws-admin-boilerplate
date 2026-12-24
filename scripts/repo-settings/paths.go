package main

import (
	"slices"

	"terraform-aws-boilerplate/scripts/lib/checksdecl"
)

// pathsCheck は、check を走らせる検査の、検査の宣言（checks.json）での名前です。paths が覆うべき理由は checksdecl.CheckCoverage。
const pathsCheck = "repo-settings-check"

// pathsInputs は、check が読む入力です。readDeclarations が読む宣言と Dependabot の設定、ref の比較を探す workflow と
// action、identityEnvs が走査する env の Terraform と、道具そのものを返す。
var pathsInputs = slices.Concat(
	checksdecl.PathInputs(
		branchesFile, environmentsFile, vulnerabilityReportingFile, rulesetsDir+"/", labelsFile, checksdecl.File,
		dependabotFile, workflowsDir+"/", actionsDir+"/", envDir+"/",
	),
	checksdecl.GoToolInputs(toolName),
)

// checkPaths は、リポジトリ root の検査の宣言で、pathsCheck の paths が pathsInputs と workflow の入力を覆うことを
// 確かめます。覆わない入力があれば、それを名指す checksdecl.ErrCoverage を返す。
func checkPaths(root string) error {
	return checksdecl.CheckCoverage(root, pathsCheck, pathsInputs...)
}
