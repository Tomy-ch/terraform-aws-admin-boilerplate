package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/makedecl"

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

func soundMakefiles() map[string]string {
	return map[string]string{
		"Makefile":               "include .makefiles/a.mk\ninclude .makefiles/docker/d.mk\ninclude .makefiles/go/g.mk\n.PHONY: help\nhelp:\n\t@true\n",
		".makefiles/a.mk":        ".PHONY: root-b ## 直下 B\n.PHONY: root-a ## 直下 A\n",
		".makefiles/docker/d.mk": ".PHONY: pin-images ## 固定（MODE=<a|b>）\n.PHONY: docker-lint ## Dockerfile を検査\n",
		".makefiles/go/g.mk":     ".PHONY: go-test ## Go のテスト\n",
	}
}

const (
	emptyReadme = "# .makefiles\n\n前文。\n\n## Per-area sections\n\n" +
		"### `docker/`\n\nDocker の散文。\n\n<!-- BEGIN_MAKE_TARGETS docker/ -->\n<!-- END_MAKE_TARGETS docker/ -->\n\n" +
		"### `go/`\n\nGo の散文。\n\n<!-- BEGIN_MAKE_TARGETS go/ -->\n<!-- END_MAKE_TARGETS go/ -->\n\n" +
		"### Repository root\n\n直下の散文。\n\n<!-- BEGIN_MAKE_TARGETS . -->\n<!-- END_MAKE_TARGETS . -->\n"

	dockerTable = "\n| Target | Description |\n| --- | --- |\n" +
		"| `docker-lint` | Dockerfile を検査 |\n| `pin-images` | 固定（MODE=&lt;a\\|b&gt;） |\n\n"
	goTable   = "\n| Target | Description |\n| --- | --- |\n| `go-test` | Go のテスト |\n\n"
	rootTable = "\n| Target | Description |\n| --- | --- |\n| `root-a` | 直下 A |\n| `root-b` | 直下 B |\n\n"

	appliedReadme = "# .makefiles\n\n前文。\n\n## Per-area sections\n\n" +
		"### `docker/`\n\nDocker の散文。\n\n<!-- BEGIN_MAKE_TARGETS docker/ -->\n" + dockerTable + "<!-- END_MAKE_TARGETS docker/ -->\n\n" +
		"### `go/`\n\nGo の散文。\n\n<!-- BEGIN_MAKE_TARGETS go/ -->\n" + goTable + "<!-- END_MAKE_TARGETS go/ -->\n\n" +
		"### Repository root\n\n直下の散文。\n\n<!-- BEGIN_MAKE_TARGETS . -->\n" + rootTable + "<!-- END_MAKE_TARGETS . -->\n"
)

// toTranslation は、正本の見出しの組を訳の組に置き換えます。区間の中身（表）は正本と同じバイトのまま。
var toTranslation = strings.NewReplacer(
	"## "+readmeHeadings.area+"\n", "## "+translationHeadings.area+"\n",
	"### "+readmeHeadings.root+"\n", "### "+translationHeadings.root+"\n",
)

var (
	emptyReadmeJa   = toTranslation.Replace(emptyReadme)
	appliedReadmeJa = toTranslation.Replace(appliedReadme)
)

// areaOnlyJa と rootOnlyJa は、正本の見出しの組のうち片方だけを訳の見出しに置き換えます。
func areaOnlyJa(s string) string {
	return strings.Replace(s, "## "+readmeHeadings.area+"\n", "## "+translationHeadings.area+"\n", 1)
}

func rootOnlyJa(s string) string {
	return strings.Replace(s, "### "+readmeHeadings.root+"\n", "### "+translationHeadings.root+"\n", 1)
}

// soundTree は、soundMakefiles の木に readme を README として置いた root を返します。
func soundTree(t *testing.T, readme string) string {
	t.Helper()

	root := t.TempDir()
	files := soundMakefiles()
	files[readmeFile] = readme
	writeTree(t, root, files)

	return root
}

func readReadme(t *testing.T, root string) string {
	t.Helper()

	got, err := os.ReadFile(filepath.Join(root, readmeFile))
	require.NoError(t, err)

	return string(got)
}

func Test_run(t *testing.T) {
	t.Parallel()

	t.Run("apply は区間の中だけを宣言の表で書き、続く check は一致を報告する", func(t *testing.T) {
		t.Parallel()
		root := soundTree(t, emptyReadme)
		var out bytes.Buffer

		require.NoError(t, run([]string{"apply"}, root, &out))
		assert.Contains(t, out.String(), "✅ makefiles-readme: 宣言 5 件")
		assert.Equal(t, appliedReadme, readReadme(t, root))

		out.Reset()
		require.NoError(t, run([]string{"check"}, root, &out))
		assert.Equal(t, "✅ makefiles-readme: "+readmeFile+" の区間 3 個が宣言 5 件と一致しています\n", out.String())
	})

	t.Run("訳が在れば、apply は同じ区間を訳にも書き、check は両方を照らす", func(t *testing.T) {
		t.Parallel()
		root := soundTree(t, emptyReadme)
		writeTree(t, root, map[string]string{readmeTranslation: emptyReadmeJa})
		var out bytes.Buffer

		require.NoError(t, run([]string{"apply"}, root, &out))
		assert.Equal(t, appliedReadme, readReadme(t, root))
		ja, err := os.ReadFile(filepath.Join(root, readmeTranslation))
		require.NoError(t, err)
		assert.Equal(t, appliedReadmeJa, string(ja))

		out.Reset()
		require.NoError(t, run([]string{"check"}, root, &out))
		assert.Contains(t, out.String(), readmeTranslation+" の区間 3 個が宣言 5 件と一致しています")
	})

	t.Run("訳の区間だけがずれていても、check は errDrift で訳を名指す", func(t *testing.T) {
		t.Parallel()
		root := soundTree(t, appliedReadme)
		writeTree(t, root, map[string]string{readmeTranslation: emptyReadmeJa})
		var out bytes.Buffer

		err := run([]string{"check"}, root, &out)
		require.ErrorIs(t, err, errDrift)
		assert.Contains(t, err.Error(), readmeTranslation)
	})

	t.Run("正本の更新が要っても訳の区間が壊れていれば、apply はどちらも書かずに誤りを返す", func(t *testing.T) {
		t.Parallel()
		root := soundTree(t, emptyReadme)
		broken := strings.Replace(emptyReadmeJa, "<!-- BEGIN_MAKE_TARGETS go/ -->", "<!-- BEGIN_MAKE_TARGET go/ -->", 1)
		writeTree(t, root, map[string]string{readmeTranslation: broken})

		err := run([]string{"apply"}, root, &bytes.Buffer{})
		require.ErrorIs(t, err, errMarker)
		assert.Contains(t, err.Error(), readmeTranslation)
		assert.Equal(t, emptyReadme, readReadme(t, root))
		ja, err := os.ReadFile(filepath.Join(root, readmeTranslation))
		require.NoError(t, err)
		assert.Equal(t, broken, string(ja))
	})

	for _, mode := range []string{"apply", "check"} {
		t.Run(mode+" は在るが読めない訳を飛ばさずに誤りを返す", func(t *testing.T) {
			t.Parallel()
			root := soundTree(t, appliedReadme)
			writeTree(t, root, map[string]string{readmeTranslation: appliedReadmeJa})
			ja := filepath.Join(root, readmeTranslation)
			testenv.RequireNonRoot(t, "読めないファイルを root は読めてしまう")
			require.NoError(t, os.Chmod(ja, 0o000))
			t.Cleanup(func() { _ = os.Chmod(ja, 0o600) })

			err := run([]string{mode}, root, &bytes.Buffer{})
			require.ErrorIs(t, err, os.ErrPermission)
			assert.Contains(t, err.Error(), readmeTranslation)
		})
	}

	runHeadingMismatch(t)
	runTranslationOnly(t)

	t.Run("apply を2度走らせても内容は変わらない", func(t *testing.T) {
		t.Parallel()
		root := soundTree(t, appliedReadme)
		var out bytes.Buffer

		require.NoError(t, run([]string{"apply"}, root, &out))
		assert.Contains(t, out.String(), "変わった区間 0 個")
		assert.Equal(t, appliedReadme, readReadme(t, root))
	})

	t.Run("check は区間が空なら errDrift で、書き換えない", func(t *testing.T) {
		t.Parallel()
		root := soundTree(t, emptyReadme)
		var out bytes.Buffer

		require.ErrorIs(t, run([]string{"check"}, root, &out), errDrift)
		assert.NotContains(t, out.String(), "✅")
		assert.Equal(t, emptyReadme, readReadme(t, root))
	})

	t.Run("あるディレクトリの宣言を1件だけ落とすと、表の期待の行と合わず check は errDrift でその区間を名指す", func(t *testing.T) {
		t.Parallel()
		root := soundTree(t, appliedReadme)
		writeTree(t, root, map[string]string{".makefiles/docker/d.mk": ".PHONY: docker-lint ## Dockerfile を検査\n"})

		err := run([]string{"check"}, root, &bytes.Buffer{})
		require.ErrorIs(t, err, errDrift)
		assert.Contains(t, err.Error(), "区間 docker/ を")
		assert.NotContains(t, err.Error(), "go/")
	})

	t.Run("check は表の行を手で変えれば errDrift", func(t *testing.T) {
		t.Parallel()
		root := soundTree(t, strings.Replace(appliedReadme, "| Go のテスト |", "| Go の試験 |", 1))

		require.ErrorIs(t, run([]string{"check"}, root, &bytes.Buffer{}), errDrift)
	})

	t.Run("help は README が無くても宣言を名前のバイト順で出す", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, soundMakefiles())
		var out bytes.Buffer

		require.NoError(t, run([]string{"help"}, root, &out))
		assert.Equal(t, ""+
			"  \x1b[36mdocker-lint             \x1b[0m Dockerfile を検査\n"+
			"  \x1b[36mgo-test                 \x1b[0m Go のテスト\n"+
			"  \x1b[36mpin-images              \x1b[0m 固定（MODE=<a|b>）\n"+
			"  \x1b[36mroot-a                  \x1b[0m 直下 A\n"+
			"  \x1b[36mroot-b                  \x1b[0m 直下 B\n", out.String())
	})

	t.Run("help は宣言の文字列から、2つ目の ` ## ` の後ろも、`\\` で継続した行も含めて説明の全体を出す", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, map[string]string{
			"Makefile":        "include .makefiles/a.mk\n",
			".makefiles/a.mk": ".PHONY: demo ## 前半 ## 後半\n.PHONY: wrap ## 前半 \\\n\t後半\n",
		})
		var out bytes.Buffer

		require.NoError(t, run([]string{"help"}, root, &out))
		// 旧の help のレシピは、demo を「前半」、wrap を「前半 \」と出していた。
		assert.Equal(t, ""+
			"  \x1b[36mdemo                    \x1b[0m 前半 ## 後半\n"+
			"  \x1b[36mwrap                    \x1b[0m 前半 後半\n", out.String())
	})

	t.Run("`\\|` を含む説明と `\\` で終わる説明も、空の区間への apply の後に check が通る", func(t *testing.T) {
		t.Parallel()
		root := soundTree(t, emptyReadme)
		writeTree(t, root, map[string]string{
			".makefiles/go/g.mk": ".PHONY: go-test ## Go のテスト\n.PHONY: go-pipe ## x\\|y\n.PHONY: go-tail ## 末尾 \\\\\n",
		})

		require.NoError(t, run([]string{"apply"}, root, &bytes.Buffer{}))
		got := readReadme(t, root)
		assert.Contains(t, got, "| `go-pipe` | x&#92;\\|y |\n")
		assert.Contains(t, got, "| `go-tail` | 末尾 &#92;&#92; |\n")

		var out bytes.Buffer
		require.NoError(t, run([]string{"check"}, root, &out))
		assert.Contains(t, out.String(), "✅ makefiles-readme:")
	})

	t.Run("help は宣言の文字列から、空白の無い `##説明` を読み、説明の末尾の空白を除いて出す", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, map[string]string{
			"Makefile":        "include .makefiles/a.mk\n",
			".makefiles/a.mk": ".PHONY: nospace ##説明\n.PHONY: trailing ## 末尾に空白  \t\n",
		})
		var out bytes.Buffer

		require.NoError(t, run([]string{"help"}, root, &out))
		// 旧の help のレシピは、nospace を名前の列に「nospace ##説明」・説明を空で、trailing を末尾の空白ごと出していた。
		assert.Equal(t, ""+
			"  \x1b[36mnospace                 \x1b[0m 説明\n"+
			"  \x1b[36mtrailing                \x1b[0m 末尾に空白\n", out.String())
	})

	t.Run("help は include されていない .mk があれば、何も出さず makedecl.ErrUnincluded", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		files := soundMakefiles()
		files[".makefiles/hygiene/h.mk"] = ".PHONY: typos ## 綴り\n"
		writeTree(t, root, files)
		var out bytes.Buffer

		require.ErrorIs(t, run([]string{"help"}, root, &out), makedecl.ErrUnincluded)
		assert.Empty(t, out.String())
	})

	t.Run("help は README の区間が壊れていても宣言だけで出す", func(t *testing.T) {
		t.Parallel()
		root := soundTree(t, "<!-- BEGIN_MAKE_TARGET docker/ -->\n")
		var out bytes.Buffer

		require.NoError(t, run([]string{"help"}, root, &out))
		assert.Contains(t, out.String(), "go-test")
	})

	usages := []struct {
		name string
		args []string
	}{
		{name: "サブコマンドが無ければ errUsage", args: nil},
		{name: "知らないサブコマンドは errUsage", args: []string{"lint"}},
		{name: "サブコマンドが2つなら errUsage", args: []string{"apply", "check"}},
	}
	for _, tc := range usages {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			require.ErrorIs(t, run(tc.args, soundTree(t, emptyReadme), &bytes.Buffer{}), errUsage)
		})
	}

	t.Run("README を読めなければその誤りを返す", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, soundMakefiles())

		err := run([]string{"check"}, root, &bytes.Buffer{})
		require.ErrorIs(t, err, os.ErrNotExist)
	})

	// 退化した入力。どれも apply と check の両方で、README を1バイトも変えずに落ちる。
	degenerate := []struct {
		name   string
		files  map[string]string
		readme string
		want   error
		msg    string
	}{
		{
			name:   "正常な宣言と区間0件は errNoRegions",
			readme: "# .makefiles\n\n## Per-area sections\n\n### `docker/`\n\n散文。\n\n### `go/`\n\n### Repository root\n",
			want:   errNoRegions,
		},
		{
			name: "正常な区間と宣言0件は makedecl.ErrNoTargets",
			files: map[string]string{
				".makefiles/a.mk": ".PHONY: root-a\n", ".makefiles/docker/d.mk": "", ".makefiles/go/g.mk": "",
			},
			readme: emptyReadme,
			want:   makedecl.ErrNoTargets,
		},
		{
			name:   "正常な全区間と、余分な綴りの誤りの印は errMarker",
			readme: emptyReadme + "\n<!-- BEGIN_MAKE_TARGET go/ -->\n",
			want:   errMarker,
		},
		{
			name:   "正常な全区間と、小文字で綴った印は errMarker",
			readme: strings.Replace(appliedReadme, "Go の散文。", "Go の散文。\n\n<!-- end_make_targets go/ -->", 1),
			want:   errMarker,
		},
		{
			name:   "宣言を持つディレクトリに区間が無ければ errMissingRegion",
			readme: strings.Replace(emptyReadme, "<!-- BEGIN_MAKE_TARGETS go/ -->\n<!-- END_MAKE_TARGETS go/ -->\n", "", 1),
			want:   errMissingRegion,
		},
		{
			name:   "区間のディレクトリに宣言が無ければ errOrphanRegion",
			readme: emptyReadme + "\n### `hygiene/`\n\n<!-- BEGIN_MAKE_TARGETS hygiene/ -->\n<!-- END_MAKE_TARGETS hygiene/ -->\n",
			want:   errOrphanRegion,
		},
		{
			name:   "Makefile と .makefiles/ の外の宣言は errOutside",
			files:  map[string]string{"Makefile": soundMakefiles()["Makefile"] + "include other.mk\n", "other.mk": ".PHONY: other ## 外\n"},
			readme: emptyReadme,
			want:   errOutside,
		},
		{
			name:   "include されていない .mk があれば makedecl.ErrUnincluded",
			files:  map[string]string{".makefiles/hygiene/h.mk": ".PHONY: typos ## 綴り\n"},
			readme: emptyReadme,
			want:   makedecl.ErrUnincluded,
		},
		{
			name: "docker/ と go/ の区間を表ごと入れ替えると errRegion",
			readme: strings.NewReplacer(
				"<!-- BEGIN_MAKE_TARGETS docker/ -->\n"+dockerTable+"<!-- END_MAKE_TARGETS docker/ -->",
				"<!-- BEGIN_MAKE_TARGETS go/ -->\n"+goTable+"<!-- END_MAKE_TARGETS go/ -->",
				"<!-- BEGIN_MAKE_TARGETS go/ -->\n"+goTable+"<!-- END_MAKE_TARGETS go/ -->",
				"<!-- BEGIN_MAKE_TARGETS docker/ -->\n"+dockerTable+"<!-- END_MAKE_TARGETS docker/ -->",
			).Replace(appliedReadme),
			want: errRegion,
		},
		{
			name:   "同じ節に別の区間がもう1つあれば errRegion",
			readme: strings.Replace(emptyReadme, "Go の散文。\n", "Go の散文。\n\n<!-- BEGIN_MAKE_TARGETS docker/ -->\n<!-- END_MAKE_TARGETS docker/ -->\n", 1),
			want:   errRegion,
		},
		{
			name:   "同じ節に同じ区間が2つあれば errRegion",
			readme: strings.Replace(emptyReadme, "<!-- END_MAKE_TARGETS go/ -->\n", "<!-- END_MAKE_TARGETS go/ -->\n<!-- BEGIN_MAKE_TARGETS go/ -->\n<!-- END_MAKE_TARGETS go/ -->\n", 1),
			want:   errRegion,
		},
		{
			name: "節をまたぐ対は errRegion",
			readme: strings.Replace(strings.Replace(emptyReadme,
				"<!-- END_MAKE_TARGETS docker/ -->\n", "", 1),
				"Go の散文。\n", "Go の散文。\n<!-- END_MAKE_TARGETS docker/ -->\n", 1),
			want: errRegion,
			msg:  "13 行目: 区間 docker/ が見出しをまたいでいます",
		},
		{
			name:   "手で3つ目の列を足した行は errRegion",
			readme: strings.Replace(appliedReadme, "| `go-test` | Go のテスト |", "| `go-test` | Go のテスト | 注記 |", 1),
			want:   errRegion,
		},
		{
			name:   "コードフェンスの中の印は errMarker",
			readme: appliedReadme + "\n```markdown\n<!-- BEGIN_MAKE_TARGETS . -->\n<!-- END_MAKE_TARGETS . -->\n```\n",
			want:   errMarker,
		},
		{
			name: "END が後ろの散文を巻き込めば errRegion",
			readme: strings.Replace(strings.Replace(appliedReadme,
				"<!-- END_MAKE_TARGETS . -->\n", "", 1),
				"| `root-b` | 直下 B |\n\n", "| `root-b` | 直下 B |\n\n人が書いた段落。\n\n<!-- END_MAKE_TARGETS . -->\n", 1),
			want: errRegion,
		},
		{
			name:   "「Per-area sections」の外の区間は errRegion",
			readme: strings.Replace(emptyReadme, "前文。\n", "前文。\n\n<!-- BEGIN_MAKE_TARGETS . -->\n<!-- END_MAKE_TARGETS . -->\n", 1),
			want:   errRegion,
		},
		{
			name:   "END の無い区間は errRegion",
			readme: strings.Replace(emptyReadme, "<!-- END_MAKE_TARGETS . -->\n", "", 1),
			want:   errRegion,
		},
	}
	for _, tc := range degenerate {
		for _, sub := range []string{"apply", "check"} {
			t.Run(sub+": "+tc.name, func(t *testing.T) {
				t.Parallel()
				root := soundTree(t, tc.readme)
				writeTree(t, root, tc.files)
				var out bytes.Buffer

				err := run([]string{sub}, root, &out)
				require.ErrorIs(t, err, tc.want)
				if tc.msg != "" {
					assert.Contains(t, err.Error(), tc.msg)
				}
				assert.NotContains(t, out.String(), "✅")
				assert.Equal(t, tc.readme, readReadme(t, root))
			})
		}
	}
}

// runHeadingMismatch は、正本か訳の見出しの組が別の言語のとき、run が errRegion でそのファイルを名指し、正本と
// 訳の内容がどちらも変わらないことを、apply と check の両方で確かめる Test_run の部分です。
func runHeadingMismatch(t *testing.T) {
	t.Helper()

	for _, tc := range []struct {
		name, readme, translation, named string
	}{
		{name: "正本が訳の見出しのままなら、errRegion で正本を名指す", readme: appliedReadmeJa, translation: appliedReadmeJa, named: readmeFile},
		{name: "訳が正本の見出しのままなら、errRegion で訳を名指す", readme: appliedReadme, translation: appliedReadme, named: readmeTranslation},
		{name: "正本の area だけが訳の見出しなら、errRegion で正本を名指す", readme: areaOnlyJa(appliedReadme), translation: appliedReadmeJa, named: readmeFile},
		{name: "正本の root だけが訳の見出しなら、errRegion で正本を名指す", readme: rootOnlyJa(appliedReadme), translation: appliedReadmeJa, named: readmeFile},
		{name: "訳の area だけが正本の見出しなら、errRegion で訳を名指す", readme: appliedReadme, translation: rootOnlyJa(appliedReadme), named: readmeTranslation},
		{name: "訳の root だけが正本の見出しなら、errRegion で訳を名指す", readme: appliedReadme, translation: areaOnlyJa(appliedReadme), named: readmeTranslation},
	} {
		for _, mode := range []string{"apply", "check"} {
			t.Run(mode+": "+tc.name, func(t *testing.T) {
				t.Parallel()
				// apply では正本の go/ の区間を空にし、正本に書く必要がある状態で当てる（訳の誤りのケースでも正本が書かれないことを確かめる）。
				readme := tc.readme
				if mode == "apply" {
					readme = strings.Replace(readme, goTable, "", 1)
				}
				root := soundTree(t, readme)
				writeTree(t, root, map[string]string{readmeTranslation: tc.translation})

				err := run([]string{mode}, root, &bytes.Buffer{})
				require.ErrorIs(t, err, errRegion)
				assert.True(t, strings.HasPrefix(err.Error(), tc.named+": "), err.Error())
				assert.Equal(t, readme, readReadme(t, root))
				ja, err := os.ReadFile(filepath.Join(root, readmeTranslation))
				require.NoError(t, err)
				assert.Equal(t, tc.translation, string(ja))
			})
		}
	}
}

// runTranslationOnly は、訳だけが在る木で、run が正本の不在を飛ばさないことを確かめる Test_run の部分です。
func runTranslationOnly(t *testing.T) {
	t.Helper()

	for _, mode := range []string{"apply", "check"} {
		t.Run(mode+" は訳だけが在っても正本の不在を飛ばさず、正本を名指して誤りを返す", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			files := soundMakefiles()
			files[readmeTranslation] = appliedReadmeJa
			writeTree(t, root, files)

			err := run([]string{mode}, root, &bytes.Buffer{})
			require.ErrorIs(t, err, os.ErrNotExist)
			assert.True(t, strings.HasPrefix(err.Error(), readmeFile+": "), err.Error())
			ja, err := os.ReadFile(filepath.Join(root, readmeTranslation))
			require.NoError(t, err)
			assert.Equal(t, appliedReadmeJa, string(ja))
		})
	}
}

func Test_printHelp(t *testing.T) {
	t.Parallel()

	t.Run("旧のレシピ（grep・sed・awk の printf・sort）と同じ入力で同じ出力を出す", func(t *testing.T) {
		t.Parallel()
		decls := []makedecl.Decl{
			{Name: "b-target", Desc: "説明 B"},
			{Name: "a", Desc: "説明 A（PROFILE=<profile> STAGE=<a|b>）"},
			{Name: "a-b", Desc: "区切り"},
			{Name: "a_b", Desc: "下線"},
			{Name: "a1", Desc: "数字"},
			{Name: "A", Desc: "大文字"},
			{Name: "a-very-long-target-name-over-24", Desc: "長い名前"},
			{Name: "exactly-twenty-four-char", Desc: "24文字"},
		}
		var out bytes.Buffer

		printHelp(decls, &out)
		assert.Equal(t, ""+
			"  \x1b[36mA                       \x1b[0m 大文字\n"+
			"  \x1b[36ma                       \x1b[0m 説明 A（PROFILE=<profile> STAGE=<a|b>）\n"+
			"  \x1b[36ma-b                     \x1b[0m 区切り\n"+
			"  \x1b[36ma-very-long-target-name-over-24\x1b[0m 長い名前\n"+
			"  \x1b[36ma1                      \x1b[0m 数字\n"+
			"  \x1b[36ma_b                     \x1b[0m 下線\n"+
			"  \x1b[36mb-target                \x1b[0m 説明 B\n"+
			"  \x1b[36mexactly-twenty-four-char\x1b[0m 24文字\n", out.String())
	})

	t.Run("渡した宣言の並びを変えない", func(t *testing.T) {
		t.Parallel()
		decls := []makedecl.Decl{{Name: "b"}, {Name: "a"}}

		printHelp(decls, &bytes.Buffer{})
		assert.Equal(t, []makedecl.Decl{{Name: "b"}, {Name: "a"}}, decls)
	})
}

func Test_dirKey(t *testing.T) {
	t.Parallel()

	cases := []struct {
		file string
		want string
	}{
		{file: "Makefile", want: "."},
		{file: ".makefiles/runner.mk", want: "."},
		{file: ".makefiles/docker/lint.mk", want: "docker/"},
		{file: ".makefiles/github/operation/release-tag.mk", want: "github/operation/"},
	}
	for _, tc := range cases {
		t.Run(tc.file+" は "+tc.want, func(t *testing.T) {
			t.Parallel()

			got, err := dirKey(tc.file)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}

	for _, file := range []string{"other.mk", "sub/Makefile", ".makefilesx/a.mk"} {
		t.Run(file+" は errOutside", func(t *testing.T) {
			t.Parallel()

			_, err := dirKey(file)
			require.ErrorIs(t, err, errOutside)
		})
	}
}

func Test_groupByKey(t *testing.T) {
	t.Parallel()

	t.Run("ディレクトリごとに名前のバイト順で分ける", func(t *testing.T) {
		t.Parallel()
		decls := []makedecl.Decl{
			{Name: "z", File: "Makefile"},
			{Name: "b", File: ".makefiles/docker/a.mk"},
			{Name: "a", File: ".makefiles/runner.mk"},
			{Name: "a", File: ".makefiles/docker/b.mk"},
		}

		got, err := groupByKey(decls)
		require.NoError(t, err)
		assert.Equal(t, map[string][]makedecl.Decl{
			".":       {{Name: "a", File: ".makefiles/runner.mk"}, {Name: "z", File: "Makefile"}},
			"docker/": {{Name: "a", File: ".makefiles/docker/b.mk"}, {Name: "b", File: ".makefiles/docker/a.mk"}},
		}, got)
	})

	t.Run("外のファイルの宣言は errOutside", func(t *testing.T) {
		t.Parallel()

		_, err := groupByKey([]makedecl.Decl{{Name: "a", File: "other.mk"}})
		require.ErrorIs(t, err, errOutside)
	})
}

func Test_headingKey(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		text string
		want string
	}{
		{name: "渡した root の見出しは rootKey を返す", text: "Repository root", want: "."},
		{name: "渡した root でない別の言語の root の見出しは空を返す", text: "直下", want: ""},
		{name: "バッククォートで囲んだディレクトリはそのディレクトリを返す", text: "`docker/`", want: "docker/"},
		{name: "入れ子のディレクトリもそのまま返す", text: "`github/operation/`", want: "github/operation/"},
		{name: "バッククォートの無いディレクトリは空を返す", text: "docker/", want: ""},
		{name: "末尾の / の無いディレクトリは空を返す", text: "`docker`", want: ""},
		{name: "ほかの見出しは空を返す", text: "一覧に出る条件", want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, headingKey(tc.text, readmeHeadings.root))
		})
	}
}

func Test_findRegions(t *testing.T) {
	t.Parallel()

	t.Run("区間を現れた順に、印の行の位置とともに返す", func(t *testing.T) {
		t.Parallel()

		got, err := findRegions(strings.Split(emptyReadme, "\n"), readmeHeadings)
		require.NoError(t, err)
		assert.Equal(t, []region{
			{key: "docker/", begin: 10, end: 11},
			{key: "go/", begin: 17, end: 18},
			{key: ".", begin: 24, end: 25},
		}, got)
	})

	t.Run("コードフェンスの中の見出しは節を区切らない", func(t *testing.T) {
		t.Parallel()
		for _, fence := range []string{"```", "~~~"} {
			lines := strings.Split("## 領域ごとの節\n### 補足\n\n"+fence+"\n### `go/`\n## 領域ごとの節\n"+fence+"\n\n<!-- BEGIN_MAKE_TARGETS go/ -->\n<!-- END_MAKE_TARGETS go/ -->\n", "\n")
			_, err := findRegions(lines, translationHeadings)
			require.ErrorIs(t, err, errRegion, fence)

			lines = strings.Split("## 領域ごとの節\n### `go/`\n\n"+fence+"\n### 補足\n# 別\n"+fence+"\n\n<!-- BEGIN_MAKE_TARGETS go/ -->\n<!-- END_MAKE_TARGETS go/ -->\n", "\n")
			got, err := findRegions(lines, translationHeadings)
			require.NoError(t, err, fence)
			assert.Equal(t, []region{{key: "go/", begin: 8, end: 9}}, got, fence)
		}
	})

	t.Run("閉じの `#` を持つ見出しも、閉じの `#` を除いて節のディレクトリを読む", func(t *testing.T) {
		t.Parallel()
		lines := strings.Split("## 領域ごとの節 ##\n### `go/` ###\n<!-- BEGIN_MAKE_TARGETS go/ -->\n<!-- END_MAKE_TARGETS go/ -->\n", "\n")

		got, err := findRegions(lines, translationHeadings)
		require.NoError(t, err)
		assert.Equal(t, []region{{key: "go/", begin: 2, end: 3}}, got)
	})

	t.Run("空白で字下げした `###` の見出しも節を区切る", func(t *testing.T) {
		t.Parallel()
		lines := strings.Split("## 領域ごとの節\n### 補足\n   ### `go/`\n<!-- BEGIN_MAKE_TARGETS go/ -->\n<!-- END_MAKE_TARGETS go/ -->\n", "\n")

		got, err := findRegions(lines, translationHeadings)
		require.NoError(t, err)
		assert.Equal(t, []region{{key: "go/", begin: 3, end: 4}}, got)
	})

	t.Run("`####` の見出しは節を区切らない", func(t *testing.T) {
		t.Parallel()
		lines := strings.Split("## 領域ごとの節\n### `go/`\n<!-- BEGIN_MAKE_TARGETS go/ -->\n#### 小見出し\n", "\n")
		_, err := findRegions(lines, translationHeadings)
		require.ErrorIs(t, err, errRegion)

		lines = strings.Split("## 領域ごとの節\n### `go/`\n#### 小見出し\n<!-- BEGIN_MAKE_TARGETS go/ -->\n<!-- END_MAKE_TARGETS go/ -->\n", "\n")
		got, err := findRegions(lines, translationHeadings)
		require.NoError(t, err)
		assert.Equal(t, []region{{key: "go/", begin: 3, end: 4}}, got)
	})

	failures := []struct {
		name  string
		input string
		want  error
	}{
		{name: "区間が無ければ errNoRegions", input: "## 領域ごとの節\n### `go/`\n", want: errNoRegions},
		{name: "印の前に空白があれば errMarker", input: "## 領域ごとの節\n### `go/`\n <!-- BEGIN_MAKE_TARGETS go/ -->\n", want: errMarker},
		{name: "ディレクトリの末尾の / が無ければ errMarker", input: "## 領域ごとの節\n### `go/`\n<!-- BEGIN_MAKE_TARGETS go -->\n", want: errMarker},
		{name: "ディレクトリの無い印は errMarker", input: "## 領域ごとの節\n### `go/`\n<!-- BEGIN_MAKE_TARGETS -->\n", want: errMarker},
		{name: "区切りの無い印は errMarker", input: "## 領域ごとの節\n### `go/`\n<!-- BEGINMAKE_TARGETS go/ -->\n", want: errMarker},
		{name: "`###` の節より前の印は errRegion", input: "## 領域ごとの節\n<!-- BEGIN_MAKE_TARGETS go/ -->\n<!-- END_MAKE_TARGETS go/ -->\n", want: errRegion},
		{name: "見出しの対応しない節の中の区間は errRegion", input: "## 領域ごとの節\n### 補足\n<!-- BEGIN_MAKE_TARGETS go/ -->\n<!-- END_MAKE_TARGETS go/ -->\n", want: errRegion},
		{name: "「領域ごとの節」の後の `##` の節の区間は errRegion", input: "## 領域ごとの節\n## 別の節\n### `go/`\n<!-- BEGIN_MAKE_TARGETS go/ -->\n<!-- END_MAKE_TARGETS go/ -->\n", want: errRegion},
		{name: "入れ子の BEGIN は、閉じる END があっても errRegion", input: "## 領域ごとの節\n### `go/`\n<!-- BEGIN_MAKE_TARGETS go/ -->\n<!-- BEGIN_MAKE_TARGETS go/ -->\n<!-- END_MAKE_TARGETS go/ -->\n", want: errRegion},
		{name: "BEGIN の無い END は errRegion", input: "## 領域ごとの節\n### `go/`\n<!-- END_MAKE_TARGETS go/ -->\n", want: errRegion},
		{
			name:  "同じディレクトリの見出しが2つあり、両方に区間があれば errRegion",
			input: "## 領域ごとの節\n### `go/`\n<!-- BEGIN_MAKE_TARGETS go/ -->\n<!-- END_MAKE_TARGETS go/ -->\n### `go/`\n<!-- BEGIN_MAKE_TARGETS go/ -->\n<!-- END_MAKE_TARGETS go/ -->\n",
			want:  errRegion,
		},
		{name: "中身が生成の形でない区間は errRegion", input: "## 領域ごとの節\n### `go/`\n<!-- BEGIN_MAKE_TARGETS go/ -->\n散文\n<!-- END_MAKE_TARGETS go/ -->\n", want: errRegion},
		{
			name:  "空白で字下げした `###` の見出しの後の区間は、前の節ではなくその見出しの節として errRegion",
			input: "## 領域ごとの節\n### `go/`\n   ### 補足\n<!-- BEGIN_MAKE_TARGETS go/ -->\n<!-- END_MAKE_TARGETS go/ -->\n",
			want:  errRegion,
		},
		{
			name:  "空白で字下げした `##` の見出しは「領域ごとの節」を閉じ、後の区間は errRegion",
			input: "## 領域ごとの節\n  ## 別の節\n### `go/`\n<!-- BEGIN_MAKE_TARGETS go/ -->\n<!-- END_MAKE_TARGETS go/ -->\n",
			want:  errRegion,
		},
		{
			name:  "閉じの `#` を持つ見出しの後の区間は、その見出しの節として errRegion",
			input: "## 領域ごとの節\n### `go/`\n### 補足 ###\n<!-- BEGIN_MAKE_TARGETS go/ -->\n<!-- END_MAKE_TARGETS go/ -->\n",
			want:  errRegion,
		},
		{
			name:  "見出しの行の綴りの誤りの印は errMarker",
			input: "## 領域ごとの節\n### `go/`\n<!-- BEGIN_MAKE_TARGETS go/ -->\n<!-- END_MAKE_TARGETS go/ -->\n### 補足 <!-- BEGIN_MAKE_TARGET go/ -->\n",
			want:  errMarker,
		},
		{
			name:  "見出しの行の正規の形の印も errMarker",
			input: "## 領域ごとの節\n### `go/` <!-- BEGIN_MAKE_TARGETS go/ -->\n<!-- END_MAKE_TARGETS go/ -->\n",
			want:  errMarker,
		},
		{
			name:  "``` のコードフェンスの中の印は errMarker",
			input: "## 領域ごとの節\n### `go/`\n<!-- BEGIN_MAKE_TARGETS go/ -->\n<!-- END_MAKE_TARGETS go/ -->\n\n```markdown\n<!-- BEGIN_MAKE_TARGETS go/ -->\n<!-- END_MAKE_TARGETS go/ -->\n```\n",
			want:  errMarker,
		},
		{
			name:  "~~~ のコードフェンスの中の印は errMarker",
			input: "## 領域ごとの節\n### `go/`\n<!-- BEGIN_MAKE_TARGETS go/ -->\n<!-- END_MAKE_TARGETS go/ -->\n\n~~~\n<!-- BEGIN_MAKE_TARGET go/ -->\n~~~\n",
			want:  errMarker,
		},
	}
	for _, tc := range failures {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := findRegions(strings.Split(tc.input, "\n"), translationHeadings)
			require.ErrorIs(t, err, tc.want)
		})
	}
}

func Test_generatedShape(t *testing.T) {
	t.Parallel()

	oks := []struct {
		name string
		body []string
	}{
		{name: "空", body: nil},
		{name: "空行だけ", body: []string{"", "  "}},
		{name: "前後に空行のある表", body: []string{"", tableHeader, tableSep, "| `a` | 説明 |", "| `b-c_1` |  |", ""}},
		{name: "行の無い表", body: []string{tableHeader, tableSep}},
		{name: "説明に escape した `\\|` を持つ行", body: []string{tableHeader, tableSep, "| `a` | 固定（MODE=&lt;a\\|b&gt;） |"}},
	}
	for _, tc := range oks {
		t.Run(tc.name+"は通す", func(t *testing.T) {
			t.Parallel()

			require.NoError(t, generatedShape("go/", tc.body))
		})
	}

	failures := []struct {
		name string
		body []string
	}{
		{name: "散文", body: []string{"人が書いた段落。"}},
		{name: "見出し行の無い表", body: []string{tableSep, "| `a` | 説明 |"}},
		{name: "見出し行だけ", body: []string{tableHeader}},
		{name: "列の違う見出し行", body: []string{"| 名前 | 説明 |", tableSep}},
		{name: "表の後ろの散文", body: []string{tableHeader, tableSep, "| `a` | 説明 |", "", "人が書いた段落。"}},
		{name: "表の中の空行", body: []string{tableHeader, tableSep, "", "| `a` | 説明 |"}},
		{name: "2つ目の表", body: []string{tableHeader, tableSep, "| `a` | 説明 |", tableHeader, tableSep}},
		{name: "名前をバッククォートで囲まない行", body: []string{tableHeader, tableSep, "| a | 説明 |"}},
		{name: "手で足した3つ目の列", body: []string{tableHeader, tableSep, "| `go-test` | Go のテスト | 注記 |"}},
		{name: "escape しない `|` を説明に持つ行", body: []string{tableHeader, tableSep, "| `a` | x | y |"}},
		{name: "`\\\\|` で escape が打ち消された `|` を持つ行", body: []string{tableHeader, tableSep, "| `a` | x\\\\| y |"}},
		{name: "末尾の `|` の無い行", body: []string{tableHeader, tableSep, "| `a` | 説明"}},
		{name: "説明のセルの前後に空白の無い行", body: []string{tableHeader, tableSep, "| `a` |説明|"}},
	}
	for _, tc := range failures {
		t.Run(tc.name+"は errRegion", func(t *testing.T) {
			t.Parallel()

			require.ErrorIs(t, generatedShape("go/", tc.body), errRegion)
		})
	}
}

func Test_splitRow(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		line string
		want []string
	}{
		{name: "生成した行は先頭と末尾の空の要素を含めて4つ", line: "| `a` | 説明 |", want: []string{"", " `a` ", " 説明 ", ""}},
		{name: "`\\|` は中身として残す", line: "| `a` | x\\|y |", want: []string{"", " `a` ", " x\\|y ", ""}},
		{name: "`\\\\|` は境界にする", line: "| `a` | x\\\\|y |", want: []string{"", " `a` ", " x\\\\", "y ", ""}},
		{name: "3つ目の列は5つに分かれる", line: "| `a` | x | y |", want: []string{"", " `a` ", " x ", " y ", ""}},
		{name: "`|` の無い行は1つ", line: "散文", want: []string{"散文"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, splitRow(tc.line))
		})
	}
}

func Test_renderTable(t *testing.T) {
	t.Parallel()

	t.Run("前後の空行・見出し行・区切り行と、渡した順の宣言の行を返し、説明を escape する", func(t *testing.T) {
		t.Parallel()

		got := renderTable([]makedecl.Decl{{Name: "b", Desc: "x|y"}, {Name: "a", Desc: ""}})
		assert.Equal(t, []string{"", tableHeader, tableSep, "| `b` | x\\|y |", "| `a` |  |", ""}, got)
		require.NoError(t, generatedShape("go/", got))
	})

	t.Run("`\\` を含む説明の行も生成の形として通る", func(t *testing.T) {
		t.Parallel()

		got := renderTable([]makedecl.Decl{{Name: "a", Desc: `x\|y`}, {Name: "b", Desc: `末尾 \`}, {Name: "c", Desc: `x\\|y`}})
		assert.Equal(t, []string{
			"", tableHeader, tableSep,
			"| `a` | x&#92;\\|y |", "| `b` | 末尾 &#92; |", "| `c` | x&#92;&#92;\\|y |", "",
		}, got)
		require.NoError(t, generatedShape("go/", got))
	})

	t.Run("宣言が無ければ空の表", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, []string{"", tableHeader, tableSep, ""}, renderTable(nil))
	})
}

func Test_escapeCell(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "setup-bootstrap-verify の `|` と `<>`",
			in:   "bootstrap の段の確認を実環境を読んで行う（PROFILE=<profile> STAGE=<stage1|before-apply|stage4|permissions|stage5|output-policy|iam-users>、段4 は BOOTSTRAP_EXECUTOR=、output-policy は POLICY_SOURCE=）",
			want: "bootstrap の段の確認を実環境を読んで行う（PROFILE=&lt;profile&gt; STAGE=&lt;stage1\\|before-apply\\|stage4\\|permissions\\|stage5\\|output-policy\\|iam-users&gt;、段4 は BOOTSTRAP_EXECUTOR=、output-policy は POLICY_SOURCE=）",
		},
		{
			name: "setup-ops-ledger-env-secrets の入れ子の `<>` と `|`",
			in:   "ops-migrate の CI の経路: ops の environment に secret OPS_LEDGER_BUCKET（照合の environment には OPS_LEDGER_KEY_ARN も）を、log-archive の記録の Bucket の名前と、鍵の alias が指す鍵から置く。在れば書かない（PROFILE=<log-archive の read-only の profile> ENVIRONMENTS=<env>-ops-<plan|apply|verify>[,...] REPO=<owner>/<repo>、置き直すなら REPLACE=1）",
			want: "ops-migrate の CI の経路: ops の environment に secret OPS_LEDGER_BUCKET（照合の environment には OPS_LEDGER_KEY_ARN も）を、log-archive の記録の Bucket の名前と、鍵の alias が指す鍵から置く。在れば書かない（PROFILE=&lt;log-archive の read-only の profile&gt; ENVIRONMENTS=&lt;env&gt;-ops-&lt;plan\\|apply\\|verify&gt;[,...] REPO=&lt;owner&gt;/&lt;repo&gt;、置き直すなら REPLACE=1）",
		},
		{
			name: "setup-bootstrap-env-secrets の HTML として読まれる `<owner>/<repo>`",
			in:   "段4・段5: admin の environment に secret AWS_ACCOUNT_ID（資格情報のアカウントの ID）を置く。在れば書かない（ENVIRONMENTS=<env>[,<env>...] REPO=<owner>/<repo>、置き直すなら REPLACE=1）",
			want: "段4・段5: admin の environment に secret AWS_ACCOUNT_ID（資格情報のアカウントの ID）を置く。在れば書かない（ENVIRONMENTS=&lt;env&gt;[,&lt;env&gt;...] REPO=&lt;owner&gt;/&lt;repo&gt;、置き直すなら REPLACE=1）",
		},
		{name: "`|` の前の `\\` は文字参照にし、`|` だけを escape する", in: `x\|y`, want: `x&#92;\|y`},
		{name: "`|` の前に続く2つの `\\` も文字参照にする", in: `x\\|y`, want: `x&#92;&#92;\|y`},
		{name: "末尾の `\\` は文字参照にする", in: `末尾 \`, want: `末尾 &#92;`},
		{name: "`|` に続かない `\\` も文字参照にする", in: `a\b`, want: `a&#92;b`},
		{
			name: "tf-test の `*` はそのまま",
			in:   "terraform test を実行（*.tftest.hcl を持つディレクトリ）",
			want: "terraform test を実行（*.tftest.hcl を持つディレクトリ）",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, escapeCell(tc.in))
		})
	}
}

func Test_renderReadme(t *testing.T) {
	t.Parallel()

	groups := func() map[string][]makedecl.Decl {
		return map[string][]makedecl.Decl{
			"docker/": {{Name: "docker-lint", Desc: "Dockerfile を検査"}, {Name: "pin-images", Desc: "固定（MODE=<a|b>）"}},
			"go/":     {{Name: "go-test", Desc: "Go のテスト"}},
			".":       {{Name: "root-a", Desc: "直下 A"}, {Name: "root-b", Desc: "直下 B"}},
		}
	}

	t.Run("区間の中だけを置き換え、変わった区間を現れた順で返す", func(t *testing.T) {
		t.Parallel()
		in := strings.Replace(appliedReadme, goTable, "", 1)
		in = strings.Replace(in, rootTable, "\n", 1)

		got, changed, err := renderReadme(in, groups(), readmeHeadings)
		require.NoError(t, err)
		assert.Equal(t, appliedReadme, got)
		assert.Equal(t, []string{"go/", "."}, changed)
	})

	t.Run("渡した見出しの組で区間を読み、組の root の節に `.` の表を書く", func(t *testing.T) {
		t.Parallel()
		h := headings{area: "Area", root: "Root"}
		custom := strings.NewReplacer("## "+readmeHeadings.area+"\n", "## Area\n", "### "+readmeHeadings.root+"\n", "### Root\n")

		got, changed, err := renderReadme(custom.Replace(emptyReadme), groups(), h)
		require.NoError(t, err)
		assert.Equal(t, custom.Replace(appliedReadme), got)
		assert.Equal(t, []string{"docker/", "go/", "."}, changed)
	})

	t.Run("生成済みなら同じ全文を返し、変わった区間は無い", func(t *testing.T) {
		t.Parallel()

		got, changed, err := renderReadme(appliedReadme, groups(), readmeHeadings)
		require.NoError(t, err)
		assert.Equal(t, appliedReadme, got)
		assert.Empty(t, changed)
	})

	t.Run("宣言を持つディレクトリに区間が無ければ、そのディレクトリを添えて errMissingRegion", func(t *testing.T) {
		t.Parallel()
		g := groups()
		g["hygiene/"] = []makedecl.Decl{{Name: "typos"}}

		_, _, err := renderReadme(emptyReadme, g, readmeHeadings)
		require.ErrorIs(t, err, errMissingRegion)
		assert.Contains(t, err.Error(), "hygiene/")
	})

	t.Run("区間のディレクトリに宣言が無ければ errOrphanRegion", func(t *testing.T) {
		t.Parallel()
		g := groups()
		delete(g, "go/")

		_, _, err := renderReadme(emptyReadme, g, readmeHeadings)
		require.ErrorIs(t, err, errOrphanRegion)
	})

	t.Run("区間の検査に落ちれば errRegion", func(t *testing.T) {
		t.Parallel()

		_, _, err := renderReadme(strings.Replace(emptyReadme, "<!-- END_MAKE_TARGETS go/ -->", "散文\n<!-- END_MAKE_TARGETS go/ -->", 1), groups(), readmeHeadings)
		require.ErrorIs(t, err, errRegion)
	})
}

func Test_readmeFiles(t *testing.T) {
	t.Parallel()
	t.Run("訳が無ければ正本だけを返す", func(t *testing.T) {
		t.Parallel()
		got, err := readmeFiles(t.TempDir())
		require.NoError(t, err)
		assert.Equal(t, []readmeDoc{{path: readmeFile, h: readmeHeadings}}, got)
	})
	t.Run("訳が在れば正本の後ろに訳を返す", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		path := filepath.Join(root, filepath.FromSlash(readmeTranslation))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, []byte("x\n"), 0o600))
		got, err := readmeFiles(root)
		require.NoError(t, err)
		assert.Equal(t, []readmeDoc{{path: readmeFile, h: readmeHeadings}, {path: readmeTranslation, h: translationHeadings}}, got)
	})
	t.Run("訳の場所を調べられなければ誤りを返す", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		// .makefiles をファイルにすると、その下の stat は ENOTDIR で落ちる（不在ではない）。
		require.NoError(t, os.WriteFile(filepath.Join(root, ".makefiles"), []byte("x"), 0o600))
		_, err := readmeFiles(root)
		require.ErrorIs(t, err, syscall.ENOTDIR)
		assert.Contains(t, err.Error(), readmeTranslation)
	})
}
