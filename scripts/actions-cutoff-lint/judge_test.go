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

	t.Run("RESULTS を持たない同じ名前の step は数えない", func(t *testing.T) {
		t.Parallel()
		src := "jobs:\n  gate:\n    steps:\n      - name: Judge the checks\n        run: make x\n"
		got, n := judgeFindings("w.yaml", src)
		assert.Empty(t, got)
		assert.Zero(t, n)
	})

	t.Run("YAML として読めなければ数えない", func(t *testing.T) {
		t.Parallel()
		got, n := judgeFindings("w.yaml", "jobs: [\n")
		assert.Empty(t, got)
		assert.Zero(t, n)
	})

	edit := func(from, to string) func(string) string {
		return func(s string) string { return strings.Replace(s, from, to, 1) }
	}
	sel := func(part string) string {
		return "(inputs.selected == '' || contains(fromJSON(inputs.selected), 'b:" + part + "'))"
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
			want: "選びの欄",
		},
		"部分の step が !cancelled() を持たなければ落とす": {
			edit: edit("if: \"!cancelled() && steps.setup.outcome == 'success' && "+sel("two"), "if: \"steps.setup.outcome == 'success' && "+sel("two")),
			want: "前の部分が落ちると走りません",
		},
		"部分の step が準備の成否の条件を持たなければ落とす": {
			edit: edit("if: \"!cancelled() && steps.setup.outcome == 'success' && "+sel("two"), "if: \"!cancelled() && "+sel("two")),
			want: "前の部分が落ちると走りません",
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
	sel := "(inputs.selected == '' || contains(fromJSON(inputs.selected), 'b:one'))"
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
	assert.Equal(t, []resultRow{{label: "a", ref: "a"}, {label: "b", ref: "b", selection: "selected", hasSel: true}}, rows)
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
	for value, want := range map[string]string{
		"${{ steps.a.outcome }}":                                              "a",
		"${{ steps.a.outputs.status || 'missing' }}":                          "a",
		"${{ steps.a.outcome == 'skipped' && 'success' || steps.a.outcome }}": "a",
	} {
		got, ok := resultRef(value)
		assert.True(t, ok, value)
		assert.Equal(t, want, got, value)
	}
	for _, value := range []string{"success", "${{ steps.a.conclusion }}", "${{ steps.a.outputs.status }}", "${{ steps.a.outcome == 'skipped' && 'success' || steps.b.outcome }}"} {
		_, ok := resultRef(value)
		assert.False(t, ok, value)
	}
}

func Test_judgeSteps(t *testing.T) {
	t.Parallel()
	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("steps:\n  - id: a\n    name: A\n    if: x\n    env:\n      RESULTS: r\n  - run: y\n"), &doc))
	got := judgeSteps(doc.Content[0])
	require.Len(t, got, 2)
	assert.Equal(t, judgeStepNode{line: 2, id: "a", name: "A", cond: "x", results: "r"}, got[0])
	assert.Equal(t, judgeStepNode{line: 7}, got[1])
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
