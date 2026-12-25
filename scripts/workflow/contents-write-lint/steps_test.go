package main

import (
	"fmt"
	"strings"
	"testing"

	"scripts/lib/lintreport"
	"scripts/lib/workflow"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// formatFinding は、書式をそのまま Message に置く違反を作ります。
func formatFinding(line int, format string, _ ...any) lintreport.Finding {
	return lintreport.Finding{Line: line, Message: format}
}

// expandFinding は、書式を展開した Message の違反を作ります。
func expandFinding(line int, format string, args ...any) lintreport.Finding {
	return lintreport.Finding{Line: line, Message: fmt.Sprintf(format, args...)}
}

// lineAt は、行番号 n の text の行を作ります。
func lineAt(n int, text string) workflow.Line {
	return workflow.Line{Number: n, Text: text}
}

func Test_writeAllFindings(t *testing.T) {
	t.Parallel()

	t.Run("write-all の行を行番号つきで落とし、コメントの行は見ない", func(t *testing.T) {
		t.Parallel()
		f := writeAllFindings("a.yaml", "name: x\npermissions: write-all\n# permissions: write-all\n")
		require.Len(t, f, 1)
		assert.Equal(t, 2, f[0].Line)
		assert.Contains(t, f[0].Message, "write-all")
	})
	t.Run("write-all が無ければ違反が無い", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, writeAllFindings("a.yaml", goodWorkflow))
	})
}

func Test_preambleWriteFindings(t *testing.T) {
	t.Parallel()

	t.Run("workflow 全体の permissions の write ごとに落とす", func(t *testing.T) {
		t.Parallel()
		split := workflow.SplitJobs("permissions:\n  contents: write\n  actions: write\n  checks: read\njobs:\n")
		f := preambleWriteFindings("a.yaml", split.Preamble)
		require.Len(t, f, 2)
		assert.Equal(t, 1, f[0].Line)
		assert.Contains(t, f[0].Message, "contents: write")
		assert.Contains(t, f[1].Message, "actions: write")
	})
	t.Run("read だけなら違反が無い", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, preambleWriteFindings("a.yaml", workflow.SplitJobs(goodWorkflow).Preamble))
	})
	t.Run("permissions が無ければ違反が無い", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, preambleWriteFindings("a.yaml", workflow.SplitJobs("name: x\njobs:\n").Preamble))
	})
}

func Test_checkStep(t *testing.T) {
	t.Parallel()

	steps := func(src string) []workflow.Step {
		return workflow.SplitSteps(workflow.SplitJobs(src).Jobs[1])
	}
	t.Run("形どおりの push の step は違反が無く、run: を1つ数える", func(t *testing.T) {
		t.Parallel()
		s := steps(goodWorkflow)
		f, n := checkStep(s[len(s)-1], map[int]bool{}, formatFinding)
		assert.Empty(t, f)
		assert.Equal(t, 1, n)
	})
	t.Run("checkout が資格情報を残せば step の行で落とす", func(t *testing.T) {
		t.Parallel()
		s := steps(strings.Replace(goodWorkflow, "          persist-credentials: false\n", "", 1))
		f, n := checkStep(s[1], map[int]bool{}, formatFinding)
		require.Len(t, f, 1)
		assert.Equal(t, s[1].Number, f[0].Line)
		assert.Contains(t, f[0].Message, "persist-credentials: false")
		assert.Zero(t, n)
	})
	t.Run("違反を行の順に返す", func(t *testing.T) {
		t.Parallel()
		src := strings.Replace(goodWorkflow, "          GH_TOKEN: ${{ github.token }}\n", "          X: y\n", 1)
		src = strings.Replace(src, "        run: make ci-revert-push RUNNER_MODE=host\n", "        if: always()\n        run: git push\n", 1)
		s := steps(src)
		f, n := checkStep(s[len(s)-1], map[int]bool{}, formatFinding)
		require.Len(t, f, 3)
		assert.Contains(t, f[0].Message, "step の env: に %s")
		assert.Contains(t, f[1].Message, "step に %s:")
		assert.Contains(t, f[2].Message, "make ci-revert-push RUNNER_MODE=host だけ")
		assert.Equal(t, 1, n)
	})
	t.Run("生成した行の run: は数えない", func(t *testing.T) {
		t.Parallel()
		s := steps(goodWorkflow)
		last := s[len(s)-1]
		generated := map[int]bool{}
		for _, l := range last.Lines {
			generated[l.Number] = true
		}
		_, n := checkStep(last, generated, formatFinding)
		assert.Zero(t, n)
	})
}

func Test_hidesFindings(t *testing.T) {
	t.Parallel()

	t.Run("step の if: を落とす", func(t *testing.T) {
		t.Parallel()
		f := hidesFindings(lineAt(3, "        if: always()"), map[int]bool{}, expandFinding)
		require.Len(t, f, 1)
		assert.Equal(t, 3, f[0].Line)
		assert.Contains(t, f[0].Message, "if:")
	})
	t.Run("生成した行は落とさない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, hidesFindings(lineAt(3, "        if: always()"), map[int]bool{3: true}, expandFinding))
	})
	t.Run("ほかのキーは落とさない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, hidesFindings(lineAt(3, "        name: x"), map[int]bool{}, expandFinding))
	})
}

func Test_usesFindings(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		text     string
		finding  bool
		checkout bool
	}{
		"checkout は違反が無く、checkout と読む":  {"        uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1", false, true},
		"bullfrog は違反が無く、checkout ではない": {"        uses: bullfrogsec/bullfrog@7dee337d4575320b6d8cbe9a56d48d2fb765963a", false, false},
		"許可の外の action は落とす":             {"        uses: actions/cache@0123456789abcdef0123456789abcdef01234567", true, false},
		"step の形で読めない uses: は落とす":       {"          uses: actions/checkout@v7", true, false},
		"uses: でない行は何もしない":              {"        name: x", false, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, checkout := usesFindings(lineAt(1, c.text), formatFinding)
			if c.finding {
				require.Len(t, f, 1)
				assert.Contains(t, f[0].Message, "uses: は")
			} else {
				assert.Empty(t, f)
			}
			assert.Equal(t, c.checkout, checkout)
		})
	}
}

func Test_runFindings(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		text      string
		generated map[int]bool
		finding   bool
		ran       bool
	}{
		"push の入口は違反が無く、run: と数える": {"        run: make ci-revert-push RUNNER_MODE=host", nil, false, true},
		"別のコマンドは落とし、run: と数える":     {"        run: git push", nil, true, true},
		"生成した行は数えない":               {"        run: git push", map[int]bool{1: true}, false, false},
		"run: でない行は数えない":           {"        name: x", nil, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, ran := runFindings(lineAt(1, c.text), c.generated, formatFinding)
			if c.finding {
				require.Len(t, f, 1)
				assert.Contains(t, f[0].Message, "make ci-revert-push RUNNER_MODE=host だけ")
			} else {
				assert.Empty(t, f)
			}
			assert.Equal(t, c.ran, ran)
		})
	}
}

func Test_envFindings(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		text    string
		inEnv   bool
		want    string
		nextEnv bool
	}{
		"env: の行で block に入る":            {"        env:", false, "", true},
		"1行の env: は落として block に入る":      {"        env: { A: b }", false, "1行に1つずつ", true},
		"block の中の許可した名前は違反が無い":         {"          GH_TOKEN: x", true, "", true},
		"block の中の許可の外の名前は落とす":          {"          X: y", true, "X を置かないでください", true},
		"block の中で名前でない行が来れば block を出る": {"        run: x", true, "", false},
		"block の外では名前の形の行も見ない":          {"          X: y", false, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, next := envFindings(lineAt(1, c.text), c.inEnv, expandFinding)
			if c.want == "" {
				assert.Empty(t, f)
			} else {
				require.Len(t, f, 1)
				assert.Contains(t, f[0].Message, c.want)
			}
			assert.Equal(t, c.nextEnv, next)
		})
	}
}

func Test_countRunMentions(t *testing.T) {
	t.Parallel()

	t.Run("コメントと生成した行を除いた run: の行を数える", func(t *testing.T) {
		t.Parallel()
		job := workflow.SplitJobs("jobs:\n  a:\n    steps:\n      - run: a\n      # run: b\n      - with: { run: c }\n      - run: d\n").Jobs[0]
		generated := map[int]bool{}
		for _, l := range job.Lines {
			if strings.Contains(l.Text, "run: d") {
				generated[l.Number] = true
			}
		}
		assert.Equal(t, 2, countRunMentions(job, generated))
	})
}

func Test_blockTriggers(t *testing.T) {
	t.Parallel()

	t.Run("コメントと空行を越え、字下げの外で止まる", func(t *testing.T) {
		t.Parallel()
		lines := []workflow.Line{lineAt(1, "  push:"), lineAt(2, "    branches: [x]"), lineAt(3, "  # c"), lineAt(4, ""),
			lineAt(5, "  workflow_dispatch:"), lineAt(6, "name: y"), lineAt(7, "  schedule:")}
		assert.Equal(t, []string{"push", "workflow_dispatch"}, blockTriggers(lines))
	})
	t.Run("行が無ければ空", func(t *testing.T) {
		t.Parallel()
		assert.Nil(t, blockTriggers(nil))
	})
}

func Test_flowNeeds(t *testing.T) {
	t.Parallel()

	for v, want := range map[string][]string{
		"[x, \"y\"]": {"x", "y"},
		"x":          {"x"},
		"[x, , 'y']": {"x", "y"},
		"[]":         nil,
	} {
		t.Run(v+" を読む", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, flowNeeds(v))
		})
	}
}

func Test_blockNeeds(t *testing.T) {
	t.Parallel()

	t.Run("コメントと空行を越え、項目でない行で止まる", func(t *testing.T) {
		t.Parallel()
		lines := []workflow.Line{lineAt(1, "      - x"), lineAt(2, "      # c"), lineAt(3, ""), lineAt(4, "      - 'y'"), lineAt(5, "    runs-on: u"), lineAt(6, "      - z")}
		assert.Equal(t, []string{"x", "y"}, blockNeeds(lines))
	})
	t.Run("job の名前として読めない項目も数える", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"${{ y }}"}, blockNeeds([]workflow.Line{lineAt(1, "      - ${{ y }}")}))
	})
}
