// Package checkcallers は、検査の宣言（.github/settings/checks.json）と呼ばれる側の workflow から、gate・線の検証・定期の
// 検証の workflow が検査を呼ぶ job（`call-<name>`）と、その結果を集める job の needs を作ります。
//
// 作る区間は、workflow の中の印の間です。
//
//	# check-callers:begin jobs        call-<name> の job の並び（jobs の直下）
//	# check-callers:end
//	    # check-callers:begin needs   集める job の needs の、call-<name> の行の並び
//	    # check-callers:end
//
// 書き込みは scripts/check-callers が、照合は required-check-lint が、同じ [Render] の結果で行う。
package checkcallers

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"terraform-aws-boilerplate/scripts/lib/checksdecl"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const (
	marker = "# check-callers:"
	// JobsKind は、call-<name> の job の区間の begin の印の後ろの語。
	JobsKind = "jobs"
	// NeedsKind は、集める job の needs の区間の begin の印の後ろの語。
	NeedsKind = "needs"
	endWord   = "end"

	changesJob = "changes"
	detectJob  = "detect-infra-code"

	workflowPrefix = "./.github/workflows/"
)

var (
	// ErrMarkers は、印が見つからない・対にならない・同じ種類が2つ在ることを表す。
	ErrMarkers = xerrors.New("check-callers の印の対を読めません")
	// ErrCalled は、呼ばれる側の workflow から permissions か secrets を導けないことを表す。
	ErrCalled = xerrors.New("呼ばれる側の workflow から呼び出しの job を導けません")
	// ErrEmpty は、ある workflow が呼ぶ検査が0件であることを表す。
	ErrEmpty = xerrors.New("呼ぶ検査が0件です")
)

// Target は、呼び出しの job を作る workflow 1つ。
type Target struct {
	// File は、.github/workflows の下のファイル名。
	File string
	// Gated は、gate の workflow（needs と if で、変更の判定に従って検査を走らせる）か。
	Gated bool
	// Collector は、call-<name> の job をすべて needs に持つ job の id。
	Collector string
	// checks は、宣言からこの workflow が呼ぶ検査を宣言の順に選ぶ。
	checks func(checksdecl.Decl) []checksdecl.Check
}

// Checks は、宣言 d から、t が呼ぶ検査を宣言の順に返します。
func (t Target) Checks(d checksdecl.Decl) []checksdecl.Check { return t.checks(d) }

// Targets は、呼び出しの job を作る workflow の一覧。
func Targets() []Target {
	return []Target{
		{File: "pr-gate.yaml", Gated: true, Collector: "gate", checks: func(d checksdecl.Decl) []checksdecl.Check { return d.Checks }},
		{File: "line-verify.yaml", Collector: "line-gate", checks: treeChecks},
		{File: "scheduled-verify.yaml", Collector: "notify-failure", checks: treeChecks},
	}
}

// treeChecks は、[checksdecl.Decl.TreeChecks] の名前の検査を宣言の順に返します。
func treeChecks(d checksdecl.Decl) []checksdecl.Check {
	names := map[string]bool{}
	for _, n := range d.TreeChecks() {
		names[n] = true
	}
	var out []checksdecl.Check
	for _, c := range d.Checks {
		if names[c.Name] {
			out = append(out, c)
		}
	}
	return out
}

// Regions は、1つの workflow の印の間に置く本文。どちらも印の行を含まず、行の末尾の改行を含む。
type Regions struct {
	Jobs  string
	Needs string
}

// Render は、宣言 d と呼ばれる側の workflow（read が名前から本文を返す）から、t の区間の本文を作ります。
func Render(t Target, d checksdecl.Decl, read func(workflow string) ([]byte, error)) (Regions, error) {
	checks := t.Checks(d)
	if len(checks) == 0 {
		return Regions{}, xerrors.Wrapf(ErrEmpty, "%s", t.File)
	}
	var jobs, needs strings.Builder
	for i, c := range checks {
		raw, err := read(c.Workflow)
		if err != nil {
			return Regions{}, xerrors.Wrapf(err, "%s が呼ぶ %s を読めません", t.File, c.Workflow)
		}
		called, err := readCalled(raw)
		if err != nil {
			return Regions{}, xerrors.Wrapf(err, "%s", c.Workflow)
		}
		if i > 0 {
			jobs.WriteString("\n")
		}
		writeJob(&jobs, t, c, called)
		fmt.Fprintf(&needs, "      - %s\n", checksdecl.CallerJob(c.Name))
	}
	return Regions{Jobs: jobs.String(), Needs: needs.String()}, nil
}

// called は、呼ばれる側の workflow から導いた、呼び出しの job の欄。
type called struct {
	// perms は、権限の名前 → read か write（呼ばれる側の job の permissions の和）。
	perms map[string]string
	// secrets は、workflow_call.secrets の名前（宣言の順）。
	secrets []string
}

var permRank = map[string]int{"none": 0, "read": 1, "write": 2}

// readCalled は、呼ばれる側の workflow を読み、job の permissions の和と workflow_call.secrets の名前を返します。job が
// permissions を持たなければ workflow の permissions を使う。どちらも無い job、mapping でない permissions、知らない値は
// 誤り —— 和が狭く見積もられると、呼ばれた run が要る権限を持たない。
func readCalled(raw []byte) (called, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil || len(doc.Content) == 0 {
		return called{}, xerrors.Wrapf(ErrCalled, "YAML として読めません: %v", err)
	}
	root := doc.Content[0]
	_, top := lookup(root, "permissions")
	_, jobs := lookup(root, "jobs")
	if jobs == nil || jobs.Kind != yaml.MappingNode || len(jobs.Content) == 0 {
		return called{}, xerrors.Wrap(ErrCalled, "jobs がありません")
	}
	out := called{perms: map[string]string{}}
	for i := 0; i+1 < len(jobs.Content); i += 2 {
		id, job := jobs.Content[i].Value, jobs.Content[i+1]
		_, p := lookup(job, "permissions")
		if p == nil {
			p = top
		}
		if p == nil || p.Kind != yaml.MappingNode {
			return called{}, xerrors.Wrapf(ErrCalled, "job `%s` の permissions を mapping として読めません", id)
		}
		for k := 0; k+1 < len(p.Content); k += 2 {
			name, v := p.Content[k].Value, p.Content[k+1]
			r, ok := permRank[v.Value]
			if v.Kind != yaml.ScalarNode || !ok {
				return called{}, xerrors.Wrapf(ErrCalled, "job `%s` の permissions の %s の値 %q を知りません", id, name, v.Value)
			}
			if cur, seen := out.perms[name]; !seen || permRank[cur] < r {
				out.perms[name] = v.Value
			}
		}
	}
	for name, v := range out.perms {
		if v == "none" {
			delete(out.perms, name)
		}
	}
	_, on := lookup(root, "on")
	_, wc := lookup(on, "workflow_call")
	_, sec := lookup(wc, "secrets")
	if sec != nil && sec.Kind == yaml.MappingNode {
		for i := 0; i < len(sec.Content); i += 2 {
			out.secrets = append(out.secrets, sec.Content[i].Value)
		}
	}
	return out, nil
}

// writeJob は、検査 c を呼ぶ job を b へ書きます。
func writeJob(b *strings.Builder, t Target, c checksdecl.Check, cd called) {
	fmt.Fprintf(b, "  %s:\n", checksdecl.CallerJob(c.Name))
	if t.Gated {
		needs := CallerNeeds(c)
		if len(needs) == 1 {
			fmt.Fprintf(b, "    needs: %s\n", needs[0])
		} else {
			fmt.Fprintf(b, "    needs: [%s]\n", strings.Join(needs, ", "))
		}
		fmt.Fprintf(b, "    if: ${{ %s }}\n", CallerIf(c))
	}
	fmt.Fprintf(b, "    uses: %s%s\n", workflowPrefix, c.Workflow)
	names := make([]string, 0, len(cd.perms))
	for n := range cd.perms {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		if (names[i] == "contents") != (names[j] == "contents") {
			return names[i] == "contents"
		}
		return names[i] < names[j]
	})
	b.WriteString("    permissions:\n")
	for _, n := range names {
		fmt.Fprintf(b, "      %s: %s\n", n, cd.perms[n])
	}
	if len(cd.secrets) > 0 {
		b.WriteString("    secrets:\n")
		for _, s := range cd.secrets {
			fmt.Fprintf(b, "      %s: ${{ secrets.%s }}\n", s, s)
		}
	}
}

// CallerIf は、gate の workflow の call-<name> の job の if: の式（`${{ }}` の中身）。
func CallerIf(c checksdecl.Check) string {
	fail := "(needs." + changesJob + ".result != 'success' || contains(fromJSON(needs." + changesJob + ".outputs.run), '" + c.Name + "'))"
	if c.PlanEnv != "" {
		return "!cancelled() && needs." + detectJob + ".result == 'success' && " + fail
	}
	return "!cancelled() && " + fail
}

// CallerNeeds は、gate の workflow の call-<name> の job の needs: の並び。
func CallerNeeds(c checksdecl.Check) []string {
	if c.PlanEnv != "" {
		return []string{changesJob, detectJob}
	}
	return []string{changesJob}
}

// span は、印の対1つ。begin と end は印の行の位置（0 起点）。
type span struct{ begin, end int }

// spans は、src の行 lines から、種類ごとの印の対を読みます。begin の印の後ろの語が知らない語、begin の無い end、入れ子、
// 同じ種類の2つめの対、どちらかの種類の欠け（end の無い begin はその種類の欠けになる）は誤り。
func spans(lines []string) (map[string]span, error) {
	out := map[string]span{}
	open := ""
	at := 0
	for i, l := range lines {
		rest, ok := strings.CutPrefix(strings.TrimSpace(l), marker)
		if !ok {
			continue
		}
		word, kind, _ := strings.Cut(rest, " ")
		switch {
		case word == "begin" && open == "" && (kind == JobsKind || kind == NeedsKind):
			if _, dup := out[kind]; dup {
				return nil, xerrors.Wrapf(ErrMarkers, "%d 行目: %s の区間が2つ目です", i+1, kind)
			}
			open, at = kind, i
		case word == endWord && kind == "" && open != "":
			out[open] = span{begin: at, end: i}
			open = ""
		default:
			return nil, xerrors.Wrapf(ErrMarkers, "%d 行目: 印 %q を読めません", i+1, strings.TrimSpace(l))
		}
	}
	for _, k := range []string{JobsKind, NeedsKind} {
		if _, ok := out[k]; !ok {
			return nil, xerrors.Wrapf(ErrMarkers, "%s の区間がありません（end の無い begin を含む）", k)
		}
	}
	return out, nil
}

// Extract は、workflow の本文 src の印の間の本文を返します。
func Extract(src []byte) (Regions, error) {
	lines := strings.SplitAfter(string(src), "\n")
	sp, err := spans(lines)
	if err != nil {
		return Regions{}, err
	}
	body := func(s span) string { return strings.Join(lines[s.begin+1:s.end], "") }
	return Regions{Jobs: body(sp[JobsKind]), Needs: body(sp[NeedsKind])}, nil
}

// Replace は、workflow の本文 src の印の間を r で置き換えた本文を返します。印の行はそのまま残す。
func Replace(src []byte, r Regions) ([]byte, error) {
	lines := strings.SplitAfter(string(src), "\n")
	sp, err := spans(lines)
	if err != nil {
		return nil, err
	}
	type part struct {
		s    span
		body string
	}
	parts := []part{{sp[JobsKind], r.Jobs}, {sp[NeedsKind], r.Needs}}
	slices.SortFunc(parts, func(a, b part) int { return a.s.begin - b.s.begin })
	var out strings.Builder
	prev := 0
	for _, p := range parts {
		out.WriteString(strings.Join(lines[prev:p.s.begin+1], ""))
		out.WriteString(p.body)
		prev = p.s.end
	}
	out.WriteString(strings.Join(lines[prev:], ""))
	return []byte(out.String()), nil
}

// lookup は、mapping m の key の鍵と値を返します。無ければ nil。
func lookup(m *yaml.Node, key string) (*yaml.Node, *yaml.Node) {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil, nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i], m.Content[i+1]
		}
	}
	return nil, nil
}
