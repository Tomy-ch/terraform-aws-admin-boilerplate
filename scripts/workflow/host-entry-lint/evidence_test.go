package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"scripts/lib/tooldir"
	"sort"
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
	t.Run("os.Stdin は import した os（別名を含む）だけを数え、ローカルの os を数えない", func(t *testing.T) {
		t.Parallel()
		for src, want := range map[string]bool{
			"package main\nimport sysos \"os\"\nfunc f() { _ = sysos.Stdin }\n":                                      true,
			"package main\nimport \"os\"\nfunc f() { _ = os.Args; { os := struct{ Stdin int }{}; _ = os.Stdin } }\n": false,
		} {
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, "a.go"), []byte(src), 0o600))
			fa, err := collect([]pkgFiles{{Dir: dir, Files: []string{"a.go"}}})
			require.NoError(t, err)
			assert.Equal(t, want, fa.stdin, src)
		}
	})
	t.Run("一覧に載ったファイルを開けなければ、読めた分があっても errShape", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "a.go"), []byte(dockerSrc), 0o600))
		_, err := collect([]pkgFiles{{Dir: dir, Files: []string{"a.go", "missing.go"}}})
		require.ErrorIs(t, err, errShape)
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
		for _, sub := range []string{"tag", "worktree", "stash"} {
			assert.False(t, facts{callArgs: []string{"git", sub}}.has(categories["git"]), sub+" は書くかが決まらない")
		}
	})
	t.Run("字面は部分で、import は / で終わるものだけ下の package に当たる", func(t *testing.T) {
		t.Parallel()
		assert.True(t, facts{substrs: []string{"https://api.github.com/x"}}.has(categories["github"]))
		assert.True(t, facts{imports: []string{"github.com/aws/aws-sdk-go-v2/service/sts"}}.has(categories["aws"]))
		assert.True(t, facts{imports: []string{"scripts/lib/closedloop"}}.has(categories["host-state"]))
		assert.False(t, facts{imports: []string{"scripts/lib/closedloopx"}}.has(categories["host-state"]))
		assert.False(t, facts{imports: []string{"scripts/lib/closedloop/sub"}}.has(categories["host-state"]))
	})
	t.Run("host-state はホストの負荷の読み取りでは当たらない", func(t *testing.T) {
		t.Parallel()
		assert.False(t, facts{callArgs: []string{"sysctl"}, substrs: []string{"sysctl"}}.has(categories["host-state"]))
		assert.False(t, facts{callArgs: []string{"/proc/loadavg"}, substrs: []string{"/proc/loadavg"}}.has(categories["host-state"]))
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
	assert.True(t, usesCI(`$(call RUN_SCRIPT_HOST,g/x,a --base "$${BASE_SHA:-}" --out "$${GITHUB_OUTPUT:-}")`, facts{}))
	assert.True(t, usesCI(`$(call RUN_SCRIPT_HOST,g/x,line --ref "$${GITHUB_REF:-}" --summary "$${GITHUB_STEP_SUMMARY:-}")`, facts{}))
	assert.False(t, usesCI(`$(call RUN_SCRIPT_HOST,g/x,a --base "$${BASE_SHA:-}")`, facts{}), "入力だけで出力のファイルを使わない")
	for _, out := range []string{"GITHUB_OUTPUT", "GITHUB_STEP_SUMMARY", "GITHUB_ENV", "GITHUB_PATH"} {
		assert.True(t, usesCI("$(call RUN_SCRIPT_HOST,g/x,a \"$${BASE_SHA}\" \"$${"+out+"}\")", facts{}), out+" と入力の組は通る")
		assert.False(t, usesCI("$(call RUN_SCRIPT_HOST,g/x,a \"$${"+out+"}\")", facts{}), out+" だけは入力でない")
		assert.False(t, usesCI("", facts{envReads: []string{out}}), out+" だけは入力でない")
	}
	assert.False(t, usesCI("$(call RUN_SCRIPT_HOST,g/x,a \"$${BASE_SHA}\" \"$${GITHUB_OUTPUT"+"suffix}\")", facts{}), "名前の途中までの一致は出力でない")
	assert.False(t, usesCI(`$(call RUN_SCRIPT_HOST,g/x,a "$${BASE_SHA}" "$(GITHUB_OUTPUT)")`, facts{}), "make の変数は runner の環境変数の参照でない")
	assert.True(t, usesCI(`$(call RUN_SCRIPT_HOST,g/x,check)`, facts{envReads: []string{"MERGE_SHA", "GITHUB_STEP_SUMMARY"}}))
	assert.False(t, usesCI(`$(call RUN_SCRIPT_HOST,g/x,check)`, facts{callArgs: []string{"GITHUB_OUTPUT", "BASE_SHA"}}), "環境の読み出しでない呼び出しの引数は数えない")
	assert.True(t, usesCI(`$(call RUN_SCRIPT_HOST,g/x,needs --summary "$${GITHUB_STEP_SUMMARY:-}")`, facts{envReads: []string{"NEEDS"}}), "字面と道具のコードを合わせて見る")
}

func Test_constValue(t *testing.T) {
	t.Parallel()
	f, err := parser.ParseFile(token.NewFileSet(), "a.go", "package p\nconst cmd = \"git\"\nfunc a() { f(cmd) }\nfunc b() { cmd := \"echo\"; f(cmd) }\nfunc c() { f(other) }\n", 0)
	require.NoError(t, err)
	var got []string
	ast.Inspect(f, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok {
			v, ok := constValue(c.Args[0], map[string]string{"other": "docker", "cmd": "git"})
			got = append(got, fmt.Sprint(v, ok))
		}
		return true
	})
	assert.Equal(t, []string{"gittrue", "false", "dockertrue"}, got, "ローカルの変数による隠しは定数として数えない")
}

func Test_envReader(t *testing.T) {
	t.Parallel()
	read := func(t *testing.T, src string) []string {
		t.Helper()
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "a.go"), []byte(src), 0o600))
		fa, err := collect([]pkgFiles{{Dir: dir, Files: []string{"a.go"}}})
		require.NoError(t, err)
		return fa.envReads
	}
	t.Run("os の関数と、引数として注入した getenv の第1引数だけを数える", func(t *testing.T) {
		t.Parallel()
		got := read(t, "package main\nimport \"os\"\nfunc f(getenv func(string) string) {\n\t_ = os.Getenv(\"NEEDS\")\n\t_, _ = os.LookupEnv(\"BASE_SHA\")\n\t_ = getenv(\"GITHUB_OUTPUT\")\n}\n")
		assert.Equal(t, []string{"NEEDS", "BASE_SHA", "GITHUB_OUTPUT"}, got)
	})
	t.Run("別名の import の os を数える", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"NEEDS"}, read(t, "package main\nimport sysos \"os\"\nfunc f() { _ = sysos.Getenv(\"NEEDS\") }\n"))
	})
	t.Run("ローカルの os・同名のメソッド・同名の関数・ローカルの getenv・名前付きの戻り値の getenv は数えない", func(t *testing.T) {
		t.Parallel()
		got := read(t, "package main\nimport \"os\"\ntype c struct{}\nfunc (c) Getenv(s string) string { return s }\nfunc getenv(s string) string { return s }\nfunc g() (getenv func(string) string) {\n\tgetenv = func(s string) string { return s }\n\t_ = getenv(\"E\")\n\treturn\n}\nfunc f() {\n\t_ = getenv(\"C0\")\n\tgetenv := func(s string) string { return s }\n\t_ = getenv(\"D\")\n\t_ = os.Args\n\t{\n\t\tos := c{}\n\t\t_ = os.Getenv(\"A\")\n\t}\n\t_ = c{}.Getenv(\"B\")\n\t_ = getenv(\"C\")\n}\n")
		assert.Empty(t, got)
	})
}

func Test_ciInput(t *testing.T) {
	t.Parallel()
	assert.True(t, ciInput("NEEDS"))
	assert.True(t, ciInput("GITHUB_REF"))
	assert.False(t, ciInput("HOME"))
	assert.False(t, ciInput("GITHUB_OUTPUT"), "出力のファイルは入力に数えない")
}

func Test_ciOutput(t *testing.T) {
	t.Parallel()
	assert.True(t, ciOutput("GITHUB_OUTPUT"))
	assert.True(t, ciOutput("GITHUB_STEP_SUMMARY"))
	assert.False(t, ciOutput("GITHUB_REF"))
}

func Test_importName(t *testing.T) {
	t.Parallel()
	f, err := parser.ParseFile(token.NewFileSet(), "a.go", "package p\nimport (\n\tsysos \"os\"\n\t\"os/exec\"\n)\n", 0)
	require.NoError(t, err)
	assert.Equal(t, "sysos", importName(f, "os"))
	assert.Equal(t, "exec", importName(f, "os/exec"))
	assert.Empty(t, importName(f, "fmt"))
}

func Test_paramFields(t *testing.T) {
	t.Parallel()
	f, err := parser.ParseFile(token.NewFileSet(), "a.go", "package p\ntype s struct{ a int }\nfunc f(x int) (y int) { g := func(z int) {}; _ = g; return }\n", 0)
	require.NoError(t, err)
	var names []string
	for fl := range paramFields(f) {
		names = append(names, fl.Names[0].Name)
	}
	sort.Strings(names)
	assert.Equal(t, []string{"x", "z"}, names, "名前付きの戻り値と構造体の欄は含めない")
}

func Test_noEvidence(t *testing.T) {
	t.Parallel()
	require.NotEmpty(t, noEvidence)
	for key, ex := range noEvidence {
		t.Run(key[0]+" "+key[1], func(t *testing.T) {
			t.Parallel()
			assert.True(t, tooldir.Valid(key[0]), "道具は <区分>/<道具> の置き場で名指す（呼び出しの引数と同じ形）")
			assert.NotEmpty(t, key[1])
			assert.NotEmpty(t, ex.Categories)
			assert.NotEmpty(t, ex.Reason)
		})
	}
}
