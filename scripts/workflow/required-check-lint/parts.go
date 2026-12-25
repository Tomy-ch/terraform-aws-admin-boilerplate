package main

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"scripts/lib/checksdecl"
	"scripts/lib/lintreport"
)

// partRefInIf は、step の if: の中で選び（[checksdecl.SelectedRun]）の中身を名指す字面。部分の名前を1つ目の部分一致で取る。
var partRefInIf = regexp.MustCompile(`contains\(fromJSON\(` + regexp.QuoteMeta(checksdecl.SelectedRun) + `\), '([^']*)'\)`)

// partsFindings は、部分を持つ検査ごとに、その workflow の step の選びが宣言の部分と一致することを確かめます。
//
//   - 宣言の部分のそれぞれに、if: の末尾にその部分の選びの式（[checksdecl.PartSelection]）を持ち、id と run を持つ step が
//     1つ以上ある。その結果を判定が読むことは actions-cutoff-lint が見る
//   - 選びを読む if: は、宣言の部分のどれかの選びの式をそのまま持つ。選びが空のとき全部を走らせる形を崩した式、宣言に
//     無い部分、他の検査の部分を名指す式は、全部を走らせる起動でもその step を飛ばしうる
//   - 選びを読む step を持つ job が、選びの job を直に needs で待つ。待たなければ選びはいつも空で、全部が走る
//   - 選びを書く job が、決めた形である（[selectJobFindings]）
func partsFindings(in gateInput, byName map[string]wfDoc, failed map[string]bool) []lintreport.Finding {
	var findings []lintreport.Finding
	for _, c := range in.decl.Checks {
		if len(c.Parts) == 0 || failed[c.Workflow] {
			continue
		}
		d, ok := byName[c.Workflow]
		if !ok {
			findings = append(findings, lintreport.Finding{
				File: filepath.Join(in.workflowsDir, c.Workflow), Line: 1,
				Message: fmt.Sprintf("%s がありません（%s の部分を持つ検査 `%s` の workflow です）", c.Workflow, in.checksPath, c.Name),
			})
			continue
		}
		findings = append(findings, workflowPartsFindings(c, d)...)
		findings = append(findings, selectJobFindings(d, in.download)...)
	}
	return findings
}

// workflowPartsFindings は、部分を持つ検査 c の workflow d の step の選びを、c の部分と照らします。
func workflowPartsFindings(c checksdecl.Check, d wfDoc) []lintreport.Finding {
	var findings []lintreport.Finding
	add := func(line int, format string, args ...any) {
		findings = append(findings, lintreport.Finding{File: d.file, Line: line, Message: fmt.Sprintf("検査 `%s` の部分の選び: ", c.Name) + fmt.Sprintf(format, args...)})
	}
	want := map[string]string{}
	for _, p := range c.Parts {
		want[checksdecl.PartRef(c.Name, p.Name)] = checksdecl.PartSelection(c.Name, p.Name)
	}
	_, on := lookup(d.root, "on")
	_, call := lookup(on, "workflow_call")
	_, inputs := lookup(call, "inputs")
	if k, _ := lookup(inputs, "selected"); k != nil {
		add(k.Line, "入力 selected を持てません。部分は job `%s` が選び、呼び手は選びを渡しません", checksdecl.SelectJob)
	}
	seen := map[string]bool{}
	for _, j := range d.jobs {
		refs, problems := jobPartRefs(j, want)
		for _, p := range problems {
			add(p.line, "%s", p.msg)
		}
		for _, ref := range refs {
			seen[ref] = true
		}
	}
	for _, ref := range sortedKeys(want) {
		if !seen[ref] {
			add(1, "部分 `%s` を選び、id と run を持つ検査の step がありません", ref)
		}
	}
	return findings
}

// partProblem は、部分の選びの違反の行と理由の文。
type partProblem struct {
	line int
	msg  string
}

// jobPartRefs は、job j の id と run を持つ step が選ぶ部分の字面と、選びの違反を返します。want は [stepPartRef] と同じ。
// 選びを読む step があるのに選びの job を直に待たないことも、違反として返す。
func jobPartRefs(j wfJob, want map[string]string) (refs []string, problems []partProblem) {
	_, steps := lookup(j.node, "steps")
	if steps == nil || steps.Kind != yaml.SequenceNode {
		return nil, nil
	}
	reads := false
	for _, st := range steps.Content {
		ref, line, msg := stepPartRef(st, want)
		if msg != "" {
			problems = append(problems, partProblem{line: line, msg: msg})
		} else if ref != "" && runStep(st) {
			refs = append(refs, ref)
		}
		reads = reads || ref != ""
	}
	if reads && !waitsFor(j, checksdecl.SelectJob) {
		problems = append(problems, partProblem{line: j.line, msg: fmt.Sprintf("job `%s` が選びを読みますが、needs: に `%s` がありません。選びがいつも空になり、全部を走らせます", j.id, checksdecl.SelectJob)})
	}
	return refs, problems
}

// stepPartRef は、step st の if: が選びを読むなら、それが選ぶ部分の字面を返します。if: が宣言の部分（want: 字面 →
// 選びの式）の選びの式を末尾にちょうど1つ持つ形でなければ、その行と理由の文を返す。選びを読まない step は空を返す。
func stepPartRef(st *yaml.Node, want map[string]string) (ref string, line int, msg string) {
	_, v := lookup(st, "if")
	if v == nil || v.Kind != yaml.ScalarNode || !strings.Contains(v.Value, checksdecl.SelectedRun) {
		return "", 0, ""
	}
	cond := strings.TrimSpace(unwrapExpr(v.Value))
	refs := partRefInIf.FindAllStringSubmatch(cond, -1)
	if len(refs) != 1 {
		return "", v.Line, fmt.Sprintf("選びを読む if: は、部分の選びの式をちょうど1つ持ちます（%d 個）", len(refs))
	}
	ref = refs[0][1]
	sel, ok := want[ref]
	switch {
	case !ok:
		return "", v.Line, fmt.Sprintf("if: が、宣言に無い部分 `%s` を選びます（宣言の部分: %s）", ref, strings.Join(sortedKeys(want), ", "))
	case !strings.HasSuffix(cond, "&& "+sel):
		return "", v.Line, fmt.Sprintf("部分 `%s` の step の if: の末尾に、`&& %s` をそのまま置いてください（選びが空なら全部を走らせる形）", ref, sel)
	}
	return ref, v.Line, ""
}

// waitsFor は、job j の needs: が id を直に持つかを返します。
func waitsFor(j wfJob, id string) bool {
	_, needs := j.get("needs")
	if needs == nil {
		return false
	}
	ids, _ := needsOf(needs)
	return slices.Contains(ids, id)
}

// runStep は、step が id と run を持つ（判定の step が結果を読む検査の step の形）かを返します。
func runStep(st *yaml.Node) bool {
	_, id := lookup(st, "id")
	_, run := lookup(st, "run")
	return id != nil && id.Kind == yaml.ScalarNode && id.Value != "" && run != nil
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
