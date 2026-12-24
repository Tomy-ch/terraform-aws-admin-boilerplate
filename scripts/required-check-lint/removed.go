package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"terraform-aws-boilerplate/scripts/lib/checksdecl"
	"terraform-aws-boilerplate/scripts/lib/lintreport"
	"terraform-aws-boilerplate/scripts/lib/removedtree"
)

const (
	// prepareRemovalJob は、取り除きを1回だけ計算し、差分を artifact で渡す job の id。
	prepareRemovalJob = "prepare-removal"
	// applyRemovalAction は、checkout の直後に取り除きの差分を当てる composite action の uses:。
	applyRemovalAction = localActionPrefix + "apply-sample-removal"
	// checkoutAction は、checkout の action の uses: の `@` より前。
	checkoutAction = "actions/checkout"
)

// removedFindings は、取り除いた後の木で線の検証の検査を走らせる workflow（[removedtree.Workflow]）が、
// [removedtree.Checks] の検査をちょうど call-<name> で呼び、呼ばれる workflow が取り除いた後の木で検査することを確かめます。
// 宣言に [removedtree.Check] が無ければ何もしない —— その検査が宣言から消えたことは、manifest に名を持つ sample-remove の
// check が落とす。
func removedFindings(in gateInput, byName map[string]wfDoc, failed map[string]bool) []lintreport.Finding {
	if !slices.ContainsFunc(in.decl.Checks, func(c checksdecl.Check) bool { return c.Name == removedtree.Check }) {
		return nil
	}
	checks, err := removedtree.Checks(in.decl)
	if err != nil {
		return []lintreport.Finding{{File: in.checksPath, Line: 1, Message: err.Error()}}
	}
	if failed[removedtree.Workflow] {
		return nil
	}
	d, ok := byName[removedtree.Workflow]
	if !ok {
		return []lintreport.Finding{{
			File: filepath.Join(in.workflowsDir, removedtree.Workflow), Line: 1,
			Message: fmt.Sprintf("%s がありません（取り除いた後の木で %s の tree の検査を呼ぶ workflow です）", removedtree.Workflow, in.checksPath),
		}}
	}
	var findings []lintreport.Finding
	if len(checks) == 0 {
		findings = append(findings, lintreport.Finding{File: d.file, Line: 1, Message: in.checksPath + " の、取り除いた後の木で走らせる検査が0件です"})
	}
	spec := gateSpec{
		file: removedtree.Workflow, checks: checks, setup: prepareRemovalJob,
		callerShape: removedCallerFindings, calledShape: removedCalledFindings,
	}
	return append(findings, gateWorkflowFindings(spec, d, in.checksPath, byName)...)
}

// removedCallerFindings は、call-* の job が、取り除きを待ち（needs: [prepare-removal]）、入力
// [removedtree.Input] に true だけを渡し、if: と secrets: を持たないことを確かめます。
func removedCallerFindings(file string, j wfJob) []lintreport.Finding {
	var findings []lintreport.Finding
	add := func(line int, format string, args ...any) {
		findings = append(findings, lintreport.Finding{File: file, Line: line, Message: fmt.Sprintf("job `%s` ", j.id) + fmt.Sprintf(format, args...)})
	}

	if k, _ := j.get("if"); k != nil {
		add(k.Line, "に if: を置けません。取り除いた後の木の検査は、すべて走らせます")
	}
	if k, _ := j.get("secrets"); k != nil {
		add(k.Line, "に secrets: を置けません")
	}
	nk, nv := j.get("needs")
	if nk == nil {
		add(j.line, "に needs: がありません。`needs: [%s]` にします", prepareRemovalJob)
	} else if needs, ok := needsOf(nv); !ok || !slices.Equal(needs, []string{prepareRemovalJob}) {
		add(nk.Line, "の needs: は `[%s]` だけにします", prepareRemovalJob)
	}
	wk, wv := j.get("with")
	switch {
	case wk == nil:
		add(j.line, "に with: がありません。`%s: true` を渡します", removedtree.Input)
	case wv.Kind != yaml.MappingNode || len(wv.Content) != 2 || wv.Content[0].Value != removedtree.Input ||
		wv.Content[1].Kind != yaml.ScalarNode || wv.Content[1].Value != "true":
		add(wk.Line, "の with: は `%s: true` だけにします", removedtree.Input)
	}
	return findings
}

// removedCalledFindings は、呼ばれる workflow が workflow_call の入力 [removedtree.Input]（boolean、既定 false）を持ち、
// checkout するすべての job が、その直後の step で入力が真のときに取り除きの差分を当てることを確かめます。当てない job は、
// 取り除く前の木を検査して緑を返す。
func removedCalledFindings(d wfDoc) []lintreport.Finding {
	var findings []lintreport.Finding
	add := func(line int, format string, args ...any) {
		findings = append(findings, lintreport.Finding{File: d.file, Line: line, Message: "取り除いた後の木で呼ばれる workflow " + fmt.Sprintf(format, args...)})
	}

	if f := inputFinding(d); f != "" {
		add(1, "%s", f)
	}
	for _, j := range d.jobs {
		_, steps := j.get("steps")
		if steps == nil || steps.Kind != yaml.SequenceNode {
			continue
		}
		for i, st := range steps.Content {
			if !strings.HasPrefix(stepUses(st), checkoutAction+"@") {
				continue
			}
			if i+1 >= len(steps.Content) || !applyStep(steps.Content[i+1]) {
				add(st.Line, "の job `%s` の checkout の直後に、`if: inputs.%s` で `%s` を使う step がありません", j.id, removedtree.Input, applyRemovalAction)
			}
		}
	}
	return findings
}

// inputFinding は、workflow_call の入力 [removedtree.Input] が boolean で既定が false でなければ、その理由を返します。
func inputFinding(d wfDoc) string {
	e, ok := d.event("workflow_call")
	if !ok || e.value == nil {
		return fmt.Sprintf("の workflow_call に入力 `%s` がありません", removedtree.Input)
	}
	_, inputs := lookup(e.value, "inputs")
	if inputs == nil || inputs.Kind != yaml.MappingNode {
		return fmt.Sprintf("の workflow_call に入力 `%s` がありません", removedtree.Input)
	}
	_, in := lookup(inputs, removedtree.Input)
	if in == nil || in.Kind != yaml.MappingNode {
		return fmt.Sprintf("の workflow_call に入力 `%s` がありません", removedtree.Input)
	}
	_, typ := lookup(in, "type")
	_, def := lookup(in, "default")
	if typ == nil || typ.Value != "boolean" || def == nil || def.Value != "false" {
		return fmt.Sprintf("の入力 `%s` は `type: boolean` と `default: false` にします", removedtree.Input)
	}
	return ""
}

// stepUses は、step の uses: の値を返します。無ければ空。
func stepUses(st *yaml.Node) string {
	if st.Kind != yaml.MappingNode {
		return ""
	}
	if _, v := lookup(st, "uses"); v != nil && v.Kind == yaml.ScalarNode {
		return v.Value
	}
	return ""
}

// applyStep は、step が入力の真のときだけ取り除きの差分を当てる形かを返します。
func applyStep(st *yaml.Node) bool {
	if stepUses(st) != applyRemovalAction {
		return false
	}
	_, v := lookup(st, "if")
	return v != nil && v.Kind == yaml.ScalarNode && unwrapExpr(v.Value) == "inputs."+removedtree.Input
}
