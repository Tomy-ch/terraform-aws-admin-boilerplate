package main

import (
	"bufio"
	"bytes"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"terraform-aws-boilerplate/scripts/lib/cooldown"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// window は、推移的な依存に掛ける供給網の窓です（ADR-0503 決定18）。
const window = cooldown.RegistryWindowDays * 24 * time.Hour

// lockVersion は、読める pylock.toml の lock-version です。形が変われば知らない行として落ちるとは限らないので、版で止める。
const lockVersion = "1.0"

var (
	errLockLine     = xerrors.New("lockfile に解釈できない行があります")
	errNoPackages   = xerrors.New("lockfile にパッケージが1つもありません")
	errPackageField = xerrors.New("lockfile のパッケージに name か version がありません")
	errNoWheels     = xerrors.New("lockfile のパッケージに wheel がありません")
	errNotWheel     = xerrors.New("lockfile に wheel 以外の配布物があります")
	errNoHash       = xerrors.New("lockfile の wheel に sha256 のハッシュがありません")
	errNoUploadTime = xerrors.New("lockfile の wheel に公開時刻がありません")
	errLockDrift    = xerrors.New("lockfile が .in の宣言とずれています")
	errTooNew       = xerrors.New("推移的な依存の wheel が供給網の窓より新しい")
	errInLine       = xerrors.New(".in に解釈できない行があります")
	errNoDirect     = xerrors.New(".in に == の宣言が1つもありません")
	errLockfileName = xerrors.New("lockfile の名前が PEP 751 の形（pylock.toml か pylock.<name>.toml）ではありません")
)

// lockfileNameRe は PEP 751 の lockfile の名前です。uv はこの名前の lockfile しか読み書きしない。
var lockfileNameRe = regexp.MustCompile(`^pylock(\.[^.]+)?\.toml$`)

// checkLockfileName は、path の名前が PEP 751 の形であることを確かめます。uv に渡す前に落とす。
func checkLockfileName(path string) error {
	if !lockfileNameRe.MatchString(filepath.Base(path)) {
		return xerrors.Wrap(errLockfileName, path)
	}

	return nil
}

var (
	// inLineRe は .in の宣言 `name[extras]==version`。
	inLineRe = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9._-]*)(?:\[[A-Za-z0-9._,-]+\])?==([A-Za-z0-9.+!_-]+)$`)
	// nameSepRe は PEP 503 の正規化で1つの `-` にまとめる区切りの並び。
	nameSepRe = regexp.MustCompile(`[-_.]+`)
	// topStringRe は lockfile の最上位の `key = "値"`。
	topStringRe = regexp.MustCompile(`^(lock-version|created-by|requires-python) = "([^"]*)"$`)
	// pkgStringRe はパッケージの中の `key = "値"`。
	pkgStringRe = regexp.MustCompile(`^(name|version|marker|index) = "([^"]*)"$`)
	// nonWheelRe は wheel 以外の配布物の key。
	nonWheelRe = regexp.MustCompile(`^(sdist|archive|vcs|directory) = `)
	// wheelsInlineRe は1行の `wheels = [...]`。
	wheelsInlineRe = regexp.MustCompile(`^wheels = \[(.*)\]$`)
	// wheelItemRe は複数行の wheels の1要素の行。
	wheelItemRe = regexp.MustCompile(`^    (\{.*\}),?$`)
	// quotedRe は TOML の基本文字列（エスケープを含まないもの）。
	quotedRe = regexp.MustCompile(`^"([^"\\]*)"$`)
	sizeRe   = regexp.MustCompile(`^[0-9]+$`)
	sha256Re = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// lockPackage は lockfile の [[packages]] の1件です。
type lockPackage struct {
	line     int
	name     string
	version  string
	wheels   []wheel
	nonWheel []string
}

// wheel は wheels の1要素です。
type wheel struct {
	url      string
	uploaded time.Time
	sha256   string
}

// parseIn は .in の `==` の宣言を、PEP 503 で正規化した名前から版への対応で返します。extras は外す。
// 宣言が0件の .in は、照合が何も比べないまま通るので失敗にする。
func parseIn(b []byte) (map[string]string, error) {
	direct := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for lineNo := 1; sc.Scan(); lineNo++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		m := inLineRe.FindStringSubmatch(line)
		if m == nil {
			return nil, xerrors.Wrapf(errInLine, "%d行目: %s", lineNo, line)
		}
		name := normalizeName(m[1])
		if _, dup := direct[name]; dup {
			return nil, xerrors.Wrapf(errInLine, "%d行目: %s の重複", lineNo, name)
		}
		direct[name] = m[2]
	}
	if err := sc.Err(); err != nil {
		return nil, xerrors.Wrap(err, ".in の走査")
	}
	if len(direct) == 0 {
		return nil, errNoDirect
	}

	return direct, nil
}

// normalizeName は PEP 503 の正規化をします。
func normalizeName(name string) string {
	return strings.ToLower(nameSepRe.ReplaceAllString(name, "-"))
}

// parseLock は `uv pip compile --format pylock.toml` が書く形の lockfile を読みます。
//
// 読むのはその形だけで、知らない行はエラーにします（ADR-0702 決定14）。読み飛ばすと、その配布物は照合されないまま
// 入る。wheel 以外の配布物の key は読めない行ではなく、照合で落とすために控える。
func parseLock(b []byte) ([]lockPackage, error) {
	var (
		pkgs     []lockPackage
		cur      *lockPackage
		seen     map[string]bool
		inWheels bool
		empty    bool
	)
	top := map[string]bool{}
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for lineNo := 1; sc.Scan(); lineNo++ {
		line := sc.Text()
		where := strconv.Itoa(lineNo) + "行目: " + line
		if inWheels {
			if line == "]" {
				inWheels = false

				continue
			}
			m := wheelItemRe.FindStringSubmatch(line)
			if m == nil {
				return nil, xerrors.Wrap(errLockLine, where)
			}
			w, err := parseWheel(m[1])
			if err != nil {
				return nil, xerrors.Wrap(err, where)
			}
			cur.wheels = append(cur.wheels, w)

			continue
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if line == "[[packages]]" {
			if empty {
				return nil, xerrors.Wrap(errLockLine, "packages = [] の後の [[packages]] "+where)
			}
			pkgs = append(pkgs, lockPackage{line: lineNo})
			cur, seen = &pkgs[len(pkgs)-1], map[string]bool{}

			continue
		}
		if cur == nil {
			if err := topLine(line, top, &empty); err != nil {
				return nil, xerrors.Wrap(err, where)
			}

			continue
		}
		if m := nonWheelRe.FindStringSubmatch(line); m != nil {
			cur.nonWheel = append(cur.nonWheel, m[1])

			continue
		}
		key, inline, err := packageLine(cur, line)
		if err != nil {
			return nil, xerrors.Wrap(err, where)
		}
		if seen[key] {
			return nil, xerrors.Wrap(errLockLine, key+" の重複 "+where)
		}
		seen[key] = true
		if key == "wheels" && !inline {
			inWheels = true
		}
	}
	if err := sc.Err(); err != nil {
		return nil, xerrors.Wrap(err, "lockfile の走査")
	}
	if inWheels {
		return nil, xerrors.Wrap(errLockLine, "wheels の ] がありません")
	}
	if !top["lock-version"] {
		return nil, xerrors.Wrap(errLockLine, "lock-version がありません")
	}

	return pkgs, nil
}

// topLine は、[[packages]] より前の1行を読みます。empty は `packages = []` を見たかどうかです。
func topLine(line string, top map[string]bool, empty *bool) error {
	if line == "packages = []" {
		if *empty {
			return xerrors.Wrap(errLockLine, "packages の重複")
		}
		*empty = true

		return nil
	}
	m := topStringRe.FindStringSubmatch(line)
	if m == nil {
		return errLockLine
	}
	if top[m[1]] {
		return xerrors.Wrap(errLockLine, m[1]+" の重複")
	}
	top[m[1]] = true
	if m[1] == "lock-version" && m[2] != lockVersion {
		return xerrors.Wrap(errLockLine, "読める lock-version は "+lockVersion+" だけです")
	}

	return nil
}

// packageLine は、[[packages]] の中の1行を cur へ書き、その key を返します。inline は wheels が1行で閉じたかどうかです。
func packageLine(cur *lockPackage, line string) (key string, inline bool, err error) {
	if m := pkgStringRe.FindStringSubmatch(line); m != nil {
		switch m[1] {
		case "name":
			cur.name = m[2]
		case "version":
			cur.version = m[2]
		}

		return m[1], false, nil
	}
	if line == "wheels = [" {
		return "wheels", false, nil
	}
	m := wheelsInlineRe.FindStringSubmatch(line)
	if m == nil {
		return "", false, errLockLine
	}
	items, err := splitTop(m[1])
	if err != nil {
		return "", false, err
	}
	for _, item := range items {
		w, err := parseWheel(item)
		if err != nil {
			return "", false, err
		}
		cur.wheels = append(cur.wheels, w)
	}

	return "wheels", true, nil
}

// parseWheel は wheels の1要素 `{ url = "...", upload-time = ..., size = N, hashes = { sha256 = "..." } }` を読みます。
// 欠けた欄は空のまま返し、照合（verify）が専用のエラーで落とす。知らない欄はエラーにする。
func parseWheel(s string) (wheel, error) {
	fields, err := parseInline(s)
	if err != nil {
		return wheel{}, err
	}
	var w wheel
	for k, v := range fields {
		switch k {
		case "url":
			if w.url, err = unquote(v); err != nil {
				return wheel{}, xerrors.Wrap(err, "url")
			}
		case "upload-time":
			if w.uploaded, err = time.Parse(time.RFC3339Nano, v); err != nil {
				return wheel{}, xerrors.Wrapf(errLockLine, "upload-time %s", v)
			}
		case "size":
			if !sizeRe.MatchString(v) {
				return wheel{}, xerrors.Wrapf(errLockLine, "size %s", v)
			}
		case "hashes":
			hashes, err := parseInline(v)
			if err != nil {
				return wheel{}, xerrors.Wrap(err, "hashes")
			}
			for alg, h := range hashes {
				if alg != "sha256" {
					return wheel{}, xerrors.Wrap(errLockLine, "知らないハッシュ "+alg)
				}
				if w.sha256, err = unquote(h); err != nil {
					return wheel{}, xerrors.Wrap(err, "sha256")
				}
			}
		default:
			return wheel{}, xerrors.Wrap(errLockLine, "wheel の知らない欄 "+k)
		}
	}

	return w, nil
}

// parseInline は1行のインラインテーブル `{ k = v, ... }` を key から値の字面への対応で返します。値の中の入れ子の
// テーブルと文字列の中の `,` では区切らない。
func parseInline(s string) (map[string]string, error) {
	if !strings.HasPrefix(s, "{") || !strings.HasSuffix(s, "}") {
		return nil, xerrors.Wrap(errLockLine, s)
	}
	parts, err := splitTop(strings.TrimSpace(s[1 : len(s)-1]))
	if err != nil {
		return nil, err
	}
	fields := map[string]string{}
	for _, p := range parts {
		k, v, ok := strings.Cut(p, " = ")
		if !ok || k == "" || v == "" {
			return nil, xerrors.Wrap(errLockLine, p)
		}
		if _, dup := fields[k]; dup {
			return nil, xerrors.Wrap(errLockLine, k+" の重複")
		}
		fields[k] = v
	}

	return fields, nil
}

// splitTop は s を、入れ子の `{}` と文字列の外の `,` で区切り、前後の空白を落として返します。空の s は0件です。
// 括弧か引用符が閉じていなければエラーにする。
func splitTop(s string) ([]string, error) {
	var (
		parts []string
		depth int
		quote bool
		start int
	)
	for i := range len(s) {
		switch c := s[i]; {
		case c == '"':
			quote = !quote
		case quote:
		case c == '{':
			depth++
		case c == '}':
			depth--
			if depth < 0 {
				return nil, xerrors.Wrap(errLockLine, s)
			}
		case c == ',' && depth == 0:
			parts = append(parts, strings.TrimSpace(s[start:i]))
			start = i + 1
		}
	}
	if quote || depth != 0 {
		return nil, xerrors.Wrap(errLockLine, s)
	}
	// 末尾の `,` の後が空なのは許し、`a, , b` の空の要素は許さない。
	if last := strings.TrimSpace(s[start:]); last != "" {
		parts = append(parts, last)
	}
	for _, p := range parts {
		if p == "" {
			return nil, xerrors.Wrap(errLockLine, s)
		}
	}

	return parts, nil
}

// unquote は TOML の基本文字列の中身を返します。エスケープを含むものは uv が書かない形として落とす。
func unquote(v string) (string, error) {
	m := quotedRe.FindStringSubmatch(v)
	if m == nil {
		return "", xerrors.Wrap(errLockLine, v)
	}

	return m[1], nil
}

// verify は lockfile を読み、全パッケージが wheel だけ・sha256 と公開時刻つきであること、.in の直接の依存が
// 同じ版で載っていること、直接の依存でないパッケージの wheel が now から窓の内に公開されていないことを検証し、
// パッケージの件数を返します。内容の違反はすべて集めて返す（xerrors.Is で個々の種類に届く）。
func verify(lock []byte, direct map[string]string, now time.Time) (int, error) {
	if len(direct) == 0 {
		return 0, errNoDirect
	}
	pkgs, err := parseLock(lock)
	if err != nil {
		return 0, err
	}
	if len(pkgs) == 0 {
		return 0, errNoPackages
	}
	cutoff := now.Add(-window)
	var errs []error
	found := map[string][]string{}
	for _, p := range pkgs {
		where := fmt.Sprintf("%d行目の %s", p.line, p.name)
		if p.name == "" || p.version == "" {
			errs = append(errs, xerrors.Wrap(errPackageField, where))

			continue
		}
		name := normalizeName(p.name)
		found[name] = append(found[name], p.version)
		for _, k := range p.nonWheel {
			errs = append(errs, xerrors.Wrapf(errNotWheel, "%s: %s", where, k))
		}
		if len(p.wheels) == 0 {
			errs = append(errs, xerrors.Wrap(errNoWheels, where))
		}
		_, isDirect := direct[name]
		for _, w := range p.wheels {
			if u, err := url.Parse(w.url); err != nil || w.url == "" || !strings.HasSuffix(u.Path, ".whl") {
				errs = append(errs, xerrors.Wrapf(errNotWheel, "%s: %q", where, w.url))
			}
			if !sha256Re.MatchString(w.sha256) {
				errs = append(errs, xerrors.Wrapf(errNoHash, "%s: %s", where, w.url))
			}
			switch {
			case w.uploaded.IsZero():
				errs = append(errs, xerrors.Wrapf(errNoUploadTime, "%s: %s", where, w.url))
			case !isDirect && w.uploaded.After(cutoff):
				errs = append(errs, xerrors.Wrapf(errTooNew, "%s: %s は %s に公開（窓の境は %s）",
					where, w.url, w.uploaded.UTC().Format(time.RFC3339), cutoff.UTC().Format(time.RFC3339)))
			}
		}
	}
	names := make([]string, 0, len(direct))
	for name := range direct {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		vers := found[name]
		if len(vers) == 0 {
			errs = append(errs, xerrors.Wrapf(errLockDrift, "%s が lockfile にありません", name))
		}
		for _, v := range vers {
			if v != direct[name] {
				errs = append(errs, xerrors.Wrapf(errLockDrift, "%s: .in は %s、lockfile は %s", name, direct[name], v))
			}
		}
	}

	return len(pkgs), xerrors.Join(errs...)
}
