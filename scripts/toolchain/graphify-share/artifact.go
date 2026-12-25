package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"scripts/lib/xerrors"
)

const (
	graphFile    = "graph.json"
	metadataFile = "metadata.json"
	// graphifyRequirement は、python/graphify.in のうち graphify の要求を持つ行の接頭辞。
	graphifyRequirement = "graphifyy"
)

var (
	errBadGraph    = xerrors.New("❌ graph.json が知識グラフの形ではありません（nodes が空か欠けている）")
	errBadMetadata = xerrors.New("❌ metadata.json が共有グラフのメタデータの形ではありません")
	errNoPin       = xerrors.New("❌ graphify の要求の行が見つかりません")
	errExtraFiles  = xerrors.New("❌ 共有グラフの artifact が graph.json と metadata.json の2つのファイルではありません")
	errOutPath     = xerrors.New("❌ 公開の出力先が . か、. か .. の要素を持ちます（先頭の ./ を除く）。一時ディレクトリと出力先を同じ親に置けないので、解いたパスを渡してください")
	errOutNotDir   = xerrors.New("❌ 公開の出力先がディレクトリではありません（symlink かファイル）")
	errOutNotEmpty = xerrors.New("❌ 公開の出力先に中身があります。前回の出力を消してから走らせ直してください")
	errStale       = xerrors.New("❌ 置き場に、取得したものと違う中身があります。そのディレクトリを消してから取り直してください")
)

// commitRe は、メタデータの生成元の commit として受け付ける形（40桁の16進）。
var commitRe = regexp.MustCompile(`^[0-9a-f]{40}$`)

// metadata は、共有グラフと一緒に公開する、生成元を表すメタデータである。
type metadata struct {
	Branch       string `json:"branch"`
	SourceCommit string `json:"source_commit"`
	RunID        string `json:"run_id"`
	RunAttempt   string `json:"run_attempt"`
	GeneratedAt  string `json:"generated_at"`
	Graphify     string `json:"graphify"`
}

// checkGraph は、data が nodes を1つ以上持つ知識グラフかを確かめます。
func checkGraph(data []byte) error {
	var g struct {
		Nodes []json.RawMessage `json:"nodes"`
	}
	if err := json.Unmarshal(data, &g); err != nil {
		return xerrors.Wrap(errBadGraph, err.Error())
	}

	if len(g.Nodes) == 0 {
		return errBadGraph
	}

	return nil
}

// readMetadata は、data を共有グラフのメタデータとして読みます。ブランチと生成元の commit が欠けていれば落とす。
func readMetadata(data []byte) (metadata, error) {
	var m metadata
	if err := json.Unmarshal(data, &m); err != nil {
		return metadata{}, xerrors.Wrap(errBadMetadata, err.Error())
	}

	if m.Branch == "" || !commitRe.MatchString(m.SourceCommit) {
		return metadata{}, xerrors.Wrap(errBadMetadata, "branch が欠けているか、source_commit が40桁の16進ではありません")
	}

	return m, nil
}

// graphifyPin は、PyPI の道具の宣言（python/graphify.in）から graphify の要求の行を返します。
func graphifyPin(path string) (string, error) {
	f, err := os.Open(path) //nolint:gosec // 宣言の位置は make が固定のパスで渡す
	if err != nil {
		return "", xerrors.Wrap(err, "graphify の要求の宣言を開けません")
	}
	defer func() { _ = f.Close() }()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, graphifyRequirement) {
			return line, nil
		}
	}

	if err := sc.Err(); err != nil {
		return "", xerrors.Wrap(err, path)
	}

	return "", xerrors.Wrap(errNoPin, path)
}

// writeShared は、検証した知識グラフとメタデータを dir へ書きます。グラフとメタデータを取得側と同じ検査に、グラフを
// 機械の絶対パスの検査に掛けてから、
// dir と同じ親の一時ディレクトリへ2つを書き切り、そのディレクトリを1回の rename で dir にする。dir は無いか空でなければ
// ならず、中身があるか symlink・ファイルなら書かずに落とす。どの段で落ちても、片方だけが新しい状態はできない。
func writeShared(dir string, graph []byte, m metadata) error {
	return writeSharedWith(dir, graph, m, publishOps{write: os.WriteFile, rename: os.Rename})
}

// publishOps は、writeShared が一時ディレクトリへ書く操作と、それを出力先にする操作です。テストが失敗を差し込む境界。
type publishOps struct {
	write  func(name string, data []byte, perm fs.FileMode) error
	rename func(oldpath, newpath string) error
}

// writeSharedWith は writeShared の本体です。
func writeSharedWith(dir string, graph []byte, m metadata, ops publishOps) (err error) {
	if err := checkGraph(graph); err != nil {
		return err
	}

	if err := checkMachinePaths(graph); err != nil {
		return err
	}

	meta, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return xerrors.Wrap(err, "メタデータの書き出し")
	}

	if _, err := readMetadata(meta); err != nil {
		return err
	}

	dir = trimTrailingSeparators(dir)
	if err := checkOutPath(dir); err != nil {
		return err
	}

	if err := checkOutDir(dir); err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(dir), 0o750); err != nil {
		return xerrors.Wrap(err, dir)
	}

	staging, err := os.MkdirTemp(filepath.Dir(dir), ".graphify-publish-*")
	if err != nil {
		return xerrors.Wrap(err, "公開の一時ディレクトリ")
	}
	defer func() {
		if cleanupErr := removeStaging(staging); cleanupErr != nil {
			err = xerrors.Join(err, cleanupErr)
		}
	}()

	files := map[string][]byte{graphFile: graph, metadataFile: []byte(string(meta) + "\n")}
	for _, name := range []string{graphFile, metadataFile} {
		if err := ops.write(filepath.Join(staging, name), files[name], 0o600); err != nil {
			return xerrors.Wrap(err, name)
		}
	}

	// 空の dir は rename の置き換えの先にならない OS がある。消してから rename するので、間の一瞬は dir が無い。rmdir は
	// 空のディレクトリしか消さないので、確かめた後に置かれたファイル・symlink・中身は消さずに落ちる。
	if err := syscall.Rmdir(dir); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return xerrors.Wrap(err, dir)
	}

	if err := ops.rename(staging, dir); err != nil {
		return xerrors.Wrap(err, dir)
	}

	return nil
}

// checkOutPath は、公開の出力先 dir が、先頭の ./ のほかに . と .. の要素を持たず、. そのものでもないかを確かめます。一時ディレクトリを置く
// 親は文字列として dir から決めるので、symlink を辿った先と食い違う要素を拒む。
func checkOutPath(dir string) error {
	elems := strings.Split(filepath.ToSlash(dir), "/")
	for i, elem := range elems {
		if elem == ".." || (elem == "." && (i > 0 || len(elems) == 1)) {
			return xerrors.Wrapf(errOutPath, "%s", dir)
		}
	}

	return nil
}

// checkOutDir は、公開の出力先 dir が無いか、空のディレクトリかを確かめます。symlink とファイルは、指す先や中身に
// 依らず落とす。
func checkOutDir(dir string) error {
	info, err := os.Lstat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return xerrors.Wrap(err, dir)
	case !info.IsDir():
		return xerrors.Wrapf(errOutNotDir, "%s", dir)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return xerrors.Wrap(err, dir)
	}

	if len(entries) > 0 {
		return xerrors.Wrapf(errOutNotEmpty, "%s", dir)
	}

	return nil
}

// removeStaging は、rename しなかった一時ディレクトリ dir と、その中の公開の2つのファイルを消します。rename した後は
// dir が無いので何もしない。消せなければ、残ったパスを名指したエラーを返す。
func removeStaging(dir string) error {
	var errs []error
	for _, name := range []string{graphFile, metadataFile} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	if err := os.Remove(dir); err != nil && !errors.Is(err, fs.ErrNotExist) {
		errs = append(errs, err)
	}

	if len(errs) > 0 {
		return xerrors.Wrapf(errors.Join(errs...), "公開の一時ディレクトリが残りました: %s", dir)
	}

	return nil
}

// trimTrailingSeparators は、path の末尾の区切りを外します。途中の .. は、symlink を辿った先を変えるので解かない。
// 区切りだけのパス（ルート）はそのまま返す。
func trimTrailingSeparators(path string) string {
	for len(path) > 1 && os.IsPathSeparator(path[len(path)-1]) {
		path = path[:len(path)-1]
	}

	return path
}

// readShared は、取得した dir の知識グラフとメタデータを確かめ、メタデータを返します。
func readShared(dir string) (metadata, error) {
	graph, err := os.ReadFile(filepath.Join(dir, graphFile)) //nolint:gosec // dir は道具が作った置き場
	if err != nil {
		return metadata{}, xerrors.Wrap(err, "共有グラフの graph.json")
	}

	if err := checkGraph(graph); err != nil {
		return metadata{}, err
	}

	meta, err := os.ReadFile(filepath.Join(dir, metadataFile)) //nolint:gosec // dir は道具が作った置き場
	if err != nil {
		return metadata{}, xerrors.Wrap(err, "共有グラフの metadata.json")
	}

	return readMetadata(meta)
}

// onlyRegularFiles は、dir の直下が通常のファイルだけかを確かめます。
func onlyRegularFiles(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return xerrors.Wrap(err, dir)
	}

	for _, e := range entries {
		if !e.Type().IsRegular() {
			return xerrors.Wrapf(errExtraFiles, "%s の通常のファイルでないもの %q", filepath.Base(dir), e.Name())
		}
	}

	return nil
}

// queryCacheDir は、graphify query が問い合わせたグラフの隣に作るディレクトリの名前です（graphify の cli の
// _touch_query_stamp。置き場所は変えられない）。
const queryCacheDir = "cache"

// staleDetailFormat は、errStale に置き場のパスと、違う中身と判じた理由を添える書式です。
const staleDetailFormat = "%s（%v）"

// onlySharedFiles は、dir が graph.json と metadata.json の2つの通常のファイルだけを持つかを確かめます。allowQueryCache なら、
// 取得の後に問い合わせた置き場として、通常のファイルだけを持つ queryCacheDir の名前のディレクトリも許す。展開した artifact
// には許さない。
func onlySharedFiles(dir string, allowQueryCache bool) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return xerrors.Wrap(err, dir)
	}

	var names []string

	for _, e := range entries {
		if allowQueryCache && e.Name() == queryCacheDir && e.Type().IsDir() {
			if err := onlyRegularFiles(filepath.Join(dir, queryCacheDir)); err != nil {
				return err
			}

			continue
		}

		if !e.Type().IsRegular() {
			return xerrors.Wrapf(errExtraFiles, "通常のファイルでないもの %q", e.Name())
		}

		names = append(names, e.Name())
	}

	slices.Sort(names)

	if !slices.Equal(names, []string{graphFile, metadataFile}) {
		return xerrors.Wrapf(errExtraFiles, "%q", names)
	}

	return nil
}

// place は、検証を終えた staging を target へ移します。target に同じ中身が既に在れば、それを使う。違う中身なら
// 上書きせずに落とす。
func place(staging, target string) error {
	err := os.Rename(staging, target)
	if err == nil {
		return nil
	}

	info, statErr := os.Lstat(target)
	if statErr != nil {
		return xerrors.Wrap(statErr, "共有グラフの配置")
	}

	if !info.IsDir() {
		return xerrors.Wrapf(errStale, staleDetailFormat, target, err)
	}

	if extraErr := onlySharedFiles(target, true); extraErr != nil {
		if xerrors.Is(extraErr, errExtraFiles) {
			return xerrors.Wrapf(errStale, staleDetailFormat, target, extraErr)
		}

		return extraErr
	}

	for _, name := range []string{graphFile, metadataFile} {
		want, readErr := os.ReadFile(filepath.Join(staging, name)) //nolint:gosec // staging は道具が作った置き場
		if readErr != nil {
			return xerrors.Wrap(readErr, "共有グラフの配置")
		}

		got, readErr := os.ReadFile(filepath.Join(target, name)) //nolint:gosec // target は道具が組んだ置き場
		if readErr != nil || !bytes.Equal(want, got) {
			return xerrors.Wrapf(errStale, staleDetailFormat, target, err)
		}
	}

	return nil
}
