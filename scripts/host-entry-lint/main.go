// Package main は、運用機構をホストで起動する make の入口が、ADR-0503 決定4 の区分の印を持ち、起動する道具がその区分の
// 前提を使うコードを持つことを確かめるツール。
//
//	check   印と証拠を検査する
//	report  ホストで起動する道具ごとに、証拠の在る区分を出す（印を書くときに読む。検査ではない）
//
// 印は、入口の宣言の直上のコメントの塊に置く `# host(<道具>): <区分>[,<区分>] — <理由>` の行。区分の語彙と証拠は
// evidence.go の categories が持つ。証拠は道具の package の単位で見るので、同じ道具の別のサブコマンドが前提を使えば
// 通る（ADR-0503 の保証しないこと）。
//
// 終了コードは、検査が通れば 0、印か証拠が欠けていれば 1、読めない・解釈できない入力と使い方の誤りは 2。
package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/makedecl"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

var (
	errUsage  = xerrors.New("usage: host-entry-lint <check|report>")
	errGitHub = xerrors.New("GitHub の token を渡す前置きの入口に、github の区分の印がありません")
	errDeps   = xerrors.New("道具の package を辿れません")
	errExempt = xerrors.New("証拠を問わない表の組に、印のある入口がありません")
	errHooks  = xerrors.New("git の hook の設定を読めません")
)

// hookFile は、git の hook の設定。agent-hook の区分の証拠は、印の入口をここが make で呼ぶこと。
const hookFile = ".lefthook.yaml"

// hookMakeRe は、hook の設定の中の make の起動と、その最初の target。
var hookMakeRe = regexp.MustCompile(`\bmake(?:\s+-[A-Za-z]+)*\s+([a-z0-9][a-z0-9-]*)`)

func main() {
	log.SetFlags(0)
	code, err := run(os.Args[1:], ".", func(tool string) ([]pkgFiles, error) { return listDeps("scripts", tool) }, noEvidence, os.Stdout)
	if err != nil {
		log.Print("❌ host-entry-lint: ", err)
	}
	os.Exit(code)
}

func run(args []string, root string, deps depsFunc, exempts map[[2]string]string, out io.Writer) (int, error) {
	if len(args) != 1 || (args[0] != "check" && args[0] != "report") {
		return 2, errUsage
	}
	calls, markers, err := scanAll(root)
	if err != nil {
		return 2, err
	}
	tools := map[string]facts{}
	for _, c := range calls {
		if _, ok := tools[c.Tool]; ok {
			continue
		}
		pkgs, err := deps(c.Tool)
		if err != nil {
			return 2, xerrors.Wrapf(errDeps, "%s", c.Tool)
		}
		fa, err := collect(pkgs)
		if err != nil {
			return 2, err
		}
		tools[c.Tool] = fa
	}
	if args[0] == "report" {
		report(out, tools)
		return 0, nil
	}
	hooks, err := hookTargets(root)
	if err != nil {
		return 2, err
	}
	if errs := check(calls, markers, tools, hooks, exempts); len(errs) > 0 {
		return 1, xerrors.Join(errs...)
	}
	fmt.Fprintf(out, "✅ host-entry-lint: ホストで起動する入口の呼び出し %d 件（道具 %d 個）が区分の印を持ち、道具が区分の前提を使うコードを持つことを確認しました\n", len(calls), len(tools))
	return 0, nil
}

// scanAll は、Makefile から include を辿った各ファイルの呼び出しと印を読みます。字面の数と解釈した数が食い違うか、
// 呼び出しが1つも無ければ誤りです。
func scanAll(root string) ([]call, []*marker, error) {
	files, err := makedecl.Files(root)
	if err != nil {
		return nil, nil, err
	}
	var calls []call
	var markers []*marker
	count := 0
	for _, f := range files {
		fs, err := scanFile(f)
		if err != nil {
			return nil, nil, err
		}
		calls = append(calls, fs.calls...)
		markers = append(markers, fs.markers...)
		count += fs.count
	}
	if count != len(calls) {
		return nil, nil, xerrors.Wrapf(errCount, "字面 %d 件・解釈 %d 件", count, len(calls))
	}
	if len(calls) == 0 {
		return nil, nil, errNoCalls
	}
	return calls, markers, nil
}

// check は、呼び出しごとに印を探し、印の区分ごとに証拠を確かめ、使われない印を落とします。
func check(calls []call, markers []*marker, tools map[string]facts, hooks []string, exempts map[[2]string]string) []error {
	var errs []error
	for _, c := range calls {
		var found []*marker
		for _, m := range markers {
			if m.File == c.File && m.Tool == c.Tool && slices.Contains(m.owners, c.owner) {
				found = append(found, m)
			}
		}
		if len(found) == 0 {
			errs = append(errs, xerrors.Wrapf(errUnmarked, "%s:%d: %s", c.File, c.Line, c.Tool))
			continue
		}
		github := false
		for _, m := range found {
			m.used = true
			github = github || slices.Contains(m.Categories, "github")
		}
		if strings.Contains(c.Prefix, "GITHUB") && !github {
			errs = append(errs, xerrors.Wrapf(errGitHub, "%s:%d: %s", c.File, c.Line, c.Tool))
		}
	}
	for _, m := range markers {
		if !m.used {
			errs = append(errs, xerrors.Wrapf(errStale, "%s:%d: %s", m.File, m.Line, m.Tool))
			continue
		}
		if exempt(m, exempts) {
			continue
		}
		for _, cat := range m.Categories {
			c := categories[cat]
			ok := tools[m.Tool].has(c)
			if c.hook {
				ok = slices.ContainsFunc(m.owners, func(o string) bool {
					t, isTarget := strings.CutPrefix(o, "target:")
					return isTarget && slices.Contains(hooks, t)
				})
			}
			if !ok {
				errs = append(errs, xerrors.Wrapf(errEvidence, "%s:%d: %s の %s", m.File, m.Line, m.Tool, cat))
			}
		}
	}
	for k := range exempts {
		if !slices.ContainsFunc(markers, func(m *marker) bool { return m.used && m.Tool == k[0] && slices.Contains(m.owners, "target:"+k[1]) }) {
			errs = append(errs, xerrors.Wrapf(errExempt, "%s の %s", k[0], k[1]))
		}
	}
	return errs
}

// exempt は、印が証拠を問わない表 exempts の組に当たるかを返します。
func exempt(m *marker, exempts map[[2]string]string) bool {
	for k := range exempts {
		if m.Tool == k[0] && slices.Contains(m.owners, "target:"+k[1]) {
			return true
		}
	}
	return false
}

// hookTargets は、git の hook の設定が make で呼ぶ target を返します。読めなければ誤りです。
func hookTargets(root string) ([]string, error) {
	data, err := os.ReadFile(filepath.Clean(filepath.Join(root, hookFile)))
	if err != nil {
		return nil, xerrors.Wrap(errHooks, hookFile)
	}
	var out []string
	for _, m := range hookMakeRe.FindAllStringSubmatch(string(data), -1) {
		out = append(out, m[1])
	}
	return out, nil
}

// report は、道具ごとに証拠の在る区分を出します。
func report(out io.Writer, tools map[string]facts) {
	names := make([]string, 0, len(tools))
	for n := range tools {
		names = append(names, n)
	}
	sort.Strings(names)
	cats := make([]string, 0, len(categories))
	for c := range categories {
		cats = append(cats, c)
	}
	sort.Strings(cats)
	for _, n := range names {
		var have []string
		for _, c := range cats {
			if tools[n].has(categories[c]) {
				have = append(have, c)
			}
		}
		fmt.Fprintf(out, "%s: %s\n", n, strings.Join(have, ","))
	}
}

// listDeps は、モジュールの根 scripts の下の <tool> から辿れるこのモジュールの package の、非テストの Go のファイルを返します。
func listDeps(scripts, tool string) ([]pkgFiles, error) {
	cmd := exec.CommandContext(context.Background(), "go", "-C", scripts, "list", "-deps", "-f", //nolint:gosec // G204: tool は toolRe に当たる字面の名前だけ
		`{{if .Module}}{{if .Module.Main}}{{.Dir}}{{"\t"}}{{join .GoFiles " "}}{{end}}{{end}}`, "./"+tool)
	cmd.Env = append(os.Environ(), "GOWORK=off")
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var pkgs []pkgFiles
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		dir, files, ok := strings.Cut(l, "\t")
		if !ok || dir == "" {
			continue
		}
		pkgs = append(pkgs, pkgFiles{Dir: filepath.Clean(dir), Files: strings.Fields(files)})
	}
	if len(pkgs) == 0 {
		return nil, errDeps
	}
	return pkgs, nil
}
