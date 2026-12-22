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

	"terraform-aws-boilerplate/scripts/lib/lintreport"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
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

// shellSteps は、workflow なら jobs.*.steps[]、action なら runs.steps[] の、run を持つ step を返します。
// shell は step の shell、無ければ job と workflow の defaults.run.shell、どれも無ければ bash である。
func shellSteps(file string, doc *yaml.Node, workflow bool) ([]step, error) {
	root := value(doc)
	if len(doc.Content) > 0 {
		root = value(doc.Content[0])
	}
	var lists []struct {
		steps *yaml.Node
		shell string
	}
	if workflow {
		top := defaultShell(root, "bash")
		jobs := field(root, "jobs")
		if jobs != nil && jobs.Kind == yaml.MappingNode {
			for i := 1; i < len(jobs.Content); i += 2 {
				job := value(jobs.Content[i])
				lists = append(lists, struct {
					steps *yaml.Node
					shell string
				}{field(job, "steps"), defaultShell(job, top)})
			}
		}
	} else {
		lists = append(lists, struct {
			steps *yaml.Node
			shell string
		}{field(field(root, "runs"), "steps"), "bash"})
	}
	var steps []step
	for _, l := range lists {
		if l.steps == nil || l.steps.Kind != yaml.SequenceNode {
			continue
		}
		for _, item := range l.steps.Content {
			item = value(item)
			r := field(item, "run")
			if r == nil {
				continue
			}
			if r.Kind != yaml.ScalarNode || r.ShortTag() != "!!str" {
				return nil, xerrors.Wrapf(errRunNotString, "%s:%d", file, r.Line)
			}
			if r.Style&yaml.FoldedStyle != 0 {
				return nil, xerrors.Wrapf(errFoldedRun, "%s:%d", file, r.Line)
			}
			shell := l.shell
			if s := field(item, "shell"); s != nil {
				shell = s.Value
			}
			steps = append(steps, step{run: r, shell: shell})
		}
	}
	return steps, nil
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
	var refs []ref
	stack := []frame{{}}
	line := 0
	wordStart := true
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c == '\n' {
			line++
			wordStart = true
			if k == kindMake {
				// 行末の `\` で続く行は、シングルクォートの中でも同じシェルの本文である。
				if i == 0 || text[i-1] != '\\' {
					stack = []frame{{}}
				}
				continue
			}
			// ヒアドキュメントの本文は、宣言したフレームの、引用の外の改行の後から始まる。
			if top := &stack[len(stack)-1]; len(top.pending) > 0 && !top.single && !top.double {
				var body []ref
				i, line, body = heredocBodies(text, i+1, line, top.pending)
				refs = append(refs, body...)
				top.pending = nil
				i--
			}
			continue
		}
		fr := &stack[len(stack)-1]
		if fr.single {
			if c == '\'' {
				fr.single = false
			}
			wordStart = false
			continue
		}
		switch {
		case c == '\\':
			if i+1 < len(text) && text[i+1] == '\n' {
				line++ // 行の継続。make でも次の行は同じシェルで、語の頭かどうかも持ち越す。
				i++
				continue
			}
			i++
		case c == '\'' && !fr.double:
			fr.single = true
		case c == '"':
			fr.double = !fr.double
		case c == '#' && wordStart && !fr.double:
			next := strings.IndexByte(text[i:], '\n')
			if next < 0 {
				return refs
			}
			i += next - 1
			continue
		case c == '(' && !fr.double:
			fr.depth++
			wordStart = true
			continue
		case !fr.double && (c == ' ' || c == '\t' || c == ';' || c == '&' || c == '|'):
			wordStart = true
			continue
		case c == ')' && !fr.double:
			switch {
			case fr.depth > 0:
				fr.depth--
			case len(stack) > 1:
				if fr.arith && i+1 < len(text) && text[i+1] == ')' {
					i++ // 算術を閉じる `))` は一組である。
				}
				stack = stack[:len(stack)-1]
			}
		case c == '<' && strings.HasPrefix(text[i:], "<<<"):
			i += 2 // here-string。引数はふつうの語として読む。
		case c == '<' && k == kindShell && !fr.double && !fr.arith && strings.HasPrefix(text[i:], "<<"):
			var h heredoc
			var ok bool
			if h, i, ok = heredocAt(text, i+2); ok {
				fr.pending = append(fr.pending, h)
			}
		case c == '$':
			start := i + 1
			if k == kindMake {
				if start >= len(text) || text[start] != '$' {
					if start < len(text) && text[start] != '\n' {
						i++ // make の参照（$(X)・$X）。
					}
					break
				}
				start++
			}
			if start < len(text) && text[start] == '(' {
				arith := start+1 < len(text) && text[start+1] == '('
				stack = append(stack, frame{arith: arith})
				i = start
				if arith {
					i++
				}
				wordStart = true
				continue
			}
			name := identAt(text, start)
			if name == "" {
				// 直後が `$` なら PID（make では `$$$$`）なので、その `$` まで読み飛ばす。
				if start < len(text) && text[start] == '$' {
					i = start
					if k == kindMake && start+1 < len(text) && text[start+1] == '$' {
						i = start + 1
					}
				} else {
					i = start - 1
				}
				break
			}
			end := start + len(name)
			if end < len(text) {
				if r, _ := utf8.DecodeRuneInString(text[end:]); r >= utf8.RuneSelf {
					refs = append(refs, ref{line: line, name: name})
				}
			}
			i = end - 1
		}
		wordStart = false
	}
	return refs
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
	var word strings.Builder
	for i < len(text) && !strings.ContainsRune(" \t\n;&|<>()", rune(text[i])) {
		switch c := text[i]; c {
		case '\'', '"':
			h.quoted = true
			closing := strings.IndexByte(text[i+1:], c)
			if closing < 0 {
				return heredoc{}, at - 1, false
			}
			word.WriteString(text[i+1 : i+1+closing])
			i += closing + 2
		case '\\':
			h.quoted = true
			if i+1 < len(text) {
				word.WriteByte(text[i+1])
			}
			i += 2
		default:
			word.WriteByte(c)
			i++
		}
	}
	h.delim = word.String()
	if h.delim == "" && !h.quoted {
		return heredoc{}, at - 1, false
	}
	return h, i - 1, true
}

// heredocBodies は、at から始まる行を pending の順にヒアドキュメントの本文として読み、本文の後の位置と
// 行と、引用符の無い区切り語の本文の違反を返します。本文の中は、`\` と `$` のほかは文字どおりである。
func heredocBodies(text string, at, line int, pending []heredoc) (int, int, []ref) {
	var refs []ref
	i := at
	for _, h := range pending {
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
				line++
				break
			}
			if !h.quoted {
				for _, r := range literalRefs(body) {
					refs = append(refs, ref{line: line, name: r})
				}
			}
			line++
		}
	}
	return min(i, len(text)), line, refs
}

// literalRefs は、引用符を持たない1行（ヒアドキュメントの本文）の違反の名前を返します。
func literalRefs(body string) []string {
	var names []string
	for i := 0; i < len(body); i++ {
		switch body[i] {
		case '\\':
			i++
		case '$':
			name := identAt(body, i+1)
			if name == "" {
				if i+1 < len(body) && body[i+1] == '$' {
					i++
				}
				continue
			}
			end := i + 1 + len(name)
			if end < len(body) {
				if r, _ := utf8.DecodeRuneInString(body[end:]); r >= utf8.RuneSelf {
					names = append(names, name)
				}
			}
			i = end - 1
		}
	}
	return names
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
