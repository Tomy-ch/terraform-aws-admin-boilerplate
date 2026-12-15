package main

import (
	"context"
	"math"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/kms"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	"github.com/aws/smithy-go/middleware"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// 読み取りの観測の語彙。前提の期待（precondition.Expect）と事後の状態は、この字面で比べる。
const (
	observedPresent = "present"
	observedAbsent  = "absent"
	keyStatePrefix  = "key-state="
)

// writeGuard は、書き込みの操作ごとの、前提と事後の読み取りです（ADR-0606 決定5・14 の planner）。read は対象を読む
// 読み取りの操作、ready は plan の時点の観測が書き込める状態か、done は書き込みを達成した後の観測です。
type writeGuard struct {
	read  func(args map[string]any) operation
	ready func(observed string) bool
	done  string
}

var guards = map[[2]string]writeGuard{
	{"kms", "schedule-key-deletion"}: {
		read: func(a map[string]any) operation {
			return operation{"kms", "describe-key", map[string]any{"key-id": a["key-id"]}}
		},
		ready: func(o string) bool { return o == keyStatePrefix+"Enabled" || o == keyStatePrefix+"Disabled" },
		done:  keyStatePrefix + "PendingDeletion",
	},
	{"kms", "delete-alias"}: {
		read: func(a map[string]any) operation {
			return operation{"kms", "describe-key", map[string]any{"key-id": a["alias-name"]}}
		},
		ready: func(o string) bool { return o != observedAbsent },
		done:  observedAbsent,
	},
	{"sns", "delete-topic"}: {
		read: func(a map[string]any) operation {
			return operation{"sns", "get-topic-attributes", map[string]any{"topic-arn": a["topic-arn"]}}
		},
		ready: func(o string) bool { return o == observedPresent },
		done:  observedAbsent,
	},
}

// observe は、読み取りの操作を1回送り、観測を返します。対象が無いことを AWS が返せば observedAbsent で、ほかの失敗は
// errAWS です。
func observe(ctx context.Context, svc services, op operation) (string, error) {
	switch [2]string{op.Service, op.Operation} {
	case [2]string{"kms", "describe-key"}:
		out, err := svc.kms.DescribeKey(ctx, &kms.DescribeKeyInput{KeyId: argString(op, "key-id")})
		switch {
		case err == nil && out.KeyMetadata != nil:
			return keyStatePrefix + string(out.KeyMetadata.KeyState), nil
		case err == nil:
			return "", xerrors.Wrap(errAWS, "DescribeKey の応答に鍵がありません")
		case classify(err, middleware.Metadata{}).Code == "NotFoundException":
			return observedAbsent, nil
		}

		return "", awsError(errAWS, "KMS", "DescribeKey", err)
	case [2]string{"sns", "get-topic-attributes"}:
		_, err := svc.sns.GetTopicAttributes(ctx, &sns.GetTopicAttributesInput{TopicArn: argString(op, "topic-arn")})
		switch {
		case err == nil:
			return observedPresent, nil
		case classify(err, middleware.Metadata{}).Code == "NotFound":
			return observedAbsent, nil
		}

		return "", awsError(errAWS, "SNS", "GetTopicAttributes", err)
	}

	return "", xerrors.Wrapf(errUnknownOp, "読み取りを送れない操作です: %s %s", op.Service, op.Operation)
}

// send は、書き込みの操作を1回送ります（再試行しない）。err は SDK のエラーをそのまま返し、呼び手が classify で分ける。
// 送れない操作は送る前に errUnknownOp です。
func send(ctx context.Context, svc services, op operation) (middleware.Metadata, error) {
	switch [2]string{op.Service, op.Operation} {
	case [2]string{"kms", "schedule-key-deletion"}:
		in := &kms.ScheduleKeyDeletionInput{KeyId: argString(op, "key-id")}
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
		out, err := svc.sns.DeleteTopic(ctx, &sns.DeleteTopicInput{TopicArn: argString(op, "topic-arn")})
		if err != nil {
			return middleware.Metadata{}, err
		}

		return out.ResultMetadata, nil
	}

	return middleware.Metadata{}, xerrors.Wrapf(errUnknownOp, "書き込みを送れない操作です: %s %s", op.Service, op.Operation)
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
