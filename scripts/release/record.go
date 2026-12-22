package main

import (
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
)

// recordOut は、記録の作成の結果。タグと Release の段が読む。Notes は、ノートの後に記録の表を連ねた Release の本文。
type recordOut struct {
	SHA    string
	Record string
	Notes  string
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
	// fsys は、固定した commit の木（基点へ合わせた作業ツリー）のリポジトリ直下。
	fsys fs.FS
	// dir は、記録と取り出した結果を書くディレクトリ。
	dir string
	// poll・find・wait は、run の照会の間隔と、run が現れるまでと完了するまでの上限。
	poll time.Duration
	find time.Duration
	wait time.Duration
}

// record は、基点の先頭の commit を固定し、検査と drift を起動して待ち、結果を宣言と突き合わせる。未達なら記録を
// 書いたうえで errUnmet を返す。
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

	raw, err := fs.ReadFile(c.fsys, releasecheckdecl.File)
	if err != nil {
		return recordOut{}, xerrors.Wrapf(err, "%s の読み取り", releasecheckdecl.File)
	}
	checks, err := releasecheckdecl.Parse(raw)
	if err != nil {
		return recordOut{}, err
	}
	targets, err := releaserecord.ReadTargets(c.fsys, checks)
	if err != nil {
		return recordOut{}, err
	}

	defaultBranch, err := c.defaultBranch()
	if err != nil {
		return recordOut{}, err
	}

	since := c.now().Add(-clockSkew)
	if err := c.run(step{name: "gh", args: []string{"workflow", "run", verifyWorkflow, "--ref", base}}); err != nil {
		return recordOut{}, err
	}
	if err := c.run(step{name: "gh", args: []string{"workflow", "run", driftWorkflow, "--ref", defaultBranch}}); err != nil {
		return recordOut{}, err
	}
	log.Printf("🚀 %s（%s）と %s（%s）を起動しました。完了を待ちます", verifyWorkflow, base, driftWorkflow, defaultBranch)

	verify, err := c.findRun(verifyWorkflow, base, sha, since)
	if err != nil {
		return recordOut{}, err
	}
	drift, err := c.findRun(driftWorkflow, defaultBranch, "", since)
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
		files, err := c.unitFiles(verify, name)
		if err != nil {
			return recordOut{}, err
		}
		in.Units = append(in.Units, files...)
	}
	if in.DriftFiles, err = c.driftFiles(drift); err != nil {
		return recordOut{}, err
	}

	return c.write(releaserecord.Judge(in))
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

// findRun は、since の後に workflow_dispatch で branch に起動した run を、ちょうど1つ見つかるまで待つ。sha が空で
// なければ head_sha も照らす。2つ以上あれば、ほかの起動と区別できないので止める。
func (c recorder) findRun(workflow, branch, sha string, since time.Time) (ghactions.Run, error) {
	q := url.Values{}
	q.Set("event", releaserecord.Event)
	q.Set("branch", branch)
	q.Set("created", ">="+since.UTC().Format(time.RFC3339))
	deadline := c.now().Add(c.find)
	for {
		runs, err := ghactions.Runs(c.api, workflow, q)
		if err != nil {
			return ghactions.Run{}, err
		}
		var hit []ghactions.Run
		for _, r := range runs {
			if r.Event == releaserecord.Event && r.HeadBranch == branch && (sha == "" || r.HeadSHA == sha) {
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
		} `json:"jobs"`
	}
	path := fmt.Sprintf("/actions/runs/%d/attempts/%d/jobs?per_page=100", r.ID, r.RunAttempt)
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
			if j.Name == "" || j.Status == "" || j.RunAttempt != r.RunAttempt {
				return nil, xerrors.Wrapf(ghactions.ErrAPI, "%s の job の記録が欠けているか attempt が違います", path)
			}
			conclusion := ""
			if j.Status == "completed" {
				conclusion = j.Conclusion
			}
			out = append(out, releaserecord.Job{Name: j.Name, Conclusion: conclusion})
		}
		if next != "" && !strings.HasPrefix(next, c.api.Base+"/actions/runs/") && (c.api.Root == "" || !strings.HasPrefix(next, c.api.Root+"/repositories/")) {
			return nil, xerrors.Wrapf(ghactions.ErrAPI, "%s の次の頁の URL を使えません: %s", path, next)
		}
		u = next
	}
	if total != len(out) {
		return nil, xerrors.Wrapf(ghactions.ErrAPI, "%s の job を読み切れません（%d 件のうち %d 件）", path, total, len(out))
	}

	return out, nil
}

// artifact は、run の、名前が `<prefix>-<attempt>` の artifact をちょうど1つ見つけて取り出し、中のファイルの
// パスを返す。見つからない・2つ以上・期限切れは、found を偽にして理由を返す（記録の未達に数える）。REST を読めない、
// zip が上限を超える・壊れている、は誤り。
func (c recorder) artifact(r ghactions.Run, prefix string) (paths []string, reason string, err error) {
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
	paths, err = extract(body, filepath.Join(c.dir, "artifacts", name))

	return paths, "", err
}

// extract は、zip の直下のファイルを dir へ書き、そのパスを辞書順で返す。ディレクトリを含む名前・上限を超える
// 大きさや件数・壊れた zip は errArtifact。
func extract(body []byte, dir string) ([]string, error) {
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return nil, xerrors.Wrapf(errArtifact, "%s: %v", dir, err)
	}
	if len(zr.File) > entryCount {
		return nil, xerrors.Wrapf(errArtifact, "%s: ファイルが %d 件あります（上限 %d）", dir, len(zr.File), entryCount)
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, xerrors.Wrapf(err, "%s の作成", dir)
	}
	var out []string
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		name := path.Base(f.Name)
		if f.Name != name || name == "." || name == ".." || strings.Contains(name, `\`) {
			return nil, xerrors.Wrapf(errArtifact, "%s: 直下でないファイル %q があります", dir, f.Name)
		}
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
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0o600); err != nil {
			return nil, xerrors.Wrapf(err, "%s の書き込み", p)
		}
		out = append(out, p)
	}
	slices.Sort(out)

	return out, nil
}

// unitFiles は、単位の結果の artifact の中の JSON を読む。artifact が無い・中身が0件・読めないファイルは、理由を
// 持つ UnitFile にして記録の未達に数える。
func (c recorder) unitFiles(r ghactions.Run, prefix string) ([]releaserecord.UnitFile, error) {
	paths, reason, err := c.artifact(r, prefix)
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
func (c recorder) driftFiles(r ghactions.Run) ([]releaserecord.DriftFile, error) {
	paths, reason, err := c.artifact(r, driftArtifact)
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

// write は、記録の JSON と表を dir へ書く。未達なら書いたうえで errUnmet を返す。
func (c recorder) write(rec releaserecord.Record) (recordOut, error) {
	body, err := rec.Marshal()
	if err != nil {
		return recordOut{}, xerrors.Wrap(err, "記録の組み立て")
	}
	if err := os.MkdirAll(c.dir, 0o750); err != nil {
		return recordOut{}, xerrors.Wrapf(err, "%s の作成", c.dir)
	}
	out := recordOut{SHA: rec.SHA, Record: filepath.Join(c.dir, recordAsset)}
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

	notes, err := c.writeNotes(rec.Release, table)
	if err != nil {
		return recordOut{}, err
	}
	out.Notes = notes

	return out, nil
}

// writeNotes は、版 next のリリースノートの後に空行を1つ置いて記録の表を連ねた Release の本文を、記録の隣に書く。
func (c recorder) writeNotes(next, table string) (string, error) {
	body, err := fs.ReadFile(c.fsys, notePath(next))
	if err != nil {
		return "", xerrors.Wrapf(err, "%s の読み取り", notePath(next))
	}
	p := filepath.Join(c.dir, "notes.md")
	if err := os.WriteFile(p, []byte(strings.TrimRight(string(body), "\n")+"\n\n"+table), 0o600); err != nil {
		return "", xerrors.Wrapf(err, "%s の書き込み", p)
	}

	return p, nil
}

const (
	apiRoot = "https://api.github.com"
	// recordBudget は、記録の作成の全体の上限。REST の要求はこの時刻を過ぎて送らない。
	recordBudget = 3 * time.Hour
	apiTimeout   = 60 * time.Second
)

// hostRecord は、ホストの gh の認証で recorder を組み立てて記録を作る。
func hostRecord(decl branchdecl.Branches, base, next string) (recordOut, error) {
	token, err := output("gh", "auth", "token")
	if err != nil {
		return recordOut{}, err
	}
	repo, err := output("gh", "repo", "view", "--json", "nameWithOwner", "--jq", ".nameWithOwner")
	if err != nil {
		return recordOut{}, err
	}
	g := ghactions.HTTPGetter{Client: &http.Client{Timeout: apiTimeout}, Token: strings.TrimSpace(token), Deadline: time.Now().Add(recordBudget)}
	c := recorder{
		api: ghactions.NewAPI(g, apiRoot, strings.TrimSpace(repo)), run: run, out: output, now: time.Now, sleep: time.Sleep,
		fsys: os.DirFS("."), dir: filepath.Join(recordDir, next),
		poll: 30 * time.Second, find: 10 * time.Minute, wait: 90 * time.Minute,
	}

	return c.record(decl, base, next)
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
