package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// makeRepo は、Makefile と .makefiles/x.mk を持つ木を作ります。
func makeRepo(t *testing.T, makefile, mk string) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, ".makefiles", "sub"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Makefile"), []byte(makefile), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".makefiles", "sub", "x.mk"), []byte(mk), 0o600))
	return dir
}

func Test_precheckMake(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		dir := makeRepo(t, "include .makefiles/sub/x.mk\n# .ONESHELL はコメント\n", "a:\n\t@$(MAKE) b\n\t-@echo ok\n")
		require.NoError(t, precheckMake(dir))
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		cases := map[string]string{
			"+ の接頭辞":           "a:\n\t@+echo x\n",
			".ONESHELL":        ".ONESHELL:\n",
			".SHELLFLAGS":      ".SHELLFLAGS := -ec\n",
			"file 関数":          "a:\n\t$(file >out,x)\n",
			"変数の値の $(MAKE)":    "SUB = $(MAKE) -C x\n",
			"make の定義を作る rule": "gen.mk: src\n\techo x > gen.mk\n",
		}
		for name, mk := range cases {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				require.ErrorIs(t, precheckMake(makeRepo(t, "", mk)), errPrecheck)
			})
		}

		t.Run("Makefile が無い", func(t *testing.T) {
			t.Parallel()
			dir := makeRepo(t, "", "")
			require.NoError(t, os.Remove(filepath.Join(dir, "Makefile")))
			require.ErrorIs(t, precheckMake(dir), errPrecheck)
		})
	})
}
