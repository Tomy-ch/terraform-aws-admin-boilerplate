package main

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/testenv"
)

const (
	coreDoc = ".claude/skills/cluster-worker/SKILL.md"
	// coreText のハッシュは、検査の実装を通さずに `printf '本文\n' | shasum -a 256` で求めた値です。
	coreText  = "本文\n"
	fixedText = "直した本文\n"
	fixedSum  = "ea095bd5b943c4508181b531cd8d168130dba05935b83486f9a064f511fb120d"
	addedText = "足した本文\n"
	addedSum  = "a6df95b0179662550522be8a60668872d7939722746b26e6eaf8f8a2decf6261"
	// frontedSum は `---` で囲んだ「前置き」の行を addedText の前に置いた全体のハッシュです。
	frontedSum = "18ff5fe063d808e0cc123b8fd5bfc4ea078f66041312c5647f6d47c6ab07794a"
	coreSum    = "6b2676d80da84264c9c704f58ab4ba961651f6e4de14d639e54431c44fd5da8e"
)

func coreRepo() map[string]string {
	return map[string]string{
		coreDoc:  coreText,
		coreDecl: "# 共通の本文\n\"" + coreDoc + "\" = \"" + coreSum + "\"\n",
	}
}

// withCore は files に、2つの環境で対になったクラスタのスキルと、その共通の本文の宣言を足します。run が最後の
// 検査まで進むケースに要ります。
func withCore(files map[string]string) map[string]string {
	maps.Copy(files, coreRepo())
	files[".codex/skills/cluster-worker/SKILL.md"] = "---\nname: cluster-worker\ndescription: 説明\n---\n"
	files[".codex/skills/cluster-worker/"+codexSkillMeta] = "interface:\n  display_name: cluster-worker\n  short_description: 説明\n"
	return files
}

func Test_checkCore(t *testing.T) {
	t.Parallel()

	with := func(edit func(map[string]string)) map[string]string {
		files := coreRepo()
		edit(files)
		return files
	}

	t.Run("本文が宣言と一致すれば、違反なしで照らした数を返す", func(t *testing.T) {
		t.Parallel()
		findings, n, err := checkCore(fixture(t, coreRepo()))
		require.NoError(t, err)
		assert.Empty(t, findings)
		assert.Equal(t, 1, n)
	})

	// 同じスキルの2件に別々の本文を置き、文書ごとのハッシュと件数を固定する。
	second := ".claude/skills/cluster-worker/references/git-pr.md"
	two := func(f map[string]string) {
		f[second] = "---\n前置き\n---\n" + addedText
		f[coreDecl] += "\"" + second + "\" = \"" + frontedSum + "\"\n"
	}
	t.Run("同じスキルの2件を、それぞれのハッシュで照らす", func(t *testing.T) {
		t.Parallel()
		findings, n, err := checkCore(fixture(t, with(two)))
		require.NoError(t, err)
		assert.Empty(t, findings)
		assert.Equal(t, 2, n)
	})
	t.Run("2件のうち、先頭の --- の間だけが違う参照の文書を違反にする", func(t *testing.T) {
		t.Parallel()
		files := with(two)
		files[second] = "---\n直した前置き\n---\n" + addedText
		findings, n, err := checkCore(fixture(t, files))
		require.NoError(t, err)
		require.Len(t, findings, 1)
		assert.Equal(t, second, findings[0].File)
		assert.Equal(t, 2, n)
	})
	t.Run("読めない本文のエラーを、パスを添えて返す", func(t *testing.T) {
		t.Parallel()
		root := fixture(t, coreRepo())
		require.NoError(t, os.Symlink(filepath.Join(root, "無い.md"), filepath.Join(root, ".claude/skills/cluster-worker/broken.md")))
		_, _, err := checkCore(root)
		require.ErrorIs(t, err, os.ErrNotExist)
		assert.ErrorContains(t, err, "broken.md")
	})

	t.Run("front matter の違いは見ない", func(t *testing.T) {
		t.Parallel()
		findings, n, err := checkCore(fixture(t, with(func(f map[string]string) {
			f[coreDoc] = "---\nname: cluster-worker\ndescription: 説明\n---\n" + coreText
		})))
		require.NoError(t, err)
		assert.Empty(t, findings)
		assert.Equal(t, 1, n)
	})

	t.Run("訳と local.md・local-*.md は、宣言に無くても通す", func(t *testing.T) {
		t.Parallel()
		findings, n, err := checkCore(fixture(t, with(func(f map[string]string) {
			f[".claude/skills/cluster-worker/SKILL.ja.md"] = "訳\n"
			f[".claude/skills/cluster-bootstrap/references/local.md"] = "固有\n"
			f[".claude/skills/cluster-worker/references/local-checks.md"] = "固有\n"
		})))
		require.NoError(t, err)
		assert.Empty(t, findings)
		assert.Equal(t, 1, n)
	})

	for _, tc := range []struct {
		name, file, message string
		edit                func(map[string]string)
	}{
		{"本文が宣言と違えば、新しいハッシュを添えてその文書の違反にする", coreDoc, "ハッシュを " + fixedSum + " に更新", func(f map[string]string) {
			f[coreDoc] = fixedText
		}},
		{"末尾の改行だけの違いも違反にする", coreDoc, "ハッシュと違います", func(f map[string]string) {
			f[coreDoc] = coreText + "\n"
		}},
		{"宣言に無い共通の本文を違反にする", ".claude/skills/cluster-lead/references/new.md", "\".claude/skills/cluster-lead/references/new.md\" = \"" + addedSum + "\" を足して", func(f map[string]string) {
			f[".claude/skills/cluster-lead/references/new.md"] = addedText
		}},
		{"名前が local に似ているだけの文書は、共通の本文として扱う", ".claude/skills/cluster-lead/references/locale.md", "に載っていません", func(f map[string]string) {
			f[".claude/skills/cluster-lead/references/locale.md"] = addedText
		}},
		{"宣言に在って木に無い文書を、宣言の違反にする", coreDecl, "cluster-lead/SKILL.md は共通の本文として在りません", func(f map[string]string) {
			f[coreDecl] += "\".claude/skills/cluster-lead/SKILL.md\" = \"" + coreSum + "\"\n"
		}},
		{"固有の文書を宣言に載せれば、宣言の違反にする", coreDecl, "local.md は共通の本文として在りません", func(f map[string]string) {
			f[".claude/skills/cluster-worker/references/local.md"] = coreText
			f[coreDecl] += "\".claude/skills/cluster-worker/references/local.md\" = \"" + coreSum + "\"\n"
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			findings, _, err := checkCore(fixture(t, with(tc.edit)))
			require.NoError(t, err)
			require.Len(t, findings, 1)
			assert.Equal(t, tc.file, findings[0].File)
			assert.Equal(t, 1, findings[0].Line)
			assert.Contains(t, findings[0].Message, tc.message)
		})
	}

	for _, tc := range []struct {
		name string
		want error
		edit func(map[string]string)
	}{
		{"宣言だけが在れば errNoCore を返す", errNoCore, func(f map[string]string) { delete(f, coreDoc) }},
		{"本文も宣言も無ければ errCoreDecl を返す", errCoreDecl, func(f map[string]string) { clear(f) }},
		{"本文だけが在れば errCoreDecl を返す", errCoreDecl, func(f map[string]string) { delete(f, coreDecl) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, _, err := checkCore(fixture(t, with(tc.edit)))
			require.ErrorIs(t, err, tc.want)
			assert.Equal(t, exitNotSeen, exitCode(err))
		})
	}
}

func Test_readCoreDecl(t *testing.T) {
	t.Parallel()

	t.Run("引用符で囲んだパスとハッシュの対応を返す", func(t *testing.T) {
		t.Parallel()
		declared, err := readCoreDecl(fixture(t, coreRepo()))
		require.NoError(t, err)
		assert.Equal(t, map[string]string{coreDoc: coreSum}, declared)
	})

	t.Run("読めない行のエラーに、宣言のパスと行番号を添える", func(t *testing.T) {
		t.Parallel()
		_, err := readCoreDecl(fixture(t, map[string]string{coreDecl: "# 注釈\n壊れた行\n"}))
		require.ErrorIs(t, err, errCoreDecl)
		require.ErrorContains(t, err, coreDecl)
		assert.ErrorContains(t, err, "2 行目")
	})

	t.Run("宣言が無ければ、読めなかった理由も添えて errCoreDecl を返す", func(t *testing.T) {
		t.Parallel()
		_, err := readCoreDecl(t.TempDir())
		require.ErrorIs(t, err, errCoreDecl)
		require.ErrorIs(t, err, os.ErrNotExist)
	})
}

func Test_parseCoreDecl(t *testing.T) {
	t.Parallel()

	sound := "\"" + coreDoc + "\" = \"" + coreSum + "\"\n"

	t.Run("注釈と空行を読み飛ばし、CRLF の行も読む", func(t *testing.T) {
		t.Parallel()
		declared, err := parseCoreDecl([]byte("# 注釈\r\n\r\n" + strings.ReplaceAll(sound, "\n", "\r\n")))
		require.NoError(t, err)
		assert.Equal(t, map[string]string{coreDoc: coreSum}, declared)
	})

	t.Run("注釈だけなら errCoreDecl を返す", func(t *testing.T) {
		t.Parallel()
		_, err := parseCoreDecl([]byte("# 空\n"))
		require.ErrorIs(t, err, errCoreDecl)
	})

	// 正しい行の後ろに置く。読み飛ばす実装は、正しい行だけを返して緑になる。
	for name, line := range map[string]string{
		"表の見出し":       "[sha256]",
		"形にならない行":     "壊れた行",
		"引用符の無いキー":    "version = \"" + coreSum + "\"",
		"桁の足りないハッシュ":  "\"a.md\" = \"" + coreSum[1:] + "\"",
		"16進でないハッシュ":  "\"a.md\" = \"g" + coreSum[1:] + "\"",
		"大文字のハッシュ":    "\"a.md\" = \"" + strings.ToUpper(coreSum) + "\"",
		"文字列でないハッシュ":  "\"a.md\" = 1",
		"行末の注釈":       "\"a.md\" = \"" + coreSum + "\" # 注釈",
		"同じパスの2回目の宣言": strings.TrimSpace(sound),
	} {
		t.Run("正しい行に続く"+name+"は errCoreDecl を返す", func(t *testing.T) {
			t.Parallel()
			_, err := parseCoreDecl([]byte(sound + line + "\n"))
			require.ErrorIs(t, err, errCoreDecl)
			assert.ErrorContains(t, err, "2 行目")
		})
	}
}

func Test_coreHashes(t *testing.T) {
	t.Parallel()

	t.Run("3つのスキルの正本を、下の階層まで集める", func(t *testing.T) {
		t.Parallel()
		hashes, err := coreHashes(fixture(t, map[string]string{
			".claude/skills/cluster-bootstrap/SKILL.md":           coreText,
			".claude/skills/cluster-lead/references/SKILL.md":     "---\n前置き\n---\n" + addedText,
			".claude/skills/cluster-worker/SKILL.md":              "---\nname: cluster-worker\n---\n" + coreText,
			".claude/skills/cluster-worker/SKILL.ja.md":           "訳\n",
			".claude/skills/cluster-worker/references/local-a.md": "固有\n",
			".claude/skills/commit/SKILL.md":                      "別のスキル\n",
		}))
		require.NoError(t, err)
		assert.Equal(t, map[string]string{
			".claude/skills/cluster-bootstrap/SKILL.md":       coreSum,
			".claude/skills/cluster-lead/references/SKILL.md": frontedSum,
			".claude/skills/cluster-worker/SKILL.md":          coreSum,
		}, hashes)
	})

	t.Run("走査できないディレクトリは、飛ばさずにエラーにする", func(t *testing.T) {
		t.Parallel()
		testenv.RequireNonRoot(t, "root は権限の無いディレクトリも読める")
		root := fixture(t, coreRepo())
		closed := filepath.Join(root, ".claude/skills/cluster-lead")
		require.NoError(t, os.Mkdir(closed, 0o000))
		t.Cleanup(func() { assert.NoError(t, os.Chmod(closed, 0o755)) })
		_, err := coreHashes(root)
		require.ErrorIs(t, err, os.ErrPermission)
		assert.ErrorContains(t, err, "cluster-lead")
	})

	t.Run("スキルの置き場所が無ければ、空で返す", func(t *testing.T) {
		t.Parallel()
		hashes, err := coreHashes(t.TempDir())
		require.NoError(t, err)
		assert.Empty(t, hashes)
	})

	t.Run("読めない本文は、飛ばさずにエラーにする", func(t *testing.T) {
		t.Parallel()
		root := fixture(t, coreRepo())
		link := filepath.Join(root, ".claude/skills/cluster-worker/broken.md")
		require.NoError(t, os.Symlink(filepath.Join(root, "無い.md"), link))
		_, err := coreHashes(root)
		require.ErrorIs(t, err, os.ErrNotExist)
	})
}

func Test_isLocalDoc(t *testing.T) {
	t.Parallel()

	for name, want := range map[string]bool{
		"local.md":        true,
		"local-checks.md": true,
		"locale.md":       false,
		"localchecks.md":  false,
		"my-local.md":     false,
		"SKILL.md":        false,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, isLocalDoc(name))
		})
	}
}

func Test_coreBody(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name          string
		entry         bool
		content, want string
	}{
		{"front matter を除いた本文を返す", true, "---\nname: a\n---\n本文\n", "本文\n"},
		{"空の front matter も除く", true, "---\n---\n本文\n", "本文\n"},
		{"本文の中の --- は残す", true, "---\nname: a\n---\n前\n---\n後\n", "前\n---\n後\n"},
		{"front matter が無ければ全体を返す", true, "本文\n---\n後\n", "本文\n---\n後\n"},
		{"閉じない front matter は本文として残す", true, "---\nname: a\n本文\n", "---\nname: a\n本文\n"},
		{"CRLF は LF に揃える", true, "---\r\nname: a\r\n---\r\n本文\r\n", "本文\n"},
		{"改行を揃えた後に CR が残る 1行目は、front matter の始まりと見なさない", true, "---\r\r\n---", "---\r\n---"},
		{"スキルの直下の SKILL.md でない文書は、先頭が front matter の形でも全体を返す", false, "---\n足した文\n---\n本文\n", "---\n足した文\n---\n本文\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, string(coreBody([]byte(tc.content), tc.entry)))
		})
	}
}

func Test_run_クラスタの共通の本文(t *testing.T) {
	t.Parallel()

	t.Run("一致すれば、照らした数を添えて成功する", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		require.NoError(t, run([]string{"-root", fixture(t, withCore(soundRepo()))}, &out, nil))
		assert.Contains(t, out.String(), "クラスタの共通の本文 1 件が宣言と一致する")
	})

	t.Run("違えば、その文書を違反として返す", func(t *testing.T) {
		t.Parallel()
		files := withCore(soundRepo())
		files[coreDoc] = fixedText
		var out bytes.Buffer
		err := run([]string{"-root", fixture(t, files)}, &out, nil)
		require.ErrorIs(t, err, errFindings)
		assert.Contains(t, out.String(), coreDoc)
		assert.Contains(t, out.String(), "ハッシュと違います")
	})

	t.Run("ほかの検査の違反と一緒に報告する", func(t *testing.T) {
		t.Parallel()
		files := withCore(soundRepo())
		files[coreDoc] = fixedText
		files[".claude/skills/commit/SKILL.md"] += "`make no-such-target`\n"
		var out bytes.Buffer
		err := run([]string{"-root", fixture(t, files)}, &out, nil)
		require.ErrorIs(t, err, errFindings)
		assert.Contains(t, out.String(), "2 件の不整合")
		assert.Contains(t, out.String(), "no-such-target")
		assert.Contains(t, out.String(), "ハッシュと違います")
	})

	t.Run("ほかに違反が無くても、宣言が無ければ番兵で返す", func(t *testing.T) {
		t.Parallel()
		files := withCore(soundRepo())
		delete(files, coreDecl)
		var out bytes.Buffer
		require.ErrorIs(t, run([]string{"-root", fixture(t, files)}, &out, nil), errCoreDecl)
		assert.Empty(t, out.String())
	})

	t.Run("ほかに違反が無くても、共通の本文が無ければ番兵で返す", func(t *testing.T) {
		t.Parallel()
		files := soundRepo()
		files[coreDecl] = coreRepo()[coreDecl]
		var out bytes.Buffer
		require.ErrorIs(t, run([]string{"-root", fixture(t, files)}, &out, nil), errNoCore)
		assert.Empty(t, out.String())
	})

	t.Run("宣言が無ければ、ほかの違反を出してから番兵で返す", func(t *testing.T) {
		t.Parallel()
		files := withCore(soundRepo())
		delete(files, coreDecl)
		files[".claude/skills/commit/SKILL.md"] += "`make no-such-target`\n"
		var out bytes.Buffer
		err := run([]string{"-root", fixture(t, files)}, &out, nil)
		require.ErrorIs(t, err, errCoreDecl)
		assert.Contains(t, out.String(), "no-such-target")
	})
}
