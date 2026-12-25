package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/checksdecl"
	"scripts/lib/makedb"
)

// derivedDB は、入口 gate-a が mk の a.mk の recipe で道具 terraform/gate を起動し、変数 RUN_SCRIPT を runner.mk が定義する
// データベース。
const derivedDB = "# makefile (from `.makefiles/runner.mk', line 1)\n" +
	"RUN_SCRIPT = go run ./$(1)\n" +
	"# Files\n\n" +
	"gate-a:\n" +
	"#  recipe to execute (from `.makefiles/a.mk', line 1):\n" +
	"\t@$(call RUN_SCRIPT,terraform/gate)\n\n" +
	"gate-b:\n" +
	"#  recipe to execute (from `.makefiles/b.mk', line 1):\n" +
	"\t@$(call RUN_SCRIPT,terraform/extra)\n\n" +
	"# VPATH Search Paths\n"

// derivedRepo は、workflow が make gate-a を起動し、道具 terraform/gate が scripts/lib/x を import する木を返す。
func derivedRepo(t *testing.T, target string) string {
	t.Helper()
	return writeRepo(t, map[string]string{
		".github/workflows/g.yaml":     "jobs:\n  j:\n    steps:\n      - run: make " + target + " RUNNER_MODE=host\n",
		"scripts/terraform/gate/m.go":  "package main\n\nimport _ \"scripts/lib/x\"\n",
		"scripts/terraform/extra/m.go": "package main\n",
		"scripts/lib/x/x.go":           "package x\n",
	})
}

func mustDB(t *testing.T) makedb.DB {
	t.Helper()
	db, err := makedb.Parse(derivedDB)
	require.NoError(t, err)
	return db
}

func Test_entryTargets(t *testing.T) {
	t.Parallel()

	t.Run("option と代入を除き、重ねずに並べる", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"a", "b"}, entryTargets([]string{"make a RUNNER_MODE=host", "make -k b a"}))
	})
}

func Test_checksetTargets(t *testing.T) {
	t.Parallel()

	t.Run("検査の組の道具を起動する recipe は、組の入口を返す", func(t *testing.T) {
		t.Parallel()
		got, err := checksetTargets("tf-static-check", []string{`@$(call RUN_SCRIPT_HOST,release/check-set,run -set $@)`})
		require.NoError(t, err)
		assert.Contains(t, got, "tf-lint")
	})

	t.Run("ほかの recipe は何も返さない", func(t *testing.T) {
		t.Parallel()
		got, err := checksetTargets("x", []string{"@true"})
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("知らない組は誤りにする", func(t *testing.T) {
		t.Parallel()
		_, err := checksetTargets("none", []string{"release/check-set"})
		require.Error(t, err)
	})
}

func Test_derivePaths(t *testing.T) {
	t.Parallel()

	t.Run("手で書く部分の後に、import の閉包の lib と辿った mk を続ける", func(t *testing.T) {
		t.Parallel()
		repo := derivedRepo(t, "gate-a")
		c := checksdecl.Check{Name: "g", Paths: []string{"scripts/terraform/gate/**", "scripts/lib/**", ".makefiles/**", "env/**"}}
		want, findings, err := derivePaths(repo, c, ".github/workflows/g.yaml", mustDB(t))
		require.NoError(t, err)
		assert.Empty(t, findings)
		assert.Equal(t, []string{"scripts/terraform/gate/**", "env/**", "scripts/lib/x/**", ".makefiles/a.mk", ".makefiles/runner.mk"}, want)
	})

	// make が起動する道具が paths に無いと、その道具の変更で検査が走らない。
	t.Run("make が起動する道具が paths に無ければ文を返す", func(t *testing.T) {
		t.Parallel()
		repo := derivedRepo(t, "gate-b")
		c := checksdecl.Check{Name: "g", Paths: []string{"env/**"}}
		_, findings, err := derivePaths(repo, c, ".github/workflows/g.yaml", mustDB(t))
		require.NoError(t, err)
		require.Len(t, findings, 1)
		assert.Contains(t, findings[0], "scripts/terraform/extra")
	})

	t.Run("workflow に make の起動が無ければ errUnreadable", func(t *testing.T) {
		t.Parallel()
		repo := writeRepo(t, map[string]string{".github/workflows/g.yaml": "jobs:\n  j:\n    steps:\n      - run: echo x\n"})
		_, _, err := derivePaths(repo, checksdecl.Check{Name: "g"}, ".github/workflows/g.yaml", mustDB(t))
		require.ErrorIs(t, err, errUnreadable)
	})

	t.Run("make の入口がデータベースに無ければ errMakeDB", func(t *testing.T) {
		t.Parallel()
		repo := derivedRepo(t, "none")
		_, _, err := derivePaths(repo, checksdecl.Check{Name: "g"}, ".github/workflows/g.yaml", mustDB(t))
		require.ErrorIs(t, err, errMakeDB)
	})
}

func Test_derived(t *testing.T) {
	t.Parallel()
	fixed := func(_ string, _ checksdecl.Check, _ makedb.DB, _ []string) ([]string, []string, error) {
		return []string{"x/**"}, []string{"道具の文"}, nil
	}
	ders := map[string]deriver{"a": fixed}

	t.Run("導いたものと違えば、導く途中の文と一緒に返す", func(t *testing.T) {
		t.Parallel()
		decl := checksdecl.Decl{Checks: []checksdecl.Check{{Name: "a", Paths: []string{"y/**"}}}}
		wants, findings, err := derived("", decl, makedb.DB{}, nil, ders)
		require.NoError(t, err)
		assert.Equal(t, map[string][]string{"a": {"x/**"}}, wants)
		require.Len(t, findings, 2)
		assert.Contains(t, findings[1].Message, "make check-paths-apply")
	})

	t.Run("導いたものと同じなら導く途中の文だけを返す", func(t *testing.T) {
		t.Parallel()
		decl := checksdecl.Decl{Checks: []checksdecl.Check{{Name: "a", Paths: []string{"x/**"}}}}
		_, findings, err := derived("", decl, makedb.DB{}, nil, ders)
		require.NoError(t, err)
		require.Len(t, findings, 1)
	})

	t.Run("導く検査が宣言に無ければ errUnreadable", func(t *testing.T) {
		t.Parallel()
		_, _, err := derived("", checksdecl.Decl{}, makedb.DB{}, nil, ders)
		require.ErrorIs(t, err, errUnreadable)
	})
}

func Test_apply(t *testing.T) {
	t.Parallel()

	t.Run("導く検査の paths だけを替えて書き直す", func(t *testing.T) {
		t.Parallel()
		repo := writeRepo(t, map[string]string{checksdecl.File: "{}\n"})
		yes := true
		decl := checksdecl.Decl{Checks: []checksdecl.Check{
			{Name: "a", Workflow: "a.yaml", Paths: []string{"old/**"}, Scope: checksdecl.ScopeTree, Required: &yes},
			{Name: "b", Workflow: "b.yaml", Paths: []string{"keep/**"}, Scope: checksdecl.ScopeTree, Required: &yes},
		}}
		require.NoError(t, apply(repo, decl, map[string][]string{"a": {"new/**"}}))
		got, err := checksdecl.ReadDecl(repo)
		require.NoError(t, err)
		assert.Equal(t, []string{"new/**"}, got.Checks[0].Paths)
		assert.Equal(t, []string{"keep/**"}, got.Checks[1].Paths)
	})

	t.Run("読めない宣言になるなら書かない", func(t *testing.T) {
		t.Parallel()
		repo := writeRepo(t, map[string]string{checksdecl.File: "{}\n"})
		require.ErrorIs(t, apply(repo, checksdecl.Decl{}, nil), errUnreadable)
		raw, err := os.ReadFile(filepath.Join(repo, checksdecl.File)) //nolint:gosec // t.TempDir の下
		require.NoError(t, err)
		assert.Equal(t, "{}\n", string(raw))
	})
}

func Test_makeDatabase(t *testing.T) {
	t.Parallel()

	t.Run("入口を名指さずにデータベースを読む", func(t *testing.T) {
		t.Parallel()
		repo := writeRepo(t, map[string]string{"Makefile": "a:\n\t@touch should-not-run\n"})
		db, err := makeDatabase(repo)
		require.NoError(t, err)
		assert.Contains(t, db.Rules, "a")
		assert.NoFileExists(t, filepath.Join(repo, "should-not-run"))
	})

	t.Run("make が入口の無いこと以外で落ちれば errMakeDB", func(t *testing.T) {
		t.Parallel()
		repo := writeRepo(t, map[string]string{"Makefile": "$(error broken)\n"})
		_, err := makeDatabase(repo)
		require.ErrorIs(t, err, errMakeDB)
	})
}
