// plan-ref-lint は、リポジトリに残るファイルが、v1.0.0 までの計画文書のディレクトリを参照しないことを検査します。
//
// 計画文書のディレクトリは v1.0.0 で削除します（#141）。残るファイルがそこを名指していれば、削除した日に参照が
// 宙に浮きます。
//
// -root はリポジトリの最上位でなければなりません。サブディレクトリを渡すと、2つの経路がどちらもその下だけを見て
// 一致してしまうためです。
//
// 対象は git の追跡ファイルのうち、計画文書のディレクトリの下に無く、`.github/release/` の直下のリリースノート
// （`v` で始まり `.md` で終わるファイル）でもないものです。その中で
// ディレクトリの名前（このソースでは連結で組み立てます。書けばこのソース自身が違反になります）を含む行を、
// ファイルと行の位置で報告します。作業ツリーから消えた追跡ファイル（ErrNotExist）だけを外し、外した後に読んだ
// ファイルが0件なら落ちます。
//
// 見つけた位置の集合を、`git grep` の別の経路で得た集合と突き合わせ、食い違えば片側にだけ在る位置を名指して
// 落ちます（ADR-0702 決定15）。違反は終了コード 1、使い方の誤り・読めない入力・0件・食い違いは 2 です。
package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"scripts/lib/gitenv"
	"scripts/lib/lintreport"
	"scripts/lib/xerrors"
)

const toolName = "plan-ref-lint"

// planDir は、計画文書のディレクトリの名前です。
const planDir = "v1.0" + "-plan"

// 計画文書を名指してよいもの。計画文書そのものと、過去の版のリリースノートと、doc-pair の宣言です。releaseNotes は
// git の glob の pathspec で、`*` は `/` を跨ぎません。isExcluded が同じ形を持ちます。
//
// docPairDecl は、計画文書を対の検査から免除する宣言で、#2376 で計画文書と一緒に外します（所有者の承認、2026-12-25）。
const (
	planDocsDir   = "docs/" + planDir + "/"
	docPairDecl   = ".agents/doc-pair/doc-pair.toml"
	releaseDir    = ".github/release/"
	releaseNotes  = releaseDir + "v*.md"
	releasePrefix = "v"
	releaseSuffix = ".md"
)

var (
	errUsage         = xerrors.New("引数が正しくありません")
	errNotTopLevel   = xerrors.New("-root がリポジトリの最上位ではありません")
	errUnreadable    = xerrors.New("検査対象を読み取れません")
	errNoTargets     = xerrors.New("検査対象のファイルが0件です")
	errCountMismatch = xerrors.New("2つの経路で得た位置が一致しません")
	errViolations    = xerrors.New("違反がある")
)

func main() {
	log.SetFlags(0)
	src := sources{
		toplevel: func(dir string) (string, error) { return gitTopLevel(dir, gitEnv) },
		tracked:  func(dir string) ([]string, error) { return gitFiles(dir, gitEnv) },
		grep:     func(dir string) ([]string, error) { return gitGrep(dir, gitEnv) },
	}
	os.Exit(runMain(os.Args[1:], os.Stdout, src))
}

// runMain は run を呼び、エラーを標準のロガーへ出して、プロセスの終了コードを返します。
func runMain(args []string, out io.Writer, src sources) int {
	err := run(args, out, src)
	if err != nil {
		log.Printf("❌ %s: %v", toolName, err)
	}
	return exitCode(err)
}

func gitEnv() ([]string, error) { return gitenv.Env(os.Environ()) }

func exitCode(err error) int {
	switch {
	case err == nil:
		return 0
	case xerrors.Is(err, errViolations):
		return 1
	default:
		return 2
	}
}

// sources は、dir のリポジトリから情報を得ます。toplevel は作業ツリーの最上位の絶対パスを、tracked は追跡ファイルを、
// grep は計画文書の名前を含む行の位置（`<パス>:<行>`）を、後の2つは dir からの相対パスで返します。テストは
// 差し替えます。
type sources struct {
	toplevel func(dir string) (string, error)
	tracked  func(dir string) ([]string, error)
	grep     func(dir string) ([]string, error)
}

func run(args []string, out io.Writer, src sources) error {
	fset := flag.NewFlagSet(toolName, flag.ContinueOnError)
	fset.SetOutput(out)
	root := fset.String("root", ".", "リポジトリのルート")
	if err := fset.Parse(args); err != nil {
		return xerrors.Wrapf(errUsage, "%v", err)
	}
	if fset.NArg() > 0 {
		return xerrors.Wrapf(errUsage, "余分な引数 %q", fset.Args())
	}

	top, err := resolveTopLevel(*root, src.toplevel)
	if err != nil {
		return err
	}
	tracked, err := src.tracked(top)
	if err != nil {
		return xerrors.Wrapf(errUnreadable, "追跡ファイルの一覧: %v", err)
	}
	var findings []lintreport.Finding
	read := 0
	for _, p := range tracked {
		if isExcluded(p) {
			continue
		}
		raw, err := readTracked(filepath.Join(top, filepath.FromSlash(p)))
		if xerrors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return xerrors.Wrapf(errUnreadable, "%s: %v", p, err)
		}
		read++
		findings = append(findings, scan(p, raw)...)
	}
	if read == 0 {
		return xerrors.Wrapf(errNoTargets, "追跡ファイル %d 件のうち、対象で作業ツリーに在るもの", len(tracked))
	}

	grepped, err := src.grep(top)
	if err != nil {
		return xerrors.Wrapf(errUnreadable, "git grep: %v", err)
	}
	if err := compare(positions(findings), grepped); err != nil {
		return err
	}

	if len(findings) > 0 {
		lintreport.Sort(findings)
		fmt.Fprintf(out, "❌ %s: %d 件の違反\n\n", toolName, len(findings))
		fmt.Fprintln(out, lintreport.Format(findings))
		fmt.Fprintf(out, "\n計画文書は v1.0.0 で削除する（#141）。参照を、残る文書（ADR・README・docs/setup）へ替える。\n")
		return xerrors.Wrapf(errViolations, "%d 件", len(findings))
	}

	fmt.Fprintf(out, "✅ %s: %d ファイルが計画文書を参照しません\n", toolName, read)
	return nil
}

// resolveTopLevel は、toplevel が返す作業ツリーの最上位を返します。root と最上位を、パスの字面ではなく
// os.Stat が指すファイルで照合し、同じでなければ errNotTopLevel を返します。字面を整えてから比べると、
// symlink の後ろの `..` を解く前に消してしまい、最上位でない場所を最上位として通します。
func resolveTopLevel(root string, toplevel func(dir string) (string, error)) (string, error) {
	top, err := toplevel(root)
	if err != nil {
		return "", xerrors.Wrapf(errUnreadable, "作業ツリーの最上位: %v", err)
	}
	topInfo, err := os.Stat(top)
	if err != nil {
		return "", xerrors.Wrapf(errUnreadable, "作業ツリーの最上位 %s: %v", top, err)
	}
	rootInfo, err := os.Stat(root)
	if err != nil {
		return "", xerrors.Wrapf(errUnreadable, "-root %s: %v", root, err)
	}
	if !os.SameFile(rootInfo, topInfo) {
		return "", xerrors.Wrapf(errNotTopLevel, "-root %s、最上位 %s", root, top)
	}
	return top, nil
}

func isExcluded(path string) bool {
	if strings.HasPrefix(path, planDocsDir) || path == docPairDecl {
		return true
	}
	name, ok := strings.CutPrefix(path, releaseDir)
	return ok && !strings.Contains(name, "/") && strings.HasPrefix(name, releasePrefix) && strings.HasSuffix(name, releaseSuffix)
}

// readTracked は、通常のファイルだけを読みます。symlink とディレクトリは、git grep と読む中身が一致しないので
// errUnreadable にします。作業ツリーに無ければ fs.ErrNotExist を返します。
func readTracked(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, xerrors.Wrapf(errUnreadable, "通常のファイルではありません（%s）", info.Mode().Type())
	}
	return os.ReadFile(filepath.Clean(path))
}

// scan は、計画文書の名前を含む行を返します。行は git grep と同じく LF だけで区切ります。
func scan(path string, raw []byte) []lintreport.Finding {
	var findings []lintreport.Finding
	for i, line := range bytes.Split(raw, []byte("\n")) {
		if bytes.Contains(line, []byte(planDir)) {
			findings = append(findings, lintreport.Finding{File: path, Line: i + 1, Message: "計画文書のディレクトリを参照しています"})
		}
	}
	return findings
}

func positions(findings []lintreport.Finding) []string {
	out := make([]string, 0, len(findings))
	for _, f := range findings {
		out = append(out, f.File+":"+strconv.Itoa(f.Line))
	}
	return out
}

// compare は、読んで見つけた位置と git grep の位置が一致しなければ、片側にだけ在るものを名指して
// errCountMismatch を返します。
func compare(scanned, grepped []string) error {
	onlyScanned, onlyGrepped := difference(scanned, grepped), difference(grepped, scanned)
	if len(onlyScanned) == 0 && len(onlyGrepped) == 0 {
		return nil
	}
	return xerrors.Wrapf(errCountMismatch, "読んだ経路 %d 件・git grep %d 件。読んだ経路にだけ在る %q、git grep にだけ在る %q",
		len(scanned), len(grepped), onlyScanned, onlyGrepped)
}

// difference は、a に在って b に無いものを昇順で返します。
func difference(a, b []string) []string {
	in := make(map[string]bool, len(b))
	for _, s := range b {
		in[s] = true
	}
	var out []string
	for _, s := range a {
		if !in[s] {
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

// gitFiles は、dir のリポジトリの追跡ファイルを、isolated が返す（外側のリポジトリから切り離した）env の git で
// 列挙します。
func gitFiles(dir string, isolated func() ([]string, error)) ([]string, error) {
	cmd := exec.CommandContext(context.Background(), "git", "-c", "core.quotepath=false", "ls-files", "-z")
	raw, err := gitOutput(cmd, dir, isolated)
	if err != nil {
		return nil, err
	}
	return splitNUL(string(raw)), nil
}

// gitGrep は、dir のリポジトリの作業ツリーの追跡ファイルから、計画文書の名前を含む行の位置を、除くディレクトリを
// pathspec で外して返します。一致が無い（終了コード 1）ときは空を返します。
func gitGrep(dir string, isolated func() ([]string, error)) ([]string, error) {
	cmd := exec.CommandContext(context.Background(), "git", "-c", "core.quotepath=false",
		"grep", "-z", "-n", "-a", "-F", "--no-color", "-e", planDir, "--", ".",
		":(exclude)"+planDocsDir, ":(exclude,glob)"+releaseNotes, ":(exclude,literal)"+docPairDecl)
	raw, err := gitOutput(cmd, dir, isolated)
	return grepPositions(raw, err)
}

// grepPositions は、`git grep -z -n` の標準出力と終了の結果から位置を返します。終了コード 1 で出力が空なら一致なし
// として空を返し、それ以外の失敗はそのまま返します。区切りの欠けた記録は errUnreadable です。
func grepPositions(raw []byte, err error) ([]string, error) {
	var exit *exec.ExitError
	if xerrors.As(err, &exit) && exit.ExitCode() == 1 && len(raw) == 0 {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, rec := range strings.Split(string(raw), "\n") {
		if rec == "" {
			continue
		}
		parts := strings.SplitN(rec, "\x00", 3)
		if len(parts) < 3 {
			return nil, xerrors.Wrapf(errUnreadable, "git grep の出力: %q", rec)
		}
		out = append(out, parts[0]+":"+parts[1])
	}
	return out, nil
}

// gitTopLevel は、dir を含む作業ツリーの最上位の絶対パスを、isolated が返す env の git で返します。
func gitTopLevel(dir string, isolated func() ([]string, error)) (string, error) {
	cmd := exec.CommandContext(context.Background(), "git", "rev-parse", "--show-toplevel")
	raw, err := gitOutput(cmd, dir, isolated)
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(string(raw), "\n"), nil
}

// gitOutput は、cmd を dir で、isolated が返す env で起動し、標準出力を返します。
func gitOutput(cmd *exec.Cmd, dir string, isolated func() ([]string, error)) ([]byte, error) {
	env, err := isolated()
	if err != nil {
		return nil, err
	}
	cmd.Dir, cmd.Env = dir, env
	raw, err := cmd.Output()
	if err != nil {
		return raw, xerrors.Wrapf(err, "%s", strings.Join(cmd.Args, " "))
	}
	return raw, nil
}

func splitNUL(s string) []string {
	var out []string
	for _, p := range strings.Split(s, "\x00") {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
