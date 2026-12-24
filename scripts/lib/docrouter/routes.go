// Package docrouter は、編集先のパスから、その変更を統べる文書を引く表（.agents/doc-router/routes.conf）を読み、
// 照らします。表の書式と照らし方の正本はここで、.agents/README.md が利用者向けに述べる。
//
// 1行1件で `<glob> = <文書>[, <文書>...] # <なぜその文書か>`。空行と `#` で始まる行は読み飛ばす。glob はリポジトリ
// 直下からの相対パス全体に当て、`*` は `/` を越えて0文字以上に当たる。当たった行はすべて、宣言の順に返す ——
// 先に当たった1行だけにすると、正しい2行を並べ替えるだけで片方の案内が消える。
package docrouter

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// File は、表のリポジトリ直下からの位置。
const File = ".agents/doc-router/routes.conf"

var (
	// ErrEmpty は、表に行が1つも無いこと。
	ErrEmpty = xerrors.New("doc-router の表に行が1つもありません")
	// ErrLine は、表の行を読めないこと。読めない行を飛ばすと、その行の案内が黙って消える。
	ErrLine = xerrors.New("doc-router の表の行を読めません")
	// ErrDuplicate は、同じ glob が2行あること。
	ErrDuplicate = xerrors.New("doc-router の表に同じ glob が2行あります")
	// ErrPath は、パスがリポジトリの外を指すか、相対パスでないこと。
	ErrPath = xerrors.New("リポジトリ直下からの相対パスではありません")
	// ErrNotRegular は、表が通常のファイルでないか、表までの道に symlink があること。symlink を辿ると、同じ commit
	// でも端末ごとに読む中身が割れる。
	ErrNotRegular = xerrors.New("doc-router の表が、symlink を通らない通常のファイルではありません")
)

// Route は表の1行。Line は表の中の行番号（1始まり）。
type Route struct {
	Line int
	Glob string
	Docs []string
	Why  string
}

var lineRe = regexp.MustCompile(`^([^\s=#]+)[ \t]*=[ \t]*([^#]*?)[ \t]*#[ \t]*(\S.*)$`)

// Parse は表の中身を読みます。データの行（空行と `#` で始まる行のほか）を1行も読み飛ばさず、Route にできない行が
// あればエラー（ErrLine・ErrPath・ErrDuplicate）。
func Parse(content []byte) ([]Route, error) {
	var routes []Route
	seen := map[string]int{}
	for i, raw := range strings.Split(string(content), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		m := lineRe.FindStringSubmatch(line)
		if m == nil || !utf8.ValidString(line) {
			return nil, xerrors.Wrapf(ErrLine, "%d 行目: `<glob> = <文書>[, <文書>...] # <なぜ>` の形ではありません", i+1)
		}
		if err := checkRel(m[1]); err != nil {
			return nil, xerrors.Wrapf(err, "%d 行目の glob %q", i+1, m[1])
		}
		var docs []string
		for _, d := range strings.Split(m[2], ",") {
			d = strings.TrimSpace(d)
			if d == "" {
				return nil, xerrors.Wrapf(ErrLine, "%d 行目: 空の文書があります", i+1)
			}
			if err := checkRel(d); err != nil {
				return nil, xerrors.Wrapf(err, "%d 行目の文書 %q", i+1, d)
			}
			docs = append(docs, d)
		}
		if first, ok := seen[m[1]]; ok {
			return nil, xerrors.Wrapf(ErrDuplicate, "%d 行目と %d 行目の %s", first, i+1, m[1])
		}
		seen[m[1]] = i + 1
		routes = append(routes, Route{Line: i + 1, Glob: m[1], Docs: docs, Why: m[3]})
	}
	if len(routes) == 0 {
		return nil, ErrEmpty
	}

	return routes, nil
}

// Load は root の表を読みます。
func Load(root string) ([]Route, error) {
	b, err := ReadFile(root)
	if err != nil {
		return nil, err
	}

	return Parse(b)
}

// ReadFile は root の表の中身を返します。表が通常のファイルでないか、root から表までの道に symlink があれば
// ErrNotRegular。
func ReadFile(root string) ([]byte, error) {
	p := filepath.Join(root, File)
	info, err := lstatNoLink(root, File)
	if err != nil {
		return nil, xerrors.Wrapf(err, "%s", File)
	}
	if !info.Mode().IsRegular() {
		return nil, xerrors.Wrapf(ErrNotRegular, "%s", File)
	}
	b, err := os.ReadFile(p) //nolint:gosec // G304: File は固定の位置、root は呼び手のリポジトリ直下
	if err != nil {
		return nil, xerrors.Wrapf(err, "%s", File)
	}

	return b, nil
}

// Match は、リポジトリ直下からの相対パス p が glob に当たるかを返します。
func Match(glob, p string) bool {
	return globRe(glob).MatchString(p)
}

func globRe(glob string) *regexp.Regexp {
	parts := strings.Split(glob, "*")
	for i, s := range parts {
		parts[i] = regexp.QuoteMeta(s)
	}

	return regexp.MustCompile("(?s)^" + strings.Join(parts, ".*") + "$")
}

var errLink = xerrors.New("symlink を通ります")

// lstatNoLink は、root からの相対パス rel の各成分を Lstat し、途中か末尾に symlink があれば ErrNotRegular を
// 包んで返します。末尾の FileInfo を返す。
func lstatNoLink(root, rel string) (os.FileInfo, error) {
	var info os.FileInfo
	cur := root
	for _, part := range strings.Split(rel, "/") {
		cur = filepath.Join(cur, part)
		var err error
		info, err = os.Lstat(cur)
		if err != nil {
			return nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, xerrors.Wrapf(ErrNotRegular, "%v", errLink)
		}
	}

	return info, nil
}

// checkRel は、p がリポジトリ直下からの相対パスで、外へ出ないかを確かめます。
func checkRel(p string) error {
	if p == "" || strings.HasPrefix(p, "/") || path.Clean(p) != p || p == ".." || strings.HasPrefix(p, "../") {
		return ErrPath
	}

	return nil
}
