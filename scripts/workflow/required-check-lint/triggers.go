package main

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"scripts/lib/checksdecl"
	"scripts/lib/checktriggers"
	"scripts/lib/lintreport"
	"scripts/lib/xerrors"
)

// generatedTriggers は、検査の宣言から生成した、自身で起動する workflow のファイル名ごとの起動条件と concurrency を返します。
// 作れなければ、宣言のファイルへの違反を返す。1つの workflow を2つの検査が持つことと、検査をまとめる
// workflow の名前を検査が持つことは [sharedWorkflowFindings] が挙げるので、ここでは違反にしない。
func generatedTriggers(in gateInput) (map[string]checktriggers.Regions, []lintreport.Finding) {
	want, err := checktriggers.Render(in.decl, in.branches, checktriggers.Events())
	if err == nil || xerrors.Is(err, checktriggers.ErrShared) {
		return want, nil
	}
	return nil, []lintreport.Finding{{
		File: in.checksPath, Line: 1,
		Message: fmt.Sprintf("検査の workflow の起動条件を作れません: %v", err),
	}}
}

// triggerFindings は、want の各 workflow が在って [generatedFindings] の形であることと、want に無い workflow に印が残って
// おらず、まとめて起動する木の検査が自身の push を持たないことを検査します（ADR-0603 決定19）。
func triggerFindings(in gateInput, want map[string]checktriggers.Regions, docs []wfDoc, failed map[string]bool) []lintreport.Finding {
	var findings []lintreport.Finding
	seen, grouped := map[string]bool{}, map[string]bool{}
	for _, c := range treeChecks(in.decl) {
		grouped[c.Workflow] = checktriggers.GroupWorkflow(c) != ""
	}
	for _, d := range docs {
		base := filepath.Base(d.file)
		w, ok := want[base]
		if !ok {
			if e, pushed := d.event("push"); pushed && grouped[base] {
				findings = append(findings, lintreport.Finding{File: d.file, Line: e.line,
					Message: "push で起動します。この検査は、まとめる workflow が線への push で起動します。検査の起動条件は宣言だけが持ちます"})
			}
			if checktriggers.HasMarker(docSource(d)) {
				findings = append(findings, lintreport.Finding{File: d.file, Line: 1,
					Message: "check-triggers の印がありますが、この workflow の起動条件は宣言から生成されません。印とその間を消します"})
			}
			continue
		}
		seen[base] = true
		findings = append(findings, generatedFindings(d, w)...)
	}
	for _, file := range slices.Sorted(maps.Keys(want)) {
		if !seen[file] && !failed[file] {
			findings = append(findings, lintreport.Finding{File: filepath.Join(in.workflowsDir, file), Line: 1,
				Message: fmt.Sprintf("%s がありません（%s から起動条件を生成する workflow です）", file, in.checksPath)})
		}
	}
	return findings
}

// generatedFindings は、workflow d の印の間が want と字面で一致し、Pull Request で起動するイベントが印の間にだけ在ることを
// 検査します。
func generatedFindings(d wfDoc, want checktriggers.Regions) []lintreport.Finding {
	one := func(line int, format string, args ...any) lintreport.Finding {
		return lintreport.Finding{File: d.file, Line: line, Message: fmt.Sprintf(format, args...)}
	}
	src := docSource(d)
	got, err := checktriggers.Extract(src)
	if err != nil {
		return []lintreport.Finding{one(1, "生成した起動条件を読めません（make check-triggers-apply）: %v", err)}
	}
	begin, end, _, err := checktriggers.OnRegion(src)
	if err != nil {
		return []lintreport.Finding{one(1, "生成した起動条件を読めません（make check-triggers-apply）: %v", err)}
	}
	var findings []lintreport.Finding
	if got != want {
		findings = append(findings, one(begin, "起動条件か concurrency が、検査の宣言から生成したものと違います（make check-triggers-apply）"))
	}
	for _, e := range d.events {
		if slices.Contains(prEvents, e.name) && (e.line <= begin || e.line >= end) {
			findings = append(findings, one(e.line, "%s が check-triggers の印の間（%d-%d 行目）の外にあります。検査の起動条件は宣言だけが持ちます", e.name, begin, end))
		}
	}
	return findings
}

func docSource(d wfDoc) []byte { return []byte(strings.Join(d.lines, "\n")) }

// callable は、定期の検証か、検査をまとめる workflow（[checkGroups]）が呼ぶ検査の workflow のファイル名の集合を返します。
func callable(d checksdecl.Decl) map[string]bool {
	out := map[string]bool{}
	for _, c := range treeChecks(d) {
		out[c.Workflow] = true
	}
	for _, g := range checkGroups(d) {
		for _, c := range g.checks {
			out[c.Workflow] = true
		}
	}
	return out
}
