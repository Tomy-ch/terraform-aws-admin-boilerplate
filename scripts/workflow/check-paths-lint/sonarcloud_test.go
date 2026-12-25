package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/checksdecl"
	"scripts/lib/makedb"
)

func Test_sonarPaths(t *testing.T) {
	t.Parallel()

	t.Run("直下のディレクトリ（docs を除く）と直下の Markdown でないファイルを字の順に重ねずに並べる", func(t *testing.T) {
		t.Parallel()
		got, findings, err := sonarPaths("", checksdecl.Check{}, makedb.DB{}, []string{
			"b/x.go", "README.md", "docs/a.md", "a/y/z.tf", "b/c.md", "Makefile", ".github/w.yaml",
		})
		require.NoError(t, err)
		assert.Empty(t, findings)
		assert.Equal(t, []string{".github/**", "Makefile", "a/**", "b/**"}, got)
	})

	t.Run("登録されている", func(t *testing.T) {
		t.Parallel()
		assert.Contains(t, derivers, "sonarcloud")
	})
}
