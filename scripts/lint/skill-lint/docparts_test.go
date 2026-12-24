package main

import (
	"io/fs"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/lintreport"
	"scripts/lib/mdscan"
)

// docCheckOf は、docparts の fixture の上で doc を検査する docCheck を返します。
func docCheckOf(t *testing.T, doc string) *docCheck {
	t.Helper()
	root := fixture(t, map[string]string{
		".claude/skills/commit/SKILL.md":     "# commit\n\n## 流れ\n",
		".claude/skills/commit/ref/guide.md": "## 案内\n",
		"docs/guide.md":                      "## 案内\n",
	})
	e := env{
		root:      root,
		skillsDir: ".claude/skills",
		roots:     map[string]bool{".claude": true, "docs": true},
		targets:   targetSet{exact: map[string]bool{"md-lint": true}},
		skills:    map[string]bool{"commit": true},
		skillRef:  claudeTree.skillRef,
		sections:  map[string]map[int]bool{},
		headings:  map[string][]string{},
		spans:     codeSpans,
	}
	return &docCheck{doc: doc, dir: filepath.Dir(doc), home: skillDir(e.skillsDir, doc), e: e}
}

// spanAt は、line の中の text の span を返します。
func spanAt(t *testing.T, line, text string) codeSpan {
	t.Helper()
	for _, s := range codeSpans(line) {
		if s.text == text {
			return s
		}
	}
	require.FailNow(t, "span が見つかりません", text)
	return codeSpan{}
}

func Test_docCheck_add(t *testing.T) {
	t.Parallel()

	t.Run("doc の行の違反として溜める", func(t *testing.T) {
		t.Parallel()
		c := &docCheck{doc: "a.md"}
		c.add(3, "x")
		c.add(5, "y")
		assert.Equal(t, []lintreport.Finding{{File: "a.md", Line: 3, Message: "x"}, {File: "a.md", Line: 5, Message: "y"}}, c.findings)
	})
}

func Test_docCheck_checkLine(t *testing.T) {
	t.Parallel()

	t.Run("make・スキル・パスの参照を数え、違反を溜める", func(t *testing.T) {
		t.Parallel()
		c := docCheckOf(t, ".claude/skills/commit/SKILL.md")
		err := c.checkLine(mdscan.Line{Number: 2, Text: "`make md-lint` `/commit` `/no-such` `docs/no-such.md`"})
		require.NoError(t, err)
		assert.Equal(t, 4, c.refs)
		require.Len(t, c.findings, 2)
		assert.Contains(t, c.findings[0].Message, "存在しないスキル")
		assert.Contains(t, c.findings[1].Message, "存在しないパス")
		assert.Equal(t, 2, c.findings[1].Line)
	})

	t.Run("同じ行の手前の .md のパスで見出しを照らす", func(t *testing.T) {
		t.Parallel()
		c := docCheckOf(t, ".claude/skills/commit/SKILL.md")
		require.NoError(t, c.checkLine(mdscan.Line{Number: 1, Text: "`docs/guide.md` の `## 無い`"}))
		assert.Equal(t, 2, c.refs)
		require.Len(t, c.findings, 1)
		assert.Contains(t, c.findings[0].Message, "存在しない見出し")
	})

	t.Run("span の抽出が lib/mdscan と食い違えば errSpanMismatch を返す", func(t *testing.T) {
		t.Parallel()
		c := docCheckOf(t, ".claude/skills/commit/SKILL.md")
		c.e.spans = func(string) []codeSpan { return nil }
		require.ErrorIs(t, c.checkLine(mdscan.Line{Number: 1, Text: "`make md-lint`"}), errSpanMismatch)
	})
}

func Test_docCheck_checkHeading(t *testing.T) {
	t.Parallel()

	const doc = ".claude/skills/commit/SKILL.md"

	t.Run("本書のに続く見出しは doc の見出しに照らす", func(t *testing.T) {
		t.Parallel()
		c := docCheckOf(t, doc)
		line := mdscan.Line{Number: 1, Text: "本書の `## 流れ`"}
		require.NoError(t, c.checkHeading(line, spanAt(t, line.Text, "## 流れ"), pairedDoc{}))
		assert.Equal(t, 1, c.refs)
		assert.Empty(t, c.findings)
	})

	t.Run("対の文書に無い見出しは違反にする", func(t *testing.T) {
		t.Parallel()
		c := docCheckOf(t, doc)
		line := mdscan.Line{Number: 4, Text: "`## 無い`"}
		require.NoError(t, c.checkHeading(line, spanAt(t, line.Text, "## 無い"), pairedDoc{seen: true, file: "docs/guide.md"}))
		assert.Equal(t, 1, c.refs)
		require.Len(t, c.findings, 1)
		assert.Equal(t, 4, c.findings[0].Line)
		assert.Contains(t, c.findings[0].Message, "`docs/guide.md` の `## 無い`")
	})

	t.Run("対の文書が定まらなければ照らさない", func(t *testing.T) {
		t.Parallel()
		c := docCheckOf(t, doc)
		line := mdscan.Line{Number: 1, Text: "`## 無い`"}
		require.NoError(t, c.checkHeading(line, spanAt(t, line.Text, "## 無い"), pairedDoc{seen: true}))
		assert.Zero(t, c.refs)
		assert.Empty(t, c.findings)
	})

	t.Run("対の文書が読めなければ誤りを返す", func(t *testing.T) {
		t.Parallel()
		c := docCheckOf(t, doc)
		line := mdscan.Line{Number: 1, Text: "`## 無い`"}
		err := c.checkHeading(line, spanAt(t, line.Text, "## 無い"), pairedDoc{seen: true, file: "docs/gone.md"})
		require.ErrorIs(t, err, fs.ErrNotExist)
	})
}

func Test_docCheck_checkPath(t *testing.T) {
	t.Parallel()

	const doc = ".claude/skills/commit/SKILL.md"

	t.Run("実在する .md のパスは件数に入り、対の実体になる", func(t *testing.T) {
		t.Parallel()
		c := docCheckOf(t, doc)
		var paired pairedDoc
		c.checkPath(1, "docs/guide.md", &paired)
		assert.Equal(t, 1, c.refs)
		assert.Empty(t, c.findings)
		assert.Equal(t, pairedDoc{seen: true, file: "docs/guide.md"}, paired)
	})

	t.Run("スキルのディレクトリにだけ在る先頭セグメントは、スキルのディレクトリで解決する", func(t *testing.T) {
		t.Parallel()
		c := docCheckOf(t, ".claude/skills/commit/sub/x.md")
		var paired pairedDoc
		c.checkPath(1, "ref/guide.md", &paired)
		assert.Equal(t, 1, c.refs)
		assert.Empty(t, c.findings)
		assert.Equal(t, pairedDoc{seen: true, file: ".claude/skills/commit/ref/guide.md"}, paired)
	})

	t.Run("存在しない .md のパスは違反にし、対の実体を空にする", func(t *testing.T) {
		t.Parallel()
		c := docCheckOf(t, doc)
		paired := pairedDoc{seen: true, file: "docs/guide.md"}
		c.checkPath(7, "docs/no-such.md", &paired)
		assert.Equal(t, 1, c.refs)
		require.Len(t, c.findings, 1)
		assert.Equal(t, 7, c.findings[0].Line)
		assert.Equal(t, pairedDoc{seen: true}, paired)
	})

	t.Run("パスの形でない span は数えない", func(t *testing.T) {
		t.Parallel()
		c := docCheckOf(t, doc)
		var paired pairedDoc
		c.checkPath(1, "go vet", &paired)
		assert.Zero(t, c.refs)
		assert.Empty(t, c.findings)
		assert.Equal(t, pairedDoc{}, paired)
	})
}

func Test_makeRefFindings(t *testing.T) {
	t.Parallel()

	targets := targetSet{exact: map[string]bool{"md-lint": true}}

	t.Run("照らした件数と、存在しない target の違反を file の行で返す", func(t *testing.T) {
		t.Parallel()
		n, findings := makeRefFindings("a.md", 3, "make md-lint no-such", targets)
		assert.Equal(t, 2, n)
		require.Len(t, findings, 1)
		assert.Equal(t, "a.md", findings[0].File)
		assert.Equal(t, 3, findings[0].Line)
		assert.Contains(t, findings[0].Message, "`make no-such`")
	})

	t.Run("すべて実在すれば違反は空", func(t *testing.T) {
		t.Parallel()
		n, findings := makeRefFindings("a.md", 1, "make md-lint", targets)
		assert.Equal(t, 1, n)
		assert.Empty(t, findings)
	})
}

func Test_bodyMakeRefs(t *testing.T) {
	t.Parallel()

	targets := targetSet{exact: map[string]bool{"md-lint": true}}

	t.Run("フェンスの外の make の参照だけを照らす", func(t *testing.T) {
		t.Parallel()
		b := agentBody{dir: claudeAgentsDir, file: "x.md", body: []byte("`make md-lint` `/x`\n```\n`make a`\n```\n`make no-such`\n")}
		n, findings, err := bodyMakeRefs(b, targets, codeSpans)
		require.NoError(t, err)
		assert.Equal(t, 2, n)
		require.Len(t, findings, 1)
		assert.Equal(t, lintreport.Finding{File: "x.md", Line: 5, Message: "存在しない make ターゲットを参照しています: `make no-such`"}, findings[0])
	})

	t.Run("span の抽出が lib/mdscan と食い違えば errSpanMismatch を返す", func(t *testing.T) {
		t.Parallel()
		b := agentBody{dir: claudeAgentsDir, file: "x.md", body: []byte("`make md-lint`\n")}
		_, _, err := bodyMakeRefs(b, targets, func(string) []codeSpan { return nil })
		require.ErrorIs(t, err, errSpanMismatch)
	})
}
