package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/workflow"
)

// calledPlanWorkflow は、workflow_call だけで起動し、検出の job を持たず、identity root と workload root の plan を
// 1つの job で走らせる、pr-call.yaml から呼ばれる plan.yaml。
var calledPlanWorkflow = func() string {
	src := strings.Replace(planWorkflow, "on:\n  pull_request:\n    branches: # branch-set: deploy-env:admin\n      - 'admin'\n", "on:\n  workflow_call:\n", 1)
	src = strings.Replace(src, "  infra-code-gate:\n    runs-on: ubuntu-24.04\n    permissions:\n      contents: read\n    steps:\n      - run: make infra-code-gate\n\n", "", 1)
	src = strings.Replace(src, "    needs: infra-code-gate\n", "", 1)
	return strings.Replace(src, "      - run: make ci-plan-admin-identity RUNNER_MODE=host\n",
		"      - run: make ci-plan-admin-identity RUNNER_MODE=host\n      - run: make ci-plan-admin-workload RUNNER_MODE=host\n", 1)
}()

// callerIf は、gate の呼び出し元の job の if: の決まった形。
const callerIf = "    if: ${{ !cancelled() && needs.detect-infra-code.result == 'success' && (needs.changes.result != 'success' || contains(fromJSON(needs.changes.outputs.run), 'terraform-plan-admin')) }}\n"

// gateCallerWorkflow は、検出の job detect-infra-code の成功を待って plan.yaml を呼ぶ job を持つ、pull_request で
// 起動する workflow。
var gateCallerWorkflow = strings.Join([]string{
	"name: PR Gate",
	"",
	"on:",
	"  pull_request:",
	"",
	"permissions:",
	"  contents: read",
	"",
	"jobs:",
	"  changes:",
	"    runs-on: ubuntu-24.04",
	"    permissions:",
	"      contents: read",
	"    steps:",
	"      - run: echo changes",
	"",
	"  detect-infra-code:",
	"    runs-on: ubuntu-24.04",
	"    permissions:",
	"      contents: read",
	"    steps:",
	"      - run: make -k infra-code-gate RUNNER_MODE=host",
	"",
	"  call-plan:",
	"    needs: [changes, detect-infra-code]",
	strings.TrimSuffix(callerIf, "\n"),
	"    uses: ./.github/workflows/plan.yaml",
	"    permissions:",
	"      contents: read",
	"      id-token: write",
	"",
}, "\n")

// detectLine は、gateCallerWorkflow の検出の job の step の行。
const detectLine = "      - run: make -k infra-code-gate RUNNER_MODE=host\n"

func Test_callerDelegations(t *testing.T) {
	t.Parallel()

	t.Run("呼ばれる workflow のファイル名で、呼び出し元の数と理由を引ける", func(t *testing.T) {
		t.Parallel()

		bad := strings.Replace(gateCallerWorkflow, "    needs: [changes, detect-infra-code]\n", "    needs: [changes]\n", 1)
		got := callerDelegations(map[string]string{
			"wf/pr-call.yaml": gateCallerWorkflow,
			"wf/other.yaml":   bad,
			"wf/plan.yaml":    calledPlanWorkflow,
		})
		require.Contains(t, got, "plan.yaml")
		assert.Equal(t, 2, got["plan.yaml"].callers)
		require.Len(t, got["plan.yaml"].problems, 1)
		assert.Contains(t, got["plan.yaml"].problems[0], "other.yaml の job call-plan: needs に、同じ workflow の中で make infra-code-gate を走らせる job がありません")
	})

	t.Run("id-token を渡さない呼び出し元も数える", func(t *testing.T) {
		t.Parallel()

		got := callerDelegations(map[string]string{"wf/pr-call.yaml": strings.Replace(gateCallerWorkflow, "      id-token: write\n", "", 1)})
		assert.Equal(t, 1, got["plan.yaml"].callers)
		assert.Empty(t, got["plan.yaml"].problems)
	})

	t.Run("ほかのリポジトリの workflow と step の uses: は数えない", func(t *testing.T) {
		t.Parallel()

		other := strings.Replace(gateCallerWorkflow, "uses: ./.github/workflows/plan.yaml", "uses: other/repo/.github/workflows/plan.yaml@main", 1)
		assert.Empty(t, callerDelegations(map[string]string{"wf/a.yaml": other, "wf/b.yaml": planWorkflow}))
	})

	t.Run("workflow が無ければ空", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, callerDelegations(nil))
	})
}

func Test_callerGateProblem(t *testing.T) {
	t.Parallel()

	problem := func(t *testing.T, src string) string {
		t.Helper()
		return callerGateProblem(jobOf(t, src, "call-plan"), workflow.SplitJobs(src).Jobs)
	}

	t.Run("検出の job を needs に持ち、if: の最上位の項がその成功なら理由なし", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, problem(t, gateCallerWorkflow))
	})

	t.Run("if: が無ければ、needs の検出の job の暗黙の成功で理由なし", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, problem(t, replaced(t, gateCallerWorkflow, callerIf, "")))
	})

	t.Run("-k も RUNNER_MODE=host も無い make infra-code-gate の検出の job も認める", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, problem(t, replaced(t, gateCallerWorkflow, detectLine, "      - run: make infra-code-gate\n")))
	})

	for name, c := range map[string]struct{ from, to, want string }{
		"needs に検出の job が無い":                  {"    needs: [changes, detect-infra-code]\n", "    needs: [changes]\n", "make infra-code-gate を走らせる job がありません"},
		"needs が無い":                           {"    needs: [changes, detect-infra-code]\n", "", "make infra-code-gate を走らせる job がありません"},
		"検出の job が if: を持つ":                   {detectLine, detectLine + "    if: ${{ always() }}\n", "if:・continue-on-error:"},
		"検出の job が needs: を持つ":                {"  detect-infra-code:\n", "  detect-infra-code:\n    needs: changes\n", "needs: を置かないでください"},
		"検出の job が continue-on-error: を持つ":    {"  detect-infra-code:\n", "  detect-infra-code:\n    continue-on-error: true\n", "if:・continue-on-error:"},
		"検出の job が別のコマンドも走らせる":                {detectLine, detectLine + "      - run: echo done\n", "run: は make infra-code-gate だけ"},
		"if: の最上位が || で検出の項を持つ":               {callerIf, "    if: ${{ needs.detect-infra-code.result == 'success' || always() }}\n", "needs.detect-infra-code.result == 'success' がありません"},
		"&& の後ろに最上位の || を足す":                  {callerIf, "    if: ${{ !cancelled() && needs.detect-infra-code.result == 'success' || always() }}\n", "needs.detect-infra-code.result == 'success' がありません"},
		"検出の項の後ろの && の項に最上位の || を足す":          {callerIf, "    if: ${{ needs.detect-infra-code.result == 'success' && !cancelled() || always() }}\n", "needs.detect-infra-code.result == 'success' がありません"},
		"検出の項を否定する":                           {callerIf, "    if: ${{ !cancelled() && !(needs.detect-infra-code.result == 'success') }}\n", "needs.detect-infra-code.result == 'success' がありません"},
		"検出の項を括弧の中にだけ置く":                      {callerIf, "    if: ${{ !cancelled() && (needs.detect-infra-code.result == 'success') }}\n", "needs.detect-infra-code.result == 'success' がありません"},
		"検出の項が無い":                             {callerIf, "    if: ${{ !cancelled() }}\n", "needs.detect-infra-code.result == 'success' がありません"},
		"if: の項が needs の検出の job と別の job を名指す": {callerIf, "    if: ${{ !cancelled() && needs.changes.result == 'success' }}\n", "needs.detect-infra-code.result == 'success' がありません"},
	} {
		t.Run(name+"なら理由を返す", func(t *testing.T) {
			t.Parallel()

			assert.Contains(t, problem(t, replaced(t, gateCallerWorkflow, c.from, c.to)), c.want)
		})
	}

	t.Run("検出の job が呼び出し元の workflow に無ければ理由を返す", func(t *testing.T) {
		t.Parallel()

		src := replaced(t, gateCallerWorkflow, "  detect-infra-code:\n    runs-on: ubuntu-24.04\n    permissions:\n      contents: read\n    steps:\n"+detectLine+"\n", "")
		own := workflow.SplitJobs(src).Jobs
		assert.Contains(t, callerGateProblem(jobOf(t, src, "call-plan"), own), "make infra-code-gate を走らせる job がありません")
		withDetect := append(slices.Clone(own), jobOf(t, gateCallerWorkflow, "detect-infra-code"))
		assert.Empty(t, callerGateProblem(jobOf(t, src, "call-plan"), withDetect), "同じ workflow に在れば認める")
	})
}

func Test_delegatedGate(t *testing.T) {
	t.Parallel()

	info := func(src string, d map[string]delegation) workflowInfo {
		split := workflow.SplitJobs(src)
		on, onLine := triggers(split.Preamble)
		return workflowInfo{file: "wf/plan.yaml", on: on, onLine: onLine, preamble: split.Preamble, jobs: split.Jobs, envs: environments{delegations: d}}
	}
	job := func(t *testing.T, src string) workflow.Job {
		t.Helper()
		return jobOf(t, src, "plan-admin-identity")
	}

	t.Run("呼び出し元がすべて検出の成功を待てば委ねられる", func(t *testing.T) {
		t.Parallel()

		ok, why := delegatedGate(job(t, calledPlanWorkflow), info(calledPlanWorkflow, map[string]delegation{"plan.yaml": {callers: 2}}))
		assert.True(t, ok)
		assert.Empty(t, why)
	})

	t.Run("呼び出し元が無ければ、理由を添えて委ねない", func(t *testing.T) {
		t.Parallel()

		for name, d := range map[string]map[string]delegation{"表が無い": nil, "別の workflow だけを呼ぶ": {"other.yaml": {callers: 1}}} {
			ok, why := delegatedGate(job(t, calledPlanWorkflow), info(calledPlanWorkflow, d))
			assert.False(t, ok, name)
			assert.Equal(t, "この workflow を呼ぶ job がありません", why, name)
		}
	})

	t.Run("呼び出し元の1つでも検出の成功を待たなければ、その理由を添えて委ねない", func(t *testing.T) {
		t.Parallel()

		ok, why := delegatedGate(job(t, calledPlanWorkflow), info(calledPlanWorkflow, map[string]delegation{"plan.yaml": {callers: 2, problems: []string{"b.yaml の job x: 理由"}}}))
		assert.False(t, ok)
		assert.Equal(t, "b.yaml の job x: 理由", why)
	})

	t.Run("workflow_call のほかの起動を持てば、理由なしで委ねない", func(t *testing.T) {
		t.Parallel()

		src := replaced(t, calledPlanWorkflow, "on:\n  workflow_call:\n", "on:\n  workflow_call:\n  pull_request:\n")
		ok, why := delegatedGate(job(t, src), info(src, map[string]delegation{"plan.yaml": {callers: 1}}))
		assert.False(t, ok)
		assert.Empty(t, why)
	})

	t.Run("job が needs: を持てば、同じ workflow の検出の job の規則で見るので委ねない", func(t *testing.T) {
		t.Parallel()

		src := replaced(t, calledPlanWorkflow, "  plan-admin-identity:\n", "  plan-admin-identity:\n    needs: other\n")
		ok, why := delegatedGate(job(t, src), info(src, map[string]delegation{"plan.yaml": {callers: 1}}))
		assert.False(t, ok)
		assert.Empty(t, why)
	})
}

func Test_topConjuncts(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		expr string
		want []string
	}{
		"項が1つ":   {"a", []string{"a"}},
		"&& で切る": {"a && b&&c", []string{"a", "b", "c"}},
		"括弧の中の && と || は切らない":  {"!cancelled() && (x || y && z)", []string{"!cancelled()", "(x || y && z)"}},
		"引用符の中の && と || は切らない": {"a == '&&' && b != '||'", []string{"a == '&&'", "b != '||'"}},
		"引用符の中の括弧は数えない":        {"a == '(' && b", []string{"a == '('", "b"}},
		"空の式は空の項1つ":            {"", []string{""}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, ok := topConjuncts(c.expr)
			require.True(t, ok)
			assert.Equal(t, c.want, got)
		})
	}

	for name, expr := range map[string]string{
		"最上位の ||":    "a && b || c",
		"先頭の最上位の ||": "a || b && c",
		"閉じない括弧":     "a && (b",
		"余る閉じ括弧":     "a) && (b",
		"閉じない引用符":    "a == 'x && b",
	} {
		t.Run(name+"なら ok を偽にする", func(t *testing.T) {
			t.Parallel()

			got, ok := topConjuncts(expr)
			assert.False(t, ok)
			assert.Nil(t, got)
		})
	}
}

func Test_conjunctRequires(t *testing.T) {
	t.Parallel()

	for name, cond := range map[string]string{
		"${{ }} で包んだ項":    "${{ !cancelled() && needs.d.result == 'success' && (a || b) }}",
		"${{ }} の無い項":     "needs.d.result == 'success'",
		"空白の違う項":          "${{needs.d.result=='success'   &&  x}}",
		"ブロックの記号を持つ項":     ">- ${{ x && needs.d.result == 'success' }}",
		"status の関数と並べた項": "always() && needs.d.result == 'success'",
	} {
		t.Run(name+"は満たす", func(t *testing.T) {
			t.Parallel()

			assert.True(t, conjunctRequires(cond, "d"))
		})
	}

	for name, cond := range map[string]string{
		"最上位の || の片側":            "${{ needs.d.result == 'success' || always() }}",
		"&& で結んだ検出の項の後ろの最上位の ||": "${{ needs.d.result == 'success' && x || always() }}",
		"否定":               "${{ !(needs.d.result == 'success') }}",
		"否定の演算子を前に置く":      "${{ !needs.d.result == 'success' }}",
		"括弧の中だけ":           "${{ x && (needs.d.result == 'success') }}",
		"別の job の項":        "${{ needs.e.result == 'success' }}",
		"id を接頭辞に持つ別の job": "${{ needs.d-x.result == 'success' }}",
		"failure との比較":     "${{ needs.d.result == 'failure' }}",
		"!= の比較":           "${{ needs.d.result != 'success' }}",
		"空":                "",
	} {
		t.Run(name+"は満たさない", func(t *testing.T) {
			t.Parallel()

			assert.False(t, conjunctRequires(cond, "d"))
		})
	}
}
