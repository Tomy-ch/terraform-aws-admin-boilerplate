package main

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	appliedStatePath  = "state.json"
	appliedDeclPath   = "decl.json"
	appliedDecl       = `{"policy_plan":{"deployment_identity":{"policy_structures":{"structure":"` + oidcPrefix + `terraform_data.policy_structures[0]","policies":{"governance_read_3":{"address":"` + oidcPrefix + `aws_iam_policy.governance_read_3[0]","roles":["plan","apply-identity"]}}}}}}`
	appliedPolicyARN  = "arn:aws:iam::" + testAccount + ":policy/tabp-admin-ci-governance-read-3"
	appliedPolicyName = "tabp-admin-ci-governance-read-3"
)

// appliedDoc は、構造と実際の本文に置く policy の文書。
var appliedDoc = map[string]any{"Version": "2012-10-17", "Statement": []any{
	map[string]any{"Sid": "ReadOrganizationalUnits", "Effect": "Allow", "Action": []any{"organizations:DescribeOrganizationalUnit"},
		"Resource": []any{"arn:aws:organizations::" + testAccount + ":ou/o-exampleorg1/ou-ab12-11111111"}},
}}

// appliedState は、apply の後の state の JSON。resources は子の module の resource。
func appliedState(resources ...map[string]any) string {
	list := make([]any, 0, len(resources))
	for _, r := range resources {
		list = append(list, r)
	}

	return jsonOf(map[string]any{"values": map[string]any{"root_module": map[string]any{
		"child_modules": []any{map[string]any{"child_modules": []any{map[string]any{"resources": list}}}},
	}}})
}

func stateRes(address, typ string, values map[string]any) map[string]any {
	return map[string]any{"address": oidcPrefix + address, "mode": "managed", "type": typ, "values": values}
}

func appliedResources() []map[string]any {
	return []map[string]any{
		stateRes("terraform_data.policy_structures[0]", typeTerraformData, map[string]any{"input": map[string]any{"governance_read_3": appliedDoc}}),
		stateRes("aws_iam_policy.governance_read_3[0]", typeManagedPolicy, map[string]any{"arn": appliedPolicyARN, "name": appliedPolicyName, "policy": jsonOf(appliedDoc)}),
		stateRes(`aws_iam_role_policy_attachments_exclusive.this["plan"]`, typeRoleAttachments, map[string]any{"role_name": "tabp-admin-ci-plan", "policy_arns": []any{appliedPolicyARN}}),
		stateRes(`aws_iam_role_policy_attachments_exclusive.this["apply_identity"]`, typeRoleAttachments, map[string]any{"role_name": "tabp-admin-ci-apply-identity", "policy_arns": []any{appliedPolicyARN}}),
	}
}

func appliedResponses(live map[string]any) map[string]awsResult {
	attached := okResult(`{"AttachedPolicies":[{"PolicyName":"` + appliedPolicyName + `","PolicyArn":"` + appliedPolicyARN + `"}]}`)

	return map[string]awsResult{
		jsonKey("iam", "get-policy", "--policy-arn", appliedPolicyARN):                               okResult(`{"Policy":{"DefaultVersionId":"v2"}}`),
		jsonKey("iam", "get-policy-version", "--policy-arn", appliedPolicyARN, "--version-id", "v2"): okResult(jsonOf(map[string]any{"PolicyVersion": map[string]any{"Document": live}})),
		jsonKey("iam", "list-attached-role-policies", "--role-name", "tabp-admin-ci-plan"):           attached,
		jsonKey("iam", "list-attached-role-policies", "--role-name", "tabp-admin-ci-apply-identity"): attached,
	}
}

func Test_parseAppliedArgs(t *testing.T) {
	t.Parallel()

	o, err := parseAppliedArgs([]string{"-state", "s.json", "-decl", "d.json", "-project", "tabp", "-region", "ap-northeast-1"})
	require.NoError(t, err)
	assert.Equal(t, appliedOptions{state: "s.json", decl: "d.json", project: "tabp", region: "ap-northeast-1"}, o)

	for name, args := range map[string][]string{
		"state が無い":   {"-decl", "d", "-project", "tabp", "-region", "ap-northeast-1"},
		"decl が無い":    {"-state", "s", "-project", "tabp", "-region", "ap-northeast-1"},
		"余分な operand": {"-state", "s", "-decl", "d", "-project", "tabp", "-region", "r", "x"},
		"知らない flag":   {"-x"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := parseAppliedArgs(args)

			require.ErrorIs(t, err, errUsage)
		})
	}
}

func Test_readStateResources(t *testing.T) {
	t.Parallel()

	got, err := readStateResources([]byte(appliedState(appliedResources()...)))
	require.NoError(t, err)
	assert.Len(t, got, 4, "入れ子の子の module の resource も読む")

	_, err = readStateResources([]byte(`x`))
	require.ErrorIs(t, err, errAppliedInput)

	_, err = readStateResources([]byte(`{"values":{}}`))
	require.ErrorIs(t, err, errAppliedInput)

	got, err = readStateResources([]byte(`{"values":{"root_module":{}}}`))
	require.NoError(t, err, "resource を持たない state は読み切れる")
	assert.Empty(t, got)

	for name, body := range map[string]string{
		"resources が配列でない":            `{"values":{"root_module":{"resources":{}}}}`,
		"resource が object でない":       `{"values":{"root_module":{"resources":[1]}}}`,
		"resource の address が無い":      `{"values":{"root_module":{"resources":[{"mode":"managed","type":"t","values":{}}]}}}`,
		"managed の values が無い":        `{"values":{"root_module":{"resources":[{"address":"a","mode":"managed","type":"t"}]}}}`,
		"child_modules が配列でない":        `{"values":{"root_module":{"child_modules":{}}}}`,
		"child_module が object でない":   `{"values":{"root_module":{"child_modules":["x"]}}}`,
		"入れ子の child_module の要素が壊れている": `{"values":{"root_module":{"child_modules":[{"resources":[null]}]}}}`,
	} {
		t.Run(name+"なら、読み落としを不在にせず落とす", func(t *testing.T) {
			t.Parallel()

			_, err := readStateResources([]byte(body))
			require.ErrorIs(t, err, errAppliedInput)
		})
	}
}

func Test_checkAppliedPermissions(t *testing.T) {
	t.Parallel()

	opts := appliedOptions{state: appliedStatePath, decl: appliedDeclPath, project: testProject, region: testRegion}
	run := func(t *testing.T, resources []map[string]any, responses map[string]awsResult) (string, error) {
		t.Helper()

		f := &fakeAWS{t: t, responses: responses}

		var out bytes.Buffer

		err := checkAppliedPermissions(opts, &out, verifyDeps(f, map[string]string{appliedStatePath: appliedState(resources...), appliedDeclPath: appliedDecl}))

		return out.String(), err
	}

	t.Run("実際の既定の版が構造と同じで、両方の role に付いていれば ok", func(t *testing.T) {
		t.Parallel()

		out, err := run(t, appliedResources(), appliedResponses(appliedDoc))

		require.NoError(t, err)
		assert.Contains(t, out, "# 結果: 3 件のうち NG 0 件")
	})

	t.Run("実際の本文が構造と違えば、apply が済んだことと権限のずれを出して落ちる", func(t *testing.T) {
		t.Parallel()

		live := map[string]any{"Version": "2012-10-17", "Statement": []any{}}
		out, err := run(t, appliedResources(), appliedResponses(live))

		require.ErrorIs(t, err, errMismatch)
		assert.Contains(t, out, "NG  policy "+appliedPolicyName+": 種類=本文が構造と違う（実際の既定の版）")
		assert.Contains(t, out, "# apply は済みました。CI の role の実際の権限が、apply した構造とずれています")
	})

	t.Run("state の付与先の role に付いていなければ落ちる", func(t *testing.T) {
		t.Parallel()

		r := appliedResponses(appliedDoc)
		r[jsonKey("iam", "list-attached-role-policies", "--role-name", "tabp-admin-ci-plan")] = okResult(`{"AttachedPolicies":[]}`)
		out, err := run(t, appliedResources(), r)

		require.ErrorIs(t, err, errMismatch)
		assert.Contains(t, out, "NG  role tabp-admin-ci-plan の policy "+appliedPolicyName+": 種類=実際の付与が無い")
	})

	t.Run("実際の policy を読めなければ落ちる", func(t *testing.T) {
		t.Parallel()

		r := appliedResponses(appliedDoc)
		r[jsonKey("iam", "get-policy", "--policy-arn", appliedPolicyARN)] = failed("denied")
		out, err := run(t, appliedResources(), r)

		require.ErrorIs(t, err, errMismatch)
		assert.Contains(t, out, "NG  policy "+appliedPolicyName+": 実際の policy を読めない（")
	})

	t.Run("構造に在る policy が state に無ければ落ちる", func(t *testing.T) {
		t.Parallel()

		out, err := run(t, slicesWithout(appliedResources(), 1), appliedResponses(appliedDoc))

		require.ErrorIs(t, err, errMismatch)
		assert.Contains(t, out, "NG  policy governance_read_3: 宣言に在るのに state に policy が無い")
	})

	t.Run("構造の resource が state に無ければ落ちる", func(t *testing.T) {
		t.Parallel()

		out, err := run(t, slicesWithout(appliedResources(), 0), appliedResponses(appliedDoc))

		require.ErrorIs(t, err, errMismatch)
		assert.Contains(t, out, "NG  構造の resource が state に無い")
	})

	t.Run("構造の input が空なら、宣言の policy が無いとして落ちる（0件で通さない）", func(t *testing.T) {
		t.Parallel()

		r := appliedResources()
		r[0] = stateRes("terraform_data.policy_structures[0]", typeTerraformData, map[string]any{"input": map[string]any{}})
		out, err := run(t, r, appliedResponses(appliedDoc))

		require.ErrorIs(t, err, errMismatch)
		assert.Contains(t, out, "NG  構造に、宣言した policy governance_read_3 が無い")
	})

	t.Run("構造に宣言に無い key があれば落ちる", func(t *testing.T) {
		t.Parallel()

		r := appliedResources()
		r[0] = stateRes("terraform_data.policy_structures[0]", typeTerraformData, map[string]any{"input": map[string]any{"governance_read_3": appliedDoc, "extra": appliedDoc}})
		out, err := run(t, r, appliedResponses(appliedDoc))

		require.ErrorIs(t, err, errMismatch)
		assert.Contains(t, out, "NG  構造に、宣言に無い policy extra がある")
	})

	t.Run("宣言の role の state の付与先が無ければ落ちる", func(t *testing.T) {
		t.Parallel()

		out, err := run(t, slicesWithout(appliedResources(), 3), appliedResponses(appliedDoc))

		require.ErrorIs(t, err, errMismatch)
		assert.Contains(t, out, "NG  role tabp-admin-ci-apply-identity の policy "+appliedPolicyName+": 種類=state の付与先に無い")
	})

	t.Run("宣言に無い role の state の付与先があれば落ちる", func(t *testing.T) {
		t.Parallel()

		r := append(appliedResources(), stateRes(`aws_iam_role_policy_attachments_exclusive.this["apply"]`, typeRoleAttachments, map[string]any{"role_name": "tabp-admin-ci-apply", "policy_arns": []any{appliedPolicyARN}}))
		out, err := run(t, r, appliedResponses(appliedDoc))

		require.ErrorIs(t, err, errMismatch)
		assert.Contains(t, out, "NG  role tabp-admin-ci-apply の policy "+appliedPolicyName+": 種類=宣言に無い role の state の付与先")
	})

	t.Run("宣言に無い role への個別の attachment が state に在れば落ちる", func(t *testing.T) {
		t.Parallel()

		r := append(appliedResources(), stateRes("aws_iam_role_policy_attachment.extra", typeRoleAttachment, map[string]any{"role": "tabp-admin-ci-apply", "policy_arn": appliedPolicyARN}))
		out, err := run(t, r, appliedResponses(appliedDoc))

		require.ErrorIs(t, err, errMismatch)
		assert.Contains(t, out, "NG  role tabp-admin-ci-apply の policy "+appliedPolicyName+": 種類=宣言に無い role の state の付与先（個別の attachment）")
	})

	t.Run("名前が同じでも別の ARN の policy が付いていれば、実際の付与が無いとして落ちる", func(t *testing.T) {
		t.Parallel()

		r := appliedResponses(appliedDoc)
		r[jsonKey("iam", "list-attached-role-policies", "--role-name", "tabp-admin-ci-plan")] = okResult(`{"AttachedPolicies":[{"PolicyName":"` + appliedPolicyName + `","PolicyArn":"arn:aws:iam::` + testAccount + `:policy/other/` + appliedPolicyName + `"}]}`)
		out, err := run(t, appliedResources(), r)

		require.ErrorIs(t, err, errMismatch)
		assert.Contains(t, out, "NG  role tabp-admin-ci-plan の policy "+appliedPolicyName+": 種類=実際の付与が無い")
	})

	t.Run("宣言の policy が1つも無く、構造も state に無ければ、IAM を読まずに通る", func(t *testing.T) {
		t.Parallel()

		f := &fakeAWS{t: t}
		empty := `{"policy_plan":{"deployment_identity":{"policy_structures":{"structure":"` + structureAddress + `","policies":{}}}}}`
		var rest []map[string]any
		for _, r := range appliedResources() {
			if r["address"] != structureAddress {
				rest = append(rest, r)
			}
		}

		require.Len(t, rest, len(appliedResources())-1, "構造だけを state から除く")

		var out bytes.Buffer

		err := checkAppliedPermissions(opts, &out, verifyDeps(f, map[string]string{appliedStatePath: appliedState(rest...), appliedDeclPath: empty}))

		require.NoError(t, err)
		assert.Contains(t, out.String(), "ok  構造を持つ policy の宣言が無く、構造（"+structureAddress+"）も state に無い\n")
		assert.Contains(t, out.String(), "# 結果: 1 件のうち NG 0 件\n")
		assert.Empty(t, f.calls)
	})

	t.Run("宣言の policy が1つも無いのに、構造が state に在れば落ちる", func(t *testing.T) {
		t.Parallel()

		f := &fakeAWS{t: t}
		empty := `{"policy_plan":{"deployment_identity":{"policy_structures":{"structure":"` + structureAddress + `","policies":{}}}}}`

		var out bytes.Buffer

		err := checkAppliedPermissions(opts, &out, verifyDeps(f, map[string]string{appliedStatePath: appliedState(appliedResources()...), appliedDeclPath: empty}))

		require.ErrorIs(t, err, errMismatch)
		assert.Contains(t, out.String(), "NG  構造を持つ policy の宣言が無いのに、構造（"+structureAddress+"）が state に在る\n")
	})

	t.Run("読める宣言のファイルに policy_structures が無ければ errPlanPermDecl", func(t *testing.T) {
		t.Parallel()

		f := &fakeAWS{t: t}

		err := checkAppliedPermissions(opts, &bytes.Buffer{}, verifyDeps(f, map[string]string{appliedStatePath: appliedState(appliedResources()...), appliedDeclPath: `{"policy_plan":{"deployment_identity":{}}}`}))

		require.ErrorIs(t, err, errPlanPermDecl)
		assert.Contains(t, err.Error(), "policy_plan.deployment_identity.policy_structures", "読めた宣言の形の誤りとして落ちる")
	})

	t.Run("構造の input が object でなければ落ちる", func(t *testing.T) {
		t.Parallel()

		r := appliedResources()
		r[0] = stateRes("terraform_data.policy_structures[0]", typeTerraformData, map[string]any{"input": []any{appliedDoc}})
		out, err := run(t, r, appliedResponses(appliedDoc))

		require.ErrorIs(t, err, errMismatch)
		assert.Contains(t, out, "NG  構造の input が object ではない")
	})

	t.Run("実際の本文と state の本文が同じでも、構造と違えば落ちる（照らすのは構造）", func(t *testing.T) {
		t.Parallel()

		other := map[string]any{"Version": "2012-10-17", "Statement": []any{}}
		r := appliedResources()
		r[1] = stateRes("aws_iam_policy.governance_read_3[0]", typeManagedPolicy, map[string]any{"arn": appliedPolicyARN, "name": appliedPolicyName, "policy": jsonOf(other)})
		out, err := run(t, r, appliedResponses(other))

		require.ErrorIs(t, err, errMismatch)
		assert.Contains(t, out, "NG  policy "+appliedPolicyName+": 種類=本文が構造と違う（実際の既定の版）")
	})

	t.Run("apply-identity にだけ実際の付与が無ければ落ち、各 role を1回ずつ照会する", func(t *testing.T) {
		t.Parallel()

		resp := appliedResponses(appliedDoc)
		resp[jsonKey("iam", "list-attached-role-policies", "--role-name", "tabp-admin-ci-apply-identity")] = okResult(`{"AttachedPolicies":[]}`)
		f := &fakeAWS{t: t, responses: resp}

		var out bytes.Buffer

		err := checkAppliedPermissions(opts, &out, verifyDeps(f, map[string]string{appliedStatePath: appliedState(appliedResources()...), appliedDeclPath: appliedDecl}))

		require.ErrorIs(t, err, errMismatch)
		assert.Contains(t, out.String(), "NG  role tabp-admin-ci-apply-identity の policy "+appliedPolicyName+": 種類=実際の付与が無い")
		assert.Contains(t, out.String(), "ok  role tabp-admin-ci-plan に policy "+appliedPolicyName+" が付いている")

		for _, role := range []string{"tabp-admin-ci-plan", "tabp-admin-ci-apply-identity"} {
			assert.Len(t, slices.DeleteFunc(slices.Clone(f.calls), func(c string) bool { return c != jsonKey("iam", "list-attached-role-policies", "--role-name", role) }), 1, role+" の付与を1回だけ照会する")
		}
	})

	t.Run("宣言を読めなければ errPlanPermDecl", func(t *testing.T) {
		t.Parallel()

		f := &fakeAWS{t: t}

		err := checkAppliedPermissions(opts, &bytes.Buffer{}, verifyDeps(f, map[string]string{appliedStatePath: appliedState(appliedResources()...)}))

		require.ErrorIs(t, err, errPlanPermDecl)
	})

	t.Run("state を読めなければ errAppliedInput", func(t *testing.T) {
		t.Parallel()

		f := &fakeAWS{t: t}

		err := checkAppliedPermissions(opts, &bytes.Buffer{}, verifyDeps(f, nil))

		require.ErrorIs(t, err, errAppliedInput)
	})
}

func Test_appliedFindings(t *testing.T) {
	t.Parallel()

	resources := []stateResource{}
	for _, r := range appliedResources() {
		got, err := readStateResources([]byte(appliedState(r)))
		require.NoError(t, err)

		resources = append(resources, got...)
	}

	f := &fakeAWS{t: t, responses: appliedResponses(appliedDoc)}

	decl, err := readStructureDecl([]byte(appliedDecl))
	require.NoError(t, err)
	n := newNames(verifyOptions{project: testProject, region: testRegion}, "")

	got, err := appliedFindings(newQuery(f.fn, testRegion), resources, decl, n)

	require.NoError(t, err)
	assert.Len(t, got, 3, "本文の1件と、2つの role への付与の2件")

	got, err = appliedFindings(newQuery(f.fn, testRegion), resources, structureDecl{structure: decl.structure}, n)
	require.NoError(t, err)
	assert.Equal(t, []appliedFinding{{line: "構造を持つ policy の宣言が無いのに、構造（" + decl.structure + "）が state に在る", ng: true}}, got)
}

func Test_appliedPolicy(t *testing.T) {
	t.Parallel()

	resources, err := readStateResources([]byte(appliedState(appliedResources()...)))
	require.NoError(t, err)

	f := &fakeAWS{t: t, responses: appliedResponses(appliedDoc)}
	decl, err := readStructureDecl([]byte(appliedDecl))
	require.NoError(t, err)
	got, err := appliedPolicy(newQuery(f.fn, testRegion), resources, "governance_read_3", decl.policies["governance_read_3"], appliedDoc, newNames(verifyOptions{project: testProject, region: testRegion}, ""))

	require.NoError(t, err)

	lines := make([]string, 0, len(got))
	for _, g := range got {
		lines = append(lines, g.line)
		assert.False(t, g.ng)
	}

	assert.Equal(t, "policy "+appliedPolicyName+": 実際の既定の版の本文が構造と同じ", lines[0])
	assert.True(t, strings.HasPrefix(lines[1], "role tabp-admin-ci-"))
}

func slicesWithout(list []map[string]any, i int) []map[string]any {
	out := make([]map[string]any, 0, len(list)-1)
	out = append(out, list[:i]...)

	return append(out, list[i+1:]...)
}

func Test_attachedARNs(t *testing.T) {
	t.Parallel()

	key := jsonKey("iam", "list-attached-role-policies", "--role-name", "r")

	f := &fakeAWS{t: t, responses: map[string]awsResult{key: okResult(`{"AttachedPolicies":[{"PolicyName":"a","PolicyArn":"arn:a"}]}`)}}
	got, reason, err := attachedARNs(newQuery(f.fn, testRegion), "r")
	require.NoError(t, err)
	assert.Empty(t, reason)
	assert.Equal(t, []string{"arn:a"}, got)

	f = &fakeAWS{t: t, responses: map[string]awsResult{key: okResult(`{"AttachedPolicies":[{"PolicyName":"a"}]}`)}}
	_, reason, err = attachedARNs(newQuery(f.fn, testRegion), "r")
	require.NoError(t, err)
	assert.Equal(t, "応答を読めない", reason, "ARN の無い応答は読めない")
}

func Test_collectStateResources(t *testing.T) {
	t.Parallel()

	t.Run("module の resource を、子の module（入れ子を含む）の resource より先に足す", func(t *testing.T) {
		t.Parallel()

		m := map[string]any{
			"resources": []any{map[string]any{"address": "a", "mode": "managed", "type": "t", "values": map[string]any{}}},
			"child_modules": []any{map[string]any{"child_modules": []any{map[string]any{
				"resources": []any{map[string]any{"address": "b", "mode": "managed", "type": "t", "values": map[string]any{}}},
			}}}},
		}

		out := []stateResource{{address: "x"}}

		require.NoError(t, collectStateResources(m, &out))
		assert.Equal(t, []string{"x", "a", "b"}, stateAddresses(out))
	})

	for name, m := range map[string]map[string]any{
		"child_modules が配列でない":      {"child_modules": map[string]any{}},
		"child_module が object でない": {"child_modules": []any{"x"}},
		"子の module の要素が壊れている":       {"child_modules": []any{map[string]any{"resources": []any{nil}}}},
	} {
		t.Run(name+"なら errAppliedInput", func(t *testing.T) {
			t.Parallel()

			var out []stateResource

			require.ErrorIs(t, collectStateResources(m, &out), errAppliedInput)
		})
	}
}

// stateAddresses は、resources の address の一覧。
func stateAddresses(resources []stateResource) []string {
	out := make([]string, 0, len(resources))
	for _, r := range resources {
		out = append(out, r.address)
	}

	return out
}

func Test_moduleStateResources(t *testing.T) {
	t.Parallel()

	t.Run("managed の resource だけを順に返し、子の module を含まない", func(t *testing.T) {
		t.Parallel()

		got, err := moduleStateResources(map[string]any{
			"resources": []any{
				map[string]any{"address": "a", "mode": "managed", "type": "t", "values": map[string]any{"k": "v"}},
				map[string]any{"address": "d", "mode": "data", "type": "t"},
				map[string]any{"address": "b", "mode": "managed", "type": "u", "values": map[string]any{}},
			},
			"child_modules": []any{map[string]any{"resources": []any{map[string]any{"address": "c", "mode": "managed", "type": "t", "values": map[string]any{}}}}},
		})

		require.NoError(t, err)
		assert.Equal(t, []stateResource{{address: "a", typ: "t", values: map[string]any{"k": "v"}}, {address: "b", typ: "u", values: map[string]any{}}}, got)
	})

	t.Run("resources が無ければ空", func(t *testing.T) {
		t.Parallel()

		got, err := moduleStateResources(map[string]any{})

		require.NoError(t, err)
		assert.Empty(t, got)
	})

	for name, m := range map[string]map[string]any{
		"resources が配列でない":      {"resources": map[string]any{}},
		"resource が object でない": {"resources": []any{1}},
	} {
		t.Run(name+"なら errAppliedInput", func(t *testing.T) {
			t.Parallel()

			_, err := moduleStateResources(m)

			require.ErrorIs(t, err, errAppliedInput)
		})
	}
}

func Test_stateResourceOf(t *testing.T) {
	t.Parallel()

	t.Run("managed の resource は address・type・values を読む", func(t *testing.T) {
		t.Parallel()

		r, managed, err := stateResourceOf(0, map[string]any{"address": "a", "mode": "managed", "type": "t", "values": map[string]any{"k": "v"}})

		require.NoError(t, err)
		assert.True(t, managed)
		assert.Equal(t, stateResource{address: "a", typ: "t", values: map[string]any{"k": "v"}}, r)
	})

	t.Run("managed でない resource は、values が無くても捨てる", func(t *testing.T) {
		t.Parallel()

		r, managed, err := stateResourceOf(0, map[string]any{"address": "a", "mode": "data", "type": "t"})

		require.NoError(t, err)
		assert.False(t, managed)
		assert.Equal(t, stateResource{}, r)
	})

	for name, raw := range map[string]any{
		"object でない":           "x",
		"address が無い":          map[string]any{"mode": "managed", "type": "t", "values": map[string]any{}},
		"type が無い":             map[string]any{"address": "a", "mode": "managed", "values": map[string]any{}},
		"mode が無い":             map[string]any{"address": "a", "type": "t", "values": map[string]any{}},
		"managed の values が無い": map[string]any{"address": "a", "mode": "managed", "type": "t"},
	} {
		t.Run(name+"なら errAppliedInput", func(t *testing.T) {
			t.Parallel()

			_, _, err := stateResourceOf(3, raw)

			require.ErrorIs(t, err, errAppliedInput)
		})
	}
}

func Test_policyLine(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "policy p: 本文", policyLine("p", "本文"))
}

func Test_rolePolicyLine(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "role r の policy p: 付与", rolePolicyLine("r", "p", "付与"))
}

func Test_undeclaredAttachmentFindings(t *testing.T) {
	t.Parallel()

	arn := appliedPolicyARN
	resources := []stateResource{
		{typ: typeRoleAttachments, values: map[string]any{"role_name": "declared", "policy_arns": []any{arn}}},
		{typ: typeRoleAttachments, values: map[string]any{"role_name": "other", "policy_arns": []any{arn}}},
		{typ: typeRoleAttachments, values: map[string]any{"role_name": "unrelated", "policy_arns": []any{"arn:x"}}},
		{typ: typeRoleAttachment, values: map[string]any{"role": "single", "policy_arn": arn}},
		{typ: typeRoleAttachment, values: map[string]any{"role": "declared", "policy_arn": arn}},
	}

	t.Run("宣言の外の role への排他の付与と個別の attachment を、resource の順に NG にする", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, []appliedFinding{
			{line: "role other の policy p: 種類=宣言に無い role の state の付与先", ng: true},
			{line: "role single の policy p: 種類=宣言に無い role の state の付与先（個別の attachment）", ng: true},
		}, undeclaredAttachmentFindings(resources, arn, "p", []string{"declared"}))
	})

	t.Run("付与先がすべて宣言の role なら空", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, undeclaredAttachmentFindings(resources, arn, "p", []string{"declared", "other", "single"}))
	})
}

func Test_expectedAttachmentFindings(t *testing.T) {
	t.Parallel()

	arn := appliedPolicyARN
	resources := []stateResource{
		{typ: typeRoleAttachments, values: map[string]any{"role_name": "attached", "policy_arns": []any{arn}}},
		{typ: typeRoleAttachments, values: map[string]any{"role_name": "detached", "policy_arns": []any{arn}}},
		{typ: typeRoleAttachments, values: map[string]any{"role_name": "unreadable", "policy_arns": []any{arn}}},
	}
	listKey := func(role string) string { return jsonKey("iam", "list-attached-role-policies", "--role-name", role) }

	t.Run("宣言の role ごとに、state の付与先と実際の付与を照らす", func(t *testing.T) {
		t.Parallel()

		f := &fakeAWS{t: t, responses: map[string]awsResult{
			listKey("attached"):   okResult(`{"AttachedPolicies":[{"PolicyArn":"` + arn + `"}]}`),
			listKey("detached"):   okResult(`{"AttachedPolicies":[]}`),
			listKey("unreadable"): failed("denied"),
		}}

		got, err := expectedAttachmentFindings(newQuery(f.fn, testRegion), resources, arn, "p", []string{"attached", "detached", "unreadable", "missing"})

		require.NoError(t, err)
		assert.Equal(t, []appliedFinding{
			{line: "role attached に policy p が付いている"},
			{line: "role detached の policy p: 種類=実際の付与が無い", ng: true},
			{line: "role unreadable の policy p: 付与を読めない（呼び出しが失敗: denied）", ng: true},
			{line: "role missing の policy p: 種類=state の付与先に無い", ng: true},
		}, got)
		assert.NotContains(t, f.calls, listKey("missing"), "state の付与先に無い role は実際の付与を読まない")
	})

	t.Run("aws を起動できなければ errAWSStart", func(t *testing.T) {
		t.Parallel()

		f := &fakeAWS{t: t, responses: map[string]awsResult{listKey("attached"): {err: os.ErrNotExist}}}

		_, err := expectedAttachmentFindings(newQuery(f.fn, testRegion), resources, arn, "p", []string{"attached"})

		require.ErrorIs(t, err, errAWSStart)
	})
}
