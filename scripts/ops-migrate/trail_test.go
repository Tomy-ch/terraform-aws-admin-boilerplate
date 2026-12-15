package main

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudtrail"
	cttypes "github.com/aws/aws-sdk-go-v2/service/cloudtrail/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	planKey  = "AK-proj-sandbox-ci-ops-plan"
	applyKey = "AK-proj-sandbox-ci-ops-apply"
)

func ctEvent(id, key string, at time.Time, source, name, reqID string, params map[string]any) cttypes.Event {
	body, _ := json.Marshal(map[string]any{
		"eventID": id, "eventSource": source, "eventName": name, "requestID": reqID,
		"userIdentity": map[string]any{"accessKeyId": key}, "requestParameters": params,
	})

	return cttypes.Event{EventId: aws.String(id), EventTime: aws.Time(at), AccessKeyId: aws.String(key), CloudTrailEvent: aws.String(string(body))}
}

// applied は、plan と apply を走らせ、2行を送った後の場です。plan と apply の要求と、記録の書き込みに伴う KMS の event を
// CloudTrail の偽物に置く。
func applied(t *testing.T) *world {
	t.Helper()

	w := newWorld(t)
	d, v := w.plan(t)
	require.NoError(t, runApply(context.Background(), w.applyFlags(d, v), w.dir, &bytes.Buffer{}, w.deps()))
	ledgerKMS := ctEvent("own", applyKey, testNow, "kms.amazonaws.com", "GenerateDataKey", "r0",
		map[string]any{"encryptionContext": map[string]any{"aws:s3:arn": "arn:aws:s3:::" + testBucket + "/sandbox/e-1/approval.json"}})
	w.trail.pages[planKey] = [][]cttypes.Event{{
		ctEvent("p1", planKey, testNow, "kms.amazonaws.com", "DescribeKey", "rp1", map[string]any{"keyId": "k1"}),
		ctEvent("p2", planKey, testNow, "sns.amazonaws.com", "GetTopicAttributes", "rp2", map[string]any{"topicArn": testTopic}),
	}}
	w.trail.pages[applyKey] = [][]cttypes.Event{
		{
			ledgerKMS,
			ctEvent("a1", applyKey, testNow, "kms.amazonaws.com", "DescribeKey", "ra1", map[string]any{"keyId": "k1"}),
			ctEvent("a2", applyKey, testNow, "kms.amazonaws.com", "ScheduleKeyDeletion", "req-kms", map[string]any{"keyId": "k1", "pendingWindowInDays": 7}),
		},
		{
			ctEvent("a3", applyKey, testNow, "sns.amazonaws.com", "GetTopicAttributes", "ra3", map[string]any{"topicArn": testTopic}),
			ctEvent("a4", applyKey, testNow, "sns.amazonaws.com", "DeleteTopic", "req-sns", map[string]any{"topicArn": testTopic}),
		},
	}
	w.advance(2 * time.Hour)

	return w
}

func Test_runVerify(t *testing.T) {
	t.Parallel()

	flags := func(w *world) verifyFlags {
		return verifyFlags{commonFlags: w.common(verifyRole), Lag: 15 * time.Minute}
	}

	t.Run("plan と各試行の session の窓の event を頁ごとに引き、照合の状態の数を出す", func(t *testing.T) {
		t.Parallel()

		w := applied(t)
		var out bytes.Buffer
		slept := 0
		d := w.deps()
		d.sleep = func(context.Context, time.Duration) error { slept++; return nil }
		require.NoError(t, runVerify(context.Background(), flags(w), w.dir, &out, d))
		assert.Equal(t, "診断: service=kms; operation=ScheduleKeyDeletion\n診断: service=sns; operation=DeleteTopic\n"+
			"照合: 一致=2; 要求IDの欠け=0; 照合待ち=0; 候補が複数=0; 承認行の無い要求=0\nLookupEvents の要求: 3\n", out.String())
		assert.Equal(t, []string{planKey + "@", applyKey + "@", applyKey + "@1"}, w.trail.calls)
		assert.Equal(t, 1, slept, "頁の間だけ待つ")
	})

	t.Run("機構を通らない要求は承認行の無い要求として挙げ、errVerifyFindings", func(t *testing.T) {
		t.Parallel()

		w := applied(t)
		w.trail.pages[applyKey][1] = append(w.trail.pages[applyKey][1],
			ctEvent("x", applyKey, testNow, "kms.amazonaws.com", "DeleteAlias", "rx", map[string]any{"aliasName": "alias/a"}))
		var out bytes.Buffer
		err := runVerify(context.Background(), flags(w), w.dir, &out, w.deps())
		require.ErrorIs(t, err, errVerifyFindings)
		assert.Contains(t, out.String(), "承認行の無い要求=1")
	})

	t.Run("plan の session の、plan の段で許さない要求を挙げる", func(t *testing.T) {
		t.Parallel()

		w := applied(t)
		w.trail.pages[planKey][0] = append(w.trail.pages[planKey][0],
			ctEvent("px", planKey, testNow, "sns.amazonaws.com", "DeleteTopic", "rpx", map[string]any{"topicArn": testTopic}))
		require.ErrorIs(t, runVerify(context.Background(), flags(w), w.dir, &bytes.Buffer{}, w.deps()), errVerifyFindings)
	})

	t.Run("配信を待つ間の照合待ちは所見にしない", func(t *testing.T) {
		t.Parallel()

		w := applied(t)
		w.trail.pages[applyKey] = nil
		w.advance(-2 * time.Hour)
		var out bytes.Buffer
		require.NoError(t, runVerify(context.Background(), flags(w), w.dir, &out, w.deps()))
		assert.Contains(t, out.String(), "照合待ち=2")
	})

	t.Run("CloudTrail を引けなければ errTrail", func(t *testing.T) {
		t.Parallel()

		w := applied(t)
		w.trail.err = apiErr{code: "ThrottlingException", status: 400}
		require.ErrorIs(t, runVerify(context.Background(), flags(w), w.dir, &bytes.Buffer{}, w.deps()), errTrail)
	})

	t.Run("manifest が無ければ errRecordMissing", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		require.ErrorIs(t, runVerify(context.Background(), flags(w), w.dir, &bytes.Buffer{}, w.deps()), errRecordMissing)
	})

	t.Run("manifest の region が起動の値と違えば errMismatch", func(t *testing.T) {
		t.Parallel()

		w := applied(t)
		f := flags(w)
		f.Region = "us-east-1"
		require.ErrorIs(t, runVerify(context.Background(), f, w.dir, &bytes.Buffer{}, w.deps()), errMismatch)
	})

	t.Run("負の猶予は errUsage", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		f := flags(w)
		f.Lag = -time.Second
		require.ErrorIs(t, runVerify(context.Background(), f, w.dir, &bytes.Buffer{}, w.deps()), errUsage)
	})
}

func Test_verifyInputOf(t *testing.T) {
	t.Parallel()

	m := manifest{
		PlanSession: planSessionRecord{AccessKeyID: "AKP", Started: "2026-12-15T00:00:00Z", CredentialExpiry: "2026-12-15T01:00:00Z"},
		Lines:       []manifestLine{{Preconditions: []precondition{{Argv: []string{"kms", "describe-key", "--key-id", "k"}}}}},
	}
	start := func(k int, key string) attemptStartRecord {
		return attemptStartRecord{Attempt: k, AccessKeyID: key, Started: "2026-12-15T02:00:00Z", CredentialExpiry: "2026-12-15T03:00:00Z"}
	}

	t.Run("plan と試行の session、意図の在る行、前提の読み取りを組む", func(t *testing.T) {
		t.Parallel()

		hist := []attemptLog{
			{Start: start(1, "AK1"), Intents: map[int]intentRecord{2: {Argv: []string{"b"}}, 1: {Argv: []string{"a"}}}, Results: map[int]resultRecord{1: {RequestIDs: []string{"r"}, Requests: 1}}},
			{Start: start(2, "AK2"), End: &attemptEndRecord{Ended: "2026-12-15T02:30:00Z"}, Intents: map[int]intentRecord{}, Results: map[int]resultRecord{2: {Resolution: resolvedByPost}}},
		}
		got, err := verifyInputOf(m, hist)
		require.NoError(t, err)
		at := func(s string) time.Time { v, _ := time.Parse(time.RFC3339, s); return v }
		assert.Equal(t, []trailSession{
			{Phase: phasePlan, AccessKeyID: "AKP", Start: at("2026-12-15T00:00:00Z"), CredentialExpiry: at("2026-12-15T01:00:00Z")},
			{Phase: phaseApply, Attempt: 1, AccessKeyID: "AK1", Start: at("2026-12-15T02:00:00Z"), CredentialExpiry: at("2026-12-15T03:00:00Z")},
			{Phase: phaseApply, Attempt: 2, AccessKeyID: "AK2", Start: at("2026-12-15T02:00:00Z"), End: at("2026-12-15T02:30:00Z"), CredentialExpiry: at("2026-12-15T03:00:00Z")},
		}, got.Sessions)
		assert.Equal(t, []sentLine{
			{Attempt: 1, Line: 1, Argv: []string{"a"}, RequestIDs: []string{"r"}, Requests: 1},
			{Attempt: 1, Line: 2, Argv: []string{"b"}},
		}, got.Lines, "事後の読み取りで確かめた結果は送った行にしない")
		assert.Equal(t, [][]string{{"kms", "describe-key", "--key-id", "k"}}, got.Reads)
	})

	t.Run("plan の session の記録を読めなければ errManifest", func(t *testing.T) {
		t.Parallel()

		bad := m
		bad.PlanSession.Started = "x"
		_, err := verifyInputOf(bad, nil)
		require.ErrorIs(t, err, errManifest)
	})

	for name, a := range map[string]attemptLog{
		"開始の時刻":      {Start: attemptStartRecord{Attempt: 1, AccessKeyID: "AK", Started: "x", CredentialExpiry: "2026-12-15T03:00:00Z"}},
		"失効の時刻":      {Start: attemptStartRecord{Attempt: 1, AccessKeyID: "AK", Started: "2026-12-15T03:00:00Z", CredentialExpiry: "x"}},
		"終了の時刻":      {Start: start(1, "AK"), End: &attemptEndRecord{Ended: "x"}},
		"access key": {Start: start(1, "")},
	} {
		t.Run("試行の"+name+"を読めなければ errRecord", func(t *testing.T) {
			t.Parallel()

			_, err := verifyInputOf(m, []attemptLog{a})
			require.ErrorIs(t, err, errRecord)
		})
	}
}

func Test_lookupEvents(t *testing.T) {
	t.Parallel()

	ev := func(id string) cttypes.Event { return cttypes.Event{EventId: aws.String(id)} }

	t.Run("access key と窓で引き、続きの token が尽きるまで頁を読み、要求の数を返す", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		w.trail.pages["AK"] = [][]cttypes.Event{{ev("1")}, {ev("2")}, {ev("3")}}
		got, n, err := lookupEvents(context.Background(), w.deps(), w.trail, "AK", testNow, testNow.Add(time.Hour))
		require.NoError(t, err)
		assert.Equal(t, []cttypes.Event{ev("1"), ev("2"), ev("3")}, got)
		assert.Equal(t, 3, n)
	})

	t.Run("event が無くても1回引く", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		got, n, err := lookupEvents(context.Background(), w.deps(), w.trail, "AK", testNow, testNow)
		require.NoError(t, err)
		assert.Empty(t, got)
		assert.Equal(t, 1, n)
	})

	t.Run("続きの token が繰り返されれば errTrail", func(t *testing.T) {
		t.Parallel()

		_, _, err := lookupEvents(context.Background(), newWorld(t).deps(), repeatTrail{}, "AK", testNow, testNow)
		require.ErrorIs(t, err, errTrail)
	})

	t.Run("待てなければ errTrail", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		w.trail.pages["AK"] = [][]cttypes.Event{{ev("1")}, {ev("2")}}
		d := w.deps()
		d.sleep = func(context.Context, time.Duration) error { return context.Canceled }
		_, _, err := lookupEvents(context.Background(), d, w.trail, "AK", testNow, testNow)
		require.ErrorIs(t, err, errTrail)
	})
}

// repeatTrail は、いつも同じ続きの token を返す CloudTrail の偽物です。
type repeatTrail struct{}

func (repeatTrail) LookupEvents(context.Context, *cloudtrail.LookupEventsInput, ...func(*cloudtrail.Options)) (*cloudtrail.LookupEventsOutput, error) {
	return &cloudtrail.LookupEventsOutput{NextToken: aws.String("same")}, nil
}

func Test_trailEventOf(t *testing.T) {
	t.Parallel()

	t.Run("requestParameters から argv を組み、ID・時刻・要求 ID・access key を持つ", func(t *testing.T) {
		t.Parallel()

		got, ok := trailEventOf(ctEvent("e", "AK", testNow, "kms.amazonaws.com", "ScheduleKeyDeletion", "r", map[string]any{"keyId": "k", "pendingWindowInDays": 7}), "aws", testBucket)
		require.True(t, ok)
		assert.Equal(t, trailEvent{EventID: "e", Time: testNow, AccessKeyID: "AK", RequestID: "r",
			Argv: []string{"kms", "schedule-key-deletion", "--key-id", "k", "--pending-window-in-days", "7"}}, got)
	})

	for name, params := range map[string]map[string]any{
		"GenerateDataKey": {"encryptionContext": map[string]any{"aws:s3:arn": "arn:aws:s3:::" + testBucket + "/sandbox/e-1/x.json"}},
	} {
		t.Run("証跡の Bucket の暗号化コンテキストの "+name+" は除く", func(t *testing.T) {
			t.Parallel()

			_, ok := trailEventOf(ctEvent("e", "AK", testNow, "kms.amazonaws.com", name, "r", params), "aws", testBucket)
			assert.False(t, ok)
			_, ok = trailEventOf(ctEvent("e", "AK", testNow, "kms.amazonaws.com", "Decrypt", "r", params), "aws", testBucket)
			assert.False(t, ok)
		})
	}

	for name, arn := range map[string]string{
		"ほかの Bucket": "arn:aws:s3:::other/x",
		"名前が前方で一致するだけの Bucket": "arn:aws:s3:::" + testBucket + "-2/x",
		"ほかの partition":        "arn:aws-cn:s3:::" + testBucket + "/x",
	} {
		t.Run(name+"の暗号化コンテキストの KMS の event は除かない", func(t *testing.T) {
			t.Parallel()

			got, ok := trailEventOf(ctEvent("e", "AK", testNow, "kms.amazonaws.com", "Decrypt", "r",
				map[string]any{"encryptionContext": map[string]any{"aws:s3:arn": arn}}), "aws", testBucket)
			assert.True(t, ok)
			assert.Empty(t, got.Argv)
		})
	}

	t.Run("JSON を読めない event は、組めない event として残す", func(t *testing.T) {
		t.Parallel()

		got, ok := trailEventOf(cttypes.Event{EventId: aws.String("e"), AccessKeyId: aws.String("AK"), CloudTrailEvent: aws.String("x")}, "aws", testBucket)
		assert.True(t, ok)
		assert.Equal(t, trailEvent{EventID: "e", AccessKeyID: "AK"}, got)
	})
}

func Test_argvOfEvent(t *testing.T) {
	t.Parallel()

	t.Run("型付きの操作を経て、機構が生成する字面の argv にする", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, []string{"sns", "delete-topic", "--topic-arn", "t"}, argvOfEvent("sns.amazonaws.com", "DeleteTopic", map[string]any{"topicArn": "t"}))
		assert.Equal(t, []string{"kms", "list-aliases"}, argvOfEvent("kms.amazonaws.com", "ListAliases", nil))
	})

	for name, c := range map[string]struct {
		source, name string
		params       map[string]any
	}{
		"知らない出どころ": {"ec2.amazonaws.com", "RunInstances", nil},
		"一覧に無い操作":  {"kms", "CreateKey", nil},
		"名前が空":     {"kms.amazonaws.com", "", nil},
		"宣言に無い引数":  {"sns.amazonaws.com", "DeleteTopic", map[string]any{"topicArn": "t", "force": "y"}},
		"文字列の欄に数":  {"sns.amazonaws.com", "DeleteTopic", map[string]any{"topicArn": 1.0}},
		"整数の欄に文字列": {"kms.amazonaws.com", "ScheduleKeyDeletion", map[string]any{"keyId": "k", "pendingWindowInDays": "7"}},
		"整数の欄に小数":  {"kms.amazonaws.com", "ScheduleKeyDeletion", map[string]any{"keyId": "k", "pendingWindowInDays": 7.5}},
		"構造の値":     {"sns.amazonaws.com", "DeleteTopic", map[string]any{"topicArn": map[string]any{}}},
		"必須の引数の欠け": {"sns.amazonaws.com", "DeleteTopic", map[string]any{}},
	} {
		t.Run(name+"は組めず空", func(t *testing.T) {
			t.Parallel()

			assert.Nil(t, argvOfEvent(c.source, c.name, c.params))
		})
	}
}

func Test_lowerCamel(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{"pending-window-in-days": "pendingWindowInDays", "key-id": "keyId", "bucket": "bucket", "": ""} {
		t.Run(in+"は "+want, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, want, lowerCamel(in))
		})
	}
}
