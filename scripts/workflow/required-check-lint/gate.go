package main

import (
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"scripts/lib/branchdecl"
	"scripts/lib/checkcallers"
	"scripts/lib/checksdecl"
	"scripts/lib/gomodules"
	"scripts/lib/harden"
	"scripts/lib/lintreport"
	"scripts/lib/requiredchecks"
	"scripts/lib/workflow"
	"scripts/lib/xerrors"
)

// gate と線の検証の workflow の形（ADR-0603 決定17・19・37・38）。job の id は scripts/release/ci-gate が needs の key として
// 読む名前で、caller の接頭辞は checksdecl.CallerPrefix が持つ。
const (
	prGateFile          = "pr-gate.yaml"
	lineVerifyFile      = "line-verify.yaml"
	scheduledVerifyFile = "scheduled-verify.yaml"
	notifyFailureJob    = "notify-failure"
	notifyWorkflow      = "notify.yaml"
	changesJob          = "changes"
	gateJob             = "gate"
	lineGateJob         = "line-gate"
	localWorkflowPrefix = "./.github/workflows/"

	// 判定と changes の step の run:。scripts/release/ci-gate を起動する make の入口（.makefiles/github/setting/repo-settings.mk）。
	gateRun    = "make ci-gate RUNNER_MODE=host"
	lineRun    = "make ci-line-gate RUNNER_MODE=host"
	changesRun = "make ci-changes RUNNER_MODE=host"
	// needsJudgeRun は、needs のすべての成功を判定する step の run:（宛先ごとの plan の判定の job）。
	needsJudgeRun = "make ci-needs-judge RUNNER_MODE=host"
	needsEnv      = "${{ toJSON(needs) }}"
	// mergeEnv は、gate が base を取る merge commit。ほかの値を渡すと、別の commit の第1の親の宣言で判定する。
	mergeEnv = "${{ github.sha }}"
	// sourcePrefix・sourceRun・sourceBaseRef は、宛先ごとの出所の検査の context の接頭辞、その job の判定の step の
	// run:、checkout する commit（ADR-0603 決定31・35）。
	sourcePrefix  = "deploy-source-check-"
	sourceRun     = "make deploy-source-check RUNNER_MODE=host"
	sourceBaseRef = "${{ github.event.pull_request.base.sha }}"

	linesRulesetFile  = "lines.json"
	deployRulesetStem = "deploy-"
	// 直接 required の context を報告する workflow の pull_request の branches に置く印の集合（repo-settings が
	// branches.json から展開する）。線の ruleset の対象は gate、env を持つデプロイブランチの ruleset の対象を合わせた
	// ものは deploy-env、そのうち1つの env のデプロイブランチだけは deploy-env:<env> である（決定16・35）。
	setGate      = "gate"
	setDeployEnv = workflow.SetDeployEnv
)

// nullTag は、YAML の null のスカラーの tag。
const nullTag = "!!null"

// continueOnErrorKey は、job と step の失敗を成功へ変える key。
const continueOnErrorKey = "continue-on-error"

var (
	// branchSetMarker は、repo-settings が branches.json から生成する行の印（行末のコメント）。
	branchSetMarker = regexp.MustCompile(`#\s*branch-set:\s*(\S+)\s*$`)
	// makeTarget は、run: のうち make の入口を起動する部分。判定の step を数えるのに使う。
	makeTarget = regexp.MustCompile(`\bmake\s+(ci-gate|ci-line-gate|ci-changes|ci-needs-judge)\b`)
	// planRun は、plan の入口をそのまま起動する run: の行。1つ目の部分一致が `plan-<env>-<root>` である。
	planRun   = regexp.MustCompile(`^make (RUNNER_MODE=host )?ci-(plan-[a-z0-9-]+)( RUNNER_MODE=host)?$`)
	errEvents = xerrors.New("on: のイベントを読めません")
	// errNoCalled は、check-callers の区間を作るのに、呼ぶ workflow が読めた workflow の中に無いこと。
	errNoCalled = xerrors.New("呼ぶ workflow がありません")

	// 判定と changes の step の形。env は、make の入口が読む変数だけを置ける。ほかの変数（MAKEFLAGS など）は make の
	// 振る舞いを替える。changes の step の id は、job の outputs が steps.changes を読むために要る。
	baseEnv     = []string{"MERGE_SHA", "HEAD_SHA", "BASE_REF"}
	baseValues  = map[string]string{"MERGE_SHA": mergeEnv}
	changesStep = stepSpec{run: changesRun, keys: []string{"name", "id", "env", "run"}, env: baseEnv, values: baseValues}
	gateStep    = stepSpec{run: gateRun, keys: []string{"name", "env", "run"}, env: append([]string{"NEEDS"}, baseEnv...), needs: true, values: baseValues}
	lineStep    = stepSpec{run: lineRun, keys: []string{"name", "env", "run"}, env: []string{"NEEDS"}, needs: true}
	judgeStep   = stepSpec{run: needsJudgeRun, keys: []string{"name", "env", "run"}, env: []string{"NEEDS"}, needs: true}
	// baseTypes は、判定が base に依る workflow（gate の workflow と、env を持つデプロイブランチの ruleset の context
	// の workflow）の pull_request の types に要るもの。base の付け替え（edited）でも走り直す。
	baseTypes = []string{"opened", "synchronize", "reopened", "edited"}
)

// gateInput は、gate と線の検証の検査の入力。どれも宣言から読んだもので、検査が独自に持つ一覧は無い（決定20）。
type gateInput struct {
	contexts     []requiredchecks.Context
	decl         checksdecl.Decl
	branches     branchdecl.Branches
	checksPath   string
	workflowsDir string
	rulesetsDir  string
	// download は、plan の判定の job が判定の step より前に置ける、go-modules の action の download と
	// 同じ step の正本（[stepSpec] の inline）。ゼロ値は何にも当たらない。
	download gomodules.Download
	// uploadActions は、SARIF を送る composite action の集合（[readUploadActions]）。
	uploadActions actionSet
}

type wfDoc struct {
	file   string
	lines  []string
	root   *yaml.Node
	events []wfEvent
	jobs   []wfJob
}

// wfEvent は on: のイベント1つ。value はマッピング記法のときだけ入り、ほかの記法では nil。
type wfEvent struct {
	name  string
	line  int
	value *yaml.Node
}

type wfJob struct {
	id   string
	line int
	node *yaml.Node
}

// gateSpec は、宣言の検査を call-<name> の job で呼び、1つの job で判定する workflow の形。
// gated は、call-* の job が changes の job の出力で走るかを決める（gate の workflow）ことを表す。
type gateSpec struct {
	file      string
	job       string
	step      stepSpec
	fixed     []string
	checks    []checksdecl.Check
	gated     bool
	types     []string
	scheduled bool
	// setup は、call-* の job が needs で待つ、判定の job の代わりの1つの job。空でなければ判定の job を持たない。
	setup string
	// wait は、call-* の job が needs で待つ、待つだけの1つの job（[waitFindings]）。判定の job と並んで置く。
	wait string
	// callers は、空でなければ、call-* の job と集める job の needs を、check-callers の区間（[checkcallers.Target]）が decl
	// から作ったものと同じであることで検査する。空なら、call-* の job の uses: と callerShape の形を job ごとに検査する。
	callers *checkcallers.Target
	decl    checksdecl.Decl
	// callerShape は、callers が空のときの、call-* の job の形の検査。
	callerShape func(file string, j wfJob) []lintreport.Finding
	// calledShape は、空でなければ、call-* の job が呼ぶ workflow を検査する。
	calledShape func(d wfDoc) []lintreport.Finding
}

// stepSpec は、make の入口を起動する step の形。keys は step に置ける key、env は env に置ける key。needs が真なら、
// env の NEEDS に needs を渡すことを課す。
type stepSpec struct {
	run   string
	keys  []string
	env   []string
	needs bool
	// values は、env に置くなら決めた値にする key とその値。置かないときは make の入口が空の値で落ちる。
	values map[string]string
	// inline は、判定の step より前に、run: を持つ step のうち正本の download と同じ step だけを置けるようにする。base の
	// commit を checkout する判定の job は、その木に go-modules の action が在るとは限らないので、同じ step を inline で
	// 持つ（go-modules-lint）。
	inline gomodules.Download
}

// gateFindings は、ruleset の宣言・検査の宣言・workflow を突き合わせ、決定16・19・38 の不変条件の違反を返します。
// 解釈できない workflow は違反として返し、そこから先の検査の対象にしない。
func gateFindings(in gateInput, sources []Source) []lintreport.Finding {
	var (
		findings []lintreport.Finding
		docs     []wfDoc
	)
	byName := map[string]wfDoc{}
	failed := map[string]bool{}
	for _, s := range sources {
		d, f := parseWorkflow(s)
		if f != nil {
			findings = append(findings, *f)
			failed[filepath.Base(s.File)] = true
			continue
		}
		docs = append(docs, d)
		byName[filepath.Base(d.file)] = d
	}

	findings = append(findings, directFindings(in.contexts, docs, in.branches)...)
	findings = append(findings, linesRulesetFindings(in)...)

	for _, g := range []gateSpec{
		{file: prGateFile, job: gateJob, step: gateStep, fixed: []string{changesJob}, checks: in.decl.Checks, gated: true, types: baseTypes},
		{file: lineVerifyFile, job: lineGateJob, step: lineStep, checks: treeChecks(in.decl), wait: checkcallers.SettleJob},
		{file: scheduledVerifyFile, checks: treeChecks(in.decl), scheduled: true},
	} {
		g.callers, g.decl = callerTarget(g.file), in.decl
		d, ok := byName[g.file]
		switch {
		case failed[g.file]:
		case !ok:
			findings = append(findings, lintreport.Finding{
				File: filepath.Join(in.workflowsDir, g.file), Line: 1,
				Message: fmt.Sprintf("%s がありません（%s の tree の検査を呼ぶ workflow です）", g.file, in.checksPath),
			})
		default:
			findings = append(findings, gateWorkflowFindings(g, d, in.checksPath, byName)...)
		}
	}
	findings = append(findings, removedFindings(in, byName, failed)...) // remover:line
	findings = append(findings, partsFindings(in, byName, failed)...)
	if d, ok := byName[lineVerifyFile]; ok {
		findings = append(findings, lineVerifyTriggerFindings(d)...)
	}
	if d, ok := byName[scheduledVerifyFile]; ok {
		findings = append(findings, scheduledTriggerFindings(d)...)
	}

	findings = append(findings, calledFindings(in, byName, failed)...)
	findings = append(findings, sharedWorkflowFindings(in.decl, in.checksPath)...)
	findings = append(findings, undeclaredStartFindings(docs, prStarters(in.decl), in.branches)...)
	findings = append(findings, planJudgeFindings(in.decl, in.checksPath, docs, in.download)...)
	findings = append(findings, sourceJobFindings(in.contexts, docs)...)
	findings = append(findings, lockFindings(docs)...)
	findings = append(findings, orderFindings(in.branches, in.workflowsDir, byName, failed)...)
	findings = append(findings, egressFindings(in.branches, in.workflowsDir, byName, failed)...)
	findings = append(findings, scanFindings(in.branches, in.workflowsDir, docs, byName, failed, in.uploadActions)...)

	contexts := map[string]bool{}
	for _, c := range in.contexts {
		contexts[c.Name] = true
	}
	findings = append(findings, collisionFindings(docs, contexts)...)

	return findings
}

// callerTarget は、file を書き換える check-callers の対象を返します。無ければ nil。
func callerTarget(file string) *checkcallers.Target {
	for _, t := range checkcallers.Targets() {
		if t.File == file {
			return &t
		}
	}
	return nil
}

// parseWorkflow は workflow を YAML として読みます。読めないときと、文書のどこかにマージキー・別名・スカラーでない
// キーがあるときは違反1件を返します。取り込まれた先のキーは、mapping を1段ずつ読む検査からは見えない。
func parseWorkflow(src Source) (wfDoc, *lintreport.Finding) {
	fail := func(line int, format string, args ...any) (wfDoc, *lintreport.Finding) {
		return wfDoc{}, &lintreport.Finding{File: src.File, Line: line, Message: "workflow を解釈できません: " + fmt.Sprintf(format, args...)}
	}

	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(src.Source), &doc); err != nil {
		return fail(1, "%v", err)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return fail(1, "最上位が mapping ではありません")
	}
	root := doc.Content[0]
	if line, what := opaqueNode(root); line != 0 {
		return fail(line, "%sは使えません", what)
	}

	onKey, on := lookup(root, "on")
	if on == nil {
		return fail(1, "on: がありません")
	}
	events, err := readEvents(on)
	if err != nil {
		return fail(onKey.Line, "%v", err)
	}

	jobsKey, jobs := lookup(root, "jobs")
	if jobs == nil {
		return fail(1, "jobs: がありません")
	}
	if jobs.Kind != yaml.MappingNode {
		return fail(jobsKey.Line, "jobs: が mapping ではありません")
	}
	var out []wfJob
	for i := 0; i+1 < len(jobs.Content); i += 2 {
		k, v := jobs.Content[i], jobs.Content[i+1]
		if k.Kind != yaml.ScalarNode || v.Kind != yaml.MappingNode {
			return fail(k.Line, "job が「id: mapping」の形ではありません")
		}
		out = append(out, wfJob{id: k.Value, line: k.Line, node: v})
	}

	return wfDoc{file: src.File, lines: strings.Split(src.Source, "\n"), root: root, events: events, jobs: out}, nil
}

// lookup は mapping の key の node と値の node を返します。無ければ両方 nil です。
func lookup(m *yaml.Node, key string) (*yaml.Node, *yaml.Node) {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil, nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if k := m.Content[i]; k.Kind == yaml.ScalarNode && k.Value == key {
			return k, m.Content[i+1]
		}
	}
	return nil, nil
}

func readEvents(on *yaml.Node) ([]wfEvent, error) {
	switch on.Kind {
	case yaml.ScalarNode:
		return []wfEvent{{name: on.Value, line: on.Line}}, nil
	case yaml.SequenceNode:
		out := make([]wfEvent, 0, len(on.Content))
		for _, e := range on.Content {
			if e.Kind != yaml.ScalarNode {
				return nil, xerrors.Wrapf(errEvents, "on: の配列の %d 行目がイベント名ではありません", e.Line)
			}
			out = append(out, wfEvent{name: e.Value, line: e.Line})
		}
		return out, nil
	case yaml.MappingNode:
		out := make([]wfEvent, 0, len(on.Content)/2)
		for i := 0; i+1 < len(on.Content); i += 2 {
			k := on.Content[i]
			if k.Kind != yaml.ScalarNode {
				return nil, xerrors.Wrapf(errEvents, "on: の %d 行目のキーがイベント名ではありません", k.Line)
			}
			out = append(out, wfEvent{name: k.Value, line: k.Line, value: on.Content[i+1]})
		}
		return out, nil
	}
	return nil, xerrors.Wrap(errEvents, "on: の値が単一値・配列・マッピングのどれでもありません")
}

// emptyEvent は、イベントの値が無い（配列や単一値の記法か、値が空か null）かを返します。マッピングでもなく空でも
// ない値は中身を読めないので、呼び出し側は違反にする。
func emptyEvent(v *yaml.Node) bool {
	return v == nil || (v.Kind == yaml.ScalarNode && (v.Value == "" || v.ShortTag() == nullTag))
}

// mergeTag は、yaml のマージキー（<<）の解決後の tag です。
const mergeTag = "!!merge"

// opaqueNode は、n の下を文書の順に辿り、中身を読めない最初の node（マージキー、別名、スカラーでない mapping の
// キー）の行とその種類を返します。無ければ行は 0 です。
func opaqueNode(n *yaml.Node) (int, string) {
	if n.Kind == yaml.AliasNode {
		return n.Line, "別名（*）"
	}
	for i, c := range n.Content {
		if n.Kind == yaml.MappingNode && i%2 == 0 {
			switch {
			case c.Kind != yaml.ScalarNode:
				return c.Line, "スカラーでないキー"
			case c.ShortTag() == mergeTag:
				return c.Line, "マージキー（<<）"
			}
		}
		if line, what := opaqueNode(c); line != 0 {
			return line, what
		}
	}
	return 0, ""
}

func (d wfDoc) event(name string) (wfEvent, bool) {
	for _, e := range d.events {
		if e.name == name {
			return e, true
		}
	}
	return wfEvent{}, false
}

func (j wfJob) get(key string) (*yaml.Node, *yaml.Node) { return lookup(j.node, key) }

// treeChecks は、線の検証が呼ぶ検査を宣言の順に返します。どれを呼ぶかは checksdecl の TreeChecks が決めます。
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

// directFindings は、ruleset が直接 required とする各 context について、報告する job がちょうど1つ在り、その job と
// workflow が context を取りこぼさない形であることを検査します（決定16・19）。同じ context を複数の ruleset が
// 名指すときは、最初に名指したファイルへ報告する。印の集合が deploy-env か deploy-env:<env> の context の workflow には、
// pull_request の types に [baseTypes] を課す（workflow ごとに1度。線の検証の workflow は pull_request で起動しないので
// 除く）。b は、デプロイブランチの ruleset が名指すブランチを印の集合へ直すのに使う。
func directFindings(contexts []requiredchecks.Context, docs []wfDoc, b branchdecl.Branches) []lintreport.Finding {
	var findings []lintreport.Finding
	typed := map[string]bool{}
	order, first, files := groupContexts(contexts)
	for _, name := range order {
		c := first[name]
		want, msg := wantSet(files[name], b)
		one := oneDeployBranch(files[name])
		if msg != "" {
			findings = append(findings, lintreport.Finding{
				File: c.File, Line: 1,
				Message: fmt.Sprintf("required context `%s` %s", name, msg),
			})
			want = setAny
		}

		got, n := directReporterFindings(name, want, one, docs, b, typed)
		findings = append(findings, got...)
		if n != 1 {
			findings = append(findings, lintreport.Finding{
				File: c.File, Line: 1,
				Message: fmt.Sprintf("required context `%s` を報告する job は 1 件必要です（実際: %d）", name, n),
			})
		}
	}
	return findings
}

// groupContexts は、contexts の名前を最初に現れた順（order）で返し、名前ごとに最初の context（first）と、それを
// required とする ruleset の宣言のファイルの一覧（files）を添えます。
func groupContexts(contexts []requiredchecks.Context) (order []string, first map[string]requiredchecks.Context, files map[string][]string) {
	first = map[string]requiredchecks.Context{}
	files = map[string][]string{}
	for _, c := range contexts {
		if _, ok := first[c.Name]; !ok {
			first[c.Name] = c
			order = append(order, c.Name)
		}
		files[c.Name] = append(files[c.Name], c.File)
	}
	return order, first, files
}

// directReporterFindings は、docs の中の id が name の job ごとの [directJobFindings] と、その job の workflow が
// pull_request で起動し want が deploy-env の集合なら [baseTypes] の types の違反（typed に記録した workflow ごとに1度、
// 線の検証の workflow を除く）を返し、そうした job の数を添えます。
func directReporterFindings(name, want string, one bool, docs []wfDoc, b branchdecl.Branches, typed map[string]bool) ([]lintreport.Finding, int) {
	var findings []lintreport.Finding
	n := 0
	for _, d := range docs {
		for _, j := range d.jobs {
			if j.id != name {
				continue
			}
			n++
			findings = append(findings, directJobFindings(name, want, one, d, j, canonicalSet(b))...)
			if _, pr := d.event("pull_request"); pr && deploySet(want) && filepath.Base(d.file) != lineVerifyFile && !typed[d.file] {
				typed[d.file] = true
				findings = append(findings, typesFindings(d, baseTypes)...)
			}
		}
	}
	return findings, n
}

// setNone と setAny は、[rulesetSet] と [directJobFindings] が使う、印の集合の代わりの値。setNone は branches を
// 置けないこと、setAny は印さえあれば集合を問わないことを表す。
const (
	setNone = ""
	setAny  = "*"
)

// rulesetSet は、ruleset の宣言 file が required とする context の workflow が、pull_request の branches に置ける印の
// 集合の種類を返します。線の ruleset は gate、env を持つデプロイブランチの ruleset は deploy-env（どの env かは
// [wantSet] が決める）で、ほかは branches を置けない。
func rulesetSet(file string) string {
	base := filepath.Base(file)
	switch {
	case base == linesRulesetFile:
		return setGate
	case strings.HasPrefix(base, deployRulesetStem):
		return setDeployEnv
	}
	return setNone
}

// deployBranchOf は、デプロイブランチの ruleset の宣言 file（repo-settings が生成する deploy-<branch>.json）の
// ブランチを返します。
func deployBranchOf(file string) string {
	return strings.TrimSuffix(strings.TrimPrefix(filepath.Base(file), deployRulesetStem), ".json")
}

// wantSet は、context を required とする ruleset の宣言 files から、報告する workflow の pull_request の branches に
// 置く印の集合を返します。デプロイブランチの ruleset だけが required とするなら、その起動先は required とする
// ブランチとちょうど一致しなければならない —— 起動しない宛先では報告されずに merge を止め、余分な宛先で skip された
// 同じ名前の check は、同じ commit の別の Pull Request の required を成功として満たす（決定16・38）。env を持つ
// デプロイブランチのすべてなら deploy-env、1つなら deploy-env:<env> である。印の集合で表せないときは、空の集合と
// 違反の文を返す。
func wantSet(files []string, b branchdecl.Branches) (string, string) {
	kinds := map[string]bool{}
	for _, f := range files {
		kinds[rulesetSet(f)] = true
	}
	if len(kinds) > 1 {
		return "", "を、対象の集合が違う ruleset が required としています。報告する workflow の branches を1つの集合に揃えられません"
	}
	if !kinds[setDeployEnv] {
		return rulesetSet(files[0]), ""
	}
	want := map[string]bool{}
	for _, f := range files {
		want[deployBranchOf(f)] = true
	}
	var all []string
	for _, d := range b.Deploy {
		if d.Env != "" {
			all = append(all, d.Branch)
		}
	}
	if len(all) == len(want) && !slices.ContainsFunc(all, func(br string) bool { return !want[br] }) {
		return setDeployEnv, ""
	}
	if len(want) == 1 {
		for br := range want {
			if d, ok := b.DeployForBranch(br); ok {
				return workflow.SetDeployEnvOf + d.Env, ""
			}
			return "", fmt.Sprintf("を required とする ruleset のブランチ %s が、branches.json の env を持つデプロイブランチにありません", br)
		}
	}
	names := slices.Sorted(maps.Keys(want))
	return "", fmt.Sprintf("を required とするデプロイブランチ [%s] は、env を持つデプロイブランチのすべてでも1つでもなく、印の集合で表せません", strings.Join(names, ", "))
}

// canonicalSet は、印の集合を [wantSet] の返す名前へ直す関数を返します。env を持つデプロイブランチが1つだけなら、
// その env の deploy-env:<env> は deploy-env と同じ集合に展開されるので、deploy-env と読む。
func canonicalSet(b branchdecl.Branches) func(string) string {
	return func(set string) string {
		env, ok := workflow.DeployEnvOf(set)
		if !ok {
			return set
		}
		var envs []string
		for _, d := range b.Deploy {
			if d.Env != "" {
				envs = append(envs, d.Env)
			}
		}
		if len(envs) == 1 && envs[0] == env {
			return setDeployEnv
		}
		return set
	}
}

// oneDeployBranch は、context を required とする ruleset の宣言 files が、デプロイブランチの ruleset ちょうど1つ（同じ
// ファイルの重複を除く）であるかを返します。
func oneDeployBranch(files []string) bool {
	seen := map[string]bool{}
	for _, f := range files {
		if rulesetSet(f) != setDeployEnv {
			return false
		}
		seen[deployBranchOf(f)] = true
	}
	return len(seen) == 1
}

// deploySet は、印の集合 set が env を持つデプロイブランチの集合（deploy-env か deploy-env:<env>）かを返します。
func deploySet(set string) bool {
	_, of := workflow.DeployEnvOf(set)
	return set == setDeployEnv || of
}

// linesRulesetFindings は、線の ruleset の required の context がちょうど gate の1つであることを検査します
// （決定35）。gate のほかの context は、gate が呼ぶ検査と二重に required になるか、gate の workflow の外で報告される。
func linesRulesetFindings(in gateInput) []lintreport.Finding {
	var got []string
	for _, c := range in.contexts {
		if filepath.Base(c.File) == linesRulesetFile {
			got = append(got, c.Name)
		}
	}
	if len(got) == 1 && got[0] == gateJob {
		return nil
	}
	return []lintreport.Finding{{
		File: filepath.Join(in.rulesetsDir, linesRulesetFile), Line: 1,
		Message: fmt.Sprintf("線の ruleset の required context は `%s` の1つだけにします（実際: [%s]）", gateJob, strings.Join(got, ", ")),
	}}
}

// directJobFindings は、直接 required の context を報告する job 1つを検査します。set は、その workflow の
// pull_request の branches に置ける印の集合（[rulesetSet]）。線の検証の workflow の起動条件は
// [lineVerifyTriggerFindings] が見る。one が真（context を required とするデプロイブランチが1つ）なら、workflow の起動を
// pull_request だけにし、その branches の印を必須にする —— branches が無いか、ほかのイベントでも起動すると、同じ head
// の commit のほかの宛先の run が、その宛先の名前の check を付ける。env を持つデプロイブランチが1つだけの宣言でも同じ
// である（デプロイブランチでない base の Pull Request でも起動する）。
func directJobFindings(context, set string, one bool, d wfDoc, j wfJob, canon func(string) string) []lintreport.Finding {
	var findings []lintreport.Finding
	add := func(line int, format string, args ...any) {
		findings = append(findings, lintreport.Finding{
			File: d.file, Line: line,
			Message: fmt.Sprintf("required context `%s` ", context) + fmt.Sprintf(format, args...),
		})
	}

	directShapeFindings(d, j, add)

	single := one
	if filepath.Base(d.file) == lineVerifyFile {
		// 線の検証の context は、線への push で報告する（決定37・38）。
		if single && context != lineGateJob {
			add(j.line, "を %s が報告しています。宛先1つの context は、その宛先宛の Pull Request で起動する workflow が報告します", lineVerifyFile)
		}
		return findings
	}
	pr, ok := d.event("pull_request")
	if !ok {
		add(1, "の workflow に pull_request トリガーがありません")
		return findings
	}
	if single {
		prOnlyFindings(d, add)
	}
	directPRFindings(set, single, d, pr, canon, add)
	return findings
}

// directShapeFindings は、直接 required の context を報告する job j が reusable workflow を呼ばず、name: を持たず、
// その workflow d が workflow_call を持たないことを検査します。どれも、報告される context の名前を job の ID から変える。
func directShapeFindings(d wfDoc, j wfJob, add func(int, string, ...any)) {
	if k, _ := j.get("uses"); k != nil {
		add(k.Line, "を報告する job が reusable workflow を呼んでいます。報告される context が `<caller> / <job>` になります")
	}
	if e, ok := d.event("workflow_call"); ok {
		add(e.line, "の workflow が workflow_call を持っています。呼ばれた job は caller の名前を前に付けて報告されます")
	}
	if k, _ := j.get("name"); k != nil {
		add(k.Line, "を報告する job に name: を置かないでください。報告される context が job の ID と違う名前になります")
	}
}

// prOnlyFindings は、workflow d の pull_request でないイベントを、宛先1つの context の workflow の違反として報せます。
func prOnlyFindings(d wfDoc, add func(int, string, ...any)) {
	for _, e := range d.events {
		if e.name != "pull_request" {
			add(e.line, "の workflow が %s でも起動します。宛先1つの context の workflow は pull_request だけで起動します", e.name)
		}
	}
}

// directPRFindings は、workflow d の pull_request のイベント pr のフィルタを検査します。paths 系と branches-ignore を
// 置けず、branches は印の集合 set の印を持たなければならない。single が真なら branches を必須にする。
func directPRFindings(set string, single bool, d wfDoc, pr wfEvent, canon func(string) string, add func(int, string, ...any)) {
	if emptyEvent(pr.value) {
		if single {
			add(pr.line, "の workflow の pull_request に branches がありません。印 `# branch-set: %s` で宛先1つに限ります", set)
		}
		return
	}
	if pr.value.Kind != yaml.MappingNode {
		add(pr.line, "の workflow の pull_request の値を読めません。フィルタを置くならマッピングで書きます")
		return
	}
	branched := false
	for i := 0; i+1 < len(pr.value.Content); i += 2 {
		k := pr.value.Content[i]
		switch k.Value {
		case "paths", "paths-ignore", "branches-ignore":
			add(k.Line, "の pull_request に `%s` が残っています（起動しなかった check は未報告のままマージを止めます）", k.Value)
		case "branches":
			branched = true
			branchMarkerFindings(set, d, k, canon, add)
		}
	}
	if single && !branched {
		add(pr.line, "の workflow の pull_request に branches がありません。印 `# branch-set: %s` で宛先1つに限ります", set)
	}
}

// branchMarkerFindings は、pull_request の branches のキー k の行が、印の集合 set と同じ集合の印
// `# branch-set: <集合>` を持つことを検査します。canon は印の集合を正規の名前へ直す。
func branchMarkerFindings(set string, d wfDoc, k *yaml.Node, canon func(string) string, add func(int, string, ...any)) {
	var m []string
	if k.Line >= 1 && k.Line <= len(d.lines) {
		m = branchSetMarker.FindStringSubmatch(d.lines[k.Line-1])
	}
	switch {
	case m == nil:
		add(k.Line, "の pull_request の branches が、印 `# branch-set: <集合>` で branches.json から生成した一覧ではありません")
	case set == setNone:
		add(k.Line, "の pull_request に branches があります。この context を required とする ruleset の対象は、印の集合で表せません")
	case set != setAny && canon(m[1]) != set:
		add(k.Line, "の pull_request の branches の印は `# branch-set: %s` にします（実際: %s）。context を required とする ruleset の対象と同じ集合です", set, m[1])
	}
}

// gateWorkflowFindings は、gate の workflow の call-* の job の集合が宣言の検査と両方向で一致し、判定の job が
// それらをすべて受け取り、取り消されても走る形であることを検査します（決定17-19・37）。byName は、call-* が呼ぶ
// workflow を secrets: の検査のために引く。
func gateWorkflowFindings(s gateSpec, d wfDoc, checksPath string, byName map[string]wfDoc) []lintreport.Finding {
	var findings []lintreport.Finding
	add := func(line int, format string, args ...any) {
		findings = append(findings, lintreport.Finding{File: d.file, Line: line, Message: fmt.Sprintf(format, args...)})
	}

	for _, key := range []string{"env", "defaults"} {
		if k, _ := lookup(d.root, key); k != nil {
			add(k.Line, "%s の最上位に %s: を置けません。判定の step の環境・shell・場所を替えます", s.file, key)
		}
	}
	if len(s.types) > 0 {
		findings = append(findings, typesFindings(d, s.types)...)
	}

	if s.scheduled && len(s.checks) == 0 {
		add(1, "%s の tree の検査が0件です。定期の検証が何も走らせません", checksPath)
	}

	jobs := classifyGateJobs(s, d)
	callers, wantIDs := callerSetFindings(s, d, checksPath, byName, jobs.callers)
	findings = append(findings, callers...)
	return append(findings, fixedJobFindings(s, d, jobs, wantIDs)...)
}

// gateJobs は、gate の形の workflow の job を役割ごとに分けたもの。
type gateJobs struct {
	judges, changes, notifies, setups, waits, callers []wfJob
}

// classifyGateJobs は、d の job を、s の形での役割ごとに分けます。
func classifyGateJobs(s gateSpec, d wfDoc) gateJobs {
	var g gateJobs
	for _, j := range d.jobs {
		switch {
		case s.setup != "" && j.id == s.setup:
			g.setups = append(g.setups, j)
		case s.wait != "" && j.id == s.wait:
			g.waits = append(g.waits, j)
		case s.scheduled && j.id == notifyFailureJob:
			g.notifies = append(g.notifies, j)
		case !s.scheduled && j.id == s.job:
			g.judges = append(g.judges, j)
		case s.gated && j.id == changesJob:
			g.changes = append(g.changes, j)
		case strings.HasPrefix(j.id, checksdecl.CallerPrefix):
			g.callers = append(g.callers, j)
		}
	}
	return g
}

// callerSetFindings は、call-* の job の集合が s の検査と両方向で一致し、各々が s の形であることを検査し、検査ごとの
// job の id の並びも返します。
func callerSetFindings(s gateSpec, d wfDoc, checksPath string, byName map[string]wfDoc, callers []wfJob) ([]lintreport.Finding, []string) {
	var findings []lintreport.Finding
	add := func(line int, format string, args ...any) {
		findings = append(findings, lintreport.Finding{File: d.file, Line: line, Message: fmt.Sprintf(format, args...)})
	}

	want := make(map[string]checksdecl.Check, len(s.checks))
	wantIDs := make([]string, 0, len(s.checks))
	for _, c := range s.checks {
		id := checksdecl.CallerPrefix + c.Name
		want[id] = c
		wantIDs = append(wantIDs, id)
	}
	if s.callers != nil {
		return regionCallerFindings(s, d, checksPath, byName, callers), wantIDs
	}
	got := map[string]bool{}
	for _, j := range callers {
		c, ok := want[j.id]
		if !ok {
			add(j.line, "job `%s` は %s に無い検査を呼んでいます", j.id, checksPath)
			continue
		}
		got[j.id] = true
		findings = append(findings, callerJobFindings(s, d.file, j, c, byName)...)
	}
	for _, id := range wantIDs {
		if !got[id] {
			add(1, "%s の検査 `%s` を呼ぶ job `%s` がありません", checksPath, strings.TrimPrefix(id, checksdecl.CallerPrefix), id)
		}
	}
	if len(callers) != len(wantIDs) {
		add(1, "%s* の job は %d 件、%s の検査は %d 件です", checksdecl.CallerPrefix, len(callers), checksPath, len(wantIDs))
	}
	return findings, wantIDs
}

// regionCallerFindings は、check-callers の対象の workflow d の call-* の job を、区間の字面（[regionFindings]）・配置
// （[placementFindings]）・件数で照らし、呼ばれる workflow を s.calledShape で検査します。
func regionCallerFindings(s gateSpec, d wfDoc, checksPath string, byName map[string]wfDoc, callers []wfJob) []lintreport.Finding {
	findings := regionFindings(s, d, checksPath, byName)
	findings = append(findings, placementFindings(s, d, callers)...)
	if len(callers) != len(s.checks) {
		findings = append(findings, lintreport.Finding{File: d.file, Line: 1, Message: fmt.Sprintf(
			"%s* の job は %d 件、%s の検査は %d 件です。call-* の job は check-callers の区間の外に置けません", checksdecl.CallerPrefix, len(callers), checksPath, len(s.checks))})
	}
	if s.calledShape == nil {
		return findings
	}
	for _, c := range s.checks {
		if called, ok := byName[c.Workflow]; ok {
			findings = append(findings, s.calledShape(called)...)
		}
	}
	return findings
}

// regionFindings は、d の check-callers の区間（lib/checkcallers の印の間）が、s.decl から作ったものと字面で同じであることを
// 検査します。呼ぶ workflow・権限・secrets・needs・if: の形は区間の生成が持つ。区間の外の集める job の needs の残りと
// if: は、[fixedJobFindings] が見る。
func regionFindings(s gateSpec, d wfDoc, checksPath string, byName map[string]wfDoc) []lintreport.Finding {
	one := func(line int, format string, args ...any) []lintreport.Finding {
		return []lintreport.Finding{{File: d.file, Line: line, Message: fmt.Sprintf(format, args...)}}
	}
	got, err := s.callers.Extract([]byte(strings.Join(d.lines, "\n")))
	if err != nil {
		return one(1, "%s の check-callers の印を読めません: %v", s.file, err)
	}
	if len(s.checks) == 0 {
		return nil
	}
	read := func(w string) ([]byte, error) {
		c, ok := byName[w]
		if !ok {
			return nil, xerrors.Wrapf(errNoCalled, "%s", w)
		}
		return []byte(strings.Join(c.lines, "\n")), nil
	}
	want, err := checkcallers.Render(*s.callers, s.decl, read)
	if xerrors.Is(err, errNoCalled) {
		return nil // 無い・読めない呼ばれる workflow は calledFindings と parseWorkflow が指摘する
	}
	if err != nil {
		return one(1, "%s の check-callers の区間を %s から作れません: %v", s.file, checksPath, err)
	}
	var findings []lintreport.Finding
	for _, r := range []struct{ kind, got, want string }{
		{checkcallers.JobsKind, got.Jobs, want.Jobs},
		{checkcallers.NeedsKind, got.Needs, want.Needs}, // needs の区間を持たない workflow では、どちらも空
	} {
		if r.got != r.want {
			findings = append(findings, one(markerLine(d.lines, r.kind),
				"%s の check-callers の %s の区間が、%s から作ったものと違います。make check-callers-apply で書き直します", s.file, r.kind, checksPath)...)
		}
	}
	return findings
}

// placementFindings は、call-* の job と、集める job の needs の call-* の項が、実際に check-callers の区間の行の中に在ることを
// 検査します。区間は行で読むので、印と本文を YAML の文字列の中へ置き、実の job を区間の外に書くと、字面と件数は一致したまま
// 実の job が照らされない。
func placementFindings(s gateSpec, d wfDoc, callers []wfJob) []lintreport.Finding {
	findings := jobPlacement(d, callers)
	for _, j := range d.jobs {
		if j.id == s.callers.Collector {
			findings = append(findings, needsPlacement(d, j)...)
		}
	}
	return findings
}

// jobPlacement は、call-* の job callers が d の check-callers の jobs の区間の行の中に在ることを検査します。
func jobPlacement(d wfDoc, callers []wfJob) []lintreport.Finding {
	begin, end, ok := regionSpan(d.lines, checkcallers.JobsKind)
	if !ok {
		return nil
	}
	var findings []lintreport.Finding
	for _, j := range callers {
		if j.line <= begin || j.line >= end {
			findings = append(findings, lintreport.Finding{File: d.file, Line: j.line,
				Message: fmt.Sprintf("job `%s` が check-callers の jobs の区間（%d-%d 行目）の外にあります", j.id, begin, end)})
		}
	}
	return findings
}

// needsPlacement は、集める job j の needs が並びで、その call-* の項が d の check-callers の needs の区間の行の中に在ることを
// 検査します。null の needs（区間が空）は並びとみなす。
func needsPlacement(d wfDoc, j wfJob) []lintreport.Finding {
	begin, end, ok := regionSpan(d.lines, checkcallers.NeedsKind)
	_, nv := j.get("needs")
	if !ok || nv == nil || nv.Kind == yaml.ScalarNode && nv.ShortTag() == nullTag {
		return nil
	}
	if nv.Kind != yaml.SequenceNode {
		return []lintreport.Finding{{File: d.file, Line: nv.Line,
			Message: fmt.Sprintf("job `%s` の needs: が並びでなく、check-callers の needs の区間に置かれていません", j.id)}}
	}
	var findings []lintreport.Finding
	for _, n := range nv.Content {
		if strings.HasPrefix(n.Value, checksdecl.CallerPrefix) && (n.Line <= begin || n.Line >= end) {
			findings = append(findings, lintreport.Finding{File: d.file, Line: n.Line,
				Message: fmt.Sprintf("job `%s` の needs の `%s` が check-callers の needs の区間（%d-%d 行目）の外にあります", j.id, n.Value, begin, end)})
		}
	}
	return findings
}

// regionSpan は、lines の check-callers の kind の区間の始まりと終わりの印の行番号を返します。無ければ ok が偽。
func regionSpan(lines []string, kind string) (begin, end int, ok bool) {
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if begin == 0 && t == "# check-callers:begin "+kind {
			begin = i + 1
			continue
		}
		if begin != 0 && t == "# check-callers:end" {
			return begin, i + 1, true
		}
	}
	return 0, 0, false
}

// markerLine は、lines の check-callers の kind の始まりの印の行番号を返します。無ければ 1。
func markerLine(lines []string, kind string) int {
	for i, l := range lines {
		if strings.TrimSpace(l) == "# check-callers:begin "+kind {
			return i + 1
		}
	}
	return 1
}

// oneJobFormat は、決まった役割の job がちょうど1つでないことの文。
const oneJobFormat = "job `%s` は 1 件必要です（実際: %d）"

// fixedJobFindings は、s の形が求める決まった役割の job（changes・取り除きの job・通知・判定）を検査します。
func fixedJobFindings(s gateSpec, d wfDoc, g gateJobs, wantIDs []string) []lintreport.Finding {
	var findings []lintreport.Finding
	missing := func(id string, n int) {
		findings = append(findings, lintreport.Finding{File: d.file, Line: 1, Message: fmt.Sprintf(oneJobFormat, id, n)})
	}

	if s.gated {
		if len(g.changes) != 1 {
			missing(changesJob, len(g.changes))
		} else {
			findings = append(findings, stepFindings(changesJob, d, g.changes[0], changesStep)...)
		}
	}

	switch {
	case s.setup != "":
		if len(g.setups) != 1 {
			missing(s.setup, len(g.setups))
		}
		return findings
	case s.scheduled:
		if len(g.notifies) != 1 {
			missing(notifyFailureJob, len(g.notifies))
			return findings
		}
		return append(findings, notifyFailureFindings(d.file, g.notifies[0], wantIDs)...)
	}

	if s.wait != "" {
		if len(g.waits) != 1 {
			missing(s.wait, len(g.waits))
		} else {
			findings = append(findings, waitFindings(d, g.waits[0])...)
		}
	}
	if len(g.judges) != 1 {
		missing(s.job, len(g.judges))
		return findings
	}
	findings = append(findings, judgeFindings(s.job, d.file, g.judges[0], append(append([]string{}, s.fixed...), wantIDs...))...)
	return append(findings, stepFindings(s.job, d, g.judges[0], s.step)...)
}

// waitKeys は、待つだけの job に置ける key。needs と if は待ちの始まりを遅らせるか skip させ、continue-on-error・uses・
// strategy・container・services・env・environment・outputs は、待つだけの job に要らない振る舞いを足す。
var waitKeys = []string{"runs-on", "timeout-minutes", "permissions", "steps"}

// waitRun は、待つだけの job の step の run:。秒は1〜3桁。
var waitRun = regexp.MustCompile(`^sleep [1-9][0-9]{0,2}$`)

// waitFindings は、call-* の job が待つ job j が、待つだけの形であることを検査します。key は [waitKeys] だけ、permissions は
// すべて none、steps は egress が生成した bullfrog の三つ組のほかに `sleep <秒>` だけの step をちょうど1つ持つ。待ちが
// 取り消されるか落ちれば、待つ側の call-* の job は skipped になり、判定の job（成功だけを数える）は通らない。
func waitFindings(d wfDoc, j wfJob) []lintreport.Finding {
	var findings []lintreport.Finding
	add := func(line int, format string, args ...any) {
		findings = append(findings, lintreport.Finding{File: d.file, Line: line, Message: fmt.Sprintf("job `%s` ", j.id) + fmt.Sprintf(format, args...)})
	}
	for i := 0; i+1 < len(j.node.Content); i += 2 {
		if k := j.node.Content[i]; !slices.Contains(waitKeys, k.Value) {
			add(k.Line, "に %s: を置けません。待つだけの job に置ける key は %s です", k.Value, strings.Join(waitKeys, ", "))
		}
	}
	if k, v := j.get("permissions"); k == nil || !allNone(v) {
		add(j.line, "の permissions は、権限を1行ずつ `none` で書きます（例 `contents: none`）。待つだけの job は権限を要りません")
	}
	_, steps := j.get("steps")
	if steps == nil || steps.Kind != yaml.SequenceNode {
		add(j.line, "に steps の一覧がありません")
		return findings
	}
	rest := steps.Content[generatedTriple(d, j, steps):]
	waits := 0
	for _, st := range rest {
		_, r := lookup(st, "run")
		if r == nil || r.Kind != yaml.ScalarNode || !waitRun.MatchString(strings.TrimSpace(r.Value)) || !onlyKeys(st, "name", "run") {
			add(st.Line, "の step は、egress の生成した三つ組のほかに `name` と `run: sleep <秒>` だけを持つものにします")
			continue
		}
		waits++
	}
	if waits != 1 {
		add(j.line, "に `sleep <秒>` の step は 1 件必要です（実際: %d）", waits)
	}
	return findings
}

// generatedTriple は、job j の steps の先頭の3つが egress の生成した三つ組なら 3 を、そうでなければ 0 を返します。三つ組の
// 検出（harden.GeneratedLines）は行で step を分けるので、YAML の先頭の3つの step が、行で分けた先頭の3つと同じ行から
// 始まるときだけ飛ばす —— 行で分けると見えない書き方の step を三つ組の前に置くと、飛ばす step がずれる。
func generatedTriple(d wfDoc, j wfJob, steps *yaml.Node) int {
	if len(hardenLines(d, j.id)) == 0 || len(steps.Content) < 3 {
		return 0
	}
	for _, wj := range workflow.SplitJobs(strings.Join(d.lines, "\n")).Jobs {
		if wj.ID != j.id {
			continue
		}
		split := workflow.SplitSteps(wj)
		for i := range 3 {
			if len(split[i].Lines) == 0 || split[i].Lines[0].Number != steps.Content[i].Line {
				return 0
			}
		}
		return 3
	}
	return 0
}

// allNone は、permissions の値 v が、1つ以上の権限をすべて none とする mapping であるかを返します。1行の {} は
// contents-write-lint が読めないので使わない。
func allNone(v *yaml.Node) bool {
	if v == nil || v.Kind != yaml.MappingNode || len(v.Content) == 0 {
		return false
	}
	for i := 1; i < len(v.Content); i += 2 {
		if v.Content[i].Kind != yaml.ScalarNode || v.Content[i].Value != "none" {
			return false
		}
	}
	return true
}

// onlyKeys は、mapping m の key が keys のどれかだけであるかを返します。
func onlyKeys(m *yaml.Node, keys ...string) bool {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if !slices.Contains(keys, m.Content[i].Value) {
			return false
		}
	}
	return true
}

// callerJobFindings は、call-* の job 1つの uses: が宣言の workflow を名指し、job と呼ばれる workflow が s の callerShape と
// calledShape の形であることを検査します。
func callerJobFindings(s gateSpec, file string, j wfJob, c checksdecl.Check, byName map[string]wfDoc) []lintreport.Finding {
	var findings []lintreport.Finding
	_, uses := j.get("uses")
	if exp := localWorkflowPrefix + c.Workflow; uses == nil || uses.Kind != yaml.ScalarNode || uses.Value != exp {
		findings = append(findings, lintreport.Finding{File: file, Line: j.line, Message: fmt.Sprintf("job `%s` の uses: は `%s` にします", j.id, exp)})
	}
	if s.callerShape != nil {
		findings = append(findings, s.callerShape(file, j)...)
	}
	if called, ok := byName[c.Workflow]; ok && s.calledShape != nil {
		findings = append(findings, s.calledShape(called)...)
	}
	return findings
}

const notifyIf = "always() && github.event_name == 'schedule' && (contains(needs.*.result, 'failure') || contains(needs.*.result, 'cancelled'))"

// notifyFailureFindings は、定期の検証の失敗の通知の job の uses・needs・if: を検査します。
func notifyFailureFindings(file string, j wfJob, wantIDs []string) []lintreport.Finding {
	var findings []lintreport.Finding
	add := func(line int, format string, args ...any) {
		findings = append(findings, lintreport.Finding{File: file, Line: line, Message: fmt.Sprintf("job `%s` ", j.id) + fmt.Sprintf(format, args...)})
	}
	if _, uses := j.get("uses"); uses == nil || uses.Kind != yaml.ScalarNode || uses.Value != localWorkflowPrefix+notifyWorkflow {
		add(j.line, "の uses: は `%s` にします", localWorkflowPrefix+notifyWorkflow)
	}
	notifyNeedsFindings(j, wantIDs, add)
	notifyWithFindings(j, add)
	k, v := j.get("if")
	switch {
	case k == nil:
		add(j.line, "に if: がありません。`${{ %s }}` にします", notifyIf)
	case v.Kind != yaml.ScalarNode || unwrapExpr(v.Value) != notifyIf:
		add(k.Line, "の if: は `${{ %s }}` にします", notifyIf)
	}
	return findings
}

// notifyNeedsFindings は、通知の job j の needs: が wantIDs（すべての call-* の job）とちょうど一致することを検査します。
func notifyNeedsFindings(j wfJob, wantIDs []string, add func(int, string, ...any)) {
	nk, nv := j.get("needs")
	if nk == nil {
		add(j.line, "に needs: がありません。すべての %s* の job を置きます", checksdecl.CallerPrefix)
		return
	}
	needs, ok := needsOf(nv)
	if !ok {
		add(nk.Line, "の needs: を読めません")
		return
	}
	got := map[string]bool{}
	for _, n := range needs {
		got[n] = true
	}
	for _, id := range wantIDs {
		if !got[id] {
			add(nk.Line, "の needs: に `%s` がありません。その検査が落ちても通知されません", id)
		}
	}
	if len(got) != len(wantIDs) || len(needs) != len(wantIDs) {
		add(nk.Line, "の needs: は %s* の job ちょうど %d 件にします（実際: %d 件）", checksdecl.CallerPrefix, len(wantIDs), len(needs))
	}
}

// notifyWithFindings は、通知の job j の with: が `failed-job` を空でない文字列のリテラルで渡し、失敗のモードのほかの
// 入力を渡さないことを検査します。定期実行の成功時は通知の job が起動しないので、通知に要る入力はここで確かめる。
func notifyWithFindings(j wfJob, add func(int, string, ...any)) {
	wk, wv := j.get("with")
	if wk == nil {
		add(j.line, "に with: がありません。`failed-job` を渡します")
		return
	}
	if fk, fv := lookup(wv, "failed-job"); fk == nil || fv.Kind != yaml.ScalarNode || fv.ShortTag() != "!!str" || strings.TrimSpace(fv.Value) == "" || strings.Contains(fv.Value, "${{") {
		add(wk.Line, "の with: に、`failed-job` を空でない文字列のリテラルで渡します（式は空に評価されうる）")
	}
	for _, other := range []string{"detected", "succeeded-job"} {
		if ok, _ := lookup(wv, other); ok != nil {
			add(ok.Line, "の with: に `%s` を渡せません。失敗のモードだけを使います", other)
		}
	}
}

// scheduledTriggerFindings は、定期の検証の workflow の起動のイベントを検査します。
func scheduledTriggerFindings(d wfDoc) []lintreport.Finding {
	var findings []lintreport.Finding
	if e, ok := d.event("schedule"); !ok {
		findings = append(findings, lintreport.Finding{File: d.file, Line: 1, Message: scheduledVerifyFile + " に schedule トリガーがありません"})
	} else if !dailySchedule(e.value) {
		findings = append(findings, lintreport.Finding{File: d.file, Line: e.line, Message: scheduledVerifyFile + " の schedule は、1日1回の cron（`- cron: '<分> <時> * * *'`）をちょうど1つにします"})
	}
	if _, ok := d.event("workflow_dispatch"); !ok {
		findings = append(findings, lintreport.Finding{File: d.file, Line: 1, Message: scheduledVerifyFile + " に workflow_dispatch トリガーがありません。手で走らせ直せません"})
	}
	for _, e := range d.events {
		if e.name != "schedule" && e.name != "workflow_dispatch" {
			findings = append(findings, lintreport.Finding{
				File: d.file, Line: e.line,
				Message: fmt.Sprintf("%s は schedule と workflow_dispatch のほかのイベント（%s）で起動できません", scheduledVerifyFile, e.name),
			})
		}
	}
	return findings
}

var dailyCron = regexp.MustCompile(`^([0-9]|[1-5][0-9]) ([0-9]|1[0-9]|2[0-3]) \* \* \*$`)

func dailySchedule(v *yaml.Node) bool {
	if v == nil || v.Kind != yaml.SequenceNode || len(v.Content) != 1 {
		return false
	}
	item := v.Content[0]
	if item.Kind != yaml.MappingNode || len(item.Content) != 2 || item.Content[0].Value != "cron" {
		return false
	}
	return item.Content[1].Kind == yaml.ScalarNode && dailyCron.MatchString(item.Content[1].Value)
}

// typesFindings は、workflow d の pull_request の types が types をすべて含むことを検査します。types を置かないと
// GitHub の既定（opened・synchronize・reopened）になる。
func typesFindings(d wfDoc, types []string) []lintreport.Finding {
	line := 1
	got := map[string]bool{}
	if pr, ok := d.event("pull_request"); ok {
		line = pr.line
		if k, v := lookup(pr.value, "types"); k != nil {
			line = k.Line
			switch v.Kind {
			case yaml.ScalarNode:
				got[v.Value] = true
			case yaml.SequenceNode:
				for _, e := range v.Content {
					got[e.Value] = true
				}
			}
		}
	}
	var missing []string
	for _, t := range types {
		if !got[t] {
			missing = append(missing, t)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return []lintreport.Finding{{
		File: d.file, Line: line,
		Message: fmt.Sprintf("%s の pull_request の types は %s を含めます（無いもの: %s）。判定は base に依るので、base の付け替え（edited）でも走り直します",
			filepath.Base(d.file), strings.Join(types, ", "), strings.Join(missing, ", ")),
	}}
}

// stepFindings は、job j の steps に make の入口 s.run をちょうど1つ起動する step が在り、job と step が判定の
// 失敗を成功へ変えず、make の振る舞いを替えない形であることを検査します。job は continue-on-error・env・defaults・
// container を持たず、判定の step は s.keys の key だけを持ち、env は s.env の key だけを持つ。判定の step より前の
// step は、egress が生成した bullfrog の三つ組（harden.GeneratedLines）のほかに run: を持たない —— run: は
// $GITHUB_ENV へ書いて判定の step の環境を替えられる。run: は字面で一致させるので、`||` や `;` の後続は一致しない。
func stepFindings(id string, d wfDoc, j wfJob, s stepSpec) []lintreport.Finding {
	var findings []lintreport.Finding
	add := func(line int, format string, args ...any) {
		findings = append(findings, lintreport.Finding{File: d.file, Line: line, Message: fmt.Sprintf("job `%s` ", id) + fmt.Sprintf(format, args...)})
	}

	judgeJobKeyFindings(j, add)
	_, steps := j.get("steps")
	if steps == nil || steps.Kind != yaml.SequenceNode {
		add(j.line, "に steps の一覧がありません。`%s` を起動する step が要ります", s.run)
		return findings
	}
	at, n := judgeStepIndex(steps.Content)
	if n != 1 {
		add(j.line, "の steps に make の入口を起動する step は 1 件必要です（実際: %d）", n)
		return findings
	}
	preJudgeRunFindings(hardenLines(d, j.id), steps.Content[:at], s.inline, add)
	judgeStepFindings(steps.Content[at], s, add)
	return findings
}

// judgeJobKeyFindings は、判定の job j が continue-on-error・env・defaults・container を持たないことを検査します。
func judgeJobKeyFindings(j wfJob, add func(int, string, ...any)) {
	if k, _ := j.get(continueOnErrorKey); k != nil {
		add(k.Line, "に continue-on-error を置けません。判定の失敗が job の成功になります")
	}
	for _, key := range []string{"env", "defaults", "container"} {
		if k, _ := j.get(key); k != nil {
			add(k.Line, "に %s: を置けません。判定の step の環境・shell・場所を替えます", key)
		}
	}
}

// judgeStepIndex は、steps のうち run: が make の入口（[makeTarget]）を起動する step の数 n と、その最後の位置 at を
// 返します。無ければ at は -1。
func judgeStepIndex(steps []*yaml.Node) (at, n int) {
	at = -1
	for i, st := range steps {
		if _, r := lookup(st, "run"); r != nil && r.Kind == yaml.ScalarNode && makeTarget.MatchString(r.Value) {
			at = i
			n++
		}
	}
	return at, n
}

// preJudgeRunFindings は、判定の step より前の steps が、inline の download と同じ step と、egress が生成した行
// （generated）のほかに run: を持たないことを検査します。
func preJudgeRunFindings(generated map[int]bool, steps []*yaml.Node, inline gomodules.Download, add func(int, string, ...any)) {
	for _, st := range steps {
		if inline.MatchNode(st) {
			continue
		}
		if k, _ := lookup(st, "run"); k != nil && !generated[k.Line] {
			add(k.Line, "の判定の step より前の step に run: を置けません。$GITHUB_ENV などで判定の step の環境を替えます")
		}
	}
}

// judgeStepFindings は、判定の step st の run: が s.run と一致し、st が s.keys の key だけを持つことを検査し、env を
// [judgeEnvFindings] で検査します。
func judgeStepFindings(st *yaml.Node, s stepSpec, add func(int, string, ...any)) {
	if _, r := lookup(st, "run"); strings.TrimSpace(r.Value) != s.run {
		add(r.Line, "の判定の step の run: は `%s` にします。後続のコマンドや別の入口は、判定の結果を変えます", s.run)
	}
	for i := 0; i+1 < len(st.Content); i += 2 {
		if k := st.Content[i]; !slices.Contains(s.keys, k.Value) {
			add(k.Line, "の判定の step に %s: を置けません。置ける key は %s です", k.Value, strings.Join(s.keys, ", "))
		}
	}
	judgeEnvFindings(st, s, add)
}

// judgeEnvFindings は、判定の step st の env が s.env の key だけを持ち、s.values の key を持つなら決めた値で持ち、s.needs が真なら
// NEEDS に needs を渡すことを検査します。
func judgeEnvFindings(st *yaml.Node, s stepSpec, add func(int, string, ...any)) {
	envKey, env := lookup(st, "env")
	switch {
	case env == nil:
	case env.Kind != yaml.MappingNode:
		add(envKey.Line, "の判定の step の env: を読めません")
	default:
		for i := 0; i+1 < len(env.Content); i += 2 {
			if k := env.Content[i]; !slices.Contains(s.env, k.Value) {
				add(k.Line, "の判定の step の env に `%s` を置けません。置ける key は %s です", k.Value, strings.Join(s.env, ", "))
			}
		}
	}
	for _, k := range slices.Sorted(maps.Keys(s.values)) {
		if _, v := lookup(env, k); v != nil && (v.Kind != yaml.ScalarNode || strings.TrimSpace(v.Value) != s.values[k]) {
			add(st.Line, "の判定の step の env の %s は `%s` にします", k, s.values[k])
		}
	}
	if !s.needs {
		return
	}
	_, v := lookup(env, "NEEDS")
	if v == nil || v.Kind != yaml.ScalarNode || strings.TrimSpace(v.Value) != needsEnv {
		add(st.Line, "の判定の step の env の NEEDS は `%s` にします", needsEnv)
	}
}

// hardenLines は、workflow d の job id の先頭で egress が生成した bullfrog の三つ組の行の番号を返します。
func hardenLines(d wfDoc, id string) map[int]bool {
	for _, j := range workflow.SplitJobs(strings.Join(d.lines, "\n")).Jobs {
		if j.ID == id {
			return harden.GeneratedLines(j)
		}
	}
	return nil
}

// judgeFindings は、判定の job の needs が want と両方向で一致し、if: が always() であることを検査します。
func judgeFindings(id, file string, j wfJob, want []string) []lintreport.Finding {
	var findings []lintreport.Finding
	add := func(line int, format string, args ...any) {
		findings = append(findings, lintreport.Finding{File: file, Line: line, Message: fmt.Sprintf("job `%s` ", id) + fmt.Sprintf(format, args...)})
	}

	if k, v := j.get("if"); k == nil {
		add(j.line, "に if: がありません。取り消されても走るよう always() にします")
	} else if !isAlways(v) {
		add(k.Line, "の if: は always() にします。ほかの条件は、取り消しや失敗のときに判定を skip させます")
	}

	k, v := j.get("needs")
	if k == nil {
		add(j.line, "に needs: がありません")
		return findings
	}
	needs, ok := needsOf(v)
	if !ok {
		add(k.Line, "の needs: を job の id の一覧として読めません")
		return findings
	}
	have := map[string]bool{}
	for _, n := range needs {
		have[n] = true
	}
	wanted := map[string]bool{}
	for _, w := range want {
		wanted[w] = true
		if !have[w] {
			add(k.Line, "の needs: に `%s` がありません", w)
		}
	}
	for _, n := range needs {
		if !wanted[n] {
			add(k.Line, "の needs: の `%s` は宣言から導かれない job です", n)
		}
	}
	if len(needs) != len(want) {
		add(k.Line, "の needs: は %d 件、宣言から導かれる job は %d 件です", len(needs), len(want))
	}
	return findings
}

// isAlways は、if: の値が always() か ${{ always() }} であるかを返します。
func isAlways(v *yaml.Node) bool {
	if v == nil || v.Kind != yaml.ScalarNode {
		return false
	}
	return unwrapExpr(v.Value) == "always()"
}

// unwrapExpr は、if: の値の前後の空白と、全体を囲む ${{ }} を除きます。
func unwrapExpr(v string) string {
	s := strings.TrimSpace(v)
	if strings.HasPrefix(s, "${{") && strings.HasSuffix(s, "}}") {
		s = strings.TrimSpace(s[3 : len(s)-2])
	}
	return s
}

// needsOf は needs: の単一値と配列を読みます。どちらでもないか、要素がスカラーでなければ false を返します。
func needsOf(v *yaml.Node) ([]string, bool) {
	switch v.Kind {
	case yaml.ScalarNode:
		if v.ShortTag() == nullTag {
			return []string{}, true // check-callers の区間が空のときの、印のコメントだけの needs:
		}
		return []string{v.Value}, true
	case yaml.SequenceNode:
		out := make([]string, 0, len(v.Content))
		for _, e := range v.Content {
			if e.Kind != yaml.ScalarNode {
				return nil, false
			}
			out = append(out, e.Value)
		}
		return out, true
	}
	return nil, false
}

// lineVerifyTriggerFindings は、線の検証の workflow が push だけで起動し、push を path で絞らないことを検査します
// （決定37・38）。ほかのイベントで起動すると、skip された判定の job の check が同じ commit の成功として数えられる。
func lineVerifyTriggerFindings(d wfDoc) []lintreport.Finding {
	var findings []lintreport.Finding
	push := false
	for _, e := range d.events {
		if e.name != "push" {
			findings = append(findings, lintreport.Finding{
				File: d.file, Line: e.line,
				Message: fmt.Sprintf("%s は push のほかのイベント（%s）で起動できません。job `%s` の名前が別のイベントの run に現れます", lineVerifyFile, e.name, lineGateJob),
			})
			continue
		}
		push = true
		if emptyEvent(e.value) {
			continue
		}
		if e.value.Kind != yaml.MappingNode {
			findings = append(findings, lintreport.Finding{
				File: d.file, Line: e.line,
				Message: lineVerifyFile + " の push の値を読めません。フィルタを置くならマッピングで書きます",
			})
			continue
		}
		for i := 0; i+1 < len(e.value.Content); i += 2 {
			if k := e.value.Content[i]; k.Value == "paths" || k.Value == "paths-ignore" {
				findings = append(findings, lintreport.Finding{
					File: d.file, Line: k.Line,
					Message: fmt.Sprintf("%s の push に `%s` があります。線の検証は path で絞りません", lineVerifyFile, k.Value),
				})
			}
		}
	}
	if !push {
		findings = append(findings, lintreport.Finding{File: d.file, Line: 1, Message: lineVerifyFile + " に push トリガーがありません"})
	}
	return findings
}

// calledFindings は、検査の宣言が名指す各 workflow を、宣言の順に1度ずつ検査します。解釈できなかった workflow は
// [gateFindings] が違反として返しているので、ここでは飛ばす。
func calledFindings(in gateInput, byName map[string]wfDoc, failed map[string]bool) []lintreport.Finding {
	var findings []lintreport.Finding
	seen := map[string]bool{}
	for _, c := range in.decl.Checks {
		if seen[c.Workflow] || failed[c.Workflow] {
			continue
		}
		seen[c.Workflow] = true
		d, ok := byName[c.Workflow]
		if !ok {
			findings = append(findings, lintreport.Finding{
				File: in.checksPath, Line: 1,
				Message: fmt.Sprintf("検査 `%s` の workflow `%s` が %s にありません", c.Name, c.Workflow, in.workflowsDir),
			})
			continue
		}
		findings = append(findings, calledWorkflowFindings(d)...)
	}
	return findings
}

// calledWorkflowFindings は、gate が呼ぶ workflow 1つを検査します（決定16・17・19）。走らせるかどうかは gate だけが
// 決めるので、pull_request で起動せず、job は if: で skip しない。job の if: は、前の job の失敗でも走らせる
// always() だけを許す。取り消しは呼び手の concurrency が担い、呼ばれる側の group は呼び手の github で評価されて
// 呼び手と group を共有しうるので、workflow と job に concurrency を置かない。
func calledWorkflowFindings(d wfDoc) []lintreport.Finding {
	var findings []lintreport.Finding
	add := func(line int, format string, args ...any) {
		findings = append(findings, lintreport.Finding{File: d.file, Line: line, Message: "gate が呼ぶ workflow " + fmt.Sprintf(format, args...)})
	}

	if _, ok := d.event("workflow_call"); !ok {
		add(1, "に workflow_call トリガーがありません")
	}
	if e, ok := d.event("pull_request"); ok {
		add(e.line, "が pull_request で起動します。走らせるかどうかは gate だけが決めます")
	}
	if k, _ := lookup(d.root, "concurrency"); k != nil {
		add(k.Line, "が concurrency を持っています。取り消しは呼び手の concurrency が担います")
	}
	for _, j := range d.jobs {
		if k, v := j.get("if"); k != nil && !isAlways(v) {
			add(k.Line, "の job `%s` の if: が always() ではありません。gate が呼んだ検査は自身の条件で skip しません", j.id)
		}
		if k, _ := j.get("concurrency"); k != nil {
			add(k.Line, "の job `%s` が concurrency を持っています。取り消しは呼び手の concurrency が担います", j.id)
		}
	}
	return findings
}

// collisionFindings は、gate と線の検証の job の id がそれぞれの workflow の外に無く、call-* の job の id がどの
// ruleset の context とも一致しないことを検査します（決定38）。skip された job の check は、同じ名前の required の
// context を成功として満たす。
func collisionFindings(docs []wfDoc, contexts map[string]bool) []lintreport.Finding {
	var findings []lintreport.Finding
	for _, d := range docs {
		base := filepath.Base(d.file)
		// workflow_call だけで起動する workflow の job は、caller の名前を前に付けて報告される。
		direct := slices.ContainsFunc(d.events, func(e wfEvent) bool { return e.name != "workflow_call" })
		for _, j := range d.jobs {
			var msg string
			switch {
			case j.id == gateJob && base != prGateFile:
				msg = fmt.Sprintf("job の id `%s` は %s の外に置けません", gateJob, prGateFile)
			case j.id == lineGateJob && base != lineVerifyFile:
				msg = fmt.Sprintf("job の id `%s` は %s の外に置けません", lineGateJob, lineVerifyFile)
			case strings.HasPrefix(j.id, checksdecl.CallerPrefix) && contexts[j.id]:
				msg = fmt.Sprintf("job の id `%s` が ruleset の required context と同じ名前です", j.id)
			case direct && jobName(j) != "" && contexts[jobName(j)]:
				msg = fmt.Sprintf("job `%s` の name: `%s` が ruleset の required context と同じ名前です。その job も同じ名前の check を報告します", j.id, jobName(j))
			case direct && strings.Contains(jobName(j), "${{"):
				msg = fmt.Sprintf("job `%s` の name: が式を含みます。評価した後の名前が required context と同じでないことを確かめられません", j.id)
			default:
				continue
			}
			findings = append(findings, lintreport.Finding{File: d.file, Line: j.line, Message: msg})
		}
	}
	return findings
}

// jobName は、job の name: の値を返します。無ければ空を返す。
func jobName(j wfJob) string {
	_, v := j.get("name")
	if v == nil || v.Kind != yaml.ScalarNode {
		return ""
	}
	return strings.TrimSpace(v.Value)
}

// planJudgeFindings は、plan の context（checks.json の plan_env を持つ検査の contexts）を報告する job が、判定の job で
// あることを検査します（ADR-0603 決定18・35）。context は `plan-<plan_env>-<root>` の形に限る。その判定の job は、
// 同じ workflow の `make ci-plan-<env>-<root> RUNNER_MODE=host` を走らせる job（本体）だけを needs に持ち、if: を
// always() にし、make ci-needs-judge だけで判定する。本体を required の context にすると、検出の job の失敗で skip
// された本体が成功として数えられる。同じ workflow に本体がちょうど1つ無ければ違反にする。逆向きに、pull_request で
// 起動する workflow の本体が、宣言の context を持たないことも落とす —— 宣言から落ちた root の plan は、赤でも
// merge を止めない。報告する job が無いことは [directFindings] が見る。
func planJudgeFindings(decl checksdecl.Decl, checksPath string, docs []wfDoc, download gomodules.Download) []lintreport.Finding {
	contexts, findings := planContexts(decl, checksPath)
	for _, d := range docs {
		_, pr := d.event("pull_request")
		for _, j := range d.jobs {
			if contexts[j.id] {
				findings = append(findings, planJudgeJobFindings(d, j, download)...)
				continue
			}
			if pr {
				findings = append(findings, unjudgedPlanFindings(d, j, contexts, checksPath)...)
			}
		}
	}
	return findings
}

// planContexts は、decl の plan_env を持つ検査の contexts のうち `plan-<plan_env>-<root>` の形のものの集合を返し、
// その形でない context を checksPath への違反として添えます。
func planContexts(decl checksdecl.Decl, checksPath string) (map[string]bool, []lintreport.Finding) {
	var findings []lintreport.Finding
	contexts := map[string]bool{}
	for _, c := range decl.Checks {
		if c.PlanEnv == "" {
			continue
		}
		for _, ctx := range c.Contexts {
			root, ok := strings.CutPrefix(ctx, "plan-"+c.PlanEnv+"-")
			if !ok || root == "" {
				findings = append(findings, lintreport.Finding{
					File: checksPath, Line: 1,
					Message: fmt.Sprintf("検査 `%s` の context `%s` は `plan-%s-<root>` の形にします。判定の job が待つ本体を、plan の入口から決めます", c.Name, ctx, c.PlanEnv),
				})
				continue
			}
			contexts[ctx] = true
		}
	}
	return contexts, findings
}

// unjudgedPlanFindings は、Pull Request で起動する workflow d の、plan の context でない job j が走らせる plan の
// 入口ごとに、その context が contexts に無いか、同じ workflow にその名前の判定の job が無ければ違反を返します。
func unjudgedPlanFindings(d wfDoc, j wfJob, contexts map[string]bool, checksPath string) []lintreport.Finding {
	var findings []lintreport.Finding
	for _, ctx := range planEntries(j) {
		switch {
		case !contexts[ctx]:
			findings = append(findings, lintreport.Finding{
				File: d.file, Line: j.line,
				Message: fmt.Sprintf("job `%s` は Pull Request で make ci-%s を走らせますが、%s の plan_env を持つ検査の contexts に `%s` がありません。その plan は merge を止めません", j.id, ctx, checksPath, ctx),
			})
		case !slices.ContainsFunc(d.jobs, func(o wfJob) bool { return o.id == ctx }):
			findings = append(findings, lintreport.Finding{
				File: d.file, Line: j.line,
				Message: fmt.Sprintf("job `%s` は Pull Request で make ci-%s を走らせますが、同じ workflow に判定の job `%s` がありません。その plan は merge を止めません", j.id, ctx, ctx),
			})
		}
	}
	return findings
}

// planJudgeJobFindings は、plan の context を報告する job j の workflow d に、その plan の入口を走らせる job（本体）が
// ちょうど1つあり、j がそれだけを待つ判定の job（[judgeFindings]・[stepFindings]）であることを検査します。download は、
// 判定の step より前に置ける inline の download。
func planJudgeJobFindings(d wfDoc, j wfJob, download gomodules.Download) []lintreport.Finding {
	var bodies []string
	for _, other := range d.jobs {
		if other.id != j.id && slices.Contains(planEntries(other), j.id) {
			bodies = append(bodies, other.id)
		}
	}
	if len(bodies) != 1 {
		return []lintreport.Finding{{
			File: d.file, Line: j.line,
			Message: fmt.Sprintf("job `%s` の workflow に、make ci-%s を走らせる plan の job（本体）が 1 件必要です（実際: %d）", j.id, j.id, len(bodies)),
		}}
	}
	findings := judgeFindings(j.id, d.file, j, bodies)
	spec := judgeStep
	spec.inline = download
	return append(findings, stepFindings(j.id, d, j, spec)...)
}

// sourceEnv は、出所の検査の step の env に渡す値。make deploy-source-check がこの5つを読み、BASE_REF がデプロイ
// ブランチでなければ「対象外」として成功する（scripts/repo/repo-settings の source）。Pull Request の値の
// ほかを渡すと、検査しないまま成功しうる。GH_TOKEN は、線の検証の run を読むため（ADR-0603 決定31）。書き方は orderEnv と同じ
// `名前: 値` の行。
var sourceEnv = envOfLines([]string{
	"GH_TOKEN: ${{ github.token }}",
	"BASE_REF: ${{ github.base_ref }}",
	"BASE_SHA: ${{ github.event.pull_request.base.sha }}",
	"HEAD_SHA: ${{ github.event.pull_request.head.sha }}",
	"DEFAULT_BRANCH: ${{ github.event.repository.default_branch }}",
})

// envOfLines は、`名前: 値` の行を名前 → 値へ読みます。
func envOfLines(lines []string) map[string]string {
	out := make(map[string]string, len(lines))
	for _, l := range lines {
		k, v, _ := strings.Cut(l, ": ")
		out[k] = v
	}
	return out
}

// sourceEnvFindings は、出所の検査の step の env が [sourceEnv] とちょうど一致することを検査します。
func sourceEnvFindings(file, id string, st *yaml.Node) []lintreport.Finding {
	got := map[string]string{}
	line := st.Line
	if k, env := lookup(st, "env"); env != nil && env.Kind == yaml.MappingNode {
		line = k.Line
		for i := 0; i+1 < len(env.Content); i += 2 {
			got[env.Content[i].Value] = env.Content[i+1].Value
		}
	}
	if maps.Equal(got, sourceEnv) {
		return nil
	}
	keys := slices.Sorted(maps.Keys(sourceEnv))
	want := make([]string, 0, len(keys))
	for _, k := range keys {
		want = append(want, k+": "+sourceEnv[k])
	}
	return []lintreport.Finding{{File: file, Line: line, Message: fmt.Sprintf("出所の検査の job `%s` の `%s` の step の env は、%s だけにします", id, sourceRun, strings.Join(want, "、"))}}
}

// planEntries は、job の steps のうち、run: の全体が plan の入口だけ（`make ci-plan-<x> RUNNER_MODE=host`）で、if: も
// continue-on-error: も持たない step の `plan-<x>` を返します。ほかのコマンドの引数や表示の中の入口の名前と、条件で
// 省かれうるか失敗を無視する step は数えない —— plan を走らせずに本体の job が成功しうる。
func planEntries(j wfJob) []string {
	_, steps := j.get("steps")
	if steps == nil || steps.Kind != yaml.SequenceNode {
		return nil
	}
	var out []string
	for _, st := range steps.Content {
		_, r := lookup(st, "run")
		if r == nil || r.Kind != yaml.ScalarNode {
			continue
		}
		if k, _ := lookup(st, "if"); k != nil {
			continue
		}
		if k, _ := lookup(st, continueOnErrorKey); k != nil {
			continue
		}
		if m := planRun.FindStringSubmatch(strings.TrimSpace(r.Value)); m != nil && (m[1] != "" || m[3] != "") {
			out = append(out, m[2])
		}
	}
	return out
}

// sourceJobFindings は、出所の検査の context（deploy-source-check-<env>）を報告する job が、
// skip も失敗の無視もせずに、Pull Request の base の commit で make deploy-source-check を走らせる形であることを
// 検査します（ADR-0603 決定31）。needs や if: を持つと、先行の job の失敗や条件で skip された job が、出所を調べない
// まま required を成功として満たす。
func sourceJobFindings(contexts []requiredchecks.Context, docs []wfDoc) []lintreport.Finding {
	names := map[string]bool{}
	for _, c := range contexts {
		if strings.HasPrefix(c.Name, sourcePrefix) {
			names[c.Name] = true
		}
	}
	var findings []lintreport.Finding
	for _, d := range docs {
		for _, j := range d.jobs {
			if names[j.id] {
				findings = append(findings, sourceJobShapeFindings(d, j)...)
			}
		}
	}
	return findings
}

// sourceJobShapeFindings は、workflow d の出所の検査の job j が、skip も失敗の無視もせず、base の commit を checkout した
// 後に make deploy-source-check だけを走らせる step をちょうど1つ持つことを検査します。
func sourceJobShapeFindings(d wfDoc, j wfJob) []lintreport.Finding {
	var findings []lintreport.Finding
	add := func(line int, format string, args ...any) {
		findings = append(findings, lintreport.Finding{File: d.file, Line: line, Message: fmt.Sprintf("出所の検査の job `%s` ", j.id) + fmt.Sprintf(format, args...)})
	}
	sourceJobKeyFindings(d, j, add)
	_, steps := j.get("steps")
	if steps == nil || steps.Kind != yaml.SequenceNode {
		add(j.line, "に steps がありません")
		return findings
	}
	checks, checkouts, base := 0, 0, false
	for _, st := range steps.Content {
		checkout, baseRef := sourceCheckout(st, checks == 0)
		if checkout {
			checkouts++
		}
		base = base || baseRef
		_, r := lookup(st, "run")
		if r == nil || strings.TrimSpace(r.Value) != sourceRun {
			continue
		}
		checks++
		sourceRunStepFindings(st, add)
		findings = append(findings, sourceEnvFindings(d.file, j.id, st)...)
	}
	if checks != 1 {
		add(j.line, "に `%s` だけを走らせる step が 1 件必要です（実際: %d）", sourceRun, checks)
	}
	if !base || checkouts != 1 {
		add(j.line, "は、判定の step より前に、with.ref が `%s` の actions/checkout を、if: も continue-on-error: も持たずにちょうど1つ置きます（実際の checkout: %d）。検査のコードと宣言は base の commit のものを使います", sourceBaseRef, checkouts)
	}
	return findings
}

// sourceJobKeyFindings は、出所の検査の job j が needs・if・continue-on-error・env・defaults・container を持たず、
// その workflow d の最上位が env・defaults を持たないことを検査します。
func sourceJobKeyFindings(d wfDoc, j wfJob, add func(int, string, ...any)) {
	for _, key := range []string{"needs", "if", continueOnErrorKey} {
		if k, _ := j.get(key); k != nil {
			add(k.Line, "に %s: を置けません。skip されたか失敗を無視した job が、出所を調べないまま required を満たします", key)
		}
	}
	// 継承した env（MAKEFLAGS など）・shell・場所・コンテナは、判定の step の make の振る舞いを替える。
	for _, key := range []string{"env", "defaults", "container"} {
		if k, _ := j.get(key); k != nil {
			add(k.Line, "に %s: を置けません。判定の step の make の振る舞いを替えます", key)
		}
		if k, _ := lookup(d.root, key); k != nil && key != "container" {
			add(k.Line, "の workflow の最上位に %s: を置けません。判定の step の make の振る舞いを替えます", key)
		}
	}
}

// sourceRunStepFindings は、出所の検査の step st が if: と continue-on-error: を持たないことを検査します。
func sourceRunStepFindings(st *yaml.Node, add func(int, string, ...any)) {
	for _, key := range []string{"if", continueOnErrorKey} {
		if k, _ := lookup(st, key); k != nil {
			add(k.Line, "の `%s` の step に %s: を置けません", sourceRun, key)
		}
	}
}

// sourceCheckout は、step st が actions/checkout か（checkout）と、それが beforeCheck（判定の step より前）で、
// with.ref が [sourceBaseRef] で、if: も continue-on-error: も持たないか（base）を返します。
func sourceCheckout(st *yaml.Node, beforeCheck bool) (checkout, base bool) {
	if _, u := lookup(st, "uses"); u == nil || !strings.HasPrefix(u.Value, "actions/checkout@") {
		return false, false
	}
	_, with := lookup(st, "with")
	_, ref := lookup(with, "ref")
	k, _ := lookup(st, "if")
	c, _ := lookup(st, continueOnErrorKey)
	return true, ref != nil && strings.TrimSpace(ref.Value) == sourceBaseRef && k == nil && c == nil && beforeCheck
}
