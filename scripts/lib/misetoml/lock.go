package misetoml

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"scripts/lib/xerrors"
)

// LockFile は `mise lock` が書く lockfile の名前です。
const LockFile = "mise.lock"

// lockFormat は、読める mise.lock の lockfile_version です。形が変われば知らない行や key として落ちるとは限らない
// ので、版で止めます。
const lockFormat = "3"

// ErrInvalidLock は mise.lock に解釈できない行があった場合のエラー。
var ErrInvalidLock = xerrors.New("mise.lock に解釈できない行があります")

var (
	// lockEntryRe は道具の entry の見出し `[[tools.<key>]]`。
	lockEntryRe = regexp.MustCompile(`^\[\[tools\.(?:"([^"]+)"|(` + BareKeyPattern + `))\]\]$`)
	// lockPlatformRe は platform の見出し `[tools.<key>."platforms.<platform>"]`。
	lockPlatformRe = regexp.MustCompile(`^\[tools\.(?:"([^"]+)"|(` + BareKeyPattern + `))\."platforms\.([a-z0-9_-]+)"\]$`)
	// lockStringRe は `name = "値"`。
	lockStringRe = regexp.MustCompile(`^([a-z_]+)\s*=\s*"([^"]*)"$`)
	// lockArrayRe は1行の文字列の配列 `name = ["値", ...]`。
	lockArrayRe = regexp.MustCompile(`^([a-z_]+)\s*=\s*\[[^\]]*\]$`)
	// lockFormatRe は先頭の `lockfile_version = <整数>`。
	lockFormatRe = regexp.MustCompile(`^lockfile_version\s*=\s*([0-9]+)$`)
)

// LockEntry は mise.lock の道具1件です。
type LockEntry struct {
	// Key は mise.toml の [tools] のキーと同じ表記。
	Key string
	// Version は lock が固定した版。
	Version string
	// Backend は mise が解決した backend（`aqua:owner/repo` など）。
	Backend string
	// Platforms は platform の名前（`linux-x64` など）ごとの取得元。
	Platforms map[string]LockPlatform
}

// LockPlatform は1つの platform の取得元です。
type LockPlatform struct {
	URL      string
	Checksum string
}

// ParseLock は mise.lock の道具を、書かれた順で返します。
//
// 読むのは `mise lock` が書く形だけで、知らない行と知らない key はエラーにします（ADR-0702 決定14）。
// 読み飛ばすと、その取得元は検査されないまま CI が使います。同じ道具の entry が2つある lock も
// エラーにします —— mise.toml は道具ごとに1つの版しか宣言しません。
func ParseLock(content []byte) ([]LockEntry, error) {
	p := lockParser{seen: map[string]bool{}}
	sc := bufio.NewScanner(bytes.NewReader(content))
	for lineNo := 1; sc.Scan(); lineNo++ {
		line := strings.TrimSpace(sc.Text())
		where := strconv.Itoa(lineNo) + "行目: " + line
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if err := p.line(line, where); err != nil {
			return nil, err
		}
	}
	if err := sc.Err(); err != nil {
		return nil, xerrors.Wrap(err, "mise.lock の走査")
	}
	if err := p.finish(); err != nil {
		return nil, err
	}

	return p.entries, nil
}

// lockParser は、ParseLock が行を順に読む間の状態です。cur は読んでいる entry、platform は読んでいる platform の名前
// （entry の直下なら空）、format は lockfile_version を読んだか、seen は見た道具の key、fields は cur の中で見た key。
type lockParser struct {
	entries  []LockEntry
	cur      *LockEntry
	platform string
	format   bool
	seen     map[string]bool
	fields   map[string]bool
}

// line は、空でもコメントでもない1行を読みます。where は誤りに添える行の位置と中身です。
func (p *lockParser) line(line, where string) error {
	if m := lockEntryRe.FindStringSubmatch(line); m != nil {
		return p.entry(m[1]+m[2], where)
	}
	if m := lockPlatformRe.FindStringSubmatch(line); m != nil {
		return p.platformHeader(m[1]+m[2], m[3], where)
	}
	if p.cur == nil {
		return p.formatLine(line, where)
	}
	if err := lockField(p.cur, p.platform, line, p.fields); err != nil {
		return xerrors.Wrap(err, where)
	}

	return nil
}

// entry は、道具 key の entry を開きます。同じ道具の2つ目の entry は ErrInvalidLock。
func (p *lockParser) entry(key, where string) error {
	if p.seen[key] {
		return xerrors.Wrap(ErrInvalidLock, "道具の entry の重複 "+where)
	}
	p.seen[key] = true
	p.entries = append(p.entries, LockEntry{Key: key, Platforms: map[string]LockPlatform{}})
	p.cur, p.platform, p.fields = &p.entries[len(p.entries)-1], "", map[string]bool{}

	return nil
}

// platformHeader は、道具 key の platform の節を開きます。読んでいる entry と違う道具の節と、同じ platform の2つ目の節は
// ErrInvalidLock。
func (p *lockParser) platformHeader(key, platform, where string) error {
	if p.cur == nil || p.cur.Key != key {
		return xerrors.Wrap(ErrInvalidLock, "道具の entry の外の platform "+where)
	}
	if _, dup := p.cur.Platforms[platform]; dup {
		return xerrors.Wrap(ErrInvalidLock, "platform の重複 "+where)
	}
	p.platform = platform
	p.cur.Platforms[platform] = LockPlatform{}

	return nil
}

// formatLine は、最初の entry より前の行を lockfile_version として読みます。それ以外の行、2つ目の lockfile_version、
// lockFormat でない版は ErrInvalidLock。
func (p *lockParser) formatLine(line, where string) error {
	m := lockFormatRe.FindStringSubmatch(line)
	if m == nil || p.format {
		return xerrors.Wrap(ErrInvalidLock, where)
	}
	if m[1] != lockFormat {
		return xerrors.Wrap(ErrInvalidLock, "読める lockfile_version は "+lockFormat+" だけです "+where)
	}
	p.format = true

	return nil
}

// finish は、読み終えたときに lockfile_version が無いか、version か backend の無い entry が在れば ErrInvalidLock を
// 返します。
func (p *lockParser) finish() error {
	if !p.format {
		return xerrors.Wrap(ErrInvalidLock, "lockfile_version がありません")
	}
	for _, e := range p.entries {
		if e.Version == "" || e.Backend == "" {
			return xerrors.Wrap(ErrInvalidLock, e.Key+" に version か backend がありません")
		}
	}

	return nil
}

// lockField は entry か platform の中の1行を cur へ書きます。
func lockField(cur *LockEntry, platform, line string, seen map[string]bool) error {
	if platform == "" {
		if m := lockArrayRe.FindStringSubmatch(line); m != nil && m[1] == "specifiers" {
			return nil
		}
		m := lockStringRe.FindStringSubmatch(line)
		if m == nil {
			return ErrInvalidLock
		}
		if err := markSeen(seen, "", m[1]); err != nil {
			return err
		}
		switch m[1] {
		case "version":
			cur.Version = m[2]
		case "backend":
			cur.Backend = m[2]
		default:
			return xerrors.Wrap(ErrInvalidLock, "知らない key "+m[1])
		}

		return nil
	}

	m := lockStringRe.FindStringSubmatch(line)
	if m == nil {
		return ErrInvalidLock
	}
	if err := markSeen(seen, platform, m[1]); err != nil {
		return err
	}
	p := cur.Platforms[platform]
	switch m[1] {
	case "url":
		p.URL = m[2]
	case "checksum":
		p.Checksum = m[2]
	case "url_api", "provenance":
		// 取得には使わない（url_api は locked のとき引かず、provenance は lock の生成のときの記録）。
	default:
		return xerrors.Wrap(ErrInvalidLock, "知らない key "+m[1])
	}
	cur.Platforms[platform] = p

	return nil
}

// ParseLockFile は path を読んで ParseLock します。
func ParseLockFile(path string) ([]LockEntry, error) {
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return nil, xerrors.Wrap(err, path)
	}

	entries, err := ParseLock(data)
	if err != nil {
		return nil, xerrors.Wrap(err, path)
	}

	return entries, nil
}

// markSeen は、entry（platform が空）か platform の中で key を見たことを控え、2度目ならエラーにします。値が空でも
// 重複として数えます —— 値で見ると、空の値の後に書いた2つ目が黙って勝ちます。
func markSeen(seen map[string]bool, platform, key string) error {
	k := platform + "\x00" + key
	if seen[k] {
		return xerrors.Wrap(ErrInvalidLock, key+" の重複")
	}
	seen[k] = true

	return nil
}
