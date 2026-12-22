// Package main は、シェルの変数の参照が波括弧を持たず、その直後に ASCII の外の文字が続く形を落とします。
//
// `$cred（` のような参照は、変数の名前に使える文字を利用者の locale の判定に任せる。macOS の bash は
// 全角の文字の1バイト目を名前の続きと読み、`set -u` の下で「unbound variable」で落ちる。Linux の
// bash は名前を ASCII で切るので、CI では緑のまま手元でだけ壊れる。shellcheck はこの形を指摘しない。
// 直し方は `${cred}（` の1つだけである。
//
// 対象は、シェルとして走る3つの置き場である。
//
//   - Makefile と .makefiles/ の *.mk —— レシピ・define・代入のすべての行。make を通った後に
//     シェルの `$` になるのは `$$` だけなので、`$$name` の形だけを見る。
//   - *.sh —— 隠しディレクトリ（.claude・.codex）を含め、.git・node_modules・vendor・tmp の外。
//   - .github/workflows と .github/actions の YAML の run の本文。
//
// シングルクォートの中、コメント、`\$` は展開されないので見ない。
package main

import (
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

var (
	errFindings  = xerrors.New("波括弧の無い変数の直後に ASCII の外の文字があります")
	errNoTargets = xerrors.New("走査対象が1件もありません")
	errYAMLParse = xerrors.New("YAML として読めません")
)

// kind は、行をどの文法で読むかである。
type kind int

const (
	kindShell kind = iota
	kindMake
)

// targets は、種別ごとの走査対象のリポジトリ相対パスである。
type targets struct {
	make, shell, yaml []string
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
	for name, files := range map[string][]string{"Makefile と *.mk": t.make, "*.sh": t.shell, "workflow と action の YAML": t.yaml} {
		if len(files) == 0 {
			return xerrors.Wrap(errNoTargets, name)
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
	runs := 0
	for _, file := range t.yaml {
		got, n, err := checkYAML(root, file)
		if err != nil {
			return err
		}
		runs += n
		findings = append(findings, got...)
	}
	if runs == 0 {
		return xerrors.Wrap(errNoTargets, "YAML の run")
	}

	if len(findings) > 0 {
		lintreport.Sort(findings)
		fmt.Fprintln(out, lintreport.Format(findings))
		return xerrors.Wrapf(errFindings, "%d 件。`$name` を `${name}` に直す", len(findings))
	}
	fmt.Fprintf(out, "✅ shell-brace-lint: make %d・シェル %d・YAML %d ファイル（run %d 件）を検査しました\n",
		len(t.make), len(t.shell), len(t.yaml), runs)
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
		case rel == "Makefile" || (strings.HasPrefix(rel, ".makefiles/") && strings.HasSuffix(name, ".mk")):
			t.make = append(t.make, rel)
		case strings.HasSuffix(name, ".sh"):
			t.shell = append(t.shell, rel)
		case isYAML(name) && (strings.HasPrefix(rel, ".github/workflows/") || strings.HasPrefix(rel, ".github/actions/")):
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

func isYAML(name string) bool {
	return strings.HasSuffix(name, ".yaml") || strings.HasSuffix(name, ".yml")
}

// checkFile は1つの make かシェルのファイルの全行を検査します。
func checkFile(root, file string, k kind) ([]lintreport.Finding, error) {
	body, err := os.ReadFile(filepath.Join(root, file)) //nolint:gosec // G304: collect が root の下から得たパスだけ
	if err != nil {
		return nil, xerrors.Wrap(err, "read "+file)
	}
	var findings []lintreport.Finding
	for i, line := range strings.Split(string(body), "\n") {
		for _, ref := range bareRefs(line, k) {
			findings = append(findings, finding(file, i+1, ref, k))
		}
	}
	return findings, nil
}

// checkYAML は1つの YAML の run の本文を検査し、違反と run の件数を返します。
func checkYAML(root, file string) ([]lintreport.Finding, int, error) {
	body, err := os.ReadFile(filepath.Join(root, file)) //nolint:gosec // G304: collect が root の下から得たパスだけ
	if err != nil {
		return nil, 0, xerrors.Wrap(err, "read "+file)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(body, &doc); err != nil {
		return nil, 0, xerrors.Wrap(xerrors.Join(errYAMLParse, err), file)
	}
	var findings []lintreport.Finding
	runs := 0
	for _, run := range runBodies(&doc) {
		runs++
		first := run.Line
		if run.Style == yaml.LiteralStyle || run.Style == yaml.FoldedStyle {
			first++
		}
		for i, line := range strings.Split(run.Value, "\n") {
			for _, ref := range bareRefs(line, kindShell) {
				findings = append(findings, finding(file, first+i, ref, kindShell))
			}
		}
	}
	return findings, runs, nil
}

// runBodies は、木のどこかで key が run で値が文字列のものをすべて返します。defaults.run のように値が
// 対応表のものは本文ではないので含めない。
func runBodies(node *yaml.Node) []*yaml.Node {
	var bodies []*yaml.Node
	if node.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(node.Content); i += 2 {
			key, value := node.Content[i], node.Content[i+1]
			if key.Value == "run" && value.Kind == yaml.ScalarNode {
				bodies = append(bodies, value)
			}
		}
	}
	for _, child := range node.Content {
		bodies = append(bodies, runBodies(child)...)
	}
	return bodies
}

func finding(file string, line int, ref string, k kind) lintreport.Finding {
	prefix := "$"
	if k == kindMake {
		prefix = "$$"
	}
	return lintreport.Finding{File: file, Line: line, Message: fmt.Sprintf("%s%s の直後が ASCII の外の文字です。%s{%s} と書く", prefix, ref, prefix, ref)}
}

// bareRefs は、1行の中の波括弧の無い変数の参照のうち、直後が ASCII の外の文字であるものの名前を返します。
// k が kindMake なら、`$$` をシェルの `$` と読み、`$` 1つは make の参照として飛ばす。
func bareRefs(line string, k kind) []string {
	var refs []string
	inSingle, inDouble := false, false
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case c == '\\' && !inSingle:
			i++ // 次の1文字は展開されない。
		case c == '\'' && !inDouble:
			inSingle = !inSingle
		case c == '"' && !inSingle:
			inDouble = !inDouble
		case c == '#' && !inSingle && !inDouble && (i == 0 || line[i-1] == ' ' || line[i-1] == '\t'):
			return refs
		case c == '$' && !inSingle:
			start := i + 1
			if k == kindMake {
				if start >= len(line) || line[start] != '$' {
					i++ // make の参照（$(X)・$X）。
					continue
				}
				start++
			}
			name := identAt(line, start)
			if name == "" {
				// 直後が `$` なら PID（make では `$$$$`）なので、その `$` まで読み飛ばす。
				if start < len(line) && line[start] == '$' {
					i = start
					if k == kindMake && start+1 < len(line) && line[start+1] == '$' {
						i = start + 1
					}
				} else {
					i = start - 1
				}
				continue
			}
			end := start + len(name)
			if end < len(line) {
				if r, _ := utf8.DecodeRuneInString(line[end:]); r >= utf8.RuneSelf {
					refs = append(refs, name)
				}
			}
			i = end - 1
		}
	}
	return refs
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
