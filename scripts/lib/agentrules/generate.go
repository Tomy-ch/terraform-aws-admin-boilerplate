package agentrules

import (
	"terraform-aws-boilerplate/scripts/lib/makedecl"
)

// MakeTargetsFile は、make の禁止を書く Codex の rules の生成物の path。
const MakeTargetsFile = ".codex/rules/make-targets.rules"

// Output は、宣言から生成した生成物。
type Output struct {
	// Files は、木の直下からの相対の path から中身への map。
	Files map[string]string
	// Targets は、宣言した make target の数。
	Targets int
	// Forbidden は、Codex に走らせない make target の数。
	Forbidden int
}

// Generate は、make の statement と表から、すべての生成物を作ります。誤りがあれば何も返さない。
func Generate(stmts []makedecl.Statement) (Output, error) {
	info, err := ReadMake(stmts)
	if err != nil {
		return Output{}, err
	}
	forbidden, err := ForbiddenTargets(info)
	if err != nil {
		return Output{}, err
	}
	files, err := RenderCodexFiles(ops)
	if err != nil {
		return Output{}, err
	}
	files[MakeTargetsFile] = RenderMakeTargets(forbidden, info.Prefix)

	return Output{Files: files, Targets: info.TargetCount(), Forbidden: len(forbidden)}, nil
}
