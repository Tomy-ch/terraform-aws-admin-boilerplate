package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"scripts/lib/xerrors"
)

const (
	// sourceFileField は、知識グラフの要素が元のファイルを指す欄。リポジトリ直下からの相対パスを持つ。
	sourceFileField = "source_file"
	// unnamedField は、識別子の形でないキーの代わりに出す名前。キーの字面そのものがパスでありうるので出さない。
	unnamedField = "(識別子でないキー)"
)

var (
	// errMachinePath の文は公開の workflow が拾ってログへ出す。見つけた値を文に足さない。
	errMachinePath      = xerrors.New("❌ 共有グラフに機械の絶対パスがあります")
	errNothingInspected = xerrors.New("❌ 共有グラフに、機械の絶対パスを調べる文字列が1つもありません")
)

var (
	// homePathRe は、作った機械のホームディレクトリを表すパス。
	homePathRe = regexp.MustCompile(`(?i)/(users|home|root)/|[a-z]:[\\/]+users[\\/]`)
	// drivePathRe は、ドライブ名で始まる絶対パス。
	drivePathRe = regexp.MustCompile(`^[A-Za-z]:[\\/]`)
	fieldRe     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// pathScan は、JSON の値をたどって機械の絶対パスを数えます。値は持たない。
type pathScan struct {
	inspected int
	counts    map[string]int
	first     map[string]string
}

// checkMachinePaths は、data の文字列（オブジェクトのキーを含む）に機械の絶対パスが無いかを確かめます。
// 見つけたら、欄の名前・件数・最初の位置だけをエラーに載せる。調べた文字列が0件なら落とす。
func checkMachinePaths(data []byte) error {
	var root any
	if err := json.Unmarshal(data, &root); err != nil {
		return xerrors.Wrap(errBadGraph, err.Error())
	}

	s := pathScan{counts: map[string]int{}, first: map[string]string{}}
	s.walk(root, "", "")

	if s.inspected == 0 {
		return errNothingInspected
	}

	if len(s.counts) == 0 {
		return nil
	}

	found := make([]string, 0, len(s.counts))
	for _, field := range slices.Sorted(maps.Keys(s.counts)) {
		found = append(found, fmt.Sprintf("%s が %d 件（最初は %s）", field, s.counts[field], s.first[field]))
	}

	return xerrors.Wrap(errMachinePath, strings.Join(found, "、"))
}

// walk は、v を深さ優先でたどります。field は v を持つ欄の名前、at は v の位置。
func (s *pathScan) walk(v any, field, at string) {
	switch v := v.(type) {
	case string:
		s.inspected++
		if homePathRe.MatchString(v) || (field == sourceFileField && (filepath.IsAbs(v) || drivePathRe.MatchString(v))) {
			s.add(field, at)
		}
	case []any:
		for i, e := range v {
			s.walk(e, field, at+"["+strconv.Itoa(i)+"]")
		}
	case map[string]any:
		for _, key := range slices.Sorted(maps.Keys(v)) {
			name := key
			if !fieldRe.MatchString(key) {
				name = unnamedField
			}

			child := strings.TrimPrefix(at+"."+name, ".")

			s.inspected++
			if homePathRe.MatchString(key) {
				s.add(name, child)
			}

			s.walk(v[key], name, child)
		}
	}
}

// add は、欄 field の件数を1つ増やし、最初の位置を覚えます。
func (s *pathScan) add(field, at string) {
	if s.counts[field] == 0 {
		s.first[field] = at
	}

	s.counts[field]++
}
