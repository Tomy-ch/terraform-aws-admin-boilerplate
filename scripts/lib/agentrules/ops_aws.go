package agentrules

import (
	"slices"
	"strings"
)

// 表が繰り返し名指すサービスと操作の名前。
const (
	opGetAuthorizationToken = "get-authorization-token"
	svcCognitoIdentity      = "cognito-identity"
)

// awsWriteVerbs は、どのサービスでも、操作の名前がこの接頭辞で始まれば書き込みとする動詞。接頭辞は、調べた 31 サービスの
// Service Authorization Reference で、その接頭辞の操作がすべて Write・Permissions management・Tagging のものである。
// ハイフンの無いもの（enable・invoke など）は、操作の名前がその語そのものであるサービスがあるため。
var awsWriteVerbs = []string{
	"create-", "put-", "delete-", "update-", "attach-", "detach-", "tag-", "untag-",
	"modify-", "run-", "enable", "disable", "register-", "deregister-", "associate-", "disassociate-",
	"add-", "remove-", "set-", "reset-", "restore-", "terminate-", "reboot-", "import-",
	"copy-", "replace-", "revoke-", "authorize-", "cancel-", "accept-", "reject-", "invoke",
	"publish", "send-", "upload-", "change-", "assume-", "close-", "leave-", "move-",
	"purchase-", "execute-", "rotate-", "schedule-", "purge-", "merge-", "post-", "allocate-",
	"release-", "activate-", "deactivate-", "invite-", "decline-", "request-", "provision-", "deprovision-",
	"failover-", "switchover-", "promote-", "abort-", "complete-", "confirm-", "resume-", "pause-",
	"apply-", "lock-", "unlock-", "assign-", "unassign-", "rollback-", "signal-", "subscribe",
	"unsubscribe",
}

// awsDenyOp は、サービスを名指す操作。op はその接頭辞で始まる操作に当たり、word が true なら操作の名前と
// 等しいときだけ当たる（`s3api get-object` が `get-object-acl` を巻き込まないため）。
type awsDenyOp struct {
	svc  string
	op   string
	word bool
}

// awsWriteOps は、接頭辞が読み取りと書き込みに混ざるサービスの書き込みの操作と、CLI の中で完結する認証と書き込みの
// コマンド。s3 cp・sync は向きで決まるので、ここに置かず s3Upload が見る。
var awsWriteOps = []awsDenyOp{
	{svc: "codecommit", op: "batch-associate-approval-rule-template-with-repositories"},
	{svc: "codecommit", op: "batch-disassociate-approval-rule-template-from-repositories"},
	{svc: "ec2", op: "batch-modify-ipam-routing-policy-registrations"},
	{svc: "ecr", op: "batch-delete-image"},
	{svc: "inspector2", op: "batch-associate-code-security-scan-configuration"},
	{svc: "inspector2", op: "batch-disassociate-code-security-scan-configuration"},
	{svc: "inspector2", op: "batch-update-member-ec2-deep-inspection-status"},
	{svc: "securityhub", op: "batch-delete-automation-rules"},
	{svc: "securityhub", op: "batch-disable-standards"},
	{svc: "securityhub", op: "batch-enable-standards"},
	{svc: "securityhub", op: "batch-import-findings"},
	{svc: "securityhub", op: "batch-update-automation-rules"},
	{svc: "securityhub", op: "batch-update-findings"},
	{svc: "securityhub", op: "batch-update-findings-v2"},
	{svc: "securityhub", op: "batch-update-standards-control-associations"},
	{svc: "ec2", op: "export-image"},
	{svc: "ec2", op: "export-transit-gateway-routes"},
	{svc: "cloudtrail", op: "generate-query"},
	{svc: "securityhub", op: "generate-recommended-policy-v2"},
	{svc: "account", op: "start-primary-email-update"},
	{svc: "backup", op: "start-backup-job"},
	{svc: "backup", op: "start-copy-job"},
	{svc: "backup", op: "start-report-job"},
	{svc: "backup", op: "start-restore-job"},
	{svc: "backup", op: "start-scan-job"},
	{svc: "ce", op: "start-commitment-purchase-analysis"},
	{svc: "ce", op: "start-cost-allocation-tag-backfill"},
	{svc: "ce", op: "start-savings-plans-purchase-recommendation-generation"},
	{svc: "cloudformation", op: "start-resource-scan"},
	{svc: "cloudtrail", op: "start-dashboard-refresh"},
	{svc: "cloudtrail", op: "start-event-data-store-ingestion"},
	{svc: "cloudtrail", op: "start-import"},
	{svc: "cloudtrail", op: "start-logging"},
	{svc: "cloudtrail", op: "start-query"},
	{svc: "cloudwatch", op: "start-metric-streams"},
	{svc: "cloudwatch", op: "start-otel-enrichment"},
	{svc: "configservice", op: "start-config-rules-evaluation"},
	{svc: "configservice", op: "start-configuration-recorder"},
	{svc: "configservice", op: "start-remediation-execution"},
	{svc: "configservice", op: "start-resource-evaluation"},
	{svc: "ec2", op: "start-instances"},
	{svc: "ec2", op: "start-network-insights-access-scope-analysis"},
	{svc: "ec2", op: "start-network-insights-analysis"},
	{svc: "ec2", op: "start-vpc-endpoint-service-private-dns-verification"},
	{svc: "ecr", op: "start-image-scan"},
	{svc: "ecr", op: "start-lifecycle-policy-preview"},
	{svc: "ecr", op: "start-replication-backfill"},
	{svc: "eks", op: "start-insights-refresh"},
	{svc: "events", op: "start-replay"},
	{svc: "guardduty", op: "start-malware-scan"},
	{svc: "guardduty", op: "start-monitoring-members"},
	{svc: "inspector2", op: "start-cis-session"},
	{svc: "inspector2", op: "start-code-security-scan"},
	{svc: "inspector2", op: "start-on-demand-scan"},
	{svc: "rds", op: "start-activity-stream"},
	{svc: "rds", op: "start-db-instance"},
	{svc: "rds", op: "start-db-instance-automated-backups-replication"},
	{svc: "rds", op: "start-export-task"},
	{svc: "securityhub", op: "start-configuration-policy-association"},
	{svc: "securityhub", op: "start-configuration-policy-disassociation"},
	{svc: "securityhub", op: "start-export-job-v2"},
	{svc: "securityhub", op: "start-provider-deployment"},
	{svc: "sqs", op: "start-message-move-task"},
	{svc: "ssm", op: "start-access-request"},
	{svc: "ssm", op: "start-associations-once"},
	{svc: "ssm", op: "start-automation-execution"},
	{svc: "ssm", op: "start-change-request-execution"},
	{svc: "ssm", op: "start-session"},
	{svc: "backup", op: "stop-backup-job"},
	{svc: "cloudformation", op: "stop-stack-set-operation"},
	{svc: "cloudtrail", op: "stop-event-data-store-ingestion"},
	{svc: "cloudtrail", op: "stop-import"},
	{svc: "cloudtrail", op: "stop-logging"},
	{svc: "cloudwatch", op: "stop-metric-streams"},
	{svc: "cloudwatch", op: "stop-otel-enrichment"},
	{svc: "configservice", op: "stop-configuration-recorder"},
	{svc: "ec2", op: "stop-instances"},
	{svc: "ecr", op: "stop-replication-backfill"},
	{svc: "guardduty", op: "stop-monitoring-members"},
	{svc: "inspector2", op: "stop-cis-session"},
	{svc: "lambda", op: "stop-durable-execution"},
	{svc: "lambda", op: "stop-durable-executions-by-function"},
	{svc: "rds", op: "stop-activity-stream"},
	{svc: "rds", op: "stop-db-instance"},
	{svc: "rds", op: "stop-db-instance-automated-backups-replication"},
	{svc: "secretsmanager", op: "stop-replication-to-replica"},
	{svc: "ssm", op: "stop-automation-execution"},
	{svc: "cloudformation", op: "test-type"},
	{svc: "codecommit", op: "test-repository-triggers"},
	{svc: "secretsmanager", op: "validate-resource-policy"},
	{svc: "s3", op: "mv"},
	{svc: "s3", op: "rm"},
	{svc: "s3", op: "mb"},
	{svc: "s3", op: "rb"},
	{svc: "s3", op: "website"},
	{svc: "configure", op: "set"},
	{svc: "configure", op: "import"},
	{svc: "configure", op: "sso"},
	{svc: "configure", op: "mfa-login"},
	{svc: "configure", op: "add-model"},
	{svc: "configure", op: "agent-toolkit"},
	{svc: "sso", op: "login"},
	{svc: "sso", op: "logout"},
	{svc: "cloudformation", op: "deploy"},
	{svc: "cloudformation", op: "package"},
	// 暗号文・検証の結果だけを返す（平文の鍵を返さない）ので、秘密の側に置かない。
	{svc: "kms", op: "verify"},
	{svc: "kms", op: "generate-data-key-without-plaintext", word: true},
	{svc: "kms", op: "generate-data-key-pair-without-plaintext", word: true},
}

// awsSecretOps は、秘密・資格情報・復号の結果・平文の鍵を返す操作と、それを表示する CLI のコマンド。許した時点で値が出力に
// 載るので、確かめてから走らせる（ask）では足りない。
var awsSecretOps = []awsDenyOp{
	{svc: "secretsmanager", op: "get-secret-value"},
	{svc: "secretsmanager", op: "batch-get-secret-value"},
	{svc: "ssm", op: "get-parameter"},
	{svc: "sts", op: "get-session-token"},
	{svc: "sts", op: "get-federation-token"},
	{svc: "sts", op: "get-web-identity-token"},
	{svc: "sts", op: "get-delegated-access-token"},
	{svc: "sts", op: "get-scoped-credentials"},
	{svc: "sts", op: "get-certificate"},
	{svc: "sts", op: "decode-authorization-message"},
	{svc: "sts", op: "issue-workload-identity-context"},
	{svc: "kms", op: "decrypt"},
	{svc: "kms", op: "re-encrypt"},
	{svc: "kms", op: "derive-shared-secret"},
	{svc: "kms", op: "decapsulate"},
	{svc: "kms", op: "encapsulate"},
	{svc: "kms", op: "encrypt"},
	{svc: "kms", op: "sign"},
	{svc: "kms", op: "generate-data-key", word: true},
	{svc: "kms", op: "generate-data-key-pair", word: true},
	{svc: "kms", op: "generate-mac"},
	{svc: "kms", op: "generate-random"},
	{svc: "ecr", op: opGetAuthorizationToken},
	{svc: "ec2", op: "get-password-data"},
	{svc: "s3api", op: "get-object", word: true},
	{svc: "sso", op: "get-role-credentials"},
	{svc: "ecr", op: "get-login"},
	{svc: "eks", op: "get-token"},
	{svc: "codecommit", op: "credential-helper"},
	{svc: "configure", op: "get"},
	{svc: "configure", op: "export-credentials"},
	// 書き込みの動詞にも当たるが、応答が資格情報・そのまま使える token か署名付き URL なので秘密の側に置く。根拠は
	// AWS CLI の command reference の Output（rds・s3 presign は Description と例）。
	{svc: "rds", op: "generate-db-auth-token", word: true},             // IAM 認証で DB へ接続する署名付きの token
	{svc: "s3", op: "presign", word: true},                             // 受け取った誰もが GET できる署名付き URL
	{svc: "s3api", op: "create-session", word: true},                   // Credentials（SecretAccessKey・SessionToken）
	{svc: "sts", op: "assume-role", word: true},                        // Credentials（scripts/aws/setup/stackinstanceprobe.go の assume も取り出す）
	{svc: "sts", op: "assume-role-with-saml", word: true},              // Credentials
	{svc: "sts", op: "assume-role-with-web-identity", word: true},      // Credentials
	{svc: "sts", op: "assume-root", word: true},                        // Credentials（メンバーアカウントの root の権限の一時的な資格情報）
	{svc: "iam", op: "create-access-key", word: true},                  // AccessKey.SecretAccessKey
	{svc: "iam", op: "create-service-specific-credential", word: true}, // ServicePassword・ServiceCredentialSecret
	{svc: "codeartifact", op: opGetAuthorizationToken, word: true},     // authorizationToken
	{svc: "ecr-public", op: opGetAuthorizationToken, word: true},       // authorizationData.authorizationToken（user:password）
	// DB・cluster・インスタンスへ入る token・パスワード・鍵・資格情報（所有者の決定、2026-12-24）。根拠は AWS CLI の
	// command reference の Output（dsql は Description と例）。
	{svc: "redshift", op: "get-cluster-credentials", word: true},                          // DbPassword
	{svc: "redshift", op: "get-cluster-credentials-with-iam", word: true},                 // DbPassword
	{svc: "redshift-serverless", op: "get-credentials", word: true},                       // dbPassword
	{svc: "dsql", op: "generate-db-connect-auth-token", word: true},                       // DB へ接続する署名付きの token
	{svc: "dsql", op: "generate-db-connect-admin-auth-token", word: true},                 // admin で DB へ接続する token
	{svc: "lightsail", op: "get-relational-database-master-user-password", word: true},    // masterUserPassword
	{svc: "lightsail", op: "get-instance-access-details", word: true},                     // accessDetails.privateKey・password
	{svc: "lightsail", op: "download-default-key-pair", word: true},                       // privateKeyBase64
	{svc: "lightsail", op: "create-key-pair", word: true},                                 // privateKeyBase64
	{svc: "ec2", op: "create-key-pair", word: true},                                       // KeyMaterial（暗号化されない秘密鍵）
	{svc: svcCognitoIdentity, op: "get-credentials-for-identity", word: true},             // Credentials（SecretKey・SessionToken）
	{svc: svcCognitoIdentity, op: "get-open-id-token", word: true},                        // Token（OpenID token）
	{svc: svcCognitoIdentity, op: "get-open-id-token-for-developer-identity", word: true}, // Token（OpenID token）
	{svc: "sso-oidc", op: "create-token", word: true},                                     // accessToken・refreshToken
	{svc: "emr", op: "get-cluster-session-credentials", word: true},                       // Credentials.UsernamePassword
	{svc: "emr-containers", op: "get-managed-endpoint-session-credentials", word: true},   // credentials.token
	{svc: "gamelift", op: "get-instance-access", word: true},                              // InstanceAccess.Credentials.Secret
	{svc: "gamelift", op: "get-compute-access", word: true},                               // Credentials（SecretAccessKey・SessionToken）
	{svc: "gamelift", op: "get-compute-auth-token", word: true},                           // AuthToken
	{svc: "datazone", op: "get-environment-credentials", word: true},                      // secretAccessKey・sessionToken
	// 上の操作と対になる入口（Codex のレビュー、2026-12-24）。根拠は AWS CLI の command reference。
	{svc: "ecr-public", op: "get-login-password", word: true},         // Description: GetAuthorizationToken の認証 token を表示する
	{svc: "iam", op: "reset-service-specific-credential", word: true}, // ServiceSpecificCredential.ServicePassword（新しいパスワード）
	{svc: "sso-oidc", op: "create-token-with-iam", word: true},        // accessToken・refreshToken・idToken
}

// awsWriteServices は、操作を問わず書き込みとする CLI の下位コマンド（資格情報を取る・捨てる）。
var awsWriteServices = []string{"login", "logout"}

// awsWriteBare は、引数が無いときだけ書き込みとする CLI の下位コマンド（対話で資格情報を書く `aws configure`）。
var awsWriteBare = []string{"configure"}

// awsSecretStatic は、awsSecretOps の Claude の静的な規則の中身を返します。
//
// 名指しの操作ごとに、global option の無い `aws <サービス> <操作>` と、在る `aws * <サービス> <操作>` の形を並べる ——
// 途中の `*` の前後の空白は両方要り、`*` は空に当たらない。接頭辞で当てる操作は末尾を `*` の1形、名前と等しいときだけ
// 当てる操作（word）は、引数の無い形と「空白 + `*`」の形の2つにする（`generate-data-key` が `-without-plaintext` を
// 巻き込まないため）。`*` は引数の値の「空白 + 接頭辞」にも当たり、止めすぎる（安全側）。書き込み（awsWriteVerbs・
// awsWriteOps）は aws.any の `aws *` の ask が覆うので、静的な規則に出さない。
func awsSecretStatic() []string {
	out := make([]string, 0, 4*len(awsSecretOps))
	for _, o := range awsSecretOps {
		for _, lead := range []string{"aws ", "aws * "} {
			head := lead + o.svc + " " + o.op
			if o.word {
				out = append(out, head, head+" *")
			} else {
				out = append(out, head+"*")
			}
		}
	}

	return out
}

// awsSecret は、awsSecretOps の操作を、global option を除いたサービスと操作の名前で見る条件。
type awsSecret struct{}

func (awsSecret) match(args []Arg, _ MatchContext) (bool, bool) {
	return matchAWS(args, nil, awsSecretOps, nil, nil)
}

// awsWrite は、AWS の書き込み（awsWriteVerbs・awsWriteOps・awsWriteServices・awsWriteBare）を、global option を
// 除いたサービスと操作の名前で見る条件。
type awsWrite struct{}

func (awsWrite) match(args []Arg, _ MatchContext) (bool, bool) {
	return matchAWS(args, awsWriteVerbs, awsWriteOps, awsWriteServices, awsWriteBare)
}

// matchAWS は、global option（サービス名の前と、サービス名と操作名の間）を除いた aws の起動が、操作の名前の接頭辞 verbs・名指しの操作 named・操作を問わない
// 下位コマンド services・引数の無いときだけの下位コマンド bare のどれかに当たるかを返します。当てるのに要る語が字面で
// 決まらなければ known が false。
func matchAWS(args []Arg, verbs []string, named []awsDenyOp, services, bare []string) (bool, bool) {
	rest, known := awsCommand(args)
	switch {
	case !known:
		return false, false
	case len(rest) == 0:
		return false, true
	}
	svc := rest[0].Text
	if slices.Contains(services, svc) || len(rest) == 1 && slices.Contains(bare, svc) {
		return true, true
	}
	if len(rest) < 2 {
		return false, true
	}
	if !rest[1].Literal {
		return false, false
	}

	return awsOpMatches(svc, rest[1].Text, verbs, named), true
}

// awsCommand は、aws の起動から、サービス名の前と、サービス名と操作名の間の global option を除いた並び（先頭がサービス名）を
// 返します。サービス名か global option が字面で決まらなければ known が false。
func awsCommand(args []Arg) ([]Arg, bool) {
	rest, ok := StripGlobals("aws", args)
	if !ok {
		return nil, false
	}
	if len(rest) == 0 {
		return nil, true
	}
	if !rest[0].Literal {
		return nil, false
	}
	after, ok := StripGlobals("aws", rest[1:])
	if !ok {
		return nil, false
	}

	return append([]Arg{rest[0]}, after...), true
}

// awsOpMatches は、サービス svc の操作 op が、操作の名前の接頭辞 verbs か名指しの操作 named に当たるかを返します。
func awsOpMatches(svc, op string, verbs []string, named []awsDenyOp) bool {
	for _, v := range verbs {
		if strings.HasPrefix(op, v) {
			return true
		}
	}
	for _, o := range named {
		if svc == o.svc && (op == o.op || !o.word && strings.HasPrefix(op, o.op)) {
			return true
		}
	}

	return false
}

// awsDebug は、`--debug`（資格情報を出力する）を見る条件。どの位置に在っても当たる。
type awsDebug struct{}

func (awsDebug) match(args []Arg, _ MatchContext) (bool, bool) {
	return matchAWSArg(args, func(name, _ string, _ Arg) bool { return name == "--debug" })
}

// awsInject は、入力を JSON・YAML・ファイルから差し込む形（`--cli-input-json`・`--cli-input-yaml`、値の `file://`・
// `fileb://`）を見る条件。どの位置に在っても当たる。
type awsInject struct{}

func (awsInject) match(args []Arg, _ MatchContext) (bool, bool) {
	return matchAWSArg(args, func(name, value string, a Arg) bool {
		return name == "--cli-input-json" || name == "--cli-input-yaml" ||
			strings.HasPrefix(a.Text, "file://") || strings.HasPrefix(a.Text, "fileb://") ||
			strings.HasPrefix(value, "file://") || strings.HasPrefix(value, "fileb://")
	})
}

// matchAWSArg は、字面で決まる語のどれかが hit（`=` の前の名前・後ろの値・語そのもの）に当たるかを返します。当たらず、
// 字面で決まらない語があれば known が false。
func matchAWSArg(args []Arg, hit func(name, value string, a Arg) bool) (bool, bool) {
	known := true
	for _, a := range args {
		if !a.Literal {
			known = false

			continue
		}
		name, value, _ := strings.Cut(a.Text, "=")
		if hit(name, value, a) {
			return true, true
		}
	}

	return false, known
}

// s3Valued は、aws s3 cp・sync の、次の語を値に取る option。
var s3Valued = map[string]bool{
	"--include": true, "--exclude": true, "--acl": true, "--grants": true, "--storage-class": true, "--sse": true,
	"--sse-c": true, "--sse-c-key": true, "--sse-kms-key-id": true, "--sse-c-copy-source": true,
	"--sse-c-copy-source-key": true, "--website-redirect": true, "--content-type": true, "--cache-control": true,
	"--content-disposition": true, "--content-encoding": true, "--content-language": true, "--expires": true,
	"--metadata": true, "--metadata-directive": true, "--expected-size": true, "--page-size": true,
	"--request-payer": true, "--checksum-algorithm": true, "--checksum-mode": true, "--source-region": true,
	"--profile": true, "--region": true, "--endpoint-url": true, "--output": true, "--query": true, "--color": true,
	"--ca-bundle": true, "--cli-read-timeout": true, "--cli-connect-timeout": true,
}

// s3Upload は、aws s3 cp・sync の宛先が `s3://` かを見る条件。option とその値（global option の値を取る形と
// `--名前=値` の1語を含む）を除いた位置の引数が、ちょうど2つ（送信元と宛先）と決まるときだけ読み、決まらなければ known が
// false。宛先が字面で決まらなくても、展開の後も1語に留まり、字面で決まる先頭から手元か S3 かが分かれば判定する
// （`./"$DIR"` は手元）。
type s3Upload struct{}

func (s3Upload) match(args []Arg, _ MatchContext) (bool, bool) {
	rest, ok := StripGlobals("aws", args)
	if !ok || len(rest) < 2 {
		return false, ok
	}
	if len(rest) > 2 && rest[2].Literal && rest[2].Text == "help" {
		return false, true
	}
	positional, ok := s3Positionals(rest[2:])
	if !ok || len(positional) != 2 {
		return false, false
	}

	return s3Destination(positional[1])
}

// s3TakesValue は、aws s3 cp・sync の option か global option が、次の語を値に取るかを返します。
func s3TakesValue(name string) bool { return s3Valued[name] || globalOptions["aws"].valued[name] }

// s3Positionals は、aws s3 cp・sync の下位コマンドの後ろの語から、option とその値を除いた位置の引数を返します。option か
// その値が字面で決まらず、語に分かれうるなら ok が false。
func s3Positionals(words []Arg) ([]Arg, bool) {
	var positional []Arg
	for i := 0; i < len(words); i++ {
		a := words[i]
		switch {
		case !a.Literal && strings.HasPrefix(a.Prefix, "-"):
			if !a.Single || !strings.Contains(a.Prefix, "=") {
				return nil, false
			}
		case a.Literal && s3TakesValue(a.Text):
			if i+1 >= len(words) || !words[i+1].Literal && !words[i+1].Single {
				return nil, false
			}
			i++
		case a.Literal && strings.HasPrefix(a.Text, "-") && a.Text != "-":
		default:
			positional = append(positional, a)
		}
	}

	return positional, true
}

// s3Destination は、aws s3 cp・sync の宛先が `s3://` かを返します。字面で決まらなくても、展開の後も1語に留まり、字面で
// 決まる先頭から手元か S3 かが分かれば判定する。
func s3Destination(dst Arg) (bool, bool) {
	const s3 = "s3://"
	switch {
	case dst.Literal:
		return strings.HasPrefix(dst.Text, s3), true
	case !dst.Single:
		return false, false
	case strings.HasPrefix(dst.Prefix, s3):
		return true, true
	case dst.Prefix == "" || strings.HasPrefix(s3, dst.Prefix):
		return false, false
	default:
		return false, true
	}
}
