package docrouter

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/testenv"
)

func TestParse(t *testing.T) {
	t.Parallel()

	t.Run("空行とコメントを飛ばし、行番号・glob・文書・理由を読む", func(t *testing.T) {
		t.Parallel()
		got, err := Parse([]byte("# 見出し\n\nmise.toml = docs/a.md # 版の固定\nenv/*/identity/main.tf = docs/b.md, docs/c.md # 立ち上げの例外\n"))
		require.NoError(t, err)
		assert.Equal(t, []Route{
			{Line: 3, Glob: "mise.toml", Docs: []string{"docs/a.md"}, Why: "版の固定"},
			{Line: 4, Glob: "env/*/identity/main.tf", Docs: []string{"docs/b.md", "docs/c.md"}, Why: "立ち上げの例外"},
		}, got)
	})

	for name, tc := range map[string]struct {
		in   string
		want error
	}{
		"空":                {in: "", want: ErrEmpty},
		"空白とコメントだけ":        {in: "  \n# x\n", want: ErrEmpty},
		"= が無い":            {in: "a docs/a.md # x\n", want: ErrLine},
		"理由が無い":            {in: "a = docs/a.md\n", want: ErrLine},
		"理由が空":             {in: "a = docs/a.md #  \n", want: ErrLine},
		"文書が空":             {in: "a =  # x\n", want: ErrLine},
		"連続したカンマ":          {in: "a = docs/a.md,, docs/b.md # x\n", want: ErrLine},
		"末尾のカンマ":           {in: "a = docs/a.md, # x\n", want: ErrLine},
		"正常な行の間の壊れた行":      {in: "a = docs/a.md # x\nbroken\nb = docs/b.md # y\n", want: ErrLine},
		"同じ glob が2行":      {in: "a = docs/a.md # x\na = docs/b.md # y\n", want: ErrDuplicate},
		"絶対パスの glob":       {in: "/a = docs/a.md # x\n", want: ErrPath},
		"外へ出る文書":           {in: "a = ../docs/a.md # x\n", want: ErrPath},
		"正規化されていない文書":      {in: "a = docs/./a.md # x\n", want: ErrPath},
		"不正な UTF-8 の glob": {in: "a\xff = docs/a.md # x\n", want: ErrLine},
	} {
		t.Run(name+"は誤り", func(t *testing.T) {
			t.Parallel()
			_, err := Parse([]byte(tc.in))
			require.ErrorIs(t, err, tc.want)
		})
	}
}

func TestLoad(t *testing.T) {
	t.Parallel()

	t.Run("リポジトリ直下の表を読む", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(root, ".agents", "doc-router"), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(root, File), []byte("a = docs/a.md # x\n"), 0o600))
		got, err := Load(root)
		require.NoError(t, err)
		assert.Len(t, got, 1)
	})

	t.Run("表が無ければエラー", func(t *testing.T) {
		t.Parallel()
		_, err := Load(t.TempDir())
		require.ErrorIs(t, err, os.ErrNotExist)
	})

	t.Run("表が木の外への symlink なら、辿らずに ErrNotRegular", func(t *testing.T) {
		t.Parallel()
		outside := filepath.Join(t.TempDir(), "routes.conf")
		require.NoError(t, os.WriteFile(outside, []byte("a = docs/a.md # x\n"), 0o600))
		root := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(root, ".agents", "doc-router"), 0o700))
		require.NoError(t, os.Symlink(outside, filepath.Join(root, File)))
		_, err := Load(root)
		require.ErrorIs(t, err, ErrNotRegular)
	})
}

func TestReadFile(t *testing.T) {
	t.Parallel()

	t.Run("通常のファイルの中身を返す", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(root, ".agents", "doc-router"), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(root, File), []byte("x"), 0o600))
		got, err := ReadFile(root)
		require.NoError(t, err)
		assert.Equal(t, []byte("x"), got)
	})

	t.Run("表の親のディレクトリが木の外への symlink なら ErrNotRegular", func(t *testing.T) {
		t.Parallel()
		outside := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(outside, "doc-router"), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(outside, "doc-router", "routes.conf"), []byte("x"), 0o600))
		root := t.TempDir()
		require.NoError(t, os.Symlink(outside, filepath.Join(root, ".agents")))
		_, err := ReadFile(root)
		require.ErrorIs(t, err, ErrNotRegular)
	})

	t.Run("通常のファイルでも読めなければ、そのエラー", func(t *testing.T) {
		t.Parallel()
		testenv.RequireNonRoot(t, "root はファイルの権限を無視する")
		root := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(root, ".agents", "doc-router"), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(root, File), []byte("x"), 0o000))
		_, err := ReadFile(root)
		require.ErrorIs(t, err, fs.ErrPermission)
	})

	t.Run("表がディレクトリなら ErrNotRegular", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(root, File), 0o700))
		_, err := ReadFile(root)
		require.ErrorIs(t, err, ErrNotRegular)
	})
}

func TestMatch(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		glob, p string
		want    bool
	}{
		{glob: "mise.toml", p: "mise.toml", want: true},
		{glob: "mise.toml", p: "x/mise.toml"},
		{glob: "env/*/identity/main.tf", p: "env/dev/identity/main.tf", want: true},
		{glob: "usecases/*", p: "usecases/a/b/c.tf", want: true},
		{glob: "usecases/*", p: "usecases/", want: true},
		{glob: "a.b", p: "aXb"},
		{glob: "env/*/identity/main.tf", p: "env/dev/main.tf"},
		{glob: "a/*", p: "a/x\ny", want: true},
	} {
		t.Run(tc.glob+" ~ "+tc.p, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, Match(tc.glob, tc.p))
		})
	}
}

func Test_globRe(t *testing.T) {
	t.Parallel()

	t.Run("* は / を越え、ほかの記号は字面", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, `(?s)^a\.b.*c$`, globRe("a.b*c").String())
	})
}

func Test_lstatNoLink(t *testing.T) {
	t.Parallel()

	t.Run("symlink の無い道なら末尾の情報を返す", func(t *testing.T) {
		t.Parallel()
		root := tree(t, "a/b.md")
		info, err := lstatNoLink(root, "a/b.md")
		require.NoError(t, err)
		assert.True(t, info.Mode().IsRegular())
	})

	t.Run("途中か末尾が symlink なら ErrNotRegular", func(t *testing.T) {
		t.Parallel()
		root := tree(t, "real/b.md")
		require.NoError(t, os.Symlink(filepath.Join(root, "real"), filepath.Join(root, "a")))
		require.NoError(t, os.Symlink(filepath.Join(root, "real", "b.md"), filepath.Join(root, "real", "c.md")))
		for _, p := range []string{"a/b.md", "real/c.md"} {
			_, err := lstatNoLink(root, p)
			require.ErrorIs(t, err, ErrNotRegular, p)
		}
	})

	t.Run("無ければ ErrNotExist", func(t *testing.T) {
		t.Parallel()
		_, err := lstatNoLink(t.TempDir(), "a/b.md")
		require.ErrorIs(t, err, fs.ErrNotExist)
	})
}

func Test_checkRel(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		in string
		ok bool
	}{
		{in: "docs/a.md", ok: true},
		{in: "a", ok: true},
		{in: ""},
		{in: "/a"},
		{in: ".."},
		{in: "../a"},
		{in: "a/../b"},
		{in: "a//b"},
	} {
		t.Run(tc.in, func(t *testing.T) {
			t.Parallel()
			err := checkRel(tc.in)
			if tc.ok {
				require.NoError(t, err)

				return
			}
			require.ErrorIs(t, err, ErrPath)
		})
	}
}
