package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/checksdecl"
	"scripts/lib/lintreport"
)

// editorconfig-checker-disable -- raw string の fixture は埋め込んだ YAML の字下げを持つ。撤回: fixture を外部ファイルへ移したとき

// bundleSrc は、部分 one と two を1つずつの step で選ぶ workflow。
const bundleSrc = "on:\n  workflow_call:\njobs:\n" + selectJobSrc + `  b:
    needs: select
    runs-on: x
    steps:
      - id: setup
        run: "true"
      - id: one
        if: "!cancelled() && steps.setup.outcome == 'success' && (needs.select.outputs.run == '' || contains(fromJSON(needs.select.outputs.run), 'b:one'))"
        run: make one
      - id: two
        if: "!cancelled() && steps.setup.outcome == 'success' && (needs.select.outputs.run == '' || contains(fromJSON(needs.select.outputs.run), 'b:two'))"
        run: make two
`

// editorconfig-checker-enable

func bundleCheck(parts ...string) checksdecl.Check {
	c := declCheck("b", "b.yaml", checksdecl.ScopeTree, true)
	for _, p := range parts {
		c.Parts = append(c.Parts, checksdecl.Part{Name: p, Paths: []string{}})
	}
	return c
}

func Test_partsFindings(t *testing.T) {
	t.Parallel()

	in := func(c checksdecl.Check) gateInput {
		return gateInput{decl: checksdecl.Decl{Checks: []checksdecl.Check{declCheck("a", "a.yaml", checksdecl.ScopeTree, true), c}}, checksPath: "checks.json", workflowsDir: "wf"}
	}
	byName := func(t *testing.T, src string) map[string]wfDoc {
		t.Helper()
		return map[string]wfDoc{"b.yaml": parsed(t, "wf/b.yaml", src)}
	}

	t.Run("宣言の部分と step の選びが一致すれば所見なし", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, partsFindings(in(bundleCheck("one", "two")), byName(t, bundleSrc), map[string]bool{}))
	})

	t.Run("部分を持たない検査は見ない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, partsFindings(in(declCheck("b", "b.yaml", checksdecl.ScopeTree, true)), byName(t, bundleSrc), map[string]bool{}))
	})

	t.Run("読めなかった workflow は重ねて報告しない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, partsFindings(in(bundleCheck("one")), map[string]wfDoc{}, map[string]bool{"b.yaml": true}))
	})

	t.Run("workflow が無ければ落とす", func(t *testing.T) {
		t.Parallel()
		assert.Contains(t, messages(partsFindings(in(bundleCheck("one")), map[string]wfDoc{}, map[string]bool{})), "b.yaml がありません")
	})

	for name, tc := range map[string]struct {
		check checksdecl.Check
		src   string
		want  string
	}{
		"宣言の部分を選ぶ step が無ければ落とす": {
			check: bundleCheck("one", "two", "three"),
			src:   bundleSrc,
			want:  "部分 `b:three` を選び、id と run を持つ検査の step がありません",
		},
		"PR へのコメントの step だけが部分を選んでも、検査の step とは数えない": {
			check: bundleCheck("one", "two"),
			src:   strings.Replace(strings.Replace(bundleSrc, "      - id: two\n", "      - uses: ./.github/actions/upsert-pr-comment\n", 1), "        run: make two\n", "", 1),
			want:  "部分 `b:two` を選び、id と run を持つ検査の step がありません",
		},
		"使わない入力 selected を持てば落とす": {
			check: bundleCheck("one", "two"),
			src:   strings.Replace(bundleSrc, "  workflow_call:\n", "  workflow_call:\n    inputs:\n      selected:\n        type: string\n", 1),
			want:  "入力 selected を持てません",
		},
		"選びを読む job が選びの job を待たなければ落とす": {
			check: bundleCheck("one", "two"),
			src:   swap(t, bundleSrc, "    needs: select\n", "") + "      - run: make judge\n",
			want:  "が選びを読みますが、needs: に `select` がありません",
		},
		"選びの job の形を崩せば落とす": {
			check: bundleCheck("one", "two"),
			src:   strings.Replace(bundleSrc, "      run: ${{ steps.changes.outputs.run }}\n", "      run: '[]'\n", 1),
			want:  "job `select` の outputs は",
		},
		"宣言に無い部分を選ぶ step を落とす": {
			check: bundleCheck("one"),
			src:   bundleSrc,
			want:  "宣言に無い部分 `b:two` を選びます",
		},
		"他の検査の部分を選ぶ step を落とす": {
			check: bundleCheck("one", "two"),
			src:   strings.Replace(bundleSrc, "'b:two'", "'a:two'", 1),
			want:  "宣言に無い部分 `a:two` を選びます",
		},
		"選びが空でも走る形を崩した式を落とす": {
			check: bundleCheck("one", "two"),
			src:   strings.Replace(bundleSrc, "(needs.select.outputs.run == '' || contains(fromJSON(needs.select.outputs.run), 'b:two'))", "contains(fromJSON(needs.select.outputs.run), 'b:two')", 1),
			want:  "末尾に、`&& (needs.select.outputs.run == '' || contains(fromJSON(needs.select.outputs.run), 'b:two'))` をそのまま置いてください",
		},
		"選びの式の後ろに条件を足せば落とす": {
			check: bundleCheck("one", "two"),
			src:   strings.Replace(bundleSrc, "'b:two'))\"", "'b:two')) && false\"", 1),
			want:  "末尾に、",
		},
		"選びの式を2つ持つ if: を落とす": {
			check: bundleCheck("one", "two"),
			src:   strings.Replace(bundleSrc, "'b:two'))\"", "'b:two')) && (needs.select.outputs.run == '' || contains(fromJSON(needs.select.outputs.run), 'b:two'))\"", 1),
			want:  "ちょうど1つ持ちます（2 個）",
		},
		"選びを読むのに部分を名指さない式を落とす": {
			check: bundleCheck("one", "two"),
			src:   strings.Replace(bundleSrc, "if: \"!cancelled() && steps.setup.outcome == 'success' && (needs.select.outputs.run == '' || contains(fromJSON(needs.select.outputs.run), 'b:two'))\"", "if: needs.select.outputs.run != ''", 1),
			want:  "ちょうど1つ持ちます（0 個）",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := partsFindings(in(tc.check), byName(t, tc.src), map[string]bool{})
			require.NotEmpty(t, got)
			for _, f := range got {
				assert.Equal(t, "wf/b.yaml", f.File)
			}
			assert.Contains(t, got[0].Message, tc.want, "最初の所見が、壊した step を名指す")
		})
	}
}

func Test_workflowPartsFindings(t *testing.T) {
	t.Parallel()
	d := parsed(t, "wf/b.yaml", bundleSrc)
	assert.Empty(t, workflowPartsFindings(bundleCheck("one", "two"), d))
	got := workflowPartsFindings(bundleCheck("one"), d)
	require.Len(t, got, 1)
	assert.Equal(t, "wf/b.yaml", got[0].File)
	assert.Contains(t, got[0].Message, "検査 `b` の部分の選び: if: が、宣言に無い部分 `b:two` を選びます（宣言の部分: b:one）")

	step := func(part string) string {
		return "      - if: \"x && " + checksdecl.PartSelection("b", part) + "\"\n        id: s\n        run: y\n"
	}
	d = parsed(t, "wf/b.yaml", "on: push\njobs:\n  a:\n    runs-on: x\n    steps:\n"+step("two")+step("three")+step("one"))
	finding := func(line int, msg string) lintreport.Finding {
		return lintreport.Finding{File: "wf/b.yaml", Line: line, Message: "検査 `b` の部分の選び: " + msg}
	}
	assert.Equal(t, []lintreport.Finding{
		finding(6, "if: が、宣言に無い部分 `b:two` を選びます（宣言の部分: b:one）"),
		finding(9, "if: が、宣言に無い部分 `b:three` を選びます（宣言の部分: b:one）"),
		finding(3, "job `a` が選びを読みますが、needs: に `select` がありません。選びがいつも空になり、全部を走らせます"),
	}, workflowPartsFindings(bundleCheck("one"), d), "step の違反を書いた順に、needs: の不足をその後に出す")
}

func Test_runStep(t *testing.T) {
	t.Parallel()
	assert.True(t, runStep(yamlNode(t, "id: a\nrun: make a\n")))
	assert.False(t, runStep(yamlNode(t, "id: a\nuses: x\n")), "run の無い step")
	assert.False(t, runStep(yamlNode(t, "run: make a\n")), "id の無い step は判定が結果を読めない")
	assert.False(t, runStep(yamlNode(t, "id: ''\nrun: make a\n")))
}

func Test_sortedKeys(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []string{"a", "b"}, sortedKeys(map[string]string{"b": "", "a": ""}))
	assert.Empty(t, sortedKeys(nil))
}

func Test_waitsFor(t *testing.T) {
	t.Parallel()
	for needs, want := range map[string]bool{"": false, "    needs: select\n": true, "    needs: [x, select]\n": true, "    needs: [x]\n": false} {
		d := parsed(t, "a.yaml", "on: push\njobs:\n  a:\n    runs-on: x\n"+needs)
		assert.Equal(t, want, waitsFor(d.jobs[0], "select"), needs)
	}
}

func Test_jobPartRefs(t *testing.T) {
	t.Parallel()

	want := map[string]string{"b:one": checksdecl.PartSelection("b", "one")}
	job := func(t *testing.T, body string) wfJob {
		t.Helper()
		d := parsed(t, "a.yaml", "on: push\njobs:\n  a:\n    runs-on: x\n"+body)
		require.Len(t, d.jobs, 1)
		return d.jobs[0]
	}
	step := func(part, rest string) string {
		return "      - if: \"x && " + checksdecl.PartSelection("b", part) + "\"\n" + rest
	}
	const run = "        id: s\n        run: y\n"

	t.Run("選びの job を待ち、宣言の部分を選ぶ step なら、その部分を返して違反は無い", func(t *testing.T) {
		t.Parallel()
		refs, problems := jobPartRefs(job(t, "    needs: select\n    steps:\n"+step("one", run)), want)
		assert.Equal(t, []string{"b:one"}, refs)
		assert.Empty(t, problems)
	})

	t.Run("run の無い step の部分は返さないが、選びの job を待たないことは違反にする", func(t *testing.T) {
		t.Parallel()
		j := job(t, "    steps:\n"+step("one", "        id: s\n        uses: y\n"))
		refs, problems := jobPartRefs(j, want)
		assert.Empty(t, refs)
		require.Len(t, problems, 1)
		assert.Equal(t, j.line, problems[0].line)
		assert.Contains(t, problems[0].msg, "job `a` が選びを読みますが、needs: に `select` がありません")
	})

	t.Run("宣言に無い部分を選ぶ step は、その行の違反にして、後の step の部分は返す", func(t *testing.T) {
		t.Parallel()
		refs, problems := jobPartRefs(job(t, "    needs: select\n    steps:\n"+step("two", run)+step("one", run)), want)
		assert.Equal(t, []string{"b:one"}, refs)
		require.Len(t, problems, 1)
		assert.Equal(t, 7, problems[0].line)
		assert.Contains(t, problems[0].msg, "宣言に無い部分 `b:two`")
	})

	t.Run("選びを読まない job と、steps が無いか空か sequence でない job は、何も返さない", func(t *testing.T) {
		t.Parallel()
		mapping := "    steps:\n      s:\n        if: \"x && " + checksdecl.PartSelection("b", "one") + "\"\n" + run
		for _, body := range []string{"    steps:\n      - run: y\n", "", "    steps: []\n", mapping} {
			refs, problems := jobPartRefs(job(t, body), want)
			assert.Empty(t, refs, body)
			assert.Empty(t, problems, body)
		}
	})
}

func Test_stepPartRef(t *testing.T) {
	t.Parallel()
	want := map[string]string{"b:one": checksdecl.PartSelection("b", "one")}
	ref, _, msg := stepPartRef(yamlNode(t, "if: \"x && "+checksdecl.PartSelection("b", "one")+"\"\nrun: y\n"), want)
	assert.Equal(t, "b:one", ref)
	assert.Empty(t, msg)
	ref, _, msg = stepPartRef(yamlNode(t, "if: always()\nrun: y\n"), want)
	assert.Empty(t, ref)
	assert.Empty(t, msg, "選びを読まない step は見ない")
	_, line, msg := stepPartRef(yamlNode(t, "id: z\nif: \"x && "+checksdecl.PartSelection("b", "two")+"\"\n"), want)
	assert.Equal(t, 2, line)
	assert.Contains(t, msg, "宣言に無い部分 `b:two`")
	_, _, msg = stepPartRef(yamlNode(t, "if: \"x && !("+checksdecl.PartSelection("b", "one")+")\"\n"), want)
	assert.Contains(t, msg, "の if: の末尾に", "選びの式の否定は、選びが空のときに走らない")
	_, _, msg = stepPartRef(yamlNode(t, "if: \"x || "+checksdecl.PartSelection("b", "one")+"\"\n"), want)
	assert.Contains(t, msg, "の if: の末尾に")
}
