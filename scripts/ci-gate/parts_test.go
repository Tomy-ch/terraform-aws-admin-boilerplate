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

func Test_mergeParts(t *testing.T) {
	t.Parallel()
	part := func(name string, paths ...string) checksdecl.Part {
		return checksdecl.Part{Name: name, Paths: append([]string{}, paths...)}
	}
	check := func(paths []string, parts ...checksdecl.Part) checksdecl.Check {
		return checksdecl.Check{Name: "lint", Paths: paths, Parts: parts}
	}

	t.Run("足した部分は head の paths で、両方に在る部分は base の paths で使い、検査の paths に足した部分を加える", func(t *testing.T) {
		t.Parallel()
		got := mergeParts(check([]string{"a/**"}, part("a", "a/**")), check([]string{"x"}, part("a", "x"), part("b", "b/**")))
		assert.Equal(t, []checksdecl.Part{part("a", "a/**"), part("b", "b/**")}, got.Parts)
		assert.Equal(t, []string{"a/**", "b/**"}, got.Paths, "Pull Request の側で両方に在る部分の paths を書き換えても効かない")
	})

	t.Run("外した部分は使わない", func(t *testing.T) {
		t.Parallel()
		got := mergeParts(check([]string{"a/**", "b/**"}, part("a", "a/**"), part("b", "b/**")), check([]string{"a/**"}, part("a", "a/**")))
		assert.Equal(t, []checksdecl.Part{part("a", "a/**")}, got.Parts)
		assert.Equal(t, []string{"a/**", "b/**"}, got.Paths, "検査の paths は base のまま狭めない")
	})

	t.Run("足した部分が常に走るなら検査も常に走る", func(t *testing.T) {
		t.Parallel()
		got := mergeParts(check([]string{"a/**"}, part("a", "a/**")), check([]string{}, part("a", "a/**"), part("b")))
		assert.Equal(t, []string{}, got.Paths)
	})

	t.Run("base で常に走る検査は常に走る", func(t *testing.T) {
		t.Parallel()
		got := mergeParts(check([]string{}, part("a")), check([]string{}, part("a"), part("b", "b/**")))
		assert.Equal(t, []string{}, got.Paths)
	})

	t.Run("head が部分を持たなければ base の paths で、部分を使わない", func(t *testing.T) {
		t.Parallel()
		got := mergeParts(check([]string{"a/**"}, part("a", "a/**")), check([]string{"z"}))
		assert.Nil(t, got.Parts)
		assert.Equal(t, []string{"a/**"}, got.Paths)
	})

	t.Run("base の宣言を書き換えない", func(t *testing.T) {
		t.Parallel()
		base := check(make([]string, 1, 4), part("a", "a/**"))
		base.Paths[0] = "a/**"
		mergeParts(base, check([]string{}, part("a"), part("b", "b/**")))
		assert.Equal(t, []string{"a/**", ""}, base.Paths[:2], "後ろの容量へ書き込まない")
	})
}

func Test_run_addedPart(t *testing.T) {
	t.Parallel()
	head := `{"checks": [
	{"name": "lint", "workflow": "lint.yaml", "paths": [], "scope": "tree", "required": true, "parts": [
		{"name": "any", "paths": []},
		{"name": "doc", "paths": ["docs/**"]},
		{"name": "new", "paths": ["new/**"]}
	]},
	{"name": "go", "workflow": "go.yaml", "paths": ["**/*.go"], "scope": "tree", "required": true}
]}`
	outFile := filepath.Join(t.TempDir(), "out")
	var out bytes.Buffer
	args := []string{"changes", "--decl-rev", "base", "--base", "base", "--head", "head", "--base-ref", "release/v0.2.0", "--output", outFile}
	require.NoError(t, run(args, repoOf(partsRepoDecl, map[string]string{checksdecl.File: head, "new/a": "x\n"}).reader(), envOf(nil), &out))
	got, err := os.ReadFile(outFile) //nolint:gosec // t.TempDir の下
	require.NoError(t, err)
	assert.Equal(t, "run=[\"lint\",\"lint:any\",\"lint:new\"]\n", string(got), "既存の束に足した部分は、それを足した Pull Request で走る")
}
