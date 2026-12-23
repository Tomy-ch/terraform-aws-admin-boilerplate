// ai-quiet は、`make ai-<target>`（.makefiles/agents/quiet.mk）の中身です。<target> を子の make で走らせ、標準出力と
// 標準エラーをまとめて tmp/ai-logs/<target>.txt へ書きます。
//
//	ai-quiet -prefix <接頭辞> -target <target> -exclude "<make の filter のパターン> ..."
//
// 成功のときは何も出さずに 0 で終わります。子の make が落ちたら、ログの場所と子の終了コードを1行出し、同じ終了コードで
// 終わります。子を起動する前に止めるもの —— 使い方の誤り、静かに走らせられない名前、対象外の名前、同じ target の実行中、
// ログを開けない —— は、理由を1行出して終了コード 2 です。子の make は環境の MAKE で起動し、呼び手の make の
// MAKEFLAGS をそのまま受け継ぎます（コマンドラインの変数と jobserver）。MAKEFLAGS が dry-run（-n）を持つときは、
// ログへ回さずに子をそのまま走らせます —— 前回のログを、実行していない計画の文で上書きしないため。
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/makefilter"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// logDir は、ログの置き場。リポジトリ直下からの相対で、gitignore された tmp/ の下にある。
const logDir = "tmp/ai-logs"

var (
	errUsage    = xerrors.New("使い方: ai-quiet -prefix <接頭辞> -target <target> -exclude \"<パターン> ...\"")
	errName     = xerrors.New("静かに走らせられる target の名前ではありません")
	errExcluded = xerrors.New("出力そのものを読む target なので、接頭辞を付けずに呼んでください")
	errNoMake   = xerrors.New("環境の MAKE が空です（make のレシピから起動してください）")
)

// targetRe は、静かに走らせてよい名前。先頭は英数字で、`/`・`=`・空白・`%` と shell の記号を含まない。接頭辞を
// 重ねた名前は別に拒む。prefixRe は接頭辞の形（scripts/codex-rules が読む形と同じ）。
var (
	targetRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)
	prefixRe = regexp.MustCompile(`^[a-z][a-z0-9]*-$`)
)

type env struct {
	make      string
	makeflags string
}

type deps struct {
	runMake func(path string, args []string, out io.Writer) (int, error)
	lock    func(path string) (func(), error)
}

func main() {
	os.Exit(run(os.Args[1:], env{make: os.Getenv("MAKE"), makeflags: os.Getenv("MAKEFLAGS")}, ".", os.Stdout, os.Stderr,
		deps{runMake: runMake, lock: lockFile}))
}

// run は、root（リポジトリ直下）を基準に target を走らせ、終了コードを返します。dry-run のときは子の出力を stdout へ
// そのまま流します。
func run(args []string, e env, root string, stdout, stderr io.Writer, d deps) int {
	prefix, name := "", ""
	fail := func(err error) int {
		fmt.Fprintf(stderr, "make %s%s: %v\n", prefix, name, err)

		return 2
	}

	fset := flag.NewFlagSet("ai-quiet", flag.ContinueOnError)
	fset.SetOutput(io.Discard)
	pfx := fset.String("prefix", "", "入口の接頭辞（.makefiles/agents/quiet.mk の AI_QUIET_PREFIX）")
	target := fset.String("target", "", "子の make で走らせる target")
	exclude := fset.String("exclude", "", "対象外の名前（make の filter のパターン、空白区切り）")
	if err := fset.Parse(args); err != nil || fset.NArg() > 0 || !prefixRe.MatchString(*pfx) {
		return fail(errUsage)
	}
	prefix = *pfx
	if err := checkTarget(*target, prefix); err != nil {
		return fail(xerrors.Wrapf(err, "%q", *target))
	}
	name = *target
	if makefilter.Any(strings.Fields(*exclude), *target) {
		return fail(errExcluded)
	}
	if e.make == "" {
		return fail(errNoMake)
	}

	childArgs := []string{"--no-print-directory", "--", *target}
	if dryRun(e.makeflags) {
		code, err := d.runMake(e.make, childArgs, stdout)
		if err != nil {
			return fail(err)
		}

		return code
	}

	dir := filepath.Join(root, logDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fail(xerrors.Wrapf(err, "ログの置き場 %s を作れません", logDir))
	}
	unlock, err := d.lock(filepath.Join(dir, *target+".lock"))
	if err != nil {
		return fail(err)
	}
	defer unlock()

	logPath := filepath.Join(logDir, *target+".txt")
	f, err := os.OpenFile(filepath.Join(root, logPath), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600) //nolint:gosec // G304: logPath は checkTarget を通った名前から組んだ tmp/ai-logs の下
	if err != nil {
		return fail(xerrors.Wrapf(err, "ログ %s を開けません", logPath))
	}
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()

		return fail(xerrors.Wrapf(err, "ログ %s の権限を直せません", logPath))
	}
	code, runErr := d.runMake(e.make, childArgs, f)
	if err := f.Close(); err != nil && runErr == nil {
		return fail(xerrors.Wrapf(err, "ログ %s を書き終えられません", logPath))
	}
	if runErr != nil {
		return fail(runErr)
	}
	if code != 0 {
		fmt.Fprintf(stderr, "make %s が exit %d で失敗しました。ログ: %s\n", *target, code, logPath)
	}

	return code
}

// checkTarget は、name が子の make へ渡してよい1つの target の名前かを確かめます。
func checkTarget(name, prefix string) error {
	if !targetRe.MatchString(name) || strings.HasPrefix(name, prefix) {
		return errName
	}

	return nil
}

// dryRun は、MAKEFLAGS の値が dry-run（-n・--just-print・--dry-run・--recon）を持つかを返します。GNU make は引数を
// 取らない1文字の flag を、`-` を付けずに1語目へまとめて置く。`--` の後ろはコマンドラインの変数なので見ない。
func dryRun(makeflags string) bool {
	for i, f := range strings.Fields(makeflags) {
		switch {
		case f == "--":
			return false
		case f == "--just-print" || f == "--dry-run" || f == "--recon":
			return true
		case strings.HasPrefix(f, "--"), strings.Contains(f, "="):
			continue
		case strings.HasPrefix(f, "-"):
			if strings.ContainsRune(shortFlags(f[1:]), 'n') {
				return true
			}
		case i == 0:
			if strings.ContainsRune(shortFlags(f), 'n') {
				return true
			}
		}
	}

	return false
}

// shortFlags は、1文字の flag の並びから、引数を取る flag（-I・-j など）の後ろの引数を除いた部分を返します。
func shortFlags(s string) string {
	if k := strings.IndexAny(s, "CEfIjlOoW"); k >= 0 {
		return s[:k]
	}

	return s
}
