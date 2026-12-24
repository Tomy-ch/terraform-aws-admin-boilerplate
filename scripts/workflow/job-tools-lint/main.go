// job-tools-lint は、CI の job が make の入口を走らせる前に、その入口が起動する道具を step で供給しているかを検査します。
//
// 解いている問題:
//
// job は setup-mise の tools に並べた道具だけを入れてから make を走らせる。recipe が起動する道具が tools に無くても、
// その job が走って落ちるまで分からない。apply・plan・drift の経路の job では、それが昇格のときになる。
//
// 何を読み、何を見ないかは scripts/README.md の job-tools-lint の行が持つ。make の展開は本物の make（make -n）に任せ、
// -n でも実行される行と $(shell ...) は、SHELL に渡したこの道具自身（記録の役）が実行せずに記録する。
package main

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"scripts/lib/lintreport"
	"scripts/lib/workflow"
	"scripts/lib/xerrors"
)

const (
	defaultWorkflowsDir = ".github/workflows"
	defaultDecl         = ".github/job-tools.json"
	scriptsDir          = "scripts"
)

// pathErrFormat は、読めなかったファイルかディレクトリのパスと、その理由を並べる誤りの形です。
const pathErrFormat = "%s: %v"

var errNoTarget = xerrors.New("make を走らせる job が1つもありません")

func main() {
	log.SetFlags(0)
	if rec := os.Getenv(recordEnv); rec != "" {
		os.Exit(recordMain(os.Args[1:], rec, os.Stdout, os.Stderr))
	}
	if err := runMain(); err != nil {
		if xerrors.Is(err, errNoTarget) {
			log.Printf("❌ job-tools-lint: %v", err)
			os.Exit(2)
		}
		log.Fatalf("❌ job-tools-lint: %v", err)
	}
}

func runMain() error {
	repo, err := os.Getwd()
	if err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if _, err := exec.LookPath("make"); err != nil {
		return xerrors.Wrapf(errExpand, "make が見つかりません: %v", err)
	}
	empty, err := os.MkdirTemp("", "job-tools-lint-empty-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(empty) }()
	return run(context.Background(), env{repo: repo, self: self, emptyDir: empty}, os.Stdout)
}

// env は、run が受ける不純な依存です。repo はリポジトリ直下、self は記録の役として SHELL に渡すこの道具、emptyDir は展開の
// ときの PATH に置く空のディレクトリです。make は、この道具の PATH で探す。
type env struct {
	repo, self, emptyDir string
}

func run(ctx context.Context, e env, out io.Writer) error {
	rawDecl, err := os.ReadFile(filepath.Join(e.repo, defaultDecl))
	if err != nil {
		return xerrors.Wrapf(errDecl, "%v", err)
	}
	d, err := readDecl(rawDecl)
	if err != nil {
		return err
	}
	if err := precheckMake(e.repo); err != nil {
		return err
	}
	files, err := readWorkflows(filepath.Join(e.repo, defaultWorkflowsDir), defaultWorkflowsDir)
	if err != nil {
		return err
	}
	makes, jobs, err := collectMakes(files)
	if err != nil {
		return err
	}
	if len(makes) == 0 {
		return xerrors.Wrapf(errNoTarget, "%s", defaultWorkflowsDir)
	}
	exp, err := newExpander(e.repo, e.self, e.emptyDir)
	if err != nil {
		return err
	}
	a := newAnalyzer(exp)
	tools, err := goTools(ctx, a, makes, d)
	if err != nil {
		return err
	}
	g, err := loadGoProgram(filepath.Join(e.repo, scriptsDir), tools)
	if err != nil {
		return err
	}
	tn, err := testNeeds(filepath.Join(e.repo, scriptsDir))
	if err != nil {
		return err
	}
	c := newChecker(d, g, tn)
	for _, m := range makes {
		if err := c.checkMake(ctx, a, m); err != nil {
			return xerrors.Wrapf(err, "%s:%d", m.Point.Job.File, m.Line)
		}
	}
	missing, stale := c.missing(), c.stale()
	summary := fmt.Sprintf("workflow %d 件・make を走らせる job %d 件・make の起動 %d 件・Go の道具とサブコマンド %d 組（解けない関数値の呼び出し %d か所・exclusions %d 件・dynamic %d 件）",
		len(files), jobs, len(makes), len(c.goMemo), len(c.unresolved), len(d.Exclusions), len(d.Dynamic))
	return report(out, summary, c.findings, missing, stale)
}

// report は、検査の結果を out に書きます。違反・dynamic に無い起動・使われない宣言のどれかがあれば、その順で
// errViolations・errDynMissing・errStale の最初に当たるものを返す。findings は並べ替える。
func report(out io.Writer, summary string, findings []lintreport.Finding, missing, stale []string) error {
	if len(findings) == 0 && len(missing) == 0 && len(stale) == 0 {
		fmt.Fprintf(out, "✅ job-tools-lint: %s を確認しました\n", summary)
		return nil
	}
	fmt.Fprintf(out, "❌ job-tools-lint: %s\n\n", summary)
	if len(findings) > 0 {
		lintreport.Sort(findings)
		fmt.Fprintln(out, lintreport.Format(findings))
	}
	for _, s := range append(missing, stale...) {
		fmt.Fprintln(out, "❌ "+s)
	}
	switch {
	case len(findings) > 0:
		return xerrors.Wrapf(errViolations, "%d 件", len(findings))
	case len(missing) > 0:
		return xerrors.Wrapf(errDynMissing, "%d 件", len(missing))
	}
	return xerrors.Wrapf(errStale, "%d 件", len(stale))
}

// goTools は、make の起動 makes が起動する Go の道具と、宣言の dynamic の tool:<道具> の名前を、並べて返します。
func goTools(ctx context.Context, a *analyzer, makes []stepMake, d *decl) ([]string, error) {
	tools := map[string]bool{}
	for _, m := range makes {
		n, err := a.needsOf(ctx, m.Inv)
		if err != nil {
			return nil, xerrors.Wrapf(err, "%s:%d", m.Point.Job.File, m.Line)
		}
		for _, t := range n.Tools {
			tools[t.Tool] = true
		}
	}
	for _, x := range d.Dynamic {
		if t, ok := strings.CutPrefix(x.Runs, runsTool); ok && t != "" {
			tools[t] = true
		}
	}
	return sortedKeys(tools), nil
}

// collectMakes は、全部の job の run: の make の起動と、make を走らせる job の数を返します。
func collectMakes(files []wfFile) ([]stepMake, int, error) {
	var makes []stepMake
	jobs := 0
	for fi := range files {
		f := &files[fi]
		for ji := range f.Jobs {
			j := &f.Jobs[ji]
			points, err := runPoints(f, j)
			if err != nil {
				return nil, 0, err
			}
			before := len(makes)
			for _, p := range points {
				m, err := stepMakes(p)
				if err != nil {
					return nil, 0, err
				}
				makes = append(makes, m...)
			}
			if len(makes) > before {
				jobs++
			}
		}
	}
	return makes, jobs, nil
}

// readWorkflows は、dir の workflow をすべて構造として読みます。1つでも読めなければ、そのファイルの位置つきで返します。
func readWorkflows(dir, rel string) ([]wfFile, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, xerrors.Wrapf(errRead, pathErrFormat, dir, err)
	}
	defer func() { _ = root.Close() }()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, xerrors.Wrapf(errRead, pathErrFormat, dir, err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	var files []wfFile
	for _, p := range workflow.SelectFiles(names, rel) {
		raw, err := root.ReadFile(filepath.Base(p))
		if err != nil {
			return nil, xerrors.Wrapf(errRead, pathErrFormat, p, err)
		}
		f, err := readWorkflow(p, raw)
		if err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	if len(files) == 0 {
		return nil, xerrors.Wrapf(errRead, "%s に workflow がありません", dir)
	}
	return files, nil
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
