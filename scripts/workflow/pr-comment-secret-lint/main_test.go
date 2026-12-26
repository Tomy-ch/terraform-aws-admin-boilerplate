package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/lintreport"
	"scripts/lib/workflow"
	"scripts/lib/xerrors"
)

// writeWorkflows はリポジトリの実物ではなく一時ディレクトリへ検査対象を組み立てます。
func writeWorkflows(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600))
	}
	return dir
}

// editorconfig-checker-disable -- raw string の fixture は埋め込んだ YAML / シェルの字下げを持つ。撤回: fixture を外部ファイルへ移したとき

const commentingJob = `jobs:
  lint:
    steps:
      - uses: ./.github/actions/upsert-pr-comment
        with:
          github-token: ${{ secrets.GITHUB_TOKEN }}
`

// editorconfig-checker-enable

// maskNote は、違反のメッセージの末尾に付く、生値がコメントに載る理由。
const maskNote = "（マスキングは tee したファイルに効かず、生値が Pull Request のコメントに載ります）"

func Test_run(t *testing.T) {
	t.Parallel()

	t.Run("GITHUB_TOKEN だけなら通る", func(t *testing.T) {
		t.Parallel()
		dir := writeWorkflows(t, map[string]string{"a.yaml": commentingJob})
		var out bytes.Buffer
		require.NoError(t, run([]string{"-workflows", dir}, &out))
		assert.Contains(t, out.String(), "コメント投稿 job 1 件")
	})

	t.Run("正常な workflow があっても、別の workflow を読めなければ落ちる", func(t *testing.T) {
		t.Parallel()
		dir := writeWorkflows(t, map[string]string{"a.yaml": commentingJob})
		require.NoError(t, os.Symlink(filepath.Join(dir, "missing"), filepath.Join(dir, "z.yaml")))
		var out bytes.Buffer
		require.ErrorContains(t, run([]string{"-workflows", dir}, &out), "z.yaml")
	})

	t.Run("他の secret を渡していれば落ちる", func(t *testing.T) {
		t.Parallel()
		// マスキングは runner が log へ捕える経路しか覆わない。tee で書いたバイトは通らず、
		// log でマスクされて見える値が public なコメントに生で載る。
		src := commentingJob + "          token: ${{ secrets.SLACK_TOKEN }}\n"
		dir := writeWorkflows(t, map[string]string{"a.yaml": src})
		var out bytes.Buffer
		err := run([]string{"-workflows", dir}, &out)
		require.Error(t, err)
		assert.Contains(t, out.String(), "`secrets.SLACK_TOKEN`")
	})

	t.Run("workflow 全体の env: もコメント投稿 job へ届く", func(t *testing.T) {
		t.Parallel()
		src := "env:\n  T: ${{ secrets.OTHER }}\n\n" + commentingJob
		dir := writeWorkflows(t, map[string]string{"a.yaml": src})
		var out bytes.Buffer
		err := run([]string{"-workflows", dir}, &out)
		require.Error(t, err)
		assert.Contains(t, out.String(), "workflow 全体に及ぶ")
	})

	t.Run("コメント投稿しない job の secret は対象外", func(t *testing.T) {
		t.Parallel()
		src := commentingJob + "  other:\n    steps:\n      - run: echo ${{ secrets.OTHER }}\n"
		dir := writeWorkflows(t, map[string]string{"a.yaml": src})
		var out bytes.Buffer
		require.NoError(t, run([]string{"-workflows", dir}, &out))
	})

	t.Run("コメント投稿 job が0件なら成功で返さない", func(t *testing.T) {
		t.Parallel()
		dir := writeWorkflows(t, map[string]string{"a.yaml": "jobs:\n  x:\n    runs-on: y\n"})
		var out bytes.Buffer
		err := run([]string{"-workflows", dir}, &out)
		require.Error(t, err)
		assert.True(t, xerrors.Is(err, errNoCommentingJob))
	})
}

func Test_secretReferences(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		text      string
		wantCount int
		wantName  string
	}{
		"属性形":     {text: "x: ${{ secrets.FOO }}", wantCount: 1, wantName: "FOO"},
		"添字形":     {text: `x: ${{ secrets["FOO"] }}`, wantCount: 1, wantName: "FOO"},
		"単引用の添字形": {text: "x: ${{ secrets['FOO'] }}", wantCount: 1, wantName: "FOO"},
		"名前を取れない参照はコンテキスト全体": {text: "x: ${{ toJSON(secrets) }}", wantCount: 1, wantName: ""},
		"GITHUB_TOKEN は許可":   {text: "x: ${{ secrets.GITHUB_TOKEN }}", wantCount: 0},
		"式の外の散文には反応しない":      {text: "# secrets を渡さないこと", wantCount: 0},
		"1行に2つ": {text: "x: ${{ secrets.A }} ${{ secrets.B }}", wantCount: 2, wantName: "A"},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := secretReferences(workflow.Line{Number: 7, Text: tt.text})
			require.Len(t, got, tt.wantCount)
			if tt.wantCount > 0 {
				assert.Equal(t, tt.wantName, got[0].name)
				assert.Equal(t, 7, got[0].number)
			}
		})
	}

	t.Run("式の書き方の差", func(t *testing.T) {
		t.Parallel()

		t.Run("複数行にまたがる式でも中身を見る", func(t *testing.T) {
			t.Parallel()
			// 式は改行を跨げる。行単位で切ってから当てると、跨いだ参照を取り逃がす。
			got := secretReferences(workflow.Line{Number: 1, Text: "x: ${{\n  secrets.FOO\n}}"})
			require.Len(t, got, 1)
			assert.Equal(t, "FOO", got[0].name)
		})

		t.Run("閉じていない式は検査対象にしない", func(t *testing.T) {
			t.Parallel()
			// 構文誤りは actionlint の担当。ここで拾うと、同じ誤りを2箇所が別の言葉で報告する。
			assert.Empty(t, secretReferences(workflow.Line{Number: 1, Text: "x: ${{ secrets.FOO"}))
		})

		t.Run("GITHUB_TOKEN と別 secret が同居しても別 secret だけを返す", func(t *testing.T) {
			t.Parallel()
			got := secretReferences(workflow.Line{Number: 1, Text: "a: ${{ secrets.GITHUB_TOKEN }} b: ${{ secrets.OTHER }}"})
			require.Len(t, got, 1)
			assert.Equal(t, "OTHER", got[0].name)
		})

		t.Run("接頭辞が一致するだけの語を secrets 参照にしない", func(t *testing.T) {
			t.Parallel()
			// `secretsmanager` のような語に反応すると、無関係な式が違反になる。
			assert.Empty(t, secretReferences(workflow.Line{Number: 1, Text: "x: ${{ env.secretsmanager }}"}))
		})

		t.Run("secret を含まない行は空を返す", func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, secretReferences(workflow.Line{Number: 1, Text: "x: ${{ github.sha }}"}))
		})
	})
}

func Test_describeSecret(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "`secrets.FOO`", describeSecret("FOO"))
	assert.Equal(t, "`secrets` コンテキスト全体", describeSecret(""))
}

func Test_scanWorkflow(t *testing.T) {
	t.Parallel()

	t.Run("jobs: を読めなければ found が false", func(t *testing.T) {
		t.Parallel()
		// 検査対象の取り違えを、違反0件と区別する。
		got := scanWorkflow("a.yaml", "on:\n  pull_request:\n")
		assert.False(t, got.found)
		assert.Zero(t, got.commentingJobs)
	})

	t.Run("コメント投稿 job が複数あればすべて数え、各 job の違反を job の順に返してから preamble の違反を返す", func(t *testing.T) {
		t.Parallel()
		src := "env:\n  T: ${{ secrets.PRE }}\n\n" + commentingJob + "          token: ${{ secrets.JOB }}\n" +
			"  b:\n    steps:\n      - uses: ./.github/actions/upsert-pr-comment\n        with:\n          token: ${{ secrets.JOB2 }}\n"
		got := scanWorkflow("a.yaml", src)
		require.True(t, got.found)
		assert.Equal(t, 2, got.commentingJobs)
		assert.Equal(t, []lintreport.Finding{
			{File: "a.yaml", Line: 10, Message: "job `lint` は " + commentAction + " を使うため `secrets.JOB` を渡せません" + maskNote},
			{File: "a.yaml", Line: 15, Message: "job `b` は " + commentAction + " を使うため `secrets.JOB2` を渡せません" + maskNote},
			{File: "a.yaml", Line: 2, Message: "workflow 全体に及ぶ `secrets.PRE` は " + commentAction + " を使う job にも届きます" + maskNote},
		}, got.findings)
	})

	t.Run("コメント投稿 job が無ければ preamble を見ない", func(t *testing.T) {
		t.Parallel()
		// 届く先が無いものを違反として報告すると、直しようのない指摘が残る。
		src := "env:\n  T: ${{ secrets.OTHER }}\n\njobs:\n  a:\n    runs-on: x\n"
		got := scanWorkflow("a.yaml", src)
		require.True(t, got.found)
		assert.Empty(t, got.findings)
	})

	t.Run("違反の行番号は元の行を指す", func(t *testing.T) {
		t.Parallel()
		src := commentingJob + "          token: ${{ secrets.OTHER }}\n"
		got := scanWorkflow("a.yaml", src)
		require.Len(t, got.findings, 1)
		assert.Equal(t, 7, got.findings[0].Line)
		assert.Equal(t, "a.yaml", got.findings[0].File)
	})

	t.Run("jobs: の後ろに来たトップレベルキーも preamble として見る", func(t *testing.T) {
		t.Parallel()
		// jobs: より後ろに書かれた env: も、コメント投稿 job へ届く。
		src := commentingJob + "\nenv:\n  T: ${{ secrets.OTHER }}\n"
		got := scanWorkflow("a.yaml", src)
		require.NotEmpty(t, got.findings)
		assert.Contains(t, got.findings[0].Message, "workflow 全体に及ぶ")
	})

	t.Run("job 本文と preamble の両方に違反があれば、job 本文、preamble の順に返す", func(t *testing.T) {
		t.Parallel()
		src := "env:\n  T: ${{ secrets.PRE }}\n\n" + commentingJob + "          token: ${{ secrets.JOB }}\n"
		got := scanWorkflow("a.yaml", src)
		require.True(t, got.found)
		assert.Equal(t, []lintreport.Finding{
			{File: "a.yaml", Line: 10, Message: "job `lint` は " + commentAction + " を使うため `secrets.JOB` を渡せません" + maskNote},
			{File: "a.yaml", Line: 2, Message: "workflow 全体に及ぶ `secrets.PRE` は " + commentAction + " を使う job にも届きます" + maskNote},
		}, got.findings)
	})

	t.Run("許可された参照とenvの切り分け", func(t *testing.T) {
		t.Parallel()

		t.Run("許可された GITHUB_TOKEN だけなら違反にしない", func(t *testing.T) {
			t.Parallel()
			got := scanWorkflow("a.yaml", commentingJob)
			require.True(t, got.found)
			assert.Empty(t, got.findings)
			assert.Equal(t, 1, got.commentingJobs)
		})

		t.Run("ワークフロー全体の env は別の文言で挙げる", func(t *testing.T) {
			t.Parallel()
			// job 本文の違反と区別できないと、直す場所が分からない。
			got := scanWorkflow("a.yaml", "env:\n  T: ${{ secrets.OTHER }}\n\n"+commentingJob)
			require.Len(t, got.findings, 1)
			assert.Contains(t, got.findings[0].Message, "workflow 全体に及ぶ")
			assert.NotContains(t, got.findings[0].Message, "job `")
		})
	})
}

func Test_scanWorkflow_bodyProducer(t *testing.T) {
	t.Parallel()

	const src = "jobs:\n  scan:\n    steps:\n      - run: make x\n        env:\n          T: ${{ secrets.OTHER }}\n" +
		"  comment:\n    steps:\n      - uses: actions/download-artifact@v8\n        with:\n          artifact-ids: ${{ needs.scan.outputs.body }}\n" +
		"      - uses: ./.github/actions/upsert-pr-comment\n"

	t.Run("本文の artifact を渡す job の secret は違反", func(t *testing.T) {
		t.Parallel()
		got := scanWorkflow("a.yaml", src)
		assert.Equal(t, 1, got.commentingJobs)
		assert.Equal(t, []lintreport.Finding{
			{File: "a.yaml", Line: 6, Message: "job `scan` は " + commentAction + " を使う job へ artifact を渡すため `secrets.OTHER` を渡せません" + maskNote},
		}, got.findings)
	})

	t.Run("見出しのコロンの前に空白のあるコメントの job が、ほかの job の後ろに在っても、渡す job の secret は違反", func(t *testing.T) {
		t.Parallel()
		spaced := strings.Replace(src, "  comment:\n", "  other:\n    steps:\n      - run: x\n  comment :\n", 1)
		require.NotEqual(t, src, spaced)
		got := scanWorkflow("a.yaml", spaced).findings
		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "job `scan` は")
	})

	t.Run("YAML として読めなければ、照らせないことを違反にする", func(t *testing.T) {
		t.Parallel()
		got := scanWorkflow("a.yaml", src+"        with: [\n")
		require.Len(t, got.findings, 1)
		assert.Contains(t, got.findings[0].Message, "YAML として読めず")
	})

	t.Run("コメントしない job が取る artifact の出どころは見ない", func(t *testing.T) {
		t.Parallel()
		other := strings.Replace(src, "      - uses: ./.github/actions/upsert-pr-comment\n", "", 1)
		require.NotEqual(t, src, other)
		assert.Empty(t, scanWorkflow("a.yaml", other).findings)
	})
}

func Test_bodyProducers(t *testing.T) {
	t.Parallel()

	const head = "jobs:\n  comment :\n    steps:\n      - uses: ./.github/actions/upsert-pr-comment\n      - uses: actions/download-artifact@v8\n        with:"
	producers := func(t *testing.T, src string) (map[string]bool, error) {
		t.Helper()
		return bodyProducers(src)
	}

	for name, c := range map[string]struct {
		with string
		want map[string]bool
	}{
		"artifact-ids が名指す job": {"\n          artifact-ids: ${{ needs.repo-lint.outputs.body }}\n", map[string]bool{"repo-lint": true}},
		"引用符付きのキー":              {"\n          \"artifact-ids\" : ${{ needs.a.outputs.x }}\n", map[string]bool{"a": true}},
		"フロースタイル":               {" {\"artifact-ids\": \"${{ needs.a.outputs.x }}\"}\n", map[string]bool{"a": true}},
		"添字形":                   {"\n          artifact-ids: ${{ needs['a'].outputs.x }}\n", map[string]bool{"a": true}},
		"1行に複数の job":            {"\n          artifact-ids: ${{ needs.a.outputs.x }},${{ needs.b.outputs.x }}\n", map[string]bool{"a": true, "b": true}},
		"次の行へ続く値":               {"\n          artifact-ids: >-\n            ${{ needs.a.outputs.x }},\n            ${{ needs.b.outputs.x }}\n          path: ${{ needs.c.outputs.x }}\n", map[string]bool{"a": true, "b": true}},
		"行末のコメントは読まない":          {"\n          artifact-ids: ${{ needs.a.outputs.x }} # needs.b.outputs.x\n", map[string]bool{"a": true}},
		"出力だけを読む job は含めない":     {"\n          status: ${{ needs.scan.outputs.status }}\n", map[string]bool{}},
		"自分の step の出力は含めない":     {"\n          artifact-ids: ${{ steps.up.outputs.artifact-id }}\n", map[string]bool{}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := producers(t, head+c.with)
			require.NoError(t, err)
			assert.Equal(t, c.want, got)
		})
	}

	t.Run("コメントしない job の artifact-ids は読まない", func(t *testing.T) {
		t.Parallel()
		got, err := producers(t, "jobs:\n  a:\n    steps:\n      - with:\n          artifact-ids: ${{ needs.b.outputs.x }}\n")
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("読めない YAML はエラー", func(t *testing.T) {
		t.Parallel()
		_, err := producers(t, "jobs: [\n")
		require.Error(t, err)
	})
}

func Test_usesCommentAction(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		line string
		want bool
	}{
		"素の指定":        {line: "        uses: ./.github/actions/upsert-pr-comment", want: true},
		"二重引用符":       {line: `        uses: "./.github/actions/upsert-pr-comment"`, want: true},
		"行末コメント":      {line: "        uses: ./.github/actions/upsert-pr-comment # なぜ", want: true},
		"別のアクション":     {line: "        uses: ./.github/actions/notify-detail", want: false},
		"名前が前方一致する別物": {line: "        uses: ./.github/actions/upsert-pr-comment-v2", want: false},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			job := workflow.Job{Lines: []workflow.Line{{Number: 1, Text: tt.line}}}
			assert.Equal(t, tt.want, usesCommentAction(job))
		})
	}
}

func Test_secretName(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		rest string
		want string
	}{
		"属性形":       {rest: ".FOO }}", want: "FOO"},
		"属性形の空白":    {rest: " . FOO }}", want: "FOO"},
		"添字形":       {rest: `["FOO"]`, want: "FOO"},
		"添字形の空白":    {rest: `[ "FOO" ]`, want: "FOO"},
		"ハイフンを含む名前": {rest: ".MY-TOKEN }}", want: "MY-TOKEN"},
		"どちらでもない":   {rest: ") }}", want: ""},
		"空":         {rest: "", want: ""},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, secretName(tt.rest))
		})
	}
}

func Test_jobFindings(t *testing.T) {
	t.Parallel()

	t.Run("許可されない参照ごとに job の名前を添えた違反を行の順に返す", func(t *testing.T) {
		t.Parallel()
		job := workflow.Job{ID: "lint", Lines: []workflow.Line{
			{Number: 3, Text: "  token: ${{ secrets.A }}"},
			{Number: 4, Text: "  ok: ${{ secrets.GITHUB_TOKEN }}"},
			{Number: 5, Text: "  token: ${{ secrets.B }}"},
		}}
		got := jobFindings("a.yaml", job, "は "+commentAction+" を使う")
		require.Len(t, got, 2)
		assert.Equal(t, []int{3, 5}, []int{got[0].Line, got[1].Line})
		assert.Equal(t, "a.yaml", got[0].File)
		assert.Contains(t, got[0].Message, "job `lint` は "+commentAction+" を使うため `secrets.A` を渡せません")
		assert.Contains(t, got[1].Message, "`secrets.B`")
	})

	t.Run("1行に異なる参照が2件あれば、同じ行番号で参照の順に両方返す", func(t *testing.T) {
		t.Parallel()
		job := workflow.Job{ID: "lint", Lines: []workflow.Line{{Number: 6, Text: "  t: ${{ secrets.B }}-${{ secrets.A }}"}}}
		assert.Equal(t, []lintreport.Finding{
			{File: "a.yaml", Line: 6, Message: "job `lint` は " + commentAction + " を使うため `secrets.B` を渡せません" + maskNote},
			{File: "a.yaml", Line: 6, Message: "job `lint` は " + commentAction + " を使うため `secrets.A` を渡せません" + maskNote},
		}, jobFindings("a.yaml", job, "は "+commentAction+" を使う"))
	})

	t.Run("許可されない参照が無ければ空を返す", func(t *testing.T) {
		t.Parallel()
		job := workflow.Job{ID: "lint", Lines: []workflow.Line{{Number: 1, Text: "  ok: ${{ secrets.GITHUB_TOKEN }}"}}}
		assert.Empty(t, jobFindings("a.yaml", job, "は "+commentAction+" を使う"))
	})
}

func Test_preambleFindings(t *testing.T) {
	t.Parallel()

	t.Run("許可されない参照ごとに workflow 全体へ及ぶ違反を行の順に返す", func(t *testing.T) {
		t.Parallel()
		preamble := []workflow.Line{
			{Number: 2, Text: "  A: ${{ secrets.A }}"},
			{Number: 3, Text: "  ALL: ${{ toJSON(secrets) }}"},
		}
		got := preambleFindings("a.yaml", preamble)
		require.Len(t, got, 2)
		assert.Equal(t, []int{2, 3}, []int{got[0].Line, got[1].Line})
		assert.Equal(t, "a.yaml", got[0].File)
		assert.Contains(t, got[0].Message, "workflow 全体に及ぶ `secrets.A` は "+commentAction+" を使う job にも届きます")
		assert.Contains(t, got[1].Message, "`secrets` コンテキスト全体")
	})

	t.Run("1行に異なる参照が2件あれば、同じ行番号で参照の順に両方返す", func(t *testing.T) {
		t.Parallel()
		preamble := []workflow.Line{{Number: 2, Text: "  T: ${{ secrets.B }}-${{ toJSON(secrets) }}"}}
		assert.Equal(t, []lintreport.Finding{
			{File: "a.yaml", Line: 2, Message: "workflow 全体に及ぶ `secrets.B` は " + commentAction + " を使う job にも届きます" + maskNote},
			{File: "a.yaml", Line: 2, Message: "workflow 全体に及ぶ `secrets` コンテキスト全体 は " + commentAction + " を使う job にも届きます" + maskNote},
		}, preambleFindings("a.yaml", preamble))
	})

	t.Run("許可されない参照が無ければ空を返す", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, preambleFindings("a.yaml", []workflow.Line{{Number: 1, Text: "  T: ${{ secrets.GITHUB_TOKEN }}"}}))
	})
}
