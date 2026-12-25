package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/gitenv"
	"scripts/lib/xerrors"

	"scripts/lib/testenv"
)

const goodDecl = `[[exempt]]
path = "CLAUDE.md"
reason = "参照だけ"

[[pending]]
paths = ["todo/**"]
expires = "2027-01-31"
reason = "未訳"
`

var today = func() time.Time { return time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC) }

// repo は宣言と files（パスから中身）を書いた木を作り、root を返します。
func repo(t *testing.T, declBody string, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	write(t, root, declFile, declBody)
	for f, body := range files {
		write(t, root, f, body)
	}

	return root
}

func write(t *testing.T, root, rel, body string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o700))
	require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
}

// goodFiles は goodDecl の下で問題の無い木: 対が3組（a/SKILL.md と、そのリンクの指し先の b/README.md・a/c.md）、免除が1件、
// 猶予が1件。
func goodFiles() map[string]string {
	return map[string]string{
		"CLAUDE.md":      "@AGENTS.md\n",
		"a/SKILL.md":     pairDoc,
		"a/SKILL.ja.md":  pairJa,
		"a/c.md":         "# C\n",
		"a/c.ja.md":      "> このファイルは `c.md`（正本・英語）の日本語の訳です。\n\n# シー\n",
		"b/README.md":    "# B\n\n## Usage\n",
		"b/README.ja.md": "> このファイルは `README.md`（正本・英語）の日本語の訳です。\n\n# ビー\n\n## 使い方\n",
		"todo/x.md":      "# x\n",
		"other.txt":      "x\n",
	}
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}

	return out
}

func fixed(files ...string) lister {
	return func(string) ([]string, error) { return files, nil }
}

func Test_run(t *testing.T) {
	t.Parallel()

	t.Run("git の木で問題が無ければ、文書と対と免除と猶予の数を出して 0", func(t *testing.T) {
		t.Parallel()
		files := goodFiles()
		root := repo(t, goodDecl, files)
		gitInit(t, root, keys(files)...)
		write(t, root, "untracked/y.md", "# 未追跡は問わない\n")
		var out bytes.Buffer
		err := run([]string{"-root", root}, &out, gitLsFiles, parseDecl, today)
		require.NoError(t, err)
		assert.Equal(t, 0, exitCode(err))
		assert.Equal(t, "✅ doc-pair-lint: 文書 5 件のうち、対 3 組を照らし、免除 1 件・未訳の猶予 1 件に問題はありません。リポジトリの中を指すリンク 4 本が解決します\n", out.String())
	})

	t.Run("追跡されているのに作業ツリーに無い猶予の文書は、読めないものとして 2", func(t *testing.T) {
		t.Parallel()
		files := goodFiles()
		root := repo(t, goodDecl, files)
		gitInit(t, root, keys(files)...)
		require.NoError(t, os.Remove(filepath.Join(root, "todo", "x.md")))
		err := run([]string{"-root", root}, io.Discard, gitLsFiles, parseDecl, today)
		require.ErrorIs(t, err, errRead)
		assert.Equal(t, 2, exitCode(err))
	})

	t.Run("追跡されている文書が symlink なら、読めないものとして 2", func(t *testing.T) {
		t.Parallel()
		files := goodFiles()
		root := repo(t, goodDecl, files)
		require.NoError(t, os.Remove(filepath.Join(root, "todo", "x.md")))
		require.NoError(t, os.Symlink("../CLAUDE.md", filepath.Join(root, "todo", "x.md")))
		err := run([]string{"-root", root}, io.Discard, fixed(append(keys(files), declFile)...), parseDecl, today)
		require.ErrorIs(t, err, errRead)
	})

	for name, tc := range map[string]struct {
		decl  string
		edit  func(map[string]string)
		want  string
		clock func() time.Time
	}{
		"訳の無い文書": {
			edit: func(f map[string]string) { f["d/README.md"] = "# d\n" },
			want: "d/README.md: 訳 d/README.ja.md がありません（免除にも未訳の猶予にも当たりません）",
		},
		"正本の無い訳": {
			edit: func(f map[string]string) { f["c/README.ja.md"] = "> README.md の訳\n" },
			want: "c/README.ja.md: 正本 c/README.md がありません",
		},
		"訳を持つ免除の文書": {
			edit: func(f map[string]string) { f["CLAUDE.ja.md"] = "> CLAUDE.md の訳\n\n@AGENTS.md\n" },
			want: "CLAUDE.md: 免除（" + declFile + " 1 行目）の文書が訳 CLAUDE.ja.md を持ちます",
		},
		"どの文書にも当たらない免除": {
			decl: goodDecl + "\n[[exempt]]\npath = \"gone/*.md\"\nreason = \"r\"\n",
			want: declFile + " 10 行目: 免除 \"gone/*.md\" はどの文書にも当たりません",
		},
		"訳の無い文書に当たらない猶予": {
			edit: func(f map[string]string) { f["todo/x.ja.md"] = "> `x.md` の訳\n\n# x\n" },
			want: declFile + " 5 行目: 未訳の猶予 \"todo/**\" は、訳の無い（免除でない）文書に当たりません",
		},
		"期限を過ぎた猶予": {
			clock: func() time.Time { return time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC) },
			want:  "未訳の猶予の期限 2027-01-31 を過ぎています（今日 2027-02-01）",
		},
		"理由の無い免除": {
			decl: strings.Replace(goodDecl, "reason = \"参照だけ\"\n", "", 1),
			want: declFile + " 1 行目: 免除に reason がありません",
		},
		"同じ path の2度の宣言": {
			decl: goodDecl + "\n[[exempt]]\npath = \"CLAUDE.md\"\nreason = \"r\"\n",
			want: "path \"CLAUDE.md\" は 1 行目の表でも宣言されています",
		},
		"front matter を持つ訳": {
			edit: func(f map[string]string) { f["a/SKILL.ja.md"] = "---\nname: x\n---\n" + pairJa },
			want: "a/SKILL.ja.md: 訳が front matter",
		},
		"注記の無い訳": {
			edit: func(f map[string]string) { f["a/SKILL.ja.md"] = strings.SplitN(pairJa, "\n\n", 2)[1] },
			want: "a/SKILL.ja.md: 訳の最初の空でない行が、正本 SKILL.md を名指す引用",
		},
		"ほかのファイルの無いアンカーへのリンク": {
			edit: func(f map[string]string) { f["todo/x.md"] = "# x\n\n[a](../b/README.md#nope)\n" },
			want: "todo/x.md:3: リンク \"../b/README.md#nope\" のアンカー \"#nope\" が、\"b/README.md\" の見出しにも明示のアンカーにもありません",
		},
		"同じ文書の無いアンカーへのリンク": {
			edit: func(f map[string]string) { f["todo/x.md"] = "# x\n\n[a](#nope)\n" },
			want: "todo/x.md:3: リンク \"#nope\" のアンカー \"#nope\" が、\"todo/x.md\" の見出しにも明示のアンカーにもありません",
		},
		"パスの無いリンク": {
			edit: func(f map[string]string) { f["todo/x.md"] = "# x\n\n[a](gone.md#x)\n" },
			want: "todo/x.md:3: リンク \"gone.md#x\" の指し先 \"todo/gone.md\" が、追跡されたファイルにもディレクトリにもありません",
		},
		"リポジトリの外へ出るリンク": {
			edit: func(f map[string]string) { f["todo/x.md"] = "# x\n\n[a](../../x.md)\n" },
			want: "todo/x.md:3: リンク \"../../x.md\" の指し先がリポジトリの外へ出ます",
		},
		"%xx を戻せない指し先": {
			edit: func(f map[string]string) { f["todo/x.md"] = "# x\n\n[a](%zz.md)\n" },
			want: "todo/x.md:3: リンク \"%zz.md\" の指し先の %xx を戻せません",
		},
		"%xx を戻せないアンカー": {
			edit: func(f map[string]string) { f["todo/x.md"] = "# x\n\n[a](../b/README.md#%zz)\n" },
			want: "todo/x.md:3: リンク \"../b/README.md#%zz\" のアンカーの %xx を戻せません",
		},
		"参照の定義の定まらない文書": {
			edit: func(f map[string]string) { f["todo/x.md"] = "[x][<!-- a]\n[y][<!-- a]\n~~~\n-->\n[<!-- a]: a.md\n" },
			want: "todo/x.md: 参照の定義が定まらないので、リンクを照らせません",
		},
		"訳の残した日本語のアンカー": {
			edit: func(f map[string]string) {
				f["a/SKILL.ja.md"] = strings.Replace(pairJa, "(../b/README.md#usage)", "(../b/README.md#使い方)", 1)
			},
			want: "a/SKILL.ja.md: リンクのアンカーの並びが食い違います",
		},
		"見出しの食い違う対": {
			edit: func(f map[string]string) {
				f["a/SKILL.ja.md"] = strings.Replace(pairJa, "## 使い方", "### 使い方", 1)
			},
			want: "a/SKILL.ja.md: 見出しの階層の並びが食い違います",
		},
	} {
		t.Run(name+"は errFindings（終了コード 1）", func(t *testing.T) {
			t.Parallel()
			files := goodFiles()
			if tc.edit != nil {
				tc.edit(files)
			}
			d := goodDecl
			if tc.decl != "" {
				d = tc.decl
			}
			clock := today
			if tc.clock != nil {
				clock = tc.clock
			}
			root := repo(t, d, files)
			err := run([]string{"-root", root}, &bytes.Buffer{}, fixed(keys(files)...), parseDecl, clock)
			require.ErrorIs(t, err, errFindings)
			assert.Equal(t, 1, exitCode(err))
			assert.Contains(t, err.Error(), tc.want)
		})
	}

	t.Run("問題をすべて挙げ、件数を添える", func(t *testing.T) {
		t.Parallel()
		files := goodFiles()
		files["d/README.md"] = "# d\n"
		files["c/README.ja.md"] = "> README.md\n"
		err := run([]string{"-root", repo(t, goodDecl, files)}, &bytes.Buffer{}, fixed(keys(files)...), parseDecl, today)
		require.ErrorIs(t, err, errFindings)
		assert.Contains(t, err.Error(), "2 件")
		assert.Contains(t, err.Error(), "d/README.md: 訳")
		assert.Contains(t, err.Error(), "c/README.ja.md: 正本")
	})

	t.Run("解決するリンクの形は、問題にしない", func(t *testing.T) {
		t.Parallel()
		files := goodFiles()
		files["todo/x.md"] = "# x\n\n## Dup\n\n## Dup\n\n<a id=\"pin\"></a>\n\n" +
			"[a](#dup-1) [b](#pin) [c](../b/README.md#USAGE) [d](../b) [e](/todo/x.md#x) [f](https://e.example/#z) " +
			"[g](../other.txt#L1) [h](%2E%2E/b/README.md) [i](//e.example/a) [j](../b/README.md?plain=1#usage)\n\n" +
			"`[k](gone.md)` <!-- [l](gone.md) -->\n\n```md\n[m](gone.md)\n```\n"
		var out bytes.Buffer
		err := run([]string{"-root", repo(t, goodDecl, files)}, &out, fixed(keys(files)...), parseDecl, today)
		require.NoError(t, err)
		assert.Contains(t, out.String(), "リポジトリの中を指すリンク 12 本が解決します")
	})

	t.Run("作業ツリーに在っても追跡されていない指し先は、解決しない", func(t *testing.T) {
		t.Parallel()
		files := goodFiles()
		files["todo/x.md"] = "# x\n\n[a](../tmp/out.md)\n"
		root := repo(t, goodDecl, files)
		write(t, root, "tmp/out.md", "# 生成物\n")
		err := run([]string{"-root", root}, &bytes.Buffer{}, fixed(keys(files)...), parseDecl, today)
		require.ErrorIs(t, err, errFindings)
		assert.Contains(t, err.Error(), "todo/x.md:3: リンク \"../tmp/out.md\" の指し先 \"tmp/out.md\" が、追跡されたファイルにもディレクトリにもありません")
	})

	t.Run("リンクの抽出の件数が素朴な数えと食い違えば、ほかの問題と一緒に errLinkCount（終了コード 2）", func(t *testing.T) {
		t.Parallel()
		files := goodFiles()
		files["todo/x.md"] = "# x\n\n[長い\n文字](gone.md)\n"
		files["d/README.md"] = "# d\n"
		err := run([]string{"-root", repo(t, goodDecl, files)}, &bytes.Buffer{}, fixed(keys(files)...), parseDecl, today)
		require.ErrorIs(t, err, errLinkCount)
		assert.Equal(t, 2, exitCode(err))
		assert.Contains(t, err.Error(), "todo/x.md: 抽出したリンクの数 0 が、素朴な数え（`](` と参照の定義の形の行と href・src）1 と食い違います")
		assert.Contains(t, err.Error(), "ほかに見つけた問題 1 件:\n  d/README.md: 訳")
	})

	t.Run("パスを持つ使用が無く、同じ文書のアンカーと参照の定義だけなら errNoLinks（終了コード 2）", func(t *testing.T) {
		t.Parallel()
		files := map[string]string{"CLAUDE.md": "@AGENTS.md\n", "todo/x.md": "# x\n\n[a](#x)\n\n[r]: x.md\n"}
		err := run([]string{"-root", repo(t, goodDecl, files)}, &bytes.Buffer{}, fixed(keys(files)...), parseDecl, today)
		require.ErrorIs(t, err, errNoLinks)
		assert.Equal(t, 2, exitCode(err))
		assert.Contains(t, err.Error(), "照らしたリンク 2 本")
	})

	t.Run("パスを持つ使用が1本あれば、errNoLinks にしない", func(t *testing.T) {
		t.Parallel()
		files := map[string]string{"CLAUDE.md": "@AGENTS.md\n", "todo/x.md": "# x\n\n[a](#x) [b](x.md)\n\n[r]: x.md\n"}
		var out bytes.Buffer
		require.NoError(t, run([]string{"-root", repo(t, goodDecl, files)}, &out, fixed(keys(files)...), parseDecl, today))
		assert.Contains(t, out.String(), "リポジトリの中を指すリンク 3 本が解決します")
	})

	t.Run("免除の文書のリンクも照らす", func(t *testing.T) {
		t.Parallel()
		files := goodFiles()
		files["CLAUDE.md"] = "@AGENTS.md\n\n[参照](gone.md)\n"
		err := run([]string{"-root", repo(t, goodDecl, files)}, &bytes.Buffer{}, fixed(keys(files)...), parseDecl, today)
		require.ErrorIs(t, err, errFindings)
		assert.Contains(t, err.Error(), `CLAUDE.md:3: リンク "gone.md" の指し先 "gone.md" が`)
	})

	t.Run("リポジトリの中を指すリンクが0件なら errNoLinks（終了コード 2）", func(t *testing.T) {
		t.Parallel()
		files := map[string]string{"CLAUDE.md": "@AGENTS.md\n", "todo/x.md": "# x\n\n<https://e.example/a>\n"}
		err := run([]string{"-root", repo(t, goodDecl, files)}, &bytes.Buffer{}, fixed(keys(files)...), parseDecl, today)
		require.ErrorIs(t, err, errNoLinks)
		assert.Equal(t, 2, exitCode(err))
	})

	t.Run("文書が0件なら errNoDocs（終了コード 2）", func(t *testing.T) {
		t.Parallel()
		err := run([]string{"-root", repo(t, goodDecl, nil)}, &bytes.Buffer{}, fixed("other.txt", "x.ja.md"), parseDecl, today)
		require.ErrorIs(t, err, errNoDocs)
		assert.Equal(t, 2, exitCode(err))
	})

	t.Run("パーサーが表を読み飛ばせば errCount（終了コード 2）", func(t *testing.T) {
		t.Parallel()
		dropPending := func(b []byte) (decl, error) {
			d, err := parseDecl(b)
			d.pending = nil

			return d, err
		}
		files := goodFiles()
		err := run([]string{"-root", repo(t, goodDecl, files)}, &bytes.Buffer{}, fixed(keys(files)...), dropPending, today)
		require.ErrorIs(t, err, errCount)
		assert.Equal(t, 2, exitCode(err))
		assert.Contains(t, err.Error(), "見出し exempt 1・pending 1、読んだ表 exempt 1・pending 0")
	})

	t.Run("宣言に読めない行があれば errDecl（終了コード 2）", func(t *testing.T) {
		t.Parallel()
		files := goodFiles()
		err := run([]string{"-root", repo(t, goodDecl+"broken\n", files)}, &bytes.Buffer{}, fixed(keys(files)...), parseDecl, today)
		require.ErrorIs(t, err, errDecl)
		assert.Equal(t, 2, exitCode(err))
	})

	t.Run("宣言が無ければ errRead（終了コード 2）", func(t *testing.T) {
		t.Parallel()
		err := run([]string{"-root", t.TempDir()}, &bytes.Buffer{}, fixed("a.md"), parseDecl, today)
		require.ErrorIs(t, err, errRead)
		assert.Equal(t, 2, exitCode(err))
	})

	t.Run("宣言が symlink なら errRead", func(t *testing.T) {
		t.Parallel()
		root := repo(t, goodDecl, nil)
		outside := filepath.Join(t.TempDir(), "d.toml")
		require.NoError(t, os.WriteFile(outside, []byte(goodDecl), 0o600))
		p := filepath.Join(root, filepath.FromSlash(declFile))
		require.NoError(t, os.Remove(p))
		require.NoError(t, os.Symlink(outside, p))
		err := run([]string{"-root", root}, &bytes.Buffer{}, fixed("a.md"), parseDecl, today)
		require.ErrorIs(t, err, errRead)
		assert.Contains(t, err.Error(), "通常のファイルではありません")
	})

	t.Run("追跡された対の片方が作業ツリーに無ければ errRead（終了コード 2）", func(t *testing.T) {
		t.Parallel()
		files := goodFiles()
		root := repo(t, goodDecl, files)
		require.NoError(t, os.Remove(filepath.Join(root, "a", "SKILL.ja.md")))
		err := run([]string{"-root", root}, &bytes.Buffer{}, fixed(keys(files)...), parseDecl, today)
		require.ErrorIs(t, err, errRead)
		assert.Equal(t, 2, exitCode(err))
		assert.Contains(t, err.Error(), "a/SKILL.ja.md")
	})

	t.Run("追跡されているのに作業ツリーに無い孤立した訳は、正本の欠けより先に読めないものとして 2", func(t *testing.T) {
		t.Parallel()
		files := goodFiles()
		root := repo(t, goodDecl, files)
		err := run([]string{"-root", root}, &bytes.Buffer{}, fixed(append(keys(files), "c/README.ja.md")...), parseDecl, today)
		require.ErrorIs(t, err, errRead)
		assert.Equal(t, 2, exitCode(err))
		assert.Contains(t, err.Error(), "c/README.ja.md")
	})

	t.Run("在るが読めない訳は、対を照らすところで errRead（終了コード 2）", func(t *testing.T) {
		t.Parallel()
		files := goodFiles()
		root := repo(t, goodDecl, files)
		ja := filepath.Join(root, "a", "SKILL.ja.md")
		testenv.RequireNonRoot(t, "読めないファイルを root は読めてしまう")
		require.NoError(t, os.Chmod(ja, 0o000))
		t.Cleanup(func() { _ = os.Chmod(ja, 0o600) })
		err := run([]string{"-root", root}, &bytes.Buffer{}, fixed(keys(files)...), parseDecl, today)
		require.ErrorIs(t, err, errRead)
		assert.Equal(t, 2, exitCode(err))
		assert.Contains(t, err.Error(), "a/SKILL.ja.md")
	})

	t.Run("2組目以降の対も照らす", func(t *testing.T) {
		t.Parallel()
		files := goodFiles()
		files["b/SKILL.md"] = pairDoc
		files["b/SKILL.ja.md"] = strings.Replace(pairJa, "## 使い方", "### 使い方", 1)
		files["b/c.md"] = files["a/c.md"]
		files["b/c.ja.md"] = files["a/c.ja.md"]
		err := run([]string{"-root", repo(t, goodDecl, files)}, &bytes.Buffer{}, fixed(keys(files)...), parseDecl, today)
		require.ErrorIs(t, err, errFindings)
		assert.True(t, strings.HasPrefix(err.Error(), "1 件\n"), err.Error())
		assert.Contains(t, err.Error(), "b/SKILL.ja.md: 見出しの階層の並びが食い違います")
	})

	t.Run("追跡の列挙が失敗すればそのエラー", func(t *testing.T) {
		t.Parallel()
		boom := xerrors.New("git の失敗")
		err := run([]string{"-root", repo(t, goodDecl, nil)}, &bytes.Buffer{}, func(string) ([]string, error) { return nil, boom }, parseDecl, today)
		require.ErrorIs(t, err, boom)
		assert.Equal(t, 2, exitCode(err))
	})

	t.Run("知らない引数は errUsage", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, run([]string{"-x"}, &bytes.Buffer{}, fixed(), parseDecl, today), errUsage)
		require.ErrorIs(t, run([]string{"extra"}, &bytes.Buffer{}, fixed(), parseDecl, today), errUsage)
	})
}

func Test_plan(t *testing.T) {
	t.Parallel()

	d := decl{
		exempt:  []exemptEntry{{line: 1, path: ".github/release/*.md", reason: "r"}},
		pending: []pendingEntry{{line: 5, paths: []string{".github/**", "docs/**"}, expires: "2027-01-31", reason: "r"}},
	}

	t.Run("免除は猶予より先に効き、免除の文書は猶予の当たりに数えない", func(t *testing.T) {
		t.Parallel()
		r := plan(d, []string{".github/release/v0.1.0.md", "docs/a.md"}, nil, today())
		assert.Equal(t, 1, r.exempt)
		assert.Equal(t, 1, r.pending)
		assert.Equal(t, []string{declFile + " 5 行目: 未訳の猶予 \".github/**\" は、訳の無い（免除でない）文書に当たりません"}, r.findings)
	})

	t.Run("猶予に当たっても訳が在れば対として照らす", func(t *testing.T) {
		t.Parallel()
		r := plan(d, []string{".github/release/v0.1.0.md", ".github/x.md", "docs/a.md", "docs/b.md"}, []string{"docs/b.ja.md"}, today())
		assert.Empty(t, r.findings)
		assert.Equal(t, []pair{{doc: "docs/b.md", ja: "docs/b.ja.md"}}, r.pairs)
		assert.Equal(t, 2, r.pending)
	})

	t.Run("形の読めない glob は当てず、宣言の問題として1度だけ挙げる", func(t *testing.T) {
		t.Parallel()
		bad := decl{exempt: []exemptEntry{{line: 1, path: "a/**b", reason: "r"}}}
		r := plan(bad, []string{"a/xb"}, nil, today())
		require.Len(t, r.findings, 2)
		assert.Contains(t, r.findings[0], "免除の path を読めません")
		assert.Contains(t, r.findings[1], "a/xb: 訳 a/xb.ja.md がありません")
	})

	t.Run("形の読めない猶予の glob も当てず、宣言の問題として1度だけ挙げる", func(t *testing.T) {
		t.Parallel()
		bad := decl{pending: []pendingEntry{{line: 1, paths: []string{"a/**b"}, expires: "2027-01-31", reason: "r"}}}
		r := plan(bad, []string{"a/xb"}, nil, today())
		require.Len(t, r.findings, 2)
		assert.Contains(t, r.findings[0], "未訳の猶予の path を読めません")
		assert.Contains(t, r.findings[1], "a/xb: 訳 a/xb.ja.md がありません")
		assert.Zero(t, r.pending)
	})

	t.Run("1つの文書が重なる猶予の glob の両方に当たれば、どちらも古くない", func(t *testing.T) {
		t.Parallel()
		overlap := decl{pending: []pendingEntry{{line: 1, paths: []string{"docs/adr/**", "docs/**"}, expires: "2027-01-31", reason: "r"}}}
		r := plan(overlap, []string{"docs/adr/x.md"}, nil, today())
		assert.Empty(t, r.findings)
		assert.Equal(t, 1, r.pending)
	})

	t.Run("先の免除に取られた文書に当たる後の免除は古くない", func(t *testing.T) {
		t.Parallel()
		overlap := decl{exempt: []exemptEntry{{line: 1, path: "docs/*.md", reason: "r"}, {line: 4, path: "docs/a.md", reason: "r"}}}
		r := plan(overlap, []string{"docs/a.md"}, nil, today())
		assert.Empty(t, r.findings)
		assert.Equal(t, 1, r.exempt)
	})
}

func Test_split(t *testing.T) {
	t.Parallel()

	docs, trans := split([]string{"z.md", "a.ja.md", "b.txt", "a.md", "x.MD", "dir/c.ja.md"})
	assert.Equal(t, []string{"a.md", "z.md"}, docs)
	assert.Equal(t, []string{"a.ja.md", "dir/c.ja.md"}, trans)
}

func Test_exitCode(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		err  error
		want int
	}{
		"nil は 0":  {err: nil, want: 0},
		"問題は 1":    {err: xerrors.Wrapf(errFindings, "x"), want: 1},
		"番兵は 2":    {err: errCount, want: 2},
		"読めないのは 2": {err: errRead, want: 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, exitCode(tc.err))
		})
	}
}

// gitInit は root を git のリポジトリにし、tracked を追跡させます。
func gitInit(t *testing.T, root string, tracked ...string) {
	t.Helper()
	for _, args := range [][]string{{"init", "-q"}, append([]string{"add"}, tracked...)} {
		cmd := exec.CommandContext(t.Context(), "git", append([]string{"-c", "core.hooksPath=/dev/null"}, args...)...)
		cmd.Dir = root
		cmd.Env = cleanEnv()
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
	}
}

// cleanEnv は、GIT_ で始まる変数を外した env を返します。
func cleanEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			env = append(env, kv)
		}
	}

	return env
}

// Test_gitLsFiles_外側のgit環境 は t.Setenv を使うので並行にしない。
func Test_gitLsFiles_外側のgit環境(t *testing.T) {
	t.Run("外側の GIT_DIR と GIT_INDEX_FILE があっても、root の追跡ファイルを返す", func(t *testing.T) {
		root := repo(t, goodDecl, map[string]string{"a.md": "x\n"})
		gitInit(t, root, "a.md")
		outer := repo(t, goodDecl, map[string]string{"outer.md": "x\n"})
		gitInit(t, outer, "outer.md")
		t.Setenv("GIT_DIR", filepath.Join(outer, ".git"))
		t.Setenv("GIT_INDEX_FILE", filepath.Join(outer, ".git", "index"))
		got, err := gitLsFiles(root)
		require.NoError(t, err)
		assert.Equal(t, []string{"a.md"}, got)
	})

	t.Run("外す変数の一覧を git から得られなければ、継いだ env へ戻らず gitenv.ErrNames", func(t *testing.T) {
		root := repo(t, goodDecl, map[string]string{"a.md": "x\n"})
		gitInit(t, root, "a.md")
		t.Setenv("PATH", t.TempDir())
		_, err := gitLsFiles(root)
		require.ErrorIs(t, err, gitenv.ErrNames)
	})
}

func Test_gitLsFiles(t *testing.T) {
	t.Parallel()

	t.Run("git のリポジトリでなければ、git の終了のエラーを包んで返す", func(t *testing.T) {
		t.Parallel()
		_, err := gitLsFiles(t.TempDir())
		var exitErr *exec.ExitError
		require.ErrorAs(t, err, &exitErr)
		assert.Contains(t, err.Error(), "git ls-files")
	})
}

func Test_jaOf(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "a/README.ja.md", jaOf("a/README.md"))
	assert.Equal(t, "x.y.ja.md", jaOf("x.y.md"))
}

func Test_matchExempt(t *testing.T) {
	t.Parallel()

	d := decl{exempt: []exemptEntry{{path: "a/**b"}, {path: "docs/*.md"}, {path: "docs/**"}}}
	assert.Equal(t, 1, matchExempt(d, "docs/x.md"), "形の読めない glob を飛ばし、最初に当たる位置")
	assert.Equal(t, 2, matchExempt(d, "docs/a/x.md"))
	assert.Equal(t, -1, matchExempt(d, "x.md"))
}

func Test_readRegular(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	write(t, root, "a/b.md", "x")
	got, err := readRegular(root, "a/b.md")
	require.NoError(t, err)
	assert.Equal(t, "x", string(got))

	require.NoError(t, os.Symlink(filepath.Join(root, "a", "b.md"), filepath.Join(root, "link.md")))
	outside := filepath.Join(t.TempDir(), "o.md")
	require.NoError(t, os.WriteFile(outside, []byte("o"), 0o600))
	require.NoError(t, os.Symlink(filepath.Dir(outside), filepath.Join(root, "out")))
	for name, rel := range map[string]string{
		"無い":                "none.md",
		"ディレクトリ":            "a",
		"symlink":           "link.md",
		"木の外へ出る symlink の下": "out/o.md",
		"木の外を指す ..":         "../x.md",
	} {
		_, err := readRegular(root, rel)
		require.ErrorIs(t, err, errRead, name)
	}

	write(t, root, "locked.md", "x")
	locked := filepath.Join(root, "locked.md")
	testenv.RequireNonRoot(t, "読めないファイルを root は読めてしまう")
	require.NoError(t, os.Chmod(locked, 0o000))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o600) })
	_, err = readRegular(root, "locked.md")
	require.ErrorIs(t, err, errRead, "在るが読めない")
}

func Test_statRegular(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	write(t, root, "a/b.md", "x")
	require.NoError(t, statRegular(root, "a/b.md"))

	locked := filepath.Join(root, "locked.md")
	// 中身を読まないので、root でも root でなくても nil になる。RequireNonRoot で打ち切らない。
	require.NoError(t, os.WriteFile(locked, []byte("x"), 0o000))
	require.NoError(t, statRegular(root, "locked.md"), "中身を読まないので、読めなくても在れば nil")

	require.NoError(t, os.Symlink(filepath.Join(root, "a", "b.md"), filepath.Join(root, "link.md")))
	outside := filepath.Join(t.TempDir(), "o.md")
	require.NoError(t, os.WriteFile(outside, []byte("o"), 0o600))
	require.NoError(t, os.Symlink(filepath.Dir(outside), filepath.Join(root, "out")))
	for name, rel := range map[string]string{
		"無い":                "none.md",
		"ディレクトリ":            "a",
		"symlink":           "link.md",
		"木の外へ出る symlink の下": "out/o.md",
		"木の外を指す ..":         "../x.md",
	} {
		require.ErrorIs(t, statRegular(root, rel), errRead, name)
	}
	require.ErrorIs(t, statRegular(filepath.Join(root, "none"), "a.md"), errRead, "root を開けない")
}

func Test_result_classify(t *testing.T) {
	t.Parallel()

	d := decl{
		exempt:  []exemptEntry{{line: 1, path: "x/*.md", reason: "r"}},
		pending: []pendingEntry{{line: 4, paths: []string{"docs/**"}, expires: "2027-01-31", reason: "r"}},
	}
	newHits := func() hits { return hits{exempt: make([]int, 1), pending: [][]int{make([]int, 1)}} }

	t.Run("免除の文書は免除に数え、訳を持てば挙げる", func(t *testing.T) {
		t.Parallel()
		var r result
		h := newHits()
		r.classify(d, "x/a.md", true, h)
		assert.Equal(t, 1, r.exempt)
		assert.Equal(t, []int{1}, h.exempt)
		assert.Equal(t, []string{"x/a.md: 免除（" + declFile + " 1 行目）の文書が訳 x/a.ja.md を持ちます"}, r.findings)
		assert.Empty(t, r.pairs)
	})

	t.Run("訳の在る文書は猶予に当たっても対にし、猶予に数えない", func(t *testing.T) {
		t.Parallel()
		var r result
		h := newHits()
		r.classify(d, "docs/a.md", true, h)
		assert.Equal(t, []pair{{doc: "docs/a.md", ja: "docs/a.ja.md"}}, r.pairs)
		assert.Zero(t, r.pending)
		assert.Equal(t, [][]int{{0}}, h.pending)
	})

	t.Run("訳の無い文書は猶予に当たれば猶予に数える", func(t *testing.T) {
		t.Parallel()
		var r result
		h := newHits()
		r.classify(d, "docs/a.md", false, h)
		assert.Equal(t, 1, r.pending)
		assert.Equal(t, [][]int{{1}}, h.pending)
		assert.Empty(t, r.findings)
	})

	t.Run("どれにも当たらない訳の無い文書は欠けを挙げる", func(t *testing.T) {
		t.Parallel()
		var r result
		r.classify(d, "a.md", false, newHits())
		assert.Equal(t, []string{"a.md: 訳 a.ja.md がありません（免除にも未訳の猶予にも当たりません）"}, r.findings)
	})
}

func Test_hits_matchPending(t *testing.T) {
	t.Parallel()

	d := decl{pending: []pendingEntry{
		{line: 1, paths: []string{"docs/**", "a/**b", "x.md"}},
		{line: 5, paths: []string{"docs/adr/*.md"}},
	}}
	newHits := func() hits { return hits{pending: [][]int{make([]int, 3), make([]int, 1)}} }

	t.Run("当たる path をすべて数える", func(t *testing.T) {
		t.Parallel()
		h := newHits()
		assert.True(t, h.matchPending(d, "docs/adr/a.md"))
		assert.Equal(t, [][]int{{1, 0, 0}, {1}}, h.pending)
	})

	t.Run("glob の形でない path は当てない", func(t *testing.T) {
		t.Parallel()
		h := newHits()
		assert.False(t, h.matchPending(d, "a/xb"))
		assert.Equal(t, [][]int{{0, 0, 0}, {0}}, h.pending)
	})
}

func Test_orphanTranslations(t *testing.T) {
	t.Parallel()

	assert.Nil(t, orphanTranslations([]string{"a.md"}, []string{"a.ja.md"}))
	assert.Equal(t, []string{"b.ja.md: 正本 b.md がありません", "c/d.ja.md: 正本 c/d.md がありません"},
		orphanTranslations([]string{"a.md"}, []string{"a.ja.md", "b.ja.md", "c/d.ja.md"}))
}

func Test_staleDecls(t *testing.T) {
	t.Parallel()

	d := decl{
		exempt:  []exemptEntry{{line: 1, path: "x/*.md"}, {line: 3, path: "y.md"}, {line: 5, path: "a/**b"}},
		pending: []pendingEntry{{line: 7, paths: []string{"docs/**", "z/**", "a/**b"}}},
	}

	t.Run("当たりの無い免除と猶予の path を挙げ、glob の形でないものは挙げない", func(t *testing.T) {
		t.Parallel()
		h := hits{exempt: []int{0, 0, 0}, pending: [][]int{{1, 0, 0}}}
		assert.Equal(t, []string{
			declFile + " 3 行目: 免除 \"y.md\" はどの文書にも当たりません",
			declFile + " 7 行目: 未訳の猶予 \"z/**\" は、訳の無い（免除でない）文書に当たりません",
		}, staleDecls(d, []string{"x/a.md"}, h))
	})

	t.Run("当たりに数えていなくても、文書に当たる免除は古くない", func(t *testing.T) {
		t.Parallel()
		h := hits{exempt: []int{0, 0, 0}, pending: [][]int{{1, 1, 0}}}
		assert.Nil(t, staleDecls(d, []string{"x/a.md", "y.md"}, h))
	})

	t.Run("当たりに数えた免除は古くない", func(t *testing.T) {
		t.Parallel()
		h := hits{exempt: []int{1, 1, 0}, pending: [][]int{{1, 1, 0}}}
		assert.Nil(t, staleDecls(d, nil, h))
	})
}

func Test_withFindings(t *testing.T) {
	t.Parallel()

	t.Run("問題が無ければ空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, withFindings(nil))
	})
	t.Run("問題を件数と一緒に並べる", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "\nほかに見つけた問題 2 件:\n  a\n  b", withFindings([]string{"a", "b"}))
	})
}
