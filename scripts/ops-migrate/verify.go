package main

import (
	"slices"
	"time"
)

// verifyState は、照合の状態です（ADR-0606 決定17）。
type verifyState string

const (
	stateMatched    verifyState = "一致"
	stateMissingID  verifyState = "要求IDの欠け"
	statePending    verifyState = "照合待ち"
	stateMultiple   verifyState = "候補が複数"
	stateUnapproved verifyState = "承認行の無い要求"
)

// verifyStates は、状態を出す順です。
var verifyStates = []verifyState{stateMatched, stateMissingID, statePending, stateMultiple, stateUnapproved}

// trailSession は、記録した試行の主体の session です。plan の session は Phase が plan で Attempt が 0。End が零値なら、
// 窓の終わりは CredentialExpiry です。
type trailSession struct {
	Phase            string
	Attempt          int
	AccessKeyID      string
	Start            time.Time
	End              time.Time
	CredentialExpiry time.Time
}

// trailEvent は、CloudTrail の管理 event の照合に要る部分です。Argv は、呼び手が event の要求の引数から型付きの
// 操作を経て組んだ argv で、組めなければ空です（空の argv はどのルールにも当たらない）。
type trailEvent struct {
	EventID     string
	Time        time.Time
	AccessKeyID string
	RequestID   string
	Argv        []string
}

// sentLine は、記録から読んだ、ある試行で送った行です。RequestIDs は結果の記録が持つ要求 ID で、結果が無ければ空。
type sentLine struct {
	Attempt    int
	Line       int
	Argv       []string
	RequestIDs []string
}

// verifyInput は、照合の入力です。PlanRules は phase: plan のルールを含む制御ファイルのルール、Lag は CloudTrail の
// 配信を待つ長さです。
type verifyInput struct {
	Sessions  []trailSession
	Lines     []sentLine
	Events    []trailEvent
	PlanRules []compiledRule
	Env       string
	Now       time.Time
	Lag       time.Duration
}

// lineVerdict は、行1つの照合の状態と、それに結び付けた event の ID です。
type lineVerdict struct {
	Attempt int
	Line    int
	State   verifyState
	Events  []string
}

// verifyResult は、照合の結果です。Unapproved は承認行の無い要求の event の ID です。
type verifyResult struct {
	Lines      []lineVerdict
	Unapproved []string
	Counts     map[verifyState]int
}

// verify は、記録した session の窓の event と、送った行を両方向に照らします。要求 ID で結び付けた event だけを一致と
// し、時刻の近さだけで一致と決めない。記録の無い session と窓の外の event は除く。plan の session の event は、
// plan の段のルールが allow するものを除いて承認行の無い要求とする。apply の session の event は、行に結び付かず、
// 要求 ID の無い行の候補にもならなければ承認行の無い要求とする。
func verify(in verifyInput) verifyResult {
	type placed struct {
		ev      trailEvent
		session trailSession
		used    bool
	}

	var events []*placed
	for _, ev := range in.Events {
		if s, ok := sessionOf(in.Sessions, ev); ok {
			events = append(events, &placed{ev: ev, session: s})
		}
	}

	res := verifyResult{Counts: map[verifyState]int{}}
	sameOp := func(p *placed, l sentLine) bool {
		return p.session.Phase == phaseApply && p.session.Attempt == l.Attempt &&
			len(p.ev.Argv) >= 2 && len(l.Argv) >= 2 && slices.Equal(p.ev.Argv[:2], l.Argv[:2])
	}
	pending := func(l sentLine) bool {
		i := slices.IndexFunc(in.Sessions, func(s trailSession) bool { return s.Phase == phaseApply && s.Attempt == l.Attempt })

		return i >= 0 && in.Now.Before(windowEnd(in.Sessions[i]).Add(in.Lag))
	}

	lines := slices.Clone(in.Lines)
	// 要求 ID を持つ行を先に結び付け、残りの event を要求 ID の無い行の候補にする。
	slices.SortStableFunc(lines, func(a, b sentLine) int {
		switch an, bn := len(a.RequestIDs) == 0, len(b.RequestIDs) == 0; {
		case an == bn:
			return 0
		case an:
			return 1
		}

		return -1
	})

	for _, l := range lines {
		v := lineVerdict{Attempt: l.Attempt, Line: l.Line}
		if len(l.RequestIDs) > 0 {
			found, multiple := 0, false
			for _, id := range l.RequestIDs {
				var hits []*placed
				for _, p := range events {
					if !p.used && p.ev.RequestID == id && sameOp(p, l) {
						hits = append(hits, p)
					}
				}
				multiple = multiple || len(hits) > 1
				if len(hits) > 0 {
					found++
				}
				for _, p := range hits {
					p.used = true
					v.Events = append(v.Events, p.ev.EventID)
				}
			}
			switch {
			case multiple:
				v.State = stateMultiple
			case found == len(l.RequestIDs):
				v.State = stateMatched
			case pending(l):
				v.State = statePending
			default:
				v.State = stateMissingID
			}
		} else {
			for _, p := range events {
				if !p.used && sameOp(p, l) {
					p.used = true
					v.Events = append(v.Events, p.ev.EventID)
				}
			}
			switch {
			case len(v.Events) > 1:
				v.State = stateMultiple
			case len(v.Events) == 0 && pending(l):
				v.State = statePending
			default:
				v.State = stateMissingID
			}
		}
		res.Lines = append(res.Lines, v)
		res.Counts[v.State]++
	}

	for _, p := range events {
		if p.used {
			continue
		}
		if p.session.Phase == phasePlan && decide(in.PlanRules, p.ev.Argv, phasePlan, in.Env, p.ev.Time).Action == actionAllow {
			continue
		}
		res.Unapproved = append(res.Unapproved, p.ev.EventID)
	}
	res.Counts[stateUnapproved] = len(res.Unapproved)

	slices.SortFunc(res.Lines, func(a, b lineVerdict) int {
		if a.Attempt != b.Attempt {
			return a.Attempt - b.Attempt
		}

		return a.Line - b.Line
	})

	return res
}

// sessionOf は、event の access key の ID が記録した session のもので、時刻がその窓（開始から、終了か資格情報の失効
// まで。両端を含む）の中にあれば、その session を返します。
func sessionOf(sessions []trailSession, ev trailEvent) (trailSession, bool) {
	for _, s := range sessions {
		if s.AccessKeyID == ev.AccessKeyID && !ev.Time.Before(s.Start) && !ev.Time.After(windowEnd(s)) {
			return s, true
		}
	}

	return trailSession{}, false
}

// windowEnd は、session の窓の終わりを返します。終了の記録が無ければ資格情報の失効の時刻です。
func windowEnd(s trailSession) time.Time {
	if s.End.IsZero() {
		return s.CredentialExpiry
	}

	return s.End
}
