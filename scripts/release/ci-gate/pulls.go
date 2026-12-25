package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"scripts/lib/xerrors"
)

// pullsPerPage は、Pull Request の一覧の API の1頁の件数（上限）。
const pullsPerPage = 100

// ownPull は、gate を起動した Pull Request。headRepo は head のリポジトリの ID（消えていれば零）、headOwner はその所有者。
type ownPull struct {
	number    int
	headSHA   string
	headRef   string
	headRepo  int64
	headOwner string
	base      string
	created   time.Time
}

// readOwnPull は、イベントの payload のファイル path（GITHUB_EVENT_PATH）から、gate を起動した Pull Request を読む。
// head のブランチ名は fork の側が決める字面なので、シェルを通さずに payload から読む。payload の head が head と違うか、要る値が
// 無ければ使い方の誤り。head のリポジトリだけは、fork が消えると無くなるので、無くても誤りにしない。
func readOwnPull(path, head, baseRef string) (ownPull, error) {
	if path == "" {
		return ownPull{}, xerrors.Wrap(errUsage, "poll には GITHUB_EVENT_PATH が要ります")
	}
	raw, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return ownPull{}, xerrors.Wrapf(errUsage, "GITHUB_EVENT_PATH: %v", err)
	}
	var e struct {
		PullRequest struct {
			Number    int       `json:"number"`
			CreatedAt time.Time `json:"created_at"`
			Head      struct {
				SHA  string `json:"sha"`
				Ref  string `json:"ref"`
				Repo struct {
					ID    int64 `json:"id"`
					Owner struct {
						Login string `json:"login"`
					} `json:"owner"`
				} `json:"repo"`
			} `json:"head"`
		} `json:"pull_request"`
	}
	if err := json.Unmarshal(raw, &e); err != nil {
		return ownPull{}, xerrors.Wrapf(errUsage, "GITHUB_EVENT_PATH: %v", err)
	}
	h := e.PullRequest.Head
	if e.PullRequest.Number <= 0 || h.Ref == "" || h.SHA != head || e.PullRequest.CreatedAt.IsZero() {
		return ownPull{}, xerrors.Wrapf(errUsage, "GITHUB_EVENT_PATH の Pull Request（番号 %d、head %q、作成 %s）が head %s のものでないか、要る値がありません", e.PullRequest.Number, h.SHA, e.PullRequest.CreatedAt, head)
	}
	return ownPull{number: e.PullRequest.Number, headSHA: h.SHA, headRef: h.Ref, headRepo: h.Repo.ID, headOwner: h.Repo.Owner.Login, base: baseRef, created: e.PullRequest.CreatedAt}, nil
}

// listedPull は、Pull Request の一覧の1件のうち、gate が読む値。
type listedPull struct {
	Number int `json:"number"`
	// ClosedAt は、開いていれば零。
	ClosedAt time.Time `json:"closed_at"`
	Head     struct {
		SHA  string  `json:"sha"`
		Repo repoRef `json:"repo"`
	} `json:"head"`
	Base struct {
		Ref string `json:"ref"`
	} `json:"base"`
}

// pullsLister は、owner のブランチ branch を head とする Pull Request を、閉じたものも含めて新しい順に1頁返す。
type pullsLister func(ctx context.Context, owner, branch string) ([]listedPull, error)

// ghPulls は、Pull Request の一覧の API の先頭の頁を読む。番号・head の commit・base の欠けた行が在れば errRunsAPI。飛ばすと、
// 同じ commit を出した別の Pull Request を見落とす。
func ghPulls(ctx context.Context, client *http.Client, repoURL, token, owner, branch string) ([]listedPull, error) {
	v := url.Values{"state": {"all"}, "head": {owner + ":" + branch}, "per_page": {strconv.Itoa(pullsPerPage)}}
	body, _, err := ghGet(ctx, client, repoURL+"/pulls?"+v.Encode(), token)
	if err != nil {
		return nil, err
	}
	var out *[]listedPull
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, xerrors.Wrapf(errRunsAPI, "Pull Request の一覧: %v", err)
	}
	if out == nil {
		return nil, xerrors.Wrap(errRunsAPI, "Pull Request の一覧が null です")
	}
	for _, p := range *out {
		if p.Number <= 0 || p.Head.SHA == "" || p.Base.Ref == "" {
			return nil, xerrors.Wrapf(errRunsAPI, "Pull Request の一覧の %d 番に、番号か head.sha か base.ref がありません", p.Number)
		}
	}
	return *out, nil
}

// attributed は、list の返す run のうち own のものと決められるものを own の base に結び付け、決められないものを latestRuns が宛先の
// 曖昧として扱う形にして返す runsLister を返す。own より前に作られた run と、head のリポジトリかブランチが own と違うと分かる run は、
// 同じ commit を出した別の Pull Request のものなので落とす。
//
// run の pull_requests は、起動した Pull Request ではなく、その head のブランチから読んだ時に開いている Pull Request の並びで、
// 別の base への Pull Request が閉じると、その run も own だけに結び付いて見える。fork の Pull Request の run では、いつも空になる。
// なので、値が在っても pulls の一覧で確かめる。API の回数を抑えるため、読むのは、どの Pull Request にも結び付かない run が
// since 以後に在るときと、いまの run で合格になる（settled）ときだけにする。
//
// Pull Request の一覧は、run の一覧の後に読む。先に読むと、その間に作られた Pull Request の run を own のものと取り違える。
func attributed(list runsLister, pulls pullsLister, own ownPull, since time.Time, settled func([]wfRun) bool) runsLister {
	return func(ctx context.Context, q runsQuery) ([]wfRun, rateInfo, error) {
		runs, rate, err := list(ctx, q)
		if err != nil {
			return nil, rate, err
		}
		runs = slices.DeleteFunc(slices.Clone(runs), func(r wfRun) bool { return r.CreatedAt.Before(own.created) || own.foreign(r) })
		for i, r := range runs {
			if candidate, _ := baseMatch(r, own.base); candidate && !r.unattached() && !r.headKnown() {
				runs[i].PullRequests = nil
			}
		}
		if !slices.ContainsFunc(runs, func(r wfRun) bool { return r.unattached() && !r.CreatedAt.Before(since) }) && !settled(runs) {
			return runs, rate, nil
		}
		if own.headRepo == 0 {
			return attribute(runs, own, false), rate, nil
		}
		ps, err := pulls(ctx, own.headOwner, own.headRef)
		if err != nil {
			return nil, rate, err
		}
		return attribute(runs, own, ownsHead(ps, own, since)), rate, nil
	}
}

// unattached は、pull_requests が空の並びかを返す。欄が無い run は、空と言えないので含めない。
func (r wfRun) unattached() bool { return r.PullRequests != nil && len(*r.PullRequests) == 0 }

// headKnown は、run の head のリポジトリとブランチがどちらも分かっているかを返す。
func (r wfRun) headKnown() bool { return r.HeadRepository.ID != 0 && r.HeadBranch != "" }

// foreign は、run r の head のリポジトリかブランチが、own のものと違うと分かるかを返す。
func (own ownPull) foreign(r wfRun) bool {
	otherRepo := own.headRepo != 0 && r.HeadRepository.ID != 0 && r.HeadRepository.ID != own.headRepo
	return otherRepo || (r.HeadBranch != "" && r.HeadBranch != own.headRef)
}

// ownsHead は、head のブランチを own と共にする Pull Request の一覧 ps から、own の head の commit の run を own のものと決められるかを
// 返す。own がいまの head と base で一覧に在り、同じ commit を別の base へ出した Pull Request が、since より前に閉じたものを除いて
// 1件も無いときだけ決められる。since より前に閉じたものの run は、since より前に作られていて数えない。一覧が1頁に収まらなければ
// 決めない。
func ownsHead(ps []listedPull, own ownPull, since time.Time) bool {
	if len(ps) >= pullsPerPage {
		return false
	}
	found := false
	for _, p := range ps {
		switch {
		case p.Head.SHA != own.headSHA:
		case p.Number == own.number:
			found = p.Base.Ref == own.base && p.Head.Repo.ID == own.headRepo
		case p.Base.Ref != own.base && (p.ClosedAt.IsZero() || !p.ClosedAt.Before(since)):
			return false
		}
	}
	return found
}

// attribute は、runs のうち own の base への候補を、owns で head も分かっていれば own の base に結び付け、そうでなければ宛先を
// 分からないものにする。
func attribute(runs []wfRun, own ownPull, owns bool) []wfRun {
	out := make([]wfRun, 0, len(runs))
	for _, r := range runs {
		if candidate, _ := baseMatch(r, own.base); candidate {
			switch {
			case !owns || !r.headKnown():
				r.PullRequests = nil
			case r.unattached():
				var p runPull
				p.Base.Ref = own.base
				r.PullRequests = &[]runPull{p}
			}
		}
		out = append(out, r)
	}
	return out
}
