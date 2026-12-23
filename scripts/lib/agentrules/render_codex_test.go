package agentrules

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func Test_RenderMakeTargets(t *testing.T) {
	t.Parallel()

	want := strings.ReplaceAll(`# このファイルは make codex-rules-apply が生成する。手で編集しない。
# 正本は Makefile と .makefiles/ の `+"`.PHONY: <name> ## <説明>`"+` の宣言で、分類は scripts/codex-rules が持つ。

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
