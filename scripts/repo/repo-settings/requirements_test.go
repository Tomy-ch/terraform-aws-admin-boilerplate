package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/branchdecl"
	"scripts/lib/checksdecl"
	"scripts/lib/xerrors"
)

var requirementEnvs = []branchdecl.DeployBranch{
	{Branch: "admin", Env: "admin"}, {Branch: "security", Env: "security"}, {Branch: "log-archive", Env: "log-archive"},
	{Branch: "production", Env: "prd"}, {Branch: "staging", Env: "stg"}, {Branch: "develop", Env: "dev"},
}

// requirementSpecs は、requirementEnvs が求める8つ。[rulesetSpecs] が対象や context を落としたときに、確かめる相手まで
// 一緒に縮まないよう、組み立てずに書く。
var requirementSpecs = []rulesetSpec{
	{path: ".github/settings/rulesets/release.json", name: "release", role: "line", include: "refs/heads/release/**/*", contexts: []string{"ci-gate"}},
	{path: ".github/settings/rulesets/hotfix.json", name: "hotfix", role: "line", include: "refs/heads/hotfix/**/*", contexts: []string{"ci-gate"}},
	{path: ".github/settings/rulesets/admin.json", name: "admin", role: "deploy", include: "refs/heads/admin", contexts: []string{"deploy-source-check-admin", "plan-admin-identity", "plan-admin-workload", "line-gate"}},
	{path: ".github/settings/rulesets/security.json", name: "security", role: "deploy", include: "refs/heads/security", contexts: []string{"deploy-source-check-security", "plan-security-identity", "plan-security-workload", "line-gate"}},
	{path: ".github/settings/rulesets/log-archive.json", name: "log-archive", role: "deploy", include: "refs/heads/log-archive", contexts: []string{"deploy-source-check-log-archive", "plan-log-archive-identity", "plan-log-archive-workload", "line-gate"}},
	{path: ".github/settings/rulesets/production.json", name: "production", role: "deploy", include: "refs/heads/production", contexts: []string{"deploy-source-check-prd", "plan-prd-identity", "plan-prd-workload", "line-gate"}},
	{path: ".github/settings/rulesets/staging.json", name: "staging", role: "deploy", include: "refs/heads/staging", contexts: []string{"deploy-source-check-stg", "plan-stg-identity", "plan-stg-workload", "line-gate"}},
	{path: ".github/settings/rulesets/develop.json", name: "develop", role: "deploy", include: "refs/heads/develop", contexts: []string{"deploy-source-check-dev", "plan-dev-identity", "plan-dev-workload", "line-gate"}},
}

// writeRequirementRepo は、requirementEnvs のどの env も plan を2つ持つ checks.json と、生成どおりの8つの ruleset を建てます。
func writeRequirementRepo(t *testing.T) (string, branches) {
	t.Helper()
	root := t.TempDir()
	list := make([]map[string]any, 0, len(requirementEnvs))
	for _, d := range requirementEnvs {
		list = append(list, map[string]any{
			"name": "plan-" + d.Env, "workflow": "plan-" + d.Env + ".yaml", "paths": []string{}, "scope": "tree", "required": true,
			"plan_env": d.Env, "contexts": []string{"plan-" + d.Env + "-identity", "plan-" + d.Env + "-workload"},
		})
	}
	src, err := json.Marshal(map[string]any{"checks": list})
	require.NoError(t, err)
	writeFile(t, root, checksdecl.File, string(src))
	for _, s := range requirementSpecs {
		writeFile(t, root, s.path, rulesetFixture(s.name, s.include, s.role == roleLine, s.contexts...))
	}
	return root, lineBranches(requirementEnvs...)
}

// checkDeclared は、make repo-settings-check が ruleset の宣言について見る2つ —— 検証と、生成する区間のずれ —— を当てます。
func checkDeclared(root string, b branches) error {
	decls, err := readRulesets(root, b)
	if err != nil {
		return err
	}
	if drifted := driftedRulesets(decls); len(drifted) > 0 {
		return xerrors.Wrapf(errRulesetDrift, "%s", strings.Join(drifted, ", "))
	}
	return nil
}

func mustReplace(t *testing.T, src, from, to string) string {
	t.Helper()
	out := strings.Replace(src, from, to, 1)
	require.NotEqual(t, src, out, "置き換えが空振りすると、変えていない宣言を検査する")
	return out
}

// Test_rulesetRequirements は、各 ruleset を1つずつ壊し、そのファイルを名指して落ちることを確かめます。
func Test_rulesetRequirements(t *testing.T) {
	t.Parallel()

	t.Run("8つとも揃っていれば通る", func(t *testing.T) {
		t.Parallel()
		root, b := writeRequirementRepo(t)
		require.NoError(t, checkDeclared(root, b))
	})

	type mutation struct {
		name, from, to string
		wantErr        error
	}
	common := []mutation{
		{"deletion を外す", `{"type": "deletion"},`, ``, errRulesetPolicy},
		{"non_fast_forward を外す", `{"type": "non_fast_forward"},`, ``, errRulesetPolicy},
		{"pull_request を外す", `"type": "pull_request"`, `"type": "other"`, errRulesetPolicy},
		{"required_status_checks を外す", `"type": "required_status_checks"`, `"type": "other"`, errRulesetPolicy},
		{"スレッドの解決を外す", `"required_review_thread_resolution": true`, `"required_review_thread_resolution": false`, errRulesetPolicy},
		{"code owner の review を外す", `"require_code_owner_review": true`, `"require_code_owner_review": false`, errRulesetPolicy},
		{"merge のほかの方式を許す", `["merge"]`, `["merge", "squash"]`, errRulesetPolicy},
		{"承認者数を0にする", `"required_approving_review_count": 1`, `"required_approving_review_count": 0`, errRulesetPolicy},
		{"承認者数を省く", `"required_approving_review_count": 1,`, ``, errRulesetPolicy},
		{"name を変える", `"name": "`, `"name": "x`, errRulesetPolicy},
		{"target を変える", `"target": "branch"`, `"target": "tag"`, errRulesetPolicy},
		{"enforcement を緩める", `"enforcement": "active"`, `"enforcement": "evaluate"`, errRulesetPolicy},
		{"bypass を足す", `"bypass_actors": []`, `"bypass_actors": [{"actor_id": 5}]`, errRulesetPolicy},
		{"bypass_actors を省く", ",\n  \"bypass_actors\": []", ``, errRulesetPolicy},
		{"exclude に足す", `"exclude": []`, `"exclude": ["refs/heads/x"]`, errRulesetPolicy},
		{"exclude を省く", `"exclude": [],`, ``, errRulesetPolicy},
		{"exclude を null にする", `"exclude": []`, `"exclude": null`, errRulesetPolicy},
		{"exclude を配列でなくする", `"exclude": []`, `"exclude": ""`, errRulesetPolicy},
		{"作成時の扱いを省く", `"do_not_enforce_on_create"`, `"other"`, errRulesetPolicy},
		{"緩めた値を、大文字小文字の違うキーで隠す", `"enforcement": "active"`, `"enforcement": "disabled", "Enforcement": "active"`, errRegion},
		{"required の一覧のキーを大文字にする", `"required_status_checks": [`, `"REQUIRED_STATUS_CHECKS": [`, errRegion},
		{"required の一覧を別のルールへ移す", `"require_code_owner_review": true,`, `"require_code_owner_review": true, "required_status_checks": [],`, errRegion},
		{"対象を変える", `"refs/heads/`, `"refs/heads/x`, errRulesetDrift},
		{"報告元の限定を1つ外す", ",\n            \"integration_id\": 15368", ``, errRulesetDrift},
		{"報告元を1つ変える", `"integration_id": 15368`, `"integration_id": 1`, errRulesetDrift},
	}
	byRole := map[string][]mutation{
		roleLine: {{"作成時も課す", `"do_not_enforce_on_create": true`, `"do_not_enforce_on_create": false`, errRulesetPolicy}},
		roleDeploy: {
			{"作成時に課さない", `"do_not_enforce_on_create": false`, `"do_not_enforce_on_create": true`, errRulesetPolicy},
			{"strict にする", `"strict_required_status_checks_policy": false`, `"strict_required_status_checks_policy": true`, errRulesetPolicy},
			{"strict を省く", `"strict_required_status_checks_policy": false,`, ``, errRulesetPolicy},
		},
	}

	all := requirementSpecs
	for i, s := range all {
		fails := func(name string, wantErr error, mutate func(t *testing.T, root, src string)) {
			t.Run(s.name+" から"+name+"と落ちる", func(t *testing.T) {
				t.Parallel()
				root, b := writeRequirementRepo(t)
				src, err := os.ReadFile(filepath.Join(root, s.path))
				require.NoError(t, err)
				mutate(t, root, string(src))
				err = checkDeclared(root, b)
				require.ErrorIs(t, err, wantErr)
				assert.ErrorContains(t, err, s.path)
			})
		}
		for _, m := range slices.Concat(common, byRole[s.role]) {
			fails(m.name, m.wantErr, func(t *testing.T, root, src string) {
				t.Helper()
				writeFile(t, root, s.path, mustReplace(t, src, m.from, m.to))
			})
		}
		fails("ファイルを消す", errMissingRuleset, func(t *testing.T, root, _ string) {
			t.Helper()
			require.NoError(t, os.Remove(filepath.Join(root, s.path)))
		})

		rewrite := func(contexts []string) func(t *testing.T, root, src string) {
			return func(t *testing.T, root, _ string) {
				t.Helper()
				writeFile(t, root, s.path, rulesetFixture(s.name, s.include, s.role == roleLine, contexts...))
			}
		}
		for j, ctx := range s.contexts {
			fails("required の "+ctx+" を外す", errRulesetDrift, rewrite(slices.Delete(slices.Clone(s.contexts), j, j+1)))
			fails("required の "+ctx+" を重ねる", errRulesetDrift, rewrite(append(slices.Clone(s.contexts), ctx)))
		}
		other := all[(i+1)%len(all)]
		if other.role != s.role {
			other = all[i-1]
		}
		if s.role == roleDeploy {
			fails("required をほかの宛先のものに替える", errRulesetDrift, rewrite(other.contexts))
		}
		fails("対象をほかの種類と入れ替える", errRulesetDrift, func(t *testing.T, root, _ string) {
			t.Helper()
			writeFile(t, root, s.path, rulesetFixture(s.name, other.include, s.role == roleLine, s.contexts...))
			writeFile(t, root, other.path, rulesetFixture(other.name, s.include, other.role == roleLine, other.contexts...))
		})
	}

	t.Run("デプロイブランチを足して ruleset を足さなければ落ちる", func(t *testing.T) {
		t.Parallel()
		root, b := writeRequirementRepo(t)
		b.Deploy = append(slices.Clone(b.Deploy), branchdecl.DeployBranch{Branch: "sandbox", Env: "sbx"})
		err := checkDeclared(root, b)
		require.ErrorIs(t, err, errMissingRuleset)
		assert.ErrorContains(t, err, rulesetFile("sandbox"))
	})
}
