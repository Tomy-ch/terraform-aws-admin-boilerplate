package checksdecl

import (
	"path"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// ErrGlob は、宣言の path の形を解釈できないことを表す。
var ErrGlob = xerrors.New("path の形を解釈できません")

// ValidateGlob は、宣言の path の形を検める。受け付けるのは `/` で区切った segment の列で、segment は
// path.Match の形か、segment 全体の `**` だけで、`.` と `..` は置けない。否定（`!`）と波括弧は受け付けない —— 意味の違う glob の
// 方言を黙って別の意味で読むと、走るべき検査を省く。
func ValidateGlob(p string) error {
	switch {
	case p == "":
		return xerrors.Wrap(ErrGlob, "空の path")
	case strings.HasPrefix(p, "/") || strings.HasSuffix(p, "/"):
		return xerrors.Wrapf(ErrGlob, "%q: 先頭と末尾に / を置きません", p)
	case strings.HasPrefix(p, "!"):
		return xerrors.Wrapf(ErrGlob, "%q: 否定は受け付けません", p)
	case strings.ContainsAny(p, "{}\\"):
		return xerrors.Wrapf(ErrGlob, "%q: 波括弧とバックスラッシュは受け付けません", p)
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" {
			return xerrors.Wrapf(ErrGlob, "%q: 空の segment があります", p)
		}
		if seg == "." || seg == ".." {
			return xerrors.Wrapf(ErrGlob, "%q: . と .. の segment は受け付けません", p)
		}
		if strings.Contains(seg, "**") && seg != "**" {
			return xerrors.Wrapf(ErrGlob, "%q: ** は segment 全体に置きます", p)
		}
		if _, err := path.Match(seg, ""); err != nil {
			return xerrors.Wrapf(ErrGlob, "%q: %v", p, err)
		}
	}
	return nil
}

// MatchGlob は、file（リポジトリ直下からの `/` 区切りの path）が pattern に当たるかを返す。`**` は0個以上の
// segment に当たる。pattern は ValidateGlob を通っていること。
func MatchGlob(pattern, file string) bool {
	return matchSegs(strings.Split(pattern, "/"), strings.Split(file, "/"))
}

func matchSegs(pat, segs []string) bool {
	for len(pat) > 0 {
		if pat[0] == "**" {
			for i := 0; i <= len(segs); i++ {
				if matchSegs(pat[1:], segs[i:]) {
					return true
				}
			}
			return false
		}
		if len(segs) == 0 {
			return false
		}
		if ok, _ := path.Match(pat[0], segs[0]); !ok {
			return false
		}
		pat, segs = pat[1:], segs[1:]
	}
	return len(segs) == 0
}

// CoversTree は、pattern がディレクトリ dir（`/` 区切り、末尾の `/` なし）の下のどの深さのどのファイルにも当たるかを返す。
// 当たるのは `**` と、dir かその祖先に当たる glob の後ろに `/**` を置いた形だけである。`dir/*` や `dir/*/*` を並べても、
// それより深いファイルを落とすので覆わない。
func CoversTree(pattern, dir string) bool {
	if pattern == "**" {
		return true
	}
	prefix, ok := strings.CutSuffix(pattern, "/**")
	if !ok {
		return false
	}
	segs := strings.Split(dir, "/")
	for k := 1; k <= len(segs); k++ {
		if MatchGlob(prefix, strings.Join(segs[:k], "/")) {
			return true
		}
	}
	return false
}

// CoversSuffix は、pattern が、どのディレクトリの下に置いた、名前が suffix で終わるどのファイルにも当たるかを返す。
// 見本の名前に当てるのではなく、形で決める: 覆うのは `**` と `**/<名前の glob>` だけで、名前の glob は `*` の後ろに
// glob の記号を含まない字面 lit を置き、末尾に `*` を1つ置いてもよい形に限る。`*lit` は suffix が lit で終わるとき、
// `*lit*` は suffix が lit を含むときに、名前が suffix で終わるファイルをすべて覆う。`**/[xP]*.tf` のように名前の一部を
// 限る glob は覆わない。
func CoversSuffix(pattern, suffix string) bool {
	if pattern == "**" {
		return true
	}
	last, ok := strings.CutPrefix(pattern, "**/")
	if !ok || strings.Contains(last, "/") {
		return false
	}
	lit, ok := strings.CutPrefix(last, "*")
	if !ok {
		return false
	}
	// lit に glob の記号が残れば、記号を持たない suffix の字面とは一致しないので、下の比較で覆わないと決まる。
	lit, star := strings.CutSuffix(lit, "*")
	if star {
		return strings.Contains(suffix, lit)
	}
	return strings.HasSuffix(suffix, lit)
}

// CoversAnywhereTree は、pattern が、どのディレクトリの下に置いたディレクトリ name の下のどの深さのファイルにも当たるかを
// 返す。当たるのは `**` と、`**/` の後ろが [CoversTree] で name を覆う形だけである。
func CoversAnywhereTree(pattern, name string) bool {
	if pattern == "**" {
		return true
	}
	rest, ok := strings.CutPrefix(pattern, "**/")
	return ok && CoversTree(rest, name)
}
