package main

import (
	"context"
	"crypto/sha1" //nolint:gosec // git の object の名前の算出に使う
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"scripts/lib/branchdecl"
	"scripts/lib/gitenv"
	"scripts/lib/gittree"
	"scripts/lib/workdir"
	"scripts/lib/xerrors"
)

const (
	cmdTimeout = 5 * time.Minute
)

// missingMarks は、互換の入口（read・contract）を持たない受付の道具が出す文。入口を持たない道具は、subcommand を見る前に
// GitHub の入力を検めて落ちるか、subcommand を知らないと言う。入口を持たない先頭を、読めない木と分けて名指す。
var missingMarks = []string{"GH_TOKEN がありません", `subcommand "read" を知りません`, `subcommand "contract" を知りません`}

// lacksEntry は、道具の出力 out が、入口を持たない道具のものかを返します。
func lacksEntry(out string) bool {
	for _, m := range missingMarks {
		if strings.Contains(out, m) {
			return true
		}
	}
	return false
}

// tools は、先頭の scripts から build する受付の道具の名前。repo-settings は、出所の検査（ADR-0603 決定31）が探す線の
// 検証の形を contract で出す。
var tools = []string{toolEgress, toolOrder, toolLock, toolSettings}

// 受付の道具の名前。
const (
	toolEgress   = "promotion-egress"
	toolOrder    = "promotion-order"
	toolLock     = "promotion-lock"
	toolSettings = "repo-settings"
	// groupRelease と groupRepo は、受付の道具の区分の置き場の頭。
	groupRelease = "release/"
	groupRepo    = "repo/"
)

// toolDirs は、道具ごとの package の置き場の候補（scripts からの相対）。デプロイブランチの先頭は、区分へ分ける前の scripts を
// 持ちうる。
var toolDirs = map[string][]string{
	toolEgress:   {groupRelease + toolEgress, toolEgress},
	toolOrder:    {groupRelease + toolOrder, toolOrder},
	toolLock:     {groupRelease + toolLock, toolLock},
	toolSettings: {groupRepo + toolSettings, toolSettings},
}

var errNoToolDir = xerrors.New("道具の package が scripts の木にありません")

// toolDir は、src の scripts の木で、道具 name の package の置き場（scripts からの相対）を返します。
func toolDir(src, name string) (string, error) {
	for _, dir := range toolDirs[name] {
		if fi, err := os.Stat(filepath.Join(src, "scripts", filepath.FromSlash(dir))); err == nil && fi.IsDir() {
			return dir, nil
		}
	}
	return "", xerrors.Wrapf(errNoToolDir, "%s（候補 %s）", name, strings.Join(toolDirs[name], "・"))
}

var (
	errGit   = xerrors.New("git の出力を読めません")
	errDecl  = xerrors.New("デプロイブランチの宣言を読めません")
	errEmpty = xerrors.New("照らすデプロイブランチが0件です")
)

// deps は、check が外へ出る継ぎ目。テストが差し替える。
type deps struct {
	// git は、dir で git を起動し、標準出力を返す。
	git func(dir string, args ...string) ([]byte, error)
	// build は、src の scripts のモジュールから、道具 pkg（tools の1つ）を out へ build する。
	build func(src, pkg, out string) error
	// exec は、cwd で bin を起動し、標準出力と標準エラーをまとめた出力と終了コードを返す。起動できなければ err。
	exec func(bin, cwd string, env []string, args ...string) (string, int, error)
}

func realDeps() deps {
	return deps{git: realGit, build: realBuild, exec: realExec}
}

func realGit(dir string, args ...string) ([]byte, error) {
	env, err := gitenv.Env(os.Environ())
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), cmdTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...) //nolint:gosec // 引数はこのパッケージが組み立てる。commit と ref は検めてから渡す
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.Output()
	return out, xerrors.Wrap(err, "git "+strings.Join(args, " "))
}

func realBuild(src, pkg, out string) error {
	dir, err := toolDir(src, pkg)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), cmdTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "build", "-o", out, "./"+dir) //nolint:gosec // dir は toolDirs の固定の置き場
	cmd.Dir = filepath.Join(src, "scripts")
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=readonly")
	if b, err := cmd.CombinedOutput(); err != nil {
		return xerrors.Wrapf(err, "go build %s: %s", pkg, lastLines(string(b), 5))
	}
	return nil
}

func realExec(bin, cwd string, env []string, args ...string) (string, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), cmdTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...) //nolint:gosec // bin はこの道具が build したもの
	cmd.Dir = cwd
	cmd.Env = append(os.Environ(), env...)
	b, err := cmd.CombinedOutput()
	var ee *exec.ExitError
	if xerrors.As(err, &ee) {
		return string(b), ee.ExitCode(), nil
	}
	return string(b), 0, err
}

// target は、照らすデプロイブランチ1つ。
type target struct {
	branch, env, tip, scripts string
}

// verdict は、target 1つの結果。reasons が空なら ok。
type verdict struct {
	target
	reasons []string
}

// check は、base と merge の宣言から対象を決め、各先頭の受付の道具を build して merge の木に当て、記録の本文を返します。
func check(d deps, dir, tmp, base, merge string) (string, error) {
	targets, err := targetsOf(d, dir, tmp, base, merge)
	if err != nil {
		return "", err
	}
	work, cleanup, err := workdir.Temp(tmp, "promotion-compat-")
	if err != nil {
		return "", xerrors.Wrap(errUsage, err.Error())
	}
	defer cleanup()
	built := map[string]builtTools{}
	var vs []verdict
	for _, t := range targets {
		bt, ok := built[t.scripts]
		if !ok {
			bt = buildTools(d, dir, work, t)
			built[t.scripts] = bt
		}
		vs = append(vs, judge(d, dir, work, merge, t, bt))
	}
	return report(targets, vs, len(built))
}

// targetsOf は、base の宣言で env を持つデプロイブランチを、宣言の順に対象として返します。merge の宣言とその集合が違えば、
// 0件なら、先頭か scripts の木を読めなければ誤り。
func targetsOf(d deps, dir, tmp, base, merge string) ([]target, error) {
	bd, err := declAt(d, dir, tmp, base)
	if err != nil {
		return nil, err
	}
	md, err := declAt(d, dir, tmp, merge)
	if err != nil {
		return nil, err
	}
	want, got := envBranches(bd), envBranches(md)
	if !slices.Equal(sortedKeys(want), sortedKeys(got)) {
		return nil, xerrors.Wrapf(errCompat, "env を持つデプロイブランチの集合が、base の宣言 %v と merge の木の宣言 %v で違います。足すか外す変更は、この検査の対象を先に決めてから入れてください", sortedKeys(want), sortedKeys(got))
	}
	if len(want) == 0 {
		return nil, errEmpty
	}
	var out []target
	for _, name := range bd.DeployNames() {
		env, ok := want[name]
		if !ok {
			continue
		}
		tip, err := revParse(d, dir, "refs/remotes/origin/"+name+"^{commit}")
		if err != nil {
			return nil, xerrors.Wrapf(err, "デプロイブランチ %s の先頭（fetch されているか）", name)
		}
		scripts, err := revParse(d, dir, tip+":scripts")
		if err != nil {
			return nil, xerrors.Wrapf(err, "デプロイブランチ %s の先頭 %s の scripts", name, tip)
		}
		out = append(out, target{branch: name, env: env, tip: tip, scripts: scripts})
	}
	return out, nil
}

// declAt は、commit sha の木の branches.json を読みます。
func declAt(d deps, dir, tmp, sha string) (branchdecl.Branches, error) {
	body, err := d.git(dir, "show", sha+":"+branchdecl.File)
	if err != nil {
		return branchdecl.Branches{}, xerrors.Wrapf(errDecl, "%s: %v", sha, err)
	}
	f, err := os.CreateTemp(tmp, "branches-*.json")
	if err != nil {
		return branchdecl.Branches{}, xerrors.Wrap(errUsage, err.Error())
	}
	defer func() { _ = os.Remove(f.Name()) }()
	if _, err := f.Write(body); err != nil {
		_ = f.Close()
		return branchdecl.Branches{}, xerrors.Wrap(errUsage, err.Error())
	}
	if err := f.Close(); err != nil {
		return branchdecl.Branches{}, xerrors.Wrap(errUsage, err.Error())
	}
	b, err := branchdecl.Read(f.Name())
	if err != nil {
		return branchdecl.Branches{}, xerrors.Join(xerrors.Wrapf(errDecl, "%s", sha), err)
	}
	return b, nil
}

// envBranches は、env を持つデプロイブランチの名前 → env。
func envBranches(b branchdecl.Branches) map[string]string {
	out := map[string]string{}
	for _, name := range b.DeployNames() {
		if d, ok := b.DeployForBranch(name); ok && d.Env != "" {
			out[name] = d.Env
		}
	}
	return out
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func revParse(d deps, dir, rev string) (string, error) {
	b, err := d.git(dir, "rev-parse", "--verify", "--end-of-options", rev)
	if err != nil {
		return "", xerrors.Wrapf(errGit, "%s: %v", rev, err)
	}
	sha := strings.TrimSpace(string(b))
	if !fullSHA.MatchString(sha) {
		return "", xerrors.Wrapf(errGit, "%s の SHA を読めません: %q", rev, sha)
	}
	return sha, nil
}

// builtTools は、scripts の木1つから build した道具の置き場と、build の誤り（あれば、その木を共有する対象すべての理由になる）。
type builtTools struct {
	bins map[string]string
	err  error
}

// buildTools は、t の scripts の木を取り出し、tools を build します。build をまとめる鍵（scripts の木）と build の入力を
// 同じにするため、commit ではなく scripts の木の object から取り出し、取り出した中身がその木と一致することを確かめる。
func buildTools(d deps, dir, work string, t target) builtTools {
	src := filepath.Join(work, "src-"+t.scripts)
	if err := extractTree(d, dir, t.scripts, filepath.Join(src, "scripts")); err != nil {
		return builtTools{err: err}
	}
	bins := map[string]string{}
	for _, pkg := range tools {
		out := filepath.Join(work, "bin-"+t.scripts, pkg)
		if err := d.build(src, pkg, out); err != nil {
			return builtTools{err: xerrors.Wrapf(err, "先頭 %s の %s を build できません", t.tip, pkg)}
		}
		bins[pkg] = out
	}
	return builtTools{bins: bins}
}

// extractTree は、木の object tree を git archive で out へ取り出し、中身が木の blob と path・mode・ハッシュで過不足なく
// 一致することを確かめます（木の中の .gitattributes の export-ignore・export-subst は、archive を木と違えさせる）。
func extractTree(d deps, dir, tree, out string) error {
	data, err := d.git(dir, "archive", "--format=tar", tree)
	if err != nil {
		return xerrors.Wrapf(errGit, "git archive %s: %v", tree, err)
	}
	if err := gittree.Untar(data, out); err != nil {
		return xerrors.Wrapf(err, "%s", tree)
	}
	raw, err := d.git(dir, "ls-tree", "-r", "-z", "--full-tree", tree)
	if err != nil {
		return xerrors.Wrapf(errGit, "git ls-tree %s: %v", tree, err)
	}
	want, err := treeBlobs(tree, raw)
	if err != nil {
		return err
	}
	seen := 0
	err = filepath.WalkDir(out, func(p string, e os.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		if err := matchBlob(tree, out, p, e, want); err != nil {
			return err
		}
		seen++
		return nil
	})
	if err != nil {
		return err
	}
	if seen != len(want) {
		return xerrors.Wrapf(errGit, "%s の木の %d 件のうち %d 件しか取り出されていません", tree, len(want), seen)
	}
	return nil
}

// treeBlobs は、木 tree の git ls-tree -r -z の出力 raw を読み、path ごとの mode と blob のハッシュを返します。通常の
// ファイルの blob でない項目があれば errGit です。
func treeBlobs(tree string, raw []byte) (map[string][2]string, error) {
	want := map[string][2]string{}
	for _, rec := range strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00") {
		meta, p, ok := strings.Cut(rec, "\t")
		f := strings.Fields(meta)
		if !ok || len(f) != 3 || f[1] != "blob" || (f[0] != "100644" && f[0] != "100755") {
			return nil, xerrors.Wrapf(errGit, "%s の木の項目 %q を data として読めません", tree, rec)
		}
		want[p] = [2]string{f[0], f[2]}
	}
	return want, nil
}

// matchBlob は、out の下へ取り出したファイル p が、木 tree の blob の一覧 want に在り、mode とハッシュが一致することを
// 確かめます。一致しなければ errGit です。
func matchBlob(tree, out, p string, e os.DirEntry, want map[string][2]string) error {
	rel, err := filepath.Rel(out, p)
	if err != nil {
		return err
	}
	w, ok := want[filepath.ToSlash(rel)]
	if !ok || !e.Type().IsRegular() {
		return xerrors.Wrapf(errGit, "%s の木に無い %s が取り出されました", tree, rel)
	}
	info, err := e.Info()
	if err != nil {
		return err
	}
	mode := "100644"
	if info.Mode().Perm()&0o100 != 0 {
		mode = "100755"
	}
	body, err := os.ReadFile(p) //nolint:gosec // 取り出した一時ディレクトリの中
	if err != nil {
		return err
	}
	if mode != w[0] || blobHash(body) != w[1] {
		return xerrors.Wrapf(errGit, "%s の %s が木の blob と一致しません", tree, rel)
	}
	return nil
}

// blobHash は、body を git の blob として持つときの SHA-1 の object の名前を返します。
func blobHash(body []byte) string {
	h := sha1.New() //nolint:gosec // git の object の名前の算出であって、暗号の用途ではない
	fmt.Fprintf(h, "blob %d\x00", len(body))
	h.Write(body)
	return hex.EncodeToString(h.Sum(nil))
}

// extract は、commit sha の paths を git archive で out へ取り出します。
func extract(d deps, dir, sha, out string, paths ...string) error {
	data, err := d.git(dir, append([]string{"archive", "--format=tar", sha, "--"}, paths...)...)
	if err != nil {
		return xerrors.Wrapf(errGit, "git archive %s %v: %v", sha, paths, err)
	}
	return xerrors.Wrapf(gittree.Untar(data, out), "%s %v", sha, paths)
}

// judge は、target 1つについて、read・contract・make の入口を照らします。
func judge(d deps, dir, work, merge string, t target, bt builtTools) verdict {
	v := verdict{target: t}
	if bt.err != nil {
		v.reasons = append(v.reasons, bt.err.Error())
		return v
	}
	v.reasons = append(v.reasons, readReasons(d, dir, work, merge, t, bt.bins[toolEgress])...)
	tipDir := filepath.Join(work, "tip-"+t.tip)
	if _, err := os.Stat(tipDir); err != nil {
		if err := extract(d, dir, t.tip, tipDir, branchdecl.File, "Makefile", ".makefiles"); err != nil {
			v.reasons = append(v.reasons, err.Error())
			return v
		}
	}
	wf := workflowsAt(d, dir, merge)
	v.reasons = append(v.reasons, contractReasons(d, tipDir, bt.bins, wf)...)
	v.reasons = append(v.reasons, makeReasons(tipDir, t.env, wf)...)
	return v
}

// readReasons は、先頭の promotion-egress read を、その先頭の木と merge の木に当てます。
func readReasons(d deps, dir, work, merge string, t target, bin string) []string {
	out, code, err := d.exec(bin, dir, []string{"RUNNER_TEMP=" + work}, "read", "--env", t.env, "--base-sha", t.tip, "--head-sha", merge)
	switch {
	case err != nil:
		return []string{fmt.Sprintf("promotion-egress を起動できません: %v", err)}
	case code == 0:
		return nil
	case lacksEntry(out):
		return []string{"先頭の promotion-egress が read の入口を持ちません。先に受付の読み取りの入口を、このデプロイブランチへ昇格してください"}
	default:
		return []string{"先頭の promotion-egress read が merge の木を読めません: " + lastLines(out, 3)}
	}
}

// report は、対象ごとの行と集計の行を組み立てます。結果が対象（base の宣言から決めたもの）とちょうど1件ずつ対応しないか、
// 対象が0件か、fail が1つでも在れば成功で返さない。
func report(targets []target, vs []verdict, builds int) (string, error) {
	var sb strings.Builder
	failed := 0
	got := map[string]int{}
	for _, v := range vs {
		got[v.branch]++
		mark := "ok"
		if len(v.reasons) > 0 {
			mark = "fail"
			failed++
		}
		fmt.Fprintf(&sb, "promotion-compat: %s %s %s %s %s\n", v.branch, v.env, v.tip, v.scripts, mark)
		for _, r := range v.reasons {
			fmt.Fprintf(&sb, "❌ %s: %s\n", v.branch, r)
		}
	}
	fmt.Fprintf(&sb, "promotion-compat: targets %d read %d builds %d failed %d\n", len(targets), len(vs), builds, failed)
	if len(targets) == 0 {
		return sb.String(), errEmpty
	}
	for _, t := range targets {
		if got[t.branch] != 1 {
			return sb.String(), xerrors.Wrapf(errCompat, "対象 %s の結果が %d 件です（1件を期待）", t.branch, got[t.branch])
		}
	}
	if len(vs) != len(targets) {
		return sb.String(), xerrors.Wrapf(errCompat, "結果 %d 件が対象 %d 件と合いません", len(vs), len(targets))
	}
	if failed > 0 {
		return sb.String(), xerrors.Wrapf(errCompat, "%d 件のデプロイブランチ", failed)
	}
	return sb.String(), nil
}

// lastLines は、s の空でない最後の n 行を ` / ` でつないで返します。
func lastLines(s string, n int) string {
	var lines []string
	for _, l := range strings.Split(s, "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, strings.TrimSpace(l))
		}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " / ")
}
