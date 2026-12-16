package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
	"terraform-aws-boilerplate/scripts/lib/lintreport"
)

// prd への昇格の受付の配線（ADR-0603 決定43）。受付は、先行を名指すデプロイブランチ（branches.json の after）の出所の検査の
// job の中で、出所の検査の後に走る。required の context は増やさない。
const orderRun = "make promotion-order-gate RUNNER_MODE=host"

// orderEnv は、受付の step の env に要る `名前: 値`。scripts/promotion-order の gate がこの名前で読む。
var orderEnv = []string{
	"GH_TOKEN: ${{ github.token }}",
	"BASE_REF: ${{ github.base_ref }}",
	"HEAD_SHA: ${{ github.event.pull_request.head.sha }}",
	"PR_NUMBER: ${{ github.event.pull_request.number }}",
}

// orderFindings は、after を持つデプロイブランチごとに、その宛先の gate の workflow（deploy-gate-<env>.yaml）の出所の検査の
// job（deploy-source-check-<env>）が受付を走らせることを検査します。workflow か job が無ければ違反にする —— 受付を
// 呼ばないまま、after の宣言だけが残る。読めない workflow は、ほかの検査が違反として返す。
func orderFindings(b branchdecl.Branches, workflowsDir string, byName map[string]wfDoc, failed map[string]bool) []lintreport.Finding {
	var findings []lintreport.Finding
	for _, dep := range b.Deploy {
		if len(dep.After) == 0 {
			continue
		}
		file := "deploy-gate-" + dep.Env + ".yaml"
		job := sourcePrefix + dep.Env
		if failed[file] {
			continue
		}
		d, ok := byName[file]
		if !ok {
			findings = append(findings, lintreport.Finding{File: filepath.Join(workflowsDir, file), Line: 1, Message: fmt.Sprintf("昇格の受付（ADR-0603 決定43）: %s は先行を名指しますが、%s がありません", dep.Branch, file)})
			continue
		}
		add := func(line int, format string, args ...any) {
			findings = append(findings, lintreport.Finding{File: d.file, Line: line, Message: "昇格の受付（ADR-0603 決定43）: " + fmt.Sprintf(format, args...)})
		}
		var j *wfJob
		for i := range d.jobs {
			if d.jobs[i].id == job {
				j = &d.jobs[i]
			}
		}
		if j == nil {
			add(1, "job `%s` がありません", job)
			continue
		}
		_, perms := j.get("permissions")
		if _, v := lookup(perms, "actions"); v == nil || v.Kind != yaml.ScalarNode || strings.TrimSpace(v.Value) != "read" {
			add(j.line, "job `%s` の permissions に `actions: read` を置いてください。受付が先行の apply の run と job を読みます", job)
		}
		orderStepFindings(*j, add)
	}
	return findings
}

// orderStepFindings は、受付の step がちょうど1つで、出所の検査の step の後に条件なしで走り、決まった env を持つことを検査します。
func orderStepFindings(j wfJob, add func(int, string, ...any)) {
	_, steps := j.get("steps")
	if steps == nil || steps.Kind != yaml.SequenceNode {
		return // steps の欠けは、出所の検査の job の検査が返す。
	}
	source, orders := -1, 0
	for i, st := range steps.Content {
		_, r := lookup(st, "run")
		if r == nil || r.Kind != yaml.ScalarNode {
			continue
		}
		switch strings.TrimSpace(r.Value) {
		case sourceRun:
			if source < 0 {
				source = i
			}
		case orderRun:
			orders++
			if source < 0 {
				add(r.Line, "`%s` の step は、`%s` の step の後に置いてください", orderRun, sourceRun)
			}
			for _, key := range []string{"if", "continue-on-error"} {
				if k, _ := lookup(st, key); k != nil {
					add(k.Line, "`%s` の step に %s: を置けません。受付を飛ばしたまま required を満たします", orderRun, key)
				}
			}
			_, env := lookup(st, "env")
			for _, kv := range orderEnv {
				name, want, _ := strings.Cut(kv, ": ")
				if _, v := lookup(env, name); v == nil || v.Kind != yaml.ScalarNode || strings.TrimSpace(v.Value) != want {
					add(r.Line, "`%s` の step の env の `%s` を `%s` にしてください", orderRun, name, want)
				}
			}
		}
	}
	if orders != 1 {
		add(j.line, "job `%s` に `%s` の step がちょうど1つ要ります（実際: %d）", j.id, orderRun, orders)
	}
}
