package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/workflow"

	"gopkg.in/yaml.v3"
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

// secondCaller は、gateCallerWorkflow の後ろに足す、検出の job を needs に持たずに plan.yaml を呼ぶ2つ目の job。
const secondCaller = "\n  call-plan-2:\n    needs: [changes]\n    uses: ./.github/workflows/plan.yaml\n    permissions:\n      contents: read\n      id-token: write\n"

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

	t.Run("step の uses: に workflow の形を書いても呼び出し元と数えない", func(t *testing.T) {
		t.Parallel()

		src := "on:\n  pull_request:\njobs:\n  a:\n    runs-on: x\n    steps:\n      - uses: ./.github/workflows/plan.yaml\n"
		assert.Empty(t, callerDelegations(map[string]string{"wf/a.yaml": src}))
	})

	bad := strings.Replace(gateCallerWorkflow, "    needs: [changes, detect-infra-code]\n", "    needs: [changes]\n", 1)
	for name, c := range map[string]struct {
		sources map[string]string
		callers int
		want    string
	}{
		"名前の順で先のファイルが正しく、後のファイルが誤る":           {map[string]string{"wf/a-good.yaml": gateCallerWorkflow, "wf/b-bad.yaml": bad}, 2, "b-bad.yaml の job call-plan: "},
		"同じ workflow の先の job が正しく、後の job が誤る": {map[string]string{"wf/a.yaml": gateCallerWorkflow + secondCaller}, 2, "a.yaml の job call-plan-2: "},
		"id-token を渡さない呼び出し元が誤る":              {map[string]string{"wf/a-good.yaml": gateCallerWorkflow, "wf/b-bad.yaml": strings.Replace(bad, "      id-token: write\n", "", 1)}, 2, "b-bad.yaml の job call-plan: "},
	} {
		t.Run(name+"なら、誤った呼び出し元の理由を拾う", func(t *testing.T) {
			t.Parallel()

			got := callerDelegations(c.sources)["plan.yaml"]
			assert.Equal(t, c.callers, got.callers)
			require.Len(t, got.problems, 1)
			assert.Contains(t, got.problems[0], c.want+"needs に、同じ workflow の中で make infra-code-gate を走らせる job がありません")
		})
	}

	t.Run("workflow が無ければ空", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, callerDelegations(nil))
	})
}

func Test_callerGateProblem(t *testing.T) {
	t.Parallel()

	problem := func(t *testing.T, src string) string {
		t.Helper()
		return callerGateProblem(src, jobOf(t, src, "call-plan"))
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
		"if: の最上位が || で検出の項を持つ":               {callerIf, "    if: ${{ needs.detect-infra-code.result == 'success' || always() }}\n", "needs.detect-infra-code.result == 'success' を置いてください"},
		"&& の後ろに最上位の || を足す":                  {callerIf, "    if: ${{ !cancelled() && needs.detect-infra-code.result == 'success' || always() }}\n", "needs.detect-infra-code.result == 'success' を置いてください"},
		"検出の項の後ろの && の項に最上位の || を足す":          {callerIf, "    if: ${{ needs.detect-infra-code.result == 'success' && !cancelled() || always() }}\n", "needs.detect-infra-code.result == 'success' を置いてください"},
		"検出の項を否定する":                           {callerIf, "    if: ${{ !cancelled() && !(needs.detect-infra-code.result == 'success') }}\n", "needs.detect-infra-code.result == 'success' を置いてください"},
		"検出の項を括弧の中にだけ置く":                      {callerIf, "    if: ${{ !cancelled() && (needs.detect-infra-code.result == 'success') }}\n", "needs.detect-infra-code.result == 'success' を置いてください"},
		"検出の項が無い":                             {callerIf, "    if: ${{ !cancelled() }}\n", "needs.detect-infra-code.result == 'success' を置いてください"},
		"if: の項が needs の検出の job と別の job を名指す": {callerIf, "    if: ${{ !cancelled() && needs.changes.result == 'success' }}\n", "needs.detect-infra-code.result == 'success' を置いてください"},
	} {
		t.Run(name+"なら理由を返す", func(t *testing.T) {
			t.Parallel()

			assert.Contains(t, problem(t, replaced(t, gateCallerWorkflow, c.from, c.to)), c.want)
		})
	}

	// 呼び出し元の if: と needs は YAML の構造から読む。行の検査は字下げの無い空の行で値を切る。
	for name, c := range map[string]struct{ to, want string }{
		"空の行の後ろに || always() を続けたブロックスカラーの if:": {"    if: >-\n      ${{ needs.detect-infra-code.result == 'success'\n\n      || always() }}\n", "if: をブロックスカラーにしないでください"},
		"2つの ${{ }} を字面の && でつないだ if:":          {"    if: ${{ !cancelled() }} && ${{ needs.detect-infra-code.result == 'success' }}\n", "if: を1つの ${{ }} の式にし"},
		"式の外に字面を持つ if:":                         {"    if: ok ${{ needs.detect-infra-code.result == 'success' }}\n", "if: を1つの ${{ }} の式にし"},
		"字面の && の後ろに }} で閉じる検出の項を置いた if:":       {"    if: ${{ always() }} && needs.detect-infra-code.result == 'success' }}\n", "if: を1つの ${{ }} の式にし"},
		"文字列の中の '' の後ろに検出の項を書いた if:":            {"    if: ${{ github.ref == 'a''&& needs.detect-infra-code.result == ''success''' }}\n", "if: を1つの ${{ }} の式にし"},
	} {
		t.Run(name+"なら理由を返す", func(t *testing.T) {
			t.Parallel()

			assert.Contains(t, problem(t, replaced(t, gateCallerWorkflow, callerIf, c.to)), c.want)
		})
	}

	t.Run("文字列の中の '' と || を持つ項を並べた if: は理由なし", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, problem(t, replaced(t, gateCallerWorkflow, callerIf, "    if: ${{ needs.detect-infra-code.result == 'success' && contains('it''s || x', 'y') }}\n")))
	})

	t.Run("needs をブロックの列で書いても読む", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, problem(t, replaced(t, gateCallerWorkflow, "    needs: [changes, detect-infra-code]\n", "    needs:\n      - changes\n      - detect-infra-code\n")))
	})

	for name, c := range map[string]struct{ from, to, want string }{
		"if: を2つ持つ":                  {callerIf, callerIf + callerIf, "if: を2つ持ちます"},
		"needs: を2つ持つ":               {"    needs: [changes, detect-infra-code]\n", "    needs: [changes]\n    needs: [detect-infra-code]\n", "needs: を2つ持ちます"},
		"needs: が mapping":           {"    needs: [changes, detect-infra-code]\n", "    needs:\n      a: b\n", "needs: を名前の列として読めません"},
		"YAML として読めない":               {"      id-token: write\n", "      id-token: write\n    x: [\n", "YAML として読めません"},
		"2つ目の文書を持つ":                  {"permissions:\n", "---\npermissions:\n", "1つの YAML の文書として読めません"},
		"workflow 全体の env: を持つ":      {"permissions:\n  contents: read\n", "permissions:\n  contents: read\nenv:\n  MAKEFLAGS: -n\n", "MAKEFLAGS と MAKEFILES を渡さないでください"},
		"workflow 全体の defaults: を持つ": {"permissions:\n  contents: read\n", "permissions:\n  contents: read\ndefaults:\n  run:\n    working-directory: other\n", "defaults: と env: を置かないでください"},
		"検出の job が GITHUB_ENV に書く":   {detectLine, "      - run: echo X=1 >> \"$GITHUB_ENV\"\n" + detectLine, "GITHUB_PATH と GITHUB_ENV に書かないでください"},
		"workflow 全体で PATH を替える":     {"permissions:\n  contents: read\n", "permissions:\n  contents: read\nenv:\n  PATH: /tmp\n", "PATH を替えないでください"},
	} {
		t.Run(name+"なら理由を返す", func(t *testing.T) {
			t.Parallel()

			assert.Contains(t, problem(t, replaced(t, gateCallerWorkflow, c.from, c.to)), c.want)
		})
	}

	t.Run("検出の job が呼び出し元の workflow に無ければ理由を返す", func(t *testing.T) {
		t.Parallel()

		src := replaced(t, gateCallerWorkflow, "  detect-infra-code:\n    runs-on: ubuntu-24.04\n    permissions:\n      contents: read\n    steps:\n"+detectLine+"\n", "")
		assert.Contains(t, problem(t, src), "make infra-code-gate を走らせる job がありません")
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

	for name, d := range map[string]map[string]delegation{"呼び出し元の表が無い": nil, "別の workflow を呼ぶ job だけが在る": {"other.yaml": {callers: 1}}} {
		t.Run(name+"なら、呼び出し元が無いとして委ねない", func(t *testing.T) {
			t.Parallel()

			ok, why := delegatedGate(job(t, calledPlanWorkflow), info(calledPlanWorkflow, d))
			assert.False(t, ok)
			assert.Equal(t, "この workflow を呼ぶ job がありません", why)
		})
	}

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
		"括弧の中の && と || は切らない":     {"!cancelled() && (x || y && z)", []string{"!cancelled()", "(x || y && z)"}},
		"引用符の中の && と || は切らない":    {"a == '&&' && b != '||'", []string{"a == '&&'", "b != '||'"}},
		"引用符の中の括弧は数えない":           {"a == '(' && b", []string{"a == '('", "b"}},
		"空の式は空の項1つ":               {"", []string{""}},
		"文字列の中の '' の後ろの && は切らない": {"a == 'it''s && x' && b", []string{"a == 'it''s && x'", "b"}},
		"文字列の中の '' の後ろの || は数えない": {"a == 'x''||y' && b", []string{"a == 'x''||y'", "b"}},
		"添字の中の && と || は切らない":     {"m[a && b || c] && d", []string{"m[a && b || c]", "d"}},
		"括弧と添字の入れ子":               {"(m[a && (b)] || c) && d", []string{"(m[a && (b)] || c)", "d"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, ok := topConjuncts(c.expr)
			require.True(t, ok)
			assert.Equal(t, c.want, got)
		})
	}

	for name, expr := range map[string]string{
		"最上位の ||":              "a && b || c",
		"先頭の最上位の ||":           "a || b && c",
		"閉じない括弧":               "a && (b",
		"余る閉じ括弧":               "a) && (b",
		"閉じない引用符":              "a == 'x && b",
		"'' の後ろで閉じない引用符":       "a == 'it''s && b",
		"'' を持つ文字列の後ろの最上位の ||": "a == 'it''s' || b",
		"閉じない添字":               "m[a && b",
		"余る閉じ添字":               "a] && b",
		"括弧と添字の閉じの食い違い":        "(m[a)] && b",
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

	t.Run("添字の中の検出の比較は、最上位の項として数えない", func(t *testing.T) {
		t.Parallel()

		assert.False(t, conjunctRequires("${{ fromJSON('[true]')[a && needs.d.result == 'success' && 0] }}", "d"))
	})

	for name, cond := range map[string]string{
		"${{ }} で包んだ項":             "${{ !cancelled() && needs.d.result == 'success' && (a || b) }}",
		"空白の違う項":                   "${{needs.d.result=='success'   &&  x}}",
		"status の関数と並べた項":          "${{ always() && needs.d.result == 'success' }}",
		"文字列の中の '' と || を持つ項と並べた項": "${{ needs.d.result == 'success' && contains('it''s || x', 'y') }}",
	} {
		t.Run(name+"は満たす", func(t *testing.T) {
			t.Parallel()

			assert.True(t, conjunctRequires(cond, "d"))
		})
	}

	for name, cond := range map[string]string{
		"最上位の || の片側":            "${{ needs.d.result == 'success' || always() }}",
		"&& で結んだ検出の項の後ろの最上位の ||": "${{ needs.d.result == 'success' && x || always() }}",
		"否定":                      "${{ !(needs.d.result == 'success') }}",
		"否定の演算子を前に置く":             "${{ !needs.d.result == 'success' }}",
		"括弧の中だけ":                  "${{ x && (needs.d.result == 'success') }}",
		"別の job の項":               "${{ needs.e.result == 'success' }}",
		"id を接頭辞に持つ別の job":        "${{ needs.d-x.result == 'success' }}",
		"failure との比較":            "${{ needs.d.result == 'failure' }}",
		"!= の比較":                  "${{ needs.d.result != 'success' }}",
		"空":                       "",
		"${{ }} の無い式":             "needs.d.result == 'success'",
		"ブロックの記号を残した式":            ">- ${{ x && needs.d.result == 'success' }}",
		"2つの ${{ }} を字面の && でつなぐ": "${{ x }} && ${{ needs.d.result == 'success' }}",
		"式の後ろに字面の && を置く":         "${{ needs.d.result == 'success' }} && x",
		"式の前に字面を置く":               "ok ${{ needs.d.result == 'success' }}",
		"比較の後ろに同じ項が続く":            "${{ needs.d.result == 'success' == false }}",
		"中に ${{ だけをもう1つ持つ":        "${{ needs.d.result == 'success' && ${{ x }}",
		"字面の && の後ろに }} で閉じる項を置く": "${{ x }} && needs.d.result == 'success' }}",
		"文字列の中の '' の後ろの項":         "${{ github.ref == 'a''&& needs.d.result == ''success''' }}",
	} {
		t.Run(name+"は満たさない", func(t *testing.T) {
			t.Parallel()

			assert.False(t, conjunctRequires(cond, "d"))
		})
	}
}

func Test_callerKeys(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct{ from, to, want string }{
		"jobs: を2つ持ち、後ろの jobs: が正しい呼び出し元を持つ": {"jobs:\n", "jobs:\n  call-plan:\n    runs-on: x\n\njobs:\n", "jobs: をちょうど1つ持つ workflow ではありません"},
		"同じ id の job を2つ持ち、後ろの job が正しい":     {"jobs:\n", "jobs:\n  call-plan:\n    needs: [changes]\n    uses: ./.github/workflows/plan.yaml\n\n", "job call-plan をちょうど1つの mapping として読めません"},
	} {
		t.Run(name+"なら理由を返す", func(t *testing.T) {
			t.Parallel()

			names, _, hasIf, problem := callerKeys(replaced(t, gateCallerWorkflow, c.from, c.to), "call-plan")
			assert.Equal(t, c.want, problem)
			assert.Nil(t, names)
			assert.False(t, hasIf)
		})
	}

	t.Run("needs の名前と if: の値を YAML の構造から返す", func(t *testing.T) {
		t.Parallel()

		names, cond, hasIf, problem := callerKeys(gateCallerWorkflow, "call-plan")
		assert.Empty(t, problem)
		assert.Equal(t, []string{"changes", "detect-infra-code"}, names)
		assert.True(t, hasIf)
		assert.Equal(t, strings.TrimSpace(strings.TrimPrefix(callerIf, "    if:")), cond)
	})

	t.Run("needs が1つの名前でも、if: が無くても読む", func(t *testing.T) {
		t.Parallel()

		src := replaced(t, replaced(t, gateCallerWorkflow, callerIf, ""), "    needs: [changes, detect-infra-code]\n", "    needs: detect-infra-code\n")
		names, cond, hasIf, problem := callerKeys(src, "call-plan")
		assert.Empty(t, problem)
		assert.Equal(t, []string{"detect-infra-code"}, names)
		assert.False(t, hasIf)
		assert.Empty(t, cond)
	})

	t.Run("空の行の後ろへ続くブロックスカラーの if: は行の検査と違う値になるので理由を返す", func(t *testing.T) {
		t.Parallel()

		src := replaced(t, gateCallerWorkflow, callerIf, "    if: |\n      ${{ needs.detect-infra-code.result == 'success'\n\n      || always() }}\n")
		_, _, _, problem := callerKeys(src, "call-plan")
		assert.Contains(t, problem, "if: をブロックスカラーにしないでください")
	})

	for name, c := range map[string]struct {
		src, id, want string
	}{
		"空の文書":                  {"", "call-plan", "workflow を YAML として読めません"},
		"最上位が列":                 {"[]\n", "call-plan", "workflow の最上位が mapping ではありません"},
		"jobs: が無い":             {"on: push\n", "call-plan", "jobs: をちょうど1つ持つ workflow ではありません"},
		"job が無い":               {gateCallerWorkflow, "other", "job other をちょうど1つの mapping として読めません"},
		"job が mapping でない":     {"jobs:\n  call-plan: x\n", "call-plan", "job call-plan をちょうど1つの mapping として読めません"},
		"needs の列に mapping を持つ": {"jobs:\n  call-plan:\n    needs: [{a: b}]\n", "call-plan", "needs: を名前の列として読めません"},
		"if: が mapping":         {"jobs:\n  call-plan:\n    if:\n      a: b\n", "call-plan", "if: をブロックスカラーにしないでください"},
	} {
		t.Run(name+"なら理由を返す", func(t *testing.T) {
			t.Parallel()

			names, _, hasIf, problem := callerKeys(c.src, c.id)
			assert.Contains(t, problem, c.want)
			assert.Nil(t, names)
			assert.False(t, hasIf)
		})
	}
}

func Test_mappingValue(t *testing.T) {
	t.Parallel()

	node := func(t *testing.T, src string) *yaml.Node {
		t.Helper()
		var doc yaml.Node
		require.NoError(t, yaml.Unmarshal([]byte(src), &doc))
		return doc.Content[0]
	}

	t.Run("キーの値と数を返す", func(t *testing.T) {
		t.Parallel()

		v, n := mappingValue(node(t, "a: 1\nb: 2\n"), "b")
		assert.Equal(t, 1, n)
		assert.Equal(t, "2", v.Value)
	})

	t.Run("同じキーが2つなら2件と数える", func(t *testing.T) {
		t.Parallel()

		_, n := mappingValue(node(t, "a: 1\na: 2\n"), "a")
		assert.Equal(t, 2, n)
	})

	t.Run("引用符のキーはデコードした名前で比べる", func(t *testing.T) {
		t.Parallel()

		_, n := mappingValue(node(t, "\"i\\x66\": 1\n"), "if")
		assert.Equal(t, 1, n)
	})

	for name, m := range map[string]*yaml.Node{"nil": nil, "列": {Kind: yaml.SequenceNode}} {
		t.Run(name+"なら0件", func(t *testing.T) {
			t.Parallel()

			v, n := mappingValue(m, "a")
			assert.Nil(t, v)
			assert.Zero(t, n)
		})
	}
}

func Test_singleExpression(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct{ v, want string }{
		"1つの式":           {"${{ a && b }}", "a && b"},
		"前後の空白":          {"  ${{a}} \n", "a"},
		"中身の空の式":         {"${{}}", ""},
		"文字列の中の '' を持つ式": {"${{ a == 'it''s' }}", "a == 'it''s'"},
	} {
		t.Run(name+"は中身を返す", func(t *testing.T) {
			t.Parallel()

			got, ok := singleExpression(c.v)
			require.True(t, ok)
			assert.Equal(t, c.want, got)
		})
	}

	for name, v := range map[string]string{
		"空":             "",
		"${{ }} の無い式":   "a && b",
		"式の前の字面":        "ok ${{ a }}",
		"式の後ろの字面":       "${{ a }} && b",
		"2つの式":          "${{ a }} && ${{ b }}",
		"中に ${{ だけを持つ式": "${{ a && ${{ b }}",
		"中に }} を持つ式":    "${{ a }} && b }}",
		"閉じない式":         "${{ a",
		"始まりと終わりが重なる字面": "${{}",
	} {
		t.Run(name+"なら ok を偽にする", func(t *testing.T) {
			t.Parallel()

			got, ok := singleExpression(v)
			assert.False(t, ok)
			assert.Empty(t, got)
		})
	}
}

func Test_checkInherited(t *testing.T) {
	t.Parallel()

	t.Run("make と道具を替える形が無ければ違反0件", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, checkInherited(lines("permissions:", "  contents: read"), lines("    steps:", "      - run: make infra-code-gate"), formatted))
	})

	for name, c := range map[string]struct {
		preamble, job []string
		want          string
	}{
		"workflow 全体の env: の MAKEFLAGS": {[]string{"env:", "  MAKEFLAGS: -n"}, nil, "MAKEFLAGS と MAKEFILES を渡さないでください"},
		"job の行の MAKEFILES":             {nil, []string{"      MAKEFILES: x.mk"}, "MAKEFLAGS と MAKEFILES を渡さないでください"},
		"job の行の PATH":                  {nil, []string{"      PATH: /tmp"}, "PATH を替えないでください"},
		"job の行の GITHUB_ENV への書き込み":     {nil, []string{"      - run: echo X=1 >> \"$GITHUB_ENV\""}, "GITHUB_PATH と GITHUB_ENV に書かないでください"},
		"workflow 全体の defaults:":        {[]string{"defaults:", "  run:", "    working-directory: x"}, nil, "defaults: と env: を置かないでください"},
		"workflow 全体の env:":             {[]string{"env:", "  X: y"}, nil, "defaults: と env: を置かないでください"},
	} {
		t.Run(name+"は違反", func(t *testing.T) {
			t.Parallel()

			assert.Contains(t, messages(checkInherited(lines(c.preamble...), lines(c.job...), formatted)), c.want)
		})
	}

	t.Run("job の行の env: と defaults: は workflow 全体の規則で見ない", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, checkInherited(nil, lines("    env:", "      X: y"), formatted))
	})

	t.Run("コメントの行は見ない", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, checkInherited(lines("# MAKEFLAGS: -n"), lines("      # PATH: /tmp"), formatted))
	})
}
