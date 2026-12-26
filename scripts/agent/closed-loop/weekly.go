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
	// issueLimit に達した一覧は、読み切れていないものとして誤りにする。
	issueLimit = 1000
	// uncategorized は分類の label を持たない Issue の行、unknownCategory は設定の規則に無い feedback/ の label を持つ
	// Issue を fold がまとめた行。
	uncategorized   = "（分類なし）"
	unknownCategory = "（設定に無い分類）"
)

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

// gh の stateReason のうち、集計が知っている閉じた理由。
const (
	reasonCompleted  = "COMPLETED"
	reasonNotPlanned = "NOT_PLANNED"
	reasonDuplicate  = "DUPLICATE"
)

// categoryRow は、1つの分類の、期間の終わりの時点の集計です。created は期間に作られた Issue の数、measured は完了で
// 閉じてから remeasureAfter が経った close の数、recurred と later はそのうち同じ分類の Issue が remeasureAfter の間に
// 作られた close と、その後に作られた close の数（両方に入りうる）、waiting は完了で閉じてまだ remeasureAfter が
// 経たない close の数、dropped は完了のほかの理由で閉じた Issue の数。
type categoryRow struct {
	name     string
	created  int
	open     int
	total    int
	measured int
	recurred int
	later    int
	waiting  int
	dropped  int
}

// weekly は、origin の feedback の Issue を期間 p の終わりの時点で分類ごとに集計し、Markdown の表を out へ出します。Issue を読むだけで、
// 書き換える呼び出しを組まない（決定22）。
func weekly(run runFunc, cfg closedloop.Config, p period, out io.Writer) error {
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
	issues = asOf(issues, p.to)
	if err := checkReasons(issues); err != nil {
		return err
	}
	fmt.Fprint(out, renderWeekly(p, fold(aggregate(issues, p), cfg)))
	return nil
}

// checkReasons は、閉じた Issue の理由を知らないか、閉じた時刻が無ければ誤りを返します。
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

// asOf は、issues を時刻 at の時点の姿にします。at より後に作られた Issue を外し、at より後に閉じた Issue は開いている
// ものとします。label と、開き直される前の close は、一覧からは分からないので、集計したときの姿のままです。
func asOf(issues []feedbackIssue, at time.Time) []feedbackIssue {
	var out []feedbackIssue
	for _, is := range issues {
		if is.CreatedAt.After(at) {
			continue
		}
		if is.State != "OPEN" && is.ClosedAt != nil && is.ClosedAt.After(at) {
			is.State, is.StateReason, is.ClosedAt = "OPEN", "", nil
		}
		out = append(out, is)
	}
	return out
}

// aggregate は、Issue を元の分類の label ごとに数えます。close は Issue ごとの最後の close だけを見る（開き直して閉じた前の
// close は数えない）。
func aggregate(issues []feedbackIssue, p period) []categoryRow {
	byCategory := map[string][]feedbackIssue{}
	for _, is := range issues {
		for _, c := range categories(is) {
			byCategory[c] = append(byCategory[c], is)
		}
	}
	rows := make([]categoryRow, 0, len(byCategory))
	for c, list := range byCategory {
		rows = append(rows, categoryRowFor(c, list, p))
	}
	sortRows(rows)
	return rows
}

// categoryRowFor が測るのは、完了で閉じた close だけ。再発の側は、作られた時刻だけで決め、閉じた理由で絞らない。
func categoryRowFor(name string, list []feedbackIssue, p period) categoryRow {
	r := categoryRow{name: name, total: len(list)}
	for _, is := range list {
		if p.contains(is.CreatedAt) {
			r.created++
		}
		if is.State == "OPEN" {
			r.open++
			continue
		}
		if is.StateReason != reasonCompleted {
			r.dropped++
			continue
		}
		end := is.ClosedAt.Add(remeasureAfter)
		if p.to.Before(end) {
			r.waiting++
			continue
		}
		r.measured++
		if slices.ContainsFunc(list, func(o feedbackIssue) bool {
			return o.CreatedAt.After(*is.ClosedAt) && !o.CreatedAt.After(end)
		}) {
			r.recurred++
		}
		if slices.ContainsFunc(list, func(o feedbackIssue) bool { return o.CreatedAt.After(end) }) {
			r.later++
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
		unknown.created += r.created
		unknown.open += r.open
		unknown.total += r.total
		unknown.measured += r.measured
		unknown.recurred += r.recurred
		unknown.later += r.later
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

func renderWeekly(p period, rows []categoryRow) string {
	var b strings.Builder
	b.WriteString("## closed-loop の週次の集計\n\n")
	b.WriteString("期間: " + p.String() + "。どの数も、期間の終わりの時点で数えます。\n\n")
	if len(rows) == 0 {
		b.WriteString("feedback の Issue は0件です。\n")
		return b.String()
	}
	b.WriteString("完了で閉じてから14日が経った close について、同じ分類の Issue がその14日の間に作られたかと、その後に作られたかを数えます。14日が経つまでは判定できません。\n\n")
	b.WriteString("| 分類 | 期間に作成 | 未解決 | 合計 | 測った close | 14日以内に再発 | 14日より後に再発 | 判定できない | 対応せずに閉じた |\n| --- | --- | --- | --- | --- | --- | --- | --- | --- |\n")
	for _, r := range rows {
		fmt.Fprintf(&b, "| %s | %d | %d | %d | %d | %d | %d | %d | %d |\n", r.name, r.created, r.open, r.total, r.measured, r.recurred, r.later, r.waiting, r.dropped)
	}
	return b.String()
}
