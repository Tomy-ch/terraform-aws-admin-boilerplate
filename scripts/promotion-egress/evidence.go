package main

import (
	"maps"
	"slices"

	"terraform-aws-boilerplate/scripts/lib/cientry"
	"terraform-aws-boilerplate/scripts/lib/ghactions"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// pendingStatuses は、未完了と読む run の status。完了（completed）とこれ以外の status は知らないものとして失敗にする。
var pendingStatuses = []string{"requested", "queued", "waiting", "pending", "in_progress"}

var (
	errStatus = xerrors.New("apply の run の status が、完了でも既知の未完了でもありません")
	errMoved  = xerrors.New("読み直しで、先頭か apply の run・attempt・status・job の結果が変わりました")
)

// readEvidence は、branch の tip への push の apply の唯一の run の最新の attempt を読み、root ごとの証拠の状態を返します。
// apply の workflow と job の名前は基準の木の宣言から解いたもの。完了していれば、その attempt の job の一覧を1回読み、root
// ごとに success・not-success・absent に分ける。未完了なら job は読まず、両 root を running とする。
func readEvidence(a ghactions.API, branch, tip string, base treeFacts) (evidence, error) {
	id, wl := base.roots[cientry.RootIdentity].apply, base.roots[cientry.RootWorkload].apply
	r, err := ghactions.LatestApplyJobs(a, id.workflow, branch, tip, []string{id.name, wl.name})
	if err != nil {
		return evidence{}, err
	}
	ev := evidence{tip: tip, run: r.RunID, attempt: r.Attempt, status: r.Status, roots: map[cientry.Root]string{}}
	switch {
	case r.Status == "completed":
		for k, name := range map[cientry.Root]string{cientry.RootIdentity: id.name, cientry.RootWorkload: wl.name} {
			switch r.Jobs[name] {
			case ghactions.JobSuccess:
				ev.roots[k] = stateSuccess
			case ghactions.JobNotSuccess:
				ev.roots[k] = stateNotSuccess
			case ghactions.JobAbsent:
				ev.roots[k] = stateAbsent
			default:
				return evidence{}, xerrors.Wrapf(ghactions.ErrAPI, "%s の結果 %q を読めません", name, r.Jobs[name])
			}
		}
	case slices.Contains(pendingStatuses, r.Status):
		ev.roots[cientry.RootIdentity], ev.roots[cientry.RootWorkload] = stateRunning, stateRunning
	default:
		return evidence{}, xerrors.Wrapf(errStatus, "apply の run %d・attempt %d の status %q", r.RunID, r.Attempt, r.Status)
	}
	return ev, nil
}

// confirm は、受け付ける直前に、apply の証拠（run・attempt・status・job の結果）、続けて先頭の順に読み直し、ev と違えば
// errMoved を返します。受け付けが示すのは、この最後の読み取りまでの観測である。
func confirm(a ghactions.API, branch string, ev evidence, base treeFacts) error {
	again, err := readEvidence(a, branch, ev.tip, base)
	if err != nil {
		return xerrors.Wrap(err, "読み直し")
	}
	if again.run != ev.run || again.attempt != ev.attempt || again.status != ev.status || !maps.Equal(again.roots, ev.roots) {
		return xerrors.Wrapf(errMoved, "apply が run %d・attempt %d（%s）から run %d・attempt %d（%s）へ変わりました", ev.run, ev.attempt, ev.status, again.run, again.attempt, again.status)
	}
	tip, err := ghactions.Tip(a, branch)
	if err != nil {
		return xerrors.Wrap(err, "読み直し")
	}
	if tip != ev.tip {
		return xerrors.Wrapf(errMoved, "先頭が %s から %s へ進みました", ev.tip, tip)
	}
	return nil
}
