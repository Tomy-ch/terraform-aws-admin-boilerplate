package main

import (
	"regexp"
	"strconv"
	"strings"

	"scripts/lib/xerrors"
)

// errBody は、本文か題が決まった形に当たらないことを表します。その窓は送りません（決定20）。
var errBody = xerrors.New("本文が決まった形に当たりません")

const (
	idPattern    = `w[0-9]{8}T[0-9]{6}Z-[0-9a-f]{8}`
	stagePattern = `[a-z][A-Za-z]{0,62}At`
	fence        = "```"
	blockStart   = fence + "yaml closed-loop"
)

var (
	// titleForm と bodyForm は、送ってよい題と本文の全体の形（決定18-20）。禁じたものを探すのではなく、許す形だけを通す。
	// 行ごとに照らさないのは、許した行を重ねて囲みや識別行を増やした本文を通さないため。
	titleForm = regexp.MustCompile(`^\[feedback\] (` + idPattern + `)$`)
	bodyForm  = regexp.MustCompile(`^<!-- closed-loop window=(` + idPattern + `) -->\n` +
		blockStart + `\n` +
		`window_id: (` + idPattern + `)\n` +
		`client: (?:claude|codex)\n` +
		`opened_at: [0-9]{1,10}\n` +
		`closed_at: [0-9]{1,10}\n` +
		`(?:prompts: [0-9]{1,6}\ntool_calls: [0-9]{1,6}\ntool_failures: [0-9]{1,6}\ninterrupts: [0-9]{1,6}\n)?` +
		`phases:\n` +
		`(?:  - \{from: ` + stagePattern + `, to: ` + stagePattern + `, sec: -?[0-9]{1,9}\}\n)+` +
		fence + `\n$`)
	// longDigits は、12桁以上の数字の連なり（決定19）。行の形が数字を10桁までに絞っているが、形を広げたときの歯止めに残す。
	longDigits = regexp.MustCompile(`[0-9]{12,}`)
)

// render は、summary から題と本文を組みます。件数が欠測なら、件数の行を省きます。
func render(s summary) (string, string) {
	var b strings.Builder
	line := func(v string) { b.WriteString(v + "\n") }
	num := func(key string, v int64) { line(key + ": " + strconv.FormatInt(v, 10)) }
	line(marker(s.id))
	line(blockStart)
	line("window_id: " + s.id)
	line("client: " + s.agent)
	num("opened_at", s.opened)
	num("closed_at", s.closed)
	if s.counts.known {
		num("prompts", int64(s.counts.prompts))
		num("tool_calls", int64(s.counts.toolCalls))
		num("tool_failures", int64(s.counts.toolFailures))
		num("interrupts", int64(s.counts.interrupts))
	}
	line("phases:")
	for _, p := range s.phases {
		line("  - {from: " + p.from + ", to: " + p.to + ", sec: " + strconv.FormatInt(p.sec, 10) + "}")
	}
	line(fence)
	return "[feedback] " + s.id, b.String()
}

// validate は、題と本文の全体が決まった形に当たり、どちらも同じ窓を指し、12桁以上の数字を含まないことを確かめます。
func validate(title, body string) error {
	t := titleForm.FindStringSubmatch(title)
	if t == nil || longDigits.MatchString(title) {
		return xerrors.Wrap(errBody, "題")
	}
	b := bodyForm.FindStringSubmatch(body)
	if b == nil || longDigits.MatchString(body) {
		return xerrors.Wrap(errBody, "本文")
	}
	if b[1] != t[1] || b[2] != t[1] {
		return xerrors.Wrap(errBody, "題と本文の窓が違います")
	}
	return nil
}
