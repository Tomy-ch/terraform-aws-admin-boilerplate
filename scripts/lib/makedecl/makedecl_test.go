package makedecl_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/makedecl"
)

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()

	for rel, body := range files {
		path := filepath.Join(root, rel)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
	}
}

func TestRead(t *testing.T) {
	t.Parallel()

	t.Run("include を辿った順・ファイルの中の順で、元のファイル名と始まりの行番号を持つ statement を返す", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, map[string]string{
			"Makefile":          "include .makefiles/z.mk\ninclude .makefiles/a.mk\n.PHONY: help\nhelp:\n\t@true\n",
			".makefiles/z.mk":   "hidden: init-z\n",
			".makefiles/a.mk":   "include .makefiles/b/c.mk\ndefine X\nx: y\nendef\n.PHONY: a ## 説明 \\\n  続き\n",
			".makefiles/b/c.mk": "",
		})

		got, err := makedecl.Read(root)
		require.NoError(t, err)
		assert.Equal(t, []makedecl.Statement{
			{File: "Makefile", Line: 1, Text: "include .makefiles/z.mk"},
			{File: "Makefile", Line: 2, Text: "include .makefiles/a.mk"},
			{File: "Makefile", Line: 3, Text: ".PHONY: help"},
			{File: "Makefile", Line: 4, Text: "help:"},
			{File: "Makefile", Line: 6, Text: ""},
			{File: ".makefiles/z.mk", Line: 1, Text: "hidden: init-z"},
			{File: ".makefiles/z.mk", Line: 2, Text: ""},
			{File: ".makefiles/a.mk", Line: 1, Text: "include .makefiles/b/c.mk"},
			{File: ".makefiles/a.mk", Line: 2, Text: "define X"},
			{File: ".makefiles/a.mk", Line: 5, Text: ".PHONY: a ## 説明 続き"},
			{File: ".makefiles/a.mk", Line: 7, Text: ""},
			{File: ".makefiles/b/c.mk", Line: 1, Text: ""},
		}, got)
	})

	t.Run("include されていない .mk があれば、statement を返さず ErrUnincluded", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, map[string]string{
			"Makefile":        "include .makefiles/a.mk\n",
			".makefiles/a.mk": ".PHONY: a ## 説明\n",
			".makefiles/b.mk": ".PHONY: b ## 説明\n",
		})

		got, err := makedecl.Read(root)
		require.ErrorIs(t, err, makedecl.ErrUnincluded)
		assert.Nil(t, got)
	})
}

func TestStatements(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		content string
		want    []makedecl.Statement
	}{
		{
			name:    "recipe の行を除き、空白で字下げした行は残す",
			content: "a:\n\t@b: c\n  d := e",
			want:    []makedecl.Statement{{File: "a.mk", Line: 1, Text: "a:"}, {File: "a.mk", Line: 3, Text: "  d := e"}},
		},
		{
			name:    "define の始まりの行は残し、本文と endef を除く",
			content: "define X\nx: y\nendef\nz:",
			want:    []makedecl.Statement{{File: "a.mk", Line: 1, Text: "define X"}, {File: "a.mk", Line: 4, Text: "z:"}},
		},
		{
			name:    "入れ子の define は数えて閉じる",
			content: "define X\ndefine Y\nendef\nx: y\nendef\nz:",
			want:    []makedecl.Statement{{File: "a.mk", Line: 1, Text: "define X"}, {File: "a.mk", Line: 6, Text: "z:"}},
		},
		{
			name:    "継続した行は始まりの行番号の1行にする",
			content: "x\na: \\\n\tb\nc",
			want: []makedecl.Statement{
				{File: "a.mk", Line: 1, Text: "x"}, {File: "a.mk", Line: 2, Text: "a: b"}, {File: "a.mk", Line: 4, Text: "c"},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, makedecl.Statements("a.mk", tc.content))
		})
	}
}

func TestDefineName(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		text   string
		want   string
		wantOK bool
	}{
		{name: "define の名前を返す", text: "define BODY", want: "BODY", wantOK: true},
		{name: "export と override を前に置いた define も読む", text: "export override define X.Y", want: "X.Y", wantOK: true},
		{name: "define の後の語が無ければ define ではない", text: "define", wantOK: false},
		{name: "代入は define ではない", text: "DEFINE := x", wantOK: false},
		{name: "define で始まる名前の変数は define ではない", text: "defined := x", wantOK: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, ok := makedecl.DefineName(tc.text)
			assert.Equal(t, tc.wantOK, ok)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestDecls(t *testing.T) {
	t.Parallel()

	t.Run("宣言を現れた順に、説明の前後の空白を除き、宣言したファイルと行とともに返す", func(t *testing.T) {
		t.Parallel()
		stmts := append(makedecl.Statements("a.mk", ".PHONY: a ## 説明 A \n.PHONY: help\nhelp:\n"),
			makedecl.Statements("b/c.mk", "X := 1\n.PHONY: d ##説明 D\n.PHONY: e ##\n")...)

		got, err := makedecl.Decls(stmts)
		require.NoError(t, err)
		assert.Equal(t, []makedecl.Decl{
			{Name: "a", Desc: "説明 A", File: "a.mk", Line: 1},
			{Name: "d", Desc: "説明 D", File: "b/c.mk", Line: 2},
			{Name: "e", Desc: "", File: "b/c.mk", Line: 3},
		}, got)
	})

	t.Run("同じ名前を2度宣言すれば、2度目の位置を添えて ErrDuplicate", func(t *testing.T) {
		t.Parallel()
		stmts := append(makedecl.Statements("a.mk", ".PHONY: a ## x\n"), makedecl.Statements("b.mk", "\n.PHONY: a ## y\n")...)

		_, err := makedecl.Decls(stmts)
		require.ErrorIs(t, err, makedecl.ErrDuplicate)
		assert.Contains(t, err.Error(), "b.mk:2")
	})

	empties := []struct {
		name    string
		content string
	}{
		{name: "空のファイルだけなら ErrNoTargets", content: ""},
		{name: "`##` を持たない .PHONY と規則だけなら ErrNoTargets", content: ".PHONY: help\nhelp:\n"},
		{name: "recipe と define の本文の中の宣言の形は数えず ErrNoTargets", content: "x:\n\t.PHONY: a ## x\ndefine B\n.PHONY: b ## y\nendef\n"},
	}
	for _, tc := range empties {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := makedecl.Decls(makedecl.Statements("a.mk", tc.content))
			require.ErrorIs(t, err, makedecl.ErrNoTargets)
		})
	}

	t.Run("statement が無ければ ErrNoTargets", func(t *testing.T) {
		t.Parallel()

		_, err := makedecl.Decls(nil)
		require.ErrorIs(t, err, makedecl.ErrNoTargets)
	})

	shapes := []struct {
		name    string
		content string
	}{
		{name: "名前を2つ並べた宣言は ErrShape", content: ".PHONY: a b ## x\n"},
		{name: "`:` の後の空白が2つの宣言は ErrShape", content: ".PHONY:  a ## x\n"},
		{name: "`##` の前に空白の無い宣言は ErrShape", content: ".PHONY: a## x\n"},
		{name: "`:` の前に空白のある宣言は ErrShape", content: ".PHONY : a ## x\n"},
		{name: "行頭に空白のある宣言は ErrShape", content: " .PHONY: a ## x\n"},
		{name: "継続でつないだ宣言も形が違えば ErrShape", content: ".PHONY: a \\\n b ## x\n"},
		{name: "名前に使えない文字を含む宣言は ErrShape", content: ".PHONY: a.b ## x\n"},
	}
	for _, tc := range shapes {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := makedecl.Decls(makedecl.Statements("a.mk", ".PHONY: ok ## 説明\n"+tc.content))
			require.ErrorIs(t, err, makedecl.ErrShape)
			assert.Contains(t, err.Error(), "a.mk:2")
		})
	}
}

func TestRecipes(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("target を1つだけ持つ規則の recipe の行を、継続をつないで返す", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{
				"Makefile": "include .makefiles/a.mk\n.PHONY: a ## 説明\na:\n\t@echo a \\\n\t  b\n\n# 注記\n\t@echo c\n",
				".makefiles/a.mk": "x: TF := y\nx: dep\n\t$(call RUN,x)\nV := 1\n\t@echo 閉じた後\n" +
					"a b: c\n\t@echo 2つの target\ndefine BODY\nz:\n\t@echo 本文\nendef\nz2:\n\t@true\n",
			})

			got, err := makedecl.Recipes(root)
			require.NoError(t, err)
			assert.Equal(t, map[string][]string{
				"a":  {"@echo a b", "@echo c"},
				"x":  {"$(call RUN,x)"},
				"z2": {"@true"},
			}, got)
		})

		t.Run("規則の見出しの `;` の後ろも recipe の1行目にし、先頭の ./ を外した名前で返す", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{
				"Makefile": ".PHONY: a ## 説明\na: dep ; @inline\n\t@tab\n.//b: ; @b\nc: $(call F,x;y)\n\t@c\nd:;@d\n",
			})

			got, err := makedecl.Recipes(root)
			require.NoError(t, err)
			assert.Equal(t, map[string][]string{
				"a": {"@inline", "@tab"},
				"b": {"@b"},
				"c": {"@c"},
				"d": {"@d"},
			}, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("読めない include は ErrRead", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{"Makefile": "include .makefiles/missing.mk\n"})

			_, err := makedecl.Recipes(root)
			require.ErrorIs(t, err, makedecl.ErrRead)
		})
	})
}
func TestFiles(t *testing.T) {
	t.Parallel()

	t.Run("include を辿った順に、recipe と define の本文を含む中身をそのまま返す", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, map[string]string{
			"Makefile":        "include .makefiles/a.mk\nhelp:\n\t@true\n",
			".makefiles/a.mk": "define X\nx: y\nendef\n",
		})

		got, err := makedecl.Files(root)
		require.NoError(t, err)
		assert.Equal(t, []makedecl.File{
			{Name: "Makefile", Content: "include .makefiles/a.mk\nhelp:\n\t@true\n"},
			{Name: ".makefiles/a.mk", Content: "define X\nx: y\nendef\n"},
		}, got)
	})

	t.Run("include されていない .mk があれば ErrUnincluded", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, map[string]string{"Makefile": "", ".makefiles/a.mk": ""})

		_, err := makedecl.Files(root)
		require.ErrorIs(t, err, makedecl.ErrUnincluded)
	})
}

func TestLines(t *testing.T) {
	t.Parallel()

	got := makedecl.Lines("a \\\n  b\n\tc\nd \\\\\ne")
	assert.Equal(t, []makedecl.Line{{No: 1, Text: "a b"}, {No: 3, Text: "\tc"}, {No: 4, Text: `d \\`}, {No: 5, Text: "e"}}, got)
}
