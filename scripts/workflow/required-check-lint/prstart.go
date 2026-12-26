package main

import (
	"fmt"
	"path/filepath"

	"gopkg.in/yaml.v3"

	"scripts/lib/branchdecl"
	"scripts/lib/checksdecl"
	"scripts/lib/checktriggers"
	"scripts/lib/lintreport"
)

// prEvents は、Pull Request で workflow を起動するイベント。
var prEvents = []string{"pull_request", "pull_request_target"}

// sharedWorkflowFindings は、1つの workflow のファイルを2つの検査が持たず、検査をまとめる workflow の名前をどの検査も
// 持たないことを検査します（ADR-0603 決定19）。gate は検査の結果を workflow のファイルの run で受け取るので、共有すると、
// 片方の結果をもう片方の結果として読む。[checktriggers.ErrShared] が表すものと同じ範囲を見る。
func sharedWorkflowFindings(decl checksdecl.Decl, checksPath string) []lintreport.Finding {
	var findings []lintreport.Finding
	owner := map[string]string{}
	for _, c := range decl.Checks {
		if c.Workflow == checktriggers.RemovalWorkflow || c.Workflow == checktriggers.PlanWorkflow {
			findings = append(findings, lintreport.Finding{
				File: checksPath, Line: 1,
				Message: fmt.Sprintf("検査 `%s` の workflow `%s` は、検査をまとめる workflow の名前です。検査は別のファイルに置きます", c.Name, c.Workflow),
			})
			continue
		}
		if first, dup := owner[c.Workflow]; dup {
			findings = append(findings, lintreport.Finding{
				File: checksPath, Line: 1,
				Message: fmt.Sprintf("検査 `%s` と `%s` が同じ workflow `%s` を持っています。1つの workflow は1つの検査だけが持ちます", first, c.Name, c.Workflow),
			})
			continue
		}
		owner[c.Workflow] = c.Name
	}
	return findings
}

// prStarters は、線への Pull Request で起動してよい workflow のファイル名の集合を返します: 起動条件を宣言から生成する
// workflow（want）と、gate の workflow。want を作れなかったときは、宣言の検査の workflow で代える。
func prStarters(decl checksdecl.Decl, want map[string]checktriggers.Regions) map[string]bool {
	out := map[string]bool{ciGateFile: true}
	for file := range want {
		out[file] = true
	}
	if want == nil {
		for _, c := range decl.Checks {
			out[c.Workflow] = true
		}
	}
	return out
}

// undeclaredStartFindings は、allowed（ファイル名の集合）に無い workflow が、gate の対象のブランチ（線）への Pull Request で
// 起動しないことを検査します（ADR-0603 決定19）。gate が待たない run は、落ちても merge を止めない。
func undeclaredStartFindings(docs []wfDoc, allowed map[string]bool, b branchdecl.Branches) []lintreport.Finding {
	var findings []lintreport.Finding
	for _, d := range docs {
		if allowed[filepath.Base(d.file)] {
			continue
		}
		for _, name := range prEvents {
			if e, ok := d.event(name); ok && !deployOnly(e.value, b) {
				findings = append(findings, lintreport.Finding{
					File: d.file, Line: e.line,
					Message: fmt.Sprintf("検査の宣言に無い workflow が、線への Pull Request で起動しえます（%s）。検査として宣言するか、branches をデプロイブランチの名前だけの一覧にします", name),
				})
			}
		}
	}
	return findings
}

// deployOnly は、イベントの値 v の branches が、デプロイブランチの名前だけの空でない一覧かを返します。pattern や読めない値は
// 線に当たらないと言えないので偽。
func deployOnly(v *yaml.Node, b branchdecl.Branches) bool {
	_, branches := lookup(v, "branches")
	if branches == nil || branches.Kind != yaml.SequenceNode || len(branches.Content) == 0 {
		return false
	}
	for _, n := range branches.Content {
		if n.Kind != yaml.ScalarNode {
			return false
		}
		if _, ok := b.DeployForBranch(n.Value); !ok {
			return false
		}
	}
	return true
}
