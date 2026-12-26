// commit-range は、Pull Request がベースの上へ積んだ commit の範囲 -from..-to を検査します。
//
//	commit-range check -from <base> -to <head> [-allow-empty]
//	commit-range blobs -from <base> -to <head>
//
// check は、commit message の検査（make commitlint-range）の前段で、範囲が merge でない commit を1件以上持つことを確かめ、
// その件数を出します。commitlint の起動は make が持ちます（ADR-0702 決定24）。**commitlint は範囲が0件でも違反なしで通り、
// merge commit の message は既定で無視する**ので、merge でない commit が0件の範囲は「積んだ commit が無い」のか「ref が
// 解決できない」のかに関わらず落とします。-allow-empty は push の前の検査（make commitlint-push）だけが渡します。tag や ref の削除だけの
// push では範囲が0件のことがあるためで、呼び出し側は、この0件だけを終了コード 3 で見分けて commitlint を起動しません（commitlint は、両端が
// 同じ commit の範囲を誤りにします）。両端が commit へ解決できない範囲は、渡しても落とします。
//
// blobs は、範囲の commit が足した blob に、実行形式（ELF・Mach-O・PE）が無いことを検査します。**途中の commit で入れて後の
// commit で外したバイナリは、head の木に残らないまま、merge で履歴に残ります。** force push をしない規則の下では後から
// 消せず、head の木を読む検査はこの形を見ません。差分ではなく、範囲の commit から届いて起点からは届かない object
// （git rev-list --objects）を見るので、merge commit の中で足した blob も対象に入ります。拡張子と実行権は見ません。commit が
// 0件の範囲は落とします。削除だけの commit のように、commit が在って足した blob が0件の範囲は通し、件数を出します。浅い取得の
// リポジトリは、範囲の途中の commit が黙って欠けるので落とします。一覧から読んだ commit の数は、git rev-list --count で
// 数え直した数と突き合わせます（ADR-0702 決定15）。
//
// -from と -to は git の引数に置かず、[gitrev] の取り決めで commit の sha へ解決してから、git rev-list の stdin で渡します。
//
// 終了コードは、blobs が実行形式を見つけたときだけ 1、-allow-empty の0件だけ 3 で、ほかの失敗はどれも 2 です —— 違反（commitlint の 1 を含む）と
// 検査不全を呼び出し側が分けるためです。
package main

import (
	"errors"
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
	errFound      = xerrors.New("実行形式の blob を足す commit があります")
	errEmptyRange = xerrors.New("範囲の commit が 0 件です")
	errNoCommits  = xerrors.New("検査対象の commit が 0 件です。参照解決が壊れている可能性があります")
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
	case "blobs":
		return runBlobs(args[1:], w, tool, env, ".")
	default:
		return xerrors.Wrapf(errUsage, "知らないサブコマンド %q", args[0])
	}
}

// emptyRangeCode は、-allow-empty の範囲が0件だったことの終了コードです。make commitlint-push が読みます。
const emptyRangeCode = 3

func report(err error, w io.Writer) int {
	if errors.Is(err, errEmptyRange) {
		return emptyRangeCode
	}
	toolrun.Report("commit-range", err, w)

	return toolrun.ExitCode(err, errFound)
}
