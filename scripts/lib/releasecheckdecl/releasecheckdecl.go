// Package releasecheckdecl は、管理側の usecase ごとの必須の検査の宣言
// （`.github/settings/release-checks.json`）を読む。宣言を読む道具は、ここを通す。
//
// 宣言は、検査・Policy の package・usecase のディレクトリのそれぞれを、対象か、理由を付けた対象外の
// どちらかに振る。どこにも振られていないものは lint が落とす。振り分けを持たない形にすると、足した検査や
// usecase が宣言から黙って外れるためである。
package releasecheckdecl

import (
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"slices"
	"strings"

	"scripts/lib/xerrors"
)

// File は、宣言のリポジトリ直下からの位置。
const File = ".github/settings/release-checks.json"

// ErrShape は、宣言の形が違うこと。
var ErrShape = xerrors.New("Release の検査の宣言の形が違います")

// Usecase は、対象の usecase 1つの宣言。Packages は、その usecase の plan に掛かる Policy の package。
type Usecase struct {
	Packages []string `json:"packages"`
}

// Decl は宣言の全体。
//
//   - CommonChecks: すべての対象の usecase に掛かる検査（`checks.json` の名前）
//   - OtherChecks: usecase を検査しない tree の required の検査と、その理由
//   - CommonPackages: すべての対象の usecase の plan に掛かる Policy の package
//   - Usecases: 対象の usecase
//   - ExcludedUsecases・ExcludedPackages: 対象外の usecase と package と、その理由
type Decl struct {
	CommonChecks     []string           `json:"common_checks"`
	OtherChecks      map[string]string  `json:"other_checks"`
	CommonPackages   []string           `json:"common_packages"`
	Usecases         map[string]Usecase `json:"usecases"`
	ExcludedUsecases map[string]string  `json:"excluded_usecases"`
	ExcludedPackages map[string]string  `json:"excluded_packages"`
}

type rawDecl struct {
	CommonChecks     *[]string           `json:"common_checks"`
	OtherChecks      *map[string]string  `json:"other_checks"`
	CommonPackages   *[]string           `json:"common_packages"`
	Usecases         *map[string]Usecase `json:"usecases"`
	ExcludedUsecases *map[string]string  `json:"excluded_usecases"`
	ExcludedPackages *map[string]string  `json:"excluded_packages"`
}

// Parse は宣言を読み、形を検める。未知のキー、欠けたキー、同じ object の中の重なるキー、空の名前と理由、重複、
// 1つの名前の2つの振り分けは、どれも ErrShape とする。重なるキーは encoding/json が後の値で黙って上書きし、
// 宣言の1行が消えたように読めるので、先に落とす。
func Parse(raw []byte) (Decl, error) {
	if err := noDuplicateKeys(raw); err != nil {
		return Decl{}, err
	}

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()

	var r rawDecl
	if err := dec.Decode(&r); err != nil {
		return Decl{}, xerrors.Wrapf(ErrShape, "%v", err)
	}

	if _, err := dec.Token(); !xerrors.Is(err, io.EOF) {
		return Decl{}, xerrors.Wrap(ErrShape, "宣言の後に余分な値があります")
	}

	if r.CommonChecks == nil || r.OtherChecks == nil || r.CommonPackages == nil || r.Usecases == nil ||
		r.ExcludedUsecases == nil || r.ExcludedPackages == nil {
		return Decl{}, xerrors.Wrap(ErrShape, "common_checks・other_checks・common_packages・usecases・excluded_usecases・excluded_packages はすべて必須です（空なら [] か {} と書きます）")
	}

	d := Decl{
		CommonChecks: *r.CommonChecks, OtherChecks: *r.OtherChecks, CommonPackages: *r.CommonPackages,
		Usecases: *r.Usecases, ExcludedUsecases: *r.ExcludedUsecases, ExcludedPackages: *r.ExcludedPackages,
	}

	if err := d.check(); err != nil {
		return Decl{}, err
	}

	return d, nil
}

func (d Decl) check() error {
	if len(d.CommonChecks) == 0 || len(d.Usecases) == 0 {
		return xerrors.Wrap(ErrShape, "common_checks と usecases は空にできません")
	}

	if err := uniqueNames("common_checks", d.CommonChecks); err != nil {
		return err
	}

	if err := uniqueNames("common_packages", d.CommonPackages); err != nil {
		return err
	}

	if err := d.checkUsecases(); err != nil {
		return err
	}

	if err := d.checkReasons(); err != nil {
		return err
	}

	if err := d.checkNameOverlaps(); err != nil {
		return err
	}

	return d.checkPackageOverlaps()
}

// checkUsecases は、対象の usecase のどれもが空でない名前と、空でなく重ならない packages を持つかを返す。
func (d Decl) checkUsecases() error {
	for _, name := range d.TargetNames() {
		if strings.TrimSpace(name) == "" {
			return xerrors.Wrap(ErrShape, "usecases に空の名前があります")
		}

		pkgs := d.Usecases[name].Packages
		if len(pkgs) == 0 {
			return xerrors.Wrapf(ErrShape, "usecases.%s.packages が空です", name)
		}

		if err := uniqueNames("usecases."+name+".packages", pkgs); err != nil {
			return err
		}
	}

	return nil
}

// checkReasons は、other_checks・excluded_usecases・excluded_packages のどれもが空の名前と空の理由を持たないかを返す。
func (d Decl) checkReasons() error {
	for key, m := range map[string]map[string]string{
		"other_checks": d.OtherChecks, "excluded_usecases": d.ExcludedUsecases, "excluded_packages": d.ExcludedPackages,
	} {
		for _, name := range slices.Sorted(maps.Keys(m)) {
			if strings.TrimSpace(name) == "" || strings.TrimSpace(m[name]) == "" {
				return xerrors.Wrapf(ErrShape, "%s に空の名前か理由があります（%q）", key, name)
			}
		}
	}

	return nil
}

// checkNameOverlaps は、検査が common_checks と other_checks の両方に、usecase が usecases と excluded_usecases の両方に
// 無いかを返す。
func (d Decl) checkNameOverlaps() error {
	for _, c := range d.CommonChecks {
		if _, ok := d.OtherChecks[c]; ok {
			return xerrors.Wrapf(ErrShape, "検査 %s が common_checks と other_checks の両方にあります", c)
		}
	}

	for name := range d.Usecases {
		if _, ok := d.ExcludedUsecases[name]; ok {
			return xerrors.Wrapf(ErrShape, "usecase %s が usecases と excluded_usecases の両方にあります", name)
		}
	}

	return nil
}

// checkPackageOverlaps は、package が common_packages・usecases・excluded_packages のうち2つ以上に振られていないかを返す。
func (d Decl) checkPackageOverlaps() error {
	owners := d.PackageOwners()
	for _, p := range d.CommonPackages {
		if _, ok := owners[p]; ok {
			return xerrors.Wrapf(ErrShape, "package %s が common_packages と usecases の両方にあります", p)
		}
	}

	for p := range d.ExcludedPackages {
		if slices.Contains(d.CommonPackages, p) {
			return xerrors.Wrapf(ErrShape, "package %s が common_packages と excluded_packages の両方にあります", p)
		}

		if _, ok := owners[p]; ok {
			return xerrors.Wrapf(ErrShape, "package %s が usecases と excluded_packages の両方にあります", p)
		}
	}

	return nil
}

func uniqueNames(key string, names []string) error {
	seen := map[string]bool{}
	for _, n := range names {
		if strings.TrimSpace(n) == "" {
			return xerrors.Wrapf(ErrShape, "%s に空の名前があります", key)
		}

		if seen[n] {
			return xerrors.Wrapf(ErrShape, "%s に %s が重なっています", key, n)
		}

		seen[n] = true
	}

	return nil
}

// TargetNames は、対象の usecase の名前を辞書順で返す。
func (d Decl) TargetNames() []string {
	return slices.Sorted(maps.Keys(d.Usecases))
}

// PackageOwners は、usecase に振った package ごとに、それを持つ usecase の名前を辞書順で返す。
func (d Decl) PackageOwners() map[string][]string {
	out := map[string][]string{}
	for _, name := range d.TargetNames() {
		for _, p := range d.Usecases[name].Packages {
			out[p] = append(out[p], name)
		}
	}

	return out
}

// noDuplicateKeys は、raw のすべての object に、大文字小文字を問わず重なるキーが無いことを確かめる。
func noDuplicateKeys(raw []byte) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()

	var walk func() error
	walk = func() error {
		tok, err := dec.Token()
		if err != nil {
			return xerrors.Wrapf(ErrShape, "%v", err)
		}

		delim, ok := tok.(json.Delim)
		if !ok {
			return nil
		}

		switch delim {
		case '{':
			seen := map[string]bool{}
			for dec.More() {
				keyTok, err := dec.Token()
				if err != nil {
					return xerrors.Wrapf(ErrShape, "%v", err)
				}

				// encoding/json はキーを構造体の欄へ大文字小文字を問わず当てるので、重なりも大文字小文字を問わず見る。
				key, _ := keyTok.(string)
				key = strings.ToLower(key)
				if seen[key] {
					return xerrors.Wrapf(ErrShape, "キー %q が同じ object に重なっています", key)
				}

				seen[key] = true

				if err := walk(); err != nil {
					return err
				}
			}
		case '[':
			for dec.More() {
				if err := walk(); err != nil {
					return err
				}
			}
		}

		if _, err := dec.Token(); err != nil {
			return xerrors.Wrapf(ErrShape, "%v", err)
		}

		return nil
	}

	return walk()
}
