package main

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"scripts/lib/closedloop"
	"scripts/lib/xerrors"
)

const (
	// remeasureAfter は、Issue を閉じてから同じ分類の再発を測る間（決定1）。
	remeasureAfter = 14 * 24 * time.Hour
	// issueLimit は、1回に読む Issue の上限。上限まで返ったら、読み切れていないものとして誤りにする。
	issueLimit = 1000
	// uncategorized は分類の label を持たない Issue の行、unknownCategory は設定の規則に無い feedback/ の label を持つ
	// Issue の行。設定に無い label の名前は人が付けたもので形が決まらないので、表に出さない。
	uncategorized   = "（分類なし）"
	unknownCategory = "（設定に無い分類）"
)

// errWeekly は、feedback の Issue を読み切れないことを表します。
var errWeekly = xerrors.New("feedback の Issue を読み切れません")

type feedbackIssue struct {
	Number      int        `json:"number"`
	State       string     `json:"state"`
	StateReason string     `json:"stateReason"`
	CreatedAt   time.Time  `json:"createdAt"`
	ClosedAt    *time.Time `json:"closedAt"`
	Labels      []struct {
		Name string `json:"name"`
	} `json:"labels"`
}

// Issue を閉じた理由（gh の stateReason）。直して閉じたのは reasonCompleted だけです。
const (
	reasonCompleted  = "COMPLETED"
	reasonNotPlanned = "NOT_PLANNED"
	reasonDuplicate  = "DUPLICATE"
)

// categoryRow は、1つの分類の集計です。measured は完了で閉じてから remeasureAfter が経った close の数、recurred はそのうち
// remeasureAfter の間に同じ分類の Issue が新しく作られた close の数、waiting は完了で閉じてまだ remeasureAfter が経たない
// close の数、dropped は完了のほかの理由で閉じた Issue の数。
type categoryRow struct {
	name     string
	open     int
	total    int
	measured int
	recurred int
	waiting  int
	dropped  int
}

// weekly は、origin の feedback の Issue を分類ごとに集計し、Markdown の表を out へ出します。Issue を読むだけで、
// 書き換える呼び出しを組まない（決定22）。
func weekly(run runFunc, cfg closedloop.Config, now time.Time, out io.Writer) error {
	repo, err := originRepo(run)
	if err != nil {
		return err
	}
	data, err := run(nil, "gh", "issue", "list", "--repo", ghRepo(repo), "--label", closedloop.BaseLabel, "--state", "all",
		"--limit", strconv.Itoa(issueLimit), "--json", "number,state,stateReason,createdAt,closedAt,labels")
	if err != nil {
		return xerrors.Wrap(errWeekly, "gh issue list が失敗しました")
	}
	var issues []feedbackIssue
	if err := json.Unmarshal(data, &issues); err != nil || issues == nil {
		return xerrors.Wrap(errWeekly, "一覧を配列として解釈できません")
	}
	if len(issues) >= issueLimit {
		return xerrors.Wrapf(errWeekly, "上限の %d 件に達しました", issueLimit)
	}
	if err := checkReasons(issues); err != nil {
		return err
	}
	fmt.Fprint(out, renderWeekly(fold(aggregate(issues, now), cfg)))
	return nil
}

// checkReasons は、閉じた Issue がどれも、知っている理由と閉じた時刻を持つことを確かめます。知らない理由を黙ってどちらかの列に
// 数えない。
func checkReasons(issues []feedbackIssue) error {
	for _, is := range issues {
		if is.State == "OPEN" {
			continue
		}
		if is.ClosedAt == nil || !slices.Contains([]string{reasonCompleted, reasonNotPlanned, reasonDuplicate}, is.StateReason) {
			return xerrors.Wrapf(errWeekly, "#%d の閉じた理由か時刻が分かりません", is.Number)
		}
	}
	return nil
}

// aggregate は、Issue を元の分類の label ごとに数えます。再発は close ごとに測り、閉じてから remeasureAfter の間に同じ
// 分類の Issue が作られた close を再発とします。close は Issue ごとの最後の close だけを見る（開き直して閉じた前の close
// は数えない）。
func aggregate(issues []feedbackIssue, now time.Time) []categoryRow {
	byCategory := map[string][]feedbackIssue{}
	for _, is := range issues {
		for _, c := range categories(is) {
			byCategory[c] = append(byCategory[c], is)
		}
	}
	rows := make([]categoryRow, 0, len(byCategory))
	for c, list := range byCategory {
		rows = append(rows, categoryRowFor(c, list, now))
	}
	sortRows(rows)
	return rows
}

// categoryRowFor は、分類 name の Issue の list を1行に数えます。測るのは完了で閉じた close だけ。再発の側は、閉じた理由に
// よらず、作られた Issue をすべて見る。
func categoryRowFor(name string, list []feedbackIssue, now time.Time) categoryRow {
	r := categoryRow{name: name, total: len(list)}
	for _, is := range list {
		if is.State == "OPEN" {
			r.open++
			continue
		}
		if is.StateReason != reasonCompleted {
			r.dropped++
			continue
		}
		end := is.ClosedAt.Add(remeasureAfter)
		if now.Before(end) {
			r.waiting++
			continue
		}
		r.measured++
		if slices.ContainsFunc(list, func(o feedbackIssue) bool {
			return o.CreatedAt.After(*is.ClosedAt) && !o.CreatedAt.After(end)
		}) {
			r.recurred++
		}
	}
	return r
}

// fold は、設定の規則に無い分類の行を unknownCategory の1行へ足し合わせます。label の名前は人が付けたもので形が
// 決まらないので、表に出さない。再発は元の分類ごとに測った後に足すので、別の未知の分類どうしを再発と数えない。
func fold(rows []categoryRow, cfg closedloop.Config) []categoryRow {
	var out []categoryRow
	unknown := categoryRow{name: unknownCategory}
	for _, r := range rows {
		known := r.name == uncategorized || slices.ContainsFunc(cfg.Rules, func(rl closedloop.Rule) bool { return rl.Label == r.name })
		if known {
			out = append(out, r)
			continue
		}
		unknown.open += r.open
		unknown.total += r.total
		unknown.measured += r.measured
		unknown.recurred += r.recurred
		unknown.waiting += r.waiting
		unknown.dropped += r.dropped
	}
	if unknown.total > 0 {
		out = append(out, unknown)
	}
	sortRows(out)
	return out
}

func sortRows(rows []categoryRow) {
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].open != rows[j].open {
			return rows[i].open > rows[j].open
		}
		if rows[i].total != rows[j].total {
			return rows[i].total > rows[j].total
		}
		return rows[i].name < rows[j].name
	})
}

// categories は、Issue の分類の label（feedback/ で始まるもの）を返します。無ければ uncategorized の1つです。
func categories(is feedbackIssue) []string {
	var cs []string
	for _, l := range is.Labels {
		if strings.HasPrefix(l.Name, closedloop.BaseLabel+"/") && !slices.Contains(cs, l.Name) {
			cs = append(cs, l.Name)
		}
	}
	if len(cs) == 0 {
		return []string{uncategorized}
	}
	return cs
}

// renderWeekly は、集計を Markdown にします。
func renderWeekly(rows []categoryRow) string {
	var b strings.Builder
	b.WriteString("## closed-loop の週次の集計\n\n")
	if len(rows) == 0 {
		b.WriteString("feedback の Issue は0件です。\n")
		return b.String()
	}
	b.WriteString("完了で閉じてから14日が経った close について、その14日の間に同じ分類の Issue が作られたかを数えます。\n\n")
	b.WriteString("| 分類 | 未解決 | 合計 | 測った close | 14日以内に再発 | 測り直し待ち | 対応せずに閉じた |\n| --- | --- | --- | --- | --- | --- | --- |\n")
	for _, r := range rows {
		fmt.Fprintf(&b, "| %s | %d | %d | %d | %d | %d | %d |\n", r.name, r.open, r.total, r.measured, r.recurred, r.waiting, r.dropped)
	}
	return b.String()
}
