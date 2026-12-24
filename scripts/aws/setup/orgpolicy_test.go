package main

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_hasServiceRole(t *testing.T) {
	t.Parallel()

	has := func(t *testing.T, r awsResult) (bool, error) {
		t.Helper()

		return hasServiceRole(testClient(newFakeAWS(t, map[string]awsResult{inspectorGetRole: r})), inspectorRole)
	}

	t.Run("role が在れば true", func(t *testing.T) {
		t.Parallel()

		got, err := has(t, ok(`{"Role":{"RoleName":"AWSServiceRoleForAmazonInspector2"}}`))
		require.NoError(t, err)
		assert.True(t, got)
	})

	t.Run("error code が NoSuchEntity なら false", func(t *testing.T) {
		t.Parallel()

		got, err := has(t, fail(t, "An error occurred (NoSuchEntity) when calling the GetRole operation: not found"))
		require.NoError(t, err)
		assert.False(t, got)
	})

	t.Run("拒否の詳細に NoSuchEntity が現れても、無いと読まずに errAWSFailed", func(t *testing.T) {
		t.Parallel()

		got, err := has(t, fail(t, "An error occurred (AccessDenied) when calling the GetRole operation: NoSuchEntity"))
		require.ErrorIs(t, err, errAWSFailed)
		assert.False(t, got)
	})

	for name, stdout := range map[string]string{
		"RoleName の無い応答は": `{"Role":{}}`,
		"別の role の応答は":    `{"Role":{"RoleName":"AWSServiceRoleForConfig"}}`,
	} {
		t.Run(name+" errAWSResponse", func(t *testing.T) {
			t.Parallel()

			_, err := has(t, ok(stdout))
			require.ErrorIs(t, err, errAWSResponse)
		})
	}
}

func Test_policyTypeStatus(t *testing.T) {
	t.Parallel()

	root := func(t *testing.T, types string) orgRoot {
		t.Helper()

		var r orgRoot
		require.NoError(t, json.Unmarshal([]byte(`{"Id":"r-r1ab","PolicyTypes":[`+types+`]}`), &r))

		return r
	}

	for name, tc := range map[string]struct{ types, want string }{
		"型が一覧に無ければ「無い」":   {`{"Type":"SERVICE_CONTROL_POLICY","Status":"ENABLED"}`, "無い"},
		"一覧が空なら「無い」":      {``, "無い"},
		"型が在れば、その Status": {`{"Type":"SERVICE_CONTROL_POLICY","Status":"ENABLED"},{"Type":"INSPECTOR_POLICY","Status":"PENDING_ENABLE"}`, "PENDING_ENABLE"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := policyTypeStatus(root(t, tc.types), inspectorPolicyType)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}

	for name, types := range map[string]string{
		"Status の無い型は": `{"Type":"INSPECTOR_POLICY"}`,
		"同じ型が2つ在れば":    `{"Type":"INSPECTOR_POLICY","Status":"ENABLED"},{"Type":"INSPECTOR_POLICY","Status":"ENABLED"}`,
	} {
		t.Run(name+" errAWSResponse", func(t *testing.T) {
			t.Parallel()

			_, err := policyTypeStatus(root(t, types), inspectorPolicyType)
			require.ErrorIs(t, err, errAWSResponse)
		})
	}

	for name, src := range map[string]string{"PolicyTypes が無い": `{"Id":"r-r1ab"}`, "PolicyTypes が null": `{"Id":"r-r1ab","PolicyTypes":null}`} {
		t.Run(name+"なら、型が無いと読まずに errAWSResponse", func(t *testing.T) {
			t.Parallel()

			var r orgRoot
			require.NoError(t, json.Unmarshal([]byte(src), &r))

			_, err := policyTypeStatus(r, inspectorPolicyType)
			require.ErrorIs(t, err, errAWSResponse)
			assert.Contains(t, err.Error(), "Root に PolicyTypes がありません")
		})
	}
}

func Test_orgMembers_ids(t *testing.T) {
	t.Parallel()

	t.Run("アカウントの並びの順に ID を返す", func(t *testing.T) {
		t.Parallel()

		w := orgMembers{accounts: []orgAccount{{ID: "2"}, {ID: "1"}}}
		assert.Equal(t, []string{"2", "1"}, w.ids())
	})
}

func Test_scopeWant(t *testing.T) {
	t.Parallel()

	org := organization{members: []memberAccount{{env: "dev", ouPath: []string{"Workloads", "NonProd"}}, {env: "prd", ouPath: []string{"Workloads", "Prod"}}}}

	t.Run("子の OU に置くメンバーも親の付け先の範囲に数え、ほかの OU のメンバーは数えない", func(t *testing.T) {
		t.Parallel()

		withSecurity := organization{members: append(slices.Clone(org.members), memberAccount{env: "log-archive", ouPath: []string{"Security"}})}
		assert.Equal(t, []string{"dev", "prd"}, scopeWant([]string{"Workloads"}, withSecurity))
	})

	t.Run("付け先の下にメンバーが無ければ空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, scopeWant([]string{"Security"}, org))
	})
}

func Test_targetOUPath(t *testing.T) {
	t.Parallel()

	org := organization{members: []memberAccount{{env: "dev", ouPath: []string{"Workloads", "NonProd"}}}}

	t.Run("メンバーの置き場から子の OU の path を取る", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"Workloads", "NonProd"}, targetOUPath("NonProd", org))
		assert.Equal(t, []string{"Workloads"}, targetOUPath("Workloads", org))
	})

	t.Run("メンバーの置き場に無ければ Root の直下と読む", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"Security"}, targetOUPath("Security", org))
	})
}

func Test_scopeGot(t *testing.T) {
	t.Parallel()

	world := orgMembers{accounts: []orgAccount{{ID: "222222222222"}, {ID: "333333333333"}, {ID: "444444444444"}},
		names: map[string]string{"222222222222": "security", "333333333333": "prd", "444444444444": "dev"}}

	t.Run("祖先のどれかが付け先なら範囲に数える", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		got, err := scopeGot(&client{aws: f.fn(), region: testRegion, profile: icOrgProfile}, world, []string{"ou-r1ab-nonprod0"})
		require.NoError(t, err)
		assert.Equal(t, []string{"dev"}, got)

		got, err = scopeGot(&client{aws: f.fn(), region: testRegion, profile: icOrgProfile}, world, []string{"ou-r1ab-workload"})
		require.NoError(t, err)
		assert.ElementsMatch(t, []string{"dev", "prd"}, got)
	})

	t.Run("親が2つ在れば errAWSResponse", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		f.responses["organizations list-parents --child-id 222222222222"+icOrg] = ok(`{"Parents":[{"Id":"ou-r1ab-security"},{"Id":"ou-r1ab-prod0000"}]}`)
		_, err := scopeGot(&client{aws: f.fn(), region: testRegion, profile: icOrgProfile}, world, []string{"ou-r1ab-prod0000"})
		require.ErrorIs(t, err, errAWSResponse)
	})

	t.Run("親が OU でも Root でもなければ、付け先の ID でも受けずに errAWSResponse", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		f.responses["organizations list-parents --child-id 222222222222"+icOrg] = ok(`{"Parents":[{"Id":"ou-r1ab-prod0000","Type":"ACCOUNT"}]}`)
		_, err := scopeGot(&client{aws: f.fn(), region: testRegion, profile: icOrgProfile}, world, []string{"ou-r1ab-prod0000"})
		require.ErrorIs(t, err, errAWSResponse)
		assert.Contains(t, err.Error(), "security の親の種類か ID の形")
	})
}

func Test_policyTargets(t *testing.T) {
	t.Parallel()

	org := func(f *fakeAWS) *client { return &client{aws: f.fn(), region: testRegion, profile: icOrgProfile} }

	t.Run("policy の付け先の ID と種類と名前を読む", func(t *testing.T) {
		t.Parallel()

		got, err := policyTargets(org(icWorld(t)), inspectorPolicyType, "tabp-inspector-scans")
		require.NoError(t, err)
		assert.Equal(t, []policyTarget{{ID: "ou-r1ab-prod0000", Type: "ORGANIZATIONAL_UNIT", Name: "Prod"}}, got)
	})

	for name, resp := range map[string]string{
		"TargetId の無い付け先": `{"Targets":[{"Type":"ORGANIZATIONAL_UNIT","Name":"Prod"}]}`,
		"Type の無い付け先":     `{"Targets":[{"TargetId":"ou-r1ab-prod0000","Name":"Prod"}]}`,
		"Targets が無い":     `{}`,
	} {
		t.Run(name+"なら errAWSResponse", func(t *testing.T) {
			t.Parallel()

			f := icWorld(t)
			f.responses["organizations list-targets-for-policy --policy-id p-1"+icOrg] = ok(resp)
			_, err := policyTargets(org(f), inspectorPolicyType, "tabp-inspector-scans")
			require.ErrorIs(t, err, errAWSResponse)
		})
	}

	for name, resp := range map[string]string{
		"policy が無い":   `{"Policies":[]}`,
		"同じ名前が2つ":      `{"Policies":[{"Id":"p-1","Name":"tabp-inspector-scans"},{"Id":"p-2","Name":"tabp-inspector-scans"}]}`,
		"Policies が無い": `{}`,
	} {
		t.Run(name+"なら errAWSResponse", func(t *testing.T) {
			t.Parallel()

			f := icWorld(t)
			f.responses["organizations list-policies --filter INSPECTOR_POLICY"+icOrg] = ok(resp)
			_, err := policyTargets(org(f), inspectorPolicyType, "tabp-inspector-scans")
			require.ErrorIs(t, err, errAWSResponse)
		})
	}
}

func Test_readPolicyTargets(t *testing.T) {
	t.Parallel()

	read := func(t *testing.T, src string) ([]string, error) {
		t.Helper()

		body, err := parseFile(readFiles(map[string]string{"p.tf": src}), "p.tf")
		require.NoError(t, err)

		return readPolicyTargets(body, "k")
	}

	t.Run("key の OU の名前を読む", func(t *testing.T) {
		t.Parallel()

		got, err := read(t, "locals {\n  policy_targets = {\n    k = [\"Security\", \"Prod\"]\n    j = []\n  }\n}\n")
		require.NoError(t, err)
		assert.Equal(t, []string{"Security", "Prod"}, got)
	})

	for name, src := range map[string]string{
		"policy_targets が無い": "locals {\n  x = 1\n}\n",
		"key が無い":            "locals {\n  policy_targets = {\n    j = [\"Prod\"]\n  }\n}\n",
		"key が空":             "locals {\n  policy_targets = {\n    k = []\n  }\n}\n",
		"literal でない":        "locals {\n  policy_targets = var.targets\n}\n",
		"文字列単体":              "locals {\n  policy_targets = {\n    k = \"Prod\"\n  }\n}\n",
	} {
		t.Run(name+"なら errDeclShape", func(t *testing.T) {
			t.Parallel()

			_, err := read(t, src)
			require.ErrorIs(t, err, errDeclShape)
		})
	}
}

func Test_readEffectivePolicy(t *testing.T) {
	t.Parallel()

	call := "organizations describe-effective-policy --policy-type GUARDDUTY_POLICY --target-id 333333333333"

	read := func(t *testing.T, r awsResult) (string, bool, error) {
		t.Helper()

		return readEffectivePolicy(testClient(newFakeAWS(t, map[string]awsResult{call: r})), "GUARDDUTY_POLICY", "333333333333", "prd")
	}

	t.Run("key の在る object なら、その PolicyContent を返す", func(t *testing.T) {
		t.Parallel()

		got, found, err := read(t, ok(`{"EffectivePolicy":{"PolicyContent":"{\"guardduty\":{}}"}}`))
		require.NoError(t, err)
		assert.True(t, found)
		assert.JSONEq(t, `{"guardduty":{}}`, got)
	})

	for name, r := range map[string]awsResult{"NotFound": fail(t, icNotFound), "key の無い object": ok(icNoEffective)} {
		t.Run(name+"なら無いと読む", func(t *testing.T) {
			t.Parallel()

			_, found, err := read(t, r)
			require.NoError(t, err)
			assert.False(t, found)
		})
	}

	for name, content := range map[string]string{"空の文字列": `""`, "null": `"null"`, "配列": `"[]"`} {
		t.Run(name+"なら errAWSResponse で、対象の名前を出す", func(t *testing.T) {
			t.Parallel()

			_, _, err := read(t, ok(`{"EffectivePolicy":{"PolicyContent":`+content+`}}`))
			require.ErrorIs(t, err, errAWSResponse)
			assert.Contains(t, err.Error(), "describe-effective-policy（prd）")
		})
	}

	t.Run("ほかの失敗は無いと読まずに errAWSFailed で、ID を出さない", func(t *testing.T) {
		t.Parallel()

		_, _, err := read(t, fail(t, "An error occurred (TargetNotFoundException) when calling the DescribeEffectivePolicy operation: target 333333333333"))
		require.ErrorIs(t, err, errAWSFailed)
		assert.NotContains(t, err.Error(), "333333333333")
	})
}

func Test_readOrgMembers(t *testing.T) {
	t.Parallel()

	org := organization{members: []memberAccount{{env: "security"}, {env: "prd"}}}

	t.Run("管理アカウントと ACTIVE でないアカウントを除き、宣言に無い名前に印を付ける", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{
			"organizations list-accounts": ok(`{"Accounts":[{"Id":"111111111111","Name":"tabp-admin","State":"ACTIVE"},{"Id":"222222222222","Name":"tabp-security","State":"ACTIVE"},` +
				`{"Id":"333333333333","Name":"prd","State":"ACTIVE"},{"Id":"444444444444","Name":"tabp-dev","State":"SUSPENDED"}]}`),
			"organizations describe-organization": ok(`{"Organization":{"MasterAccountId":"111111111111"}}`),
		})
		m, err := readOrgMembers(testClient(f), testProject, org)
		require.NoError(t, err)
		assert.Equal(t, []string{"222222222222", "333333333333"}, m.ids())
		assert.Equal(t, map[string]string{"222222222222": "security", "333333333333": "宣言に無いアカウント prd"}, m.names)
		assert.Equal(t, "111111111111", m.management)
	})

	t.Run("管理アカウントのほかに ACTIVE のアカウントが無ければ errAWSResponse", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{
			"organizations list-accounts":         ok(`{"Accounts":[{"Id":"111111111111","Name":"tabp-admin","State":"ACTIVE"}]}`),
			"organizations describe-organization": ok(`{"Organization":{"MasterAccountId":"111111111111"}}`),
		})
		_, err := readOrgMembers(testClient(f), testProject, org)
		require.ErrorIs(t, err, errAWSResponse)
	})

	for name, tc := range map[string]struct{ row, msg string }{
		"知らない State の行":        {`{"Id":"444444444444","Name":"tabp-dev","State":"FROZEN"}`, "知らない State"},
		"在る ID と重なる CLOSED の行": {`{"Id":"222222222222","Name":"old","State":"CLOSED"}`, "同じ ID のアカウントが2回在ります"},
	} {
		t.Run(name+"なら、理由を名指して errAWSResponse", func(t *testing.T) {
			t.Parallel()

			f := newFakeAWS(t, map[string]awsResult{
				"organizations list-accounts": ok(`{"Accounts":[{"Id":"111111111111","Name":"tabp-admin","State":"ACTIVE"},` +
					`{"Id":"222222222222","Name":"tabp-security","State":"ACTIVE"},` + tc.row + `]}`),
				"organizations describe-organization": ok(`{"Organization":{"MasterAccountId":"111111111111"}}`),
			})
			_, err := readOrgMembers(testClient(f), testProject, org)
			require.ErrorIs(t, err, errAWSResponse)
			assert.Contains(t, err.Error(), tc.msg)
		})
	}
}

func Test_memberAccountPartition(t *testing.T) {
	t.Parallel()

	o := testOptions()
	o.env = "prd"

	world := func(t *testing.T, arn, info string) *fakeAWS {
		t.Helper()

		return newFakeAWS(t, map[string]awsResult{"sts get-caller-identity": ok(`{"Arn":"` + arn + `"}`), imsAccountInfo: ok(info)})
	}

	t.Run("ACTIVE の <project>-<env> なら partition を返す", func(t *testing.T) {
		t.Parallel()

		got, err := memberAccountPartition(o, testClient(world(t, "arn:aws-cn:sts::333333333333:assumed-role/R/a", `{"AccountName":"tabp-prd","AccountState":"ACTIVE"}`)))
		require.NoError(t, err)
		assert.Equal(t, "aws-cn", got)
	})

	for name, info := range map[string]string{
		"名前が違う":      `{"AccountName":"tabp-dev","AccountState":"ACTIVE"}`,
		"ACTIVE でない": `{"AccountName":"tabp-prd","AccountState":"SUSPENDED"}`,
	} {
		t.Run(name+"なら errPrecondition", func(t *testing.T) {
			t.Parallel()

			_, err := memberAccountPartition(o, testClient(world(t, "arn:aws:sts::333333333333:assumed-role/R/a", info)))
			require.ErrorIs(t, err, errPrecondition)
		})
	}

	t.Run("ARN から partition を読めなければ errAWSResponse で、アカウントの情報を読まない", func(t *testing.T) {
		t.Parallel()

		f := world(t, "x", `{"AccountName":"tabp-prd","AccountState":"ACTIVE"}`)
		_, err := memberAccountPartition(o, testClient(f))
		require.ErrorIs(t, err, errAWSResponse)
		assert.NotContains(t, f.ops(), imsAccountInfo)
	})
}

func Test_checkPolicyTargets(t *testing.T) {
	t.Parallel()

	org := organization{members: []memberAccount{{env: "prd", ouPath: []string{"Workloads", "Prod"}}}}
	targetsCall := "organizations list-targets-for-policy --policy-id p-1" + icOrg

	checkWith := func(t *testing.T, targets string, declared []string, accounts map[string]string) (string, []string, bool, error) {
		t.Helper()

		f := icWorld(t)
		f.responses[targetsCall] = ok(targets)

		var out bytes.Buffer

		r := newReport(&out, "x")
		ids, same, err := checkPolicyTargets(&client{aws: f.fn(), region: testRegion, profile: icOrgProfile}, r, org, inspectorPolicyType, "tabp-inspector-scans", declared, accounts)

		return out.String(), ids, same, err
	}

	check := func(t *testing.T, targets string) (string, []string, bool, error) {
		t.Helper()

		return checkWith(t, targets, []string{"Security", "Prod"}, nil)
	}

	const (
		security = `{"TargetId":"ou-r1ab-security","Type":"ORGANIZATIONAL_UNIT","Name":"Security"}`
		prod     = `{"TargetId":"ou-r1ab-prod0000","Type":"ORGANIZATIONAL_UNIT","Name":"Prod"}`
		ous      = security + `,` + prod
		direct   = "管理アカウント"
		directs  = "宣言の Security・Prod・" + direct
	)

	accounts := map[string]string{"mgmt-id": direct}

	t.Run("直に付くアカウントが型 ACCOUNT で一致すれば通し、OU の ID だけを返す", func(t *testing.T) {
		t.Parallel()

		out, ids, same, err := checkWith(t, `{"Targets":[`+ous+`,{"TargetId":"mgmt-id","Type":"ACCOUNT","Name":"tabp-admin"}]}`, []string{"Security", "Prod"}, accounts)
		require.NoError(t, err)
		assert.True(t, same)
		assert.Equal(t, []string{"ou-r1ab-security", "ou-r1ab-prod0000"}, ids)
		assert.Contains(t, out, "✅ tabp-inspector-scans の付け先が、"+directs+"（今: Security・Prod・tabp-admin）")
	})

	for name, tc := range map[string]struct{ targets, now string }{
		"直に付くアカウントが無い":         {`{"Targets":[` + ous + `]}`, "今: Security・Prod"},
		"直に付くアカウントの ID の型が OU": {`{"Targets":[` + ous + `,{"TargetId":"mgmt-id","Type":"ORGANIZATIONAL_UNIT","Name":"x"}]}`, "今: Security・Prod・x（宣言の OU でない ORGANIZATIONAL_UNIT）"},
		"別のアカウントに付く":           {`{"Targets":[` + ous + `,{"TargetId":"other-id","Type":"ACCOUNT","Name":"tabp-dev"}]}`, "今: Security・Prod・tabp-dev（宣言の OU でない ACCOUNT）"},
	} {
		t.Run("直に付くアカウントを宣言して"+name+"なら ❌", func(t *testing.T) {
			t.Parallel()

			out, _, same, err := checkWith(t, tc.targets, []string{"Security", "Prod"}, accounts)
			require.NoError(t, err)
			assert.False(t, same)
			assert.Contains(t, out, "❌ tabp-inspector-scans の付け先が、"+directs+"（"+tc.now+"）")
		})
	}

	t.Run("宣言の OU の ID と付け先の ID が一致すれば、並びが違っても通し、宣言の順に OU の ID を返す", func(t *testing.T) {
		t.Parallel()

		out, ids, same, err := check(t, `{"Targets":[`+prod+`,`+security+`]}`)
		require.NoError(t, err)
		assert.True(t, same)
		assert.Equal(t, []string{"ou-r1ab-security", "ou-r1ab-prod0000"}, ids)
		assert.Contains(t, out, "✅ tabp-inspector-scans の付け先が、宣言の Security・Prod（今: Prod・Security）")
	})

	t.Run("付け先は宣言の OU だけで、宣言に無い OU を足さない", func(t *testing.T) {
		t.Parallel()

		out, ids, same, err := checkWith(t, `{"Targets":[`+prod+`]}`, []string{"Prod"}, nil)
		require.NoError(t, err)
		assert.True(t, same)
		assert.Equal(t, []string{"ou-r1ab-prod0000"}, ids)
		assert.Contains(t, out, "✅ tabp-inspector-scans の付け先が、宣言の Prod（今: Prod）")
	})

	for name, tc := range map[string]struct{ targets, now string }{
		"別の親の下の同じ名前の OU": {
			`{"Targets":[` + security + `,{"TargetId":"ou-r1ab-otherou1","Type":"ORGANIZATIONAL_UNIT","Name":"Prod"}]}`,
			"今: Security・Prod（宣言の OU でない ORGANIZATIONAL_UNIT）",
		},
		"OU と同じ ID を名乗るアカウント": {
			`{"Targets":[` + security + `,{"TargetId":"ou-r1ab-prod0000","Type":"ACCOUNT","Name":"Prod"}]}`,
			"今: Security・Prod（宣言の OU でない ACCOUNT）",
		},
		"宣言の2つと重なる Prod": {
			`{"Targets":[` + ous + `,` + prod + `]}`,
			"今: Security・Prod・Prod",
		},
		"宣言に無い OU が余る": {
			`{"Targets":[` + ous + `,{"TargetId":"ou-r1ab-nonprod0","Type":"ORGANIZATIONAL_UNIT","Name":"NonProd"}]}`,
			"今: Security・Prod・NonProd（宣言の OU でない ORGANIZATIONAL_UNIT）",
		},
		"付け先が空": {`{"Targets":[]}`, "今: なし"},
		"同じ OU への重複": {
			`{"Targets":[` + prod + `,` + prod + `]}`,
			"今: Prod・Prod",
		},
	} {
		t.Run(name+"なら ❌", func(t *testing.T) {
			t.Parallel()

			out, _, same, err := check(t, tc.targets)
			require.NoError(t, err)
			assert.False(t, same)
			assert.Contains(t, out, "❌ tabp-inspector-scans の付け先が、宣言の Security・Prod（"+tc.now+"）")
		})
	}
}

func Test_validateAccounts(t *testing.T) {
	t.Parallel()

	t.Run("12桁の ID と知っている State だけなら通す", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, validateAccounts([]orgAccount{{ID: "111111111111", State: "ACTIVE"}, {ID: "222222222222", State: "SUSPENDED"},
			{ID: "333333333333", State: "PENDING_CLOSURE"}, {ID: "444444444444", State: "CLOSED"}, {ID: "555555555555", State: "PENDING_ACTIVATION"}}))
	})

	for name, tc := range map[string]struct {
		accounts []orgAccount
		msg      string
	}{
		"12桁でない Id":  {[]orgAccount{{ID: "12345", State: "ACTIVE"}}, "12桁でない Id か、知らない State"},
		"State が無い":  {[]orgAccount{{ID: "111111111111"}}, "12桁でない Id か、知らない State"},
		"知らない State": {[]orgAccount{{ID: "111111111111", State: "active"}}, "12桁でない Id か、知らない State"},
		"同じ ID が2回":  {[]orgAccount{{ID: "111111111111", State: "ACTIVE"}, {ID: "111111111111", State: "CLOSED"}}, "同じ ID のアカウントが2回在ります"},
	} {
		t.Run(name+"なら errAWSResponse", func(t *testing.T) {
			t.Parallel()

			err := validateAccounts(tc.accounts)
			require.ErrorIs(t, err, errAWSResponse)
			assert.Contains(t, err.Error(), tc.msg)
		})
	}
}

func Test_readParent(t *testing.T) {
	t.Parallel()

	call := "organizations list-parents --child-id 333333333333"

	read := func(t *testing.T, resp string) (orgParent, error) {
		t.Helper()

		return readParent(testClient(newFakeAWS(t, map[string]awsResult{call: ok(resp)})), "333333333333", "prd")
	}

	for name, resp := range map[string]string{
		"OU":   `{"Parents":[{"Id":"ou-r1ab-prod0000","Type":"ORGANIZATIONAL_UNIT"}]}`,
		"Root": `{"Parents":[{"Id":"r-r1ab","Type":"ROOT"}]}`,
	} {
		t.Run(name+"の親を読む", func(t *testing.T) {
			t.Parallel()

			p, err := read(t, resp)
			require.NoError(t, err)
			assert.NotEmpty(t, p.ID)
		})
	}

	for name, resp := range map[string]string{
		"親が無い":              `{"Parents":[]}`,
		"親が2つ":              `{"Parents":[{"Id":"r-r1ab","Type":"ROOT"},{"Id":"r-r1ab","Type":"ROOT"}]}`,
		"種類が無い":             `{"Parents":[{"Id":"ou-r1ab-prod0000"}]}`,
		"OU の ID が Root の形": `{"Parents":[{"Id":"r-r1ab","Type":"ORGANIZATIONAL_UNIT"}]}`,
		"Root の ID が OU の形": `{"Parents":[{"Id":"ou-r1ab-prod0000","Type":"ROOT"}]}`,
		"OU の ID が短い":       `{"Parents":[{"Id":"ou-sbx","Type":"ORGANIZATIONAL_UNIT"}]}`,
	} {
		t.Run(name+"なら errAWSResponse", func(t *testing.T) {
			t.Parallel()

			_, err := read(t, resp)
			require.ErrorIs(t, err, errAWSResponse)
		})
	}
}

func Test_checkMembersPlaced(t *testing.T) {
	t.Parallel()

	org := organization{members: []memberAccount{{env: "prd", ouPath: []string{"Workloads", "Prod"}}, {env: "dev", ouPath: []string{"Workloads", "NonProd"}}}}
	members := orgMembers{accounts: []orgAccount{{ID: "333333333333"}, {ID: "444444444444"}}, names: map[string]string{"333333333333": "prd", "444444444444": "dev"}}

	placed := func(t *testing.T, f *fakeAWS, m orgMembers, want []string) string {
		t.Helper()

		var out bytes.Buffer

		r := newReport(&out, "x")
		require.NoError(t, checkMembersPlaced(&client{aws: f.fn(), region: testRegion, profile: icOrgProfile}, r, m, org, want))

		return out.String()
	}

	t.Run("範囲のメンバーが宣言の OU の直下なら ✅", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		assert.Equal(t, "# x\n✅ 範囲のメンバーのそれぞれが、宣言の OU の直下に在る\n", placed(t, f, members, []string{"dev", "prd"}))
	})

	t.Run("宣言の OU の下の別の OU に在るか ACTIVE のアカウントが無ければ、env ごとに名指して ❌", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		f.responses["organizations list-parents --child-id 333333333333"+icOrg] = ok(`{"Parents":[{"Id":"ou-r1ab-prodsub0","Type":"ORGANIZATIONAL_UNIT"}]}`)
		m := orgMembers{accounts: members.accounts[:1], names: members.names}
		assert.Contains(t, placed(t, f, m, []string{"dev", "prd"}),
			"❌ 範囲のメンバーのそれぞれが、宣言の OU の直下に在る（dev（ACTIVE のアカウントが無い）・prd（宣言の OU Workloads/Prod の直下に無い））")
	})
}
