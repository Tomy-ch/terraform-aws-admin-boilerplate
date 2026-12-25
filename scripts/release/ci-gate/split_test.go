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
		require.NoError(t, runPR("changes", o, g, d, b, envOf(nil), &bytes.Buffer{}))
		got, err := os.ReadFile(o.output)
		require.NoError(t, err)
		assert.Equal(t, "run=[\"always\",\"go\"]\n", string(got))
	})

	t.Run("judge は needs が決め直した集合と合えば合格する", func(t *testing.T) {
		t.Parallel()
		needs := `{"changes": {"result": "success", "outputs": {"run": "[\"always\",\"go\"]"}}, "call-always": {"result": "success"}, "call-go": {"result": "success"}}`
		var out bytes.Buffer
		require.NoError(t, runPR("judge", pr, g, d, b, envOf(map[string]string{"NEEDS": needs}), &out))
		assert.Contains(t, out.String(), "| go | はい | はい | success | ✅ |")
	})

	t.Run("--base・--head・--base-ref のどれかが無ければ errUsage を返す", func(t *testing.T) {
		t.Parallel()
		o := pr
		o.baseRef = ""
		require.ErrorIs(t, runPR("judge", o, g, d, b, envOf(nil), &bytes.Buffer{}), errUsage)
	})

	t.Run("changes に --output が無ければ errUsage を返す", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, runPR("changes", pr, g, d, b, envOf(nil), &bytes.Buffer{}), errUsage)
	})
}

func Test_runLine(t *testing.T) {
	t.Parallel()

	g := repoOf(repoDecl, nil).reader()
	d, b, err := readDecls(g, "head")
	require.NoError(t, err)

	t.Run("線への push で木の検査が success なら合格する", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		o := options{event: "push", ref: "refs/heads/release/v0.2.0"}
		require.NoError(t, runLine(o, d, b, envOf(map[string]string{"NEEDS": `{"call-go": {"result": "success"}}`}), &out))
		assert.Contains(t, out.String(), "| go | はい | はい | success | ✅ |")
	})

	t.Run("push でなければ errEvent を返す", func(t *testing.T) {
		t.Parallel()
		o := options{event: "pull_request", ref: "refs/heads/release/v0.2.0"}
		require.ErrorIs(t, runLine(o, d, b, envOf(nil), &bytes.Buffer{}), errEvent)
	})

	t.Run("ref が線のブランチでなければ errEvent を返す", func(t *testing.T) {
		t.Parallel()
		for _, ref := range []string{"refs/tags/release/v0.2.0", "refs/heads/feature/x"} {
			require.ErrorIs(t, runLine(options{event: "push", ref: ref}, d, b, envOf(nil), &bytes.Buffer{}), errEvent)
		}
	})
}
