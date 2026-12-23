package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/ownedattrs"
)

const (
	sbModule   = "module.sb.module.out"
	sbBucket   = sbModule + ".aws_s3_bucket.this"
	sbPolicy   = sbModule + ".aws_s3_bucket_policy.this"
	sbEncrypt  = sbModule + ".aws_s3_bucket_server_side_encryption_configuration.this"
	oldPolicy  = `"{\"Version\":\"2012-10-17\",\"Statement\":[{\"Sid\":\"old\"}]}"`
	newPolicy  = `"{\"Statement\":[{\"Sid\":\"new\"}],\"Version\":\"2012-10-17\"}"`
	sibPolicy  = `{\"Version\": \"2012-10-17\", \"Statement\": [{\"Sid\": \"new\"}]}`
	oldSSE     = `[{"rule":[{"apply_server_side_encryption_by_default":[{"kms_master_key_id":"arn:k1","sse_algorithm":"aws:kms"}],"bucket_key_enabled":true}]}]`
	newSSE     = `[{"rule":[{"apply_server_side_encryption_by_default":[{"kms_master_key_id":"arn:k2","sse_algorithm":"aws:kms"}],"bucket_key_enabled":true}]}]`
	newSSERule = `[{"apply_server_side_encryption_by_default":[{"kms_master_key_id":"arn:k2","sse_algorithm":"aws:kms"}],"blocked_encryption_types":[],"bucket_key_enabled":true}]`
)

// bucketState の policy と sse は JSON の値をそのまま渡す。
func bucketState(name, policy, sse string) string {
	return `{"bucket":"` + name + `","policy":` + policy + `,"server_side_encryption_configuration":` + sse + `}`
}

func bucketDrift(before, after string) string {
	return `{"address":"` + sbBucket + `","module_address":"` + sbModule + `","mode":"managed","type":"aws_s3_bucket","change":{"actions":["update"],"before":` +
		before + `,"after":` + after + `}}`
}

func bucketRes(name string) string {
	return `{"address":"` + sbBucket + `","mode":"managed","type":"aws_s3_bucket","values":{"bucket":"` + name + `"}}`
}

// policySib の policy は、JSON の文字列の中に置けるよう escape した本文（外側の引用符を付けない）。
func policySib(address, name, policy string) string {
	return `{"address":"` + address + `","mode":"managed","type":"aws_s3_bucket_policy","values":{"bucket":"` + name + `","policy":"` + policy + `"}}`
}

// encryptSib の rule は JSON の値をそのまま渡す。
func encryptSib(address, name, rule string) string {
	return `{"address":"` + address + `","mode":"managed","type":"aws_s3_bucket_server_side_encryption_configuration","values":{"bucket":"` + name +
		`","expected_bucket_owner":"","rule":` + rule + `}}`
}

func noop(address string) string {
	return `{"address":"` + address + `","change":{"actions":["no-op"]}}`
}

// bucketDriftPlan の各引数は、角括弧を省いた JSON の要素の並び（空なら空文字）。
func bucketDriftPlan(drift, changes, resources string) string {
	return `{"format_version":"1.2","resource_changes":[` + changes + `],"resource_drift":[` + drift + `],"prior_state":{"values":{"root_module":{` +
		`"child_modules":[{"address":"module.sb","child_modules":[{"address":"` + sbModule + `","resources":[` + resources + `]}]}]}}}}`
}

func Test_driftItems_バケットの写し(t *testing.T) {
	t.Parallel()

	owned := ownedattrs.NewSet([]ownedattrs.Pair{{Type: "aws_ecs_service", Attr: "task_definition"}})
	plan := func(t *testing.T, in string) []driftItem {
		t.Helper()
		got, err := driftItems([]byte(in), owned)
		require.NoError(t, err)
		return got
	}
	both := bucketDrift(bucketState("b", oldPolicy, oldSSE), bucketState("b", newPolicy, newSSE))
	policyOnly := bucketDrift(bucketState("b", oldPolicy, newSSE), bucketState("b", newPolicy, newSSE))
	sseOnly := bucketDrift(bucketState("b", newPolicy, oldSSE), bucketState("b", newPolicy, newSSE))
	sibs := bucketRes("b") + "," + policySib(sbPolicy, "b", sibPolicy) + "," + encryptSib(sbEncrypt, "b", newSSERule)
	noops := noop(sbPolicy) + "," + noop(sbEncrypt)
	left := func(attrs ...string) []driftItem {
		return []driftItem{{Op: "update", Address: sbBucket, Attrs: attrs}}
	}

	t.Run("policy と暗号化が、宣言どおりの兄弟の値に一致すれば外す", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, plan(t, bucketDriftPlan(both, noops, sibs)))
	})

	t.Run("policy だけが変わり、兄弟の本文に値で一致すれば外す", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, plan(t, bucketDriftPlan(policyOnly, noops, sibs)))
	})

	t.Run("暗号化だけが変わり、兄弟の rule に一致すれば外す", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, plan(t, bucketDriftPlan(sseOnly, noops, sibs)))
	})

	t.Run("兄弟の側の drift は、バケットの写しと並べて残す", func(t *testing.T) {
		t.Parallel()
		sibDrift := `{"address":"` + sbPolicy + `","module_address":"` + sbModule + `","mode":"managed","type":"aws_s3_bucket_policy",` +
			`"change":{"actions":["update"],"before":{"bucket":"b","policy":` + oldPolicy + `},"after":{"bucket":"b","policy":` + newPolicy + `}}}`
		got := plan(t, bucketDriftPlan(policyOnly+","+sibDrift, `{"address":"`+sbPolicy+`","change":{"actions":["update"]}}`+","+noop(sbEncrypt), sibs))
		assert.Equal(t, []driftItem{
			{Op: "update", Address: sbBucket, Attrs: []string{"policy"}},
			{Op: "update", Address: sbPolicy, Attrs: []string{"policy"}},
		}, got)
	})

	t.Run("バケットの写しを外しても、宣言どおりの兄弟の側の drift は残す", func(t *testing.T) {
		t.Parallel()
		sibDrift := `{"address":"` + sbEncrypt + `","module_address":"` + sbModule + `","mode":"managed","type":"aws_s3_bucket_server_side_encryption_configuration",` +
			`"change":{"actions":["update"],"before":{"bucket":"b","expected_bucket_owner":"x"},"after":{"bucket":"b","expected_bucket_owner":""}}}`
		got := plan(t, bucketDriftPlan(policyOnly+","+sibDrift, noops, sibs))
		assert.Equal(t, []driftItem{{Op: "update", Address: sbEncrypt, Attrs: []string{"expected_bucket_owner"}}}, got)
	})

	t.Run("policy の写しを外しても、写しの元の bucket policy 自身の drift は残す", func(t *testing.T) {
		t.Parallel()
		sibDrift := `{"address":"` + sbPolicy + `","module_address":"` + sbModule + `","mode":"managed","type":"aws_s3_bucket_policy",` +
			`"change":{"actions":["update"],"before":{"bucket":"b","policy":` + oldPolicy + `},"after":{"bucket":"b","policy":` + newPolicy + `}}}`
		got := plan(t, bucketDriftPlan(policyOnly+","+sibDrift, noops, sibs))
		assert.Equal(t, []driftItem{{Op: "update", Address: sbPolicy, Attrs: []string{"policy"}}}, got)
	})

	t.Run("兄弟の actions を読めなければ失敗する", func(t *testing.T) {
		t.Parallel()
		_, err := driftItems([]byte(bucketDriftPlan(policyOnly, `{"address":"`+sbPolicy+`","change":{"actions":"no-op"}}`, sibs)), owned)
		require.ErrorIs(t, err, errDriftJSON)
	})

	otherBucket := strings.Replace(bucketRes("b"), sbBucket, sbModule+".aws_s3_bucket.other", 1)
	for name, c := range map[string]struct {
		in   string
		want []driftItem
	}{
		"バケット自身が state に無い":               {bucketDriftPlan(policyOnly, noops, policySib(sbPolicy, "b", sibPolicy)+","+encryptSib(sbEncrypt, "b", newSSERule)), left("policy")},
		"別の address のバケットが同じ module で同名":  {bucketDriftPlan(policyOnly, noops, sibs+","+otherBucket), left("policy")},
		"bucket 名を読めないバケットが同じ module に在る": {bucketDriftPlan(policyOnly, noops, sibs+","+`{"address":"y","mode":"managed","type":"aws_s3_bucket","values":{}}`), left("policy")},
		"暗号化の rule に比べられる欄が無い": {
			bucketDriftPlan(bucketDrift(bucketState("b", newPolicy, oldSSE), bucketState("b", newPolicy, `[{"rule":[{}]}]`)), noops,
				bucketRes("b")+","+policySib(sbPolicy, "b", sibPolicy)+","+encryptSib(sbEncrypt, "b", `[{"blocked_encryption_types":[]}]`)),
			left("server_side_encryption_configuration"),
		},
		"暗号化だけが変わり、policy の兄弟が state に無い": {bucketDriftPlan(sseOnly, noops, bucketRes("b")+","+encryptSib(sbEncrypt, "b", newSSERule)), left("server_side_encryption_configuration")},
		"暗号化だけが変わり、policy の兄弟の plan に変更がある": {
			bucketDriftPlan(sseOnly, `{"address":"`+sbPolicy+`","change":{"actions":["update"]}}`+","+noop(sbEncrypt), sibs), left("server_side_encryption_configuration"),
		},
		"写しと兄弟の rule の値が provider の形でない": {
			bucketDriftPlan(bucketDrift(bucketState("b", newPolicy, oldSSE), bucketState("b", newPolicy, `[{"rule":[{"apply_server_side_encryption_by_default":"x","bucket_key_enabled":"x"}]}]`)), noops,
				bucketRes("b")+","+policySib(sbPolicy, "b", sibPolicy)+","+encryptSib(sbEncrypt, "b", `[{"apply_server_side_encryption_by_default":"x","bucket_key_enabled":"x"}]`)),
			left("server_side_encryption_configuration"),
		},
		"先頭の rule が正しくても、写しと兄弟の2つ目の rule が同じ壊れた形": {
			bucketDriftPlan(bucketDrift(bucketState("b", newPolicy, oldSSE), bucketState("b", newPolicy, `[{"rule":[{"apply_server_side_encryption_by_default":[{"kms_master_key_id":"arn:k2","sse_algorithm":"aws:kms"}],"bucket_key_enabled":true},{"apply_server_side_encryption_by_default":[{"kms_master_key_id":"arn:k2","sse_algorithm":1}],"bucket_key_enabled":true}]}]`)), noops,
				bucketRes("b")+","+policySib(sbPolicy, "b", sibPolicy)+","+encryptSib(sbEncrypt, "b", `[{"apply_server_side_encryption_by_default":[{"kms_master_key_id":"arn:k2","sse_algorithm":"aws:kms"}],"bucket_key_enabled":true},{"apply_server_side_encryption_by_default":[{"kms_master_key_id":"arn:k2","sse_algorithm":1}],"bucket_key_enabled":true}]`)),
			left("server_side_encryption_configuration"),
		},
		"写しと兄弟の rule が bucket_key_enabled だけを持つ": {
			bucketDriftPlan(bucketDrift(bucketState("b", newPolicy, oldSSE), bucketState("b", newPolicy, `[{"rule":[{"bucket_key_enabled":true}]}]`)), noops,
				bucketRes("b")+","+policySib(sbPolicy, "b", sibPolicy)+","+encryptSib(sbEncrypt, "b", `[{"bucket_key_enabled":true}]`)),
			left("server_side_encryption_configuration"),
		},
		"resource_changes の欄が無い":             {strings.Replace(bucketDriftPlan(policyOnly, "", sibs), `"resource_changes":[],`, "", 1), left("policy")},
		"兄弟の change の欠けた plan の後に no-op が在る": {bucketDriftPlan(policyOnly, `{"address":"`+sbPolicy+`"}`+","+noops, sibs), left("policy")},
		"prior_state が無い":                    {driftPlan(noops, both), left("policy", "server_side_encryption_configuration")},
		"policy の兄弟が state に無い":              {bucketDriftPlan(policyOnly, noops, bucketRes("b")+","+encryptSib(sbEncrypt, "b", newSSERule)), left("policy")},
		"暗号化の兄弟が state に無い":                  {bucketDriftPlan(sseOnly, noops, bucketRes("b")+","+policySib(sbPolicy, "b", sibPolicy)), left("server_side_encryption_configuration")},
		"policy の本文が違う":                      {bucketDriftPlan(policyOnly, noops, bucketRes("b")+","+policySib(sbPolicy, "b", `{\"Sid\":\"x\"}`)), left("policy")},
		"暗号化の鍵が違う":                           {bucketDriftPlan(sseOnly, noops, bucketRes("b")+","+encryptSib(sbEncrypt, "b", strings.Replace(newSSERule, "arn:k2", "arn:k3", 1))), left("server_side_encryption_configuration")},
		"暗号化の bucket_key_enabled が違う":        {bucketDriftPlan(sseOnly, noops, bucketRes("b")+","+policySib(sbPolicy, "b", sibPolicy)+","+encryptSib(sbEncrypt, "b", strings.Replace(newSSERule, "true", "false", 1))), left("server_side_encryption_configuration")},
		"兄弟の rule が1つ多い":                     {bucketDriftPlan(sseOnly, noops, bucketRes("b")+","+policySib(sbPolicy, "b", sibPolicy)+","+encryptSib(sbEncrypt, "b", "["+newSSERule[1:len(newSSERule)-1]+`,{"apply_server_side_encryption_by_default":[{"kms_master_key_id":"arn:k9","sse_algorithm":"aws:kms"}],"bucket_key_enabled":false}]`)), left("server_side_encryption_configuration")},
		"policy の兄弟の plan に変更がある":            {bucketDriftPlan(policyOnly, `{"address":"`+sbPolicy+`","change":{"actions":["update"]}}`+","+noop(sbEncrypt), sibs), left("policy")},
		"暗号化の兄弟の plan に変更がある":                {bucketDriftPlan(sseOnly, noop(sbPolicy)+","+`{"address":"`+sbEncrypt+`","change":{"actions":["update"]}}`, sibs), left("server_side_encryption_configuration")},
		"兄弟の plan が無い":                       {bucketDriftPlan(policyOnly, "", sibs), left("policy")},
		"policy だけが変わり、暗号化の兄弟が state に無い":    {bucketDriftPlan(policyOnly, noops, bucketRes("b")+","+policySib(sbPolicy, "b", sibPolicy)), left("policy")},
		"policy だけが変わり、暗号化の兄弟の plan に変更がある":  {bucketDriftPlan(policyOnly, noop(sbPolicy)+","+`{"address":"`+sbEncrypt+`","change":{"actions":["update"]}}`, sibs), left("policy")},
		"両方が変わり、policy は一致し暗号化の鍵が違う": {
			bucketDriftPlan(both, noops, bucketRes("b")+","+policySib(sbPolicy, "b", sibPolicy)+","+encryptSib(sbEncrypt, "b", strings.Replace(newSSERule, "arn:k2", "arn:k3", 1))),
			left("policy", "server_side_encryption_configuration"),
		},
		"両方が変わり、暗号化は一致し policy の本文が違う": {
			bucketDriftPlan(both, noops, bucketRes("b")+","+policySib(sbPolicy, "b", `{\"Sid\":\"x\"}`)+","+encryptSib(sbEncrypt, "b", newSSERule)),
			left("policy", "server_side_encryption_configuration"),
		},
		"兄弟の plan が2つ在る": {bucketDriftPlan(policyOnly, noops+","+noop(sbPolicy), sibs), left("policy")},
		"ほかの属性が混ざる": {
			bucketDriftPlan(bucketDrift(`{"bucket":"b","policy":`+oldPolicy+`,"tags":{}}`, `{"bucket":"b","policy":`+newPolicy+`,"tags":{"x":"y"}}`), noops, sibs),
			left("policy", "tags"),
		},
		"同じ module に同じ bucket 名のバケットが2つ在る": {bucketDriftPlan(policyOnly, noops, sibs+","+bucketRes("b")), left("policy")},
		"同じ bucket 名の policy の兄弟が2つ在る":     {bucketDriftPlan(policyOnly, noops+","+noop(sbPolicy+"2"), sibs+","+policySib(sbPolicy+"2", "b", sibPolicy)), left("policy")},
		"bucket 名を読めない兄弟が在る":               {bucketDriftPlan(policyOnly, noops, sibs+","+`{"address":"x","mode":"managed","type":"aws_s3_bucket_policy","values":{"policy":"{}"}}`), left("policy")},
		"address の無い兄弟が在る":                 {bucketDriftPlan(policyOnly, noops, sibs+","+`{"mode":"managed","type":"aws_s3_bucket_policy","values":{"bucket":"c","policy":"{}"}}`), left("policy")},
		"policy の写しが空": {
			bucketDriftPlan(bucketDrift(bucketState("b", oldPolicy, newSSE), bucketState("b", `""`, newSSE)), noops, sibs), left("policy"),
		},
		"暗号化の写しが空": {
			bucketDriftPlan(bucketDrift(bucketState("b", newPolicy, oldSSE), bucketState("b", newPolicy, `[]`)), noops, sibs+","+encryptSib(sbEncrypt+"x", "z", `[]`)),
			left("server_side_encryption_configuration"),
		},
		"兄弟が別の module に在る":  {strings.Replace(bucketDriftPlan(policyOnly, noops, bucketRes("b")), `"root_module":{`, `"root_module":{"resources":[`+policySib(sbPolicy, "b", sibPolicy)+","+encryptSib(sbEncrypt, "b", newSSERule)+`],`, 1), left("policy")},
		"兄弟が別の bucket 名のもの": {bucketDriftPlan(policyOnly, noops, bucketRes("b")+","+policySib(sbPolicy, "c", sibPolicy)+","+encryptSib(sbEncrypt, "b", newSSERule)), left("policy")},
		"前回と bucket 名が違う":   {bucketDriftPlan(bucketDrift(bucketState("a", oldPolicy, newSSE), bucketState("b", newPolicy, newSSE)), noops, sibs), left("bucket", "policy")},
		"兄弟が data source":   {bucketDriftPlan(policyOnly, noops, bucketRes("b")+","+strings.Replace(policySib(sbPolicy, "b", sibPolicy), `"managed"`, `"data"`, 1)), left("policy")},
	} {
		t.Run(name+"なら外さない", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, plan(t, c.in))
		})
	}
}

func Test_collectBucketSiblings(t *testing.T) {
	t.Parallel()

	var m driftStateModule
	require.NoError(t, json.Unmarshal([]byte(`{"resources":[`+bucketRes("b")+`],"child_modules":[{"address":"`+sbModule+`","resources":[`+
		bucketRes("b")+","+bucketRes("b")+","+policySib(sbPolicy, "b", "{}")+","+encryptSib(sbEncrypt, "b", "[]")+","+
		`{"address":"d","mode":"data","type":"aws_s3_bucket_policy","values":{"bucket":"b"}}`+`]},{"address":"module.broken","resources":[`+
		`{"address":"x","mode":"managed","type":"aws_s3_bucket_server_side_encryption_configuration","values":{}}]},{"address":"module.nameless","resources":[`+
		`{"address":"z","mode":"managed","type":"aws_s3_bucket","values":{}}]}]}`), &m))
	got := collectBucketSiblings(m)
	k := bucketKey{Module: sbModule, Bucket: "b"}

	t.Run("同じ bucket 名のバケットを module ごとに数える", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, map[bucketKey]int{{Bucket: "b"}: 1, k: 2}, got.Buckets)
	})

	t.Run("管理下の写しの元を module と bucket 名で集め、data source を入れない", func(t *testing.T) {
		t.Parallel()
		require.Len(t, got.Policy[k], 1)
		assert.Equal(t, sbPolicy, got.Policy[k][0].Address)
		require.Len(t, got.Encryption[k], 1)
		assert.Equal(t, sbEncrypt, got.Encryption[k][0].Address)
	})

	t.Run("bucket 名を読めないバケットか写しの元を持つ module を読めないとする", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, map[string]bool{"module.broken": true, "module.nameless": true}, got.Broken)
	})
}

func Test_plannedActions(t *testing.T) {
	t.Parallel()

	parse := func(t *testing.T, raw string) []plannedChange {
		t.Helper()
		var changes []plannedChange
		require.NoError(t, json.Unmarshal([]byte(raw), &changes))
		return changes
	}

	t.Run("address ごとに actions を繋ぐ", func(t *testing.T) {
		t.Parallel()
		got := plannedActions(parse(t, `[`+noop("a")+`,{"address":"b","change":{"actions":["delete","create"]}}]`))
		assert.Equal(t, map[string]string{"a": "no-op", "b": "delete+create"}, got)
	})

	t.Run("同じ address が2度現れたら空にする", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, map[string]string{"c": ""}, plannedActions(parse(t, `[`+noop("c")+`,`+noop("c")+`]`)))
	})

	t.Run("change の欠けた項目の後に同じ address が現れても空にする", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, map[string]string{"d": ""}, plannedActions(parse(t, `[{"address":"d"},`+noop("d")+`]`)))
	})

	t.Run("change の欠けた項目は登録しない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, plannedActions(parse(t, `[{"address":"e"}]`)))
	})
}

func Test_bucketCopyStale(t *testing.T) {
	t.Parallel()

	k := bucketKey{Module: sbModule, Bucket: "b"}
	sib := bucketSiblings{
		Buckets:    map[bucketKey]int{k: 1},
		Policy:     map[bucketKey][]bucketSibling{k: {{Address: sbPolicy, Values: map[string]any{"policy": `{"a":1}`}}}},
		Encryption: map[bucketKey][]bucketSibling{k: {{Address: sbEncrypt, Values: map[string]any{"rule": []any{}}}}},
		Broken:     map[string]bool{},
	}
	planned := map[string]string{sbPolicy: "no-op", sbEncrypt: "no-op"}
	drift := func(t *testing.T, raw string) resourceDrift {
		t.Helper()
		var r resourceDrift
		require.NoError(t, json.Unmarshal([]byte(raw), &r))
		return r
	}
	ok := bucketDrift(`{"bucket":"b","policy":"{}"}`, `{"bucket":"b","policy":"{\"a\": 1}"}`)

	t.Run("policy が宣言どおりの兄弟の本文に一致すれば真", func(t *testing.T) {
		t.Parallel()
		assert.True(t, bucketCopyStale(drift(t, ok), []string{"policy"}, sib, planned))
	})

	for name, c := range map[string]struct {
		raw     string
		attrs   []string
		sib     bucketSiblings
		planned map[string]string
	}{
		"変わった属性が無い":                   {ok, nil, sib, planned},
		"policy と別の属性":                {ok, []string{"policy", "tags"}, sib, planned},
		"バケットでない type":                {strings.Replace(ok, `"aws_s3_bucket"`, `"aws_s3_bucket_acl"`, 1), []string{"policy"}, sib, planned},
		"data source":                 {strings.Replace(ok, `"managed"`, `"data"`, 1), []string{"policy"}, sib, planned},
		"after に bucket 名が無い":         {bucketDrift(`{"bucket":"b"}`, `{"policy":"{\"a\":1}"}`), []string{"policy"}, sib, planned},
		"after が object でない":          {bucketDrift(`{"bucket":"b"}`, `"x"`), []string{"policy"}, sib, planned},
		"同じ bucket 名のバケットが2つ":         {ok, []string{"policy"}, bucketSiblings{Buckets: map[bucketKey]int{k: 2}, Policy: sib.Policy, Encryption: sib.Encryption, Broken: map[string]bool{}}, planned},
		"同じ bucket 名のバケットが state に無い": {ok, []string{"policy"}, bucketSiblings{Buckets: map[bucketKey]int{}, Policy: sib.Policy, Encryption: sib.Encryption, Broken: map[string]bool{}}, planned},
		"変わっていない属性の兄弟が無い":             {ok, []string{"policy"}, bucketSiblings{Buckets: sib.Buckets, Policy: sib.Policy, Encryption: map[bucketKey][]bucketSibling{}, Broken: map[string]bool{}}, planned},
		"変わっていない属性の兄弟が2つ":             {ok, []string{"policy"}, bucketSiblings{Buckets: sib.Buckets, Policy: sib.Policy, Encryption: map[bucketKey][]bucketSibling{k: {sib.Encryption[k][0], sib.Encryption[k][0]}}, Broken: map[string]bool{}}, planned},
		"変わっていない属性の兄弟の plan に変更":      {ok, []string{"policy"}, sib, map[string]string{sbPolicy: "no-op", sbEncrypt: "update"}},
		"変わった属性の兄弟が2つ":                {ok, []string{"policy"}, bucketSiblings{Buckets: sib.Buckets, Policy: map[bucketKey][]bucketSibling{k: {sib.Policy[k][0], sib.Policy[k][0]}}, Encryption: sib.Encryption, Broken: map[string]bool{}}, planned},
		"module に読めない兄弟が在る":           {ok, []string{"policy"}, bucketSiblings{Buckets: sib.Buckets, Policy: sib.Policy, Encryption: sib.Encryption, Broken: map[string]bool{sbModule: true}}, planned},
		"兄弟の plan が no-op でない":        {ok, []string{"policy"}, sib, map[string]string{sbPolicy: "update", sbEncrypt: "no-op"}},
		"兄弟の plan が空（重複）":             {ok, []string{"policy"}, sib, map[string]string{sbPolicy: "", sbEncrypt: "no-op"}},
		"暗号化の写しが兄弟と違う":                {bucketDrift(`{"bucket":"b"}`, `{"bucket":"b","server_side_encryption_configuration":`+newSSE+`}`), []string{"server_side_encryption_configuration"}, sib, planned},
	} {
		t.Run(name+"なら偽", func(t *testing.T) {
			t.Parallel()
			assert.False(t, bucketCopyStale(drift(t, c.raw), c.attrs, c.sib, c.planned))
		})
	}
}

func Test_policyCopyMatches(t *testing.T) {
	t.Parallel()

	s := bucketSibling{Values: map[string]any{"policy": `{"b":[1],"a":1}`}}

	t.Run("空白・キーの順・数の書き方だけが違えば一致する", func(t *testing.T) {
		t.Parallel()
		assert.True(t, policyCopyMatches(`{"a": 1.0, "b": [1]}`, s))
	})

	for name, c := range map[string]struct {
		copied any
		s      bucketSibling
	}{
		"本文が違う":                 {`{"a":2,"b":[1]}`, s},
		"写しが空":                  {"", s},
		"写しが文字列でない":             {nil, s},
		"写しが JSON の object でない": {`[1]`, bucketSibling{Values: map[string]any{"policy": `[1]`}}},
		"兄弟の本文が無い":              {`{"a":1}`, bucketSibling{Values: map[string]any{}}},
	} {
		t.Run(name+"なら偽", func(t *testing.T) {
			t.Parallel()
			assert.False(t, policyCopyMatches(c.copied, c.s))
		})
	}
}

func Test_encryptionCopyMatches(t *testing.T) {
	t.Parallel()

	parse := func(t *testing.T, raw string) any {
		t.Helper()
		var v any
		require.NoError(t, json.Unmarshal([]byte(raw), &v))
		return v
	}
	sibling := func(t *testing.T, rule string) bucketSibling {
		t.Helper()
		return bucketSibling{Values: map[string]any{"rule": parse(t, rule)}}
	}

	t.Run("写しの rule が兄弟の rule の写しの欄に一致すれば真", func(t *testing.T) {
		t.Parallel()
		assert.True(t, encryptionCopyMatches(parse(t, newSSE), sibling(t, newSSERule)))
	})

	for name, c := range map[string]struct{ copied, rule string }{
		"写しが空の list":         {`[]`, newSSERule},
		"写しが null":           {`null`, newSSERule},
		"写しの要素が2つ":           {`[` + newSSE[1:len(newSSE)-1] + `,` + newSSE[1:len(newSSE)-1] + `]`, newSSERule},
		"写しの要素が object でない":  {`[1]`, newSSERule},
		"写しに rule の外の欄が在る":   {strings.Replace(newSSE, `[{"rule":`, `[{"x":1,"rule":`, 1), newSSERule},
		"写しの rule が空":        {`[{"rule":[]}]`, `[]`},
		"写しの rule に知らない欄が在る": {strings.Replace(newSSE, `"bucket_key_enabled"`, `"blocked_encryption_types":[],"bucket_key_enabled"`, 1), newSSERule},
		"鍵が違う":               {newSSE, strings.Replace(newSSERule, "arn:k2", "arn:k3", 1)},
		"兄弟の rule が読めない":     {newSSE, `"x"`},
		"兄弟の rule の要素が読めない":  {newSSE, `[1]`},
	} {
		t.Run(name+"なら偽", func(t *testing.T) {
			t.Parallel()
			assert.False(t, encryptionCopyMatches(parse(t, c.copied), sibling(t, c.rule)))
		})
	}
}

func Test_encryptionRules(t *testing.T) {
	t.Parallel()

	parse := func(t *testing.T, raw string) any {
		t.Helper()
		var v any
		require.NoError(t, json.Unmarshal([]byte(raw), &v))
		return v
	}
	rule := func(key string, enabled bool) string {
		b := "false"
		if enabled {
			b = "true"
		}
		return `{"apply_server_side_encryption_by_default":[{"kms_master_key_id":"` + key + `","sse_algorithm":"aws:kms"}],"bucket_key_enabled":` + b + `}`
	}

	t.Run("写しの欄の外を落とし、逆の順に渡しても名前の順に並べる", func(t *testing.T) {
		t.Parallel()
		withExtra := strings.Replace(rule("a", false), `"bucket_key_enabled"`, `"x":1,"bucket_key_enabled"`, 1)
		got, ok := encryptionRules(parse(t, `[`+rule("b", true)+`,`+withExtra+`]`), false)
		require.True(t, ok)
		assert.Equal(t, []string{rule("a", false), rule("b", true)}, got)
	})

	t.Run("kms_master_key_id が空の文字列でも読める", func(t *testing.T) {
		t.Parallel()
		_, ok := encryptionRules(parse(t, `[`+rule("", true)+`]`), true)
		assert.True(t, ok)
	})

	for name, c := range map[string]struct {
		raw    string
		strict bool
	}{
		"strict で写しの欄の外を持つ":                            {`[` + strings.Replace(rule("a", true), `"bucket_key_enabled"`, `"x":1,"bucket_key_enabled"`, 1) + `]`, true},
		"bucket_key_enabled が欠ける":                      {`[{"apply_server_side_encryption_by_default":[{"kms_master_key_id":"a","sse_algorithm":"aws:kms"}]}]`, false},
		"apply_server_side_encryption_by_default が欠ける": {`[{"bucket_key_enabled":true}]`, false},
		"比べられる欄が1つも無い":                                 {`[{"blocked_encryption_types":[]}]`, false},
		"bucket_key_enabled が真偽値でない":                   {`[` + strings.Replace(rule("a", true), `"bucket_key_enabled":true`, `"bucket_key_enabled":"true"`, 1) + `]`, false},
		"既定の暗号化が list でない":                             {`[{"apply_server_side_encryption_by_default":"x","bucket_key_enabled":true}]`, false},
		"既定の暗号化が空の list":                               {`[{"apply_server_side_encryption_by_default":[],"bucket_key_enabled":true}]`, false},
		"既定の暗号化の要素が2つ":                                 {`[{"apply_server_side_encryption_by_default":[{"kms_master_key_id":"a","sse_algorithm":"aws:kms"},{"kms_master_key_id":"a","sse_algorithm":"aws:kms"}],"bucket_key_enabled":true}]`, false},
		"既定の暗号化の要素が object でない":                        {`[{"apply_server_side_encryption_by_default":[1],"bucket_key_enabled":true}]`, false},
		"既定の暗号化に知らない欄が在る":                              {`[{"apply_server_side_encryption_by_default":[{"kms_master_key_id":"a","sse_algorithm":"aws:kms","x":1}],"bucket_key_enabled":true}]`, false},
		"kms_master_key_id が文字列でない":                    {`[{"apply_server_side_encryption_by_default":[{"kms_master_key_id":1,"sse_algorithm":"aws:kms"}],"bucket_key_enabled":true}]`, false},
		"sse_algorithm が空":                             {`[` + `{"apply_server_side_encryption_by_default":[{"kms_master_key_id":"a","sse_algorithm":""}],"bucket_key_enabled":true}]`, false},
		"list でない":                                     {`{}`, false},
		"要素が object でない":                               {`[1]`, false},
	} {
		t.Run(name+"なら読めない", func(t *testing.T) {
			t.Parallel()
			_, ok := encryptionRules(parse(t, c.raw), c.strict)
			assert.False(t, ok)
		})
	}
}

func Test_encryptionRuleValid(t *testing.T) {
	t.Parallel()

	parse := func(t *testing.T, raw string) map[string]any {
		t.Helper()
		var v map[string]any
		require.NoError(t, json.Unmarshal([]byte(raw), &v))
		return v
	}

	t.Run("鍵と方式だけを持つ要素1つの list と真偽値なら真", func(t *testing.T) {
		t.Parallel()
		assert.True(t, encryptionRuleValid(parse(t, `{"apply_server_side_encryption_by_default":[{"kms_master_key_id":"a","sse_algorithm":"aws:kms"}],"bucket_key_enabled":false}`)))
	})

	for name, raw := range map[string]string{
		"sse_algorithm が数値":         `{"apply_server_side_encryption_by_default":[{"kms_master_key_id":"a","sse_algorithm":1}],"bucket_key_enabled":true}`,
		"sse_algorithm が欠ける":        `{"apply_server_side_encryption_by_default":[{"kms_master_key_id":"a","x":"aws:kms"}],"bucket_key_enabled":true}`,
		"kms_master_key_id が欠ける":    `{"apply_server_side_encryption_by_default":[{"sse_algorithm":"aws:kms","x":"a"}],"bucket_key_enabled":true}`,
		"bucket_key_enabled が null": `{"apply_server_side_encryption_by_default":[{"kms_master_key_id":"a","sse_algorithm":"aws:kms"}],"bucket_key_enabled":null}`,
	} {
		t.Run(name+"なら偽", func(t *testing.T) {
			t.Parallel()
			assert.False(t, encryptionRuleValid(parse(t, raw)))
		})
	}
}
