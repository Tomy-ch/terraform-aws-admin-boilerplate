package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func Test_judgeFindings(t *testing.T) {
	t.Parallel()

	t.Run("step と RESULTS が揃えば所見なしで job を数える", func(t *testing.T) {
		t.Parallel()
		got, n := judgeFindings("w.yaml", judged)
		assert.Empty(t, got)
		assert.Equal(t, 1, n)
	})

	t.Run("部分の step の if: に封じ込めの条件を前置しても所見なし", func(t *testing.T) {
		t.Parallel()
		src := strings.Replace(judged, "if: \"!cancelled() && steps.setup.outcome == 'success' && (needs.select.outputs.run == '' || contains(fromJSON(needs.select.outputs.run), 'b:two'))\"",
			"if: \""+guard+" && !cancelled() && steps.setup.outcome == 'success' && (needs.select.outputs.run == '' || contains(fromJSON(needs.select.outputs.run), 'b:two'))\"", 1)
		require.NotEqual(t, judged, src)
		got, n := judgeFindings("w.yaml", src)
		assert.Empty(t, got)
		assert.Equal(t, 1, n)
	})

	t.Run("RESULTS を持たない同じ名前の step は数えない", func(t *testing.T) {
		t.Parallel()
		src := "jobs:\n  gate:\n    steps:\n      - name: Judge the checks\n        run: make x\n"
		got, n := judgeFindings("w.yaml", src)
		assert.Empty(t, got)
		assert.Zero(t, n)
	})

	t.Run("部分の step を持つのに判定の step が無い job を落とす", func(t *testing.T) {
		t.Parallel()
		i := strings.Index(judged, "      - name: Judge the checks")
		j := strings.Index(judged, "      - name: Report the check status")
		got, n := judgeFindings("w.yaml", judged[:i]+judged[j:])
		assert.Zero(t, n)
		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "判定の step（Judge the checks と env の RESULTS）がありません")
	})

	t.Run("部分の結果を Pull Request へ書くだけの job には、判定の step を求めない", func(t *testing.T) {
		t.Parallel()
		const cond = "        if: always() && (needs.select.outputs.run == '' || contains(fromJSON(needs.select.outputs.run), 'b:one'))\n"
		src := "jobs:\n  comment:\n    steps:\n      - uses: " + commentAction + "\n" + cond
		got, n := judgeFindings("w.yaml", src)
		assert.Empty(t, got)
		assert.Zero(t, n)
		got, _ = judgeFindings("w.yaml", src+"      - uses: x/y@v1\n"+cond)
		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "判定の step（Judge the checks と env の RESULTS）がありません")
	})

	t.Run("判定の step を2つ持つ job を落とす", func(t *testing.T) {
		t.Parallel()
		i := strings.Index(judged, "      - name: Judge the checks")
		j := strings.Index(judged, "      - name: Report the check status")
		got, n := judgeFindings("w.yaml", judged[:j]+judged[i:j]+judged[j:])
		assert.Zero(t, n)
		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "判定の step を 2 個持っています")
	})

	t.Run("YAML として読めなければ所見にし、数えない", func(t *testing.T) {
		t.Parallel()
		got, n := judgeFindings("w.yaml", "jobs: [\n")
		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "YAML として読めず")
		assert.Zero(t, n)
	})

	edit := func(from, to string) func(string) string {
		return func(s string) string { return strings.Replace(s, from, to, 1) }
	}
	sel := func(part string) string {
		return "(needs.select.outputs.run == '' || contains(fromJSON(needs.select.outputs.run), 'b:" + part + "'))"
	}
	cases := map[string]struct {
		edit func(string) string
		want string
	}{
		"RESULTS が読まない step があれば落とす": {
			edit: edit("            clean ${{ steps.clean.outcome }} selected\n", ""),
			want: "step `clean` の結果を RESULTS の行が読んでいません",
		},
		"setup と判定の間に無い step を読めば落とす": {
			edit: edit("clean ${{ steps.clean.outcome }}", "clean ${{ steps.other.outcome }}"),
			want: "無い step `other` の結果を読んでいます",
		},
		"同じ step を2度読めば落とす": {
			edit: edit("clean ${{ steps.clean.outcome }} selected", "clean ${{ steps.clean.outcome }} selected\n            again ${{ steps.clean.outcome }} selected"),
			want: "step `clean` の結果を2度読んでいます",
		},
		"結果の欄が決まった形でなければ落とす": {
			edit: edit("${{ steps.second.outcome }}", "${{ steps.second.conclusion }}"),
			want: "決まった形",
		},
		"skipped の読み替えが別の step を読めば落とす": {
			edit: edit("${{ steps.second.outcome }}", "${{ steps.second.outcome == 'skipped' && 'success' || steps.first.outcome }}"),
			want: "決まった形",
		},
		"選びの欄を持つ行と持たない行を混ぜれば落とす": {
			edit: edit("clean ${{ steps.clean.outcome }} selected", "clean ${{ steps.clean.outcome }}"),
			want: "2 行だけが選びの欄を持っています",
		},
		"選びの欄が step の if: と別の部分を指せば落とす": {
			edit: edit("second ${{ steps.second.outcome }} ${{ "+sel("two"), "second ${{ steps.second.outcome }} ${{ "+sel("one")),
			want: "選びの欄",
		},
		"部分の step の行が選びの欄を selected の字面にすれば落とす": {
			edit: edit("second ${{ steps.second.outcome }} ${{ "+sel("two")+" && 'selected' || 'unselected' }}", "second ${{ steps.second.outcome }} selected"),
			want: "選びの式",
		},
		"選びの式を持たない step の行が式を持てば落とす": {
			edit: edit("clean ${{ steps.clean.outcome }} selected", "clean ${{ steps.clean.outcome }} ${{ "+sel("one")+" && 'selected' || 'unselected' }}"),
			want: "選びの欄は selected にします",
		},
		"選びの欄の式を読めなければ落とす": {
			edit: edit("clean ${{ steps.clean.outcome }} selected", "clean ${{ steps.clean.outcome }} ${{ true && 'selected' || 'unselected' }}"),
			want: "行 `clean` の選びの欄 `${{ true && 'selected' || 'unselected' }}` を読めません",
		},
		"部分の step が !cancelled() を持たなければ落とす": {
			edit: edit("if: \"!cancelled() && steps.setup.outcome == 'success' && "+sel("two"), "if: \"steps.setup.outcome == 'success' && "+sel("two")),
			want: "選びが空でも走らないことがあります",
		},
		"部分の step が準備の成否の条件を持たなければ落とす": {
			edit: edit("if: \"!cancelled() && steps.setup.outcome == 'success' && "+sel("two"), "if: \"!cancelled() && "+sel("two")),
			want: "選びが空でも走らないことがあります",
		},
		"部分の step の if: に入力が空なら偽の条件を前に足せば落とす": {
			edit: edit("if: \"!cancelled() && steps.setup.outcome == 'success' && "+sel("two"), "if: \"needs.select.outputs.run != '' && !cancelled() && steps.setup.outcome == 'success' && "+sel("two")),
			want: "選びが空でも走らないことがあります",
		},
		"選びの式が if: の末尾に無ければ落とす": {
			edit: edit("&& "+sel("two")+"\"", "&& "+sel("two")+" && true\""),
			want: "末尾に && で置いてください",
		},
		"選びの式を2つ持つ if: を落とす": {
			edit: edit("&& "+sel("two")+"\"", "&& "+sel("one")+" && "+sel("two")+"\""),
			want: "選びの式を2つ持っています",
		},
		"setup の step が無ければ落とす": {
			edit: edit("        id: setup\n", ""),
			want: "id が setup の step がありません",
		},
		"status の step が判定より前なら落とす": {
			edit: edit("      - name: Clean\n        id: clean\n", "      - name: Status\n        id: status\n        run: \"true\"\n      - name: Clean\n        id: clean\n"),
			want: "判定の step より後ろに置いてください",
		},
		"RESULTS が空なら落とす": {
			edit: func(s string) string {
				i := strings.Index(s, "          RESULTS: |\n")
				j := strings.Index(s, "        run: \"true\"\n      - name: Report")
				return s[:i] + "          RESULTS: \" \"\n" + s[j:]
			},
			want: "RESULTS に行がありません",
		},
		"status を書く step を outcome で読めば落とす": {
			edit: edit("first ${{ steps.first.outcome == 'skipped' && 'skipped' || steps.first.outputs.status || 'missing' }}", "first ${{ steps.first.outcome }}"),
			want: "outputs.status を読む形にします",
		},
		"status を書かない step を status で読めば落とす": {
			edit: edit("second ${{ steps.second.outcome }}", "second ${{ steps.second.outcome == 'skipped' && 'skipped' || steps.second.outputs.status || 'missing' }}"),
			want: "outcome を読む形にします",
		},
		"選びの欄を持つ行が status を飛ばしの読みなしで読めば落とす": {
			edit: edit("first ${{ steps.first.outcome == 'skipped' && 'skipped' || steps.first.outputs.status || 'missing' }}", "first ${{ steps.first.outputs.status || 'missing' }}"),
			want: "skipped と読んでから status を読む形",
		},
		"選びの欄を持つ行が飛ばしを success に読み替えれば落とす": {
			edit: edit("second ${{ steps.second.outcome }}", "second ${{ steps.second.outcome == 'skipped' && 'success' || steps.second.outcome }}"),
			want: "success に読み替えません",
		},
		"判定の step が always() を持たなければ落とす": {
			edit: edit("      - name: Judge the checks\n        if: always()", "      - name: Judge the checks\n        if: success()"),
			want: "か `always()` にします",
		},
		"判定の step の if: が always() を否定すれば落とす": {
			edit: edit("      - name: Judge the checks\n        if: always()", "      - name: Judge the checks\n        if: \"!always()\""),
			want: "か `always()` にします",
		},
		"判定の step の if: が always() に success() を結べば落とす": {
			edit: edit("      - name: Judge the checks\n        if: always()", "      - name: Judge the checks\n        if: always() && success()"),
			want: "か `always()` にします",
		},
		"selected の字面の行が飛ばしを success に読み替えれば落とす": {
			edit: edit("clean ${{ steps.clean.outcome }} selected", "clean ${{ steps.clean.outcome == 'skipped' && 'success' || steps.clean.outcome }} selected"),
			want: "success に読み替えません",
		},
		"結果の欄の無い行を落とす": {
			edit: edit("clean ${{ steps.clean.outcome }} selected", "clean"),
			want: "結果の欄がありません",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := tc.edit(judged)
			require.NotEqual(t, judged, src)
			got, n := judgeFindings("w.yaml", src)
			require.Equal(t, 1, n)
			require.NotEmpty(t, got)
			var msgs []string
			for _, f := range got {
				msgs = append(msgs, f.Message)
			}
			assert.Contains(t, strings.Join(msgs, "\n"), tc.want)
		})
	}
}

func Test_jobJudgeMessages(t *testing.T) {
	t.Parallel()
	setup := judgeStepNode{id: setupID}
	one := judgeStepNode{id: "one"}
	judge := judgeStepNode{name: judgeStep, results: "one ${{ steps.one.outcome }}"}

	assert.Empty(t, jobJudgeMessages([]judgeStepNode{setup, one, judge}, 2))
	assert.Equal(t, []string{"判定の step より前に id が setup の step がありません"},
		jobJudgeMessages([]judgeStepNode{one, judge}, 1), "setup が無ければ落とし、判定より前の step をすべて照らす")
	assert.Equal(t, []string{"step `two` の結果を RESULTS の行が読んでいません"},
		jobJudgeMessages([]judgeStepNode{setup, one, {id: "two"}, judge}, 3))
	assert.Empty(t, jobJudgeMessages([]judgeStepNode{setup, one, judge, {id: "after"}}, 2), "判定の後ろの step は対象にしない")
}

func Test_selectionMessages(t *testing.T) {
	t.Parallel()
	sel := "(needs.select.outputs.run == '' || contains(fromJSON(needs.select.outputs.run), 'b:one'))"
	part := judgeStepNode{id: "one", cond: "!cancelled() && " + sel}

	assert.Empty(t, selectionMessages(resultRow{label: "one", selection: sel, hasSel: true}, part))
	assert.Empty(t, selectionMessages(resultRow{label: "x", selection: "selected", hasSel: true}, judgeStepNode{id: "x"}))
	assert.Empty(t, selectionMessages(resultRow{label: "x"}, judgeStepNode{id: "x"}), "部分を持たない job の行は選びの欄を持たない")
	assert.Len(t, selectionMessages(resultRow{label: "one"}, part), 1)
	assert.Len(t, selectionMessages(resultRow{label: "one", selection: "selected", hasSel: true}, part), 1)
}

func Test_parseResults(t *testing.T) {
	t.Parallel()
	rows, msgs := parseResults("a ${{ steps.a.outcome }}\n\n  b ${{ steps.b.outputs.status || 'missing' }} selected\n")
	assert.Equal(t, []resultRow{{label: "a", ref: "a", kind: kindOutcome}, {label: "b", ref: "b", kind: kindStatus, selection: "selected", hasSel: true}}, rows)
	assert.Equal(t, []string{"RESULTS の行のうち 1 行だけが選びの欄を持っています。持つなら全部の行に置いてください"}, msgs)

	_, msgs = parseResults("")
	assert.Equal(t, []string{"RESULTS に行がありません"}, msgs)
}

func Test_splitResult(t *testing.T) {
	t.Parallel()
	v, s := splitResult("${{ steps.a.outcome }} ${{ x && 'selected' || 'unselected' }}")
	assert.Equal(t, "${{ steps.a.outcome }}", v)
	assert.Equal(t, "${{ x && 'selected' || 'unselected' }}", s)
	v, s = splitResult("success selected")
	assert.Equal(t, "success", v)
	assert.Equal(t, "selected", s)
	v, s = splitResult("${{ steps.a.outcome")
	assert.Equal(t, "${{ steps.a.outcome", v, "閉じない式は結果の欄として残し、形の検査で落とす")
	assert.Empty(t, s)
}

func Test_resultRef(t *testing.T) {
	t.Parallel()
	for value, want := range map[string]resultKind{
		"${{ steps.a.outcome }}":                     kindOutcome,
		"${{ steps.a.outputs.status || 'missing' }}": kindStatus,
		"${{ steps.a.outcome == 'skipped' && 'skipped' || steps.a.outputs.status || 'missing' }}": kindSkipStatus,
		"${{ steps.a.outcome == 'skipped' && 'success' || steps.a.outcome }}":                     kindSkipSuccess,
	} {
		ref, kind, ok := resultRef(value)
		assert.True(t, ok, value)
		assert.Equal(t, "a", ref, value)
		assert.Equal(t, want, kind, value)
	}
	for _, value := range []string{
		"success", "${{ steps.a.conclusion }}", "${{ steps.a.outputs.status }}",
		"${{ steps.a.outcome == 'skipped' && 'success' || steps.b.outcome }}",
		"${{ steps.a.outcome == 'skipped' && 'skipped' || steps.b.outputs.status || 'missing' }}",
	} {
		_, _, ok := resultRef(value)
		assert.False(t, ok, value)
	}
}

func Test_kindMessages(t *testing.T) {
	t.Parallel()
	status := judgeStepNode{id: "s", run: "echo \"status=success\" >> \"$GITHUB_OUTPUT\""}
	plain := judgeStepNode{id: "p", run: "make p"}
	sel := "(needs.select.outputs.run == '' || contains(fromJSON(needs.select.outputs.run), 'b:one'))"

	assert.Empty(t, kindMessages(resultRow{label: "s", kind: kindStatus}, status), "選びの無い job は status の素の形でよい")
	assert.Empty(t, kindMessages(resultRow{label: "s", kind: kindSkipStatus, selection: sel, hasSel: true}, status))
	assert.Empty(t, kindMessages(resultRow{label: "p", kind: kindOutcome, selection: "selected", hasSel: true}, plain))
	assert.Empty(t, kindMessages(resultRow{label: "p", kind: kindSkipSuccess}, plain), "選びの無い job の条件付きの step は読み替えてよい")
	assert.Len(t, kindMessages(resultRow{label: "s", kind: kindOutcome}, status), 1)
	assert.Len(t, kindMessages(resultRow{label: "p", kind: kindStatus}, plain), 1)
	assert.Len(t, kindMessages(resultRow{label: "s", kind: kindStatus, selection: sel, hasSel: true}, status), 1)
	assert.Len(t, kindMessages(resultRow{label: "p", kind: kindSkipSuccess, selection: sel, hasSel: true}, plain), 1)
	assert.Len(t, kindMessages(resultRow{label: "p", kind: kindSkipSuccess, selection: "selected", hasSel: true}, plain), 1)
}

func Test_judgeSteps(t *testing.T) {
	t.Parallel()
	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("steps:\n  - id: a\n    name: A\n    if: x\n    env:\n      RESULTS: r\n  - run: y\n"), &doc))
	got := judgeSteps(doc.Content[0])
	require.Len(t, got, 2)
	assert.Equal(t, judgeStepNode{line: 2, id: "a", name: "A", cond: "x", results: "r"}, got[0])
	require.NoError(t, yaml.Unmarshal([]byte("steps:\n  - run: echo b\n"), &doc))
	assert.Equal(t, "echo b", judgeSteps(doc.Content[0])[0].run)
	assert.Equal(t, judgeStepNode{line: 7, run: "y"}, got[1])
	assert.Nil(t, judgeSteps(nil))
}

func Test_scalar(t *testing.T) {
	t.Parallel()
	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("a: x\nb: [y]\n"), &doc))
	assert.Equal(t, "x", scalar(doc.Content[0], "a"))
	assert.Empty(t, scalar(doc.Content[0], "b"), "スカラーでない値は空")
	assert.Empty(t, scalar(doc.Content[0], "c"))
}

func Test_mapValue(t *testing.T) {
	t.Parallel()
	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("a: x\n"), &doc))
	require.NotNil(t, mapValue(doc.Content[0], "a"))
	assert.Equal(t, "x", mapValue(doc.Content[0], "a").Value)
	assert.Nil(t, mapValue(doc.Content[0], "b"))
	assert.Nil(t, mapValue(nil, "a"))
}

func Test_jobFindings(t *testing.T) {
	t.Parallel()
	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(judged), &doc))
	job := mapValue(mapValue(doc.Content[0], "jobs"), "bundle")
	got, ok := jobFindings("w.yaml", "bundle", job)
	assert.Empty(t, got)
	assert.True(t, ok)

	require.NoError(t, yaml.Unmarshal([]byte("steps:\n  - id: a\n    run: x\n"), &doc))
	got, ok = jobFindings("w.yaml", "plain", doc.Content[0])
	assert.Empty(t, got, "部分も判定も持たない job は見ない")
	assert.False(t, ok)
}

func Test_judgedSteps(t *testing.T) {
	t.Parallel()
	steps := []judgeStepNode{{id: "before"}, {id: setupID}, {id: "a"}, {name: "no id"}, {id: "b"}, {name: judgeStep}}
	judged, order, msgs := judgedSteps(steps, 5)
	assert.Equal(t, []string{"a", "b"}, order)
	assert.Len(t, judged, 2)
	assert.Empty(t, msgs)

	_, order, msgs = judgedSteps([]judgeStepNode{{id: "a"}, {name: judgeStep}, {id: setupID}}, 1)
	assert.Equal(t, []string{"a"}, order, "setup が判定より後ろなら、判定より前を全部照らす")
	assert.Equal(t, []string{"判定の step より前に id が setup の step がありません"}, msgs)
}

func Test_partIfMessages(t *testing.T) {
	t.Parallel()
	sel := "(needs.select.outputs.run == '' || contains(fromJSON(needs.select.outputs.run), 'b:one'))"
	assert.Empty(t, partIfMessages(judgeStepNode{id: "s", cond: partPrefix + sel}))
	assert.Empty(t, partIfMessages(judgeStepNode{id: "s", cond: guard + " && " + partPrefix + sel}))
	assert.Empty(t, partIfMessages(judgeStepNode{id: "s", cond: "always()"}), "選びの式を持たない step は見ない")
	assert.Len(t, partIfMessages(judgeStepNode{id: "s", cond: "x && " + partPrefix + sel}), 1)
}

func Test_rowMessages(t *testing.T) {
	t.Parallel()
	judged := map[string]judgeStepNode{"a": {id: "a"}, "b": {id: "b"}}
	assert.Empty(t, rowMessages([]resultRow{{label: "a", ref: "a"}, {label: "b", ref: "b"}}, judged, []string{"a", "b"}))
	assert.Equal(t, []string{
		"step `a` の結果を2度読んでいます",
		"行 `z` が、setup と判定の間に無い step `z` の結果を読んでいます",
		"step `b` の結果を RESULTS の行が読んでいません",
	}, rowMessages([]resultRow{{label: "a", ref: "a"}, {label: "a2", ref: "a"}, {label: "z", ref: "z"}}, judged, []string{"a", "b"}))
}

func Test_parseRow(t *testing.T) {
	t.Parallel()
	sel := "(needs.select.outputs.run == '' || contains(fromJSON(needs.select.outputs.run), 'b:one'))"
	r, msg := parseRow("a ${{ steps.a.outcome }} ${{ " + sel + " && 'selected' || 'unselected' }}")
	assert.Empty(t, msg)
	assert.Equal(t, resultRow{label: "a", ref: "a", kind: kindOutcome, selection: sel, hasSel: true}, r)
	_, msg = parseRow("a")
	assert.Equal(t, "行 `a` に結果の欄がありません", msg)
	_, msg = parseRow("a success")
	assert.Contains(t, msg, "決まった形")
	_, msg = parseRow("a ${{ steps.a.outcome }} maybe")
	assert.Equal(t, "行 `a` の選びの欄 `maybe` を読めません", msg)
}
