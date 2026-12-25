package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"scripts/lib/checksdecl"
	"scripts/lib/checktriggers"
	"scripts/lib/workflow"
	"scripts/lib/xerrors"
)

var (
	errBranchSet  = xerrors.New("workflow の分岐の集合を生成できません")
	errRefLiteral = xerrors.New("workflow の式が ref を宣言から生成していない文字列と比べています（印 `# branch-set:` で生成してください）")
	errExpression = xerrors.New("workflow の式を読めません")
	errSetDrift   = xerrors.New("workflow の印 `# branch-set:` の行が branches.json からずれています（make repo-settings-apply）")

	// branchesLine は、起動条件の branches / branches-ignore のキーの行。
	branchesLine = regexp.MustCompile(`^(\s*)(?:"branches(?:-ignore)?"|'branches(?:-ignore)?'|branches(?:-ignore)?)[ \t]*:(.*)$`)
	// branchesLoose は、branchesLine が読めない書き方も拾う。数が食い違えば、読めない形がある。
	branchesLoose = regexp.MustCompile(`branches(?:-ignore)?["']?\s*:`)
	ifLine        = regexp.MustCompile(`^(\s*)(?:-\s+)?(?:"if"|'if'|if)[ \t]*:(.*)$`)
	startsCtx     = regexp.MustCompile(`startsWith\((` + workflow.RefContext.String() + `),`)
)

// renderBranchSets は、印 `# branch-set: <集合>` を持つ行を、分岐のパターンの宣言から生成し直します
// （ADR-0603 決定2-3）。対象は .github/workflows の workflow で、印を置けるのは on.<event>.branches(-ignore) の
// キーの行と、if: の行である。印の無い branches(-ignore) の一覧は、apply の workflow の on.push.branches
// （[renderApplyTriggers] が生成する）のほかはエラーにする —— 宣言の外にパターンが残る。applyPaths は
// apply の workflow の root からの位置で、そこに印を置くこともエラーにする。書き込みはしない。
func renderBranchSets(root string, b branches, applyPaths []string) ([]workflowEdit, int, error) {
	dir := filepath.Join(root, workflowsDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, 0, xerrors.Wrapf(err, readFailedFormat, workflowsDir)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	var (
		edits    []workflowEdit
		marks    int
		triggers map[string]checktriggers.Regions
	)
	for _, path := range workflow.SelectFiles(names, dir) {
		src, err := os.ReadFile(filepath.Clean(path))
		if err != nil {
			return nil, 0, xerrors.Wrapf(err, readFailedFormat, path)
		}
		rel, _ := filepath.Rel(root, path)
		if checktriggers.HasMarker(src) {
			if triggers == nil {
				if triggers, err = checkTriggers(root, b); err != nil {
					return nil, 0, err
				}
			}
			if err := sameTriggers(src, filepath.Base(path), triggers); err != nil {
				return nil, 0, xerrors.Wrapf(err, "%s", rel)
			}
		}
		rendered, n, err := renderSetLines(string(src), b, slices.Contains(applyPaths, rel))
		if err != nil {
			return nil, 0, xerrors.Wrapf(err, "%s", rel)
		}
		marks += n
		if n > 0 {
			edits = append(edits, workflowEdit{path: rel, current: string(src), rendered: rendered})
		}
	}
	return edits, marks, nil
}

// checkTriggers は、root の検査の宣言と分岐の宣言 b から、check-triggers の区間を持つ workflow とその本文を返します。
func checkTriggers(root string, b branches) (map[string]checktriggers.Regions, error) {
	raw, err := os.ReadFile(filepath.Join(filepath.Clean(root), checksdecl.File))
	if err != nil {
		return nil, xerrors.Wrapf(err, readFailedFormat, checksdecl.File)
	}
	d, err := checksdecl.Parse(raw)
	if err != nil {
		return nil, xerrors.Wrapf(err, "%s", checksdecl.File)
	}
	return checktriggers.Render(d, b, checktriggers.Events())
}

// sameTriggers は、workflow のファイル file の本文 src の check-triggers の区間が、生成した want と同じことを確かめます。
// [renderSetLines] は区間を読まずに残すので、手で書いた branches を印で囲む抜け道をここで塞ぐ。
func sameTriggers(src []byte, file string, want map[string]checktriggers.Regions) error {
	got, err := checktriggers.Extract(src)
	if err != nil {
		return xerrors.Join(errBranchSet, err)
	}
	if w, ok := want[file]; !ok || got != w {
		return xerrors.Wrap(errBranchSet, "check-triggers の区間が宣言から生成したものと違います（make check-triggers-apply）")
	}
	return nil
}

// renderSetLines は、1つの workflow の印を持つ行を生成し直した本文と、印の数を返します。isApply は apply の
// workflow であることで、そのとき on.push.branches は印を持たずに [renderApplyTriggers] が生成する。check-triggers の印の
// 間（検査の workflow の起動条件）は scripts/lib/checktriggers が生成するので、読まずにそのまま残す。
func renderSetLines(src string, b branches, isApply bool) (string, int, error) {
	r := &setLineRenderer{lines: strings.Split(src, "\n"), b: b, isApply: isApply}
	if isApply {
		start, _, err := pushBranchesItems(r.lines)
		if err != nil {
			return "", 0, err
		}
		r.applyStart = start - 1
	}
	begin, end, generated, err := checktriggers.OnRegion([]byte(src))
	if err != nil {
		return "", 0, xerrors.Join(errBranchSet, err)
	}
	loose := 0
	for i := 0; i < len(r.lines); {
		if generated && i == begin-1 {
			r.out = append(r.out, r.lines[i:end]...)
			i = end
			continue
		}
		code, comment := workflow.StripComment(r.lines[i])
		if branchesLoose.MatchString(code) {
			loose++
		}
		next, err := r.line(i, code, comment)
		if err != nil {
			return "", 0, err
		}
		i = next
	}
	if r.keys != loose {
		return "", 0, xerrors.Wrapf(errBranchSet, "branches のキーを %d 件読みましたが、字面では %d 件あります。読めない書き方があります", r.keys, loose)
	}
	return strings.Join(r.out, "\n"), r.marks, nil
}

// setLineRenderer は、[renderSetLines] が1つの workflow を読む途中の状態。applyStart は、apply の workflow の
// on.push.branches のキーの行の位置である。
type setLineRenderer struct {
	lines      []string
	b          branches
	isApply    bool
	applyStart int
	out        []string
	marks      int
	keys       int
}

// line は、i 行目（コメントを除いた字面 code とコメント comment）を生成し直して out へ足し、次に読む行の位置を
// 返します。印を置けない行の印は失敗する。
func (r *setLineRenderer) line(i int, code, comment string) (int, error) {
	mark := ""
	if m := workflow.SetMarker.FindStringSubmatch(comment); m != nil && strings.TrimSpace(code) != "" {
		mark = m[1]
	}
	if mark != "" && r.isApply {
		return 0, xerrors.Wrapf(errBranchSet, "%d 行目: apply の workflow には印を置けません（起動条件は job の environment から生成します）", i+1)
	}
	switch {
	case branchesLine.MatchString(code):
		r.keys++
		return r.branchesKey(i, code, mark)
	case mark != "" && ifLine.MatchString(code):
		rendered, err := renderIfLine(code, r.b, mark)
		if err != nil {
			return 0, xerrors.Wrapf(err, "%d 行目", i+1)
		}
		r.out = append(r.out, rendered+comment)
		r.marks++
	case mark != "":
		return 0, xerrors.Wrapf(errBranchSet, "%d 行目: 印は branches か if: の行にだけ置けます", i+1)
	default:
		r.out = append(r.out, r.lines[i])
	}
	return i + 1, nil
}

// branchesKey は、i 行目の branches のキーの行と、その下の一覧を集合 mark の展開で生成し直して out へ足し、一覧の
// 次の行の位置を返します。印の無いキーは、apply の workflow の on.push.branches のほかは失敗する。
func (r *setLineRenderer) branchesKey(i int, code, mark string) (int, error) {
	if mark == "" {
		if r.isApply && i == r.applyStart {
			r.out = append(r.out, r.lines[i])
			return i + 1, nil
		}
		return 0, xerrors.Wrapf(errBranchSet, "%d 行目: 印 `# branch-set: <集合>` の無い branches の一覧があります", i+1)
	}
	items, next, err := renderBranchesItems(r.lines, i, code, r.b, mark)
	if err != nil {
		return 0, err
	}
	r.out = append(r.out, r.lines[i])
	r.out = append(r.out, items...)
	r.marks++
	return next, nil
}

// renderBranchesItems は、at 行の branches のキーの下の一覧を、集合 set の展開で置き換えた行と、一覧の次の行の
// 位置を返します。キーはブロック形式の一覧でなければならない。
func renderBranchesItems(lines []string, at int, code string, b branches, set string) ([]string, int, error) {
	m := branchesLine.FindStringSubmatch(code)
	if strings.TrimSpace(m[2]) != "" {
		return nil, 0, xerrors.Wrapf(errBranchSet, "%d 行目: branches はブロック形式の一覧で書いてください", at+1)
	}
	patterns, err := triggerPatterns(b, set)
	if err != nil {
		return nil, 0, xerrors.Wrapf(err, "%d 行目", at+1)
	}
	indent := len(m[1])
	pad := strings.Repeat(" ", indent+2)
	end := at + 1
	for j := at + 1; j < len(lines); j++ {
		l := lines[j]
		switch {
		case strings.HasPrefix(l, pad+"- "):
			end = j + 1
		case blankOrComment.MatchString(l):
		case len(l)-len(strings.TrimLeft(l, " ")) <= indent:
			j = len(lines)
		default:
			return nil, 0, xerrors.Wrapf(errBranchSet, "%d 行目が branches の要素ではありません", j+1)
		}
	}
	if end == at+1 {
		return nil, 0, xerrors.Wrapf(errBranchSet, "%d 行目: branches に要素がありません", at+1)
	}
	// 一覧は丸ごと生成し直すので、中のコメントは残せない。黙って消さずに止める。
	for j := at + 1; j < end; j++ {
		if _, comment := workflow.StripComment(lines[j]); comment != "" {
			return nil, 0, xerrors.Wrapf(errBranchSet, "%d 行目: 印の付いた branches の一覧の中にはコメントを置けません", j+1)
		}
	}
	// 名前は YAML の文字列として読ませる。素のままだと null や数に読まれる名前がある。
	out := make([]string, 0, len(patterns))
	for _, p := range patterns {
		out = append(out, pad+"- '"+strings.ReplaceAll(p, "'", "''")+"'")
	}
	return out, end, nil
}

// renderIfLine は、if: の行の式のうち、集合 set を名指す項1つを宣言から生成し直します。deploy は
// contains(fromJSON('[...]'), <ref>) の配列を、lines は (startsWith(<ref>, '<prefix>') || ...) の群を書き換える。
func renderIfLine(code string, b branches, set string) (string, error) {
	// 生成する項は `"` と `'` を含むので、引用符のスカラーの中へは置けない。
	if m := ifLine.FindStringSubmatch(code); m != nil {
		if v := strings.TrimSpace(m[2]); strings.HasPrefix(v, `"`) || strings.HasPrefix(v, "'") {
			return "", xerrors.Wrap(errBranchSet, "印の付いた if: の値は引用符で囲めません")
		}
	}
	switch set {
	case setDeploy:
		return renderDeploySet(code, b)
	case setLines:
		return renderLinesSet(code, b)
	}
	return "", xerrors.Wrapf(errBranchSet, "if: の行に置ける印は %s と %s です（%q）", setDeploy, setLines, set)
}

// renderDeploySet は、if: の行の contains(fromJSON('[...]'), <ref>) の配列を、デプロイブランチの名前で書き換えます。
// その項がちょうど1つでなければ失敗する。
func renderDeploySet(code string, b branches) (string, error) {
	found := workflow.ContainsSet.FindAllStringSubmatchIndex(code, -1)
	if len(found) != 1 {
		return "", xerrors.Wrapf(errBranchSet, "印 deploy の行には contains(fromJSON('[...]'), <ref>) がちょうど1つ要ります（%d 件）", len(found))
	}
	array, err := jsonArray(b.DeployNames())
	if err != nil {
		return "", err
	}
	f := found[0]
	return code[:f[2]] + array + code[f[3]:], nil
}

// renderLinesSet は、if: の行の (startsWith(<ref>, '<prefix>') || ...) の群を、線の接頭辞で書き換えます。群が
// ちょうど1つでないとき、群が別の context を比べるとき、接頭辞が0件のときは失敗する。
func renderLinesSet(code string, b branches) (string, error) {
	found := workflow.PrefixGroup.FindAllStringIndex(code, -1)
	if len(found) != 1 {
		return "", xerrors.Wrapf(errBranchSet, "印 lines の行には (startsWith(<ref>, '<接頭辞>') || ...) の群がちょうど1つ要ります（%d 件）", len(found))
	}
	f := found[0]
	group := code[f[0]:f[1]]
	var ctx string
	for _, m := range startsCtx.FindAllStringSubmatch(group, -1) {
		if ctx != "" && !strings.EqualFold(m[1], ctx) {
			return "", xerrors.Wrapf(errBranchSet, "startsWith の群が別の context（%s と %s）を比べています", ctx, m[1])
		}
		if ctx == "" {
			ctx = m[1]
		}
	}
	prefixes := b.Lines.Prefixes()
	if len(prefixes) == 0 {
		return "", xerrors.Wrap(errBranchSet, "集合 lines の展開が0件です")
	}
	return code[:f[0]] + prefixExpression(ctx, prefixes) + code[f[1]:], nil
}

func prefixExpression(ctx string, prefixes []string) string {
	terms := make([]string, 0, len(prefixes))
	for _, p := range prefixes {
		terms = append(terms, "startsWith("+ctx+", '"+p+"')")
	}
	return "(" + strings.Join(terms, " || ") + ")"
}

// jsonArray は、名前を Actions の式の fromJSON に渡す JSON の配列の字面で返します。
func jsonArray(names []string) (string, error) {
	if len(names) == 0 {
		return "", xerrors.Wrap(errBranchSet, "集合の展開が0件です")
	}
	quoted := make([]string, 0, len(names))
	for _, n := range names {
		quoted = append(quoted, `"`+n+`"`)
	}
	return "[" + strings.Join(quoted, ", ") + "]", nil
}

const actionsDir = ".github/actions"

var (
	exprOpen = regexp.MustCompile(`\$\{\{`)
	ifLoose  = regexp.MustCompile(`(?:^|[\s{,-])["']?if["']?\s*:`)
	// blockScalar は、値がブロックスカラーで始まる行（コメントを除いた字面）。キーの値か列の要素で、アンカーと
	// タグが前に付いてもよい。
	blockScalar = regexp.MustCompile(`(?:^|[:\s-])[ \t]*(?:[&!]\S*[ \t]+)*[|>][-+0-9]*[ \t]*$`)
	// explicitKey は、明示的なキー（`? `）で始まる行。キーと値が別の行に分かれ、if: を見分けられない。
	explicitKey = regexp.MustCompile(`^[ \t]*(?:-[ \t]+)*\?(?:[ \t]|$)`)
	// singleQuotedValue は、行のキーの桁からの、一重引用符のスカラーで始まる値の手前まで（キーと `: `）と、その引用符。
	singleQuotedValue = regexp.MustCompile(`^(?:(?:"(?:[^"\\]|\\.)*"|'(?:[^']|'')*'|[^\s'"#][^:]*?)[ \t]*:[ \t]+)?'`)
	// singleQuotedKey は、一重引用符のスカラーがキーであること（後ろに `:` が続く）。
	singleQuotedKey = regexp.MustCompile(`^'(?:[^']|'')*'[ \t]*:(?:[ \t]|$)`)
)

// checkRefLiterals は、workflow と composite action の式（`${{ }}` と if: の値）が、ブランチの名前か ref を
// 値に持つ値を、式の中で作った文字列と比べていないことを確かめます（ADR-0603 検証方法。判定は
// [refComparisons]）。印 `# branch-set:` の行では、生成した項（[renderIfLine] が書き換える部分）だけを除いて
// 見る。読んだ式の数を返す。対象のファイルか式が1件も無いとき、`${{` と if: のキーの字面の数が読めた数と
// 食い違うとき、式として読めないものがあるときは失敗する。
func checkRefLiterals(root string) (int, error) {
	files, err := expressionFiles(root)
	if err != nil {
		return 0, err
	}
	if len(files) == 0 {
		return 0, xerrors.Wrapf(errExpression, "%s と %s に対象のファイルがありません", workflowsDir, actionsDir)
	}
	total := 0
	var findings []string
	for _, path := range files {
		src, err := os.ReadFile(filepath.Clean(path))
		if err != nil {
			return 0, xerrors.Wrapf(err, readFailedFormat, path)
		}
		rel, _ := filepath.Rel(root, path)
		exprs, err := expressions(string(src))
		if err != nil {
			return 0, xerrors.Wrapf(err, "%s", rel)
		}
		total += len(exprs)
		for _, e := range exprs {
			terms, err := refComparisons(e.text)
			if err != nil {
				return 0, xerrors.Wrapf(err, "%s:%d", rel, e.line)
			}
			for _, term := range terms {
				findings = append(findings, fmt.Sprintf("%s:%d: %s", rel, e.line, term))
			}
		}
	}
	if total == 0 {
		return 0, xerrors.Wrap(errExpression, "式を1件も読めませんでした")
	}
	if len(findings) > 0 {
		return 0, xerrors.Wrapf(errRefLiteral, "%s", strings.Join(findings, "; "))
	}
	return total, nil
}

func expressionFiles(root string) ([]string, error) {
	dir := filepath.Join(root, workflowsDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, xerrors.Wrapf(err, readFailedFormat, workflowsDir)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	files := workflow.SelectFiles(names, dir)
	actions := filepath.Join(root, actionsDir)
	err = filepath.WalkDir(actions, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && (d.Name() == "action.yml" || d.Name() == "action.yaml") {
			files = append(files, path)
		}
		return nil
	})
	if err != nil && !xerrors.Is(err, fs.ErrNotExist) {
		return nil, xerrors.Wrapf(err, readFailedFormat, actionsDir)
	}
	return files, nil
}

type expression struct {
	line int
	text string
}

// expressions は、YAML の本文から式を取り出します。if: の値は1つの式で、折り返した plain・引用符のスカラーと
// ブロックスカラーを含む。ほかの行は、その中の `${{ }}` が式である。ブロックスカラーの本文は Actions が評価する
// 文字列なので、`#` を含めて生のまま読む。それ以外のコメントは読まない。印 `# branch-set:` の if: の行は、生成した
// 項を除く。
func expressions(src string) ([]expression, error) {
	s := &exprScanner{lines: strings.Split(src, "\n")}
	for i := 0; i < len(s.lines); {
		next, err := s.line(i)
		if err != nil {
			return nil, err
		}
		i = next
	}
	if s.opens != s.readOpens {
		return nil, xerrors.Wrapf(errExpression, "`${{` を %d 件読みましたが、字面では %d 件あります。閉じていない式があります", s.readOpens, s.opens)
	}
	if s.ifs != s.readIfs {
		return nil, xerrors.Wrapf(errExpression, "if: を %d 件読みましたが、字面では %d 件あります。読めない書き方があります", s.readIfs, s.ifs)
	}
	return s.out, nil
}

// exprScanner は、[expressions] が読んだ式と、字面から数えた `${{` と if: の件数（opens・ifs）と、式として読んだ
// 件数（readOpens・readIfs）を持つ。
type exprScanner struct {
	lines      []string
	out        []expression
	opens, ifs int
	readOpens  int
	readIfs    int
}

// line は、i 行目から始まる値の式を読み、次に読む行の位置を返します。明示的なキーの行は失敗する。
func (s *exprScanner) line(i int) (int, error) {
	code, comment := workflow.StripComment(s.lines[i])
	if strings.TrimSpace(code) == "" {
		return i + 1, nil
	}
	s.opens += len(exprOpen.FindAllString(code, -1))
	if ifLoose.MatchString(code) {
		s.ifs++
	}
	if explicitKey.MatchString(code) {
		return 0, xerrors.Wrapf(errExpression, "%d 行目: 明示的なキー（`? `）の書き方は読めません", i+1)
	}
	col := keyColumn(code)
	m := ifLine.FindStringSubmatch(code)
	if m == nil {
		return s.plainLine(i, code, col)
	}
	return s.ifValue(i, code, comment, strings.TrimSpace(m[2]), col)
}

// plainLine は、if: でない i 行目の値の中の `${{ }}` を式として読みます。値がブロックスカラーなら、その本文の
// 中の `${{ }}` も読み、本文の次の行の位置を返す。
func (s *exprScanner) plainLine(i int, code string, col int) (int, error) {
	value, err := unquotedValue(code, col)
	if err != nil {
		return 0, xerrors.Wrapf(err, "%d 行目", i+1)
	}
	for _, e := range exprSpans(value) {
		s.out = append(s.out, expression{line: i + 1, text: e})
		s.readOpens++
	}
	if !blockScalar.MatchString(code) {
		return i + 1, nil
	}
	body, next := blockBody(s.lines, i+1, blockColumn(code, col))
	for j, l := range body {
		s.opens += len(exprOpen.FindAllString(l, -1))
		for _, e := range exprSpans(l) {
			s.out = append(s.out, expression{line: i + 2 + j, text: e})
			s.readOpens++
		}
	}
	return next, nil
}

// ifValue は、i 行目の if: の値 value（ブロックスカラーなら本文、そうでなければ続きの行と合わせたもの）を1つの式と
// して読み、値の次の行の位置を返します。印 `# branch-set:` の行は、生成した項を除く。
func (s *exprScanner) ifValue(i int, code, comment, value string, col int) (int, error) {
	s.readIfs++
	at := i + 1
	var next int
	if blockScalar.MatchString(code) {
		var body []string
		body, next = blockBody(s.lines, i+1, col)
		// opens と readOpens を同じ字面から数えるので、ここは突き合わせにならない。本文はまるごと1つの式として
		// 読むので、閉じない `${{` や包みの外の字面は refComparisons の exprBody が失敗させる。
		for _, l := range body {
			n := len(exprOpen.FindAllString(l, -1))
			s.opens += n
			s.readOpens += n
		}
		value = strings.Join(body, "\n")
	} else {
		folded, n, err := foldedScalar(s.lines, i, value, col)
		if err != nil {
			return 0, xerrors.Wrapf(err, "%d 行目", at)
		}
		for _, l := range s.lines[i+1 : n] {
			s.opens += len(exprOpen.FindAllString(l, -1))
		}
		value = folded
		s.readOpens += len(exprSpans(value))
		next = n
	}
	if mark := workflow.SetMarker.FindStringSubmatch(comment); mark != nil {
		value = workflow.WithoutGenerated(value, mark[1])
	}
	s.out = append(s.out, expression{line: at, text: value})
	return next, nil
}

// unquotedValue は、col 桁にキーか列の要素が始まる行 code の値が一重引用符のスカラーなら、YAML の文字列として
// 読んだ値を、そうでなければ code をそのまま返します。`${{` を含む一重引用符の値が1行の YAML の文字列として
// 読めなければ失敗する（行をまたぐ値と、閉じた引用符の後ろに字面が続く値）。
func unquotedValue(code string, col int) (string, error) {
	rest := code[col:]
	loc := singleQuotedValue.FindStringIndex(rest)
	if loc == nil || singleQuotedKey.MatchString(rest[loc[1]-1:]) {
		return code, nil
	}
	var m map[string]string
	if err := yaml.Unmarshal([]byte("v: "+strings.TrimSpace(rest[loc[1]-1:])), &m); err != nil {
		if strings.Contains(code, exprOpenWrap) {
			return "", xerrors.Wrapf(errExpression, "一重引用符の値を YAML の文字列として読めません: %v", err)
		}
		return code, nil
	}
	return m["v"], nil
}

// keyColumn は、行のキーが始まる桁を返します。列の要素の `- ` はキーの桁に含める。
func keyColumn(code string) int {
	rest := strings.TrimLeft(code, " ")
	col := len(code) - len(rest)
	for strings.HasPrefix(rest, "- ") {
		trimmed := strings.TrimLeft(rest[2:], " ")
		col += len(rest) - len(trimmed)
		rest = trimmed
	}
	return col
}

// blockColumn は、ブロックスカラーの本文がそれより深く字下げされる桁を返します。キーの値ならキーの桁、キーの無い
// 列の要素なら最後の `- ` の桁である。
func blockColumn(code string, col int) int {
	if strings.Contains(code[col:], ":") {
		return col
	}
	return strings.LastIndex(code[:col], "-")
}

// blockBody は、from 行からの、字下げが col より深い行と空行（ブロックスカラーの本文）と、その次の行の位置を
// 返します。本文の末尾の空行は含めない。
func blockBody(lines []string, from, col int) ([]string, int) {
	end := from
	for j := from; j < len(lines); j++ {
		l := lines[j]
		if strings.TrimSpace(l) == "" {
			continue
		}
		if len(l)-len(strings.TrimLeft(l, " ")) <= col {
			break
		}
		end = j + 1
	}
	return lines[from:end], end
}

// foldedScalar は、at 行のキーの値 first を、字下げが col より深い続きの行と合わせて1つの値にし、その次の行の
// 位置を返します。plain スカラーの続きの行のコメントは読まない。引用符で始まる値が、続きの行を合わせても
// 同じ引用符で閉じていなければ失敗する。
func foldedScalar(lines []string, at int, first string, col int) (string, int, error) {
	quote := ""
	if strings.HasPrefix(first, `"`) || strings.HasPrefix(first, "'") {
		quote = first[:1]
	}
	parts := []string{first}
	next := at + 1
	for j := at + 1; j < len(lines); j++ {
		l := lines[j]
		if strings.TrimSpace(l) == "" {
			continue
		}
		if len(l)-len(strings.TrimLeft(l, " ")) <= col {
			break
		}
		if quote == "" {
			l, _ = workflow.StripComment(l)
		}
		parts = append(parts, strings.TrimSpace(l))
		next = j + 1
	}
	value := strings.Join(parts, " ")
	if quote != "" && (len(value) < 2 || !strings.HasSuffix(value, quote)) {
		return "", 0, xerrors.Wrap(errExpression, "引用符の if: の値が閉じていません")
	}
	return value, next, nil
}
