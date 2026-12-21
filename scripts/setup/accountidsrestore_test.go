package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/zclconf/go-cty/cty"
)

const (
	restoreName     = "/tabp/organization-baseline/account-ids"
	restoreValue    = `{"log-archive":"333333333333","security":"222222222222"}`
	restoreGet      = "ssm get-parameter --name " + restoreName
	restoreDescribe = "ssm describe-parameters --parameter-filters Key=Name,Option=Equals,Values=" + restoreName
	restorePut      = "ssm put-parameter --name " + restoreName + " --type String --tier Advanced --data-type text --description " +
		accountIDsDescription + " --value " + restoreValue
	restoreNotFound = "An error occurred (ParameterNotFound) when calling the GetParameter operation"
)

// restoreGetResponse・restoreDescribeResponse は、parameter の値・型・data type と、tier・説明の応答。
func restoreGetResponse(t *testing.T, value, typ, dataType string) awsResult {
	t.Helper()

	b, err := json.Marshal(map[string]any{"Parameter": map[string]string{"Name": restoreName, "Value": value, "Type": typ, "DataType": dataType}})
	require.NoError(t, err)

	return ok(string(b))
}

func restoreDescribeResponse(t *testing.T, tier, description string) awsResult {
	t.Helper()

	b, err := json.Marshal(map[string]any{"Parameters": []map[string]string{{"Name": restoreName, "Tier": tier, "Description": description}}})
	require.NoError(t, err)

	return ok(string(b))
}

// restoreWorld は、Security の直下に underSecurity が在り、parameter が無く、置けば宣言どおりに読み直せる世界。
func restoreWorld(t *testing.T, underSecurity string) *fakeAWS {
	t.Helper()

	tree := orgTree()
	tree[underSecurityKey] = ok(`{"Accounts":[` + underSecurity + `]}`)
	tree[restoreGet] = fail(t, restoreNotFound)
	tree[restorePut] = ok(`{"Version":1,"Tier":"Advanced"}`)

	f := newFakeAWS(t, tree)
	f.onWrite(restorePut, map[string]awsResult{
		restoreGet:      restoreGetResponse(t, restoreValue, "String", "text"),
		restoreDescribe: restoreDescribeResponse(t, "Advanced", accountIDsDescription),
	})

	return f
}

func Test_accountIDsState_matches(t *testing.T) {
	t.Parallel()

	sound := accountIDsState{value: restoreValue, typ: "String", dataType: "text", tier: "Advanced", description: accountIDsDescription}

	t.Run("値と型・data type・tier・説明がすべて宣言どおりなら true", func(t *testing.T) {
		t.Parallel()
		assert.True(t, sound.matches(restoreValue))
	})

	t.Run("どれか1つでも違えば false", func(t *testing.T) {
		t.Parallel()

		for name, s := range map[string]accountIDsState{
			"値":         {value: `{"security":"222222222222"}`, typ: "String", dataType: "text", tier: "Advanced", description: accountIDsDescription},
			"型":         {value: restoreValue, typ: "StringList", dataType: "text", tier: "Advanced", description: accountIDsDescription},
			"data type": {value: restoreValue, typ: "String", dataType: "aws:ec2:image", tier: "Advanced", description: accountIDsDescription},
			"tier":      {value: restoreValue, typ: "String", dataType: "text", tier: "Standard", description: accountIDsDescription},
			"説明":        {value: restoreValue, typ: "String", dataType: "text", tier: "Advanced", description: "x"},
		} {
			assert.False(t, s.matches(restoreValue), name)
		}
	})

	t.Run("名前・型・tier・説明は organization-baseline の internal/account-ids の宣言と同じで、parameter は prevent_destroy を持つ", func(t *testing.T) {
		t.Parallel()

		p := filepath.Join("..", "..", "usecases", "organization-baseline", "internal", "account-ids", "main.tf")
		src, err := os.ReadFile(p)
		require.NoError(t, err)

		file, diags := hclsyntax.ParseConfig(src, p, hcl.InitialPos)
		require.False(t, diags.HasErrors(), diags.Error())

		var params []*hclsyntax.Block

		for _, b := range file.Body.(*hclsyntax.Body).Blocks {
			if b.Type == "resource" && len(b.Labels) == 2 && b.Labels[0] == "aws_ssm_parameter" {
				params = append(params, b)
			}
		}

		require.Len(t, params, 1)

		attr := func(body *hclsyntax.Body, name string) string {
			t.Helper()

			a, ok := body.Attributes[name]
			require.True(t, ok, name)

			v, diags := a.Expr.Value(&hcl.EvalContext{})
			require.False(t, diags.HasErrors(), name)

			return v.AsString()
		}

		body := params[0].Body
		assert.Equal(t, accountIDsDescription, attr(body, "description"))
		assert.Equal(t, accountIDsType, attr(body, "type"))
		assert.Equal(t, accountIDsTier, attr(body, "tier"))
		_, hasDataType := body.Attributes["data_type"]
		assert.False(t, hasDataType, "宣言が data_type を書けば、既定の text と照らす accountIDsDataType も合わせる")

		name, ok := body.Attributes["name"]
		require.True(t, ok)

		// project を2つの値で評価し、名前の全体が入口の組む名前と同じであることを見る（project を固定した宣言も落とす）。
		for _, project := range []string{"tabp", "other"} {
			ctx := &hcl.EvalContext{Variables: map[string]cty.Value{"var": cty.ObjectVal(map[string]cty.Value{"project": cty.StringVal(project)})}}
			v, diags := name.Expr.Value(ctx)
			require.False(t, diags.HasErrors(), diags.Error())
			assert.Equal(t, "/"+project+accountIDsParameter, v.AsString(), project)
		}

		var lifecycles []*hclsyntax.Block

		for _, b := range body.Blocks {
			if b.Type == "lifecycle" {
				lifecycles = append(lifecycles, b)
			}
		}

		require.Len(t, lifecycles, 1)

		pd, ok := lifecycles[0].Body.Attributes["prevent_destroy"]
		require.True(t, ok)

		v, diags := pd.Expr.Value(nil)
		require.False(t, diags.HasErrors())
		assert.True(t, v.True())
	})
}

func Test_readAccountIDsState(t *testing.T) {
	t.Parallel()

	t.Run("値・型・data type を get-parameter から、tier・説明を名前を限った describe-parameters から読む", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{
			restoreGet:      restoreGetResponse(t, restoreValue, "String", "text"),
			restoreDescribe: restoreDescribeResponse(t, "Advanced", accountIDsDescription),
		})
		got, found, err := readAccountIDsState(testClient(f), restoreName)
		require.NoError(t, err)
		assert.True(t, found)
		assert.Equal(t, accountIDsState{value: restoreValue, typ: "String", dataType: "text", tier: "Advanced", description: accountIDsDescription}, got)
	})

	t.Run("ParameterNotFound なら無いとして返し、describe-parameters を呼ばない", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{restoreGet: fail(t, restoreNotFound)})
		_, found, err := readAccountIDsState(testClient(f), restoreName)
		require.NoError(t, err)
		assert.False(t, found)
		assert.Equal(t, []string{"ssm get-parameter"}, f.ops())
	})

	t.Run("ParameterNotFound でない失敗は、無いとして返さない", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{restoreGet: fail(t, "An error occurred (AccessDeniedException)")})
		_, _, err := readAccountIDsState(testClient(f), restoreName)
		require.ErrorIs(t, err, errAWSFailed)
	})

	t.Run("describe-parameters が名前の parameter をちょうど1つ返さなければ errAWSResponse", func(t *testing.T) {
		t.Parallel()

		for name, resp := range map[string]string{
			"0件":   `{"Parameters":[]}`,
			"2件":   `{"Parameters":[{"Name":"` + restoreName + `"},{"Name":"` + restoreName + `"}]}`,
			"別の名前": `{"Parameters":[{"Name":"/tabp/other"}]}`,
		} {
			f := newFakeAWS(t, map[string]awsResult{
				restoreGet:      restoreGetResponse(t, restoreValue, "String", "text"),
				restoreDescribe: ok(resp),
			})
			_, _, err := readAccountIDsState(testClient(f), restoreName)
			require.ErrorIs(t, err, errAWSResponse, name)
		}
	})
}

func Test_resolveMemberAccountIDs(t *testing.T) {
	t.Parallel()

	resolve := func(t *testing.T, underSecurity string) (map[string]string, error) {
		t.Helper()

		f := restoreWorld(t, underSecurity)

		return resolveMemberAccountIDs(testClient(f), testProject, testOrg(t))
	}

	t.Run("宣言の OU の直下に ACTIVE の同名がちょうど1つなら、その ID を env に対応させる", func(t *testing.T) {
		t.Parallel()

		got, err := resolve(t, securityAccount+","+logArchive)
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"security": "222222222222", "log-archive": "333333333333"}, got)
	})

	t.Run("ACTIVE の同名1つに、同名の閉鎖済みが並んでも ACTIVE を採る", func(t *testing.T) {
		t.Parallel()

		got, err := resolve(t, securityAccount+","+logArchive+`,{"Id":"999999999999","Name":"tabp-security","State":"SUSPENDED"}`)
		require.NoError(t, err)
		assert.Equal(t, "222222222222", got["security"])
	})

	t.Run("ちょうど1つに決まらない env が1つでも在れば errPrecondition", func(t *testing.T) {
		t.Parallel()

		for name, under := range map[string]string{
			"どこにも無い":           logArchive,
			"ACTIVE でない（停止）":   `{"Id":"222222222222","Name":"tabp-security","State":"SUSPENDED"},` + logArchive,
			"ACTIVE でない（作成途中）": `{"Id":"222222222222","Name":"tabp-security","State":"PENDING_ACTIVATION"},` + logArchive,
			"閉鎖済みだけ":           `{"Id":"222222222222","Name":"tabp-security","State":"CLOSED"},` + logArchive,
			"ACTIVE の同名が2つ":    securityAccount + `,{"Id":"999999999999","Name":"tabp-security","State":"ACTIVE"},` + logArchive,
			"名前が完全には一致しない":     `{"Id":"222222222222","Name":"tabp-security-old","State":"ACTIVE"},` + logArchive,
		} {
			_, err := resolve(t, under)
			require.ErrorIs(t, err, errPrecondition, name)
		}
	})

	t.Run("宣言の OU の外にだけ ACTIVE の同名が在っても拾わず errPrecondition", func(t *testing.T) {
		t.Parallel()

		f := restoreWorld(t, logArchive)
		f.responses["organizations list-accounts-for-parent --parent-id ou-np"] = ok(`{"Accounts":[` + securityAccount + `]}`)
		_, err := resolveMemberAccountIDs(testClient(f), testProject, testOrg(t))
		require.ErrorIs(t, err, errPrecondition)
		assert.NotContains(t, f.joined(), "organizations list-accounts-for-parent --parent-id ou-np")
	})

	t.Run("ID が12桁でなければ errAWSResponse", func(t *testing.T) {
		t.Parallel()

		_, err := resolve(t, `{"Id":"2222","Name":"tabp-security","State":"ACTIVE"},`+logArchive)
		require.ErrorIs(t, err, errAWSResponse)
	})
}

func Test_restoreAccountIDs(t *testing.T) {
	t.Parallel()

	restore := func(t *testing.T, f *fakeAWS, input string) (string, error) {
		t.Helper()

		term, out := tty(input)
		err := restoreAccountIDs(testOptions(), testClient(f, "ssm put-parameter"), term, testOrg(t))

		return out.String(), err
	}

	both := securityAccount + "," + logArchive

	t.Run("parameter が無ければ、宣言の形で1回だけ置き、読み直して確かめる", func(t *testing.T) {
		t.Parallel()

		f := restoreWorld(t, both)
		out, err := restore(t, f, "tabp\n")
		require.NoError(t, err)
		assert.Equal(t, []string{restorePut}, f.writes())

		// 説明は空白を含むので、1つの引数として渡ったことを、繋ぐ前の引数の列で見る。
		args := putArgs(t, f)
		assert.Equal(t, []string{
			"ssm", "put-parameter", "--name", restoreName, "--type", "String", "--tier", "Advanced", "--data-type", "text",
			"--description", accountIDsDescription, "--value", `{"log-archive":"333333333333","security":"222222222222"}`,
		}, args)
		assert.Contains(t, out, "  + log-archive: 333333333333\n")
		assert.Contains(t, out, "  + security: 222222222222\n")
		assert.Contains(t, out, "✅ "+restoreName+" を置き")
	})

	t.Run("読む名前と置く名前は、渡した project から組む", func(t *testing.T) {
		t.Parallel()

		const name = "/other/organization-baseline/account-ids"

		value := `{"log-archive":"333333333333","security":"222222222222"}`
		put := "ssm put-parameter --name " + name + " --type String --tier Advanced --data-type text --description " +
			accountIDsDescription + " --value " + value

		tree := orgTree()
		tree[underSecurityKey] = ok(`{"Accounts":[{"Id":"222222222222","Name":"other-security","State":"ACTIVE"},{"Id":"333333333333","Name":"other-log-archive","State":"ACTIVE"}]}`)
		tree["ssm get-parameter --name "+name] = fail(t, restoreNotFound)
		tree[put] = ok(`{"Version":1}`)
		f := newFakeAWS(t, tree)
		f.onWrite(put, map[string]awsResult{
			"ssm get-parameter --name " + name:                                                  ok(`{"Parameter":{"Name":"` + name + `","Value":"` + strings.ReplaceAll(value, `"`, `\"`) + `","Type":"String","DataType":"text"}}`),
			"ssm describe-parameters --parameter-filters Key=Name,Option=Equals,Values=" + name: restoreDescribeResponseNamed(t, name),
		})

		org, err := readOrganization(readFiles(fixtureFiles(usecaseMainTF, ouMainTF, accountsTF)), testUsecase, "other")
		require.NoError(t, err)

		term, _ := tty("other\n")
		o := testOptions()
		o.project = "other"
		require.NoError(t, restoreAccountIDs(o, testClient(f, "ssm put-parameter"), term, org))
		assert.Equal(t, []string{put}, f.writes())
	})

	t.Run("宣言どおりに在れば、確認を問わずに書かない", func(t *testing.T) {
		t.Parallel()

		f := restoreWorld(t, both)
		f.responses[restoreGet] = restoreGetResponse(t, restoreValue, "String", "text")
		f.responses[restoreDescribe] = restoreDescribeResponse(t, "Advanced", accountIDsDescription)
		out, err := restore(t, f, "")
		require.NoError(t, err)
		assert.Empty(t, f.writes())
		assert.Contains(t, out, "宣言どおりに在ります")
		assert.NotContains(t, out, "project の名前")
	})

	t.Run("在って宣言と違えば、上書きせずに errAccountIDsDiffer", func(t *testing.T) {
		t.Parallel()

		for name, set := range map[string]func(f *fakeAWS){
			"値": func(f *fakeAWS) {
				f.responses[restoreGet] = restoreGetResponse(t, `{"security":"222222222222"}`, "String", "text")
				f.responses[restoreDescribe] = restoreDescribeResponse(t, "Advanced", accountIDsDescription)
			},
			"tier": func(f *fakeAWS) {
				f.responses[restoreGet] = restoreGetResponse(t, restoreValue, "String", "text")
				f.responses[restoreDescribe] = restoreDescribeResponse(t, "Standard", accountIDsDescription)
			},
		} {
			f := restoreWorld(t, both)
			set(f)
			_, err := restore(t, f, "tabp\n")
			require.ErrorIs(t, err, errAccountIDsDiffer, name)
			assert.Empty(t, f.writes(), name)
		}
	})

	t.Run("env のアカウントが決まらなければ、parameter を読む前に止めて書かない", func(t *testing.T) {
		t.Parallel()

		for name, under := range map[string]string{
			"無い":           logArchive,
			"ACTIVE でない":   `{"Id":"222222222222","Name":"tabp-security","State":"SUSPENDED"},` + logArchive,
			"同じ名前が2つ":      securityAccount + `,{"Id":"999999999999","Name":"tabp-security","State":"ACTIVE"},` + logArchive,
			"宣言の OU の外に在る": logArchive,
		} {
			f := restoreWorld(t, under)
			if name == "宣言の OU の外に在る" {
				f.responses["organizations list-accounts-for-parent --parent-id ou-np"] = ok(`{"Accounts":[` + securityAccount + `]}`)
			}

			_, err := restore(t, f, "tabp\n")
			require.ErrorIs(t, err, errPrecondition, name)
			assert.Empty(t, f.writes(), name)
			assert.NotContains(t, f.ops(), "ssm get-parameter", name)
		}
	})

	t.Run("今の parameter を読めなければ、書かずにその失敗で終える", func(t *testing.T) {
		t.Parallel()

		for name, set := range map[string]func(f *fakeAWS){
			"get-parameter が拒まれる": func(f *fakeAWS) {
				f.responses[restoreGet] = fail(t, "An error occurred (AccessDeniedException)")
			},
			"describe-parameters が拒まれる": func(f *fakeAWS) {
				f.responses[restoreGet] = restoreGetResponse(t, restoreValue, "String", "text")
				f.responses[restoreDescribe] = fail(t, "An error occurred (AccessDeniedException)")
			},
		} {
			f := restoreWorld(t, both)
			set(f)
			_, err := restore(t, f, "tabp\n")
			require.ErrorIs(t, err, errAWSFailed, name)
			assert.Empty(t, f.writes(), name)
		}
	})

	t.Run("確認の入力が project の名前でなければ書かない", func(t *testing.T) {
		t.Parallel()

		f := restoreWorld(t, both)
		_, err := restore(t, f, "nope\n")
		require.ErrorIs(t, err, errNotConfirmed)
		assert.Empty(t, f.writes())
	})

	t.Run("端末でなければ書かない", func(t *testing.T) {
		t.Parallel()

		f := restoreWorld(t, both)
		var out strings.Builder
		err := restoreAccountIDs(testOptions(), testClient(f, "ssm put-parameter"), newTerminal(strings.NewReader("tabp\n"), &out, false), testOrg(t))
		require.ErrorIs(t, err, errNotTerminal)
		assert.Empty(t, f.writes())
	})

	t.Run("put が失敗すれば、その失敗で終える", func(t *testing.T) {
		t.Parallel()

		f := restoreWorld(t, both)
		f.responses[restorePut] = fail(t, "An error occurred (ParameterAlreadyExists)")
		_, err := restore(t, f, "tabp\n")
		require.ErrorIs(t, err, errAWSFailed)
		assert.Equal(t, []string{restorePut}, f.writes())
		ops := f.ops()
		assert.Equal(t, "ssm put-parameter", ops[len(ops)-1])
	})

	t.Run("読み直しが宣言どおりでないか、読み直しで無ければ errVerify。書き込みは1回だけ", func(t *testing.T) {
		t.Parallel()

		for name, after := range map[string]map[string]awsResult{
			"tier が違う": {
				restoreGet:      restoreGetResponse(t, restoreValue, "String", "text"),
				restoreDescribe: restoreDescribeResponse(t, "Standard", accountIDsDescription),
			},
			"無い": {restoreGet: fail(t, restoreNotFound)},
		} {
			f := restoreWorld(t, both)
			f.onWrite(restorePut, after)
			_, err := restore(t, f, "tabp\n")
			require.ErrorIs(t, err, errVerify, name)
			assert.Equal(t, []string{restorePut}, f.writes(), name)
		}
	})

	t.Run("読み直しが拒まれれば、その失敗で終える。書き込みは1回だけ", func(t *testing.T) {
		t.Parallel()

		f := restoreWorld(t, both)
		f.onWrite(restorePut, map[string]awsResult{restoreGet: fail(t, "An error occurred (AccessDeniedException)")})
		_, err := restore(t, f, "tabp\n")
		require.ErrorIs(t, err, errAWSFailed)
		assert.Equal(t, []string{restorePut}, f.writes())
	})
}

// putArgs は、起動した put-parameter の、--output・--region を除いた引数の列。ちょうど1回でなければ落とす。
func putArgs(t *testing.T, f *fakeAWS) []string {
	t.Helper()

	f.mu.Lock()
	defer f.mu.Unlock()

	var found [][]string

	for _, c := range f.calls {
		if op(c) == "ssm put-parameter" {
			found = append(found, stripCommon(c))
		}
	}

	require.Len(t, found, 1)

	return found[0]
}

// restoreDescribeResponseNamed は、name の parameter の、宣言どおりの tier・説明の応答。
func restoreDescribeResponseNamed(t *testing.T, name string) awsResult {
	t.Helper()

	b, err := json.Marshal(map[string]any{"Parameters": []map[string]string{{"Name": name, "Tier": "Advanced", "Description": accountIDsDescription}}})
	require.NoError(t, err)

	return ok(string(b))
}
