package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/gitenv"
	"terraform-aws-boilerplate/scripts/lib/misetoml"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// agentTools は、エージェントが作業の中で直接呼ぶ道具（ADR-0501 決定33 の但し書き）。鍵は mise.toml の [tools] の鍵、
// 値はコマンドの名前。
var agentTools = map[string]string{
	"aqua:rtk-ai/rtk": "rtk",
}

// agentScanRoots は、エージェント専用の道具を呼んではならない経路（build・test・CI と必須の検査、ローカルの hook）。
// agentScanSelf は、その中で表そのものを持つファイル。Markdown は文書なので照らさない。
var (
	agentScanRoots = []string{"Makefile", ".makefiles", ".github", "docker", "docker-compose.yaml", ".lefthook.yaml", "scripts"}
	agentScanSelf  = map[string]bool{
		"scripts/versions/agenttools.go":      true,
		"scripts/versions/agenttools_test.go": true,
	}
)

var (
	errNoAgentTool     = xerrors.New("エージェント専用の道具の表が空です")
	errAgentToolOrphan = xerrors.New("エージェント専用の道具が mise.toml に宣言されていません")
	errAgentScanEmpty  = xerrors.New("エージェント専用の道具を探す経路に、追跡されたファイルが1つもありません")
	errAgentScanBinary = xerrors.New("エージェント専用の道具を探す経路に、文字でないファイルがあります")
	errAgentScanLink   = xerrors.New("エージェント専用の道具を探す経路に、追跡された symlink があります")
	errAgentToolUsed   = xerrors.New("build・test・CI の経路がエージェント専用の道具を呼んでいます")
)

// lister は、root の下で git が追跡するファイルのうち、path の下にあるものを root からの相対パスで返します。
type lister func(root, path string) ([]string, error)

// checkAgentTools は、tools の各道具が mise.toml に宣言され、roots の下の追跡されたどのファイルにも、その鍵と
// コマンドの名前が現れないことを確かめます。照らしたファイルの数を返す。追跡されたファイルが1つも無い経路があれば
// 誤り —— 探す範囲が黙って縮む。
func checkAgentTools(root string, entries []misetoml.Entry, tools map[string]string, roots []string, ls lister) (int, error) {
	if len(tools) == 0 {
		return 0, errNoAgentTool
	}
	keys := make([]string, 0, len(tools))
	for k := range tools {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	patterns := make([]*regexp.Regexp, 0, 2*len(keys))
	for _, k := range keys {
		if _, ok := misetoml.Lookup(entries, k); !ok {
			return 0, xerrors.Wrapf(errAgentToolOrphan, "%s", k)
		}
		patterns = append(patterns, regexp.MustCompile(regexp.QuoteMeta(k)), commandPattern(tools[k]))
	}

	if len(roots) == 0 {
		return 0, xerrors.Wrapf(errAgentScanEmpty, "探す経路の宣言が空です")
	}
	var files []string
	for _, r := range roots {
		got, err := ls(root, r)
		if err != nil {
			return 0, err
		}
		if len(got) == 0 {
			return 0, xerrors.Wrapf(errAgentScanEmpty, "%s", r)
		}
		files = append(files, got...)
	}

	var hits []string
	scanned := 0
	for _, rel := range files {
		if agentScanSelf[rel] || strings.HasSuffix(rel, ".md") {
			continue
		}
		p := filepath.Join(root, rel)
		if info, err := os.Lstat(p); err == nil && info.Mode()&os.ModeSymlink != 0 {
			return 0, xerrors.Wrapf(errAgentScanLink, "%s", rel) // 指す先は木の外でありうるので読まない
		}
		found, err := grepFile(p, patterns)
		if err != nil {
			return 0, err
		}
		scanned++
		for _, line := range found {
			hits = append(hits, fmt.Sprintf("%s:%d", rel, line))
		}
	}
	if len(hits) > 0 {
		return 0, xerrors.Wrapf(errAgentToolUsed, "%s", strings.Join(hits, ", "))
	}
	if scanned == 0 {
		return 0, xerrors.Wrapf(errAgentScanEmpty, "除外の後に照らすファイルが残りません")
	}

	return scanned, nil
}

// commandPattern は、name をコマンドとして呼ぶ字句に当たる式を返します。前は行頭・語でない文字・tab で始まる行
// （make のレシピ）の接頭辞（`-`・`@`・`+`）で、後ろは行末か語でない文字。`x-rtk-y`・`-rtk`（引数）・`foo.rtk`・
// `rtk.json` は名前の一部とみなす。
func commandPattern(name string) *regexp.Regexp {
	return regexp.MustCompile(`(^\t[-@+ \t]*|^|[^A-Za-z0-9_.-])` + regexp.QuoteMeta(name) + `($|[^A-Za-z0-9_.-])`)
}

// grepFile は、path の行のうち patterns のどれかに当たる行の番号を返します。NUL を含むファイルは文字として照らせない
// ので errAgentScanBinary。
func grepFile(path string, patterns []*regexp.Regexp) ([]int, error) {
	b, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return nil, xerrors.Wrapf(err, "%s", path)
	}
	if bytes.IndexByte(b, 0) >= 0 {
		return nil, xerrors.Wrapf(errAgentScanBinary, "%s", path)
	}
	var lines []int
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 0, 64*1024), len(b)+1)
	for n := 1; sc.Scan(); n++ {
		for _, re := range patterns {
			if re.Match(sc.Bytes()) {
				lines = append(lines, n)

				break
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, xerrors.Wrapf(err, "%s", path)
	}

	return lines, nil
}

// gitLsFiles は、root の下で git が追跡するファイルのうち path の下にあるものを返します。手元で入れた依存や組んだ
// バイナリのような追跡されないファイルは返さない。
func gitLsFiles(root, path string) ([]string, error) {
	cmd := exec.CommandContext(context.Background(), "git", "-c", "core.hooksPath=/dev/null", "-c", "core.quotepath=false", //nolint:gosec // G204: path は agentScanRoots の固定の経路
		"ls-files", "-z", "--", path)
	cmd.Dir = root
	env, err := gitenv.Env(os.Environ())
	if err != nil {
		return nil, err
	}
	cmd.Env = env // hook が渡す GIT_DIR・GIT_INDEX_FILE を継ぐと、root でない index を読む
	out, err := cmd.Output()
	if err != nil {
		return nil, xerrors.Wrapf(err, "git ls-files -- %s", path)
	}
	var files []string
	for _, f := range strings.Split(string(out), "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}

	return files, nil
}

// runAgentCheck は、root の mise.toml を読み、エージェント専用の道具の検査を走らせて結果を out へ出します。
func runAgentCheck(root string, out io.Writer, tools map[string]string, roots []string, ls lister) error {
	entries, err := misetoml.ParseFile(filepath.Join(root, miseFile))
	if err != nil {
		return err
	}
	n, err := checkAgentTools(root, entries, tools, roots, ls)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "✅ versions: エージェント専用の道具 %d 件を、%s の下の追跡されたファイル %d 件（Markdown と表そのものを除く）のどれも呼んでいません\n",
		len(tools), strings.Join(roots, "・"), n)

	return nil
}
