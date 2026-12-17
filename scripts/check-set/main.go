// check-set は、CI の job が呼ぶ検査の組（lib/checkset）を走らせ、検査ごとに名前と合否を1行ずつ出します。
//
//	check-set run -set <組> -make <make のパス> -out <置き場>
//
// 組の検査は1回の子の make で -k に走らせる（tf-init などの前提を共有する）。子の make は、検査が通るたびに
// `check-set-passed/<検査>` のレシピで <置き場>/<組>/<検査> を作る（.makefiles/terraform/check-sets.mk）。子の make が
// 0 以外で終わるか、印の無い検査が1つでもあれば落ちる。組が無い・空、置き場を作れない、make を起動できない、使い方の
// 誤りは終了コード 2、落ちた検査は 1 です。
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/checkset"
	"terraform-aws-boilerplate/scripts/lib/workdir"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

var (
	errUsage  = xerrors.New("使い方: check-set run -set <組> -make <make のパス> -out <置き場>")
	errOut    = xerrors.New("印の置き場を用意できません")
	errFailed = xerrors.New("落ちた検査があります")
	// errMakeFlags は、呼び手の make が、失敗を無視するか検査を走らせない flag（-i・-n・-t・-q）を子へ渡すことを表す。
	// 子の make は失敗した検査の後でも印を残すか、何も走らせずに印を残す。
	errMakeFlags = xerrors.New("検査を走らせないか失敗を無視する make の flag があります")
)

func main() {
	err := run(os.Args[1:], os.Stdout, ".", os.Getenv("MAKEFLAGS"), runMake)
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

// run は、root を作業ディレクトリとして組を走らせます。makeflags は呼び手の make の MAKEFLAGS（子の make が受け継ぐ）。
func run(args []string, w io.Writer, root, makeflags string, mk maker) error {
	if len(args) == 0 || args[0] != "run" {
		return errUsage
	}
	fset := flag.NewFlagSet("check-set run", flag.ContinueOnError)
	fset.SetOutput(w)
	name := fset.String("set", "", "組の名前")
	makePath := fset.String("make", "", "make のパス（$(MAKE)）")
	out := fset.String("out", "", "印の置き場")
	if err := fset.Parse(args[1:]); err != nil {
		return xerrors.Wrapf(errUsage, "%v", err)
	}
	if *name == "" || *makePath == "" || *out == "" || fset.NArg() > 0 {
		return errUsage
	}
	if err := checkMakeFlags(makeflags); err != nil {
		return err
	}
	targets, err := checkset.Targets(*name)
	if err != nil {
		return err
	}
	dir, cleanup, err := prepare(root, *out, *name)
	if err != nil {
		return err
	}
	defer cleanup()
	makeArgs := []string{"--no-print-directory", "-k", "CHECK_SET_DIR=" + dir}
	for _, t := range targets {
		makeArgs = append(makeArgs, "check-set-passed/"+t)
	}
	code, err := mk(*makePath, makeArgs, w, os.Stderr)
	if err != nil {
		return err
	}

	return report(w, dir, targets, code)
}

// prepare は、root/out の下に、起動ごとに別の空の置き場を作り、そのパスと後片付けを返します。out はリポジトリ直下の
// tmp/ の下の相対パスに限る（検証は lib/workdir）。起動ごとに分けるのは、同じ組を同時に走らせた別の起動の印を読まないため。
func prepare(root, out, name string) (string, func(), error) {
	base, err := workdir.Resolve(root, filepath.ToSlash(out))
	if err != nil {
		return "", nil, xerrors.Wrapf(errOut, "%v", err)
	}
	if err := os.MkdirAll(base, 0o750); err != nil {
		return "", nil, xerrors.Wrapf(errOut, "%s: %v", base, err)
	}
	dir, cleanup, err := workdir.Temp(base, name+"-")
	if err != nil {
		return "", nil, xerrors.Wrapf(errOut, "%s: %v", base, err)
	}

	return dir, cleanup, nil
}

// ignoringFlags は、失敗を無視するか検査を走らせない make の flag の1文字と長い名前。
var (
	ignoringShort = "intq"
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
		short := ""
		switch {
		case strings.HasPrefix(f, "--"):
			for _, l := range ignoringLong {
				if f == l || strings.HasPrefix(f, l+"=") {
					return xerrors.Wrapf(errMakeFlags, "%q", f)
				}
			}

			continue
		case strings.HasPrefix(f, "-") && len(f) > 1:
			// 引数を取る flag（-I<dir>・-j<数> など）の値は見ない。flag の文字は先頭の1文字だけ。
			short = f[1:2]
		case i == 0:
			short = f
		}
		if strings.ContainsAny(short, ignoringShort) {
			return xerrors.Wrapf(errMakeFlags, "%q", f)
		}
	}

	return nil
}

// report は、検査ごとに印の有無を ✅・❌ の1行で出し、子の make の終了コード code が 0 でないか、印の無い検査が在れば
// errFailed を返します。
func report(w io.Writer, dir string, targets []string, code int) error {
	if len(targets) == 0 {
		return xerrors.Wrap(errFailed, "検査が0件です")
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
