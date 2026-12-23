package main

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/checksdecl"
)

// pathsWorkflow は、pathsCheck を走らせる workflow の fixture。リポジトリの中の action を呼ばないので、workflow の
// 入力は gate の定義と自身だけになる。
const pathsWorkflow = "on:\n  workflow_call:\njobs:\n  check:\n    runs-on: ubuntu-24.04\n    steps:\n      - run: make repo-settings-check\n"

// pathsCovering は、check と workflow の読む入力をすべて覆う paths。
var pathsCovering = []string{
	".github/settings/**", ".github/dependabot.yml", ".github/workflows/**", ".github/actions/**", "env/**",
	"Makefile", ".makefiles/**", "scripts/repo-settings/**", "scripts/lib/**", "scripts/go.mod", "scripts/go.sum",
}

// writePathsRepo は、検査 name を paths で宣言した checks.json と、その workflow を持つリポジトリを建てます。
func writePathsRepo(t *testing.T, name string, paths []string) string {
	t.Helper()
	root := t.TempDir()
	decl, err := json.Marshal(map[string]any{"checks": []map[string]any{
		{"name": name, "workflow": "repo-settings.yaml", "paths": paths, "scope": "tree", "required": true},
	}})
	require.NoError(t, err)
	writeFile(t, root, checksdecl.File, string(decl))
	writeFile(t, root, ".github/workflows/repo-settings.yaml", pathsWorkflow)
	return root
}

func Test_checkPaths(t *testing.T) {
	t.Parallel()

	t.Run("入力は、読み手の宣言と走査するディレクトリをそれ自身として持つ", func(t *testing.T) {
		t.Parallel()
		for _, in := range checksdecl.PathInputs(branchesFile, environmentsFile, vulnerabilityReportingFile, rulesetsDir+"/",
			labelsFile, checksdecl.File, dependabotFile, workflowsDir+"/", actionsDir+"/", envDir+"/") {
			assert.Contains(t, pathsInputs, in)
		}
	})

	t.Run("paths が check の読む入力をすべて覆えば通る", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, checkPaths(writePathsRepo(t, pathsCheck, pathsCovering)))
	})

	t.Run("paths が空なら常に走るので通る", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, checkPaths(writePathsRepo(t, pathsCheck, []string{})))
	})

	for _, c := range []struct{ drop, input string }{
		{"env/**", envDir + "/"},
		{".github/dependabot.yml", dependabotFile},
		{".github/actions/**", actionsDir + "/"},
		{"scripts/repo-settings/**", "scripts/repo-settings/"},
	} {
		t.Run(c.drop+" を外すと "+c.input+" を名指して失敗する", func(t *testing.T) {
			t.Parallel()
			paths := slices.DeleteFunc(slices.Clone(pathsCovering), func(p string) bool { return p == c.drop })
			err := checkPaths(writePathsRepo(t, pathsCheck, paths))
			require.ErrorIs(t, err, checksdecl.ErrCoverage)
			assert.Contains(t, err.Error(), c.input)
		})
	}

	t.Run("checks.json に検査が無ければ失敗する", func(t *testing.T) {
		t.Parallel()
		err := checkPaths(writePathsRepo(t, "other", pathsCovering))
		require.ErrorIs(t, err, checksdecl.ErrCoverage)
		assert.Contains(t, err.Error(), pathsCheck)
	})
}
