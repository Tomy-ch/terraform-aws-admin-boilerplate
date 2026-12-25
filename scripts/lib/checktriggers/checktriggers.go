// Package checktriggers は、検査の宣言（.github/settings/checks.json）と分岐の宣言（.github/settings/branches.json）から、
// 各検査の workflow が自身で起動する条件（on.pull_request と on.push）と、続けての起動で前の run を取り消す concurrency を
// 作ります。
//
// 作る区間は、workflow の `on:` の直下の [BeginMarker] と [EndMarker] の行の間と、最上位の [ConcurrencyBeginMarker] と
// [ConcurrencyEndMarker] の行の間です。
//
// 書き込みは scripts/repo/check-triggers が、照合は同じ [Render] の結果で行う。
package checktriggers

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"scripts/lib/branchdecl"
	"scripts/lib/checksdecl"
	"scripts/lib/removedtree" // remover:line
	"scripts/lib/xerrors"
)

const (
	// BeginMarker は、on の区間の始まりの行（行末の改行を除く字面）。
	BeginMarker = "  # check-triggers:begin"
	// EndMarker は、on の区間の終わりの行。
	EndMarker = "  # check-triggers:end"

	// ConcurrencyBeginMarker は、concurrency の区間の始まりの行。
	ConcurrencyBeginMarker = "# check-triggers-concurrency:begin"
	// ConcurrencyEndMarker は、concurrency の区間の終わりの行。
	ConcurrencyEndMarker = "# check-triggers-concurrency:end"

	// markerWord は、4つの印に共通の字面。
	markerWord   = "# check-triggers"
	onLine       = "on:"
	workflowsDir = ".github/workflows"
	jobsLine     = "jobs:"

	// RemovalWorkflow は、取り除きに関わるかで選ぶ検査（[checksdecl.SelectRemoval]）をまとめて起動する workflow。GitHub の
	// paths では表せない選び方なので、線への Pull Request で常に起動し、その中で判定する。
	RemovalWorkflow = "removal-gate.yaml"
)

// Event は、検査の workflow を起動するイベント。
type Event string

const (
	// PullRequest は、線への Pull Request。
	PullRequest Event = "pull_request"
	// Push は、線への push。
	Push Event = "push"
)

// pullRequestTypes は、on.pull_request の types。既定の types は base の付け替え（edited）を含まず、付け替えた後も古い base の
// run が最新のまま残る。
const pullRequestTypes = "[opened, synchronize, reopened, edited]"

var (
	// ErrNoMarkers は、印が1つも無いことを表す。
	ErrNoMarkers = xerrors.New("check-triggers の印がありません")
	// ErrMarkers は、印が対にならない・2組在る・`on:` の直下に無いことと、`on:` を読めないことを表す。
	ErrMarkers = xerrors.New("check-triggers の印の対を読めません")
	// ErrEmpty は、起動する検査が0件であることを表す。
	ErrEmpty = xerrors.New("起動する検査が0件です")
	// ErrShared は、1つの workflow のファイルを2つの検査が持つことを表す。run はファイルでしか検査に当てられない。
	ErrShared = xerrors.New("1つの workflow を2つの検査が持ちます")
	// ErrOwnPath は、paths を持つ検査が、自分の workflow のファイルを paths に含まないことを表す。gate は base の宣言で走るべき検査を
	// 決め、GitHub は Pull Request の木の workflow の paths で起動する。宣言を狭める Pull Request は workflow の区間も変えるので、
	// 自分のファイルを含めば、どちらの宣言でも起動する。
	ErrOwnPath = xerrors.New("検査の paths が自分の workflow のファイルを含みません")
	// ErrPlace は、生成した区間を置いた workflow を読めないか、区間の外に同じイベントか concurrency が在ることを表す。
	ErrPlace = xerrors.New("workflow に区間を置けません")
)

// Events は、生成するイベントの一覧を返します。
func Events() []Event { return []Event{PullRequest} }

// trigger は、1つのイベントの起動条件。paths が空なら path で絞らない。
type trigger struct {
	event    Event
	branches []string
	paths    []string
}

// Regions は、1つの workflow の印の間に置く本文。行末の改行を含み、印の行を含まない。
type Regions struct {
	On          string
	Concurrency string
}

// Render は、宣言 d と b から、workflow のファイル名ごとの区間の本文を作ります。
// events のどのイベントでも起動しない検査の workflow は、結果に出ない。
func Render(d checksdecl.Decl, b branchdecl.Branches, events []Event) (map[string]Regions, error) {
	if err := uniqueWorkflows(d); err != nil {
		return nil, err
	}
	out := map[string]Regions{}
	for _, e := range events {
		ts, err := triggers(d, b, e)
		if err != nil {
			return nil, err
		}
		if len(ts) == 0 {
			return nil, xerrors.Wrapf(ErrEmpty, "%s", e)
		}
		for file, t := range ts {
			r := out[file]
			r.On += t.render()
			out[file] = r
		}
	}
	if len(out) == 0 {
		return nil, ErrEmpty
	}
	variants, err := variantInputs(d)
	if err != nil {
		return nil, err
	}
	for file, r := range out {
		r.Concurrency = concurrency(file, variants[file])
		out[file] = r
	}
	return out, nil
}

// concurrency は、workflow のファイル file の concurrency を作ります。group は次で分ける。
//
//   - ファイル名: ほかの検査
//   - github.workflow: 呼び手（呼ばれたときは呼び手の workflow の名前になる）
//   - Pull Request と push では github.ref: 新しい head の run だけが、同じ Pull Request か線の前の run を取り消す
//   - ほかのイベントでは github.run_id: 定期と手動の run は、互いも push の run も取り消さない
//   - 真偽の入力 variant（空でなければ）: 同じ run が、値を変えて2度呼ぶ呼び出し
func concurrency(file, variant string) string {
	group := strings.TrimSuffix(file, ".yaml") + "-${{ github.workflow }}-${{ (github.event_name == 'pull_request' || github.event_name == 'push') && github.ref || github.run_id }}"
	if variant != "" {
		group += "${{ inputs." + variant + " && '-" + variant + "' || '' }}"
	}
	return "concurrency:\n  group: " + group + "\n  cancel-in-progress: true\n"
}

// variantInputs は、1つの run が入力の値を変えて2度呼びうる workflow のファイル名と、その入力の名前を返します。
func variantInputs(d checksdecl.Decl) (map[string]string, error) {
	out := map[string]string{}
	// remover:begin
	if slices.Contains(d.Names(), removedtree.Check) {
		checks, err := removedtree.Checks(d)
		if err != nil {
			return nil, err
		}
		for _, c := range checks {
			out[c.Workflow] = removedtree.Input
		}
	}
	// remover:end
	return out, nil
}

// uniqueWorkflows は、検査と workflow のファイルが1対1で、[RemovalWorkflow] をどの検査も持たないことを確かめます。
func uniqueWorkflows(d checksdecl.Decl) error {
	owner := map[string]string{RemovalWorkflow: "取り除きに関わるかで選ぶ検査"}
	for _, c := range d.Checks {
		if prev, ok := owner[c.Workflow]; ok {
			return xerrors.Wrapf(ErrShared, "%s: %s と %s", c.Workflow, prev, c.Name)
		}
		owner[c.Workflow] = c.Name
	}
	return nil
}

// triggers は、イベント e で起動する workflow のファイル名ごとの起動条件を返します。push は、線の検証が path で絞らずに
// 走らせる検査（[checksdecl.Decl.TreeCheckDecls]）に、どの線でも置く。
func triggers(d checksdecl.Decl, b branchdecl.Branches, e Event) (map[string]trigger, error) {
	out := map[string]trigger{}
	switch e {
	case PullRequest:
		for _, c := range d.Checks {
			branches, err := lineBranches(c, b)
			if err != nil {
				return nil, err
			}
			own := path.Join(workflowsDir, c.Workflow)
			if len(c.Paths) > 0 && !slices.ContainsFunc(c.Paths, func(p string) bool { return checksdecl.MatchGlob(p, own) }) {
				return nil, xerrors.Wrapf(ErrOwnPath, "%s: %s", c.Name, own)
			}
			paths, err := GitHubPaths(c.Paths)
			if err != nil {
				return nil, xerrors.Wrapf(err, "%s", c.Name)
			}
			put(out, c, trigger{event: e, branches: branches, paths: paths})
		}
	case Push:
		for _, c := range d.TreeCheckDecls() {
			put(out, c, trigger{event: e, branches: globs(b.Lines.Prefixes())})
		}
	default:
		return nil, xerrors.Wrapf(ErrPlace, "知らないイベント %q", e)
	}
	return out, nil
}

// put は、検査 c の起動条件 t を、起動する workflow の下へ足します。起動するブランチが無ければ足さない。取り除きに関わるかで
// 選ぶ検査は [RemovalWorkflow] の1つにまとめ、ブランチの和を取る。
func put(out map[string]trigger, c checksdecl.Check, t trigger) {
	if len(t.branches) == 0 {
		return
	}
	file := c.Workflow
	if c.Select == checksdecl.SelectRemoval {
		file = RemovalWorkflow
		for _, p := range out[file].branches {
			if !slices.Contains(t.branches, p) {
				t.branches = append(t.branches, p)
			}
		}
	}
	out[file] = t
}

// lineBranches は、検査 c が走る Pull Request の宛先の線の glob を、線の役割の順に返します。デプロイブランチ宛は deploy-gate が
// 受け持つので含めない。判定は gate と同じ [checksdecl.Check.Selected] に、その線のブランチを1つ渡して行う。
func lineBranches(c checksdecl.Check, b branchdecl.Branches) ([]string, error) {
	c.Paths, c.Select = nil, ""
	var out []string
	for _, prefix := range b.Lines.Prefixes() {
		ok, err := c.Selected(checksdecl.Change{}, prefix+"v0.0.0", b)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, prefix)
		}
	}
	return globs(out), nil
}

// globs は、線の接頭辞を、階層をまたいで当たる branches の glob にします。
func globs(prefixes []string) []string {
	out := make([]string, 0, len(prefixes))
	for _, p := range prefixes {
		out = append(out, p+anyDepth)
	}
	return out
}

func (t trigger) render() string {
	var b strings.Builder
	fmt.Fprintf(&b, "  %s:\n", t.event)
	if t.event == PullRequest {
		fmt.Fprintf(&b, "    types: %s\n", pullRequestTypes)
	}
	list := func(key string, items []string) {
		if len(items) == 0 {
			return
		}
		fmt.Fprintf(&b, "    %s:\n", key)
		for _, i := range items {
			fmt.Fprintf(&b, "      - '%s'\n", strings.ReplaceAll(i, "'", "''"))
		}
	}
	list("branches", t.branches)
	list("paths", t.paths)
	return b.String()
}

// span は、印の対1つ。begin と end は印の行の位置（0 起点）で、印が無ければどちらも -1。
type span struct{ begin, end int }

// layout は、workflow の行の中の位置（0 起点）。onAt は `on:` の行、jobsAt は `jobs:` の行。
type layout struct {
	onAt, jobsAt    int
	on, concurrency span
}

// locate は、行 lines から `on:` と `jobs:` と印を読みます。on の印は `on:` の直下（次の字下げの無い key まで）に、concurrency の
// 印は最上位に、定数の字面で高々1組だけ在ることを求める。どちらの字下げの行も、その位置の複数行の文字列の中には現れない。
func locate(lines []string) (layout, error) {
	r := layout{onAt: -1, jobsAt: -1, on: span{-1, -1}, concurrency: span{-1, -1}}
	inOn := false
	for i, raw := range lines {
		l := strings.TrimSuffix(raw, "\n")
		switch {
		case l == onLine && r.onAt >= 0, l == jobsLine && r.jobsAt >= 0:
			return layout{}, xerrors.Wrapf(ErrMarkers, "%d 行目: %s が2つ目です", i+1, l)
		case l == onLine:
			r.onAt, inOn = i, true
		case l != "" && l[0] != ' ' && l[0] != '#':
			inOn = false
			if l == jobsLine {
				r.jobsAt = i
			}
		}
		if !strings.Contains(l, markerWord) {
			continue
		}
		if !r.on.mark(l, i, BeginMarker, EndMarker, inOn) && !r.concurrency.mark(l, i, ConcurrencyBeginMarker, ConcurrencyEndMarker, true) {
			return layout{}, xerrors.Wrapf(ErrMarkers, "%d 行目: 印 %q の位置か対が誤っています", i+1, strings.TrimSpace(l))
		}
	}
	if r.onAt < 0 || r.jobsAt < 0 {
		return layout{}, xerrors.Wrap(ErrMarkers, "ブロック形式の on: と jobs: が要ります")
	}
	if r.on.open() || r.concurrency.open() {
		return layout{}, xerrors.Wrap(ErrMarkers, "begin に対する end がありません")
	}
	if err := r.on.enclosed(lines, 2, string(PullRequest), string(Push)); err != nil {
		return layout{}, err
	}
	if err := r.concurrency.enclosed(lines, 0, "concurrency"); err != nil {
		return layout{}, err
	}
	return r, nil
}

// enclosed は、区間が字下げ indent の key のうち keys だけを持ち、区間の後ろの行がその key の続きでないことを確かめます。YAML の
// コメントは mapping も一覧も閉じないので、end の行の後ろに深い字下げの行が在ると、印の間が生成したままでも値が変わる。
func (s span) enclosed(lines []string, indent int, keys ...string) error {
	if s.absent() {
		return nil
	}
	for i := s.begin + 1; i < len(lines); i++ {
		l := strings.TrimRight(lines[i], "\n")
		body := strings.TrimLeft(l, " ")
		depth := len(l) - len(body)
		if i > s.end {
			if body == "" || body[0] == '#' {
				continue
			}
			if depth > indent {
				return xerrors.Wrapf(ErrMarkers, "%d 行目: 区間の値が印の外へ続いています", i+1)
			}
			return nil
		}
		if i == s.end || depth > indent {
			continue
		}
		if key, _, ok := strings.Cut(body, ":"); depth < indent || !ok || !slices.Contains(keys, key) {
			return xerrors.Wrapf(ErrMarkers, "%d 行目: 印の間に置けるのは %s だけです", i+1, strings.Join(keys, "・"))
		}
	}
	return nil
}

// mark は、行 l が、対の次に来るべき印（begin か end）なら位置 i を記録して true を返します。
func (s *span) mark(l string, i int, begin, end string, allowed bool) bool {
	switch {
	case allowed && l == begin && s.begin < 0:
		s.begin = i
	case allowed && l == end && s.open():
		s.end = i
	default:
		return false
	}
	return true
}

func (s span) open() bool { return s.begin >= 0 && s.end < 0 }

func (s span) absent() bool { return s.begin < 0 }

// HasMarker は、workflow の本文 src に、位置と対を問わず印の字面が在るかを返します。
func HasMarker(src []byte) bool { return strings.Contains(string(src), markerWord) }

// OnRegion は、workflow の本文 src の、on の印の行の位置（1 起点）を返します。印が1つも無ければ ok が false。
func OnRegion(src []byte) (begin, end int, ok bool, err error) {
	if !HasMarker(src) {
		return 0, 0, false, nil
	}
	r, err := locate(strings.SplitAfter(string(src), "\n"))
	if err != nil || r.on.absent() {
		return 0, 0, false, err
	}
	return r.on.begin + 1, r.on.end + 1, true, nil
}

// Extract は、workflow の本文 src の印の間の本文を返します。印が1つも無ければ [ErrNoMarkers]、片方の区間だけなら [ErrMarkers]。
func Extract(src []byte) (Regions, error) {
	if !HasMarker(src) {
		return Regions{}, ErrNoMarkers
	}
	lines := strings.SplitAfter(string(src), "\n")
	r, err := locate(lines)
	if err != nil {
		return Regions{}, err
	}
	if r.on.absent() || r.concurrency.absent() {
		return Regions{}, xerrors.Wrap(ErrMarkers, "on と concurrency の区間が両方要ります")
	}
	body := func(s span) string { return strings.Join(lines[s.begin+1:s.end], "") }
	return Regions{On: body(r.on), Concurrency: body(r.concurrency)}, nil
}

// Replace は、workflow の本文 src の印の間を want で置き換えた本文を返します。無い区間は印ごと置く —— on は `on:` の直後、
// concurrency は `jobs:` とその直前のコメントの前。置いた後の `on:` に同じイベントか、最上位に concurrency が2つ在れば
// [ErrPlace]。
func Replace(src []byte, want Regions) ([]byte, error) {
	lines := strings.SplitAfter(string(src), "\n")
	r, err := locate(lines)
	if err != nil {
		return nil, err
	}
	type edit struct {
		from, to int
		text     string
	}
	on := edit{r.on.begin, r.on.end + 1, BeginMarker + "\n" + want.On + EndMarker + "\n"}
	if r.on.absent() {
		on.from, on.to = r.onAt+1, r.onAt+1
	}
	con := edit{r.concurrency.begin, r.concurrency.end + 1, ConcurrencyBeginMarker + "\n" + want.Concurrency + ConcurrencyEndMarker + "\n"}
	if r.concurrency.absent() {
		at := r.jobsAt
		for at > 0 && strings.HasPrefix(lines[at-1], "#") {
			at--
		}
		con.from, con.to = at, at
		con.text += "\n"
	}
	edits := []edit{on, con}
	slices.SortFunc(edits, func(a, b edit) int { return a.from - b.from })
	var out strings.Builder
	prev := 0
	for _, e := range edits {
		out.WriteString(strings.Join(lines[prev:e.from], ""))
		out.WriteString(e.text)
		prev = e.to
	}
	out.WriteString(strings.Join(lines[prev:], ""))
	// map へ読むと、重複した key は誤りになる。
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(out.String()), &doc); err != nil {
		return nil, xerrors.Wrapf(ErrPlace, "%v", err)
	}
	// 既存の on: の子の字下げが違うと、子が生成したイベントの下へ入る。
	if _, err := locate(strings.SplitAfter(out.String(), "\n")); err != nil {
		return nil, xerrors.Wrapf(ErrPlace, "%v", err)
	}
	return []byte(out.String()), nil
}
