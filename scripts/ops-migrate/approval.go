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
		return "", xerrors.Wrapf(errUsage, "run の ID %q の形が誤っています", runID)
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

// runTitle は、run の表示の題（workflow の run-name）を返します。
func runTitle(api ghactions.API, runID string) (string, error) {
	if !runIDPattern.MatchString(runID) {
		return "", xerrors.Wrapf(errUsage, "run の ID %q の形が誤っています", runID)
	}
	var run struct {
		DisplayTitle string `json:"display_title"`
	}
	if err := api.One("/actions/runs/"+runID, &run); err != nil {
		return "", xerrors.Wrapf(errGitHub, "run %s を読めません: %v", runID, err)
	}

	return run.DisplayTitle, nil
}

// buildApproval は、承認の記録を組みます。applyRun は apply を起動した run で、`<env>-ops-apply` の承認を要する。
// manifest が approve の行を持てば、approveRun は `<env>-ops-approve` の承認を要し、その run の題がその行の digest を
// 含むことで、再確認が名指した行と結び付ける（ADR-0606 決定12・15）。
func buildApproval(api ghactions.API, m manifest, digest, version, env, applyRun, approveRun string) (approvalRecord, error) {
	environment := env + "-ops-apply"
	approver, err := runApprover(api, applyRun, environment)
	if err != nil {
		return approvalRecord{}, err
	}
	rec := approvalRecord{ManifestDigest: digest, VersionID: version, Environment: environment, RunID: applyRun, Approver: approver, Reconfirmations: []reconfirmation{}}

	var title, reApprover string
	for _, l := range m.Lines {
		if l.Action != actionApprove {
			continue
		}
		if title == "" {
			if approveRun == "" {
				return approvalRecord{}, xerrors.Wrapf(errNotApproved, "行 %d は approve で、-approve-run-id がありません", l.N)
			}
			if reApprover, err = runApprover(api, approveRun, env+"-ops-approve"); err != nil {
				return approvalRecord{}, err
			}
			if title, err = runTitle(api, approveRun); err != nil {
				return approvalRecord{}, err
			}
		}
		ld, err := lineDigest(l)
		if err != nil {
			return approvalRecord{}, err
		}
		if !strings.Contains(title, ld) {
			return approvalRecord{}, xerrors.Wrapf(errNotApproved, "run %s の題が行 %d の digest を含みません", approveRun, l.N)
		}
		rec.Reconfirmations = append(rec.Reconfirmations, reconfirmation{Line: l.N, LineDigest: ld, RunID: approveRun, Approver: reApprover})
	}

	return rec, nil
}

// checkApproval は、承認の記録が、同じ digest と版 ID の組に対する `<env>-ops-apply` の承認であり、approve の行の
// すべての再確認を含み、ほかの行の再確認を含まないことを確かめます。違えば errNotApproved です。
func checkApproval(rec approvalRecord, m manifest, digest, version, env string) error {
	switch {
	case rec.ManifestDigest != digest || rec.VersionID != version:
		return xerrors.Wrap(errNotApproved, "承認の記録が別の digest か版 ID の組のものです")
	case rec.Environment != env+"-ops-apply":
		return xerrors.Wrapf(errNotApproved, "承認の記録の environment %q は %s-ops-apply ではありません", rec.Environment, env)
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
	for _, r := range rec.Reconfirmations {
		if want[r.Line] == "" || want[r.Line] != r.LineDigest || got[r.Line] || !runIDPattern.MatchString(r.RunID) || r.Approver == "" {
			return xerrors.Wrapf(errNotApproved, "行 %d の再確認が approve の行と合いません", r.Line)
		}
		got[r.Line] = true
	}
	if len(got) != len(want) {
		return xerrors.Wrapf(errNotApproved, "approve の行 %d 件のうち再確認は %d 件です", len(want), len(got))
	}

	return nil
}
