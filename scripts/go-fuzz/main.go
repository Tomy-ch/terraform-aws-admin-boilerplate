// Package main は、scripts/ の Go の fuzz の対象（`func FuzzXxx(f *testing.F)`）を列挙し、1つずつ時間を区切って走らせる
// ツール。週次の workflow（go-fuzz-schedule.yaml）が `make go-fuzz` で呼ぶ。
//
//	list  対象を `<package> <名前>` の形で1行ずつ出す
//	run   対象ごとに `go test -run '^$' -fuzz '^<名前>$' -fuzztime <時間> <package>` を順に走らせる
//
// 対象は、scripts/ の下の `*_test.go` のうち、いまの GOOS・GOARCH と build tag でビルドされるものを AST で読んで集め、
// ファイルごとに `func Fuzz` で始まる行の数と突き合わせる（ADR-0702 決定15）。対象が0件なら成功で終えない（決定13）。
// 読めない・解釈できないテストのファイルはエラーにする（決定14）。-max-total を渡すと、対象の数と時間の積がそれを超える
// 実行を始めない（job の上限の前に、失敗の入力を上げる時間を残す）。
//
// 終了コードは、すべての対象が通れば 0、見つかった失敗があれば 1、対象が無い・数が合わない・読めない入力と使い方の誤りは 2。
package main

import (
	"context"
	"flag"
	"fmt"
	"go/ast"
	"go/build"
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
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

var (
	errUsage     = xerrors.New("usage: go-fuzz <list|run> [-fuzztime <時間>] [-max-total <時間>]")
	errBudget    = xerrors.New("対象の数と時間の積が -max-total を超えます")
	errNoTargets = xerrors.New("fuzz の対象が1つもありません")
	errCount     = xerrors.New("fuzz の対象の数が、func Fuzz で始まる行の数と合いません")
	errRead      = xerrors.New("テストのファイルを読めません")
	errFailed    = xerrors.New("fuzz の対象が失敗しました")
)

// fuzzLineRe は、AST とは別の経路で数える、fuzz の対象の宣言の行の形です。`Fuzz` の直後が小文字でない名前（Go の
// テストの名前の規則）の、レシーバの無い関数の宣言の行。
var fuzzLineRe = regexp.MustCompile(`(?m)^func Fuzz(?:[\p{Lu}\p{Lt}\p{Lm}\p{Lo}\pN_][\pL\pN_]*)?\(`)

// target は fuzz の対象1つ。Pkg は scripts/ からの相対の package のパス（`./lib/mdscan` の形）。
type target struct {
	Pkg  string
	Name string
}

// runFunc は、scripts/ を作業ディレクトリにして go を args で起動します。テストが差し替える継ぎ目である。
type runFunc func(ctx context.Context, dir string, args []string) error

func main() {
	log.SetFlags(0)
	code, err := run(context.Background(), os.Args[1:], "scripts", buildTags(os.Getenv("GOFLAGS")), goRunner, os.Stdout)
	if err != nil {
		log.Print("❌ go-fuzz: ", err)
	}
	os.Exit(code)
}

// run の tags は、起動する go test が GOFLAGS から受ける build tag。列挙を go test と同じ tag で行う。
func run(ctx context.Context, args []string, scripts string, tags []string, runGo runFunc, out io.Writer) (int, error) {
	if len(args) == 0 || (args[0] != "list" && args[0] != "run") {
		return 2, errUsage
	}
	fl := flag.NewFlagSet("go-fuzz", flag.ContinueOnError)
	fl.SetOutput(io.Discard)
	fuzztime := fl.Duration("fuzztime", 60*time.Second, "対象1つあたりの時間")
	maxTotal := fl.Duration("max-total", 0, "対象の数と時間の積の上限（0 は上限なし）")
	if err := fl.Parse(args[1:]); err != nil || fl.NArg() != 0 || *fuzztime <= 0 || *maxTotal < 0 {
		return 2, errUsage
	}
	targets, err := discover(scripts, tags)
	if err != nil {
		return 2, err
	}
	// 積は大きな時間であふれるので、割り算で比べる（整数の切り捨てでも、積が上限を超えることと同じになる）。
	if *maxTotal > 0 && args[0] == "run" && *fuzztime > *maxTotal/time.Duration(len(targets)) {
		return 2, xerrors.Wrapf(errBudget, "%d 個 × %s > %s", len(targets), *fuzztime, *maxTotal)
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
			failed = append(failed, fmt.Sprintf("%s %s: %v", t.Pkg, t.Name, err))
		}
	}
	if len(failed) > 0 {
		return 1, xerrors.Wrapf(errFailed, "%d 件（%s）。失敗の入力を見つけた対象は、その package の testdata/fuzz/ に入力を書く", len(failed), strings.Join(failed, "、"))
	}
	fmt.Fprintf(out, "✅ go-fuzz: fuzz の対象 %d 個を、それぞれ %s 走らせ、失敗の入力はありませんでした\n", len(targets), *fuzztime)
	return 0, nil
}

// discover は、scripts の下の `*_test.go` から fuzz の対象を、package と名前の順に返します。testdata と、名前が `.` か
// `_` で始まるディレクトリは Go が package として読まないので降りない。
func discover(scripts string, tags []string) ([]target, error) {
	bc := build.Default
	bc.BuildTags = tags
	var targets []target
	err := filepath.WalkDir(scripts, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return readErr(p, err)
		}
		if d.IsDir() {
			if p != scripts && skipDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		ts, err := fileTargets(scripts, p, &bc)
		targets = append(targets, ts...)
		return err
	})
	if err != nil {
		return nil, err
	}
	if len(targets) == 0 {
		return nil, errNoTargets
	}
	sort.Slice(targets, func(i, j int) bool {
		if targets[i].Pkg != targets[j].Pkg {
			return targets[i].Pkg < targets[j].Pkg
		}
		return targets[i].Name < targets[j].Name
	})
	return targets, nil
}

// buildTags は、GOFLAGS の `-tags=a,b`・`-tags a,b`・`--tags=…` が渡す build tag を返します（後に書いたものが勝つ）。
func buildTags(goflags string) []string {
	var tags []string
	fs := strings.Fields(goflags)
	for i := 0; i < len(fs); i++ {
		f := strings.TrimPrefix(fs[i], "-")
		switch {
		case strings.HasPrefix(f, "-tags=") || strings.HasPrefix(f, "tags="):
			tags = splitTags(f[strings.Index(f, "=")+1:])
		case (f == "tags" || f == "-tags") && i+1 < len(fs):
			i++
			tags = splitTags(fs[i])
		}
	}
	return tags
}

// splitTags は、カンマか空白で区切った build tag の並びを返します。
func splitTags(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' })
}

// isFuzzName は、name が Go の fuzz の対象の名前の規則（`Fuzz` の後が空か、小文字で始まらない）に当たるかを返します。
func isFuzzName(name string) bool {
	rest, ok := strings.CutPrefix(name, "Fuzz")
	if !ok {
		return false
	}
	r, _ := utf8.DecodeRuneInString(rest)
	return rest == "" || !unicode.IsLower(r)
}

// testingNames は、f が "testing" の package を参照する名前の集合を返します（別名の import を含む。. と _ は含めない）。
func testingNames(f *ast.File) map[string]bool {
	names := map[string]bool{}
	for _, im := range f.Imports {
		if p, err := strconv.Unquote(im.Path.Value); err != nil || p != "testing" {
			continue
		}
		switch {
		case im.Name == nil:
			names["testing"] = true
		case im.Name.Name != "." && im.Name.Name != "_":
			names[im.Name.Name] = true
		}
	}
	return names
}

// skipDir は、Go が package として読まないディレクトリ（testdata と、名前が `.` か `_` で始まるもの）かを返します。
func skipDir(name string) bool {
	return name == "testdata" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
}

// fileTargets は、scripts の下のファイル p が bc でビルドされるテストのファイルなら、その fuzz の対象を返します。AST の
// 対象の数と `func Fuzz` で始まる行の数が合わなければ errCount、読めない・解釈できなければ errRead です。
func fileTargets(scripts, p string, bc *build.Context) ([]target, error) {
	if !strings.HasSuffix(p, "_test.go") {
		return nil, nil
	}
	dir, name := filepath.Split(p)
	ok, err := bc.MatchFile(dir, name)
	if err != nil {
		return nil, readErr(p, err)
	}
	if !ok {
		return nil, nil
	}
	src, err := os.ReadFile(p) //nolint:gosec // scripts/ の下を走査する道具である
	if err != nil {
		return nil, readErr(p, err)
	}
	f, err := parser.ParseFile(token.NewFileSet(), p, src, 0)
	if err != nil {
		return nil, readErr(p, err)
	}
	rel, err := filepath.Rel(scripts, filepath.Dir(p))
	if err != nil {
		return nil, readErr(p, err)
	}
	names := testingNames(f)
	var targets []target
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if ok && fn.Recv == nil && isFuzzName(fn.Name.Name) && takesF(fn, names) {
			targets = append(targets, target{Pkg: "./" + filepath.ToSlash(rel), Name: fn.Name.Name})
		}
	}
	if lines := len(fuzzLineRe.FindAll(src, -1)); lines != len(targets) {
		return nil, xerrors.Wrapf(errCount, "%s: AST %d 個、行 %d 個", p, len(targets), lines)
	}
	return targets, nil
}

// readErr は、p を読めない・解釈できないことを、原因を添えた errRead で返します。
func readErr(p string, err error) error {
	return xerrors.Wrapf(errRead, "%s: %v", p, err)
}

// takesF は、fn の引数がちょうど1つで、その型が names のどれかの `*<名前>.F` かを返します。
func takesF(fn *ast.FuncDecl, names map[string]bool) bool {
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
	return ok && names[pkg.Name] && sel.Sel.Name == "F"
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
