package main

import (
	"net/url"
	"slices"

	"terraform-aws-boilerplate/scripts/lib/ghactions"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

var errNotSole = xerrors.New("同じ宛先の open な Pull Request が、今の head の対象の1件だけではありません")

// soleOpen は、branch を宛先にする open な Pull Request（draft を含む）を1頁で読み、それが pr の1件だけで、pr の今の head が
// head であることを確かめます（ADR-0603 決定46）。読んだ open な Pull Request の数を返す。次頁が在るか、記録が問いと合わなければ
// 数は -1 で ghactions.ErrAPI。
func soleOpen(a ghactions.API, branch string, pr int, head string) (int, error) {
	var ps []struct {
		Number int    `json:"number"`
		State  string `json:"state"`
		Head   struct {
			SHA string `json:"sha"`
		} `json:"head"`
		Base struct {
			Ref string `json:"ref"`
		} `json:"base"`
	}
	if err := a.One("/pulls?"+url.Values{"state": {"open"}, "base": {branch}, "per_page": {"100"}}.Encode(), &ps); err != nil {
		return -1, err
	}
	var others []int
	selfHead := ""
	for _, p := range ps {
		if p.Number < 1 || p.State != "open" || p.Base.Ref != branch || !ghactions.FullSHA.MatchString(p.Head.SHA) || slices.Contains(others, p.Number) || (p.Number == pr && selfHead != "") {
			return -1, xerrors.Wrapf(ghactions.ErrAPI, "open な Pull Request の記録が問いと合いません（#%d、state %q、base %q、head %q）", p.Number, p.State, p.Base.Ref, p.Head.SHA)
		}
		if p.Number == pr {
			selfHead = p.Head.SHA
			continue
		}
		others = append(others, p.Number)
	}
	switch {
	case selfHead == "":
		return len(ps), xerrors.Wrapf(errNotSole, "#%d は %s を宛先にする open な Pull Request の一覧にありません", pr, branch)
	case selfHead != head:
		return len(ps), xerrors.Wrapf(errNotSole, "#%d の今の head は %s で、判定する head %s と違います", pr, selfHead, head)
	case len(others) > 0:
		return len(ps), xerrors.Wrapf(errNotSole, "%s を宛先にする open な Pull Request が #%d のほかに在ります（%v）。ほかを閉じた後に開き直して受付を取り直してください", branch, pr, others)
	}
	return len(ps), nil
}
