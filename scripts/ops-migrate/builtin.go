package main

import (
	"strings"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// 組み込みの拒否（ADR-0606 決定11）。制御ファイルより前に当て、制御ファイルでは上書きできない。
// 一覧の変更は、ここと ADR-0606 の変更として行う。

// maxElement は、argv の1要素の長さの上限です。
const maxElement = 4096

// escapeOptions は、引数の外への道になる option と、AWS CLI のグローバルの option です。機構が生成する argv は
// どれも持たない（region・出力・ページングは機構が SDK の設定で持つ）。
var escapeOptions = map[string]bool{
	"--cli-input-json":        true,
	"--cli-input-yaml":        true,
	"--generate-cli-skeleton": true,
	"--endpoint-url":          true,
	"--profile":               true,
	"--debug":                 true,
	"--ca-bundle":             true,
	"--no-verify-ssl":         true,
	"--no-sign-request":       true,
	"--region":                true,
	"--output":                true,
	"--query":                 true,
	"--cli-binary-format":     true,
	"--no-paginate":           true,
	"--color":                 true,
	"--cli-read-timeout":      true,
	"--cli-connect-timeout":   true,
	"--no-cli-pager":          true,
	"--cli-auto-prompt":       true,
	"--no-cli-auto-prompt":    true,
	"--version":               true,
}

// escapeSchemes は、値を外から読ませる接頭辞です。大文字と小文字を区別せずに当てる。
var escapeSchemes = []string{"file://", "fileb://", "http://", "https://"}

// builtinOps は、AWS の中で任意の実行か権限の昇格になる操作の閉じた一覧です（サービス → 操作）。
// この一覧は完全にならない。既定の拒否と、操作を literal で名指す match と、role の権限で補う（ADR-0606 保証範囲）。
var builtinOps = map[string][]string{
	"ssm":            {"send-command", "start-session", "start-automation-execution", "create-association", "update-association"},
	"ecs":            {"execute-command", "run-task", "start-task"},
	"lambda":         {"invoke", "invoke-async", "create-function", "update-function-code", "update-function-configuration"},
	"cloudformation": {"create-stack", "update-stack", "create-change-set", "execute-change-set", "create-stack-set", "update-stack-set", "create-stack-instances"},
	"codebuild":      {"start-build", "start-build-batch"},
	"ec2":            {"run-instances", "modify-instance-attribute", "create-launch-template", "create-launch-template-version"},
	"states":         {"start-execution", "start-sync-execution"},
	"glue":           {"start-job-run", "create-job", "update-job"},
	"batch":          {"submit-job"},
	"iam": {
		"create-policy", "create-policy-version", "set-default-policy-version",
		"put-role-policy", "put-user-policy", "put-group-policy",
		"attach-role-policy", "attach-user-policy", "attach-group-policy", "add-user-to-group",
		"create-access-key", "update-access-key",
		"create-role", "update-assume-role-policy",
		"create-login-profile", "update-login-profile",
		"put-role-permissions-boundary", "delete-role-permissions-boundary",
		"put-user-permissions-boundary", "delete-user-permissions-boundary",
	},
	"sts":       {"assume-role", "assume-role-with-web-identity", "assume-role-with-saml"},
	"sso-admin": {"create-account-assignment"},
}

// builtinDeny は、argv が組み込みの拒否に当たれば、その理由を errBuiltin で返します。argv は aws を含まない
// （先頭がサービス、次が操作）。
func builtinDeny(argv []string) error {
	if len(argv) < 2 {
		return xerrors.Wrapf(errBuiltin, "%v", errNoArgvHead)
	}
	if err := builtinOperation(argv[0], argv[1]); err != nil {
		return err
	}

	seen := map[string]bool{}
	for _, e := range argv {
		if err := builtinElement(e); err != nil {
			return err
		}
		if strings.HasPrefix(e, "--") {
			if seen[e] {
				return xerrors.Wrapf(errBuiltin, "option %q が重複しています", e)
			}
			seen[e] = true
		}
	}

	return nil
}

// builtinOperation は、サービスと操作の組が組み込みの拒否の一覧に在るか、サービスの位置に aws が在れば errBuiltin を返します。
func builtinOperation(service, operation string) error {
	if service == "aws" {
		return xerrors.Wrap(errBuiltin, "argv に aws を含めません（機構が置く）")
	}
	for _, op := range builtinOps[service] {
		if op == operation {
			return xerrors.Wrapf(errBuiltin, "%q %q は任意の実行か権限の昇格になる操作です", service, operation)
		}
	}

	return nil
}

// builtinElement は、1要素が引数の外への道（グローバルの option・入力ファイル・URL・`=` の形）か、ASCII でない文字・
// 制御文字・NUL を含むか、長さの上限を超えれば errBuiltin を返します。
func builtinElement(e string) error {
	if len(e) > maxElement {
		return xerrors.Wrapf(errBuiltin, "要素が %d バイトを超えます", maxElement)
	}
	for i := range len(e) {
		if b := e[i]; b < 0x20 || b >= 0x7f {
			return xerrors.Wrapf(errBuiltin, "要素 %q が ASCII でない文字か制御文字を含みます", e)
		}
	}
	if strings.HasPrefix(e, "--") {
		name, _, hasValue := strings.Cut(e, "=")
		if escapeOptions[name] {
			return xerrors.Wrapf(errBuiltin, "option %q は引数の外への道です", name)
		}
		if hasValue {
			return xerrors.Wrapf(errBuiltin, "option %q は = の形です", e)
		}
	}
	lower := strings.ToLower(e)
	for _, s := range escapeSchemes {
		if strings.HasPrefix(lower, s) {
			return xerrors.Wrapf(errBuiltin, "値 %q は %s で外から読ませます", e, s)
		}
	}

	return nil
}
