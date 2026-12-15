package main

import (
	"fmt"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/publicdiag"
)

// 公開の出力（job の要約、Pull Request）に出すのは、各行の公開してよい要約と、照合の状態の数だけである（ADR-0606
// 決定18）。argv の全体・AWS のエラーの文・応答は出さない。

// lineSummary は、型付きの操作から、公開してよい要約（publicdiag の文法の1行）を作ります。操作の名前は API の名前の
// 形（schedule-key-deletion なら ScheduleKeyDeletion）にする。文法に当たらなければ空です。
func lineSummary(op operation) string {
	var name strings.Builder
	for word := range strings.SplitSeq(op.Operation, "-") {
		if word != "" {
			name.WriteString(strings.ToUpper(word[:1]) + word[1:])
		}
	}
	line, _ := publicdiag.Format(
		publicdiag.Field{Name: "service", Value: op.Service},
		publicdiag.Field{Name: "operation", Value: name.String()},
	)

	return line
}

// publicReport は、manifest の各行の公開してよい要約と、照合の状態の数の行を返します。要約が publicdiag の文法に
// 当たらない行は出さず、その数を masked に返す。
func publicReport(m manifest, r verifyResult) (lines []string, masked int) {
	for _, l := range m.Lines {
		if !publicdiag.Valid(l.PublicSummary) {
			masked++

			continue
		}
		lines = append(lines, l.PublicSummary)
	}

	counts := make([]string, 0, len(verifyStates))
	for _, s := range verifyStates {
		counts = append(counts, fmt.Sprintf("%s=%d", s, r.Counts[s]))
	}
	lines = append(lines, "照合: "+strings.Join(counts, "; "))
	if masked > 0 {
		lines = append(lines, fmt.Sprintf("伏せた要約: %d", masked))
	}

	return lines, masked
}
