package main

import (
	"bufio"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/agentrules"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// fixtureDir は、宣言から独立した期待（scripts/lib/agentrules の fixture）の置き場。
var fixtureDir = filepath.Join("..", "lib", "agentrules", "testdata")

// fixture は、testdata/verdicts.jsonl の1件のうち guard が読む欄。
type fixture struct {
	Note     string             `json:"note"`
	Tool     string             `json:"tool"`
	Command  string             `json:"command"`
	Cwd      string             `json:"cwd"`
	Guard    agentrules.Verdict `json:"guard"`
	Combined agentrules.Verdict `json:"combined"`
	Static   agentrules.Verdict `json:"claude_static"`
	NoGuard  agentrules.Verdict `json:"no_guard"`
}

// loadFixtures は、fixture を読みます。
func loadFixtures(t *testing.T) []fixture {
	t.Helper()

	f, err := os.Open(filepath.Join(fixtureDir, "verdicts.jsonl"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = f.Close() })
	var out []fixture
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		var fx fixture
		require.NoError(t, json.Unmarshal(sc.Bytes(), &fx))
		out = append(out, fx)
	}
	require.NoError(t, sc.Err())
	require.NotEmpty(t, out)

	return out
}

// buildTrees は、fixture のテスト用の木（S・T・B と、Makefile の無い E）を t.TempDir() に建て、その親を返します。
func buildTrees(t *testing.T) string {
	t.Helper()

	root := t.TempDir()
	src := filepath.Join(fixtureDir, "trees")
	require.NoError(t, filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(root, rel), 0o750)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}

		return os.WriteFile(filepath.Join(root, rel), b, 0o600)
	}))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "E"), 0o750))

	return root
}

// treeGuard は、テスト用の木の親 root の上の guard。木の直下は root の直下の段（S・T・B・E）とする。
func treeGuard(root, cwd string) guard {
	top := func(dir string) (string, error) {
		rel, err := filepath.Rel(root, dir)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			return "", xerrors.New("木の外")
		}

		return filepath.Join(root, strings.Split(rel, string(filepath.Separator))[0]), nil
	}
	tree, _ := top(cwd)

	return guard{project: filepath.Join(root, "S"), tree: tree, cwd: cwd, toplevel: top}
}

func Test_guard_decide(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("fixture の guard の列と合い、combined はそれと claude_static の強い方、no_guard は claude_static と同じ", func(t *testing.T) {
			t.Parallel()
			root := buildTrees(t)
			for _, fx := range loadFixtures(t) {
				if fx.Tool != "Bash" {
					assert.Equal(t, agentrules.None, fx.Guard, fx.Note)

					continue
				}
				cwd := filepath.Join(root, filepath.FromSlash(fx.Cwd))
				got := treeGuard(root, cwd).decide(fx.Command, cwd)
				assert.Equal(t, fx.Guard, got.Verdict, "%s: %s（%s）", fx.Note, fx.Command, got.ID)
				assert.Equal(t, fx.Combined, agentrules.Stronger(fx.Static, got.Verdict), fx.Note)
				assert.Equal(t, fx.Static, fx.NoGuard, fx.Note)
			}
		})

		t.Run("deny と ask には行の ID と理由を添える", func(t *testing.T) {
			t.Parallel()
			root := buildTrees(t)
			cwd := filepath.Join(root, "S")
			got := treeGuard(root, cwd).decide("git commit -m x --amend", cwd)
			assert.Equal(t, "git.amend", got.ID)
			assert.NotEmpty(t, got.Reason)
			got = treeGuard(root, cwd).decide("make ci-trail RAW=1", cwd)
			assert.Equal(t, decMakeUnmask, got)
		})
	})
}
