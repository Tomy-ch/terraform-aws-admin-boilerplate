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

	"gopkg.in/yaml.v3"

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

// hookTargetRe と hookVarRe は、hook の run の make の target と、target の後ろに許す変数の代入。redirectRe はリダイレクトの
// 語で、宛先が同じ語に無ければ（m[1] が空）次の語が宛先である。
var (
	redirectRe   = regexp.MustCompile(`^[0-9]*(?:>>?|<)(&?[0-9]+|&?-|[^&].*)?$`)
	hookTargetRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	hookVarRe    = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*=[^-\s]\S*$`)
)

// hookMakeTarget は、hook の run が make で1つの target の recipe を走らせるなら、その target を返します。run の最初の
// シェルのコマンドの語を引用を外して読み、リダイレクトとその宛先を除いて、make の option は target の前の -s だけ、target の
// 後ろは変数の代入だけを許す（-n などの recipe を走らせない option を、どの位置でも読み飛ばさない）。
func hookMakeTarget(run string) (string, bool) {
	words, _, err := shellWords(run)
	if err != nil {
		return "", false
	}
	var f []string
	for i := 0; i < len(words); i++ {
		w := words[i]
		if m := redirectRe.FindStringSubmatch(w); m != nil {
			if m[1] == "" {
				i++ // 宛先が次の語
			}
			continue
		}
		f = append(f, w)
	}
	if len(f) < 2 || f[0] != "make" {
		return "", false
	}
	i := 1
	for i < len(f) && f[i] == "-s" {
		i++
	}
	if i >= len(f) || !hookTargetRe.MatchString(f[i]) {
		return "", false
	}
	for _, a := range f[i+1:] {
		if !hookVarRe.MatchString(a) {
			return "", false
		}
	}
	return f[i], true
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
	var errs []error
	seen := map[string]bool{}
	usedExempt := map[[3]string]bool{}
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
		target := targetOf(c.owner)
		for _, m := range found {
			m.used = true
			github = github || slices.Contains(m.Categories, "github")
			for _, cat := range m.Categories {
				if len(c.targets) == 1 {
					if ex, ok := exempts[[2]string{c.Tool, target}]; ok && slices.Contains(ex.Categories, cat) {
						usedExempt[[3]string{c.Tool, target, cat}] = true
						continue
					}
				}
				ok := tools[c.Tool].has(categories[cat])
				switch {
				case categories[cat].hook:
					// 規則のどの target から起動しても毎回の hook の起動であることを要する。
					ok = len(c.targets) > 0 && !slices.ContainsFunc(c.targets, func(t string) bool { return !slices.Contains(hooks, t) })
				case categories[cat].ci:
					ok = usesCI(c.text, tools[c.Tool])
				}
				id := fmt.Sprintf("%s:%d:%s:%s", m.File, m.Line, cat, target)
				if !ok && !seen[id] {
					seen[id] = true
					errs = append(errs, xerrors.Wrapf(errEvidence, "%s:%d: %s の %s（%s:%d の呼び出し）", m.File, m.Line, m.Tool, cat, c.File, c.Line))
				}
			}
		}
		if strings.Contains(c.Prefix, "GITHUB") && !github {
			errs = append(errs, xerrors.Wrapf(errGitHub, "%s:%d: %s", c.File, c.Line, c.Tool))
		}
	}
	for _, m := range markers {
		if !m.used {
			errs = append(errs, xerrors.Wrapf(errStale, "%s:%d: %s", m.File, m.Line, m.Tool))
		}
	}
	for k, ex := range exempts {
		for _, cat := range ex.Categories {
			if !usedExempt[[3]string{k[0], k[1], cat}] {
				errs = append(errs, xerrors.Wrapf(errExempt, "%s の %s の %s", k[0], k[1], cat))
			}
		}
	}
	return errs
}

// targetOf は、持ち主が規則の target ならその名前を、そうでなければ空を返します。
func targetOf(owner string) string {
	t, _ := strings.CutPrefix(owner, "target:")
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
