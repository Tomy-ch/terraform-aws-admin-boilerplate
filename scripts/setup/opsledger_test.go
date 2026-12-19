package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	oplBucket    = "tabp-log-archive-ops-ledger-" + auditLA + "-" + testRegion + "-an"
	oplAlias     = "alias/tabp-log-archive-ops-ledger"
	oplAliasARN  = "arn:aws:kms:" + testRegion + ":" + auditLA + ":" + oplAlias
	oplKeyARN    = "arn:aws:kms:" + testRegion + ":" + auditLA + ":key/1111"
	oplDescribe  = "kms describe-key --key-id " + oplAliasARN
	oplKeyPolicy = "kms get-key-policy --key-id " + oplKeyARN + " --policy-name default"
	oplLock      = "s3api get-object-lock-configuration --bucket " + oplBucket
	oplIDs       = `{"security":"333333333333","log-archive":"` + auditLA + `","dev":"444444444444","stg":"555555555555","prd":"666666666666","sandbox":"777777777777"}`
)

// oplIDs の sandbox は対応表に残るが、宣言の ops_envs に無いので Key Policy は名指さない。
var oplRoots = []string{
	"arn:aws:iam::" + auditAdmin + ":root", "arn:aws:iam::333333333333:root", "arn:aws:iam::444444444444:root",
	"arn:aws:iam::555555555555:root", "arn:aws:iam::666666666666:root",
}

const oplEnvsTF = "locals {\nops_envs = [\"admin\", \"security\", \"log-archive\", \"dev\", \"stg\", \"prd\"]\n}\n"

func oplWiredRootTF(envs string, attrs ...string) string {
	return envs + oplRootTF(append(attrs, `writers = { for e in local.ops_envs : e => {} }`, `readers = { for e in local.ops_envs : e => [] }`)...)
}

func oplRootTF(attrs ...string) string {
	return "module \"ops_ledger\" {\nsource = \"../../usecases/ops-ledger\"\n" + strings.Join(attrs, "\n") + "\n}\n"
}

func oplFiles() map[string]string {
	return map[string]string{path.Join(testUsecase, auditRootFile): oplGoodRoot}
}

func oplOptions(root string) options {
	o := testOptions()
	o.usecase = testUsecase
	o.readFile = readFiles(map[string]string{path.Join(testUsecase, auditRootFile): root})

	return o
}

func oplPolicy(t *testing.T, statements ...map[string]any) awsResult {
	t.Helper()

	doc, err := json.Marshal(map[string]any{"Version": "2012-10-17", "Statement": statements})
	require.NoError(t, err)

	b, err := json.Marshal(map[string]string{"Policy": string(doc), "PolicyName": "default"})
	require.NoError(t, err)

	return ok(string(b))
}

func oplDescriber(principals any) map[string]any {
	return map[string]any{
		"Sid": opsLedgerDescribeSid, "Effect": "Allow", "Principal": map[string]any{"AWS": principals},
		"Action": "kms:DescribeKey", "Resource": "*", "Condition": map[string]any{"StringEquals": map[string]any{"kms:RequestAlias": oplAlias}},
	}
}

func oplResponses(t *testing.T) map[string]awsResult {
	t.Helper()

	return map[string]awsResult{
		callerIdentity:  callerOf(auditLA),
		describeOrg:     orgOf(auditOrgID),
		accountIDsParam: accountIDsOf(t, oplIDs),
		oplDescribe:     ok(`{"KeyMetadata":{"Arn":"` + oplKeyARN + `","KeyState":"Enabled"}}`),
		oplKeyPolicy:    oplPolicy(t, map[string]any{"Sid": "AccountKeyAdministration", "Effect": "Allow"}, oplDescriber(oplRoots)),
		oplLock:         ok(goodObjectLock),
	}
}

func runOpsLedgerStage2(t *testing.T, root string, responses map[string]awsResult) (string, error) {
	t.Helper()

	var out bytes.Buffer

	err := checkOpsLedgerStage2(oplOptions(root), testClient(newFakeAWS(t, responses)), &out)

	return out.String(), err
}

var oplGoodRoot = oplWiredRootTF(oplEnvsTF, `project = "tabp"`, `retention_days = 365`)

func Test_opsLedgerNamesOf(t *testing.T) {
	t.Parallel()

	t.Run("記録の Bucket と鍵の alias の名前を、log-archive のアカウントと region から組む", func(t *testing.T) {
		t.Parallel()

		got := opsLedgerNamesOf(testProject, testRegion, auditCaller{account: auditLA, partition: "aws"})
		assert.Equal(t, opsLedgerNames{
			bucket: oplBucket, alias: oplAlias, aliasARN: oplAliasARN,
			keyARNPrefix: "arn:aws:kms:" + testRegion + ":" + auditLA + ":key/",
		}, got)
	})
}

func Test_readOpsLedgerDays(t *testing.T) {
	t.Parallel()

	t.Run("module ops_ledger の retention_days の字面を読む", func(t *testing.T) {
		t.Parallel()

		got, err := readOpsLedgerDays(oplOptions(oplGoodRoot))
		require.NoError(t, err)
		assert.Equal(t, 365, got)
	})

	cases := map[string]string{
		"module が無い":             "locals {}\n",
		"module が2つ":             oplGoodRoot + oplGoodRoot,
		"project が -project と違う": oplRootTF(`project = "other"`, `retention_days = 365`),
		"retention_days が数でない":   oplRootTF(`project = "tabp"`, `retention_days = "365"`),
		"retention_days が整数でない":  oplRootTF(`project = "tabp"`, `retention_days = 365.5`),
		"retention_days が0":      oplRootTF(`project = "tabp"`, `retention_days = 0`),
		"retention_days が上限を超える": oplRootTF(`project = "tabp"`, `retention_days = 36501`),
		"retention_days が字面でない式": oplRootTF(`project = "tabp"`, `retention_days = local.days`),
	}
	for name, root := range cases {
		t.Run(name+"なら誤り", func(t *testing.T) {
			t.Parallel()

			_, err := readOpsLedgerDays(oplOptions(root))
			require.ErrorIs(t, err, errDeclShape)
		})
	}

	for _, days := range []int{1, 36500} {
		t.Run(fmt.Sprintf("許す端の %d 日を読む", days), func(t *testing.T) {
			t.Parallel()

			got, err := readOpsLedgerDays(oplOptions(oplRootTF(`project = "tabp"`, fmt.Sprintf("retention_days = %d", days))))
			require.NoError(t, err)
			assert.Equal(t, days, got)
		})
	}
}

func Test_checkOpsLedgerStage2(t *testing.T) {
	t.Parallel()

	t.Run("鍵と Key Policy と保持がそろえば通す", func(t *testing.T) {
		t.Parallel()

		out, err := runOpsLedgerStage2(t, oplGoodRoot, oplResponses(t))
		require.NoError(t, err)
		assert.Contains(t, out, "# log-archive の ops-ledger（identity root の段2 の前の確認）")
		assert.NotContains(t, out, "❌")
		assert.Equal(t, 5, strings.Count(out, "✅"))
		assert.NotContains(t, out, "333333333333", "アカウントの ID を出さない")
	})

	t.Run("alias が無ければ NG で、Key Policy を読まずに保持を確かめる", func(t *testing.T) {
		t.Parallel()

		r := oplResponses(t)
		r[oplDescribe] = fail(t, "An error occurred (NotFoundException) when calling the DescribeKey operation")
		delete(r, oplKeyPolicy)

		out, err := runOpsLedgerStage2(t, oplGoodRoot, r)
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "❌ 記録の鍵の alias")
		assert.Contains(t, out, "❌ Key Policy の CrossAccountDescribeKey の文（鍵を引けないので確かめていません）")
		assert.Contains(t, out, "✅ 既定の保持の mode が COMPLIANCE")
	})

	t.Run("鍵が Enabled でなければ NG", func(t *testing.T) {
		t.Parallel()

		r := oplResponses(t)
		r[oplDescribe] = ok(`{"KeyMetadata":{"Arn":"` + oplKeyARN + `","KeyState":"Disabled"}}`)

		out, err := runOpsLedgerStage2(t, oplGoodRoot, r)
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "❌ 記録の鍵の alias")
	})

	t.Run("alias が別のアカウントの鍵を指せば NG で、Key Policy を読まない", func(t *testing.T) {
		t.Parallel()

		r := oplResponses(t)
		r[oplDescribe] = ok(`{"KeyMetadata":{"Arn":"arn:aws:kms:` + testRegion + `:333333333333:key/1111","KeyState":"Enabled"}}`)
		delete(r, oplKeyPolicy)

		_, err := runOpsLedgerStage2(t, oplGoodRoot, r)
		require.ErrorIs(t, err, errNG)
	})

	t.Run("対応表に残る宣言の外の env（sandbox）の root を鍵が名指せば NG", func(t *testing.T) {
		t.Parallel()

		responses := oplResponses(t)
		responses[oplKeyPolicy] = oplPolicy(t, oplDescriber(append([]string{"arn:aws:iam::777777777777:root"}, oplRoots...)))
		out, err := runOpsLedgerStage2(t, oplGoodRoot, responses)
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "❌ Key Policy の CrossAccountDescribeKey の文が、local ops_envs の log-archive のほかの 5 つの env")
	})

	for name, aliasMissing := range map[string]bool{"": false, "（alias も無い）": true} {
		t.Run("宣言の env が対応表に無ければ、見出しも項目も出さずに errPrecondition"+name, func(t *testing.T) {
			t.Parallel()

			responses := oplResponses(t)
			responses[accountIDsParam] = accountIDsOf(t, `{"security":"333333333333","log-archive":"`+auditLA+`","dev":"444444444444"}`)
			// 対応表の欠けは KMS を読む前に止めるので、Key Policy の応答を置かない（読めば fake が落とす）。
			delete(responses, oplKeyPolicy)
			if aliasMissing {
				responses[oplDescribe] = fail(t, "An error occurred (NotFoundException) when calling the DescribeKey operation")
			}
			out, err := runOpsLedgerStage2(t, oplGoodRoot, responses)
			require.ErrorIs(t, err, errPrecondition)
			assert.NotContains(t, out, "# log-archive の ops-ledger")
			assert.NotContains(t, out, "✅")
			assert.NotContains(t, out, "❌")
		})
	}

	t.Run("保持の日数が宣言と違えば NG", func(t *testing.T) {
		t.Parallel()

		out, err := runOpsLedgerStage2(t, oplWiredRootTF(oplEnvsTF, `project = "tabp"`, `retention_days = 400`), oplResponses(t))
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "❌ 既定の保持が 400 日")
	})

	t.Run("資格情報が対応表の log-archive でなければ errPrecondition", func(t *testing.T) {
		t.Parallel()

		r := oplResponses(t)
		r[callerIdentity] = callerOf("333333333333")

		_, err := runOpsLedgerStage2(t, oplGoodRoot, r)
		require.ErrorIs(t, err, errPrecondition)
	})

	t.Run("宣言が読めなければ aws を呼ぶ前に誤り", func(t *testing.T) {
		t.Parallel()

		_, err := runOpsLedgerStage2(t, "locals {}\n", nil)
		require.ErrorIs(t, err, errDeclShape)
	})

	t.Run("main.tf が無ければ errHCL で、aws を呼ばない", func(t *testing.T) {
		t.Parallel()

		o := oplOptions(oplGoodRoot)
		o.readFile = readFiles(map[string]string{})
		err := checkOpsLedgerStage2(o, testClient(newFakeAWS(t, nil)), &bytes.Buffer{})
		require.ErrorIs(t, err, errHCL)
	})

	t.Run("main.tf の構文が壊れていれば errHCL で、aws を呼ばない", func(t *testing.T) {
		t.Parallel()

		_, err := runOpsLedgerStage2(t, "module \"ops_ledger\" {\n", nil)
		require.ErrorIs(t, err, errHCL)
	})

	t.Run("get-key-policy の失敗は errAWSFailed", func(t *testing.T) {
		t.Parallel()

		r := oplResponses(t)
		r[oplKeyPolicy] = fail(t, "An error occurred (AccessDeniedException) when calling the GetKeyPolicy operation")
		delete(r, oplLock)

		_, err := runOpsLedgerStage2(t, oplGoodRoot, r)
		require.ErrorIs(t, err, errAWSFailed)
	})

	t.Run("Key Policy が JSON でなければ errAWSResponse", func(t *testing.T) {
		t.Parallel()

		r := oplResponses(t)
		r[oplKeyPolicy] = ok(`{"Policy":"not json","PolicyName":"default"}`)
		delete(r, oplLock)

		_, err := runOpsLedgerStage2(t, oplGoodRoot, r)
		require.ErrorIs(t, err, errAWSResponse)
	})

	t.Run("Statement が空なら NG で、文が無いと出す", func(t *testing.T) {
		t.Parallel()

		r := oplResponses(t)
		r[oplKeyPolicy] = ok(`{"Policy":"{\"Version\":\"2012-10-17\",\"Statement\":[]}","PolicyName":"default"}`)

		out, err := runOpsLedgerStage2(t, oplGoodRoot, r)
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "（文がありません）")
	})

	t.Run("describe-key が NotFound でない失敗なら errAWSFailed", func(t *testing.T) {
		t.Parallel()

		r := oplResponses(t)
		r[oplDescribe] = fail(t, "An error occurred (AccessDeniedException) when calling the DescribeKey operation")
		delete(r, oplKeyPolicy)
		delete(r, oplLock)

		_, err := runOpsLedgerStage2(t, oplGoodRoot, r)
		require.ErrorIs(t, err, errAWSFailed)
	})
}

func Test_checkOpsLedgerDescribers(t *testing.T) {
	t.Parallel()

	n := opsLedgerNamesOf(testProject, testRegion, auditCaller{account: auditLA, partition: "aws"})
	la := auditCaller{account: auditLA, partition: "aws"}
	ids := map[string]string{"admin": auditAdmin, "log-archive": auditLA, "security": "333333333333"}
	roots := []string{"arn:aws:iam::" + auditAdmin + ":root", "arn:aws:iam::333333333333:root"}

	run := func(t *testing.T, result awsResult) (string, error) {
		t.Helper()

		var out bytes.Buffer

		f := newFakeAWS(t, map[string]awsResult{oplKeyPolicy: result})
		r := newReport(&out, "t")
		want, err := describerRoots(ids, la, []string{"admin", "security"})
		require.NoError(t, err)

		err = checkOpsLedgerDescribers(testClient(f), r, oplKeyARN, n, want)
		if err != nil {
			return out.String(), err
		}

		return out.String(), r.result()
	}

	t.Run("ほかの env のアカウントの root にちょうど alias の DescribeKey を許せば通す", func(t *testing.T) {
		t.Parallel()

		out, err := run(t, oplPolicy(t, oplDescriber([]string{roots[1], roots[0]})))
		require.NoError(t, err)
		assert.Contains(t, out, "✅ Key Policy の CrossAccountDescribeKey の文が、local ops_envs の log-archive のほかの 2 つの env")
	})

	bad := map[string]map[string]any{
		"root が足りない":    oplDescriber(roots[0]),
		"余計な root が在る":  oplDescriber(append([]string{"arn:aws:iam::999999999999:root"}, roots...)),
		"Effect が Deny": func() map[string]any { s := oplDescriber(roots); s["Effect"] = "Deny"; return s }(),
		"Action が広い": func() map[string]any {
			s := oplDescriber(roots)
			s["Action"] = []string{"kms:DescribeKey", "kms:Decrypt"}
			return s
		}(),
		"alias の条件が別の alias": func() map[string]any {
			s := oplDescriber(roots)
			s["Condition"] = map[string]any{"StringEquals": map[string]any{"kms:RequestAlias": "alias/x"}}
			return s
		}(),
		"alias の条件が無い": func() map[string]any { s := oplDescriber(roots); delete(s, "Condition"); return s }(),
		"条件に aws:PrincipalAccount を足す": func() map[string]any {
			s := oplDescriber(roots)
			s["Condition"] = map[string]any{"StringEquals": map[string]any{"kms:RequestAlias": oplAlias, "aws:PrincipalAccount": auditAdmin}}
			return s
		}(),
	}
	for name, st := range bad {
		t.Run(name+"なら NG", func(t *testing.T) {
			t.Parallel()

			out, err := run(t, oplPolicy(t, st))
			require.ErrorIs(t, err, errNG)
			assert.Contains(t, out, "❌ Key Policy の")
		})
	}

	t.Run("文が無ければ NG", func(t *testing.T) {
		t.Parallel()

		out, err := run(t, oplPolicy(t, map[string]any{"Sid": "Other", "Effect": "Allow"}))
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "（文がありません）")
	})

	t.Run("get-key-policy の失敗は errAWSFailed", func(t *testing.T) {
		t.Parallel()

		_, err := run(t, fail(t, "An error occurred (AccessDeniedException) when calling the GetKeyPolicy operation"))
		require.ErrorIs(t, err, errAWSFailed)
	})
}

func Test_describerRoots(t *testing.T) {
	t.Parallel()

	ids := map[string]string{"admin": auditAdmin, "log-archive": auditLA, "security": "333333333333", "sandbox": "777777777777", "alias-of-la": auditLA, "dup": "333333333333"}
	la := auditCaller{account: auditLA, partition: "aws-us-gov"}

	t.Run("宣言の env の root を、資格情報のアカウントを除いて辞書順で重ねずに返す", func(t *testing.T) {
		t.Parallel()

		got, err := describerRoots(ids, la, []string{"security", "admin", "alias-of-la", "dup"})
		require.NoError(t, err)
		assert.Equal(t, []string{"arn:aws-us-gov:iam::" + auditAdmin + ":root", "arn:aws-us-gov:iam::333333333333:root"}, got)
	})

	t.Run("対応表に在っても宣言に無い env は含めない", func(t *testing.T) {
		t.Parallel()

		got, err := describerRoots(ids, la, []string{"admin"})
		require.NoError(t, err)
		assert.Equal(t, []string{"arn:aws-us-gov:iam::" + auditAdmin + ":root"}, got)
	})

	for name, m := range map[string]map[string]string{"対応表に無い": {"admin": auditAdmin}, "ID が空": {"admin": auditAdmin, "dev": ""}} {
		t.Run("宣言の env の ID が"+name+"なら errPrecondition", func(t *testing.T) {
			t.Parallel()

			_, err := describerRoots(m, la, []string{"admin", "dev"})
			require.ErrorIs(t, err, errPrecondition)
		})
	}
}

func Test_readOpsLedgerEnvs(t *testing.T) {
	t.Parallel()

	t.Run("local ops_envs の字面から log-archive を除いて辞書順で返す", func(t *testing.T) {
		t.Parallel()

		got, err := readOpsLedgerEnvs(oplOptions(oplGoodRoot))
		require.NoError(t, err)
		assert.Equal(t, []string{"admin", "dev", "prd", "security", "stg"}, got)
	})

	t.Run("main.tf が無ければ errHCL", func(t *testing.T) {
		t.Parallel()

		o := oplOptions(oplGoodRoot)
		o.readFile = readFiles(map[string]string{})
		_, err := readOpsLedgerEnvs(o)
		require.ErrorIs(t, err, errHCL)
	})

	attrs := []string{`project = "tabp"`, `retention_days = 365`}
	cases := map[string]string{
		"local ops_envs が無い":             oplWiredRootTF("locals {}\n", attrs...),
		"local ops_envs が2つの locals に在る": oplWiredRootTF(oplEnvsTF+oplEnvsTF, attrs...),
		"ops_envs が空":                    oplWiredRootTF("locals {\nops_envs = []\n}\n", attrs...),
		"ops_envs が log-archive だけ":      oplWiredRootTF("locals {\nops_envs = [\"log-archive\"]\n}\n", attrs...),
		"ops_envs に重複が在る":                oplWiredRootTF("locals {\nops_envs = [\"dev\", \"dev\"]\n}\n", attrs...),
		"ops_envs が字面でない式":               oplWiredRootTF("locals {\nops_envs = keys(local.x)\n}\n", attrs...),
		"module ops_ledger が無い":          oplEnvsTF,
		"writers が ops_envs を参照しない":      oplEnvsTF + oplRootTF(append(attrs, `writers = {}`, `readers = { for e in local.ops_envs : e => [] }`)...),
		"readers が無い":                    oplEnvsTF + oplRootTF(append(attrs, `writers = { for e in local.ops_envs : e => {} }`)...),
		"readers が別の local を参照する":        oplEnvsTF + oplRootTF(append(attrs, `writers = { for e in local.ops_envs : e => {} }`, `readers = { for e in local.other : e => [] }`)...),
		"writers が if で env を絞る":         oplEnvsTF + oplRootTF(append(attrs, `writers = { for e in local.ops_envs : e => {} if e != "dev" }`, `readers = { for e in local.ops_envs : e => [] }`)...),
		"readers が for 式でない":             oplEnvsTF + oplRootTF(append(attrs, `writers = { for e in local.ops_envs : e => {} }`, `readers = merge({ for e in local.ops_envs : e => [] }, {})`)...),
	}
	for name, root := range cases {
		t.Run(name+"なら errDeclShape", func(t *testing.T) {
			t.Parallel()

			_, err := readOpsLedgerEnvs(oplOptions(root))
			require.ErrorIs(t, err, errDeclShape)
		})
	}
}

func Test_keyPolicyStatement(t *testing.T) {
	t.Parallel()

	t.Run("Sid の文の項目をそのまま読む", func(t *testing.T) {
		t.Parallel()

		got, err := keyPolicyStatement(`{"Statement":[{"Sid":"A","Effect":"Allow"},{"Sid":"S","Effect":"Allow","Action":"kms:DescribeKey"}]}`, "S")
		require.NoError(t, err)
		assert.Equal(t, map[string]json.RawMessage{"Sid": json.RawMessage(`"S"`), "Effect": json.RawMessage(`"Allow"`), "Action": json.RawMessage(`"kms:DescribeKey"`)}, got)
	})

	t.Run("文が無ければ nil", func(t *testing.T) {
		t.Parallel()

		got, err := keyPolicyStatement(`{"Statement":[{"Sid":"A"}]}`, "S")
		require.NoError(t, err)
		assert.Nil(t, got)
	})

	t.Run("同じ Sid が2つなら errAWSResponse", func(t *testing.T) {
		t.Parallel()

		_, err := keyPolicyStatement(`{"Statement":[{"Sid":"S"},{"Sid":"S"}]}`, "S")
		require.ErrorIs(t, err, errAWSResponse)
	})

	t.Run("JSON でなければ errAWSResponse", func(t *testing.T) {
		t.Parallel()

		_, err := keyPolicyStatement(`not json`, "S")
		require.ErrorIs(t, err, errAWSResponse)
	})
}

func Test_describeStatementOK(t *testing.T) {
	t.Parallel()

	roots := []string{"arn:aws:iam::111111111111:root", "arn:aws:iam::222222222222:root"}
	raw := func(t *testing.T, st map[string]any) map[string]json.RawMessage {
		t.Helper()

		b, err := json.Marshal(map[string]any{"Statement": []any{st}})
		require.NoError(t, err)
		got, err := keyPolicyStatement(string(b), opsLedgerDescribeSid)
		require.NoError(t, err)

		return got
	}

	t.Run("CrossAccountDescribeKey の形そのものなら真（配列の順と、1つの値の配列は問わない）", func(t *testing.T) {
		t.Parallel()

		st := oplDescriber([]string{roots[1], roots[0]})
		st["Action"] = []string{"kms:DescribeKey"}
		st["Condition"] = map[string]any{"StringEquals": map[string]any{"kms:RequestAlias": []string{oplAlias}}}
		assert.True(t, describeStatementOK(raw(t, st), roots, oplAlias))
	})

	edit := func(f func(map[string]any)) map[string]any {
		st := oplDescriber(roots)
		f(st)

		return st
	}
	for name, st := range map[string]map[string]any{
		"StringEquals に aws:PrincipalAccount を足す": edit(func(s map[string]any) {
			s["Condition"] = map[string]any{"StringEquals": map[string]any{"kms:RequestAlias": oplAlias, "aws:PrincipalAccount": "111111111111"}}
		}),
		"別の演算子の条件を足す": edit(func(s map[string]any) {
			s["Condition"] = map[string]any{"StringEquals": map[string]any{"kms:RequestAlias": oplAlias}, "Bool": map[string]any{"aws:SecureTransport": "true"}}
		}),
		"Resource が鍵の ARN":    edit(func(s map[string]any) { s["Resource"] = "arn:aws:kms:ap-northeast-1:111111111111:key/x" }),
		"Resource が無い":        edit(func(s map[string]any) { delete(s, "Resource") }),
		"NotAction を足す":       edit(func(s map[string]any) { s["NotAction"] = "kms:Decrypt" }),
		"Principal に Service": edit(func(s map[string]any) { s["Principal"] = map[string]any{"AWS": roots, "Service": "kms.amazonaws.com"} }),
		"Principal が *":       edit(func(s map[string]any) { s["Principal"] = "*" }),
		"Effect が Deny":       edit(func(s map[string]any) { s["Effect"] = "Deny" }),
		"Action が広い":          edit(func(s map[string]any) { s["Action"] = []string{"kms:DescribeKey", "kms:Decrypt"} }),
		"alias が別": edit(func(s map[string]any) {
			s["Condition"] = map[string]any{"StringEquals": map[string]any{"kms:RequestAlias": "alias/x"}}
		}),
		"root が足りない": oplDescriber(roots[0]),
	} {
		t.Run(name+"なら偽", func(t *testing.T) {
			t.Parallel()

			assert.False(t, describeStatementOK(raw(t, st), roots, oplAlias))
		})
	}
}

func Test_onlyKey(t *testing.T) {
	t.Parallel()

	t.Run("項目が1つで名前が合えば値を返す", func(t *testing.T) {
		t.Parallel()

		got, ok := onlyKey(json.RawMessage(`{"a":1}`), "a")
		assert.True(t, ok)
		assert.Equal(t, json.RawMessage(`1`), got)
	})

	for name, raw := range map[string]string{"項目が2つ": `{"a":1,"b":2}`, "名前が違う": `{"b":1}`, "object でない": `"a"`, "空": `{}`} {
		t.Run(name+"なら偽", func(t *testing.T) {
			t.Parallel()

			_, ok := onlyKey(json.RawMessage(raw), "a")
			assert.False(t, ok)
		})
	}
}

func Test_stringOrList(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		raw  string
		want []string
	}{
		"文字列は1要素":   {`"a"`, []string{"a"}},
		"配列は辞書順":    {`["b","a"]`, []string{"a", "b"}},
		"数は nil":    {`1`, nil},
		"欠けた値は nil": {``, nil},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, stringOrList(json.RawMessage(tc.raw)))
		})
	}
}

func Test_forEachOpsEnv(t *testing.T) {
	t.Parallel()

	attr := func(t *testing.T, expr string) *hclsyntax.Attribute {
		t.Helper()

		f, diags := hclsyntax.ParseConfig([]byte("x = "+expr+"\n"), "t.tf", hcl.InitialPos)
		require.False(t, diags.HasErrors(), diags.Error())

		return f.Body.(*hclsyntax.Body).Attributes["x"]
	}

	t.Run("local.ops_envs の各 env を絞らずに key にする for 式なら真", func(t *testing.T) {
		t.Parallel()

		assert.True(t, forEachOpsEnv(attr(t, `{ for e in local.ops_envs : e => local.other[e] }`)))
	})

	cases := map[string]string{
		"if で絞る":            `{ for e in local.ops_envs : e => [] if e != "dev" }`,
		"key が反復の値でない":      `{ for e in local.ops_envs : "x-${e}" => [] }`,
		"index と値の2つの変数で回す": `{ for i, e in local.ops_envs : e => [] }`,
		"group にする":         `{ for e in local.ops_envs : e => [e]... }`,
		"反復元が別の local":      `{ for e in local.ops_envs_x : e => [] }`,
		"反復元が関数で包まれている":     `{ for e in slice(local.ops_envs, 0, 1) : e => [] }`,
		"tuple の for 式":     `[for e in local.ops_envs : e]`,
		"for 式でない":          `merge({ for e in local.ops_envs : e => [] }, {})`,
		"local でない同じ名前を回す":  `{ for e in var.ops_envs : e => [] }`,
	}
	for name, expr := range cases {
		t.Run(name+"なら偽", func(t *testing.T) {
			t.Parallel()

			assert.False(t, forEachOpsEnv(attr(t, expr)))
		})
	}

	t.Run("argument が無ければ偽", func(t *testing.T) {
		t.Parallel()

		assert.False(t, forEachOpsEnv(nil))
	})
}
