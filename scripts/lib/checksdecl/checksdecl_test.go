package checksdecl

import (
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const validDecl = `{"checks": [
	{"name": "go-test", "workflow": "go-test.yaml", "paths": ["**/*.go"], "scope": "tree", "required": true},
	{"name": "commitlint", "workflow": "commitlint.yaml", "paths": [], "scope": "change", "required": true},
	{"name": "trivy-fs", "workflow": "trivy-fs.yaml", "paths": [], "scope": "tree", "required": false, "bases": ["deploy"]},
	{"name": "plan-admin", "workflow": "plan.yaml", "paths": ["env/admin/**"], "scope": "tree", "required": true, "plan_env": "admin", "contexts": ["plan-admin-identity", "plan-admin-workload"]}
]}`

func TestParse(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("宣言の順に検査を読む", func(t *testing.T) {
			t.Parallel()
			d, err := Parse([]byte(validDecl))
			require.NoError(t, err)
			yes, no := true, false
			assert.Equal(t, []Check{
				{Name: "go-test", Workflow: "go-test.yaml", Paths: []string{"**/*.go"}, Scope: ScopeTree, Required: &yes},
				{Name: "commitlint", Workflow: "commitlint.yaml", Paths: []string{}, Scope: ScopeChange, Required: &yes},
				{Name: "trivy-fs", Workflow: "trivy-fs.yaml", Paths: []string{}, Scope: ScopeTree, Required: &no, Bases: []string{BaseDeploy}},
				{
					Name: "plan-admin", Workflow: "plan.yaml", Paths: []string{"env/admin/**"}, Scope: ScopeTree, Required: &yes,
					PlanEnv: "admin", Contexts: []string{"plan-admin-identity", "plan-admin-workload"},
				},
			}, d.Checks)
		})

		t.Run("scope に pr を読む", func(t *testing.T) {
			t.Parallel()
			d, err := Parse([]byte(`{"checks": [{"name": "a", "workflow": "a.yaml", "paths": [], "scope": "pr", "required": true, "bases": ["line"]}]}`))
			require.NoError(t, err)
			assert.Equal(t, ScopePR, d.Checks[0].Scope)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, body := range map[string]string{
			"JSON として読めない": `{"checks": [`,
			"未知のキー":        `{"checks": [{"name": "a", "workflow": "a.yaml", "paths": [], "scope": "tree", "required": true, "x": 1}]}`,
			"最上位のキーの重複":    `{"checks": [{"name": "a", "workflow": "a.yaml", "paths": [], "scope": "tree", "required": true}], "checks": [{"name": "b", "workflow": "b.yaml", "paths": [], "scope": "tree", "required": true}]}`,
			"検査のキーの重複":     `{"checks": [{"name": "a", "workflow": "a.yaml", "paths": [], "scope": "tree", "required": true, "required": false}]}`,
			"部分のキーの重複":     `{"checks": [{"name": "a", "workflow": "a.yaml", "paths": ["x"], "scope": "tree", "required": true, "parts": [{"name": "p", "paths": ["y"], "paths": ["x"]}]}]}`,
			"大文字だけが違うキー":   `{"checks": [{"name": "a", "workflow": "a.yaml", "paths": ["x"], "Paths": [], "scope": "tree", "required": true}]}`,
			"正しい綴りを併記しない、大文字だけが違うキー":  `{"checks": [{"name": "a", "workflow": "a.yaml", "paths": [], "scope": "tree", "Required": true}]}`,
			"name が規則に合わない":           `{"checks": [{"name": "A", "workflow": "a.yaml", "paths": [], "scope": "tree", "required": true}]}`,
			"name の重複":                `{"checks": [{"name": "a", "workflow": "a.yaml", "paths": [], "scope": "tree", "required": true}, {"name": "a", "workflow": "b.yaml", "paths": [], "scope": "tree", "required": true}]}`,
			"workflow が yaml でない":     `{"checks": [{"name": "a", "workflow": "a.yml", "paths": [], "scope": "tree", "required": true}]}`,
			"paths が無い":               `{"checks": [{"name": "a", "workflow": "a.yaml", "scope": "tree", "required": true}]}`,
			"scope が未知":               `{"checks": [{"name": "a", "workflow": "a.yaml", "paths": [], "scope": "x", "required": true}]}`,
			"required が無い":            `{"checks": [{"name": "a", "workflow": "a.yaml", "paths": [], "scope": "tree"}]}`,
			"plan_env の形が誤り":          `{"checks": [{"name": "a", "workflow": "a.yaml", "paths": [], "scope": "tree", "required": true, "plan_env": "A B", "contexts": ["x"]}]}`,
			"path を解釈できない":            `{"checks": [{"name": "a", "workflow": "a.yaml", "paths": ["!x"], "scope": "tree", "required": true}]}`,
			"plan_env に contexts が無い": `{"checks": [{"name": "a", "workflow": "a.yaml", "paths": [], "scope": "tree", "required": true, "plan_env": "admin"}]}`,
			"plan_env が無いのに contexts": `{"checks": [{"name": "a", "workflow": "a.yaml", "paths": [], "scope": "tree", "required": true, "contexts": ["x"]}]}`,
			"bases が未知":               `{"checks": [{"name": "a", "workflow": "a.yaml", "paths": [], "scope": "tree", "required": true, "bases": ["x"]}]}`,
			"bases が空配列":              `{"checks": [{"name": "a", "workflow": "a.yaml", "paths": [], "scope": "tree", "required": true, "bases": []}]}`,
			"contexts に空の名前":          `{"checks": [{"name": "a", "workflow": "a.yaml", "paths": [], "scope": "tree", "required": true, "plan_env": "admin", "contexts": ["x", ""]}]}`,
			"contexts に空白だけの名前":       `{"checks": [{"name": "a", "workflow": "a.yaml", "paths": [], "scope": "tree", "required": true, "plan_env": "admin", "contexts": [" "]}]}`,
			"contexts の名前の前後に空白":      `{"checks": [{"name": "a", "workflow": "a.yaml", "paths": [], "scope": "tree", "required": true, "plan_env": "admin", "contexts": ["x "]}]}`,
			"contexts の重複":            `{"checks": [{"name": "a", "workflow": "a.yaml", "paths": [], "scope": "tree", "required": true, "plan_env": "admin", "contexts": ["x", "x"]}]}`,
			"宣言のあとに値がある":              `{"checks": [{"name": "a", "workflow": "a.yaml", "paths": [], "scope": "tree", "required": true}]} {}`,
		} {
			t.Run(name+"なら誤りにする", func(t *testing.T) {
				t.Parallel()
				_, err := Parse([]byte(body))
				require.ErrorIs(t, err, ErrDecl)
			})
		}

		// 検査が0件の宣言を合格として読むと、gate は何も見ずに成功する。
		t.Run("検査が0件なら合格と区別する", func(t *testing.T) {
			t.Parallel()
			_, err := Parse([]byte(`{"checks": []}`))
			require.ErrorIs(t, err, ErrNoChecks)
		})
	})
}

func TestParse_removable(t *testing.T) {
	t.Parallel()
	parse := func(removable string) (Decl, error) {
		return Parse([]byte(`{"checks": [{"name": "a", "workflow": "a.yaml", "paths": [], "scope": "tree", "required": true` + removable + `}]}`))
	}

	t.Run("理由を読み、書かなければ空にする", func(t *testing.T) {
		t.Parallel()
		d, err := parse(`, "removable": "使わない"`)
		require.NoError(t, err)
		assert.Equal(t, Reason("使わない"), d.Checks[0].Removable)
		d, err = parse("")
		require.NoError(t, err)
		assert.Empty(t, d.Checks[0].Removable)
	})

	for name, v := range map[string]string{"空": `""`, "空白だけ": `" "`, "前に空白": `" a"`, "2行": `"a\nb"`, "復帰": `"a\rb"`, "真偽値": `true`, "null": `null`} {
		t.Run("値が"+name+"なら ErrDecl", func(t *testing.T) {
			t.Parallel()
			_, err := parse(`, "removable": ` + v)
			require.ErrorIs(t, err, ErrDecl)
			assert.ErrorContains(t, err, "removable の値 "+v)
		})
	}
}

func TestCheck_IsRequired(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		yes, no := true, false
		t.Run("true のときだけ真を返す", func(t *testing.T) {
			t.Parallel()
			assert.True(t, Check{Required: &yes}.IsRequired())
			assert.False(t, Check{Required: &no}.IsRequired())
			assert.False(t, Check{}.IsRequired())
		})
	})
}

func TestDecl_Names(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("宣言の順に名前を返す", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, []string{"b", "a"}, Decl{Checks: []Check{{Name: "b"}, {Name: "a"}}}.Names())
		})
	})
}

func TestJoinNames(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("読点と空白で繋ぐ", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, "a, b", JoinNames([]string{"a", "b"}))
			assert.Empty(t, JoinNames(nil))
		})
	})
}

func Test_validContexts(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("空でない名前の重複の無い配列を受け付ける", func(t *testing.T) {
			t.Parallel()
			assert.True(t, validContexts([]string{"a", "b"}))
			assert.True(t, validContexts(nil))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, contexts := range map[string][]string{
			"空の名前を含む":       {"a", ""},
			"空白だけの名前を含む":    {"a", " "},
			"先頭に空白のある名前を含む": {" a"},
			"末尾に空白のある名前を含む": {"a\t"},
			"名前が重複する":       {"a", "b", "a"},
		} {
			t.Run(name+"なら受け付けない", func(t *testing.T) {
				t.Parallel()
				assert.False(t, validContexts(contexts))
			})
		}
	})
}

func Test_validBases(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("line と deploy の重複の無い配列だけを受け付ける", func(t *testing.T) {
			t.Parallel()
			assert.True(t, validBases([]string{"deploy"}))
			assert.True(t, validBases([]string{"line", "deploy"}))
			assert.False(t, validBases([]string{}))
			assert.False(t, validBases([]string{"line", "line"}))
			assert.False(t, validBases([]string{"x"}))
		})
	})
}

func TestCheck_RunsOn(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("bases が無ければどの役割でも走り、あれば含む役割でだけ走る", func(t *testing.T) {
			t.Parallel()
			assert.True(t, Check{}.RunsOn(BaseLine))
			assert.True(t, Check{}.RunsOn(BaseDeploy))
			assert.True(t, Check{Bases: []string{BaseDeploy}}.RunsOn(BaseDeploy))
			assert.False(t, Check{Bases: []string{BaseDeploy}}.RunsOn(BaseLine))
		})
	})
}

func TestCallerJob(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("検査の名前に接頭辞を付ける", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, "call-go-lint", CallerJob("go-lint"))
		})
	})
}

func TestDecl_TreeCheckDecls(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		yes, no := true, false
		t.Run("scope が tree で required の宣言だけを宣言の順に返し、plan_env を持つものは外す", func(t *testing.T) {
			t.Parallel()
			b := Check{Name: "b", Workflow: "b.yaml", Scope: ScopeTree, Required: &yes, Paths: []string{"x/**"}}
			a := Check{Name: "a", Workflow: "a.yaml", Scope: ScopeTree, Required: &yes}
			d := Decl{Checks: []Check{
				b,
				{Name: "c", Scope: ScopeChange, Required: &yes},
				{Name: "info", Scope: ScopeTree, Required: &no},
				{Name: "plan", Scope: ScopeTree, Required: &yes, PlanEnv: "admin"},
				a,
			}}
			assert.Equal(t, []Check{b, a}, d.TreeCheckDecls())
			assert.Empty(t, Decl{}.TreeCheckDecls())
		})
	})
}

func TestDecl_TreeChecks(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		yes, no := true, false
		t.Run("scope が tree で required の検査だけを返し、plan_env を持つものは外す", func(t *testing.T) {
			t.Parallel()
			d := Decl{Checks: []Check{
				{Name: "a", Scope: ScopeTree, Required: &yes},
				{Name: "c", Scope: ScopeChange, Required: &yes},
				{Name: "compat", Scope: ScopePR, Required: &yes},
				{Name: "info", Scope: ScopeTree, Required: &no},
				{Name: "plan", Scope: ScopeTree, Required: &yes, PlanEnv: "admin"},
				{Name: "b", Scope: ScopeTree, Required: &yes},
			}}
			assert.Equal(t, []string{"a", "b"}, d.TreeChecks())
			assert.Empty(t, Decl{}.TreeChecks())
		})
	})
}

func TestFormat(t *testing.T) {
	t.Parallel()

	t.Run("読んだ宣言を同じ字面で書き戻し、HTML の文字を逃がさない", func(t *testing.T) {
		t.Parallel()
		raw := "{\n  \"checks\": [\n    {\n      \"name\": \"a\",\n      \"workflow\": \"a.yaml\",\n      \"paths\": [\n        \"x/y&z/**\"\n      ],\n      \"scope\": \"tree\",\n      \"required\": true\n    }\n  ]\n}\n"
		d, err := Parse([]byte(raw))
		require.NoError(t, err)
		got, err := Format(d)
		require.NoError(t, err)
		assert.Equal(t, raw, string(got))
	})
}

func Test_declKeys(t *testing.T) {
	t.Parallel()

	t.Run("宣言の型の json の名前とちょうど一致する", func(t *testing.T) {
		t.Parallel()
		want := map[string]bool{}
		for _, typ := range []reflect.Type{reflect.TypeFor[Decl](), reflect.TypeFor[Check](), reflect.TypeFor[Part]()} {
			for i := range typ.NumField() {
				name, _, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ",")
				want[name] = true
			}
		}
		assert.Equal(t, want, declKeys)
	})
}

func Test_Reason_UnmarshalJSON(t *testing.T) {
	t.Parallel()

	t.Run("前後に空白の無い1行を読む", func(t *testing.T) {
		t.Parallel()
		var r Reason
		require.NoError(t, r.UnmarshalJSON([]byte(`"a b"`)))
		assert.Equal(t, Reason("a b"), r)
	})

	for name, raw := range map[string]string{
		"null": `null`, "空": `""`, "前の空白": `" a"`, "後ろの空白": `"a "`, "LF": `"a\nb"`, "CR": `"a\rb"`, "文字列でない値": `1`,
	} {
		t.Run(name+"なら、値を名指して失敗し、前の値を書き換えない", func(t *testing.T) {
			t.Parallel()
			r := Reason("前")
			require.ErrorContains(t, r.UnmarshalJSON([]byte(raw)), "removable の値 "+raw)
			assert.Equal(t, Reason("前"), r)
		})
	}
}
