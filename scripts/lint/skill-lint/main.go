// skill-lint は、スキルが名指しした先が実在することと、Claude Code と Codex の2つの環境の
// スキルとエージェントが揃っていることを検査します。
//
// スキルは**検査を持たない散文**です。名指しした make target が消えても、パスが動いても、
// 何も赤くなりません。嘘をついたスキルは、それを読んだ人が叩くまで嘘だと分からず、叩いた人は
// 「この手順は古い」ではなく「自分の環境が壊れている」と読みます。
//
// 見るもの:
//
//  1. `make <target>` の <target> が実在すること（スキルの文書と、役の本文。agentbody.go）
//  2. `/<skill>`（Codex の文書では `$<skill>` も）が、同じ環境のスキルに実在すること
//  3. パスが実在すること
//  4. `<skill>` §<N>（`/<skill>` §<N>・`$<skill>` §<N> も）が、そのスキルの SKILL.md が宣言する
//     番号付きの節に実在すること
//  5. 対になった見出しの参照（`<file>.md` … `## 見出し`、本書の`## 見出し`）が実在すること
//  6. .claude/ と .codex/ のスキルとエージェントが、互いに対を持つこと（parity.go）
//  7. .codex/agents/*.toml が TOML として読め、name・description・developer_instructions を持つこと
//     （agenttoml.go・codexdecl.go）
//  8. Codex のスキルの SKILL.md の front matter と agents/openai.yaml の interface（codexdecl.go）
//  9. クラスタのスキルの共通の本文が、宣言したハッシュと一致すること（core.go）
//
// 3 は**先頭セグメントが、リポジトリ直下か、参照元の隣か、参照元が属するスキルのディレクトリに
// 実在するものだけ**を対象にします。まだ無い領域を名指しした記述はずれではなく予告であり、
// その領域が作られた日に検査が自動で始まります。
//
// 例示と参照はフェンスの位置で分けます（lib/mdscan）。フェンスの外の inline code span は
// 実在するものを名指しする、という契約です。**行単位で検査を黙らせる口は持ちません** ——
// 通らない行を通すためのマーカは溜まり、対象が消えても残るためです。存在しないものを
// 述べたい文は、コードスパンに入れずに書きます。
package main

import (
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"scripts/lib/lintreport"
	"scripts/lib/makefilter"
	"scripts/lib/mdscan"
	"scripts/lib/xerrors"
)

const (
	toolName = "skill-lint"
	// 綴りは実ファイルと厳密に一致させること。macOS はファイル名の大文字小文字を区別しない
	// ので、取り違えても手元では開けてしまい、気づけない。
	makefile = "Makefile"
	// makefilesDir は、include される断片の置き場所です。ここの .mk は、makefile から include で
	// 辿れなければなりません。
	makefilesDir = ".makefiles"
	makefileExt  = ".mk"
	skillDoc     = ".md"
	skillEntry   = "SKILL.md"
	scratchDir   = "tmp"
	// selfPrefix は、見出しの span が参照元の文書そのものを指すことを示す直前の語です。間の空白は問いません。
	selfPrefix = "本書の"
	// elisionMark は、make の span の中で何かを省いた印です。語の途中の3点（綴りの誤りかもしれない）は含めない。
	elisionMark = "..."
	// readFailure は、読めなかったファイルかディレクトリのパスをエラーに添える書式です。
	readFailure = "%s の読み取り"
)

// tree は、スキルを置く環境1つです。スキルの参照は、参照元と同じ環境のスキルへ解決します ——
// 2つの環境は移植の途中で食い違い得るので、片方の索引で他方を通すと、移植漏れが緑になります。
type tree struct {
	skillsDir string
	skillRef  *regexp.Regexp
}

var (
	claudeTree = tree{skillsDir: ".claude/skills", skillRef: regexp.MustCompile(`^/([a-z][a-z0-9-]*)$`)}
	codexTree  = tree{skillsDir: ".codex/skills", skillRef: regexp.MustCompile(`^[/$]([a-z][a-z0-9-]*)$`)}
)

var (
	// make の起動。`make foo` / `make foo bar` / `make -s foo` を拾う。
	makeInvocation = regexp.MustCompile(`^make(\s|$)`)
	// make へ渡してよい形。外れた語が出たときの扱いは makeTargets を見よ。
	makeArgument = regexp.MustCompile(`^[A-Za-z0-9_%.<>{},*/-]+$`)
	// include の行。`-include` / `sinclude` も拾うのは、読まずに通すのではなく、誤りとして返すためである。
	includeLine = regexp.MustCompile(`^ *(-include|sinclude|include)(?:[ \t]+(.*))?$`)
	// .PHONY の宣言。`##` 以降はヘルプの注記で、ターゲット名ではない。
	phonyLine = regexp.MustCompile(`^\.PHONY:\s*(.+)$`)
	// 規則の行。`target: prereq` の形。`X = v` はコロンが無いので当たらないが、`X := v` は
	// 当たる —— 代入を規則から外すのは parseTargets である。
	ruleLine         = regexp.MustCompile(`^([A-Za-z0-9_%.+/ -]+):(.*)$`)
	quietPrefixLine  = regexp.MustCompile(`^override[ \t]+AI_QUIET_PREFIX[ \t]*:=[ \t]*([a-z][a-z0-9]*-)[ \t]*$`)
	quietExcludeLine = regexp.MustCompile(`^override[ \t]+AI_QUIET_EXCLUDE[ \t]*\+=([^$\\]*)$`)
	// quietName は、2つの変数の名前の出現。`$(` の直後（参照）のものは宣言ではない。
	defineStart = regexp.MustCompile(`^[ \t]*(?:(?:export|override)[ \t]+)*define[ \t]+(\S+)`)
	defineEnd   = regexp.MustCompile(`^[ \t]*endef(?:[ \t]|$)`)
	quietName   = regexp.MustCompile(`(^|[^(])\b(AI_QUIET_PREFIX|AI_QUIET_EXCLUDE)\b`)
	// パスに見えて参照ではないもの。空白とシェル / URL の約物を含む span は文章か command である。
	notAPath = regexp.MustCompile("[\\s$\\\\#?!\"'()|`:;@]")
	// Go の再帰指定（`scripts/...` の形）。パスではなく範囲の指定である。
	elision = regexp.MustCompile(`\.\.\.`)
	// `pkg/foo.Bar` —— パスではなく、パッケージと公開シンボルの組。
	packageSymbol = regexp.MustCompile(`^(.*)\.[A-Z][A-Za-z0-9_]*$`)
	// glob とプレースホルダ。含むものは、実体ではなく形を指している。
	wildcard = regexp.MustCompile(`[*<]`)
	// 見出しの形をした span。判定するのは対になったものだけである（checkDoc）。
	headingRef = regexp.MustCompile(`^#{1,6} \S`)
)

// 番兵（ADR-0702 決定13-14）。「違反が無かった」と「何も見なかった」を区別するため、
// 何も見なかったものは違反（1）とは別の終了コードで返す。
var (
	errNoSkill      = xerrors.New("スキルを1件も見つけられません")
	errNoAgent      = xerrors.New("エージェントを1件も見つけられません")
	errNoSkillDoc   = xerrors.New("スキルの文書が1件も見つかりません")
	errNoMakeTarget = xerrors.New("make のターゲットを1件も読めません")
	errNoReference  = xerrors.New("文書から参照を1件も読めません")
	// errSpanMismatch は、位置を持つ span の抽出と lib/mdscan の抽出が食い違ったことを表します
	// （ADR-0702 決定15）。片方が壊れた日に、そこだけ検査が消えるのを防ぎます。
	errSpanMismatch = xerrors.New("inline code span の抽出が lib/mdscan と食い違います")
	// errUnreachedMakefile は、.makefiles/ の .mk を makefile から include で辿れなかったことを表します
	// （ADR-0702 決定15）。include の読み方が壊れた日に、そこのターゲットが黙って集合から落ちるのを防ぎます。
	errUnreachedMakefile = xerrors.New("makefile から include で辿れない .mk があります")
	// errQuietDecl は、静かに走らせる入口の接頭辞（AI_QUIET_PREFIX）か対象外（AI_QUIET_EXCLUDE）の宣言を読めないことを
	// 表します。
	errQuietDecl = xerrors.New("静かに走らせる入口の宣言を読めません")
	errInclude   = xerrors.New("include の行を解釈できません")
	errFindings  = xerrors.New("不整合があります")
)

// 終了コード。何を 2 にするかは exitCode が持ちます。
const (
	exitOK      = 0
	exitFailure = 1
	exitNotSeen = 2
)

func main() {
	log.SetFlags(0)
	err := run(os.Args[1:], os.Stdout, platformOnly)
	if err != nil {
		log.Printf("❌ %s: %v", toolName, err)
	}
	os.Exit(exitCode(err))
}

// exitCode は、run の結果を終了コードへ写します。
func exitCode(err error) int {
	switch {
	case err == nil:
		return exitOK
	case xerrors.Is(err, errNoSkill), xerrors.Is(err, errNoAgent), xerrors.Is(err, errNoSkillDoc), xerrors.Is(err, errNoAgentBody),
		xerrors.Is(err, errNoMakeTarget), xerrors.Is(err, errNoReference),
		xerrors.Is(err, errSpanMismatch), xerrors.Is(err, errUnreachedMakefile), xerrors.Is(err, errQuietDecl),
		xerrors.Is(err, errNoCore), xerrors.Is(err, errCoreDecl):
		return exitNotSeen
	default:
		return exitFailure
	}
}

func run(args []string, out io.Writer, exemptions map[subject]string) error {
	fs := flag.NewFlagSet(toolName, flag.ContinueOnError)
	fs.SetOutput(out)
	root := fs.String("root", ".", "リポジトリのルート")
	if err := fs.Parse(args); err != nil {
		return xerrors.Wrap(err, "引数の解釈")
	}

	targets, err := collectMakeTargets(*root)
	if err != nil {
		return err
	}
	if len(targets.exact) == 0 && len(targets.patterns) == 0 {
		return errNoMakeTarget
	}

	roots, err := rootEntries(*root)
	if err != nil {
		return err
	}

	inv, err := collectInventory(*root)
	if err != nil {
		return err
	}
	findings, err := checkParity(inv, exemptions)
	if err != nil {
		return err
	}
	layout, err := checkCodexLayout(*root, inv.skills.codex)
	if err != nil {
		return err
	}
	findings = append(findings, layout...)
	agents, err := checkAgentFiles(*root, inv.agents.codex)
	if err != nil {
		return err
	}
	findings = append(findings, agents...)
	bodies, err := collectAgentBodies(*root, inv.agents)
	if err != nil {
		return withFindings(out, findings, err)
	}
	bodyFindings, bodyRefs, err := checkAgentBodies(bodies, targets, codeSpans)
	findings = append(findings, bodyFindings...)
	if err != nil {
		return withFindings(out, findings, err)
	}

	docCount, refs := 0, 0
	for _, t := range []struct {
		tree   tree
		skills map[string]bool
	}{{claudeTree, inv.skills.claude}, {codexTree, inv.skills.codex}} {
		f, docs, n, err := checkTree(*root, t.tree, t.skills, roots, targets)
		if err != nil {
			return err
		}
		findings = append(findings, f...)
		docCount += docs
		refs += n
	}

	core, coreCount, err := checkCore(*root)
	if err != nil {
		return withFindings(out, findings, err)
	}
	findings = append(findings, core...)

	if len(findings) > 0 {
		lintreport.Sort(findings)
		fmt.Fprintf(out, "❌ %s: %d 件の不整合\n\n", toolName, len(findings))
		fmt.Fprintln(out, lintreport.Format(findings))
		return xerrors.Wrapf(errFindings, "%d 件", len(findings))
	}

	fmt.Fprintf(out, "✅ %s: 文書 %d 件の参照 %d 件と、役の本文 %d 件の make の参照 %d 件が実在し、スキル %d 件・エージェント %d 件が両方の環境に揃い、クラスタの共通の本文 %d 件が宣言と一致することを確認しました\n",
		toolName, docCount, refs, len(bodies), bodyRefs, len(inv.skills.claude), len(inv.agents.claude), coreCount)
	return nil
}

// withFindings は、検査を err で打ち切る前に、それまでに見つけた違反を out へ出し、err を返します。
// 役の宣言の欠けは役の本文の番兵の原因でもあるので、番兵だけを出すと、どのファイルのどのキーかが消えます。
func withFindings(out io.Writer, findings []lintreport.Finding, err error) error {
	if len(findings) > 0 {
		lintreport.Sort(findings)
		fmt.Fprintf(out, "❌ %s: %d 件の不整合（検査はこの後のエラーで打ち切りました）\n\n", toolName, len(findings))
		fmt.Fprintln(out, lintreport.Format(findings))
	}
	return err
}

// checkTree は、1つの環境の文書をすべて検査し、違反と、文書の件数と、確かめた参照の件数を返します。
//
// 文書0件と参照0件は環境ごとに番兵で返します。合算で見ると、片方の環境の抽出が壊れた日も
// もう片方の件数で緑になります。
func checkTree(root string, t tree, skills, roots map[string]bool, targets targetSet) ([]lintreport.Finding, int, int, error) {
	docs, err := collectDocs(root, t.skillsDir)
	if err != nil {
		return nil, 0, 0, err
	}
	if len(docs) == 0 {
		return nil, 0, 0, xerrors.Wrapf(errNoSkillDoc, "%s", t.skillsDir)
	}
	sections, err := collectSections(root, t.skillsDir, skills)
	if err != nil {
		return nil, 0, 0, err
	}

	e := env{root: root, skillsDir: t.skillsDir, roots: roots, targets: targets, skills: skills, skillRef: t.skillRef, sections: sections, headings: map[string][]string{}, spans: codeSpans}
	var findings []lintreport.Finding
	refs := 0
	for _, doc := range docs {
		content, err := os.ReadFile(filepath.Clean(filepath.Join(root, doc)))
		if err != nil {
			return nil, 0, 0, xerrors.Wrapf(err, readFailure, doc)
		}
		f, n, err := checkDoc(doc, content, e)
		if err != nil {
			return nil, 0, 0, err
		}
		findings = append(findings, f...)
		refs += n
	}

	// 対象の文書が在るのに参照が1件も取れないなら、壊れているのは抽出の側である。
	// ここを塞がないと、span を1つも取り出せなくなった日に「参照 0 件」で緑を返す。
	if refs == 0 {
		return nil, 0, 0, xerrors.Wrapf(errNoReference, "%s", t.skillsDir)
	}
	return findings, len(docs), refs, nil
}

type env struct {
	root      string
	skillsDir string
	roots     map[string]bool
	targets   targetSet
	skills    map[string]bool
	skillRef  *regexp.Regexp
	// sections は、番号付きの節を1つ以上宣言するスキルごとの節の番号です。無いスキルは持ちません。
	sections map[string]map[int]bool
	// headings は、見出しを読んだ文書の見出し行です。同じ文書を何度も読まないために持ちます。
	headings map[string][]string
	// spans は、行から位置つきの span を取り出します。checkDoc はその結果を lib/mdscan の抽出と突き合わせます。
	spans func(line string) []codeSpan
}

// checkDoc は文書1件を検査し、違反と、実在を確かめた参照の件数を返します。
//
// 0 件が意味するもの（抽出の破損）とその扱いは、checkTree の errNoReference の分岐が持ちます。
// 見出しの参照先の文書が読めないことはエラーです —— 違反として報告すると、読めない文書の見出しを
// 名指しした参照すべてが、確かめられないまま1件の違反へ畳まれます。
func checkDoc(doc string, content []byte, e env) ([]lintreport.Finding, int, error) {
	c := &docCheck{doc: doc, dir: filepath.Dir(doc), home: skillDir(e.skillsDir, doc), e: e}
	for _, line := range mdscan.Lines(content) {
		if err := c.checkLine(line); err != nil {
			return nil, 0, err
		}
	}
	return c.findings, c.refs, nil
}

// docCheck は、文書1件の検査で溜めた違反と、実在を確かめた参照の件数です。
type docCheck struct {
	doc, dir string
	// home は、doc が属するスキルのディレクトリです（skillDir）。
	home     string
	e        env
	findings []lintreport.Finding
	refs     int
}

// pairedDoc は、行の中でここまでに `.md` のパスの span が現れたか（seen）と、その実体（file）です。
// file が空なら、そのパスは実在しない（違反は既に報告した）か、1つの文書に定まらない。
type pairedDoc struct {
	seen bool
	file string
}

// add は、line 行目の違反 msg を溜めます。
func (c *docCheck) add(line int, msg string) {
	c.findings = append(c.findings, lintreport.Finding{File: c.doc, Line: line, Message: msg})
}

// checkLine は、行1つの span を順に照らします。span の抽出が lib/mdscan と食い違うか、見出しの参照先の文書が
// 読めなければ誤りを返します。
func (c *docCheck) checkLine(line mdscan.Line) error {
	spans := c.e.spans(line.Text)
	if err := sameSpans(spans, mdscan.InlineCodes(line.Text)); err != nil {
		return xerrors.Wrapf(err, "%s:%d", c.doc, line.Number)
	}
	report := func(msg string) { c.add(line.Number, msg) }
	var paired pairedDoc
	for _, s := range spans {
		span := s.text
		switch {
		case makeInvocation.MatchString(span):
			n, findings := makeRefFindings(c.doc, line.Number, span, c.e.targets)
			c.refs += n
			c.findings = append(c.findings, findings...)
		case c.e.skillRef.MatchString(span):
			c.refs++
			name := c.e.skillRef.FindStringSubmatch(span)[1]
			if !c.e.skills[name] {
				report("存在しないスキルを参照しています: `" + span + "`")
				continue
			}
			c.refs += checkSectionRefs(name, span, line.Text[s.end:], c.e.sections, report)
		case c.e.skills[span]:
			c.refs += checkSectionRefs(span, span, line.Text[s.end:], c.e.sections, report)
		case headingRef.MatchString(span):
			if err := c.checkHeading(line, s, paired); err != nil {
				return err
			}
		default:
			c.checkPath(line.Number, span, &paired)
		}
	}
	return nil
}

// checkHeading は、見出しの span s を、直前の「本書の」なら doc の、そうでなく paired が実体を持てばその文書の
// 見出しに照らします。どちらでもない見出しの形は、出力の雛形などであって参照ではないので照らしません。
func (c *docCheck) checkHeading(line mdscan.Line, s codeSpan, paired pairedDoc) error {
	var file string
	switch {
	case strings.HasSuffix(strings.TrimRight(line.Text[:s.start], " \t"), selfPrefix):
		file = c.doc
	case paired.seen && paired.file != "":
		file = paired.file
	default:
		return nil
	}
	heads, err := c.e.headingsOf(file)
	if err != nil {
		return err
	}
	c.refs++
	if !hasHeading(heads, s.text) {
		c.add(line.Number, "存在しない見出しを参照しています: `"+file+"` の `"+s.text+"`")
	}
	return nil
}

// checkPath は、span をパスとして照らします。`.md` のパスなら、paired をその実体へ置き換えます。
func (c *docCheck) checkPath(line int, span string, paired *pairedDoc) {
	base := c.dir
	path, ok := asRepoPath(span, c.e.roots, base, c.e.root)
	if !ok && c.home != "" && c.home != c.dir && headOnlyIn(span, c.e.roots, c.e.root, c.dir, c.home) {
		base = c.home
		path, ok = asRepoPath(span, c.e.roots, base, c.e.root)
	}
	if !ok {
		return
	}
	c.refs++
	exists := pathExists(c.e.root, base, path)
	if !exists {
		c.add(line, "存在しないパスを参照しています: `"+span+"`")
	}
	if strings.HasSuffix(path, skillDoc) {
		*paired = pairedDoc{seen: true}
		if exists {
			paired.file = docFile(c.e.root, base, path)
		}
	}
}

// makeRefFindings は `make ...` の span が名指す target を照らし、照らした件数と、file の line 行目の違反を返します。
func makeRefFindings(file string, line int, span string, targets targetSet) (int, []lintreport.Finding) {
	n, problems := makeRefProblems(span, targets)
	findings := make([]lintreport.Finding, 0, len(problems))
	for _, p := range problems {
		findings = append(findings, lintreport.Finding{File: file, Line: line, Message: p})
	}
	return n, findings
}

// skillDir は、doc が属するスキルのディレクトリ（skillsDir/<名前>）を返します。無ければ空。
func skillDir(skillsDir, doc string) string {
	if skillsDir == "" {
		return ""
	}
	rel, ok := strings.CutPrefix(doc, skillsDir+"/")
	if !ok {
		return ""
	}
	name, rest, ok := strings.Cut(rel, "/")
	if !ok || name == "" || rest == "" {
		return ""
	}
	return skillsDir + "/" + name
}

// headOnlyIn は、span の先頭セグメントが home にだけ在るかを返します。asRepoPath は隣で解決したパッケージの
// シンボルも外すので、それを home から判定し直すと、存在しないパスとして誤って違反にする。
func headOnlyIn(span string, roots map[string]bool, root, dir, home string) bool {
	head, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimSpace(span), "./"), "/")
	return !roots[head] && !existsIn(filepath.Join(root, dir), head) && existsIn(filepath.Join(root, home), head)
}

// docFile は、実在を確かめた `.md` のパスを root からの相対パスへ解決します。glob・プレースホルダ・
// 列挙を含むものは1つの文書に定まらないので空を返します。
func docFile(root, fromDir, path string) string {
	if wildcard.MatchString(path) || strings.Contains(path, "{") {
		return ""
	}
	target, ok := locate(root, fromDir, path)
	if !ok {
		return ""
	}
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return ""
	}
	return filepath.ToSlash(rel)
}

// checkSectionRefs は、スキル name を名指した span の直後の文字 rest が節の参照なら、その節が
// name の SKILL.md に在るかを確かめ、違反を report へ渡し、確かめた参照の件数を返します。
//
// 番号付きの節を1つも宣言しないスキルへの節の参照は違反です —— 判定しないで通すと、節を持っていた
// スキルが節を失った日に、そのスキルを名指すすべての節の参照が黙って検査の外へ出ます。
func checkSectionRefs(name, span, rest string, sections map[string]map[int]bool, report func(string)) int {
	nums, err := sectionRefs(rest)
	refs := len(nums)
	if err != nil {
		refs++
		report(fmt.Sprintf("存在しない節を参照しています: `%s` の %v", span, err))
	}
	declared := sections[name]
	for _, n := range nums {
		switch {
		case len(declared) == 0:
			report(fmt.Sprintf("番号付きの節を宣言しないスキルの節を参照しています: `%s` §%d", span, n))
		case !declared[n]:
			report(fmt.Sprintf("存在しない節を参照しています: `%s` §%d", span, n))
		}
	}
	return refs
}

// headingsOf は、root からの相対パス file の見出し行を返します。
func (e env) headingsOf(file string) ([]string, error) {
	if heads, ok := e.headings[file]; ok {
		return heads, nil
	}
	content, err := os.ReadFile(filepath.Clean(filepath.Join(e.root, filepath.FromSlash(file))))
	if err != nil {
		return nil, xerrors.Wrapf(err, readFailure, file)
	}
	heads := headingLines(content)
	e.headings[file] = heads
	return heads, nil
}

// makeRefProblems は `make ...` の span が名指す target を照らし、照らした件数と違反の文言を返します。
// スキルの文書と役の本文が同じ規則で照らされるよう、規則はここだけが持ちます。
func makeRefProblems(span string, targets targetSet) (int, []string) {
	names := makeTargets(span)
	var problems []string
	for _, target := range names {
		switch {
		case targets.quietExcludedRef(target):
			problems = append(problems, "静かに走らせる入口の対象外の target を接頭辞つきで呼んでいます: `make "+target+"`")
		case !targets.has(target):
			problems = append(problems, "存在しない make ターゲットを参照しています: `make "+target+"`")
		}
	}
	return len(names), problems
}

// makeTargets は `make ...` の span からターゲット名を取り出します。
//
// make へ渡せない形の語が出た時点で**打ち切ります**。`make test 2>&1` の `2>&1` や
// `make DB=local migrate` の `DB=local` は、その後ろにターゲットが続くとは限らず、
// 読み違えて存在しない名前を報告するより、読まないほうが害が小さい。`make ... | tee` の `...` も
// 同じく打ち切る —— 特定のターゲットではなく、何かを省いた印である。
func makeTargets(span string) []string {
	var targets []string
	for _, token := range strings.Fields(span)[1:] {
		if strings.HasPrefix(token, "-") {
			continue
		}
		if !makeArgument.MatchString(token) || token == elisionMark {
			break
		}
		targets = append(targets, token)
	}
	return targets
}

type targetSet struct {
	exact    map[string]bool
	patterns []*regexp.Regexp
	// quietPrefix と quietExclude は、target を静かに走らせる入口（.makefiles/agents/quiet.mk）の接頭辞と、
	// 包まない target のパターン（make の filter の形）。
	quietPrefix  string
	quietExclude []string
}

func (t targetSet) has(name string) bool {
	if t.exact[name] {
		return true
	}
	if found, quiet := t.hasQuiet(name); quiet {
		return found
	}
	for _, p := range t.patterns {
		if p.MatchString(name) {
			return true
		}
	}
	return t.hasPlaceholder(name)
}

// hasQuiet は、name が静かに走らせる入口の接頭辞を持つとき、接頭辞を外した名前が実在の target かを返します。2つ目の値は、
// name が接頭辞を持つか。接頭辞だけ、接頭辞を重ねたもの、対象外の target を包むものは実在しない。
func (t targetSet) hasQuiet(name string) (found, quiet bool) {
	if t.quietPrefix == "" {
		return false, false
	}
	inner, ok := strings.CutPrefix(name, t.quietPrefix)
	if !ok {
		return false, false
	}
	if inner == "" || strings.HasPrefix(inner, t.quietPrefix) || t.quietExcluded(inner) {
		return false, true
	}

	return t.has(inner), true
}

// hasPlaceholder は、name がプレースホルダで書いた形のとき、その形に当たる実在のターゲットが1つでもあるかを返します。
// 文書の側がプレースホルダで書いている場合、指しているのは特定のターゲットではなく形である。
func (t targetSet) hasPlaceholder(name string) bool {
	if !wildcard.MatchString(name) {
		return false
	}
	re := placeholderPattern(name)
	for exact := range t.exact {
		if re.MatchString(exact) {
			return true
		}
	}

	return false
}

// collectMakeTargets は makefile と、そこから include で辿れる .mk からターゲット名を集めます。
//
// **`make help` の一覧を正としない。** あれは `.PHONY: <name> ##` という注記を持つものだけを
// 並べるため、注記を持たない help 自身が一覧に出ない。include を辿って宣言そのものを読む。
//
// 辿った結果は .makefiles/ の .mk の一覧と突き合わせ、辿れなかったものは errUnreachedMakefile で返します。
func collectMakeTargets(root string) (targetSet, error) {
	set := targetSet{exact: map[string]bool{}}

	r, err := os.OpenRoot(root)
	if err != nil {
		return set, xerrors.Wrapf(err, "%s を開く", root)
	}
	defer func() { _ = r.Close() }()

	reached := map[string]bool{makefile: true}
	for queue := []string{makefile}; len(queue) > 0; queue = queue[1:] {
		f := queue[0]
		c, err := r.ReadFile(f)
		if err != nil {
			return set, xerrors.Wrapf(err, readFailure, f)
		}
		names, err := includes(string(c))
		if err != nil {
			return set, xerrors.Wrapf(err, "%s", f)
		}
		for _, n := range names {
			n = filepath.ToSlash(filepath.Clean(n))
			if !reached[n] {
				reached[n] = true
				queue = append(queue, n)
			}
		}
		for _, name := range parseTargets(string(c)) {
			addTarget(&set, name)
		}
		if err := parseQuiet(string(c), &set); err != nil {
			return set, xerrors.Wrapf(err, "%s", f)
		}
	}

	unreached, err := unreachedMakefiles(root, reached)
	if err != nil {
		return set, err
	}
	if len(unreached) > 0 {
		return set, xerrors.Wrapf(errUnreachedMakefile, "%s", strings.Join(unreached, ", "))
	}
	if len(set.exact) == 0 {
		return set, nil // 0件は呼び手が errNoMakeTarget で返す
	}
	return set, checkQuiet(set)
}

// includes は、make の断片 content の include の行が名指すファイルを、書かれた順に返します。
//
// 行末の注釈を落とし、1行に並んだ複数の名前を読みます。読めない行は errInclude で返します ——
// 読み飛ばすと、そこが名指す .mk のターゲットが黙って集合から落ちます。`-include` / `sinclude` は
// ファイルが無ければ黙って通るので、集まるターゲットがその日の作業ツリーで変わります。変数と glob は
// 展開しないと名前が定まりません。
func includes(content string) ([]string, error) {
	var files []string
	for i, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(line, "\t") {
			continue // レシピ行
		}
		m := includeLine.FindStringSubmatch(stripComment(line))
		if m == nil {
			continue
		}
		names := strings.Fields(m[2])
		switch {
		case m[1] != "include":
			return nil, xerrors.Wrapf(errInclude, "%d 行目: `%s` は無いファイルを黙って飛ばします", i+1, m[1])
		case strings.HasSuffix(strings.TrimRight(m[2], " \t"), "\\"):
			return nil, xerrors.Wrapf(errInclude, "%d 行目: 行の継続は読みません", i+1)
		case len(names) == 0:
			return nil, xerrors.Wrapf(errInclude, "%d 行目: 名前がありません", i+1)
		}
		for _, n := range names {
			if strings.ContainsAny(n, "$*?[") {
				return nil, xerrors.Wrapf(errInclude, "%d 行目: `%s` は展開しないと名前が定まりません", i+1, n)
			}
		}
		files = append(files, names...)
	}
	return files, nil
}

// stripComment は、make の行から注釈（`\#` で逃がしていない `#` 以降）を落とします。
func stripComment(line string) string {
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '\\':
			i++
		case '#':
			return line[:i]
		}
	}
	return line
}

// unreachedMakefiles は、.makefiles/ の下の .mk のうち、reached に無いものを root からの相対パスで返します。
// .makefiles/ が無ければ空を返します。
func unreachedMakefiles(root string, reached map[string]bool) ([]string, error) {
	var out []string
	err := filepath.WalkDir(filepath.Join(root, makefilesDir), func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(p, makefileExt) {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		if rel = filepath.ToSlash(rel); !reached[rel] {
			out = append(out, rel)
		}
		return nil
	})
	if xerrors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, xerrors.Wrapf(err, "%s の走査", makefilesDir)
	}
	sort.Strings(out)
	return out, nil
}

func parseTargets(content string) []string {
	var names []string
	for _, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(line, "\t") {
			continue // レシピ行
		}
		if m := phonyLine.FindStringSubmatch(line); m != nil {
			decl, _, _ := strings.Cut(m[1], "##")
			names = append(names, strings.Fields(decl)...)
			continue
		}
		m := ruleLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		// 代入は規則ではない。先頭の `:` を落としてから見るのは、`X ::= v` が m[2] に `:= v` を
		// 残すためで、`=` だけを見ると VAR がターゲットとして集まる。`a:: b` は二重コロンの
		// 規則なので、落とした後に `=` が来ない形として残る。
		if strings.HasPrefix(strings.TrimLeft(m[2], ":"), "=") {
			continue
		}
		names = append(names, strings.Fields(m[1])...)
	}
	return names
}

func (t targetSet) quietExcluded(name string) bool {
	return makefilter.Any(t.quietExclude, name)
}

// quietExcludedRef は、name が接頭辞を付けて対象外の target を呼んでいるかを返します。
func (t targetSet) quietExcludedRef(name string) bool {
	inner, ok := strings.CutPrefix(name, t.quietPrefix)
	return t.quietPrefix != "" && ok && t.quietExcluded(inner)
}

// parseQuiet は、make の断片 content から、静かに走らせる入口の接頭辞（`override AI_QUIET_PREFIX := <接頭辞>`）と、
// 対象外のパターン（`override AI_QUIET_EXCLUDE += <パターン> ...`。override なのは、コマンドラインの代入で一覧が
// 消えないため）を set へ読みます。define の本文は読まない。2つの変数をほかの形で書いた行、
// 接頭辞の2度目の代入は errQuietDecl —— 読めない形を飛ばすと、make が持つ値と、ここで照らす値が黙って割れる。
func parseQuiet(content string, set *targetSet) error {
	depth := 0
	for i, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(line, "\t") {
			continue // レシピ行
		}
		line = strings.TrimRight(stripComment(line), " \t")
		inDefine, err := quietDefine(line, i+1, &depth)
		if err != nil {
			return err
		}
		if inDefine {
			continue // define の本文は make が展開するまで代入ではない
		}
		if err := quietAssign(line, i+1, set); err != nil {
			return err
		}
	}
	if depth > 0 {
		return xerrors.Wrapf(errQuietDecl, "閉じていない define があります")
	}
	return nil
}

// quietDefine は、行 line（n 行目）が define の開き・本文・閉じのどれかなら深さ depth を進めて真を返します。2つの変数を
// define で書いた行は errQuietDecl。
func quietDefine(line string, n int, depth *int) (bool, error) {
	if m := defineStart.FindStringSubmatch(line); m != nil {
		if *depth == 0 && (m[1] == "AI_QUIET_PREFIX" || m[1] == "AI_QUIET_EXCLUDE") {
			return false, xerrors.Wrapf(errQuietDecl, "%d 行目: %s を define で書いています", n, m[1])
		}
		*depth++
		return true, nil
	}
	if *depth == 0 {
		return false, nil
	}
	if defineEnd.MatchString(line) {
		*depth--
	}
	return true, nil
}

// quietAssign は、define の外の行 line（n 行目）から、接頭辞と対象外のパターンの代入を set へ読みます。2つの変数を
// ほかの形で書いた行と、接頭辞の2度目の代入は errQuietDecl。
func quietAssign(line string, n int, set *targetSet) error {
	if m := quietPrefixLine.FindStringSubmatch(line); m != nil {
		if set.quietPrefix != "" {
			return xerrors.Wrapf(errQuietDecl, "%d 行目: AI_QUIET_PREFIX を2度代入しています", n)
		}
		set.quietPrefix = m[1]
		return nil
	}
	if m := quietExcludeLine.FindStringSubmatch(line); m != nil {
		set.quietExclude = append(set.quietExclude, strings.Fields(m[1])...)
		return nil
	}
	if quietName.MatchString(line) {
		return xerrors.Wrapf(errQuietDecl, "%d 行目: 読める形（override AI_QUIET_PREFIX := <接頭辞>・override AI_QUIET_EXCLUDE += <パターン>）ではありません: %s", n, line)
	}
	return nil
}

// checkQuiet は、集めた接頭辞と対象外がそろい、対象外のパターンがどれも実在の target に当たるかを確かめます。
func checkQuiet(set targetSet) error {
	if set.quietPrefix == "" {
		return xerrors.Wrapf(errQuietDecl, "AI_QUIET_PREFIX の代入がありません")
	}
	if len(set.quietExclude) == 0 {
		return xerrors.Wrapf(errQuietDecl, "AI_QUIET_EXCLUDE が0件です")
	}
	names := make([]string, 0, len(set.exact))
	for name := range set.exact {
		names = append(names, name)
	}
	for _, p := range set.quietExclude {
		if !anyMatch(p, names) {
			return xerrors.Wrapf(errQuietDecl, "対象外の %s はどの target にも当たりません", p)
		}
	}
	return nil
}

// anyMatch は、names のどれかが p に当たるかを返します。
func anyMatch(p string, names []string) bool {
	for _, n := range names {
		if makefilter.Match(p, n) {
			return true
		}
	}
	return false
}

// addTarget は集合へ1件加えます。`%` を含むものは接尾規則なので、当たる名前の形として持ちます。
func addTarget(set *targetSet, name string) {
	if name == "" || strings.HasPrefix(name, ".") {
		return // .PHONY / .DEFAULT_GOAL などの特殊ターゲット
	}
	if strings.Contains(name, "%") {
		parts := strings.Split(name, "%")
		for i, p := range parts {
			parts[i] = regexp.QuoteMeta(p)
		}
		set.patterns = append(set.patterns, regexp.MustCompile("^"+strings.Join(parts, ".+")+"$"))
		return
	}
	set.exact[name] = true
}

// placeholderPattern は、文書が書いたプレースホルダを、実在のターゲットに当てる形へ変えます。
func placeholderPattern(text string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(text); {
		switch text[i] {
		case '*':
			b.WriteString(".+")
			i++
		case '<':
			if j := strings.IndexByte(text[i:], '>'); j >= 0 {
				b.WriteString(".+")
				i += j + 1
				continue
			}
			b.WriteString(regexp.QuoteMeta(string(text[i])))
			i++
		default:
			b.WriteString(regexp.QuoteMeta(string(text[i])))
			i++
		}
	}
	b.WriteString("$")
	return regexp.MustCompile(b.String())
}

// collectSkills は、dir の直下のディレクトリ名をスキルとして集めます。
//
// 0件は番兵で返します。ディレクトリが空になった日に、対の検査も参照の解決も何も見ずに緑になるためです。
func collectSkills(root, dir string) (map[string]bool, error) {
	entries, err := os.ReadDir(filepath.Join(root, dir))
	if err != nil {
		return nil, xerrors.Wrapf(err, readFailure, dir)
	}
	skills := map[string]bool{}
	for _, e := range entries {
		if e.IsDir() {
			skills[e.Name()] = true
		}
	}
	if len(skills) == 0 {
		return nil, xerrors.Wrapf(errNoSkill, "%s", dir)
	}
	return skills, nil
}

// collectDocs は dir の下の Markdown を、root からの相対パスで集めます。
//
// 相対で返すのは、違反の報告が読む人の作業ディレクトリに依らないためです。
func collectDocs(root, dir string) ([]string, error) {
	var docs []string
	err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, skillDoc) {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		docs = append(docs, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return nil, xerrors.Wrapf(err, "%s の走査", dir)
	}
	sort.Strings(docs)
	return docs, nil
}

// rootEntries は、パス参照の先頭セグメントとして認める名前を集めます。
//
// tmp/ を外すのは、gitignore された作業場所であり、在ることを前提にできないためです。
func rootEntries(root string) (map[string]bool, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, xerrors.Wrapf(err, readFailure, root)
	}
	roots := map[string]bool{}
	for _, e := range entries {
		if e.Name() != scratchDir && e.Name() != ".git" {
			roots[e.Name()] = true
		}
	}
	return roots, nil
}

// asRepoPath は、span がこのリポジトリのパスとして検査できる形かを判定します。
//
// 門を厳しくしているのは、**パスに見える文字列の大半がパスではない**からです。コマンド行、
// URL、Go の import path、`pkg.Symbol` の組 —— これらを対象に含めると、正しい記述が落ちます。
func asRepoPath(span string, roots map[string]bool, fromDir, root string) (string, bool) {
	text := strings.TrimPrefix(strings.TrimSpace(span), "./")
	if !strings.Contains(text, "/") {
		return "", false
	}
	if notAPath.MatchString(text) || elision.MatchString(text) {
		return "", false
	}
	isDir := strings.HasSuffix(text, "/")
	text = strings.TrimSuffix(text, "/")
	if text == "" {
		return "", false
	}
	// **`..` はここで弾かない。** 列挙の展開は後段で起きるため、`{a,..}` のように括弧の中へ
	// 隠されたものは、この時点では生のセグメント `{a,..}` にしか見えない。外へ出るかどうかは、
	// 展開し終えた候補に対して resolves が判定する。

	head, _, _ := strings.Cut(text, "/")
	if !roots[head] && !existsIn(filepath.Join(root, fromDir), head) {
		return "", false
	}
	// 拡張子を持たないファイル参照は、Go の import path や package path と区別できない。
	if !isDir && !strings.Contains(filepath.Base(text), ".") {
		return "", false
	}
	// `scripts/lib/xerrors.Wrap` —— 前半が実在するパスなら、これはシンボルの名指しである。
	if m := packageSymbol.FindStringSubmatch(text); m != nil && pathExists(root, fromDir, m[1]) {
		return "", false
	}
	return text, true
}

func existsIn(dir, name string) bool {
	_, err := os.Stat(filepath.Join(dir, name))
	return err == nil
}

// pathExists は、候補がリポジトリのルートからでも、参照元の隣からでも解決するかを返します。
//
// `{a,b}` は列挙であり、**すべてが実在して初めて記述が正しい**。片方しか無い状態を通すと、
// 「3つを走査する」と書かれた手順が2つしか走査しない状態で緑になります。
func pathExists(root, fromDir, candidate string) bool {
	candidates, ok := expandBraces(candidate)
	if !ok {
		return false
	}
	for _, c := range candidates {
		if !resolves(root, fromDir, c) {
			return false
		}
	}
	return true
}

// maxBraceCandidates は `{a,b}` の展開を打ち切る上限です。
//
// 展開数は群の数に対して指数で増えます（`{a,b,c,d,e,f}` を9つ並べた117文字で1千万件）。
// 文書へ1行足すだけでゲートを潰せてしまうので、上限を超えたものは**検査できないもの**として
// 違反にします。黙って諦めると、そこだけ検査が消える。
const maxBraceCandidates = 64

// maxBraceGroups は、1つの候補が持てる `{` の総数の上限です。
//
// 候補数の上限だけでは足りません —— `{{{…a…}}}` は候補を1件しか生まないので上限に触れない
// 一方、1組剥がすたびに文字列全体を組み直すため、`{` の数に対して**二乗**の時間と記憶域を
// 使います。組み直しの費用は入れ子か並列かを区別しないので、数えるのは深さではなく総数です。
const maxBraceGroups = 32

// expandBraces は `{a,b}` の列挙を、それぞれの候補へ展開します。入れ子も展開します。
// 展開数が上限を超えた場合は false を返します。
func expandBraces(text string) ([]string, bool) {
	if strings.Count(text, "{") > maxBraceGroups {
		return nil, false
	}
	begin := strings.IndexByte(text, '{')
	if begin < 0 {
		return []string{text}, true
	}
	end := matchingBrace(text, begin)
	if end < 0 {
		return []string{text}, true
	}

	var out []string
	for _, alt := range splitAlternatives(text[begin+1 : end]) {
		if alt == "" {
			continue // 空の選択肢は候補を1つも増やさない
		}
		expanded, ok := expandBraces(text[:begin] + alt + text[end+1:])
		if !ok {
			return nil, false
		}
		out = append(out, expanded...)
		if len(out) > maxBraceCandidates {
			return nil, false
		}
	}
	return out, true
}

// splitAlternatives は列挙の中身を、**最も外側の**カンマで分けます。
//
// 素朴に分けると入れ子の中のカンマでも割れます —— `b,{c,d}` が `b` / `{c` / `d}` の3つになり、
// 括弧の片割れを抱えた候補が生まれます。
func splitAlternatives(inner string) []string {
	var out []string
	depth, start := 0, 0
	for i := 0; i < len(inner); i++ {
		switch inner[i] {
		case '{':
			depth++
		case '}':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, inner[start:i])
				start = i + 1
			}
		}
	}
	return append(out, inner[start:])
}

// matchingBrace は begin の `{` に対応する `}` の位置を返します。無ければ -1 を返します。
//
// 最初の `}` を採ると入れ子で壊れます —— `{a,{b,c}}` の外側が内側の閉じ括弧で切れ、
// `a}` のような候補が混ざり、実在する参照が「存在しない」と報告されます。
func matchingBrace(text string, begin int) int {
	depth := 0
	for i := begin; i < len(text); i++ {
		switch text[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// resolves は、候補1つが実在するかを返します。
//
// glob とプレースホルダを含むものは、実体ではなく形を指しています。展開して総当たりする代わりに、
// **ワイルドカードより前の実在するディレクトリ**を見ます。形が指す先がまだ無いことは許されるが、
// 形が置かれる場所が無いことは誤りである、という線引きです。
func resolves(root, fromDir, candidate string) bool {
	if wildcard.MatchString(candidate) {
		parent := literalParent(candidate)
		if parent == "" {
			return true // 先頭セグメントからワイルドカードなら、確かめられる部分が無い
		}
		candidate = parent
	}
	_, ok := locate(root, fromDir, candidate)
	return ok
}

// locate は、候補1つをリポジトリのルートから、次に参照元の隣から解決し、実在する方のパスを返します。
func locate(root, fromDir, candidate string) (string, bool) {
	for _, base := range []string{root, filepath.Join(root, fromDir)} {
		target := filepath.Join(base, filepath.FromSlash(candidate))
		// **リポジトリの外は見ない。** ここが最後の関門である —— `..` は列挙の中へ隠せるので、
		// 文字列を見て弾く門はすり抜けられる。Stat する直前に、解決した先が root の下へ
		// 収まっていることを確かめる。存在の有無だけでも、文書へ1行足せば外を覗けてしまう。
		if escapes(root, target) {
			continue
		}
		if _, err := os.Stat(target); err != nil {
			continue
		}
		// **字面が内側でも、実体は外側であり得る。** os.Stat は symlink を辿るのに対し
		// escapes は文字列しか見ないので、リポジトリの中から外を指す symlink は2つの間を
		// すり抜ける。辿った先に対してもう一度確かめる。
		if escapesReal(root, target) {
			continue
		}
		return target, true
	}
	return "", false
}

func escapes(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return true
	}
	return rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// escapesReal は、symlink を辿った実体が root の外にあるかを返します。
//
// root 自身も symlink の下に在り得る（macOS の `/var` は `/private/var` を指す）ので、
// 両側を同じ規則で解決してから比べます。解決できないものは外として扱います —— 判定が
// できないときに通す門は、門を置かないことと変わりません。
func escapesReal(root, target string) bool {
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return true
	}
	realTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		return true
	}
	return escapes(realRoot, realTarget)
}

// literalParent は、最初にワイルドカードを含むセグメントより前の部分を返します。
func literalParent(candidate string) string {
	segments := strings.Split(candidate, "/")
	for i, s := range segments {
		if wildcard.MatchString(s) {
			return strings.Join(segments[:i], "/")
		}
	}
	return candidate
}
