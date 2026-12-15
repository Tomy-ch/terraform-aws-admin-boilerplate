package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// attemptKey は、実行 ID の下の試行の記録の key の形です（recordKey が組む形）。
var attemptKey = regexp.MustCompile(`^attempt-([1-9][0-9]{0,5})/(?:(start|end|approval)\.json|line-([1-9][0-9]{0,5})/(intent|result|resolution|read-[1-9][0-9]{0,3}(?:\.result)?)\.json)$`)

// attemptLog は、1つの試行の記録です。
// ApprovalDigest は、承認の記録の本体の digest です。Reads は、行ごとの読み取りの記録を番号の順に持つ。
type attemptLog struct {
	Start          attemptStartRecord
	End            *attemptEndRecord
	Approval       *approvalRecord
	ApprovalDigest string
	Intents        map[int]intentRecord
	Results        map[int]resultRecord
	Resolutions    map[int]resolutionRecord
	Reads          map[int][]readRecord
	ReadResults    map[int]readResultRecord
}

// readHistory は、実行 ID の下の試行の記録をすべて読み、試行の番号の順に返します。知らない形の key、開始の記録の無い
// 試行、試行と行の番号が key と合わない記録、意図の無い結果は errRecord です。
func readHistory(ctx context.Context, l ledger, env, executionID string) ([]attemptLog, error) {
	base, err := recordKey(recordManifest, env, executionID, 0, 0)
	if err != nil {
		return nil, err
	}
	prefix := base[:len(base)-len("manifest.json")]
	vs, err := l.versions(ctx, prefix+"attempt-")
	if err != nil {
		return nil, err
	}

	logs := map[int]*attemptLog{}
	keys := make([]string, 0, len(vs))
	for k := range vs {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, key := range keys {
		m := attemptKey.FindStringSubmatch(key[len(prefix):])
		if m == nil {
			return nil, xerrors.Wrapf(errRecord, "%s: 知らない形の記録です", key)
		}
		k, _ := strconv.Atoi(m[1])
		line, _ := strconv.Atoi(m[3])
		body, err := l.get(ctx, key, vs[key])
		if err != nil {
			return nil, err
		}
		a := logs[k]
		if a == nil {
			a = newAttemptLog()
			logs[k] = a
		}
		if err := a.add(m[2]+m[4], k, line, body); err != nil {
			return nil, xerrors.Wrapf(err, "%s", key)
		}
	}

	out := make([]attemptLog, 0, len(logs))
	for k := 1; len(out) < len(logs); k++ {
		a, ok := logs[k]
		if !ok || a.Start.Attempt != k {
			return nil, xerrors.Wrapf(errRecord, "試行 %d の開始の記録がありません", k)
		}
		for n := range a.Results {
			if _, ok := a.Intents[n]; !ok {
				return nil, xerrors.Wrapf(errRecord, "試行 %d の行 %d は意図の無い結果です", k, n)
			}
		}
		out = append(out, *a)
	}
	for _, a := range out {
		for n, r := range a.Resolutions {
			if r.IntentAttempt < 1 || r.IntentAttempt >= a.Start.Attempt {
				return nil, xerrors.Wrapf(errRecord, "試行 %d の行 %d の解決が、前の試行の意図を名指しません", a.Start.Attempt, n)
			}
			orig := out[r.IntentAttempt-1]
			_, hasIntent := orig.Intents[n]
			_, hasResult := orig.Results[n]
			_, sameAttempt := a.Intents[n]
			if !hasIntent || hasResult || sameAttempt {
				return nil, xerrors.Wrapf(errRecord, "試行 %d の行 %d の解決が、結果の無い前の意図に結び付きません", a.Start.Attempt, n)
			}
		}
	}

	return out, nil
}

// newAttemptLog は、空の試行の記録です。
func newAttemptLog() *attemptLog {
	return &attemptLog{
		Intents: map[int]intentRecord{}, Results: map[int]resultRecord{},
		Resolutions: map[int]resolutionRecord{}, Reads: map[int][]readRecord{}, ReadResults: map[int]readResultRecord{},
	}
}

// add は、試行 k の記録1つ（kind は start・end・approval・intent・result・resolution・read-<i>）を読み、key と中身の
// 試行と行（と読み取りの番号）が合うことを確かめて足します。読み取りの記録は番号の順に足す（呼び手が key の順に渡す）。
func (a *attemptLog) add(kind string, k, line int, body []byte) error {
	strict := func(v any) error { return strictJSON(body, v) }

	var gotAttempt, gotLine int
	if idx, ok := strings.CutSuffix(strings.TrimPrefix(kind, "read-"), ".result"); ok && strings.HasPrefix(kind, "read-") {
		var r readResultRecord
		if err := strict(&r); err != nil {
			return err
		}
		if strconv.Itoa(r.Index) != idx {
			return xerrors.Wrap(errRecord, "読み取りの結果の記録の番号が key と合いません")
		}
		a.ReadResults[line] = r
		if r.Attempt != k || r.Line != line {
			return xerrors.Wrap(errRecord, "読み取りの結果の記録の試行か行が key と合いません")
		}

		return nil
	}
	if idx, ok := strings.CutPrefix(kind, "read-"); ok {
		var r readRecord
		if err := strict(&r); err != nil {
			return err
		}
		if strconv.Itoa(r.Index) != idx {
			return xerrors.Wrap(errRecord, "読み取りの記録の番号が key と合いません")
		}
		a.Reads[line] = append(a.Reads[line], r)
		gotAttempt, gotLine = r.Attempt, r.Line
		kind = "read"
	}
	switch kind {
	case "approval":
		var r approvalRecord
		if err := strict(&r); err != nil {
			return err
		}
		a.Approval, a.ApprovalDigest, gotAttempt = &r, digestOf(body), k
	case "start":
		if err := strict(&a.Start); err != nil {
			return err
		}
		gotAttempt = a.Start.Attempt
	case "end":
		var e attemptEndRecord
		if err := strict(&e); err != nil {
			return err
		}
		a.End, gotAttempt = &e, e.Attempt
	case "intent":
		var r intentRecord
		if err := strict(&r); err != nil {
			return err
		}
		a.Intents[line], gotAttempt, gotLine = r, r.Attempt, r.Line
	case "result":
		var r resultRecord
		if err := strict(&r); err != nil {
			return err
		}
		a.Results[line], gotAttempt, gotLine = r, r.Attempt, r.Line
	case "resolution":
		var r resolutionRecord
		if err := strict(&r); err != nil {
			return err
		}
		a.Resolutions[line], gotAttempt, gotLine = r, r.Attempt, r.Line
	}
	if gotAttempt != k || gotLine != line {
		return xerrors.Wrapf(errRecord, "中身の試行 %d・行 %d が key の試行 %d・行 %d と合いません", gotAttempt, gotLine, k, line)
	}

	return nil
}

// strictJSON は、記録1つを、未知の鍵と余分な内容を拒んで読みます。読めなければ errRecord です。
func strictJSON(body []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return xerrors.Wrapf(errRecord, "読めません: %v", err)
	}
	if _, err := dec.Token(); !xerrors.Is(err, io.EOF) {
		return xerrors.Wrap(errRecord, "値の後に余分な内容があります")
	}

	return nil
}

// validateHistory は、試行の記録を、manifest（digest と版 ID）と、記録の必須の値・時刻・状態の遷移に照らします
// （ADR-0606 決定14）。apply は試行の番号を取る前に、verify は照らし合わせの前に呼ぶ。違えば errRecord か
// errMismatch か errNotApproved です。
//
// 状態の遷移（apply の行の順と同じ）：試行は、前の試行で済んでいない行を行の順に処理し、済まなかった行（AWS のエラー・
// 送らなかった・結果の無い意図・意図も解決も無い読み取り）か、記録の無い行の後の行の記録を持たない。行は、結果か解決を
// 得た後にどの記録も持たない。AWS のエラーか送らなかった結果の後の試行は、どの行の記録も持たない。解決は、前の試行の
// 結果の無い意図を名指し、同じ試行の、応答を得た事後の読み取りを持ち、その観測が操作の達成の条件（writeGuard.done）を
// 意図の送った時刻の窓で満たす。読み取りは1行に1回（番号 1）で、その結果の記録は読み取りの意図を持つ。意図・結果・
// 解決・読み取りを持つ試行は、開始の記録が digest を名指す承認の記録を持つ。
func validateHistory(hist []attemptLog, m manifest, digest, version, env string) error {
	done, ended := map[int]bool{}, false
	for i := range hist {
		a := &hist[i]
		if err := validateAttempt(hist[:i], a, m, digest, version, env, done, ended); err != nil {
			return err
		}
		for _, r := range a.Results {
			ended = ended || r.ErrorCode != "" || r.NotSent != ""
		}
		for n := range a.Results {
			done[n] = true
		}
		for n := range a.Resolutions {
			done[n] = true
		}
	}

	return nil
}

// parseTime は、記録の時刻を読みます。
func parseTime(s string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339Nano, s)

	return t, err == nil
}

// attemptWindow は、試行の窓（開始から、終了か資格情報の失効まで）です。読めなければ ok が偽です。
func attemptWindow(a *attemptLog) (from, to time.Time, ok bool) {
	started, ok1 := parseTime(a.Start.Started)
	expiry, ok2 := parseTime(a.Start.CredentialExpiry)
	if !ok1 || !ok2 || !expiry.After(started) {
		return time.Time{}, time.Time{}, false
	}
	to = expiry
	if a.End != nil {
		endAt, ok := parseTime(a.End.Ended)
		if !ok || endAt.Before(started) || endAt.After(expiry) {
			return time.Time{}, time.Time{}, false
		}
		to = endAt
	}

	return started, to, true
}

// validateAttempt は、試行 a を、前の試行 prior と、前の試行で済んだ行 done と、manifest が終わったか ended に照らします。
func validateAttempt(prior []attemptLog, a *attemptLog, m manifest, digest, version, env string, done map[int]bool, ended bool) error {
	k := a.Start.Attempt
	started, last, ok := attemptWindow(a)
	switch {
	case !ok || a.Start.SessionARN == "" || a.Start.AccessKeyID == "" ||
		!runIDPattern.MatchString(a.Start.RunID) || !digestPattern.MatchString(a.Start.ApprovalDigest):
		return xerrors.Wrapf(errRecord, "試行 %d の開始か終了の記録の値が欠けるか誤っています", k)
	case a.Start.ManifestDigest != digest:
		return xerrors.Wrapf(errMismatch, "試行 %d の開始の記録が別の manifest を名指します", k)
	}
	within := func(s string) bool {
		t, ok := parseTime(s)

		return ok && !t.Before(started) && !t.After(last)
	}

	for _, ns := range []map[int]bool{keysOf(a.Intents), keysOf(a.Results), keysOf(a.Resolutions), keysOf(a.Reads), keysOf(a.ReadResults)} {
		for n := range ns {
			if n < 1 || n > len(m.Lines) {
				return xerrors.Wrapf(errMismatch, "試行 %d の記録が manifest に無い行 %d を名指します", k, n)
			}
		}
	}
	active := len(a.Intents)+len(a.Results)+len(a.Resolutions)+len(a.Reads)+len(a.ReadResults) > 0
	if a.Approval != nil || active {
		if a.Approval == nil || a.ApprovalDigest != a.Start.ApprovalDigest {
			return xerrors.Wrapf(errNotApproved, "試行 %d の承認の記録が無いか、開始の記録が名指すものと違います", k)
		}
		if err := checkApproval(*a.Approval, m, digest, version, env); err != nil {
			return xerrors.Wrapf(err, "試行 %d", k)
		}
		if a.Approval.RunID != a.Start.RunID {
			return xerrors.Wrapf(errNotApproved, "試行 %d の承認の記録の run が試行の run と違います", k)
		}
	}
	if active && ended {
		return xerrors.Wrapf(errRecord, "試行 %d は、前の試行で終わった manifest の行を処理しています", k)
	}

	stopped := false
	for n := 1; n <= len(m.Lines); n++ {
		l := m.Lines[n-1]
		intent, hasIntent := a.Intents[n]
		res, hasRes := a.Results[n]
		rsl, hasRsl := a.Resolutions[n]
		reads := a.Reads[n]
		rr, hasRR := a.ReadResults[n]
		act := hasIntent || hasRes || hasRsl || len(reads) > 0 || hasRR
		if done[n] {
			if act {
				return xerrors.Wrapf(errRecord, "試行 %d の行 %d は、前の試行で済んだ行の記録を持ちます", k, n)
			}

			continue
		}
		if !act {
			stopped = true

			continue
		}
		if stopped {
			return xerrors.Wrapf(errRecord, "試行 %d の行 %d の記録が、済まなかった前の行の後にあります", k, n)
		}

		switch {
		case len(reads) > 1 || (len(reads) == 1 && (reads[0].Index != 1 || len(l.Preconditions) != 1 ||
			!slices.Equal(reads[0].Argv, l.Preconditions[0].Argv) || !within(reads[0].Written))):
			return xerrors.Wrapf(errRecord, "試行 %d の行 %d の読み取りの記録が番号・argv・窓と合いません", k, n)
		case hasRR && (len(reads) != 1 || rr.Index != 1 || !within(rr.Written) || (rr.RequestID == "") == (rr.NotSent == "") ||
			(rr.NotSent != "" && rr.NotSent != "expired" && rr.NotSent != "denied")):
			return xerrors.Wrapf(errRecord, "試行 %d の行 %d の読み取りの結果の記録が欠けるか誤っています", k, n)
		case hasIntent && (!slices.Equal(intent.Argv, l.Argv) || !within(intent.Written)):
			return xerrors.Wrapf(errMismatch, "試行 %d の行 %d の意図が manifest の行か試行の窓と合いません", k, n)
		case hasIntent && !resendsToken(prior, l, n) && (len(reads) != 1 || !hasRR || rr.RequestID == ""):
			return xerrors.Wrapf(errRecord, "試行 %d の行 %d の書き込みの意図の前に、応答を得た前提の読み取りがありません", k, n)
		case hasRes && !hasIntent:
			return xerrors.Wrapf(errRecord, "試行 %d の行 %d は意図の無い結果です", k, n)
		case hasRsl && (hasIntent || !validResolution(prior, rsl, l, n, reads, rr, hasRR, within)):
			return xerrors.Wrapf(errRecord, "試行 %d の行 %d の解決が、事後の読み取りと達成の条件に合いません", k, n)
		}
		if hasRes {
			sent := res.NotSent == "" && res.Requests == 1 && len(res.RequestIDs) <= 1
			notSent := (res.NotSent == "expired" || res.NotSent == "denied") && res.Requests == 0 && res.ErrorCode == "" && len(res.RequestIDs) == 0
			if (!sent && !notSent) || !within(res.Written) {
				return xerrors.Wrapf(errRecord, "試行 %d の行 %d の結果の値が欠けるか誤っています", k, n)
			}
		}
		completed := (hasRes && res.ErrorCode == "" && res.NotSent == "") || hasRsl
		stopped = !completed
	}

	return nil
}

// validResolution は、解決 rsl が、前の試行 prior の結果の無い意図を名指し、応答を得た事後の読み取りを持ち、その観測が
// 行 l の達成の条件を、意図の送った時刻の窓で満たすかを返します。
func validResolution(prior []attemptLog, rsl resolutionRecord, l manifestLine, n int, reads []readRecord, rr readResultRecord, hasRR bool, within func(string) bool) bool {
	if rsl.IntentAttempt < 1 || rsl.IntentAttempt > len(prior) || len(reads) != 1 || !hasRR || rr.RequestID == "" || !within(rsl.Written) {
		return false
	}
	orig := &prior[rsl.IntentAttempt-1]
	intent, hasIntent := orig.Intents[n]
	_, hasResult := orig.Results[n]
	if !hasIntent || hasResult {
		return false
	}
	from, ok := parseTime(intent.Written)
	_, to, okWindow := attemptWindow(orig)
	observed, okObs := parseObservation(rsl.Observed)

	return ok && okWindow && okObs && lineAchieved(l, observed, from, to)
}

// resendsToken は、行 l が token の再開の型で、前の試行 prior に結果の無い意図を持つか（前提を読まずに同じ要求を送り
// 直す行か）を返します。
func resendsToken(prior []attemptLog, l manifestLine, n int) bool {
	if l.Resume != resumeToken {
		return false
	}
	for _, a := range prior {
		if _, ok := a.Intents[n]; ok {
			return true
		}
	}

	return false
}

// keysOf は、map の key の集合です。
func keysOf[V any](m map[int]V) map[int]bool {
	out := make(map[int]bool, len(m))
	for k := range m {
		out[k] = true
	}

	return out
}
