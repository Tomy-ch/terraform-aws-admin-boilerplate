package agentrules

import (
	"testing"

	"github.com/stretchr/testify/assert"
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
