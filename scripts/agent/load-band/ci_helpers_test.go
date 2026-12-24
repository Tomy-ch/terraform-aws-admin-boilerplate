package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/checksdecl"
)

func Test_indexDecl(t *testing.T) {
	t.Parallel()

	t.Run("index の checks.json を読み、項と宣言を返す", func(t *testing.T) {
		t.Parallel()

		entries, decl, err := indexDecl(newFakeIndex(testChecks, "go-test.yaml"))
		require.NoError(t, err)
		assert.Contains(t, entries, ".github/workflows/go-test.yaml")
		require.Len(t, decl.Checks, 3)
		assert.Equal(t, "go-test", decl.Checks[0].Name)
	})

	t.Run("checks.json が index に無ければ errIndexEntry を返す", func(t *testing.T) {
		t.Parallel()

		_, _, err := indexDecl(newFakeIndex(""))
		require.ErrorIs(t, err, errIndexEntry)
	})

	t.Run("checks.json が通常のファイルでなければ errIndexEntry を返す", func(t *testing.T) {
		t.Parallel()

		idx := newFakeIndex(testChecks)
		idx.items[".github/settings/checks.json"] = indexEntry{mode: "120000", blob: "decl"}
		_, _, err := indexDecl(idx)
		require.ErrorIs(t, err, errIndexEntry)
	})

	t.Run("checks.json を解釈できなければ ErrDecl を返す", func(t *testing.T) {
		t.Parallel()

		_, _, err := indexDecl(newFakeIndex("{"))
		require.ErrorIs(t, err, checksdecl.ErrDecl)
	})

	t.Run("checks.json に検査が1つも無ければ ErrNoChecks を返す", func(t *testing.T) {
		t.Parallel()

		_, _, err := indexDecl(newFakeIndex(`{"checks":[]}`))
		require.ErrorIs(t, err, checksdecl.ErrNoChecks)
	})
}

func Test_anyPathMatches(t *testing.T) {
	t.Parallel()

	t.Run("どれかのファイルがどれかの glob に当たれば真", func(t *testing.T) {
		t.Parallel()

		assert.True(t, anyPathMatches([]string{"docs/**", "usecases/**"}, []string{"scripts/a.go", "usecases/x/main.tf"}))
	})

	t.Run("どのファイルも当たらなければ偽", func(t *testing.T) {
		t.Parallel()

		assert.False(t, anyPathMatches([]string{"usecases/**"}, []string{"scripts/a.go"}))
		assert.False(t, anyPathMatches([]string{"usecases/**"}, nil))
		assert.False(t, anyPathMatches(nil, []string{"usecases/x/main.tf"}))
	})
}
