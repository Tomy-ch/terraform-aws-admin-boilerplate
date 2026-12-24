package agentrules

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
	"terraform-aws-boilerplate/scripts/lib/makedecl"
)

// soundMake は、Generate が通る make の宣言と recipe。名前で挙げた target と、ask の名指しをすべて、名指しどおりの
// recipe で持つ。
func soundMake() ([]makedecl.Statement, map[string][]string) {
	var b strings.Builder
	b.WriteString(quietDecl + ".PHONY: lint ## 検査\n")
	declared := map[string]bool{}
	recipes := map[string][]string{}
	for _, a := range AskTargets() {
		declared[a.Target] = true
		b.WriteString(".PHONY: " + a.Target + " ## 確認\n")
		if a.Entry != "" {
			call := "$(call SETUP_RUN," + a.Entry
			if a.Args != "" {
				call += "," + a.Args
			}
			recipes[a.Target] = []string{call + ")"}
		}
	}
	for _, n := range wantForbiddenNames {
		if !declared[n] {
			b.WriteString(".PHONY: " + n + " ## 説明\n")
		}
	}

	return stmtsOf([]mf{{name: "a.mk", content: b.String()}}), recipes
}

func Test_Generate(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("Codex の rules と Claude の settings.json をすべて返し、数を数える", func(t *testing.T) {
			t.Parallel()
			stmts, recipes := soundMake()
			out, err := Generate(stmts, recipes, testBranches)
			require.NoError(t, err)
			assert.Equal(t, len(AskTargets())+len(wantForbiddenNames), out.Targets)
			assert.Equal(t, out.Targets-1, out.Forbidden)
			assert.Contains(t, out.Files[MakeTargetsFile], `"ai-setup-sso-login",`)
			for _, h := range codexHeaders {
				assert.Contains(t, out.Files, h.path)
			}
			assert.Contains(t, out.Files[SettingsFile], `"Bash(make ci-trail)"`)
			assert.Contains(t, out.Files[SettingsFile], `"Bash(git switch production)"`)
			settings := readLocalSettings(t, out.Files[SettingsFile])
			assert.Contains(t, settings.Permissions.Ask, "Bash(make setup-service-handoff-check)")
			assert.NotContains(t, settings.Permissions.Deny, "Bash(make setup-service-handoff-check)")
			assert.Len(t, out.Files, len(codexHeaders)+2)
			assertProductionHook(t, readLocalSettings(t, out.Files[SettingsFile]), Contract())
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		stmts, recipes := soundMake()
		broken := map[string][]string{}
		for k, v := range recipes {
			broken[k] = v
		}
		broken["setup-dns-zone-signing-check"] = []string{"$(call SETUP_DNS_RUN,dns-signing-check, -apply)"}
		cases := []struct {
			name    string
			stmts   []makedecl.Statement
			recipes map[string][]string
			want    error
		}{
			{name: "宣言が読めなければその誤り", stmts: stmtsOf([]mf{{name: "a.mk", content: quietDecl}}), want: makedecl.ErrNoTargets},
			{name: "名前で挙げた target が無ければ ErrUnknownName", stmts: stmtsOf([]mf{{name: "a.mk", content: quietDecl + ".PHONY: lint ## 検査\n"}}), want: ErrUnknownName},
			{name: "ask の名指しの recipe が違えば ErrAskRecipe", stmts: stmts, recipes: broken, want: ErrAskRecipe},
		}
		for _, tc := range cases {
			t.Run(tc.name+"で、何も返さない", func(t *testing.T) {
				t.Parallel()
				out, err := Generate(tc.stmts, tc.recipes, branchdecl.Branches{})
				require.ErrorIs(t, err, tc.want)
				assert.Nil(t, out.Files)
			})
		}
	})
}
