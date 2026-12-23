package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_collect(t *testing.T) {
	t.Parallel()
	t.Run("呼び出しの引数の字面・すべての字面・import・os.Stdin を集める", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		src := "package main\nimport (\n\t\"os\"\n\t\"os/exec\"\n)\nconst u = \"https://api.github.com/x\"\nfunc f() { _ = exec.Command(\"git\", \"fetch\"); _ = os.Stdin }\n"
		require.NoError(t, os.WriteFile(filepath.Join(dir, "a.go"), []byte(src), 0o600))
		fa, err := collect([]pkgFiles{{Dir: dir, Files: []string{"a.go"}}})
		require.NoError(t, err)
		assert.Equal(t, []string{"git", "fetch"}, fa.callArgs)
		assert.Contains(t, fa.substrs, "https://api.github.com/x")
		assert.Equal(t, []string{"os", "os/exec"}, fa.imports)
		assert.True(t, fa.stdin)
	})
	t.Run("呼び出しの引数の名前が同じ package の文字列の定数なら、その値を数える", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "a.go"), []byte("package main\nconst bin = \"terraform\"\n"), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "b.go"), []byte("package main\nimport \"os/exec\"\nfunc f() { _ = exec.Command(bin) }\n"), 0o600))
		fa, err := collect([]pkgFiles{{Dir: dir, Files: []string{"a.go", "b.go"}}})
		require.NoError(t, err)
		assert.True(t, fa.has(categories["terraform"]))
	})
	t.Run("Go として読めないファイルは errShape", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "a.go"), []byte("package"), 0o600))
		_, err := collect([]pkgFiles{{Dir: dir, Files: []string{"a.go"}}})
		require.ErrorIs(t, err, errShape)
	})
}

func Test_stringConsts(t *testing.T) {
	t.Parallel()
	f, err := parser.ParseFile(token.NewFileSet(), "a.go", "package p\nconst (\n\tA = \"docker\"\n\tB, C = \"x\", 1\n\tD = A\n)\nvar V = \"v\"\n", 0)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"A": "docker", "B": "x"}, stringConsts([]*ast.File{f}))
}

func Test_stringLit(t *testing.T) {
	t.Parallel()
	e, err := parser.ParseExpr("`a`")
	require.NoError(t, err)
	v, ok := stringLit(e)
	assert.True(t, ok)
	assert.Equal(t, "a", v)
	e, err = parser.ParseExpr("1")
	require.NoError(t, err)
	_, ok = stringLit(e)
	assert.False(t, ok)
	e, err = parser.ParseExpr("x")
	require.NoError(t, err)
	_, ok = stringLit(e)
	assert.False(t, ok)
}

func Test_facts_has(t *testing.T) {
	t.Parallel()
	t.Run("git は git に加えて、書くか資格情報を使う部分コマンドの字面を要する", func(t *testing.T) {
		t.Parallel()
		assert.False(t, facts{callArgs: []string{"git", "show"}}.has(categories["git"]))
		assert.True(t, facts{callArgs: []string{"git", "ls-remote"}}.has(categories["git"]))
		assert.False(t, facts{callArgs: []string{"fetch"}}.has(categories["git"]))
	})
	t.Run("字面は部分で、import は / で終わるものだけ下の package に当たる", func(t *testing.T) {
		t.Parallel()
		assert.True(t, facts{substrs: []string{"read /proc/loadavg now"}}.has(categories["host-state"]))
		assert.True(t, facts{imports: []string{"github.com/aws/aws-sdk-go-v2/service/sts"}}.has(categories["aws"]))
		assert.True(t, facts{imports: []string{"terraform-aws-boilerplate/scripts/lib/closedloop"}}.has(categories["host-state"]))
		assert.False(t, facts{imports: []string{"terraform-aws-boilerplate/scripts/lib/closedloopx"}}.has(categories["host-state"]))
	})
	t.Run("terminal は os.Stdin で、字面の docker では当たらない", func(t *testing.T) {
		t.Parallel()
		assert.True(t, facts{stdin: true}.has(categories["terminal"]))
		assert.False(t, facts{substrs: []string{"docker"}}.has(categories["docker"]), "呼び出しの引数でない字面は数えない")
		assert.False(t, facts{}.has(categories["agent-hook"]), "agent-hook は道具のコードでは当たらない")
	})
}

func Test_usesCI(t *testing.T) {
	t.Parallel()
	assert.True(t, usesCI(`@$(call RUN_SCRIPT_HOST,x,a --out "$${GITHUB_OUTPUT:-}")`, facts{}))
	assert.True(t, usesCI(`@$(call RUN_SCRIPT_HOST,x,a --base "$${BASE_SHA:-}")`, facts{}))
	assert.False(t, usesCI(`@$(call RUN_SCRIPT_HOST,x,a --base "$${BASE_SHAX:-}")`, facts{}), "宣言の外の変数は数えない")
	assert.False(t, usesCI(`@$(call RUN_SCRIPT_HOST,x,a "$(GITHUB_OUTPUT)")`, facts{}), "make の変数は runner の環境変数の参照でない")
	assert.True(t, usesCI(`@$(call RUN_SCRIPT_HOST,x,check)`, facts{callArgs: []string{"MERGE_SHA"}}))
	assert.True(t, usesCI(`@$(call RUN_SCRIPT_HOST,x,check)`, facts{callArgs: []string{"GITHUB_STEP_SUMMARY"}}))
	assert.False(t, usesCI(`@$(call RUN_SCRIPT_HOST,x,check)`, facts{substrs: []string{"BASE_SHA"}}), "呼び出しの引数でない字面は数えない")
}
