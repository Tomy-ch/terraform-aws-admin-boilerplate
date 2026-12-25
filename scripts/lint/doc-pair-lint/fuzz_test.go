package main

import (
	"strings"
	"testing"
)

// FuzzExtractLinks は、文書の読み手（extract・naiveLinkCount）が任意の入力で panic せずに返り、リンクの行の番号が入力の
// 行の中にあり、件数が負にならないことを固定します。
func FuzzExtractLinks(f *testing.F) {
	for _, seed := range []string{
		"# T\n\n[a](x.md#y) ![b](c.png) <a href=\"d.md\" id='e'>f</a>\n\n[r]: g.md\n",
		"[長い\n文字](x)\n",
		"```a`b\n[x](y)\n````\n```\n",
		"<!-- [a](b)\n```\n--> [c](d \"e ]( f\")\n",
		"[x][<!-- a]\n[y][<!-- a]\n~~~\n-->\n[<!-- a]: a.md\n",
		"First\nSecond\n---\n> ## Q\n- # L ##\n    code\nT\n===\n",
		"`` ` `` \\[a](b) <a href=c>",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, content string) {
		lines := strings.Count(content, "\n") + 1
		s := extract(content, 0)
		for _, r := range s.refs {
			if r.line < 1 || r.line > lines {
				t.Fatalf("リンクの行 %d が入力の行の数 %d の外です", r.line, lines)
			}
		}
		if len(s.refs) != len(s.links) {
			t.Fatalf("refs %d と links %d の数が違います", len(s.refs), len(s.links))
		}
		if n := naiveLinkCount(content, 0); n < 0 {
			t.Fatalf("素朴な数えが負です: %d", n)
		}
	})
}

// FuzzHeadingAnchors は、見出しの文字からアンカーを作る読み手（plainHeading・slug・headingAnchors）が任意の入力で panic
// せずに返り、見出しの数だけアンカーを作ることを固定します。
func FuzzHeadingAnchors(f *testing.F) {
	for _, seed := range []string{
		"See [the guide](x.md#y)", "A &amp; B", "`code` *x*", "[`API`](guide.md)", "\\![Logo](ok.png)",
		"a ` b", "``a ` b``", "__Init__ <T> <!-- c -->", "\\*",
	} {
		f.Add(seed, seed)
	}
	f.Fuzz(func(t *testing.T, a, b string) {
		_ = plainHeading(a)
		if got := len(headingAnchors([]string{a, b, a})); got != 3 {
			t.Fatalf("見出し3つからアンカー %d 個", got)
		}
	})
}
