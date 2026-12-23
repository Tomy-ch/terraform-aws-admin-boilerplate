package main

import (
	"fmt"
	"path"
	"strings"
	"unicode"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

var (
	errIssue     = xerrors.New("所見に key・rule・message のどれかがありません")
	errSeverity  = xerrors.New("所見の重大度を読めません")
	errComponent = xerrors.New("所見の component がリポジトリの中の相対パスではありません")
)

// 影響の重大度。数の大きい方が重い。
const (
	sevInfo = iota + 1
	sevLow
	sevMedium
	sevHigh
	sevBlocker
)

var impactSeverity = map[string]int{
	"INFO":    sevInfo,
	"LOW":     sevLow,
	"MEDIUM":  sevMedium,
	"HIGH":    sevHigh,
	"BLOCKER": sevBlocker,
}

// legacySeverity は impacts を持たない所見の古い表記を、影響の重大度へ写します。
var legacySeverity = map[string]int{
	"INFO":     sevInfo,
	"MINOR":    sevLow,
	"MAJOR":    sevMedium,
	"CRITICAL": sevHigh,
	"BLOCKER":  sevBlocker,
}

var severityName = map[int]string{
	sevInfo:    "INFO",
	sevLow:     "LOW",
	sevMedium:  "MEDIUM",
	sevHigh:    "HIGH",
	sevBlocker: "BLOCKER",
}

type finding struct {
	key      string
	rule     string
	message  string
	severity int
	// file はリポジトリの root からの相対パス。プロジェクトそのものに付いた所見では空。
	file string
	// line は 1 始まり。行を持たない所見では 0。
	line int
}

// fixedStatus は、コードの直しで解決した所見の issueStatus です。数えないのはこれだけで、
// 画面で Accept・False positive にした所見も、知らないステータスの所見も数えます —— 抑止は
// sonar-project.properties（理由つき）だけが持ちます。
const fixedStatus = "FIXED"

func classify(issues []issue) ([]finding, error) {
	out := make([]finding, 0, len(issues))
	for _, is := range issues {
		if is.IssueStatus == fixedStatus {
			continue
		}
		if is.Key == "" || is.Rule == "" || is.Message == "" {
			return nil, xerrors.Wrapf(errIssue, "key %q・rule %q", is.Key, is.Rule)
		}
		sev, err := severityOf(is)
		if err != nil {
			return nil, xerrors.Wrapf(err, "%s", is.Key)
		}
		file, err := relPath(is.Component)
		if err != nil {
			return nil, xerrors.Wrapf(err, "%s", is.Key)
		}
		line := is.Line
		if line == 0 && is.TextRange != nil {
			line = is.TextRange.StartLine
		}
		if line < 0 {
			return nil, xerrors.Wrapf(errIssue, "%s の行 %d", is.Key, line)
		}
		out = append(out, finding{key: is.Key, rule: is.Rule, message: is.Message, severity: sev, file: file, line: line})
	}

	return out, nil
}

// severityOf は impacts のうち最も重いものを返します。impacts が無ければ古い表記の severity を写します。
// 知らない値は、軽く読まずに誤りにします。
func severityOf(is issue) (int, error) {
	if len(is.Impacts) == 0 {
		sev, ok := legacySeverity[is.Severity]
		if !ok {
			return 0, xerrors.Wrapf(errSeverity, "impacts が無く、severity が %q", is.Severity)
		}

		return sev, nil
	}
	worst := 0
	for _, im := range is.Impacts {
		sev, ok := impactSeverity[im.Severity]
		if !ok {
			return 0, xerrors.Wrapf(errSeverity, "impacts の severity が %q", im.Severity)
		}
		worst = max(worst, sev)
	}

	return worst, nil
}

// relPath は "<projectKey>:<path>" の path を返します。":" を持たない component は
// プロジェクトそのものに付いた所見なので空を返します。
func relPath(component string) (string, error) {
	_, p, ok := strings.Cut(component, ":")
	if !ok {
		if component == "" {
			return "", xerrors.Wrapf(errComponent, "component が空")
		}

		return "", nil
	}
	if strings.HasPrefix(p, "/") || strings.Contains(p, `\`) || strings.ContainsFunc(p, unicode.IsControl) || path.Clean(p) != p || p == ".." || strings.HasPrefix(p, "../") {
		return "", xerrors.Wrapf(errComponent, "%q", p)
	}

	return p, nil
}

func countHigh(findings []finding) int {
	n := 0
	for _, f := range findings {
		if f.severity >= sevHigh {
			n++
		}
	}

	return n
}

// summary は重大度ごとの件数と、BLOCKER・HIGH の所見の一覧を Markdown で返します。
func summary(findings []finding) string {
	var b strings.Builder
	counts := map[int]int{}
	for _, f := range findings {
		counts[f.severity]++
	}
	fmt.Fprintf(&b, "所見 %d 件（BLOCKER %d・HIGH %d・MEDIUM %d・LOW %d・INFO %d）\n",
		len(findings), counts[sevBlocker], counts[sevHigh], counts[sevMedium], counts[sevLow], counts[sevInfo])
	for _, f := range findings {
		if f.severity < sevHigh {
			continue
		}
		fmt.Fprintf(&b, "- [%s] %s %s — %s\n", severityName[f.severity], code(location(f)), f.rule, oneLine(f.message))
	}

	return b.String()
}

// code は文字列を Markdown のコードの区間に入れます。中のバッククォートより長い囲みを使います。
func code(s string) string {
	fence := "`"
	for strings.Contains(s, fence) {
		fence += "`"
	}
	if strings.HasPrefix(s, "`") || strings.HasSuffix(s, "`") {
		return fence + " " + s + " " + fence
	}

	return fence + s + fence
}

// oneLine は改行を空白に変え、1件の所見を一覧の1項目に収めます。
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func location(f finding) string {
	switch {
	case f.file == "":
		return "(project)"
	case f.line == 0:
		return f.file
	default:
		return fmt.Sprintf("%s:%d", f.file, f.line)
	}
}
