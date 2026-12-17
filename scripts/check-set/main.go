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
	"path"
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
)

func main() {
	err := run(os.Args[1:], os.Stdout, ".", runMake)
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

// maker は、make を args で起動し、終了コードを返します。起動できない・シグナルで終わったときは errTool です。
type maker func(path string, args []string) (int, error)

// run は、root を作業ディレクトリとして組を走らせます。
func run(args []string, w io.Writer, root string, mk maker) error {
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
	targets, err := checkset.Targets(*name)
	if err != nil {
		return err
	}
	dir, err := prepare(root, *out, *name)
	if err != nil {
		return err
	}
	makeArgs := []string{"--no-print-directory", "-k", "CHECK_SET_DIR=" + dir}
	for _, t := range targets {
		makeArgs = append(makeArgs, "check-set-passed/"+t)
	}
	code, err := mk(*makePath, makeArgs)
	if err != nil {
		return err
	}

	return report(w, dir, targets, code)
}

// prepare は、root/out/name を空の置き場として作り直し、そのパスを返します。out はリポジトリ直下の tmp/ の下の相対パスに
// 限る（検証と作り直しは lib/workdir）。
func prepare(root, out, name string) (string, error) {
	dir, err := workdir.Recreate(root, path.Join(filepath.ToSlash(out), name))
	if err != nil {
		return "", xerrors.Wrapf(errOut, "%v", err)
	}

	return dir, nil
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
