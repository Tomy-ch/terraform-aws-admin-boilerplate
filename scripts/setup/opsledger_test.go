package main

import (
	"bytes"
	"encoding/json"
	"path"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 合成の値。管理アカウントは auditAdmin、log-archive は auditLA、ほかの env は 3 から 7 の並びだけを使う。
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

var oplRoots = []string{
	"arn:aws:iam::" + auditAdmin + ":root", "arn:aws:iam::333333333333:root", "arn:aws:iam::444444444444:root",
	"arn:aws:iam::555555555555:root", "arn:aws:iam::666666666666:root", "arn:aws:iam::777777777777:root",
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

// oplPolicy は、記録の鍵の Key Policy の応答。statements は Statement の要素。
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

var oplGoodRoot = oplRootTF(`project = "tabp"`, `retention_days = 365`)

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
			require.Error(t, err)
		})
	}

	t.Run("module の数の誤りは errDeclShape", func(t *testing.T) {
		t.Parallel()

		_, err := readOpsLedgerDays(oplOptions("locals {}\n"))
		require.ErrorIs(t, err, errDeclShape)
	})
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

	t.Run("保持の日数が宣言と違えば NG", func(t *testing.T) {
		t.Parallel()

		out, err := runOpsLedgerStage2(t, oplRootTF(`project = "tabp"`, `retention_days = 400`), oplResponses(t))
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
		err := checkOpsLedgerDescribers(testClient(f), r, oplKeyARN, n, la, ids)
		if err != nil {
			return out.String(), err
		}

		return out.String(), r.result()
	}

	t.Run("ほかの env のアカウントの root にちょうど alias の DescribeKey を許せば通す", func(t *testing.T) {
		t.Parallel()

		out, err := run(t, oplPolicy(t, oplDescriber([]string{roots[1], roots[0]})))
		require.NoError(t, err)
		assert.Contains(t, out, "✅ Key Policy の CrossAccountDescribeKey の文が、log-archive のほかの 2 つの env")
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

	t.Run("log-archive と資格情報のアカウントを除いた root を辞書順で重ねずに返す", func(t *testing.T) {
		t.Parallel()

		got := describerRoots(map[string]string{
			"admin": auditAdmin, "log-archive": auditLA, "security": "333333333333", "alias-of-la": auditLA, "dup": "333333333333",
		}, auditCaller{account: auditLA, partition: "aws-us-gov"})
		assert.Equal(t, []string{"arn:aws-us-gov:iam::" + auditAdmin + ":root", "arn:aws-us-gov:iam::333333333333:root"}, got)
	})

	t.Run("ほかの env が無ければ空", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, describerRoots(map[string]string{"log-archive": auditLA}, auditCaller{account: auditLA, partition: "aws"}))
	})
}

func Test_keyPolicyStatement(t *testing.T) {
	t.Parallel()

	t.Run("Sid の文の Effect・Action・Principal・RequestAlias を読む", func(t *testing.T) {
		t.Parallel()

		got, err := keyPolicyStatement(`{"Statement":[{"Sid":"A","Effect":"Allow"},{"Sid":"S","Effect":"Allow","Action":"kms:DescribeKey","Principal":{"AWS":["b","a"]},"Condition":{"StringEquals":{"kms:RequestAlias":"alias/x"}}}]}`, "S")
		require.NoError(t, err)
		assert.Equal(t, &keyStatement{Effect: "Allow", Action: []string{"kms:DescribeKey"}, Principals: []string{"a", "b"}, RequestAlias: "alias/x"}, got)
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

	t.Run("RequestAlias が文字列でなければ空", func(t *testing.T) {
		t.Parallel()

		got, err := keyPolicyStatement(`{"Statement":[{"Sid":"S","Condition":{"StringEquals":{"kms:RequestAlias":["alias/x"]}}}]}`, "S")
		require.NoError(t, err)
		assert.Empty(t, got.RequestAlias)
	})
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
