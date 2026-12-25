package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"scripts/lib/xerrors"
)

// maxGoProxyProbes は go backend で公開時刻を問い合わせる版数の上限。module proxy は版の一覧に
// 日付を含めないため 1 版ごとに .info を引く必要があり、遡る範囲を切らないと 1 ツールで数百回の
// 往復になる。新しい方から数えてこの数だけ見れば、窓を満たす版はまず見つかる。
const maxGoProxyProbes = 20

// errIncomparableVersion は、版を数値の区切りとして比べられない場合のエラー。
var errIncomparableVersion = xerrors.New("版を数値の区切りとして比べられません")

// release は上流が公開している版 1 つ。
type release struct {
	version string
	at      time.Time
}

// candidate は 1 ツールの棚卸し結果。latest は上流の最新、eligible は「現在の major を保ったまま
// 窓を満たす最新」で、両者が食い違うのが常態である点がこの型の要。窓の内側にある版は採れないので、
// 人が今日動かせるのは eligible の方だけになる。
type candidate struct {
	tool        tool
	latest      string
	latestAge   int
	eligible    string
	eligibleAge int
	window      int
	err         error
	// nil なら版の大小で決める。
	commit *commitSurvey
}

// actionable は、今日ピンを新しい版へ動かせる状態かどうかを返す。pin が eligible より新しい
// （窓の内側の版をバイパスで先に採った）ときに真にすると、版を下げる提案になる。
func (c candidate) actionable() bool {
	if c.err != nil || c.eligible == "" {
		return false
	}
	if c.commit != nil {
		return c.commit.eligibleMoves
	}

	// evaluate が比べられない pin を err に畳み、上流の比べられない版を一覧から落とすので err は起きない。崩れても偽に倒す。
	less, err := lessVersion(c.tool.version, c.eligible)

	return err == nil && less
}

// heldByWindow は、pin より新しい版が上流にあるのに窓がそれを止めている状態かどうかを返す。
func (c candidate) heldByWindow() bool {
	if c.err != nil || c.latest == "" || c.latest == c.eligible {
		return false
	}
	if c.commit != nil {
		return c.commit.latestMoves
	}

	less, err := lessVersion(c.tool.version, c.latest)

	return err == nil && less
}

// surveyOutdated は各ツールの上流を調べ、窓を満たす更新先を決めます。
// client は上流への問い合わせ手段、now は齢の基準時刻です。
func surveyOutdated(ctx context.Context, client *http.Client, tools []tool, now time.Time) []candidate {
	out := make([]candidate, len(tools))
	sem := make(chan struct{}, fetchWorkers)
	var wg sync.WaitGroup
	for i, t := range tools {
		wg.Add(1)
		go func(i int, t tool) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			out[i] = evaluate(ctx, client, t, now)
		}(i, t)
	}
	wg.Wait()

	sort.Slice(out, func(i, j int) bool { return out[i].tool.id() < out[j].tool.id() })
	return out
}

// evaluate は 1 ツールの上流を調べて candidate に畳みます。
func evaluate(ctx context.Context, client *http.Client, t tool, now time.Time) candidate {
	if backendKind(t.backend) == "commit" {
		return evaluateCommit(ctx, client, t, now)
	}
	c := candidate{tool: t, window: windowFor(t.backend)}
	// pin を比べられなければ、上流の版との大小を決められない。
	if _, err := lessVersion(t.version, t.version); err != nil {
		c.err = err

		return c
	}

	releases, err := listReleases(ctx, client, t)
	if err != nil {
		c.err = err

		return c
	}
	// 新しい版が先に来る順へ揃える。上流ごとに一覧の順序が違うため、ここで決め直さないと
	// 「最新」も「窓を満たす最新」も上流の都合で変わる。
	var sortErr error
	sort.Slice(releases, func(i, j int) bool {
		less, lessErr := lessVersion(releases[j].version, releases[i].version)
		if lessErr != nil {
			sortErr = lessErr
		}

		return less
	})
	if sortErr != nil {
		c.err = sortErr

		return c
	}

	if len(releases) > 0 {
		c.latest = releases[0].version
		c.latestAge = ageDays(releases[0].at, now)
	}

	major := majorOf(t.version)
	for _, r := range releases {
		// mise の版は暦（年.月.連番）で、先頭は major ではなく年である。年を跨いだ版を major 跨ぎとして待たせない。
		if !t.self && majorOf(r.version) != major {
			continue
		}
		if ageDays(r.at, now) < c.window {
			continue
		}
		c.eligible = r.version
		c.eligibleAge = ageDays(r.at, now)

		break
	}

	return c
}

// listReleases は backend ごとの上流から安定版の一覧を取ります。
func listReleases(ctx context.Context, client *http.Client, t tool) ([]release, error) {
	_, ref, _ := strings.Cut(t.backend, ":")
	switch backendKind(t.backend) {
	case "github":
		return githubReleases(ctx, client, ref, t.version)
	case "go":
		return goModuleReleases(ctx, client, ref)
	case "npm":
		return npmReleases(ctx, client, ref)
	case "pypi":
		return pypiReleases(ctx, client, ref)
	case "core":
		return coreReleases(ctx, client, ref, t.version)
	case providerBackend:
		return registryProviderReleases(ctx, client, ref)
	default:
		return nil, xerrors.Wrap(errUnsupportedBackend, t.backend)
	}
}

const githubReleasePages = 30

// githubReleases は、いまの版 pinned を含む頁か一覧の終わりまで辿ります。上限の頁までに pinned が無く、次の頁にも
// 版が在ればエラー。
func githubReleases(ctx context.Context, client *http.Client, repo, pinned string) ([]release, error) {
	var out []release
	for page := 1; ; page++ {
		var body *[]githubRelease
		if err := getJSON(ctx, client, githubReleasesURL(repo, page), &body); err != nil {
			return nil, err
		}
		if body == nil {
			return nil, xerrors.Wrap(errMissingTime, repo+" の Release の一覧が null です")
		}
		if page > githubReleasePages {
			return pastReleasePages(out, len(*body), repo, pinned)
		}
		stable, found, err := stableGithubReleases(*body, repo, pinned)
		if err != nil {
			return nil, err
		}
		out = append(out, stable...)
		if len(*body) < 100 || found {
			return out, nil
		}
	}
}

// githubRelease は GitHub の Release の一覧の1件である。
type githubRelease struct {
	//nolint:tagliatelle // GitHub API の応答フィールド名
	TagName string `json:"tag_name"`
	//nolint:tagliatelle // GitHub API の応答フィールド名
	PublishedAt time.Time `json:"published_at"`
	Prerelease  bool      `json:"prerelease"`
	Draft       bool      `json:"draft"`
}

// githubReleasesURL は repo の Release の一覧の page 頁目の URL を返す。1頁目には page を付けない。
func githubReleasesURL(repo string, page int) string {
	url := githubAPI + repo + "/releases?per_page=100"
	if page > 1 {
		url += "&page=" + strconv.Itoa(page)
	}

	return url
}

// pastReleasePages は上限の頁を越えた頁の件数 n を見て、空なら一覧の終わりとして out を返し、版が在れば
// pinned が上限の頁までに無かったとして errNotFound を返す。
func pastReleasePages(out []release, n int, repo, pinned string) ([]release, error) {
	if n == 0 {
		return out, nil
	}

	return nil, xerrors.Wrapf(errNotFound, "%s の Release の %d 頁までに %s がありません", repo, githubReleasePages, pinned)
}

// stableGithubReleases は1頁の Release のうち prerelease でも draft でもない安定版を、先頭の v を落とした版で返し、
// pinned がその中に在ったかも返す。安定版が published_at を欠けば errMissingTime。
func stableGithubReleases(body []githubRelease, repo, pinned string) ([]release, bool, error) {
	var out []release
	found := false
	for _, r := range body {
		if r.Prerelease || r.Draft {
			continue
		}
		v := strings.TrimPrefix(r.TagName, "v")
		if !stableVersion(v) {
			continue
		}
		if r.PublishedAt.IsZero() {
			return nil, false, xerrors.Wrap(errMissingTime, repo+"@"+r.TagName+" の published_at")
		}
		found = found || v == pinned
		out = append(out, release{version: v, at: r.PublishedAt})
	}

	return out, found, nil
}

// goModuleReleases は module proxy の版一覧を新しい方から maxGoProxyProbes 件だけ日付付きにします（上限の理由は
// maxGoProxyProbes）。
func goModuleReleases(ctx context.Context, client *http.Client, pkg string) ([]release, error) {
	versions, base, err := goModuleVersions(ctx, client, pkg)
	if err != nil {
		return nil, err
	}
	var sortErr error
	sort.Slice(versions, func(i, j int) bool {
		less, lessErr := lessVersion(versions[j], versions[i])
		if lessErr != nil {
			sortErr = lessErr
		}

		return less
	})
	if sortErr != nil {
		return nil, sortErr
	}
	if len(versions) > maxGoProxyProbes {
		versions = versions[:maxGoProxyProbes]
	}

	out := make([]release, 0, len(versions))
	for _, v := range versions {
		at, atErr := goModuleAt(ctx, client, base, v)
		if atErr != nil {
			continue
		}
		out = append(out, release{version: v, at: at})
	}

	return out, nil
}

// goModuleVersions は @v/list を引き、解決できたモジュールパスも返します。mise の go backend は
// パッケージパスを受けるのに proxy が知るのはモジュールパスなので、末尾要素を落としながら遡ります。
//
// 遡るのは proxy がそのパスをモジュールとして知らなかったときだけです。応答が返った時点でそこが
// モジュールで、安定版を 1 つも持たなくても答えは「無い」であって親のものではありません。
// `golang.org/x/tools/cmd/godoc` は v0.1.0-deprecated しか持たない独立モジュールで、空を理由に
// 遡ると親 `golang.org/x/tools` の版一覧を、この別物のツールの更新先として差し出すことになります。
func goModuleVersions(ctx context.Context, client *http.Client, pkg string) ([]string, string, error) {
	var lastErr error
	for path := pkg; strings.Contains(path, "/"); path = path[:strings.LastIndex(path, "/")] {
		body, err := getText(ctx, client, goProxyBase+escapeModulePath(path)+"/@v/list")
		if err != nil {
			lastErr = err

			continue
		}
		var versions []string
		for line := range strings.FieldsSeq(body) {
			v := strings.TrimPrefix(line, "v")
			if stableVersion(v) {
				versions = append(versions, v)
			}
		}

		return versions, path, nil
	}
	if lastErr == nil {
		lastErr = xerrors.Wrap(errNotFound, pkg)
	}

	return nil, "", lastErr
}

func npmReleases(ctx context.Context, client *http.Client, pkg string) ([]release, error) {
	var body struct {
		Time map[string]time.Time `json:"time"`
	}
	if err := getJSON(ctx, client, npmBase+pkg, &body); err != nil {
		return nil, err
	}

	out := make([]release, 0, len(body.Time))
	for v, at := range body.Time {
		// created / modified は版ではなくパッケージ全体の時刻なので、版として数えない。
		if !stableVersion(v) {
			continue
		}
		out = append(out, release{version: v, at: at})
	}

	return out, nil
}

// pypiReleases は PyPI の安定版を並べます。版の時刻は yank されていない配布物のうち最も早いアップロード時刻で、
// 配布物が無いか、すべて yank された版は並べません。yank されていない配布物が時刻を欠けば errMissingTime、
// 並べる版が1件も無ければ errNotFound。
func pypiReleases(ctx context.Context, client *http.Client, pkg string) ([]release, error) {
	var body struct {
		Releases map[string][]pypiFile `json:"releases"`
	}
	name := pypiName(pkg)
	if err := getJSON(ctx, client, pypiBase+url.PathEscape(name)+"/json", &body); err != nil {
		return nil, err
	}

	out := make([]release, 0, len(body.Releases))
	for v, files := range body.Releases {
		if !stableVersion(v) {
			continue
		}
		earliest, err := earliestUpload(files, name+"@"+v)
		if err != nil {
			return nil, err
		}
		if earliest.IsZero() {
			continue
		}
		out = append(out, release{version: v, at: earliest})
	}
	if len(out) == 0 {
		return nil, xerrors.Wrap(errNotFound, name+" に yank されていない安定版がありません")
	}

	return out, nil
}

// pypiFile は PyPI の版の配布物の1件です。
type pypiFile struct {
	//nolint:tagliatelle // PyPI の応答フィールド名
	UploadTime time.Time `json:"upload_time_iso_8601"`
	Yanked     bool      `json:"yanked"`
}

// earliestUpload は files のうち yank されていない配布物の最も早いアップロード時刻を返します。該当が無ければ
// ゼロ値。yank されていない配布物が時刻を欠けば、版 release を添えて errMissingTime。
func earliestUpload(files []pypiFile, release string) (time.Time, error) {
	var earliest time.Time
	for _, f := range files {
		if f.Yanked {
			continue
		}
		if f.UploadTime.IsZero() {
			return time.Time{}, xerrors.Wrap(errMissingTime, release+" の upload_time_iso_8601")
		}
		if earliest.IsZero() || f.UploadTime.Before(earliest) {
			earliest = f.UploadTime
		}
	}

	return earliest, nil
}

// stableVersion は数値だけの区切りからなる版かどうかを返します。プレリリース識別子やビルド
// メタデータを持つ版を弾くのが目的で、ここを通さないと `1.2.0-rc1` が最新として選ばれます。
func stableVersion(v string) bool {
	if strings.HasPrefix(v, "v") {
		return false
	}
	_, err := lessVersion(v, v)

	return err == nil
}

// lessVersion は先頭の v を落とした数値区切りを左から比べます。区切りの数が違う場合は足りない側を
// 0 とみなすので、`1.2` は `1.2.0` と同じ位置に来ます。区切りに非負の整数でないものが1つでもあれば、
// 大小を決めずに errIncomparableVersion を返します。
func lessVersion(a, b string) (bool, error) {
	parse := func(v string) ([]int, error) {
		parts := strings.Split(strings.TrimPrefix(v, "v"), ".")
		out := make([]int, len(parts))
		for i, p := range parts {
			if p == "" || strings.Trim(p, "0123456789") != "" {
				return nil, xerrors.Wrap(errIncomparableVersion, v)
			}
			n, err := strconv.Atoi(p)
			if err != nil {
				return nil, xerrors.Wrap(errIncomparableVersion, v)
			}
			out[i] = n
		}

		return out, nil
	}
	as, err := parse(a)
	if err != nil {
		return false, err
	}
	bs, err := parse(b)
	if err != nil {
		return false, err
	}
	for i := 0; i < len(as) || i < len(bs); i++ {
		x, y := 0, 0
		if i < len(as) {
			x = as[i]
		}
		if i < len(bs) {
			y = bs[i]
		}
		if x != y {
			return x < y, nil
		}
	}

	return false, nil
}

// majorOf は先頭の数値区切りを返します。比較ではなく分類に使うので、解釈できない版は
// 元の文字列をそのまま返し、他の major と混ざらないようにします。
func majorOf(v string) string {
	head, _, found := strings.Cut(strings.TrimPrefix(v, "v"), ".")
	if !found {
		return strings.TrimPrefix(v, "v")
	}

	return head
}

func ageDays(at, now time.Time) int {
	return int(now.Sub(at).Hours() / hoursPerDay)
}

// outdatedReport は棚卸し結果を Markdown にします。issue の本文としてそのまま使うため、
// 見出しから始めず、状態ごとの節だけを並べます。
func outdatedReport(cands []candidate, now time.Time) string {
	var actionable, held, failed []candidate
	for _, c := range cands {
		switch {
		case c.err != nil:
			failed = append(failed, c)
		case c.actionable():
			actionable = append(actionable, c)
		case c.heldByWindow():
			held = append(held, c)
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "棚卸し時刻: `%s`\n", now.Format(time.RFC3339))
	fmt.Fprintf(&b, "窓: GitHub リリース %d 日 / パッケージレジストリ %d 日\n\n",
		releaseWindowDays, registryWindowDays)

	writeActionable(&b, actionable)
	writeHeld(&b, held)

	if len(failed) > 0 {
		b.WriteString("## 上流を確認できなかった\n\n")
		for _, c := range failed {
			fmt.Fprintf(&b, "- `%s`（%s）: %v\n", c.tool.key, c.tool.backend, c.err)
		}
		b.WriteString("\n")
	}

	return b.String()
}

// writeActionable は棚卸しの本文へ「今すぐ上げられる」節を書きます。
func writeActionable(b *strings.Builder, actionable []candidate) {
	b.WriteString("## 今すぐ上げられる\n\n")
	if len(actionable) == 0 {
		b.WriteString("なし。\n\n")

		return
	}
	b.WriteString("| ツール | 現在 | 窓を満たす最新 | 齢 | 宣言 |\n| --- | --- | --- | --- | --- |\n")
	for _, c := range actionable {
		declared := "`" + c.tool.file + "`"
		if c.tool.self {
			// mise 本体は [tools] ではなく min_version が宣言し、配布物の digest は pin-mise が写しへ書く。
			declared += "（`min_version` を上げ、`make pin-mise-resolve` で写しを書く）"
		}
		if c.commit != nil {
			// 内容の sha256 は commit と対で照合されるので、片方だけを上げると make semgrep が落ちる。
			declared += "（同じファイルの `SEMGREP_RULES_SHA256` も同時に上げる）"
		}
		fmt.Fprintf(b, "| `%s` | %s | **%s** | %dd | %s |\n",
			c.tool.key, c.tool.version, c.eligible, c.eligibleAge, declared)
	}
}

// writeHeld は棚卸しの本文へ「窓が明けるのを待っている」節を書きます。
func writeHeld(b *strings.Builder, held []candidate) {
	b.WriteString("## 窓が明けるのを待っている\n\n")
	if len(held) == 0 {
		b.WriteString("なし。\n\n")

		return
	}
	b.WriteString("| ツール | 現在 | 上流最新 | 齢 | 窓 |\n| --- | --- | --- | --- | --- |\n")
	for _, c := range held {
		key := "`" + c.tool.key + "`"
		if c.tool.self {
			key += "（`min_version`。上げるときは `make pin-mise-resolve` で写しを書く）"
		}
		fmt.Fprintf(b, "| %s | %s | %s | %dd | %dd |\n",
			key, c.tool.version, c.latest, c.latestAge, c.window)
	}
	b.WriteString("\n上流の最新が窓の内側にあるものです。齢が窓に届けば次回から上の表へ移ります。\n")
	b.WriteString("major 跨ぎもここに出ます（同じ major に窓を満たす新版が無いため）。\n\n")
}

// reportOutdated は棚卸しを実行し、結果を標準出力と（指定があれば）ファイルへ書きます。
// gate / audit と違い違反という概念が無いため、上流を確認できなかった場合だけ失敗させます。
// 失敗させるのは本文と件数を書いた後です —— 何を確認できなかったかは本文が持ちます。
func reportOutdated(client *http.Client, declared []tool, opt options, now time.Time, launch toolFunc) error {
	ctx := context.Background()
	resolved, err := resolveBackends(ctx, launch, declared)
	if err != nil {
		return xerrors.Wrap(err, "❌ backend の解決")
	}

	cands := surveyOutdated(ctx, client, resolved, now)
	body := outdatedReport(cands, now)

	var actionable, held, failed int
	for _, c := range cands {
		switch {
		case c.err != nil:
			failed++
		case c.actionable():
			actionable++
		case c.heldByWindow():
			held++
		}
	}

	log.Printf("ℹ️ tool-cooldown outdated: 対象 %d 件 / 窓 リリース %d 日・レジストリ %d 日",
		len(resolved), releaseWindowDays, registryWindowDays)
	log.Printf("ℹ️ 今すぐ上げられる %d 件 / 窓待ち %d 件 / 上流を確認できず %d 件", actionable, held, failed)

	if opt.summaryOut != "" {
		if writeErr := os.WriteFile(opt.summaryOut, []byte(body), summaryPerm); writeErr != nil {
			return xerrors.Wrap(writeErr, "❌ write summary")
		}
	}
	// 起票するかどうかは呼び出し側の判断なので、件数だけを渡す。
	if out := os.Getenv("GITHUB_OUTPUT"); out != "" {
		if writeErr := appendOutdatedOutput(out, actionable, held, failed); writeErr != nil {
			return xerrors.Wrap(writeErr, "❌ write GITHUB_OUTPUT")
		}
	}

	if failed > 0 {
		return xerrors.Wrapf(errUnconfirmed, "❌ 上流を確認できなかったツールが %d 件あります", failed)
	}
	return nil
}

func appendOutdatedOutput(path string, actionable, held, failed int) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, outputPerm) //nolint:gosec // path は GITHUB_OUTPUT（ランナー提供）
	if err != nil {
		return xerrors.Wrap(err, "open "+path)
	}
	defer func() { _ = f.Close() }()

	_, err = fmt.Fprintf(f, "actionable=%d\nheld=%d\nfailed=%d\n", actionable, held, failed)

	return xerrors.Wrap(err, "write "+path)
}
