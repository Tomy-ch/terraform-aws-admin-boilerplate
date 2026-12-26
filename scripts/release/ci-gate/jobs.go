package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"scripts/lib/xerrors"
)

// runJob は、run の job 1つのうち、要約に出す値。
type runJob struct {
	Name       string    `json:"name"`
	Conclusion string    `json:"conclusion"`
	Steps      []jobStep `json:"steps"`
}

type jobStep struct {
	Name       string `json:"name"`
	Conclusion string `json:"conclusion"`
}

// jobsLister は、ID の run の試行 attempt の job の先頭の頁と、job の総数を返す。
type jobsLister func(ctx context.Context, id int64, attempt int) ([]runJob, int, error)

// ghJobs は、run の job の一覧の API の先頭の頁を読む。
func ghJobs(ctx context.Context, client *http.Client, root, token string, id int64, attempt int) ([]runJob, int, error) {
	body, _, err := ghGet(ctx, client, root+"/"+strconv.FormatInt(id, 10)+"/attempts/"+strconv.Itoa(attempt)+"/jobs?per_page="+strconv.Itoa(runsPerPage), token)
	if err != nil {
		return nil, 0, err
	}
	var parsed struct {
		TotalCount *int      `json:"total_count"`
		Jobs       *[]runJob `json:"jobs"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, 0, xerrors.Wrapf(errRunsAPI, "job の一覧: %v", err)
	}
	if parsed.TotalCount == nil || parsed.Jobs == nil || *parsed.TotalCount < len(*parsed.Jobs) {
		return nil, 0, xerrors.Wrap(errRunsAPI, "job の一覧に total_count か jobs が無いか、総数が件数より少ない")
	}
	return *parsed.Jobs, *parsed.TotalCount, nil
}

// addFailedJobs は、合否に数える検査のうち run が失敗したものの行へ、失敗した job と step の一覧を足す。要約のためだけの
// 読み取りなので、読めなくても判定を変えない。読めない間に job の時間を使い切らないよう、1度読めなければ残りを読まない。
func addFailedJobs(ctx context.Context, list jobsLister, rows []row, out io.Writer) {
	seen := map[int64][]string{}
	for i := range rows {
		r := &rows[i]
		if !r.Required || r.State != stateFailed || r.RunID == 0 {
			continue
		}
		lines, ok := seen[r.RunID]
		if !ok {
			jobs, total, err := list(ctx, r.RunID, r.Attempt)
			if err != nil {
				fmt.Fprintf(out, "⚠️ 失敗した job の一覧を読めませんでした: %v\n", err)
				r.Failed = []string{"失敗した job の一覧を読めませんでした。run を見てください"}
				return
			}
			lines = failedJobs(jobs, total)
			seen[r.RunID] = lines
		}
		r.Failed = lines
	}
}

// failedJobs は、jobs のうち失敗した job と、その中で失敗した step を1行ずつにする。total が jobs の数より多ければ、
// 読んでいない job が在ることを添える。
func failedJobs(jobs []runJob, total int) []string {
	var out []string
	for _, j := range jobs {
		if !unsuccessful(j.Conclusion) {
			continue
		}
		var steps []string
		for _, s := range j.Steps {
			if unsuccessful(s.Conclusion) {
				steps = append(steps, plainText(s.Name)+"（"+plainText(s.Conclusion)+"）")
			}
		}
		line := plainText(j.Name) + "（" + plainText(j.Conclusion) + "）"
		if len(steps) > 0 {
			line += ": " + strings.Join(steps, "、")
		}
		out = append(out, line)
	}
	if total > len(jobs) {
		out = append(out, fmt.Sprintf("ほかに、読んでいない job が %d 件あります。run を見てください", total-len(jobs)))
	}
	return out
}

// unsuccessful は、完了した job か step の結論が、成功とも飛ばしたとも言えないかを返す。空は完了していない。
func unsuccessful(conclusion string) bool {
	return !slices.Contains([]string{"", "success", "skipped", "neutral"}, conclusion)
}

// plainText は、Pull Request の側が決められる字面 s を、要約の Markdown の1行の中で、記法として働かない形にする。
func plainText(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.IsControl(r):
			b.WriteRune(' ')
		case r < unicode.MaxASCII && unicode.IsOneOf([]*unicode.RangeTable{unicode.Punct, unicode.Symbol}, r):
			b.WriteRune('\\')
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// writeFailedJobs は、行の持つ失敗した job と step の一覧を、検査ごとの項目として書く。同じ run の検査は1つにまとめる。
func writeFailedJobs(b *strings.Builder, rows []row) {
	names := map[int64][]string{}
	var order []row
	for _, r := range rows {
		if len(r.Failed) == 0 {
			continue
		}
		if names[r.RunID] == nil {
			order = append(order, r)
		}
		names[r.RunID] = append(names[r.RunID], r.Name)
	}
	for _, r := range order {
		fmt.Fprintf(b, "\n- %s\n", strings.Join(names[r.RunID], ", "))
		for _, line := range r.Failed {
			fmt.Fprintf(b, "  - %s\n", line)
		}
	}
}
