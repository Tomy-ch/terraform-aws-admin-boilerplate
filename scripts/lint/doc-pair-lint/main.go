// doc-pair-lint は、Markdown の文書が英語の正本 X.md と日本語の訳 X.ja.md の対として揃っていることを検査します。
//
//	doc-pair-lint [-root <リポジトリ直下>]
//
// 文書は git が追跡する *.md のうち *.ja.md でないもの、訳は追跡された *.ja.md である。免除と未訳の猶予は
// 宣言（.agents/doc-pair/doc-pair.toml。書式は decl.go）が持つ。免除でも猶予でもない文書は訳を持ち、訳は正本を
// 持つ。対は、訳の頭の注記と front matter の無さ、見出しの階層の並び、コードフェンス、リンクの指し先の並びと
// ほかのファイルを指すリンクのアンカー、印の HTML コメントと生成区間の中身が一致することを照らす。すべての文書と訳の、
// リポジトリの中を指すリンクのパスとアンカーが解決することも照らす（links.go）。宣言・文書を読めない・文書が0件・
// リポジトリの中を指すリンクが0件・宣言の表の見出しの数と読んだ表の数の食い違い（ADR-0702 決定15）は終了コード 2、
// 対と宣言とリンクの問題は 1。
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"scripts/lib/checksdecl"
	"scripts/lib/gitenv"
	"scripts/lib/xerrors"
)

const (
	// declFile は宣言の、リポジトリ直下からの位置。
	declFile = ".agents/doc-pair/doc-pair.toml"
	jaSuffix = ".ja.md"
	mdSuffix = ".md"
	// pathErrFormat は、読めないファイルのパスと理由を errRead に添える書式。
	pathErrFormat = "%s: %v"
)

var (
	errUsage     = xerrors.New("使い方: doc-pair-lint [-root <リポジトリ直下>]")
	errNoDocs    = xerrors.New("git の追跡する Markdown の文書が0件です")
	errNoLinks   = xerrors.New("パスを持つリポジトリの中へのリンクが0件です（リンクの抽出が何も拾っていません）")
	errLinkCount = xerrors.New("リンクの抽出の件数が、素朴な数えと食い違います（ADR-0702 決定15）")
	errRead      = xerrors.New("読めないファイルがあります")
	errFindings  = xerrors.New("文書の対か宣言に問題があります")
)

// lister は、root の下で git が追跡するファイルを、root からの相対パスで返します。
type lister func(root string) ([]string, error)

// parser は、宣言の中身を読みます。件数の食い違いの番兵（countTables）を試すために差し替える。
type parser func(content []byte) (decl, error)

func main() {
	log.SetFlags(0)
	err := run(os.Args[1:], os.Stdout, gitLsFiles, parseDecl, time.Now)
	if err != nil {
		log.Printf("❌ doc-pair-lint: %v", err)
	}
	os.Exit(exitCode(err))
}

func exitCode(err error) int {
	switch {
	case err == nil:
		return 0
	case xerrors.Is(err, errFindings):
		return 1
	default:
		return 2
	}
}

func run(args []string, out io.Writer, ls lister, parse parser, now func() time.Time) error {
	fset := flag.NewFlagSet("doc-pair-lint", flag.ContinueOnError)
	fset.SetOutput(io.Discard)
	root := fset.String("root", ".", "リポジトリ直下")
	if err := fset.Parse(args); err != nil || fset.NArg() > 0 {
		return errUsage
	}

	content, err := readRegular(*root, declFile)
	if err != nil {
		return err
	}
	d, err := parse(content)
	if err != nil {
		return err
	}
	if err := countTables(string(content), d); err != nil {
		return err
	}

	tracked, err := ls(*root)
	if err != nil {
		return err
	}
	docs, trans := split(tracked)
	if len(docs) == 0 {
		return errNoDocs
	}
	// 追跡されているのに作業ツリーで読めない文書は、猶予や免除に当たっても何も見なかったことになる。対を作れない文書も含めて、
	// 先に通常のファイルとして在ることを確かめる。
	for _, f := range slices.Concat(docs, trans) {
		if err := statRegular(*root, f); err != nil {
			return err
		}
	}

	r := plan(d, docs, trans, now())
	for _, p := range r.pairs {
		fs, err := checkPair(*root, p)
		if err != nil {
			return err
		}
		r.findings = append(r.findings, fs...)
	}
	lr, err := checkLinks(*root, slices.Concat(docs, trans), tracked)
	if err != nil {
		return err
	}
	r.findings = append(r.findings, lr.findings...)
	// 抽出が信じられないとき（件数の食い違い・0件）は終了コード 2 にし、それまでに見つけた問題も一緒に出す。
	if len(lr.miscounts) > 0 {
		return xerrors.Wrapf(errLinkCount, "%s%s", strings.Join(lr.miscounts, "\n  "), withFindings(r.findings))
	}
	if lr.pathLinks == 0 {
		return xerrors.Wrapf(errNoLinks, "照らしたリンク %d 本%s", lr.internal, withFindings(r.findings))
	}
	if len(r.findings) > 0 {
		return xerrors.Wrapf(errFindings, "%d 件\n  %s", len(r.findings), strings.Join(r.findings, "\n  "))
	}
	fmt.Fprintf(out, "✅ doc-pair-lint: 文書 %d 件のうち、対 %d 組を照らし、免除 %d 件・未訳の猶予 %d 件に問題はありません。リポジトリの中を指すリンク %d 本が解決します\n",
		len(docs), len(r.pairs), r.exempt, r.pending, lr.internal)

	return nil
}

// withFindings は、問題の一覧を、エラーの文に添える形で返します。無ければ空。
func withFindings(findings []string) string {
	if len(findings) == 0 {
		return ""
	}

	return fmt.Sprintf("\nほかに見つけた問題 %d 件:\n  %s", len(findings), strings.Join(findings, "\n  "))
}

// split は、追跡されたファイルから文書（*.md のうち *.ja.md でないもの）と訳（*.ja.md）を、それぞれ並べて返します。
func split(tracked []string) (docs, trans []string) {
	for _, f := range tracked {
		switch {
		case strings.HasSuffix(f, jaSuffix):
			trans = append(trans, f)
		case strings.HasSuffix(f, mdSuffix):
			docs = append(docs, f)
		}
	}
	slices.Sort(docs)
	slices.Sort(trans)

	return docs, trans
}

// pair は、照らす正本と訳の対です。
type pair struct {
	doc, ja string
}

// result は、宣言と追跡されたファイルを突き合わせた結果です。
type result struct {
	pairs    []pair
	findings []string
	exempt   int
	pending  int
}

// jaOf は、文書 doc の訳のパスを返します。
func jaOf(doc string) string {
	return strings.TrimSuffix(doc, mdSuffix) + jaSuffix
}

// hits は、宣言の path ごとに当たった文書の数です。exempt[i] は i 番目の免除、pending[i][j] は i 番目の猶予の j 番目の
// path。
type hits struct {
	exempt  []int
	pending [][]int
}

// plan は、宣言の検査（checkDecl）と、文書ごとの免除・猶予・訳の有無の判定をして、照らす対と問題を返します。
// 文書に当たる免除は猶予より先に効く。猶予の path は、訳の無い免除でない文書に1件も当たらなければ古い。
func plan(d decl, docs, trans []string, now time.Time) result {
	r := result{findings: checkDecl(d, now)}
	transSet := make(map[string]bool, len(trans))
	for _, f := range trans {
		transSet[f] = true
	}

	h := hits{exempt: make([]int, len(d.exempt)), pending: make([][]int, len(d.pending))}
	for i, p := range d.pending {
		h.pending[i] = make([]int, len(p.paths))
	}
	for _, f := range docs {
		r.classify(d, f, transSet[jaOf(f)], h)
	}
	r.findings = append(r.findings, orphanTranslations(docs, trans)...)
	r.findings = append(r.findings, staleDecls(d, docs, h)...)

	return r
}

// classify は、文書 f（hasJa はその訳が追跡されていること）を、免除・照らす対・未訳の猶予のどれかとして r へ数え、
// どれにも当たらなければ訳の欠けを問題に加えます。当たった宣言の path を h に数える。
func (r *result) classify(d decl, f string, hasJa bool, h hits) {
	if i := matchExempt(d, f); i >= 0 {
		h.exempt[i]++
		r.exempt++
		if hasJa {
			r.findings = append(r.findings, fmt.Sprintf("%s: 免除（%s %d 行目）の文書が訳 %s を持ちます", f, declFile, d.exempt[i].line, jaOf(f)))
		}

		return
	}
	if hasJa {
		r.pairs = append(r.pairs, pair{doc: f, ja: jaOf(f)})

		return
	}
	if h.matchPending(d, f) {
		r.pending++

		return
	}
	r.findings = append(r.findings, fmt.Sprintf("%s: 訳 %s がありません（免除にも未訳の猶予にも当たりません）", f, jaOf(f)))
}

// matchPending は、文書 f に当たる猶予の path（glob の形でないものを除く）をすべて h に数え、1つでも当たったかを返します。
func (h hits) matchPending(d decl, f string) bool {
	hit := false
	for i, p := range d.pending {
		for j, g := range p.paths {
			if checksdecl.ValidateGlob(g) == nil && checksdecl.MatchGlob(g, f) {
				h.pending[i][j]++
				hit = true
			}
		}
	}

	return hit
}

// orphanTranslations は、訳 trans のうち、正本が文書 docs に無いものの問題を返します。
func orphanTranslations(docs, trans []string) []string {
	docSet := make(map[string]bool, len(docs))
	for _, f := range docs {
		docSet[f] = true
	}
	var out []string
	for _, t := range trans {
		if doc := strings.TrimSuffix(t, jaSuffix) + mdSuffix; !docSet[doc] {
			out = append(out, fmt.Sprintf("%s: 正本 %s がありません", t, doc))
		}
	}

	return out
}

// staleDecls は、どの文書にも当たらない免除と、訳の無い免除でない文書に当たらない（h に数が無い）猶予の path の問題を
// 返します。glob の形でない path は checkDecl が挙げるので、ここでは挙げない。
func staleDecls(d decl, docs []string, h hits) []string {
	var out []string
	for i, e := range d.exempt {
		if checksdecl.ValidateGlob(e.path) == nil && h.exempt[i] == 0 &&
			!slices.ContainsFunc(docs, func(f string) bool { return checksdecl.MatchGlob(e.path, f) }) {
			out = append(out, fmt.Sprintf("%s %d 行目: 免除 %q はどの文書にも当たりません", declFile, e.line, e.path))
		}
	}
	for i, p := range d.pending {
		for j, g := range p.paths {
			if checksdecl.ValidateGlob(g) == nil && h.pending[i][j] == 0 {
				out = append(out, fmt.Sprintf("%s %d 行目: 未訳の猶予 %q は、訳の無い（免除でない）文書に当たりません", declFile, p.line, g))
			}
		}
	}

	return out
}

// matchExempt は、文書 f に当たる最初の免除の位置を返します。当たらなければ -1。
func matchExempt(d decl, f string) int {
	for i, e := range d.exempt {
		if checksdecl.ValidateGlob(e.path) == nil && checksdecl.MatchGlob(e.path, f) {
			return i
		}
	}

	return -1
}

// readRegular は、root からの相対パス rel を、root の外へ出ずに、末尾が symlink でない通常のファイルとして読みます。
func readRegular(root, rel string) ([]byte, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, xerrors.Wrapf(errRead, pathErrFormat, rel, err)
	}
	defer func() { _ = r.Close() }()
	name := filepath.FromSlash(rel)
	info, err := r.Lstat(name)
	if err != nil {
		return nil, xerrors.Wrapf(errRead, pathErrFormat, rel, err)
	}
	if !info.Mode().IsRegular() {
		return nil, xerrors.Wrapf(errRead, "%s: 通常のファイルではありません", rel)
	}
	b, err := r.ReadFile(name)
	if err != nil {
		return nil, xerrors.Wrapf(errRead, pathErrFormat, rel, err)
	}

	return b, nil
}

// statRegular は、root からの相対パス rel が、root の外へ出ずに、末尾が symlink でない通常のファイルとして在ることを確かめます。
func statRegular(root, rel string) error {
	r, err := os.OpenRoot(root)
	if err != nil {
		return xerrors.Wrapf(errRead, pathErrFormat, rel, err)
	}
	defer func() { _ = r.Close() }()
	info, err := r.Lstat(filepath.FromSlash(rel))
	if err != nil {
		return xerrors.Wrapf(errRead, pathErrFormat, rel, err)
	}
	if !info.Mode().IsRegular() {
		return xerrors.Wrapf(errRead, "%s: 通常のファイルではありません", rel)
	}

	return nil
}

// gitLsFiles は、root の下で git が追跡するファイルを返します。hook が渡す GIT_DIR・GIT_INDEX_FILE を外した env で
// 起動する。
func gitLsFiles(root string) ([]string, error) {
	env, err := gitenv.Env(os.Environ())
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(context.Background(), "git", "-c", "core.hooksPath=/dev/null", "-c", "core.quotepath=false", "ls-files", "-z")
	cmd.Dir = root
	cmd.Env = env
	out, err := cmd.Output()
	if err != nil {
		return nil, xerrors.Wrapf(err, "git ls-files")
	}
	var files []string
	for _, f := range strings.Split(string(out), "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}

	return files, nil
}
