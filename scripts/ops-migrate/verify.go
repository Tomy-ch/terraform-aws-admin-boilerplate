package main

import (
	"slices"
	"time"
)

type verifyState string

const (
	stateMatched    verifyState = "一致"
	stateMissingID  verifyState = "要求IDの欠け"
	statePending    verifyState = "照合待ち"
	stateMultiple   verifyState = "候補が複数"
	stateUnapproved verifyState = "承認行の無い要求"
)

// verifyStates は、状態の閉じた一覧で、出す順です。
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

// trailEvent は、CloudTrail の管理 event の照合に要る部分です。Argv は、呼び手が event の eventSource・eventName と
// requestParameters から型付きの操作を経て組んだ argv で、要求の対象の引数（opSpec の targets）を含む。組めなければ
// 空です（空の argv はどの行の対象にも、どのルールにも当たらない）。
type trailEvent struct {
	EventID     string
	Time        time.Time
	AccessKeyID string
	RequestID   string
	Argv        []string
}

// sentLine は、記録から読んだ、ある試行で送った行です。RequestIDs と Requests は結果の記録の要求 ID と、再試行と
// ページングを含む要求の数で、結果が無ければ空と 0 です。
type sentLine struct {
	Attempt    int
	Line       int
	Argv       []string
	RequestIDs []string
	Requests   int
}

// allowedRead は、ある試行の apply の session に許す、manifest の前提か事後の読み取りの argv と、その回数です。
type allowedRead struct {
	Attempt int
	Argv    []string
	Count   int
}

// `PlanRules` に plan のルールを含める。`Lag` は CloudTrail の配信を待つ猶予とする。`Reads` は試行ごとの読み取りの許しで、
// apply の session のその要求を、許した回数まで承認行に伴う読み取りとする。
type verifyInput struct {
	Sessions  []trailSession
	Lines     []sentLine
	Events    []trailEvent
	Reads     []allowedRead
	PlanRules []compiledRule
	Env       string
	Now       time.Time
	Lag       time.Duration
}

type lineVerdict struct {
	Attempt int
	Line    int
	State   verifyState
	Events  []string
}

type verifyResult struct {
	Lines      []lineVerdict
	Unapproved []string
	Counts     map[verifyState]int
}

// verify は、記録した session の窓の event と、送った行を両方向に照らします（ADR-0606 決定17）。
//
// 行の候補は、その試行の session の event のうち、要求の対象（targetOf）が行と同じものです。要求 ID を持つ行の候補は
// その要求 ID の event に限る。どの行かの要求 ID を持つ event は、その行と対象が違えば矛盾であり、どの行の候補にも
// しない。要求 ID の無い行の候補は、どの行の要求 ID でもなく、requestParameters から組んだ argv が行の argv と同じ
// event です。候補を先にすべての行について挙げ、それから状態と対応付けを決める（lineState）。1つの event が満たせる
// のは1つの要求だけで、どれに対応するか決められない event は、どの行にも対応付けない。時刻の近さだけで一致と決めない。
//
// 記録の無い session と窓の外の event を除いてから、同じ EventID の event を1つに数える。plan の session の event は、plan の
// 段のルールが allow するものを除いて承認行の無い要求とする。apply の session の event は、どの行にも対応付かず、
// その試行に許した回数の内の manifest の読み取り（Reads）でもなければ承認行の無い要求とする。
func verify(in verifyInput) verifyResult {
	var events []*placedEvent
	seen := map[string]bool{}
	for _, ev := range in.Events {
		s, ok := sessionOf(in.Sessions, ev)
		if !ok || seen[ev.EventID] {
			continue
		}
		seen[ev.EventID] = true
		events = append(events, &placedEvent{ev: ev, session: s, target: targetOf(ev.Argv)})
	}
	reads := slices.Clone(in.Reads)

	inAttempt := func(p *placedEvent, l sentLine) bool {
		return p.session.Phase == phaseApply && p.session.Attempt == l.Attempt
	}
	sameTarget := func(p *placedEvent, l sentLine) bool {
		return p.target != "" && p.target == targetOf(l.Argv)
	}
	listedID := func(p *placedEvent) bool {
		return slices.ContainsFunc(in.Lines, func(l sentLine) bool { return inAttempt(p, l) && slices.Contains(l.RequestIDs, p.ev.RequestID) })
	}

	candidates := make([][]*placedEvent, len(in.Lines))
	for i, l := range in.Lines {
		for _, p := range events {
			if !inAttempt(p, l) || !sameTarget(p, l) {
				continue
			}
			if (len(l.RequestIDs) > 0 && slices.Contains(l.RequestIDs, p.ev.RequestID)) || (len(l.RequestIDs) == 0 && !listedID(p) && slices.Equal(p.ev.Argv, l.Argv)) {
				candidates[i] = append(candidates[i], p)
				p.owners++
			}
		}
	}

	pending := func(l sentLine) bool {
		i := slices.IndexFunc(in.Sessions, func(s trailSession) bool { return s.Phase == phaseApply && s.Attempt == l.Attempt })

		return i >= 0 && in.Now.Before(windowEnd(in.Sessions[i]).Add(in.Lag))
	}

	res := verifyResult{Counts: map[verifyState]int{}}
	for i, l := range in.Lines {
		v := lineVerdict{Attempt: l.Attempt, Line: l.Line}
		for _, p := range candidates[i] {
			v.Events = append(v.Events, p.ev.EventID)
		}
		state, assigned := lineState(l, candidates[i], pending(l))
		for _, p := range assigned {
			p.assigned = true
		}
		v.State = state
		res.Lines = append(res.Lines, v)
		res.Counts[v.State]++
	}

	for _, p := range events {
		if p.assigned {
			continue
		}
		if p.session.Phase == phasePlan && decide(in.PlanRules, p.ev.Argv, phasePlan, in.Env, p.ev.Time).Action == actionAllow {
			continue
		}
		if p.session.Phase == phaseApply && len(p.ev.Argv) > 0 {
			i := slices.IndexFunc(reads, func(r allowedRead) bool {
				return r.Attempt == p.session.Attempt && r.Count > 0 && slices.Equal(r.Argv, p.ev.Argv)
			})
			if i >= 0 {
				reads[i].Count--

				continue
			}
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

// placedEvent は、session に置いた event と、その要求の対象（targetOf）と、それを候補にした行の数と、行に対応付けたかです。
type placedEvent struct {
	ev       trailEvent
	session  trailSession
	target   string
	owners   int
	assigned bool
}

// `pending` は CloudTrail の配信猶予内を表す。1つの event は1つの要求だけに対応付ける。ほかの行と分け合う候補が在れば
// 候補が複数とし、分け合う候補は逆方向の照合で未承認として扱えるよう対応付けず、この行だけの候補は対応付ける。
func lineState(l sentLine, candidates []*placedEvent, pending bool) (verifyState, []*placedEvent) {
	if slices.ContainsFunc(candidates, func(p *placedEvent) bool { return p.owners > 1 }) {
		var unique []*placedEvent
		for _, p := range candidates {
			if p.owners == 1 {
				unique = append(unique, p)
			}
		}

		return stateMultiple, unique
	}

	if len(l.RequestIDs) == 0 {
		switch {
		case len(candidates) > max(l.Requests, 1):
			return stateMultiple, nil
		case len(candidates) == 0 && pending:
			return statePending, nil
		}

		return stateMissingID, candidates
	}

	ids := slices.Compact(slices.Sorted(slices.Values(l.RequestIDs)))
	var assigned []*placedEvent
	for _, id := range ids {
		var hits []*placedEvent
		for _, c := range candidates {
			if c.ev.RequestID == id {
				hits = append(hits, c)
			}
		}
		if len(hits) > 1 {
			return stateMultiple, nil
		}
		assigned = append(assigned, hits...)
	}

	switch {
	case len(assigned) == max(l.Requests, len(ids)):
		return stateMatched, assigned
	case l.Requests <= len(ids) && pending:
		return statePending, assigned
	}

	return stateMissingID, assigned
}

// targetOf は、argv から要求の対象を表す字面を返します。サービス・操作と、opSpec の targets の引数の値から成る。
// 型付きの操作の一覧に無い操作は argv の全体を対象とし、argv が2要素に満たなければ空です。
func targetOf(argv []string) string {
	if len(argv) < 2 {
		return ""
	}
	spec, ok := opCatalog[[2]string{argv[0], argv[1]}]
	if !ok {
		b, _ := canonicalJSON(argv)

		return string(b)
	}

	parts := []string{argv[0], argv[1]}
	for _, name := range spec.targets {
		if i := slices.Index(argv[2:], "--"+name); i >= 0 && 2+i+1 < len(argv) {
			parts = append(parts, "--"+name, argv[2+i+1])
		}
	}
	b, _ := canonicalJSON(parts)

	return string(b)
}

// sessionOf は、event の access key の ID が記録した session のもので、時刻がその窓（開始から、終了か資格情報の失効
// まで。両端を含む）の中にあれば、その session を返します。CloudTrail の event の時刻は秒へ切り下げてあるので、開始は
// 秒へ切り下げて比べ、終わりは記録の時刻のまま比べる（終わりの後の秒の event を含めない）。
func sessionOf(sessions []trailSession, ev trailEvent) (trailSession, bool) {
	for _, s := range sessions {
		if s.AccessKeyID == ev.AccessKeyID && !ev.Time.Before(s.Start.Truncate(time.Second)) && !ev.Time.After(windowEnd(s)) {
			return s, true
		}
	}

	return trailSession{}, false
}

func windowEnd(s trailSession) time.Time {
	if s.End.IsZero() {
		return s.CredentialExpiry
	}

	return s.End
}
