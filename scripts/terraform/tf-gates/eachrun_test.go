package main

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/unitresult"
	"scripts/lib/xerrors"
)

// newTestRun は、targets の名前 rels を持ち、判定をすべて NotRun にした eachRun を返す。
func newTestRun(w *bytes.Buffer, detect []int, rels ...string) *eachRun {
	targets := make([]target, len(rels))
	statuses := make([]unitresult.Status, len(rels))
	for i, r := range rels {
		targets[i] = target{rel: r, path: "/b/" + r}
		statuses[i] = unitresult.NotRun
	}
	return &eachRun{name: "tf-x", targets: targets, w: w, detect: detect, results: make([]eachOutcome, len(rels)), statuses: statuses}
}

func Test_eachRun_abort(t *testing.T) {
	t.Parallel()

	t.Run("落ちたディレクトリが無ければ、打ち切った対象だけを添える", func(t *testing.T) {
		t.Parallel()
		r := newTestRun(&bytes.Buffer{}, nil, "a")
		err := r.abort(errTool, r.targets[0])
		require.ErrorIs(t, err, errTool)
		assert.Contains(t, err.Error(), "tf-x: /b/a で打ち切りました")
		assert.NotContains(t, err.Error(), "それまでに落ちたディレクトリ")
	})

	t.Run("落ちたディレクトリがあれば、文面に並べる", func(t *testing.T) {
		t.Parallel()
		r := newTestRun(&bytes.Buffer{}, nil, "a")
		r.failed = []string{"/b/x", "/b/y"}
		err := r.abort(errTool, r.targets[0])
		require.ErrorIs(t, err, errTool)
		assert.Contains(t, err.Error(), "tf-x: /b/a で打ち切りました（それまでに落ちたディレクトリ: /b/x /b/y）")
	})
}

func Test_eachRun_notDetected(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		detect []int
		code   int
		want   bool
	}{
		"0 は検出の指定によらず検出でないとしない":     {[]int{1}, 0, false},
		"検出の指定が無ければ 0 以外も検出でないとしない": {nil, 3, false},
		"指定した終了コードは検出":              {[]int{1, 2}, 2, false},
		"指定していない終了コードは検出でない":        {[]int{1}, 3, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, newTestRun(&bytes.Buffer{}, c.detect).notDetected(c.code))
		})
	}
}

func Test_eachRun_put(t *testing.T) {
	t.Parallel()

	t.Run("流せれば w へ書き、stop を呼ばない", func(t *testing.T) {
		t.Parallel()
		var w bytes.Buffer
		r := newTestRun(&w, nil, "a")
		stopped := 0
		r.put([]byte("x\n"), r.targets[0], func() { stopped++ })
		assert.Equal(t, "x\n", w.String())
		require.NoError(t, r.writeErr)
		assert.Equal(t, 0, stopped)
	})

	t.Run("流せなければ最初の誤りだけを errTool として残し、そのときだけ stop を呼ぶ", func(t *testing.T) {
		t.Parallel()
		r := newTestRun(&bytes.Buffer{}, nil, "a", "b")
		r.w = failOn("")
		stopped := 0
		r.put([]byte("x"), r.targets[0], func() { stopped++ })
		r.put([]byte("y"), r.targets[1], func() { stopped++ })
		require.ErrorIs(t, r.writeErr, errTool)
		assert.Contains(t, r.writeErr.Error(), "tf-x: /b/a の出力を流せません")
		assert.Equal(t, 1, stopped)
	})
}

func Test_eachRun_emit(t *testing.T) {
	t.Parallel()

	t.Run("終わった対象を targets の順に流し、終わっていない対象の手前で止まる", func(t *testing.T) {
		t.Parallel()
		var w bytes.Buffer
		r := newTestRun(&w, nil, "a", "b", "c")
		r.results[0].done = true
		r.results[0].out.WriteString("A\n")
		r.results[1].done, r.results[1].code = true, 1
		r.results[1].out.WriteString("B\n")
		r.results[2].out.WriteString("C\n")
		r.emit(func() {})
		assert.Equal(t, "A\nB\ntf-x: /b/b: exit status 1\n", w.String())
		assert.Equal(t, 2, r.next)
		assert.Equal(t, []string{"/b/b"}, r.failed)
		assert.Equal(t, []unitresult.Status{unitresult.Success, unitresult.Failure, unitresult.NotRun}, r.statuses)
	})

	t.Run("起動の失敗で打ち切り、その対象と後の対象を NotRun のまま残す", func(t *testing.T) {
		t.Parallel()
		r := newTestRun(&bytes.Buffer{}, nil, "a", "b")
		r.results[0].done, r.results[0].err = true, errTool
		r.results[1].done = true
		r.emit(func() {})
		require.ErrorIs(t, r.abortErr, errTool)
		assert.Equal(t, 2, r.next)
		assert.Equal(t, []unitresult.Status{unitresult.NotRun, unitresult.NotRun}, r.statuses)
	})

	t.Run("検出でない終了コードは errToolFailed で打ち切る", func(t *testing.T) {
		t.Parallel()
		r := newTestRun(&bytes.Buffer{}, []int{1}, "a")
		r.results[0].done, r.results[0].code = true, 3
		r.emit(func() {})
		require.ErrorIs(t, r.abortErr, errToolFailed)
		assert.Contains(t, r.abortErr.Error(), "exit status 3")
		assert.Equal(t, []unitresult.Status{unitresult.NotRun}, r.statuses)
	})
}

func Test_eachRun_finish(t *testing.T) {
	t.Parallel()

	t.Run("全部を走らせて落ちたものが無ければ nil で、何も書かない", func(t *testing.T) {
		t.Parallel()
		var w bytes.Buffer
		r := newTestRun(&w, nil, "a")
		r.next = 1
		require.NoError(t, r.finish(1))
		assert.Empty(t, w.String())
	})

	t.Run("打ち切りと出力の失敗は、合わせて返す", func(t *testing.T) {
		t.Parallel()
		r := newTestRun(&bytes.Buffer{}, nil, "a")
		r.abortErr, r.writeErr = errToolFailed, errTool
		err := r.finish(1)
		require.ErrorIs(t, err, errToolFailed)
		require.ErrorIs(t, err, errTool)
	})

	t.Run("結果を受けていない対象があれば errTool", func(t *testing.T) {
		t.Parallel()
		r := newTestRun(&bytes.Buffer{}, nil, "a", "b")
		r.next = 1
		err := r.finish(2)
		require.ErrorIs(t, err, errTool)
		assert.Contains(t, err.Error(), "tf-x: 2 件のうち 1 件しか結果を受けていません")
	})

	t.Run("落ちたディレクトリがあれば報告して errDirsFailed", func(t *testing.T) {
		t.Parallel()
		var w bytes.Buffer
		r := newTestRun(&w, nil, "a")
		r.next, r.failed = 1, []string{"/b/a"}
		require.ErrorIs(t, r.finish(1), errDirsFailed)
		assert.Equal(t, "❌ tf-x が落ちたディレクトリ: /b/a\n", w.String())
	})

	t.Run("落ちたディレクトリの報告を流せなければ errTool", func(t *testing.T) {
		t.Parallel()
		r := newTestRun(&bytes.Buffer{}, nil, "a")
		r.w = failOn("")
		r.next, r.failed = 1, []string{"/b/a"}
		err := r.finish(1)
		require.ErrorIs(t, err, errTool)
		require.NotErrorIs(t, err, errDirsFailed)
	})
}

func Test_splitByAliases(t *testing.T) {
	t.Parallel()

	t.Run("configuration_aliases を宣言しない対象と宣言する対象の添字に、targets の順で分ける", func(t *testing.T) {
		t.Parallel()
		base := tree(t, map[string]string{
			"a/versions.tf": aliasVersions, "b/main.tf": "", "c/versions.tf": aliasVersions, "d/main.tf": "",
		})
		var targets []target
		for _, d := range []string{"a", "b", "c", "d"} {
			targets = append(targets, target{rel: d, path: filepath.Join(base, d)})
		}
		plain, stubbed, err := splitByAliases(targets)
		require.NoError(t, err)
		assert.Equal(t, []int{1, 3}, plain)
		assert.Equal(t, []int{0, 2}, stubbed)
	})

	t.Run("前の起動の宣言が残っていれば errAliasStub", func(t *testing.T) {
		t.Parallel()
		base := tree(t, map[string]string{"a/" + aliasStubFile: ""})
		_, _, err := splitByAliases([]target{{rel: "a", path: filepath.Join(base, "a")}})
		require.ErrorIs(t, err, errAliasStub)
		assert.Contains(t, err.Error(), "既に在ります")
	})

	t.Run("configuration_aliases を読めなければ errAliasStub", func(t *testing.T) {
		t.Parallel()
		base := tree(t, map[string]string{"a/versions.tf": "terraform {\n"})
		_, _, err := splitByAliases([]target{{rel: "a", path: filepath.Join(base, "a")}})
		require.ErrorIs(t, err, errAliasStub)
		assert.Contains(t, err.Error(), "の configuration_aliases を読めません")
	})
}

func Test_validateBatch(t *testing.T) {
	t.Parallel()

	t.Run("indices の対象を走らせ、結果と走らせたことを添字で書き、すべて成り立てば true", func(t *testing.T) {
		t.Parallel()
		results := make([]validateResult, 3)
		ran := make([]bool, 3)
		one := func(i int) validateResult { return validateResult{code: i} }
		assert.True(t, validateBatch([]int{0, 2}, 2, one, results, ran))
		assert.Equal(t, []bool{true, false, true}, ran)
		assert.Equal(t, 2, results[2].code)
	})

	t.Run("成り立たない対象があれば、後を起動せずに false", func(t *testing.T) {
		t.Parallel()
		results := make([]validateResult, 3)
		ran := make([]bool, 3)
		one := func(i int) validateResult {
			if i == 1 {
				return validateResult{err: errTool}
			}
			return validateResult{}
		}
		assert.False(t, validateBatch([]int{0, 1, 2}, 1, one, results, ran))
		assert.Equal(t, []bool{true, true, false}, ran)
	})

	t.Run("indices が空なら何もせずに true", func(t *testing.T) {
		t.Parallel()
		assert.True(t, validateBatch(nil, 1, func(int) validateResult { return validateResult{err: errTool} }, nil, nil))
	})
}

func Test_checkValidateRan(t *testing.T) {
	t.Parallel()

	t.Run("すべて走らせて成り立てば nil", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, checkValidateRan(make([]validateResult, 2), []bool{true, true}))
	})

	t.Run("走らせた対象のうち添字の順で最初の誤りを返す", func(t *testing.T) {
		t.Parallel()
		first, second := xerrors.Wrap(errTool, "1"), xerrors.Wrap(errTool, "2")
		err := checkValidateRan([]validateResult{{}, {err: first}, {err: second}}, []bool{true, true, true})
		assert.Equal(t, first, err)
	})

	t.Run("走らせていない対象の誤りは見ず、走らせていない対象があれば errTool", func(t *testing.T) {
		t.Parallel()
		err := checkValidateRan([]validateResult{{}, {err: errAliasStub}}, []bool{true, false})
		require.ErrorIs(t, err, errTool)
		require.NotErrorIs(t, err, errAliasStub)
		assert.Contains(t, err.Error(), "validate: 2 件のうち 1 件しか起動していません")
	})
}
