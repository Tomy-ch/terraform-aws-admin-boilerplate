// check-paths-lint は、検査の宣言（.github/settings/checks.json）の paths が、検査の読む入力を覆うかを検査します
// （ADR-0603 決定17）。
//
// 解いている問題:
//
// **gate は paths に当たらない変更で検査を呼ばない。** paths が読む入力より狭いと、判定を変える変更で検査が走らない。
// Go の道具が走査する検査は、道具の check が自分の入力と paths を照らす（lib/checksdecl の CheckCoverage）。道具の外の
// 走査器（hadolint・zizmor・Trivy・GitHub の依存グラフ）が読む検査には照らす Go の check が無いので、ここで照らす。
// あわせて、paths が空の検査がすべて常に走らせる理由（checksdecl.AlwaysRun）を持つことを確かめる。
//
// 見るもの:
//
//   - paths が空の検査が checksdecl.AlwaysRun に理由を持ち、AlwaysRun の検査の paths が空であること。
//   - externals の各検査について、入力の定義が前提とする make の展開（make -n）と workflow の起動が、木の
//     とおりであること。
//   - externals の各検査の paths が、workflow の入力（lib/checksdecl の RunInputs）と走査器の入力を覆うこと。木に無い名前の
//     候補は、追跡しているファイルに在るときだけ入力にする —— どのファイルにも当たらない glob は required-check-lint が
//     落とすので、在る名前だけを paths に書き、名前が足された変更でここが落ちる。
package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
	"mvdan.cc/sh/v3/syntax"

	"scripts/lib/checksdecl"
	"scripts/lib/lintreport"
	"scripts/lib/makedb"
	"scripts/lib/misetoml"
	"scripts/lib/xerrors"
)

var (
	errUnreadable = xerrors.New("検査対象を読み取れません")
	errFindings   = xerrors.New("検査の paths が読む入力を覆いません")
)

// dryRun は、入力の定義が前提とする make の target の展開です。`make -n -s <target> RUNNER_MODE=host` が1行だけを出し、
// その行が line と一致すること。tail を持つものは、行が tail で終わり、tail を1度だけ含むこと —— 道具を build して
// 起動する前置きの字面は runner-token-lint が持つので、どの入力を読むかを決める末尾の道具と引数だけを照らす。展開は make
// 自身が行うので、変数の上書き・target ごとの代入・コメントの継続も make の読み方のまま反映される。
type dryRun struct {
	target string
	line   string
	tail   string
}

// expansionMatches は、make の展開の1行 l が d の前提のとおりかを返します。
func expansionMatches(l string, d dryRun) bool {
	if d.tail != "" {
		return strings.HasSuffix(l, d.tail) && strings.Count(l, d.tail) == 1
	}
	return l == d.line
}

// want は、d の前提の字面を、違反の文に出す形で返します。
func (d dryRun) want() string {
	if d.tail != "" {
		return "`…" + d.tail + "` で終わる"
	}
	return "`" + d.line + "` の"
}

// runLine は、入力の定義が前提とする、workflow の step の run の中の make の起動です。前後の空白を除いた1行が text と
// 一致すること（target や引数を足すと一致しない）。同じ workflow の run の中で make を起動する行は、登録した runLine の
// どれかでなければならない（make の起動を足せば落ちる）。
type runLine struct {
	file string
	text string
	// part は、file が部分を持つ検査の workflow のとき、その行を持つ部分の [checksdecl.PartRef]。空でなければ、if: でその
	// 部分を選ぶ step だけを数える —— 束の workflow は他の部分の make も起動する。
	part string
}

// external は、道具の外の走査器が読む検査か、道具の check が見られない入力を持つ検査1つです。inputs は、追跡している
// ファイル tracked から入力を返す。
type external struct {
	check    string
	dryRuns  []dryRun
	runLines []runLine
	inputs   func(tracked []string) []checksdecl.Input
}

// zizmorConfigs は、zizmor 1.33.1 が Git の root で探す設定の名前です（crates/zizmor/src/config/mod.rs の
// CONFIG_CANDIDATES）。走査は ZIZMOR_TARGET のディレクトリを再帰で歩く（crates/zizmor/src/registry/input.rs）。
var zizmorConfigs = []string{".github/zizmor.yml", ".github/zizmor.yaml", "zizmor.yml", "zizmor.yaml"}

// make の target と検査の名前、workflow の path のうち、入力の定義と makeDryRun が字面で共有するものです。
const (
	runnerHost        = "RUNNER_MODE=host"
	repoLint          = "repo-lint"
	targetDockerLint  = "docker-lint"
	targetZizmor      = "zizmor"
	targetZizmorSarif = "zizmor-sarif"
	targetTrivyFS     = "trivy-fs"
	targetPyLock      = "py-lock-check"
	targetNodeLock    = "node-tools-lock-check"
	trivyFSWorkflow   = ".github/workflows/trivy-fs.yaml"
	yarnLock          = "yarn.lock"
)

// trivyLockNames は、Trivy 0.77.0 の `trivy fs` の言語の analyzer が、名前で読む lockfile です（pkg/fanal/types/const.go と
// pkg/fanal/analyzer/language の各 Required。fs では TypeIndividualPkgs の gobinary・単体の package.json・dist-info は無効）。
var trivyLockNames = []string{
	"go.mod", "go.sum", "package-lock.json", "pnpm-lock.yaml", "bun.lock", yarnLock,
	"requirements.txt", "Pipfile.lock", "poetry.lock", "pyproject.toml", "uv.lock", "pylock.toml",
}

// trivyYarnLock は、隣のディレクトリの package.json と license* も読ませる lockfile です（pkg/fanal/analyzer/language/
// nodejs/yarn）。在るときは、そのディレクトリの木を入力にする。
const trivyYarnLock = yarnLock

// trivyCwdFiles は、Trivy 0.77.0 が作業ディレクトリから既定で読む設定と抑止です（pkg/flag/global_flags.go の --config、
// pkg/result/filter.go の DefaultIgnoreFile）。
var trivyCwdFiles = []string{"trivy.yaml", ".trivyignore", ""}

// isTrivyLock は、名前 base が Trivy の lockfile か（pylock.<名>.toml と *.egg を含む）を返します。
func isTrivyLock(base string) bool {
	if slices.Contains(trivyLockNames, base) || strings.HasSuffix(base, ".egg") {
		return true
	}
	name, ok := strings.CutPrefix(base, "pylock.")
	if !ok {
		return false
	}
	mid, ok := strings.CutSuffix(name, ".toml")
	return ok && mid != "" && !strings.Contains(mid, ".")
}

// trivyInputs は、追跡しているファイル tracked のうち Trivy の fs が読む lockfile と、yarn.lock の在るディレクトリの木と、
// 在る trivyCwdFiles を返します。
func trivyInputs(tracked []string) []checksdecl.Input {
	out := byName(tracked, isTrivyLock)
	for _, f := range tracked {
		if path.Base(f) == trivyYarnLock {
			if dir := path.Dir(f); dir == "." {
				// 直下の yarn.lock の隣はリポジトリの全体なので、`**` だけが覆う。
				out = append(out, checksdecl.Input{Name: "直下の yarn.lock の隣（リポジトリの全体）", Kind: checksdecl.InputGlob, Target: "**"})
			} else {
				out = append(out, checksdecl.PathInput(dir+"/"))
			}
		}
	}
	return append(out, present(tracked, trivyCwdFiles)...)
}

// dockerIgnore は、versions-check の道具のイメージの build が context（リポジトリの直下）から読む除外の宣言です。
const dockerIgnore = ".dockerignore"

// versionsCandidates は、versions-check が読むのに、木に無いので paths に書けない入力の候補です。追跡しているファイルに
// 在れば入力にする。versions の check も同じ候補を照らすが、候補を足す変更そのものでは versions-check が走らないので、
// 常に走るここでも照らす。
func versionsCandidates(tracked []string) []checksdecl.Input {
	out := present(tracked, append(slices.Clone(misetoml.LocalConfigFiles), dockerIgnore))
	for _, d := range misetoml.LocalConfDirs {
		if slices.ContainsFunc(tracked, func(f string) bool { return strings.HasPrefix(f, d+"/") }) {
			out = append(out, checksdecl.PathInput(d+"/"))
		}
	}
	return out
}

// github-code-security:begin

// dependencyManifests は、GitHub の依存グラフが manifest として読む名前です（docs.github.com の "Dependency graph supported
// package ecosystems"）。一覧は GitHub の側で変わり、版で固定できない。GitHub Actions の workflow は .github/workflows/ の下の
// yml と yaml を読む。
var dependencyManifests = []string{
	"go.mod", "package-lock.json", "package.json", "pnpm-lock.yaml", yarnLock,
	"requirements.txt", "pipfile.lock", "Pipfile.lock", "pipfile", "Pipfile", "setup.py", "poetry.lock", "pyproject.toml",
}

// github-code-security:end

// externals は、check-paths-lint が覆いを照らす検査です。
var externals = []external{
	{
		// hadolint のシェルの glob `docker/*/Dockerfile` は、docker の下にディレクトリを足せば広がる。
		check:    targetDockerLint,
		dryRuns:  []dryRun{{target: targetDockerLint, line: "hadolint --config .hadolint.yaml docker/*/Dockerfile"}},
		runLines: []runLine{{".github/workflows/repo-lint.yaml", "make docker-lint RUNNER_MODE=host 2>&1 | tee /tmp/hadolint.log", checksdecl.PartRef(repoLint, targetDockerLint)}},
		inputs: func([]string) []checksdecl.Input {
			return checksdecl.PathInputs(".hadolint.yaml", "docker/")
		},
	},
	{
		check: targetZizmor,
		dryRuns: []dryRun{
			{target: targetZizmor, line: "zizmor --no-progress --min-severity high .github/workflows .github/actions"},
			{target: targetZizmorSarif, line: "zizmor --no-progress --format sarif .github/workflows .github/actions"},
		},
		runLines: []runLine{
			{".github/workflows/zizmor.yaml", "make -s zizmor-sarif RUNNER_MODE=host > zizmor.sarif", ""},
			{".github/workflows/zizmor.yaml", "make -s zizmor RUNNER_MODE=host | tee zizmor.log", ""},
		},
		inputs: func(tracked []string) []checksdecl.Input {
			return append(checksdecl.PathInputs(".github/workflows/", ".github/actions/"), present(tracked, zizmorConfigs)...)
		},
	},
	{
		// license の走査に --license-full を足すと、license-file の analyzer が拡張子の多くのファイルを読む。
		check: targetTrivyFS,
		dryRuns: []dryRun{
			// trivy-fs の workflow が渡す TRIVY_FORMAT（json・sarif）のまま展開する。
			{target: "trivy-fs TRIVY_FORMAT=json", line: "trivy fs --scanners vuln --pkg-types library --severity CRITICAL,HIGH,MEDIUM --ignore-unfixed --exit-code 0 --skip-version-check --format json ."},
			{target: "trivy-fs TRIVY_FORMAT=sarif", line: "trivy fs --scanners vuln --pkg-types library --severity CRITICAL,HIGH,MEDIUM --ignore-unfixed --exit-code 0 --skip-version-check --format sarif ."},
			{target: "trivy-license TRIVY_FORMAT=json", line: "trivy fs --scanners license --exit-code 0 --skip-version-check --format json ."},
		},
		runLines: []runLine{
			{trivyFSWorkflow, "make -s trivy-fs RUNNER_MODE=host TRIVY_FORMAT=json > trivy-fs.json", ""},
			{trivyFSWorkflow, "make -s trivy-fs RUNNER_MODE=host TRIVY_FORMAT=sarif > trivy-fs.sarif", ""},
			{trivyFSWorkflow, "make -s trivy-license RUNNER_MODE=host TRIVY_FORMAT=json > trivy-license.json", ""},
		},
		inputs: trivyInputs,
	},
	{
		// versions の check は、workflow が走らせる target と、その target が読む入力を前提に入力を定める。
		check: "versions-check",
		runLines: []runLine{{".github/workflows/versions-check.yaml",
			"make -k versions-check mise-npm-disabled-check pin-mise-check pin-pnpm-check node-tools-lock-check node-tools-image-check py-lock-check python-tools-image-check RUNNER_MODE=host 2>&1 | tee /tmp/versions.log", ""}},
		dryRuns: []dryRun{
			{target: targetPyLock, tail: `python-tools" lock-check -in python/graphify.in -lockfile python/pylock.graphify.toml'`},
			{target: targetNodeLock, tail: `node-tools" lock-check -dir docker/tools/node'`},
		},
		inputs: versionsCandidates,
	},
	// github-code-security:begin
	{
		check: "dependency-review",
		inputs: func(tracked []string) []checksdecl.Input {
			in := checksdecl.PathInputs(".github/workflows/")
			return append(in, byName(tracked, func(base string) bool { return slices.Contains(dependencyManifests, base) })...)
		},
	},
	// github-code-security:end
}

// present は、names のうち追跡しているファイル tracked に在るものの入力を返します。
func present(tracked, names []string) []checksdecl.Input {
	var out []checksdecl.Input
	for _, n := range names {
		if slices.Contains(tracked, n) {
			out = append(out, checksdecl.PathInput(n))
		}
	}
	return out
}

// byName は、追跡しているファイル tracked のうち、名前が match に当たるものの入力を返します。
func byName(tracked []string, match func(base string) bool) []checksdecl.Input {
	var out []checksdecl.Input
	for _, f := range tracked {
		if match(path.Base(f)) {
			out = append(out, checksdecl.PathInput(f))
		}
	}
	return out
}

func main() {
	log.SetFlags(0)
	if err := run(os.Args[1:], os.Stdout, gitLsFiles, externals, makeDatabase, derivers); err != nil {
		if xerrors.Is(err, errFindings) {
			log.Fatalf("❌ check-paths-lint: %v", err)
		}
		log.Printf("❌ check-paths-lint: %v", err)
		os.Exit(2)
	}
}

// lsFunc は、リポジトリ repo の追跡しているファイルを返します。
type lsFunc func(repo string) ([]string, error)

// gitLsFiles は、`git ls-files -z` の一覧を返します。
func gitLsFiles(repo string) ([]string, error) {
	cmd := exec.CommandContext(context.Background(), "git", "ls-files", "-z")
	cmd.Dir = repo
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, xerrors.Wrapf(errUnreadable, "git ls-files: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	var out []string
	for _, f := range strings.Split(stdout.String(), "\x00") {
		if f != "" {
			out = append(out, f)
		}
	}
	if len(out) == 0 {
		return nil, xerrors.Wrap(errUnreadable, "git ls-files が追跡しているファイルを1つも返しません")
	}
	return out, nil
}

func run(args []string, out io.Writer, ls lsFunc, exts []external, loadDB dbFunc, ders map[string]deriver) error {
	fs := flag.NewFlagSet("check-paths-lint", flag.ContinueOnError)
	fs.SetOutput(out)
	repo := fs.String("repo", ".", "リポジトリの root")
	write := fs.Bool("apply", false, "導く検査の paths を書き直す")
	if err := fs.Parse(args); err != nil {
		return xerrors.Wrap(err, "引数の解釈")
	}
	decl, err := checksdecl.ReadDecl(*repo)
	if err != nil {
		return xerrors.Join(errUnreadable, err)
	}
	tracked, err := ls(*repo)
	if err != nil {
		return err
	}
	var db makedb.DB
	if len(ders) > 0 {
		if db, err = loadDB(*repo); err != nil {
			return xerrors.Join(errUnreadable, err)
		}
	}
	wants, blocking, drift, err := derived(*repo, decl, db, tracked, ders)
	if err != nil {
		return err
	}
	if *write {
		// 導く途中の食い違い（paths に無い道具）を残したまま書くと、書いた宣言がその道具の入力を欠く。
		if len(blocking) > 0 {
			fmt.Fprintln(out, lintreport.Format(blocking))
			return xerrors.Wrapf(errFindings, "%d 件の食い違いを直してから書き直してください", len(blocking))
		}
		if err := apply(*repo, decl, wants); err != nil {
			return err
		}
		fmt.Fprintf(out, "✅ check-paths-lint: 検査 %d 件の paths を導いて書きました\n", len(wants))
		return nil
	}
	findings, err := judge(*repo, decl, tracked, exts)
	if err != nil {
		return err
	}
	findings = append(append(findings, blocking...), drift...)
	if len(findings) > 0 {
		fmt.Fprintf(out, "❌ check-paths-lint: %d 件\n\n", len(findings))
		fmt.Fprintln(out, lintreport.Format(findings))
		return xerrors.Wrapf(errFindings, "%d 件", len(findings))
	}
	fmt.Fprintf(out, "✅ check-paths-lint: paths が空の検査 %d 件が常に走らせる理由を持ち、ここで入力を照らす検査 %d 件の paths が入力を覆い、導く検査 %d 件の paths が導いたものと一致します\n",
		countEmpty(decl), len(exts), len(wants))
	return nil
}

// countEmpty は、paths が空の検査の数を返します。部分を持つ検査は、部分ごとに数える。
func countEmpty(decl checksdecl.Decl) int {
	n := 0
	for _, c := range decl.Units() {
		if len(c.Paths) == 0 {
			n++
		}
	}
	return n
}

// droppedEnv は、makeDryRun が子の make へ渡さない環境変数です。親の make の旗と、GitHub の token（make -n でも
// $(shell) の展開は走る）。
var droppedEnv = []string{"MAKEFLAGS", "MFLAGS", "MAKELEVEL", "GITHUB_TOKEN", "GH_TOKEN", "HOST_GITHUB_TOKEN"}

// childEnv は、環境 environ から droppedEnv を除いたものを返します。
func childEnv(environ []string) []string {
	return slices.DeleteFunc(slices.Clone(environ), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(droppedEnv, name)
	})
}

// makeDryRun は、リポジトリ repo で `make -n -s <target> RUNNER_MODE=host` を走らせ、出力の空でない行を返します。target は
// externals が名指すもの（workflow が渡す変数を含む）に限り、それぞれ字面の引数で起動する。droppedEnv は子へ渡さない。
func makeDryRun(repo, target string) ([]string, error) {
	ctx := context.Background()
	var cmd *exec.Cmd
	switch target {
	case targetDockerLint:
		cmd = exec.CommandContext(ctx, "make", "-n", "-s", targetDockerLint, runnerHost)
	case targetZizmor:
		cmd = exec.CommandContext(ctx, "make", "-n", "-s", targetZizmor, runnerHost)
	case targetZizmorSarif:
		cmd = exec.CommandContext(ctx, "make", "-n", "-s", targetZizmorSarif, runnerHost)
	case "trivy-fs TRIVY_FORMAT=json":
		cmd = exec.CommandContext(ctx, "make", "-n", "-s", targetTrivyFS, runnerHost, "TRIVY_FORMAT=json")
	case "trivy-fs TRIVY_FORMAT=sarif":
		cmd = exec.CommandContext(ctx, "make", "-n", "-s", targetTrivyFS, runnerHost, "TRIVY_FORMAT=sarif")
	case "trivy-license TRIVY_FORMAT=json":
		cmd = exec.CommandContext(ctx, "make", "-n", "-s", "trivy-license", runnerHost, "TRIVY_FORMAT=json")
	case targetPyLock:
		cmd = exec.CommandContext(ctx, "make", "-n", "-s", targetPyLock, runnerHost)
	case targetNodeLock:
		cmd = exec.CommandContext(ctx, "make", "-n", "-s", targetNodeLock, runnerHost)
	default:
		return nil, xerrors.Wrapf(errUnreadable, "make の展開を見る target %s を知りません", target)
	}
	cmd.Dir = repo
	cmd.Env = childEnv(os.Environ())
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, xerrors.Wrapf(errUnreadable, "make -n %s: %v: %s", target, err, strings.TrimSpace(stderr.String()))
	}
	var out []string
	for _, l := range strings.Split(stdout.String(), "\n") {
		if strings.TrimSpace(l) != "" {
			out = append(out, l)
		}
	}
	return out, nil
}

// readRel は、リポジトリ repo の相対 path f を読みます。
func readRel(repo, f string) (string, error) {
	raw, err := os.ReadFile(filepath.Clean(filepath.Join(repo, filepath.FromSlash(f))))
	if err != nil {
		return "", xerrors.Wrapf(errUnreadable, "%s: %v", f, err)
	}
	return string(raw), nil
}

// premiseFindings は、検査 e の入力の定義が前提とする make の展開と workflow の起動が、木のとおりかを検査します。
func premiseFindings(repo string, e external) ([]lintreport.Finding, error) {
	var out []lintreport.Finding
	finding := func(file, msg string) {
		out = append(out, lintreport.Finding{File: file, Line: 1, Message: fmt.Sprintf(
			"検査 %s の入力の定義の前提が崩れています: %s。check-paths-lint の入力の定義を走査器に合わせてください", e.check, msg)})
	}
	for _, d := range e.dryRuns {
		lines, err := makeDryRun(repo, d.target)
		if err != nil {
			return nil, err
		}
		if len(lines) != 1 || !expansionMatches(lines[0], d) {
			finding("Makefile", fmt.Sprintf("make -n %s の展開が %s1行ではありません（%s）", d.target, d.want(), strings.Join(lines, " / ")))
		}
	}
	type scope struct{ file, part string }
	want := map[scope][]string{}
	var scopes []scope
	for _, w := range e.runLines {
		k := scope{w.file, w.part}
		if _, ok := want[k]; !ok {
			scopes = append(scopes, k)
		}
		want[k] = append(want[k], w.text)
	}
	for _, k := range scopes {
		calls, err := workflowMakeCalls(repo, k.file, k.part)
		if err != nil {
			return nil, err
		}
		for _, msg := range runLineMessages(want[k], calls) {
			finding(k.file, msg)
		}
	}
	return out, nil
}

// workflowMakeCalls は、リポジトリ repo の workflow f の step の run が make を起動する行を返します。part が空でなければ、
// if: に部分 part の字面を持つ step だけを見る。読めなければ errUnreadable。
func workflowMakeCalls(repo, f, part string) ([]string, error) {
	raw, err := readRel(repo, f)
	if err != nil {
		return nil, err
	}
	runs, err := workflowRuns(f, raw, part)
	if err != nil {
		return nil, err
	}
	var calls []string
	for _, run := range runs {
		lines, err := makeCallLines(f, run)
		if err != nil {
			return nil, err
		}
		calls = append(calls, lines...)
	}
	return calls, nil
}

// runLineMessages は、登録した起動の行 want と、workflow の run が make を起動する行 calls の食い違いを返します。登録の
// 二重、登録した行からの起動が1回でないこと、登録の無い起動を、それぞれ1件にする。
func runLineMessages(want, calls []string) []string {
	var out []string
	for k, w := range want {
		switch {
		case slices.Contains(want[:k], w):
			out = append(out, fmt.Sprintf("起動の行 `%s` を二重に登録しています", w))
		case countOf(calls, w) != 1:
			out = append(out, fmt.Sprintf("step の run で `%s` の行から make を起動するのが1回ではありません（%d 回）", w, countOf(calls, w)))
		}
	}
	for _, c := range calls {
		if !slices.Contains(want, c) {
			out = append(out, fmt.Sprintf("step の run に、入力の定義が前提としない make の起動 `%s` があります", c))
		}
	}
	return out
}

// countOf は、xs の中の x の個数を返します。
func countOf(xs []string, x string) int {
	n := 0
	for _, v := range xs {
		if v == x {
			n++
		}
	}
	return n
}

// envArgOptions は、env の、次の語を値に取るオプションです（-S・--split-string は envInvokesMake が起動として数える）。
var envArgOptions = []string{"-u", "-C", "--unset", "--chdir"}

// invokesMake は、コマンドの語 args が make を起動するかを返します。exec・builtin・command・env の前置きとそのオプションを
// 読み飛ばし、`command -v make` のような問い合わせは起動に数えない。env はオプション・変数の代入・コマンドの順に読み、
// -S（--split-string）を使う env は、値によらず起動として数える（登録の無い起動として落ちる側に倒す）。
// コマンドの語が字面で決まらなければ make ではない。
func invokesMake(args []*syntax.Word) bool {
	words := make([]string, 0, len(args))
	for _, w := range args {
		words = append(words, wordLit(w))
	}
	return invokesMakeWords(words)
}

// wordLit は、語 w を字面で決まる文字列にします。引用符の中も字面なら読み、展開を含めば空文字列を返す。
func wordLit(w *syntax.Word) string {
	var b strings.Builder
	for _, part := range w.Parts {
		switch p := part.(type) {
		case *syntax.Lit:
			b.WriteString(p.Value)
		case *syntax.SglQuoted:
			b.WriteString(p.Value)
		case *syntax.DblQuoted:
			for _, q := range p.Parts {
				l, ok := q.(*syntax.Lit)
				if !ok {
					return ""
				}
				b.WriteString(l.Value)
			}
		default:
			return ""
		}
	}
	return b.String()
}

// invokesMakeWords は、字面にした語 words で [invokesMake] を行います。字面で決まらない語は空文字列である。
func invokesMakeWords(words []string) bool {
	i := 0
	for i < len(words) {
		switch words[i] {
		case "exec", "builtin":
			i = skipExecOptions(words, i+1)
		case "command":
			next, query := skipCommandOptions(words, i+1)
			if query {
				return false
			}
			i = next
		case "env":
			return envInvokesMake(words[i+1:])
		default:
			return words[i] == "make" || strings.HasSuffix(words[i], "/make")
		}
	}
	return false
}

// skipExecOptions は、exec・builtin の後ろの語 words[i:] のオプションを読み飛ばし、次の語の位置を返します。-a は次の語を
// 値に取る。
func skipExecOptions(words []string, i int) int {
	for i < len(words) && strings.HasPrefix(words[i], "-") {
		if words[i] == "-a" {
			i++
		}
		i++
	}
	return i
}

// skipCommandOptions は、command の後ろの語 words[i:] のオプションを読み飛ばし、次の語の位置を返します。-v・-V を含む
// オプションがあれば、起動ではなく問い合わせとして query を true にする。
func skipCommandOptions(words []string, i int) (next int, query bool) {
	for i < len(words) && strings.HasPrefix(words[i], "-") {
		if strings.ContainsAny(words[i], "vV") {
			return i, true
		}
		i++
	}
	return i, false
}

// envInvokesMake は、env の後ろの語 words が make を起動するかを返します。
// 字面で決まらない語は、オプションの位置でも代入とコマンドの位置でも起動として数える（-S を隠しうる）。`--` は
// オプションを終わらせる。
func envInvokesMake(words []string) bool {
	i := 0
	for i < len(words) && isEnvOption(words[i]) {
		if words[i] == "--" {
			return envAfterOptions(words[i+1:])
		}
		next, invoked := envOption(words[i:])
		if invoked {
			return true
		}
		i += next
	}
	return envAfterOptions(words[i:])
}

// isEnvOption は、env の後ろの語 a をオプションの位置として読むかを返します。字面で決まらない語（空文字列）も含め、
// `-` だけの語は含めない。
func isEnvOption(a string) bool {
	return (a == "" || strings.HasPrefix(a, "-")) && a != "-"
}

// envOption は、env のオプションの位置の語 words[0] を読み、消費する語の数と、make の起動に数えるかを返します。
// 字面で決まらない語と -S（--split-string）は起動に数える —— -S の値の分割は env 自身の引用の規則に従うので、読み直さず
// 登録の無い起動として落とす。値を取るオプションに次の語が無ければ起動に数える。
func envOption(words []string) (next int, invoked bool) {
	a := words[0]
	switch {
	case a == "", strings.HasPrefix(a, "-S"), strings.HasPrefix(a, "--split-string"):
		return 0, true
	case slices.Contains(envArgOptions, a):
		if len(words) < 2 {
			return 0, true
		}
		return 2, false
	case !strings.HasPrefix(a, "--") && len(a) > 2:
		return envShortCluster(a, len(words)-1)
	}
	return 1, false
}

// envShortCluster は、env の短いオプションの連結 a（-iu・-iuFOO など）を左から読み、消費する語の数と、make の起動に
// 数えるかを返します。S に着けば起動に数える。値を取る u・C は、同じ語の残りか次の語を値として読み、次の語が無ければ
// （rest が0）起動に数える（落ちる側に倒す）。
func envShortCluster(a string, rest int) (next int, invoked bool) {
	for k := 1; k < len(a); k++ {
		switch a[k] {
		case 'S':
			return 0, true
		case 'u', 'C':
			if k+1 < len(a) {
				return 1, false
			}
			if rest == 0 {
				return 0, true
			}
			return 2, false
		}
	}
	return 1, false
}

// envAfterOptions は、env のオプションの後ろの語 words（変数の代入とコマンド）が make を起動するかを返します。
func envAfterOptions(words []string) bool {
	i := 0
	for i < len(words) && (words[i] == "-" || strings.Contains(words[i], "=")) {
		i++
	}
	switch {
	case i >= len(words):
		return false
	case words[i] == "":
		return true
	}
	return invokesMakeWords(words[i:])
}

// makeCallLines は、workflow f の run の本文 run を Bash として読み、コマンドの位置で make を起動する各々の、起動が始まる行を
// 前後の空白を除いて返します。`cd x && make` は1行として返し、ヒアドキュメントの本文や文字列の中の make は返さない。
// 前置きの変数の代入（`A=b make`）は構文木が分けて持つ。Bash として読めなければ errUnreadable。
func makeCallLines(f, run string) ([]string, error) {
	file, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(run), f)
	if err != nil {
		return nil, xerrors.Wrapf(errUnreadable, "%s: run を Bash として読めません: %v", f, err)
	}
	src := strings.Split(run, "\n")
	var out []string
	syntax.Walk(file, func(node syntax.Node) bool {
		ce, ok := node.(*syntax.CallExpr)
		if !ok || !invokesMake(ce.Args) {
			return true
		}
		line := int(ce.Pos().Line())
		if line >= 1 && line <= len(src) {
			out = append(out, strings.TrimSpace(src[line-1]))
		}
		return true
	})
	return out, nil
}

// workflowRuns は、workflow f（中身 raw）の job の step の run を返します。part が空でなければ、if: に部分 part の字面を持つ step だけ。YAML として読めないか、run が文字列でなければ
// errUnreadable —— 起動の行を探せないまま前提が保たれているとは言わない。
func workflowRuns(f, raw, part string) ([]string, error) {
	var doc struct {
		Jobs map[string]struct {
			Steps []struct {
				If  string    `yaml:"if"`
				Run yaml.Node `yaml:"run"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal([]byte(raw), &doc); err != nil {
		return nil, xerrors.Wrapf(errUnreadable, "%s: %v", f, err)
	}
	var out []string
	for _, name := range slices.Sorted(maps.Keys(doc.Jobs)) {
		for _, st := range doc.Jobs[name].Steps {
			switch {
			case part != "" && !strings.Contains(st.If, "'"+part+"'"):
			case st.Run.Kind == 0:
			case st.Run.Kind == yaml.ScalarNode && st.Run.Tag == "!!str":
				out = append(out, st.Run.Value)
			default:
				return nil, xerrors.Wrapf(errUnreadable, "%s: run が文字列ではありません（%d 行）", f, st.Run.Line)
			}
		}
	}
	return out, nil
}

// judge は、常に走らせる理由と、exts の各検査の入力の定義の前提と paths の覆いを検査します。make の定義か workflow を
// 読めないか、検査の入力が0件なら errUnreadable —— 入力を決められないまま覆いを確かめない。
func judge(repo string, decl checksdecl.Decl, tracked []string, exts []external) ([]lintreport.Finding, error) {
	var findings []lintreport.Finding
	for _, m := range checksdecl.AlwaysRunFindings(decl) {
		findings = append(findings, lintreport.Finding{File: checksdecl.File, Line: 1, Message: m})
	}
	for _, e := range exts {
		premise, err := premiseFindings(repo, e)
		if err != nil {
			return nil, err
		}
		findings = append(findings, premise...)
		own := e.inputs(tracked)
		if len(own) == 0 {
			return nil, xerrors.Wrapf(errUnreadable, "検査 %s の走査器が読む入力が0件です", e.check)
		}
		inputs, err := checksdecl.CheckInputs(repo, decl, e.check, own...)
		if err != nil {
			return nil, xerrors.Join(errUnreadable, err)
		}
		missing, err := checksdecl.Uncovered(decl, e.check, inputs)
		if err != nil {
			return nil, xerrors.Join(errUnreadable, err)
		}
		for _, in := range missing {
			findings = append(findings, lintreport.Finding{File: checksdecl.File, Line: 1, Message: fmt.Sprintf(
				"検査 %s の走査器が読む %s の変化が、paths のどれにも、どの深さでも当たりません。その変更で gate が検査を呼びません", e.check, in.Name)})
		}
	}
	return findings, nil
}
