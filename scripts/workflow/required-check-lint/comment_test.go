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

const (
	commentIf    = "    if: always() && github.event_name == 'pull_request'\n"
	commentWrite = "      - if: " + harden.Guard + " && always()\n        continue-on-error: true\n        uses: ./.github/actions/upsert-pr-comment\n"
	commentFetch = "      - if: " + harden.Guard + " && always() && needs.a.outputs.body != ''\n        uses: actions/download-artifact@v8\n"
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

	d, j := commentOf(t, commentDoc())
	assert.True(t, isCommentJob(d, j))
	assert.False(t, isCommentJob(d, d.jobs[0]), "ほかの名前の job")

	d, j = commentOf(t, strings.Replace(commentDoc(), "  comment:\n", "  report:\n", 1))
	assert.False(t, isCommentJob(d, j), "形が同じでも名前が違う job")

	d, j = commentOf(t, commentDoc()+"      - run: make x\n")
	assert.False(t, isCommentJob(d, j), "検査の step を持つ、名前だけの job")
}

func Test_commentAdder(t *testing.T) {
	t.Parallel()

	var got []lintreport.Finding
	commentAdder(wfDoc{file: "a.yaml"}, &got)(3, "の %s", "x")
	assert.Equal(t, []lintreport.Finding{{File: "a.yaml", Line: 3, Message: "結果を Pull Request へ書く job `comment` の x"}}, got)
}

func Test_commentTerms(t *testing.T) {
	t.Parallel()

	base := []string{"always()", prEvent}
	assert.Equal(t, base, commentTerms(parsed(t, "a.yaml", commentDoc())))

	waiting := commentDoc() + "  b:\n    needs: a\n    runs-on: x\n"
	assert.Equal(t, append(base[:2:2], "needs.b.result != 'skipped'"), commentTerms(parsed(t, "a.yaml", waiting)))
	// remover:begin
	called := strings.Replace(commentDoc(), "  workflow_call:\n", "  workflow_call:\n    inputs:\n      remove_samples:\n        type: boolean\n        default: false\n", 1)
	assert.Equal(t, append(base[:2:2], "!inputs.remove_samples"), commentTerms(parsed(t, "a.yaml", called)))
	// remover:end
}

func Test_sameTerms(t *testing.T) {
	t.Parallel()

	want := []string{"a", "b"}
	assert.True(t, sameTerms(yamlNode(t, "b && a\n"), want))
	assert.False(t, sameTerms(nil, want))
	assert.False(t, sameTerms(yamlNode(t, "a\n"), want))
	assert.False(t, sameTerms(yamlNode(t, "a && b && b\n"), want))
	assert.False(t, sameTerms(yamlNode(t, "a || b\n"), want))
}

func Test_sameSet(t *testing.T) {
	t.Parallel()

	a := []string{"b", "a"}
	assert.True(t, sameSet(a, []string{"a", "b"}))
	assert.Equal(t, []string{"b", "a"}, a, "渡した並びを変えない")
	assert.False(t, sameSet(a, []string{"a"}))
	assert.False(t, sameSet([]string{"a", "a"}, a))
}

func Test_needsAllOthers(t *testing.T) {
	t.Parallel()

	d := parsed(t, "a.yaml", commentDoc()+"  b:\n    runs-on: x\n")
	assert.True(t, needsAllOthers(d, yamlNode(t, "[b, a]\n")))
	assert.False(t, needsAllOthers(d, yamlNode(t, "a\n")), "待たない job が在る")
	assert.False(t, needsAllOthers(d, yamlNode(t, "[a, b, b]\n")))
	assert.False(t, needsAllOthers(d, yamlNode(t, "{a: b}\n")))
	assert.False(t, needsAllOthers(d, nil))

	alone := parsed(t, "a.yaml", "on: workflow_call\njobs:\n"+commentSrc(""))
	assert.False(t, needsAllOthers(alone, yamlNode(t, "[]\n")), "待つ検査の job が無い")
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
		assert.Equal(t, 22, lines[0])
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
		assert.Equal(t, want, commentUses(uses), uses)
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
			assert.Equal(t, 26, got[0].Line)
			assert.Contains(t, got[0].Message, c.want)
		})
	}

	t.Run("steps を読めない job は [commentStepFindings] に任せる", func(t *testing.T) {
		t.Parallel()
		d, j := commentOf(t, "on: workflow_call\njobs:\n  comment:\n    steps: {}\n")
		assert.Empty(t, s.commentConditions(d, j))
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
		assert.Equal(t, want, grantsPullRequestsWrite(yamlNode(t, src)), src)
	}
}
