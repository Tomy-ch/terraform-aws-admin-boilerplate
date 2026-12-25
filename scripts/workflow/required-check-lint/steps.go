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
	// prCommentAction は、Pull Request へ結果を書く composite action の uses:。
	prCommentAction = localActionPrefix + "upsert-pr-comment"
	// prEvent は、Pull Request の起動だけで真になる項。
	prEvent = "github.event_name == 'pull_request'"
	// alwaysTerm は、前の step の落ちと取り消しでも step を走らせる項。
	alwaysTerm = "always()"
	// failOnlyRun は、落とすだけの step の run:。
	failOnlyRun = "exit 1"
)

var (
	// outcomeTerm は、前の step の成功を求める項。1つ目の部分一致がその step の id。
	outcomeTerm = regexp.MustCompile(`^steps\.([A-Za-z0-9_-]+)\.outcome == 'success'$`)
	// failTerm は、前の step の出力が success でないことを求める項。出力が空でも真になる。1つ目の部分一致がその step の id。
	failTerm = regexp.MustCompile(`^steps\.([A-Za-z0-9_-]+)\.outputs\.[A-Za-z0-9_-]+ != 'success'$`)
)

// checkSteps は、required の検査1つの workflow の step を照らすのに要る値。
type checkSteps struct {
	// parts は、検査の部分の選びの式（[checksdecl.PartSelection]）の集合。
	parts map[string]bool
	// uploads は、SARIF を送る composite action の集合。
	uploads map[string]bool
	// scanned は、SARIF を送る step の if: を [scanFindings] が照らす検査か。
	scanned bool
}

// checkStepFindings は、required の検査の workflow ごとに、step が検査を飛ばしたまま run を成功させない形であることを検査
// します。gate と線の検証は run の結論だけを読むので、飛んだ検査も、失敗を成功に変えた検査も合格に数える。
//
//   - if: は、許した項（[checkSteps.term]）だけの `&&` の積にする。知らない項と、括弧の外の `||` は落とす
//   - continue-on-error は、Pull Request へ書く step と、SARIF を送る step（[scanFindings] が値を照らす）だけに置ける
//   - steps を持つ job は、検査の本体になりうる step（[checkSteps.job]）を1つ以上持つ
//
// egress が生成した三つ組と、[selectJobFindings] が形を決める選びの job は見ない。run: の中の shell の条件と、composite action
// の中の step も見ない。
func checkStepFindings(in gateInput, byName map[string]wfDoc, failed map[string]bool) []lintreport.Finding {
	tree := map[string]bool{}
	for _, c := range treeChecks(in.decl) {
		tree[c.Name] = true
	}
	var findings []lintreport.Finding
	for _, c := range in.decl.Checks {
		d, ok := byName[c.Workflow]
		if !ok || !c.IsRequired() || failed[c.Workflow] {
			continue
		}
		s := checkSteps{parts: map[string]bool{}, uploads: in.uploadActions.uploads, scanned: tree[c.Name]}
		for _, p := range c.Parts {
			s.parts[checksdecl.PartSelection(c.Name, p.Name)] = true
		}
		for _, j := range d.jobs {
			if len(c.Parts) > 0 && j.id == checksdecl.SelectJob {
				continue
			}
			findings = append(findings, s.job(d, j)...)
		}
	}
	return findings
}

// job は、job j の step を文書の順に検査します。検査の本体になりうる step は、run: を持ち、if: が無いか、always() を持たない
// [termRuns] の項だけの step。always() の step は、前の step が落ちた後の集計と報告に使うので数えない。
func (s checkSteps) job(d wfDoc, j wfJob) []lintreport.Finding {
	var findings []lintreport.Finding
	add := func(line int, format string, args ...any) {
		findings = append(findings, lintreport.Finding{File: d.file, Line: line, Message: fmt.Sprintf("検査の workflow の job `%s` ", j.id) + fmt.Sprintf(format, args...)})
	}
	k, steps := j.get("steps")
	if k == nil {
		return nil
	}
	if steps.Kind != yaml.SequenceNode {
		add(k.Line, "の steps を step の並びとして読めません")
		return findings
	}
	body := false
	ran := map[string]bool{}
	for _, st := range steps.Content[generatedTriple(d, j, steps):] {
		runs, always := s.step(st, ran, add)
		if !runs {
			continue
		}
		_, run := lookup(st, "run")
		body = body || run != nil && !always
		if _, id := lookup(st, "id"); id != nil {
			ran[id.Value] = true
		}
	}
	if !body {
		add(j.line, "に、検査の本体になる step（run: を持ち、起動のイベントや前の step の出力で飛ばない step）がありません。何も検査しないまま成功しえます")
	}
	return findings
}

// step は、step st の continue-on-error と if: を検査し、job が落ちていなければ必ず走る step か（runs）と、前の step が落ちても
// 走る step か（always）を返します。ran は、st より前の、必ず走る step の id。
func (s checkSteps) step(st *yaml.Node, ran map[string]bool, add func(line int, format string, args ...any)) (runs, always bool) {
	uses := stepUses(st)
	upload := uploadsVia(uses, s.uploads)
	tolerated := false
	if k, _ := lookup(st, continueOnErrorKey); k != nil {
		tolerated = true
		if uses != prCommentAction && !upload {
			add(k.Line, "の step が %s を持っています。step が落ちても run が成功し、gate が緑になります。置けるのは、Pull Request へ書く step（%s）と SARIF を送る step だけです", continueOnErrorKey, prCommentAction)
		}
	}
	k, v := lookup(st, "if")
	if k == nil {
		return !tolerated, false
	}
	if upload && s.scanned {
		return false, false
	}
	var terms []string
	ok := v.Kind == yaml.ScalarNode
	if ok {
		terms, ok = topLevelAnd(unwrapExpr(v.Value))
	}
	if !ok {
		add(k.Line, "の step の if: を、項の `&&` の積として読めません。検査が飛んだまま run が成功しえます")
		return false, false
	}
	runs = !tolerated
	for _, t := range terms {
		kind := s.term(t, st, ran)
		if kind == termUnknown {
			add(k.Line, "の step の if: の項 `%s` を、この step には置けません。検査が飛んだまま run が成功しえます", t)
		}
		runs = runs && kind == termRuns
		always = always || t == alwaysTerm
	}
	return runs, always
}

// termKind は、step の if: の項の種類。
type termKind int

const (
	// termUnknown は、その step に許していない項。
	termUnknown termKind = iota
	// termRuns は、偽になるのが、job が既に落ちたか取り消されたか、部分が選ばれなかったときだけの項。
	termRuns
	// termSkips は、起動や前の step の結果で偽になるが、飛んでも検査を欠かない step に限って許す項。
	termSkips
)

// term は、step st の if: の項 t の種類を返します。ran は、st より前の、必ず走る step の id。飛びうる step の outcome を条件に
// すると、その step と一緒に黙って飛ぶので、ran に無い id は許さない。
func (s checkSteps) term(t string, st *yaml.Node, ran map[string]bool) termKind {
	switch t {
	case harden.Guard, alwaysTerm, "!cancelled()":
		return termRuns
	case prEvent:
		if stepUses(st) == prCommentAction {
			return termSkips
		}
		return termUnknown
	// remover:begin
	case "!inputs." + removedtree.Input:
		if stepUses(st) == prCommentAction {
			return termSkips
		}
		return termUnknown
	case "inputs." + removedtree.Input:
		if stepUses(st) == applyRemovalAction {
			return termSkips
		}
		return termUnknown
		// remover:end
	}
	if s.parts[t] {
		return termRuns
	}
	if m := outcomeTerm.FindStringSubmatch(t); m != nil && ran[m[1]] {
		return termRuns
	}
	if m := failTerm.FindStringSubmatch(t); m != nil && ran[m[1]] && failsOnly(st) {
		return termSkips
	}
	return termUnknown
}

// failsOnly は、step が job を落とすだけのものかを返します。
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
