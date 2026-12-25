package checksdecl

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParse_select(t *testing.T) {
	t.Parallel()

	t.Run("select を読む", func(t *testing.T) {
		t.Parallel()
		d, err := Parse([]byte(`{"checks": [{"name": "a", "workflow": "a.yaml", "paths": [], "scope": "tree", "required": true, "select": "removal"}]}`))
		require.NoError(t, err)
		assert.Equal(t, SelectRemoval, d.Checks[0].Select)
	})

	for name, body := range map[string]string{
		"select が未知":                 `{"checks": [{"name": "a", "workflow": "a.yaml", "paths": [], "scope": "tree", "required": true, "select": "x"}]}`,
		"select の検査が paths を持つ":      `{"checks": [{"name": "a", "workflow": "a.yaml", "paths": ["a/**"], "scope": "tree", "required": true, "select": "removal"}]}`,
		"select の検査が plan_env を持つ":   `{"checks": [{"name": "a", "workflow": "a.yaml", "paths": [], "scope": "tree", "required": true, "select": "removal", "plan_env": "admin", "contexts": ["x"]}]}`,
		"select の検査が parts を持つ":      `{"checks": [{"name": "a", "workflow": "a.yaml", "paths": [], "scope": "tree", "required": true, "select": "removal", "parts": [{"name": "p", "paths": []}]}]}`,
		"select の検査の scope が change": `{"checks": [{"name": "a", "workflow": "a.yaml", "paths": [], "scope": "change", "required": true, "select": "removal"}]}`,
		"select の検査が required でない":   `{"checks": [{"name": "a", "workflow": "a.yaml", "paths": [], "scope": "tree", "required": false, "select": "removal"}]}`,
	} {
		t.Run(name+"なら誤りにする", func(t *testing.T) {
			t.Parallel()
			_, err := Parse([]byte(body))
			require.ErrorIs(t, err, ErrDecl)
		})
	}
}

func TestCheck_Selected_select(t *testing.T) {
	t.Parallel()

	removal := Check{Name: "removal", Paths: []string{}, Scope: ScopeTree, Required: boolp(true), Select: SelectRemoval}
	for name, c := range map[string]struct {
		ch   Change
		base string
		want bool
	}{
		"取り除きに関わる変更で走る":           {Change{Files: []string{"a.go"}, RemovalTouched: true}, "release/v0.0.0", true},
		"paths が空でも関わらない変更では走らない": {Change{Files: []string{"a.go"}}, "release/v0.0.0", false},
		"変更が0件でも関わるなら走る":          {Change{RemovalTouched: true}, "release/v0.0.0", true},
		"デプロイブランチ宛でも関わる変更で走る":     {Change{RemovalTouched: true}, "admin", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := removal.Selected(c.ch, c.base, testBranches())
			require.NoError(t, err)
			assert.Equal(t, c.want, got)
		})
	}
}

func Test_alwaysRunFindings_select(t *testing.T) {
	t.Parallel()

	decl := declOf(Check{Name: "a", Paths: []string{}, Select: SelectRemoval})
	t.Run("select の検査は paths が空でも理由を求めない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, alwaysRunFindings(decl, nil))
	})
	t.Run("select の検査が常に走る一覧に在れば外すよう求める", func(t *testing.T) {
		t.Parallel()
		got := alwaysRunFindings(decl, []AlwaysRunCheck{{Name: "a", Reason: "全体を読む"}})
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "検査 a は select で選ぶ検査です")
	})
}

func Test_validSelect(t *testing.T) {
	t.Parallel()
	at := func(string, ...any) error { return ErrDecl }
	base := Check{Name: "a", Paths: []string{}, Scope: ScopeTree, Required: boolp(true)}

	t.Run("select を持たない検査は検めない", func(t *testing.T) {
		t.Parallel()
		c := base
		c.Paths = []string{"x/**"}
		require.NoError(t, validSelect(c, at))
	})

	t.Run("形の合う select の検査は通す", func(t *testing.T) {
		t.Parallel()
		c := base
		c.Select = SelectRemoval
		require.NoError(t, validSelect(c, at))
	})

	t.Run("required でない select の検査は誤りにする", func(t *testing.T) {
		t.Parallel()
		c := base
		c.Select, c.Required = SelectRemoval, boolp(false)
		require.ErrorIs(t, validSelect(c, at), ErrDecl)
	})
}
