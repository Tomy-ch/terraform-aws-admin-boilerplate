// binary-blob-lint は、範囲 -from..-to の commit が足した blob に、実行形式（ELF・Mach-O・PE）が無いことを検査します。
//
//	binary-blob-lint check -from <base> -to <head>
//
// 解いている問題:
//
// **途中の commit で入れて後の commit で外したバイナリは、head の木に残らないまま、merge で履歴に残ります。** force push を
// しない規則の下では後から消せません。head の木を読む検査（typos-gate・editorconfig-gate の範囲の突き合わせ）は、この形を
// 見ません。
//
// 範囲の commit から届き、起点からは届かない object を git rev-list --objects で挙げ、blob の先頭を読みます。差分ではなく
// object を見るので、merge commit の中で足した blob も対象に入ります。拡張子と実行権は見ません。
//
// -from と -to は git の引数に置かず、[gitrev] の取り決めで commit の sha へ解決します。範囲の commit が0件なら落とします
// —— 積んだ commit が無いのか、範囲の解決が壊れたのかを、緑からは見分けられないためです。削除だけの commit のように、
// commit が在って足した blob が0件の範囲は通し、件数を出します。浅い取得のリポジトリは、範囲の途中の commit が黙って欠けるので
// 落とします。一覧から読んだ commit の数は、git rev-list --count で数え直した数と突き合わせます（ADR-0702 決定15）。
//
// 実行形式が見つかれば終了コード 1、使い方の誤り・範囲の解決・浅い取得・git の失敗・読めない出力・0件は 2 です。
package main

import (
	"io"
	"os"

	"scripts/lib/gitenv"
	"scripts/lib/toolrun"
	"scripts/lib/xerrors"
)

var (
	errUsage      = xerrors.New("引数が正しくありません")
	errNoBase     = xerrors.New("比較対象が解決できません。GITHUB_BASE_REF を渡すか COMMITLINT_FROM を指定してください")
	errUnresolved = xerrors.New("commit へ解決できません（浅い取得、ref の取り違え、または rev の形が不正）")
	errGit        = xerrors.New("git が失敗しました")
	errShallow    = xerrors.New("浅い取得のリポジトリです。範囲の途中の commit が欠けるので、git fetch --unshallow で完全な履歴を取得してください")
	errNoCommits  = xerrors.New("検査対象の commit が 0 件です。参照解決が壊れている可能性があります")
	errFound      = xerrors.New("実行形式の blob を足す commit があります")
)

// envFunc は、外側のリポジトリから切り離した git の env を返します。テストは差し替えます。
type envFunc func() ([]string, error)

func main() {
	os.Exit(report(run(os.Args[1:], os.Stdout, command, gitEnv), os.Stderr))
}

func gitEnv() ([]string, error) { return gitenv.Env(os.Environ()) }

func run(args []string, w io.Writer, tool toolFunc, env envFunc) error {
	if len(args) == 0 {
		return xerrors.Wrap(errUsage, "サブコマンドがありません")
	}
	switch args[0] {
	case "check":
		return runCheck(args[1:], w, tool, env, ".")
	default:
		return xerrors.Wrapf(errUsage, "知らないサブコマンド %q", args[0])
	}
}

func report(err error, w io.Writer) int {
	toolrun.Report("binary-blob-lint", err, w)

	return toolrun.ExitCode(err, errFound)
}
