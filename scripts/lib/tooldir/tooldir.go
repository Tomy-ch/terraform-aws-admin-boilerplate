// Package tooldir は、運用機構の道具の置き場（scripts からの相対の <区分>/<道具>）の形を持つ。
//
// make の前置き（.makefiles/runner.mk の RUN_SCRIPT 系）は置き場で build し、basename を binary の名前にする。make の
// 定義を読む検査は、置き場の形をここで照らす。
package tooldir

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"scripts/lib/xerrors"
)

// lib は、区分ではなく共有のパッケージを置くディレクトリ。
const lib = "lib"

// ErrNoTool は、scripts の木に道具が1つも無いことを表す番兵（ADR-0702 決定13）。
var ErrNoTool = xerrors.New("道具の置き場が1つも見つかりません")

// Expr は、置き場の正規表現の本体（アンカーを持たない）。ほかの正規表現へ埋め込むときに使う。
const Expr = `[a-z0-9][a-z0-9-]*/[a-z0-9][a-z0-9-]*`

var pattern = regexp.MustCompile(`^` + Expr + `$`)

// Valid は、s が <区分>/<道具> の形の置き場かを返します。
func Valid(s string) bool {
	return pattern.MatchString(s)
}

// Name は、置き場 s の道具の名前（binary の名前。basename）を返します。
func Name(s string) string {
	return path.Base(s)
}

// Scan は、scripts の木 dir の直下の区分（lib を除く）の下の道具の置き場を数え、形の崩れを返します。崩れは、区分の
// 直下のファイル、シンボリックリンクの区分と置き場、テストでない Go のファイルを直下に持たない置き場（道具が1段深く置かれた
// 形）、形に合わない置き場、binary の名前（basename）が重なる置き場。前置きは basename を binary の
// 名前にするので、重なると tmp/bin の同じ名前を2つの道具が取り合う。正しい置き場も崩れも0件なら ErrNoTool。
func Scan(dir string) (int, []string, error) {
	groups, err := os.ReadDir(dir)
	if err != nil {
		return 0, nil, xerrors.Wrap(err, dir)
	}
	var bad []string
	owner := map[string]string{}
	n := 0
	for _, g := range groups {
		if g.Type()&fs.ModeSymlink != 0 {
			bad = append(bad, g.Name()+": 区分がシンボリックリンク")
			continue
		}
		if !g.IsDir() || g.Name() == lib {
			continue
		}
		entries, err := os.ReadDir(filepath.Join(dir, g.Name()))
		if err != nil {
			return 0, nil, xerrors.Wrap(err, g.Name())
		}
		for _, e := range entries {
			rel := g.Name() + "/" + e.Name()
			switch {
			case e.Type()&fs.ModeSymlink != 0:
				bad = append(bad, rel+": 置き場がシンボリックリンク")
			case !e.IsDir():
				bad = append(bad, rel+": 区分の直下に道具でないファイルがある")
			case !Valid(rel):
				bad = append(bad, rel+": 置き場が <区分>/<道具> の形でない")
			case !hasGo(filepath.Join(dir, g.Name(), e.Name())):
				bad = append(bad, rel+": 置き場の直下にテストでない Go のファイルが無い")
			case owner[e.Name()] != "":
				bad = append(bad, rel+": binary の名前が "+owner[e.Name()]+" と重なる")
			default:
				owner[e.Name()] = rel
				n++
			}
		}
	}
	if n == 0 && len(bad) == 0 {
		return 0, nil, ErrNoTool
	}
	sort.Strings(bad)
	return n, bad, nil
}

// hasGo は、ディレクトリ dir の直下にテストでない .go のファイルがあるかを返します。読めなければ無いとみなす（Scan が崩れと
// して返す）。
func hasGo(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.Type().IsRegular() && strings.HasSuffix(e.Name(), ".go") && !strings.HasSuffix(e.Name(), "_test.go") {
			return true
		}
	}
	return false
}
