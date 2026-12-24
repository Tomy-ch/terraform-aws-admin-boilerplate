package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func Test_policyViolationLines(t *testing.T) {
	t.Parallel()

	t.Run("違反ごとに行を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"❌ a", "❌ b"}, policyViolationLines([]string{"a", "b"}, false))
	})

	t.Run("github なら各違反の後ろにバイパスのファイルへの注釈を続ける", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"❌ a", "::error file=" + bypassFile + "::a"}, policyViolationLines([]string{"a"}, true))
	})

	t.Run("違反が無ければ空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, policyViolationLines(nil, true))
	})
}

func Test_blockedLines(t *testing.T) {
	t.Parallel()

	f := finding{req: requirement{module: "d", version: "v1"}, ageDays: 1}
	msg := "d@v1 は公開 1 日で cooldown 7 日を満たしていません。窓明けを待つか、待てない根拠を " + bypassFile + " へ期限付きで記録してください"

	t.Run("窓内の finding ごとに行を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"❌ " + msg}, blockedLines([]finding{f}, 7, false))
	})

	t.Run("github なら go.mod への注釈を続ける", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"❌ " + msg, "::error file=go.mod::" + msg}, blockedLines([]finding{f}, 7, true))
	})
}

func Test_reportedLines(t *testing.T) {
	t.Parallel()

	direct := finding{req: requirement{module: "d", version: "v1"}, ageDays: 1}
	indirect := finding{req: requirement{module: "i", version: "v1", indirect: true}, ageDays: 2}

	t.Run("direct と indirect を書き分けた警告の行を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{
			"⚠️ d@v1（direct）は公開 1 日で cooldown 7 日を満たしていません",
			"⚠️ i@v1（indirect）は公開 2 日で cooldown 7 日を満たしていません",
		}, reportedLines([]finding{direct, indirect}, 7, false))
	})

	t.Run("github なら go.mod への警告の注釈を続ける", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{
			"⚠️ d@v1（direct）は公開 1 日で cooldown 7 日を満たしていません",
			"::warning file=go.mod::d@v1（direct）は公開 1 日で cooldown 7 日を満たしていません",
		}, reportedLines([]finding{direct}, 7, true))
	})
}

func Test_unresolvedLines(t *testing.T) {
	t.Parallel()

	direct := requirement{module: "d", version: "v1"}
	indirect := requirement{module: "i", version: "v1", indirect: true}
	msg := func(key string) string {
		return key + " の公開時刻を module proxy から取得できませんでした（private module か、proxy に載らない経路の可能性があります）"
	}

	t.Run("gate は direct だけを落とす件数に数え、indirect は警告にする", func(t *testing.T) {
		t.Parallel()
		lines, blocking := unresolvedLines("gate", []requirement{direct, indirect}, false)
		assert.Equal(t, 1, blocking)
		assert.Equal(t, []string{"❌ " + msg("d@v1"), "⚠️ " + msg("i@v1")}, lines)
	})

	t.Run("gate で github なら落とす行に go.mod への注釈を続ける", func(t *testing.T) {
		t.Parallel()
		lines, blocking := unresolvedLines("gate", []requirement{direct}, true)
		assert.Equal(t, 1, blocking)
		assert.Equal(t, []string{"❌ " + msg("d@v1"), "::error file=go.mod::" + msg("d@v1")}, lines)
	})

	t.Run("audit は direct も警告にして数えない", func(t *testing.T) {
		t.Parallel()
		lines, blocking := unresolvedLines("audit", []requirement{direct}, true)
		assert.Zero(t, blocking)
		assert.Equal(t, []string{"⚠️ " + msg("d@v1")}, lines)
	})
}
