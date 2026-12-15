// ops-migrate は、Terraform の宣言の外の AWS の書き込みを、承認した manifest だけで行い記録する機構の芯です
// （ADR-0606）。AWS へ要求を送らずに決まる部分 —— 制御ファイルの読みと検査、argv の照合、組み込みの拒否、型付きの
// 操作からの argv の生成、manifest の符号化と digest、記録の key、照合（verify）の判定、公開の要約 —— を持ちます。
//
//	ops-migrate check -control <path>
//
// check は、制御ファイルを読み、ADR-0606 決定9-11 の静的な検査を掛けます。本検査の前に、同じ起動の中で、落ちるべき
// 制御ファイル（canary）に同じ検査を当て、落ちなければ本検査を行わずに失敗します（ADR-0702 決定25）。
//
// 終了コードは、通れば 0、違反か canary の不成立は 1、使い方の誤り・読めない入力・ルールの0件と、制御ファイルを
// 解釈できない（JSON の誤り・未知の項目・重複した鍵・必須の欠け）ときは 2 です。
// 機構は外部のプログラムを起動しません（ADR-0606 決定7）。
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const toolName = "ops-migrate"

var (
	errUsage      = xerrors.New("引数が正しくありません")
	errRead       = xerrors.New("入力を読めません")
	errShape      = xerrors.New("制御ファイルの形が誤っています")
	errNoRules    = xerrors.New("ルールが0件です")
	errReason     = xerrors.New("reason が空か空白だけです")
	errExpired    = xerrors.New("expires を過ぎています")
	errRegexp     = xerrors.New("正規表現を解釈できません")
	errMatchForm  = xerrors.New("match の形が誤っています")
	errBuiltin    = xerrors.New("組み込みの拒否に当たります")
	errDeadRule   = xerrors.New("上のルールに覆われて当たりません")
	errOverlap    = xerrors.New("上の allow が下の approve と重なります")
	errCountTail  = xerrors.New("count の後に、範囲と argv の重なりうる終端のルールがありません")
	errPhase      = xerrors.New("phase: apply がありません")
	errCanary     = xerrors.New("canary が期待どおりに落ちません")
	errViolation  = xerrors.New("制御ファイルの検査が落ちました")
	errUnknownOp  = xerrors.New("型付きの操作の一覧にない操作です")
	errOpArgs     = xerrors.New("操作の引数が誤っています")
	errRecordKey  = xerrors.New("記録の key を組めません")
	errEncode     = xerrors.New("符号化できません")
	errNoArgvHead = xerrors.New("argv にサービスと操作がありません")
)

func main() {
	wd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "❌ %s: %v\n", toolName, err)
		os.Exit(2)
	}
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, wd, time.Now()))
}

// run は、サブコマンドを振り分け、エラーを stderr へ1行で書いて終了コードを返します（scripts/README.md の Test Strategy）。
func run(args []string, stdout, stderr io.Writer, workdir string, now time.Time) int {
	err := dispatch(args, stdout, workdir, now)
	if err != nil {
		fmt.Fprintf(stderr, "❌ %s: %s\n", toolName, oneLine(err.Error()))
	}

	return exitCode(err)
}

func dispatch(args []string, stdout io.Writer, workdir string, now time.Time) error {
	if len(args) == 0 {
		return xerrors.Wrap(errUsage, "サブコマンドがありません（check）")
	}
	if args[0] != "check" {
		return xerrors.Wrapf(errUsage, "知らないサブコマンド %q", args[0])
	}

	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	path := fs.String("control", "", "制御ファイルの path")
	if err := fs.Parse(args[1:]); err != nil {
		return xerrors.Wrapf(errUsage, "%v", err)
	}
	if *path == "" || fs.NArg() != 0 {
		return xerrors.Wrap(errUsage, "check -control <path>")
	}

	return runCheck(workdir, *path, stdout, now, builtinCanary)
}

func exitCode(err error) int {
	switch {
	case err == nil:
		return 0
	case xerrors.Is(err, errViolation), xerrors.Is(err, errCanary):
		return 1
	default:
		return 2
	}
}
