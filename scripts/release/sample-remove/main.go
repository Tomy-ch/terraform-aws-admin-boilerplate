// Package main は、boilerplate のサンプルと費用の掛かる道具を、区分ごとに派生リポジトリから取り除くツール。
//
//	check            印の形と manifest と、取り除いた後の木の検査の paths と取り除きの範囲の宣言と、取り除いたものの名前が残らないことを確かめる（書き換えなし・CI 用）
//	apply [--class=sample|licensed] [--only=a,b] [--dry-run]
//	                 選んだ区分の印の区間を取り除き、manifest のパスを消し、使われなくなった pin を外す
//	paths-apply      取り除いた後の木で線の検証の検査を走らせる検査の paths と取り除きの範囲の宣言を、manifest と印から導いて書く
//
// 取り除くものは区分に分かれる。サンプルは派生リポジトリが自分の構成に差し替えるもの、licensed は private の
// リポジトリで費用が掛かる道具で、派生リポジトリは区分ごとに取り除くかを決める。ファイルごと消すものは manifest が、
// ファイルの一部だけを消すものは印が持つ。印の名前空間は、サンプルが `sample:`、licensed が domain の名前、取り除く
// 道具そのものが `remover:` である。印の形は lib/markers が持つ。
//
// apply は書く前にすべてを決める。印の解釈に失敗したら、作業ツリーへ何も書かない。
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"scripts/lib/atomicwrite"
	"scripts/lib/checksdecl"
	"scripts/lib/markers"
	"scripts/lib/releasecheckdecl"
	"scripts/lib/removaltouch"
	"scripts/lib/removedtree"
	"scripts/lib/xerrors"
)

const (
	// pinFile は、GitHub Actions の pin の SSOT。
	pinFile    = ".github/actions-pin.toml"
	gitTimeout = 60 * time.Second
)

// domain は、まとめて取り除く単位。
type domain struct {
	name string
	// class は区分（classSample・classLicensed・classRemover）。書かなければサンプル。
	class string
	// paths は、ファイルまたはディレクトリごと消すもの。リポジトリのルートからの相対パス。
	paths []string
	// actions は、この domain が持ち込んだ pin の action の名前。消したあとどこからも参照されなければ、
	// その action の pin をすべて外す。
	actions []string
	// checks は、この domain が gate の検査の宣言（checks.json）へ持ち込んだ検査の名前。usecase ごとの必須の検査の
	// 宣言（release-checks.json）に在れば、そこからも外す。
	checks []string
	// jsonKeys は、この domain が JSON の宣言へ持ち込んだ object のキー。取り除くと、そのキーの項を外す。
	jsonKeys []jsonKey
	// leftovers は、取り除いた後の木で、取り除いたものの名前が残ってよいファイルと、その理由。
	leftovers []leftover
}

// pathOfDomain は、パスか action と、それを持つ domain の名前を並べる書式です。
const pathOfDomain = "%s（%s）"

// translationSuffix は、正本の隣に置く日本語の訳の接尾辞です（ADR-0701 決定7）。
const translationSuffix = ".ja.md"

// makefilesReadme は、make の入口の表の生成物のパス。
const makefilesReadme = ".makefiles/README.md"

// makefilesReadmeLeftover は、make の入口の表の生成物を許す理由。印を持てず、取り除く道具が残る木では、その入口の行が
// licensed の domain の名前を持つ。
const makefilesReadmeLeftover = "make の入口の表の生成物で、取り除いた後に makefiles-readme が残った宣言から作り直す"

// manifest の classRemover の domain は、このツール自身を消す。
var manifest = []domain{
	{
		name:    "sonarcloud",
		class:   classLicensed,
		paths:   []string{".github/workflows/sonarcloud.yaml", ".github/workflows/sonarcloud-branch.yaml", "sonar-project.properties", "scripts/repo/sonar-findings", ".makefiles/github/sonarcloud.mk", "scripts/workflow/check-paths-lint/sonarcloud.go", "scripts/workflow/check-paths-lint/sonarcloud_test.go"},
		actions: []string{"SonarSource/sonarqube-scan-action"},
		checks:  []string{"sonarcloud"},
		leftovers: []leftover{
			{makefilesReadme, makefilesReadmeLeftover},
			{"scripts/workflow/release-checks-lint/main_test.go", "検査の名前の例として使う合成の宣言の文字列で、実在の検査や設定を名指さない"},
			{".trufflehog-exclude-paths-history.txt", "全履歴の走査の抑止の理由で、trufflehog の検出器の名前と、履歴の commit に残る文字列を名指す"},
		},
	},
	{
		// GitHub Code Security が要るもの。private では CodeQL・SARIF の送信・Dependency Review が使えない。
		name:    "github-code-security",
		class:   classLicensed,
		paths:   []string{".github/workflows/codeql.yaml", ".github/codeql", ".github/workflows/dependency-review.yaml"},
		actions: []string{"github/codeql-action", "actions/dependency-review-action"},
		checks:  []string{"dependency-review"},
		leftovers: []leftover{
			{makefilesReadme, makefilesReadmeLeftover},
			{".github/release/**", "過去のリリースノートで、派生リポジトリでは repo-setup の prune-release-notes が v0.0.0.md のほかを消す"},
			{".codex/skills/dep-vuln-upgrade/SKILL.md", "保護されたエージェントの設定の description で、印を置けない（YAML の折り返しの値の中）"},
		},
	},
	{
		// このリポジトリの開発に使う組織の、security のアカウントの Security Hub CSPM の標準の購読
		// （security-tooling/ADR-0404 の「このリポジトリの運用（公式推奨からの逸脱）」）。
		name: "securityhub-standards",
		paths: []string{
			"usecases/security-tooling/securityhub-standards.tf",
			"usecases/security-tooling/internal/securityhub-standards",
			"usecases/security-tooling/tests/securityhub_standards.tftest.hcl",
		},
		jsonKeys: []jsonKey{
			{file: "conftest/hcl/infra_code/decl.json", object: []string{"infra_code_decl", "types"}, key: "resource.aws_securityhub_standards_subscription"},
			{file: "conftest/hcl/layer/decl.json", object: []string{"layer_decl", "not_attachments"}, key: "aws_securityhub_standards_subscription"},
		},
	},
	{
		name:  "sample-remove",
		class: classRemover,
		paths: []string{
			"scripts/release/sample-remove",
			"scripts/lib/markers",
			".github/workflows/sample-remove-check.yaml",
			".github/workflows/sample-remove-tree.yaml",
			".github/workflows/removed-tree-verify.yaml",
			".github/actions/apply-sample-removal",
			"scripts/lib/removedtree",
			"scripts/lib/removaltouch",
			"scripts/release/ci-gate/removal.go",
			"scripts/release/ci-gate/removal_test.go",
			".github/workflows/sample-remove-scan.yaml",
			".github/settings/removal-scope.json",
			"scripts/workflow/required-check-lint/removed.go",
			"scripts/workflow/required-check-lint/removed_test.go",
			".makefiles/github/operation/sample-remove.mk",
		},
		checks: []string{"sample-remove-check", "sample-remove-scan", "sample-remove-tree", "removed-tree-verify"},
		leftovers: []leftover{
			{makefilesReadme, makefilesReadmeLeftover},
		},
	},
}

var (
	errUsage   = xerrors.New("❌ usage: sample-remove <check|paths-apply|apply [--class=sample|licensed] [--only=a,b] [--dry-run]>")
	errNoFiles = xerrors.New("❌ git ls-files が1件も返しませんでした")
	// errNoTargets は、印が1つも無いことを表す。manifest のパスだけでは、印の解釈が壊れて何も拾わなく
	// なった状態と区別できない。
	errNoTargets       = xerrors.New("❌ 取り除く区分の印が1つも見つかりません")
	errMissingPath     = xerrors.New("❌ manifest のパスがありません")
	errMissingPin      = xerrors.New("❌ manifest の action の pin が " + pinFile + " にありません")
	errVersionedAction = xerrors.New("❌ manifest の action に版を書いています（版は " + pinFile + " が持ちます）")
	errBadMarker       = xerrors.New("❌ 印を解釈できません")
	errMissingCheck    = xerrors.New("❌ manifest の検査が " + checksdecl.File + " にありません")
	errRead            = xerrors.New("❌ ファイルを読めません")
	// errStillListed は、書き直した宣言に外したはずの検査が残ること。読み手はキーを大文字小文字を問わず欄へ当てるが、
	// 書き直しは字面で欄を選ぶので、字面の違うキーの欄は書き直されない。
	errStillListed = xerrors.New("❌ 外したはずの検査が宣言に残っています")
)

// plan は、apply が書き換えるものを書く前にすべて決めたもの。
type plan struct {
	// writes は、パス→新しい内容。
	writes        map[string]string
	deletes       []string
	markerCount   int
	markedFiles   []string
	droppedPins   []string
	droppedChecks []string
	// droppedReleaseChecks は、usecase ごとの必須の検査の宣言から外した検査の名前。
	droppedReleaseChecks []string
	droppedJSONKeys      []string
}

func main() {
	log.SetFlags(0)
	root, err := os.Getwd()
	if err != nil {
		log.Fatalf("❌ 作業ディレクトリを取得できません: %v", err)
	}
	if err := run(os.Args[1:], root, manifest, gitLsFiles, os.Stdout); err != nil {
		log.Fatalf("%v", err)
	}
}

func gitLsFiles(root string) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "ls-files", "-z")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return nil, xerrors.Wrap(err, "git ls-files")
	}
	var files []string
	for _, f := range bytes.Split(out, []byte{0}) {
		if len(f) == 0 {
			continue
		}
		// 取り除いた直後（index へ足す前）の木では、消したファイルも index に残る。
		if _, err := os.Lstat(filepath.Join(root, string(f))); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		files = append(files, string(f))
	}
	return files, nil
}

func run(args []string, root string, ds []domain, list func(string) ([]string, error), w io.Writer) error {
	if len(args) == 0 {
		return errUsage
	}
	switch {
	case args[0] == "check" && len(args) == 1:
		return runCheck(root, ds, list, w)
	case args[0] == "paths-apply" && len(args) == 1:
		rest, err := remaining(root, ds, list)
		if err != nil {
			return err
		}
		p, err := build(root, rest, list)
		if err != nil {
			return err
		}
		// 範囲の宣言を導けないなら、検査の宣言も書かない。
		scope, err := deriveScope(root, rest, p)
		if err != nil {
			return err
		}
		if err := writeDerivedPaths(root, p); err != nil {
			return err
		}
		if err := writeScope(root, scope); err != nil {
			return err
		}
		fmt.Fprintf(w, "✅ sample-remove paths-apply: %s の %s の paths と、%s を書きました\n", checksdecl.File, removedtree.Check, removaltouch.File)
		return nil
	case args[0] == "apply":
		a, err := parseApplyArgs(args[1:], ds)
		if err != nil {
			return err
		}
		rest, err := remaining(root, ds, list)
		if err != nil {
			return err
		}
		sel := selection(rest, a)
		if len(sel) == 0 {
			fmt.Fprintln(w, "取り除くものはありません（選んだ区分は取り除き済みです）")
			return nil
		}
		p, err := buildKeeping(root, sel, list, removerPaths(rest, sel), nsWithout(namespaces(rest), namespaces(sel)))
		if err != nil {
			return err
		}
		reportSelection(w, sel)
		report(w, p)
		if a.dryRun {
			fmt.Fprintln(w, "（--dry-run のため何も書き換えていません）")
			return nil
		}
		return apply(root, p)
	default:
		return errUsage
	}
}

// remaining は、追跡されているファイルを一覧し、まだ取り除かれていない domain を返します。
func remaining(root string, ds []domain, list func(string) ([]string, error)) ([]domain, error) {
	files, err := list(root)
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, errNoFiles
	}
	return present(root, ds, files)
}

// runCheck は、残っている domain をすべて取り除く木で印・manifest・取り除いた後の木の検査の paths・取り除きの範囲の宣言を
// 確かめ、[scenarios] の取り除き方ごとに名前の残りを照らします。何も書き換えない。
func runCheck(root string, ds []domain, list func(string) ([]string, error), w io.Writer) error {
	rest, err := remaining(root, ds, list)
	if err != nil {
		return err
	}
	p, err := build(root, rest, list)
	if err != nil {
		return err
	}
	if err := checkTree(root); err != nil {
		return err
	}
	files, err := list(root)
	if err != nil {
		return err
	}
	for _, sc := range scenarios(rest) {
		sp := p
		if len(sc.removed) != len(rest) {
			others := nsWithout(namespaces(rest), namespaces(sc.removed))
			if sp, err = buildKeeping(root, sc.removed, list, nil, others); err != nil {
				return xerrors.Wrapf(err, "%s を取り除く木", sc.label)
			}
		}
		if err := checkLeftovers(root, sc.terms, files, sp); err != nil {
			return xerrors.Wrapf(err, "%s を取り除く木", sc.label)
		}
	}
	if err := checkDerivedPaths(root, p); err != nil {
		return err
	}
	if err := checkScope(root, rest, p); err != nil {
		return err
	}
	fmt.Fprintf(w, "✅ sample-remove check: 印 %d 個（%d ファイル）、manifest のパス %d 件、pin の action %d 件を確認しました\n",
		p.markerCount, len(p.markedFiles), len(p.deletes), countActions(rest))
	return nil
}

// reportSelection は、取り除く domain と区分を書きます。
func reportSelection(w io.Writer, sel []domain) {
	names := make([]string, 0, len(sel))
	for _, d := range sel {
		names = append(names, d.name+"（"+d.classOf()+"）")
	}
	fmt.Fprintf(w, "取り除く domain: %s\n", strings.Join(names, "、"))
}

func countActions(ds []domain) int {
	n := 0
	for _, d := range ds {
		n += len(d.actions)
	}
	return n
}

// build は、manifest と追跡されているファイルから plan を作ります。何も書き換えません。
func build(root string, ds []domain, list func(string) ([]string, error)) (plan, error) {
	return buildKeeping(root, ds, list, nil, nil)
}

// removerPaths は、取り除く道具が残る（sel が取り除く道具の domain を含まない）とき、その消すパスを返します。
func removerPaths(rest, sel []domain) []string {
	if slices.ContainsFunc(sel, func(d domain) bool { return d.classOf() == classRemover }) {
		return nil
	}
	var out []string
	for _, d := range rest {
		if d.classOf() == classRemover {
			out = append(out, withTranslations(d.paths)...)
		}
	}
	return out
}

// withTranslations は、paths に、そのうちの文書 X.md の訳 X.ja.md（ADR-0701 決定7）を足して返します。消す文書の訳は
// 正本と一緒に消えるので、消すパスの中と同じく、印を解釈しない。
func withTranslations(paths []string) []string {
	out := slices.Clone(paths)
	for _, p := range paths {
		if base, ok := strings.CutSuffix(p, ".md"); ok && !strings.HasSuffix(p, translationSuffix) {
			out = append(out, base+translationSuffix)
		}
	}
	return out
}

// buildKeeping は、build と同じだが、keep の下（残る取り除く道具のパス）の印を解釈しない。道具のテストは、解釈できない印を
// 例として持つ。書き換えたファイルは、残る名前空間 others の印もまだ解釈できることを確かめる —— 名前空間をまたいで交差する
// 区間（sample:begin、sonarcloud:begin、sample:end、sonarcloud:end）は、片方を取り除くと他方の印を壊す。
func buildKeeping(root string, ds []domain, list func(string) ([]string, error), keep, others []string) (plan, error) {
	deletes, err := deletePaths(root, ds)
	if err != nil {
		return plan{}, err
	}
	p := plan{writes: map[string]string{}, deletes: deletes}
	files, err := list(root)
	if err != nil {
		return plan{}, err
	}
	if len(files) == 0 {
		return plan{}, errNoFiles
	}
	nss := namespaces(ds)
	for _, f := range files {
		if under(f, p.deletes) || under(f, keep) {
			continue
		}
		content, n, err := stripFile(root, f, nss, others)
		if err != nil {
			return plan{}, err
		}
		if n == 0 {
			continue
		}
		p.writes[f] = content
		p.markerCount += n
		p.markedFiles = append(p.markedFiles, f)
	}
	if p.markerCount == 0 {
		return plan{}, errNoTargets
	}
	if err := dropDerived(root, ds, files, &p); err != nil {
		return plan{}, err
	}
	return p, nil
}

// deletePaths は、ds の消すパスと、そのうちの文書の root の下に在る訳を、manifest の順に返します。消すパスが root の下に
// 無ければ errMissingPath。
func deletePaths(root string, ds []domain) ([]string, error) {
	var out []string
	for _, d := range ds {
		for _, path := range d.paths {
			// リンク先をたどらない。先の無いリンクも消すパスである（present と同じ）。
			if _, err := os.Lstat(filepath.Join(root, path)); err != nil {
				return nil, xerrors.Wrapf(errMissingPath, pathOfDomain, path, d.name)
			}
			out = append(out, path)
			// 消す文書の訳（ADR-0701 決定7）も消す。訳だけが残ると、正本の無い訳になる。
			if ja, ok := existingTranslation(root, path); ok {
				out = append(out, ja)
			}
		}
	}
	return out, nil
}

// existingTranslation は、path が文書 X.md（訳 X.ja.md でない）で、root の下にその訳 X.ja.md が在れば、訳のパスを返します。
func existingTranslation(root, path string) (string, bool) {
	base, ok := strings.CutSuffix(path, ".md")
	if !ok || strings.HasSuffix(path, translationSuffix) {
		return "", false
	}
	ja := base + translationSuffix
	if _, err := os.Stat(filepath.Join(root, ja)); err != nil {
		return "", false
	}
	return ja, true
}

// stripFile は、root の下のファイル f から nss の名前空間の印の区間を取り除いた内容と印の数を返します。印があれば、取り除いた
// 内容で、残る名前空間 others の印をまだ解釈できることを確かめる。解釈できない印は errBadMarker。
func stripFile(root, f string, nss, others []string) (string, int, error) {
	b, err := os.ReadFile(filepath.Clean(filepath.Join(root, f)))
	if err != nil {
		return "", 0, readErr(f, err)
	}
	content, n, err := stripAll(string(b), nss)
	if err != nil {
		return "", 0, xerrors.Join(errBadMarker, xerrors.Wrap(err, f))
	}
	if n == 0 {
		return content, 0, nil
	}
	for _, ns := range others {
		if _, err := markers.New(ns).Strip(content); err != nil {
			return "", 0, xerrors.Join(errBadMarker, xerrors.Wrapf(err, "%s（%s の印を取り除いた後の %s の印）", f, strings.Join(nss, "・"), ns))
		}
	}
	return content, n, nil
}

// dropDerived は、ds を取り除いた後に参照されない action の pin（prunePins）と、ds の manifest が名指す gate の検査・
// usecase ごとの必須の検査・JSON のキーを外す書き換えを、この順に p へ加えます。files は追跡されているファイル。
func dropDerived(root string, ds []domain, files []string, p *plan) error {
	if err := prunePins(root, ds, files, p); err != nil {
		return err
	}
	if err := dropChecks(root, ds, p); err != nil {
		return err
	}
	if err := dropReleaseChecks(root, ds, p); err != nil {
		return err
	}
	return dropJSONKeys(root, ds, p)
}

// stripAll は、content から nss の名前空間の印の区間を順に取り除き、取り除いた内容と印の数を返します。名前空間の
// 違う区間は入れ子にしてよく、外側を先に取り除いても内側を先に取り除いても同じ内容になる。
func stripAll(content string, nss []string) (string, int, error) {
	total := 0
	for _, ns := range nss {
		m := markers.New(ns)
		n, err := m.Count(content)
		if err != nil {
			return "", 0, err
		}
		if n == 0 {
			continue
		}
		if content, err = m.Strip(content); err != nil {
			return "", 0, err
		}
		total += n
	}
	return content, total, nil
}

// prunePins は、manifest の action のうち、取り除いたあとどの workflow / action からも参照されない
// ものの pin を lockfile からすべて外す書き換えを p へ加えます。
func prunePins(root string, ds []domain, files []string, p *plan) error {
	lockPath := filepath.Join(root, pinFile)
	b, err := os.ReadFile(filepath.Clean(lockPath))
	if err != nil {
		return readErr(pinFile, err)
	}
	lock := string(b)
	if s, ok := p.writes[pinFile]; ok {
		lock = s
	}
	lines := strings.Split(lock, "\n")
	for _, d := range ds {
		for _, action := range d.actions {
			if lines, err = pruneAction(root, d, action, files, lines, p); err != nil {
				return err
			}
		}
	}
	if len(p.droppedPins) > 0 {
		p.writes[pinFile] = strings.Join(lines, "\n")
	}
	return nil
}

// pruneAction は、domain d の action が、取り除いたあとどの workflow / action からも参照されなければ、lockfile の行 lines
// からその pin の行を外して返し、外した pin を p.droppedPins へ足します。参照されていれば lines をそのまま返す。
func pruneAction(root string, d domain, action string, files, lines []string, p *plan) ([]string, error) {
	if strings.Contains(action, "@") {
		return nil, xerrors.Wrapf(errVersionedAction, pathOfDomain, action, d.name)
	}
	prefix := `"` + action + `@`
	keys := pinKeys(lines, prefix)
	if len(keys) == 0 {
		return nil, xerrors.Wrapf(errMissingPin, pathOfDomain, action, d.name)
	}
	referenced, err := pinReferenced(root, action, files, p)
	if err != nil {
		return nil, err
	}
	if referenced {
		return lines, nil
	}
	p.droppedPins = append(p.droppedPins, keys...)
	return dropPrefixed(lines, prefix), nil
}

// pinKeys は、lockfile の行 lines のうち prefix で始まる行の、引用の中の鍵を返します。
func pinKeys(lines []string, prefix string) []string {
	var keys []string
	for _, line := range lines {
		if strings.HasPrefix(line, prefix) {
			key, _, _ := strings.Cut(strings.TrimPrefix(line, `"`), `"`)
			keys = append(keys, key)
		}
	}
	return keys
}

// dropPrefixed は、lines から prefix で始まる行を外した列を返します。lines の背後の配列を書き換える。
func dropPrefixed(lines []string, prefix string) []string {
	kept := lines[:0]
	for _, line := range lines {
		if !strings.HasPrefix(line, prefix) {
			kept = append(kept, line)
		}
	}
	return kept
}

// pinReferenced は、action を、取り除いたあとに残る workflow / action が `uses:` で参照しているかを
// 返します。
func pinReferenced(root, action string, files []string, p *plan) (bool, error) {
	uses := regexp.MustCompile(`uses:\s*["']?` + regexp.QuoteMeta(action) + `(/[^@\s]*)?@`)
	for _, f := range files {
		if !strings.HasPrefix(f, ".github/workflows/") && !strings.HasPrefix(f, ".github/actions/") {
			continue
		}
		if under(f, p.deletes) {
			continue
		}
		content, ok := p.writes[f]
		if !ok {
			b, err := os.ReadFile(filepath.Clean(filepath.Join(root, f)))
			if err != nil {
				return false, readErr(f, err)
			}
			content = string(b)
		}
		if uses.MatchString(content) {
			return true, nil
		}
	}
	return false, nil
}

// dropChecks は、manifest の検査を gate の検査の宣言から外す書き換えを p へ加えます。宣言は lib/checksdecl で
// 読み、外した後も同じ読み手で読め、線の検証が走らせる検査（TreeChecks）が残ることを確かめてから書く。宣言に
// 無い名前は、外したつもりで残る経路になるのでエラーにする。複数の domain が名指す検査は1度だけ外す。
func dropChecks(root string, ds []domain, p *plan) error {
	targets := checkTargets(ds)
	if len(targets) == 0 {
		return nil
	}
	b, err := os.ReadFile(filepath.Clean(filepath.Join(root, checksdecl.File)))
	if err != nil {
		return readErr(checksdecl.File, err)
	}
	decl, err := checksdecl.Parse(b)
	if err != nil {
		return xerrors.Join(errRead, xerrors.Wrap(err, checksdecl.File))
	}
	drop := map[string]bool{}
	for _, name := range targets {
		if !slices.Contains(decl.Names(), name) {
			return xerrors.Wrap(errMissingCheck, name)
		}
		drop[name] = true
	}
	kept := decl.Checks[:0:0]
	for _, c := range decl.Checks {
		if !drop[c.Name] {
			kept = append(kept, c)
		}
	}
	decl.Checks = kept
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(decl); err != nil {
		return readErr(checksdecl.File, err)
	}
	after, err := checksdecl.Parse(buf.Bytes())
	if err != nil {
		return xerrors.Join(errRead, xerrors.Wrapf(err, "%s を外した後", checksdecl.File))
	}
	if len(after.TreeChecks()) == 0 {
		return xerrors.Wrapf(checksdecl.ErrNoChecks, "❌ %s を外した後に scope が tree で required の検査がありません（線の検証が何も見ません）", checksdecl.File)
	}
	p.droppedChecks = append(p.droppedChecks, targets...)
	p.writes[checksdecl.File] = buf.String()
	return nil
}

// checkTargets は、manifest の検査の名前を、重ねずに manifest の順で返します。
func checkTargets(ds []domain) []string {
	var targets []string
	for _, d := range ds {
		for _, c := range d.checks {
			if !slices.Contains(targets, c) {
				targets = append(targets, c)
			}
		}
	}
	return targets
}

// dropReleaseChecks は、manifest の検査を usecase ごとの必須の検査の宣言（common_checks と other_checks）から外す
// 書き換えを p へ加えます。宣言は lib/releasecheckdecl で読み、外した後も同じ読み手で読めることを確かめてから
// 書く（common_checks が空になれば、その読み手が落とす）。release-checks-lint は、checks.json から消えた検査が
// ここに残ると落ちる。どちらの欄にも無い manifest の検査は、外す対象が無いだけなのでエラーにしない。
func dropReleaseChecks(root string, ds []domain, p *plan) error {
	targets := checkTargets(ds)
	if len(targets) == 0 {
		return nil
	}
	b, err := os.ReadFile(filepath.Clean(filepath.Join(root, releasecheckdecl.File)))
	if err != nil {
		return readErr(releasecheckdecl.File, err)
	}
	decl, err := releasecheckdecl.Parse(b)
	if err != nil {
		return xerrors.Join(errRead, xerrors.Wrap(err, releasecheckdecl.File))
	}
	var found []string
	for _, name := range targets {
		_, other := decl.OtherChecks[name]
		if slices.Contains(decl.CommonChecks, name) || other {
			found = append(found, name)
		}
	}
	if len(found) == 0 {
		return nil
	}
	out, err := rewriteReleaseChecks(b, found)
	if err != nil {
		return readErr(releasecheckdecl.File, err)
	}
	after, err := releasecheckdecl.Parse(out)
	if err != nil {
		return xerrors.Join(errRead, xerrors.Wrapf(err, "%s から外した後", releasecheckdecl.File))
	}
	for _, name := range found {
		if _, other := after.OtherChecks[name]; slices.Contains(after.CommonChecks, name) || other {
			return xerrors.Wrapf(errStillListed, "%s: %s", releasecheckdecl.File, name)
		}
	}
	p.droppedReleaseChecks = append(p.droppedReleaseChecks, found...)
	p.writes[releasecheckdecl.File] = string(out)
	return nil
}

// rewriteReleaseChecks は、宣言の common_checks と other_checks から drop の名前を外した写しを返します。触らない欄は
// 元の字面のまま残し、外した欄も元の並びで書く —— 構造体の map を通して書き直すと、キーが辞書順に並べ替わり、
// 取り除きに関わらない差分が下流の最初の commit に混ざる。
func rewriteReleaseChecks(raw []byte, drop []string) ([]byte, error) {
	top, err := topLevelFields(raw)
	if err != nil {
		return nil, err
	}
	lines := make([]string, 0, len(top))
	for _, f := range top {
		val := string(f.value)
		switch f.key {
		case "common_checks":
			val, err = dropFromArray(f.value, drop)
		case "other_checks":
			val, err = dropFromObject(f.value, drop)
		}
		if err != nil {
			return nil, xerrors.Wrap(err, f.key)
		}
		lines = append(lines, "  "+quote(f.key)+": "+val)
	}
	return []byte("{\n" + strings.Join(lines, ",\n") + "\n}\n"), nil
}

// rawField は、object の1つのキーと、その値の元の字面。
type rawField struct {
	key   string
	value json.RawMessage
}

// topLevelFields は、object の最上位のキーと値の元の字面を、書かれた順で返します。
func topLevelFields(raw []byte) ([]rawField, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, xerrors.New("object で始まりません")
	}
	var fields []rawField
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := t.(string)
		if !ok {
			return nil, xerrors.Newf("キーが文字列ではありません: %v", t)
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		fields = append(fields, rawField{key: key, value: v})
	}
	return fields, nil
}

// dropFromArray は、文字列の配列 v から drop の名前を外し、宣言の字下げ（要素は4つ）で書きます。
func dropFromArray(v json.RawMessage, drop []string) (string, error) {
	var names []string
	if err := json.Unmarshal(v, &names); err != nil {
		return "", err
	}
	kept := slices.DeleteFunc(slices.Clone(names), func(n string) bool { return slices.Contains(drop, n) })
	if len(kept) == len(names) {
		return string(v), nil
	}
	if len(kept) == 0 {
		return "[]", nil
	}
	lines := make([]string, len(kept))
	for i, n := range kept {
		lines[i] = "    " + quote(n)
	}
	return "[\n" + strings.Join(lines, ",\n") + "\n  ]", nil
}

// dropFromObject は、値が文字列の object v から drop の名前のキーを外し、元の並びと宣言の字下げで書きます。
func dropFromObject(v json.RawMessage, drop []string) (string, error) {
	dec := json.NewDecoder(bytes.NewReader(v))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return "", xerrors.New("object ではありません")
	}
	var lines []string
	removed := false
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return "", err
		}
		k, ok := t.(string)
		if !ok {
			return "", xerrors.Newf("キーが文字列ではありません: %v", t)
		}
		var val string
		if err := dec.Decode(&val); err != nil {
			return "", err
		}
		if slices.Contains(drop, k) {
			removed = true
			continue
		}
		lines = append(lines, "    "+quote(k)+": "+quote(val))
	}
	if !removed {
		return string(v), nil
	}
	if len(lines) == 0 {
		return "{}", nil
	}
	return "{\n" + strings.Join(lines, ",\n") + "\n  }", nil
}

// quote は、s を HTML の文字を逃がさずに JSON の文字列として書きます。
func quote(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s) // 文字列の encode は失敗しない
	return strings.TrimSuffix(buf.String(), "\n")
}

// readErr は、path を読めない・解釈できないことを errRead で包みます。
func readErr(path string, err error) error {
	return xerrors.Wrapf(errRead, "%s: %v", path, err)
}

// under は、path が prefixes のいずれか（またはその配下）に当たるかを返します。
func under(path string, prefixes []string) bool {
	for _, pre := range prefixes {
		if path == pre || strings.HasPrefix(path, pre+"/") {
			return true
		}
	}
	return false
}

func report(w io.Writer, p plan) {
	fmt.Fprintf(w, "消すパス（%d 件）:\n", len(p.deletes))
	for _, d := range p.deletes {
		fmt.Fprintf(w, "  - %s\n", d)
	}
	files := append([]string(nil), p.markedFiles...)
	sort.Strings(files)
	fmt.Fprintf(w, "印を取り除くファイル（%d 件、印 %d 個）:\n", len(files), p.markerCount)
	for _, f := range files {
		fmt.Fprintf(w, "  - %s\n", f)
	}
	fmt.Fprintf(w, "外す pin（%d 件）:\n", len(p.droppedPins))
	for _, k := range p.droppedPins {
		fmt.Fprintf(w, "  - %s\n", k)
	}
	fmt.Fprintf(w, "gate の検査から外すもの（%d 件）:\n", len(p.droppedChecks))
	for _, c := range p.droppedChecks {
		fmt.Fprintf(w, "  - %s\n", c)
	}
	fmt.Fprintf(w, "usecase ごとの必須の検査から外すもの（%d 件）:\n", len(p.droppedReleaseChecks))
	for _, c := range p.droppedReleaseChecks {
		fmt.Fprintf(w, "  - %s\n", c)
	}
	fmt.Fprintf(w, "JSON の宣言から外すキー（%d 件）:\n", len(p.droppedJSONKeys))
	for _, k := range p.droppedJSONKeys {
		fmt.Fprintf(w, "  - %s\n", k)
	}
}

// apply は、plan を作業ツリーへ反映します。書き換えをすべて済ませてから消します。
func apply(root string, p plan) error {
	changes := make(map[string]string, len(p.writes))
	for f, c := range p.writes {
		changes[filepath.Join(root, f)] = c
	}
	// 消す側の root は書き換えの前に開く。開けないまま書き換えだけが済む部分適用にしない。
	r, err := os.OpenRoot(root)
	if err != nil {
		return xerrors.Wrapf(err, "❌ %s を開けません", root)
	}
	defer func() { _ = r.Close() }()
	if err := atomicwrite.Apply(changes, 0o644); err != nil {
		return xerrors.Wrap(err, "❌ 書き換えに失敗しました")
	}
	for _, d := range p.deletes {
		if err := r.RemoveAll(d); err != nil {
			return xerrors.Wrapf(err, "❌ %s を消せません", d)
		}
	}
	return nil
}
