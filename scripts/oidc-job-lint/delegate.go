package main

import (
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/lintreport"
	"terraform-aws-boilerplate/scripts/lib/workflow"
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
		jobs := workflow.SplitJobs(sources[file]).Jobs
		for _, job := range jobs {
			callee, _, ok := reusableCall(job)
			if !ok || !localWorkflow.MatchString(callee) {
				continue
			}
			key := path.Base(callee)
			d := out[key]
			d.callers++
			if p := callerGateProblem(job, jobs); p != "" {
				d.problems = append(d.problems, fmt.Sprintf("%s の job %s: %s", filepath.Base(file), job.ID, p))
			}
			out[key] = d
		}
	}
	return out
}

// callerGateProblem は、呼び出し元の job が、同じ workflow（jobs）の検出の job D の成功を待つかを判定し、待たなければ
// 理由を返します。待つとは、D を needs に持ち、D が検出の job の規則（[checkGateJob]）を満たし、job の if: が無いか、
// if: の最上位の && の項の1つが needs.D.result == 'success' であること。if: が無ければ、needs の暗黙の success() が
// D の成功を待つ。
func callerGateProblem(job workflow.Job, jobs []workflow.Job) string {
	cond, _, hasIf := ifCondition(job)
	var reasons []string
	for _, n := range needs(job) {
		i := slices.IndexFunc(jobs, func(j workflow.Job) bool { return j.ID == n })
		if i < 0 || !runsGate(jobs[i], detectionGate) {
			continue
		}
		var bad []string
		checkGateJob(jobs[i], detectionGate, nil, func(_ int, format string, args ...any) lintreport.Finding {
			bad = append(bad, fmt.Sprintf(format, args...))
			return lintreport.Finding{}
		})
		if len(bad) > 0 {
			reasons = append(reasons, bad[0])
			continue
		}
		if !hasIf || conjunctRequires(cond, n) {
			return ""
		}
		reasons = append(reasons, fmt.Sprintf("if: の最上位の && の項に needs.%s.result == 'success' がありません", n))
	}
	if len(reasons) == 0 {
		return "needs に、同じ workflow の中で make infra-code-gate を走らせる job がありません"
	}
	return strings.Join(reasons, "。")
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

// topConjuncts は、${{ }} を外した式を、括弧と引用符の外の && で切った項を返します。括弧と引用符の外に || を持つ式は、
// どの項も式の真を決めないので ok を偽にする。括弧か引用符が閉じない式も ok を偽にする。
func topConjuncts(expr string) ([]string, bool) {
	var parts []string
	depth, quoted, start := 0, false, 0
	for i := 0; i < len(expr); i++ {
		c := expr[i]
		switch {
		case c == '\'':
			quoted = !quoted
		case quoted:
		case c == '(':
			depth++
		case c == ')':
			depth--
			if depth < 0 {
				return nil, false
			}
		case depth == 0 && i+1 < len(expr) && expr[i:i+2] == "||":
			return nil, false
		case depth == 0 && i+1 < len(expr) && expr[i:i+2] == "&&":
			parts = append(parts, strings.TrimSpace(expr[start:i]))
			start = i + 2
			i++
		}
	}
	if depth != 0 || quoted {
		return nil, false
	}
	return append(parts, strings.TrimSpace(expr[start:])), true
}

// conjunctRequires は、if: の値 cond の最上位の && の項の1つが、空白を除いてそのまま needs.<id>.result == 'success'
// であるかを返します。否定・括弧で包んだ項・最上位の || の中の項は数えない。
func conjunctRequires(cond, id string) bool {
	parts, ok := topConjuncts(ifExpression(cond))
	if !ok {
		return false
	}
	term := regexp.MustCompile(`^needs\.` + regexp.QuoteMeta(id) + `\.result\s*==\s*'success'$`)
	return slices.ContainsFunc(parts, term.MatchString)
}
