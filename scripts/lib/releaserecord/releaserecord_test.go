package releaserecord

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/driftrecord"
	"scripts/lib/releasecheckdecl"
	"scripts/lib/unitresult"
)

var (
	sha      = strings.Repeat("a", 40)
	tree     = strings.Repeat("b", 40)
	otherSHA = strings.Repeat("c", 40)
	otherTr  = strings.Repeat("d", 40)
)

// goodInput は、すべての行を満たす材料を返す。usecase は finops 1つで、env/admin と env/prd/identity から呼ばれる。
func goodInput() Input {
	return Input{
		Release: "v1.0.0", SHA: sha, Tree: tree, ReleaseBase: "production", DriftBranch: "release/v1.0.0",
		Decl: releasecheckdecl.Decl{
			CommonChecks:   []string{"terraform-gates", "checkov"},
			CommonPackages: []string{"plan.input"},
			Usecases:       map[string]releasecheckdecl.Usecase{"finops": {Packages: []string{"plan.finops"}}},
		},
		Targets: Targets{
			Dirs:      map[string][]string{"finops": {"usecases/finops", "usecases/finops/reference"}},
			TestDirs:  map[string][]string{"finops": {"usecases/finops"}},
			Roots:     map[string][]string{"finops": {"env/admin", "env/prd/identity"}},
			RootTests: map[string]bool{"env/admin": true},
			CheckJobs: map[string][]string{
				"terraform-gates": {"tf-lint", "tf-validate-test"},
				"checkov":         {"checkov"},
			},
		},
		Verify: Run{Workflow: "scheduled-verify.yaml", ID: 1, Attempt: 1, Event: Event, Branch: "production", SHA: sha, Status: "completed"},
		VerifyJobs: []Job{
			{Name: "call-terraform-gates / tf-validate-test", Conclusion: "success"},
			{Name: "call-terraform-gates / tf-lint", Conclusion: "success"},
			{Name: "call-checkov / checkov", Conclusion: "success"},
		},
		Units: []UnitFile{
			{Source: "fmt.json", Units: []unitresult.Unit{
				{Stage: StageFmt, Unit: "usecases", Status: unitresult.Success},
				{Stage: StageFmt, Unit: "env", Status: unitresult.Success},
				{Stage: StageFmt, Unit: "modules", Status: unitresult.Success},
			}},
			{Source: "validate.json", Units: units(StageValidate, "usecases/finops", "usecases/finops/reference", "env/admin", "env/prd/identity")},
			{Source: "test.json", Units: units(StageTest, "usecases/finops", "env/admin")},
			{Source: "lint.json", Units: units(StageLint, "usecases/finops", "usecases/finops/reference", "env/admin", "env/prd/identity")},
			{Source: "policy-reference.json", Units: []unitresult.Unit{
				{Stage: StagePolicyReference, Unit: "plan.input", Status: unitresult.Success},
				{Stage: StagePolicyReference, Unit: "plan.finops", Status: unitresult.Success},
			}},
			{Source: "policy-env.json", Units: []unitresult.Unit{
				{Stage: StagePolicyEnv, Unit: "plan.input", Status: unitresult.Success},
				{Stage: StagePolicyEnv, Unit: "plan.finops", Status: unitresult.NotRun},
			}},
		},
		Drift: Run{Workflow: "terraform-drift.yaml", ID: 2, Attempt: 1, Event: Event, Branch: "release/v1.0.0", SHA: otherSHA, Status: "completed"},
		DriftFiles: []DriftFile{
			{Source: "a.json", Record: driftrecord.Record{Version: 1, State: "admin-workload", SHA: otherSHA, Tree: tree, Result: driftrecord.Clean}},
			{Source: "b.json", Record: driftrecord.Record{Version: 1, State: "prd-identity", SHA: sha, Tree: tree, Result: driftrecord.Clean}},
		},
	}
}

func units(stage string, names ...string) []unitresult.Unit {
	out := make([]unitresult.Unit, 0, len(names))
	for _, n := range names {
		out = append(out, unitresult.Unit{Stage: stage, Unit: n, Status: unitresult.Success})
	}

	return out
}

// unmet は、記録の未達の行を「検査 単位: 理由」の形で返す。
func unmet(r Record) []string {
	var out []string
	for _, u := range r.Usecases {
		for _, row := range u.Rows {
			if row.Status != Met {
				out = append(out, row.Check+" "+row.Unit+": "+row.Reason)
			}
		}
	}

	return out
}

func TestJudge(t *testing.T) {
	t.Parallel()

	t.Run("すべての単位が成功し、drift が固定した commit の木で clean なら達成", func(t *testing.T) {
		t.Parallel()
		in := goodInput()
		r := Judge(in)
		assert.True(t, r.Met, "problems=%v unmet=%v", r.Problems, unmet(r))
		assert.Empty(t, r.Problems)
		assert.Equal(t, "v1.0.0", r.Release)
		assert.Equal(t, sha, r.SHA)
		assert.Equal(t, tree, r.Tree)
		assert.Equal(t, in.Verify, r.Verify)
		assert.Equal(t, in.Drift, r.Drift)
		require.Len(t, r.Usecases, 1)
		assert.True(t, r.Usecases[0].Met)
	})

	t.Run("2つ目の usecase だけが未達なら、全体も未達", func(t *testing.T) {
		t.Parallel()
		in := goodInput()
		in.Decl.Usecases["zeta"] = releasecheckdecl.Usecase{Packages: []string{"plan.finops"}}
		in.Targets.Dirs["zeta"] = []string{"usecases/zeta"}
		in.Targets.TestDirs["zeta"] = []string{"usecases/zeta"}
		in.Targets.Roots["zeta"] = []string{"env/admin"}
		in.Units[1].Units = append(in.Units[1].Units, unitresult.Unit{Stage: StageValidate, Unit: "usecases/zeta", Status: unitresult.Success})
		in.Units[2].Units = append(in.Units[2].Units, unitresult.Unit{Stage: StageTest, Unit: "usecases/zeta", Status: unitresult.Success})
		// zeta の lint だけが欠ける。
		r := Judge(in)
		require.Len(t, r.Usecases, 2)
		assert.True(t, r.Usecases[0].Met, "finops: %v", unmet(r))
		assert.False(t, r.Usecases[1].Met)
		assert.False(t, r.Met)
		assert.Contains(t, unmet(r), "tf-lint usecases/zeta: 結果にありません")
	})

	cases := map[string]struct {
		mutate  func(in *Input)
		problem string
		row     string
	}{
		"宣言の必須の検査が0件": {
			mutate:  func(in *Input) { in.Decl.CommonChecks = nil },
			problem: "宣言の必須の検査が0件です",
		},
		"宣言の対象が0件": {
			mutate:  func(in *Input) { in.Decl.Usecases = nil },
			problem: "宣言の対象の usecase が0件です",
		},
		"検査の run が定期の起動": {
			mutate:  func(in *Input) { in.Verify.Event = "schedule" },
			problem: `scheduled-verify の run の event が "schedule" です`,
		},
		"検査の run の commit が固定した commit と違う": {
			mutate:  func(in *Input) { in.Verify.SHA = otherSHA },
			problem: "固定した commit " + sha + " と違います",
		},
		"検査の run の ref が基点でない": {
			mutate:  func(in *Input) { in.Verify.Branch = "develop" },
			problem: `scheduled-verify の run の ref が "develop" です`,
		},
		"検査の run が再実行の attempt": {
			mutate:  func(in *Input) { in.Verify.Attempt = 2 },
			problem: "scheduled-verify の run の attempt が 2 です",
		},
		"drift の run が再実行の attempt": {
			mutate:  func(in *Input) { in.Drift.Attempt = 2 },
			problem: "drift の run の attempt が 2 です",
		},
		"検査の run が完了していない": {
			mutate:  func(in *Input) { in.Verify.Status = "in_progress" },
			problem: "scheduled-verify の run が完了していません",
		},
		"drift の run が既定のブランチでない": {
			mutate:  func(in *Input) { in.Drift.Branch = "production" },
			problem: `drift の run の ref が "production" です`,
		},
		"検査の run に job が無い": {
			mutate:  func(in *Input) { in.VerifyJobs = nil },
			problem: "scheduled-verify の run に job がありません",
		},
		"単位の結果のファイルを読めない": {
			mutate:  func(in *Input) { in.Units[0] = UnitFile{Source: "fmt.json", Err: "壊れています"} },
			problem: "単位の結果 fmt.json を読めません",
		},
		"段の結果が欠けている": {
			mutate:  func(in *Input) { in.Units = in.Units[:5] },
			problem: "段 tf-policy-env の単位の結果がありません",
		},
		"段の結果が2つのファイルにある": {
			mutate: func(in *Input) {
				in.Units = append(in.Units, UnitFile{Source: "dup.json", Units: units(StageValidate, "usecases/finops")})
			},
			problem: "段 tf-validate の結果が validate.json と dup.json の両方にあります",
		},
		"drift の記録が0件": {
			mutate:  func(in *Input) { in.DriftFiles = nil },
			problem: "drift の記録が0件です",
		},
		"drift の記録を読めない": {
			mutate: func(in *Input) {
				in.DriftFiles = append(in.DriftFiles, DriftFile{Source: "x.json", Err: "版が違います"})
			},
			problem: "drift の記録 x.json を読めません",
		},
		"job が skipped": {
			mutate: func(in *Input) { in.VerifyJobs[2].Conclusion = "skipped" },
			row:    "checkov 全体: call-checkov / checkov: skipped",
		},
		"job が未完了": {
			mutate: func(in *Input) { in.VerifyJobs[2].Conclusion = "" },
			row:    "checkov 全体: call-checkov / checkov: 未完了",
		},
		"宣言の検査の job が無い": {
			mutate: func(in *Input) { in.VerifyJobs = in.VerifyJobs[:2] },
			row:    "checkov 全体: job call-checkov / checkov がありません",
		},
		"宣言の検査を構成する job の一部が無い": {
			mutate: func(in *Input) { in.VerifyJobs = slices.Delete(in.VerifyJobs, 1, 2) },
			row:    "terraform-gates 全体: job call-terraform-gates / tf-lint がありません",
		},
		"宣言の検査の job が2つある": {
			mutate: func(in *Input) { in.VerifyJobs = append(in.VerifyJobs, in.VerifyJobs[2]) },
			row:    "checkov 全体: job call-checkov / checkov が 2 件あります",
		},
		"宣言の検査の期待する job を数えられていない": {
			mutate: func(in *Input) { in.Targets.CheckJobs = nil },
			row:    "checkov 全体: 期待する job を数えられません",
		},
		"単位が not-run": {
			mutate: func(in *Input) { in.Units[1].Units[1].Status = unitresult.NotRun },
			row:    "tf-validate usecases/finops/reference: not-run",
		},
		"木にある単位が結果に無い": {
			mutate: func(in *Input) { in.Units[3].Units = in.Units[3].Units[1:] },
			row:    "tf-lint usecases/finops: 結果にありません",
		},
		"結果にだけある usecase の下の単位が失敗": {
			mutate: func(in *Input) {
				in.Units[1].Units = append(in.Units[1].Units, unitresult.Unit{Stage: StageValidate, Unit: "usecases/finops/internal/x", Status: unitresult.Failure})
			},
			row: "tf-validate usecases/finops/internal/x: failure",
		},
		"fmt の走査の root が欠けている": {
			mutate: func(in *Input) { in.Units[0].Units = in.Units[0].Units[:1] },
			row:    "tf-fmt-check env: 結果にありません",
		},
		"terraform test を持つ root の結果が無い": {
			mutate: func(in *Input) { in.Units[2].Units = in.Units[2].Units[:1] },
			row:    "tf-test env/admin: 結果にありません",
		},
		"tf-test の対象が0件": {
			mutate: func(in *Input) {
				in.Targets.TestDirs = nil
				in.Targets.RootTests = nil
				in.Units[2].Units = units(StageTest, "usecases/other")
			},
			row: "tf-test usecases/finops: 対象の単位が0件です",
		},
		"Policy の package がどちらかの入力で落ちる": {
			mutate: func(in *Input) { in.Units[5].Units[0].Status = unitresult.Failure },
			row:    "tf-policy plan.input: failure（tf-policy-env）",
		},
		"Policy の package がどの入力でも評価されていない": {
			mutate: func(in *Input) { in.Units[4].Units[1].Status = unitresult.NotRun },
			row:    "tf-policy plan.finops: どの入力でも評価されていません",
		},
		"drift の記録が root に無い": {
			mutate: func(in *Input) { in.DriftFiles = in.DriftFiles[:1] },
			row:    "drift env/prd/identity: 記録がありません（prd-identity）",
		},
		"drift の記録が root に2つある": {
			mutate: func(in *Input) { in.DriftFiles = append(in.DriftFiles, in.DriftFiles[1]) },
			row:    "drift env/prd/identity: 記録が 2 件あります（prd-identity）",
		},
		"drift の plan した木が固定した commit の木と違う": {
			mutate: func(in *Input) { in.DriftFiles[0].Record.Tree = otherTr },
			row:    "drift env/admin: plan した commit " + otherSHA + " の木 " + otherTr + " が、固定した commit の木と違います",
		},
		"drift の判定が clean でない": {
			mutate: func(in *Input) { in.DriftFiles[0].Record.Result = driftrecord.Drift },
			row:    "drift env/admin: 判定が drift です",
		},
		"usecase を呼ぶ root が無い": {
			mutate: func(in *Input) { in.Targets.Roots = nil },
			row:    "drift env: usecase を呼ぶ root がありません",
		},
	}
	for name, c := range cases {
		t.Run(name+"なら未達", func(t *testing.T) {
			t.Parallel()
			in := goodInput()
			c.mutate(&in)
			r := Judge(in)
			assert.False(t, r.Met)
			if c.problem != "" {
				assert.Contains(t, strings.Join(r.Problems, "\n"), c.problem)
			}
			if c.row != "" {
				assert.Contains(t, unmet(r), c.row)
				require.NotEmpty(t, r.Usecases)
				assert.False(t, r.Usecases[0].Met)
			}
		})
	}
}

func Test_checkRun(t *testing.T) {
	t.Parallel()

	good := Run{ID: 1, Attempt: 1, Event: Event, Branch: "production", SHA: sha, Status: "completed"}

	t.Run("固定した commit の、完了した手動の run なら問題なし", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, checkRun("v", good, "production", sha))
	})

	t.Run("sha が空なら commit を照らさない", func(t *testing.T) {
		t.Parallel()
		r := good
		r.SHA = otherSHA
		assert.Empty(t, checkRun("v", r, "production", ""))
	})

	t.Run("識別子が欠けていれば問題にする", func(t *testing.T) {
		t.Parallel()
		r := good
		r.ID = 0
		assert.Equal(t, []string{"v の run の識別子が欠けています（id 0）"}, checkRun("v", r, "production", sha))
	})

	t.Run("attempt が1でなければ問題にする", func(t *testing.T) {
		t.Parallel()
		r := good
		r.Attempt = 0
		assert.Len(t, checkRun("v", r, "production", sha), 1)
	})

	t.Run("期待する ref が空なら、どの ref も受けない", func(t *testing.T) {
		t.Parallel()
		r := good
		r.Branch = ""
		assert.Len(t, checkRun("v", r, "", sha), 1)
	})
}

func Test_indexUnits(t *testing.T) {
	t.Parallel()

	t.Run("記録が読まない段は読み飛ばす", func(t *testing.T) {
		t.Parallel()
		files := []UnitFile{{Source: "x.json", Units: units("tf-other", "a")}}
		got, problems := indexUnits(files)
		assert.NotContains(t, got, "tf-other")
		assert.Len(t, problems, len(Stages))
	})

	t.Run("ファイルが0件なら、すべての段の欠けを問題にする", func(t *testing.T) {
		t.Parallel()
		_, problems := indexUnits(nil)
		assert.Len(t, problems, len(Stages))
	})

	t.Run("同じ段が2つのファイルにあれば、後のファイルの単位を数えずに問題にする", func(t *testing.T) {
		t.Parallel()
		files := []UnitFile{
			{Source: "a.json", Units: units(StageFmt, "usecases")},
			{Source: "b.json", Units: []unitresult.Unit{{Stage: StageFmt, Unit: "usecases", Status: unitresult.Failure}, {Stage: StageFmt, Unit: "env", Status: unitresult.Success}}},
		}
		got, problems := indexUnits(files)
		assert.Equal(t, map[string]unitresult.Status{"usecases": unitresult.Success}, got[StageFmt])
		assert.Contains(t, problems, "段 tf-fmt-check の結果が a.json と b.json の両方にあります")
	})
}

func Test_indexDrift(t *testing.T) {
	t.Parallel()

	t.Run("state ごとに記録を集める", func(t *testing.T) {
		t.Parallel()
		rec := driftrecord.Record{State: "prd-identity", SHA: sha, Tree: tree, Result: driftrecord.Clean}
		got, problems := indexDrift([]DriftFile{{Source: "a", Record: rec}, {Source: "b", Record: rec}})
		assert.Empty(t, problems)
		assert.Len(t, got["prd-identity"], 2)
	})

	t.Run("0件なら問題にする", func(t *testing.T) {
		t.Parallel()
		_, problems := indexDrift(nil)
		assert.Equal(t, []string{"drift の記録が0件です"}, problems)
	})
}

func Test_judgeUsecase(t *testing.T) {
	t.Parallel()

	t.Run("terraform-gates の行の後に、単位と Policy の行を置き、最後に drift の行を置く", func(t *testing.T) {
		t.Parallel()
		in := goodInput()
		stages, _ := indexUnits(in.Units)
		drifts, _ := indexDrift(in.DriftFiles)
		u := judgeUsecase(in, "finops", stages, drifts)
		require.True(t, u.Met)
		var checks []string
		for _, g := range groups(u.Rows) {
			checks = append(checks, g.check)
		}
		assert.Equal(t, []string{"terraform-gates", StageFmt, StageValidate, StageTest, StageLint, CheckPolicy, "checkov", CheckDrift}, checks)
	})

	t.Run("terraform-gates が宣言に無ければ、単位と Policy の行を置かない", func(t *testing.T) {
		t.Parallel()
		in := goodInput()
		in.Decl.CommonChecks = []string{"checkov"}
		drifts, _ := indexDrift(in.DriftFiles)
		u := judgeUsecase(in, "finops", nil, drifts)
		assert.True(t, u.Met)
		assert.Len(t, u.Rows, 3)
	})
}

func Test_jobRow(t *testing.T) {
	t.Parallel()

	ok := func(name string) Job { return Job{Name: name, Conclusion: "success"} }

	t.Run("期待する job がそれぞれ1つ在り、すべて success なら満たす", func(t *testing.T) {
		t.Parallel()
		row := jobRow("s", []string{"a", "b (1/2)"}, []Job{ok("call-s / a"), ok("call-s / b (1/2)"), ok("call-x / a")})
		assert.Equal(t, Row{Check: "s", Unit: "全体", Status: Met}, row)
	})

	t.Run("接頭辞の違う検査の job を数えない", func(t *testing.T) {
		t.Parallel()
		row := jobRow("kics", []string{"kics"}, []Job{ok("call-kics-extra / kics")})
		assert.Equal(t, "job call-kics / kics がありません", row.Reason)
	})

	t.Run("同じ検査の job のどれか1つが落ちれば未達", func(t *testing.T) {
		t.Parallel()
		row := jobRow("go", []string{"a", "b"}, []Job{ok("call-go / a"), {Name: "call-go / b", Conclusion: "cancelled"}})
		assert.Equal(t, Row{Check: "go", Unit: "全体", Status: Unmet, Reason: "call-go / b: cancelled"}, row)
	})

	t.Run("期待の外の job も落ちていれば未達", func(t *testing.T) {
		t.Parallel()
		row := jobRow("go", []string{"a"}, []Job{ok("call-go / a"), {Name: "call-go / z", Conclusion: "failure"}})
		assert.Equal(t, Row{Check: "go", Unit: "全体", Status: Unmet, Reason: "call-go / z: failure"}, row)
	})

	t.Run("同じ名前の job が2つあれば未達", func(t *testing.T) {
		t.Parallel()
		row := jobRow("go", []string{"a"}, []Job{ok("call-go / a"), ok("call-go / a")})
		assert.Equal(t, "job call-go / a が 2 件あります", row.Reason)
	})

	t.Run("matrix の展開の1つが別の名前に替わっていれば未達", func(t *testing.T) {
		t.Parallel()
		row := jobRow("g", []string{"rego (1/2)", "rego (2/2)"}, []Job{ok("call-g / rego (1/2)"), ok("call-g / rego (3/2)")})
		assert.Equal(t, "job call-g / rego (2/2) がありません", row.Reason)
	})
}

func Test_unitRows(t *testing.T) {
	t.Parallel()

	t.Run("root の terraform test は、test を持つ root だけを期待する", func(t *testing.T) {
		t.Parallel()
		in := goodInput()
		stages, _ := indexUnits(in.Units)
		var tests []string
		for _, r := range unitRows(in.Targets, "finops", stages) {
			if r.Check == StageTest {
				tests = append(tests, r.Unit)
			}
		}
		assert.Equal(t, []string{"env/admin", "usecases/finops"}, tests)
	})
}

func Test_withSeen(t *testing.T) {
	t.Parallel()

	t.Run("接頭辞の下の単位だけを足し、名前の前方一致は足さない", func(t *testing.T) {
		t.Parallel()
		got := withSeen([]string{"env/admin"}, map[string]unitresult.Status{
			"usecases/finops": unitresult.Success, "usecases/finops/x": unitresult.Success, "usecases/finops-other": unitresult.Success,
		}, "usecases/finops")
		assert.Equal(t, []string{"env/admin", "usecases/finops", "usecases/finops/x"}, got)
	})
}

func Test_statusRow(t *testing.T) {
	t.Parallel()

	t.Run("段の結果が無ければ未達", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, Row{Check: StageLint, Unit: "u", Status: Unmet, Reason: "結果にありません"}, statusRow(StageLint, "u", nil))
	})

	t.Run("success なら満たす", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, Met, statusRow(StageLint, "u", map[string]unitresult.Status{"u": unitresult.Success}).Status)
	})
}

func Test_policyRows(t *testing.T) {
	t.Parallel()

	t.Run("共通の package と usecase の package を辞書順に並べる", func(t *testing.T) {
		t.Parallel()
		in := goodInput()
		stages, _ := indexUnits(in.Units)
		rows := policyRows(in.Decl, "finops", stages)
		require.Len(t, rows, 2)
		assert.Equal(t, "plan.finops", rows[0].Unit)
		assert.Equal(t, "plan.input", rows[1].Unit)
	})

	t.Run("片方の入力で通り、もう片方で落ちれば未達", func(t *testing.T) {
		t.Parallel()
		d := releasecheckdecl.Decl{Usecases: map[string]releasecheckdecl.Usecase{"u": {Packages: []string{"plan.p"}}}}
		stages := map[string]map[string]unitresult.Status{
			StagePolicyReference: {"plan.p": unitresult.Failure},
			StagePolicyEnv:       {"plan.p": unitresult.Success},
		}
		assert.Equal(t, "failure（tf-policy-reference）", policyRows(d, "u", stages)[0].Reason)
	})
}

func Test_driftRows(t *testing.T) {
	t.Parallel()

	t.Run("state の名前を決められない root は未達", func(t *testing.T) {
		t.Parallel()
		rows := driftRows([]string{"modules/x"}, tree, nil)
		assert.Equal(t, "root から state の名前を決められません", rows[0].Reason)
	})

	t.Run("満たした行にも Policy を掛けない注記を付ける", func(t *testing.T) {
		t.Parallel()
		rows := driftRows([]string{"env/prd"}, tree, map[string][]driftrecord.Record{
			"prd-workload": {{State: "prd-workload", SHA: sha, Tree: tree, Result: driftrecord.Clean}},
		})
		assert.Equal(t, Met, rows[0].Status)
		assert.Contains(t, rows[0].Note, "Policy を掛けない")
	})
}

func TestStateOf(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		state string
		ok    bool
	}{
		"env/prd":            {"prd-workload", true},
		"env/log-archive":    {"log-archive-workload", true},
		"env/admin/identity": {"admin-identity", true},
		"env/admin/other":    {"", false},
		"env":                {"", false},
		"env//identity":      {"", false},
		"usecases/finops":    {"", false},
	}
	for root, c := range cases {
		t.Run(root+" を読む", func(t *testing.T) {
			t.Parallel()
			state, ok := StateOf(root)
			assert.Equal(t, c.state, state)
			assert.Equal(t, c.ok, ok)
		})
	}
}

func TestRecord_Marshal(t *testing.T) {
	t.Parallel()

	t.Run("記録を JSON にし、読み戻すと同じ記録になる", func(t *testing.T) {
		t.Parallel()
		r := Judge(goodInput())
		b, err := r.Marshal()
		require.NoError(t, err)
		var back Record
		require.NoError(t, json.Unmarshal(b, &back))
		assert.Equal(t, r, back)
		assert.True(t, strings.HasSuffix(string(b), "}\n"))
	})
}

func Test_unitIndex_add(t *testing.T) {
	t.Parallel()

	newIndex := func() unitIndex {
		return unitIndex{stages: map[string]map[string]unitresult.Status{}, from: map[string]string{}}
	}

	t.Run("記録が読む段の単位の結果と、段を持つファイルを控える", func(t *testing.T) {
		t.Parallel()
		ix := newIndex()
		ix.add(UnitFile{Source: "a.json", Units: append(units(StageFmt, "usecases"), units("tf-other", "x")...)})
		assert.Equal(t, map[string]map[string]unitresult.Status{StageFmt: {"usecases": unitresult.Success}}, ix.stages)
		assert.Equal(t, map[string]string{StageFmt: "a.json"}, ix.from)
		assert.Empty(t, ix.problems)
	})

	t.Run("読めないファイルは問題に足す", func(t *testing.T) {
		t.Parallel()
		ix := newIndex()
		ix.add(UnitFile{Source: "a.json", Err: "壊れている"})
		assert.Equal(t, []string{"単位の結果 a.json を読めません: 壊れている"}, ix.problems)
	})

	t.Run("別のファイルに現れた段は、同じファイルの中で1度だけ問題に足し、数えない", func(t *testing.T) {
		t.Parallel()
		ix := newIndex()
		ix.add(UnitFile{Source: "a.json", Units: units(StageFmt, "usecases")})
		ix.add(UnitFile{Source: "b.json", Units: []unitresult.Unit{{Stage: StageFmt, Unit: "usecases", Status: unitresult.Failure}, {Stage: StageFmt, Unit: "env", Status: unitresult.Success}}})
		assert.Equal(t, map[string]unitresult.Status{"usecases": unitresult.Success}, ix.stages[StageFmt])
		assert.Equal(t, []string{"段 tf-fmt-check の結果が a.json と b.json の両方にあります"}, ix.problems)
	})
}
