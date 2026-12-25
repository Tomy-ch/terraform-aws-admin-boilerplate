// check-set は、CI の job が呼ぶ検査の組（lib/checkset）を走らせ、検査ごとに名前と合否を1行ずつ出します。
//
//	check-set run -set <組> -make <make のパス>
//
// 組の検査は1回の子の make で -k に走らせる（tf-init などの前提を共有する）。子の make は、検査が通るたびに
// `check-set-passed/<検査>` のレシピで、起動ごとに OS の一時ディレクトリの下へ作る置き場に <検査> の印を作る
// （.makefiles/terraform/check-sets.mk）。子の make が 0 以外で終わるか、印の無い検査が1つでもあれば落ちる。make のほかの
// 道具は起動しない（ADR-0702 決定24）。組が無い・空、置き場を作れない、make を起動できない、使い方の誤りは終了コード 2、
// 落ちた検査は 1 です。
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"scripts/lib/checkset"
	"scripts/lib/workdir"
	"scripts/lib/xerrors"
)

var (
	errUsage  = xerrors.New("使い方: check-set run -set <組> -make <make のパス>")
	errOut    = xerrors.New("印の置き場を用意できません")
	errEmpty  = xerrors.New("組の検査が0件です")
	errFailed = xerrors.New("落ちた検査があります")
	// errMakeFlags は、呼び手の make が、失敗を無視するか検査を走らせない flag（-i・-n・-t・-q）を子へ渡すことを表す。
	// 子の make は失敗した検査の後でも印を残すか、何も走らせずに印を残す。
	errMakeFlags = xerrors.New("検査を走らせないか失敗を無視する make の flag があります")
)

func main() {
	err := run(os.Args[1:], os.Stdout, "", os.Getenv("MAKEFLAGS"), checkset.Targets, runMake)
	if err != nil {
		fmt.Fprintf(os.Stderr, "❌ check-set: %v\n", err)
	}
	os.Exit(exitCode(err))
}

func exitCode(err error) int {
	switch {
	case err == nil:
		return 0
	case xerrors.Is(err, errFailed):
		return 1
	default:
		return 2
	}
}

// maker は、make を args で起動し、出力を stdout と stderr へそのまま出して、終了コードを返します。起動できない・シグナルで
// 終わったときは errTool です。
type maker func(path string, args []string, stdout, stderr io.Writer) (int, error)

// run は組を走らせます。parent は印の置き場を作る親（空なら OS の一時ディレクトリ）、makeflags は呼び手の make の
// MAKEFLAGS（子の make が受け継ぐ）、targetsOf は組の名前から検査の一覧を返します（lib/checkset）。
func run(args []string, w io.Writer, parent, makeflags string, targetsOf func(string) ([]string, error), mk maker) error {
	if len(args) == 0 || args[0] != "run" {
		return errUsage
	}
	fset := flag.NewFlagSet("check-set run", flag.ContinueOnError)
	fset.SetOutput(w)
	name := fset.String("set", "", "組の名前")
	makePath := fset.String("make", "", "make のパス（$(MAKE)）")
	if err := fset.Parse(args[1:]); err != nil {
		return xerrors.Wrapf(errUsage, "%v", err)
	}
	if *name == "" || *makePath == "" || fset.NArg() > 0 {
		return errUsage
	}
	if err := checkMakeFlags(makeflags); err != nil {
		return err
	}
	targets, err := targetsOf(*name)
	if err != nil {
		return err
	}
	// 0件で子の make を起動すると、ゴールが無いので既定のゴールを走らせる。
	if len(targets) == 0 {
		return xerrors.Wrapf(errEmpty, "%s", *name)
	}
	dir, cleanup, err := workdir.Temp(parent, "check-set-"+*name+"-")
	if err != nil {
		return xerrors.Wrapf(errOut, "%v", err)
	}
	defer cleanup()
	code, err := mk(*makePath, checkset.ChildArgs(dir, targets), w, os.Stderr)
	if err != nil {
		return err
	}

	return report(w, dir, targets, code)
}

// ignoringFlags は、失敗を無視するか検査を走らせない make の flag の1文字と長い名前。argShort は、引数を取る1文字の
// flag。- 付きの語でこれに当たった後ろの文字は、その引数である（-ki は k と i、-Iintq は I とその引数）。
var (
	ignoringShort = "intq"
	argShort      = "CEfIjlOoW"
	ignoringLong  = []string{"--ignore-errors", "--just-print", "--dry-run", "--recon", "--touch", "--question"}
)

// checkMakeFlags は、MAKEFLAGS の値が失敗を無視するか検査を走らせない flag を持てば errMakeFlags を返します。GNU make は
// 引数を取らない1文字の flag を、`-` を付けずに1語目へまとめて置く（`ik`）。`--` の後ろはコマンドラインの変数なので見ない。
func checkMakeFlags(makeflags string) error {
	for i, f := range strings.Fields(makeflags) {
		if f == "--" {
			break
		}
		if strings.Contains(f, "=") && !strings.HasPrefix(f, "-") {
			continue
		}
		if ignoringFlag(i, f) {
			return xerrors.Wrapf(errMakeFlags, "%q", f)
		}
	}

	return nil
}

// ignoringFlag は、MAKEFLAGS の i 番目の語 f が、失敗を無視するか検査を走らせない flag を持てば真を返します。
func ignoringFlag(i int, f string) bool {
	if strings.HasPrefix(f, "--") {
		return slices.ContainsFunc(ignoringLong, func(l string) bool {
			return f == l || strings.HasPrefix(f, l+"=")
		})
	}

	return strings.ContainsAny(shortFlags(i, f), ignoringShort)
}

// shortFlags は、MAKEFLAGS の i 番目の語 f が持つ、引数ではない1文字の flag の列を返します。- 付きの語は引数を取る flag
// の手前まで、- の無い1語目はそのまま、それ以外は空です。
func shortFlags(i int, f string) string {
	switch {
	case strings.HasPrefix(f, "-") && len(f) > 1:
		short := f[1:]
		if k := strings.IndexAny(short, argShort); k >= 0 {
			short = short[:k]
		}

		return short
	case i == 0:
		return f
	}

	return ""
}

// report は、検査ごとに印の有無を ✅・❌ の1行で出し、子の make の終了コード code が 0 でないか、印の無い検査が在れば
// errFailed を返します。検査が0件なら errEmpty です。
func report(w io.Writer, dir string, targets []string, code int) error {
	if len(targets) == 0 {
		return errEmpty
	}
	var failed []string
	for _, t := range targets {
		if _, err := os.Stat(filepath.Join(dir, t)); err == nil {
			fmt.Fprintf(w, "✅ %s\n", t)

			continue
		}
		fmt.Fprintf(w, "❌ %s\n", t)
		failed = append(failed, t)
	}
	switch {
	case len(failed) > 0:
		return xerrors.Wrapf(errFailed, "%s（make の終了コード %d）", strings.Join(failed, "・"), code)
	case code != 0:
		return xerrors.Wrapf(errFailed, "どの検査にも印があるのに、make が終了コード %d で終わりました", code)
	}

	return nil
}
