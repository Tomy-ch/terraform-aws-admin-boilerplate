// Package markers は、ファイルの中に置いた印を頭に、その区間を取り除く。
//
// 印はコメントの中に置く（`//`、`#`、`<!--` のあと）。名前空間ごとに次の形を持つ。
//
//	<ns>:begin … <ns>:end           印の行を含めて区間を消す。入れ子は深さで数える
//	<ns>:line                       その行を消す
//	<ns>:replace-begin … <ns>:replace-with … <ns>:replace-end
//	                                replace-with より前を消し、後ろの行を戻す
//
// replace-with の後ろの行は `= ` を付けたコメントで書く（`# = x`、`// = x`、`<!-- = x -->`）。
// 取り除くと、字下げを残してコメントと `= ` を外した行になる。replace-with は省いてよく、
// そのときは区間を消すだけになる。replace の区間は入れ子にできない。
//
// 名前空間に続く語が上のどれでもない印はエラーにする。綴りを誤った印は、黙って残ると
// 取り除いたはずの記述が残る。
package markers

import (
	"regexp"
	"strings"

	"scripts/lib/xerrors"
)

var (
	// ErrUnknownMarker は、名前空間に続く語が既知の形でない印があることを表す。
	ErrUnknownMarker = xerrors.New("解釈できない印があります")
	// ErrUnbalanced は、begin と end、または replace の印の対応が取れていないことを表す。
	ErrUnbalanced = xerrors.New("印の対応が取れていません")
	// ErrNestedReplace は、replace の区間の中に replace-begin があることを表す。
	ErrNestedReplace = xerrors.New("replace の区間は入れ子にできません")
	// ErrBadReplacement は、replace-with の後ろの行が `= ` の形のコメントでないことを表す。
	ErrBadReplacement = xerrors.New("replace-with の後ろの行が `= ` の形ではありません")
)

// 印の語。
const (
	kindBegin        = "begin"
	kindEnd          = "end"
	kindLine         = "line"
	kindReplaceBegin = "replace-begin"
	kindReplaceWith  = "replace-with"
	kindReplaceEnd   = "replace-end"
)

// stashed は、replace-with の後ろの1行。字下げ、コメント、`= ` の順に並ぶ。
var stashed = regexp.MustCompile(`^([ \t]*)(?:(?://|#)[ \t]*=[ \t]?(.*)|<!--[ \t]*=[ \t]?(.*?)[ \t]*-->)$`)

// Markers は、1つの名前空間の印を扱う。
type Markers struct {
	ns string
	re *regexp.Regexp
	// loose は、大文字小文字やコメント記号の違いを問わずに名前空間を探す。re が拾わずに loose が
	// 拾う行は、綴りの揺れた印である。
	loose *regexp.Regexp
}

// New は、名前空間 ns の印を扱う Markers を返します。
func New(ns string) Markers {
	return Markers{
		ns:    ns,
		re:    regexp.MustCompile(`(?://|#|<!--)[ \t]*` + regexp.QuoteMeta(ns) + `:([A-Za-z0-9_-]*)`),
		loose: regexp.MustCompile(`(?i)` + regexp.QuoteMeta(ns) + `[ \t]*:[a-z]`),
	}
}

// Count は、content にある印の数を返します。解釈できない印があればエラーを返します。
func (m Markers) Count(content string) (int, error) {
	n := 0
	for i, line := range strings.Split(content, "\n") {
		_, ok, err := m.kind(line)
		if err != nil {
			return 0, xerrors.Wrapf(err, "%d 行目", i+1)
		}
		if ok {
			n++
		}
	}
	return n, nil
}

// Strip は、content から印の区間を取り除いた内容を返します。
//
// 印の対応が取れない、解釈できない印がある、replace-with の後ろの行が `= ` の形でない、の
// いずれかならエラーを返し、内容は返しません。エラーには行番号を付けます。
func (m Markers) Strip(content string) (string, error) {
	lines := strings.Split(content, "\n")
	// CRLF のファイルは行末の \r を外して解釈し、書き戻すときに付け直す。
	crlf := strings.Contains(content, "\r\n")
	if crlf {
		for i := range lines {
			lines[i] = strings.TrimSuffix(lines[i], "\r")
		}
	}
	st := stripState{out: make([]string, 0, len(lines))}
	for i, line := range lines {
		no := i + 1
		kind, ok, err := m.kind(line)
		if err != nil {
			return "", xerrors.Wrapf(err, "%d 行目", no)
		}
		if st.replace != replaceOutside {
			err = st.inReplace(no, line, kind, ok)
		} else {
			err = st.outside(no, line, kind, ok)
		}
		if err != nil {
			return "", err
		}
	}
	if err := st.finish(); err != nil {
		return "", err
	}
	if crlf {
		return strings.Join(st.out, "\r\n"), nil
	}
	return strings.Join(st.out, "\n"), nil
}

// replace の区間の中での位置。
const (
	replaceOutside = iota // 区間の外
	replaceBefore         // replace-with より前
	replaceAfter          // replace-with より後ろ
)

// stripState は、Strip が行を順に読む間の状態。
type stripState struct {
	out []string
	// seam は、直前に行を取り除いたことを表す。取り除いた跡に空行が2つ並ぶのを避ける。
	seam         bool
	depth        int
	replace      int
	replaceStart int
	blockStart   int
}

// keep は、line を出力へ足す。取り除いた跡で、空行が2つ並ぶことになる空行は足さない。
func (s *stripState) keep(line string) {
	if s.seam && strings.TrimSpace(line) == "" && len(s.out) > 0 && strings.TrimSpace(s.out[len(s.out)-1]) == "" {
		return
	}
	s.seam = false
	s.out = append(s.out, line)
}

// inReplace は、replace の区間の中の no 行目（line、印なら ok と語 kind）を読む。replace-with の後ろの行は戻し、
// それより前の行は消す。区間の中の replace-begin は ErrNestedReplace、ほかの印の誤った並びは ErrUnbalanced、戻す行の
// 形の誤りは ErrBadReplacement。
func (s *stripState) inReplace(no int, line, kind string, ok bool) error {
	switch {
	case ok && kind == kindReplaceBegin:
		return xerrors.Wrapf(ErrNestedReplace, "%d 行目", no)
	case ok && kind == kindReplaceWith:
		if s.replace == replaceAfter {
			return xerrors.Wrapf(ErrUnbalanced, "%d 行目: replace-with が2回あります", no)
		}
		s.replace = replaceAfter
	case ok && kind == kindReplaceEnd:
		s.replace = replaceOutside
	case ok:
		return xerrors.Wrapf(ErrUnbalanced, "%d 行目: replace の区間の中に %s があります", no, kind)
	case s.replace == replaceAfter:
		restored, err := restore(line)
		if err != nil {
			return xerrors.Wrapf(err, "%d 行目", no)
		}
		if s.depth == 0 {
			s.keep(restored)
		}
	default:
		s.seam = true
	}
	return nil
}

// outside は、replace の区間の外の no 行目（line、印なら ok と語 kind）を読む。begin と end の深さを数え、深さ 0 の
// 印でない行を残す。begin の無い end と replace-begin の無い replace の印は ErrUnbalanced。
func (s *stripState) outside(no int, line, kind string, ok bool) error {
	switch {
	case ok && kind == kindBegin:
		s.seam = true
		if s.depth == 0 {
			s.blockStart = no
		}
		s.depth++
	case ok && kind == kindEnd:
		if s.depth == 0 {
			return xerrors.Wrapf(ErrUnbalanced, "%d 行目: begin の無い end です", no)
		}
		s.depth--
	case ok && kind == kindLine:
		s.seam = true
	case ok && kind == kindReplaceBegin:
		s.seam = true
		s.replace = replaceBefore
		s.replaceStart = no
	case ok:
		return xerrors.Wrapf(ErrUnbalanced, "%d 行目: replace-begin の無い %s です", no, kind)
	case s.depth == 0:
		s.keep(line)
	default:
		s.seam = true
	}
	return nil
}

// finish は、読み終えたときに replace の区間か begin の区間が閉じていなければ ErrUnbalanced を返す。
func (s *stripState) finish() error {
	if s.replace != replaceOutside {
		return xerrors.Wrapf(ErrUnbalanced, "%d 行目の replace-begin が閉じていません", s.replaceStart)
	}
	if s.depth != 0 {
		return xerrors.Wrapf(ErrUnbalanced, "%d 行目の begin が閉じていません", s.blockStart)
	}
	return nil
}

// kind は、line にある印の語を返します。印が無ければ ok は false。
func (m Markers) kind(line string) (kind string, ok bool, err error) {
	matches := m.re.FindAllStringSubmatch(line, -1)
	if len(matches) == 0 {
		if m.loose.MatchString(line) {
			return "", false, xerrors.Wrapf(ErrUnknownMarker, "%s: の印の綴りが揺れています（小文字で、//・#・<!-- の直後に置く）", m.ns)
		}
		return "", false, nil
	}
	if len(matches) > 1 {
		return "", false, xerrors.Wrapf(ErrUnknownMarker, "1行に印が %d 個あります", len(matches))
	}
	switch k := matches[0][1]; k {
	case kindBegin, kindEnd, kindLine, kindReplaceBegin, kindReplaceWith, kindReplaceEnd:
		return k, true, nil
	default:
		return "", false, xerrors.Wrapf(ErrUnknownMarker, "%s:%s", m.ns, k)
	}
}

// restore は、replace-with の後ろの1行からコメントと `= ` を外します。
func restore(line string) (string, error) {
	g := stashed.FindStringSubmatch(line)
	if g == nil {
		return "", ErrBadReplacement
	}
	if g[3] != "" || strings.HasPrefix(strings.TrimSpace(line), "<!--") {
		return g[1] + g[3], nil
	}
	return g[1] + g[2], nil
}

// Layout は、1つのファイルの、名前空間1つの印の在りか。行番号は1から数える。
type Layout struct {
	// InRegion は、行番号ごとに、その行が印の区間に含まれるか（印の行を含む）。添字0は使わない。
	InRegion []bool
	// Marks は、印の行の行番号を昇順に並べたもの。
	Marks []int
}

// Layout は、content の印の区間と印の行を返します。印の解釈に失敗するときは、[Markers.Strip] と同じエラーを返します。
func (m Markers) Layout(content string) (Layout, error) {
	if _, err := m.Strip(content); err != nil {
		return Layout{}, err
	}
	lines := strings.Split(content, "\n")
	l := Layout{InRegion: make([]bool, len(lines)+1)}
	depth, replace := 0, false
	for i, line := range lines {
		no := i + 1
		kind, ok, _ := m.kind(strings.TrimSuffix(line, "\r"))
		if ok {
			l.Marks = append(l.Marks, no)
			l.InRegion[no] = true
			switch kind {
			case kindBegin:
				depth++
			case kindEnd:
				depth--
			case kindReplaceBegin:
				replace = true
			case kindReplaceEnd:
				replace = false
			}
			continue
		}
		l.InRegion[no] = depth > 0 || replace
	}
	return l, nil
}
