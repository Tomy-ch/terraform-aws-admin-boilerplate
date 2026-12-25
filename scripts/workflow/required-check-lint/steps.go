package main

import (
	"fmt"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"scripts/lib/checksdecl"
	"scripts/lib/harden"
	"scripts/lib/lintreport"
	"scripts/lib/removedtree" // remover:line
)

const (
	prEvent = "github.event_name == 'pull_request'"
	// alwaysTerm は、前の step の落ちと取り消しでも step を走らせる項。
	alwaysTerm  = "always()"
	failOnlyRun = "exit 1"
)

var (
	// outcomeTerm の1つ目の部分一致は、参照先の step の id。
	outcomeTerm = regexp.MustCompile(`^steps\.([A-Za-z0-9_-]+)\.outcome == 'success'$`)
	// failTerm の項は、参照先の出力が空でも真になる。1つ目の部分一致は、参照先の step の id。
	failTerm = regexp.MustCompile(`^steps\.([A-Za-z0-9_-]+)\.outputs\.[A-Za-z0-9_-]+ != 'success'$`)
)

type checkSteps struct {
	// parts は、検査の部分の選びの式（[checksdecl.PartSelection]）の集合。
	parts   map[string]bool
	uploads map[string]bool
	// required は、required の検査の workflow の集合。
	required map[string]bool
	// scanned は、SARIF を送る step の if: を [scanFindings] が照らす検査か。
	scanned bool
}

// checkStepFindings は、required の検査の workflow ごとに、step が検査を飛ばしたまま run を成功させない形であることを検査
// します。gate と線の検証は run の結論だけを読むので、飛んだ検査も、失敗を成功に変えた検査も合格に数える。
//
//   - if: は、許した項（[checkSteps.term]）だけの `&&` の積にする。知らない項と、括弧の外の `||` は落とす
//   - continue-on-error は、upload-sarif を直接使う step（[scanFindings] が値を照らす）だけに置ける。composite action に
//     置くと、その中のほかの step の失敗も隠す
//   - steps を持つ job は、検査の本体になりうる step（[checkSteps.step]）を1つ以上持つ
//   - reusable workflow を呼ぶ job は、required の検査の workflow だけを呼ぶ。ほかの workflow の step は、だれも照らさない
//
// ID が commentJob の job は、この規則の代わりに [commentJobFindings] と [checkSteps.commentConditions] が見る。
// ほかの job が Pull Request へ書けないことは [writeGrantFindings] が見る。
//
// egress が生成した三つ組と、[selectJobFindings] が形を決める選びの job は見ない。run: の中の shell の条件と、composite action
// の中の step も見ない。
func checkStepFindings(in gateInput, byName map[string]wfDoc, failed map[string]bool) []lintreport.Finding {
	tree := map[string]bool{}
	for _, c := range treeChecks(in.decl) {
		tree[c.Name] = true
	}
	required := map[string]bool{}
	for _, c := range in.decl.Checks {
		required[c.Workflow] = required[c.Workflow] || c.IsRequired()
	}
	var findings []lintreport.Finding
	for _, c := range in.decl.Checks {
		d, ok := byName[c.Workflow]
		if !ok || !c.IsRequired() || failed[c.Workflow] {
			continue
		}
		s := checkSteps{parts: map[string]bool{}, uploads: in.uploadActions.uploads, required: required, scanned: tree[c.Name]}
		for _, p := range c.Parts {
			s.parts[checksdecl.PartSelection(c.Name, p.Name)] = true
		}
		findings = append(findings, writeGrantFindings(d)...)
		findings = append(findings, s.jobs(d)...)
	}
	return findings
}

// jobs は、検査の workflow d の job を、job の役ごとの規則で検査します。部分を持つ検査の選びの job は見ない。
func (s checkSteps) jobs(d wfDoc) []lintreport.Finding {
	var findings []lintreport.Finding
	for _, j := range d.jobs {
		switch {
		case len(s.parts) > 0 && j.id == checksdecl.SelectJob:
		case j.id == commentJob:
			findings = append(findings, commentJobFindings(d, j)...)
			findings = append(findings, s.commentConditions(d, j)...)
		default:
			findings = append(findings, s.job(d, j)...)
		}
	}
	return findings
}

// job は、job j の step を文書の順に、reusable workflow を呼ぶ job なら呼ぶ先を検査します。
func (s checkSteps) job(d wfDoc, j wfJob) []lintreport.Finding {
	var findings []lintreport.Finding
	add := func(line int, format string, args ...any) {
		findings = append(findings, lintreport.Finding{File: d.file, Line: line, Message: fmt.Sprintf("検査の workflow の job `%s` ", j.id) + fmt.Sprintf(format, args...)})
	}
	if k, v := j.get("uses"); k != nil {
		if name, ok := localWorkflow(j); !ok || !s.required[name] {
			add(k.Line, "が、required の検査でない reusable workflow `%s` を呼びます。その中の step が検査を飛ばしても、run は成功します", scalarValue(v))
		}
	}
	k, steps := j.get("steps")
	if k == nil {
		return findings
	}
	if steps.Kind != yaml.SequenceNode {
		add(k.Line, "の steps を step の並びとして読めません")
		return findings
	}
	body := false
	ran := map[string]bool{}
	for _, st := range steps.Content[generatedTriple(d, j, steps):] {
		runs, isBody := s.step(st, ran, add)
		body = body || isBody
		if _, id := lookup(st, "id"); runs && id != nil {
			ran[id.Value] = true
		}
	}
	if !body {
		add(j.line, "に、検査の本体になる step（run: を持ち、起動のイベントや前の step の出力で飛ばない step）がありません。何も検査しないまま成功しえます")
	}
	return findings
}

// step は、step st の continue-on-error と if: を検査し、次の2つを返します。どちらも、continue-on-error を持つ step では偽。
// ran は、st より前の、runs が真の step の id。
//
//   - runs: if: が無いか、[termRuns] の項だけの step
//   - body: 検査の本体になりうる step。run: を持ち、if: が無いか、always() を除く [termRuns] と [termPart] の項だけの step。
//     always() の step は、前の step が落ちた後の集計と報告に使うので数えない
func (s checkSteps) step(st *yaml.Node, ran map[string]bool, add func(line int, format string, args ...any)) (runs, body bool) {
	uses := stepUses(st)
	upload := uploadsVia(uses, s.uploads)
	tolerated := false
	if k, _ := lookup(st, continueOnErrorKey); k != nil {
		tolerated = true
		if !uploadsVia(uses, nil) {
			add(k.Line, "の step が %s を持っています。step が落ちても run が成功し、gate が緑になります。置けるのは、upload-sarif を直接使う step だけです", continueOnErrorKey)
		}
	}
	if uses == prCommentAction {
		add(st.Line, "の step が Pull Request へ書きます。書く step は job `%s` だけに置きます", commentJob)
	}
	_, run := lookup(st, "run")
	runs, body = !tolerated, !tolerated && run != nil
	k, v := lookup(st, "if")
	if k == nil {
		return runs, body
	}
	if upload && s.scanned {
		return false, false
	}
	terms, ok := ifTerms(v)
	if !ok {
		add(k.Line, "の step の if: を、項の `&&` の積として読めません。検査が飛んだまま run が成功しえます")
		return false, false
	}
	for _, t := range terms {
		kind := s.term(t, st, ran)
		if kind == termUnknown {
			add(k.Line, "の step の if: の項 `%s` を、この step には置けません。検査が飛んだまま run が成功しえます", t)
		}
		runs = runs && kind == termRuns
		body = body && t != alwaysTerm && (kind == termRuns || kind == termPart)
	}
	return runs, body
}

type termKind int

const (
	termUnknown termKind = iota
	// termRuns は、偽になるのが、job が既に落ちたか取り消されたときだけの項。
	termRuns
	// termPart は、その検査の部分の選び。選ばれなければ飛ぶので、後ろの step が成功を求める先にはできない。
	termPart
	// termSkips は、起動や前の step の結果で偽になるが、飛んでも検査を欠かない step に限って許す項。
	termSkips
)

// term は、step st の if: の項 t の種類を返します。ran は、st より前の、runs が真の step の id。飛びうる step の outcome を条件に
// すると、その step と一緒に黙って飛ぶので、ran に無い id は許さない。
func (s checkSteps) term(t string, st *yaml.Node, ran map[string]bool) termKind {
	switch t {
	case harden.Guard, alwaysTerm, "!cancelled()":
		return termRuns
	// remover:begin
	case "inputs." + removedtree.Input:
		if stepUses(st) == applyRemovalAction {
			return termSkips
		}
		return termUnknown
		// remover:end
	}
	if s.parts[t] {
		return termPart
	}
	if m := outcomeTerm.FindStringSubmatch(t); m != nil && ran[m[1]] {
		return termRuns
	}
	if m := failTerm.FindStringSubmatch(t); m != nil && ran[m[1]] && failsOnly(st) {
		return termSkips
	}
	return termUnknown
}

// ifTerms は、if: の値 v を項に分けます。スカラーでないか、項の `&&` の積として読めなければ偽を返す。
func ifTerms(v *yaml.Node) ([]string, bool) {
	if v.Kind != yaml.ScalarNode {
		return nil, false
	}
	return topLevelAnd(unwrapExpr(v.Value))
}

// stepUses は、step の uses: の値を返します。無ければ空。
func stepUses(st *yaml.Node) string {
	if st.Kind != yaml.MappingNode {
		return ""
	}
	if _, v := lookup(st, "uses"); v != nil && v.Kind == yaml.ScalarNode {
		return v.Value
	}
	return ""
}

// failsOnly は、step の run: が、前後の空白を除いて `exit 1` だけかを返します。
func failsOnly(st *yaml.Node) bool {
	_, run := lookup(st, "run")
	return run != nil && run.Kind == yaml.ScalarNode && strings.TrimSpace(run.Value) == failOnlyRun
}

// topLevelAnd は、式 expr を括弧の外の `&&` で分けた項を、前後の空白を除いて返します。括弧の外に `||` があれば偽を返す。
// 引用符の中は見ない。
func topLevelAnd(expr string) ([]string, bool) {
	var terms []string
	depth, start := 0, 0
	inQuote := false
	for i := 0; i < len(expr); i++ {
		switch c := expr[i]; {
		case c == '\'':
			inQuote = !inQuote
		case inQuote:
		case c == '(':
			depth++
		case c == ')':
			depth--
		case depth == 0 && strings.HasPrefix(expr[i:], "||"):
			return nil, false
		case depth == 0 && strings.HasPrefix(expr[i:], "&&"):
			terms = append(terms, strings.TrimSpace(expr[start:i]))
			start = i + 2
			i++
		}
	}
	return append(terms, strings.TrimSpace(expr[start:])), true
}
