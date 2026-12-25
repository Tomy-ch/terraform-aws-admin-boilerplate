package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"scripts/lib/xerrors"
)

const (
	// commandTimeout は、git と gh の1回の起動の上限。gh はネットワーク越しなので余裕を持たせる。
	commandTimeout = 120 * time.Second
	// prLimit は、1つの head の open な PR を読む件数の上限。上限ちょうどが返れば、読み切れたかが分からない。
	prLimit = 100
	// workflowFile は、共有グラフを公開する workflow のファイル名。
	workflowFile = "graphify.yaml"
	// artifactName は、公開の workflow が上げる artifact の名前。
	artifactName = "graphify"
	originPrefix = "refs/remotes/origin/"
)

var (
	errTooManyPRs   = xerrors.New("❌ open な PR を読み切れません")
	errBadResponse  = xerrors.New("❌ gh の応答を読めません")
	errOrigin       = xerrors.New("❌ origin の URL から GitHub のリポジトリを読めません")
	errAmbiguousArt = xerrors.New("❌ 実行に失効していない共有グラフの artifact が複数あり、どれを取得するか決められません。公開の workflow をそのブランチで実行し直してください")
)

// publishEvents は、公開の workflow の実行として受け付ける起動の種類。pull_request の実行は PR 側の workflow の定義で
// 走るので、ブランチの名前が公開ブランチと同じでも受け付けない。
var publishEvents = []string{"push", "workflow_dispatch"}

// commandFunc は、外の道具を起動して標準出力を返す。失敗の理由（認証・名前解決）は利用者の端末の stderr へそのまま出す。
type commandFunc func(ctx context.Context, args ...string) ([]byte, error)

func gitOutput(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "git", args...) //nolint:gosec // G204: 道具はリテラル。引数は呼び手のメソッドが固定の option と git の名前で組む
	cmd.Stderr = os.Stderr

	out, err := cmd.Output()
	if err != nil {
		return nil, xerrors.Wrap(err, "git "+strings.Join(args, " "))
	}

	return out, nil
}

// ghOutput は、gh を起動して標準出力を返します。認証は利用者の gh（gh auth か GH_TOKEN）に任せる。
func ghOutput(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "gh", args...) //nolint:gosec // G204: 道具はリテラル。引数は呼び手のメソッドが固定の option とブランチ名・実行 ID で組む
	cmd.Stderr = os.Stderr

	out, err := cmd.Output()
	if err != nil {
		return nil, xerrors.Wrap(err, "gh "+strings.Join(args, " "))
	}

	return out, nil
}

// github は、取得元の判定と共有グラフの取得が使う git と gh の照会である。repo は gh の照会先で、origin から決める。
// gh が自分の規則（GH_REPO、既定のリポジトリ）で選ぶリポジトリと origin がずれても、同じリポジトリを照会する。
// https の origin は URL の host を gh へ渡す。ssh の host は ~/.ssh/config の別名でありうるので、GitHub の ssh の
// 入口のときだけ github.com とし、それ以外は gh の既定（GH_HOST）に任せる。
type github struct {
	git  commandFunc
	gh   commandFunc
	repo repoRef
}

// repoRef は、GitHub のリポジトリの位置である。host が空なら gh の既定の host。
type repoRef struct {
	host, owner, name string
}

// sshGitHubHosts は、GitHub の ssh の入口の host。
var sshGitHubHosts = map[string]bool{"github.com": true, "ssh.github.com": true}

// String は、gh の -R が受ける [HOST/]OWNER/REPO の形を返します。
func (r repoRef) String() string {
	if r.host == "" {
		return r.owner + "/" + r.name
	}

	return r.host + "/" + r.owner + "/" + r.name
}

// apiArgs は、gh api の引数の前置き（host が在れば --hostname）を返します。
func (r repoRef) apiArgs() []string {
	if r.host == "" {
		return []string{"api"}
	}

	return []string{"api", "--hostname", r.host}
}

// parseRemote は、origin の URL（https・ssh・scp の形）から OWNER/REPO を読みます。エラーの文に URL を入れない
// （https の URL は資格情報を含みうる）。
func parseRemote(url string) (repoRef, error) {
	u := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(url), "/"), ".git")

	var host, path string

	sshForm := true

	if scheme, rest, ok := strings.Cut(u, "://"); ok {
		if scheme != "https" && scheme != "http" && scheme != "ssh" {
			return repoRef{}, errOrigin
		}

		sshForm = scheme == "ssh"
		host, path, _ = strings.Cut(rest[strings.LastIndex(rest, "@")+1:], "/")
		host, _, _ = strings.Cut(host, ":")
	} else if h, p, ok := strings.Cut(u[strings.Index(u, "@")+1:], ":"); ok && !strings.Contains(h, "/") {
		host, path = h, p
	}

	owner, name, ok := strings.Cut(path, "/")
	if host == "" || !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return repoRef{}, errOrigin
	}

	if sshForm {
		if !sshGitHubHosts[host] {
			return repoRef{owner: owner, name: name}, nil
		}

		host = "github.com"
	}

	return repoRef{host: host, owner: owner, name: name}, nil
}

// originRepo は、origin の URL から gh の照会先を返します。
func (g github) originRepo(ctx context.Context) (repoRef, error) {
	out, err := g.git(ctx, "remote", "get-url", "origin")
	if err != nil {
		return repoRef{}, err
	}

	return parseRemote(string(out))
}

// currentBranch は、作業ツリーのブランチ名を返します。detached HEAD なら空文字列。
func (g github) currentBranch(ctx context.Context) (string, error) {
	out, err := g.git(ctx, "branch", "--show-current")
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(string(out)), nil
}

// prBases は、head を head とする同じリポジトリの open な PR の base を返します。fork からの PR は数えない。
func (g github) prBases(ctx context.Context, head string) ([]string, error) {
	out, err := g.gh(ctx, "pr", "list", "-R", g.repo.String(), "--state", "open", "--limit", strconv.Itoa(prLimit),
		"--json", "baseRefName,isCrossRepository", "--head", head)
	if err != nil {
		return nil, err
	}

	// 欄の欠けをゼロ値と取り違えないよう、ポインタで受ける。一覧が null なら PR の有無を読めていない。
	var prs []struct {
		BaseRefName       *string `json:"baseRefName"`
		IsCrossRepository *bool   `json:"isCrossRepository"`
	}
	if err := json.Unmarshal(out, &prs); err != nil {
		return nil, xerrors.Wrap(errBadResponse, err.Error())
	}

	if prs == nil {
		return nil, xerrors.Wrap(errBadResponse, "PR の一覧が配列ではありません")
	}

	if len(prs) >= prLimit {
		return nil, xerrors.Wrapf(errTooManyPRs, "%s を head とする PR が %d 件以上あります", head, prLimit)
	}

	var bases []string

	for _, pr := range prs {
		if pr.BaseRefName == nil || *pr.BaseRefName == "" || pr.IsCrossRepository == nil {
			return nil, xerrors.Wrap(errBadResponse, "PR の base の名前かリポジトリの同一性が欠けています")
		}

		if !*pr.IsCrossRepository {
			bases = append(bases, *pr.BaseRefName)
		}
	}

	return bases, nil
}

// upstream は、ローカルブランチ branch の追跡先が origin のブランチなら、その短い名前を返します。それ以外は空文字列。
// for-each-ref のパターンは `/` の区切りで配下のブランチにも当たるので、refname が完全に一致する行だけを読む。
func (g github) upstream(ctx context.Context, branch string) (string, error) {
	ref := "refs/heads/" + branch

	out, err := g.git(ctx, "for-each-ref", "--format=%(refname)%09%(upstream)", ref)
	if err != nil {
		return "", err
	}

	for line := range strings.Lines(string(out)) {
		name, up, ok := strings.Cut(strings.TrimRight(line, "\n"), "\t")
		if !ok || name != ref {
			continue
		}

		short, ok := strings.CutPrefix(up, originPrefix)
		if !ok {
			return "", nil
		}

		return short, nil
	}

	return "", nil
}

// workflowRun は、公開の workflow の成功した実行である。
type workflowRun struct {
	ID         int64  `json:"databaseId"`
	Attempt    int    `json:"attempt"`
	HeadSHA    string `json:"headSha"`
	Event      string `json:"event"`
	HeadBranch string `json:"headBranch"`
}

// latestRun は、branch への push か手動の起動で最後に成功した公開の workflow の実行を返します。無ければ ok は false。
// 起動の種類ごとに最新の1件を照会して新しい方を採る。種類を照会の条件に入れるので、ほかの種類の実行が並んでも埋もれない。
func (g github) latestRun(ctx context.Context, branch string) (workflowRun, bool, error) {
	var (
		best  workflowRun
		found bool
	)

	for _, event := range publishEvents {
		out, err := g.gh(ctx, "run", "list", "-R", g.repo.String(), "--workflow", workflowFile, "--status", "success",
			"--event", event, "--limit", "1", "--json", "databaseId,attempt,headSha,event,headBranch", "--branch", branch)
		if err != nil {
			return workflowRun{}, false, err
		}

		var runs []workflowRun
		if err := json.Unmarshal(out, &runs); err != nil {
			return workflowRun{}, false, xerrors.Wrap(errBadResponse, err.Error())
		}

		if len(runs) == 0 {
			continue
		}

		if len(runs) > 1 {
			return workflowRun{}, false, xerrors.Wrapf(errBadResponse, "1件を求めた照会に %d 件が返りました", len(runs))
		}

		r := runs[0]
		if r.ID <= 0 || r.Attempt <= 0 || r.HeadSHA == "" || r.Event != event || r.HeadBranch != branch {
			return workflowRun{}, false, xerrors.Wrap(errBadResponse, "実行 ID・試行・commit・起動の種類・ブランチが照会の条件と合いません")
		}

		if !found || r.ID > best.ID {
			best, found = r, true
		}
	}

	return best, found, nil
}

// artifactID は、実行 runID の失効していない共有グラフの artifact の ID を返します。無ければ ok は false。
// 一覧は頁を読み切り、total_count と件数が合わなければ読み切れていないとして落とす。同名の artifact が2つ以上あれば、
// 名前で落とす取得がどれを落とすかを ID と結び付けられないので落とす。
func (g github) artifactID(ctx context.Context, runID int64) (int64, bool, error) {
	path := "repos/" + g.repo.owner + "/" + g.repo.name + "/actions/runs/" + strconv.FormatInt(runID, 10) + "/artifacts?per_page=100"

	out, err := g.gh(ctx, append(g.repo.apiArgs(), "--paginate", path)...)
	if err != nil {
		return 0, false, err
	}

	all, err := decodeArtifactPages(out)
	if err != nil {
		return 0, false, err
	}

	var ids []int64

	for _, a := range all {
		if a.Name == artifactName && !a.Expired {
			ids = append(ids, a.ID)
		}
	}

	switch len(ids) {
	case 0:
		return 0, false, nil
	case 1:
		return ids[0], true, nil
	default:
		return 0, false, xerrors.Wrapf(errAmbiguousArt, "実行 %d に %d 件", runID, len(ids))
	}
}

// listedArtifact は、artifact の一覧の1件です。
type listedArtifact struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Expired bool   `json:"expired"`
}

// artifactPage は、artifact の一覧の1頁です。欠けたフィールドを nil で見分けるためにポインタで受ける。
type artifactPage struct {
	TotalCount *int              `json:"total_count"`
	Artifacts  *[]listedArtifact `json:"artifacts"`
}

// decodeArtifactPages は、gh api --paginate が続けて出す頁の JSON を読み切り、artifact をすべて返します。
// 総数と件数が合わなければ errBadResponse で落とす。
func decodeArtifactPages(out []byte) ([]listedArtifact, error) {
	var (
		all   []listedArtifact
		total = -1
		seen  = map[int64]bool{}
	)

	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var page artifactPage

		err := dec.Decode(&page)
		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			return nil, xerrors.Wrap(errBadResponse, err.Error())
		}

		if err := checkArtifactPage(page, total, seen); err != nil {
			return nil, err
		}

		total = *page.TotalCount
		all = append(all, *page.Artifacts...)
	}

	if total < 0 || total != len(all) {
		return nil, xerrors.Wrapf(errBadResponse, "artifact の一覧を読み切れません（total_count %d、読んだ %d 件）", total, len(all))
	}

	return all, nil
}

// checkArtifactPage は、1頁が total_count と artifacts を持ち、総数が負でなく、前の頁までの総数 total（未読なら負）と
// 同じで、どの artifact も ID を持ち seen に無いことを確かめ、読んだ ID を seen へ書き足します。頁の間で総数が
// 変われば境界がずれうるので、最初の総数で照らす。
func checkArtifactPage(page artifactPage, total int, seen map[int64]bool) error {
	if page.TotalCount == nil || page.Artifacts == nil {
		return xerrors.Wrap(errBadResponse, "artifact の一覧の total_count か artifacts が欠けています")
	}

	if *page.TotalCount < 0 {
		return xerrors.Wrapf(errBadResponse, "artifact の総数が負です（%d）", *page.TotalCount)
	}

	if total >= 0 && *page.TotalCount != total {
		return xerrors.Wrapf(errBadResponse, "頁の間で artifact の総数が変わりました（%d → %d）", total, *page.TotalCount)
	}

	for _, a := range *page.Artifacts {
		if a.ID <= 0 {
			return xerrors.Wrap(errBadResponse, "ID の無い artifact があります")
		}

		if seen[a.ID] {
			return xerrors.Wrapf(errBadResponse, "artifact %d を2回読みました", a.ID)
		}

		seen[a.ID] = true
	}

	return nil
}

// download は、実行 runID の共有グラフの artifact を dir へ展開します。
func (g github) download(ctx context.Context, runID int64, dir string) error {
	_, err := g.gh(ctx, "run", "download", "-R", g.repo.String(), strconv.FormatInt(runID, 10), "--name", artifactName, "--dir", dir)

	return err
}
