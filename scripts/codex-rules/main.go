// Package main は、Codex CLI が走らせてはならない make target を、make target の宣言から
// `.codex/rules/make-targets.rules` へ生成・検証するツール。
//
//	apply   宣言から rules を生成して書く
//	check   書かれた rules が生成し直したものと同じかを検査する（書き換えなし）
//
// **正本は make target の宣言である。** `Makefile` から `include` を辿った各ファイルの
// `.PHONY: <name> ## <説明>` の行で、読み方は scripts/lib/makedecl が持つ。rules を手で書くと、
// target が足されたときに禁止が黙って欠ける。
//
// Codex の prefix_rule は argv の先頭の字句と完全一致で比べる。`make PROFILE=x <target>`・
// `make -C <dir> <target>`・2つ目以降に置いた target は当たらない。rules は誤って走らせることへの
// 歯止めであり、資格情報を持たせないことに代わる境界ではない。
package main

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/atomicwrite"
	"terraform-aws-boilerplate/scripts/lib/makedecl"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const (
	rulesFile = ".codex/rules/make-targets.rules"
	filePerm  = 0o644
	dirPerm   = 0o750
)

var (
	errUsage = xerrors.New("usage: codex-rules <apply|check>")
	// errShape は、規則の行を読めないこと。
	errShape       = makedecl.ErrShape
	errUnknownName = xerrors.New("禁止の名前の一覧に、宣言に無い target があります")
	errNoForbidden = xerrors.New("禁止する target が1件もありません")
	errDrift       = xerrors.New("Codex の rules が make target の宣言からずれています")
	errNoQuiet     = xerrors.New("静かに走らせる入口（AI_QUIET_PREFIX と、その接頭辞の % の規則）が宣言に在りません")
	errQuietName   = xerrors.New("静かに走らせる入口の接頭辞で始まる target は宣言できません")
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
		"ci-", "init-",
		"aws-login", "gh-login",
	}
	// forbiddenNames は、名前と説明の形からは掴めない target。
	forbiddenNames = map[string]string{
		"enable-workflows":        "GitHub の workflow を有効にする（API への書き込み）",
		"sso-login":               "実 AWS の資格情報を取る（aws-login と同じ）",
		"bootstrap-check-account": "実 AWS のアカウントを bootstrap の profile で読む",
		"bootstrap-verify":        "実 AWS のアカウントを人が渡す profile で読む",
		"host-tools-install":      "ホストへ道具を入れる（AGENTS.md の道具の導入）",
	}
)

const justification = "実 AWS のアカウントか GitHub の状態に触れる、CI の job だけが走らせる、" +
	"または所有者だけが走らせる make target である。走らせず、必要なら人に頼む（scripts/codex-rules）。"

// flagForms は、target の前に置いても prefix の一致を外さないように並べる単独の option。
// リポジトリの手順と道具が実際に使う形だけを持つ。
var flagForms = []string{"--silent", "-k", "-s"}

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

func main() {
	log.SetFlags(0)

	if err := run(os.Args[1:], ".", os.Stdout); err != nil {
		log.Fatalf("%v", err)
	}
}

func run(args []string, root string, out io.Writer) error {
	if len(args) != 1 || (args[0] != "apply" && args[0] != "check") {
		return errUsage
	}

	stmts, err := makedecl.Read(root)
	if err != nil {
		return err
	}
	targets, prereqs, err := parseDecls(stmts)
	if err != nil {
		return err
	}
	forbidden, err := forbiddenSet(targets, prereqs, forbiddenNames)
	if err != nil {
		return err
	}
	prefix, err := quietPrefix(stmts)
	if err != nil {
		return err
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
			return xerrors.Wrapf(errQuietName, "%s（make %s は入口ではなくこの target を走らせる）", name, name)
		}
	}
	want := render(forbidden, prefix)
	path := filepath.Join(root, rulesFile)

	if args[0] == "check" {
		got, err := os.ReadFile(filepath.Clean(path))
		if err != nil && !os.IsNotExist(err) {
			return xerrors.Wrap(err, rulesFile)
		}
		if string(got) != want {
			return xerrors.Wrap(errDrift, rulesFile+" を make codex-rules-apply で生成し直してください")
		}
		fmt.Fprintf(out, "✅ codex-rules: %s が宣言 %d 件のうち禁止 %d 件と一致しています\n", rulesFile, len(targets), len(forbidden))

		return nil
	}

	if err := os.MkdirAll(filepath.Dir(path), dirPerm); err != nil {
		return xerrors.Wrap(err, filepath.Dir(rulesFile))
	}
	if err := atomicwrite.Apply(map[string]string{path: want}, filePerm); err != nil {
		return err
	}
	fmt.Fprintf(out, "✅ codex-rules: 宣言 %d 件のうち禁止 %d 件を %s へ書きました\n", len(targets), len(forbidden), rulesFile)

	return nil
}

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
// `<接頭辞>%` のパターン規則が在り、代入が override であることを求める。どれかを欠けば errNoQuiet。接頭辞で始まる
// ほかの規則と、`%` の前が接頭辞の頭に収まるパターン規則（`%-lint` など、接頭辞つきの名前にも当たる）は errQuietName
// —— make が版によってそちらを選び、入口を通らない。
func quietPrefix(stmts []makedecl.Statement) (string, error) {
	vars := collectVars(stmts)
	def, ok := vars[quietVar]
	if !ok || !def.ok || !quietPrefixRe.MatchString(def.value) {
		return "", xerrors.Wrapf(errNoQuiet, "%s の値が1つの接頭辞（例: ai-）に決まりません", quietVar)
	}
	for _, st := range stmts {
		m := assignRe.FindStringSubmatch(strings.TrimLeft(st.Text, " "))
		if m != nil && m[1] == quietVar && !quietOverrideRe.MatchString(strings.TrimLeft(st.Text, " ")) {
			return "", xerrors.Wrapf(errNoQuiet, "%s:%d: %s は override で代入する（コマンドラインで置き換えると、入口の綴りが rules から外れる）", st.File, st.Line, quietVar)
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
				return "", xerrors.Wrapf(errQuietName, "%s:%d: %s", st.File, st.Line, n)
			}
		}
	}
	if !found {
		return "", xerrors.Wrapf(errNoQuiet, "%s%% の規則がありません", def.value)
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

// forbiddenSet は、禁止する target の名前を昇順で返します。
//
// classify に当たる target に加え、prerequisite を辿って禁止の target へ届く target も禁止する。
// make は prerequisite を先に走らせるので、親を許すと子の禁止を迂回できる。宣言の無い規則
// （`help` の一覧に出ない target）も、名前で分類に当たるか禁止へ届くなら含める。
func forbiddenSet(targets []target, prereqs map[string][]string, names map[string]string) ([]string, error) {
	declared := map[string]bool{}
	for _, t := range targets {
		declared[t.name] = true
	}
	for name := range names {
		if !declared[name] {
			return nil, xerrors.Wrap(errUnknownName, name)
		}
	}

	forbidden := map[string]bool{}
	for _, t := range targets {
		if classify(t, names) {
			forbidden[t.name] = true
		}
	}
	for name := range prereqs {
		if !declared[name] && classify(target{name: name}, names) {
			forbidden[name] = true
		}
	}
	for changed := true; changed; {
		changed = false
		for name, ps := range prereqs {
			if forbidden[name] {
				continue
			}
			for _, p := range ps {
				if forbidden[p] {
					forbidden[name] = true
					changed = true

					break
				}
			}
		}
	}
	if len(forbidden) == 0 {
		return nil, errNoForbidden
	}

	sorted := make([]string, 0, len(forbidden))
	for name := range forbidden {
		sorted = append(sorted, name)
	}
	sort.Strings(sorted)

	return sorted, nil
}

// render は、禁止する target の rules を返します。
//
// target を先頭に置く形と、flagForms の1つを前に置く形の2つの rule を出す。`match` は Codex が
// rules を読むときに当たることを確かめる例で、当たらなければ Codex が rules の読み込みで落ちる。
func render(forbidden []string, prefix string) string {
	var b strings.Builder

	b.WriteString("# このファイルは make codex-rules-apply が生成する。手で編集しない。\n")
	b.WriteString("# 正本は Makefile と .makefiles/ の `.PHONY: <name> ## <説明>` の宣言で、分類は scripts/codex-rules が持つ。\n")

	list := func(items []string, indent string) string {
		var l strings.Builder
		l.WriteString("[\n")
		for _, item := range items {
			l.WriteString(indent + "    " + strconv.Quote(item) + ",\n")
		}
		l.WriteString(indent + "]")

		return l.String()
	}
	flags := make([]string, 0, len(flagForms))
	for _, f := range flagForms {
		flags = append(flags, strconv.Quote(f))
	}
	// 静かに走らせる入口は <target> を走らせるので、同じ禁止を当てる。make は goal の先頭の `./` を落として同じ
	// target を走らせるので、それを付けた綴りも並べる（`./` を重ねた形は列挙できず、.codex/README.md の残るリスク）。
	seen := map[string]bool{}
	spellings := make([]string, 0, 4*len(forbidden))
	for _, name := range forbidden {
		for _, s := range []string{name, prefix + name, "./" + name, "./" + prefix + name} {
			if !seen[s] {
				seen[s] = true
				spellings = append(spellings, s)
			}
		}
	}
	sort.Strings(spellings)

	patterns := []struct{ pattern, match string }{
		{
			pattern: `["make", ` + list(spellings, "    ") + `]`,
			match:   `[["make", ` + strconv.Quote(forbidden[0]) + `], ["make", ` + strconv.Quote(prefix+forbidden[0]) + `]]`,
		},
		{
			pattern: `["make", [` + strings.Join(flags, ", ") + `], ` + list(spellings, "    ") + `]`,
			match:   `[["make", ` + flags[0] + `, ` + strconv.Quote(forbidden[0]) + `], ["make", ` + flags[0] + `, ` + strconv.Quote(prefix+forbidden[0]) + `]]`,
		},
	}
	for _, p := range patterns {
		b.WriteString("\nprefix_rule(\n")
		b.WriteString("    pattern = " + p.pattern + ",\n")
		b.WriteString("    decision = \"forbidden\",\n")
		b.WriteString("    justification = " + strconv.Quote(justification) + ",\n")
		b.WriteString("    match = " + p.match + ",\n")
		b.WriteString(")\n")
	}

	return b.String()
}
