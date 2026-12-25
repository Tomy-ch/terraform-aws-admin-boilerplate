package main

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"scripts/lib/gomodules"
	"scripts/lib/lintreport"
)

// pollSpec は、検査の run を問い合わせて判定する workflow の形（ADR-0603 決定17-19）。
type pollSpec struct {
	// job は、判定の job の id。workflow はこの job だけを持つ。
	job string
	// event は、workflow を起動するただ1つのイベント。
	event string
	// run と env は、判定の step の run: と env の全体。
	run string
	env map[string]string
	// id と conds は、判定の step の id と、if: に置ける字面。id が空なら、どちらも置けない。
	id    string
	conds []string
	// ref は、checkout する commit。gate は base を取る —— Pull Request の木を checkout すると、判定のコードを Pull Request が
	// 替えられる。空なら ref を置けない。
	ref string
	// group は、workflow の concurrency の group。
	group string
	// perms は、判定の job の permissions の全体。
	perms map[string]string
}

// gatePoll は、gate の workflow の形。pull_request_target の github.sha と github.ref は default branch のものなので、
// base の commit と Pull Request の番号は event から取る。
var gatePoll = pollSpec{
	job:   gateJob,
	event: "pull_request_target",
	run:   "make ci-gate-poll RUNNER_MODE=host",
	env: envOfLines([]string{
		"BASE_SHA: " + sourceBaseRef,
		"HEAD_SHA: ${{ github.event.pull_request.head.sha }}",
		"BASE_REF: ${{ github.base_ref }}",
		"GITHUB_TOKEN: ${{ github.token }}",
		"PR_NUMBER: ${{ github.event.pull_request.number }}",
	}),
	ref:   sourceBaseRef,
	group: "pr-gate-${{ github.event.pull_request.number }}",
	perms: map[string]string{"actions": "read", "contents": "read", "pull-requests": "read"},
}

// pollMinutes は、問い合わせの時間切れ（ADR-0603 決定18）。判定の job の timeout-minutes はこれより長くする —— 先に job が
// 打ち切られると、未着と未完の検査を名指せない。
const pollMinutes = 60

// 判定の step より前に置ける step の uses:（`@` より前）。
const (
	setupGoAction      = "actions/setup-go"
	fetchModulesAction = localActionPrefix + "go-modules"
)

// pollGateFindings は、gate の workflow が在り、[gatePoll] の形で、base の付け替えでも走り直す（[baseTypes]）ことを検査します。
func pollGateFindings(in gateInput, byName map[string]wfDoc, failed map[string]bool) []lintreport.Finding {
	d, ok := byName[prGateFile]
	switch {
	case failed[prGateFile]:
		return nil
	case !ok:
		return []lintreport.Finding{{
			File: filepath.Join(in.workflowsDir, prGateFile), Line: 1,
			Message: fmt.Sprintf("%s がありません（%s の検査の結果を判定する workflow です）", prGateFile, in.checksPath),
		}}
	}
	return append(typesFindings(d, baseTypes), pollWorkflowFindings(d, gatePoll, in.download)...)
}

// pollWorkflowFindings は、workflow d が s の形であることを検査します。job は判定の1つだけで、job の key と step は決めた
// ものだけを置ける。step を閉じた並びにすることで、Pull Request の木を checkout する step も、判定の step の環境を替える
// step も置けない。
func pollWorkflowFindings(d wfDoc, s pollSpec, download gomodules.Download) []lintreport.Finding {
	var findings []lintreport.Finding
	add := func(line int, format string, args ...any) {
		findings = append(findings, lintreport.Finding{File: d.file, Line: line, Message: fmt.Sprintf(format, args...)})
	}

	for _, key := range []string{"env", "defaults"} {
		if k, _ := lookup(d.root, key); k != nil {
			add(k.Line, "最上位に %s: を置けません。判定の step の環境・shell・場所を替えます", key)
		}
	}
	for _, e := range d.events {
		if e.name != s.event {
			add(e.line, "%s で起動できません。この workflow は %s だけで起動します", e.name, s.event)
		}
	}
	pollConcurrencyFindings(d, s, add)

	var judge *wfJob
	for _, j := range d.jobs {
		if j.id != s.job {
			add(j.line, "job `%s` を置けません。この workflow は判定の job `%s` だけを持ちます", j.id, s.job)
			continue
		}
		judge = &j
	}
	if judge == nil {
		add(1, oneJobFormat, s.job, 0)
		return findings
	}
	jobAdd := func(line int, format string, args ...any) {
		add(line, "job `%s` "+format, append([]any{s.job}, args...)...)
	}
	pollJobKeyFindings(*judge, s, jobAdd)
	pollStepsFindings(d, *judge, s, download, jobAdd)
	return findings
}

// pollConcurrencyFindings は、workflow d の concurrency が、group を s.group とし、前の run を取り消すことを検査します。
func pollConcurrencyFindings(d wfDoc, s pollSpec, add func(int, string, ...any)) {
	line := 1
	k, c := lookup(d.root, "concurrency")
	if k != nil {
		line = k.Line
	}
	if !scalarMap(c, map[string]string{"group": s.group, "cancel-in-progress": "true"}) {
		add(line, "concurrency は `group: %s` と `cancel-in-progress: true` だけにします", s.group)
	}
}

// pollJobKeyFindings は、判定の job j が決めた key だけを持ち、permissions が s.perms とちょうど一致し、timeout-minutes が
// 問い合わせの時間切れより長いことを検査します。needs と if: は、判定を skip させうる。
func pollJobKeyFindings(j wfJob, s pollSpec, add func(int, string, ...any)) {
	allowed := []string{"runs-on", "timeout-minutes", "permissions", "steps"}
	for i := 0; i+1 < len(j.node.Content); i += 2 {
		if k := j.node.Content[i]; !slices.Contains(allowed, k.Value) {
			add(k.Line, "に %s: を置けません。置ける key は %s です", k.Value, strings.Join(allowed, ", "))
		}
	}
	if _, p := j.get("permissions"); !scalarMap(p, s.perms) {
		add(j.line, "の permissions は %s だけにします", joinPairs(s.perms))
	}
	_, t := j.get("timeout-minutes")
	if n, err := strconv.Atoi(scalarValue(t)); err != nil || n <= pollMinutes {
		add(j.line, "の timeout-minutes は %d より大きい整数にします。先に打ち切られると、未着と未完の検査を名指せません", pollMinutes)
	}
}

// pollStepsFindings は、判定の job j の steps が、egress の生成した三つ組・checkout・setup-go・go のモジュールの取得・判定の
// 順のちょうどその並びであることを検査します。
func pollStepsFindings(d wfDoc, j wfJob, s pollSpec, download gomodules.Download, add func(int, string, ...any)) {
	_, steps := j.get("steps")
	if steps == nil || steps.Kind != yaml.SequenceNode {
		add(j.line, "に steps の一覧がありません")
		return
	}
	checkout := map[string]string{"fetch-depth": "0", "persist-credentials": "false"}
	if s.ref != "" {
		checkout["ref"] = s.ref
	}
	judge := "env が " + joinPairs(s.env) + " だけの `" + s.run + "`"
	if s.id != "" {
		judge = "id が " + s.id + "、if: が `" + strings.Join(s.conds, "` か `") + "`、" + judge
	}
	shapes := []struct {
		what string
		ok   func(*yaml.Node) bool
	}{
		{"with が " + joinPairs(checkout) + " だけの " + checkoutAction, func(st *yaml.Node) bool {
			return usesStep(st, checkoutAction, checkout)
		}},
		{setupGoAction, func(st *yaml.Node) bool {
			return usesStep(st, setupGoAction, map[string]string{"go-version-file": "scripts/go.mod", "cache": "true", "cache-dependency-path": "scripts/go.sum"})
		}},
		{fetchModulesAction + "（か、それと同じ download）", func(st *yaml.Node) bool {
			return download.MatchNode(st) || usesStep(st, fetchModulesAction, map[string]string{"cache": "false"})
		}},
		{judge, func(st *yaml.Node) bool { return pollStep(st, s) }},
	}
	rest := steps.Content[generatedTriple(d, j, steps):]
	for i, want := range shapes {
		if i >= len(rest) {
			add(j.line, "に %d 番目の step（%s）がありません（egress の生成した三つ組を除く）", i+1, want.what)
			continue
		}
		if !want.ok(rest[i]) {
			add(rest[i].Line, "の %d 番目の step は %s にします（egress の生成した三つ組を除く）", i+1, want.what)
		}
	}
	for _, st := range rest[min(len(rest), len(shapes)):] {
		add(st.Line, "に余分な step があります。判定の結果を変えられます")
	}
}

// usesStep は、step st が action の uses: と、with だけを持つかを返します。
func usesStep(st *yaml.Node, action string, with map[string]string) bool {
	if st.Kind != yaml.MappingNode || !onlyKeys(st, "name", "uses", "with") {
		return false
	}
	_, u := lookup(st, "uses")
	name, _, _ := strings.Cut(scalarValue(u), "@")
	_, w := lookup(st, "with")
	return name == action && scalarMap(w, with)
}

// pollStep は、step st が s の判定の step（run: と env の全体、id と if: が一致し、ほかの key は name だけ）かを返します。
func pollStep(st *yaml.Node, s pollSpec) bool {
	keys := []string{"name", "env", "run"}
	if s.id != "" {
		keys = append(keys, "id", "if")
	}
	if st.Kind != yaml.MappingNode || !onlyKeys(st, keys...) {
		return false
	}
	_, id := lookup(st, "id")
	_, cond := lookup(st, "if")
	if s.id != "" && (scalarValue(id) != s.id || !slices.Contains(s.conds, strings.TrimSpace(unwrapExpr(scalarValue(cond))))) {
		return false
	}
	_, r := lookup(st, "run")
	_, env := lookup(st, "env")
	return strings.TrimSpace(scalarValue(r)) == s.run && scalarMap(env, s.env)
}

// scalarValue は、スカラーの node の値を返します。nil かスカラーでなければ空。
func scalarValue(n *yaml.Node) string {
	if n == nil || n.Kind != yaml.ScalarNode {
		return ""
	}
	return n.Value
}

// scalarMap は、node m が、値がすべてスカラーで、want とちょうど同じ mapping かを返します。
func scalarMap(m *yaml.Node, want map[string]string) bool {
	if m == nil || m.Kind != yaml.MappingNode {
		return false
	}
	got := map[string]string{}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i+1].Kind != yaml.ScalarNode {
			return false
		}
		got[m.Content[i].Value] = strings.TrimSpace(m.Content[i+1].Value)
	}
	return maps.Equal(got, want)
}

// joinPairs は、m を `名前: 値` の並びにして名前の順に連ねます。
func joinPairs(m map[string]string) string {
	out := make([]string, 0, len(m))
	for _, k := range slices.Sorted(maps.Keys(m)) {
		out = append(out, "`"+k+": "+m[k]+"`")
	}
	return strings.Join(out, "、")
}
