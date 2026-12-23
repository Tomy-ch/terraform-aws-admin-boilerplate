package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/misetoml"
)

var testAgentTools = map[string]string{"aqua:rtk-ai/rtk": "rtk"}

const agentMise = "[tools]\n\"aqua:rtk-ai/rtk\" = \"1.3.0\"\n"

// agentTree は、探す経路を持つ木を作り、files を書いて root を返します。
func agentTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	base := map[string]string{
		miseFile:                    agentMise,
		".makefiles/a.mk":           "lint:\n\t@true\n",
		".github/workflows/ci.yaml": "on: push\n",
		"docker/tools/Dockerfile":   "FROM scratch\n",
		".lefthook.yaml":            "pre-commit: {}\n",
	}
	for k, v := range files {
		base[k] = v
	}
	for rel, body := range base {
		p := filepath.Join(root, rel)
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o700))
		require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
	}

	return root
}

func entriesOf(t *testing.T, mise string) []misetoml.Entry {
	t.Helper()
	e, err := misetoml.Parse([]byte(mise))
	require.NoError(t, err)

	return e
}

func Test_checkAgentTools(t *testing.T) {
	t.Parallel()

	t.Run("宣言されていて、どの経路にも現れなければ、探したファイルの数を返す", func(t *testing.T) {
		t.Parallel()
		root := agentTree(t, nil)
		n, err := checkAgentTools(root, entriesOf(t, agentMise), testAgentTools, agentScanRoots)

		require.NoError(t, err)
		assert.Equal(t, 4, n)
	})

	t.Run("表が空なら errNoAgentTool", func(t *testing.T) {
		t.Parallel()
		_, err := checkAgentTools(agentTree(t, nil), entriesOf(t, agentMise), map[string]string{}, agentScanRoots)
		require.ErrorIs(t, err, errNoAgentTool)
	})

	t.Run("表の道具が mise.toml に無ければ errAgentToolOrphan", func(t *testing.T) {
		t.Parallel()
		_, err := checkAgentTools(agentTree(t, nil), entriesOf(t, "[tools]\ngo = \"1.27.1\"\n"), testAgentTools, agentScanRoots)
		require.ErrorIs(t, err, errAgentToolOrphan)
	})

	t.Run("探す経路が無ければ errNoAgentScan（範囲を黙って縮めない）", func(t *testing.T) {
		t.Parallel()
		_, err := checkAgentTools(agentTree(t, nil), entriesOf(t, agentMise), testAgentTools, []string{".makefiles", "no-such"})
		require.ErrorIs(t, err, errNoAgentScan)
	})

	t.Run("探す経路にファイルが1つも無ければ errNoAgentScan", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(root, "empty"), 0o700))
		_, err := checkAgentTools(root, entriesOf(t, agentMise), testAgentTools, []string{"empty"})
		require.ErrorIs(t, err, errNoAgentScan)
	})

	t.Run("コマンドの名前か鍵が現れたら、ファイルと行を名指して errAgentToolUsed", func(t *testing.T) {
		t.Parallel()
		for name, tc := range map[string]struct {
			file, body, want string
		}{
			"make のレシピ":   {file: ".makefiles/b.mk", body: "x:\n\t@rtk git diff\n", want: ".makefiles/b.mk:2"},
			"lefthook":    {file: ".lefthook.yaml", body: "pre-commit:\n  run: rtk ls\n", want: ".lefthook.yaml:2"},
			"workflow の鍵": {file: ".github/workflows/ci.yaml", body: "on: push\ntools: aqua:rtk-ai/rtk\n", want: ".github/workflows/ci.yaml:2"},
			"Dockerfile":  {file: "docker/tools/Dockerfile", body: "RUN mise install rtk\n", want: "docker/tools/Dockerfile:1"},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				root := agentTree(t, map[string]string{tc.file: tc.body})
				_, err := checkAgentTools(root, entriesOf(t, agentMise), testAgentTools, agentScanRoots)

				require.ErrorIs(t, err, errAgentToolUsed)
				assert.Contains(t, err.Error(), tc.want)
			})
		}
	})

	t.Run("語の一部の rtk は呼び出しではない", func(t *testing.T) {
		t.Parallel()
		root := agentTree(t, map[string]string{".makefiles/b.mk": "artk:\nrtkx:\nx-rtk-y:\n"})
		_, err := checkAgentTools(root, entriesOf(t, agentMise), testAgentTools, agentScanRoots)
		require.NoError(t, err)
	})

	t.Run("node_modules の下と NUL を含むファイルは探さない", func(t *testing.T) {
		t.Parallel()
		root := agentTree(t, map[string]string{
			"docker/tools/node/node_modules/x/README.md": "rtk\n",
			"docker/tools/font.woff":                     "\x00\x01rtk\n",
		})
		n, err := checkAgentTools(root, entriesOf(t, agentMise), testAgentTools, agentScanRoots)

		require.NoError(t, err)
		assert.Equal(t, 5, n, "NUL を含むファイルは数えるが中身を照らさない。node_modules の下は数えない")
	})
}

func Test_grepFile(t *testing.T) {
	t.Parallel()

	re := []*regexp.Regexp{regexp.MustCompile(`b`)}
	t.Run("当たる行の番号を返す", func(t *testing.T) {
		t.Parallel()
		p := filepath.Join(t.TempDir(), "f")
		require.NoError(t, os.WriteFile(p, []byte("a\nb\nab\n"), 0o600))
		got, err := grepFile(p, re)
		require.NoError(t, err)
		assert.Equal(t, []int{2, 3}, got)
	})

	t.Run("NUL を含むファイルは照らさない", func(t *testing.T) {
		t.Parallel()
		p := filepath.Join(t.TempDir(), "f")
		require.NoError(t, os.WriteFile(p, []byte("b\x00\nb\n"), 0o600))
		got, err := grepFile(p, re)
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("読めなければエラー", func(t *testing.T) {
		t.Parallel()
		_, err := grepFile(filepath.Join(t.TempDir(), "無い"), re)
		require.ErrorIs(t, err, os.ErrNotExist)
	})
}

func Test_runAgentCheck(t *testing.T) {
	t.Parallel()

	t.Run("通れば道具とファイルの数を出す", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		require.NoError(t, runAgentCheck(agentTree(t, nil), &out, testAgentTools, agentScanRoots))
		assert.Contains(t, out.String(), "エージェント専用の道具 1 件")
		assert.Contains(t, out.String(), "4 ファイル")
	})

	t.Run("落ちたら何も出さずにエラーを返す", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		root := agentTree(t, map[string]string{".makefiles/b.mk": "x:\n\trtk ls\n"})
		require.ErrorIs(t, runAgentCheck(root, &out, testAgentTools, agentScanRoots), errAgentToolUsed)
		assert.Empty(t, out.String())
	})

	t.Run("mise.toml を読めなければエラー", func(t *testing.T) {
		t.Parallel()
		root := agentTree(t, nil)
		require.NoError(t, os.Remove(filepath.Join(root, miseFile)))
		require.Error(t, runAgentCheck(root, &bytes.Buffer{}, testAgentTools, agentScanRoots))
	})
}
