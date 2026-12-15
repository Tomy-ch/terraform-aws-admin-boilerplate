package main

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// maxPattern は、match の `re:` の式の長さの上限です。
const maxPattern = 256

// elemKind は、match の要素の種類です。
type elemKind int

const (
	elemLiteral elemKind = iota
	elemRegexp
	// elemOne は `*`（ちょうど1要素）、elemMany は `**`（0個以上）。
	elemOne
	elemMany
)

// elem は、解釈した match の1要素です。
type elem struct {
	kind elemKind
	text string
	re   *regexp.Regexp
}

// compiledRule は、照合に使える形にしたルールです。expires を省いたルールの expires は零値。
type compiledRule struct {
	rule
	elems   []elem
	expires time.Time
}

// 照合の判定の出どころ。
const (
	causeRule      = "rule"
	causeBuiltin   = "builtin"
	causeDefault   = "default"
	causePlanWrite = "plan-write"
)

// decision は、1つの argv の照合の結果です。Rule は決めた終端のルールの id（ルールで決めたときだけ）、Counts は
// 終端より前に当たった count のルールの id です。
type decision struct {
	Action string
	Rule   string
	Counts []string
	Cause  string
}

// compileElem は、match の1要素を解釈します。`re:` の式は要素の全体に当て、長さの上限を超えるか解釈できなければ errRegexp です。
func compileElem(s string) (elem, error) {
	switch {
	case s == "*":
		return elem{kind: elemOne, text: s}, nil
	case s == "**":
		return elem{kind: elemMany, text: s}, nil
	case strings.HasPrefix(s, "re:"):
		expr := strings.TrimPrefix(s, "re:")
		if len(expr) > maxPattern {
			return elem{}, xerrors.Wrapf(errRegexp, "式が %d バイトを超えます", maxPattern)
		}
		// 式を単体で解釈してから全体一致の括弧で包む。包んでから解釈すると、`a)|(?:b` のような不正な式が括弧と
		// 相殺して部分一致の式になる。
		if _, err := regexp.Compile(expr); err != nil {
			return elem{}, xerrors.Wrapf(errRegexp, "%q: %v", s, err)
		}
		re, err := regexp.Compile(`^(?:` + expr + `)$`)
		if err != nil {
			return elem{}, xerrors.Wrapf(errRegexp, "%q: %v", s, err)
		}

		return elem{kind: elemRegexp, text: s, re: re}, nil
	default:
		return elem{kind: elemLiteral, text: s}, nil
	}
}

// compileRule は、ルールの match と expires を解釈します。
func compileRule(r rule) (compiledRule, error) {
	cr := compiledRule{rule: r, elems: make([]elem, 0, len(r.Match))}
	for _, m := range r.Match {
		e, err := compileElem(m)
		if err != nil {
			return compiledRule{}, xerrors.Wrapf(err, "%q", r.ID)
		}
		cr.elems = append(cr.elems, e)
	}
	if r.Expires != "" {
		t, err := parseExpires(r.Expires)
		if err != nil {
			return compiledRule{}, xerrors.Wrapf(err, "%q", r.ID)
		}
		cr.expires = t
	}

	return cr, nil
}

// applies は、ルールが段 phase・env・時刻 now の要求に効くかを返します。phase を省いたルールは plan だけに効き、
// expires はその瞬間を含まない。
func (cr compiledRule) applies(phase, env string, now time.Time) bool {
	if effectivePhase(cr.rule) != phase {
		return false
	}
	if cr.Env != nil && !slices.Contains(cr.Env, env) {
		return false
	}

	return cr.expires.IsZero() || now.Before(cr.expires)
}

// effectivePhase は、ルールが効く段を返します。省けば plan です。
func effectivePhase(r rule) string {
	if r.Phase == "" {
		return phasePlan
	}

	return r.Phase
}

// matchElems は、pattern が argv の全体に当たるかを返します。`**` は0個以上の要素に当たり、後戻りで探す。
func matchElems(pattern []elem, argv []string) bool {
	if len(pattern) == 0 {
		return len(argv) == 0
	}

	p := pattern[0]
	if p.kind == elemMany {
		for i := 0; i <= len(argv); i++ {
			if matchElems(pattern[1:], argv[i:]) {
				return true
			}
		}

		return false
	}
	if len(argv) == 0 {
		return false
	}

	var ok bool
	switch p.kind {
	case elemOne:
		ok = true
	case elemRegexp:
		ok = p.re.MatchString(argv[0])
	default:
		ok = p.text == argv[0]
	}

	return ok && matchElems(pattern[1:], argv[1:])
}

// decide は、argv を、組み込みの拒否、上から順のルールの順に照らします（ADR-0606 決定9-11）。count は記録して次へ
// 進み、最初に当たった終端のルールで決め、どれにも当たらなければ拒否する。plan の段では、許したとしても読み取りの
// 閉じた一覧（opCatalog の write でない操作）に無い操作を拒む。
func decide(rules []compiledRule, argv []string, phase, env string, now time.Time) decision {
	if builtinDeny(argv) != nil {
		return decision{Action: actionDeny, Cause: causeBuiltin}
	}

	var counts []string
	for _, r := range rules {
		if !r.applies(phase, env, now) || !matchElems(r.elems, argv) {
			continue
		}
		if r.Action == actionCount {
			counts = append(counts, r.ID)

			continue
		}
		d := decision{Action: r.Action, Rule: r.ID, Counts: counts, Cause: causeRule}
		if phase == phasePlan && d.Action != actionDeny {
			if spec, ok := opCatalog[[2]string{argv[0], argv[1]}]; !ok || spec.write {
				return decision{Action: actionDeny, Rule: r.ID, Counts: counts, Cause: causePlanWrite}
			}
		}

		return d
	}

	return decision{Action: actionDeny, Counts: counts, Cause: causeDefault}
}
