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
//   - externals の各検査について、走査器を起動する make の字面が、入力の定義の前提のままであること。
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
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/checksdecl"
	"terraform-aws-boilerplate/scripts/lib/lintreport"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

var (
	errUnreadable = xerrors.New("検査対象を読み取れません")
	errFindings   = xerrors.New("検査の paths が読む入力を覆いません")
)

// recipe は、走査器を起動する make の定義の所在と、入力の定義が前提とする字面です。
type recipe struct {
	file string
	text string
}

// external は、道具の外の走査器が読む検査1つです。inputs は、追跡しているファイル tracked から走査器の入力を返す。
type external struct {
	check   string
	recipes []recipe
	inputs  func(tracked []string) []checksdecl.Input
}

// hadolintArgs は、docker-lint が hadolint に渡す設定と走査の対象です（.makefiles/docker/lint.mk）。シェルの glob
// `docker/*/Dockerfile` は docker の下のディレクトリを足せば広がるので、docker の下の全体を入力にする。
const hadolintArgs = "hadolint --config .hadolint.yaml docker/*/Dockerfile"

// zizmorTarget は、zizmor が走査するディレクトリです（.makefiles/security/zizmor.mk）。zizmor 1.33.1 は渡したディレクトリを
// 再帰で歩く（crates/zizmor/src/registry/input.rs の directory_walker）。
const zizmorTarget = "ZIZMOR_TARGET := .github/workflows .github/actions"

// zizmorConfigs は、zizmor 1.33.1 が Git の root で探す設定の名前です（crates/zizmor/src/config/mod.rs の
// CONFIG_CANDIDATES）。
var zizmorConfigs = []string{".github/zizmor.yml", ".github/zizmor.yaml", "zizmor.yml", "zizmor.yaml"}

// trivyFSRecipes は、trivy-fs の job が起動する走査です（.makefiles/security/trivy.mk）。license の走査に --license-full を
// 足すと、license-file の analyzer が拡張子の多くのファイルを読むようになるので、字面を前提として照らす。
var trivyFSRecipes = []recipe{
	{".makefiles/security/trivy.mk", "TRIVY_VULN_FLAGS := --scanners vuln --pkg-types library"},
	{".makefiles/security/trivy.mk", "trivy fs $(TRIVY_VULN_FLAGS) --ignore-unfixed --exit-code 0 $(TRIVY_SKIP_FLAGS) --format $(TRIVY_FORMAT) ."},
	{".makefiles/security/trivy.mk", "trivy fs --scanners license --exit-code 0 $(TRIVY_SKIP_FLAGS) --format $(TRIVY_FORMAT) ."},
}

// trivyLockNames は、Trivy 0.77.0 の `trivy fs` の言語の analyzer が、名前で読む lockfile です（pkg/fanal/types/const.go と
// pkg/fanal/analyzer/language の各 Required。fs では TypeIndividualPkgs の gobinary・単体の package.json・dist-info は無効）。
// yarn の analyzer は yarn.lock の隣で package.json と license* も読むが、yarn.lock が在るときだけ結果を変える。
var trivyLockNames = []string{
	"go.mod", "go.sum", "package-lock.json", "pnpm-lock.yaml", "bun.lock", "yarn.lock",
	"requirements.txt", "Pipfile.lock", "poetry.lock", "pyproject.toml", "uv.lock", "pylock.toml",
}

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

// sample:begin

// dependencyManifests は、GitHub の依存グラフが manifest として読む名前です（docs.github.com の "Dependency graph supported
// package ecosystems"）。一覧は GitHub の側で変わり、版で固定できない。GitHub Actions の workflow は .github/workflows/ の下の
// yml と yaml を読む。
var dependencyManifests = []string{
	"go.mod", "package-lock.json", "package.json", "pnpm-lock.yaml", "yarn.lock",
	"requirements.txt", "pipfile.lock", "Pipfile.lock", "pipfile", "Pipfile", "setup.py", "poetry.lock", "pyproject.toml",
}

// sample:end

// externals は、道具の外の走査器が読む検査です。
var externals = []external{
	{
		check:   "docker-lint",
		recipes: []recipe{{".makefiles/docker/lint.mk", hadolintArgs}},
		inputs: func([]string) []checksdecl.Input {
			return checksdecl.PathInputs(".hadolint.yaml", "docker/")
		},
	},
	{
		check:   "zizmor",
		recipes: []recipe{{".makefiles/security/zizmor.mk", zizmorTarget}},
		inputs: func(tracked []string) []checksdecl.Input {
			return append(checksdecl.PathInputs(".github/workflows/", ".github/actions/"), present(tracked, zizmorConfigs)...)
		},
	},
	{
		check:   "trivy-fs",
		recipes: trivyFSRecipes,
		inputs: func(tracked []string) []checksdecl.Input {
			return append(byName(tracked, isTrivyLock), present(tracked, trivyCwdFiles)...)
		},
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
	fmt.Fprintf(out, "✅ check-paths-lint: paths が空の検査 %d 件が常に走らせる理由を持ち、道具の外の走査器が読む検査 %d 件の paths が入力を覆います\n",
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

// judge は、常に走らせる理由と、exts の各検査の make の字面と paths の覆いを検査します。make の定義か workflow を読めな
// ければ errUnreadable —— 入力を決められないまま覆いを確かめない。
func judge(repo string, decl checksdecl.Decl, tracked []string, exts []external) ([]lintreport.Finding, error) {
	var findings []lintreport.Finding
	for _, m := range checksdecl.AlwaysRunFindings(decl) {
		findings = append(findings, lintreport.Finding{File: checksdecl.File, Line: 1, Message: m})
	}
	for _, e := range exts {
		for _, r := range e.recipes {
			raw, err := os.ReadFile(filepath.Clean(filepath.Join(repo, filepath.FromSlash(r.file))))
			if err != nil {
				return nil, xerrors.Wrapf(errUnreadable, "%s: %v", r.file, err)
			}
			if !strings.Contains(string(raw), r.text) {
				findings = append(findings, lintreport.Finding{File: r.file, Line: 1, Message: fmt.Sprintf(
					"検査 %s の走査器の起動が、入力の定義の前提の字面 `%s` を持ちません。check-paths-lint の入力の定義を走査器に合わせてください", e.check, r.text)})
			}
		}
		inputs, err := checksdecl.CheckInputs(repo, decl, e.check, e.inputs(tracked)...)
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
