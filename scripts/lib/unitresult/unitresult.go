// Package unitresult は、検査の道具が、検査した対象の単位（ディレクトリ・root・Policy の package と入力の組）ごとの
// 結果を書き、読む形を持つ。検査の job の成否は全体の1つの値で、どの単位を見たかを表さない。単位ごとの結果を
// 道具の側が書けば、読み手は宣言した単位がすべて実際に見られたかを照らせる（ADR-0702 決定13・15）。
//
// 書く側は、走らせると決めた単位をすべて書く。走らなかった単位は NotRun で残し、黙って消さない。
package unitresult

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/atomicwrite"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// version は、結果の JSON の形の版。読み手は、版が違う結果を読まない。
const version = 1

// Status は、1つの単位の結果。
type Status string

const (
	// Success は、その単位の検査が走って通ったこと。
	Success Status = "success"
	// Failure は、その単位の検査が走って落ちたこと。
	Failure Status = "failure"
	// NotRun は、走らせると決めた単位が、打ち切りなどで走らなかったこと。
	NotRun Status = "not-run"
)

// ErrUnits は、結果の形が違うこと。
var ErrUnits = xerrors.New("単位ごとの結果の形が違います")

// Unit は、1つの単位の結果。Stage は検査の段（tf-test など）、Unit は単位の名前（リポジトリ直下からのパスなど）。
type Unit struct {
	Stage  string `json:"stage"`
	Unit   string `json:"unit"`
	Status Status `json:"status"`
}

type file struct {
	Version int    `json:"version"`
	Units   []Unit `json:"units"`
}

// Write は、units を path へ書く。親のディレクトリが無ければ作る。形が違えば書かずに ErrUnits を返す。
func Write(path string, units []Unit) error {
	if err := check(units); err != nil {
		return err
	}

	body, err := json.MarshalIndent(file{Version: version, Units: units}, "", "  ")
	if err != nil {
		return xerrors.Wrapf(err, "%s の組み立て", path)
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return xerrors.Wrapf(err, "%s の親の作成", path)
	}

	return atomicwrite.Apply(map[string]string{path: string(body) + "\n"}, 0o600)
}

// Read は、path の結果を読む。読めなければその誤りを、形が違えば ErrUnits を返す。
func Read(path string) ([]Unit, error) {
	raw, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return nil, xerrors.Wrapf(err, "%s の読み取り", path)
	}

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()

	var f file
	if err := dec.Decode(&f); err != nil {
		return nil, xerrors.Wrapf(ErrUnits, "%s: %v", path, err)
	}

	if _, err := dec.Token(); !xerrors.Is(err, io.EOF) {
		return nil, xerrors.Wrapf(ErrUnits, "%s: 結果の後に余分な値があります", path)
	}

	if f.Version != version {
		return nil, xerrors.Wrapf(ErrUnits, "%s: 版 %d を読めません（読めるのは %d）", path, f.Version, version)
	}

	if err := check(f.Units); err != nil {
		return nil, xerrors.Wrapf(err, "%s", path)
	}

	return f.Units, nil
}

// check は、単位が1つ以上あり、段と単位の名前が空でなく、状態が既知で、同じ段の単位が重ならないことを確かめる。
func check(units []Unit) error {
	if len(units) == 0 {
		return xerrors.Wrap(ErrUnits, "単位が0件です")
	}

	seen := map[[2]string]bool{}
	for _, u := range units {
		if strings.TrimSpace(u.Stage) == "" || strings.TrimSpace(u.Unit) == "" {
			return xerrors.Wrapf(ErrUnits, "段か単位の名前が空です（%q・%q）", u.Stage, u.Unit)
		}

		switch u.Status {
		case Success, Failure, NotRun:
		default:
			return xerrors.Wrapf(ErrUnits, "%s の %s の状態 %q を知りません", u.Stage, u.Unit, u.Status)
		}

		key := [2]string{u.Stage, u.Unit}
		if seen[key] {
			return xerrors.Wrapf(ErrUnits, "%s の %s が重なっています", u.Stage, u.Unit)
		}

		seen[key] = true
	}

	return nil
}
