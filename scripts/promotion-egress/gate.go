package main

import (
	"path/filepath"

	"terraform-aws-boilerplate/scripts/lib/ghactions"
	"terraform-aws-boilerplate/scripts/lib/workdir"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// outcome は、受付の記録の材料。判定まで進まなかった欄は零値のまま。
type outcome struct {
	tip       string
	ev        evidence
	wired     bool
	treesRead bool
	roots     []rootVerdict
}

// gate は、branch（env の宛先のデプロイブランチ）への head の昇格を判定します。受け付けるときは、返す直前に証拠と先頭を
// 読み直す（confirm）。
func gate(a ghactions.API, git gitFunc, dir, tmp, branch, env, head string) (outcome, error) {
	var o outcome
	tip, err := ghactions.Tip(a, branch)
	if err != nil {
		return o, err
	}
	o.tip = tip
	if err := checkMerge(git, dir, tip, head); err != nil {
		return o, err
	}
	work, cleanup, err := workdir.Temp(tmp, "promotion-egress-")
	if err != nil {
		return o, xerrors.Wrap(errTree, err.Error())
	}
	defer cleanup()
	baseDir, candDir := filepath.Join(work, "base"), filepath.Join(work, "head")
	if err := extract(git, dir, tip, baseDir); err != nil {
		return o, err
	}
	if err := extract(git, dir, head, candDir); err != nil {
		return o, err
	}
	base, err := readTree(baseDir, env, true)
	if err != nil {
		return o, err
	}
	cand, err := readTree(candDir, env, false)
	if err != nil {
		return o, err
	}
	o.wired, o.treesRead = base.wired, true
	ev, err := readEvidence(a, branch, tip, base)
	if err != nil {
		return o, err
	}
	o.ev = ev
	o.roots, err = judge(base, cand, ev)
	if err != nil {
		return o, err
	}
	return o, confirm(a, branch, ev, base)
}
