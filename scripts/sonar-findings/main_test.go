package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_run(t *testing.T) {
	t.Parallel()

	setup := func(t *testing.T) (pages, sarif, sum string) {
		t.Helper()
		root := t.TempDir()
		pages = filepath.Join(root, "pages")
		require.NoError(t, os.Mkdir(pages, 0o700))

		return pages, filepath.Join(root, "out.sarif"), filepath.Join(root, "summary.md")
	}

	t.Run("BLOCKER・HIGH が無ければ成功し、SARIF と要約を書く", func(t *testing.T) {
		t.Parallel()
		pages, sarif, sum := setup(t)
		writePage(t, pages, "page-1.json", 1, 500, 2, rawIssue("a", "MAJOR", "MEDIUM"), rawIssue("b", "BLOCKER", "LOW"))
		var stderr bytes.Buffer
		require.NoError(t, run([]string{"-pages", pages, "-sarif", sarif, "-summary", sum}, &stderr))
		assert.Contains(t, stderr.String(), "所見 2 件")
		got, err := os.ReadFile(sarif)
		require.NoError(t, err)
		assert.Contains(t, string(got), `"level": "warning"`)
		s, err := os.ReadFile(sum)
		require.NoError(t, err)
		assert.Equal(t, "所見 2 件（BLOCKER 0・HIGH 0・MEDIUM 1・LOW 1・INFO 0）\n", string(s))
	})

	t.Run("HIGH が1件でもあれば errHigh で返し、SARIF と要約は書いておく", func(t *testing.T) {
		t.Parallel()
		pages, sarif, sum := setup(t)
		writePage(t, pages, "page-1.json", 1, 500, 2, rawIssue("a", "MAJOR", "MEDIUM"), rawIssue("b", "MINOR", "HIGH"))
		err := run([]string{"-pages", pages, "-sarif", sarif, "-summary", sum}, &bytes.Buffer{})
		require.ErrorIs(t, err, errHigh)
		assert.Contains(t, err.Error(), "1 件")
		assert.FileExists(t, sarif)
		s, rerr := os.ReadFile(sum)
		require.NoError(t, rerr)
		assert.Contains(t, string(s), "- [HIGH]")
	})

	t.Run("impacts が無い CRITICAL も HIGH として落とす", func(t *testing.T) {
		t.Parallel()
		pages, sarif, sum := setup(t)
		writePage(t, pages, "page-1.json", 1, 500, 1, rawIssue("a", "CRITICAL"))
		err := run([]string{"-pages", pages, "-sarif", sarif, "-summary", sum}, &bytes.Buffer{})
		require.ErrorIs(t, err, errHigh)
	})

	t.Run("頁が無ければ所見なしと読まず、何も書かない", func(t *testing.T) {
		t.Parallel()
		pages, sarif, sum := setup(t)
		err := run([]string{"-pages", pages, "-sarif", sarif, "-summary", sum}, &bytes.Buffer{})
		require.ErrorIs(t, err, errNoPages)
		assert.NoFileExists(t, sarif)
		assert.NoFileExists(t, sum)
	})

	t.Run("重大度を読めない所見があれば何も書かない", func(t *testing.T) {
		t.Parallel()
		pages, sarif, sum := setup(t)
		writePage(t, pages, "page-1.json", 1, 500, 1, rawIssue("a", "UNKNOWN"))
		err := run([]string{"-pages", pages, "-sarif", sarif, "-summary", sum}, &bytes.Buffer{})
		require.ErrorIs(t, err, errSeverity)
		assert.NoFileExists(t, sarif)
	})

	t.Run("SARIF を書けなければ誤り", func(t *testing.T) {
		t.Parallel()
		pages, _, sum := setup(t)
		writePage(t, pages, "page-1.json", 1, 500, 0)
		err := run([]string{"-pages", pages, "-sarif", filepath.Join(pages, "no", "out.sarif"), "-summary", sum}, &bytes.Buffer{})
		require.ErrorIs(t, err, errWrite)
	})

	t.Run("要約を書けなければ誤り", func(t *testing.T) {
		t.Parallel()
		pages, sarif, _ := setup(t)
		writePage(t, pages, "page-1.json", 1, 500, 0)
		err := run([]string{"-pages", pages, "-sarif", sarif, "-summary", filepath.Join(pages, "no", "s.md")}, &bytes.Buffer{})
		require.ErrorIs(t, err, errWrite)
	})

	for name, args := range map[string][]string{
		"引数が無ければ使い方の誤り":      {},
		"-sarif が無ければ使い方の誤り": {"-pages", "p", "-summary", "s"},
		"余分な引数は使い方の誤り":       {"-pages", "p", "-sarif", "x", "-summary", "s", "extra"},
		"知らない flag は使い方の誤り":  {"-bogus"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := run(args, &bytes.Buffer{})
			require.ErrorIs(t, err, errUsage)
		})
	}
}
