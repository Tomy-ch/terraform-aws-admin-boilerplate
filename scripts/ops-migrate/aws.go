package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsmiddleware "github.com/aws/aws-sdk-go-v2/aws/middleware"
	"github.com/aws/aws-sdk-go-v2/service/cloudtrail"
	"github.com/aws/aws-sdk-go-v2/service/kms"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/aws/smithy-go"
	"github.com/aws/smithy-go/middleware"

	"terraform-aws-boilerplate/scripts/lib/publicdiag"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// AWS への口は、機構が使う操作だけを持つ（ADR-0606 決定7）。実物は aws-sdk-go-v2 の client で、テストは偽物に差し替える。

type stsAPI interface {
	AssumeRoleWithWebIdentity(context.Context, *sts.AssumeRoleWithWebIdentityInput, ...func(*sts.Options)) (*sts.AssumeRoleWithWebIdentityOutput, error)
}

type kmsAPI interface {
	DescribeKey(context.Context, *kms.DescribeKeyInput, ...func(*kms.Options)) (*kms.DescribeKeyOutput, error)
	ScheduleKeyDeletion(context.Context, *kms.ScheduleKeyDeletionInput, ...func(*kms.Options)) (*kms.ScheduleKeyDeletionOutput, error)
	DeleteAlias(context.Context, *kms.DeleteAliasInput, ...func(*kms.Options)) (*kms.DeleteAliasOutput, error)
}

type snsAPI interface {
	GetTopicAttributes(context.Context, *sns.GetTopicAttributesInput, ...func(*sns.Options)) (*sns.GetTopicAttributesOutput, error)
	DeleteTopic(context.Context, *sns.DeleteTopicInput, ...func(*sns.Options)) (*sns.DeleteTopicOutput, error)
}

type ledgerAPI interface {
	PutObject(context.Context, *s3.PutObjectInput, ...func(*s3.Options)) (*s3.PutObjectOutput, error)
	GetObject(context.Context, *s3.GetObjectInput, ...func(*s3.Options)) (*s3.GetObjectOutput, error)
	ListObjectVersions(context.Context, *s3.ListObjectVersionsInput, ...func(*s3.Options)) (*s3.ListObjectVersionsOutput, error)
}

type trailAPI interface {
	LookupEvents(context.Context, *cloudtrail.LookupEventsInput, ...func(*cloudtrail.Options)) (*cloudtrail.LookupEventsOutput, error)
}

// services は、引き受けた session の資格情報で組んだ client の組です。
type services struct {
	kms    kmsAPI
	sns    snsAPI
	ledger ledgerAPI
	trail  trailAPI
}

const (
	oidcAudience   = "sts.amazonaws.com"
	oidcHostSuffix = ".actions.githubusercontent.com"
	maxTokenSize   = 16 << 10
	sessionSeconds = 3600
)

// sessionNamePattern は、STS の RoleSessionName の制約（2-64 文字、英数字と `+=,.@_-`）です。
var (
	sessionNamePattern = regexp.MustCompile(`^[A-Za-z0-9+=,.@_-]{2,64}$`)
	roleARNPattern     = regexp.MustCompile(`^arn:(aws|aws-cn|aws-us-gov):iam::([0-9]{12}):role/([A-Za-z0-9+=,.@_-]{1,64})$`)
	assumedARNPattern  = regexp.MustCompile(`^arn:(aws|aws-cn|aws-us-gov):sts::([0-9]{12}):assumed-role/([A-Za-z0-9+=,.@_-]{1,64})/([A-Za-z0-9+=,.@_-]{2,64})$`)
)

// session は、引き受けた role の session です。Name は RoleSessionName で、実行 ID を入れる。
type session struct {
	ARN         string
	RoleARN     string
	Account     string
	Partition   string
	Name        string
	AccessKeyID string
	Started     time.Time
	Expires     time.Time
	creds       aws.Credentials
}

// awsConfig は、機構が組んだ値だけの SDK の設定を返します（ADR-0606 決定7・8）。config.LoadDefaultConfig を使わないので、
// 共有の設定・credentials のファイル・環境変数・credential_process を読まない。再試行は SDK にさせず（1回の呼び出しは
// 1要求）、送り直すかは機構が決める。
func awsConfig(region string, creds aws.CredentialsProvider, client aws.HTTPClient) aws.Config {
	return aws.Config{
		Region:      region,
		Credentials: creds,
		HTTPClient:  client,
		Retryer:     func() aws.Retryer { return aws.NopRetryer{} },
	}
}

// newServices は、session の資格情報で client の組を作ります。
func newServices(region string, s session, client aws.HTTPClient) services {
	creds := s.creds
	cfg := awsConfig(region, aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) { return creds, nil }), client)

	return services{kms: kms.NewFromConfig(cfg), sns: sns.NewFromConfig(cfg), ledger: s3.NewFromConfig(cfg), trail: cloudtrail.NewFromConfig(cfg)}
}

// oidcToken は、GitHub Actions の OIDC の要求先から、audience を STS にした token を取ります。要求先は GitHub Actions の
// https の URL に限る（bearer は audience を問わず token を発行させられる）。
func oidcToken(ctx context.Context, d deps) (string, error) {
	raw, bearer := d.getenv("ACTIONS_ID_TOKEN_REQUEST_URL"), d.getenv("ACTIONS_ID_TOKEN_REQUEST_TOKEN")
	u, err := url.Parse(raw)
	if raw == "" || bearer == "" || err != nil || u.Scheme != "https" || u.User != nil ||
		!strings.HasSuffix(u.Hostname(), oidcHostSuffix) || u.Hostname() == strings.TrimPrefix(oidcHostSuffix, ".") {
		return "", xerrors.Wrap(errOIDC, "要求先が GitHub Actions の https の URL ではないか、bearer がありません")
	}
	q := u.Query()
	q.Set("audience", oidcAudience)
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", xerrors.Wrap(errOIDC, "要求を組めません")
	}
	req.Header.Set("Authorization", "bearer "+bearer)
	resp, err := d.http.Do(req)
	if err != nil {
		// 要求先の URL と bearer は文に入れない。
		return "", xerrors.Wrap(errOIDC, "token の要求が失敗しました")
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2*maxTokenSize))
	if err != nil || resp.StatusCode != http.StatusOK {
		return "", xerrors.Wrapf(errOIDC, "応答を読めません（HTTP %d）", resp.StatusCode)
	}
	var out struct {
		Value string `json:"value"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", xerrors.Wrap(errOIDC, "応答が JSON ではありません")
	}
	parts := strings.Split(out.Value, ".")
	if len(out.Value) > maxTokenSize || len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" || strings.ContainsAny(out.Value, " \t\r\n") {
		return "", xerrors.Wrap(errOIDC, "value が JWT の形ではありません")
	}

	return out.Value, nil
}

// assumeRole は、OIDC の token で roleARN を引き受け、session を実行 ID に結び付けます。RoleSessionName を実行 ID にし、
// 返った assumed-role の ARN が、その role とその session の名前のものであることを確かめる。
// AssumeRoleWithWebIdentity は要求の欄に SourceIdentity を持たない（JWT の claim からだけ設定される）。
func assumeRole(ctx context.Context, d deps, region, roleARN, executionID string) (session, error) {
	role := roleARNPattern.FindStringSubmatch(roleARN)
	if role == nil {
		return session{}, xerrors.Wrapf(errUsage, "role の ARN %q の形が誤っています", roleARN)
	}
	if !sessionNamePattern.MatchString(executionID) {
		return session{}, xerrors.Wrapf(errUsage, "実行 ID %q は STS の session の名前の制約（2-64 文字）に合いません", executionID)
	}
	token, err := oidcToken(ctx, d)
	if err != nil {
		return session{}, err
	}

	started := d.now()
	out, err := d.sts(region).AssumeRoleWithWebIdentity(ctx, &sts.AssumeRoleWithWebIdentityInput{
		RoleArn:          aws.String(roleARN),
		RoleSessionName:  aws.String(executionID),
		WebIdentityToken: aws.String(token),
		DurationSeconds:  aws.Int32(sessionSeconds),
	})
	if err != nil {
		return session{}, awsError(errAssume, "STS", "AssumeRoleWithWebIdentity", err)
	}
	if out.Credentials == nil || out.AssumedRoleUser == nil || out.Credentials.Expiration == nil {
		return session{}, xerrors.Wrap(errAssume, "応答に資格情報がありません")
	}
	got := assumedARNPattern.FindStringSubmatch(aws.ToString(out.AssumedRoleUser.Arn))
	if got == nil || got[1] != role[1] || got[2] != role[2] || got[3] != role[3] || got[4] != executionID {
		return session{}, xerrors.Wrap(errAssume, "引き受けた session が、名指した role と実行 ID のものではありません")
	}
	c := out.Credentials

	return session{
		ARN: got[0], RoleARN: roleARN, Account: got[2], Partition: got[1], Name: got[4],
		AccessKeyID: aws.ToString(c.AccessKeyId), Started: started, Expires: *c.Expiration,
		creds: aws.Credentials{
			AccessKeyID: aws.ToString(c.AccessKeyId), SecretAccessKey: aws.ToString(c.SecretAccessKey),
			SessionToken: aws.ToString(c.SessionToken), CanExpire: true, Expires: *c.Expiration,
		},
	}, nil
}

// callResult は、1つの AWS の呼び出しの結果の、公開してよい部分です。Answered は AWS が HTTP の応答を返したかで、偽なら
// 要求が届いたかを決められない。
type callResult struct {
	Answered  bool
	Status    int
	Code      string
	RequestID string
}

// classify は、SDK の呼び出しの結果を分けます。err が nil なら応答の metadata から要求 ID を取る。
func classify(err error, metadata middleware.Metadata) callResult {
	if err == nil {
		id, _ := awsmiddleware.GetRequestIDMetadata(metadata)

		return callResult{Answered: true, Status: http.StatusOK, RequestID: id}
	}

	var r callResult
	var status interface{ HTTPStatusCode() int }
	if xerrors.As(err, &status) {
		r.Answered = true
		r.Status = status.HTTPStatusCode()
	}
	var reqID interface{ ServiceRequestID() string }
	if xerrors.As(err, &reqID) {
		r.RequestID = reqID.ServiceRequestID()
	}
	var api smithy.APIError
	if xerrors.As(err, &api) {
		r.Code = api.ErrorCode()
	}

	return r
}

// awsError は、AWS の呼び出しの失敗を sentinel で包みます。文には publicdiag の文法に当たる欄（サービス・操作・HTTP の
// 状態・エラーの code）だけを入れ、AWS のエラーの文を入れない（ADR-0606 決定18）。
func awsError(sentinel error, service, operation string, err error) error {
	r := classify(err, middleware.Metadata{})
	status := ""
	if r.Status > 0 {
		status = strconv.Itoa(r.Status)
	}
	line, _ := publicdiag.Format(
		publicdiag.Field{Name: "kind", Value: "api-error"},
		publicdiag.Field{Name: "service", Value: service},
		publicdiag.Field{Name: "operation", Value: operation},
		publicdiag.Field{Name: "status", Value: status},
		publicdiag.Field{Name: "code", Value: r.Code},
	)

	return xerrors.Wrap(sentinel, line)
}
