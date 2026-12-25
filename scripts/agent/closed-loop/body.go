package main

import (
	"regexp"
	"strconv"
	"strings"

	"scripts/lib/xerrors"
)

// errBody は、本文か題が決まった形の行に当たらないことを表します。その窓は送りません（決定20）。
var errBody = xerrors.New("本文が決まった形に当たりません")

const (
	idPattern    = `w[0-9]{8}T[0-9]{6}Z-[0-9a-f]{8}`
	stagePattern = `[a-z][A-Za-z]{0,62}At`
	fence        = "```"
	blockStart   = fence + "yaml closed-loop"
)

var (
	// titleLine と bodyLines は、送ってよい行の閉じた一覧（決定18-20）。禁じたものを探すのではなく、許す形だけを通す。
	titleLine = regexp.MustCompile(`^\[feedback\] ` + idPattern + `$`)
	bodyLines = []*regexp.Regexp{
		regexp.MustCompile(`^<!-- closed-loop window=` + idPattern + ` -->$`),
		regexp.MustCompile("^" + blockStart + "$"),
		regexp.MustCompile(`^window_id: ` + idPattern + `$`),
		regexp.MustCompile(`^client: (claude|codex)$`),
		regexp.MustCompile(`^(opened_at|closed_at): [0-9]{1,10}$`),
		regexp.MustCompile(`^(prompts|tool_calls|tool_failures|interrupts): [0-9]{1,6}$`),
		regexp.MustCompile(`^phases:$`),
		regexp.MustCompile(`^  - \{from: ` + stagePattern + `, to: ` + stagePattern + `, sec: -?[0-9]{1,9}\}$`),
		regexp.MustCompile("^" + fence + "$"),
	}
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

// validate は、題と本文のすべての行が決まった形に当たり、12桁以上の数字を含まないことを確かめます。
func validate(title, body string) error {
	if !titleLine.MatchString(title) || longDigits.MatchString(title) {
		return xerrors.Wrap(errBody, "題")
	}
	if !strings.HasSuffix(body, "\n") {
		return xerrors.Wrap(errBody, "本文が改行で終わりません")
	}
	for i, l := range strings.Split(strings.TrimSuffix(body, "\n"), "\n") {
		if longDigits.MatchString(l) || !matchesAny(l) {
			return xerrors.Wrapf(errBody, "%d 行目", i+1)
		}
	}
	return nil
}

func matchesAny(l string) bool {
	for _, re := range bodyLines {
		if re.MatchString(l) {
			return true
		}
	}
	return false
}
