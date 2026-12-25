package makedecl

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/testenv"
)

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()

	for rel, body := range files {
		path := filepath.Join(root, rel)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
	}
}

func Test_readMakefiles(t *testing.T) {
	t.Parallel()

	t.Run("include を入れ子まで辿り、同じファイルは1度だけ読み、行末のコメントを除く", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, map[string]string{
			"Makefile":          "include .makefiles/a.mk # 行末の注釈\ninclude .makefiles/b.mk\n",
			".makefiles/a.mk":   "A\ninclude .makefiles/x/c.mk\n",
			".makefiles/b.mk":   "B\ninclude .makefiles/x/c.mk\n",
			".makefiles/x/c.mk": "C\n",
		})

		got, err := readMakefiles(root)
		require.NoError(t, err)
		require.Len(t, got, 4)
		assert.Equal(t, makefile{name: ".makefiles/x/c.mk", content: "C\n"}, got[3])
	})

	t.Run(".makefiles が無くても Makefile だけを読む", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, map[string]string{"Makefile": ".PHONY: a ## x\n"})

		got, err := readMakefiles(root)
		require.NoError(t, err)
		assert.Equal(t, []makefile{{name: "Makefile", content: ".PHONY: a ## x\n"}}, got)
	})

	failures := []struct {
		name  string
		files map[string]string
		want  error
	}{
		{name: "Makefile が無ければ ErrRead", files: map[string]string{}, want: ErrRead},
		{
			name:  "include 先が無ければ ErrRead",
			files: map[string]string{"Makefile": "include .makefiles/missing.mk\n"},
			want:  ErrRead,
		},
		{
			name:  "読めなくても進む -include は ErrShape",
			files: map[string]string{"Makefile": "-include .makefiles/a.mk\n", ".makefiles/a.mk": ""},
			want:  ErrShape,
		},
		{
			name:  "sinclude は ErrShape",
			files: map[string]string{"Makefile": "sinclude .makefiles/a.mk\n", ".makefiles/a.mk": ""},
			want:  ErrShape,
		},
		{
			name:  "変数を展開する include は ErrShape",
			files: map[string]string{"Makefile": "include $(DIR)/a.mk\n"},
			want:  ErrShape,
		},
		{
			name:  "glob の include は ErrShape",
			files: map[string]string{"Makefile": "include .makefiles/*.mk\n"},
			want:  ErrShape,
		},
		{
			name:  "木の外を指す include は ErrShape",
			files: map[string]string{"Makefile": "include ../a.mk\n"},
			want:  ErrShape,
		},
		{
			name:  "親そのものを指す include は ErrShape",
			files: map[string]string{"Makefile": "include ..\n"},
			want:  ErrShape,
		},
		{
			name:  "絶対パスの include は ErrShape",
			files: map[string]string{"Makefile": "include /etc/a.mk\n"},
			want:  ErrShape,
		},
		{
			name:  "名前の無い include は ErrShape",
			files: map[string]string{"Makefile": "include  # 空\n"},
			want:  ErrShape,
		},
		{
			name:  "tab で始まる include は ErrShape",
			files: map[string]string{"Makefile": "\tinclude .makefiles/a.mk\n", ".makefiles/a.mk": ""},
			want:  ErrShape,
		},
		{
			name:  "tab で始まる -include も ErrShape",
			files: map[string]string{"Makefile": "\t-include .makefiles/a.mk\n", ".makefiles/a.mk": ""},
			want:  ErrShape,
		},
		{
			name:  "空白で字下げした -include も ErrShape",
			files: map[string]string{"Makefile": "  -include .makefiles/a.mk\n", ".makefiles/a.mk": ""},
			want:  ErrShape,
		},
		{
			name:  "空白で字下げした include の先が無ければ ErrRead",
			files: map[string]string{"Makefile": "  include .makefiles/missing.mk\n"},
			want:  ErrRead,
		},
		{
			name:  "include されていない .mk があれば ErrUnincluded",
			files: map[string]string{"Makefile": "include .makefiles/a.mk\n", ".makefiles/a.mk": "", ".makefiles/x/b.mk": ""},
			want:  ErrUnincluded,
		},
	}
	for _, tc := range failures {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, tc.files)

			_, err := readMakefiles(root)
			require.ErrorIs(t, err, tc.want)
		})
	}

	t.Run("`\\` で継続した include の名前も辿る", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, map[string]string{
			"Makefile":        "include .makefiles/a.mk \\\n\t.makefiles/b.mk\n",
			".makefiles/a.mk": "A\n",
			".makefiles/b.mk": "B\n",
		})

		got, err := readMakefiles(root)
		require.NoError(t, err)
		require.Len(t, got, 3)
		assert.Equal(t, ".makefiles/b.mk", got[2].name)
	})

	t.Run("空白で字下げした include も辿る", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, map[string]string{
			"Makefile":        "ifeq ($(X),y)\n  include .makefiles/a.mk\nendif\n",
			".makefiles/a.mk": "A\n",
		})

		got, err := readMakefiles(root)
		require.NoError(t, err)
		require.Len(t, got, 2)
		assert.Equal(t, ".makefiles/a.mk", got[1].name)
	})

	t.Run(".makefiles を読めなければ、無いとは扱わず ErrRead", func(t *testing.T) {
		t.Parallel()
		testenv.RequireNonRoot(t, "特権実行では権限の無いディレクトリも読めるため検証できない")
		root := t.TempDir()
		writeTree(t, root, map[string]string{"Makefile": ".PHONY: a ## x\n", ".makefiles/a.mk": ""})
		dir := filepath.Join(root, MakefilesDir)
		require.NoError(t, os.Chmod(dir, 0o000))
		t.Cleanup(func() { _ = os.Chmod(dir, 0o750) })

		_, err := readMakefiles(root)
		require.ErrorIs(t, err, ErrRead)
	})

	t.Run("root が無ければ ErrRead", func(t *testing.T) {
		t.Parallel()

		_, err := readMakefiles(filepath.Join(t.TempDir(), "missing"))
		require.ErrorIs(t, err, ErrRead)
	})

	t.Run("木の外を指す symlink の include は ErrRead", func(t *testing.T) {
		t.Parallel()
		outside := t.TempDir()
		writeTree(t, outside, map[string]string{"a.mk": ".PHONY: a ## x\n"})
		root := t.TempDir()
		writeTree(t, root, map[string]string{"Makefile": "include .makefiles/a.mk\n"})
		require.NoError(t, os.MkdirAll(filepath.Join(root, MakefilesDir), 0o750))
		require.NoError(t, os.Symlink(filepath.Join(outside, "a.mk"), filepath.Join(root, MakefilesDir, "a.mk")))

		_, err := readMakefiles(root)
		require.ErrorIs(t, err, ErrRead)
	})
}

func Test_logicalLines(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		content string
		want    []line
	}{
		{name: "空なら空の1行", content: "", want: []line{{no: 1, text: ""}}},
		{
			name:    "継続の無い行はそのまま、行番号は1から",
			content: "a\nb",
			want:    []line{{no: 1, text: "a"}, {no: 2, text: "b"}},
		},
		{
			name:    "`\\` で終わる行は次の行とつなぎ、前後の空白を1つの空白にし、始まりの行番号を持つ",
			content: "x\na:  \\\n\t b \\\n  c\nd",
			want:    []line{{no: 1, text: "x"}, {no: 2, text: "a: b c"}, {no: 5, text: "d"}},
		},
		{
			name:    "偶数個の `\\` で終わる行は継続しない",
			content: "a \\\\\nb",
			want:    []line{{no: 1, text: "a \\\\"}, {no: 2, text: "b"}},
		},
		{
			name:    "最後の行の `\\` はつなぐ先が無いので残す",
			content: "a \\",
			want:    []line{{no: 1, text: "a \\"}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, logicalLines(tc.content))
		})
	}
}

func Test_trimDotSlash(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for in, want := range map[string]string{"./a": "a", ".//./a: b": "a: b", "a/b": "a/b", ".a": ".a"} {
			t.Run(in, func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, want, trimDotSlash(in))
			})
		}
	})
}

func Test_topSemicolon(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for in, want := range map[string]int{": a ; b": 4, ": $(call F,x;y)": -1, ": ${A;B} ; c": 9, ":": -1} {
			t.Run(in, func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, want, topSemicolon(in))
			})
		}
	})
}

func Test_addRecipes(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		out := map[string][]string{"a": {"@before"}}
		addRecipes(out, "a: ; @inline\n\t@tab\n# 注記\n\t@after-comment\nV := 1\n\t@closed\ndefine D\nb:\n\t@body\nendef\nc:\n\t@c\n")
		assert.Equal(t, map[string][]string{
			"a": {"@before", "@inline", "@tab", "@after-comment"},
			"c": {"@c"},
		}, out, "既に在る行の後ろへ足し、代入で閉じ、define の本文は読まない")
	})
}

func Test_defineDepth(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, 0, defineDepth("endef", 1))
		assert.Equal(t, 2, defineDepth("define X", 1), "入れ子の define")
		assert.Equal(t, 1, defineDepth("a: b", 1), "本文の行は深さを変えない")
	})
}

func Test_ruleHead(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			text   string
			name   string
			inline []string
		}{
			{text: "a: dep", name: "a"},
			{text: ".//b: ; @b", name: "b", inline: []string{"@b"}},
			{text: "c: $(call F,x;y)", name: "c"},
			{text: "d:;", name: "d", inline: []string{""}},
			{text: "x: TF := y", name: ""},
			{text: "a b: c", name: ""},
			{text: "V := 1", name: ""},
		}
		for _, tc := range cases {
			t.Run(tc.text, func(t *testing.T) {
				t.Parallel()

				name, inline := ruleHead(tc.text)
				assert.Equal(t, tc.name, name)
				assert.Equal(t, tc.inline, inline)
			})
		}
	})
}

func Test_includedNames(t *testing.T) {
	t.Parallel()

	t.Run("include が名指すファイルを書いた順に正規化して返す", func(t *testing.T) {
		t.Parallel()
		got, err := includedNames("Makefile", "A\ninclude ./.makefiles/a.mk .makefiles/x/../b.mk\n  include .makefiles/c.mk # 注釈\n")
		require.NoError(t, err)
		assert.Equal(t, []string{".makefiles/a.mk", ".makefiles/b.mk", ".makefiles/c.mk"}, got)
	})

	t.Run("include が無ければ nil", func(t *testing.T) {
		t.Parallel()
		got, err := includedNames("Makefile", "all:\n\t@true\n")
		require.NoError(t, err)
		assert.Nil(t, got)
	})

	t.Run("拒む include を持てば ErrShape", func(t *testing.T) {
		t.Parallel()
		_, err := includedNames("Makefile", "include .makefiles/a.mk\n-include .makefiles/b.mk\n")
		require.ErrorIs(t, err, ErrShape)
	})
}

func Test_lineIncludes(t *testing.T) {
	t.Parallel()

	t.Run("include でない行は nil", func(t *testing.T) {
		t.Parallel()
		got, err := lineIncludes("Makefile", line{no: 1, text: "A := include"})
		require.NoError(t, err)
		assert.Nil(t, got)
	})

	t.Run("字下げした include の名前を正規化して返す", func(t *testing.T) {
		t.Parallel()
		got, err := lineIncludes("Makefile", line{no: 1, text: "  include ./a.mk b.mk # c.mk"})
		require.NoError(t, err)
		assert.Equal(t, []string{"a.mk", "b.mk"}, got)
	})

	for name, text := range map[string]string{
		"読めなくても進む include":  "-include a.mk",
		"sinclude":          "sinclude a.mk",
		"tab で始まる include":  "\tinclude a.mk",
		"名前の無い include":     "include # 注釈",
		"展開を要する include":    "include $(X).mk",
		"glob を要する include": "include *.mk",
		"絶対パスの include":     "include /etc/a.mk",
		"外を名指す include":     "include ../a.mk",
		"親そのものの include":    "include x/../..",
	} {
		t.Run(name+"は ErrShape", func(t *testing.T) {
			t.Parallel()
			_, err := lineIncludes("Makefile", line{no: 1, text: text})
			require.ErrorIs(t, err, ErrShape)
		})
	}
}

func Test_checkAllIncluded(t *testing.T) {
	t.Parallel()

	t.Run("MakefilesDir の .mk がすべて辿ったものなら誤りを返さない", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, map[string]string{".makefiles/a.mk": "", ".makefiles/README.md": ""})
		require.NoError(t, checkAllIncluded(os.DirFS(root), map[string]bool{".makefiles/a.mk": true}))
	})

	t.Run("MakefilesDir が無ければ誤りを返さない", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, checkAllIncluded(os.DirFS(t.TempDir()), map[string]bool{}))
	})

	t.Run("辿っていない .mk が在れば ErrUnincluded", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, map[string]string{".makefiles/a.mk": "", ".makefiles/x/b.mk": ""})
		err := checkAllIncluded(os.DirFS(root), map[string]bool{".makefiles/a.mk": true})
		require.ErrorIs(t, err, ErrUnincluded)
		assert.Contains(t, err.Error(), ".makefiles/x/b.mk")
	})

	t.Run("走査できなければ ErrRead", func(t *testing.T) {
		t.Parallel()
		err := checkAllIncluded(deniedFS{}, map[string]bool{})
		require.ErrorIs(t, err, ErrRead)
		assert.NotErrorIs(t, err, ErrUnincluded)
	})
}

// deniedFS は、どの名前を開いても fs.ErrPermission を返す fs.FS。
type deniedFS struct{}

func (deniedFS) Open(string) (fs.File, error) { return nil, fs.ErrPermission }
