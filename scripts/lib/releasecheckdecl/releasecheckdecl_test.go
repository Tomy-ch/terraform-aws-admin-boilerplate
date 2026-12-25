package releasecheckdecl

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const valid = `{
	"common_checks": ["terraform-gates"],
	"other_checks": {"go-lint": "運用機構の Go を検査する"},
	"common_packages": ["plan.input"],
	"usecases": {"state-backend": {"packages": ["plan.state_backend_write_deny"]}},
	"excluded_usecases": {"dns-zone": "サービス側へ移す"},
	"excluded_packages": {"plan.dns_zone": "対象外の usecase の package"}
}`

// declWith は、形の合う宣言のキーを over で置き換えた JSON を返す。値が nil のキーは消す。
func declWith(t *testing.T, over map[string]any) []byte {
	t.Helper()
	m := map[string]any{}
	require.NoError(t, json.Unmarshal([]byte(valid), &m))
	for k, v := range over {
		if v == nil {
			delete(m, k)

			continue
		}
		m[k] = v
	}
	raw, err := json.Marshal(m)
	require.NoError(t, err)

	return raw
}

func TestParse(t *testing.T) {
	t.Parallel()

	t.Run("形の合う宣言を読む", func(t *testing.T) {
		t.Parallel()
		d, err := Parse([]byte(valid))
		require.NoError(t, err)
		assert.Equal(t, Decl{
			CommonChecks:     []string{"terraform-gates"},
			OtherChecks:      map[string]string{"go-lint": "運用機構の Go を検査する"},
			CommonPackages:   []string{"plan.input"},
			Usecases:         map[string]Usecase{"state-backend": {Packages: []string{"plan.state_backend_write_deny"}}},
			ExcludedUsecases: map[string]string{"dns-zone": "サービス側へ移す"},
			ExcludedPackages: map[string]string{"plan.dns_zone": "対象外の usecase の package"},
		}, d)
	})

	t.Run("空の振り分けを [] と {} で書いた宣言を読む", func(t *testing.T) {
		t.Parallel()
		d, err := Parse(declWith(t, map[string]any{
			"other_checks": map[string]any{}, "common_packages": []any{}, "excluded_usecases": map[string]any{}, "excluded_packages": map[string]any{},
		}))
		require.NoError(t, err)
		assert.Equal(t, Decl{
			CommonChecks:     []string{"terraform-gates"},
			OtherChecks:      map[string]string{},
			CommonPackages:   []string{},
			Usecases:         map[string]Usecase{"state-backend": {Packages: []string{"plan.state_backend_write_deny"}}},
			ExcludedUsecases: map[string]string{},
			ExcludedPackages: map[string]string{},
		}, d)
	})

	raw := []struct {
		name string
		raw  string
	}{
		{"JSON でない", `{`},
		{"後ろに余分な値を持つ", valid + `{}`},
		{"最上位のキーが重なる", strings.Replace(valid, `"common_checks": ["terraform-gates"],`, `"common_checks": ["terraform-gates"], "common_checks": ["kics"],`, 1)},
		{"対象外の usecase のキーが重なる", strings.Replace(valid, `"dns-zone": "サービス側へ移す"`, `"dns-zone": "サービス側へ移す", "dns-zone": "別の理由"`, 1)},
	}
	for _, c := range raw {
		t.Run(c.name+"なら読まない", func(t *testing.T) {
			t.Parallel()
			_, err := Parse([]byte(c.raw))
			require.ErrorIs(t, err, ErrShape)
		})
	}

	cases := []struct {
		name string
		over map[string]any
	}{
		{"未知のキーを持つ", map[string]any{"extra": 1}},
		{"usecase の未知のキーを持つ", map[string]any{"usecases": map[string]any{"u": map[string]any{"packages": []string{"p"}, "roots": []string{}}}}},
		{"common_checks が無い", map[string]any{"common_checks": nil}},
		{"other_checks が無い", map[string]any{"other_checks": nil}},
		{"common_packages が無い", map[string]any{"common_packages": nil}},
		{"usecases が無い", map[string]any{"usecases": nil}},
		{"excluded_usecases が無い", map[string]any{"excluded_usecases": nil}},
		{"excluded_packages が無い", map[string]any{"excluded_packages": nil}},
		{"usecases が空", map[string]any{"usecases": map[string]any{}}},
		{"common_checks が空", map[string]any{"common_checks": []string{}}},
		{"名前が空", map[string]any{"common_checks": []string{""}}},
		{"common_checks が重なる", map[string]any{"common_checks": []string{"a", "a"}}},
		{"usecase の package が空", map[string]any{"usecases": map[string]any{"u": map[string]any{"packages": []string{}}}}},
		{"usecase の package が重なる", map[string]any{"usecases": map[string]any{"u": map[string]any{"packages": []string{"p", "p"}}}}},
		{"理由が空", map[string]any{"excluded_usecases": map[string]any{"x": " "}}},
		{"検査が common と other の両方に在る", map[string]any{"other_checks": map[string]any{"terraform-gates": "r"}}},
		{"usecase が対象と対象外の両方に在る", map[string]any{"excluded_usecases": map[string]any{"state-backend": "r"}}},
		{"package が common と対象外の両方に在る", map[string]any{"excluded_packages": map[string]any{"plan.input": "r"}}},
		{"package が common と usecase の両方に在る", map[string]any{"common_packages": []string{"plan.state_backend_write_deny"}}},
		{"package が usecase と対象外の両方に在る", map[string]any{"excluded_packages": map[string]any{"plan.state_backend_write_deny": "r"}}},
	}
	for _, c := range cases {
		t.Run(c.name+"なら読まない", func(t *testing.T) {
			t.Parallel()
			_, err := Parse(declWith(t, c.over))
			require.ErrorIs(t, err, ErrShape)
		})
	}
}

func TestDecl_TargetNames(t *testing.T) {
	t.Parallel()

	t.Run("対象の usecase の名前を辞書順で返す", func(t *testing.T) {
		t.Parallel()
		d := Decl{Usecases: map[string]Usecase{"b": {}, "a": {}, "c": {}}}
		assert.Equal(t, []string{"a", "b", "c"}, d.TargetNames())
	})
}

func TestDecl_PackageOwners(t *testing.T) {
	t.Parallel()

	t.Run("package ごとに、持つ usecase を辞書順で返す", func(t *testing.T) {
		t.Parallel()
		d := Decl{Usecases: map[string]Usecase{
			"b": {Packages: []string{"plan.x", "plan.y"}},
			"a": {Packages: []string{"plan.x"}},
		}}
		assert.Equal(t, map[string][]string{"plan.x": {"a", "b"}, "plan.y": {"b"}}, d.PackageOwners())
	})
}

func TestDecl_check(t *testing.T) {
	t.Parallel()

	t.Run("形の合う宣言を通す", func(t *testing.T) {
		t.Parallel()
		d := Decl{CommonChecks: []string{"a"}, Usecases: map[string]Usecase{"u": {Packages: []string{"p"}}}}
		require.NoError(t, d.check())
	})

	t.Run("空の usecase の名前を落とす", func(t *testing.T) {
		t.Parallel()
		d := Decl{CommonChecks: []string{"a"}, Usecases: map[string]Usecase{" ": {Packages: []string{"p"}}}}
		require.ErrorIs(t, d.check(), ErrShape)
	})

	t.Run("理由の空と名前の重なりが両方あれば、理由の空を先に報告する", func(t *testing.T) {
		t.Parallel()
		d := Decl{CommonChecks: []string{"a"}, OtherChecks: map[string]string{"a": ""}, Usecases: map[string]Usecase{"u": {Packages: []string{"p"}}}}
		err := d.check()
		require.ErrorIs(t, err, ErrShape)
		assert.Contains(t, err.Error(), `other_checks に空の名前か理由があります（"a"）`)
		assert.NotContains(t, err.Error(), "common_checks と other_checks の両方にあります")
	})
}

func Test_uniqueNames(t *testing.T) {
	t.Parallel()

	t.Run("重ならない名前を通す", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, uniqueNames("k", []string{"a", "b"}))
	})

	for name, names := range map[string][]string{"重なる名前": {"a", "a"}, "空の名前": {"a", ""}} {
		t.Run(name+"を落とす", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, uniqueNames("k", names), ErrShape)
		})
	}
}

func Test_noDuplicateKeys(t *testing.T) {
	t.Parallel()

	t.Run("入れ子の object と配列の中まで、重ならないキーを通す", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, noDuplicateKeys([]byte(`{"a": [{"x": 1}, {"x": 2}], "b": {"x": {"y": 1e400}}}`)))
	})

	for name, raw := range map[string]string{
		"配列の中の object のキーが重なる": `{"a": [{"x": 1, "x": 2}]}`,
		"入れ子の object のキーが重なる":  `{"b": {"x": {"y": 1, "y": 2}}}`,
		"閉じていない":               `{"a": [1, 2}`,
		"大文字小文字だけが違うキーが重なる":    `{"packages": [], "PACKAGES": []}`,
	} {
		t.Run(name+"なら ErrShape を返す", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, noDuplicateKeys([]byte(raw)), ErrShape)
		})
	}
}

func TestDecl_checkUsecases(t *testing.T) {
	t.Parallel()

	t.Run("名前と packages の揃った usecase は誤りを返さない", func(t *testing.T) {
		t.Parallel()
		d := Decl{Usecases: map[string]Usecase{"a": {Packages: []string{"plan.a"}}}}
		require.NoError(t, d.checkUsecases())
	})

	for name, u := range map[string]map[string]Usecase{
		"空の名前":         {" ": {Packages: []string{"plan.a"}}},
		"空の packages":  {"a": {}},
		"重なる packages": {"a": {Packages: []string{"plan.a", "plan.a"}}},
	} {
		t.Run(name+"は ErrShape", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, Decl{Usecases: u}.checkUsecases(), ErrShape)
		})
	}
}

func TestDecl_checkReasons(t *testing.T) {
	t.Parallel()

	t.Run("名前と理由が揃えば誤りを返さない", func(t *testing.T) {
		t.Parallel()
		d := Decl{OtherChecks: map[string]string{"go-lint": "理由"}, ExcludedUsecases: map[string]string{}, ExcludedPackages: map[string]string{"plan.x": "理由"}}
		require.NoError(t, d.checkReasons())
	})

	for name, d := range map[string]Decl{
		"other_checks の空の理由":      {OtherChecks: map[string]string{"go-lint": " "}},
		"excluded_usecases の空の名前": {ExcludedUsecases: map[string]string{"": "理由"}},
		"excluded_packages の空の理由": {ExcludedPackages: map[string]string{"plan.x": ""}},
	} {
		t.Run(name+"は ErrShape", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, d.checkReasons(), ErrShape)
		})
	}
}

func TestDecl_checkNameOverlaps(t *testing.T) {
	t.Parallel()

	t.Run("重なりが無ければ誤りを返さない", func(t *testing.T) {
		t.Parallel()
		d := Decl{CommonChecks: []string{"a"}, OtherChecks: map[string]string{"b": "理由"}, Usecases: map[string]Usecase{"u": {}}, ExcludedUsecases: map[string]string{"v": "理由"}}
		require.NoError(t, d.checkNameOverlaps())
	})

	t.Run("common_checks と other_checks の両方の検査は ErrShape", func(t *testing.T) {
		t.Parallel()
		d := Decl{CommonChecks: []string{"a"}, OtherChecks: map[string]string{"a": "理由"}}
		require.ErrorIs(t, d.checkNameOverlaps(), ErrShape)
	})

	t.Run("usecases と excluded_usecases の両方の usecase は ErrShape", func(t *testing.T) {
		t.Parallel()
		d := Decl{Usecases: map[string]Usecase{"u": {}}, ExcludedUsecases: map[string]string{"u": "理由"}}
		require.ErrorIs(t, d.checkNameOverlaps(), ErrShape)
	})
}

func TestDecl_checkPackageOverlaps(t *testing.T) {
	t.Parallel()

	t.Run("重なりが無ければ誤りを返さない", func(t *testing.T) {
		t.Parallel()
		d := Decl{CommonPackages: []string{"plan.c"}, Usecases: map[string]Usecase{"u": {Packages: []string{"plan.u"}}}, ExcludedPackages: map[string]string{"plan.x": "理由"}}
		require.NoError(t, d.checkPackageOverlaps())
	})

	for name, d := range map[string]Decl{
		"common_packages と usecases":          {CommonPackages: []string{"plan.u"}, Usecases: map[string]Usecase{"u": {Packages: []string{"plan.u"}}}},
		"common_packages と excluded_packages": {CommonPackages: []string{"plan.x"}, ExcludedPackages: map[string]string{"plan.x": "理由"}},
		"usecases と excluded_packages":        {Usecases: map[string]Usecase{"u": {Packages: []string{"plan.u"}}}, ExcludedPackages: map[string]string{"plan.u": "理由"}},
	} {
		t.Run(name+"の両方の package は ErrShape", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, d.checkPackageOverlaps(), ErrShape)
		})
	}
}
