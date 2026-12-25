// ref-record-lint は、各ユースケースと各一般 module の README が、公式実装の参照記録を持つことを検査します。
//
// **ADR-0206 が自らの検証方法として挙げた項目を、そのまま実行するのがこのツールです。** 参照記録は散文であり、
// 節が消えても、採らなかった知見の理由が抜けても、何も赤くなりません。
//
// 対象は usecases/ と modules/ の直下のディレクトリで、その README.md が次を満たすことを見ます。
//
//  1. `## Official implementation reference` の見出し（字下げは3つまで、後ろは行末・空白・`(` のどれか）を、コードフェンスと HTML
//     コメントの外にちょうど1つ持つ。閉じない HTML コメントと、読まない形（HTML ブロックと setext 見出し）は違反です
//  2. 節が `Reference date: YYYY-MM-DD` の行を持ち、日付として読め、日付の後ろが行末・`(`・`,`・空白のどれか
//  3. 節が `AWS Provider` に続く version（`v6.70.0` / `6.70.0`）を持つ
//  4. 節が `Adopted findings:` の行をちょうど1つ持ち、本文が空でない項目が1件以上続く
//  5. 節が `Findings not adopted and reasons:` の行をちょうど1つ持ち、`<知見>: <理由>` の両側が空でない項目が1件以上続く
//
// `Reference date:` の行と2つのラベルの行は、字下げせず行頭から書き、一覧の項目にしません。`- Reference date:` や字下げした行は、
// その行として数えません。
//
// 記録の中身が正しいこと、公式実装と一致することは見ません（ADR-0206 の検証方法のレビュー）。
//
// 対象の集合は、ディレクトリの列挙と git の追跡ファイルの2つの経路で得て突き合わせます。見出しの数も、
// フェンスと HTML コメントを読む経路と生の行の経路で数えて突き合わせ、フェンスかコメントの中に見出しの形の行が
// 在れば食い違いとして扱います（ADR-0702 決定15）。CRLF の改行は LF として読みます。
package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"scripts/lib/gitenv"
	"scripts/lib/lintreport"
	"scripts/lib/mdscan"
	"scripts/lib/xerrors"
)

const (
	toolName         = "ref-record-lint"
	readme           = "README.md"
	headingText      = "Official implementation reference"
	heading          = "## " + headingText
	datePrefix       = "Reference date: "
	adoptedLabel     = "Adopted findings:"
	rejectedLabel    = "Findings not adopted and reasons:"
	itemPrefix       = "- "
	reasonSep        = ": "
	dateLayout       = "2006-01-02"
	dateLayoutSize   = len(dateLayout)
	dateShape        = "YYYY-MM-DD"
	frontMatterFence = "---"
	followupLabel    = "Follow-up review"
	// followupLabelJa は、訳 README.ja.md の追従レビューの札。正本へ紛れたら候補として拾う。
	followupLabelJa = "追従レビュー"
)

// 読まない形の違反。走査がこれらを読めば、後ろの行の意味が変わる。
const (
	msgHTMLBlock = "ref-record-lint は HTML ブロック（`<!--` のコメント以外で `<` から始まる行）を読みません。別の書き方にします"
	msgSetext    = "ref-record-lint は setext 見出し（段落の直後の `=` か `-` だけの行）を読みません。`#` の見出しにするか、前に空行を置きます"
)

// scanRoots は、対象のディレクトリを直下に持つ root。ADR-0206 決定8 が記録の置き場とする2つ。
var scanRoots = []string{"usecases", "modules"}

var (
	providerVersion = regexp.MustCompile(`AWS Provider v?[0-9]+\.[0-9]+\.[0-9]+`)
	anyHeading      = regexp.MustCompile(`^ {0,3}(#{1,6})([ \t]|$)`)
	htmlBlockStart  = regexp.MustCompile(`^ {0,3}<`)
	setextUnderline = regexp.MustCompile(`^ {0,3}(=+|-+)[ \t]*$`)
	listItem        = regexp.MustCompile(`^ {0,3}([-+*]|[0-9]{1,9}[.)])([ \t]|$)`)
	thematicBreak   = regexp.MustCompile(`^ {0,3}((\*[ \t]*){3,}|(-[ \t]*){3,}|(_[ \t]*){3,})$`)
	commentStart    = regexp.MustCompile(`^ {0,3}<!--`)
	blockQuote      = regexp.MustCompile(`^ {0,3}>`)
	indentedCode    = regexp.MustCompile(`^( {4}| {0,3}\t)`)
	// followupVersion は、追従レビューの versions read の頭。版の後ろは欄の終わりか、区切りの字（`;`・`,`・空白・`(`）。
	followupVersion = regexp.MustCompile(`^Provider [0-9]+\.[0-9]+\.[0-9]+(?:$|[;, (])`)
	followupCount   = regexp.MustCompile(`^[0-9]+$`)
	// followupMalformed は、字下げ・引用・一覧の印（入れ子を含む）の後に置いた追従レビューの行。
	followupMalformed = regexp.MustCompile(`^(?:[ \t]|>|[-+*][ \t]|[0-9]{1,9}[.)][ \t])+` + followupLabel)
)

// headingTails と dateTails は、見出しと日付の直後に続いてよいもの。行末も許します。
var (
	headingTails = []string{" ", "\t", "("}
	dateTails    = []string{"(", ",", " "}
)

var (
	errUsage         = xerrors.New("引数が正しくありません")
	errUnreadable    = xerrors.New("検査対象を読み取れません")
	errNoRoot        = xerrors.New("走査の root がありません")
	errNoTargets     = xerrors.New("走査の root に対象のディレクトリが0件です")
	errCountMismatch = xerrors.New("2つの経路で得た件数が一致しません")
	errViolations    = xerrors.New("違反がある")
)

func main() {
	log.SetFlags(0)
	if err := run(os.Args[1:], os.Stdout, func(dir string) ([]string, error) { return gitFiles(dir, gitEnv) }); err != nil {
		log.Printf("❌ %s: %v", toolName, err)
		os.Exit(exitCode(err))
	}
}

func gitEnv() ([]string, error) { return gitenv.Env(os.Environ()) }

func exitCode(err error) int {
	switch {
	case err == nil:
		return 0
	case xerrors.Is(err, errViolations):
		return 1
	default:
		return 2
	}
}

// listFunc は、dir のリポジトリの追跡ファイルを、dir からの相対パスで返します。テストは差し替えます。
type listFunc func(dir string) ([]string, error)

func run(args []string, out io.Writer, lister listFunc) error {
	fset := flag.NewFlagSet(toolName, flag.ContinueOnError)
	fset.SetOutput(out)
	root := fset.String("root", ".", "リポジトリのルート")
	if err := fset.Parse(args); err != nil {
		return xerrors.Wrapf(errUsage, "%v", err)
	}
	if fset.NArg() > 0 {
		return xerrors.Wrapf(errUsage, "余分な引数 %q", fset.Args())
	}

	tracked, err := lister(*root)
	if err != nil {
		return xerrors.Wrapf(errUnreadable, "追跡ファイルの一覧: %v", err)
	}

	var findings []lintreport.Finding
	counts := make([]string, 0, len(scanRoots))
	for _, scanRoot := range scanRoots {
		dirs, err := listTargets(*root, scanRoot)
		if err != nil {
			return err
		}
		if err := compareSets(scanRoot, dirs, trackedTargets(tracked, scanRoot)); err != nil {
			return err
		}
		for _, name := range dirs {
			f, err := checkTarget(*root, filepath.ToSlash(filepath.Join(scanRoot, name, readme)))
			if err != nil {
				return err
			}
			findings = append(findings, f...)
		}
		counts = append(counts, fmt.Sprintf("%s %d 件", scanRoot, len(dirs)))
	}

	if len(findings) > 0 {
		lintreport.Sort(findings)
		fmt.Fprintf(out, "❌ %s: %d 件の違反\n\n", toolName, len(findings))
		fmt.Fprintln(out, lintreport.Format(findings))
		fmt.Fprintf(out, "\n記録の項目は ADR-0206 決定8、検査する形は scripts/README.md の %s 行が持つ。\n", toolName)
		return xerrors.Wrapf(errViolations, "%d 件", len(findings))
	}

	fmt.Fprintf(out, "✅ %s: %sの README が参照記録を持ちます\n", toolName, strings.Join(counts, " / "))
	return nil
}

// gitFiles は、dir のリポジトリの追跡ファイルを、isolated が返す（外側のリポジトリから切り離した）env の git で
// 列挙します。
func gitFiles(dir string, isolated func() ([]string, error)) ([]string, error) {
	env, err := isolated()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(context.Background(), "git", "-c", "core.quotepath=false", "ls-files", "-z")
	cmd.Dir, cmd.Env = dir, env
	raw, err := cmd.Output()
	if err != nil {
		return nil, xerrors.Wrapf(err, "git ls-files")
	}
	return splitNUL(string(raw)), nil
}

func splitNUL(s string) []string {
	var out []string
	for _, p := range strings.Split(s, "\x00") {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// causeFormat は、errUnreadable に読めなかったパスと元の誤りを添える形です。
const causeFormat = "%s: %v"

// listTargets は、root/scanRoot の直下のディレクトリの名前を昇順で返します。ディレクトリでないもの（symlink を
// 含む）は、対象かどうかを決められないので errUnreadable にします。
func listTargets(root, scanRoot string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(root, scanRoot))
	if xerrors.Is(err, fs.ErrNotExist) {
		return nil, xerrors.Wrapf(errNoRoot, "%s", scanRoot)
	}
	if err != nil {
		return nil, xerrors.Wrapf(errUnreadable, causeFormat, scanRoot, err)
	}
	var names []string
	for _, e := range entries {
		if e.Type()&fs.ModeType != fs.ModeDir {
			return nil, xerrors.Wrapf(errUnreadable, "%s/%s はディレクトリではありません", scanRoot, e.Name())
		}
		names = append(names, e.Name())
	}
	if len(names) == 0 {
		return nil, xerrors.Wrapf(errNoTargets, "%s", scanRoot)
	}
	sort.Strings(names)
	return names, nil
}

// trackedTargets は、追跡ファイルのうち scanRoot/<名前>/ の下に在るものから、<名前> の集合を昇順で返します。
func trackedTargets(tracked []string, scanRoot string) []string {
	seen := map[string]bool{}
	for _, p := range tracked {
		rest, ok := strings.CutPrefix(p, scanRoot+"/")
		if !ok {
			continue
		}
		if name, _, nested := strings.Cut(rest, "/"); nested && name != "" {
			seen[name] = true
		}
	}
	names := make([]string, 0, len(seen))
	for n := range seen {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// compareSets は、ディレクトリの列挙と追跡ファイルから得た対象の集合が一致しなければ、片側にだけ在るものを
// 名指して errCountMismatch を返します。
func compareSets(scanRoot string, dirs, tracked []string) error {
	onlyDir, onlyTracked := difference(dirs, tracked), difference(tracked, dirs)
	if len(onlyDir) == 0 && len(onlyTracked) == 0 {
		return nil
	}
	return xerrors.Wrapf(errCountMismatch, "%s: ディレクトリ %d 件・追跡 %d 件。ディレクトリにだけ在る %q、追跡にだけ在る %q",
		scanRoot, len(dirs), len(tracked), onlyDir, onlyTracked)
}

// difference は、a に在って b に無いものを a の順で返します。
func difference(a, b []string) []string {
	in := make(map[string]bool, len(b))
	for _, s := range b {
		in[s] = true
	}
	var out []string
	for _, s := range a {
		if !in[s] {
			out = append(out, s)
		}
	}
	return out
}

func checkTarget(root, path string) ([]lintreport.Finding, error) {
	full := filepath.Join(root, filepath.FromSlash(path))
	info, err := os.Lstat(full)
	if xerrors.Is(err, fs.ErrNotExist) {
		return []lintreport.Finding{{File: path, Line: 1, Message: "README.md がありません"}}, nil
	}
	if err != nil {
		return nil, xerrors.Wrapf(errUnreadable, causeFormat, path, err)
	}
	if !info.Mode().IsRegular() {
		return nil, xerrors.Wrapf(errUnreadable, "%s は通常のファイルではありません", path)
	}
	content, err := os.ReadFile(filepath.Clean(full))
	if err != nil {
		return nil, xerrors.Wrapf(errUnreadable, causeFormat, path, err)
	}
	return checkReadme(path, content)
}

// checkReadme は、README の参照記録の節を検査します。見出しの形をした生の行の数と、scanReadme が見出しとして
// 読んだ数が一致しなければ、読まなかった行とその理由を名指して errCountMismatch を返します。この食い違いは
// ほかのどの違反より先に返すので、閉じないコメントが見出しを隠したときも、その見出しの行を名指す食い違いに
// なります。次に、読まない形と閉じないコメントの違反を、在ればそれだけ返します。
func checkReadme(path string, content []byte) ([]lintreport.Finding, error) {
	content = bytes.ReplaceAll(content, []byte("\r\n"), []byte("\n"))
	sc := scanReadme(content)
	raw := 0
	for _, l := range rawLines(content) {
		if isHeading(l.Text) {
			raw++
		}
	}
	if raw != len(sc.headings) {
		where := make([]string, 0, len(sc.hidden))
		for _, h := range sc.hidden {
			where = append(where, fmt.Sprintf("%d 行目（%s）", h.Line, h.Reason))
		}
		return nil, xerrors.Wrapf(errCountMismatch, "%s: 見出し %q が生の行に %d 件、見出しとして読める位置に %d 件。読まなかった行: %s",
			path, heading, raw, len(sc.headings), strings.Join(where, "、"))
	}

	var unreadable []lintreport.Finding
	for _, f := range sc.unsupported {
		unreadable = append(unreadable, lintreport.Finding{File: path, Line: f.Line, Message: f.Message})
	}
	if sc.openedAt != 0 {
		unreadable = append(unreadable, lintreport.Finding{File: path, Line: sc.openedAt, Message: "HTML コメントが閉じていません。後ろの行をすべてコメントとして読みます"})
	}
	if len(unreadable) > 0 {
		return unreadable, nil
	}

	lines, at := sc.lines, sc.headings
	switch {
	case len(at) == 0:
		return []lintreport.Finding{{File: path, Line: 1, Message: fmt.Sprintf("%q の見出しがありません", heading)}}, nil
	case len(at) > 1:
		return []lintreport.Finding{{File: path, Line: lines[at[1]].Number, Message: fmt.Sprintf("%q の見出しが %d 件あります。1つにまとめます", heading, len(at))}}, nil
	}
	orig := strings.Split(string(content), "\n")
	body := section(lines, at[0])
	end := len(orig)
	if next := at[0] + 1 + len(body); next < len(lines) {
		end = lines[next].Number - 1
	}
	return checkSection(path, lines[at[0]].Number, body, orig, end)
}

// 見出しの形をした行を、見出しとして読まなかった理由。
const (
	reasonFence       = "フェンス"
	reasonComment     = "HTML コメント"
	reasonFrontMatter = "front matter"
)

// hiddenLine は、見出しの形をしているが、フェンスか HTML コメントの中に在るので見出しとして読まなかった行です。
type hiddenLine struct {
	Line   int
	Reason string
}

// scanLine は、フェンスの外の1行です。Text は HTML コメントの部分を除いた文字で、Level は元の行が見出しならその段
// （1-6）、見出しでなければ 0 です。
type scanLine struct {
	Number int
	Text   string
	Level  int
}

// scanned は scanReadme の結果です。lines はフェンスの外の行を、行の番号を保って持ちます。headings は参照記録の
// 見出しの lines での添字です。unsupported は読まない形（HTML ブロックと setext 見出し）の行の違反で、File を
// 持ちません。openedAt は末尾まで閉じなかったコメントを開いた行の番号で、閉じていれば 0 です。
type scanned struct {
	lines       []scanLine
	headings    []int
	hidden      []hiddenLine
	unsupported []lintreport.Finding
	openedAt    int
}

// scanReadme は、見出しを元の行が見出しの形をしているときだけ数え（headingLevel）、`<!-- -->## …` のように
// 行頭がコメントの行と、コメントの中で始まる行は、参照記録の見出しとしても、節と一覧の終わりとしても見出しに
// しません。フェンスとコメントの外の HTML ブロックの開始行と setext 見出しの下線は、読み違えずに読む方法を
// 持たないので unsupported に挙げます。
func scanReadme(content []byte) scanned {
	var sc scanned
	var s mdscan.Scanner
	// paragraph は直前の行が段落の行か、inlineComment は開いているコメントが段落の中で開いたか（行頭で開いた
	// コメントは HTML ブロックで、閉じた後ろに段落は続かない）。
	paragraph, inlineComment := false, false
	texts := strings.Split(string(content), "\n")
	frontEnd := frontMatterEnd(texts)
	for i, text := range texts {
		number := i + 1
		if i <= frontEnd && frontEnd > 0 {
			sc.hideHeading(text, number, reasonFrontMatter)
			sc.lines = append(sc.lines, scanLine{Number: number, Text: text})
			continue
		}
		r := s.Next(mdscan.Line{Number: number, Text: text})
		if r.Fence {
			paragraph = false
			sc.hideHeading(text, number, reasonFence)
			continue
		}
		inComment := r.Comment
		level := 0
		if !inComment {
			level = headingLevel(text)
			sc.flagUnsupported(text, number, paragraph)
		}
		paragraph, inlineComment = nextParagraph(text, inComment, paragraph, inlineComment)
		sc.recordHeading(text, number, inComment)
		sc.lines = append(sc.lines, scanLine{Number: number, Text: r.Visible, Level: level})
	}
	sc.openedAt = s.Unclosed()
	return sc
}

// hideHeading は、text が見出しの形なら、reason で読まなかった行として hidden に足します。
func (sc *scanned) hideHeading(text string, number int, reason string) {
	if isHeading(text) {
		sc.hidden = append(sc.hidden, hiddenLine{Line: number, Reason: reason})
	}
}

// flagUnsupported は、コメントの外の行 text が HTML ブロックの開始行か、段落の直後（paragraph）の setext 見出しの
// 下線なら、unsupported に足します。
func (sc *scanned) flagUnsupported(text string, number int, paragraph bool) {
	switch {
	case isHTMLBlockStart(text):
		sc.unsupported = append(sc.unsupported, lintreport.Finding{Line: number, Message: msgHTMLBlock})
	case paragraph && isSetextUnderline(text):
		sc.unsupported = append(sc.unsupported, lintreport.Finding{Line: number, Message: msgSetext})
	}
}

// recordHeading は、text が見出しの形なら、コメントの中（inComment）では hidden に、外では次に足す lines の添字を
// headings に足します。lines に足す前に呼びます。
func (sc *scanned) recordHeading(text string, number int, inComment bool) {
	if !isHeading(text) {
		return
	}
	if inComment {
		sc.hidden = append(sc.hidden, hiddenLine{Line: number, Reason: reasonComment})
		return
	}
	sc.headings = append(sc.headings, len(sc.lines))
}

// nextParagraph は、フェンスの外の行 text を読んだ後の paragraph と inlineComment を返します。コメントの外の行は
// 段落の行かどうかで両方を決め、行頭で開いたコメントの中の行は段落を切り、段落の中で開いたコメントの中の行は
// どちらも変えません。
func nextParagraph(text string, inComment, paragraph, inlineComment bool) (bool, bool) {
	switch {
	case !inComment:
		paragraph = isParagraphLine(text)
		inlineComment = paragraph
	case !inlineComment:
		paragraph = false
	}
	return paragraph, inlineComment
}

// headingLevel は、text が ATX 見出しならその段（1-6）を、見出しでなければ 0 を返します。
func headingLevel(text string) int {
	m := anyHeading.FindStringSubmatch(text)
	if m == nil {
		return 0
	}
	return len(m[1])
}

// frontMatterEnd は、texts の1行目が `---` で、後ろに閉じの `---` の行が在れば、その添字を返します。無ければ 0 です。
func frontMatterEnd(texts []string) int {
	if len(texts) == 0 || texts[0] != frontMatterFence {
		return 0
	}
	for i := 1; i < len(texts); i++ {
		if texts[i] == frontMatterFence {
			return i
		}
	}
	return 0
}

// isHTMLBlockStart は、text が `<!--` のコメント以外の `<` で始まり、HTML ブロック（CommonMark の種類1・3-7）か
// autolink を開きうるかを返します。
func isHTMLBlockStart(text string) bool {
	return htmlBlockStart.MatchString(text) && !commentStart.MatchString(text)
}

func isSetextUnderline(text string) bool {
	return setextUnderline.MatchString(text)
}

// isParagraphLine は、text が段落の行として読まれ、次の行が下線なら setext 見出しになるかを返します。空行・見出し・
// 一覧の項目・区切り線・引用・4つ以上の字下げ・HTML ブロックとコメントで始まる行は段落の行ではありません。
func isParagraphLine(text string) bool {
	return strings.TrimSpace(text) != "" && headingLevel(text) == 0 && !listItem.MatchString(text) &&
		!thematicBreak.MatchString(text) && !blockQuote.MatchString(text) && !indentedCode.MatchString(text) &&
		!isHTMLBlockStart(text) && !commentStart.MatchString(text)
}

// rawLines は、content の全行を、フェンスを区別せずに1始まりの番号で返します。
func rawLines(content []byte) []mdscan.Line {
	texts := strings.Split(string(content), "\n")
	out := make([]mdscan.Line, 0, len(texts))
	for i, text := range texts {
		out = append(out, mdscan.Line{Number: i + 1, Text: text})
	}
	return out
}

// isHeading は、text が参照記録の見出し（2段目、字下げは3つまで）かを返します。`## Official implementation reference notes` のように
// 語が続くものは見出しではありません。
func isHeading(text string) bool {
	if headingLevel(text) != 2 {
		return false
	}
	rest := strings.TrimLeft(strings.TrimLeft(text, " ")[len("##"):], " \t")
	rest, ok := strings.CutPrefix(rest, headingText)
	return ok && hasTail(rest, headingTails)
}

// hasTail は、rest が空か、tails のどれかで始まるかを返します。
func hasTail(rest string, tails []string) bool {
	if rest == "" {
		return true
	}
	for _, tail := range tails {
		if strings.HasPrefix(rest, tail) {
			return true
		}
	}
	return false
}

// section は、lines[start] の見出しの次の行から、次の1段目か2段目の見出しの手前までを返します。
func section(lines []scanLine, start int) []scanLine {
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if lv := lines[i].Level; lv == 1 || lv == 2 {
			end = i
			break
		}
	}
	return lines[start+1 : end]
}

// checkSection は、参照記録の節を検査します。orig は README の元の行（CRLF を LF にしたもの）で、追従レビューの
// 行の前の空行と、その後ろの行を、フェンスとコメントを除かずに見るのに使います。追従レビューの行とその崩れた形は、
// 版と一覧の検査から外し、checkFollowups だけが見ます。end は節の最後の元の行の番号です（次の1段目か2段目の
// 見出しの手前、無ければ末尾）。
func checkSection(path string, headingLine int, body []scanLine, orig []string, end int) ([]lintreport.Finding, error) {
	var findings []lintreport.Finding
	add := func(line int, msg string) {
		findings = append(findings, lintreport.Finding{File: path, Line: line, Message: msg})
	}

	line, msg, dateOK := checkDate(body)
	if !dateOK {
		if line == 0 {
			line = headingLine
		}
		add(line, msg)
	}
	follow, err := checkFollowups(body, orig, end, referenceDate(body, dateOK))
	if err != nil {
		return nil, xerrors.Wrapf(err, "%s", path)
	}
	for _, f := range follow.findings {
		add(f.Line, f.Message)
	}
	body = withoutLines(body, follow.lines)
	if !hasProviderVersion(body) {
		add(headingLine, "節に AWS Provider の version（`AWS Provider v6.70.0` の形）がありません")
	}
	for _, label := range []string{adoptedLabel, rejectedLabel} {
		for _, f := range checkList(body, label, label == rejectedLabel) {
			if f.Line == 0 {
				f.Line = headingLine
			}
			add(f.Line, f.Message)
		}
	}
	return findings, nil
}

// referenceDate は、dateOK なら節の `Reference date: ` の行の日付を返します。dateOK でないときと、読めないときは nil です。
func referenceDate(body []scanLine, dateOK bool) *time.Time {
	if !dateOK {
		return nil
	}
	var refDate *time.Time
	for _, l := range body {
		if v, found := strings.CutPrefix(l.Text, datePrefix); found {
			if d, err := time.Parse(dateLayout, v[:dateLayoutSize]); err == nil {
				refDate = &d
			}
		}
	}
	return refDate
}

// followups は checkFollowups の結果です。lines は、追従レビューの行とその崩れた形の行の番号です。
type followups struct {
	findings []lintreport.Finding
	lines    map[int]bool
}

// checkFollowups は、節の追従レビュー（ADR-0206 決定12・13）の行を検査します。追従レビューの行が無いことは
// 違反ではありません。行を形で拾う経路（元の行が行頭から `Follow-up review` で始まる行と、followupMalformed の崩れた
// 形）と、isFollowupCandidate で印を外して拾う経路の2つで拾い、行の番号の集合が食い違えば、片方が拾い損ねた形が
// あるので errCountMismatch を返します。end は節の最後の元の行の番号で、置き場はそこまでの元の行で見ます。
func checkFollowups(body []scanLine, orig []string, end int, refDate *time.Time) (followups, error) {
	res, wellFormed, candidates := classifyFollowups(body, orig)
	if err := matchCandidates(candidates, res.lines); err != nil {
		return res, err
	}
	for _, l := range wellFormed {
		for _, msg := range checkFollowupLine(l.Text, refDate) {
			res.findings = append(res.findings, lintreport.Finding{Line: l.Number, Message: msg})
		}
	}
	res.findings = append(res.findings, placementFindings(res.lines, orig, end)...)
	return res, nil
}

// classifyFollowups は、body の行を2つの経路で拾います。res.lines は形で拾った行（行頭から `Follow-up review` で始まる
// 行と崩れた形）の番号、res.findings は崩れた形の違反、wellFormed は行頭から書いた行、candidates は
// isFollowupCandidate で拾った行の番号です。
func classifyFollowups(body []scanLine, orig []string) (res followups, wellFormed []scanLine, candidates map[int]bool) {
	res = followups{lines: map[int]bool{}}
	candidates = map[int]bool{}
	for _, l := range body {
		if isFollowupCandidate(l.Text) {
			candidates[l.Number] = true
		}
		raw := orig[l.Number-1]
		switch {
		case strings.HasPrefix(raw, followupLabel) && strings.HasPrefix(l.Text, followupLabel):
			wellFormed = append(wellFormed, l)
			res.lines[l.Number] = true
		case followupMalformed.MatchString(l.Text), strings.HasPrefix(l.Text, followupLabel):
			res.lines[l.Number] = true
			res.findings = append(res.findings, lintreport.Finding{
				Line:    l.Number,
				Message: "字下げした行・一覧の項目・前にコメントを置いた行の `Follow-up review:` は読みません。行頭から書きます",
			})
		}
	}
	return res, wellFormed, candidates
}

// placementFindings は、追従レビューの行の置き場を元の行で検査します。各行の前の元の行が空行で、最初の行から end
// （節の最後の元の行の番号）までに、追従レビューの行と空行のほかの行が無いことを見ます。lines が空なら違反はありません。
func placementFindings(lines map[int]bool, orig []string, end int) []lintreport.Finding {
	if len(lines) == 0 {
		return nil
	}
	var out []lintreport.Finding
	first := end
	for n := range lines {
		first = min(first, n)
		if n < 2 || strings.TrimSpace(orig[n-2]) != "" {
			out = append(out, lintreport.Finding{Line: n, Message: "追従レビューの行の前に空行がありません"})
		}
	}
	for n := first; n <= end; n++ {
		if lines[n] || strings.TrimSpace(orig[n-1]) == "" {
			continue
		}
		out = append(out, lintreport.Finding{
			Line:    n,
			Message: "追従レビューの行より後ろの節に、追従レビューの行と空行のほかの行があります。追従レビューの行は節の末尾に置きます",
		})
	}
	return out
}

// matchCandidates は、2つの経路で拾った行の番号の集合が食い違えば、片側にだけ在る行を名指して errCountMismatch を
// 返します。件数ではなく集合で比べるので、逆向きの食い違いが同じ数でも相殺しません。
func matchCandidates(candidates, found map[int]bool) error {
	if only := lineDiff(candidates, found); only != "" {
		return xerrors.Wrapf(errCountMismatch, "追従レビューの候補の行と、形で拾った行が食い違います（%s）", only)
	}
	return nil
}

// lineDiff は、片方にだけ在る行の番号を名指す文を返します。食い違いが無ければ空です。
func lineDiff(candidates, found map[int]bool) string {
	var parts []string
	for _, side := range []struct {
		name     string
		a, other map[int]bool
	}{{"候補にだけ在る", candidates, found}, {"形でだけ拾った", found, candidates}} {
		var only []int
		for n := range side.a {
			if !side.other[n] {
				only = append(only, n)
			}
		}
		if len(only) > 0 {
			sort.Ints(only)
			parts = append(parts, fmt.Sprintf("%s行: %v", side.name, only))
		}
	}
	return strings.Join(parts, "、")
}

// checkFollowupLine は、行頭が `Follow-up review` の1行の形・日付・件数・版を検査し、違反の文を返します。refDate は
// 参照日で、参照日の検査が通ったときだけ渡ります。
func checkFollowupLine(text string, refDate *time.Time) []string {
	f, ok := parseFollowup(text)
	if !ok {
		return []string{"追従レビューの行が `Follow-up review: YYYY-MM-DD (trigger: …; scope: …; versions read: Provider <版>…): items <n>; no difference <n>; deviation declared <n>; difference <n>; unjudged <n>` の形ではありません"}
	}
	var msgs []string
	date, err := time.Parse(dateLayout, f.date)
	switch {
	case err != nil:
		msgs = append(msgs, fmt.Sprintf("追従レビューの日付 %q を日付（%s）として読めません", f.date, dateShape))
	case refDate != nil && date.Before(*refDate):
		msgs = append(msgs, fmt.Sprintf("追従レビューの日付 %s が参照日 %s より前です", f.date, refDate.Format(dateLayout)))
	}
	for i, name := range followupMetaNames {
		if strings.TrimSpace(f.meta[i]) == "" {
			msgs = append(msgs, fmt.Sprintf("追従レビューの %s が空です", name))
		}
	}
	if !followupVersion.MatchString(f.meta[2]) {
		msgs = append(msgs, "追従レビューの versions read が `Provider <版>` で始まりません")
	}
	if providerVersion.MatchString(text) {
		msgs = append(msgs, "追従レビューの行に `AWS Provider` の版の字面があります。最初の参照の版と取り違えるので `versions read: Provider <版>` と書きます")
	}
	counts := make([]int64, len(followupCountNames))
	for i, name := range followupCountNames {
		v := f.counts[i]
		n, err := strconv.ParseInt(v, 10, 32)
		if !followupCount.MatchString(v) || err != nil {
			msgs = append(msgs, fmt.Sprintf("追従レビューの %s の件数 %q を数として読めません", name, v))
			return msgs
		}
		counts[i] = n
	}
	if counts[0] == 0 {
		msgs = append(msgs, "追従レビューの items が0件です")
	}
	if sum := counts[1] + counts[2] + counts[3] + counts[4]; sum != counts[0] {
		msgs = append(msgs, fmt.Sprintf("追従レビューの判定と未判定の件数の合計 %d が、items の %d 件と一致しません", sum, counts[0]))
	}
	return msgs
}

// 追従レビューの行の区切り。欄の間と件数の間はどちらも fieldSep で、difference の注記は noteOpen で開く。
const (
	fieldSep = "; "
	noteOpen = " ("
)

var (
	followupMetaNames  = []string{"trigger", "scope", "versions read"}
	followupCountNames = []string{"items", "no difference", "deviation declared", "difference", "unjudged"}
)

// followupFields は、追従レビューの1行を欄に分けたものです。meta は trigger・scope・versions read、counts は
// followupCountNames の順の件数の字面です。
type followupFields struct {
	date   string
	meta   [3]string
	counts [5]string
}

// parseFollowup は、追従レビューの1行を欄に分けます。欄の区切りは括弧の外の字面だけで読み、括弧の中の
// `; scope: ` や `; unjudged` は欄の中身として扱います。区切りが無い・重なる・順が違うときは ok が false です。
func parseFollowup(text string) (followupFields, bool) {
	var f followupFields
	rest, ok := strings.CutPrefix(text, followupLabel+": ")
	if !ok || len(rest) < dateLayoutSize {
		return f, false
	}
	f.date, rest = rest[:dateLayoutSize], rest[dateLayoutSize:]
	rest, ok = strings.CutPrefix(rest, " (")
	if !ok {
		return f, false
	}
	end := closingParen(rest)
	if end < 0 {
		return f, false
	}
	metaText, tail := rest[:end], rest[end+len(")"):]
	tail, ok = strings.CutPrefix(tail, ": ")
	if !ok {
		return f, false
	}

	if f.meta, ok = parseMeta(metaText); !ok {
		return f, false
	}
	if f.counts, ok = parseCounts(tail); !ok {
		return f, false
	}
	return f, true
}

// parseMeta は、括弧の中の `trigger: …; scope: …; versions read: …` を3つの欄に分けます。欄の名前は、括弧の外の `; ` の
// 直後でだけ読みます。最初の断片は trigger の値で、その中の `scope: ` は値の一部です。欄が重なる・順が違う・足りないときは
// ok が false です。
func parseMeta(metaText string) (meta [3]string, ok bool) {
	metaText, ok = strings.CutPrefix(metaText, followupMetaNames[0]+": ")
	if !ok {
		return meta, false
	}
	all := []string{followupMetaNames[0] + ": ", followupMetaNames[1] + ": ", followupMetaNames[2] + ": "}
	idx := 0
	for i, part := range splitOutside(metaText) {
		if i > 0 {
			label := metaLabel(part, all)
			switch {
			case label != "" && idx+1 < len(all) && label == all[idx+1]:
				idx++
				meta[idx] = strings.TrimPrefix(part, label)
				continue
			case label != "":
				return meta, false
			}
			meta[idx] += fieldSep
		}
		meta[idx] += part
	}
	return meta, idx == len(all)-1
}

// metaLabel は、part が始まる labels の欄の名前を返します。どれでも始まらなければ空です。
func metaLabel(part string, labels []string) string {
	label := ""
	for _, l := range labels {
		if strings.HasPrefix(part, l) {
			label = l
		}
	}
	return label
}

// parseCounts は、`items <n>; no difference <n>; deviation declared <n>; difference <n>[ (…)]; unjudged <n>` を、括弧の外の `; ` で
// 分け、followupCountNames の順の件数の字面を返します。数かどうかは見ません。項目の数・名前・順が違うときは ok が
// false です。
func parseCounts(tail string) (counts [5]string, ok bool) {
	items := splitOutside(tail)
	if len(items) != len(followupCountNames) {
		return counts, false
	}
	for i, name := range followupCountNames {
		v, found := strings.CutPrefix(items[i], name+" ")
		if !found {
			return counts, false
		}
		if i == 3 {
			if v, ok = stripNote(v); !ok {
				return counts, false
			}
		}
		counts[i] = v
	}
	return counts, true
}

// stripNote は、difference の件数の後ろの ` (…)` を外します。括弧が閉じない、閉じた後ろに字があるときは ok が false です。
// 括弧が無ければ v をそのまま返します。
func stripNote(v string) (string, bool) {
	p := strings.Index(v, noteOpen)
	if p < 0 {
		return v, true
	}
	if c := closingParen(v[p+len(noteOpen):]); c < 0 || p+len(noteOpen)+c+len(")") != len(v) {
		return v, false
	}
	return v[:p], true
}

// closingParen は、開いた括弧 `(` の直後から始まる s で、それを閉じる `)` の位置を返します。無ければ -1 です。
func closingParen(s string) int {
	depth := 0
	for i, r := range s {
		switch r {
		case '(':
			depth++
		case ')':
			if depth == 0 {
				return i
			}
			depth--
		}
	}
	return -1
}

// splitOutside は、s を括弧 `(` `)` の外の fieldSep で分けます。
func splitOutside(s string) []string {
	var parts []string
	depth, from := 0, 0
	for i, r := range s {
		switch {
		case r == '(':
			depth++
		case r == ')' && depth > 0:
			depth--
		case depth == 0 && strings.HasPrefix(s[i:], fieldSep):
			parts = append(parts, s[from:i])
			from = i + len(fieldSep)
		}
	}
	return append(parts, s[from:])
}

// isFollowupCandidate は、字下げ・引用の `>`・一覧の印（入れ子を含む）を外すと追従レビューの行に見えるかを
// 返します。checkFollowups が形で拾った行と突き合わせる、正規表現に依らない経路です。番号の印は桁数を問わない
// （形の経路は CommonMark の9桁までなので、10桁の番号は食い違いになり、止まります）。
//
// 形の経路より広く拾います。札を囲む強調と code span の印（`*`・`_`・バッククォート）、大文字小文字、ハイフン（Unicode の
// ダッシュを含む）・空白（NBSP や全角の空白を含む）・下線の揺れ（`**Follow-up Review**`・`Follow‑up review`）と、
// 訳の側の札 `追従レビュー` で始まる行も候補にします。どれも形の経路は拾わないので食い違いになり、散文として
// 黙って検査を逃れずに止まります。
func isFollowupCandidate(text string) bool {
	t := text
	for {
		next := stripMarkers(t)
		if next == t {
			break
		}
		t = next
	}
	t = strings.TrimLeft(t, "*_`")
	folded := foldLabel(t)
	if strings.HasPrefix(folded, foldLabel(followupLabelJa)) {
		return true
	}
	if t == "" || (t[0] != 'F' && t[0] != 'f') {
		return false
	}
	return strings.HasPrefix(folded, foldLabel(followupLabel))
}

// foldLabel は、s を小文字にし、ダッシュ・空白・下線・`*`・バッククォートを除いたものを返します。
func foldLabel(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Dash, r) || unicode.IsSpace(r) || r == '_' || r == '*' || r == '`' {
			return -1
		}
		return unicode.ToLower(r)
	}, s)
}

// stripMarkers は、t の行頭の字下げと引用の `>` を外し、続く一覧の印（`-`・`*`・`+` か、数字の後ろに `.` か `)`。
// どれも後ろに空白かタブが要る）を1段だけ外したものを返します。
func stripMarkers(t string) string {
	t = strings.TrimLeft(t, " \t>")
	for _, m := range []string{"-", "*", "+"} {
		if rest, ok := strings.CutPrefix(t, m); ok && (strings.HasPrefix(rest, " ") || strings.HasPrefix(rest, "\t")) {
			t = rest
		}
	}
	if i := strings.IndexFunc(t, func(r rune) bool { return r < '0' || r > '9' }); i > 0 && i < len(t)-1 && (t[i] == '.' || t[i] == ')') && (t[i+1] == ' ' || t[i+1] == '\t') {
		t = t[i+1:]
	}
	return t
}

// withoutLines は、番号が drop に在る行を除いた body を返します。
func withoutLines(body []scanLine, drop map[int]bool) []scanLine {
	out := make([]scanLine, 0, len(body))
	for _, l := range body {
		if !drop[l.Number] {
			out = append(out, l)
		}
	}
	return out
}

// checkDate は、節の `Reference date: ` の行が1つだけ在り、日付として読めるかを返します。違反のとき、行が無ければ
// line は 0 です。
func checkDate(body []scanLine) (line int, msg string, ok bool) {
	var found []scanLine
	for _, l := range body {
		if strings.HasPrefix(l.Text, datePrefix) {
			found = append(found, l)
		}
	}
	switch {
	case len(found) == 0:
		return 0, fmt.Sprintf("節に %q の行がありません", datePrefix+dateShape), false
	case len(found) > 1:
		return found[1].Number, fmt.Sprintf("%q の行が %d 件あります", strings.TrimSpace(datePrefix), len(found)), false
	}
	value := strings.TrimPrefix(found[0].Text, datePrefix)
	if len(value) < dateLayoutSize || !hasTail(value[dateLayoutSize:], dateTails) {
		return found[0].Number, fmt.Sprintf("参照日 %q を日付（%s）として読めません", value, dateShape), false
	}
	if _, err := time.Parse(dateLayout, value[:dateLayoutSize]); err != nil {
		return found[0].Number, fmt.Sprintf("参照日 %q を日付（%s）として読めません", value, dateShape), false
	}
	return found[0].Number, "", true
}

func hasProviderVersion(body []scanLine) bool {
	for _, l := range body {
		if providerVersion.MatchString(l.Text) {
			return true
		}
	}
	return false
}

// checkList は、節の label の行がちょうど1つ在り、その後に項目が1件以上続くことを検査します。needReason なら、
// 項目が `<知見>: <理由>` の両側を空でなく持つことも見ます。label の行が無い違反の Line は 0 です。
//
// 一覧は label の行の次から、次の label の行か見出しの手前までです。その中で `- ` で始まる行が項目で、`-` だけの行は
// 本文が空の項目です。字下げした行は直前の項目の続き、空行は読み飛ばします。それ以外の行は、後ろに項目が続けば
// 違反で、続かなければ一覧の後の文です。
func checkList(body []scanLine, label string, needReason bool) []lintreport.Finding {
	at := labelLines(body, label)
	switch {
	case len(at) == 0:
		return []lintreport.Finding{{Message: fmt.Sprintf("節に %q の行がありません", label)}}
	case len(at) > 1:
		return []lintreport.Finding{{Line: body[at[1]].Number, Message: fmt.Sprintf("%q の行が %d 件あります", label, len(at))}}
	}

	var findings, prose []lintreport.Finding
	items := 0
	for _, l := range body[at[0]+1:] {
		text := l.Text
		if isLabel(text, adoptedLabel) || isLabel(text, rejectedLabel) || l.Level > 0 {
			break
		}
		if strings.TrimSpace(text) == "" || strings.HasPrefix(text, " ") || strings.HasPrefix(text, "\t") {
			continue
		}
		item, ok := itemBody(text)
		if !ok {
			prose = append(prose, lintreport.Finding{Line: l.Number, Message: fmt.Sprintf("%q の一覧の途中に項目でない行があります", label)})
			continue
		}
		findings, prose = append(findings, prose...), nil
		items++
		if msg := itemProblem(item, label, needReason); msg != "" {
			findings = append(findings, lintreport.Finding{Line: l.Number, Message: msg})
		}
	}
	if items == 0 {
		findings = append(findings, lintreport.Finding{Line: body[at[0]].Number, Message: fmt.Sprintf("%q の後に項目がありません", label)})
	}
	return findings
}

// labelLines は、body の中の label の行の添字を昇順で返します。
func labelLines(body []scanLine, label string) []int {
	var at []int
	for i, l := range body {
		if isLabel(l.Text, label) {
			at = append(at, i)
		}
	}
	return at
}

// itemBody は、一覧の行 text が項目なら、その本文と true を返します。`-` だけの行は本文が空の項目です。
func itemBody(text string) (string, bool) {
	if item, ok := strings.CutPrefix(text, itemPrefix); ok {
		return item, true
	}
	return "", strings.TrimRight(text, " \t") == strings.TrimSpace(itemPrefix)
}

// itemProblem は、label の一覧の項目の本文 item の違反の文言を返し、違反が無ければ空を返します。needReason なら
// `<知見>: <理由>` の形も見ます。
func itemProblem(item, label string, needReason bool) string {
	if strings.TrimSpace(item) == "" {
		return fmt.Sprintf("%q の項目の本文が空です", label)
	}
	if !needReason {
		return ""
	}
	knowledge, reason, found := strings.Cut(item, reasonSep)
	if !found || strings.TrimSpace(knowledge) == "" || strings.TrimSpace(reason) == "" {
		return fmt.Sprintf("%q の項目が `<知見>: <理由>` の形ではありません", label)
	}
	return ""
}

func isLabel(text, label string) bool {
	return strings.TrimRight(text, " \t") == label
}
