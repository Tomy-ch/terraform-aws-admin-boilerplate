// Package ghactions は、GitHub の REST から、デプロイブランチの先頭と、その先頭への push の apply の run の結果と、commit の
// check run とその報告元の workflow を、読み切れる応答だけで読みます。
//
// 読み手は promotion-lock（admin の昇格の受付、ADR-0603 決定40〜42）と promotion-order（prd の昇格の受付）と
// promotion-egress（昇格の egress の許可の受付）と release（Release の記録、ADR-0601 決定25）と repo-settings（出所の検査の
// 線の検証の run と、昇格の merge の後の required の check の報告元、ADR-0603 決定31）である。
// いずれも、読み切れない応答・欠けた行・問いと合わない記録を成功に数えない。同じ証拠を道具ごとに別の規則で読むと、ある道具が
// 拒む応答を別の道具が受け付ける。
package ghactions

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"scripts/lib/xerrors"
)

var (
	// ErrAPI は、GitHub の REST を読めないか、応答が問いと合わないこと。
	ErrAPI   = xerrors.New("GitHub の REST を読めません")
	nextLink = regexp.MustCompile(`<([^>]+)>;\s*rel="next"`)
)

// urlErrFormat は、読めなかった URL と誤りを ErrAPI に添える書式。
const urlErrFormat = "%s: %v"

// Getter は、GitHub の REST の1頁を読む。next は次の頁の URL で、最後の頁なら空。
type Getter interface {
	Get(u string) (body []byte, next string, err error)
}

// HTTPGetter は、token を付けて GitHub の REST を読む [Getter]。Deadline を過ぎた要求は送らない。artifact の zip の取得は
// 別のホストへの redirect になり、net/http は別のホストへ Authorization を渡さない。MaxBody が正なら、本体がそれを
// 超える応答を読み切らずに [ErrAPI] にする。
type HTTPGetter struct {
	Client   *http.Client
	Token    string
	Deadline time.Time
	MaxBody  int64
}

// Get は、u を1回読み、本体と次の頁の URL を返します。200 でなければ [ErrAPI]。
func (h HTTPGetter) Get(u string) ([]byte, string, error) {
	ctx, cancel := context.WithDeadline(context.Background(), h.Deadline)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, "", xerrors.Wrapf(ErrAPI, urlErrFormat, u, err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("Authorization", "Bearer "+h.Token)
	resp, err := h.Client.Do(req)
	if err != nil {
		return nil, "", xerrors.Wrapf(ErrAPI, urlErrFormat, u, err)
	}
	defer func() { _ = resp.Body.Close() }()
	var r io.Reader = resp.Body
	if h.MaxBody > 0 {
		r = io.LimitReader(resp.Body, h.MaxBody+1)
	}
	body, err := io.ReadAll(r)
	if err != nil {
		return nil, "", xerrors.Wrapf(ErrAPI, urlErrFormat, u, err)
	}
	if h.MaxBody > 0 && int64(len(body)) > h.MaxBody {
		return nil, "", xerrors.Wrapf(ErrAPI, "%s: 本体が上限 %d を超えます", u, h.MaxBody)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, "", xerrors.Wrapf(ErrAPI, "%s: HTTP %d", u, resp.StatusCode)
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

// API は、1つのリポジトリの REST の読み手。Base はリポジトリの資源の URL（例: https://api.github.com/repos/<owner>/<repo>）、
// Root は REST の根（例: https://api.github.com）で、GitHub が次の頁を /repositories/<id>/ の形で返すときに、それが同じ
// リポジトリを指すかを確かめるのに使う。Root が空なら、その形の次の頁を拒む。
type API struct {
	G    Getter
	Base string
	Root string
}

// NewAPI は、REST の根 root の下の、リポジトリ repo（<owner>/<repo>）の読み手を返します。
func NewAPI(g Getter, root, repo string) API {
	return API{G: g, Base: root + "/repos/" + repo, Root: root}
}

// IDBase は、Base と同じリポジトリを /repositories/<id> の形で指す URL を返します。id は Base の資源の応答から読み、
// 応答の full_name が Base の <owner>/<repo> と合わなければ失敗にする。
func (a API) IDBase() (string, error) {
	if a.Root == "" {
		return "", xerrors.Wrapf(ErrAPI, "%s: REST の根が無く、/repositories/<id> の形を確かめられません", a.Base)
	}
	var repo struct {
		ID       int64  `json:"id"`
		FullName string `json:"full_name"`
	}
	if err := a.One("", &repo); err != nil {
		return "", err
	}
	if repo.ID < 1 || !strings.EqualFold(a.Root+"/repos/"+repo.FullName, a.Base) {
		return "", xerrors.Wrapf(ErrAPI, "%s: リポジトリの id を読めません（id %d、full_name %q）", a.Base, repo.ID, repo.FullName)
	}
	return a.Root + "/repositories/" + strconv.FormatInt(repo.ID, 10), nil
}

// One は、頁を持たない資源を1つ読み、out へ decode します。空・null・次の頁は失敗にする。
func (a API) One(path string, out any) error {
	u := a.Base + path
	body, next, err := a.G.Get(u)
	if err != nil {
		return err
	}
	if next != "" {
		return xerrors.Wrapf(ErrAPI, "%s: 1頁で読み切れません", u)
	}
	if trimmed := strings.TrimSpace(string(body)); trimmed == "" || trimmed == "null" {
		return xerrors.Wrapf(ErrAPI, "%s: 応答が空か null です", u)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return xerrors.Wrapf(ErrAPI, urlErrFormat, u, err)
	}
	return nil
}

// Page は、u の1頁を out へ decode し、次の頁の URL を返します。空・null は失敗にする。
func (a API) Page(u string, out any) (string, error) {
	body, next, err := a.G.Get(u)
	if err != nil {
		return "", err
	}
	if trimmed := strings.TrimSpace(string(body)); trimmed == "" || trimmed == "null" {
		return "", xerrors.Wrapf(ErrAPI, "%s: 応答が空か null です", u)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return "", xerrors.Wrapf(ErrAPI, urlErrFormat, u, err)
	}
	return next, nil
}

// Raw は、頁を持たない資源の本体をそのまま読みます（artifact の zip）。
func (a API) Raw(path string) ([]byte, error) {
	u := a.Base + path
	body, next, err := a.G.Get(u)
	if err != nil {
		return nil, err
	}
	if next != "" || len(body) == 0 {
		return nil, xerrors.Wrapf(ErrAPI, "%s: 本体を読めません", u)
	}
	return body, nil
}
