package checksdecl

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCoversTree(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		pattern, dir string
		want         bool
	}{
		{"**", "env", true},
		{"env/**", "env", true},
		{"usecases/**", "usecases/x/docs/adr", true},
		{"usecases/*/docs/**", "usecases/x/docs/adr", true},
		{".github/workflows/**", ".github/workflows", true},
		{"env/*", "env", false},
		{"env/*/*", "env", false},
		{"env/*/*/*/*", "env", false},
		{"env/**", "envx", false},
		{"usecases/y/**", "usecases/x", false},
		{"env/**/*.tf", "env", false},
		{"**/*.tf*", "env", false},
	} {
		t.Run(c.pattern+" と "+c.dir, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, CoversTree(c.pattern, c.dir))
		})
	}
}

func TestCoversSuffix(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		pattern, suffix string
		want            bool
	}{
		{"**", ".tf", true},
		{"**/*", ".tf", true},
		{"**/*.tf", ".tf", true},
		{"**/*.json", ".tf.json", true},
		{"**/*.tf*", ".tf", true},
		{"**/*.tf*", ".tftest.hcl", true},
		{"**/*tf*", ".tfquery.hcl", true},
		{"**/*.tf", ".tf.json", false},
		{"**/*.tf*", ".hcl", false},
		{"**/[xP]*.tf*", ".tf", false},
		{"**/x.tf", ".tf", false},
		{"**/*.t?", ".tf", false},
		{"**/*[.]tf", ".tf", false},
		{"**/**/*.tf", ".tf", false},
		{"*.tf", ".tf", false},
		{"usecases/**/*.tf", ".tf", false},
		{"**/*.tf/**", ".tf", false},
	} {
		t.Run(c.pattern+" と "+c.suffix, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, CoversSuffix(c.pattern, c.suffix))
		})
	}
}

func TestCoversAnywhereTree(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		pattern, name string
		want          bool
	}{
		{"**", ".terraform", true},
		{"**/.terraform*/**", ".terraform", true},
		{"**/.terraform/**", ".terraform", true},
		{".terraform/**", ".terraform", false},
		{"**/.terraform*/*", ".terraform", false},
		{"**/*.tf*", ".terraform", false},
	} {
		t.Run(c.pattern+" と "+c.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, CoversAnywhereTree(c.pattern, c.name))
		})
	}
}
