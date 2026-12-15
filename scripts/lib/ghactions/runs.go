package ghactions

import (
	"net/url"
	"regexp"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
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
	rel := "/actions/workflows/" + workflow + "/runs?"
	path := rel + q.Encode()
	prefix := a.Base + rel
	idPrefix := ""
	first := q.Encode()
	var all []Run
	seen, visited := map[int64]bool{}, map[string]bool{}
	total := -1
	for u := a.Base + path; u != ""; {
		if idPrefix == "" && a.Root != "" && strings.HasPrefix(u, a.Root+"/repositories/") {
			b, err := a.IDBase()
			if err != nil {
				return nil, err
			}
			idPrefix = b + rel
		}
		same := samePagedQuery(u, prefix, first) || (idPrefix != "" && samePagedQuery(u, idPrefix, first))
		if visited[u] || !same {
			return nil, xerrors.Wrapf(ErrAPI, "%s の次の頁の URL を使えません: %s", path, u)
		}
		visited[u] = true
		var p runsPage
		next, err := a.Page(u, &p)
		if err != nil {
			return nil, err
		}
		if p.TotalCount == nil || p.Runs == nil || (total >= 0 && *p.TotalCount != total) {
			return nil, xerrors.Wrapf(ErrAPI, "%s の run の一覧の形が違います", path)
		}
		total = *p.TotalCount
		for _, r := range *p.Runs {
			if r.ID < 1 || r.RunAttempt < 1 || r.Path != ".github/workflows/"+workflow || r.Status == "" || seen[r.ID] {
				return nil, xerrors.Wrapf(ErrAPI, "%s の run %d の記録が欠けているか重なっています", path, r.ID)
			}
			seen[r.ID] = true
			all = append(all, r)
		}
		if next != "" && (len(*p.Runs) == 0 || len(all) >= total) {
			return nil, xerrors.Wrapf(ErrAPI, "%s が、読み切った後か行の無い頁で次の頁を示します", path)
		}
		u = next
	}
	if total != len(all) {
		return nil, xerrors.Wrapf(ErrAPI, "%s の run の一覧を読み切れません（%d 件のうち %d 件）", path, total, len(all))
	}
	return all, nil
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
