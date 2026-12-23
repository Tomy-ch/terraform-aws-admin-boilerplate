package agentrules

import (
	"sort"
	"strconv"
	"strings"
)

const justification = "実 AWS のアカウントか GitHub の状態に触れる、CI の job だけが走らせる、" +
	"または所有者だけが走らせる make target である。走らせず、必要なら人に頼む（scripts/codex-rules）。"

// flagForms は、target の前に置いても prefix の一致を外さないように並べる単独の option。
// リポジトリの手順と道具が実際に使う形だけを持つ。
var flagForms = []string{"--silent", "-k", "-s"}

// RenderMakeTargets は、禁止する target の rules（.codex/rules/make-targets.rules の中身）を返します。
//
// target を先頭に置く形と、flagForms の1つを前に置く形の2つの rule を出す。`match` は Codex が
// rules を読むときに当たることを確かめる例で、当たらなければ Codex が rules の読み込みで落ちる。
func RenderMakeTargets(forbidden []string, prefix string) string {
	var b strings.Builder

	b.WriteString("# このファイルは make codex-rules-apply が生成する。手で編集しない。\n")
	b.WriteString("# 正本は Makefile と .makefiles/ の `.PHONY: <name> ## <説明>` の宣言で、分類は scripts/codex-rules が持つ。\n")

	list := func(items []string, indent string) string {
		var l strings.Builder
		l.WriteString("[\n")
		for _, item := range items {
			l.WriteString(indent + "    " + strconv.Quote(item) + ",\n")
		}
		l.WriteString(indent + "]")

		return l.String()
	}
	flags := make([]string, 0, len(flagForms))
	for _, f := range flagForms {
		flags = append(flags, strconv.Quote(f))
	}
	// 静かに走らせる入口は <target> を走らせるので、同じ禁止を当てる。make は goal の先頭の `./` を落として同じ
	// target を走らせるので、それを付けた綴りも並べる（`./` を重ねた形は列挙できず、.codex/README.md の残るリスク）。
	seen := map[string]bool{}
	spellings := make([]string, 0, 4*len(forbidden))
	for _, name := range forbidden {
		for _, s := range []string{name, prefix + name, "./" + name, "./" + prefix + name} {
			if !seen[s] {
				seen[s] = true
				spellings = append(spellings, s)
			}
		}
	}
	sort.Strings(spellings)

	patterns := []struct{ pattern, match string }{
		{
			pattern: `["make", ` + list(spellings, "    ") + `]`,
			match:   `[["make", ` + strconv.Quote(forbidden[0]) + `], ["make", ` + strconv.Quote(prefix+forbidden[0]) + `]]`,
		},
		{
			pattern: `["make", [` + strings.Join(flags, ", ") + `], ` + list(spellings, "    ") + `]`,
			match:   `[["make", ` + flags[0] + `, ` + strconv.Quote(forbidden[0]) + `], ["make", ` + flags[0] + `, ` + strconv.Quote(prefix+forbidden[0]) + `]]`,
		},
	}
	for _, p := range patterns {
		b.WriteString("\nprefix_rule(\n")
		b.WriteString("    pattern = " + p.pattern + ",\n")
		b.WriteString("    decision = \"forbidden\",\n")
		b.WriteString("    justification = " + strconv.Quote(justification) + ",\n")
		b.WriteString("    match = " + p.match + ",\n")
		b.WriteString(")\n")
	}

	return b.String()
}
