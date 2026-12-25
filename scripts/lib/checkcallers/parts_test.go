package checkcallers

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/checksdecl"
)

func TestRender_parts(t *testing.T) {
	t.Parallel()
	d := checksdecl.Decl{Checks: []checksdecl.Check{{Name: "b", Workflow: "b.yaml", Paths: []string{}, Scope: "tree", Required: &yes,
		Parts: []checksdecl.Part{{Name: "one", Paths: []string{}}}}}}
	src := "on:\n  workflow_call:\njobs:\n  b:\n    permissions:\n      contents: read\n"
	r, err := Render(target(t, "scheduled-verify.yaml"), d, func(string) ([]byte, error) { return []byte(src), nil })
	require.NoError(t, err)
	assert.Contains(t, r.Jobs, "uses: ./.github/workflows/b.yaml")
	assert.NotContains(t, r.Jobs, "with:", "呼び手は選びを渡さず、全部の部分を走らせる")

	// remover:begin
	removed := target(t, "removed-tree-verify.yaml")
	removed.checks = treeChecks
	r, err = Render(removed, d, func(string) ([]byte, error) { return []byte(src), nil })
	require.NoError(t, err)
	assert.Contains(t, r.Jobs, "    with:\n      remove_samples: true\n    permissions:", "取り除いた後の木の呼び手も、選びを渡さない")
	// remover:end
}
