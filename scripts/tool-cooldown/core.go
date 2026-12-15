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
	goReleasePage = "https://go.dev/doc/devel/release"
	// goVersionsURL は Go の公式の版の一覧で、公開日を持たない。
	goVersionsURL = "https://go.dev/dl/?mode=json&include=all"
	nodeRepo      = "nodejs/node"
)

var (
	errGoReleasePage = xerrors.New("Go のリリースの頁から公開日を読めません")
	goReleased       = regexp.MustCompile(`\bgo(\d+\.\d+(?:\.\d+)?)\s*\(released (\d{4}-\d{2}-\d{2})\)`)
)

// goReleaseDates は、時刻を持たない Go の公開日から、版ごとに翌日 00:00 UTC を窓の起点として返します。
// 同じ版に違う日付があるか、有効な日付を1件も読めなければエラー。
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

// corePublishedAt は、core ランタイムの版の窓の起点を返します。出所を持たなければ errUnsupportedBackend。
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

// coreReleases は、core ランタイムの安定版と窓の起点を返します。go は pinned より新しい安定版の公開日が欠ければエラー。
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

// goListedReleases は、公開日が欠けた安定版が pinned より新しければ errMissingTime を返し、同じか古ければ並べない。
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
	if stable == 0 {
		return nil, xerrors.Wrap(errNotFound, "Go の公式の版の一覧から安定版を1件も読めません")
	}

	return out, nil
}
