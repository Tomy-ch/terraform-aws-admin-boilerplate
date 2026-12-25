package checktriggers

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"scripts/lib/checksdecl"
	"scripts/lib/xerrors"
)

// ErrPath は、宣言の path を GitHub の paths の書き方へ写せないことを表す。
var ErrPath = xerrors.New("宣言の path を GitHub の paths へ写せません")

// anyDepth は、どの深さにも当たる segment。
const anyDepth = "**"

// GitHubPaths は、宣言の path の並び decl を、同じファイルに当たる GitHub の paths の並びへ、順を保ち重複を除いて写します。
//
// 受け付けるのは字面と `*` と `**` だけ。`?` は GitHub では直前の文字の0か1回、`+` は1回以上で、`[` は英数字の範囲に
// 限られ、宣言の読み（path.Match）と意味が違う。先頭の `!` は [checksdecl.ValidateGlob] が拒む。
//
// 宣言の末尾の `/**` は0個の segment にも当たるが、GitHub の `X/**` は X という名前のファイルに当たらないので、X と `X/**` の
// 2つにする。
func GitHubPaths(decl []string) ([]string, error) {
	var out []string
	add := func(p string) {
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	for _, p := range decl {
		if err := checksdecl.ValidateGlob(p); err != nil {
			return nil, xerrors.Wrapf(ErrPath, "%v", err)
		}
		if strings.ContainsAny(p, "?+[]") {
			return nil, xerrors.Wrapf(ErrPath, "%q: ? と + と [ ] は GitHub では意味が違います", p)
		}
		if strings.ContainsFunc(p, unicode.IsControl) {
			return nil, xerrors.Wrapf(ErrPath, "%q: 制御文字は YAML へ写すと変わります", p)
		}
		for rest, ok := strings.CutSuffix(p, "/"+anyDepth); ok; rest, ok = strings.CutSuffix(rest, "/"+anyDepth) {
			add(rest)
		}
		add(p)
	}
	return out, nil
}

// MatchGitHub は、file が GitHub の paths のパターン pattern に当たるかを、GitHub の文書の表の規則で返します。`**/` は
// 0個以上のディレクトリに、`**` は `/` を含む任意の列に、`*` は `/` を含まない任意の列に当たる。pattern は [GitHubPaths] が
// 返したものであること。
func MatchGitHub(pattern, file string) bool {
	return githubRegexp(pattern).MatchString(file)
}

func githubRegexp(pattern string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString(`\A(?s:`)
	segs := strings.Split(pattern, "/")
	for i, seg := range segs {
		last := i == len(segs)-1
		switch {
		case seg == anyDepth && last:
			b.WriteString(`.*`)
		case seg == anyDepth:
			b.WriteString(`(?:.*/)?`)
		default:
			for j, lit := range strings.Split(seg, "*") {
				if j > 0 {
					b.WriteString(`[^/]*`)
				}
				b.WriteString(regexp.QuoteMeta(lit))
			}
			if !last {
				b.WriteString(`/`)
			}
		}
	}
	b.WriteString(`)\z`)
	return regexp.MustCompile(b.String())
}

// Mismatches は、files のうち、宣言の path の並び decl の判定と、GitHub の paths の並び paths の判定が食い違うものを返します。
func Mismatches(decl, paths, files []string) []string {
	res := make([]*regexp.Regexp, 0, len(paths))
	for _, p := range paths {
		res = append(res, githubRegexp(p))
	}
	var out []string
	for _, f := range files {
		want := slices.ContainsFunc(decl, func(p string) bool { return checksdecl.MatchGlob(p, f) })
		got := slices.ContainsFunc(res, func(re *regexp.Regexp) bool { return re.MatchString(f) })
		if want != got {
			out = append(out, f)
		}
	}
	return out
}
