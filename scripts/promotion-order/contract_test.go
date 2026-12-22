package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
)

func Test_runContract(t *testing.T) {
	t.Parallel()

	t.Run("先行を持つ宛先ごとに、先行の apply の workflow と両 root の job を出し、GitHub の入力は要らない", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(dir, ".github", "settings"), 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(dir, branchdecl.File), []byte(branchesJSON), 0o600))
		var out bytes.Buffer
		code := run([]string{"contract"}, func(string) string { return "" }, nil, testRoot, dir, &out)
		require.Equal(t, 0, code, out.String())
		assert.Equal(t, strings.Join([]string{
			"promotion-order: contract production develop terraform-apply-dev.yaml apply-dev-identity",
			"promotion-order: contract production develop terraform-apply-dev.yaml apply-dev-workload",
			"promotion-order: contract production staging terraform-apply-stg.yaml apply-stg-identity",
			"promotion-order: contract production staging terraform-apply-stg.yaml apply-stg-workload",
			"promotion-order: verdict accept",
		}, "\n")+"\n", out.String())
	})

	t.Run("契約は gate が探す先行の名前と同じ", func(t *testing.T) {
		t.Parallel()
		dir := writeDecl(t)
		ps, err := predecessors(readDecl(t, dir), "production", dir)
		require.NoError(t, err)
		var out bytes.Buffer
		require.NoError(t, runContract(dir, nil, &out))
		for _, p := range ps {
			for _, j := range p.jobs {
				assert.Contains(t, out.String(), "production "+p.branch+" "+p.workflow+" "+j+"\n")
			}
		}
	})

	t.Run("先行を持つ宛先が無ければ、0件の契約で成功しない", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(dir, ".github", "settings"), 0o750))
		decl := strings.Replace(branchesJSON, `, "after": ["develop", "staging"]`, "", 1)
		require.NotEqual(t, branchesJSON, decl)
		require.NoError(t, os.WriteFile(filepath.Join(dir, branchdecl.File), []byte(decl), 0o600))
		var out bytes.Buffer
		err := runContract(dir, nil, &out)
		require.ErrorIs(t, err, errUsage)
		assert.Empty(t, out.String())
	})

	t.Run("宣言を読めなければ入力の誤り", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, runContract(t.TempDir(), nil, &bytes.Buffer{}), errUsage)
	})

	t.Run("引数を取らない", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, runContract(writeDecl(t), []string{"x"}, &bytes.Buffer{}), errUsage)
	})
}

func Test_predecessorsOf(t *testing.T) {
	t.Parallel()

	t.Run("木を読まずに、先行と apply の workflow と job を返す", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(dir, ".github", "settings"), 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(dir, branchdecl.File), []byte(branchesJSON), 0o600))
		ps, err := predecessorsOf(readDecl(t, dir), "production")
		require.NoError(t, err)
		assert.Equal(t, []predecessor{devPred(), stgPred()}, ps)
	})

	t.Run("先行を持たない宛先は入力の誤り", func(t *testing.T) {
		t.Parallel()
		_, err := predecessorsOf(readDecl(t, writeDecl(t)), "staging")
		require.ErrorIs(t, err, errUsage)
	})
}
