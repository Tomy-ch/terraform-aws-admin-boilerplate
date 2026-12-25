package main

// 文書のリンクの解決。追跡されたすべての Markdown（正本・訳・免除・猶予）の、リポジトリの中を指すリンクについて、
// 指し先のパスが追跡されたファイルか、追跡されたファイルを持つディレクトリであることと、`.md`（とディレクトリの
// README.md）を指す `#` の後ろが、指し先の見出しのアンカーか明示のアンカーに当たることを照らす。
//
//   - 読むリンクは対の照合と同じ抽出（extract.go）が拾うもの: inline のリンクと画像、参照の定義と使用、autolink、
//     HTML の `<a href>` と `<img src>`。コードフェンス・inline code・HTML コメントの中は読まない。抽出の件数は、
//     文書ごとに素朴な数え（naiveLinkCount）と突き合わせ、食い違えば終了コード 2（ADR-0702 決定15）。
//   - 外のリンク（`<scheme>:` で始まるもの、`//` で始まるもの）は照らさない。
//   - パスは参照元のディレクトリからの相対で、`/` で始まるものはリポジトリ直下から。`?` の後ろは見ない。CommonMark の
//     バックスラッシュの逃がしを外し、`/` で区切った段ごとに %xx を戻す（戻した段が `/` を含めば挙げる）。リポジトリの
//     外へ出る指し先と、追跡されていない指し先（`tmp/` や追跡しない生成物）は解決しないものとして挙げる。末尾が `/` なら
//     ディレクトリだけに当たる。
//   - アンカーは GitHub の見出しのアンカーの作り方に合わせる（plainHeading・slug・headingAnchors）。生成区間の中の
//     見出しも、描画されるので同じに数える。`#` の後ろは、そのままか小文字にして照らす。
//   - `.md` でないファイル（ソースの行の `#L10` など）を指す `#` の後ろは照らさない。

import (
	"fmt"
	"html"
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode"
)

var (
	schemeRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)
	// 見出しの文字から描画される文字を取り出す置き換え（plainText）。順に当てる。
	commentRe    = regexp.MustCompile(`<!--.*?-->`)
	imageRe      = regexp.MustCompile(`!\[[^\]]*\](?:\([^)]*\)|\[[^\]]*\])`)
	inlineLinkRe = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	refUseRe     = regexp.MustCompile(`\[([^\]]*)\]\[[^\]]*\]`)
	autoLinkRe   = regexp.MustCompile(`<([A-Za-z][A-Za-z0-9+.-]{1,31}:[^\s<>]*)>`)
	htmlTagRe    = regexp.MustCompile(`</?[A-Za-z][A-Za-z0-9-]*(?:\s[^<>]*)?/?>`)
	strongRe     = regexp.MustCompile(`(\*\*|__)(\S(?:.*?\S)?)(\*\*|__)`)
	emRe         = regexp.MustCompile(`(^|[^\p{L}\p{N}])[*_](\S(?:.*?\S)?)[*_]([^\p{L}\p{N}]|$)`)
	escapeRe     = regexp.MustCompile("\\\\([!-/:-@\\[-`{-~])")
	// escapedRunes は逃がした記号（`\*` など）を Unicode の私用領域の文字へ写し、置き換えの外に置きます。restoredRunes は
	// その文字を記号へ、restoredEscapes は逃がしのバックスラッシュごと戻します（plainText が改めて読む）。本文に私用領域の
	// U+E001-U+E008 がそのまま書かれた見出しは読み違える（文書にそれを書くことは無いものとする）。
	escapedRunes, restoredRunes, restoredEscapes = escapeReplacers("*_[]<>`!")
)

// escapeReplacers は、記号の並び syms のそれぞれを、逃がした形（`\` と記号）と私用領域の文字（U+E001 から順）の間で
// 写す3つの置き換えを返します: 逃がした形から私用領域へ、私用領域から記号へ、私用領域から逃がした形へ。
func escapeReplacers(syms string) (escaped, restored, restoredEscaped *strings.Replacer) {
	toMark := make([]string, 0, 2*len(syms))
	toSym := make([]string, 0, 2*len(syms))
	toEsc := make([]string, 0, 2*len(syms))
	next := ''
	for _, r := range syms {
		mark := string(next)
		next++
		toMark = append(toMark, `\`+string(r), mark)
		toSym = append(toSym, mark, string(r))
		toEsc = append(toEsc, mark, `\`+string(r))
	}

	return strings.NewReplacer(toMark...), strings.NewReplacer(toSym...), strings.NewReplacer(toEsc...)
}

// tree は、追跡されたファイルと、それを持つディレクトリの集合です。
type tree struct {
	files map[string]bool
	dirs  map[string]bool
}

func newTree(tracked []string) tree {
	t := tree{files: make(map[string]bool, len(tracked)), dirs: map[string]bool{}}
	for _, f := range tracked {
		t.files[f] = true
		for d := path.Dir(f); d != "." && !t.dirs[d]; d = path.Dir(d) {
			t.dirs[d] = true
		}
	}

	return t
}

// linkChecker は、文書のリンクを照らすあいだの状態です。anchors は、読んだ `.md` のアンカーの写し。
type linkChecker struct {
	root    string
	tree    tree
	anchors map[string]anchorSet
	// internal は照らしたリポジトリの中を指すリンクの数、pathLinks はそのうちパスを持つ使用（参照の定義と、同じ文書の中の
	// アンカーだけのものを除く）の数です。0件の番兵は pathLinks で見る。
	internal, pathLinks int
}

// linkResult は、checkLinks の結果です。
type linkResult struct {
	findings []string
	// miscounts は、抽出の件数が素朴な数えと食い違った文書の説明です（終了コード 2）。
	miscounts           []string
	internal, pathLinks int
}

// checkLinks は、文書 files のリンクを照らします。読めなければエラー。
func checkLinks(root string, files, tracked []string) (linkResult, error) {
	c := linkChecker{root: root, tree: newTree(tracked), anchors: map[string]anchorSet{}}
	var r linkResult
	for _, f := range files {
		content, err := readRegular(root, f)
		if err != nil {
			return linkResult{}, err
		}
		skip := frontMatterEnd(strings.Split(string(content), "\n"))
		s := extract(string(content), skip)
		if s.unsettled {
			r.findings = append(r.findings, f+": 参照の定義が定まらないので、リンクを照らせません（リンクの文字かラベルの中の <!-- がコメントの境界を動かします）")

			continue
		}
		if got, want := extractedCount(s), naiveLinkCount(string(content), skip); got != want {
			r.miscounts = append(r.miscounts, fmt.Sprintf("%s: 抽出したリンクの数 %d が、素朴な数え（`](` と参照の定義の形の行と href・src）%d と食い違います", f, got, want))

			continue
		}
		for _, l := range s.refs {
			p, err := c.check(f, l)
			if err != nil {
				return linkResult{}, err
			}
			if p != "" {
				r.findings = append(r.findings, fmt.Sprintf("%s:%d: リンク %q %s", f, l.line, l.raw, p))
			}
		}
	}
	r.internal, r.pathLinks = c.internal, c.pathLinks

	return r, nil
}

// check は、文書 from のリンク l を照らし、問題があればその説明を返します。外のリンクは照らさない。
func (c *linkChecker) check(from string, l ref) (string, error) {
	raw := l.raw
	if schemeRe.MatchString(raw) || strings.HasPrefix(raw, "//") {
		return "", nil
	}
	c.internal++
	target, frag, hasFrag := strings.Cut(raw, "#")
	target, _, _ = strings.Cut(target, "?")
	if target != "" && l.kind != kindDef {
		c.pathLinks++
	}
	p, problem := unescapePath(escapeRe.ReplaceAllString(target, "$1"))
	if problem != "" {
		return problem, nil
	}
	dest, ok := resolve(from, p)
	if !ok {
		return "の指し先がリポジトリの外へ出ます", nil
	}
	isDir := c.tree.dirs[dest] || dest == ""
	switch {
	case strings.HasSuffix(p, "/") && !isDir:
		return fmt.Sprintf("の指し先 %q は末尾が / ですが、追跡されたファイルを持つディレクトリではありません", dest), nil
	case !c.tree.files[dest] && !isDir:
		return fmt.Sprintf("の指し先 %q が、追跡されたファイルにもディレクトリにもありません", dest), nil
	}
	anchorFile := dest
	if isDir {
		anchorFile = path.Join(dest, "README.md")
	}
	if !hasFrag || frag == "" || !c.tree.files[anchorFile] || !strings.HasSuffix(anchorFile, mdSuffix) {
		return "", nil
	}
	f, ok := unescape(frag)
	if !ok {
		return "のアンカーの %xx を戻せません", nil
	}
	set, err := c.anchorsOf(anchorFile)
	if err != nil {
		return "", err
	}
	if _, ok := set.find(f); !ok {
		return fmt.Sprintf("のアンカー %q が、%q の見出しにも明示のアンカーにもありません", "#"+f, anchorFile), nil
	}

	return "", nil
}

// unescape は、s の %xx を戻します。戻せなければ偽。
func unescape(s string) (string, bool) {
	u, err := url.PathUnescape(s)

	return u, err == nil
}

// unescapePath は、指し先のパス p を `/` で区切った段ごとに %xx を戻します。戻せないか、戻した段が `/` を含めば、その説明を返す。
func unescapePath(p string) (string, string) {
	segs := strings.Split(p, "/")
	for i, s := range segs {
		u, ok := unescape(s)
		if !ok {
			return "", "の指し先の %xx を戻せません"
		}
		if strings.Contains(u, "/") {
			return "", "の指し先の段が %2F（/）を含みます。区切りは / で書きます"
		}
		segs[i] = u
	}

	return strings.Join(segs, "/"), ""
}

// resolve は、文書 from の中の指し先のパス p を、リポジトリ直下からのパスにします。空なら from 自身、直下なら空。
// `..` が直下より上へ出れば偽（`/` で始まるものも同じ）。
func resolve(from, p string) (string, bool) {
	if p == "" {
		return from, true
	}
	base := path.Dir(from)
	if strings.HasPrefix(p, "/") {
		base = "."
	}
	joined := path.Join(base, strings.TrimLeft(p, "/"))
	if joined == ".." || strings.HasPrefix(joined, "../") {
		return "", false
	}
	if joined == "." {
		return "", true
	}

	return joined, true
}

// anchorSet は、文書のアンカーから、それを持つ場所（見出しの位置 "h<n>" か、明示のアンカー "id:<値>"）への写しです。
type anchorSet map[string]string

// find は、`#` の後ろ f を、そのままか小文字にして引き、持つ場所を返します。
func (a anchorSet) find(f string) (string, bool) {
	if at, ok := a[f]; ok {
		return at, true
	}
	at, ok := a[strings.ToLower(f)]

	return at, ok
}

// anchorsOf は、文書 f のアンカーを返します（読んだものは写しから）。
func (c *linkChecker) anchorsOf(f string) (anchorSet, error) {
	if set, ok := c.anchors[f]; ok {
		return set, nil
	}
	content, err := readRegular(c.root, f)
	if err != nil {
		return nil, err
	}
	set := structureAnchors(extract(string(content), frontMatterEnd(strings.Split(string(content), "\n"))))
	c.anchors[f] = set

	return set, nil
}

// structureAnchors は、文書の構造 s の見出しと明示のアンカーから、アンカーの写しを作ります。
func structureAnchors(s structure) anchorSet {
	set := headingAnchors(s.anchorTexts)
	for _, a := range s.anchors {
		if _, dup := set[a]; !dup {
			set[a] = "id:" + a
		}
	}

	return set
}

// headingAnchors は、見出しの文字の並びから、GitHub と同じ作り方のアンカーを作り、見出しの位置（"h<n>"、0始まり）へ写します。
// 同じアンカーは2つ目から `-1`・`-2` と続き、続けた名前が既に在れば番号を進める（`A`・`A-1`・`A` は a・a-1・a-2。
// `Dup`・`Dup`・`Dup-1` は dup・dup-1・dup-1-1）。
func headingAnchors(texts []string) anchorSet {
	set := anchorSet{}
	seen := map[string]int{}
	for i, t := range texts {
		base := slug(plainHeading(t))
		id := base
		for {
			if _, taken := set[id]; !taken {
				break
			}
			seen[base]++
			id = fmt.Sprintf("%s-%d", base, seen[base])
		}
		set[id] = fmt.Sprintf("h%d", i)
	}

	return set
}

// plainHeading は、見出しの Markdown の文字 t から、描画される文字を取り出します。inline code の中は字面のまま残し、
// その外は plainText で読む。
func plainHeading(t string) string {
	// リンクの文字に inline code を含む見出し（[`API`](x.md)）は、先にリンクを文字だけにしてから code を分ける。
	// リンクの置き換えは inline code を印に退避してから当て、code の字面を保つ。
	if inlineLinkOutsideCode(t) {
		hidden, spans := hideCodeSpans(escapedRunes.Replace(t))
		hidden = imageRe.ReplaceAllString(hidden, "")
		hidden = inlineLinkRe.ReplaceAllString(hidden, "$1")
		hidden = refUseRe.ReplaceAllString(hidden, "$1")
		t = restoredEscapes.Replace(showCodeSpans(hidden, spans))
	}

	return plainCode(t)
}

// codeMark は、hideCodeSpans が inline code を退避する印の書式です。
const codeMark = "\ue010%d\ue011"

// hideCodeSpans は、t の inline code を印（私用領域の U+E010 と番号と U+E011）に置き換え、置き換えた code を返します。
func hideCodeSpans(t string) (string, []string) {
	var b strings.Builder
	var spans []string
	last := 0
	for i := 0; i < len(t); {
		if t[i] != '`' {
			i++

			continue
		}
		end := skipCode(t, i)
		run := len(t[i:]) - len(strings.TrimLeft(t[i:], "`"))
		if end == i+run {
			i = end

			continue
		}
		b.WriteString(t[last:i])
		fmt.Fprintf(&b, codeMark, len(spans))
		spans = append(spans, t[i:end])
		last, i = end, end
	}
	b.WriteString(t[last:])

	return b.String(), spans
}

// showCodeSpans は、hideCodeSpans の印を、置き換えた code に戻します。
func showCodeSpans(t string, spans []string) string {
	for i, s := range spans {
		t = strings.Replace(t, fmt.Sprintf(codeMark, i), s, 1)
	}

	return t
}

// plainCode は、見出しの文字 t の inline code の中を字面のまま残し、その外を plainText で読みます。
func plainCode(t string) string {
	var b strings.Builder
	last := 0
	for i := 0; i < len(t); {
		if t[i] == '\\' {
			i += 2

			continue
		}
		if t[i] != '`' {
			i++

			continue
		}
		end := skipCode(t, i)
		run := len(t[i:]) - len(strings.TrimLeft(t[i:], "`"))
		if end == i+run {
			i = end // 閉じの無いバッククォートの並びは、ただの文字

			continue
		}
		b.WriteString(plainText(t[last:i]))
		b.WriteString(strings.TrimSpace(t[i+run : end-run]))
		last, i = end, end
	}
	b.WriteString(plainText(t[last:]))

	return b.String()
}

// inlineLinkOutsideCode は、見出しの文字 t の inline code の外に `](` か `][` があるかを返します。
func inlineLinkOutsideCode(t string) bool {
	for i := 0; i < len(t); {
		switch {
		case t[i] == '\\':
			i += 2
		case t[i] == '`':
			i = skipCode(t, i)
		case strings.HasPrefix(t[i:], "](") || strings.HasPrefix(t[i:], "]["):
			return true
		default:
			i++
		}
	}

	return false
}

// plainText は、inline code の外の文字 t から描画される文字を取り出します: HTML コメント・画像・タグを落とし、リンクと
// 参照の使用は文字だけ、autolink は中身だけを残し、強調の記号とバックスラッシュの逃がしを外し、文字の参照（`&amp;` など）を戻す。
func plainText(t string) string {
	// 逃がした記号は、強調やリンクやタグの記号として読まないよう、私用領域の文字に置き換えておき、最後に戻す。
	t = escapeRe.ReplaceAllString(escapedRunes.Replace(t), "$1")
	t = commentRe.ReplaceAllString(t, "")
	t = imageRe.ReplaceAllString(t, "")
	t = inlineLinkRe.ReplaceAllString(t, "$1")
	t = refUseRe.ReplaceAllString(t, "$1")
	t = autoLinkRe.ReplaceAllString(t, "$1")
	t = htmlTagRe.ReplaceAllString(t, "")
	for prev := ""; prev != t; {
		prev = t
		t = strongRe.ReplaceAllString(t, "$2")
		t = emRe.ReplaceAllString(t, "$1$2$3")
	}

	return html.UnescapeString(restoredRunes.Replace(t))
}

// slug は、描画される見出しの文字 t のアンカーです: 小文字にし、文字・結合文字・数字・連結の記号・`-` 以外を落とし、空白を `-` にする。
func slug(t string) string {
	t = strings.ToLower(strings.TrimSpace(t))
	var b strings.Builder
	for _, r := range t {
		switch {
		case r == ' ':
			b.WriteRune('-')
		case r == '-' || unicode.In(r, unicode.L, unicode.M, unicode.N, unicode.Pc):
			b.WriteRune(r)
		}
	}

	return b.String()
}

// extractedCount は、抽出したリンクのうち、素朴な数えが数える形（inline のリンクと画像、参照の定義、HTML の href・src）の数です。
func extractedCount(s structure) int {
	n := 0
	for _, r := range s.refs {
		if r.kind != kindUse && r.kind != kindAuto {
			n++
		}
	}

	return n
}

var (
	naiveFenceRe = regexp.MustCompile("^\\s*(```+|~~~+)")
	naiveDefRe   = regexp.MustCompile(`^ {0,3}\[[^\]]+\]:`)
	naiveTagRe   = regexp.MustCompile(`(?i)<(a|img)(\s[^<>]*)>`)
	naiveHrefRe  = regexp.MustCompile(`(?i)\shref\s*=`)
	naiveSrcRe   = regexp.MustCompile(`(?i)\ssrc\s*=`)
	naiveCodeRe  = regexp.MustCompile("`+[^`]*`+")
	// naiveTitleRe は、リンクの指し先の後ろの title（`"..."`・`'...'`）と閉じの `)`。title の中の `](` を数えないよう、先に除く。
	// 指し先に続くものだけを title とする（地の文の引用符の中のリンクを消さない）。
	naiveTitleRe = regexp.MustCompile(`(\]\([^\s()]*)\s+(?:"[^"]*"|'[^']*')\s*\)`)
)

// naiveLinkCount は、抽出とは別の素朴な読みで、文書 content（skip 行目より後ろ）のリンクを数えます: コードフェンスの中・
// HTML コメントの中・inline code を除いた行の `](` の数と、参照の定義の形の行の数と、a の href・img の src の数。
// 抽出の件数（extractedCount）と食い違えば、抽出がリンクを取りこぼしたか、余計に拾っている。
func naiveLinkCount(content string, skip int) int {
	n := 0
	fence := ""
	inComment := false
	for i, l := range strings.Split(content, "\n") {
		if i < skip {
			continue
		}
		if fence != "" {
			if t := strings.TrimSpace(l); strings.HasPrefix(t, fence) && strings.Trim(t, fence[:1]) == "" {
				fence = ""
			}

			continue
		}
		if m := naiveFenceRe.FindStringSubmatch(l); m != nil && !inComment {
			fence = m[1]

			continue
		}
		// inline code の中の `<!--` はコメントを開かないので、先に inline code を除いてからコメントを除く。
		var v string
		v, inComment = outsideComments(naiveCodeRe.ReplaceAllString(l, ""), inComment)
		v = naiveTitleRe.ReplaceAllString(v, "$1)")
		n += strings.Count(v, "](") + naiveAttrCount(v)
		if naiveDefRe.MatchString(v) {
			n++
		}
	}

	return n
}

// naiveAttrCount は、行 v の a の href と img の src の属性の数です。
func naiveAttrCount(v string) int {
	n := 0
	for _, m := range naiveTagRe.FindAllStringSubmatch(v, -1) {
		re := naiveHrefRe
		if strings.EqualFold(m[1], "img") {
			re = naiveSrcRe
		}
		n += len(re.FindAllString(m[2], -1))
	}

	return n
}

// outsideComments は、行 l のうち HTML コメントの外の部分をつないで返し、行の終わりでコメントの中にいるかを返します。
// inComment は、行の頭でコメントの中にいること。
func outsideComments(l string, inComment bool) (string, bool) {
	var b strings.Builder
	for rest := l; rest != ""; {
		if inComment {
			j := strings.Index(rest, "-->")
			if j < 0 {
				return b.String(), true
			}
			inComment, rest = false, rest[j+3:]

			continue
		}
		j := strings.Index(rest, "<!--")
		if j < 0 {
			b.WriteString(rest)

			break
		}
		b.WriteString(rest[:j])
		inComment, rest = true, rest[j+4:]
	}

	return b.String(), inComment
}
