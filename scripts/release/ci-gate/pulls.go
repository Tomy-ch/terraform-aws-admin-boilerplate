package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"scripts/lib/checktriggers"
	"scripts/lib/xerrors"
)

// errPullMoved は、gate が起動した後に、Pull Request の head か base が変わったことを表す。
var errPullMoved = xerrors.New("Pull Request の head か base が、gate の起動の後に変わりました")

// ownPull は、gate を起動した Pull Request。headRepo は head のリポジトリの ID（消えていれば零）。
type ownPull struct {
	number   int
	headSHA  string
	headRef  string
	headRepo int64
	base     string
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
			Number int `json:"number"`
			Head   struct {
				SHA  string  `json:"sha"`
				Ref  string  `json:"ref"`
				Repo repoRef `json:"repo"`
			} `json:"head"`
		} `json:"pull_request"`
	}
	if err := json.Unmarshal(raw, &e); err != nil {
		return ownPull{}, xerrors.Wrapf(errUsage, "GITHUB_EVENT_PATH: %v", err)
	}
	h := e.PullRequest.Head
	if e.PullRequest.Number <= 0 || h.Ref == "" || h.SHA != head {
		return ownPull{}, xerrors.Wrapf(errUsage, "GITHUB_EVENT_PATH の Pull Request（番号 %d、head %q）が head %s のものでないか、要る値がありません", e.PullRequest.Number, h.SHA, head)
	}
	return ownPull{number: e.PullRequest.Number, headSHA: h.SHA, headRef: h.Ref, headRepo: h.Repo.ID, base: baseRef}, nil
}

// pullState は、Pull Request のいまの head の commit と base のブランチ。
type pullState struct {
	headSHA string
	base    string
}

// pullReader は、番号の Pull Request のいまの状態を返す。
type pullReader func(ctx context.Context, number int) (pullState, error)

// ghPull は、番号の Pull Request を読む。head の commit か base が欠けていれば errRunsAPI。
func ghPull(ctx context.Context, client *http.Client, repoURL, token string, number int) (pullState, error) {
	body, _, err := ghGet(ctx, client, repoURL+"/pulls/"+strconv.Itoa(number), token)
	if err != nil {
		return pullState{}, err
	}
	var p struct {
		Head struct {
			SHA string `json:"sha"`
		} `json:"head"`
		Base struct {
			Ref string `json:"ref"`
		} `json:"base"`
	}
	if err := json.Unmarshal(body, &p); err != nil {
		return pullState{}, xerrors.Wrapf(errRunsAPI, "Pull Request %d: %v", number, err)
	}
	if p.Head.SHA == "" || p.Base.Ref == "" {
		return pullState{}, xerrors.Wrapf(errRunsAPI, "Pull Request %d に head.sha か base.ref がありません", number)
	}
	return pullState{headSHA: p.Head.SHA, base: p.Base.Ref}, nil
}

// unchanged は、いまの状態 s の head と base が own と同じかを確かめ、違えば errPullMoved を返す。
func (own ownPull) unchanged(s pullState) error {
	if s.headSHA != own.headSHA || s.base != own.base {
		return xerrors.Wrapf(errPullMoved, "head %s → %s、base %s → %s", own.headSHA, s.headSHA, own.base, s.base)
	}
	return nil
}

// ownRuns は、list の返す run のうち、own が起動したものだけを返す runsLister を返す（ADR-0603 決定17）。
func ownRuns(list runsLister, own ownPull) runsLister {
	return func(ctx context.Context, q runsQuery) ([]wfRun, rateInfo, error) {
		runs, rate, err := list(ctx, q)
		if err != nil {
			return nil, rate, err
		}
		var out []wfRun
		for _, r := range runs {
			if own.started(r) {
				out = append(out, r)
			}
		}
		return out, rate, nil
	}
}

// started は、run r の題が own の番号といまの base を示すかを返す。題は Pull Request の側の workflow が決めるので、head の
// リポジトリかブランチが own と違うと分かる run は、題が合っても own のものにしない。
func (own ownPull) started(r wfRun) bool {
	number, base, ok := checktriggers.ParseTitle(r.DisplayTitle)
	otherRepo := own.headRepo != 0 && r.HeadRepository.ID != 0 && r.HeadRepository.ID != own.headRepo
	otherBranch := r.HeadBranch != "" && r.HeadBranch != own.headRef
	return ok && number == own.number && base == own.base && !otherRepo && !otherBranch
}
