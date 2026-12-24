package agentrules

import (
	"terraform-aws-boilerplate/scripts/lib/branchdecl"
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

// Generate は、make の statement と recipe、保護ブランチの宣言、表から、すべての生成物（Codex の rules と hooks.json、
// Claude の settings.json）を作ります。誤りがあれば何も返さない。
//
// 書き込みの前に、fixture に依らない検査（表の形・Codex の match の例・同じ規則が違う判定に入らないこと）を通す。
func Generate(stmts []makedecl.Statement, recipes map[string][]string, branches branchdecl.Branches) (Output, error) {
	if err := Validate(ops); err != nil {
		return Output{}, err
	}
	info, err := ReadMake(stmts)
	if err != nil {
		return Output{}, err
	}
	forbidden, err := ForbiddenTargets(info)
	if err != nil {
		return Output{}, err
	}
	verdicts, err := MakeVerdicts(info, recipes, makeRules, unmaskVars)
	if err != nil {
		return Output{}, err
	}
	if err := checkRecovery(info); err != nil {
		return Output{}, err
	}
	files, err := RenderCodexFiles(ops)
	if err != nil {
		return Output{}, err
	}
	files[MakeTargetsFile] = RenderMakeTargets(forbidden, info.Prefix)
	in := ClaudeInputs{
		Ops: ops, Make: verdicts, Prefix: info.Prefix, Branches: branches,
		Rules: makeRules, Prefixes: makePrefixes, Unmask: unmaskVars, Hooks: hookTable,
	}
	settings, err := RenderClaude(in)
	if err != nil {
		return Output{}, err
	}
	files[SettingsFile] = settings
	codexHooks, err := RenderCodexHooks(in.Hooks, ContractVersion(in))
	if err != nil {
		return Output{}, err
	}
	files[CodexHooksFile] = codexHooks

	return Output{Files: files, Targets: info.TargetCount(), Forbidden: len(forbidden)}, nil
}
