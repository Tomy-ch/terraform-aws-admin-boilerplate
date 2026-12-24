package main

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	r2Role       = "me"
	r2RoleARN    = "arn:aws:iam::123456789012:role/me"
	r2InlineAdr  = "aws_iam_role_policy.me"
	r2PolicyARN  = "arn:aws:iam::123456789012:policy/p"
	r2CreateDoc  = `{"Statement":[{"Effect":"Allow","Action":"iam:CreatePolicy","Resource":"arn:aws:iam::123456789012:policy/*"}]}`
	r2GetRoleDoc = `{"Statement":[{"Effect":"Allow","Action":"iam:GetRole","Resource":"*"}]}`
)

// r2Change は、address・型・actions・after の変更です。
func r2Change(address, typ, actions string, after map[string]any) retryChange {
	rc := retryChange{Address: address, Mode: "managed", Type: typ}
	rc.Change.Actions = []string{actions}
	rc.Change.After = after

	return rc
}

// r2InlineState は、role me の inline policy（本文 doc）と role me を持つ state です。
func r2InlineState(doc string) map[string]retryStateResource {
	return map[string]retryStateResource{
		r2InlineAdr:       {Address: r2InlineAdr, Mode: "managed", Type: inlinePolicyType, Values: map[string]any{"role": r2Role, "policy": doc}},
		"aws_iam_role.me": {Address: "aws_iam_role.me", Mode: "managed", Type: roleType, Values: map[string]any{"name": r2Role, "arn": r2RoleARN}},
	}
}

func r2InlineGrant(after string) retryGrant {
	return retryGrant{Kind: grantInline, Address: r2InlineAdr, Role: r2Role, After: after}
}

func Test_retryRoleWrites_add(t *testing.T) {
	t.Parallel()

	newWrites := func() retryRoleWrites {
		return retryRoleWrites{role: r2Role, inline: map[string]string{}, attached: map[string]bool{}}
	}

	t.Run("inline policy の名前と正規化した本文を足す", func(t *testing.T) {
		t.Parallel()
		w := newWrites()
		rc := r2Change(r2InlineAdr, inlinePolicyType, "update", map[string]any{"name": "n", "policy": r2GetRoleDoc})
		require.True(t, w.add(retryPlan{}, retryEvidence{}, nil, rc))
		assert.Equal(t, map[string]string{"n": canonicalJSON(r2GetRoleDoc)}, w.inline)
	})

	t.Run("state の付与と同じ付与の作成は ARN を足す", func(t *testing.T) {
		t.Parallel()
		w := newWrites()
		rc := r2Change("aws_iam_role_policy_attachment.a", attachmentType, "create", map[string]any{"role": r2Role, "policy_arn": r2PolicyARN})
		state := map[string]retryStateResource{rc.Address: {Type: attachmentType, Values: map[string]any{"role": r2Role, "policy_arn": r2PolicyARN}}}
		require.True(t, w.add(retryPlan{}, retryEvidence{}, state, rc))
		assert.Equal(t, map[string]bool{r2PolicyARN: true}, w.attached)
	})

	t.Run("本文が JSON の object でない inline policy は false", func(t *testing.T) {
		t.Parallel()
		rc := r2Change(r2InlineAdr, inlinePolicyType, "create", map[string]any{"name": "n", "policy": "x"})
		assert.False(t, newWrites().add(retryPlan{}, retryEvidence{}, nil, rc))
	})

	t.Run("付与の更新は false", func(t *testing.T) {
		t.Parallel()
		rc := r2Change("aws_iam_role_policy_attachment.a", attachmentType, "update", map[string]any{"role": r2Role, "policy_arn": r2PolicyARN})
		state := map[string]retryStateResource{rc.Address: {Type: attachmentType, Values: map[string]any{"role": r2Role, "policy_arn": r2PolicyARN}}}
		assert.False(t, newWrites().add(retryPlan{}, retryEvidence{}, state, rc))
	})
}

func Test_retryEffectiveGrants(t *testing.T) {
	t.Parallel()

	g := r2InlineGrant(r2CreateDoc)

	t.Run("2回目に書き込まない変更が state で効いていれば、それを返す", func(t *testing.T) {
		t.Parallel()
		grants, effective, reason := retryEffectiveGrants(r2InlineState(r2CreateDoc), retryEvidence{Grants: []retryGrant{g}})
		assert.Empty(t, reason)
		assert.Equal(t, map[string]retryGrant{g.Address: g}, grants)
		assert.Equal(t, []retryGrant{g}, effective)
	})

	t.Run("2回目に書き込む変更は state を確かめず、効いている変更に数えない", func(t *testing.T) {
		t.Parallel()
		grants, effective, reason := retryEffectiveGrants(nil, retryEvidence{Grants: []retryGrant{g}, Pending: []string{g.Address}})
		assert.Empty(t, reason)
		assert.Contains(t, grants, g.Address)
		assert.Empty(t, effective)
	})

	t.Run("state の本文が変更後と違えば理由を返す", func(t *testing.T) {
		t.Parallel()
		_, _, reason := retryEffectiveGrants(r2InlineState(r2GetRoleDoc), retryEvidence{Grants: []retryGrant{g}})
		assert.NotEmpty(t, reason)
	})
}

func Test_retryDenialInEffect(t *testing.T) {
	t.Parallel()

	req := retryRequest{Action: createPolicyAction, Resource: "arn:aws:iam::123456789012:policy/x"}
	d := retryDenial{Address: "aws_iam_policy.x", Request: req, Grant: r2InlineAdr}
	state := r2InlineState(r2CreateDoc)

	t.Run("Allow を足した変更が効いていれば空を返す", func(t *testing.T) {
		t.Parallel()
		g := r2InlineGrant(r2CreateDoc)
		ev := retryEvidence{Grants: []retryGrant{g}}
		assert.Empty(t, retryDenialInEffect(state, ev, map[string]retryGrant{g.Address: g}, []retryGrant{g}, d))
	})

	t.Run("Allow を足した変更の記録が無ければ理由を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "拒まれた操作への Allow を足した権限の変更の記録がありません",
			retryDenialInEffect(state, retryEvidence{}, map[string]retryGrant{}, nil, d))
	})

	t.Run("変更後の本文が要求を許さなければ理由を返す", func(t *testing.T) {
		t.Parallel()
		g := r2InlineGrant(r2GetRoleDoc)
		ev := retryEvidence{Grants: []retryGrant{g}}
		assert.Equal(t, "権限の変更が、拒まれた操作への Allow を足したものではありません",
			retryDenialInEffect(state, ev, map[string]retryGrant{g.Address: g}, nil, d))
	})
}

func Test_retryValueRefKept(t *testing.T) {
	t.Parallel()

	const ref = "aws_iam_policy.p"
	state := map[string]retryStateResource{ref: {Type: managedPolicyType, Values: map[string]any{"arn": r2PolicyARN}}}
	d := retryDenial{ValueRef: ref, Request: retryRequest{ConditionValue: r2PolicyARN}}
	for name, c := range map[string]struct {
		d       retryDenial
		created map[string]string
		want    bool
	}{
		"参照から結んでいない拒否は真":                {retryDenial{}, nil, true},
		"state の ARN が条件の値と作成の記録に同じなら真": {d, map[string]string{ref: r2PolicyARN}, true},
		"作成の記録の ARN が違えば偽":              {d, map[string]string{ref: "arn:aws:iam::123456789012:policy/q"}, false},
		"条件の値が state の ARN と違えば偽":       {retryDenial{ValueRef: ref, Request: retryRequest{ConditionValue: "x"}}, map[string]string{ref: r2PolicyARN}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, retryValueRefKept(state, retryEvidence{Created: c.created}, c.d))
		})
	}
}

func Test_retryUnknownResolved(t *testing.T) {
	t.Parallel()

	p := retryParsePlan(t, retryFirstPlan(t))
	ref, ok := retryPolicyRef(p, retryAttachAdr, "policy_arn")
	require.True(t, ok)
	state := map[string]retryStateResource{ref: {Type: managedPolicyType, Values: map[string]any{"arn": r2PolicyARN}}}
	ev := retryEvidence{Created: map[string]string{ref: r2PolicyARN}}

	t.Run("参照の管理 policy の state と作成の記録の ARN に一致すれば真", func(t *testing.T) {
		t.Parallel()
		assert.True(t, retryUnknownResolved(p, ev, state, retryAttachAdr, "policy_arn", r2PolicyARN))
	})

	t.Run("2回目の値が ARN と違えば偽", func(t *testing.T) {
		t.Parallel()
		assert.False(t, retryUnknownResolved(p, ev, state, retryAttachAdr, "policy_arn", "x"))
	})

	t.Run("参照を結べなければ偽", func(t *testing.T) {
		t.Parallel()
		assert.False(t, retryUnknownResolved(retryPlan{}, ev, state, retryAttachAdr, "policy_arn", r2PolicyARN))
	})
}

func Test_retryUpdateKept(t *testing.T) {
	t.Parallel()

	update := func(id, before, after string) retryChange {
		rc := r2Change("aws_x.a", "aws_x", "update", map[string]any{"id": id, "v": after, "w": "same"})
		rc.Change.Before = map[string]any{"id": id, "v": before, "w": "same"}

		return rc
	}
	for name, c := range map[string]struct {
		rc1, rc2 retryChange
		want     string
	}{
		"作成なら確かめない":              {r2Change("aws_x.a", "aws_x", "create", nil), update("2", "a", "b"), ""},
		"同じ id の同じ位置の更新は保つ":      {update("1", "a", "b"), update("1", "a", "c"), ""},
		"id が違えば理由を返す":           {update("1", "a", "b"), update("2", "a", "b"), "2回目の plan の更新の対象が初回と違います"},
		"初回に書き換えなかった位置の更新は理由を返す": {update("1", "a", "b"), func() retryChange { rc := update("1", "a", "a"); rc.Change.After["w"] = "x"; return rc }(), "2回目の plan の更新が、初回に書き換えなかった位置を書き換えます"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, retryUpdateKept(c.rc1, c.rc2))
		})
	}
}

func Test_retryBlocksUnknown(t *testing.T) {
	t.Parallel()

	blocks := []json.RawMessage{json.RawMessage(`{"name":{"constant_value":"x"}}`)}
	for name, c := range map[string]struct {
		u    any
		want bool
	}{
		"式を持つ子が未確定なら当たる":      {[]any{map[string]any{"name": true}}, true},
		"式を持たない子だけの未確定は当たらない": {[]any{map[string]any{"id": true}}, false},
		"要素の数が違えば当たる":         {[]any{map[string]any{"id": true}, map[string]any{"id": true}}, true},
		"配列でなければ当たる":          {map[string]any{"name": true}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, retryBlocksUnknown(blocks, c.u))
		})
	}
}

func Test_retryChangedMapPaths(t *testing.T) {
	t.Parallel()

	t.Run("値の違う鍵と、未確定でない鍵の有無の違いを集める", func(t *testing.T) {
		t.Parallel()
		into := map[string]bool{}
		retryChangedMapPaths(map[string]any{"a": "1", "b": "x", "c/d": "1"}, map[string]any{"a": "2", "c/d": "1", "e": "y"}, nil, "", into)
		assert.Equal(t, map[string]bool{"/a": true, "/b": true, "/e": true}, into)
	})

	t.Run("未確定の鍵は有無が違っても未確定の位置として集め、鍵の / を ~1 にする", func(t *testing.T) {
		t.Parallel()
		into := map[string]bool{}
		retryChangedMapPaths(map[string]any{}, map[string]any{}, map[string]any{"x/y": true}, "/r", into)
		assert.Equal(t, map[string]bool{"/r/x~1y": true}, into)
	})
}

func Test_retryChangedListPaths(t *testing.T) {
	t.Parallel()

	t.Run("共通の長さは添字ごとに比べ、増えた位置を変更にする", func(t *testing.T) {
		t.Parallel()
		into := map[string]bool{}
		retryChangedListPaths([]any{"a", "b"}, []any{"a", "c", "d"}, nil, "/l", into)
		assert.Equal(t, map[string]bool{"/l/1": true, "/l/2": true}, into)
	})

	t.Run("減った位置を変更にする", func(t *testing.T) {
		t.Parallel()
		into := map[string]bool{}
		retryChangedListPaths([]any{"a", "b"}, []any{"a"}, nil, "", into)
		assert.Equal(t, map[string]bool{"/1": true}, into)
	})
}

func Test_retryMapEqual(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		v1, v2 map[string]any
		u1, u2 any
		want   bool
	}{
		"同じ鍵と値なら同じ":      {map[string]any{"a": "1"}, map[string]any{"a": "1"}, nil, nil, true},
		"鍵の有無が違えば違う":     {map[string]any{"a": "1"}, map[string]any{}, nil, nil, false},
		"両方で同じ位置の未確定は同じ": {map[string]any{}, map[string]any{}, map[string]any{"a": true}, map[string]any{"a": true}, true},
		"片方だけの未確定は違う":    {map[string]any{"a": "1"}, map[string]any{}, nil, map[string]any{"a": true}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, retryMapEqual(c.v1, c.u1, c.v2, c.u2))
		})
	}
}

func Test_retryListEqual(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		v1, v2 []any
		want   bool
	}{
		"同じ要素なら同じ": {[]any{"a", "b"}, []any{"a", "b"}, true},
		"長さが違えば違う": {[]any{"a"}, []any{"a", "b"}, false},
		"要素が違えば違う": {[]any{"a", "b"}, []any{"a", "c"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, retryListEqual(c.v1, nil, c.v2, nil))
		})
	}
}

func Test_policyStatements(t *testing.T) {
	t.Parallel()

	t.Run("文の配列を返す", func(t *testing.T) {
		t.Parallel()
		got, ok := policyStatements(`{"Statement":[{"Effect":"Allow"},{"Effect":"Deny"}]}`)
		require.True(t, ok)
		assert.Len(t, got, 2)
	})

	t.Run("1つの文の object は1要素の配列にする", func(t *testing.T) {
		t.Parallel()
		got, ok := policyStatements(`{"Statement":{"Effect":"Allow"}}`)
		require.True(t, ok)
		require.Len(t, got, 1)
		assert.JSONEq(t, `"Allow"`, string(got[0]["Effect"]))
	})

	for name, doc := range map[string]string{
		"JSON でない":        "x",
		"Statement が文でない": `{"Statement":"x"}`,
	} {
		t.Run(name+"なら false", func(t *testing.T) {
			t.Parallel()
			_, ok := policyStatements(doc)
			assert.False(t, ok)
		})
	}
}

func Test_statementAllows(t *testing.T) {
	t.Parallel()

	req := retryRequest{Action: createPolicyAction, Resource: r2PolicyARN}
	st := func(t *testing.T, raw string) map[string]json.RawMessage {
		t.Helper()
		var m map[string]json.RawMessage
		require.NoError(t, json.Unmarshal([]byte(raw), &m))

		return m
	}
	for name, c := range map[string]struct {
		raw                    string
		match, determinate, ok bool
	}{
		"要求に当たる Allow は許す":                  {`{"Effect":"Allow","Action":"iam:CreatePolicy","Resource":"*"}`, true, true, true},
		"要求に当たらない文は評価できて許さない":               {`{"Effect":"Allow","Action":"iam:GetRole","Resource":"*"}`, false, true, true},
		"要求に当たる Deny は評価できない":               {`{"Effect":"Deny","Action":"iam:*","Resource":"*"}`, false, false, true},
		"NotAction の文は評価できない":               {`{"Effect":"Allow","NotAction":"iam:GetRole","Resource":"*"}`, false, false, true},
		"Effect が Allow でも Deny でもなければ読めない": {`{"Effect":"Maybe","Action":"iam:*","Resource":"*"}`, false, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			match, determinate, ok := statementAllows(st(t, c.raw), req)
			assert.Equal(t, [3]bool{c.match, c.determinate, c.ok}, [3]bool{match, determinate, ok})
		})
	}
}

func Test_statementTargets(t *testing.T) {
	t.Parallel()

	req := retryRequest{Action: "iam:CreatePolicy", Resource: r2PolicyARN}
	for name, c := range map[string]struct {
		actions, resources []string
		want               bool
	}{
		"操作は大文字と小文字を区別せずに当たる":      {[]string{"IAM:createpolicy"}, []string{"*"}, true},
		"resource の wildcard で当たる": {[]string{"iam:*"}, []string{"arn:aws:iam::123456789012:policy/*"}, true},
		"操作が当たらなければ偽":              {[]string{"iam:GetRole"}, []string{"*"}, false},
		"resource が当たらなければ偽":       {[]string{"iam:*"}, []string{"arn:aws:iam::123456789012:role/*"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, statementTargets(c.actions, c.resources, req))
		})
	}
}

func Test_conditionOpAllows(t *testing.T) {
	t.Parallel()

	req := retryRequest{ConditionKey: policyARNKey, ConditionValue: r2PolicyARN}
	keys := func(raw string) map[string]json.RawMessage {
		return map[string]json.RawMessage{policyARNKey: json.RawMessage(raw)}
	}
	for name, c := range map[string]struct {
		op        string
		keys      map[string]json.RawMessage
		match, ok bool
	}{
		"ArnEquals は wildcard で照らす": {"ArnEquals", keys(`"arn:aws:iam::123456789012:policy/*"`), true, true},
		"StringEquals は完全一致だけ当たる":   {"StringEqualsIfExists", keys(`"arn:aws:iam::123456789012:policy/*"`), false, true},
		"知らない演算子は評価できない":            {"StringNotEquals", keys(`"x"`), false, false},
		"要求の条件の鍵でない鍵は評価できない":        {"StringEquals", map[string]json.RawMessage{"aws:x": json.RawMessage(`"x"`)}, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			match, ok := conditionOpAllows(c.op, c.keys, req)
			assert.Equal(t, [2]bool{c.match, c.ok}, [2]bool{match, ok})
		})
	}
}

func Test_conditionValuesHit(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		values  []string
		glob    bool
		hit, ok bool
	}{
		"完全一致の値で当たる":                 {[]string{"x", r2PolicyARN}, false, true, true},
		"glob なら wildcard で当たる":      {[]string{"arn:aws:iam::*:policy/p"}, true, true, true},
		"glob でなければ wildcard で当たらない": {[]string{"arn:aws:iam::*:policy/p"}, false, false, true},
		"policy の変数を含めば評価できない":       {[]string{r2PolicyARN, "${aws:username}"}, false, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			hit, ok := conditionValuesHit(c.values, c.glob, r2PolicyARN)
			assert.Equal(t, [2]bool{c.hit, c.ok}, [2]bool{hit, ok})
		})
	}
}
