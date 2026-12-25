package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/checksdecl"
	"scripts/lib/checkset"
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

	t.Run("知らない組は checkset.ErrUnknown", func(t *testing.T) {
		t.Parallel()
		_, err := checksetTargets("none", []string{"release/check-set"})
		require.ErrorIs(t, err, checkset.ErrUnknown)
	})
}

func Test_derivePaths(t *testing.T) {
	t.Parallel()

	t.Run("手で書く部分（.makefiles も含む）の後に、import の閉包の lib を続ける", func(t *testing.T) {
		t.Parallel()
		repo := derivedRepo(t, "gate-a")
		c := checksdecl.Check{Name: "g", Paths: []string{"scripts/terraform/gate/**", "scripts/lib/**", ".makefiles/**", "Makefile", "env/**"}}
		want, findings, err := derivePaths(repo, c, ".github/workflows/g.yaml", mustDB(t))
		require.NoError(t, err)
		assert.Empty(t, findings)
		assert.Equal(t, []string{"scripts/terraform/gate/**", ".makefiles/**", "Makefile", "env/**", "scripts/lib/x/**"}, want)
	})

	// .makefiles は導かないので、手で書く .makefiles/** を消しても導いたものとの違いにならない。
	t.Run("make の入口を起動する検査の paths に .makefiles/** と Makefile が無ければ文を返す", func(t *testing.T) {
		t.Parallel()
		repo := derivedRepo(t, "gate-a")
		c := checksdecl.Check{Name: "g", Paths: []string{"scripts/terraform/gate/**"}}
		_, findings, err := derivePaths(repo, c, ".github/workflows/g.yaml", mustDB(t))
		require.NoError(t, err)
		require.Len(t, findings, 2)
		assert.Contains(t, findings[0], ".makefiles/**")
		assert.Contains(t, findings[1], "Makefile")
	})

	// workflow が make を通さずに直に build する道具は、make のデータベースに現れない。
	t.Run("workflow が go build で起動する道具が paths に無ければ文を返す", func(t *testing.T) {
		t.Parallel()
		repo := writeRepo(t, map[string]string{
			".github/workflows/g.yaml":     "jobs:\n  j:\n    steps:\n      - run: GOWORK=off go -C scripts build -o ../tmp/bin/x ./terraform/extra\n      - run: make gate-a RUNNER_MODE=host\n",
			"scripts/terraform/gate/m.go":  "package main\n",
			"scripts/terraform/extra/m.go": "package main\n",
		})
		c := checksdecl.Check{Name: "g", Paths: []string{"scripts/terraform/gate/**", ".makefiles/**", "Makefile"}}
		_, findings, err := derivePaths(repo, c, ".github/workflows/g.yaml", mustDB(t))
		require.NoError(t, err)
		require.Len(t, findings, 1)
		assert.Contains(t, findings[0], "go build で起動する道具 scripts/terraform/extra")
	})

	// make が起動する道具が paths に無いと、その道具の変更で検査が走らない。
	t.Run("make が起動する道具が paths に無ければ文を返す", func(t *testing.T) {
		t.Parallel()
		repo := derivedRepo(t, "gate-b")
		c := checksdecl.Check{Name: "g", Paths: []string{"env/**", ".makefiles/**", "Makefile"}}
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

	t.Run("導いたものと違えば、導く途中の文を blocking に、違いを drift に返す", func(t *testing.T) {
		t.Parallel()
		decl := checksdecl.Decl{Checks: []checksdecl.Check{{Name: "a", Paths: []string{"y/**"}}}}
		wants, blocking, drift, err := derived("", decl, makedb.DB{}, nil, ders)
		require.NoError(t, err)
		assert.Equal(t, map[string][]string{"a": {"x/**"}}, wants)
		require.Len(t, blocking, 1)
		assert.Equal(t, "道具の文", blocking[0].Message)
		require.Len(t, drift, 1)
		assert.Contains(t, drift[0].Message, "make check-paths-apply")
	})

	t.Run("導いたものと同じなら drift は無い", func(t *testing.T) {
		t.Parallel()
		decl := checksdecl.Decl{Checks: []checksdecl.Check{{Name: "a", Paths: []string{"x/**"}}}}
		_, blocking, drift, err := derived("", decl, makedb.DB{}, nil, ders)
		require.NoError(t, err)
		assert.Len(t, blocking, 1)
		assert.Empty(t, drift)
	})

	t.Run("導く検査が宣言に無ければ errUnreadable", func(t *testing.T) {
		t.Parallel()
		_, _, _, err := derived("", checksdecl.Decl{}, makedb.DB{}, nil, ders)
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

func Test_run_apply(t *testing.T) {
	t.Parallel()
	decl := "{\n  \"checks\": [\n    {\n      \"name\": \"a\",\n      \"workflow\": \"a.yaml\",\n      \"paths\": [\n        \"old/**\"\n      ],\n      \"scope\": \"tree\",\n      \"required\": true\n    }\n  ]\n}\n"
	db := func(string) (makedb.DB, error) { return makedb.DB{}, nil }
	ls := func(tracked ...string) lsFunc { return func(string) ([]string, error) { return tracked, nil } }

	t.Run("-apply は導いた paths を書く", func(t *testing.T) {
		t.Parallel()
		repo := writeRepo(t, map[string]string{checksdecl.File: decl})
		ders := map[string]deriver{"a": func(string, checksdecl.Check, makedb.DB, []string) ([]string, []string, error) {
			return []string{"new/**"}, nil, nil
		}}
		require.NoError(t, run([]string{"-repo", repo, "-apply"}, &bytes.Buffer{}, ls("a"), nil, db, ders))
		got, err := checksdecl.ReadDecl(repo)
		require.NoError(t, err)
		assert.Equal(t, []string{"new/**"}, got.Checks[0].Paths)
	})

	// 導く途中の食い違いを残したまま書くと、書いた宣言が道具の入力を欠いたまま成功を報告する。
	t.Run("-apply は導く途中の食い違いがあれば書かずに落ちる", func(t *testing.T) {
		t.Parallel()
		repo := writeRepo(t, map[string]string{checksdecl.File: decl})
		ders := map[string]deriver{"a": func(string, checksdecl.Check, makedb.DB, []string) ([]string, []string, error) {
			return []string{"new/**"}, []string{"道具が paths にありません"}, nil
		}}
		err := run([]string{"-repo", repo, "-apply"}, &bytes.Buffer{}, ls("a"), nil, db, ders)
		require.ErrorIs(t, err, errFindings)
		raw, rerr := os.ReadFile(filepath.Join(repo, checksdecl.File)) //nolint:gosec // t.TempDir の下
		require.NoError(t, rerr)
		assert.Equal(t, decl, string(raw))
	})

	t.Run("make のデータベースを読めなければ errUnreadable", func(t *testing.T) {
		t.Parallel()
		repo := writeRepo(t, map[string]string{checksdecl.File: decl})
		bad := func(string) (makedb.DB, error) { return makedb.DB{}, errMakeDB }
		err := run([]string{"-repo", repo}, &bytes.Buffer{}, ls("a"), nil, bad, map[string]deriver{"a": nil})
		require.ErrorIs(t, err, errUnreadable)
	})
}

func Test_goBuildTools(t *testing.T) {
	t.Parallel()

	t.Run("1行の複数の package を全部拾い、コメントの行と go build でない行は見ない", func(t *testing.T) {
		t.Parallel()
		got := goBuildTools([]string{
			"GOWORK=off go -C scripts build -o ../tmp/bin/ ./terraform/a ./terraform/b\n# go -C scripts build ./terraform/c\necho ./terraform/d",
			"go -C scripts build ./terraform/a",
		})
		assert.Equal(t, []string{"scripts/terraform/a", "scripts/terraform/b"}, got)
	})
}

func Test_run_blocking(t *testing.T) {
	t.Parallel()
	decl := "{\n  \"checks\": [\n    {\n      \"name\": \"a\",\n      \"workflow\": \"a.yaml\",\n      \"paths\": [\n        \"x/**\"\n      ],\n      \"scope\": \"tree\",\n      \"required\": true\n    }\n  ]\n}\n"

	// 導いたものと同じでも、paths に無い道具を見逃すと、その道具の変更で検査が走らない。
	t.Run("導いたものとの違いが無くても、導く途中の食い違いがあれば落とす", func(t *testing.T) {
		t.Parallel()
		repo := writeRepo(t, map[string]string{checksdecl.File: decl})
		ders := map[string]deriver{"a": func(string, checksdecl.Check, makedb.DB, []string) ([]string, []string, error) {
			return []string{"x/**"}, []string{"道具 scripts/terraform/z が paths にありません"}, nil
		}}
		var out bytes.Buffer
		err := run([]string{"-repo", repo}, &out, func(string) ([]string, error) { return []string{"x/a"}, nil }, nil,
			func(string) (makedb.DB, error) { return makedb.DB{}, nil }, ders)
		require.ErrorIs(t, err, errFindings)
		assert.Contains(t, out.String(), "scripts/terraform/z")
	})
}

func Test_splitManual(t *testing.T) {
	t.Parallel()

	t.Run("scripts/lib を除いた手で書く部分と、名指した道具の package を返す", func(t *testing.T) {
		t.Parallel()
		manual, tools := splitManual([]string{"scripts/terraform/gate/**", "scripts/lib/x/**", "env/**", "scripts/go.mod"})
		assert.Equal(t, []string{"scripts/terraform/gate/**", "env/**", "scripts/go.mod"}, manual)
		assert.Equal(t, []string{"scripts/terraform/gate"}, tools)
	})
}

func Test_launchedTools(t *testing.T) {
	t.Parallel()

	t.Run("make の入口の recipe と workflow の go build が起動する道具を、起動の仕方とともに返す", func(t *testing.T) {
		t.Parallel()
		repo := writeRepo(t, map[string]string{
			".github/workflows/g.yaml": "jobs:\n  j:\n    steps:\n      - run: go -C scripts build ./terraform/built\n      - run: make gate-a RUNNER_MODE=host\n",
		})
		got, err := launchedTools(repo, ".github/workflows/g.yaml", mustDB(t))
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"scripts/terraform/gate": "make の入口が起動する", "scripts/terraform/built": "workflow が go build で起動する"}, got)
	})

	t.Run("workflow を読めなければ errUnreadable", func(t *testing.T) {
		t.Parallel()
		_, err := launchedTools(t.TempDir(), ".github/workflows/none.yaml", mustDB(t))
		require.ErrorIs(t, err, errUnreadable)
	})
}
