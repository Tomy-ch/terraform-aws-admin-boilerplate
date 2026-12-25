package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_runNeeds(t *testing.T) {
	t.Parallel()

	t.Run("needs がすべて success なら合格し、表を出す", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		needs := `{"apply": {"result": "success"}}`
		require.NoError(t, runNeeds(options{}, envOf(map[string]string{"NEEDS": needs}), &out))
		assert.Contains(t, out.String(), "| apply | はい | はい | success | ✅ |")
	})

	t.Run("--summary のほかの flag を受け取れば errUsage を返す", func(t *testing.T) {
		t.Parallel()
		for _, o := range []options{{declRev: "x"}, {base: "x"}, {head: "x"}, {baseRef: "x"}, {event: "x"}, {ref: "x"}, {output: "x"}} {
			require.ErrorIs(t, runNeeds(o, envOf(nil), &bytes.Buffer{}), errUsage)
		}
	})
}

func Test_runPR(t *testing.T) {
	t.Parallel()

	g := repoOf(repoDecl, map[string]string{"a/b.go": "package b\n"}).reader()
	d, b, err := readDecls(g, "base")
	require.NoError(t, err)
	pr := options{declRev: "base", base: "base", head: "head", baseRef: "release/v0.2.0"}

	t.Run("changes は走るべき検査を output へ書く", func(t *testing.T) {
		t.Parallel()
		o := pr
		o.output = filepath.Join(t.TempDir(), "out")
		require.NoError(t, runPR(o, g, d, b, &bytes.Buffer{}))
		got, err := os.ReadFile(o.output)
		require.NoError(t, err)
		assert.Equal(t, "run=[\"always\",\"go\"]\n", string(got))
	})

	t.Run("--base・--head・--base-ref のどれかが無ければ errUsage を返す", func(t *testing.T) {
		t.Parallel()
		for _, drop := range []func(*options){
			func(o *options) { o.base = "" },
			func(o *options) { o.head = "" },
			func(o *options) { o.baseRef = "" },
		} {
			o := pr
			o.output = filepath.Join(t.TempDir(), "out")
			drop(&o)
			require.ErrorIs(t, runPR(o, g, d, b, &bytes.Buffer{}), errUsage)
			assert.NoFileExists(t, o.output)
		}
	})

	t.Run("changes に --output が無ければ errUsage を返す", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, runPR(pr, g, d, b, &bytes.Buffer{}), errUsage)
	})
}
