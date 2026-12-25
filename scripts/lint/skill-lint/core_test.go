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

	"scripts/lib/lintreport"
)

const (
	coreDoc = ".claude/skills/cluster-worker/SKILL.md"
	// coreText のハッシュは、検査の実装を通さずに `printf '本文\n' | shasum -a 256` で求めた値です。
	coreText = "本文\n"
	coreSum  = "6b2676d80da84264c9c704f58ab4ba961651f6e4de14d639e54431c44fd5da8e"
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
		{"本文が宣言と違えば、その文書の違反にする", coreDoc, "ハッシュと違います", func(f map[string]string) {
			f[coreDoc] = "直した本文\n"
		}},
		{"末尾の改行だけの違いも違反にする", coreDoc, "ハッシュと違います", func(f map[string]string) {
			f[coreDoc] = coreText + "\n"
		}},
		{"宣言に無い共通の本文を違反にする", ".claude/skills/cluster-lead/references/new.md", "に載っていません", func(f map[string]string) {
			f[".claude/skills/cluster-lead/references/new.md"] = "足した本文\n"
		}},
		{"名前が local に似ているだけの文書は、共通の本文として扱う", ".claude/skills/cluster-lead/references/locale.md", "に載っていません", func(f map[string]string) {
			f[".claude/skills/cluster-lead/references/locale.md"] = "足した本文\n"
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
			assert.Equal(t, lintreport.Finding{File: tc.file, Line: 1, Message: findings[0].Message}, findings[0])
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

	for name, content := range map[string]string{
		"注釈だけ":        "# 空\n",
		"表の中だけの宣言":    "[sha256]\n\"" + coreDoc + "\" = \"" + coreSum + "\"\n",
		"TOML でない行":   "壊れた行\n",
		"パスでないキー":     "version = \"1\"\n",
		"桁の足りないハッシュ":  "\"" + coreDoc + "\" = \"" + coreSum[1:] + "\"\n",
		"大文字のハッシュ":    "\"" + coreDoc + "\" = \"" + strings.ToUpper(coreSum) + "\"\n",
		"文字列でないハッシュ":  "\"" + coreDoc + "\" = 1\n",
		"同じパスの2回目の宣言": strings.Repeat("\""+coreDoc+"\" = \""+coreSum+"\"\n", 2),
	} {
		t.Run(name+"は errCoreDecl を返す", func(t *testing.T) {
			t.Parallel()
			_, err := readCoreDecl(fixture(t, map[string]string{coreDecl: content}))
			require.ErrorIs(t, err, errCoreDecl)
		})
	}

	t.Run("宣言が無ければ、読めなかった理由も添えて errCoreDecl を返す", func(t *testing.T) {
		t.Parallel()
		_, err := readCoreDecl(t.TempDir())
		require.ErrorIs(t, err, errCoreDecl)
		require.ErrorIs(t, err, os.ErrNotExist)
	})
}

func Test_coreHashes(t *testing.T) {
	t.Parallel()

	t.Run("3つのスキルの正本を、下の階層まで集める", func(t *testing.T) {
		t.Parallel()
		hashes, err := coreHashes(fixture(t, map[string]string{
			".claude/skills/cluster-bootstrap/SKILL.md":           coreText,
			".claude/skills/cluster-lead/references/a.md":         coreText,
			".claude/skills/cluster-worker/SKILL.md":              "---\nname: cluster-worker\n---\n" + coreText,
			".claude/skills/cluster-worker/SKILL.ja.md":           "訳\n",
			".claude/skills/cluster-worker/references/local-a.md": "固有\n",
			".claude/skills/commit/SKILL.md":                      "別のスキル\n",
		}))
		require.NoError(t, err)
		assert.Equal(t, map[string]string{
			".claude/skills/cluster-bootstrap/SKILL.md":   coreSum,
			".claude/skills/cluster-lead/references/a.md": coreSum,
			".claude/skills/cluster-worker/SKILL.md":      coreSum,
		}, hashes)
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

	for _, tc := range []struct{ name, content, want string }{
		{"front matter を除いた本文を返す", "---\nname: a\n---\n本文\n", "本文\n"},
		{"空の front matter も除く", "---\n---\n本文\n", "本文\n"},
		{"front matter が無ければ全体を返す", "本文\n---\n後\n", "本文\n---\n後\n"},
		{"閉じない front matter は本文として残す", "---\nname: a\n本文\n", "---\nname: a\n本文\n"},
		{"CRLF は LF に揃える", "---\r\nname: a\r\n---\r\n本文\r\n", "本文\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, string(coreBody([]byte(tc.content))))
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
		files[coreDoc] = "直した本文\n"
		var out bytes.Buffer
		err := run([]string{"-root", fixture(t, files)}, &out, nil)
		require.ErrorIs(t, err, errFindings)
		assert.Contains(t, out.String(), coreDoc)
		assert.Contains(t, out.String(), "ハッシュと違います")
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
