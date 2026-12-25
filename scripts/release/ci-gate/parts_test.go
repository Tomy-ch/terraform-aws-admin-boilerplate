package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/checksdecl"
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
}

func Test_mergeDecls_parts(t *testing.T) {
	t.Parallel()
	part := func(name string, paths ...string) checksdecl.Part {
		return checksdecl.Part{Name: name, Paths: append([]string{}, paths...)}
	}
	check := func(name string, paths []string, parts ...checksdecl.Part) checksdecl.Check {
		return checksdecl.Check{Name: name, Paths: paths, Parts: parts}
	}
	merge := func(tree checksdecl.Check, base ...checksdecl.Check) checksdecl.Check {
		return mergeDecls(checksdecl.Decl{Checks: base}, checksdecl.Decl{Checks: []checksdecl.Check{tree}}).Checks[0]
	}

	t.Run("足した部分は木の paths で、両方に在る部分は両方の paths で使い、検査の paths は部分の和にする", func(t *testing.T) {
		t.Parallel()
		got := merge(check("lint", []string{"x"}, part("a", "x"), part("b", "b/**")), check("lint", []string{"a/**"}, part("a", "a/**")))
		assert.Equal(t, []checksdecl.Part{part("a", "a/**", "x"), part("b", "b/**")}, got.Parts)
		assert.Equal(t, []string{"a/**", "x", "b/**"}, got.Paths)
	})

	t.Run("外した部分は使わない", func(t *testing.T) {
		t.Parallel()
		got := merge(check("lint", []string{"a/**"}, part("a", "a/**")), check("lint", []string{"a/**", "b/**"}, part("a", "a/**"), part("b", "b/**")))
		assert.Equal(t, []checksdecl.Part{part("a", "a/**")}, got.Parts)
	})

	t.Run("別の検査から移した部分と、部分にした検査は base の paths を引き継ぐ", func(t *testing.T) {
		t.Parallel()
		got := merge(check("lint", []string{}, part("a", "a/**"), part("moved", "narrow"), part("solo", "narrow")),
			check("lint", []string{"a/**"}, part("a", "a/**")), check("other", []string{"m/**"}, part("moved", "m/**")), check("solo", []string{"s/**"}))
		assert.Equal(t, []checksdecl.Part{part("a", "a/**"), part("moved", "m/**", "narrow"), part("solo", "s/**", "narrow")}, got.Parts)
		assert.Equal(t, []string{"a/**", "m/**", "narrow", "s/**"}, got.Paths)
	})

	t.Run("常に走る部分が base か木のどちらかに在れば、検査も常に走る", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{}, merge(check("lint", []string{}, part("a", "a/**"), part("b")), check("lint", []string{"a/**"}, part("a", "a/**"))).Paths)
		got := merge(check("lint", []string{"x"}, part("a", "x")), check("lint", []string{}, part("a")))
		assert.Equal(t, []checksdecl.Part{part("a")}, got.Parts)
		assert.Equal(t, []string{}, got.Paths)
	})

	t.Run("部分を持たない検査は木の値のまま使う", func(t *testing.T) {
		t.Parallel()
		tree := check("lint", []string{"z"})
		assert.Equal(t, tree, merge(tree, check("lint", []string{"a/**"}, part("a", "a/**"))))
	})

	t.Run("base の宣言を書き換えない", func(t *testing.T) {
		t.Parallel()
		paths := append(make([]string, 0, 4), "a/**")
		merge(check("lint", []string{"x"}, part("a", "x")), check("lint", []string{"a/**"}, checksdecl.Part{Name: "a", Paths: paths}))
		assert.Equal(t, []string{"a/**", ""}, paths[:2], "後ろの容量へ書き込まない")
	})
}

func Test_run_addedPart(t *testing.T) {
	t.Parallel()
	base := `{"checks": [
	{"name": "lint", "workflow": "lint.yaml", "paths": ["docs/**"], "scope": "tree", "required": true, "parts": [
		{"name": "doc", "paths": ["docs/**"]}
	]},
	{"name": "go", "workflow": "go.yaml", "paths": ["**/*.go"], "scope": "tree", "required": true}
]}`
	head := `{"checks": [
	{"name": "lint", "workflow": "lint.yaml", "paths": ["docs/**", "new/**"], "scope": "tree", "required": true, "parts": [
		{"name": "doc", "paths": ["docs/**"]},
		{"name": "new", "paths": ["new/**"]}
	]},
	{"name": "go", "workflow": "go.yaml", "paths": ["**/*.go"], "scope": "tree", "required": true}
]}`
	outFile := filepath.Join(t.TempDir(), "out")
	var out bytes.Buffer
	args := []string{"changes", "--decl-rev", "base", "--base", "base", "--head", "head", "--base-ref", "release/v0.2.0", "--output", outFile}
	require.NoError(t, run(args, repoOf(base, map[string]string{checksdecl.File: head, "new/a": "x\n"}).reader(), envOf(nil), &out))
	got, err := os.ReadFile(outFile) //nolint:gosec // t.TempDir の下
	require.NoError(t, err)
	assert.Equal(t, "run=[\"lint\",\"lint:new\"]\n", string(got), "既存の束に足した部分の入力だけを変えた Pull Request で、束も足した部分も走る")
}

func Test_widen(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []string{"a", "b", "c"}, widen([]string{"a", "b"}, []string{"b", "c"}))
	assert.Equal(t, []string{}, widen([]string{}, []string{"x"}))
	assert.Equal(t, []string{}, widen([]string{"x"}, []string{}))
}

func Test_run_removedPartOnly(t *testing.T) {
	t.Parallel()
	base := `{"checks": [
	{"name": "lint", "workflow": "lint.yaml", "paths": ["docs/**", "gone/**"], "scope": "tree", "required": true, "parts": [
		{"name": "doc", "paths": ["docs/**"]},
		{"name": "gone", "paths": ["gone/**"]}
	]}
]}`
	head := `{"checks": [
	{"name": "lint", "workflow": "lint.yaml", "paths": ["docs/**"], "scope": "tree", "required": true, "parts": [
		{"name": "doc", "paths": ["docs/**"]}
	]}
]}`
	files := map[string]string{checksdecl.File: head, "gone/a": "x\n"}
	prArgs := func(sub string, extra ...string) []string {
		return append([]string{sub, "--decl-rev", "base", "--base", "base", "--head", "head", "--base-ref", "release/v0.2.0"}, extra...)
	}
	outFile := filepath.Join(t.TempDir(), "out")
	var out bytes.Buffer
	require.NoError(t, run(prArgs("changes", "--output", outFile), repoOf(base, files).reader(), envOf(nil), &out))
	got, err := os.ReadFile(outFile) //nolint:gosec // t.TempDir の下
	require.NoError(t, err)
	assert.Equal(t, "run=[\"lint\",\"lint:doc\"]\n", string(got), "外した部分の paths にだけ当たる変更では、残る部分を全部走らせる")
}

func Test_run_movedPart(t *testing.T) {
	t.Parallel()
	decl := func(lint, other string) string {
		return `{"checks": [
	{"name": "lint", "workflow": "lint.yaml", ` + lint + `},
	{"name": "other", "workflow": "other.yaml", ` + other + `}
]}`
	}
	const tail = `, "scope": "tree", "required": true, "parts": `
	base := decl(`"paths": ["a/**"]`+tail+`[{"name": "a", "paths": ["a/**"]}]`, `"paths": ["m/**", "o/**"]`+tail+`[{"name": "moved", "paths": ["m/**"]}, {"name": "o", "paths": ["o/**"]}]`)
	head := decl(`"paths": ["a/**", "narrow"]`+tail+`[{"name": "a", "paths": ["a/**"]}, {"name": "moved", "paths": ["narrow"]}]`, `"paths": ["o/**"]`+tail+`[{"name": "o", "paths": ["o/**"]}]`)
	outFile := filepath.Join(t.TempDir(), "out")
	args := []string{"changes", "--decl-rev", "base", "--base", "base", "--head", "head", "--base-ref", "release/v0.2.0", "--output", outFile}
	require.NoError(t, run(args, repoOf(base, map[string]string{checksdecl.File: head, "m/a": "x\n"}).reader(), envOf(nil), &bytes.Buffer{}))
	got, err := os.ReadFile(outFile) //nolint:gosec // t.TempDir の下
	require.NoError(t, err)
	assert.Equal(t, "run=[\"lint\",\"other\",\"lint:moved\",\"other:o\"]\n", string(got), "paths を狭めて移した部分も、base の paths に当たる変更で走る")
}

func Test_runList_noPartSelected(t *testing.T) {
	t.Parallel()
	d := checksdecl.Decl{Checks: []checksdecl.Check{{Name: "lint", Paths: []string{"a/**", "gone/**"}, Parts: []checksdecl.Part{{Name: "a", Paths: []string{"a/**"}}, {Name: "b", Paths: []string{"b/**"}}}}}}
	assert.Equal(t, []string{"lint", "lint:a", "lint:b"}, runList(d, []string{"gone/x"}, []string{"lint"}),
		"外した部分の paths にだけ当たる変更では、残る部分を全部走らせる")
}

func Test_mergedParts(t *testing.T) {
	t.Parallel()
	got := mergedParts([]checksdecl.Part{{Name: "a", Paths: []string{"x"}}, {Name: "b", Paths: []string{"b/**"}}}, map[string][]string{"a": {"a/**"}})
	assert.Equal(t, []checksdecl.Part{{Name: "a", Paths: []string{"a/**", "x"}}, {Name: "b", Paths: []string{"b/**"}}}, got)
}
