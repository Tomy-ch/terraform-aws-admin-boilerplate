package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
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

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
	"terraform-aws-boilerplate/scripts/lib/driftrecord"
	"terraform-aws-boilerplate/scripts/lib/ghactions"
	"terraform-aws-boilerplate/scripts/lib/releasecheckdecl"
	"terraform-aws-boilerplate/scripts/lib/releaserecord"
	"terraform-aws-boilerplate/scripts/lib/unitresult"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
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
	// clockSkew は、run を起動の時刻で絞るときに、手元と GitHub の時計のずれとして見込む幅。
	clockSkew = 2 * time.Minute
)

// unitArtifacts は、scheduled-verify の run が terraform-gates の job から上げる、単位の結果の artifact の名前の接頭辞。
// 名前は `<接頭辞>-<attempt>`（.github/workflows/terraform-gates.yaml）。
var unitArtifacts = []string{"units-tf-fmt-check", "units-tf-lint", "units-tf-validate-test", "units-tf-policy-plan"}

const driftArtifact = "drift-records"

var (
	errPermission  = xerrors.New("❌ この token ではリポジトリへ書き込めません。workflow の起動と Release の作成には書き込みの権限が要ります")
	errBaseNotTip  = xerrors.New("❌ 基点のブランチの手元の先頭が origin と違います")
	errDeployTrees = xerrors.New("❌ デプロイブランチの先頭の木が、固定した commit の木と違います。6つのデプロイブランチを同じ木に揃えてから打ち直してください（docs/setup/release.md）")
	errRunNotFound = xerrors.New("❌ 起動した run が見つかりません")
	errRunAmbig    = xerrors.New("❌ 起動した run が2つ以上あり、どれを記録に使うかを決められません")
	errRunTimeout  = xerrors.New("❌ run が時間内に完了しませんでした")
	errArtifact    = xerrors.New("❌ artifact を読めません")
	errUnmet       = xerrors.New("❌ 必須の検査の記録が未達です。タグを打たずに止めました")
	errLocked      = xerrors.New("❌ 同じ版の記録を作る別の実行があります。前の実行が異常終了したなら、ロックのファイルを消してから打ち直してください")
	errRepo        = xerrors.New("❌ git の origin と gh の対象のリポジトリが違います")
	errTree        = xerrors.New("❌ 固定した commit の木を取り出せません")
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
// 書いたうえで errUnmet を返す。同じ版の記録を作る実行は、同時に1つに限る。
func (c recorder) record(decl branchdecl.Branches, base, next string) (recordOut, error) {
	unlock, err := lock(c.dir)
	if err != nil {
		return recordOut{}, err
	}
	defer unlock()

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

	// 起動の前に在った run を控え、起動の後に現れた run だけを数える。
	since := c.now().Add(-clockSkew)
	verifySeen, err := c.runIDs(verifyWorkflow, base, since)
	if err != nil {
		return recordOut{}, err
	}
	driftSeen, err := c.runIDs(driftWorkflow, defaultBranch, since)
	if err != nil {
		return recordOut{}, err
	}
	if err := c.run(step{name: "gh", args: []string{"workflow", "run", verifyWorkflow, "--repo", c.repo, "--ref", base}}); err != nil {
		return recordOut{}, err
	}
	if err := c.run(step{name: "gh", args: []string{"workflow", "run", driftWorkflow, "--repo", c.repo, "--ref", defaultBranch}}); err != nil {
		return recordOut{}, err
	}
	log.Printf("🚀 %s（%s）と %s（%s）を起動しました。完了を待ちます", verifyWorkflow, base, driftWorkflow, defaultBranch)

	verify, err := c.findRun(verifyWorkflow, base, sha, since, verifySeen)
	if err != nil {
		return recordOut{}, err
	}
	drift, err := c.findRun(driftWorkflow, defaultBranch, "", since, driftSeen)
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

// lock は、dir の版の記録を作る実行を1つに限る。dir の隣にロックのファイルを排他で作り、解く関数を返す。
func lock(dir string) (func(), error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, xerrors.Wrapf(err, "%s の作成", dir)
	}
	root, err := os.OpenRoot(filepath.Dir(dir))
	if err != nil {
		return nil, xerrors.Wrapf(err, "%s を開けません", filepath.Dir(dir))
	}
	name := filepath.Base(dir) + ".lock"
	f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		_ = root.Close()

		return nil, xerrors.Wrapf(errLocked, "%s: %v", dir+".lock", err)
	}
	_ = f.Close()

	return func() {
		_ = root.Remove(name)
		_ = root.Close()
	}, nil
}

// checkPermission は、token の持ち主がリポジトリへ書き込めることを確かめる。起動と Release の作成の前に止めるための
// 先回りで、起動か作成が拒まれても、それはタグの前に止まる。
func (c recorder) checkPermission() error {
	var repo struct {
		Permissions *struct {
			Push bool `json:"push"`
		} `json:"permissions"`
	}
	if err := c.api.One("", &repo); err != nil {
		return err
	}
	if repo.Permissions == nil || !repo.Permissions.Push {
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

func dispatchQuery(branch string, since time.Time) url.Values {
	q := url.Values{}
	q.Set("event", releaserecord.Event)
	q.Set("branch", branch)
	q.Set("created", ">="+since.UTC().Format(time.RFC3339))

	return q
}

// runIDs は、since の後に workflow_dispatch で branch に起動した run の id を返す。起動の前に控え、ほかの起動の run を
// 除くのに使う。
func (c recorder) runIDs(workflow, branch string, since time.Time) (map[int64]bool, error) {
	runs, err := ghactions.Runs(c.api, workflow, dispatchQuery(branch, since))
	if err != nil {
		return nil, err
	}
	out := map[int64]bool{}
	for _, r := range runs {
		out[r.ID] = true
	}

	return out, nil
}

// findRun は、since の後に workflow_dispatch で branch に起動し、seen（起動の前に在った run）に無い run を、ちょうど
// 1つ見つかるまで待つ。sha が空でなければ head_sha も照らす。2つ以上あれば、同じ時に別の起動があり、どれが自分の
// 起動かを決められないので止める。
func (c recorder) findRun(workflow, branch, sha string, since time.Time, seen map[int64]bool) (ghactions.Run, error) {
	q := dispatchQuery(branch, since)
	deadline := c.now().Add(c.find)
	for {
		runs, err := ghactions.Runs(c.api, workflow, q)
		if err != nil {
			return ghactions.Run{}, err
		}
		var hit []ghactions.Run
		for _, r := range runs {
			if !seen[r.ID] && r.Event == releaserecord.Event && r.HeadBranch == branch && (sha == "" || r.HeadSHA == sha) {
				hit = append(hit, r)
			}
		}
		switch {
		case len(hit) == 1:
			return hit[0], nil
		case len(hit) > 1:
			return ghactions.Run{}, xerrors.Wrapf(errRunAmbig, "%s（%s）: %d 件", workflow, branch, len(hit))
		case !c.now().Before(deadline):
			return ghactions.Run{}, xerrors.Wrapf(errRunNotFound, "%s（%s）", workflow, branch)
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

func runRef(workflow string, r ghactions.Run) releaserecord.Run {
	return releaserecord.Run{
		Workflow: workflow, ID: r.ID, Attempt: r.RunAttempt, Event: r.Event, Branch: r.HeadBranch, SHA: r.HeadSHA, Status: r.Status,
	}
}

// jobs は、run の attempt の job の一覧を、すべての頁を読んで返す。件数が total_count と合わない、記録の欠けた行、
// attempt の違う行は読めない誤り。
func (c recorder) jobs(r ghactions.Run) ([]releaserecord.Job, error) {
	type page struct {
		TotalCount *int `json:"total_count"`
		Jobs       *[]struct {
			Name       string `json:"name"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
			RunAttempt int    `json:"run_attempt"`
			RunID      int64  `json:"run_id"`
		} `json:"jobs"`
	}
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
		var p page
		next, err := c.api.Page(u, &p)
		if err != nil {
			return nil, err
		}
		if p.TotalCount == nil || p.Jobs == nil || (total >= 0 && *p.TotalCount != total) {
			return nil, xerrors.Wrapf(ghactions.ErrAPI, "%s の job の一覧の形が違います", path)
		}
		total = *p.TotalCount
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
		if next != "" && c.api.Root != "" && idBase == "" && strings.HasPrefix(next, c.api.Root+"/repositories/") {
			if idBase, err = c.api.IDBase(); err != nil {
				return nil, err
			}
		}
		if next != "" && !samePage(next, c.api.Base+path) && (idBase == "" || !samePage(next, idBase+path)) {
			return nil, xerrors.Wrapf(ghactions.ErrAPI, "%s の次の頁の URL を使えません: %s", path, next)
		}
		u = next
	}
	if total != len(out) {
		return nil, xerrors.Wrapf(ghactions.ErrAPI, "%s の job を読み切れません（%d 件のうち %d 件）", path, total, len(out))
	}

	return out, nil
}

// samePage は、u が first と同じ問いの、頁の番号だけを足した URL（`<first>&page=<数>`）かを返す。
func samePage(u, first string) bool {
	n, ok := strings.CutPrefix(u, first+"&page=")
	if !ok || n == "" {
		return false
	}
	_, err := strconv.Atoi(n)

	return err == nil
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
		return nil, "artifact " + name + " がありません", nil
	case len(hits) > 1:
		return nil, fmt.Sprintf("artifact %s が %d 件あります", name, len(hits)), nil
	}
	a := (*list.Artifacts)[hits[0]]
	if a.Expired {
		return nil, "artifact " + name + " は期限切れです", nil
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
		return nil, xerrors.Wrapf(errArtifact, "%s: %v", dir, err)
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
		reason = "artifact " + prefix + " にファイルがありません"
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
		return recordOut{}, xerrors.Wrapf(err, "%s の作成", c.dir)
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
		return recordOut{}, err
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

// resolveRepo は、git の origin と gh の対象（GH_REPO の上書きを含む）が同じ GitHub のリポジトリであることを確かめ、
// その `<owner>/<repo>` を返す。違えば、タグを push する先と証跡を集める先が分かれるので errRepo。
func resolveRepo(out func(name string, args ...string) (string, error)) (string, error) {
	remote, err := out("git", "remote", "get-url", "origin")
	if err != nil {
		return "", err
	}
	m := githubRemote.FindStringSubmatch(strings.TrimSpace(remote))
	if m == nil {
		return "", xerrors.Wrapf(errRepo, "origin %q は GitHub のリポジトリの URL ではありません", strings.TrimSpace(remote))
	}
	gh, err := out("gh", "repo", "view", "--json", "nameWithOwner", "--jq", ".nameWithOwner")
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(m[1], strings.TrimSpace(gh)) {
		return "", xerrors.Wrapf(errRepo, "origin %s・gh %s", m[1], strings.TrimSpace(gh))
	}

	return strings.TrimSpace(gh), nil
}

// hostTree は、commit sha の追跡された木を `git archive` で dir へ取り出す。
func hostTree(sha, dir string) (fs.FS, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, xerrors.Wrapf(errTree, "%s: %v", dir, err)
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
	if err := untar(f, dir); err != nil {
		return nil, err
	}

	return os.DirFS(dir), nil
}

// untar は、tar の通常のファイルとディレクトリを dir へ書く。リンクは書かない（記録が読む宣言と Terraform の
// ファイルはリンクでない）。dir の外を指す名前は errTree。
func untar(r io.Reader, dir string) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return xerrors.Wrapf(errTree, "%v", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return xerrors.Wrapf(errTree, "%v", err)
	}
	defer func() { _ = root.Close() }()
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if xerrors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return xerrors.Wrapf(errTree, "%v", err)
		}
		name := path.Clean(h.Name)
		if !fs.ValidPath(name) || name == "." {
			if name == "." {
				continue
			}

			return xerrors.Wrapf(errTree, "木の外を指す名前 %q があります", h.Name)
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := root.MkdirAll(name, 0o750); err != nil {
				return xerrors.Wrapf(errTree, "%v", err)
			}
		case tar.TypeReg:
			if h.Size > artifactLimit {
				return xerrors.Wrapf(errTree, "%s が上限 %d を超えます", name, artifactLimit)
			}
			if err := root.MkdirAll(path.Dir(name), 0o750); err != nil {
				return xerrors.Wrapf(errTree, "%v", err)
			}
			data, err := io.ReadAll(io.LimitReader(tr, artifactLimit))
			if err != nil {
				return xerrors.Wrapf(errTree, "%s: %v", name, err)
			}
			if err := root.WriteFile(name, data, 0o600); err != nil {
				return xerrors.Wrapf(errTree, "%s: %v", name, err)
			}
		}
	}
}

// readRecord は、手元に書いた記録を読む。未知のキーと余分な値は読めない記録とする。
func readRecord(p string) (releaserecord.Record, error) {
	raw, err := os.ReadFile(filepath.Clean(p))
	if err != nil {
		return releaserecord.Record{}, xerrors.Wrapf(errResumeRecord, "%s: %v", p, err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var rec releaserecord.Record
	if err := dec.Decode(&rec); err != nil {
		return releaserecord.Record{}, xerrors.Wrapf(errResumeRecord, "%s: %v", p, err)
	}
	if _, err := dec.Token(); !xerrors.Is(err, io.EOF) {
		return releaserecord.Record{}, xerrors.Wrapf(errResumeRecord, "%s: 記録の後に余分な値があります", p)
	}

	return rec, nil
}
