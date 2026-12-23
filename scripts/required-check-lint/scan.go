package main

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
	"terraform-aws-boilerplate/scripts/lib/lintreport"
)

const (
	// uploadSarifAction は、code scanning へ SARIF を送る action（`@` より前）。
	uploadSarifAction = "github/codeql-action/upload-sarif"
	scanPrefix        = "code scanning の既定ブランチの更新: "
)

// eventRefContext は、if: が名指すと、線の検証から呼ばれた run（呼び手の push の値で評価される）で偽になりうる、
// イベントと ref の context。`github[...]` の添字の記法は名前を読めないので、同じく依るものとして扱う。
var eventRefContext = regexp.MustCompile(`(?i)\bgithub\s*(?:\.\s*(?:event_name|event|ref|ref_name|ref_type|head_ref|base_ref)\b|\[)`)

// scanFindings は、code scanning へ SARIF を送る step を持つ workflow ごとに、既定ブランチ（線のどれか）の code scanning が
// 線への push のたびに更新されることを検査します。自身の push が線を path で絞らずに含むか（[pushCoversLines]）、
// line-verify.yaml の job に呼ばれなければならない。呼ばれるなら、呼ぶ job の permissions が `security-events: write` を持ち、
// 送る step とその job の if: がイベントと ref に依らないこと —— 呼ばれた run の github は呼び手の push のものなので、
// どちらかを欠くと、線の検証の run は送らないまま成功する。line-verify.yaml が読めなければ、ほかの検査が違反として
// 返すので何もしない。
func scanFindings(b branchdecl.Branches, workflowsDir string, docs []wfDoc, byName map[string]wfDoc, failed map[string]bool) []lintreport.Finding {
	if failed[lineVerifyFile] {
		return nil
	}
	callers := map[string]wfJob{}
	if lv, ok := byName[lineVerifyFile]; ok {
		for _, j := range lv.jobs {
			if _, u := j.get("uses"); u != nil && u.Kind == yaml.ScalarNode && strings.HasPrefix(u.Value, localWorkflowPrefix) {
				callers[strings.TrimPrefix(u.Value, localWorkflowPrefix)] = j
			}
		}
	}
	lvFile := filepath.Join(workflowsDir, lineVerifyFile)
	prefixes := b.Lines.Prefixes()

	var findings []lintreport.Finding
	for _, d := range docs {
		add := func(file string, line int, format string, args ...any) {
			findings = append(findings, lintreport.Finding{File: file, Line: line, Message: scanPrefix + fmt.Sprintf(format, args...)})
		}
		name := filepath.Base(d.file)
		uploads := 0
		var gated []lintreport.Finding
		for _, j := range d.jobs {
			_, steps := j.get("steps")
			if steps == nil || steps.Kind != yaml.SequenceNode {
				continue
			}
			jobHas := false
			for _, st := range steps.Content {
				_, u := lookup(st, "uses")
				if u == nil || u.Kind != yaml.ScalarNode {
					continue
				}
				action, _, _ := strings.Cut(strings.TrimSpace(u.Value), "@")
				if !strings.EqualFold(action, uploadSarifAction) {
					continue
				}
				uploads++
				jobHas = true
				if k, v := lookup(st, "if"); k != nil && v.Kind == yaml.ScalarNode && eventRefContext.MatchString(v.Value) {
					gated = append(gated, lintreport.Finding{File: d.file, Line: k.Line, Message: scanPrefix + fmt.Sprintf("job `%s` の %s の step の if: がイベントか ref に依ります。%s から呼ばれた run は呼び手の push の値で評価するので、送らないまま成功しえます", j.id, uploadSarifAction, lineVerifyFile)})
				}
			}
			if k, v := j.get("if"); jobHas && k != nil && v.Kind == yaml.ScalarNode && eventRefContext.MatchString(v.Value) {
				gated = append(gated, lintreport.Finding{File: d.file, Line: k.Line, Message: scanPrefix + fmt.Sprintf("%s の step を持つ job `%s` の if: がイベントか ref に依ります。%s から呼ばれた run は呼び手の push の値で評価するので、送らないまま成功しえます", uploadSarifAction, j.id, lineVerifyFile)})
			}
		}
		if uploads == 0 {
			continue
		}
		if len(prefixes) == 0 {
			add(branchdecl.File, 1, "線が宣言に1件もありません。%s が線への push で走るかを検査しないまま通しません", name)
			continue
		}
		caller, called := callers[name]
		if !called {
			if !pushCoversLines(d, prefixes) {
				line := 1
				if e, ok := d.event("push"); ok {
					line = e.line
				}
				add(d.file, line, "%s は %s の step を持ちますが、自身の push が線（%s）を path で絞らずに含まず、%s からも呼ばれません。既定ブランチの code scanning が更新されません", name, uploadSarifAction, strings.Join(lineGlobs(prefixes), "・"), lineVerifyFile)
			}
			continue
		}
		_, perms := caller.get("permissions")
		if _, v := lookup(perms, "security-events"); v == nil || v.Kind != yaml.ScalarNode || strings.TrimSpace(v.Value) != "write" {
			add(lvFile, caller.line, "%s を呼ぶ job `%s` の permissions に `security-events: write` を置いてください。呼ばれた run が code scanning へ送れません", name, caller.id)
		}
		findings = append(findings, gated...)
	}
	return findings
}

// pushCoversLines は、workflow 自身の push が、接頭辞 prefixes の各線（`<接頭辞>**`）へのすべての push で起動するかを返します。
// push の値が空ならすべてのブランチで起動する。`paths`・`paths-ignore`・`branches-ignore` を持つか、`branches` を持たずに
// `tags`・`tags-ignore` を持つか、`branches` に否定の pattern があれば、起動しない push がありうるので false にする。
func pushCoversLines(d wfDoc, prefixes []string) bool {
	e, ok := d.event("push")
	if !ok {
		return false
	}
	if emptyEvent(e.value) {
		return true
	}
	if e.value.Kind != yaml.MappingNode {
		return false
	}
	for _, key := range []string{"paths", "paths-ignore", "branches-ignore"} {
		if k, _ := lookup(e.value, key); k != nil {
			return false
		}
	}
	_, br := lookup(e.value, "branches")
	if br == nil {
		tags, _ := lookup(e.value, "tags")
		tagsIgnore, _ := lookup(e.value, "tags-ignore")
		return tags == nil && tagsIgnore == nil
	}
	if br.Kind != yaml.SequenceNode {
		return false
	}
	patterns := make([]string, 0, len(br.Content))
	for _, p := range br.Content {
		if p.Kind != yaml.ScalarNode || strings.HasPrefix(p.Value, "!") {
			return false
		}
		patterns = append(patterns, p.Value)
	}
	if slices.Contains(patterns, "**") {
		return true
	}
	for _, g := range lineGlobs(prefixes) {
		if !slices.Contains(patterns, g) {
			return false
		}
	}
	return true
}

// lineGlobs は、線の接頭辞 prefixes を、push の branches に置く線の pattern（`<接頭辞>**`）にして返します。
func lineGlobs(prefixes []string) []string {
	out := make([]string, 0, len(prefixes))
	for _, p := range prefixes {
		out = append(out, p+"**")
	}
	return out
}
