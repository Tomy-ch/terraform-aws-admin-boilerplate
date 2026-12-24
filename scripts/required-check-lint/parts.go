package main

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"terraform-aws-boilerplate/scripts/lib/checksdecl"
	"terraform-aws-boilerplate/scripts/lib/lintreport"
)

// partRefInIf は、step の if: の中で入力 selected の中身を名指す字面。部分の名前を1つ目の部分一致で取る。
var partRefInIf = regexp.MustCompile(`contains\(fromJSON\(inputs\.selected\), '([^']*)'\)`)

// partsFindings は、部分を持つ検査ごとに、その workflow の step の選びが宣言の部分と一致することを確かめます。
//
//   - 宣言の部分のそれぞれに、if: の末尾にその部分の選びの式（[checksdecl.PartSelection]）を持ち、id と run を持つ step が
//     1つ以上ある。その結果を判定が読むことは actions-cutoff-lint が見る
//   - 入力 selected を読む if: は、宣言の部分のどれかの選びの式をそのまま持つ。入力が空のとき全部を走らせる形を崩した式、
//     宣言に無い部分、他の検査の部分を名指す式は、gate でない呼び手（全部を走らせる）でもその step を飛ばしうる
//
// 呼び手が渡す selected の値と、呼ばれる側が入力を宣言することは、check-callers の区間（[checkcallers.Render]）が持つ。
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
	seen := map[string]bool{}
	for _, j := range d.jobs {
		_, steps := lookup(j.node, "steps")
		if steps == nil || steps.Kind != yaml.SequenceNode {
			continue
		}
		for _, st := range steps.Content {
			_, v := lookup(st, "if")
			if v == nil || v.Kind != yaml.ScalarNode || !strings.Contains(v.Value, "inputs.selected") {
				continue
			}
			cond := strings.TrimSpace(unwrapExpr(v.Value))
			refs := partRefInIf.FindAllStringSubmatch(cond, -1)
			if len(refs) != 1 {
				add(v.Line, "入力 selected を読む if: は、部分の選びの式をちょうど1つ持ちます（%d 個）", len(refs))
				continue
			}
			ref := refs[0][1]
			sel, ok := want[ref]
			switch {
			case !ok:
				add(v.Line, "if: が、宣言に無い部分 `%s` を選びます（宣言の部分: %s）", ref, strings.Join(sortedKeys(want), ", "))
			case !strings.HasSuffix(cond, "&& "+sel):
				add(v.Line, "部分 `%s` の step の if: の末尾に、`&& %s` をそのまま置いてください（入力が空なら全部を走らせる形）", ref, sel)
			case !runStep(st):
				// PR へのコメントの step も部分を選ぶが、検査を走らせない。部分の検査の step の数には入れない。
			default:
				seen[ref] = true
			}
		}
	}
	for _, ref := range sortedKeys(want) {
		if !seen[ref] {
			add(1, "部分 `%s` を選び、id と run を持つ検査の step がありません", ref)
		}
	}
	return findings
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
