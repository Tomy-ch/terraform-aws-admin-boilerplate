package main

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
	"terraform-aws-boilerplate/scripts/lib/ghactions"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// 先行の状態。行 `promotion-order: <branch> <state>` の <state> に、この字面のまま出す。
const (
	stateOK      = "ok"      // 先頭が head を運び、その apply の最新の attempt で両 root が成功
	stateAbsent  = "absent"  // 先頭が head を運んでいない（まだ merge していない、別の head へ進んだ）
	stateRunning = "running" // 先頭は head を運ぶが、apply の run が無いか、最新の attempt が完了していない
	stateFailed  = "failed"  // 先頭は head を運ぶが、apply の最新の attempt が成功していない
	stateUnknown = "unknown" // 応答を読み切れないか、apply の run が2つ以上あって証拠を決められない
)

var (
	errOrder = xerrors.New("prd への昇格を受け付けません")
	errUsage = xerrors.New("入力が誤っています")
)

// predecessor は、先行のデプロイブランチ1つと、その apply の workflow と job。
type predecessor struct {
	branch   string
	env      string
	workflow string
	jobs     []string
}

// result は、先行1つの判定。
type result struct {
	predecessor
	state   string
	tip     string
	run     int64
	attempt int
	reason  string
}

// predecessors は、宣言で base（宛先のデプロイブランチ）が名指す先行を、宣言の順に返します。宛先が after を持たない、
// 先行の apply の workflow が dir の木に無い、は入力の誤り（受付の配線か宣言が違う）。
func predecessors(b branchdecl.Branches, base, dir string) ([]predecessor, error) {
	ps, err := predecessorsOf(b, base)
	if err != nil {
		return nil, err
	}
	for _, p := range ps {
		if _, err := os.Stat(filepath.Join(dir, ".github", "workflows", p.workflow)); err != nil {
			return nil, xerrors.Wrapf(errUsage, "先行 %s の apply の workflow %s がありません", p.branch, p.workflow)
		}
	}
	return ps, nil
}

// predecessorsOf は、宣言で base が名指す先行と、受付がその apply を探す workflow と job の名前を、宣言の順に返します。木は読まない。
func predecessorsOf(b branchdecl.Branches, base string) ([]predecessor, error) {
	d, ok := b.DeployForBranch(base)
	if !ok || len(d.After) == 0 {
		return nil, xerrors.Wrapf(errUsage, "%s は先行（after）を持つデプロイブランチではありません", base)
	}
	var out []predecessor
	for _, name := range d.After {
		p, ok := b.DeployForBranch(name)
		if !ok || p.Env == "" {
			return nil, xerrors.Wrapf(errUsage, "先行 %s は env を持つデプロイブランチではありません", name)
		}
		wf := "terraform-apply-" + p.Env + ".yaml"
		out = append(out, predecessor{branch: name, env: p.Env, workflow: wf, jobs: []string{"apply-" + p.Env + "-identity", "apply-" + p.Env + "-workload"}})
	}
	return out, nil
}

// judge は、先行1つについて、先頭が head を運び、その先頭への push の apply の最新の attempt で両 root が成功しているかを
// 判定します。headTree は head の commit の木。
func judge(a ghactions.API, p predecessor, head, headTree string) result {
	r := result{predecessor: p}
	tip, err := ghactions.Tip(a, p.branch)
	if err != nil {
		return r.with(stateUnknown, err.Error())
	}
	r.tip = tip
	c, err := ghactions.CommitOf(a, tip)
	if err != nil {
		return r.with(stateUnknown, err.Error())
	}
	if len(c.Parents) != 2 || c.Parents[1] != head || c.Tree != headTree {
		return r.with(stateAbsent, fmt.Sprintf("先頭 %s は %s を第2親に持つ、同じ木の merge commit ではありません", tip, head))
	}
	at, err := ghactions.LatestApply(a, p.workflow, p.branch, tip, p.jobs)
	switch {
	case xerrors.Is(err, ghactions.ErrNoApply):
		return r.with(stateRunning, fmt.Sprintf("先頭 %s の apply の run がまだありません", tip))
	case err != nil:
		return r.with(stateUnknown, err.Error())
	}
	r.run, r.attempt = at.RunID, at.Attempt
	switch {
	case !at.Completed:
		return r.with(stateRunning, fmt.Sprintf("apply の run %d・attempt %d が終わっていません", at.RunID, at.Attempt))
	case !at.Successful:
		return failedOrRerun(a, r, at)
	}
	return r.with(stateOK, "")
}

// failedOrRerun は、完了して失敗した attempt を読んだ後に run の一覧を読み直し、その attempt が今も唯一の run の最新で
// あれば failed、再実行が始まっていれば running を返します。job を読む間に始まった再実行を、失敗の確定（stop）にしない。
func failedOrRerun(a ghactions.API, r result, at ghactions.Apply) result {
	r.run, r.attempt = at.RunID, at.Attempt
	rs, err := ghactions.Runs(a, r.workflow, url.Values{"event": {"push"}, "branch": {r.branch}, "head_sha": {r.tip}})
	switch {
	case err != nil:
		return r.with(stateUnknown, err.Error())
	case len(rs) == 0:
		return r.with(stateRunning, "失敗を読んだ後に apply の run が見つかりません")
	case len(rs) > 1:
		return r.with(stateUnknown, fmt.Sprintf("失敗を読んだ後の apply の run が %d 件です", len(rs)))
	case rs[0].HeadSHA != r.tip || rs[0].HeadBranch != r.branch || rs[0].Event != "push" || rs[0].ID != at.RunID:
		return r.with(stateUnknown, fmt.Sprintf("失敗を読んだ後の apply の run %d の記録が問いと合いません", rs[0].ID))
	case rs[0].RunAttempt != at.Attempt || rs[0].Status != "completed":
		return r.with(stateRunning, fmt.Sprintf("apply の run %d の再実行（attempt %d）が始まっています", rs[0].ID, rs[0].RunAttempt))
	}
	return r.with(stateFailed, fmt.Sprintf("apply の run %d・attempt %d の両 root の job が成功していません", at.RunID, at.Attempt))
}

func (r result) with(state, reason string) result {
	r.state, r.reason = state, reason
	return r
}

// confirm は、成立した先行 r を、返す直前に読み直します。apply の最新の attempt（job まで）、続けて run の一覧（job を
// 読む間に始まった再実行）、最後に先頭の順に読み、どれかが r と違えば成立に数えない。受け付けが示すのは、この最後の
// 読み取りまでの観測である。別々の要求を原子的に読めないので、最後の run の一覧より後に始まった再実行と、最後に読む
// 先頭より後の移動は見ない。
//
// 状態は judge と同じ規則で決める。run が無い・最新の attempt が未完了・別の attempt へ変わった（再判定すれば決まる）は
// running、完了した最新の attempt の失敗は failed、run が2つ以上・問いと合わない記録・読めない応答は unknown。
func confirm(a ghactions.API, r result) result {
	at, err := ghactions.LatestApply(a, r.workflow, r.branch, r.tip, r.jobs)
	switch {
	case xerrors.Is(err, ghactions.ErrNoApply):
		return r.with(stateRunning, "読み直しで apply の run が見つかりません")
	case err != nil:
		return r.with(stateUnknown, err.Error())
	case !at.Completed:
		return r.with(stateRunning, fmt.Sprintf("読み直しで apply の run %d・attempt %d が終わっていません", at.RunID, at.Attempt))
	case !at.Successful:
		return failedOrRerun(a, r, at)
	case at.RunID != r.run || at.Attempt != r.attempt:
		return r.with(stateRunning, fmt.Sprintf("読み直しで apply が run %d・attempt %d に変わりました", at.RunID, at.Attempt))
	}
	rs, err := ghactions.Runs(a, r.workflow, url.Values{"event": {"push"}, "branch": {r.branch}, "head_sha": {r.tip}})
	switch {
	case err != nil:
		return r.with(stateUnknown, err.Error())
	case len(rs) == 0:
		return r.with(stateRunning, "読み直しで apply の run が見つかりません")
	case len(rs) > 1:
		return r.with(stateUnknown, fmt.Sprintf("読み直しで apply の run が %d 件あります", len(rs)))
	case rs[0].HeadSHA != r.tip || rs[0].HeadBranch != r.branch || rs[0].Event != "push":
		return r.with(stateUnknown, fmt.Sprintf("読み直しの apply の run %d の記録が問いと合いません", rs[0].ID))
	case rs[0].ID != r.run || rs[0].RunAttempt != r.attempt || rs[0].Status != "completed":
		return r.with(stateRunning, "読み直しで apply の run か最新の attempt が変わりました")
	}
	tip, err := ghactions.Tip(a, r.branch)
	if err != nil {
		return r.with(stateUnknown, err.Error())
	}
	if tip != r.tip {
		return r.with(stateAbsent, fmt.Sprintf("読み直しで先頭が %s から %s へ進みました", r.tip, tip))
	}
	return r
}

// decide は、先行をすべて判定し、成立した先行を返します。成立した先行は返す直前に confirm で読み直す。成立が無ければ、
// 読めない先行が1つでもあれば読めない誤り、なければ errOrder。head の commit を読めなければ、どの先行も unknown にする。
func decide(a ghactions.API, ps []predecessor, head string) (result, []result, error) {
	hc, err := ghactions.CommitOf(a, head)
	if err != nil {
		rs := make([]result, 0, len(ps))
		for _, p := range ps {
			rs = append(rs, result{predecessor: p}.with(stateUnknown, "head の commit を読めません"))
		}
		return result{}, rs, err
	}
	rs := make([]result, 0, len(ps))
	for _, p := range ps {
		rs = append(rs, judge(a, p, head, hc.Tree))
	}
	for i, r := range rs {
		if r.state != stateOK {
			continue
		}
		again := confirm(a, r)
		rs[i] = again
		if again.state == stateOK {
			return again, rs, nil
		}
	}
	for _, r := range rs {
		if r.state == stateUnknown {
			return result{}, rs, xerrors.Wrapf(ghactions.ErrAPI, "成立した先行が無く、%s を読み切れません: %s", r.branch, r.reason)
		}
	}
	return result{}, rs, xerrors.Wrapf(errOrder, "先行のどれも、%s を先頭に運んで apply を成功させていません", head)
}
