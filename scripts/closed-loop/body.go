package main

import (
	"regexp"
	"strconv"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/closedloop"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// errBody は、本文か題が決まった形の行に当たらないことを表します。その窓は送りません（決定20）。
var errBody = xerrors.New("本文が決まった形に当たりません")

const missing = "欠測"

// marksPerLine は、段の1行に並べる時刻の数。超えた分は同じ段の名前の次の行に続ける。
const marksPerLine = 20

// countNames は、本文の件数の行の名前。並びが本文の並び。
var countNames = []string{"利用者の発話", "ツールの呼び出し", "ツールの失敗", "中断"}

const (
	idPattern  = `w[0-9]{8}T[0-9]{6}Z-[0-9a-f]{8}`
	numPattern = `[0-9]{1,6}`
)

var (
	// titleLine と bodyLines は、送ってよい行の閉じた一覧（決定18-20）。禁じたものを探すのではなく、許す形だけを通す。
	titleLine = regexp.MustCompile(`^closed-loop: 窓 ` + idPattern + `$`)
	bodyLines = []*regexp.Regexp{
		regexp.MustCompile(`^<!-- closed-loop window=` + idPattern + ` -->$`),
		regexp.MustCompile(`^## (窓|段（開始からの分）|件数|分類)$`),
		regexp.MustCompile(`^$`),
		regexp.MustCompile("^- 窓: `" + idPattern + "`$"),
		regexp.MustCompile(`^- エージェント: (claude|codex)$`),
		regexp.MustCompile(`^- 長さ（分）: ` + numPattern + `$`),
		regexp.MustCompile(`^- [a-z][A-Za-z]{0,62}At: (` + missing + `|` + numPattern + `( ` + numPattern + `){0,19})$`),
		regexp.MustCompile(`^- (` + strings.Join(countNames, "|") + `): (` + missing + `|` + numPattern + `)$`),
		regexp.MustCompile(`^- feedback(/[a-z][a-z-]{0,40})?$`),
	}
	// longDigits は、12桁以上の数字の連なり（決定19）。行の形が数字を6桁までに絞っているが、形を広げたときの歯止めに残す。
	longDigits = regexp.MustCompile(`[0-9]{12,}`)
)

// render は、summary から題と本文を組みます。段は cfg の並びで、打刻の無い段は欠測と書きます。
func render(s summary, cfg closedloop.Config) (string, string) {
	var b strings.Builder
	line := func(v string) { b.WriteString(v + "\n") }
	line(marker(s.id))
	line("## 窓")
	line("")
	line("- 窓: `" + s.id + "`")
	line("- エージェント: " + s.agent)
	line("- 長さ（分）: " + strconv.FormatInt(s.minutes, 10))
	line("")
	line("## 段（開始からの分）")
	line("")
	for _, name := range cfg.Marks {
		ms := s.marks[name]
		if len(ms) == 0 {
			line("- " + name + ": " + missing)
		}
		for start := 0; start < len(ms); start += marksPerLine {
			chunk := ms[start:min(start+marksPerLine, len(ms))]
			parts := make([]string, len(chunk))
			for i, m := range chunk {
				parts[i] = strconv.FormatInt(m, 10)
			}
			line("- " + name + ": " + strings.Join(parts, " "))
		}
	}
	line("")
	line("## 件数")
	line("")
	vals := []int{s.counts.prompts, s.counts.toolCalls, s.counts.toolFailures, s.counts.interrupts}
	for i, name := range countNames {
		v := missing
		if s.counts.known {
			v = strconv.Itoa(vals[i])
		}
		line("- " + name + ": " + v)
	}
	line("")
	line("## 分類")
	line("")
	for _, l := range s.labels {
		line("- " + l)
	}
	return "closed-loop: 窓 " + s.id, b.String()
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
