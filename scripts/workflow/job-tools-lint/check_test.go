package main

import (
	"context"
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
