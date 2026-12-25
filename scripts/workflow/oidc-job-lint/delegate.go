package main

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"scripts/lib/lintreport"
	"scripts/lib/workflow"

	"gopkg.in/yaml.v3"
)

// 検出の待ちの呼び出し元への委ね（ADR-0601 決定9）。規則は main.go の package の説明が持つ。

// delegation は、ある workflow を呼ぶ job の数と、そのうち検出の成功を待たない job の理由です。
type delegation struct {
	callers  int
	problems []string
}

// callerDelegations は、sources（パス→本文）の job の直下の uses: が呼ぶ ./.github/workflows/ の workflow ごとに、
// 呼び出し元の job を [callerGateProblem] で判定し、呼ばれる workflow のファイル名で引ける表を返します。id-token を
// 渡すかを問わず、すべての呼び出し元を数える。
func callerDelegations(sources map[string]string) map[string]delegation {
	out := map[string]delegation{}
	for _, file := range slices.Sorted(maps.Keys(sources)) {
		for _, job := range workflow.SplitJobs(sources[file]).Jobs {
			callee, _, ok := reusableCall(job)
			if !ok || !localWorkflow.MatchString(callee) {
				continue
			}
			key := path.Base(callee)
			d := out[key]
			d.callers++
			if p := callerGateProblem(sources[file], job); p != "" {
				d.problems = append(d.problems, fmt.Sprintf("%s の job %s: %s", filepath.Base(file), job.ID, p))
			}
			out[key] = d
		}
	}
	return out
}

// callerGateProblem は、workflow の本文 source の呼び出し元の job が、同じ workflow の検出の job D の成功を待つかを判定し、
// 待たなければ理由を返します。待つとは、D を needs に持ち、D が検出の job の規則（[checkGateJob]）と、workflow 全体から
// 受け継ぐ実行の環境の規則（[checkInherited]）を満たし、job の if: が無いか、[conjunctRequires] を満たすこと。if: が
// 無ければ、needs の暗黙の success() が D の成功を待つ。needs と if: は YAML の構造から読む（[callerKeys]）。
func callerGateProblem(source string, job workflow.Job) string {
	names, cond, hasIf, problem := callerKeys(source, job.ID)
	if problem != "" {
		return problem
	}
	split := workflow.SplitJobs(source)
	var reasons []string
	for _, n := range names {
		i := slices.IndexFunc(split.Jobs, func(j workflow.Job) bool { return j.ID == n })
		if i < 0 || !runsGate(split.Jobs[i], detectionGate) {
			continue
		}
		var bad []string
		collect := func(_ int, format string, args ...any) lintreport.Finding {
			bad = append(bad, fmt.Sprintf(format, args...))
			return lintreport.Finding{}
		}
		checkGateJob(split.Jobs[i], detectionGate, nil, collect)
		checkInherited(split.Preamble, split.Jobs[i].Lines, collect)
		if len(bad) > 0 {
			reasons = append(reasons, bad[0])
			continue
		}
		if !hasIf || conjunctRequires(cond, n) {
			return ""
		}
		reasons = append(reasons, fmt.Sprintf("if: を1つの ${{ }} の式にし、その最上位の && の項に needs.%s.result == 'success' を置いてください", n))
	}
	if len(reasons) == 0 {
		return "needs に、同じ workflow の中で make infra-code-gate を走らせる job がありません"
	}
	return strings.Join(reasons, "。")
}

// callerKeys は、workflow の本文 source を YAML として読み、job id の needs の名前と if: の値を返します。行の検査は
// 字下げの無い空の行で値を切るが、ブロックスカラーの if: はその後ろへ続きうるので、値は YAML の構造から取る。読めない
// とき、job・needs・if: のキーが2つ在るとき、needs が名前か名前の列でないとき、if: が1行の文字列でない（ブロック
// スカラーを含む）ときは、委ねない理由を problem に返す。
func callerKeys(source, id string) (names []string, cond string, hasIf bool, problem string) {
	job, problem := callerJob(source, id)
	if problem != "" {
		return nil, "", false, problem
	}
	names, problem = needsNames(job)
	if problem != "" {
		return nil, "", false, problem
	}
	switch v, n := mappingValue(job, "if"); {
	case n > 1:
		return nil, "", false, "if: を2つ持ちます"
	case n == 1 && (v.Kind != yaml.ScalarNode || v.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0):
		return nil, "", false, "if: をブロックスカラーにしないでください。検出の待ちを委ねる呼び出し元の if: は1つの ${{ }} の式だけを読みます"
	case n == 1:
		return names, v.Value, true, ""
	}
	return names, "", false, ""
}

// callerJob は、workflow の本文 source を1つの YAML の文書として読み、jobs: の job id の mapping を返します。読めないとき、
// 最上位が mapping でないとき、jobs: か job がちょうど1つでないとき、job が mapping でないときは、その理由を problem に返す。
func callerJob(source, id string) (job *yaml.Node, problem string) {
	dec := yaml.NewDecoder(strings.NewReader(source))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Sprintf("workflow を YAML として読めません（%v）", err)
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, "workflow を1つの YAML の文書として読めません"
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, "workflow の最上位が mapping ではありません"
	}
	jobs, n := mappingValue(doc.Content[0], "jobs")
	if n != 1 {
		return nil, "jobs: をちょうど1つ持つ workflow ではありません"
	}
	job, n = mappingValue(jobs, id)
	if n != 1 || job.Kind != yaml.MappingNode {
		return nil, fmt.Sprintf("job %s をちょうど1つの mapping として読めません", id)
	}
	return job, ""
}

// needsNames は、job の mapping の needs の名前を返します。needs が無ければ空を返す。needs: を2つ持つか、needs が名前か
// 名前の列でなければ、その理由を problem に返す。
func needsNames(job *yaml.Node) (names []string, problem string) {
	switch v, n := mappingValue(job, "needs"); {
	case n > 1:
		return nil, "needs: を2つ持ちます"
	case n == 1 && v.Kind == yaml.ScalarNode:
		return []string{v.Value}, ""
	case n == 1 && v.Kind == yaml.SequenceNode:
		for _, c := range v.Content {
			if c.Kind != yaml.ScalarNode {
				return nil, "needs: を名前の列として読めません"
			}
			names = append(names, c.Value)
		}
		return names, ""
	case n == 1:
		return nil, "needs: を名前の列として読めません"
	}
	return nil, ""
}

// mappingValue は、mapping m のデコードしたキーが key の値と、そのキーの数を返します。m が mapping でなければ 0 件。
func mappingValue(m *yaml.Node, key string) (*yaml.Node, int) {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil, 0
	}
	var v *yaml.Node
	n := 0
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			v = m.Content[i+1]
			n++
		}
	}
	return v, n
}

// singleExpression は、値 v の前後の空白を除いた全体がちょうど1つの ${{ }} の式であれば、その中身を返します。外に
// 字面を持つ値と、中に ${{ か }} をさらに持つ値は ok を偽にする —— 式の外の && や2つの式は、演算子ではなく文字列である。
func singleExpression(v string) (string, bool) {
	t := strings.TrimSpace(v)
	if len(t) < len("${{}}") || !strings.HasPrefix(t, "${{") || !strings.HasSuffix(t, "}}") {
		return "", false
	}
	inner := t[len("${{") : len(t)-len("}}")]
	if strings.Contains(inner, "${{") || strings.Contains(inner, "}}") {
		return "", false
	}
	return strings.TrimSpace(inner), true
}

// delegatedGate は、job が検出の待ちを呼び出し元へ委ねられるかを返します。委ねられるのは、w の起動が workflow_call
// だけで、job が needs: を持たず、w を呼ぶ job が1つ以上在り、そのすべてが検出の成功を待つときです。委ねられない
// ときは、w の起動が workflow_call だけで job が needs: を持たなければ、理由も返す。
func delegatedGate(job workflow.Job, w workflowInfo) (bool, string) {
	if !slices.Equal(triggerNames(w.on), []string{eventWorkflowCall}) {
		return false, ""
	}
	if _, _, ok := jobKey(job, "needs"); ok {
		return false, ""
	}
	d := w.envs.delegations[filepath.Base(w.file)]
	switch {
	case d.callers == 0:
		return false, "この workflow を呼ぶ job がありません"
	case len(d.problems) > 0:
		return false, strings.Join(d.problems, "。")
	}
	return true, ""
}

// topConjuncts は、${{ }} を外した式を、括弧と引用符の外の && で切った項を返します。文字列の中で2つ続けた ' は1つの '
// を表すが、引用符を2度切り替えるので、文字列の中に居ることは変わらない。括弧と引用符の外に || を持つ式は、
// どの項も式の真を決めないので ok を偽にする。括弧か引用符が閉じない式も ok を偽にする。
func topConjuncts(expr string) ([]string, bool) {
	var parts []string
	// open は、閉じていない丸括弧と角括弧（添字）の並び。どちらの中の && と || も最上位の演算子ではない。
	var open []byte
	quoted, start := false, 0
	for i := 0; i < len(expr); i++ {
		c := expr[i]
		switch {
		case c == '\'':
			quoted = !quoted
		case quoted:
		case c == '(' || c == '[':
			open = append(open, c)
		case c == ')' || c == ']':
			var ok bool
			if open, ok = popBracket(open, c); !ok {
				return nil, false
			}
		case len(open) == 0 && i+1 < len(expr) && expr[i:i+2] == "||":
			return nil, false
		case len(open) == 0 && i+1 < len(expr) && expr[i:i+2] == "&&":
			parts = append(parts, strings.TrimSpace(expr[start:i]))
			start = i + 2
			i++
		}
	}
	if len(open) != 0 || quoted {
		return nil, false
	}
	return append(parts, strings.TrimSpace(expr[start:])), true
}

// popBracket は、閉じ括弧 c（`)` か `]`）が、開いた括弧の並び open の最後と対になれば、それを除いた並びと真を返します。
// 対にならなければ偽を返す。
func popBracket(open []byte, c byte) ([]byte, bool) {
	want := byte('(')
	if c == ']' {
		want = '['
	}
	if len(open) == 0 || open[len(open)-1] != want {
		return nil, false
	}
	return open[:len(open)-1], true
}

// conjunctRequires は、if: の値 cond がちょうど1つの ${{ }} の式（[singleExpression]）で、その最上位の && の項の1つが、
// 空白を除いてそのまま needs.<id>.result == 'success' であるかを返します。否定・括弧で包んだ項・最上位の || の中の
// 項は数えない。
func conjunctRequires(cond, id string) bool {
	expr, ok := singleExpression(cond)
	if !ok {
		return false
	}
	parts, ok := topConjuncts(expr)
	if !ok {
		return false
	}
	term := regexp.MustCompile(`^needs\.` + regexp.QuoteMeta(id) + `\.result\s*==\s*'success'$`)
	return slices.ContainsFunc(parts, term.MatchString)
}
