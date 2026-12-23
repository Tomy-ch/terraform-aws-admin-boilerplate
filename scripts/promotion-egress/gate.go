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
	// openPulls は、読み切った同じ宛先の open な Pull Request の数（pullsRead のときだけ意味を持つ）。
	openPulls int
	pullsRead bool
}

// gate は、branch（env の宛先のデプロイブランチ）への Pull Request pr の head の昇格を判定します。受け付けるときは、同じ
// 宛先の open な Pull Request が pr だけであることを確かめ（soleOpen）、その後に証拠と先頭を読み直す（confirm）。
func gate(a ghactions.API, git gitFunc, dir, tmp, branch, env string, pr int, head string) (outcome, error) {
	var o outcome
	tip, err := ghactions.Tip(a, branch)
	if err != nil {
		return o, err
	}
	o.tip = tip
	if err := checkMerge(git, dir, tip, head); err != nil {
		return o, err
	}
	base, cand, err := extractAndRead(git, dir, tmp, env, tip, head)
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
	n, err := soleOpen(a, branch, pr, head)
	if n >= 0 {
		o.openPulls, o.pullsRead = n, true
	}
	if err != nil {
		return o, err
	}
	return o, confirm(a, branch, ev, base)
}

// extractAndRead は、tip（基準）と head（候補）の木を git archive で取り出し、readTree で読みます。gate と read が同じ
// 取り出しと読み取りを通るよう、この1か所に置く。
func extractAndRead(git gitFunc, dir, tmp, env, tip, head string) (treeFacts, treeFacts, error) {
	work, cleanup, err := workdir.Temp(tmp, "promotion-egress-")
	if err != nil {
		return treeFacts{}, treeFacts{}, xerrors.Wrap(errTree, err.Error())
	}
	defer cleanup()
	baseDir, candDir := filepath.Join(work, "base"), filepath.Join(work, "head")
	if err := extract(git, dir, tip, baseDir); err != nil {
		return treeFacts{}, treeFacts{}, err
	}
	if err := extract(git, dir, head, candDir); err != nil {
		return treeFacts{}, treeFacts{}, err
	}
	base, err := readTree(baseDir, env, true)
	if err != nil {
		return treeFacts{}, treeFacts{}, err
	}
	cand, err := readTree(candDir, env, false)
	if err != nil {
		return treeFacts{}, treeFacts{}, err
	}
	return base, cand, nil
}

// readSide は、read が読めた木1つの記録。
type readSide struct {
	side, sha string
	jobs      int
}

// readTrees は、extractAndRead を走らせ、読めた木の記録を返します。どちらかを読めなければ、記録は空で誤りを返す。
func readTrees(git gitFunc, dir, tmp, env, tip, head string) ([]readSide, error) {
	base, cand, err := extractAndRead(git, dir, tmp, env, tip, head)
	if err != nil {
		return nil, err
	}
	return []readSide{{side: "base", sha: tip, jobs: len(base.allowed)}, {side: "head", sha: head, jobs: len(cand.allowed)}}, nil
}
