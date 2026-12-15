package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudtrail"
	cttypes "github.com/aws/aws-sdk-go-v2/service/cloudtrail/types"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// lookupInterval は、LookupEvents の頁の間の待ちです（LookupEvents は、アカウントとリージョンごとに毎秒2要求まで）。
const lookupInterval = 500 * time.Millisecond

// trailServices は、CloudTrail の eventSource と、型付きの操作のサービスの対応です。
var trailServices = map[string]string{
	"kms.amazonaws.com": "kms",
	"sns.amazonaws.com": "sns",
	"s3.amazonaws.com":  "s3api",
}

// verifyFlags は、verify の起動の値です。Lag は CloudTrail の配信を待つ猶予、LedgerKeyARN は証跡の鍵の ARN です。
// LookupEvents を引くリージョンは、plan が manifest に置いた集合（Regions）に従う。
type verifyFlags struct {
	commonFlags
	Lag          time.Duration
	LedgerKeyARN string
}

// kmsKeyARNPattern は、KMS の鍵の ARN の形です。証跡の鍵は log-archive のアカウントに在るので、アカウントは照らさず、
// partition だけを manifest と照らす。
var kmsKeyARNPattern = regexp.MustCompile(`^arn:(aws|aws-cn|aws-us-gov):kms:[a-z0-9-]+:[0-9]{12}:key/[A-Za-z0-9-]{1,128}$`)

// ledgerScope は、照合から除く、機構の記録の書き込みと読み取りに伴う KMS の event の範囲です。Prefix は、照らしている
// 実行の記録の object の ARN の接頭辞（arn:<partition>:s3:::<bucket>/<env>/<実行 ID>/）です。
type ledgerScope struct {
	Prefix string
	KeyARN string
}

// runVerify は、記録した試行と plan の session の窓の CloudTrail の管理 event を、名指したリージョンのすべてから引き、
// 承認行と両方向に照らします（ADR-0606 決定17）。manifest の制御ファイルの digest と試行の記録（承認の記録を含む）を
// 先に照らす。一致でない行か承認行の無い要求が在れば errVerifyFindings、それが無く配信を待つ間の行か plan の
// session が在れば errVerifyPending です。配信を待ち終えて plan の session の event が0件なら errTrail です。
func runVerify(ctx context.Context, f verifyFlags, workdir string, out io.Writer, d deps) error {
	switch {
	case f.Lag < 0:
		return xerrors.Wrap(errUsage, "-lag は負にできません")
	case !kmsKeyARNPattern.MatchString(f.LedgerKeyARN):
		return xerrors.Wrap(errUsage, "-ledger-key-arn の形が誤っています")
	}
	ctl, err := auditControl(workdir, f.Control)
	if err != nil {
		return err
	}
	s, err := assumeRole(ctx, d, f.Region, f.RoleARN, f.ExecutionID)
	if err != nil {
		return err
	}
	lg := ledger{api: d.services(f.Region, s).ledger, bucket: f.Bucket}
	key, err := recordKey(recordManifest, f.Env, f.ExecutionID, 0, 0)
	if err != nil {
		return err
	}
	body, version, err := lg.only(ctx, key)
	if err != nil {
		return err
	}
	m, err := decodeManifest(body)
	if err != nil {
		return err
	}
	if len(m.Lines) == 0 {
		return xerrors.Wrap(errManifest, "manifest に行がありません")
	}
	if m.Env != f.Env || m.ExecutionID != f.ExecutionID {
		return xerrors.Wrap(errMismatch, "manifest の env・実行 ID が起動の値と違います")
	}
	regions, err := parseRegions(strings.Join(m.Regions, ","), m.Region)
	if err != nil {
		return xerrors.Wrap(errManifest, "manifest のリージョンの集合を読めません")
	}
	if got := kmsKeyARNPattern.FindStringSubmatch(f.LedgerKeyARN); got[1] != m.Partition {
		return xerrors.Wrap(errUsage, "-ledger-key-arn の partition が manifest と違います")
	}
	scope := ledgerScope{Prefix: "arn:" + m.Partition + ":s3:::" + f.Bucket + "/" + f.Env + "/" + f.ExecutionID + "/", KeyARN: f.LedgerKeyARN}
	if m.ControlDigest != ctl.digest {
		return xerrors.Wrap(errMismatch, "制御ファイルが manifest の制御ファイルの digest と違います")
	}
	hist, err := readHistory(ctx, lg, f.Env, f.ExecutionID)
	if err != nil {
		return err
	}
	if err := validateHistory(hist, m, digestOf(body), version, f.Env); err != nil {
		return err
	}
	// 開始の記録の後、承認の記録の前に止まった試行は、承認を照らせないので監査を終えない。
	if slices.ContainsFunc(hist, func(a attemptLog) bool { return a.Approval == nil }) {
		return xerrors.Wrap(errNotApproved, "承認の記録の無い試行があります")
	}
	in, err := verifyInputOf(m, hist)
	if err != nil {
		return err
	}
	in.PlanRules, in.Env, in.Region, in.Now, in.Lag = ctl.rules, f.Env, m.Region, d.now(), f.Lag

	for _, region := range regions {
		trail, p := d.services(region, s).trail, &pacer{}
		for _, sess := range in.Sessions {
			raw, err := lookupEvents(ctx, d, trail, p, sess.AccessKeyID, sess.Start.Truncate(time.Second), ceilSecond(windowEnd(sess)))
			if err != nil {
				return err
			}
			for _, e := range raw {
				ev, keep, err := trailEventOf(e, region, scope)
				if err != nil {
					return err
				}
				if keep {
					in.Events = append(in.Events, ev)
				}
			}
		}
	}
	if err := checkEventIDs(in.Events); err != nil {
		return err
	}
	plan := in.Sessions[0]
	planEvents := 0
	for _, ev := range in.Events {
		if got, ok := sessionOf(in.Sessions, ev); ok && got.Phase == phasePlan {
			planEvents++
		}
	}
	// plan の session は前提を必ず読むので、配信を待ち終えて0件なら、引けていない。
	planPending := planEvents == 0 && in.Now.Before(plan.Start.Add(in.Lag))
	if planEvents == 0 && !planPending {
		return xerrors.Wrap(errTrail, "plan の session の要求が CloudTrail に見つかりません")
	}

	res := verify(in)
	lines, _ := publicReport(m, res)
	for _, l := range lines {
		if _, err := fmt.Fprintln(out, l); err != nil {
			return xerrors.Wrap(errOutput, "照合の結果を出せません")
		}
	}
	switch {
	case res.Counts[stateMissingID]+res.Counts[stateMultiple]+res.Counts[stateUnapproved] > 0:
		return xerrors.Wrap(errVerifyFindings, "一致でない行か、承認行の無い要求があります")
	case res.Counts[statePending] > 0 || planPending:
		return xerrors.Wrap(errVerifyPending, "配信を待つ間の行か読み取りか plan の session があります")
	}

	return nil
}

// parseRegions は、`,` 区切りのリージョンの並びを読みます。形の誤り・重複・空と、manifest の region を含まない並びは
// errUsage です。
func parseRegions(s, manifestRegion string) ([]string, error) {
	regions := strings.Split(s, ",")
	for i, r := range regions {
		if !regionFlagPattern.MatchString(r) || slices.Contains(regions[:i], r) {
			return nil, xerrors.Wrap(errUsage, "-regions の形が誤っているか重複しています")
		}
	}
	if !slices.Contains(regions, manifestRegion) {
		return nil, xerrors.Wrap(errUsage, "-regions が manifest の region を含みません")
	}

	return regions, nil
}

// checkEventIDs は、同じ EventID の event が同じ中身であることを確かめます。違えば、どちらを照らすか決められないので
// errTrail です。
func checkEventIDs(events []trailEvent) error {
	seen := map[string]trailEvent{}
	for _, ev := range events {
		if prev, ok := seen[ev.EventID]; ok && !reflect.DeepEqual(prev, ev) {
			return xerrors.Wrap(errTrail, "同じ EventID の event の中身が食い違います")
		}
		seen[ev.EventID] = ev
	}

	return nil
}

// ceilSecond は、t を秒の境へ切り上げます。LookupEvents の問い合わせの終わりに使う（照らす窓の終わりは記録の時刻のまま）。
func ceilSecond(t time.Time) time.Time {
	if f := t.Truncate(time.Second); !f.Equal(t) {
		return f.Add(time.Second)
	}

	return t
}

// verifyInputOf は、manifest の plan の session と、検証した試行の記録（validateHistory）から、照合の session と送った
// 行と、読み取りの許しを組みます。意図の在る行を送った行とし（結果の無い行は要求 ID も要求の数も無い）、送らなかった
// と記録した行と、事後の読み取りで解決した行は送った行にしない。読み取りの許しは、apply が読む前に置いた読み取りの
// 記録の数だけとする。
func verifyInputOf(m manifest, hist []attemptLog) (verifyInput, error) {
	var in verifyInput
	started, err1 := time.Parse(time.RFC3339Nano, m.PlanSession.Started)
	expiry, err2 := time.Parse(time.RFC3339Nano, m.PlanSession.CredentialExpiry)
	if err1 != nil || err2 != nil || m.PlanSession.AccessKeyID == "" {
		return verifyInput{}, xerrors.Wrap(errManifest, "plan の session の記録を読めません")
	}
	in.Sessions = append(in.Sessions, trailSession{Phase: phasePlan, AccessKeyID: m.PlanSession.AccessKeyID, Start: started, CredentialExpiry: expiry})

	for _, a := range hist {
		s := trailSession{Phase: phaseApply, Attempt: a.Start.Attempt, AccessKeyID: a.Start.AccessKeyID}
		var errs [3]error
		s.Start, errs[0] = time.Parse(time.RFC3339Nano, a.Start.Started)
		s.CredentialExpiry, errs[1] = time.Parse(time.RFC3339Nano, a.Start.CredentialExpiry)
		if a.End != nil {
			s.End, errs[2] = time.Parse(time.RFC3339Nano, a.End.Ended)
		}
		if errs[0] != nil || errs[1] != nil || errs[2] != nil || s.AccessKeyID == "" {
			return verifyInput{}, xerrors.Wrapf(errRecord, "試行 %d の時刻か access key を読めません", s.Attempt)
		}
		in.Sessions = append(in.Sessions, s)

		for n := 1; n <= len(m.Lines); n++ {
			for _, r := range a.Reads[n] {
				rr, hasResult := a.ReadResults[n]
				if hasResult && rr.NotSent != "" {
					continue
				}
				after, _ := time.Parse(time.RFC3339Nano, r.Written)
				in.Reads = append(in.Reads, allowedRead{Attempt: s.Attempt, Argv: r.Argv, RequestID: rr.RequestID, After: after})
			}
			intent, ok := a.Intents[n]
			if !ok {
				continue
			}
			r, hasResult := a.Results[n]
			if hasResult && r.NotSent != "" {
				continue
			}
			l := sentLine{Attempt: s.Attempt, Line: n, Argv: intent.Argv}
			if hasResult {
				l.RequestIDs, l.Requests = r.RequestIDs, r.Requests
			}
			in.Lines = append(in.Lines, l)
		}
	}

	return in, nil
}

// pacer は、1つのリージョンの LookupEvents の呼び出しの間隔を、session と頁をまたいで lookupInterval 以上に保ちます。
type pacer struct {
	last time.Time
}

// wait は、前の呼び出しから lookupInterval が経つまで待ち、この呼び出しの時刻を覚えます。
func (p *pacer) wait(ctx context.Context, d deps) error {
	if !p.last.IsZero() {
		if w := lookupInterval - d.now().Sub(p.last); w > 0 {
			if err := d.sleep(ctx, w); err != nil {
				return xerrors.Wrap(errTrail, "LookupEvents の間を待てません")
			}
		}
	}
	p.last = d.now()

	return nil
}

// lookupEvents は、access key の ID の、窓の中の管理 event を、続きの token が尽きるまで引きます。各呼び出しの前に p で
// 待つ。
func lookupEvents(ctx context.Context, d deps, api trailAPI, p *pacer, accessKeyID string, start, end time.Time) ([]cttypes.Event, error) {
	in := &cloudtrail.LookupEventsInput{
		LookupAttributes: []cttypes.LookupAttribute{{AttributeKey: cttypes.LookupAttributeKeyAccessKeyId, AttributeValue: aws.String(accessKeyID)}},
		StartTime:        aws.Time(start), EndTime: aws.Time(end),
	}
	var events []cttypes.Event
	seen := map[string]bool{}
	for n := 1; ; n++ {
		if n > maxPages {
			return nil, xerrors.Wrapf(errTrail, "%d 頁で尽きません", maxPages)
		}
		if err := p.wait(ctx, d); err != nil {
			return nil, err
		}
		out, err := api.LookupEvents(ctx, in)
		if err != nil {
			return nil, awsError(errTrail, "CloudTrail", "LookupEvents", err)
		}
		events = append(events, out.Events...)
		next := aws.ToString(out.NextToken)
		if next == "" {
			return events, nil
		}
		if seen[next] {
			return nil, xerrors.Wrap(errTrail, "続きの token が繰り返されました")
		}
		seen[next] = true
		in.NextToken = aws.String(next)
	}
}

// cloudTrailRecord は、CloudTrailEvent の JSON の、照合に要る部分です。
type cloudTrailRecord struct {
	EventID      string `json:"eventID"`
	EventSource  string `json:"eventSource"`
	EventName    string `json:"eventName"`
	AWSRegion    string `json:"awsRegion"`
	RequestID    string `json:"requestID"`
	UserIdentity struct {
		AccessKeyID string `json:"accessKeyId"`
		InvokedBy   string `json:"invokedBy"`
	} `json:"userIdentity"`
	Resources         []ctResource   `json:"resources"`
	RequestParameters map[string]any `json:"requestParameters"`
}

type ctResource struct {
	ARN string `json:"ARN"`
}

// trailEventOf は、リージョン region の LookupEvents の event を照合の形にします。eventSource・eventName と
// requestParameters から、型付きの操作を経て argv を組む（組めなければ空）。keep を偽にして除くのは、S3 が照らしている
// 実行の記録の Put と Get に伴って呼んだ、証跡の鍵の GenerateDataKey と Decrypt（invokedBy が S3、鍵が scope の鍵、
// 暗号化コンテキストの object がこの実行の記録の接頭辞の下）だけで、ほかの KMS の event は照らす。EventID か時刻の
// 無い event、CloudTrailEvent を読めないか、その eventID が EventID と、access key の ID が外側の値と、awsRegion が
// 引いたリージョンと違う event は errTrail です。
func trailEventOf(e cttypes.Event, region string, scope ledgerScope) (trailEvent, bool, error) {
	if aws.ToString(e.EventId) == "" || e.EventTime == nil {
		return trailEvent{}, false, xerrors.Wrap(errTrail, "EventID か時刻の無い event があります")
	}
	ev := trailEvent{EventID: aws.ToString(e.EventId), Time: *e.EventTime, AccessKeyID: aws.ToString(e.AccessKeyId), Region: region}
	var rec cloudTrailRecord
	if err := json.Unmarshal([]byte(aws.ToString(e.CloudTrailEvent)), &rec); err != nil || rec.EventID != ev.EventID {
		return trailEvent{}, false, xerrors.Wrap(errTrail, "event の本体を読めないか、EventID が食い違います")
	}
	if rec.AWSRegion != "" && rec.AWSRegion != region {
		return trailEvent{}, false, xerrors.Wrap(errTrail, "event のリージョンが引いたリージョンと食い違います")
	}
	switch body := rec.UserIdentity.AccessKeyID; {
	case body != "" && ev.AccessKeyID != "" && body != ev.AccessKeyID:
		return trailEvent{}, false, xerrors.Wrap(errTrail, "event の access key の ID が外側と本体で食い違います")
	case ev.AccessKeyID == "":
		ev.AccessKeyID = body
	}
	if ev.AccessKeyID == "" {
		return trailEvent{}, false, xerrors.Wrap(errTrail, "event に access key の ID がありません")
	}
	ev.RequestID = rec.RequestID

	if rec.EventSource == "kms.amazonaws.com" && (rec.EventName == "GenerateDataKey" || rec.EventName == "Decrypt") &&
		rec.UserIdentity.InvokedBy == "s3.amazonaws.com" {
		keyID, _ := rec.RequestParameters["keyId"].(string)
		onKey := keyID == scope.KeyARN || slices.Contains(rec.Resources, ctResource{ARN: scope.KeyARN})
		ec, _ := rec.RequestParameters["encryptionContext"].(map[string]any)
		arn, _ := ec["aws:s3:arn"].(string)
		if onKey && strings.HasPrefix(arn, scope.Prefix) {
			return trailEvent{}, false, nil
		}
	}
	ev.Argv = argvOfEvent(rec.EventSource, rec.EventName, rec.RequestParameters)

	return ev, true, nil
}

// argvOfEvent は、event の出どころ・名前・要求の引数から argv を組みます。型付きの操作の一覧に無い操作、宣言に無い
// 引数、文字列か整数でない値を持つ event は組めず、空を返す（引数を落として組むと、承認行と違う要求が一致して見える）。
func argvOfEvent(source, name string, params map[string]any) []string {
	service, ok := trailServices[source]
	if !ok || name == "" {
		return nil
	}
	var kebab strings.Builder
	for i, r := range name {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				kebab.WriteByte('-')
			}
			r += 'a' - 'A'
		}
		kebab.WriteRune(r)
	}
	spec, ok := opCatalog[[2]string{service, kebab.String()}]
	if !ok {
		return nil
	}

	op := operation{Service: service, Operation: kebab.String(), Args: map[string]any{}}
	for key, v := range params {
		k := slices.IndexFunc(spec.params, func(p paramSpec) bool { return lowerCamel(p.name) == key })
		if k < 0 {
			return nil
		}
		switch x := v.(type) {
		case string:
			if spec.params[k].kind != paramString {
				return nil
			}
			op.Args[spec.params[k].name] = x
		case float64:
			if spec.params[k].kind != paramInt || x != math.Trunc(x) || math.Abs(x) >= 1<<53 {
				return nil
			}
			op.Args[spec.params[k].name] = int64(x)
		default:
			return nil
		}
	}
	argv, err := generateArgv(op)
	if err != nil {
		return nil
	}

	return argv
}

// lowerCamel は、CLI の option の名前（pending-window-in-days）を、CloudTrail の requestParameters の鍵
// （pendingWindowInDays）にします。
func lowerCamel(name string) string {
	c := camelName(name)
	if c == "" {
		return ""
	}

	return strings.ToLower(c[:1]) + c[1:]
}
