package agentrules

// Decision は、1つの起動への Claude の判定と、それを決めた行。
type Decision struct {
	Verdict Verdict
	ID      string
	Reason  string
	Basis   string
}

// StrongerDecision は、a と b のうち判定の強い方を返します。同じ強さなら a。
func StrongerDecision(a, b Decision) Decision {
	if rank(normalize(b.Verdict)) > rank(normalize(a.Verdict)) {
		return b
	}

	return a
}

// Judge は、道具 tool の起動（args は道具の名前の後ろのすべての語）を表の Claude の行に当て、当たった行のうち強い方の
// 判定を返します。行の順に依らず、同じ強さなら表で先の行を返す。allow の行は当てない（guard は allow を返さない）。
//
// 行の Pattern は道具の global option を除いた語に先頭から当てる。当てるのに要る語が字面で決まらなければ、その行の
// Unknown を判定にする。
func Judge(tool string, args []Arg, ctx MatchContext) Decision {
	best := Decision{Verdict: None}
	rest, globalsOK := StripGlobals(tool, args)
	for _, op := range ops {
		claude := normalize(op.Claude)
		if (claude != Deny && claude != Ask) || !contains(op.Pattern[0], tool) {
			continue
		}
		v := judgeOp(op, args, rest, globalsOK, ctx)
		if v == None {
			continue
		}
		best = StrongerDecision(best, Decision{Verdict: v, ID: op.ID, Reason: op.Reason, Basis: op.Basis})
	}

	return best
}

// judgeOp は、1つの行の判定（当たらなければ None）を返します。
func judgeOp(op Op, args, rest []Arg, globalsOK bool, ctx MatchContext) Verdict {
	if len(op.Pattern) > 1 && !globalsOK {
		return op.Unknown
	}
	for i, alts := range op.Pattern[1:] {
		if i >= len(rest) {
			return None
		}
		if !rest[i].Literal {
			return op.Unknown
		}
		if !contains(alts, rest[i].Text) {
			return None
		}
	}
	if op.Match == nil {
		return op.Claude
	}
	hit, known := op.Match.match(args, ctx)
	switch {
	case hit:
		return op.Claude
	case !known:
		return op.Unknown
	default:
		return None
	}
}

// contains は、words が w を持つかを返します。
func contains(words []string, w string) bool {
	for _, x := range words {
		if x == w {
			return true
		}
	}

	return false
}

// Tools は、Claude の deny か ask の行を持つ道具の名前を返します（重複なし、表の順）。
func Tools() []string {
	seen := map[string]bool{}
	var out []string
	for _, op := range ops {
		if c := normalize(op.Claude); c != Deny && c != Ask {
			continue
		}
		for _, t := range op.Pattern[0] {
			if !seen[t] {
				seen[t] = true
				out = append(out, t)
			}
		}
	}

	return out
}

// Contract は、この表の契約の版（settings.json の hook の command が渡す値）を返します。
func Contract() string {
	return ContractVersion(ClaudeInputs{Ops: ops, Asks: askTargets, Unmask: unmaskVars, Hooks: hookTable})
}
