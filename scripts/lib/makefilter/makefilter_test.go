package makefilter

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestMatch(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		p, name string
		want    bool
	}{
		{p: "help", name: "help", want: true},
		{p: "help", name: "helpx"},
		{p: "gate-%", name: "gate-x", want: true},
		{p: "gate-%", name: "gate-"},
		{p: "%-audit", name: "trivy-audit", want: true},
		{p: "a%z", name: "abcz", want: true},
		{p: "a%z", name: "az"},
		{p: "gate-%", name: "x-gate-y"},
		{p: "a%b%", name: "axb%", want: true},
	} {
		assert.Equal(t, tc.want, Match(tc.p, tc.name), "%s ~ %s", tc.p, tc.name)
	}
}

func TestAny(t *testing.T) {
	t.Parallel()

	patterns := []string{"base-branch", "help", "gate-%"}
	assert.True(t, Any(patterns, "help"))
	assert.True(t, Any(patterns, "gate-go-test"))
	assert.False(t, Any(patterns, "go-test"))
	assert.False(t, Any(nil, "help"), "パターンが無ければ何も当たらない")
}
