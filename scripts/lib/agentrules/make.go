package agentrules

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"scripts/lib/makedecl"
	"scripts/lib/xerrors"
)

var (
	// errShape は、規則の行を読めないこと。
	errShape = makedecl.ErrShape
	// ErrUnknownName は、名前で挙げた target が宣言に無いこと。
	ErrUnknownName = xerrors.New("禁止の名前の一覧に、宣言に無い target があります")
	// ErrNoForbidden は、禁止する target が1件も無いこと。
	ErrNoForbidden = xerrors.New("禁止する target が1件もありません")
	// ErrNoQuiet は、静かに走らせる入口が宣言に無いこと。
	ErrNoQuiet = xerrors.New("静かに走らせる入口（AI_QUIET_PREFIX と、その接頭辞の % の規則）が宣言に在りません")
	// ErrQuietName は、静かに走らせる入口の接頭辞で始まる target を宣言したこと。
	ErrQuietName = xerrors.New("静かに走らせる入口の接頭辞で始まる target は宣言できません")
)

// Codex に走らせない make target の分類。**判定はここだけが持つ。** 次のどれかに当たる target を
// 禁止する。
//
//   - 説明が forbiddenDescPrefixes のどれかで始まるもの。`[CI]` は CI の job だけが走らせ、CI の
//     資格情報と環境変数を前提にする。`[所有者]` は所有者だけが走らせる（AGENTS.md のトリップワイヤ8）
//   - 説明が forbiddenDescMarkers のどれかを含むもの。管理者が1回だけ走らせる手順である
//   - 名前が forbiddenNamePrefixes のどれかで始まるもの。実 AWS か GitHub の状態を書き換える
//     target と、実 AWS の資格情報を取るか要する target の名前の付け方である
//   - forbiddenNames に名前で挙げたもの
//
// 実 AWS か GitHub の状態を読むだけの target をすべて掴むものではない。どれにも当たらない読み取り
// （`repo-settings-drift`・`deploy-branch-exists`・`pr-plan` など）は許す。リポジトリのファイルだけを
// 書き換える生成の target（`egress-apply`・`pin-actions-apply`・`tf-lock-apply`・`repo-settings-apply`
// など）も禁止しない。`-apply` を接尾辞として掴まないのはそのため。
var (
	forbiddenDescPrefixes = []string{"[CI]", "[所有者]"}
	forbiddenDescMarkers  = []string{"管理者"}
	forbiddenNamePrefixes = []string{
		"apply-", "branch-", "hotfix-", "tag-", "create-", "delete-", "setup-",
		"ci-", "init-", "local-",
	}
	// forbiddenNames は、名前で挙げて理由を残す target。名前を変えると ErrUnknownName で落ち、分類を見直させる。
	forbiddenNames = map[string]string{
		targetWorkflowsEnable:       "GitHub の workflow を有効にする（API への書き込み）",
		targetSSOLogin:              "実 AWS の資格情報を取る（setup-aws-login と同じ）",
		targetBootstrapCheckAccount: "実 AWS のアカウントを bootstrap の profile で読む",
		targetBootstrapVerify:       "実 AWS のアカウントを人が渡す profile で読む",
		targetHostToolsInstall:      "ホストへ道具を入れる（AGENTS.md の道具の導入）",
	}
)

// 分類の表が繰り返し名指す make の入口。
const (
	targetWorkflowsEnable       = "setup-workflows-enable"
	targetSSOLogin              = "setup-sso-login"
	targetBootstrapCheckAccount = "setup-bootstrap-check-account"
	targetBootstrapVerify       = "setup-bootstrap-verify"
	targetHostToolsInstall      = "setup-host-tools-install"
	targetCITrail               = "ci-trail"
)

// quietVar は、静かに走らせる入口の接頭辞を持つ変数（.makefiles/agents/quiet.mk）。
const quietVar = "AI_QUIET_PREFIX"

var (
	quietPrefixRe   = regexp.MustCompile(`^[a-z][a-z0-9]*-$`)
	quietOverrideRe = regexp.MustCompile(`^(?:export[ \t]+)?override[ \t]`)
)

type target struct {
	name string
	desc string
}

// varDef は、単純な代入の値。ok が false なら、追記・shell の代入・define・異なる値の再代入のどれかで、
// 値が1つに決まらない。
type varDef struct {
	value string
	ok    bool
}

var (
	// assignRe は、行頭の変数の代入。演算子の順は長いものを先に置く。
	assignRe = regexp.MustCompile(`^(?:(?:export|override)[ \t]+)*([A-Za-z0-9_.]+)[ \t]*(\?=|:::=|::=|:=|\+=|!=|=)(.*)$`)
	// targetVarRe は、規則の右辺のうち `;` より前が target 固有の変数の代入であるもの。make と同じく、
	// 最初の語（export・override・private を除く）の直後に代入の演算子が来るものだけを掴む。
	targetVarRe = regexp.MustCompile(`^[ \t]*(?:(?:export|override|private)[ \t]+)*[^\s=:#$;?+!]+[ \t]*(?:\?=|:::=|::=|:=|\+=|!=|=)`)
	// directiveRe は、規則も変数も定義しない指令の行。include の形は makedecl が検査する。
	directiveRe = regexp.MustCompile(`^(?:(?:ifeq|ifneq|ifdef|ifndef|else|endif)(?:[ \t('"]|$)|(?:include|-include|sinclude|vpath)(?:[ \t]|$)|(?:(?:export|override)[ \t]+)*undefine[ \t]|(?:export|unexport)(?:[ \t]+[A-Za-z0-9_. \t]*)?$)`)
	varNameRe   = regexp.MustCompile(`^[A-Za-z0-9_.]+$`)
)

// specialTargets は make の特別な target。prerequisite は走らせる対象ではないので辿らない。
var specialTargets = map[string]bool{
	".PHONY": true, ".SUFFIXES": true, ".DEFAULT": true, ".PRECIOUS": true, ".INTERMEDIATE": true,
	".NOTINTERMEDIATE": true, ".SECONDARY": true, ".SECONDEXPANSION": true, ".DELETE_ON_ERROR": true,
	".IGNORE": true, ".LOW_RESOLUTION_TIME": true, ".SILENT": true, ".EXPORT_ALL_VARIABLES": true,
	".NOTPARALLEL": true, ".ONESHELL": true, ".POSIX": true,
}

// maxPatternNames は、パターン規則を当てて得る prerequisite の数の上限。連鎖が収まらない宣言を誤りにする。
const maxPatternNames = 10000

// scanTop は、`$(...)`・`${...}` の参照の外にある最初の stop の文字の位置を返します。無ければ -1。
// `$$` は参照の始まりとしない。
func scanTop(s, stop string) int {
	depth := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '$' && i+1 < len(s) && s[i+1] == '$':
			i++
		case c == '$' && i+1 < len(s) && (s[i+1] == '(' || s[i+1] == '{'):
			depth++
			i++
		case depth > 0 && (c == '(' || c == '{'):
			depth++
		case depth > 0 && (c == ')' || c == '}'):
			depth--
		case depth == 0 && strings.IndexByte(stop, c) >= 0:
			return i
		}
	}

	return -1
}

// stripComment は、参照の外の `#` から行末までを除きます。make は参照と関数の呼び出しの中の `#` を
// コメントにしない。
func stripComment(s string) string {
	if i := scanTop(s, "#"); i >= 0 {
		return s[:i]
	}

	return s
}

// collectVars は、include を辿った各ファイルの statement のうち、行頭の変数の代入を集めます。
//
// 行頭の空白は除く。`=`・`:=`・`::=`・`:::=`・`?=` の代入は値を持ち、同じ変数への異なる値の代入（ifeq の両側など）・`+=`・`!=`・define は値を決めない。
func collectVars(stmts []makedecl.Statement) map[string]varDef {
	vars := map[string]varDef{}
	set := func(name string, def varDef) {
		if prev, ok := vars[name]; ok && prev != def {
			def = varDef{}
		}
		vars[name] = def
	}
	for _, st := range stmts {
		text := strings.TrimLeft(st.Text, " ")
		if name, ok := makedecl.DefineName(text); ok {
			set(name, varDef{})

			continue
		}
		m := assignRe.FindStringSubmatch(text)
		if m == nil {
			continue
		}
		if m[2] == "+=" || m[2] == "!=" {
			set(m[1], varDef{})

			continue
		}
		set(m[1], varDef{value: strings.TrimSpace(stripComment(m[3])), ok: true})
	}

	return vars
}

// expand は、s の `$(VAR)`・`${VAR}` を vars の値で展開します。値の中の参照も展開する。
//
// 関数の呼び出し・入れ子の参照・括弧で囲まない参照（`$@`・`$$`）・定義の無い変数・値の決まらない
// 変数・循環する参照は、展開せずに errShape を返す。黙って捨てると、その prerequisite を辿る禁止が欠ける。
func expand(s string, vars map[string]varDef, active map[string]bool) (string, error) {
	var b strings.Builder
	for {
		i := strings.IndexByte(s, '$')
		if i < 0 {
			b.WriteString(s)

			return b.String(), nil
		}
		b.WriteString(s[:i])
		rest := s[i+1:]
		if rest == "" || (rest[0] != '(' && rest[0] != '{') {
			return "", xerrors.Wrap(errShape, "括弧で囲まない参照は展開できない: "+s[i:])
		}
		closer := byte(')')
		if rest[0] == '{' {
			closer = '}'
		}
		end := strings.IndexByte(rest, closer)
		if end < 0 {
			return "", xerrors.Wrap(errShape, "閉じていない参照: "+s[i:])
		}
		name := rest[1:end]
		def, ok := vars[name]
		switch {
		case !varNameRe.MatchString(name):
			return "", xerrors.Wrap(errShape, "関数の呼び出しや入れ子の参照は展開できない: "+s[i:i+end+2])
		case !ok:
			return "", xerrors.Wrap(errShape, "定義の無い変数: "+name)
		case !def.ok:
			return "", xerrors.Wrap(errShape, "値が1つに決まらない変数: "+name)
		case active[name]:
			return "", xerrors.Wrap(errShape, "循環する参照: "+name)
		}
		active[name] = true
		v, err := expand(def.value, vars, active)
		delete(active, name)
		if err != nil {
			return "", err
		}
		b.WriteString(v)
		s = rest[end+1:]
	}
}

// parseDecls は、`.PHONY: <name> ## <説明>` の宣言と、規則の行の prerequisite を集めます。
//
// 宣言の読み取りと、その形の誤り・重複・0件の誤りは makedecl.Decls が持つ。各 statement は、宣言・
// コメント・指令・変数の代入・規則のどれかでなければならず、どれにも当たらない行は errShape で落とす
// —— 黙って読み飛ばすと、その行が作る prerequisite を辿る禁止が欠けるためである。宣言の行は `.PHONY` の
// 規則として読み、特別な target なので prerequisite を集めない。
//
// 規則の target と prerequisite は形を問わず（`.`・`/`・`%` を含むものも）集め、`$(VAR)` は
// collectVars の値で展開する。展開できなければ errShape で落とす。`;` より後は recipe、`|` は
// order-only の区切りとして捨てる。右辺の `;` より前が target 固有の変数の代入なら規則として扱わない。
// 静的パターン規則は errShape で落とす。`%` を含む target はパターン規則として、宣言と規則に現れる
// 名前のうち当たるものへ prerequisite を足す（applyPatterns）。
//
// prerequisite の map は、prerequisite を持たない規則も nil の値で持つ。宣言の無い規則も
// forbiddenSet が名前で分類するためである。
func parseDecls(stmts []makedecl.Statement) ([]target, map[string][]string, error) {
	decls, err := makedecl.Decls(stmts)
	if err != nil {
		return nil, nil, err
	}
	targets := make([]target, 0, len(decls))
	for _, d := range decls {
		targets = append(targets, target{name: d.Name, desc: d.Desc})
	}
	var patterns []patternRule
	prereqs := map[string][]string{}
	vars := collectVars(stmts)

	for _, st := range stmts {
		text := strings.TrimSpace(stripComment(strings.TrimLeft(st.Text, " ")))
		if _, isDefine := makedecl.DefineName(text); text == "" || isDefine || directiveRe.MatchString(text) || assignRe.MatchString(text) {
			continue
		}
		names, deps, ok, err := parseRule(text, vars)
		if err != nil {
			return nil, nil, xerrors.Wrap(err, fmt.Sprintf("%s:%d", st.File, st.Line))
		}
		if !ok {
			continue
		}
		for _, name := range names {
			if strings.Contains(name, "%") {
				patterns = append(patterns, patternRule{target: name, prereqs: deps})

				continue
			}
			prereqs[name] = append(prereqs[name], deps...)
		}
	}
	if err := applyPatterns(patterns, targets, prereqs); err != nil {
		return nil, nil, err
	}

	return targets, prereqs, nil
}

// quietPrefix は、静かに走らせる入口の接頭辞を返します。quietVar の値が1つに決まり、接頭辞の形で、かつ
// `<接頭辞>%` のパターン規則が在り、代入が override であることを求める。どれかを欠けば ErrNoQuiet。接頭辞で始まる
// ほかの規則と、`%` の前が接頭辞の頭に収まるパターン規則（`%-lint` など、接頭辞つきの名前にも当たる）は ErrQuietName
// —— make が版によってそちらを選び、入口を通らない。
func quietPrefix(stmts []makedecl.Statement) (string, error) {
	vars := collectVars(stmts)
	def, ok := vars[quietVar]
	if !ok || !def.ok || !quietPrefixRe.MatchString(def.value) {
		return "", xerrors.Wrapf(ErrNoQuiet, "%s の値が1つの接頭辞（例: ai-）に決まりません", quietVar)
	}
	if err := checkQuietOverride(stmts); err != nil {
		return "", err
	}
	found := false
	for _, st := range stmts {
		names, ok := ruleLineNames(st, vars)
		if !ok {
			continue
		}
		for _, n := range names {
			if quietNameConflict(n, def.value) {
				return "", xerrors.Wrapf(ErrQuietName, "%s:%d: %s", st.File, st.Line, n)
			}
			found = found || n == def.value+"%"
		}
	}
	if !found {
		return "", xerrors.Wrapf(ErrNoQuiet, "%s%% の規則がありません", def.value)
	}

	return def.value, nil
}

// checkQuietOverride は、quietVar への代入がどれも override であるかを確かめます。違えば ErrNoQuiet。
func checkQuietOverride(stmts []makedecl.Statement) error {
	for _, st := range stmts {
		text := strings.TrimLeft(st.Text, " ")
		m := assignRe.FindStringSubmatch(text)
		if m != nil && m[1] == quietVar && !quietOverrideRe.MatchString(text) {
			return xerrors.Wrapf(ErrNoQuiet, "%s:%d: %s は override で代入する（コマンドラインで置き換えると、入口の綴りが rules から外れる）", st.File, st.Line, quietVar)
		}
	}

	return nil
}

// quietNameConflict は、規則の target n が、静かに走らせる入口の接頭辞 prefix の `<接頭辞>%` の規則でなく、接頭辞で始まるか、
// `%` の前が接頭辞の頭に収まるパターン規則かを返します（make が版によってそちらを選び、入口を通らない）。
func quietNameConflict(n, prefix string) bool {
	if n == prefix+"%" {
		return false
	}

	return strings.HasPrefix(n, prefix) || strings.Contains(n, "%") && strings.HasPrefix(prefix, strings.SplitN(n, "%", 2)[0])
}

// ruleLineNames は、statement が規則の行なら、その target を返します。宣言・指令・代入・define と、規則として読めない
// 行は ok が false（読めない行の誤りは parseDecls が返す）。
func ruleLineNames(st makedecl.Statement, vars map[string]varDef) ([]string, bool) {
	text := strings.TrimSpace(stripComment(strings.TrimLeft(st.Text, " ")))
	if _, isDefine := makedecl.DefineName(text); text == "" || isDefine || directiveRe.MatchString(text) || assignRe.MatchString(text) {
		return nil, false
	}
	names, _, ok, err := parseRule(text, vars)
	if err != nil || !ok {
		return nil, false
	}

	return names, true
}

// patternTargets は、`%` を含む規則の target を、現れた順に返します。target 固有の変数の代入と、規則として読めない行は
// 数えない（読めない行の誤りは parseDecls が返す）。
func patternTargets(stmts []makedecl.Statement) []string {
	vars := collectVars(stmts)
	var out []string
	for _, st := range stmts {
		names, _ := ruleLineNames(st, vars)
		for _, n := range names {
			if strings.Contains(n, "%") {
				out = append(out, n)
			}
		}
	}

	return out
}

// patternRule は、`%` を含む target の規則。
type patternRule struct {
	target  string
	prereqs []string
}

// trimDotSlash は、make が名前の先頭から落とす `./`（と続く `/`）を外します。規則の target・prerequisite・ゴールを同じ
// 形にそろえる。
func trimDotSlash(s string) string {
	for strings.HasPrefix(s, "./") {
		s = strings.TrimLeft(s[2:], "/")
	}

	return s
}

// parseRule は、コメントと行頭の空白を除いた1行を規則として読み、target（先頭の `./` を外す）と prerequisite を返します。
// ok が false なら、規則を作らない行（特別な target・target 固有の変数の代入）である。規則の形に
// 当たらない行・展開できない参照・静的パターン規則は errShape を返す。
func parseRule(text string, vars map[string]varDef) ([]string, []string, bool, error) {
	colon := scanTop(text, ":")
	if colon < 0 {
		return nil, nil, false, xerrors.Wrap(errShape, "規則・代入・指令のどれでもない行: "+text)
	}
	left := strings.TrimSuffix(strings.TrimRight(text[:colon], " \t"), "&")
	right := strings.TrimPrefix(text[colon+1:], ":")
	if semi := scanTop(right, ";"); semi >= 0 {
		right = right[:semi]
	}
	if targetVarRe.MatchString(right) {
		return nil, nil, false, nil
	}
	if scanTop(right, ":") >= 0 {
		return nil, nil, false, xerrors.Wrap(errShape, "静的パターン規則は辿れない: "+text)
	}
	var err error
	if left, err = expand(left, vars, map[string]bool{}); err != nil {
		return nil, nil, false, err
	}
	if right, err = expand(right, vars, map[string]bool{}); err != nil {
		return nil, nil, false, err
	}
	names := strings.Fields(left)
	for i, n := range names {
		names[i] = trimDotSlash(n)
	}
	if len(names) == 0 {
		return nil, nil, false, xerrors.Wrap(errShape, "target の無い規則: "+text)
	}
	if specialTargets[names[0]] {
		return nil, nil, false, nil
	}
	deps := []string{}
	for _, p := range strings.Fields(right) {
		if p != "|" {
			deps = append(deps, trimDotSlash(p))
		}
	}

	return names, deps, true, nil
}

// applyPatterns は、パターン規則の prerequisite を、宣言・規則・prerequisite に現れる名前のうち target の
// パターンに当たるものへ、`%` を stem で置き換えて足します。
//
// make がパターン規則を当てるのは、その名前に recipe を持つ規則が無いときだけだが、ここでは常に当てる
// —— 禁止を広げる側へ倒すためである。足した prerequisite にもパターン規則を当てる。1つの連鎖に同じ
// パターン規則は2度使わない（make と同じ）。得る prerequisite が maxPatternNames を超えれば errShape で落とす。
func applyPatterns(patterns []patternRule, targets []target, prereqs map[string][]string) error {
	if len(patterns) == 0 {
		return nil
	}
	queue := patternSeeds(len(patterns), targets, prereqs)
	derived := 0
	for len(queue) > 0 {
		it := queue[0]
		queue = queue[1:]
		for i, pr := range patterns {
			stem, ok := matchPattern(pr.target, it.name)
			if !ok || it.used[i] {
				continue
			}
			used := append([]bool(nil), it.used...)
			used[i] = true
			next, err := appendPatternDeps(pr, stem, it.name, used, prereqs, &derived)
			if err != nil {
				return err
			}
			queue = append(queue, next...)
		}
	}

	return nil
}

// patternItem は、パターン規則を当てる名前と、その連鎖で使ったパターン規則の印。
type patternItem struct {
	name string
	used []bool
}

// patternSeeds は、パターン規則を当て始める名前（宣言・規則・prerequisite に現れる名前）を、どのパターン規則も使って
// いない印で返します。
func patternSeeds(n int, targets []target, prereqs map[string][]string) []patternItem {
	var queue []patternItem
	for _, t := range targets {
		queue = append(queue, patternItem{name: t.name, used: make([]bool, n)})
	}
	for name, ps := range prereqs {
		queue = append(queue, patternItem{name: name, used: make([]bool, n)})
		for _, p := range ps {
			queue = append(queue, patternItem{name: p, used: make([]bool, n)})
		}
	}

	return queue
}

// appendPatternDeps は、パターン規則 pr の prerequisite の `%` を stem で置き換えて name の prerequisite へ1つずつ足し、
// 足した名前を次に当てる名前として返します。prerequisite の無いパターン規則でも name のキーは作る。
// 足すたびに derived を数え、maxPatternNames を超えた時点で errShape を返す。
func appendPatternDeps(pr patternRule, stem, name string, used []bool, prereqs map[string][]string, derived *int) ([]patternItem, error) {
	if _, ok := prereqs[name]; !ok {
		prereqs[name] = nil
	}
	next := make([]patternItem, 0, len(pr.prereqs))
	for _, p := range pr.prereqs {
		dep := strings.Replace(p, "%", stem, 1)
		prereqs[name] = append(prereqs[name], dep)
		if *derived++; *derived > maxPatternNames {
			return nil, xerrors.Wrap(errShape, "パターン規則の連鎖が収まらない")
		}
		next = append(next, patternItem{name: dep, used: used})
	}

	return next, nil
}

// matchPattern は、name が `%` を1つ含む pattern に当たるかと、当たったときの空でない stem を返します。
func matchPattern(pattern, name string) (string, bool) {
	prefix, suffix, _ := strings.Cut(pattern, "%")
	if len(name) <= len(prefix)+len(suffix) || !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, suffix) {
		return "", false
	}

	return name[len(prefix) : len(name)-len(suffix)], true
}

// classify は、target を Codex に走らせないかを返します。基準は分類の var ブロックが持つ。
func classify(t target, names map[string]string) bool {
	if _, ok := names[t.name]; ok {
		return true
	}
	for _, p := range forbiddenDescPrefixes {
		if strings.HasPrefix(t.desc, p) {
			return true
		}
	}
	for _, m := range forbiddenDescMarkers {
		if strings.Contains(t.desc, m) {
			return true
		}
	}
	for _, p := range forbiddenNamePrefixes {
		if strings.HasPrefix(t.name, p) {
			return true
		}
	}

	return false
}

// directClass は、target ごとの直の分類を返します。classify に当たる target は Deny、当たらない target は持たない。
//
// 宣言の無い規則（`help` の一覧に出ない target）と、宣言の無い prerequisite も、名前で分類に当たれば含める。名前で挙げた
// target が宣言に無ければ ErrUnknownName。
func directClass(targets []target, prereqs map[string][]string, names map[string]string) (map[string]Verdict, error) {
	declared := map[string]bool{}
	for _, t := range targets {
		declared[t.name] = true
	}
	for name := range names {
		if !declared[name] {
			return nil, xerrors.Wrap(ErrUnknownName, name)
		}
	}

	direct := map[string]Verdict{}
	for _, t := range targets {
		if classify(t, names) {
			direct[t.name] = Deny
		}
	}
	for name := range prereqs {
		if !declared[name] && classify(target{name: name}, names) {
			direct[name] = Deny
		}
	}

	return direct, nil
}

// propagate は、直の分類に、prerequisite を辿って届く判定を足したものを返します。target の判定は、自身の直の分類と、
// 辿って届くすべての target の直の分類のうち強い方である。
//
// make は prerequisite を先に走らせるので、親を許すと子の禁止を迂回できる。direct は書き換えない。
func propagate(direct map[string]Verdict, prereqs map[string][]string) map[string]Verdict {
	out := make(map[string]Verdict, len(direct))
	for name, v := range direct {
		out[name] = v
	}
	for changed := true; changed; {
		changed = false
		for name, ps := range prereqs {
			for _, p := range ps {
				if v := Stronger(out[name], out[p]); v != out[name] && rank(v) > 0 {
					out[name] = v
					changed = true
				}
			}
		}
	}

	return out
}

// MakeInfo は、make の宣言から読んだ target と prerequisite と、静かに走らせる入口の接頭辞。
type MakeInfo struct {
	targets []target
	prereqs map[string][]string
	// patterns は、`%` を含む規則の target（target 固有の変数の代入を除く）。
	patterns []string
	// Prefix は、静かに走らせる入口の接頭辞（例: ai-）。
	Prefix string
}

// TargetCount は、宣言した target の数を返します。
func (m MakeInfo) TargetCount() int { return len(m.targets) }

// ReadMake は、make の statement から宣言・prerequisite・静かに走らせる入口の接頭辞を読みます。
//
// 接頭辞で始まる target・規則・prerequisite は ErrQuietName で落とす —— `make <接頭辞><name>` は入口ではなく
// その target を走らせ、rules の綴りから外れる。
func ReadMake(stmts []makedecl.Statement) (MakeInfo, error) {
	targets, prereqs, err := parseDecls(stmts)
	if err != nil {
		return MakeInfo{}, err
	}
	prefix, err := quietPrefix(stmts)
	if err != nil {
		return MakeInfo{}, err
	}
	names := make([]string, 0, len(targets)+len(prereqs))
	for _, t := range targets {
		names = append(names, t.name)
	}
	for name := range prereqs {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if strings.HasPrefix(name, prefix) {
			return MakeInfo{}, xerrors.Wrapf(ErrQuietName, "%s（make %s は入口ではなくこの target を走らせる）", name, name)
		}
	}

	return MakeInfo{targets: targets, prereqs: prereqs, patterns: patternTargets(stmts), Prefix: prefix}, nil
}

// ForbiddenTargets は、Codex に走らせない target の名前を昇順で返します。直の分類と、prerequisite を辿って届く
// 判定の和である。1件も無ければ ErrNoForbidden。
func ForbiddenTargets(m MakeInfo) ([]string, error) {
	return forbiddenFrom(m, forbiddenNames)
}

// forbiddenFrom は、名前で挙げる target を names とした ForbiddenTargets。
func forbiddenFrom(m MakeInfo, names map[string]string) ([]string, error) {
	direct, err := directClass(m.targets, m.prereqs, names)
	if err != nil {
		return nil, err
	}
	all := propagate(direct, m.prereqs)
	sorted := make([]string, 0, len(all))
	for name, v := range all {
		if v != None {
			sorted = append(sorted, name)
		}
	}
	if len(sorted) == 0 {
		return nil, ErrNoForbidden
	}
	sort.Strings(sorted)

	return sorted, nil
}

// ErrReadRecipe は、読み取りに分類した target の recipe が、名指しの入口と固定の引数に合わないこと。
var ErrReadRecipe = xerrors.New("読み取りに分類した target の recipe が名指しと合いません")

// ErrUnclassified は、名前で全件を分類する接頭辞の target に、分類が無いこと。
var ErrUnclassified = xerrors.New("分類の無い make の入口があります")

// MakeRule は、make の入口の Claude の分類の1行。Claude は None（規則を出さない）・Ask・Deny のどれか。None のうち
// Entry か Program を持つ行が読み取りである。
//
// 読み取りの行は、recipe が呼ぶ道具を必ず名指し、生成は recipe を Recipe と照らす。Entry は scripts/aws/setup の入口
// （recipe は `$(call SETUP*_RUN,<Entry>,<Args>)` の1行）。Program は `$(call RUN_SCRIPT_HOST_ARGS,<Program>)` で
// 起動する運用機構で、recipe は Pre・その呼び出し・Sub（下位コマンド。空なら無し）・Args を並べた1行。Args は recipe に
// 書いたままの字面で、許す引数のすべてである。Reason は分類の根拠で、読み取りの行は、道具に AWS・GitHub の書き込みの
// 経路が無いことの在りかを書く。
type MakeRule struct {
	Target string
	Claude Verdict
	// Confirm は、Claude が None の書き込みの行で、入口（Entry）が確認を端末からだけ読むので規則なしにすることを表す。
	// recipe は読み取りの行と同じく、名指した入口と固定の引数の1行であることを照らす。
	Confirm bool
	Entry   string
	Program string
	Pre     string
	Sub     string
	Args    string
	Reason  string
}

// Recipe は、読み取りの行の recipe の1行を返します（Entry の行は SETUP_RUN の綴り）。入口を持たない行は空。
func (r MakeRule) Recipe() string {
	switch {
	case r.Entry != "":
		if r.Args == "" {
			return "$(call SETUP_RUN," + r.Entry + ")"
		}

		return "$(call SETUP_RUN," + r.Entry + "," + r.Args + ")"
	case r.Program != "":
		sub := ""
		if r.Sub != "" {
			sub = " " + r.Sub
		}

		return r.Pre + "$(call RUN_SCRIPT_HOST_ARGS," + r.Program + ")" + sub + r.Args
	default:
		return ""
	}
}

// MakePrefix は、名前の接頭辞で make の入口を分類する行。先に挙げた行が勝つ。
type MakePrefix struct {
	Prefix string
	Claude Verdict
	Reason string
}

// classifiedPrefixes は、宣言したすべての target を makeRules で名指して分類する接頭辞。分類の無い target は
// ErrUnclassified —— 新しい入口は、読み取りか書き込みかを決めるまで生成できない。
var classifiedPrefixes = []string{"setup-"}

// 読み取りの根拠。どれも、入口が起動する道具の側に、書き込みの操作を起動しない検査が在ることを指す。
const (
	// confirmOnTerminal は、確認を端末からだけ読む setup- の書き込みの入口（Confirm の行）を、規則なしにする根拠。
	confirmOnTerminal = "確認を端末からだけ読む（scripts/aws/setup の requireTTY と confirm。確認を飛ばす flag と環境変数は無い）。端末を持たない起動では errNotTerminal で止まり、書かない"
	// readSetup は、scripts/aws/setup の入口の根拠。
	readSetup = "scripts/aws/setup の入口の writes が空で -apply を受けない。client.call は get-・list-・describe- と名指しの読み取りの外を起動せず（aws.go の call）、入口から作る client は入口の writes を継ぐ。scripts/aws/setup の Test_entries が照らす"
	// readBootstrapCheck は、scripts/aws/bootstrap-check の根拠。
	readBootstrapCheck = "scripts/aws/bootstrap-check は aws だけを起動し、query.call が get-・list-・describe-・head-・simulate- の外を起動しない（account.go）。recipe の前置きの tf-local は env-unset と region を読むだけ"
	// readCITrail は、scripts/release/ci-trail の根拠。
	readCITrail = "scripts/release/ci-trail が起動する aws は sts get-caller-identity と cloudtrail lookup-events だけ（main.go。scripts/release/ci-trail のテストの fakeAWS がほかの呼び出しを落とす）。recipe の前置きの tf-local は env-unset と region を読むだけ"

	// hostPre は、運用機構をホストで起動する recipe の前置き（人が渡す profile を環境変数で渡す形）。
	hostPre = `@set -eu; unset_env=$$($(call TF_LOCAL,env-unset)); region=$$($(call TF_LOCAL,region "$(TF_BASE)/env/admin/identity")); env $$unset_env AWS_PROFILE="$$LOCAL_PROFILE" AWS_EC2_METADATA_DISABLED=true `
	// bootstrapPre は、bootstrap の profile で起動する recipe の前置き。
	bootstrapPre = `@set -eu; unset_env=$$($(call TF_LOCAL,env-unset)); region=$$($(call TF_LOCAL,region "$(TF_BASE)/env/admin/identity")); env $$unset_env AWS_PROFILE=$(TF_BOOTSTRAP_PROFILE) AWS_EC2_METADATA_DISABLED=true `
)

// makeRules は、make の入口の Claude の名指しの分類。**名前の末尾では選ばない** —— 読み取りは、根拠を書いてここに
// 足すまで規則なしにならない。classifiedPrefixes の target はすべてここに在る。
var makeRules = []MakeRule{
	// 読み取り（規則を出さない）。
	{Target: "setup-account-baseline-preflight-check", Claude: None, Entry: "account-baseline-preflight-check", Args: ``, Reason: readSetup},
	{Target: "setup-audit-evidence-vault-check", Claude: None, Entry: "audit-vault-check", Args: ` -usecase "$(SETUP_AUDIT_ROOT)"`, Reason: readSetup},
	{Target: "setup-audit-evidence-describe-key-check", Claude: None, Entry: "audit-describe-key-check", Args: ``, Reason: readSetup},
	{Target: "setup-audit-evidence-writer-check", Claude: None, Entry: "audit-writer-check", Args: ` -usecase "$(SETUP_AUDIT_ROOT)" -since "$$SETUP_SINCE"`, Reason: readSetup},
	{Target: "setup-audit-evidence-config-replication-retry-check", Claude: None, Entry: "audit-config-replication-retry-check", Args: ``, Reason: readSetup},
	{Target: "setup-audit-evidence-guardduty-replication-retry-check", Claude: None, Entry: "audit-guardduty-replication-retry-check", Args: ``, Reason: readSetup},
	{Target: "setup-audit-evidence-guardduty-replication-backfill-check", Claude: None, Entry: "audit-guardduty-replication-backfill-check", Args: ` -usecase "$(SETUP_AUDIT_ROOT)"`, Reason: readSetup},
	{Target: "setup-audit-evidence-guardduty-retire-drain-check", Claude: None, Entry: "audit-guardduty-retire-drain-check", Args: ` -usecase "$(SETUP_AUDIT_ROOT)" -env "$$SETUP_ENV"`, Reason: readSetup},
	{Target: "setup-audit-evidence-guardduty-retire-removal-check", Claude: None, Entry: "audit-guardduty-retire-removal-check", Args: ` -usecase "$(SETUP_AUDIT_ROOT)" -env "$$SETUP_ENV"`, Reason: readSetup},
	{Target: "setup-dns-zone-delegation-values", Claude: None, Entry: "dns-delegation-values", Args: `$(if $(filter 1,$(IDS)), -ids)`, Reason: readSetup},
	{Target: "setup-dns-zone-signing-check", Claude: None, Entry: "dns-signing-check", Args: ``, Reason: readSetup},
	{Target: "setup-finops-preflight-check", Claude: None, Entry: "finops-preflight-check", Args: ``, Reason: readSetup},
	{Target: "setup-ops-ledger-stage2-check", Claude: None, Entry: "ops-ledger-stage2-check", Args: `-usecase "$(SETUP_OPS_LEDGER_ROOT)"`, Reason: readSetup},
	{Target: "setup-ops-notification-chatbot-role-check", Claude: None, Entry: "ops-chatbot-role-check", Args: ``, Reason: readSetup},
	{Target: "setup-ops-notification-workspace-check", Claude: None, Entry: "ops-workspace-check", Args: `-usecase "$(SETUP_OPS_USECASE)"`, Reason: readSetup},
	{Target: "setup-ops-notification-subscriptions-check", Claude: None, Entry: "ops-subscriptions-check", Args: `-usecase "$(SETUP_OPS_USECASE)"`, Reason: readSetup},
	{Target: "setup-organization-baseline-member-emails-check", Claude: None, Entry: "member-emails-check", Args: `-usecase "$(SETUP_USECASE)"`, Reason: readSetup},
	{Target: "setup-organization-baseline-account-quota-check", Claude: None, Entry: "account-quota-check", Args: `-usecase "$(SETUP_USECASE)"`, Reason: readSetup},
	{Target: "setup-organization-baseline-member-accounts-check", Claude: None, Entry: "member-accounts-check", Args: `-usecase "$(SETUP_USECASE)"$(if $(filter 1,$(IDS)), -ids)`, Reason: readSetup},
	{Target: "setup-organization-baseline-stacksets-access-check", Claude: None, Entry: "stacksets-access-check", Args: ``, Reason: readSetup},
	{Target: "setup-organization-baseline-stack-instances-check", Claude: None, Entry: "stack-instances-check", Args: `-usecase "$(SETUP_USECASE)"`, Reason: readSetup},
	{Target: "setup-organization-baseline-service-access-check", Claude: None, Entry: "service-access-check", Args: ``, Reason: readSetup},
	{Target: "setup-organization-baseline-ram-sharing-check", Claude: None, Entry: "ram-sharing-check", Args: ``, Reason: readSetup},
	{Target: "setup-organization-baseline-delegated-admin-check", Claude: None, Entry: "delegated-admin-check", Args: `-usecase "$(SETUP_USECASE)"`, Reason: readSetup},
	{Target: "setup-organization-baseline-inspector-preflight-check", Claude: None, Entry: "inspector-preflight-check", Args: `-usecase "$(SETUP_USECASE)"`, Reason: readSetup},
	{Target: "setup-organization-baseline-inspector-status", Claude: None, Entry: "inspector-status", Args: `-usecase "$(SETUP_USECASE)" -org-profile "$$SETUP_ORG_PROFILE"`, Reason: readSetup},
	{Target: "setup-organization-baseline-inspector-member-status", Claude: None, Entry: "inspector-member-status", Args: `-usecase "$(SETUP_USECASE)" -env "$$SETUP_MEMBER_ENV"`, Reason: readSetup},
	{Target: "setup-organization-baseline-inspector-check", Claude: None, Entry: "inspector-check", Args: `-usecase "$(SETUP_USECASE)" -org-profile "$$SETUP_ORG_PROFILE"`, Reason: readSetup},
	{Target: "setup-organization-baseline-guardduty-check", Claude: None, Entry: "guardduty-check", Args: `-usecase "$(SETUP_USECASE)"`, Reason: readSetup},
	{Target: "setup-organization-baseline-guardduty-member-check", Claude: None, Entry: "guardduty-member-check", Args: `-usecase "$(SETUP_USECASE)" -env "$$SETUP_MEMBER_ENV"`, Reason: readSetup},
	{Target: "setup-organization-baseline-organization-check", Claude: None, Entry: "organization-check", Args: `-usecase "$(SETUP_USECASE)"`, Reason: readSetup},
	{Target: "setup-organization-baseline-identity-center-check", Claude: None, Entry: "identity-center-check", Args: ``, Reason: readSetup},
	{Target: "setup-organization-baseline-identity-center-user-check", Claude: None, Entry: "identity-center-user-check", Args: `-usecase "$(SETUP_USECASE)" -user "$$SETUP_IDC_USER"`, Reason: readSetup},
	{Target: "setup-organization-baseline-break-glass-check", Claude: None, Entry: "break-glass-check", Args: `-usecase "$(SETUP_USECASE)"`, Reason: readSetup},
	{Target: "setup-organization-baseline-break-glass-usage-check", Claude: None, Entry: "break-glass-usage-check", Args: `-usecase "$(SETUP_USECASE)"`, Reason: readSetup},
	{Target: "setup-organization-baseline-ec2-report-check", Claude: None, Entry: "ec2-report-check", Args: `-usecase "$(SETUP_USECASE)" -env "$$SETUP_MEMBER_ENV" -ou "$$SETUP_OU" -report-id "$$SETUP_REPORT_ID"$(if $(filter 1,$(IDS)), -ids)`, Reason: readSetup},
	{Target: "setup-organization-baseline-ec2-impact", Claude: None, Entry: "ec2-impact", Args: `-usecase "$(SETUP_USECASE)" -env "$$SETUP_MEMBER_ENV" -org-profile "$$SETUP_ORG_PROFILE"$(if $(filter 1,$(IDS)), -ids)`, Reason: readSetup},
	{Target: "setup-organization-baseline-ec2-defaults-check", Claude: None, Entry: "ec2-defaults-check", Args: `-usecase "$(SETUP_USECASE)" -env "$$SETUP_MEMBER_ENV" -org-profile "$$SETUP_ORG_PROFILE"`, Reason: readSetup},
	{Target: "setup-organization-baseline-output-read-check", Claude: None, Entry: "output-read-check", Args: `-usecase "$(SETUP_USECASE)" -env "$$SETUP_MEMBER_ENV" -deny-profiles "$$SETUP_DENY_PROFILES"`, Reason: readSetup},
	{Target: "setup-security-tooling-notification-check", Claude: None, Entry: "sectool-notification-check", Args: ``, Reason: readSetup},
	{Target: "setup-security-tooling-aggregator-check", Claude: None, Entry: "sectool-aggregator-check", Args: ``, Reason: readSetup},
	{Target: "setup-security-tooling-export-check", Claude: None, Entry: "sectool-export-check", Args: ``, Reason: readSetup},
	{Target: "setup-security-tooling-macie-check", Claude: None, Entry: "sectool-macie-check", Args: ``, Reason: readSetup},
	{Target: "setup-security-tooling-access-analyzer-check", Claude: None, Entry: "sectool-access-analyzer-check", Args: ``, Reason: readSetup},
	{Target: "setup-security-tooling-retired-regions-check", Claude: None, Entry: "sectool-retired-regions-check", Args: ``, Reason: readSetup},
	{Target: "setup-service-handoff-check", Claude: None, Entry: "service-handoff-check", Args: `-since "$$SETUP_SINCE"`, Reason: readSetup + "。gh は secret list だけを起動する（servicehandoff.go の checkServiceHandoff）"},
	{Target: "setup-state-backend-output-key-versions", Claude: None, Entry: "state-backend-output-key-versions", Args: `$(call SETUP_STATE_BACKEND_FLAG,REQUIRE_SWITCHED)$(if $(call literal_value,REQUIRE_SWITCHED),-require-switched)`, Reason: readSetup},
	{
		Target: targetBootstrapCheckAccount, Claude: None, Program: "aws/bootstrap-check", Pre: bootstrapPre, Sub: "account",
		Args: ` -project $(TF_LOCAL_PROJECT) -region "$$region" -tf-base "$(TF_BASE)"`, Reason: readBootstrapCheck,
	},
	{
		Target: targetBootstrapVerify, Claude: None, Program: "aws/bootstrap-check", Pre: hostPre, Sub: "verify",
		Args:   ` -stage "$(STAGE)" -project $(TF_LOCAL_PROJECT) -region "$$region"$(if $(BOOTSTRAP_EXECUTOR), -executor "$(BOOTSTRAP_EXECUTOR)")$(if $(POLICY_SOURCE), -policy-source "$(POLICY_SOURCE)")$(if $(filter reference,$(POLICY_SOURCE)), -reference-dir "$(TF_POLICY_INPUT)/run")`,
		Reason: readBootstrapCheck,
	},
	{
		Target: targetCITrail, Claude: None, Program: "release/ci-trail", Pre: hostPre,
		Args:   ` -run "$(RUN)" -attempt "$(ATTEMPT)" -root-region "$$region" -regions-file "$(TF_BASE)/modules/default-regions/outputs.tf"$(if $(SINCE), -since "$(SINCE)")$(if $(MEMBER_PROFILE), -member-profile "$(MEMBER_PROFILE)")$(if $(filter 1,$(RAW)), -raw)`,
		Reason: readCITrail,
	},

	// 書き込み（ask）と、読み取りと確かめないまま規則なしにした入口（Claude が None で Reason だけを持つ行）。
	{Target: "setup-account-baseline-default-vpc-check", Claude: None, Reason: "削除の入口と同じ道具を -apply 無しで呼び、既定の VPC と依存を読む"},
	{Target: "setup-account-baseline-default-vpc-delete", Claude: None, Confirm: true, Entry: "account-baseline-default-vpc", Args: ` -apply,/identity`, Reason: confirmOnTerminal},
	{Target: "setup-account-baseline-security-contact", Claude: None, Confirm: true, Entry: "account-baseline-security-contact", Args: ``, Reason: confirmOnTerminal},
	{Target: "setup-audit-evidence-config-replication-retry", Claude: None, Confirm: true, Entry: "audit-config-replication-retry", Args: ``, Reason: confirmOnTerminal},
	{Target: "setup-audit-evidence-guardduty-replication-backfill", Claude: None, Confirm: true, Entry: "audit-guardduty-replication-backfill", Args: ` -usecase "$(SETUP_AUDIT_ROOT)"`, Reason: confirmOnTerminal},
	{Target: "setup-audit-evidence-guardduty-replication-retry", Claude: None, Confirm: true, Entry: "audit-guardduty-replication-retry", Args: ` -usecase "$(SETUP_AUDIT_ROOT)"`, Reason: confirmOnTerminal},
	{Target: "setup-aws-login", Claude: None, Reason: "手元の SSO の session を作るだけで、実環境とリポジトリを変えない"},
	{Target: "setup-bootstrap-admin-identity-init", Claude: Ask},
	{Target: "setup-bootstrap-admin-identity-plan", Claude: None, Reason: "lock を取らずに plan し、出力を tmp/plan/ に残す。prerequisite の setup-bootstrap-admin-identity-init が ask なので、判定は ask になる"},
	{Target: "setup-bootstrap-anomaly-tag", Claude: None, Confirm: true, Entry: "bootstrap-anomaly-tag", Args: ``, Reason: confirmOnTerminal},
	{Target: "setup-bootstrap-contacts", Claude: None, Confirm: true, Entry: "bootstrap-contacts", Args: ``, Reason: confirmOnTerminal},
	{Target: "setup-bootstrap-env-secrets", Claude: None, Confirm: true, Entry: "bootstrap-env-secrets", Args: `-environments "$$SETUP_ENVIRONMENTS" -repo "$$SETUP_REPO"$(if $(REPLACE),$(if $(filter 1,$(REPLACE)), -replace,$(error REPLACE は 1 のときだけ効きます)))`, Reason: confirmOnTerminal},
	{Target: "setup-branch-protection-apply", Claude: Ask},
	{Target: "setup-deploy-branch-create", Claude: Ask},
	{Target: "setup-dns-zone-ksk-activate", Claude: None, Confirm: true, Entry: "dns-ksk-activate", Args: ``, Reason: confirmOnTerminal},
	{Target: "setup-dns-zone-registrar-ds", Claude: None, Confirm: true, Entry: "dns-registrar-ds", Args: ``, Reason: confirmOnTerminal},
	{Target: "setup-dns-zone-registrar-ns", Claude: None, Confirm: true, Entry: "dns-registrar-ns", Args: ``, Reason: confirmOnTerminal},
	{Target: "setup-environments-apply", Claude: Ask},
	{Target: "setup-gh-login", Claude: None, Reason: "手元の gh の認証を作るだけで、実環境とリポジトリを変えない"},
	{Target: targetHostToolsInstall, Claude: Ask},
	{Target: "setup-labels-create", Claude: None, Reason: "宣言どおりのラベルを足すだけで、消さない。足したラベルは宣言から作り直せる"},
	{Target: "setup-labels-delete-all", Claude: Ask},
	{Target: "setup-ops-ledger-env-secrets", Claude: None, Confirm: true, Entry: "ops-ledger-env-secrets", Args: `-environments "$$SETUP_ENVIRONMENTS" -repo "$$SETUP_REPO"$(if $(REPLACE),$(if $(filter 1,$(REPLACE)), -replace,$(error REPLACE は 1 のときだけ効きます)))`, Reason: confirmOnTerminal},
	{Target: "setup-ops-notification-resubscribe", Claude: None, Confirm: true, Entry: "ops-resubscribe", Args: `-usecase "$(SETUP_OPS_USECASE)"`, Reason: confirmOnTerminal},
	{Target: "setup-ops-notification-us-east-1-retire", Claude: Ask},
	{Target: "setup-organization-baseline-account-ids-restore", Claude: None, Confirm: true, Entry: "account-ids-restore", Args: `-usecase "$(SETUP_USECASE)"$(if $(filter 1,$(IDS)), -ids)`, Reason: confirmOnTerminal},
	{Target: "setup-organization-baseline-break-glass-login", Claude: None, Confirm: true, Entry: "break-glass-login", Args: `-usecase "$(SETUP_USECASE)"`, Reason: confirmOnTerminal},
	{Target: "setup-organization-baseline-ec2-report", Claude: None, Reason: "account status report を始める。S3 へ report を書くが、資源の設定は変えない"},
	{Target: "setup-organization-baseline-ec2-report-cancel", Claude: None, Reason: "走っている report を止める。資源の設定は変えない"},
	{Target: "setup-organization-baseline-identity-center-principals", Claude: None, Confirm: true, Entry: "identity-center-principals", Args: `-users "$$SETUP_IDC_USERS" -groups "$$SETUP_IDC_GROUPS"`, Reason: confirmOnTerminal},
	{Target: "setup-organization-baseline-member-email-update", Claude: None, Confirm: true, Entry: "member-email-update", Args: `-usecase "$(SETUP_USECASE)" -env "$$SETUP_MEMBER_ENV"`, Reason: confirmOnTerminal},
	{Target: "setup-organization-baseline-member-emails", Claude: None, Confirm: true, Entry: "member-emails", Args: `-usecase "$(SETUP_USECASE)"`, Reason: confirmOnTerminal},
	{Target: "setup-organization-baseline-member-env-secrets", Claude: None, Confirm: true, Entry: "member-env-secrets", Args: `-environments "$$SETUP_ENVIRONMENTS" -repo "$$SETUP_REPO"$(if $(REPLACE),$(if $(filter 1,$(REPLACE)), -replace,$(error REPLACE は 1 のときだけ効きます)))`, Reason: confirmOnTerminal},
	{Target: "setup-organization-baseline-ram-sharing", Claude: None, Confirm: true, Entry: "ram-sharing", Args: ``, Reason: confirmOnTerminal},
	{Target: "setup-organization-baseline-service-access", Claude: None, Confirm: true, Entry: "service-access", Args: ``, Reason: confirmOnTerminal},
	{Target: "setup-organization-baseline-stack-instance-region-probe", Claude: None, Confirm: true, Entry: "stack-instance-region-probe", Args: `-usecase "$(SETUP_USECASE)"`, Reason: confirmOnTerminal},
	{Target: "setup-organization-baseline-stacksets-access", Claude: None, Confirm: true, Entry: "stacksets-access", Args: ``, Reason: confirmOnTerminal},
	{Target: "setup-remove-all", Claude: None, Reason: "作業ツリーの中の変更（AGENTS.md とスキルの区分の行、取り除く道具、生成物を含む）だけで、git で戻せる"}, // remover:line
	{Target: "setup-remove-licensed", Claude: None, Reason: "作業ツリーの中の変更（費用の掛かる道具の区分の行と生成物を含む）だけで、git で戻せる"},         // remover:line
	{Target: "setup-remove-samples", Claude: None, Reason: "作業ツリーの中の変更（AGENTS.md とスキルのサンプルの行、生成物を含む）だけで、git で戻せる"},  // remover:line
	{Target: "setup-repo", Claude: Ask},
	{Target: "setup-ruleset-delete-undeclared", Claude: Ask},
	{Target: "setup-security-tooling-alarm-notify", Claude: None, Confirm: true, Entry: "sectool-alarm-notify", Args: ` -kind "$$SETUP_KIND"`, Reason: confirmOnTerminal},
	{Target: "setup-security-tooling-dlq-read", Claude: None, Reason: "dead-letter queue の message を受け取って出す。受け取った message は見えない時間の後に戻り、消さない"},
	{Target: "setup-security-tooling-macie-members", Claude: None, Confirm: true, Entry: "sectool-macie-members", Args: ` -org-profile "$$SETUP_ORG_PROFILE"`, Reason: confirmOnTerminal},
	{Target: "setup-security-tooling-retired-regions-disable", Claude: None, Confirm: true, Entry: "sectool-retired-regions-disable", Args: ``, Reason: confirmOnTerminal},
	{Target: "setup-security-tooling-sample-findings", Claude: None, Confirm: true, Entry: "sectool-sample-findings", Args: ``, Reason: confirmOnTerminal},
	{Target: "setup-service-handoff-set", Claude: None, Confirm: true, Entry: "service-handoff-set", Args: ``, Reason: confirmOnTerminal},
	{Target: targetSSOLogin, Claude: None, Reason: "手元の SSO の session を作るだけで、実環境とリポジトリを変えない"},
	{Target: "setup-state-backend-output-key-retire", Claude: None, Confirm: true, Entry: "state-backend-output-key-retire", Args: `-read-profiles "$$SETUP_READ_PROFILES" -evidence "$$SETUP_EVIDENCE"$(call SETUP_STATE_BACKEND_FLAG,APPLY)$(if $(call literal_value,APPLY), -apply)`, Reason: confirmOnTerminal},
	{Target: "setup-vulnerability-reporting-apply", Claude: Ask},
	{Target: targetWorkflowsEnable, Claude: Ask},
	{Target: "tag-line-resume", Claude: Ask},
	{Target: "tag-major", Claude: Ask},
	{Target: "tag-minor", Claude: Ask},
	{Target: "tag-patch", Claude: Ask},
	{Target: "tag-resume", Claude: Ask},
	{Target: "tag-version", Claude: Ask},
	{Target: "branch-major", Claude: Ask},
	{Target: "branch-minor", Claude: Ask},
	{Target: "branch-patch", Claude: Ask},
	{Target: "hotfix-patch", Claude: Ask},
	{Target: "apply-revert", Claude: Ask},
	{Target: "ci-revert-push", Claude: Ask},
	{Target: "ops-migrate-local-plan", Claude: Ask},
	{Target: "ops-migrate-local-outside-request", Claude: Ask},

	// deny。
	{Target: "ops-migrate-local-apply", Claude: Deny, Reason: "実環境へ manifest を実行する（AGENTS.md トリップワイヤ 8）"},
}

// renamedTargets は、setup- へ改名する前の名前から今の名前への対。生成物には今の名前だけを出し、改名の前の宣言を持つ
// 木を読む guard だけが、旧名を今の名前と同じ判定として知る。
var renamedTargets = map[string]string{
	"gh-login":                      "setup-gh-login",
	"create-default-labels":         "setup-labels-create",
	"delete-all-labels":             "setup-labels-delete-all",
	"apply-branch-protection":       "setup-branch-protection-apply",
	"apply-environments":            "setup-environments-apply",
	"apply-vulnerability-reporting": "setup-vulnerability-reporting-apply",
	"create-deploy-branch":          "setup-deploy-branch-create",
	"delete-undeclared-ruleset":     "setup-ruleset-delete-undeclared",
	"enable-workflows":              targetWorkflowsEnable,
	"host-tools-install":            targetHostToolsInstall,
	"aws-login":                     "setup-aws-login",
	"init-admin-identity":           "setup-bootstrap-admin-identity-init",
	"plan-admin-identity":           "setup-bootstrap-admin-identity-plan",
	"bootstrap-check-account":       targetBootstrapCheckAccount,
	"sso-login":                     targetSSOLogin,
	"bootstrap-verify":              targetBootstrapVerify,
}

// makePrefixes は、接頭辞の分類。makeRules に名指した target には当てない。
var makePrefixes = []MakePrefix{
	{Prefix: "ci-apply-", Claude: Deny, Reason: "実環境へ apply する（AGENTS.md トリップワイヤ 8）"},
	{Prefix: "ci-opsapply-", Claude: Deny, Reason: "実環境へ manifest を実行する（AGENTS.md トリップワイヤ 8）"},
	{Prefix: "ci-reimport-", Claude: Ask, Reason: "state の taint を外し、回復の対象を取り込む"},
	{Prefix: "ci-unlock-", Claude: Ask, Reason: "state の lock を外す"},
	{Prefix: "ci-hold-", Claude: Ask, Reason: "state に lock を取り、外さずに残す"},
}

// unmaskVars は、伏せた出力を伏せずに出す代入。recipe と同じく、値の語に 1 が在れば deny にする（ci-trail の -raw、
// 12桁の ID を伏せない -ids）。target は makeRules に名指したもので、通常の判定（読み取り・書き込み）と独立に効く。
var unmaskVars = map[string][]string{
	targetCITrail:                                       {"RAW"},
	"setup-dns-zone-delegation-values":                  {"IDS"},
	"setup-organization-baseline-member-accounts-check": {"IDS"},
	"setup-organization-baseline-ec2-report-check":      {"IDS"},
	"setup-organization-baseline-ec2-impact":            {"IDS"},
	"setup-organization-baseline-account-ids-restore":   {"IDS"},
	"setup-organization-baseline-ec2-report":            {"IDS"},
	"setup-organization-baseline-ec2-report-cancel":     {"IDS"},
}

// MakeRules は、make の入口の名指しの分類の写しを返します。
func MakeRules() []MakeRule { return append([]MakeRule(nil), makeRules...) }

// UnmaskVars は、伏せを外す代入の名指しを返します。
func UnmaskVars() map[string][]string {
	out := make(map[string][]string, len(unmaskVars))
	for k, v := range unmaskVars {
		out[k] = append([]string(nil), v...)
	}

	return out
}

// MakeVerdict は、1つの make target への Claude の判定。Unmask は、値に 1 を持てば deny になる代入の名前で、
// prerequisite を辿って届く target のものを含む。Claude が None でも、Unmask を持てば判定の表に載る。
type MakeVerdict struct {
	Claude Verdict
	Unmask []string
}

// MakeVerdicts は、make target ごとの Claude の判定を返します。deny か ask か、伏せを外す代入を持つ target だけを持つ。
//
// target の直の判定は、rules の名指し、prefixes の接頭辞の順に最初に当たるもので、
// どれにも当たらなければ規則なし。その後に prerequisite を辿って強い方を伝播する。rules の target が宣言に無ければ
// ErrUnknownName、classifiedPrefixes の target が rules に無ければ ErrUnclassified、行の形が誤りなら ErrTable、
// 読み取りの recipe が合わなければ ErrReadRecipe。unmask の target は rules で読み取りに分類したものに限る。
func MakeVerdicts(m MakeInfo, recipes map[string][]string, rules []MakeRule, unmask map[string][]string) (map[string]MakeVerdict, error) {
	return makeVerdicts(m, recipes, rules, unmask, true)
}

// GuardMakeVerdicts は、コマンドが走る木の make の宣言から、guard が使う判定を返します。
//
// その木に規則の無い名前（名指しの分類・旧名・伏せを外す代入は、宣言も明示の規則も無いもの）は外し、recipe が名指しと合わない読み取りと分類の無い classifiedPrefixes の target は規則なしに
// する。伏せを外す代入は通常の判定と独立に、宣言した target すべてに残す。改名の前の名前（renamedTargets）は今の名前と
// 同じ判定にする。表に無いゴールは UnlistedVerdict が判定する。
func GuardMakeVerdicts(m MakeInfo, recipes map[string][]string) (map[string]MakeVerdict, error) {
	var rules []MakeRule
	for _, r := range makeRules {
		if !m.Has(r.Target) {
			continue
		}
		if r.Claude == None && r.recipe() && checkReadRecipe(r, recipes[r.Target]) != nil {
			r = MakeRule{Target: r.Target, Claude: None, Reason: r.Reason}
		}
		rules = append(rules, r)
	}
	for old, current := range renamedTargets {
		if m.Has(old) {
			rules = append(rules, MakeRule{Target: old, Claude: ruleVerdict(current), Reason: "改名の前の名前"})
		}
	}
	unmask := map[string][]string{}
	for t, vars := range unmaskVars {
		if m.Has(t) {
			unmask[t] = vars
		}
	}

	return makeVerdicts(m, recipes, rules, unmask, false)
}

// Has は、name が宣言した target か、規則の target（宣言の無い規則・パターン規則を当てた名前を含む）かを返します。
func (m MakeInfo) Has(name string) bool {
	if _, ok := m.prereqs[name]; ok {
		return true
	}
	for _, t := range m.targets {
		if t.name == name {
			return true
		}
	}

	return false
}

// declared は、宣言した target の名前の集合を返します。
func (m MakeInfo) declared() map[string]bool {
	out := make(map[string]bool, len(m.targets))
	for _, t := range m.targets {
		out[t.name] = true
	}

	return out
}

// validateMakeRules は、名指しの分類と接頭辞の分類の形を確かめます。target・接頭辞が空でなく一意、判定は None・Ask・
// Deny、None と Deny の行は理由を持ち、入口は読み取りの行（Entry か Program を持つ None の行）だけが持ち、Entry と
// Program を両方は持たない。
// 誤りは ErrTable。
func validateMakeRules(rules []MakeRule, prefixes []MakePrefix) error {
	seen := map[string]bool{}
	for _, r := range rules {
		if seen[r.Target] {
			return xerrors.Wrapf(ErrTable, "%s: make の分類の重複", r.Target)
		}
		if err := validateMakeRule(r); err != nil {
			return err
		}
		seen[r.Target] = true
	}

	return validateMakePrefixes(prefixes)
}

// validateMakeRule は、名指しの分類の1行の形を確かめます。誤りは ErrTable。
func validateMakeRule(r MakeRule) error {
	switch {
	case r.Target == "":
		return xerrors.Wrap(ErrTable, "target の無い make の分類")
	case r.Claude != None && r.Claude != Ask && r.Claude != Deny:
		return xerrors.Wrapf(ErrTable, "%s: 知らない make の分類 %q", r.Target, r.Claude)
	case r.Claude != Ask && r.Reason == "":
		return xerrors.Wrapf(ErrTable, "%s: 読み取りと deny の分類は根拠を持つ", r.Target)
	case (r.Claude != None || !r.recipe()) && (r.Entry != "" || r.Program != "" || r.Pre != "" || r.Sub != "" || r.Args != ""):
		return xerrors.Wrapf(ErrTable, "%s: 入口は読み取りと Confirm の行だけが持つ", r.Target)
	case r.Confirm && (r.Claude != None || r.Entry == "" || r.Reason != confirmOnTerminal):
		return xerrors.Wrapf(ErrTable, "%s: Confirm の行は規則なしで、入口を名指し、端末の確認の根拠を持つ", r.Target)
	case r.Entry != "" && r.Program != "":
		return xerrors.Wrapf(ErrTable, "%s: 読み取りの分類は Entry か Program の片方だけを持つ", r.Target)
	case r.Entry != "" && (r.Pre != "" || r.Sub != ""):
		return xerrors.Wrapf(ErrTable, "%s: Pre と Sub は Program の行だけが持つ", r.Target)
	}

	return nil
}

// validateMakePrefixes は、接頭辞の分類の形を確かめます。接頭辞が空でなく一意で、判定は Ask か Deny、理由を持つ。誤りは
// ErrTable。
func validateMakePrefixes(prefixes []MakePrefix) error {
	seen := map[string]bool{}
	for _, p := range prefixes {
		switch {
		case p.Prefix == "":
			return xerrors.Wrap(ErrTable, "空の接頭辞")
		case seen[p.Prefix]:
			return xerrors.Wrapf(ErrTable, "%s: 接頭辞の重複", p.Prefix)
		case p.Claude != Ask && p.Claude != Deny:
			return xerrors.Wrapf(ErrTable, "%s: 接頭辞の分類は Ask か Deny", p.Prefix)
		case p.Reason == "":
			return xerrors.Wrapf(ErrTable, "%s: 接頭辞の分類に理由が無い", p.Prefix)
		}
		seen[p.Prefix] = true
	}

	return nil
}

// checkClassified は、classifiedPrefixes の名前を持つ規則（宣言の無い明示の規則を含む）がすべて名指しの分類を持ち、
// classifiedPrefixes と makePrefixes の名前に当たりうるパターン規則が無いかを確かめます。どちらかを欠けば
// ErrUnclassified —— パターン規則が作る名前は、具体名が宣言に現れないかぎり判定の表に載らない。
func checkClassified(m MakeInfo, byName map[string]MakeRule) error {
	var missing []string
	for _, name := range m.ruleNames() {
		if _, ok := byName[name]; ok {
			continue
		}
		for _, p := range classifiedPrefixes {
			if strings.HasPrefix(name, p) {
				missing = append(missing, name)
			}
		}
	}
	for _, pat := range m.patterns {
		if overlapsClassified(pat) {
			missing = append(missing, pat+"（パターン規則）")
		}
	}
	if len(missing) > 0 {
		return xerrors.Wrap(ErrUnclassified, strings.Join(missing, "、"))
	}

	return nil
}

// ruleNames は、宣言した target と規則の target（宣言の無い明示の規則・パターン規則を当てた名前を含む）の名前を、重複を
// 除いて昇順で返します。
func (m MakeInfo) ruleNames() []string {
	set := map[string]bool{}
	for _, t := range m.targets {
		set[t.name] = true
	}
	for name := range m.prereqs {
		set[name] = true
	}
	names := make([]string, 0, len(set))
	for name := range set {
		names = append(names, name)
	}
	sort.Strings(names)

	return names
}

// overlapsClassified は、パターン規則の target pattern が、classifiedPrefixes か makePrefixes の接頭辞で始まる名前に
// 当たりうるかを返します。`%` の前の字面がその接頭辞で始まるか、その接頭辞の頭（空を含む）であれば当たりうる。
func overlapsClassified(pattern string) bool {
	head, _, _ := strings.Cut(pattern, "%")
	prefixes := append([]string(nil), classifiedPrefixes...)
	for _, p := range makePrefixes {
		prefixes = append(prefixes, p.Prefix)
	}
	for _, p := range prefixes {
		if strings.HasPrefix(head, p) || strings.HasPrefix(p, head) {
			return true
		}
	}

	return false
}

// UnlistedVerdict は、木の判定の表に無いゴール（パターン規則が作る名前など）の Claude の判定を返します。改名の前の
// 名前は今の名前の判定、ほかは名前だけで claudeDirect に当てる。
func UnlistedVerdict(name string) Verdict {
	if current, ok := renamedTargets[name]; ok {
		return ruleVerdict(current)
	}

	return claudeDirect(name, nil)
}

// ruleVerdict は、名前 name の target の、名指しの分類と接頭辞の分類から決まる Claude の判定を返します。
func ruleVerdict(name string) Verdict {
	for _, r := range makeRules {
		if r.Target == name {
			return r.Claude
		}
	}

	return claudeDirect(name, nil)
}

// claudeDirect は、target の直の Claude の判定を返します。rules の名指し、makePrefixes の接頭辞の順に最初に当たるもので、
// どちらにも当たらなければ規則なし。Codex の禁止の分類は Claude の判定に使わない（scripts/README.md の agent-rules/）。
func claudeDirect(name string, rules map[string]MakeRule) Verdict {
	if r, ok := rules[name]; ok {
		return r.Claude
	}
	for _, p := range makePrefixes {
		if strings.HasPrefix(name, p.Prefix) {
			return p.Claude
		}
	}

	return None
}

// recipe は、行が入口（Entry か Program）を名指し、recipe を照らす行かを返します。
func (r MakeRule) recipe() bool { return r.Entry != "" || r.Program != "" }

// read は、行が読み取りの行（入口を名指し、Confirm でない規則なしの行）かを返します。
func (r MakeRule) read() bool { return r.recipe() && !r.Confirm }

// makeVerdicts は MakeVerdicts の本体。strict が false なら（guard）、宣言に無い rules の target と、分類の無い
// classifiedPrefixes の target を誤りにしない。
func makeVerdicts(m MakeInfo, recipes map[string][]string, rules []MakeRule, unmask map[string][]string, strict bool) (map[string]MakeVerdict, error) {
	if err := validateMakeRules(rules, makePrefixes); err != nil {
		return nil, err
	}
	byName, err := indexRules(m, recipes, rules, strict)
	if err != nil {
		return nil, err
	}
	if strict {
		if err := checkClassified(m, byName); err != nil {
			return nil, err
		}
	}
	reach, err := unmaskSeeds(m, unmask, strict)
	if err != nil {
		return nil, err
	}
	propagateUnmask(reach, m.prereqs)

	return verdictTable(propagate(directVerdicts(m, byName), m.prereqs), reach), nil
}

// indexRules は、名指しの分類を、木に規則の在る target ごとに引けるようにします。読み取りの分類は recipe を照らす。
// strict なら、宣言に無い分類の target は ErrUnknownName。
func indexRules(m MakeInfo, recipes map[string][]string, rules []MakeRule, strict bool) (map[string]MakeRule, error) {
	declared := m.declared()
	byName := map[string]MakeRule{}
	for _, r := range rules {
		if strict && !declared[r.Target] {
			return nil, xerrors.Wrap(ErrUnknownName, r.Target)
		}
		if !m.Has(r.Target) {
			continue
		}
		if r.Claude == None && r.recipe() {
			if err := checkReadRecipe(r, recipes[r.Target]); err != nil {
				return nil, err
			}
		}
		byName[r.Target] = r
	}

	return byName, nil
}

// directVerdicts は、宣言した target と規則の target ごとの、直の Claude の判定を返します。
func directVerdicts(m MakeInfo, byName map[string]MakeRule) map[string]Verdict {
	direct := map[string]Verdict{}
	for _, name := range m.ruleNames() {
		direct[name] = claudeDirect(name, byName)
	}

	return direct
}

// unmaskSeeds は、伏せを外す代入を、木に規則の在る target ごとの代入の名前の集合にします。strict なら、宣言に無い
// target は ErrUnknownName。
func unmaskSeeds(m MakeInfo, unmask map[string][]string, strict bool) (map[string]map[string]bool, error) {
	declared := m.declared()
	reach := map[string]map[string]bool{}
	for target, vars := range unmask {
		if strict && !declared[target] {
			return nil, xerrors.Wrap(ErrUnknownName, target)
		}
		if !m.Has(target) {
			continue
		}
		reach[target] = map[string]bool{}
		for _, v := range vars {
			reach[target][v] = true
		}
	}

	return reach, nil
}

// propagateUnmask は、伏せを外す代入を、prerequisite から親へ、変わらなくなるまで足します。
func propagateUnmask(reach map[string]map[string]bool, prereqs map[string][]string) {
	for changed := true; changed; {
		changed = false
		for name, ps := range prereqs {
			for _, p := range ps {
				changed = addUnmask(reach, name, reach[p]) || changed
			}
		}
	}
}

// addUnmask は、target name の伏せを外す代入に vars を足し、足したものが在ったかを返します。
func addUnmask(reach map[string]map[string]bool, name string, vars map[string]bool) bool {
	added := false
	for v := range vars {
		if reach[name] == nil {
			reach[name] = map[string]bool{}
		}
		if !reach[name][v] {
			reach[name][v] = true
			added = true
		}
	}

	return added
}

// verdictTable は、target ごとの判定と伏せを外す代入から、deny か ask か、伏せを外す代入を持つ target の判定の表を作ります。
func verdictTable(all map[string]Verdict, reach map[string]map[string]bool) map[string]MakeVerdict {
	out := map[string]MakeVerdict{}
	for name, v := range all {
		var vars []string
		for u := range reach[name] {
			vars = append(vars, u)
		}
		if v == None && len(vars) == 0 {
			continue
		}
		sort.Strings(vars)
		out[name] = MakeVerdict{Claude: v, Unmask: vars}
	}

	return out
}

// setupCallRe は、scripts/aws/setup の入口を呼ぶ recipe の1行。
var setupCallRe = regexp.MustCompile(`^\$\(call (SETUP[A-Z_]*_RUN),(.*)\)$`)

// checkReadRecipe は、読み取りの target の recipe が1行だけで、Entry の行は `$(call SETUP*_RUN,<入口>,<固定の引数>)` の
// 入口と固定の引数が名指しと等しいか、Program の行は Recipe と等しいかを確かめます。合わなければ ErrReadRecipe。
func checkReadRecipe(a MakeRule, lines []string) error {
	if len(lines) != 1 {
		return xerrors.Wrapf(ErrReadRecipe, "%s: recipe が1行でない（%d 行）", a.Target, len(lines))
	}
	if a.Program != "" {
		if strings.TrimSpace(lines[0]) != a.Recipe() {
			return xerrors.Wrapf(ErrReadRecipe, "%s: recipe が名指しの道具・下位コマンド・引数と違う", a.Target)
		}

		return nil
	}
	m := setupCallRe.FindStringSubmatch(strings.TrimSpace(lines[0]))
	if m == nil {
		return xerrors.Wrapf(ErrReadRecipe, "%s: recipe が SETUP*_RUN の呼び出しでない", a.Target)
	}
	args := splitCallArgs(m[2])
	entry, rest := args[0], strings.Join(args[1:], ",")
	if entry != a.Entry || rest != a.Args {
		return xerrors.Wrapf(ErrReadRecipe, "%s: 入口か固定の引数が名指しと違う", a.Target)
	}

	return nil
}

// splitCallArgs は、`$(call ...)` の引数の並びを、参照の外の `,` で分けます。
func splitCallArgs(s string) []string {
	var out []string
	for {
		i := scanTop(s, ",")
		if i < 0 {
			return append(out, s)
		}
		out = append(out, s[:i])
		s = s[i+1:]
	}
}
