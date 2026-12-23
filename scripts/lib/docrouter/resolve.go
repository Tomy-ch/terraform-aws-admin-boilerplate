package docrouter

import (
	"errors"
	"io/fs"
	"path"
	"path/filepath"
	"strings"
	"syscall"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// readme は、上へ辿って探す README の名前。
const readme = "README.md"

// Resolve は、リポジトリ直下からの相対パス p の編集を統べる文書を返します。先頭は p の親から上へ辿って最初に
// 在る README（無ければ入れない）で、続けて p に当たる表の行の文書を宣言の順に並べる。同じ文書は1回だけ返す。
// p はまだ無いファイルでもよい。
func Resolve(root, p string, routes []Route) ([]string, error) {
	p = strings.TrimPrefix(filepath.ToSlash(p), "./")
	if err := checkRel(p); err != nil {
		return nil, err
	}
	var out []string
	seen := map[string]bool{}
	add := func(d string) {
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	r, ok, err := nearestReadme(root, p)
	if err != nil {
		return nil, err
	}
	if ok {
		add(r)
	}
	for _, rt := range routes {
		if Match(rt.Glob, p) {
			for _, d := range rt.Docs {
				add(d)
			}
		}
	}

	return out, nil
}

// nearestReadme は、p の親から root まで上へ辿り、最初に在る README を root からの相対パスで返します。symlink を
// 通る README は数えない。無いことのほかの理由で調べられなければ、上の README を最も近いものとして返さずにエラーに
// する。
func nearestReadme(root, p string) (string, bool, error) {
	for dir := path.Dir(p); ; dir = path.Dir(dir) {
		cand := readme
		if dir != "." {
			cand = dir + "/" + readme
		}
		info, err := lstatNoLink(root, cand)
		switch {
		case err == nil && info.Mode().IsRegular():
			return cand, true, nil
		case err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) && !errors.Is(err, ErrNotRegular):
			return "", false, xerrors.Wrapf(err, "%s", cand)
		}
		if dir == "." {
			return "", false, nil
		}
	}
}
