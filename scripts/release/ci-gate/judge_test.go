package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/branchdecl"
	"scripts/lib/checksdecl"
	"scripts/lib/xerrors"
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

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("両方に在る検査は base の値で、head にだけ在る検査は head の値で判定する", func(t *testing.T) {
			t.Parallel()
			base := checksdecl.Decl{Checks: []checksdecl.Check{check("kept", true, "a/**"), check("gone", true)}}
			head := checksdecl.Decl{Checks: []checksdecl.Check{check("added", false, "b/**"), check("kept", false)}}
			judged := mergeDecls(base, base, head)
			assert.Equal(t, []checksdecl.Check{check("kept", true, "a/**"), check("added", false, "b/**")}, judged.Checks, "head で外した gone は判定しない")
		})

		t.Run("宣言が同じなら base の宣言をそのまま返す", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, judgeDecl(), mergeDecls(judgeDecl(), judgeDecl(), judgeDecl()))
		})

		t.Run("head が全部を外せば判定する検査は0件になる", func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, mergeDecls(judgeDecl(), judgeDecl(), checksdecl.Decl{}).Checks)
		})

		// base と head だけで比べると、分岐の後に base が足した検査を Pull Request が外したと読み、判定から落とす。
		t.Run("分岐の後に base が足した検査は、head に無くても base の値で判定する", func(t *testing.T) {
			t.Parallel()
			mb := checksdecl.Decl{Checks: []checksdecl.Check{check("kept", true)}}
			base := checksdecl.Decl{Checks: []checksdecl.Check{check("kept", true), check("new", true, "n/**")}}
			assert.Equal(t, []checksdecl.Check{check("kept", true), check("new", true, "n/**")}, mergeDecls(base, mb, mb).Checks)
		})

		t.Run("分岐の後に base が外した検査は、head に在れば head の値で判定する", func(t *testing.T) {
			t.Parallel()
			mb := checksdecl.Decl{Checks: []checksdecl.Check{check("kept", true), check("old", true)}}
			base := checksdecl.Decl{Checks: []checksdecl.Check{check("kept", true)}}
			assert.Equal(t, []checksdecl.Check{check("kept", true), check("old", true)}, mergeDecls(base, mb, mb).Checks)
		})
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
	errLoad := xerrors.New("読めない")

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("足した検査は、同じ変更が足したデプロイブランチの env を Pull Request の木の分岐の宣言で選ぶ", func(t *testing.T) {
			t.Parallel()
			base := checksdecl.Decl{Checks: []checksdecl.Check{plain, plan("plan-dev", "dev")}}
			judged := checksdecl.Decl{Checks: []checksdecl.Check{plain, plan("plan-dev", "dev"), plan("plan-qa", "qa")}}
			head := branchesWith(t, `, { "branch": "qa", "env": "qa", "from": ["release/"] }`)
			got, err := selectChecks(judged, base, checksdecl.Change{Files: files}, "release/v0.2.0", branchesWith(t, ""), func() (branchdecl.Branches, error) { return head, nil })
			require.NoError(t, err)
			assert.Equal(t, []string{"always", "plan-dev", "plan-qa"}, got)
		})

		t.Run("同じ変更で足した2件の検査を Pull Request の木の分岐の宣言で選び、宣言の順に両方返す", func(t *testing.T) {
			t.Parallel()
			judged := checksdecl.Decl{Checks: []checksdecl.Check{plan("plan-dev", "dev"), plan("plan-qa", "qa"), plan("plan-extra", "extra")}}
			head := branchesWith(t, `, { "branch": "qa", "env": "qa", "from": ["release/"] }, { "branch": "extra", "env": "extra", "from": ["release/"] }`)
			calls := 0
			got, err := selectChecks(judged, checksdecl.Decl{Checks: []checksdecl.Check{plan("plan-dev", "dev")}}, checksdecl.Change{Files: files}, "release/v0.2.0", branchesWith(t, ""), func() (branchdecl.Branches, error) { calls++; return head, nil })
			require.NoError(t, err)
			assert.Equal(t, []string{"plan-dev", "plan-qa", "plan-extra"}, got)
			assert.Equal(t, 1, calls)
		})

		t.Run("足した検査が無ければ Pull Request の木の分岐の宣言を読まない", func(t *testing.T) {
			t.Parallel()
			base := checksdecl.Decl{Checks: []checksdecl.Check{plain, plan("plan-dev", "dev")}}
			got, err := selectChecks(base, base, checksdecl.Change{Files: files}, "release/v0.2.0", branchesWith(t, ""), func() (branchdecl.Branches, error) { return branchdecl.Branches{}, errLoad })
			require.NoError(t, err)
			assert.Equal(t, []string{"always", "plan-dev"}, got)
		})

		t.Run("検査を足し、Pull Request の木で dev の線を hotfix だけに変えても、base に在る plan-dev は base の分岐の宣言で選ぶ", func(t *testing.T) {
			t.Parallel()
			base := checksdecl.Decl{Checks: []checksdecl.Check{plan("plan-dev", "dev")}}
			judged := checksdecl.Decl{Checks: []checksdecl.Check{plan("plan-dev", "dev"), plain}}
			head := branchesDev(t, "hotfix/", "")
			got, err := selectChecks(judged, base, checksdecl.Change{Files: files}, "release/v0.2.0", branchesWith(t, ""), func() (branchdecl.Branches, error) { return head, nil })
			require.NoError(t, err)
			assert.Equal(t, []string{"plan-dev", "always"}, got)
		})

		t.Run("足した検査が線から運ばれない env を名指すなら選ばない", func(t *testing.T) {
			t.Parallel()
			judged := checksdecl.Decl{Checks: []checksdecl.Check{plan("plan-qa", "qa")}}
			head := branchesWith(t, `, { "branch": "qa", "env": "qa", "from": ["hotfix/"] }`)
			got, err := selectChecks(judged, checksdecl.Decl{}, checksdecl.Change{Files: files}, "release/v0.2.0", branchesWith(t, ""), func() (branchdecl.Branches, error) { return head, nil })
			require.NoError(t, err)
			assert.Empty(t, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("Pull Request の木の分岐の宣言を読めなければ失敗する", func(t *testing.T) {
			t.Parallel()
			judged := checksdecl.Decl{Checks: []checksdecl.Check{plan("plan-qa", "qa")}}
			_, err := selectChecks(judged, checksdecl.Decl{}, checksdecl.Change{Files: files}, "release/v0.2.0", branchesWith(t, ""), func() (branchdecl.Branches, error) { return branchdecl.Branches{}, errLoad })
			require.ErrorIs(t, err, errLoad)
		})

		t.Run("足した検査の env が Pull Request の木の宣言にも無ければ ErrPlanEnv で失敗する", func(t *testing.T) {
			t.Parallel()
			judged := checksdecl.Decl{Checks: []checksdecl.Check{plan("plan-qa", "qa")}}
			head := branchesWith(t, "")
			_, err := selectChecks(judged, checksdecl.Decl{}, checksdecl.Change{Files: files}, "release/v0.2.0", branchesWith(t, ""), func() (branchdecl.Branches, error) { return head, nil })
			require.ErrorIs(t, err, checksdecl.ErrPlanEnv)
		})

		t.Run("base に在る検査の env が base の宣言に無ければ、Pull Request の木に在っても ErrPlanEnv で失敗する", func(t *testing.T) {
			t.Parallel()
			base := checksdecl.Decl{Checks: []checksdecl.Check{plan("plan-qa", "qa")}}
			head := branchesWith(t, `, { "branch": "qa", "env": "qa", "from": ["release/"] }`)
			_, err := selectChecks(base, base, checksdecl.Change{Files: files}, "release/v0.2.0", branchesWith(t, ""), func() (branchdecl.Branches, error) { return head, nil })
			require.ErrorIs(t, err, checksdecl.ErrPlanEnv)
		})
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
