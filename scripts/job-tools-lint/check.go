package main

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/lintreport"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

var (
	errViolations = xerrors.New("job が、走らせる make の入口が起動する道具を供給していません")
	errStale      = xerrors.New("宣言に、導出が使わない項目があります")
	errDynMissing = xerrors.New("名前を解けない起動が、宣言の dynamic にありません")
)

// testEntries は、go test のテストが本物の外部の道具を起動する入口（lib/testenv）と、その道具です。テストが自分で作って
// PATH に置く偽の道具や、組み立てるだけで起動しない Cmd は数えない。
var testEntries = map[string]string{
	"RequireShellcheck": "shellcheck",
	"RunGitIsolated":    "git",
}

// toolKey は、Go の道具とサブコマンドの組です。Sub が空なら、サブコマンドを決めずに（引数を不明として）解く。
type toolKey struct{ Tool, Sub string }

func (k toolKey) String() string {
	if k.Sub == "" {
		return k.Tool
	}
	return k.Tool + " " + k.Sub
}

// checker は、宣言と Go の導出を持ち、job の make の起動ごとに要る名前を突き合わせます。
type checker struct {
	d          *decl
	g          *goProgram
	goMemo     map[toolKey]map[string]bool
	usedEx     map[int]bool
	usedDyn    map[int]bool
	unresolved map[string]bool
	testNames  map[string]bool
	findings   []lintreport.Finding
	// missingDyn は、名前を解けない起動のうち、宣言の dynamic に無いものです。
	missingDyn map[string]bool
}

func newChecker(d *decl, g *goProgram, testNames map[string]bool) *checker {
	return &checker{d: d, g: g, goMemo: map[toolKey]map[string]bool{}, usedEx: map[int]bool{}, usedDyn: map[int]bool{},
		unresolved: map[string]bool{}, testNames: testNames, missingDyn: map[string]bool{}}
}

// goNeeds は、道具とサブコマンドの起動が PATH から探す名前を、除外を引いて返します。dynamic の tool:<道具> は、その道具を
// 引数を不明として辿る。
func (c *checker) goNeeds(k toolKey, depth int) (map[string]bool, error) {
	if n, ok := c.goMemo[k]; ok {
		return n, nil
	}
	if depth > maxDepth {
		return nil, xerrors.Wrapf(errGoExec, "道具の起動の連鎖が %d 段を超えます: %s", maxDepth, k)
	}
	var args []string
	if k.Sub != "" {
		args = []string{k.Sub}
	}
	res, err := c.g.analyze(k.Tool, args)
	if err != nil {
		return nil, err
	}
	for _, u := range res.Unresolved {
		c.unresolved[u] = true
	}
	out := map[string]bool{}
	c.goMemo[k] = out // 循環は空で打ち切る
	for _, s := range res.Sites {
		if len(s.Names) == 0 {
			i, ok := c.dynamicFor(s.Fn)
			if !ok {
				c.missingDyn[fmt.Sprintf("%s（%s）: 起動する名前を閉じた集合に解けません。宣言の dynamic に、この関数（%s）が何を起動するかを書いてください", s.Pos, k, s.Fn)] = true
				continue
			}
			c.usedDyn[i] = true
			switch r := c.d.Dynamic[i].Runs; {
			case r == runsMake:
				out["make"] = true
			case r == runsNPM:
				out["node"] = true
			case strings.HasPrefix(r, runsName):
				out[strings.TrimPrefix(r, runsName)] = true
			case strings.HasPrefix(r, runsTool):
				sub, err := c.goNeeds(toolKey{Tool: strings.TrimPrefix(r, runsTool)}, depth+1)
				if err != nil {
					return nil, err
				}
				out["go"] = true
				for n := range sub {
					out[n] = true
				}
			}
			continue
		}
		if !s.Search {
			continue // 名前が閉じた集合に解けた syscall.Exec は、PATH を探さない
		}
		for _, n := range s.Names {
			if n == "" || strings.Contains(n, "/") {
				continue // 空の名前は起動できず、/ を含む名前は PATH を探さない
			}
			if i, ok := c.exclusionFor(k, n, s.Fn); ok {
				c.usedEx[i] = true
				continue
			}
			out[n] = true
		}
	}
	return out, nil
}

// exclusionFor は、道具とサブコマンド k の、関数 fn の中の起動の名前 name を外す除外の位置を返します。
func (c *checker) exclusionFor(k toolKey, name, fn string) (int, bool) {
	for i, x := range c.d.Exclusions {
		if x.Tool == k.Tool && x.Sub == k.Sub && x.Name == name && x.At == fn {
			return i, true
		}
	}
	return 0, false
}

func (c *checker) dynamicFor(fn string) (int, bool) {
	for i, x := range c.d.Dynamic {
		if x.At == fn {
			return i, true
		}
	}
	return 0, false
}

// checkMake は、1つの make の起動が要る名前を、その step より前の step が供給したものと照らします。
func (c *checker) checkMake(ctx context.Context, a *analyzer, m stepMake) error {
	n, err := a.needsOf(ctx, m.Inv)
	if err != nil {
		return err
	}
	need := map[string]string{} // 名前 → どこから要るか
	for name := range n.Names {
		need[name] = "recipe"
	}
	for _, t := range n.Tools {
		k := toolKey{Tool: t.Tool}
		if len(t.Args) > 0 && t.Args[0] != "" && !strings.HasPrefix(t.Args[0], "-") {
			k.Sub = t.Args[0]
		}
		names, err := c.goNeeds(k, 0)
		if err != nil {
			return err
		}
		need["go"] = "recipe"
		for name := range names {
			if cd, ok := c.d.Commands[name]; ok && cd.From == fromBuilt {
				if !t.PathBin || !t.Built[name] {
					c.findings = append(c.findings, lintreport.Finding{File: m.Point.Job.File, Line: m.Line, Message: fmt.Sprintf("job %s の make %s で、%s が PATH から探す %s を、起動より前の行で tmp/bin にビルドし PATH の先頭に tmp/bin を置く形になっていません", m.Point.Job.ID, strings.Join(m.Goals, " "), k, name)})
				}
				continue
			}
			if _, ok := need[name]; !ok {
				need[name] = k.String()
			}
		}
	}
	if n.GoTest {
		for name := range c.testNames {
			if _, ok := need[name]; !ok {
				need[name] = "go test"
			}
		}
	}
	for _, name := range sortedKeys(need) {
		cd, ok := c.d.Commands[name]
		if !ok {
			c.findings = append(c.findings, lintreport.Finding{File: m.Point.Job.File, Line: m.Line, Message: fmt.Sprintf("job %s の make %s が起動する %s（%s）の供給元が、宣言の commands にありません", m.Point.Job.ID, strings.Join(m.Goals, " "), name, need[name])})
			continue
		}
		if !supplies(m.Point.Supplied, cd.From) {
			c.findings = append(c.findings, lintreport.Finding{File: m.Point.Job.File, Line: m.Line, Message: fmt.Sprintf("job %s の make %s が起動する %s（%s）を、この step より前の step が供給していません（%s）", m.Point.Job.ID, strings.Join(m.Goals, " "), name, need[name], cd.From)})
		}
	}
	for _, spec := range n.MiseWhere {
		if !supplies(m.Point.Supplied, fromMise+spec) {
			c.findings = append(c.findings, lintreport.Finding{File: m.Point.Job.File, Line: m.Line, Message: fmt.Sprintf("job %s の make %s が mise where で問い合わせる %s を、この step より前の step が供給していません", m.Point.Job.ID, strings.Join(m.Goals, " "), spec)})
		}
	}
	return nil
}

// supplies は、供給の集合が from を満たすかを返します。mise の指定は版の接尾辞（@<版>）を除いて比べる。
func supplies(supplied map[string]bool, from string) bool {
	switch {
	case from == fromBuilt:
		return false // 木の中のビルドは、Go の道具の起動ごとに checkMake が見る。recipe が直に探すのは供給にならない
	case from == fromRunner:
		return true
	case from == fromGo:
		return supplied[supplyGo]
	case strings.HasPrefix(from, fromMise):
		want := strings.TrimPrefix(from, fromMise)
		for s := range supplied {
			if s == want || strings.HasPrefix(s, want+"@") {
				return true
			}
		}
	}
	return false
}

// missing は、名前を解けない起動のうち、宣言の dynamic に無いものを返します。
func (c *checker) missing() []string { return sortedKeys(c.missingDyn) }

// stale は、導出が1度も使わなかった除外と dynamic を返します。
func (c *checker) stale() []string {
	var out []string
	for i, x := range c.d.Exclusions {
		if !c.usedEx[i] {
			out = append(out, fmt.Sprintf("exclusions: %s %s の %s（%s）は導出に出ません", x.Tool, x.Sub, x.Name, x.At))
		}
	}
	for i, x := range c.d.Dynamic {
		if !c.usedDyn[i] {
			out = append(out, fmt.Sprintf("dynamic: %s は、名前を解けない起動を持ちません", x.At))
		}
	}
	return out
}

// testNeeds は、scripts/ のテストが lib/testenv の入口を通して起動する本物の道具の名前を返します。
func testNeeds(dir string) (map[string]bool, error) {
	out := map[string]bool{}
	fset := token.NewFileSet()
	err := filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() || !strings.HasSuffix(p, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if x, ok := sel.X.(*ast.Ident); ok && x.Name == "testenv" {
				if name, ok := testEntries[sel.Sel.Name]; ok {
					out[name] = true
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		return nil, xerrors.Wrapf(errGoExec, "テストを読めません: %v", err)
	}
	if len(out) == 0 {
		return nil, xerrors.Wrapf(errGoExec, "テストが lib/testenv の入口を1つも使いません（読み方の誤りか、入口の改名）")
	}
	return out, nil
}
