package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
)

const egressSourceStep = "      - name: Source\n        run: make deploy-source-check RUNNER_MODE=host\n"

const egressGateStep = "      - name: Egress\n        env:\n          GH_TOKEN: ${{ github.token }}\n          BASE_REF: ${{ github.base_ref }}\n" +
	"          HEAD_SHA: ${{ github.event.pull_request.head.sha }}\n          PR_NUMBER: ${{ github.event.pull_request.number }}\n" +
	"        run: make promotion-egress-gate RUNNER_MODE=host\n"

const egressOrderStep = "      - name: Order\n        run: make promotion-order-gate RUNNER_MODE=host\n"

const egressLockStep = "      - id: promotion-lock\n        run: make promotion-lock-gate RUNNER_MODE=host\n"

// egressWorkflow は、env の出所の検査の job（permissions の行 perms と steps）を持つ deploy-gate の workflow。
func egressWorkflow(env, perms string, steps ...string) string {
	return "on:\n  pull_request:\njobs:\n  deploy-source-check-" + env + ":\n    runs-on: x\n" + perms + "    steps:\n" + strings.Join(steps, "")
}

const egressPerms = "    permissions:\n      contents: read\n      actions: read\n      pull-requests: read\n"

var egressBranches = branchdecl.Branches{Deploy: []branchdecl.DeployBranch{
	{Branch: "main"},
	{Branch: "develop", Env: "dev"},
	{Branch: "production", Env: "prd", After: []string{"develop"}},
}}

// egressDocs は、develop の gate の workflow を固定し、production の gate の workflow を prd から読んだもの。
func egressDocs(t *testing.T, prd string) map[string]wfDoc {
	t.Helper()
	return map[string]wfDoc{
		"deploy-gate-dev.yaml": parsed(t, "wf/deploy-gate-dev.yaml", egressWorkflow("dev", egressPerms, egressSourceStep, egressGateStep)),
		"deploy-gate-prd.yaml": parsed(t, "wf/deploy-gate-prd.yaml", prd),
	}
}

func Test_egressFindings(t *testing.T) {
	t.Parallel()

	t.Run("env を持つすべての宛先で受付を起動していれば違反なし", func(t *testing.T) {
		t.Parallel()
		docs := egressDocs(t, egressWorkflow("prd", egressPerms, egressSourceStep, egressOrderStep, egressGateStep))
		assert.Empty(t, messages(egressFindings(egressBranches, "wf", docs, nil)))
	})

	t.Run("env を持つデプロイブランチが宣言に1件も無ければ、通さずに違反にする", func(t *testing.T) {
		t.Parallel()
		got := egressFindings(branchdecl.Branches{Deploy: []branchdecl.DeployBranch{{Branch: "main"}}}, "wf", map[string]wfDoc{}, nil)
		require.Len(t, got, 1)
		assert.Equal(t, branchdecl.File, got[0].File)
		assert.Contains(t, got[0].Message, "env を持つデプロイブランチが宣言に1件もありません")
	})

	t.Run("宛先の gate の workflow が無ければ違反", func(t *testing.T) {
		t.Parallel()
		docs := egressDocs(t, egressWorkflow("prd", egressPerms, egressSourceStep, egressGateStep))
		delete(docs, "deploy-gate-prd.yaml")
		got := egressFindings(egressBranches, "wf", docs, nil)
		require.Len(t, got, 1)
		assert.Equal(t, "wf/deploy-gate-prd.yaml", got[0].File)
		assert.Contains(t, got[0].Message, "production は env を持つデプロイブランチですが、deploy-gate-prd.yaml がありません")
	})

	t.Run("読めなかった workflow は、ほかの検査に任せて重ねて報せない", func(t *testing.T) {
		t.Parallel()
		docs := egressDocs(t, egressWorkflow("prd", egressPerms, egressSourceStep, egressGateStep))
		delete(docs, "deploy-gate-prd.yaml")
		assert.Empty(t, egressFindings(egressBranches, "wf", docs, map[string]bool{"deploy-gate-prd.yaml": true}))
	})

	t.Run("先行を名指さない宛先でも受付の step が無ければ違反", func(t *testing.T) {
		t.Parallel()
		docs := egressDocs(t, egressWorkflow("prd", egressPerms, egressSourceStep, egressOrderStep, egressGateStep))
		docs["deploy-gate-dev.yaml"] = parsed(t, "wf/deploy-gate-dev.yaml", egressWorkflow("dev", egressPerms, egressSourceStep))
		got := egressFindings(egressBranches, "wf", docs, nil)
		require.Len(t, got, 1)
		assert.Equal(t, "wf/deploy-gate-dev.yaml", got[0].File)
		assert.Contains(t, got[0].Message, "の step がちょうど1つ要ります（実際: 0）")
	})

	for name, c := range map[string]struct{ src, want string }{
		"受付の step が無い":                  {src: egressWorkflow("prd", egressPerms, egressSourceStep, egressOrderStep), want: "の step がちょうど1つ要ります（実際: 0）"},
		"受付の step が if: の下にある":          {src: egressWorkflow("prd", egressPerms, egressSourceStep, egressOrderStep, strings.Replace(egressGateStep, "        run:", "        if: ${{ always() }}\n        run:", 1)), want: "step に if: を置けません"},
		"受付の step が出所の検査より前":            {src: egressWorkflow("prd", egressPerms, egressGateStep, egressSourceStep, egressOrderStep), want: "`make deploy-source-check RUNNER_MODE=host` の step の後に置いてください"},
		"受付の step が prd の受付より前":         {src: egressWorkflow("prd", egressPerms, egressSourceStep, egressGateStep, egressOrderStep), want: "admin・prd の受付の step の後に置いてください"},
		"受付の step が admin の受付より前":       {src: egressWorkflow("prd", egressPerms, egressSourceStep, egressGateStep, egressLockStep), want: "admin・prd の受付の step の後に置いてください"},
		"job に actions: read が無い":       {src: egressWorkflow("prd", "    permissions:\n      contents: read\n      pull-requests: read\n", egressSourceStep, egressOrderStep, egressGateStep), want: "`actions: read` を置いてください"},
		"job に pull-requests: read が無い": {src: egressWorkflow("prd", "    permissions:\n      contents: read\n      actions: read\n", egressSourceStep, egressOrderStep, egressGateStep), want: "`pull-requests: read` を置いてください"},
		"job が needs: を持つ":              {src: egressWorkflow("prd", egressPerms+"    needs: [x]\n", egressSourceStep, egressOrderStep, egressGateStep), want: "に needs: を置けません"},
		"受付の step の env の値が違う":          {src: egressWorkflow("prd", egressPerms, egressSourceStep, egressOrderStep, strings.Replace(egressGateStep, "${{ github.token }}", "${{ secrets.X }}", 1)), want: "env の `GH_TOKEN` を"},
		"job の id の env が宛先の env と違う":   {src: egressWorkflow("stg", egressPerms, egressSourceStep, egressGateStep), want: "job `deploy-source-check-prd` がありません"},
	} {
		t.Run(name+"なら、宛先の workflow を名指して違反", func(t *testing.T) {
			t.Parallel()
			got := egressFindings(egressBranches, "wf", egressDocs(t, c.src), nil)
			require.NotEmpty(t, got)
			for _, f := range got {
				assert.Equal(t, "wf/deploy-gate-prd.yaml", f.File)
				assert.True(t, strings.HasPrefix(f.Message, "egress の許可の受付（ADR-0603 決定46）: "), f.Message)
			}
			assert.Contains(t, messages(got), c.want)
		})
	}
}
