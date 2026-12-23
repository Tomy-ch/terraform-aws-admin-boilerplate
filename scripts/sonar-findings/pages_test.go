package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// rawIssue は頁に置く所見の JSON を組み立てます。
func rawIssue(key, severity string, impacts ...string) map[string]any {
	ims := make([]map[string]string, 0, len(impacts))
	for _, s := range impacts {
		ims = append(ims, map[string]string{"softwareQuality": "MAINTAINABILITY", "severity": s})
	}

	return map[string]any{
		"key": key, "rule": "go:S3776", "severity": severity, "message": "m",
		"component": "proj:scripts/a/main.go", "line": 10, "impacts": ims,
	}
}

// withStatus は所見に API の issueStatus を足します。
func withStatus(is map[string]any, status string) map[string]any {
	is["issueStatus"] = status

	return is
}

func writePage(t *testing.T, dir, name string, index, size, total int, issues ...map[string]any) {
	t.Helper()
	if issues == nil {
		issues = []map[string]any{}
	}
	body := map[string]any{
		"paging": map[string]int{"pageIndex": index, "pageSize": size, "total": total},
		"issues": issues,
	}
	data, err := json.Marshal(body)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, name), data, 0o600))
}

func writeRaw(t *testing.T, dir, name, body string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600))
}

func keys(issues []issue) []string {
	out := make([]string, 0, len(issues))
	for _, is := range issues {
		out = append(out, is.Key)
	}

	return out
}

func Test_readPages(t *testing.T) {
	t.Parallel()

	t.Run("total が0の1頁は所見0件として読む", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writePage(t, dir, "page-1.json", 1, 500, 0)
		got, err := readPages(dir)
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("複数の頁を頁の順に並べる", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writePage(t, dir, "page-2.json", 2, 2, 3, rawIssue("c", "MAJOR"))
		writePage(t, dir, "page-1.json", 1, 2, 3, rawIssue("a", "MAJOR"), rawIssue("b", "MAJOR"))
		got, err := readPages(dir)
		require.NoError(t, err)
		assert.Equal(t, []string{"a", "b", "c"}, keys(got))
	})

	t.Run("total がちょうど pageSize の倍数なら最後の頁も満杯で通る", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writePage(t, dir, "page-1.json", 1, 1, 2, rawIssue("a", "MAJOR"))
		writePage(t, dir, "page-2.json", 2, 1, 2, rawIssue("b", "MAJOR"))
		got, err := readPages(dir)
		require.NoError(t, err)
		assert.Equal(t, []string{"a", "b"}, keys(got))
	})

	t.Run("頁が1つも無ければ所見なしと読まない", func(t *testing.T) {
		t.Parallel()
		_, err := readPages(t.TempDir())
		require.ErrorIs(t, err, errNoPages)
	})

	t.Run("ディレクトリが無ければ誤り", func(t *testing.T) {
		t.Parallel()
		_, err := readPages(filepath.Join(t.TempDir(), "missing"))
		require.ErrorIs(t, err, errPage)
	})

	t.Run("頁の外のファイルがあれば誤り", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writePage(t, dir, "page-1.json", 1, 500, 0)
		writeRaw(t, dir, "page-1.json.tmp", "{}")
		_, err := readPages(dir)
		require.ErrorIs(t, err, errPageName)
	})

	t.Run("頁の名前のディレクトリは誤り", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, os.Mkdir(filepath.Join(dir, "page-1.json"), 0o700))
		_, err := readPages(dir)
		require.ErrorIs(t, err, errPageName)
	})

	t.Run("0 始まりの頁の名前は誤り", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writePage(t, dir, "page-0.json", 0, 500, 0)
		_, err := readPages(dir)
		require.ErrorIs(t, err, errPageName)
	})

	t.Run("途中の頁が欠けていれば誤り", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writePage(t, dir, "page-1.json", 1, 1, 3, rawIssue("a", "MAJOR"))
		writePage(t, dir, "page-3.json", 3, 1, 3, rawIssue("c", "MAJOR"))
		_, err := readPages(dir)
		require.ErrorIs(t, err, errPageGap)
	})

	t.Run("末尾の頁が欠けていれば所見なしと読まない", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writePage(t, dir, "page-1.json", 1, 2, 3, rawIssue("a", "BLOCKER"), rawIssue("b", "MAJOR"))
		_, err := readPages(dir)
		require.ErrorIs(t, err, errPaging)
		assert.Contains(t, err.Error(), "からは 2 個")
	})

	t.Run("total より頁が多ければ誤り", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writePage(t, dir, "page-1.json", 1, 1, 1, rawIssue("a", "MAJOR"))
		writePage(t, dir, "page-2.json", 2, 1, 1)
		_, err := readPages(dir)
		require.ErrorIs(t, err, errPaging)
	})

	t.Run("最後でない頁が満杯でなければ誤り", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writePage(t, dir, "page-1.json", 1, 2, 3, rawIssue("a", "MAJOR"))
		writePage(t, dir, "page-2.json", 2, 2, 3, rawIssue("c", "MAJOR"))
		_, err := readPages(dir)
		require.ErrorIs(t, err, errPaging)
		assert.Contains(t, err.Error(), "最後の頁ではない")
	})

	t.Run("最後でない頁が pageSize より多ければ誤り", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writePage(t, dir, "page-1.json", 1, 2, 3, rawIssue("a", "MAJOR"), rawIssue("b", "MAJOR"), rawIssue("c", "MAJOR"))
		writePage(t, dir, "page-2.json", 2, 2, 3)
		_, err := readPages(dir)
		require.ErrorIs(t, err, errPaging)
		assert.Contains(t, err.Error(), "最後の頁ではない")
	})

	t.Run("所見の数が total と合わなければ誤り", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writePage(t, dir, "page-1.json", 1, 500, 2, rawIssue("a", "MAJOR"))
		_, err := readPages(dir)
		require.ErrorIs(t, err, errPaging)
		assert.Contains(t, err.Error(), "total は 2 件")
	})

	t.Run("pageIndex がファイル名と違えば誤り", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writePage(t, dir, "page-1.json", 2, 500, 0)
		_, err := readPages(dir)
		require.ErrorIs(t, err, errPaging)
	})

	t.Run("頁どうしの total が違えば誤り", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writePage(t, dir, "page-1.json", 1, 1, 2, rawIssue("a", "MAJOR"))
		writePage(t, dir, "page-2.json", 2, 1, 3, rawIssue("b", "MAJOR"))
		_, err := readPages(dir)
		require.ErrorIs(t, err, errPaging)
	})

	t.Run("頁どうしの pageSize が違えば誤り", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writePage(t, dir, "page-1.json", 1, 1, 2, rawIssue("a", "MAJOR"))
		writePage(t, dir, "page-2.json", 2, 2, 2, rawIssue("b", "MAJOR"))
		_, err := readPages(dir)
		require.ErrorIs(t, err, errPaging)
	})

	t.Run("pageSize が0なら誤り", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writePage(t, dir, "page-1.json", 1, 0, 0)
		_, err := readPages(dir)
		require.ErrorIs(t, err, errPaging)
		assert.Contains(t, err.Error(), "pageSize 0")
	})

	t.Run("total が負なら誤り", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writePage(t, dir, "page-1.json", 1, 500, -1)
		_, err := readPages(dir)
		require.ErrorIs(t, err, errPaging)
		assert.Contains(t, err.Error(), "total -1")
	})

	t.Run("同じ所見が2つの頁に現れたら誤り", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writePage(t, dir, "page-1.json", 1, 1, 2, rawIssue("a", "MAJOR"))
		writePage(t, dir, "page-2.json", 2, 1, 2, rawIssue("a", "MAJOR"))
		_, err := readPages(dir)
		require.ErrorIs(t, err, errDupIssue)
	})

	t.Run("同じ頁の中で同じ所見が重なれば誤り", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writePage(t, dir, "page-1.json", 1, 500, 2, rawIssue("a", "MAJOR"), rawIssue("a", "MAJOR"))
		_, err := readPages(dir)
		require.ErrorIs(t, err, errDupIssue)
	})

	t.Run("頁の名前の symlink は誤り", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		other := t.TempDir()
		writePage(t, other, "page-1.json", 1, 500, 0)
		require.NoError(t, os.Symlink(filepath.Join(other, "page-1.json"), filepath.Join(dir, "page-1.json")))
		_, err := readPages(dir)
		require.ErrorIs(t, err, errPageName)
	})

	t.Run("桁あふれする頁の番号は誤り", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeRaw(t, dir, "page-99999999999999999999.json", "{}")
		_, err := readPages(dir)
		require.ErrorIs(t, err, errPageName)
	})

	t.Run("読めない頁は誤り", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeRaw(t, dir, "page-1.json", `{"errors":[{"msg":"Insufficient privileges"}]}`)
		_, err := readPages(dir)
		require.ErrorIs(t, err, errPage)
	})
}

func Test_readPage(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"JSON でなければ誤り":         `<html>`,
		"paging が無ければ誤り":       `{"issues":[]}`,
		"pageIndex が無ければ誤り":    `{"paging":{"pageSize":500,"total":0},"issues":[]}`,
		"pageSize が無ければ誤り":     `{"paging":{"pageIndex":1,"total":0},"issues":[]}`,
		"total が無ければ誤り":        `{"paging":{"pageIndex":1,"pageSize":500},"issues":[]}`,
		"issues が無ければ誤り":       `{"paging":{"pageIndex":1,"pageSize":500,"total":0}}`,
		"issues が null でも誤り":   `{"paging":{"pageIndex":1,"pageSize":500,"total":0},"issues":null}`,
		"API の誤りの応答を所見なしと読まない": `{"errors":[{"msg":"Unknown pull request"}]}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writeRaw(t, dir, "page-1.json", body)
			_, err := readPage(filepath.Join(dir, "page-1.json"))
			require.ErrorIs(t, err, errPage)
		})
	}

	t.Run("ファイルが無ければ誤り", func(t *testing.T) {
		t.Parallel()
		_, err := readPage(filepath.Join(t.TempDir(), "page-1.json"))
		require.ErrorIs(t, err, errPage)
	})

	t.Run("揃った頁を読む", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writePage(t, dir, "page-1.json", 1, 500, 1, rawIssue("a", "MAJOR", "HIGH"))
		got, err := readPage(filepath.Join(dir, "page-1.json"))
		require.NoError(t, err)
		require.Len(t, *got.Issues, 1)
		assert.Equal(t, fmt.Sprint([]impact{{SoftwareQuality: "MAINTAINABILITY", Severity: "HIGH"}}), fmt.Sprint((*got.Issues)[0].Impacts))
		assert.Equal(t, 10, (*got.Issues)[0].Line)
	})
}

func Test_pageNames(t *testing.T) {
	t.Parallel()

	t.Run("頁の番号の順に並べ、10 を 2 より後に置く", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		for i := 1; i <= 10; i++ {
			writeRaw(t, dir, fmt.Sprintf("page-%d.json", i), "{}")
		}
		got, err := pageNames(dir)
		require.NoError(t, err)
		require.Len(t, got, 10)
		assert.Equal(t, "page-2.json", got[1])
		assert.Equal(t, "page-10.json", got[9])
	})

	t.Run("頁が無ければ誤り", func(t *testing.T) {
		t.Parallel()
		_, err := pageNames(t.TempDir())
		require.ErrorIs(t, err, errNoPages)
	})

	t.Run("1 から連続しなければ誤り", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeRaw(t, dir, "page-2.json", "{}")
		_, err := pageNames(dir)
		require.ErrorIs(t, err, errPageGap)
	})

	t.Run("頁の外のファイルは誤り", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeRaw(t, dir, "README.md", "")
		_, err := pageNames(dir)
		require.ErrorIs(t, err, errPageName)
	})
}

func Test_paging_check(t *testing.T) {
	t.Parallel()

	mk := func(index, size, total, n int) page {
		issues := make([]issue, n)
		var p page
		p.Paging = &struct {
			PageIndex *int `json:"pageIndex"`
			PageSize  *int `json:"pageSize"`
			Total     *int `json:"total"`
		}{&index, &size, &total}
		p.Issues = &issues

		return p
	}

	t.Run("1番目の頁で size と total を決め、続く頁を照らす", func(t *testing.T) {
		t.Parallel()
		var g paging
		require.NoError(t, g.check("page-1.json", 1, 2, mk(1, 2, 3, 2)))
		assert.Equal(t, paging{size: 2, total: 3}, g)
		require.NoError(t, g.check("page-2.json", 2, 2, mk(2, 2, 3, 1)))
	})

	for name, c := range map[string]struct {
		first, p page
		index    int
	}{
		"pageIndex が番号と違えば誤り": {mk(1, 2, 6, 2), mk(3, 2, 6, 2), 2},
		"total が1番目と違えば誤り":    {mk(1, 2, 6, 2), mk(2, 2, 7, 2), 2},
		"pageSize が1番目と違えば誤り": {mk(1, 2, 6, 2), mk(2, 3, 6, 3), 2},
		"最後でない頁が満杯でなければ誤り":    {mk(1, 2, 5, 2), mk(2, 2, 5, 1), 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var g paging
			require.NoError(t, g.check("page-1.json", 1, 3, c.first))
			require.ErrorIs(t, g.check("page-x.json", c.index, 3, c.p), errPaging)
		})
	}

	t.Run("pageSize が0なら誤り", func(t *testing.T) {
		t.Parallel()
		var g paging
		require.ErrorIs(t, g.check("page-1.json", 1, 1, mk(1, 0, 0, 0)), errPaging)
	})
}
