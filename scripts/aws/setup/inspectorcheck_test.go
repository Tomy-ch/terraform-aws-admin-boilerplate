package main

import (
	"bytes"
	"encoding/json"
	"path"
	"strings"
	"testing"

	// sample:begin

	"github.com/hashicorp/hcl/v2/hclsyntax"
	// sample:end

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	icOrgProfile = "tabp-org"
	icOrg        = " --profile " + icOrgProfile
	icPoliciesTF = `locals {
	inspector_scan_types               = ["ec2_scanning", "ecr_scanning", "lambda_standard_scanning"]
	inspector_code_unavailable_regions = ["us-east-1"]
	inspector_on                       = true # sample:line
	policy_targets = {
		ec2-defaults    = ["Security", "Workloads"]
		inspector-scans = ["Prod"]
	}
}
`
	icAccountsTF = `locals {
	member_accounts = {
		security = aws_organizations_organizational_unit.top["Security"].id
		prd      = aws_organizations_organizational_unit.workloads["Prod"].id
		dev      = aws_organizations_organizational_unit.workloads["NonProd"].id
	}
}

resource "aws_organizations_account" "this" {
	for_each = local.member_accounts

	lifecycle {
		precondition {
			condition     = can(regex("^[^@\\s]+@[^@\\s]+\\.[^@\\s]+$", local.member_account_emails[each.key]))
			error_message = "x"
		}
	}
}
`
	icAccountsJSON = `{"Accounts":[{"Id":"111111111111","Name":"tabp-admin","State":"ACTIVE"},{"Id":"222222222222","Name":"tabp-security","State":"ACTIVE"},` +
		`{"Id":"333333333333","Name":"tabp-prd","State":"ACTIVE"},{"Id":"444444444444","Name":"tabp-dev","State":"ACTIVE"}]}`
	icStatusCall  = "inspector2 batch-get-account-status --account-ids 222222222222 333333333333 444444444444"
	icMembersCall = "inspector2 list-members"
	icNotFound    = "An error occurred (EffectivePolicyNotFoundException) when calling the DescribeEffectivePolicy operation: no policy"
	// icNoEffective は、policy の当たらないアカウントで describe-effective-policy が成功で返す形（実物の観測）。
	icNoEffective = `{"EffectivePolicy":{"PolicyContent":"{}"}}`
	// icObservedProd は、付け先のメンバーの実効の Inspector の policy の PolicyContent（実物の観測の写し）。
	icObservedProd = `{"inspector":{"enablement":{` +
		`"ec2_scanning":{"enable_in_regions":["ap-northeast-1","us-east-1"],"disable_in_regions":[]},` +
		`"ecr_scanning":{"enable_in_regions":["ap-northeast-1","us-east-1"],"disable_in_regions":[]},` +
		`"lambda_standard_scanning":{"enable_in_regions":["ap-northeast-1","us-east-1"],"disable_in_regions":[],` +
		`"lambda_code_scanning":{"enable_in_regions":["ap-northeast-1","us-east-1"],"disable_in_regions":[]}}}}}`
	icEnabledState = `{"status":"ENABLED"}`
)

func icFiles() map[string]string {
	return map[string]string{
		path.Join(testUsecase, usecaseFile):   inspectorUsecaseTF + usecaseMainTF,
		path.Join(testUsecase, ouFile):        ouMainTF,
		path.Join(testUsecase, accountsFile):  icAccountsTF,
		path.Join(testUsecase, delegatedFile): inspectorDelegatedTF,
		path.Join(testUsecase, policiesFile):  icPoliciesTF,
		abRegionsPath:                         abRegionsTF,
	}
}

// icDoc は、実効の Inspector の policy の文書（演算子を除いた形）。code は Lambda code の有効のリージョン。
func icDoc(t *testing.T, code ...string) string {
	t.Helper()

	scan := func(enable []string) map[string]any {
		return map[string]any{"enable_in_regions": enable, "disable_in_regions": []string{}}
	}
	regions := []string{"ap-northeast-1", "us-east-1"}
	lambda := scan(regions)
	lambda["lambda_code_scanning"] = scan(code)
	doc, err := json.Marshal(map[string]any{"inspector": map[string]any{"enablement": map[string]any{
		"ec2_scanning": scan(regions), "ecr_scanning": scan(regions), "lambda_standard_scanning": lambda,
	}}})
	require.NoError(t, err)

	resp, err := json.Marshal(map[string]any{"EffectivePolicy": map[string]any{"PolicyContent": string(doc)}})
	require.NoError(t, err)

	return string(resp)
}

func icState(id, ec2 string) string {
	return `{"accountId":"` + id + `","state":` + icEnabledState + `,"resourceState":{"ec2":{"status":"` + ec2 + `"},"ecr":` + icEnabledState +
		`,"lambda":` + icEnabledState + `,"lambdaCode":` + icEnabledState + `}}`
}

func icStates(prdEC2 string) string {
	return `{"accounts":[` + icState("222222222222", "ENABLED") + `,` + icState("333333333333", prdEC2) + `,` + icState("444444444444", "DISABLED") + `]}`
}

// sample:begin

// icStoppedStates は、3つのアカウントのすべての scan type が DISABLED で、prd の欄だけを prd の値で上書きした応答。
func icStoppedStates(prd map[string]string) string {
	one := func(id string, over map[string]string) string {
		field := func(k string) string {
			st := "DISABLED"
			if v, ok := over[k]; ok {
				st = v
			}

			return `{"status":"` + st + `"}`
		}

		return `{"accountId":"` + id + `","state":` + icEnabledState + `,"resourceState":{"ec2":` + field("ec2") + `,"ecr":` + field("ecr") +
			`,"lambda":` + field("lambda") + `,"lambdaCode":` + field("lambdaCode") + `}}`
	}

	return `{"accounts":[` + one("222222222222", nil) + `,` + one("333333333333", prd) + `,` + one("444444444444", nil) + `]}`
}

// icStoppedDoc は、止める形の実効の Inspector の policy の文書（Lambda code は提供の在る ap-northeast-1 だけを無効にする）。
func icStoppedDoc(t *testing.T) string {
	t.Helper()

	scan := func(disable []string) map[string]any {
		return map[string]any{"enable_in_regions": []string{}, "disable_in_regions": disable}
	}
	regions := []string{"ap-northeast-1", "us-east-1"}
	lambda := scan(regions)
	lambda["lambda_code_scanning"] = scan([]string{"ap-northeast-1"})
	doc, err := json.Marshal(map[string]any{"inspector": map[string]any{"enablement": map[string]any{
		"ec2_scanning": scan(regions), "ecr_scanning": scan(regions), "lambda_standard_scanning": lambda,
	}}})
	require.NoError(t, err)

	resp, err := json.Marshal(map[string]any{"EffectivePolicy": map[string]any{"PolicyContent": string(doc)}})
	require.NoError(t, err)

	return string(resp)
}

// icStoppedFiles は、切り替え inspector_on を src の行に置き換えた宣言。
func icStoppedFiles(src string) map[string]string {
	return withFile(icFiles(), policiesFile, strings.Replace(icPoliciesTF, "\tinspector_on                       = true # sample:line\n", src, 1))
}

// sample:end

func icEffective(id string) string {
	return "organizations describe-effective-policy --policy-type INSPECTOR_POLICY --target-id " + id + icOrg
}

// icWorld は、inspector-scans が Prod に付き、prd が宣言どおり有効で、ほかのアカウントには実効の policy が無い世界。
func icWorld(t *testing.T) *fakeAWS {
	t.Helper()

	f := newFakeAWS(t, map[string]awsResult{
		"organizations list-accounts" + icOrg:                                                     ok(icAccountsJSON),
		"organizations describe-organization" + icOrg:                                             ok(`{"Organization":{"MasterAccountId":"111111111111"}}`),
		"sts get-caller-identity":                                                                 ok(`{"Account":"222222222222","Arn":"arn:aws:sts::222222222222:assumed-role/ReadOnly/alice"}`),
		"organizations list-roots" + icOrg:                                                        ok(`{"Roots":[{"Id":"r-r1ab","PolicyTypes":[{"Type":"INSPECTOR_POLICY","Status":"ENABLED"}]}]}`),
		"organizations list-policies --filter INSPECTOR_POLICY" + icOrg:                           ok(`{"Policies":[{"Id":"p-1","Name":"tabp-inspector-scans"}]}`),
		"organizations list-targets-for-policy --policy-id p-1" + icOrg:                           ok(`{"Targets":[{"TargetId":"ou-r1ab-prod0000","Type":"ORGANIZATIONAL_UNIT","Name":"Prod"}]}`),
		"organizations list-organizational-units-for-parent --parent-id r-r1ab" + icOrg:           ok(`{"OrganizationalUnits":[{"Id":"ou-r1ab-security","Name":"Security"},{"Id":"ou-r1ab-workload","Name":"Workloads"}]}`),
		"organizations list-organizational-units-for-parent --parent-id ou-r1ab-workload" + icOrg: ok(`{"OrganizationalUnits":[{"Id":"ou-r1ab-prod0000","Name":"Prod"},{"Id":"ou-r1ab-nonprod0","Name":"NonProd"}]}`),
		"organizations list-parents --child-id 222222222222" + icOrg:                              ok(`{"Parents":[{"Id":"ou-r1ab-security","Type":"ORGANIZATIONAL_UNIT"}]}`),
		"organizations list-parents --child-id ou-r1ab-security" + icOrg:                          ok(`{"Parents":[{"Id":"r-r1ab","Type":"ROOT"}]}`),
		"organizations list-parents --child-id 333333333333" + icOrg:                              ok(`{"Parents":[{"Id":"ou-r1ab-prod0000","Type":"ORGANIZATIONAL_UNIT"}]}`),
		"organizations list-parents --child-id 444444444444" + icOrg:                              ok(`{"Parents":[{"Id":"ou-r1ab-nonprod0","Type":"ORGANIZATIONAL_UNIT"}]}`),
		"organizations list-parents --child-id ou-r1ab-nonprod0" + icOrg:                          ok(`{"Parents":[{"Id":"ou-r1ab-workload","Type":"ORGANIZATIONAL_UNIT"}]}`),
		"organizations list-parents --child-id ou-r1ab-workload" + icOrg:                          ok(`{"Parents":[{"Id":"r-r1ab","Type":"ROOT"}]}`),
		"organizations list-parents --child-id ou-r1ab-prod0000" + icOrg:                          ok(`{"Parents":[{"Id":"ou-r1ab-workload","Type":"ORGANIZATIONAL_UNIT"}]}`),
		icEffective("333333333333"):                                                               ok(icDoc(t, "ap-northeast-1")),
		icEffective("222222222222"):                                                               ok(icNoEffective),
		icEffective("444444444444"):                                                               ok(icNoEffective),
		icEffective("111111111111"):                                                               ok(icNoEffective),
		icMembersCall:                                                                             ok(`{"members":[{"accountId":"333333333333","relationshipStatus":"ENABLED"},{"accountId":"444444444444","relationshipStatus":"CREATED"}]}`),
		icStatusCall:                                                                              ok(icStates("ENABLED")),
		"inspector2 describe-organization-configuration":                                          ok(`{"autoEnable":{"ec2":false,"ecr":false}}`),
	})
	f.namedReads = []string{inspectorStatusRead}

	return f
}

func icOptions(t *testing.T, f *fakeAWS, files map[string]string) (options, organization) {
	t.Helper()

	o := testOptionsUC(files)
	o.orgAWS = &client{aws: f.fn(), region: testRegion, profile: icOrgProfile}

	org, err := readOrganization(o.readFile, testUsecase, testProject)
	require.NoError(t, err)

	return o, org
}

func runCheckInspector(t *testing.T, f *fakeAWS, files map[string]string) (string, error) {
	t.Helper()

	o, org := icOptions(t, f, files)

	var out bytes.Buffer

	err := checkInspector(o, namedClient(f, inspectorStatusRead), &out, org)

	return out.String(), err
}

func Test_checkInspector(t *testing.T) {
	t.Parallel()

	t.Run("prd が宣言どおりなら通し、アカウントの ID を出さない", func(t *testing.T) {
		t.Parallel()

		out, err := runCheckInspector(t, icWorld(t), icFiles())
		require.NoError(t, err)
		assert.NotContains(t, out, "❌")
		assert.Contains(t, out, "✅ policy が覆うアカウントが、宣言の prd")
		assert.Contains(t, out, "✅ 範囲のメンバーのそれぞれが、宣言の OU の直下に在る\n")
		assert.Contains(t, out, "✅ Inspector.3（Lambda code）")
		assert.Contains(t, out, "✅ dev（範囲の外）に実効の Inspector の policy が無い")
		assert.Contains(t, out, "prd の us-east-1 の lambdaCode（提供なし。リージョンの例外の記録）: ENABLED")
		assert.Contains(t, out, "dev（範囲の外）: ec2=DISABLED 2")
		assert.NotContains(t, out, "333333333333")
	})

	t.Run("run から起動しても、不合格を errNG で返す", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		f.responses[icEffective("333333333333")] = ok(icDoc(t, "ap-northeast-1", "us-east-1"))
		d := testDeps(f, "", nil)
		d.readFile = readFiles(icFiles())

		var out bytes.Buffer

		err := run([]string{"inspector-check", "-project", testProject, "-region", testRegion, "-usecase", testUsecase, "-org-profile", icOrgProfile}, &out, d)
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out.String(), "❌ prd の実効の Inspector の policy が宣言と一致する")
	})

	t.Run("Root で INSPECTOR_POLICY が ENABLED でなければ errNG で、実効の policy を読まない", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		f.responses["organizations list-roots"+icOrg] = ok(`{"Roots":[{"Id":"r-r1ab","PolicyTypes":[]}]}`)
		out, err := runCheckInspector(t, f, icFiles())
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "❌ Root で INSPECTOR_POLICY が ENABLED（今: 無い）")
		assert.NotContains(t, strings.Join(f.joined(), "\n"), "describe-effective-policy")
	})

	t.Run("宣言の付け先の下にメンバーが無ければ、AWS を呼ばずに errDeclShape", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		files := withFile(icFiles(), accountsFile, strings.Replace(icAccountsTF, `workloads["Prod"]`, `workloads["NonProd"]`, 1))
		_, err := runCheckInspector(t, f, files)
		require.ErrorIs(t, err, errDeclShape)
		assert.Empty(t, f.joined())
	})

	t.Run("宣言が literal でなければ、AWS を呼ばずに errDeclShape", func(t *testing.T) {
		t.Parallel()

		for name, src := range map[string]string{
			"scan type の一覧が式":  strings.Replace(icPoliciesTF, `["ec2_scanning", "ecr_scanning", "lambda_standard_scanning"]`, "var.types", 1),
			"知らない scan type":   strings.Replace(icPoliciesTF, `"ecr_scanning"`, `"ami_scanning"`, 1),
			"引くリージョンが式":        strings.Replace(icPoliciesTF, `["us-east-1"]`, "var.unavailable", 1),
			"付け先が無い":           strings.Replace(icPoliciesTF, `inspector-scans = ["Prod"]`, "", 1),
			"付け先が空":            strings.Replace(icPoliciesTF, `inspector-scans = ["Prod"]`, `inspector-scans = []`, 1),
			"scan type の一覧が無い": strings.Replace(icPoliciesTF, "inspector_scan_types", "x", 1),
		} {
			f := icWorld(t)
			_, err := runCheckInspector(t, f, withFile(icFiles(), policiesFile, src))
			require.ErrorIs(t, err, errDeclShape, name)
			assert.Empty(t, f.joined(), name)
		}
	})

	t.Run("資格情報が委任管理者のアカウントでなければ errPrecondition で、Inspector を読まない", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		f.responses["sts get-caller-identity"] = ok(`{"Account":"333333333333","Arn":"arn:aws:sts::333333333333:assumed-role/ReadOnly/alice"}`)
		_, err := runCheckInspector(t, f, icFiles())
		require.ErrorIs(t, err, errPrecondition)
		assert.NotContains(t, strings.Join(f.ops(), "\n"), "inspector2")
	})

	t.Run("メンバーが宣言の OU の下の別の OU に在れば、範囲と実効の policy は判定し、直下の行だけ ❌", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		f.responses["organizations list-parents --child-id 333333333333"+icOrg] = ok(`{"Parents":[{"Id":"ou-r1ab-prodsub0","Type":"ORGANIZATIONAL_UNIT"}]}`)
		f.responses["organizations list-parents --child-id ou-r1ab-prodsub0"+icOrg] = ok(`{"Parents":[{"Id":"ou-r1ab-prod0000","Type":"ORGANIZATIONAL_UNIT"}]}`)
		out, err := runCheckInspector(t, f, icFiles())
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "✅ policy が覆うアカウントが、宣言の prd（不足 なし、余分 なし）")
		assert.Contains(t, out, "❌ 範囲のメンバーのそれぞれが、宣言の OU の直下に在る（prd（宣言の OU Workloads/Prod の直下に無い））")
		assert.Contains(t, out, "✅ prd の実効の Inspector の policy が宣言と一致する")
		assert.Contains(t, out, "✅ prd が、宣言のリージョン 2 のすべてで委任管理者に関連づく")
		for _, control := range []string{"✅ Inspector.1（EC2）", "✅ Inspector.2（ECR）", "✅ Inspector.4（Lambda standard）", "✅ Inspector.3（Lambda code）"} {
			assert.Contains(t, out, control)
		}
		assert.Equal(t, 1, strings.Count(out, "❌"))
	})

	t.Run("付け先が宣言と違えば errNG", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		f.responses["organizations list-targets-for-policy --policy-id p-1"+icOrg] = ok(`{"Targets":[{"TargetId":"ou-r1ab-nonprod0","Type":"ORGANIZATIONAL_UNIT","Name":"NonProd"}]}`)
		out, err := runCheckInspector(t, f, icFiles())
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "❌ tabp-inspector-scans の付け先が、宣言の Prod（今: NonProd（宣言の OU でない ORGANIZATIONAL_UNIT））")
		assert.NotContains(t, out, "policy が覆うアカウント")
		assert.NotContains(t, strings.Join(f.joined(), "\n"), "describe-effective-policy")
		assert.NotContains(t, strings.Join(f.joined(), "\n"), "list-parents")
	})

	t.Run("正しい OU が揃っていても、管理アカウントへの直の付けが在れば errNG で、実効の policy を読まない", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		f.responses["organizations list-targets-for-policy --policy-id p-1"+icOrg] = ok(`{"Targets":[{"TargetId":"ou-r1ab-prod0000","Type":"ORGANIZATIONAL_UNIT","Name":"Prod"},` +
			`{"TargetId":"` + ec2Mgmt + `","Type":"ACCOUNT","Name":"tabp-admin"}]}`)
		out, err := runCheckInspector(t, f, icFiles())
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "❌ tabp-inspector-scans の付け先が、宣言の Prod（今: Prod・tabp-admin（宣言の OU でない ACCOUNT））")
		assert.NotContains(t, strings.Join(f.joined(), "\n"), "describe-effective-policy")
	})

	t.Run("付け先の OU の下に宣言に無いアカウントが居れば errNG で、余分を名指す", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		f.responses["organizations list-parents --child-id 444444444444"+icOrg] = ok(`{"Parents":[{"Id":"ou-r1ab-prod0000","Type":"ORGANIZATIONAL_UNIT"}]}`)
		f.responses[icEffective("444444444444")] = ok(icDoc(t, "ap-northeast-1"))
		out, err := runCheckInspector(t, f, icFiles())
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "❌ policy が覆うアカウントが、宣言の prd（不足 なし、余分 dev）")
		assert.NotContains(t, out, "Inspector.1")
		assert.NotContains(t, out, "prd の実効の Inspector の policy")
		assert.NotContains(t, out, "委任管理者に関連づく")
		assert.Contains(t, out, "❌ dev（範囲の外）に実効の Inspector の policy が無い")
		assert.NotContains(t, strings.Join(f.joined(), "\n"), "describe-effective-policy --policy-type INSPECTOR_POLICY --target-id 333333333333")
	})

	t.Run("宣言のメンバーのアカウントが ACTIVE でなければ、範囲のアカウントの行を判定せずに errNG", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		f.responses["organizations list-accounts"+icOrg] = ok(strings.Replace(icAccountsJSON, `"Name":"tabp-prd","State":"ACTIVE"`, `"Name":"tabp-prd","State":"SUSPENDED"`, 1))
		f.responses["inspector2 batch-get-account-status --account-ids 222222222222 444444444444"] =
			ok(`{"accounts":[` + icState("222222222222", "ENABLED") + `,` + icState("444444444444", "ENABLED") + `]}`)
		f.responses[icEffective("111111111111")] = ok(icDoc(t, "ap-northeast-1"))
		out, err := runCheckInspector(t, f, icFiles())
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "❌ policy が覆うアカウントが、宣言の prd（不足 prd、余分 なし）")
		assert.NotContains(t, out, "Inspector.")
		assert.Contains(t, out, "❌ 管理アカウントに実効の Inspector の policy が無い")
		assert.Contains(t, out, "✅ dev（範囲の外）に実効の Inspector の policy が無い")
	})

	t.Run("宣言のメンバーの名前でないアカウントを env と取り違えない", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		f.responses["organizations list-accounts"+icOrg] = ok(strings.Replace(icAccountsJSON, `"Name":"tabp-prd"`, `"Name":"prd"`, 1))
		out, err := runCheckInspector(t, f, icFiles())
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "（不足 prd、余分 宣言に無いアカウント prd）")
	})

	t.Run("祖先が Root に着かなければ errAWSResponse", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		f.responses["organizations list-parents --child-id ou-r1ab-workload"+icOrg] = ok(`{"Parents":[{"Id":"ou-r1ab-nonprod0","Type":"ORGANIZATIONAL_UNIT"}]}`)
		_, err := runCheckInspector(t, f, icFiles())
		require.ErrorIs(t, err, errAWSResponse)
	})

	t.Run("範囲のアカウントの実効の policy が宣言と違えば、その行だけ errNG", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		f.responses[icEffective("333333333333")] = ok(icDoc(t, "ap-northeast-1", "us-east-1"))
		out, err := runCheckInspector(t, f, icFiles())
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "❌ prd の実効の Inspector の policy が宣言と一致する（lambda_standard_scanning.lambda_code_scanning の有効のリージョンに不足 なし・余分 us-east-1）")
		assert.Equal(t, 1, strings.Count(out, "❌"))
	})

	t.Run("範囲のアカウントに実効の policy が無ければ errNG", func(t *testing.T) {
		t.Parallel()

		for name, res := range map[string]awsResult{"NotFound": fail(t, icNotFound), "key の無い object": ok(icNoEffective)} {
			f := icWorld(t)
			f.responses[icEffective("333333333333")] = res
			out, err := runCheckInspector(t, f, icFiles())
			require.ErrorIs(t, err, errNG, name)
			assert.Contains(t, out, "❌ prd の実効の Inspector の policy が宣言と一致する（今: 無い）", name)
		}
	})

	t.Run("範囲の外と管理アカウントが NotFound でも、無いと読んで通す", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		for _, id := range []string{"222222222222", "444444444444", "111111111111"} {
			f.responses[icEffective(id)] = fail(t, icNotFound)
		}

		out, err := runCheckInspector(t, f, icFiles())
		require.NoError(t, err)
		assert.Contains(t, out, "✅ dev（範囲の外）に実効の Inspector の policy が無い")
		assert.Contains(t, out, "✅ 管理アカウントに実効の Inspector の policy が無い")
	})

	t.Run("範囲の外のアカウントか管理アカウントに実効の policy が在れば errNG", func(t *testing.T) {
		t.Parallel()

		for id, line := range map[string]string{
			"444444444444": "❌ dev（範囲の外）に実効の Inspector の policy が無い",
			"111111111111": "❌ 管理アカウントに実効の Inspector の policy が無い",
		} {
			f := icWorld(t)
			f.responses[icEffective(id)] = ok(icDoc(t, "ap-northeast-1"))
			out, err := runCheckInspector(t, f, icFiles())
			require.ErrorIs(t, err, errNG)
			assert.Contains(t, out, line)
		}
	})

	t.Run("実効の policy の読み取りが「無い」以外で失敗すれば、その失敗で止まる", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		f.responses[icEffective("444444444444")] = fail(t, "An error occurred (AccessDeniedException) when calling the DescribeEffectivePolicy operation: denied")
		_, err := runCheckInspector(t, f, icFiles())
		require.ErrorIs(t, err, errAWSFailed)
	})

	t.Run("範囲のメンバーが委任管理者に関連づいていなければ errNG で、リージョンを出す", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		f.responses[icMembersCall] = ok(`{"members":[{"accountId":"333333333333","relationshipStatus":"CREATED"}]}`)
		out, err := runCheckInspector(t, f, icFiles())
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "❌ prd が、宣言のリージョン 2 のすべてで委任管理者に関連づく（欠け: ap-northeast-1・us-east-1）")
	})

	t.Run("関連づいていない範囲のメンバーが在れば、状態を読まずに errNG で返し、読めない状態で止まらない", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		f.responses[icMembersCall] = ok(`{"members":[{"accountId":"333333333333","relationshipStatus":"CREATED"}]}`)
		f.responses[icStatusCall] = ok(`{"accounts":[` + icState("222222222222", "ENABLED") + `,` + icState("444444444444", "ENABLED") +
			`],"failedAccounts":[{"accountId":"333333333333","errorCode":"ACCESS_DENIED","errorMessage":"x"}]}`)
		out, err := runCheckInspector(t, f, icFiles())
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "# 範囲のアカウントの関連づけか委任管理者の指定が宣言どおりでないので、scan type の状態は読まない")
		assert.NotContains(t, out, "Inspector.1")
		assert.NotContains(t, f.ops(), "inspector2 batch-get-account-status")
		assert.Equal(t, 1, strings.Count(out, "❌"))
		assert.Contains(t, out, "❌ prd が、宣言のリージョン 2 のすべてで委任管理者に関連づく（欠け: ap-northeast-1・us-east-1）")
	})

	t.Run("範囲のアカウントの EC2 が無効なら Inspector.1 だけ errNG", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		f.responses[icStatusCall] = ok(icStates("DISABLED"))
		out, err := runCheckInspector(t, f, icFiles())
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "❌ Inspector.1（EC2）")
		assert.Contains(t, out, "  有効でない: prd: ap-northeast-1=DISABLED・us-east-1=DISABLED")
		assert.Contains(t, out, "✅ Inspector.2（ECR）")
		assert.Equal(t, 1, strings.Count(out, "❌"))
	})

	t.Run("範囲の外のアカウントが無効でも errNG にしない", func(t *testing.T) {
		t.Parallel()

		out, err := runCheckInspector(t, icWorld(t), icFiles())
		require.NoError(t, err)
		assert.Contains(t, out, "dev（範囲の外）")
	})

	t.Run("範囲のアカウントの状態がアカウントごとの失敗なら、判定せずに errAWSResponse", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		f.responses[icStatusCall] = ok(`{"accounts":[` + icState("222222222222", "ENABLED") + `,` + icState("444444444444", "ENABLED") +
			`],"failedAccounts":[{"accountId":"333333333333","errorCode":"ACCESS_DENIED","errorMessage":"x"}]}`)
		out, err := runCheckInspector(t, f, icFiles())
		require.ErrorIs(t, err, errAWSResponse)
		assert.NotContains(t, out, "Inspector.1")
	})
	// sample:begin

	t.Run("止める形の宣言で、実効の policy が止める形で範囲が DISABLED なら通す", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		f.responses[icEffective("333333333333")] = ok(icStoppedDoc(t))
		f.responses[icStatusCall] = ok(icStoppedStates(nil))
		out, err := runCheckInspector(t, f, icStoppedFiles("\tinspector_on = false\n"))
		require.NoError(t, err)
		assert.NotContains(t, out, "❌")
		assert.Contains(t, out, "✅ prd の実効の Inspector の policy が宣言と一致する")
		assert.Contains(t, out, "✅ Inspector.2（ECR）: 範囲のアカウントのすべてが、宣言のリージョンのすべてで DISABLED（止める形）")
	})

	t.Run("止める形の宣言で、実効の policy と状態が有効のままなら errNG", func(t *testing.T) {
		t.Parallel()

		out, err := runCheckInspector(t, icWorld(t), icStoppedFiles("\tinspector_on = false\n"))
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "❌ prd の実効の Inspector の policy が宣言と一致する")
	})

	t.Run("止める形の宣言で、実効の policy が止める形でも ECR が有効のままなら errNG", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		f.responses[icEffective("333333333333")] = ok(icStoppedDoc(t))
		f.responses[icStatusCall] = ok(icStoppedStates(map[string]string{"ecr": "ENABLED"}))
		out, err := runCheckInspector(t, f, icStoppedFiles("\tinspector_on = false\n"))
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "✅ prd の実効の Inspector の policy が宣言と一致する")
		assert.Contains(t, out, "❌ Inspector.2（ECR）")
		assert.Equal(t, 1, strings.Count(out, "❌"))
	})

	t.Run("切り替えを bool の literal として読めなければ、AWS を呼ばずに errDeclShape", func(t *testing.T) {
		t.Parallel()

		for name, src := range map[string]string{
			"無い":  "",
			"式":   "\tinspector_on = 1 == 2\n",
			"文字列": "\tinspector_on = \"false\"\n",
			"変数":  "\tinspector_on = var.on\n",
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()

				f := icWorld(t)
				_, err := runCheckInspector(t, f, icStoppedFiles(src))
				require.ErrorIs(t, err, errDeclShape)
				assert.Empty(t, f.joined())
			})
		}
	})
	// sample:end
}

func Test_readInspectorDecl(t *testing.T) {
	t.Parallel()

	t.Run("scan type と Lambda code、引くリージョン、付け先、委任先を読む", func(t *testing.T) {
		t.Parallel()

		d, err := readInspectorDecl(testOptionsUC(icFiles()))
		require.NoError(t, err)
		assert.Equal(t, []inspectorScan{inspectorScanKinds["ec2_scanning"], inspectorScanKinds["ecr_scanning"], inspectorScanKinds["lambda_standard_scanning"], inspectorCodeScan}, d.scans)
		assert.Equal(t, []string{"us-east-1"}, d.unavailable)
		assert.Equal(t, []string{"Prod"}, d.targets)
		assert.Equal(t, "security", d.shape.env)
	})

	t.Run("lambda_standard_scanning が無ければ Lambda code も読まない", func(t *testing.T) {
		t.Parallel()

		files := withFile(icFiles(), policiesFile, strings.Replace(icPoliciesTF, `, "lambda_standard_scanning"]`, `]`, 1))
		d, err := readInspectorDecl(testOptionsUC(files))
		require.NoError(t, err)
		assert.NotContains(t, d.scans, inspectorCodeScan)
	})

	t.Run("引くリージョンが空でも読む", func(t *testing.T) {
		t.Parallel()

		files := withFile(icFiles(), policiesFile, strings.Replace(icPoliciesTF, `["us-east-1"]`, `[]`, 1))
		d, err := readInspectorDecl(testOptionsUC(files))
		require.NoError(t, err)
		assert.Empty(t, d.unavailable)
	})

	t.Run("policies.tf が無ければ失敗する", func(t *testing.T) {
		t.Parallel()

		files := icFiles()
		delete(files, path.Join(testUsecase, policiesFile))
		_, err := readInspectorDecl(testOptionsUC(files))
		require.Error(t, err)
	})
}

func Test_inspectorDecl_scansIn(t *testing.T) {
	t.Parallel()

	d := inspectorDecl{scans: []inspectorScan{inspectorScanKinds["ec2_scanning"], inspectorCodeScan}, unavailable: []string{"us-east-1"}}
	regions := []string{"ap-northeast-1", "us-east-1"}

	t.Run("提供の在るリージョンでは Lambda code を含める", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, d.scans, d.scansIn("ap-northeast-1", regions))
	})

	t.Run("提供の無いリージョンでは Lambda code を除く", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []inspectorScan{inspectorScanKinds["ec2_scanning"]}, d.scansIn("us-east-1", regions))
	})
}

func Test_inspectorDecl_wantRegions(t *testing.T) {
	t.Parallel()

	d := inspectorDecl{unavailable: []string{"us-east-1"}}
	regions := []string{"ap-northeast-1", "us-east-1"}

	t.Run("Lambda code のほかは集合のすべて", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, regions, d.wantRegions(inspectorScanKinds["ecr_scanning"], regions))
	})

	t.Run("Lambda code は提供の無いリージョンを引き、元の並びを変えない", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"ap-northeast-1"}, d.wantRegions(inspectorCodeScan, regions))
		assert.Equal(t, []string{"ap-northeast-1", "us-east-1"}, regions)
	})
}

func Test_readInspectorEffective(t *testing.T) {
	t.Parallel()

	call := "organizations describe-effective-policy --policy-type INSPECTOR_POLICY --target-id 333333333333"

	t.Run("scan type と Lambda code の一覧を読む", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{call: ok(icDoc(t, "ap-northeast-1"))})
		e, found, err := readInspectorEffective(testClient(f), "333333333333", "prd")
		require.NoError(t, err)
		assert.True(t, found)
		assert.Equal(t, []string{"ap-northeast-1"}, e.enable[codeScanKey])
		assert.Equal(t, []string{"ap-northeast-1", "us-east-1"}, e.enable["ec2_scanning"])
		assert.Empty(t, e.disable["ecr_scanning"])
	})

	t.Run("lambda_code_scanning が lambda_standard_scanning の外に在れば、別の scan type として読む", func(t *testing.T) {
		t.Parallel()

		content := `{"inspector":{"enablement":{"ec2_scanning":{"enable_in_regions":[],"disable_in_regions":[],"lambda_code_scanning":{"enable_in_regions":["a"],"disable_in_regions":[]}}}}}`
		resp, err := json.Marshal(map[string]any{"EffectivePolicy": map[string]any{"PolicyContent": content}})
		require.NoError(t, err)

		f := newFakeAWS(t, map[string]awsResult{call: ok(string(resp))})
		e, _, err := readInspectorEffective(testClient(f), "333333333333", "prd")
		require.NoError(t, err)
		assert.Equal(t, []string{"a"}, e.enable["ec2_scanning.lambda_code_scanning"])
		assert.NotContains(t, e.enable, codeScanKey)
	})

	t.Run("実物の形を読み、Lambda code を lambda_standard_scanning の下から読む", func(t *testing.T) {
		t.Parallel()

		resp, err := json.Marshal(map[string]any{"EffectivePolicy": map[string]any{"PolicyContent": icObservedProd}})
		require.NoError(t, err)

		f := newFakeAWS(t, map[string]awsResult{call: ok(string(resp))})
		e, found, err := readInspectorEffective(testClient(f), "333333333333", "prd")
		require.NoError(t, err)
		assert.True(t, found)

		both := []string{"ap-northeast-1", "us-east-1"}
		assert.Equal(t, map[string][]string{"ec2_scanning": both, "ecr_scanning": both, "lambda_standard_scanning": both, codeScanKey: both}, e.enable)
		assert.Equal(t, map[string][]string{"ec2_scanning": {}, "ecr_scanning": {}, "lambda_standard_scanning": {}, codeScanKey: {}}, e.disable)
	})

	t.Run("PolicyContent が key の無い object なら、成功の応答でも無いと読む", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{call: ok(icNoEffective)})
		e, found, err := readInspectorEffective(testClient(f), "333333333333", "prd")
		require.NoError(t, err)
		assert.False(t, found)
		assert.Empty(t, e.enable)
	})

	t.Run("読めない形の誤りと AWS の失敗の誤りに、対象の名前を出し、ID を出さない", func(t *testing.T) {
		t.Parallel()

		for name, c := range map[string]struct {
			res  awsResult
			want error
		}{
			"PolicyContent の形": {ok(`{"EffectivePolicy":{"PolicyContent":"{\"ec2\":{}}"}}`), errAWSResponse},
			"応答の本体の型":          {ok(`{"EffectivePolicy":{"PolicyContent":{"inspector":{}}}}`), errAWSResponse},
			"本文に ID が在る AWS の失敗": {
				fail(t, "An error occurred (TargetNotFoundException) when calling the DescribeEffectivePolicy operation: You specified a target 333333333333 that doesn't exist."),
				errAWSFailed,
			},
		} {
			f := newFakeAWS(t, map[string]awsResult{call: c.res})
			_, _, err := readInspectorEffective(testClient(f), "333333333333", "prd")
			require.ErrorIs(t, err, c.want, name)
			assert.Contains(t, err.Error(), "describe-effective-policy（prd）", name)
			assert.NotContains(t, err.Error(), "333333333333", name)
		}
	})

	t.Run("EffectivePolicyNotFoundException なら無いと読む", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{call: fail(t, icNotFound)})
		_, found, err := readInspectorEffective(testClient(f), "333333333333", "prd")
		require.NoError(t, err)
		assert.False(t, found)
	})

	t.Run("ほかの失敗は無いと読まずに errAWSFailed", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{call: fail(t, "An error occurred (TargetNotFoundException) when calling the DescribeEffectivePolicy operation: x")})
		_, _, err := readInspectorEffective(testClient(f), "333333333333", "prd")
		require.ErrorIs(t, err, errAWSFailed)
	})

	for name, content := range map[string]string{
		"JSON でない":                          `{not`,
		"空の文字列":                             ``,
		"null":                              `null`,
		"object でない JSON":                   `[]`,
		"inspector が null":                  `{"inspector":null}`,
		"inspector が無い":                     `{"ec2":{}}`,
		"一覧が演算子の object":                    `{"inspector":{"enablement":{"ec2_scanning":{"enable_in_regions":{"@@assign":["us-east-1"]},"disable_in_regions":[]}}}}`,
		"disable_in_regions が無い":            `{"inspector":{"enablement":{"ec2_scanning":{"enable_in_regions":["us-east-1"]}}}}`,
		"lambda_code_scanning が object でない": `{"inspector":{"enablement":{"lambda_standard_scanning":{"enable_in_regions":[],"disable_in_regions":[],"lambda_code_scanning":[]}}}}`,
	} {
		t.Run(name+"なら errAWSResponse", func(t *testing.T) {
			t.Parallel()

			resp, err := json.Marshal(map[string]any{"EffectivePolicy": map[string]any{"PolicyContent": content}})
			require.NoError(t, err)

			f := newFakeAWS(t, map[string]awsResult{call: ok(string(resp))})
			_, _, err = readInspectorEffective(testClient(f), "333333333333", "prd")
			require.ErrorIs(t, err, errAWSResponse)
		})
	}
}

func Test_inspectorEffective_add(t *testing.T) {
	t.Parallel()

	t.Run("2つの一覧を読む", func(t *testing.T) {
		t.Parallel()

		e := inspectorEffective{enable: map[string][]string{}, disable: map[string][]string{}}
		require.NoError(t, e.add("ec2_scanning", map[string]json.RawMessage{"enable_in_regions": json.RawMessage(`["a"]`), "disable_in_regions": json.RawMessage(`[]`)}))
		assert.Equal(t, []string{"a"}, e.enable["ec2_scanning"])
		assert.Equal(t, []string{}, e.disable["ec2_scanning"])
	})

	t.Run("null の一覧は errAWSResponse", func(t *testing.T) {
		t.Parallel()

		e := inspectorEffective{enable: map[string][]string{}, disable: map[string][]string{}}
		err := e.add("ec2_scanning", map[string]json.RawMessage{"enable_in_regions": json.RawMessage(`null`), "disable_in_regions": json.RawMessage(`[]`)})
		require.ErrorIs(t, err, errAWSResponse)
	})
}

func Test_inspectorEffective_matches(t *testing.T) {
	t.Parallel()

	d := inspectorDecl{scans: []inspectorScan{inspectorScanKinds["ec2_scanning"], inspectorCodeScan}, unavailable: []string{"us-east-1"}}
	regions := []string{"ap-northeast-1", "us-east-1"}
	good := func() inspectorEffective {
		return inspectorEffective{
			enable:  map[string][]string{"ec2_scanning": {"us-east-1", "ap-northeast-1"}, codeScanKey: {"ap-northeast-1"}},
			disable: map[string][]string{"ec2_scanning": {}, codeScanKey: {}},
		}
	}

	t.Run("集合として一致すれば通す", func(t *testing.T) {
		t.Parallel()

		same, diff := good().matches(d, regions)
		assert.True(t, same)
		assert.Empty(t, diff)
	})

	t.Run("scan type が多ければ通さない", func(t *testing.T) {
		t.Parallel()

		e := good()
		e.enable["ami_scanning"] = regions
		same, diff := e.matches(d, regions)
		assert.False(t, same)
		assert.Contains(t, diff, "ami_scanning")
	})

	t.Run("有効のリージョンが足りなければ通さない", func(t *testing.T) {
		t.Parallel()

		e := good()
		e.enable["ec2_scanning"] = []string{"ap-northeast-1"}
		same, diff := e.matches(d, regions)
		assert.False(t, same)
		assert.Equal(t, "ec2_scanning の有効のリージョンに不足 us-east-1・余分 なし", diff)
	})

	t.Run("無効の一覧が空でなければ通さない", func(t *testing.T) {
		t.Parallel()

		e := good()
		e.disable[codeScanKey] = []string{"us-east-1"}
		same, diff := e.matches(d, regions)
		assert.False(t, same)
		assert.Equal(t, codeScanKey+" の無効のリージョンに us-east-1", diff)
	})
	// sample:begin

	stopped := func() inspectorEffective {
		return inspectorEffective{
			enable:  map[string][]string{"ec2_scanning": {}, codeScanKey: {}},
			disable: map[string][]string{"ec2_scanning": {"us-east-1", "ap-northeast-1"}, codeScanKey: {"ap-northeast-1"}},
		}
	}
	off := d
	off.off = true

	t.Run("止める形の宣言では、有効が空で無効が宣言と集合として一致すれば通す", func(t *testing.T) {
		t.Parallel()

		same, diff := stopped().matches(off, regions)
		assert.True(t, same)
		assert.Empty(t, diff)
	})

	t.Run("止める形の宣言で、点検の間の形の文書を通さない", func(t *testing.T) {
		t.Parallel()

		same, diff := good().matches(off, regions)
		assert.False(t, same)
		assert.Equal(t, "ec2_scanning の無効のリージョンに不足 ap-northeast-1・us-east-1・余分 なし、ec2_scanning の有効のリージョンに us-east-1・ap-northeast-1、"+
			codeScanKey+" の無効のリージョンに不足 ap-northeast-1・余分 なし、"+codeScanKey+" の有効のリージョンに ap-northeast-1", diff)
	})

	t.Run("止める形の宣言で、有効の一覧だけが空でなければ通さない", func(t *testing.T) {
		t.Parallel()

		e := stopped()
		e.enable["ec2_scanning"] = []string{"us-east-1"}
		same, diff := e.matches(off, regions)
		assert.False(t, same)
		assert.Equal(t, "ec2_scanning の有効のリージョンに us-east-1", diff)
	})

	t.Run("点検の間の形の宣言で、止める形の文書を通さない", func(t *testing.T) {
		t.Parallel()

		same, _ := stopped().matches(d, regions)
		assert.False(t, same)
	})

	t.Run("止める形の宣言で、無効のリージョンに提供の無いリージョンが余れば通さない", func(t *testing.T) {
		t.Parallel()

		e := stopped()
		e.disable[codeScanKey] = regions
		same, diff := e.matches(off, regions)
		assert.False(t, same)
		assert.Equal(t, codeScanKey+" の無効のリージョンに不足 なし・余分 us-east-1", diff)
	})
	// sample:end
}

func Test_readInspectorStates(t *testing.T) {
	t.Parallel()

	ids := []string{"222222222222", "333333333333", "444444444444"}
	read := func(t *testing.T, resp string, scans []inspectorScan) (map[string]inspectorAccountState, error) {
		t.Helper()

		f := newFakeAWS(t, map[string]awsResult{icStatusCall: ok(resp)})

		return readInspectorStates(namedClient(f, inspectorStatusRead), "ap-northeast-1", ids, scans)
	}

	t.Run("アカウントごとの状態と失敗を読む", func(t *testing.T) {
		t.Parallel()

		got, err := read(t, `{"accounts":[`+icState("222222222222", "ENABLED")+`,`+icState("333333333333", "DISABLED")+
			`],"failedAccounts":[{"accountId":"444444444444","errorCode":"ACCESS_DENIED"}]}`, []inspectorScan{inspectorScanKinds["ec2_scanning"]})
		require.NoError(t, err)
		assert.Equal(t, "DISABLED", got["333333333333"].status["ec2"])
		assert.Equal(t, "ACCESS_DENIED", got["444444444444"].failed)
	})

	t.Run("要る scan type の外の欄は、無くても読む", func(t *testing.T) {
		t.Parallel()

		state := `{"accountId":"%s","resourceState":{"ec2":{"status":"ENABLED"}}}`
		var parts []string
		for _, id := range ids {
			parts = append(parts, strings.Replace(state, "%s", id, 1))
		}

		got, err := read(t, `{"accounts":[`+strings.Join(parts, ",")+`]}`, []inspectorScan{inspectorScanKinds["ec2_scanning"]})
		require.NoError(t, err)
		assert.Empty(t, got["222222222222"].status["lambdaCode"])
	})

	for name, resp := range map[string]string{
		"accounts が無い":        `{}`,
		"アカウントが欠ける":           `{"accounts":[` + icState("222222222222", "ENABLED") + `]}`,
		"同じアカウントが2回":          `{"accounts":[` + icState("222222222222", "ENABLED") + `,` + icState("222222222222", "ENABLED") + `]}`,
		"要求していないアカウント":        `{"accounts":[` + icState("555555555555", "ENABLED") + `]}`,
		"知らない状態の値":            `{"accounts":[` + icState("222222222222", "UNKNOWN") + `,` + icState("333333333333", "ENABLED") + `,` + icState("444444444444", "ENABLED") + `]}`,
		"要る欄が無い":              `{"accounts":[{"accountId":"222222222222","resourceState":{}},` + icState("333333333333", "ENABLED") + `,` + icState("444444444444", "ENABLED") + `]}`,
		"失敗の行に errorCode が無い": `{"accounts":[` + icState("222222222222", "ENABLED") + `,` + icState("333333333333", "ENABLED") + `],"failedAccounts":[{"accountId":"444444444444"}]}`,
	} {
		t.Run(name+"なら errAWSResponse", func(t *testing.T) {
			t.Parallel()

			_, err := read(t, resp, []inspectorScan{inspectorScanKinds["ec2_scanning"]})
			require.ErrorIs(t, err, errAWSResponse)
		})
	}

	t.Run("名指ししていない client からは起動しない", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{icStatusCall: ok(icStates("ENABLED"))})
		_, err := readInspectorStates(testClient(f), "ap-northeast-1", ids, nil)
		require.ErrorIs(t, err, errNotAllowed)
		assert.Empty(t, f.joined())
	})
}

func Test_readInspectorMembers(t *testing.T) {
	t.Parallel()

	t.Run("メンバーの関連づけを読む", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{icMembersCall: ok(`{"members":[{"accountId":"333333333333","relationshipStatus":"ENABLED"}]}`)})
		got, err := readInspectorMembers(testClient(f), "ap-northeast-1")
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"333333333333": "ENABLED"}, got)
	})

	for name, resp := range map[string]string{"members が無い": `{}`, "状態が無い": `{"members":[{"accountId":"333333333333"}]}`} {
		t.Run(name+"なら errAWSResponse", func(t *testing.T) {
			t.Parallel()

			f := newFakeAWS(t, map[string]awsResult{icMembersCall: ok(resp)})
			_, err := readInspectorMembers(testClient(f), "ap-northeast-1")
			require.ErrorIs(t, err, errAWSResponse)
		})
	}
}

func Test_readInspectorWorld(t *testing.T) {
	t.Parallel()

	decl := func(t *testing.T) inspectorDecl {
		t.Helper()

		d, err := readInspectorDecl(testOptionsUC(icFiles()))
		require.NoError(t, err)

		return d
	}

	t.Run("管理アカウントを除くアカウントを env の名前で読む", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		o, org := icOptions(t, f, icFiles())
		w, err := readInspectorWorld(o, testClient(f), decl(t), org)
		require.NoError(t, err)
		assert.Equal(t, []string{"222222222222", "333333333333", "444444444444"}, w.ids())
		assert.Equal(t, "prd", w.names["333333333333"])
		assert.Equal(t, "111111111111", w.management)
		assert.Equal(t, []string{"ap-northeast-1", "us-east-1"}, w.regions)
	})

	t.Run("管理アカウントのほかに ACTIVE のアカウントが無ければ errAWSResponse", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		f.responses["organizations list-accounts"+icOrg] = ok(`{"Accounts":[{"Id":"111111111111","Name":"tabp-admin","State":"ACTIVE"},{"Id":"222222222222","Name":"tabp-security","State":"SUSPENDED"}]}`)
		o, org := icOptions(t, f, icFiles())
		_, err := readInspectorWorld(o, testClient(f), decl(t), org)
		require.ErrorIs(t, err, errAWSResponse)
	})

	t.Run("資格情報の partition に宣言の集合が無ければ errDeclShape", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		f.responses["sts get-caller-identity"] = ok(`{"Account":"222222222222","Arn":"arn:aws-cn:sts::222222222222:assumed-role/ReadOnly/alice"}`)
		o, org := icOptions(t, f, icFiles())
		_, err := readInspectorWorld(o, testClient(f), decl(t), org)
		require.ErrorIs(t, err, errDeclShape)
	})
}

func Test_checkInspectorAssociation(t *testing.T) {
	t.Parallel()

	t.Run("範囲の委任管理者本人は、関連づけではなく委任管理者の指定で見る", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		f.responses[inspectorListAdmins+icOrg] = ok(inspectorAdminJSON)
		o, _ := icOptions(t, f, icFiles())
		d := inspectorDecl{shape: inspectorShape{env: "security"}}
		world := inspectorOrg{orgMembers: orgMembers{accounts: []orgAccount{{ID: "222222222222"}}, names: map[string]string{"222222222222": "security"}}, regions: []string{"ap-northeast-1"}}

		var out bytes.Buffer

		r := newReport(&out, "x")
		associated, err := checkInspectorAssociation(o, testClient(f), r, d, world, map[string]bool{"222222222222": true})
		require.NoError(t, err)
		assert.True(t, associated)
		assert.Contains(t, out.String(), "✅ security が、宣言のリージョン 1 のすべてで Inspector の委任管理者に指定されている")
	})

	t.Run("委任管理者の指定が別のアカウントなら ❌", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		f.responses[inspectorListAdmins+icOrg] = ok(`{"delegatedAdminAccounts":[{"accountId":"333333333333","status":"ENABLED"}]}`)
		o, _ := icOptions(t, f, icFiles())
		d := inspectorDecl{shape: inspectorShape{env: "security"}}
		world := inspectorOrg{orgMembers: orgMembers{accounts: []orgAccount{{ID: "222222222222"}}, names: map[string]string{"222222222222": "security"}}, regions: []string{"ap-northeast-1"}}

		var out bytes.Buffer

		r := newReport(&out, "x")
		associated, err := checkInspectorAssociation(o, testClient(f), r, d, world, map[string]bool{"222222222222": true})
		require.NoError(t, err)
		assert.False(t, associated)
		assert.Contains(t, out.String(), "❌ security が")
	})
}

func Test_checkInspectorStates(t *testing.T) {
	t.Parallel()

	t.Run("Lambda code は提供の在るリージョンだけで判定する", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		d, err := readInspectorDecl(testOptionsUC(icFiles()))
		require.NoError(t, err)

		world := inspectorOrg{orgMembers: orgMembers{accounts: []orgAccount{{ID: "222222222222"}, {ID: "333333333333"}, {ID: "444444444444"}},
			names: map[string]string{"222222222222": "security", "333333333333": "prd", "444444444444": "dev"}}, regions: []string{"ap-northeast-1", "us-east-1"}}

		var out bytes.Buffer

		r := newReport(&out, "x")
		require.NoError(t, checkInspectorStates(namedClient(f, inspectorStatusRead), &out, r, d, world, map[string]bool{"333333333333": true}))
		assert.Equal(t, 4, strings.Count(out.String(), "✅"))
		assert.Contains(t, out.String(), "security（範囲の外）")
	})
	// sample:begin

	stoppedWorld := func(t *testing.T, prd map[string]string) (*fakeAWS, inspectorDecl, inspectorOrg) {
		t.Helper()

		f := icWorld(t)
		f.responses[icStatusCall] = ok(icStoppedStates(prd))
		d, err := readInspectorDecl(testOptionsUC(icFiles()))
		require.NoError(t, err)

		d.off = true
		world := inspectorOrg{orgMembers: orgMembers{accounts: []orgAccount{{ID: "222222222222"}, {ID: "333333333333"}, {ID: "444444444444"}},
			names: map[string]string{"222222222222": "security", "333333333333": "prd", "444444444444": "dev"}}, regions: []string{"ap-northeast-1", "us-east-1"}}

		return f, d, world
	}

	t.Run("止める形の宣言では、範囲のアカウントのすべてが DISABLED なら通す", func(t *testing.T) {
		t.Parallel()

		f, d, world := stoppedWorld(t, nil)

		var out bytes.Buffer

		r := newReport(&out, "x")
		require.NoError(t, checkInspectorStates(namedClient(f, inspectorStatusRead), &out, r, d, world, map[string]bool{"333333333333": true}))
		assert.Equal(t, 4, strings.Count(out.String(), "✅"))
		assert.Contains(t, out.String(), "DISABLED（止める形）")
	})

	t.Run("止める形の宣言で、ENABLED のままのアカウントを止まっていないと判定する", func(t *testing.T) {
		t.Parallel()

		f, d, world := stoppedWorld(t, map[string]string{"ec2": "ENABLED", "ecr": "ENABLED", "lambda": "ENABLED", "lambdaCode": "ENABLED"})

		var out bytes.Buffer

		r := newReport(&out, "x")
		require.ErrorIs(t, checkInspectorStates(namedClient(f, inspectorStatusRead), &out, r, d, world, map[string]bool{"333333333333": true}), errNG)
		assert.Equal(t, 4, strings.Count(out.String(), "❌"))
		assert.Contains(t, out.String(), "止まっていない: prd: ap-northeast-1=ENABLED")
	})

	t.Run("止める形の宣言で、ECR だけが有効のままなら ECR の行だけを止まっていないと判定する", func(t *testing.T) {
		t.Parallel()

		f, d, world := stoppedWorld(t, map[string]string{"ecr": "ENABLED"})

		var out bytes.Buffer

		r := newReport(&out, "x")
		require.ErrorIs(t, checkInspectorStates(namedClient(f, inspectorStatusRead), &out, r, d, world, map[string]bool{"333333333333": true}), errNG)
		assert.Equal(t, 1, strings.Count(out.String(), "❌"))
		assert.Contains(t, out.String(), "❌ Inspector.2（ECR）: 範囲のアカウントのすべてが、宣言のリージョンのすべてで DISABLED（止める形）\n  止まっていない: prd: ap-northeast-1=ENABLED・us-east-1=ENABLED\n")
	})

	t.Run("止める形の宣言で、Lambda code だけが有効のままなら Lambda code の行だけを、提供の在るリージョンで判定する", func(t *testing.T) {
		t.Parallel()

		f, d, world := stoppedWorld(t, map[string]string{"lambdaCode": "ENABLED"})

		var out bytes.Buffer

		r := newReport(&out, "x")
		require.ErrorIs(t, checkInspectorStates(namedClient(f, inspectorStatusRead), &out, r, d, world, map[string]bool{"333333333333": true}), errNG)
		assert.Equal(t, 1, strings.Count(out.String(), "❌"))
		assert.Contains(t, out.String(), "❌ Inspector.3（Lambda code）: 範囲のアカウントのすべてが、宣言のリージョンのすべてで DISABLED（止める形）\n  止まっていない: prd: ap-northeast-1=ENABLED\n")
	})

	t.Run("止める形の宣言で、止める途中の DISABLING を止まったと判定しない", func(t *testing.T) {
		t.Parallel()

		f, d, world := stoppedWorld(t, map[string]string{"ec2": "DISABLING"})

		var out bytes.Buffer

		r := newReport(&out, "x")
		require.ErrorIs(t, checkInspectorStates(namedClient(f, inspectorStatusRead), &out, r, d, world, map[string]bool{"333333333333": true}), errNG)
		assert.Contains(t, out.String(), "止まっていない: prd: ap-northeast-1=DISABLING・us-east-1=DISABLING")
	})
	// sample:end
}

// sample:begin

func Test_readInspectorOff(t *testing.T) {
	t.Parallel()

	body := func(t *testing.T, src string) *hclsyntax.Body {
		t.Helper()

		b, err := parseFile(func(string) ([]byte, error) { return []byte(src), nil }, "policies.tf")
		require.NoError(t, err)

		return b
	}

	t.Run("false を止める形と読む", func(t *testing.T) {
		t.Parallel()

		off, err := readInspectorOff(body(t, "locals {\n  inspector_on = false\n}\n"))
		require.NoError(t, err)
		assert.True(t, off)
	})

	t.Run("true を点検の間の形と読む", func(t *testing.T) {
		t.Parallel()

		off, err := readInspectorOff(body(t, "locals {\n  inspector_on = true\n}\n"))
		require.NoError(t, err)
		assert.False(t, off)
	})

	t.Run("inspector_on を読み、ほかの名前の切り替えを読まない", func(t *testing.T) {
		t.Parallel()

		_, err := readInspectorOff(body(t, "locals {\n  guardduty_on = false\n}\n"))
		require.ErrorIs(t, err, errDeclShape)
		assert.Contains(t, err.Error(), "inspector_on")
	})
}

func Test_readSampleSwitch(t *testing.T) {
	t.Parallel()

	body := func(t *testing.T, src string) *hclsyntax.Body {
		t.Helper()

		b, err := parseFile(func(string) ([]byte, error) { return []byte(src), nil }, "x.tf")
		require.NoError(t, err)

		return b
	}

	t.Run("名指した切り替えの bool の literal を読む", func(t *testing.T) {
		t.Parallel()

		for src, want := range map[string]bool{
			"locals {\n  x_on = true\n  y_on = false\n}\n": true,
			"locals {\n  x_on = false\n  y_on = true\n}\n": false,
		} {
			got, err := readSampleSwitch(body(t, src), "x_on")
			require.NoError(t, err)
			assert.Equal(t, want, got)
		}
	})

	t.Run("読めない宣言では有効とも止める形とも読まず、名前を出して errDeclShape", func(t *testing.T) {
		t.Parallel()

		for name, src := range map[string]string{
			"無い":            "locals {\n  y_on = true\n}\n",
			"2つ在る":          "locals {\n  x_on = true\n}\nlocals {\n  x_on = false\n}\n",
			"文字列":           "locals {\n  x_on = \"false\"\n}\n",
			"literal でない":   "locals {\n  x_on = var.x\n}\n",
			"local の参照":     "locals {\n  x_on = local.y\n}\n",
			"bool の式":       "locals {\n  x_on = (1 == 1)\n}\n",
			"括弧の無い bool の式": "locals {\n  x_on = 1 == 2\n}\n",
			"否定":            "locals {\n  x_on = !true\n}\n",
			"数":             "locals {\n  x_on = 0\n}\n",
			"null":          "locals {\n  x_on = null\n}\n",
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()

				_, err := readSampleSwitch(body(t, src), "x_on")
				require.ErrorIs(t, err, errDeclShape)
				assert.Contains(t, err.Error(), "x_on")
			})
		}
	})
}

// sample:end

func Test_summarizeStates(t *testing.T) {
	t.Parallel()

	d := inspectorDecl{scans: []inspectorScan{inspectorScanKinds["ec2_scanning"]}}
	world := inspectorOrg{regions: []string{"a", "b", "c"}}
	states := map[string]map[string]inspectorAccountState{
		"a": {"1": {status: map[string]string{"ec2": "ENABLED"}}},
		"b": {"1": {status: map[string]string{"ec2": "DISABLED"}}},
		"c": {"1": {failed: "ACCESS_DENIED"}},
	}

	t.Run("状態の値ごとの数と、読めないリージョンの数をまとめる", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "ec2=ENABLED 1・DISABLED 1・読めない（ACCESS_DENIED）1", summarizeStates(d, world, states, "1"))
	})

	t.Run("何も読めなければ「なし」", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "なし", summarizeStates(d, world, map[string]map[string]inspectorAccountState{}, "1"))
	})
}

func Test_inspectorEffective_scanDiffs(t *testing.T) {
	t.Parallel()

	d := inspectorDecl{scans: []inspectorScan{inspectorScanKinds["ec2_scanning"]}}
	regions := []string{"ap-northeast-1", "us-east-1"}
	scan := inspectorScanKinds["ec2_scanning"]

	t.Run("有効のリージョンが宣言と一致し、無効の一覧が空なら違いを返さない", func(t *testing.T) {
		t.Parallel()

		e := inspectorEffective{enable: map[string][]string{"ec2_scanning": {"us-east-1", "ap-northeast-1"}}, disable: map[string][]string{}}
		assert.Empty(t, e.scanDiffs(d, scan, regions))
	})

	t.Run("有効のリージョンの不足と、無効の一覧を違いとして返す", func(t *testing.T) {
		t.Parallel()

		e := inspectorEffective{enable: map[string][]string{"ec2_scanning": {"ap-northeast-1"}}, disable: map[string][]string{"ec2_scanning": {"us-east-1"}}}
		assert.Equal(t, []string{"ec2_scanning の有効のリージョンに不足 us-east-1・余分 なし", "ec2_scanning の無効のリージョンに us-east-1"}, e.scanDiffs(d, scan, regions))
	})
}

func Test_inspectorAccountStatus_state(t *testing.T) {
	t.Parallel()

	status := func(t *testing.T, raw string) inspectorAccountStatus {
		t.Helper()

		var a inspectorAccountStatus
		require.NoError(t, json.Unmarshal([]byte(raw), &a))

		return a
	}

	scans := []inspectorScan{inspectorScanKinds["ec2_scanning"]}

	t.Run("欄ごとの状態を返す", func(t *testing.T) {
		t.Parallel()

		got, err := status(t, icState("222222222222", "DISABLED")).state(scans, "w: ")
		require.NoError(t, err)
		assert.Equal(t, "DISABLED", got.status["ec2"])
		assert.Equal(t, "ENABLED", got.status["lambdaCode"])
	})

	t.Run("要る欄の状態が無ければ errAWSResponse を返す", func(t *testing.T) {
		t.Parallel()

		_, err := status(t, `{"accountId":"1","resourceState":{"ecr":{"status":"ENABLED"}}}`).state(scans, "w: ")
		require.ErrorIs(t, err, errAWSResponse)
		assert.Contains(t, err.Error(), "w: resourceState に ec2 の状態がありません")
	})

	t.Run("知らない値の状態があれば errAWSResponse を返す", func(t *testing.T) {
		t.Parallel()

		_, err := status(t, `{"accountId":"1","resourceState":{"ec2":{"status":"ENABLED"},"ecr":{"status":"WHAT"}}}`).state(scans, "w: ")
		require.ErrorIs(t, err, errAWSResponse)
	})
}

// icTestWorld は、security・prd・dev の3つのアカウントと2つのリージョンの inspectorOrg。
func icTestWorld() inspectorOrg {
	return inspectorOrg{orgMembers: orgMembers{accounts: []orgAccount{{ID: "222222222222"}, {ID: "333333333333"}, {ID: "444444444444"}},
		names: map[string]string{"222222222222": "security", "333333333333": "prd", "444444444444": "dev"}}, regions: []string{"ap-northeast-1", "us-east-1"}}
}

func Test_checkInspectorEffectives(t *testing.T) {
	t.Parallel()

	inScope := map[string]bool{"333333333333": true}

	t.Run("範囲の外のアカウントは実効の policy が無いことを、範囲のアカウントは宣言との一致を行にする", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		o, _ := icOptions(t, f, icFiles())
		d, err := readInspectorDecl(testOptionsUC(icFiles()))
		require.NoError(t, err)

		var out bytes.Buffer

		require.NoError(t, checkInspectorEffectives(o, newReport(&out, "x"), d, icTestWorld(), inScope, true))
		assert.Contains(t, out.String(), "✅ security（範囲の外）に実効の Inspector の policy が無い")
		assert.Contains(t, out.String(), "✅ dev（範囲の外）に実効の Inspector の policy が無い")
		assert.Contains(t, out.String(), "prd の実効の Inspector の policy が宣言と一致する")
	})

	t.Run("範囲が宣言と違えば、範囲のアカウントの policy を読まない", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		o, _ := icOptions(t, f, icFiles())

		var out bytes.Buffer

		require.NoError(t, checkInspectorEffectives(o, newReport(&out, "x"), inspectorDecl{}, icTestWorld(), inScope, false))
		assert.NotContains(t, out.String(), "prd")
		assert.NotContains(t, strings.Join(f.joined(), "\n"), "333333333333")
	})
}

func Test_readInspectorRegionStates(t *testing.T) {
	t.Parallel()

	d := inspectorDecl{scans: []inspectorScan{inspectorScanKinds["ec2_scanning"]}}

	t.Run("リージョンごとにアカウントの状態を読む", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		got, err := readInspectorRegionStates(namedClient(f, inspectorStatusRead), d, icTestWorld(), map[string]bool{"333333333333": true})
		require.NoError(t, err)
		assert.Len(t, got, 2)
		assert.Equal(t, "DISABLED", got["us-east-1"]["444444444444"].status["ec2"])
	})

	t.Run("範囲のアカウントの状態が読めなければ errAWSResponse を返す", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		f.responses[icStatusCall] = ok(`{"accounts":[` + icState("222222222222", "ENABLED") + `,` + icState("444444444444", "ENABLED") +
			`],"failedAccounts":[{"accountId":"333333333333","errorCode":"ACCESS_DENIED"}]}`)
		_, err := readInspectorRegionStates(namedClient(f, inspectorStatusRead), d, icTestWorld(), map[string]bool{"333333333333": true})
		require.ErrorIs(t, err, errAWSResponse)
	})
}

// icTestStates は、prd の ec2 が ap-northeast-1 で ENABLED、us-east-1 で DISABLED の状態。
func icTestStates() map[string]map[string]inspectorAccountState {
	return map[string]map[string]inspectorAccountState{
		"ap-northeast-1": {"333333333333": {status: map[string]string{"ec2": "ENABLED"}}},
		"us-east-1":      {"333333333333": {status: map[string]string{"ec2": "DISABLED"}}},
	}
}

func Test_inspectorScanLacks(t *testing.T) {
	t.Parallel()

	scan := inspectorScanKinds["ec2_scanning"]
	d := inspectorDecl{scans: []inspectorScan{scan}}

	t.Run("範囲のアカウントの宣言どおりでないリージョンを名前ごとに返す", func(t *testing.T) {
		t.Parallel()

		got := inspectorScanLacks(d, icTestWorld(), map[string]bool{"333333333333": true}, icTestStates(), scan)
		assert.Equal(t, []string{"prd: us-east-1=DISABLED"}, got)
	})

	t.Run("範囲の外のアカウントは見ない", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, inspectorScanLacks(d, icTestWorld(), map[string]bool{}, icTestStates(), scan))
	})
}

func Test_inspectorScanOff(t *testing.T) {
	t.Parallel()

	scan := inspectorScanKinds["ec2_scanning"]

	t.Run("ENABLED でないリージョンを <リージョン>=<状態> で返す", func(t *testing.T) {
		t.Parallel()

		got := inspectorScanOff("ENABLED", scan, []string{"ap-northeast-1", "us-east-1", "eu-west-1"}, icTestStates(), "333333333333")
		assert.Equal(t, []string{"us-east-1=DISABLED", "eu-west-1="}, got)
	})

	t.Run("want が DISABLED なら、DISABLED でないリージョンを返す", func(t *testing.T) {
		t.Parallel()

		got := inspectorScanOff("DISABLED", scan, []string{"ap-northeast-1", "us-east-1", "eu-west-1"}, icTestStates(), "333333333333")
		assert.Equal(t, []string{"ap-northeast-1=ENABLED", "eu-west-1="}, got)
	})
}

func Test_judgeInspectorScan(t *testing.T) {
	t.Parallel()

	scan := inspectorScan{control: "Inspector.1"}

	t.Run("欠けが無ければ ✅ の1行だけを出す", func(t *testing.T) {
		t.Parallel()

		var out bytes.Buffer

		r := newReport(&out, "x")
		judgeInspectorScan(r, &out, scan, nil)
		assert.Zero(t, r.ngs)
		assert.Contains(t, out.String(), "✅ Inspector.1: 範囲のアカウントのすべてが、宣言のリージョンのすべてで ENABLED")
	})

	t.Run("欠けがあれば ❌ にして内訳を出す", func(t *testing.T) {
		t.Parallel()

		var out bytes.Buffer

		r := newReport(&out, "x")
		judgeInspectorScan(r, &out, scan, []string{"prd: us-east-1=DISABLED"})
		assert.Equal(t, 1, r.ngs)
		assert.Contains(t, out.String(), "  有効でない: prd: us-east-1=DISABLED\n")
	})
}

// sample:begin

func Test_judgeInspectorScanStopped(t *testing.T) {
	t.Parallel()

	scan := inspectorScan{control: "Inspector.1"}

	t.Run("欠けが無ければ、止める形の ✅ の1行だけを出す", func(t *testing.T) {
		t.Parallel()

		var out bytes.Buffer

		r := newReport(&out, "x")
		judgeInspectorScanStopped(r, &out, scan, nil)
		assert.Zero(t, r.ngs)
		assert.Contains(t, out.String(), "✅ Inspector.1: 範囲のアカウントのすべてが、宣言のリージョンのすべてで DISABLED（止める形）")
		assert.NotContains(t, out.String(), "止まっていない")
	})

	t.Run("欠けがあれば ❌ にして、止まっていない内訳を出す", func(t *testing.T) {
		t.Parallel()

		var out bytes.Buffer

		r := newReport(&out, "x")
		judgeInspectorScanStopped(r, &out, scan, []string{"prd: us-east-1=ENABLED"})
		assert.Equal(t, 1, r.ngs)
		assert.Contains(t, out.String(), "  止まっていない: prd: us-east-1=ENABLED\n")
	})
}

// sample:end

func Test_printUnavailableCodeScans(t *testing.T) {
	t.Parallel()

	t.Run("提供の無いリージョンの範囲のアカウントの欄を、無ければ「欄が無い」として出す", func(t *testing.T) {
		t.Parallel()

		var out bytes.Buffer

		states := map[string]map[string]inspectorAccountState{"us-east-1": {"333333333333": {status: map[string]string{inspectorCodeScan.field: "DISABLED"}}}}
		printUnavailableCodeScans(&out, inspectorDecl{unavailable: []string{"us-east-1", "eu-west-1"}}, icTestWorld(), map[string]bool{"333333333333": true, "444444444444": true}, states)
		assert.Equal(t, "  prd の us-east-1 の "+inspectorCodeScan.field+"（提供なし。リージョンの例外の記録）: DISABLED\n"+
			"  dev の us-east-1 の "+inspectorCodeScan.field+"（提供なし。リージョンの例外の記録）: 欄が無い\n", out.String())
	})
}

func Test_inspectorUnassociated(t *testing.T) {
	t.Parallel()

	t.Run("関連づいていない範囲のメンバーのリージョンを返す", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		o, _ := icOptions(t, f, icFiles())
		got, err := inspectorUnassociated(o, testClient(f), icTestWorld(), map[string]bool{"333333333333": true, "444444444444": true}, "222222222222")
		require.NoError(t, err)
		assert.Equal(t, map[string][]string{"444444444444": {"ap-northeast-1", "us-east-1"}}, got)
	})

	t.Run("範囲の委任管理者の指定が別のアカウントなら、委任管理者のリージョンを返す", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		f.responses[inspectorListAdmins+icOrg] = ok(`{"delegatedAdminAccounts":[{"accountId":"333333333333","status":"ENABLED"}]}`)
		o, _ := icOptions(t, f, icFiles())
		got, err := inspectorUnassociated(o, testClient(f), icTestWorld(), map[string]bool{"222222222222": true}, "222222222222")
		require.NoError(t, err)
		assert.Equal(t, map[string][]string{"222222222222": {"ap-northeast-1", "us-east-1"}}, got)
	})
}

func Test_unassociatedMembers(t *testing.T) {
	t.Parallel()

	t.Run("範囲の、委任管理者の外の、関連づけが ENABLED でないアカウントを返す", func(t *testing.T) {
		t.Parallel()

		members := map[string]string{"333333333333": "ENABLED", "444444444444": "CREATED"}
		got := unassociatedMembers(icTestWorld(), map[string]bool{"222222222222": true, "333333333333": true, "444444444444": true}, "222222222222", members)
		assert.Equal(t, []string{"444444444444"}, got)
	})
}

func Test_inspectorAdminDelegated(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		resp string
		want bool
	}{
		"指定が本人だけで ENABLED なら true": {inspectorAdminJSON, true},
		"指定が別のアカウントなら false":       {`{"delegatedAdminAccounts":[{"accountId":"333333333333","status":"ENABLED"}]}`, false},
		"指定が ENABLED でなければ false":  {`{"delegatedAdminAccounts":[{"accountId":"222222222222","status":"DISABLE_IN_PROGRESS"}]}`, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := icWorld(t)
			f.responses[inspectorListAdmins+icOrg] = ok(tc.resp)
			o, _ := icOptions(t, f, icFiles())
			got, err := inspectorAdminDelegated(o, "ap-northeast-1", "222222222222")
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func Test_summarizeScanStates(t *testing.T) {
	t.Parallel()

	scan := inspectorScanKinds["ec2_scanning"]

	t.Run("状態の値ごとのリージョンの数をまとめる", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, "ec2=ENABLED 1・DISABLED 1", summarizeScanStates(scan, []string{"ap-northeast-1", "us-east-1"}, icTestStates(), "333333333333"))
	})

	t.Run("どのリージョンでも状態が無ければ空を返す", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, summarizeScanStates(scan, []string{"ap-northeast-1"}, icTestStates(), "444444444444"))
	})
}

func Test_checkInspectorTargets(t *testing.T) {
	t.Parallel()

	t.Run("Root で ENABLED で付け先が宣言どおりなら、付け先の ID と真を返す", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		o, org := icOptions(t, f, icFiles())
		d, err := readInspectorDecl(testOptionsUC(icFiles()))
		require.NoError(t, err)

		var out bytes.Buffer

		ids, ok, err := checkInspectorTargets(o, newReport(&out, "x"), org, d)
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, []string{"ou-r1ab-prod0000"}, ids)
	})

	t.Run("Root で ENABLED でなければ、付け先を読まずに偽を返す", func(t *testing.T) {
		t.Parallel()

		f := icWorld(t)
		f.responses["organizations list-roots"+icOrg] = ok(`{"Roots":[{"Id":"r-r1ab","PolicyTypes":[]}]}`)
		o, org := icOptions(t, f, icFiles())
		d, err := readInspectorDecl(testOptionsUC(icFiles()))
		require.NoError(t, err)

		var out bytes.Buffer

		r := newReport(&out, "x")
		_, ok, err := checkInspectorTargets(o, r, org, d)
		require.NoError(t, err)
		assert.False(t, ok)
		assert.Equal(t, 1, r.ngs)
		assert.NotContains(t, strings.Join(f.joined(), "\n"), "list-policies")
	})
}
