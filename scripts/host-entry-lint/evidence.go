package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// category は、ADR-0503 決定4 のホストの行の1つの区分と、道具がその前提を使うことの証拠。証拠は、道具の package から
// 辿れる非テストのコードに、次のどれかが在ること。
//   - cmds: 呼び出しの引数に字面で渡すコマンドの名前（exec や起動の helper に渡す名前）
//   - substrs: 文字列の字面の部分文字列（API の宛先、読む入力のパス）
//   - imports: import のパス（`/` で終わるものは、その下の package も当たる）
//   - stdin: os.Stdin を参照すること
//
// with を持つ区分は、cmds の証拠に加えて、with のどれかを呼び出しの引数に字面で渡すことも要する。hook を持つ区分は、道具の
// コードではなく入口で見る: 印の入口の target を、git の hook の設定（hookFile）が make で呼ぶこと。ci を持つ区分は、
// 呼び出しの行が `$${GITHUB_…}` か ciVars の変数を参照するか、道具のコードが呼び出しの引数にそれらの名前を字面で渡すこと。
type category struct {
	hook    bool
	ci      bool
	cmds    []string
	with    []string
	substrs []string
	imports []string
	stdin   bool
}

// categories は、区分の語彙（閉じた一覧）。行ごとの根拠は Pull Request の本文の表が持つ。
var categories = map[string]category{
	"aws": {cmds: []string{"aws"}, imports: []string{"github.com/aws/aws-sdk-go-v2/"}},
	"git": {cmds: []string{"git"}, with: []string{
		"fetch", "push", "pull", "clone", "ls-remote", "commit", "update-ref", "merge", "merge-tree", "checkout", "switch", "reset",
	}},
	"github":          {cmds: []string{"gh"}, substrs: []string{"api.github.com"}},
	"agent-cli":       {cmds: []string{"codex", "claude"}},
	"docker":          {cmds: []string{"docker"}},
	"terraform":       {cmds: []string{"terraform"}},
	"make":            {cmds: []string{"make", "MAKE"}},
	"toolchain-input": {cmds: []string{"mise"}, substrs: []string{"mise.toml", "mise.lock", "docker/tools/", "Dockerfile", "docker-compose.yaml"}},
	"terminal":        {stdin: true, imports: []string{"golang.org/x/term"}},
	"lockfile":        {cmds: []string{"pnpm", "uv"}},
	"host-state":      {cmds: []string{"sysctl"}, substrs: []string{"/proc/loadavg"}, imports: []string{"terraform-aws-boilerplate/scripts/lib/closedloop"}},
	"agent-hook":      {hook: true},
	"ci-runner":       {ci: true},
}

// ciVars は、CI の runner が置く環境変数のうち、GITHUB_ で始まらない、workflow が宣言して渡すもの。
var ciVars = []string{"BASE_SHA", "HEAD_SHA", "MERGE_SHA", "NEEDS"}

// ciRefRe は、recipe の行の、CI の runner の環境変数の参照。
var ciRefRe = regexp.MustCompile(`\$\$\{(GITHUB_[A-Z_]+|` + strings.Join(ciVars, "|") + `)\b`)

// usesCI は、呼び出しの行 text か道具の事実 fa が CI の runner の環境変数を使うかを返します。
func usesCI(text string, fa facts) bool {
	if ciRefRe.MatchString(text) {
		return true
	}
	return slices.ContainsFunc(fa.callArgs, func(v string) bool { return slices.Contains(ciVars, v) || strings.HasPrefix(v, "GITHUB_") })
}

// exemption は、証拠を問わない区分とその理由。
type exemption struct {
	Categories []string
	Reason     string
}

// noEvidence は、証拠を問わない入口（道具と入口の target の組）と区分。区分の前提がコードの字面に現れない入口に限る。
// 印は要し、表の組の呼び出しで使われない行は落とす。表に無い区分の証拠は問う。
var noEvidence = map[[2]string]exemption{
	{"makefiles-readme", "help"}: {Categories: []string{"terminal"}, Reason: "一覧の表示だけを扱う（決定4）。表示だけであることは道具のコードの字面に現れない"},
}

var errEvidence = xerrors.New("印の区分の前提を、道具のコードが使っていません")

// pkgFiles は、道具の package から辿れる、このモジュールの1つの package の非テストの Go のファイル。
type pkgFiles struct {
	Dir   string
	Files []string
}

// depsFunc は、道具の名前から、辿れるこのモジュールの package を返します。
type depsFunc func(tool string) ([]pkgFiles, error)

// facts は、道具のコードから集めた、証拠になりうる事実。
type facts struct {
	callArgs []string
	substrs  []string
	imports  []string
	stdin    bool
}

// collect は、package の Go のファイルを読み、証拠になりうる事実を集めます。読めないファイルは誤りにする。呼び出しの引数の
// 名前は、同じ package の文字列の定数なら、その値として数える（コマンドの名前を定数に置いた起動を拾う）。
func collect(pkgs []pkgFiles) (facts, error) {
	var fa facts
	fset := token.NewFileSet()
	for _, p := range pkgs {
		files := make([]*ast.File, 0, len(p.Files))
		for _, name := range p.Files {
			f, err := parser.ParseFile(fset, filepath.Join(p.Dir, name), nil, parser.SkipObjectResolution)
			if err != nil {
				return facts{}, xerrors.Wrapf(errShape, "%s を Go として読めません", name)
			}
			files = append(files, f)
		}
		consts := stringConsts(files)
		for _, f := range files {
			for _, im := range f.Imports {
				if v, err := strconv.Unquote(im.Path.Value); err == nil {
					fa.imports = append(fa.imports, v)
				}
			}
			ast.Inspect(f, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.CallExpr:
					for _, a := range x.Args {
						if v, ok := stringLit(a); ok {
							fa.callArgs = append(fa.callArgs, v)
						} else if id, ok := a.(*ast.Ident); ok {
							if v, ok := consts[id.Name]; ok {
								fa.callArgs = append(fa.callArgs, v)
							}
						}
					}
				case *ast.BasicLit:
					if v, ok := stringLit(x); ok {
						fa.substrs = append(fa.substrs, v)
					}
				case *ast.SelectorExpr:
					if id, ok := x.X.(*ast.Ident); ok && id.Name == "os" && x.Sel.Name == "Stdin" {
						fa.stdin = true
					}
				}
				return true
			})
		}
	}
	return fa, nil
}

// stringConsts は、files の package の水準の、文字列の字面を値に持つ定数を返します。
func stringConsts(files []*ast.File) map[string]string {
	out := map[string]string{}
	for _, f := range files {
		for _, d := range f.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok || g.Tok != token.CONST {
				continue
			}
			for _, sp := range g.Specs {
				vs, ok := sp.(*ast.ValueSpec)
				if !ok || len(vs.Names) != len(vs.Values) {
					continue
				}
				for i, n := range vs.Names {
					if v, ok := stringLit(vs.Values[i]); ok {
						out[n.Name] = v
					}
				}
			}
		}
	}
	return out
}

func stringLit(e ast.Expr) (string, bool) {
	b, ok := e.(*ast.BasicLit)
	if !ok || b.Kind != token.STRING {
		return "", false
	}
	v, err := strconv.Unquote(b.Value)
	return v, err == nil
}

// has は、事実が区分 c の証拠を含むかを返します。
func (fa facts) has(c category) bool {
	if c.stdin && fa.stdin {
		return true
	}
	if slices.ContainsFunc(c.cmds, func(cmd string) bool { return slices.Contains(fa.callArgs, cmd) }) &&
		(len(c.with) == 0 || slices.ContainsFunc(c.with, func(w string) bool { return slices.Contains(fa.callArgs, w) })) {
		return true
	}
	if slices.ContainsFunc(c.substrs, func(l string) bool {
		return slices.ContainsFunc(fa.substrs, func(v string) bool { return strings.Contains(v, l) })
	}) {
		return true
	}
	return slices.ContainsFunc(c.imports, func(im string) bool {
		return slices.ContainsFunc(fa.imports, func(v string) bool { return v == im || strings.HasSuffix(im, "/") && strings.HasPrefix(v, im) })
	})
}
