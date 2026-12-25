package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func Test_policyViolationLines(t *testing.T) {
	t.Parallel()

	t.Run("違反ごとに行を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"❌ b", "❌ a"}, policyViolationLines([]string{"b", "a"}, false))
	})

	t.Run("github なら各違反の後ろにバイパスのファイルへの注釈を続ける", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{
			"❌ b", "::error file=" + bypassFile + "::b",
			"❌ a", "::error file=" + bypassFile + "::a",
		}, policyViolationLines([]string{"b", "a"}, true))
	})

	t.Run("違反が無ければ空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, policyViolationLines(nil, true))
	})
}

func Test_blockedLines(t *testing.T) {
	t.Parallel()

	f := finding{req: requirement{module: "d", version: "v1"}, ageDays: 1}
	g := finding{req: requirement{module: "e", version: "v2"}, ageDays: 3}
	msg := "d@v1 は公開 1 日で cooldown 7 日を満たしていません。窓明けを待つか、待てない根拠を " + bypassFile + " へ期限付きで記録してください"
	msg2 := "e@v2 は公開 3 日で cooldown 7 日を満たしていません。窓明けを待つか、待てない根拠を " + bypassFile + " へ期限付きで記録してください"

	t.Run("窓内の finding ごとに行を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"❌ " + msg}, blockedLines([]finding{f}, 7, false))
	})

	t.Run("github なら go.mod への注釈を続ける", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{
			"❌ " + msg2, "::error file=go.mod::" + msg2,
			"❌ " + msg, "::error file=go.mod::" + msg,
		}, blockedLines([]finding{g, f}, 7, true))
	})
}

func Test_reportedLines(t *testing.T) {
	t.Parallel()

	direct := finding{req: requirement{module: "d", version: "v1"}, ageDays: 1}
	indirect := finding{req: requirement{module: "i", version: "v1", indirect: true}, ageDays: 2}

	t.Run("direct と indirect を書き分けた警告の行を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{
			"⚠️ i@v1（indirect）は公開 2 日で cooldown 7 日を満たしていません",
			"⚠️ d@v1（direct）は公開 1 日で cooldown 7 日を満たしていません",
		}, reportedLines([]finding{indirect, direct}, 7, false))
	})

	t.Run("github なら go.mod への警告の注釈を続ける", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{
			"⚠️ i@v1（indirect）は公開 2 日で cooldown 7 日を満たしていません",
			"::warning file=go.mod::i@v1（indirect）は公開 2 日で cooldown 7 日を満たしていません",
			"⚠️ d@v1（direct）は公開 1 日で cooldown 7 日を満たしていません",
			"::warning file=go.mod::d@v1（direct）は公開 1 日で cooldown 7 日を満たしていません",
		}, reportedLines([]finding{indirect, direct}, 7, true))
	})
}

func Test_unresolvedLines(t *testing.T) {
	t.Parallel()

	direct := requirement{module: "d", version: "v1"}
	direct2 := requirement{module: "e", version: "v2"}
	indirect := requirement{module: "i", version: "v1", indirect: true}
	msg := func(key string) string {
		return key + " の公開時刻を module proxy から取得できませんでした（private module か、proxy に載らない経路の可能性があります）"
	}

	t.Run("gate は direct だけを落とす件数に数え、indirect は警告にする", func(t *testing.T) {
		t.Parallel()
		lines, blocking := unresolvedLines("gate", []requirement{indirect, direct}, false)
		assert.Equal(t, 1, blocking)
		assert.Equal(t, []string{"⚠️ " + msg("i@v1"), "❌ " + msg("d@v1")}, lines)
	})

	t.Run("gate で github なら落とす行にだけ go.mod への注釈を続け、indirect は警告の行だけにする", func(t *testing.T) {
		t.Parallel()
		lines, blocking := unresolvedLines("gate", []requirement{indirect, direct2, direct}, true)
		assert.Equal(t, 2, blocking)
		assert.Equal(t, []string{
			"⚠️ " + msg("i@v1"),
			"❌ " + msg("e@v2"), "::error file=go.mod::" + msg("e@v2"),
			"❌ " + msg("d@v1"), "::error file=go.mod::" + msg("d@v1"),
		}, lines)
	})

	t.Run("audit は direct も警告にして数えない", func(t *testing.T) {
		t.Parallel()
		lines, blocking := unresolvedLines("audit", []requirement{direct}, true)
		assert.Zero(t, blocking)
		assert.Equal(t, []string{"⚠️ " + msg("d@v1")}, lines)
	})
}
