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
const pathsWorkflow = "on:\n  workflow_call:\njobs:\n  check:\n    runs-on: ubuntu-24.04\n    steps:\n      - run: make versions-check\n"

// pathsCovering は、workflow の読む入力をすべて覆う paths。
var pathsCovering = []string{
	".github/**", "Makefile", ".makefiles/**", "mise.toml", "mise.lock", "python/**", "conftest/hcl/layer/decl.json",
	"docker/**", "docker-compose.yaml", ".lefthook.yaml", "scripts/**",
}

// writeTree は、root に、root からの相対パスと中身の組 files を置きます。
func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for p, body := range files {
		full := filepath.Join(root, filepath.FromSlash(p))
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o750))
		require.NoError(t, os.WriteFile(full, []byte(body), 0o600))
	}
}

// writeChecksDecl は、root に、検査 name を paths で宣言した checks.json と、その workflow を置きます。
func writeChecksDecl(t *testing.T, root, name string, paths []string) {
	t.Helper()
	decl, err := json.Marshal(map[string]any{"checks": []map[string]any{
		{"name": name, "workflow": "versions-check.yaml", "paths": paths, "scope": "tree", "required": true},
	}})
	require.NoError(t, err)
	writeTree(t, root, map[string]string{checksdecl.File: string(decl), ".github/workflows/versions-check.yaml": pathsWorkflow})
}

func Test_pathsInputs(t *testing.T) {
	t.Parallel()

	t.Run("宣言と写し先と道具を入力にし、無い経路はファイルとして入力にする", func(t *testing.T) {
		t.Parallel()
		got, err := pathsInputs(t.TempDir())
		require.NoError(t, err)
		for _, want := range []string{miseFile, "mise.lock", pyToolsReqs, layerDeclFile, setupMiseAction, toolsDockerfile,
			hostToolsMake, "scripts/go.mod", "docker/tools/node/", "python/", "docker/", "Makefile", ".github",
			"scripts/toolchain/versions/", "scripts/toolchain/pin-mise/", "scripts/toolchain/pin-pnpm/", "scripts/toolchain/node-tools/", "scripts/toolchain/python-tools/", "scripts/lib/"} {
			assert.Contains(t, got, checksdecl.PathInput(want))
		}
	})

	t.Run("写しの規則の写し先をすべて入力にする", func(t *testing.T) {
		t.Parallel()
		got, err := pathsInputs(t.TempDir())
		require.NoError(t, err)
		rs := rules(declared{})
		require.NotEmpty(t, rs)
		for _, r := range rs {
			assert.Contains(t, got, checksdecl.PathInput(r.file))
		}
	})

	t.Run("在る agentScanRoots のディレクトリは、その下のどの深さも入力にする", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, map[string]string{".github/x": "", "Makefile": ""})
		got, err := pathsInputs(root)
		require.NoError(t, err)
		assert.Contains(t, got, checksdecl.PathInput(".github/"))
		assert.Contains(t, got, checksdecl.PathInput("Makefile"))
		assert.NotContains(t, got, checksdecl.PathInput(".github"))
	})

	t.Run("mise の設定と .dockerignore は在るファイルだけを、conf.d は在るディレクトリだけを入力にする", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, map[string]string{".mise.toml": "", ".dockerignore": "", ".config/mise/conf.d/a.toml": "", "mise.local.toml/x": ""})
		got, err := pathsInputs(root)
		require.NoError(t, err)
		assert.Contains(t, got, checksdecl.PathInput(".mise.toml"))
		assert.Contains(t, got, checksdecl.PathInput(dockerIgnore))
		assert.Contains(t, got, checksdecl.PathInput(".config/mise/conf.d/"))
		assert.NotContains(t, got, checksdecl.PathInput("mise.local.toml"), "ディレクトリは設定ファイルではない")
		assert.NotContains(t, got, checksdecl.PathInput(".tool-versions"), "無い候補は入力にしない")
		assert.NotContains(t, got, checksdecl.PathInput(".mise/conf.d/"), "無い conf.d は入力にしない")
	})

	t.Run("在るかを確かめられなければ ErrCoverage", func(t *testing.T) {
		t.Parallel()
		root := filepath.Join(t.TempDir(), "file")
		require.NoError(t, os.WriteFile(root, nil, 0o600))
		_, err := pathsInputs(root)
		require.ErrorIs(t, err, checksdecl.ErrCoverage)
	})
}

func Test_pathsInputsWith(t *testing.T) {
	t.Parallel()

	got, err := pathsInputsWith(t.TempDir(), []rule{{file: "x/only-here"}})
	require.NoError(t, err)
	assert.Contains(t, got, checksdecl.PathInput("x/only-here"), "規則の写し先は入力の組み立てに渡る")

	root := t.TempDir()
	want, err := pathsInputsWith(root, rules(declared{}))
	require.NoError(t, err)
	prod, err := pathsInputs(root)
	require.NoError(t, err)
	assert.Equal(t, want, prod, "pathsInputs は本物の写しの規則を渡す（規則を渡さなければ入力の列が短くなる）")
}

func Test_ruleFiles(t *testing.T) {
	t.Parallel()

	assert.Equal(t, []string{"x/only-here", toolsDockerfile}, ruleFiles([]rule{{file: "x/only-here"}, {file: toolsDockerfile}}))
	assert.Empty(t, ruleFiles(nil))
}

func Test_statPath(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeTree(t, root, map[string]string{"d/f": ""})

	for _, c := range []struct {
		name        string
		p           string
		exists, dir bool
	}{
		{"ファイルは在りディレクトリでない", "d/f", true, false},
		{"ディレクトリは在りディレクトリである", "d", true, true},
		{"無ければ在らず、失敗にしない", "none", false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			exists, dir, err := statPath(root, c.p)
			require.NoError(t, err)
			assert.Equal(t, c.exists, exists)
			assert.Equal(t, c.dir, dir)
		})
	}

	t.Run("無いこと以外の失敗は p を名指す ErrCoverage", func(t *testing.T) {
		t.Parallel()
		_, _, err := statPath(root, "d/f/x")
		require.ErrorIs(t, err, checksdecl.ErrCoverage)
		assert.Contains(t, err.Error(), "d/f/x")
	})
}

func Test_checkPaths(t *testing.T) {
	t.Parallel()

	repo := func(t *testing.T, name string, paths []string, files map[string]string) string {
		t.Helper()
		root := t.TempDir()
		writeChecksDecl(t, root, name, paths)
		writeTree(t, root, files)
		return root
	}

	t.Run("paths が workflow の読む入力をすべて覆えば通る", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, checkPaths(repo(t, pathsCheck, pathsCovering, nil)))
	})

	t.Run("paths が空なら常に走るので通る", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, checkPaths(repo(t, pathsCheck, []string{}, map[string]string{".mise.toml": ""})))
	})

	for _, c := range []struct{ drop, input string }{
		{"mise.lock", "mise.lock"},
		{"python/**", pyToolsReqs},
		{"docker/**", toolsDockerfile},
		{"scripts/**", "scripts/toolchain/pin-pnpm/"},
	} {
		t.Run(c.drop+" を外すと "+c.input+" を名指して失敗する", func(t *testing.T) {
			t.Parallel()
			paths := slices.DeleteFunc(slices.Clone(pathsCovering), func(p string) bool { return p == c.drop })
			err := checkPaths(repo(t, pathsCheck, paths, nil))
			require.ErrorIs(t, err, checksdecl.ErrCoverage)
			assert.Contains(t, err.Error(), c.input)
		})
	}

	for _, c := range []struct{ file, input string }{
		{".mise.toml", ".mise.toml"},
		{".config/mise/conf.d/a.toml", ".config/mise/conf.d/"},
	} {
		t.Run("在る mise の設定 "+c.file+" を paths が覆わなければ "+c.input+" を名指して失敗する", func(t *testing.T) {
			t.Parallel()
			err := checkPaths(repo(t, pathsCheck, pathsCovering, map[string]string{c.file: ""}))
			require.ErrorIs(t, err, checksdecl.ErrCoverage)
			assert.Contains(t, err.Error(), c.input)
		})
	}

	t.Run("checks.json に検査が無ければ失敗する", func(t *testing.T) {
		t.Parallel()
		err := checkPaths(repo(t, "other", pathsCovering, nil))
		require.ErrorIs(t, err, checksdecl.ErrCoverage)
		assert.Contains(t, err.Error(), pathsCheck)
	})
}
