package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// wantBuiltinOps は、組み込みの拒否の操作の一覧の期待値です（ADR-0606 決定11）。表そのものから導かず、ここに書き下す。
var wantBuiltinOps = []string{
	"ssm send-command", "ssm start-session", "ssm start-automation-execution", "ssm create-association", "ssm update-association",
	"ecs execute-command", "ecs run-task", "ecs start-task",
	"lambda invoke", "lambda invoke-async", "lambda create-function", "lambda update-function-code", "lambda update-function-configuration",
	"cloudformation create-stack", "cloudformation update-stack", "cloudformation create-change-set", "cloudformation execute-change-set",
	"cloudformation create-stack-set", "cloudformation update-stack-set", "cloudformation create-stack-instances",
	"codebuild start-build", "codebuild start-build-batch",
	"ec2 run-instances", "ec2 modify-instance-attribute", "ec2 create-launch-template", "ec2 create-launch-template-version",
	"states start-execution", "states start-sync-execution",
	"glue start-job-run", "glue create-job", "glue update-job",
	"batch submit-job",
	"iam create-policy", "iam create-policy-version", "iam set-default-policy-version",
	"iam put-role-policy", "iam put-user-policy", "iam put-group-policy",
	"iam attach-role-policy", "iam attach-user-policy", "iam attach-group-policy", "iam add-user-to-group",
	"iam create-access-key", "iam update-access-key",
	"iam create-role", "iam update-assume-role-policy",
	"iam create-login-profile", "iam update-login-profile",
	"iam put-role-permissions-boundary", "iam delete-role-permissions-boundary",
	"iam put-user-permissions-boundary", "iam delete-user-permissions-boundary",
	"sts assume-role", "sts assume-role-with-web-identity", "sts assume-role-with-saml",
	"sso-admin create-account-assignment",
}

// wantEscapeOptions は、引数の外への道の option の期待値です。escapeOptions から導かず、ここに書き下す。
var wantEscapeOptions = []string{
	"--cli-input-json", "--cli-input-yaml", "--generate-cli-skeleton", "--endpoint-url", "--profile", "--debug",
	"--ca-bundle", "--no-verify-ssl", "--no-sign-request", "--region", "--output", "--query", "--cli-binary-format",
	"--no-paginate", "--color", "--cli-read-timeout", "--cli-connect-timeout", "--no-cli-pager", "--cli-auto-prompt",
	"--no-cli-auto-prompt", "--version",
}

// wantBuiltinArgv は、組み込みの拒否に当たる argv の期待値の表です（操作・option・値の形）。名前は拒む理由。
func wantBuiltinArgv() map[string][]string {
	base := []string{"kms", "describe-key", "--key-id"}
	out := map[string][]string{
		"値の file://":     append(slices.Clone(base), "file://k"),
		"値の fileb://":    append(slices.Clone(base), "fileb://k"),
		"値の http://":     append(slices.Clone(base), "http://k"),
		"値の https://":    append(slices.Clone(base), "https://k"),
		"大文字の値の FILE://": append(slices.Clone(base), "FILE://k"),
		"= の形の option":   {"kms", "describe-key", "--key-id=k"},
		"NUL を含む値":       append(slices.Clone(base), "a\x00b"),
		"改行を含む値":         append(slices.Clone(base), "a\nb"),
		"ASCII でない値":     append(slices.Clone(base), "ｋ"),
		"上限を超える値":        append(slices.Clone(base), strings.Repeat("a", maxElement+1)),
		"option の重複":     {"kms", "describe-key", "--key-id", "a", "--key-id", "b"},
		"先頭の aws":        {"aws", "kms", "describe-key"},
	}
	for _, op := range wantBuiltinOps {
		out["操作 "+op] = append(strings.Fields(op), "--name", "x")
	}
	for _, o := range wantEscapeOptions {
		out["option "+o] = append(slices.Clone(base), "k", o, "v")
		out["option "+o+"=v"] = append(slices.Clone(base), "k", o+"=v")
	}

	return out
}

func Test_builtinDeny(t *testing.T) {
	t.Parallel()

	for _, op := range wantBuiltinOps {
		t.Run(op+" を、ほかが正しくても拒む", func(t *testing.T) {
			t.Parallel()

			argv := append(strings.Fields(op), "--name", "x")
			require.ErrorIs(t, builtinDeny(argv), errBuiltin)
		})
	}

	t.Run("一覧の件数が期待値と同じ（期待値に無い操作を足していない）", func(t *testing.T) {
		t.Parallel()

		n := 0
		for _, ops := range builtinOps {
			n += len(ops)
		}
		assert.Len(t, wantBuiltinOps, n)
	})

	t.Run("型付きの操作から生成する形の argv は通る", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, builtinDeny([]string{"kms", "schedule-key-deletion", "--key-id", "k", "--pending-window-in-days", "7"}))
	})

	for name, argv := range map[string][]string{
		"空":               {},
		"サービスだけ":          {"kms"},
		"先頭が aws":         {"aws", "kms", "describe-key"},
		"引数の外への道の option": {"kms", "describe-key", "--key-id", "k", "--endpoint-url", "http://127.0.0.1"},
		"値の file://":      {"kms", "describe-key", "--key-id", "file://k"},
		"option の重複":      {"kms", "describe-key", "--key-id", "a", "--key-id", "b"},
		"制御文字を含む値":        {"kms", "describe-key", "--key-id", "a\nb"},
	} {
		t.Run(name+"は拒む", func(t *testing.T) {
			t.Parallel()

			require.ErrorIs(t, builtinDeny(argv), errBuiltin)
		})
	}
}

func Test_builtinOperation(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		service, op string
		deny        bool
	}{
		"一覧の操作は拒む":          {"ssm", "send-command", true},
		"サービスの位置の aws は拒む":  {"aws", "ssm", true},
		"一覧に無い同じサービスの操作は通る": {"ssm", "get-parameter", false},
		"一覧に無いサービスは通る":      {"kms", "describe-key", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			err := builtinOperation(c.service, c.op)
			if c.deny {
				require.ErrorIs(t, err, errBuiltin)

				return
			}
			require.NoError(t, err)
		})
	}
}

func Test_builtinElement(t *testing.T) {
	t.Parallel()

	options := wantEscapeOptions
	for _, o := range options {
		t.Run(o+" は、そのままでも = の形でも拒む", func(t *testing.T) {
			t.Parallel()

			require.ErrorIs(t, builtinElement(o), errBuiltin)
			require.ErrorIs(t, builtinElement(o+"=x"), errBuiltin)
		})
	}

	t.Run("option の一覧の件数が期待値と同じ", func(t *testing.T) {
		t.Parallel()

		assert.Len(t, escapeOptions, len(options))
	})

	for name, e := range map[string]string{
		"file://":      "file://a.json",
		"fileb://":     "fileb://a.bin",
		"http://":      "http://example.com",
		"https://":     "https://example.com",
		"大文字の接頭辞":      "FILE://a.json",
		"= の形の option": "--key-id=k",
		"NUL":          "a\x00b",
		"タブ":           "a\tb",
		"DEL":          "a\x7fb",
		"ASCII でない文字":  "ｋey",
		"上限を1バイト超える要素": strings.Repeat("a", maxElement+1),
	} {
		t.Run(name+"は拒む", func(t *testing.T) {
			t.Parallel()

			require.ErrorIs(t, builtinElement(e), errBuiltin)
		})
	}

	for name, e := range map[string]string{
		"宣言の option": "--key-id",
		"ARN の値":     "arn:aws:sns:ap-northeast-1:123456789012:topic",
		"s3:// の値":   "s3://bucket/key",
		"上限ちょうどの要素":  strings.Repeat("a", maxElement),
		"空の値":        "",
	} {
		t.Run(name+"は通る", func(t *testing.T) {
			t.Parallel()

			require.NoError(t, builtinElement(e))
		})
	}
}
