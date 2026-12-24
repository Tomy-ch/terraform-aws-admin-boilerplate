package main

import (
	"fmt"
	"path"
	"strings"
	"unicode/utf8"
)

// maxShown は、食い違いの説明に載せる値の最大の文字数。
const maxShown = 80

// checkPair は、対 p の問題を返します。どちらかを読めなければエラー。
func checkPair(root string, p pair) ([]string, error) {
	doc, err := readRegular(root, p.doc)
	if err != nil {
		return nil, err
	}
	ja, err := readRegular(root, p.ja)
	if err != nil {
		return nil, err
	}

	return comparePair(p, string(doc), string(ja)), nil
}

// comparePair は、正本 doc と訳 ja の中身を照らした問題を、訳のパスを頭に付けて返します。
func comparePair(p pair, doc, ja string) []string {
	var out []string
	add := func(format string, args ...any) {
		out = append(out, p.ja+": "+fmt.Sprintf(format, args...))
	}
	jaLines := strings.Split(strings.TrimPrefix(ja, "\xef\xbb\xbf"), "\n")
	if strings.TrimSpace(jaLines[0]) == "---" {
		add("訳が front matter（頭の --- の行）を持ちます。訳は front matter を持ちません")
	}
	skipJa, problem := noteEnd(jaLines, path.Base(p.doc))
	if problem != "" {
		add("%s", problem)
	}

	a := extract(doc, frontMatterEnd(strings.Split(doc, "\n")))
	b := extract(ja, skipJa)
	unsettled := false
	for _, side := range []struct {
		name string
		s    structure
	}{{"正本", a}, {"訳", b}} {
		if side.s.unsettled {
			add("%sの参照の定義が定まりません（リンクの文字かラベルの中の <!-- がコメントの境界を動かします）", side.name)
			unsettled = true
		}
	}
	// 定まらない読みの構造は、読み直しの回数で変わる。比べても意味が無いので、定まらないことだけを挙げる。
	if unsettled {
		return out
	}

	if s := diffSeq("見出しの階層の並び", a.headings, b.headings); s != "" {
		add("%s", s)
	}
	if s := diffSeq("コードフェンスの info string の並び", pluck(a.fences, func(f fence) string { return f.info }), pluck(b.fences, func(f fence) string { return f.info })); s != "" {
		add("%s", s)
	} else {
		for i := range a.fences {
			if s := diffLines(fmt.Sprintf("%d 番目のコードフェンスの中身", i+1), a.fences[i].body, b.fences[i].body); s != "" {
				add("%s", s)

				break
			}
		}
	}
	if s := diffSeq("リンクの指し先の並び", a.links, b.links); s != "" {
		add("%s", s)
	}
	if s := diffSeq("印の HTML コメントの並び", pluck(a.markers, func(m marker) string { return m.text }), pluck(b.markers, func(m marker) string { return m.text })); s != "" {
		add("%s", s)
	}
	if s := diffSeq("生成区間の名前の並び", pluck(a.regions, func(r region) string { return r.name }), pluck(b.regions, func(r region) string { return r.name })); s != "" {
		add("%s", s)
	} else {
		for i := range a.regions {
			if s := diffLines(fmt.Sprintf("生成区間 %s の中身", a.regions[i].name), a.regions[i].body, b.regions[i].body); s != "" {
				add("%s", s)
			}
		}
	}

	return out
}

// frontMatterEnd は、頭の行が `---` なら、次の `---` か `...` の行までの行の数を返します。無ければ 0。
func frontMatterEnd(lines []string) int {
	if len(lines) == 0 || strings.TrimSpace(strings.TrimPrefix(lines[0], "\xef\xbb\xbf")) != "---" {
		return 0
	}
	for i := 1; i < len(lines); i++ {
		if t := strings.TrimSpace(lines[i]); t == "---" || t == "..." {
			return i + 1
		}
	}

	return 0
}

// noteEnd は、訳の頭の注記（最初の空でない行から続く `>` の行）の後ろの行の番号（0始まり）を返します。注記が無いか、
// 正本の名前 base を名指さなければ、その説明を返し、番号は 0。
func noteEnd(lines []string, base string) (int, string) {
	first := -1
	for i, l := range lines {
		if strings.TrimSpace(l) != "" {
			first = i

			break
		}
	}
	if first < 0 || !isQuote(lines[first]) {
		return 0, fmt.Sprintf("訳の最初の空でない行が、正本 %s を名指す引用（> で始まる注記）ではありません", base)
	}
	if !namesFile(lines[first], base) {
		return 0, fmt.Sprintf("訳の頭の注記が正本の名前 %s を名指しません", base)
	}
	end := first
	for end < len(lines) && isQuote(lines[end]) {
		end++
	}

	return end, ""
}

func isQuote(l string) bool {
	t := strings.TrimLeft(l, " ")

	return len(l)-len(t) <= 3 && strings.HasPrefix(t, ">")
}

// namesFile は、line が base を、前後をファイル名の文字に挟まれずに含むかを返します。
func namesFile(line, base string) bool {
	for i := 0; ; {
		j := strings.Index(line[i:], base)
		if j < 0 {
			return false
		}
		start, end := i+j, i+j+len(base)
		before, _ := utf8.DecodeLastRuneInString(line[:start])
		after, _ := utf8.DecodeRuneInString(line[end:])
		next, _ := utf8.DecodeRuneInString(line[min(end+1, len(line)):])
		if !nameRune(before) && (!nameRune(after) || (after == '.' && !nameRune(next))) {
			return true
		}
		i = start + 1
	}
}

func nameRune(r rune) bool {
	return r == '_' || r == '-' || r == '.' || r == '/' ||
		('a' <= r && r <= 'z') || ('A' <= r && r <= 'Z') || ('0' <= r && r <= '9')
}

// pluck は、xs の各要素から f で取り出した文字列を並べます。
func pluck[T any](xs []T, f func(T) string) []string {
	out := make([]string, len(xs))
	for i, x := range xs {
		out[i] = f(x)
	}

	return out
}

// diffSeq は、正本の並び a と訳の並び b が食い違えば、最初に食い違う位置と両方の値を述べます。同じなら空。
func diffSeq(what string, a, b []string) string {
	for i := 0; i < max(len(a), len(b)); i++ {
		if i < len(a) && i < len(b) && a[i] == b[i] {
			continue
		}

		return fmt.Sprintf("%sが食い違います（正本 %d 件・訳 %d 件、%d 番目: 正本 %s / 訳 %s）",
			what, len(a), len(b), i+1, shown(a, i), shown(b, i))
	}

	return ""
}

// diffLines は、正本の中身 a と訳の中身 b が食い違えば、最初に食い違う行と両方の行を述べます。同じなら空。
func diffLines(what, a, b string) string {
	if a == b {
		return ""
	}
	la, lb := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := 0; i < max(len(la), len(lb)); i++ {
		if i < len(la) && i < len(lb) && la[i] == lb[i] {
			continue
		}

		return fmt.Sprintf("%sが食い違います（%d 行目: 正本 %s / 訳 %s）", what, i+1, shown(la, i), shown(lb, i))
	}

	return what + "が食い違います"
}

// shown は、xs[i] を引用符で囲んで、長ければ切って返します。無ければ「（無し）」。
func shown(xs []string, i int) string {
	if i >= len(xs) {
		return "（無し）"
	}
	s := xs[i]
	if utf8.RuneCountInString(s) > maxShown {
		s = string([]rune(s)[:maxShown]) + "…"
	}

	return fmt.Sprintf("%q", s)
}
