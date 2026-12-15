package main

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"time"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const (
	// goReleasePage は、Go の版ごとの公開日（`go1.24.0 (released 2025-02-11)`）を載せる公式の頁。版の一覧の JSON
	// （go.dev/dl の mode=json）は日付を持たない。
	goReleasePage = "https://go.dev/doc/devel/release"
	// goVersionsURL は、Go の版の公式の一覧（日付を持たない）。新版の一覧の版はここから取り、日付をリリースの頁から引く。
	goVersionsURL = "https://go.dev/dl/?mode=json&include=all"
	// nodeRepo は、Node.js が版ごとに Release を出す GitHub のリポジトリ。
	nodeRepo = "nodejs/node"
)

var (
	errGoReleasePage = xerrors.New("Go のリリースの頁から公開日を読めません")
	goReleased       = regexp.MustCompile(`\bgo(\d+\.\d+(?:\.\d+)?)\s*\(released (\d{4}-\d{2}-\d{2})\)`)
)

// goReleaseDates は、リリースの頁の本文から、版ごとの窓の起点を返します。頁は日付しか持たないので、公開日 D の翌日の
// 00:00 UTC を起点にする（公開日の当日の分を齢に数えない）。同じ版に違う日付が並ぶか、1件も読めなければエラー。
func goReleaseDates(page string) (map[string]time.Time, error) {
	out := map[string]time.Time{}
	for _, m := range goReleased.FindAllStringSubmatch(page, -1) {
		day, err := time.Parse(time.DateOnly, m[2])
		if err != nil {
			return nil, xerrors.Wrapf(errGoReleasePage, "go%s の日付 %q", m[1], m[2])
		}
		at := day.AddDate(0, 0, 1)
		if prev, ok := out[m[1]]; ok && !prev.Equal(at) {
			return nil, xerrors.Wrapf(errGoReleasePage, "go%s に日付が2つあります", m[1])
		}
		out[m[1]] = at
	}
	if len(out) == 0 {
		return nil, xerrors.Wrap(errGoReleasePage, "版と公開日の組が1件もありません")
	}

	return out, nil
}

func goReleaseDatesFrom(ctx context.Context, client *http.Client) (map[string]time.Time, error) {
	page, err := getText(ctx, client, goReleasePage)
	if err != nil {
		return nil, err
	}

	return goReleaseDates(page)
}

// corePublishedAt は、言語ランタイム（core: の backend）の版の窓の起点を返します。出所を持たないランタイムは
// errUnsupportedBackend にする（gate は「取得できなかった」として落とす。黙って外さない）。
func corePublishedAt(ctx context.Context, client *http.Client, name, version string) (time.Time, error) {
	switch name {
	case "go":
		dates, err := goReleaseDatesFrom(ctx, client)
		if err != nil {
			return time.Time{}, err
		}
		at, ok := dates[version]
		if !ok {
			return time.Time{}, xerrors.Wrap(errNotFound, "go"+version)
		}

		return at, nil
	case "node":
		return githubReleaseAt(ctx, client, nodeRepo, version)
	default:
		return time.Time{}, xerrors.Wrap(errUnsupportedBackend, "core:"+name)
	}
}

// coreReleases は、言語ランタイムの安定版の一覧を、窓の起点とともに返します。go の版は公式の版の一覧から取り、
// いまの版 pinned より新しい版の日付をリリースの頁で引けなければエラーにする（頁の形が一部だけ変わったときに、
// 新しい版を読み落としたまま最新を決めないように）。
func coreReleases(ctx context.Context, client *http.Client, name, pinned string) ([]release, error) {
	switch name {
	case "go":
		var listed []struct {
			Version string `json:"version"`
			Stable  bool   `json:"stable"`
		}
		if err := getJSON(ctx, client, goVersionsURL, &listed); err != nil {
			return nil, err
		}
		dates, err := goReleaseDatesFrom(ctx, client)
		if err != nil {
			return nil, err
		}

		return goListedReleases(listed, dates, pinned)
	case "node":
		return githubReleases(ctx, client, nodeRepo, pinned)
	default:
		return nil, xerrors.Wrap(errUnsupportedBackend, "core:"+name)
	}
}

// goListedReleases は、公式の版の一覧の安定版に、リリースの頁の日付を当てます。いまの版より新しい安定版の日付が無ければ
// errMissingTime。いまの版と同じか古い版の日付の欠けは、新版の判断に効かないので並べない。
func goListedReleases(listed []struct {
	Version string `json:"version"`
	Stable  bool   `json:"stable"`
}, dates map[string]time.Time, pinned string,
) ([]release, error) {
	out := make([]release, 0, len(listed))
	stable := 0
	for _, l := range listed {
		v := strings.TrimPrefix(l.Version, "go")
		if !l.Stable || !stableVersion(v) {
			continue
		}
		stable++
		at, ok := dates[v]
		if ok {
			out = append(out, release{version: v, at: at})
			continue
		}
		newer, err := lessVersion(pinned, v)
		if err != nil {
			return nil, err
		}
		if newer {
			return nil, xerrors.Wrap(errMissingTime, "リリースの頁に go"+v+" の公開日がありません")
		}
	}
	// 一覧の形が崩れて安定版を1件も読めないのを、新版が無いことと区別する。
	if stable == 0 {
		return nil, xerrors.Wrap(errNotFound, "Go の公式の版の一覧から安定版を1件も読めません")
	}

	return out, nil
}
