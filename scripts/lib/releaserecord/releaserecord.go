// Package releaserecord は、Release のタグの前に、固定した commit について、管理側の usecase ごとの必須の検査
// （`.github/settings/release-checks.json`）を、実際に走った run の結果と突き合わせ、記録と達否を作る
// （ADR-0601 決定25）。外界に触れず、集めた結果だけを読む。
//
// 読む結果は2つの run に限る。固定した commit で起動した scheduled-verify の run（job の結論と、対象の単位ごとの
// 結果）と、drift の run（root ごとに実際に plan した commit と木と判定）である。読めない・欠けた・重なった結果、
// 未実行・スキップ・中断・失敗は、どれも未達に数える。
package releaserecord

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/driftrecord"
	"terraform-aws-boilerplate/scripts/lib/releasecheckdecl"
	"terraform-aws-boilerplate/scripts/lib/unitresult"
)

// version は、記録の JSON の形の版。
const version = 1

// Event は、記録が読む run の起動の event。定期の run は、固定した commit の run ではないので読まない。
const Event = "workflow_dispatch"

// Status は、記録の1行の達否。
type Status string

const (
	// Met は、その行の検査が走って通ったこと。
	Met Status = "met"
	// Unmet は、その行の検査が通ったことを確かめられないこと。
	Unmet Status = "unmet"
)

// 検査の段の名前。terraform-gates の job が、段ごとに対象の単位の結果を書く（scripts/lib/unitresult）。
const (
	StageFmt             = "tf-fmt-check"
	StageLint            = "tf-lint"
	StageValidate        = "tf-validate"
	StageTest            = "tf-test"
	StagePolicyReference = "tf-policy-reference"
	StagePolicyEnv       = "tf-policy-env"
)

// Stages は、記録が読む段の一覧。
var Stages = []string{StageFmt, StageLint, StageValidate, StageTest, StagePolicyReference, StagePolicyEnv}

// 記録の行の検査の名前のうち、宣言の検査の名前でないもの。
const (
	CheckPolicy = "tf-policy"
	CheckDrift  = "drift"
	// unitsCheck は、対象の単位の結果を持つ宣言の検査。
	unitsCheck = "terraform-gates"
	// wholeUnit は、リポジトリ全体を1つの単位で判定する検査の行の単位。
	wholeUnit = "全体"
	// driftNote は、drift の行の注記。drift の plan は Policy を掛けない。
	driftNote = "plan に Policy を掛けない。Policy は tf-policy の行（mock の plan）による"
)

// Run は、記録が読む run の識別子と状態。
type Run struct {
	Workflow string `json:"workflow"`
	ID       int64  `json:"id"`
	Attempt  int    `json:"attempt"`
	Event    string `json:"event"`
	Branch   string `json:"branch"`
	SHA      string `json:"sha"`
	Status   string `json:"status"`
}

// Job は、run の attempt の job 1つ。Conclusion は、完了していなければ空。
type Job struct {
	Name       string
	Conclusion string
}

// UnitFile は、artifact から読んだ単位の結果のファイル1つ。読めなければ Err に理由を持つ。
type UnitFile struct {
	Source string
	Units  []unitresult.Unit
	Err    string
}

// DriftFile は、artifact から読んだ drift の記録のファイル1つ。読めなければ Err に理由を持つ。
type DriftFile struct {
	Source string
	Record driftrecord.Record
	Err    string
}

// Targets は、固定した commit の木から数えた、usecase ごとの対象。結果の側から数えると、走らなかった単位が
// 結果から消えたときに、期待からも消える。
//
//   - Dirs: usecase の下の Terraform のディレクトリ（tf-validate・tf-lint の単位）
//   - TestDirs: そのうち terraform test を持つもの（tf-test の単位）
//   - Roots: usecase を呼ぶ env の root（drift の単位。tf-validate・tf-lint・tf-test の単位にも足す）
//   - RootTests: Roots のうち terraform test を持つもの
//   - CheckJobs: 宣言の検査ごとに、scheduled-verify が呼ぶ workflow の job
type Targets struct {
	Dirs      map[string][]string
	TestDirs  map[string][]string
	Roots     map[string][]string
	RootTests map[string]bool
	CheckJobs map[string][]WantJob
}

// WantJob は、呼ばれる workflow の job 1つ。Name は表示名（`name` があればそれ、無ければ job の id）。Matrix は、matrix
// を持つ job の展開の数で、持たなければ0。
type WantJob struct {
	Name   string
	Matrix int
}

// Input は、記録の材料。
type Input struct {
	Release     string
	SHA         string
	Tree        string
	ReleaseBase string
	DriftBranch string
	Decl        releasecheckdecl.Decl
	Targets     Targets
	Verify      Run
	VerifyJobs  []Job
	Units       []UnitFile
	Drift       Run
	DriftFiles  []DriftFile
}

// Row は、記録の1行。usecase の1つの検査の1つの単位。
type Row struct {
	Check  string `json:"check"`
	Unit   string `json:"unit"`
	Status Status `json:"status"`
	Reason string `json:"reason,omitempty"`
	Note   string `json:"note,omitempty"`
}

// Usecase は、usecase 1つの記録。
type Usecase struct {
	Name string `json:"name"`
	Met  bool   `json:"met"`
	Rows []Row  `json:"rows"`
}

// Record は記録の全体。Problems は、usecase の行に属さない、記録の全体を未達にする理由。
type Record struct {
	Version  int       `json:"version"`
	Release  string    `json:"release"`
	SHA      string    `json:"sha"`
	Tree     string    `json:"tree"`
	Verify   Run       `json:"verify_run"`
	Drift    Run       `json:"drift_run"`
	Met      bool      `json:"met"`
	Problems []string  `json:"problems"`
	Usecases []Usecase `json:"usecases"`
}

// Judge は、in から記録を作る。宣言の対象が0件、usecase に行が0件、run が固定した commit のものでない、結果の欠け・
// 重複・読めない、未実行・スキップ・中断・失敗、drift の木の不一致・clean でない、のどれか1つで Met は偽になる。
func Judge(in Input) Record {
	rec := Record{
		Version: version, Release: in.Release, SHA: in.SHA, Tree: in.Tree, Verify: in.Verify, Drift: in.Drift,
		Problems: []string{}, Usecases: []Usecase{},
	}

	rec.Problems = append(rec.Problems, checkRun("scheduled-verify", in.Verify, in.ReleaseBase, in.SHA)...)
	rec.Problems = append(rec.Problems, checkRun("drift", in.Drift, in.DriftBranch, "")...)

	if len(in.VerifyJobs) == 0 {
		rec.Problems = append(rec.Problems, "scheduled-verify の run に job がありません")
	}

	stages, problems := indexUnits(in.Units)
	rec.Problems = append(rec.Problems, problems...)

	drifts, problems := indexDrift(in.DriftFiles)
	rec.Problems = append(rec.Problems, problems...)

	names := in.Decl.TargetNames()
	if len(names) == 0 {
		rec.Problems = append(rec.Problems, "宣言の対象の usecase が0件です")
	}

	if len(in.Decl.CommonChecks) == 0 {
		rec.Problems = append(rec.Problems, "宣言の必須の検査が0件です")
	}

	for _, name := range names {
		rec.Usecases = append(rec.Usecases, judgeUsecase(in, name, stages, drifts))
	}

	rec.Met = len(rec.Problems) == 0 && len(rec.Usecases) > 0
	for _, u := range rec.Usecases {
		rec.Met = rec.Met && u.Met
	}

	return rec
}

// checkRun は、run が固定した commit のために起動した、完了した run であることを確かめる。sha が空なら commit を
// 照らさない（drift の run は既定のブランチから起動し、各 root の plan する commit は記録が持つ）。attempt は1に限る。
// 再実行の attempt は、前の attempt の成功した job の結果を引き継ぐので、同じ attempt で走ったことを示さない。
func checkRun(label string, r Run, branch, sha string) []string {
	var out []string
	if r.ID < 1 {
		out = append(out, fmt.Sprintf("%s の run の識別子が欠けています（id %d）", label, r.ID))
	}
	if r.Attempt != 1 {
		out = append(out, fmt.Sprintf("%s の run の attempt が %d です（起動した最初の attempt でなければなりません）", label, r.Attempt))
	}
	if r.Event != Event {
		out = append(out, fmt.Sprintf("%s の run の event が %q です（%s でなければなりません）", label, r.Event, Event))
	}
	if branch == "" || r.Branch != branch {
		out = append(out, fmt.Sprintf("%s の run の ref が %q です（%q でなければなりません）", label, r.Branch, branch))
	}
	if sha != "" && r.SHA != sha {
		out = append(out, fmt.Sprintf("%s の run の commit %s が、固定した commit %s と違います", label, r.SHA, sha))
	}
	if r.Status != "completed" {
		out = append(out, fmt.Sprintf("%s の run が完了していません（status %q）", label, r.Status))
	}

	return out
}

// indexUnits は、段ごとに単位の結果を引ける形にする。読めないファイル、2つのファイルに現れる段、記録が読む段の
// 欠けは、記録の全体の問題にする。記録が読まない段は読み飛ばす。
func indexUnits(files []UnitFile) (map[string]map[string]unitresult.Status, []string) {
	var problems []string
	stages := map[string]map[string]unitresult.Status{}
	from := map[string]string{}

	for _, f := range files {
		if f.Err != "" {
			problems = append(problems, fmt.Sprintf("単位の結果 %s を読めません: %s", f.Source, f.Err))

			continue
		}

		seenHere := map[string]bool{}
		for _, u := range f.Units {
			if !slices.Contains(Stages, u.Stage) {
				continue
			}
			if prev, ok := from[u.Stage]; ok && prev != f.Source {
				if !seenHere[u.Stage] {
					problems = append(problems, fmt.Sprintf("段 %s の結果が %s と %s の両方にあります", u.Stage, prev, f.Source))
				}
				seenHere[u.Stage] = true

				continue
			}
			from[u.Stage] = f.Source
			if stages[u.Stage] == nil {
				stages[u.Stage] = map[string]unitresult.Status{}
			}
			stages[u.Stage][u.Unit] = u.Status
		}
	}

	for _, s := range Stages {
		if _, ok := from[s]; !ok {
			problems = append(problems, fmt.Sprintf("段 %s の単位の結果がありません", s))
		}
	}

	return stages, problems
}

// indexDrift は、state ごとに drift の記録を集める。読めないファイルは記録の全体の問題にする。
func indexDrift(files []DriftFile) (map[string][]driftrecord.Record, []string) {
	var problems []string
	out := map[string][]driftrecord.Record{}

	for _, f := range files {
		if f.Err != "" {
			problems = append(problems, fmt.Sprintf("drift の記録 %s を読めません: %s", f.Source, f.Err))

			continue
		}
		out[f.Record.State] = append(out[f.Record.State], f.Record)
	}

	if len(files) == 0 {
		problems = append(problems, "drift の記録が0件です")
	}

	return out, problems
}

func judgeUsecase(in Input, name string, stages map[string]map[string]unitresult.Status, drifts map[string][]driftrecord.Record) Usecase {
	u := Usecase{Name: name, Rows: []Row{}}

	for _, c := range in.Decl.CommonChecks {
		u.Rows = append(u.Rows, jobRow(c, in.Targets.CheckJobs[c], in.VerifyJobs))
		if c == unitsCheck {
			u.Rows = append(u.Rows, unitRows(in.Targets, name, stages)...)
			u.Rows = append(u.Rows, policyRows(in.Decl, name, stages)...)
		}
	}

	u.Rows = append(u.Rows, driftRows(in.Targets.Roots[name], in.Tree, drifts)...)

	u.Met = len(u.Rows) > 0
	for _, r := range u.Rows {
		u.Met = u.Met && r.Status == Met
	}

	return u
}

// jobRow は、宣言の検査 check の job（scheduled-verify の `call-<check> / <job>`）の行。want の job ごとに、matrix で
// なければちょうど1つ、matrix なら展開の数ちょうどの、名前の重ならない job が在り、`call-<check> / ` で始まるすべての
// job が success のときに限り満たす。matrix の job は、名前に式があれば式の前までの字面で、無ければ `<名前> (` で当てる。
func jobRow(check string, want []WantJob, jobs []Job) Row {
	prefix := "call-" + check + " / "
	row := Row{Check: check, Unit: wholeUnit, Status: Unmet}
	if len(want) == 0 {
		row.Reason = "期待する job を数えられません"

		return row
	}

	var reasons []string
	for _, w := range want {
		match := func(name string) bool { return name == prefix+w.Name }
		if w.Matrix > 0 {
			literal := w.Name + " ("
			if before, _, ok := strings.Cut(w.Name, "${{"); ok {
				literal = before
			}
			match = func(name string) bool { return strings.HasPrefix(name, prefix+literal) }
		}
		names := map[string]int{}
		n := 0
		for _, j := range jobs {
			if match(j.Name) {
				names[j.Name]++
				n++
			}
		}
		expect := max(w.Matrix, 1)
		switch {
		case n == 0:
			reasons = append(reasons, "job "+prefix+w.Name+" がありません")
		case n != expect || len(names) != n:
			reasons = append(reasons, fmt.Sprintf("job %s%s が %d 件（名前の違うもの %d 件）あります。%d 件でなければなりません", prefix, w.Name, n, len(names), expect))
		}
	}

	for _, j := range jobs {
		if !strings.HasPrefix(j.Name, prefix) || j.Conclusion == "success" {
			continue
		}
		c := j.Conclusion
		if c == "" {
			c = "未完了"
		}
		reasons = append(reasons, fmt.Sprintf("%s: %s", j.Name, c))
	}

	if len(reasons) > 0 {
		row.Reason = strings.Join(reasons, "、")

		return row
	}
	row.Status = Met

	return row
}

// unitRows は、terraform-gates の段ごとの、usecase の対象の単位の行。期待する単位は、木から数えたものと、結果に
// 現れた usecase の下の単位の和である。木の数え方と道具の数え方がずれても、どちらの側の単位も見る。
func unitRows(t Targets, name string, stages map[string]map[string]unitresult.Status) []Row {
	roots := t.Roots[name]
	var rootTests []string
	for _, r := range roots {
		if t.RootTests[r] {
			rootTests = append(rootTests, r)
		}
	}

	prefix := "usecases/" + name
	want := map[string][]string{
		StageFmt:      {"usecases", "env"},
		StageValidate: withSeen(append(slices.Clone(t.Dirs[name]), roots...), stages[StageValidate], prefix),
		StageLint:     withSeen(append(slices.Clone(t.Dirs[name]), roots...), stages[StageLint], prefix),
		StageTest:     withSeen(append(slices.Clone(t.TestDirs[name]), rootTests...), stages[StageTest], prefix),
	}

	var rows []Row
	for _, stage := range []string{StageFmt, StageValidate, StageTest, StageLint} {
		units := want[stage]
		if len(units) == 0 {
			rows = append(rows, Row{Check: stage, Unit: prefix, Status: Unmet, Reason: "対象の単位が0件です"})

			continue
		}
		for _, unit := range units {
			rows = append(rows, statusRow(stage, unit, stages[stage]))
		}
	}

	return rows
}

// withSeen は、want に、got に現れた prefix の下の単位を足し、重なりを除いて辞書順にする。
func withSeen(want []string, got map[string]unitresult.Status, prefix string) []string {
	set := map[string]bool{}
	for _, w := range want {
		set[w] = true
	}
	for unit := range got {
		if unit == prefix || strings.HasPrefix(unit, prefix+"/") {
			set[unit] = true
		}
	}

	return slices.Sorted(maps.Keys(set))
}

func statusRow(stage, unit string, got map[string]unitresult.Status) Row {
	row := Row{Check: stage, Unit: unit, Status: Unmet}
	status, ok := got[unit]
	switch {
	case !ok:
		row.Reason = "結果にありません"
	case status == unitresult.Success:
		row.Status = Met
	default:
		row.Reason = string(status)
	}

	return row
}

// policyRows は、usecase に掛かる Policy の package ごとの行。package は、reference と env のどちらかの入力で
// 評価されて通り、どちらの入力でも落ちていなければ満たす。
func policyRows(d releasecheckdecl.Decl, name string, stages map[string]map[string]unitresult.Status) []Row {
	pkgs := append(slices.Clone(d.CommonPackages), d.Usecases[name].Packages...)
	slices.Sort(pkgs)

	rows := make([]Row, 0, len(pkgs))
	for _, p := range pkgs {
		row := Row{Check: CheckPolicy, Unit: p, Status: Unmet}
		var success bool
		var failed []string
		for _, s := range []string{StagePolicyReference, StagePolicyEnv} {
			switch stages[s][p] {
			case unitresult.Success:
				success = true
			case unitresult.Failure:
				failed = append(failed, s)
			}
		}
		switch {
		case len(failed) > 0:
			row.Reason = "failure（" + strings.Join(failed, "・") + "）"
		case !success:
			row.Reason = "どの入力でも評価されていません"
		default:
			row.Status = Met
		}
		rows = append(rows, row)
	}

	return rows
}

// driftRows は、usecase を呼ぶ root ごとの drift の行。root の記録がちょうど1つあり、その木が固定した commit の木と
// 一致し、clean であるときに限り満たす（ADR-0601 決定25）。
func driftRows(roots []string, tree string, drifts map[string][]driftrecord.Record) []Row {
	if len(roots) == 0 {
		return []Row{{Check: CheckDrift, Unit: "env", Status: Unmet, Reason: "usecase を呼ぶ root がありません", Note: driftNote}}
	}

	rows := make([]Row, 0, len(roots))
	for _, root := range roots {
		row := Row{Check: CheckDrift, Unit: root, Status: Unmet, Note: driftNote}
		state, ok := StateOf(root)
		recs := drifts[state]
		switch {
		case !ok:
			row.Reason = "root から state の名前を決められません"
		case len(recs) == 0:
			row.Reason = "記録がありません（" + state + "）"
		case len(recs) > 1:
			row.Reason = fmt.Sprintf("記録が %d 件あります（%s）", len(recs), state)
		case recs[0].Tree != tree:
			row.Reason = fmt.Sprintf("plan した commit %s の木 %s が、固定した commit の木と違います", recs[0].SHA, recs[0].Tree)
		case recs[0].Result != driftrecord.Clean:
			row.Reason = "判定が " + string(recs[0].Result) + " です"
		default:
			row.Status = Met
		}
		rows = append(rows, row)
	}

	return rows
}

// StateOf は、env の root のディレクトリから drift の state の名前を返す。`env/<env>/identity` は
// `<env>-identity`、`env/<env>` は `<env>-workload`。
func StateOf(root string) (string, bool) {
	parts := strings.Split(root, "/")
	switch {
	case len(parts) == 2 && parts[0] == "env" && parts[1] != "":
		return parts[1] + "-workload", true
	case len(parts) == 3 && parts[0] == "env" && parts[1] != "" && parts[2] == "identity":
		return parts[1] + "-identity", true
	default:
		return "", false
	}
}

// Marshal は、記録を asset に添える JSON にする。
func (r Record) Marshal() ([]byte, error) {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return nil, err
	}

	return append(b, '\n'), nil
}
