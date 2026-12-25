package egressgate

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

const sourceStep = "      - name: Source\n        run: make deploy-source-check RUNNER_MODE=host\n"

const lockStep = "      - name: Lock\n        id: promotion-lock\n        run: make promotion-lock-gate RUNNER_MODE=host\n"

const orderStep = "      - name: Order\n        run: make promotion-order-gate RUNNER_MODE=host\n"

const gateStep = "      - name: Egress\n        env:\n          GH_TOKEN: ${{ github.token }}\n          BASE_REF: ${{ github.base_ref }}\n" +
	"          HEAD_SHA: ${{ github.event.pull_request.head.sha }}\n          PR_NUMBER: ${{ github.event.pull_request.number }}\n" +
	"        run: make promotion-egress-gate RUNNER_MODE=host\n"

const perms = "    permissions:\n      contents: read\n      actions: read\n      pull-requests: read\n"

// workflowOf は、env の出所の検査の job（job の直下のキーの行 head と steps）を持つ workflow の本文。
func workflowOf(env, head string, steps ...string) string {
	return "name: G\non: pull_request\njobs:\n  " + JobPrefix + env + ":\n    runs-on: x\n" + head + "    steps:\n" + strings.Join(steps, "")
}

func messages(fs []Finding) string {
	var sb strings.Builder
	for _, f := range fs {
		sb.WriteString(f.Message + "\n")
	}
	return sb.String()
}

func Test_File(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "deploy-gate-dev.yaml", File("dev"))
}

func TestRead(t *testing.T) {
	t.Parallel()

	t.Run("受付を起動する形なら空", func(t *testing.T) {
		t.Parallel()
		got, err := Read([]byte(workflowOf("dev", perms, sourceStep, gateStep)), "dev")
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("YAML として読めなければ ErrSyntax", func(t *testing.T) {
		t.Parallel()
		_, err := Read([]byte("jobs: [\n"), "dev")
		require.ErrorIs(t, err, ErrSyntax)
	})

	t.Run("空の本文は形から外れる", func(t *testing.T) {
		t.Parallel()
		got, err := Read(nil, "dev")
		require.NoError(t, err)
		assert.NotEmpty(t, got)
	})
}

func TestCheck(t *testing.T) {
	t.Parallel()

	node := func(t *testing.T, src string) *yaml.Node {
		t.Helper()
		var doc yaml.Node
		require.NoError(t, yaml.Unmarshal([]byte(src), &doc))
		return doc.Content[0]
	}
	t.Run("env の job を探して判定する", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, Check(node(t, workflowOf("dev", perms, sourceStep, gateStep)), "dev"))
	})

	t.Run("別の env の job しか無ければ外れる", func(t *testing.T) {
		t.Parallel()
		got := Check(node(t, workflowOf("stg", perms, sourceStep, gateStep)), "dev")
		assert.Contains(t, messages(got), "job `deploy-source-check-dev` がありません")
	})
}

func TestCheckJob(t *testing.T) {
	t.Parallel()

	ok := map[string]string{
		"出所の検査の後に受付":                           workflowOf("dev", perms, sourceStep, gateStep),
		"admin の受付の後に受付":                       workflowOf("dev", perms, sourceStep, lockStep, gateStep),
		"prd の受付の後に受付":                         workflowOf("dev", perms, sourceStep, orderStep, gateStep),
		"受付の step の env の値の前後の空白は問わない":         workflowOf("dev", perms, sourceStep, strings.Replace(gateStep, "${{ github.token }}", "'  ${{ github.token }}  '", 1)),
		"flow 記法の permissions の actions: read": workflowOf("dev", "    permissions: {contents: read, actions: read, pull-requests: read}\n", sourceStep, gateStep),
	}
	for name, src := range ok {
		t.Run(name+"なら空", func(t *testing.T) {
			t.Parallel()
			got, err := Read([]byte(src), "dev")
			require.NoError(t, err)
			assert.Empty(t, got, messages(got))
		})
	}

	bad := map[string]struct{ src, want string }{
		"受付の step が無い":                                    {src: workflowOf("dev", perms, sourceStep), want: "ちょうど1つ要ります（実際: 0）"},
		"受付の step が2つ":                                    {src: workflowOf("dev", perms, sourceStep, gateStep, gateStep), want: "ちょうど1つ要ります（実際: 2）"},
		"受付の step が出所の検査より前":                              {src: workflowOf("dev", perms, gateStep, sourceStep), want: "の step の後に置いてください"},
		"出所の検査が無い":                                        {src: workflowOf("dev", perms, gateStep), want: "`make deploy-source-check RUNNER_MODE=host` の step の後に置いてください"},
		"受付の step が admin の受付より前":                         {src: workflowOf("dev", perms, sourceStep, gateStep, lockStep), want: "admin・prd の受付の step の後に置いてください"},
		"受付の step が prd の受付より前":                           {src: workflowOf("dev", perms, sourceStep, gateStep, orderStep), want: "admin・prd の受付の step の後に置いてください"},
		"受付の step が if: を持つ":                              {src: workflowOf("dev", perms, sourceStep, strings.Replace(gateStep, "        run:", "        if: false\n        run:", 1)), want: "step に if: を置けません"},
		"受付の step が continue-on-error を持つ":                {src: workflowOf("dev", perms, sourceStep, strings.Replace(gateStep, "        run:", "        continue-on-error: true\n        run:", 1)), want: "step に continue-on-error: を置けません"},
		"job が if: を持つ":                                   {src: workflowOf("dev", perms+"    if: false\n", sourceStep, gateStep), want: "に if: を置けません"},
		"job が continue-on-error を持つ":                     {src: workflowOf("dev", perms+"    continue-on-error: true\n", sourceStep, gateStep), want: "に continue-on-error: を置けません"},
		"job が needs: を持つ":                                {src: workflowOf("dev", perms+"    needs: [x]\n", sourceStep, gateStep), want: "に needs: を置けません"},
		"actions: read が無い":                               {src: workflowOf("dev", "    permissions:\n      contents: read\n      pull-requests: read\n", sourceStep, gateStep), want: "`actions: read` を置いてください"},
		"pull-requests: read が無い":                         {src: workflowOf("dev", "    permissions:\n      contents: read\n      actions: read\n", sourceStep, gateStep), want: "`pull-requests: read` を置いてください"},
		"pull-requests が read でない":                        {src: workflowOf("dev", "    permissions:\n      contents: read\n      actions: read\n      pull-requests: write\n", sourceStep, gateStep), want: "`pull-requests: read` を置いてください"},
		"actions が read でない":                              {src: workflowOf("dev", "    permissions:\n      contents: read\n      actions: write\n      pull-requests: read\n", sourceStep, gateStep), want: "`actions: read` を置いてください"},
		"permissions が無い":                                 {src: workflowOf("dev", "", sourceStep, gateStep), want: "`actions: read` を置いてください"},
		"env の値が違う":                                       {src: workflowOf("dev", perms, sourceStep, strings.Replace(gateStep, "${{ github.base_ref }}", "develop", 1)), want: "env の `BASE_REF` を"},
		"env の名前が欠ける":                                     {src: workflowOf("dev", perms, sourceStep, strings.Replace(gateStep, "          PR_NUMBER: ${{ github.event.pull_request.number }}\n", "", 1)), want: "env の `PR_NUMBER` を"},
		"env に余分な名前":                                      {src: workflowOf("dev", perms, sourceStep, strings.Replace(gateStep, "        env:\n", "        env:\n          MAKEFLAGS: -n\n", 1)), want: "env に `MAKEFLAGS` を置けません"},
		"受付の入口に引数を足した run":                                {src: workflowOf("dev", perms, sourceStep, strings.Replace(gateStep, "RUNNER_MODE=host\n", "RUNNER_MODE=host X=1\n", 1)), want: "ちょうど1つ要ります（実際: 0）"},
		"job にマージキー":                                      {src: "x: &a\n  if: false\nname: G\njobs:\n  " + JobPrefix + "dev:\n    <<: *a\n    runs-on: x\n" + perms + "    steps:\n" + sourceStep + gateStep, want: "マージキーか別名"},
		"steps が無い":                                       {src: "jobs:\n  " + JobPrefix + "dev:\n    runs-on: x\n" + perms, want: "steps の一覧がありません"},
		"受付の step の後に別の step":                             {src: workflowOf("dev", perms, sourceStep, gateStep, "      - name: Upload\n        run: echo x\n"), want: "job の最後の step に置いてください"},
		"受付の step の env に同じ名前が2つ":                         {src: workflowOf("dev", perms, sourceStep, strings.Replace(gateStep, "        env:\n", "        env:\n          BASE_REF: develop\n", 1)), want: "同じキーが2つあります"},
		"job に同じキーが2つ":                                    {src: workflowOf("dev", perms+"    permissions:\n      actions: write\n", sourceStep, gateStep), want: "同じキーが2つあります"},
		"job に別名のないマージキー":                                 {src: workflowOf("dev", perms+"    <<: {if: false}\n", sourceStep, gateStep), want: "マージキーか別名"},
		"flow 記法の permissions の actions が read でない":       {src: workflowOf("dev", "    permissions: {contents: read, actions: write, pull-requests: read}\n", sourceStep, gateStep), want: "`actions: read` を置いてください"},
		"flow 記法の permissions の pull-requests が read でない": {src: workflowOf("dev", "    permissions: {contents: read, actions: read, pull-requests: write}\n", sourceStep, gateStep), want: "`pull-requests: read` を置いてください"},
		"job が mapping でない":                               {src: "jobs:\n  " + JobPrefix + "dev: x\n", want: "mapping ではありません"},
	}
	for name, c := range bad {
		t.Run(name+"なら外れる", func(t *testing.T) {
			t.Parallel()
			got, err := Read([]byte(c.src), "dev")
			require.NoError(t, err)
			require.NotEmpty(t, got)
			assert.Contains(t, messages(got), c.want)
			for _, f := range got {
				assert.Positive(t, f.Line)
			}
		})
	}
}

func Test_stepFindings(t *testing.T) {
	t.Parallel()

	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(strings.ReplaceAll(gateStep, "      ", "")), &doc))
	assert.Empty(t, stepFindings(doc.Content[0].Content[0], 1))
	require.NoError(t, yaml.Unmarshal([]byte("- run: make promotion-egress-gate RUNNER_MODE=host\n  shell: bash\n"), &doc))
	got := stepFindings(doc.Content[0].Content[0], 1)
	assert.Contains(t, messages(got), "step に shell: を置けません")
	assert.Contains(t, messages(got), "env の `GH_TOKEN` を")
}

// nodeOf は、本文 body の YAML の最上位の node を返します。
func nodeOf(t *testing.T, body string) *yaml.Node {
	t.Helper()
	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(body), &doc))
	return doc.Content[0]
}

// stepsOf は、step の行（workflowOf と同じ字下げ）を並べた steps の一覧の node を返します。
func stepsOf(t *testing.T, steps ...string) *yaml.Node {
	t.Helper()
	return nodeOf(t, strings.ReplaceAll("\n"+strings.Join(steps, ""), "\n      ", "\n"))
}

func Test_jobKeyFindings(t *testing.T) {
	t.Parallel()

	t.Run("permissions が揃い、skip を招くキーが無ければ空", func(t *testing.T) {
		t.Parallel()
		job := nodeOf(t, "permissions:\n  actions: read\n  pull-requests: read\n")
		assert.Empty(t, jobKeyFindings(job, 7, "j"))
	})

	t.Run("needs: と、欠けた permissions を挙げる", func(t *testing.T) {
		t.Parallel()
		job := nodeOf(t, "needs: x\npermissions:\n  actions: write\n")
		want := []Finding{
			{Line: 1, Message: "job `j` に needs: を置けません。job ごと skip されるか失敗が無視され、受付を走らせないまま required を満たします"},
			{Line: 7, Message: "job `j` の permissions に `actions: read` を置いてください。受付が宛先の先頭の apply の run と job を読みます"},
			{Line: 7, Message: "job `j` の permissions に `pull-requests: read` を置いてください。受付が宛先の open な Pull Request を読みます"},
		}
		assert.Equal(t, want, jobKeyFindings(job, 7, "j"))
	})
}

func Test_stepPositions(t *testing.T) {
	t.Parallel()

	t.Run("最初の出所の検査、最後の admin・prd の受付、受付の位置を返す", func(t *testing.T) {
		t.Parallel()
		source, lastPrior, gates := stepPositions(stepsOf(t, lockStep, sourceStep, sourceStep, orderStep, gateStep, gateStep))
		assert.Equal(t, 1, source)
		assert.Equal(t, 3, lastPrior)
		assert.Equal(t, []int{4, 5}, gates)
	})

	t.Run("どれも無ければ -1 と空", func(t *testing.T) {
		t.Parallel()
		source, lastPrior, gates := stepPositions(stepsOf(t, "      - run: echo\n"))
		assert.Equal(t, -1, source)
		assert.Equal(t, -1, lastPrior)
		assert.Empty(t, gates)
	})
}

func Test_gateFindings(t *testing.T) {
	t.Parallel()

	t.Run("出所の検査と受付の後の最後の step なら空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, gateFindings(stepsOf(t, sourceStep, lockStep, gateStep), []int{2}, 0, 1))
	})

	t.Run("出所の検査より前、admin・prd の受付より前、最後でない受付を挙げる", func(t *testing.T) {
		t.Parallel()
		want := []Finding{
			{Line: 8, Message: "`make promotion-egress-gate RUNNER_MODE=host` の step は、`make deploy-source-check RUNNER_MODE=host` の step の後に置いてください"},
			{Line: 8, Message: "`make promotion-egress-gate RUNNER_MODE=host` の step は、同じ job の admin・prd の受付の step の後に置いてください"},
			{Line: 8, Message: "`make promotion-egress-gate RUNNER_MODE=host` の step は、job の最後の step に置いてください。失敗したとき、後ろの step（受付の記録の upload など）が走りません"},
		}
		assert.Equal(t, want, gateFindings(stepsOf(t, gateStep, sourceStep, lockStep), []int{0}, 1, 2))
	})

	t.Run("出所の検査が無ければ挙げる", func(t *testing.T) {
		t.Parallel()
		want := []Finding{
			{Line: 8, Message: "`make promotion-egress-gate RUNNER_MODE=host` の step は、`make deploy-source-check RUNNER_MODE=host` の step の後に置いてください"},
		}
		assert.Equal(t, want, gateFindings(stepsOf(t, gateStep), []int{0}, -1, -1))
	})

	t.Run("受付が2つなら、受付の順にそれぞれの診断を返す", func(t *testing.T) {
		t.Parallel()
		badGate := "      - name: Egress2\n        env:\n          GH_TOKEN: x\n          BASE_REF: ${{ github.base_ref }}\n" +
			"          HEAD_SHA: ${{ github.event.pull_request.head.sha }}\n          PR_NUMBER: ${{ github.event.pull_request.number }}\n" +
			"          EXTRA: y\n        run: make promotion-egress-gate RUNNER_MODE=host\n"
		want := []Finding{
			{Line: 10, Message: "`make promotion-egress-gate RUNNER_MODE=host` の step は、job の最後の step に置いてください。失敗したとき、後ろの step（受付の記録の upload など）が走りません"},
			{Line: 18, Message: "`make promotion-egress-gate RUNNER_MODE=host` の step の env の `GH_TOKEN` を `${{ github.token }}` にしてください"},
			{Line: 17, Message: "`make promotion-egress-gate RUNNER_MODE=host` の step の env に `EXTRA` を置けません。make の振る舞いを替えます"},
		}
		assert.Equal(t, want, gateFindings(stepsOf(t, sourceStep, gateStep, badGate), []int{1, 2}, 0, -1))
	})
}

func Test_opaque(t *testing.T) {
	t.Parallel()

	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("a: &x {b: 1}\nc: *x\n"), &doc))
	assert.Equal(t, 2, opaque(doc.Content[0]))
	require.NoError(t, yaml.Unmarshal([]byte("a: 1\n"), &doc))
	assert.Zero(t, opaque(doc.Content[0]))
}

func Test_duplicated(t *testing.T) {
	t.Parallel()

	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("a:\n  b: 1\n  c: 2\n  b: 3\n"), &doc))
	assert.Equal(t, 4, duplicated(doc.Content[0]))
	require.NoError(t, yaml.Unmarshal([]byte("a:\n  b: 1\nc:\n  b: 2\n"), &doc))
	assert.Zero(t, duplicated(doc.Content[0]), "別の mapping の同じキーは重複ではない")
}

func Test_runOf(t *testing.T) {
	t.Parallel()

	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("- run: \"  make x  \"\n- run: [1]\n- name: n\n"), &doc))
	steps := doc.Content[0].Content
	assert.Equal(t, "make x", runOf(steps[0]))
	assert.Empty(t, runOf(steps[1]))
	assert.Empty(t, runOf(steps[2]))
}

func Test_lookup(t *testing.T) {
	t.Parallel()

	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("a: b\nl: [1]\n"), &doc))
	k, v := lookup(doc.Content[0], "a")
	assert.Equal(t, 1, k.Line)
	assert.Equal(t, "b", v.Value)
	k, v = lookup(doc.Content[0], "x")
	assert.Nil(t, k)
	assert.Nil(t, v)
	_, v = lookup(value(doc.Content[0], "l"), "a")
	assert.Nil(t, v)
}

func Test_value(t *testing.T) {
	t.Parallel()

	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("a: b\n"), &doc))
	assert.Equal(t, "b", value(doc.Content[0], "a").Value)
	assert.Nil(t, value(nil, "a"))
}
