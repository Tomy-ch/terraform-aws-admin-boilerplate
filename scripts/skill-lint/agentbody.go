package main

import (
	"os"
	"path/filepath"

	"terraform-aws-boilerplate/scripts/lib/lintreport"
	"terraform-aws-boilerplate/scripts/lib/mdscan"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// 役の本文の make の参照の照合です。役は手順の中で make を自分で打つので、スキルと同じく、名指した target が
// 実在することと、静かに走らせる入口の対象外を接頭辞つきで呼んでいないことを照らします。パス・スキル・見出しの
// 参照は照らしません。

// codexInstructionsKey は、Codex の役の宣言のうち、役が読む本文を持つキーです。
const codexInstructionsKey = "developer_instructions"

// errNoAgentBody は、片方の環境で照らす役の本文を1件も読めないことを表します。
var errNoAgentBody = xerrors.New("照らす役の本文が1件もありません")

// agentBody は、照らす役の本文1件です。file は報告に添える名前、body は Markdown として読む本文です。
type agentBody struct {
	file string
	body []byte
}

// collectAgentBodies は、2つの環境の役の本文を集めます。Claude Code の側は `.md` の全体、Codex の側は
// `.toml` の developer_instructions です。
//
// 照らす役が環境ごとに0件なら番兵で返します。合算で見ると、片方の置き場所が動いた日も、もう片方の件数で
// 緑になります。developer_instructions を持たない宣言は本文に入れません。その欠けは checkAgentDecl が
// 違反として報告するので、本文の取り出しが壊れた日も緑にはなりません。
func collectAgentBodies(root string, agents pair) ([]agentBody, error) {
	if len(agents.claude) == 0 {
		return nil, xerrors.Wrapf(errNoAgentBody, "%s", claudeAgentsDir)
	}
	if len(agents.codex) == 0 {
		return nil, xerrors.Wrapf(errNoAgentBody, "%s", codexAgentsDir)
	}

	var bodies []agentBody
	for _, name := range sortedUnion(agents.claude, nil) {
		file := claudeAgentsDir + "/" + name + claudeAgentExt
		content, err := os.ReadFile(filepath.Clean(filepath.Join(root, filepath.FromSlash(file))))
		if err != nil {
			return nil, xerrors.Wrapf(err, "%s の読み取り", file)
		}
		bodies = append(bodies, agentBody{file: file, body: content})
	}
	for _, name := range sortedUnion(agents.codex, nil) {
		file := codexAgentsDir + "/" + name + codexAgentExt
		content, err := os.ReadFile(filepath.Clean(filepath.Join(root, filepath.FromSlash(file))))
		if err != nil {
			return nil, xerrors.Wrapf(err, "%s の読み取り", file)
		}
		values, err := parseTOML(content)
		if err != nil {
			return nil, xerrors.Wrapf(err, "%s", file)
		}
		v, ok := values[codexInstructionsKey]
		if !ok || !v.isString {
			continue
		}
		bodies = append(bodies, agentBody{file: file + " の " + codexInstructionsKey, body: []byte(v.str)})
	}
	return bodies, nil
}

// checkAgentBodies は、役の本文の make の参照を照らし、違反と、照らした参照の件数を返します。
// Codex の側の行番号は developer_instructions の中の行です。
//
// 参照0件は番兵にしません。make を名指さない役は正しく、抽出の破損は sameSpans と、同じ抽出を通る
// スキルの側の errNoReference が捕まえます。
func checkAgentBodies(bodies []agentBody, targets targetSet) ([]lintreport.Finding, int, error) {
	var findings []lintreport.Finding
	refs := 0
	for _, b := range bodies {
		for _, line := range mdscan.Lines(b.body) {
			spans := codeSpans(line.Text)
			if err := sameSpans(spans, mdscan.InlineCodes(line.Text)); err != nil {
				return nil, 0, xerrors.Wrapf(err, "%s:%d", b.file, line.Number)
			}
			for _, s := range spans {
				if !makeInvocation.MatchString(s.text) {
					continue
				}
				n, problems := makeRefProblems(s.text, targets)
				refs += n
				for _, p := range problems {
					findings = append(findings, lintreport.Finding{File: b.file, Line: line.Number, Message: p})
				}
			}
		}
	}
	return findings, refs, nil
}
