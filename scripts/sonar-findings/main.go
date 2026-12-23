// sonar-findings は、SonarCloud が Pull Request の解析で新しく報告した未解決の所見
// （api/issues/search の頁）を読み、影響の重大度で振り分けて SARIF と要約を書きます。
// BLOCKER か HIGH の所見が1件でもあれば失敗で返します（ADR-0501 決定6）。
//
//	sonar-findings -pages <dir> -sarif <path> -summary <path>
//
// <dir> には取得した頁を page-1.json, page-2.json … の名前で置きます。頁が欠けている、
// 頁どうしの total や pageSize が食い違う、所見の数が total と合わない、のどれも
// 「所見なし」と読まずに誤りで返します。
//
// 終了コードは、BLOCKER・HIGH なしが 0、ありが 1、入力を読めないときが 2 です。
package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

var (
	errUsage = xerrors.New("使い方: sonar-findings -pages <dir> -sarif <path> -summary <path>")
	errWrite = xerrors.New("出力を書けません")
	errHigh  = xerrors.New("影響の重大度が BLOCKER か HIGH の所見があります")
)

func main() {
	log.SetFlags(0)
	err := run(os.Args[1:], os.Stderr)
	switch {
	case err == nil:
	case xerrors.Is(err, errHigh):
		log.Printf("❌ sonar-findings: %v", err)
		os.Exit(1)
	default:
		log.Printf("❌ sonar-findings: %v", err)
		os.Exit(2)
	}
}

func run(args []string, stderr io.Writer) error {
	fset := flag.NewFlagSet("sonar-findings", flag.ContinueOnError)
	fset.SetOutput(stderr)
	pagesDir := fset.String("pages", "", "取得した頁（page-<n>.json）を置いたディレクトリ")
	sarifPath := fset.String("sarif", "", "書き出す SARIF のパス")
	summaryPath := fset.String("summary", "", "書き出す要約（Markdown）のパス")
	if err := fset.Parse(args); err != nil {
		return xerrors.Wrapf(errUsage, "%v", err)
	}
	if *pagesDir == "" || *sarifPath == "" || *summaryPath == "" || fset.NArg() > 0 {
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
	doc, err := sarifJSON(findings)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Clean(*sarifPath), doc, 0o600); err != nil {
		return xerrors.Wrapf(errWrite, "%s: %v", *sarifPath, err)
	}
	if err := os.WriteFile(filepath.Clean(*summaryPath), []byte(summary(findings)), 0o600); err != nil {
		return xerrors.Wrapf(errWrite, "%s: %v", *summaryPath, err)
	}
	if n := countHigh(findings); n > 0 {
		return xerrors.Wrapf(errHigh, "%d 件", n)
	}
	fmt.Fprintf(stderr, "✅ sonar-findings: BLOCKER・HIGH の所見はありません（所見 %d 件）\n", len(findings))

	return nil
}
