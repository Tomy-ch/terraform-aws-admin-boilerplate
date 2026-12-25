package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const goReleasePageBody = `<h2 id="go1.27.0">go1.27.0 (released 2026-08-19)</h2>
<p>go1.27.1 (released 2026-09-02) includes security fixes. See the <a href="#go1.27.1">go1.27.1 milestone</a>.</p>
<p>go1.27.1 (released 2026-09-02) also mentioned twice.</p>
<h2 id="go1.26">go1.26 (released 2026-02-10)</h2>`

const pythonListPath = "/api/v2/downloads/release/?is_published=true&pre_release=false"

func pythonQueryPath(version string) string {
	return "/api/v2/downloads/release/?name=Python%20" + version
}

// pythonRecord は、名前・is_published・pre_release・release_date の4つ組を python.org の版の記録の JSON の配列にする。
// release_date が空なら null にする。
func pythonRecord(nameDates ...any) string {
	var b strings.Builder
	b.WriteString("[")
	for i := 0; i+3 < len(nameDates); i += 4 {
		if i > 0 {
			b.WriteString(",")
		}
		date := "null"
		if d, _ := nameDates[i+3].(string); d != "" {
			date = `"` + d + `"`
		}
		fmt.Fprintf(&b, `{"name":%q,"is_published":%t,"pre_release":%t,"release_date":%s}`,
			nameDates[i], nameDates[i+1], nameDates[i+2], date)
	}
	b.WriteString("]")

	return b.String()
}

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

	t.Run("python は python.org の版の記録の release_date", func(t *testing.T) {
		t.Parallel()
		client := upstreamStub(t, map[string]string{pythonQueryPath("3.14.10"): pythonRecord("Python 3.14.10", true, false, "2026-10-25T04:15:45Z")})
		at, err := corePublishedAt(t.Context(), client, "python", "3.14.10")
		require.NoError(t, err)
		assert.Equal(t, "2026-10-25T04:15:45Z", at.Format(time.RFC3339))
	})

	t.Run("出所を持たないランタイムは errUnsupportedBackend", func(t *testing.T) {
		t.Parallel()
		_, err := corePublishedAt(t.Context(), nil, "ruby", "3.4.0")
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

	t.Run("python は python.org の公開済みの安定版の一覧", func(t *testing.T) {
		t.Parallel()
		client := upstreamStub(t, map[string]string{pythonListPath: pythonRecord("Python 3.14.10", true, false, "2026-10-25T04:15:45Z")})
		got, err := coreReleases(t.Context(), client, "python", "3.14.10")
		require.NoError(t, err)
		assert.Equal(t, []release{{version: "3.14.10", at: time.Date(2026, 10, 25, 4, 15, 45, 0, time.UTC)}}, got)
	})

	t.Run("出所を持たないランタイムは errUnsupportedBackend", func(t *testing.T) {
		t.Parallel()
		_, err := coreReleases(t.Context(), nil, "ruby", "3.4.0")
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

	// 古い版の日付の欠けを並べないだけにすると、全件が欠けたとき空の一覧が成功として返る。
	t.Run("安定版がすべていまの版以下で日付を欠けば errMissingTime", func(t *testing.T) {
		t.Parallel()
		_, err := goListedReleases([]listedVersion{{Version: "go1.27.0", Stable: true}, {Version: "go1.26.9", Stable: true}}, dates, "1.27.1")
		require.ErrorIs(t, err, errMissingTime)
	})

	t.Run("いまの版より新しい安定版の日付が無ければ errMissingTime", func(t *testing.T) {
		t.Parallel()
		_, err := goListedReleases([]listedVersion{{Version: "go1.27.2", Stable: true}}, dates, "1.27.1")
		require.ErrorIs(t, err, errMissingTime)
	})

	t.Run("日付付きの現行版があっても新しい安定版の日付欠落で失敗する", func(t *testing.T) {
		t.Parallel()
		_, err := goListedReleases([]listedVersion{{Version: "go1.27.2", Stable: true}, {Version: "go1.27.1", Stable: true}}, dates, "1.27.1")
		require.ErrorIs(t, err, errMissingTime)
	})

	t.Run("いまの版を比べられなければエラー", func(t *testing.T) {
		t.Parallel()
		_, err := goListedReleases([]listedVersion{{Version: "go1.27.2", Stable: true}}, dates, "x")
		require.ErrorIs(t, err, errIncomparableVersion)
	})
}

func Test_pythonReleaseAt(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("名前で引いた公開済みの安定版の release_date を返す", func(t *testing.T) {
			t.Parallel()
			client := upstreamStub(t, map[string]string{pythonQueryPath("3.14.10"): pythonRecord("Python 3.14.10", true, false, "2026-10-25T04:15:45Z")})
			at, err := pythonReleaseAt(t.Context(), client, "3.14.10")
			require.NoError(t, err)
			assert.Equal(t, "2026-10-25T04:15:45Z", at.Format(time.RFC3339))
		})

		// 上流が name の絞り込みを無視して一覧を返しても、別の版の日付を採らない。
		t.Run("名前の違う記録と、未公開・プレリリースの記録を読まない", func(t *testing.T) {
			t.Parallel()
			client := upstreamStub(t, map[string]string{pythonQueryPath("3.14.10"): pythonRecord(
				"Python 3.14.9", true, false, "2026-10-21T13:08:09Z",
				"Python 3.14.10", false, false, "2026-10-24T00:00:00Z",
				"Python 3.14.10", true, true, "2026-10-23T00:00:00Z",
				"Python 3.14.10", true, false, "2026-10-25T04:15:45Z",
			)})
			at, err := pythonReleaseAt(t.Context(), client, "3.14.10")
			require.NoError(t, err)
			assert.Equal(t, "2026-10-25T04:15:45Z", at.Format(time.RFC3339))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, body := range map[string]string{
			"空の配列":        "[]",
			"未公開の記録だけ":    pythonRecord("Python 3.14.10", false, false, "2026-10-25T04:15:45Z"),
			"プレリリースの記録だけ": pythonRecord("Python 3.14.10", true, true, "2026-10-25T04:15:45Z"),
			"別の版の記録だけ":    pythonRecord("Python 3.14.1", true, false, "2026-10-25T04:15:45Z"),
		} {
			t.Run("該当する記録が無ければ errNotFound（"+name+"）", func(t *testing.T) {
				t.Parallel()
				client := upstreamStub(t, map[string]string{pythonQueryPath("3.14.10"): body})
				_, err := pythonReleaseAt(t.Context(), client, "3.14.10")
				require.ErrorIs(t, err, errNotFound)
			})
		}

		t.Run("該当する記録が2件あれば errAmbiguousRelease", func(t *testing.T) {
			t.Parallel()
			client := upstreamStub(t, map[string]string{pythonQueryPath("3.14.10"): pythonRecord(
				"Python 3.14.10", true, false, "2026-10-25T04:15:45Z",
				"Python 3.14.10", true, false, "2026-10-26T04:15:45Z",
			)})
			_, err := pythonReleaseAt(t.Context(), client, "3.14.10")
			require.ErrorIs(t, err, errAmbiguousRelease)
		})

		// ゼロ値の時刻を返すと公開から数十年経った扱いになり、窓を無条件に通過する。
		t.Run("release_date が欠ければ errMissingTime", func(t *testing.T) {
			t.Parallel()
			client := upstreamStub(t, map[string]string{pythonQueryPath("3.14.10"): pythonRecord("Python 3.14.10", true, false, "")})
			_, err := pythonReleaseAt(t.Context(), client, "3.14.10")
			require.ErrorIs(t, err, errMissingTime)
		})

		t.Run("上流が 404 なら errNotFound", func(t *testing.T) {
			t.Parallel()
			_, err := pythonReleaseAt(t.Context(), upstreamStub(t, map[string]string{}), "3.14.10")
			require.ErrorIs(t, err, errNotFound)
		})

		// 版の文字列がクエリを足せると、上流が別の条件で答えた記録を採る。
		t.Run("版の中の & と空白はクエリの区切りにならない", func(t *testing.T) {
			t.Parallel()
			client := upstreamStub(t, map[string]string{
				"/api/v2/downloads/release/?name=Python%203.14.10%26is_published%3Dtrue": pythonRecord("Python 3.14.10&is_published=true", true, false, "2026-10-25T04:15:45Z"),
			})
			at, err := pythonReleaseAt(t.Context(), client, "3.14.10&is_published=true")
			require.NoError(t, err)
			assert.Equal(t, "2026-10-25T04:15:45Z", at.Format(time.RFC3339))
		})
	})
}

func Test_pythonReleases(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("名前が Python X.Y.Z の公開済みの安定版だけを並べる", func(t *testing.T) {
			t.Parallel()
			client := upstreamStub(t, map[string]string{pythonListPath: pythonRecord(
				"Python 3.14.10", true, false, "2026-10-25T04:15:45Z",
				"Python 3.14.9", true, false, "2026-10-21T13:08:09Z",
				"Python install manager 26.5", true, false, "2026-11-01T00:00:00Z",
				"Python 3.15.0a1", true, false, "2026-11-02T00:00:00Z",
				"Python 3.15.0", true, true, "2026-11-03T00:00:00Z",
				"Python 3.15.1", false, false, "2026-11-04T00:00:00Z",
			)})
			got, err := pythonReleases(t.Context(), client, "3.14.10")
			require.NoError(t, err)
			assert.ElementsMatch(t, []release{
				{version: "3.14.10", at: time.Date(2026, 10, 25, 4, 15, 45, 0, time.UTC)},
				{version: "3.14.9", at: time.Date(2026, 10, 21, 13, 8, 9, 0, time.UTC)},
			}, got)
		})

		t.Run("いまの版より古い版の日付の欠けは並べないだけ", func(t *testing.T) {
			t.Parallel()
			client := upstreamStub(t, map[string]string{pythonListPath: pythonRecord(
				"Python 3.14.10", true, false, "2026-10-25T04:15:45Z",
				"Python 2.0.1", true, false, "",
			)})
			got, err := pythonReleases(t.Context(), client, "3.14.10")
			require.NoError(t, err)
			assert.Equal(t, []release{{version: "3.14.10", at: time.Date(2026, 10, 25, 4, 15, 45, 0, time.UTC)}}, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		// 一覧の形が変わって1件も読めないのを「更新が無い」と区別しないと、棚卸しが黙って空になる。
		for name, body := range map[string]string{
			"空の配列":               "[]",
			"null":               "null",
			"install manager だけ": pythonRecord("Python install manager 26.5", true, false, "2026-11-01T00:00:00Z"),
			"プレリリースだけ":           pythonRecord("Python 3.15.0", true, true, "2026-11-03T00:00:00Z"),
		} {
			t.Run("安定版を1件も読めなければ errNotFound（"+name+"）", func(t *testing.T) {
				t.Parallel()
				client := upstreamStub(t, map[string]string{pythonListPath: body})
				_, err := pythonReleases(t.Context(), client, "3.14.10")
				require.ErrorIs(t, err, errNotFound)
			})
		}

		// 古い版の日付の欠けを並べないだけにすると、全件が欠けたとき空の一覧が成功として返る。
		t.Run("安定版がすべていまの版以下で日付を欠けば errMissingTime", func(t *testing.T) {
			t.Parallel()
			client := upstreamStub(t, map[string]string{pythonListPath: pythonRecord(
				"Python 3.14.10", true, false, "",
				"Python 2.0.1", true, false, "",
			)})
			_, err := pythonReleases(t.Context(), client, "3.14.10")
			require.ErrorIs(t, err, errMissingTime)
		})

		t.Run("いまの版より新しい安定版の日付が欠ければ errMissingTime", func(t *testing.T) {
			t.Parallel()
			client := upstreamStub(t, map[string]string{pythonListPath: pythonRecord("Python 3.14.11", true, false, "")})
			_, err := pythonReleases(t.Context(), client, "3.14.10")
			require.ErrorIs(t, err, errMissingTime)
		})

		t.Run("日付付きの現行版があっても新しい安定版の日付欠落で失敗する", func(t *testing.T) {
			t.Parallel()
			client := upstreamStub(t, map[string]string{pythonListPath: pythonRecord(
				"Python 3.14.10", true, false, "2026-10-25T04:15:45Z",
				"Python 3.14.11", true, false, "",
			)})
			_, err := pythonReleases(t.Context(), client, "3.14.10")
			require.ErrorIs(t, err, errMissingTime)
		})

		t.Run("いまの版を比べられなければエラー", func(t *testing.T) {
			t.Parallel()
			client := upstreamStub(t, map[string]string{pythonListPath: pythonRecord("Python 3.14.11", true, false, "")})
			_, err := pythonReleases(t.Context(), client, "x")
			require.ErrorIs(t, err, errIncomparableVersion)
		})

		t.Run("上流が応答しなければエラー", func(t *testing.T) {
			t.Parallel()
			client := fakeUpstream(t, respondStatus(503))
			_, err := pythonReleases(t.Context(), client, "3.14.10")
			require.ErrorIs(t, err, errUpstreamStatus)
		})
	})
}
