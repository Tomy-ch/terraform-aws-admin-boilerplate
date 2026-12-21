package main

import (
	"fmt"
	"path/filepath"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
	"terraform-aws-boilerplate/scripts/lib/egressgate"
	"terraform-aws-boilerplate/scripts/lib/lintreport"
)

// egressFindings は、env を持つデプロイブランチごとに、その宛先の gate の workflow（deploy-gate-<env>.yaml）の出所の検査の
// job が、egress の許可の受付（ADR-0603 決定46）を起動する形（lib/egressgate の述語）であることを検査します。
// workflow か job が無ければ違反にする。env を持つデプロイブランチが宣言に1件も無ければ、何も検査しないまま通さずに違反に
// する。読めない workflow は、ほかの検査が違反として返す。
func egressFindings(b branchdecl.Branches, workflowsDir string, byName map[string]wfDoc, failed map[string]bool) []lintreport.Finding {
	var findings []lintreport.Finding
	envs := 0
	for _, dep := range b.Deploy {
		if dep.Env == "" {
			continue
		}
		envs++
		file := egressgate.File(dep.Env)
		if failed[file] {
			continue
		}
		d, ok := byName[file]
		if !ok {
			findings = append(findings, lintreport.Finding{File: filepath.Join(workflowsDir, file), Line: 1, Message: fmt.Sprintf("egress の許可の受付（ADR-0603 決定46）: %s は env を持つデプロイブランチですが、%s がありません", dep.Branch, file)})
			continue
		}
		for _, f := range egressgate.Check(d.root, dep.Env) {
			findings = append(findings, lintreport.Finding{File: d.file, Line: f.Line, Message: "egress の許可の受付（ADR-0603 決定46）: " + f.Message})
		}
	}
	if envs == 0 {
		findings = append(findings, lintreport.Finding{File: branchdecl.File, Line: 1, Message: "egress の許可の受付（ADR-0603 決定46）: env を持つデプロイブランチが宣言に1件もありません。受付の配線を1つも検査しないまま通しません"})
	}
	return findings
}
