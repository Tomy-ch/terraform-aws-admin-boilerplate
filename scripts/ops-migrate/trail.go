package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"reflect"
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

// verifyFlags は、verify の起動の値です。Lag は CloudTrail の配信を待つ猶予です。
type verifyFlags struct {
	commonFlags
	Lag time.Duration
}

// runVerify は、記録した試行と plan の session の窓の CloudTrail の管理 event を引き、承認行と両方向に照らします
// （ADR-0606 決定17）。照合待ちのほかの、一致でない行か承認行の無い要求が在れば errVerifyFindings です。
func runVerify(ctx context.Context, f verifyFlags, workdir string, out io.Writer, d deps) error {
	if f.Lag < 0 {
		return xerrors.Wrap(errUsage, "-lag は負にできません")
	}
	ctl, err := loadControl(workdir, f.Control, d.now())
	if err != nil {
		return err
	}
	s, err := assumeRole(ctx, d, f.Region, f.RoleARN, f.ExecutionID)
	if err != nil {
		return err
	}
	svc := d.services(f.Region, s)
	lg := ledger{api: svc.ledger, bucket: f.Bucket}
	key, err := recordKey(recordManifest, f.Env, f.ExecutionID, 0, 0)
	if err != nil {
		return err
	}
	body, err := lg.only(ctx, key)
	if err != nil {
		return err
	}
	m, err := decodeManifest(body)
	if err != nil {
		return err
	}
	if m.Env != f.Env || m.ExecutionID != f.ExecutionID || m.Region != f.Region {
		return xerrors.Wrap(errMismatch, "manifest の env・実行 ID・region が起動の値と違います")
	}
	if m.ControlDigest != ctl.digest {
		return xerrors.Wrap(errMismatch, "制御ファイルが manifest の制御ファイルの digest と違います")
	}
	hist, err := readHistory(ctx, lg, f.Env, f.ExecutionID)
	if err != nil {
		return err
	}
	in, err := verifyInputOf(m, digestOf(body), hist)
	if err != nil {
		return err
	}
	in.PlanRules, in.Env, in.Now, in.Lag = ctl.rules, f.Env, d.now(), f.Lag

	for _, sess := range in.Sessions {
		raw, err := lookupEvents(ctx, d, svc.trail, sess.AccessKeyID, sess.Start.Truncate(time.Second), ceilSecond(windowEnd(sess)))
		if err != nil {
			return err
		}
		kept := 0
		for _, e := range raw {
			ev, keep, err := trailEventOf(e, m.Partition, f.Bucket)
			if err != nil {
				return err
			}
			if keep {
				in.Events = append(in.Events, ev)
				kept++
			}
		}
		// plan の session は前提を必ず読むので、配信を待ち終えて0件なら、引けていない。
		if sess.Phase == phasePlan && kept == 0 && !in.Now.Before(sess.Start.Add(in.Lag)) {
			return xerrors.Wrap(errTrail, "plan の session の要求が CloudTrail に見つかりません")
		}
	}
	if err := checkEventIDs(in.Events); err != nil {
		return err
	}

	res := verify(in)
	lines, _ := publicReport(m, res)
	for _, l := range lines {
		fmt.Fprintln(out, l)
	}
	if res.Counts[stateMatched]+res.Counts[statePending] != len(res.Lines) || res.Counts[stateUnapproved] > 0 {
		return xerrors.Wrap(errVerifyFindings, "一致でない行か、承認行の無い要求があります")
	}

	return nil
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

// ceilSecond は、t を秒の境へ切り上げます。CloudTrail の event の時刻は秒の精度なので、窓の両端を秒にそろえる。
func ceilSecond(t time.Time) time.Time {
	if f := t.Truncate(time.Second); !f.Equal(t) {
		return f.Add(time.Second)
	}

	return t
}

// verifyInputOf は、manifest の plan の session と、試行の記録から、照合の session と送った行と、行ごとの読み取りの
// 許しを組みます。各試行の開始の記録は manifest の digest を名指し、意図は manifest の行の番号と argv を持たなければ
// errMismatch です。意図の在る行を送った行とし（結果の無い行は要求 ID も要求の数も無い）、送らなかったと記録した行と
// 事後の読み取りで解決した行は送った行にしない。
//
// 読み取りの許しは、試行ごとに、その試行が処理した行（意図か解決の在る行と、止まった1行）の前提の argv を、行ごとに
// 1回（解決は記録した読み取りの数）とする。前の試行で AWS のエラーか送らなかった行のある manifest の試行は、何も読まない。
func verifyInputOf(m manifest, digest string, hist []attemptLog) (verifyInput, error) {
	var in verifyInput
	started, err1 := time.Parse(time.RFC3339Nano, m.PlanSession.Started)
	expiry, err2 := time.Parse(time.RFC3339Nano, m.PlanSession.CredentialExpiry)
	if err1 != nil || err2 != nil || m.PlanSession.AccessKeyID == "" {
		return verifyInput{}, xerrors.Wrap(errManifest, "plan の session の記録を読めません")
	}
	in.Sessions = append(in.Sessions, trailSession{Phase: phasePlan, AccessKeyID: m.PlanSession.AccessKeyID, Start: started, CredentialExpiry: expiry})

	done, ended := map[int]bool{}, false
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
		if a.Start.ManifestDigest != digest {
			return verifyInput{}, xerrors.Wrapf(errMismatch, "試行 %d の開始の記録が別の manifest を名指します", s.Attempt)
		}
		in.Sessions = append(in.Sessions, s)

		ns := make([]int, 0, len(a.Intents))
		for n := range a.Intents {
			ns = append(ns, n)
		}
		slices.Sort(ns)
		for _, n := range ns {
			if n > len(m.Lines) || !slices.Equal(a.Intents[n].Argv, m.Lines[n-1].Argv) {
				return verifyInput{}, xerrors.Wrapf(errMismatch, "試行 %d の行 %d の意図が manifest の行と違います", s.Attempt, n)
			}
			r, ok := a.Results[n]
			if ok && r.NotSent != "" {
				continue
			}
			l := sentLine{Attempt: s.Attempt, Line: n, Argv: a.Intents[n].Argv}
			if ok {
				l.RequestIDs, l.Requests = r.RequestIDs, r.Requests
			}
			in.Lines = append(in.Lines, l)
		}

		for _, l := range m.Lines {
			if ended {
				break
			}
			if done[l.N] {
				continue
			}
			reads := 1
			_, hasIntent := a.Intents[l.N]
			res, hasRes := a.Resolutions[l.N]
			if hasRes {
				reads = res.Reads
			}
			for _, p := range l.Preconditions {
				in.Reads = append(in.Reads, allowedRead{Attempt: s.Attempt, Argv: p.Argv, Count: reads})
			}
			if !hasIntent && !hasRes {
				break
			}
		}
		for n, r := range a.Results {
			done[n] = true
			ended = ended || r.ErrorCode != "" || r.NotSent != ""
		}
		for n := range a.Resolutions {
			done[n] = true
		}
	}

	return in, nil
}

// lookupEvents は、access key の ID の、窓の中の管理 event を、続きの token が尽きるまで引きます。頁の間は
// lookupInterval を待つ。
func lookupEvents(ctx context.Context, d deps, api trailAPI, accessKeyID string, start, end time.Time) ([]cttypes.Event, error) {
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
		if n > 1 {
			if err := d.sleep(ctx, lookupInterval); err != nil {
				return nil, xerrors.Wrap(errTrail, "頁の間を待てません")
			}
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
	EventTime    string `json:"eventTime"`
	EventSource  string `json:"eventSource"`
	EventName    string `json:"eventName"`
	RequestID    string `json:"requestID"`
	UserIdentity struct {
		AccessKeyID string `json:"accessKeyId"`
	} `json:"userIdentity"`
	RequestParameters map[string]any `json:"requestParameters"`
}

// trailEventOf は、LookupEvents の event を照合の形にします。eventSource・eventName と requestParameters から、型付きの
// 操作を経て argv を組む（組めなければ空）。証跡の Bucket の記録の Put と Get に伴う、その Bucket の暗号化コンテキストの
// KMS の event（機構の記録の書き込みと読み取り）は keep を偽にして除く。EventID か時刻の無い event と、CloudTrailEvent
// を読めないか、その eventID が EventID と違う event は errTrail です。
func trailEventOf(e cttypes.Event, partition, ledgerBucket string) (trailEvent, bool, error) {
	if aws.ToString(e.EventId) == "" || e.EventTime == nil {
		return trailEvent{}, false, xerrors.Wrap(errTrail, "EventID か時刻の無い event があります")
	}
	ev := trailEvent{EventID: aws.ToString(e.EventId), Time: *e.EventTime, AccessKeyID: aws.ToString(e.AccessKeyId)}
	var rec cloudTrailRecord
	if err := json.Unmarshal([]byte(aws.ToString(e.CloudTrailEvent)), &rec); err != nil || rec.EventID != ev.EventID {
		return trailEvent{}, false, xerrors.Wrap(errTrail, "event の本体を読めないか、EventID が食い違います")
	}
	ev.RequestID = rec.RequestID
	if rec.UserIdentity.AccessKeyID != "" {
		ev.AccessKeyID = rec.UserIdentity.AccessKeyID
	}

	if rec.EventSource == "kms.amazonaws.com" && (rec.EventName == "GenerateDataKey" || rec.EventName == "Decrypt") {
		if ec, ok := rec.RequestParameters["encryptionContext"].(map[string]any); ok {
			arn, _ := ec["aws:s3:arn"].(string)
			if strings.HasPrefix(arn, "arn:"+partition+":s3:::"+ledgerBucket+"/") {
				return trailEvent{}, false, nil
			}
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
