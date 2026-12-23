package main

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	"terraform-aws-boilerplate/scripts/lib/closedloop"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const (
	// remeasureAfter は、分類の最後の Issue を閉じてから、同じ分類の再発を測るまでの間（決定1）。
	remeasureAfter = 14 * 24 * time.Hour
	// issueLimit は、1回に読む Issue の上限。上限まで返ったら、読み切れていないものとして誤りにする。
	issueLimit = 1000
	// uncategorized は、分類の label を持たない Issue の行の名前。
	uncategorized = "（分類なし）"
)

// errWeekly は、feedback の Issue を読み切れないことを表します。
var errWeekly = xerrors.New("feedback の Issue を読み切れません")

type feedbackIssue struct {
	Number    int        `json:"number"`
	State     string     `json:"state"`
	CreatedAt time.Time  `json:"createdAt"`
	ClosedAt  *time.Time `json:"closedAt"`
	Labels    []struct {
		Name string `json:"name"`
	} `json:"labels"`
}

// categoryRow は、1つの分類の集計です。
type categoryRow struct {
	name       string
	open       int
	total      int
	lastClosed time.Time
	recurred   int
}

// weekly は、origin の feedback の Issue を分類ごとに集計し、Markdown の表を out へ出します。Issue を読むだけで、
// 書き換える呼び出しを組まない（決定22）。
func weekly(run runFunc, now time.Time, out io.Writer) error {
	repo, err := originRepo(run)
	if err != nil {
		return err
	}
	data, err := run("gh", "issue", "list", "--repo", repo, "--label", closedloop.BaseLabel, "--state", "all",
		"--limit", strconv.Itoa(issueLimit), "--json", "number,state,createdAt,closedAt,labels")
	if err != nil {
		return xerrors.Wrap(errWeekly, "gh issue list が失敗しました")
	}
	var issues []feedbackIssue
	if err := json.Unmarshal(data, &issues); err != nil {
		return xerrors.Wrap(errWeekly, "一覧を解釈できません")
	}
	if len(issues) >= issueLimit {
		return xerrors.Wrapf(errWeekly, "上限の %d 件に達しました", issueLimit)
	}
	fmt.Fprint(out, renderWeekly(aggregate(issues), now))
	return nil
}

// aggregate は、Issue を分類ごとに数え、最後に閉じた時刻より後に作られた同じ分類の Issue を再発として数えます。
func aggregate(issues []feedbackIssue) []categoryRow {
	rows := map[string]*categoryRow{}
	byCategory := map[string][]feedbackIssue{}
	for _, is := range issues {
		for _, c := range categories(is) {
			r := rows[c]
			if r == nil {
				r = &categoryRow{name: c}
				rows[c] = r
			}
			r.total++
			if is.State == "OPEN" {
				r.open++
			}
			if is.ClosedAt != nil && is.ClosedAt.After(r.lastClosed) {
				r.lastClosed = *is.ClosedAt
			}
			byCategory[c] = append(byCategory[c], is)
		}
	}
	out := make([]categoryRow, 0, len(rows))
	for c, r := range rows {
		if !r.lastClosed.IsZero() {
			for _, is := range byCategory[c] {
				if is.CreatedAt.After(r.lastClosed) {
					r.recurred++
				}
			}
		}
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].open != out[j].open {
			return out[i].open > out[j].open
		}
		if out[i].total != out[j].total {
			return out[i].total > out[j].total
		}
		return out[i].name < out[j].name
	})
	return out
}

// categories は、Issue の分類の label（feedback/ で始まるもの）を返します。無ければ uncategorized の1つです。
func categories(is feedbackIssue) []string {
	var cs []string
	for _, l := range is.Labels {
		if strings.HasPrefix(l.Name, closedloop.BaseLabel+"/") {
			cs = append(cs, l.Name)
		}
	}
	if len(cs) == 0 {
		return []string{uncategorized}
	}
	return cs
}

// renderWeekly は、集計を Markdown にします。最後に閉じてから remeasureAfter が経つまでは、再発を「測り直し待ち」と書く。
func renderWeekly(rows []categoryRow, now time.Time) string {
	var b strings.Builder
	b.WriteString("## closed-loop の週次の集計\n\n")
	if len(rows) == 0 {
		b.WriteString("feedback の Issue は0件です。\n")
		return b.String()
	}
	b.WriteString("| 分類 | 未解決 | 合計 | 最後に閉じた日 | 再発 |\n| --- | --- | --- | --- | --- |\n")
	for _, r := range rows {
		closed, recur := "-", "-"
		if !r.lastClosed.IsZero() {
			closed = r.lastClosed.UTC().Format(time.DateOnly)
			if due := r.lastClosed.Add(remeasureAfter); now.Before(due) {
				recur = "測り直し待ち（" + due.UTC().Format(time.DateOnly) + " から）"
			} else {
				recur = strconv.Itoa(r.recurred) + " 件"
			}
		}
		fmt.Fprintf(&b, "| %s | %d | %d | %s | %s |\n", r.name, r.open, r.total, closed, recur)
	}
	return b.String()
}
