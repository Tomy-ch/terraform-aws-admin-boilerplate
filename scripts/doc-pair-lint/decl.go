package main

// 宣言（.agents/doc-pair/doc-pair.toml）は TOML の部分集合で書く。読むのは次の形だけで、ほかの行は読めないものとして
// 終了コード 2 にする —— 読めない行を飛ばすと、その行の免除や猶予が黙って消える。
//
//	[[exempt]]               訳を持たない文書。path に当たる文書は訳を持ってはならない
//	path = "<glob>"
//	reason = "<なぜ訳を持たないか>"
//
//	[[pending]]              まだ訳していない文書の猶予。当たる文書は訳を欠いてよい
//	paths = ["<glob>", ...]  1つの期限と理由を、複数の glob で共有する（複数行に分けてよい）
//	expires = "YYYY-MM-DD"   この日を過ぎると問題になる
//	reason = "<なぜ猶予するか>"
//
// 値は `"` で囲んだ文字列で、`\` と `"` を中に置けない。`#` から行末は注釈。glob の形と当て方は lib/checksdecl
// （`/` で区切った segment ごとの path.Match と、segment 全体の `**` が0個以上の segment に当たる）。

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"terraform-aws-boilerplate/scripts/lib/checksdecl"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const dateLayout = "2006-01-02"

var (
	errDecl  = xerrors.New("宣言に読めない行があります")
	errCount = xerrors.New("宣言の表の見出しの数と、読んだ表の数が食い違います")

	headerRe   = regexp.MustCompile(`^\[\[(exempt|pending)\]\]$`)
	scalarRe   = regexp.MustCompile(`^([a-z_]+)\s*=\s*"([^"\\]*)"$`)
	arrayRe    = regexp.MustCompile(`^([a-z_]+)\s*=\s*\[(.*)$`)
	quotedRe   = regexp.MustCompile(`"([^"\\]*)"`)
	elementsRe = regexp.MustCompile(`^(\s*"[^"\\]*"\s*,)*\s*("[^"\\]*"\s*)?$`)
	// countRe は countTables が数える、表の見出しの行。parseDecl とは別に、行の字面だけで数える。
	countRe = regexp.MustCompile(`(?m)^[ \t]*\[\[(exempt|pending)\]\][ \t]*(#[^\r\n]*)?\r?$`)
)

// exemptEntry は [[exempt]] の1表です。line は見出しの行の番号。
type exemptEntry struct {
	line   int
	path   string
	reason string
}

// pendingEntry は [[pending]] の1表です。line は見出しの行の番号。
type pendingEntry struct {
	line    int
	paths   []string
	expires string
	reason  string
}

type decl struct {
	exempt  []exemptEntry
	pending []pendingEntry
}

// parseDecl は宣言を読みます。値の中身（空の理由・期限の形・glob の形）は問わず、checkDecl が問題として挙げる。
func parseDecl(content []byte) (decl, error) {
	var p declParser
	for i, raw := range strings.Split(string(content), "\n") {
		if err := p.line(i+1, strings.TrimSpace(stripComment(raw))); err != nil {
			return decl{}, err
		}
	}
	if p.arrayKey != "" {
		return decl{}, xerrors.Wrapf(errDecl, "%d 行目で開いた配列が閉じていません", p.arrayLine)
	}

	return p.d, nil
}

// declParser は、parseDecl が行を読み進めるあいだの状態です。table は今の表の種類、seen はその表で読んだキー。
// arrayKey が空でなければ、arrayLine 行目で開いた配列の続きを読んでいる。
type declParser struct {
	d         decl
	table     string
	seen      map[string]bool
	arrayKey  string
	arrayLine int
	arrayBody strings.Builder
}

// line は、注釈と前後の空白を除いた n 行目 l を読みます。
func (p *declParser) line(n int, l string) error {
	if p.arrayKey != "" {
		return p.continueArray(n, l)
	}
	if l == "" {
		return nil
	}
	if m := headerRe.FindStringSubmatch(l); m != nil {
		p.table = m[1]
		p.seen = map[string]bool{}
		if p.table == "exempt" {
			p.d.exempt = append(p.d.exempt, exemptEntry{line: n})
		} else {
			p.d.pending = append(p.d.pending, pendingEntry{line: n})
		}

		return nil
	}

	return p.keyLine(n, l)
}

// continueArray は、開いた配列の続きの n 行目 l を読みます。閉じれば、要素を今の猶予の paths に置く。
func (p *declParser) continueArray(n int, l string) error {
	inner, closed, err := arrayEnd(l)
	if err != nil {
		return xerrors.Wrapf(err, "%d 行目", n)
	}
	if !closed {
		p.arrayBody.WriteString(l + "\n")

		return nil
	}
	p.arrayBody.WriteString(inner)
	elems, err := elements(p.arrayBody.String())
	if err != nil {
		return xerrors.Wrapf(err, "%d 行目で開いた配列", p.arrayLine)
	}
	p.d.pending[len(p.d.pending)-1].paths = elems
	p.arrayKey = ""

	return nil
}

// keyLine は、表の中のキーの n 行目 l を読みます。表の見出しより前のキーと、同じ表の同じキーはエラー。配列がこの行で
// 閉じなければ、続きの行を読む状態にする。
func (p *declParser) keyLine(n int, l string) error {
	key, value, isArray, err := keyValue(l)
	if err != nil {
		return xerrors.Wrapf(err, "%d 行目", n)
	}
	if p.table == "" {
		return xerrors.Wrapf(errDecl, "%d 行目: 表の見出しより前にキー %s があります", n, key)
	}
	if p.seen[key] {
		return xerrors.Wrapf(errDecl, "%d 行目: キー %s が同じ表に2度あります", n, key)
	}
	p.seen[key] = true
	if err := assign(&p.d, p.table, key, value, isArray); err != nil {
		return xerrors.Wrapf(err, "%d 行目", n)
	}
	if !isArray {
		return nil
	}
	inner, closed, err := arrayEnd(value)
	if err != nil {
		return xerrors.Wrapf(err, "%d 行目", n)
	}
	if !closed {
		p.arrayKey, p.arrayLine = key, n
		p.arrayBody.Reset()
		p.arrayBody.WriteString(value + "\n")

		return nil
	}
	elems, err := elements(inner)
	if err != nil {
		return xerrors.Wrapf(err, "%d 行目", n)
	}
	p.d.pending[len(p.d.pending)-1].paths = elems

	return nil
}

// arrayEnd は、配列の中の行 l から、引用符の外の閉じの `]` より前を返します。閉じが無ければ l をそのまま返し、closed は
// 偽。閉じの後ろに空白でない文字があればエラー。
func arrayEnd(l string) (inner string, closed bool, err error) {
	end := closeAt(l)
	if end < 0 {
		return l, false, nil
	}
	if after := strings.TrimSpace(l[end+1:]); after != "" {
		return "", true, xerrors.Wrapf(errDecl, "配列の閉じの後ろに %q があります", after)
	}

	return l[:end], true, nil
}

// keyValue は `key = "value"` か `key = [...` の行を読みます。配列なら value は `[` の後ろの残り。
func keyValue(l string) (key, value string, isArray bool, err error) {
	if m := scalarRe.FindStringSubmatch(l); m != nil {
		return m[1], m[2], false, nil
	}
	if m := arrayRe.FindStringSubmatch(l); m != nil {
		return m[1], m[2], true, nil
	}

	return "", "", false, xerrors.Wrapf(errDecl, "読めない行 %q", l)
}

// assign は、表 table のキー key に値を置きます。表が持たないキーと、配列とスカラーの取り違えはエラー。
func assign(d *decl, table, key, value string, isArray bool) error {
	want := map[string]map[string]bool{
		"exempt":  {"path": false, "reason": false},
		"pending": {"paths": true, "expires": false, "reason": false},
	}[table]
	arr, ok := want[key]
	if !ok {
		return xerrors.Wrapf(errDecl, "[[%s]] はキー %s を持ちません", table, key)
	}
	if arr != isArray {
		return xerrors.Wrapf(errDecl, "[[%s]] のキー %s の値の形が違います", table, key)
	}
	if table == "exempt" {
		e := &d.exempt[len(d.exempt)-1]
		switch key {
		case "path":
			e.path = value
		case "reason":
			e.reason = value
		}

		return nil
	}
	p := &d.pending[len(d.pending)-1]
	switch key {
	case "expires":
		p.expires = value
	case "reason":
		p.reason = value
	}

	return nil
}

// elements は、配列の `[` と `]` の間の、引用符付きの要素を返します。
func elements(body string) ([]string, error) {
	flat := strings.ReplaceAll(body, "\n", " ")
	if !elementsRe.MatchString(flat) {
		return nil, xerrors.Wrapf(errDecl, "配列の要素を読めません: %q", strings.TrimSpace(flat))
	}
	var out []string
	for _, m := range quotedRe.FindAllStringSubmatch(flat, -1) {
		out = append(out, m[1])
	}

	return out, nil
}

// closeAt は、引用符の外の最初の `]` の位置を返します。無ければ -1。glob の文字クラスの `]` は引用符の中に在る。
func closeAt(l string) int {
	in := false
	for i := 0; i < len(l); i++ {
		switch l[i] {
		case '"':
			in = !in
		case ']':
			if !in {
				return i
			}
		}
	}

	return -1
}

// stripComment は、引用符の外の `#` から行末を除きます。
func stripComment(l string) string {
	in := false
	for i := 0; i < len(l); i++ {
		switch l[i] {
		case '"':
			in = !in
		case '#':
			if !in {
				return l[:i]
			}
		}
	}

	return l
}

// countTables は、表の見出しを行の字面で数え、parseDecl が読んだ表の数と突き合わせます（ADR-0702 決定15）。
func countTables(content string, d decl) error {
	counts := map[string]int{}
	for _, m := range countRe.FindAllStringSubmatch(content, -1) {
		counts[m[1]]++
	}
	if counts["exempt"] != len(d.exempt) || counts["pending"] != len(d.pending) {
		return xerrors.Wrapf(errCount, "見出し exempt %d・pending %d、読んだ表 exempt %d・pending %d",
			counts["exempt"], counts["pending"], len(d.exempt), len(d.pending))
	}

	return nil
}

// checkDecl は、宣言の値の問題を返します。理由が空・path が無いか glob の形でない・期限が無いか読めないか過ぎた・
// 同じ path の2度の宣言。期限は now の UTC の日付と比べ、期限の日の当日までは有効。
func checkDecl(d decl, now time.Time) []string {
	var out []string
	where := func(line int) string { return fmt.Sprintf("%s %d 行目", declFile, line) }
	declared := map[string]int{}
	today := now.UTC().Format(dateLayout)
	for _, e := range d.exempt {
		out = append(out, checkPath(declared, e.line, "免除", e.path)...)
		if strings.TrimSpace(e.reason) == "" {
			out = append(out, where(e.line)+": 免除に reason がありません")
		}
	}
	for _, p := range d.pending {
		if len(p.paths) == 0 {
			out = append(out, where(p.line)+": 未訳の猶予に paths がありません")
		}
		for _, g := range p.paths {
			out = append(out, checkPath(declared, p.line, "未訳の猶予", g)...)
		}
		if strings.TrimSpace(p.reason) == "" {
			out = append(out, where(p.line)+": 未訳の猶予に reason がありません")
		}
		switch _, err := time.Parse(dateLayout, p.expires); {
		case p.expires == "":
			out = append(out, where(p.line)+": 未訳の猶予に expires がありません")
		case err != nil:
			out = append(out, fmt.Sprintf("%s: expires %q を YYYY-MM-DD の日付として読めません", where(p.line), p.expires))
		case p.expires < today:
			out = append(out, fmt.Sprintf("%s: 未訳の猶予の期限 %s を過ぎています（今日 %s）", where(p.line), p.expires, today))
		}
	}

	return out
}

// checkPath は、line 行目の表（種類 kind）の path g の問題を返します。空・glob の形でない・declared に在る（先に宣言
// された）path が問題。2度目でなければ g を declared に加える。
func checkPath(declared map[string]int, line int, kind, g string) []string {
	if g == "" {
		return []string{fmt.Sprintf("%s %d 行目: %sの path が空です", declFile, line, kind)}
	}
	var out []string
	if err := checksdecl.ValidateGlob(g); err != nil {
		out = append(out, fmt.Sprintf("%s %d 行目: %sの path を読めません: %v", declFile, line, kind, err))
	}
	if first, ok := declared[g]; ok {
		return append(out, fmt.Sprintf("%s %d 行目: path %q は %d 行目の表でも宣言されています", declFile, line, g, first))
	}
	declared[g] = line

	return out
}
