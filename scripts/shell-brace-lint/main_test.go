package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"terraform-aws-boilerplate/scripts/lib/lintreport"
)

const (
	cleanMake     = "x:\n\t@echo \"$${v}（ok）\"\n"
	cleanShell    = "#!/bin/sh\necho \"${v}（ok）\"\n"
	cleanWorkflow = "on: push\njobs:\n  a:\n    runs-on: ubuntu-latest\n    steps:\n      - run: |\n          echo \"${v}（ok）\"\n"
	cleanAction   = "runs:\n  using: composite\n  steps:\n    - shell: bash\n      run: echo \"${v}（ok）\"\n"
)

// writeTree は root の下に files を書き、root を返します。
func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		path := filepath.Join(root, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
	}
	return root
}

// cleanTree は、3種の対象を持ち、違反の無い木である。
func cleanTree() map[string]string {
	return map[string]string{
		"Makefile":                     cleanMake,
		".makefiles/a/b.mk":            cleanMake,
		".claude/skills/x/run.sh":      cleanShell,
		".github/workflows/a.yaml":     cleanWorkflow,
		".github/actions/b/action.yml": cleanAction,
	}
}

func rootAt(root string) func() (string, error) {
	return func() (string, error) { return root, nil }
}

func Test_run(t *testing.T) {
	t.Parallel()

	t.Run("違反が無ければ成功し、種別ごとの件数と run の件数を報告する", func(t *testing.T) {
		t.Parallel()
		files := cleanTree()
		files[".github/workflows/a.yaml"] = cleanWorkflow + "      - run: 'true'\n      - shell: python\n        run: print(1)\n"
		var out bytes.Buffer
		require.NoError(t, run(rootAt(writeTree(t, files)), &out))
		assert.Contains(t, out.String(), "make 2・シェル 1・YAML 2 ファイル（シェルの run 3 件、ほかの shell 1 件）")
	})
	for name, c := range map[string]struct {
		file, body string
		line       int
	}{
		"make のレシピ":       {".makefiles/a/b.mk", "x:\n\t@echo \"$$cred（試験）\"\n", 2},
		"隠しディレクトリの *.sh":  {".claude/skills/x/run.sh", "#!/bin/sh\necho \"$cred（試験）\"\n", 2},
		"workflow の run":  {".github/workflows/a.yaml", "on: push\njobs:\n  a:\n    runs-on: ubuntu-latest\n    steps:\n      - run: |\n          true\n          echo \"$cred（試験）\"\n", 8},
		"composite の run": {".github/actions/b/action.yml", "runs:\n  using: composite\n  steps:\n    - shell: bash\n      run: echo \"$cred（試験）\"\n", 5},
	} {
		t.Run(name+"の違反で落ち、ファイルと行と名前を組で報告する", func(t *testing.T) {
			t.Parallel()
			files := cleanTree()
			files[c.file] = c.body
			var out bytes.Buffer
			err := run(rootAt(writeTree(t, files)), &out)
			require.ErrorIs(t, err, errFindings)
			want := []lintreport.Finding{finding(c.file, c.line, "cred", kindShell)}
			if c.file == ".makefiles/a/b.mk" {
				want = []lintreport.Finding{finding(c.file, c.line, "cred", kindMake)}
			}
			assert.Equal(t, lintreport.Format(want)+"\n", out.String())
		})
	}
	for name, c := range map[string]struct {
		drop []string
		kind string
	}{
		"make のファイルが0件": {[]string{"Makefile", ".makefiles/a/b.mk"}, "Makefile と *.mk"},
		"*.sh が0件":      {[]string{".claude/skills/x/run.sh"}, "*.sh"},
		"YAML が0件":      {[]string{".github/workflows/a.yaml", ".github/actions/b/action.yml"}, "workflow と action の YAML"},
	} {
		t.Run(name+"なら、違反が無くても足りない種別を名指して落ちる", func(t *testing.T) {
			t.Parallel()
			files := cleanTree()
			for _, f := range c.drop {
				delete(files, f)
			}
			err := run(rootAt(writeTree(t, files)), io.Discard)
			require.ErrorIs(t, err, errNoTargets)
			assert.Contains(t, err.Error(), c.kind)
		})
	}
	t.Run("シェルの run が1件も無ければ落ちる", func(t *testing.T) {
		t.Parallel()
		files := cleanTree()
		files[".github/workflows/a.yaml"] = "on: push\njobs:\n  a:\n    uses: ./x.yaml\n    with:\n      run: echo $x（\n"
		files[".github/actions/b/action.yml"] = "runs:\n  using: composite\n  steps:\n    - shell: pwsh\n      run: echo $x（\n"
		err := run(rootAt(writeTree(t, files)), io.Discard)
		require.ErrorIs(t, err, errNoTargets)
		assert.Contains(t, err.Error(), "シェルの run")
	})
	for name, file := range map[string]string{
		"make": ".makefiles/a/b.mk",
		"シェル":  ".claude/skills/x/run.sh",
		"YAML": ".github/workflows/a.yaml",
	} {
		t.Run("集めた"+name+"の対象を読めなければ、ほかが正常でも落ちる", func(t *testing.T) {
			t.Parallel()
			files := cleanTree()
			delete(files, file)
			root := writeTree(t, files)
			require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(root, file)), 0o750))
			require.NoError(t, os.Symlink(filepath.Join(root, "missing"), filepath.Join(root, file)))
			require.ErrorIs(t, run(rootAt(root), io.Discard), os.ErrNotExist)
		})
	}
	t.Run("YAML を読めなければ落ちる", func(t *testing.T) {
		t.Parallel()
		files := cleanTree()
		files[".github/workflows/a.yaml"] = "jobs: [\n"
		require.ErrorIs(t, run(rootAt(writeTree(t, files)), io.Discard), errYAMLParse)
	})
	t.Run("作業ディレクトリを得られなければ落ちる", func(t *testing.T) {
		t.Parallel()
		err := run(func() (string, error) { return "", os.ErrNotExist }, io.Discard)
		require.ErrorIs(t, err, os.ErrNotExist)
	})
}

func Test_collect(t *testing.T) {
	t.Parallel()

	t.Run("種別ごとに昇順で集め、除外ディレクトリと置き場の外を飛ばす", func(t *testing.T) {
		t.Parallel()
		files := cleanTree()
		for _, f := range []string{"tmp/x.sh", "node_modules/a/x.sh", "vendor/x.sh", ".git/x.sh", "tmp/x.mk",
			"docs/x.yaml", ".github/workflows/sub/x.yaml", ".github/settings/x.json", ".makefiles/README.md"} {
			files[f] = "echo $x（あ）\n"
		}
		files["usecases/a/b.sh"] = cleanShell
		files["other/c.mk"] = cleanMake
		files["ci/d/action.yaml"] = cleanAction
		files[".github/workflows/tools/action.yml"] = cleanAction
		got, err := collect(writeTree(t, files))
		require.NoError(t, err)
		assert.Equal(t, []string{".makefiles/a/b.mk", "Makefile", "other/c.mk"}, got.make)
		assert.Equal(t, []string{".claude/skills/x/run.sh", "usecases/a/b.sh"}, got.shell)
		assert.Equal(t, []string{".github/actions/b/action.yml", ".github/workflows/a.yaml", ".github/workflows/tools/action.yml", "ci/d/action.yaml"}, got.yaml)
	})
	t.Run("root が無ければ落ちる", func(t *testing.T) {
		t.Parallel()
		_, err := collect(filepath.Join(t.TempDir(), "missing"))
		require.ErrorIs(t, err, os.ErrNotExist)
	})
}

func Test_isWorkflow(t *testing.T) {
	t.Parallel()

	t.Run(".github/workflows の直下の YAML だけを workflow とする", func(t *testing.T) {
		t.Parallel()
		assert.True(t, isWorkflow(".github/workflows/a.yaml"))
		assert.True(t, isWorkflow(".github/workflows/a.yml"))
		assert.False(t, isWorkflow(".github/workflows/tools/action.yml"))
		assert.False(t, isWorkflow(".github/workflows/README.md"))
		assert.False(t, isWorkflow("x/.github/workflows/a.yaml"))
	})
}

func Test_isYAML(t *testing.T) {
	t.Parallel()

	t.Run("yaml と yml だけを YAML とする", func(t *testing.T) {
		t.Parallel()
		assert.True(t, isYAML("a.yaml"))
		assert.True(t, isYAML("a.yml"))
		assert.False(t, isYAML("a.json"))
		assert.False(t, isYAML("yaml"))
	})
}

func Test_checkFile(t *testing.T) {
	t.Parallel()

	t.Run("違反をファイルと行と名前の組で返す", func(t *testing.T) {
		t.Parallel()
		root := writeTree(t, map[string]string{"a.sh": "ok\necho $a（\necho $b、$c）\n"})
		got, err := checkFile(root, "a.sh", kindShell)
		require.NoError(t, err)
		assert.Equal(t, []lintreport.Finding{
			finding("a.sh", 2, "a", kindShell), finding("a.sh", 3, "b", kindShell), finding("a.sh", 3, "c", kindShell),
		}, got)
	})
	t.Run("読めなければ落ちる", func(t *testing.T) {
		t.Parallel()
		_, err := checkFile(t.TempDir(), "missing.sh", kindShell)
		require.ErrorIs(t, err, os.ErrNotExist)
	})
}

func Test_checkYAML(t *testing.T) {
	t.Parallel()

	t.Run("1行の run は run の行で、ブロックの run は本文の行で報告する", func(t *testing.T) {
		t.Parallel()
		root := writeTree(t, map[string]string{"action.yml": "runs:\n  steps:\n    - shell: bash\n      run: echo $a（\n    - shell: bash\n      run: |\n        true\n        echo $b（\n"})
		got, n, skipped, err := checkYAML(root, "action.yml")
		require.NoError(t, err)
		assert.Equal(t, 2, n)
		assert.Zero(t, skipped)
		assert.Equal(t, []lintreport.Finding{finding("action.yml", 4, "a", kindShell), finding("action.yml", 8, "b", kindShell)}, got)
	})
	t.Run("workflow の下の action は runs.steps を読む", func(t *testing.T) {
		t.Parallel()
		root := writeTree(t, map[string]string{".github/workflows/tools/action.yml": "runs:\n  steps:\n    - shell: bash\n      run: echo $a（\n"})
		got, n, _, err := checkYAML(root, ".github/workflows/tools/action.yml")
		require.NoError(t, err)
		assert.Equal(t, 1, n)
		assert.Equal(t, []lintreport.Finding{finding(".github/workflows/tools/action.yml", 4, "a", kindShell)}, got)
	})
	t.Run("shell がシェルでない run は見ずに数える", func(t *testing.T) {
		t.Parallel()
		root := writeTree(t, map[string]string{"action.yml": "runs:\n  steps:\n    - shell: python\n      run: print(\"$a（\")\n"})
		got, n, skipped, err := checkYAML(root, "action.yml")
		require.NoError(t, err)
		assert.Zero(t, n)
		assert.Equal(t, 1, skipped)
		assert.Empty(t, got)
	})
	t.Run("読めなければ落ちる", func(t *testing.T) {
		t.Parallel()
		_, _, _, err := checkYAML(t.TempDir(), "missing.yaml")
		require.ErrorIs(t, err, os.ErrNotExist)
	})
	t.Run("YAML として読めなければ落ちる", func(t *testing.T) {
		t.Parallel()
		root := writeTree(t, map[string]string{"action.yml": "a: [\n"})
		_, _, _, err := checkYAML(root, "action.yml")
		require.ErrorIs(t, err, errYAMLParse)
	})
	t.Run("step の形が壊れていれば落ちる", func(t *testing.T) {
		t.Parallel()
		root := writeTree(t, map[string]string{"action.yml": "runs:\n  steps:\n    - run: >\n        echo\n"})
		_, _, _, err := checkYAML(root, "action.yml")
		require.ErrorIs(t, err, errFoldedRun)
	})
}

func Test_singleDocument(t *testing.T) {
	t.Parallel()

	t.Run("1つのドキュメントを返す", func(t *testing.T) {
		t.Parallel()
		doc, err := singleDocument("a", []byte("a: 1\n"))
		require.NoError(t, err)
		assert.Equal(t, "1", field(doc.Content[0], "a").Value)
	})
	t.Run("空なら空のドキュメントを返す", func(t *testing.T) {
		t.Parallel()
		doc, err := singleDocument("a", nil)
		require.NoError(t, err)
		assert.Empty(t, doc.Content)
	})
	t.Run("2つ目のドキュメントがあれば落ちる", func(t *testing.T) {
		t.Parallel()
		_, err := singleDocument("a", []byte("a: 1\n---\nb: 2\n"))
		require.ErrorIs(t, err, errMultipleDocuments)
	})
	t.Run("2つ目のドキュメントが壊れていても落ちる", func(t *testing.T) {
		t.Parallel()
		_, err := singleDocument("a", []byte("a: 1\n---\nb: [\n"))
		require.ErrorIs(t, err, errYAMLParse)
	})
	t.Run("1つ目が壊れていれば落ちる", func(t *testing.T) {
		t.Parallel()
		_, err := singleDocument("a", []byte("a: [\n"))
		require.ErrorIs(t, err, errYAMLParse)
	})
}

func parse(t *testing.T, body string) *yaml.Node {
	t.Helper()
	doc, err := singleDocument("t", []byte(body))
	require.NoError(t, err)
	return doc
}

func Test_shellSteps(t *testing.T) {
	t.Parallel()

	t.Run("workflow の steps の run を、step・job・workflow の順の shell で返す", func(t *testing.T) {
		t.Parallel()
		doc := parse(t, "defaults:\n  run:\n    shell: sh\njobs:\n  a:\n    steps:\n      - run: one\n      - uses: x\n        with:\n          run: not-a-step\n      - shell: python\n        run: two\n  b:\n    defaults:\n      run:\n        shell: pwsh\n    steps:\n      - run: three\n  c:\n    uses: ./r.yaml\n")
		got, err := shellSteps("w", doc, true)
		require.NoError(t, err)
		var pairs [][2]string
		for _, s := range got {
			pairs = append(pairs, [2]string{s.run.Value, s.shell})
		}
		assert.Equal(t, [][2]string{{"one", "sh"}, {"two", "python"}, {"three", "pwsh"}}, pairs)
	})
	t.Run("workflow に defaults が無ければ bash", func(t *testing.T) {
		t.Parallel()
		got, err := shellSteps("w", parse(t, "jobs:\n  a:\n    steps:\n      - run: one\n"), true)
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, "bash", got[0].shell)
	})
	t.Run("action は runs.steps の run を返す", func(t *testing.T) {
		t.Parallel()
		got, err := shellSteps("a", parse(t, "runs:\n  steps:\n    - shell: bash\n      run: one\n"), false)
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, "one", got[0].run.Value)
	})
	t.Run("alias の run は参照先の本文を返す", func(t *testing.T) {
		t.Parallel()
		got, err := shellSteps("a", parse(t, "x: &cmd echo $a（\nruns:\n  steps:\n    - shell: bash\n      run: *cmd\n"), false)
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, "echo $a（", got[0].run.Value)
	})
	for name, body := range map[string]string{"列": "[a]", "真偽値": "true", "数値": "1", "null": "null"} {
		t.Run("run が"+name+"なら落ちる", func(t *testing.T) {
			t.Parallel()
			_, err := shellSteps("a", parse(t, "runs:\n  steps:\n    - run: "+body+"\n"), false)
			require.ErrorIs(t, err, errRunNotString)
		})
	}
	t.Run("タグを付けた折り畳みの run も落ちる", func(t *testing.T) {
		t.Parallel()
		_, err := shellSteps("a", parse(t, "runs:\n  steps:\n    - run: !!str >\n        echo\n"), false)
		require.ErrorIs(t, err, errFoldedRun)
	})
	t.Run("折り畳みの run は落ちる", func(t *testing.T) {
		t.Parallel()
		_, err := shellSteps("a", parse(t, "runs:\n  steps:\n    - run: >-\n        echo\n        $a（\n"), false)
		require.ErrorIs(t, err, errFoldedRun)
	})
	t.Run("steps が無いか列でなければ何も返さない", func(t *testing.T) {
		t.Parallel()
		got, err := shellSteps("a", parse(t, "runs:\n  steps: x\n"), false)
		require.NoError(t, err)
		assert.Empty(t, got)
		got, err = shellSteps("w", parse(t, "jobs: x\n"), true)
		require.NoError(t, err)
		assert.Empty(t, got)
	})
}

func Test_defaultShell(t *testing.T) {
	t.Parallel()

	t.Run("defaults.run.shell を返し、無ければ代わりを返す", func(t *testing.T) {
		t.Parallel()
		doc := parse(t, "defaults:\n  run:\n    shell: sh\n")
		assert.Equal(t, "sh", defaultShell(doc.Content[0], "bash"))
		assert.Equal(t, "bash", defaultShell(parse(t, "a: 1\n").Content[0], "bash"))
	})
}

func Test_field(t *testing.T) {
	t.Parallel()

	t.Run("鍵の値を alias を解いて返し、無いか対応表でなければ nil", func(t *testing.T) {
		t.Parallel()
		root := parse(t, "a: &x 1\nb: *x\nc: [1]\n").Content[0]
		assert.Equal(t, "1", field(root, "b").Value)
		assert.Nil(t, field(root, "z"))
		assert.Nil(t, field(field(root, "c"), "a"))
		assert.Nil(t, field(nil, "a"))
	})
}

func Test_value(t *testing.T) {
	t.Parallel()

	t.Run("alias を参照先へ解き、alias でなければそのまま返す", func(t *testing.T) {
		t.Parallel()
		root := parse(t, "a: &x 1\nb: *x\n").Content[0]
		assert.Equal(t, root.Content[1], value(root.Content[3]))
		assert.Equal(t, root, value(root))
		assert.Nil(t, value(nil))
	})
}

func Test_isShell(t *testing.T) {
	t.Parallel()

	for shell, want := range map[string]bool{
		"bash": true, "sh": true, "bash -e {0}": true, "/bin/sh": true,
		"python": false, "pwsh": false, "": false, "bashx": false,
	} {
		t.Run("「"+shell+"」", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, isShell(shell))
		})
	}
}

func Test_finding(t *testing.T) {
	t.Parallel()

	t.Run("種別に合わせた直し方を書く", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, lintreport.Finding{File: "a", Line: 1, Message: "$x の直後が ASCII の外の文字です。${x} と書く"}, finding("a", 1, "x", kindShell))
		assert.Equal(t, lintreport.Finding{File: "b", Line: 2, Message: "$$x の直後が ASCII の外の文字です。$${x} と書く"}, finding("b", 2, "x", kindMake))
	})
}

func Test_bareRefs(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		text string
		k    kind
		want []ref
	}{
		"シェル: 直後が全角なら返す":                       {`echo "$cred（a）"`, kindShell, []ref{{0, "cred"}}},
		"シェル: 直後が ASCII なら返さない":                {`echo "$cred (a)" $x/$y`, kindShell, nil},
		"シェル: 直後が U+007F なら返さない":               {"echo $x\u007f", kindShell, nil},
		"シェル: 直後が U+0080 なら返す":                 {"echo $x\u0080", kindShell, []ref{{0, "x"}}},
		"シェル: 波括弧があれば返さない":                     {`echo "${cred}（a）"`, kindShell, nil},
		"シェル: 1行に複数あれば順に返す":                    {`echo $a、$b_2。`, kindShell, []ref{{0, "a"}, {0, "b_2"}}},
		"シェル: 行をまたいで行を数える":                     {"echo $a（\necho $b（", kindShell, []ref{{0, "a"}, {1, "b"}}},
		"シェル: シングルクォートの中は返さない":                 {`echo '$cred（a）'`, kindShell, nil},
		"シェル: シングルクォートを閉じた後は返す":                {`echo '$a（' $b（`, kindShell, []ref{{0, "b"}}},
		"シェル: シングルクォートの中の \\ は引用を閉じさせる":        {`echo 'a\' $b（`, kindShell, []ref{{0, "b"}}},
		"シェル: 行をまたぐシングルクォートの中は返さない":            {"echo 'a\n$b（'\necho $c（", kindShell, []ref{{2, "c"}}},
		"シェル: ダブルクォートの中のアポストロフィは引用にしない":        {`echo "don't $a（"`, kindShell, []ref{{0, "a"}}},
		"シェル: \\$ は返さない":                       {`echo "\$cred（a）"`, kindShell, nil},
		"シェル: コメントの中は返さない":                     {`true # $cred（a）`, kindShell, nil},
		"シェル: タブに続くコメントの手前の違反だけを返す":            {"echo $a（\t# $b（", kindShell, []ref{{0, "a"}}},
		"シェル: ; に続くコメントは返さない":                  {`echo ok;# $cred（`, kindShell, nil},
		"シェル: 語の途中の # はコメントにしない":               {`echo a#$b（`, kindShell, []ref{{0, "b"}}},
		"シェル: \\ で逃がした空白の後の # はコメントにしない":       {`echo a\ #$b（`, kindShell, []ref{{0, "b"}}},
		"シェル: ダブルクォートの中の空白に続く # の後も返す":         {`echo "a #$b（"`, kindShell, []ref{{0, "b"}}},
		"シェル: 行をまたぐダブルクォートの中の # の後も返す":         {"echo \"a\n# $b（\"", kindShell, []ref{{1, "b"}}},
		"シェル: $# と ${#x} はコメントにしない":            {`echo $# ${#x} $a（`, kindShell, []ref{{0, "a"}}},
		"シェル: 位置と特殊の変数は返さない":                   {`echo $1あ $?あ $@あ`, kindShell, nil},
		"シェル: $$ の後の名前は PID の後の文字である":          {`echo $$あ $$x（`, kindShell, nil},
		"シェル: $( の中は外の引用と独立に読む":                {`echo "$(printf '%s' '$a（')" "$b（"`, kindShell, []ref{{0, "b"}}},
		"シェル: $( の中の違反を返す":                     {`x="$(echo $a（)"`, kindShell, []ref{{0, "a"}}},
		"シェル: 引用符付きのヒアドキュメントは返さない":             {"cat <<'EOF'\n$a（\nEOF\necho $b（", kindShell, []ref{{3, "b"}}},
		"シェル: 引用符の無いヒアドキュメントの本文を返す":            {"cat <<EOF\n# $a（ 'x'\nEOF\n", kindShell, []ref{{1, "a"}}},
		"シェル: <<- はタブを外した区切り語で閉じる":             {"cat <<-EOF\n\t$a（\n\tEOF\necho $b（", kindShell, []ref{{1, "a"}, {3, "b"}}},
		"シェル: \\ 付きの区切り語は引用符付きと同じ":             {"cat <<\\EOF\n$a（\nEOF\n", kindShell, nil},
		"シェル: <<< の引数はふつうに読み、後の行をヒアドキュメントにしない": {"cat <<< \"$a（\"\necho '$b（'", kindShell, []ref{{0, "a"}}},
		"シェル: 算術の << はヒアドキュメントにしない":            {"echo $((1 << 2))\necho '$a（' \"$b（\"", kindShell, []ref{{1, "b"}}},
		"シェル: $( の中の算術を閉じる )) で $( を閉じない":      {`echo "$(echo $((1 << 2)); echo '$x（')" "$y（"`, kindShell, []ref{{0, "y"}}},
		"シェル: 外のヒアドキュメントは $( の中の改行で読み始めない":     {"cat <<'EOF' \"$(\n  printf '%s' \"$x（\"\n)\"\n$y（\nEOF\n", kindShell, []ref{{1, "x"}}},
		"シェル: $( の中のヒアドキュメントはその改行から読む":         {"v=$(cat <<'EOF'\n$x（\nEOF\n)\necho \"$y（\"", kindShell, []ref{{4, "y"}}},
		"シェル: 区切り語の後の複数行の引用は引数として読む":           {"cat <<'EOF' \"a\n$x（\"\n$y（\nEOF\necho $z（", kindShell, []ref{{1, "x"}, {4, "z"}}},
		"シェル: $( の中のサブシェルの ) で $( を閉じない":       {`echo "$( (true); echo '$x（' )" "$y（"`, kindShell, []ref{{0, "y"}}},
		"シェル: 語の頭で \\ と改行で続けた後の # はコメント":       {"echo \\\n# $x（", kindShell, nil},
		"シェル: 語の途中で \\ と改行で続けた後の # は語の続き":      {"echo a\\\n#$x（", kindShell, []ref{{1, "x"}}},
		"シェル: 空の引用符の区切り語は本文を見ない":               {"cat <<''\n$a（\n\necho $b（", kindShell, []ref{{3, "b"}}},
		"make: $$ の直後が全角なら返す":                  {"\t@echo \"$$cred（a）\"", kindMake, []ref{{0, "cred"}}},
		"make: $ 1つは make の参照として返さない":          {"\t@echo $(X)（ $X（", kindMake, nil},
		"make: $$$$ は PID として返さない":             {"\t@echo $$$$x（", kindMake, nil},
		"make: PID に続く $$ の変数は返す":              {"\t@echo $$$$$$x（", kindMake, []ref{{0, "x"}}},
		"make: \\$$ は返さない":                     {"\t@echo \\$$x（", kindMake, nil},
		"make: コメントの行は返さない":                    {"# $$cred（a）", kindMake, nil},
		"make: 波括弧があれば返さない":                    {"\t@echo $${cred}（a）", kindMake, nil},
		"make: 行末の $ は返さない":                    {"\t@echo $", kindMake, nil},
		"make: 行末の $ の次の行を正しい行で返す":             {"\t@echo $\n\t@echo $$x（", kindMake, []ref{{1, "x"}}},
		"make: 引用の状態を次の行へ持ち越さない":               {"\t@echo \"don't\n\t@echo '$$a（'", kindMake, nil},
		"make: \\ で続く行は引用の状態を持ち越す":             {"\t@echo '\\\n$$a（'", kindMake, nil},
		"make: $$( の中の違反を返す":                   {"\t@x=\"$$(echo $$a（)\"", kindMake, []ref{{0, "a"}}},
		"行の末尾の名前は返さない":                         {`echo $cred`, kindShell, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, bareRefs(c.text, c.k))
		})
	}
}

func Test_heredocAt(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		text string
		want heredoc
		ok   bool
		rest string
	}{
		"裸の区切り語":       {"<<EOF\n", heredoc{delim: "EOF"}, true, "\n"},
		"空白の後の区切り語":    {"<< EOF;", heredoc{delim: "EOF"}, true, ";"},
		"シングルクォート":     {"<<'E F'\n", heredoc{delim: "E F", quoted: true}, true, "\n"},
		"ダブルクォート":      {`<<"EOF"`, heredoc{delim: "EOF", quoted: true}, true, ""},
		"\\ で逃がした区切り語": {`<<\EOF`, heredoc{delim: "EOF", quoted: true}, true, ""},
		"<<- はタブを外す":   {"<<-EOF\n", heredoc{delim: "EOF", stripTabs: true}, true, "\n"},
		"空の引用符の区切り語":   {"<<''\n", heredoc{quoted: true}, true, "\n"},
		"区切り語が無い":      {"<< \n", heredoc{}, false, ""},
		"閉じない引用符":      {"<<'EOF\n", heredoc{}, false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, end, ok := heredocAt(c.text, 2)
			assert.Equal(t, c.ok, ok)
			assert.Equal(t, c.want, got)
			if ok {
				assert.Equal(t, c.rest, c.text[end+1:], "読み終えた位置")
			}
		})
	}
}

func Test_heredocBodies(t *testing.T) {
	t.Parallel()

	t.Run("区切り語の順に本文を読み、次の位置と行と違反を返す", func(t *testing.T) {
		t.Parallel()
		text := "$a（\nA\n$b（\nB\nrest"
		i, line, refs := heredocBodies(text, 0, 5, []heredoc{{delim: "A"}, {delim: "B", quoted: true}})
		assert.Equal(t, "rest", text[i:])
		assert.Equal(t, 9, line)
		assert.Equal(t, []ref{{5, "a"}}, refs)
	})
	t.Run("区切り語が無ければ末尾まで読む", func(t *testing.T) {
		t.Parallel()
		text := "$a（\nx"
		i, line, refs := heredocBodies(text, 0, 0, []heredoc{{delim: "EOF"}})
		assert.Equal(t, len(text), i)
		assert.Equal(t, 2, line)
		assert.Equal(t, []ref{{0, "a"}}, refs)
	})
}

func Test_literalRefs(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		body string
		want []string
	}{
		"引用符もコメントも文字どおりに読む": {`'$a（' # "$b（"`, []string{"a", "b"}},
		"\\$ は返さない":   {`\$a（`, nil},
		"$$ は PID":    {`$$a（`, nil},
		"波括弧があれば返さない": {`${a}（`, nil},
		"行末の名前は返さない":  {`$a`, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, literalRefs(c.body))
		})
	}
}

func Test_identAt(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		line string
		at   int
		want string
	}{
		"英字で始まる名前を返す":            {"$ab_1（", 1, "ab_1"},
		"大文字で始まり大文字を含む名前を最後まで返す": {"$AB_C1（", 1, "AB_C1"},
		"_ で始まる名前を返す":            {"$_x", 1, "_x"},
		"数字で始まれば空":               {"$1x", 1, ""},
		"名前の文字でなければ空":            {"${x}", 1, ""},
		"行の末尾なら空":                {"$", 1, ""},
		"全角の文字は名前に含めない":          {"$xあ", 1, "x"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, identAt(c.line, c.at))
		})
	}
}
