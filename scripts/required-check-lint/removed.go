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
	"terraform-aws-boilerplate/scripts/lib/removedtree"
)

// inputSplit は、入力で artifact の名前を分ける式。1つ目と2つ目の部分一致が、入力が真と偽のときの字面。
var inputSplit = regexp.MustCompile(`\$\{\{\s*inputs\.` + removedtree.Input + `\s*&&\s*'([^']*)'\s*\|\|\s*'([^']*)'\s*\}\}`)

const (
	// prepareRemovalJob は、取り除きを1回だけ計算し、差分を artifact で渡す job の id。
	prepareRemovalJob = "prepare-removal"
	// applyRemovalAction は、checkout の直後に取り除きの差分を当てる composite action の uses:。
	applyRemovalAction = localActionPrefix + "apply-sample-removal"
	// checkoutAction は、checkout の action の uses: の `@` より前。
	checkoutAction = "actions/checkout"
	// uploadArtifactAction は、artifact を上げる action の uses: の `@` より前。
	uploadArtifactAction = "actions/upload-artifact"
	// prCommentAction は、Pull Request へ結果を書く composite action の uses:。
	prCommentAction = localActionPrefix + "upsert-pr-comment"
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
// checkout するすべての job が、その直後の step で入力が真のときに取り除きの差分を当てることを確かめます。当てない job、
// checkout する job が1つも無い workflow、入力を渡さずに reusable workflow を呼ぶ job は、取り除く前の木を検査して緑を
// 返す。artifact を上げる step の名前は入力で分ける —— 同じ run で直接と取り除いた後の木の両方から呼ばれ、同じ名前の
// artifact は後から上げた側が落ちる。
func removedCalledFindings(d wfDoc) []lintreport.Finding {
	var findings []lintreport.Finding
	add := func(line int, format string, args ...any) {
		findings = append(findings, lintreport.Finding{File: d.file, Line: line, Message: "取り除いた後の木で呼ばれる workflow " + fmt.Sprintf(format, args...)})
	}

	if f := inputFinding(d); f != "" {
		add(1, "%s", f)
	}
	checkouts := 0
	for _, j := range d.jobs {
		checkouts += calledJobFindings(j, add)
	}
	if checkouts == 0 {
		add(1, "に checkout する job が1つもありません。取り除いた後の木を読まないまま緑を返します")
	}
	return findings
}

// calledJobFindings は、呼ばれる workflow の job 1つを検査し、checkout の数を返します。checkout は job の step の
// `actions/checkout@` だけを数え、composite action の中の checkout は見ない（.github/actions/ のどれも checkout しない）。
func calledJobFindings(j wfJob, add func(line int, format string, args ...any)) int {
	if k, _ := j.get("uses"); k != nil {
		add(k.Line, "の job `%s` が reusable workflow を呼びます。入力が伝わらず、取り除く前の木で走ります", j.id)
		return 0
	}
	_, steps := j.get("steps")
	if steps == nil || steps.Kind != yaml.SequenceNode {
		add(j.line, "の job `%s` の steps を step の並びとして読めません", j.id)
		return 0
	}
	checkouts := 0
	for i, st := range steps.Content {
		uses := stepUses(st)
		if uploadsArtifact(uses) && !splitByInput(st) {
			add(st.Line, "の job `%s` の artifact の名前が入力 `%s` で分かれていません。同じ run の2つの呼び出しで名前が重なります", j.id, removedtree.Input)
		}
		if uses == prCommentAction && !skipsWhenRemoved(st) {
			add(st.Line, "の job `%s` の Pull Request へ書く step の if: が `!inputs.%s` を項に持ちません。同じ marker のコメントを取り除いた後の木の結果で上書きします", j.id, removedtree.Input)
		}
		if !strings.HasPrefix(uses, checkoutAction+"@") {
			continue
		}
		checkouts++
		if i+1 >= len(steps.Content) || !applyStep(steps.Content[i+1]) {
			add(st.Line, "の job `%s` の checkout の直後に、`if: inputs.%s` で `%s` を使う step がありません", j.id, removedtree.Input, applyRemovalAction)
		}
	}
	return checkouts
}

// uploadsArtifact は、uses: が artifact を上げる action（`actions/upload-artifact` とその下の action）かを返します。
func uploadsArtifact(uses string) bool {
	return strings.HasPrefix(uses, uploadArtifactAction+"@") || strings.HasPrefix(uses, uploadArtifactAction+"/")
}

// splitByInput は、artifact を上げる step の with.name が、入力 [removedtree.Input] で別の字面を選ぶ式
// （`${{ inputs.remove_samples && '<a>' || '<b>' }}`、a と b は違う）を持つかを返します。
func splitByInput(st *yaml.Node) bool {
	_, with := lookup(st, "with")
	if with == nil || with.Kind != yaml.MappingNode {
		return false
	}
	_, name := lookup(with, "name")
	if name == nil || name.Kind != yaml.ScalarNode {
		return false
	}
	m := inputSplit.FindStringSubmatch(name.Value)
	return m != nil && m[1] != m[2]
}

// skipsWhenRemoved は、step の if: が `!inputs.remove_samples` を最も外側の `&&` の項に持つかを返します。括弧の外に
// `||` があれば偽 —— `&&` は `||` より強く結び付くので、項に持っても全体は入力で止まらない。
func skipsWhenRemoved(st *yaml.Node) bool {
	_, v := lookup(st, "if")
	if v == nil || v.Kind != yaml.ScalarNode {
		return false
	}
	terms, ok := topLevelAnd(unwrapExpr(v.Value))
	return ok && slices.Contains(terms, "!inputs."+removedtree.Input)
}

// topLevelAnd は、式 expr を括弧の外の `&&` で分けた項を、前後の空白を除いて返します。括弧の外に `||` があれば偽を返す。
// 引用符の中は見ない。
func topLevelAnd(expr string) ([]string, bool) {
	var terms []string
	depth, start := 0, 0
	inQuote := false
	for i := 0; i < len(expr); i++ {
		switch c := expr[i]; {
		case c == '\'':
			inQuote = !inQuote
		case inQuote:
		case c == '(':
			depth++
		case c == ')':
			depth--
		case depth == 0 && strings.HasPrefix(expr[i:], "||"):
			return nil, false
		case depth == 0 && strings.HasPrefix(expr[i:], "&&"):
			terms = append(terms, strings.TrimSpace(expr[start:i]))
			start = i + 2
			i++
		}
	}
	return append(terms, strings.TrimSpace(expr[start:])), true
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
