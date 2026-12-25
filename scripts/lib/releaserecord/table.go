package releaserecord

import (
	"fmt"
	"strings"
)

// Table は、記録から Release の本文に載せる Markdown の達否の表を作る。usecase と検査ごとに1行で、満たした単位の
// 数を載せる。未達の行の理由は、表の後に単位ごとに並べる。全文は asset の JSON が持つ。
func (r Record) Table() string {
	var b strings.Builder

	verdict := "達成"
	if !r.Met {
		verdict = "未達"
	}

	fmt.Fprintf(&b, "## Release の記録（%s）\n\n", verdict)
	fmt.Fprintf(&b, "- 固定した commit: `%s`（木 `%s`）\n", r.SHA, r.Tree)
	fmt.Fprintf(&b, "- 検査の run: %s の run %d・attempt %d（%s・%s）\n", r.Verify.Workflow, r.Verify.ID, r.Verify.Attempt, r.Verify.Event, r.Verify.Branch)
	fmt.Fprintf(&b, "- plan の run: %s の run %d・attempt %d（%s・%s）\n", r.Drift.Workflow, r.Drift.ID, r.Drift.Attempt, r.Drift.Event, r.Drift.Branch)
	b.WriteString("- drift の行は、plan の時点で差が無いことだけを示す。drift の plan は Policy を掛けないので、Policy は tf-policy の行（mock の plan）による。\n\n")

	b.WriteString("| usecase | 検査 | 満たした単位 | 結果 |\n| --- | --- | --- | --- |\n")

	var reasons []string
	for _, u := range r.Usecases {
		for _, g := range groups(u.Rows) {
			line, unmet := groupResult(u.Name, g)
			b.WriteString(line)
			reasons = append(reasons, unmet...)
		}
	}

	if len(r.Problems) > 0 || len(reasons) > 0 {
		b.WriteString("\n### 未達の理由\n\n")
		for _, p := range r.Problems {
			fmt.Fprintf(&b, "- %s\n", p)
		}
		for _, line := range reasons {
			b.WriteString(line + "\n")
		}
	}

	return b.String()
}

// groupResult は、usecase（name）の検査1つの行（g）から、表の1行と、未達の単位ごとの理由の行を返す。
func groupResult(name string, g group) (string, []string) {
	var reasons []string
	met := 0
	for _, row := range g.rows {
		if row.Status == Met {
			met++
		} else {
			reasons = append(reasons, fmt.Sprintf("- %s・%s・%s: %s", name, row.Check, row.Unit, row.Reason))
		}
	}
	result := "達成"
	if met != len(g.rows) {
		result = "未達"
	}

	return fmt.Sprintf("| %s | %s | %d/%d | %s |\n", name, g.check, met, len(g.rows), result), reasons
}

type group struct {
	check string
	rows  []Row
}

// groups は、行を検査の名前ごとに、最初に現れた順にまとめる。
func groups(rows []Row) []group {
	var out []group
	index := map[string]int{}
	for _, row := range rows {
		i, ok := index[row.Check]
		if !ok {
			i = len(out)
			index[row.Check] = i
			out = append(out, group{check: row.Check})
		}
		out[i].rows = append(out[i].rows, row)
	}

	return out
}
