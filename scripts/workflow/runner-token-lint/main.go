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
	"bytes"
	"errors"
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

	"scripts/lib/lintreport"
	"scripts/lib/xerrors"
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
	// composeHostLauncher は、composeLauncher が token を渡したまま compose-run を起動する前置きです。
	composeHostLauncher = "RUN_SCRIPT_HOST_ARGS"
)

// githubLaunchers は、token を起動した道具に渡してよい前置きです。
var githubLaunchers = []string{"RUN_SCRIPT_HOST_GITHUB", "RUN_SCRIPT_HOST_GITHUB_ARGS"}

// tokenMarker は、token の変数とその出所（gh auth token。語の間の空白の数は問わない）です。
var tokenMarker = regexp.MustCompile(`GITHUB_TOKEN|GH_TOKEN|gh\s+auth\s+token`)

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

	if err := runCanary(canaryCases); err != nil {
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
// コメントの行は読まない。define ... endef は本文を値として読む。override・export の付いた代入も
// 定義として読む。定義として読めない行（レシピ、条件分岐の行など）が token の変数に触れていれば、
// 名前の空の定義として返し、judge が落とす —— 読めない形で token を渡す行を見逃さない。
func readDefs(src string) []def {
	var defs []def
	lines := strings.Split(src, "\n")
	for i := 0; i < len(lines); i++ {
		start := i
		if strings.HasPrefix(lines[i], "\t") {
			if d, ok := unreadableDef(lines[i], start+1); ok {
				defs = append(defs, d)
			}
			continue
		}
		var logical string
		logical, i = joinContinued(lines, i)
		trimmed := strings.TrimSpace(logical)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if name, ok := strings.CutPrefix(trimmed, "define "); ok {
			var body string
			body, i = defineBody(lines, i)
			defs = append(defs, def{name: strings.Fields(name)[0], value: body, line: start + 1})
			continue
		}
		if d, ok := readAssignment(trimmed, start+1); ok {
			defs = append(defs, d)
		}
	}
	return defs
}

// joinContinued は、lines[i] から行の継続（行末の \）をつないだ論理行と、その最後の行の添字を返します。
func joinContinued(lines []string, i int) (string, int) {
	logical := strings.TrimRight(lines[i], " ")
	for strings.HasSuffix(logical, `\`) && i+1 < len(lines) {
		i++
		logical = strings.TrimSuffix(logical, `\`) + " " + strings.TrimSpace(lines[i])
	}
	return logical, i
}

// defineBody は、lines[i] の define に続く endef までの本文と、endef の行の添字を返します。endef が
// 無ければ、末尾までを本文とする。
func defineBody(lines []string, i int) (string, int) {
	var body []string
	for i+1 < len(lines) && strings.TrimSpace(lines[i+1]) != "endef" {
		i++
		body = append(body, lines[i])
	}
	return strings.Join(body, "\n"), i + 1
}

// readAssignment は、論理行1つを変数の代入として読みます。代入として読めない行は、token の変数に
// 触れていれば名前の空の定義として返す。
func readAssignment(trimmed string, line int) (def, bool) {
	if m := definition.FindStringSubmatch(stripModifiers(trimmed)); m != nil {
		return def{name: m[1], value: m[2], line: line}, true
	}
	return unreadableDef(trimmed, line)
}

// stripModifiers は、代入の頭の override・export を、重なりも含めて外します。
func stripModifiers(body string) string {
	for {
		rest, ok := strings.CutPrefix(body, "override ")
		if !ok {
			rest, ok = strings.CutPrefix(body, "export ")
		}
		if !ok {
			return body
		}
		body = strings.TrimSpace(rest)
	}
}

// unreadableDef は、定義として読めない行 v が token の変数に触れていれば、名前の空の定義として返します。
func unreadableDef(v string, line int) (def, bool) {
	if len(tokenRefs(v)) == 0 {
		return def{}, false
	}
	return def{value: v, line: line}, true
}

// judge は、定義の一覧から決定4 の形に合わないものを挙げます。
func judge(path string, defs []def) []lintreport.Finding {
	var findings []lintreport.Finding
	for _, name := range missingLaunchers(defs) {
		findings = append(findings, lintreport.Finding{File: path, Line: 1, Message: fmt.Sprintf("前置き %s が見つかりません", name)})
	}
	for _, d := range defs {
		for _, msg := range judgeDef(d) {
			findings = append(findings, lintreport.Finding{File: path, Line: d.line, Message: msg})
		}
	}
	lintreport.Sort(findings)
	return findings
}

// missingLaunchers は、決定4 が在ることを求める前置きのうち、定義の一覧に無いものを返します。composeLauncher が起動に
// 使う composeHostLauncher も求める。
func missingLaunchers(defs []def) []string {
	var missing []string
	for _, name := range append(slices.Clone(githubLaunchers), composeLauncher, hostGitHubVar, composeHostLauncher) {
		if !slices.ContainsFunc(defs, func(d def) bool { return d.name == name }) {
			missing = append(missing, name)
		}
	}
	return missing
}

// judgeDef は、定義1つが決定4 の形に合わない理由を返します。合っていれば nil。
func judgeDef(d def) []string {
	switch {
	case d.name == "":
		return []string{"変数の定義として読めない行が token の変数に触れています"}
	case d.name == "GITHUB_TOKEN" || d.name == "GH_TOKEN":
		return []string{fmt.Sprintf("変数 %s は token の変数そのものです。make の変数として定義しないでください", d.name)}
	case slices.Contains(githubLaunchers, d.name):
		return prefixed(d.name, checkGitHubLauncher(d.name, d.value)...)
	case d.name == hostGitHubVar:
		return prefixed(d.name, checkHostToken(d.value))
	case d.name == composeLauncher:
		return prefixed(d.name, checkComposeLauncher(d.value))
	case isHostUnset(d):
		return nil
	case len(tokenRefs(d.value)) > 0:
		return []string{d.name + " は GitHub 用の前置きではないのに token の変数に触れています。token を渡すなら githubLaunchers に足し、同じ形にしてください"}
	case hostUnsetValues[d.name] != "":
		return []string{d.name + ": " + composeLauncher + " が token を渡したまま起動するので、ビルドの前に token を外す形でなければなりません。期待する値: " + hostUnsetValues[d.name]}
	}
	return nil
}

// isHostUnset は、d がビルドの環境から token を外すだけのホストの前置きかを返します。token を渡さない
// ので許す。決めた値の全体と一致するものに限る —— unset の字面を値の中から探して除く形は、実行されない
// unset（引数の文字列など）やビルドから離した unset を通す。
func isHostUnset(d def) bool {
	want, ok := hostUnsetValues[d.name]
	return ok && strings.TrimSpace(spaces.ReplaceAllString(d.value, " ")) == want
}

// prefixed は、空でない理由それぞれの頭に変数の名前を付けます。
func prefixed(name string, msgs ...string) []string {
	var out []string
	for _, msg := range msgs {
		if msg != "" {
			out = append(out, name+": "+msg)
		}
	}
	return out
}

// launcherCore は、GitHub 用の前置きが持つべき形のうち、起動の区間です。%s は道具が token を読む変数の名前を選ぶ引数の
// 番号。build ID のディレクトリへ置いた道具（置けなければ自分の一時ディレクトリの道具）を、token の変数への代入を前に
// 置いて exec する。
const launcherCore = `$(or $(%[1]s),GITHUB_TOKEN)="$${$(or $(%[1]s),GITHUB_TOKEN):-$$(gh auth token 2>/dev/null || true)}" exec "$$d/$(notdir $(1))"`

// buildUnset は、ビルドの subshell の頭で token と make のコマンドラインの変数を外す字面です。unset が落ちたらビルドに
// 進まないよう && でつなぐ（|| の左の subshell には set -e が効かない）。
const buildUnset = "(unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && "

// buildRun は、ビルドの subshell の残りの字面です。ビルドは launcherPrologue が mktemp -d で作った自分だけの一時
// ディレクトリへ行う（.makefiles/runner.mk）。
const buildRun = `go -C scripts build -o "$$d/$(notdir $(1))" ./$(1)) || { rc=$$?; rmdir "$$d" || true; exit $$rc; }; `

// launcherPrologue は、前置きの頭の字面です。自分の一時ディレクトリを作る。
const launcherPrologue = `sh -c 'set -eu; export GOWORK=off; mkdir -p $(SCRIPT_BIN); d=$$(mktemp -d "$$PWD/$(SCRIPT_BIN)/.run.$(notdir $(1)).tmp.XXXXXX"); `

// launcherPlace は、ビルドした道具を build ID のディレクトリへ置いて起動する置き場を d に決め、起動するディレクトリを除いて
// 60分使われていない同じ道具のディレクトリを消す字面です。build ID の読み取りは token を外した subshell で行う。
const launcherPlace = `if id=$$( (unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && go tool buildid "$$d/$(notdir $(1))")) && ` +
	`id=$$(printf "%s" "$$id" | sed "s|/|_|g") && [ -n "$$id" ]; then t="$$PWD/$(SCRIPT_BIN)/.run.$(notdir $(1)).$$id"; ` +
	`if mkdir "$$t" 2>/dev/null; then if mv -f "$$d/$(notdir $(1))" "$$t/$(notdir $(1))"; then rmdir "$$d" || true; d="$$t"; fi; ` +
	`elif touch -c "$$t" 2>/dev/null || true; [ -x "$$t/$(notdir $(1))" ]; then rm -rf "$$d" || true; d="$$t"; fi; fi; ` +
	`find "$$PWD/$(SCRIPT_BIN)" -maxdepth 1 -type d -name ".run.$(notdir $(1)).*" ! -path "$$d" -mmin +60 -exec rm -rf {} + 2>/dev/null || true; `

// hostUnsetValues は、token を渡さずビルドの環境から外すだけのホストの前置きの値の全体です。
var hostUnsetValues = map[string]string{
	"RUN_SCRIPT_HOST_ARGS": launcherPrologue + buildUnset + buildRun + launcherPlace + `exec "$$d/$(notdir $(1))" "$$@"' $(notdir $(1))`,
}

// launcherValues は、GitHub 用の前置きごとの値の全体です。空白の並びを1つの空白に寄せて比べる。
// 全体の字面の一致で見るのは、シェルの読みを推し量る判定が、外し漏れ・別の変数への代入・別の道具の
// 起動・起動の前のシェルの設定（実行の跡を出すものなど）を取りこぼすためである。引数の番号も前置き
// ごとに決まっており、取り違えると token が道具の読む変数に届かない。形を変えるなら、ここを同じ
// 変更で直す。
var launcherValues = map[string]string{
	"RUN_SCRIPT_HOST_GITHUB":      launcherPrologue + buildUnset + buildRun + launcherPlace + fmt.Sprintf(launcherCore, "3") + ` $(2)'`,
	"RUN_SCRIPT_HOST_GITHUB_ARGS": launcherPrologue + buildUnset + buildRun + launcherPlace + fmt.Sprintf(launcherCore, "2") + ` "$$@"' $(notdir $(1))`,
}

// hostGitHubValue は、ツールランナーへ渡す token の値が持つべき形です。compose の secret は環境変数
// GITHUB_TOKEN から読む。
const hostGitHubValue = `GITHUB_TOKEN="$${GITHUB_TOKEN:-$$(gh auth token 2>/dev/null || true)}"`

var spaces = regexp.MustCompile(`\s+`)

// launcherShapeMismatch は、GitHub 用の前置きの値が launcherValues と食い違うときの違反の文です。
const launcherShapeMismatch = "ビルドと起動が決定4 の形ではありません"

// checkGitHubLauncher は、GitHub 用の前置き1つの値を、その前置きの launcherValues と比べます。
func checkGitHubLauncher(name, v string) []string {
	v = strings.TrimSpace(spaces.ReplaceAllString(v, " "))
	if n := strings.Count(v, buildCommand); n != 1 {
		return []string{fmt.Sprintf("道具のビルド（%s）がちょうど1回ではありません（%d 回）", buildCommand, n)}
	}
	want := launcherValues[name]
	if v != want {
		return []string{launcherShapeMismatch + "。期待する値: " + want}
	}
	return nil
}

// checkHostToken は、ツールランナーへ渡す token の値を判定します。
func checkHostToken(v string) string {
	if strings.TrimSpace(v) != hostGitHubValue {
		return "値が " + hostGitHubValue + " ではありません"
	}
	return ""
}

// composeValue は、ツールランナーの前置きの値の全体です。token は hostGitHubVar を1回だけ、
// compose-run を起動する RUN_SCRIPT_HOST_ARGS と同じコマンドの環境の代入として受ける。RUN_SCRIPT_HOST_ARGS は
// compose-run のビルドから token を外し（hostUnsetValues）、compose-run はイメージの build の secret のために
// token を docker compose へ渡す。GitHub 用の前置きと同じく全体の字面の一致で見る —— シェルの読みを推し量る判定は、
// 別のコマンドへの参照、make の参照の展開による区切りの変化、compose の名前を表示するだけの本文を取りこぼす。
// 形を変えるなら、ここを同じ変更で直す。
const composeValue = `RUNNER_UID=$$(id -u) RUNNER_GID=$$(id -g) RUNNER_GIT_COMMON_DIR="$$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null)" $(HOST_GITHUB_TOKEN) $(call RUN_SCRIPT_HOST_ARGS,toolchain/compose-run) -lock "$(CURDIR)/tmp/compose-build.lock" $(1)`

// checkComposeLauncher は、ツールランナーの前置きの値を composeValue と比べます。
func checkComposeLauncher(v string) string {
	ref := "$(" + hostGitHubVar + ")"
	if n := strings.Count(v, ref); n != 1 {
		return fmt.Sprintf("%s がちょうど1回ではありません（%d 回）", ref, n)
	}
	if strings.TrimSpace(spaces.ReplaceAllString(v, " ")) != composeValue {
		return "token の受け渡しが決定4 の形ではありません。期待する値: " + composeValue
	}
	return ""
}

// tokenRefs は、v の中の token の変数とその出所の位置を返します。
func tokenRefs(v string) []int {
	matches := tokenMarker.FindAllStringIndex(v, -1)
	at := make([]int, 0, len(matches))
	for _, m := range matches {
		at = append(at, m[0])
	}
	return at
}

// judgeCompose は、docker-compose.yaml の中で token の変数が現れる場所を判定します。
//
// 許すのはトップレベルの secrets.<名前>.environment の値だけである。ほかの場所（service の
// environment・build の args・command など）に現れれば、コンテナの環境か build 引数へ渡る。
// env_file は中身を読めないので、どこにも置かせない。読めない YAML・service が0件・alias の循環・
// 走査の上限の超過は errUnreadable。
func judgeCompose(path string, raw []byte) ([]lintreport.Finding, error) {
	root, services, err := readCompose(path, raw)
	if err != nil {
		return nil, err
	}
	st := &composeWalk{path: path}
	runtimeSecretFindings(services, tokenSecretNames(root), st)
	walkCompose(root, nil, st)
	if st.visits > maxWalkVisits {
		return nil, xerrors.Wrapf(errUnreadable, "%s: 走査した node が上限の %d を超えました（共有の anchor の重なりが alias の展開を増やす形など）", path, maxWalkVisits)
	}
	lintreport.Sort(st.findings)
	return st.findings, nil
}

// readCompose は、compose を1つの YAML の文書として読み、トップレベルの mapping と services を返します。
// 文書が1つでない・トップレベルが mapping でない・service が0件か mapping でない・alias の循環は errUnreadable。
func readCompose(path string, raw []byte) (*yaml.Node, *yaml.Node, error) {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		return nil, nil, xerrors.Wrapf(errUnreadable, "%s: YAML として読めません: %v", path, err)
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, nil, xerrors.Wrapf(errUnreadable, "%s: YAML の文書が1つではありません。--- の後は検査されません", path)
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, nil, xerrors.Wrapf(errUnreadable, "%s: トップレベルが mapping ではありません", path)
	}
	root := doc.Content[0]
	services := mappingValue(root, "services")
	if services == nil || services.Kind != yaml.MappingNode || len(services.Content) == 0 {
		return nil, nil, xerrors.Wrapf(errUnreadable, "%s: services が1件もありません", path)
	}
	for i := 1; i < len(services.Content); i += 2 {
		if resolve(services.Content[i]).Kind != yaml.MappingNode {
			return nil, nil, xerrors.Wrapf(errUnreadable, "%s: service %s が mapping ではありません", path, services.Content[i-1].Value)
		}
	}
	if c := aliasCycle(root, map[*yaml.Node]bool{}); c != nil {
		return nil, nil, xerrors.Wrapf(errUnreadable, "%s: %d 行目の node を、その中の alias が指しています（循環）", path, c.Line)
	}
	return root, services, nil
}

// composeWalk は、compose の走査の所見と、たどった node の数です。
type composeWalk struct {
	path     string
	findings []lintreport.Finding
	visits   int
}

// add は、所見を1件足します。
func (w *composeWalk) add(line int, format string, a ...any) {
	w.findings = append(w.findings, lintreport.Finding{File: w.path, Line: line, Message: fmt.Sprintf(format, a...)})
}

// tokenSecretNames は、environment に token の変数を持つトップレベルの secret の名前を返します。
func tokenSecretNames(root *yaml.Node) map[string]bool {
	names := map[string]bool{}
	s := resolve(mappingValue(root, "secrets"))
	if s == nil || s.Kind != yaml.MappingNode {
		return names
	}
	for i := 0; i+1 < len(s.Content); i += 2 {
		if env := mappingValue(resolve(s.Content[i+1]), "environment"); env != nil && len(tokenRefs(resolve(env).Value)) > 0 {
			names[s.Content[i].Value] = true
		}
	}
	return names
}

// runtimeSecretFindings は、token を持つ secret を service の実行時の secrets に渡す形を所見にします。
// token を持つ secret は、イメージの build にだけ渡す。実行時に渡すと、コンテナがファイルとして読める。
func runtimeSecretFindings(services *yaml.Node, tokenSecrets map[string]bool, w *composeWalk) {
	for i := 0; i+1 < len(services.Content); i += 2 {
		runtime := mappingValue(resolve(services.Content[i+1]), "secrets")
		if runtime == nil {
			continue
		}
		for _, item := range resolve(runtime).Content {
			if name := secretName(resolve(item)); tokenSecrets[name] {
				w.add(resolve(item).Line, "services.%s.secrets が token の secret %s を実行時に渡しています。build.secrets にだけ渡してください", services.Content[i].Value, name)
			}
		}
	}
}

// secretName は、service の secrets の1項目が指す secret の名前を返します（短形式と source の長形式）。
func secretName(item *yaml.Node) string {
	if item.Kind == yaml.MappingNode {
		if src := mappingValue(item, "source"); src != nil {
			return resolve(src).Value
		}
	}
	return item.Value
}

// walkCompose は、node の下で token の変数・マージキー・env_file が現れる場所を所見にします。
//
// alias の先を参照のたびに展開する（所見に参照元の key の経路を載せるため）。共有の anchor が
// 重なると展開が node の数に対して指数的に増えるので、たどった node が上限を超えたらその場で
// 走査をやめる。超えたことは w.visits で呼び手が見る。
func walkCompose(n *yaml.Node, keys []string, w *composeWalk) {
	if w.visits++; w.visits > maxWalkVisits {
		return
	}
	switch n.Kind {
	case yaml.AliasNode:
		walkCompose(n.Alias, keys, w)
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content) && w.visits <= maxWalkVisits; i += 2 {
			checkComposeKey(n.Content[i], keys, w)
			walkCompose(n.Content[i+1], append(slices.Clone(keys), n.Content[i].Value), w)
		}
	case yaml.SequenceNode:
		for i := 0; i < len(n.Content) && w.visits <= maxWalkVisits; i++ {
			walkCompose(n.Content[i], keys, w)
		}
	case yaml.ScalarNode:
		checkComposeScalar(n, keys, w)
	}
}

// checkComposeKey は、mapping の key がマージキー・env_file・token の変数である形を所見にします。
func checkComposeKey(k *yaml.Node, keys []string, w *composeWalk) {
	at := strings.Join(keys, ".")
	if k.Tag == "!!merge" {
		w.add(k.Line, "%s にマージキー（<<）があります。継承した欄を読まないので、展開して書いてください", at)
	}
	if k.Value == "env_file" {
		w.add(k.Line, "%s に env_file があります。中身を読めないので、token が入らないことを確かめられません", at)
	}
	if len(tokenRefs(k.Value)) > 0 {
		w.add(k.Line, "%s の key %s が token の変数です。token はトップレベルの secrets の environment からだけ渡してください", at, k.Value)
	}
}

// checkComposeScalar は、token の変数を持つ値を、トップレベルの secrets.<名前>.environment のほかで所見にします。
func checkComposeScalar(n *yaml.Node, keys []string, w *composeWalk) {
	if len(tokenRefs(n.Value)) == 0 {
		return
	}
	if len(keys) == 3 && keys[0] == "secrets" && keys[2] == "environment" {
		return
	}
	w.add(n.Line, "%s が token の変数（%s）を持ちます。token はトップレベルの secrets の environment からだけ渡してください", strings.Join(keys, "."), n.Value)
}

// maxWalkVisits は、compose の走査で展開する node の数の上限です。本物の compose は数百 node に収まる。
const maxWalkVisits = 100_000

// aliasCycle は、n の下で alias が経路の上の node へ戻る循環を探し、戻った先の node を返します。
// 無ければ nil。mapping の key も alias になれるので、key と値の両方をたどる。state は node ごとに
// 走査中（true）か走査を終えた（false）かを持ち、終えた node はたどり直さない —— 共有の anchor が
// 重なる入力で、走査の回数が node の数に対して指数的に増えないため。
func aliasCycle(n *yaml.Node, state map[*yaml.Node]bool) *yaml.Node {
	if n == nil {
		return nil
	}
	if inProgress, seen := state[n]; seen {
		if inProgress {
			return n
		}
		return nil
	}
	state[n] = true
	if c := aliasCycle(n.Alias, state); c != nil {
		return c
	}
	for _, child := range n.Content {
		if c := aliasCycle(child, state); c != nil {
			return c
		}
	}
	state[n] = false
	return nil
}

// resolve は、alias をたどった先の node を返します。
func resolve(n *yaml.Node) *yaml.Node {
	for n != nil && n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	return n
}

// mappingValue は、mapping の key の値を返します。無ければ nil。
func mappingValue(m *yaml.Node, key string) *yaml.Node {
	m = resolve(m)
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

// canaryRunner と canaryCompose は、canary を組み立てる土台にする決定4 の形です。
const canaryRunner = `HOST_GITHUB_TOKEN = GITHUB_TOKEN="$${GITHUB_TOKEN:-$$(gh auth token 2>/dev/null || true)}"
COMPOSE_RUN = RUNNER_UID=$$(id -u) RUNNER_GID=$$(id -g) RUNNER_GIT_COMMON_DIR="$$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null)" $(HOST_GITHUB_TOKEN) $(call RUN_SCRIPT_HOST_ARGS,toolchain/compose-run) -lock "$(CURDIR)/tmp/compose-build.lock" $(1)
RUN_SCRIPT_HOST_GITHUB = sh -c 'set -eu; export GOWORK=off; mkdir -p $(SCRIPT_BIN); d=$$(mktemp -d "$$PWD/$(SCRIPT_BIN)/.run.$(notdir $(1)).tmp.XXXXXX"); (unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && go -C scripts build -o "$$d/$(notdir $(1))" ./$(1)) || { rc=$$?; rmdir "$$d" || true; exit $$rc; }; if id=$$( (unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && go tool buildid "$$d/$(notdir $(1))")) && id=$$(printf "%s" "$$id" | sed "s|/|_|g") && [ -n "$$id" ]; then t="$$PWD/$(SCRIPT_BIN)/.run.$(notdir $(1)).$$id"; if mkdir "$$t" 2>/dev/null; then if mv -f "$$d/$(notdir $(1))" "$$t/$(notdir $(1))"; then rmdir "$$d" || true; d="$$t"; fi; elif touch -c "$$t" 2>/dev/null || true; [ -x "$$t/$(notdir $(1))" ]; then rm -rf "$$d" || true; d="$$t"; fi; fi; find "$$PWD/$(SCRIPT_BIN)" -maxdepth 1 -type d -name ".run.$(notdir $(1)).*" ! -path "$$d" -mmin +60 -exec rm -rf {} + 2>/dev/null || true; $(or $(3),GITHUB_TOKEN)="$${$(or $(3),GITHUB_TOKEN):-$$(gh auth token 2>/dev/null || true)}" exec "$$d/$(notdir $(1))" $(2)'
RUN_SCRIPT_HOST_GITHUB_ARGS = sh -c 'set -eu; export GOWORK=off; mkdir -p $(SCRIPT_BIN); d=$$(mktemp -d "$$PWD/$(SCRIPT_BIN)/.run.$(notdir $(1)).tmp.XXXXXX"); (unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && go -C scripts build -o "$$d/$(notdir $(1))" ./$(1)) || { rc=$$?; rmdir "$$d" || true; exit $$rc; }; if id=$$( (unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && go tool buildid "$$d/$(notdir $(1))")) && id=$$(printf "%s" "$$id" | sed "s|/|_|g") && [ -n "$$id" ]; then t="$$PWD/$(SCRIPT_BIN)/.run.$(notdir $(1)).$$id"; if mkdir "$$t" 2>/dev/null; then if mv -f "$$d/$(notdir $(1))" "$$t/$(notdir $(1))"; then rmdir "$$d" || true; d="$$t"; fi; elif touch -c "$$t" 2>/dev/null || true; [ -x "$$t/$(notdir $(1))" ]; then rm -rf "$$d" || true; d="$$t"; fi; fi; find "$$PWD/$(SCRIPT_BIN)" -maxdepth 1 -type d -name ".run.$(notdir $(1)).*" ! -path "$$d" -mmin +60 -exec rm -rf {} + 2>/dev/null || true; $(or $(2),GITHUB_TOKEN)="$${$(or $(2),GITHUB_TOKEN):-$$(gh auth token 2>/dev/null || true)}" exec "$$d/$(notdir $(1))" "$$@"' $(notdir $(1))
RUN_SCRIPT_HOST_ARGS = sh -c 'set -eu; export GOWORK=off; mkdir -p $(SCRIPT_BIN); d=$$(mktemp -d "$$PWD/$(SCRIPT_BIN)/.run.$(notdir $(1)).tmp.XXXXXX"); (unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && go -C scripts build -o "$$d/$(notdir $(1))" ./$(1)) || { rc=$$?; rmdir "$$d" || true; exit $$rc; }; if id=$$( (unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && go tool buildid "$$d/$(notdir $(1))")) && id=$$(printf "%s" "$$id" | sed "s|/|_|g") && [ -n "$$id" ]; then t="$$PWD/$(SCRIPT_BIN)/.run.$(notdir $(1)).$$id"; if mkdir "$$t" 2>/dev/null; then if mv -f "$$d/$(notdir $(1))" "$$t/$(notdir $(1))"; then rmdir "$$d" || true; d="$$t"; fi; elif touch -c "$$t" 2>/dev/null || true; [ -x "$$t/$(notdir $(1))" ]; then rm -rf "$$d" || true; d="$$t"; fi; fi; find "$$PWD/$(SCRIPT_BIN)" -maxdepth 1 -type d -name ".run.$(notdir $(1)).*" ! -path "$$d" -mmin +60 -exec rm -rf {} + 2>/dev/null || true; exec "$$d/$(notdir $(1))" "$$@"' $(notdir $(1))
`

const canaryCompose = "services:\n" +
	"  runner:\n" +
	"    build:\n" +
	"      secrets: [github_token]\n" +
	"    environment:\n" +
	"      HOME: /tmp\n" +
	"secrets:\n" +
	"  github_token:\n" +
	"    environment: GITHUB_TOKEN\n"

// canaryHostArgs は、canaryRunner の composeHostLauncher の行（改行を除く）です。
var canaryHostArgs = composeHostLauncher + " = " + hostUnsetValues[composeHostLauncher]

// canaryShapeWant は、GitHub 用の前置きの形を崩した canary に判定が挙げるべき違反の文の本体です。
// 判定の文言の変化を canary が捕まえられるよう、launcherShapeMismatch から組み立てない。
const canaryShapeWant = "ビルドと起動が決定4 の形ではありません"

// githubShapeWant は、RUN_SCRIPT_HOST_GITHUB の形を崩した canary に判定が挙げるべき違反の文です。
const githubShapeWant = "RUN_SCRIPT_HOST_GITHUB: " + canaryShapeWant

// canaryCase は、土台の形を1か所だけ崩した組と、判定が挙げるべき違反の文です。
type canaryCase struct {
	runner  string
	compose string
	want    string
}

// canaryCases は、本走査の前に落ちることを確かめる形です。
var canaryCases = map[string]canaryCase{
	"unset が無い": {
		runner:  strings.Replace(canaryRunner, "RUN_SCRIPT_HOST_GITHUB = "+launcherPrologue+buildUnset, "RUN_SCRIPT_HOST_GITHUB = "+launcherPrologue+"(", 1),
		compose: canaryCompose,
		want:    githubShapeWant,
	},
	"build の前に token を export する": {
		runner:  strings.Replace(canaryRunner, "RUN_SCRIPT_HOST_GITHUB = sh -c 'set -eu; ", `RUN_SCRIPT_HOST_GITHUB = sh -c 'set -eu; export GITHUB_TOKEN="$$(gh auth token)"; `, 1),
		compose: canaryCompose,
		want:    githubShapeWant,
	},
	"ビルドを tmp/bin へ直に書く": {
		runner:  strings.Replace(canaryRunner, `-o "$$d/$(notdir $(1))"`, `-o "$$PWD/$(SCRIPT_BIN)/$(notdir $(1))"`, 1),
		compose: canaryCompose,
		want:    githubShapeWant,
	},
	"共有の tmp/bin の道具を起動する": {
		runner:  strings.Replace(canaryRunner, `exec "$$d/$(notdir $(1))" $(2)`, `exec "./$(SCRIPT_BIN)/$(notdir $(1))" $(2)`, 1),
		compose: canaryCompose,
		want:    githubShapeWant,
	},
	"古い一時ディレクトリを接頭辞で絞らずに消す": {
		runner:  strings.Replace(canaryRunner, `-name ".run.$(notdir $(1)).*"`, `-name ".run.*"`, 1),
		compose: canaryCompose,
		want:    githubShapeWant,
	},
	"経過時間で絞らずに消す": {
		runner:  strings.Replace(canaryRunner, ` -mmin +60`, ``, 1),
		compose: canaryCompose,
		want:    githubShapeWant,
	},
	"起動するディレクトリも消す": {
		runner:  strings.Replace(canaryRunner, ` ! -path "$$d"`, ``, 1),
		compose: canaryCompose,
		want:    githubShapeWant,
	},
	"置いた binary を書き換える": {
		runner:  strings.Replace(canaryRunner, `if mkdir "$$t" 2>/dev/null; then`, `if mkdir -p "$$t" 2>/dev/null; then`, 1),
		compose: canaryCompose,
		want:    githubShapeWant,
	},
	"ARGS 版のビルドを tmp/bin へ直に書く": {
		runner: strings.Replace(canaryRunner,
			"RUN_SCRIPT_HOST_GITHUB_ARGS = "+launcherPrologue+buildUnset+`go -C scripts build -o "$$d/$(notdir $(1))"`,
			"RUN_SCRIPT_HOST_GITHUB_ARGS = "+launcherPrologue+buildUnset+`go -C scripts build -o "$$PWD/$(SCRIPT_BIN)/$(notdir $(1))"`, 1),
		compose: canaryCompose,
		want:    "RUN_SCRIPT_HOST_GITHUB_ARGS: " + canaryShapeWant,
	},
	"GitHub 用の前置きが無い": {
		runner:  strings.SplitN(canaryRunner, "RUN_SCRIPT_HOST_GITHUB_ARGS", 2)[0],
		compose: canaryCompose,
		want:    "前置き RUN_SCRIPT_HOST_GITHUB_ARGS が見つかりません",
	},
	"ほかの前置きが token を渡す": {
		runner:  canaryRunner + "RUN_SCRIPT_HOST = sh -c 'go -C scripts build -o x ./$(1); GITHUB_TOKEN=\"$$(gh auth token)\" exec ./x'\n",
		compose: canaryCompose,
		want:    "RUN_SCRIPT_HOST は GitHub 用の前置きではないのに",
	},
	"ツールランナーの前置きが token を直に渡す": {
		runner:  strings.Replace(canaryRunner, " $(HOST_GITHUB_TOKEN) $(call", ` $(HOST_GITHUB_TOKEN) GH_TOKEN="$$(gh auth token)" $(call`, 1),
		compose: canaryCompose,
		want:    "COMPOSE_RUN: token の受け渡しが決定4 の形ではありません",
	},
	"ツールランナーが起動に使う前置きが無い": {
		runner:  strings.Replace(canaryRunner, canaryHostArgs+"\n", "", 1),
		compose: canaryCompose,
		want:    "前置き RUN_SCRIPT_HOST_ARGS が見つかりません",
	},
	"ツールランナーが起動に使う前置きが、ビルドの前に token を外さない": {
		runner:  strings.Replace(canaryRunner, canaryHostArgs, strings.ReplaceAll(canaryHostArgs, buildUnset, "("), 1),
		compose: canaryCompose,
		want:    "RUN_SCRIPT_HOST_ARGS: COMPOSE_RUN が token を渡したまま起動するので",
	},
	"service の environment に token を足す": {
		runner:  canaryRunner,
		compose: strings.Replace(canaryCompose, "HOME: /tmp", "HOME: /tmp\n      GITHUB_TOKEN: ${GITHUB_TOKEN}", 1),
		want:    "services.runner.environment の key GITHUB_TOKEN が token の変数です",
	},
	"secrets を経ずに build 引数で渡す": {
		runner:  canaryRunner,
		compose: strings.Replace(canaryCompose, "secrets: [github_token]", "args:\n        TOKEN: ${GH_TOKEN}", 1),
		want:    "services.runner.build.args.TOKEN が token の変数",
	},
	"token の secret を実行時に渡す": {
		runner:  canaryRunner,
		compose: strings.Replace(canaryCompose, "    environment:\n      HOME", "    secrets: [github_token]\n    environment:\n      HOME", 1),
		want:    "services.runner.secrets が token の secret github_token を実行時に渡しています",
	},
	"env_file を置く": {
		runner:  canaryRunner,
		compose: strings.Replace(canaryCompose, "    environment:\n      HOME", "    env_file: .env\n    environment:\n      HOME", 1),
		want:    "services.runner に env_file があります",
	},
}

// runCanary は、土台の形が通り、cases がどれも狙った違反で落ちることを確かめます。
//
// 違反の文まで照らす。別の理由で落ちたことを canary の成功と読むと、狙った判定が壊れても気付けない。
func runCanary(cases map[string]canaryCase) error {
	if msgs, err := canaryVerdict(canaryCase{runner: canaryRunner, compose: canaryCompose}); err != nil || len(msgs) > 0 {
		return xerrors.Wrapf(errCanary, "土台の形を落とします: %v %v", err, msgs)
	}
	names := make([]string, 0, len(cases))
	for name := range cases {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		c := cases[name]
		msgs, err := canaryVerdict(c)
		if err != nil {
			return xerrors.Wrapf(errCanary, "「%s」を読めません: %v", name, err)
		}
		if !slices.ContainsFunc(msgs, func(m string) bool { return strings.Contains(m, c.want) }) {
			return xerrors.Wrapf(errCanary, "「%s」を狙った違反で落としません（挙げたもの: %v）", name, msgs)
		}
	}
	return nil
}

// canaryVerdict は、1つの組を判定し、挙げた違反の文を返します。compose を読めなければエラーを返す。
func canaryVerdict(c canaryCase) ([]string, error) {
	findings := judge("canary", readDefs(c.runner))
	composeFindings, err := judgeCompose("canary", []byte(c.compose))
	if err != nil {
		return nil, err
	}
	findings = append(findings, composeFindings...)
	msgs := make([]string, 0, len(findings))
	for _, f := range findings {
		msgs = append(msgs, f.Message)
	}
	return msgs, nil
}
