// runner-token-lint は、GitHub の token が運用機構のビルドとコンテナの環境へ渡らず、
// 起動した道具にだけ渡ることを検査します（ADR-0503 決定4）。
//
// 解いている問題:
//
// **token を外す形は make の字面にしか無い。** `.makefiles/runner.mk` の GitHub 用の前置きは、
// `go build` を `unset` の subshell で走らせ、token を道具の起動にだけ渡す。`unset` を1つ消しても、
// 新しい前置きが token を渡しても、ビルドも検査も通る。字面を読んで落とすほかに気付く手段が無い。
//
// 見るもの:
//
//   - GitHub 用の前置き（githubLaunchers）が在り、それぞれが道具のビルドをちょうど1回、token の
//     変数を外した subshell の中で行い、token を subshell の後の起動の直前にだけ置くこと。
//   - ツールランナーの前置き（COMPOSE_RUN）が触れる token は HOST_GITHUB_TOKEN だけであること。
//   - ほかの変数が token の変数に触れないこと。新しい前置きが token を渡すなら、この一覧に足して
//     同じ形の検査に載せる。
//   - docker-compose.yaml で token の変数が現れるのは、トップレベルの secrets の environment だけで
//     あること（イメージの build の secret。決定12）。service の environment・build の args などに
//     現れれば、コンテナの環境か build 引数へ渡る。中身を読めない env_file は置かせない。
package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"terraform-aws-boilerplate/scripts/lib/lintreport"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const (
	defaultRunnerPath  = ".makefiles/runner.mk"
	defaultComposePath = "docker-compose.yaml"
)

// composeLauncher は、ツールランナーの前置きです。token はイメージの build の secret のために
// hostGitHubVar を通してだけ受ける。
const (
	composeLauncher = "COMPOSE_RUN"
	hostGitHubVar   = "HOST_GITHUB_TOKEN"
)

// githubLaunchers は、token を起動した道具に渡してよい前置きです。
var githubLaunchers = []string{"RUN_SCRIPT_HOST_GITHUB", "RUN_SCRIPT_HOST_GITHUB_ARGS"}

// tokenMarkers は、token の変数とその出所です。
var tokenMarkers = []string{"GITHUB_TOKEN", "GH_TOKEN", "gh auth token"}

// buildUnsets は、ビルドの subshell が外す変数です。MAKEFLAGS・MFLAGS はコマンドラインの変数を運ぶ。
var buildUnsets = []string{"GITHUB_TOKEN", "GH_TOKEN", "MAKEFLAGS", "MFLAGS"}

const buildCommand = "go -C scripts build"

var (
	errUnreadable = xerrors.New("検査対象を読み取れません")
	errFindings   = xerrors.New("token の渡し方が決定4 の形ではありません")
	errCanary     = xerrors.New("canary を落とせません。検査が働いていません")
)

var definition = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)\s*(?:::=|:=|\?=|\+=|=)\s*(.*)$`)

func main() {
	log.SetFlags(0)
	if err := run(os.Args[1:], os.Stdout); err != nil {
		if xerrors.Is(err, errFindings) {
			log.Fatalf("❌ runner-token-lint: %v", err)
		}
		log.Printf("❌ runner-token-lint: %v", err)
		os.Exit(2)
	}
}

func run(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("runner-token-lint", flag.ContinueOnError)
	fs.SetOutput(out)
	runner := fs.String("runner", defaultRunnerPath, "検査する runner.mk のパス")
	compose := fs.String("compose", defaultComposePath, "検査する docker-compose.yaml のパス")
	if err := fs.Parse(args); err != nil {
		return xerrors.Wrap(err, "引数の解釈")
	}

	if err := runCanary(); err != nil {
		return err
	}
	fmt.Fprintln(out, "✅ canary: 落ちるべき前置きをすべて落としました")

	raw, err := os.ReadFile(filepath.Clean(*runner))
	if err != nil {
		return xerrors.Wrapf(errUnreadable, "%s: %v", *runner, err)
	}

	composeRaw, err := os.ReadFile(filepath.Clean(*compose))
	if err != nil {
		return xerrors.Wrapf(errUnreadable, "%s: %v", *compose, err)
	}

	defs := readDefs(string(raw))
	findings := judge(*runner, defs)
	composeFindings, err := judgeCompose(*compose, composeRaw)
	if err != nil {
		return err
	}
	findings = append(findings, composeFindings...)
	if len(findings) > 0 {
		fmt.Fprintf(out, "❌ runner-token-lint: %d 件\n\n", len(findings))
		fmt.Fprintln(out, lintreport.Format(findings))
		return xerrors.Wrapf(errFindings, "%d 件", len(findings))
	}

	fmt.Fprintf(out, "✅ runner-token-lint: %s の変数 %d 件を読み、GitHub 用の前置き %d 件が token をビルドに渡さず起動にだけ渡すことと、%s が token を build の secret にだけ渡すことを確かめました\n",
		*runner, len(defs), len(githubLaunchers), *compose)
	return nil
}

// def は、make の変数の定義1つです。line は定義が始まる行（1始まり）。
type def struct {
	name  string
	value string
	line  int
}

// readDefs は、行の継続をつないだ論理行から、変数の定義を読みます。
//
// コメントの行と、レシピの行（タブで始まる）は読まない。define ... endef は本文を値として読む。
func readDefs(src string) []def {
	var defs []def
	lines := strings.Split(src, "\n")
	for i := 0; i < len(lines); i++ {
		start := i
		raw := lines[i]
		if strings.HasPrefix(raw, "\t") {
			continue
		}
		logical := strings.TrimRight(raw, " ")
		for strings.HasSuffix(logical, `\`) && i+1 < len(lines) {
			i++
			logical = strings.TrimSuffix(logical, `\`) + " " + strings.TrimSpace(lines[i])
		}
		trimmed := strings.TrimSpace(logical)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if name, ok := strings.CutPrefix(trimmed, "define "); ok {
			var body []string
			for i+1 < len(lines) && strings.TrimSpace(lines[i+1]) != "endef" {
				i++
				body = append(body, lines[i])
			}
			i++
			defs = append(defs, def{name: strings.Fields(name)[0], value: strings.Join(body, "\n"), line: start + 1})
			continue
		}
		if m := definition.FindStringSubmatch(trimmed); m != nil {
			defs = append(defs, def{name: m[1], value: m[2], line: start + 1})
		}
	}
	return defs
}

// judge は、定義の一覧から決定4 の形に合わないものを挙げます。
func judge(path string, defs []def) []lintreport.Finding {
	var findings []lintreport.Finding
	add := func(line int, format string, a ...any) {
		findings = append(findings, lintreport.Finding{File: path, Line: line, Message: fmt.Sprintf(format, a...)})
	}

	for _, name := range append(slices.Clone(githubLaunchers), composeLauncher, hostGitHubVar) {
		if !slices.ContainsFunc(defs, func(d def) bool { return d.name == name }) {
			add(1, "前置き %s が見つかりません", name)
		}
	}

	for _, d := range defs {
		if slices.Contains(githubLaunchers, d.name) {
			for _, msg := range checkGitHubLauncher(d.value) {
				add(d.line, "%s: %s", d.name, msg)
			}
			continue
		}
		if d.name == hostGitHubVar {
			continue
		}
		if d.name == composeLauncher {
			if len(tokenRefs(strings.ReplaceAll(d.value, "$("+hostGitHubVar+")", ""))) > 0 {
				add(d.line, "%s が %s を通さずに token の変数に触れています", d.name, hostGitHubVar)
			}
			continue
		}
		if len(tokenRefs(d.value)) > 0 {
			add(d.line, "%s は GitHub 用の前置きではないのに token の変数に触れています。token を渡すなら githubLaunchers に足し、同じ形にしてください", d.name)
		}
	}

	lintreport.Sort(findings)
	return findings
}

// checkGitHubLauncher は、GitHub 用の前置き1つの値を判定します。
func checkGitHubLauncher(v string) []string {
	if n := strings.Count(v, buildCommand); n != 1 {
		return []string{fmt.Sprintf("道具のビルド（%s）がちょうど1回ではありません（%d 回）", buildCommand, n)}
	}
	build := strings.Index(v, buildCommand)

	open := strings.LastIndex(v[:build], "(unset ")
	if open < 0 {
		return []string{"道具のビルドが unset の subshell の中にありません"}
	}
	closing := matchParen(v, open)
	if closing < 0 || closing < build {
		return []string{"道具のビルドが unset の subshell の中にありません"}
	}

	var msgs []string
	unsetEnd := strings.Index(v[open:], ";")
	if unsetEnd < 0 || open+unsetEnd > build {
		return []string{"unset の後に ; が無く、ビルドと分かれていません"}
	}
	unsetEnd += open
	words := strings.Fields(v[open+len("(unset ") : unsetEnd])
	for _, name := range buildUnsets {
		if !slices.Contains(words, name) {
			msgs = append(msgs, fmt.Sprintf("ビルドの subshell が %s を外していません", name))
		}
	}

	exec := strings.Index(v[closing:], " exec ")
	if exec < 0 {
		return append(msgs, "subshell の後に道具の起動（exec）がありません")
	}
	exec += closing
	if strings.Contains(strings.TrimLeft(v[closing+1:exec], " ;"), ";") {
		msgs = append(msgs, "token の代入と道具の起動が1つのコマンドになっていません")
	}

	for _, at := range tokenRefs(v) {
		inUnset := at > open && at < unsetEnd
		beforeExec := at > closing && at < exec
		if !inUnset && !beforeExec {
			msgs = append(msgs, "token の変数が、unset と起動の直前の代入の外に現れます")
			break
		}
	}
	return msgs
}

// matchParen は、v[open] の "(" に対応する ")" の位置を返します。無ければ -1。
// make の $( ) もシェルの ( ) も同じ深さで数える。
func matchParen(v string, open int) int {
	depth := 0
	for i := open; i < len(v); i++ {
		switch v[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// tokenRefs は、v の中の token の変数とその出所の位置を返します。
func tokenRefs(v string) []int {
	var at []int
	for _, m := range tokenMarkers {
		for i := 0; ; {
			j := strings.Index(v[i:], m)
			if j < 0 {
				break
			}
			at = append(at, i+j)
			i += j + len(m)
		}
	}
	slices.Sort(at)
	return at
}

// judgeCompose は、docker-compose.yaml の中で token の変数が現れる場所を判定します。
//
// 許すのはトップレベルの secrets.<名前>.environment の値だけである。ほかの場所（service の
// environment・build の args・command など）に現れれば、コンテナの環境か build 引数へ渡る。
// env_file は中身を読めないので、どこにも置かせない。読めない YAML と service が0件は errUnreadable。
func judgeCompose(path string, raw []byte) ([]lintreport.Finding, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, xerrors.Wrapf(errUnreadable, "%s: YAML として読めません: %v", path, err)
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, xerrors.Wrapf(errUnreadable, "%s: トップレベルが mapping ではありません", path)
	}
	root := doc.Content[0]
	services := mappingValue(root, "services")
	if services == nil || services.Kind != yaml.MappingNode || len(services.Content) == 0 {
		return nil, xerrors.Wrapf(errUnreadable, "%s: services が1件もありません", path)
	}

	var findings []lintreport.Finding
	add := func(line int, format string, a ...any) {
		findings = append(findings, lintreport.Finding{File: path, Line: line, Message: fmt.Sprintf(format, a...)})
	}

	var walk func(n *yaml.Node, keys []string)
	walk = func(n *yaml.Node, keys []string) {
		switch n.Kind {
		case yaml.AliasNode:
			walk(n.Alias, keys)
		case yaml.MappingNode:
			for i := 0; i+1 < len(n.Content); i += 2 {
				k, v := n.Content[i], n.Content[i+1]
				if k.Value == "env_file" {
					add(k.Line, "%s に env_file があります。中身を読めないので、token が入らないことを確かめられません", strings.Join(keys, "."))
				}
				if len(tokenRefs(k.Value)) > 0 {
					add(k.Line, "%s の key %s が token の変数です。token はトップレベルの secrets の environment からだけ渡してください", strings.Join(keys, "."), k.Value)
				}
				walk(v, append(slices.Clone(keys), k.Value))
			}
		case yaml.SequenceNode:
			for _, c := range n.Content {
				walk(c, keys)
			}
		case yaml.ScalarNode:
			if len(tokenRefs(n.Value)) == 0 {
				return
			}
			if len(keys) == 3 && keys[0] == "secrets" && keys[2] == "environment" {
				return
			}
			add(n.Line, "%s が token の変数（%s）を持ちます。token はトップレベルの secrets の environment からだけ渡してください", strings.Join(keys, "."), n.Value)
		}
	}
	walk(root, nil)

	lintreport.Sort(findings)
	return findings, nil
}

// mappingValue は、mapping の key の値を返します。無ければ nil。
func mappingValue(m *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

// canaryRunner と canaryCompose は、canary を組み立てる土台にする決定4 の形です。
const canaryRunner = `HOST_GITHUB_TOKEN = GITHUB_TOKEN="$${GITHUB_TOKEN:-$$(gh auth token)}"
COMPOSE_RUN = $(HOST_GITHUB_TOKEN) sh -c 'docker compose build "$$1"; exec docker compose run "$$@"' compose-run $(1)
RUN_SCRIPT_HOST_GITHUB = sh -c '(unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS; go -C scripts build -o x ./$(1)); GITHUB_TOKEN="$$(gh auth token)" exec ./x'
RUN_SCRIPT_HOST_GITHUB_ARGS = sh -c '(unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS; go -C scripts build -o x ./$(1)); GITHUB_TOKEN="$$(gh auth token)" exec ./x'
`

// editorconfig-checker-disable -- canary の YAML は空白の字下げが要る。撤回: canary を外部ファイルへ移したとき
const canaryCompose = `services:
  runner:
    build:
      secrets: [github_token]
    environment:
      HOME: /tmp
secrets:
  github_token:
    environment: GITHUB_TOKEN
`

// editorconfig-checker-enable

type canaryCase struct {
	runner  string
	compose string
}

// canaryCases は、本走査の前に落ちることを確かめる形です。
var canaryCases = map[string]canaryCase{
	"unset が無い": {
		runner:  strings.Replace(canaryRunner, "RUN_SCRIPT_HOST_GITHUB = sh -c '(unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS; ", "RUN_SCRIPT_HOST_GITHUB = sh -c '(", 1),
		compose: canaryCompose,
	},
	"build の前に token を export する": {
		runner:  strings.Replace(canaryRunner, "RUN_SCRIPT_HOST_GITHUB = sh -c '(", `RUN_SCRIPT_HOST_GITHUB = sh -c 'export GITHUB_TOKEN="$$(gh auth token)"; (`, 1),
		compose: canaryCompose,
	},
	"GitHub 用の前置きが無い": {
		runner:  strings.Replace(canaryRunner, "RUN_SCRIPT_HOST_GITHUB_ARGS", "RUN_SCRIPT_HOST_OTHER", 1),
		compose: canaryCompose,
	},
	"ほかの前置きが token を渡す": {
		runner:  canaryRunner + "RUN_SCRIPT_HOST = sh -c 'go -C scripts build -o x ./$(1); GITHUB_TOKEN=\"$$(gh auth token)\" exec ./x'\n",
		compose: canaryCompose,
	},
	"ツールランナーの前置きが token を直に渡す": {
		runner:  strings.Replace(canaryRunner, "COMPOSE_RUN = $(HOST_GITHUB_TOKEN)", `COMPOSE_RUN = GH_TOKEN="$$(gh auth token)"`, 1),
		compose: canaryCompose,
	},
	"service の environment に token を足す": {
		runner:  canaryRunner,
		compose: strings.Replace(canaryCompose, "HOME: /tmp", "HOME: /tmp\n      GITHUB_TOKEN: ${GITHUB_TOKEN}", 1),
	},
	"secrets を経ずに build 引数で渡す": {
		runner:  canaryRunner,
		compose: strings.Replace(canaryCompose, "secrets: [github_token]", "args:\n        TOKEN: ${GH_TOKEN}", 1),
	},
	"env_file を置く": {
		runner:  canaryRunner,
		compose: strings.Replace(canaryCompose, "    environment:\n      HOME", "    env_file: .env\n    environment:\n      HOME", 1),
	},
}

// runCanary は、土台の形が通り、canaryCases がどれも落ちることを確かめます。
func runCanary() error {
	if err := canaryVerdict(canaryCase{runner: canaryRunner, compose: canaryCompose}); err != nil {
		return xerrors.Wrapf(errCanary, "土台の形を落とします: %v", err)
	}
	names := make([]string, 0, len(canaryCases))
	for name := range canaryCases {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if canaryVerdict(canaryCases[name]) == nil {
			return xerrors.Wrapf(errCanary, "「%s」を落としません", name)
		}
	}
	return nil
}

// canaryVerdict は、1つの組を判定し、違反があればエラーを返します。
func canaryVerdict(c canaryCase) error {
	findings := judge("canary", readDefs(c.runner))
	composeFindings, err := judgeCompose("canary", []byte(c.compose))
	if err != nil {
		return err
	}
	findings = append(findings, composeFindings...)
	if len(findings) > 0 {
		return xerrors.Newf("%d 件: %s", len(findings), findings[0].Message)
	}
	return nil
}
