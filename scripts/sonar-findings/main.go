// sonar-findings は、SonarCloud が Pull Request の解析で新しく報告した未解決の所見
// （api/issues/search の頁）を読み、影響の重大度で振り分けて要約を書きます。
// BLOCKER か HIGH の所見が1件でもあれば失敗で返します（ADR-0501 決定6）。
//
//	sonar-findings -pages <dir> -summary <path>
//
// <dir> には取得した頁を page-1.json, page-2.json … の名前で置きます。頁が欠けている、
// 頁どうしの total や pageSize が食い違う、所見の数が total と合わない、のどれも
// 「所見なし」と読まずに誤りで返します。
//
// 終了コードは、BLOCKER・HIGH なしが 0、ありが 1、入力を読めないときが 2 です。
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

var (
	errUsage = xerrors.New("使い方: sonar-findings -pages <dir> -summary <path>")
	errWrite = xerrors.New("出力を書けません")
	errHigh  = xerrors.New("影響の重大度が BLOCKER か HIGH の所見があります")
)

func main() {
	log.SetFlags(0)
	err := run(os.Args[1:], os.Stderr)
	if err != nil {
		log.Printf("❌ sonar-findings: %v", err)
	}
	os.Exit(exitCode(err))
}

// exitCode は、BLOCKER・HIGH の所見を 1、入力を読めないことを 2 に分けます。
func exitCode(err error) int {
	switch {
	case err == nil:
		return 0
	case xerrors.Is(err, errHigh):
		return 1
	default:
		return 2
	}
}

func run(args []string, stderr io.Writer) error {
	fset := flag.NewFlagSet("sonar-findings", flag.ContinueOnError)
	fset.SetOutput(stderr)
	pagesDir := fset.String("pages", "", "取得した頁（page-<n>.json）を置いたディレクトリ")
	summaryPath := fset.String("summary", "", "書き出す要約（Markdown）のパス")
	if err := fset.Parse(args); err != nil {
		return xerrors.Wrapf(errUsage, "%v", err)
	}
	if *pagesDir == "" || *summaryPath == "" || fset.NArg() > 0 {
		return errUsage
	}

	issues, err := readPages(*pagesDir)
	if err != nil {
		return err
	}
	findings, err := classify(issues)
	if err != nil {
		return err
	}
	if err := writeSummary(*summaryPath, summary(findings)); err != nil {
		return err
	}
	if n := countHigh(findings); n > 0 {
		return xerrors.Wrapf(errHigh, "%d 件", n)
	}
	fmt.Fprintf(stderr, "✅ sonar-findings: BLOCKER・HIGH の所見はありません（所見 %d 件）\n", len(findings))

	return nil
}

// writeSummary は要約を無いパスへ新しく作って書きます。既にある出力を上書きせず、書けなければこの呼び出しが
// 作ったものを消します —— 呼び手は要約が在ることを、この実行が入力を読み切った印として使います。出力先の
// ディレクトリは呼び手がこの実行のためだけに作るもので、別の実行と共有しません。
func writeSummary(path, sum string) error {
	return writeSummaryWith(createExcl, path, sum)
}

func writeSummaryWith(create func(string) (io.WriteCloser, error), path, sum string) error {
	path = filepath.Clean(path)
	f, err := create(path)
	if err != nil {
		return xerrors.Wrapf(errWrite, "%v", err)
	}
	_, werr := io.WriteString(f, sum)
	err = errors.Join(werr, f.Close())
	if err == nil {
		return nil
	}
	if rerr := os.Remove(path); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
		err = errors.Join(err, rerr)
	}

	return xerrors.Wrapf(errWrite, "%v", err)
}

func createExcl(path string) (io.WriteCloser, error) {
	return os.OpenFile(filepath.Clean(path), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
}
