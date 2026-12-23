package makefilter

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestMatch(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, p, in string
		want        bool
	}{
		{name: "% の無いパターンは完全一致", p: "help", in: "help", want: true},
		{name: "% の無いパターンは前方一致しない", p: "help", in: "helpx"},
		{name: "接頭辞の後ろに並びがあれば当たる", p: "gate-%", in: "gate-x", want: true},
		{name: "make の filter と同じく % は空にも当たる", p: "gate-%", in: "gate-", want: true},
		{name: "% だけを欠いた名前にも当たる", p: "go-test%", in: "go-test", want: true},
		{name: "接尾辞のパターン", p: "%-audit", in: "trivy-audit", want: true},
		{name: "前後のある %", p: "a%z", in: "abcz", want: true},
		{name: "前後のある % は空にも当たる", p: "a%z", in: "az", want: true},
		{name: "前後が重なる短い名前には当たらない", p: "ab%ba", in: "aba"},
		{name: "途中に現れても当たらない", p: "gate-%", in: "x-gate-y"},
		{name: "2つ目の % は字面", p: "a%b%", in: "axb%", want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, Match(tc.p, tc.in))
		})
	}
}

func TestAny(t *testing.T) {
	t.Parallel()

	patterns := []string{"base-branch", "help", "gate-%"}
	for _, tc := range []struct {
		name     string
		patterns []string
		in       string
		want     bool
	}{
		{name: "完全一致のパターンに当たる", patterns: patterns, in: "help", want: true},
		{name: "% のパターンに当たる", patterns: patterns, in: "gate-go-test", want: true},
		{name: "どれにも当たらない", patterns: patterns, in: "go-test"},
		{name: "パターンが無ければ何も当たらない", in: "help"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, Any(tc.patterns, tc.in))
		})
	}
}
