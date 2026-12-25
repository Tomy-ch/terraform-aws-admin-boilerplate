package main

import (
	"context"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func fixtureChecker(t *testing.T, d *decl) *checker {
	t.Helper()
	return newChecker(d, fixtureProgram(t), map[string]bool{"shellcheck": true})
}

func Test_toolKey_String(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "t s", toolKey{Tool: "t", Sub: "s"}.String())
	assert.Equal(t, "t", toolKey{Tool: "t"}.String())
}

func Test_newChecker(t *testing.T) {
	t.Parallel()
	c := newChecker(&decl{}, &goProgram{}, nil)
	assert.NotNil(t, c.goMemo)
	assert.NotNil(t, c.missingDyn)
}

func Test_checker_goNeeds(t *testing.T) {
	analyzeMu.Lock()
	defer analyzeMu.Unlock()

	t.Run("除外を引き、使った除外を印す", func(t *testing.T) {
		d := &decl{Exclusions: []exclusionDecl{
			{Tool: "tool", Sub: "fmt", Name: "terraform", At: "tool.command", Reason: "r"},
			{Tool: "tool", Sub: "fmt", Name: "opa", At: "tool.command", Reason: "r"},
			{Tool: "tool", Sub: "fmt", Name: "terraform", At: "tool.other", Reason: "r"},
		}}
		c := fixtureChecker(t, d)
		got, err := c.goNeeds(toolKey{Tool: "tool", Sub: "fmt"}, 0)
		require.NoError(t, err)
		assert.Empty(t, got)
		assert.True(t, c.usedEx[0])
		assert.False(t, c.usedEx[1], "導出に出ない除外は使われない")
		assert.False(t, c.usedEx[2], "ほかの関数の起動を名指す除外は使われない")
	})

	t.Run("除外はその関数の起動だけを外し、同じ名前のほかの関数の起動は残す", func(t *testing.T) {
		d := &decl{Exclusions: []exclusionDecl{{Tool: "tool", Sub: "twogit", Name: "git", At: "tool.gitA", Reason: "r"}}}
		c := fixtureChecker(t, d)
		got, err := c.goNeeds(toolKey{Tool: "tool", Sub: "twogit"}, 0)
		require.NoError(t, err)
		assert.True(t, got["git"], "gitB の起動が残る")
		assert.True(t, c.usedEx[0])
	})

	t.Run("名前を解けない起動は、dynamic で受ける", func(t *testing.T) {
		d := &decl{Dynamic: []dynamicDecl{{At: "tool.run", Runs: "name:custom", Reason: "r"}}}
		c := fixtureChecker(t, d)
		got, err := c.goNeeds(toolKey{Tool: "tool", Sub: "dyn"}, 0)
		require.NoError(t, err)
		assert.Equal(t, map[string]bool{"custom": true}, got)
		assert.True(t, c.usedDyn[0])
	})

	t.Run("dynamic に無ければ、無いものとして数える", func(t *testing.T) {
		c := fixtureChecker(t, &decl{})
		_, err := c.goNeeds(toolKey{Tool: "tool", Sub: "dyn"}, 0)
		require.NoError(t, err)
		assert.Len(t, c.missing(), 1)
	})

	t.Run("dynamic の各種", func(t *testing.T) {
		for runs, want := range map[string]string{"make": "make", "npm": "node", "tool:tool": "go"} {
			c := fixtureChecker(t, &decl{Dynamic: []dynamicDecl{{At: "tool.run", Runs: runs, Reason: "r"}}})
			got, err := c.goNeeds(toolKey{Tool: "tool", Sub: "dyn"}, 0)
			require.NoError(t, err)
			assert.True(t, got[want], runs)
		}
	})

	t.Run("syscall.Exec と / を含む名前は PATH の要求にしない", func(t *testing.T) {
		c := fixtureChecker(t, &decl{})
		got, err := c.goNeeds(toolKey{Tool: "tool", Sub: "self"}, 0)
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("連鎖の深さの上限", func(t *testing.T) {
		c := fixtureChecker(t, &decl{})
		_, err := c.goNeeds(toolKey{Tool: "tool", Sub: "fmt"}, maxDepth+1)
		require.ErrorIs(t, err, errGoExec)
	})
}

func Test_checker_dynamicNeeds(t *testing.T) {
	t.Parallel()
	site := execSite{Pos: "p", Fn: "t.f"}

	for runs, want := range map[string]string{"make": "make", "npm": "node", "name:aws": "aws"} {
		t.Run("dynamic の "+runs+" を起動の名前にする", func(t *testing.T) {
			t.Parallel()
			c := newChecker(&decl{Dynamic: []dynamicDecl{{At: "t.f", Runs: runs}}}, nil, nil)
			out := map[string]bool{}
			require.NoError(t, c.dynamicNeeds(toolKey{Tool: "t"}, site, out, 0))
			assert.Equal(t, map[string]bool{want: true}, out)
			assert.True(t, c.usedDyn[0])
		})
	}

	t.Run("dynamic に無い起動は、無いものとして数える", func(t *testing.T) {
		t.Parallel()
		c := newChecker(&decl{Dynamic: []dynamicDecl{{At: "t.g", Runs: "make"}}}, nil, nil)
		out := map[string]bool{}
		require.NoError(t, c.dynamicNeeds(toolKey{Tool: "t"}, site, out, 0))
		assert.Empty(t, out)
		assert.Len(t, c.missing(), 1)
		assert.False(t, c.usedDyn[0])
	})

	t.Run("tool: の連鎖が深さの上限を超えれば誤り", func(t *testing.T) {
		t.Parallel()
		c := newChecker(&decl{Dynamic: []dynamicDecl{{At: "t.f", Runs: "tool:x"}}}, nil, nil)
		err := c.dynamicNeeds(toolKey{Tool: "t"}, site, map[string]bool{}, maxDepth)
		require.ErrorIs(t, err, errGoExec)
	})
}

func Test_checker_searchNeeds(t *testing.T) {
	t.Parallel()
	c := newChecker(&decl{Exclusions: []exclusionDecl{{Tool: "t", Sub: "s", Name: "opa", At: "t.f"}}}, nil, nil)
	out := map[string]bool{}
	c.searchNeeds(toolKey{Tool: "t", Sub: "s"}, execSite{Fn: "t.f", Names: []string{"", "./x", "/bin/y", "opa", "git"}, Search: true}, out)
	assert.Equal(t, map[string]bool{"git": true}, out, "空の名前・/ を含む名前・除外した名前を足さない")
	assert.True(t, c.usedEx[0])
}

func Test_checker_toolNeeds(t *testing.T) {
	analyzeMu.Lock()
	defer analyzeMu.Unlock()
	m := stepMake{Point: runPoint{Job: &wfJob{File: "w.yaml", ID: "j"}}, Line: 3, Goals: []string{"fmt"}}

	t.Run("道具とサブコマンドが探す名前と go を足す", func(t *testing.T) {
		c := fixtureChecker(t, &decl{Commands: map[string]commandDecl{}})
		need := map[string]string{"terraform": "recipe"}
		require.NoError(t, c.toolNeeds(m, toolRun{Tool: "tool", Args: []string{"fmt"}}, need))
		assert.Equal(t, map[string]string{"terraform": "recipe", "go": "recipe"}, need, "既に在る名前の出どころは変えない")
		require.NoError(t, c.toolNeeds(m, toolRun{Tool: "tool", Args: []string{"lint"}}, need))
		assert.Equal(t, "tool lint", need["tflint"])
		assert.Empty(t, c.findings)
	})

	t.Run("built の名前は足さず、tmp/bin に置く形でなければ所見にする", func(t *testing.T) {
		d := &decl{Commands: map[string]commandDecl{"terraform": {From: fromBuilt}}}
		c := fixtureChecker(t, d)
		need := map[string]string{}
		require.NoError(t, c.toolNeeds(m, toolRun{Tool: "tool", Args: []string{"fmt"}}, need))
		assert.NotContains(t, need, "terraform")
		require.Len(t, c.findings, 1)
		assert.Contains(t, c.findings[0].Message, "tmp/bin")

		c = fixtureChecker(t, d)
		require.NoError(t, c.toolNeeds(m, toolRun{Tool: "tool", Args: []string{"fmt"}, PathBin: true, Built: map[string]bool{"terraform": true}}, need))
		assert.Empty(t, c.findings, "ビルドして PATH の先頭に tmp/bin を置く")
	})

	t.Run("option で始まる最初の引数はサブコマンドにしない", func(t *testing.T) {
		c := fixtureChecker(t, &decl{})
		need := map[string]string{}
		require.NoError(t, c.toolNeeds(m, toolRun{Tool: "tool", Args: []string{"-v"}}, need))
		assert.Equal(t, "tool", need["terraform"])
	})

	t.Run("導出の誤りを返す", func(t *testing.T) {
		c := fixtureChecker(t, &decl{})
		require.ErrorIs(t, c.toolNeeds(m, toolRun{Tool: "missing"}, map[string]string{}), errGoExec)
	})
}

func Test_checker_checkSupplied(t *testing.T) {
	t.Parallel()
	c := newChecker(&decl{Commands: map[string]commandDecl{"go": {From: fromGo}, "x": {From: "mise:x"}}}, nil, nil)
	m := stepMake{Point: runPoint{Job: &wfJob{File: "w.yaml", ID: "j"}, Supplied: map[string]bool{"go": true}}, Line: 3, Goals: []string{"g"}}
	c.checkSupplied(m, map[string]string{"go": "recipe", "x": "recipe", "y": "tool fmt"})
	require.Len(t, c.findings, 2)
	assert.Contains(t, c.findings[0].Message, "x（recipe）を、この step より前の step が供給していません")
	assert.Contains(t, c.findings[1].Message, "y（tool fmt）の供給元が、宣言の commands にありません")
	assert.Equal(t, "w.yaml", c.findings[0].File)
	assert.Equal(t, 3, c.findings[0].Line)
}

func Test_checker_exclusionFor(t *testing.T) {
	t.Parallel()
	c := newChecker(&decl{Exclusions: []exclusionDecl{{Tool: "t", Sub: "s", Name: "n", At: "t.f"}}}, nil, nil)
	i, ok := c.exclusionFor(toolKey{Tool: "t", Sub: "s"}, "n", "t.f")
	assert.True(t, ok)
	assert.Zero(t, i)
	_, ok = c.exclusionFor(toolKey{Tool: "t", Sub: "s"}, "n", "t.g")
	assert.False(t, ok, "関数が違う")
	_, ok = c.exclusionFor(toolKey{Tool: "t"}, "n", "t.f")
	assert.False(t, ok, "サブコマンドが違う")
}

func Test_checker_dynamicFor(t *testing.T) {
	t.Parallel()
	c := newChecker(&decl{Dynamic: []dynamicDecl{{At: "a"}, {At: "b"}}}, nil, nil)
	i, ok := c.dynamicFor("b")
	assert.True(t, ok)
	assert.Equal(t, 1, i)
	_, ok = c.dynamicFor("c")
	assert.False(t, ok)
}

func Test_checker_checkMake(t *testing.T) {
	analyzeMu.Lock()
	defer analyzeMu.Unlock()
	dir := writeMakefile(t, `fmt:
	@sh -c 'exec ./tmp/bin/tool "$$@"' tool fmt
built:
	@sh -c 'd=$$(mktemp -d "$$PWD/tmp/bin/.build.XXXXXX"); (go -C scripts build -o "$$d/tflint" ./g/tflint); mv -f "$$d/tflint" "$$PWD/tmp/bin/tflint"'
	@PATH="$(CURDIR)/tmp/bin:$$PATH" sh -c 'exec ./tmp/bin/tool "$$@"' tool lint
unbuilt:
	@sh -c 'exec ./tmp/bin/tool "$$@"' tool lint
gotest:
	@go test ./...
ruleset:
	@rulelint --plugin $(shell mise where github:x/r)
`)
	a := newAnalyzer(testExpander(t, dir))
	d := &decl{Commands: map[string]commandDecl{
		"sh": {From: fromRunner}, "go": {From: fromGo}, "terraform": {From: "mise:aqua:hashicorp/terraform"},
		"mktemp": {From: fromRunner}, "mv": {From: fromRunner},
		"tflint": {From: fromBuilt}, "shellcheck": {From: "mise:shellcheck"}, "mise": {From: "mise:mise"}, "rulelint": {From: fromRunner},
	}}
	check := func(goal string, supplied ...string) []string {
		c := fixtureChecker(t, d)
		sup := map[string]bool{}
		for _, s := range supplied {
			sup[s] = true
		}
		m := stepMake{Point: runPoint{Job: &wfJob{File: "w.yaml", ID: "j"}, Supplied: sup}, Line: 3, Inv: makeInvocation{Args: []string{goal}}, Goals: []string{goal}}
		require.NoError(t, c.checkMake(context.Background(), a, m))
		var out []string
		for _, f := range c.findings {
			out = append(out, f.Message)
		}
		return out
	}
	assert.Empty(t, check("fmt", "go", "aqua:hashicorp/terraform"))
	assert.Len(t, check("fmt", "go"), 1, "Go の道具が起動する terraform が無い")
	assert.Len(t, check("fmt", "aqua:hashicorp/terraform"), 1, "道具をビルドする go が無い")
	assert.Len(t, check("unbuilt", "go"), 1, "木の中のビルドを PATH に置かずに探す")
	assert.Empty(t, check("built", "go"), "ビルドして PATH の先頭に tmp/bin を置く")
	assert.Len(t, check("gotest", "go"), 1, "go test のテストが起動する shellcheck が無い")
	assert.Empty(t, check("gotest", "go", "shellcheck"))
	assert.Len(t, check("ruleset", "mise"), 1, "mise where が問い合わせる指定が無い")
	assert.Empty(t, check("ruleset", "mise", "github:x/r@1"), "版の接尾辞を除いて比べる")

	c := newChecker(&decl{Commands: map[string]commandDecl{}}, fixtureProgram(t), nil)
	m := stepMake{Point: runPoint{Job: &wfJob{File: "w.yaml", ID: "j"}, Supplied: map[string]bool{}}, Line: 1, Inv: makeInvocation{Args: []string{"gotest"}}, Goals: []string{"gotest"}}
	require.NoError(t, c.checkMake(context.Background(), a, m))
	require.Len(t, c.findings, 1, "宣言に無い名前")
	assert.Contains(t, c.findings[0].Message, "commands にありません")
}

func Test_supplies(t *testing.T) {
	t.Parallel()
	sup := map[string]bool{"go": true, "aqua:x/y@1.2": true}
	assert.True(t, supplies(sup, fromRunner))
	assert.True(t, supplies(sup, fromGo))
	assert.True(t, supplies(sup, "mise:aqua:x/y"))
	assert.False(t, supplies(sup, "mise:aqua:x/yz"), "名前の途中で切らない")
	assert.False(t, supplies(sup, fromBuilt), "木の中のビルドは step の供給ではない")
	assert.False(t, supplies(map[string]bool{}, fromGo))
}

func Test_checker_missing(t *testing.T) {
	t.Parallel()
	c := newChecker(&decl{}, nil, nil)
	c.missingDyn["b"] = true
	c.missingDyn["a"] = true
	assert.Equal(t, []string{"a", "b"}, c.missing())
}

func Test_checker_stale(t *testing.T) {
	t.Parallel()
	c := newChecker(&decl{
		Exclusions: []exclusionDecl{{Tool: "t", Sub: "s", Name: "used"}, {Tool: "t", Sub: "s", Name: "old"}},
		Dynamic:    []dynamicDecl{{At: "used"}, {At: "old"}},
	}, nil, nil)
	c.usedEx[0] = true
	c.usedDyn[0] = true
	got := c.stale()
	require.Len(t, got, 2, "導出に出なくなった除外と dynamic を落とす")
	assert.Contains(t, got[0], "old")
	assert.Contains(t, got[1], "old")
}

func Test_testNeeds(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "a"), 0o750))
	write := func(p, c string) { require.NoError(t, os.WriteFile(filepath.Join(dir, p), []byte(c), 0o600)) }
	write("a/x_test.go", "package a\nfunc TestX(t *testing.T) { testenv.RequireShellcheck(t); other.RequireShellcheck(t) }\n")
	write("a/x.go", "package a\nfunc f() { testenv.RunGitIsolated(nil) }\n")
	got, err := testNeeds(dir)
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"shellcheck": true}, got, "テストのファイルの lib/testenv の入口だけ")

	empty := t.TempDir()
	_, err = testNeeds(empty)
	require.ErrorIs(t, err, errGoExec, "入口が1つも無いのは読み方の誤り")

	broken := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(broken, "b_test.go"), []byte("package"), 0o600))
	_, err = testNeeds(broken)
	require.ErrorIs(t, err, errGoExec)
}

func Test_testenvCalls(t *testing.T) {
	t.Parallel()
	src := "package a\nfunc TestX(t *testing.T) { testenv.RequireShellcheck(t); testenv.Other(t); other.RunGitIsolated(t); f(); x.y.RunGitIsolated(t) }\n"
	f, err := parser.ParseFile(token.NewFileSet(), "x_test.go", src, 0)
	require.NoError(t, err)
	out := map[string]bool{}
	testenvCalls(f, out)
	assert.Equal(t, map[string]bool{"shellcheck": true}, out, "lib/testenv の入口の呼び出しだけ")
}
