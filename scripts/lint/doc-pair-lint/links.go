package main

// 文書のリンクの解決。追跡されたすべての Markdown（正本・訳・免除・猶予）の、リポジトリの中を指すリンクについて、
// 指し先のパスが追跡されたファイルか、追跡されたファイルを持つディレクトリであることと、`.md` を指す `#` の後ろが
// 指し先の見出しのアンカーか明示のアンカーに当たることを照らす。
//
//   - 読むリンクは対の照合と同じ抽出（extract.go）が拾うもの。コードフェンス・inline code・HTML コメントの中は読まない。
//   - 外のリンク（`<scheme>:` で始まるもの、`//` で始まるもの）は照らさない。
//   - パスは参照元のディレクトリからの相対で、`/` で始まるものはリポジトリ直下から。`?` の後ろは見ない。%xx は戻して読む。
//     リポジトリの外へ出る指し先と、追跡されていない指し先（生成物や作業用の tmp/ を含む）は解決しないものとして挙げる。
//   - アンカーは GitHub の見出しのアンカーの作り方に合わせる: 見出しの文字から inline code の ` と、リンクの指し先と、HTML の
//     タグを除き、小文字にし、文字（L）・結合文字（M）・数字（N）・連結の記号（Pc）・`-` 以外を落とし、空白を `-` にする。
//     同じアンカーが2つ目から `-1`・`-2` と続く。生成区間の中の見出しも、描画されるので同じに数える。`<a id="x">` と
//     `<a name="x">` も在るアンカーとして数える。`#` の後ろは小文字にして照らす。
//   - `.md` でないファイルとディレクトリを指す `#` の後ろ（ソースの行の `#L10` など）は照らさない。

import (
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode"
)

var (
	schemeRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)
	// explicitAnchorRe は、HTML の a 要素の id か name の属性です。
	explicitAnchorRe = regexp.MustCompile(`<a\s+[^>]*?\b(?:id|name)\s*=\s*"([^"]+)"`)
	// headingLinkRe は、見出しの文字の中の inline のリンク（画像を含む）。文字だけを残す。
	headingLinkRe = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	htmlTagRe     = regexp.MustCompile(`<[^>]+>`)
)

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

// linkChecker は、文書のリンクを照らすあいだの状態です。anchors は、読んだ `.md` のアンカーの集合の写し。
type linkChecker struct {
	root    string
	tree    tree
	anchors map[string]map[string]bool
	// internal は、照らしたリポジトリの中を指すリンクの数です。
	internal int
}

// checkLinks は、文書 files のリンクの問題と、照らしたリポジトリの中を指すリンクの数を返します。読めなければエラー。
func checkLinks(root string, files, tracked []string) ([]string, int, error) {
	c := linkChecker{root: root, tree: newTree(tracked), anchors: map[string]map[string]bool{}}
	var out []string
	for _, f := range files {
		content, err := readRegular(root, f)
		if err != nil {
			return nil, 0, err
		}
		s := extract(string(content), frontMatterEnd(strings.Split(string(content), "\n")))
		if s.unsettled {
			out = append(out, f+": 参照の定義が定まらないので、リンクを照らせません（リンクの文字かラベルの中の <!-- がコメントの境界を動かします）")

			continue
		}
		for _, r := range s.refs {
			p, err := c.check(f, r)
			if err != nil {
				return nil, 0, err
			}
			if p != "" {
				out = append(out, fmt.Sprintf("%s:%d: リンク %q %s", f, r.line, r.raw, p))
			}
		}
	}

	return out, c.internal, nil
}

// check は、文書 from のリンク r を照らし、問題があればその説明を返します。外のリンクは照らさない。
func (c *linkChecker) check(from string, r ref) (string, error) {
	raw := r.raw
	if schemeRe.MatchString(raw) || strings.HasPrefix(raw, "//") {
		return "", nil
	}
	c.internal++
	target, frag, hasFrag := strings.Cut(raw, "#")
	target, _, _ = strings.Cut(target, "?")
	p, ok := unescape(target)
	if !ok {
		return "の指し先の %xx を戻せません", nil
	}
	dest, ok := resolve(from, p)
	if !ok {
		return "の指し先がリポジトリの外へ出ます", nil
	}
	if !c.tree.files[dest] && !c.tree.dirs[dest] && dest != "" {
		return fmt.Sprintf("の指し先 %s が、追跡されたファイルにもディレクトリにもありません", dest), nil
	}
	if !hasFrag || frag == "" || !c.tree.files[dest] || !strings.HasSuffix(dest, mdSuffix) {
		return "", nil
	}
	f, ok := unescape(frag)
	if !ok {
		return "のアンカーの %xx を戻せません", nil
	}
	set, err := c.anchorsOf(dest)
	if err != nil {
		return "", err
	}
	if !set[strings.ToLower(f)] && !set[f] {
		return fmt.Sprintf("のアンカー #%s が、%s の見出しにも明示のアンカーにもありません", f, dest), nil
	}

	return "", nil
}

// unescape は、s の %xx を戻します。戻せなければ偽。
func unescape(s string) (string, bool) {
	u, err := url.PathUnescape(s)

	return u, err == nil
}

// resolve は、文書 from の中の指し先のパス p を、リポジトリ直下からのパスにします。空なら from 自身。外へ出れば偽。
func resolve(from, p string) (string, bool) {
	var joined string
	switch {
	case p == "":
		return from, true
	case strings.HasPrefix(p, "/"):
		joined = strings.TrimPrefix(path.Clean(p), "/")
		if joined == "" {
			return "", true
		}
	default:
		joined = path.Clean(path.Join(path.Dir(from), p))
	}
	if joined == ".." || strings.HasPrefix(joined, "../") {
		return "", false
	}
	if joined == "." {
		return "", true
	}

	return joined, true
}

// anchorsOf は、文書 f のアンカーの集合を返します（読んだものは写しから）。
func (c *linkChecker) anchorsOf(f string) (map[string]bool, error) {
	if set, ok := c.anchors[f]; ok {
		return set, nil
	}
	content, err := readRegular(c.root, f)
	if err != nil {
		return nil, err
	}
	s := extract(string(content), frontMatterEnd(strings.Split(string(content), "\n")))
	set := headingAnchors(s.headingTexts)
	for _, m := range explicitAnchorRe.FindAllStringSubmatch(string(content), -1) {
		set[m[1]] = true
	}
	c.anchors[f] = set

	return set, nil
}

// headingAnchors は、見出しの文字の並びから、GitHub と同じ作り方のアンカーの集合を返します。
func headingAnchors(texts []string) map[string]bool {
	set := map[string]bool{}
	seen := map[string]int{}
	for _, t := range texts {
		s := slug(t)
		n := seen[s]
		seen[s] = n + 1
		if n == 0 {
			set[s] = true
		} else {
			set[fmt.Sprintf("%s-%d", s, n)] = true
		}
	}

	return set
}

// slug は、見出しの文字 t のアンカーを返します。
func slug(t string) string {
	t = headingLinkRe.ReplaceAllString(t, "$1")
	t = htmlTagRe.ReplaceAllString(t, "")
	t = strings.ReplaceAll(t, "`", "")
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
