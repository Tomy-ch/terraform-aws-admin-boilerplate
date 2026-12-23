package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/atomicwrite"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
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

// writeShared は、検証した知識グラフとメタデータを dir へ書きます。グラフとメタデータを取得側と同じ検査に掛けてから、
// 2つを atomicwrite でまとめて書く。どちらかを書けなければ、既存の2つは元のまま残る。
func writeShared(dir string, graph []byte, m metadata) error {
	if err := checkGraph(graph); err != nil {
		return err
	}

	meta, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return xerrors.Wrap(err, "メタデータの書き出し")
	}

	if _, err := readMetadata(meta); err != nil {
		return err
	}

	if err := os.MkdirAll(dir, 0o750); err != nil {
		return xerrors.Wrap(err, dir)
	}

	return atomicwrite.Apply(map[string]string{
		filepath.Join(dir, graphFile):    string(graph),
		filepath.Join(dir, metadataFile): string(meta) + "\n",
	}, 0o600)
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

// onlySharedFiles は、展開した dir が graph.json と metadata.json の2つの通常のファイルだけを持つかを確かめます。
func onlySharedFiles(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return xerrors.Wrap(err, dir)
	}

	var names []string

	for _, e := range entries {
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
		return xerrors.Wrapf(errStale, "%s（%v）", target, err)
	}

	if extraErr := onlySharedFiles(target); extraErr != nil {
		if xerrors.Is(extraErr, errExtraFiles) {
			return xerrors.Wrapf(errStale, "%s（%v）", target, extraErr)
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
			return xerrors.Wrapf(errStale, "%s（%v）", target, err)
		}
	}

	return nil
}
