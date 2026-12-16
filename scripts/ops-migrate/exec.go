package main

import (
	"context"
	"math"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/kms"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	"github.com/aws/smithy-go/middleware"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// 読み取りの観測の語彙。前提の期待（precondition.Expect）は observation.String の字面で比べる。
const (
	observedPresent = "present"
	observedAbsent  = "absent"
)

// deletionTolerance は、鍵の削除の予約の事後の読み取りで、削除の日時を、承認した待ちの日数と送った時刻の窓から
// 求めた範囲と比べるときの許容の幅です（AWS と機構の時計のずれと、日時の丸めを吸う）。
const deletionTolerance = 5 * time.Minute

// defaultPendingWindowDays は、KMS が待ちの日数を省いた ScheduleKeyDeletion に使う日数です。
const defaultPendingWindowDays = 30

type observation struct {
	Present      bool
	KeyID        string
	KeyState     string
	DeletionDate time.Time
}

// 鍵 ID を含め、別の鍵への付け替えを前提の違いとして検出する。
func (o observation) String() string {
	switch {
	case !o.Present:
		return observedAbsent
	case o.KeyID == "":
		return observedPresent
	case o.DeletionDate.IsZero():
		return "key-id=" + o.KeyID + ";key-state=" + o.KeyState
	}

	return "key-id=" + o.KeyID + ";key-state=" + o.KeyState + ";deletion-date=" + o.DeletionDate.UTC().Format(time.RFC3339)
}

func parseObservation(s string) (observation, bool) {
	var o observation
	switch s {
	case observedAbsent:
		return o, true
	case observedPresent:
		return observation{Present: true}, true
	}
	o.Present = true
	for part := range strings.SplitSeq(s, ";") {
		name, value, _ := strings.Cut(part, "=")
		switch name {
		case "key-id":
			o.KeyID = value
		case "key-state":
			o.KeyState = value
		case "deletion-date":
			t, err := time.Parse(time.RFC3339, value)
			if err != nil {
				return observation{}, false
			}
			o.DeletionDate = t
		default:
			return observation{}, false
		}
	}
	if o.KeyID == "" || o.KeyState == "" || o.String() != s {
		return observation{}, false
	}

	return o, true
}

// writeGuard は、書き込みの操作ごとの、前提と事後の読み取りです（ADR-0606 決定5・14 の planner）。read は対象を読む
// 読み取りの操作、ready は plan の時点の観測が書き込める状態か、done は、送った時刻が sentFrom から sentTo の間に
// あるとき、観測が承認した効果を達成したと一意に決められるかです。
type writeGuard struct {
	read  func(args map[string]any) operation
	ready func(o observation) bool
	done  func(o observation, op operation, sentFrom, sentTo time.Time) bool
}

var guards = map[[2]string]writeGuard{
	{"kms", "schedule-key-deletion"}: {
		read: func(a map[string]any) operation {
			return operation{"kms", "describe-key", map[string]any{paramKeyID: a[paramKeyID]}}
		},
		ready: func(o observation) bool { return o.Present && (o.KeyState == "Enabled" || o.KeyState == "Disabled") },
		done: func(o observation, op operation, sentFrom, sentTo time.Time) bool {
			days := int32(defaultPendingWindowDays)
			if v, ok := op.Args["pending-window-in-days"]; ok {
				n, err := argInt32(v)
				if err != nil {
					return false
				}
				days = n
			}
			window := time.Duration(days) * 24 * time.Hour
			earliest, latest := sentFrom.Add(window-deletionTolerance), sentTo.Add(window+deletionTolerance)

			return o.Present && o.KeyState == "PendingDeletion" && !o.DeletionDate.IsZero() &&
				!o.DeletionDate.Before(earliest) && !o.DeletionDate.After(latest)
		},
	},
	{"kms", "delete-alias"}: {
		read: func(a map[string]any) operation {
			return operation{"kms", "describe-key", map[string]any{paramKeyID: a["alias-name"]}}
		},
		ready: func(o observation) bool { return o.Present && o.KeyID != "" },
		done:  func(o observation, _ operation, _, _ time.Time) bool { return !o.Present },
	},
	{"sns", "delete-topic"}: {
		read: func(a map[string]any) operation {
			return operation{"sns", "get-topic-attributes", map[string]any{paramTopicARN: a[paramTopicARN]}}
		},
		ready: func(o observation) bool { return o.Present },
		done:  func(o observation, _ operation, _, _ time.Time) bool { return !o.Present },
	},
}

// lineAchieved は、観測 o が行 l の承認した効果の達成かを返します。操作の達成の条件（writeGuard.done）を、送った時刻の
// 窓 from から to で満たし、在る鍵を観測したなら、その鍵が plan の前提で観測した鍵と同じでなければならない（別の鍵の
// 削除の予約を達成とみなさない）。
func lineAchieved(l manifestLine, o observation, from, to time.Time) bool {
	g, ok := guards[[2]string{l.Op.Service, l.Op.Operation}]
	if !ok || len(l.Preconditions) != 1 || !g.done(o, l.Op, from, to) {
		return false
	}
	if o.KeyID == "" {
		return true
	}
	expect, ok := parseObservation(l.Preconditions[0].Expect)

	return ok && expect.KeyID == o.KeyID
}

// observe は、読み取りの操作を1回送り、観測と、応答の分類（classify。要求 ID を含む）を返します。対象が無いことを AWS が
// 4xx の code で返せば Present が偽で、ほかの失敗は errAWS です。失敗でも、応答が在れば分類はその要求 ID と code を持つ。
func observe(ctx context.Context, svc services, op operation) (observation, callResult, error) {
	switch [2]string{op.Service, op.Operation} {
	case [2]string{"kms", "describe-key"}:
		return observeKey(ctx, svc.kms, op)
	case [2]string{"sns", "get-topic-attributes"}:
		return observeTopic(ctx, svc.sns, op)
	}

	return observation{}, callResult{}, xerrors.Wrap(errUnknownOp, "読み取りを送れない操作です")
}

// notFound は、応答の分類 r が、対象が無いことを AWS が 4xx の code で返したものかを返します。
func notFound(r callResult, code string) bool {
	return r.Answered && r.Code == code
}

// observeKey は、KMS の鍵を DescribeKey で読みます。
func observeKey(ctx context.Context, api kmsAPI, op operation) (observation, callResult, error) {
	out, err := api.DescribeKey(ctx, &kms.DescribeKeyInput{KeyId: argString(op, paramKeyID)})
	if err != nil {
		r := classify(err, middleware.Metadata{})
		if notFound(r, "NotFoundException") {
			return observation{}, r, nil
		}

		return observation{}, r, awsError(errAWS, "KMS", "DescribeKey", err)
	}
	r := classify(nil, out.ResultMetadata)
	if out.KeyMetadata == nil || aws.ToString(out.KeyMetadata.KeyId) == "" {
		return observation{}, r, xerrors.Wrap(errAWS, "DescribeKey の応答に鍵の ID がありません")
	}
	o := observation{Present: true, KeyID: aws.ToString(out.KeyMetadata.KeyId), KeyState: string(out.KeyMetadata.KeyState)}
	if out.KeyMetadata.DeletionDate != nil {
		o.DeletionDate = *out.KeyMetadata.DeletionDate
	}

	return o, r, nil
}

// observeTopic は、SNS の topic を GetTopicAttributes で読みます。
func observeTopic(ctx context.Context, api snsAPI, op operation) (observation, callResult, error) {
	out, err := api.GetTopicAttributes(ctx, &sns.GetTopicAttributesInput{TopicArn: argString(op, paramTopicARN)})
	if err != nil {
		r := classify(err, middleware.Metadata{})
		if notFound(r, "NotFound") {
			return observation{}, r, nil
		}

		return observation{}, r, awsError(errAWS, "SNS", "GetTopicAttributes", err)
	}

	return observation{Present: true}, classify(nil, out.ResultMetadata), nil
}

// send は、書き込みの操作を1回送ります（再試行しない）。err は SDK のエラーをそのまま返し、呼び手が classify で分ける。
// 送れない操作は送る前に errUnknownOp です。
func send(ctx context.Context, svc services, op operation) (middleware.Metadata, error) {
	switch [2]string{op.Service, op.Operation} {
	case [2]string{"kms", "schedule-key-deletion"}:
		in := &kms.ScheduleKeyDeletionInput{KeyId: argString(op, paramKeyID)}
		if v, ok := op.Args["pending-window-in-days"]; ok {
			n, err := argInt32(v)
			if err != nil {
				return middleware.Metadata{}, err
			}
			in.PendingWindowInDays = aws.Int32(n)
		}
		out, err := svc.kms.ScheduleKeyDeletion(ctx, in)
		if err != nil {
			return middleware.Metadata{}, err
		}

		return out.ResultMetadata, nil
	case [2]string{"kms", "delete-alias"}:
		out, err := svc.kms.DeleteAlias(ctx, &kms.DeleteAliasInput{AliasName: argString(op, "alias-name")})
		if err != nil {
			return middleware.Metadata{}, err
		}

		return out.ResultMetadata, nil
	case [2]string{"sns", "delete-topic"}:
		out, err := svc.sns.DeleteTopic(ctx, &sns.DeleteTopicInput{TopicArn: argString(op, paramTopicARN)})
		if err != nil {
			return middleware.Metadata{}, err
		}

		return out.ResultMetadata, nil
	}

	return middleware.Metadata{}, xerrors.Wrap(errUnknownOp, "書き込みを送れない操作です")
}

// argString は、文字列の引数を返します。無いか文字列でなければ nil で、SDK が必須の欠けとして送る前に拒む。
func argString(op operation, name string) *string {
	if s, ok := op.Args[name].(string); ok {
		return aws.String(s)
	}

	return nil
}

// argInt32 は、整数の引数（manifest の JSON から読めば float64）を int32 にします。
func argInt32(v any) (int32, error) {
	switch n := v.(type) {
	case int:
		if n >= math.MinInt32 && n <= math.MaxInt32 {
			return int32(n), nil
		}
	case float64:
		if n == math.Trunc(n) && n >= math.MinInt32 && n <= math.MaxInt32 {
			return int32(n), nil
		}
	}

	return 0, xerrors.Wrapf(errOpArgs, "値 %v（%T）は int32 の整数ではありません", v, v)
}
