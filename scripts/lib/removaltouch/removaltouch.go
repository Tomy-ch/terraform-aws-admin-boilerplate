// Package removaltouch は、Pull Request の変更が、サンプルの取り除きに関わるかを判定する（ADR-0603 決定17）。gate は、
// 宣言で select が removal の検査（取り除いた後の木を検査する検査）を、この判定が関わるとしたときだけ走らせる。
//
// 判定に使う名前空間・名前・パスは、取り除きの範囲の宣言（[File]）が持つ。宣言は sample-remove が manifest から書き、
// sample-remove check が manifest との一致を確かめる。
package removaltouch

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"scripts/lib/checksdecl"
	"scripts/lib/markers"
	"scripts/lib/xerrors"
)

// File は、取り除きの範囲の宣言のリポジトリ直下からの位置。
const File = ".github/settings/removal-scope.json"

// Context は、変更した行を、取り除きの区間の印からこの行数以内なら関わるとする幅。
const Context = 3

// 当たり方（ADR-0603 決定17 の4つ）と、区間を解釈できないファイル。
const (
	RuleRegion   = "区間か印の前後"
	RuleMarker   = "印の行の増減"
	RulePath     = "取り除きの道具・宣言・消すパス"
	RuleTerm     = "取り除く対象の名前"
	RuleUnparsed = "区間を解釈できない"
)

var (
	// ErrScope は、取り除きの範囲の宣言を読めないか、形が誤っていることを表す。
	ErrScope = xerrors.New("取り除きの範囲の宣言を解釈できません")
)

// Scope は、取り除きの範囲の宣言。
type Scope struct {
	// Namespaces は、取り除きの印の名前空間。
	Namespaces []string `json:"namespaces"`
	// Terms は、取り除く対象の名前（領域の名前・消すパス・外す検査の名前）。
	Terms []string `json:"terms"`
	// Paths は、変えると取り除きに関わるファイルの glob（取り除きの道具とそれが import する package、取り除きが書き換える
	// 宣言、消すパス）。
	Paths []string `json:"paths"`
}

// ParseScope は、宣言を読み、形を検める。未知のキー、欠けたキー、空の一覧、解釈できない glob はどれも誤りとする ——
// 空の一覧を読むと、その当たり方が黙って何も拾わなくなる。
func ParseScope(raw []byte) (Scope, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var s Scope
	if err := dec.Decode(&s); err != nil {
		return Scope{}, xerrors.Wrapf(ErrScope, "%v", err)
	}
	if _, err := dec.Token(); !xerrors.Is(err, io.EOF) {
		return Scope{}, xerrors.Wrap(ErrScope, "宣言のあとに余分な値があります")
	}
	for name, list := range map[string][]string{"namespaces": s.Namespaces, "terms": s.Terms, "paths": s.Paths} {
		if len(list) == 0 {
			return Scope{}, xerrors.Wrapf(ErrScope, "%s が空です", name)
		}
		for _, v := range list {
			if strings.TrimSpace(v) == "" || strings.TrimSpace(v) != v {
				return Scope{}, xerrors.Wrapf(ErrScope, "%s に空か前後に空白のある値があります", name)
			}
		}
	}
	for _, p := range s.Paths {
		if err := checksdecl.ValidateGlob(p); err != nil {
			return Scope{}, xerrors.Wrapf(ErrScope, "paths: %v", err)
		}
	}
	return s, nil
}

// Range は、差分の hunk が変えた行の範囲。Start から Count 行。Count が0の範囲は行を変えていない（反対の側の追加か削除）。
type Range struct {
	Start int
	Count int
}

// FileChange は、変更したファイル1つ。Base と Head は差分の基点と先の版の中身で、無い側（足したか消したファイル）は空。
type FileChange struct {
	Path string
	Base string
	Head string
	// BaseLines と HeadLines は、基点の版で消した行と、先の版で足した行の範囲。
	BaseLines []Range
	HeadLines []Range
	// Binary は、行の差分を取れないファイル。
	Binary bool
}

// Reason は、関わるとした理由1つ。
type Reason struct {
	Rule string
	File string
	// Line は、当たった行の行番号（どの版かは Rule と Detail が述べる）。行に依らない当たり方では0。
	Line   int
	Detail string
}

func (r Reason) String() string {
	if r.Line > 0 {
		return fmt.Sprintf("%s: %s:%d（%s）", r.Rule, r.File, r.Line, r.Detail)
	}
	return fmt.Sprintf("%s: %s（%s）", r.Rule, r.File, r.Detail)
}

// Judge は、変更 files が取り除きに関わるかを返します。ファイルごとに最初に当たった理由を1つ返し、関わるのは理由が
// 1つ以上あるとき。
func Judge(s Scope, files []FileChange) []Reason {
	var out []Reason
	for _, f := range files {
		if r, ok := judgeFile(s, f); ok {
			out = append(out, r)
		}
	}
	return out
}

func judgeFile(s Scope, f FileChange) (Reason, bool) {
	for _, g := range s.Paths {
		if checksdecl.MatchGlob(g, f.Path) {
			return Reason{Rule: RulePath, File: f.Path, Detail: g}, true
		}
	}
	if f.Binary {
		return Reason{Rule: RuleUnparsed, File: f.Path, Detail: "行の差分を取れないファイル"}, true
	}
	if len(f.BaseLines) == 0 && len(f.HeadLines) == 0 {
		return judgeUnranged(s.Namespaces, f)
	}
	for _, ns := range s.Namespaces {
		m := markers.New(ns)
		for _, side := range []struct {
			name    string
			content string
			ranges  []Range
		}{{"基点の版", f.Base, f.BaseLines}, {"先の版", f.Head, f.HeadLines}} {
			if r, ok := judgeSide(m, ns, side.name, f.Path, side.content, side.ranges); ok {
				return r, true
			}
		}
	}
	return judgeTerms(s.Terms, f)
}

// judgeSide は、版 content で変えた行 ranges が、名前空間 ns の印の行か、区間の中か、印から [Context] 行以内にあるかを見る。
// 印を解釈できなければ関わるとする —— 区間が分からないまま関わらないとすると、壊れた印の変更で取り除いた後の木を検査しない。
func judgeSide(m markers.Markers, ns, side, path, content string, ranges []Range) (Reason, bool) {
	// 名前空間の字を含まない版には、印も綴りの揺れた印も無い。
	if len(ranges) == 0 || !strings.Contains(strings.ToLower(content), strings.ToLower(ns)) {
		return Reason{}, false
	}
	l, err := m.Layout(content)
	if err != nil {
		return Reason{Rule: RuleUnparsed, File: path, Detail: fmt.Sprintf("%s の %s: %v", side, ns, err)}, true
	}
	for _, r := range ranges {
		for no := r.Start; no < r.Start+r.Count; no++ {
			if isMark(l.Marks, no) {
				return Reason{Rule: RuleMarker, File: path, Line: no, Detail: side + " の " + ns + " の印"}, true
			}
			if no < len(l.InRegion) && l.InRegion[no] {
				return Reason{Rule: RuleRegion, File: path, Line: no, Detail: side + " の " + ns + " の区間の中"}, true
			}
			if nearMark(l.Marks, no) {
				return Reason{Rule: RuleRegion, File: path, Line: no, Detail: fmt.Sprintf("%s の %s の印から %d 行以内", side, ns, Context)}, true
			}
		}
	}
	return Reason{}, false
}

// judgeUnranged は、行を変えていない変更（モードだけの変更）で、先の版の印を解釈できるかを見る。解釈できなければ関わる。
func judgeUnranged(namespaces []string, f FileChange) (Reason, bool) {
	for _, ns := range namespaces {
		if !strings.Contains(strings.ToLower(f.Head), strings.ToLower(ns)) {
			continue
		}
		if _, err := markers.New(ns).Layout(f.Head); err != nil {
			return Reason{Rule: RuleUnparsed, File: f.Path, Detail: fmt.Sprintf("先の版 の %s: %v", ns, err)}, true
		}
	}
	return Reason{}, false
}

func isMark(marks []int, no int) bool {
	for _, m := range marks {
		if m == no {
			return true
		}
	}
	return false
}

func nearMark(marks []int, no int) bool {
	for _, m := range marks {
		if d := m - no; d >= -Context && d <= Context {
			return true
		}
	}
	return false
}

// judgeTerms は、先の版で足した行が取り除く対象の名前を含むかを見る。大文字小文字と、ハイフンとアンダースコアの違いは
// 問わない（sample-remove の名前の残りの照合と同じ）。
func judgeTerms(terms []string, f FileChange) (Reason, bool) {
	lines := strings.Split(f.Head, "\n")
	for _, r := range f.HeadLines {
		for no := r.Start; no < r.Start+r.Count; no++ {
			if no < 1 || no > len(lines) {
				continue
			}
			line := Normalize(lines[no-1])
			for _, t := range terms {
				if strings.Contains(line, Normalize(t)) {
					return Reason{Rule: RuleTerm, File: f.Path, Line: no, Detail: t}, true
				}
			}
		}
	}
	return Reason{}, false
}

// Normalize は、名前の照合のために、小文字にしてアンダースコアをハイフンにする。
func Normalize(s string) string { return strings.ReplaceAll(strings.ToLower(s), "_", "-") }
