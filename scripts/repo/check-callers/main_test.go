package main

import (
	"bytes"
	"fmt" // remover:line
	"io/fs"
	"maps" // remover:line
	"os"
	"path/filepath"
	"slices"  // remover:line
	"strings" // remover:line
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/checkcallers"
	"scripts/lib/checksdecl"
	"scripts/lib/removedtree" // remover:line
)

const checks = `{"checks": [{"name": "a", "workflow": "a.yaml", "paths": [], "scope": "tree", "required": true}]}`

// tree は、検査 a を1つ持つ宣言と、印の間が空の手動の検証の workflow を root に置きます。files で上書きする（空なら消す）。
func tree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	all := map[string]string{
		".github/settings/checks.json":            checks,
		".github/workflows/a.yaml":                "on:\n  workflow_call:\njobs:\n  a:\n    permissions:\n      contents: read\n",
		".github/workflows/scheduled-verify.yaml": "jobs:\n  # check-callers:begin jobs\n  # check-callers:end\n",
	}
	for k, v := range files {
		all[k] = v
	}
	for k, v := range all {
		if v == "" {
			continue
		}
		p := filepath.Join(root, k)
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(v), 0o644))
	}
	return root
}

func read(t *testing.T, root, file string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, ".github/workflows", file))
	require.NoError(t, err)
	return string(b)
}

func Test_run(t *testing.T) {
	t.Parallel()

	for name, args := range map[string][]string{"引数が無い": nil, "知らないサブコマンド": {"check"}, "余分な引数": {"apply", "x"}} {
		t.Run(name+"なら usage で失敗する", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, run(args, t.TempDir(), &bytes.Buffer{}), errUsage)
		})
	}

	t.Run("workflow の印の間を宣言から書き換え、2回めは何も書き換えない", func(t *testing.T) {
		t.Parallel()
		root := tree(t, nil)
		var out bytes.Buffer
		require.NoError(t, run([]string{"apply"}, root, &out))
		assert.Equal(t, "✅ check-callers: workflow 1 件を確かめ、1 件を書き換えました\n", out.String())
		assert.Equal(t, "jobs:\n  # check-callers:begin jobs\n  call-a:\n    uses: ./.github/workflows/a.yaml\n    permissions:\n      contents: read\n  # check-callers:end\n", read(t, root, "scheduled-verify.yaml"))
		out.Reset()
		require.NoError(t, run([]string{"apply"}, root, &out))
		assert.Equal(t, "✅ check-callers: workflow 1 件を確かめ、0 件を書き換えました\n", out.String())
	})

	t.Run("線の検証の workflow は、印を持っていても書き換えの対象にしない", func(t *testing.T) {
		t.Parallel()
		lineVerify := "jobs:\n  # check-callers:begin jobs\n  call-old:\n    uses: ./.github/workflows/old.yaml\n  # check-callers:end\n"
		root := tree(t, map[string]string{".github/workflows/line-verify.yaml": lineVerify})
		var out bytes.Buffer
		require.NoError(t, run([]string{"apply"}, root, &out))
		assert.Equal(t, "✅ check-callers: workflow 1 件を確かめ、1 件を書き換えました\n", out.String())
		assert.Equal(t, lineVerify, read(t, root, "line-verify.yaml"))
		assert.Contains(t, read(t, root, "scheduled-verify.yaml"), "call-a:")
	})

	t.Run("宣言を読めなければ失敗する", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, run([]string{"apply"}, tree(t, map[string]string{".github/settings/checks.json": ""}), &bytes.Buffer{}), fs.ErrNotExist)
	})

	t.Run("宣言の形が誤っていれば失敗する", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, run([]string{"apply"}, tree(t, map[string]string{".github/settings/checks.json": `{"checks": [{"name": "a"}]}`}), &bytes.Buffer{}), checksdecl.ErrDecl)
	})

	t.Run("workflow の印が読めなければ失敗し、書き換えない", func(t *testing.T) {
		t.Parallel()
		root := tree(t, map[string]string{".github/workflows/scheduled-verify.yaml": "jobs:\n"})
		require.ErrorIs(t, run([]string{"apply"}, root, &bytes.Buffer{}), checkcallers.ErrMarkers)
		assert.Equal(t, "jobs:\n", read(t, root, "scheduled-verify.yaml"))
	})

	// remover:begin
	t.Run("2つ目の workflow の印が読めなければ、1つ目も書き換えない", func(t *testing.T) {
		t.Parallel()
		names := append(slices.Sorted(maps.Keys(removedtree.Excluded)), "a")
		decl := make([]string, 0, len(names))
		for _, name := range names {
			decl = append(decl, fmt.Sprintf(`{"name": %q, "workflow": "a.yaml", "paths": [], "scope": "tree", "required": true}`, name))
		}
		root := tree(t, map[string]string{".github/settings/checks.json": `{"checks": [` + strings.Join(decl, ",") + "]}", ".github/workflows/" + removedtree.Workflow: "jobs:\n"})
		before := read(t, root, "scheduled-verify.yaml")
		err := run([]string{"apply"}, root, &bytes.Buffer{})
		require.ErrorIs(t, err, checkcallers.ErrMarkers)
		require.ErrorContains(t, err, removedtree.Workflow)
		assert.Equal(t, "jobs:\n", read(t, root, removedtree.Workflow))
		assert.Equal(t, before, read(t, root, "scheduled-verify.yaml"))
	})
	// remover:end

	t.Run("workflow が無ければ失敗する", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, run([]string{"apply"}, tree(t, map[string]string{".github/workflows/scheduled-verify.yaml": ""}), &bytes.Buffer{}), fs.ErrNotExist)
	})

	t.Run("呼ばれる側の workflow が無ければ、どの workflow も書き換えない", func(t *testing.T) {
		t.Parallel()
		root := tree(t, map[string]string{".github/workflows/a.yaml": ""})
		before := read(t, root, "scheduled-verify.yaml")
		require.ErrorIs(t, run([]string{"apply"}, root, &bytes.Buffer{}), fs.ErrNotExist)
		assert.Equal(t, before, read(t, root, "scheduled-verify.yaml"))
	})
}
