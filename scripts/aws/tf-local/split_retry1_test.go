package main

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/zclconf/go-cty/cty"
)

const (
	r1PolicyAddr   = "aws_iam_policy.p"
	r1PolicyARN    = "arn:aws:iam::123456789012:policy/p"
	r1AttachAddr   = "aws_iam_role_policy_attachment.a"
	r1RoleAddr     = "aws_iam_role.r"
	r1AllowRoleDoc = `{"Statement":[{"Effect":"Allow","Action":"iam:CreateRole","Resource":"*"}]}`
	r1NotActionDoc = `{"Statement":[{"Effect":"Allow","NotAction":"iam:GetRole","Resource":"*"}]}`
)

// r1PlanOf は、v を JSON にして読んだ retryPlan に、構成の HCL のディレクトリ dir を持たせたものです。
func r1PlanOf(t *testing.T, v map[string]any, dir string) retryPlan {
	t.Helper()
	var p retryPlan
	require.NoError(t, json.Unmarshal([]byte(retryJSON(t, v)), &p))
	p.dir = dir

	return p
}

// r1Change は、retryRC の変更を retryChange に読んだものです。
func r1Change(t *testing.T, address, typ string, actions []string, after, unknown map[string]any) retryChange {
	t.Helper()
	var rc retryChange
	require.NoError(t, json.Unmarshal([]byte(retryJSON(t, retryRC(address, typ, actions, nil, after, unknown))), &rc))

	return rc
}

func Test_retryAttachKnown(t *testing.T) {
	t.Parallel()

	state := map[string]retryStateResource{r1PolicyAddr: {Mode: "managed", Type: managedPolicyType, Values: map[string]any{"arn": r1PolicyARN, "policy": r1AllowRoleDoc}}}
	g := retryGrant{Kind: grantAttach, Address: r1AttachAddr, Role: retryProfile}

	t.Run("prior_state の管理 policy の本文を付ける", func(t *testing.T) {
		t.Parallel()
		got, ok, reason := retryAttachKnown(retryPlan{}, state, g, r1PolicyARN)
		require.Empty(t, reason)
		assert.True(t, ok)
		assert.Equal(t, [3]string{r1PolicyAddr, r1PolicyARN, r1AllowRoleDoc}, [3]string{got.Policy, got.PolicyARN, got.After})
	})

	t.Run("初回に変える管理 policy なら理由を返す", func(t *testing.T) {
		t.Parallel()
		plan := r1PlanOf(t, map[string]any{"resource_changes": []any{retryRC(r1PolicyAddr, managedPolicyType, []string{"update"}, nil, nil, nil)}}, "")
		_, ok, reason := retryAttachKnown(plan, state, g, r1PolicyARN)
		assert.False(t, ok)
		assert.NotEmpty(t, reason)
	})

	t.Run("ARN の管理 policy が state に無ければ理由を返す", func(t *testing.T) {
		t.Parallel()
		_, ok, reason := retryAttachKnown(retryPlan{}, state, g, "arn:aws:iam::123456789012:policy/other")
		assert.False(t, ok)
		assert.NotEmpty(t, reason)
	})
}

func Test_retryAttachCreated(t *testing.T) {
	t.Parallel()

	dir := writeConfigDir(t, map[string]string{"main.tf": "resource \"aws_iam_role_policy_attachment\" \"a\" {\n  role       = \"r\"\n  policy_arn = aws_iam_policy.p.arn\n}\n"})
	plan := r1PlanOf(t, map[string]any{
		"resource_changes": []any{retryRC(r1PolicyAddr, managedPolicyType, []string{"create"}, nil, map[string]any{"policy": r1AllowRoleDoc}, nil)},
		"configuration": map[string]any{"root_module": map[string]any{"resources": []any{
			map[string]any{"address": r1AttachAddr, "expressions": map[string]any{"policy_arn": map[string]any{"references": []string{r1PolicyAddr + ".arn", r1PolicyAddr}}}},
		}}},
	}, dir)
	rc := r1Change(t, r1AttachAddr, attachmentType, []string{"create"}, map[string]any{"role": retryProfile}, map[string]any{"policy_arn": true})
	ev := applyEvents{Completed: map[string][]applyHook{r1PolicyAddr: {{Action: "create", ID: r1PolicyARN, Index: 1}}}}
	g := retryGrant{Kind: grantAttach, Address: r1AttachAddr, Role: retryProfile}

	t.Run("参照から結んだ管理 policy の文書と、付与より前の作成の ARN を付ける", func(t *testing.T) {
		t.Parallel()
		got, ok, reason := retryAttachCreated(plan, map[string]retryStateResource{}, ev, rc, g, 2)
		require.Empty(t, reason)
		assert.True(t, ok)
		assert.Equal(t, [3]string{r1PolicyAddr, r1PolicyARN, r1AllowRoleDoc}, [3]string{got.Policy, got.PolicyARN, got.After})
	})

	t.Run("作成の完了が付与の完了より後なら理由を返す", func(t *testing.T) {
		t.Parallel()
		_, ok, reason := retryAttachCreated(plan, map[string]retryStateResource{}, ev, rc, g, 0)
		assert.False(t, ok)
		assert.NotEmpty(t, reason)
	})

	t.Run("参照を結べなければ理由を返す", func(t *testing.T) {
		t.Parallel()
		_, ok, reason := retryAttachCreated(retryPlan{}, map[string]retryStateResource{}, ev, rc, g, 2)
		assert.False(t, ok)
		assert.NotEmpty(t, reason)
	})
}

func Test_retryDeniedCreate(t *testing.T) {
	t.Parallel()

	op := retryOperations[createRoleAction]
	create := map[string]any{"resource_changes": []any{retryRC(r1RoleAddr, roleType, []string{"create"}, nil, map[string]any{}, nil)}}
	ev := applyEvents{
		Started: map[string][]applyHook{r1RoleAddr: {{Action: "create", Index: 1}}},
		Errored: map[string][]applyHook{r1RoleAddr: {{Action: "create", Index: 2}}},
	}
	deny := applyDeny{Address: r1RoleAddr, Index: 3}

	t.Run("拒まれた作成の変更と開始の位置を返す", func(t *testing.T) {
		t.Parallel()
		rc, start, reason := retryDeniedCreate(r1PlanOf(t, create, ""), ev, deny, op)
		require.Empty(t, reason)
		assert.Equal(t, r1RoleAddr, rc.Address)
		assert.Equal(t, 1, start)
	})

	t.Run("完了の行があれば理由を返す", func(t *testing.T) {
		t.Parallel()
		done := ev
		done.Completed = map[string][]applyHook{r1RoleAddr: {{Action: "create", Index: 4}}}
		_, _, reason := retryDeniedCreate(r1PlanOf(t, create, ""), done, deny, op)
		assert.NotEmpty(t, reason)
	})

	t.Run("変更が作成でなければ理由を返す", func(t *testing.T) {
		t.Parallel()
		update := map[string]any{"resource_changes": []any{retryRC(r1RoleAddr, roleType, []string{"update"}, nil, map[string]any{}, nil)}}
		_, _, reason := retryDeniedCreate(r1PlanOf(t, update, ""), ev, deny, op)
		assert.NotEmpty(t, reason)
	})
}

func Test_retryGrantsEvaluable(t *testing.T) {
	t.Parallel()

	req := retryRequest{Action: createRoleAction, Resource: svcRoleARN}
	for name, c := range map[string]struct {
		grants []retryGrant
		want   bool
	}{
		"完了した変更の本文がどれも評価できれば真":   {[]retryGrant{{After: r1AllowRoleDoc, Done: 0}}, true},
		"完了した変更の本文に評価できない文があれば偽": {[]retryGrant{{After: r1AllowRoleDoc, Done: 0}, {After: r1NotActionDoc, Done: 1}}, false},
		"完了していない変更の本文は評価しない":     {[]retryGrant{{After: r1NotActionDoc, Done: -1}}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, retryGrantsEvaluable(c.grants, req))
		})
	}
}

func Test_retryFirstAllowing(t *testing.T) {
	t.Parallel()

	req := retryRequest{Action: createRoleAction, Resource: svcRoleARN}
	grants := []retryGrant{{Address: "late", After: r1AllowRoleDoc, Done: 2}, {Address: "early", After: r1AllowRoleDoc, Done: 1}, {Address: "never", After: r1AllowRoleDoc, Done: -1}}

	t.Run("開始より前に完了した、許す変更のうち完了の最も早いものを返す", func(t *testing.T) {
		t.Parallel()
		got, ok := retryFirstAllowing(grants, req, 5)
		assert.True(t, ok)
		assert.Equal(t, "early", got)
	})

	t.Run("開始より前に完了した変更が無ければ偽", func(t *testing.T) {
		t.Parallel()
		_, ok := retryFirstAllowing(grants, req, 1)
		assert.False(t, ok)
	})

	t.Run("許さない本文の変更は選ばない", func(t *testing.T) {
		t.Parallel()
		_, ok := retryFirstAllowing([]retryGrant{{Address: "keys", After: svcKeysDoc(t), Done: 0}}, req, 5)
		assert.False(t, ok)
	})
}

func Test_policyRefNames(t *testing.T) {
	t.Parallel()

	t.Run("管理 policy の名前と index の付いた参照と each.key を返す", func(t *testing.T) {
		t.Parallel()
		names, indexed, eachKey, ok := policyRefNames([]string{"aws_iam_policy.p.arn", "aws_iam_policy.p", "each.key", `aws_iam_policy.q["k"].arn`, "aws_iam_role.x"})
		require.True(t, ok)
		assert.Equal(t, map[string]bool{"aws_iam_policy.p": true, "aws_iam_policy.q": true}, names)
		assert.Equal(t, []string{`aws_iam_policy.q["k"]`}, indexed)
		assert.True(t, eachKey)
	})

	for name, refs := range map[string][]string{
		"var の参照":           {"var.policy_arn"},
		"each.value の参照":    {"each.value"},
		"段の多い管理 policy の名前": {"aws_iam_policy.p.q.r"},
	} {
		t.Run(name+"を含めば偽", func(t *testing.T) {
			t.Parallel()
			_, _, _, ok := policyRefNames(refs)
			assert.False(t, ok)
		})
	}
}

func Test_policyRefCandidate(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		indexed []string
		eachKey bool
		key     string
		want    string
		ok      bool
	}{
		"index も each.key も無ければ名前":        {nil, false, "", "aws_iam_policy.p", true},
		"index の付いた参照が1つならそれ":             {[]string{"aws_iam_policy.p[0]"}, false, "", "aws_iam_policy.p[0]", true},
		"each.key なら instance の key を付ける": {nil, true, `["a"]`, `aws_iam_policy.p["a"]`, true},
		"each.key と index の付いた参照が並べば決めない": {[]string{"aws_iam_policy.p[0]"}, true, `["a"]`, "", false},
		"index の付いた参照が2つなら決めない":           {[]string{"aws_iam_policy.p[0]", "aws_iam_policy.p[1]"}, false, "", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, ok := policyRefCandidate("aws_iam_policy.p", c.indexed, c.eachKey, c.key)
			assert.Equal(t, c.ok, ok)
			assert.Equal(t, c.want, got)
		})
	}
}

func Test_configResourceAttr(t *testing.T) {
	t.Parallel()

	dir := writeConfigDir(t, map[string]string{
		"main.tf":       "resource \"aws_iam_role\" \"r\" {\n  permissions_boundary = aws_iam_policy.p.arn\n}\nresource \"aws_iam_role\" \"other\" {}\n",
		"note.txt":      "{",
		".hidden.tf":    "resource {",
		"bad.tf":        "resource {",
		"saved.tf.json": "{}",
	})
	root, err := os.OpenRoot(dir)
	require.NoError(t, err)
	t.Cleanup(func() { _ = root.Close() })
	entries, err := fs.ReadDir(root.FS(), ".")
	require.NoError(t, err)
	entry := func(t *testing.T, name string) fs.DirEntry {
		t.Helper()
		for _, e := range entries {
			if e.Name() == name {
				return e
			}
		}
		require.FailNow(t, name+" がありません")

		return nil
	}

	t.Run("構成のファイルの block の数と attr の式を返す", func(t *testing.T) {
		t.Parallel()
		n, expr, ok := configResourceAttr(root, entry(t, "main.tf"), "aws_iam_role", "r", "permissions_boundary")
		require.True(t, ok)
		assert.Equal(t, 1, n)
		assert.NotNil(t, expr)
	})

	for _, name := range []string{"note.txt", ".hidden.tf"} {
		t.Run(name+" は構成として読まず0件", func(t *testing.T) {
			t.Parallel()
			n, expr, ok := configResourceAttr(root, entry(t, name), "aws_iam_role", "r", "permissions_boundary")
			assert.True(t, ok)
			assert.Zero(t, n)
			assert.Nil(t, expr)
		})
	}

	for _, name := range []string{"bad.tf", "saved.tf.json"} {
		t.Run(name+" は読めないので偽", func(t *testing.T) {
			t.Parallel()
			_, _, ok := configResourceAttr(root, entry(t, name), "aws_iam_role", "r", "permissions_boundary")
			assert.False(t, ok)
		})
	}

	t.Run("列挙した後に消えた .tf は読めないので偽", func(t *testing.T) {
		t.Parallel()
		goneDir := writeConfigDir(t, map[string]string{"gone.tf": "resource \"aws_iam_role\" \"r\" {}\n"})
		goneRoot, err := os.OpenRoot(goneDir)
		require.NoError(t, err)
		t.Cleanup(func() { _ = goneRoot.Close() })
		listed, err := fs.ReadDir(goneRoot.FS(), ".")
		require.NoError(t, err)
		require.Len(t, listed, 1)
		require.NoError(t, os.Remove(filepath.Join(goneDir, "gone.tf")))
		n, expr, ok := configResourceAttr(goneRoot, listed[0], "aws_iam_role", "r", "permissions_boundary")
		assert.False(t, ok)
		assert.Zero(t, n)
		assert.Nil(t, expr)
	})
}

func Test_scopePolicyARN(t *testing.T) {
	t.Parallel()

	for src, want := range map[string]string{
		"aws_iam_policy.p.arn":      "aws_iam_policy.p",
		"aws_iam_policy.p[0].arn":   "aws_iam_policy.p[0]",
		`aws_iam_policy.p["k"].arn`: `aws_iam_policy.p["k"]`,
		"aws_iam_policy.p.id":       "",
		"aws_iam_role.p.arn":        "",
	} {
		t.Run(src+" の参照する instance を返す", func(t *testing.T) {
			t.Parallel()
			tr, diags := hclsyntax.ParseTraversalAbs([]byte(src), "x", hcl.InitialPos)
			require.False(t, diags.HasErrors())
			got, ok := scopePolicyARN(tr)
			assert.Equal(t, want != "", ok)
			assert.Equal(t, want, got)
		})
	}
}

func Test_literalIndex(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		tr   hcl.Traverser
		want string
	}{
		"負でない整数":     {hcl.TraverseIndex{Key: cty.NumberIntVal(2)}, "[2]"},
		"文字列":        {hcl.TraverseIndex{Key: cty.StringVal("k")}, `["k"]`},
		"負の整数":       {hcl.TraverseIndex{Key: cty.NumberIntVal(-1)}, ""},
		"整数でない数":     {hcl.TraverseIndex{Key: cty.NumberFloatVal(1.5)}, ""},
		"bool":       {hcl.TraverseIndex{Key: cty.True}, ""},
		"未確定の値":      {hcl.TraverseIndex{Key: cty.UnknownVal(cty.String)}, ""},
		"index でない段": {hcl.TraverseAttr{Name: "arn"}, ""},
	} {
		t.Run(name+"の index の形を返す", func(t *testing.T) {
			t.Parallel()
			got, ok := literalIndex(c.tr)
			assert.Equal(t, c.want != "", ok)
			assert.Equal(t, c.want, got)
		})
	}
}

func Test_eachPolicyARN(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		src, key, want string
	}{
		"each.key を key に置き換える":    {"aws_iam_policy.p[each.key].arn", `["a"]`, `aws_iam_policy.p["a"]`},
		"key が空なら決めない":             {"aws_iam_policy.p[each.key].arn", "", ""},
		"each.value の index は決めない": {"aws_iam_policy.p[each.value].arn", `["a"]`, ""},
		"arn でない属性は決めない":           {"aws_iam_policy.p[each.key].id", `["a"]`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			expr, diags := hclsyntax.ParseExpression([]byte(c.src), "x", hcl.InitialPos)
			require.False(t, diags.HasErrors())
			rel, ok := expr.(*hclsyntax.RelativeTraversalExpr)
			require.True(t, ok)
			got, ok := eachPolicyARN(rel, c.key)
			assert.Equal(t, c.want != "", ok)
			assert.Equal(t, c.want, got)
		})
	}
}

func Test_applyEvents_add(t *testing.T) {
	t.Parallel()

	line := func(t *testing.T, raw string) applyHookLine {
		t.Helper()
		var l applyHookLine
		require.NoError(t, json.Unmarshal([]byte(raw), &l))

		return l
	}
	ev := applyEvents{Started: map[string][]applyHook{}, Completed: map[string][]applyHook{}, Errored: map[string][]applyHook{}}
	ev.add(line(t, `{"type":"apply_start","hook":{"resource":{"addr":"`+r1RoleAddr+`"},"action":"create"}}`), 1)
	ev.add(line(t, `{"type":"apply_complete","hook":{"resource":{"addr":"`+r1RoleAddr+`"},"action":"create","id_value":"x"}}`), 2)
	ev.add(line(t, `{"type":"diagnostic","diagnostic":{"severity":"error","summary":`+retryJSON(t, retrySDKDeny)+`,"address":"`+r1AttachAddr+`"}}`), 3)
	ev.add(line(t, `{"type":"diagnostic","diagnostic":{"severity":"warning","summary":"w"}}`), 4)
	ev.add(line(t, `{"type":"apply_errored"}`), 5)

	assert.Equal(t, []applyHook{{Action: "create", Index: 1}}, ev.Started[r1RoleAddr])
	assert.Equal(t, []applyHook{{Action: "create", ID: "x", Index: 2}}, ev.Completed[r1RoleAddr])
	assert.Empty(t, ev.Errored, "hook の無い行は数えない")
	require.Len(t, ev.Denies, 1, "warning の診断は数えない")
	assert.Equal(t, r1AttachAddr, ev.Denies[0].Address)
	assert.Equal(t, 3, ev.Denies[0].Index)
	assert.Equal(t, attachAction, ev.Denies[0].Fields["action"])
}

func Test_diagnosticFields(t *testing.T) {
	t.Parallel()

	t.Run("summary の SDK の error の項目を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, attachAction, diagnosticFields(retrySDKDeny, "")["action"])
	})

	t.Run("summary を読めなければ detail から取る", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, attachAction, diagnosticFields("x", retrySDKDeny)["action"])
	})

	t.Run("どちらも読めなければ空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, diagnosticFields("x", "y"))
	})
}
