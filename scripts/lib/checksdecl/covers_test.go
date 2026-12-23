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

func TestCoversAnywhere(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		pattern, rel string
		want         bool
	}{
		{"**", "Makefile", true},
		{"**/*.tf*", "x.tf", true},
		{"**/*.tf*", "Probe_9-z.v2.tf.json", true},
		{"**/.terraform/modules/modules.json", ".terraform/modules/modules.json", true},
		{"*.tf", "x.tf", false},
		{"usecases/**/*.tf", "x.tf", false},
		{"**/x.tf", "Probe_9-z.v2.tf", false},
		{"**/*.tf", "x.tfvars", false},
	} {
		t.Run(c.pattern+" と "+c.rel, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, CoversAnywhere(c.pattern, c.rel))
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
