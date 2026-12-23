package main

import (
	"context"
	"net/http"
	"net/url"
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
	// pythonReleaseAPI は python.org の版の記録で、版ごとの公開時刻を持つ。
	pythonReleaseAPI = "https://www.python.org/api/v2/downloads/release/"
)

var (
	errGoReleasePage    = xerrors.New("Go のリリースの頁から公開日を読めません")
	goReleased          = regexp.MustCompile(`\bgo(\d+\.\d+(?:\.\d+)?)\s*\(released (\d{4}-\d{2}-\d{2})\)`)
	errAmbiguousRelease = xerrors.New("上流の記録が1つの版に複数あります")
	// pythonReleaseName は CPython の版の記録の名前。python.org は install manager の版も同じ一覧に載せる。
	pythonReleaseName = regexp.MustCompile(`^Python (\d+\.\d+\.\d+)$`)
)

// pythonRelease は python.org の版の記録 1 件。
type pythonRelease struct {
	Name string `json:"name"`
	//nolint:tagliatelle // python.org の応答フィールド名
	IsPublished bool `json:"is_published"`
	//nolint:tagliatelle // python.org の応答フィールド名
	PreRelease bool `json:"pre_release"`
	//nolint:tagliatelle // python.org の応答フィールド名
	ReleaseDate time.Time `json:"release_date"`
}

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
	case "python":
		return pythonReleaseAt(ctx, client, version)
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
	case "python":
		return pythonReleases(ctx, client, pinned)
	default:
		return nil, xerrors.Wrap(errUnsupportedBackend, "core:"+name)
	}
}

// goListedReleases は、公開日が欠けた安定版が pinned より新しければ errMissingTime を返し、同じか古ければ並べない。
// 安定版があっても公開日を持つ版が0件なら errMissingTime。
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
	if len(out) == 0 {
		return nil, xerrors.Wrapf(errMissingTime, "Go の安定版 %d 件のうち、リリースの頁に公開日がある版が0件です", stable)
	}

	return out, nil
}

// pythonReleaseAt は、python.org の版の記録のうち、名前が `Python <version>` の公開済みの安定版の release_date を
// 返します。該当が無ければ errNotFound、2件以上なら errAmbiguousRelease、日付が欠ければ errMissingTime。
func pythonReleaseAt(ctx context.Context, client *http.Client, version string) (time.Time, error) {
	name := "Python " + version
	var listed []pythonRelease
	// QueryEscape は空白を `+` にするので、python.org の記録の名前に合わせて `%20` へ直す。
	query := "?name=" + strings.ReplaceAll(url.QueryEscape(name), "+", "%20")
	if err := getJSON(ctx, client, pythonReleaseAPI+query, &listed); err != nil {
		return time.Time{}, err
	}
	var matched []pythonRelease
	for _, r := range listed {
		if r.Name == name && r.IsPublished && !r.PreRelease {
			matched = append(matched, r)
		}
	}
	switch {
	case len(matched) == 0:
		return time.Time{}, xerrors.Wrap(errNotFound, name)
	case len(matched) > 1:
		return time.Time{}, xerrors.Wrapf(errAmbiguousRelease, "%s が %d 件", name, len(matched))
	case matched[0].ReleaseDate.IsZero():
		return time.Time{}, xerrors.Wrap(errMissingTime, name+" の release_date")
	}

	return matched[0].ReleaseDate, nil
}

// pythonReleases は、python.org の公開済みの安定版のうち名前が `Python X.Y.Z` のものを並べます。日付が欠けた版が
// pinned より新しければ errMissingTime を返し、同じか古ければ並べません。安定版が1件も無ければ errNotFound、安定版が
// あっても日付を持つ版が0件なら errMissingTime。
func pythonReleases(ctx context.Context, client *http.Client, pinned string) ([]release, error) {
	var listed []pythonRelease
	if err := getJSON(ctx, client, pythonReleaseAPI+"?is_published=true&pre_release=false", &listed); err != nil {
		return nil, err
	}
	out := make([]release, 0, len(listed))
	stable := 0
	for _, r := range listed {
		m := pythonReleaseName.FindStringSubmatch(r.Name)
		if m == nil || !r.IsPublished || r.PreRelease {
			continue
		}
		stable++
		if !r.ReleaseDate.IsZero() {
			out = append(out, release{version: m[1], at: r.ReleaseDate})
			continue
		}
		newer, err := lessVersion(pinned, m[1])
		if err != nil {
			return nil, err
		}
		if newer {
			return nil, xerrors.Wrap(errMissingTime, r.Name+" の release_date")
		}
	}
	if stable == 0 {
		return nil, xerrors.Wrap(errNotFound, "python.org の版の記録から安定版を1件も読めません")
	}
	if len(out) == 0 {
		return nil, xerrors.Wrapf(errMissingTime, "python.org の安定版 %d 件のうち、release_date を持つ版が0件です", stable)
	}

	return out, nil
}
