package docrouter

import (
	"os"
	"path"
	"path/filepath"
	"strings"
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
	if r, ok := nearestReadme(root, p); ok {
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

// nearestReadme は、p の親から root まで上へ辿り、最初に在る README を root からの相対パスで返します。
func nearestReadme(root, p string) (string, bool) {
	for dir := path.Dir(p); ; dir = path.Dir(dir) {
		cand := readme
		if dir != "." {
			cand = dir + "/" + readme
		}
		if info, err := os.Stat(filepath.Join(root, filepath.FromSlash(cand))); err == nil && info.Mode().IsRegular() {
			return cand, true
		}
		if dir == "." {
			return "", false
		}
	}
}
