// Package checktriggers は、検査の宣言（.github/settings/checks.json）と分岐の宣言（.github/settings/branches.json）から、
// 各検査の workflow が自身で起動する条件（on.pull_request と on.push）、起動した Pull Request の番号と base を載せる run の題、
// 続けての起動で前の run を取り消す concurrency を作ります。
//
// 作る区間は、workflow の `on:` の直下の [BeginMarker] と [EndMarker] の行の間と、最上位の [TitleBeginMarker] と
// [TitleEndMarker]、[ConcurrencyBeginMarker] と [ConcurrencyEndMarker] の行の間です。
//
// 書き込みは scripts/repo/check-triggers が、照合は同じ [Render] の結果で行う。
package checktriggers

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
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

	// TitleBeginMarker は、run の題の区間の始まりの行。
	TitleBeginMarker = "# check-triggers-title:begin"
	// TitleEndMarker は、run の題の区間の終わりの行。
	TitleEndMarker = "# check-triggers-title:end"

	markerWord   = "# check-triggers"
	nameKey      = "name:"
	onLine       = "on:"
	workflowsDir = ".github/workflows"
	jobsLine     = "jobs:"

	// RemovalWorkflow は、取り除きに関わるかで選ぶ検査（[checksdecl.SelectRemoval]）をまとめて起動する workflow。GitHub の
	// paths では表せない選び方なので、線への Pull Request で常に起動し、その中で判定する。
	RemovalWorkflow = "removal-gate.yaml"
	// PlanWorkflow は、plan の検査をまとめて起動する workflow。資格情報を取る job は、インフラ内コードの検出の後にだけ呼ぶので
	// （ADR-0601 決定9）、plan の workflow は自身では起動しない。どの plan を呼ぶかは、その中で判定する。
	PlanWorkflow = "plan-gate.yaml"
)

// Event は、検査の workflow を起動するイベント。
type Event string

const (
	// PullRequest は、線への Pull Request。
	PullRequest Event = "pull_request"
	// Push は、線への push。
	Push Event = "push"
)

// pullRequestTypes は、on.pull_request の types。edited を含めると、本文や題を直すたびに検査が走り直し、push と重なると2組
// 起動して片方が取り消される。base の付け替えの前の run は、gate が題の base で見分けて数えない。
const pullRequestTypes = "[opened, synchronize, reopened]"

// runTitle は、run-name の行。Pull Request で起動した run の題を [ParseTitle] が読む形にし、ほかの起動では workflow の名前に
// する。折り返しの形で書くと、oidc-job-lint が行の検査で読めない値として落とす。
const runTitle = "run-name: ${{ github.event.pull_request && format('pr={0} base={1} action={2}', github.event.pull_request.number, github.base_ref, github.event.action) || github.workflow }}\n"

// titleRe は、[runTitle] が Pull Request で作る題。ブランチの名前は空白を含まない。
var titleRe = regexp.MustCompile(`^pr=([1-9][0-9]*) base=([^ ]+) action=[a-z_]+$`)

// ParseTitle は、run の題 title から、起動した Pull Request の番号と base を読みます。題がその形でなければ ok が false。
func ParseTitle(title string) (number int, base string, ok bool) {
	m := titleRe.FindStringSubmatch(title)
	if m == nil {
		return 0, "", false
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		return 0, "", false
	}
	return n, m[2], true
}

var (
	// ErrNoMarkers は、印が1つも無いことを表す。
	ErrNoMarkers = xerrors.New("check-triggers の印がありません")
	// ErrMarkers は、印が対にならない・2組在る・`on:` の直下に無いことと、`on:` を読めないことを表す。
	ErrMarkers = xerrors.New("check-triggers の印の対を読めません")
	// ErrEmpty は、起動する検査が0件であることを表す。
	ErrEmpty = xerrors.New("起動する検査が0件です")
	// ErrShared は、1つの workflow のファイルを2つの検査が持つことを表す。run はファイルでしか検査に当てられない。
	ErrShared = xerrors.New("1つの workflow を2つの検査が持ちます")
	// ErrOwnPath は、paths を持つ検査が、自分の workflow か、まとめて起動する workflow のファイルを paths に含まないことを表す。
	ErrOwnPath = xerrors.New("検査の paths が自分の workflow のファイルを含みません")
	// ErrPlace は、生成した区間を置いた workflow を読めないか、区間の外に同じイベントか concurrency が在ることを表す。
	ErrPlace = xerrors.New("workflow に区間を置けません")
)

// Events は、生成するイベントの一覧を返します。
func Events() []Event { return []Event{PullRequest, Push} }

// paths が空なら path で絞らない。
type trigger struct {
	event    Event
	branches []string
	paths    []string
}

// Regions は、1つの workflow の印の間に置く本文。行末の改行を含み、印の行を含まない。
type Regions struct {
	On          string
	Title       string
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
	variants := map[string]string{}
	// remover:begin
	if err := addVariants(variants, d); err != nil {
		return nil, err
	}
	// remover:end
	for file, r := range out {
		r.Title = runTitle
		r.Concurrency = concurrency(file, variants[file])
		out[file] = r
	}
	return out, nil
}

// 検査と呼び手ごとに group を分ける。呼ばれたときの github.workflow は呼び手の workflow の名前になる。
// Pull Request と push では、同じ Pull Request か線の前の run を取り消す。定期と手動の run は実行ごとに分ける。
// variant は、同じ run が真偽の入力を変えて2度呼ぶときに、互いの取り消しを防ぐ。
func concurrency(file, variant string) string {
	group := strings.TrimSuffix(file, ".yaml") + "-${{ github.workflow }}-${{ (github.event_name == 'pull_request' || github.event_name == 'push') && github.ref || github.run_id }}"
	if variant != "" {
		group += "${{ inputs." + variant + " && '-" + variant + "' || '' }}"
	}
	return "concurrency:\n  group: " + group + "\n  cancel-in-progress: true\n"
}

// remover:begin

// addVariants は、1つの run が入力の値を変えて2度呼びうる workflow のファイル名と、その入力の名前を out へ足します。
func addVariants(out map[string]string, d checksdecl.Decl) error {
	if !slices.Contains(d.Names(), removedtree.Check) {
		return nil
	}
	checks, err := removedtree.Checks(d)
	if err != nil {
		return err
	}
	for _, c := range checks {
		out[c.Workflow] = removedtree.Input
	}
	return nil
}

// remover:end

func uniqueWorkflows(d checksdecl.Decl) error {
	owner := map[string]string{RemovalWorkflow: "取り除きに関わるかで選ぶ検査", PlanWorkflow: "plan の検査"}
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
			if len(branches) == 0 {
				continue
			}
			if err := ownPaths(c); err != nil {
				return nil, err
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

// ownPaths は、paths を持つ検査 c の paths が、自分の workflow のファイルと、まとめて起動する workflow（[GroupWorkflow]）の
// ファイルを含むことを確かめます。まとめる workflow だけを変える Pull Request でも、gate がその検査を走るべきと選ぶため。
func ownPaths(c checksdecl.Check) error {
	if len(c.Paths) == 0 {
		return nil
	}
	files := []string{c.Workflow}
	if g := GroupWorkflow(c); g != "" {
		files = append(files, g)
	}
	for _, f := range files {
		own := path.Join(workflowsDir, f)
		if !slices.ContainsFunc(c.Paths, func(p string) bool { return checksdecl.MatchGlob(p, own) }) {
			return xerrors.Wrapf(ErrOwnPath, "%s: %s", c.Name, own)
		}
	}
	return nil
}

// put は、検査 c の起動条件 t を、起動する workflow の下へ足します。起動するブランチが無ければ足さない。
func put(out map[string]trigger, c checksdecl.Check, t trigger) {
	if len(t.branches) == 0 {
		return
	}
	file := GroupWorkflow(c)
	if file == "" {
		out[c.Workflow] = t
		return
	}
	// まとめる workflow の区間は検査の宣言が変わると変わるので、自分のファイルでも起動し、base の宣言から選ばれた検査を落とさない。
	if len(t.paths) > 0 {
		t.paths = union([]string{path.Join(workflowsDir, file)}, t.paths)
	}
	if prev, ok := out[file]; ok {
		t.branches = union(prev.branches, t.branches)
		if len(prev.paths) == 0 || len(t.paths) == 0 {
			t.paths = nil
		} else {
			t.paths = union(prev.paths, t.paths)
		}
	}
	out[file] = t
}

// GroupWorkflow は、検査 c をほかの検査とまとめて起動する workflow のファイル名を返します。自身で起動する検査では空。
func GroupWorkflow(c checksdecl.Check) string {
	switch {
	case c.Select == checksdecl.SelectRemoval:
		return RemovalWorkflow
	case c.PlanEnv != "":
		return PlanWorkflow
	default:
		return ""
	}
}

// union は、a の後ろに b のうち a に無いものを、順を保って足します。
func union(a, b []string) []string {
	out := slices.Clone(a)
	for _, x := range b {
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}

// StartsOnPullRequest は、検査 c を線宛の Pull Request で起動するかを返します。起動しない検査の paths は、GitHub の paths へ写さない。
func StartsOnPullRequest(c checksdecl.Check, b branchdecl.Branches) (bool, error) {
	branches, err := lineBranches(c, b)
	return len(branches) > 0, err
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

// begin と end は印の行の位置（0 起点）で、印が無ければどちらも -1。
type span struct{ begin, end int }

// layout が持つ行の位置は 0 起点。
type layout struct {
	nameAt, onAt, jobsAt   int
	on, title, concurrency span
}

// locate は、行 lines から `name:` と `on:` と `jobs:` と印を読みます。on の印は `on:` の直下（次の字下げの無い key まで）に、題と
// concurrency の印は最上位に、定数の字面で高々1組だけ在ることを求める。どちらの字下げの行も、その位置の複数行の文字列の中には現れない。
func locate(lines []string) (layout, error) {
	r := layout{nameAt: -1, onAt: -1, jobsAt: -1, on: span{-1, -1}, title: span{-1, -1}, concurrency: span{-1, -1}}
	inOn := false
	for i, raw := range lines {
		l := strings.TrimSuffix(raw, "\n")
		if l != "" && l[0] != ' ' && l[0] != '#' {
			if err := r.topKey(l, i); err != nil {
				return layout{}, err
			}
			inOn = l == onLine
		}
		if !strings.Contains(l, markerWord) {
			continue
		}
		if !r.on.mark(l, i, BeginMarker, EndMarker, inOn) && !r.title.mark(l, i, TitleBeginMarker, TitleEndMarker, true) &&
			!r.concurrency.mark(l, i, ConcurrencyBeginMarker, ConcurrencyEndMarker, true) {
			return layout{}, xerrors.Wrapf(ErrMarkers, "%d 行目: 印 %q の位置か対が誤っています", i+1, strings.TrimSpace(l))
		}
	}
	if r.onAt < 0 || r.jobsAt < 0 {
		return layout{}, xerrors.Wrap(ErrMarkers, "ブロック形式の on: と jobs: が要ります")
	}
	if r.on.open() || r.title.open() || r.concurrency.open() {
		return layout{}, xerrors.Wrap(ErrMarkers, "begin に対する end がありません")
	}
	return r, r.verify(lines)
}

// topKey は、字下げの無い行 l が `name:` の行か `on:` か `jobs:` なら、その位置 i を記録します。
func (r *layout) topKey(l string, i int) error {
	at := map[string]*int{onLine: &r.onAt, jobsLine: &r.jobsAt}[l]
	if strings.HasPrefix(l, nameKey) {
		at = &r.nameAt
	}
	if at == nil {
		return nil
	}
	if *at >= 0 {
		return xerrors.Wrapf(ErrMarkers, "%d 行目: %s が2つ目です", i+1, l)
	}
	*at = i
	return nil
}

func (r layout) verify(lines []string) error {
	if r.on.overlaps(r.concurrency) || r.on.overlaps(r.title) || r.title.overlaps(r.concurrency) {
		return xerrors.Wrap(ErrMarkers, "2つの区間が重なっています")
	}
	if err := r.title.enclosed(lines, 0, "run-name"); err != nil {
		return err
	}
	if err := r.on.enclosed(lines, 2, string(PullRequest), string(Push)); err != nil {
		return err
	}
	return r.concurrency.enclosed(lines, 0, "concurrency")
}

// enclosed は、区間が字下げ indent の key のうち keys だけを持ち、区間の後ろの行がその key の続きでないことを確かめます。YAML の
// コメントは mapping も一覧も閉じないので、end の行の後ろに深い字下げの行が在ると、印の間が生成したままでも値が変わる。
func (s span) enclosed(lines []string, indent int, keys ...string) error {
	if s.absent() {
		return nil
	}
	inKey := false
	for i := s.begin + 1; i < s.end; i++ {
		body, depth := content(lines[i])
		if body == "" || depth > indent && inKey {
			continue
		}
		key, _, ok := strings.Cut(body, ":")
		if depth != indent || !ok || !slices.Contains(keys, key) {
			return xerrors.Wrapf(ErrMarkers, "%d 行目: 印の間に置けるのは %s だけです", i+1, strings.Join(keys, "・"))
		}
		inKey = true
	}
	for i := s.end + 1; i < len(lines); i++ {
		if body, depth := content(lines[i]); body != "" {
			if depth > indent {
				return xerrors.Wrapf(ErrMarkers, "%d 行目: 区間の値が印の外へ続いています", i+1)
			}
			return nil
		}
	}
	return nil
}

// content は、行 line の字下げを除いた本文と字下げの深さを返します。空行とコメントの行では本文が空。
func content(line string) (body string, depth int) {
	l := strings.TrimRight(line, "\n")
	body = strings.TrimLeft(l, " ")
	if strings.HasPrefix(body, "#") {
		return "", 0
	}
	return body, len(l) - len(body)
}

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

func (s span) overlaps(o span) bool {
	return !s.absent() && !o.absent() && s.begin < o.end && o.begin < s.end
}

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

// Extract は、workflow の本文 src の印の間の本文を返します。印が1つも無ければ [ErrNoMarkers]、欠けた区間が在れば [ErrMarkers]。
func Extract(src []byte) (Regions, error) {
	if !HasMarker(src) {
		return Regions{}, ErrNoMarkers
	}
	lines := strings.SplitAfter(string(src), "\n")
	r, err := locate(lines)
	if err != nil {
		return Regions{}, err
	}
	if r.on.absent() || r.title.absent() || r.concurrency.absent() {
		return Regions{}, xerrors.Wrap(ErrMarkers, "on と題と concurrency の区間がどれも要ります")
	}
	body := func(s span) string { return strings.Join(lines[s.begin+1:s.end], "") }
	return Regions{On: body(r.on), Title: body(r.title), Concurrency: body(r.concurrency)}, nil
}

// Replace は、workflow の本文 src の印の間を want で置き換えた本文を返します。無い区間は印ごと置く —— on は `on:` の直後、
// 題は `name:` の直後、concurrency は `jobs:` とその直前のコメント（題の区間の終わりの印を除く）の前。置いた後の `on:` に同じイベントか、最上位に run-name か concurrency が2つ在れば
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
		for at > 0 && strings.HasPrefix(lines[at-1], "#") && at-1 != r.title.end {
			at--
		}
		con.from, con.to = at, at
		con.text += "\n"
	}
	title := edit{r.title.begin, r.title.end + 1, TitleBeginMarker + "\n" + want.Title + TitleEndMarker + "\n"}
	if r.title.absent() {
		if r.nameAt < 0 {
			return nil, xerrors.Wrap(ErrMarkers, "題の区間を置く name: が要ります")
		}
		title.from, title.to = r.nameAt+1, r.nameAt+1
	}
	edits := []edit{on, title, con}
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
