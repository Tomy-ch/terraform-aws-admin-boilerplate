package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"scripts/lib/branchdecl"
	"scripts/lib/lintreport"
)

// prd への昇格の受付の配線（ADR-0603 決定43）。受付は、先行を名指すデプロイブランチ（branches.json の after）の出所の検査の
// job の中で、出所の検査の後に走る。required の context は増やさない。
const orderRun = "make promotion-order-gate RUNNER_MODE=host"

// orderEnv は、受付の step の env に要る `名前: 値`。scripts/release/promotion-order の gate がこの名前で読む。
var orderEnv = []string{
	"GH_TOKEN: ${{ github.token }}",
	"BASE_REF: ${{ github.base_ref }}",
	"HEAD_SHA: ${{ github.event.pull_request.head.sha }}",
	"PR_NUMBER: ${{ github.event.pull_request.number }}",
}

// orderStepKeys は、受付の step に置いてよいキー。
var orderStepKeys = []string{"name", "id", "env", "run"}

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
		j := lastJob(d, job)
		if j == nil {
			add(1, "job `%s` がありません", job)
			continue
		}
		orderPermFindings(*j, add)
		orderStepFindings(*j, add)
	}
	return findings
}

// lastJob は、workflow d の id が id の job のうち最後のものを返します。無ければ nil。
func lastJob(d wfDoc, id string) *wfJob {
	var j *wfJob
	for i := range d.jobs {
		if d.jobs[i].id == id {
			j = &d.jobs[i]
		}
	}
	return j
}

// orderPermFindings は、受付の job j の permissions が `actions: read` を持つことを検査します。
func orderPermFindings(j wfJob, add func(int, string, ...any)) {
	_, perms := j.get("permissions")
	if _, v := lookup(perms, "actions"); v == nil || v.Kind != yaml.ScalarNode || strings.TrimSpace(v.Value) != "read" {
		add(j.line, "job `%s` の permissions に `actions: read` を置いてください。受付が先行の apply の run と job を読みます", j.id)
	}
}

// orderStepFindings は、受付の step がちょうど1つで、出所の検査の step の後に条件なしで走り、決まった env を持つことを検査します。
func orderStepFindings(j wfJob, add func(int, string, ...any)) {
	_, steps := j.get("steps")
	if steps == nil || steps.Kind != yaml.SequenceNode {
		add(j.line, "job `%s` に steps の一覧がありません", j.id)
		return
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
			orderRunStepFindings(st, r, source >= 0, add)
		}
	}
	if orders != 1 {
		add(j.line, "job `%s` に `%s` の step がちょうど1つ要ります（実際: %d）", j.id, orderRun, orders)
	}
}

// orderRunStepFindings は、受付の step st（r はその run）が出所の検査の step の後にあり（afterSource）、[orderStepKeys] の
// キーだけと決まった env を持つことを検査します。
func orderRunStepFindings(st, r *yaml.Node, afterSource bool, add func(int, string, ...any)) {
	if !afterSource {
		add(r.Line, "`%s` の step は、`%s` の step の後に置いてください", orderRun, sourceRun)
	}
	// if・continue-on-error は受付を飛ばすか失敗を無視し、shell・working-directory と余分な env（MAKEFLAGS など）は
	// make の振る舞いを替える。どれも、受付を走らせないまま required を満たす。
	for i := 0; i+1 < len(st.Content); i += 2 {
		if k := st.Content[i]; !slices.Contains(orderStepKeys, k.Value) {
			add(k.Line, "`%s` の step に %s: を置けません。受付を走らせないまま required を満たします", orderRun, k.Value)
		}
	}
	orderEnvFindings(st, r, add)
}

// orderEnvFindings は、受付の step st（r はその run）の env が [orderEnv] の名前と値をそれぞれ持ち、ほかの名前を持たない
// ことを検査します。
func orderEnvFindings(st, r *yaml.Node, add func(int, string, ...any)) {
	_, env := lookup(st, "env")
	want := map[string]string{}
	for _, kv := range orderEnv {
		name, value, _ := strings.Cut(kv, ": ")
		want[name] = value
		if _, v := lookup(env, name); v == nil || v.Kind != yaml.ScalarNode || strings.TrimSpace(v.Value) != value {
			add(r.Line, "`%s` の step の env の `%s` を `%s` にしてください", orderRun, name, value)
		}
	}
	if env != nil && env.Kind == yaml.MappingNode {
		for i := 0; i < len(env.Content); i += 2 {
			if k := env.Content[i]; want[k.Value] == "" {
				add(k.Line, "`%s` の step の env に `%s` を置けません。make の振る舞いを替えます", orderRun, k.Value)
			}
		}
	}
}
