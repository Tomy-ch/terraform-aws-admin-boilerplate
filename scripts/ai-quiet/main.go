// ai-quiet は、`make ai-<target>`（.makefiles/agents/quiet.mk）の中身です。<target> を子の make で走らせ、標準出力と
// 標準エラーをまとめて tmp/ai-logs/<target>.txt へ書きます。
//
//	ai-quiet -prefix <接頭辞> -log-dir <ログの置き場> -target <target> -exclude "<make の filter のパターン> ..."
//
// 成功のときは何も出さずに 0 で終わります。子の make が落ちたら、ログの場所と子の終了コードを1行出し、同じ終了コードで
// 終わります。子を起動する前に止めるもの —— 使い方の誤り、静かに走らせられない名前、対象外の名前、同じ target の実行中、
// ログを開けない —— は、理由を1行出して終了コード 2 です。子の make は環境の MAKE で起動し、呼び手の make の
// MAKEFLAGS をそのまま受け継ぎます（コマンドラインの変数と jobserver）。MAKEFLAGS がレシピを実行しないモード
// （-n・-q・-t）を持つときは、ログへ回さずに子をそのまま走らせます —— 前回のログを、実行していない子の出力で上書き
// しないため。
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"terraform-aws-boilerplate/scripts/lib/makefilter"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// lockDir は target ごとのロックの置き場。ログの置き場（-log-dir）と分けるのは、走っている間に clean-ai-logs が
// ログの置き場を消しても、ロックが残るようにするため。logRoot は -log-dir が置かれてよい先。
const (
	lockDir = "tmp/ai-locks"
	logRoot = "tmp/"
)

var (
	errUsage    = xerrors.New("使い方: ai-quiet -prefix <接頭辞> -log-dir <ログの置き場> -target <target> -exclude \"<パターン> ...\"")
	errName     = xerrors.New("静かに走らせられる target の名前ではありません")
	errExcluded = xerrors.New("出力そのものを読む target なので、接頭辞を付けずに呼んでください")
	errNoMake   = xerrors.New("環境の MAKE が空です（make のレシピから起動してください）")
	errLog      = xerrors.New("ログを用意できません")
	// errChild は、子の make が 0 以外で終わったこと。終了コードは childError が運ぶ。
	errChild = xerrors.New("子の make が失敗しました")
)

// targetRe は、静かに走らせてよい名前。先頭は英数字で、`/`・`=`・空白・`%` と shell の記号を含まない。接頭辞を
// 重ねた名前は別に拒む。prefixRe は接頭辞の形（scripts/agent-rules が読む形と同じ）。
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

// childError は、子の make の終了コード。
type childError struct{ code int }

func (e *childError) Error() string {
	return fmt.Sprintf("子の make が exit %d で失敗しました", e.code)
}

func (e *childError) Unwrap() error { return errChild }

func main() {
	err := run(os.Args[1:], env{make: os.Getenv("MAKE"), makeflags: os.Getenv("MAKEFLAGS")}, ".", os.Stdout, os.Stderr,
		deps{runMake: runMake, lock: lockFile})
	os.Exit(exitCode(err))
}

// exitCode は、run の結果を終了コードにします。子を起動する前に止めたものは 2 です。
func exitCode(err error) int {
	var child *childError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &child):
		return child.code
	default:
		return 2
	}
}

// run は、root（リポジトリ直下）を基準に target を走らせます。
func run(args []string, e env, root string, stdout, stderr io.Writer, d deps) error {
	prefix, name := "", ""
	fail := func(err error) error {
		fmt.Fprintf(stderr, "make %s%s: %v\n", prefix, name, err)

		return err
	}

	fset := flag.NewFlagSet("ai-quiet", flag.ContinueOnError)
	fset.SetOutput(io.Discard)
	pfx := fset.String("prefix", "", "入口の接頭辞（.makefiles/agents/quiet.mk の AI_QUIET_PREFIX）")
	logFlag := fset.String("log-dir", "", "ログの置き場（tmp/ の下の相対パス）")
	target := fset.String("target", "", "子の make で走らせる target")
	exclude := fset.String("exclude", "", "対象外の名前（make の filter のパターン、空白区切り）")
	if err := fset.Parse(args); err != nil || fset.NArg() > 0 || !prefixRe.MatchString(*pfx) {
		return fail(errUsage)
	}
	prefix = *pfx
	logDir := filepath.Clean(*logFlag)
	if !strings.HasPrefix(logDir+"/", logRoot) || logDir+"/" == logRoot {
		return fail(xerrors.Wrapf(errUsage, "-log-dir は %s の下の相対パスです: %q", logRoot, *logFlag))
	}
	if err := checkTarget(*target, prefix); err != nil {
		return fail(xerrors.Wrapf(err, "%q", *target))
	}
	name = *target
	patterns := strings.Fields(*exclude)
	if len(patterns) == 0 {
		// 宣言には必ず対象外が在る。空は渡し方の誤りで、通すと値を読む target まで静かに走らせる。
		return fail(xerrors.Wrapf(errUsage, "-exclude が空です"))
	}
	if makefilter.Any(patterns, *target) {
		return fail(errExcluded)
	}
	if e.make == "" {
		return fail(errNoMake)
	}

	childArgs := []string{"--no-print-directory", "--", *target}
	if noExec(e.makeflags) {
		code, err := d.runMake(e.make, childArgs, stdout)
		if err != nil {
			return fail(err)
		}
		if code != 0 {
			return &childError{code: code}
		}

		return nil
	}

	for _, dir := range []string{logDir, lockDir} {
		if err := realDir(root, dir); err != nil {
			return fail(err)
		}
	}
	unlock, err := d.lock(filepath.Join(root, lockDir, *target+".lock"))
	if err != nil {
		return fail(err)
	}
	defer unlock()

	logPath := filepath.Join(logDir, *target+".txt")
	f, err := os.OpenFile(filepath.Join(root, logPath), os.O_WRONLY|os.O_CREATE|os.O_TRUNC|syscall.O_NOFOLLOW, 0o600) //nolint:gosec // G304: logPath は -log-dir（tmp/ の下に限る）と checkTarget を通った名前から組む
	if err != nil {
		return fail(xerrors.Wrapf(errLog, "ログ %s を開けません: %v", logPath, err))
	}
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()

		return fail(xerrors.Wrapf(errLog, "ログ %s の権限を直せません: %v", logPath, err))
	}
	code, runErr := d.runMake(e.make, childArgs, f)
	if err := f.Close(); err != nil && runErr == nil {
		return fail(xerrors.Wrapf(errLog, "ログ %s を書き終えられません: %v", logPath, err))
	}
	if runErr != nil {
		return fail(runErr)
	}
	if code != 0 {
		fmt.Fprintf(stderr, "make %s が exit %d で失敗しました。ログ: %s\n", *target, code, logPath)

		return &childError{code: code}
	}

	return nil
}

// realDir は、root の下の相対パス rel を1段ずつ、無ければ作り、在れば symlink でないディレクトリかを確かめます。
// MkdirAll は途中の symlink を辿って指す先に作る。ログとロックを O_NOFOLLOW で開いても、途中の段が symlink なら指す先に
// 書いてしまう。
func realDir(root, rel string) error {
	cur := root
	for _, part := range strings.Split(filepath.Clean(rel), string(filepath.Separator)) {
		cur = filepath.Join(cur, part)
		if err := os.Mkdir(cur, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return xerrors.Wrapf(errLog, "%s を作れません: %v", cur, err)
		}
		info, err := os.Lstat(cur)
		if err != nil {
			return xerrors.Wrapf(errLog, "%s を確かめられません: %v", cur, err)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return xerrors.Wrapf(errLog, "%s が symlink でないディレクトリではありません", cur)
		}
	}

	return nil
}

// checkTarget は、name が子の make へ渡してよい1つの target の名前かを確かめます。
func checkTarget(name, prefix string) error {
	if !targetRe.MatchString(name) || strings.HasPrefix(name, prefix) {
		return errName
	}

	return nil
}

// noExecShort と noExecLong は、レシピを実行しない make のモード（dry-run・question・touch）の flag。
var (
	noExecShort = "nqt"
	noExecLong  = []string{"--just-print", "--dry-run", "--recon", "--question", "--touch"}
)

// noExec は、MAKEFLAGS の値がレシピを実行しないモードを持つかを返します。GNU make は引数を取らない1文字の flag を、
// `-` を付けずに1語目へまとめて置く。コマンドラインの変数は `--` の後ろか（4.x）、`--` 無しで末尾に（3.81）置かれる
// ので、`--` か `=` を含む語から後ろは見ない —— 変数の値の中の `-n` を flag と読まないため。
func noExec(makeflags string) bool {
	for i, f := range strings.Fields(makeflags) {
		switch {
		case f == "--", strings.Contains(f, "="):
			return false
		case strings.HasPrefix(f, "--"):
			for _, l := range noExecLong {
				if f == l {
					return true
				}
			}
		case strings.HasPrefix(f, "-"):
			if strings.ContainsAny(shortFlags(f[1:]), noExecShort) {
				return true
			}
		case i == 0:
			if strings.ContainsAny(shortFlags(f), noExecShort) {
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
