package main

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"scripts/lib/checksdecl"
	"scripts/lib/xerrors"
)

const (
	// gitTimeout は、index を読む git の1回の上限。
	gitTimeout = 30 * time.Second
	// workflowsDir は、任せる先の workflow の置き場。
	workflowsDir = ".github/workflows"
)

var (
	errCheckUndeclared = xerrors.New("❌ 任せる先の検査が .github/settings/checks.json にありません。CI に任せずに止めます")
	errWorkflowMissing = xerrors.New("❌ 任せる先の workflow がありません。CI に任せずに止めます")
	errIndexEntry      = xerrors.New("❌ index の項を読めません")
	errGit             = xerrors.New("❌ git で index を読めません")
	// errNoHeader は、cat-file の見出しを1行も読めなかったこと。git が自分で終わった（失敗した）ときに当たる。
	errNoHeader = xerrors.Wrap(errIndexEntry, "cat-file の見出しがありません")
	// objectName は、blob の名前（SHA-1 か SHA-256 の16進）。
	objectName = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)
)

// indexEntry は、index の1つの項。
type indexEntry struct {
	mode string
	blob string
}

// regular は、項が通常のファイル（実行権の有無を問わない）かを返します。
func (e indexEntry) regular() bool { return e.mode == "100644" || e.mode == "100755" }

// indexReader は、commit しようとしている index を読む口。テストは git の外で差し替える。
type indexReader interface {
	entries() (map[string]indexEntry, error)
	blob(name string, limit int) ([]byte, error)
}

// gitIndex は、root で git に index を問う [indexReader]。
type gitIndex struct{ root string }

// ciCovers は、PR の CI の検査 ciName が、files のどれかの変更で走るかを返し、その workflow のファイル名も返します。
// 宣言と workflow は、作業ツリーではなく、commit しようとしている index（hook が渡す GIT_INDEX_FILE）から読む ——
// 未ステージの宣言の変更を根拠に任せない。走るかは gate（ci-gate）と同じ checksdecl の paths の照合で決める。base の
// 役割と plan_env は見ない —— gate 越しにする検査はどちらも持たない。宣言に検査が無いか、workflow が index に通常の
// ファイルとして無ければ誤りにする。
func ciCovers(idx indexReader, ciName string, files []string) (bool, string, error) {
	entries, decl, err := indexDecl(idx)
	if err != nil {
		return false, "", err
	}

	i := slices.IndexFunc(decl.Checks, func(c checksdecl.Check) bool { return c.Name == ciName })
	if i < 0 {
		return false, "", xerrors.Wrap(errCheckUndeclared, ciName)
	}

	c := decl.Checks[i]

	wf := workflowsDir + "/" + c.Workflow
	if e, ok := entries[wf]; !ok || !e.regular() {
		return false, "", xerrors.Wrap(errWorkflowMissing, wf+" が index に通常のファイルとしてありません")
	}

	return len(c.Paths) == 0 || anyPathMatches(c.Paths, files), c.Workflow, nil
}

// indexDecl は、index の項と、index の checks.json を読んだ宣言を返します。checks.json が index に通常のファイルとして
// 無ければ誤りにする。
func indexDecl(idx indexReader) (map[string]indexEntry, checksdecl.Decl, error) {
	entries, err := idx.entries()
	if err != nil {
		return nil, checksdecl.Decl{}, err
	}

	declEntry, ok := entries[checksdecl.File]
	if !ok || !declEntry.regular() {
		return nil, checksdecl.Decl{}, xerrors.Wrap(errIndexEntry, checksdecl.File+" が index に通常のファイルとしてありません")
	}

	raw, err := idx.blob(declEntry.blob, maxDecl)
	if err != nil {
		return nil, checksdecl.Decl{}, err
	}

	decl, err := checksdecl.Parse(raw)
	if err != nil {
		return nil, checksdecl.Decl{}, err
	}

	return entries, decl, nil
}

// anyPathMatches は、files のどれかが paths の glob のどれかに当たるかを返します。
func anyPathMatches(paths, files []string) bool {
	for _, f := range files {
		if slices.ContainsFunc(paths, func(p string) bool { return checksdecl.MatchGlob(p, f) }) {
			return true
		}
	}

	return false
}

// entries は、index の checks.json と workflow の置き場の項を、パスで引ける表で返します。
func (g gitIndex) entries() (map[string]indexEntry, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "git", "ls-files", "--stage", "-z", "--", ".github/settings/checks.json", ".github/workflows")
	cmd.Dir = g.root

	out, err := cmd.Output()
	if err != nil {
		return nil, xerrors.Wrap(xerrors.Wrap(errGit, "git ls-files --stage"), err.Error())
	}

	return parseStage(out)
}

// parseStage は、`git ls-files --stage -z` の出力（`<mode> <blob> <stage>\t<path>` を NUL で終えたもの）を読みます。
// 衝突の途中の項（stage が 0 でない）、NUL で終わらない出力、同じパスの重複、blob の名前でない欄は誤りにする ——
// どれも、どの項が commit されるかを決められない。
func parseStage(out []byte) (map[string]indexEntry, error) {
	entries := map[string]indexEntry{}

	if len(out) == 0 {
		return entries, nil
	}

	if out[len(out)-1] != 0 {
		return nil, xerrors.Wrap(errIndexEntry, "NUL で終わっていません")
	}

	for _, rec := range bytes.Split(out[:len(out)-1], []byte{0}) {
		meta, path, ok := strings.Cut(string(rec), "\t")
		fields := strings.Fields(meta)

		if !ok || path == "" || len(fields) != 3 || !objectName.MatchString(fields[1]) {
			return nil, xerrors.Wrap(errIndexEntry, strconv.Quote(string(rec)))
		}

		if fields[2] != "0" {
			return nil, xerrors.Wrap(errIndexEntry, path+" は衝突の途中です")
		}

		if _, dup := entries[path]; dup {
			return nil, xerrors.Wrap(errIndexEntry, path+" が2回あります")
		}

		entries[path] = indexEntry{mode: fields[0], blob: fields[1]}
	}

	return entries, nil
}

// blob は、blob の中身を limit バイトまで読みます。blob の名前は標準入力で渡す（`git cat-file --batch`）。置き換え
// （refs/replace）は使わない —— 置き換えた中身は commit されない。出力は上限を超えると読まずに子を止める。
func (g gitIndex) blob(blob string, limit int) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "git", "--no-replace-objects", "cat-file", "--batch")
	cmd.Dir = g.root
	cmd.Stdin = strings.NewReader(blob + "\n")

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, xerrors.Wrap(errGit, err.Error())
	}

	if err := cmd.Start(); err != nil {
		return nil, xerrors.Wrap(errGit, err.Error())
	}

	body, perr := parseBatch(bufio.NewReader(stdout), blob, limit)
	if perr != nil && !xerrors.Is(perr, errNoHeader) {
		// 読み取りを途中で打ち切った（大きすぎる・崩れた）ので、残りの出力を待たずに子を止める。止めた子の終了は失敗なので、
		// 待つだけにして、見つけた誤りを返す。
		cancel()
		_ = cmd.Wait()

		return nil, perr
	}

	// 見出しが無いのが git の失敗のせいなら、git の失敗として返す。
	if err := cmd.Wait(); err != nil {
		return nil, xerrors.Wrap(xerrors.Wrap(errGit, "git cat-file --batch"), err.Error())
	}

	if perr != nil {
		return nil, perr
	}

	return body, nil
}

// parseBatch は、`git cat-file --batch` の1件の出力（`<blob> blob <size>\n<中身>\n` の後に何も無い）から中身を
// 取り出します。見出しの大きさが limit を超えれば、中身を読まずに誤りを返す。
func parseBatch(r *bufio.Reader, blob string, limit int) ([]byte, error) {
	header, err := r.ReadString('\n')
	if err != nil {
		return nil, xerrors.Wrap(errNoHeader, blob)
	}

	fields := strings.Fields(header)
	if len(fields) != 3 || fields[0] != blob || fields[1] != "blob" {
		return nil, xerrors.Wrap(errIndexEntry, strconv.Quote(strings.TrimSpace(header)))
	}

	size, err := strconv.Atoi(fields[2])
	if err != nil || size < 0 {
		return nil, xerrors.Wrap(errIndexEntry, strconv.Quote(strings.TrimSpace(header)))
	}

	if size > limit {
		return nil, xerrors.Wrap(errNotRegular, blob+" が大きすぎます")
	}

	body := make([]byte, size)
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, xerrors.Wrap(errIndexEntry, blob+" の中身が短すぎます")
	}

	if b, err := r.ReadByte(); err != nil || b != '\n' {
		return nil, xerrors.Wrap(errIndexEntry, blob+" の中身の後に改行がありません")
	}

	if _, err := r.ReadByte(); !xerrors.Is(err, io.EOF) {
		return nil, xerrors.Wrap(errIndexEntry, blob+" の後に余分な出力があります")
	}

	return body, nil
}

// stagedFiles は、root で commit しようとしているファイル（index と HEAD の差）の一覧を返します。改名は元と先の両方を
// 返す（CI の差分と同じ --no-renames。元の位置の宣言が消えたことを見落とさない）。hook が渡す
// GIT_INDEX_FILE を使うので、env は切り離さない（`git commit <path>` の一時の index を読むため）。
func stagedFiles(root string) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "git", "diff", "--cached", "--name-only", "--no-renames", "-z")
	cmd.Dir = root

	out, err := cmd.Output()
	if err != nil {
		return nil, xerrors.Wrap(err, "git diff --cached")
	}

	var files []string

	for _, f := range bytes.Split(out, []byte{0}) {
		if len(f) > 0 {
			files = append(files, string(f))
		}
	}

	return files, nil
}
