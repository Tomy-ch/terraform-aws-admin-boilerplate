package main

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_readResults(t *testing.T) {
	t.Parallel()

	t.Run("各行の JSON を読み、空でない stderr を引用する", func(t *testing.T) {
		t.Parallel()
		d := t.TempDir()
		js := writeFile(t, d, "1.json", cleanJSON)
		se := writeFile(t, d, "1.err", "oops\n")
		var out bytes.Buffer
		got, err := readResults([]manifestEntry{{dir: "m", json: js, stderr: se}}, &out)
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, "m", got[0].dir)
		assert.True(t, got[0].valid)
		assert.Equal(t, "m の validate の stderr:\n  │ oops\n", out.String())
	})

	t.Run("stderr を読めなくても、そう書いて判定を続ける", func(t *testing.T) {
		t.Parallel()
		d := t.TempDir()
		js := writeFile(t, d, "1.json", cleanJSON)
		var out bytes.Buffer
		got, err := readResults([]manifestEntry{{dir: "m", json: js, stderr: filepath.Join(d, "none.err")}}, &out)
		require.NoError(t, err)
		assert.Len(t, got, 1)
		assert.Contains(t, out.String(), "m の validate の stderr を読めません（判定は JSON で続けます）")
	})

	t.Run("JSON を読めなければ errUnreadable", func(t *testing.T) {
		t.Parallel()
		d := t.TempDir()
		_, err := readResults([]manifestEntry{{dir: "m", json: filepath.Join(d, "none.json"), stderr: filepath.Join(d, "none.err")}}, &bytes.Buffer{})
		require.ErrorIs(t, err, errUnreadable)
	})

	t.Run("JSON が想定の形でなければ、parseResult の誤りを返す", func(t *testing.T) {
		t.Parallel()
		d := t.TempDir()
		js := writeFile(t, d, "1.json", "{}")
		_, err := readResults([]manifestEntry{{dir: "m", json: js, stderr: writeFile(t, d, "1.err", "")}}, &bytes.Buffer{})
		require.ErrorIs(t, err, errMalformed)
	})
}

func Test_reportFindings(t *testing.T) {
	t.Parallel()

	t.Run("落ちたディレクトリのエラー、抑止されない警告、件数の合わない宣言の順に書き、落ちたディレクトリを返す", func(t *testing.T) {
		t.Parallel()
		results := []dirResult{
			{dir: "ok", valid: true},
			{dir: "ng", errors: []diagnostic{{Summary: "bad", Detail: "why"}}},
		}
		remaining := []warning{{path: "a.tf", line: 1, column: 2, summary: "w", block: "b", detail: "d", dirs: []string{"x", "y"}}}
		mismatches := []ignoreMismatch{{entry: ignoreEntry{Summary: "s", Path: "p", Occurrences: 2}, matched: 1}}
		var out bytes.Buffer
		got := reportFindings(&out, results, remaining, mismatches, "ig.yaml")
		assert.Equal(t, []string{"ng"}, got)
		assert.Equal(t,
			"ng（位置なし）: bad\n  │ why\n"+
				"a.tf:1:2: [warning] w（b）\n  │ d\n  現れたディレクトリ: x y\n"+
				"抑止の宣言 ig.yaml の \"s\"（p）: 当たった警告 1 件、宣言 2 件\n",
			out.String())
	})

	t.Run("何も無ければ何も書かず、落ちたディレクトリも無い", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		assert.Empty(t, reportFindings(&out, []dirResult{{dir: "ok", valid: true}}, nil, nil, "ig.yaml"))
		assert.Empty(t, out.String())
	})
}

func Test_summarizeProblems(t *testing.T) {
	t.Parallel()

	t.Run("問題が無ければ何も書かずに nil", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		require.NoError(t, summarizeProblems(&out, nil, 0, 0, "ig.yaml"))
		assert.Empty(t, out.String())
	})

	t.Run("在る問題を1行ずつ書き、並べた errFailed を返す", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		err := summarizeProblems(&out, []string{"a", "b"}, 3, 1, "ig.yaml")
		require.ErrorIs(t, err, errFailed)
		assert.Contains(t, err.Error(), "エラーのあるディレクトリ 2 件、警告 3 件、件数の合わない抑止 1 件")
		assert.Equal(t,
			"❌ tf-validate が落ちたディレクトリ: a b\n"+
				"❌ tf-validate: 抑止されない警告が 3 件あります（抑止は ig.yaml。ADR-0501 決定13）\n"+
				"❌ tf-validate: 件数の合わない抑止の宣言が 1 件あります\n",
			out.String())
	})

	t.Run("警告だけなら警告だけを並べる", func(t *testing.T) {
		t.Parallel()
		err := summarizeProblems(&bytes.Buffer{}, nil, 1, 0, "ig.yaml")
		require.ErrorIs(t, err, errFailed)
		assert.NotContains(t, err.Error(), "ディレクトリ")
		assert.Contains(t, err.Error(), "警告 1 件")
	})
}

func Test_warnedDirs(t *testing.T) {
	t.Parallel()

	matched := warning{path: "p", summary: "s", block: "b", detail: "d", dirs: []string{"m1", "m2"}}
	other := warning{path: "q", summary: "s", block: "b", detail: "d", dirs: []string{"o"}}
	mismatch := ignoreMismatch{entry: ignoreEntry{Summary: "s", Path: "p", Block: "b", Detail: "d"}}

	t.Run("抑止されない警告と、件数の合わない宣言に当たった警告のディレクトリを集める", func(t *testing.T) {
		t.Parallel()
		got := warnedDirs([]warning{{dirs: []string{"r"}}}, []warning{matched, other}, []ignoreMismatch{mismatch})
		assert.Equal(t, map[string]bool{"r": true, "m1": true, "m2": true}, got)
	})

	t.Run("件数の合わない宣言が無ければ、抑止された警告のディレクトリは集めない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, warnedDirs(nil, []warning{matched, other}, nil))
	})
}
