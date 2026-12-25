package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/xerrors"
)

const (
	oidcPrefix = "module.deployment_identity.module.github_oidc."
	planPath   = "tmp/ci-permissions/plan.json"
	declPath   = "tmp/ci-permissions/decl.json"
	// testDecl は、構造を持つ policy の無い Policy Test の宣言。
	testDecl = `{"policy_plan":{"deployment_identity":{"policy_structures":{"structure":"module.deployment_identity.module.github_oidc.terraform_data.policy_structures[0]","policies":{}}}}}`
	// planPermTotal は、前提の policy がすべて付いた plan の確認の件数。表と独立の定数から数える。
	planPermTotal = permissionsBase + governanceGated + delegatedGated + identityCenterGated + workloadGatedCount + budgetsGatedCount
)

// testDoc は、name を Sid に持つ文書。role ごとに区別できる。
func testDoc(name string) string {
	return `{"Version":"2012-10-17","Statement":[{"Sid":"` + strings.NewReplacer("-", "", "_", "").Replace(name) + `","Effect":"Allow","Action":"s3:GetObject","Resource":"*"}]}`
}

// planRC は、identity root の plan の resource_changes の1件。after は JSON の値そのもの（null なら削除）。
func planRC(address, typ, actions, after, unknown string) map[string]any {
	var a, u any
	if err := json.Unmarshal([]byte(after), &a); err != nil {
		panic(err)
	}

	if err := json.Unmarshal([]byte(unknown), &u); err != nil {
		panic(err)
	}

	before := a
	if strings.Contains(actions, "create") {
		before = nil
	}

	return map[string]any{"address": oidcPrefix + address, "mode": "managed", "type": typ,
		"change": map[string]any{"actions": json.RawMessage(actions), "before": before, "after": a, "after_unknown": u}}
}

func jsonOf(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}

	return string(b)
}

// identityPlanChanges は、env/admin/identity の plan のうち、CI の role の policy を決める resource の形
// （usecases/deployment-identity/internal/github-oidc の main.tf・policies.tf）。変更の無い plan なので、どれも no-op で
// after を持つ。
func identityPlanChanges() []map[string]any {
	keys := []string{"plan", "apply", "apply_identity", "unlock_identity", "unlock"}
	policy := func(name string) string { return "arn:aws:iam::" + testAccount + ":policy/" + name }
	managed := map[string][]string{
		"apply_identity": {policy("tabp-admin-ci-apply-identity-governance"), policy("tabp-admin-ci-apply-identity-governance-2"),
			policy("tabp-admin-ci-apply-identity-manage"), policy("tabp-admin-ci-apply-identity-members"),
			policy("tabp-admin-ci-apply-identity-governance-3")},
		"apply": {policy("tabp-admin-ci-apply-workload"), policy("tabp-admin-ci-apply-workload-2"), policy("tabp-admin-ci-apply-workload-3"), policy("tabp-admin-ci-apply-workload-read"), policy("tabp-admin-ci-apply-workload-read-2")},
		"plan":  {policy("tabp-admin-ci-apply-workload-read"), policy("tabp-admin-ci-apply-workload-read-2"), policy("tabp-admin-ci-governance-read-2")},
	}

	var out []map[string]any

	for _, k := range keys {
		role := "tabp-admin-ci-" + strings.ReplaceAll(k, "_", "-")
		inline := `aws_iam_role_policy.this["` + k + `"]`

		if k == "apply_identity" {
			inline = "aws_iam_role_policy.apply_identity"
		}

		arns := managed[k]
		if arns == nil {
			arns = []string{}
		}

		out = append(out,
			planRC(inline, typeRolePolicy, `["no-op"]`, jsonOf(map[string]any{"name": k, "role": role, "policy": testDoc(k)}), `{}`),
			planRC(`aws_iam_role_policies_exclusive.this["`+k+`"]`, typeRolePolicies, `["no-op"]`, jsonOf(map[string]any{"role_name": role, "policy_names": []string{k}}), `{}`),
			planRC(`aws_iam_role_policy_attachments_exclusive.this["`+k+`"]`, typeRoleAttachments, `["no-op"]`, jsonOf(map[string]any{"role_name": role, "policy_arns": arns}), `{}`),
		)
	}

	for address, name := range map[string]string{
		"aws_iam_policy.manage": "tabp-admin-ci-apply-identity-manage", "aws_iam_policy.governance[0]": "tabp-admin-ci-apply-identity-governance",
		"aws_iam_policy.governance_2[0]": "tabp-admin-ci-apply-identity-governance-2", "aws_iam_policy.members[0]": "tabp-admin-ci-apply-identity-members",
		"aws_iam_policy.workload": "tabp-admin-ci-apply-workload", "aws_iam_policy.workload_2": "tabp-admin-ci-apply-workload-2",
		"aws_iam_policy.workload_read": "tabp-admin-ci-apply-workload-read", "aws_iam_policy.workload_read_2": "tabp-admin-ci-apply-workload-read-2", "aws_iam_policy.workload_3": "tabp-admin-ci-apply-workload-3", `aws_iam_policy.boundary["ops-notification"]`: "tabp-admin-ci-boundary-ops-notification",
		"aws_iam_policy.governance_3[0]": "tabp-admin-ci-apply-identity-governance-3", "aws_iam_policy.governance_read_2[0]": "tabp-admin-ci-governance-read-2",
	} {
		out = append(out, planRC(address, typeManagedPolicy, `["no-op"]`, jsonOf(map[string]any{"name": name, "path": "/", "arn": policy(name), "policy": testDoc(name)}), `{}`))
	}

	return append(out, map[string]any{"address": "data.aws_region.current", "mode": "data", "type": "aws_region", "change": map[string]any{"actions": []string{"read"}}})
}

// withChange は、address の resource_changes を f で書き換えた写し。f が nil なら取り除く。
func withChange(changes []map[string]any, address string, f func(map[string]any) map[string]any) []map[string]any {
	var out []map[string]any

	for _, c := range changes {
		if c["address"] != oidcPrefix+address {
			out = append(out, c)

			continue
		}

		if f != nil {
			out = append(out, f(c))
		}
	}

	return out
}

func setAfter(after, unknown string) func(map[string]any) map[string]any {
	return func(c map[string]any) map[string]any {
		old := c["change"].(map[string]any)
		n := planRC(strings.TrimPrefix(c["address"].(string), oidcPrefix), c["type"].(string), string(old["actions"].(json.RawMessage)), after, unknown)

		if after == "null" {
			n["change"].(map[string]any)["before"] = old["after"]
		}

		return n
	}
}

func planOf(changes []map[string]any) string {
	return jsonOf(map[string]any{"format_version": "1.2", "resource_changes": changes})
}

// planFiles は、plan と宣言（testDecl）を置いた readFile の中身。
func planFiles(plan string) map[string]string {
	return map[string]string{planPath: plan, declPath: testDecl}
}

func mustChanges(t *testing.T, changes []map[string]any) []planChange {
	t.Helper()

	got, err := readPlanChanges([]byte(planOf(changes)))
	require.NoError(t, err)

	return got
}

func Test_parsePlanPermArgs(t *testing.T) {
	t.Parallel()

	t.Run("plan・project・region を受ける", func(t *testing.T) {
		t.Parallel()

		got, err := parsePlanPermArgs([]string{"-plan", "p.json", "-decl", "d.json", "-project", "tabp", "-region", "ap-northeast-1"})

		require.NoError(t, err)
		assert.Equal(t, planPermOptions{plan: "p.json", decl: "d.json", project: "tabp", region: "ap-northeast-1"}, got)
	})

	t.Run("-detail を受ける", func(t *testing.T) {
		t.Parallel()

		got, err := parsePlanPermArgs([]string{"-plan", "p.json", "-decl", "d.json", "-project", "tabp", "-region", "ap-northeast-1", "-detail", "detail.txt"})

		require.NoError(t, err)
		assert.Equal(t, "detail.txt", got.detail)
	})

	t.Run("-allow-deferral は既定で偽、渡せば真", func(t *testing.T) {
		t.Parallel()

		base := []string{"-plan", "p.json", "-decl", "d.json", "-project", "tabp", "-region", "ap-northeast-1"}

		got, err := parsePlanPermArgs(base)
		require.NoError(t, err)
		assert.False(t, got.allowDeferral, "渡さなければ延期を許さない")

		got, err = parsePlanPermArgs(append(base, "-allow-deferral"))
		require.NoError(t, err)
		assert.True(t, got.allowDeferral)
	})

	for name, args := range map[string][]string{
		"plan が無い":    {"-decl", "d", "-project", "tabp", "-region", "r"},
		"decl が無い":    {"-plan", "p", "-project", "tabp", "-region", "r"},
		"project が無い": {"-plan", "p", "-decl", "d", "-region", "r"},
		"region が無い":  {"-plan", "p", "-decl", "d", "-project", "tabp"},
		"余分な引数":       {"-plan", "p", "-decl", "d", "-project", "tabp", "-region", "r", "x"},
		"知らないフラグ":     {"-plan", "p", "-decl", "d", "-project", "tabp", "-region", "r", "-stage", "s"},
	} {
		t.Run(name+"なら errUsage", func(t *testing.T) {
			t.Parallel()

			_, err := parsePlanPermArgs(args)

			require.ErrorIs(t, err, errUsage)
		})
	}
}

func Test_readPlanChanges(t *testing.T) {
	t.Parallel()

	t.Run("resource_changes の各要素の address・mode・type・actions・after・before・after_unknown を読む", func(t *testing.T) {
		t.Parallel()

		got, err := readPlanChanges([]byte(`{"resource_changes":[{"address":"a.b","mode":"managed","type":"t","change":{"actions":["update"],"before":{"x":1},"after":{"x":2},"after_unknown":{"y":true}}},` +
			`{"address":"c.d","type":"t","change":{"actions":["delete"],"before":{"x":1},"after":null}}]}`))

		require.NoError(t, err)
		require.Len(t, got, 2)
		assert.Equal(t, planChange{address: "a.b", mode: "managed", typ: "t", actions: []string{"update"}, after: map[string]any{"x": 2.0}, before: map[string]any{"x": 1.0}, unknown: map[string]any{"y": true}}, got[0])
		assert.Nil(t, got[1].after)
		assert.Equal(t, map[string]any{"x": 1.0}, got[1].before)
	})

	for name, tc := range map[string]struct {
		body string
		want error
	}{
		"JSON でない":                {"x", errPlanPermJSON},
		"null":                    {"null", errPlanPermJSON},
		"object でない":              {"[]", errPlanPermJSON},
		"resource_changes が無い":    {`{"format_version":"1.2"}`, errPlanPermEmpty},
		"resource_changes が null": {`{"resource_changes":null}`, errPlanPermEmpty},
		"resource_changes が空":     {`{"resource_changes":[]}`, errPlanPermEmpty},
		"resource_changes が配列でない": {`{"resource_changes":{}}`, errPlanPermJSON},
		"要素が object でない":          {`{"resource_changes":["x"]}`, errPlanPermJSON},
		"要素に address が無い":         {`{"resource_changes":[{"type":"t"}]}`, errPlanPermJSON},
		"要素の address が空":          {`{"resource_changes":[{"address":"","type":"t"}]}`, errPlanPermJSON},
		"要素に type が無い":            {`{"resource_changes":[{"address":"a.b"}]}`, errPlanPermJSON},
		"要素の address が文字列でない":     {`{"resource_changes":[{"address":1,"type":"t"}]}`, errPlanPermJSON},
	} {
		t.Run(name+"なら失敗する", func(t *testing.T) {
			t.Parallel()

			_, err := readPlanChanges([]byte(tc.body))

			require.ErrorIs(t, err, tc.want)
		})
	}
}

func Test_planChange_unknownAt(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		unknown any
		want    bool
	}{
		"after_unknown が true なら、どの key も決まらない": {true, true},
		"key が true":        {map[string]any{"policy": true}, true},
		"一覧の要素のどれかが true":   {map[string]any{"policy": []any{false, true}}, true},
		"key が false":       {map[string]any{"policy": false}, false},
		"別の key だけが true":   {map[string]any{"id": true}, false},
		"after_unknown が無い": {nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, planChange{unknown: tc.unknown}.unknownAt("policy"))
		})
	}
}

func Test_anyTrue(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		v    any
		want bool
	}{
		"true":             {true, true},
		"false":            {false, false},
		"配列の要素":            {[]any{false, []any{true}}, true},
		"object の値":        {map[string]any{"a": map[string]any{"b": true}}, true},
		"true を持たない入れ子":    {map[string]any{"a": []any{false}}, false},
		"文字列の true は真としない": {"true", false},
		"nil":              {nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, anyTrue(tc.v))
		})
	}
}

func Test_planChange_owner(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		c    planChange
		want string
	}{
		"after の値":               {planChange{after: map[string]any{"role": "r"}}, "r"},
		"削除なら before の値":         {planChange{before: map[string]any{"role": "r"}}, "r"},
		"after で決まらなければ空":        {planChange{after: map[string]any{}, unknown: map[string]any{"role": true}}, ""},
		"文字列でなければ空":              {planChange{after: map[string]any{"role": 1.0}}, ""},
		"after と before のどちらも無い": {planChange{}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, tc.c.owner("role"))
		})
	}
}

func Test_planChange_stringsOf(t *testing.T) {
	t.Parallel()

	t.Run("文字列の配列を返す", func(t *testing.T) {
		t.Parallel()

		got, ok := planChange{after: map[string]any{"a": []any{"x", "y"}}}.stringsOf("a")

		require.True(t, ok)
		assert.Equal(t, []string{"x", "y"}, got)
	})

	for name, c := range map[string]planChange{
		"削除":          {before: map[string]any{"a": []any{"x"}}},
		"plan で決まらない": {after: map[string]any{"a": []any{"x", nil}}, unknown: map[string]any{"a": []any{false, true}}},
		"配列でない":       {after: map[string]any{"a": "x"}},
		"文字列でない要素":    {after: map[string]any{"a": []any{"x", 1.0}}},
		"key が無い":     {after: map[string]any{}},
	} {
		t.Run(name+"なら false", func(t *testing.T) {
			t.Parallel()

			_, ok := c.stringsOf("a")

			assert.False(t, ok)
		})
	}
}

func Test_planDocument(t *testing.T) {
	t.Parallel()

	t.Run("after の policy の文書を返す", func(t *testing.T) {
		t.Parallel()

		doc, reason := planDocument(planChange{address: "a.b", after: map[string]any{"policy": testDoc("x")}})

		assert.Equal(t, testDoc("x"), doc)
		assert.Empty(t, reason)
	})

	for name, tc := range map[string]struct {
		c    planChange
		want string
	}{
		"削除":          {planChange{address: "a.b", before: map[string]any{"policy": testDoc("x")}}, "a.b が削除される"},
		"plan で決まらない": {planChange{address: "a.b", after: map[string]any{}, unknown: map[string]any{"policy": true}}, "a.b の文書が plan で決まらない"},
		"文書が無い":       {planChange{address: "a.b", after: map[string]any{}}, "a.b に文書が無い"},
		"文書が文字列でない":   {planChange{address: "a.b", after: map[string]any{"policy": map[string]any{}}}, "a.b に文書が無い"},
		"JSON でない":    {planChange{address: "a.b", after: map[string]any{"policy": "x"}}, "a.b の文書を JSON の object として読めない"},
		"JSON の配列":    {planChange{address: "a.b", after: map[string]any{"policy": "[]"}}, "a.b の文書を JSON の object として読めない"},
	} {
		t.Run(name+"なら address を名指す理由", func(t *testing.T) {
			t.Parallel()

			doc, reason := planDocument(tc.c)

			assert.Empty(t, doc)
			assert.Equal(t, tc.want, reason)
		})
	}
}

func Test_policyNameOf(t *testing.T) {
	t.Parallel()

	for arn, want := range map[string]string{
		"arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload":  "tabp-admin-ci-apply-workload",
		"arn:aws:iam::123456789012:policy/path/to/tabp-admin-ci-apply-x": "tabp-admin-ci-apply-x",
		"arn:aws:iam::123456789012:role/tabp-admin-ci-plan":              "",
		"": "",
	} {
		t.Run(arn, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, want, policyNameOf(arn))
		})
	}
}

func Test_only(t *testing.T) {
	t.Parallel()

	t.Run("型と key の値が合うものだけを、並びを保って返す", func(t *testing.T) {
		t.Parallel()

		changes := []planChange{
			{address: "a", typ: "t", after: map[string]any{"role": "r"}},
			{address: "b", typ: "u", after: map[string]any{"role": "r"}},
			{address: "c", typ: "t", after: map[string]any{"role": "s"}},
			{address: "d", typ: "t", before: map[string]any{"role": "r"}},
		}

		var got []string
		for _, c := range only(changes, "t", "role", "r") {
			got = append(got, c.address)
		}

		assert.Equal(t, []string{"a", "d"}, got)
	})
}

func Test_planDocuments(t *testing.T) {
	t.Parallel()

	n := testNames("")

	t.Run("変更の無い plan の no-op の resource の after から、5つの role の inline と managed の文書を導く", func(t *testing.T) {
		t.Parallel()

		got := planDocuments(mustChanges(t, identityPlanChanges()), n, structureDecl{})

		assert.Equal(t, map[string]rolePolicies{
			"plan": {docs: []string{testDoc("plan"), testDoc("tabp-admin-ci-apply-workload-read"), testDoc("tabp-admin-ci-apply-workload-read-2"), testDoc("tabp-admin-ci-governance-read-2")},
				managed: []string{"tabp-admin-ci-apply-workload-read", "tabp-admin-ci-apply-workload-read-2", "tabp-admin-ci-governance-read-2"}},
			"apply": {docs: []string{testDoc("apply"), testDoc("tabp-admin-ci-apply-workload"), testDoc("tabp-admin-ci-apply-workload-2"), testDoc("tabp-admin-ci-apply-workload-3"), testDoc("tabp-admin-ci-apply-workload-read"), testDoc("tabp-admin-ci-apply-workload-read-2")},
				managed: []string{"tabp-admin-ci-apply-workload", "tabp-admin-ci-apply-workload-2", "tabp-admin-ci-apply-workload-3", "tabp-admin-ci-apply-workload-read", "tabp-admin-ci-apply-workload-read-2"}},
			"apply-identity": {docs: []string{testDoc("apply_identity"), testDoc("tabp-admin-ci-apply-identity-governance"), testDoc("tabp-admin-ci-apply-identity-governance-2"),
				testDoc("tabp-admin-ci-apply-identity-manage"), testDoc("tabp-admin-ci-apply-identity-members"), testDoc("tabp-admin-ci-apply-identity-governance-3")},
				managed: []string{"tabp-admin-ci-apply-identity-governance", "tabp-admin-ci-apply-identity-governance-2", "tabp-admin-ci-apply-identity-governance-3",
					"tabp-admin-ci-apply-identity-manage", "tabp-admin-ci-apply-identity-members"}},
			"unlock-identity": {docs: []string{testDoc("unlock_identity")}},
			"unlock":          {docs: []string{testDoc("unlock")}},
		}, got)
	})

	t.Run("no-op の resource が after を持たなければ、その role は文書を決められない", func(t *testing.T) {
		t.Parallel()

		changes := withChange(identityPlanChanges(), `aws_iam_role_policy.this["plan"]`, func(c map[string]any) map[string]any {
			c["change"].(map[string]any)["after"] = nil

			return c
		})

		got := planDocuments(mustChanges(t, changes), n, structureDecl{})

		assert.Equal(t, `module.deployment_identity.module.github_oidc.aws_iam_role_policy.this["plan"] が削除される`, got["plan"].unresolved)
		assert.Empty(t, got["unlock"].unresolved)
	})
}

func Test_roleDocuments(t *testing.T) {
	t.Parallel()

	const role = "tabp-admin-ci-plan"

	for name, tc := range map[string]struct {
		changes []map[string]any
		want    string
	}{
		"role の resource が plan に無い": {withChange(withChange(withChange(identityPlanChanges(),
			`aws_iam_role_policy.this["plan"]`, nil), `aws_iam_role_policies_exclusive.this["plan"]`, nil), `aws_iam_role_policy_attachments_exclusive.this["plan"]`, nil),
			"plan に tabp-admin-ci-plan の aws_iam_role_policies_exclusive が 0 個、aws_iam_role_policy_attachments_exclusive が 0 個（1個ずつを期待）"},
		"aws_iam_role_policies_exclusive が2つ": {append(identityPlanChanges(),
			planRC(`aws_iam_role_policies_exclusive.x`, typeRolePolicies, `["no-op"]`, `{"role_name":"tabp-admin-ci-plan","policy_names":["plan"]}`, `{}`)),
			"plan に tabp-admin-ci-plan の aws_iam_role_policies_exclusive が 2 個、aws_iam_role_policy_attachments_exclusive が 1 個（1個ずつを期待）"},
		"aws_iam_role_policies_exclusive が削除される": {withChange(identityPlanChanges(), `aws_iam_role_policies_exclusive.this["plan"]`, setAfter("null", "null")),
			oidcPrefix + `aws_iam_role_policies_exclusive.this["plan"] が削除される`},
		"policy_names が plan で決まらない": {withChange(identityPlanChanges(), `aws_iam_role_policies_exclusive.this["plan"]`, setAfter(`{"role_name":"tabp-admin-ci-plan"}`, `{"policy_names":true}`)),
			oidcPrefix + `aws_iam_role_policies_exclusive.this["plan"] の policy_names が plan で決まらない`},
		"inline の文書が plan で決まらない（作り直しの plan の形）": {withChange(identityPlanChanges(), `aws_iam_role_policy.this["plan"]`, setAfter(`{"name":"plan","role":"tabp-admin-ci-plan"}`, `{"id":true,"policy":true}`)),
			oidcPrefix + `aws_iam_role_policy.this["plan"] の文書が plan で決まらない`},
		"inline の文書が JSON でない": {withChange(identityPlanChanges(), `aws_iam_role_policy.this["plan"]`, setAfter(`{"name":"plan","role":"tabp-admin-ci-plan","policy":"x"}`, `{}`)),
			oidcPrefix + `aws_iam_role_policy.this["plan"] の文書を JSON の object として読めない`},
		"inline が policy_names より少ない": {withChange(identityPlanChanges(), `aws_iam_role_policy.this["plan"]`, nil),
			`inline policy の文書が 0 個で、` + oidcPrefix + `aws_iam_role_policies_exclusive.this["plan"] の policy_names の 1 個と合わない`},
		"inline が policy_names より多い": {append(identityPlanChanges(),
			planRC(`aws_iam_role_policy.extra`, typeRolePolicy, `["create"]`, jsonOf(map[string]any{"name": "extra", "role": role, "policy": testDoc("extra")}), `{"id":true}`)),
			`inline policy の文書が 2 個で、` + oidcPrefix + `aws_iam_role_policies_exclusive.this["plan"] の policy_names の 1 個と合わない`},
		"inline の role が plan で決まらなければ、数の突き合わせで落ちる": {withChange(identityPlanChanges(), `aws_iam_role_policy.this["plan"]`, setAfter(`{"name":"plan","policy":"{}"}`, `{"role":true}`)),
			`inline policy の文書が 0 個で、` + oidcPrefix + `aws_iam_role_policies_exclusive.this["plan"] の policy_names の 1 個と合わない`},
		"policy_arns が plan で決まらない": {withChange(identityPlanChanges(), `aws_iam_role_policy_attachments_exclusive.this["plan"]`, setAfter(`{"role_name":"tabp-admin-ci-plan","policy_arns":[null]}`, `{"policy_arns":[true]}`)),
			oidcPrefix + `aws_iam_role_policy_attachments_exclusive.this["plan"] の policy_arns が plan で決まらない`},
		"attachment が削除される": {withChange(identityPlanChanges(), `aws_iam_role_policy_attachments_exclusive.this["plan"]`, setAfter("null", "null")),
			oidcPrefix + `aws_iam_role_policy_attachments_exclusive.this["plan"] が削除される`},
		"policy_arns の policy が plan に無い": {withChange(identityPlanChanges(), `aws_iam_policy.workload_read`, nil),
			`managed policy の文書が 2 個で、` + oidcPrefix + `aws_iam_role_policy_attachments_exclusive.this["plan"] の policy_arns の 3 個と合わない`},
		"policy_arns が policy の ARN でない": {withChange(identityPlanChanges(), `aws_iam_role_policy_attachments_exclusive.this["plan"]`, setAfter(`{"role_name":"tabp-admin-ci-plan","policy_arns":["arn:aws:iam::123456789012:role/x"]}`, `{}`)),
			`managed policy の文書が 0 個で、` + oidcPrefix + `aws_iam_role_policy_attachments_exclusive.this["plan"] の policy_arns の 1 個と合わない`},
		"同じ ARN の aws_iam_policy が2つ（ARN の無い方は name と path から組む）": {append(identityPlanChanges(),
			planRC(`aws_iam_policy.dup`, typeManagedPolicy, `["no-op"]`, jsonOf(map[string]any{"name": "tabp-admin-ci-apply-workload-read", "policy": testDoc("dup")}), `{}`)),
			`managed policy の文書が 2 個で、` + oidcPrefix + `aws_iam_role_policy_attachments_exclusive.this["plan"] の policy_arns の 3 個と合わない`},
		"managed の文書が plan で決まらない": {withChange(identityPlanChanges(), `aws_iam_policy.workload_read`, setAfter(`{"name":"tabp-admin-ci-apply-workload-read"}`, `{"policy":true}`)),
			oidcPrefix + `aws_iam_policy.workload_read の文書が plan で決まらない`},
		"managed の policy が削除される": {withChange(identityPlanChanges(), `aws_iam_policy.workload_read`, setAfter("null", "null")),
			oidcPrefix + `aws_iam_policy.workload_read が削除される`},
		"aws_iam_role_policy_attachments_exclusive だけが0個": {withChange(identityPlanChanges(), `aws_iam_role_policy_attachments_exclusive.this["plan"]`, nil),
			"plan に tabp-admin-ci-plan の aws_iam_role_policies_exclusive が 1 個、aws_iam_role_policy_attachments_exclusive が 0 個（1個ずつを期待）"},
		"aws_iam_role_policy_attachments_exclusive だけが2つ": {append(identityPlanChanges(),
			planRC(`aws_iam_role_policy_attachments_exclusive.x`, typeRoleAttachments, `["no-op"]`, `{"role_name":"tabp-admin-ci-plan","policy_arns":[]}`, `{}`)),
			"plan に tabp-admin-ci-plan の aws_iam_role_policies_exclusive が 1 個、aws_iam_role_policy_attachments_exclusive が 2 個（1個ずつを期待）"},
		"policy_arns に同じ ARN が2つ": {withChange(identityPlanChanges(), `aws_iam_role_policy_attachments_exclusive.this["plan"]`,
			setAfter(`{"role_name":"tabp-admin-ci-plan","policy_arns":["arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-read","arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-read"]}`, `{}`)),
			oidcPrefix + `aws_iam_role_policy_attachments_exclusive.this["plan"] の policy_arns に同じ policy が2つある`},
		"aws_iam_policy の name が plan で決まらず ARN も無い": {withChange(identityPlanChanges(), `aws_iam_policy.workload_read`, setAfter(`{"policy":"{}"}`, `{"name":true,"arn":true}`)),
			`managed policy の文書が 2 個で、` + oidcPrefix + `aws_iam_role_policy_attachments_exclusive.this["plan"] の policy_arns の 3 個と合わない`},
		"名前は同じでも ARN が違う（path が違う）": {withChange(identityPlanChanges(), `aws_iam_policy.workload_read`,
			setAfter(`{"name":"tabp-admin-ci-apply-workload-read","path":"/x/","arn":"arn:aws:iam::123456789012:policy/x/tabp-admin-ci-apply-workload-read","policy":"{}"}`, `{}`)),
			`managed policy の文書が 2 個で、` + oidcPrefix + `aws_iam_role_policy_attachments_exclusive.this["plan"] の policy_arns の 3 個と合わない`},
		"名前は同じでもアカウントが違う": {withChange(identityPlanChanges(), `aws_iam_policy.workload_read`,
			setAfter(`{"name":"tabp-admin-ci-apply-workload-read","arn":"arn:aws:iam::210987654321:policy/tabp-admin-ci-apply-workload-read","policy":"{}"}`, `{}`)),
			`managed policy の文書が 2 個で、` + oidcPrefix + `aws_iam_role_policy_attachments_exclusive.this["plan"] の policy_arns の 3 個と合わない`},
		"inline も managed も0個": {withChange(withChange(withChange(identityPlanChanges(),
			`aws_iam_role_policy.this["plan"]`, nil),
			`aws_iam_role_policies_exclusive.this["plan"]`, setAfter(`{"role_name":"tabp-admin-ci-plan","policy_names":[]}`, `{}`)),
			`aws_iam_role_policy_attachments_exclusive.this["plan"]`, setAfter(`{"role_name":"tabp-admin-ci-plan","policy_arns":[]}`, `{}`)),
			"plan に tabp-admin-ci-plan の文書が1つも無い"},
	} {
		t.Run(name+"なら、文書を決められない", func(t *testing.T) {
			t.Parallel()

			got := roleDocuments(mustChanges(t, tc.changes), testNames(""), role, structureDecl{})

			assert.Equal(t, rolePolicies{unresolved: tc.want}, got)
			assert.NotContains(t, got.unresolved, "arn:", "理由は address を名指し、ARN を出さない")
		})
	}
}

func Test_managedPolicyARN(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		c    planChange
		want string
	}{
		"plan で決まった arn": {planChange{after: map[string]any{"arn": "arn:aws:iam::1:policy/p/x", "name": "x"}}, "arn:aws:iam::1:policy/p/x"},
		"arn が決まらなければ、account・path・name から組む": {planChange{after: map[string]any{"name": "x", "path": "/p/"}, unknown: map[string]any{"arn": true}},
			"arn:aws:iam::" + testAccount + ":policy/p/x"},
		"path が無ければ /":         {planChange{after: map[string]any{"name": "x"}}, "arn:aws:iam::" + testAccount + ":policy/x"},
		"削除なら before の値から組む":   {planChange{before: map[string]any{"name": "x"}}, "arn:aws:iam::" + testAccount + ":policy/x"},
		"name も arn も決まらなければ空": {planChange{after: map[string]any{}, unknown: map[string]any{"name": true, "arn": true}}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, managedPolicyARN(tc.c, testAccount))
		})
	}
}

func identityCenterChange(address, typ string) map[string]any {
	return map[string]any{"address": address, "mode": "managed", "type": typ,
		"change": map[string]any{"actions": []string{"no-op"}, "before": map[string]any{}, "after": map[string]any{}, "after_unknown": map[string]any{}}}
}

func withMode(change map[string]any, mode string) map[string]any {
	out := maps.Clone(change)
	out["mode"] = mode

	return out
}

func deleteOnly(change map[string]any) map[string]any {
	out := maps.Clone(change)
	out["change"] = map[string]any{"actions": []string{"delete"}, "before": map[string]any{}, "after": nil, "after_unknown": map[string]any{}}

	return out
}

func withoutIdentityCenterPolicies(changes []map[string]any, names ...string) []map[string]any {
	return withApplyIdentityPolicies(changes, slices.DeleteFunc([]string{"tabp-admin-ci-apply-identity-governance", "tabp-admin-ci-apply-identity-governance-2",
		"tabp-admin-ci-apply-identity-manage", "tabp-admin-ci-apply-identity-members", "tabp-admin-ci-apply-identity-governance-3"}, func(p string) bool {
		return slices.Contains(names, p)
	}))
}

func withApplyIdentityPolicies(changes []map[string]any, names []string) []map[string]any {
	arns := []string{}
	for _, p := range names {
		arns = append(arns, "arn:aws:iam::"+testAccount+":policy/"+p)
	}

	return withChange(changes, `aws_iam_role_policy_attachments_exclusive.this["apply_identity"]`,
		setAfter(jsonOf(map[string]any{"role_name": "tabp-admin-ci-apply-identity", "policy_arns": arns}), `{}`))
}

func Test_identityCenterPlanned(t *testing.T) {
	t.Parallel()

	access := "module.organization_baseline.module.access[0]."

	for name, tc := range map[string]struct {
		changes []map[string]any
		want    bool
	}{
		"permission set が在れば true": {[]map[string]any{identityCenterChange(access+`aws_ssoadmin_permission_set.this["read_only"]`, typePermissionSet)}, true},
		"割当が在れば true":              {[]map[string]any{identityCenterChange(access+`aws_ssoadmin_account_assignment.management["read_only/owner"]`, typeAccountAssignment)}, true},
		"同じ型の data source だけなら false": {[]map[string]any{withMode(identityCenterChange("module.x.data.aws_ssoadmin_permission_set.this", typePermissionSet), "data"),
			withMode(identityCenterChange("data.aws_ssoadmin_permission_set.this", typePermissionSet), "data")}, false},
		"module の名前が data の managed resource なら true": {[]map[string]any{identityCenterChange("module.data.aws_ssoadmin_permission_set.this", typePermissionSet)}, true},
		"削除だけの変更なら false":                             {[]map[string]any{deleteOnly(identityCenterChange(access+`aws_ssoadmin_account_assignment.management["read_only/owner"]`, typeAccountAssignment))}, false},
		"ほかの Identity Center の型だけなら false":            {[]map[string]any{identityCenterChange(access+"aws_ssoadmin_permission_set_inline_policy.organization_admin", "aws_ssoadmin_permission_set_inline_policy")}, false},
		"Identity Center の resource が無ければ false":      {identityPlanChanges(), false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, identityCenterPlanned(mustChanges(t, tc.changes)))
		})
	}
}

func Test_planGates(t *testing.T) {
	t.Parallel()

	n := testNames("")
	resolved := planDocuments(mustChanges(t, identityPlanChanges()), n, structureDecl{})

	gateNames := map[gate]string{gateNone: "条件の無い区分", gateGovernance: "統制", gateDelegatedAdmin: "委任管理者", gateIdentityCenter: "IAM Identity Center ", gateWorkload: "workload"}

	for g, name := range gateNames {
		t.Run("plan の managed policy の名前で、"+name+"の区分の付き方を attached と決める", func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, gateAttached, planGates(n, resolved, true)[g].state)
		})
	}

	absent := map[string]rolePolicies{n.applyIdentity: {docs: []string{"{}"}, managed: []string{"tabp-admin-ci-apply-identity-manage"}}, n.apply: {docs: []string{"{}"}}}

	for _, g := range []gate{gateGovernance, gateDelegatedAdmin, gateIdentityCenter, gateWorkload} {
		t.Run(gateNames[g]+"の policy が付いていなければ absent", func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, gateAbsent, planGates(n, absent, false)[g].state)
		})
	}

	t.Run("Identity Center の resource が plan に在るのに policy がどちらも付いていなければ、unknown で NG を持つ", func(t *testing.T) {
		t.Parallel()

		got := planGates(n, absent, true)[gateIdentityCenter]

		assert.Equal(t, gateUnknown, got.state)
		require.NotNil(t, got.ng.eval)
		assert.Equal(t, "apply-identity: plan の後に IAM Identity Center の permission set か割当が在るのに、IAM Identity Center の書き込みと読み取りの policy が付いていない", got.ng.desc)

		v, _ := got.ng.eval(nil)
		assert.False(t, v.ok)
	})

	t.Run("Identity Center の resource も policy も plan に無ければ absent のまま", func(t *testing.T) {
		t.Parallel()

		got := planGates(n, absent, false)[gateIdentityCenter]

		assert.Equal(t, gateAbsent, got.state)
		assert.Nil(t, got.ng.eval)
	})

	t.Run("role の文書を決められなければ unknown で、NG は統制と workload の側が持つ", func(t *testing.T) {
		t.Parallel()

		p := map[string]rolePolicies{n.applyIdentity: {unresolved: "a"}, n.apply: {unresolved: "b"}}
		got := planGates(n, p, true)

		assert.Equal(t, gateUnknown, got[gateGovernance].state)
		assert.Equal(t, gateUnknown, got[gateDelegatedAdmin].state)
		assert.Nil(t, got[gateDelegatedAdmin].ng.eval)
		assert.Equal(t, gateUnknown, got[gateWorkload].state)
		assert.Equal(t, gateUnknown, got[gateIdentityCenter].state)

		v, _ := got[gateGovernance].ng.eval(nil)
		assert.Equal(t, verdict{reason: "a"}, v)

		v, _ = got[gateIdentityCenter].ng.eval(nil)
		assert.Equal(t, verdict{reason: "a"}, v)

		v, _ = got[gateWorkload].ng.eval(nil)
		assert.Equal(t, verdict{reason: "b"}, v)
	})
}

func Test_planPermissionGroups(t *testing.T) {
	t.Parallel()

	n := testNames("")
	resolved := planDocuments(mustChanges(t, identityPlanChanges()), n, structureDecl{})

	t.Run("前提の policy がすべて付けば、permissions の表のすべての行を role の文書で評価する", func(t *testing.T) {
		t.Parallel()

		groups := planPermissionGroups(n, resolved, true, testKeyARN, "", testInstance, testOrg)

		headings := sectionHeadings(permissionSections(n, testKeyARN, "", testInstance, testOrg))
		total := assertGroupsResolved(t, groups, headings, resolved)

		assert.Len(t, groups, len(headings))
		assert.Equal(t, planPermTotal, total)
	})

	keyPropertyHeading := "# 鍵の性質の条件で限った作成と設定（deployment-identity/ADR-0201 決定3・4）"
	keyPropertyGroup := func(t *testing.T, groups []planGroup) planGroup {
		t.Helper()

		i := slices.IndexFunc(groups, func(g planGroup) bool { return g.heading == keyPropertyHeading })
		require.GreaterOrEqual(t, i, 0)

		return groups[i]
	}

	t.Run("governance-4 が plan で付いていなければ、鍵の性質の条件で限った作成と設定を許さない行を評価する", func(t *testing.T) {
		t.Parallel()

		g := keyPropertyGroup(t, planPermissionGroups(n, resolved, true, testKeyARN, "", testInstance, testOrg))

		require.Len(t, g.items, keyPropertyRows)

		for _, it := range g.items {
			require.NotNil(t, it.row, it.check.desc)
			assert.Equal(t, implicitDeny, it.row.want, it.check.desc)
		}
	})

	t.Run("governance-4 が plan で付いていれば、その行を評価せず、作成を対称暗号の鍵に限る行と ok の注記を置く", func(t *testing.T) {
		t.Parallel()

		p := maps.Clone(resolved)

		ai := p[n.applyIdentity]
		ai.managed = append(slices.Clone(ai.managed), "tabp-admin-ci-apply-identity-governance-4")
		p[n.applyIdentity] = ai

		g := keyPropertyGroup(t, planPermissionGroups(n, p, true, testKeyARN, "", testInstance, testOrg))

		require.Len(t, g.items, keyPropertyGated+1)

		var descs []string

		for _, it := range g.items[:keyPropertyGated] {
			require.NotNil(t, it.row, it.check.desc)
			assert.Equal(t, p[n.applyIdentity].docs, it.row.docs, it.check.desc)

			descs = append(descs, it.row.desc())
		}

		assert.Equal(t, expand(permKeyPropertyGatedDescs, ""), descs)

		note := g.items[keyPropertyGated]
		assert.Nil(t, note.row)
		assert.Equal(t, strings.TrimSpace(keyPropertyAttached), note.check.desc)

		v, err := note.check.eval(nil)
		require.NoError(t, err)
		assert.True(t, v.ok)
	})

	t.Run("前提の policy が plan で付いていなければ、注記で通さずに区分ごとに NG を1件置く", func(t *testing.T) {
		t.Parallel()

		p := maps.Clone(resolved)

		p[n.applyIdentity] = rolePolicies{docs: []string{"{}"}, managed: []string{"tabp-admin-ci-apply-identity-governance-3", "tabp-admin-ci-apply-identity-manage"}}

		groups := planPermissionGroups(n, p, true, testKeyARN, "", testInstance, testOrg)

		fixed := fixedItems(t, groups, false)

		assert.Equal(t, []string{
			"# 統制の構成物と apply-identity の policy（deployment-identity/ADR-0201 決定3・5・7・22） | この区分の前提の managed policy が plan で付いていない（条件つきの " + strconv.Itoa(governanceGated) + " 行を確かめない）",
			"# 委任管理者の指定（deployment-identity/ADR-0201 決定7・21、repository-wide/ADR-0209 決定4） | この区分の前提の managed policy が plan で付いていない（条件つきの " + strconv.Itoa(delegatedGated) + " 行を確かめない）",
		}, fixed)
	})

	t.Run("Identity Center の policy が plan で付いていなければ、付けない構成として ok を1件置く", func(t *testing.T) {
		t.Parallel()

		p := maps.Clone(resolved)

		p[n.applyIdentity] = withoutManaged(p[n.applyIdentity], "tabp-admin-ci-apply-identity-governance-3")

		got := fixedItems(t, planPermissionGroups(n, p, false, testKeyARN, "", unreadInstance, testOrg), true)

		assert.Equal(t, []string{
			"# IAM Identity Center の permission set と割当（deployment-identity/ADR-0201 決定3・4・5・7・21） | この区分の前提の managed policy が plan で付いていない（付けない構成。条件つきの " + strconv.Itoa(identityCenterGated) + " 行を確かめない）",
		}, got)
	})

	t.Run("Identity Center の resource が plan に在るのに policy がどちらも付いていなければ、Identity Center の区分に NG を1件置く", func(t *testing.T) {
		t.Parallel()

		p := maps.Clone(resolved)

		p[n.applyIdentity] = withoutManaged(p[n.applyIdentity], "tabp-admin-ci-apply-identity-governance-3")

		got := fixedItems(t, planPermissionGroups(n, p, true, testKeyARN, "", unreadInstance, testOrg), false)

		assert.Equal(t, []string{
			"# IAM Identity Center の permission set と割当（deployment-identity/ADR-0201 決定3・4・5・7・21） | apply-identity: plan の後に IAM Identity Center の permission set か割当が在るのに、IAM Identity Center の書き込みと読み取りの policy が付いていない",
		}, got)
	})

	t.Run("role の文書を決められなければ、その role の行は理由を持ち、統制・委任管理者・Identity Center の NG を1件ずつ置く", func(t *testing.T) {
		t.Parallel()

		p := maps.Clone(resolved)

		p[n.applyIdentity] = rolePolicies{unresolved: "x の文書が plan で決まらない"}

		groups := planPermissionGroups(n, p, true, testKeyARN, "", testInstance, testOrg)

		fixed := assertUnresolvedRoleItems(t, groups, n.applyIdentity, "x の文書が plan で決まらない")

		assert.Equal(t, []string{
			"apply-identity: plan で managed policy を決められないので、統制の policy とメンバーの role の policy が付いているかを決められない",
			"この区分の前提の managed policy の付き方を決められない（上の区分の NG。条件つきの " + strconv.Itoa(delegatedGated) + " 行を確かめない）",
			"apply-identity: plan で managed policy を決められないので、IAM Identity Center の policy が付いているかを決められない",
			"この区分の前提の managed policy の付き方を決められない（上の区分の NG。条件つきの " + strconv.Itoa(keyPropertyGated+keyPropertyRows) + " 行を確かめない）",
		}, fixed)
	})

	workloadHeadings := []string{"# workload の権限の policy と permissions boundary（deployment-identity/ADR-0201 決定5・13-17）", "# budgets と Cost Anomaly Detection（deployment-identity/ADR-0201 決定13）"}

	for name, apply := range map[string]rolePolicies{
		"absent":         {docs: []string{"{}"}},
		"unknown（名前が違う）": {docs: []string{"{}"}, managed: []string{"x"}},
		"unknown（role の文書を決められない）": {unresolved: "y"},
	} {
		t.Run("workload の gate が "+name+" なら、workload と budgets の区分は表の行と NG 1件だけを持つ", func(t *testing.T) {
			t.Parallel()

			p := maps.Clone(resolved)

			p[n.apply] = apply

			got := failedFixedCounts(t, planPermissionGroups(n, p, true, testKeyARN, "", testInstance, testOrg), workloadHeadings)

			assert.Equal(t, []int{1, len(permWorkloadDescs) + 1, 1, len(permBudgetsDescs) + 1}, got)
		})
	}

	t.Run("state の鍵を読めなければ、鍵の区分の先頭にその NG を置き、鍵の行は理由を持つ", func(t *testing.T) {
		t.Parallel()

		groups := planPermissionGroups(n, resolved, true, "arn:unknown", "呼び出しが失敗: x", testInstance, testOrg)

		require.Nil(t, groups[1].items[0].row)
		assert.Equal(t, "state の鍵の ARN（alias/tabp-admin-tfstate）を読めない", groups[1].items[0].check.desc)

		keyRows := assertResourceRowsUnresolved(t, groups, "arn:unknown", "state の鍵の ARN を読めない")

		// 鍵の区分 6、unlock-identity と unlock の各 1。
		assert.Equal(t, 8, keyRows)
	})
}

// sectionHeadings は、sections の見出しの一覧。
func sectionHeadings(sections []section) []string {
	headings := make([]string, 0, len(sections))
	for _, s := range sections {
		headings = append(headings, s.heading)
	}

	return headings
}

// assertGroupsResolved は、groups の見出しが headings の同じ位置の値で、どの項目も role の文書（resolved）を持つ表の行である
// ことを確かめ、項目の数を返す。
func assertGroupsResolved(t *testing.T, groups []planGroup, headings []string, resolved map[string]rolePolicies) int {
	t.Helper()

	total := 0

	for i, g := range groups {
		assert.Equal(t, headings[i], g.heading)

		for _, it := range g.items {
			require.NotNil(t, it.row, it.check.desc)
			assert.Equal(t, resolved[it.row.role].docs, it.row.docs, it.check.desc)
			assert.Empty(t, it.row.unresolved, it.check.desc)

			total++
		}
	}

	return total
}

// fixedItems は、groups の表の行でない項目の `<見出し> | <説明>` の一覧。どの項目の判定の ok も wantOK であることを確かめる。
func fixedItems(t *testing.T, groups []planGroup, wantOK bool) []string {
	t.Helper()

	var got []string

	for _, g := range groups {
		for _, it := range g.items {
			if it.row != nil {
				continue
			}

			v, _ := it.check.eval(nil)
			assert.Equal(t, wantOK, v.ok, it.check.desc)

			got = append(got, g.heading+" | "+it.check.desc)
		}
	}

	return got
}

// withoutManaged は、p の managed policy の名前から name を除いたもの。
func withoutManaged(p rolePolicies, name string) rolePolicies {
	p.managed = slices.DeleteFunc(slices.Clone(p.managed), func(m string) bool { return m == name })

	return p
}

// assertUnresolvedRoleItems は、groups の表の行のうち role の行だけが理由 reason を持ち文書を持たないことを確かめ、表の行で
// ない項目の説明の一覧を返す。
func assertUnresolvedRoleItems(t *testing.T, groups []planGroup, role, reason string) []string {
	t.Helper()

	var fixed []string

	for _, g := range groups {
		for _, it := range g.items {
			switch {
			case it.row == nil:
				fixed = append(fixed, it.check.desc)
			case it.row.role == role:
				assert.Equal(t, reason, it.row.unresolved)
				assert.Empty(t, it.row.docs)
			default:
				assert.Empty(t, it.row.unresolved)
			}
		}
	}

	return fixed
}

// failedFixedCounts は、groups のうち見出しが headings に在る区分ごとの、表の行でない項目の数と項目の数を並べたもの。表の行で
// ない項目がどれも NG であることを確かめる。
func failedFixedCounts(t *testing.T, groups []planGroup, headings []string) []int {
	t.Helper()

	var got []int

	for _, g := range groups {
		if !slices.Contains(headings, g.heading) {
			continue
		}

		fixed := 0

		for _, it := range g.items {
			if it.row == nil {
				v, _ := it.check.eval(nil)
				assert.False(t, v.ok, g.heading)

				fixed++
			}
		}

		got = append(got, fixed, len(g.items))
	}

	return got
}

// assertResourceRowsUnresolved は、groups の表の行のうち resource を resource にする行が理由 reason を持つことを確かめ、その
// 行の数を返す。
func assertResourceRowsUnresolved(t *testing.T, groups []planGroup, resource, reason string) int {
	t.Helper()

	rows := 0

	for _, g := range groups {
		for _, it := range g.items {
			if it.row != nil && it.row.resource == resource {
				assert.Equal(t, reason, it.row.unresolved)

				rows++
			}
		}
	}

	return rows
}

func Test_planNGLine(t *testing.T) {
	t.Parallel()

	r := simCtx(allowed, "plan", "arn:aws:s3:::secret-bucket", []string{ctxEntry("s3:prefix", "secret-prefix", "string")}, "s3:A", "s3:B")

	t.Run("表の行は role・action の一覧・期待・理由だけを出し、resource と context を出さない", func(t *testing.T) {
		t.Parallel()

		got := planNGLine(planItem{check: simCheck(r, testNames("")), row: &r}, verdict{reason: "違う判定: s3:A=implicitDeny"})

		assert.Equal(t, "NG  plan: s3:A s3:B が allowed（違う判定: s3:A=implicitDeny）", got)
	})

	t.Run("理由が無ければ括弧を付けない", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, "NG  plan: s3:A s3:B が allowed", planNGLine(planItem{row: &r}, verdict{}))
	})

	t.Run("表の行でない確認は desc を出す", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, "NG  前提（r）", planNGLine(planItem{check: fixedCheck("前提", verdict{})}, verdict{reason: "r"}))
	})
}

func Test_runPlanChecks(t *testing.T) {
	t.Parallel()

	ok, ng := sim(allowed, "plan", "arn:x", "a"), sim(allowed, "apply", "arn:y", "b", "c")
	item := func(r simRow, v verdict) planItem {
		return planItem{check: fixedCheck(r.desc(), v), row: &r}
	}

	t.Run("区分ごとに ok と NG の件数を出し、NG の行を続け、最後に結果の行を出す", func(t *testing.T) {
		t.Parallel()

		var out bytes.Buffer

		err := runPlanChecks(nil, &out, []planGroup{
			{heading: "# a", items: []planItem{item(ok, verdict{ok: true}), item(ng, verdict{reason: "r"})}},
			{heading: "# b", items: []planItem{item(ok, verdict{ok: true})}},
			{heading: "# c", items: []planItem{{check: fixedCheck("前提", verdict{})}}},
		})

		require.ErrorIs(t, err, errMismatch)
		assert.Equal(t, "# a: ok 1 件、NG 1 件\nNG  apply: b c が allowed（r）\n# b: ok 1 件、NG 0 件\n# c: ok 0 件、NG 1 件\nNG  前提\n# 結果: 4 件のうち NG 2 件\n", out.String())
	})

	t.Run("すべて ok ならエラーを返さない", func(t *testing.T) {
		t.Parallel()

		var out bytes.Buffer

		require.NoError(t, runPlanChecks(nil, &out, []planGroup{{heading: "# a", items: []planItem{item(ok, verdict{ok: true})}}}))
		assert.Equal(t, "# a: ok 1 件、NG 0 件\n# 結果: 1 件のうち NG 0 件\n", out.String())
	})

	for name, groups := range map[string][]planGroup{
		"区分が無い":       nil,
		"区分に確認が1件も無い": {{heading: "# a"}},
	} {
		t.Run(name+"なら errNoChecks で、結果の行を出さない", func(t *testing.T) {
			t.Parallel()

			var out bytes.Buffer

			require.ErrorIs(t, runPlanChecks(nil, &out, groups), errNoChecks)
			assert.NotContains(t, out.String(), "# 結果")
		})
	}

	t.Run("aws を起動できなくなれば、結果の行を出さずにそのエラーを返す", func(t *testing.T) {
		t.Parallel()

		var out bytes.Buffer

		q := newQuery(func(...string) awsResult { return awsResult{err: os.ErrNotExist} }, testRegion)

		err := runPlanChecks(q, &out, []planGroup{{heading: "# a", items: []planItem{{check: simCheck(ok, testNames("")), row: &ok}}}})

		require.ErrorIs(t, err, errAWSStart)
		assert.Empty(t, out.String())
	})

	t.Run("最初の評価の前に行の calls を起動し終え、応答が逆の順に返っても、評価と出力は行の順のまま", func(t *testing.T) {
		t.Parallel()

		// fakeAWS.fn は handler を直列に走らせるので、待ちはその外に置く。
		var calls atomic.Int32
		inner := &fakeAWS{t: t, handler: func(args []string) (awsResult, bool) {
			return simResult(simActions(args), allowed), true
		}}
		delay := map[string]time.Duration{"s3:A": 60 * time.Millisecond, "s3:B": 30 * time.Millisecond}
		aws := func(args ...string) awsResult {
			calls.Add(1)
			time.Sleep(delay[args[len(args)-5]])
			return inner.fn(args...)
		}
		q := newQuery(aws, testRegion)
		n := testNames("")
		rows := []simRow{sim(implicitDeny, "plan", "arn:1", "s3:A"), sim(allowed, "plan", "arn:2", "s3:B"), sim(implicitDeny, "plan", "arn:3", "s3:C")}
		seen := int32(-1)
		var items []planItem
		for i := range rows {
			c := simCheck(rows[i], n)
			eval := c.eval
			c.eval = func(q *query) (verdict, error) {
				if seen < 0 {
					seen = calls.Load()
				}
				return eval(q)
			}
			items = append(items, planItem{check: c, row: &rows[i]})
		}

		var out bytes.Buffer
		err := runPlanChecks(q, &out, []planGroup{{heading: "# a", items: items}})

		require.ErrorIs(t, err, errMismatch)
		assert.Equal(t, int32(3), seen, "最初の評価の時点で、3行をどれも起動し終えている")
		assert.Equal(t, int32(3), calls.Load(), "行ごとに1回だけ起動する")
		assert.Equal(t, "# a: ok 1 件、NG 2 件\nNG  plan: s3:A が implicitDeny（違う判定: s3:A=allowed）\nNG  plan: s3:C が implicitDeny（違う判定: s3:C=allowed）\n# 結果: 3 件のうち NG 2 件\n", out.String())
	})

	t.Run("先に起動した行が起動か後片付けに失敗すれば、起動し直さずにその失敗で止まり、結果の行を出さない", func(t *testing.T) {
		t.Parallel()

		f := &fakeAWS{t: t, handler: func([]string) (awsResult, bool) {
			return awsResult{err: errors.New("文書の一時ディレクトリを消せません")}, true
		}}
		q := newQuery(f.fn, testRegion)
		r := sim(allowed, "plan", "arn:1", "s3:A")

		var out bytes.Buffer
		err := runPlanChecks(q, &out, []planGroup{{heading: "# a", items: []planItem{{check: simCheck(r, testNames("")), row: &r}}}})

		require.ErrorIs(t, err, errAWSStart)
		assert.Len(t, f.calls, 1)
		assert.NotContains(t, out.String(), "# 結果")
	})
}

func Test_canaryRow(t *testing.T) {
	t.Parallel()

	for region, other := range map[string]string{"ap-northeast-1": "us-west-2", "us-west-2": "eu-west-1"} {
		t.Run(region+" なら、type の TargetRegion を "+region+" だけの一覧で与えて allowed を期待する行", func(t *testing.T) {
			t.Parallel()

			n := newNames(verifyOptions{project: testProject, region: region}, testAccount)

			got, ok := canaryRow(n, stackInstanceRows(n, otherRegion(n)))

			require.True(t, ok)
			assert.Equal(t, simCtx(allowed, "apply-identity", "arn:aws:cloudformation:"+region+"::type/resource/AWS-IAM-Role",
				[]string{"ContextKeyName=cloudformation:TargetRegion,ContextKeyValues=" + region + ",ContextKeyType=stringList"},
				"cloudformation:CreateStackInstances", "cloudformation:UpdateStackInstances"), got)
			assert.NotContains(t, got.context[0], other)
		})
	}
}

func Test_canaryDocument(t *testing.T) {
	t.Parallel()

	t.Run("行の action を行の resource に、TargetRegion を StringEquals で region に限って許す", func(t *testing.T) {
		t.Parallel()

		r := sim(allowed, "apply-identity", "arn:aws:cloudformation:*::type/resource/AWS-IAM-Role", "cloudformation:CreateStackInstances", "cloudformation:UpdateStackInstances")

		assert.JSONEq(t, `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":["cloudformation:CreateStackInstances","cloudformation:UpdateStackInstances"],`+
			`"Resource":"arn:aws:cloudformation:*::type/resource/AWS-IAM-Role","Condition":{"StringEquals":{"cloudformation:TargetRegion":"ap-northeast-1"}}}]}`,
			canaryDocument(r, "ap-northeast-1"))
	})
}

func Test_runCanary(t *testing.T) {
	t.Parallel()

	n := testNames("")
	rows := stackInstanceRows(n, otherRegion(n))
	row, ok := canaryRow(n, rows)
	require.True(t, ok)

	row.docs = []string{canaryDocument(row, testRegion)}
	key := jsonKey(row.args(n)...)

	missing := `{"EvaluationResults":[{"EvalActionName":"cloudformation:CreateStackInstances","EvalDecision":"implicitDeny","MissingContextValues":["cloudformation:TargetRegion"]},` +
		`{"EvalActionName":"cloudformation:UpdateStackInstances","EvalDecision":"implicitDeny"}]}`

	for name, tc := range map[string]struct {
		r    awsResult
		want error
	}{
		"落ちるべき文書の action がすべて implicitDeny なら本走査へ進む":   {simResult(row.actions, implicitDeny), nil},
		"落ちるべき文書が allowed なら errCanary":                {simResult(row.actions, allowed), errCanary},
		"explicitDeny でも implicitDeny でなければ errCanary": {simResult(row.actions, explicitDeny), errCanary},
		"AccessDenied で評価が返らなければ errCanary":            {failed("An error occurred (AccessDenied) when calling the SimulateCustomPolicy operation: User: arn:aws:sts::" + testAccount + ":assumed-role/r/s"), errCanary},
		"応答を読めなければ errCanary":                          {okResult("x"), errCanary},
		"結果の配列が無ければ errCanary":                         {okResult(`{}`), errCanary},
		"足りない context があれば errCanary":                  {okResult(missing), errCanary},
		"返った action の数が要求と違えば errCanary":               {simResult(row.actions[:1], implicitDeny), errCanary},
		"返った action が要求より多ければ errCanary":               {simResult(append(slices.Clone(row.actions), "cloudformation:DeleteStackInstances"), implicitDeny), errCanary},
		"同じ数で名前が違えば errCanary":                         {simResult([]string{"cloudformation:CreateStackInstances", "cloudformation:DeleteStackInstances"}, implicitDeny), errCanary},
		"返った action が0件なら errCanary":                   {okResult(`{"EvaluationResults":[]}`), errCanary},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := verifyFake(t, map[string]awsResult{key: tc.r}, nil)

			q := newQuery(f.fn, testRegion)
			q.terse = true

			err := runCanary(q, n, rows)

			if tc.want == nil {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, tc.want)
				assert.Equal(t, 2, exitCode(err))
				assert.NotContains(t, err.Error(), "arn:")
			}

			assert.Equal(t, []string{key}, f.calls, "simulate-custom-policy を1回だけ、落ちるべき文書で呼ぶ")
			assert.Contains(t, key, "iam simulate-custom-policy --policy-input-list ")
		})
	}

	t.Run("aws を起動できなければ errAWSStart", func(t *testing.T) {
		t.Parallel()

		err := runCanary(newQuery(func(...string) awsResult { return awsResult{err: os.ErrNotExist} }, testRegion), n, rows)

		require.ErrorIs(t, err, errAWSStart)
	})

	t.Run("表に落ちるべき文書の行が無ければ、aws を呼ばずに errCanary", func(t *testing.T) {
		t.Parallel()

		without := slices.DeleteFunc(slices.Clone(rows), func(r simRow) bool {
			c, ok := canaryRow(n, []simRow{r})

			return ok && slices.Equal(c.context, r.context)
		})
		require.Len(t, without, len(rows)-1)

		f := verifyFake(t, nil, nil)

		err := runCanary(newQuery(f.fn, testRegion), n, without)

		require.ErrorIs(t, err, errCanary)
		assert.Equal(t, 2, exitCode(err))
		assert.Empty(t, f.calls)
	})
}

// planSimHandler は、simulate-custom-policy に、落ちるべき文書なら implicitDeny を、changes の plan の表の行なら want
// （override が空でない判定を返せばその判定）を返す。同じ引数の行が2つあれば落とす。
func planSimHandler(t *testing.T, n names, changes []map[string]any, override func(simRow) string) func(args []string) (awsResult, bool) {
	t.Helper()

	return planSimHandlerOf(t, n, planDocuments(mustChanges(t, changes), n, structureDecl{}), override)
}

// planSimHandlerOf は、policies の文書で評価する行に期待どおりの判定を返す simulate。
// overriddenWant は、行 row に override（nil なら無し）が返す判定。空なら row の want。
func overriddenWant(row simRow, override func(simRow) string) string {
	if override == nil {
		return row.want
	}

	if d := override(row); d != "" {
		return d
	}

	return row.want
}

func planSimHandlerOf(t *testing.T, n names, policies map[string]rolePolicies, override func(simRow) string) func(args []string) (awsResult, bool) {
	t.Helper()

	canary, ok := canaryRow(n, stackInstanceRows(n, otherRegion(n)))
	require.True(t, ok)

	canary.docs = []string{canaryDocument(canary, n.region)}
	wants := map[string]string{strings.Join(canary.args(n), " "): implicitDeny}

	for _, g := range planPermissionGroups(n, policies, true, testKeyARN, "", testInstance, testOrg) {
		for _, it := range g.items {
			if it.row == nil {
				continue
			}

			key := strings.Join(it.row.args(n), " ")
			_, dup := wants[key]
			require.False(t, dup, "同じ引数の行が2つある: %s", it.row.desc())

			wants[key] = overriddenWant(*it.row, override)
		}
	}

	return func(args []string) (awsResult, bool) {
		want, ok := wants[strings.Join(args[:len(args)-4], " ")]
		if !ok || args[1] != "simulate-custom-policy" {
			return awsResult{}, false
		}

		return simResult(simActions(args), want), true
	}
}

func Test_checkPlanPermissions(t *testing.T) {
	t.Parallel()

	n := testNames("")
	opts := planPermOpts
	keyKey := describeKeyKey
	setup := planPermSetup
	lines := outLines

	t.Run("組織の ARN を読めなければ、それを Resource にする行を simulate せずに NG にして落ちる", func(t *testing.T) {
		t.Parallel()

		f, d := setup(t, identityPlanChanges(), nil)
		f.responses[jsonKey("organizations", "list-parents", "--child-id", "111111111111")] = okResult(`{"Parents":[]}`)

		var out bytes.Buffer

		require.ErrorIs(t, checkPlanPermissions(opts, &out, d), errMismatch)
		assert.Contains(t, out.String(), "組織の ARN を読めない: アカウント "+testProject+"-security の親の応答を読めない")
		assert.Contains(t, out.String(), "件のうち NG 8 件\n")

		assertNoUnreadOrgCalls(t, f.calls)
	})

	t.Run("すべて期待どおりなら、区分ごとの件数と結果の行だけを出し、resource の ARN と context の値を出さない", func(t *testing.T) {
		t.Parallel()

		f, d := setup(t, identityPlanChanges(), nil)

		var out bytes.Buffer

		require.NoError(t, checkPlanPermissions(opts, &out, d))

		got := lines(out)
		assert.Equal(t, "# plan-permissions（profile: tabp-admin、region: "+testRegion+"）", got[0])
		assert.Equal(t, "# 評価器の確認: 落ちるべき文書が NG になった", got[1])
		assert.Equal(t, "# 結果: "+strconv.Itoa(planPermTotal)+" 件のうち NG 0 件", got[len(got)-1])
		assert.Len(t, got, 3+len(permissionSections(n, testKeyARN, "", unreadInstance, testOrg)))

		for _, l := range got[2 : len(got)-1] {
			assert.Regexp(t, `^# .+: ok [0-9]+ 件、NG 0 件$`, l)
		}

		assert.NotContains(t, out.String(), "arn:")
		assert.NotContains(t, out.String(), "ContextKey")
		assert.NotContains(t, out.String(), testAccount)

		assertNoCallContains(t, f.calls, "simulate-principal-policy")
		assert.Equal(t, planPermTotal+1, countSimulations(f.calls), "落ちるべき文書の1回と、表の行の数")
	})

	t.Run("表の行の判定が違えば、role・action・期待・理由だけの NG の行を出して errMismatch", func(t *testing.T) {
		t.Parallel()

		_, d := setup(t, identityPlanChanges(), denyRowsWithActions("iam:SimulateCustomPolicy"))

		var out bytes.Buffer

		require.ErrorIs(t, checkPlanPermissions(opts, &out, d), errMismatch)
		assert.Contains(t, lines(out), "# S3 と IAM: ok "+strconv.Itoa(len(permS3Descs)-1)+" 件、NG 1 件")
		assert.Contains(t, lines(out), "NG  plan: iam:SimulateCustomPolicy が allowed（違う判定: iam:SimulateCustomPolicy=implicitDeny）")
		assert.Equal(t, "# 結果: "+strconv.Itoa(planPermTotal)+" 件のうち NG 1 件", lines(out)[len(lines(out))-1])
	})

	governance4Changes := governance4PlanChanges
	createKeyByDoc := createKeyByDocument
	keyPropertySummary := "# 鍵の性質の条件で限った作成と設定（deployment-identity/ADR-0201 決定3・4）: ok "
	governance4Total := planPermTotal - keyPropertyRows + keyPropertyGated + 1

	t.Run("governance-4 が plan で付き、その文書が対称暗号の鍵の作成を許せば、作成を限る2行と注記が ok", func(t *testing.T) {
		t.Parallel()

		_, d := setup(t, governance4Changes(true), createKeyByDoc)

		var out bytes.Buffer

		require.NoError(t, checkPlanPermissions(opts, &out, d))
		assert.Contains(t, lines(out), keyPropertySummary+strconv.Itoa(keyPropertyGated+1)+" 件、NG 0 件")
		assert.Equal(t, "# 結果: "+strconv.Itoa(governance4Total)+" 件のうち NG 0 件", lines(out)[len(lines(out))-1])
	})

	t.Run("governance-4 が plan で付いても、apply-identity の文書が対称暗号の鍵の作成を許さなければ、その行を NG にして errMismatch", func(t *testing.T) {
		t.Parallel()

		_, d := setup(t, governance4Changes(false), createKeyByDoc)

		var out bytes.Buffer

		require.ErrorIs(t, checkPlanPermissions(opts, &out, d), errMismatch)
		// 非対称の署名の鍵の行と注記は ok のまま。
		assert.Contains(t, lines(out), keyPropertySummary+strconv.Itoa(keyPropertyGated)+" 件、NG 1 件")
		assert.Contains(t, lines(out), "NG  apply-identity: kms:CreateKey が allowed（違う判定: kms:CreateKey=implicitDeny）")
		assert.Equal(t, "# 結果: "+strconv.Itoa(governance4Total)+" 件のうち NG 1 件", lines(out)[len(lines(out))-1])
	})

	t.Run("simulate の失敗の理由は許可の文法に当たる欄だけで、stderr の ARN を出さない", func(t *testing.T) {
		t.Parallel()

		f, d := setup(t, identityPlanChanges(), nil)
		deniedSimulate(f)

		var out bytes.Buffer

		require.ErrorIs(t, checkPlanPermissions(opts, &out, d), errMismatch)
		assert.Contains(t, lines(out), "NG  plan: iam:SimulateCustomPolicy が allowed（呼び出しが失敗: kind=cli; operation=SimulateCustomPolicy; code=AccessDenied; action=iam:SimulateCustomPolicy）")
		assert.NotContains(t, out.String(), "arn:")
		assert.NotContains(t, out.String(), "assumed-role")
	})

	t.Run("state の鍵を読めない理由も、許可の文法に当たる欄だけを出す", func(t *testing.T) {
		t.Parallel()

		f, d := setup(t, identityPlanChanges(), nil)
		f.responses[keyKey] = failed("An error occurred (NotFoundException) when calling the DescribeKey operation: Alias arn:aws:kms:" + testRegion + ":" + testAccount + ":alias/x is not found.")

		var out bytes.Buffer

		require.ErrorIs(t, checkPlanPermissions(opts, &out, d), errMismatch)
		assert.Contains(t, lines(out), "NG  state の鍵の ARN（alias/tabp-admin-tfstate）を読めない（呼び出しが失敗: kind=cli; operation=DescribeKey; code=NotFoundException）")
		assert.Contains(t, lines(out), "NG  apply-identity: kms:DescribeKey kms:GetKeyPolicy kms:GetKeyRotationStatus kms:ListResourceTags kms:EnableKeyRotation kms:PutKeyPolicy が allowed（state の鍵の ARN を読めない）")
		assert.Equal(t, "# 結果: "+strconv.Itoa(planPermTotal+1)+" 件のうち NG 9 件", lines(out)[len(lines(out))-1])
		assert.NotContains(t, out.String(), "arn:")
	})

	t.Run("統制の policy が plan で付いていなければ、注記で通さずに NG（apply の後に確かめる host の verify と違う）", func(t *testing.T) {
		t.Parallel()

		changes := withChange(identityPlanChanges(), `aws_iam_role_policy_attachments_exclusive.this["apply_identity"]`,
			setAfter(`{"role_name":"tabp-admin-ci-apply-identity","policy_arns":["arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-manage"]}`, `{}`))
		_, d := setup(t, changes, nil)

		var out bytes.Buffer

		err := checkPlanPermissions(opts, &out, d)

		require.ErrorIs(t, err, errMismatch)
		assert.Contains(t, lines(out), "NG  この区分の前提の managed policy が plan で付いていない（条件つきの "+strconv.Itoa(governanceGated)+" 行を確かめない）")
		assert.Contains(t, lines(out), "NG  この区分の前提の managed policy が plan で付いていない（条件つきの "+strconv.Itoa(delegatedGated)+" 行を確かめない）")
		assert.NotContains(t, out.String(), "確かめていない区分")
		// Identity Center の区分は、付けない構成の ok を1件置く。
		assert.Equal(t, "# 結果: "+strconv.Itoa(planPermTotal-governanceGated-delegatedGated-identityCenterGated+3)+" 件のうち NG 2 件", lines(out)[len(lines(out))-1])
	})

}

func Test_checkPlanPermissions_identityCenter(t *testing.T) {
	t.Parallel()

	opts := planPermOpts
	setup := planPermSetup
	lines := outLines

	for name, r := range map[string]awsResult{
		"インスタンスが 0 個": okResult(`{"Instances":[]}`),
		"読み取りが拒まれる":   failed("denied"),
	} {
		t.Run("Identity Center の policy が付いたまま "+name+" なら、インスタンスを読めない NG と、インスタンスに当たる行の NG を数える", func(t *testing.T) {
			t.Parallel()

			f, d := setup(t, identityPlanChanges(), nil)
			f.responses[listInstancesKey] = r

			var out bytes.Buffer

			require.ErrorIs(t, checkPlanPermissions(opts, &out, d), errMismatch)
			assert.True(t, slices.ContainsFunc(lines(out), func(l string) bool {
				return strings.HasPrefix(l, "NG  IAM Identity Center のインスタンスの ARN を読めない（")
			}))
			assert.Equal(t, "# 結果: "+strconv.Itoa(planPermTotal+1)+" 件のうち NG 23 件", lines(out)[len(lines(out))-1])
			assert.Contains(t, f.calls, listInstancesKey)
		})
	}

	t.Run("plan の後の apply-identity に Identity Center の読み取りの policy が付いていれば、NG を1件置き、インスタンスを読まない", func(t *testing.T) {
		t.Parallel()

		f, d := setup(t, withApplyIdentityPolicies(identityPlanChanges(), []string{"tabp-admin-ci-apply-identity-governance", "tabp-admin-ci-apply-identity-governance-2",
			"tabp-admin-ci-apply-identity-manage", "tabp-admin-ci-apply-identity-members", "tabp-admin-ci-apply-identity-governance-3", "tabp-admin-ci-governance-read-2"}), nil)

		var out bytes.Buffer

		require.ErrorIs(t, checkPlanPermissions(opts, &out, d), errMismatch)
		assert.Contains(t, lines(out), "NG  apply-identity に、plan の role にだけ付く IAM Identity Center の読み取りの policy が付いている（tabp-admin-ci-apply-identity-governance、tabp-admin-ci-apply-identity-governance-2、tabp-admin-ci-apply-identity-governance-3、tabp-admin-ci-apply-identity-manage、tabp-admin-ci-apply-identity-members、tabp-admin-ci-governance-read-2）")
		assert.Equal(t, "# 結果: "+strconv.Itoa(planPermTotal-identityCenterGated+1)+" 件のうち NG 1 件", lines(out)[len(lines(out))-1])
		assert.NotContains(t, f.calls, listInstancesKey)
	})

	t.Run("Identity Center の resource が plan に在るのに policy がどちらも付いていなければ、NG を1件置き、インスタンスを読まない", func(t *testing.T) {
		t.Parallel()

		changes := append(withoutIdentityCenterPolicies(identityPlanChanges(), "tabp-admin-ci-apply-identity-governance-3"),
			identityCenterChange(`module.organization_baseline.module.access[0].aws_ssoadmin_permission_set.this["read_only"]`, typePermissionSet))
		f, d := setup(t, changes, nil)

		var out bytes.Buffer

		require.ErrorIs(t, checkPlanPermissions(opts, &out, d), errMismatch)
		assert.Contains(t, lines(out), "NG  apply-identity: plan の後に IAM Identity Center の permission set か割当が在るのに、IAM Identity Center の書き込みと読み取りの policy が付いていない")
		assert.Equal(t, "# 結果: "+strconv.Itoa(planPermTotal-identityCenterGated+1)+" 件のうち NG 1 件", lines(out)[len(lines(out))-1])
		assert.NotContains(t, f.calls, listInstancesKey)
	})

	t.Run("Identity Center の resource も policy も plan に無ければ、付けない構成の ok を1件置き、インスタンスを読まない", func(t *testing.T) {
		t.Parallel()

		f, d := setup(t, withoutIdentityCenterPolicies(identityPlanChanges(), "tabp-admin-ci-apply-identity-governance-3"), nil)

		var out bytes.Buffer

		require.NoError(t, checkPlanPermissions(opts, &out, d))
		assert.Equal(t, "# 結果: "+strconv.Itoa(planPermTotal-identityCenterGated+1)+" 件のうち NG 0 件", lines(out)[len(lines(out))-1])
		assert.NotContains(t, f.calls, listInstancesKey)
	})

	t.Run("apply-identity の managed policy を plan で決められなければ、インスタンスを読まない", func(t *testing.T) {
		t.Parallel()

		changes := withChange(identityPlanChanges(), `aws_iam_role_policy_attachments_exclusive.this["apply_identity"]`,
			setAfter(`{"role_name":"tabp-admin-ci-apply-identity"}`, `{"policy_arns":true}`))
		f, d := setup(t, changes, nil)

		var out bytes.Buffer

		require.ErrorIs(t, checkPlanPermissions(opts, &out, d), errMismatch)
		assert.True(t, slices.ContainsFunc(lines(out), func(l string) bool {
			return strings.HasPrefix(l, "NG  apply-identity: plan で managed policy を決められないので、IAM Identity Center の policy が付いているかを決められない（")
		}))
		assert.NotContains(t, f.calls, listInstancesKey)
	})

}

func Test_checkPlanPermissions_canary(t *testing.T) {
	t.Parallel()

	opts := planPermOpts
	baseResponses := planPermBase

	t.Run("落ちるべき文書が NG にならなければ、本走査をせずに errCanary", func(t *testing.T) {
		t.Parallel()

		f := &fakeAWS{t: t, responses: baseResponses(), handler: func(args []string) (awsResult, bool) {
			return simResult(simActions(args), allowed), args[1] == "simulate-custom-policy"
		}}

		var out bytes.Buffer

		err := checkPlanPermissions(opts, &out, verifyDeps(f, planFiles(planOf(identityPlanChanges()))))

		require.ErrorIs(t, err, errCanary)
		assert.Equal(t, 2, exitCode(err))
		assert.NotContains(t, out.String(), "# 結果")

		assert.Equal(t, 1, countSimulations(f.calls))
	})

	for name, canary := range map[string]awsResult{
		"AccessDenied":   failed("An error occurred (AccessDenied) when calling the SimulateCustomPolicy operation: User: arn:aws:sts::" + testAccount + ":assumed-role/r/s"),
		"読めない応答":         okResult("x"),
		"action の数の食い違い": simResult([]string{"cloudformation:CreateStackInstances"}, implicitDeny),
	} {
		t.Run("落ちるべき文書の評価が "+name+" なら、本走査をせずに errCanary で、ARN を出さない", func(t *testing.T) {
			t.Parallel()

			f := &fakeAWS{t: t, responses: baseResponses(), handler: func(args []string) (awsResult, bool) {
				return canary, args[1] == "simulate-custom-policy"
			}}

			var out bytes.Buffer

			err := checkPlanPermissions(opts, &out, verifyDeps(f, planFiles(planOf(identityPlanChanges()))))

			require.ErrorIs(t, err, errCanary)
			assert.Equal(t, 2, exitCode(err))
			assert.NotContains(t, err.Error(), "arn:")
			assert.NotContains(t, out.String(), "# 結果")

			assert.Equal(t, 1, countSimulations(f.calls), "落ちるべき文書の1回だけ")
		})
	}

}

func Test_checkPlanPermissions_inputs(t *testing.T) {
	t.Parallel()

	n := testNames("")
	opts := planPermOpts
	keyKey := describeKeyKey
	setup := planPermSetup
	lines := outLines

	for name, tc := range map[string]struct {
		files map[string]string
		want  error
	}{
		"plan のファイルを読めない":     {nil, errPlanPermInput},
		"plan が JSON でない":     {planFiles("x"), errPlanPermJSON},
		"resource_changes が空": {planFiles(`{"resource_changes":[]}`), errPlanPermEmpty},
		"宣言を読めない":             {map[string]string{planPath: planOf(identityPlanChanges())}, errPlanPermDecl},
		"宣言の形が違う":             {map[string]string{planPath: planOf(identityPlanChanges()), declPath: `{"policy_plan":{}}`}, errPlanPermDecl},
	} {
		t.Run(name+"なら、aws を呼ばずに評価できない", func(t *testing.T) {
			t.Parallel()

			f := verifyFake(t, nil, nil)

			err := checkPlanPermissions(opts, &bytes.Buffer{}, verifyDeps(f, tc.files))

			require.ErrorIs(t, err, tc.want)
			assert.Equal(t, 2, exitCode(err))
			assert.Empty(t, f.calls)
		})
	}

	t.Run("CI の role の文書が plan に1つも無ければ、simulate を呼ばずに評価できない", func(t *testing.T) {
		t.Parallel()

		f := verifyFake(t, map[string]awsResult{stsAccountKey: okResult(testAccount)}, nil)
		plan := planOf([]map[string]any{planRC("aws_s3_bucket.this", "aws_s3_bucket", `["no-op"]`, `{"bucket":"b"}`, `{}`)})

		var out bytes.Buffer

		err := checkPlanPermissions(opts, &out, verifyDeps(f, planFiles(plan)))

		require.ErrorIs(t, err, errPlanPermNoDocs)
		assert.Equal(t, 2, exitCode(err))
		assert.Equal(t, []string{stsAccountKey}, f.calls)
		assert.Contains(t, err.Error(), "plan: plan に tabp-admin-ci-plan の aws_iam_role_policies_exclusive が 0 個")
	})

	t.Run("AWS_PROFILE が無ければ、plan も aws も読まずに終える", func(t *testing.T) {
		t.Parallel()

		f := verifyFake(t, nil, nil)
		d := verifyDeps(f, nil)
		d.getenv = func(string) string { return "" }

		require.ErrorIs(t, checkPlanPermissions(opts, &bytes.Buffer{}, d), errNoProfile)
		assert.Empty(t, f.calls)
	})

	t.Run("アカウント ID を取れなければ errNoAccount で、理由に stderr の ARN を出さない", func(t *testing.T) {
		t.Parallel()

		f := verifyFake(t, map[string]awsResult{stsAccountKey: failed("An error occurred (ExpiredToken) when calling the GetCallerIdentity operation: arn:aws:sts::" + testAccount + ":x")}, nil)

		err := checkPlanPermissions(opts, &bytes.Buffer{}, verifyDeps(f, planFiles(planOf(identityPlanChanges()))))

		require.ErrorIs(t, err, errNoAccount)
		assert.Contains(t, err.Error(), "ExpiredToken")
		assert.NotContains(t, err.Error(), "arn:")
	})

	t.Run("アカウント ID が12桁でなければ errNoAccount", func(t *testing.T) {
		t.Parallel()

		f := verifyFake(t, map[string]awsResult{stsAccountKey: okResult("None")}, nil)

		err := checkPlanPermissions(opts, &bytes.Buffer{}, verifyDeps(f, planFiles(planOf(identityPlanChanges()))))

		require.ErrorIs(t, err, errNoAccount)
	})

	for _, failing := range []string{"get-caller-identity", "describe-key", "simulate-custom-policy"} {
		t.Run(failing+" で aws を起動できなければ errAWSStart", func(t *testing.T) {
			t.Parallel()

			f, d := setup(t, identityPlanChanges(), nil)
			d.aws = startFailingOn(f.fn, failing)

			require.ErrorIs(t, checkPlanPermissions(opts, &bytes.Buffer{}, d), errAWSStart)
		})
	}

	t.Run("読むだけの操作（get-・list-・describe-・simulate-）しか呼ばない", func(t *testing.T) {
		t.Parallel()

		f, d := setup(t, identityPlanChanges(), nil)

		require.NoError(t, checkPlanPermissions(opts, &bytes.Buffer{}, d))
		assert.Empty(t, writeOps(f.calls))
		require.GreaterOrEqual(t, len(f.calls), 2)
		assert.Equal(t, []string{stsAccountKey, keyKey}, f.calls[:2])
	})

	t.Run("落ちるべき文書と、表の代表の行（context あり・なし）を、組み立てた引数のとおりに呼ぶ", func(t *testing.T) {
		t.Parallel()

		f, d := setup(t, identityPlanChanges(), nil)

		require.NoError(t, checkPlanPermissions(opts, &bytes.Buffer{}, d))

		canary := `iam simulate-custom-policy --policy-input-list ["{\"Statement\":[{\"Action\":[\"cloudformation:CreateStackInstances\",\"cloudformation:UpdateStackInstances\"],` +
			`\"Condition\":{\"StringEquals\":{\"cloudformation:TargetRegion\":\"ap-northeast-1\"}},\"Effect\":\"Allow\",\"Resource\":\"arn:aws:cloudformation:ap-northeast-1::type/resource/AWS-IAM-Role\"}],` +
			`\"Version\":\"2012-10-17\"}"] --resource-arns arn:aws:cloudformation:ap-northeast-1::type/resource/AWS-IAM-Role ` +
			`--context-entries ContextKeyName=cloudformation:TargetRegion,ContextKeyValues=ap-northeast-1,ContextKeyType=stringList ` +
			`--action-names cloudformation:CreateStackInstances cloudformation:UpdateStackInstances --output json --region ap-northeast-1`
		withContext := `iam simulate-custom-policy --policy-input-list ["{\"Version\":\"2012-10-17\",\"Statement\":[{\"Sid\":\"unlockidentity\",\"Effect\":\"Allow\",\"Action\":\"s3:GetObject\",\"Resource\":\"*\"}]}"] ` +
			`--resource-arns arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an ` +
			`--context-entries ContextKeyName=s3:prefix,ContextKeyValues=identity/terraform.tfstate.tflock,ContextKeyType=string ` +
			`--action-names s3:ListBucket --output json --region ap-northeast-1`
		withoutContext := `iam simulate-custom-policy --policy-input-list ["{\"Version\":\"2012-10-17\",\"Statement\":[{\"Sid\":\"unlock\",\"Effect\":\"Allow\",\"Action\":\"s3:GetObject\",\"Resource\":\"*\"}]}"] ` +
			`--resource-arns arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an/workload/terraform.tfstate.tflock ` +
			`--action-names s3:GetObject s3:DeleteObject --output json --region ap-northeast-1`

		require.GreaterOrEqual(t, len(f.calls), 3)
		assert.Equal(t, canary, f.calls[2], "落ちるべき文書は本走査より先")
		assert.Contains(t, f.calls, withContext)
		assert.Contains(t, f.calls, withoutContext)
	})

	t.Run("context を持つ行と resource が ARN の行が NG でも、出力に ARN・context・アカウント ID を出さない", func(t *testing.T) {
		t.Parallel()

		identityKey := "arn:aws:s3:::" + testBucket + "/identity/terraform.tfstate"
		_, d := setup(t, identityPlanChanges(), func(r simRow) string {
			switch {
			case r.role == n.unlockIdentity && r.want == allowed && len(r.context) > 0:
				return implicitDeny
			case r.role == n.applyIdentity && r.resource == identityKey && slices.Equal(r.actions, []string{"s3:PutObject"}):
				return implicitDeny
			}

			return ""
		})

		var out bytes.Buffer

		require.ErrorIs(t, checkPlanPermissions(opts, &out, d), errMismatch)
		assert.Contains(t, lines(out), "NG  unlock-identity: s3:ListBucket が allowed（違う判定: s3:ListBucket=implicitDeny）")
		assert.Contains(t, lines(out), "NG  apply-identity: s3:PutObject が allowed（違う判定: s3:PutObject=implicitDeny）")
		assert.Equal(t, "# 結果: "+strconv.Itoa(planPermTotal)+" 件のうち NG 2 件", lines(out)[len(lines(out))-1])

		assertNotContainsAny(t, out.String(), "arn:", "ContextKey", "s3:prefix", "terraform.tfstate", testAccount, testBucket)
	})

}

func Test_checkPlanPermissions_context(t *testing.T) {
	t.Parallel()

	opts := planPermOpts
	setup := planPermSetup
	lines := outLines

	t.Run("simulate-custom-policy が文書のすべての条件キーを足りないと返しても、行に関わらないキーは数えない", func(t *testing.T) {
		t.Parallel()

		f, d := setup(t, identityPlanChanges(), nil)
		f.handler = withMissingAll(t, f.handler, "kms:BypassPolicyLockoutSafetyCheck", "iam:PolicyARN", "aws:TagKeys")

		var out bytes.Buffer

		require.NoError(t, checkPlanPermissions(opts, &out, d))
		assert.NotContains(t, out.String(), "足りない context")
	})

	t.Run("行に関わる Deny の文の条件キーが足りなければ、context を与える行は NG", func(t *testing.T) {
		t.Parallel()

		doc := `{"Version":"2012-10-17","Statement":[{"Sid":"unlockidentity","Effect":"Allow","Action":"s3:GetObject","Resource":"*"},` +
			`{"Sid":"DenyOutside","Effect":"Deny","Action":"s3:ListBucket","Resource":"*","Condition":{"StringNotEquals":{"aws:RequestedRegion":["ap-northeast-1"]}}}]}`
		changes := withChange(identityPlanChanges(), `aws_iam_role_policy.this["unlock_identity"]`,
			setAfter(jsonOf(map[string]any{"name": "unlock_identity", "role": "tabp-admin-ci-unlock-identity", "policy": doc}), `{}`))
		f, d := setup(t, changes, nil)
		f.handler = withMissingAll(t, f.handler, "aws:RequestedRegion", "kms:KeySpec")

		var out bytes.Buffer

		require.ErrorIs(t, checkPlanPermissions(opts, &out, d), errMismatch)
		// context を与える unlock-identity の ListBucket の2行（prefix が lock と state）。
		assert.Contains(t, lines(out), "NG  unlock-identity: s3:ListBucket が allowed（評価に足りない context: aws:RequestedRegion）")
		assert.Contains(t, lines(out), "NG  unlock-identity: s3:ListBucket が implicitDeny（評価に足りない context: aws:RequestedRegion）")
		assert.Equal(t, "# 結果: "+strconv.Itoa(planPermTotal)+" 件のうち NG 2 件", lines(out)[len(lines(out))-1])
	})

	t.Run("context の行の ValidationError は、本文を出さず、ARN・ID・context の値を出さない", func(t *testing.T) {
		t.Parallel()

		f, d := setup(t, identityPlanChanges(), nil)
		f.handler = policyARNValidationError(f.handler)

		var out bytes.Buffer

		require.ErrorIs(t, checkPlanPermissions(opts, &out, d), errMismatch)
		assert.Contains(t, lines(out), "NG  apply-identity: iam:AttachRolePolicy が allowed（呼び出しが失敗: kind=cli; operation=SimulateCustomPolicy; code=ValidationError）")

		assertNotContainsAny(t, out.String(), "arn:", "ContextKey", testAccount, "tabp-admin-ci-apply-identity-governance", "AdministratorAccess", "Invalid context entry")
	})

}

func Test_checkPlanPermissions_detail(t *testing.T) {
	t.Parallel()

	opts := planPermOpts
	setup := planPermSetup
	lines := outLines

	t.Run("-detail が在れば、aws の error の文そのものを、同じ文を1度だけ、所有者だけが読める権限でそのファイルへ書く", func(t *testing.T) {
		t.Parallel()

		f, d := setup(t, identityPlanChanges(), nil)
		deniedSimulate(f)
		writes := recordWrites(&d)
		o := opts
		o.detail = "detail.txt"

		var out bytes.Buffer

		require.ErrorIs(t, checkPlanPermissions(o, &out, d), errMismatch)
		require.Len(t, *writes, 1)
		assert.Equal(t, "detail.txt", (*writes)[0].path)
		assert.Equal(t, os.FileMode(0o600), (*writes)[0].mode)
		assert.Equal(t, "An error occurred (AccessDenied) when calling the SimulateCustomPolicy operation: User: arn:aws:sts::"+testAccount+
			":assumed-role/tabp-admin-ci-plan/s is not authorized to perform: iam:SimulateCustomPolicy\n", (*writes)[0].body)
		assert.NotContains(t, out.String(), "arn:")
	})

	t.Run("-detail が無ければ、aws が失敗してもファイルを書かない", func(t *testing.T) {
		t.Parallel()

		f, d := setup(t, identityPlanChanges(), nil)
		deniedSimulate(f)
		writes := recordWrites(&d)

		require.ErrorIs(t, checkPlanPermissions(opts, &bytes.Buffer{}, d), errMismatch)
		assert.Empty(t, *writes)
	})

	t.Run("aws の失敗が無ければ、-detail が在ってもファイルを書かない", func(t *testing.T) {
		t.Parallel()

		_, d := setup(t, identityPlanChanges(), nil)
		writes := recordWrites(&d)
		o := opts
		o.detail = "detail.txt"

		require.NoError(t, checkPlanPermissions(o, &bytes.Buffer{}, d))
		assert.Empty(t, *writes)
	})

	t.Run("-detail のファイルを書けなければ errPlanPermDetail を足し、評価の結果の error と終了コードは残す", func(t *testing.T) {
		t.Parallel()

		f, d := setup(t, identityPlanChanges(), nil)
		deniedSimulate(f)
		d.writeFile = func(string, []byte, os.FileMode) error {
			return xerrors.Wrap(os.ErrPermission, "open /secret/ops@example.test/detail.txt")
		}
		o := opts
		o.detail = "detail.txt"

		var out bytes.Buffer

		err := finish(&out, false, checkPlanPermissions(o, &out, d))

		require.ErrorIs(t, err, errPlanPermDetail)
		require.ErrorIs(t, err, errMismatch)
		assert.Equal(t, 1, exitCode(err))
		assert.Contains(t, out.String(), errPlanPermDetail.Error()+"\n")

		assertNotContainsAny(t, out.String(), "/secret", "@", "arn:", testAccount)
		assertNotContainsAny(t, err.Error(), "/secret", "@", "arn:", testAccount)
	})

	t.Run("評価できない失敗に -detail の書き込みの失敗が重なれば、両方を残して終了コード 2", func(t *testing.T) {
		t.Parallel()

		f, d := setup(t, identityPlanChanges(), nil)
		f.responses[stsAccountKey] = failed("An error occurred (AccessDenied) when calling the GetCallerIdentity operation: User: arn:aws:iam::" +
			testAccount + ":user/x is not authorized\n")
		d.writeFile = func(string, []byte, os.FileMode) error {
			return xerrors.Wrap(os.ErrPermission, "open /secret/ops@example.test/detail.txt: disk quota note")
		}
		o := opts
		o.detail = "/given/ident-xyz@example.test/detail.txt"

		var out bytes.Buffer

		err := finish(&out, false, checkPlanPermissions(o, &out, d))

		require.ErrorIs(t, err, errNoAccount)
		require.ErrorIs(t, err, errPlanPermDetail)
		assert.NotErrorIs(t, err, errMismatch)
		assert.Equal(t, 2, exitCode(err))

		assert.Equal(t, err.Error()+"\n", out.String())

		assertNotContainsAny(t, out.String(), "/secret", "@", "quota", "ident-xyz", "arn:", testAccount)
	})

	t.Run("aws の失敗の stderr が空白だけなら、-detail が在ってもファイルを書かず、判定は残す", func(t *testing.T) {
		t.Parallel()

		f, d := setup(t, identityPlanChanges(), nil)
		f.handler = failSimulateCustomPolicy(f.handler, " \n")
		writes := recordWrites(&d)
		o := opts
		o.detail = "detail.txt"

		require.ErrorIs(t, checkPlanPermissions(o, &bytes.Buffer{}, d), errMismatch)
		assert.Empty(t, *writes)
	})

	t.Run("sts の Account が12桁の数字でなければ errNoAccount で、その値を出さない", func(t *testing.T) {
		t.Parallel()

		f, d := setup(t, identityPlanChanges(), nil)
		f.responses[stsAccountKey] = okResult("arn:aws:iam::" + testAccount + ":user/x")

		var out bytes.Buffer

		err := finish(&out, false, checkPlanPermissions(opts, &out, d))

		require.ErrorIs(t, err, errNoAccount)
		assert.Equal(t, 2, exitCode(err))

		assertNotContainsAny(t, out.String(), "arn:", testAccount, "user/x")
		assertNotContainsAny(t, err.Error(), "arn:", testAccount, "user/x")
	})

	t.Run("CI の role の1つだけ文書が決まらなければ、その role の行を NG にし、ほかの行は評価して errMismatch", func(t *testing.T) {
		t.Parallel()

		changes := withChange(identityPlanChanges(), `aws_iam_role_policy.this["unlock"]`, nil)
		f, d := setup(t, changes, nil)

		var out bytes.Buffer

		err := checkPlanPermissions(opts, &out, d)

		require.ErrorIs(t, err, errMismatch)
		assert.NotErrorIs(t, err, errPlanPermNoDocs)

		reason := "inline policy の文書が 0 個で、" + oidcPrefix + `aws_iam_role_policies_exclusive.this["unlock"] の policy_names の 1 個と合わない`
		assert.Contains(t, lines(out), "NG  unlock: s3:GetObject s3:DeleteObject が allowed（"+reason+"）")
		assert.Contains(t, lines(out), "# unlock の role: ok 0 件、NG "+strconv.Itoa(len(permUnlockDescs))+" 件")
		assert.Equal(t, "# 結果: "+strconv.Itoa(planPermTotal)+" 件のうち NG "+strconv.Itoa(len(permUnlockDescs))+" 件", lines(out)[len(lines(out))-1])

		assert.Equal(t, planPermTotal-len(permUnlockDescs)+1, countSimulations(f.calls), "決まらない role の行は aws を呼ばない")
	})
}

// planPermOpts は、checkPlanPermissions のテストの既定の引数。
var planPermOpts = planPermOptions{plan: planPath, decl: declPath, project: testProject, region: testRegion}

// describeKeyKey は、state の鍵の alias の describe-key の呼び出しの鍵。
var describeKeyKey = jsonKey("kms", "describe-key", "--key-id", testAlias)

// planPermBase は、checkPlanPermissions の前提の読み取り（アカウント ID・state の鍵・Identity Center のインスタンス）の応答。
func planPermBase() map[string]awsResult {
	return map[string]awsResult{stsAccountKey: okResult(testAccount), describeKeyKey: okResult(describeKeyBody), listInstancesKey: okResult(listInstancesBody)}
}

// planPermSetup は、changes の plan の文書で評価する行に期待どおり（override が空でない判定を返せばそれ）の判定を返す aws と、
// その plan を読む依存。
func planPermSetup(t *testing.T, changes []map[string]any, override func(simRow) string) (*fakeAWS, deps) {
	t.Helper()

	f := &fakeAWS{t: t, responses: planPermBase(), handler: planSimHandler(t, testNames(""), changes, override)}

	return f, verifyDeps(f, planFiles(planOf(changes)))
}

// outLines は、出力 out の行。
func outLines(out bytes.Buffer) []string {
	return strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
}

// countSimulations は、calls のうち simulate-custom-policy の呼び出しの数。
func countSimulations(calls []string) int {
	sims := 0

	for _, c := range calls {
		if strings.HasPrefix(c, "iam simulate-custom-policy ") {
			sims++
		}
	}

	return sims
}

// denyRowsWithActions は、action の並びが actions の行に implicitDeny を返す、planSimHandler の override。
func denyRowsWithActions(actions ...string) func(simRow) string {
	return func(r simRow) string {
		if slices.Equal(r.actions, actions) {
			return implicitDeny
		}

		return ""
	}
}

// governance4PlanChanges は、governance-4 を apply-identity に付ける plan。withAllow なら governance-4 の文書が対称暗号の鍵の作成を許す文を持つ。
func governance4PlanChanges(withAllow bool) []map[string]any {
	name := "tabp-admin-ci-apply-identity-governance-4"
	arn := "arn:aws:iam::" + testAccount + ":policy/" + name

	doc := testDoc(name)
	if withAllow {
		doc = `{"Version":"2012-10-17","Statement":[{"Sid":"CreateEc2ReportKey","Effect":"Allow","Action":"kms:CreateKey","Resource":"*",` +
			`"Condition":{"StringEquals":{"kms:KeySpec":"SYMMETRIC_DEFAULT","kms:KeyUsage":"ENCRYPT_DECRYPT"}}}]}`
	}

	arns := []string{}
	for _, a := range []string{"governance", "governance-2", "manage", "members", "governance-3", "governance-4"} {
		arns = append(arns, "arn:aws:iam::"+testAccount+":policy/tabp-admin-ci-apply-identity-"+a)
	}

	changes := withChange(identityPlanChanges(), `aws_iam_role_policy_attachments_exclusive.this["apply_identity"]`,
		setAfter(jsonOf(map[string]any{"role_name": "tabp-admin-ci-apply-identity", "policy_arns": arns}), `{}`))

	return append(changes, planRC("aws_iam_policy.governance_4[0]", typeManagedPolicy, `["no-op"]`, jsonOf(map[string]any{"name": name, "path": "/", "arn": arn, "policy": doc}), `{}`))
}

// createKeyByDocument は、対称暗号の鍵の作成の行に、文書がその作成を許す文を持たなければ implicitDeny を返す simulate。
func createKeyByDocument(r simRow) string {
	if !slices.Equal(r.actions, []string{"kms:CreateKey"}) || !slices.Contains(r.context, ctxEntry("kms:KeySpec", "SYMMETRIC_DEFAULT", "string")) || r.want != allowed {
		return ""
	}

	for _, doc := range r.docs {
		if strings.Contains(doc, `"Sid":"CreateEc2ReportKey"`) {
			return ""
		}
	}

	return implicitDeny
}

// assertNotContainsAny は、s が subs のどれも含まないことを確かめる。
func assertNotContainsAny(t *testing.T, s string, subs ...string) {
	t.Helper()

	for _, v := range subs {
		assert.NotContains(t, s, v)
	}
}

// withMissingAll は、inner が返した成功の結果の、各評価の結果の MissingContextValues に keys を足す handler。
func withMissingAll(t *testing.T, inner func([]string) (awsResult, bool), keys ...string) func([]string) (awsResult, bool) {
	t.Helper()

	return func(args []string) (awsResult, bool) {
		r, ok := inner(args)
		if !ok || r.failed() {
			return r, ok
		}

		var v map[string][]map[string]any
		require.NoError(t, json.Unmarshal(r.stdout, &v))

		for _, e := range v["EvaluationResults"] {
			e["MissingContextValues"] = keys
		}

		b, err := json.Marshal(v)
		require.NoError(t, err)

		return okResult(string(b)), true
	}
}

// policyARNValidationError は、iam:PolicyARN の context を持つ呼び出しを ValidationError（stderr に context と ARN を含む）で
// 失敗させ、ほかを inner に委ねる handler。
func policyARNValidationError(inner func([]string) (awsResult, bool)) func([]string) (awsResult, bool) {
	return func(args []string) (awsResult, bool) {
		if !slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "ContextKeyName=iam:PolicyARN,") }) {
			return inner(args)
		}

		entry := args[slices.Index(args, "--context-entries")+1]

		return failed("\nAn error occurred (ValidationError) when calling the SimulateCustomPolicy operation: Invalid context entry " + entry +
			" for resource arn:aws:iam::" + testAccount + ":role/tabp-admin-ci-apply in account " + testAccount + "\n"), true
	}
}

// failSimulateCustomPolicy は、action に iam:SimulateCustomPolicy を持つ行の評価を stderr で失敗させ、ほかを inner に委ねる
// handler。
func failSimulateCustomPolicy(inner func([]string) (awsResult, bool), stderr string) func([]string) (awsResult, bool) {
	return func(args []string) (awsResult, bool) {
		if slices.Contains(args, "--action-names") && slices.Contains(args, "iam:SimulateCustomPolicy") {
			return failed(stderr), true
		}

		return inner(args)
	}
}

// deniedSimulate は、f の iam:SimulateCustomPolicy の行の評価を、stderr に ARN を含む AccessDenied で失敗させる。
func deniedSimulate(f *fakeAWS) {
	f.handler = failSimulateCustomPolicy(f.handler, "\nAn error occurred (AccessDenied) when calling the SimulateCustomPolicy operation: User: arn:aws:sts::"+testAccount+
		":assumed-role/tabp-admin-ci-plan/s is not authorized to perform: iam:SimulateCustomPolicy\n")
}

// written は、writeFile に渡った1回の書き込み。
type written struct {
	path string
	body string
	mode os.FileMode
}

// recordWrites は、d の writeFile を、書き込みを記録して成功するものに替え、その記録を返す。
func recordWrites(d *deps) *[]written {
	var got []written
	d.writeFile = func(path string, body []byte, mode os.FileMode) error {
		got = append(got, written{path, string(body), mode})

		return nil
	}

	return &got
}

func Test_relevantMissing(t *testing.T) {
	t.Parallel()

	deny := `{"Statement":[{"Effect":"Allow","Action":"s3:ListBucket","Resource":"arn:aws:s3:::b","Condition":{"StringLike":{"s3:prefix":"x/*"}}},` +
		`{"Effect":"Deny","Action":["s3:List*"],"Resource":"*","Condition":{"StringNotEquals":{"aws:RequestedRegion":["r"]}}},` +
		`{"Effect":"Allow","Action":"kms:Decrypt","Resource":"*","Condition":{"StringEquals":{"kms:KeySpec":"x"}}}]}`

	for name, tc := range map[string]struct {
		docs     []string
		action   string
		resource string
		keys     []string
		want     []string
	}{
		"関わる Deny の文のキーは残す":      {[]string{deny}, "s3:ListBucket", "arn:aws:s3:::b", []string{"aws:RequestedRegion", "kms:KeySpec"}, []string{"aws:RequestedRegion"}},
		"関わらない文のキーだけなら空":         {[]string{deny}, "s3:ListBucket", "arn:aws:s3:::b", []string{"kms:KeySpec", "ec2:Region"}, []string{}},
		"Resource が当たらない文のキーは除く": {[]string{deny}, "s3:ListBucket", "arn:aws:s3:::other", []string{"s3:prefix", "aws:RequestedRegion"}, []string{"aws:RequestedRegion"}},
		"キーは大文字小文字を区別しない":        {[]string{deny}, "S3:listbucket", "arn:aws:s3:::b", []string{"AWS:RequestedRegion"}, []string{"AWS:RequestedRegion"}},
		"複数の文書の文を合わせる":           {[]string{`{"Statement":[]}`, deny}, "kms:Decrypt", "arn:k", []string{"kms:KeySpec", "s3:prefix"}, []string{"kms:KeySpec"}},
		"Statement が object 1つで Action と Resource が文字列でも読む": {[]string{`{"Statement":{"Effect":"Deny","Action":"iam:PassRole","Resource":"arn:r","Condition":{"StringNotEquals":{"iam:PassedToService":"x"}}}}`},
			"iam:PassRole", "arn:r", []string{"iam:PassedToService", "aws:TagKeys"}, []string{"iam:PassedToService"}},
		"NotAction の文は当たるとみなす": {[]string{`{"Statement":[{"Effect":"Deny","NotAction":"s3:*","Resource":"*","Condition":{"Bool":{"aws:SecureTransport":"false"}}}]}`},
			"s3:GetObject", "arn:x", []string{"aws:SecureTransport"}, []string{"aws:SecureTransport"}},
		"文書を読めなければ keys をそのまま返す": {[]string{"x"}, "s3:A", "arn:x", []string{"a", "b"}, []string{"a", "b"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, relevantMissing(tc.docs, tc.action, tc.resource, tc.keys))
		})
	}
}

func Test_statementApplies(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		st       string
		action   string
		resource string
		want     bool
	}{
		"Action と Resource が当たる":              {`{"Action":"s3:GetObject","Resource":"arn:aws:s3:::b/*"}`, "s3:GetObject", "arn:aws:s3:::b/k", true},
		"Action が当たらない":                       {`{"Action":["s3:PutObject"],"Resource":"*"}`, "s3:GetObject", "arn:x", false},
		"Action の wildcard":                   {`{"Action":"s3:Get*","Resource":"*"}`, "s3:GetObject", "arn:x", true},
		"Action は大文字小文字を区別しない":                {`{"Action":"S3:GETOBJECT","Resource":"*"}`, "s3:GetObject", "arn:x", true},
		"Resource が当たらない":                     {`{"Action":"*","Resource":"arn:aws:s3:::b"}`, "s3:GetObject", "arn:aws:s3:::c", false},
		"NotAction を持てば当たる":                   {`{"NotAction":"s3:GetObject","Resource":"*"}`, "s3:GetObject", "arn:x", true},
		"NotResource を持てば当たる":                 {`{"Action":"s3:GetObject","NotResource":"arn:x"}`, "s3:GetObject", "arn:x", true},
		"行の resource が * ならどの Resource にも当たる": {`{"Action":"kms:ListAliases","Resource":"arn:aws:kms:r:1:key/k"}`, "kms:ListAliases", "*", true},
		"Action を読めなければ当たる":                   {`{"Resource":"*"}`, "s3:GetObject", "arn:x", true},
		"object でなければ当たる":                     {`"x"`, "s3:GetObject", "arn:x", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var st any
			require.NoError(t, json.Unmarshal([]byte(tc.st), &st))

			assert.Equal(t, tc.want, statementApplies(st, tc.action, tc.resource))
		})
	}
}

func Test_wildcardMatch(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		pattern, s string
		want       bool
	}{
		{"s3:GetObject", "s3:GetObject", true},
		{"s3:GetObject", "s3:GetObjectAcl", false},
		{"s3:Get*", "s3:Get", true},
		{"s3:Get*", "s3:Ge", false},
		{"s3:*Object", "s3:Object", true},
		{"s3:*Object", "s3:GetObjects", false},
		{"s3:Get?ag", "s3:GetTag", true},
		{"s3:Get?ag", "s3:Getag", false},
		{"s3:Get??ag", "s3:GetTag", false},
		{"*", "", true},
		{"?", "", false},
		{"", "", true},
		{"a*b*c", "aXbYbZc", true},
		{"a*b*c", "aXbYbZ", false},
		{"S3:GETOBJECT", "s3:getobject", true},
	} {
		t.Run(tc.pattern+" と "+tc.s, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, wildcardMatch(tc.pattern, tc.s))
		})
	}
}

// resolverFixture は、構造 s の key k に structureDoc("a", nil) を持ち、その2つめの Resource が決まらない plan の変更と、
// k を構造を持つ policy p として宣言した宣言。
func resolverFixture(allowDeferral bool) ([]planChange, structureDecl) {
	s := planChange{address: "s", typ: typeTerraformData, after: map[string]any{"input": map[string]any{"k": structureDoc("a", nil)}},
		unknown: map[string]any{"input": map[string]any{"k": map[string]any{"Statement": []any{map[string]any{"Resource": []any{false, true}}}}}}}
	decl := structureDecl{structure: "s", policies: map[string]structurePolicy{"k": {address: "p", roles: []string{"plan"}}}, allowDeferral: allowDeferral}

	return []planChange{s}, decl
}

func Test_planDocResolver_document(t *testing.T) {
	t.Parallel()

	known := `{"Statement":[{"Action":"organizations:DescribeOrganizationalUnit","Effect":"Allow","Resource":["a"],"Sid":"Read"}],"Version":"2012-10-17"}`
	deferred := planChange{address: "p", typ: typeManagedPolicy, after: map[string]any{"name": "x"}, unknown: map[string]any{"policy": true}}

	t.Run("構造を持たない policy は、plan の本文をそのまま返す", func(t *testing.T) {
		t.Parallel()

		changes, decl := resolverFixture(true)
		d := &planDocResolver{changes: changes, structures: decl}

		doc, reason := d.document(planChange{address: "q", after: map[string]any{"policy": `{"Statement":[]}`}})

		assert.Empty(t, reason)
		assert.JSONEq(t, `{"Statement":[]}`, doc)
	})

	t.Run("本文が延期され、延期を許す入口なら、構造の決まる部分を文書にし、除いた数を足す", func(t *testing.T) {
		t.Parallel()

		changes, decl := resolverFixture(true)
		d := &planDocResolver{changes: changes, structures: decl, created: 1, pending: 2}

		doc, reason := d.document(deferred)

		require.Empty(t, reason)
		assert.Equal(t, known, doc)
		assert.Equal(t, 3, d.pending)
	})

	for name, tc := range map[string]struct {
		c             planChange
		allowDeferral bool
		changes       []planChange
		reason        string
	}{
		"本文が決まり、構造と違う": {planChange{address: "p", after: map[string]any{"policy": `{"Statement":[]}`}}, true, nil,
			"p の本文と構造（s）が同じ値ではない"},
		"延期を許さない入口":    {deferred, false, nil, "p の文書が plan で決まらない（この入口は延期を許さない）"},
		"削除される":        {planChange{address: "p"}, true, nil, "p が削除される"},
		"構造が plan に無い": {deferred, true, []planChange{}, "p の構造（s）が plan に無い"},
	} {
		t.Run(name+"なら理由を返す", func(t *testing.T) {
			t.Parallel()

			changes, decl := resolverFixture(tc.allowDeferral)
			if tc.changes != nil {
				changes = tc.changes
			}

			d := &planDocResolver{changes: changes, structures: decl, created: 1}

			doc, reason := d.document(tc.c)

			assert.Empty(t, doc)
			assert.Equal(t, tc.reason, reason)
			assert.Zero(t, d.pending)
		})
	}

	t.Run("本文と構造が同じなら、本文を返す", func(t *testing.T) {
		t.Parallel()

		changes, decl := resolverFixture(true)
		changes[0].after = map[string]any{"input": map[string]any{"k": structureDoc("a")}}
		d := &planDocResolver{changes: changes, structures: decl}

		doc, reason := d.document(planChange{address: "p", after: map[string]any{"policy": known}})

		assert.Empty(t, reason)
		assert.Equal(t, known, doc)
	})
}

func Test_planDocResolver_documents(t *testing.T) {
	t.Parallel()

	a := planChange{address: "a", after: map[string]any{"policy": `{"Sid":"a"}`}}
	b := planChange{address: "b", after: map[string]any{"policy": `{"Sid":"b"}`}}
	d := &planDocResolver{}

	docs, reason := d.documents([]planChange{b, a})
	assert.Empty(t, reason)
	assert.Equal(t, []string{`{"Sid":"b"}`, `{"Sid":"a"}`}, docs, "変更の順")

	docs, reason = d.documents([]planChange{a, {address: "c"}})
	assert.Nil(t, docs)
	assert.Equal(t, "c が削除される", reason)

	docs, reason = d.documents(nil)
	assert.Empty(t, reason)
	assert.Empty(t, docs)
}

func Test_planDocResolver_managedDocuments(t *testing.T) {
	t.Parallel()

	arn := func(name string) string { return "arn:aws:iam::" + testAccount + ":policy/" + name }
	policy := func(name, doc string) planChange {
		return planChange{address: "aws_iam_policy." + name, typ: typeManagedPolicy, after: map[string]any{"arn": arn(name), "policy": doc}}
	}
	d := &planDocResolver{changes: []planChange{
		policy("a", `{"Sid":"a"}`), policy("b", `{"Sid":"b"}`), policy("dup", `{}`), policy("dup", `{}`), policy("broken", "x"),
		{address: "other", typ: typeRolePolicy, after: map[string]any{"arn": arn("other")}},
	}}

	t.Run("ARN の順に、plan にちょうど1つ在る policy の文書と名前を返し、ほかの ARN は飛ばす", func(t *testing.T) {
		t.Parallel()

		docs, managed, reason := d.managedDocuments("att", []string{arn("b"), arn("missing"), arn("dup"), arn("other"), arn("a")}, testAccount)

		assert.Empty(t, reason)
		assert.Equal(t, []string{`{"Sid":"b"}`, `{"Sid":"a"}`}, docs)
		assert.Equal(t, []string{"b", "a"}, managed)
	})

	t.Run("同じ ARN が2つあれば理由を返す", func(t *testing.T) {
		t.Parallel()

		docs, managed, reason := d.managedDocuments("att", []string{arn("a"), arn("b"), arn("a")}, testAccount)

		assert.Equal(t, "att の policy_arns に同じ policy が2つある", reason)
		assert.Nil(t, docs, "それまでに読んだ文書を返さない")
		assert.Nil(t, managed, "それまでに読んだ名前を返さない")
	})

	t.Run("文書を決められなければ理由を返す", func(t *testing.T) {
		t.Parallel()

		docs, managed, reason := d.managedDocuments("att", []string{arn("a"), arn("broken")}, testAccount)

		assert.Equal(t, "aws_iam_policy.broken の文書を JSON の object として読めない", reason)
		assert.Nil(t, docs, "それまでに読んだ文書を返さない")
		assert.Nil(t, managed, "それまでに読んだ名前を返さない")
	})
}

func Test_planRowItems(t *testing.T) {
	t.Parallel()

	n := testNames("")
	policies := map[string]rolePolicies{"plan": {docs: []string{"{}"}}, "apply": {unresolved: "決まらない"}}
	rows := []simRow{
		sim(allowed, "plan", "arn:x", "s3:A"),
		sim(allowed, "apply", "arn:x", "s3:A"),
		sim(allowed, "plan", testKeyARN, "kms:Decrypt"),
	}

	t.Run("各行に role の文書と、決められない理由を与える", func(t *testing.T) {
		t.Parallel()

		items := planRowItems(rows, policies, n, testKeyARN, "")

		require.Len(t, items, 3)
		assert.Equal(t, []string{"{}"}, items[0].row.docs)
		assert.Empty(t, items[0].row.unresolved)
		assert.Equal(t, "決まらない", items[1].row.unresolved)
		assert.Empty(t, items[2].row.unresolved)
		assert.Equal(t, rows[0].desc(), items[0].check.desc)
	})

	t.Run("state の鍵の ARN を読めなければ、それを resource とする行に理由を与える", func(t *testing.T) {
		t.Parallel()

		items := planRowItems(rows, policies, n, testKeyARN, "読めない")

		assert.Empty(t, items[0].row.unresolved)
		assert.Equal(t, "state の鍵の ARN を読めない", items[2].row.unresolved)
	})
}

func Test_planGatedItems(t *testing.T) {
	t.Parallel()

	ng := fixedCheck("gate の NG", verdict{reason: "x"})
	s := section{gate: gateGovernance, gated: []simRow{sim(allowed, "plan", "arn:g", "s3:A")}, absentRows: nil}
	withAbsentRows := s
	withAbsentRows.absentRows = []simRow{sim(implicitDeny, "plan", "arn:a", "s3:A")}
	withAbsentRows.attachedNote = "  付いている"
	absentOK := s
	absentOK.absentOK = true
	rowItems := func(rows []simRow) []planItem {
		return planRowItems(rows, map[string]rolePolicies{}, testNames(""), testKeyARN, "")
	}

	for name, tc := range map[string]struct {
		s    section
		g    gateResult
		want []string
	}{
		"gate の無い区分は何も置かない":       {section{gate: gateNone, gated: s.gated}, gateResult{state: gateAttached}, nil},
		"付いていれば、条件つきの行を置く":        {s, gateResult{state: gateAttached}, []string{"row arn:g"}},
		"付いていて注記があれば、行の後に ok を置く": {withAbsentRows, gateResult{state: gateAttached}, []string{"row arn:g", "ok 付いている"}},
		"付いていなければ、付いていないときの行を置く":  {withAbsentRows, gateResult{state: gateAbsent}, []string{"row arn:a"}},
		"付いていない構成が正しい区分は ok を置く":  {absentOK, gateResult{state: gateAbsent}, []string{"ok この区分の前提の managed policy が plan で付いていない（付けない構成。条件つきの 1 行を確かめない）"}},
		"付いていなければ NG を置く":         {s, gateResult{state: gateAbsent}, []string{"NG この区分の前提の managed policy が plan で付いていない（条件つきの 1 行を確かめない）"}},
		"決められず、gate の NG があれば置く":  {s, gateResult{state: gateUnknown, ng: ng}, []string{"NG gate の NG"}},
		"決められず、gate の NG が無ければ NG を置く": {withAbsentRows, gateResult{state: gateUnknown},
			[]string{"NG この区分の前提の managed policy の付き方を決められない（上の区分の NG。条件つきの 2 行を確かめない）"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, itemSummaries(t, planGatedItems(tc.s, tc.g, rowItems)))
		})
	}
}

// itemSummaries は、items を、表の行なら `row <resource>`、ほかは判定と説明で縮めたもの。
func itemSummaries(t *testing.T, items []planItem) []string {
	t.Helper()

	var out []string

	for _, it := range items {
		if it.row != nil {
			out = append(out, "row "+it.row.resource)

			continue
		}

		v, err := it.check.eval(nil)
		require.NoError(t, err)

		mark := "NG "
		if v.ok {
			mark = "ok "
		}

		out = append(out, mark+it.check.desc)
	}

	return out
}
