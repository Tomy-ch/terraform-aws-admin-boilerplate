// doc-router-lint は、編集先を統べる文書を引く表（.agents/doc-router/routes.conf。読み方は lib/docrouter）の行が、
// どれも壊れていないことを検査します。
//
//	doc-router-lint [-root <リポジトリ直下>]
//
// 各行の glob が、その行の文書のほかの、作業ツリーに在る追跡ファイルの少なくとも1つに当たり、右辺の各文書が追跡
// された通常のファイルとして在ることを確かめる。表は不完全でよく、載っていないファイルは問わない —— 欠陥は間違った
// 行だけである。表を読めない・表が通常のファイルでない・空・追跡されたファイルが0件・表のデータ行の数とパーサーが
// 読んだ行の数の食い違いは終了コード 2、壊れた行は 1。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"terraform-aws-boilerplate/scripts/lib/docrouter"
	"terraform-aws-boilerplate/scripts/lib/gitenv"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

var (
	errUsage     = xerrors.New("使い方: doc-router-lint [-root <リポジトリ直下>]")
	errNoTracked = xerrors.New("git の追跡するファイルが0件です")
	errCount     = xerrors.New("表のデータ行の数と、読んだ行の数が食い違います")
	errBroken    = xerrors.New("doc-router の表に壊れた行があります")
)

// lister は、root の下で git が追跡するファイルを、root からの相対パスで返します。
type lister func(root string) ([]string, error)

// parser は、表の中身を行に読みます。件数の食い違いの番兵（dataLines）を試すために差し替える。
type parser func(content []byte) ([]docrouter.Route, error)

func main() {
	log.SetFlags(0)
	err := run(os.Args[1:], os.Stdout, gitLsFiles, docrouter.Parse)
	if err != nil {
		log.Printf("❌ doc-router-lint: %v", err)
	}
	os.Exit(exitCode(err))
}

func exitCode(err error) int {
	switch {
	case err == nil:
		return 0
	case xerrors.Is(err, errBroken):
		return 1
	default:
		return 2
	}
}

func run(args []string, out io.Writer, ls lister, parse parser) error {
	fset := flag.NewFlagSet("doc-router-lint", flag.ContinueOnError)
	fset.SetOutput(io.Discard)
	root := fset.String("root", ".", "リポジトリ直下")
	if err := fset.Parse(args); err != nil || fset.NArg() > 0 {
		return errUsage
	}

	content, err := docrouter.ReadFile(*root)
	if err != nil {
		return err
	}
	routes, err := parse(content)
	if err != nil {
		return err
	}
	if n := dataLines(string(content)); n != len(routes) {
		return xerrors.Wrapf(errCount, "データ行 %d、読んだ行 %d", n, len(routes))
	}

	tracked, err := ls(*root)
	if err != nil {
		return err
	}
	if len(tracked) == 0 {
		return errNoTracked
	}
	broken, refs, err := check(*root, routes, tracked)
	if err != nil {
		return err
	}
	if len(broken) > 0 {
		return xerrors.Wrapf(errBroken, "\n  %s", strings.Join(broken, "\n  "))
	}
	fmt.Fprintf(out, "✅ doc-router-lint: %s の %d 行（指し先 %d 件）が、追跡されたファイル %d 件と照らして壊れていません\n",
		docrouter.File, len(routes), refs, len(tracked))

	return nil
}

// dataLines は、空行と `#` で始まる行のほかの行を数えます。パーサーとは別の経路で数え、パーサーが黙って読み
// 飛ばした行を見つける（ADR-0702 決定15）。
func dataLines(content string) int {
	n := 0
	for _, l := range strings.Split(content, "\n") {
		l = strings.TrimSpace(l)
		if l != "" && !strings.HasPrefix(l, "#") {
			n++
		}
	}

	return n
}

// check は、壊れた行の説明と、照らした指し先の数を返します。作業ツリーを調べられなければエラー。
func check(root string, routes []docrouter.Route, tracked []string) ([]string, int, error) {
	set := make(map[string]bool, len(tracked))
	for _, f := range tracked {
		set[f] = true
	}
	var broken []string
	refs := 0
	for _, rt := range routes {
		hit, err := globHits(root, rt, tracked)
		if err != nil {
			return nil, 0, err
		}
		if !hit {
			broken = append(broken, fmt.Sprintf("%d 行目: glob %s は、その行の文書のほかの、作業ツリーに在る追跡ファイルに当たりません", rt.Line, rt.Glob))
		}
		for _, d := range rt.Docs {
			refs++
			if !set[d] {
				broken = append(broken, fmt.Sprintf("%d 行目: 文書 %s は追跡されていません", rt.Line, d))

				continue
			}
			if info, err := os.Lstat(filepath.Join(root, d)); err != nil || !info.Mode().IsRegular() {
				broken = append(broken, fmt.Sprintf("%d 行目: 文書 %s は通常のファイルではありません", rt.Line, d))
			}
		}
	}

	return broken, refs, nil
}

// globHits は、rt の glob が、rt の文書のほかの、作業ツリーにディレクトリでなく在る追跡ファイルに当たるかを返し
// ます。文書だけに当たる行は、自分を指しているだけで何も案内しない。index に残って作業ツリーから消えたファイルと、
// 同じ名前のディレクトリに置き換わったものは、commit すれば無くなる。在る候補が1つも無く、無いことのほかの理由で
// 調べられない候補があればエラー（候補の順に依らない）。
func globHits(root string, rt docrouter.Route, tracked []string) (bool, error) {
	var unknown error
	for _, f := range tracked {
		if slices.Contains(rt.Docs, f) || !docrouter.Match(rt.Glob, f) {
			continue
		}
		info, err := os.Lstat(filepath.Join(root, f))
		switch {
		case err == nil && !info.IsDir():
			return true, nil
		case err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) && unknown == nil:
			unknown = xerrors.Wrapf(err, "%s", f)
		}
	}

	return false, unknown
}

// gitLsFiles は、root の下で git が追跡するファイルを返します。hook が渡す GIT_DIR・GIT_INDEX_FILE を外した env で
// 起動する。
func gitLsFiles(root string) ([]string, error) {
	env, err := gitenv.Env(os.Environ())
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(context.Background(), "git", "-c", "core.hooksPath=/dev/null", "-c", "core.quotepath=false", "ls-files", "-z")
	cmd.Dir = root
	cmd.Env = env
	out, err := cmd.Output()
	if err != nil {
		return nil, xerrors.Wrapf(err, "git ls-files")
	}
	var files []string
	for _, f := range strings.Split(string(out), "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}

	return files, nil
}
