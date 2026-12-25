package ghactions

import (
	"net/url"
	"regexp"
	"strings"

	"scripts/lib/xerrors"
)

// FullSHA は、commit の完全な sha の形。
var FullSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)

// Run は、workflow の run の一覧の1行。
type Run struct {
	ID           int64  `json:"id"`
	RunAttempt   int    `json:"run_attempt"`
	RunNumber    int    `json:"run_number"`
	HeadSHA      string `json:"head_sha"`
	HeadBranch   string `json:"head_branch"`
	Event        string `json:"event"`
	Path         string `json:"path"`
	Status       string `json:"status"`
	Conclusion   string `json:"conclusion"`
	DisplayTitle string `json:"display_title"`
	Actor        *struct {
		Login string `json:"login"`
	} `json:"triggering_actor"`
}

type runsPage struct {
	TotalCount *int   `json:"total_count"`
	Runs       *[]Run `json:"workflow_runs"`
}

// Tip は、branch の今の先頭の commit の sha を読みます。
func Tip(a API, branch string) (string, error) {
	var ref struct {
		Object struct {
			SHA  string `json:"sha"`
			Type string `json:"type"`
		} `json:"object"`
	}
	if err := a.One("/git/ref/heads/"+url.PathEscape(branch), &ref); err != nil {
		return "", err
	}
	if ref.Object.Type != "commit" || !FullSHA.MatchString(ref.Object.SHA) {
		return "", xerrors.Wrapf(ErrAPI, "%s の先頭を読めません（type %q、sha %q）", branch, ref.Object.Type, ref.Object.SHA)
	}
	return ref.Object.SHA, nil
}

// Commit は、commit の木と親の sha。
type Commit struct {
	Tree    string
	Parents []string
}

// CommitOf は、sha の commit の木と親を読みます。応答の sha が問いと違う、木か親の sha が完全な形でない、は読めない誤り。
func CommitOf(a API, sha string) (Commit, error) {
	var c struct {
		SHA  string `json:"sha"`
		Tree *struct {
			SHA string `json:"sha"`
		} `json:"tree"`
		Parents *[]struct {
			SHA string `json:"sha"`
		} `json:"parents"`
	}
	if err := a.One("/git/commits/"+url.PathEscape(sha), &c); err != nil {
		return Commit{}, err
	}
	if c.SHA != sha || c.Tree == nil || !FullSHA.MatchString(c.Tree.SHA) || c.Parents == nil {
		return Commit{}, xerrors.Wrapf(ErrAPI, "commit %s の木か親を読めません", sha)
	}
	out := Commit{Tree: c.Tree.SHA, Parents: []string{}}
	for _, p := range *c.Parents {
		if !FullSHA.MatchString(p.SHA) {
			return Commit{}, xerrors.Wrapf(ErrAPI, "commit %s の親の sha %q を読めません", sha, p.SHA)
		}
		out.Parents = append(out.Parents, p.SHA)
	}
	return out, nil
}

// Runs は、workflow の run の一覧を、すべての頁を読んで返します。次の読み切れない応答は失敗にする: workflow_runs か
// total_count が無い、頁の間で total_count が変わる、同じ run が2回現れる、件数が total_count と合わない、次の頁の URL が
// 同じ一覧の問いでない・既に読んだ URL である・行の無い頁や件数に達した後に次の頁がある、id・attempt・path・status の
// 欠けた行。GitHub は次の頁を /repositories/<id>/ の形で返すことがあり、id が同じリポジトリのものなら同じ一覧と読む。
func Runs(a API, workflow string, q url.Values) ([]Run, error) {
	q.Set("per_page", "100")
	c := newPageCursor(a, "/actions/workflows/"+workflow+"/runs?", q)
	var all []Run
	seen := map[int64]bool{}
	total := -1
	for u := a.Base + c.path; u != ""; {
		if err := c.admit(u); err != nil {
			return nil, err
		}
		var p runsPage
		next, err := a.Page(u, &p)
		if err != nil {
			return nil, err
		}
		if total, err = pageTotal(c.path, runKind, p.TotalCount, p.Runs != nil, total); err != nil {
			return nil, err
		}
		if all, err = appendRuns(all, *p.Runs, c.path, workflow, seen); err != nil {
			return nil, err
		}
		if err := checkNext(c.path, next, len(*p.Runs), len(all), total); err != nil {
			return nil, err
		}
		u = next
	}
	if total != len(all) {
		return nil, xerrors.Wrapf(ErrAPI, "%s の %s の一覧を読み切れません（%d 件のうち %d 件）", c.path, runKind, total, len(all))
	}
	return all, nil
}

// appendRuns は、頁の行 rows を all に足して返します。id・attempt・path・status の欠けた行と、seen に在る run は [ErrAPI]。
// seen には足した run の id を記す。
func appendRuns(all, rows []Run, path, workflow string, seen map[int64]bool) ([]Run, error) {
	for _, r := range rows {
		if r.ID < 1 || r.RunAttempt < 1 || r.Path != ".github/workflows/"+workflow || r.Status == "" || seen[r.ID] {
			return nil, xerrors.Wrapf(ErrAPI, "%s の run %d の記録が欠けているか重なっています", path, r.ID)
		}
		seen[r.ID] = true
		all = append(all, r)
	}
	return all, nil
}

// 誤りの文に出す、一覧の行の種類。
const (
	runKind      = "run"
	checkRunKind = "check run"
)

// pageCursor は、一覧の頁を辿るときに、次の頁の URL が同じ一覧の未読の頁であるかを確かめる。
type pageCursor struct {
	a        API
	rel      string
	path     string
	prefix   string
	idPrefix string
	first    string
	visited  map[string]bool
}

// newPageCursor は、a.Base からの相対の一覧 rel（`?` で終わる）を問い q で辿る pageCursor を返します。path は最初の頁の
// 相対の URL。
func newPageCursor(a API, rel string, q url.Values) *pageCursor {
	first := q.Encode()
	return &pageCursor{a: a, rel: rel, path: rel + first, prefix: a.Base + rel, first: first, visited: map[string]bool{}}
}

// admit は、u が同じ一覧（GitHub が返す /repositories/<id>/ の形を含む）のまだ読んでいない頁であることを確かめ、読んだ
// 印を付けます。そうでなければ [ErrAPI]。
func (c *pageCursor) admit(u string) error {
	if c.idPrefix == "" && c.a.Root != "" && strings.HasPrefix(u, c.a.Root+"/repositories/") {
		b, err := c.a.IDBase()
		if err != nil {
			return err
		}
		c.idPrefix = b + c.rel
	}
	same := samePagedQuery(u, c.prefix, c.first) || (c.idPrefix != "" && samePagedQuery(u, c.idPrefix, c.first))
	if c.visited[u] || !same {
		return xerrors.Wrapf(ErrAPI, "%s の次の頁の URL を使えません: %s", c.path, u)
	}
	c.visited[u] = true
	return nil
}

// pageTotal は、頁の total_count（count）を返します。count か行の一覧（hasRows）が無い、または前の頁の total（初めは負）と
// 違えば [ErrAPI]。kind は誤りの文に出す行の種類。
func pageTotal(path, kind string, count *int, hasRows bool, total int) (int, error) {
	if count == nil || !hasRows || (total >= 0 && *count != total) {
		return 0, xerrors.Wrapf(ErrAPI, "%s の %s の一覧の形が違います", path, kind)
	}
	return *count, nil
}

// checkNext は、次の頁 next が在るのに、頁の行が無い（rows が 0）か、読んだ件数 read が total に達していれば [ErrAPI] を返します。
func checkNext(path, next string, rows, read, total int) error {
	if next != "" && (rows == 0 || read >= total) {
		return xerrors.Wrapf(ErrAPI, "%s が、読み切った後か行の無い頁で次の頁を示します", path)
	}
	return nil
}

// samePagedQuery は、u が prefix の一覧の URL で、頁の番号（page）を除く問いが first と同じかを返します。
func samePagedQuery(u, prefix, first string) bool {
	if !strings.HasPrefix(u, prefix) {
		return false
	}
	parsed, err := url.Parse(u)
	if err != nil || parsed.Fragment != "" || strings.Contains(u, "#") {
		return false
	}
	q, err := url.ParseQuery(parsed.RawQuery)
	if err != nil {
		return false
	}
	q.Del("page")
	return q.Encode() == first
}
