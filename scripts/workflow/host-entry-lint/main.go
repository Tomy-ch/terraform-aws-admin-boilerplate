// Package main は、運用機構をホストで起動する make の入口が、ADR-0503 決定4 の区分の印を持ち、起動する道具がその区分の
// 前提を使うコードを持つことを確かめるツール。
//
//	check   印と証拠を検査する
//	report  ホストで起動する道具ごとに、証拠の在る区分を出す（印を書くときに読む。検査ではない）
//
// 印は、入口の宣言の直上のコメントの塊に置く `# host(<区分>/<道具>): <区分>[,<区分>] — <理由>` の行。区分の語彙と証拠は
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

	"gopkg.in/yaml.v3"

	"scripts/lib/makedecl"
	"scripts/lib/xerrors"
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

// hookRunRe は、hook の run のうち、make で1つの target の recipe を走らせる形（許す形）。option は target の前の -s だけ、
// target の後ろは値に空白と引用を含まない変数の代入、標準出力・標準エラーの /dev/null への捨て方、末尾の `|| true` だけを
// 許す。ほかの形（-n などの option、引用、別のコマンド）は、recipe を走らせるか字面から決まらないので証拠にしない。
var hookRunRe = regexp.MustCompile(`^make(?: -s)* ([a-z0-9][a-z0-9-]*)(?: [A-Z_][A-Z0-9_]*=[A-Za-z0-9_./:][A-Za-z0-9_./:-]*)*(?: (?:[12]?>/dev/null|2>&1))*(?: \|\| true)?$`)

// hookMakeTarget は、hook の run が hookRunRe の形なら、その target を返します。
func hookMakeTarget(run string) (string, bool) {
	m := hookRunRe.FindStringSubmatch(strings.TrimSpace(run))
	if m == nil {
		return "", false
	}
	return m[1], true
}

func main() {
	log.SetFlags(0)
	code, err := run(os.Args[1:], ".", func(tool string) ([]pkgFiles, error) { return listDeps("scripts", tool) }, noEvidence, os.Stdout)
	if err != nil {
		log.Print("❌ host-entry-lint: ", err)
	}
	os.Exit(code)
}

func run(args []string, root string, deps depsFunc, exempts map[[2]string]exemption, out io.Writer) (int, error) {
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

// check は、呼び出しごとに印を探し、その呼び出しについて印の区分ごとに証拠を確かめ、使われない印と表の組を落とします。
// agent-hook と証拠を問わない表は、呼び出しの入口の target で見る（印の別の持ち主の target を借りない）。
func check(calls []call, markers []*marker, tools map[string]facts, hooks []string, exempts map[[2]string]exemption) []error {
	ck := &checker{tools: tools, hooks: hooks, exempts: exempts, seen: map[string]bool{}, usedExempt: map[[3]string]bool{}}
	for _, c := range calls {
		ck.call(c, markers)
	}
	for _, m := range markers {
		if !m.used {
			ck.errs = append(ck.errs, xerrors.Wrapf(errStale, posToolFormat, m.File, m.Line, m.Tool))
		}
	}
	for k, ex := range exempts {
		for _, cat := range ex.Categories {
			if !ck.usedExempt[[3]string{k[0], k[1], cat}] {
				ck.errs = append(ck.errs, xerrors.Wrapf(errExempt, "%s の %s の %s", k[0], k[1], cat))
			}
		}
	}
	return ck.errs
}

// posToolFormat は、誤りに添える、ファイル・行・道具の書式。
const posToolFormat = "%s:%d: %s"

// checker は、check の検査の状態。seen は報告した証拠の欠け（印・区分・target の組）、usedExempt は使われた表の組を持つ。
type checker struct {
	tools      map[string]facts
	hooks      []string
	exempts    map[[2]string]exemption
	seen       map[string]bool
	usedExempt map[[3]string]bool
	errs       []error
}

// call は、呼び出し c の印を探して使われたことにし、印の区分ごとに証拠を確かめ、欠けを errs に足します。
func (ck *checker) call(c call, markers []*marker) {
	found := markersFor(c, markers)
	if len(found) == 0 {
		ck.errs = append(ck.errs, xerrors.Wrapf(errUnmarked, posToolFormat, c.File, c.Line, c.Tool))
		return
	}
	github := false
	for _, m := range found {
		m.used = true
		github = github || slices.Contains(m.Categories, "github")
		for _, cat := range m.Categories {
			ck.category(c, m, cat)
		}
	}
	if strings.Contains(c.Prefix, "GITHUB") && !github {
		ck.errs = append(ck.errs, xerrors.Wrapf(errGitHub, posToolFormat, c.File, c.Line, c.Tool))
	}
}

// category は、呼び出し c について印 m の区分 cat を確かめます。証拠を問わない表の組に当たれば使われたことにし、証拠が
// 無ければ、同じ印・区分・target の組につき1度だけ errEvidence を errs に足す。
func (ck *checker) category(c call, m *marker, cat string) {
	target := targetOf(c.owner)
	if len(c.targets) == 1 {
		if ex, ok := ck.exempts[[2]string{c.Tool, target}]; ok && slices.Contains(ex.Categories, cat) {
			ck.usedExempt[[3]string{c.Tool, target, cat}] = true
			return
		}
	}
	if callHasEvidence(c, ck.tools[c.Tool], ck.hooks, cat) {
		return
	}
	id := fmt.Sprintf("%s:%d:%s:%s", m.File, m.Line, cat, target)
	if ck.seen[id] {
		return
	}
	ck.seen[id] = true
	ck.errs = append(ck.errs, xerrors.Wrapf(errEvidence, "%s:%d: %s の %s（%s:%d の呼び出し）", m.File, m.Line, m.Tool, cat, c.File, c.Line))
}

// markersFor は、markers のうち、c と同じファイル・道具で、c の持ち主を持ち主に含む印を返します。
func markersFor(c call, markers []*marker) []*marker {
	var found []*marker
	for _, m := range markers {
		if m.File == c.File && m.Tool == c.Tool && slices.Contains(m.owners, c.owner) {
			found = append(found, m)
		}
	}
	return found
}

// callHasEvidence は、呼び出し c が区分 cat の証拠を持つかを返します。agent-hook は規則のどの target も hooks に在ること、
// ci-runner は呼び出しの字面と道具の事実 fa、ほかの区分は fa で見る。
func callHasEvidence(c call, fa facts, hooks []string, cat string) bool {
	cg := categories[cat]
	switch {
	case cg.hook:
		return len(c.targets) > 0 && !slices.ContainsFunc(c.targets, func(t string) bool { return !slices.Contains(hooks, t) })
	case cg.ci:
		return usesCI(c.text, fa)
	}
	return fa.has(cg)
}

// targetOf は、持ち主が規則の target ならその名前を、そうでなければ空を返します。
func targetOf(owner string) string {
	t, _ := strings.CutPrefix(owner, targetOwnerPrefix)
	if t == owner {
		return ""
	}
	return t
}

// hookConfig は、git の hook の設定の、hook ごとの commands。
type hookConfig map[string]struct {
	Commands map[string]map[string]any `yaml:"commands"`
}

// hookTargets は、git の hook の設定の commands のうち、条件（glob・files・skip・only）を持たずに毎回走るものが、run の
// 先頭の make で呼ぶ target を返します。読めないか解釈できなければ誤りです。
func hookTargets(root string) ([]string, error) {
	data, err := os.ReadFile(filepath.Clean(filepath.Join(root, hookFile)))
	if err != nil {
		return nil, xerrors.Wrap(errHooks, hookFile)
	}
	var cfg hookConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, xerrors.Wrapf(errHooks, "%s を解釈できません", hookFile)
	}
	var out []string
	for _, h := range cfg {
		for _, cmd := range h.Commands {
			run, ok := cmd["run"].(string)
			if !ok {
				return nil, xerrors.Wrapf(errHooks, "%s の run が文字列でない command があります", hookFile)
			}
			if slices.ContainsFunc([]string{"glob", "files", "skip", "only"}, func(k string) bool { _, ok := cmd[k]; return ok }) {
				continue
			}
			if t, ok := hookMakeTarget(run); ok {
				out = append(out, t)
			}
		}
	}
	sort.Strings(out)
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
	cmd := exec.CommandContext(context.Background(), "go", "-C", scripts, "list", "-deps", "-f", //nolint:gosec // G204: tool は tooldir.Valid に当たる字面の置き場だけ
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
