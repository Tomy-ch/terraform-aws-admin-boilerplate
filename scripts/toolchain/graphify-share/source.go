package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"slices"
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
	// runLimit は、起動の種類ごとに読む成功した実行の件数の上限。
	runLimit = 100
	// artifactPrefix は、公開の workflow が上げる artifact の名前の、実行の試行の前までの部分。
	artifactPrefix = "graphify-"
	originPrefix   = "refs/remotes/origin/"
)

var (
	errRunLimit     = xerrors.New("❌ 公開の実行を読み切れず、取得できる共有グラフの有無が分かりません。公開の workflow をそのブランチで実行し直してください")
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

var sshGitHubHosts = map[string]bool{"github.com": true, "ssh.github.com": true}

// String は、gh の -R が受ける [HOST/]OWNER/REPO の形を返します。
func (r repoRef) String() string {
	if r.host == "" {
		return r.owner + "/" + r.name
	}

	return r.host + "/" + r.owner + "/" + r.name
}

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

// artifactName は、実行の試行 attempt が上げる artifact の名前を返します。再実行は同じ実行に artifact を足すので、
// 試行で分けないと同じ名前が2つ並ぶ。
func artifactName(attempt int) string {
	return artifactPrefix + strconv.Itoa(attempt)
}

// publishedRuns は、branch への push か手動の起動で成功した公開の workflow の実行を、新しい順に返します。再実行して終わって
// いないか落ちた実行は、前の試行が成功していても成功に数えない。
// 起動の種類ごとに runLimit 件まで読む。どれかが上限に達したら truncated を立て、その種類で読めた最も古い実行より
// 古いものは返さない。読めていない実行を飛び越えて、もっと古い実行を選ばせないためである。
func (g github) publishedRuns(ctx context.Context, branch string) (runs []workflowRun, truncated bool, err error) {
	var floor int64

	for _, event := range publishEvents {
		got, err := g.runsBy(ctx, branch, event)
		if err != nil {
			return nil, false, err
		}

		if len(got) >= runLimit {
			truncated = true
			floor = max(floor, slices.MinFunc(got, byID).ID)
		}

		runs = append(runs, got...)
	}

	runs = slices.DeleteFunc(runs, func(r workflowRun) bool { return r.ID < floor })
	slices.SortFunc(runs, func(a, b workflowRun) int { return byID(b, a) })

	return runs, truncated, nil
}

// byID は、実行を ID の順に比べます。GitHub の実行の ID は、後の実行ほど大きい。
func byID(a, b workflowRun) int { return cmp.Compare(a.ID, b.ID) }

// runsBy は、branch で event が起動した、成功した公開の workflow の実行を runLimit 件まで返します。
func (g github) runsBy(ctx context.Context, branch, event string) ([]workflowRun, error) {
	out, err := g.gh(ctx, "run", "list", "-R", g.repo.String(), "--workflow", workflowFile, "--status", "success",
		"--event", event, "--limit", strconv.Itoa(runLimit), "--json", "databaseId,attempt,headSha,event,headBranch", "--branch", branch)
	if err != nil {
		return nil, err
	}

	var runs []workflowRun
	if err := json.Unmarshal(out, &runs); err != nil {
		return nil, xerrors.Wrap(errBadResponse, err.Error())
	}

	if runs == nil {
		return nil, xerrors.Wrap(errBadResponse, "実行の一覧が配列ではありません")
	}

	for _, r := range runs {
		if r.ID <= 0 || r.Attempt <= 0 || !commitRe.MatchString(r.HeadSHA) || r.Event != event || r.HeadBranch != branch {
			return nil, xerrors.Wrap(errBadResponse, "実行 ID・試行・commit・起動の種類・ブランチが照会の条件と合いません")
		}
	}

	return runs, nil
}

// newestShared は、branch の公開の実行を新しい順に見て、失効していない共有グラフの artifact を持つ最初の実行と、
// その artifact の ID と、飛ばした実行を返します。次の実行へ進むのは、artifact が無いか失効しているときだけである。
// artifact の照会で落ちたときも、それまでに飛ばした実行を返す。
func (g github) newestShared(ctx context.Context, branch string) (r workflowRun, id int64, skipped []workflowRun, err error) {
	runs, truncated, err := g.publishedRuns(ctx, branch)
	if err != nil {
		return workflowRun{}, 0, nil, err
	}

	for _, r := range runs {
		id, ok, err := g.artifactID(ctx, r)
		if err != nil {
			return workflowRun{}, 0, skipped, err
		}

		if ok {
			return r, id, skipped, nil
		}

		skipped = append(skipped, r)
	}

	if truncated {
		return workflowRun{}, 0, nil, xerrors.Wrapf(errRunLimit, "%s の新しい方から %d 件に、失効していない %s<試行> がありません", branch, len(runs), artifactPrefix)
	}

	return workflowRun{}, 0, nil, xerrors.Wrapf(errNoRun, "%s の成功した実行 %d 件に、失効していない %s<試行> がありません", branch, len(runs), artifactPrefix)
}

// artifactID は、実行 run の試行の、失効していない共有グラフの artifact の ID を返します。無ければ ok は false。
// 一覧の読み切りは decodeArtifactPages が確かめる。同名の artifact が2つ以上あれば、名前で落とす取得がどれを落とすかを
// ID と結び付けられないので落とす。
func (g github) artifactID(ctx context.Context, run workflowRun) (int64, bool, error) {
	path := "repos/" + g.repo.owner + "/" + g.repo.name + "/actions/runs/" + strconv.FormatInt(run.ID, 10) + "/artifacts?per_page=100"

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
		if *a.Name == artifactName(run.Attempt) && !*a.Expired {
			ids = append(ids, a.ID)
		}
	}

	switch len(ids) {
	case 0:
		return 0, false, nil
	case 1:
		return ids[0], true, nil
	default:
		return 0, false, xerrors.Wrapf(errAmbiguousArt, "実行 %d に %d 件", run.ID, len(ids))
	}
}

// listedArtifact は、artifact の一覧の1件です。欠けた name と expired を「無い」「失効していない」と読まないためにポインタで受ける。
type listedArtifact struct {
	ID      int64   `json:"id"`
	Name    *string `json:"name"`
	Expired *bool   `json:"expired"`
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

// checkArtifactPage は、1頁の形を確かめ、読んだ ID を seen へ書き足します。total は前の頁までの総数（未読なら負）。
// 頁の間で総数が変われば境界がずれうるので、最初の総数で照らす。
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

		if a.Name == nil || *a.Name == "" || a.Expired == nil {
			return xerrors.Wrapf(errBadResponse, "artifact %d の名前か失効の有無が欠けています", a.ID)
		}

		if seen[a.ID] {
			return xerrors.Wrapf(errBadResponse, "artifact %d を2回読みました", a.ID)
		}

		seen[a.ID] = true
	}

	return nil
}

func (g github) download(ctx context.Context, run workflowRun, dir string) error {
	_, err := g.gh(ctx, "run", "download", "-R", g.repo.String(), strconv.FormatInt(run.ID, 10), "--name", artifactName(run.Attempt), "--dir", dir)

	return err
}
