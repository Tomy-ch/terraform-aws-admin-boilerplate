package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"scripts/lib/lintreport"
	"scripts/lib/xerrors"
)

// クラスタの3スキルのうち、ほかのリポジトリと同じ字面で持つ正本（共通の本文）が、宣言したハッシュと
// 一致することを検査します。
//
// 共通の本文は、直すリポジトリが1つに決まっていて、ほかはそれを写します。写した先で本文だけを直しても
// 何も赤くならないので、宣言のハッシュと照らして、直したことを差分に出させます。
const (
	coreDecl = ".agents/cluster/core.toml"
	// 名前が coreLocalDoc か、coreLocalPrefix で始まる文書は、そのリポジトリに固有で、共通の本文に数えない。
	coreLocalDoc    = "local.md"
	coreLocalPrefix = "local-"
)

// coreSkills は、共通の本文を持つスキルです。
var coreSkills = []string{"cluster-bootstrap", "cluster-lead", "cluster-worker"}

var (
	errNoCore   = xerrors.New("クラスタのスキルの共通の本文を1件も見つけられません")
	errCoreDecl = xerrors.New("共通の本文の宣言を読めません")
)

var coreDeclLine = regexp.MustCompile(`^"([^"\\]+)"\s*=\s*"([0-9a-f]{64})"$`)

// checkCore は、root の共通の本文と宣言を照らし、違反と、照らした文書の数を返します。
//
// 本文か宣言が0件なら番兵で返します。置き場所の綴りが動いた日に、何も照らさずに緑になるためです。
func checkCore(root string) ([]lintreport.Finding, int, error) {
	hashes, err := coreHashes(root)
	if err != nil {
		return nil, 0, err
	}
	declared, err := readCoreDecl(root)
	if err != nil {
		return nil, 0, err
	}
	if len(hashes) == 0 {
		return nil, 0, xerrors.Wrap(errNoCore, claudeTree.skillsDir)
	}

	var findings []lintreport.Finding
	add := func(file, format string, args ...any) {
		findings = append(findings, lintreport.Finding{File: file, Line: 1, Message: fmt.Sprintf(format, args...)})
	}
	for _, doc := range slices.Sorted(maps.Keys(hashes)) {
		want, ok := declared[doc]
		switch {
		case !ok:
			add(doc, "共通の本文なのに %s に載っていません。固有の文書なら名前を %s で始め、共通なら %q = %q を足してください", coreDecl, coreLocalPrefix, doc, hashes[doc])
		case want != hashes[doc]:
			add(doc, "共通の本文が %s のハッシュと違います。共通の本文を直すリポジトリは .claude/skills/cluster-bootstrap/references/local.md が決めています。意図した変更ならハッシュを %s に更新し、写した側なら元の本文へ戻してください", coreDecl, hashes[doc])
		}
	}
	for _, doc := range slices.Sorted(maps.Keys(declared)) {
		if _, ok := hashes[doc]; !ok {
			add(coreDecl, "%s は共通の本文として在りません", doc)
		}
	}
	return findings, len(hashes), nil
}

// readCoreDecl は、宣言を、文書のパスからハッシュへの対応として読みます。
func readCoreDecl(root string) (map[string]string, error) {
	content, err := os.ReadFile(filepath.Clean(filepath.Join(root, filepath.FromSlash(coreDecl))))
	if err != nil {
		return nil, xerrors.Join(errCoreDecl, xerrors.Wrapf(err, readFailure, coreDecl))
	}
	declared, err := parseCoreDecl(content)
	if err != nil {
		return nil, xerrors.Wrap(err, coreDecl)
	}
	return declared, nil
}

// parseCoreDecl は、宣言を1行ずつ読みます。
//
// 読むのは、空行・`#` で始まる行・`"パス" = "ハッシュ"` の行だけです。表の見出しなど、TOML として正しくても
// ほかの形の行はエラーにします。読み飛ばすと、そこに書いた宣言が照らされないまま緑になるためです。
func parseCoreDecl(content []byte) (map[string]string, error) {
	declared := map[string]string{}
	for i, raw := range strings.Split(string(content), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		m := coreDeclLine.FindStringSubmatch(line)
		if m == nil {
			return nil, xerrors.Wrapf(errCoreDecl, "%d 行目が `\"パス\" = \"SHA-256 の16進（小文字64桁）\"` の形ではありません", i+1)
		}
		if _, ok := declared[m[1]]; ok {
			return nil, xerrors.Wrapf(errCoreDecl, "%d 行目の %s は2回目の宣言です", i+1, m[1])
		}
		declared[m[1]] = m[2]
	}
	if len(declared) == 0 {
		return nil, xerrors.Wrap(errCoreDecl, "文書が1件もありません")
	}
	return declared, nil
}

// coreHashes は、共通の本文のパスと、本文（coreBody）のハッシュを返します。
//
// SKILL.md の front matter を除くのは、description の長さの上限がリポジトリごとに違うためです。
func coreHashes(root string) (map[string]string, error) {
	hashes := map[string]string{}
	for _, skill := range coreSkills {
		dir := path.Join(claudeTree.skillsDir, skill)
		docs, err := collectDocs(root, dir)
		if xerrors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, doc := range docs {
			if strings.HasSuffix(doc, translationExt) || isLocalDoc(path.Base(doc)) {
				continue
			}
			content, err := os.ReadFile(filepath.Clean(filepath.Join(root, filepath.FromSlash(doc))))
			if err != nil {
				return nil, xerrors.Wrapf(err, readFailure, doc)
			}
			sum := sha256.Sum256(coreBody(content, doc == path.Join(dir, skillEntry)))
			hashes[doc] = hex.EncodeToString(sum[:])
		}
	}
	return hashes, nil
}

func isLocalDoc(name string) bool {
	return name == coreLocalDoc || strings.HasPrefix(name, coreLocalPrefix)
}

// coreBody は、content の改行を LF に揃え、entry（スキルの直下の SKILL.md）なら先頭の front matter を除いて返します。
//
// ほかの文書は front matter を持たないので、先頭が `---` でもすべて本文として残します。
func coreBody(content []byte, entry bool) []byte {
	text := strings.ReplaceAll(string(content), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	if !entry || lines[0] != frontMatterFence {
		return []byte(text)
	}
	end := slices.Index(lines[1:], frontMatterFence)
	if end < 0 {
		return []byte(text)
	}
	return []byte(strings.Join(lines[end+2:], "\n"))
}
