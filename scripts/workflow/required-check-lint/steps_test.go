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

// stepsSrc の最初の step は 7 行目。
func stepsSrc(steps string) string {
	return "on:\n  workflow_call:\njobs:\n  a:\n    runs-on: x\n    steps:\n" + steps
}

const (
	stepsBody    = "      - id: scan\n        run: make scan\n"
	stepsComment = "        uses: ./.github/actions/upsert-pr-comment\n"
	stepsSarif   = "        uses: github/codeql-action/upload-sarif@v4\n"
)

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

		t.Run("reusable workflow を呼ぶ job は、required の検査の workflow なら違反0件、required でない検査の workflow なら違反", func(t *testing.T) {
			t.Parallel()
			call := func(name string) string {
				return "on: workflow_call\njobs:\n  x:\n    uses: ./.github/workflows/" + name + "\n"
			}
			assert.Empty(t, stepFindingsOf(t, "c.yaml", call("a.yaml")))
			got := stepFindingsOf(t, "c.yaml", call("n.yaml"))
			require.Len(t, got, 1, messages(got))
			assert.Contains(t, got[0].Message, "required の検査でない reusable workflow `./.github/workflows/n.yaml`")
		})

		t.Run("結果を書く job は形で見て、検査の step の規則では見ない。ほかの job の権限も見る", func(t *testing.T) {
			t.Parallel()
			src := stepsSrc(stepsBody) + commentSrc("a")
			got := stepFindingsOf(t, "a.yaml", src)
			assert.Empty(t, got, messages(got))
			got = stepFindingsOf(t, "a.yaml", strings.Replace(src, "    runs-on: x\n", "    runs-on: x\n    permissions:\n      pull-requests: write\n", 1))
			require.Len(t, got, 1, messages(got))
			assert.Contains(t, got[0].Message, "job `a` が `pull-requests: write` を持っています")
			got = stepFindingsOf(t, "a.yaml", src+"      - run: make x\n        if: github.actor == 'x'\n")
			require.Len(t, got, 2, messages(got))
			assert.Contains(t, got[0].Message, "に、結果を取って書くほかの step があります")
			assert.Contains(t, got[1].Message, "項 `github.actor == 'x'` を置けません")
		})

		t.Run("required でない検査でも、Pull Request へ書く権限と step は違反", func(t *testing.T) {
			t.Parallel()
			src := strings.Replace(stepsSrc("      - if: failure()\n"+stepsComment), "    runs-on: x\n", "    runs-on: x\n    permissions:\n      pull-requests: write\n", 1)
			got := stepFindingsOf(t, "n.yaml", src)
			require.Len(t, got, 2, messages(got))
			assert.Contains(t, got[0].Message, "job `a` が `pull-requests: write` を持っています")
			assert.Contains(t, got[1].Message, "job `a` の step が Pull Request へ書きます")
		})

		t.Run("required でない検査でも、結果を書く job の形と step の if: を見る", func(t *testing.T) {
			t.Parallel()
			got := stepFindingsOf(t, "n.yaml", stepsSrc(stepsBody)+commentSrc("a")+"      - run: make x\n        if: github.actor == 'x'\n")
			require.Len(t, got, 2, messages(got))
			assert.Contains(t, got[0].Message, "に、結果を取って書くほかの step があります")
			assert.Contains(t, got[1].Message, "項 `github.actor == 'x'` を置けません")
		})

		t.Run("required の検査の、Pull Request へ書く step は、step の規則でも見る", func(t *testing.T) {
			t.Parallel()
			got := stepFindingsOf(t, "a.yaml", stepsSrc(stepsBody+"      - if: github.event_name == 'pull_request'\n        continue-on-error: true\n"+stepsComment))
			require.Len(t, got, 3, messages(got))
			assert.Contains(t, got[0].Message, "の step が Pull Request へ書きます")
			assert.Contains(t, got[1].Message, "の step が continue-on-error を持っています")
			assert.Contains(t, got[2].Message, "の項 `github.event_name == 'pull_request'`")
		})

		t.Run("書き込みの権限を渡してよい先は、木に在る workflow でなく、宣言の検査の workflow", func(t *testing.T) {
			t.Parallel()
			find := func(callee string) []lintreport.Finding {
				return checkStepFindings(gateInput{decl: stepsDecl()}, map[string]wfDoc{
					"n.yaml": parsed(t, "wf/n.yaml", "on: workflow_call\njobs:\n  a:\n    uses: ./.github/workflows/"+callee+"\n    permissions:\n      pull-requests: write\n"),
					callee:   parsed(t, "wf/"+callee, stepsSrc(stepsBody)),
				}, nil)
			}
			got := find("c.yaml")
			assert.Empty(t, got, messages(got))
			got = find("x.yaml")
			require.Len(t, got, 1, messages(got))
			assert.Equal(t, "wf/n.yaml", got[0].File)
			assert.Contains(t, got[0].Message, "宣言の検査でない reusable workflow `./.github/workflows/x.yaml`")
		})

		t.Run("別の検査の部分の選びの式は違反", func(t *testing.T) {
			t.Parallel()
			got := stepFindingsOf(t, "c.yaml", stepsSrc(stepsBody+"      - run: make x\n        if: "+checksdecl.PartSelection("a", "p")+"\n"))
			require.Len(t, got, 1, messages(got))
			assert.Contains(t, got[0].Message, "を、この step には置けません")
		})
	})
}

func stepsTriple() string {
	return strings.Join(harden.Render("        uses: "+harden.Action+"@x", nil), "\n") + "\n"
}

func Test_checkSteps_jobs(t *testing.T) {
	t.Parallel()

	const bad = "      - run: make x\n        if: github.actor == 'x'\n"
	selecting := strings.Replace(stepsSrc(bad), "  a:\n", "  select:\n", 1)

	t.Run("部分を持つ検査でだけ、選びの job を見ない", func(t *testing.T) {
		t.Parallel()
		d := parsed(t, "a.yaml", selecting)
		assert.Empty(t, checkSteps{parts: map[string]bool{"p": true}}.jobs(d))
		assert.NotEmpty(t, checkSteps{}.jobs(d))
	})

	t.Run("結果を書く job は見ない", func(t *testing.T) {
		t.Parallel()
		got := checkSteps{}.jobs(parsed(t, "a.yaml", commentDoc()+bad))
		assert.Empty(t, got, messages(got))
	})
}

func Test_checkSteps_job(t *testing.T) {
	t.Parallel()

	s := checkSteps{parts: map[string]bool{checksdecl.PartSelection("a", "p"): true}, uploads: map[string]bool{".github/actions/up": true}, required: map[string]bool{"b.yaml": true}, scanned: true}
	find := func(t *testing.T, src string) []lintreport.Finding {
		t.Helper()
		d := parsed(t, "wf/a.yaml", src)
		return s.job(d, d.jobs[0])
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for name, src := range map[string]string{
			"required の検査の reusable workflow を呼ぶ job": "on: workflow_call\njobs:\n  a:\n    uses: ./.github/workflows/b.yaml\n",
			"if: の無い本体":                    stepsSrc(stepsBody),
			"!cancelled() の本体":             stepsSrc("      - run: make scan\n        if: " + harden.Guard + " && !cancelled()\n"),
			"部分の本体":                        stepsSrc("      - run: make scan\n        if: ${{ !cancelled() && " + checksdecl.PartSelection("a", "p") + " }}\n"),
			"前の step の成功を求める step":         stepsSrc(stepsBody + "      - run: make x\n        if: steps.scan.outcome == 'success'\n"),
			"前の step の出力で落とすだけの step":      stepsSrc(stepsBody + "      - run: exit 1\n        if: always() && steps.scan.outputs.status != 'success'\n"),
			"線の検証の検査の SARIF を送る step は見ない": stepsSrc(stepsBody + "      - if: hashFiles('a') != ''\n        continue-on-error: true\n" + stepsSarif),
			// remover:begin
			"inputs.remove_samples で差分を当てる": stepsSrc("      - if: inputs.remove_samples\n        uses: ./.github/actions/apply-sample-removal\n" + stepsBody),
			// remover:end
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
			"steps が並びでない":                                {"on: workflow_call\njobs:\n  a:\n    steps: {}\n", 4, "の steps を step の並びとして読めません"},
			"steps が空":                                    {"on: workflow_call\njobs:\n  a:\n    steps: []\n", 3, noBody},
			"run: を持つ step が無い":                           {stepsSrc("      - uses: actions/checkout@v4\n"), 4, noBody},
			"三つ組のほかに step が無い":                            {stepsSrc(stepsTriple()), 4, noBody},
			"run: を持つ step が集計だけ":                         {stepsSrc("      - run: make judge\n        if: always()\n"), 4, noBody},
			"落とすだけの step しか無い":                            {stepsSrc("      - id: s\n        uses: x/y@v1\n      - run: exit 1\n        if: steps.s.outputs.status != 'success'\n"), 4, noBody},
			"id の無い step を参照する":                           {stepsSrc(stepsBody + "      - run: make x\n        if: steps.scam.outcome == 'success'\n"), 10, "`steps.scam.outcome == 'success'`"},
			"後ろの step を参照する":                              {stepsSrc("      - run: make x\n        if: steps.scan.outcome == 'success'\n" + stepsBody), 8, "`steps.scan.outcome == 'success'`"},
			"三つ組の本体だけの成功を求める":                             {stepsSrc(stepsTriple() + stepsBody + "      - run: make x\n        if: steps.harden-runner.outcome == 'success'\n"), 0, "`steps.harden-runner.outcome == 'success'`"},
			"required でない reusable workflow を呼ぶ":          {"on: workflow_call\njobs:\n  a:\n    uses: ./.github/workflows/n.yaml\n", 4, "reusable workflow `./.github/workflows/n.yaml` を呼びます"},
			"リポジトリの外の reusable workflow を呼ぶ":              {"on: workflow_call\njobs:\n  a:\n    uses: o/r/.github/workflows/b.yaml@v1\n", 4, "reusable workflow `o/r/.github/workflows/b.yaml@v1` を呼びます"},
			"選ばれないと飛ぶ部分の成功を求める":                           {stepsSrc(stepsBody + "      - id: p\n        run: make p\n        if: " + checksdecl.PartSelection("a", "p") + "\n      - run: make x\n        if: steps.p.outcome == 'success'\n"), 13, "`steps.p.outcome == 'success'`"},
			"送る composite action に continue-on-error を足す": {stepsSrc(stepsBody + "      - uses: ./.github/actions/up\n        continue-on-error: ${{ github.event_name == 'pull_request' }}\n"), 10, "の step が continue-on-error を持っています"},
			"本体に continue-on-error を足す":                   {stepsSrc(stepsBody + "      - run: make x\n        continue-on-error: true\n"), 10, "の step が continue-on-error を持っています"},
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

		t.Run("本体が continue-on-error を持つ step だけなら、本体が無いことにも違反", func(t *testing.T) {
			t.Parallel()
			got := find(t, stepsSrc("      - run: make x\n        continue-on-error: true\n"))
			require.Len(t, got, 2, messages(got))
			assert.Contains(t, got[1].Message, noBody)
		})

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

	part := checksdecl.PartSelection("a", "p")

	type result struct {
		runs, body bool
		lines      []int
		msgs       []string
	}
	step := func(t *testing.T, s checkSteps, src string) result {
		t.Helper()
		var r result
		r.runs, r.body = s.step(yamlNode(t, src), map[string]bool{"scan": true}, func(line int, format string, _ ...any) {
			r.lines = append(r.lines, line)
			r.msgs = append(r.msgs, format)
		})
		return r
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for name, c := range map[string]struct {
			src        string
			runs, body bool
		}{
			"if: が無い":         {"run: make x\n", true, true},
			"always() を持つ":    {"run: make x\nif: always()\n", true, false},
			"!cancelled() だけ": {"run: make x\nif: '!cancelled()'\n", true, true},
			"部分の選び":           {"run: make x\nif: " + part + "\n", false, true},
			"run: を持たない":      {"uses: x/y@v1\n", true, false},
			"失敗を隠してよい step は数えない":             {"uses: github/codeql-action/upload-sarif@v4\ncontinue-on-error: true\n", false, false},
			"失敗を隠してよい step は、if: を持っていても数えない": {"uses: github/codeql-action/upload-sarif@v4\nif: always()\ncontinue-on-error: true\n", false, false},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				got := step(t, checkSteps{parts: map[string]bool{part: true}}, c.src)
				assert.Empty(t, got.msgs)
				assert.Equal(t, c.runs, got.runs)
				assert.Equal(t, c.body, got.body)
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
				assert.False(t, got.body)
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
		"自身の部分の選び":                  {part, plain, termPart},
		"宣言に無い部分の選び":                {checksdecl.PartSelection("a", "q"), plain, termUnknown},
		"必ず走る step の成功":             {"steps.scan.outcome == 'success'", plain, termRuns},
		"必ず走るとは限らない step の成功":       {"steps.other.outcome == 'success'", plain, termUnknown},
		"起動のイベント":                   {prEvent, plain, termUnknown},
		"Pull Request へ書く step の起動": {prEvent, comment, termUnknown},
		"落とすだけの step の出力":           {"steps.scan.outputs.status != 'success'", fail, termSkips},
		"落とすだけでない step の出力":         {"steps.scan.outputs.status != 'success'", plain, termUnknown},
		"落とすだけの step が、無い step の出力": {"steps.other.outputs.status != 'success'", fail, termUnknown},
		"落とすだけの step の、別の値との比較":     {"steps.scan.outputs.status != 'failure'", fail, termUnknown},
		"落とすだけの step の起動":           {prEvent, fail, termUnknown},
		// remover:begin
		"入力の否定":           {"!inputs.remove_samples", plain, termUnknown},
		"差分を当てる step の入力": {"inputs.remove_samples", "uses: ./.github/actions/apply-sample-removal\n", termSkips},
		"ほかの step の入力":    {"inputs.remove_samples", plain, termUnknown},
		// remover:end
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, s.term(c.term, yamlNode(t, c.step), map[string]bool{"scan": true}))
		})
	}
}

func Test_ifTerms(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		src  string
		want []string
		ok   bool
	}{
		"式の囲みを外して分ける":  {"${{ a && b }}\n", []string{"a", "b"}, true},
		"外側の || は読めない": {"a || b\n", nil, false},
		"スカラーでない":      {"[a]\n", nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, ok := ifTerms(yamlNode(t, c.src))
			assert.Equal(t, c.ok, ok)
			assert.Equal(t, c.want, got)
		})
	}
}

func Test_stepUses(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("uses: の値を返し、無いか mapping でなければ空を返す", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, "actions/checkout@x", stepUses(yamlNode(t, "uses: actions/checkout@x\n")))
			assert.Empty(t, stepUses(yamlNode(t, "run: make a\n")))
			assert.Empty(t, stepUses(yamlNode(t, "- a\n")))
			assert.Empty(t, stepUses(yamlNode(t, "uses: [a]\n")))
		})
	})
}

func Test_failsOnly(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		src  string
		want bool
	}{
		"落とすだけ":         {"run: exit 1\n", true},
		"複数行の書き方":       {"run: |\n  exit 1\n", true},
		"落とさない":         {"run: exit 0\n", false},
		"ほかの命令と一緒":      {"run: make x && exit 1\n", false},
		"run: がスカラーでない": {"run: [exit 1]\n", false},
		"run: が無い":      {"uses: x/y@v1\n", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, failsOnly(yamlNode(t, c.src)))
		})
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

// FuzzTopLevelAnd は、読めた式の項をつなぐと、空白を除いて元の式に戻ることを見る（項を落とすと、許していない条件を見逃す）。
func FuzzTopLevelAnd(f *testing.F) {
	for _, seed := range []string{harden.Guard + " && always()", "(a && b) && c == 'x && y'", "a || b", "'", ")&&(", "&&"} {
		f.Add(seed)
	}
	squeeze := func(s string) string { return strings.Join(strings.Fields(s), "") }
	f.Fuzz(func(t *testing.T, expr string) {
		terms, ok := topLevelAnd(expr)
		if got := strings.Join(terms, "&&"); ok && squeeze(got) != squeeze(expr) {
			t.Fatalf("項 %q をつないでも元の式 %q に戻りません", terms, expr)
		}
	})
}
