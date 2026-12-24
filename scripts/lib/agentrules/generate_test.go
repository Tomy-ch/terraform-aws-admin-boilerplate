package agentrules

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
	"terraform-aws-boilerplate/scripts/lib/makedecl"
)

// soundMake は、Generate が通る make の宣言と recipe。make の名指しの分類と、Codex の名前で挙げた target をすべて、
// 読み取りの名指しどおりの recipe で持つ。drop に挙げた target は宣言しない。
func soundMake(drop ...string) ([]makedecl.Statement, map[string][]string) {
	var b strings.Builder
	b.WriteString(quietDecl + ".PHONY: lint ## 検査\n")
	declared := map[string]bool{}
	for _, n := range drop {
		declared[n] = true
	}
	for _, n := range RecoveryTargets {
		if !declared[n] {
			b.WriteString(".PHONY: " + n + " ## build\n")
		}
	}
	recipes := map[string][]string{}
	for _, r := range MakeRules() {
		if declared[r.Target] {
			continue
		}
		declared[r.Target] = true
		b.WriteString(".PHONY: " + r.Target + " ## [所有者] 確認\n")
		if rec := r.Recipe(); rec != "" {
			recipes[r.Target] = []string{rec}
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

		t.Run("Codex の rules と hooks.json と Claude の settings.json をすべて返し、数を数える", func(t *testing.T) {
			t.Parallel()
			stmts, recipes := soundMake()
			out, err := Generate(stmts, recipes, testBranches)
			require.NoError(t, err)
			assert.Equal(t, len(MakeRules())+1+len(RecoveryTargets), out.Targets)
			assert.Equal(t, out.Targets-1-len(RecoveryTargets), out.Forbidden)
			assert.Contains(t, out.Files[MakeTargetsFile], `"ai-setup-sso-login",`)
			assert.Contains(t, out.Files[MakeTargetsFile], `"ai-setup-service-handoff-check",`)
			for _, h := range codexHeaders {
				assert.Contains(t, out.Files, h.path)
			}
			settings := readLocalSettings(t, out.Files[SettingsFile])
			assert.Contains(t, settings.Permissions.Ask, "Bash(git switch production)")
			assert.Contains(t, settings.Permissions.Ask, "Bash(make setup-branch-protection-apply)")
			assert.Contains(t, settings.Permissions.Ask, "Bash(make ai-setup-branch-protection-apply *)")
			assert.NotContains(t, settings.Permissions.Ask, "Bash(make setup-sso-login)", "ログインは規則なし")
			assert.Contains(t, settings.Permissions.Deny, "Bash(make ops-migrate-local-apply)")
			assert.Contains(t, settings.Permissions.Deny, "Bash(make ai-ops-migrate-local-apply *)")
			for _, rule := range []string{"Bash(make ci-trail)", "Bash(make setup-service-handoff-check)", "Bash(make setup-bootstrap-check-account)"} {
				assert.NotContains(t, settings.Permissions.Ask, rule)
				assert.NotContains(t, settings.Permissions.Deny, rule)
			}
			assert.Len(t, out.Files, len(codexHeaders)+3)
			assertProductionHook(t, readLocalSettings(t, out.Files[SettingsFile]), Contract())
			assertProductionCodexHooks(t, out.Files[CodexHooksFile], Contract())
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("起動部が通す build の入口の target が無ければ ErrRecovery で、何も返さない", func(t *testing.T) {
			t.Parallel()
			stmts, recipes := soundMake("agent-rules-apply")
			out, err := Generate(stmts, recipes, testBranches)
			require.ErrorIs(t, err, ErrRecovery)
			assert.Empty(t, out.Files)
		})

		stmts, recipes := soundMake()
		broken := map[string][]string{}
		for k, v := range recipes {
			broken[k] = v
		}
		broken["setup-dns-zone-signing-check"] = []string{"$(call SETUP_DNS_RUN,dns-signing-check, -apply)"}
		dropped, _ := soundMake("setup-labels-delete-all")
		cases := []struct {
			name    string
			stmts   []makedecl.Statement
			recipes map[string][]string
			want    error
		}{
			{name: "宣言が読めなければその誤り", stmts: stmtsOf([]mf{{name: "a.mk", content: quietDecl}}), want: makedecl.ErrNoTargets},
			{name: "名前で挙げた target が無ければ ErrUnknownName", stmts: stmtsOf([]mf{{name: "a.mk", content: quietDecl + ".PHONY: lint ## 検査\n"}}), want: ErrUnknownName},
			{name: "読み取りの recipe が違えば ErrReadRecipe", stmts: stmts, recipes: broken, want: ErrReadRecipe},
			{name: "分類の無い setup- の入口が在れば ErrUnclassified", stmts: append(stmtsOf([]mf{{name: "b.mk", content: ".PHONY: setup-new-entry ## 新しい入口\n"}}), stmts...), recipes: recipes, want: ErrUnclassified},
			{name: "分類に在って make に無い入口があれば ErrUnknownName", stmts: dropped, recipes: recipes, want: ErrUnknownName},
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
