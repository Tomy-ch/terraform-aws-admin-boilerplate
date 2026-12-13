package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// apiTimeout は、GitHub の REST への1回の要求の上限。budget は判定全体の上限で、出所の検査の job の timeout-minutes より短くする。
const (
	apiTimeout = 30 * time.Second
	budget     = 4 * time.Minute
)

var (
	errAPI   = xerrors.New("GitHub の REST を読めません")
	nextLink = regexp.MustCompile(`<([^>]+)>;\s*rel="next"`)
)

// getter は、GitHub の REST の1頁を読む。next は次の頁の URL で、最後の頁なら空。
type getter interface {
	get(u string) (body []byte, next string, err error)
}

// httpGetter は、token を付けて GitHub の REST を読む [getter]。deadline を過ぎた要求は送らない。artifact の zip の
// 取得は別のホストへの redirect になり、net/http は別のホストへ Authorization を渡さない。
type httpGetter struct {
	client   *http.Client
	token    string
	deadline time.Time
}

func (h httpGetter) get(u string) ([]byte, string, error) {
	ctx, cancel := context.WithDeadline(context.Background(), h.deadline)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, "", xerrors.Wrapf(errAPI, "%s: %v", u, err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("Authorization", "Bearer "+h.token)
	resp, err := h.client.Do(req)
	if err != nil {
		return nil, "", xerrors.Wrapf(errAPI, "%s: %v", u, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", xerrors.Wrapf(errAPI, "%s: %v", u, err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, "", xerrors.Wrapf(errAPI, "%s: HTTP %d", u, resp.StatusCode)
	}
	return body, parseNext(resp.Header.Get("Link")), nil
}

func parseNext(link string) string {
	m := nextLink.FindStringSubmatch(link)
	if m == nil {
		return ""
	}
	return m[1]
}

// api は、1つのリポジトリの REST の読み手。root は REST の根（例: https://api.github.com）で、GitHub が次の頁を
// /repositories/<id>/ の形で返すときに、それが同じリポジトリを指すかを確かめるのに使う。空なら、その形の次の頁を拒む。
type api struct {
	g    getter
	base string // 例: https://api.github.com/repos/<owner>/<repo>
	root string
}

// newAPI は、REST の根 root の下の、リポジトリ repo（<owner>/<repo>）の読み手を返します。
func newAPI(g getter, root, repo string) api {
	return api{g: g, base: root + "/repos/" + repo, root: root}
}

// idBase は、base と同じリポジトリを /repositories/<id> の形で指す URL を返します。id は base の資源の応答から読み、
// 応答の full_name が base の <owner>/<repo> と合わなければ失敗にする。
func (a api) idBase() (string, error) {
	if a.root == "" {
		return "", xerrors.Wrapf(errAPI, "%s: REST の根が無く、/repositories/<id> の形を確かめられません", a.base)
	}
	var repo struct {
		ID       int64  `json:"id"`
		FullName string `json:"full_name"`
	}
	if err := a.one("", &repo); err != nil {
		return "", err
	}
	if repo.ID < 1 || !strings.EqualFold(a.root+"/repos/"+repo.FullName, a.base) {
		return "", xerrors.Wrapf(errAPI, "%s: リポジトリの id を読めません（id %d、full_name %q）", a.base, repo.ID, repo.FullName)
	}
	return a.root + "/repositories/" + strconv.FormatInt(repo.ID, 10), nil
}

// one は、頁を持たない資源を1つ読み、out へ decode します。空・null・次の頁は失敗にする。
func (a api) one(path string, out any) error {
	u := a.base + path
	body, next, err := a.g.get(u)
	if err != nil {
		return err
	}
	if next != "" {
		return xerrors.Wrapf(errAPI, "%s: 1頁で読み切れません", u)
	}
	if trimmed := strings.TrimSpace(string(body)); trimmed == "" || trimmed == "null" {
		return xerrors.Wrapf(errAPI, "%s: 応答が空か null です", u)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return xerrors.Wrapf(errAPI, "%s: %v", u, err)
	}
	return nil
}

// page は、u の1頁を out へ decode し、次の頁の URL を返します。空・null は失敗にする。
func (a api) page(u string, out any) (string, error) {
	body, next, err := a.g.get(u)
	if err != nil {
		return "", err
	}
	if trimmed := strings.TrimSpace(string(body)); trimmed == "" || trimmed == "null" {
		return "", xerrors.Wrapf(errAPI, "%s: 応答が空か null です", u)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return "", xerrors.Wrapf(errAPI, "%s: %v", u, err)
	}
	return next, nil
}

// raw は、頁を持たない資源の本体をそのまま読みます（artifact の zip）。
func (a api) raw(path string) ([]byte, error) {
	u := a.base + path
	body, next, err := a.g.get(u)
	if err != nil {
		return nil, err
	}
	if next != "" || len(body) == 0 {
		return nil, xerrors.Wrapf(errAPI, "%s: 本体を読めません", u)
	}
	return body, nil
}
