package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/workflow"
)

// newSetLineRenderer は、src の行を読む [setLineRenderer] を作ります。
func newSetLineRenderer(src string, isApply bool, applyStart int) *setLineRenderer {
	return &setLineRenderer{lines: strings.Split(src, "\n"), b: setDecl, isApply: isApply, applyStart: applyStart}
}

// renderLine は、r の i 行目を、コメントを分けてから [setLineRenderer.line] で読みます。
func renderLine(r *setLineRenderer, i int) (int, error) {
	code, comment := workflow.StripComment(r.lines[i])
	return r.line(i, code, comment)
}

func Test_setLineRenderer_line(t *testing.T) {
	t.Parallel()

	t.Run("印の無い行はそのまま足し、次の行へ進む", func(t *testing.T) {
		t.Parallel()
		r := newSetLineRenderer("    runs-on: x # note", false, 0)
		next, err := renderLine(r, 0)
		require.NoError(t, err)
		assert.Equal(t, 1, next)
		assert.Equal(t, []string{"    runs-on: x # note"}, r.out)
		assert.Zero(t, r.marks)
	})

	t.Run("印の付いた if: の行を生成し直し、コメントを残す", func(t *testing.T) {
		t.Parallel()
		r := newSetLineRenderer("    if: ${{ contains(fromJSON('[\"x\"]'), github.base_ref) }} # branch-set: deploy", false, 0)
		next, err := renderLine(r, 0)
		require.NoError(t, err)
		assert.Equal(t, 1, next)
		assert.Equal(t, []string{"    if: ${{ contains(fromJSON('[\"admin\", \"prod\"]'), github.base_ref) }} # branch-set: deploy"}, r.out)
		assert.Equal(t, 1, r.marks)
	})

	t.Run("印の付いた branches の一覧を生成し直し、一覧の次の行へ進む", func(t *testing.T) {
		t.Parallel()
		r := newSetLineRenderer("    branches: # branch-set: deploy\n      - x\n  pull_request:", false, 0)
		next, err := renderLine(r, 0)
		require.NoError(t, err)
		assert.Equal(t, 2, next)
		assert.Equal(t, []string{"    branches: # branch-set: deploy", "      - 'admin'", "      - 'prod'"}, r.out)
		assert.Equal(t, 1, r.keys)
	})

	t.Run("コメントだけの行の印は印として読まない", func(t *testing.T) {
		t.Parallel()
		r := newSetLineRenderer("    # branch-set: deploy", true, 0)
		_, err := renderLine(r, 0)
		require.NoError(t, err)
		assert.Equal(t, []string{"    # branch-set: deploy"}, r.out)
	})

	for name, tc := range map[string]struct {
		src     string
		isApply bool
		want    string
	}{
		"apply の workflow の印":   {"    if: ${{ a }} # branch-set: deploy", true, "apply の workflow には印を置けません"},
		"branches か if: でない行の印": {"    runs-on: x # branch-set: deploy", false, "branches か if: の行にだけ"},
		"if: の行の生成できない印":        {"    if: ${{ a }} # branch-set: deploy", false, "1 行目"},
	} {
		t.Run(name+"は errBranchSet で失敗する", func(t *testing.T) {
			t.Parallel()
			_, err := renderLine(newSetLineRenderer(tc.src, tc.isApply, 0), 0)
			require.ErrorIs(t, err, errBranchSet)
			assert.ErrorContains(t, err, tc.want)
		})
	}
}

func Test_setLineRenderer_branchesKey(t *testing.T) {
	t.Parallel()

	t.Run("apply の workflow の on.push.branches のキーは、印が無くてもそのまま足す", func(t *testing.T) {
		t.Parallel()
		r := newSetLineRenderer("on:\n  push:\n    branches:\n      - main", true, 2)
		next, err := r.branchesKey(2, "    branches:", "")
		require.NoError(t, err)
		assert.Equal(t, 3, next)
		assert.Equal(t, []string{"    branches:"}, r.out)
		assert.Zero(t, r.marks)
	})

	t.Run("印のある一覧は、キーの行と生成した要素を足して数える", func(t *testing.T) {
		t.Parallel()
		r := newSetLineRenderer("    branches: # branch-set: deploy\n      - x", false, 0)
		next, err := r.branchesKey(0, "    branches: ", setDeploy)
		require.NoError(t, err)
		assert.Equal(t, 2, next)
		assert.Equal(t, []string{"    branches: # branch-set: deploy", "      - 'admin'", "      - 'prod'"}, r.out)
		assert.Equal(t, 1, r.marks)
	})

	t.Run("apply の位置でない印の無いキーは errBranchSet で失敗する", func(t *testing.T) {
		t.Parallel()
		r := newSetLineRenderer("    branches:\n      - main", true, 5)
		_, err := r.branchesKey(0, "    branches:", "")
		require.ErrorIs(t, err, errBranchSet)
	})

	t.Run("一覧を生成できなければ errBranchSet で失敗する", func(t *testing.T) {
		t.Parallel()
		r := newSetLineRenderer("    branches: # branch-set: deploy", false, 0)
		_, err := r.branchesKey(0, "    branches: ", setDeploy)
		require.ErrorIs(t, err, errBranchSet)
		assert.Empty(t, r.out)
	})
}

func Test_renderDeploySet(t *testing.T) {
	t.Parallel()

	t.Run("fromJSON の配列をデプロイブランチの名前で書き換える", func(t *testing.T) {
		t.Parallel()
		got, err := renderDeploySet(`if: ${{ contains(fromJSON('["x"]'), github.base_ref) }}`, setDecl)
		require.NoError(t, err)
		assert.Equal(t, `if: ${{ contains(fromJSON('["admin", "prod"]'), github.base_ref) }}`, got)
	})

	t.Run("項がちょうど1つでなければ errBranchSet で失敗する", func(t *testing.T) {
		t.Parallel()
		_, err := renderDeploySet(`if: ${{ github.base_ref == 'x' }}`, setDecl)
		require.ErrorIs(t, err, errBranchSet)
	})

	t.Run("デプロイブランチが無ければ errBranchSet で失敗する", func(t *testing.T) {
		t.Parallel()
		_, err := renderDeploySet(`if: ${{ contains(fromJSON('["x"]'), github.base_ref) }}`, branches{})
		require.ErrorIs(t, err, errBranchSet)
	})
}

func Test_renderLinesSet(t *testing.T) {
	t.Parallel()

	t.Run("startsWith の群を線の接頭辞で書き換える", func(t *testing.T) {
		t.Parallel()
		got, err := renderLinesSet(`if: ${{ (startsWith(github.head_ref, 'x/')) }}`, setDecl)
		require.NoError(t, err)
		assert.Equal(t, `if: ${{ (startsWith(github.head_ref, 'rel/') || startsWith(github.head_ref, 'hot/')) }}`, got)
	})

	for name, tc := range map[string]struct {
		code string
		b    branches
		want string
	}{
		"群が無い":         {`if: ${{ startsWith(github.head_ref, 'x/') }}`, setDecl, "ちょうど1つ"},
		"群が別の context": {`if: ${{ (startsWith(github.head_ref, 'a/') || startsWith(github.base_ref, 'b/')) }}`, setDecl, "別の context"},
		"接頭辞が0件":       {`if: ${{ (startsWith(github.head_ref, 'x/')) }}`, branches{}, "展開が0件"},
	} {
		t.Run(name+"なら errBranchSet で失敗する", func(t *testing.T) {
			t.Parallel()
			_, err := renderLinesSet(tc.code, tc.b)
			require.ErrorIs(t, err, errBranchSet)
			assert.ErrorContains(t, err, tc.want)
		})
	}
}

func Test_exprScanner_line(t *testing.T) {
	t.Parallel()

	t.Run("空の行は読まずに次の行へ進む", func(t *testing.T) {
		t.Parallel()
		s := &exprScanner{lines: []string{"  # c"}}
		next, err := s.line(0)
		require.NoError(t, err)
		assert.Equal(t, 1, next)
		assert.Equal(t, exprScanner{lines: []string{"  # c"}}, *s)
	})

	t.Run("if: でない行の式を読み、字面の件数を数える", func(t *testing.T) {
		t.Parallel()
		s := &exprScanner{lines: []string{"a: ${{ x }}"}}
		next, err := s.line(0)
		require.NoError(t, err)
		assert.Equal(t, 1, next)
		assert.Equal(t, []expression{{1, "${{ x }}"}}, s.out)
		assert.Equal(t, 1, s.opens)
		assert.Equal(t, 1, s.readOpens)
	})

	t.Run("if: の行は1つの式として読み、if: を数える", func(t *testing.T) {
		t.Parallel()
		s := &exprScanner{lines: []string{"    if: a == 'b'"}}
		next, err := s.line(0)
		require.NoError(t, err)
		assert.Equal(t, 1, next)
		assert.Equal(t, []expression{{1, "a == 'b'"}}, s.out)
		assert.Equal(t, 1, s.ifs)
		assert.Equal(t, 1, s.readIfs)
	})

	t.Run("明示的なキーの行は errExpression で失敗する", func(t *testing.T) {
		t.Parallel()
		s := &exprScanner{lines: []string{"    ? if"}}
		_, err := s.line(0)
		require.ErrorIs(t, err, errExpression)
	})
}

func Test_exprScanner_plainLine(t *testing.T) {
	t.Parallel()

	t.Run("ブロックスカラーの本文の式も読み、本文の次の行の位置を返す", func(t *testing.T) {
		t.Parallel()
		s := &exprScanner{lines: []string{"      - run: |", "          echo # ${{ y }}", "      - run: w"}}
		next, err := s.plainLine(0, "      - run: |", keyColumn("      - run: |"))
		require.NoError(t, err)
		assert.Equal(t, 2, next)
		assert.Equal(t, []expression{{2, "${{ y }}"}}, s.out)
		assert.Equal(t, 1, s.opens)
		assert.Equal(t, 1, s.readOpens)
	})

	t.Run("一重引用符の値は YAML の文字列として読む", func(t *testing.T) {
		t.Parallel()
		s := &exprScanner{lines: []string{"a: '${{ x }}'"}}
		next, err := s.plainLine(0, "a: '${{ x }}'", 0)
		require.NoError(t, err)
		assert.Equal(t, 1, next)
		assert.Equal(t, []expression{{1, "${{ x }}"}}, s.out)
	})

	t.Run("読めない一重引用符の値は errExpression で失敗する", func(t *testing.T) {
		t.Parallel()
		s := &exprScanner{lines: []string{"a: '${{ x }}' b"}}
		_, err := s.plainLine(0, "a: '${{ x }}' b", 0)
		require.ErrorIs(t, err, errExpression)
	})
}

func Test_exprScanner_ifValue(t *testing.T) {
	t.Parallel()

	t.Run("ブロックスカラーの if: は本文を1つの式として読む", func(t *testing.T) {
		t.Parallel()
		lines := []string{"    if: >-", "      ${{ b }}", "    run: x"}
		s := &exprScanner{lines: lines}
		next, err := s.ifValue(0, lines[0], "", ">-", 4)
		require.NoError(t, err)
		assert.Equal(t, 2, next)
		assert.Equal(t, []expression{{1, "      ${{ b }}"}}, s.out)
		assert.Equal(t, 1, s.opens)
		assert.Equal(t, 1, s.readOpens)
		assert.Equal(t, 1, s.readIfs)
	})

	t.Run("折り返した if: は続きの行と合わせて読む", func(t *testing.T) {
		t.Parallel()
		lines := []string{"    if: a &&", "      ${{ b }}", "    run: x"}
		s := &exprScanner{lines: lines}
		next, err := s.ifValue(0, lines[0], "", "a &&", 4)
		require.NoError(t, err)
		assert.Equal(t, 2, next)
		assert.Equal(t, []expression{{1, "a && ${{ b }}"}}, s.out)
		assert.Equal(t, 1, s.opens)
		assert.Equal(t, 1, s.readOpens)
	})

	t.Run("印の if: は生成した項を除く", func(t *testing.T) {
		t.Parallel()
		code := "    if: ${{ contains(fromJSON('[\"a\"]'), github.base_ref) || x }}"
		s := &exprScanner{lines: []string{code}}
		_, err := s.ifValue(0, code, " # branch-set: deploy", "${{ contains(fromJSON('[\"a\"]'), github.base_ref) || x }}", 4)
		require.NoError(t, err)
		assert.Equal(t, []expression{{1, "${{ true || x }}"}}, s.out)
	})

	t.Run("閉じない引用符の if: は errExpression で失敗する", func(t *testing.T) {
		t.Parallel()
		lines := []string{"    if: \"a &&", "      b", "    run: x"}
		s := &exprScanner{lines: lines}
		_, err := s.ifValue(0, lines[0], "", "\"a &&", 4)
		require.ErrorIs(t, err, errExpression)
	})
}
