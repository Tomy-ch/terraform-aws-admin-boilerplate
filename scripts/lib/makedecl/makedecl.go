// Package makedecl は、リポジトリ直下の `Makefile` から `include` を辿った各ファイルを読み、make の
// statement と、一覧に掲載する make target の宣言を返す。
//
// **宣言の正本は `.PHONY: <name> ## <説明>` の1行である。** `.makefiles/README.md` の生成区間と
// `make help`（scripts/lint/makefiles-readme）、エージェントの規則（scripts/agent/agent-rules）と command-guard
// （scripts/agent/agent-hook）は、どれもこの読み方で宣言を読む。読み方を道具ごとに持つと、片方だけが形の変化に追いつかず、黙って一覧から外す。
package makedecl

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"regexp"
	"strings"

	"scripts/lib/xerrors"
)

const (
	// RootMakefile は、include を辿り始めるファイル。
	RootMakefile = "Makefile"
	// MakefilesDir は、すべての `.mk` が include されていることを確かめるディレクトリ。
	MakefilesDir = ".makefiles"
)

var (
	// ErrRead は、include を辿ったファイルか MakefilesDir を読めないことを表す。
	ErrRead = xerrors.New("make の宣言を読めません")
	// ErrShape は、include か宣言の行が、このパッケージが読める形でないことを表す。
	ErrShape = xerrors.New("make の宣言の形が想定と異なります")
	// ErrUnincluded は、MakefilesDir の下に include されていない `.mk` があることを表す。
	ErrUnincluded = xerrors.New("Makefile から include されていない .mk があります")
	// ErrDuplicate は、同じ名前の target を2度宣言したことを表す。
	ErrDuplicate = xerrors.New("同じ名前の target が2度宣言されています")
	// ErrNoTargets は、宣言が1件も無いことを表す。
	ErrNoTargets = xerrors.New("`.PHONY: <name> ## <説明>` の宣言が1件もありません")
)

// Statement は、recipe の行と define の本文を除いた、`\` の行継続をつないだ1行。File は root からの相対パス、
// Line は継続の始まりの行番号である。
type Statement struct {
	File string
	Line int
	Text string
}

// Decl は、`.PHONY: <name> ## <説明>` の宣言。Desc は `##` の後ろの前後の空白を除いた文字列である。
type Decl struct {
	Name string
	Desc string
	File string
	Line int
}

// makefile は、include を辿って読んだ1つのファイル。name は root からの相対パスである。
type makefile struct {
	name    string
	content string
}

// line は、`\` の行継続をつないだ1行。no は継続の始まりの行番号である。
type line struct {
	no   int
	text string
}

var (
	// includeRe と optIncludeRe は、行頭の空白を除いた行に当てる（字下げした include も辿る。Read の doc を見よ）。
	includeRe = regexp.MustCompile(`^include[ \t]+(.*)$`)
	// optIncludeRe は、読めなくても黙って進む include。読めない include を落とす検査が効かなくなるので拒む。
	optIncludeRe = regexp.MustCompile(`^(-include|sinclude)(?:[ \t]|$)`)
	declRe       = regexp.MustCompile(`^\.PHONY: ([a-zA-Z0-9_-]+) ##(.*)$`)
	// phonyRe は、declRe と独立に `.PHONY` の行を掴む。`##` を持つのに declRe に当たらない行を落とすため。
	phonyRe  = regexp.MustCompile(`^ *\.PHONY[ \t]*:`)
	defineRe = regexp.MustCompile(`^(?:(?:export|override)[ \t]+)*define[ \t]+([A-Za-z0-9_.]+)`)
	endefRe  = regexp.MustCompile(`^endef(?:[ \t#]|$)`)
	// ruleHeadRe は、target を1つだけ持つ規則の行。`:=`・`::=` の代入は当てない。
	ruleHeadRe = regexp.MustCompile(`^([A-Za-z0-9_.%-]+)[ \t]*:(?:[^=:]|$)`)
	// targetVarRe は、規則の右辺が target 固有の変数の代入であるもの。
	targetVarRe = regexp.MustCompile(`^[ \t]*(?:(?:export|override|private)[ \t]+)*[^\s=:#]+[ \t]*(?:\?=|:::=|::=|:=|\+=|!=|=)`)
)

// Read は、root の RootMakefile から include を辿った各ファイルの statement を、辿った順・ファイルの中の順で返します。
//
// 読めない include は ErrRead で落とす —— make 自身も落ちるが、ここで黙って飛ばすとその分の宣言が欠ける。
// MakefilesDir の下の `.mk` が1つでも辿られなければ ErrUnincluded で落とす。include の解釈が
// 壊れたことを、走査と独立の経路（ディレクトリの走査）との差で見るためである（ADR-0702 決定15）。
// 無いと扱うのは MakefilesDir そのものが無いときだけで、読めない MakefilesDir は ErrRead で落とす。
// 空白で字下げした include も辿り、tab で始まる include は recipe と区別できないので ErrShape で落とす。
// 読むのは root を開いた os.Root の中だけで、木の外を指す symlink も読まない。
func Read(root string) ([]Statement, error) {
	files, err := readMakefiles(root)
	if err != nil {
		return nil, err
	}

	var out []Statement
	for _, f := range files {
		out = append(out, Statements(f.name, f.content)...)
	}

	return out, nil
}

// Statements は、file の内容から recipe の行（tab で始まる）と define の本文・endef を除いた行を返します。
// define の始まりの行は残す。入れ子の define は数えて閉じる。
func Statements(file, content string) []Statement {
	var out []Statement
	depth := 0
	for _, l := range logicalLines(content) {
		trimmed := strings.TrimLeft(l.text, " \t")
		if depth > 0 {
			switch {
			case endefRe.MatchString(trimmed):
				depth--
			case defineRe.MatchString(trimmed):
				depth++
			}

			continue
		}
		if strings.HasPrefix(l.text, "\t") {
			continue
		}
		if defineRe.MatchString(trimmed) {
			depth++
		}
		out = append(out, Statement{File: file, Line: l.no, Text: l.text})
	}

	return out
}

// File は、include を辿って読んだ1つのファイル。Name は root からの相対パスである。
type File struct {
	Name    string
	Content string
}

// Files は、Read と同じ辿り方と検査で読んだファイルを、辿った順に返します。recipe の行と define の本文を読む道具が使う。
func Files(root string) ([]File, error) {
	files, err := readMakefiles(root)
	if err != nil {
		return nil, err
	}
	out := make([]File, len(files))
	for i, f := range files {
		out[i] = File{Name: f.name, Content: f.content}
	}

	return out, nil
}

// Line は、`\` の行継続をつないだ1行。No は継続の始まりの行番号である。
type Line struct {
	No   int
	Text string
}

// Lines は、content を、`\` の行継続をつないだ行に分けて返します。つなぎ方は Statements と同じである。
func Lines(content string) []Line {
	ls := logicalLines(content)
	out := make([]Line, len(ls))
	for i, l := range ls {
		out[i] = Line{No: l.no, Text: l.text}
	}

	return out
}

// DefineName は、行頭の空白を除いた text が define の始まりなら、定義する変数の名前を返します。
func DefineName(text string) (string, bool) {
	m := defineRe.FindStringSubmatch(text)
	if m == nil {
		return "", false
	}

	return m[1], true
}

// Decls は、statement のうち `.PHONY: <name> ## <説明>` の宣言を、現れた順に返します。
//
// `##` を持つ `.PHONY` の行が宣言の形に当たらなければ ErrShape、同じ名前の2度目の宣言は ErrDuplicate、
// 宣言が1件も無ければ ErrNoTargets を返す。`##` を持たない `.PHONY` の行は、一覧に出さない補助の
// target として許す。
func Decls(stmts []Statement) ([]Decl, error) {
	var out []Decl
	declared := map[string]bool{}
	for _, s := range stmts {
		at := fmt.Sprintf("%s:%d", s.File, s.Line)
		if m := declRe.FindStringSubmatch(s.Text); m != nil {
			if declared[m[1]] {
				return nil, xerrors.Wrap(ErrDuplicate, at+": "+m[1])
			}
			declared[m[1]] = true
			out = append(out, Decl{Name: m[1], Desc: strings.TrimSpace(m[2]), File: s.File, Line: s.Line})

			continue
		}
		if phonyRe.MatchString(s.Text) && strings.Contains(s.Text, "##") {
			return nil, xerrors.Wrap(ErrShape, at+": `.PHONY: <name> ## <説明>` の形でない宣言: "+s.Text)
		}
	}
	if len(out) == 0 {
		return nil, ErrNoTargets
	}

	return out, nil
}

// Recipes は、root の RootMakefile から include を辿った各ファイルの、target を1つだけ持つ規則の recipe の行を、
// target の名前から行の並び（先頭の tab を除き、`\` の継続をつないだもの）への map で返します。
//
// 規則の行の後ろの、tab で始まる行を recipe とする。規則の見出しの `;` より後ろも recipe の1行目とし、target の名前の
// 先頭の `./` は外す。空行とコメントの行は recipe を閉じず、ほかの行（代入・指令・
// target を2つ以上持つ規則・target 固有の変数の代入）は閉じる。define の本文は読まない。読めない include は Read と
// 同じ誤りで落とす。
func Recipes(root string) (map[string][]string, error) {
	files, err := readMakefiles(root)
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, f := range files {
		addRecipes(out, f.content)
	}

	return out, nil
}

// addRecipes は、1つのファイルの内容 content の recipe の行を、target の名前ごとに out へ足します。読み方は Recipes の
// doc が述べる。
func addRecipes(out map[string][]string, content string) {
	current := ""
	depth := 0
	for _, l := range logicalLines(content) {
		trimmed := strings.TrimLeft(l.text, " \t")
		switch {
		case depth > 0:
			depth = defineDepth(trimmed, depth)
		case strings.HasPrefix(l.text, "\t"):
			if current != "" {
				out[current] = append(out[current], strings.TrimPrefix(l.text, "\t"))
			}
		case trimmed == "" || strings.HasPrefix(trimmed, "#"):
		case defineRe.MatchString(trimmed):
			depth++
			current = ""
		default:
			var inline []string
			current, inline = ruleHead(l.text)
			if len(inline) > 0 {
				out[current] = append(out[current], inline...)
			}
		}
	}
}

// defineDepth は、define の本文の中の行 trimmed（行頭の空白を除いたもの）を読んだ後の、define の入れ子の深さを返します。
func defineDepth(trimmed string, depth int) int {
	switch {
	case endefRe.MatchString(trimmed):
		return depth - 1
	case defineRe.MatchString(trimmed):
		return depth + 1
	default:
		return depth
	}
}

// ruleHead は、行 text が target を1つだけ持つ規則の見出しなら、target の名前（先頭の `./` を外す）と、見出しの `;` より
// 後ろの recipe の行（無ければ空）を返します。規則の見出しでない行（target 固有の変数の代入を含む）は名前が空。
func ruleHead(text string) (string, []string) {
	head := trimDotSlash(text)
	m := ruleHeadRe.FindStringSubmatch(head)
	if m == nil || targetVarRe.MatchString(head[len(m[0])-1:]) {
		return "", nil
	}
	if semi := topSemicolon(head[len(m[1]):]); semi >= 0 {
		return m[1], []string{strings.TrimLeft(head[len(m[1])+semi+1:], " \t")}
	}

	return m[1], nil
}

// trimDotSlash は、make が target の名前の先頭から落とす `./`（と続く `/`）を外します。
func trimDotSlash(s string) string {
	for strings.HasPrefix(s, "./") {
		s = strings.TrimLeft(s[2:], "/")
	}

	return s
}

// topSemicolon は、`$(...)`・`${...}` の参照の外にある最初の `;` の位置を返します。無ければ -1。
func topSemicolon(s string) int {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '$' && i+1 < len(s) && (s[i+1] == '(' || s[i+1] == '{'):
			depth++
			i++
		case depth > 0 && (c == ')' || c == '}'):
			depth--
		case depth == 0 && c == ';':
			return i
		}
	}

	return -1
}

// readMakefiles は、RootMakefile から include を辿ったファイルの内容を、辿った順に返します。拒む入力は Read の doc が述べる。
func readMakefiles(root string) ([]makefile, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, xerrors.Wrap(ErrRead, err.Error())
	}
	defer func() { _ = r.Close() }()

	var files []makefile
	seen := map[string]bool{}
	queue := []string{RootMakefile}

	for len(queue) > 0 {
		rel := queue[0]
		queue = queue[1:]
		if seen[rel] {
			continue
		}
		seen[rel] = true

		data, err := r.ReadFile(rel)
		if err != nil {
			return nil, xerrors.Wrap(ErrRead, rel+": "+err.Error())
		}
		files = append(files, makefile{name: rel, content: string(data)})

		names, err := includedNames(rel, string(data))
		if err != nil {
			return nil, err
		}
		queue = append(queue, names...)
	}

	if err := checkAllIncluded(r.FS(), seen); err != nil {
		return nil, err
	}

	return files, nil
}

// includedNames は、ファイル rel の内容（content）の include が名指すファイルを、書いた順に正規化して返します。拒む
// include は ErrShape。
func includedNames(rel, content string) ([]string, error) {
	var out []string
	for _, l := range logicalLines(content) {
		names, err := lineIncludes(rel, l)
		if err != nil {
			return nil, err
		}
		out = append(out, names...)
	}

	return out, nil
}

// lineIncludes は、論理行 l が include なら名指すファイルを正規化して返し、include でなければ nil を返します。読めなくても
// 進む include、tab で始まる include、名前の無い include、展開や外を要する include は ErrShape。
func lineIncludes(rel string, l line) ([]string, error) {
	text := strings.TrimLeft(l.text, " \t")
	if optIncludeRe.MatchString(text) {
		return nil, xerrors.Wrap(ErrShape, rel+": 読めなくても進む include は使わない: "+l.text)
	}
	m := includeRe.FindStringSubmatch(text)
	if m == nil {
		return nil, nil
	}
	if strings.HasPrefix(l.text, "\t") {
		return nil, xerrors.Wrap(ErrShape, rel+": tab で始まる include は recipe と区別できない: "+l.text)
	}
	body, _, _ := strings.Cut(m[1], "#")
	names := strings.Fields(body)
	if len(names) == 0 {
		return nil, xerrors.Wrap(ErrShape, rel+": 名前の無い include: "+l.text)
	}
	out := make([]string, 0, len(names))
	for _, name := range names {
		clean := path.Clean(name)
		if strings.ContainsAny(name, "$*?[") || path.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") {
			return nil, xerrors.Wrap(ErrShape, rel+": 展開や外を要する include は辿れない: "+name)
		}
		out = append(out, clean)
	}

	return out, nil
}

// checkAllIncluded は、fsys の MakefilesDir の下の .mk がすべて辿ったファイル（seen）に在るかを返します。辿っていない
// ものが在れば ErrUnincluded、走査できなければ ErrRead。MakefilesDir が無いのは誤りではない。
func checkAllIncluded(fsys fs.FS, seen map[string]bool) error {
	err := fs.WalkDir(fsys, MakefilesDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == MakefilesDir && d == nil && xerrors.Is(err, fs.ErrNotExist) {
				return nil
			}

			return err
		}
		if !d.IsDir() && path.Ext(p) == ".mk" && !seen[p] {
			return xerrors.Wrap(ErrUnincluded, p)
		}

		return nil
	})
	switch {
	case err == nil:
		return nil
	case xerrors.Is(err, ErrUnincluded):
		return err
	default:
		return xerrors.Wrap(ErrRead, err.Error())
	}
}

// logicalLines は、`\` で終わる行を次の行とつないだ行を返します。make と同じく、継続の `\` の前後の
// 空白は1つの空白にする。`\\` のように偶数個の `\` で終わる行は継続しない。
func logicalLines(content string) []line {
	continued := func(s string) bool { return (len(s)-len(strings.TrimRight(s, `\`)))%2 == 1 }
	raw := strings.Split(content, "\n")
	out := make([]line, 0, len(raw))
	for i := 0; i < len(raw); i++ {
		l := line{no: i + 1, text: raw[i]}
		for continued(l.text) && i+1 < len(raw) {
			i++
			l.text = strings.TrimRight(l.text[:len(l.text)-1], " \t") + " " + strings.TrimLeft(raw[i], " \t")
		}
		out = append(out, l)
	}

	return out
}
