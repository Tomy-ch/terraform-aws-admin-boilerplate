package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"scripts/lib/branchdecl"
	"scripts/lib/checksdecl"
	"scripts/lib/checktriggers"
)

func Test_sharedWorkflowFindings(t *testing.T) {
	t.Parallel()

	t.Run("検査ごとに workflow が別なら違反は無い", func(t *testing.T) {
		t.Parallel()
		d := checksdecl.Decl{Checks: []checksdecl.Check{{Name: "a", Workflow: "a.yaml"}, {Name: "b", Workflow: "b.yaml"}}}
		assert.Empty(t, sharedWorkflowFindings(d, "checks.json"))
	})

	t.Run("同じ workflow を持つ検査を、最初の検査とともに名指す", func(t *testing.T) {
		t.Parallel()
		d := checksdecl.Decl{Checks: []checksdecl.Check{{Name: "a", Workflow: "x.yaml"}, {Name: "b", Workflow: "x.yaml"}, {Name: "c", Workflow: "x.yaml"}}}
		got := sharedWorkflowFindings(d, "checks.json")
		require.Len(t, got, 2)
		assert.Equal(t, "checks.json", got[0].File)
		assert.Contains(t, got[0].Message, "検査 `a` と `b` が同じ workflow `x.yaml`")
		assert.Contains(t, got[1].Message, "検査 `a` と `c` が同じ workflow `x.yaml`")
	})
}

func Test_prStarters(t *testing.T) {
	t.Parallel()

	t.Run("gate の workflow と、宣言の検査の workflow だけを許す", func(t *testing.T) {
		t.Parallel()
		d := checksdecl.Decl{Checks: []checksdecl.Check{{Name: "a", Workflow: "a.yaml"}}}
		assert.Equal(t, map[string]bool{prGateFile: true, "a.yaml": true}, prStarters(d, nil))
	})

	t.Run("起動条件を生成した workflow が在れば、それと gate だけを許す", func(t *testing.T) {
		t.Parallel()
		d := checksdecl.Decl{Checks: []checksdecl.Check{{Name: "a", Workflow: "a.yaml"}}}
		want := map[string]checktriggers.Regions{"removal-gate.yaml": {}}
		assert.Equal(t, map[string]bool{prGateFile: true, "removal-gate.yaml": true}, prStarters(d, want))
	})
}

func Test_prEventOf(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "pull_request_target", prEventOf(wfDoc{file: "wf/pr-gate.yaml"}))
	assert.Equal(t, "pull_request", prEventOf(wfDoc{file: "wf/deploy-gate-dev.yaml"}))
}

func Test_undeclaredStartFindings(t *testing.T) {
	t.Parallel()
	b := branchdecl.Branches{Deploy: []branchdecl.DeployBranch{{Branch: "develop", Env: "dev"}, {Branch: "production", Env: "prd"}}}

	for name, tc := range map[string]struct {
		on   string
		want int
	}{
		"配列の記法の pull_request は起動する":           {on: "on: [push, pull_request]\n", want: 1},
		"値の無い pull_request は起動する":             {on: "on:\n  pull_request:\n", want: 1},
		"pull_request_target も起動する":           {on: "on:\n  pull_request_target:\n", want: 1},
		"2つのイベントはそれぞれ挙げる":                     {on: "on: [pull_request, pull_request_target]\n", want: 2},
		"線の pattern は起動する":                    {on: "on:\n  pull_request:\n    branches: ['release/**']\n", want: 1},
		"デプロイブランチと線が混ざれば起動する":                 {on: "on:\n  pull_request:\n    branches: [develop, 'hotfix/**']\n", want: 1},
		"branches-ignore だけでは起動しないと言えない":      {on: "on:\n  pull_request:\n    branches-ignore: ['release/**']\n", want: 1},
		"空の branches は起動しないと言えない":             {on: "on:\n  pull_request:\n    branches: []\n", want: 1},
		"一覧でない branches は起動しないと言えない":          {on: "on:\n  pull_request:\n    branches: develop\n", want: 1},
		"paths で絞っても起動する":                     {on: "on:\n  pull_request:\n    paths: ['docs/**']\n", want: 1},
		"デプロイブランチの名前だけなら起動しない":                {on: "on:\n  pull_request:\n    branches: [develop, production]\n", want: 0},
		"pull_request_target もデプロイブランチだけなら良い": {on: "on:\n  pull_request_target:\n    branches: [develop]\n", want: 0},
		"ほかのイベントは見ない":                         {on: "on: [push, workflow_dispatch]\n", want: 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d, f := parseWorkflow(Source{File: "wf/x.yaml", Source: tc.on + "jobs:\n  a:\n    runs-on: x\n"})
			require.Nil(t, f)
			got := undeclaredStartFindings([]wfDoc{d}, map[string]bool{"y.yaml": true}, b)
			require.Len(t, got, tc.want)
			for _, g := range got {
				assert.Equal(t, "wf/x.yaml", g.File)
				assert.Contains(t, g.Message, "検査の宣言に無い workflow が、線への Pull Request で起動しえます")
			}
			assert.Empty(t, undeclaredStartFindings([]wfDoc{d}, map[string]bool{"x.yaml": true}, b), "許した workflow は見ない")
		})
	}
}

func Test_deployOnly(t *testing.T) {
	t.Parallel()
	b := branchdecl.Branches{Deploy: []branchdecl.DeployBranch{{Branch: "develop", Env: "dev"}, {Branch: "main"}}}

	for name, tc := range map[string]struct {
		value string
		want  bool
	}{
		"env を持つデプロイブランチの名前だけ":     {value: "branches: [develop]", want: true},
		"env を持たないブランチは数えない":       {value: "branches: [main]", want: false},
		"デプロイブランチに当たる pattern でも偽": {value: "branches: ['dev*']", want: false},
		"項が mapping なら偽":           {value: "branches: [{a: b}]", want: false},
		"branches が無い":             {value: "types: [opened]", want: false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var doc yaml.Node
			require.NoError(t, yaml.Unmarshal([]byte(tc.value), &doc))
			assert.Equal(t, tc.want, deployOnly(doc.Content[0], b))
		})
	}

	t.Run("値の無いイベントは偽", func(t *testing.T) {
		t.Parallel()
		assert.False(t, deployOnly(nil, b))
	})
}
