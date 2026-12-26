package agentrules

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func Test_ghWorkflowRun_match(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		runMatchCases(t, ghWorkflowRun{}, []matchCase{
			{name: "一覧の workflow は当てない", args: "workflow run graphify.yaml", hit: false, known: true},
			{name: "入力の値は当てない", args: "workflow run closed-loop-weekly.yaml -f from=2026-12-20 --field=to=2026-12-25", hit: false, known: true},
			{name: "保護ブランチの ref は当てない", args: "workflow run --ref production scheduled-verify.yaml", hit: false, known: true},
			{name: "一覧に無い workflow に当たる", args: "workflow run terraform-unlock.yaml", hit: true, known: true},
			{name: "番号に当たる", args: "workflow run 123456", hit: true, known: true},
			{name: "作業ブランチの ref に当たる", args: "workflow run graphify.yaml --ref=feature/x", hit: true, known: true},
			{name: "後ろの別のリポジトリに当たる", args: "workflow run graphify.yaml -R o/r", hit: true, known: true},
			{name: "前の別のリポジトリに当たる", args: "-R o/r workflow run graphify.yaml", hit: true, known: true},
			{name: "2つ目の名前に当たる", args: "workflow run graphify.yaml terraform-unlock.yaml", hit: true, known: true},
			{name: "名前が無ければ当たる", args: "workflow run", hit: true, known: true},
			{name: "値の無い option に当たる", args: "workflow run graphify.yaml --ref", hit: true, known: true},
			{name: "字面で決まらない名前に当たる", args: "workflow run $W", hit: true, known: true},
			{name: "字面で決まらない ref に当たる", args: `workflow run graphify.yaml --ref="$R`, hit: true, known: true},
		})
	})
}

func Test_dispatchOption(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		assert.True(t, dispatchOption("-f", "a=b", testCtx))
		assert.True(t, dispatchOption("--ref", "release/v1.0.0", testCtx))
		assert.False(t, dispatchOption("--ref", "feature/x", testCtx))
		assert.False(t, dispatchOption("--ref", "production", MatchContext{BranchesUnknown: true}), "宣言を読めなければ確かめる")
		assert.False(t, dispatchOption("--json", "", testCtx), "読まない option は確かめる")
	})
}
