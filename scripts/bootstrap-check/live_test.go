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
}

// liveFake は、role ごとに、inline に docs[role] の文書を、managed に managed[role] の名前（本文は文を持たない）を返す
// IAM の読み取り。
func liveHandler(n names, docs, managed map[string][]string) func(args []string) (awsResult, bool) {
	roleOf := func(args []string) string {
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

// liveSource は、identityPlanChanges の plan の文書を、実際に付いている本文として返す材料。
func liveSource(t *testing.T, n names) (map[string][]string, map[string][]string) {
	t.Helper()

	docs, managed := map[string][]string{}, map[string][]string{}
	for role, p := range planDocuments(mustChanges(t, identityPlanChanges()), n, false, structureDecl{}) {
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

		flipped := false
		out, _, err := run(t, identityPlanChanges(), func(r simRow) string {
			if !flipped && r.role == n.plan && r.want == allowed {
				flipped = true

				return implicitDeny
			}

			return ""
		})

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
