package agentrules

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/makedecl"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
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
		"setup-workflows-enable":        "GitHub の workflow を有効にする（API への書き込み）",
		"setup-sso-login":               "実 AWS の資格情報を取る（setup-aws-login と同じ）",
		"setup-bootstrap-check-account": "実 AWS のアカウントを bootstrap の profile で読む",
		"setup-bootstrap-verify":        "実 AWS のアカウントを人が渡す profile で読む",
		"setup-host-tools-install":      "ホストへ道具を入れる（AGENTS.md の道具の導入）",
	}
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
	for _, st := range stmts {
		m := assignRe.FindStringSubmatch(strings.TrimLeft(st.Text, " "))
		if m != nil && m[1] == quietVar && !quietOverrideRe.MatchString(strings.TrimLeft(st.Text, " ")) {
			return "", xerrors.Wrapf(ErrNoQuiet, "%s:%d: %s は override で代入する（コマンドラインで置き換えると、入口の綴りが rules から外れる）", st.File, st.Line, quietVar)
		}
	}
	found := false
	for _, st := range stmts {
		text := strings.TrimSpace(stripComment(strings.TrimLeft(st.Text, " ")))
		if _, isDefine := makedecl.DefineName(text); text == "" || isDefine || directiveRe.MatchString(text) || assignRe.MatchString(text) {
			continue
		}
		names, _, ok, err := parseRule(text, vars)
		if err != nil || !ok {
			continue
		}
		for _, n := range names {
			switch {
			case n == def.value+"%":
				found = true
			case strings.HasPrefix(n, def.value), strings.Contains(n, "%") && strings.HasPrefix(def.value, strings.SplitN(n, "%", 2)[0]):
				return "", xerrors.Wrapf(ErrQuietName, "%s:%d: %s", st.File, st.Line, n)
			}
		}
	}
	if !found {
		return "", xerrors.Wrapf(ErrNoQuiet, "%s%% の規則がありません", def.value)
	}

	return def.value, nil
}

// patternRule は、`%` を含む target の規則。
type patternRule struct {
	target  string
	prereqs []string
}

// parseRule は、コメントと行頭の空白を除いた1行を規則として読み、target と prerequisite を返します。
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
	if len(names) == 0 {
		return nil, nil, false, xerrors.Wrap(errShape, "target の無い規則: "+text)
	}
	if specialTargets[names[0]] {
		return nil, nil, false, nil
	}
	deps := []string{}
	for _, p := range strings.Fields(right) {
		if p != "|" {
			deps = append(deps, p)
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
	type item struct {
		name string
		used []bool
	}
	var queue []item
	add := func(name string, used []bool) {
		queue = append(queue, item{name: name, used: used})
	}
	for _, t := range targets {
		add(t.name, make([]bool, len(patterns)))
	}
	for name, ps := range prereqs {
		add(name, make([]bool, len(patterns)))
		for _, p := range ps {
			add(p, make([]bool, len(patterns)))
		}
	}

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
			if _, ok := prereqs[it.name]; !ok {
				prereqs[it.name] = nil
			}
			for _, p := range pr.prereqs {
				dep := strings.Replace(p, "%", stem, 1)
				prereqs[it.name] = append(prereqs[it.name], dep)
				if derived++; derived > maxPatternNames {
					return xerrors.Wrap(errShape, "パターン規則の連鎖が収まらない")
				}
				add(dep, used)
			}
		}
	}

	return nil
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

	return MakeInfo{targets: targets, prereqs: prereqs, Prefix: prefix}, nil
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

// ErrAskRecipe は、ask の名指しの target の recipe が、名指しの入口と固定の引数に合わないこと。
var ErrAskRecipe = xerrors.New("ask に名指した target の recipe が名指しと合いません")

// AskTarget は、Claude で確かめてから走らせる make target の名指し。Entry は、recipe が呼ぶ scripts/setup の入口で、
// Args はその後ろの固定の引数（recipe に書いたままの字面）。Entry が空の名指しは scripts/setup を呼ばない target で、
// recipe と照らさない。
type AskTarget struct {
	Target string
	Entry  string
	Args   string
}

// askTargets は、ask の名指し。**名前の末尾では選ばない** —— 新しい確認の入口は、ここに足すまで deny である。
// scripts/setup の入口を呼ぶものは、その入口が書き込みを持たないこと（scripts/setup のテスト）と、recipe が名指しの
// 入口と固定の引数で入口を1行で呼ぶこと（MakeVerdicts）を照らす。
var askTargets = []AskTarget{
	{Target: "setup-account-baseline-preflight-check", Entry: "account-baseline-preflight-check", Args: ``},
	{Target: "setup-audit-evidence-vault-check", Entry: "audit-vault-check", Args: ` -usecase "$(SETUP_AUDIT_ROOT)"`},
	{Target: "setup-audit-evidence-describe-key-check", Entry: "audit-describe-key-check", Args: ``},
	{Target: "setup-audit-evidence-writer-check", Entry: "audit-writer-check", Args: ` -usecase "$(SETUP_AUDIT_ROOT)" -since "$$SETUP_SINCE"`},
	{Target: "setup-audit-evidence-config-replication-retry-check", Entry: "audit-config-replication-retry-check", Args: ``},
	{Target: "setup-audit-evidence-guardduty-replication-retry-check", Entry: "audit-guardduty-replication-retry-check", Args: ``},
	{Target: "setup-audit-evidence-guardduty-replication-backfill-check", Entry: "audit-guardduty-replication-backfill-check", Args: ` -usecase "$(SETUP_AUDIT_ROOT)"`},
	{Target: "setup-audit-evidence-guardduty-retire-drain-check", Entry: "audit-guardduty-retire-drain-check", Args: ` -usecase "$(SETUP_AUDIT_ROOT)" -env "$$SETUP_ENV"`},
	{Target: "setup-audit-evidence-guardduty-retire-removal-check", Entry: "audit-guardduty-retire-removal-check", Args: ` -usecase "$(SETUP_AUDIT_ROOT)" -env "$$SETUP_ENV"`},
	{Target: "setup-dns-zone-delegation-values", Entry: "dns-delegation-values", Args: `$(if $(filter 1,$(IDS)), -ids)`},
	{Target: "setup-dns-zone-signing-check", Entry: "dns-signing-check", Args: ``},
	{Target: "setup-finops-preflight-check", Entry: "finops-preflight-check", Args: ``},
	{Target: "setup-ops-ledger-stage2-check", Entry: "ops-ledger-stage2-check", Args: `-usecase "$(SETUP_OPS_LEDGER_ROOT)"`},
	{Target: "setup-ops-notification-chatbot-role-check", Entry: "ops-chatbot-role-check", Args: ``},
	{Target: "setup-ops-notification-workspace-check", Entry: "ops-workspace-check", Args: `-usecase "$(SETUP_OPS_USECASE)"`},
	{Target: "setup-ops-notification-subscriptions-check", Entry: "ops-subscriptions-check", Args: `-usecase "$(SETUP_OPS_USECASE)"`},
	{Target: "setup-organization-baseline-member-emails-check", Entry: "member-emails-check", Args: `-usecase "$(SETUP_USECASE)"`},
	{Target: "setup-organization-baseline-account-quota-check", Entry: "account-quota-check", Args: `-usecase "$(SETUP_USECASE)"`},
	{Target: "setup-organization-baseline-member-accounts-check", Entry: "member-accounts-check", Args: `-usecase "$(SETUP_USECASE)"$(if $(filter 1,$(IDS)), -ids)`},
	{Target: "setup-organization-baseline-stacksets-access-check", Entry: "stacksets-access-check", Args: ``},
	{Target: "setup-organization-baseline-stack-instances-check", Entry: "stack-instances-check", Args: `-usecase "$(SETUP_USECASE)"`},
	{Target: "setup-organization-baseline-service-access-check", Entry: "service-access-check", Args: ``},
	{Target: "setup-organization-baseline-ram-sharing-check", Entry: "ram-sharing-check", Args: ``},
	{Target: "setup-organization-baseline-delegated-admin-check", Entry: "delegated-admin-check", Args: `-usecase "$(SETUP_USECASE)"`},
	{Target: "setup-organization-baseline-inspector-preflight-check", Entry: "inspector-preflight-check", Args: `-usecase "$(SETUP_USECASE)"`},
	{Target: "setup-organization-baseline-inspector-status", Entry: "inspector-status", Args: `-usecase "$(SETUP_USECASE)" -org-profile "$$SETUP_ORG_PROFILE"`},
	{Target: "setup-organization-baseline-inspector-member-status", Entry: "inspector-member-status", Args: `-usecase "$(SETUP_USECASE)" -env "$$SETUP_MEMBER_ENV"`},
	{Target: "setup-organization-baseline-inspector-check", Entry: "inspector-check", Args: `-usecase "$(SETUP_USECASE)" -org-profile "$$SETUP_ORG_PROFILE"`},
	{Target: "setup-organization-baseline-guardduty-check", Entry: "guardduty-check", Args: `-usecase "$(SETUP_USECASE)"`},
	{Target: "setup-organization-baseline-guardduty-member-check", Entry: "guardduty-member-check", Args: `-usecase "$(SETUP_USECASE)" -env "$$SETUP_MEMBER_ENV"`},
	{Target: "setup-organization-baseline-organization-check", Entry: "organization-check", Args: `-usecase "$(SETUP_USECASE)"`},
	{Target: "setup-organization-baseline-identity-center-check", Entry: "identity-center-check", Args: ``},
	{Target: "setup-organization-baseline-identity-center-user-check", Entry: "identity-center-user-check", Args: `-usecase "$(SETUP_USECASE)" -user "$$SETUP_IDC_USER"`},
	{Target: "setup-organization-baseline-break-glass-check", Entry: "break-glass-check", Args: `-usecase "$(SETUP_USECASE)"`},
	{Target: "setup-organization-baseline-break-glass-usage-check", Entry: "break-glass-usage-check", Args: `-usecase "$(SETUP_USECASE)"`},
	{Target: "setup-organization-baseline-ec2-report-check", Entry: "ec2-report-check", Args: `-usecase "$(SETUP_USECASE)" -env "$$SETUP_MEMBER_ENV" -ou "$$SETUP_OU" -report-id "$$SETUP_REPORT_ID"$(if $(filter 1,$(IDS)), -ids)`},
	{Target: "setup-organization-baseline-ec2-impact", Entry: "ec2-impact", Args: `-usecase "$(SETUP_USECASE)" -env "$$SETUP_MEMBER_ENV" -org-profile "$$SETUP_ORG_PROFILE"$(if $(filter 1,$(IDS)), -ids)`},
	{Target: "setup-organization-baseline-ec2-defaults-check", Entry: "ec2-defaults-check", Args: `-usecase "$(SETUP_USECASE)" -env "$$SETUP_MEMBER_ENV" -org-profile "$$SETUP_ORG_PROFILE"`},
	{Target: "setup-organization-baseline-output-read-check", Entry: "output-read-check", Args: `-usecase "$(SETUP_USECASE)" -env "$$SETUP_MEMBER_ENV" -deny-profiles "$$SETUP_DENY_PROFILES"`},
	{Target: "setup-security-tooling-notification-check", Entry: "sectool-notification-check", Args: ``},
	{Target: "setup-security-tooling-aggregator-check", Entry: "sectool-aggregator-check", Args: ``},
	{Target: "setup-security-tooling-export-check", Entry: "sectool-export-check", Args: ``},
	{Target: "setup-security-tooling-macie-check", Entry: "sectool-macie-check", Args: ``},
	{Target: "setup-security-tooling-access-analyzer-check", Entry: "sectool-access-analyzer-check", Args: ``},
	{Target: "setup-security-tooling-retired-regions-check", Entry: "sectool-retired-regions-check", Args: ``},
	{Target: "setup-service-handoff-check", Entry: "service-handoff-check", Args: `-since "$$SETUP_SINCE"`},
	{Target: "setup-state-backend-output-key-versions", Entry: "state-backend-output-key-versions", Args: `$(call SETUP_STATE_BACKEND_FLAG,REQUIRE_SWITCHED)$(if $(call literal_value,REQUIRE_SWITCHED),-require-switched)`},
	{Target: "setup-bootstrap-verify"},
	{Target: "ci-trail"},
}

// unmaskVars は、伏せた出力を伏せずに出す代入。recipe と同じく、値の語に 1 が在れば deny にする（ci-trail の -raw、
// 12桁の ID を伏せない -ids）。
var unmaskVars = map[string][]string{
	"ci-trail":                         {"RAW"},
	"setup-dns-zone-delegation-values": {"IDS"},
	"setup-organization-baseline-member-accounts-check": {"IDS"},
	"setup-organization-baseline-ec2-report-check":      {"IDS"},
	"setup-organization-baseline-ec2-impact":            {"IDS"},
}

// AskTargets は、ask の名指しを返します。
func AskTargets() []AskTarget { return append([]AskTarget(nil), askTargets...) }

// UnmaskVars は、伏せを外す代入の名指しを返します。
func UnmaskVars() map[string][]string {
	out := make(map[string][]string, len(unmaskVars))
	for k, v := range unmaskVars {
		out[k] = append([]string(nil), v...)
	}

	return out
}

// MakeVerdict は、1つの make target への Claude の判定。Unmask は、値に 1 を持てば deny になる代入の名前で、
// prerequisite を辿って届く target のものを含む。
type MakeVerdict struct {
	Claude Verdict
	Unmask []string
}

// MakeVerdicts は、make target ごとの Claude の判定を返します。判定の無い target は持たない。
//
// 直の分類で禁止に当たる target は Deny で、そのうち asks に名指して recipe の照合を通るものを Ask にする。その後に
// prerequisite を辿って強い方を伝播する。名指しの target が宣言に無ければ ErrUnknownName、禁止に当たらなければ
// ErrTable、recipe が合わなければ ErrAskRecipe。unmask の target は asks に名指したものに限る。
func MakeVerdicts(m MakeInfo, recipes map[string][]string, asks []AskTarget, unmask map[string][]string) (map[string]MakeVerdict, error) {
	return makeVerdicts(m, recipes, asks, unmask, forbiddenNames)
}

// GuardMakeVerdicts は、コマンドが走る木の make の宣言から、guard が使う判定を返します。
//
// その木が宣言していない名前（名前で挙げた target・ask の名指し）は外し、recipe が名指しと合わない名指しは ask にしない
// （deny のまま）。別の版の木でも、在る target は生成と同じ規則で分類し、判定を緩める向きには倒さない。
func GuardMakeVerdicts(m MakeInfo, recipes map[string][]string) (map[string]MakeVerdict, error) {
	declared := map[string]bool{}
	for _, t := range m.targets {
		declared[t.name] = true
	}
	names := map[string]string{}
	for n, why := range forbiddenNames {
		if declared[n] {
			names[n] = why
		}
	}
	direct, err := directClass(m.targets, m.prereqs, names)
	if err != nil {
		return nil, err
	}
	var asks []AskTarget
	kept := map[string]bool{}
	for _, a := range askTargets {
		if !declared[a.Target] || direct[a.Target] != Deny {
			continue
		}
		if a.Entry != "" && checkAskRecipe(a, recipes[a.Target]) != nil {
			continue
		}
		asks = append(asks, a)
		kept[a.Target] = true
	}
	unmask := map[string][]string{}
	for t, vars := range unmaskVars {
		if kept[t] {
			unmask[t] = vars
		}
	}

	return makeVerdicts(m, recipes, asks, unmask, names)
}

// makeVerdicts は、名前で挙げる target を names とした MakeVerdicts。
func makeVerdicts(m MakeInfo, recipes map[string][]string, asks []AskTarget, unmask map[string][]string, names map[string]string) (map[string]MakeVerdict, error) {
	direct, err := directClass(m.targets, m.prereqs, names)
	if err != nil {
		return nil, err
	}
	declared := map[string]bool{}
	for _, t := range m.targets {
		declared[t.name] = true
	}
	named := map[string]bool{}
	for _, a := range asks {
		switch {
		case !declared[a.Target]:
			return nil, xerrors.Wrap(ErrUnknownName, a.Target)
		case direct[a.Target] != Deny:
			return nil, xerrors.Wrapf(ErrTable, "%s: 禁止に当たらない target を ask に名指した", a.Target)
		}
		if a.Entry != "" {
			if err := checkAskRecipe(a, recipes[a.Target]); err != nil {
				return nil, err
			}
		}
		direct[a.Target] = Ask
		named[a.Target] = true
	}
	reach := map[string]map[string]bool{}
	for target, vars := range unmask {
		if !named[target] {
			return nil, xerrors.Wrapf(ErrTable, "%s: ask に名指していない target の伏せを外す代入", target)
		}
		reach[target] = map[string]bool{}
		for _, v := range vars {
			reach[target][v] = true
		}
	}
	all := propagate(direct, m.prereqs)
	for changed := true; changed; {
		changed = false
		for name, ps := range m.prereqs {
			for _, p := range ps {
				for v := range reach[p] {
					if reach[name] == nil {
						reach[name] = map[string]bool{}
					}
					if !reach[name][v] {
						reach[name][v] = true
						changed = true
					}
				}
			}
		}
	}
	out := map[string]MakeVerdict{}
	for name, v := range all {
		if v == None {
			continue
		}
		var vars []string
		for u := range reach[name] {
			vars = append(vars, u)
		}
		sort.Strings(vars)
		out[name] = MakeVerdict{Claude: v, Unmask: vars}
	}

	return out, nil
}

// setupCallRe は、scripts/setup の入口を呼ぶ recipe の1行。
var setupCallRe = regexp.MustCompile(`^\$\(call (SETUP[A-Z_]*_RUN),(.*)\)$`)

// checkAskRecipe は、名指しの target の recipe が、`$(call SETUP*_RUN,<入口>,<固定の引数>)` の1行だけで、入口と固定の
// 引数が名指しと等しいかを確かめます。合わなければ ErrAskRecipe。
func checkAskRecipe(a AskTarget, lines []string) error {
	if len(lines) != 1 {
		return xerrors.Wrapf(ErrAskRecipe, "%s: recipe が1行でない（%d 行）", a.Target, len(lines))
	}
	m := setupCallRe.FindStringSubmatch(strings.TrimSpace(lines[0]))
	if m == nil {
		return xerrors.Wrapf(ErrAskRecipe, "%s: recipe が SETUP*_RUN の呼び出しでない", a.Target)
	}
	args := splitCallArgs(m[2])
	entry, rest := args[0], strings.Join(args[1:], ",")
	if entry != a.Entry || rest != a.Args {
		return xerrors.Wrapf(ErrAskRecipe, "%s: 入口か固定の引数が名指しと違う", a.Target)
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
