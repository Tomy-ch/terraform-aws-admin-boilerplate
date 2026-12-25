package main

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"scripts/lib/branchdecl"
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
)

var (
	errActions = xerrors.New("composite action の定義を読めません")

	// hashFilesNonEmpty は、送る step の if: に置ける、SARIF のファイルが在ることの条件。1つ目の部分一致がファイルのパス。
	hashFilesNonEmpty = regexp.MustCompile(`^hashFiles\('([^'()]+)'\)\s*!=\s*''$`)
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
// 自身の push が線を path で絞らずに含むか（[pushCoversLines]）、push が線を含む line-verify.yaml の job に呼ばれなければ
// ならない。呼ばれるなら、呼ぶ job と送る job の実効の permissions が `security-events: write` を持ち、送る step とそれを持つ
// job の if: と、送る composite action の中で送信へ至る step の if: が [uploadIfAllowed] の形で、hashFiles が送るファイルを
// 名指すこと（[sarifMismatch]）—— 呼ばれた run の github は呼び手の push のもので、どれかを欠くと、線の
// 検証の run は送らないまま成功する。line-verify.yaml が呼ぶ workflow の中の job が、送る reusable workflow を入れ子で呼ぶ
// 形も違反にする（入れ子の送信の権限と条件はここで辿らない）。
//
// 起動が schedule と workflow_dispatch だけの workflow（[scheduledOnly]）は対象から外す。PR の gate と線の検証から呼ばれ
// ない週次の走査で、既定ブランチの code scanning を週に1度更新する形だからである。この検査が守るのは、PR でも走る検査の
// 線の分を、push の起動を外した後も線の検証が担っていることである。
//
// 線の検証から呼ばれず、自身の push が線を含む workflow（scorecard.yaml）は、if: の形も、既定ブランチへの push で送る step に
// 届くかも検査しない。その job の if: は schedule と既定ブランチをイベントと ref で正当に見ており、形で判定できない。
// upload-sarif を内側で使う、リポジトリの外の action も見分けられない。line-verify.yaml が読めなければ、ほかの検査が違反と
// して返すので何もしない。
func scanFindings(b branchdecl.Branches, workflowsDir string, docs []wfDoc, byName map[string]wfDoc, failed map[string]bool, actions actionSet) []lintreport.Finding {
	if failed[lineVerifyFile] {
		return nil
	}
	r := newScanRun(b, workflowsDir, docs, byName, actions)
	for _, d := range docs {
		name := filepath.Base(d.file)
		r.nestedUploads(d, name)
		s := r.sites[name]
		if len(s) == 0 || scheduledOnly(d) {
			continue
		}
		caller, ok := r.coverage(d, name)
		if !ok {
			continue
		}
		r.callerPermission(name, caller)
		r.siteRules(d, s)
	}
	return r.findings
}

// scanRun は、[scanFindings] の1回の走査が規則の間で共有する値と、集めた違反。
type scanRun struct {
	prefixes []string
	// lvCovers は、line-verify.yaml の push が線を path で絞らずに含むか。
	lvCovers bool
	// callers は、line-verify.yaml が job の uses: で呼ぶ workflow の名前 → 呼ぶ job。
	callers map[string]wfJob
	lvFile  string
	lvPerms *yaml.Node
	sites   map[string][]uploadSite
	// uploads は、SARIF を直接か入れ子で送る workflow の名前（[uploadingWorkflows]）。
	uploads  map[string]bool
	actions  actionSet
	findings []lintreport.Finding
}

// newScanRun は、line-verify.yaml の呼び出しと push、各 workflow の SARIF を送る step を読んで、[scanRun] を作ります。
func newScanRun(b branchdecl.Branches, workflowsDir string, docs []wfDoc, byName map[string]wfDoc, actions actionSet) *scanRun {
	r := &scanRun{prefixes: b.Lines.Prefixes(), callers: map[string]wfJob{}, lvFile: filepath.Join(workflowsDir, lineVerifyFile), sites: map[string][]uploadSite{}, actions: actions}
	lv, lvFound := byName[lineVerifyFile]
	r.lvCovers = lvFound && len(r.prefixes) > 0 && pushCoversLines(lv, r.prefixes)
	for _, j := range lv.jobs {
		if _, u := j.get("uses"); u != nil && u.Kind == yaml.ScalarNode && strings.HasPrefix(u.Value, localWorkflowPrefix) {
			r.callers[strings.TrimPrefix(u.Value, localWorkflowPrefix)] = j
		}
	}
	_, r.lvPerms = lookup(lv.root, "permissions")
	for _, d := range docs {
		if s := uploadSites(d, actions.uploads); len(s) > 0 {
			r.sites[filepath.Base(d.file)] = s
		}
	}
	r.uploads = uploadingWorkflows(docs, r.sites)
	return r
}

func (r *scanRun) add(file string, line int, format string, args ...any) {
	r.findings = append(r.findings, lintreport.Finding{File: file, Line: line, Message: scanPrefix + fmt.Sprintf(format, args...)})
}

// nestedUploads は、line-verify.yaml が呼ぶ workflow d（名前 name）の job が、SARIF を送る reusable workflow を入れ子で呼ぶ
// ことを違反にします。
func (r *scanRun) nestedUploads(d wfDoc, name string) {
	if _, called := r.callers[name]; !called {
		return
	}
	for _, j := range d.jobs {
		if _, u := j.get("uses"); u != nil && u.Kind == yaml.ScalarNode && r.uploads[strings.TrimPrefix(u.Value, localWorkflowPrefix)] && strings.HasPrefix(u.Value, localWorkflowPrefix) {
			r.add(d.file, j.line, "%s から呼ばれる %s の job `%s` が、SARIF を送る reusable workflow を入れ子で呼びます。入れ子の送信は扱えません。%s から直接呼んでください", lineVerifyFile, name, j.id, lineVerifyFile)
		}
	}
}

// coverage は、SARIF を送る workflow d（名前 name）が、自身の push か、push が線を含む line-verify.yaml の呼び出しで線を
// 覆うかを見ます。line-verify.yaml の呼び出しで覆うなら、自身の push も覆うかに関わらず、呼ぶ job と真を返して呼び出しの
// 規則へ進ませる。そうでなく自身の push で覆うときと、どちらでも覆わない（違反を足す）ときは偽を返す。
func (r *scanRun) coverage(d wfDoc, name string) (wfJob, bool) {
	if len(r.prefixes) == 0 {
		r.add(branchdecl.File, 1, "線が宣言に1件もありません。%s が線への push で走るかを検査しないまま通しません", name)
		return wfJob{}, false
	}
	caller, called := r.callers[name]
	if called && r.lvCovers {
		return caller, true
	}
	if pushCoversLines(d, r.prefixes) {
		return wfJob{}, false
	}
	line := 1
	if e, ok := d.event("push"); ok {
		line = e.line
	}
	lines := strings.Join(lineGlobs(r.prefixes), "・")
	if called {
		r.add(d.file, line, "%s は SARIF を送る step を持ち、%s から呼ばれますが、%s の push が線（%s）を path で絞らずに含まず、自身の push も含みません。既定ブランチの code scanning が更新されません", name, lineVerifyFile, lineVerifyFile, lines)
		return wfJob{}, false
	}
	r.add(d.file, line, "%s は SARIF を送る step を持ちますが、自身の push が線（%s）を path で絞らずに含まず、%s からも呼ばれません。既定ブランチの code scanning が更新されません", name, lines, lineVerifyFile)
	return wfJob{}, false
}

// callerPermission は、name を呼ぶ line-verify.yaml の job caller の実効の permissions が `security-events: write` を持つ
// ことを求めます。
func (r *scanRun) callerPermission(name string, caller wfJob) {
	if _, perms := caller.get("permissions"); !grantsSecurityEvents(perms, r.lvPerms) {
		r.add(r.lvFile, caller.line, "%s を呼ぶ job `%s` の permissions に `security-events: write` を置いてください。呼ばれた run が code scanning へ送れません", name, caller.id)
	}
}

// siteRules は、line-verify.yaml から呼ばれ、その push が線を覆う（[scanRun.coverage] が真の）workflow d の SARIF を送る
// step s ごとに、step の if: の形と hashFiles の
// パス、送る composite action の中の step、送る job の if: の形と実効の permissions を検査します。job の規則は job ごとに1度。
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

// stepRules は、SARIF を送る step 1つの if: の形と hashFiles のパス、送る composite action の中の step を検査します。
func (r *scanRun) stepRules(d wfDoc, site uploadSite) {
	if k, v := lookup(site.step, "if"); k != nil && !uploadIfAllowed(v) {
		r.add(d.file, k.Line, "job `%s` の SARIF を送る step の if: が、許した形（%s・always()・hashFiles('<path>') != '' の積）ではありません。%s から呼ばれた run で送らないまま成功しえます", site.job.id, harden.Guard, lineVerifyFile)
	}
	if line, got, want, bad := sarifMismatch(site.step); bad {
		r.add(d.file, line, "job `%s` の SARIF を送る step の if: の hashFiles('%s') が、送るファイル（with.sarif_file: %s）と違います。送らないまま成功しえます", site.job.id, got, want)
	}
	if _, u := lookup(site.step, "uses"); u != nil {
		if key, ok := localActionKey(u.Value); ok {
			uploadPathFindings(key, r.actions, map[string]bool{}, r.add)
		}
	}
}

// jobRules は、SARIF を送る step を持つ job j の if: の形と、実効の permissions（無ければ workflow の top）を検査します。
func (r *scanRun) jobRules(d wfDoc, j wfJob, top *yaml.Node) {
	if k, v := j.get("if"); k != nil && !uploadIfAllowed(v) {
		r.add(d.file, k.Line, "SARIF を送る step を持つ job `%s` の if: が、許した形（%s・always()・hashFiles('<path>') != '' の積）ではありません。%s から呼ばれた run で送らないまま成功しえます", j.id, harden.Guard, lineVerifyFile)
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

// uploadingWorkflows は、SARIF を送る step を持つ（sites に在る）か、そういう reusable workflow を job の uses: で（入れ子を
// 含めて）呼ぶ workflow の名前の集合を返します。
func uploadingWorkflows(docs []wfDoc, sites map[string][]uploadSite) map[string]bool {
	out := map[string]bool{}
	for name := range sites {
		out[name] = true
	}
	for changed := true; changed; {
		changed = false
		for _, d := range docs {
			name := filepath.Base(d.file)
			if out[name] {
				continue
			}
			for _, j := range d.jobs {
				if _, u := j.get("uses"); u != nil && u.Kind == yaml.ScalarNode && strings.HasPrefix(u.Value, localWorkflowPrefix) && out[strings.TrimPrefix(u.Value, localWorkflowPrefix)] {
					out[name] = true
					changed = true
					break
				}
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

// uploadIfAllowed は、送る step か job の if: の値 v が、許した項（[harden.Guard]・always()・hashFiles('<path>') != ”）だけの
// `&&` の積かを返します。許した項は線の検証の呼び出しでも push でも同じ値になる。それ以外の形（イベント・ref・定数の false
// など）は、送らないまま成功しうるものを数え上げきれないので拒む。
func uploadIfAllowed(v *yaml.Node) bool {
	if v == nil || v.Kind != yaml.ScalarNode {
		return false
	}
	for _, part := range strings.Split(unwrapExpr(v.Value), "&&") {
		p := strings.TrimSpace(part)
		if p != "always()" && p != harden.Guard && !hashFilesNonEmpty.MatchString(p) {
			return false
		}
	}
	return true
}

// sarifMismatch は、upload-sarif の step の with.sarif_file が式を含まない値なら、if: の hashFiles('<path>') != ” の項の
// パスがそれと同じかを見ます。違えば、if: の行、項のパス、sarif_file を返し、bad を真にする。パスは path.Clean で比べる。
func sarifMismatch(step *yaml.Node) (line int, got, want string, bad bool) {
	k, v := lookup(step, "if")
	if k == nil || v.Kind != yaml.ScalarNode {
		return 0, "", "", false
	}
	_, with := lookup(step, "with")
	_, f := lookup(with, "sarif_file")
	if f == nil || f.Kind != yaml.ScalarNode || strings.Contains(f.Value, "${{") {
		return 0, "", "", false
	}
	for _, part := range strings.Split(unwrapExpr(v.Value), "&&") {
		if m := hashFilesNonEmpty.FindStringSubmatch(strings.TrimSpace(part)); m != nil && path.Clean(m[1]) != path.Clean(f.Value) {
			return k.Line, m[1], f.Value, true
		}
	}
	return 0, "", "", false
}

// uploadPathFindings は、composite action key の step のうち送信へ至るもの（upload-sarif を直接使うか、送る composite action を
// 使う step）の if: に [uploadIfAllowed] を、upload-sarif の step に [sarifMismatch] を課し、送る composite action の中を辿ります。
// 違反は定義のファイルと行で add へ渡す。seen は辿った action で、循環を2度辿らない。
func uploadPathFindings(key string, actions actionSet, seen map[string]bool, add func(file string, line int, format string, args ...any)) {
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
		if k, v := lookup(st, "if"); k != nil && !uploadIfAllowed(v) {
			add(def.file, k.Line, "composite action `%s` の、SARIF の送信へ至る step の if: が、許した形（%s・always()・hashFiles('<path>') != '' の積）ではありません。%s から呼ばれた run で送らないまま成功しえます", key, harden.Guard, lineVerifyFile)
		}
		if line, got, want, bad := sarifMismatch(st); bad {
			add(def.file, line, "composite action `%s` の SARIF を送る step の if: の hashFiles('%s') が、送るファイル（with.sarif_file: %s）と違います。送らないまま成功しえます", key, got, want)
		}
		if dep, ok := localActionKey(u.Value); ok {
			uploadPathFindings(dep, actions, seen, add)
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
// なければ errActions を返す。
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
// ほかのイベント（workflow_call・pull_request・push を含む）を1つでも持つか、最上位の on: が1つでなければ false にする
// —— YAML の読み手は同じキーの重複を拒まず、[lookup] は最初の on: だけを読む。
func scheduledOnly(d wfDoc) bool {
	if len(d.events) == 0 || onKeys(d.root) != 1 {
		return false
	}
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

// onKeys は、mapping m の中のキー on の数を返します。
func onKeys(m *yaml.Node) int {
	if m == nil || m.Kind != yaml.MappingNode {
		return 0
	}
	n := 0
	for i := 0; i+1 < len(m.Content); i += 2 {
		if k := m.Content[i]; k.Kind == yaml.ScalarNode && k.Value == "on" {
			n++
		}
	}
	return n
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
