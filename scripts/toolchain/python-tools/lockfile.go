package main

import (
	"bufio"
	"bytes"
	"fmt"
	"maps"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"scripts/lib/cooldown"
	"scripts/lib/xerrors"
)

// window は、推移的な依存に掛ける供給網の窓です（ADR-0503 決定18）。
const window = cooldown.RegistryWindowDays * 24 * time.Hour

// lockVersion は、読める pylock.toml の lock-version です。形が変われば知らない行として落ちるとは限らないので、版で止める。
const lockVersion = "1.0"

var (
	errLockLine          = xerrors.New("lockfile に解釈できない行があります")
	errNoPackages        = xerrors.New("lockfile にパッケージが1つもありません")
	errPackageField      = xerrors.New("lockfile のパッケージに name か version がありません")
	errNoWheels          = xerrors.New("lockfile のパッケージに wheel がありません")
	errNotWheel          = xerrors.New("lockfile に wheel 以外の配布物があります")
	errNoHash            = xerrors.New("lockfile の wheel に sha256 のハッシュがありません")
	errNoUploadTime      = xerrors.New("lockfile の wheel に公開時刻がありません")
	errLockDrift         = xerrors.New("lockfile が .in の宣言とずれています")
	errTooNew            = xerrors.New("推移的な依存の wheel が供給網の窓より新しい")
	errInLine            = xerrors.New(".in に解釈できない行があります")
	errNoDirect          = xerrors.New(".in に == の宣言が1つもありません")
	errRequirementsDrift = xerrors.New("lockfile の requirements の行が .in の宣言とずれています（make py-lock）")
	errLockfileName      = xerrors.New("lockfile の名前が PEP 751 の形（pylock.toml か pylock.<name>.toml）ではありません")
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
	inLineRe = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9._-]*)(?:\[([A-Za-z0-9._,-]+)\])?==([A-Za-z0-9.+!_-]+)$`)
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
	// requirementsRe は、lock が lockfile の1行目に書く .in の宣言の正規形。
	requirementsRe = regexp.MustCompile(`^` + regexp.QuoteMeta(requirementsPrefix) + `"([^"\\]*)"$`)
	// wheelItemRe は複数行の wheels の1要素の行。uv はどの要素にも末尾の , を付けるので、無い行は uv の書いた形でない
	wheelItemRe = regexp.MustCompile(`^    (\{.*\}),$`)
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

// requirementsPrefix は、lock が lockfile の1行目に書く、.in の宣言の正規形の行の前置きです。
const requirementsPrefix = "# python-tools: requirements = "

// declaration は .in の宣言です。
type declaration struct {
	// direct は、PEP 503 で正規化した直接の依存の名前から版への対応。
	direct map[string]string
	// requirements は宣言の正規形。名前と extras を正規化し、extras を整列した `name[extras]==version` を整列して "; " で繋ぐ。
	// 版だけを比べると extras だけの変更（推移的な依存の増減）を見落とすので、lockfile の1行目と比べる。
	requirements string
}

// lockFile は lockfile を読んだ結果です。
type lockFile struct {
	requirements    string
	hasRequirements bool
	packages        []lockPackage
}

// requirementsLine は、lockfile の1行目に書く requirements の行です。
func requirementsLine(requirements string) string {
	return requirementsPrefix + `"` + requirements + `"`
}

// parseIn は .in の `==` の宣言を読みます。
// 宣言が0件の .in は、照合が何も比べないまま通るので失敗にする。
func parseIn(b []byte) (declaration, error) {
	direct := map[string]string{}
	var reqs []string
	sc := bufio.NewScanner(bytes.NewReader(b))
	for lineNo := 1; sc.Scan(); lineNo++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		m := inLineRe.FindStringSubmatch(line)
		if m == nil {
			return declaration{}, xerrors.Wrapf(errInLine, "%d行目: %s", lineNo, line)
		}
		name := normalizeName(m[1])
		if _, dup := direct[name]; dup {
			return declaration{}, xerrors.Wrapf(errInLine, "%d行目: %s の重複", lineNo, name)
		}
		direct[name] = m[3]
		extras, err := extrasSuffix(m[2], lineNo)
		if err != nil {
			return declaration{}, err
		}
		reqs = append(reqs, name+extras+"=="+m[3])
	}
	if err := sc.Err(); err != nil {
		return declaration{}, xerrors.Wrap(err, ".in の走査")
	}
	if len(direct) == 0 {
		return declaration{}, errNoDirect
	}
	sort.Strings(reqs)

	return declaration{direct: direct, requirements: strings.Join(reqs, "; ")}, nil
}

// extrasSuffix は .in の lineNo 行目の extras の字面 raw（`a,b`）を正規化して並べ替えた `[a,b]` を返します。raw が空なら
// 空を返し、空の extra があれば errInLine で落とす。
func extrasSuffix(raw string, lineNo int) (string, error) {
	if raw == "" {
		return "", nil
	}
	extras := strings.Split(raw, ",")
	for i, e := range extras {
		if e == "" {
			return "", xerrors.Wrapf(errInLine, "%d行目: 空の extra", lineNo)
		}
		extras[i] = normalizeName(e)
	}
	sort.Strings(extras)

	return "[" + strings.Join(extras, ",") + "]", nil
}

// normalizeName は PEP 503 の正規化をします。
func normalizeName(name string) string {
	return strings.ToLower(nameSepRe.ReplaceAllString(name, "-"))
}

// parseLock は `uv pip compile --format pylock.toml` が書く形の lockfile を読みます。
//
// 読むのはその形だけで、知らない行はエラーにします（ADR-0702 決定14）。読み飛ばすと、その配布物は照合されないまま
// 入る。wheel 以外の配布物の key は読めない行ではなく、照合で落とすために控える。コメントは1行目の requirements の行
// だけを受け、それ以外のコメントは読めない行とする。
func parseLock(b []byte) (lockFile, error) {
	p := lockParser{top: map[string]bool{}}
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for lineNo := 1; sc.Scan(); lineNo++ {
		if err := p.line(lineNo, sc.Text()); err != nil {
			return lockFile{}, err
		}
	}
	if err := sc.Err(); err != nil {
		return lockFile{}, xerrors.Wrap(err, "lockfile の走査")
	}
	if p.inWheels {
		return lockFile{}, xerrors.Wrap(errLockLine, "wheels の ] がありません")
	}
	if !p.top["lock-version"] {
		return lockFile{}, xerrors.Wrap(errLockLine, "lock-version がありません")
	}

	return lockFile{requirements: p.req, hasRequirements: p.hasReq, packages: p.pkgs}, nil
}

// lockParser は parseLock が lockfile を1行ずつ読む間の状態です。cur は読んでいる [[packages]]（まだ無ければ nil）、
// seen は cur で見た key、inWheels は複数行の wheels の中か、empty は `packages = []` を見たか、top は
// [[packages]] より前で見た key です。
type lockParser struct {
	pkgs     []lockPackage
	cur      *lockPackage
	seen     map[string]bool
	inWheels bool
	empty    bool
	req      string
	hasReq   bool
	top      map[string]bool
}

// line は lockfile の lineNo 行目 line を読み、状態を進めます。誤りには行番号と行を添える。
func (p *lockParser) line(lineNo int, line string) error {
	where := strconv.Itoa(lineNo) + "行目: " + line
	switch {
	case p.inWheels:
		return p.wheelLine(line, where)
	case strings.HasPrefix(line, "#"):
		return p.commentLine(lineNo, line, where)
	case line == "":
		return nil
	case line == "[[packages]]":
		return p.startPackage(lineNo, where)
	case p.cur == nil:
		if err := topLine(line, p.top, &p.empty); err != nil {
			return xerrors.Wrap(err, where)
		}

		return nil
	}

	return p.packageBodyLine(line, where)
}

// wheelLine は複数行の wheels の中の1行を読みます。`]` なら wheels を閉じ、それ以外は wheel の1要素として cur へ足す。
func (p *lockParser) wheelLine(line, where string) error {
	if line == "]" {
		p.inWheels = false

		return nil
	}
	m := wheelItemRe.FindStringSubmatch(line)
	if m == nil {
		return xerrors.Wrap(errLockLine, where)
	}
	w, err := parseWheel(m[1])
	if err != nil {
		return xerrors.Wrap(err, where)
	}
	p.cur.wheels = append(p.cur.wheels, w)

	return nil
}

// commentLine はコメントの行を読みます。受けるのは1行目の requirements の行だけである。
func (p *lockParser) commentLine(lineNo int, line, where string) error {
	m := requirementsRe.FindStringSubmatch(line)
	if m == nil {
		return xerrors.Wrap(errLockLine, "1行目の requirements の行のほかにコメントは書けません "+where)
	}
	if lineNo != 1 {
		return xerrors.Wrap(errRequirementsDrift, "requirements の行は1行目に1つだけ書けます "+where)
	}
	p.req, p.hasReq = m[1], true

	return nil
}

// startPackage は lineNo 行目の [[packages]] で新しいパッケージを始めます。`packages = []` の後なら落とす。
func (p *lockParser) startPackage(lineNo int, where string) error {
	if p.empty {
		return xerrors.Wrap(errLockLine, "packages = [] の後の [[packages]] "+where)
	}
	p.pkgs = append(p.pkgs, lockPackage{line: lineNo})
	p.cur, p.seen = &p.pkgs[len(p.pkgs)-1], map[string]bool{}

	return nil
}

// packageBodyLine は [[packages]] の中の1行を cur へ読みます。wheel 以外の配布物の key は照合で落とすために控え、
// 同じ key の2度目は落とす。
func (p *lockParser) packageBodyLine(line, where string) error {
	if m := nonWheelRe.FindStringSubmatch(line); m != nil {
		p.cur.nonWheel = append(p.cur.nonWheel, m[1])

		return nil
	}
	key, inline, err := packageLine(p.cur, line)
	if err != nil {
		return xerrors.Wrap(err, where)
	}
	if p.seen[key] {
		return xerrors.Wrap(errLockLine, key+" の重複 "+where)
	}
	p.seen[key] = true
	if key == "wheels" && !inline {
		p.inWheels = true
	}

	return nil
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
// 同じ版で載っていること、1行目の requirements の行が .in の宣言の正規形と一致すること、直接の依存でない
// パッケージの wheel が now から窓の内に公開されていないことを検証し、パッケージの件数を返します。内容の違反は
// すべて集めて返す（xerrors.Is で個々の種類に届く）。
func verify(lock []byte, decl declaration, now time.Time) (int, error) {
	direct := decl.direct
	if len(direct) == 0 {
		return 0, errNoDirect
	}
	lf, err := parseLock(lock)
	if err != nil {
		return 0, err
	}
	pkgs := lf.packages
	if len(pkgs) == 0 {
		return 0, errNoPackages
	}
	cutoff := now.Add(-window)
	var errs []error
	switch {
	case !lf.hasRequirements:
		errs = append(errs, xerrors.Wrap(errRequirementsDrift, "1行目に requirements の行がありません"))
	case lf.requirements != decl.requirements:
		errs = append(errs, xerrors.Wrapf(errRequirementsDrift, ".in は %q、lockfile は %q", decl.requirements, lf.requirements))
	}
	found := map[string][]string{}
	for _, p := range pkgs {
		where := fmt.Sprintf("%d行目の %s", p.line, p.name)
		if p.name == "" || p.version == "" {
			errs = append(errs, xerrors.Wrap(errPackageField, where))

			continue
		}
		name := normalizeName(p.name)
		found[name] = append(found[name], p.version)
		_, isDirect := direct[name]
		errs = append(errs, packageErrs(p, where, isDirect, cutoff)...)
	}
	errs = append(errs, directDriftErrs(direct, found)...)

	return len(pkgs), xerrors.Join(errs...)
}

// whereDetail は、違反の置き場 where に、違反した配布物の key か URL を添える書式です。
const whereDetail = "%s: %s"

// packageErrs は、置き場 where のパッケージ p の配布物が wheel だけで、どの wheel も sha256 と公開時刻を持ち、
// 直接の依存でなければ cutoff より後に公開されていないことを確かめ、違反をすべて返します。
func packageErrs(p lockPackage, where string, isDirect bool, cutoff time.Time) []error {
	var errs []error
	for _, k := range p.nonWheel {
		errs = append(errs, xerrors.Wrapf(errNotWheel, whereDetail, where, k))
	}
	if len(p.wheels) == 0 {
		errs = append(errs, xerrors.Wrap(errNoWheels, where))
	}
	for _, w := range p.wheels {
		errs = append(errs, wheelErrs(w, where, isDirect, cutoff)...)
	}

	return errs
}

// wheelErrs は、置き場 where の wheel w の URL が .whl を指し、sha256 と公開時刻を持ち、isDirect でなければ cutoff より
// 後に公開されていないことを確かめ、違反をすべて返します。
func wheelErrs(w wheel, where string, isDirect bool, cutoff time.Time) []error {
	var errs []error
	if u, err := url.Parse(w.url); err != nil || w.url == "" || !strings.HasSuffix(u.Path, ".whl") {
		errs = append(errs, xerrors.Wrapf(errNotWheel, "%s: %q", where, w.url))
	}
	if !sha256Re.MatchString(w.sha256) {
		errs = append(errs, xerrors.Wrapf(errNoHash, whereDetail, where, w.url))
	}
	switch {
	case w.uploaded.IsZero():
		errs = append(errs, xerrors.Wrapf(errNoUploadTime, whereDetail, where, w.url))
	case !isDirect && w.uploaded.After(cutoff):
		errs = append(errs, xerrors.Wrapf(errTooNew, "%s: %s は %s に公開（窓の境は %s）",
			where, w.url, w.uploaded.UTC().Format(time.RFC3339), cutoff.UTC().Format(time.RFC3339)))
	}

	return errs
}

// directDriftErrs は、.in の直接の依存 direct のどれもが lockfile の版 found に宣言と同じ版だけで載っていることを、
// 名前の順に確かめ、違反をすべて返します。
func directDriftErrs(direct map[string]string, found map[string][]string) []error {
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(direct)) {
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

	return errs
}
