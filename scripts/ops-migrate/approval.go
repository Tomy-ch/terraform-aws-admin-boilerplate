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
	Repository   struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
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

// hasTokens は、空白で区切った title の語が、tokens をすべて含むかを返します。
func hasTokens(title string, tokens ...string) bool {
	words := strings.Fields(title)
	for _, t := range tokens {
		if t == "" || !slices.Contains(words, t) {
			return false
		}
	}

	return true
}

// buildApproval は、承認の記録を組みます（ADR-0606 決定12・15）。applyRun は apply を起動している run で、題（workflow
// の run-name）の語に manifest の digest と版 ID を持ち、`<env>-ops-apply` の承認を受けていることを要する。manifest が
// approve の行を持てば、approveRun は applyRun と別の、同じ repository の終わった（success の）run で、題の語に manifest
// の digest と各 approve の行の digest を持ち、`<env>-ops-approve` の承認を受けていることを要する。
func buildApproval(api ghactions.API, m manifest, digest, version, env, repository, applyRun, approveRun string) (approvalRecord, error) {
	run, err := readRun(api, applyRun, repository)
	if err != nil {
		return approvalRecord{}, err
	}
	if !hasTokens(run.DisplayTitle, digest, version) {
		return approvalRecord{}, xerrors.Wrapf(errNotApproved, "run %s の題が manifest の digest と版 ID を持ちません", applyRun)
	}
	environment := env + "-ops-apply"
	approver, err := runApprover(api, applyRun, environment)
	if err != nil {
		return approvalRecord{}, err
	}
	rec := approvalRecord{ManifestDigest: digest, VersionID: version, Environment: environment, RunID: applyRun, Approver: approver, Reconfirmations: []reconfirmation{}}

	var re *ghRun
	var reApprover string
	for _, l := range m.Lines {
		if l.Action != actionApprove {
			continue
		}
		if re == nil {
			switch approveRun {
			case "":
				return approvalRecord{}, xerrors.Wrapf(errNotApproved, "行 %d は approve で、-approve-run-id がありません", l.N)
			case applyRun:
				return approvalRecord{}, xerrors.Wrap(errNotApproved, "再確認の run が apply の run と同じです")
			}
			got, err := readRun(api, approveRun, repository)
			if err != nil {
				return approvalRecord{}, err
			}
			if got.Status != "completed" || got.Conclusion != "success" || !hasTokens(got.DisplayTitle, digest) {
				return approvalRecord{}, xerrors.Wrapf(errNotApproved, "run %s は、manifest の digest を題に持つ、終わった再確認の run ではありません", approveRun)
			}
			if reApprover, err = runApprover(api, approveRun, env+"-ops-approve"); err != nil {
				return approvalRecord{}, err
			}
			re = &got
		}
		ld, err := lineDigest(l)
		if err != nil {
			return approvalRecord{}, err
		}
		if !hasTokens(re.DisplayTitle, ld) {
			return approvalRecord{}, xerrors.Wrapf(errNotApproved, "run %s の題が行 %d の digest を持ちません", approveRun, l.N)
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
