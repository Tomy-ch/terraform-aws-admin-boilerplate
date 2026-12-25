package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_deferOrRun(t *testing.T) {
	t.Parallel()

	t.Run("CI の paths に当たる変更なら、子を起動せず任せた先を書く", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 16, nil, nil, true)
		c := checks["infra-code-gate"]
		require.NoError(t, deferOrRun("infra-code-gate", c, "make", c.goals, bandDefer, measure(f.d), f.d))
		assert.Empty(t, *f.calls)
		assert.Contains(t, f.out.String(), "load-band: infra-code-gate を CI（infra-code-gate.yaml）に任せました。手元では実行していません\n")
		assert.Contains(t, f.out.String(), " staged=2\n")
	})

	t.Run("CI の paths の外の変更なら、手元で子を起動する", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 16, nil, nil, true)
		f.d.staged = func() ([]string, error) { return []string{"docs/a.md"}, nil }
		c := checks["infra-code-gate"]
		require.NoError(t, deferOrRun("infra-code-gate", c, "make", c.goals, bandDefer, measure(f.d), f.d))
		assert.Equal(t, []childCall{{"make", []string{"-k", "infra-code-gate"}}}, *f.calls)
		assert.Contains(t, f.out.String(), "の対象外なので")
	})

	t.Run("任せる先の宣言が無ければ、子を起動せず誤りを返す", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 16, nil, nil, false)
		c := checks["infra-code-gate"]
		require.ErrorIs(t, deferOrRun("infra-code-gate", c, "make", c.goals, bandDefer, measure(f.d), f.d), errIndexEntry)
		assert.Empty(t, *f.calls)
	})
}

func Test_stagedReason(t *testing.T) {
	t.Parallel()

	t.Run("根拠の行の後ろに、commit する変更の件数を足す", func(t *testing.T) {
		t.Parallel()

		m := measurement{load: 16, cpus: 16, active: 6}
		assert.Equal(t, reasonLine(bandDefer, m, 0)+" staged=3", stagedReason(bandDefer, m, []string{"a", "b", "c"}))
		assert.Equal(t, reasonLine(bandDefer, m, 0)+" staged=0", stagedReason(bandDefer, m, nil))
	})
}
