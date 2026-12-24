// promotion-compat は、線へ入る Pull Request の merge の木を、env を持つ各デプロイブランチの先頭のコードの昇格の受付が
// 読めるかを確かめます（ADR-0603 決定50〜52）。
//
//	promotion-compat check
//	    線の Pull Request の gate から呼ぶ。入力: BASE_SHA（Pull Request の base の commit）・MERGE_SHA（merge の結果の
//	    commit）・RUNNER_TEMP（任意）・GITHUB_STEP_SUMMARY（任意）
//
// 対象は BASE_SHA の木の branches.json で env を持つデプロイブランチのすべてで、MERGE_SHA の木の宣言とその集合が一致することを
// 要る。各デプロイブランチの先頭（refs/remotes/origin/<branch>。fetch しない）の scripts を取り出して受付の道具を build し、
// 次を当てる。build は scripts の木が同じ先頭どうしで1回にまとめる。
//
//   - promotion-egress read: その先頭の木を基準の木、MERGE_SHA の木を候補の木として、受付と同じ取り出しと読み取りで読む
//   - promotion-order contract と promotion-lock contract: 受付が GitHub で探す名前と出力の鍵が、MERGE_SHA の木の workflow に在る
//   - repo-settings contract: 出所の検査（決定31）が探す線の検証の job が MERGE_SHA の木の workflow に在り、その workflow の
//     on: に探す起動のイベントが在る（branches などの絞り込みは照らさない）
//   - その env の deploy-gate の workflow で、base の commit を checkout する job の後の step が呼ぶ make の入口が、その先頭の
//     Makefile に宣言されている
//
// 受付の読み取りと名前の一覧は先頭のコードが出し、このコードはそれを MERGE_SHA の木と照らすだけである。
//
// 出す行は、対象ごとの `promotion-compat: <branch> <env> <先頭> <scripts の木> <ok|fail>` と、fail の理由の行、最後の
// `promotion-compat: targets <対象の数> read <結果の数> builds <build の数> failed <fail の数>`。終了コードは、すべて ok のときが 0、読み切った
// うえで fail が在るときが 1、入力の誤りか読み切れないときが 2。
package main

import (
	"fmt"
	"io"
	"log"
	"os"
	"regexp"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

var (
	errUsage  = xerrors.New("入力が誤っています")
	errCompat = xerrors.New("デプロイブランチの先頭の受付が、merge の木を読めません")
	fullSHA   = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

func main() {
	log.SetFlags(0)
	os.Exit(run(os.Args[1:], os.Getenv, realDeps(), ".", os.Stdout))
}

func run(args []string, getenv func(string) string, d deps, dir string, out io.Writer) int {
	err := dispatch(args, getenv, d, dir, out)
	switch {
	case err == nil:
		return 0
	case xerrors.Is(err, errCompat):
		fmt.Fprintf(out, "❌ promotion-compat: %v\n", err)
		return 1
	default:
		fmt.Fprintf(out, "❌ promotion-compat: %v\n", err)
		return 2
	}
}

func dispatch(args []string, getenv func(string) string, d deps, dir string, out io.Writer) error {
	if len(args) != 1 || args[0] != "check" {
		return xerrors.Wrapf(errUsage, "subcommand は check だけを取ります: %v", args)
	}
	base, merge := getenv("BASE_SHA"), getenv("MERGE_SHA")
	if !fullSHA.MatchString(base) || !fullSHA.MatchString(merge) {
		return xerrors.Wrapf(errUsage, "BASE_SHA=%q・MERGE_SHA=%q は完全な SHA ではありません", base, merge)
	}
	tmp := getenv("RUNNER_TEMP")
	if tmp == "" {
		tmp = os.TempDir()
	}
	text, err := check(d, dir, tmp, base, merge)
	fmt.Fprint(out, text)
	return xerrors.Join(err, appendFile(getenv("GITHUB_STEP_SUMMARY"), text))
}

// appendFile は、path（空なら何もしない）へ text を足します。
func appendFile(path, text string) error {
	if path == "" {
		return nil
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // 呼び手が渡す step summary のパス
	if err != nil {
		return xerrors.Wrapf(errUsage, "%s: %v", path, err)
	}
	if _, err := f.WriteString(text); err != nil {
		_ = f.Close()
		return xerrors.Wrapf(errUsage, "%s: %v", path, err)
	}
	return xerrors.Wrap(f.Close(), path)
}
