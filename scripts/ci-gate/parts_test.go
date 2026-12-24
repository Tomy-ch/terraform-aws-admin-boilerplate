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
	check := func(name string, paths []string, parts ...checksdecl.Part) checksdecl.Check {
		return checksdecl.Check{Name: name, Paths: paths, Parts: parts}
	}
	// merge は、base の宣言を検査 base だけ（とほかの検査 others）とみなして mergeParts を呼ぶ。
	merge := func(base checksdecl.Check, head checksdecl.Check, others ...checksdecl.Check) checksdecl.Check {
		units := map[string][]string{}
		for _, u := range (checksdecl.Decl{Checks: append([]checksdecl.Check{base}, others...)}).Units() {
			units[u.Name] = u.Paths
		}
		return mergeParts(&base, head, units)
	}

	t.Run("足した部分は head の paths で、両方に在る部分は base の paths で使い、検査の paths に足した部分を加える", func(t *testing.T) {
		t.Parallel()
		got := merge(check("lint", []string{"a/**"}, part("a", "a/**")), check("lint", []string{"x"}, part("a", "x"), part("b", "b/**")))
		assert.Equal(t, []checksdecl.Part{part("a", "a/**", "x"), part("b", "b/**")}, got.Parts)
		assert.Equal(t, []string{"a/**", "x", "b/**"}, got.Paths, "Pull Request の側で両方に在る部分の paths を書き換えても狭まらず、足した path では走る")
	})

	t.Run("外した部分は使わない", func(t *testing.T) {
		t.Parallel()
		got := merge(check("lint", []string{"a/**", "b/**"}, part("a", "a/**"), part("b", "b/**")), check("lint", []string{"a/**"}, part("a", "a/**")))
		assert.Equal(t, []checksdecl.Part{part("a", "a/**")}, got.Parts)
		assert.Equal(t, []string{"a/**", "b/**"}, got.Paths, "検査の paths は base のまま狭めない")
	})

	t.Run("別の検査から移した部分と、部分にした検査は base の paths を引き継ぐ", func(t *testing.T) {
		t.Parallel()
		got := merge(check("lint", []string{"a/**"}, part("a", "a/**")),
			check("lint", []string{}, part("a", "a/**"), part("moved", "narrow"), part("solo", "narrow")),
			check("other", []string{"m/**"}, part("moved", "m/**")), check("solo", []string{"s/**"}))
		assert.Equal(t, []checksdecl.Part{part("a", "a/**"), part("moved", "m/**", "narrow"), part("solo", "s/**", "narrow")}, got.Parts)
		assert.Equal(t, []string{"a/**", "m/**", "narrow", "s/**"}, got.Paths)
	})

	t.Run("足した部分が常に走るなら検査も常に走る", func(t *testing.T) {
		t.Parallel()
		got := merge(check("lint", []string{"a/**"}, part("a", "a/**")), check("lint", []string{}, part("a", "a/**"), part("b")))
		assert.Equal(t, []string{}, got.Paths)
	})

	t.Run("base で常に走る検査は、常に走る部分を head で外しても常に走る", func(t *testing.T) {
		t.Parallel()
		got := merge(check("lint", []string{}, part("a"), part("b", "b/**")), check("lint", []string{"b/**"}, part("b", "b/**")))
		assert.Equal(t, []string{}, got.Paths)
	})

	t.Run("base で常に走る部分は、head で paths を付けても常に走る", func(t *testing.T) {
		t.Parallel()
		got := merge(check("lint", []string{}, part("a")), check("lint", []string{"x"}, part("a", "x")))
		assert.Equal(t, []checksdecl.Part{part("a")}, got.Parts)
	})

	t.Run("head が部分を持たなければ base の paths で、部分を使わない", func(t *testing.T) {
		t.Parallel()
		got := merge(check("lint", []string{"a/**"}, part("a", "a/**")), check("lint", []string{"z"}))
		assert.Nil(t, got.Parts)
		assert.Equal(t, []string{"a/**"}, got.Paths)
	})

	t.Run("足した検査の部分は、base に同じ名前の検査が在ればその paths を使い、検査の paths は部分の和にする", func(t *testing.T) {
		t.Parallel()
		units := map[string][]string{"old": {"o/**"}}
		got := mergeParts(nil, check("bundle", []string{"narrow", "n/**"}, part("old", "narrow"), part("new", "n/**")), units)
		assert.Equal(t, []checksdecl.Part{part("old", "o/**", "narrow"), part("new", "n/**")}, got.Parts)
		assert.Equal(t, []string{"o/**", "narrow", "n/**"}, got.Paths)
		assert.Equal(t, check("plain", []string{"p"}), mergeParts(nil, check("plain", []string{"p"}), units), "部分を持たない足した検査は head のまま")
	})

	t.Run("base の宣言を書き換えない", func(t *testing.T) {
		t.Parallel()
		base := check("lint", make([]string, 1, 4), part("a", "a/**"))
		base.Paths[0] = "a/**"
		merge(base, check("lint", []string{}, part("a"), part("b", "b/**")))
		assert.Equal(t, []string{"a/**", ""}, base.Paths[:2], "後ろの容量へ書き込まない")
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

	needs := `{"changes": {"result": "success", "outputs": {"run": "[\"lint\"]"}}, "call-lint": {"result": "success"}}`
	out.Reset()
	require.ErrorIs(t, run(prArgs("judge"), repoOf(base, files).reader(), envOf(map[string]string{"NEEDS": needs}), &out), errFailed, "部分の抜けた出力を拒む")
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

func Test_changesRow(t *testing.T) {
	t.Parallel()
	run := []string{"lint", "lint:any"}
	assert.True(t, changesRow(need{Result: "success", Outputs: map[string]string{"run": `["lint","lint:any"]`}}, run).OK)
	r := changesRow(need{Result: "success", Outputs: map[string]string{"run": `["lint"]`}}, run)
	assert.False(t, r.OK)
	assert.Equal(t, "mismatch", r.Result)
	r = changesRow(need{Result: "failure"}, run)
	assert.False(t, r.OK)
	assert.Equal(t, "failure", r.Result)
	assert.False(t, changesRow(need{Result: "success", Outputs: map[string]string{"run": "{"}}, run).OK, "読めない出力は合格にしない")
}
