package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/branchdecl"
	"scripts/lib/checksdecl"
	"scripts/lib/removaltouch"
	"scripts/lib/xerrors"
)

const selectDecl = `{"checks": [
	{"name": "always", "workflow": "always.yaml", "paths": [], "scope": "change", "required": true},
	{"name": "removed", "workflow": "removed.yaml", "paths": [], "scope": "tree", "required": true, "select": "removal"}
]}`

const scopeDecl = `{"namespaces": ["sample"], "terms": ["securityhub-standards"], "paths": ["tool/**"]}`

// selectRepo は、select の検査と範囲の宣言を置いた base の commit を持つ実物のリポジトリを作り、head の commit で
// changes を変える。dir、base と head の SHA を返す。
func selectRepo(t *testing.T, base, changes map[string]string) (string, string, string) {
	t.Helper()
	files := map[string]string{checksdecl.File: selectDecl, branchdecl.File: branchesFixture, removaltouch.File: scopeDecl}
	for k, v := range base {
		files[k] = v
	}
	dir, baseSHA := commitRepo(t, files)
	for rel, body := range changes {
		if body == "" {
			require.NoError(t, os.Remove(filepath.Join(dir, rel)))
			continue
		}
		writeFile(t, dir, rel, body)
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "head")
	return dir, baseSHA, gitIn(t, dir, "rev-parse", "HEAD")
}

func runChanges(t *testing.T, dir, base, head string) (string, string, error) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "out")
	var w bytes.Buffer
	err := run([]string{"changes", "--decl-rev", base, "--base", base, "--head", head, "--base-ref", "release/v0.2.0", "--output", out}, hostGit(dir), envOf(nil), &w)
	if err != nil {
		return "", w.String(), err
	}
	got, rerr := os.ReadFile(out) //nolint:gosec // t.TempDir の下
	require.NoError(t, rerr)
	return string(got), w.String(), nil
}

func Test_run_changes_removal(t *testing.T) {
	t.Parallel()
	doc := "a\nb\nc\nd\ne\nf\ng # sample:line\nh\n"

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for name, c := range map[string]struct {
			base, changes map[string]string
			want, note    string
		}{
			"印から3行前の行を変えれば select の検査を走らせる": {
				map[string]string{"doc.md": doc}, map[string]string{"doc.md": strings.Replace(doc, "d\n", "D\n", 1)},
				`run=["always","removed"]`, "取り除きに関わる: はい（1 ファイル。最初: 区間か印の前後: doc.md:4",
			},
			"印から4行前の行を変えても select の検査を走らせない": {
				map[string]string{"doc.md": doc}, map[string]string{"doc.md": strings.Replace(doc, "c\n", "C\n", 1)},
				`run=["always"]`, "取り除きに関わる: いいえ",
			},
			"印の行を消せば select の検査を走らせる": {
				map[string]string{"doc.md": doc}, map[string]string{"doc.md": strings.Replace(doc, "g # sample:line\n", "", 1)},
				`run=["always","removed"]`, "印の行の増減: doc.md:7",
			},
			"範囲の宣言のパスを変えれば select の検査を走らせる": {
				map[string]string{"tool/a.go": "x\n"}, map[string]string{"tool/a.go": "y\n"},
				`run=["always","removed"]`, "取り除きの道具・宣言・消すパス: tool/a.go",
			},
			"足したファイルの行が名前を含めば select の検査を走らせる": {
				nil, map[string]string{"new.tf": "x\n# aws_securityhub_standards\n"},
				`run=["always","removed"]`, "取り除く対象の名前: new.tf:2",
			},
			"印を持つファイルを消せば select の検査を走らせる": {
				map[string]string{"doc.md": doc}, map[string]string{"doc.md": ""},
				`run=["always","removed"]`, "doc.md",
			},
			"空白を含むパスのファイルも読む": {
				map[string]string{"a b.md": doc}, map[string]string{"a b.md": strings.Replace(doc, "f\n", "F\n", 1)},
				`run=["always","removed"]`, "a b.md:6",
			},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				dir, base, head := selectRepo(t, c.base, c.changes)
				got, out, err := runChanges(t, dir, base, head)
				require.NoError(t, err)
				assert.Equal(t, c.want+"\n", got)
				assert.Contains(t, out, c.note)
			})
		}

		t.Run("base の宣言が select の検査を持たなければ、範囲の宣言を head から読む", func(t *testing.T) {
			t.Parallel()
			dir, base := commitRepo(t, map[string]string{checksdecl.File: repoDecl, branchdecl.File: branchesFixture, "tool/a.go": "x\n"})
			writeFile(t, dir, checksdecl.File, selectDecl)
			writeFile(t, dir, removaltouch.File, scopeDecl)
			gitIn(t, dir, "add", "-A")
			gitIn(t, dir, "commit", "-q", "-m", "head")
			head := gitIn(t, dir, "rev-parse", "HEAD")
			got, _, err := runChanges(t, dir, base, head)
			require.NoError(t, err)
			assert.Equal(t, `run=["always","removed"]`+"\n", got)
		})

		t.Run("select の検査が無ければ範囲の宣言を読まない", func(t *testing.T) {
			t.Parallel()
			dir, base := commitRepo(t, map[string]string{checksdecl.File: repoDecl, branchdecl.File: branchesFixture})
			writeFile(t, dir, "a.md", "x\n")
			gitIn(t, dir, "add", "-A")
			gitIn(t, dir, "commit", "-q", "-m", "head")
			_, out, err := runChanges(t, dir, base, gitIn(t, dir, "rev-parse", "HEAD"))
			require.NoError(t, err)
			assert.NotContains(t, out, "取り除きに関わる")
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("範囲の宣言がどちらにも無ければ errNoScope", func(t *testing.T) {
			t.Parallel()
			dir, base := commitRepo(t, map[string]string{checksdecl.File: selectDecl, branchdecl.File: branchesFixture})
			writeFile(t, dir, "a.md", "x\n")
			gitIn(t, dir, "add", "-A")
			gitIn(t, dir, "commit", "-q", "-m", "head")
			_, _, err := runChanges(t, dir, base, gitIn(t, dir, "rev-parse", "HEAD"))
			require.ErrorIs(t, err, errNoScope)
		})

		// base の読み取りに失敗して head へ落とすと、Pull Request が範囲の宣言を狭めて select の検査を省ける。
		t.Run("base の宣言が select の検査を持つのに範囲の宣言が base に無ければ、head に在っても errNoScope", func(t *testing.T) {
			t.Parallel()
			dir, base := commitRepo(t, map[string]string{checksdecl.File: selectDecl, branchdecl.File: branchesFixture})
			writeFile(t, dir, removaltouch.File, scopeDecl)
			gitIn(t, dir, "add", "-A")
			gitIn(t, dir, "commit", "-q", "-m", "head")
			_, _, err := runChanges(t, dir, base, gitIn(t, dir, "rev-parse", "HEAD"))
			require.ErrorIs(t, err, errNoScope)
		})

		t.Run("範囲の宣言を解釈できなければ ErrScope", func(t *testing.T) {
			t.Parallel()
			dir, base, head := selectRepo(t, map[string]string{removaltouch.File: `{"namespaces": []}`}, map[string]string{"a.md": "x\n"})
			_, _, err := runChanges(t, dir, base, head)
			require.ErrorIs(t, err, removaltouch.ErrScope)
		})
	})
}

func Test_removalTouched_gitFailure(t *testing.T) {
	t.Parallel()
	errBoom := xerrors.New("boom")
	scope := func(_, _ string) ([]byte, error) { return []byte(scopeDecl), nil }

	t.Run("merge-base を取れなければ誤りにする", func(t *testing.T) {
		t.Parallel()
		g := gitReader{show: scope, mergeBase: func(_, _ string) (string, error) { return "", errBoom }}
		_, err := removalTouched(g, true, "base", "base", "head", nil)
		require.ErrorIs(t, err, errBoom)
	})

	t.Run("差分を取れなければ誤りにする", func(t *testing.T) {
		t.Parallel()
		g := gitReader{show: scope, mergeBase: func(_, _ string) (string, error) { return "mb", nil }, patch: func(string) ([]byte, error) { return nil, errBoom }}
		_, err := removalTouched(g, true, "base", "base", "head", nil)
		require.ErrorIs(t, err, errBoom)
	})

	t.Run("差分のファイルが変更したファイルと食い違えば errPatch", func(t *testing.T) {
		t.Parallel()
		g := gitReader{show: scope, mergeBase: func(_, _ string) (string, error) { return "mb", nil }, patch: func(string) ([]byte, error) { return []byte("diff --git a/x b/x\n"), nil }}
		_, err := removalTouched(g, true, "base", "base", "head", []string{"x", "y"})
		require.ErrorIs(t, err, errPatch)
	})

	t.Run("中身を読めなければ誤りにする", func(t *testing.T) {
		t.Parallel()
		show := func(_, path string) ([]byte, error) {
			if path == removaltouch.File {
				return []byte(scopeDecl), nil
			}
			return nil, errBoom
		}
		g := gitReader{show: show, mergeBase: func(_, _ string) (string, error) { return "mb", nil }, patch: func(string) ([]byte, error) { return []byte("diff --git a/x b/x\n@@ -1 +1 @@\n-a\n+b\n"), nil }}
		_, err := removalTouched(g, true, "base", "base", "head", []string{"x"})
		require.ErrorIs(t, err, errBoom)
	})
}

func Test_parsePatch(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		raw := "diff --git a/x b/x\nindex 1..2 100644\n--- a/x\n+++ b/x\n@@ -3,2 +3 @@\n-a\n-b\n+c\n@@ -9,0 +9,2 @@ f\n+d\n+e\n" +
			"diff --git a/n b/n\nnew file mode 100644\n@@ -0,0 +1 @@\n+z\n" +
			"diff --git a/d b/d\ndeleted file mode 100644\n@@ -1 +0,0 @@\n-z\n" +
			"diff --git a/p.png b/p.png\nBinary files a/p.png and b/p.png differ\n" +
			"diff --git a/m b/m\nold mode 100644\nnew mode 100755\n" +
			"diff --git a/e b/e\nnew file mode 100644\nindex 0000000..e69de29\n"
		got, err := parsePatch(raw)
		require.NoError(t, err)
		assert.Equal(t, []section{
			{path: "x", body: true, baseLines: []removaltouch.Range{{Start: 3, Count: 2}}, headLines: []removaltouch.Range{{Start: 3, Count: 1}, {Start: 9, Count: 2}}},
			{path: "n", added: true, headLines: []removaltouch.Range{{Start: 1, Count: 1}}},
			{path: "d", deleted: true, baseLines: []removaltouch.Range{{Start: 1, Count: 1}}},
			{path: "p.png", binary: true},
			{path: "m"},
			{path: "e", added: true},
		}, got)
	})

	t.Run("差分が空なら0件", func(t *testing.T) {
		t.Parallel()
		got, err := parsePatch("")
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		for name, raw := range map[string]string{
			"引用符で囲まれたパス":      "diff --git \"a/x\\ty\" \"b/x\\ty\"\n",
			"a と b のパスが違う":    "diff --git a/x b/y\n",
			"読めない hunk の見出し":  "diff --git a/x b/x\n@@ bogus @@\n",
			"見出しの前の行":         "garbage\n",
			"短すぎる見出し":         "diff --git a\n",
			"中身の差分に hunk が無い": "diff --git a/x b/x\nindex 1..2 100644\n--- a/x\n+++ b/x\n",
		} {
			t.Run(name+"なら errPatch", func(t *testing.T) {
				t.Parallel()
				_, err := parsePatch(raw)
				require.ErrorIs(t, err, errPatch)
			})
		}
	})
}

func Test_removalNote(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "取り除きに関わる: いいえ", removalNote(nil))
	assert.Equal(t, "取り除きに関わる: はい（2 ファイル。最初: 取り除きの道具・宣言・消すパス: a（a））",
		removalNote([]removaltouch.Reason{{Rule: removaltouch.RulePath, File: "a", Detail: "a"}, {Rule: removaltouch.RuleTerm, File: "b"}}))
}

func Test_hasSelect(t *testing.T) {
	t.Parallel()
	assert.False(t, hasSelect(checksdecl.Decl{Checks: []checksdecl.Check{{Name: "a"}}}))
	assert.True(t, hasSelect(checksdecl.Decl{Checks: []checksdecl.Check{{Name: "a"}, {Name: "b", Select: checksdecl.SelectRemoval}}}))
}
