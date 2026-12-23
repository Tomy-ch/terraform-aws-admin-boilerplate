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
//   - externals の各検査について、入力の定義が前提とする make の recipe の行・変数への代入・workflow の起動が、木の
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
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"terraform-aws-boilerplate/scripts/lib/checksdecl"
	"terraform-aws-boilerplate/scripts/lib/lintreport"
	"terraform-aws-boilerplate/scripts/lib/misetoml"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

var (
	errUnreadable = xerrors.New("検査対象を読み取れません")
	errFindings   = xerrors.New("検査の paths が読む入力を覆いません")
)

// recipe は、入力の定義が前提とする、make の target の recipe の1行です。line は先頭の tab と `@` を除いた字面。
type recipe struct {
	file   string
	target string
	line   string
}

// assign は、入力の定義が前提とする make の変数の値です。Makefile と .makefiles の下で、name への代入はこの1つだけで
// なければならない（`+=`・`?=`・上書きも代入に数える）。
type assign struct {
	name  string
	value string
}

// runLine は、入力の定義が前提とする、workflow の step の run の中の make の起動です。前後の空白を除いた1行が text と
// 一致すること（target や引数を足すと一致しない）。
type runLine struct {
	file string
	text string
}

// external は、道具の外の走査器が読む検査か、道具の check が見られない入力を持つ検査1つです。inputs は、追跡している
// ファイル tracked から入力を返す。
type external struct {
	check    string
	recipes  []recipe
	assigns  []assign
	runLines []runLine
	inputs   func(tracked []string) []checksdecl.Input
}

// zizmorConfigs は、zizmor 1.33.1 が Git の root で探す設定の名前です（crates/zizmor/src/config/mod.rs の
// CONFIG_CANDIDATES）。走査は ZIZMOR_TARGET のディレクトリを再帰で歩く（crates/zizmor/src/registry/input.rs）。
var zizmorConfigs = []string{".github/zizmor.yml", ".github/zizmor.yaml", "zizmor.yml", "zizmor.yaml"}

// trivyLockNames は、Trivy 0.77.0 の `trivy fs` の言語の analyzer が、名前で読む lockfile です（pkg/fanal/types/const.go と
// pkg/fanal/analyzer/language の各 Required。fs では TypeIndividualPkgs の gobinary・単体の package.json・dist-info は無効）。
var trivyLockNames = []string{
	"go.mod", "go.sum", "package-lock.json", "pnpm-lock.yaml", "bun.lock", "yarn.lock",
	"requirements.txt", "Pipfile.lock", "poetry.lock", "pyproject.toml", "uv.lock", "pylock.toml",
}

// trivyYarnLock は、隣のディレクトリの package.json と license* も読ませる lockfile です（pkg/fanal/analyzer/language/
// nodejs/yarn）。在るときは、そのディレクトリの木を入力にする。
const trivyYarnLock = "yarn.lock"

// trivyCwdFiles は、Trivy 0.77.0 が作業ディレクトリから既定で読む設定と抑止です（pkg/flag/global_flags.go の --config、
// pkg/result/filter.go の DefaultIgnoreFile）。
var trivyCwdFiles = []string{"trivy.yaml", ".trivyignore"}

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

// sample:begin

// dependencyManifests は、GitHub の依存グラフが manifest として読む名前です（docs.github.com の "Dependency graph supported
// package ecosystems"）。一覧は GitHub の側で変わり、版で固定できない。GitHub Actions の workflow は .github/workflows/ の下の
// yml と yaml を読む。
var dependencyManifests = []string{
	"go.mod", "package-lock.json", "package.json", "pnpm-lock.yaml", "yarn.lock",
	"requirements.txt", "pipfile.lock", "Pipfile.lock", "pipfile", "Pipfile", "setup.py", "poetry.lock", "pyproject.toml",
}

// sample:end

// externals は、check-paths-lint が覆いを照らす検査です。
var externals = []external{
	{
		// hadolint のシェルの glob `docker/*/Dockerfile` は、docker の下にディレクトリを足せば広がる。
		check:   "docker-lint",
		recipes: []recipe{{".makefiles/docker/lint.mk", "docker-lint", "$(GO_TOOL) hadolint --config .hadolint.yaml docker/*/Dockerfile"}},
		inputs: func([]string) []checksdecl.Input {
			return checksdecl.PathInputs(".hadolint.yaml", "docker/")
		},
	},
	{
		check: "zizmor",
		recipes: []recipe{
			{".makefiles/security/zizmor.mk", "zizmor", "$(GO_TOOL) zizmor --no-progress --min-severity $(ZIZMOR_GATE_SEVERITY) $(ZIZMOR_TARGET)"},
			{".makefiles/security/zizmor.mk", "zizmor-sarif", "$(GO_TOOL) zizmor --no-progress --format sarif $(ZIZMOR_TARGET)"},
		},
		assigns: []assign{{"ZIZMOR_TARGET", ".github/workflows .github/actions"}},
		inputs: func(tracked []string) []checksdecl.Input {
			return append(checksdecl.PathInputs(".github/workflows/", ".github/actions/"), present(tracked, zizmorConfigs)...)
		},
	},
	{
		// license の走査に --license-full を足すと、license-file の analyzer が拡張子の多くのファイルを読む。
		check: "trivy-fs",
		recipes: []recipe{
			{".makefiles/security/trivy.mk", "trivy-fs", "$(GO_TOOL) trivy fs $(TRIVY_VULN_FLAGS) --ignore-unfixed --exit-code 0 $(TRIVY_SKIP_FLAGS) --format $(TRIVY_FORMAT) ."},
			{".makefiles/security/trivy.mk", "trivy-license", "$(GO_TOOL) trivy fs --scanners license --exit-code 0 $(TRIVY_SKIP_FLAGS) --format $(TRIVY_FORMAT) ."},
		},
		assigns: []assign{
			{"TRIVY_VULN_FLAGS", "--scanners vuln --pkg-types library --severity CRITICAL,HIGH,MEDIUM"},
			{"TRIVY_SKIP_FLAGS", "--skip-version-check"},
		},
		inputs: trivyInputs,
	},
	{
		// versions の check は、workflow が走らせる target と、その target が読む入力を前提に入力を定める。
		check: "versions-check",
		runLines: []runLine{{".github/workflows/versions-check.yaml",
			"make -k versions-check mise-npm-disabled-check pin-mise-check pin-pnpm-check node-tools-lock-check node-tools-image-check py-lock-check python-tools-image-check RUNNER_MODE=host 2>&1 | tee /tmp/versions.log"}},
		recipes: []recipe{
			{".makefiles/python/tools.mk", "py-lock-check", "$(call RUN_SCRIPT_HOST,python-tools,lock-check -in python/graphify.in -lockfile python/pylock.graphify.toml)"},
			{".makefiles/docker/node-tools.mk", "node-tools-lock-check", "$(call RUN_SCRIPT_HOST,node-tools,lock-check -dir $(NODE_TOOLS_DIR))"},
		},
		assigns: []assign{{"NODE_TOOLS_DIR", "docker/tools/node"}},
		inputs:  versionsCandidates,
	},
	// sample:begin
	{
		check: "dependency-review",
		inputs: func(tracked []string) []checksdecl.Input {
			in := checksdecl.PathInputs(".github/workflows/")
			return append(in, byName(tracked, func(base string) bool { return slices.Contains(dependencyManifests, base) })...)
		},
	},
	// sample:end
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
	if err := run(os.Args[1:], os.Stdout, gitLsFiles, externals); err != nil {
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

func run(args []string, out io.Writer, ls lsFunc, exts []external) error {
	fs := flag.NewFlagSet("check-paths-lint", flag.ContinueOnError)
	fs.SetOutput(out)
	repo := fs.String("repo", ".", "リポジトリの root")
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
	findings, err := judge(*repo, decl, tracked, exts)
	if err != nil {
		return err
	}
	if len(findings) > 0 {
		fmt.Fprintf(out, "❌ check-paths-lint: %d 件\n\n", len(findings))
		fmt.Fprintln(out, lintreport.Format(findings))
		return xerrors.Wrapf(errFindings, "%d 件", len(findings))
	}
	fmt.Fprintf(out, "✅ check-paths-lint: paths が空の検査 %d 件が常に走らせる理由を持ち、ここで入力を照らす検査 %d 件の paths が入力を覆います\n",
		countEmpty(decl), len(exts))
	return nil
}

// countEmpty は、paths が空の検査の数を返します。
func countEmpty(decl checksdecl.Decl) int {
	n := 0
	for _, c := range decl.Checks {
		if len(c.Paths) == 0 {
			n++
		}
	}
	return n
}

// recipeLines は、make の定義 raw の target の recipe の行を、先頭の tab と `@` を除いて返します。make が読み飛ばす空行と
// tab の無いコメントの行（`\` で続く行を含む）は recipe を終わらせず、recipe にも数えない。target の行が無ければ found は false。
func recipeLines(raw, target string) (lines []string, found bool) {
	in, comment := false, false
	for _, l := range strings.Split(raw, "\n") {
		// `\` で終わる tab の無いコメントは、次の物理行もコメントに含める。
		if comment {
			comment = strings.HasSuffix(l, "\\")
			continue
		}
		if t := strings.TrimSpace(l); !strings.HasPrefix(l, "\t") && strings.HasPrefix(t, "#") && strings.HasSuffix(t, "\\") {
			comment = true
			continue
		}
		switch {
		case strings.HasPrefix(l, target+":"):
			in, found = true, true
		case in && strings.HasPrefix(l, "\t"):
			lines = append(lines, strings.TrimPrefix(strings.TrimPrefix(l, "\t"), "@"))
		case in && (strings.TrimSpace(l) == "" || strings.HasPrefix(strings.TrimSpace(l), "#")):
		case in:
			in = false
		}
	}
	return lines, found
}

// assignRe は、make の変数 name への代入の行の形です。target ごと・pattern ごとの代入（`t: NAME := v`）、override・export・
// private を前に置く形と、どの代入の演算子も拾う。tab で始まる recipe の行は代入ではない。
func assignRe(name string) *regexp.Regexp {
	return regexp.MustCompile(`^ *(?:[^\t#=:]+:[ \t]*)?(?:(?:override|export|private)[ \t]+)*` + regexp.QuoteMeta(name) + `[ \t]*(?:::=|:=|\?=|\+=|!=|=)`)
}

// makeFiles は、追跡しているファイル tracked のうち、Makefile と .makefiles の下の .mk を返します。
func makeFiles(tracked []string) []string {
	var out []string
	for _, f := range tracked {
		if f == "Makefile" || (strings.HasPrefix(f, ".makefiles/") && strings.HasSuffix(f, ".mk")) {
			out = append(out, f)
		}
	}
	return out
}

// readRel は、リポジトリ repo の相対 path f を読みます。
func readRel(repo, f string) (string, error) {
	raw, err := os.ReadFile(filepath.Clean(filepath.Join(repo, filepath.FromSlash(f))))
	if err != nil {
		return "", xerrors.Wrapf(errUnreadable, "%s: %v", f, err)
	}
	return string(raw), nil
}

// premiseFindings は、検査 e の入力の定義が前提とする make の recipe・変数・workflow の起動が、木のとおりかを検査します。
func premiseFindings(repo string, tracked []string, e external) ([]lintreport.Finding, error) {
	var out []lintreport.Finding
	finding := func(file, msg string) {
		out = append(out, lintreport.Finding{File: file, Line: 1, Message: fmt.Sprintf(
			"検査 %s の入力の定義の前提が崩れています: %s。check-paths-lint の入力の定義を走査器に合わせてください", e.check, msg)})
	}
	for _, r := range e.recipes {
		raw, err := readRel(repo, r.file)
		if err != nil {
			return nil, err
		}
		lines, found := recipeLines(raw, r.target)
		if !found || !slices.Contains(lines, r.line) {
			finding(r.file, fmt.Sprintf("target %s の recipe に `%s` がありません", r.target, r.line))
		}
	}
	for _, a := range e.assigns {
		re := assignRe(a.name)
		var defs []string
		for _, f := range makeFiles(tracked) {
			raw, err := readRel(repo, f)
			if err != nil {
				return nil, err
			}
			for _, l := range strings.Split(raw, "\n") {
				if re.MatchString(l) {
					defs = append(defs, strings.TrimSpace(l))
				}
			}
		}
		if want := a.name + " := " + a.value; len(defs) != 1 || defs[0] != want {
			finding("Makefile", fmt.Sprintf("変数 %s への代入が `%s` の1つではありません（%d 件: %s）", a.name, want, len(defs), strings.Join(defs, " / ")))
		}
	}
	for _, w := range e.runLines {
		raw, err := readRel(repo, w.file)
		if err != nil {
			return nil, err
		}
		runs, err := workflowRuns(w.file, raw)
		if err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(runs, func(run string) bool {
			return slices.ContainsFunc(strings.Split(run, "\n"), func(l string) bool {
				return strings.TrimSpace(l) == w.text
			})
		}) {
			finding(w.file, fmt.Sprintf("step の run に `%s` を起動する行がありません", w.text))
		}
	}
	return out, nil
}

// workflowRuns は、workflow f（中身 raw）の job の step の run を返します。YAML として読めないか、run が文字列でなければ
// errUnreadable —— 起動の行を探せないまま前提が保たれているとは言わない。
func workflowRuns(f, raw string) ([]string, error) {
	var doc struct {
		Jobs map[string]struct {
			Steps []struct {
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
		premise, err := premiseFindings(repo, tracked, e)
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
