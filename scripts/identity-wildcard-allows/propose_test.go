package main

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// planWith は、github-oidc の policy の resource_change を持つ plan。
func planWith(t *testing.T, changes map[string][]map[string]any) []byte {
	t.Helper()

	var rcs []map[string]any

	for address, sts := range changes {
		doc, err := json.Marshal(map[string]any{"Version": "2012-10-17", "Statement": sts})
		require.NoError(t, err)

		typ := "aws_iam_role_policy"
		if strings.HasPrefix(address, "aws_iam_policy.") {
			typ = "aws_iam_policy"
		}

		rcs = append(rcs, map[string]any{"address": policyPrefix + address, "type": typ, "change": map[string]any{"after": map[string]any{"policy": string(doc)}}})
	}

	b, err := json.Marshal(map[string]any{"resource_changes": rcs})
	require.NoError(t, err)

	return b
}

func allow(sid string, action any, resource any) map[string]any {
	return map[string]any{"Sid": sid, "Effect": "Allow", "Action": action, "Resource": resource}
}

func soundPlans(t *testing.T) map[string]map[string][]map[string]any {
	t.Helper()

	return map[string]map[string][]map[string]any{
		"env-a-identity": {
			`aws_iam_role_policy.this["cleanup"]`: {
				allow("ReadKeys", "kms:DescribeKey", "arn:aws:kms:ap-northeast-1:111111111111:key/*"),
				allow("ReadEastKeys", []string{"KMS:DescribeKey"}, "arn:aws:kms:us-east-1:111111111111:key/*"),
			},
			`aws_iam_policy.governance_5[0]`:   {allow("MoveMemberAccounts", "organizations:MoveAccount", "arn:aws:organizations::111111111111:account/*")},
			`aws_iam_role_policy.this["plan"]`: {allow("WritePlanOutput", "s3:PutObject", "arn:aws:s3:::a-tfplan/pr/*")},
			`aws_iam_policy.boundary["x"]`:     {allow("Publish", "sns:Publish", "arn:aws:sns:ap-northeast-1:111111111111:a-*")},
		},
		"env-b-identity": {
			`aws_iam_role_policy.this["cleanup"]`: {allow("ReadKeys", "kms:DescribeKey", "arn:aws:kms:ap-northeast-1:222222222222:key/*")},
			`aws_iam_role_policy.this["plan"]`:    {allow("WritePlanOutput", "s3:PutObject", "arn:aws:s3:::b-tfplan/pr/*")},
			`aws_iam_policy.boundary["x"]`:        {allow("Publish", "sns:Publish", "arn:aws:sns:ap-northeast-1:222222222222:b-*")},
		},
	}
}

func writePlans(t *testing.T, plans map[string]map[string][]map[string]any) string {
	t.Helper()

	dir := t.TempDir()
	for root, changes := range plans {
		require.NoError(t, os.WriteFile(filepath.Join(dir, root+".json"), planWith(t, changes), 0o600))
	}

	return dir
}

func Test_propose(t *testing.T) {
	t.Parallel()

	t.Run("plan が宣言どおりなら差は無く、直す途中の行の組の案を記号で出し、宣言を書かない", func(t *testing.T) {
		t.Parallel()

		root := writeRepo(t, soundDecl, soundADR)

		var out bytes.Buffer
		require.NoError(t, run([]string{"propose", "-inputs", writePlans(t, soundPlans(t))}, root, &out))
		assert.Contains(t, out.String(), "## 確定した行の、宣言との差\n\n差はありません。")
		assert.Contains(t, out.String(), `"resources":["arn:{partition}:sns:{region}:{account_id}:{env}-*"]`)

		got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(declPath)))
		require.NoError(t, err)
		assert.Equal(t, soundDecl, string(got))
	})

	cases := map[string]struct {
		mutate func(map[string]map[string][]map[string]any)
		want   string
	}{
		"同じ Sid のまま Action を広げる": {
			func(p map[string]map[string][]map[string]any) {
				p["env-a-identity"][`aws_iam_policy.governance_5[0]`][0]["Action"] = []string{"organizations:MoveAccount", "organizations:CloseAccount"}
			},
			"MoveMemberAccounts（basis G2）: env-a-identity の plan の文が組と違います",
		},
		"片方の root だけ別のアカウントの ARN": {
			func(p map[string]map[string][]map[string]any) {
				p["env-b-identity"][`aws_iam_role_policy.this["cleanup"]`][0]["Resource"] = "arn:aws:kms:ap-northeast-1:111111111111:key/*"
			},
			"ReadKeys（basis R1）: env-b-identity の plan の文が組と違います",
		},
		"Condition を足す": {
			func(p map[string]map[string][]map[string]any) {
				p["env-a-identity"][`aws_iam_role_policy.this["plan"]`][0]["Condition"] = map[string]any{}
			},
			"WritePlanOutput（basis S3 object）: env-a-identity の plan の文が組と違います",
		},
		"Effect を Deny にする": {
			func(p map[string]map[string][]map[string]any) {
				p["env-a-identity"][`aws_iam_policy.governance_5[0]`][0]["Effect"] = "Deny"
			},
			"MoveMemberAccounts（basis G2）: env-a-identity の plan の文が組と違います",
		},
		"同じ Sid の文が2つある": {
			func(p map[string]map[string][]map[string]any) {
				sts := p["env-a-identity"][`aws_iam_policy.governance_5[0]`]
				p["env-a-identity"][`aws_iam_policy.governance_5[0]`] = append(sts, sts[0])
			},
			"MoveMemberAccounts（basis G2）: env-a-identity の文が 2 件です",
		},
		"直す途中の行の文が root の間で違う": {
			func(p map[string]map[string][]map[string]any) {
				p["env-a-identity"][`aws_iam_policy.boundary["x"]`] = []map[string]any{allow("Publish", "sns:Publish", "arn:aws:sns:ap-northeast-1:111111111111:other-*")}
			},
			"Publish（直す途中（群9））: root の間で組が違います（env-a-identity と env-b-identity）",
		},
	}

	for name, tc := range cases {
		t.Run(name+"なら、差として出す", func(t *testing.T) {
			t.Parallel()

			plans := soundPlans(t)
			tc.mutate(plans)

			var out bytes.Buffer
			require.NoError(t, run([]string{"propose", "-inputs", writePlans(t, plans)}, writeRepo(t, soundDecl, soundADR), &out))
			assert.Contains(t, out.String(), tc.want)
		})
	}

	t.Run("root の plan が無ければ、入力の誤り", func(t *testing.T) {
		t.Parallel()

		plans := soundPlans(t)
		delete(plans, "env-b-identity")
		require.ErrorIs(t, run([]string{"propose", "-inputs", writePlans(t, plans)}, writeRepo(t, soundDecl, soundADR), &bytes.Buffer{}), errInput)
	})

	t.Run("policy が JSON として読めなければ、入力の誤り", func(t *testing.T) {
		t.Parallel()

		dir := writePlans(t, soundPlans(t))
		bad := `{"resource_changes": [{"address": "` + policyPrefix + `aws_iam_policy.x", "type": "aws_iam_policy", "change": {"after": {"policy": "{"}}}]}`
		require.NoError(t, os.WriteFile(filepath.Join(dir, "env-a-identity.json"), []byte(bad), 0o600))
		require.ErrorIs(t, run([]string{"propose", "-inputs", dir}, writeRepo(t, soundDecl, soundADR), &bytes.Buffer{}), errInput)
	})
}

func Test_template(t *testing.T) {
	t.Parallel()

	values := map[string]string{"partition": "aws", "region": "ap-northeast-1", "account_id": "111111111111", "env": "a"}

	t.Run("値を記号へ戻し、展開すると元に戻る。partition は ARN の欄だけを置き換える", func(t *testing.T) {
		t.Parallel()

		got, ok := template("arn:aws:s3:::aws-111111111111-ap-northeast-1/x", values)
		assert.True(t, ok)
		assert.Equal(t, "arn:{partition}:s3:::aws-{account_id}-{region}/x", got)
	})

	t.Run("区切りに挟まれていない綴りは置き換えない", func(t *testing.T) {
		t.Parallel()

		got, ok := template("arn:aws:sns:ap-northeast-1:111111111111:ab-a", values)
		assert.True(t, ok)
		assert.Equal(t, "arn:{partition}:sns:{region}:{account_id}:ab-{env}", got)
	})

	t.Run("記号の綴りを含む ARN は、展開して元に戻らないので曖昧", func(t *testing.T) {
		t.Parallel()

		_, ok := template("arn:aws:s3:::{env}-a", values)
		assert.False(t, ok)
	})
}

func Test_readStatements(t *testing.T) {
	t.Parallel()

	t.Run("github-oidc の policy の文を、相対の address と Sid ごとに返し、ほかの資源と消す変更を除き、Statement が1つの object の文書も読む", func(t *testing.T) {
		t.Parallel()

		// editorconfig-checker-disable -- raw string の fixture は埋め込んだ JSON の字下げを持つ。撤回: fixture を外部ファイルへ移したとき
		dir := t.TempDir()
		body := `{"resource_changes": [
  {"address": "` + policyPrefix + `aws_iam_policy.one", "type": "aws_iam_policy", "change": {"after": {"policy": "{\"Statement\": {\"Sid\": \"Only\", \"Effect\": \"Allow\", \"Action\": \"x:A\", \"Resource\": \"r\"}}"}}},
  {"address": "module.other.aws_iam_policy.x", "type": "aws_iam_policy", "change": {"after": {"policy": "{\"Statement\": []}"}}},
  {"address": "` + policyPrefix + `aws_iam_role.r", "type": "aws_iam_role", "change": {"after": {"name": "r"}}},
  {"address": "` + policyPrefix + `aws_iam_policy.gone", "type": "aws_iam_policy", "change": {"actions": ["delete"], "after": null}},
  {"address": "` + policyPrefix + `aws_iam_policy.left", "type": "aws_iam_policy", "change": {"actions": ["forget"]}}
]}`
		// editorconfig-checker-enable
		require.NoError(t, os.WriteFile(filepath.Join(dir, "env-a-identity.json"), []byte(body), 0o600))

		got, err := readStatements(dir, "env-a-identity")
		require.NoError(t, err)
		require.Len(t, got, 1)
		require.Contains(t, got, "aws_iam_policy.one\x00Only")
		assert.Equal(t, "Allow", got["aws_iam_policy.one\x00Only"][0].Effect)
	})

	for name, body := range map[string]string{
		"plan が JSON でない":      `{`,
		"policy が JSON でない":    `{"resource_changes": [{"address": "` + policyPrefix + `aws_iam_policy.x", "type": "aws_iam_policy", "change": {"after": {"policy": "{"}}}]}`,
		"更新で after が null":     `{"resource_changes": [{"address": "` + policyPrefix + `aws_iam_policy.x", "type": "aws_iam_policy", "change": {"actions": ["update"], "after": null}}]}`,
		"消して作り直す変更で after が無い": `{"resource_changes": [{"address": "` + policyPrefix + `aws_iam_policy.x", "type": "aws_iam_policy", "change": {"actions": ["delete", "create"]}}]}`,
		"resource_changes が無い": `{}`,
		"policy が文字列でない":       `{"resource_changes": [{"address": "` + policyPrefix + `aws_iam_policy.x", "type": "aws_iam_policy", "change": {"after": {"policy": null}}}]}`,
		"Statement が空の配列":      `{"resource_changes": [{"address": "` + policyPrefix + `aws_iam_policy.x", "type": "aws_iam_policy", "change": {"after": {"policy": "{\"Statement\": []}"}}}]}`,
		"Statement が null":     `{"resource_changes": [{"address": "` + policyPrefix + `aws_iam_policy.x", "type": "aws_iam_policy", "change": {"after": {"policy": "{\"Statement\": null}"}}}]}`,
		"Statement が文として読めない":  `{"resource_changes": [{"address": "` + policyPrefix + `aws_iam_policy.x", "type": "aws_iam_policy", "change": {"after": {"policy": "{\"Statement\": 1}"}}}]}`,
	} {
		t.Run(name+"なら、入力の誤り", func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, "env-a-identity.json"), []byte(body), 0o600))

			_, err := readStatements(dir, "env-a-identity")
			require.ErrorIs(t, err, errInput)
		})
	}

	t.Run("root の plan が無ければ、入力の誤り", func(t *testing.T) {
		t.Parallel()

		_, err := readStatements(t.TempDir(), "env-a-identity")
		require.ErrorIs(t, err, errInput)
	})
}

func Test_unmarshalOneOrMany(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		raw  string
		want []string
	}{
		"配列":   {`["a", "b"]`, []string{"a", "b"}},
		"1つの値": {`"a"`, []string{"a"}},
	} {
		t.Run(name+"を並びとして読む", func(t *testing.T) {
			t.Parallel()

			var got []string
			require.NoError(t, unmarshalOneOrMany(json.RawMessage(tc.raw), &got))
			assert.Equal(t, tc.want, got)
		})
	}

	for name, raw := range map[string]string{"型が違う値": `1`, "型が違う要素": `["a", 1]`, "空": ``} {
		t.Run(name+"なら誤り", func(t *testing.T) {
			t.Parallel()

			var got []string
			require.Error(t, unmarshalOneOrMany(json.RawMessage(raw), &got))
		})
	}
}

func Test_replaceBounded(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string][4]string{
		"両端と区切りに挟まれた所だけを置き換える":     {"a-ab-a:ba/a", "a", "X", "X-ab-X:ba/X"},
		"区切りに挟まれない所は置き換えない":        {"dev2-devx", "dev", "X", "dev2-devx"},
		"見送った一致の直後も前の文字で判断する":      {"role/devdev-*", "dev", "X", "role/devdev-*"},
		"重なった一致の後ろが区切りに挟まれれば置き換える": {"aa-a", "a", "X", "aa-X"},
		"見送った一致に重なる後ろの一致を置き換える":    {"xa-a-a", "a-a", "X", "xa-X"},
		"* も区切りに数える":               {"a*", "a", "X", "X*"},
		"現れなければそのまま":               {"abc", "z", "X", "abc"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc[3], replaceBounded(tc[0], tc[1], tc[2]))
		})
	}
}

func Test_expand(t *testing.T) {
	t.Parallel()

	t.Run("記号を root の値で置き換え、知らない記号は残す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "arn:aws:x:{other}", expand("arn:{partition}:x:{other}", map[string]string{"partition": "aws"}))
	})
}

func Test_observed(t *testing.T) {
	t.Parallel()

	values := map[string]string{"partition": "aws", "account_id": "111111111111", "env": "a"}

	t.Run("Resource を記号へ戻し、並べて重複を除く", func(t *testing.T) {
		t.Parallel()

		st := statement{Sid: "S", Effect: "Allow", Action: json.RawMessage(`"X:A"`), Resource: json.RawMessage(`["arn:aws:s3:::a-111111111111", "arn:aws:s3:::a-111111111111"]`)}
		got, err := observed(st, "p", values)
		require.NoError(t, err)
		assert.Equal(t, []string{"x:a"}, got.Actions)
		assert.Equal(t, []string{"arn:{partition}:s3:::{env}-{account_id}"}, got.Resources)
	})

	t.Run("記号へ一意に戻せない Resource は誤り", func(t *testing.T) {
		t.Parallel()

		st := statement{Sid: "S", Effect: "Allow", Action: json.RawMessage(`"x:A"`), Resource: json.RawMessage(`"arn:aws:s3:::{env}-a"`)}
		_, err := observed(st, "p", values)
		require.Error(t, err)
	})

	t.Run("Action が読めなければ入力の誤り", func(t *testing.T) {
		t.Parallel()

		_, err := observed(statement{Sid: "S", Action: json.RawMessage(`1`), Resource: json.RawMessage(`"r"`)}, "p", values)
		require.ErrorIs(t, err, errInput)
	})
}

func Test_sameCombo(t *testing.T) {
	t.Parallel()

	base := combo{Actions: []string{"a"}, Resources: []string{"r"}, Condition: json.RawMessage("null")}

	t.Run("Action・Resource・Condition が同じなら同じ。address と Sid は比べない", func(t *testing.T) {
		t.Parallel()

		other := base
		other.Address, other.Sid, other.Condition = "x", "y", json.RawMessage(" null")
		assert.True(t, sameCombo(base, other))
	})

	for name, mutate := range map[string]func(*combo){
		"Action が違う":    func(c *combo) { c.Actions = []string{"b"} },
		"Resource が違う":  func(c *combo) { c.Resources = []string{"r", "s"} },
		"Condition が違う": func(c *combo) { c.Condition = json.RawMessage("{}") },
	} {
		t.Run(name+"なら違う", func(t *testing.T) {
			t.Parallel()

			other := base
			mutate(&other)
			assert.False(t, sameCombo(base, other))
		})
	}
}

func Test_declaredCombo(t *testing.T) {
	t.Parallel()

	d := soundDeclValue(t)

	for name, tc := range map[string]struct {
		r     row
		found bool
	}{
		"例外の行は、その ID の組から引く":             {row{Address: `aws_iam_role_policy.this["cleanup"]`, Sid: "ReadEastKeys", Basis: "R1"}, true},
		"S3 object の行は、S3 object の組から引く": {row{Address: `aws_iam_role_policy.this["plan"]`, Sid: "WritePlanOutput", Basis: s3ObjectBasis}, true},
		"別の ID の組は引かない":                  {row{Address: `aws_iam_role_policy.this["cleanup"]`, Sid: "ReadKeys", Basis: "G2"}, false},
		"直す途中の行は組を持たない":                  {row{Address: `aws_iam_policy.boundary["x"]`, Sid: "Publish", Basis: "直す途中（群9）"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			c, ok := declaredCombo(d, tc.r)
			assert.Equal(t, tc.found, ok)

			if ok {
				assert.Equal(t, tc.r.Sid, c.Sid)
			}
		})
	}
}

func Test_confirmedRow(t *testing.T) {
	t.Parallel()

	d := soundDeclValue(t)

	for basis, want := range map[string]bool{"R1": true, s3ObjectBasis: true, "直す途中（群9）": false, "R9": false} {
		t.Run("basis "+basis+" が確定した行かを返す", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, confirmedRow(d, row{Basis: basis}))
		})
	}
}

func plansOf(t *testing.T, plans map[string]map[string][]map[string]any) map[string]map[string][]statement {
	t.Helper()

	dir := writePlans(t, plans)
	out := map[string]map[string][]statement{}

	for root := range plans {
		sts, err := readStatements(dir, root)
		require.NoError(t, err)

		out[root] = sts
	}

	return out
}

func Test_compareRow(t *testing.T) {
	t.Parallel()

	d := soundDeclValue(t)
	keys := d.Statements[0]

	t.Run("宣言の組を root ごとに展開して plan と同じなら差は無い。固定の値の ARN も一致する", func(t *testing.T) {
		t.Parallel()

		p := plansOf(t, soundPlans(t))
		assert.Empty(t, compareRow(d, p, keys))
		assert.Empty(t, compareRow(d, p, d.Statements[1]))
	})

	t.Run("root ごとに差を出す", func(t *testing.T) {
		t.Parallel()

		plans := soundPlans(t)
		plans["env-b-identity"][`aws_iam_role_policy.this["cleanup"]`][0]["Action"] = []string{"kms:DescribeKey", "kms:Decrypt"}
		delete(plans["env-a-identity"], `aws_iam_role_policy.this["cleanup"]`)

		got := compareRow(d, plansOf(t, plans), keys)
		require.Len(t, got, 2)
		assert.Contains(t, got[0], "env-a-identity の文が 0 件です")
		assert.Contains(t, got[1], "env-b-identity の plan の文が組と違います")
	})

	t.Run("宣言の2つの Resource が展開して同じ ARN になっても、集合として比べる", func(t *testing.T) {
		t.Parallel()

		dup := soundDeclValue(t)
		dup.ExceptionRows = maps.Clone(dup.ExceptionRows)
		dup.ExceptionRows["R1"] = slices.Clone(dup.ExceptionRows["R1"])
		c := dup.ExceptionRows["R1"][0]
		c.Resources = []string{"arn:{partition}:kms:{region}:{account_id}:key/*", "arn:aws:kms:ap-northeast-1:{account_id}:key/*"}
		dup.ExceptionRows["R1"][0] = c
		assert.Empty(t, compareRow(dup, plansOf(t, soundPlans(t)), keys))
	})

	t.Run("宣言に組が無ければそう出す", func(t *testing.T) {
		t.Parallel()

		got := compareRow(d, plansOf(t, soundPlans(t)), row{Address: "x", Sid: "y", Basis: "R1"})
		assert.Equal(t, []string{"宣言に組がありません"}, got)
	})

	t.Run("文の Action が読めなければ、その root の差として出す", func(t *testing.T) {
		t.Parallel()

		plans := soundPlans(t)
		plans["env-a-identity"][`aws_iam_role_policy.this["cleanup"]`][0]["Action"] = 1

		got := compareRow(d, plansOf(t, plans), keys)
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "env-a-identity:")
	})
}

func Test_raw(t *testing.T) {
	t.Parallel()

	t.Run("Action を小文字にして並べ、Resource は記号へ戻さず並べ、Condition が無ければ null", func(t *testing.T) {
		t.Parallel()

		got, err := raw(statement{Sid: "S", Effect: "Allow", Action: json.RawMessage(`["X:B", "x:a", "x:A"]`), Resource: json.RawMessage(`["r2", "r1"]`)}, "p")
		require.NoError(t, err)
		assert.Equal(t, combo{Address: "p", Sid: "S", Actions: []string{"x:a", "x:b"}, Resources: []string{"r1", "r2"}, Condition: json.RawMessage("null")}, got)
	})

	t.Run("Condition のキーが null の値を持てば、キーの無い文と区別し、同じ Resource は1つにする", func(t *testing.T) {
		t.Parallel()

		got, err := raw(statement{Effect: "Allow", Action: json.RawMessage(`"a"`), Resource: json.RawMessage(`["r", "r"]`), Condition: json.RawMessage(`null`)}, "p")
		require.NoError(t, err)
		assert.NotEqual(t, "null", string(got.Condition))
		assert.Equal(t, []string{"r"}, got.Resources)
	})

	t.Run("Condition を持てばその値を、Allow でなければ null と一致しない値を持つ", func(t *testing.T) {
		t.Parallel()

		withCond, err := raw(statement{Effect: "Allow", Action: json.RawMessage(`"a"`), Resource: json.RawMessage(`"r"`), Condition: json.RawMessage(`{}`)}, "p")
		require.NoError(t, err)
		assert.JSONEq(t, `{}`, string(withCond.Condition))

		deny, err := raw(statement{Effect: "Deny", Action: json.RawMessage(`"a"`), Resource: json.RawMessage(`"r"`)}, "p")
		require.NoError(t, err)
		assert.NotEqual(t, "null", string(deny.Condition))
	})

	for name, st := range map[string]statement{
		"Resource が読めない":     {Action: json.RawMessage(`"a"`), Resource: json.RawMessage(`{}`)},
		"Action が空":          {Action: json.RawMessage(`[]`), Resource: json.RawMessage(`"r"`)},
		"Action が null":      {Action: json.RawMessage(`null`), Resource: json.RawMessage(`"r"`)},
		"Action が空の文字列":      {Action: json.RawMessage(`""`), Resource: json.RawMessage(`"r"`)},
		"Action の要素が null":   {Action: json.RawMessage(`[null]`), Resource: json.RawMessage(`"r"`)},
		"Resource の要素が空の文字列": {Action: json.RawMessage(`"a"`), Resource: json.RawMessage(`["r", ""]`)},
		"Resource が空":        {Action: json.RawMessage(`"a"`), Resource: json.RawMessage(`[]`)},
		"NotAction を併せ持つ":    {Action: json.RawMessage(`"a"`), NotAction: json.RawMessage(`"b"`), Resource: json.RawMessage(`"r"`)},
		"NotResource を併せ持つ":  {Action: json.RawMessage(`"a"`), Resource: json.RawMessage(`"r"`), NotResource: json.RawMessage(`"s"`)},
	} {
		t.Run(name+"なら、組にできない入力の誤り", func(t *testing.T) {
			t.Parallel()

			_, err := raw(st, "p")
			require.ErrorIs(t, err, errInput)
		})
	}
}

func Test_prefixed(t *testing.T) {
	t.Parallel()

	for r, want := range map[string]bool{
		"arn:aws:kms:ap-northeast-1:111111111111:key/*": true,
		"arn:aws:s3:::a-*":                          true,
		"arn:aws:logs:*:111111111111:log-group:a-*": true,
		"arn:*:logs:*:111111111111:log-group:a":     true,
		"arn:aws:logs:*:111111111111:log-group:a":   false,
		"*": false,
		"arn:aws:kms:ap-northeast-1:111111111111:key/abcd": false,
	} {
		t.Run(r+" を数えるかを返す", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, prefixed(r))
		})
	}
}

func Test_observeRow(t *testing.T) {
	t.Parallel()

	d := soundDeclValue(t)
	publish := d.Statements[4]

	t.Run("記号へ戻すと欄の数が変わる ARN も、戻す前の ARN で region の欄だけの * と判断する", func(t *testing.T) {
		t.Parallel()

		values := maps.Clone(d.RootValues)
		values["env-a-identity"] = maps.Clone(values["env-a-identity"])
		values["env-a-identity"]["log_target"] = "111111111111:log-group:demo"
		withTarget := d
		withTarget.RootValues = values

		plans := soundPlans(t)
		plans["env-a-identity"][`aws_iam_policy.boundary["x"]`][0]["Resource"] = "arn:aws:logs:*:111111111111:log-group:demo"

		_, problem := observeRow(withTarget, plansOf(t, plans), publish)
		assert.Contains(t, problem, "env-a-identity の文が接頭辞の ARN を持ちません")
	})

	t.Run("全 root で同じ組なら、その案を返す", func(t *testing.T) {
		t.Parallel()

		got, problem := observeRow(d, plansOf(t, soundPlans(t)), publish)
		assert.Empty(t, problem)
		assert.Equal(t, []string{"arn:{partition}:sns:{region}:{account_id}:{env}-*"}, got.Resources)
	})

	for name, tc := range map[string]struct {
		mutate func(map[string]map[string][]map[string]any)
		want   string
	}{
		"root の間で組が違う": {
			func(p map[string]map[string][]map[string]any) {
				p["env-b-identity"][`aws_iam_policy.boundary["x"]`][0]["Action"] = "sns:Subscribe"
			},
			"root の間で組が違います",
		},
		"文が無い": {
			func(p map[string]map[string][]map[string]any) {
				delete(p["env-a-identity"], `aws_iam_policy.boundary["x"]`)
			},
			"env-a-identity の文が 0 件です",
		},
		"Allow でない": {
			func(p map[string]map[string][]map[string]any) {
				p["env-a-identity"][`aws_iam_policy.boundary["x"]`][0]["Effect"] = "Deny"
			},
			"env-a-identity の文が Condition の無い Allow ではありません",
		},
		"接頭辞の ARN を持たない": {
			func(p map[string]map[string][]map[string]any) {
				p["env-a-identity"][`aws_iam_policy.boundary["x"]`][0]["Resource"] = "arn:aws:sns:ap-northeast-1:111111111111:a-topic"
			},
			"env-a-identity の文が接頭辞の ARN を持ちません",
		},
		"region の欄だけが * の ARN": {
			func(p map[string]map[string][]map[string]any) {
				p["env-a-identity"][`aws_iam_policy.boundary["x"]`][0]["Resource"] = "arn:aws:sns:*:111111111111:a-topic"
			},
			"env-a-identity の文が接頭辞の ARN を持ちません",
		},
		"記号へ戻せない": {
			func(p map[string]map[string][]map[string]any) {
				p["env-a-identity"][`aws_iam_policy.boundary["x"]`][0]["Resource"] = "arn:aws:sns:{env}-*"
			},
			"env-a-identity: Resource arn:aws:sns:{env}-* を記号へ一意に戻せません",
		},
	} {
		t.Run(name+"なら理由を返す", func(t *testing.T) {
			t.Parallel()

			plans := soundPlans(t)
			tc.mutate(plans)

			_, problem := observeRow(d, plansOf(t, plans), publish)
			assert.Contains(t, problem, tc.want)
		})
	}
}
