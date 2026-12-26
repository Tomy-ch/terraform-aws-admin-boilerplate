// push-hook-lint は、手元の git hook の設定（.lefthook.yaml）が、push の前に要る検査を1つも飛ばさない形であることを検査します
// （ADR-0501 決定26、ADR-0302 決定7）。
//
// 解いている問題:
//
// **lefthook は、起動しなかった項目を成功として報告する。** pre-push の項目は、run がファイルの一覧を使わないと、push する
// ファイルが0件のとき飛ばされる。一覧は upstream との両端の差分のうち在るファイルだけなので、秘密を足す commit と消す commit を
// 一緒に push したときや、ファイルの削除だけの push では0件になり、秘密の走査が走らないまま push が通る。必ず在るファイルを
// files で渡して run で使えば数えられない（anchor）。この形は1文字の編集で崩れ、崩れても何も落ちない。
//
// 見るもの:
//
//   - pre-push の commands が entries と過不足なく一致すること。
//   - 各項目の files と run が anchor の形で、鍵が決まったものだけであること。glob・skip などの絞り込みはここで落ちる。
//   - hook の段の鍵が commands と parallel だけであること。段の files・skip・exclude_tags は全項目に効く。
//   - 設定の最上位の鍵が hookNames だけであること。extends・remotes は、ここで読まない設定を足す。pre-commit は、置く検査を
//     push の後では遅いものに限る決定に反する。
//   - lefthook が読むほかの設定（lefthook.yml・lefthook-local.yml・.config/ の下など）が無いこと。在れば、この設定の代わりに
//     使われるか、この設定へ重ねられる。
//
// 違反は終了コード 1、設定を読めないか解釈できなければ 2 です。
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"gopkg.in/yaml.v3"

	"scripts/lib/xerrors"
)

const (
	defaultConfig = ".lefthook.yaml"
	pushHook      = "pre-push"

	// anchorFiles は、files に書く命令です。必ず在る1ファイルを一覧として返します。
	anchorFiles = "echo .lefthook.yaml"
	// anchorSuffix は、run の末尾に書く一覧の置き場です。sh のコメントなので make には渡りません。
	anchorSuffix = " # {files}"
)

// hookNames は、設定の最上位に置いてよい hook です。
var hookNames = []string{"commit-msg", "post-commit", pushHook}

// entries は、pre-push に要る項目の名前です。項目は同じ名前の make の target を呼びます。値は、git が渡す ref の一覧を stdin で
// 読む項目であることです。
var entries = map[string]bool{
	"push-refs":               true,
	"commitlint-push":         false,
	"secret-scan":             false,
	"trufflehog-scan":         false,
	"secret-suppression-lint": false,
	"pin-actions-check":       false,
	"egress-check":            false,
	"oidc-job-lint":           false,
	"contents-write-lint":     false,
	"pr-comment-secret-lint":  false,
	"runner-token-lint":       false,
	"tf-job-lint":             false,
	"actions-mise-pin-lint":   false,
}

// configName は、lefthook が設定として読むファイルの名前です。
var configName = regexp.MustCompile(`^\.?lefthook(-local)?\.(ya?ml|jsonc?|toml)$`)

var (
	errUsage      = xerrors.New("引数が正しくありません")
	errUnreadable = xerrors.New("hook の設定を読み取れません")
	errFindings   = xerrors.New("push の前の検査が飛ばされうる形です")
)

func main() {
	log.SetFlags(0)
	if err := run(os.Args[1:], os.Stdout); err != nil {
		log.Printf("❌ push-hook-lint: %v", err)
		os.Exit(exitCode(err))
	}
}

func exitCode(err error) int {
	if xerrors.Is(err, errFindings) {
		return 1
	}

	return 2
}

func run(args []string, out io.Writer) error {
	fset := flag.NewFlagSet("push-hook-lint", flag.ContinueOnError)
	fset.SetOutput(out)
	config := fset.String("config", defaultConfig, "検査する lefthook の設定のパス")
	if err := fset.Parse(args); err != nil {
		return xerrors.Wrapf(errUsage, "%v", err)
	}
	if fset.NArg() > 0 {
		return xerrors.Wrap(errUsage, "位置引数を取りません")
	}
	others, err := otherConfigs(*config)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(filepath.Clean(*config))
	if err != nil {
		return xerrors.Wrapf(errUnreadable, "%v", err)
	}
	cfg, err := decode(data)
	if err != nil {
		return xerrors.Wrapf(errUnreadable, "%s: %v", *config, err)
	}
	if findings := slices.Concat(others, judge(cfg)); len(findings) > 0 {
		for _, f := range findings {
			fmt.Fprintf(out, "%s: %s\n", *config, f)
		}

		return xerrors.Wrapf(errFindings, "%d 件", len(findings))
	}
	fmt.Fprintf(out, "✅ push-hook-lint: %s の %d 件は、push の差分によらず毎回起動します\n", pushHook, len(entries))

	return nil
}

// decode は、設定を1つの YAML の文書として読みます。空の設定は nil です。lefthook は最初の文書だけを読むので、2つ目以降が在れば
// 落とします。
func decode(data []byte) (map[string]any, error) {
	d := yaml.NewDecoder(bytes.NewReader(data))
	var cfg map[string]any
	if err := d.Decode(&cfg); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if err := d.Decode(new(any)); !errors.Is(err, io.EOF) {
		return nil, xerrors.Newf("YAML の文書が1つではありません: %v", err)
	}

	return cfg, nil
}

// otherConfigs は、config と同じディレクトリとその .config に在る、lefthook が読むほかの設定を違反として返します。
func otherConfigs(config string) ([]string, error) {
	dir := filepath.Dir(config)
	var out []string
	for _, d := range []string{dir, filepath.Join(dir, ".config")} {
		es, err := os.ReadDir(d)
		if d != dir && (errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)) {
			continue
		}
		if err != nil {
			return nil, xerrors.Wrapf(errUnreadable, "%v", err)
		}
		for _, e := range es {
			if p := filepath.Join(d, e.Name()); configName.MatchString(e.Name()) && p != filepath.Clean(config) {
				out = append(out, p+" が在ります。lefthook が読むので、ここで見た設定のとおりに起動するとは限りません")
			}
		}
	}

	return out, nil
}

// judge は、設定 cfg の違反を、項目の名前の順に返します。
func judge(cfg map[string]any) []string {
	var out []string
	for _, k := range slices.Sorted(maps.Keys(cfg)) {
		if !slices.Contains(hookNames, k) {
			out = append(out, fmt.Sprintf("最上位の %s は置けません（置けるのは %s）", k, strings.Join(hookNames, "・")))
		}
	}
	hook, ok := cfg[pushHook].(map[string]any)
	if !ok {
		return append(out, pushHook+" がありません")
	}
	for _, k := range slices.Sorted(maps.Keys(hook)) {
		if k != "commands" && k != "parallel" {
			out = append(out, fmt.Sprintf("%s の %s は、全項目の起動を変えうるので置けません", pushHook, k))
		}
	}
	commands, ok := hook["commands"].(map[string]any)
	if !ok {
		return append(out, pushHook+" に commands がありません")
	}
	for _, name := range slices.Sorted(maps.Keys(entries)) {
		if _, ok := commands[name]; !ok {
			out = append(out, fmt.Sprintf("%s に %s がありません", pushHook, name))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(commands)) {
		out = append(out, judgeCommand(name, commands[name])...)
	}

	return out
}

func judgeCommand(name string, body any) []string {
	stdin, known := entries[name]
	if !known {
		return []string{fmt.Sprintf("%s の %s は、push の前に要る検査の一覧にありません", pushHook, name)}
	}
	want := map[string]any{"files": anchorFiles, "run": "make " + name + anchorSuffix}
	if stdin {
		want["use_stdin"] = true
	}
	got, ok := body.(map[string]any)
	if !ok {
		return []string{fmt.Sprintf("%s の %s の中身がありません", pushHook, name)}
	}
	var out []string
	for _, k := range slices.Sorted(maps.Keys(want)) {
		if got[k] != want[k] {
			out = append(out, fmt.Sprintf("%s の %s の %s が %v ではありません", pushHook, name, k, want[k]))
		}
	}
	for _, k := range slices.Sorted(maps.Keys(got)) {
		if _, ok := want[k]; !ok {
			out = append(out, fmt.Sprintf("%s の %s の %s は、起動を変えうるので置けません", pushHook, name, k))
		}
	}

	return out
}
