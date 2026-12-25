package main

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"scripts/lib/checksdecl"
	"scripts/lib/removaltouch"
	"scripts/lib/xerrors"
)

var (
	// errPatch は、差分を、変更したファイルごとの行の範囲として解釈できないことを表す。gate は走るべき検査の集合を
	// 決められない（ADR-0603 決定18）。
	errPatch = xerrors.New("差分を解釈できません")
	// errNoScope は、select の検査があるのに、読むべき木に取り除きの範囲の宣言が無いことを表す。
	errNoScope = xerrors.New("取り除きの範囲の宣言がありません")

	hunkRe = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)
)

func hasSelect(d checksdecl.Decl) bool {
	return slices.ContainsFunc(d.Checks, func(c checksdecl.Check) bool { return c.Select != "" })
}

// removalTouched は、base...head の変更が取り除きに関わるかの理由を返す（ADR-0603 決定17）。範囲の宣言は、base の宣言が
// select の検査を持つ（baseSelect）なら base の commit declRev から読み、持たないとき（select の検査を足す Pull Request）
// だけ head から読む —— base の読み取りに失敗したからといって head へ落とすと、Pull Request が範囲を狭められる。差分は
// changedFiles が返したファイル files と1件ずつ突き合わせ、食い違えば errPatch にする。
func removalTouched(g gitReader, baseSelect bool, declRev, base, head string, files []string) ([]removaltouch.Reason, error) {
	rev := declRev
	if !baseSelect {
		rev = head
	}
	scope, err := readScope(g, rev)
	if err != nil {
		return nil, err
	}
	mb, err := g.mergeBase(base, head)
	if err != nil {
		return nil, err
	}
	raw, err := g.patch(base + "..." + head)
	if err != nil {
		return nil, err
	}
	sections, err := parsePatch(string(raw))
	if err != nil {
		return nil, err
	}
	if err := sameFiles(files, sections); err != nil {
		return nil, err
	}
	changes := make([]removaltouch.FileChange, 0, len(sections))
	for _, s := range sections {
		fc, err := fileChange(g, scope, mb, head, s)
		if err != nil {
			return nil, err
		}
		changes = append(changes, fc)
	}
	return removaltouch.Judge(scope, changes), nil
}

// prChange は、変更したファイル files の変更が取り除きに関わるかを、merge の結果の木の宣言 tree か base の commit の
// 宣言 base に select の検査があるときだけ判定し、gate が検査を選ぶ入力と、出力に添える行を返す。
func prChange(g gitReader, tree, base checksdecl.Decl, o options, files []string) (checksdecl.Change, []string, error) {
	ch := checksdecl.Change{Files: files}
	if !hasSelect(tree) && !hasSelect(base) {
		return ch, nil, nil
	}
	reasons, err := removalTouched(g, hasSelect(base), o.declRev, o.base, o.head, files)
	if err != nil {
		return checksdecl.Change{}, nil, err
	}
	ch.RemovalTouched = len(reasons) > 0
	return ch, []string{removalNote(reasons)}, nil
}

func readScope(g gitReader, rev string) (removaltouch.Scope, error) {
	raw, err := g.show(rev, removaltouch.File)
	if err != nil {
		return removaltouch.Scope{}, xerrors.Wrapf(errNoScope, "%s:%s: %v", rev, removaltouch.File, err)
	}
	s, err := removaltouch.ParseScope(raw)
	if err != nil {
		return removaltouch.Scope{}, xerrors.Wrap(err, removaltouch.File)
	}
	return s, nil
}

// section は、差分のファイル1つ。
type section struct {
	path string
	// body は、ファイルの中身の差分（--- と +++ の行）があったこと。中身の差分があるのに hunk が無ければ読めていない。
	body bool
	// emptyIndex は、index の行が空の中身どうし（足すか消すのが空のファイル）を指すこと。ほかの index の行は中身の差分を伴う。
	index      bool
	emptyIndex bool
	hunks      int
	added      bool
	deleted    bool
	binary     bool
	baseLines  []removaltouch.Range
	headLines  []removaltouch.Range
}

// parsePatch は、[patchArgs] の差分をファイルごとに分ける。rename を分けた差分では、ヘッダの a/ と b/ のパスは同じで、
// 長さからパスを切り出せる。hunk の本文の消した行と足した行の数は見出しの数と突き合わせる。引用符で囲まれたパス、読めない
// hunk の見出し、見出しと本文の行数の食い違い、中身の差分（--- の行）があるのに hunk が無いファイルは errPatch にする。
func parsePatch(raw string) ([]section, error) {
	var p patchParser
	for _, line := range strings.Split(raw, "\n") {
		var err error
		if p.open() {
			err = p.bodyLine(line)
		} else {
			err = p.headLine(line)
		}
		if err != nil {
			return nil, err
		}
	}
	return p.finish()
}

// patchParser は、[parsePatch] が読んでいる途中の状態。minus と plus は、開いている hunk の本文の、まだ読んでいない
// 消した行と足した行の数。
type patchParser struct {
	out         []section
	minus, plus int
}

func (p *patchParser) open() bool { return p.minus > 0 || p.plus > 0 }

func (p *patchParser) cur() *section { return &p.out[len(p.out)-1] }

// bodyLine は、開いている hunk の本文の1行を数える。
func (p *patchParser) bodyLine(line string) error {
	switch {
	case strings.HasPrefix(line, "-") && p.minus > 0:
		p.minus--
	case strings.HasPrefix(line, "+") && p.plus > 0:
		p.plus--
	case strings.HasPrefix(line, "\\"):
	default:
		return xerrors.Wrapf(errPatch, "%s: hunk の本文の行数が見出しと合いません: %q", p.cur().path, line)
	}
	return nil
}

// headLine は、hunk の外の1行（ファイルの見出し・その属性・hunk の見出し）を読む。
func (p *patchParser) headLine(line string) error {
	switch {
	case len(p.out) > 0 && hasHunk(*p.cur()) && line != "" && strings.ContainsAny(line[:1], "+- "):
		return xerrors.Wrapf(errPatch, "%s: hunk の本文の行数が見出しと合いません: %q", p.cur().path, line)
	case strings.HasPrefix(line, "diff --git "):
		path, err := headerPath(strings.TrimPrefix(line, "diff --git "))
		if err != nil {
			return err
		}
		p.out = append(p.out, section{path: path})
	case len(p.out) == 0:
		if line != "" {
			return xerrors.Wrapf(errPatch, "ファイルの見出しの前に行があります: %q", line)
		}
	case strings.HasPrefix(line, "@@"):
		return p.hunkLine(line)
	default:
		p.cur().attribute(line)
	}
	return nil
}

// hunkLine は、hunk の見出しを読み、本文の行数を数え始める。
func (p *patchParser) hunkLine(line string) error {
	b, h, err := parseHunk(line)
	if err != nil {
		return err
	}
	cur := p.cur()
	if b.Count == 0 && h.Count == 0 {
		return xerrors.Wrapf(errPatch, "%s: 行を変えない hunk です: %q", cur.path, line)
	}
	cur.hunks++
	if b.Count > 0 {
		cur.baseLines = append(cur.baseLines, b)
	}
	if h.Count > 0 {
		cur.headLines = append(cur.headLines, h)
	}
	p.minus, p.plus = b.Count, h.Count
	return nil
}

// finish は、読み終えた差分を返す。hunk の本文が途中で終わっているか、中身の差分に hunk が無ければ errPatch。
func (p *patchParser) finish() ([]section, error) {
	if p.open() {
		return nil, xerrors.Wrapf(errPatch, "%s: hunk の本文が途中で終わっています", p.cur().path)
	}
	for _, s := range p.out {
		if (s.body || (s.index && !s.emptyIndex)) && !s.binary && s.hunks == 0 {
			return nil, xerrors.Wrapf(errPatch, "%s: 中身の差分に hunk がありません", s.path)
		}
	}
	return p.out, nil
}

// attribute は、ファイルの見出しに続く属性の行（足した・消したファイル、中身の差分、index、バイナリ）を写す。ほかの行は読み飛ばす。
func (s *section) attribute(line string) {
	switch {
	case strings.HasPrefix(line, "new file mode "):
		s.added = true
	case strings.HasPrefix(line, "deleted file mode "):
		s.deleted = true
	case strings.HasPrefix(line, "--- "):
		s.body = true
	case strings.HasPrefix(line, "index "):
		s.index = true
		s.emptyIndex = emptyIndex(strings.TrimPrefix(line, "index "))
	case strings.HasPrefix(line, "Binary files ") || line == "GIT binary patch":
		s.binary = true
	}
}

func hasHunk(s section) bool { return s.hunks > 0 }

// emptyBlob は、空の中身の blob の名前（[patchArgs] は --full-index で省かずに出させる）の頭。
const emptyBlob = "e69de29"

// emptyIndex は、index の行の値（"<旧>..<新>[ <mode>]"）が、無い中身と空の中身だけを指すかを返す。
func emptyIndex(v string) bool {
	ids, _, _ := strings.Cut(v, " ")
	a, b, ok := strings.Cut(ids, "..")
	empty := func(id string) bool {
		return id != "" && (strings.Trim(id, "0") == "" || strings.HasPrefix(id, emptyBlob))
	}
	return ok && empty(a) && empty(b)
}

func headerPath(rest string) (string, error) {
	n := len(rest)
	if strings.HasPrefix(rest, `"`) || n < 7 || (n-5)%2 != 0 {
		return "", xerrors.Wrapf(errPatch, "ファイルの見出しを読めません: %q", rest)
	}
	l := (n - 5) / 2
	a, b := rest[:2+l], rest[3+l:]
	if !strings.HasPrefix(a, "a/") || !strings.HasPrefix(b, "b/") || a[2:] != b[2:] {
		return "", xerrors.Wrapf(errPatch, "ファイルの見出しを読めません: %q", rest)
	}
	return a[2:], nil
}

func parseHunk(line string) (removaltouch.Range, removaltouch.Range, error) {
	m := hunkRe.FindStringSubmatch(line)
	if m == nil {
		return removaltouch.Range{}, removaltouch.Range{}, xerrors.Wrapf(errPatch, "hunk の見出しを読めません: %q", line)
	}
	num := func(s string) int {
		if s == "" {
			return 1
		}
		v, _ := strconv.Atoi(s)
		return v
	}
	return removaltouch.Range{Start: num(m[1]), Count: num(m[2])}, removaltouch.Range{Start: num(m[3]), Count: num(m[4])}, nil
}

// sameFiles は、差分のファイルが、changedFiles が返したファイルと同じ集合かを確かめる。
func sameFiles(files []string, sections []section) error {
	got := make([]string, 0, len(sections))
	for _, s := range sections {
		got = append(got, s.path)
	}
	want := slices.Sorted(slices.Values(files))
	slices.Sort(got)
	if !slices.Equal(want, got) {
		return xerrors.Wrapf(errPatch, "変更したファイル %d 件と、差分のファイル %d 件が食い違います", len(want), len(got))
	}
	return nil
}

// fileChange は、差分のファイル s の判定の入力を組み立てる。中身は、範囲の宣言のパスに当たらないときに、その側で行を変えたか、
// 行を変えずにモードだけを変えた（先の版の印を解釈できるかを見る）ときに読む。基点の版は merge-base mb から読む。hunk の
// 範囲が中身の行の数を超えれば errPatch にする —— 範囲の外の行は照らせない。
func fileChange(g gitReader, scope removaltouch.Scope, mb, head string, s section) (removaltouch.FileChange, error) {
	fc := removaltouch.FileChange{Path: s.path, BaseLines: s.baseLines, HeadLines: s.headLines, Binary: s.binary}
	if s.binary || slices.ContainsFunc(scope.Paths, func(p string) bool { return checksdecl.MatchGlob(p, s.path) }) {
		return fc, nil
	}
	modeOnly := len(s.baseLines) == 0 && len(s.headLines) == 0
	if len(s.baseLines) > 0 && !s.added {
		b, err := readSide(g, mb, s.path, s.baseLines)
		if err != nil {
			return removaltouch.FileChange{}, err
		}
		fc.Base = b
	}
	if (len(s.headLines) > 0 || modeOnly) && !s.deleted {
		b, err := readSide(g, head, s.path, s.headLines)
		if err != nil {
			return removaltouch.FileChange{}, err
		}
		fc.Head = b
	}
	return fc, nil
}

// readSide は、rev の path の中身を読み、範囲 ranges がその行の数に収まることを確かめる。
func readSide(g gitReader, rev, path string, ranges []removaltouch.Range) (string, error) {
	b, err := g.show(rev, path)
	if err != nil {
		return "", err
	}
	n := strings.Count(string(b), "\n")
	if len(b) > 0 && b[len(b)-1] != '\n' {
		n++
	}
	for _, r := range ranges {
		if r.Start < 1 || r.Start > n || r.Count > n-r.Start+1 {
			return "", xerrors.Wrapf(errPatch, "%s: hunk の範囲 %d+%d が %s の %d 行を超えます", path, r.Start, r.Count, rev, n)
		}
	}
	return string(b), nil
}

// removalNote は、判定の理由を、job の出力と表に添える1行にする。
func removalNote(reasons []removaltouch.Reason) string {
	if len(reasons) == 0 {
		return "取り除きに関わる: いいえ"
	}
	return fmt.Sprintf("取り除きに関わる: はい（%d ファイル。最初: %s）", len(reasons), reasons[0])
}
