package main

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"scripts/lib/harden"
	"scripts/lib/lintreport"
	"scripts/lib/removedtree" // remover:line
)

const (
	// commentJob は、検査の結果を Pull Request へ書くだけの job の ID（ADR-0603 決定17 の例外）。
	commentJob             = "comment"
	prCommentAction        = localActionPrefix + "upsert-pr-comment"
	downloadArtifactAction = "actions/download-artifact"
	pullRequestsScope      = "pull-requests"
)

var commentPerms = map[string]string{"contents": "read", pullRequestsScope: "write"}

// bodyID は、本文の artifact を取る step の artifact-ids の値。捕獲グループは、検査の job の出力への参照。
var bodyID = regexp.MustCompile(`^\$\{\{ (needs\.[A-Za-z0-9_-]+\.outputs\.[A-Za-z0-9_-]+) \}\}$`)

// bodyPath は、本文の展開先。workspace へ展開すると、検査の job が作った file が、この job が書き込みの権限で動かす action を
// 上書きできる。
const bodyPath = "${{ runner.temp }}/comment"

// isCommentJob は、job j が ID commentJob を持ち、[commentJobFindings] の違反が0件かを返します。名前だけでは外さない —— 検査の step を持つ job が、名前だけで skip と失敗の規則を免れる。
func isCommentJob(d wfDoc, j wfJob) bool {
	return j.id == commentJob && len(commentJobFindings(d, j)) == 0
}

// commentJobFindings は、検査の結果を Pull Request へ書くだけの job j の形を検査します。gate は run の結論だけを読むので、
// 飛んでも落ちてもよいのは、検査の step を1つも持てない形の job に限る。
func commentJobFindings(d wfDoc, j wfJob) []lintreport.Finding {
	var findings []lintreport.Finding
	add := commentAdder(d, &findings)
	if !onlyKeys(j.node, "needs", "if", "runs-on", "timeout-minutes", continueOnErrorKey, "permissions", "steps") {
		add(j.line, "に置ける key は needs・if・runs-on・timeout-minutes・%s・permissions・steps だけです", continueOnErrorKey)
	}
	if _, v := j.get("needs"); !needsAllOthers(d, v) {
		add(j.line, "の needs に、ほかの job をすべて1度ずつ並べてください。待たない job の結果は、書く前に空になります")
	}
	want := commentTerms(d)
	if _, v := j.get("if"); !sameTerms(v, want) {
		add(j.line, "の if: は `%s` にします", strings.Join(want, " && "))
	}
	if _, v := j.get(continueOnErrorKey); scalarValue(v) != "true" {
		add(j.line, "に `%s: true` がありません。書き込みの失敗で検査の run が落ちます", continueOnErrorKey)
	}
	if _, v := j.get("permissions"); !scalarMap(v, commentPerms) {
		add(j.line, "の permissions は %s だけにします", joinPairs(commentPerms))
	}
	commentStepFindings(d, j, add)
	return findings
}

func commentAdder(d wfDoc, findings *[]lintreport.Finding) func(line int, format string, args ...any) {
	return func(line int, format string, args ...any) {
		*findings = append(*findings, lintreport.Finding{File: d.file, Line: line, Message: "結果を Pull Request へ書く job `" + commentJob + "` " + fmt.Sprintf(format, args...)})
	}
}

// commentTerms は、workflow d の commentJob の if: が持つ項を返します。needs を持つ job は、待つ job が落ちると飛ぶ。飛んだ検査には
// 書く結果が無いので、その job が飛んでいないことを項に足す。
func commentTerms(d wfDoc) []string {
	terms := []string{alwaysTerm, prEvent}
	for _, j := range d.jobs {
		if k, _ := j.get("needs"); k != nil && j.id != commentJob {
			terms = append(terms, "needs."+j.id+".result != 'skipped'")
		}
	}
	// remover:begin
	if inputFinding(d) == "" {
		terms = append(terms, "!inputs."+removedtree.Input)
	}
	// remover:end
	return terms
}

// sameTerms は、if: の値 v が、want の項をちょうど1度ずつ持つ `&&` の積かを返します。順序は問わない。
func sameTerms(v *yaml.Node, want []string) bool {
	if v == nil {
		return false
	}
	got, ok := ifTerms(v)
	return ok && sameSet(got, want)
}

func sameSet(a, b []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}

// needsAllOthers は、needs の値 v が、workflow d の commentJob のほかの job をちょうど1度ずつ持つかを返します。
func needsAllOthers(d wfDoc, v *yaml.Node) bool {
	if v == nil {
		return false
	}
	got, ok := needsOf(v)
	if !ok || len(got) == 0 {
		return false
	}
	var want []string
	for _, j := range d.jobs {
		if j.id != commentJob {
			want = append(want, j.id)
		}
	}
	return sameSet(got, want)
}

// commentStepFindings は、commentJob j の step が、結果を取って書くだけの action であることを検査します。
func commentStepFindings(d wfDoc, j wfJob, add func(line int, format string, args ...any)) {
	_, steps := j.get("steps")
	if steps == nil || steps.Kind != yaml.SequenceNode {
		add(j.line, "の steps を step の並びとして読めません")
		return
	}
	writes, fetches := false, false
	for _, st := range steps.Content[generatedTriple(d, j, steps):] {
		uses := stepUses(st)
		writes = writes || uses == prCommentAction
		if strings.HasPrefix(uses, downloadArtifactAction+"@") {
			fetches = true
			if bodyRef(st) == "" {
				add(st.Line, "の %s の with: は、artifact-ids（`${{ needs.<job>.outputs.<名前> }}`）・path（`%s`）・merge-multiple: true だけにします", downloadArtifactAction, bodyPath)
			}
		}
		if k, _ := lookup(st, "run"); k != nil || !commentUses(uses) {
			add(st.Line, "に、結果を取って書くほかの step があります。置けるのは、checkout・%s・%s だけです", downloadArtifactAction, prCommentAction)
		}
	}
	if !writes {
		add(j.line, "に、Pull Request へ書く step（%s）がありません", prCommentAction)
	}
	if !fetches {
		add(j.line, "に、本文を取る step（%s）がありません", downloadArtifactAction)
	}
}

// bodyRef は、本文の artifact を取る step st が名指す、検査の job の出力への参照を返します。with: が決まった形でなければ空。
func bodyRef(st *yaml.Node) string {
	_, with := lookup(st, "with")
	_, ids := lookup(with, "artifact-ids")
	m := bodyID.FindStringSubmatch(scalarValue(ids))
	if m == nil || !scalarMap(with, map[string]string{"artifact-ids": m[0], "path": bodyPath, "merge-multiple": "true"}) {
		return ""
	}
	return m[1]
}

func commentUses(uses string) bool {
	return uses == prCommentAction || strings.HasPrefix(uses, checkoutAction+"@") || strings.HasPrefix(uses, downloadArtifactAction+"@")
}

// commentConditions は、commentJob j の step の if: が、[harden.Guard]・always()・検査の部分の選びと、取る step では [bodyRef] が空でない項だけの `&&` の積で
// あることを検査します。ほかの項は、書くはずの結果を黙って落とす。
func (s checkSteps) commentConditions(d wfDoc, j wfJob) []lintreport.Finding {
	var findings []lintreport.Finding
	add := commentAdder(d, &findings)
	_, steps := j.get("steps")
	if steps == nil || steps.Kind != yaml.SequenceNode {
		return nil
	}
	for _, st := range steps.Content[generatedTriple(d, j, steps):] {
		k, v := lookup(st, "if")
		if k == nil {
			continue
		}
		terms, ok := ifTerms(v)
		if !ok {
			add(k.Line, "の step の if: を、項の `&&` の積として読めません")
			continue
		}
		ref := bodyRef(st)
		for _, t := range terms {
			if t != harden.Guard && t != alwaysTerm && !s.parts[t] && (ref == "" || t != ref+" != ''") {
				add(k.Line, "の step の if: に、項 `%s` を置けません。書くはずの結果が黙って落ちます", t)
			}
		}
	}
	return findings
}

// comments は、検査の workflow d の commentJob の形と、ほかの job が書き込みの権限（[writeGrantFindings]）も
// prCommentAction の step も持たないことを検査します。
func (s checkSteps) comments(d wfDoc) []lintreport.Finding {
	findings := writeGrantFindings(d)
	for _, j := range d.jobs {
		if j.id == commentJob {
			findings = append(findings, commentJobFindings(d, j)...)
			findings = append(findings, s.commentConditions(d, j)...)
			continue
		}
		findings = append(findings, s.callGrantFindings(d, j)...)
		_, steps := j.get("steps")
		if steps == nil || steps.Kind != yaml.SequenceNode {
			continue
		}
		for _, st := range steps.Content {
			if stepUses(st) == prCommentAction {
				findings = append(findings, lintreport.Finding{File: d.file, Line: st.Line, Message: fmt.Sprintf("検査の workflow の job `%s` の step が Pull Request へ書きます。書く step は job `%s` だけに置きます", j.id, commentJob)})
			}
		}
	}
	return findings
}

// callGrantFindings は、reusable workflow を呼ぶ job j が、Pull Request へ書く権限を宣言の検査の workflow にだけ渡すことを検査します。
func (s checkSteps) callGrantFindings(d wfDoc, j wfJob) []lintreport.Finding {
	k, v := j.get("uses")
	_, perms := j.get("permissions")
	if k == nil || perms == nil || !grantsPullRequestsWrite(perms) {
		return nil
	}
	if name, ok := localWorkflow(j); ok && s.checked[name] {
		return nil
	}
	return []lintreport.Finding{{File: d.file, Line: k.Line, Message: fmt.Sprintf("検査の workflow の job `%s` が、宣言の検査でない reusable workflow `%s` へ `%s: write` を渡します。渡した先の job は、だれも照らしません", j.id, scalarValue(v), pullRequestsScope)}}
}

// writeGrantFindings は、検査の workflow d で、commentJob のほかに Pull Request へ書ける権限を持つ所が無いことを検査します。reusable
// workflow を呼ぶ job は [checkSteps.callGrantFindings] が見る。理由は .github/workflows/README.md の「検査の workflow」が持つ。
func writeGrantFindings(d wfDoc) []lintreport.Finding {
	var findings []lintreport.Finding
	add := func(k *yaml.Node, where string) {
		findings = append(findings, lintreport.Finding{
			File: d.file, Line: k.Line,
			Message: fmt.Sprintf("検査の workflow の%sが `%s: write` を持っています。Pull Request へ書く権限は job `%s` だけに置きます", where, pullRequestsScope, commentJob),
		})
	}
	if k, v := lookup(d.root, "permissions"); k != nil && grantsPullRequestsWrite(v) {
		add(k, "最上位の permissions ")
	}
	for _, j := range d.jobs {
		calls, _ := j.get("uses")
		if k, v := j.get("permissions"); k != nil && calls == nil && j.id != commentJob && grantsPullRequestsWrite(v) {
			add(k, " job `"+j.id+"` ")
		}
	}
	return findings
}

// grantsPullRequestsWrite は、permissions の値 v が `pull-requests: write` を与えるかを返します。
func grantsPullRequestsWrite(v *yaml.Node) bool {
	if v.Kind == yaml.ScalarNode {
		return strings.TrimSpace(v.Value) == "write-all"
	}
	_, scope := lookup(v, pullRequestsScope)
	return strings.TrimSpace(cmp.Or(scalarValue(scope), "none")) == "write"
}
