package main

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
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
		assert.NoFileExists(t, sum)
	})

	t.Run("前の要約が残っていれば誤りで返し、前の要約を変えず SARIF も残さない", func(t *testing.T) {
		t.Parallel()
		pages, sarif, sum := setup(t)
		require.NoError(t, os.WriteFile(sum, []byte("old"), 0o600))
		writePage(t, pages, "page-1.json", 1, 500, 0)
		err := run([]string{"-pages", pages, "-sarif", sarif, "-summary", sum}, &bytes.Buffer{})
		require.ErrorIs(t, err, errWrite)
		assert.NoFileExists(t, sarif)
		got, rerr := os.ReadFile(sum)
		require.NoError(t, rerr)
		assert.Equal(t, "old", string(got))
	})

	t.Run("前の SARIF が残っていれば誤り", func(t *testing.T) {
		t.Parallel()
		pages, sarif, sum := setup(t)
		require.NoError(t, os.WriteFile(sarif, []byte("old"), 0o600))
		writePage(t, pages, "page-1.json", 1, 500, 0)
		err := run([]string{"-pages", pages, "-sarif", sarif, "-summary", sum}, &bytes.Buffer{})
		require.ErrorIs(t, err, errWrite)
		assert.NoFileExists(t, sum)
	})

	t.Run("出力先の親がファイルなら、その理由を添えて誤りで返す", func(t *testing.T) {
		t.Parallel()
		pages, _, sum := setup(t)
		parent := filepath.Join(filepath.Dir(pages), "file")
		require.NoError(t, os.WriteFile(parent, nil, 0o600))
		writePage(t, pages, "page-1.json", 1, 500, 0)
		err := run([]string{"-pages", pages, "-sarif", filepath.Join(parent, "out.sarif"), "-summary", sum}, &bytes.Buffer{})
		require.ErrorIs(t, err, errWrite)
		assert.Contains(t, err.Error(), "not a directory")
	})

	t.Run("API の issueStatus を読み、FIXED の HIGH だけなら成功する", func(t *testing.T) {
		t.Parallel()
		pages, sarif, sum := setup(t)
		writePage(t, pages, "page-1.json", 1, 500, 1, withStatus(rawIssue("a", "CRITICAL", "HIGH"), "FIXED"))
		require.NoError(t, run([]string{"-pages", pages, "-sarif", sarif, "-summary", sum}, &bytes.Buffer{}))
	})

	t.Run("画面で受け入れた HIGH と知らないステータスの HIGH は数えて落とす", func(t *testing.T) {
		t.Parallel()
		pages, sarif, sum := setup(t)
		writePage(t, pages, "page-1.json", 1, 500, 4,
			withStatus(rawIssue("a", "CRITICAL", "HIGH"), "FIXED"),
			withStatus(rawIssue("b", "CRITICAL", "HIGH"), "ACCEPTED"),
			withStatus(rawIssue("c", "CRITICAL", "HIGH"), "FALSE_POSITIVE"),
			withStatus(rawIssue("d", "CRITICAL", "HIGH"), "SOMETHING_NEW"))
		err := run([]string{"-pages", pages, "-sarif", sarif, "-summary", sum}, &bytes.Buffer{})
		require.ErrorIs(t, err, errHigh)
		assert.Contains(t, err.Error(), "3 件")
	})

	t.Run("出力先が空のディレクトリでも誤りで、ディレクトリを残す", func(t *testing.T) {
		t.Parallel()
		pages, sarif, sum := setup(t)
		require.NoError(t, os.Mkdir(sarif, 0o700))
		writePage(t, pages, "page-1.json", 1, 500, 0)
		err := run([]string{"-pages", pages, "-sarif", sarif, "-summary", sum}, &bytes.Buffer{})
		require.ErrorIs(t, err, errWrite)
		assert.DirExists(t, sarif)
	})

	t.Run("頁の paging が食い違えば何も書かない", func(t *testing.T) {
		t.Parallel()
		pages, sarif, sum := setup(t)
		writePage(t, pages, "page-1.json", 1, 500, 2, rawIssue("a", "MAJOR"))
		err := run([]string{"-pages", pages, "-sarif", sarif, "-summary", sum}, &bytes.Buffer{})
		require.ErrorIs(t, err, errPaging)
		assert.NoFileExists(t, sarif)
		assert.NoFileExists(t, sum)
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
		assert.NoFileExists(t, sarif)
	})

	for name, args := range map[string][]string{
		"引数が無ければ使い方の誤り":        {},
		"-sarif が無ければ使い方の誤り":   {"-pages", "p", "-summary", "s"},
		"-pages が無ければ使い方の誤り":   {"-sarif", "x", "-summary", "s"},
		"-summary が無ければ使い方の誤り": {"-pages", "p", "-sarif", "x"},
		"余分な引数は使い方の誤り":         {"-pages", "p", "-sarif", "x", "-summary", "s", "extra"},
		"知らない flag は使い方の誤り":    {"-bogus"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := run(args, &bytes.Buffer{})
			require.ErrorIs(t, err, errUsage)
		})
	}
}

func Test_exitCode(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		err  error
		want int
	}{
		"誤りが無ければ0":       {nil, 0},
		"errHigh は1":     {errHigh, 1},
		"包んだ errHigh も1": {xerrors.Wrapf(errHigh, "%d 件", 3), 1},
		"ほかの誤りは2":        {errPaging, 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, exitCode(c.err))
		})
	}
}

func Test_writeOutputs(t *testing.T) {
	t.Parallel()

	t.Run("SARIF と要約を書く", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		sarif, sum := filepath.Join(dir, "a.sarif"), filepath.Join(dir, "s.md")
		require.NoError(t, writeOutputs(sarif, []byte("{}"), sum, "要約"))
		got, err := os.ReadFile(sum)
		require.NoError(t, err)
		assert.Equal(t, "要約", string(got))
		assert.FileExists(t, sarif)
	})

	t.Run("要約を書けなければ、先に書いた SARIF も消す", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		sarif := filepath.Join(dir, "a.sarif")
		err := writeOutputs(sarif, []byte("{}"), filepath.Join(dir, "no", "s.md"), "要約")
		require.ErrorIs(t, err, errWrite)
		assert.NoFileExists(t, sarif)
	})

	t.Run("要約が既にあれば、自分の作った SARIF だけを消し、既にある要約は残す", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		sarif, sum := filepath.Join(dir, "a.sarif"), filepath.Join(dir, "s.md")
		require.NoError(t, os.WriteFile(sum, []byte("先の要約"), 0o600))
		err := writeOutputs(sarif, []byte("{}"), sum, "要約")
		require.ErrorIs(t, err, errWrite)
		assert.NoFileExists(t, sarif)
		got, rerr := os.ReadFile(sum)
		require.NoError(t, rerr)
		assert.Equal(t, "先の要約", string(got))
	})

	t.Run("SARIF が既にあれば上書きせず、要約も書かない", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		sarif, sum := filepath.Join(dir, "a.sarif"), filepath.Join(dir, "s.md")
		require.NoError(t, os.WriteFile(sarif, []byte("先"), 0o600))
		err := writeOutputs(sarif, []byte("{}"), sum, "要約")
		require.ErrorIs(t, err, errWrite)
		got, rerr := os.ReadFile(sarif)
		require.NoError(t, rerr)
		assert.Equal(t, "先", string(got))
		assert.NoFileExists(t, sum)
	})

	t.Run("SARIF を書けなければ要約を書かない", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		sum := filepath.Join(dir, "s.md")
		err := writeOutputs(filepath.Join(dir, "no", "a.sarif"), []byte("{}"), sum, "要約")
		require.ErrorIs(t, err, errWrite)
		assert.NoFileExists(t, sum)
	})
}

// failingWriter は書き込みで失敗するファイルです。作るところまでは本物で行います。
type failingWriter struct{ f *os.File }

func (w failingWriter) Write([]byte) (int, error) { return 0, errors.New("書けない") }
func (w failingWriter) Close() error              { return w.f.Close() }

func Test_writeOutputsWith(t *testing.T) {
	t.Parallel()

	t.Run("作った要約に書けなければ、SARIF と書きかけの要約の両方を消す", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		sarif, sum := filepath.Join(dir, "a.sarif"), filepath.Join(dir, "s.md")
		create := func(p string) (io.WriteCloser, error) {
			f, err := createExcl(p)
			if err != nil || p != sum {
				return f, err
			}

			return failingWriter{f: f.(*os.File)}, nil
		}
		err := writeOutputsWith(create, sarif, []byte("{}"), sum, "要約")
		require.ErrorIs(t, err, errWrite)
		assert.NoFileExists(t, sarif)
		assert.NoFileExists(t, sum)
	})
}

func Test_createFile(t *testing.T) {
	t.Parallel()

	t.Run("作って書き、作ったパスを足す", func(t *testing.T) {
		t.Parallel()
		p := filepath.Join(t.TempDir(), "a")
		var created []string
		require.NoError(t, createFile(createExcl, p, []byte("x"), &created))
		assert.Equal(t, []string{p}, created)
	})

	t.Run("作れなければ足さない", func(t *testing.T) {
		t.Parallel()
		var created []string
		require.Error(t, createFile(createExcl, filepath.Join(t.TempDir(), "no", "a"), nil, &created))
		assert.Empty(t, created)
	})
}

func Test_createExcl(t *testing.T) {
	t.Parallel()

	t.Run("既にあるパスは作らない", func(t *testing.T) {
		t.Parallel()
		p := filepath.Join(t.TempDir(), "a")
		require.NoError(t, os.WriteFile(p, []byte("先"), 0o600))
		_, err := createExcl(p)
		require.ErrorIs(t, err, fs.ErrExist)
	})
}
