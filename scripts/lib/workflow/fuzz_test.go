package workflow

import (
	"strings"
	"testing"
)

// FuzzSplitJobs は、SplitJobs と、切り出した job ごとの StepsSpan・SplitSteps が panic せずに返り、job と step の行が
// 入力の同じ番号の行のままであること、StepsSpan の範囲が job の行の中にあることを見る。
func FuzzSplitJobs(f *testing.F) {
	for _, s := range []string{
		"",
		"on: push\njobs:\n  a:\n    steps:\n      - run: x\n",
		"jobs:\n# c\n  b:\n    runs-on: x\n",
		"jobs: {}\n",
		"jobs:\n\ta:\n",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, source string) {
		lines := strings.Split(source, "\n")
		for _, j := range SplitJobs(source).Jobs {
			checkSameLines(t, "job", lines, j.Lines)
			if from, to, ok := StepsSpan(j); ok && (from < 0 || from > to || to > len(j.Lines)) {
				t.Fatalf("StepsSpan の範囲 [%d, %d) が job の行 %d 本の外です", from, to, len(j.Lines))
			}
			for _, st := range SplitSteps(j) {
				checkSameLines(t, "step", lines, st.Lines)
			}
		}
	})
}

// checkSameLines は、ls の各行が、入力 lines の同じ番号の行のままであることを見ます。
func checkSameLines(t *testing.T, what string, lines []string, ls []Line) {
	t.Helper()
	for _, l := range ls {
		if l.Number < 1 || l.Number > len(lines) || lines[l.Number-1] != l.Text {
			t.Fatalf("%s の行 %d %q が入力の行と違います", what, l.Number, l.Text)
		}
	}
}
