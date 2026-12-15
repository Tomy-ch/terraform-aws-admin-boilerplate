package main

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"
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

const ledgerKey = "arn:aws:kms:" + testRegion + ":111111111111:key/abcd"

func ctEvent(id, key string, at time.Time, source, name, reqID string, params map[string]any) cttypes.Event {
	body, _ := json.Marshal(map[string]any{
		"eventID": id, "eventSource": source, "eventName": name, "requestID": reqID,
		"userIdentity": map[string]any{"accessKeyId": key}, "requestParameters": params,
	})

	return cttypes.Event{EventId: aws.String(id), EventTime: aws.Time(at), AccessKeyId: aws.String(key), CloudTrailEvent: aws.String(string(body))}
}

// s3KMSEvent は、S3 が証跡の記録の Put に伴って呼んだ、証跡の鍵の KMS の event です。
func s3KMSEvent(id, key, name, invokedBy, keyID, object string) cttypes.Event {
	body, _ := json.Marshal(map[string]any{
		"eventID": id, "eventSource": "kms.amazonaws.com", "eventName": name, "requestID": "r-" + id,
		"userIdentity":      map[string]any{"accessKeyId": key, "invokedBy": invokedBy},
		"requestParameters": map[string]any{"keyId": keyID, "encryptionContext": map[string]any{"aws:s3:arn": object}},
	})

	return cttypes.Event{EventId: aws.String(id), EventTime: aws.Time(testNow), AccessKeyId: aws.String(key), CloudTrailEvent: aws.String(string(body))}
}

// applied は、plan と apply を走らせ、2行を送った後の場です。plan と apply の要求と、記録の書き込みに伴う KMS の event を
// CloudTrail の偽物に置く。
func applied(t *testing.T) *world {
	t.Helper()

	w := newWorld(t)
	d, v := w.plan(t)
	require.NoError(t, runApply(context.Background(), w.applyFlags(d, v), w.dir, &bytes.Buffer{}, w.deps()))
	w.trail.pages[planKey] = [][]cttypes.Event{{
		ctEvent("p1", planKey, testNow, "kms.amazonaws.com", "DescribeKey", "rp1", map[string]any{"keyId": "k1"}),
		ctEvent("p2", planKey, testNow, "sns.amazonaws.com", "GetTopicAttributes", "rp2", map[string]any{"topicArn": testTopic}),
	}}
	w.trail.pages[applyKey] = [][]cttypes.Event{
		{
			s3KMSEvent("own", applyKey, "GenerateDataKey", "s3.amazonaws.com", ledgerKey, "arn:aws:s3:::"+testBucket+"/sandbox/e-1/attempt-1/start.json"),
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

func verifyFlagsOf(w *world) verifyFlags {
	return verifyFlags{commonFlags: w.common(verifyRole), Lag: 15 * time.Minute, Regions: testRegion, LedgerKeyARN: ledgerKey}
}

func Test_runVerify(t *testing.T) {
	t.Parallel()

	run := func(w *world, f verifyFlags) (string, error) {
		var out bytes.Buffer
		err := runVerify(context.Background(), f, w.dir, &out, w.deps())

		return out.String(), err
	}

	t.Run("plan と各試行の session の窓の event を引き、承認の記録を照らしてから、照合の状態の数だけを出す", func(t *testing.T) {
		t.Parallel()

		w := applied(t)
		slept := 0
		d := w.deps()
		d.sleep = func(context.Context, time.Duration) error { slept++; return nil }
		var out bytes.Buffer
		require.NoError(t, runVerify(context.Background(), verifyFlagsOf(w), w.dir, &out, d))
		assert.Equal(t, "診断: service=kms; operation=ScheduleKeyDeletion\n診断: service=sns; operation=DeleteTopic\n"+
			"照合: 一致=2; 要求IDの欠け=0; 照合待ち=0; 候補が複数=0; 承認行の無い要求=0\n", out.String())
		assert.Equal(t, []string{planKey + "@", applyKey + "@", applyKey + "@1"}, w.trail.calls)
		assert.Equal(t, 2, slept, "session と頁をまたいで、2回目からの呼び出しの前に待つ")
	})

	t.Run("名指したリージョンのすべてで引き、別のリージョンの要求も照らす", func(t *testing.T) {
		t.Parallel()

		w := applied(t)
		other := &fakeTrail{pages: map[string][][]cttypes.Event{applyKey: {{
			ctEvent("x", applyKey, testNow, "kms.amazonaws.com", "DeleteAlias", "rx", map[string]any{"aliasName": "alias/a"}),
		}}}}
		w.trails = map[string]*fakeTrail{"us-east-1": other}
		f := verifyFlagsOf(w)
		f.Regions = testRegion + ",us-east-1"
		out, err := run(w, f)
		require.ErrorIs(t, err, errVerifyFindings)
		assert.Contains(t, out, "承認行の無い要求=1")
		assert.Len(t, other.calls, 2, "plan と試行 1 の session を、このリージョンでも引く")
	})

	for name, regions := range map[string]string{
		"manifest の region を含まない": "us-east-1",
		"重複":                      testRegion + "," + testRegion,
		"形の誤り":                    testRegion + ",tokyo",
		"空":                       "",
	} {
		t.Run("-regions が"+name+"なら、引かずに errUsage", func(t *testing.T) {
			t.Parallel()

			w := applied(t)
			f := verifyFlagsOf(w)
			f.Regions = regions
			_, err := run(w, f)
			require.ErrorIs(t, err, errUsage)
			assert.Empty(t, w.trail.calls)
		})
	}

	t.Run("-ledger-key-arn が KMS の鍵の ARN でなければ errUsage", func(t *testing.T) {
		t.Parallel()

		w := applied(t)
		f := verifyFlagsOf(w)
		f.LedgerKeyARN = "alias/x"
		_, err := run(w, f)
		require.ErrorIs(t, err, errUsage)
	})

	t.Run("機構を通らない要求は承認行の無い要求として挙げ、errVerifyFindings", func(t *testing.T) {
		t.Parallel()

		w := applied(t)
		w.trail.pages[applyKey][1] = append(w.trail.pages[applyKey][1],
			ctEvent("x", applyKey, testNow, "kms.amazonaws.com", "DeleteAlias", "rx", map[string]any{"aliasName": "alias/a"}))
		out, err := run(w, verifyFlagsOf(w))
		require.ErrorIs(t, err, errVerifyFindings)
		assert.Contains(t, out, "承認行の無い要求=1")
	})

	t.Run("S3 を経ない、証跡の Bucket の暗号化コンテキストの KMS の要求は除かない", func(t *testing.T) {
		t.Parallel()

		w := applied(t)
		w.trail.pages[applyKey][1] = append(w.trail.pages[applyKey][1],
			s3KMSEvent("direct", applyKey, "Decrypt", "", ledgerKey, "arn:aws:s3:::"+testBucket+"/sandbox/e-1/manifest.json"))
		out, err := run(w, verifyFlagsOf(w))
		require.ErrorIs(t, err, errVerifyFindings)
		assert.Contains(t, out, "承認行の無い要求=1")
	})

	t.Run("plan の session の、plan の段で許さない要求を挙げる", func(t *testing.T) {
		t.Parallel()

		w := applied(t)
		w.trail.pages[planKey][0] = append(w.trail.pages[planKey][0],
			ctEvent("px", planKey, testNow, "sns.amazonaws.com", "DeleteTopic", "rpx", map[string]any{"topicArn": testTopic}))
		_, err := run(w, verifyFlagsOf(w))
		require.ErrorIs(t, err, errVerifyFindings)
	})

	t.Run("前提の読み取りが、記録した回数を超えれば承認行の無い要求とする", func(t *testing.T) {
		t.Parallel()

		w := applied(t)
		w.trail.pages[applyKey][0] = append(w.trail.pages[applyKey][0],
			ctEvent("a1b", applyKey, testNow, "kms.amazonaws.com", "DescribeKey", "ra1b", map[string]any{"keyId": "k1"}))
		out, err := run(w, verifyFlagsOf(w))
		require.ErrorIs(t, err, errVerifyFindings)
		assert.Contains(t, out, "承認行の無い要求=1")
	})

	t.Run("試行の承認の記録が無ければ、引かずに errNotApproved", func(t *testing.T) {
		t.Parallel()

		w := applied(t)
		w.ledger.objects = slices.DeleteFunc(w.ledger.objects, func(o fakeObject) bool { return o.key == "sandbox/e-1/attempt-1/approval.json" })
		_, err := run(w, verifyFlagsOf(w))
		require.ErrorIs(t, err, errNotApproved)
		assert.Empty(t, w.trail.calls)
	})

	t.Run("制御ファイルが manifest の制御ファイルと違えば、引かずに errMismatch", func(t *testing.T) {
		t.Parallel()

		w := applied(t)
		w.write(t, "control.json", testControl+"\n")
		_, err := run(w, verifyFlagsOf(w))
		require.ErrorIs(t, err, errMismatch)
		assert.Empty(t, w.trail.calls)
	})

	t.Run("当時の制御ファイルのルールがいま期限を過ぎていても、event の時刻で照らす", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		w.write(t, "control.json", strings.Replace(testControl, `"reason":"topic を読む"}`, `"reason":"topic を読む","expires":"2026-12-15T01:00:00Z"}`, 1))
		d, v := w.plan(t)
		require.NoError(t, runApply(context.Background(), w.applyFlags(d, v), w.dir, &bytes.Buffer{}, w.deps()))
		w.trail.pages[planKey] = [][]cttypes.Event{{
			ctEvent("p1", planKey, testNow, "kms.amazonaws.com", "DescribeKey", "rp1", map[string]any{"keyId": "k1"}),
			ctEvent("p2", planKey, testNow, "sns.amazonaws.com", "GetTopicAttributes", "rp2", map[string]any{"topicArn": testTopic}),
		}}
		w.trail.pages[applyKey] = applied(t).trail.pages[applyKey]
		w.advance(48 * time.Hour)
		_, err := run(w, verifyFlagsOf(w))
		require.NoError(t, err)
	})

	t.Run("配信を待つ間の行は照合待ちとして出し、errVerifyPending", func(t *testing.T) {
		t.Parallel()

		w := applied(t)
		w.trail.pages[applyKey] = nil
		w.advance(-2*time.Hour + time.Minute)
		out, err := run(w, verifyFlagsOf(w))
		require.ErrorIs(t, err, errVerifyPending)
		assert.Contains(t, out, "照合待ち=2")
	})

	t.Run("配信を待ち終えても plan の session の要求が0件なら errTrail（何も見なかったのを一致にしない）", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		w.plan(t)
		w.advance(2 * time.Hour)
		_, err := run(w, verifyFlagsOf(w))
		require.ErrorIs(t, err, errTrail)
	})

	t.Run("plan の session の窓の外の event だけなら、0件として数える", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		w.plan(t)
		w.trail.pages[planKey] = [][]cttypes.Event{{
			ctEvent("late", planKey, testNow.Add(2*time.Hour), "kms.amazonaws.com", "DescribeKey", "r", map[string]any{"keyId": "k1"}),
		}}
		w.advance(3 * time.Hour)
		_, err := run(w, verifyFlagsOf(w))
		require.ErrorIs(t, err, errTrail)
	})

	t.Run("plan の直後で plan の session の要求がまだ無ければ、照合待ちとして errVerifyPending", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		w.plan(t)
		w.advance(14 * time.Minute)
		_, err := run(w, verifyFlagsOf(w))
		require.ErrorIs(t, err, errVerifyPending)
	})

	t.Run("同じ EventID で中身の違う event は errTrail", func(t *testing.T) {
		t.Parallel()

		w := applied(t)
		w.trail.pages[applyKey][1] = append(w.trail.pages[applyKey][1],
			ctEvent("a4", applyKey, testNow, "sns.amazonaws.com", "DeleteTopic", "other", map[string]any{"topicArn": testTopic}))
		_, err := run(w, verifyFlagsOf(w))
		require.ErrorIs(t, err, errTrail)
	})

	t.Run("出力を書けなければ errOutput", func(t *testing.T) {
		t.Parallel()

		w := applied(t)
		err := runVerify(context.Background(), verifyFlagsOf(w), w.dir, failWriter{}, w.deps())
		require.ErrorIs(t, err, errOutput)
	})

	t.Run("CloudTrail を引けなければ errTrail", func(t *testing.T) {
		t.Parallel()

		w := applied(t)
		w.trail.err = apiErr{code: "ThrottlingException", status: 400}
		_, err := run(w, verifyFlagsOf(w))
		require.ErrorIs(t, err, errTrail)
	})

	t.Run("manifest が無ければ errRecordMissing", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		_, err := run(w, verifyFlagsOf(w))
		require.ErrorIs(t, err, errRecordMissing)
	})

	t.Run("負の猶予は errUsage", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		f := verifyFlagsOf(w)
		f.Lag = -time.Second
		_, err := run(w, f)
		require.ErrorIs(t, err, errUsage)
	})
}

// failWriter は、書き込みに失敗する出力先です。
type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errNoResponse }

func Test_parseRegions(t *testing.T) {
	t.Parallel()

	t.Run("manifest の region を含む並び", func(t *testing.T) {
		t.Parallel()

		got, err := parseRegions("us-east-1,"+testRegion, testRegion)
		require.NoError(t, err)
		assert.Equal(t, []string{"us-east-1", testRegion}, got)
	})

	for name, s := range map[string]string{"空": "", "空の要素": testRegion + ",", "重複": testRegion + "," + testRegion, "形の誤り": "Tokyo", "manifest の region が無い": "us-east-1"} {
		t.Run(name+"は errUsage", func(t *testing.T) {
			t.Parallel()

			_, err := parseRegions(s, testRegion)
			require.ErrorIs(t, err, errUsage)
		})
	}
}

func Test_verifyInputOf(t *testing.T) {
	t.Parallel()

	read := func(k string) []string { return []string{"kms", "describe-key", "--key-id", k} }
	m := manifest{
		PlanSession: planSessionRecord{AccessKeyID: "AKP", Started: "2026-12-15T00:00:00Z", CredentialExpiry: "2026-12-15T01:00:00Z"},
		Lines: []manifestLine{
			{N: 1, Argv: []string{"x", "a"}, Preconditions: []precondition{{Argv: read("a")}}},
			{N: 2, Argv: []string{"x", "b"}, Preconditions: []precondition{{Argv: read("b")}}},
		},
	}
	attempt := func(k int, key string) attemptLog {
		a := *newAttemptLog()
		a.Start = attemptStartRecord{Attempt: k, AccessKeyID: key, Started: "2026-12-15T02:00:00Z", CredentialExpiry: "2026-12-15T03:00:00Z"}

		return a
	}
	at := func(s string) time.Time { v, _ := time.Parse(time.RFC3339, s); return v }

	t.Run("plan と試行の session、送った行、記録した読み取りの数の許しを組む", func(t *testing.T) {
		t.Parallel()

		a1 := attempt(1, "AK1")
		a1.Reads[1] = []readRecord{{Index: 1, Argv: read("a")}}
		a1.Intents[1] = intentRecord{Argv: m.Lines[0].Argv}
		a1.Results[1] = resultRecord{RequestIDs: []string{"r"}, Requests: 1}
		a1.Reads[2] = []readRecord{{Index: 1, Argv: read("b")}}
		a1.Intents[2] = intentRecord{Argv: m.Lines[1].Argv}
		a2 := attempt(2, "AK2")
		a2.End = &attemptEndRecord{Ended: "2026-12-15T02:30:00Z"}
		a2.Reads[2] = []readRecord{{Index: 1, Argv: read("b")}}
		a2.Resolutions[2] = resolutionRecord{IntentAttempt: 1}
		got, err := verifyInputOf(m, []attemptLog{a1, a2})
		require.NoError(t, err)
		assert.Equal(t, []trailSession{
			{Phase: phasePlan, AccessKeyID: "AKP", Start: at("2026-12-15T00:00:00Z"), CredentialExpiry: at("2026-12-15T01:00:00Z")},
			{Phase: phaseApply, Attempt: 1, AccessKeyID: "AK1", Start: at("2026-12-15T02:00:00Z"), CredentialExpiry: at("2026-12-15T03:00:00Z")},
			{Phase: phaseApply, Attempt: 2, AccessKeyID: "AK2", Start: at("2026-12-15T02:00:00Z"), End: at("2026-12-15T02:30:00Z"), CredentialExpiry: at("2026-12-15T03:00:00Z")},
		}, got.Sessions)
		assert.Equal(t, []sentLine{
			{Attempt: 1, Line: 1, Argv: m.Lines[0].Argv, RequestIDs: []string{"r"}, Requests: 1},
			{Attempt: 1, Line: 2, Argv: m.Lines[1].Argv},
		}, got.Lines, "解決は送った行にしない")
		assert.Equal(t, []allowedRead{
			{Attempt: 1, Argv: read("a"), Count: 1}, {Attempt: 1, Argv: read("b"), Count: 1}, {Attempt: 2, Argv: read("b"), Count: 1},
		}, got.Reads)
	})

	t.Run("AWS のエラーで止まった試行は、記録の無い後の行の読み取りを許さない", func(t *testing.T) {
		t.Parallel()

		a1 := attempt(1, "AK1")
		a1.Reads[1] = []readRecord{{Index: 1, Argv: read("a")}}
		a1.Intents[1] = intentRecord{Argv: m.Lines[0].Argv}
		a1.Results[1] = resultRecord{ErrorCode: "X", Requests: 1}
		got, err := verifyInputOf(m, []attemptLog{a1})
		require.NoError(t, err)
		assert.Equal(t, []allowedRead{{Attempt: 1, Argv: read("a"), Count: 1}}, got.Reads)
	})

	t.Run("送らなかったと記録した行は送った行にしない", func(t *testing.T) {
		t.Parallel()

		a1 := attempt(1, "AK1")
		a1.Intents[1] = intentRecord{Argv: m.Lines[0].Argv}
		a1.Results[1] = resultRecord{NotSent: "expired"}
		got, err := verifyInputOf(m, []attemptLog{a1})
		require.NoError(t, err)
		assert.Empty(t, got.Lines)
	})

	t.Run("plan の session の記録を読めなければ errManifest", func(t *testing.T) {
		t.Parallel()

		bad := m
		bad.PlanSession.Started = "x"
		_, err := verifyInputOf(bad, nil)
		require.ErrorIs(t, err, errManifest)
	})

	for name, mutate := range map[string]func(*attemptLog){
		"開始の時刻":      func(a *attemptLog) { a.Start.Started = "x" },
		"失効の時刻":      func(a *attemptLog) { a.Start.CredentialExpiry = "x" },
		"終了の時刻":      func(a *attemptLog) { a.End = &attemptEndRecord{Ended: "x"} },
		"access key": func(a *attemptLog) { a.Start.AccessKeyID = "" },
	} {
		t.Run("試行の"+name+"を読めなければ errRecord", func(t *testing.T) {
			t.Parallel()

			a := attempt(1, "AK1")
			mutate(&a)
			_, err := verifyInputOf(m, []attemptLog{a})
			require.ErrorIs(t, err, errRecord)
		})
	}
}

func Test_pacer_wait(t *testing.T) {
	t.Parallel()

	t.Run("初めは待たず、前の呼び出しからの経過を引いた残りだけ待つ", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		var waits []time.Duration
		d := w.deps()
		d.sleep = func(_ context.Context, wait time.Duration) error { waits = append(waits, wait); return nil }
		p := &pacer{}
		require.NoError(t, p.wait(context.Background(), d))
		w.advance(200 * time.Millisecond)
		require.NoError(t, p.wait(context.Background(), d))
		w.advance(lookupInterval)
		require.NoError(t, p.wait(context.Background(), d))
		assert.Equal(t, []time.Duration{300 * time.Millisecond}, waits)
	})

	t.Run("待てなければ errTrail", func(t *testing.T) {
		t.Parallel()

		d := newWorld(t).deps()
		d.sleep = func(context.Context, time.Duration) error { return context.Canceled }
		p := &pacer{last: testNow}
		require.ErrorIs(t, p.wait(context.Background(), d), errTrail)
	})
}

func Test_checkEventIDs(t *testing.T) {
	t.Parallel()

	e := trailEvent{EventID: "e", RequestID: "r", Argv: []string{"a"}}
	t.Run("同じ中身の同じ EventID は通る", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, checkEventIDs([]trailEvent{e, e}))
	})

	t.Run("中身の違う同じ EventID は errTrail", func(t *testing.T) {
		t.Parallel()

		other := e
		other.Argv = []string{"b"}
		require.ErrorIs(t, checkEventIDs([]trailEvent{e, other}), errTrail)
	})
}

func Test_ceilSecond(t *testing.T) {
	t.Parallel()

	t.Run("秒の境はそのまま、端数は次の秒へ切り上げる", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, testNow, ceilSecond(testNow))
		assert.Equal(t, testNow.Add(time.Second), ceilSecond(testNow.Add(time.Nanosecond)))
		assert.Equal(t, testNow.Add(time.Second), ceilSecond(testNow.Add(time.Second-time.Nanosecond)))
	})
}

func Test_lookupEvents(t *testing.T) {
	t.Parallel()

	ev := func(id string) cttypes.Event { return cttypes.Event{EventId: aws.String(id)} }

	t.Run("access key と窓で引き、続きの token が尽きるまで頁を読む", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		w.trail.pages["AK"] = [][]cttypes.Event{{ev("1")}, {ev("2")}, {ev("3")}}
		got, err := lookupEvents(context.Background(), w.deps(), w.trail, &pacer{}, "AK", testNow, testNow.Add(time.Hour))
		require.NoError(t, err)
		assert.Equal(t, []cttypes.Event{ev("1"), ev("2"), ev("3")}, got)
		assert.Equal(t, []string{"AK@", "AK@1", "AK@2"}, w.trail.calls)
	})

	t.Run("event が無くても1回引く", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		got, err := lookupEvents(context.Background(), w.deps(), w.trail, &pacer{}, "AK", testNow, testNow)
		require.NoError(t, err)
		assert.Empty(t, got)
		assert.Len(t, w.trail.calls, 1)
	})

	t.Run("続きの token が繰り返されれば errTrail", func(t *testing.T) {
		t.Parallel()

		_, err := lookupEvents(context.Background(), newWorld(t).deps(), repeatTrail{}, &pacer{}, "AK", testNow, testNow)
		require.ErrorIs(t, err, errTrail)
	})

	t.Run("待てなければ、引かずに errTrail", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		d := w.deps()
		d.sleep = func(context.Context, time.Duration) error { return context.Canceled }
		_, err := lookupEvents(context.Background(), d, w.trail, &pacer{last: testNow}, "AK", testNow, testNow)
		require.ErrorIs(t, err, errTrail)
		assert.Empty(t, w.trail.calls)
	})
}

// repeatTrail は、いつも同じ続きの token を返す CloudTrail の偽物です。
type repeatTrail struct{}

func (repeatTrail) LookupEvents(context.Context, *cloudtrail.LookupEventsInput, ...func(*cloudtrail.Options)) (*cloudtrail.LookupEventsOutput, error) {
	return &cloudtrail.LookupEventsOutput{NextToken: aws.String("same")}, nil
}

func Test_trailEventOf(t *testing.T) {
	t.Parallel()

	of := func(e cttypes.Event) (trailEvent, bool, error) { return trailEventOf(e, "aws", testBucket, ledgerKey) }
	object := "arn:aws:s3:::" + testBucket + "/sandbox/e-1/x.json"

	t.Run("requestParameters から argv を組み、ID・時刻・要求 ID・access key を持つ", func(t *testing.T) {
		t.Parallel()

		got, keep, err := of(ctEvent("e", "AK", testNow, "kms.amazonaws.com", "ScheduleKeyDeletion", "r", map[string]any{"keyId": "k", "pendingWindowInDays": 7}))
		require.NoError(t, err)
		assert.True(t, keep)
		assert.Equal(t, trailEvent{EventID: "e", Time: testNow, AccessKeyID: "AK", RequestID: "r",
			Argv: []string{"kms", "schedule-key-deletion", "--key-id", "k", "--pending-window-in-days", "7"}}, got)
	})

	for _, name := range []string{"GenerateDataKey", "Decrypt"} {
		t.Run("S3 が呼んだ、証跡の鍵と証跡の Bucket の object の "+name+" だけを除く", func(t *testing.T) {
			t.Parallel()

			_, keep, err := of(s3KMSEvent("e", "AK", name, "s3.amazonaws.com", ledgerKey, object))
			require.NoError(t, err)
			assert.False(t, keep)
		})
	}

	t.Run("鍵を resources で名指す event も除く", func(t *testing.T) {
		t.Parallel()

		body, _ := json.Marshal(map[string]any{
			"eventID": "e", "eventSource": "kms.amazonaws.com", "eventName": "Decrypt",
			"userIdentity": map[string]any{"accessKeyId": "AK", "invokedBy": "s3.amazonaws.com"}, "resources": []any{map[string]any{"ARN": ledgerKey}},
			"requestParameters": map[string]any{"encryptionContext": map[string]any{"aws:s3:arn": object}},
		})
		_, keep, err := of(cttypes.Event{EventId: aws.String("e"), EventTime: aws.Time(testNow), AccessKeyId: aws.String("AK"), CloudTrailEvent: aws.String(string(body))})
		require.NoError(t, err)
		assert.False(t, keep)
	})

	for name, e := range map[string]cttypes.Event{
		"S3 を経ない":              s3KMSEvent("e", "AK", "Decrypt", "", ledgerKey, object),
		"ほかのサービスが呼んだ":          s3KMSEvent("e", "AK", "Decrypt", "lambda.amazonaws.com", ledgerKey, object),
		"ほかの鍵":                 s3KMSEvent("e", "AK", "Decrypt", "s3.amazonaws.com", "arn:aws:kms:"+testRegion+":111111111111:key/other", object),
		"ほかの Bucket":           s3KMSEvent("e", "AK", "Decrypt", "s3.amazonaws.com", ledgerKey, "arn:aws:s3:::other/x"),
		"名前が前方で一致するだけの Bucket": s3KMSEvent("e", "AK", "Decrypt", "s3.amazonaws.com", ledgerKey, "arn:aws:s3:::"+testBucket+"-2/x"),
		"ほかの partition":        s3KMSEvent("e", "AK", "Decrypt", "s3.amazonaws.com", ledgerKey, "arn:aws-cn:s3:::"+testBucket+"/x"),
		"ほかの操作":                s3KMSEvent("e", "AK", "ScheduleKeyDeletion", "s3.amazonaws.com", ledgerKey, object),
	} {
		t.Run(name+"の KMS の event は除かない", func(t *testing.T) {
			t.Parallel()

			_, keep, err := of(e)
			require.NoError(t, err)
			assert.True(t, keep)
		})
	}

	good := ctEvent("e", "AK", testNow, "sns.amazonaws.com", "DeleteTopic", "r", map[string]any{"topicArn": "t"})
	for name, mutate := range map[string]func(*cttypes.Event){
		"EventID が無い":             func(e *cttypes.Event) { e.EventId = nil },
		"時刻が無い":                   func(e *cttypes.Event) { e.EventTime = nil },
		"本体を読めない":                 func(e *cttypes.Event) { e.CloudTrailEvent = aws.String("x") },
		"本体の eventID が食い違う":       func(e *cttypes.Event) { e.EventId = aws.String("other") },
		"本体の access key が外側と食い違う": func(e *cttypes.Event) { e.AccessKeyId = aws.String("AKOTHER") },
	} {
		t.Run(name+"なら errTrail", func(t *testing.T) {
			t.Parallel()

			e := good
			mutate(&e)
			_, _, err := of(e)
			require.ErrorIs(t, err, errTrail)
		})
	}

	t.Run("外側の access key が無ければ本体の値を使う", func(t *testing.T) {
		t.Parallel()

		e := good
		e.AccessKeyId = nil
		got, _, err := of(e)
		require.NoError(t, err)
		assert.Equal(t, "AK", got.AccessKeyID)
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
