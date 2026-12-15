package main

import (
	"fmt"
	"os"
	"path/filepath"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
	"terraform-aws-boilerplate/scripts/lib/ghactions"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// 先行の状態（ADR-0603 決定43）。行 `promotion-order: <branch> <state>` の <state> に、この字面のまま出す。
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
		if _, err := os.Stat(filepath.Join(dir, ".github", "workflows", wf)); err != nil {
			return nil, xerrors.Wrapf(errUsage, "先行 %s の apply の workflow %s がありません", name, wf)
		}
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
		return r.with(stateFailed, fmt.Sprintf("apply の run %d・attempt %d の両 root の job が成功していません", at.RunID, at.Attempt))
	}
	return r.with(stateOK, "")
}

func (r result) with(state, reason string) result {
	r.state, r.reason = state, reason
	return r
}

// decide は、先行をすべて判定し、成立した先行を返します。成立した先行は、返す直前にもう一度判定し、先頭か apply の最新の
// attempt が変わっていれば成立に数えない。成立が無ければ、読めない先行が1つでもあれば読めない誤り、なければ errOrder。
func decide(a ghactions.API, ps []predecessor, head string) (result, []result, error) {
	hc, err := ghactions.CommitOf(a, head)
	if err != nil {
		return result{}, nil, err
	}
	rs := make([]result, 0, len(ps))
	for _, p := range ps {
		rs = append(rs, judge(a, p, head, hc.Tree))
	}
	for i, r := range rs {
		if r.state != stateOK {
			continue
		}
		again := judge(a, r.predecessor, head, hc.Tree)
		if again.state == stateOK && (again.tip != r.tip || again.run != r.run || again.attempt != r.attempt) {
			again = again.with(stateRunning, fmt.Sprintf("判定の間に先頭か apply の attempt が変わりました（%s・run %d・attempt %d）", again.tip, again.run, again.attempt))
		}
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
