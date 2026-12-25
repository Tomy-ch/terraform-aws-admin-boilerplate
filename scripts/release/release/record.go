package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"crypto/sha1" //nolint:gosec // git の object の名前の算出に使う
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"scripts/lib/branchdecl"
	"scripts/lib/driftrecord"
	"scripts/lib/ghactions"
	"scripts/lib/releasecheckdecl"
	"scripts/lib/releaserecord"
	"scripts/lib/unitresult"
	"scripts/lib/xerrors"
)

const (
	verifyWorkflow = "scheduled-verify.yaml"
	driftWorkflow  = "terraform-drift.yaml"
	// recordDir は、記録と、artifact から取り出した結果を置くディレクトリ（版ごと）。
	recordDir = "tmp/release"
	// RecordAsset は、Release に添える記録の asset の名前。
	recordAsset = "release-record.json"

	// artifactLimit・entryLimit・entryCount は、artifact の zip とその中身の上限。単位の結果と drift の記録は小さい。
	artifactLimit = 16 << 20
	entryLimit    = 4 << 20
	entryCount    = 256
)

// unitArtifacts は、scheduled-verify の run が terraform-gates の job から上げる、単位の結果の artifact の名前の接頭辞。
// 名前は `<接頭辞>-<attempt>`（.github/workflows/terraform-gates.yaml）。
var unitArtifacts = []string{"units-tf-fmt-check", "units-tf-lint", "units-tf-validate-test", "units-tf-policy-plan"}

const driftArtifact = "drift-records"

var (
	errPermission  = xerrors.New("❌ この token ではリポジトリへ書き込めないか、管理者の権限がありません。workflow の起動と Release の作成には書き込みの、デフォルトブランチの切り替えには管理者の権限が要ります")
	errBaseNotTip  = xerrors.New("❌ 基点のブランチの手元の先頭が origin と違います")
	errDeployTrees = xerrors.New("❌ デプロイブランチの先頭の木が、固定した commit の木と違います。6つのデプロイブランチを同じ木に揃えてから打ち直してください（docs/setup/release.md）")
	errRunNotFound = xerrors.New("❌ 起動した run が見つかりません")
	errRunAmbig    = xerrors.New("❌ 起動した run が、起動した workflow・ref・commit と合いません")
	errRunTimeout  = xerrors.New("❌ run が時間内に完了しませんでした")
	errArtifact    = xerrors.New("❌ artifact を読めません")
	errUnmet       = xerrors.New("❌ 必須の検査の記録が未達です。タグを打たずに止めました")
	errLocked      = xerrors.New("❌ 同じ版の記録を作る別の実行があります。前の実行が異常終了したなら、ロックのファイルを消してから打ち直してください")
	errRepo        = xerrors.New("❌ git の origin と gh の対象のリポジトリが違います")
	errTree        = xerrors.New("❌ 固定した commit の木を取り出せません")
	errToken       = xerrors.New("❌ gh の token を得られません（gh auth login を実行してください）")
)

// recordOut は、記録の作成の結果。タグと Release の段が読む。Notes は、ノートの後に記録の表を連ねた Release の本文。
// Body は判定した記録の JSON で、Release に添えた asset の読み戻しはこれと比べる（手元のファイルを開き直さない）。
// Repo は、git の origin と gh の対象として照らした `<owner>/<repo>`。
type recordOut struct {
	SHA    string
	Record string
	Notes  string
	Body   []byte
	Repo   string
}

// tableFile は、記録の表を書くファイルの名前（記録の隣）。
const tableFile = "table.md"

// recorder は、タグの前の記録を作る。外界（git・gh・REST・時計）は差し替えの継ぎ目（scripts/README.md の Test Strategy）。
type recorder struct {
	api   ghactions.API
	run   func(s step) error
	out   func(name string, args ...string) (string, error)
	now   func() time.Time
	sleep func(time.Duration)
	// tree は、commit の追跡された木を dir に取り出し、そのリポジトリ直下を返す。作業ツリーは読まない（sparse checkout や
	// 追跡されないファイルで対象が変わる）。
	tree func(sha, dir string) (fs.FS, error)
	// repo は、gh の操作の対象（`<owner>/<repo>`）。
	repo string
	// dir は、記録と取り出した結果を書くディレクトリ。
	dir string
	// poll・find・wait は、run の照会の間隔と、run が現れるまでと完了するまでの上限。
	poll time.Duration
	find time.Duration
	wait time.Duration
}

// record は、基点の先頭の commit を固定し、検査と drift を起動して待ち、結果を宣言と突き合わせる。未達なら記録を
// 書いたうえで errUnmet を返す。同じ版の実行を1つに限るロックは、呼び手（runTag）が公開まで持つ。
func (c recorder) record(decl branchdecl.Branches, base, next string) (recordOut, error) {
	if err := c.checkPermission(); err != nil {
		return recordOut{}, err
	}

	sha, tree, err := c.fix(base)
	if err != nil {
		return recordOut{}, err
	}
	log.Printf("📌 記録の対象を固定しました: %s（木 %s）", sha, tree)

	if err := c.checkDeployTrees(decl, tree); err != nil {
		return recordOut{}, err
	}

	if err := os.MkdirAll(c.dir, 0o750); err != nil {
		return recordOut{}, xerrors.Wrapf(err, createFormat, c.dir)
	}
	if err := realDir(c.dir); err != nil {
		return recordOut{}, err
	}
	work, err := os.MkdirTemp(c.dir, "run-")
	if err != nil {
		return recordOut{}, xerrors.Wrapf(err, "%s の下の作業ディレクトリの作成", c.dir)
	}
	fsys, err := c.tree(sha, filepath.Join(work, "tree"))
	if err != nil {
		return recordOut{}, err
	}
	raw, err := fs.ReadFile(fsys, releasecheckdecl.File)
	if err != nil {
		return recordOut{}, xerrors.Wrapf(err, "%s の読み取り", releasecheckdecl.File)
	}
	checks, err := releasecheckdecl.Parse(raw)
	if err != nil {
		return recordOut{}, err
	}
	targets, err := releaserecord.ReadTargets(fsys, checks)
	if err != nil {
		return recordOut{}, err
	}
	note, err := fs.ReadFile(fsys, notePath(next))
	if err != nil {
		return recordOut{}, xerrors.Wrapf(err, "固定した commit の %s の読み取り", notePath(next))
	}

	defaultBranch, err := c.defaultBranch()
	if err != nil {
		return recordOut{}, err
	}

	verifyID, err := c.dispatch(verifyWorkflow, base)
	if err != nil {
		return recordOut{}, err
	}
	driftID, err := c.dispatch(driftWorkflow, defaultBranch)
	if err != nil {
		return recordOut{}, err
	}
	log.Printf("🚀 %s（%s）の run %d と %s（%s）の run %d を起動しました。完了を待ちます", verifyWorkflow, base, verifyID, driftWorkflow, defaultBranch, driftID)

	verify, err := c.findRun(verifyWorkflow, verifyID, base, sha)
	if err != nil {
		return recordOut{}, err
	}
	drift, err := c.findRun(driftWorkflow, driftID, defaultBranch, "")
	if err != nil {
		return recordOut{}, err
	}
	if verify, err = c.waitRun(verify); err != nil {
		return recordOut{}, err
	}
	if drift, err = c.waitRun(drift); err != nil {
		return recordOut{}, err
	}

	in := releaserecord.Input{
		Release: next, SHA: sha, Tree: tree, ReleaseBase: base, DriftBranch: defaultBranch,
		Decl: checks, Targets: targets, Verify: runRef(verifyWorkflow, verify), Drift: runRef(driftWorkflow, drift),
	}
	if in.VerifyJobs, err = c.jobs(verify); err != nil {
		return recordOut{}, err
	}
	for _, name := range unitArtifacts {
		files, err := c.unitFiles(verify, name, work)
		if err != nil {
			return recordOut{}, err
		}
		in.Units = append(in.Units, files...)
	}
	if in.DriftFiles, err = c.driftFiles(drift, work); err != nil {
		return recordOut{}, err
	}

	out, err := c.write(releaserecord.Judge(in), string(note))
	out.Repo = c.repo

	return out, err
}

// lock は、dir の版の記録を作り公開する実行を1つに限る。dir の隣にロックのファイルを排他で作り、解く関数を返す。
// 解けなければ、次の実行が止まるので、そのことを出す。
func lock(dir string) (func(), error) {
	// 親がリンクなら、版のディレクトリをリンクの先に作る前に止める。
	if info, err := os.Lstat(filepath.Dir(dir)); err == nil && (!info.IsDir() || info.Mode()&fs.ModeSymlink != 0) {
		return nil, xerrors.Wrapf(errArtifact, "%s がリンクでないディレクトリではありません", filepath.Dir(dir))
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, xerrors.Wrapf(err, createFormat, dir)
	}
	if err := realDir(dir); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(filepath.Dir(dir))
	if err != nil {
		return nil, xerrors.Wrapf(err, "%s を開けません", filepath.Dir(dir))
	}
	name := filepath.Base(dir) + ".lock"
	f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		_ = root.Close()

		return nil, xerrors.Wrapf(errLocked, pathErrFormat, dir+".lock", err)
	}
	_ = f.Close()

	return func() {
		if err := root.Remove(name); err != nil {
			log.Printf("⚠️ ロック %s を消せませんでした（%v）。ほかの実行が無いことを確かめてから消してください", dir+".lock", err)
		}
		_ = root.Close()
	}, nil
}

// realDir は、dir とその親がリンクでないディレクトリであることを確かめる。リンクなら、記録と取り出した結果を
// リンクの先へ書いてしまう。
func realDir(dir string) error {
	for _, d := range []string{dir, filepath.Dir(dir)} {
		info, err := os.Lstat(d)
		if err != nil {
			return xerrors.Wrapf(err, "%s", d)
		}
		if !info.IsDir() || info.Mode()&fs.ModeSymlink != 0 {
			return xerrors.Wrapf(errArtifact, "%s がリンクでないディレクトリではありません", d)
		}
	}

	return nil
}

// checkPermission は、token の持ち主がリポジトリへ書き込め、管理者の権限を持つことを確かめる。タグの後の Release の
// 作成とデフォルトブランチの切り替え（管理者だけができる、ADR-0603 決定31）が拒まれてタグだけが公開されないよう、
// タグの前に止める。
func (c recorder) checkPermission() error {
	var repo struct {
		Permissions *struct {
			Push  bool `json:"push"`
			Admin bool `json:"admin"`
		} `json:"permissions"`
	}
	if err := c.api.One("", &repo); err != nil {
		return err
	}
	if repo.Permissions == nil || !repo.Permissions.Push || !repo.Permissions.Admin {
		return errPermission
	}

	return nil
}

// fix は、基点へ合わせた作業ツリーの HEAD が origin の基点の先頭と同じであることを確かめ、その commit と木を返す。
func (c recorder) fix(base string) (string, string, error) {
	head, err := c.rev("HEAD")
	if err != nil {
		return "", "", err
	}
	tip, err := c.rev("origin/" + base)
	if err != nil {
		return "", "", err
	}
	if head != tip {
		return "", "", xerrors.Wrapf(errBaseNotTip, "HEAD %s・origin/%s %s", head, base, tip)
	}
	tree, err := c.rev("HEAD^{tree}")
	if err != nil {
		return "", "", err
	}

	return head, tree, nil
}

func (c recorder) rev(ref string) (string, error) {
	out, err := c.out("git", "rev-parse", "--verify", ref)
	if err != nil {
		return "", err
	}
	s := strings.TrimSpace(out)
	if !ghactions.FullSHA.MatchString(s) {
		return "", xerrors.Wrapf(errBaseNotTip, "%s を読めません（%q）", ref, s)
	}

	return s, nil
}

// checkDeployTrees は、宣言のすべてのデプロイブランチの origin の先頭の木が tree と同じであることを確かめる。drift は
// 各デプロイブランチの先頭を plan するので、木が違えば記録は未達になる。待つ前に止める。
func (c recorder) checkDeployTrees(decl branchdecl.Branches, tree string) error {
	names := decl.DeployNames()
	if err := c.run(step{name: "git", args: append([]string{"fetch", "origin"}, names...)}); err != nil {
		return err
	}
	var diff []string
	for _, b := range names {
		got, err := c.rev("origin/" + b + "^{tree}")
		if err != nil {
			return err
		}
		if got != tree {
			diff = append(diff, b+" "+got)
		}
	}
	if len(diff) > 0 {
		return xerrors.Wrapf(errDeployTrees, "違うブランチ: %s", strings.Join(diff, "、"))
	}

	return nil
}

func (c recorder) defaultBranch() (string, error) {
	var repo struct {
		DefaultBranch string `json:"default_branch"`
	}
	if err := c.api.One("", &repo); err != nil {
		return "", err
	}
	if repo.DefaultBranch == "" {
		return "", xerrors.Wrap(ghactions.ErrAPI, "既定のブランチを読めません")
	}

	return repo.DefaultBranch, nil
}

// runURL は、`gh workflow run` が出す run の URL（空白で区切った語の全体）。
var runURL = regexp.MustCompile(`^https://github\.com/([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+)/actions/runs/([0-9]+)$`)

// dispatch は、workflow を ref で起動し、gh が返した run の id を返す。起動の後に一覧から探すと、同じ時に別の手動の
// 起動があったときに、どれが自分の起動かを決められない。gh が run の URL を1つだけ、対象のリポジトリのものとして
// 返さなければ errRunNotFound。
func (c recorder) dispatch(workflow, ref string) (int64, error) {
	out, err := c.out("gh", "workflow", "run", workflow, "--repo", c.repo, "--ref", ref)
	if err != nil {
		return 0, err
	}
	var m [][]string
	for _, w := range strings.Fields(out) {
		if sub := runURL.FindStringSubmatch(w); sub != nil {
			m = append(m, sub)
		}
	}
	if len(m) != 1 || !strings.EqualFold(m[0][1], c.repo) {
		return 0, xerrors.Wrapf(errRunNotFound, "%s の起動の出力から run を1つに決められません（%q）", workflow, strings.TrimSpace(out))
	}
	id, err := strconv.ParseInt(m[0][2], 10, 64)
	if err != nil || id < 1 {
		return 0, xerrors.Wrapf(errRunNotFound, "%s の run の id %q を読めません", workflow, m[0][2])
	}

	return id, nil
}

// findRun は、起動した run id を、読めるようになるまで待って読み、workflow・event・ref（sha が空でなければ head_sha も）が
// 起動と合うことを確かめる。合わなければ、起動の出力と run が食い違うので errRunAmbig。
func (c recorder) findRun(workflow string, id int64, branch, sha string) (ghactions.Run, error) {
	deadline := c.now().Add(c.find)
	for {
		var r ghactions.Run
		err := c.api.One("/actions/runs/"+strconv.FormatInt(id, 10), &r)
		switch {
		case err == nil && (r.ID != id || r.Path != ".github/workflows/"+workflow || r.Event != releaserecord.Event || r.HeadBranch != branch || (sha != "" && r.HeadSHA != sha)):
			return ghactions.Run{}, xerrors.Wrapf(errRunAmbig, "run %d は %s の %s（%s）への手動の起動ではありません（%s・%s・%s・%s）", id, workflow, branch, sha, r.Path, r.Event, r.HeadBranch, r.HeadSHA)
		case err == nil:
			return r, nil
		case !c.now().Before(deadline):
			return ghactions.Run{}, xerrors.Wrapf(errRunNotFound, "run %d: %v", id, err)
		}
		c.sleep(c.poll)
	}
}

// waitRun は、run が完了するまで待ち、完了した run を返す。
func (c recorder) waitRun(r ghactions.Run) (ghactions.Run, error) {
	deadline := c.now().Add(c.wait)
	for {
		var got ghactions.Run
		if err := c.api.One("/actions/runs/"+strconv.FormatInt(r.ID, 10), &got); err != nil {
			return ghactions.Run{}, err
		}
		if got.ID != r.ID {
			return ghactions.Run{}, xerrors.Wrapf(ghactions.ErrAPI, "run %d の応答の id が %d です", r.ID, got.ID)
		}
		if got.Status == "completed" {
			log.Printf("✅ run %d が完了しました（%s）", got.ID, got.Conclusion)

			return got, nil
		}
		if !c.now().Before(deadline) {
			return ghactions.Run{}, xerrors.Wrapf(errRunTimeout, "run %d（status %s）", r.ID, got.Status)
		}
		c.sleep(c.poll)
	}
}

// createFormat は、作れなかったディレクトリを添える形。
const createFormat = "%s の作成"

// pathErrFormat は、読めないか書けないパスと、その理由を添える形。
const pathErrFormat = "%s: %v"

// artifactPrefix は、artifact を名指す理由の頭。
const artifactPrefix = "artifact "

func runRef(workflow string, r ghactions.Run) releaserecord.Run {
	return releaserecord.Run{
		Workflow: workflow, ID: r.ID, Attempt: r.RunAttempt, Event: r.Event, Branch: r.HeadBranch, SHA: r.HeadSHA, Status: r.Status,
	}
}

// jobRow は、job の一覧の1行のうち読む欄。
type jobRow struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	RunAttempt int    `json:"run_attempt"`
	RunID      int64  `json:"run_id"`
}

// jobsPage は、job の一覧の1頁。
type jobsPage struct {
	TotalCount *int      `json:"total_count"`
	Jobs       *[]jobRow `json:"jobs"`
}

// jobs は、run の attempt の job の一覧を、すべての頁を読んで返す。件数が total_count と合わない、記録の欠けた行、
// attempt の違う行は読めない誤り。
func (c recorder) jobs(r ghactions.Run) ([]releaserecord.Job, error) {
	path := fmt.Sprintf("/actions/runs/%d/attempts/%d/jobs?per_page=100", r.ID, r.RunAttempt)
	idBase := ""
	var out []releaserecord.Job
	total := -1
	seen := map[string]bool{}
	for u := c.api.Base + path; u != ""; {
		if seen[u] {
			return nil, xerrors.Wrapf(ghactions.ErrAPI, "%s の次の頁が繰り返します", path)
		}
		seen[u] = true
		var p jobsPage
		next, err := c.api.Page(u, &p)
		if err != nil {
			return nil, err
		}
		js, err := p.jobs(path, r, total)
		if err != nil {
			return nil, err
		}
		total = *p.TotalCount
		out = append(out, js...)
		if idBase, err = c.nextJobsPage(path, next, idBase); err != nil {
			return nil, err
		}
		u = next
	}
	if total != len(out) {
		return nil, xerrors.Wrapf(ghactions.ErrAPI, "%s の job を読み切れません（%d 件のうち %d 件）", path, total, len(out))
	}

	return out, nil
}

// jobs は、run r の job の一覧 path の1頁を読み、job を返す。total は前の頁までの total_count（最初の頁は -1）。形が違う
// 頁、total_count が前の頁と違う頁、記録の欠けた行、run か attempt の違う行は読めない誤り。
func (p jobsPage) jobs(path string, r ghactions.Run, total int) ([]releaserecord.Job, error) {
	if p.TotalCount == nil || p.Jobs == nil || (total >= 0 && *p.TotalCount != total) {
		return nil, xerrors.Wrapf(ghactions.ErrAPI, "%s の job の一覧の形が違います", path)
	}
	out := make([]releaserecord.Job, 0, len(*p.Jobs))
	for _, j := range *p.Jobs {
		if j.Name == "" || j.Status == "" || j.RunAttempt != r.RunAttempt || j.RunID != r.ID {
			return nil, xerrors.Wrapf(ghactions.ErrAPI, "%s の job の記録が欠けているか、run か attempt が違います", path)
		}
		conclusion := ""
		if j.Status == "completed" {
			conclusion = j.Conclusion
		}
		out = append(out, releaserecord.Job{Name: j.Name, Conclusion: conclusion})
	}
	return out, nil
}

// nextJobsPage は、job の一覧 path の次の頁の URL next が、最初の頁の URL（repository の ID の形 idBase を含む）に頁の
// 番号だけを足したものであることを確かめ、idBase を返す。next が repository の ID の形なら、idBase をまだ持たないときに
// 読む。next が空なら何もしない。
func (c recorder) nextJobsPage(path, next, idBase string) (string, error) {
	if next == "" {
		return idBase, nil
	}
	if c.api.Root != "" && idBase == "" && strings.HasPrefix(next, c.api.Root+"/repositories/") {
		var err error
		if idBase, err = c.api.IDBase(); err != nil {
			return "", err
		}
	}
	if !samePage(next, c.api.Base+path) && (idBase == "" || !samePage(next, idBase+path)) {
		return "", xerrors.Wrapf(ghactions.ErrAPI, "%s の次の頁の URL を使えません: %s", path, next)
	}
	return idBase, nil
}

// samePage は、u が first と同じ URL の、問いに頁の番号（page）だけを足したものかを返す。問いの並びは問わない。
func samePage(u, first string) bool {
	a, err1 := url.Parse(u)
	b, err2 := url.Parse(first)
	if err1 != nil || err2 != nil || a.Scheme != b.Scheme || a.Host != b.Host || a.Path != b.Path || a.Fragment != "" {
		return false
	}
	q, err := url.ParseQuery(a.RawQuery)
	if err != nil {
		return false
	}
	want, err := url.ParseQuery(b.RawQuery)
	if err != nil {
		return false
	}
	n, err := strconv.Atoi(q.Get("page"))
	if err != nil || n < 2 || len(q["page"]) != 1 {
		return false
	}
	q.Del("page")

	return q.Encode() == want.Encode()
}

// artifact は、run の、名前が `<prefix>-<attempt>` の artifact をちょうど1つ見つけて work の下へ取り出し、中のファイルの
// パスを返す。見つからない・2つ以上・期限切れは、理由を返す（記録の未達に数える）。REST を読めない、
// zip が上限を超える・壊れている、は誤り。
func (c recorder) artifact(r ghactions.Run, prefix, work string) (paths []string, reason string, err error) {
	name := prefix + "-" + strconv.Itoa(r.RunAttempt)
	var list struct {
		TotalCount *int `json:"total_count"`
		Artifacts  *[]struct {
			ID      int64  `json:"id"`
			Name    string `json:"name"`
			Size    int64  `json:"size_in_bytes"`
			Expired bool   `json:"expired"`
		} `json:"artifacts"`
	}
	if err := c.api.One(fmt.Sprintf("/actions/runs/%d/artifacts?per_page=100&name=%s", r.ID, url.QueryEscape(name)), &list); err != nil {
		return nil, "", err
	}
	if list.TotalCount == nil || list.Artifacts == nil || *list.TotalCount != len(*list.Artifacts) {
		return nil, "", xerrors.Wrapf(errArtifact, "%s の一覧の形が違います", name)
	}
	var hits []int
	for i, a := range *list.Artifacts {
		if a.Name == name {
			hits = append(hits, i)
		}
	}
	switch {
	case len(hits) == 0:
		return nil, artifactPrefix + name + " がありません", nil
	case len(hits) > 1:
		return nil, fmt.Sprintf("artifact %s が %d 件あります", name, len(hits)), nil
	}
	a := (*list.Artifacts)[hits[0]]
	if a.Expired {
		return nil, artifactPrefix + name + " は期限切れです", nil
	}
	if a.Size < 1 || a.Size > artifactLimit {
		return nil, "", xerrors.Wrapf(errArtifact, "%s の大きさ %d が上限 %d を超えるか空です", name, a.Size, artifactLimit)
	}
	body, err := c.api.Raw(fmt.Sprintf("/actions/artifacts/%d/zip", a.ID))
	if err != nil {
		return nil, "", err
	}
	paths, err = extract(body, filepath.Join(work, name))

	return paths, "", err
}

// extract は、zip の直下のファイルを、新しく作る dir へ書き、そのパスを辞書順で返す。ディレクトリを含む名前・同じ
// 名前の2つのファイル・上限を超える大きさや件数・壊れた zip・既に在る dir は errArtifact。
func extract(body []byte, dir string) ([]string, error) {
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return nil, xerrors.Wrapf(errArtifact, pathErrFormat, dir, err)
	}
	if len(zr.File) > entryCount {
		return nil, xerrors.Wrapf(errArtifact, "%s: ファイルが %d 件あります（上限 %d）", dir, len(zr.File), entryCount)
	}
	// 既に在るディレクトリへは書かない。書き込みは os.Root を通し、リンクを辿って dir の外へ出ない。
	if err := os.Mkdir(dir, 0o750); err != nil {
		return nil, xerrors.Wrapf(errArtifact, "%s の作成: %v", dir, err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, xerrors.Wrapf(errArtifact, "%s を開けません: %v", dir, err)
	}
	defer func() { _ = root.Close() }()
	var out []string
	seen := map[string]bool{}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		name := path.Base(f.Name)
		if f.Name != name || name == "." || name == ".." || strings.Contains(name, `\`) {
			return nil, xerrors.Wrapf(errArtifact, "%s: 直下でないファイル %q があります", dir, f.Name)
		}
		if seen[name] {
			return nil, xerrors.Wrapf(errArtifact, "%s: 同じ名前のファイル %q が2つあります", dir, name)
		}
		seen[name] = true
		if f.UncompressedSize64 > entryLimit {
			return nil, xerrors.Wrapf(errArtifact, "%s: %s が上限 %d を超えます", dir, f.Name, entryLimit)
		}
		rc, err := f.Open()
		if err != nil {
			return nil, xerrors.Wrapf(errArtifact, "%s: %s: %v", dir, f.Name, err)
		}
		data, err := io.ReadAll(io.LimitReader(rc, entryLimit+1))
		_ = rc.Close()
		if err != nil || len(data) > entryLimit {
			return nil, xerrors.Wrapf(errArtifact, "%s: %s を読めません", dir, f.Name)
		}
		if err := writeNew(root, name, data); err != nil {
			return nil, err
		}
		out = append(out, filepath.Join(dir, name))
	}
	slices.Sort(out)

	return out, nil
}

// unitFiles は、単位の結果の artifact の中の JSON を読む。artifact が無い・中身が0件・読めないファイルは、理由を
// 持つ UnitFile にして記録の未達に数える。
func (c recorder) unitFiles(r ghactions.Run, prefix, work string) ([]releaserecord.UnitFile, error) {
	paths, reason, err := c.artifact(r, prefix, work)
	if err != nil {
		return nil, err
	}
	if reason == "" && len(paths) == 0 {
		reason = artifactPrefix + prefix + " にファイルがありません"
	}
	if reason != "" {
		return []releaserecord.UnitFile{{Source: prefix, Err: reason}}, nil
	}
	out := make([]releaserecord.UnitFile, 0, len(paths))
	for _, p := range paths {
		f := releaserecord.UnitFile{Source: prefix + "/" + filepath.Base(p)}
		units, err := unitresult.Read(p)
		if err != nil {
			f.Err = err.Error()
		}
		f.Units = units
		out = append(out, f)
	}

	return out, nil
}

// driftFiles は、drift の記録の artifact の中の記録を読む。artifact が無い・読めない記録は、理由を持つ DriftFile に
// して記録の未達に数える。
func (c recorder) driftFiles(r ghactions.Run, work string) ([]releaserecord.DriftFile, error) {
	paths, reason, err := c.artifact(r, driftArtifact, work)
	if err != nil {
		return nil, err
	}
	if reason != "" {
		return []releaserecord.DriftFile{{Source: driftArtifact, Err: reason}}, nil
	}
	out := make([]releaserecord.DriftFile, 0, len(paths))
	for _, p := range paths {
		f := releaserecord.DriftFile{Source: driftArtifact + "/" + filepath.Base(p)}
		rec, err := driftrecord.Read(p)
		if err != nil {
			f.Err = err.Error()
		}
		f.Record = rec
		out = append(out, f)
	}

	return out, nil
}

// write は、記録の JSON と表を dir へ書く。未達なら書いたうえで errUnmet を返す。達成なら、ノート note の後に表を
// 連ねた Release の本文も書く。
func (c recorder) write(rec releaserecord.Record, note string) (recordOut, error) {
	body, err := rec.Marshal()
	if err != nil {
		return recordOut{}, xerrors.Wrap(err, "記録の組み立て")
	}
	if err := os.MkdirAll(c.dir, 0o750); err != nil {
		return recordOut{}, xerrors.Wrapf(err, createFormat, c.dir)
	}
	out := recordOut{SHA: rec.SHA, Record: filepath.Join(c.dir, recordAsset), Body: body}
	table := rec.Table()
	tablePath := filepath.Join(c.dir, tableFile)
	if err := os.WriteFile(out.Record, body, 0o600); err != nil {
		return recordOut{}, xerrors.Wrapf(err, "%s の書き込み", out.Record)
	}
	if err := os.WriteFile(tablePath, []byte(table), 0o600); err != nil {
		return recordOut{}, xerrors.Wrapf(err, "%s の書き込み", tablePath)
	}
	if !rec.Met {
		return recordOut{}, xerrors.Wrapf(errUnmet, "記録: %s・表: %s", out.Record, tablePath)
	}
	log.Printf("✅ 必須の検査の記録は達成です（%s）", out.Record)

	if out.Notes, err = writeNotes(c.dir, note, table); err != nil {
		return recordOut{}, err
	}

	return out, nil
}

// writeNotes は、ノート note の後に空行を1つ置いて記録の表を連ねた Release の本文を、dir の notes.md に書き、その
// パスを返す。
func writeNotes(dir, note, table string) (string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", xerrors.Wrapf(err, "%s を開けません", dir)
	}
	defer func() { _ = root.Close() }()
	if err := root.WriteFile("notes.md", []byte(strings.TrimRight(note, "\n")+"\n\n"+table), 0o600); err != nil {
		return "", xerrors.Wrapf(err, "%s の notes.md の書き込み", dir)
	}

	return filepath.Join(dir, "notes.md"), nil
}

// writeNew は、root の直下に name を新しく作って data を書く。既に在るもの（リンクを含む）には書かない。
func writeNew(root *os.Root, name string, data []byte) error {
	f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return xerrors.Wrapf(errArtifact, "%s の作成: %v", name, err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()

		return xerrors.Wrapf(errArtifact, "%s の書き込み: %v", name, err)
	}

	return f.Close()
}

const (
	apiRoot = "https://api.github.com"
	// recordBudget は、記録の作成の全体の上限。REST の要求はこの時刻を過ぎて送らない。
	recordBudget = 3 * time.Hour
	apiTimeout   = 60 * time.Second
)

// hostRecord は、ホストの gh の認証で recorder を組み立てて記録を作る。git の origin と gh の対象が同じリポジトリで
// あることを確かめてから、REST と gh の操作をそのリポジトリへ向ける。
func hostRecord(decl branchdecl.Branches, base, next string) (recordOut, error) {
	repo, err := resolveRepo(output)
	if err != nil {
		return recordOut{}, err
	}
	token, err := output("gh", "auth", "token")
	if err != nil {
		return recordOut{}, xerrors.Wrapf(errToken, "%v", err)
	}
	g := ghactions.HTTPGetter{
		Client: &http.Client{Timeout: apiTimeout}, Token: strings.TrimSpace(token), Deadline: time.Now().Add(recordBudget), MaxBody: artifactLimit,
	}
	c := recorder{
		api: ghactions.NewAPI(g, apiRoot, repo), run: run, out: output, now: time.Now, sleep: time.Sleep,
		tree: hostTree, repo: repo, dir: filepath.Join(recordDir, next),
		poll: 30 * time.Second, find: 10 * time.Minute, wait: 90 * time.Minute,
	}

	return c.record(decl, base, next)
}

// githubRemote は、origin の URL から GitHub の `<owner>/<repo>` を読む。
var githubRemote = regexp.MustCompile(`^(?:https://github\.com/|git@github\.com:|ssh://git@github\.com/)([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+?)(?:\.git)?/?$`)

// resolveRepo は、git の origin（fetch と push のすべての URL）と gh の対象（GH_REPO の上書きを含む）が同じ GitHub の
// リポジトリであることを確かめ、その `<owner>/<repo>` を返す。違えば、タグを push する先と証跡を集める先が分かれる
// ので errRepo。
func resolveRepo(out func(name string, args ...string) (string, error)) (string, error) {
	gh, err := out("gh", "repo", "view", "--json", "nameWithOwner", "--jq", ".nameWithOwner")
	if err != nil {
		return "", err
	}
	repo := strings.TrimSpace(gh)
	for _, args := range [][]string{{"remote", "get-url", "--all", "origin"}, {"remote", "get-url", "--push", "--all", "origin"}} {
		urls, err := out("git", args...)
		if err != nil {
			return "", err
		}
		lines := strings.Fields(urls)
		if len(lines) == 0 {
			return "", xerrors.Wrapf(errRepo, "git %s が URL を返しません", strings.Join(args, " "))
		}
		for _, u := range lines {
			m := githubRemote.FindStringSubmatch(u)
			if m == nil {
				return "", xerrors.Wrapf(errRepo, "origin の %q は GitHub のリポジトリの URL ではありません", u)
			}
			if !strings.EqualFold(m[1], repo) {
				return "", xerrors.Wrapf(errRepo, "origin %s・gh %s", m[1], repo)
			}
		}
	}

	return repo, nil
}

// hostTree は、commit sha の追跡された木を `git archive` で dir へ取り出し、取り出したファイルの path と中身が
// `git ls-tree` の通常のファイル（mode 100644・100755）と過不足なく一致することを確かめる。export-ignore や
// export-subst で取り出しが木と違えば errTree（宣言や root の .tf が欠けると、対象が黙って減る）。
func hostTree(sha, dir string) (fs.FS, error) {
	if err := os.MkdirAll(filepath.Dir(dir), 0o750); err != nil {
		return nil, xerrors.Wrapf(errTree, pathErrFormat, dir, err)
	}
	tarPath := dir + ".tar"
	if err := run(step{name: "git", args: []string{"archive", "--format=tar", "-o", tarPath, sha}}); err != nil {
		return nil, xerrors.Wrapf(errTree, "%v", err)
	}
	f, err := os.Open(filepath.Clean(tarPath))
	if err != nil {
		return nil, xerrors.Wrapf(errTree, "%v", err)
	}
	defer func() { _ = f.Close() }()
	got, err := untar(f, dir)
	if err != nil {
		return nil, err
	}
	listing, err := output("git", "ls-tree", "-r", "-z", "--full-tree", sha)
	if err != nil {
		return nil, xerrors.Wrapf(errTree, "%v", err)
	}
	want, err := treeBlobs(listing)
	if err != nil {
		return nil, err
	}
	if err := sameBlobs(want, got); err != nil {
		return nil, err
	}

	return os.DirFS(dir), nil
}

// treeBlobs は、`git ls-tree -r -z` の出力から、通常のファイルの path ごとの object の名前を返す。リンクと submodule は
// 数えない（untar も書かない）。
func treeBlobs(listing string) (map[string]string, error) {
	out := map[string]string{}
	for entry := range strings.SplitSeq(strings.TrimSuffix(listing, "\x00"), "\x00") {
		if entry == "" {
			continue
		}
		meta, name, ok := strings.Cut(entry, "\t")
		fields := strings.Fields(meta)
		if !ok || len(fields) != 3 {
			return nil, xerrors.Wrapf(errTree, "git ls-tree の行 %q を読めません", entry)
		}
		if fields[1] == "blob" && (fields[0] == "100644" || fields[0] == "100755") {
			out[name] = fields[2]
		}
	}
	if len(out) == 0 {
		return nil, xerrors.Wrap(errTree, "git ls-tree が通常のファイルを1つも返しません")
	}

	return out, nil
}

// sameBlobs は、取り出したファイルの path と中身の object の名前が、木のものと過不足なく一致することを確かめる。
func sameBlobs(want, got map[string]string) error {
	var diff []string
	for name, oid := range want {
		switch g, ok := got[name]; {
		case !ok:
			diff = append(diff, name+" が取り出されていません")
		case g != oid:
			diff = append(diff, name+" の中身が木と違います")
		}
	}
	for name := range got {
		if _, ok := want[name]; !ok {
			diff = append(diff, name+" は木にありません")
		}
	}
	if len(diff) > 0 {
		slices.Sort(diff)

		return xerrors.Wrapf(errTree, "取り出した木が commit の木と違います: %s", strings.Join(diff, "、"))
	}

	return nil
}

// blobName は、data の git の blob としての object の名前（SHA-1）を返す。
func blobName(data []byte) string {
	h := sha1.New() //nolint:gosec // git の object の名前の算出であって、暗号の用途ではない
	_, _ = fmt.Fprintf(h, "blob %d\x00", len(data))
	_, _ = h.Write(data)

	return hex.EncodeToString(h.Sum(nil))
}

// untar は、tar の通常のファイルとディレクトリを、新しく作る dir へ書き、書いたファイルの path ごとの blob の名前を
// 返す。リンクは書かない。dir の外を指す名前・同じ path の2つのファイル・上限を超える大きさは errTree。
func untar(r io.Reader, dir string) (map[string]string, error) {
	if err := os.Mkdir(dir, 0o750); err != nil {
		return nil, xerrors.Wrapf(errTree, "%v", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, xerrors.Wrapf(errTree, "%v", err)
	}
	defer func() { _ = root.Close() }()
	out := map[string]string{}
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if xerrors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, xerrors.Wrapf(errTree, "%v", err)
		}
		name := path.Clean(h.Name)
		if name == "." {
			continue
		}
		if !fs.ValidPath(name) {
			return nil, xerrors.Wrapf(errTree, "木の外を指す名前 %q があります", h.Name)
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := root.MkdirAll(name, 0o750); err != nil {
				return nil, xerrors.Wrapf(errTree, "%v", err)
			}
		case tar.TypeReg:
			if h.Size > artifactLimit {
				return nil, xerrors.Wrapf(errTree, "%s が上限 %d を超えます", name, artifactLimit)
			}
			if err := root.MkdirAll(path.Dir(name), 0o750); err != nil {
				return nil, xerrors.Wrapf(errTree, "%v", err)
			}
			data, err := io.ReadAll(io.LimitReader(tr, artifactLimit))
			if err != nil {
				return nil, xerrors.Wrapf(errTree, pathErrFormat, name, err)
			}
			if err := writeNew(root, name, data); err != nil {
				return nil, xerrors.Wrapf(errTree, "%v", err)
			}
			out[name] = blobName(data)
		}
	}
}

// readRecord は、手元に書いた記録を読む。
func readRecord(p string) (releaserecord.Record, error) {
	raw, err := os.ReadFile(filepath.Clean(p))
	if err != nil {
		return releaserecord.Record{}, xerrors.Wrapf(errResumeRecord, pathErrFormat, p, err)
	}

	return parseRecord(p, raw)
}

// parseRecord は、記録の JSON を読む。未知のキーと余分な値は読めない記録とする。p は誤りの文に出すだけ。
func parseRecord(p string, raw []byte) (releaserecord.Record, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var rec releaserecord.Record
	if err := dec.Decode(&rec); err != nil {
		return releaserecord.Record{}, xerrors.Wrapf(errResumeRecord, pathErrFormat, p, err)
	}
	if _, err := dec.Token(); !xerrors.Is(err, io.EOF) {
		return releaserecord.Record{}, xerrors.Wrapf(errResumeRecord, "%s: 記録の後に余分な値があります", p)
	}

	return rec, nil
}
