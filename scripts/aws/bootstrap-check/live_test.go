package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	liveRunID   = "123456"
	liveAttempt = "2"
	liveHead    = "0123456789abcdef0123456789abcdef01234567"
)

func Test_parseLiveArgs(t *testing.T) {
	t.Parallel()

	ok := []string{"-plan", "p.json", "-project", "tabp", "-region", testRegion, "-run-id", liveRunID, "-run-attempt", liveAttempt, "-head-sha", liveHead}

	t.Run("すべての値が揃えば読む", func(t *testing.T) {
		t.Parallel()

		got, err := parseLiveArgs(append(slices.Clone(ok), "-detail", "d.txt"))
		require.NoError(t, err)
		assert.Equal(t, liveOptions{plan: "p.json", project: "tabp", region: testRegion, runID: liveRunID, runAttempt: liveAttempt, headSHA: liveHead, detail: "d.txt"}, got)
	})

	for name, tc := range map[string]struct {
		args []string
		want error
	}{
		"-plan が無い":             {ok[2:], errUsage},
		"余分な引数":                 {append(slices.Clone(ok), "x"), errUsage},
		"知らない flag":             {append(slices.Clone(ok), "-x"), errUsage},
		"-run-id が数字でない":        {replaceArg(ok, "-run-id", "abc"), errLiveInput},
		"-run-id が 0 で始まる":      {replaceArg(ok, "-run-id", "0"), errLiveInput},
		"-run-attempt が空":       {replaceArg(ok, "-run-attempt", ""), errLiveInput},
		"-head-sha が短い":         {replaceArg(ok, "-head-sha", "0123abc"), errLiveInput},
		"-head-sha が大文字の16進を持つ": {replaceArg(ok, "-head-sha", strings.ToUpper(liveHead)), errLiveInput},
	} {
		t.Run(name+"なら読まない", func(t *testing.T) {
			t.Parallel()

			_, err := parseLiveArgs(tc.args)
			require.ErrorIs(t, err, tc.want)
		})
	}
}

func replaceArg(args []string, flagName, value string) []string {
	out := slices.Clone(args)
	out[slices.Index(out, flagName)+1] = value

	return out
}

func Test_ciPolicyDrift(t *testing.T) {
	t.Parallel()

	n := testNames("")
	change := func(typ, actions string, after map[string]any) planChange {
		var a []string
		require.NoError(t, json.Unmarshal([]byte(actions), &a))

		return planChange{address: "x." + typ, typ: typ, actions: a, after: after}
	}

	assert.Empty(t, ciPolicyDrift(mustChanges(t, identityPlanChanges()), n), "no-op だけの plan に変更は無い")

	for name, tc := range map[string]struct {
		c    planChange
		want []string
	}{
		"CI の policy の更新": {change(typeManagedPolicy, `["update"]`, map[string]any{"name": "tabp-admin-ci-governance-read-3"}),
			[]string{"x.aws_iam_policy update"}},
		"CI の policy の作成": {change(typeManagedPolicy, `["create"]`, map[string]any{"name": "tabp-admin-ci-governance-5"}),
			[]string{"x.aws_iam_policy create"}},
		"CI の role の inline policy の更新": {change(typeRolePolicy, `["update"]`, map[string]any{"role": "tabp-admin-ci-plan"}),
			[]string{"x.aws_iam_role_policy update"}},
		"CI の role の排他の付与の更新": {change(typeRoleAttachments, `["update"]`, map[string]any{"role_name": "tabp-admin-ci-apply-identity"}),
			[]string{"x.aws_iam_role_policy_attachments_exclusive update"}},
		"CI の role の inline policy の排他の更新": {change(typeRolePolicies, `["update"]`, map[string]any{"role_name": "tabp-admin-ci-unlock"}),
			[]string{"x.aws_iam_role_policies_exclusive update"}},
		"CI の role への個別の付与の置き換え": {change(typeRoleAttachment, `["delete","create"]`, map[string]any{"role": "tabp-admin-ci-apply"}),
			[]string{"x.aws_iam_role_policy_attachment delete,create"}},
		"CI の外の policy の更新":      {change(typeManagedPolicy, `["update"]`, map[string]any{"name": "tabp-admin-ops"}), nil},
		"CI の外の role の付与の更新":     {change(typeRoleAttachments, `["update"]`, map[string]any{"role_name": "tabp-admin-ops"}), nil},
		"CI の policy の読み取り":      {change(typeManagedPolicy, `["read"]`, map[string]any{"name": "tabp-admin-ci-governance"}), nil},
		"ほかの型の CI の名前の resource": {change("aws_iam_role", `["update"]`, map[string]any{"name": "tabp-admin-ci-plan"}), nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, ciPolicyDrift([]planChange{tc.c}, n))
		})
	}

	t.Run("削除の名前は before から読む", func(t *testing.T) {
		t.Parallel()

		c := planChange{address: "x.p", typ: typeManagedPolicy, actions: []string{"delete"}, before: map[string]any{"name": "tabp-admin-ci-governance-6"}}
		assert.Equal(t, []string{"x.p delete"}, ciPolicyDrift([]planChange{c}, n))
	})

	t.Run("付与先が CI の role から外れる置き換えは、変更の前の付与先で数える", func(t *testing.T) {
		t.Parallel()

		c := planChange{address: "x.a", typ: typeRoleAttachment, actions: []string{"delete", "create"},
			before: map[string]any{"role": "tabp-admin-ci-plan"}, after: map[string]any{"role": "tabp-admin-ops"}}
		assert.Equal(t, []string{"x.a delete,create"}, ciPolicyDrift([]planChange{c}, n))
	})

	t.Run("変更の後の値の全体が plan で決まらない作成は、対象として数える", func(t *testing.T) {
		t.Parallel()

		c := planChange{address: "x.a", typ: typeRoleAttachment, actions: []string{"create"}, unknown: true}
		assert.Equal(t, []string{"x.a create"}, ciPolicyDrift([]planChange{c}, n))
	})

	t.Run("付与先を前と後のどちらからも読めない変更は、対象として数える", func(t *testing.T) {
		t.Parallel()

		c := planChange{address: "x.a", typ: typeRoleAttachment, actions: []string{"update"}, before: map[string]any{}, after: map[string]any{}}
		assert.Equal(t, []string{"x.a update"}, ciPolicyDrift([]planChange{c}, n))
	})

	t.Run("変更の後の付与先が plan で決まらなければ、対象として数える", func(t *testing.T) {
		t.Parallel()

		c := planChange{address: "x.a", typ: typeRoleAttachment, actions: []string{"create"}, after: map[string]any{}, unknown: map[string]any{"role": true}}
		assert.Equal(t, []string{"x.a create"}, ciPolicyDrift([]planChange{c}, n))
	})
}

func Test_ownerValues(t *testing.T) {
	t.Parallel()

	values, unknown := ownerValues(planChange{before: map[string]any{"role": "a"}, after: map[string]any{"role": "b"}}, "role")
	assert.Equal(t, []string{"a", "b"}, values, "変更の前と後の両方")
	assert.False(t, unknown)

	values, unknown = ownerValues(planChange{after: map[string]any{}, unknown: map[string]any{"role": true}}, "role")
	assert.Empty(t, values)
	assert.True(t, unknown, "後の値が決まらない")

	values, unknown = ownerValues(planChange{actions: []string{"delete"}, before: map[string]any{"role": "a"}}, "role")
	assert.Equal(t, []string{"a"}, values, "削除は前の値だけ")
	assert.False(t, unknown)

	values, unknown = ownerValues(planChange{actions: []string{"create"}, unknown: true}, "role")
	assert.Empty(t, values)
	assert.True(t, unknown, "後の値の全体が決まらない作成も、後の値が決まらない")
}

func Test_missingExclusive(t *testing.T) {
	t.Parallel()

	n := testNames("")

	assert.Empty(t, missingExclusive(mustChanges(t, identityPlanChanges()), n), "5つの CI の role の排他の付与が揃う")

	changes := withChange(identityPlanChanges(), "aws_iam_role_policy_attachments_exclusive.this[\"plan\"]", nil)
	got := missingExclusive(mustChanges(t, changes), n)
	assert.Contains(t, got, n.plan+" の "+typeRoleAttachments)
}

// liveHandler が返す managed policy の既定版には Statement の要素が無い。
func liveHandler(n names, docs, managed map[string][]string) func(args []string) (awsResult, bool) {
	roleOf := func(args []string) string { return liveRoleOf(n, args) }

	return func(args []string) (awsResult, bool) {
		switch {
		case slices.Contains(args, "list-role-policies"):
			names := []string{}
			for i := range docs[roleOf(args)] {
				names = append(names, "p"+strconv.Itoa(i))
			}

			return okResult(jsonOf(map[string]any{"PolicyNames": names})), true
		case slices.Contains(args, "get-role-policy"):
			i, _ := strconv.Atoi(strings.TrimPrefix(args[slices.Index(args, "--policy-name")+1], "p"))

			var doc map[string]any
			if err := json.Unmarshal([]byte(docs[roleOf(args)][i]), &doc); err != nil {
				return awsResult{}, false
			}

			return okResult(jsonOf(map[string]any{"PolicyDocument": doc})), true
		case slices.Contains(args, "list-attached-role-policies"):
			list := []any{}
			for _, m := range managed[roleOf(args)] {
				list = append(list, map[string]any{"PolicyName": m, "PolicyArn": "arn:aws:iam::" + testAccount + ":policy/" + m})
			}

			return okResult(jsonOf(map[string]any{"AttachedPolicies": list})), true
		case slices.Contains(args, "get-policy"):
			return okResult(`{"Policy":{"DefaultVersionId":"v1"}}`), true
		case slices.Contains(args, "get-policy-version"):
			return okResult(`{"PolicyVersion":{"Document":{"Version":"2012-10-17","Statement":[]}}}`), true
		}

		return awsResult{}, false
	}
}

// liveRoleOf は、aws の引数 args の --role-name の値に当たる CI の role。無ければ空。
func liveRoleOf(n names, args []string) string {
	i := slices.Index(args, "--role-name")
	if i < 0 || i+1 >= len(args) {
		return ""
	}

	for _, r := range n.ciRoles() {
		if n.roleName(r) == args[i+1] {
			return r
		}
	}

	return ""
}

func liveSource(t *testing.T, n names) (map[string][]string, map[string][]string) {
	t.Helper()

	docs, managed := map[string][]string{}, map[string][]string{}
	for role, p := range planDocuments(mustChanges(t, identityPlanChanges()), n, structureDecl{}) {
		docs[role], managed[role] = p.docs, p.managed
	}

	return docs, managed
}

func Test_liveDocuments(t *testing.T) {
	t.Parallel()

	n := testNames("")
	docs, managed := liveSource(t, n)

	t.Run("role ごとに、inline と managed（既定の版）の本文と、managed の名前を読む", func(t *testing.T) {
		t.Parallel()

		f := &fakeAWS{t: t, handler: liveHandler(n, docs, managed)}

		got, err := liveDocuments(newQuery(f.fn, testRegion), n)
		require.NoError(t, err)

		for _, role := range n.ciRoles() {
			assert.Empty(t, got[role].unresolved, role)
			assert.ElementsMatch(t, managed[role], got[role].managed, role)
			assert.Len(t, got[role].docs, len(docs[role])+len(managed[role]), role)
		}
	})

	t.Run("本文が1つも無い role は決められない", func(t *testing.T) {
		t.Parallel()

		empty := map[string][]string{}
		f := &fakeAWS{t: t, handler: liveHandler(n, empty, empty)}

		got, err := liveDocuments(newQuery(f.fn, testRegion), n)
		require.NoError(t, err)
		assert.Equal(t, "実際の本文が1つも無い", got[n.plan].unresolved)
	})

	t.Run("一覧を読めない role は決められない", func(t *testing.T) {
		t.Parallel()

		f := &fakeAWS{t: t, responses: map[string]awsResult{
			jsonKey("iam", "list-role-policies", "--role-name", n.roleName(n.plan)): failed("\nAn error occurred (AccessDenied) when calling the ListRolePolicies operation\n"),
		}, handler: liveHandler(n, docs, managed)}

		got, err := liveDocuments(newQuery(f.fn, testRegion), n)
		require.NoError(t, err)
		assert.True(t, strings.HasPrefix(got[n.plan].unresolved, "実際の本文を読めない: "), got[n.plan].unresolved)
		assert.Empty(t, got[n.apply].unresolved, "ほかの role は読む")
	})
}

// assertNoUnreadOrgCalls は、calls のどれも、読めなかった組織の ARN（unreadOrg）を含まないことを確かめる。
func assertNoUnreadOrgCalls(t *testing.T, calls []string) {
	t.Helper()

	for _, c := range calls {
		assert.NotContains(t, c, unreadOrg.account, "読めなかった組織の行を simulate しない")
		assert.NotContains(t, c, unreadOrg.ou, "読めなかった組織の行を simulate しない")
	}
}

// flipFirstAllowed は、role の allowed の行のうち最初の1行だけを implicitDeny に替える、planSimHandlerOf の override。
func flipFirstAllowed(role string) func(simRow) string {
	flipped := false

	return func(r simRow) string {
		if flipped || r.role != role || r.want != allowed {
			return ""
		}

		flipped = true

		return implicitDeny
	}
}

// sourceWithout は、liveSource の本文と managed policy の名前から、role excluded の分を除いたもの。
func sourceWithout(n names, docs, managed map[string][]string, excluded string) (map[string][]string, map[string][]string) {
	partialDocs, partialManaged := map[string][]string{}, map[string][]string{}

	for _, role := range n.ciRoles() {
		if role != excluded {
			partialDocs[role], partialManaged[role] = docs[role], managed[role]
		}
	}

	return partialDocs, partialManaged
}

// firstRoleWithManaged は、CI の role のうち、managed policy を持つ最初の role。無ければ空。
func firstRoleWithManaged(n names, managed map[string][]string) string {
	i := slices.IndexFunc(n.ciRoles(), func(r string) bool { return len(managed[r]) > 0 })
	if i < 0 {
		return ""
	}

	return n.ciRoles()[i]
}

// failingPolicyVersion は、policy arn の get-policy-version だけを AccessDenied で失敗させる handler。
func failingPolicyVersion(arn string) func(args []string) (awsResult, bool) {
	return func(args []string) (awsResult, bool) {
		if slices.Contains(args, "get-policy-version") && slices.Contains(args, arn) {
			return failed("AccessDenied"), true
		}

		return awsResult{}, false
	}
}

// countSimulatedRoles は、simulate-custom-policy の引数 args の --policy-input-list の本文に、role の文書の Sid（testDoc の
// 名前）が在る role ごとに simulated を1つ増やす。
func countSimulatedRoles(n names, simulated map[string]int, args []string) {
	i := slices.Index(args, "--policy-input-list")
	if i < 0 || i+1 >= len(args) {
		return
	}

	for _, r := range n.ciRoles() {
		if strings.Contains(args[i+1], `\"Sid\":\"`+strings.NewReplacer("-", "", "_", "").Replace(r)+`\"`) {
			simulated[r]++
		}
	}
}

// assertPartialRolesSkipped は、managed policy name を持つ role を評価せず（simulated が0）、持たない role は評価して NG に
// しないことと、そのような role が1つ以上在ることを確かめる。out は出力。
func assertPartialRolesSkipped(t *testing.T, n names, managed map[string][]string, name, out string, simulated map[string]int) {
	t.Helper()

	unaffected := 0

	for _, other := range n.ciRoles() {
		if slices.Contains(managed[other], name) {
			assert.Zero(t, simulated[other], "%s を部分的な本文で評価しない", other)

			continue
		}

		unaffected++

		assert.NotContains(t, out, "NG  "+other+": ", "その policy を付けていない role は評価して通る")
		assert.Positive(t, simulated[other], "%s の行を評価する", other)
	}

	assert.Positive(t, unaffected, "評価して通る role がある")
}

// emptyNthSimulation は、sim に委ね、nth 番目の simulate-custom-policy の結果だけを空にする handler。
func emptyNthSimulation(sim func(args []string) (awsResult, bool), nth int) func(args []string) (awsResult, bool) {
	simulated := 0

	return func(args []string) (awsResult, bool) {
		r, ok := sim(args)
		if !ok || !slices.Contains(args, "simulate-custom-policy") {
			return r, ok
		}

		if simulated++; simulated == nth {
			return okResult(`{"EvaluationResults":[]}`), true
		}

		return r, ok
	}
}

func Test_checkLivePermissions(t *testing.T) {
	t.Parallel()

	n := testNames("")
	opts := liveOptions{plan: planPath, project: testProject, region: testRegion, runID: liveRunID, runAttempt: liveAttempt, headSHA: liveHead}
	docs, managed := liveSource(t, n)
	base := func() map[string]awsResult {
		return map[string]awsResult{stsAccountKey: okResult(testAccount), jsonKey("kms", "describe-key", "--key-id", testAlias): okResult(describeKeyBody), listInstancesKey: okResult(listInstancesBody)}
	}
	run := func(t *testing.T, changes []map[string]any, override func(simRow) string) (string, *fakeAWS, error) {
		t.Helper()

		live := liveHandler(n, docs, managed)
		policies, err := liveDocuments(newQuery((&fakeAWS{t: t, handler: live}).fn, testRegion), n)
		require.NoError(t, err)

		f := &fakeAWS{t: t, responses: base(), handler: orElse(live, planSimHandlerOf(t, n, policies, override))}

		var out bytes.Buffer

		err = checkLivePermissions(opts, &out, verifyDeps(f, planFiles(planOf(changes))))

		return out.String(), f, err
	}

	t.Run("組織の ARN を読めなければ、それを Resource にする行を simulate せずに NG にして落ちる", func(t *testing.T) {
		t.Parallel()

		changes := identityPlanChanges()
		live := liveHandler(n, docs, managed)
		policies, err := liveDocuments(newQuery((&fakeAWS{t: t, handler: live}).fn, testRegion), n)
		require.NoError(t, err)

		responses := base()
		responses[jsonKey("organizations", "list-parents", "--child-id", "111111111111")] = okResult(`{"Parents":[]}`)
		f := &fakeAWS{t: t, responses: responses, handler: orElse(live, planSimHandlerOf(t, n, policies, nil))}

		var out bytes.Buffer

		require.ErrorIs(t, checkLivePermissions(opts, &out, verifyDeps(f, planFiles(planOf(changes)))), errMismatch)
		assert.Contains(t, out.String(), "組織の ARN を読めない: アカウント "+testProject+"-security の親の応答を読めない")
		assert.Contains(t, out.String(), "件のうち NG 8 件\n")

		assertNoUnreadOrgCalls(t, f.calls)
	})

	t.Run("版の plan に CI の変更が無く、実際の本文で表の全行が期待どおりなら通る", func(t *testing.T) {
		t.Parallel()

		out, _, err := run(t, identityPlanChanges(), nil)

		require.NoError(t, err)
		assert.Contains(t, out, "# 先行する apply: run "+liveRunID+" の試行 "+liveAttempt+"（版 "+liveHead+"）\n")
		assert.Contains(t, out, "# 版の plan に、CI の policy と付与の変更は無い\n")
		assert.Contains(t, out, "# 結果: "+strconv.Itoa(planPermTotal)+" 件のうち NG 0 件\n")
		assert.NotContains(t, out, testAccount)
	})

	t.Run("本文と付与が版の宣言と同じでも、行が期待と違えば落ちる", func(t *testing.T) {
		t.Parallel()

		out, _, err := run(t, identityPlanChanges(), flipFirstAllowed(n.plan))

		require.ErrorIs(t, err, errMismatch)
		assert.Contains(t, out, "NG  "+n.plan+": ")
	})

	t.Run("版の plan に CI の policy の変更があれば、評価せずに落ちる", func(t *testing.T) {
		t.Parallel()

		changes := withChange(identityPlanChanges(), "aws_iam_policy.governance_read_2[0]", func(c map[string]any) map[string]any {
			c["change"].(map[string]any)["actions"] = json.RawMessage(`["update"]`)

			return c
		})
		out, f, err := run(t, changes, nil)

		require.ErrorIs(t, err, errMismatch)
		require.ErrorIs(t, err, errLiveDrift)
		assert.Contains(t, out, "NG  "+oidcPrefix+"aws_iam_policy.governance_read_2[0] update\n")
		assert.False(t, slices.ContainsFunc(f.calls, func(c string) bool {
			return strings.Contains(c, "simulate-custom-policy") || strings.Contains(c, "list-role-policies")
		}),
			"変更があれば実際の本文を読まず、評価しない")
	})

	t.Run("どの role の本文も読めなければ、評価できない", func(t *testing.T) {
		t.Parallel()

		empty := map[string][]string{}
		f := &fakeAWS{t: t, responses: base(), handler: liveHandler(n, empty, empty)}

		err := checkLivePermissions(opts, &bytes.Buffer{}, verifyDeps(f, planFiles(planOf(identityPlanChanges()))))

		require.ErrorIs(t, err, errPlanPermNoDocs)
		assert.NotErrorIs(t, err, errMismatch, "判定に届かない（終了コード 2）")
	})

	t.Run("1つの role の本文を読めなければ、その role の行を NG にし、SKIP にも成功にもしない", func(t *testing.T) {
		t.Parallel()

		partialDocs, partialManaged := sourceWithout(n, docs, managed, n.apply)

		live := liveHandler(n, partialDocs, partialManaged)
		policies, err := liveDocuments(newQuery((&fakeAWS{t: t, handler: live}).fn, testRegion), n)
		require.NoError(t, err)

		f := &fakeAWS{t: t, responses: base(), handler: orElse(live, planSimHandlerOf(t, n, policies, nil))}

		var out bytes.Buffer

		err = checkLivePermissions(opts, &out, verifyDeps(f, planFiles(planOf(identityPlanChanges()))))

		require.ErrorIs(t, err, errMismatch)
		assert.Contains(t, out.String(), "NG  "+n.apply+": ")
		assert.Contains(t, out.String(), "（実際の本文が1つも無い）")
		assert.NotContains(t, out.String(), "SKIP")
	})

	t.Run("ある role の managed policy の本文を途中で読めなければ、その role を部分的な本文で評価しない", func(t *testing.T) {
		t.Parallel()

		role := firstRoleWithManaged(n, managed)
		require.NotEmpty(t, role, "managed policy を持つ role がある")

		name := managed[role][0]
		failing := "arn:aws:iam::" + testAccount + ":policy/" + name
		live := orElse(failingPolicyVersion(failing), liveHandler(n, docs, managed))
		policies, err := liveDocuments(newQuery((&fakeAWS{t: t, handler: live}).fn, testRegion), n)
		require.NoError(t, err)
		require.NotEmpty(t, policies[role].unresolved, "その role は決められない")

		// 評価に渡した本文を、role の文書の Sid（testDoc の名前）で role ごとに数える。
		sim := planSimHandlerOf(t, n, policies, nil)
		simulated := map[string]int{}
		f := &fakeAWS{t: t, responses: base(), handler: orElse(live, func(args []string) (awsResult, bool) {
			countSimulatedRoles(n, simulated, args)

			return sim(args)
		})}

		var out bytes.Buffer

		err = checkLivePermissions(opts, &out, verifyDeps(f, planFiles(planOf(identityPlanChanges()))))

		require.ErrorIs(t, err, errMismatch)
		assert.Contains(t, out.String(), "NG  "+role+": ")
		assert.Contains(t, out.String(), "（実際の本文を読めない: ", "NG の理由は本文の読み取りの失敗")

		assertPartialRolesSkipped(t, n, managed, name, out.String(), simulated)
	})

	t.Run("ある行の評価の結果が空なら、その行を NG にする", func(t *testing.T) {
		t.Parallel()

		live := liveHandler(n, docs, managed)
		policies, err := liveDocuments(newQuery((&fakeAWS{t: t, handler: live}).fn, testRegion), n)
		require.NoError(t, err)

		// 最初の simulate は評価器の確認（canary）なので、2つめ（表の最初の行）の結果を空にする。
		f := &fakeAWS{t: t, responses: base(), handler: orElse(live, emptyNthSimulation(planSimHandlerOf(t, n, policies, nil), 2))}

		var out bytes.Buffer

		err = checkLivePermissions(opts, &out, verifyDeps(f, planFiles(planOf(identityPlanChanges()))))

		require.ErrorIs(t, err, errMismatch)
		assert.Contains(t, out.String(), "返った action が要求と一致しない（返った件数 0 /")
		assert.Contains(t, out.String(), "# 結果: "+strconv.Itoa(planPermTotal)+" 件のうち NG 1 件\n", "空の結果の1行だけが NG")
	})

	t.Run("版の plan を読めなければ errLiveInput", func(t *testing.T) {
		t.Parallel()

		f := &fakeAWS{t: t}

		err := checkLivePermissions(opts, &bytes.Buffer{}, verifyDeps(f, map[string]string{}))

		require.ErrorIs(t, err, errLiveInput)
		assert.Empty(t, f.calls)
	})

	t.Run("版の plan が空なら評価しない", func(t *testing.T) {
		t.Parallel()

		f := &fakeAWS{t: t}

		err := checkLivePermissions(opts, &bytes.Buffer{}, verifyDeps(f, planFiles(`{"resource_changes":[]}`)))

		require.ErrorIs(t, err, errPlanPermEmpty)
		assert.Empty(t, f.calls)
	})

	t.Run("exitCode は、変更と行の NG を 1、評価できないを 2 にする", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, 1, exitCode(errors.Join(errMismatch, errLiveDrift)))
		assert.Equal(t, 2, exitCode(errPlanPermNoDocs))
	})
}

func Test_reportDrift(t *testing.T) {
	t.Parallel()

	n := testNames("")

	t.Run("CI の policy と付与に変更が無ければ、その行を出して通す", func(t *testing.T) {
		t.Parallel()

		var out bytes.Buffer

		require.NoError(t, reportDrift(&out, mustChanges(t, identityPlanChanges()), n))
		assert.Equal(t, "# 版の plan に、CI の policy と付与の変更は無い\n", out.String())
	})

	t.Run("変更があれば、address と actions を NG の行に出して落とす", func(t *testing.T) {
		t.Parallel()

		changes := withChange(identityPlanChanges(), "aws_iam_policy.governance_read_2[0]", func(c map[string]any) map[string]any {
			c["change"].(map[string]any)["actions"] = json.RawMessage(`["update"]`)

			return c
		})

		var out bytes.Buffer

		err := reportDrift(&out, mustChanges(t, changes), n)

		require.ErrorIs(t, err, errMismatch)
		require.ErrorIs(t, err, errLiveDrift)
		assert.Equal(t, "NG  "+oidcPrefix+"aws_iam_policy.governance_read_2[0] update\n", out.String())
	})
}

func Test_parseLiveDriftArgs(t *testing.T) {
	t.Parallel()

	args := []string{"-plan", planPath, "-project", testProject, "-region", testRegion}

	t.Run("plan・project・region が揃えば読む", func(t *testing.T) {
		t.Parallel()

		o, err := parseLiveDriftArgs(args)

		require.NoError(t, err)
		assert.Equal(t, liveDriftOptions{plan: planPath, project: testProject, region: testRegion}, o)
	})

	for name, a := range map[string][]string{
		"plan が空":   replaceArg(args, "-plan", ""),
		"region が空": replaceArg(args, "-region", ""),
		"余分な引数":     append(slices.Clone(args), "x"),
		"知らない flag": append(slices.Clone(args), "-run-id", liveRunID),
	} {
		t.Run(name+"なら読まない", func(t *testing.T) {
			t.Parallel()

			_, err := parseLiveDriftArgs(a)

			require.ErrorIs(t, err, errUsage)
		})
	}
}

func Test_checkLiveDrift(t *testing.T) {
	t.Parallel()

	opts := liveDriftOptions{plan: planPath, project: testProject, region: testRegion}

	t.Run("版の plan に CI の変更が無ければ、AWS を呼ばずに通す", func(t *testing.T) {
		t.Parallel()

		f := &fakeAWS{t: t}

		var out bytes.Buffer

		err := checkLiveDrift(opts, &out, verifyDeps(f, planFiles(planOf(identityPlanChanges()))))

		require.NoError(t, err)
		assert.Equal(t, "# 版の plan に、CI の policy と付与の変更は無い\n", out.String())
		assert.Empty(t, f.calls)
	})

	t.Run("版の plan に CI の policy の置き換えがあれば落とす", func(t *testing.T) {
		t.Parallel()

		changes := withChange(identityPlanChanges(), "aws_iam_policy.governance_read_2[0]", func(c map[string]any) map[string]any {
			c["change"].(map[string]any)["actions"] = json.RawMessage(`["delete","create"]`)

			return c
		})

		err := checkLiveDrift(opts, &bytes.Buffer{}, verifyDeps(&fakeAWS{t: t}, planFiles(planOf(changes))))

		require.ErrorIs(t, err, errLiveDrift)
		assert.Equal(t, 1, exitCode(err), "変更は判定（終了コード 1）")
	})

	t.Run("版の plan に CI の role の排他の付与の更新があれば、AWS を呼ばずに落とす", func(t *testing.T) {
		t.Parallel()

		address := `aws_iam_role_policy_attachments_exclusive.this["plan"]`
		changes := withChange(identityPlanChanges(), address, func(c map[string]any) map[string]any {
			c["change"].(map[string]any)["actions"] = json.RawMessage(`["update"]`)

			return c
		})
		f := &fakeAWS{t: t}

		var out bytes.Buffer

		err := checkLiveDrift(opts, &out, verifyDeps(f, planFiles(planOf(changes))))

		require.ErrorIs(t, err, errLiveDrift)
		assert.Equal(t, "NG  "+oidcPrefix+address+" update\n", out.String())
		assert.Empty(t, f.calls)
	})

	t.Run("CI の role の排他の付与を plan で識別できなければ、変更が無いとは言わない", func(t *testing.T) {
		t.Parallel()

		changes := withChange(identityPlanChanges(), "aws_iam_role_policies_exclusive.this[\"apply\"]", nil)

		err := checkLiveDrift(opts, &bytes.Buffer{}, verifyDeps(&fakeAWS{t: t}, planFiles(planOf(changes))))

		require.ErrorIs(t, err, errLiveInput)
		assert.NotErrorIs(t, err, errMismatch, "評価できない（終了コード 2）")
	})

	t.Run("版の plan を読めなければ errLiveInput", func(t *testing.T) {
		t.Parallel()

		err := checkLiveDrift(opts, &bytes.Buffer{}, verifyDeps(&fakeAWS{t: t}, map[string]string{}))

		require.ErrorIs(t, err, errLiveInput)
		assert.Equal(t, 2, exitCode(err))
	})

	t.Run("版の plan が空なら、変更が無いとして通さない", func(t *testing.T) {
		t.Parallel()

		err := checkLiveDrift(opts, &bytes.Buffer{}, verifyDeps(&fakeAWS{t: t}, planFiles(`{"resource_changes":[]}`)))

		require.ErrorIs(t, err, errPlanPermEmpty)
	})
}

// Test_checkLivePermissions_deferred は、候補の plan で既知部分が通った行が、確定した本文では拒まれることを、同じ評価器の
// 2つの入口で確かめる（deployment-identity/ADR-0201 決定23 の3・5）。
// firstAllowedRow は、groups の表の行のうち、role の allowed の最初の行。無ければ空の行。
func firstAllowedRow(groups []planGroup, role string) simRow {
	for _, g := range groups {
		if i := slices.IndexFunc(g.items, func(it planItem) bool { return it.row != nil && it.row.role == role && it.row.want == allowed }); i >= 0 {
			return *g.items[i].row
		}
	}

	return simRow{}
}

// argsKeyWithoutDocs は、行の鍵。本文（--policy-input-list の値）を除いた引数で、本文は候補と確定で違う。
func argsKeyWithoutDocs(args []string) string {
	out := slices.Clone(args)
	if i := slices.Index(out, "--policy-input-list"); i >= 0 && i+1 < len(out) {
		out[i+1] = ""
	}

	return strings.Join(out, " ")
}

// denyDeterminedHandler は、鍵が targetKey の行だけを見て、本文に determined があれば拒む handler。ほかの行は sim の
// とおり。calls には対象の行に渡した本文を足す。
func denyDeterminedHandler(t *testing.T, targetKey, determined string, sim func([]string) (awsResult, bool), calls *[]string) func([]string) (awsResult, bool) {
	t.Helper()

	return func(args []string) (awsResult, bool) {
		if len(args) < 4 || argsKeyWithoutDocs(args[:len(args)-4]) != targetKey {
			return sim(args)
		}

		i := slices.Index(args, "--policy-input-list")
		require.GreaterOrEqual(t, i, 0)
		*calls = append(*calls, args[i+1])

		if strings.Contains(args[i+1], determined) {
			return simResult(simActions(args), explicitDeny), true
		}

		return sim(args)
	}
}

// ngLinesOf は、出力 out の NG の行。
func ngLinesOf(out string) []string {
	var lines []string

	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "NG  ") {
			lines = append(lines, l)
		}
	}

	return lines
}

// fixedPolicyVersion は、get-policy-version に body を返す handler。
func fixedPolicyVersion(body string) func(args []string) (awsResult, bool) {
	return func(args []string) (awsResult, bool) {
		if slices.Contains(args, "get-policy-version") {
			return okResult(body), true
		}

		return awsResult{}, false
	}
}

func Test_checkLivePermissions_deferred(t *testing.T) {
	t.Parallel()

	n := testNames("")
	determined := "arn:aws:organizations::" + testAccount + ":ou/o-example/ou-determined"
	denyWith := func(resource ...any) map[string]any {
		return map[string]any{"Version": "2012-10-17", "Statement": []any{map[string]any{"Sid": "workloadread", "Effect": "Deny", "Action": "s3:GetObject", "Resource": resource}}}
	}
	target := firstAllowedRow(planPermissionGroups(n, planDocuments(mustChanges(t, identityPlanChanges()), n, structureDecl{}), true, testKeyARN, "", testInstance, testOrg), n.plan)

	require.NotEmpty(t, target.actions, "対象の行がある")

	targetKey := argsKeyWithoutDocs(target.args(n))
	denyDetermined := func(sim func([]string) (awsResult, bool), calls *[]string) func([]string) (awsResult, bool) {
		return denyDeterminedHandler(t, targetKey, determined, sim, calls)
	}
	base := func() map[string]awsResult {
		return map[string]awsResult{stsAccountKey: okResult(testAccount), jsonKey("kms", "describe-key", "--key-id", testAlias): okResult(describeKeyBody), listInstancesKey: okResult(listInstancesBody)}
	}

	t.Run("候補の plan では、決まらない要素を除いた本文で行が通る", func(t *testing.T) {
		t.Parallel()

		decl := structureDecl{structure: structureAddress, policies: map[string]structurePolicy{"workload_read": {address: oidcPrefix + "aws_iam_policy.workload_read", roles: []string{"plan"}}}, allowDeferral: true}
		structure := planRC("terraform_data.policy_structures[0]", typeTerraformData, `["update"]`,
			jsonOf(map[string]any{"input": map[string]any{"workload_read": denyWith("arn:aws:s3:::other", nil)}}), `{"input":{"workload_read":{"Statement":[{"Resource":[false,true]}]}}}`)
		createdOU := planRC("x", "aws_organizations_organizational_unit", `["create"]`, `{"name":"New"}`, `{"id":true,"arn":true}`)
		changes := append(withChange(identityPlanChanges(), "aws_iam_policy.workload_read", setAfter(`{"name":"tabp-admin-ci-apply-workload-read"}`, `{"policy":true}`)), structure, createdOU)
		declText := `{"policy_plan":{"deployment_identity":{"policy_structures":{"structure":"` + structureAddress +
			`","policies":{"workload_read":{"address":"` + oidcPrefix + `aws_iam_policy.workload_read","roles":["plan"]}}}}}}`
		var calls []string

		f := &fakeAWS{t: t, responses: base(), handler: denyDetermined(planSimHandlerOf(t, n, planDocuments(mustChanges(t, changes), n, decl), nil), &calls)}

		var out bytes.Buffer

		err := checkPlanPermissions(planPermOptions{plan: planPath, decl: declPath, project: testProject, region: testRegion, allowDeferral: true}, &out,
			verifyDeps(f, map[string]string{planPath: planOf(changes), declPath: declText}))

		require.NoError(t, err)
		assert.Contains(t, out.String(), "# 作る組織の資源の ARN の要素 2 個を")
		require.Len(t, calls, 1, "対象の行を1回評価する")
		assert.Contains(t, calls[0], "arn:aws:s3:::other", "対象の行に、構造の既知部分を渡す")
		assert.NotContains(t, calls[0], determined)
	})

	t.Run("通常昇格の評価では、確定した本文で同じ行が拒まれ、昇格を止める", func(t *testing.T) {
		t.Parallel()

		docs, managed := liveSource(t, n)
		determinedDoc := jsonOf(map[string]any{"PolicyVersion": map[string]any{"Document": denyWith("arn:aws:s3:::other", determined)}})
		live := orElse(fixedPolicyVersion(determinedDoc), liveHandler(n, docs, managed))
		policies, err := liveDocuments(newQuery((&fakeAWS{t: t, handler: live}).fn, testRegion), n)
		require.NoError(t, err)

		var calls []string

		f := &fakeAWS{t: t, responses: base(), handler: orElse(live, denyDetermined(planSimHandlerOf(t, n, policies, nil), &calls))}

		var out bytes.Buffer

		err = checkLivePermissions(liveOptions{plan: planPath, project: testProject, region: testRegion, runID: liveRunID, runAttempt: liveAttempt, headSHA: liveHead}, &out,
			verifyDeps(f, planFiles(planOf(identityPlanChanges()))))

		require.ErrorIs(t, err, errMismatch)
		assert.NotErrorIs(t, err, errLiveDrift, "本文と付与は版の宣言どおり（版の plan に変更は無い）")
		assert.Contains(t, out.String(), "# 版の plan に、CI の policy と付与の変更は無い\n")
		require.Len(t, calls, 1, "対象の行を1回評価する")
		assert.Contains(t, calls[0], determined, "対象の行に、確定した本文を渡す")
		ng := ngLinesOf(out.String())
		require.Len(t, ng, 1, "拒まれるのは対象の行だけ")
		assert.True(t, strings.HasPrefix(ng[0], "NG  "+n.plan+": "+strings.Join(target.actions, " ")+" が "+allowed), ng[0])
	})
}
