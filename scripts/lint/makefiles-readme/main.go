// Package main は、make target の宣言から `.makefiles/README.md` の生成区間（ターゲットと説明の表）と
// `make help` の一覧を出すツール。
//
//	apply   宣言から README の各区間の表を生成して書く
//	check   README の各区間が生成し直したものと同じかを検査する（書き換えなし）
//	help    宣言を名前の順に、色付きの名前と説明で標準出力へ出す
//
// **正本は make target の宣言である。** `Makefile` から `include` を辿った各ファイルの
// `.PHONY: <name> ## <説明>` の行で、読み方は scripts/lib/makedecl が持つ（ADR-0701 決定2）。
//
// 区間は README の「Per-area sections」（訳では「領域ごとの節」）の `###` の節ごとに1つ置き、印にディレクトリを
// 持たせる。宣言は、宣言したファイルの `.makefiles/` からのディレクトリ（`Makefile` と `.makefiles/` 直下は `.`）
// の区間に入る。
// 区間の印と節は人が置き、apply は区間の中だけを書く。help は README を読まない。
package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"scripts/lib/atomicwrite"
	"scripts/lib/makedecl"
	"scripts/lib/mdscan"
	"scripts/lib/xerrors"
)

const (
	readmeFile = ".makefiles/README.md"
	// readmeTranslation は readmeFile の日本語の訳です。在れば同じ生成区間を書く。
	readmeTranslation = ".makefiles/README.ja.md"
	rootKey           = "."
	tableHeader       = "| Target | Description |"
	tableSep          = "| --- | --- |"
	filePerm          = 0o644
)

var (
	errUsage         = xerrors.New("usage: makefiles-readme <apply|check|help>")
	errOutside       = xerrors.New("Makefile と .makefiles/ の外のファイルに宣言があります")
	errMarker        = xerrors.New("生成区間の印の形が想定と異なります")
	errRegion        = xerrors.New("生成区間の位置か中身が想定と異なります")
	errNoRegions     = xerrors.New("生成区間が1つもありません")
	errMissingRegion = xerrors.New("宣言を持つディレクトリに生成区間がありません")
	errOrphanRegion  = xerrors.New("生成区間のディレクトリに宣言がありません")
	errDrift         = xerrors.New(".makefiles/README.md の生成区間が make target の宣言からずれています")
)

var (
	// candidateRe は、印の候補。正規の印より広く拾い、綴りを誤った印を markerRe との差で落とす。
	candidateRe = regexp.MustCompile(`(?i)<!--.*(BEGIN|END)_?MAKE`)
	markerRe    = regexp.MustCompile(`^<!-- (BEGIN|END)_MAKE_TARGETS (\.|(?:[a-z0-9-]+/)+) -->$`)
	// headingRe は ATX の見出し。CommonMark と同じく、行頭の空白3つまでの字下げ、本文の無い見出し、閉じの `#` の並びを認める。
	headingRe   = regexp.MustCompile(`^ {0,3}(#{1,6})(?:[ \t]+(.*?))?(?:[ \t]+#+)?[ \t]*$`)
	dirKeyRe    = regexp.MustCompile("^`((?:[a-z0-9-]+/)+)`$")
	nameCellRe  = regexp.MustCompile("^ `[a-zA-Z0-9_-]+` $")
	cellEscaper = strings.NewReplacer(`\`, "&#92;", "|", `\|`, "<", "&lt;", ">", "&gt;")
)

// headings は、README の言語ごとの見出しの組です。area は生成区間を置く `##` の節、root は rootKey の区間を置く
// `###` の節の見出しの文字列。
type headings struct {
	area, root string
}

var (
	readmeHeadings      = headings{area: "Per-area sections", root: "Repository root"}
	translationHeadings = headings{area: "領域ごとの節", root: "直下"}
)

// readmeDoc は、生成区間を持つ README のパスと、その見出しの組です。
type readmeDoc struct {
	path string
	h    headings
}

// region は、1つの生成区間の印の行の位置（0 始まり）。
type region struct {
	key        string
	begin, end int
}

func main() {
	log.SetFlags(0)

	if err := run(os.Args[1:], ".", os.Stdout); err != nil {
		log.Fatalf("%v", err)
	}
}

func run(args []string, root string, out io.Writer) error {
	if len(args) != 1 || (args[0] != "apply" && args[0] != "check" && args[0] != "help") {
		return errUsage
	}

	stmts, err := makedecl.Read(root)
	if err != nil {
		return err
	}
	decls, err := makedecl.Decls(stmts)
	if err != nil {
		return err
	}

	if args[0] == "help" {
		printHelp(decls, out)

		return nil
	}

	groups, err := groupByKey(decls)
	if err != nil {
		return err
	}
	files, err := readmeFiles(root)
	if err != nil {
		return err
	}
	writes := map[string]string{}
	for _, doc := range files {
		f := doc.path
		p := filepath.Join(root, f)
		data, err := os.ReadFile(filepath.Clean(p))
		if err != nil {
			return xerrors.Wrap(err, f)
		}
		want, changed, err := renderReadme(string(data), groups, doc.h)
		if err != nil {
			return xerrors.Wrap(err, f)
		}
		if args[0] == "check" {
			if len(changed) > 0 {
				return xerrors.Wrap(errDrift, f+" の区間 "+strings.Join(changed, "・")+" を make makefiles-readme-apply で生成し直してください")
			}
			fmt.Fprintf(out, "✅ makefiles-readme: %s の区間 %d 個が宣言 %d 件と一致しています\n", f, len(groups), len(decls))

			continue
		}
		if len(changed) > 0 {
			writes[p] = want
		}
		fmt.Fprintf(out, "✅ makefiles-readme: 宣言 %d 件を %s の区間 %d 個へ書きました（変わった区間 %d 個）\n", len(decls), f, len(groups), len(changed))
	}
	if len(writes) > 0 {
		if err := atomicwrite.Apply(writes, filePerm); err != nil {
			return err
		}
	}

	return nil
}

// readmeFiles は、生成区間を持つ README を返します。正本の隣に訳（ADR-0701 決定7）が在れば、同じ区間を訳にも
// 書く。訳の生成区間は正本と同じバイトでなければならない（doc-pair-lint が照らす）。見出しは、正本は英語の、
// 訳は日本語の組で読む。
func readmeFiles(root string) ([]readmeDoc, error) {
	files := []readmeDoc{{path: readmeFile, h: readmeHeadings}}
	_, err := os.Stat(filepath.Join(root, readmeTranslation))
	switch {
	case err == nil:
		files = append(files, readmeDoc{path: readmeTranslation, h: translationHeadings})
	case !errors.Is(err, fs.ErrNotExist):
		return nil, xerrors.Wrap(err, readmeTranslation)
	}

	return files, nil
}

// printHelp は、宣言を名前のバイト順に、シアンの名前（最小幅 24）と説明の行で出します。説明は escape しない。
func printHelp(decls []makedecl.Decl, out io.Writer) {
	sorted := append([]makedecl.Decl(nil), decls...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
	for _, d := range sorted {
		fmt.Fprintf(out, "  \033[36m%-24s\033[0m %s\n", d.Name, d.Desc)
	}
}

// dirKey は、宣言したファイルの区間の印のディレクトリを返します。`Makefile` と `.makefiles/` 直下は rootKey、
// `.makefiles/<dir>/` の下は `<dir>/` で、それ以外のファイルは errOutside です。
func dirKey(file string) (string, error) {
	if file == makedecl.RootMakefile {
		return rootKey, nil
	}
	rest, ok := strings.CutPrefix(file, makedecl.MakefilesDir+"/")
	if !ok {
		return "", xerrors.Wrap(errOutside, file)
	}
	if d := path.Dir(rest); d != "." {
		return d + "/", nil
	}

	return rootKey, nil
}

// groupByKey は、宣言を区間の印のディレクトリごとに、名前のバイト順で返します。
func groupByKey(decls []makedecl.Decl) (map[string][]makedecl.Decl, error) {
	groups := map[string][]makedecl.Decl{}
	for _, d := range decls {
		key, err := dirKey(d.File)
		if err != nil {
			return nil, err
		}
		groups[key] = append(groups[key], d)
	}
	for _, g := range groups {
		sort.Slice(g, func(i, j int) bool { return g[i].Name < g[j].Name })
	}

	return groups, nil
}

// headingKey は、`###` の見出しの文字列が対応する区間の印のディレクトリを返します。バッククォートで囲んだ
// `docker/` の見出しは `docker/`、見出し root は rootKey で、どれでもなければ空です。
func headingKey(text, root string) string {
	if text == root {
		return rootKey
	}
	if m := dirKeyRe.FindStringSubmatch(text); m != nil {
		return m[1]
	}

	return ""
}

// findRegions は、README の全体の印を検め、生成区間を現れた順に返します。
//
// 印の候補は見出しの行も含むすべての行で探し、markerRe に当たらないか、コードフェンスの中にあれば errMarker。
// 見出しはコードフェンスの外の行だけを数え、h の組で読む。次は errRegion で拒む —— h.area の節の外の印、
// 印のディレクトリと囲む `###` の見出しが対応しない区間（区間の入れ替え）、`###` の見出しをまたぐ対、
// 入れ子、対の欠け、同じディレクトリの2つ目の区間、中身が空でも生成の形の表1つでもない区間（END が
// 人の散文を巻き込んだもの）。区間が1つも無ければ errNoRegions。
func findRegions(lines []string, h headings) ([]region, error) {
	s := regionScan{lines: lines, h: h, done: map[string]bool{}}
	var blocks mdscan.Blocks

	for i, l := range lines {
		if err := s.line(i, l, blocks.Next(l)); err != nil {
			return nil, err
		}
	}
	if s.open != nil {
		return nil, xerrors.Wrapf(errRegion, "区間 %s に END がありません", s.open.key)
	}
	if len(s.regions) == 0 {
		return nil, errNoRegions
	}

	return s.regions, nil
}

// regionScan は、findRegions が README を上から読む間の状態です。
type regionScan struct {
	lines      []string
	h          headings
	regions    []region
	done       map[string]bool
	inArea     bool
	sectionKey string
	open       *region
}

// line は、i 行目 l を検め、見出しなら節を、印なら区間を進めます。fenced は、その行がコードフェンスの中かです。
func (s *regionScan) line(i int, l string, fenced bool) error {
	candidate := candidateRe.MatchString(l)
	if candidate && fenced {
		return xerrors.Wrapf(errMarker, "%d 行目: 印の候補がコードフェンスの中にあります: %q", i+1, l)
	}
	if m := headingRe.FindStringSubmatch(l); m != nil && !fenced && len(m[1]) <= 3 {
		return s.heading(i, l, m[1], m[2], candidate)
	}
	if !candidate {
		return nil
	}

	return s.marker(i, l)
}

// heading は、i 行目 l の `#` の数が len(hashes)、文字列が text の見出しで、節の状態を進めます。
// candidate は、その行に印の候補があるかです。
func (s *regionScan) heading(i int, l, hashes, text string, candidate bool) error {
	if candidate {
		return xerrors.Wrapf(errMarker, "%d 行目: 印の候補が見出しの行にあります: %q", i+1, l)
	}
	if s.open != nil {
		return xerrors.Wrapf(errRegion, "%d 行目: 区間 %s が見出しをまたいでいます", i+1, s.open.key)
	}
	switch len(hashes) {
	case 3:
		s.sectionKey = headingKey(text, s.h.root)
	default:
		s.inArea = len(hashes) == 2 && text == s.h.area
		s.sectionKey = ""
	}

	return nil
}

// marker は、印の候補のある i 行目 l を印として読み、区間を開くか閉じます。
func (s *regionScan) marker(i int, l string) error {
	m := markerRe.FindStringSubmatch(l)
	if m == nil {
		return xerrors.Wrapf(errMarker, "%d 行目: %q", i+1, l)
	}
	kind, key := m[1], m[2]
	switch {
	case !s.inArea || s.sectionKey == "":
		return xerrors.Wrapf(errRegion, "%d 行目: 区間 %s が「%s」の `###` の節の外にあります", i+1, key, s.h.area)
	case key != s.sectionKey:
		return xerrors.Wrapf(errRegion, "%d 行目: 区間 %s が、見出しの対応する節 %s の中にあります", i+1, key, s.sectionKey)
	case kind == "BEGIN" && s.open != nil:
		return xerrors.Wrapf(errRegion, "%d 行目: 区間 %s の BEGIN が入れ子です", i+1, key)
	case kind == "BEGIN" && s.done[key]:
		return xerrors.Wrapf(errRegion, "%d 行目: 区間 %s が2つ目です", i+1, key)
	case kind == "BEGIN":
		s.open = &region{key: key, begin: i}
	case s.open == nil:
		return xerrors.Wrapf(errRegion, "%d 行目: 区間 %s の END に対応する BEGIN がありません", i+1, key)
	default:
		s.open.end = i
		if err := generatedShape(key, s.lines[s.open.begin+1:i]); err != nil {
			return err
		}
		s.regions = append(s.regions, *s.open)
		s.done[key] = true
		s.open = nil
	}

	return nil
}

// generatedShape は、区間の中身が空か、前後の空行を除いて生成の形の表1つ（見出し行・区切り行・行）だけかを検めます。
func generatedShape(key string, body []string) error {
	start, end := 0, len(body)
	for start < end && strings.TrimSpace(body[start]) == "" {
		start++
	}
	for end > start && strings.TrimSpace(body[end-1]) == "" {
		end--
	}
	rows := body[start:end]
	if len(rows) == 0 {
		return nil
	}
	if len(rows) < 2 || rows[0] != tableHeader || rows[1] != tableSep {
		return xerrors.Wrapf(errRegion, "区間 %s の中身が生成した表の見出しで始まりません", key)
	}
	for _, r := range rows[2:] {
		cells := splitRow(r)
		if len(cells) != 4 || cells[0] != "" || cells[3] != "" || !nameCellRe.MatchString(cells[1]) ||
			len(cells[2]) < 2 || cells[2][0] != ' ' || cells[2][len(cells[2])-1] != ' ' {
			return xerrors.Wrapf(errRegion, "区間 %s の中に生成した形でない行があります: %q", key, r)
		}
	}

	return nil
}

// splitRow は、表の行を、escape されていない `|` で分けます。奇数個の `\` が前に続く `|` は中身として残す。
// 生成した行は、先頭と末尾の空の要素を含めてちょうど4つに分かれる。
func splitRow(line string) []string {
	var cells []string
	start := 0
	for i := 0; i < len(line); i++ {
		if line[i] != '|' {
			continue
		}
		backslashes := 0
		for j := i - 1; j >= 0 && line[j] == '\\'; j-- {
			backslashes++
		}
		if backslashes%2 == 1 {
			continue
		}
		cells = append(cells, line[start:i])
		start = i + 1
	}

	return append(cells, line[start:])
}

// renderTable は、区間の中身（前後の空行・見出し行・区切り行・宣言の行）を、渡された順で返します。
func renderTable(decls []makedecl.Decl) []string {
	out := make([]string, 0, len(decls)+4)
	out = append(out, "", tableHeader, tableSep)
	for _, d := range decls {
		out = append(out, "| `"+d.Name+"` | "+escapeCell(d.Desc)+" |")
	}

	return append(out, "")
}

// escapeCell は、説明を表のセルに写すために、`\` を `&#92;`、`|` を `\|`、`<` を `&lt;`、`>` を `&gt;` に置き換えます。
// 説明の `\` を文字参照にするので、セルの中で `|` の前に続く `\` は escape の1つだけになり、どの説明も splitRow で
// 2つのセルに戻る。
func escapeCell(s string) string {
	return cellEscaper.Replace(s)
}

// renderReadme は、README の各区間の中身を、そのディレクトリの宣言の表に置き換えた全文と、中身の変わった
// 区間のディレクトリを現れた順で返します。区間の外は変えない。
//
// 区間の検査は findRegions が h の組で持つ。宣言を持つディレクトリに区間が無ければ errMissingRegion、区間の
// ディレクトリに宣言が無ければ errOrphanRegion を返す。
func renderReadme(content string, groups map[string][]makedecl.Decl, h headings) (string, []string, error) {
	lines := strings.Split(content, "\n")
	regions, err := findRegions(lines, h)
	if err != nil {
		return "", nil, err
	}

	seen := map[string]bool{}
	for _, r := range regions {
		if _, ok := groups[r.key]; !ok {
			return "", nil, xerrors.Wrap(errOrphanRegion, r.key)
		}
		seen[r.key] = true
	}
	var missing []string
	for key := range groups {
		if !seen[key] {
			missing = append(missing, key)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)

		return "", nil, xerrors.Wrap(errMissingRegion, strings.Join(missing, "・"))
	}

	var out, changed []string
	prev := 0
	for _, r := range regions {
		table := renderTable(groups[r.key])
		if strings.Join(lines[r.begin+1:r.end], "\n") != strings.Join(table, "\n") {
			changed = append(changed, r.key)
		}
		out = append(out, lines[prev:r.begin+1]...)
		out = append(out, table...)
		prev = r.end
	}
	out = append(out, lines[prev:]...)

	return strings.Join(out, "\n"), changed, nil
}
