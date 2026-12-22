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

// cleanTree は、3種の対象を1つずつ持ち、違反の無い木である。
func cleanTree() map[string]string {
	return map[string]string{
		"Makefile":                     cleanMake,
		".makefiles/a/b.mk":            cleanMake,
		".claude/skills/x/run.sh":      cleanShell,
		".github/workflows/a.yaml":     cleanWorkflow,
		".github/actions/b/action.yml": "runs:\n  using: composite\n  steps:\n    - shell: bash\n      run: echo \"${v}（ok）\"\n",
	}
}

func rootAt(root string) func() (string, error) {
	return func() (string, error) { return root, nil }
}

func Test_run(t *testing.T) {
	t.Parallel()

	t.Run("違反が無ければ成功し、種別ごとの件数を報告する", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		require.NoError(t, run(rootAt(writeTree(t, cleanTree())), &out))
		assert.Contains(t, out.String(), "make 2・シェル 1・YAML 2 ファイル（run 2 件）")
	})
	for name, file := range map[string]string{
		"make のレシピ":       ".makefiles/a/b.mk",
		"隠しディレクトリの *.sh":  ".claude/skills/x/run.sh",
		"workflow の run":  ".github/workflows/a.yaml",
		"composite の run": ".github/actions/b/action.yml",
	} {
		t.Run(name+"の違反で落ち、場所を報告する", func(t *testing.T) {
			t.Parallel()
			files := cleanTree()
			switch file {
			case ".makefiles/a/b.mk":
				files[file] = "x:\n\t@echo \"$$cred（試験）\"\n"
			case ".claude/skills/x/run.sh":
				files[file] = "#!/bin/sh\necho \"$cred（試験）\"\n"
			case ".github/workflows/a.yaml":
				files[file] = "on: push\njobs:\n  a:\n    runs-on: ubuntu-latest\n    steps:\n      - run: |\n          true\n          echo \"$cred（試験）\"\n"
			default:
				files[file] = "runs:\n  using: composite\n  steps:\n    - shell: bash\n      run: echo \"$cred（試験）\"\n"
			}
			var out bytes.Buffer
			err := run(rootAt(writeTree(t, files)), &out)
			require.ErrorIs(t, err, errFindings)
			assert.Contains(t, out.String(), file)
			assert.Contains(t, out.String(), "cred")
		})
	}
	t.Run("workflow の違反は、ブロックの本文の行で報告する", func(t *testing.T) {
		t.Parallel()
		files := cleanTree()
		files[".github/workflows/a.yaml"] = "on: push\njobs:\n  a:\n    runs-on: ubuntu-latest\n    steps:\n      - run: |\n          true\n          echo \"$cred（試験）\"\n"
		var out bytes.Buffer
		require.ErrorIs(t, run(rootAt(writeTree(t, files)), &out), errFindings)
		assert.Contains(t, out.String(), ":8  ")
	})
	for name, drop := range map[string][]string{
		"make のファイルが0件": {"Makefile", ".makefiles/a/b.mk"},
		"*.sh が0件":      {".claude/skills/x/run.sh"},
		"YAML が0件":      {".github/workflows/a.yaml", ".github/actions/b/action.yml"},
	} {
		t.Run(name+"なら、違反が無くても落ちる", func(t *testing.T) {
			t.Parallel()
			files := cleanTree()
			for _, f := range drop {
				delete(files, f)
			}
			require.ErrorIs(t, run(rootAt(writeTree(t, files)), io.Discard), errNoTargets)
		})
	}
	t.Run("YAML に run が1件も無ければ落ちる", func(t *testing.T) {
		t.Parallel()
		files := cleanTree()
		files[".github/workflows/a.yaml"] = "on: push\njobs:\n  a:\n    uses: ./x.yaml\n"
		files[".github/actions/b/action.yml"] = "runs:\n  using: node20\n  main: index.js\n"
		require.ErrorIs(t, run(rootAt(writeTree(t, files)), io.Discard), errNoTargets)
	})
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
			"docs/x.yaml", ".github/settings/x.json", "other/x.mk", ".makefiles/README.md"} {
			files[f] = "echo $x（あ）\n"
		}
		files["usecases/a/b.sh"] = cleanShell
		got, err := collect(writeTree(t, files))
		require.NoError(t, err)
		assert.Equal(t, []string{".makefiles/a/b.mk", "Makefile"}, got.make)
		assert.Equal(t, []string{".claude/skills/x/run.sh", "usecases/a/b.sh"}, got.shell)
		assert.Equal(t, []string{".github/actions/b/action.yml", ".github/workflows/a.yaml"}, got.yaml)
	})
	t.Run("root が無ければ落ちる", func(t *testing.T) {
		t.Parallel()
		_, err := collect(filepath.Join(t.TempDir(), "missing"))
		require.ErrorIs(t, err, os.ErrNotExist)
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

	t.Run("行ごとに違反を返す", func(t *testing.T) {
		t.Parallel()
		root := writeTree(t, map[string]string{"a.sh": "ok\necho $a（\necho $b、$c）\n"})
		got, err := checkFile(root, "a.sh", kindShell)
		require.NoError(t, err)
		require.Len(t, got, 3)
		assert.Equal(t, []int{2, 3, 3}, []int{got[0].Line, got[1].Line, got[2].Line})
	})
	t.Run("読めなければ落ちる", func(t *testing.T) {
		t.Parallel()
		_, err := checkFile(t.TempDir(), "missing.sh", kindShell)
		require.ErrorIs(t, err, os.ErrNotExist)
	})
}

func Test_checkYAML(t *testing.T) {
	t.Parallel()

	t.Run("1行の run は run の行で報告する", func(t *testing.T) {
		t.Parallel()
		root := writeTree(t, map[string]string{"a.yaml": "steps:\n  - run: echo $a（\n"})
		got, n, err := checkYAML(root, "a.yaml")
		require.NoError(t, err)
		assert.Equal(t, 1, n)
		require.Len(t, got, 1)
		assert.Equal(t, 2, got[0].Line)
	})
	t.Run("run の外の文字列は見ない", func(t *testing.T) {
		t.Parallel()
		root := writeTree(t, map[string]string{"a.yaml": "name: $a（\nsteps:\n  - run: true\n"})
		got, n, err := checkYAML(root, "a.yaml")
		require.NoError(t, err)
		assert.Equal(t, 1, n)
		assert.Empty(t, got)
	})
	t.Run("読めなければ落ちる", func(t *testing.T) {
		t.Parallel()
		_, _, err := checkYAML(t.TempDir(), "missing.yaml")
		require.ErrorIs(t, err, os.ErrNotExist)
	})
	t.Run("YAML として読めなければ落ちる", func(t *testing.T) {
		t.Parallel()
		root := writeTree(t, map[string]string{"a.yaml": "a: [\n"})
		_, _, err := checkYAML(root, "a.yaml")
		require.ErrorIs(t, err, errYAMLParse)
	})
}

func Test_runBodies(t *testing.T) {
	t.Parallel()

	t.Run("値が文字列の run だけを、入れ子の深さに関わらず返す", func(t *testing.T) {
		t.Parallel()
		var doc yaml.Node
		require.NoError(t, yaml.Unmarshal([]byte("defaults:\n  run:\n    shell: bash\njobs:\n  a:\n    steps:\n      - run: one\n      - uses: x\n      - run: two\n"), &doc))
		var got []string
		for _, n := range runBodies(&doc) {
			got = append(got, n.Value)
		}
		assert.Equal(t, []string{"one", "two"}, got)
	})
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
		line string
		k    kind
		want []string
	}{
		"シェル: 直後が全角なら返す":                {`echo "$cred（a）"`, kindShell, []string{"cred"}},
		"シェル: 直後が ASCII なら返さない":         {`echo "$cred (a)" $x/$y`, kindShell, nil},
		"シェル: 波括弧があれば返さない":              {`echo "${cred}（a）"`, kindShell, nil},
		"シェル: 1行に複数あれば順に返す":             {`echo $a、$b_2。`, kindShell, []string{"a", "b_2"}},
		"シェル: シングルクォートの中は返さない":          {`echo '$cred（a）'`, kindShell, nil},
		"シェル: ダブルクォートの中のアポストロフィは引用にしない": {`echo "don't $a（"`, kindShell, []string{"a"}},
		"シェル: \\$ は返さない":                {`echo "\$cred（a）"`, kindShell, nil},
		"シェル: コメントの中は返さない":              {`true # $cred（a）`, kindShell, nil},
		"シェル: $# と ${#x} はコメントにしない":     {`echo $# ${#x} $a（`, kindShell, []string{"a"}},
		"シェル: 位置と特殊の変数は返さない":            {`echo $1あ $?あ $@あ`, kindShell, nil},
		"シェル: $$ の後の名前は PID の後の文字である":   {`echo $$あ $$x（`, kindShell, nil},
		"make: $$ の直後が全角なら返す":           {"\t@echo \"$$cred（a）\"", kindMake, []string{"cred"}},
		"make: $ 1つは make の参照として返さない":   {"\t@echo $(X)（ $X（", kindMake, nil},
		"make: $$$$ は PID として返さない":      {"\t@echo $$$$x（", kindMake, nil},
		"make: \\$$ は返さない":              {"\t@echo \\$$x（", kindMake, nil},
		"make: コメントの行は返さない":             {"# $$cred（a）", kindMake, nil},
		"make: 波括弧があれば返さない":             {"\t@echo $${cred}（a）", kindMake, nil},
		"行の末尾の名前は返さない":                  {`echo $cred`, kindShell, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, bareRefs(c.line, c.k))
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
		"英字で始まる名前を返す":   {"$ab_1（", 1, "ab_1"},
		"_ で始まる名前を返す":   {"$_x", 1, "_x"},
		"数字で始まれば空":      {"$1x", 1, ""},
		"名前の文字でなければ空":   {"${x}", 1, ""},
		"行の末尾なら空":       {"$", 1, ""},
		"全角の文字は名前に含めない": {"$xあ", 1, "x"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, identAt(c.line, c.at))
		})
	}
}
