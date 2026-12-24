package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/cientry"
	"scripts/lib/driftrecord"
	"scripts/lib/ownedattrs"
)

// resourceDriftOf は、resource_drift の1件の JSON を読みます。
func resourceDriftOf(t *testing.T, raw string) resourceDrift {
	t.Helper()
	var r resourceDrift
	require.NoError(t, json.Unmarshal([]byte(raw), &r))

	return r
}

func newDriftContext() driftContext {
	return driftContext{
		owned:    ownedattrs.NewSet([]ownedattrs.Pair{{Type: "aws_ecs_service", Attr: "task_definition"}}),
		children: roleChildren{Sets: map[roleKey]*roleChildSet{}, Roles: map[roleKey]int{}, Broken: map[string]bool{}},
		buckets:  bucketSiblings{Buckets: map[bucketKey]int{}, Policy: map[bucketKey][]bucketSibling{}, Encryption: map[bucketKey][]bucketSibling{}, Broken: map[string]bool{}},
		planned:  map[string]string{},
	}
}

func Test_driftContext_item(t *testing.T) {
	t.Parallel()

	c := newDriftContext()

	t.Run("置換の項目は replace の項目にして数える", func(t *testing.T) {
		t.Parallel()
		got, keep, err := c.item(resourceDriftOf(t, `{"address":"aws_x.this","type":"aws_x","change":{"actions":["delete","create"]}}`))
		require.NoError(t, err)
		assert.True(t, keep)
		assert.Equal(t, "replace", got.Op)
	})

	t.Run("no-op の項目は数えない", func(t *testing.T) {
		t.Parallel()
		_, keep, err := c.item(resourceDriftOf(t, `{"address":"aws_x.this","type":"aws_x","change":{"actions":["no-op"]}}`))
		require.NoError(t, err)
		assert.False(t, keep)
	})

	t.Run("update の項目は変わった属性の名前を持つ", func(t *testing.T) {
		t.Parallel()
		got, keep, err := c.item(resourceDriftOf(t, `{"address":"aws_x.this","type":"aws_x","change":{"actions":["update"],"before":{"a":1},"after":{"a":2}}}`))
		require.NoError(t, err)
		assert.True(t, keep)
		assert.Equal(t, []string{"a"}, got.Attrs)
	})

	t.Run("change.actions の無い項目は errDriftJSON", func(t *testing.T) {
		t.Parallel()
		_, _, err := c.item(resourceDriftOf(t, `{"address":"aws_x.this","type":"aws_x"}`))
		require.ErrorIs(t, err, errDriftJSON)
	})
}

func Test_driftContext_updateAttrs(t *testing.T) {
	t.Parallel()

	c := newDriftContext()

	t.Run("schema の属性の名前の形でない key を伏せる", func(t *testing.T) {
		t.Parallel()
		got, keep, err := c.updateAttrs(resourceDriftOf(t, `{"address":"aws_x.this","type":"aws_x","change":{"actions":["update"],"before":{"a-b":1},"after":{"a-b":2}}}`))
		require.NoError(t, err)
		assert.True(t, keep)
		assert.Equal(t, []string{"<伏せた属性>"}, got)
	})

	t.Run("変わった属性のすべてが owned の組なら数えない", func(t *testing.T) {
		t.Parallel()
		_, keep, err := c.updateAttrs(resourceDriftOf(t, `{"address":"aws_ecs_service.this","type":"aws_ecs_service","change":{"actions":["update"],"before":{"task_definition":"a"},"after":{"task_definition":"b"}}}`))
		require.NoError(t, err)
		assert.False(t, keep)
	})

	t.Run("before が object でなければ errDriftJSON", func(t *testing.T) {
		t.Parallel()
		_, _, err := c.updateAttrs(resourceDriftOf(t, `{"address":"aws_x.this","type":"aws_x","change":{"actions":["update"],"before":null,"after":{"a":2}}}`))
		require.ErrorIs(t, err, errDriftJSON)
	})
}

func newRoleChildren() roleChildren {
	return roleChildren{Sets: map[roleKey]*roleChildSet{}, Roles: map[roleKey]int{}, Broken: map[string]bool{}}
}

func Test_roleChildren_countRoles(t *testing.T) {
	t.Parallel()

	t.Run("管理下の role だけを名前ごとに数える", func(t *testing.T) {
		t.Parallel()
		c := newRoleChildren()
		c.countRoles(driftStateModule{Address: "module.m", Resources: []driftStateResource{
			{Mode: "managed", Type: roleType, Values: map[string]any{"name": "r"}},
			{Mode: "managed", Type: roleType, Values: map[string]any{"name": "r"}},
			{Mode: "data", Type: roleType, Values: map[string]any{"name": "r"}},
			{Mode: "managed", Type: inlinePolicyType, Values: map[string]any{"name": "r"}},
		}})
		assert.Equal(t, map[roleKey]int{{Module: "module.m", Role: "r"}: 2}, c.Roles)
	})
}

func Test_roleChildren_addChildren(t *testing.T) {
	t.Parallel()

	t.Run("inline policy と付与を role ごとの集合へ足す", func(t *testing.T) {
		t.Parallel()
		c := newRoleChildren()
		c.addChildren(driftStateModule{Resources: []driftStateResource{
			{Mode: "managed", Type: inlinePolicyType, Values: map[string]any{"role": "r", "name": "p", "policy": `{"Version":"2012-10-17"}`}},
			{Mode: "managed", Type: attachmentType, Values: map[string]any{"role": "r", "policy_arn": "arn:aws:iam::aws:policy/X"}},
		}})
		set := c.Sets[roleKey{Role: "r"}]
		require.NotNil(t, set)
		assert.Contains(t, set.Inline, "p")
		assert.Equal(t, map[string]bool{"arn:aws:iam::aws:policy/X": true}, set.Attached)
		assert.Empty(t, c.Broken)
	})

	t.Run("role の名前を読めない子があれば module を Broken にする", func(t *testing.T) {
		t.Parallel()
		c := newRoleChildren()
		c.addChildren(driftStateModule{Address: "module.m", Resources: []driftStateResource{
			{Mode: "managed", Type: attachmentType, Values: map[string]any{"policy_arn": "arn:aws:iam::aws:policy/X"}},
		}})
		assert.Equal(t, map[string]bool{"module.m": true}, c.Broken)
	})
}

func Test_roleAttrStale(t *testing.T) {
	t.Parallel()

	set := &roleChildSet{Inline: map[string]string{}, Attached: map[string]bool{"arn:aws:iam::aws:policy/X": true}}

	t.Run("managed_policy_arns が子の集合にちょうど一致すれば写しの古さ", func(t *testing.T) {
		t.Parallel()
		assert.True(t, roleAttrStale("managed_policy_arns", []any{}, []any{"arn:aws:iam::aws:policy/X"}, set))
	})

	t.Run("managed_policy_arns が子の集合と違えば写しの古さでない", func(t *testing.T) {
		t.Parallel()
		assert.False(t, roleAttrStale("managed_policy_arns", []any{}, []any{"arn:aws:iam::aws:policy/Y"}, set))
	})

	t.Run("ほかの属性は写しの古さでない", func(t *testing.T) {
		t.Parallel()
		assert.False(t, roleAttrStale("name", "a", "b", set))
	})
}

func Test_driftFailure(t *testing.T) {
	t.Parallel()

	t.Run("upload の後の失敗は errCIFailed で、job summary に key を書く", func(t *testing.T) {
		t.Parallel()
		summary := filepath.Join(t.TempDir(), "summary")
		s := ciState{Root: "admin-identity", Stage: stagePlan, Established: true, Done: []string{stageUpload}, Key: "k"}
		err := driftFailure(s, deps{environ: []string{"GITHUB_STEP_SUMMARY=" + summary}, stderr: &bytes.Buffer{}})
		require.ErrorIs(t, err, errCIFailed)
		raw, rerr := os.ReadFile(summary)
		require.NoError(t, rerr)
		assert.Contains(t, string(raw), "- key: `k`")
	})

	t.Run("判定に届いていない失敗は errCINotEstablished で、終わっていない段の文を添える", func(t *testing.T) {
		t.Parallel()
		err := driftFailure(ciState{Root: "admin-identity", Stage: stagePlan}, deps{stderr: &bytes.Buffer{}})
		require.ErrorIs(t, err, errCINotEstablished)
		assert.Contains(t, err.Error(), errCIUnfinish.Error())
	})
}

func Test_driftList(t *testing.T) {
	t.Parallel()

	t.Run("項目が無ければ空文字", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, driftList(nil))
	})

	t.Run("項目を escape した pre の区間にする", func(t *testing.T) {
		t.Parallel()
		got := driftList([]driftItem{{Op: "update", Address: "a<b>", Attrs: []string{"x"}}})
		assert.Equal(t, "<pre>\nupdate a&lt;b&gt;: x\n</pre>\n\n", got)
	})
}

func Test_outcomeLines(t *testing.T) {
	t.Parallel()

	t.Run("昇格していない root を除き、drift の root の組を返す", func(t *testing.T) {
		t.Parallel()
		lines, parts := outcomeLines([]rootOutcome{
			{root: "admin-identity", kind: outcomeDrift, digest: "d", count: 2},
			{root: "admin-workload", kind: outcomeClean},
			{root: "dev-workload", kind: outcomeUnpromoted},
		})
		assert.Equal(t, []string{"- admin-identity: 2 件", "- admin-workload: 0 件"}, lines)
		assert.Equal(t, []string{"admin-identity=d"}, parts)
	})
}

func Test_prevMarks(t *testing.T) {
	t.Parallel()

	t.Run("issue が無ければどちらも空", func(t *testing.T) {
		t.Parallel()
		digest, link := prevMarks(nil)
		assert.Empty(t, digest)
		assert.Empty(t, link)
	})

	t.Run("本文の印と https の URL を返す", func(t *testing.T) {
		t.Parallel()
		d := strings.Repeat("a", 64)
		digest, link := prevMarks(&openIssue{Body: "x\n<!-- drift-digest: " + d + " -->\n", URL: "https://github.com/o/r/issues/1"})
		assert.Equal(t, d, digest)
		assert.Equal(t, "- issue: https://github.com/o/r/issues/1", link)
	})

	t.Run("https でない URL は添えない", func(t *testing.T) {
		t.Parallel()
		_, link := prevMarks(&openIssue{URL: "http://example.com"})
		assert.Empty(t, link)
	})
}

func Test_driftIssueBody(t *testing.T) {
	t.Parallel()

	t.Run("digest があれば印を末尾に置く", func(t *testing.T) {
		t.Parallel()
		got := driftIssueBody("- a: 1 件", "abc")
		assert.Contains(t, got, "- a: 1 件\n")
		assert.True(t, strings.HasSuffix(got, "\n<!-- drift-digest: abc -->\n"))
	})

	t.Run("digest が空なら印を置かない", func(t *testing.T) {
		t.Parallel()
		assert.NotContains(t, driftIssueBody("- a: 1 件", ""), "drift-digest")
	})
}

func Test_writeDriftRecord(t *testing.T) {
	t.Parallel()

	drift := cientry.Entry{Kind: cientry.Kind{Name: cientry.Drift}, Env: "admin", Root: cientry.RootIdentity}
	planned := needsJob{Result: "success", Outputs: map[string]string{"planned-sha": commitSHA, "planned-tree": treeSHA, "result": verdictClean}}

	t.Run("drift の入口の記録を書く", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		wrote, err := writeDriftRecord(drift, map[string]needsJob{"drift-admin-identity": planned}, dir)
		require.NoError(t, err)
		assert.True(t, wrote)
		got, err := driftrecord.Read(filepath.Join(dir, "drift-record-admin-identity.json"))
		require.NoError(t, err)
		assert.Equal(t, driftrecord.Record{State: "admin-identity", SHA: commitSHA, Tree: treeSHA, Result: driftrecord.Clean},
			driftrecord.Record{State: got.State, SHA: got.SHA, Tree: got.Tree, Result: got.Result})
	})

	t.Run("drift でない入口と、commit を出さなかった job は書かない", func(t *testing.T) {
		t.Parallel()
		wrote, err := writeDriftRecord(cientry.Entry{Kind: cientry.Kind{Name: "plan"}}, nil, t.TempDir())
		require.NoError(t, err)
		assert.False(t, wrote)
		wrote, err = writeDriftRecord(drift, map[string]needsJob{"drift-admin-identity": {Result: "failure"}}, t.TempDir())
		require.NoError(t, err)
		assert.False(t, wrote)
	})

	t.Run("needs に job が無ければ errDriftReport", func(t *testing.T) {
		t.Parallel()
		_, err := writeDriftRecord(drift, map[string]needsJob{}, t.TempDir())
		require.ErrorIs(t, err, errDriftReport)
	})
}

func Test_driftRecordResult(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		n    needsJob
		want driftrecord.Result
	}{
		"成功した clean の job は clean":     {needsJob{Result: "success", Outputs: map[string]string{"result": verdictClean}}, driftrecord.Clean},
		"失敗した clean の job は failed":    {needsJob{Result: "failure", Outputs: map[string]string{"result": verdictClean}}, driftrecord.Failed},
		"drift の job は drift":          {needsJob{Result: "failure", Outputs: map[string]string{"result": verdictDrift}}, driftrecord.Result(verdictDrift)},
		"result を書かずに落ちた job は failed": {needsJob{Result: "failure"}, driftrecord.Failed},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, driftRecordResult(c.n))
		})
	}
}

func newBucketSiblings() bucketSiblings {
	return bucketSiblings{Buckets: map[bucketKey]int{}, Policy: map[bucketKey][]bucketSibling{}, Encryption: map[bucketKey][]bucketSibling{}, Broken: map[string]bool{}}
}

func Test_bucketSiblings_add(t *testing.T) {
	t.Parallel()

	t.Run("バケットを数え、写しの元を種類ごとに足す", func(t *testing.T) {
		t.Parallel()
		b := newBucketSiblings()
		b.add("m", driftStateResource{Mode: "managed", Type: bucketType, Values: map[string]any{"bucket": "x"}})
		b.add("m", driftStateResource{Mode: "managed", Type: bucketPolicyType, Address: "p", Values: map[string]any{"bucket": "x"}})
		b.add("m", driftStateResource{Mode: "managed", Type: bucketEncryptionType, Address: "e", Values: map[string]any{"bucket": "x"}})
		b.add("m", driftStateResource{Mode: "data", Type: bucketType, Values: map[string]any{"bucket": "x"}})
		k := bucketKey{Module: "m", Bucket: "x"}
		assert.Equal(t, 1, b.Buckets[k])
		assert.Len(t, b.Policy[k], 1)
		assert.Len(t, b.Encryption[k], 1)
		assert.Empty(t, b.Broken)
	})

	t.Run("bucket 名か写しの元の address を読めなければ Broken", func(t *testing.T) {
		t.Parallel()
		b := newBucketSiblings()
		b.add("m", driftStateResource{Mode: "managed", Type: bucketType, Values: map[string]any{}})
		b.add("n", driftStateResource{Mode: "managed", Type: bucketPolicyType, Values: map[string]any{"bucket": "x"}})
		assert.Equal(t, map[string]bool{"m": true, "n": true}, b.Broken)
	})
}

func Test_bucketAttrStale(t *testing.T) {
	t.Parallel()

	doc := `{"Version":"2012-10-17","Statement":[]}`
	policy := bucketSibling{Address: "p", Values: map[string]any{"policy": doc}}

	t.Run("policy の写しが bucket policy の本文と一致すれば写しの古さ", func(t *testing.T) {
		t.Parallel()
		assert.True(t, bucketAttrStale(bucketPolicyAttr, doc, policy, bucketSibling{}))
	})

	t.Run("暗号化の写しが読めなければ写しの古さでない", func(t *testing.T) {
		t.Parallel()
		assert.False(t, bucketAttrStale(bucketEncryptionAttr, "x", policy, bucketSibling{}))
	})

	t.Run("ほかの属性は写しの古さでない", func(t *testing.T) {
		t.Parallel()
		assert.False(t, bucketAttrStale("tags", doc, policy, bucketSibling{}))
	})
}

func Test_closeVPCRegionSet(t *testing.T) {
	t.Parallel()

	expr := func(t *testing.T, s string) hclsyntax.Expression {
		t.Helper()
		e, diags := hclsyntax.ParseExpression([]byte(s), "x", hcl.InitialPos)
		require.False(t, diags.HasErrors())

		return e
	}

	t.Run("toset のリージョンの literal を並びの順に返す", func(t *testing.T) {
		t.Parallel()
		got, err := closeVPCRegionSet(expr(t, `toset(["us-east-1", "ap-northeast-1"])`))
		require.NoError(t, err)
		assert.Equal(t, []string{"us-east-1", "ap-northeast-1"}, got)
	})

	for name, s := range map[string]string{
		"toset でない":   `tolist(["us-east-1"])`,
		"一覧でない":       `toset(local.x)`,
		"literal でない": `toset([var.region])`,
		"重なる":         `toset(["us-east-1", "us-east-1"])`,
	} {
		t.Run(name+"なら errCloseVPCRegions", func(t *testing.T) {
			t.Parallel()
			_, err := closeVPCRegionSet(expr(t, s))
			require.ErrorIs(t, err, errCloseVPCRegions)
		})
	}
}

func Test_streamDiag_add(t *testing.T) {
	t.Parallel()

	t.Run("change_summary を足す", func(t *testing.T) {
		t.Parallel()
		var d streamDiag
		d.add(streamLine{Type: "change_summary", Changes: map[string]any{"add": 1.0}})
		assert.Equal(t, []map[string]any{{"add": 1.0}}, d.Summaries)
	})

	t.Run("error の診断は1行にし、VPC BPA の診断の region を控える", func(t *testing.T) {
		t.Parallel()
		var d streamDiag
		diag := bpaDiag("us-west-2")
		d.add(streamLine{Type: "diagnostic", Diagnostic: &diag})
		assert.Len(t, d.Lines, 1)
		assert.Equal(t, []string{"us-west-2"}, d.BPARegions)
	})

	t.Run("error でない診断は足さない", func(t *testing.T) {
		t.Parallel()
		var d streamDiag
		d.add(streamLine{Type: "diagnostic", Diagnostic: &streamDiagnostic{Severity: "warning", Summary: "x"}})
		assert.Empty(t, d.Lines)
	})
}

func Test_permissionSetTargets(t *testing.T) {
	t.Parallel()

	t.Run("key ごとの instance を返す", func(t *testing.T) {
		t.Parallel()
		got, err := permissionSetTargets("module.p.aws_ssoadmin_permission_set.this", []string{"read_only"})
		require.NoError(t, err)
		assert.Equal(t, map[string]declaredTarget{
			`module.p.aws_ssoadmin_permission_set.this["read_only"]`: {kind: identityKindPermissionSet, label: "permission set read_only"},
		}, got)
	})

	t.Run("key の形が不正なら errIdentityDecl", func(t *testing.T) {
		t.Parallel()
		_, err := permissionSetTargets("x", []string{"Bad-Key"})
		require.ErrorIs(t, err, errIdentityDecl)
	})
}

func Test_permissionSetTags(t *testing.T) {
	t.Parallel()

	t.Run("tags_all を返す", func(t *testing.T) {
		t.Parallel()
		got, err := permissionSetTags(map[string]any{"tags_all": map[string]any{"owner": "x"}}, "ps")
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"owner": "x"}, got)
	})

	t.Run("文字列でない値は errIdentityState", func(t *testing.T) {
		t.Parallel()
		_, err := permissionSetTags(map[string]any{"tags_all": map[string]any{"owner": 1}}, "ps")
		require.ErrorIs(t, err, errIdentityState)
	})

	t.Run("空なら errIdentityState", func(t *testing.T) {
		t.Parallel()
		_, err := permissionSetTags(map[string]any{}, "ps")
		require.ErrorIs(t, err, errIdentityState)
	})
}
