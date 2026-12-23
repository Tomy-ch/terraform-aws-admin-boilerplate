package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/misetoml"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// agentTools は、エージェントが作業の中で直接呼ぶ道具（ADR-0501 決定33 の但し書き）。鍵は mise.toml の [tools] の鍵、
// 値はコマンドの名前。
var agentTools = map[string]string{
	"aqua:rtk-ai/rtk": "rtk",
}

// agentScanRoots は、エージェント専用の道具を呼んではならない経路（build・test・CI と必須の検査、ローカルの hook）。
// skipDirs は、その下を探さない名前。手元で入れた依存の木で、追跡されない。
var (
	agentScanRoots = []string{".makefiles", ".github", "docker", ".lefthook.yaml"}
	skipDirs       = map[string]bool{"node_modules": true}
)

var (
	errNoAgentTool     = xerrors.New("エージェント専用の道具の表が空です")
	errAgentToolOrphan = xerrors.New("エージェント専用の道具が mise.toml に宣言されていません")
	errNoAgentScan     = xerrors.New("エージェント専用の道具を探すファイルが0件です")
	errAgentToolUsed   = xerrors.New("build・test・CI の経路がエージェント専用の道具を呼んでいます")
)

// checkAgentTools は、tools の各道具が mise.toml に宣言され、roots の下のどのファイルにも、その鍵とコマンドの名前が
// 現れないことを確かめます。探したファイルの数を返す。roots の1つでも無ければ誤り —— 探す範囲が黙って縮む。
func checkAgentTools(root string, entries []misetoml.Entry, tools map[string]string, roots []string) (int, error) {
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
		patterns = append(patterns,
			regexp.MustCompile(regexp.QuoteMeta(k)),
			regexp.MustCompile(`(^|[^A-Za-z0-9_.-])`+regexp.QuoteMeta(tools[k])+`($|[^A-Za-z0-9_-])`))
	}

	var files []string
	for _, r := range roots {
		top := filepath.Join(root, r)
		if _, err := os.Lstat(top); err != nil {
			return 0, xerrors.Wrapf(errNoAgentScan, "%s: %v", r, err)
		}
		err := filepath.WalkDir(top, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			if d.Type().IsRegular() {
				files = append(files, p)
			}

			return nil
		})
		if err != nil {
			return 0, xerrors.Wrapf(err, "%s を辿れません", r)
		}
	}
	if len(files) == 0 {
		return 0, errNoAgentScan
	}

	var hits []string
	for _, p := range files {
		found, err := grepFile(p, patterns)
		if err != nil {
			return 0, err
		}
		for _, line := range found {
			rel, _ := filepath.Rel(root, p)
			hits = append(hits, fmt.Sprintf("%s:%d", rel, line))
		}
	}
	if len(hits) > 0 {
		return 0, xerrors.Wrapf(errAgentToolUsed, "%s", strings.Join(hits, ", "))
	}

	return len(files), nil
}

// grepFile は、path の行のうち patterns のどれかに当たる行の番号を返します。NUL を含むファイルは文字ではないので
// 見ない。
func grepFile(path string, patterns []*regexp.Regexp) ([]int, error) {
	b, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return nil, xerrors.Wrapf(err, "%s", path)
	}
	if bytes.IndexByte(b, 0) >= 0 {
		return nil, nil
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

// runAgentCheck は、root の mise.toml を読み、エージェント専用の道具の検査を走らせて結果を out へ出します。
func runAgentCheck(root string, out io.Writer, tools map[string]string, roots []string) error {
	entries, err := misetoml.ParseFile(filepath.Join(root, miseFile))
	if err != nil {
		return err
	}
	n, err := checkAgentTools(root, entries, tools, roots)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "✅ versions: エージェント専用の道具 %d 件を、%s の下の %d ファイルのどれも呼んでいません\n",
		len(tools), strings.Join(roots, "・"), n)

	return nil
}
