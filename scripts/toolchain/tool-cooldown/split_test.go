package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_logBlocking(t *testing.T) {
	t.Run("落とす理由を書き、github ならその後に error 注釈を1行だけ書く", func(t *testing.T) {
		lines := logLines(captureLog(t, func() { logBlocking("壊れています", miseFile, true) }))
		assert.Equal(t, []string{"❌ 壊れています", "::error file=" + miseFile + "::壊れています"}, lines)
	})

	t.Run("github でなければ落とす理由の1行だけを書く", func(t *testing.T) {
		lines := logLines(captureLog(t, func() { logBlocking("壊れています", miseFile, false) }))
		assert.Equal(t, []string{"❌ 壊れています"}, lines)
	})
}

// logPrefix は、標準の log が既定の flag で行頭に付ける日付と時刻に一致します。
var logPrefix = regexp.MustCompile(`^\d{4}/\d{2}/\d{2} \d{2}:\d{2}:\d{2} `)

// logLines は、ログの出力 out を行に分け、各行の頭の日付と時刻を除いた本文を返します。末尾の改行は空の行に数えない。
func logLines(out string) []string {
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	for i, l := range lines {
		lines[i] = logPrefix.ReplaceAllString(l, "")
	}

	return lines
}

func Test_githubReleasesURL(t *testing.T) {
	t.Parallel()

	t.Run("1頁目には page を付けない", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, githubAPI+"o/r/releases?per_page=100", githubReleasesURL("o/r", 1))
	})
	t.Run("2頁目からは page を付ける", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, githubAPI+"o/r/releases?per_page=100&page=3", githubReleasesURL("o/r", 3))
	})
}

func Test_pastReleasePages(t *testing.T) {
	t.Parallel()

	out := []release{{version: "1.0.0"}}
	t.Run("上限を越えた頁が空なら読んだ版を返す", func(t *testing.T) {
		t.Parallel()
		got, err := pastReleasePages(out, 0, "o/r", "1.0.0")
		require.NoError(t, err)
		assert.Equal(t, out, got)
	})
	t.Run("上限を越えた頁に版が在れば errNotFound", func(t *testing.T) {
		t.Parallel()
		_, err := pastReleasePages(out, 1, "o/r", "0.9.0")
		require.ErrorIs(t, err, errNotFound)
		assert.ErrorContains(t, err, "0.9.0")
	})
}

func Test_stableGithubReleases(t *testing.T) {
	t.Parallel()

	at := outdatedNow.AddDate(0, 0, -3)
	t.Run("prerelease・draft・安定版でない tag を除き、v を落として返す", func(t *testing.T) {
		t.Parallel()
		got, found, err := stableGithubReleases([]githubRelease{
			{TagName: "v1.2.0", PublishedAt: at},
			{TagName: "v1.3.0", PublishedAt: at, Prerelease: true},
			{TagName: "v1.4.0", PublishedAt: at, Draft: true},
			{TagName: "v1.5.0-rc1", PublishedAt: at},
		}, "o/r", "1.2.0")
		require.NoError(t, err)
		assert.True(t, found)
		assert.Equal(t, []release{{version: "1.2.0", at: at}}, got)
	})
	t.Run("pinned が無ければ found は偽", func(t *testing.T) {
		t.Parallel()
		_, found, err := stableGithubReleases([]githubRelease{{TagName: "1.2.0", PublishedAt: at}}, "o/r", "1.1.0")
		require.NoError(t, err)
		assert.False(t, found)
	})
	t.Run("安定版が published_at を欠けば errMissingTime", func(t *testing.T) {
		t.Parallel()
		_, _, err := stableGithubReleases([]githubRelease{{TagName: "v1.2.0"}}, "o/r", "1.2.0")
		require.ErrorIs(t, err, errMissingTime)
		assert.ErrorContains(t, err, "o/r@v1.2.0")
	})
}

func Test_earliestUpload(t *testing.T) {
	t.Parallel()

	early := outdatedNow.AddDate(0, 0, -5)
	late := outdatedNow.AddDate(0, 0, -1)
	t.Run("yank されていない配布物の最も早い時刻を返す", func(t *testing.T) {
		t.Parallel()
		got, err := earliestUpload([]pypiFile{
			{UploadTime: late},
			{UploadTime: outdatedNow.AddDate(0, 0, -9), Yanked: true},
			{UploadTime: early},
		}, "p@1.0")
		require.NoError(t, err)
		assert.Equal(t, early, got)
	})
	t.Run("すべて yank されていればゼロ値を返す", func(t *testing.T) {
		t.Parallel()
		got, err := earliestUpload([]pypiFile{{UploadTime: early, Yanked: true}}, "p@1.0")
		require.NoError(t, err)
		assert.True(t, got.IsZero())
	})
	t.Run("yank されていない配布物が時刻を欠けば errMissingTime", func(t *testing.T) {
		t.Parallel()
		_, err := earliestUpload([]pypiFile{{UploadTime: early}, {}}, "p@1.0")
		require.ErrorIs(t, err, errMissingTime)
		assert.ErrorContains(t, err, "p@1.0 の upload_time_iso_8601")
	})
}

func Test_writeActionable(t *testing.T) {
	t.Parallel()

	t.Run("候補が無ければなしと書く", func(t *testing.T) {
		t.Parallel()
		var b strings.Builder
		writeActionable(&b, nil)
		assert.Equal(t, "## 今すぐ上げられる\n\nなし。\n\n", b.String())
	})
	t.Run("候補ごとに行を書き、mise 本体と commit の pin には上げ方を添える", func(t *testing.T) {
		t.Parallel()
		var b strings.Builder
		writeActionable(&b, []candidate{
			{tool: tool{key: "lefthook", version: "2.1.10", file: miseFile}, eligible: "2.1.11", eligibleAge: 19},
			{tool: tool{key: "mise", version: "1.0.0", file: miseFile, self: true}, eligible: "1.1.0", eligibleAge: 20},
			{tool: tool{key: semgrepRulesKey, version: "a", file: "x.mk"}, eligible: "b", eligibleAge: 21, commit: &commitSurvey{}},
		})
		body := b.String()
		assert.Contains(t, body, "| `lefthook` | 2.1.10 | **2.1.11** | 19d | `"+miseFile+"` |\n")
		assert.Contains(t, body, "`make pin-mise-resolve` で写しを書く")
		assert.Contains(t, body, "`SEMGREP_RULES_SHA256` も同時に上げる")
	})
}

func Test_writeHeld(t *testing.T) {
	t.Parallel()

	t.Run("候補が無ければなしと書く", func(t *testing.T) {
		t.Parallel()
		var b strings.Builder
		writeHeld(&b, nil)
		assert.Equal(t, "## 窓が明けるのを待っている\n\nなし。\n\n", b.String())
	})
	t.Run("候補ごとに行を書き、mise 本体には上げ方を添え、末尾に説明を書く", func(t *testing.T) {
		t.Parallel()
		var b strings.Builder
		writeHeld(&b, []candidate{
			{tool: tool{key: "gofumpt", version: "0.11.0"}, latest: "0.12.0", latestAge: 1, window: releaseWindowDays},
			{tool: tool{key: "mise", version: "1.0.0", self: true}, latest: "1.1.0", latestAge: 2, window: releaseWindowDays},
		})
		body := b.String()
		assert.Contains(t, body, "| `gofumpt` | 0.11.0 | 0.12.0 | 1d | 14d |\n")
		assert.Contains(t, body, "`mise`（`min_version`。")
		assert.Contains(t, body, "major 跨ぎもここに出ます")
	})
}

// fullCommitPage は、first を先頭に置き、残りを窓の内側の commit で埋めた commitsPerPage 件の1頁を返す。
func fullCommitPage(first string) string {
	entries := []string{first}
	for i := 1; i < commitsPerPage; i++ {
		entries = append(entries, commitJSON(fmt.Sprintf("%040x", commitsPerPage+i), daysAgo(1), "rootf"))
	}

	return "[" + strings.Join(entries, ",") + "]"
}

// commitBodies は commitJSON の字面を commitBody に読みます。
func commitBodies(t *testing.T, commits ...string) []commitBody {
	t.Helper()
	var out []commitBody
	require.NoError(t, json.Unmarshal([]byte("["+strings.Join(commits, ",")+"]"), &out))

	return out
}

func Test_commitScan_add(t *testing.T) {
	t.Parallel()

	t.Run("commit を足し、pin と窓を満たす commit を記録する", func(t *testing.T) {
		t.Parallel()
		var s commitScan
		require.NoError(t, s.add(commitBodies(t, commitJSON(semgrepNewer, daysAgo(1), "r1")), semgrepRulesRepo, semgrepPin, releaseWindowDays, outdatedNow))
		assert.False(t, s.pinSeen)
		assert.False(t, s.eligible)
		require.NoError(t, s.add(commitBodies(t, commitJSON(semgrepPin, daysAgo(30), "r0")), semgrepRulesRepo, semgrepPin, releaseWindowDays, outdatedNow))
		assert.True(t, s.pinSeen)
		assert.True(t, s.eligible)
		require.Len(t, s.out, 2)
		assert.Equal(t, "r0", s.out[1].tree)
	})
	t.Run("一度記録した pin と窓は後の頁で消えない", func(t *testing.T) {
		t.Parallel()
		s := commitScan{pinSeen: true, eligible: true}
		require.NoError(t, s.add(commitBodies(t, commitJSON(semgrepNewer, daysAgo(1), "r1")), semgrepRulesRepo, semgrepPin, releaseWindowDays, outdatedNow))
		assert.True(t, s.pinSeen)
		assert.True(t, s.eligible)
	})
	for name, c := range map[string]string{
		"sha が無い":          commitJSON("", daysAgo(1), "r1"),
		"committer の日付が無い": `{"sha":"` + semgrepNewer + `","commit":{"tree":{"sha":"r1"}}}`,
		"tree が無い":         commitJSON(semgrepNewer, daysAgo(1), ""),
	} {
		t.Run(name+"commit は errNotFound", func(t *testing.T) {
			t.Parallel()
			var s commitScan
			err := s.add(commitBodies(t, c), semgrepRulesRepo, semgrepPin, releaseWindowDays, outdatedNow)
			require.ErrorIs(t, err, errNotFound)
		})
	}
}

func Test_scanCommitPages(t *testing.T) {
	t.Parallel()

	scan := func(t *testing.T, routes map[string]string) (commitScan, error) {
		t.Helper()

		return scanCommitPages(t.Context(), upstreamStub(t, routes), semgrepRulesRepo, semgrepPin, releaseWindowDays, outdatedNow)
	}

	t.Run("pin と窓を満たす commit が現れた頁で止める", func(t *testing.T) {
		t.Parallel()
		page := "[" + commitJSON(semgrepPin, daysAgo(30), "r0") + "," + strings.TrimPrefix(freshPage(1), "[")
		s, err := scan(t, map[string]string{commitsPageURI(1): page})
		require.NoError(t, err)
		assert.True(t, s.pinSeen)
		assert.True(t, s.eligible)
		assert.Len(t, s.out, commitsPerPage+1)
	})
	t.Run("満杯の頁で pin だけが現れれば、窓を満たす commit が現れる頁まで読み進める", func(t *testing.T) {
		t.Parallel()
		s, err := scan(t, map[string]string{
			commitsPageURI(1): fullCommitPage(commitJSON(semgrepPin, daysAgo(1), "r0")),
			commitsPageURI(2): "[" + commitJSON(semgrepNewer, daysAgo(30), "r1") + "]",
		})
		require.NoError(t, err)
		assert.True(t, s.pinSeen)
		assert.True(t, s.eligible)
		require.Len(t, s.out, commitsPerPage+1)
		assert.Equal(t, "r1", s.out[commitsPerPage].tree)
	})
	t.Run("満杯の頁で窓を満たす commit だけが現れれば、pin が現れる頁まで読み進める", func(t *testing.T) {
		t.Parallel()
		page := make([]string, 0, commitsPerPage)
		for i := 1; i < commitsPerPage; i++ {
			page = append(page, commitJSON(fmt.Sprintf("%040x", commitsPerPage+i), daysAgo(1), "rootf"))
		}
		page = append(page, commitJSON(semgrepNewer, daysAgo(30), "r1"))
		s, err := scan(t, map[string]string{
			commitsPageURI(1): "[" + strings.Join(page, ",") + "]",
			commitsPageURI(2): "[" + commitJSON(semgrepPin, daysAgo(40), "r0") + "]",
		})
		require.NoError(t, err)
		assert.True(t, s.pinSeen)
		assert.True(t, s.eligible)
		require.Len(t, s.out, commitsPerPage+1)
		assert.Equal(t, "r1", s.out[commitsPerPage-1].tree)
		assert.Equal(t, "r0", s.out[commitsPerPage].tree)
	})
	t.Run("一覧が尽きれば、両方が現れていなくても読んだ分を返す", func(t *testing.T) {
		t.Parallel()
		s, err := scan(t, map[string]string{commitsListURI: "[" + commitJSON(semgrepNewer, daysAgo(1), "r1") + "]"})
		require.NoError(t, err)
		assert.False(t, s.pinSeen)
		assert.Len(t, s.out, 1)
	})
	t.Run("上限の頁まで読んで止める", func(t *testing.T) {
		t.Parallel()
		routes := map[string]string{}
		for page := 1; page <= maxCommitPages; page++ {
			routes[commitsPageURI(page)] = freshPage(page)
		}
		s, err := scan(t, routes)
		require.NoError(t, err)
		assert.Len(t, s.out, maxCommitPages*commitsPerPage)
	})
	t.Run("最初の頁が空なら errNotFound", func(t *testing.T) {
		t.Parallel()
		_, err := scan(t, map[string]string{commitsListURI: "[]"})
		require.ErrorIs(t, err, errNotFound)
	})
	t.Run("一覧を引けなければその誤りを返す", func(t *testing.T) {
		t.Parallel()
		_, err := scan(t, map[string]string{})
		require.ErrorIs(t, err, errNotFound)
	})
	t.Run("頁の commit が欠けていれば errNotFound", func(t *testing.T) {
		t.Parallel()
		_, err := scan(t, map[string]string{commitsListURI: "[" + commitJSON(semgrepNewer, daysAgo(1), "") + "]"})
		require.ErrorIs(t, err, errNotFound)
	})
}
