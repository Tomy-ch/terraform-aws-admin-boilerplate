package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/checksdecl"
	"scripts/lib/harden"
	"scripts/lib/lintreport"
)

// stepsSrc は、検査の workflow の job `a` の steps を並べた本文。最初の step は 7 行目。
func stepsSrc(steps string) string {
	return "on:\n  workflow_call:\njobs:\n  a:\n    runs-on: x\n    steps:\n" + steps
}

const (
	stepsBody    = "      - id: scan\n        run: make scan\n"
	stepsComment = "        uses: ./.github/actions/upsert-pr-comment\n"
	stepsSarif   = "        uses: github/codeql-action/upload-sarif@v4\n"
)

// stepsDecl は、部分 p を持つ required の検査 a、木の検査でない required の c、required でない n の宣言。
func stepsDecl() checksdecl.Decl {
	a := declCheck("a", "a.yaml", checksdecl.ScopeTree, true)
	a.Parts = []checksdecl.Part{{Name: "p"}}
	return checksdecl.Decl{Checks: []checksdecl.Check{a, declCheck("c", "c.yaml", checksdecl.ScopeChange, true), declCheck("n", "n.yaml", checksdecl.ScopeTree, false)}}
}

func stepFindingsOf(t *testing.T, file, src string) []lintreport.Finding {
	t.Helper()
	in := gateInput{decl: stepsDecl(), uploadActions: actionSet{uploads: map[string]bool{".github/actions/up": true}}}
	return checkStepFindings(in, map[string]wfDoc{file: parsed(t, "wf/"+file, src)}, nil)
}

func Test_checkStepFindings(t *testing.T) {
	t.Parallel()

	prOnly := stepsSrc("      - run: make scan\n        if: github.event_name == 'pull_request'\n")

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("required でない検査の step は見ない", func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, stepFindingsOf(t, "n.yaml", prOnly))
		})

		t.Run("宣言に無い workflow の step は見ない", func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, stepFindingsOf(t, "other.yaml", prOnly))
		})

		t.Run("読めなかった workflow は飛ばす", func(t *testing.T) {
			t.Parallel()
			in := gateInput{decl: stepsDecl()}
			assert.Empty(t, checkStepFindings(in, map[string]wfDoc{"a.yaml": parsed(t, "wf/a.yaml", prOnly)}, map[string]bool{"a.yaml": true}))
		})

		t.Run("部分を持つ検査の選びの job は見ない", func(t *testing.T) {
			t.Parallel()
			src := strings.Replace(prOnly, "  a:\n", "  select:\n", 1)
			assert.Empty(t, stepFindingsOf(t, "a.yaml", src))
		})

		t.Run("egress が生成した三つ組は見ない", func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, stepFindingsOf(t, "a.yaml", stepsSrc(stepsTriple()+stepsBody)))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("required の検査の本体を Pull Request に限ると、scope に依らずファイルと行を名指して違反", func(t *testing.T) {
			t.Parallel()
			for _, file := range []string{"a.yaml", "c.yaml"} {
				got := stepFindingsOf(t, file, stepsSrc(stepsBody+"      - run: make x\n        if: github.event_name == 'pull_request'\n"))
				require.Len(t, got, 1, messages(got))
				assert.Equal(t, "wf/"+file, got[0].File)
				assert.Equal(t, 10, got[0].Line)
				assert.Contains(t, got[0].Message, "job `a` の step の if: の項 `github.event_name == 'pull_request'` を、この step には置けません")
			}
		})

		t.Run("部分を持たない検査の job `select` は見る", func(t *testing.T) {
			t.Parallel()
			got := stepFindingsOf(t, "c.yaml", strings.Replace(prOnly, "  a:\n", "  select:\n", 1))
			require.Len(t, got, 2, messages(got))
			assert.Contains(t, got[0].Message, "job `select` の step の if: の項")
		})

		t.Run("別の検査の部分の選びの式は違反", func(t *testing.T) {
			t.Parallel()
			got := stepFindingsOf(t, "c.yaml", stepsSrc(stepsBody+"      - run: make x\n        if: "+checksdecl.PartSelection("a", "p")+"\n"))
			require.Len(t, got, 1, messages(got))
			assert.Contains(t, got[0].Message, "を、この step には置けません")
		})
	})
}

// stepsTriple は、egress が生成する三つ組の step。
func stepsTriple() string {
	return strings.Join(harden.Render("        uses: "+harden.Action+"@x", nil), "\n") + "\n"
}

func Test_checkSteps_job(t *testing.T) {
	t.Parallel()

	s := checkSteps{parts: map[string]bool{checksdecl.PartSelection("a", "p"): true}, uploads: map[string]bool{}, scanned: true}
	find := func(t *testing.T, src string) []lintreport.Finding {
		t.Helper()
		d := parsed(t, "wf/a.yaml", src)
		return s.job(d, d.jobs[0])
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for name, src := range map[string]string{
			"reusable workflow を呼ぶ job":     "on: workflow_call\njobs:\n  a:\n    uses: ./.github/workflows/b.yaml\n",
			"if: の無い本体":                     stepsSrc(stepsBody),
			"!cancelled() の本体":              stepsSrc("      - run: make scan\n        if: " + harden.Guard + " && !cancelled()\n"),
			"部分の本体":                         stepsSrc("      - run: make scan\n        if: ${{ !cancelled() && " + checksdecl.PartSelection("a", "p") + " }}\n"),
			"前の step の成功を求める step":          stepsSrc(stepsBody + "      - run: make x\n        if: steps.scan.outcome == 'success'\n"),
			"前の step の出力で落とすだけの step":       stepsSrc(stepsBody + "      - run: exit 1\n        if: always() && steps.scan.outputs.status != 'success'\n"),
			"Pull Request へ書く step":         stepsSrc(stepsBody + "      - if: always() && github.event_name == 'pull_request'\n        continue-on-error: true\n" + stepsComment),
			"線の検証の検査の SARIF を送る step は見ない":  stepsSrc(stepsBody + "      - if: hashFiles('a') != ''\n        continue-on-error: true\n" + stepsSarif),
			"!inputs.remove_samples で書かない":  stepsSrc(stepsBody + "      - if: always() && github.event_name == 'pull_request' && !inputs.remove_samples\n" + stepsComment), // remover:line
			"inputs.remove_samples で差分を当てる": stepsSrc("      - if: inputs.remove_samples\n        uses: ./.github/actions/apply-sample-removal\n" + stepsBody),              // remover:line
		} {
			t.Run(name+"なら違反0件", func(t *testing.T) {
				t.Parallel()
				got := find(t, src)
				assert.Empty(t, got, messages(got))
			})
		}
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		const noBody = "に、検査の本体になる step"
		for name, c := range map[string]struct {
			src  string
			line int
			want string
		}{
			"steps が並びでない":              {"on: workflow_call\njobs:\n  a:\n    steps: {}\n", 4, "の steps を step の並びとして読めません"},
			"steps が空":                  {"on: workflow_call\njobs:\n  a:\n    steps: []\n", 3, noBody},
			"run: を持つ step が無い":         {stepsSrc("      - uses: actions/checkout@v4\n"), 4, noBody},
			"run: を持つ step が集計だけ":       {stepsSrc("      - run: make judge\n        if: always()\n"), 4, noBody},
			"落とすだけの step しか無い":          {stepsSrc("      - id: s\n        uses: x/y@v1\n      - run: exit 1\n        if: steps.s.outputs.status != 'success'\n"), 4, noBody},
			"id の無い step を参照する":         {stepsSrc(stepsBody + "      - run: make x\n        if: steps.scam.outcome == 'success'\n"), 10, "`steps.scam.outcome == 'success'`"},
			"後ろの step を参照する":            {stepsSrc("      - run: make x\n        if: steps.scan.outcome == 'success'\n" + stepsBody), 8, "`steps.scan.outcome == 'success'`"},
			"起動で飛ぶ step の成功を求める":        {stepsSrc(stepsBody + "      - id: pr\n        if: github.event_name == 'pull_request'\n" + stepsComment + "      - run: make x\n        if: steps.pr.outcome == 'success'\n"), 13, "`steps.pr.outcome == 'success'`"},
			"三つ組の本体だけの成功を求める":           {stepsSrc(stepsTriple() + stepsBody + "      - run: make x\n        if: steps.harden-runner.outcome == 'success'\n"), 0, "`steps.harden-runner.outcome == 'success'`"},
			"本体に continue-on-error を足す": {stepsSrc(stepsBody + "      - run: make x\n        continue-on-error: true\n"), 10, "の step が continue-on-error を持っています"},
		} {
			t.Run(name+"と違反", func(t *testing.T) {
				t.Parallel()
				got := find(t, c.src)
				require.Len(t, got, 1, messages(got))
				assert.Equal(t, "wf/a.yaml", got[0].File)
				if c.line > 0 {
					assert.Equal(t, c.line, got[0].Line)
				}
				assert.Contains(t, got[0].Message, "job `a` ")
				assert.Contains(t, got[0].Message, c.want)
			})
		}

		t.Run("失敗を隠す step は、後ろの step が成功を求める先に数えない", func(t *testing.T) {
			t.Parallel()
			got := find(t, stepsSrc("      - run: make y\n      - id: s\n        continue-on-error: true\n        run: make z\n      - run: make x\n        if: steps.s.outcome == 'success'\n"))
			require.Len(t, got, 2, messages(got))
			assert.Contains(t, got[1].Message, "`steps.s.outcome == 'success'`")
		})
	})
}

func Test_checkSteps_step(t *testing.T) {
	t.Parallel()

	type result struct {
		runs, always bool
		lines        []int
		msgs         []string
	}
	step := func(t *testing.T, s checkSteps, src string) result {
		t.Helper()
		var r result
		r.runs, r.always = s.step(yamlNode(t, src), map[string]bool{"scan": true}, func(line int, format string, _ ...any) {
			r.lines = append(r.lines, line)
			r.msgs = append(r.msgs, format)
		})
		return r
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for name, c := range map[string]struct {
			src          string
			runs, always bool
		}{
			"if: が無い":         {"run: make x\n", true, false},
			"always() を持つ":    {"run: make x\nif: always()\n", true, true},
			"!cancelled() だけ": {"run: make x\nif: '!cancelled()'\n", true, false},
			"起動で飛ぶ":           {"uses: ./.github/actions/upsert-pr-comment\nif: always() && github.event_name == 'pull_request'\n", false, true},
			"失敗を隠してよい step は数えない": {"uses: ./.github/actions/upsert-pr-comment\ncontinue-on-error: true\n", false, false},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				got := step(t, checkSteps{}, c.src)
				assert.Empty(t, got.msgs)
				assert.Equal(t, c.runs, got.runs)
				assert.Equal(t, c.always, got.always)
			})
		}
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, cond := range map[string]string{
			"false":                "false",
			"式の false":             "${{ false }}",
			"空":                    "",
			"空の文字列":                "''",
			"起動のイベントで絞る":           "github.event_name == 'push'",
			"ref で絞る":              "always() && github.ref == 'refs/heads/x'",
			"括弧の外の ||":             "always() || github.event_name == 'pull_request'",
			"括弧の中の知らない式":           "(always() && github.event_name == 'pull_request')",
			"項が欠ける":                "always() &&",
			"スカラーでない":              "[always()]",
			"前の step の出力が success": "steps.scan.outputs.status == 'success'",
			"前の step の失敗":          "steps.scan.outcome == 'failure'",
			"failure()":            "failure()",
			"${{ }} の後ろに条件を足す":     "${{ always() }} && x",
			"hashFiles":            "hashFiles('a') != ''",
		} {
			t.Run("if: が"+name+"なら、if: の行に違反し、必ず走る step に数えない", func(t *testing.T) {
				t.Parallel()
				got := step(t, checkSteps{}, "run: make x\nif: "+cond+"\n")
				require.NotEmpty(t, got.msgs)
				assert.Equal(t, 2, got.lines[0])
				assert.False(t, got.runs)
			})
		}

		t.Run("線の検証が受け取らない検査では、SARIF を送る step の if: も見る", func(t *testing.T) {
			t.Parallel()
			const src = "uses: github/codeql-action/upload-sarif@v4\nif: github.event_name == 'push'\n"
			assert.Equal(t, []int{2}, step(t, checkSteps{}, src).lines)
			assert.Empty(t, step(t, checkSteps{scanned: true}, src).lines)
		})
	})
}

func Test_checkSteps_term(t *testing.T) {
	t.Parallel()

	const (
		plain   = "run: make x\n"
		fail    = "run: |\n  exit 1\n"
		comment = "uses: ./.github/actions/upsert-pr-comment\n"
	)
	part := checksdecl.PartSelection("a", "p")
	s := checkSteps{parts: map[string]bool{part: true}}
	for name, c := range map[string]struct {
		term, step string
		want       termKind
	}{
		"三つ組の成否":                    {harden.Guard, plain, termRuns},
		"always()":                  {"always()", plain, termRuns},
		"!cancelled()":              {"!cancelled()", plain, termRuns},
		"自身の部分の選び":                  {part, plain, termRuns},
		"宣言に無い部分の選び":                {checksdecl.PartSelection("a", "q"), plain, termUnknown},
		"必ず走る step の成功":             {"steps.scan.outcome == 'success'", plain, termRuns},
		"必ず走るとは限らない step の成功":       {"steps.other.outcome == 'success'", plain, termUnknown},
		"Pull Request へ書く step の起動": {prEvent, comment, termSkips},
		"ほかの step の起動":              {prEvent, plain, termUnknown},
		"落とすだけの step の出力":           {"steps.scan.outputs.status != 'success'", fail, termSkips},
		"落とすだけでない step の出力":         {"steps.scan.outputs.status != 'success'", plain, termUnknown},
		"落とすだけの step が、無い step の出力": {"steps.other.outputs.status != 'success'", fail, termUnknown},
		"落とすだけの step の、別の値との比較":     {"steps.scan.outputs.status != 'failure'", fail, termUnknown},
		"落とすだけの step の起動":           {prEvent, fail, termUnknown},
		// remover:begin
		"Pull Request へ書く step の入力": {"!inputs.remove_samples", comment, termSkips},
		"ほかの step の入力の否定":           {"!inputs.remove_samples", plain, termUnknown},
		"差分を当てる step の入力":           {"inputs.remove_samples", "uses: ./.github/actions/apply-sample-removal\n", termSkips},
		"ほかの step の入力":              {"inputs.remove_samples", plain, termUnknown},
		// remover:end
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, s.term(c.term, yamlNode(t, c.step), map[string]bool{"scan": true}))
		})
	}
}

func Test_failsOnly(t *testing.T) {
	t.Parallel()

	for src, want := range map[string]bool{
		"run: exit 1\n":           true,
		"run: |\n  exit 1\n":      true,
		"run: exit 0\n":           false,
		"run: make x && exit 1\n": false,
		"run: [exit 1]\n":         false,
		"uses: x/y@v1\n":          false,
	} {
		assert.Equal(t, want, failsOnly(yamlNode(t, src)), src)
	}
}

func Test_topLevelAnd(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("括弧と引用符の中を除いて && で分ける", func(t *testing.T) {
			t.Parallel()
			got, ok := topLevelAnd("(a && b) && c == 'x && y' && d")
			require.True(t, ok)
			assert.Equal(t, []string{"(a && b)", "c == 'x && y'", "d"}, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("括弧の外に || があれば偽", func(t *testing.T) {
			t.Parallel()
			_, ok := topLevelAnd("a || b && c")
			assert.False(t, ok)
		})
	})
}
