package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/checksdecl"
)

// pathsWorkflow は、pathsCheck を走らせる workflow の fixture。リポジトリの中の action を呼ばないので、workflow の
// 入力は gate の定義と自身だけになる。
const pathsWorkflow = "on:\n  workflow_call:\njobs:\n  check:\n    runs-on: ubuntu-24.04\n    steps:\n      - run: make tool-cooldown-gate\n"

// pathsCovering は、gate と workflow の読む入力をすべて覆う paths。
var pathsCovering = []string{
	".github/settings/checks.json", ".github/workflows/**", "Makefile", ".makefiles/**",
	"mise.toml", ".tflint.hcl", "providers/.terraform.lock.hcl", ".github/tool-cooldown-bypass.toml",
	"scripts/toolchain/tool-cooldown/**", "scripts/lib/**", "scripts/go.mod", "scripts/go.sum",
}

// writeChecksDecl は、dir に、検査 name を paths で宣言した checks.json と、その workflow を置きます。
func writeChecksDecl(t *testing.T, dir, name string, paths []string) {
	t.Helper()
	decl, err := json.Marshal(map[string]any{"checks": []map[string]any{
		{"name": name, "workflow": "tool-cooldown.yaml", "paths": paths, "scope": "change", "required": true},
	}})
	require.NoError(t, err)
	for p, body := range map[string]string{checksdecl.File: string(decl), ".github/workflows/tool-cooldown.yaml": pathsWorkflow} {
		full := filepath.Join(dir, filepath.FromSlash(p))
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o750))
		require.NoError(t, os.WriteFile(full, []byte(body), 0o600))
	}
}

func Test_checkPaths(t *testing.T) {
	t.Parallel()

	t.Run("入力は、読み手の宣言とバイパス lockfile をそれ自身として持つ", func(t *testing.T) {
		t.Parallel()
		want := checksdecl.PathInputs(append(declarationPaths(), bypassFile)...)
		assert.Equal(t, want, pathsInputs[:len(want)])
	})

	repo := func(t *testing.T, name string, paths []string) string {
		t.Helper()
		dir := t.TempDir()
		writeChecksDecl(t, dir, name, paths)
		return dir
	}

	t.Run("paths が gate の読む入力をすべて覆えば通る", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, checkPaths(repo(t, pathsCheck, pathsCovering)))
	})

	t.Run("paths が空なら常に走るので通る", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, checkPaths(repo(t, pathsCheck, []string{})))
	})

	for _, c := range []struct{ drop, input string }{
		{".github/tool-cooldown-bypass.toml", bypassFile},
		{".makefiles/**", semgrepFile},
		{"providers/.terraform.lock.hcl", providerLockFile},
		{"scripts/toolchain/tool-cooldown/**", "scripts/toolchain/tool-cooldown/"},
	} {
		t.Run(c.drop+" を外すと "+c.input+" を名指して失敗する", func(t *testing.T) {
			t.Parallel()
			paths := slices.DeleteFunc(slices.Clone(pathsCovering), func(p string) bool { return p == c.drop })
			err := checkPaths(repo(t, pathsCheck, paths))
			require.ErrorIs(t, err, checksdecl.ErrCoverage)
			assert.Contains(t, err.Error(), c.input)
		})
	}

	t.Run("checks.json に検査が無ければ失敗する", func(t *testing.T) {
		t.Parallel()
		err := checkPaths(repo(t, "other", pathsCovering))
		require.ErrorIs(t, err, checksdecl.ErrCoverage)
		assert.Contains(t, err.Error(), pathsCheck)
	})
}
