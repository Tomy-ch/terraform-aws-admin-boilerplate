// Package checkcallers は、検査の宣言（.github/settings/checks.json）と呼ばれる側の workflow から、検査を呼ぶ workflow
// （[Targets]）が検査を呼ぶ job（`call-<name>`）と、その結果を集める job の needs を作ります。
//
// 作る区間は、workflow の中の印の間です。needs の区間は、集める job を持つ workflow だけが持つ。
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
	"terraform-aws-boilerplate/scripts/lib/removedtree" // remover:line
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// SettleJob は、線の検証の workflow で、検査の呼び出しが待つ job の id。続けての push は、この job の間に前の run を
// 取り消す。
const SettleJob = "settle"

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

	// SelectedInput は、部分を持つ検査の workflow が workflow_call で受け取る、走らせる部分の JSON の配列の入力の名前。
	// 空なら全部の部分を走らせる。
	SelectedInput = "selected"
	// SelectedValue は、gate の workflow が部分を持つ検査へ SelectedInput に渡す値。changes の job が落ちたときは空を
	// 渡して全部を走らせる（caller の job の if: と同じ、開く向き）。gate でない呼び手は渡さないので、全部を走らせる。
	SelectedValue = "${{ needs." + changesJob + ".result == 'success' && needs." + changesJob + ".outputs.run || '' }}"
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
	// Collector は、call-<name> の job をすべて needs に持つ job の id。空なら needs の区間を持たない。
	Collector string
	// Needs は、Gated でない workflow で、call-<name> の job がそれぞれ待つ job の id。
	Needs []string
	// Inputs は、call-<name> の job が呼ばれる側へ with: で渡す入力。
	Inputs []Input
	// NoSecrets は、呼ばれる側へ secret を渡さないこと。呼ばれる側が workflow_call.secrets を宣言すれば誤りにする。
	NoSecrets bool
	// checks は、宣言からこの workflow が呼ぶ検査を宣言の順に選ぶ。
	checks func(checksdecl.Decl) ([]checksdecl.Check, error)
	// when は、空でなければ、宣言がこの workflow を対象にするかを決める。
	when func(checksdecl.Decl) bool
}

// Applies は、宣言 d が t の workflow を対象にするかを返します。
func (t Target) Applies(d checksdecl.Decl) bool { return t.when == nil || t.when(d) }

// Input は、with: の入力1つ。Value は YAML の値の字面。
type Input struct{ Name, Value string }

// Checks は、宣言 d から、t が呼ぶ検査を宣言の順に返します。
func (t Target) Checks(d checksdecl.Decl) ([]checksdecl.Check, error) { return t.checks(d) }

// kinds は、t の workflow が持つ区間の種類。
func (t Target) kinds() []string {
	if t.Collector == "" {
		return []string{JobsKind}
	}
	return []string{JobsKind, NeedsKind}
}

// Targets は、呼び出しの job を作る workflow の一覧。
func Targets() []Target {
	return []Target{
		{File: "pr-gate.yaml", Gated: true, Collector: "gate", checks: func(d checksdecl.Decl) ([]checksdecl.Check, error) { return d.Checks, nil }},
		{File: "line-verify.yaml", Collector: "line-gate", Needs: []string{SettleJob}, checks: treeChecks},
		{File: "scheduled-verify.yaml", Collector: "notify-failure", checks: treeChecks},
		{File: removedtree.Workflow, Needs: []string{"prepare-removal"}, Inputs: []Input{{removedtree.Input, "true"}}, NoSecrets: true, checks: removedtree.Checks, when: hasRemovedCheck}, // remover:line
	}
}

// hasRemovedCheck は、宣言が取り除いた後の木の検査を持つかを返します。 // remover:line
func hasRemovedCheck(d checksdecl.Decl) bool { return slices.Contains(d.Names(), removedtree.Check) } // remover:line

// treeChecks は、[checksdecl.Decl.TreeChecks] の名前の検査を宣言の順に返します。
func treeChecks(d checksdecl.Decl) ([]checksdecl.Check, error) {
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
	return out, nil
}

// Regions は、1つの workflow の印の間に置く本文。どちらも印の行を含まず、行の末尾の改行を含む。集める job を持たない
// workflow では Needs は空。
type Regions struct {
	Jobs  string
	Needs string
}

// Render は、宣言 d と呼ばれる側の workflow（read が名前から本文を返す）から、t の区間の本文を作ります。
func Render(t Target, d checksdecl.Decl, read func(workflow string) ([]byte, error)) (Regions, error) {
	checks, err := t.Checks(d)
	if err != nil {
		return Regions{}, xerrors.Wrapf(err, "%s", t.File)
	}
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
		if len(c.Parts) > 0 && !called.selected {
			return Regions{}, xerrors.Wrapf(ErrCalled, "%s: 検査 %s は部分を持つが、workflow_call.inputs.%s（type: string、default: ''）を宣言していません", c.Workflow, c.Name, SelectedInput)
		}
		if t.NoSecrets && len(called.secrets) > 0 {
			return Regions{}, xerrors.Wrapf(ErrCalled, "%s: %s は secret を渡さないが、workflow_call.secrets（%s）を宣言しています", c.Workflow, t.File, strings.Join(called.secrets, ", "))
		}
		if i > 0 {
			jobs.WriteString("\n")
		}
		writeJob(&jobs, t, c, called)
		if t.Collector != "" {
			fmt.Fprintf(&needs, "      - %s\n", checksdecl.CallerJob(c.Name))
		}
	}
	return Regions{Jobs: jobs.String(), Needs: needs.String()}, nil
}

// called は、呼ばれる側の workflow から導いた、呼び出しの job の欄。
type called struct {
	// perms は、権限の名前 → read か write（呼ばれる側の job の permissions の和）。
	perms map[string]string
	// secrets は、workflow_call.secrets の名前（宣言の順）。
	secrets []string
	// selected は、workflow_call.inputs に SelectedInput を type: string・default: '' で宣言しているか。
	selected bool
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
		if err := jobPerms(out.perms, id, p); err != nil {
			return called{}, err
		}
	}
	for name, v := range out.perms {
		if v == "none" {
			delete(out.perms, name)
		}
	}
	secrets, err := readSecrets(root)
	if err != nil {
		return called{}, err
	}
	out.secrets = secrets
	out.selected = declaresSelected(root)
	return out, nil
}

// declaresSelected は、workflow の root の workflow_call.inputs が SelectedInput を、type が string で
// 既定が空の文字列（空なら全部の部分を走らせる）の形で、required にせずに宣言しているかを返します。
func declaresSelected(root *yaml.Node) bool {
	_, on := lookup(root, "on")
	_, wc := lookup(on, "workflow_call")
	_, inputs := lookup(wc, "inputs")
	_, in := lookup(inputs, SelectedInput)
	_, typ := lookup(in, "type")
	_, def := lookup(in, "default")
	_, req := lookup(in, "required")
	return typ != nil && typ.Value == "string" && def != nil && def.Kind == yaml.ScalarNode && def.Value == "" && def.ShortTag() == "!!str" &&
		(req == nil || req.Value == "false")
}

// jobPerms は、job id の permissions p を、権限の名前ごとに強い方を取って perms へ重ねます。p が mapping でない・値が知らない
// 値なら誤り。
func jobPerms(perms map[string]string, id string, p *yaml.Node) error {
	if p == nil || p.Kind != yaml.MappingNode {
		return xerrors.Wrapf(ErrCalled, "job `%s` の permissions を mapping として読めません", id)
	}
	for k := 0; k+1 < len(p.Content); k += 2 {
		name, v := p.Content[k].Value, p.Content[k+1]
		r, ok := permRank[v.Value]
		if v.Kind != yaml.ScalarNode || !ok {
			return xerrors.Wrapf(ErrCalled, "job `%s` の permissions の %s の値 %q を知りません", id, name, v.Value)
		}
		if cur, seen := perms[name]; !seen || permRank[cur] < r {
			perms[name] = v.Value
		}
	}
	return nil
}

// readSecrets は、workflow の root の workflow_call.secrets の名前を宣言の順に返します。無いか null のスカラーなら空、mapping
// でなければ（別名を含む）誤り —— 読めない宣言を「宣言なし」と読むと、secret を渡さない対象の判定をすり抜ける。
func readSecrets(root *yaml.Node) ([]string, error) {
	_, on := lookup(root, "on")
	_, wc := lookup(on, "workflow_call")
	_, sec := lookup(wc, "secrets")
	switch {
	case sec == nil || sec.Kind == yaml.ScalarNode && sec.ShortTag() == "!!null":
		return nil, nil
	case sec.Kind == yaml.MappingNode:
		var out []string
		for i := 0; i < len(sec.Content); i += 2 {
			out = append(out, sec.Content[i].Value)
		}
		return out, nil
	default:
		return nil, xerrors.Wrap(ErrCalled, "workflow_call.secrets が mapping ではありません")
	}
}

// writeJob は、検査 c を呼ぶ job を b へ書きます。
func writeJob(b *strings.Builder, t Target, c checksdecl.Check, cd called) {
	writeHead(b, t, c)
	writePerms(b, cd.perms)
	if len(cd.secrets) > 0 {
		b.WriteString("    secrets:\n")
		for _, s := range cd.secrets {
			fmt.Fprintf(b, "      %s: ${{ secrets.%s }}\n", s, s)
		}
	}
}

// writeHead は、検査 c を呼ぶ job の id・needs・if・uses・with を b へ書きます。gate の workflow は、部分を持つ検査へ
// 走らせる部分（SelectedInput）を渡す。
func writeHead(b *strings.Builder, t Target, c checksdecl.Check) {
	fmt.Fprintf(b, "  %s:\n", checksdecl.CallerJob(c.Name))
	if t.Gated {
		needs := CallerNeeds(c)
		if len(needs) == 1 {
			fmt.Fprintf(b, "    needs: %s\n", needs[0])
		} else {
			fmt.Fprintf(b, "    needs: [%s]\n", strings.Join(needs, ", "))
		}
		fmt.Fprintf(b, "    if: ${{ %s }}\n", CallerIf(c))
	} else if len(t.Needs) > 0 {
		fmt.Fprintf(b, "    needs: [%s]\n", strings.Join(t.Needs, ", "))
	}
	fmt.Fprintf(b, "    uses: %s%s\n", workflowPrefix, c.Workflow)
	inputs := t.Inputs
	if t.Gated && len(c.Parts) > 0 {
		inputs = append(slices.Clone(inputs), Input{SelectedInput, SelectedValue})
	}
	if len(inputs) > 0 {
		b.WriteString("    with:\n")
		for _, in := range inputs {
			fmt.Fprintf(b, "      %s: %s\n", in.Name, in.Value)
		}
	}
}

// writePerms は、権限の和 perms を、contents を先に、残りを名前の順に b へ書きます。空なら空の mapping を書く。
func writePerms(b *strings.Builder, perms map[string]string) {
	names := make([]string, 0, len(perms))
	for n := range perms {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		if (names[i] == "contents") != (names[j] == "contents") {
			return names[i] == "contents"
		}
		return names[i] < names[j]
	})
	if len(names) == 0 {
		b.WriteString("    permissions: {}\n")
	} else {
		b.WriteString("    permissions:\n")
	}
	for _, n := range names {
		fmt.Fprintf(b, "      %s: %s\n", n, perms[n])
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

// spans は、src の行 lines から、種類ごとの印の対を読みます。begin の印の後ろの語が kinds に無い語、begin の無い end、
// 入れ子、同じ種類の2つめの対、kinds のどれかの欠け（end の無い begin はその種類の欠けになる）は誤り。
func spans(lines []string, kinds []string) (map[string]span, error) {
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
		case word == "begin" && open == "" && slices.Contains(kinds, kind):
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
	for _, k := range kinds {
		if _, ok := out[k]; !ok {
			return nil, xerrors.Wrapf(ErrMarkers, "%s の区間がありません（end の無い begin を含む）", k)
		}
	}
	return out, nil
}

// Extract は、t の workflow の本文 src の印の間の本文を返します。
func (t Target) Extract(src []byte) (Regions, error) {
	lines := strings.SplitAfter(string(src), "\n")
	sp, err := spans(lines, t.kinds())
	if err != nil {
		return Regions{}, err
	}
	body := func(k string) string {
		s, ok := sp[k]
		if !ok {
			return ""
		}
		return strings.Join(lines[s.begin+1:s.end], "")
	}
	return Regions{Jobs: body(JobsKind), Needs: body(NeedsKind)}, nil
}

// Replace は、t の workflow の本文 src の印の間を r で置き換えた本文を返します。印の行はそのまま残す。
func (t Target) Replace(src []byte, r Regions) ([]byte, error) {
	lines := strings.SplitAfter(string(src), "\n")
	sp, err := spans(lines, t.kinds())
	if err != nil {
		return nil, err
	}
	type part struct {
		s    span
		body string
	}
	parts := []part{{sp[JobsKind], r.Jobs}}
	if s, ok := sp[NeedsKind]; ok {
		parts = append(parts, part{s, r.Needs})
	}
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
