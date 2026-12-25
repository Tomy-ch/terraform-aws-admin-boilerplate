package releaserecord

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"scripts/lib/driftrecord"
)

func TestRecord_Table(t *testing.T) {
	t.Parallel()

	t.Run("達成の記録は usecase と検査ごとに1行で、理由の節を持たない", func(t *testing.T) {
		t.Parallel()
		table := Judge(goodInput()).Table()
		assert.Contains(t, table, "## Release の記録（達成）")
		assert.Contains(t, table, "| finops | tf-validate | 4/4 | 達成 |")
		assert.Equal(t, 1, strings.Count(table, "| finops | tf-validate |"))
		checks := map[string]bool{}
		for _, row := range Judge(goodInput()).Usecases[0].Rows {
			checks[row.Check] = true
		}
		for c := range checks {
			assert.Equal(t, 1, strings.Count(table, "| finops | "+c+" |"), c)
		}
		assert.Equal(t, len(checks), strings.Count(table, "| finops |"))
		assert.Contains(t, table, "| finops | drift | 2/2 | 達成 |")
		assert.Contains(t, table, "drift の plan は Policy を掛けない")
		assert.NotContains(t, table, "未達の理由")
	})

	t.Run("未達の記録は、記録の全体の問題と行ごとの理由を並べる", func(t *testing.T) {
		t.Parallel()
		in := goodInput()
		in.Verify.Event = "schedule"
		in.DriftFiles[0].Record.Result = driftrecord.Drift
		table := Judge(in).Table()
		assert.Contains(t, table, "## Release の記録（未達）")
		assert.Contains(t, table, "| finops | drift | 1/2 | 未達 |")
		assert.Contains(t, table, "### 未達の理由")
		assert.Contains(t, table, `- scheduled-verify の run の event が "schedule" です`)
		assert.Contains(t, table, "- finops・drift・env/admin: 判定が drift です")
	})
}

func Test_groups(t *testing.T) {
	t.Parallel()

	t.Run("検査の名前ごとに、最初に現れた順にまとめる", func(t *testing.T) {
		t.Parallel()
		got := groups([]Row{{Check: "b", Unit: "1"}, {Check: "a", Unit: "2"}, {Check: "b", Unit: "3"}})
		assert.Equal(t, []group{
			{check: "b", rows: []Row{{Check: "b", Unit: "1"}, {Check: "b", Unit: "3"}}},
			{check: "a", rows: []Row{{Check: "a", Unit: "2"}}},
		}, got)
	})
}

func Test_groupResult(t *testing.T) {
	t.Parallel()

	t.Run("すべて満たせば達成の行を返し、理由を返さない", func(t *testing.T) {
		t.Parallel()
		line, reasons := groupResult("finops", group{check: "tf-validate", rows: []Row{{Check: "tf-validate", Unit: "a", Status: Met}, {Check: "tf-validate", Unit: "b", Status: Met}}})
		assert.Equal(t, "| finops | tf-validate | 2/2 | 達成 |\n", line)
		assert.Empty(t, reasons)
	})

	t.Run("満たさない単位があれば未達の行と、単位ごとの理由を返す", func(t *testing.T) {
		t.Parallel()
		line, reasons := groupResult("finops", group{check: "tf-validate", rows: []Row{{Check: "tf-validate", Unit: "a", Status: Met}, {Check: "tf-validate", Unit: "b", Status: Unmet, Reason: "落ちた"}}})
		assert.Equal(t, "| finops | tf-validate | 1/2 | 未達 |\n", line)
		assert.Equal(t, []string{"- finops・tf-validate・b: 落ちた"}, reasons)
	})
}
