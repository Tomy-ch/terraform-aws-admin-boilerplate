package main

// 対で照らす構造を、Markdown から行ごとの状態機械で取り出す。CommonMark のすべては読まない —— 正本と訳を同じ読み方で
// 読むことが要るのであって、描画と同じであることは要らない。
//
//   - コードフェンス: 字下げ（一覧の中を含む）の後ろに ``` か ~~~ を3つ以上置いた行で開き、同じ文字を開き以上の長さで
//     並べただけの行で閉じる。閉じなければ文書の末尾まで。フェンスの中は見出しにもリンクにも印にもならない。
//   - 見出し: 0-3 の字下げの後ろの `#`×1-6 と空白（ATX）と、段落の行の次の `===` / `---`（setext）。
//   - リンク: inline のリンクと画像 `[t](dest "title")`、参照の定義 `[x]: dest`、`<scheme:...>` の autolink、参照の
//     使用 `[t][x]`・`[x][]`（文書の中の定義の指し先に解決して並べる。定義の無いラベルは参照でなく、ただの文字）。
//     参照の使用は1行の中で閉じるものだけを読み、ラベルが行をまたぐものは読まない。
//     inline code の中と HTML コメントの中は読まない。リンクの文字の中のリンク（`[![img](a)](b)`）は外、内の順。
//     `[x]` だけの短縮の参照は、角括弧の地の文と見分けられないので読まない。
//   - HTML コメント: `<!--` から `-->` まで。複数行にまたがってよい。

import (
	"html"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// markerPrefixes は、照らす HTML コメントの中身（前後の空白を除く）の頭。取り除きの印は名前空間ごとに頭が違うので、
// markerRe が形で拾う。
var markerPrefixes = []string{"BEGIN_", "END_", "markdownlint-"}

// markerRe は、取り除きの印（`lib/markers` の形。名前空間はどれでも）の HTML コメントの中身（前後の空白を除く）。2つ目の
// 組は印の語。
var markerRe = regexp.MustCompile(`^[a-z][a-z0-9-]*:(begin|end|line|replace-begin|replace-with|replace-end)(?:[^A-Za-z0-9_-]|$)`)

// isMarker は、HTML コメントの中身 body が、文書のどこにあっても照らす印かを返します。
func isMarker(body string) bool {
	return markerRe.MatchString(body) || slices.ContainsFunc(markerPrefixes, func(p string) bool { return strings.HasPrefix(body, p) })
}

// marker は、HTML コメントの中身 body が照らす印かを返し、replace の区間の中かを進めます。`=` で始まるコメントは、
// replace-with から replace-end までの間でだけ、取り除いた後に戻る行として照らす（`lib/markers` の Strip と同じ）。
func (x *extractor) marker(body string) bool {
	if m := markerRe.FindStringSubmatch(body); m != nil {
		switch m[1] {
		case "replace-with":
			x.inReplace = true
		case "replace-end":
			x.inReplace = false
		}

		return true
	}
	if strings.HasPrefix(body, "=") {
		return x.inReplace
	}

	return isMarker(body)
}

var (
	atxRe      = regexp.MustCompile(`^ {0,3}(#{1,6})(?:[ \t]|$)`)
	setextRe   = regexp.MustCompile(`^ {0,3}(=+|-+)[ \t]*$`)
	openerRe   = regexp.MustCompile("^([ \t]*)(`{3,}|~{3,})(.*)$")
	refDefRe   = regexp.MustCompile(`^ {0,3}\[((?:[^\]\\]|\\.)+)\]:[ \t]*(<[^>]*>|\S+)`)
	autolinkRe = regexp.MustCompile(`^<([A-Za-z][A-Za-z0-9+.-]{1,31}:[^\s<>]*)>`)
	// notParaRe は、次の行の `---` / `===` を setext の下線にしない行の頭（一覧の項目・引用・区切り線・HTML）。
	notParaRe = regexp.MustCompile(`^ {0,3}(?:[-*+][ \t]|\d{1,9}[.)][ \t]|>|<|(?:[-*_][ \t]*){3,}$)`)
	// indentedCodeRe は、字下げのコードの行の頭（空白4つかタブ）です。
	indentedCodeRe = regexp.MustCompile("^(?: {4}|\t)")
	// nestedAtxRe は、引用か一覧の項目の頭の後ろの ATX 見出しです。1つ目の組は `#` の後ろ。
	nestedAtxRe = regexp.MustCompile(`^ {0,3}(?:(?:>[ \t]?|[-*+][ \t]+|\d{1,9}[.)][ \t]+)[ \t]*)+#{1,6}(?:[ \t]+(.*)|[ \t]*$)`)
	// htmlTagOpenRe は、HTML の a か img の開きのタグです。1つ目の組はタグの名前、2つ目は属性の並び。
	htmlTagOpenRe = regexp.MustCompile(`^<(?i:(a|img))(\s[^<>]*)?/?>`)
	// htmlAttrRe は、二重か一重の引用符で囲んだ属性です。属性の名前の前は空白（data-id の id を拾わない）。
	htmlAttrRe = regexp.MustCompile(`(?:^|\s)([A-Za-z][A-Za-z0-9-]*)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'=<>` + "`" + `]+))`)
)

// fence は、コードフェンス1つの info string（前後の空白を除く）と中身の行です。
type fence struct {
	info string
	body string
}

// marker は、印の HTML コメント1つの、`<!--` から `-->` までの字面と、文書の中のバイトの位置です。
type marker struct {
	text       string
	start, end int
	// restore は、replace の区間の `=` の行（取り除いた後に戻る行）であることです。戻る行の本文は正本では英語、訳では日本語に
	// なるので、字面ではなく本文の有無（restoreText・restoreBlank）だけを照らす。
	restore bool
}

// embeddedMarkerRe は、戻る行の本文の中の、`lib/markers` が印として読む形（コメントの記号の後ろの `<名前空間>:<語>`）です。
// 1つ目の組が名前空間。語は `lib/markers` と同じく何でもよい（空も含む）。
var embeddedMarkerRe = regexp.MustCompile(`(?://|#|<!--)[ \t]*([A-Za-z0-9_-]+):[A-Za-z0-9_-]*`)

// restoreText と restoreBlank は、replace の区間の `=` の行を照らす形。本文を持つ行と、空行を戻す行（本文の無い行）を分ける。
const (
	restoreText  = "<!-- = (本文) -->"
	restoreBlank = "<!-- = (空行) -->"
)

// region は、BEGIN_<NAME> の印と、それに続く最初の END_<NAME> の印の間のバイト列です。
type region struct {
	name string
	body string
}

// linkKind は、リンクの書き方です。
type linkKind int

const (
	kindInline linkKind = iota // `[t](dest)` と画像 `![t](dest)`
	kindDef                    // 参照の定義 `[x]: dest`
	kindUse                    // 参照の使用 `[t][x]`・`[x][]`
	kindAuto                   // autolink `<scheme:...>`
	kindHTML                   // HTML の `<a href>`・`<img src>`
)

// ref は、リンク1つの、正規化する前の指し先と、それが在る行の番号（1始まり）と、書き方です。
type ref struct {
	raw  string
	line int
	kind linkKind
}

// structure は、1つの文書から取り出した、対で照らす構造です。
type structure struct {
	headings []string
	// anchorTexts は、アンカーを作る見出しの文字を、文書の中の順に並べたものです（ATX は `#` と閉じの `#` を除いたもの、
	// setext は下線の上の段落の行を空白でつないだもの）。引用と一覧の中の ATX 見出しも含むので、headings とは並びが揃わない。
	anchorTexts []string
	// anchors は、HTML の `<a>` の id と name の属性の値（明示のアンカー）です。
	anchors []string
	fences  []fence
	links   []string
	// refs は、links と同じ並びのリンクの、正規化する前の指し先と行です。
	refs    []ref
	markers []marker
	regions []region
	// unsettled は、参照の定義が読み直しで定まらなかったことです。リンクの並びを信じられない。
	unsettled bool
}

// extractor は、行を読み進めるあいだの状態です。
type extractor struct {
	s structure

	inFence    bool
	fenceChar  byte
	fenceLen   int
	fenceInfo  string
	fenceBody  []string
	inComment  bool
	commentAt  int
	commentBuf strings.Builder
	prevPara   bool
	paraLines  []string
	lineNo     int
	// defs は、この読みで出会った参照の定義（正規化したラベルから指し先へ。同じラベルは最初の定義）。known は、
	// 先の読みで集めた文書全体の定義で、参照の使用はこれに在るラベルだけをリンクとして読む。
	defs       map[string]string
	known      map[string]string
	collecting bool
	// inReplace は、replace-with の印の後ろで、replace-end の印より前にいることです。
	inReplace bool
}

// refLabel は、参照のラベルを照らす形にします（大文字小文字と空白の並びを問わない）。
func refLabel(l string) string {
	return strings.ToLower(strings.Join(strings.Fields(l), " "))
}

// extract は content の skip 行目より後ろ（skip は読み飛ばす頭の行の数）から構造を取り出します。参照の定義は使用より
// 後ろに置けるので、まず定義を集める読みをし、その定義で読み直す。どのラベルを参照とみなすかでコメントの境界が動き、
// 見える定義も動くので、読んだ定義が知っている定義と同じになるまで読み直す。文書の行の数を上限に読み直しても
// 定まらなければ（定義が振動する）、どの読みも信じず unsettled を立てる。
func extract(content string, skip int) structure {
	defs := read(content, skip, nil).defs
	var x extractor
	settled := false
	for range strings.Count(content, "\n") + 2 {
		if defs == nil {
			defs = map[string]string{} // 定義が1つも無くても、解決する読みにする
		}
		x = read(content, skip, defs)
		if maps.Equal(x.defs, defs) {
			settled = true

			break
		}
		defs = x.defs
	}
	x.s.unsettled = !settled

	return x.s
}

// read は、known を文書全体の参照の定義として1度読みます。known が nil なら定義を集める読みで、参照の使用の形を
// ラベルによらず使用として読み飛ばす —— 定義の無いラベルとして `[` の次から読み直すと、リンクの文字の中の `<!--`
// がコメントを開き、後ろの定義を集め損ねる。
func read(content string, skip int, known map[string]string) extractor {
	x := extractor{known: known, collecting: known == nil}
	off := 0
	for i, line := range strings.Split(content, "\n") {
		if i >= skip {
			x.lineNo = i + 1
			x.line(strings.TrimSuffix(line, "\r"), off)
		}
		off += len(line) + 1
	}
	if x.inFence {
		x.s.fences = append(x.s.fences, fence{info: x.fenceInfo, body: strings.Join(x.fenceBody, "\n")})
	}
	nss := markerNamespaces(content, x.s.markers)
	for i := range x.s.markers {
		x.s.markers[i].text = markerText(content, x.s.markers[i], nss)
	}
	x.s.regions = regions(content, x.s.markers)

	return x
}

// line は1行を読みます。off はその行の頭の、文書の中のバイトの位置。
func (x *extractor) line(l string, off int) {
	if x.inFence {
		x.fenceLine(l)

		return
	}
	startedInComment := x.inComment
	if !startedInComment && x.block(l, off) {
		return
	}
	x.scan(l, off, true)
	x.prevPara = strings.TrimSpace(l) != "" && !startedInComment && !x.inComment && !notParaRe.MatchString(l)
	x.paragraph(l, startedInComment || x.inComment)
}

// paragraph は、いまの行 l が段落の行なら、setext の見出しの文字の候補として連ね、そうでなければ連ねたものを捨てます。
// 引用と一覧の中の ATX 見出しは、アンカーの文字としてだけ数える（見出しの階層の並びには入れない）。
// commented は、行がコメントの中で始まるか終わることで、そのときは見出しとして読まない。
func (x *extractor) paragraph(l string, commented bool) {
	if !x.prevPara {
		x.paraLines = nil
		if m := nestedAtxRe.FindStringSubmatch(l); m != nil && !commented {
			x.s.anchorTexts = append(x.s.anchorTexts, atxText(m[1]))
		}

		return
	}
	if len(x.paraLines) == 0 && indentedCodeRe.MatchString(l) {
		x.prevPara = false // 段落の外の字下げ4つの行は字下げのコードで、段落を始めない

		return
	}
	x.paraLines = append(x.paraLines, strings.TrimSpace(l))
}

// fenceLine は、コードフェンスの中の1行 l を読みます。l がフェンスを閉じればフェンスを並べ、閉じなければ中身に足す。
func (x *extractor) fenceLine(l string) {
	if closesFence(l, x.fenceChar, x.fenceLen) {
		x.s.fences = append(x.s.fences, fence{info: x.fenceInfo, body: strings.Join(x.fenceBody, "\n")})
		x.inFence, x.fenceBody = false, nil
		x.prevPara, x.paraLines = false, nil

		return
	}
	x.fenceBody = append(x.fenceBody, l)
}

// block は、コメントの外で始まる1行 l が、フェンスの開き・ATX 見出し・setext の下線・参照の定義のどれかなら、それとして
// 読んで真を返します。どれでもなければ何も変えずに偽を返す。off はその行の頭の、文書の中のバイトの位置。
func (x *extractor) block(l string, off int) bool {
	if m := openerRe.FindStringSubmatch(l); m != nil && (m[2][0] != '`' || !strings.Contains(m[3], "`")) {
		x.inFence, x.fenceChar, x.fenceLen, x.fenceInfo = true, m[2][0], len(m[2]), strings.TrimSpace(m[3])
		x.prevPara, x.paraLines = false, nil

		return true
	}
	if m := atxRe.FindStringSubmatch(l); m != nil {
		x.s.headings = append(x.s.headings, m[1])
		x.s.anchorTexts = append(x.s.anchorTexts, atxText(l[len(m[0]):]))
		x.scan(l, off, true)
		x.prevPara, x.paraLines = false, nil

		return true
	}
	if m := setextRe.FindStringSubmatch(l); m != nil && x.prevPara {
		level := "#"
		if m[1][0] == '-' {
			level = "##"
		}
		x.s.headings = append(x.s.headings, level)
		x.s.anchorTexts = append(x.s.anchorTexts, strings.Join(x.paraLines, " "))
		x.prevPara, x.paraLines = false, nil

		return true
	}
	if m := refDefRe.FindStringSubmatch(l); m != nil {
		x.define(m[1], strings.TrimSuffix(strings.TrimPrefix(m[2], "<"), ">"))
		x.prevPara, x.paraLines = false, nil

		return true
	}

	return false
}

// addLink は、書き方 kind の、正規化する前の指し先 raw のリンクを、いまの行のものとして並べます。
func (x *extractor) addLink(raw string, kind linkKind) {
	x.s.links = append(x.s.links, normalizeDest(raw))
	x.s.refs = append(x.s.refs, ref{raw: raw, line: x.lineNo, kind: kind})
}

// atxText は、ATX 見出しの `#` の後ろの s から、閉じの `#` の並び（前に空白のあるもの）と前後の空白を除いた文字を返します。
func atxText(s string) string {
	t := strings.TrimSpace(s)
	if u := strings.TrimRight(t, "#"); u != t && (u == "" || strings.HasSuffix(u, " ") || strings.HasSuffix(u, "\t")) {
		t = strings.TrimSpace(u)
	}

	return t
}

// define は、参照の定義 label の指し先 dest（正規化する前）をリンクとして並べ、この読みの定義に加えます。同じラベルは最初の
// 定義が勝つ。
func (x *extractor) define(label, dest string) {
	x.addLink(dest, kindDef)
	if x.defs == nil {
		x.defs = map[string]string{}
	}
	if _, dup := x.defs[refLabel(label)]; !dup {
		x.defs[refLabel(label)] = dest
	}
}

// closesFence は、l が文字 c を n 個以上並べただけの（前後の空白を除いて）行かを返します。
func closesFence(l string, c byte, n int) bool {
	t := strings.TrimSpace(l)
	if len(t) < n {
		return false
	}
	for i := 0; i < len(t); i++ {
		if t[i] != c {
			return false
		}
	}

	return true
}

// scan は、1行（またはリンクの文字）の中のリンクと HTML コメントを読みます。comments が偽なら HTML コメントを
// 開かない（リンクの文字の中を読むとき）。off は s の頭の、文書の中のバイトの位置。
func (x *extractor) scan(s string, off int, comments bool) {
	for i := 0; i < len(s); {
		if x.inComment {
			i = x.commentEnd(s, i, off)

			continue
		}
		switch c := s[i]; {
		case c == '\\':
			i += 2
		case c == '`':
			i = skipCode(s, i)
		case comments && strings.HasPrefix(s[i:], "<!--"):
			x.inComment, x.commentAt = true, off+i
			x.commentBuf.Reset()
			i += 4
		case c == '<':
			i = x.htmlOrAutolink(s, i)
		case c == '[' || (c == '!' && i+1 < len(s) && s[i+1] == '['):
			i = x.link(s, i, off)
		default:
			i++
		}
	}
}

// commentEnd は、開いている HTML コメントの続きを s[i] から読み、読み終えた位置を返します。`-->` で閉じれば、中身が
// 照らす印なら印として並べ、閉じの後ろの位置を返す。閉じなければ行の残りを中身に足し、len(s) を返す。off は s の頭の、
// 文書の中のバイトの位置。
func (x *extractor) commentEnd(s string, i, off int) int {
	j := strings.Index(s[i:], "-->")
	if j < 0 {
		x.commentBuf.WriteString(s[i:] + "\n")

		return len(s)
	}
	x.commentBuf.WriteString(s[i : i+j])
	x.inComment = false
	body := strings.TrimSpace(x.commentBuf.String())
	restore := strings.HasPrefix(body, "=") // marker は、replace の区間の外の `=` の行を印にしない
	if x.marker(body) {
		x.s.markers = append(x.s.markers, marker{start: x.commentAt, end: off + i + j + 3, restore: restore})
	}

	return i + j + 3
}

// htmlOrAutolink は、s[i] の `<` が HTML の `<a>` か `<img>` の開きのタグなら、href・src をリンクとして、a の id・name を
// 明示のアンカーとして並べてタグの後ろの位置を返します。そうでなければ autolink として読む。
func (x *extractor) htmlOrAutolink(s string, i int) int {
	m := htmlTagOpenRe.FindStringSubmatch(s[i:])
	if m == nil {
		return x.autolink(s, i)
	}
	tag := strings.ToLower(m[1])
	for _, a := range htmlAttrRe.FindAllStringSubmatch(m[2], -1) {
		name, val := strings.ToLower(a[1]), unescapeAttr(a[2]+a[3]+a[4])
		switch {
		case tag == "a" && name == "href", tag == "img" && name == "src":
			x.addLink(val, kindHTML)
		case tag == "a" && (name == "id" || name == "name"):
			x.s.anchors = append(x.s.anchors, val)
		}
	}

	return i + len(m[0])
}

// charRefRe は、`;` で閉じた文字の参照です。
var charRefRe = regexp.MustCompile(`&(?:#[0-9]+|#[xX][0-9A-Fa-f]+|[A-Za-z][A-Za-z0-9]*);`)

// unescapeAttr は、HTML の属性の値 v の、`;` で閉じた文字の参照だけを戻します（`&copycat` のような閉じない並びは字面のまま）。
func unescapeAttr(v string) string {
	return charRefRe.ReplaceAllStringFunc(v, html.UnescapeString)
}

// autolink は、s[i] の `<` が autolink を開くなら指し先をリンクとして並べてその後ろの位置を、開かなければ i+1 を返します。
func (x *extractor) autolink(s string, i int) int {
	if m := autolinkRe.FindStringSubmatch(s[i:]); m != nil {
		x.addLink(m[1], kindAuto)

		return i + len(m[0])
	}

	return i + 1
}

// link は、s[i] の `[`（または画像の `![`）から inline のリンクか参照の使用を読み、読み終えた位置を返します。リンクの
// 文字の中も読む。off は s の頭の、文書の中のバイトの位置。
func (x *extractor) link(s string, i, off int) int {
	start := i
	if s[i] == '!' {
		start++
	}
	dest, textEnd, end, ok := parseLink(s, start)
	if !ok {
		return x.refUse(s, start, off)
	}
	x.addLink(dest, kindInline)
	x.scan(s[start+1:textEnd], off+start+1, false)

	return end
}

// refUse は、s[start] の `[` から参照の使用を読み、読み終えた位置を返します。定義の無いラベルは参照ではない
// （`map[string][]byte` のような角括弧の地の文）ので、start+1 を返す —— `[` の次から読み直すので、続く `[x](dest)` は
// inline のリンクとして読む。定義を集める読みでは、ラベルによらず使用として読み飛ばす。
func (x *extractor) refUse(s string, start, off int) int {
	label, textEnd, end, ok := parseRefUse(s, start)
	if !ok {
		return start + 1
	}
	dest, defined := x.known[label]
	if !defined && !x.collecting {
		return start + 1
	}
	if defined {
		x.addLink(dest, kindUse)
	}
	x.scan(s[start+1:textEnd], off+start+1, false)

	return end
}

// parseRefUse は、s[open] の `[` から参照の使用 `[t][x]`・`[t][]` を読みます。ラベル（`[]` なら t）、リンクの文字の
// 閉じの `]` の位置、使用の後ろの位置を返します。
func parseRefUse(s string, open int) (label string, textEnd, end int, ok bool) {
	textEnd = matchBracket(s, open)
	if textEnd < 0 || textEnd+1 >= len(s) || s[textEnd+1] != '[' {
		return "", 0, 0, false
	}
	labelEnd := matchBracket(s, textEnd+1)
	if labelEnd < 0 {
		return "", 0, 0, false
	}
	label = s[textEnd+2 : labelEnd]
	if strings.TrimSpace(label) == "" {
		label = s[open+1 : textEnd]
	}

	return refLabel(label), textEnd, labelEnd + 1, true
}

// skipCode は、位置 i で始まるバッククォートの並びが開く inline code span の後ろの位置を返します。同じ長さの閉じが
// 行に無ければ、並びはただの文字で、並びの後ろを返します。
func skipCode(s string, i int) int {
	run := func(at int) int { return len(s[at:]) - len(strings.TrimLeft(s[at:], "`")) }
	n := run(i)
	for j := i + n; j < len(s); {
		if s[j] != '`' {
			j++

			continue
		}
		m := run(j)
		if m == n {
			return j + m
		}
		j += m
	}

	return i + n
}

// parseLink は、s[open] の `[` から inline のリンクを読みます。指し先、リンクの文字の閉じの `]` の位置、リンクの
// 閉じの `)` の後ろの位置を返します。
func parseLink(s string, open int) (dest string, textEnd, end int, ok bool) {
	textEnd = matchBracket(s, open)
	if textEnd < 0 || textEnd+1 >= len(s) || s[textEnd+1] != '(' {
		return "", 0, 0, false
	}
	dest, i, ok := parseDest(s, skipSpaces(s, textEnd+2))
	if !ok {
		return "", 0, 0, false
	}
	i, ok = skipTitle(s, skipSpaces(s, i))
	if !ok || i >= len(s) || s[i] != ')' {
		return "", 0, 0, false
	}

	return dest, textEnd, i + 1, true
}

// parseDest は、s[i] からリンクの指し先（`<...>` か、空白か対応の無い `)` までの並び）を読み、指し先とその後ろの位置を
// 返します。`<` の閉じが無ければ偽。
func parseDest(s string, i int) (dest string, next int, ok bool) {
	if i >= len(s) || s[i] != '<' {
		end := bareDestEnd(s, i)

		return s[i:min(end, len(s))], end, true
	}
	j := strings.IndexByte(s[i:], '>')
	if j < 0 {
		return "", 0, false
	}

	return s[i+1 : i+j], i + j + 1, true
}

// bareDestEnd は、s[i] から始まる `<` で囲まない指し先の後ろの位置（空白か、対応の無い `)` の位置）を返します。`\` は
// 次の1文字を逃がすので、行末の `\` では len(s)+1 を返す。
func bareDestEnd(s string, i int) int {
	depth := 0
	for i < len(s) {
		switch s[i] {
		case '\\':
			i++
		case '(':
			depth++
		case ')':
			if depth == 0 {
				return i
			}
			depth--
		case ' ', '\t':
			return i
		}
		i++
	}

	return i
}

// skipTitle は、s[i] から始まるリンクの title（`"..."`・`'...'`・`(...)`）とその後ろの空白を飛ばした位置を返します。
// title が無ければ i を返す。title の閉じが無ければ偽。
func skipTitle(s string, i int) (int, bool) {
	if i >= len(s) {
		return i, true
	}
	var closeCh byte
	switch s[i] {
	case '"', '\'':
		closeCh = s[i]
	case '(':
		closeCh = ')'
	default:
		return i, true
	}
	j := strings.IndexByte(s[i+1:], closeCh)
	if j < 0 {
		return 0, false
	}

	return skipSpaces(s, i+1+j+1), true
}

// matchBracket は、s[open] の `[` に対応する `]` の位置を返します。逃がした文字と inline code の中は数えません。
// 無ければ -1。
func matchBracket(s string, open int) int {
	depth := 0
	for i := open; i < len(s); {
		switch s[i] {
		case '\\':
			i += 2

			continue
		case '`':
			i = skipCode(s, i)

			continue
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				return i
			}
		}
		i++
	}

	return -1
}

func skipSpaces(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}

	return i
}

// normalizeDest は、指し先から `#` の後ろを除きます（アンカーは diffFragments が別に比べる）。ページの中のアンカーだけの
// 指し先は "#" として残し、件数を保ちます。訳は正本と同じ指し先を持つ（ADR-0701 決定7）ので、*.ja.md は読み替えない。
func normalizeDest(d string) string {
	if i := strings.IndexByte(d, '#'); i >= 0 {
		d = d[:i]
	}
	if d == "" {
		return "#"
	}

	return d
}

// regions は、各 BEGIN_<NAME> の印と、それより後ろの最初の END_<NAME> の印の間のバイト列を返します。対の無い
// BEGIN_ は区間を作りません（印の並びの比較が食い違いを挙げる）。
// markerText は、印 m の照らす字面を返します。replace の区間の `=` の行は、本文の有無だけを表す形にする。
// markerNamespaces は、文書の取り除きの印の名前空間の集合を返します（戻る行は `=` で始まるので数えない）。
func markerNamespaces(content string, ms []marker) map[string]bool {
	nss := map[string]bool{}
	for _, m := range ms {
		body := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(content[m.start:m.end], "<!--"), "-->"))
		if ns, _, ok := strings.Cut(body, ":"); ok && markerRe.MatchString(body) {
			nss[ns] = true
		}
	}

	return nss
}

// embedsMarker は、戻る行の本文 body が、文書の名前空間 nss のどれかの印の形を含むかを返します。取り除く道具は文書に
// 在る名前空間の印を、行のどこにあっても読む。
func embedsMarker(body string, nss map[string]bool) bool {
	for _, m := range embeddedMarkerRe.FindAllStringSubmatch(body, -1) {
		if nss[m[1]] {
			return true
		}
	}

	return false
}

func markerText(content string, m marker, nss map[string]bool) string {
	text := content[m.start:m.end]
	if !m.restore {
		return text
	}
	body := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(text, "<!--"), "-->"))
	// 本文が取り除きの印の形を含めば、取り除く道具はその行を印として読む。字面のまま照らして、ずれを見せる。
	if embedsMarker(body, nss) {
		return text
	}
	if strings.TrimSpace(strings.TrimPrefix(body, "=")) == "" {
		return restoreBlank
	}

	return restoreText
}

func regions(content string, ms []marker) []region {
	var out []region
	for i, m := range ms {
		name, ok := markerName(m.text, "BEGIN_")
		if !ok {
			continue
		}
		for _, e := range ms[i+1:] {
			if n, ok := markerName(e.text, "END_"); ok && n == name {
				out = append(out, region{name: name, body: content[m.end:e.start]})

				break
			}
		}
	}

	return out
}

// markerName は、印の字面 text の中身が prefix で始まるなら、prefix の後ろの最初の語を返します。
func markerName(text, prefix string) (string, bool) {
	body := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(text, "<!--"), "-->"))
	rest, ok := strings.CutPrefix(body, prefix)
	if !ok {
		return "", false
	}
	f := strings.Fields(rest)
	if len(f) == 0 {
		return "", true
	}

	return f[0], true
}
