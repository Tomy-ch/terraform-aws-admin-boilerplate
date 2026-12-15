package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// goReleasePageBody は、リリースの頁の形（見出しの id と、本文の中の同じ版への言及）を写したものです。
const goReleasePageBody = `<h2 id="go1.27.0">go1.27.0 (released 2026-08-19)</h2>
<p>go1.27.1 (released 2026-09-02) includes security fixes. See the <a href="#go1.27.1">go1.27.1 milestone</a>.</p>
<p>go1.27.1 (released 2026-09-02) also mentioned twice.</p>
<h2 id="go1.26">go1.26 (released 2026-02-10)</h2>`

func Test_goReleaseDates(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("版ごとに、公開日の翌日の 00:00 UTC を起点にする", func(t *testing.T) {
			t.Parallel()
			got, err := goReleaseDates(goReleasePageBody)
			require.NoError(t, err)
			assert.Equal(t, map[string]time.Time{
				"1.27.0": time.Date(2026, 8, 20, 0, 0, 0, 0, time.UTC),
				"1.27.1": time.Date(2026, 9, 3, 0, 0, 0, 0, time.UTC),
				"1.26":   time.Date(2026, 2, 11, 0, 0, 0, 0, time.UTC),
			}, got)
		})

		t.Run("版の後ろに released が続かない言及（id 属性や milestone）は読まない", func(t *testing.T) {
			t.Parallel()
			got, err := goReleaseDates(`<a href="#go1.30.0">go1.30.0 milestone</a> go1.29.0 (released 2027-02-01)`)
			require.NoError(t, err)
			assert.Equal(t, map[string]time.Time{"1.29.0": time.Date(2027, 2, 2, 0, 0, 0, 0, time.UTC)}, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("同じ版に違う日付が並べば読めないとする", func(t *testing.T) {
			t.Parallel()
			_, err := goReleaseDates("go1.27.0 (released 2026-08-19) go1.27.0 (released 2026-08-20)")
			require.ErrorIs(t, err, errGoReleasePage)
		})

		// 頁の形が変わって1件も読めないのを「該当の版が無い」と区別しないと、すべての版が取得できないまま黙る。
		t.Run("版と公開日の組が1件も無ければ読めないとする", func(t *testing.T) {
			t.Parallel()
			_, err := goReleaseDates("<h2>Release History</h2>")
			require.ErrorIs(t, err, errGoReleasePage)
		})

		t.Run("暦にない日付は読めないとする", func(t *testing.T) {
			t.Parallel()
			_, err := goReleaseDates("go1.27.0 (released 2026-02-30)")
			require.ErrorIs(t, err, errGoReleasePage)
		})
	})
}

func Test_goReleaseDatesFrom(t *testing.T) {
	t.Parallel()

	t.Run("リリースの頁を引いて読む", func(t *testing.T) {
		t.Parallel()
		client := fakeUpstream(t, respondText("/doc/devel/release", goReleasePageBody))
		got, err := goReleaseDatesFrom(t.Context(), client)
		require.NoError(t, err)
		assert.Len(t, got, 3)
	})

	t.Run("頁を引けなければエラー", func(t *testing.T) {
		t.Parallel()
		client := fakeUpstream(t, respondStatus(503))
		_, err := goReleaseDatesFrom(t.Context(), client)
		require.ErrorIs(t, err, errUpstreamStatus)
	})
}

func Test_corePublishedAt(t *testing.T) {
	t.Parallel()

	t.Run("go はリリースの頁の公開日の翌日の 00:00 UTC", func(t *testing.T) {
		t.Parallel()
		client := fakeUpstream(t, respondText("/doc/devel/release", goReleasePageBody))
		at, err := corePublishedAt(t.Context(), client, "go", "1.27.1")
		require.NoError(t, err)
		assert.Equal(t, time.Date(2026, 9, 3, 0, 0, 0, 0, time.UTC), at)
	})

	t.Run("go の版が頁に無ければ errNotFound", func(t *testing.T) {
		t.Parallel()
		client := fakeUpstream(t, respondText("/doc/devel/release", goReleasePageBody))
		_, err := corePublishedAt(t.Context(), client, "go", "1.27.2")
		require.ErrorIs(t, err, errNotFound)
	})

	t.Run("node は nodejs/node の Release の published_at", func(t *testing.T) {
		t.Parallel()
		client := fakeUpstream(t, respondJSON("/repos/nodejs/node/releases/tags/v26.13.1", `{"published_at":"2026-11-20T14:34:12Z"}`))
		at, err := corePublishedAt(t.Context(), client, "node", "26.13.1")
		require.NoError(t, err)
		assert.Equal(t, "2026-11-20T14:34:12Z", at.Format(time.RFC3339))
	})

	// 出所を持たないランタイムを黙って外すと、新しい core の道具が検査されないまま入る。
	t.Run("出所を持たないランタイムは errUnsupportedBackend", func(t *testing.T) {
		t.Parallel()
		_, err := corePublishedAt(t.Context(), nil, "python", "3.14.0")
		require.ErrorIs(t, err, errUnsupportedBackend)
	})
}

func Test_coreReleases(t *testing.T) {
	t.Parallel()

	t.Run("go は公式の版の一覧の安定版に、リリースの頁の日付を当てて並べる", func(t *testing.T) {
		t.Parallel()
		client := upstreamStub(t, map[string]string{
			"/doc/devel/release":         goReleasePageBody,
			"/dl/?mode=json&include=all": `[{"version":"go1.27.1","stable":true},{"version":"go1.27.0","stable":true},{"version":"go1.26","stable":true}]`,
		})
		got, err := coreReleases(t.Context(), client, "go", "1.27.0")
		require.NoError(t, err)
		assert.ElementsMatch(t, []release{
			{version: "1.27.0", at: time.Date(2026, 8, 20, 0, 0, 0, 0, time.UTC)},
			{version: "1.27.1", at: time.Date(2026, 9, 3, 0, 0, 0, 0, time.UTC)},
			{version: "1.26", at: time.Date(2026, 2, 11, 0, 0, 0, 0, time.UTC)},
		}, got)
	})

	t.Run("node は nodejs/node の Release の一覧", func(t *testing.T) {
		t.Parallel()
		client := fakeUpstream(t, respondJSON("/repos/nodejs/node/releases",
			`[{"tag_name":"v26.13.1","published_at":"2026-11-20T00:00:00Z"},{"tag_name":"v27.0.0-rc.1","published_at":"2026-12-01T00:00:00Z","prerelease":true}]`))
		got, err := coreReleases(t.Context(), client, "node", "26.13.1")
		require.NoError(t, err)
		assert.Equal(t, []release{{version: "26.13.1", at: time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)}}, got)
	})

	t.Run("出所を持たないランタイムは errUnsupportedBackend", func(t *testing.T) {
		t.Parallel()
		_, err := coreReleases(t.Context(), nil, "python", "3.14.0")
		require.ErrorIs(t, err, errUnsupportedBackend)
	})

	// 頁の形が一部だけ変わって、新しい版の日付を読み落としたまま最新を決めると、更新を見落としたまま正常に見える。
	t.Run("go のいまの版より新しい安定版の日付が頁に無ければ errMissingTime", func(t *testing.T) {
		t.Parallel()
		client := upstreamStub(t, map[string]string{
			"/doc/devel/release":         goReleasePageBody,
			"/dl/?mode=json&include=all": `[{"version":"go1.27.2","stable":true},{"version":"go1.27.1","stable":true}]`,
		})
		_, err := coreReleases(t.Context(), client, "go", "1.27.1")
		require.ErrorIs(t, err, errMissingTime)
	})
}

func Test_goListedReleases(t *testing.T) {
	t.Parallel()

	type listedVersion = struct {
		Version string `json:"version"`
		Stable  bool   `json:"stable"`
	}
	dates := map[string]time.Time{"1.27.1": time.Date(2026, 9, 3, 0, 0, 0, 0, time.UTC)}

	t.Run("安定版でないものを並べず、いまの版より古い版の日付の欠けは並べないだけ", func(t *testing.T) {
		t.Parallel()
		got, err := goListedReleases([]listedVersion{
			{Version: "go1.28rc1", Stable: false},
			{Version: "go1.27.1", Stable: true},
			{Version: "go1.26.9", Stable: true},
		}, dates, "1.27.1")
		require.NoError(t, err)
		assert.Equal(t, []release{{version: "1.27.1", at: dates["1.27.1"]}}, got)
	})

	for name, listed := range map[string][]listedVersion{
		"空":                  {},
		"null（nil）":          nil,
		"欄の名前が崩れた要素だけ":       {{}},
		"数値の版でも stable が偽だけ": {{Version: "go1.27.2", Stable: false}},
		"stable でも比べられない版だけ": {{Version: "go1.28rc1", Stable: true}},
	} {
		t.Run("公式の一覧から安定版を1件も読めなければ errNotFound（"+name+"）", func(t *testing.T) {
			t.Parallel()
			_, err := goListedReleases(listed, dates, "1.27.1")
			require.ErrorIs(t, err, errNotFound)
		})
	}

	t.Run("いまの版より新しい安定版の日付が無ければ errMissingTime", func(t *testing.T) {
		t.Parallel()
		_, err := goListedReleases([]listedVersion{{Version: "go1.27.2", Stable: true}}, dates, "1.27.1")
		require.ErrorIs(t, err, errMissingTime)
	})

	t.Run("いまの版を比べられなければエラー", func(t *testing.T) {
		t.Parallel()
		_, err := goListedReleases([]listedVersion{{Version: "go1.27.2", Stable: true}}, dates, "x")
		require.ErrorIs(t, err, errIncomparableVersion)
	})
}
