package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/branchdecl"
	"scripts/lib/checksdecl"
)

func judgeDecl() checksdecl.Decl {
	return checksdecl.Decl{Checks: []checksdecl.Check{
		{Name: "a", Paths: []string{}, Scope: checksdecl.ScopeTree, Required: boolp(true)},
		{Name: "b", Paths: []string{"b/**"}, Scope: checksdecl.ScopeTree, Required: boolp(true)},
		{Name: "c", Paths: []string{}, Scope: checksdecl.ScopeChange, Required: boolp(true)},
		{Name: "info", Paths: []string{}, Scope: checksdecl.ScopeTree, Required: boolp(false)},
	}}
}

func Test_parseNeeds(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("job ごとの result を読み、outputs は読み飛ばす", func(t *testing.T) {
			t.Parallel()
			n, err := parseNeeds(`{"changes": {"result": "success", "outputs": {"run": "[]"}}, "a": {"result": "skipped", "outputs": {}}}`)
			require.NoError(t, err)
			assert.Equal(t, map[string]need{"changes": {Result: "success"}, "a": {Result: "skipped"}}, n)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, raw := range map[string]string{
			"空":            "",
			"JSON でない":     "{",
			"job が0件":      "{}",
			"値が文字列":        `{"changes": "success"}`,
			"値が数":          `{"changes": 1}`,
			"全体がオブジェクトでない": `[{"result": "success"}]`,
		} {
			t.Run(name+"なら誤りにする", func(t *testing.T) {
				t.Parallel()
				_, err := parseNeeds(raw)
				require.ErrorIs(t, err, errNeeds)
			})
		}
	})
}

func Test_mergeDecls(t *testing.T) {
	t.Parallel()

	check := func(name string, required bool, paths ...string) checksdecl.Check {
		return checksdecl.Check{Name: name, Paths: append([]string{}, paths...), Scope: checksdecl.ScopeTree, Required: boolp(required)}
	}

	t.Run("木に在る検査を木の宣言の順に返し、どちらかが合否に数えれば数える", func(t *testing.T) {
		t.Parallel()
		base := checksdecl.Decl{Checks: []checksdecl.Check{check("loosened", true), check("tightened", false), check("optional", false), check("gone", true)}}
		tree := checksdecl.Decl{Checks: []checksdecl.Check{check("added", false), check("tightened", true), check("loosened", false), check("optional", false)}}
		assert.Equal(t, []checksdecl.Check{check("added", false), check("tightened", true), check("loosened", true), check("optional", false)}, mergeDecls(base, tree).Checks)
	})

	t.Run("workflow は木の値を使う", func(t *testing.T) {
		t.Parallel()
		base := checksdecl.Decl{Checks: []checksdecl.Check{{Name: "a", Workflow: "old.yaml"}}}
		tree := checksdecl.Decl{Checks: []checksdecl.Check{{Name: "a", Workflow: "new.yaml"}}}
		assert.Equal(t, "new.yaml", mergeDecls(base, tree).Checks[0].Workflow)
	})

	t.Run("木が全部を外せば判定する検査は0件になる", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, mergeDecls(judgeDecl(), checksdecl.Decl{}).Checks)
	})

	t.Run("木の宣言を書き換えない", func(t *testing.T) {
		t.Parallel()
		tree := checksdecl.Decl{Checks: []checksdecl.Check{check("a", false)}}
		mergeDecls(checksdecl.Decl{Checks: []checksdecl.Check{check("a", true)}}, tree)
		assert.False(t, tree.Checks[0].IsRequired())
	})
}

func Test_removedChecks(t *testing.T) {
	t.Parallel()

	t.Run("base にだけ在る検査を base の順に返す", func(t *testing.T) {
		t.Parallel()
		decl := func(names ...string) checksdecl.Decl {
			var d checksdecl.Decl
			for _, n := range names {
				d.Checks = append(d.Checks, checksdecl.Check{Name: n})
			}
			return d
		}
		assert.Equal(t, decl("z", "a").Checks, removedChecks(decl("z", "kept", "a"), decl("added", "kept")))
		assert.Empty(t, removedChecks(decl("kept"), decl("kept", "added")))
	})
}

func Test_judgeRemoved(t *testing.T) {
	t.Parallel()
	why := "使わない"

	t.Run("外れた検査が無ければ何も添えない", func(t *testing.T) {
		t.Parallel()
		notes, err := judgeRemoved(nil)
		require.NoError(t, err)
		assert.Empty(t, notes)
	})

	t.Run("印のある検査は理由を添えて通し、印の無い検査だけを名指して errRemoved", func(t *testing.T) {
		t.Parallel()
		notes, err := judgeRemoved([]checksdecl.Check{{Name: "marked", Removable: checksdecl.Reason(why)}, {Name: "lost"}, {Name: "gone"}})
		require.ErrorIs(t, err, errRemoved)
		require.ErrorContains(t, err, "lost")
		require.ErrorContains(t, err, "gone")
		require.NotContains(t, err.Error(), "marked")
		require.Len(t, notes, 1)
		assert.Contains(t, notes[0], "marked")
		assert.Contains(t, notes[0], why)
	})
}

func Test_selectChecks(t *testing.T) {
	t.Parallel()

	branchesDev := func(t *testing.T, devFrom, extra string) branchdecl.Branches {
		t.Helper()
		p := filepath.Join(t.TempDir(), "branches.json")
		body := `{"deploy": [{ "branch": "production", "release_base": true }, { "branch": "develop", "env": "dev", "from": ["` + devFrom + `"] }` + extra + `],
			"lines": { "release": "release/", "hotfix": "hotfix/" }, "line_version": "v<major>.<minor>.<patch>", "revert": "revert/"}`
		require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
		b, err := branchdecl.Read(p)
		require.NoError(t, err)
		return b
	}
	branchesWith := func(t *testing.T, extra string) branchdecl.Branches {
		t.Helper()
		return branchesDev(t, "release/", extra)
	}
	plan := func(name, env string) checksdecl.Check {
		return checksdecl.Check{Name: name, Paths: []string{"env/**"}, Scope: checksdecl.ScopeTree, Required: boolp(true), PlanEnv: env, Contexts: []string{"plan-" + env + "-identity"}}
	}
	plain := checksdecl.Check{Name: "always", Paths: []string{}, Scope: checksdecl.ScopeTree, Required: boolp(true)}
	files := []string{"env/qa/main.tf"}
	decl := func(cs ...checksdecl.Check) checksdecl.Decl { return checksdecl.Decl{Checks: cs} }
	ch := checksdecl.Change{Files: files}
	const line = "release/v0.2.0"

	t.Run("同じ変更が足したデプロイブランチの env の検査を、木の分岐の宣言で選び、judged の順に返す", func(t *testing.T) {
		t.Parallel()
		tree := decl(plan("plan-qa", "qa"), plain, plan("plan-dev", "dev"))
		head := branchesWith(t, `, { "branch": "qa", "env": "qa", "from": ["release/"] }`)
		got, err := selectChecks(tree, ch, line, selector{decl(plain, plan("plan-dev", "dev")), branchesWith(t, "")}, selector{tree, head})
		require.NoError(t, err)
		assert.Equal(t, []string{"plan-qa", "always", "plan-dev"}, got)
	})

	for name, c := range map[string]struct{ baseFrom, treeFrom string }{
		"木で dev の線を hotfix だけに変えても、base の宣言で選ぶ":  {"release/", "hotfix/"},
		"base で dev の線が hotfix だけでも、木の宣言で広げれば選ぶ": {"hotfix/", "release/"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := decl(plan("plan-dev", "dev"))
			got, err := selectChecks(d, ch, line, selector{d, branchesDev(t, c.baseFrom, "")}, selector{d, branchesDev(t, c.treeFrom, "")})
			require.NoError(t, err)
			assert.Equal(t, []string{"plan-dev"}, got)
		})
	}

	t.Run("どちらの宣言でも走らない検査は選ばない", func(t *testing.T) {
		t.Parallel()
		d := decl(plan("plan-dev", "dev"))
		hotfix := branchesDev(t, "hotfix/", "")
		got, err := selectChecks(d, ch, line, selector{d, hotfix}, selector{d, hotfix})
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("木で足した plan の env へこの線からは運ばなければ、選ばない", func(t *testing.T) {
		t.Parallel()
		tree := decl(plain, plan("plan-qa", "qa"))
		hotfix := branchesWith(t, `, { "branch": "qa", "env": "qa", "from": ["hotfix/"] }`)
		got, err := selectChecks(tree, ch, line, selector{decl(plain), branchesWith(t, "")}, selector{tree, hotfix})
		require.NoError(t, err)
		assert.Equal(t, []string{"always"}, got)
	})

	t.Run("judged に無い検査は、base で走るべきでも返さない", func(t *testing.T) {
		t.Parallel()
		got, err := selectChecks(decl(), ch, line, selector{decl(plain), branchesWith(t, "")}, selector{decl(), branchesWith(t, "")})
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("検査の env が、組になる分岐の宣言に無ければ ErrPlanEnv で失敗する", func(t *testing.T) {
		t.Parallel()
		qa := branchesWith(t, `, { "branch": "qa", "env": "qa", "from": ["release/"] }`)
		withQA := selector{decl(plan("plan-qa", "qa")), qa}
		without := selector{decl(plan("plan-qa", "qa")), branchesWith(t, "")}
		_, err := selectChecks(withQA.checks, ch, line, without, withQA)
		require.ErrorIs(t, err, checksdecl.ErrPlanEnv)
		_, err = selectChecks(withQA.checks, ch, line, withQA, without)
		require.ErrorIs(t, err, checksdecl.ErrPlanEnv)
	})
}

func Test_judgeNeeds(t *testing.T) {
	t.Parallel()

	t.Run("すべて success なら合格し、名前の順に並べる", func(t *testing.T) {
		t.Parallel()
		rows, err := judgeNeeds(map[string]need{"b": {Result: "success"}, "a": {Result: "success"}})
		require.NoError(t, err)
		assert.Equal(t, []row{
			{Name: "a", Required: true, Should: true, Result: "success", State: stateOK},
			{Name: "b", Required: true, Should: true, Result: "success", State: stateOK},
		}, rows)
	})

	// skip は if: が偽か needs 先の失敗で、走らなかったことを表す。成功に数えると、apply しないまま合格する。
	for name, b := range map[string]need{
		"skipped":   {Result: "skipped"},
		"failure":   {Result: "failure"},
		"cancelled": {Result: "cancelled"},
		"result が空": {},
	} {
		t.Run(name+"があれば不合格", func(t *testing.T) {
			t.Parallel()
			rows, err := judgeNeeds(map[string]need{"a": {Result: "success"}, "b": b})
			require.ErrorIs(t, err, errFailed)
			require.Len(t, rows, 2)
			assert.Equal(t, row{Name: "b", Required: true, Should: true, Result: b.Result}, rows[1])
			assert.Equal(t, stateOK, rows[0].State)
		})
	}

	// 判定する job が無いのに合格すると、何も見ずに緑を報告する。
	for name, needs := range map[string]map[string]need{"nil": nil, "空": {}} {
		t.Run("needs が"+name+"なら誤りにする", func(t *testing.T) {
			t.Parallel()
			rows, err := judgeNeeds(needs)
			require.ErrorIs(t, err, errNeeds)
			assert.Empty(t, rows)
		})
	}
}

func boolp(v bool) *bool { return &v }
