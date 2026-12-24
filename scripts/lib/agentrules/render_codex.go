package agentrules

import (
	"sort"
	"strconv"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const justification = "実 AWS のアカウントか GitHub の状態に触れる、CI の job だけが走らせる、" +
	"または所有者だけが走らせる make target である。走らせず、必要なら人に頼む（scripts/agent-rules）。"

// flagForms は、target の前に置いても prefix の一致を外さないように並べる単独の option。
// リポジトリの手順と道具が実際に使う形だけを持つ。
var flagForms = []string{"--silent", "-k", "-s"}

// RenderMakeTargets は、禁止する target の rules（.codex/rules/make-targets.rules の中身）を返します。
//
// target を先頭に置く形と、flagForms の1つを前に置く形の2つの rule を出す。`match` は Codex が
// rules を読むときに当たることを確かめる例で、当たらなければ Codex が rules の読み込みで落ちる。
func RenderMakeTargets(forbidden []string, prefix string) string {
	var b strings.Builder

	b.WriteString("# このファイルは make agent-rules-apply が生成する。手で編集しない。\n")
	b.WriteString("# 正本は Makefile と .makefiles/ の `.PHONY: <name> ## <説明>` の宣言で、分類は scripts/lib/agentrules が持つ。\n")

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

// generatedNotice は、表から生成する Codex の rules の先頭の注記。
var generatedNotice = []string{
	"このファイルは make agent-rules-apply が生成する。手で編集しない。",
	"正本は scripts/lib/agentrules の宣言（ops.go）。",
}

// RenderCodexFiles は、表の Codex の行を、codexHeaders のファイルごとの rules にして、path から中身への map で返します。
//
// Codex が Forbidden の行は、codexHeaders に在る CodexFile を持たなければならない。rule が1つも無いファイルも
// ErrTable で落とす —— 黙って空のファイルを書くと、そのファイルの禁止がすべて欠ける。
func RenderCodexFiles(table []Op) (map[string]string, error) {
	bodies := codexBodies()
	counts := map[string]int{}
	for _, op := range table {
		if op.Codex != Forbidden {
			if op.CodexFile != "" {
				return nil, xerrors.Wrapf(ErrTable, "%s: Codex の判定が無いのに CodexFile を持つ", op.ID)
			}

			continue
		}
		b, ok := bodies[op.CodexFile]
		if !ok {
			return nil, xerrors.Wrapf(ErrTable, "%s: 知らない CodexFile %q", op.ID, op.CodexFile)
		}
		if err := writeCodexRule(b, op); err != nil {
			return nil, err
		}
		counts[op.CodexFile]++
	}
	out := map[string]string{}
	for _, h := range codexHeaders {
		if counts[h.path] == 0 {
			return nil, xerrors.Wrapf(ErrTable, "%s に書く rule が1つもない", h.path)
		}
		out[h.path] = bodies[h.path].String()
	}

	return out, nil
}

// codexBodies は、codexHeaders のファイルごとに、生成物の注記とファイルの注記を書いた本文を返します。
func codexBodies() map[string]*strings.Builder {
	bodies := map[string]*strings.Builder{}
	for _, h := range codexHeaders {
		b := &strings.Builder{}
		for _, l := range generatedNotice {
			b.WriteString("# " + l + "\n")
		}
		for _, l := range h.header {
			b.WriteString("# " + l + "\n")
		}
		b.WriteString("\n")
		bodies[h.path] = b
	}

	return bodies
}

// writeCodexRule は、Codex が Forbidden の行 op を、prefix_rule の呼び出しとして b へ書きます。pattern か理由が無いか、
// match の例が rule に当たらなければ ErrTable。
func writeCodexRule(b *strings.Builder, op Op) error {
	if len(op.Pattern) == 0 || op.Reason == "" {
		return xerrors.Wrapf(ErrTable, "%s: pattern か理由が無い", op.ID)
	}
	b.WriteString("prefix_rule(\n")
	b.WriteString("    pattern = " + starList(op.Pattern) + ",\n")
	b.WriteString("    decision = \"forbidden\",\n")
	b.WriteString("    justification = " + strconv.Quote(op.Reason) + ",\n")
	if len(op.CodexMatch) > 0 {
		ms := make([]string, 0, len(op.CodexMatch))
		for _, m := range op.CodexMatch {
			if !CodexMatches(CodexRule{Pattern: op.Pattern}, m) {
				return xerrors.Wrapf(ErrTable, "%s: match の例が rule に当たらない（Codex は rules の読み込みで落ちる）", op.ID)
			}
			ms = append(ms, starStrings(m))
		}
		b.WriteString("    match = [" + strings.Join(ms, ", ") + "],\n")
	}
	b.WriteString(")\n")

	return nil
}

// starList は、pattern を Starlark の list の字面にします。選択肢が1つの位置は文字列、2つ以上の位置は list にする。
func starList(pattern [][]string) string {
	items := make([]string, 0, len(pattern))
	for _, alts := range pattern {
		if len(alts) == 1 {
			items = append(items, strconv.Quote(alts[0]))

			continue
		}
		items = append(items, starStrings(alts))
	}

	return "[" + strings.Join(items, ", ") + "]"
}

// starStrings は、文字列の並びを Starlark の list の字面にします。
func starStrings(words []string) string {
	q := make([]string, 0, len(words))
	for _, s := range words {
		q = append(q, strconv.Quote(s))
	}

	return "[" + strings.Join(q, ", ") + "]"
}
