package main

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"terraform-aws-boilerplate/scripts/lib/ghactions"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// 線の検証（ADR-0603 決定37）の workflow。成功を決める job は、ruleset が required とする context と同じ名前の
// [contextLineGate] である。
const (
	lineVerifyWorkflow = "line-verify.yaml"
	lineVerifyPath     = workflowsDir + "/" + lineVerifyWorkflow
)

// lineVerifyBudget は、線の検証の run を読む GitHub の REST への要求全体の上限。出所の検査の job の timeout-minutes より短くする。
const lineVerifyBudget = 4 * time.Minute

var errLineVerify = xerrors.New("head の commit に、線への push で起動した線の検証の成功がありません（ADR-0603 決定31・37）")

// lineVerifier は、line への push で起動した線の検証の run が sha に在り、成功しているかを確かめる。テストが差し替える継ぎ目である。
type lineVerifier func(line, sha string) error

// githubLineVerifier は、c の REST の根と token で、repo の線の検証の run を読む [lineVerifier] を返します。repo か token が
// 無ければ、問い合わせずに errNoRepo か errNoToken を返す。
func githubLineVerifier(c githubClient, repo string) lineVerifier {
	return func(line, sha string) error {
		if repo == "" {
			return errNoRepo
		}
		a, err := newPromotionAPI(c, repo)
		if err != nil {
			return err
		}
		return verifyLine(a, line, sha)
	}
}

// verifyLine は、sha に、line への push で起動した線の検証の run が在り、そのどれかについて、読み直した記録の起動のイベントが
// push・ブランチが line・head が sha・workflow のファイルが [lineVerifyPath] で、attempt が一覧と同じ（最新）で、その attempt
// が完了して success であり、同じ attempt の job [contextLineGate] が success であることを確かめます。check の名前は見ない ——
// 名前は、head の木の workflow の同じ名前の job でも満たせる（ADR-0603 決定31・38）。
//
// run が無いか、どれも成功と数えられなければ errLineVerify。一覧か記録を読み切れなければ [ghactions.ErrAPI]。
func verifyLine(a ghactions.API, line, sha string) error {
	runs, err := ghactions.Runs(a, lineVerifyWorkflow, url.Values{"event": {"push"}, "branch": {line}, "head_sha": {sha}})
	if err != nil {
		return err
	}
	if len(runs) == 0 {
		return xerrors.Wrapf(errLineVerify, "%s への push の %s の run が %s にありません", line, lineVerifyPath, sha)
	}
	reasons := make([]string, 0, len(runs))
	for _, listed := range runs {
		reason, err := lineRunFailure(a, listed, line, sha)
		if err != nil {
			return err
		}
		if reason == "" {
			return nil
		}
		reasons = append(reasons, reason)
	}
	return xerrors.Wrapf(errLineVerify, "%s", strings.Join(reasons, "; "))
}

// lineRunFailure は、一覧の run を読み直し、成功と数えられなければその理由を、数えられれば空を返します。
func lineRunFailure(a ghactions.API, listed ghactions.Run, line, sha string) (string, error) {
	var r ghactions.Run
	if err := a.One(fmt.Sprintf("/actions/runs/%d", listed.ID), &r); err != nil {
		return "", err
	}
	switch {
	case r.ID != listed.ID:
		return "", xerrors.Wrapf(ghactions.ErrAPI, "run %d を問うて run %d が返りました", listed.ID, r.ID)
	case r.Event != "push" || r.HeadBranch != line || r.HeadSHA != sha || r.Path != lineVerifyPath:
		return fmt.Sprintf("run %d は %s への push の %s ではありません（event %q・branch %q・head %q・path %q）",
			r.ID, line, lineVerifyPath, r.Event, r.HeadBranch, r.HeadSHA, r.Path), nil
	case r.RunAttempt != listed.RunAttempt:
		return fmt.Sprintf("run %d の attempt が、一覧の %d から %d へ変わりました", r.ID, listed.RunAttempt, r.RunAttempt), nil
	case r.Status != "completed" || r.Conclusion != "success":
		return fmt.Sprintf("run %d の attempt %d は status %q・conclusion %q です", r.ID, r.RunAttempt, r.Status, r.Conclusion), nil
	}
	jobs, err := ghactions.AttemptJobs(a, r.ID, r.RunAttempt, []string{contextLineGate})
	if err != nil {
		return "", err
	}
	if got := jobs[contextLineGate]; got != ghactions.JobSuccess {
		return fmt.Sprintf("run %d の attempt %d の job %s は %s です", r.ID, r.RunAttempt, contextLineGate, got), nil
	}
	return "", nil
}
