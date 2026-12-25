package main

import (
	"cmp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/checksdecl"
	"scripts/lib/harden"
	"scripts/lib/lintreport"
)

const (
	commentIf    = "    if: always() && github.event_name == 'pull_request'\n"
	commentWrite = "      - if: " + harden.Guard + " && always()\n        continue-on-error: true\n        uses: ./.github/actions/upsert-pr-comment\n"
	commentFetch = "      - if: " + harden.Guard + " && always() && needs.a.outputs.body != ''\n        uses: actions/download-artifact@v8\n" + commentWith
	commentWith  = "        with:\n          artifact-ids: ${{ needs.a.outputs.body }}\n          path: ${{ runner.temp }}/comment\n          merge-multiple: true\n"
)

// commentSrc は、job needs を待つ、正しい形の結果を書く job の YAML です。jobs: の並びの末尾に続ける。
func commentSrc(needs string) string {
	return "  comment:\n    needs: [" + needs + "]\n" + commentIf +
		"    runs-on: x\n    timeout-minutes: 10\n    continue-on-error: true\n    permissions:\n      contents: read\n      pull-requests: write\n" +
		"    steps:\n      - uses: actions/checkout@v4\n" + commentFetch + commentWrite
}

// commentDoc の job comment は 9 行目。
func commentDoc() string { return stepsSrc(stepsBody) + commentSrc("a") }

func commentOf(t *testing.T, src string) (wfDoc, wfJob) {
	t.Helper()
	d := parsed(t, "wf/a.yaml", src)
	return d, d.jobs[len(d.jobs)-1]
}

func Test_commentJobFindings(t *testing.T) {
	t.Parallel()

	for name, src := range map[string]string{
		"正しい形":           commentDoc(),
		"if: の項の順序は問わない": strings.Replace(commentDoc(), commentIf, "    if: ${{ github.event_name == 'pull_request' && always() }}\n", 1),
		"三つ組を持つ":         strings.Replace(commentDoc(), "    steps:\n      - uses: actions/checkout", "    steps:\n"+stepsTriple()+"      - uses: actions/checkout", 1),
	} {
		t.Run(name+"なら違反0件", func(t *testing.T) {
			t.Parallel()
			d, j := commentOf(t, src)
			got := commentJobFindings(d, j)
			assert.Empty(t, got, messages(got))
		})
	}

	for name, c := range map[string]struct{ from, to, want string }{
		"ほかの key を足す":               {"    timeout-minutes: 10\n", "    timeout-minutes: 10\n    env: {}\n", "に置ける key は"},
		"needs が無い":                 {"    needs: [a]\n", "", "の needs に"},
		"needs が空":                  {"    needs: [a]\n", "    needs: []\n", "の needs に"},
		"needs が無い job を待つ":         {"    needs: [a]\n", "    needs: [a, b]\n", "の needs に"},
		"if: が無い":                   {commentIf, "", "の if: は `always() && github.event_name == 'pull_request'` にします"},
		"if: が always() だけ":         {commentIf, "    if: always()\n", "の if: は"},
		"if: に項を足す":                 {commentIf, strings.TrimSuffix(commentIf, "\n") + " && x\n", "の if: は"},
		"if: に || を足す":              {commentIf, strings.TrimSuffix(commentIf, "\n") + " || x\n", "の if: は"},
		"continue-on-error が無い":     {"    continue-on-error: true\n    permissions", "    permissions", "に `continue-on-error: true` がありません"},
		"continue-on-error が false": {"    continue-on-error: true\n    permissions", "    continue-on-error: false\n    permissions", "に `continue-on-error: true` がありません"},
		"権限を足す":                     {"      pull-requests: write\n", "      pull-requests: write\n      actions: read\n", "の permissions は `contents: read`、`pull-requests: write` だけにします"},
		"権限が write-all":             {"    permissions:\n      contents: read\n      pull-requests: write\n", "    permissions: write-all\n", "の permissions は"},
		"run: の step を足す":           {commentFetch, commentFetch + "      - run: make x\n", "に、結果を取って書くほかの step があります"},
		"ほかの action を足す":            {commentFetch, commentFetch + "      - uses: x/y@v1\n", "に、結果を取って書くほかの step があります"},
		"名前が前方一致する action を足す":      {commentFetch, commentFetch + "      - uses: actions/checkout-x@v1\n", "に、結果を取って書くほかの step があります"},
		"本文を取る step が無い":            {commentFetch, "", "に、本文を取る step"},
		"本文を workspace へ展開する":       {"${{ runner.temp }}/comment", ".", "の actions/download-artifact の with: は"},
		"展開先を書かない":                  {"          path: ${{ runner.temp }}/comment\n", "", "の actions/download-artifact の with: は"},
		"artifact を name で名指す":      {"          artifact-ids: ${{ needs.a.outputs.body }}\n", "          name: body\n", "の actions/download-artifact の with: は"},
		"書く step が無い":               {commentWrite, "", "に、Pull Request へ書く step"},
	} {
		t.Run(name+"と違反", func(t *testing.T) {
			t.Parallel()
			src := strings.Replace(commentDoc(), c.from, c.to, 1)
			require.NotEqual(t, commentDoc(), src)
			d, j := commentOf(t, src)
			got := commentJobFindings(d, j)
			require.Len(t, got, 1, messages(got))
			assert.Equal(t, "wf/a.yaml", got[0].File)
			assert.Contains(t, got[0].Message, "結果を Pull Request へ書く job `comment` "+c.want)
		})
	}
}

func Test_isCommentJob(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		src  string
		want bool
	}{
		"正しい形の job comment":      {commentDoc(), true},
		"形が同じでも名前が違う job":        {strings.Replace(commentDoc(), "  comment:\n", "  report:\n", 1), false},
		"検査の step を持つ、名前だけの job": {commentDoc() + "      - run: make x\n", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d, j := commentOf(t, c.src)
			assert.Equal(t, c.want, isCommentJob(d, j))
		})
	}
}

func Test_commentAdder(t *testing.T) {
	t.Parallel()

	var got []lintreport.Finding
	commentAdder(wfDoc{file: "a.yaml"}, &got)(3, "の %s", "x")
	assert.Equal(t, []lintreport.Finding{{File: "a.yaml", Line: 3, Message: "結果を Pull Request へ書く job `comment` の x"}}, got)
}

func Test_commentTerms(t *testing.T) {
	t.Parallel()

	t.Run("待つ job を持つ検査の job が無ければ、always() とイベントだけ", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"always()", prEvent}, commentTerms(parsed(t, "a.yaml", commentDoc())))
	})

	t.Run("needs を持つ検査の job が飛んでいないことを足す", func(t *testing.T) {
		t.Parallel()
		src := commentDoc() + "  b:\n    needs: a\n    runs-on: x\n"
		assert.Equal(t, []string{"always()", prEvent, "needs.b.result != 'skipped'"}, commentTerms(parsed(t, "a.yaml", src)))
	})
	// remover:begin

	t.Run("取り除いた後の木でも呼ばれるなら、その入力でないことを足す", func(t *testing.T) {
		t.Parallel()
		src := strings.Replace(commentDoc(), "  workflow_call:\n", "  workflow_call:\n    inputs:\n      remove_samples:\n        type: boolean\n        default: false\n", 1)
		assert.Equal(t, []string{"always()", prEvent, "!inputs.remove_samples"}, commentTerms(parsed(t, "a.yaml", src)))
	})
	// remover:end
}

func Test_sameTerms(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		src  string
		want bool
	}{
		"順序だけが違う": {"b && a\n", true},
		"項が足りない":  {"a\n", false},
		"項が重なる":   {"a && b && b\n", false},
		"または":     {"a || b\n", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, sameTerms(yamlNode(t, c.src), []string{"a", "b"}))
		})
	}

	t.Run("if: が無い", func(t *testing.T) {
		t.Parallel()
		assert.False(t, sameTerms(nil, []string{"a", "b"}))
	})
}

func Test_sameSet(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		a, b []string
		want bool
	}{
		"順序だけが違う": {[]string{"b", "a"}, []string{"a", "b"}, true},
		"片方に足りない": {[]string{"b", "a"}, []string{"a"}, false},
		"重なりを数える": {[]string{"a", "a"}, []string{"a", "b"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, sameSet(c.a, c.b))
		})
	}

	t.Run("渡した並びを変えない", func(t *testing.T) {
		t.Parallel()
		a := []string{"b", "a"}
		sameSet(a, []string{"a", "b"})
		assert.Equal(t, []string{"b", "a"}, a)
	})
}

func Test_needsAllOthers(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		needs string
		want  bool
	}{
		"ほかの job をすべて並べる": {"[b, a]\n", true},
		"待たない job が在る":    {"a\n", false},
		"同じ job を2度並べる":   {"[a, b, b]\n", false},
		"並びとして読めない":       {"{a: b}\n", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := parsed(t, "a.yaml", commentDoc()+"  b:\n    runs-on: x\n")
			assert.Equal(t, c.want, needsAllOthers(d, yamlNode(t, c.needs)))
		})
	}

	t.Run("needs が無い", func(t *testing.T) {
		t.Parallel()
		assert.False(t, needsAllOthers(parsed(t, "a.yaml", commentDoc()), nil))
	})

	t.Run("待つ検査の job が1つも無い", func(t *testing.T) {
		t.Parallel()
		d := parsed(t, "a.yaml", "on: workflow_call\njobs:\n"+commentSrc(""))
		assert.False(t, needsAllOthers(d, yamlNode(t, "[]\n")))
	})
}

func Test_commentStepFindings(t *testing.T) {
	t.Parallel()

	find := func(t *testing.T, src string) (lines []int, msgs []string) {
		t.Helper()
		d, j := commentOf(t, src)
		commentStepFindings(d, j, func(line int, format string, _ ...any) {
			lines = append(lines, line)
			msgs = append(msgs, format)
		})
		return lines, msgs
	}

	t.Run("取って書くだけなら違反0件", func(t *testing.T) {
		t.Parallel()
		_, msgs := find(t, commentDoc())
		assert.Empty(t, msgs)
	})

	t.Run("書く action の uses: と run: を併せ持つ step は、その行に違反", func(t *testing.T) {
		t.Parallel()
		lines, msgs := find(t, commentDoc()+"        run: make x\n")
		require.Len(t, msgs, 1)
		assert.Equal(t, 26, lines[0])
	})

	t.Run("steps を読めなければ、job の行に違反", func(t *testing.T) {
		t.Parallel()
		lines, msgs := find(t, "on: workflow_call\njobs:\n  comment:\n    steps: {}\n")
		require.Len(t, msgs, 1)
		assert.Equal(t, 3, lines[0])
		assert.Contains(t, msgs[0], "の steps を step の並びとして読めません")
	})
}

func Test_commentUses(t *testing.T) {
	t.Parallel()

	for uses, want := range map[string]bool{
		prCommentAction:                true,
		"actions/checkout@v4":          true,
		"actions/download-artifact@v8": true,
		"actions/upload-artifact@v7":   false,
		prCommentAction + "-v2":        false,
		"":                             false,
	} {
		t.Run(cmp.Or(uses, "uses: が無い"), func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, commentUses(uses))
		})
	}
}

func Test_checkSteps_commentConditions(t *testing.T) {
	t.Parallel()

	part := checksdecl.PartSelection("a", "p")
	s := checkSteps{parts: map[string]bool{part: true}}
	find := func(t *testing.T, step string) []lintreport.Finding {
		t.Helper()
		d, j := commentOf(t, commentDoc()+step)
		return s.commentConditions(d, j)
	}

	for name, step := range map[string]string{
		"決まった項だけ":  "",
		"自身の部分の選び": "      - uses: ./.github/actions/upsert-pr-comment\n        if: always() && " + part + "\n",
	} {
		t.Run(name+"なら違反0件", func(t *testing.T) {
			t.Parallel()
			got := find(t, step)
			assert.Empty(t, got, messages(got))
		})
	}

	for name, c := range map[string]struct{ cond, want string }{
		"結果で絞る":           {"needs.a.outputs.status == 'failure'", "項 `needs.a.outputs.status == 'failure'` を置けません"},
		"artifact の有無で絞る": {"needs.a.outputs.body != ''", "項 `needs.a.outputs.body != ''` を置けません"},
		"別の検査の部分で絞る":      {checksdecl.PartSelection("b", "p"), "を置けません"},
		"括弧の外の ||":        {"always() || x", "の step の if: を、項の `&&` の積として読めません"},
	} {
		t.Run("書く step を"+name+"と違反", func(t *testing.T) {
			t.Parallel()
			got := find(t, "      - uses: ./.github/actions/upsert-pr-comment\n        if: "+c.cond+"\n")
			require.Len(t, got, 1, messages(got))
			assert.Equal(t, 30, got[0].Line)
			assert.Contains(t, got[0].Message, c.want)
		})
	}

	t.Run("取る step の if: が、artifact-ids と別の出力を問えば違反", func(t *testing.T) {
		t.Parallel()
		src := strings.Replace(commentDoc(), "needs.a.outputs.body != ''", "needs.a.outputs.old != ''", 1)
		require.NotEqual(t, commentDoc(), src)
		d, j := commentOf(t, src)
		got := s.commentConditions(d, j)
		require.Len(t, got, 1, messages(got))
		assert.Contains(t, got[0].Message, "項 `needs.a.outputs.old != ''` を置けません")
	})

	t.Run("steps を読めない job は [commentStepFindings] に任せる", func(t *testing.T) {
		t.Parallel()
		d, j := commentOf(t, "on: workflow_call\njobs:\n  comment:\n    steps: {}\n")
		assert.Empty(t, s.commentConditions(d, j))
	})
}

func Test_checkSteps_comments(t *testing.T) {
	t.Parallel()

	find := func(t *testing.T, src string) []lintreport.Finding {
		t.Helper()
		return checkSteps{}.comments(parsed(t, "wf/a.yaml", src))
	}

	for name, src := range map[string]string{
		"結果を書く job が正しい形": commentDoc(),
		"steps を持たない job": "on: workflow_call\njobs:\n  a:\n    uses: ./.github/workflows/b.yaml\n",
	} {
		t.Run(name+"なら違反0件", func(t *testing.T) {
			t.Parallel()
			got := find(t, src)
			assert.Empty(t, got, messages(got))
		})
	}

	t.Run("結果を書く job の前と後ろの job を、どちらも見る", func(t *testing.T) {
		t.Parallel()
		const post = "      - uses: ./.github/actions/upsert-pr-comment\n"
		got := find(t, stepsSrc(post)+strings.Replace(commentSrc("a"), "needs: [a]", "needs: [a, b]", 1)+"  b:\n    runs-on: x\n    steps:\n"+post)
		require.Len(t, got, 2, messages(got))
		assert.Contains(t, got[0].Message, "job `a` の step が Pull Request へ書きます")
		assert.Contains(t, got[1].Message, "job `b` の step が Pull Request へ書きます")
		assert.Less(t, got[0].Line, got[1].Line)
	})

	t.Run("ほかの job の step が Pull Request へ書けば、その行に違反", func(t *testing.T) {
		t.Parallel()
		got := find(t, stepsSrc(stepsBody+"      - if: always()\n"+stepsComment))
		require.Len(t, got, 1, messages(got))
		assert.Equal(t, 9, got[0].Line)
		assert.Contains(t, got[0].Message, "job `a` の step が Pull Request へ書きます。書く step は job `comment` だけに置きます")
	})

	t.Run("結果を書く job の形と、step の if: の違反を、どちらも返す", func(t *testing.T) {
		t.Parallel()
		got := find(t, commentDoc()+"      - run: make x\n        if: github.actor == 'x'\n")
		require.Len(t, got, 2, messages(got))
		assert.Contains(t, got[0].Message, "に、結果を取って書くほかの step があります")
		assert.Contains(t, got[1].Message, "項 `github.actor == 'x'` を置けません")
	})
}

func Test_checkSteps_callGrantFindings(t *testing.T) {
	t.Parallel()

	t.Run("書き込みの権限を渡してよい reusable workflow は、宣言の検査だけ", func(t *testing.T) {
		t.Parallel()
		s := checkSteps{checked: map[string]bool{"b.yaml": true}}
		find := func(uses, perm string) []lintreport.Finding {
			d := parsed(t, "wf/a.yaml", "on: workflow_call\njobs:\n  a:\n    uses: "+uses+"\n    permissions:\n      pull-requests: "+perm+"\n")
			return s.callGrantFindings(d, d.jobs[0])
		}
		assert.Empty(t, find("./.github/workflows/b.yaml", "write"))
		assert.Empty(t, find("./.github/workflows/x.yaml", "read"))
		for _, uses := range []string{"./.github/workflows/x.yaml", "o/r/.github/workflows/b.yaml@v1"} {
			got := find(uses, "write")
			require.Len(t, got, 1, messages(got))
			assert.Equal(t, 4, got[0].Line)
			assert.Contains(t, got[0].Message, "宣言の検査でない reusable workflow `"+uses+"` へ `pull-requests: write` を渡します")
		}
	})
}

func Test_writeGrantFindings(t *testing.T) {
	t.Parallel()

	for name, src := range map[string]string{
		"書く job だけが持つ": commentDoc(),
		"reusable workflow を呼ぶ job が、呼ばれる側の和を持つ": "on: workflow_call\njobs:\n  a:\n    uses: ./.github/workflows/b.yaml\n    permissions:\n      pull-requests: write\n",
	} {
		t.Run(name+"なら違反0件", func(t *testing.T) {
			t.Parallel()
			got := writeGrantFindings(parsed(t, "a.yaml", src))
			assert.Empty(t, got, messages(got))
		})
	}

	for name, c := range map[string]struct {
		src  string
		line int
		want string
	}{
		"最上位が持つ":         {"on: workflow_call\npermissions:\n  pull-requests: write\njobs:\n  a:\n    runs-on: x\n", 2, "検査の workflow の最上位の permissions が"},
		"最上位が write-all": {"on: workflow_call\npermissions: write-all\njobs:\n  a:\n    runs-on: x\n", 2, "最上位の permissions が"},
		"検査の job が持つ":    {"on: workflow_call\njobs:\n  a:\n    permissions:\n      pull-requests: write\n", 4, "検査の workflow の job `a` が"},
	} {
		t.Run(name+"と違反", func(t *testing.T) {
			t.Parallel()
			got := writeGrantFindings(parsed(t, "a.yaml", c.src))
			require.Len(t, got, 1, messages(got))
			assert.Equal(t, c.line, got[0].Line)
			assert.Contains(t, got[0].Message, c.want)
		})
	}
}

func Test_grantsPullRequestsWrite(t *testing.T) {
	t.Parallel()

	for src, want := range map[string]bool{
		"pull-requests: write\n": true,
		"pull-requests: read\n":  false,
		"contents: write\n":      false,
		"write-all\n":            true,
		"read-all\n":             false,
		"{}\n":                   false,
		"{contents: read, pull-requests: write}\n": true,
	} {
		t.Run(strings.TrimSpace(src), func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, grantsPullRequestsWrite(yamlNode(t, src)))
		})
	}
}

func Test_bodyRef(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct{ from, to, want string }{
		"決まった形":         {"", "", "needs.a.outputs.body"},
		"key を足す":       {"          merge-multiple: true\n", "          merge-multiple: true\n          run-id: 1\n", ""},
		"平らに展開しない":      {"merge-multiple: true", "merge-multiple: false", ""},
		"複数の出力を名指す":     {"outputs.body }}", "outputs.body }},${{ needs.b.outputs.body }}", ""},
		"自分の step を名指す": {"needs.a.outputs.body", "steps.a.outputs.body", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := strings.Replace(commentWith, c.from, c.to, 1)
			assert.Equal(t, c.want, bodyRef(yamlNode(t, strings.ReplaceAll(src, "\n        ", "\n")[8:])))
		})
	}

	t.Run("with: が無い", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, bodyRef(yamlNode(t, "uses: x\n")))
	})
}
