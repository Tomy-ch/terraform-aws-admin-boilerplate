// Package main は、scripts/ の Go の fuzz の対象（`func FuzzXxx(f *testing.F)`）を列挙し、1つずつ時間を区切って走らせる
// ツール。週次の workflow（go-fuzz-schedule.yaml）が `make go-fuzz` で呼ぶ。
//
//	list  対象を `<package> <名前>` の形で1行ずつ出す
//	run   対象ごとに `go test -run '^$' -fuzz '^<名前>$' -fuzztime <時間> <package>` を順に走らせる
//
// 対象は、scripts/ の下の `*_test.go` を AST で読んで集め、`func Fuzz` で始まる行の数と突き合わせる（ADR-0702 決定15）。
// 対象が0件なら成功で終えない（決定13）。読めない・解釈できないテストのファイルはエラーにする（決定14）。
//
// 終了コードは、すべての対象が通れば 0、見つかった失敗があれば 1、対象が無い・数が合わない・読めない入力と使い方の誤りは 2。
package main

import (
	"context"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

var (
	errUsage     = xerrors.New("usage: go-fuzz <list|run> [-fuzztime <時間>]")
	errNoTargets = xerrors.New("fuzz の対象が1つもありません")
	errCount     = xerrors.New("fuzz の対象の数が、func Fuzz で始まる行の数と合いません")
	errRead      = xerrors.New("テストのファイルを読めません")
	errFailed    = xerrors.New("fuzz が失敗の入力を見つけました")
)

// fuzzLineRe は、AST とは別の経路で数える、fuzz の対象の宣言の行の形です。
var fuzzLineRe = regexp.MustCompile(`(?m)^func Fuzz[A-Z0-9_][A-Za-z0-9_]*\(`)

// target は fuzz の対象1つ。Pkg は scripts/ からの相対の package のパス（`./lib/mdscan` の形）。
type target struct {
	Pkg  string
	Name string
}

// runFunc は、scripts/ を作業ディレクトリにして go を args で起動します。テストが差し替える継ぎ目である。
type runFunc func(ctx context.Context, dir string, args []string) error

func main() {
	log.SetFlags(0)
	code, err := run(context.Background(), os.Args[1:], "scripts", goRunner, os.Stdout)
	if err != nil {
		log.Print("❌ go-fuzz: ", err)
	}
	os.Exit(code)
}

func run(ctx context.Context, args []string, scripts string, runGo runFunc, out io.Writer) (int, error) {
	if len(args) == 0 || (args[0] != "list" && args[0] != "run") {
		return 2, errUsage
	}
	fl := flag.NewFlagSet("go-fuzz", flag.ContinueOnError)
	fl.SetOutput(io.Discard)
	fuzztime := fl.Duration("fuzztime", 60*time.Second, "対象1つあたりの時間")
	if err := fl.Parse(args[1:]); err != nil || fl.NArg() != 0 || *fuzztime <= 0 {
		return 2, errUsage
	}
	targets, err := discover(scripts)
	if err != nil {
		return 2, err
	}
	if args[0] == "list" {
		for _, t := range targets {
			fmt.Fprintf(out, "%s %s\n", t.Pkg, t.Name)
		}
		return 0, nil
	}
	var failed []string
	for _, t := range targets {
		fmt.Fprintf(out, "▶ %s %s（%s）\n", t.Pkg, t.Name, *fuzztime)
		a := []string{"test", "-run", "^$", "-fuzz", "^" + t.Name + "$", "-fuzztime", fuzztime.String(), t.Pkg}
		if err := runGo(ctx, scripts, a); err != nil {
			failed = append(failed, t.Pkg+" "+t.Name)
		}
	}
	if len(failed) > 0 {
		return 1, xerrors.Wrapf(errFailed, "%d 件（%s）。入力は各 package の testdata/fuzz/ に書かれた", len(failed), strings.Join(failed, "、"))
	}
	fmt.Fprintf(out, "✅ go-fuzz: fuzz の対象 %d 個を、それぞれ %s 走らせ、失敗の入力はありませんでした\n", len(targets), *fuzztime)
	return 0, nil
}

// discover は、scripts の下の `*_test.go` から fuzz の対象を、package と名前の順に返します。testdata と、名前が `.` か
// `_` で始まるディレクトリは Go が package として読まないので降りない。
func discover(scripts string) ([]target, error) {
	var targets []target
	lines := 0
	err := filepath.WalkDir(scripts, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return xerrors.Wrapf(errRead, "%s: %v", p, err)
		}
		if d.IsDir() {
			if n := d.Name(); p != scripts && (n == "testdata" || strings.HasPrefix(n, ".") || strings.HasPrefix(n, "_")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(p) //nolint:gosec // scripts/ の下を走査する道具である
		if err != nil {
			return xerrors.Wrapf(errRead, "%s: %v", p, err)
		}
		lines += len(fuzzLineRe.FindAll(src, -1))
		f, err := parser.ParseFile(token.NewFileSet(), p, src, 0)
		if err != nil {
			return xerrors.Wrapf(errRead, "%s: %v", p, err)
		}
		rel, err := filepath.Rel(scripts, filepath.Dir(p))
		if err != nil {
			return xerrors.Wrapf(errRead, "%s: %v", p, err)
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if ok && fn.Recv == nil && fuzzLineRe.MatchString("func "+fn.Name.Name+"(") && takesF(fn) {
				targets = append(targets, target{Pkg: "./" + filepath.ToSlash(rel), Name: fn.Name.Name})
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(targets) == 0 {
		return nil, errNoTargets
	}
	if len(targets) != lines {
		return nil, xerrors.Wrapf(errCount, "AST %d 個、行 %d 個", len(targets), lines)
	}
	sort.Slice(targets, func(i, j int) bool {
		if targets[i].Pkg != targets[j].Pkg {
			return targets[i].Pkg < targets[j].Pkg
		}
		return targets[i].Name < targets[j].Name
	})
	return targets, nil
}

// takesF は、fn の引数がちょうど1つで、その型が `*testing.F` かを返します。
func takesF(fn *ast.FuncDecl) bool {
	ps := fn.Type.Params.List
	if len(ps) != 1 || len(ps[0].Names) > 1 {
		return false
	}
	star, ok := ps[0].Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	sel, ok := star.X.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "testing" && sel.Sel.Name == "F"
}

// goRunner は、dir を作業ディレクトリにして go を args で起動し、出力を標準出力と標準エラーへそのまま流します。
func goRunner(ctx context.Context, dir string, args []string) error {
	cmd := exec.CommandContext(ctx, "go", args...) //nolint:gosec // 引数は discover が AST から組む
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return xerrors.Wrapf(err, "go %s", strings.Join(args, " "))
	}
	return nil
}
