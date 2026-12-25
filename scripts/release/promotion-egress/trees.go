package main

import (
	"context"
	"crypto/sha1" //nolint:gosec // git の object の名前の算出に使う
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"scripts/lib/cientry"
	"scripts/lib/egressdecl"
	"scripts/lib/egressgate"
	"scripts/lib/gitenv"
	"scripts/lib/gittree"
	"scripts/lib/xerrors"
)

const gitTimeout = 60 * time.Second

// mergeConflict は、`git merge-tree --write-tree` が衝突したときの終了コード。
const mergeConflict = 1

// treePaths は、木から取り出す path。宣言・workflow・CI の入口・Terraform の設定のほかは読まない。木に無い path が在れば
// git archive が失敗する。
var treePaths = []string{egressdecl.File, ".github/workflows", cientry.Makefile, "env", "usecases", "modules"}

var treeSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)

var (
	errTree     = xerrors.New("木を取り出せません")
	errGit      = xerrors.New("git の出力を読めません")
	errRead     = xerrors.New("木の宣言・workflow・CI の入口・Terraform の設定を読めません")
	errNoRoot   = xerrors.New("宣言に env の root がありません")
	errNoRunner = xerrors.New("root の Terraform を実行する job がありません")
	errNoHosts  = xerrors.New("基準の木で、root に要る宛先が0件です")
	errApplyJob = xerrors.New("root の apply の入口を run: で実行する job がただ1つに解けません")
)

// gitFunc は、dir で git を起動し、標準出力を返します。失敗は終了コードを保ったまま返す。テストが差し替える継ぎ目である。
type gitFunc func(dir string, args ...string) ([]byte, error)

// checkout は、木を取り出す元のリポジトリ dir と、そこで git を起動する git と、取り出し先を作る一時ディレクトリ tmp の組。
type checkout struct {
	git      gitFunc
	dir, tmp string
}

type exitCoder interface {
	ExitCode() int
}

// realGit は、外側のリポジトリから切り離した env で git を起動します。
func realGit(dir string, args ...string) ([]byte, error) {
	env, err := gitenv.Env(os.Environ())
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	//nolint:gosec // 引数はこのパッケージの関数が組み立てる。commit は 40 桁の SHA に限り、--end-of-options か -- の前後に置く
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.Output()
	return out, xerrors.Wrap(err, "git "+strings.Join(args, " "))
}

// checkMerge は、手元の git で、tip と head の merge の結果の木が head の木と一致することを確かめます。どちらかの commit の
// object が手元に無ければ errTree、衝突か不一致は errMergeTree。
func checkMerge(git gitFunc, dir, tip, head string) error {
	for _, sha := range []string{tip, head} {
		if _, err := git(dir, "cat-file", "-e", sha+"^{commit}"); err != nil {
			return xerrors.Wrapf(errTree, "commit %s が手元にありません（job を走らせ直してください）: %v", sha, err)
		}
	}
	merged, err := git(dir, "merge-tree", "--write-tree", "--end-of-options", tip, head)
	if err != nil {
		var code exitCoder
		if xerrors.As(err, &code) && code.ExitCode() == mergeConflict {
			return xerrors.Wrapf(errMergeTree, "先頭 %s と %s の merge が衝突します", tip, head)
		}
		return xerrors.Wrap(errGit, err.Error())
	}
	tree, err := git(dir, "rev-parse", "--verify", "--end-of-options", head+"^{tree}")
	if err != nil {
		return xerrors.Wrap(errGit, err.Error())
	}
	mergedTree := strings.TrimSpace(strings.SplitN(string(merged), "\n", 2)[0])
	headTree := strings.TrimSpace(string(tree))
	if !treeSHA.MatchString(mergedTree) || !treeSHA.MatchString(headTree) {
		return xerrors.Wrapf(errGit, "木の SHA を読めません: %q %q", mergedTree, headTree)
	}
	if mergedTree != headTree {
		return xerrors.Wrapf(errMergeTree, "先頭 %s が %s に無い変更を持ちます。線の先頭を運ぶ Pull Request に更新してください", tip, head)
	}
	return nil
}

// extract は、手元の commit sha の treePaths を git archive で取り出し、out へ data として展開します。展開した木が commit の木と
// 一致することを verifyTree で確かめる（.gitattributes の export-ignore・export-subst は、archive を木と違えさせる）。
func extract(git gitFunc, dir, sha, out string) error {
	data, err := git(dir, append([]string{"archive", "--format=tar", sha, "--"}, treePaths...)...)
	if err != nil {
		return xerrors.Wrapf(errTree, "git archive %s: %v", sha, err)
	}
	if err := gittree.Untar(data, out); err != nil {
		return xerrors.Join(xerrors.Wrapf(errTree, "%s", sha), err)
	}
	return verifyTree(git, dir, sha, out)
}

// verifyTree は、out に展開したファイルの集合が、commit sha の treePaths の木（git ls-tree -r）と、path・mode・blob の
// ハッシュで過不足なく一致することを確かめます。blob でない項目（submodule・symlink）を持つ木と、一致しない木は errTree。
func verifyTree(git gitFunc, dir, sha, out string) error {
	raw, err := git(dir, append([]string{"ls-tree", "-r", "-z", "--full-tree", sha, "--"}, treePaths...)...)
	if err != nil {
		return xerrors.Wrapf(errTree, "git ls-tree %s: %v", sha, err)
	}
	want, err := treeBlobs(sha, raw)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(out)
	if err != nil {
		return xerrors.Wrap(errTree, err.Error())
	}
	defer func() { _ = root.Close() }()
	seen := 0
	err = fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if err := matchBlob(root, sha, p, d, want); err != nil {
			return err
		}
		seen++
		return nil
	})
	if err != nil {
		return xerrors.Join(errTree, err)
	}
	if seen != len(want) {
		return xerrors.Wrapf(errTree, "%s の木の %d 件のうち %d 件しか取り出されていません", sha, len(want), seen)
	}
	return nil
}

// treeBlobs は、commit sha の git ls-tree -r -z の出力 raw を読み、path ごとの {mode, ハッシュ} を返します。通常の
// ファイルの blob でない項目があれば errTree です。
func treeBlobs(sha string, raw []byte) (map[string][2]string, error) {
	want := map[string][2]string{}
	for _, rec := range strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00") {
		meta, path, ok := strings.Cut(rec, "\t")
		f := strings.Fields(meta)
		if !ok || len(f) != 3 || f[1] != "blob" || (f[0] != "100644" && f[0] != "100755") {
			return nil, xerrors.Wrapf(errTree, "%s の木の項目 %q を data として読めません", sha, rec)
		}
		want[path] = [2]string{f[0], f[2]}
	}
	return want, nil
}

// matchBlob は、root の下へ取り出したファイル p が、commit sha の blob の一覧 want に在り、mode とハッシュが一致することを
// 確かめます。一致しなければ errTree です。
func matchBlob(root *os.Root, sha, p string, d fs.DirEntry, want map[string][2]string) error {
	w, ok := want[p]
	if !ok || !d.Type().IsRegular() {
		return xerrors.Wrapf(errTree, "%s の木に無い %s が取り出されました", sha, p)
	}
	info, err := d.Info()
	if err != nil {
		return err
	}
	mode := "100644"
	if info.Mode().Perm()&0o100 != 0 {
		mode = "100755"
	}
	body, err := root.ReadFile(p)
	if err != nil {
		return err
	}
	if mode != w[0] || blobHash(body, len(w[1])) != w[1] {
		return xerrors.Wrapf(errTree, "%s の %s が木の blob と一致しません", sha, p)
	}
	return nil
}

// blobHash は、body を git の blob として持つときの object の名前を返します。size はリポジトリの object の名前の桁数
// （SHA-1 は 40、SHA-256 は 64）。
func blobHash(body []byte, size int) string {
	header := fmt.Sprintf("blob %d\x00", len(body))
	if size == sha256.Size*2 {
		h := sha256.New()
		h.Write([]byte(header))
		h.Write(body)
		return hex.EncodeToString(h.Sum(nil))
	}
	h := sha1.New() //nolint:gosec // git の object の名前の算出であって、暗号の用途ではない
	h.Write([]byte(header))
	h.Write(body)
	return hex.EncodeToString(h.Sum(nil))
}

// readTree は、取り出した木 dir から、env の2つの root の判定の材料を読みます。base は基準の木か（要る宛先と配線も読む）。
func readTree(dir, env string, base bool) (treeFacts, error) {
	side := "head の木"
	if base {
		side = "基準の木"
	}
	d, err := egressdecl.Read(dir)
	if err != nil {
		return treeFacts{}, xerrors.Join(xerrors.Wrap(errRead, side), err)
	}
	jobs, err := egressdecl.CIJobs(dir)
	if err != nil {
		return treeFacts{}, xerrors.Join(xerrors.Wrap(errRead, side), err)
	}
	runners, err := d.Runners(dir)
	if err != nil {
		return treeFacts{}, xerrors.Join(xerrors.Wrap(errRead, side), err)
	}
	f := treeFacts{roots: map[cientry.Root]rootFacts{}, allowed: map[string]allowance{}}
	for _, k := range rootKinds {
		rd := k.Dir(env)
		if !slices.Contains(d.Roots(), rd) {
			return treeFacts{}, xerrors.Wrapf(errNoRoot, "%s: %s（%s）", side, rd, egressdecl.File)
		}
		rs := runners[rd]
		if len(rs) == 0 {
			return treeFacts{}, xerrors.Wrapf(errNoRunner, "%s: %s", side, rd)
		}
		for _, job := range rs {
			hosts, audit, err := d.Allowed(job)
			if err != nil {
				return treeFacts{}, xerrors.Join(xerrors.Wrap(errRead, side), err)
			}
			f.allowed[job] = allowance{hosts: hosts, audit: audit}
		}
		aj, err := applyJobOf(jobs, rd)
		if err != nil {
			return treeFacts{}, xerrors.Wrap(err, side)
		}
		r := rootFacts{dir: rd, runners: rs, apply: aj}
		if base {
			if r.required, err = requiredHosts(d, dir, rd); err != nil {
				return treeFacts{}, xerrors.Wrap(err, side)
			}
		}
		f.roots[k] = r
	}
	id, wl := f.roots[cientry.RootIdentity].apply, f.roots[cientry.RootWorkload].apply
	if id.workflow != wl.workflow || id.name == wl.name {
		return treeFacts{}, xerrors.Wrapf(errApplyJob, "%s: 2つの root の apply の job（%s:%s と %s:%s）が、同じ workflow の別の job ではありません", side, id.workflow, id.id, wl.workflow, wl.id)
	}
	if base {
		if f.wired, err = wiredGate(dir, env); err != nil {
			return treeFacts{}, xerrors.Wrap(err, side)
		}
	}
	return f, nil
}

// applyJobOf は、root の apply の入口を run: の行で実行する job を返します。そういう job がちょうど1つで、その job がその
// 入口をちょうど1行で実行し、その job の名前を字面から決められるときだけ解ける。入口の名前を run: でない行に持つだけの job は
// 数えない。
func applyJobOf(jobs map[string]egressdecl.CIJob, root string) (applyJob, error) {
	keys := make([]string, 0, len(jobs))
	for k := range jobs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var found []string
	lines := 0
	for _, key := range keys {
		n := 0
		for _, e := range jobs[key].Entries {
			if e.Root == root && e.Kind == cientry.Apply && e.Run {
				n++
			}
		}
		if n > 0 {
			found = append(found, key)
			lines = n
		}
	}
	if len(found) != 1 || lines != 1 {
		return applyJob{}, xerrors.Wrapf(errApplyJob, "%s: %v", root, found)
	}
	wf, id, _ := strings.Cut(found[0], ":")
	name := jobs[found[0]].Name
	if name == "" {
		return applyJob{}, xerrors.Wrapf(errApplyJob, "%s: %s の名前を字面から決められません", root, found[0])
	}
	return applyJob{workflow: wf, id: id, name: name}, nil
}

// requiredHosts は、木の宣言と Terraform の設定から、root が型を通して呼ぶ宛先を、重複を除いて整列して返します。0件は失敗。
func requiredHosts(d *egressdecl.Decl, dir, root string) ([]string, error) {
	byType, err := d.RootHosts(dir, root)
	if err != nil {
		return nil, xerrors.Join(errRead, err)
	}
	var out []string
	for _, hosts := range byType {
		for _, h := range hosts {
			if !slices.Contains(out, h) {
				out = append(out, h)
			}
		}
	}
	if len(out) == 0 {
		return nil, xerrors.Wrapf(errNoHosts, "%s（型 %d 件）", root, len(byType))
	}
	sort.Strings(out)
	return out, nil
}

// wiredGate は、木の deploy-gate-<env>.yaml の出所の検査の job が、この受付を起動する形（lib/egressgate の述語）かを
// 返します。workflow が無いか形が違えば偽（両 root の成功を要る側へ倒す）、読めない YAML は失敗。
func wiredGate(dir, env string) (bool, error) {
	file := filepath.Join(dir, ".github", "workflows", egressgate.File(env))
	data, err := os.ReadFile(file) //nolint:gosec // 取り出した木の中の、宣言の env から組んだ名前
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, xerrors.Wrap(errRead, err.Error())
	}
	findings, err := egressgate.Read(data, env)
	if err != nil {
		return false, xerrors.Join(xerrors.Wrap(errRead, filepath.Base(file)), err)
	}
	return len(findings) == 0, nil
}
