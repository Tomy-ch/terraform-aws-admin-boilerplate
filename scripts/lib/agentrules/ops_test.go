package agentrules

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_rank(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("deny ＞ ask ＞ allow ＞ none の順", func(t *testing.T) {
			t.Parallel()
			assert.Less(t, rank(None), rank(Allow))
			assert.Less(t, rank(Allow), rank(Ask))
			assert.Less(t, rank(Ask), rank(Deny))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("Codex の判定と知らない判定は -1", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, -1, rank(Forbidden))
			assert.Equal(t, -1, rank(Verdict("prompt")))
		})
	})
}

func Test_Stronger(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			a, b, want Verdict
		}{
			{a: None, b: Ask, want: Ask},
			{a: Deny, b: Ask, want: Deny},
			{a: Allow, b: Ask, want: Ask},
			{a: Allow, b: None, want: Allow},
			{a: None, b: None, want: None},
		}
		for _, tc := range cases {
			t.Run(string(tc.a)+" と "+string(tc.b)+" は "+string(tc.want), func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, tc.want, Stronger(tc.a, tc.b))
				assert.Equal(t, tc.want, Stronger(tc.b, tc.a))
			})
		}

		t.Run("fixture の combined は claude_static と guard の強い方で、no_guard は claude_static と同じ", func(t *testing.T) {
			t.Parallel()
			for _, fx := range loadFixtures(t) {
				assert.Equal(t, fx.Combined, Stronger(fx.ClaudeStatic, fx.Guard), fx.Note)
				assert.Equal(t, fx.ClaudeStatic, fx.NoGuard, fx.Note)
			}
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("知らない判定は既知の判定に勝たない", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, None, Stronger(None, Verdict("prompt")))
		})
	})
}

func Test_Validate(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("本物の表は通る", func(t *testing.T) {
			t.Parallel()
			require.NoError(t, Validate(ops))
		})

		t.Run("Codex の aws.codex と Claude の aws.any は同じ Pattern を持つ", func(t *testing.T) {
			t.Parallel()
			byID := map[string]Op{}
			for _, op := range ops {
				byID[op.ID] = op
			}
			require.Contains(t, byID, "aws.codex")
			require.Contains(t, byID, "aws.any")
			assert.Equal(t, byID["aws.codex"].Pattern, byID["aws.any"].Pattern)
		})

		t.Run("Claude の deny・ask の行は、どれも fixture にその行が判定を決める例を持ち、allow の行は静的な allow の例を持つ", checkValidateFixtureCoverage)
	})

	t.Run("異常系", checkValidateErrors)
}

// checkValidateFixtureCoverage は、Test_Validate の「Claude の deny・ask の行は、どれも fixture にその行が判定を決める例を持ち、allow の行は静的な allow の例を持つ」を確かめます。
func checkValidateFixtureCoverage(t *testing.T) {
	t.Parallel()
	decided := map[string]bool{}
	allowed := map[string]bool{}
	byID := map[string]Op{}
	for _, op := range ops {
		byID[op.ID] = op
	}
	for _, fx := range loadFixtures(t) {
		// 行の Unknown で決まった件は、その行が当たる例に数えない。
		if !fx.GuardUnknown {
			decided[fx.GuardID] = true
		}
		id, _, _ := strings.Cut(fx.Note, ":")
		if op, ok := byID[id]; ok && fx.ClaudeStatic == Allow && normalize(op.Claude) == Allow {
			// allow の例は、その行の静的な規則だけでも allow になること。
			own, err := ClaudePermissions(ClaudeInputs{Ops: []Op{op}})
			require.NoError(t, err)
			if assert.Equal(t, Allow, ClaudeVerdict(own, fx.Tool, fx.Command), fx.Note) {
				allowed[id] = true
			}
		}
	}
	for _, op := range ops {
		switch normalize(op.Claude) {
		case Deny, Ask:
			assert.True(t, decided[op.ID], "%s が判定を決める例（guard_id）が testdata/verdicts.jsonl に無い", op.ID)
		case Allow:
			assert.True(t, allowed[op.ID], "%s の静的な allow の例が testdata/verdicts.jsonl に無い", op.ID)
		}
	}
}

// checkValidateErrors は、Test_Validate の「異常系」を確かめます。
func checkValidateErrors(t *testing.T) {
	t.Parallel()

	good := Op{ID: "x", Pattern: [][]string{{"x"}}, Claude: Deny, Unknown: Deny, Reason: "r"}
	cases := []struct {
		name  string
		table []Op
	}{
		{name: "0行", table: nil},
		{name: "ID の無い行", table: []Op{{Pattern: good.Pattern, Claude: Deny, Unknown: Deny, Reason: "r"}}},
		{name: "ID の重複", table: []Op{good, good}},
		{name: "Pattern が無い", table: []Op{{ID: "x", Claude: Deny, Unknown: Deny, Reason: "r"}}},
		{name: "選択肢の無い位置", table: []Op{{ID: "x", Pattern: [][]string{{"x"}, {}}, Claude: Deny, Unknown: Deny, Reason: "r"}}},
		{name: "理由が無い", table: []Op{{ID: "x", Pattern: good.Pattern, Claude: Deny, Unknown: Deny}}},
		{name: "知らない Codex の判定", table: []Op{{ID: "x", Pattern: good.Pattern, Codex: Deny, Reason: "r"}}},
		{name: "知らない Claude の判定", table: []Op{{ID: "x", Pattern: good.Pattern, Claude: Forbidden, Reason: "r"}}},
		{name: "Unknown の無い deny", table: []Op{{ID: "x", Pattern: good.Pattern, Claude: Deny, Reason: "r"}}},
		{name: "Unknown が Allow の ask", table: []Op{{ID: "x", Pattern: good.Pattern, Claude: Ask, Unknown: Allow, Reason: "r"}}},
		{name: "条件を持つ allow", table: []Op{{ID: "x", Pattern: good.Pattern, Claude: Allow, Match: anyFlag{}, Reason: "r"}}},
		{name: "判定の無い行の条件", table: []Op{{ID: "x", Pattern: good.Pattern, Codex: Forbidden, Match: anyFlag{}, Reason: "r"}}},
		{name: "判定の無い行の静的な規則", table: []Op{{ID: "x", Pattern: good.Pattern, Codex: Forbidden, StaticFromPattern: true, Reason: "r"}}},
		{name: "どちらにも判定が無い", table: []Op{{ID: "x", Pattern: good.Pattern, Reason: "r"}}},
		{name: "読めない静的な規則", table: []Op{{ID: "x", Pattern: good.Pattern, Claude: Deny, Unknown: Deny, Static: []string{""}, Reason: "r"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name+"なら ErrTable", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, Validate(tc.table), ErrTable)
		})
	}
}

func Test_normalize(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("空は None、ほかはそのまま", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, None, normalize(""))
			assert.Equal(t, Deny, normalize(Deny))
			assert.Equal(t, Verdict("prompt"), normalize("prompt"))
		})
	})
}
