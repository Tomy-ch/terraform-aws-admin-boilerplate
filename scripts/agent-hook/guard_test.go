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
	"terraform-aws-boilerplate/scripts/lib/makedecl"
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
	GuardID  string             `json:"guard_id"`
	// GuardUnknown は、判定が行の Unknown（要る語が字面で決まらない）から来ること。
	GuardUnknown bool     `json:"guard_unknown"`
	Trees        []string `json:"trees"`
}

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
		require.Contains(t, []string{"Bash", "Edit"}, fx.Tool, fx.Note)
		out = append(out, fx)
	}
	require.NoError(t, sc.Err())
	require.NotEmpty(t, out)

	return out
}

// buildTrees は、fixture のテスト用の木（S・T・B・O・P と、Makefile の無い E）を t.TempDir() に建て、その親を返します。
func buildTrees(t *testing.T) string {
	t.Helper()

	return buildSomeTrees(t, nil)
}

// buildSomeTrees は、only に挙げた木（nil ならすべて）を t.TempDir() に建て、その親を返します。
func buildSomeTrees(t *testing.T, only map[string]bool) string {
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
		if top, _, _ := strings.Cut(filepath.ToSlash(rel), "/"); only != nil && rel != "." && !only[top] {
			if d.IsDir() {
				return filepath.SkipDir
			}

			return nil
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
	if only == nil || only["E"] {
		require.NoError(t, os.MkdirAll(filepath.Join(root, "E"), 0o750))
	}

	return root
}

// treeGuard は、テスト用の木の親 root の上の guard。木の直下は root の直下の段（S・T・B・E・O・P）とする。
func treeGuard(root, cwd string) guard {
	top := func(dir string) (string, error) {
		rel, err := filepath.Rel(root, dir)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			return "", errNoToplevel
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

		t.Run("fixture の guard の列と、判定を決める行の ID と合い、combined はそれと claude_static の強い方、no_guard は claude_static と同じ", func(t *testing.T) {
			t.Parallel()
			for _, fx := range loadFixtures(t) {
				if fx.Tool != "Bash" {
					assert.Equal(t, agentrules.None, fx.Guard, fx.Note)

					continue
				}
				// 件が挙げた木（と cwd の S）だけを建てる。trees の漏れは lib/agentrules の checkFixture が捕まえる（../X を含むコマンドは X を trees に持つ）。
				only := map[string]bool{"S": true}
				for _, tr := range fx.Trees {
					only[tr] = true
				}
				root := buildSomeTrees(t, only)
				assertTreeShapes(t, root, fx)
				cwd := filepath.Join(root, filepath.FromSlash(fx.Cwd))
				got := treeGuard(root, cwd).decide(fx.Command, cwd)
				assert.Equal(t, fx.Guard, got.Verdict, "%s: %s（%s）", fx.Note, fx.Command, got.ID)
				assert.Equal(t, fx.GuardID, got.ID, "%s: %s", fx.Note, fx.Command)
				assert.Equal(t, fx.GuardUnknown, got.Unknown, "%s: guard_unknown: %s", fx.Note, fx.Command)
				assert.Equal(t, fx.Combined, agentrules.Stronger(fx.Static, got.Verdict), fx.Note)
				assert.Equal(t, fx.Static, fx.NoGuard, fx.Note)
			}
		})

		t.Run("起動の判定が panic すれば、その起動だけを判定せず、ほかの起動の deny と ID を保つ", func(t *testing.T) {
			t.Parallel()
			root := buildTrees(t)
			cwd := filepath.Join(root, "S")
			g := treeGuard(root, cwd)
			g.toplevel = func(string) (string, error) { panic("木の問い合わせ") }
			assert.Equal(t, agentrules.None, g.decide("git -C ../T push origin x", cwd).Verdict)
			for _, cmd := range []string{"git -C ../T push origin x; git rebase main", "git rebase main; git -C ../T push origin x"} {
				got := g.decide(cmd, cwd)
				assert.Equal(t, agentrules.Deny, got.Verdict, cmd)
				assert.Equal(t, "git.rebase", got.ID, cmd)
			}
		})

		t.Run("deny と ask には行の ID と理由を添える", func(t *testing.T) {
			t.Parallel()
			root := buildTrees(t)
			cwd := filepath.Join(root, "S")
			got := treeGuard(root, cwd).decide("git push --tags", cwd)
			assert.Equal(t, "git.push.tag", got.ID)
			assert.NotEmpty(t, got.Reason)
			got = treeGuard(root, cwd).decide("make ci-trail RAW=1", cwd)
			assert.Equal(t, decMakeUnmask, got)
		})
	})
}

// assertTreeShapes は、件が挙げた B と E の木が在り、判定とは別に、B は宣言の形が読めない木、E は Makefile の無い木で
// あることを確かめます（trees の漏れで、木が無いことによる同じ判定に置き換わらないように）。
func assertTreeShapes(t *testing.T, root string, fx fixture) {
	t.Helper()
	for _, tr := range fx.Trees {
		dir := filepath.Join(root, tr)
		switch tr {
		case "B":
			require.DirExists(t, dir, fx.Note)
			require.FileExists(t, filepath.Join(dir, "Makefile"), fx.Note)
			_, err := makedecl.Read(dir)
			require.ErrorIs(t, err, makedecl.ErrShape, fx.Note)
		case "E":
			require.DirExists(t, dir, fx.Note)
			require.NoFileExists(t, filepath.Join(dir, "Makefile"), fx.Note)
		}
	}
}
