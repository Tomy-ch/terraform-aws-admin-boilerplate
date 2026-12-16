package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// apiTimeout は、GitHub の REST への1回の要求の上限。budget は照合全体の上限で、照合の job の timeout-minutes から、拒否・
// checkout・Go の準備・ビルドの時間を引いた残りより短くする。
const (
	apiTimeout = 30 * time.Second
	budget     = 3 * time.Minute
)

var (
	errAPI = xerrors.New("GitHub の REST を読めません")
	// nextLink は、Link の header のうち次の頁を指す項。
	nextLink = regexp.MustCompile(`<([^>]+)>;\s*rel="next"`)
)

// getter は、GitHub の REST の1頁を読む。next は次の頁の URL で、最後の頁なら空。
type getter interface {
	get(u string) (body []byte, next string, err error)
}

// httpGetter は、token を付けて GitHub の REST を読む [getter]。deadline を過ぎた要求は送らず、送った要求も deadline で
// 打ち切る（照合の job の時間の上限より前に、照合を終えるため）。
type httpGetter struct {
	client   *http.Client
	token    string
	deadline time.Time
}

// newHTTPGetter は、照合で使う [httpGetter] を返します。転送は sameHostRedirect で同じホストに限る。
func newHTTPGetter(token string, deadline time.Time) httpGetter {
	return httpGetter{client: &http.Client{Timeout: apiTimeout, CheckRedirect: sameHostRedirect}, token: token, deadline: deadline}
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

// parseNext は、Link の header から次の頁の URL を返します。無ければ空。
func parseNext(link string) string {
	m := nextLink.FindStringSubmatch(link)
	if m == nil {
		return ""
	}
	return m[1]
}

// api は、1つのリポジトリの REST の読み手。
type api struct {
	g    getter
	root string // 例: https://api.github.com
	base string // 例: https://api.github.com/repos/<owner>/<repo>
	// names は、sameRepo が読んで照らした名前の結果。1回の照合の中で、同じ名前を1度だけ読む。nil なら覚えない。
	names map[string]bool
}

// maxRedirects は、1つの要求で追う転送の上限（http.Client の既定と同じ）。
const maxRedirects = 10

// sameHostRedirect は、転送の先が最初の要求と同じ scheme と host のときだけ追う、http.Client の CheckRedirect。
// 改名の前の名前の転送の先を、API の起点の外の応答で信用しないため。
func sameHostRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects {
		return xerrors.Wrapf(errAPI, "%s: 転送が %d 回を超えます", via[0].URL, maxRedirects)
	}
	if req.URL.Scheme != via[0].URL.Scheme || req.URL.Host != via[0].URL.Host {
		return xerrors.Wrapf(errAPI, "%s: 別のホストへ転送されます（%s）", via[0].URL, req.URL.Host)
	}
	return nil
}

// sameRepo は、<owner>/<repo> の名前 name が、照合するリポジトリ（id が in.repoID）を指すかを返します。改名や移管の前の
// 名前は今の名前と合わないが、GitHub はその名前の要求を今のリポジトリへ転送するので、名前が違えば読んだ資源の id で照らす。
// GitHub の名前に無い `.` と `..` は、URL の path を動かすので、読まずに別のリポジトリとする。
func (a api) sameRepo(in input, name string) (bool, error) {
	if strings.EqualFold(name, in.repo) {
		return true, nil
	}
	if _, repo, _ := strings.Cut(name, "/"); repo == "." || repo == ".." {
		return false, nil
	}
	if a.root == "" {
		return false, xerrors.Wrapf(errAPI, "REST の根が無く、%q の id を読めません", name)
	}
	if same, ok := a.names[name]; ok {
		return same, nil
	}
	var r repoRef
	if err := (api{g: a.g, root: a.root, base: a.root + "/repos/" + name}).one("", &r); err != nil {
		return false, err
	}
	if r.ID < 1 {
		return false, xerrors.Wrapf(errAPI, "%q の id を読めません", name)
	}
	if a.names != nil {
		a.names[name] = r.ID == in.repoID
	}
	return r.ID == in.repoID, nil
}

// getJSON は、1頁の u を読み、out へ厳密でなく decode します（GitHub は欄を足すので、未知の欄を拒まない）。
func (a api) getJSON(u string, out any) (string, error) {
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

// one は、頁を持たない資源を1つ読みます。次の頁があれば、読み切れないので失敗にする。
func (a api) one(path string, out any) error {
	u := a.base + path
	next, err := a.getJSON(u, out)
	if err != nil {
		return err
	}
	if next != "" {
		return xerrors.Wrapf(errAPI, "%s: 1つの資源に次の頁があります", u)
	}
	return nil
}

func (a api) deploymentsURL(environment string) string {
	return fmt.Sprintf("%s/deployments?environment=%s&per_page=100", a.base, url.QueryEscape(environment))
}
