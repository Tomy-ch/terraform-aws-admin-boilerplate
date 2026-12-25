package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/checksdecl"
	"scripts/lib/checktriggers"
	"scripts/lib/gomodules"
	"scripts/lib/lintreport"
)

// editorconfig-checker-disable -- raw string の fixture は埋め込んだ YAML の字下げを持つ。撤回: fixture を外部ファイルへ移したとき

// selectJobSrc は、決めた形の選びの job。
const selectJobSrc = `  select:
    runs-on: x
    timeout-minutes: 10
    permissions:
      contents: read
    outputs:
      run: ${{ steps.changes.outputs.run }}
    steps:
      - uses: actions/checkout@x
        with:
          fetch-depth: 0
          persist-credentials: false
      - uses: actions/setup-go@x
        with:
          go-version-file: scripts/go.mod
          cache: true
          cache-dependency-path: scripts/go.sum
      - uses: ./.github/actions/go-modules
        with:
          cache: "false"
      - name: Select
        id: changes
        if: github.event_name == 'pull_request'
        env:
          MERGE_SHA: ${{ github.sha }}
          HEAD_SHA: ${{ github.event.pull_request.head.sha }}
          BASE_REF: ${{ github.base_ref }}
        run: make ci-changes RUNNER_MODE=host
`

const removalSrc = "on:\n  pull_request:\njobs:\n" + selectJobSrc + `  call-r1:
    needs: select
    if: ${{ needs.select.outputs.run == '' || contains(fromJSON(needs.select.outputs.run), 'r1') }}
    permissions:
      contents: read
    uses: ./.github/workflows/r1.yaml
  call-r2:
    needs: select
    if: ${{ needs.select.outputs.run == '' || contains(fromJSON(needs.select.outputs.run), 'r2') }}
    permissions: {}
    uses: ./.github/workflows/r2.yaml
`

const planSrc = "on:\n  pull_request:\njobs:\n" + selectJobSrc + `  detect-infra-code:
    needs: select
    runs-on: x
    steps:
      - run: make -k infra-code-gate RUNNER_MODE=host
  call-p1:
    needs: [select, detect-infra-code]
    if: ${{ needs.detect-infra-code.result == 'success' && (needs.select.outputs.run == '' || contains(fromJSON(needs.select.outputs.run), 'p1')) }}
    permissions:
      contents: read
      id-token: write
    uses: ./.github/workflows/p1.yaml
    secrets:
      TOKEN: ${{ secrets.TOKEN }}
`

// calledR1・calledR2・calledP1 は、[groupDecl] の検査の workflow。
const (
	calledR1 = "on:\n  workflow_call:\njobs:\n  r1:\n    runs-on: x\n    permissions:\n      contents: read\n"
	calledR2 = "on:\n  workflow_call:\npermissions: {}\njobs:\n  r2:\n    runs-on: x\n"
	calledP1 = "on:\n  workflow_call:\n    secrets:\n      TOKEN:\n        required: true\njobs:\n  p1:\n    runs-on: x\n    permissions:\n      contents: read\n      id-token: write\n"
)

// editorconfig-checker-enable

// calledDocs は、[groupDecl] のまとめる workflow が呼ぶ workflow。
func calledDocs(t *testing.T) map[string]wfDoc {
	t.Helper()
	return map[string]wfDoc{"r1.yaml": parsed(t, "wf/r1.yaml", calledR1), "r2.yaml": parsed(t, "wf/r2.yaml", calledR2), "p1.yaml": parsed(t, "wf/p1.yaml", calledP1)}
}

func groupDecl() checksdecl.Decl {
	r1, r2 := declCheck("r1", "r1.yaml", checksdecl.ScopeTree, true), declCheck("r2", "r2.yaml", checksdecl.ScopeTree, true)
	r1.Select, r2.Select = checksdecl.SelectRemoval, checksdecl.SelectRemoval
	p1 := declCheck("p1", "p1.yaml", checksdecl.ScopeChange, true)
	p1.PlanEnv = "dev"
	return checksdecl.Decl{Checks: []checksdecl.Check{r1, declCheck("a", "a.yaml", checksdecl.ScopeTree, true), p1, r2}}
}

// swap は、src の from を to に1度だけ替えます。from が無ければ落とす。
func swap(t *testing.T, src, from, to string) string {
	t.Helper()
	require.Contains(t, src, from)
	return strings.Replace(src, from, to, 1)
}

func Test_checkGroups(t *testing.T) {
	t.Parallel()
	got := checkGroups(groupDecl())
	require.Len(t, got, 2)
	assert.Equal(t, checktriggers.RemovalWorkflow, got[0].file)
	assert.Equal(t, []string{"r1", "r2"}, []string{got[0].checks[0].Name, got[0].checks[1].Name})
	assert.False(t, got[0].detect)
	assert.Equal(t, checktriggers.PlanWorkflow, got[1].file)
	require.Len(t, got[1].checks, 1)
	assert.True(t, got[1].detect, "資格情報を取る plan だけが、検出の成功を待つ")

	prd := declCheck("p2", "p2.yaml", checksdecl.ScopeChange, true)
	prd.PlanEnv = "prd"
	d := groupDecl()
	d.Checks = append(d.Checks, prd)
	plans := checkGroups(d)[1].checks
	require.Len(t, plans, 2, "env の違う plan も、同じ workflow にまとめる")
	assert.Equal(t, []string{"p1", "p2"}, []string{plans[0].Name, plans[1].Name})

	assert.Empty(t, checkGroups(checksdecl.Decl{Checks: []checksdecl.Check{declCheck("a", "a.yaml", checksdecl.ScopeTree, true)}}))
}

func Test_groupFindings(t *testing.T) {
	t.Parallel()
	in := gateInput{decl: groupDecl(), checksPath: "checks.json", workflowsDir: "wf"}
	docs := func(t *testing.T, removal, plan string) map[string]wfDoc {
		t.Helper()
		out := calledDocs(t)
		if removal != "" {
			out[checktriggers.RemovalWorkflow] = parsed(t, "wf/removal-gate.yaml", removal)
		}
		if plan != "" {
			out[checktriggers.PlanWorkflow] = parsed(t, "wf/plan-gate.yaml", plan)
		}
		return out
	}

	t.Run("2つとも決めた形なら違反は無い", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, groupFindings(in, nil, docs(t, removalSrc, planSrc), nil))
	})

	t.Run("workflow が無ければ、起動条件の検査が挙げないものを挙げる", func(t *testing.T) {
		t.Parallel()
		got := groupFindings(in, map[string]checktriggers.Regions{checktriggers.RemovalWorkflow: {}}, docs(t, "", ""), nil)
		require.Len(t, got, 1)
		assert.Equal(t, "wf/plan-gate.yaml", got[0].File)
		assert.Contains(t, got[0].Message, "plan-gate.yaml がありません（checks.json の検査 1 件を呼ぶ workflow です）")
	})

	t.Run("読めなかった workflow は、読めないことの違反に任せる", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, groupFindings(in, nil, docs(t, removalSrc, ""), map[string]bool{checktriggers.PlanWorkflow: true}))
	})

	t.Run("呼び出しと選びの job の両方を見る", func(t *testing.T) {
		t.Parallel()
		src := swap(t, swap(t, removalSrc, "uses: ./.github/workflows/r1.yaml", "uses: ./.github/workflows/r2.yaml"), "make ci-changes", "make ci-other")
		got := messages(groupFindings(in, nil, docs(t, src, planSrc), nil))
		assert.Contains(t, got, "job `call-r1` の uses: は `./.github/workflows/r1.yaml` にします")
		assert.Contains(t, got, "job `select` の 4 番目の step は")
	})
}

func Test_groupJobsFindings(t *testing.T) {
	t.Parallel()
	groups := checkGroups(groupDecl())

	for name, tc := range map[string]struct {
		g    checkGroup
		src  string
		want string
	}{
		"決めた形":               {groups[0], removalSrc, ""},
		"plan の決めた形":         {groups[1], planSrc, ""},
		"ほかの job":            {groups[0], removalSrc + "  extra:\n    runs-on: x\n", "job `extra` を置けません"},
		"宣言に無い検査を呼ぶ job":     {groups[0], removalSrc + "  call-a:\n    uses: ./.github/workflows/a.yaml\n", "job `call-a` を置けません"},
		"取り除きの側の検出の job":     {groups[0], removalSrc + "  detect-infra-code:\n    runs-on: x\n", "job `detect-infra-code` を置けません"},
		"呼ぶ job が欠ける":        {groups[0], strings.Split(removalSrc, "  call-r2:")[0], "job `call-r2` は 1 件必要です（実際: 0）"},
		"plan の検出の job が欠ける": {groups[1], strings.Replace(planSrc, "  detect-infra-code:\n", "  other:\n", 1), "job `detect-infra-code` は 1 件必要です（実際: 0）"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := messages(groupJobsFindings(tc.g, parsed(t, "wf/x.yaml", tc.src), calledDocs(t), "checks.json"))
			if tc.want == "" {
				assert.Empty(t, got)
				return
			}
			assert.Contains(t, got, tc.want)
		})
	}
}

func Test_groupCallFindings(t *testing.T) {
	t.Parallel()
	groups := checkGroups(groupDecl())
	r1If := "    if: ${{ needs.select.outputs.run == '' || contains(fromJSON(needs.select.outputs.run), 'r1') }}\n"
	p1If := "needs.detect-infra-code.result == 'success' && ("

	for name, tc := range map[string]struct {
		g             checkGroup
		src, from, to string
		want          string
	}{
		"needs が無い":         {groups[0], removalSrc, "    needs: select\n    if", "    if", "job `call-r1` の needs: は select だけにします"},
		"余分な needs":         {groups[0], removalSrc, "needs: select\n", "needs: [select, call-r2]\n", "job `call-r1` の needs: は select だけにします"},
		"検出を待たない plan":      {groups[1], planSrc, "[select, detect-infra-code]", "[select]", "job `call-p1` の needs: は select, detect-infra-code だけにします"},
		"if が無い":            {groups[0], removalSrc, r1If, "", "job `call-r1` の if: は"},
		"ほかの検査の名前で選ぶ":       {groups[0], removalSrc, "'r1')", "'r2')", "job `call-r1` の if: は"},
		"選びが空なら走らない":        {groups[0], removalSrc, "needs.select.outputs.run == '' || ", "", "job `call-r1` の if: は"},
		"検出の成功を if に持たない":   {groups[1], planSrc, p1If, "(", "job `call-p1` の if: は"},
		"別の workflow":       {groups[0], removalSrc, "workflows/r1.yaml", "workflows/a.yaml", "job `call-r1` の uses: は `./.github/workflows/r1.yaml` にします"},
		"continue-on-error": {groups[0], removalSrc, r1If, r1If + "    continue-on-error: true\n", "job `call-r1` に continue-on-error: を置けません"},
		"呼ばれる側に無い権限":        {groups[0], removalSrc, "    permissions:\n      contents: read\n    uses", "    permissions:\n      contents: write\n    uses", "job `call-r1` の permissions は"},
		"with":              {groups[0], removalSrc, r1If, r1If + "    with:\n      remove_samples: true\n", "job `call-r1` に with: を置けません"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := groupJobsFindings(tc.g, parsed(t, "wf/x.yaml", swap(t, tc.src, tc.from, tc.to)), calledDocs(t), "checks.json")
			require.Len(t, got, 1)
			assert.Contains(t, got[0].Message, tc.want)
		})
	}
}

func Test_groupGrantFindings(t *testing.T) {
	t.Parallel()

	const (
		read   = "    permissions:\n      contents: read\n"
		noJobs = "on:\n  workflow_call:\njobs: {}\n"
	)
	for name, tc := range map[string]struct{ call, called, want string }{
		"和と同じ権限で、secret を渡さない": {read, calledR1, ""},
		"空の権限": {"    permissions: {}\n", calledR2, ""},
		"宣言した secret を名指しで渡す": {read + "      id-token: write\n    secrets:\n      TOKEN: ${{ secrets.TOKEN }}\n", calledP1, ""},
		"広い権限":                 {read + "      actions: write\n", calledR1, "の permissions は、呼ばれる workflow の job の和（`contents: read`）だけにします"},
		"権限が無い":                {"", calledR2, "の permissions は、呼ばれる workflow の job の和（`{}`）だけにします"},
		"宣言の無い secret":         {read + "    secrets: inherit\n", calledR1, "に secrets: を置けません"},
		"secret を inherit で渡す": {read + "      id-token: write\n    secrets: inherit\n", calledP1, "の secrets は、呼ばれる workflow が宣言する `TOKEN: ${{ secrets.TOKEN }}` だけにします"},
		"secret を渡さない":         {read + "      id-token: write\n", calledP1, "の secrets は、呼ばれる workflow が宣言する"},
		"呼ばれる workflow を読めない":  {read, noJobs, "に渡す権限を、呼ばれる workflow から作れません"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var got []lintreport.Finding
			j := parsed(t, "wf/x.yaml", "on: push\njobs:\n  call-x:\n    uses: y\n"+tc.call).jobs[0]
			groupGrantFindings(j, parsed(t, "wf/y.yaml", tc.called), func(line int, format string, args ...any) {
				got = append(got, lintreport.Finding{Line: line, Message: fmt.Sprintf(format, args...)})
			})
			if tc.want == "" {
				assert.Empty(t, got)
				return
			}
			require.Len(t, got, 1, messages(got))
			assert.Contains(t, got[0].Message, tc.want)
		})
	}
}

func Test_groupCallIf(t *testing.T) {
	t.Parallel()
	c := checksdecl.Check{Name: "x"}
	sel := "needs.select.outputs.run == '' || contains(fromJSON(needs.select.outputs.run), 'x')"
	assert.Equal(t, "${{ "+sel+" }}", groupCallIf(c, []string{checksdecl.SelectJob}))
	assert.Equal(t, "${{ needs.detect-infra-code.result == 'success' && ("+sel+") }}", groupCallIf(c, []string{checksdecl.SelectJob, detectInfraJob}))
}

func Test_selectJobFindings(t *testing.T) {
	t.Parallel()
	find := func(t *testing.T, src string) string {
		t.Helper()
		return messages(selectJobFindings(parsed(t, "wf/x.yaml", src), gomodules.Download{}))
	}

	t.Run("決めた形なら違反は無い", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, find(t, removalSrc))
	})

	// remover:begin
	t.Run("取り除いた後の木でも走る workflow は、そのときに選ばない式だけを置ける", func(t *testing.T) {
		t.Parallel()
		src := swap(t, removalSrc, "  pull_request:\n", "  workflow_call:\n    inputs:\n      remove_samples:\n        type: boolean\n        default: false\n")
		assert.Contains(t, find(t, src), "の 4 番目の step は")
		assert.Empty(t, find(t, swap(t, src, "if: github.event_name == 'pull_request'\n", "if: github.event_name == 'pull_request' && !inputs.remove_samples\n")))
	})
	// remover:end

	t.Run("選びの job が2件なら、実際の件数を挙げる", func(t *testing.T) {
		t.Parallel()
		d := parsed(t, "wf/x.yaml", removalSrc)
		d.jobs = append(d.jobs, d.jobs[0])
		assert.Contains(t, messages(selectJobFindings(d, gomodules.Download{})), "job `select` は 1 件必要です（実際: 2）")
	})

	for name, tc := range map[string]struct{ from, to, want string }{
		"選びの job が無い":     {"  select:\n", "  selects:\n", "job `select` は 1 件必要です（実際: 0）"},
		"最上位の env":        {"on:\n", "env:\n  A: b\non:\n", "最上位に env: を置けません"},
		"最上位の defaults":   {"on:\n", "defaults:\n  run:\n    shell: x\non:\n", "最上位に defaults: を置けません"},
		"if":              {"  select:\n", "  select:\n    if: false\n", "job `select` に if: を置けません"},
		"needs":           {"  select:\n", "  select:\n    needs: call-r1\n", "job `select` に needs: を置けません"},
		"job の env":       {"  select:\n", "  select:\n    env:\n      A: b\n", "job `select` に env: を置けません"},
		"job の defaults":  {"  select:\n", "  select:\n    defaults:\n      run:\n        shell: x\n", "job `select` に defaults: を置けません"},
		"権限が無い":           {"    permissions:\n      contents: read\n", "", "の permissions は `contents: read` だけにします"},
		"広い権限":            {"      contents: read\n", "      contents: write\n", "の permissions は `contents: read` だけにします"},
		"固定した出力":          {"${{ steps.changes.outputs.run }}", "'[]'", "の outputs は `run: ${{ steps.changes.outputs.run }}` だけにします"},
		"余分な出力":           {"      run: ${{ steps", "      x: y\n      run: ${{ steps", "の outputs は"},
		"ほかの commit":      {"          fetch-depth: 0\n", "          ref: main\n          fetch-depth: 0\n", "の 1 番目の step は"},
		"起動を限らない選びの step": {"        if: github.event_name == 'pull_request'\n", "", "の 4 番目の step は"},
		"別の id":           {"id: changes", "id: other", "の 4 番目の step は"},
		"別の env":          {"${{ github.sha }}", "${{ github.event.pull_request.head.sha }}", "の 4 番目の step は"},
	} {
		t.Run(name+"は違反", func(t *testing.T) {
			t.Parallel()
			assert.Contains(t, find(t, swap(t, removalSrc, tc.from, tc.to)), tc.want)
		})
	}
}
