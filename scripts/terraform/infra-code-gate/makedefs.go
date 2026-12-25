package main

import (
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"scripts/lib/checkset"
	"scripts/lib/tooldir"
	"scripts/lib/xerrors"
)

const (
	makefilePath = "Makefile"
	makeDefsDir  = ".makefiles/"
)

// checkSetLine は、組の入口の recipe の行（.makefiles/terraform/check-sets.mk）の字面です。check-set は、組の名前を
// target の名前（$@）で受け、lib/checkset の組の target を子の make で走らせて、その合否を判定する。
const checkSetLine = `@$(call RUN_SCRIPT_HOST,` + checkSetDir + `,run -set $@ -make "$(MAKE)")`

// checkSetDir は、check-set の置き場（lib/tooldir）。
const checkSetDir = "release/check-set"

// checkSetWord は、道具の名前 check-set を語として含む字面です（check-set-passed などは含まない）。
var checkSetWord = regexp.MustCompile(`(?:^|[^A-Za-z0-9_-])check-set(?:[^A-Za-z0-9_-]|$)`)

var (
	errMakeDefs = xerrors.New("起動の定義（make）を解けません")

	// protectedEntries は、ADR-0103 決定14 が検出の道具の起点とする make の入口です。インフラ内コード・resource の順序・
	// 層・root の各検査と、決定11 の制約と検出への job の依存を確かめる検査。
	protectedEntries = []string{
		"infra-code-gate", "resource-order-check", "layer-check", "root-check",
		"tf-job-lint", "policy-rego-check", "oidc-job-lint",
	}

	// scriptLaunchers は、scripts/ の道具をビルドして起動する runner.mk の前置きです。1つ目の引数が道具の名前。
	scriptLaunchers = []string{"RUN_SCRIPT", "RUN_SCRIPT_HOST", "RUN_SCRIPT_HOST_ARGS", "BUILD_SCRIPT_HOST"}

	includeLine = regexp.MustCompile(`^(?:-|s)?include\s+(.*)$`)
	defineLine  = regexp.MustCompile(`^(?:override\s+|export\s+)?define\s+([A-Za-z_][A-Za-z0-9_]*)\s*(?:=|:=|::=|\?=|\+=)?\s*$`)
	exportLine  = regexp.MustCompile(`^(?:un)?export(?:\s+[A-Za-z_][A-Za-z0-9_]*)*$`)
	assignLine  = regexp.MustCompile(`^(?:override\s+|export\s+)?(\.?[A-Za-z_][A-Za-z0-9_]*)\s*(?::=|::=|\?=|\+=|=)(.*)$`)
	ruleLine    = regexp.MustCompile(`^([A-Za-z0-9_.%/$(){}-]+(?:\s+[A-Za-z0-9_.%/$(){}-]+)*)\s*::?([^=].*|)$`)
	condLine    = regexp.MustCompile(`^(?:ifeq|ifneq|ifdef|ifndef|else|endif)\b`)
	callRef     = regexp.MustCompile(`\$[({]call\s+([A-Za-z_][A-Za-z0-9_]*)\s*(,[^,)}]*)?`)
	dynCall     = regexp.MustCompile(`\$[({]call\s+[$]`)
	varRef      = regexp.MustCompile(`\$[({]([A-Za-z_][A-Za-z0-9_]*)[)}]`)
	subMake     = regexp.MustCompile(`\$[({]MAKE[)}]([^;&|\n]*)`)
	makeWord    = regexp.MustCompile(`^[A-Za-z0-9_.%/-]+$`)
)

// makeRule は、1つの target の前提と recipe と、target ごとの変数の値です。同じ target を複数の場所で書けば足し合わせる。
type makeRule struct {
	prereqs    []string
	recipe     []string
	targetVars []string
}

// makeDefs は、Makefile とそれが読み込む make の定義から読んだ target・変数・読み込んだファイルです。
type makeDefs struct {
	rules map[string]*makeRule
	vars  map[string][]string
	files []string
}

// readMakeDefs は、repo の Makefile から include を辿って、target と変数を読みます。include の先が変数を含むか、
// 無いか、読み込みが循環すればエラーです。ifeq などの条件は両側を読む（どちらの側の起動も保護の対象にする）。
func readMakeDefs(repo string) (*makeDefs, error) {
	d := &makeDefs{rules: map[string]*makeRule{}, vars: map[string][]string{}}
	if err := d.readFile(repo, makefilePath, nil); err != nil {
		return nil, err
	}
	return d, nil
}

func (d *makeDefs) readFile(repo, rel string, stack []string) error {
	if slices.Contains(stack, rel) {
		return xerrors.Wrapf(errMakeDefs, "include が循環します: %s", strings.Join(append(stack, rel), " → "))
	}
	raw, err := os.ReadFile(filepath.Clean(filepath.Join(repo, filepath.FromSlash(rel))))
	if err != nil {
		return xerrors.Wrapf(errMakeDefs, pathCauseFormat, rel, err)
	}
	if !slices.Contains(d.files, rel) {
		d.files = append(d.files, rel)
	}
	return d.readLines(repo, rel, append(stack, rel), joinContinuations(strings.Split(string(raw), "\n")))
}

// readLines は、rel の行（継続を繋いだもの）を読み、target・変数・include の先を d に足します。stack は rel までの
// 読み込みの列です。解釈できない行はエラーです。
func (d *makeDefs) readLines(repo, rel string, stack, lines []string) error {
	var current []string
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		if strings.HasPrefix(l, "\t") {
			for _, t := range current {
				d.rules[t].recipe = append(d.rules[t].recipe, l)
			}
			continue
		}
		trimmed := strings.TrimSpace(stripComment(l))
		var err error
		switch {
		case trimmed == "":
			continue
		case condLine.MatchString(trimmed), exportLine.MatchString(trimmed):
			continue
		case includeLine.MatchString(trimmed):
			current = nil
			err = d.readIncludes(repo, rel, stack, includeLine.FindStringSubmatch(trimmed)[1])
		case defineLine.MatchString(trimmed):
			current = nil
			i, err = d.readDefine(rel, defineLine.FindStringSubmatch(trimmed)[1], lines, i)
		case assignLine.MatchString(trimmed) && !ruleLine.MatchString(trimmed):
			current = nil
			m := assignLine.FindStringSubmatch(trimmed)
			d.vars[m[1]] = append(d.vars[m[1]], m[2])
		case ruleLine.MatchString(trimmed):
			current = d.addRule(trimmed)
		default:
			return xerrors.Wrapf(errMakeDefs, "%s: 解釈できない行です: %s", rel, trimmed)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// readIncludes は、rel の include の行の先（空白区切りの list）を順に読みます。先が字面で決まらないか、リポジトリの外を
// 指せばエラーです。
func (d *makeDefs) readIncludes(repo, rel string, stack []string, list string) error {
	for _, inc := range strings.Fields(list) {
		if strings.ContainsAny(inc, "$*?[") {
			return xerrors.Wrapf(errMakeDefs, "%s: include %q は字面で決まりません", rel, inc)
		}
		clean := path.Clean(inc)
		if path.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") {
			return xerrors.Wrapf(errMakeDefs, "%s: include %q はリポジトリの外を指します", rel, inc)
		}
		if err := d.readFile(repo, clean, stack); err != nil {
			return err
		}
	}
	return nil
}

// readDefine は、lines[start] から始まる define の本体を、変数 name の値として d に足し、endef の行の添字を返します。
// endef が無ければエラーです。
func (d *makeDefs) readDefine(rel, name string, lines []string, start int) (int, error) {
	var body []string
	for i := start + 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "endef" {
			d.vars[name] = append(d.vars[name], strings.Join(body, "\n"))
			return i, nil
		}
		body = append(body, lines[i])
	}
	return len(lines), xerrors.Wrapf(errMakeDefs, "%s: define %s に endef がありません", rel, name)
}

// addRule は、rule の行 trimmed の前提・recipe か target ごとの変数を d に足し、続く recipe の行を受ける target を
// 返します。target ごとの変数の行と、. で始まる target は recipe を受けない。
func (d *makeDefs) addRule(trimmed string) []string {
	m := ruleLine.FindStringSubmatch(trimmed)
	targets := strings.Fields(m[1])
	rest := m[2]
	if strings.Contains(rest, "=") {
		// target ごとの変数（`t: V = x`）。値は、その target を辿るときに recipe と同じく読む。recipe を持たない。
		for _, t := range targets {
			if d.rules[t] == nil {
				d.rules[t] = &makeRule{}
			}
			d.rules[t].targetVars = append(d.rules[t].targetVars, rest)
		}
		return nil
	}
	body, recipe, _ := strings.Cut(rest, ";")
	var current []string
	for _, t := range targets {
		if strings.HasPrefix(t, ".") {
			continue
		}
		if d.rules[t] == nil {
			d.rules[t] = &makeRule{}
		}
		d.rules[t].prereqs = append(d.rules[t].prereqs, strings.Fields(body)...)
		if strings.TrimSpace(recipe) != "" {
			d.rules[t].recipe = append(d.rules[t].recipe, recipe)
		}
		current = append(current, t)
	}
	return current
}

// joinContinuations は、行末の `\` で続く行を1行に繋ぎます。recipe の行は字下げを保つ。
func joinContinuations(lines []string) []string {
	var out []string
	var buf strings.Builder
	for _, l := range lines {
		if strings.HasSuffix(l, `\`) {
			buf.WriteString(strings.TrimSuffix(l, `\`))
			buf.WriteString(" ")
			continue
		}
		buf.WriteString(l)
		out = append(out, buf.String())
		buf.Reset()
	}
	if buf.Len() > 0 {
		out = append(out, buf.String())
	}
	return out
}

// stripComment は、行の `#` から後ろを外します。`\#` は外さない。
func stripComment(l string) string {
	for i := 0; i < len(l); i++ {
		if l[i] == '#' && (i == 0 || l[i-1] != '\\') {
			return l[:i]
		}
	}
	return l
}

// toolsFrom は、entries の target から、前提・recipe・recipe が展開する変数と call の先・$(MAKE) で呼ぶ target を辿り、
// scriptLaunchers が起動する scripts/ の道具の名前を昇順で返します。入口が無い、道具の名前が字面で決まらない、
// 定義の無い call、$(MAKE) の target が字面で決まらない、entries から辿る道具が1つも無いことはエラーです。entries の
// どれかを組に含む組の入口があれば、その合否を判定する check-set も返します（checkSetJudges）。
func (d *makeDefs) toolsFrom(entries []string) ([]string, error) {
	for _, e := range entries {
		if d.rules[e] == nil {
			return nil, xerrors.Wrapf(errMakeDefs, "保護する入口 %s の target がありません", e)
		}
	}
	w := &makeWalk{d: d, tools: map[string]bool{}, seenVars: map[string]bool{}}
	if err := w.walkTargets(entries); err != nil {
		return nil, err
	}
	if len(w.tools) == 0 {
		return nil, xerrors.Wrapf(errMakeDefs, "保護する入口 %s から起動する道具がありません", strings.Join(entries, "・"))
	}
	// 0件の判定の後に足す: 合否を判定する道具が、検査の道具の欠落を隠さないようにする。
	judges, err := d.checkSetJudges(entries)
	if err != nil {
		return nil, err
	}
	if judges {
		w.tools[checkSetDir] = true
	}
	return slices.Sorted(maps.Keys(w.tools)), nil
}

// makeWalk は、toolsFrom が target と変数を辿る間の状態です。tools は起動する道具、seenVars は辿った変数。
type makeWalk struct {
	d        *makeDefs
	tools    map[string]bool
	seenVars map[string]bool
}

// walkTargets は、entries から前提・recipe・target ごとの変数が $(MAKE) で呼ぶ target を辿り、起動する道具を w.tools に
// 足します。target ごとの変数が $(MAKE) を持つこと、scan のエラーはエラーです。
func (w *makeWalk) walkTargets(entries []string) error {
	seen := map[string]bool{}
	queue := slices.Clone(entries)
	for len(queue) > 0 {
		t := queue[0]
		queue = queue[1:]
		if seen[t] {
			continue
		}
		seen[t] = true
		r := w.d.ruleFor(t)
		if r == nil {
			// ファイルの前提など、rule の無い target。
			continue
		}
		queue = append(queue, r.prereqs...)
		if slices.ContainsFunc(r.targetVars, subMake.MatchString) {
			return xerrors.Wrapf(errMakeDefs, "target %s の変数が $(MAKE) を持ちます。呼ぶ target を字面で辿れません", t)
		}
		for _, l := range slices.Concat(r.targetVars, r.recipe) {
			more, err := w.scan(l)
			if err != nil {
				return xerrors.Wrapf(err, "target %s", t)
			}
			queue = append(queue, more...)
		}
	}
	return nil
}

// scanVar は、変数 name の値を（初めて辿るときだけ）scan し、その中の $(MAKE) が呼ぶ target を返します。
func (w *makeWalk) scanVar(name string) ([]string, error) {
	if w.seenVars[name] {
		return nil, nil
	}
	w.seenVars[name] = true
	var targets []string
	for _, v := range w.d.vars[name] {
		more, err := w.scan(v)
		if err != nil {
			return nil, err
		}
		targets = append(targets, more...)
	}
	return targets, nil
}

// scan は、text の call・変数の参照・$(MAKE) を辿って起動する道具を w.tools に足し、$(MAKE) で呼ぶ target を返します。
// call の先が変数で決まることはエラーです。
func (w *makeWalk) scan(text string) ([]string, error) {
	if dynCall.MatchString(text) {
		return nil, xerrors.Wrapf(errMakeDefs, "call の先が変数で決まります: %s", strings.TrimSpace(text))
	}
	calls, err := w.scanCalls(text)
	if err != nil {
		return nil, err
	}
	refs, err := w.scanVarRefs(text)
	if err != nil {
		return nil, err
	}
	subs, err := subMakeTargets(text)
	if err != nil {
		return nil, err
	}
	return slices.Concat(calls, refs, subs), nil
}

// scanCalls は、text の $(call ...) を辿ります。scriptLaunchers の call は1つ目の引数を道具として w.tools に足す。道具の
// 名前が字面で決まらないこと、定義の無い call はエラーです。
func (w *makeWalk) scanCalls(text string) ([]string, error) {
	var targets []string
	for _, m := range callRef.FindAllStringSubmatch(text, -1) {
		name := m[1]
		if slices.Contains(scriptLaunchers, name) {
			tool := strings.TrimSpace(strings.TrimPrefix(m[2], ","))
			if !tooldir.Valid(tool) {
				return nil, xerrors.Wrapf(errMakeDefs, "$(call %s,%s ...) の道具の名前が字面で決まりません", name, tool)
			}
			w.tools[tool] = true
			// 前置きの定義そのものが別の道具を起動するように変わっても辿るため、前置きの変数も辿る。
		} else if _, ok := w.d.vars[name]; !ok {
			return nil, xerrors.Wrapf(errMakeDefs, "$(call %s ...) の定義がありません", name)
		}
		more, err := w.scanVar(name)
		if err != nil {
			return nil, err
		}
		targets = append(targets, more...)
	}
	return targets, nil
}

// scanVarRefs は、text の $(VAR) を辿ります。値に $(MAKE) を持つ変数はエラーです。
func (w *makeWalk) scanVarRefs(text string) ([]string, error) {
	var targets []string
	for _, m := range varRef.FindAllStringSubmatch(text, -1) {
		name := m[1]
		if name == "MAKE" {
			continue
		}
		// 変数に入れた $(MAKE) は、呼び出し側で渡す target を字面で辿れない。
		if slices.ContainsFunc(w.d.vars[name], subMake.MatchString) {
			return nil, xerrors.Wrapf(errMakeDefs, "変数 %s が $(MAKE) を持ちます。呼ぶ target を字面で辿れません", name)
		}
		more, err := w.scanVar(name)
		if err != nil {
			return nil, err
		}
		targets = append(targets, more...)
	}
	return targets, nil
}

// subMakeTargets は、text の $(MAKE) が呼ぶ target を返します。flag と変数の代入は target にしない。target が字面で
// 決まらなければエラーです。
func subMakeTargets(text string) ([]string, error) {
	var targets []string
	for _, m := range subMake.FindAllStringSubmatch(text, -1) {
		for _, w := range strings.Fields(m[1]) {
			if strings.HasPrefix(w, "-") || strings.Contains(w, "=") {
				continue
			}
			if !makeWord.MatchString(w) {
				return nil, xerrors.Wrapf(errMakeDefs, "$(MAKE) の target %q が字面で決まりません", w)
			}
			targets = append(targets, w)
		}
	}
	return targets, nil
}

// checkSetJudges は、組の入口のうち、組が entries のどれかを含むものがあるかを返します。その入口では、check-set が
// entries の検査の合否を判定する（ADR-0103 決定14 の結果の判定）。組の入口は、recipe が checkSetLine の1行だけで、
// target の名前が lib/checkset の組である rule とする。check-set をそのほかの形（変数・target ごとの変数の中、ほかの
// 字面、ほかの行と並べる、組でない target）で起動することはエラーです。読めない形を判定の外に置くと、check-set が
// code owner の対象から黙って外れるか、入口の名前と違う組を走らせる。すべての定義を見てから返す。
func (d *makeDefs) checkSetJudges(entries []string) (bool, error) {
	for name, vs := range d.vars {
		if slices.ContainsFunc(vs, mentionsCheckSet) {
			return false, xerrors.Wrapf(errMakeDefs, "変数 %s が check-set を起動します。組の入口の recipe に字面で書いてください", name)
		}
	}
	judges := false
	// target の名前の順に見る: 結果と最初に返すエラーを、定義を読んだ map の順に依らせない。
	for _, t := range slices.Sorted(maps.Keys(d.rules)) {
		r := d.rules[t]
		if !slices.ContainsFunc(slices.Concat(r.targetVars, r.recipe), mentionsCheckSet) {
			continue
		}
		j, err := checkSetEntryJudges(t, r, entries)
		if err != nil {
			return false, err
		}
		judges = judges || j
	}

	return judges, nil
}

// checkSetEntryJudges は、check-set を起動する target t の rule r が組の入口の形であることを確かめ、その組が entries の
// どれかを含むかを返します。組の入口の形でないこと、組を辿れないことはエラーです。
func checkSetEntryJudges(t string, r *makeRule, entries []string) (bool, error) {
	if slices.ContainsFunc(r.targetVars, mentionsCheckSet) {
		return false, xerrors.Wrapf(errMakeDefs, "target %s の変数が check-set を起動します。組の入口の recipe に字面で書いてください", t)
	}
	if len(r.recipe) != 1 || strings.TrimSpace(r.recipe[0]) != checkSetLine {
		return false, xerrors.Wrapf(errMakeDefs, "target %s が check-set を組の入口の recipe（%s の1行）のほかの形で起動します", t, checkSetLine)
	}
	ts, err := checkset.Targets(t)
	if err != nil {
		return false, xerrors.Wrapf(errMakeDefs, "target %s の check-set の組を辿れません: %v", t, err)
	}
	return slices.ContainsFunc(ts, func(x string) bool { return slices.Contains(entries, x) }), nil
}

// mentionsCheckSet は、text が道具の名前 check-set を語として含むかを返します。call を解かずに名前で見る: 入れ子の call や
// 変数で包んだ起動も、組の入口の字面のほかの形として拒むため。
func mentionsCheckSet(text string) bool {
	return checkSetWord.MatchString(text)
}

// ruleFor は、target の rule を返します。字面の rule が無ければ、% を含む規則のうち当たるものを足し合わせて返す
// （target ごとの変数を持つ % の規則を含む）。当たるものが無ければ nil。
func (d *makeDefs) ruleFor(t string) *makeRule {
	if r := d.rules[t]; r != nil && !strings.Contains(t, "%") {
		merged := *r
		for p, pr := range d.rules {
			if p != t && patternMatch(p, t) {
				merged.prereqs = append(slices.Clone(merged.prereqs), withStem(pr.prereqs, p, t)...)
				merged.recipe = append(slices.Clone(merged.recipe), pr.recipe...)
				merged.targetVars = append(slices.Clone(merged.targetVars), pr.targetVars...)
			}
		}
		return &merged
	}
	var merged *makeRule
	for p, pr := range d.rules {
		if patternMatch(p, t) {
			if merged == nil {
				merged = &makeRule{}
			}
			merged.prereqs = append(merged.prereqs, withStem(pr.prereqs, p, t)...)
			merged.recipe = append(merged.recipe, pr.recipe...)
			merged.targetVars = append(merged.targetVars, pr.targetVars...)
		}
	}
	return merged
}

// withStem は、% の規則 pattern が t に当たったときの前提の % を、t の stem に置き換えます（GNU Make と同じく最初の % だけ）。
// pattern が / を持たず t がディレクトリを持つときは、GNU Make と同じくファイル名で stem を取り、% を持つ前提の頭に
// そのディレクトリを付ける。
func withStem(prereqs []string, pattern, t string) []string {
	dir, name := "", t
	if !strings.Contains(pattern, "/") {
		if i := strings.LastIndex(t, "/"); i >= 0 {
			dir, name = t[:i+1], t[i+1:]
		}
	}
	before, after, _ := strings.Cut(pattern, "%")
	var stem string
	if len(name) >= len(before)+len(after) && strings.HasPrefix(name, before) && strings.HasSuffix(name, after) {
		stem = name[len(before) : len(name)-len(after)]
	} else {
		dir, stem = "", t[len(before):len(t)-len(after)]
	}
	out := make([]string, 0, len(prereqs))
	for _, p := range prereqs {
		if strings.Contains(p, "%") {
			p = dir + strings.Replace(p, "%", stem, 1)
		}
		out = append(out, p)
	}
	return out
}

// patternMatch は、% を1つ含む規則の target が t に当たるかを返します。
func patternMatch(pattern, t string) bool {
	before, after, ok := strings.Cut(pattern, "%")
	return ok && !strings.Contains(after, "%") && len(t) >= len(before)+len(after) &&
		strings.HasPrefix(t, before) && strings.HasSuffix(t, after)
}

// outsideFiles は、読み込んだ make の定義のうち、Makefile と .makefiles/ の下の外に在るものを返します。
// code owner の宣言は Makefile と .makefiles/ の2行で起動の定義を覆うので、その外のファイルは覆われない。
func (d *makeDefs) outsideFiles() []string {
	var out []string
	for _, f := range d.files {
		if f != makefilePath && !strings.HasPrefix(f, makeDefsDir) {
			out = append(out, f)
		}
	}
	return out
}

// toolDirs は、道具の置き場（<区分>/<道具>）を、リポジトリの直下からのディレクトリにします。
func toolDirs(tools []string) []string {
	out := make([]string, 0, len(tools))
	for _, t := range tools {
		out = append(out, "scripts/"+t)
	}
	return out
}
