package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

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

// index の項目の mode。
const (
	modeFile    = "100644"
	modeExec    = "100755"
	modeSymlink = "120000"
	modeGitlink = "160000"
)

// indexTimeout は、1つの経路の index を列挙して読むまでの上限。
const indexTimeout = 60 * time.Second

var (
	errNoAgentTool     = xerrors.New("エージェント専用の道具の表が空です")
	errAgentToolOrphan = xerrors.New("エージェント専用の道具が mise.toml に宣言されていません")
	errAgentScanEmpty  = xerrors.New("エージェント専用の道具を探す経路に、追跡されたファイルが1つもありません")
	errAgentScanBinary = xerrors.New("エージェント専用の道具を探す経路に、文字でないファイルがあります")
	errAgentScanLink   = xerrors.New("エージェント専用の道具を探す経路に、追跡された symlink があります")
	errAgentToolUsed   = xerrors.New("build・test・CI の経路がエージェント専用の道具を呼んでいます")
	errAgentScanIndex  = xerrors.New("エージェント専用の道具を探す経路の index を読めません")
)

// indexFile は、git の index の1件。body は index の blob の中身（gitlink は読まないので nil）。
type indexFile struct {
	path, mode string
	body       []byte
}

// indexReader は、root の index のうち path の下にある項目を、中身ごと返します。列挙と読みを同じ index から取る
// —— 作業ツリーから読むと、消えて index に残るファイル（commit に入りうる）を開けずに落ちるか、黙って見落とす。
type indexReader func(root, path string) ([]indexFile, error)

// checkAgentTools は、tools の各道具が mise.toml に宣言され、roots の下の index のどのファイルにも、その鍵と
// コマンドの名前が現れないことを確かめます。照らしたファイルの数を返す。
func checkAgentTools(entries []misetoml.Entry, tools map[string]string, roots []string, read indexReader, root string) (int, error) {
	patterns, err := agentPatterns(entries, tools)
	if err != nil {
		return 0, err
	}
	files, err := readRoots(root, roots, read)
	if err != nil {
		return 0, err
	}

	return scanAgentFiles(files, patterns)
}

// agentPatterns は、tools の各道具の鍵とコマンドの名前に当たる式を返します。表が空か、表の道具が mise.toml に
// 無ければ誤り。
func agentPatterns(entries []misetoml.Entry, tools map[string]string) ([]*regexp.Regexp, error) {
	if len(tools) == 0 {
		return nil, errNoAgentTool
	}
	keys := make([]string, 0, len(tools))
	for k := range tools {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	patterns := make([]*regexp.Regexp, 0, 2*len(keys))
	for _, k := range keys {
		if _, ok := misetoml.Lookup(entries, k); !ok {
			return nil, xerrors.Wrapf(errAgentToolOrphan, "%s", k)
		}
		patterns = append(patterns, regexp.MustCompile(regexp.QuoteMeta(k)), commandPattern(tools[k]))
	}

	return patterns, nil
}

// readRoots は、roots の各経路の index の項目を返します。経路の宣言が空か、index に項目が1つも無い経路があれば
// 誤り —— 探す範囲が黙って縮む。
func readRoots(root string, roots []string, read indexReader) ([]indexFile, error) {
	if len(roots) == 0 {
		return nil, xerrors.Wrapf(errAgentScanEmpty, "探す経路の宣言が空です")
	}
	var files []indexFile
	for _, r := range roots {
		got, err := read(root, r)
		if err != nil {
			return nil, err
		}
		if len(got) == 0 {
			return nil, xerrors.Wrapf(errAgentScanEmpty, "%s", r)
		}
		files = append(files, got...)
	}

	return files, nil
}

// scanAgentFiles は、files のうち Markdown と表そのものを除いた通常のファイルを patterns で照らし、照らした数を
// 返します。symlink、通常のファイルでない項目、当たった行があれば誤り。照らすものが残らなければ誤り。
func scanAgentFiles(files []indexFile, patterns []*regexp.Regexp) (int, error) {
	var hits []string
	scanned := 0
	for _, f := range files {
		if agentScanSelf[f.path] || strings.HasSuffix(f.path, ".md") {
			continue
		}
		switch f.mode {
		case modeSymlink:
			return 0, xerrors.Wrapf(errAgentScanLink, "%s", f.path) // 指す先は木の外でありうるので読まない
		case modeFile, modeExec:
		default:
			return 0, xerrors.Wrapf(errAgentScanIndex, "%s は通常のファイルではありません（mode %s）", f.path, f.mode)
		}
		found, err := grepBytes(f.path, f.body, patterns)
		if err != nil {
			return 0, err
		}
		scanned++
		for _, line := range found {
			hits = append(hits, fmt.Sprintf("%s:%d", f.path, line))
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

// grepBytes は、name の中身 b の行のうち patterns のどれかに当たる行の番号を返します。NUL を含む中身は文字として
// 照らせないので errAgentScanBinary。
func grepBytes(name string, b []byte, patterns []*regexp.Regexp) ([]int, error) {
	if bytes.IndexByte(b, 0) >= 0 {
		return nil, xerrors.Wrapf(errAgentScanBinary, "%s", name)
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
		return nil, xerrors.Wrapf(err, "%s", name)
	}

	return lines, nil
}

// gitIndexFiles は、root の index のうち path の下にある項目を、index の blob の中身ごと返します。手元で入れた依存や
// 組んだバイナリのような追跡されないファイルは返さない。git には hook が渡す GIT_DIR・GIT_INDEX_FILE を外した env を
// 渡す（継ぐと root でない index を読む）。
func gitIndexFiles(root, path string) ([]indexFile, error) {
	env, err := gitenv.Env(os.Environ())
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), indexTimeout)
	defer cancel()
	ls := exec.CommandContext(ctx, "git", "-c", "core.hooksPath=/dev/null", "-c", "core.quotepath=false", //nolint:gosec // G204: path は agentScanRoots の固定の経路
		"ls-files", "-s", "-z", "--", path)
	ls.Dir = root
	ls.Env = env
	out, err := ls.Output()
	if err != nil {
		return nil, xerrors.Wrapf(err, "git ls-files -s -- %s", path)
	}
	files, err := parseLsFiles(out)
	if err != nil {
		return nil, err
	}
	var oids []string
	var idx []int
	for i, f := range files {
		if f.mode != modeGitlink {
			oids = append(oids, f.oid)
			idx = append(idx, i)
		}
	}
	result := make([]indexFile, len(files))
	for i, f := range files {
		result[i] = indexFile{path: f.path, mode: f.mode}
	}
	if len(oids) == 0 {
		return result, nil
	}
	cat := exec.CommandContext(ctx, "git", "--no-replace-objects", "-c", "core.hooksPath=/dev/null", "cat-file", "--batch")
	cat.Dir = root
	cat.Env = env
	cat.Stdin = strings.NewReader(strings.Join(oids, "\n") + "\n")
	body, err := cat.Output()
	if err != nil {
		return nil, xerrors.Wrapf(err, "git cat-file --batch（%s）", path)
	}
	blobs, err := parseCatFile(body, oids)
	if err != nil {
		return nil, xerrors.Wrapf(err, "%s", path)
	}
	for k, i := range idx {
		result[i].body = blobs[k]
	}

	return result, nil
}

// lsEntry は、`git ls-files -s` の1件。
type lsEntry struct {
	mode, oid, path string
}

// parseLsFiles は、`git ls-files -s -z` の出力（`<mode> <oid> <stage>\t<path>` を NUL で区切る）を読みます。解決して
// いない項目（stage が 0 でない）は、どの版を照らすか決まらないので errAgentScanIndex。
func parseLsFiles(out []byte) ([]lsEntry, error) {
	var entries []lsEntry
	for _, rec := range strings.Split(string(out), "\x00") {
		if rec == "" {
			continue
		}
		meta, path, ok := strings.Cut(rec, "\t")
		fields := strings.Fields(meta)
		if !ok || path == "" || len(fields) != 3 {
			return nil, xerrors.Wrapf(errAgentScanIndex, "ls-files の項目を読めません: %q", rec)
		}
		if fields[2] != "0" {
			return nil, xerrors.Wrapf(errAgentScanIndex, "%s は解決していません（stage %s）", path, fields[2])
		}
		entries = append(entries, lsEntry{mode: fields[0], oid: fields[1], path: path})
	}

	return entries, nil
}

// parseCatFile は、`git cat-file --batch` に oids を順に渡した出力から、各 blob の中身を同じ順で返します。見出しが
// 欠ける、blob でない、名前が食い違う、中身が短い、余りがある、のどれも errAgentScanIndex —— 読めない blob を
// 飛ばすと、その中身を照らさないまま件数だけが減る。
func parseCatFile(out []byte, oids []string) ([][]byte, error) {
	r := bufio.NewReader(bytes.NewReader(out))
	blobs := make([][]byte, 0, len(oids))
	for _, oid := range oids {
		header, err := r.ReadString('\n')
		if err != nil {
			return nil, xerrors.Wrapf(errAgentScanIndex, "%s の見出しがありません", oid)
		}
		fields := strings.Fields(header)
		if len(fields) != 3 || fields[0] != oid || fields[1] != "blob" {
			return nil, xerrors.Wrapf(errAgentScanIndex, "%s を blob として読めません: %q", oid, strings.TrimSpace(header))
		}
		size, err := strconv.Atoi(fields[2])
		if err != nil || size < 0 {
			return nil, xerrors.Wrapf(errAgentScanIndex, "%s の大きさを読めません: %q", oid, strings.TrimSpace(header))
		}
		body := make([]byte, size)
		if _, err := io.ReadFull(r, body); err != nil {
			return nil, xerrors.Wrapf(errAgentScanIndex, "%s の中身が短すぎます", oid)
		}
		if b, err := r.ReadByte(); err != nil || b != '\n' {
			return nil, xerrors.Wrapf(errAgentScanIndex, "%s の中身の後に改行がありません", oid)
		}
		blobs = append(blobs, body)
	}
	if _, err := r.ReadByte(); !xerrors.Is(err, io.EOF) {
		return nil, xerrors.Wrapf(errAgentScanIndex, "cat-file の出力に余りがあります")
	}

	return blobs, nil
}

// indexMise は、照らすファイルと同じ index から mise.toml を読みます。作業ツリーから読むと、1回の起動の中で表は
// 作業ツリー、照らす中身は index と、読む元が割れる。
func indexMise(root string, read indexReader) ([]misetoml.Entry, error) {
	got, err := read(root, miseFile)
	if err != nil {
		return nil, err
	}
	if len(got) != 1 || got[0].path != miseFile || (got[0].mode != modeFile && got[0].mode != modeExec) {
		return nil, xerrors.Wrapf(errAgentScanIndex, "%s が index に通常のファイルとして1件ありません", miseFile)
	}

	return misetoml.Parse(got[0].body)
}

// runAgentCheck は、root の index の mise.toml を読み、エージェント専用の道具の検査を走らせて結果を out へ出します。
func runAgentCheck(root string, out io.Writer, tools map[string]string, roots []string, read indexReader) error {
	entries, err := indexMise(root, read)
	if err != nil {
		return err
	}
	n, err := checkAgentTools(entries, tools, roots, read, root)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "✅ versions: エージェント専用の道具 %d 件を、%s の下の追跡されたファイル %d 件（Markdown と表そのものを除く）のどれも呼んでいません\n",
		len(tools), strings.Join(roots, "・"), n)

	return nil
}
