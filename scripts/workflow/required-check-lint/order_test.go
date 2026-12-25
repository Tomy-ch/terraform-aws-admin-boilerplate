package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/branchdecl"
)

// orderWorkflow は、受付の配線がそろった deploy-gate-prd.yaml。
var orderWorkflow = strings.Join([]string{
	"on:",
	"  pull_request:",
	"    branches: [production]",
	"jobs:",
	"  deploy-source-check-prd:",
	"    permissions:",
	"      contents: read",
	"      actions: read",
	"      pull-requests: read",
	"    steps:",
	"      - uses: actions/checkout@x",
	"      - name: Source",
	"        run: make deploy-source-check RUNNER_MODE=host",
	"      - name: Order",
	"        env:",
	"          GH_TOKEN: ${{ github.token }}",
	"          BASE_REF: ${{ github.base_ref }}",
	"          HEAD_SHA: ${{ github.event.pull_request.head.sha }}",
	"          PR_NUMBER: ${{ github.event.pull_request.number }}",
	"        run: make promotion-order-gate RUNNER_MODE=host",
	"      - name: Egress",
	"        env:",
	"          GH_TOKEN: ${{ github.token }}",
	"          BASE_REF: ${{ github.base_ref }}",
	"          HEAD_SHA: ${{ github.event.pull_request.head.sha }}",
	"          PR_NUMBER: ${{ github.event.pull_request.number }}",
	"        run: make promotion-egress-gate RUNNER_MODE=host",
	"",
}, "\n")

const orderFile = "deploy-gate-prd.yaml"

// orderBranches は、production（env prd）が develop と staging を先行に名指す宣言。
var orderBranches = branchdecl.Branches{Deploy: []branchdecl.DeployBranch{
	{Branch: "develop", Env: "dev"},
	{Branch: "staging", Env: "stg"},
	{Branch: "production", Env: "prd", After: []string{"develop", "staging"}},
}}

func orderDocs(t *testing.T, src string) map[string]wfDoc {
	t.Helper()
	return map[string]wfDoc{orderFile: parsed(t, "wf/"+orderFile, src)}
}

func Test_orderFindings(t *testing.T) {
	t.Parallel()

	t.Run("受付の配線がそろっていれば違反なし", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, messages(orderFindings(orderBranches, "wf", orderDocs(t, orderWorkflow), nil)))
	})

	t.Run("after を持つ宛先が無ければ、workflow が無くても違反なし", func(t *testing.T) {
		t.Parallel()
		b := branchdecl.Branches{Deploy: []branchdecl.DeployBranch{{Branch: "production", Env: "prd"}}}
		assert.Empty(t, orderFindings(b, "wf", map[string]wfDoc{}, nil))
	})

	t.Run("after を持つ宛先の gate の workflow が無ければ落ちる", func(t *testing.T) {
		t.Parallel()
		got := orderFindings(orderBranches, "wf", map[string]wfDoc{}, nil)
		require.Len(t, got, 1)
		assert.Equal(t, "wf/"+orderFile, got[0].File)
		assert.Contains(t, got[0].Message, "production は先行を名指しますが、deploy-gate-prd.yaml がありません")
	})

	t.Run("読めなかった workflow は、ほかの検査に任せて重ねて報せない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, orderFindings(orderBranches, "wf", map[string]wfDoc{}, map[string]bool{orderFile: true}))
	})

	t.Run("宛先の env から workflow と job の名前を導く", func(t *testing.T) {
		t.Parallel()
		b := branchdecl.Branches{Deploy: []branchdecl.DeployBranch{{Branch: "main", Env: "x", After: []string{"a"}}}}
		src := strings.ReplaceAll(orderWorkflow, "deploy-source-check-prd", "deploy-source-check-x")
		assert.Empty(t, messages(orderFindings(b, "wf", map[string]wfDoc{"deploy-gate-x.yaml": parsed(t, "wf/deploy-gate-x.yaml", src)}, nil)))
		assert.Contains(t, messages(orderFindings(b, "wf", orderDocs(t, orderWorkflow), nil)), "deploy-gate-x.yaml がありません")
	})

	t.Run("出所の検査の job に steps が無いか一覧でなければ落ちる", func(t *testing.T) {
		t.Parallel()
		for _, steps := range []string{"", "    steps: x\n"} {
			src := "on:\n  pull_request:\njobs:\n  deploy-source-check-prd:\n    permissions:\n      actions: read\n" + steps
			got := orderFindings(orderBranches, "wf", orderDocs(t, src), nil)
			require.Len(t, got, 1, steps)
			assert.Contains(t, got[0].Message, "job `deploy-source-check-prd` に steps の一覧がありません")
		}
	})

	for name, c := range map[string]struct{ from, to, want string }{
		"出所の検査の job が無い": {
			from: "  deploy-source-check-prd:\n", to: "  deploy-source-check-other:\n", want: "job `deploy-source-check-prd` がありません",
		},
		"actions の読み取りが無い": {
			from: "      actions: read\n", to: "", want: "`actions: read` を置いてください",
		},
		"actions が read でない": {
			from: "      actions: read\n", to: "      actions: write\n", want: "`actions: read` を置いてください",
		},
		"受付の step が無い": {
			from: "        run: make promotion-order-gate RUNNER_MODE=host\n", to: "        run: make other RUNNER_MODE=host\n", want: "ちょうど1つ要ります（実際: 0）",
		},
		"受付の step が2つある": {
			from: "        run: make promotion-order-gate RUNNER_MODE=host\n", to: "        run: make promotion-order-gate RUNNER_MODE=host\n      - run: make promotion-order-gate RUNNER_MODE=host\n", want: "ちょうど1つ要ります（実際: 2）",
		},
		"受付の step が出所の検査より前にある": {
			from: "      - name: Source\n        run: make deploy-source-check RUNNER_MODE=host\n", to: "      - run: make promotion-order-gate RUNNER_MODE=host\n      - name: Source\n        run: make deploy-source-check RUNNER_MODE=host\n", want: "の step の後に置いてください",
		},
		"出所の検査の step が無い": {
			from: "        run: make deploy-source-check RUNNER_MODE=host\n", to: "        run: make other RUNNER_MODE=host\n", want: "の step の後に置いてください",
		},
		"受付の step に if: を置く": {
			from: "      - name: Order\n", to: "      - name: Order\n        if: false\n", want: "if: を置けません",
		},
		"受付の step に continue-on-error: を置く": {
			from: "      - name: Order\n", to: "      - name: Order\n        continue-on-error: true\n", want: "continue-on-error: を置けません",
		},
		"GH_TOKEN が無い": {
			from: "          GH_TOKEN: ${{ github.token }}\n", to: "", want: "env の `GH_TOKEN` を `${{ github.token }}` にしてください",
		},
		"BASE_REF が別の値": {
			from: "BASE_REF: ${{ github.base_ref }}", to: "BASE_REF: develop", want: "env の `BASE_REF` を",
		},
		"HEAD_SHA が base の sha": {
			from: "HEAD_SHA: ${{ github.event.pull_request.head.sha }}", to: "HEAD_SHA: ${{ github.event.pull_request.base.sha }}", want: "env の `HEAD_SHA` を",
		},
		"PR_NUMBER が無い": {
			from: "          PR_NUMBER: ${{ github.event.pull_request.number }}\n", to: "", want: "env の `PR_NUMBER` を",
		},
		"受付の step に shell: を置く": {
			from: "      - name: Order\n", to: "      - name: Order\n        shell: bash\n", want: "shell: を置けません",
		},
		"受付の step に working-directory: を置く": {
			from: "      - name: Order\n", to: "      - name: Order\n        working-directory: x\n", want: "working-directory: を置けません",
		},
		"受付の step の env に MAKEFLAGS を足す": {
			from: "          GH_TOKEN: ${{ github.token }}\n", to: "          GH_TOKEN: ${{ github.token }}\n          MAKEFLAGS: -n\n", want: "env に `MAKEFLAGS` を置けません",
		},
		"env が無い": {
			from: "        env:\n          GH_TOKEN: ${{ github.token }}\n          BASE_REF: ${{ github.base_ref }}\n          HEAD_SHA: ${{ github.event.pull_request.head.sha }}\n          PR_NUMBER: ${{ github.event.pull_request.number }}\n", to: "", want: "env の `GH_TOKEN` を",
		},
	} {
		t.Run(name+"と落ちる", func(t *testing.T) {
			t.Parallel()
			require.Contains(t, orderWorkflow, c.from)
			got := orderFindings(orderBranches, "wf", orderDocs(t, strings.Replace(orderWorkflow, c.from, c.to, 1)), nil)
			assert.Contains(t, messages(got), c.want)
		})
	}
}

func Test_orderStepFindings(t *testing.T) {
	t.Parallel()

	collect := func(t *testing.T, src string) []string {
		t.Helper()
		d := parsed(t, "wf/"+orderFile, src)
		require.Len(t, d.jobs, 1)
		var got []string
		orderStepFindings(d.jobs[0], func(_ int, format string, args ...any) { got = append(got, fmt.Sprintf(format, args...)) })
		return got
	}

	t.Run("出所の検査の後に、決まった env の受付の step が1つあれば違反なし", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, collect(t, orderWorkflow))
	})

	t.Run("受付の step の後に出所の検査があっても、前に無ければ落ちる", func(t *testing.T) {
		t.Parallel()
		src := strings.Replace(orderWorkflow, "      - name: Source\n        run: make deploy-source-check RUNNER_MODE=host\n", "", 1) + "      - run: make deploy-source-check RUNNER_MODE=host\n"
		got := collect(t, src)
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "の step の後に置いてください")
	})

	t.Run("受付の step に id を置いても違反にしない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, collect(t, strings.Replace(orderWorkflow, "      - name: Order\n", "      - name: Order\n        id: order\n", 1)))
	})

	t.Run("env が mapping でなければ GH_TOKEN・BASE_REF・HEAD_SHA・PR_NUMBER の欠けを各1件報せる", func(t *testing.T) {
		t.Parallel()
		src := strings.Replace(orderWorkflow, "        env:\n          GH_TOKEN: ${{ github.token }}\n          BASE_REF: ${{ github.base_ref }}\n          HEAD_SHA: ${{ github.event.pull_request.head.sha }}\n          PR_NUMBER: ${{ github.event.pull_request.number }}\n", "        env: ${{ fromJSON(x) }}\n", 1)
		got := collect(t, src)
		require.Len(t, got, 4)
		for i, name := range []string{"GH_TOKEN", "BASE_REF", "HEAD_SHA", "PR_NUMBER"} {
			assert.Contains(t, got[i], "env の `"+name+"` を")
		}
	})

	t.Run("run が文字列でない step は数えない", func(t *testing.T) {
		t.Parallel()
		src := strings.Replace(orderWorkflow, "        run: make promotion-order-gate RUNNER_MODE=host\n", "        run: [make, promotion-order-gate]\n", 1)
		assert.Contains(t, strings.Join(collect(t, src), "\n"), "（実際: 0）")
	})
}

func Test_lastJob(t *testing.T) {
	t.Parallel()

	d := wfDoc{jobs: []wfJob{{id: "a", line: 1}, {id: "b", line: 2}, {id: "a", line: 3}}}
	t.Run("同じ id の job のうち最後のものを返す", func(t *testing.T) {
		t.Parallel()
		j := lastJob(d, "a")
		require.NotNil(t, j)
		assert.Equal(t, 3, j.line)
	})

	t.Run("無ければ nil", func(t *testing.T) {
		t.Parallel()
		assert.Nil(t, lastJob(d, "c"))
	})
}

func Test_orderPermFindings(t *testing.T) {
	t.Parallel()

	for name, src := range map[string]string{
		"actions が無い":       "permissions:\n  contents: read\n",
		"actions が write":   "permissions:\n  actions: write\n",
		"permissions がスカラー": "permissions: read-all\n",
		"permissions が無い":   "runs-on: x\n",
	} {
		t.Run(name+"なら違反", func(t *testing.T) {
			t.Parallel()
			add, got := recordAdd()
			orderPermFindings(jobNode(t, src), add)
			assert.Equal(t, []string{"job `j` の permissions に `actions: read` を置いてください。受付が先行の apply の run と job を読みます"}, *got)
		})
	}

	t.Run("actions: read があれば違反なし", func(t *testing.T) {
		t.Parallel()
		add, got := recordAdd()
		orderPermFindings(jobNode(t, "permissions:\n  actions: read\n"), add)
		assert.Empty(t, *got)
	})
}

// orderStep は、決まった env を持つ受付の step の本体。
const orderStep = "name: Order\nenv:\n  GH_TOKEN: ${{ github.token }}\n  BASE_REF: ${{ github.base_ref }}\n  HEAD_SHA: ${{ github.event.pull_request.head.sha }}\n  PR_NUMBER: ${{ github.event.pull_request.number }}\nrun: make promotion-order-gate RUNNER_MODE=host\n"

func Test_orderRunStepFindings(t *testing.T) {
	t.Parallel()

	check := func(t *testing.T, src string, afterSource bool) []string {
		t.Helper()
		st := yamlNode(t, src)
		_, r := lookup(st, "run")
		add, got := recordAdd()
		orderRunStepFindings(st, r, afterSource, add)
		return *got
	}

	t.Run("出所の検査の後の決まった形なら違反なし", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, check(t, orderStep, true))
	})

	t.Run("出所の検査の前にあれば違反", func(t *testing.T) {
		t.Parallel()
		got := check(t, orderStep, false)
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "の step の後に置いてください")
	})

	t.Run("置けないキーと env の違いを報せる", func(t *testing.T) {
		t.Parallel()
		got := check(t, "shell: bash\n"+strings.Replace(orderStep, "BASE_REF: ${{ github.base_ref }}", "BASE_REF: main", 1), true)
		require.Len(t, got, 2)
		assert.Contains(t, got[0], "の step に shell: を置けません")
		assert.Contains(t, got[1], "env の `BASE_REF` を")
	})
}

func Test_orderEnvFindings(t *testing.T) {
	t.Parallel()

	check := func(t *testing.T, src string) []string {
		t.Helper()
		st := yamlNode(t, src)
		_, r := lookup(st, "run")
		add, got := recordAdd()
		orderEnvFindings(st, r, add)
		return *got
	}

	t.Run("決まった env なら違反なし", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, check(t, orderStep))
	})

	t.Run("env が無ければ、名前ごとに欠けを報せる", func(t *testing.T) {
		t.Parallel()
		got := check(t, "run: make promotion-order-gate RUNNER_MODE=host\n")
		require.Len(t, got, 4)
		for i, name := range []string{"GH_TOKEN", "BASE_REF", "HEAD_SHA", "PR_NUMBER"} {
			assert.Contains(t, got[i], "env の `"+name+"` を")
		}
	})

	t.Run("余分な名前を報せる", func(t *testing.T) {
		t.Parallel()
		got := check(t, strings.Replace(orderStep, "env:\n", "env:\n  MAKEFLAGS: -n\n", 1))
		assert.Equal(t, []string{"`make promotion-order-gate RUNNER_MODE=host` の step の env に `MAKEFLAGS` を置けません。make の振る舞いを替えます"}, got)
	})
}
