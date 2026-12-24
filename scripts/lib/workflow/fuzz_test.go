package workflow

import "testing"

// FuzzSplitJobs は、SplitJobs と、切り出した job ごとの StepsSpan・SplitSteps が panic せずに返ることを見る。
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
	f.Fuzz(func(_ *testing.T, source string) {
		for _, j := range SplitJobs(source).Jobs {
			StepsSpan(j)
			SplitSteps(j)
		}
	})
}
