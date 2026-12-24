package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/checksdecl"
)

// partsRepoDecl は、部分を持つ検査 lint（常に走る部分 any と、docs/ でだけ走る部分 doc）と、部分を持たない検査 go の宣言。
const partsRepoDecl = `{"checks": [
	{"name": "lint", "workflow": "lint.yaml", "paths": [], "scope": "tree", "required": true, "parts": [
		{"name": "any", "paths": []},
		{"name": "doc", "paths": ["docs/**"]}
	]},
	{"name": "go", "workflow": "go.yaml", "paths": ["**/*.go"], "scope": "tree", "required": true}
]}`

func Test_runList(t *testing.T) {
	t.Parallel()
	d, err := checksdecl.Parse([]byte(partsRepoDecl))
	require.NoError(t, err)

	assert.Equal(t, []string{"lint", "go", "lint:any"}, runList(d, []string{"a.go"}, []string{"lint", "go"}), "検査の後ろに、走る部分を続ける")
	assert.Equal(t, []string{"lint", "lint:any", "lint:doc"}, runList(d, []string{"docs/a.md"}, []string{"lint"}))
	assert.Equal(t, []string{"go"}, runList(d, []string{"a.go"}, []string{"go"}), "走らない検査の部分は続けない")
}

func Test_run_parts(t *testing.T) {
	t.Parallel()

	prArgs := func(sub string, extra ...string) []string {
		return append([]string{sub, "--decl-rev", "base", "--base", "base", "--head", "head", "--base-ref", "release/v0.2.0"}, extra...)
	}

	t.Run("changes は走る部分を検査の後ろに書く", func(t *testing.T) {
		t.Parallel()
		outFile := filepath.Join(t.TempDir(), "out")
		var out bytes.Buffer
		require.NoError(t, run(prArgs("changes", "--output", outFile), repoOf(partsRepoDecl, map[string]string{"docs/a.md": "x\n"}).reader(), envOf(nil), &out))
		got, err := os.ReadFile(outFile) //nolint:gosec // t.TempDir の下
		require.NoError(t, err)
		assert.Equal(t, "run=[\"lint\",\"lint:any\",\"lint:doc\"]\n", string(got))
	})

	t.Run("judge は changes の出力が部分を落としていれば不合格にする", func(t *testing.T) {
		t.Parallel()
		needs := `{"changes": {"result": "success", "outputs": {"run": "[\"lint\",\"lint:any\"]"}}, "call-lint": {"result": "success"}, "call-go": {"result": "skipped"}}`
		var out bytes.Buffer
		err := run(prArgs("judge"), repoOf(partsRepoDecl, map[string]string{"docs/a.md": "x\n"}).reader(), envOf(map[string]string{"NEEDS": needs}), &out)
		require.ErrorIs(t, err, errFailed)
		assert.Contains(t, out.String(), "mismatch")
	})

	t.Run("judge は部分まで一致すれば合格する", func(t *testing.T) {
		t.Parallel()
		needs := `{"changes": {"result": "success", "outputs": {"run": "[\"lint\",\"lint:any\",\"lint:doc\"]"}}, "call-lint": {"result": "success"}, "call-go": {"result": "skipped"}}`
		var out bytes.Buffer
		require.NoError(t, run(prArgs("judge"), repoOf(partsRepoDecl, map[string]string{"docs/a.md": "x\n"}).reader(), envOf(map[string]string{"NEEDS": needs}), &out))
	})
}
