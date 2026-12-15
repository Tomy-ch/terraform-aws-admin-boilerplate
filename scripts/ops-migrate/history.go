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
var attemptKey = regexp.MustCompile(`^attempt-([1-9][0-9]{0,5})/(?:(start|end|approval)\.json|line-([1-9][0-9]{0,5})/(intent|result|resolution|read-[1-9][0-9]{0,3})\.json)$`)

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
		Resolutions: map[int]resolutionRecord{}, Reads: map[int][]readRecord{},
	}
}

// add は、試行 k の記録1つ（kind は start・end・approval・intent・result・resolution・read-<i>）を読み、key と中身の
// 試行と行（と読み取りの番号）が合うことを確かめて足します。読み取りの記録は番号の順に足す（呼び手が key の順に渡す）。
func (a *attemptLog) add(kind string, k, line int, body []byte) error {
	strict := func(v any) error { return strictJSON(body, v) }

	var gotAttempt, gotLine int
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
// 状態の遷移：行は、結果か解決を得た後に、どの記録も持たない。AWS のエラーか送らなかった結果の後の試行は、どの行の
// 記録も持たない。意図・結果・解決・読み取りを持つ試行は、開始の記録が digest を名指す承認の記録を持つ。
func validateHistory(hist []attemptLog, m manifest, digest, version, env string) error {
	parse := func(s string) (time.Time, bool) {
		t, err := time.Parse(time.RFC3339Nano, s)

		return t, err == nil
	}
	done, ended := map[int]bool{}, false
	for i := range hist {
		a := &hist[i]
		k := a.Start.Attempt
		started, ok1 := parse(a.Start.Started)
		expiry, ok2 := parse(a.Start.CredentialExpiry)
		switch {
		case !ok1 || !ok2 || !expiry.After(started) || a.Start.SessionARN == "" || a.Start.AccessKeyID == "" ||
			!runIDPattern.MatchString(a.Start.RunID) || !digestPattern.MatchString(a.Start.ApprovalDigest):
			return xerrors.Wrapf(errRecord, "試行 %d の開始の記録の値が欠けるか誤っています", k)
		case a.Start.ManifestDigest != digest:
			return xerrors.Wrapf(errMismatch, "試行 %d の開始の記録が別の manifest を名指します", k)
		}
		last := expiry
		if a.End != nil {
			endAt, ok := parse(a.End.Ended)
			if !ok || endAt.Before(started) || endAt.After(expiry) {
				return xerrors.Wrapf(errRecord, "試行 %d の終了の時刻が欠けるか窓の外です", k)
			}
			last = endAt
		}
		within := func(s string) bool {
			t, ok := parse(s)

			return ok && !t.Before(started) && !t.After(last)
		}

		active := len(a.Intents)+len(a.Results)+len(a.Resolutions)+len(a.Reads) > 0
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

		for n := 1; n <= len(m.Lines); n++ {
			l := m.Lines[n-1]
			intent, hasIntent := a.Intents[n]
			res, hasRes := a.Results[n]
			rsl, hasRsl := a.Resolutions[n]
			reads := a.Reads[n]
			if (hasIntent || hasRes || hasRsl || len(reads) > 0) && done[n] {
				return xerrors.Wrapf(errRecord, "試行 %d の行 %d は、前の試行で済んだ行の記録を持ちます", k, n)
			}
			if hasIntent && (!slices.Equal(intent.Argv, l.Argv) || !within(intent.Written)) {
				return xerrors.Wrapf(errMismatch, "試行 %d の行 %d の意図が manifest の行か試行の窓と合いません", k, n)
			}
			if hasRes {
				sent := res.NotSent == "" && res.Requests == 1 && len(res.RequestIDs) <= 1
				notSent := (res.NotSent == "expired" || res.NotSent == "denied") && res.Requests == 0 && res.ErrorCode == "" && len(res.RequestIDs) == 0
				if (!sent && !notSent) || !within(res.Written) {
					return xerrors.Wrapf(errRecord, "試行 %d の行 %d の結果の値が欠けるか誤っています", k, n)
				}
				done[n] = true
				ended = ended || res.ErrorCode != "" || res.NotSent != ""
			}
			if hasRsl {
				if rsl.Observed == "" || !within(rsl.Written) {
					return xerrors.Wrapf(errRecord, "試行 %d の行 %d の解決の値が欠けるか誤っています", k, n)
				}
				done[n] = true
			}
			slices.SortFunc(reads, func(x, y readRecord) int { return x.Index - y.Index })
			for j, r := range reads {
				if r.Index != j+1 || len(l.Preconditions) != 1 || !slices.Equal(r.Argv, l.Preconditions[0].Argv) || !within(r.Written) {
					return xerrors.Wrapf(errRecord, "試行 %d の行 %d の読み取りの記録が番号・argv・窓と合いません", k, n)
				}
			}
			a.Reads[n] = reads
		}
		for n := range a.Intents {
			if n < 1 || n > len(m.Lines) {
				return xerrors.Wrapf(errMismatch, "試行 %d の意図が manifest に無い行 %d を名指します", k, n)
			}
		}
		for n := range a.Reads {
			if n < 1 || n > len(m.Lines) {
				return xerrors.Wrapf(errMismatch, "試行 %d の読み取りが manifest に無い行 %d を名指します", k, n)
			}
		}
		for n := range a.Resolutions {
			if n < 1 || n > len(m.Lines) {
				return xerrors.Wrapf(errMismatch, "試行 %d の解決が manifest に無い行 %d を名指します", k, n)
			}
		}
	}

	return nil
}
