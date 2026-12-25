package main

import (
	"bytes"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"scripts/lib/gitrev"
	"scripts/lib/xerrors"
)

// 数え方を読んだ gitleaks の版。
const gitleaksVersion = "8.30.1"

var (
	errNoCount  = xerrors.New("走査した commit の数を gitleaks の出力から読めません")
	errNumstat  = xerrors.New("git log --numstat の出力を解釈できません")
	errMismatch = xerrors.New("走査した commit の数が git の数えた数と合いません。git を読めていないか、範囲を取り違えています")
)

var scannedPattern = regexp.MustCompile(`(?:^|[^0-9])([0-9]+) commits scanned`)

const commitHeader = "commit "

// runCount は、gitleaks の出力 out から走査した commit の数を読み、git が独立に数えた数と突き合わせます
// （ADR-0702 決定15）。**gitleaks は git を読めなくても「0 commits scanned」で 0 を返す**ので、走査した数を
// 比べなければ、何も見なかった走査が所見なしの走査として通ります。
//
// 走査した数が minimum 以上であることを求めます。numstat（走査と同じ範囲の numstat の出力）が nil でなければ、
// そこから数えた範囲に入ることも求めます。全履歴の走査は ref の数え方が git rev-list と揃わないので、numstat を
// nil にして下限だけを見ます。線の走査は、下限 1 と範囲の両方を見ます —— 範囲だけでは、空の commit しか持たない
// 履歴が 0 件の走査で通ります。
//
// gitleaks が数えるのは、走査の断片を1つ以上出した commit です。断片を出すのは、削除されていない
// ファイルの hunk と、削除されていないアーカイブのバイナリだけです。空の commit、削除だけ・
// mode の変更だけ・行の変わらない rename だけの commit は数えません。この規則は gitleaksVersion の
// 版のソース（detect/detect.go の addCommit と sources/git.go の Fragments）から読んだものです。
// 期待値は次の2つに分けて数えます。
//
//   - 必ず数える commit: 削除されていないテキストのファイルで、1行以上が変わったものを持つ
//   - 数えるかを git の出力から決められない commit: それ以外で、削除されていないバイナリか、
//     行の変わらない rename・copy を持つ。アーカイブかどうかは gitleaks がファイル名で判じ、
//     rename として読むかは gitleaks を走らせる側の git の設定が決める
//
// 走査した数が、必ず数える数以上、両者の和以下であることを求めます。下限を割れば gitleaks が
// 範囲を読み落としており、上限を超えれば範囲の取り違えか数え方の変化です。
func runCount(out string, numstat []byte, minimum int) error {
	n, err := scanned(out)
	if err != nil {
		return err
	}
	if n < minimum {
		return xerrors.Wrapf(errMismatch, "走査 %d 件、下限 %d 件", n, minimum)
	}
	if numstat == nil {
		return nil
	}
	must, maybe, err := expected(numstat)
	if err != nil {
		return err
	}
	if n < must || n > must+maybe {
		return xerrors.Wrapf(errMismatch, "走査 %d 件、git の数えた範囲 %d-%d 件", n, must, must+maybe)
	}

	return nil
}

// scanned は gitleaks の出力から走査した commit の数を取り出します。数の行がちょうど1つでなければ
// エラーです。
func scanned(out string) (int, error) {
	m := scannedPattern.FindAllStringSubmatch(out, -1)
	if len(m) != 1 {
		return 0, xerrors.Wrapf(errNoCount, "数の行が %d 個", len(m))
	}
	n, err := strconv.Atoi(m[0][1])
	if err != nil {
		return 0, xerrors.Wrap(errNoCount, err.Error())
	}
	return n, nil
}

// expected は `git log --numstat -z` の出力から、gitleaks が必ず数える commit の数と、数えるかを
// 決められない commit の数を返します。
func expected(raw []byte) (must, maybe int, err error) {
	var tally commitTally
	tokens := bytes.Split(raw, []byte{0})
	for i := 0; i < len(tokens); i++ {
		tok := strings.TrimPrefix(string(tokens[i]), "\n")
		if tok == "" && i == len(tokens)-1 {
			break
		}
		if hash, ok := strings.CutPrefix(tok, commitHeader); ok {
			if !gitrev.IsHash(hash) {
				return 0, 0, xerrors.Wrapf(errNumstat, "commit の行 %q", tok)
			}
			tally.begin()
			continue
		}
		if !tally.seen {
			return 0, 0, xerrors.Wrapf(errNumstat, "commit の行より前の %q", tok)
		}

		kind, skip, err := numstatEntry(tok, tokens[i+1:])
		if err != nil {
			return 0, 0, err
		}
		i += skip
		tally.mark(kind)
	}

	must, maybe = tally.result()
	return must, maybe, nil
}

// fileKind は、numstat の1行のファイルが commit を gitleaks に数えさせるかの区別です。
type fileKind int

const (
	// fileNone は、数えさせない（行の変更が無い）ファイルです。
	fileNone fileKind = iota
	// fileText は、テキストの行の変更があり、commit を必ず数えさせるファイルです。
	fileText
	// fileOpen は、バイナリか行の変更の無い rename・copy で、数えさせるかを決められないファイルです。
	fileOpen
)

// numstatEntry は、numstat の1行 tok を読み、そのファイルの区別と、rename・copy の path として読み飛ばす
// 後続の区切りの数を返します。rest は tok の後ろに続く区切りです。
func numstatEntry(tok string, rest [][]byte) (fileKind, int, error) {
	cols := strings.SplitN(tok, "\t", 3)
	if len(cols) != 3 {
		return fileNone, 0, xerrors.Wrapf(errNumstat, "numstat の行 %q", tok)
	}
	changed, binary, err := lineCounts(cols[0], cols[1])
	if err != nil {
		return fileNone, 0, err
	}
	rename := cols[2] == ""
	skip := 0
	if rename {
		// rename と copy は、元と先の path が続く2つの区切りに入る。
		if len(rest) < 2 || len(rest[0]) == 0 || len(rest[1]) == 0 {
			return fileNone, 0, xerrors.Wrapf(errNumstat, "rename の path が欠けています: %q", tok)
		}
		skip = 2
	}

	switch {
	case binary:
		return fileOpen, skip, nil
	case changed:
		return fileText, skip, nil
	case rename:
		return fileOpen, skip, nil
	}
	return fileNone, skip, nil
}

// commitTally は、commit ごとのファイルの区別を畳み、必ず数える commit と決められない commit を数えます。
type commitTally struct {
	seen    bool
	hasText bool
	hasOpen bool
	must    int
	maybe   int
}

// begin は、新しい commit の行を受け、前の commit があればそれを数えます。
func (c *commitTally) begin() {
	if c.seen {
		c.flush()
	}
	c.seen = true
}

// mark は、いまの commit にファイルの区別 k を足します。
func (c *commitTally) mark(k fileKind) {
	switch k {
	case fileText:
		c.hasText = true
	case fileOpen:
		c.hasOpen = true
	case fileNone:
	}
}

// flush は、いまの commit を、テキストの変更があれば must へ、決められないファイルだけがあれば maybe へ数え、
// 区別を空に戻します。
func (c *commitTally) flush() {
	switch {
	case c.hasText:
		c.must++
	case c.hasOpen:
		c.maybe++
	}
	c.hasText, c.hasOpen = false, false
}

// result は、最後の commit を数えたうえで must と maybe を返します。commit が1つも無ければ 0, 0 です。
func (c *commitTally) result() (must, maybe int) {
	if !c.seen {
		return 0, 0
	}
	c.flush()
	return c.must, c.maybe
}

// lineCounts は numstat の追加と削除の列を読みます。バイナリは両方が "-" です。
func lineCounts(added, deleted string) (changed, binary bool, err error) {
	if added == "-" && deleted == "-" {
		return false, true, nil
	}
	a, errA := strconv.Atoi(added)
	d, errD := strconv.Atoi(deleted)
	if errA != nil || errD != nil || a < 0 || d < 0 {
		return false, false, xerrors.Wrap(errNumstat, fmt.Sprintf("行数の列 %q %q", added, deleted))
	}
	return a+d > 0, false, nil
}
