package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"regexp"
	"slices"
	"strconv"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// attemptKey は、実行 ID の下の試行の記録の key の形です（recordKey が組む形）。
var attemptKey = regexp.MustCompile(`^attempt-([1-9][0-9]{0,5})/(?:(start|end)\.json|line-([1-9][0-9]{0,5})/(intent|result|resolution)\.json)$`)

// attemptLog は、1つの試行の記録です。
type attemptLog struct {
	Start       attemptStartRecord
	End         *attemptEndRecord
	Intents     map[int]intentRecord
	Results     map[int]resultRecord
	Resolutions map[int]resolutionRecord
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
			a = &attemptLog{Intents: map[int]intentRecord{}, Results: map[int]resultRecord{}, Resolutions: map[int]resolutionRecord{}}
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

// add は、試行 k の記録1つ（kind は start・end・intent・result・resolution）を読み、key と中身の試行と行の番号が合うことを確かめて
// 足します。
func (a *attemptLog) add(kind string, k, line int, body []byte) error {
	strict := func(v any) error { return strictJSON(body, v) }

	var gotAttempt, gotLine int
	switch kind {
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
