// Package main は、シェルの変数の参照が波括弧を持たず、その直後に ASCII の外の文字が続く形を落とします。
//
// `$cred（` のような参照は、変数の名前に使える文字を利用者の locale の判定に任せる。macOS の bash は
// 全角の文字の1バイト目を名前の続きと読み、`set -u` の下で「unbound variable」で落ちる。Linux の
// bash は名前を ASCII で切るので、CI では緑のまま手元でだけ壊れる。shellcheck はこの形を指摘しない。
// 直し方は `${cred}（` の1つだけである。
//
// 対象は、シェルとして走る3つの置き場である。
//
//   - Makefile と *.mk —— レシピ・define・代入のすべての行。make を通った後にシェルの `$` になるのは
//     `$$` だけなので、`$$name` の形だけを見る。
//   - *.sh —— 隠しディレクトリ（.claude・.codex）を含む。
//   - workflow の jobs.*.steps[] と、action.yml の runs.steps[] の run のうち、shell が bash か sh のもの。
//
// どれも .git・node_modules・vendor・tmp の外である。展開されない場所 —— シングルクォートの中、
// コメント、`\$`、引用符付きの区切り語のヒアドキュメント —— は見ない。
package main

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"scripts/lib/lintreport"
	"scripts/lib/xerrors"
)

// 走査から外すディレクトリ名。shell-lint と同じく、依存の取得物・VCS の内部・作業の置き場である。
var skippedDirs = []string{".git", "node_modules", "vendor", "tmp"}

const workflowsDir = ".github/workflows/"

var (
	errFindings          = xerrors.New("波括弧の無い変数の直後に ASCII の外の文字があります")
	errNoTargets         = xerrors.New("走査対象が1件もありません")
	errYAMLParse         = xerrors.New("YAML として読めません")
	errMultipleDocuments = xerrors.New("YAML に複数のドキュメントがあります。--- の後は検査されません")
	errFoldedRun         = xerrors.New("run にブロック折り畳み（>）は使えません。行を写し戻せないので、リテラル（|）で書いてください")
	errRunNotString      = xerrors.New("run の値が文字列ではありません")
)

// kind は、本文をどの文法で読むかである。
type kind int

const (
	kindShell kind = iota
	kindMake
)

// targets は、種別ごとの走査対象のリポジトリ相対パスである。
type targets struct {
	make, shell, yaml []string
}

// ref は、本文の中の違反1件である。line は本文の先頭を0とする行である。
type ref struct {
	line int
	name string
}

func main() {
	log.SetFlags(0)
	if err := run(os.Getwd, os.Stdout); err != nil {
		log.Fatalf("❌ shell-brace-lint: %v", err)
	}
}

// run は wd の木を走査し、違反を out へ書きます。
func run(wd func() (string, error), out io.Writer) error {
	root, err := wd()
	if err != nil {
		return xerrors.Wrap(err, "作業ディレクトリ")
	}
	t, err := collect(root)
	if err != nil {
		return err
	}
	for _, c := range []struct {
		name  string
		files []string
	}{{"Makefile と *.mk", t.make}, {"*.sh", t.shell}, {"workflow と action の YAML", t.yaml}} {
		if len(c.files) == 0 {
			return xerrors.Wrap(errNoTargets, c.name)
		}
	}

	var findings []lintreport.Finding
	for _, file := range t.make {
		got, err := checkFile(root, file, kindMake)
		if err != nil {
			return err
		}
		findings = append(findings, got...)
	}
	for _, file := range t.shell {
		got, err := checkFile(root, file, kindShell)
		if err != nil {
			return err
		}
		findings = append(findings, got...)
	}
	runs, skipped := 0, 0
	for _, file := range t.yaml {
		got, n, s, err := checkYAML(root, file)
		if err != nil {
			return err
		}
		runs += n
		skipped += s
		findings = append(findings, got...)
	}
	if runs == 0 {
		return xerrors.Wrap(errNoTargets, "シェルの run")
	}

	if len(findings) > 0 {
		lintreport.Sort(findings)
		fmt.Fprintln(out, lintreport.Format(findings))
		return xerrors.Wrapf(errFindings, "%d 件。`$name` を `${name}` に直す", len(findings))
	}
	fmt.Fprintf(out, "✅ shell-brace-lint: make %d・シェル %d・YAML %d ファイル（シェルの run %d 件、ほかの shell %d 件）を検査しました\n",
		len(t.make), len(t.shell), len(t.yaml), runs, skipped)
	return nil
}

// collect は root の下の走査対象を種別ごとに昇順で返します。
func collect(root string) (targets, error) {
	var t targets
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if path != root && slices.Contains(skippedDirs, entry.Name()) {
				return fs.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return xerrors.Wrap(err, "rel")
		}
		rel = filepath.ToSlash(rel)
		name := entry.Name()
		switch {
		case name == "Makefile" || strings.HasSuffix(name, ".mk"):
			t.make = append(t.make, rel)
		case strings.HasSuffix(name, ".sh"):
			t.shell = append(t.shell, rel)
		case name == "action.yml" || name == "action.yaml" || isWorkflow(rel):
			t.yaml = append(t.yaml, rel)
		}
		return nil
	})
	if err != nil {
		return targets{}, xerrors.Wrap(err, "walk")
	}
	slices.Sort(t.make)
	slices.Sort(t.shell)
	slices.Sort(t.yaml)
	return t, nil
}

// isWorkflow は、rel が .github/workflows の直下の YAML かを返します。
func isWorkflow(rel string) bool {
	name, ok := strings.CutPrefix(rel, workflowsDir)
	return ok && !strings.Contains(name, "/") && isYAML(name)
}

func isYAML(name string) bool {
	return strings.HasSuffix(name, ".yaml") || strings.HasSuffix(name, ".yml")
}

// checkFile は1つの make かシェルのファイルを検査します。
func checkFile(root, file string, k kind) ([]lintreport.Finding, error) {
	body, err := os.ReadFile(filepath.Join(root, file)) //nolint:gosec // G304: collect が root の下から得たパスだけ
	if err != nil {
		return nil, xerrors.Wrap(err, "read "+file)
	}
	var findings []lintreport.Finding
	for _, r := range bareRefs(string(body), k) {
		findings = append(findings, finding(file, r.line+1, r.name, k))
	}
	return findings, nil
}

// checkYAML は1つの YAML のシェルの run を検査し、違反と、検査した run の件数と、shell がシェルでないので
// 見なかった run の件数を返します。
func checkYAML(root, file string) ([]lintreport.Finding, int, int, error) {
	body, err := os.ReadFile(filepath.Join(root, file)) //nolint:gosec // G304: collect が root の下から得たパスだけ
	if err != nil {
		return nil, 0, 0, xerrors.Wrap(err, "read "+file)
	}
	doc, err := singleDocument(file, body)
	if err != nil {
		return nil, 0, 0, err
	}
	steps, err := shellSteps(file, doc, isWorkflow(file))
	if err != nil {
		return nil, 0, 0, err
	}
	var findings []lintreport.Finding
	runs, skipped := 0, 0
	for _, s := range steps {
		if !isShell(s.shell) {
			skipped++
			continue
		}
		runs++
		first := s.run.Line
		if s.run.Style == yaml.LiteralStyle {
			first++
		}
		for _, r := range bareRefs(s.run.Value, kindShell) {
			findings = append(findings, finding(file, first+r.line, r.name, kindShell))
		}
	}
	return findings, runs, skipped, nil
}

// singleDocument は body を1つの YAML のドキュメントとして読みます。2つ目のドキュメントは
// yaml.Unmarshal が黙って捨てるので、読み取りの誤りと同じに落とす。
func singleDocument(file string, body []byte) (*yaml.Node, error) {
	dec := yaml.NewDecoder(bytes.NewReader(body))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		if xerrors.Is(err, io.EOF) {
			return &doc, nil
		}
		return nil, xerrors.Wrap(xerrors.Join(errYAMLParse, err), file)
	}
	var next yaml.Node
	switch err := dec.Decode(&next); {
	case err == nil:
		return nil, xerrors.Wrap(errMultipleDocuments, file)
	case xerrors.Is(err, io.EOF):
		return &doc, nil
	default:
		return nil, xerrors.Wrap(xerrors.Join(errYAMLParse, err), file)
	}
}

// step は、run を持つ step の本文と、適用される shell である。
type step struct {
	run   *yaml.Node
	shell string
}

// stepList は、step の列と、その step に shell が無いときに適用される shell である。
type stepList struct {
	steps *yaml.Node
	shell string
}

// shellSteps は、workflow なら jobs.*.steps[]、action なら runs.steps[] の、run を持つ step を返します。
// shell は step の shell、無ければ job と workflow の defaults.run.shell、どれも無ければ bash である。
func shellSteps(file string, doc *yaml.Node, workflow bool) ([]step, error) {
	root := value(doc)
	if len(doc.Content) > 0 {
		root = value(doc.Content[0])
	}
	var steps []step
	for _, l := range stepLists(root, workflow) {
		got, err := listSteps(file, l)
		if err != nil {
			return nil, err
		}
		steps = append(steps, got...)
	}
	return steps, nil
}

// stepLists は、workflow なら job ごとの、action なら runs の step の列を返します。
func stepLists(root *yaml.Node, workflow bool) []stepList {
	if !workflow {
		return []stepList{{field(field(root, "runs"), "steps"), "bash"}}
	}
	top := defaultShell(root, "bash")
	jobs := field(root, "jobs")
	if jobs == nil || jobs.Kind != yaml.MappingNode {
		return nil
	}
	var lists []stepList
	for i := 1; i < len(jobs.Content); i += 2 {
		job := value(jobs.Content[i])
		lists = append(lists, stepList{field(job, "steps"), defaultShell(job, top)})
	}
	return lists
}

// listSteps は、l の step の列のうち run を持つ step を返します。列でなければ何も返さない。
func listSteps(file string, l stepList) ([]step, error) {
	if l.steps == nil || l.steps.Kind != yaml.SequenceNode {
		return nil, nil
	}
	var steps []step
	for _, item := range l.steps.Content {
		s, ok, err := runStep(file, item, l.shell)
		if err != nil {
			return nil, err
		}
		if ok {
			steps = append(steps, s)
		}
	}
	return steps, nil
}

// runStep は、item が run を持つなら、その step と真を返します。shell は item の shell、無ければ fallback である。
func runStep(file string, item *yaml.Node, fallback string) (step, bool, error) {
	item = value(item)
	r := field(item, "run")
	if r == nil {
		return step{}, false, nil
	}
	if r.Kind != yaml.ScalarNode || r.ShortTag() != "!!str" {
		return step{}, false, xerrors.Wrapf(errRunNotString, "%s:%d", file, r.Line)
	}
	if r.Style&yaml.FoldedStyle != 0 {
		return step{}, false, xerrors.Wrapf(errFoldedRun, "%s:%d", file, r.Line)
	}
	shell := fallback
	if sh := field(item, "shell"); sh != nil {
		shell = sh.Value
	}
	return step{run: r, shell: shell}, true, nil
}

// defaultShell は node の defaults.run.shell を、無ければ fallback を返します。
func defaultShell(node *yaml.Node, fallback string) string {
	if s := field(field(field(node, "defaults"), "run"), "shell"); s != nil {
		return s.Value
	}
	return fallback
}

// field は、対応表 node の key の値を alias を解いて返します。無ければ nil である。
func field(node *yaml.Node, key string) *yaml.Node {
	node = value(node)
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return value(node.Content[i+1])
		}
	}
	return nil
}

// value は alias を参照先へ解きます。
func value(node *yaml.Node) *yaml.Node {
	for node != nil && node.Kind == yaml.AliasNode {
		node = node.Alias
	}
	return node
}

// isShell は、GitHub Actions の shell の値がシェル（bash か sh）かを返します。`bash {0}` の形も含む。
func isShell(shell string) bool {
	fields := strings.Fields(shell)
	if len(fields) == 0 {
		return false
	}
	name := filepath.Base(fields[0])
	return name == "bash" || name == "sh"
}

func finding(file string, line int, name string, k kind) lintreport.Finding {
	prefix := "$"
	if k == kindMake {
		prefix = "$$"
	}
	return lintreport.Finding{File: file, Line: line, Message: fmt.Sprintf("%s%s の直後が ASCII の外の文字です。%s{%s} と書く", prefix, name, prefix, name)}
}

// heredoc は、読み終えた行の後から始まるヒアドキュメントの区切り語である。
type heredoc struct {
	delim     string
	quoted    bool
	stripTabs bool
}

// frame は、引用の状態である。`$(` の中は外の引用と独立に読むので、入れ子ごとに1つ持つ。depth は、
// その中で開いたままの `(`（サブシェル）の数で、`$(` を閉じる `)` と区別する。arith は `$((` の中である。
// pending は、このフレームで宣言し、本文をまだ読んでいないヒアドキュメントである。
type frame struct {
	single, double bool
	depth          int
	arith          bool
	pending        []heredoc
}

// bareRefs は、本文 text の中の波括弧の無い変数の参照のうち、直後が ASCII の外の文字であるものを返します。
// k が kindMake なら、`$$` をシェルの `$` と読み、`$` 1つは make の参照として飛ばす。make の行は、
// 行末の `\` で続く行を除いて、行ごとに別のシェルとして読む（引用の状態を持ち越さない）。
func bareRefs(text string, k kind) []ref {
	s := &scanner{text: text, k: k, stack: []frame{{}}, wordStart: true}
	for ; s.i < len(text); s.i++ {
		if !s.step() {
			break
		}
	}
	return s.refs
}

// scanner は、bareRefs の読み取りの状態である。i は読んでいる位置、line は本文の先頭を0とする行、
// wordStart は i が語の頭か、stack は引用のフレームの入れ子である。
type scanner struct {
	text      string
	k         kind
	i, line   int
	wordStart bool
	stack     []frame
	refs      []ref
}

// step は、位置 i の1文字と、それが伴う文字を読み、最後に読んだ文字の位置に i を置きます。読み続けるなら
// 真を返す。
func (s *scanner) step() bool {
	c := s.text[s.i]
	if c == '\n' {
		s.newline()
		return true
	}
	fr := &s.stack[len(s.stack)-1]
	if fr.single {
		if c == '\'' {
			fr.single = false
		}
		s.wordStart = false
		return true
	}
	switch c {
	case '\\':
		s.backslash()
	case '\'':
		if !fr.double {
			fr.single = true
		}
		s.wordStart = false
	case '"':
		fr.double = !fr.double
		s.wordStart = false
	case '#':
		return s.comment(fr)
	case '(':
		if !fr.double {
			fr.depth++
		}
		s.wordStart = !fr.double
	case ' ', '\t', ';', '&', '|':
		s.wordStart = !fr.double
	case ')':
		s.closeParen(fr)
	case '<':
		s.redirect(fr)
	case '$':
		s.dollar()
	default:
		s.wordStart = false
	}
	return true
}

// newline は改行を読みます。make では行の継続でなければ引用の状態を捨て、シェルでは読み終えた行で
// 宣言したヒアドキュメントの本文を読み、その違反を集める。
func (s *scanner) newline() {
	s.line++
	s.wordStart = true
	if s.k == kindMake {
		// 行末の `\` で続く行は、シングルクォートの中でも同じシェルの本文である。
		if s.i == 0 || s.text[s.i-1] != '\\' {
			s.stack = []frame{{}}
		}
		return
	}
	// ヒアドキュメントの本文は、宣言したフレームの、引用の外の改行の後から始まる。
	top := &s.stack[len(s.stack)-1]
	if len(top.pending) == 0 || top.single || top.double {
		return
	}
	var body []ref
	s.i, s.line, body = heredocBodies(s.text, s.i+1, s.line, top.pending)
	s.refs = append(s.refs, body...)
	top.pending = nil
	s.i--
}

// backslash は `\` と、それが外す次の1文字を読みます。
func (s *scanner) backslash() {
	if s.i+1 < len(s.text) && s.text[s.i+1] == '\n' {
		s.line++ // 行の継続。make でも次の行は同じシェルで、語の頭かどうかも持ち越す。
		s.i++
		return
	}
	s.i++
	s.wordStart = false
}

// comment は `#` を読みます。語の頭で二重引用の外ならコメントとして行末の手前まで読み飛ばし、行末が
// 無ければ偽を返す。
func (s *scanner) comment(fr *frame) bool {
	if !s.wordStart || fr.double {
		s.wordStart = false
		return true
	}
	next := strings.IndexByte(s.text[s.i:], '\n')
	if next < 0 {
		return false
	}
	s.i += next - 1
	return true
}

// closeParen は `)` を読みます。二重引用の外で、開いたサブシェルが無ければ `$(`（算術なら `$((`）の
// フレームを閉じる。
func (s *scanner) closeParen(fr *frame) {
	s.wordStart = false
	if fr.double {
		return
	}
	switch {
	case fr.depth > 0:
		fr.depth--
	case len(s.stack) > 1:
		if fr.arith && s.i+1 < len(s.text) && s.text[s.i+1] == ')' {
			s.i++ // 算術を閉じる `))` は一組である。
		}
		s.stack = s.stack[:len(s.stack)-1]
	}
}

// redirect は `<` を読みます。here-string の `<<<` を読み飛ばし、シェルの二重引用と算術の外の
// ヒアドキュメントの宣言を fr へ積む。
func (s *scanner) redirect(fr *frame) {
	s.wordStart = false
	switch {
	case strings.HasPrefix(s.text[s.i:], "<<<"):
		s.i += 2 // here-string。引数はふつうの語として読む。
	case s.k == kindShell && !fr.double && !fr.arith && strings.HasPrefix(s.text[s.i:], "<<"):
		h, i, ok := heredocAt(s.text, s.i+2)
		s.i = i
		if ok {
			fr.pending = append(fr.pending, h)
		}
	}
}

// dollar は `$` を読みます。`$(` と `$((` はフレームを積み、波括弧の無い参照の直後が ASCII の外の文字なら
// 違反を集める。
func (s *scanner) dollar() {
	s.wordStart = false
	start, ok := s.shellDollar()
	if !ok {
		return
	}
	if start < len(s.text) && s.text[start] == '(' {
		s.openSubst(start)
		return
	}
	name := identAt(s.text, start)
	if name == "" {
		s.skipSpecial(start)
		return
	}
	end := start + len(name)
	if nonASCIIAt(s.text, end) {
		s.refs = append(s.refs, ref{line: s.line, name: name})
	}
	s.i = end - 1
}

// shellDollar は、i の `$` がシェルの `$` なら、その直後の位置と真を返します。make では `$$` だけを
// シェルの `$` と読み、`$` 1つは make の参照（$(X)・$X）として次の1文字まで読み飛ばして偽を返す。
func (s *scanner) shellDollar() (int, bool) {
	start := s.i + 1
	if s.k != kindMake {
		return start, true
	}
	if start < len(s.text) && s.text[start] == '$' {
		return start + 1, true
	}
	if start < len(s.text) && s.text[start] != '\n' {
		s.i++
	}
	return 0, false
}

// openSubst は、start の `(` で始まる `$(`（`((` なら算術の `$((`）のフレームを積みます。
func (s *scanner) openSubst(start int) {
	arith := start+1 < len(s.text) && s.text[start+1] == '('
	s.stack = append(s.stack, frame{arith: arith})
	s.i = start
	if arith {
		s.i++
	}
	s.wordStart = true
}

// skipSpecial は、名前で始まらない `$` の後を読みます。直後が `$` なら PID（make では `$$$$`）なので、
// その `$` まで読み飛ばす。
func (s *scanner) skipSpecial(start int) {
	if start >= len(s.text) || s.text[start] != '$' {
		s.i = start - 1
		return
	}
	s.i = start
	if s.k == kindMake && start+1 < len(s.text) && s.text[start+1] == '$' {
		s.i = start + 1
	}
}

// nonASCIIAt は、text の at の文字が ASCII の外かを返します。at が末尾なら偽である。
func nonASCIIAt(text string, at int) bool {
	if at >= len(text) {
		return false
	}
	r, _ := utf8.DecodeRuneInString(text[at:])
	return r >= utf8.RuneSelf
}

// heredocAt は、`<<` の直後 at から区切り語を読み、区切り語と、読み終えた位置を返します。
func heredocAt(text string, at int) (heredoc, int, bool) {
	var h heredoc
	i := at
	if i < len(text) && text[i] == '-' {
		h.stripTabs = true
		i++
	}
	for i < len(text) && (text[i] == ' ' || text[i] == '\t') {
		i++
	}
	word, quoted, end, ok := heredocWord(text, i)
	if !ok || (word == "" && !quoted) {
		return heredoc{}, at - 1, false
	}
	h.delim, h.quoted = word, quoted
	return h, end - 1, true
}

// heredocWord は、i から区切り語を読み、引用を外した語と、引用を含んだかと、語の後の位置を返します。
// 引用符が閉じなければ ok は偽である。
func heredocWord(text string, i int) (word string, quoted bool, end int, ok bool) {
	var b strings.Builder
	for i < len(text) && !strings.ContainsRune(" \t\n;&|<>()", rune(text[i])) {
		switch c := text[i]; c {
		case '\'', '"':
			quoted = true
			closing := strings.IndexByte(text[i+1:], c)
			if closing < 0 {
				return "", quoted, i, false
			}
			b.WriteString(text[i+1 : i+1+closing])
			i += closing + 2
		case '\\':
			quoted = true
			if i+1 < len(text) {
				b.WriteByte(text[i+1])
			}
			i += 2
		default:
			b.WriteByte(c)
			i++
		}
	}
	return b.String(), quoted, i, true
}

// heredocBodies は、at から始まる行を pending の順にヒアドキュメントの本文として読み、本文の後の位置と
// 行と、引用符の無い区切り語の本文の違反を返します。本文の中は、`\` と `$` のほかは文字どおりである。
func heredocBodies(text string, at, line int, pending []heredoc) (int, int, []ref) {
	var refs []ref
	i := at
	for _, h := range pending {
		var body []ref
		i, line, body = heredocBody(text, i, line, h)
		refs = append(refs, body...)
	}
	return min(i, len(text)), line, refs
}

// heredocBody は、at から h の区切り語の行までを1つのヒアドキュメントの本文として読み、区切り語の行の後の
// 位置と行と、h の区切り語が引用符を持たなければ本文の違反を返します。
func heredocBody(text string, at, line int, h heredoc) (int, int, []ref) {
	var refs []ref
	i := at
	for i < len(text) {
		end := strings.IndexByte(text[i:], '\n')
		if end < 0 {
			end = len(text) - i
		}
		body := text[i : i+end]
		i += end + 1
		cmp := body
		if h.stripTabs {
			cmp = strings.TrimLeft(cmp, "\t")
		}
		if cmp == h.delim {
			return i, line + 1, refs
		}
		if !h.quoted {
			for _, r := range literalRefs(body) {
				refs = append(refs, ref{line: line, name: r})
			}
		}
		line++
	}
	return i, line, refs
}

// literalRefs は、引用符を持たない1行（ヒアドキュメントの本文）の違反の名前を返します。
func literalRefs(body string) []string {
	var names []string
	for i := 0; i < len(body); i++ {
		switch body[i] {
		case '\\':
			i++
		case '$':
			var name string
			name, i = literalRefAt(body, i)
			if name != "" {
				names = append(names, name)
			}
		}
	}
	return names
}

// literalRefAt は、body の at の `$` の参照を読み、違反ならその名前と、最後に読んだ位置を返します。
// 違反でなければ名前は空である。
func literalRefAt(body string, at int) (string, int) {
	name := identAt(body, at+1)
	if name == "" {
		if at+1 < len(body) && body[at+1] == '$' {
			return "", at + 1
		}
		return "", at
	}
	end := at + 1 + len(name)
	if nonASCIIAt(body, end) {
		return name, end - 1
	}
	return "", end - 1
}

// identAt は、line の at から始まるシェルの変数の名前（英字か _ で始まり、英数字か _ が続く）を返します。
func identAt(line string, at int) string {
	end := at
	for end < len(line) {
		c := line[end]
		alpha := c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		if !alpha && (end == at || c < '0' || c > '9') {
			break
		}
		end++
	}
	return line[at:end]
}
