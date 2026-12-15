package main

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

var (
	idPattern      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	envPattern     = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	expiresPattern = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z$`)
)

// witnessAny は、重なりの反例の argv で、両方が `*` の位置に置く値です。
const witnessAny = "x"

// finding は、検査の1件です。rule は名指すルールの id（ファイル全体の件は version）、err はセンチネルを包む。
type finding struct {
	rule string
	err  error
}

// canary は、落ちるべき入力の組です。decode は読みが errShape で拒むべき文書、doc は読めて検査が want の
// センチネルをすべて挙げるべき文書、empty は errNoRules で拒むべき文書です。
type canary struct {
	decode []string
	doc    string
	empty  string
	want   []error
}

// builtinCanary は、check が本検査の前に当てる canary です（ADR-0702 決定25）。
var builtinCanary = canary{
	decode: []string{
		`{"version":1,"version":1,"rules":[]}`,
		`{"version":1,"rules":[{"id":"a","id":"b","match":["kms","describe-key"],"action":"deny","reason":"r"}]}`,
		`{"version":1,"rules":[],"extra":true}`,
		`{"version":1,"rules":[{"id":"a","match":["kms","describe-key"],"action":"deny"}]}`,
		`{"version":1,"rules":[`,
	},
	doc: `{"version":1,"rules":[
{"id":"Bad_ID","match":["kms","describe-key","--key-id","*"],"action":"allow","reason":"r"},
{"id":"empty-reason","match":["kms","describe-key","--key-id","k"],"action":"allow","reason":" "},
{"id":"expired","match":["kms","describe-key","--key-id","k"],"action":"allow","reason":"r","expires":"2000-01-01T00:00:00Z"},
{"id":"bad-regexp","match":["kms","describe-key","--key-id","re:("],"action":"allow","reason":"r"},
{"id":"many-in-allow","match":["kms","describe-key","**"],"action":"allow","reason":"r"},
{"id":"builtin","match":["ssm","send-command","**"],"action":"deny","reason":"r"},
{"id":"allow-any-key","match":["kms","schedule-key-deletion","--key-id","*","--pending-window-in-days","7"],"action":"allow","phase":"apply","reason":"r"},
{"id":"approve-one-key","match":["kms","schedule-key-deletion","--key-id","k","--pending-window-in-days","*"],"action":"approve","phase":"apply","reason":"r"},
{"id":"write-in-plan","match":["sns","delete-topic","--topic-arn","*"],"action":"allow","reason":"r"},
{"id":"dead","match":["kms","schedule-key-deletion","--key-id","k","--pending-window-in-days","7"],"action":"approve","phase":"apply","reason":"r"}
]}`,
	empty: `{"version":1,"rules":[]}`,
	want:  []error{errShape, errReason, errExpired, errRegexp, errMatchForm, errBuiltin, errPhase, errOverlap, errDeadRule},
}

// runCheck は、canary を当て、落ちたときだけ path（相対なら workdir から）の制御ファイルを検査します。違反があれば
// errViolation です。
func runCheck(workdir, path string, out io.Writer, now time.Time, cn canary) error {
	if err := cn.run(now); err != nil {
		return err
	}
	fmt.Fprintln(out, "✅ canary: 落ちるべき制御ファイルをすべて落としました")

	file := path
	if !filepath.IsAbs(file) {
		file = filepath.Join(workdir, file)
	}
	c, err := readControl(file)
	if err != nil {
		return xerrors.Wrapf(err, "%s", path)
	}
	findings, warnings, err := checkControl(c, now)
	if err != nil {
		return xerrors.Wrapf(err, "%s", path)
	}

	for _, w := range warnings {
		fmt.Fprintf(out, "⚠️ %q: %s\n", w.rule, oneLine(w.err.Error()))
	}
	for _, f := range findings {
		fmt.Fprintf(out, "❌ %q: %s\n", f.rule, oneLine(f.err.Error()))
	}
	if len(findings) > 0 {
		return xerrors.Wrapf(errViolation, "%s: %d 件", path, len(findings))
	}
	fmt.Fprintf(out, "✅ %s: ルール %d 件を検査しました\n", oneLine(path), len(c.Rules))

	return nil
}

// run は、canary の各入力が落ちることを確かめます。どれかが落ちなければ errCanary です。
func (cn canary) run(now time.Time) error {
	for _, doc := range cn.decode {
		if _, err := decodeControl([]byte(doc)); !xerrors.Is(err, errShape) {
			return xerrors.Wrapf(errCanary, "読みが拒まない: %s", doc)
		}
	}

	empty, err := decodeControl([]byte(cn.empty))
	if err != nil {
		return xerrors.Wrapf(errCanary, "ルール0件の文書を読めない: %v", err)
	}
	if _, _, err := checkControl(empty, now); !xerrors.Is(err, errNoRules) {
		return xerrors.Wrap(errCanary, "ルール0件を拒まない")
	}

	c, err := decodeControl([]byte(cn.doc))
	if err != nil {
		return xerrors.Wrapf(errCanary, "検査の文書を読めない: %v", err)
	}
	findings, _, err := checkControl(c, now)
	if err != nil {
		return xerrors.Wrapf(errCanary, "%v", err)
	}
	for _, want := range cn.want {
		if !slices.ContainsFunc(findings, func(f finding) bool { return xerrors.Is(f.err, want) }) {
			return xerrors.Wrapf(errCanary, "「%v」を挙げない", want)
		}
	}

	return nil
}

// checkControl は、制御ファイルの静的な検査（ADR-0606 決定9-11 の検証方法）を掛け、違反と警告を返します。
// ルールが0件なら errNoRules を返す（ADR-0702 決定13）。順序の検査（死んだルール・重なり・count）は、それ自身に
// 違反の無いルールだけで行う。
func checkControl(c control, now time.Time) (findings, warnings []finding, err error) {
	if len(c.Rules) == 0 {
		return nil, nil, errNoRules
	}
	if c.Version != controlVersion {
		findings = append(findings, finding{"version", xerrors.Wrapf(errShape, "version %d は %d ではありません", c.Version, controlVersion)})
	}

	ids := map[string]bool{}
	var clean []compiledRule
	for _, r := range c.Rules {
		fs := checkRule(r, now)
		if ids[r.ID] {
			fs = append(fs, finding{r.ID, xerrors.Wrap(errShape, "id が重複しています")})
		}
		ids[r.ID] = true
		findings = append(findings, fs...)
		if len(fs) == 0 {
			cr, _ := compileRule(r)
			clean = append(clean, cr)
		}
	}

	f, w := checkOrder(clean)

	return append(findings, f...), w, nil
}

// checkRule は、1つのルールの項目と match の形を検査します。
func checkRule(r rule, now time.Time) []finding {
	var fs []finding
	add := func(err error) { fs = append(fs, finding{r.ID, err}) }

	if !idPattern.MatchString(r.ID) {
		add(xerrors.Wrap(errShape, "id は英小文字・数字・ハイフンです"))
	}
	if !slices.Contains([]string{actionAllow, actionDeny, actionApprove, actionCount}, r.Action) {
		add(xerrors.Wrapf(errShape, "action %q は allow・deny・approve・count のどれでもありません", r.Action))
	}
	if !slices.Contains([]string{"", phasePlan, phaseApply}, r.Phase) {
		add(xerrors.Wrapf(errShape, "phase %q は plan か apply ではありません", r.Phase))
	}
	if r.Env != nil && len(r.Env) == 0 {
		add(xerrors.Wrap(errShape, "env が空の配列です"))
	}
	for _, e := range r.Env {
		if !envPattern.MatchString(e) {
			add(xerrors.Wrapf(errShape, "env の名前 %q の形が誤っています", e))
		}
	}
	if r.Expires != "" {
		t, err := parseExpires(r.Expires)
		switch {
		case err != nil:
			add(err)
		case !now.Before(t):
			add(xerrors.Wrapf(errExpired, "%q", r.Expires))
		}
	}
	if strings.TrimSpace(r.Reason) == "" {
		add(errReason)
	}

	return append(fs, checkMatch(r)...)
}

// checkMatch は、match の形（ADR-0606 決定10）と、組み込みの拒否に当たる literal を検査します。
func checkMatch(r rule) []finding {
	var fs []finding
	add := func(err error) { fs = append(fs, finding{r.ID, err}) }

	if len(r.Match) < 2 {
		add(xerrors.Wrap(errMatchForm, "match はサービスと操作の2要素以上です"))

		return fs
	}

	elems := make([]elem, 0, len(r.Match))
	for _, m := range r.Match {
		e, err := compileElem(m)
		if err != nil {
			add(err)

			continue
		}
		elems = append(elems, e)
	}
	if len(elems) != len(r.Match) {
		return fs
	}

	for _, e := range elems[:2] {
		if e.kind != elemLiteral && (e.kind != elemRegexp || r.Action != actionDeny) {
			add(xerrors.Wrapf(errMatchForm, "先頭の2要素 %q は literal です（deny の re: を除く）", e.text))
		}
	}
	if slices.ContainsFunc(elems, func(e elem) bool { return e.kind == elemMany }) && r.Action != actionDeny && r.Action != actionCount {
		add(xerrors.Wrap(errMatchForm, "** は deny と count だけで使えます"))
	}
	if r.Action == actionDeny && elems[len(elems)-1].kind != elemMany {
		add(xerrors.Wrap(errMatchForm, "deny の match は ** で終わります（option を足した argv で拒否を迂回させないため）"))
	}
	if (r.Action == actionAllow || r.Action == actionApprove) && elems[0].kind == elemLiteral && elems[1].kind == elemLiteral && r.Phase != phaseApply {
		if spec, ok := opCatalog[[2]string{elems[0].text, elems[1].text}]; !ok || spec.write {
			add(xerrors.Wrap(errPhase, "書き込みか、読み取りの一覧に無い操作を許すルールは phase: apply を明示します"))
		}
	}

	if elems[0].kind == elemLiteral && elems[1].kind == elemLiteral {
		if err := builtinOperation(elems[0].text, elems[1].text); err != nil {
			add(err)
		}
	}
	for _, e := range elems {
		if e.kind != elemLiteral {
			continue
		}
		if err := builtinElement(e.text); err != nil {
			add(err)
		}
	}

	return fs
}

// parseExpires は、expires を読みます。`Z` で終わる秒までの RFC 3339 の UTC の瞬間でなければ errShape です。
func parseExpires(s string) (time.Time, error) {
	if !expiresPattern.MatchString(s) {
		return time.Time{}, xerrors.Wrapf(errShape, "expires %q は Z で終わる RFC 3339 の UTC の瞬間ではありません", s)
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, xerrors.Wrapf(errShape, "expires %q: %v", s, err)
	}

	return t, nil
}

// checkOrder は、ルールの並びを検査します。上の終端のルール（env の違う複数のルールの和を含む）に覆われる死んだ
// ルールと、上の allow と重ならないことを示せない下の approve を違反にし（反例の argv を組めれば添える）、後に argv
// の範囲の重なりうる終端のルールを持たない count を警告にする。
func checkOrder(rules []compiledRule) (findings, warnings []finding) {
	for j, b := range rules {
		if by := coveredBy(rules[:j], b); by != nil {
			findings = append(findings, finding{b.ID, xerrors.Wrapf(errDeadRule, "%q が先に当たります", by)})

			continue
		}

		if b.Action == actionApprove {
			for _, a := range rules[:j] {
				if a.Action != actionAllow || !scopeIntersects(a, b) || provablyDisjoint(a.elems, b.elems) {
					continue
				}
				if witness, ok := overlapWitness(a.elems, b.elems); ok {
					w, _ := json.Marshal(witness)
					findings = append(findings, finding{b.ID, xerrors.Wrapf(errOverlap, "上の allow %q と両方が当たる argv %s", a.ID, w)})

					continue
				}
				findings = append(findings, finding{b.ID, xerrors.Wrapf(errOverlap, "上の allow %q と重ならないことを示せません", a.ID)})
			}
		}

		if b.Action == actionCount && !slices.ContainsFunc(rules[j+1:], func(c compiledRule) bool {
			return c.Action != actionCount && scopeIntersects(b, c) && !provablyDisjoint(b.elems, c.elems)
		}) {
			warnings = append(warnings, finding{b.ID, errCountTail})
		}
	}

	return findings, warnings
}

// coveredBy は、b の当たるすべての要求に、earlier の終端のルールのどれかが先に当たると決められるとき、その id を
// 返します。決められなければ nil です。b が env を持てば、b を覆う env の違う複数のルールの env の和でも決める。
func coveredBy(earlier []compiledRule, b compiledRule) []string {
	var ids, union []string
	for _, a := range earlier {
		if a.Action == actionCount || !scopeCovers(a, b) || !covers(a.elems, b.elems) {
			continue
		}
		if a.Env == nil {
			return []string{a.ID}
		}
		ids = append(ids, a.ID)
		union = append(union, a.Env...)
	}
	if b.Env == nil || len(ids) == 0 || slices.ContainsFunc(b.Env, func(e string) bool { return !slices.Contains(union, e) }) {
		return nil
	}

	return ids
}

// scopeCovers は、a の phase と expires が、b の効くすべての要求で a も効く形かを返します。env は呼び手が扱う。
func scopeCovers(a, b compiledRule) bool {
	if effectivePhase(a.rule) != effectivePhase(b.rule) {
		return false
	}

	return a.expires.IsZero() || (!b.expires.IsZero() && !a.expires.Before(b.expires))
}

// scopeIntersects は、a と b の両方が効く要求が在りうるかを返します（expires はどちらも過ぎていないものとする）。
func scopeIntersects(a, b compiledRule) bool {
	if effectivePhase(a.rule) != effectivePhase(b.rule) {
		return false
	}

	return a.Env == nil || b.Env == nil || slices.ContainsFunc(b.Env, func(e string) bool { return slices.Contains(a.Env, e) })
}

// provablyDisjoint は、a と b の両方に当たる argv が無いと示せるときだけ true を返します。示す手は、`**` より前の
// 同じ位置の literal どうしの違いと、literal に当たらない `re:` と、`**` を持たない2つの長さの違いだけです。
func provablyDisjoint(a, b []elem) bool {
	isMany := func(e elem) bool { return e.kind == elemMany }
	for i := 0; i < len(a) && i < len(b); i++ {
		x, y := a[i], b[i]
		if isMany(x) || isMany(y) {
			return false
		}
		if y.kind == elemLiteral {
			x, y = y, x
		}
		if x.kind == elemLiteral && ((y.kind == elemLiteral && x.text != y.text) || (y.kind == elemRegexp && !y.re.MatchString(x.text))) {
			return true
		}
	}

	return len(a) != len(b) && !slices.ContainsFunc(a, isMany) && !slices.ContainsFunc(b, isMany)
}

// covers は、b が当たるすべての argv に a が当たると決められるときだけ true を返します。`re:` どうしと、a の
// 1要素で b の `**` を覆う組は決めない（false）。
func covers(a, b []elem) bool {
	switch {
	case len(a) == 0:
		return len(b) == 0
	case a[0].kind == elemMany:
		return covers(a[1:], b) || (len(b) > 0 && covers(a, b[1:]))
	case len(b) == 0:
		return false
	}

	return elemCovers(a[0], b[0]) && covers(a[1:], b[1:])
}

// elemCovers は、b が当たるすべての要素に a が当たると決められるかを返します（a は `**` でない）。
func elemCovers(a, b elem) bool {
	switch a.kind {
	case elemOne:
		return b.kind != elemMany
	case elemRegexp:
		return (b.kind == elemLiteral && a.re.MatchString(b.text)) || (b.kind == elemRegexp && a.text == b.text)
	case elemLiteral:
		return b.kind == elemLiteral && a.text == b.text
	}

	return false
}

// overlapWitness は、a と b の両方が当たる argv を literal と `*` から組みます。組めなければ（`**`・長さの違い・
// `re:` と literal でない要素の組・当たらない組）false です。重ならないことの証明は provablyDisjoint が持つ。
func overlapWitness(a, b []elem) ([]string, bool) {
	if len(a) != len(b) {
		return nil, false
	}

	witness := make([]string, len(a))
	for i := range a {
		x, y := a[i], b[i]
		if y.kind == elemLiteral {
			x, y = y, x
		}
		switch {
		case x.kind == elemLiteral && (y.kind == elemOne || (y.kind == elemLiteral && x.text == y.text) || (y.kind == elemRegexp && y.re.MatchString(x.text))):
			witness[i] = x.text
		case x.kind == elemOne && y.kind == elemOne:
			witness[i] = witnessAny
		default:
			return nil, false
		}
	}

	return witness, true
}

// oneLine は、s の改行・制御文字・表示できない文字を Go のエスケープにした1行を返します。入力に由来する値を CI の
// ログへ出すとき、改行の後ろを workflow command として読ませない。
func oneLine(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsPrint(r) {
			b.WriteRune(r)

			continue
		}
		q := strconv.QuoteRune(r)
		b.WriteString(q[1 : len(q)-1])
	}

	return b.String()
}
