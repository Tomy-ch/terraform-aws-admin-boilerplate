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
	Region      string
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

// allowedRead は、ある試行の apply の session に許す、manifest の前提か事後の読み取り1回です。RequestID は応答を得た
// 読み取りの要求 ID で、在ればその要求 ID の event だけに当て、無ければ（意図だけの読み取り）After 以後の event に当てる。
type allowedRead struct {
	Attempt   int
	Argv      []string
	RequestID string
	After     time.Time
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
	Region    string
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
// 記録の無い session と窓の外の event を除いてから、同じ EventID の event を1つに数える。行と読み取りと plan の
// 読み取りに当てるのは、manifest の region（Region）の event だけである。plan の session の event は、plan の
// 段のルールが allow するものを除いて承認行の無い要求とする。apply の session の event は、どの行にも対応付かず、
// その試行に許した回数の内の manifest の読み取り（Reads）でもなければ承認行の無い要求とする。
func verify(in verifyInput) verifyResult {
	events := placeEvents(in.Sessions, in.Events)
	candidates := lineCandidates(in.Lines, events, in.Region)

	res := verifyResult{Counts: map[verifyState]int{}}
	for i, l := range in.Lines {
		v := lineVerdict{Attempt: l.Attempt, Line: l.Line}
		for _, p := range candidates[i] {
			v.Events = append(v.Events, p.ev.EventID)
		}
		state, assigned := lineState(l, candidates[i], deliveryPending(in, l.Attempt))
		for _, p := range assigned {
			p.assigned = true
		}
		v.State = state
		res.Lines = append(res.Lines, v)
		res.Counts[v.State]++
	}
	for _, st := range matchReads(in, events) {
		res.Counts[st]++
	}

	res.Unapproved = unapprovedEvents(events, in.PlanRules, in.Env, in.Region)
	res.Counts[stateUnapproved] = len(res.Unapproved)

	slices.SortFunc(res.Lines, func(a, b lineVerdict) int {
		if a.Attempt != b.Attempt {
			return a.Attempt - b.Attempt
		}

		return a.Line - b.Line
	})

	return res
}

// placeEvents は、記録した session の窓の中の event を、その session と要求の対象と共に返します。窓で選んだ後に、同じ
// EventID の event を1つに数える（窓の外の先の event が窓の中の event を消さない）。
func placeEvents(sessions []trailSession, evs []trailEvent) []*placedEvent {
	var events []*placedEvent
	seen := map[string]bool{}
	for _, ev := range evs {
		s, ok := sessionOf(sessions, ev)
		if !ok || seen[ev.EventID] {
			continue
		}
		seen[ev.EventID] = true
		events = append(events, &placedEvent{ev: ev, session: s, target: targetOf(ev.Argv)})
	}

	return events
}

// lineCandidates は、行ごとの候補の event を返し、各 event の owners にそれを候補にした行の数を足します。候補は、行と
// 同じ試行の apply の session の、region の event に限る。
func lineCandidates(lines []sentLine, events []*placedEvent, region string) [][]*placedEvent {
	listedID := func(p *placedEvent) bool {
		return slices.ContainsFunc(lines, func(l sentLine) bool {
			return inAttempt(p, l, region) && slices.Contains(l.RequestIDs, p.ev.RequestID)
		})
	}

	candidates := make([][]*placedEvent, len(lines))
	for i, l := range lines {
		for _, p := range events {
			if inAttempt(p, l, region) && sameTarget(p, l) && candidateOf(p, l, listedID) {
				candidates[i] = append(candidates[i], p)
				p.owners++
			}
		}
	}

	return candidates
}

// candidateOf は、同じ試行と対象の event が行の候補かを返します。要求 ID を持つ行はその要求 ID の event を、要求 ID の
// 無い行は、どの行の要求 ID でもなく（listedID が偽）、argv が行の argv と同じ event を候補にする。
func candidateOf(p *placedEvent, l sentLine, listedID func(*placedEvent) bool) bool {
	if len(l.RequestIDs) > 0 {
		return slices.Contains(l.RequestIDs, p.ev.RequestID)
	}

	return !listedID(p) && slices.Equal(p.ev.Argv, l.Argv)
}

// inAttempt は、event が行と同じ試行の apply の session の、region の event かを返します。
func inAttempt(p *placedEvent, l sentLine, region string) bool {
	return p.session.Phase == phaseApply && p.session.Attempt == l.Attempt && p.ev.Region == region
}

// sameTarget は、event の要求の対象が行と同じかを返します。対象を組めない event はどの行とも同じでない。
func sameTarget(p *placedEvent, l sentLine) bool {
	return p.target != "" && p.target == targetOf(l.Argv)
}

// deliveryPending は、試行 attempt の apply の session の窓の終わりから、CloudTrail の配信を待つ猶予の間かを返します。
// 記録の無い試行は待たない。
func deliveryPending(in verifyInput, attempt int) bool {
	i := slices.IndexFunc(in.Sessions, func(s trailSession) bool { return s.Phase == phaseApply && s.Attempt == attempt })

	return i >= 0 && in.Now.Before(windowEnd(in.Sessions[i]).Add(in.Lag))
}

// unapprovedEvents は、行にも読み取りにも対応付かなかった event のうち、plan の session の region の event で plan の段の
// ルールが allow するものを除いた ID を返します。
func unapprovedEvents(events []*placedEvent, planRules []compiledRule, env, region string) []string {
	var ids []string
	for _, p := range events {
		if p.assigned {
			continue
		}
		if p.session.Phase == phasePlan && p.ev.Region == region && decide(planRules, p.ev.Argv, phasePlan, env, p.ev.Time).Action == actionAllow {
			continue
		}
		ids = append(ids, p.ev.EventID)
	}

	return ids
}

// matchReads は、読み取りの許しを、その試行の apply の session の、manifest の region の、argv の同じ event に1つずつ
// 当てます（当てた event は対応付けたとする）。要求 ID の在る許しを先に当て、意図だけの許しを後に当てる。要求 ID の在る
// 許しで当たらなかったものの状態を返す：配信を待つ間は照合待ち、待ち終えたら要求IDの欠け。意図だけの読み取りは送ったか
// 決められないので、当たらなくても状態を持たない。
func matchReads(in verifyInput, events []*placedEvent) []verifyState {
	var states []verifyState
	for _, r := range in.Reads {
		switch {
		case r.RequestID == "" || matchRead(r, events, in.Region):
		case deliveryPending(in, r.Attempt):
			states = append(states, statePending)
		default:
			states = append(states, stateMissingID)
		}
	}
	for _, r := range in.Reads {
		if r.RequestID == "" {
			matchRead(r, events, in.Region)
		}
	}

	return states
}

// matchRead は、読み取りの許し r を、まだ対応付けていない、その試行の apply の session の、region の、argv の同じ event
// の1つに当て、当てたかを返します。要求 ID の在る許しはその要求 ID の event に、意図だけの許しは意図を記録した秒以後の
// event に当てる。
func matchRead(r allowedRead, events []*placedEvent, region string) bool {
	for _, p := range events {
		if p.assigned || p.session.Phase != phaseApply || p.session.Attempt != r.Attempt || p.ev.Region != region || !slices.Equal(p.ev.Argv, r.Argv) {
			continue
		}
		if (r.RequestID != "" && p.ev.RequestID == r.RequestID) || (r.RequestID == "" && !p.ev.Time.Before(r.After.Truncate(time.Second))) {
			p.assigned = true

			return true
		}
	}

	return false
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
		return stateMultiple, slices.DeleteFunc(slices.Clone(candidates), func(p *placedEvent) bool { return p.owners > 1 })
	}
	if len(l.RequestIDs) == 0 {
		return unlistedState(l, candidates, pending)
	}

	ids := slices.Compact(slices.Sorted(slices.Values(l.RequestIDs)))
	var assigned []*placedEvent
	for _, id := range ids {
		hits := slices.DeleteFunc(slices.Clone(candidates), func(c *placedEvent) bool { return c.ev.RequestID != id })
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

// unlistedState は、要求 ID の無い行の状態と、対応付ける候補を返します。候補が要求の数（記録が無ければ1）を超えれば
// 候補が複数で対応付けず、候補が無く配信を待つ間は照合待ち、ほかは要求IDの欠けで候補を対応付ける。
func unlistedState(l sentLine, candidates []*placedEvent, pending bool) (verifyState, []*placedEvent) {
	switch {
	case len(candidates) > max(l.Requests, 1):
		return stateMultiple, nil
	case len(candidates) == 0 && pending:
		return statePending, nil
	}

	return stateMissingID, candidates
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
