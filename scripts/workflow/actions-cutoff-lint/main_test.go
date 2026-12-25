package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/workflow"
	"scripts/lib/xerrors"
)

func writeWorkflows(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600))
	}
	return dir
}

// editorconfig-checker-disable -- raw string の fixture は埋め込んだ YAML / シェルの字下げを持つ。撤回: fixture を外部ファイルへ移したとき

const sound = `jobs:
  lint:
    timeout-minutes: 10
    steps:
      - name: comment
        if: always() && github.event_name == 'pull_request'
        uses: ./.github/actions/upsert-pr-comment
        with:
          title: "${{ steps.x.outputs.title || '## ⚠️ CUT OFF (no result produced)' }}"
`

// judged は、判定の step を持つ job 1つの workflow。判定の照合の所見を持たない。
const judged = `jobs:
  bundle:
    timeout-minutes: 10
    steps:
      - name: Setup
        id: setup
        run: "true"
      - name: First
        id: first
        if: "!cancelled() && steps.setup.outcome == 'success' && (needs.select.outputs.run == '' || contains(fromJSON(needs.select.outputs.run), 'b:one'))"
        run: echo "status=success" >> "$GITHUB_OUTPUT"
      - name: Second
        id: second
        if: "!cancelled() && steps.setup.outcome == 'success' && (needs.select.outputs.run == '' || contains(fromJSON(needs.select.outputs.run), 'b:two'))"
        run: "true"
      - name: Clean
        id: clean
        if: "!cancelled() && steps.setup.outcome == 'success'"
        run: "true"
      - name: Judge the checks
        if: always()
        env:
          RESULTS: |
            first ${{ steps.first.outcome == 'skipped' && 'skipped' || steps.first.outputs.status || 'missing' }} ${{ (needs.select.outputs.run == '' || contains(fromJSON(needs.select.outputs.run), 'b:one')) && 'selected' || 'unselected' }}
            second ${{ steps.second.outcome }} ${{ (needs.select.outputs.run == '' || contains(fromJSON(needs.select.outputs.run), 'b:two')) && 'selected' || 'unselected' }}
            clean ${{ steps.clean.outcome }} selected
        run: "true"
      - name: Report the check status
        id: status
        if: always()
        run: "true"
`

// editorconfig-checker-enable

func Test_run(t *testing.T) {
	t.Parallel()

	t.Run("3点そろっていれば通る", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		require.NoError(t, run([]string{"-workflows", writeWorkflows(t, map[string]string{"a.yaml": sound, "j.yaml": judged})}, &out))
		assert.Contains(t, out.String(), "job 2 件")
		assert.Contains(t, out.String(), "判定の step を持つ job 1 件")
	})

	t.Run("正常な workflow があっても、別の workflow を読めなければ落ちる", func(t *testing.T) {
		t.Parallel()
		dir := writeWorkflows(t, map[string]string{"a.yaml": sound, "j.yaml": judged})
		require.NoError(t, os.Symlink(filepath.Join(dir, "missing"), filepath.Join(dir, "z.yaml")))
		var out bytes.Buffer
		require.ErrorContains(t, run([]string{"-workflows", dir}, &out), "z.yaml")
	})

	t.Run("timeout-minutes が無ければ落ちる", func(t *testing.T) {
		t.Parallel()
		src := "jobs:\n  lint:\n    runs-on: x\n"
		var out bytes.Buffer
		err := run([]string{"-workflows", writeWorkflows(t, map[string]string{"a.yaml": src})}, &out)
		require.Error(t, err)
		assert.Contains(t, out.String(), "timeout-minutes がありません")
	})

	t.Run("reusable workflow 呼び出しは timeout の対象外", func(t *testing.T) {
		t.Parallel()
		// 呼び出し job には timeout-minutes を書けない（invalid key）。scanWorkflow は
		// この job を checkedJobs の分母からも外す。
		src := "jobs:\n  notify:\n    uses: ./.github/workflows/notify.yaml\n" + sound[len("jobs:\n"):]
		var out bytes.Buffer
		require.NoError(t, run([]string{"-workflows", writeWorkflows(t, map[string]string{"a.yaml": src, "j.yaml": judged})}, &out))
	})

	t.Run("コメント投稿ステップに if: が無ければ落ちる", func(t *testing.T) {
		t.Parallel()
		src := "jobs:\n  lint:\n    timeout-minutes: 1\n    steps:\n      - uses: ./.github/actions/upsert-pr-comment\n        with:\n          title: \"## ⚠️ CUT OFF\"\n"
		var out bytes.Buffer
		err := run([]string{"-workflows", writeWorkflows(t, map[string]string{"a.yaml": src})}, &out)
		require.Error(t, err)
		assert.Contains(t, out.String(), "if: がありません")
	})

	t.Run("if: が打ち切りに到達しなければ落ちる", func(t *testing.T) {
		t.Parallel()
		// 理由は main.go の reachesCancelled を参照。
		src := "jobs:\n  lint:\n    timeout-minutes: 1\n    steps:\n      - if: failure()\n        uses: ./.github/actions/upsert-pr-comment\n        with:\n          title: \"## ⚠️ CUT OFF\"\n"
		var out bytes.Buffer
		err := run([]string{"-workflows", writeWorkflows(t, map[string]string{"a.yaml": src})}, &out)
		require.Error(t, err)
		assert.Contains(t, out.String(), "打ち切りに到達しません")
	})

	t.Run("title: に打ち切り見出しが無ければ落ちる", func(t *testing.T) {
		t.Parallel()
		src := "jobs:\n  lint:\n    timeout-minutes: 1\n    steps:\n      - if: always()\n        uses: ./.github/actions/upsert-pr-comment\n        with:\n          title: \"## 結果\"\n"
		var out bytes.Buffer
		err := run([]string{"-workflows", writeWorkflows(t, map[string]string{"a.yaml": src})}, &out)
		require.Error(t, err)
		assert.Contains(t, out.String(), "打ち切り時の見出しがありません")
	})

	t.Run("判定の step の所見を、正しい判定の job と並べても落とす", func(t *testing.T) {
		t.Parallel()
		broken := strings.Replace(judged, "            clean ${{ steps.clean.outcome }} selected\n", "", 1)
		require.NotEqual(t, judged, broken)
		var out bytes.Buffer
		err := run([]string{"-workflows", writeWorkflows(t, map[string]string{"a.yaml": sound, "j.yaml": judged, "k.yaml": broken})}, &out)
		require.Error(t, err)
		assert.Contains(t, out.String(), "k.yaml")
		assert.Contains(t, out.String(), "step `clean` の結果を RESULTS の行が読んでいません")
	})

	t.Run("行で読めても YAML として読めない workflow を落とす", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		err := run([]string{"-workflows", writeWorkflows(t, map[string]string{"j.yaml": judged, "b.yaml": sound + "  x: [\n"})}, &out)
		require.Error(t, err)
		assert.Contains(t, out.String(), "YAML として読めず")
	})

	t.Run("判定の step を持つ job が0件なら落ちる", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		err := run([]string{"-workflows", writeWorkflows(t, map[string]string{"a.yaml": sound})}, &out)
		require.Error(t, err)
		assert.Contains(t, out.String(), errNoJudge.Error())
	})

	t.Run("検査対象の job が0件なら成功で返さない", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		err := run([]string{"-workflows", t.TempDir()}, &out)
		require.Error(t, err)
		assert.True(t, xerrors.Is(err, errNothingChecked))
	})
}

func Test_conditionOf(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		lines []string
		want  string
		wants bool
	}{
		"1行":       {lines: []string{"      - if: always()"}, want: "always()", wants: true},
		"折り畳みスカラー": {lines: []string{"      - if: >-", "          always() &&", "          github.event_name == 'x'"}, want: "always() && github.event_name == 'x'", wants: true},
		"リテラルスカラー": {lines: []string{"      - if: |", "          always()"}, want: "always()", wants: true},
		"if: が無い":  {lines: []string{"      - uses: x"}, wants: false},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			step := workflow.Step{Number: 1}
			for i, text := range tt.lines {
				step.Lines = append(step.Lines, workflow.Line{Number: i + 1, Text: text})
			}
			got, ok := conditionOf(step)
			require.Equal(t, tt.wants, ok)
			if ok {
				assert.Equal(t, tt.want, got.value)
			}
		})
	}

	t.Run("続き行の打ち切り", func(t *testing.T) {
		t.Parallel()

		// 次のキーで続き行の取り込みを止める。止めないと、後続のキーまで条件式に混ざる。
		step := workflow.Step{Number: 1, Lines: []workflow.Line{
			{Number: 1, Text: "      - if: >-"},
			{Number: 2, Text: "          always()"},
			{Number: 3, Text: "        uses: x"},
		}}
		got, ok := conditionOf(step)
		require.True(t, ok)
		assert.Equal(t, "always()", got.value)
		assert.NotContains(t, got.value, "uses")
	})
}

func Test_reachesCancelled(t *testing.T) {
	t.Parallel()

	t.Run("打ち切りに到達する式だけに当たる", func(t *testing.T) {
		t.Parallel()
		assert.True(t, reachesCancelled.MatchString("always()"))
		assert.True(t, reachesCancelled.MatchString("cancelled() || failure()"))
		assert.True(t, reachesCancelled.MatchString("always( )"))
		assert.False(t, reachesCancelled.MatchString("failure()"))
		assert.False(t, reachesCancelled.MatchString("success()"))
	})

	t.Run("式の書き方の差", func(t *testing.T) {
		t.Parallel()

		tests := map[string]struct {
			cond string
			want bool
		}{
			"always()":                      {cond: "always()", want: true},
			"cancelled()":                   {cond: "cancelled()", want: true},
			"空白入りの呼び出し":                     {cond: "always( )", want: true},
			"failure() は cancelled で false": {cond: "failure()", want: false},
			"関数名の大小を問わない":                   {cond: "Always()", want: true},
			"大文字の cancelled":                {cond: "CANCELLED()", want: true},
			"大文字の failure も到達しない":           {cond: "FAILURE()", want: false},
			"success() だけ":                  {cond: "success()", want: false},
			"条件を書かない（暗黙の success()）":        {cond: "", want: false},
			// 接尾辞が一致するだけの識別子を関数呼び出しと見なさない。
			// 見なすと、無関係な式が「打ち切りに到達する」ことになり検査が沈黙する。
			"接尾辞一致の識別子": {cond: "myalways()", want: false},
			"接頭辞に語が続く":  {cond: "notcancelled()", want: false},
		}

		for name, tt := range tests {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, tt.want, reachesCancelled.MatchString(tt.cond))
			})
		}
	})
}

func Test_titleOf(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		lines []string
		want  string
		found bool
	}{
		"素の値":        {lines: []string{"          title: \"## 結果\""}, want: `"## 結果"`, found: true},
		"式":          {lines: []string{"          title: ${{ steps.x.outputs.title }}"}, want: "${{ steps.x.outputs.title }}", found: true},
		"前後の空白を落とす":  {lines: []string{"          title:    x   "}, want: "x", found: true},
		"桁が違えば読まない":  {lines: []string{"        title: x"}, found: false},
		"title: が無い": {lines: []string{"          body-file: /tmp/x"}, found: false},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			step := workflow.Step{Number: 1}
			for i, text := range tt.lines {
				step.Lines = append(step.Lines, workflow.Line{Number: i + 1, Text: text})
			}
			got, ok := titleOf(step)
			require.Equal(t, tt.found, ok)
			if ok {
				assert.Equal(t, tt.want, got.value)
			}
		})
	}
}

func Test_scanWorkflow(t *testing.T) {
	t.Parallel()

	t.Run("jobs: を読めなければ found が false", func(t *testing.T) {
		t.Parallel()
		got := scanWorkflow("a.yaml", "on:\n  pull_request:\n")
		assert.False(t, got.found)
	})

	t.Run("reusable 呼び出しは checkedJobs に数えない", func(t *testing.T) {
		t.Parallel()
		// 分母から外す理由は Test_run の「reusable workflow 呼び出しは timeout の対象外」を参照。
		src := "jobs:\n  notify:\n    uses: ./.github/workflows/notify.yaml\n  lint:\n    timeout-minutes: 1\n"
		got := scanWorkflow("a.yaml", src)
		assert.Equal(t, 1, got.checkedJobs)
		assert.Empty(t, got.findings)
	})

	t.Run("コメント投稿しないステップは checkedSteps に数えない", func(t *testing.T) {
		t.Parallel()
		src := "jobs:\n  lint:\n    timeout-minutes: 1\n    steps:\n      - run: echo x\n      - uses: other\n"
		got := scanWorkflow("a.yaml", src)
		assert.Zero(t, got.checkedSteps)
	})

	t.Run("複数 job にまたがって数える", func(t *testing.T) {
		t.Parallel()
		src := sound + "  b:\n    timeout-minutes: 2\n    steps:\n      - run: x\n"
		got := scanWorkflow("a.yaml", src)
		assert.Equal(t, 2, got.checkedJobs)
		assert.Equal(t, 1, got.checkedSteps)
	})

	t.Run("違反の行番号はステップ内の該当行を指す", func(t *testing.T) {
		t.Parallel()
		src := "jobs:\n  lint:\n    timeout-minutes: 1\n    steps:\n      - if: failure()\n        uses: ./.github/actions/upsert-pr-comment\n        with:\n          title: \"## ⚠️ CUT OFF\"\n"
		got := scanWorkflow("a.yaml", src)
		require.Len(t, got.findings, 1)
		assert.Equal(t, 5, got.findings[0].Line)
	})

	t.Run("同じステップの複数欠落", func(t *testing.T) {
		t.Parallel()

		// if: と title: は別々の問いなので、片方の欠落でもう片方の検査を止めない。
		src := "jobs:\n  lint:\n    timeout-minutes: 1\n    steps:\n      - uses: ./.github/actions/upsert-pr-comment\n"
		got := scanWorkflow("a.yaml", src)
		require.Len(t, got.findings, 2)
		assert.Contains(t, got.findings[0].Message, "if: がありません")
		assert.Contains(t, got.findings[1].Message, "title: がありません")
		assert.Equal(t, 5, got.findings[0].Line)
		assert.Equal(t, 5, got.findings[1].Line)
	})

	t.Run("timeout違反の行番号", func(t *testing.T) {
		t.Parallel()

		// job 見出しの行を指す。違反を直しに行く先がそこだから。
		src := "jobs:\n  a:\n    runs-on: x\n  b:\n    timeout-minutes: 1\n"
		got := scanWorkflow("a.yaml", src)
		require.Len(t, got.findings, 1)
		assert.Equal(t, 2, got.findings[0].Line)
	})
}

func Test_callsReusableWorkflow(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		line string
		want bool
	}{
		"job 直下の uses":   {line: "    uses: ./.github/workflows/x.yaml", want: true},
		"ステップの uses は違う": {line: "      - uses: actions/checkout@abc", want: false},
		"深い桁の uses も違う":  {line: "        uses: actions/checkout@abc", want: false},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			job := workflow.Job{Lines: []workflow.Line{{Number: 1, Text: tt.line}}}
			assert.Equal(t, tt.want, callsReusableWorkflow(job))
		})
	}
}

func Test_cutOffHeading(t *testing.T) {
	t.Parallel()
	assert.True(t, cutOffHeading.MatchString("## ⚠️ X: CUT OFF (no result produced)"))
	assert.True(t, cutOffHeading.MatchString("${{ steps.x.outputs.title || '## CUT OFF' }}"))
	assert.False(t, cutOffHeading.MatchString("## 結果"))
	// 大文字小文字は区別する。表記揺れを許すと、見出しの一致が偶然に頼る。
	assert.False(t, cutOffHeading.MatchString("cut off"))
}

func Test_hasJobTimeout(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		line string
		want bool
	}{
		"job 直下": {line: "    timeout-minutes: 10", want: true},
		"ステップの桁は job のものと誤認しない": {line: "        timeout-minutes: 10", want: false},
		"ステップ先頭キーの桁も誤認しない":      {line: "      - timeout-minutes: 10", want: false},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			job := workflow.Job{Lines: []workflow.Line{{Number: 1, Text: tt.line}}}
			assert.Equal(t, tt.want, hasJobTimeout(job))
		})
	}
}

func Test_callsCommentAction(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		line string
		want bool
	}{
		"ステップ先頭キー": {line: "      - uses: ./.github/actions/upsert-pr-comment", want: true},
		"先頭でない位置":  {line: "        uses: ./.github/actions/upsert-pr-comment", want: true},
		"桁が浅すぎる":   {line: "    uses: ./.github/actions/upsert-pr-comment", want: false},
		"別のアクション":  {line: "        uses: ./.github/actions/notify-detail", want: false},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			step := workflow.Step{Lines: []workflow.Line{{Number: 1, Text: tt.line}}}
			assert.Equal(t, tt.want, callsCommentAction(step))
		})
	}
}

func Test_checkCommentStep(t *testing.T) {
	t.Parallel()

	const (
		usesLine   = "        uses: ./.github/actions/upsert-pr-comment"
		withLine   = "        with:"
		soundTitle = "          title: \"${{ steps.x.outputs.title || '## ⚠️ CUT OFF (no result produced)' }}\""
	)

	// ステップの先頭行を5行目に置く。違反が step.Number を指すのか該当キーの行を指すのかを
	// 区別できる位置にする。
	buildStep := func(lines ...string) workflow.Step {
		step := workflow.Step{Number: 5}
		for i, text := range lines {
			step.Lines = append(step.Lines, workflow.Line{Number: 5 + i, Text: text})
		}
		return step
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("打ち切りに到達する if: と打ち切りの見出しがそろえば違反を返さない", func(t *testing.T) {
			t.Parallel()
			got := checkCommentStep("a.yaml", "lint", buildStep(
				"      - if: always()", usesLine, withLine, soundTitle))
			assert.Empty(t, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		tests := map[string]struct {
			lines    []string
			messages []string
			numbers  []int
		}{
			"if: が無い": {
				lines:    []string{"      - uses: ./.github/actions/upsert-pr-comment", withLine, soundTitle},
				messages: []string{"if: がありません"},
				numbers:  []int{5},
			},
			// if: を先頭以外へ置く。先頭に置くと cond.line が step.Number と一致し、
			// 実装が誤って step.Number を返す退行を区別できない。
			"if: が打ち切りに到達しない": {
				lines:    []string{"      - uses: ./.github/actions/upsert-pr-comment", "        if: failure()", withLine, soundTitle},
				messages: []string{"打ち切りに到達しません"},
				numbers:  []int{6},
			},
			"title: が無い": {
				lines:    []string{"      - if: always()", usesLine, withLine, "          body-file: /tmp/x"},
				messages: []string{"title: がありません"},
				numbers:  []int{5},
			},
			"title: に打ち切りの見出しが無い": {
				lines:    []string{"      - if: always()", usesLine, withLine, "          title: \"## 結果\""},
				messages: []string{"打ち切り時の見出しがありません"},
				numbers:  []int{8},
			},
			"行を1つも持たないステップ": {
				lines:    nil,
				messages: []string{"if: がありません", "title: がありません"},
				numbers:  []int{5, 5},
			},
		}

		for name, tt := range tests {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				got := checkCommentStep("a.yaml", "lint", buildStep(tt.lines...))
				require.Len(t, got, len(tt.messages))
				for i, f := range got {
					assert.Equal(t, "a.yaml", f.File)
					assert.Equal(t, tt.numbers[i], f.Line)
					assert.Contains(t, f.Message, tt.messages[i])
					assert.Contains(t, f.Message, "`lint`")
				}
			})
		}
	})
}

func Test_checkCommentJob(t *testing.T) {
	t.Parallel()

	src := func(head string) string {
		return strings.Replace(sound, "    timeout-minutes: 10\n", "    timeout-minutes: 10\n"+head, 1)
	}
	for name, head := range map[string]string{
		"待つ job が無ければ、job の if: を問わない": "    if: github.event_name == 'pull_request'\n",
		"always() なら通る":    "    needs: [scan]\n    if: always() && github.event_name == 'pull_request'\n",
		"cancelled() なら通る": "    needs: scan\n    if: success() || cancelled()\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, scanWorkflow("a.yaml", src(head)).findings)
		})
	}

	for name, c := range map[string]struct {
		head string
		line int
	}{
		"if: が無ければ、job の行に違反":       {"    needs: [scan]\n", 2},
		"イベントだけの if: は、その行に違反":      {"    needs: [scan]\n    if: github.event_name == 'pull_request'\n", 5},
		"failure() は打ち切りに到達しないので違反": {"    needs: [scan]\n    if: failure()\n", 5},
		"引用符付きの needs も待つ job":      {"    \"needs\": [scan]\n    if: failure()\n", 5},
		"行末のコメントの always() は数えない":   {"    needs: [scan]\n    if: failure() # always()\n", 5},
		"折り畳んだ if: は読まずに違反":         {"    needs: [scan]\n    if: >-\n      always()\n", 5},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := scanWorkflow("a.yaml", src(c.head)).findings
			require.Len(t, got, 1)
			assert.Equal(t, c.line, got[0].Line)
			assert.Contains(t, got[0].Message, "job の if: が打ち切りに到達しません")
		})
	}

	t.Run("コメントしない job の if: は見ない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, scanWorkflow("a.yaml", "jobs:\n  a:\n    timeout-minutes: 1\n    needs: [b]\n    steps:\n      - run: x\n").findings)
	})
}

func Test_reaches(t *testing.T) {
	t.Parallel()

	for value, want := range map[string]bool{
		"always() && x":        true,
		"${{ !cancelled() }}":  true,
		"x == '#' && always()": true,
		"failure()":            false,
		"failure() # always()": false,
		"":                     false,
	} {
		t.Run(value, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, reaches(value))
		})
	}
}
