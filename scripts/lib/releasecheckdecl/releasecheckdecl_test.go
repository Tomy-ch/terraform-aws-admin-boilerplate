package releasecheckdecl

import (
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

func TestParse(t *testing.T) {
	t.Parallel()

	t.Run("形の合う宣言を読む", func(t *testing.T) {
		t.Parallel()
		d, err := Parse([]byte(valid))
		require.NoError(t, err)
		assert.Equal(t, []string{"terraform-gates"}, d.CommonChecks)
		assert.Equal(t, "運用機構の Go を検査する", d.OtherChecks["go-lint"])
		assert.Equal(t, []string{"plan.input"}, d.CommonPackages)
		assert.Equal(t, []string{"plan.state_backend_write_deny"}, d.Usecases["state-backend"].Packages)
		assert.Equal(t, "サービス側へ移す", d.ExcludedUsecases["dns-zone"])
		assert.Equal(t, "対象外の usecase の package", d.ExcludedPackages["plan.dns_zone"])
	})

	cases := []struct {
		name string
		raw  string
	}{
		{"JSON でない", `{`},
		{"未知のキーを持つ", `{"common_checks": ["a"], "usecases": {"u": {"packages": ["p"]}}, "extra": 1}`},
		{"usecase の未知のキーを持つ", `{"common_checks": ["a"], "usecases": {"u": {"packages": ["p"], "roots": []}}}`},
		{"後ろに余分な値を持つ", valid + `{}`},
		{"common_checks が無い", `{"usecases": {"u": {"packages": ["p"]}}}`},
		{"usecases が無い", `{"common_checks": ["a"]}`},
		{"usecases が空", `{"common_checks": ["a"], "usecases": {}}`},
		{"common_checks が空", `{"common_checks": [], "usecases": {"u": {"packages": ["p"]}}}`},
		{"名前が空", `{"common_checks": [""], "usecases": {"u": {"packages": ["p"]}}}`},
		{"common_checks が重なる", `{"common_checks": ["a", "a"], "usecases": {"u": {"packages": ["p"]}}}`},
		{"usecase の package が空", `{"common_checks": ["a"], "usecases": {"u": {"packages": []}}}`},
		{"usecase の package が重なる", `{"common_checks": ["a"], "usecases": {"u": {"packages": ["p", "p"]}}}`},
		{"理由が空", `{"common_checks": ["a"], "usecases": {"u": {"packages": ["p"]}}, "excluded_usecases": {"x": " "}}`},
		{"検査が common と other の両方に在る", `{"common_checks": ["a"], "other_checks": {"a": "r"}, "usecases": {"u": {"packages": ["p"]}}}`},
		{"usecase が対象と対象外の両方に在る", `{"common_checks": ["a"], "usecases": {"u": {"packages": ["p"]}}, "excluded_usecases": {"u": "r"}}`},
		{"package が common と対象外の両方に在る", `{"common_checks": ["a"], "common_packages": ["p"], "usecases": {"u": {"packages": ["q"]}}, "excluded_packages": {"p": "r"}}`},
		{"package が common と usecase の両方に在る", `{"common_checks": ["a"], "common_packages": ["p"], "usecases": {"u": {"packages": ["p"]}}}`},
		{"package が usecase と対象外の両方に在る", `{"common_checks": ["a"], "usecases": {"u": {"packages": ["p"]}}, "excluded_packages": {"p": "r"}}`},
	}
	for _, c := range cases {
		t.Run(c.name+"なら読まない", func(t *testing.T) {
			t.Parallel()
			_, err := Parse([]byte(c.raw))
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
