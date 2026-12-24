package agentrules

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_RenderMakeTargets(t *testing.T) {
	t.Parallel()

	want := strings.ReplaceAll(`# このファイルは make agent-rules-apply が生成する。手で編集しない。
# 正本は Makefile と .makefiles/ の `+"`.PHONY: <name> ## <説明>`"+` の宣言で、分類は scripts/lib/agentrules が持つ。

prefix_rule(
	pattern = ["make", [
		"./ai-apply-x",
		"./ai-tag-y",
		"./apply-x",
		"./tag-y",
		"ai-apply-x",
		"ai-tag-y",
		"apply-x",
		"tag-y",
	]],
	decision = "forbidden",
	justification = "`+justification+`",
	match = [["make", "apply-x"], ["make", "ai-apply-x"]],
)

prefix_rule(
	pattern = ["make", ["--silent", "-k", "-s"], [
		"./ai-apply-x",
		"./ai-tag-y",
		"./apply-x",
		"./tag-y",
		"ai-apply-x",
		"ai-tag-y",
		"apply-x",
		"tag-y",
	]],
	decision = "forbidden",
	justification = "`+justification+`",
	match = [["make", "--silent", "apply-x"], ["make", "--silent", "ai-apply-x"]],
)
`, "\t", "    ")

	t.Run("2つの rule が元の名前と接頭辞つきの名前を並べ、match にその例を置く", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, want, RenderMakeTargets([]string{"apply-x", "tag-y"}, "ai-"))
	})

	t.Run("元の名前と接頭辞つきの名前が重なっても、2つの rule のそれぞれに同じ綴りを1度だけ並べる", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, 2, strings.Count(RenderMakeTargets([]string{"ai-x", "x"}, "ai-"), "\n        \"ai-x\",\n"))
	})
}

// ruleKey は、rule の集合の比較に使う（pattern・decision・justification）の字面。
func ruleKey(r CodexRule) string {
	return starList(r.Pattern) + " " + r.Decision + " " + r.Justification
}

// d14Added は、凍結した rules に無く、表が足す rule の期待。表から作らない。
var d14Added = map[string]string{
	`["git", "pull", ["--rebase", "-r", "--rebase=true", "--rebase=merges", "--rebase=interactive"]] forbidden rebase をしない。取り込みは merge で行う（AGENTS.md Git 規約）`: gitRules,
	`["terraform", "refresh"] forbidden 実環境と state を変えない（AGENTS.md トリップワイヤ 8）`:                                                                                localRules,
	`["terraform", "init", ["-migrate-state", "-force-copy", "-reconfigure"]] forbidden backend の state を移さず、backend の設定を置き換えない（AGENTS.md トリップワイヤ 8）`:         localRules,
}

func Test_RenderCodexFiles(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("表の rules は、凍結した今の rules と、足す rule の一覧を除いて集合として等しい", checkRenderCodexBaseline)

		t.Run("fixture の codex_after が、生成した rules と木 S の make-targets.rules の判定と合う", checkRenderCodexFixtures)

		t.Run("生成した rule の match の例は、その rule に当たる", checkRenderCodexMatchExamples)

		t.Run("ファイルごとに注記と見出しを置き、選択肢が1つの位置は文字列で書き、match を持つ行だけ match を出す", checkRenderCodexShape)
	})

	t.Run("異常系", checkRenderCodexErrors)
}

// checkRenderCodexBaseline は、Test_RenderCodexFiles の「表の rules は、凍結した今の rules と、足す rule の一覧を除いて集合として等しい」を確かめます。
func checkRenderCodexBaseline(t *testing.T) {
	t.Parallel()
	files, err := RenderCodexFiles(ops)
	require.NoError(t, err)
	want := map[string]bool{}
	for _, r := range readBaseline(t) {
		want[ruleKey(r)] = true
	}
	got := map[string]bool{}
	added := map[string]int{}
	for _, h := range codexHeaders {
		if _, frozen := map[string]bool{gitRules: true, ghRules: true, localRules: true, rtkRules: true}[h.path]; !frozen {
			continue
		}
		rules, err := ParseCodexRules(files[h.path])
		require.NoError(t, err, h.path)
		for _, r := range rules {
			if _, isAdded := d14Added[ruleKey(r)]; isAdded {
				added[h.path+" "+ruleKey(r)]++

				continue
			}
			got[ruleKey(r)] = true
		}
	}
	assert.Equal(t, want, got)
	wantAdded := map[string]int{}
	for key, path := range d14Added {
		wantAdded[path+" "+key] = 1
	}
	assert.Equal(t, wantAdded, added, "足す rule は、それぞれの置き場にちょうど1つずつ在る")
}

// checkRenderCodexFixtures は、Test_RenderCodexFiles の「fixture の codex_after が、生成した rules と木 S の make-targets.rules の判定と合う」を確かめます。
func checkRenderCodexFixtures(t *testing.T) {
	t.Parallel()
	files, err := RenderCodexFiles(ops)
	require.NoError(t, err)
	rules := treeMakeRules(t)
	for _, h := range codexHeaders {
		parsed, err := ParseCodexRules(files[h.path])
		require.NoError(t, err, h.path)
		rules = append(rules, parsed...)
	}
	for _, fx := range loadFixtures(t) {
		if fx.Tool == "Bash" {
			assert.Equal(t, fx.codexAfter(), CodexVerdict(rules, fx.Command), fx.Note)
		}
	}
}

// checkRenderCodexMatchExamples は、Test_RenderCodexFiles の「生成した rule の match の例は、その rule に当たる」を確かめます。
func checkRenderCodexMatchExamples(t *testing.T) {
	t.Parallel()
	files, err := RenderCodexFiles(ops)
	require.NoError(t, err)
	for path, body := range files {
		rules, err := ParseCodexRules(body)
		require.NoError(t, err, path)
		for _, r := range rules {
			for _, m := range r.Match {
				assert.True(t, CodexMatches(r, m), "%s: %v", path, m)
			}
		}
	}
}

// checkRenderCodexShape は、Test_RenderCodexFiles の「ファイルごとに注記と見出しを置き、選択肢が1つの位置は文字列で書き、match を持つ行だけ match を出す」を確かめます。
func checkRenderCodexShape(t *testing.T) {
	t.Parallel()
	table := []Op{
		{ID: "a", Pattern: [][]string{{"git"}, {"x", "y"}}, Codex: Forbidden, CodexFile: gitRules, Reason: "理由 a"},
		{ID: "b", Pattern: [][]string{{"gh"}}, Codex: Forbidden, CodexFile: ghRules, Reason: "理由 b", CodexMatch: [][]string{{"gh", "pr"}}},
		{ID: "c", Pattern: [][]string{{"rm"}}, Codex: Forbidden, CodexFile: localRules, Reason: "理由 c"},
		{ID: "e", Pattern: [][]string{{"rtk"}}, Codex: Forbidden, CodexFile: rtkRules, Reason: "理由 e"},
		{ID: "d", Pattern: [][]string{{"ls"}}, Codex: None, Reason: "Claude だけの行"},
	}
	files, err := RenderCodexFiles(table)
	require.NoError(t, err)
	assert.Len(t, files, len(codexHeaders))
	assert.Equal(t, strings.ReplaceAll(`# このファイルは make agent-rules-apply が生成する。手で編集しない。
# 正本は scripts/lib/agentrules の宣言（ops.go）。
# GitHub への書き込みの境界。PR の作成と更新、issue への記録までは開発の流れの中で行い、
# merge・設定・秘密・workflow の起動・削除は人が行う。

prefix_rule(
	pattern = ["gh"],
	decision = "forbidden",
	justification = "理由 b",
	match = [["gh", "pr"]],
)
`, "\t", "    "), files[ghRules])
	assert.Contains(t, files[gitRules], "\nprefix_rule(\n    pattern = [\"git\", [\"x\", \"y\"]],\n    decision = \"forbidden\",\n    justification = \"理由 a\",\n)\n")
	assert.NotContains(t, files[localRules], "Claude だけの行")
}

// checkRenderCodexErrors は、Test_RenderCodexFiles の「異常系」を確かめます。
func checkRenderCodexErrors(t *testing.T) {
	t.Parallel()

	full := []Op{
		{ID: "a", Pattern: [][]string{{"git"}}, Codex: Forbidden, CodexFile: gitRules, Reason: "r"},
		{ID: "b", Pattern: [][]string{{"gh"}}, Codex: Forbidden, CodexFile: ghRules, Reason: "r"},
		{ID: "c", Pattern: [][]string{{"rm"}}, Codex: Forbidden, CodexFile: localRules, Reason: "r"},
		{ID: "e", Pattern: [][]string{{"rtk"}}, Codex: Forbidden, CodexFile: rtkRules, Reason: "r"},
	}
	cases := []struct {
		name  string
		extra Op
		drop  int
	}{
		{name: "知らない CodexFile", extra: Op{ID: "x", Pattern: [][]string{{"x"}}, Codex: Forbidden, CodexFile: ".codex/rules/x.rules", Reason: "r"}, drop: -1},
		{name: "Codex の判定が無いのに CodexFile を持つ", extra: Op{ID: "x", Pattern: [][]string{{"x"}}, CodexFile: gitRules, Reason: "r"}, drop: -1},
		{name: "pattern が無い", extra: Op{ID: "x", Codex: Forbidden, CodexFile: gitRules, Reason: "r"}, drop: -1},
		{name: "理由が無い", extra: Op{ID: "x", Pattern: [][]string{{"x"}}, Codex: Forbidden, CodexFile: gitRules}, drop: -1},
		{name: "rule が1つも無いファイル", drop: 2},
		{name: "match の例が rule に当たらない", extra: Op{ID: "x", Pattern: [][]string{{"x"}}, Codex: Forbidden, CodexFile: gitRules, Reason: "r", CodexMatch: [][]string{{"y"}}}, drop: -1},
	}
	for _, tc := range cases {
		t.Run(tc.name+"なら ErrTable", func(t *testing.T) {
			t.Parallel()
			var table []Op
			for i, op := range full {
				if i != tc.drop {
					table = append(table, op)
				}
			}
			if tc.extra.ID != "" {
				table = append(table, tc.extra)
			}
			_, err := RenderCodexFiles(table)
			require.ErrorIs(t, err, ErrTable)
		})
	}
}

func Test_starList(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("選択肢が1つの位置は文字列、2つ以上は list にし、引用とエスケープを付ける", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, `[["sh", "bash"], "-c", "a\"b"]`, starList([][]string{{"sh", "bash"}, {"-c"}, {`a"b`}}))
		})
	})
}

func Test_starStrings(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("文字列を引用して並べる", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, `["make", "ai-x"]`, starStrings([]string{"make", "ai-x"}))
			assert.Equal(t, `[]`, starStrings(nil))
		})
	})
}
