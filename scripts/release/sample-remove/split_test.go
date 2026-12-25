package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/checksdecl"
)

func Test_pruneAction(t *testing.T) {
	t.Parallel()

	lines := func() []string {
		return []string{"# header", `"acme/scan@v1" = "bbbb"`, `"acme/shared@v2" = "cccc"`}
	}

	t.Run("参照されない action の pin の行を外し、外した pin を積む", func(t *testing.T) {
		t.Parallel()
		root, list := fixtureTree(t)
		p := plan{writes: map[string]string{}, deletes: []string{".github/workflows/scan.yaml"}}
		got, err := pruneAction(root, domain{name: "scan"}, "acme/scan", list, lines(), &p)
		require.NoError(t, err)
		assert.Equal(t, []string{"# header", `"acme/shared@v2" = "cccc"`}, got)
		assert.Equal(t, []string{"acme/scan@v1"}, p.droppedPins)
	})

	t.Run("参照が残る action は、行をそのまま返し、何も積まない", func(t *testing.T) {
		t.Parallel()
		root, list := fixtureTree(t)
		p := plan{writes: map[string]string{}}
		got, err := pruneAction(root, domain{name: "scan"}, "acme/scan", list, lines(), &p)
		require.NoError(t, err)
		assert.Equal(t, lines(), got)
		assert.Empty(t, p.droppedPins)
	})

	t.Run("版を持つ action は errVersionedAction、pin の無い action は errMissingPin を返す", func(t *testing.T) {
		t.Parallel()
		root, list := fixtureTree(t)
		p := plan{writes: map[string]string{}}
		_, err := pruneAction(root, domain{name: "x"}, "acme/scan@v1", list, lines(), &p)
		require.ErrorIs(t, err, errVersionedAction)
		_, err = pruneAction(root, domain{name: "x"}, "acme/none", list, lines(), &p)
		require.ErrorIs(t, err, errMissingPin)
		assert.Empty(t, p.droppedPins)
	})

	t.Run("pin が無ければ、workflow を読む前に errMissingPin を返す", func(t *testing.T) {
		t.Parallel()
		p := plan{writes: map[string]string{}}
		_, err := pruneAction(t.TempDir(), domain{name: "x"}, "acme/none", []string{".github/workflows/missing.yaml"}, lines(), &p)
		require.ErrorIs(t, err, errMissingPin)
		assert.NotErrorIs(t, err, errRead)
	})

	t.Run("参照を確かめる workflow を読めなければ errRead を返し、pin を積まず、入力の行も変えない", func(t *testing.T) {
		t.Parallel()
		p := plan{writes: map[string]string{}}
		in := lines()
		_, err := pruneAction(t.TempDir(), domain{name: "scan"}, "acme/scan", []string{".github/workflows/missing.yaml"}, in, &p)
		require.ErrorIs(t, err, errRead)
		assert.Empty(t, p.droppedPins)
		assert.Equal(t, lines(), in)
	})
}

func Test_pinKeys(t *testing.T) {
	t.Parallel()

	t.Run("prefix で始まる行の、引用の中の鍵を順に返す", func(t *testing.T) {
		t.Parallel()
		lines := []string{"# header", `"acme/scan@v1" = "b"`, `"acme/scanner@v1" = "c"`, `"acme/scan@v2" = "d"`}
		assert.Equal(t, []string{"acme/scan@v1", "acme/scan@v2"}, pinKeys(lines, `"acme/scan@`))
		assert.Empty(t, pinKeys(lines, `"acme/none@`))
	})
}

func Test_dropPrefixed(t *testing.T) {
	t.Parallel()

	t.Run("prefix で始まる行だけを外す", func(t *testing.T) {
		t.Parallel()
		lines := []string{"# header", `"acme/scan@v1" = "b"`, `"acme/scanner@v1" = "c"`}
		assert.Equal(t, []string{"# header", `"acme/scanner@v1" = "c"`}, dropPrefixed(lines, `"acme/scan@`))
	})
}

func Test_sourceCoverage(t *testing.T) {
	t.Parallel()

	tree := checksdecl.Check{Name: treeCheck, Paths: []string{"docs/**"}}

	t.Run("paths が見本の入力をすべて覆えば通す", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, sourceCoverage("terraform-gates", checksdecl.Check{Paths: []string{"docs/**"}}, tree))
	})

	t.Run("常に走る元の検査は、treeCheck も常に走るなら通し、paths を持てば errTreeAlways を返す", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, sourceCoverage("terraform-gates", checksdecl.Check{}, checksdecl.Check{Name: treeCheck}))
		require.ErrorIs(t, sourceCoverage("terraform-gates", checksdecl.Check{}, tree), errTreeAlways)
	})

	t.Run("paths が見本の入力を覆わなければ errSourcePaths を返す", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, sourceCoverage("terraform-gates", checksdecl.Check{Paths: []string{"usecases/**"}}, tree), errSourcePaths)
	})
}

func Test_missingPaths(t *testing.T) {
	t.Parallel()

	t.Run("have に無い path を、重ねずに現れた順で返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"b", "c"}, missingPaths([]string{"a"}, []string{"a", "b", "c", "b"}))
		assert.Empty(t, missingPaths([]string{"a", "b"}, []string{"b"}))
	})
}
