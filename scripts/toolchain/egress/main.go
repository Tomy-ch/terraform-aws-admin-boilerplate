// Package main は bullfrog の通信制限（with: ブロック）を SSOT から生成・検証するツール。
//
//	apply: .github/egress.toml を元に、各 job の先頭の bullfrog の step の三つ組（本体・回復・再試行）を書き換える。
//	       三つ組の後ろで status の関数を持つ step の if: は、bullfrog の成功の条件で始まることを確かめる（書き換えない）。
//	check: apply と同じ判定を書き換えなしで行い、ドリフトがあれば非ゼロ終了する（CI / hook 用）。
//
// 詳細は .github/workflows/README.md の「ランナーの封じ込め」節を参照。
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"scripts/lib/atomicwrite"
	"scripts/lib/checksdecl"
	"scripts/lib/cientry"
	"scripts/lib/egressdecl"
	"scripts/lib/harden"
	"scripts/lib/workflow"
	"scripts/lib/xerrors"
)

const (
	toolName = "egress"
	// checkName は、check を走らせる検査の、検査の宣言（checks.json）での名前です。
	checkName = "egress-check"
	ssotFile  = egressdecl.File
	filePerm  = 0o644
	// policyAudit は egressdecl の policyAudit と同じ値で、Allowed の audit を with: の egress-policy へ写すのに使う。
	policyAudit    = "audit"
	policyBlock    = "block"
	bullfrogAction = harden.Action
	// withIndent / itemIndent は workflow.SplitSteps が前提とする桁（step は6桁の "- "）から決まる。
	withIndent = "        "
	keyIndent  = "          "
	itemIndent = "            "
)

var (
	stepNameRe = regexp.MustCompile(`^ {6}- name: \S`)
	stepUsesRe = regexp.MustCompile(`^ {8}uses: ` + regexp.QuoteMeta(bullfrogAction) + `@[0-9A-Za-z._-]+(?: # \S+)?$`)
	stepWithRe = regexp.MustCompile(`^ {8}with:$`)
	stepIfRe   = regexp.MustCompile(`^ {8}if:(.*)$`)
	// yamlAliasRe は、アンカー（`&name`）・エイリアス（`*name`）・マージキー（`<<:`）。`*.example.com` のような
	// ワイルドカードは、`*` の直後が英数字でないので当たらない。
	yamlAliasRe = regexp.MustCompile(`(?:^|[\s\[{,:])[&*][A-Za-z0-9_]|<<\s*:`)
	// blockScalarRe は if: の値が block scalar の指示子（字下げと chomping の指示を含む）だけの形。
	blockScalarRe = regexp.MustCompile(`^[|>][1-9+-]*$`)
	// stepKeyRe は、bullfrog の step のうち生成器が書き直してよいキーの行。ほかのキーは apply が黙って消すので拒む。
	stepKeyRe = regexp.MustCompile(`^ {8}(?:id|continue-on-error|if):`)
	commentRe = regexp.MustCompile(`^\s*#`)
	// reusableRe は reusable workflow を呼ぶジョブ（runner を持たない）の `uses:` 行。
	reusableRe = regexp.MustCompile(`^ {4}uses:\s*\S`)
	// shallowLineRe は job の本文に現れてはならない、job の見出しより浅い（または桁0以外の
	// 見出しと同じ桁の）行。切り出しが読めなかった見出しは、直前の job の本文にこの形で残る。
	shallowLineRe = regexp.MustCompile(`^(?: {1,3}[^\s#]|\t)`)
)

var (
	errUsage          = xerrors.New("usage: egress <apply|check>")
	errWorkflowNoJobs = xerrors.New("jobs: を持たない workflow があります")
	// errJobUnparsed は、reusable workflow の呼び出しでもないのに steps を読み取れないジョブのエラー。
	// 読める形は scripts/lib/workflow の切り出しが決める。
	errJobUnparsed   = xerrors.New("steps を読み取れないジョブがあります")
	errStepMissing   = xerrors.New("steps を持つのに bullfrog の step が無いジョブがあります")
	errStepNotFirst  = xerrors.New("bullfrog の step がジョブの先頭の3つ（本体・回復・再試行）に並んでいません")
	errStepDuplicate = xerrors.New("1 つのジョブに bullfrog の step が3つ以上あります")
	// errStepGuard は、三つ組の後ろで status の関数を持つ step の if: が harden.Guard を先頭に持たない場合のエラー。
	// apply では直らない（式は人が書く）。
	errStepGuard = xerrors.New("status の関数を持つ step の if: が、bullfrog の成功の条件で始まっていません")
	// errYAMLAlias は、workflow が YAML のアンカー・エイリアス・マージキーを持つ場合のエラー。値が別の行から
	// 持ち込まれ、行を読む検査（Guard の数え直しを含む）がその値を見ない。
	errYAMLAlias = xerrors.New("workflow に YAML のアンカー・エイリアス・マージキーがあります")
	// errStepMalformed は、bullfrog の step が生成器の書ける形（name / id / continue-on-error / if / uses / with
	// だけ）を外れているか、step の外で bullfrog が名指しされている場合のエラー。apply では直らない。
	errStepMalformed = xerrors.New("bullfrog の step が想定外の形をしています")
	errJobMissing    = xerrors.New("SSOT に未登録のジョブがあります")
	errJobOrphan     = xerrors.New("SSOT に対応する workflow が無いジョブがあります")
	errNoTargets     = xerrors.New("bullfrog の step が 1 件も見つかりません")
	errEgressDrift   = xerrors.New("bullfrog の step が SSOT と生成の形からずれています")
)

// ssot は宣言に、生成器の検査（ジョブの許可リストと root の宛先の過不足、宣言の孤児）を足したもの。
type ssot struct {
	*egressdecl.Decl
}

// target は 1 ジョブの bullfrog の三つ組（本体・回復・再試行。回復と再試行が無ければ在る分）のうち、生成器が書き直す範囲。
type target struct {
	jobKey string
	// start / end は差し替える行の範囲（0 起点・end は排他）。本体の `- name:` から、再試行の step の
	// 末尾（無ければ本体の末尾）まで。後ろに続く空行とコメントは次の step のものなので含めない。
	start int
	end   int
	// uses は本体の uses: 行。版は pin-actions が書くので、生成器は写すだけで決めない。
	uses string
	// mentions は範囲の中で bullfrog を名指す行の数。
	mentions int
}

func main() {
	log.SetFlags(0)

	if err := run(os.Args[1:], os.Getwd); err != nil {
		log.Fatalf("❌ %v", err)
	}
}

// run の wd は走査の基点の取得手段。
func run(args []string, wd func() (string, error)) error {
	if len(args) != 1 {
		return errUsage
	}
	root, err := wd()
	if err != nil {
		return xerrors.Wrap(err, "getwd")
	}
	switch args[0] {
	case "apply":
		return applyOrCheck(root, false)
	case "check":
		if err := applyOrCheck(root, true); err != nil {
			return err
		}
		return checkPaths(root)
	default:
		return errUsage
	}
}

// referenceTree は、CheckReferenceRegions が reference の root と usecase の *.tf を読む木です。
const referenceTree = "usecases/"

// pathsInputs は、check の判定が読む入力を返します。宣言（ssotFile）、egressdecl.WorkflowFiles が読む workflow の木、
// CheckCIRoots が読む ci.mk、宣言の各 root と usecase の reference の root が module を辿って読むディレクトリ
// （egressdecl.ModuleDirs・ReferenceDirs）、referenceTree と、
// 道具の build の入力である。root を辿れなければその誤りを返す —— 読む場所を決められないまま覆いを確かめない。
func pathsInputs(repo string, d *egressdecl.Decl) ([]checksdecl.Input, error) {
	ps := []string{ssotFile, ".github/workflows/", cientry.Makefile}
	for _, r := range d.Roots() {
		dirs, err := egressdecl.ModuleDirs(repo, strings.TrimSuffix(r, "/"))
		if err != nil {
			return nil, err
		}
		for _, dir := range dirs {
			ps = append(ps, dir+"/")
		}
	}
	refs, err := egressdecl.ReferenceDirs(repo)
	if err != nil {
		return nil, err
	}
	for _, dir := range refs {
		ps = append(ps, dir+"/")
	}
	ps = append(ps, referenceTree)
	return append(checksdecl.PathInputs(ps...), checksdecl.GoToolInputs("toolchain/"+toolName)...), nil
}

// checkPaths は、宣言を読み、検査 checkName の paths が、gate の定義と workflow と pathsInputs を覆うことを
// checksdecl.CheckCoverage で確かめます。
func checkPaths(root string) error {
	d, err := egressdecl.Read(root)
	if err != nil {
		return err
	}
	inputs, err := pathsInputs(root, d)
	if err != nil {
		return err
	}
	if err := checksdecl.CheckCoverage(root, checkName, inputs...); err != nil {
		return err
	}
	log.Printf("✅ 検査 %s の paths が、check の読む入力を覆います", checkName)
	return nil
}

// scanJobs は 1 ファイルを job に割り、steps を持つ job ごとに bullfrog step の with: の範囲を返す。
// reusable workflow の呼び出しは runner を持たないので対象外。それ以外で steps を読み取れない job は、
// bullfrog の有無を判定できないので拒む。
// step の中で見つけた件数を、ファイル全体で名指しされた件数と突き合わせる（ADR-0702 決定15）。
func scanJobs(name, data string) ([]target, error) {
	split := workflow.SplitJobs(data)
	if err := checkWorkflowShape(name, data, split); err != nil {
		return nil, err
	}
	var targets []target
	total := mentionsBullfrog(split.Preamble)
	for _, job := range split.Jobs {
		total += mentionsBullfrog(job.Lines)
		t, ok, err := scanJob(name+":"+job.ID, job)
		if err != nil {
			return nil, err
		}
		if ok {
			targets = append(targets, t)
		}
	}
	inSteps := 0
	for _, t := range targets {
		inSteps += t.mentions
	}
	if total != inSteps {
		return nil, xerrors.Wrap(errStepMalformed,
			fmt.Sprintf("%s: step の外で %s が名指しされています（step 内 %d 件 / 全体 %d 件）", name, bullfrogAction, inSteps, total))
	}
	return targets, nil
}

// checkWorkflowShape は、workflow が job を持ち、どの job にも属さない行と YAML のエイリアスを持たないことを確かめる。
func checkWorkflowShape(name, data string, split workflow.Split) error {
	if !split.Found || len(split.Jobs) == 0 {
		return xerrors.Wrap(errWorkflowNoJobs, name)
	}
	if l, ok := unclaimedLine(data, split); ok {
		return xerrors.Wrap(errJobUnparsed, fmt.Sprintf("%s %d 行目: %q", name, l.Number, l.Text))
	}
	for i, text := range strings.Split(data, "\n") {
		if !commentRe.MatchString(text) && yamlAliasRe.MatchString(text) {
			return xerrors.Wrap(errYAMLAlias, fmt.Sprintf("%s %d 行目: %q", name, i+1, text))
		}
	}
	return nil
}

// scanJob は、key の job の bullfrog step の with: の範囲を返す。reusable workflow の呼び出しは対象外として
// ok に false を返す。
func scanJob(key string, job workflow.Job) (t target, ok bool, err error) {
	if i := slices.IndexFunc(job.Lines, func(l workflow.Line) bool { return shallowLineRe.MatchString(l.Text) }); i >= 0 {
		return target{}, false, xerrors.Wrap(errJobUnparsed, fmt.Sprintf("%s %d 行目: %q", key, job.Lines[i].Number, job.Lines[i].Text))
	}
	steps := workflow.SplitSteps(job)
	if len(steps) == 0 {
		if slices.ContainsFunc(job.Lines, func(l workflow.Line) bool { return reusableRe.MatchString(l.Text) }) {
			return target{}, false, nil
		}
		return target{}, false, xerrors.Wrap(errJobUnparsed, fmt.Sprintf("%s %d 行目", key, job.Number))
	}
	found := bullfrogSteps(steps)
	if err := checkStepPlacement(key, steps, found); err != nil {
		return target{}, false, err
	}
	bullfrogs := make([]workflow.Step, 0, len(found))
	for _, i := range found {
		bullfrogs = append(bullfrogs, steps[i])
	}
	t, err = checkHarden(bullfrogs)
	if err != nil {
		return target{}, false, xerrors.Wrap(err, key)
	}
	if err := checkGuards(steps[found[len(found)-1]+1:]); err != nil {
		return target{}, false, xerrors.Wrap(err, key)
	}
	t.jobKey = key
	return t, true, nil
}

// bullfrogSteps は、bullfrog を名指す step の添字を昇順で返す。
func bullfrogSteps(steps []workflow.Step) []int {
	var found []int
	for i, st := range steps {
		if mentionsBullfrog(st.Lines) > 0 {
			found = append(found, i)
		}
	}
	return found
}

// checkStepPlacement は、found（bullfrog を名指す step の添字）が、先頭の本体、または本体・生成した回復・再試行の
// 並びであることを確かめる。
func checkStepPlacement(key string, steps []workflow.Step, found []int) error {
	switch {
	case len(found) == 0:
		return xerrors.Wrap(errStepMissing, key)
	case len(found) > 2:
		return xerrors.Wrap(errStepDuplicate, key)
	case found[0] != 0:
		return xerrors.Wrap(errStepNotFirst, fmt.Sprintf("%s %d 行目", key, steps[found[0]].Number))
	case len(found) == 2 && found[1] == 1:
		// 回復の step を持たない対。apply が三つ組へ書き直し、check は生成の形からのずれとして落とす。
	case len(found) == 2 && found[1] == 2:
		// 間の step は書き直す範囲に入るので、apply が黙って消す。生成した回復の step の name: を持つものだけを受け、
		// 字面の違う回復は apply が書き直し、check は生成の形からのずれとして落とす。
		if !generatedRecovery(steps[1]) {
			return xerrors.Wrap(errStepMalformed, fmt.Sprintf("%s %d 行目: 本体と再試行の間が生成した回復の step ではありません", key, steps[1].Number))
		}
	case len(found) == 2:
		return xerrors.Wrap(errStepNotFirst, fmt.Sprintf("%s %d 行目", key, steps[found[1]].Number))
	case len(found) == 1 && len(steps) > 1 && steps[1].Lines[0].Text == harden.Recovery()[0]:
		// 再試行の無い回復の step は書き直す範囲の外に残り、apply の後に回復の step が2つになる。
		return xerrors.Wrap(errStepMalformed, fmt.Sprintf("%s %d 行目: 再試行の無い回復の step です", key, steps[1].Number))
	}
	return nil
}

// generatedRecovery は、step が生成した回復の step の name: で始まり、空行とコメントの行を持たないかを返す。
// 空行とコメントは生成器が書かないので、それを持つ step は人が手を入れたものであり、apply に消させない。
func generatedRecovery(st workflow.Step) bool {
	if len(st.Lines) == 0 || st.Lines[0].Text != harden.Recovery()[0] {
		return false
	}
	return !slices.ContainsFunc(st.Lines, func(l workflow.Line) bool {
		t := strings.TrimSpace(l.Text)
		return t == "" || strings.HasPrefix(t, "#")
	})
}

// unclaimedLine は、切り出しがどの job にも preamble にも割り当てなかった行のうち、`jobs:` の行・空行・
// コメント以外のものを返す。最初の job の見出しが読めないと、その本文はどこにも残らない。
func unclaimedLine(data string, split workflow.Split) (workflow.Line, bool) {
	claimed := map[int]bool{}
	for _, l := range split.Preamble {
		claimed[l.Number] = true
	}
	for _, job := range split.Jobs {
		claimed[job.Number] = true
		for _, l := range job.Lines {
			claimed[l.Number] = true
		}
	}
	jobsSeen := false
	for i, text := range strings.Split(data, "\n") {
		if claimed[i+1] || strings.TrimSpace(text) == "" || commentRe.MatchString(text) {
			continue
		}
		if !jobsSeen && strings.HasPrefix(text, "jobs:") {
			jobsSeen = true
			continue
		}
		return workflow.Line{Number: i + 1, Text: text}, true
	}
	return workflow.Line{}, false
}

// mentionsBullfrog はコメント行を除いて bullfrog を名指しする行を数える。
func mentionsBullfrog(lines []workflow.Line) int {
	n := 0
	for _, l := range lines {
		if !commentRe.MatchString(l.Text) && strings.Contains(l.Text, bullfrogAction) {
			n++
		}
	}
	return n
}

// checkGuards は、三つ組の後ろの step のうち if: が status の関数（workflow.StatusFunc）を持つものが、
// harden.Guard と ` && ` で始まり、残りに括弧の外の `||` を持たないことを確かめる。status の関数は暗黙の
// success() を外すので、bullfrog が2つとも落ちた job で、通信の制限の無いまま step が走る。括弧の外の `||` は
// `&&` より弱く結ぶので、Guard を迂回する。
// status の関数を名指す行（コメントを除く）は、step の行として別に数え、読めた if: の式の外に1つでもあれば落とす
// （ADR-0702 決定15）。読めない書き方（`- if:`、引用符で囲んだキー、フロースタイル、run: の中）を検査の外へ逃がさない。
func checkGuards(steps []workflow.Step) error {
	for _, st := range steps {
		l, cond, covered, ok := stepIf(st)
		// 式の外の行は繋いでから見る。関数名と括弧を別の行に割った折り返し（`always` の次の行に `()`）も拾う。
		var outside []string
		for _, sl := range st.Lines {
			if !commentRe.MatchString(sl.Text) && !covered[sl.Number] {
				outside = append(outside, strings.TrimSpace(sl.Text))
			}
		}
		if workflow.StatusFunc.MatchString(strings.Join(outside, " ")) {
			return xerrors.Wrap(errStepGuard, fmt.Sprintf("%d 行目からの step: status の関数は、step の `if:` の式の中にだけ書けます", st.Number))
		}
		if !ok || !workflow.StatusFunc.MatchString(cond) {
			continue
		}
		rest, found := strings.CutPrefix(cond, harden.Guard+" && ")
		if !found || orOutsideParens(rest) {
			return xerrors.Wrap(errStepGuard, fmt.Sprintf("%d 行目: %q（%s && で始めてください）", l.Number, l.Text, harden.Guard))
		}
	}
	return nil
}

// stepIf は step の if: の行、`${{ }}` を外した式、式が占める行の番号を返す。if: より深く字下げした続きの行
// （block scalar の本文と、plain scalar の折り返し）は、空行を挟んでも1つの式に繋ぐ。`${{` が閉じていなければ外さない。
func stepIf(st workflow.Step) (workflow.Line, string, map[int]bool, bool) {
	for i, l := range st.Lines {
		m := stepIfRe.FindStringSubmatch(l.Text)
		if m == nil {
			continue
		}
		covered := map[int]bool{l.Number: true}
		parts := []string{strings.TrimSpace(m[1])}
		if blockScalarRe.MatchString(parts[0]) {
			parts = parts[:0]
		}
		parts = append(parts, ifContinuation(st.Lines[i+1:], covered)...)
		return l, unwrapExpr(strings.Join(parts, " ")), covered, true
	}
	return workflow.Line{}, "", nil, false
}

// ifContinuation は if: の行に続く lines のうち、if: より深く字下げした続きの行（空行を挟んでよい）の空でない本文を返し、
// 続きの行の番号を covered へ書き足す。
func ifContinuation(lines []workflow.Line, covered map[int]bool) []string {
	var parts []string
	for _, c := range lines {
		t := strings.TrimSpace(c.Text)
		if t != "" && !strings.HasPrefix(c.Text, withIndent+" ") {
			break
		}
		covered[c.Number] = true
		if t != "" {
			parts = append(parts, t)
		}
	}
	return parts
}

// unwrapExpr は `${{ }}` で囲まれた cond の中身を返す。`${{` が閉じていなければ cond をそのまま返す。
func unwrapExpr(cond string) string {
	if inner, ok := strings.CutPrefix(cond, "${{"); ok && strings.HasSuffix(inner, "}}") {
		return strings.TrimSpace(strings.TrimSuffix(inner, "}}"))
	}
	return cond
}

// orOutsideParens は、式の括弧の外に `||` があるかを返す。単一引用符の文字列（`”` は引用符そのもの）の中は
// 数えない。閉じていない文字列と、開いていない閉じ括弧は、括弧の外を読めないので真を返す（落とす側へ倒す）。
func orOutsideParens(expr string) bool {
	depth := 0
	for i := 0; i < len(expr); i++ {
		switch expr[i] {
		case '\'':
			j, closed := quoteEnd(expr, i)
			if !closed {
				return true
			}
			i = j
		case '(':
			depth++
		case ')':
			depth--
			if depth < 0 {
				return true
			}
		case '|':
			if depth == 0 && i+1 < len(expr) && expr[i+1] == '|' {
				return true
			}
		}
	}
	return false
}

// quoteEnd は expr の open の位置で始まる単一引用符の文字列を閉じる引用符の位置を返す。2つ続く単一引用符は
// 引用符そのものとして読み飛ばす。閉じていなければ false を返す。
func quoteEnd(expr string, open int) (int, bool) {
	for j := open + 1; j < len(expr); j++ {
		if expr[j] != '\'' {
			continue
		}
		if j+1 < len(expr) && expr[j+1] == '\'' {
			j++
			continue
		}
		return j, true
	}
	return 0, false
}

// checkHarden は、ジョブの先頭の bullfrog の step（本体と、在れば再試行）が生成器の書き直せる形かを確かめ、
// 書き直す範囲（間の回復の step を含む）と本体の uses: 行を返す。再試行の step の uses: は本体と同じものを生成するので、ここでは読まない。
func checkHarden(steps []workflow.Step) (target, error) {
	t := target{start: steps[0].Number - 1}
	for i, st := range steps {
		last := i == len(steps)-1
		uses, end, err := checkStepShape(st, last)
		if err != nil {
			return target{}, err
		}
		if i == 0 {
			t.uses = uses
		}
		t.end = end
		t.mentions++
	}
	return t, nil
}

// checkStepShape は bullfrog の step が `- name:` の後に、生成器が書き直すキー（id / continue-on-error / if）、
// `uses:`、任意の `with:` だけを持つことを確かめ、uses: 行と step の終わり（0 起点・排他）を返す。
// それ以外の形を拒む理由は scripts/README.md の egress 行が持つ。last でない step（本体の後ろに再試行が続く）は、
// 後ろに空行やコメントを持てない —— 書き直す範囲に入り、apply が黙って消すため。
func checkStepShape(st workflow.Step, last bool) (string, int, error) {
	ls := st.Lines
	malformed := func(l workflow.Line) error {
		return xerrors.Wrap(errStepMalformed, fmt.Sprintf("%d 行目: %q", l.Number, l.Text))
	}
	if len(ls) < 2 || !stepNameRe.MatchString(ls[0].Text) {
		return "", 0, malformed(ls[0])
	}
	i := 1
	for i < len(ls) && stepKeyRe.MatchString(ls[i].Text) {
		i++
	}
	if i >= len(ls) || !stepUsesRe.MatchString(ls[i].Text) {
		l := ls[len(ls)-1]
		if i < len(ls) {
			l = ls[i]
		}
		return "", 0, malformed(l)
	}
	uses := ls[i].Text
	end := ls[i].Number
	i++
	if i < len(ls) && stepWithRe.MatchString(ls[i].Text) {
		i = withBlockEnd(ls, i+1)
		end = ls[i-1].Number
	}
	if l, bad := firstTrailing(ls[i:], last); bad {
		return "", 0, malformed(l)
	}
	return uses, end, nil
}

// withBlockEnd は with: の本文が始まる位置 i から、with: のキーの字下げを持つ行が続く終わり（排他）を返す。
func withBlockEnd(ls []workflow.Line, i int) int {
	for i < len(ls) && strings.HasPrefix(ls[i].Text, keyIndent) {
		i++
	}
	return i
}

// firstTrailing は step の uses: / with: の後ろに続く ls のうち、許されない最初の行を返す。last の step には空行と
// コメントを許し、last でない step には何も許さない。
func firstTrailing(ls []workflow.Line, last bool) (workflow.Line, bool) {
	for _, l := range ls {
		if !last || (strings.TrimSpace(l.Text) != "" && !commentRe.MatchString(l.Text)) {
			return l, true
		}
	}
	return workflow.Line{}, false
}

// renderWith は 1 ジョブ分の with: ブロックを返す。enable-sudo: false は全ジョブで書く（ADR-0702 決定21）。
// dns-policy は既定値と同じでも書き、上流の既定が変わっても名前解決の制限が黙って外れないようにする。
func renderWith(policy string, ips, hosts []string) []string {
	out := []string{withIndent + "with:", keyIndent + "egress-policy: " + policy}
	if policy == policyBlock {
		out = append(out, keyIndent+"dns-policy: allowed-domains-only")
	}
	out = append(out, keyIndent+"enable-sudo: false")
	if policy == policyAudit {
		return out
	}
	if len(ips) > 0 {
		out = append(out, keyIndent+"allowed-ips: |")
		for _, ip := range ips {
			out = append(out, itemIndent+ip)
		}
	}
	out = append(out, keyIndent+"allowed-domains: |")
	for _, h := range hosts {
		out = append(out, itemIndent+h)
	}
	return out
}

// applyOrCheck は SSOT を正本に bullfrog の step の三つ組を書き換える。dryRun=true は書かない。
func applyOrCheck(root string, dryRun bool) error {
	d, err := egressdecl.Read(root)
	if err != nil {
		return err
	}
	s := &ssot{Decl: d}
	files, err := egressdecl.WorkflowFiles(root)
	if err != nil {
		return err
	}

	changes, used, err := s.planFiles(files)
	if err != nil {
		return err
	}
	if len(used) == 0 {
		return xerrors.Wrap(errNoTargets, filepath.Join(".github", "workflows"))
	}
	if orphans := orphanJobs(s, used); len(orphans) > 0 {
		return xerrors.Wrap(errJobOrphan, strings.Join(orphans, ", ")+"（"+ssotFile+" の該当エントリを削除してください）")
	}
	names := make([]string, 0, len(files))
	for _, f := range files {
		names = append(names, filepath.Base(f))
	}
	ran, err := s.CheckCIRoots(root, names)
	if err != nil {
		return err
	}
	if err := s.checkEndpoints(root, ran); err != nil {
		return err
	}
	if err := egressdecl.CheckReferenceRegions(root); err != nil {
		return err
	}
	return writeChanges(root, changes, dryRun)
}

// planFiles は全 workflow を読み切り、書き換え後の内容と参照済みジョブキーを確定させる。
// 書き出す前に全て確定させる方針は scripts/README.md の Test Strategy が持つ。
func (s *ssot) planFiles(files []string) (map[string]string, map[string]bool, error) {
	changes := map[string]string{}
	used := map[string]bool{}
	for _, f := range files {
		data, err := os.ReadFile(f) //nolint:gosec // path from cwd glob
		if err != nil {
			return nil, nil, xerrors.Wrap(err, "read "+f)
		}
		out, err := s.rewriteFile(filepath.Base(f), string(data), used)
		if err != nil {
			return nil, nil, err
		}
		if out != string(data) {
			changes[f] = out
		}
	}
	return changes, used, nil
}

// rewriteFile は 1 ファイルの bullfrog の step の三つ組を、SSOT と生成の形どおりに差し替えた本文を返す。
func (s *ssot) rewriteFile(name, data string, used map[string]bool) (string, error) {
	targets, err := scanJobs(name, data)
	if err != nil {
		return "", err
	}
	for _, t := range targets {
		if err := s.checkJob(t.jobKey); err != nil {
			return "", err
		}
		used[t.jobKey] = true
	}
	lines := strings.Split(data, "\n")
	// 後ろから差し替えて、先行する step の行番号を保つ。
	for _, t := range slices.Backward(targets) {
		hosts, audit, err := s.Allowed(t.jobKey)
		if err != nil {
			return "", err
		}
		policy := policyBlock
		if audit {
			policy = policyAudit
		}
		block := harden.Render(t.uses, renderWith(policy, s.BaseIPs(), hosts))
		lines = append(lines[:t.start:t.start], append(block, lines[t.end:]...)...)
	}
	return strings.Join(lines, "\n"), nil
}

func (s *ssot) checkJob(key string) error {
	if !s.HasJob(key) {
		return xerrors.Wrap(errJobMissing, key+"（"+ssotFile+" へ追加してください）")
	}
	return nil
}

// orphanJobs は SSOT にあるがどの workflow にも現れないジョブキーを返す。
// これをエラーにするのは fail-closed の一環（scripts/README.md の egress 行）。
func orphanJobs(s *ssot, used map[string]bool) []string {
	var orphans []string
	for _, key := range s.Jobs() {
		if !used[key] {
			orphans = append(orphans, key)
		}
	}
	sort.Strings(orphans)
	return orphans
}

// writeChanges は確定した書き換えを反映する。dryRun=true は差分の一覧を非ゼロ終了で報告する。
func writeChanges(root string, changes map[string]string, dryRun bool) error {
	paths := make([]string, 0, len(changes))
	for f := range changes {
		paths = append(paths, f)
	}
	sort.Strings(paths)

	if dryRun {
		if len(paths) > 0 {
			rels := make([]string, 0, len(paths))
			for _, p := range paths {
				rels = append(rels, relTo(root, p))
			}
			return xerrors.Wrap(errEgressDrift, "make egress-apply してコミットしてください: "+strings.Join(rels, ", "))
		}
		log.Printf("✅ 全ジョブの bullfrog の step の三つ組が %s と生成の形どおりです", ssotFile)

		return nil
	}
	if err := atomicwrite.Apply(changes, filePerm); err != nil {
		return err
	}

	for _, f := range paths {
		log.Printf("  updated %s", relTo(root, f))
	}
	log.Printf("✅ %d ファイルへ反映しました", len(paths))

	return nil
}

func relTo(root, p string) string {
	if r, err := filepath.Rel(root, p); err == nil {
		return r
	}
	return p
}
