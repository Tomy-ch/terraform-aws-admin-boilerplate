package main

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/kms"
	kmstypes "github.com/aws/aws-sdk-go-v2/service/kms/types"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	"github.com/aws/smithy-go/middleware"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_observe(t *testing.T) {
	t.Parallel()

	key := func(id string) operation { return operation{"kms", "describe-key", map[string]any{"key-id": id}} }
	topic := func(arn string) operation {
		return operation{"sns", "get-topic-attributes", map[string]any{"topic-arn": arn}}
	}

	for name, c := range map[string]struct {
		op   operation
		want string
	}{
		"鍵の ID と状態":        {key("k1"), "key-id=k1;key-state=Enabled"},
		"alias は付け先の鍵の ID": {key("alias/a"), "key-id=k2;key-state=Enabled"},
		"無い鍵は absent":      {key("k9"), observedAbsent},
		"在る topic":         {topic(testTopic), observedPresent},
		"無い topic":         {topic("t9"), observedAbsent},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			w := newWorld(t)
			got, _, err := observe(context.Background(), services{kms: w.kms, sns: w.sns}, c.op)
			require.NoError(t, err)
			assert.Equal(t, c.want, got.String())
		})
	}

	t.Run("鍵の ID の無い応答は errAWS", func(t *testing.T) {
		t.Parallel()

		_, _, err := observe(context.Background(), services{kms: noIDKMS{}}, key("k1"))
		require.ErrorIs(t, err, errAWS)
	})

	t.Run("5xx の NotFoundException は、無いとせずに errAWS", func(t *testing.T) {
		t.Parallel()

		_, _, err := observe(context.Background(), services{kms: errKMS{apiErr{code: "NotFoundException", status: 500}}}, key("k1"))
		require.ErrorIs(t, err, errAWS)
	})

	t.Run("not found でない AWS のエラーは errAWS", func(t *testing.T) {
		t.Parallel()

		_, _, err := observe(context.Background(), services{kms: errKMS{apiErr{code: "AccessDeniedException", status: 400}}}, key("k1"))
		require.ErrorIs(t, err, errAWS)
	})

	t.Run("SNS の not found でない AWS のエラーは errAWS", func(t *testing.T) {
		t.Parallel()

		_, _, err := observe(context.Background(), services{sns: errSNS{apiErr{code: "AuthorizationError", status: 403}}}, topic(testTopic))
		require.ErrorIs(t, err, errAWS)
	})

	t.Run("読み取りを送れない操作は errUnknownOp", func(t *testing.T) {
		t.Parallel()

		_, _, err := observe(context.Background(), services{}, operation{"kms", "list-aliases", nil})
		require.ErrorIs(t, err, errUnknownOp)
	})
}

func Test_observation_String(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		o    observation
		want string
	}{
		"無い":        {observation{}, observedAbsent},
		"在る（鍵でない）":  {observation{Present: true}, observedPresent},
		"鍵":         {observation{Present: true, KeyID: "k", KeyState: "Enabled"}, "key-id=k;key-state=Enabled"},
		"削除の予約の在る鍵": {observation{Present: true, KeyID: "k", KeyState: "PendingDeletion", DeletionDate: testNow}, "key-id=k;key-state=PendingDeletion;deletion-date=2026-12-15T00:00:00Z"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, c.want, c.o.String())
		})
	}
}

func Test_send(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		op   operation
		want string
		id   string
	}{
		"鍵の削除の予約":          {operation{"kms", "schedule-key-deletion", map[string]any{"key-id": "k1", "pending-window-in-days": float64(7)}}, "ScheduleKeyDeletion k1 7", "req-kms"},
		"待ちの日数を省いた鍵の削除の予約": {operation{"kms", "schedule-key-deletion", map[string]any{"key-id": "k1"}}, "ScheduleKeyDeletion k1 0", "req-kms"},
		"alias の削除":        {operation{"kms", "delete-alias", map[string]any{"alias-name": "alias/a"}}, "DeleteAlias alias/a", "req-alias"},
		"topic の削除":        {operation{"sns", "delete-topic", map[string]any{"topic-arn": testTopic}}, "DeleteTopic " + testTopic, "req-sns"},
	} {
		t.Run(name+"を1回送り、応答の要求 ID を返す", func(t *testing.T) {
			t.Parallel()

			w := newWorld(t)
			md, err := send(context.Background(), services{kms: w.kms, sns: w.sns}, c.op)
			require.NoError(t, err)
			assert.Equal(t, c.id, classify(nil, md).RequestID)
			assert.Equal(t, []string{c.want}, append(w.kms.sends, w.sns.sends...))
		})
	}

	t.Run("SDK のエラーをそのまま返す", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		w.sns.sendErr = apiErr{code: "AuthorizationError", status: 403}
		_, err := send(context.Background(), services{sns: w.sns}, operation{"sns", "delete-topic", map[string]any{"topic-arn": testTopic}})
		assert.Equal(t, "AuthorizationError", classify(err, middleware.Metadata{}).Code)
	})

	t.Run("int32 に収まらない待ちの日数は、送らずに errOpArgs", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		_, err := send(context.Background(), services{kms: w.kms}, operation{"kms", "schedule-key-deletion", map[string]any{"key-id": "k1", "pending-window-in-days": float64(1 << 40)}})
		require.ErrorIs(t, err, errOpArgs)
		assert.Empty(t, w.kms.sends)
	})

	t.Run("書き込みを送れない操作は errUnknownOp", func(t *testing.T) {
		t.Parallel()

		_, err := send(context.Background(), services{}, operation{"kms", "describe-key", nil})
		require.ErrorIs(t, err, errUnknownOp)
	})

	for name, op := range map[string]operation{
		"alias の削除": {"kms", "delete-alias", map[string]any{"alias-name": "a"}},
		"topic の削除": {"sns", "delete-topic", map[string]any{"topic-arn": "t"}},
	} {
		t.Run(name+"の SDK のエラーをそのまま返す", func(t *testing.T) {
			t.Parallel()

			w := newWorld(t)
			w.kms.sendErr, w.sns.sendErr = errNoResponse, errNoResponse
			_, err := send(context.Background(), services{kms: w.kms, sns: w.sns}, op)
			require.ErrorIs(t, err, errNoResponse)
		})
	}
}

func Test_argString(t *testing.T) {
	t.Parallel()

	t.Run("文字列の引数はその値、無いか文字列でなければ nil", func(t *testing.T) {
		t.Parallel()

		op := operation{Args: map[string]any{"a": "x", "n": 1}}
		assert.Equal(t, aws.String("x"), argString(op, "a"))
		assert.Nil(t, argString(op, "n"))
		assert.Nil(t, argString(op, "none"))
	})
}

func Test_argInt32(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		v    any
		want int32
	}{
		"int":                {7, 7},
		"整数の float64":        {float64(7), 7},
		"int32 の上限ちょうど":      {float64(math.MaxInt32), math.MaxInt32},
		"int32 の下限ちょうど（int）": {math.MinInt32, math.MinInt32},
	} {
		t.Run(name+"は通る", func(t *testing.T) {
			t.Parallel()

			got, err := argInt32(c.v)
			require.NoError(t, err)
			assert.Equal(t, c.want, got)
		})
	}

	for name, v := range map[string]any{
		"int32 の上限の1つ上": float64(math.MaxInt32) + 1,
		"int32 の下限の1つ下": math.MinInt32 - 1,
		"小数":            7.5,
		"文字列":           "7",
	} {
		t.Run(name+"は errOpArgs", func(t *testing.T) {
			t.Parallel()

			_, err := argInt32(v)
			require.ErrorIs(t, err, errOpArgs)
		})
	}
}

type errSNS struct{ err error }

func (e errSNS) GetTopicAttributes(context.Context, *sns.GetTopicAttributesInput, ...func(*sns.Options)) (*sns.GetTopicAttributesOutput, error) {
	return nil, e.err
}

func (e errSNS) DeleteTopic(context.Context, *sns.DeleteTopicInput, ...func(*sns.Options)) (*sns.DeleteTopicOutput, error) {
	return nil, e.err
}

type noIDKMS struct{ errKMS }

func (noIDKMS) DescribeKey(context.Context, *kms.DescribeKeyInput, ...func(*kms.Options)) (*kms.DescribeKeyOutput, error) {
	return &kms.DescribeKeyOutput{KeyMetadata: &kmstypes.KeyMetadata{}}, nil
}

func Test_parseObservation(t *testing.T) {
	t.Parallel()

	for _, o := range []observation{
		{}, {Present: true}, {Present: true, KeyID: "k", KeyState: "Enabled"},
		{Present: true, KeyID: "k", KeyState: "PendingDeletion", DeletionDate: testNow},
	} {
		t.Run(o.String()+" を読み戻す", func(t *testing.T) {
			t.Parallel()

			got, ok := parseObservation(o.String())
			require.True(t, ok)
			assert.Equal(t, o.String(), got.String())
			assert.Equal(t, o.Present, got.Present)
			assert.Equal(t, o.KeyState, got.KeyState)
		})
	}

	for _, s := range []string{"", "x", "key-id=k", "key-state=Enabled", "key-id=k;key-state=E;x=y", "key-id=k;key-state=E;deletion-date=x", "key-state=E;key-id=k"} {
		t.Run(s+" は読めない", func(t *testing.T) {
			t.Parallel()

			_, ok := parseObservation(s)
			assert.False(t, ok)
		})
	}
}

func Test_lineAchieved(t *testing.T) {
	t.Parallel()

	l := manifestLine{
		Op:            operation{"kms", "schedule-key-deletion", map[string]any{"key-id": "k1", "pending-window-in-days": float64(7)}},
		Preconditions: []precondition{{Expect: "key-id=k1;key-state=Enabled"}},
	}
	due := testNow.Add(7 * 24 * time.Hour)
	for name, c := range map[string]struct {
		l    manifestLine
		o    observation
		want bool
	}{
		"承認した鍵の、承認した日数の削除の予約":      {l, observation{Present: true, KeyID: "k1", KeyState: "PendingDeletion", DeletionDate: due}, true},
		"ほかの鍵の削除の予約":               {l, observation{Present: true, KeyID: "k2", KeyState: "PendingDeletion", DeletionDate: due}, false},
		"達成の条件を満たさない":              {l, observation{Present: true, KeyID: "k1", KeyState: "Enabled"}, false},
		"前提の期待を読めない":               {manifestLine{Op: l.Op, Preconditions: []precondition{{Expect: "x"}}}, observation{Present: true, KeyID: "k1", KeyState: "PendingDeletion", DeletionDate: due}, false},
		"前提が無い":                    {manifestLine{Op: l.Op}, observation{Present: true, KeyID: "k1", KeyState: "PendingDeletion", DeletionDate: due}, false},
		"一覧に無い操作":                  {manifestLine{Op: operation{"kms", "describe-key", nil}, Preconditions: l.Preconditions}, observation{}, false},
		"消えた対象は鍵を照らさない（alias の削除）": {manifestLine{Op: operation{"kms", "delete-alias", map[string]any{"alias-name": "alias/a"}}, Preconditions: []precondition{{Expect: "key-id=k2;key-state=Enabled"}}}, observation{}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, c.want, lineAchieved(c.l, c.o, testNow, testNow.Add(time.Hour)))
		})
	}
}

func Test_notFound(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		err  error
		code string
		want bool
	}{
		"4xx の名指した code": {apiErr{code: "NotFound", status: 404, reqID: "r"}, "NotFound", true},
		"4xx の別の code":   {apiErr{code: "AccessDenied", status: 403}, "NotFound", false},
		"5xx の名指した code": {apiErr{code: "NotFound", status: 500}, "NotFound", false},
		"応答の無い失敗":        {errNoResponse, "NotFound", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, c.want, notFound(classify(c.err, middleware.Metadata{}), c.code))
		})
	}
}

func Test_observeKey(t *testing.T) {
	t.Parallel()

	t.Run("鍵の ID・状態と要求 ID を返し、無い鍵は Present が偽", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		o, r, err := observeKey(context.Background(), w.kms, operation{"kms", "describe-key", map[string]any{paramKeyID: "k1"}})
		require.NoError(t, err)
		assert.Equal(t, "key-id=k1;key-state=Enabled", o.String())
		assert.Equal(t, "req-describe", r.RequestID)
		o, _, err = observeKey(context.Background(), w.kms, operation{"kms", "describe-key", map[string]any{paramKeyID: "k9"}})
		require.NoError(t, err)
		assert.False(t, o.Present)
	})

	t.Run("not found でないエラーは、応答の要求 ID と code を返して errAWS", func(t *testing.T) {
		t.Parallel()

		_, r, err := observeKey(context.Background(), errKMS{apiErr{code: "AccessDeniedException", status: 400, reqID: "rD"}}, operation{"kms", "describe-key", nil})
		require.ErrorIs(t, err, errAWS)
		assert.Equal(t, callResult{Answered: true, Status: 400, Code: "AccessDeniedException", RequestID: "rD"}, r)
	})
}

func Test_observeTopic(t *testing.T) {
	t.Parallel()

	t.Run("在る topic と無い topic", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		o, r, err := observeTopic(context.Background(), w.sns, operation{"sns", "get-topic-attributes", map[string]any{paramTopicARN: testTopic}})
		require.NoError(t, err)
		assert.True(t, o.Present)
		assert.Equal(t, "req-get", r.RequestID)
		o, _, err = observeTopic(context.Background(), w.sns, operation{"sns", "get-topic-attributes", map[string]any{paramTopicARN: "t9"}})
		require.NoError(t, err)
		assert.False(t, o.Present)
	})

	t.Run("not found でないエラーは、応答の要求 ID と code を返して errAWS", func(t *testing.T) {
		t.Parallel()

		_, r, err := observeTopic(context.Background(), errSNS{apiErr{code: "AuthorizationError", status: 403, reqID: "rA"}}, operation{"sns", "get-topic-attributes", nil})
		require.ErrorIs(t, err, errAWS)
		assert.Equal(t, callResult{Answered: true, Status: 403, Code: "AuthorizationError", RequestID: "rA"}, r)
	})
}
