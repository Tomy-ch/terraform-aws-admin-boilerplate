package main

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"scripts/lib/branchdecl"
	"scripts/lib/checksdecl"
	"scripts/lib/harden"
	"scripts/lib/lintreport"
	"scripts/lib/xerrors"
)

const (
	// uploadSarifAction は、code scanning へ SARIF を送る action（`@` より前）。
	uploadSarifAction = "github/codeql-action/upload-sarif"
	// localActionPrefix は、リポジトリの中の composite action を名指す uses: の接頭辞。
	localActionPrefix = "./.github/actions/"
	scanPrefix        = "code scanning の既定ブランチの更新: "
	// uploadTolerance は、SARIF を送る step に置ける continue-on-error の値。
	uploadTolerance = "${{ " + prEvent + " }}"
)

var (
	errActions = xerrors.New("composite action の定義を読めません")
)

// actionSet は、リポジトリの中の composite action の定義（[readUploadActions]）。uploads は upload-sarif を直接か入れ子で使う
// ものの [localActionKey] の集合、defs はすべての定義。
type actionSet struct {
	uploads map[string]bool
	defs    map[string]compositeAction
}

// compositeAction は、composite action の定義1つ。file は定義のファイル、steps は runs.steps の要素。
type compositeAction struct {
	file  string
	steps []*yaml.Node
}

// uploadSite は、SARIF を送る step 1つ。step は upload-sarif を直接使うか、それを（入れ子を含めて）使う composite action を
// 使う。
type uploadSite struct {
	job  wfJob
	step *yaml.Node
}

// scanFindings は、SARIF を送る step を持つ workflow ごとに、既定ブランチ（線のどれか）の code scanning が線への push の
// たびに更新されることを検査します。actions は composite action の定義（[readUploadActions]）。
//
// 送る workflow は、自身の push が線を path で絞らずに含み（[pushCoversLines]）、送る step が送信の失敗を隠してはならない
// （[hidesUploadFailure]）。ほかの workflow から呼ばれて線で走ることは数えない。線の検証が結果を受け取る検査（[treeChecks]）
// では、さらに送信へ至る step と job の if: の形（[uploadIfAllowed]）と、job の実効の送信の権限を求める —— どちらかを欠くと、
// 線への push の run は送らないまま成功する。送る step をリポジトリの中の reusable workflow へ移すことも拒む。呼ばれる側には、
// この追加の規則が当たらない。
//
// 起動が schedule と workflow_dispatch だけの workflow（[scheduledOnly]）は対象から外す。既定ブランチの code scanning を
// 週に1度更新する形だからである。
//
// 線の検証が結果を受け取らない workflow（scorecard.yaml など）は、if: の形も、既定ブランチへの push で送る step に届くかも
// 検査しない。その job の if: は schedule と既定ブランチをイベントと ref で正当に見ており、形で判定できない。upload-sarif を
// 内側で使う、リポジトリの外の action と reusable workflow も見分けられない。
func scanFindings(b branchdecl.Branches, decl checksdecl.Decl, docs []wfDoc, actions actionSet) []lintreport.Finding {
	r := &scanRun{prefixes: b.Lines.Prefixes(), actions: actions}
	tree := map[string]bool{}
	for _, c := range treeChecks(decl) {
		tree[c.Workflow] = true
	}
	sites := map[string][]uploadSite{}
	for _, d := range docs {
		if s := uploadSites(d, actions.uploads); len(s) > 0 {
			sites[filepath.Base(d.file)] = s
		}
	}
	uploads := uploadingWorkflows(docs, sites)
	for _, d := range docs {
		if tree[filepath.Base(d.file)] {
			r.nestedUploads(d, uploads)
		}
		s := sites[filepath.Base(d.file)]
		if len(s) == 0 || scheduledOnly(d) {
			continue
		}
		r.coverage(d)
		r.toleranceRules(d, s)
		if tree[filepath.Base(d.file)] {
			r.siteRules(d, s)
		}
	}
	return r.findings
}

// scanRun は、[scanFindings] の1回の走査が規則の間で共有する値と、集めた違反。
type scanRun struct {
	prefixes []string
	actions  actionSet
	findings []lintreport.Finding
}

func (r *scanRun) add(file string, line int, format string, args ...any) {
	r.findings = append(r.findings, lintreport.Finding{File: file, Line: line, Message: scanPrefix + fmt.Sprintf(format, args...)})
}

// nestedUploads は、線の検証が結果を受け取る workflow d の job が、SARIF を送る reusable workflow（uploads）を呼ぶことを違反に
// します。
func (r *scanRun) nestedUploads(d wfDoc, uploads map[string]bool) {
	for _, j := range d.jobs {
		if name, ok := localWorkflow(j); ok && uploads[name] {
			r.add(d.file, j.line, "job `%s` が、SARIF を送る reusable workflow %s を呼びます。送る step は、この workflow の job に置きます", j.id, name)
		}
	}
}

// coverage は、SARIF を送る workflow d の自身の push が、すべての線を path で絞らずに含むことを求めます。
func (r *scanRun) coverage(d wfDoc) {
	name := filepath.Base(d.file)
	if len(r.prefixes) == 0 {
		r.add(branchdecl.File, 1, "線が宣言に1件もありません。%s が線への push で走るかを検査しないまま通しません", name)
		return
	}
	if pushCoversLines(d, r.prefixes) {
		return
	}
	line := 1
	if e, ok := d.event("push"); ok {
		line = e.line
	}
	r.add(d.file, line, "%s は SARIF を送る step を持ちますが、自身の push が線（%s）を path で絞らずに含みません。既定ブランチの code scanning が更新されません", name, strings.Join(lineGlobs(r.prefixes), "・"))
}

// toleranceFormat は、[hidesUploadFailure] の違反の文。引数は許す値。
const toleranceFormat = "continue-on-error が、upload-sarif を直接使う step の `%s` ではありません。送信か、送る composite action の中のほかの step が落ちても run が成功します"

// toleranceRules は、workflow d の SARIF を送る step s と、その先の composite action の中で送信へ至る step に
// [hidesUploadFailure] を課します。
func (r *scanRun) toleranceRules(d wfDoc, s []uploadSite) {
	seen := map[string]bool{}
	for _, site := range s {
		if line, bad := hidesUploadFailure(site.step); bad {
			r.add(d.file, line, "job `%s` の SARIF を送る step の "+toleranceFormat, site.job.id, uploadTolerance)
		}
		key, ok := localActionKey(stepUses(site.step))
		if !ok {
			continue
		}
		walkUploadPath(key, r.actions, seen, func(key, file string, st *yaml.Node) {
			if line, bad := hidesUploadFailure(st); bad {
				r.add(file, line, "composite action `%s` の、SARIF の送信へ至る step の "+toleranceFormat, key, uploadTolerance)
			}
		})
	}
}

// hidesUploadFailure は、SARIF を送る step が continue-on-error を持ち、upload-sarif を直接使う step の [uploadTolerance] で
// なければ、その行と真を返します。composite action を呼ぶ step に置くと、その中のほかの step の失敗も隠す。
func hidesUploadFailure(step *yaml.Node) (int, bool) {
	k, v := lookup(step, continueOnErrorKey)
	if k == nil || uploadsVia(stepUses(step), nil) && v.Kind == yaml.ScalarNode && strings.TrimSpace(v.Value) == uploadTolerance {
		return 0, false
	}
	return k.Line, true
}

// siteRules は、workflow d の SARIF を送る step s ごとに、step の if: の形、送る composite action の中の step、送る job の
// if: の形と実効の permissions を検査します。job の規則は job ごとに1度。
func (r *scanRun) siteRules(d wfDoc, s []uploadSite) {
	_, top := lookup(d.root, "permissions")
	seen := map[string]bool{}
	for _, site := range s {
		r.stepRules(d, site)
		if seen[site.job.id] {
			continue
		}
		seen[site.job.id] = true
		r.jobRules(d, site.job, top)
	}
}

// stepRules は、SARIF を送る step 1つの if: の形と、送る composite action の中の step を検査します。
func (r *scanRun) stepRules(d wfDoc, site uploadSite) {
	if k, v := lookup(site.step, "if"); k != nil && !uploadIfAllowed(v) {
		r.add(d.file, k.Line, "job `%s` の SARIF を送る step の if: が、許した形（%s・always() の積）ではありません。線への push の run で送らないまま成功しえます", site.job.id, harden.Guard)
	}
	if _, u := lookup(site.step, "uses"); u != nil {
		if key, ok := localActionKey(u.Value); ok {
			uploadPathFindings(key, r.actions, r.add)
		}
	}
}

// jobRules は、SARIF を送る step を持つ job j の if: の形と、実効の permissions（無ければ workflow の top）を検査します。
func (r *scanRun) jobRules(d wfDoc, j wfJob, top *yaml.Node) {
	if k, v := j.get("if"); k != nil && !uploadIfAllowed(v) {
		r.add(d.file, k.Line, "SARIF を送る step を持つ job `%s` の if: が、許した形（%s・always() の積）ではありません。線への push の run で送らないまま成功しえます", j.id, harden.Guard)
	}
	if _, perms := j.get("permissions"); !grantsSecurityEvents(perms, top) {
		r.add(d.file, j.line, "SARIF を送る step を持つ job `%s` の実効の permissions に `security-events: write` がありません。code scanning へ送れません", j.id)
	}
}

// uploadSites は、d の job の step のうち SARIF を送るものを、文書の順に返します。uses: が upload-sarif（`@` より前を大文字
// 小文字を区別せずに比べる）か、uploadActions に在る composite action のものを数える。
func uploadSites(d wfDoc, uploadActions map[string]bool) []uploadSite {
	var out []uploadSite
	for _, j := range d.jobs {
		_, steps := j.get("steps")
		if steps == nil || steps.Kind != yaml.SequenceNode {
			continue
		}
		for _, st := range steps.Content {
			if _, u := lookup(st, "uses"); u != nil && u.Kind == yaml.ScalarNode && uploadsVia(u.Value, uploadActions) {
				out = append(out, uploadSite{job: j, step: st})
			}
		}
	}
	return out
}

// uploadsVia は、uses: の値 uses が SARIF を送る action を名指すかを返します。
func uploadsVia(uses string, uploadActions map[string]bool) bool {
	if key, ok := localActionKey(uses); ok {
		return uploadActions[key]
	}
	action, _, _ := strings.Cut(uses, "@")
	return strings.EqualFold(action, uploadSarifAction)
}

// localWorkflow は、job j が uses: で呼ぶ、リポジトリの中の reusable workflow のファイル名を返します。
func localWorkflow(j wfJob) (string, bool) {
	_, u := j.get("uses")
	return strings.CutPrefix(scalarValue(u), localWorkflowPrefix)
}

// uploadingWorkflows は、SARIF を送る step を持つ（sites に在る）か、そういう reusable workflow を job の uses: で（入れ子を
// 含めて）呼ぶ workflow の名前の集合を返します。
func uploadingWorkflows(docs []wfDoc, sites map[string][]uploadSite) map[string]bool {
	out := map[string]bool{}
	for name := range sites {
		out[name] = true
	}
	calls := func(j wfJob) bool {
		name, ok := localWorkflow(j)
		return ok && out[name]
	}
	for changed := true; changed; {
		changed = false
		for _, d := range docs {
			if name := filepath.Base(d.file); !out[name] && slices.ContainsFunc(d.jobs, calls) {
				out[name], changed = true, true
			}
		}
	}
	return out
}

// grantsSecurityEvents は、job の permissions（jobPerms）か、それが無ければ workflow の permissions（topPerms）が
// `security-events: write`（または write-all）を与えるかを返します。どちらも無ければ、既定の権限はリポジトリの設定に依るので
// false にする。
func grantsSecurityEvents(jobPerms, topPerms *yaml.Node) bool {
	p := jobPerms
	if p == nil {
		p = topPerms
	}
	if p == nil {
		return false
	}
	if p.Kind == yaml.ScalarNode {
		return strings.TrimSpace(p.Value) == "write-all"
	}
	_, v := lookup(p, "security-events")
	return v != nil && v.Kind == yaml.ScalarNode && strings.TrimSpace(v.Value) == "write"
}

// uploadIfAllowed は、送る step か job の if: の値 v が、許した項（[harden.Guard]・always()）だけの `&&` の積かを
// 返します。許した項は、イベントと ref を条件にしない。それ以外の形（イベント・ref・定数の false・SARIF のファイルの有無など）は、
// 送らないまま成功しうるものを数え上げきれないので拒む。
func uploadIfAllowed(v *yaml.Node) bool {
	if v == nil || v.Kind != yaml.ScalarNode {
		return false
	}
	for _, part := range strings.Split(unwrapExpr(v.Value), "&&") {
		p := strings.TrimSpace(part)
		if p != alwaysTerm && p != harden.Guard {
			return false
		}
	}
	return true
}

// uploadPathFindings は、composite action key の中で送信へ至る step（[walkUploadPath]）の if: に [uploadIfAllowed] を課します。
// 違反は定義のファイルと行で add へ渡す。
func uploadPathFindings(key string, actions actionSet, add func(file string, line int, format string, args ...any)) {
	walkUploadPath(key, actions, map[string]bool{}, func(key, file string, st *yaml.Node) {
		if k, v := lookup(st, "if"); k != nil && !uploadIfAllowed(v) {
			add(file, k.Line, "composite action `%s` の、SARIF の送信へ至る step の if: が、許した形（%s・always() の積）ではありません。線への push の run で送らないまま成功しえます", key, harden.Guard)
		}
	})
}

// walkUploadPath は、composite action key の step のうち送信へ至るもの（upload-sarif を直接使うか、送る composite action を使う
// step）を、送る composite action の中へ辿りながら visit へ、属する action と定義のファイルと一緒に渡します。seen は辿った
// action で、同じ action を2度辿らない。
func walkUploadPath(key string, actions actionSet, seen map[string]bool, visit func(key, file string, st *yaml.Node)) {
	if seen[key] {
		return
	}
	seen[key] = true
	def := actions.defs[key]
	for _, st := range def.steps {
		_, u := lookup(st, "uses")
		if u == nil || u.Kind != yaml.ScalarNode || !uploadsVia(u.Value, actions.uploads) {
			continue
		}
		visit(key, def.file, st)
		if dep, ok := localActionKey(u.Value); ok {
			walkUploadPath(dep, actions, seen, visit)
		}
	}
}

// localActionKey は、uses: の値がリポジトリの中の composite action を名指すなら、`.github/actions/` から始まる、`/` 区切りの
// 整えたパスを返します。
func localActionKey(uses string) (string, bool) {
	if !strings.HasPrefix(uses, localActionPrefix) {
		return "", false
	}
	return path.Clean(strings.TrimPrefix(uses, "./")), true
}

// readUploadActions は、workflowsDir の隣の actions/ の下の composite action（action.yml / action.yaml）を読み、upload-sarif を
// 直接か、ほかの composite action を通じて使うものの集合と、すべての定義を返します。actions/ が無ければ空です。読めない
// 定義は errActions で返す —— 読めない action の送信を見落としたまま通さない。
func readUploadActions(workflowsDir string) (actionSet, error) {
	dir := filepath.Join(filepath.Dir(workflowsDir), "actions")
	root, err := os.OpenRoot(dir)
	if xerrors.Is(err, fs.ErrNotExist) {
		return actionSet{uploads: map[string]bool{}, defs: map[string]compositeAction{}}, nil
	}
	if err != nil {
		return actionSet{}, xerrors.Wrapf(errActions, causeFormat, dir, err)
	}
	defer func() { _ = root.Close() }()
	direct := map[string]bool{}
	deps := map[string][]string{}
	defs := map[string]compositeAction{}
	err = fs.WalkDir(root.FS(), ".", func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return xerrors.Wrapf(errActions, causeFormat, p, err)
		}
		if e.IsDir() || !slices.Contains(actionFiles, e.Name()) {
			return nil
		}
		key := path.Clean(".github/actions/" + path.Dir(p))
		def, err := readActionDef(root, dir, p)
		if err != nil {
			return err
		}
		defs[key] = def
		ds, uploads := actionStepDeps(def.steps)
		deps[key] = append(deps[key], ds...)
		if uploads {
			direct[key] = true
		}
		return nil
	})
	if err != nil {
		return actionSet{}, err
	}
	return actionSet{uploads: uploadClosure(direct, deps), defs: defs}, nil
}

// actionFiles は、composite action の定義のファイルの名前。
var actionFiles = []string{"action.yml", "action.yaml"}

// readActionDef は、root（dir を開いたもの）の中の composite action の定義 p を読みます。読めないか、最上位が mapping で
// ないか、[opaqueNode] の node を持てば errActions を返す。
func readActionDef(root *os.Root, dir, p string) (compositeAction, error) {
	src, err := fs.ReadFile(root.FS(), p)
	if err != nil {
		return compositeAction{}, xerrors.Wrapf(errActions, causeFormat, p, err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(src, &doc); err != nil {
		return compositeAction{}, xerrors.Wrapf(errActions, causeFormat, p, err)
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return compositeAction{}, xerrors.Wrapf(errActions, "%s: 最上位が mapping ではありません", p)
	}
	if line, what := opaqueNode(doc.Content[0]); line != 0 {
		return compositeAction{}, xerrors.Wrapf(errActions, "%s: %d 行目の%sは使えません", p, line, what)
	}
	_, runs := lookup(doc.Content[0], "runs")
	_, steps := lookup(runs, "steps")
	def := compositeAction{file: filepath.Join(dir, filepath.FromSlash(p))}
	if steps != nil {
		def.steps = steps.Content
	}
	return def, nil
}

// actionStepDeps は、composite action の steps が uses: で名指すリポジトリの中の composite action の一覧と、steps が
// upload-sarif を直接使うかを返します。
func actionStepDeps(steps []*yaml.Node) (deps []string, uploads bool) {
	for _, st := range steps {
		_, u := lookup(st, "uses")
		if u == nil || u.Kind != yaml.ScalarNode {
			continue
		}
		if dep, ok := localActionKey(u.Value); ok {
			deps = append(deps, dep)
		} else if uploadsVia(u.Value, nil) {
			uploads = true
		}
	}
	return deps, uploads
}

// uploadClosure は、upload-sarif を直接使う action の集合 direct に、deps（action → 使う action）を辿って、それらを
// 通じて使う action を加えた集合を返します。
func uploadClosure(direct map[string]bool, deps map[string][]string) map[string]bool {
	out := map[string]bool{}
	for key := range direct {
		out[key] = true
	}
	for changed := true; changed; {
		changed = false
		for key, ds := range deps {
			if !out[key] && slices.ContainsFunc(ds, func(d string) bool { return out[d] }) {
				out[key] = true
				changed = true
			}
		}
	}
	return out
}

// scheduledOnly は、workflow の起動が schedule と workflow_dispatch だけで、schedule を含むかを、on: の字面で返します。
// ほかのイベント（workflow_call・pull_request・push を含む）を1つでも持てば false にする。
func scheduledOnly(d wfDoc) bool {
	hasSchedule := false
	for _, e := range d.events {
		switch e.name {
		case "schedule":
			hasSchedule = true
		case "workflow_dispatch":
		default:
			return false
		}
	}
	return hasSchedule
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
	return branchesCoverLines(br, prefixes)
}

// branchesCoverLines は、push の branches の一覧 br が、接頭辞 prefixes の各線（`<接頭辞>**`）か `**` を名指し、否定の
// pattern を持たないかを返します。一覧でなければ false。
func branchesCoverLines(br *yaml.Node, prefixes []string) bool {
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
