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
	var d decl
	table := ""
	seen := map[string]bool{}
	var arrayKey string
	var arrayLine int
	var arrayBody strings.Builder

	for i, raw := range strings.Split(string(content), "\n") {
		n := i + 1
		l := strings.TrimSpace(stripComment(raw))
		if arrayKey != "" {
			end := closeAt(l)
			if end < 0 {
				arrayBody.WriteString(l + "\n")

				continue
			}
			arrayBody.WriteString(l[:end])
			if after := strings.TrimSpace(l[end+1:]); after != "" {
				return decl{}, xerrors.Wrapf(errDecl, "%d 行目: 配列の閉じの後ろに %q があります", n, after)
			}
			elems, err := elements(arrayBody.String())
			if err != nil {
				return decl{}, xerrors.Wrapf(err, "%d 行目で開いた配列", arrayLine)
			}
			d.pending[len(d.pending)-1].paths = elems
			arrayKey = ""

			continue
		}
		if l == "" {
			continue
		}
		if m := headerRe.FindStringSubmatch(l); m != nil {
			table = m[1]
			seen = map[string]bool{}
			if table == "exempt" {
				d.exempt = append(d.exempt, exemptEntry{line: n})
			} else {
				d.pending = append(d.pending, pendingEntry{line: n})
			}

			continue
		}
		key, value, isArray, err := keyValue(l)
		if err != nil {
			return decl{}, xerrors.Wrapf(err, "%d 行目", n)
		}
		if table == "" {
			return decl{}, xerrors.Wrapf(errDecl, "%d 行目: 表の見出しより前にキー %s があります", n, key)
		}
		if seen[key] {
			return decl{}, xerrors.Wrapf(errDecl, "%d 行目: キー %s が同じ表に2度あります", n, key)
		}
		seen[key] = true
		if err := assign(&d, table, key, value, isArray); err != nil {
			return decl{}, xerrors.Wrapf(err, "%d 行目", n)
		}
		if isArray {
			end := closeAt(value)
			if end < 0 {
				arrayKey, arrayLine = key, n
				arrayBody.Reset()
				arrayBody.WriteString(value + "\n")

				continue
			}
			if after := strings.TrimSpace(value[end+1:]); after != "" {
				return decl{}, xerrors.Wrapf(errDecl, "%d 行目: 配列の閉じの後ろに %q があります", n, after)
			}
			elems, err := elements(value[:end])
			if err != nil {
				return decl{}, xerrors.Wrapf(err, "%d 行目", n)
			}
			d.pending[len(d.pending)-1].paths = elems
		}
	}
	if arrayKey != "" {
		return decl{}, xerrors.Wrapf(errDecl, "%d 行目で開いた配列が閉じていません", arrayLine)
	}

	return d, nil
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
	checkPath := func(line int, kind, g string) {
		if g == "" {
			out = append(out, fmt.Sprintf("%s: %sの path が空です", where(line), kind))

			return
		}
		if err := checksdecl.ValidateGlob(g); err != nil {
			out = append(out, fmt.Sprintf("%s: %sの path を読めません: %v", where(line), kind, err))
		}
		if first, ok := declared[g]; ok {
			out = append(out, fmt.Sprintf("%s: path %q は %d 行目の表でも宣言されています", where(line), g, first))

			return
		}
		declared[g] = line
	}
	today := now.UTC().Format(dateLayout)
	for _, e := range d.exempt {
		checkPath(e.line, "免除", e.path)
		if strings.TrimSpace(e.reason) == "" {
			out = append(out, where(e.line)+": 免除に reason がありません")
		}
	}
	for _, p := range d.pending {
		if len(p.paths) == 0 {
			out = append(out, where(p.line)+": 未訳の猶予に paths がありません")
		}
		for _, g := range p.paths {
			checkPath(p.line, "未訳の猶予", g)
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
