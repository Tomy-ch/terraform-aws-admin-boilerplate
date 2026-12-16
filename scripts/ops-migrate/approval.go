package main

import (
	"regexp"
	"slices"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/ghactions"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

var runIDPattern = regexp.MustCompile(`^[1-9][0-9]{0,19}$`)

// ghApproval は、GitHub の「List approvals for a workflow run」の1件の、照合に要る部分です。
type ghApproval struct {
	State        string          `json:"state"`
	Environments []ghEnvironment `json:"environments"`
	User         struct {
		Login string `json:"login"`
	} `json:"user"`
}

type ghEnvironment struct {
	Name string `json:"name"`
}

// runApprover は、run の environment の承認者を返します。その environment の承認が無いか、拒否が1つでも在れば
// errNotApproved です。承認者が2人以上なら、名前の順に `,` でつなぐ。
func runApprover(api ghactions.API, runID, environment string) (string, error) {
	if !runIDPattern.MatchString(runID) {
		return "", xerrors.Wrap(errUsage, "run の ID の形が誤っています")
	}
	var approvals []ghApproval
	if err := api.One("/actions/runs/"+runID+"/approvals", &approvals); err != nil {
		return "", xerrors.Wrapf(errGitHub, "run %s の承認を読めません: %v", runID, err)
	}

	var approvers []string
	for _, a := range approvals {
		if !slices.Contains(a.Environments, ghEnvironment{Name: environment}) {
			continue
		}
		if a.State != "approved" {
			return "", xerrors.Wrapf(errNotApproved, "run %s の %s に承認でない記録（%s）があります", runID, environment, a.State)
		}
		if a.User.Login == "" {
			return "", xerrors.Wrapf(errNotApproved, "run %s の %s の承認者がありません", runID, environment)
		}
		approvers = append(approvers, a.User.Login)
	}
	if len(approvers) == 0 {
		return "", xerrors.Wrapf(errNotApproved, "run %s に %s の承認がありません", runID, environment)
	}
	slices.Sort(approvers)

	return strings.Join(slices.Compact(approvers), ","), nil
}

// ghRun は、GitHub の「Get a workflow run」の、承認の結び付けに要る部分です。
type ghRun struct {
	DisplayTitle string `json:"display_title"`
	Status       string `json:"status"`
	Conclusion   string `json:"conclusion"`
	Event        string `json:"event"`
	RunAttempt   int    `json:"run_attempt"`
	Path         string `json:"path"`
	Repository   struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
}

// opsWorkflowPath は、env の ops-migrate の workflow の path です。apply と再確認の run は、この workflow の run に限る。
func opsWorkflowPath(env string) string {
	return ".github/workflows/ops-migrate-" + env + ".yaml"
}

// fromOpsWorkflow は、run が env の ops-migrate の workflow の、workflow_dispatch で起動した最初の attempt かを返します。
// 別の workflow や再実行の attempt の、同じ題の run を承認として受けない。
func fromOpsWorkflow(run ghRun, env string) bool {
	return run.Event == "workflow_dispatch" && run.RunAttempt == 1 && run.Path == opsWorkflowPath(env)
}

// readRun は、run を読み、それが repository の run であることを確かめます。
func readRun(api ghactions.API, runID, repository string) (ghRun, error) {
	if !runIDPattern.MatchString(runID) {
		return ghRun{}, xerrors.Wrap(errUsage, "run の ID の形が誤っています")
	}
	var run ghRun
	if err := api.One("/actions/runs/"+runID, &run); err != nil {
		return ghRun{}, xerrors.Wrapf(errGitHub, "run %s を読めません: %v", runID, err)
	}
	if run.Repository.FullName != repository {
		return ghRun{}, xerrors.Wrapf(errNotApproved, "run %s は起動の repository の run ではありません", runID)
	}

	return run, nil
}

// titleMatches は、run の題（workflow の run-name）が、決まった形 `<kind> <env> <execution-id> <digest> <version-id>
// <line-digest>...` にちょうど当たるかを返します。行の digest は、lines と同じ集合（重複なし）でなければならない。
// apply の run は kind が ops-apply で行の digest を持たず、approve の行の再確認の run は kind が ops-approve で、
// approve の行の digest をすべて持つ。
func titleMatches(title, kind, env, executionID, digest, version string, lines []string) bool {
	words := strings.Fields(title)
	if strings.Join(words, " ") != title || len(words) != 5+len(lines) {
		return false
	}
	if !slices.Equal(words[:5], []string{kind, env, executionID, digest, version}) {
		return false
	}
	got := slices.Sorted(slices.Values(words[5:]))
	want := slices.Sorted(slices.Values(lines))

	return slices.Equal(slices.Compact(slices.Clone(got)), got) && slices.Equal(got, want)
}

// buildApproval は、承認の記録を組みます（ADR-0606 決定12・15）。applyRun と approveRun は、どちらも env の ops-migrate の
// workflow の最初の attempt の workflow_dispatch の run（fromOpsWorkflow）に限る。applyRun は apply を起動している実行中（in_progress）の run で、題が
// `ops-apply <env> <実行 ID> <digest> <版 ID>` にちょうど当たり、`<env>-ops-apply` の承認を受けていることを要する。
// manifest が approve の行を持てば、approveRun は applyRun と別の、同じ repository の success で終わった run で、題が
// `ops-approve <env> <実行 ID> <digest> <版 ID> <approve の行の digest>...`（行の digest の集合がちょうど一致）に当たり、
// `<env>-ops-approve` の承認を受けていることを要する。
func buildApproval(api ghactions.API, m manifest, digest, version, env, repository, applyRun, approveRun string) (approvalRecord, error) {
	run, err := readRun(api, applyRun, repository)
	if err != nil {
		return approvalRecord{}, err
	}
	if run.Status != "in_progress" || !fromOpsWorkflow(run, env) || !titleMatches(run.DisplayTitle, "ops-apply", env, m.ExecutionID, digest, version, nil) {
		return approvalRecord{}, xerrors.Wrapf(errNotApproved, "run %s が、env の ops-migrate の workflow の最初の attempt の、実行中の、この manifest の apply の題の run ではありません", applyRun)
	}
	environment := env + "-ops-apply"
	approver, err := runApprover(api, applyRun, environment)
	if err != nil {
		return approvalRecord{}, err
	}
	rec := approvalRecord{ManifestDigest: digest, VersionID: version, Environment: environment, RunID: applyRun, Approver: approver, Reconfirmations: []reconfirmation{}}

	var approveLines []manifestLine
	var digests []string
	for _, l := range m.Lines {
		if l.Action != actionApprove {
			continue
		}
		ld, err := lineDigest(l)
		if err != nil {
			return approvalRecord{}, err
		}
		approveLines, digests = append(approveLines, l), append(digests, ld)
	}
	if len(approveLines) == 0 {
		return rec, nil
	}
	reApprover, err := reconfirmRun(api, m, digest, version, env, repository, applyRun, approveRun, digests)
	if err != nil {
		return approvalRecord{}, err
	}
	for i, l := range approveLines {
		rec.Reconfirmations = append(rec.Reconfirmations, reconfirmation{Line: l.N, LineDigest: digests[i], RunID: approveRun, Approver: reApprover})
	}

	return rec, nil
}

// reconfirmRun は、approve の行の再確認の run が、applyRun と別の、同じ repository の success で終わった run で、題が
// この manifest の approve の行の digest の集合 digests の形にちょうど当たり、`<env>-ops-approve` の承認を受けたことを
// 確かめて、承認者を返します。
func reconfirmRun(api ghactions.API, m manifest, digest, version, env, repository, applyRun, approveRun string, digests []string) (string, error) {
	switch approveRun {
	case "":
		return "", xerrors.Wrap(errNotApproved, "approve の行があり、-approve-run-id がありません")
	case applyRun:
		return "", xerrors.Wrap(errNotApproved, "再確認の run が apply の run と同じです")
	}
	re, err := readRun(api, approveRun, repository)
	if err != nil {
		return "", err
	}
	if re.Status != "completed" || re.Conclusion != "success" || !fromOpsWorkflow(re, env) ||
		!titleMatches(re.DisplayTitle, "ops-approve", env, m.ExecutionID, digest, version, digests) {
		return "", xerrors.Wrapf(errNotApproved, "run %s は、env の ops-migrate の workflow の最初の attempt の、この manifest の approve の行の再確認の題を持つ、success で終わった run ではありません", approveRun)
	}

	return runApprover(api, approveRun, env+"-ops-approve")
}

// checkApproval は、承認の記録が buildApproval の組める形であることを確かめます：同じ digest と版 ID の組に対する
// `<env>-ops-apply` の承認であり、再確認は apply と別の1つの run の、同じ承認者の、行の順の記録で、approve の行の
// すべての再確認を含み、ほかの行の再確認を含まないことを確かめます。違えば errNotApproved です。
func checkApproval(rec approvalRecord, m manifest, digest, version, env string) error {
	switch {
	case rec.ManifestDigest != digest || rec.VersionID != version:
		return xerrors.Wrap(errNotApproved, "承認の記録が別の digest か版 ID の組のものです")
	case rec.Environment != env+"-ops-apply":
		return xerrors.Wrap(errNotApproved, "承認の記録の environment が <env>-ops-apply ではありません")
	case !runIDPattern.MatchString(rec.RunID) || rec.Approver == "":
		return xerrors.Wrap(errNotApproved, "承認の記録に run か承認者がありません")
	}

	want := map[int]string{}
	for _, l := range m.Lines {
		if l.Action != actionApprove {
			continue
		}
		ld, err := lineDigest(l)
		if err != nil {
			return err
		}
		want[l.N] = ld
	}
	got := map[int]bool{}
	for i, r := range rec.Reconfirmations {
		first := rec.Reconfirmations[0]
		switch {
		case want[r.Line] == "" || want[r.Line] != r.LineDigest || got[r.Line] || !runIDPattern.MatchString(r.RunID) || r.Approver == "":
			return xerrors.Wrapf(errNotApproved, "行 %d の再確認が approve の行と合いません", r.Line)
		case r.RunID == rec.RunID || r.RunID != first.RunID || r.Approver != first.Approver:
			return xerrors.Wrapf(errNotApproved, "行 %d の再確認が、apply と別の1つの再確認の run のものではありません", r.Line)
		case i > 0 && r.Line <= rec.Reconfirmations[i-1].Line:
			return xerrors.Wrapf(errNotApproved, "行 %d の再確認が行の順に並びません", r.Line)
		}
		got[r.Line] = true
	}
	if len(got) != len(want) {
		return xerrors.Wrapf(errNotApproved, "approve の行 %d 件のうち再確認は %d 件です", len(want), len(got))
	}

	return nil
}
