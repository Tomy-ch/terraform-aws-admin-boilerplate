package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func impactsOf(sevs ...string) []impact {
	out := make([]impact, 0, len(sevs))
	for _, s := range sevs {
		out = append(out, impact{SoftwareQuality: "MAINTAINABILITY", Severity: s})
	}

	return out
}

func Test_classify(t *testing.T) {
	t.Parallel()

	t.Run("所見を振り分け、行は line を先に、無ければ textRange から取る", func(t *testing.T) {
		t.Parallel()
		in := []issue{
			{Key: "a", Rule: "go:S3776", Message: "m", Component: "p:scripts/a.go", Line: 7, TextRange: &struct {
				StartLine int `json:"startLine"`
			}{StartLine: 99}, Impacts: impactsOf("HIGH")},
			{Key: "b", Rule: "go:S100", Message: "n", Component: "p:scripts/b.go", TextRange: &struct {
				StartLine int `json:"startLine"`
			}{StartLine: 9}, Severity: "MINOR"},
			{Key: "c", Rule: "go:S1", Message: "o", Component: "p", Severity: "MAJOR"},
		}
		got, err := classify(in)
		require.NoError(t, err)
		assert.Equal(t, []finding{
			{key: "a", rule: "go:S3776", message: "m", severity: sevHigh, file: "scripts/a.go", line: 7},
			{key: "b", rule: "go:S100", message: "n", severity: sevLow, file: "scripts/b.go", line: 9},
			{key: "c", rule: "go:S1", message: "o", severity: sevMedium},
		}, got)
	})

	t.Run("FIXED の所見だけを数えず、受け入れた所見と知らないステータスの所見は数える", func(t *testing.T) {
		t.Parallel()
		mk := func(key, status string) issue {
			return issue{Key: key, Rule: "r", Message: "m", Component: "p:a.go", Impacts: impactsOf("HIGH"), IssueStatus: status}
		}
		got, err := classify([]issue{
			mk("fixed", "FIXED"), mk("open", "OPEN"), mk("confirmed", "CONFIRMED"), mk("accepted", "ACCEPTED"),
			mk("fp", "FALSE_POSITIVE"), mk("deferred", "DEFERRED"), mk("new", "SOMETHING_NEW"), mk("none", ""),
		})
		require.NoError(t, err)
		keys := make([]string, 0, len(got))
		for _, f := range got {
			keys = append(keys, f.key)
		}
		assert.Equal(t, []string{"open", "confirmed", "accepted", "fp", "deferred", "new", "none"}, keys)
		assert.Equal(t, 7, countHigh(got))
	})

	t.Run("FIXED の所見は重大度を読めなくても誤りにしない", func(t *testing.T) {
		t.Parallel()
		got, err := classify([]issue{{Key: "k", IssueStatus: "FIXED"}})
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("0件なら空", func(t *testing.T) {
		t.Parallel()
		got, err := classify(nil)
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	for name, is := range map[string]issue{
		"key が無ければ誤り":     {Rule: "r", Message: "m", Component: "p:a", Severity: "MAJOR"},
		"rule が無ければ誤り":    {Key: "k", Message: "m", Component: "p:a", Severity: "MAJOR"},
		"message が無ければ誤り": {Key: "k", Rule: "r", Component: "p:a", Severity: "MAJOR"},
		"行が負なら誤り":         {Key: "k", Rule: "r", Message: "m", Component: "p:a", Severity: "MAJOR", Line: -1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := classify([]issue{is})
			require.ErrorIs(t, err, errIssue)
		})
	}

	t.Run("重大度を読めなければ誤り", func(t *testing.T) {
		t.Parallel()
		_, err := classify([]issue{{Key: "k", Rule: "r", Message: "m", Component: "p:a"}})
		require.ErrorIs(t, err, errSeverity)
	})

	t.Run("component が木の外なら誤り", func(t *testing.T) {
		t.Parallel()
		_, err := classify([]issue{{Key: "k", Rule: "r", Message: "m", Component: "p:../x", Severity: "MAJOR"}})
		require.ErrorIs(t, err, errComponent)
	})
}

func Test_severityOf(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		is   issue
		want int
	}{
		"impacts の最も重いものを取る":                {issue{Severity: "INFO", Impacts: impactsOf("LOW", "HIGH", "MEDIUM")}, sevHigh},
		"impacts があれば古い表記より impacts を採る":    {issue{Severity: "BLOCKER", Impacts: impactsOf("LOW")}, sevLow},
		"impacts の BLOCKER":                 {issue{Impacts: impactsOf("BLOCKER")}, sevBlocker},
		"impacts の INFO":                    {issue{Impacts: impactsOf("INFO")}, sevInfo},
		"impacts が無ければ BLOCKER を BLOCKER へ": {issue{Severity: "BLOCKER"}, sevBlocker},
		"impacts が無ければ CRITICAL を HIGH へ":   {issue{Severity: "CRITICAL"}, sevHigh},
		"impacts が無ければ MAJOR を MEDIUM へ":    {issue{Severity: "MAJOR"}, sevMedium},
		"impacts が無ければ MINOR を LOW へ":       {issue{Severity: "MINOR"}, sevLow},
		"impacts が無ければ INFO を INFO へ":       {issue{Severity: "INFO"}, sevInfo},
		"impacts が空の配列でも古い表記へ戻る":            {issue{Severity: "CRITICAL", Impacts: []impact{}}, sevHigh},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := severityOf(c.is)
			require.NoError(t, err)
			assert.Equal(t, c.want, got)
		})
	}

	for name, is := range map[string]issue{
		"impacts も severity も無ければ誤り": {},
		"知らない古い表記は誤り":                {Severity: "SEVERE"},
		"impacts の知らない値は軽く読まずに誤り":    {Severity: "INFO", Impacts: impactsOf("LOW", "CRITICAL")},
		"impacts の重大度が空なら誤り":         {Severity: "BLOCKER", Impacts: impactsOf("")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := severityOf(is)
			require.ErrorIs(t, err, errSeverity)
		})
	}
}

func Test_relPath(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct{ in, want string }{
		"projectKey の後のパスを返す": {"proj:scripts/a/main.go", "scripts/a/main.go"},
		"プロジェクトそのものの所見は空":     {"proj", ""},
		"パスの中の : は残す":         {"proj:docs/a:b.md", "docs/a:b.md"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := relPath(c.in)
			require.NoError(t, err)
			assert.Equal(t, c.want, got)
		})
	}

	for name, in := range map[string]string{
		"component が空なら誤り": "",
		"パスが空なら誤り":         "proj:",
		"絶対パスは誤り":          "proj:/etc/passwd",
		"親へ出るパスは誤り":        "proj:../x",
		"親そのものは誤り":         "proj:..",
		"途中の .. は誤り":       "proj:a/../b",
		"整っていないパスは誤り":      "proj:a//b",
		"バックスラッシュは誤り":      `proj:a\b`,
		"改行を含むパスは誤り":       "proj:a\n\nb.go",
		"制御文字を含むパスは誤り":     "proj:a\tb.go",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := relPath(in)
			require.ErrorIs(t, err, errComponent)
		})
	}
}

func Test_countHigh(t *testing.T) {
	t.Parallel()

	t.Run("BLOCKER と HIGH だけを数え、MEDIUM 以下は数えない", func(t *testing.T) {
		t.Parallel()
		got := countHigh([]finding{
			{severity: sevBlocker}, {severity: sevHigh}, {severity: sevMedium}, {severity: sevLow}, {severity: sevInfo},
		})
		assert.Equal(t, 2, got)
	})

	t.Run("0件なら0", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, 0, countHigh(nil))
	})
}

func Test_summary(t *testing.T) {
	t.Parallel()

	t.Run("件数を数え、BLOCKER・HIGH だけを並べる", func(t *testing.T) {
		t.Parallel()
		got := summary([]finding{
			{rule: "go:S3776", message: "複雑\n  です", severity: sevHigh, file: "a.go", line: 3},
			{rule: "go:S9", message: "中", severity: sevMedium, file: "c.go", line: 2},
			{rule: "go:S100", message: "名前", severity: sevLow, file: "b.go", line: 1},
			{rule: "go:S2", message: "致命", severity: sevBlocker},
		})
		assert.Equal(t, "所見 4 件（BLOCKER 1・HIGH 1・MEDIUM 1・LOW 1・INFO 0）\n"+
			"- [HIGH] `a.go:3` go:S3776 — 複雑 です\n"+
			"- [BLOCKER] `(project)` go:S2 — 致命\n", got)
	})

	t.Run("0件", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "所見 0 件（BLOCKER 0・HIGH 0・MEDIUM 0・LOW 0・INFO 0）\n", summary(nil))
	})
}

func Test_location(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		f    finding
		want string
	}{
		"ファイルと行":     {finding{file: "a.go", line: 3}, "a.go:3"},
		"行の無いファイル":   {finding{file: "a.go"}, "a.go"},
		"プロジェクトそのもの": {finding{}, "(project)"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, location(c.f))
		})
	}
}

func Test_code(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct{ in, want string }{
		"バッククォートが無ければ1つで囲む":   {"a.go:3", "`a.go:3`"},
		"中のバッククォートより長く囲む":     {"a`b.go", "``a`b.go``"},
		"端のバッククォートは空白を挟んで囲む":  {"`a.go", "`` `a.go ``"},
		"末尾のバッククォートも空白を挟んで囲む": {"a.go`", "`` a.go` ``"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, code(c.in))
		})
	}
}

func Test_oneLine(t *testing.T) {
	t.Parallel()

	t.Run("改行と続く空白を1つの空白にする", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "a b c", oneLine("a\n\n  b\r\nc\n"))
	})
}
