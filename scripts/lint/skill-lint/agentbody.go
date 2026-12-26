package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"scripts/lib/lintreport"
	"scripts/lib/mdscan"
	"scripts/lib/xerrors"
)

// 役の本文の make の参照の照合です。役は手順の中で make を自分で打つので、スキルと同じく、名指した target が
// 実在することと、静かに走らせる入口の対象外を接頭辞つきで呼んでいないことを照らします。パス・スキル・見出しの
// 参照は照らしません。

// codexInstructionsKey は、Codex の役の宣言のうち、役が読む本文を持つキーです。
const codexInstructionsKey = "developer_instructions"

// errNoAgentBody は、片方の環境で照らす役の本文を1件も読めないことを表します。
var errNoAgentBody = xerrors.New("照らす役の本文が1件もありません")

// agentBody は、照らす役の本文1件です。dir はその役の環境の置き場所、file は報告に添える名前、body は
// Markdown として読む本文です。
type agentBody struct {
	dir  string
	file string
	body []byte
}

// collectAgentBodies は、2つの環境の役の本文を集めます。Claude Code の側は `.md` の全体（隣に訳が在ればその全体も）、Codex の側は
// `.toml` の developer_instructions です。developer_instructions を持たないか文字列でない宣言は本文に
// 入れません（欠けは checkAgentDecl が違反として報告します）。
//
// 取り出せた本文が環境ごとに0件なら番兵で返します。合算で見ると、片方の置き場所が動いた日や、本文の
// 取り出しが壊れた日も、もう片方の件数で緑になります。
func collectAgentBodies(root string, agents pair) ([]agentBody, error) {
	var bodies []agentBody
	for _, name := range sortedUnion(agents.claude, nil) {
		file := claudeAgentsDir + "/" + name + claudeAgentExt
		content, err := os.ReadFile(filepath.Clean(filepath.Join(root, filepath.FromSlash(file))))
		if err != nil {
			return nil, xerrors.Wrapf(err, readFailure, file)
		}
		bodies = append(bodies, agentBody{dir: claudeAgentsDir, file: file, body: content})
		ja := claudeAgentsDir + "/" + name + translationExt
		content, err = os.ReadFile(filepath.Clean(filepath.Join(root, filepath.FromSlash(ja))))
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			return nil, xerrors.Wrapf(err, readFailure, ja)
		default:
			bodies = append(bodies, agentBody{dir: claudeAgentsDir, file: ja, body: content})
		}
	}
	if len(bodies) == 0 {
		return nil, xerrors.Wrapf(errNoAgentBody, "%s", claudeAgentsDir)
	}

	claude := len(bodies)
	for _, name := range sortedUnion(agents.codex, nil) {
		file := codexAgentsDir + "/" + name + codexAgentExt
		content, err := os.ReadFile(filepath.Clean(filepath.Join(root, filepath.FromSlash(file))))
		if err != nil {
			return nil, xerrors.Wrapf(err, readFailure, file)
		}
		values, err := parseTOML(content)
		if err != nil {
			return nil, xerrors.Wrapf(err, "%s", file)
		}
		v, ok := values[codexInstructionsKey]
		if !ok || !v.isString {
			continue
		}
		bodies = append(bodies, agentBody{dir: codexAgentsDir, file: file + " の " + codexInstructionsKey, body: []byte(v.str)})
	}
	if len(bodies) == claude {
		return nil, xerrors.Wrapf(errNoAgentBody, "%s", codexAgentsDir)
	}
	return bodies, nil
}

// checkAgentBodies は、役の本文の make の参照を照らし、違反と、照らした参照の件数を返します。
// spans は行から位置つきの span を取り出す関数で、結果は lib/mdscan の抽出と突き合わせます。
// Codex の側の行番号は developer_instructions の中の行です。
//
// 本文が在る環境で make の参照が1件も取れなければ番兵で返します。そのときも、もう片方の環境で見つけた違反は返します。span の突き合わせは make の参照を
// 選り分ける前の span しか見ないので、選り分けが壊れた日に「参照 0 件」で緑になるのを、ここで塞ぎます。
func checkAgentBodies(bodies []agentBody, targets targetSet, spans func(string) []codeSpan) ([]lintreport.Finding, int, error) {
	var findings []lintreport.Finding
	perDir := map[string]int{}
	var dirs []string
	for _, b := range bodies {
		if _, seen := perDir[b.dir]; !seen {
			perDir[b.dir] = 0
			dirs = append(dirs, b.dir)
		}
		n, f, err := bodyMakeRefs(b, targets, spans)
		findings = append(findings, f...)
		if err != nil {
			return findings, 0, err
		}
		perDir[b.dir] += n
	}

	refs := 0
	for _, dir := range dirs {
		if perDir[dir] == 0 {
			return findings, 0, xerrors.Wrapf(errNoReference, "%s の役の本文の make", dir)
		}
		refs += perDir[dir]
	}
	return findings, refs, nil
}

// bodyMakeRefs は、役の本文 b の make の参照を照らし、照らした件数と違反を返します。span の抽出が lib/mdscan と
// 食い違えば誤りを、それまでに見つけた違反と一緒に返します。
func bodyMakeRefs(b agentBody, targets targetSet, spans func(string) []codeSpan) (int, []lintreport.Finding, error) {
	var findings []lintreport.Finding
	refs := 0
	for _, line := range mdscan.Lines(b.body) {
		got := spans(line.Text)
		if err := sameSpans(got, mdscan.InlineCodes(line.Text)); err != nil {
			return 0, findings, xerrors.Wrapf(err, "%s:%d", b.file, line.Number)
		}
		for _, s := range got {
			if !makeInvocation.MatchString(s.text) {
				continue
			}
			n, f := makeRefFindings(b.file, line.Number, s.text, targets)
			refs += n
			findings = append(findings, f...)
		}
	}
	return refs, findings, nil
}
