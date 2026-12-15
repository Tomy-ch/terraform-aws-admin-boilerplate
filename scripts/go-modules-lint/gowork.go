package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"terraform-aws-boilerplate/scripts/lib/lintreport"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const (
	defaultMakefile  = "Makefile"
	defaultMakeDir   = ".makefiles"
	defaultCompose   = "docker-compose.yaml"
	defaultActions   = ".github/actions"
	composeService   = "go_tool_runner"
	goworkOff        = "GOWORK=off"
	goworkComposeKey = "GOWORK"
)

var (
	// goCall は、shell のコマンドの位置で、module を解決する go のサブコマンドか golangci-lint を起動する所です。
	// 1つ目の群は、コマンドの直前の前置き（make の変数の展開、代入、env）。make の recipe の頭の @・-・+ も読み飛ばす。
	// 引用の中の語（echo の本文など）はコマンドの位置に無いので当たらない。
	goCall = regexp.MustCompile(`(?m)(?:^|[;&|(]|sh -c ')[ \t]*[@+-]*((?:\$\([^)]*\)[ \t]+|[A-Za-z_][A-Za-z0-9_]*=[^\s;&|]*[ \t]+|(?:env|if|elif|then|do|while|until|command|exec|time|!)[ \t]+)*)` +
		`(?:go[ \t]+(?:-C[ \t]+\S+[ \t]+)?(?:build|test|vet|run|mod|list|install|generate|tool|fmt|get|work)\b|golangci-lint[ \t]+run\b)`)
	// goworkExported は、export GOWORK=off の文です（GOWORK=offx などの別の値を除く）。
	goworkExported = regexp.MustCompile(`\bexport[ \t]+GOWORK=off(?:[\s;&|)]|$)`)
	// goworkReset は、export の後で GOWORK を外すか値を替える書き方です。
	goworkReset = regexp.MustCompile(`\bunset\b[^;&|\n]*\bGOWORK\b`)
	// statementSep は、shell の文の区切りです。
	statementSep = regexp.MustCompile(`[;&|()\n]`)
	// shellKeyword は、文の頭の制御の語です。
	shellKeyword = map[string]bool{"if": true, "elif": true, "then": true, "else": true, "do": true, "while": true, "until": true, "!": true, "export": true}
	// continuation は、make と shell の行の継続です。
	continuation = regexp.MustCompile(`\\\r?\n`)
)

// goworkText は、text の中の go の起動のそれぞれが GOWORK=off を持つかを確かめ、起動の数と違反を返します。
// 起動の直前の前置きに GOWORK=off が在るか、同じ本文のそれより前に export GOWORK=off が在れば通す。
// make の定義では本文を論理行（継続を繋いだ行）とし、workflow の run: では run: の全体とする。
func goworkText(file string, line int, text string, perLine bool) (int, []lintreport.Finding) {
	var findings []lintreport.Finding
	count := 0
	bodies := []string{text}
	starts := []int{line}
	if perLine {
		bodies, starts = logicalLines(text, line)
	}
	for i, body := range bodies {
		for _, m := range goCall.FindAllStringSubmatchIndex(body, -1) {
			count++
			prefix := body[m[2]:m[3]]
			if slices.Contains(strings.Fields(prefix), goworkOff) || exported(body[:m[0]]) {
				continue
			}
			at := starts[i] + strings.Count(body[:m[0]], "\n")
			findings = append(findings, lintreport.Finding{File: file, Line: at, Message: fmt.Sprintf(
				"go の起動 %q が GOWORK=off を持ちません。直前に GOWORK=off を置くか、同じ本文の前で export します（ADR-0103 決定14）",
				strings.TrimSpace(body[m[3]:m[1]]))})
		}
	}
	return count, findings
}

// exported は、before に export GOWORK=off が在り、その後で GOWORK を外すか替えていないかを返します。
func exported(before string) bool {
	locs := goworkExported.FindAllStringIndex(before, -1)
	if len(locs) == 0 {
		return false
	}
	rest := before[locs[len(locs)-1][1]:]
	if goworkReset.MatchString(rest) {
		return false
	}
	for _, stmt := range statementSep.Split(rest, -1) {
		if value, ok := goworkAssignment(stmt); ok && value != "off" {
			return false
		}
	}
	return true
}

// goworkAssignment は、文が代入だけから成り（後ろにコマンドを持たず、shell の変数を替える文）、GOWORK を代入するなら
// その値を返します。後ろにコマンドを持つ代入は、そのコマンドにだけ渡す前置きなので数えない。
func goworkAssignment(stmt string) (string, bool) {
	fields := strings.Fields(stmt)
	for len(fields) > 0 && shellKeyword[fields[0]] {
		fields = fields[1:]
	}
	value, found := "", false
	for _, f := range fields {
		name, v, ok := strings.Cut(f, "=")
		if !ok || name == "" || strings.ContainsAny(name, "$\"'") {
			return "", false
		}
		if name == "GOWORK" {
			value, found = v, true
		}
	}
	return value, found
}

// logicalLines は、継続を繋いだ論理行と、その最初の行の番号を返します。
func logicalLines(text string, line int) ([]string, []int) {
	joined := continuation.ReplaceAllStringFunc(text, func(s string) string { return strings.Repeat(" ", len(s)-1) + "\x00" })
	lines := strings.Split(joined, "\n")
	bodies := make([]string, 0, len(lines))
	starts := make([]int, 0, len(lines))
	n := line
	for _, l := range lines {
		bodies = append(bodies, strings.ReplaceAll(l, "\x00", "\n"))
		starts = append(starts, n)
		n += strings.Count(l, "\x00") + 1
	}
	return bodies, starts
}

// checkMakeGowork は、Makefile と make の定義のディレクトリの .mk の go の起動を確かめます。起動が1つも無ければ、
// 読む先を取り違えたとみなして errNoTarget にします。
func checkMakeGowork(makefile, dir string) ([]lintreport.Finding, error) {
	files := []string{makefile}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(p, ".mk") {
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		return nil, xerrors.Wrapf(errUnreadable, "%s: %v", dir, err)
	}
	var findings []lintreport.Finding
	total := 0
	for _, f := range files {
		raw, err := os.ReadFile(filepath.Clean(f))
		if err != nil {
			return nil, xerrors.Wrapf(errUnreadable, "%s: %v", f, err)
		}
		n, fs := goworkText(f, 1, stripMakeComments(string(raw)), true)
		total += n
		findings = append(findings, fs...)
	}
	if total == 0 {
		return nil, xerrors.Wrapf(errNoTarget, "%s と %s に go の起動がありません", makefile, dir)
	}
	return findings, nil
}

// stripMakeComments は、`#` で始まる行（字下げを含む）を空にします。行の数は保つ。
func stripMakeComments(text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "#") {
			lines[i] = ""
		}
	}
	return strings.Join(lines, "\n")
}

// checkComposeGowork は、ツールランナーの service が environment に GOWORK: "off" を持つかを確かめます。
// entrypoint の go mod verify は make の前置きより前に走るので、service の環境で固定する。
func checkComposeGowork(path string) ([]lintreport.Finding, error) {
	raw, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return nil, xerrors.Wrapf(errUnreadable, "%s: %v", path, err)
	}
	var doc struct {
		Services map[string]struct {
			Environment yaml.Node `yaml:"environment"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, xerrors.Wrapf(errUnreadable, "%s: %v", path, err)
	}
	svc, ok := doc.Services[composeService]
	if !ok {
		return nil, xerrors.Wrapf(errUnreadable, "%s に service %s がありません", path, composeService)
	}
	env := svc.Environment
	if env.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(env.Content); i += 2 {
			if env.Content[i].Value == goworkComposeKey && env.Content[i+1].Kind == yaml.ScalarNode && env.Content[i+1].Value == "off" {
				return nil, nil
			}
		}
	}
	return []lintreport.Finding{{File: path, Line: max(env.Line, 1), Message: fmt.Sprintf(
		"service %s の environment に %s: \"off\" を置きます（ADR-0103 決定14）", composeService, goworkComposeKey)}}, nil
}

// checkStepsGowork は、step の run: の go の起動を確かめ、起動の数と違反を返します。
func checkStepsGowork(file string, steps []step) (int, []lintreport.Finding) {
	var findings []lintreport.Finding
	total := 0
	for _, s := range steps {
		n, f := goworkText(file, s.line, s.run, false)
		total += n
		findings = append(findings, f...)
	}
	return total, findings
}

// checkActionsGowork は、composite action のディレクトリの各 action.yaml の step を確かめ、go の起動の数と違反を返します。
// 存在しない定義は読み飛ばし、ほかの理由で到達できない定義は errUnreadable にします。
func checkActionsGowork(dir string) (int, []lintreport.Finding, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, nil, xerrors.Wrapf(errUnreadable, "%s: %v", dir, err)
	}
	var findings []lintreport.Finding
	total := 0
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		for _, name := range []string{"action.yaml", "action.yml"} {
			p := filepath.Join(dir, e.Name(), name)
			if _, err := os.Stat(p); errors.Is(err, fs.ErrNotExist) {
				continue
			} else if err != nil {
				return 0, nil, xerrors.Wrapf(errUnreadable, "%s: %v", p, err)
			}
			steps, err := readSteps(p)
			if err != nil {
				return 0, nil, err
			}
			n, f := checkStepsGowork(p, steps)
			total += n
			findings = append(findings, f...)
		}
	}
	return total, findings, nil
}
