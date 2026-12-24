package main

import (
	"strings"
	"testing"

	"terraform-aws-boilerplate/scripts/lib/workflow"
)

// FuzzJobIfNeeds は、job の if: と needs: の読み手が panic せずに返り、返す行番号が入力の行の中にあることを見る。
func FuzzJobIfNeeds(f *testing.F) {
	for _, s := range []string{
		"",
		"jobs:\n  n:\n    needs: scan\n    if: ${{ always() && a }}\n",
		"jobs:\n  n:\n    needs: [a, 'b']\n    if: a\n      && false\n",
		"jobs:\n  n:\n    if: >-\n      a\n",
		"jobs:\n  n:\n    needs:\n      - a\n    if:\n",
		"jobs:\n  n:\n    needs: [a\n    if: ${{ a || (b }}\n",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) {
		lines := strings.Count(src, "\n") + 1
		for _, job := range workflow.SplitJobs(src).Jobs {
			_, line, _, _ := jobIf(job)
			if line < 1 || line > lines {
				t.Fatalf("jobIf の行 %d が入力の %d 行の外です", line, lines)
			}
			_, _ = jobNeeds(job)
			_, _, _ = ifTerms(job)
		}
	})
}

// FuzzWorkflowCallOutputs は、workflow_call の outputs の読み手が panic せずに返ることを見る。
func FuzzWorkflowCallOutputs(f *testing.F) {
	for _, s := range []string{
		"",
		"on:\n  workflow_call:\n    outputs:\n      a-status:\n        value: x\n",
		"on:\n  'workflow_call':\n    inputs:\n      outputs:\n        b: x\n    outputs:\n      \"c\":\n",
		"on:\n  workflow_call: {outputs: {a: b}}\n",
		"on:\n  workflow_call:\n    outputs: {a: b}\n",
		"on:\n  workflow_call:\n    outputs:\n      - a\n",
	} {
		f.Add(s)
	}
	f.Fuzz(func(_ *testing.T, src string) {
		_, _ = workflowCallOutputs(src)
	})
}

// FuzzSplitAnd は、式を項に割る読み手が panic せずに返り、割れたなら項の数が && の数を越えないことを見る。
func FuzzSplitAnd(f *testing.F) {
	for _, s := range []string{
		"",
		"always() && contains(fromJSON('[\"a\"]'), x == 'c' && 'c' || y)",
		"a || b",
		"a == 'x",
		"a) && (b",
		"'it''s' && b",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, expr string) {
		terms, err := splitAnd(expr)
		if err == nil && len(terms) > strings.Count(expr, "&&")+1 {
			t.Fatalf("項 %d 件が && の数 %d を越えています", len(terms), strings.Count(expr, "&&"))
		}
	})
}
