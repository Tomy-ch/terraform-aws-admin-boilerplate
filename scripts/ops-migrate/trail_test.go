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
			"照合: 一致=2; 要求IDの欠け=0; 照合待ち=0; 候補が複数=0; 承認行の無い要求=0\n", out.String())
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
		w.advance(-2*time.Hour + time.Minute)
		var out bytes.Buffer
		require.NoError(t, runVerify(context.Background(), flags(w), w.dir, &out, w.deps()))
		assert.Contains(t, out.String(), "照合待ち=2")
	})

	t.Run("前提の読み取りが同じ試行で2回あれば、2回目を承認行の無い要求とする", func(t *testing.T) {
		t.Parallel()

		w := applied(t)
		w.trail.pages[applyKey][0] = append(w.trail.pages[applyKey][0],
			ctEvent("a1b", applyKey, testNow, "kms.amazonaws.com", "DescribeKey", "ra1b", map[string]any{"keyId": "k1"}))
		var out bytes.Buffer
		require.ErrorIs(t, runVerify(context.Background(), flags(w), w.dir, &out, w.deps()), errVerifyFindings)
		assert.Contains(t, out.String(), "承認行の無い要求=1")
	})

	t.Run("制御ファイルが manifest の制御ファイルと違えば、引かずに errMismatch", func(t *testing.T) {
		t.Parallel()

		w := applied(t)
		w.write(t, "control.json", testControl+"\n")
		require.ErrorIs(t, runVerify(context.Background(), flags(w), w.dir, &bytes.Buffer{}, w.deps()), errMismatch)
		assert.Equal(t, []string{}, append([]string{}, w.trail.calls...))
	})

	t.Run("配信を待ち終えても plan の session の要求が0件なら errTrail（何も見なかったのを一致にしない）", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		w.plan(t)
		w.advance(2 * time.Hour)
		require.ErrorIs(t, runVerify(context.Background(), flags(w), w.dir, &bytes.Buffer{}, w.deps()), errTrail)
	})

	t.Run("plan の session の要求が0件でも、配信を待つ間は所見にしない", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		w.plan(t)
		w.advance(14 * time.Minute)
		require.NoError(t, runVerify(context.Background(), flags(w), w.dir, &bytes.Buffer{}, w.deps()))
	})

	t.Run("同じ EventID で中身の違う event は errTrail", func(t *testing.T) {
		t.Parallel()

		w := applied(t)
		w.trail.pages[applyKey][1] = append(w.trail.pages[applyKey][1],
			ctEvent("a4", applyKey, testNow, "sns.amazonaws.com", "DeleteTopic", "other", map[string]any{"topicArn": testTopic}))
		require.ErrorIs(t, runVerify(context.Background(), flags(w), w.dir, &bytes.Buffer{}, w.deps()), errTrail)
	})

	t.Run("時刻の無い event は errTrail", func(t *testing.T) {
		t.Parallel()

		w := applied(t)
		e := ctEvent("x", applyKey, testNow, "sns.amazonaws.com", "DeleteTopic", "r", map[string]any{"topicArn": testTopic})
		e.EventTime = nil
		w.trail.pages[applyKey][1] = append(w.trail.pages[applyKey][1], e)
		require.ErrorIs(t, runVerify(context.Background(), flags(w), w.dir, &bytes.Buffer{}, w.deps()), errTrail)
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

	read := func(k string) []string { return []string{"kms", "describe-key", "--key-id", k} }
	line := func(n int, k string) manifestLine {
		return manifestLine{N: n, Argv: []string{"x", k}, Preconditions: []precondition{{Argv: read(k)}}}
	}
	m := manifest{
		PlanSession: planSessionRecord{AccessKeyID: "AKP", Started: "2026-12-15T00:00:00Z", CredentialExpiry: "2026-12-15T01:00:00Z"},
		Lines:       []manifestLine{line(1, "a"), line(2, "b"), line(3, "c")},
	}
	attempt := func(k int, key string) attemptLog {
		return attemptLog{
			Start:   attemptStartRecord{Attempt: k, ManifestDigest: "d", AccessKeyID: key, Started: "2026-12-15T02:00:00Z", CredentialExpiry: "2026-12-15T03:00:00Z"},
			Intents: map[int]intentRecord{}, Results: map[int]resultRecord{}, Resolutions: map[int]resolutionRecord{},
		}
	}
	at := func(s string) time.Time { v, _ := time.Parse(time.RFC3339, s); return v }

	t.Run("plan と試行の session、送った行、試行ごとに処理した行の読み取りの許しを組む", func(t *testing.T) {
		t.Parallel()

		a1 := attempt(1, "AK1")
		a1.Intents[1] = intentRecord{Argv: m.Lines[0].Argv}
		a1.Results[1] = resultRecord{RequestIDs: []string{"r"}, Requests: 1}
		a1.Intents[2] = intentRecord{Argv: m.Lines[1].Argv}
		a2 := attempt(2, "AK2")
		a2.End = &attemptEndRecord{Ended: "2026-12-15T02:30:00Z"}
		a2.Resolutions[2] = resolutionRecord{IntentAttempt: 1, Reads: 1}
		got, err := verifyInputOf(m, "d", []attemptLog{a1, a2})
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
			{Attempt: 1, Argv: read("a"), Count: 1}, {Attempt: 1, Argv: read("b"), Count: 1}, {Attempt: 1, Argv: read("c"), Count: 1},
			{Attempt: 2, Argv: read("b"), Count: 1}, {Attempt: 2, Argv: read("c"), Count: 1},
		}, got.Reads, "試行 1 は行 3 で止まり、試行 2 は済んだ行 1 を読まない")
	})

	t.Run("前の試行で AWS のエラーの行が在れば、後の試行に読み取りを許さない", func(t *testing.T) {
		t.Parallel()

		a1 := attempt(1, "AK1")
		a1.Intents[1] = intentRecord{Argv: m.Lines[0].Argv}
		a1.Results[1] = resultRecord{ErrorCode: "X", Requests: 1}
		got, err := verifyInputOf(m, "d", []attemptLog{a1, attempt(2, "AK2")})
		require.NoError(t, err)
		assert.Equal(t, []allowedRead{{Attempt: 1, Argv: read("a"), Count: 1}, {Attempt: 1, Argv: read("b"), Count: 1}}, got.Reads)
	})

	t.Run("送らなかったと記録した行は送った行にしない", func(t *testing.T) {
		t.Parallel()

		a1 := attempt(1, "AK1")
		a1.Intents[1] = intentRecord{Argv: m.Lines[0].Argv}
		a1.Results[1] = resultRecord{NotSent: "expired"}
		got, err := verifyInputOf(m, "d", []attemptLog{a1})
		require.NoError(t, err)
		assert.Empty(t, got.Lines)
	})

	t.Run("plan の session の記録を読めなければ errManifest", func(t *testing.T) {
		t.Parallel()

		bad := m
		bad.PlanSession.Started = "x"
		_, err := verifyInputOf(bad, "d", nil)
		require.ErrorIs(t, err, errManifest)
	})

	for name, mutate := range map[string]func(*attemptLog){
		"試行の開始の記録が別の manifest を名指す": func(a *attemptLog) { a.Start.ManifestDigest = "other" },
		"意図の argv が manifest の行と違う": func(a *attemptLog) { a.Intents[1] = intentRecord{Argv: []string{"x", "z"}} },
		"意図の行が manifest に無い":        func(a *attemptLog) { a.Intents[4] = intentRecord{Argv: []string{"x", "a"}} },
	} {
		t.Run(name+"なら errMismatch", func(t *testing.T) {
			t.Parallel()

			a := attempt(1, "AK1")
			mutate(&a)
			_, err := verifyInputOf(m, "d", []attemptLog{a})
			require.ErrorIs(t, err, errMismatch)
		})
	}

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
			_, err := verifyInputOf(m, "d", []attemptLog{a})
			require.ErrorIs(t, err, errRecord)
		})
	}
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

	t.Run("access key と窓で引き、続きの token が尽きるまで頁を読み、要求の数を返す", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		w.trail.pages["AK"] = [][]cttypes.Event{{ev("1")}, {ev("2")}, {ev("3")}}
		got, err := lookupEvents(context.Background(), w.deps(), w.trail, "AK", testNow, testNow.Add(time.Hour))
		require.NoError(t, err)
		assert.Equal(t, []cttypes.Event{ev("1"), ev("2"), ev("3")}, got)
		assert.Equal(t, []string{"AK@", "AK@1", "AK@2"}, w.trail.calls)
	})

	t.Run("event が無くても1回引く", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		got, err := lookupEvents(context.Background(), w.deps(), w.trail, "AK", testNow, testNow)
		require.NoError(t, err)
		assert.Empty(t, got)
		assert.Len(t, w.trail.calls, 1)
	})

	t.Run("続きの token が繰り返されれば errTrail", func(t *testing.T) {
		t.Parallel()

		_, err := lookupEvents(context.Background(), newWorld(t).deps(), repeatTrail{}, "AK", testNow, testNow)
		require.ErrorIs(t, err, errTrail)
	})

	t.Run("待てなければ errTrail", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		w.trail.pages["AK"] = [][]cttypes.Event{{ev("1")}, {ev("2")}}
		d := w.deps()
		d.sleep = func(context.Context, time.Duration) error { return context.Canceled }
		_, err := lookupEvents(context.Background(), d, w.trail, "AK", testNow, testNow)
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

		got, keep, err := trailEventOf(ctEvent("e", "AK", testNow, "kms.amazonaws.com", "ScheduleKeyDeletion", "r", map[string]any{"keyId": "k", "pendingWindowInDays": 7}), "aws", testBucket)
		require.NoError(t, err)
		assert.True(t, keep)
		assert.Equal(t, trailEvent{EventID: "e", Time: testNow, AccessKeyID: "AK", RequestID: "r",
			Argv: []string{"kms", "schedule-key-deletion", "--key-id", "k", "--pending-window-in-days", "7"}}, got)
	})

	for _, name := range []string{"GenerateDataKey", "Decrypt"} {
		t.Run("証跡の Bucket の暗号化コンテキストの "+name+" は除く", func(t *testing.T) {
			t.Parallel()

			_, keep, err := trailEventOf(ctEvent("e", "AK", testNow, "kms.amazonaws.com", name, "r",
				map[string]any{"encryptionContext": map[string]any{"aws:s3:arn": "arn:aws:s3:::" + testBucket + "/sandbox/e-1/x.json"}}), "aws", testBucket)
			require.NoError(t, err)
			assert.False(t, keep)
		})
	}

	for name, arn := range map[string]string{
		"ほかの Bucket": "arn:aws:s3:::other/x",
		"名前が前方で一致するだけの Bucket": "arn:aws:s3:::" + testBucket + "-2/x",
		"ほかの partition":        "arn:aws-cn:s3:::" + testBucket + "/x",
	} {
		t.Run(name+"の暗号化コンテキストの KMS の event は除かない", func(t *testing.T) {
			t.Parallel()

			got, keep, err := trailEventOf(ctEvent("e", "AK", testNow, "kms.amazonaws.com", "Decrypt", "r",
				map[string]any{"encryptionContext": map[string]any{"aws:s3:arn": arn}}), "aws", testBucket)
			require.NoError(t, err)
			assert.True(t, keep)
			assert.Empty(t, got.Argv)
		})
	}

	good := ctEvent("e", "AK", testNow, "sns.amazonaws.com", "DeleteTopic", "r", map[string]any{"topicArn": "t"})
	for name, mutate := range map[string]func(*cttypes.Event){
		"EventID が無い":       func(e *cttypes.Event) { e.EventId = nil },
		"時刻が無い":             func(e *cttypes.Event) { e.EventTime = nil },
		"本体を読めない":           func(e *cttypes.Event) { e.CloudTrailEvent = aws.String("x") },
		"本体の eventID が食い違う": func(e *cttypes.Event) { e.EventId = aws.String("other") },
	} {
		t.Run(name+"なら errTrail", func(t *testing.T) {
			t.Parallel()

			e := good
			mutate(&e)
			_, _, err := trailEventOf(e, "aws", testBucket)
			require.ErrorIs(t, err, errTrail)
		})
	}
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
