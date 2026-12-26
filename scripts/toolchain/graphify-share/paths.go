package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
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
	// readingJSON は、字句の読み取りの失敗に添える文。
	readingJSON = "JSON の読み取り"
)

var (
	// errMachinePath の文は公開の workflow が拾ってログへ出す。見つけた値を文に足さない。
	errMachinePath      = xerrors.New("❌ 共有グラフに機械の絶対パスがあります")
	errNothingInspected = xerrors.New("❌ 共有グラフに、機械の絶対パスを調べる文字列が1つもありません")
	errNoSourceFile     = xerrors.New("❌ 知識グラフの元のファイルの欄を読めないので、機械の絶対パスを調べられません")
	errDuplicateKey     = xerrors.New("同じキーを2つ持つオブジェクトがあります")
)

var (
	// homePathRe は、作った機械のホームディレクトリを通るパス。
	homePathRe = regexp.MustCompile(`(?i)/(?:users|home|root)/`)
	// driveHomeRe は、ドライブ名で始まる、ホームディレクトリを通るパス。
	driveHomeRe = regexp.MustCompile(`(?i)[a-z]:[\\/]+users[\\/]`)
	// relativeRe は、値の先頭からそこまでが相対パスである形。名前に使う ASCII の文字と * と ${…} だけを認める。ほかの文字の
	// 後ろは、別のパスの始まりでありうる。
	relativeRe = regexp.MustCompile(`^(?:[\w.*]|\$\{[\w.]+\})(?:[\w.*\-]|\$\{[\w.]+\})*(?:/(?:[\w.*\-]|\$\{[\w.]+\})+)*$`)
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

// checkUniqueKeys は、data のどのオブジェクトも同じキーを2つ持たないかを確かめます。読み取りは後の値だけを残すので、
// 重なっていると、先の値が検査を通らずに残る。
func checkUniqueKeys(data []byte) error {
	return uniqueKeys(json.NewDecoder(bytes.NewReader(data)))
}

// uniqueKeys は、dec の次の値を読み切ります。
func uniqueKeys(dec *json.Decoder) error {
	tok, err := dec.Token()
	if err != nil {
		return xerrors.Wrap(err, readingJSON)
	}

	open, ok := tok.(json.Delim)
	if !ok {
		return nil
	}

	seen := map[json.Token]bool{}

	for dec.More() {
		if open == '{' {
			key, err := dec.Token()
			if err != nil {
				return xerrors.Wrap(err, readingJSON)
			}

			if seen[key] {
				return errDuplicateKey
			}

			seen[key] = true
		}

		if err := uniqueKeys(dec); err != nil {
			return err
		}
	}

	if _, err := dec.Token(); err != nil {
		return xerrors.Wrap(err, readingJSON)
	}

	return nil
}

// checkSourceFiles は、知識グラフ graph のどの node も元のファイルの欄を文字列で持ち、空でないものが1つ以上あるかを
// 確かめます。欄の名前か形が変わると、checkMachinePaths がホームの外の絶対パスを1つも見なくなる。
func checkSourceFiles(graph []byte) error {
	// 構造体で受けると、大文字小文字だけが違う別のキーの値で上書きされる。
	var g map[string]json.RawMessage
	if err := json.Unmarshal(graph, &g); err != nil {
		return xerrors.Wrap(errBadGraph, err.Error())
	}

	var nodes []map[string]any
	if err := json.Unmarshal(g["nodes"], &nodes); err != nil {
		return xerrors.Wrap(errBadGraph, err.Error())
	}

	filled := 0

	for i, n := range nodes {
		file, ok := n[sourceFileField].(string)
		if !ok {
			return xerrors.Wrapf(errNoSourceFile, "nodes[%d] が文字列の %s を持ちません", i, sourceFileField)
		}

		if file != "" {
			filled++
		}
	}

	if filled == 0 {
		return xerrors.Wrapf(errNoSourceFile, "%s が空でない node がありません", sourceFileField)
	}

	return nil
}

// hasHomePath は、v が機械のホームディレクトリを通るパスを含むかを返します。modules/users/ のように、v の先頭からの相対パスの
// 途中にある同じ名前のディレクトリは数えない。
func hasHomePath(v string) bool {
	if driveHomeRe.MatchString(v) {
		return true
	}

	return slices.ContainsFunc(homePathRe.FindAllStringIndex(v, -1), func(at []int) bool {
		return !relativeRe.MatchString(v[:at[0]])
	})
}

// absolutePath は、path が、道具を動かす OS に依らず絶対パスの形かを返します。\ で始まる形は UNC を含む。
func absolutePath(path string) bool {
	return strings.HasPrefix(path, "/") || drivePathRe.MatchString(path) || strings.HasPrefix(path, `\`)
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
		if hasHomePath(v) || (field == sourceFileField && absolutePath(v)) {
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
			if hasHomePath(key) {
				s.add(name, child)
			}

			s.walk(v[key], name, child)
		}
	}
}

func (s *pathScan) add(field, at string) {
	if s.counts[field] == 0 {
		s.first[field] = at
	}

	s.counts[field]++
}
