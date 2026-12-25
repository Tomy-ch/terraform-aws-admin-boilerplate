package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// makeRepo は、files（repo からの path → 本文）を置いた repo を建てます。
func makeRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	repo := t.TempDir()
	for name, body := range files {
		writeFile(t, filepath.Join(repo, name), body)
	}
	return repo
}

func Test_readMakeDefs(t *testing.T) {
	t.Parallel()

	t.Run("include を辿って target・変数・define を読み、同じファイルの2度目の include は循環にしない", func(t *testing.T) {
		t.Parallel()

		repo := makeRepo(t, map[string]string{
			"Makefile": "include .makefiles/a.mk .makefiles/b.mk\n-include .makefiles/c.mk\n",
			".makefiles/a.mk": "include .makefiles/shared.mk\n" +
				"override define BODY\n\t@$(call RUN_SCRIPT,g/x,)\nendef\n" +
				"V := one \\\n  two\n" +
				"ifeq ($(M),host)\nG :=\nelse\nG := box\nendif\n",
			".makefiles/b.mk":      "include .makefiles/shared.mk\nt u: p q # 説明\n\techo 1\n.PHONY: t\nt: V2 = x\nt: r ; echo 2\n",
			".makefiles/c.mk":      "",
			".makefiles/shared.mk": "S = 1\n",
		})
		d, err := readMakeDefs(repo)
		require.NoError(t, err)
		assert.Equal(t, []string{"Makefile", ".makefiles/a.mk", ".makefiles/shared.mk", ".makefiles/b.mk", ".makefiles/c.mk"}, d.files)
		assert.Equal(t, []string{"\t@$(call RUN_SCRIPT,g/x,)"}, d.vars["BODY"])
		assert.Equal(t, []string{" one    two"}, d.vars["V"])
		assert.Equal(t, []string{"", " box"}, d.vars["G"], "条件の両側の値を持つ")
		assert.Equal(t, []string{"p", "q", "r"}, d.rules["t"].prereqs)
		assert.Equal(t, []string{"\techo 1", " echo 2"}, d.rules["t"].recipe)
		assert.Equal(t, []string{"p", "q"}, d.rules["u"].prereqs)
		assert.NotContains(t, d.rules, ".PHONY")
		assert.NotContains(t, d.vars, "V2", "target ごとの変数は読まない")
	})

	for name, files := range map[string]map[string]string{
		"Makefile が無い":        {"x.mk": ""},
		"include の先が無い":       {"Makefile": "include .makefiles/missing.mk\n"},
		"include の先が変数を含む":    {"Makefile": "include $(D)/a.mk\n", "$(D)/a.mk": ""},
		"include の先が glob":    {"Makefile": "include .makefiles/*.mk\n", ".makefiles/*.mk": ""},
		"include の先がリポジトリの外":  {"Makefile": "include ../outside.mk\n", "../outside.mk": ""},
		"include の先が絶対の path": {"Makefile": "include /etc/outside.mk\n"},
		"include が循環する":       {"Makefile": "include .makefiles/a.mk\n", ".makefiles/a.mk": "include Makefile\n"},
		"define に endef が無い":  {"Makefile": "define X\n\tbody\n"},
	} {
		t.Run(name+"なら errMakeDefs", func(t *testing.T) {
			t.Parallel()
			_, err := readMakeDefs(makeRepo(t, files))
			require.ErrorIs(t, err, errMakeDefs)
			if name == "include の先が絶対の path" || name == "include の先がリポジトリの外" {
				assert.Contains(t, err.Error(), "リポジトリの外を指します")
			}
		})
	}
}

func Test_makeDefs_readFile(t *testing.T) {
	t.Parallel()

	t.Run("読み込みの途中のファイルを再び読めば循環として落とす", func(t *testing.T) {
		t.Parallel()

		repo := makeRepo(t, map[string]string{"a.mk": "x:\n"})
		d := &makeDefs{rules: map[string]*makeRule{}, vars: map[string][]string{}}
		require.ErrorIs(t, d.readFile(repo, "a.mk", []string{"Makefile", "a.mk"}), errMakeDefs)
		require.NoError(t, d.readFile(repo, "a.mk", []string{"Makefile"}))
		assert.Contains(t, d.rules, "x")
	})
}

func Test_joinContinuations(t *testing.T) {
	t.Parallel()

	t.Run("行末の \\ で続く行を繋ぎ、最後の行が \\ で終われば残りも返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"a  b", "c", "d "}, joinContinuations([]string{`a \`, "b", "c", `d\`}))
	})
}

func Test_stripComment(t *testing.T) {
	t.Parallel()

	t.Run("# から後ろを外し、\\# は外さない", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "a ", stripComment("a # b"))
		assert.Equal(t, `a \# b `, stripComment(`a \# b # c`))
		assert.Equal(t, "", stripComment("# x"))
	})
}

func Test_makeDefs_toolsFrom(t *testing.T) {
	t.Parallel()

	files := map[string]string{
		"Makefile": "include .makefiles/a.mk\n",
		".makefiles/a.mk": "TOOL_BIN = $(call COMPOSE,x)\nCOMPOSE = sh -c '$(1)'\n" +
			"define STEP\n\t@$(call RUN_SCRIPT_HOST,g/step-tool,a)\nendef\n" +
			"WRAP = $(STEP)\n" +
			"entry: pre\n\t$(WRAP)\n\t$(TOOL_BIN) run\n\t${MAKE} --no-print-directory -j2 sub V=1\n\t${call RUN_SCRIPT_HOST_ARGS,g/brace-tool}\n" +
			"pre: missing-file\n\t@$(call RUN_SCRIPT,g/pre-tool,x)\n" +
			"sub:\n\t@$(call BUILD_SCRIPT_HOST,g/sub-tool)\n" +
			"other:\n\t@$(call RUN_SCRIPT,g/unreached,x)\n",
	}

	t.Run("前提・変数・call・$(MAKE) の target を辿り、道具を昇順で返す。辿らない target の道具は含めない", func(t *testing.T) {
		t.Parallel()

		d, err := readMakeDefs(makeRepo(t, files))
		require.NoError(t, err)
		tools, err := d.toolsFrom([]string{"entry"})
		require.NoError(t, err)
		assert.Equal(t, []string{"g/brace-tool", "g/pre-tool", "g/step-tool", "g/sub-tool"}, tools)
	})

	for name, body := range map[string]string{
		// どの例も、ほかの点では道具を1つ起動する（道具が0件の誤りと見分ける）。
		"入口の target が無い":       "entry:\n\t@$(call RUN_SCRIPT,g/t,)\n",
		"道具の名前が変数":             "entry:\n\t@$(call RUN_SCRIPT,g/t,)\n\t@$(call RUN_SCRIPT,$(T),)\n",
		"区分の無い道具の名前":           "entry:\n\t@$(call RUN_SCRIPT,g/t,)\n\t@$(call RUN_SCRIPT,t,)\n",
		"定義の無い call":           "entry:\n\t@$(call RUN_SCRIPT,g/t,)\n\t@$(call UNKNOWN,t)\n",
		"$(MAKE) の target が変数": "entry:\n\t@$(call RUN_SCRIPT,g/t,)\n\t$(MAKE) $(T)\n",
		"道具が1つも無い":             "entry:\n\techo ok\n",
	} {
		t.Run(name+"なら errMakeDefs", func(t *testing.T) {
			t.Parallel()

			d, err := readMakeDefs(makeRepo(t, map[string]string{"Makefile": body}))
			require.NoError(t, err)
			entries := []string{"entry"}
			if name == "入口の target が無い" {
				entries = append(entries, "missing")
			}
			_, err = d.toolsFrom(entries)
			require.ErrorIs(t, err, errMakeDefs)
		})
	}
}

func Test_makeDefs_checkSetJudges(t *testing.T) {
	t.Parallel()

	const (
		layer = "layer-check:\n\t@$(call RUN_SCRIPT_HOST,g/layer-tool,x)\n"
		entry = "\t" + checkSetLine + "\n"
	)

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for name, c := range map[string]struct {
			body string
			want bool
		}{
			"組の入口の字面（テストの側のリテラル）を判定する":                    {layer + "tf-static-check:\n\t@$(call RUN_SCRIPT_HOST,release/check-set,run -set $@ -make \"$(MAKE)\")\n", true},
			"道具の名前を含まない target ごとの変数と正しい recipe が並べば判定する": {layer + "tf-static-check: MODE = strict\ntf-static-check:\n" + entry, true},
			"組が入口の検査を含む組の入口なら判定する":                        {layer + "tf-static-check:\n" + entry, true},
			"組が入口の検査を含まない組の入口なら判定しない":                     {layer + "iac-scan:\n" + entry, false},
			"組の入口が無ければ判定しない":                              {layer, false},
			"含まない組の入口と含む組の入口が並べば判定する":                     {layer + "iac-scan:\n" + entry + "tf-static-check:\n" + entry, true},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				d, err := readMakeDefs(makeRepo(t, map[string]string{"Makefile": c.body}))
				require.NoError(t, err)
				got, err := d.checkSetJudges([]string{"layer-check"})
				require.NoError(t, err)
				assert.Equal(t, c.want, got)
			})
		}

		t.Run("判定する組の入口があれば、toolsFrom が check-set を入口の道具と並べて返す", func(t *testing.T) {
			t.Parallel()
			d, err := readMakeDefs(makeRepo(t, map[string]string{"Makefile": layer + "tf-static-check:\n" + entry}))
			require.NoError(t, err)
			tools, err := d.toolsFrom([]string{"layer-check"})
			require.NoError(t, err)
			assert.Equal(t, []string{"g/layer-tool", "release/check-set"}, tools)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, body := range map[string]string{
			"組の入口の target が lib/checkset の組でない":            layer + "nope:\n" + entry,
			"正しい組の入口と、組でない target の入口が並ぶ":                  layer + "tf-static-check:\n" + entry + "nope:\n" + entry,
			"check-set を変数の中で起動する":                         layer + "CS = " + checkSetLine + "\ntf-static-check:\n\t$(CS)\n",
			"check-set を target ごとの変数の中で起動する":              layer + "tf-static-check: CS = " + checkSetLine + "\ntf-static-check:\n\t$(CS)\n",
			"正しい recipe と、check-set を起動する target ごとの変数が並ぶ": layer + "tf-static-check: CS = " + checkSetLine + "\ntf-static-check:\n" + entry,
			"道具の名前だけを変数に置いて recipe から使う":                   layer + "TOOL = check-set\ntf-static-check:\n\t@$(call RUN_SCRIPT_HOST,$(TOOL),run -set $@ -make \"$(MAKE)\")\n",
			"道具の名前だけを target ごとの変数に置いて recipe から使う":        layer + "tf-static-check: TOOL = check-set\ntf-static-check:\n\t@$(call RUN_SCRIPT_HOST,$(TOOL),run -set $@ -make \"$(MAKE)\")\n",
			"判定する入口の後ろの名前の、組でない target の入口が並ぶ":             layer + "tf-static-check:\n" + entry + "zzz:\n" + entry,
			"判定する入口の前の名前の、組でない target の入口が並ぶ":              layer + "aaa:\n" + entry + "tf-static-check:\n" + entry,
			"入れ子の call で包んで起動する":                           layer + "WRAP = $(1)\ntf-static-check:\n\t@$(call WRAP,$(call RUN_SCRIPT_HOST,release/check-set,run -set $@ -make \"$(MAKE)\"))\n",
			"-set に target の名前と違う組を書く":                     layer + "tf-static-check:\n\t@$(call RUN_SCRIPT_HOST,release/check-set,run -set iac-scan -make \"$(MAKE)\")\n",
			"-make に $(MAKE) のほかを渡す":                       layer + "tf-static-check:\n\t@$(call RUN_SCRIPT_HOST,release/check-set,run -set $@ -make make)\n",
			"別の前置きで起動する":                                   layer + "tf-static-check:\n\t@$(call RUN_SCRIPT,release/check-set,run -set $@ -make \"$(MAKE)\")\n",
			"失敗を無視する - を付ける":                               layer + "tf-static-check:\n\t-" + checkSetLine + "\n",
			"正しい呼び出しの後ろに引数を足す":                             layer + "tf-static-check:\n\t" + checkSetLine + " || true\n",
			"組の入口の recipe にほかの行を並べる":                       layer + "tf-static-check:\n" + entry + "\techo x\n",
			"同じ rule の2行目に組でない組の呼び出しを置く":                   layer + "tf-static-check:\n" + entry + "\t@$(call RUN_SCRIPT_HOST,release/check-set,run -set nope -make \"$(MAKE)\")\n",
		} {
			t.Run(name+"なら errMakeDefs", func(t *testing.T) {
				t.Parallel()
				d, err := readMakeDefs(makeRepo(t, map[string]string{"Makefile": body}))
				require.NoError(t, err)
				_, err = d.checkSetJudges([]string{"layer-check"})
				require.ErrorIs(t, err, errMakeDefs)
				_, err = d.toolsFrom([]string{"layer-check"})
				require.ErrorIs(t, err, errMakeDefs)
			})
		}

		t.Run("組の入口が判定しても、保護する入口から辿る道具が0件なら errMakeDefs", func(t *testing.T) {
			t.Parallel()
			d, err := readMakeDefs(makeRepo(t, map[string]string{"Makefile": "layer-check:\n\techo ok\ntf-static-check:\n" + entry}))
			require.NoError(t, err)
			_, err = d.toolsFrom([]string{"layer-check"})
			require.ErrorIs(t, err, errMakeDefs)
		})
	})
}

func Test_mentionsCheckSet(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		text string
		want bool
	}{
		"組の入口の字面は含む":        {`@$(call RUN_SCRIPT_HOST,release/check-set,run -set $@ -make "$(MAKE)")`, true},
		"入れ子の call の中も含む":   {"$(call WRAP,$(call RUN_SCRIPT_HOST,release/check-set,run))", true},
		"空白の後ろの名前も含む":       {"$(call RUN_SCRIPT, release/check-set)", true},
		"名前だけの値も含む":         {"check-set", true},
		"後ろにハイフンが続く別名は含まない": {"$(call RUN_SCRIPT_HOST,g/check-set-x,run)", false},
		"大文字の変数の名前は含まない":    {"touch $(CHECK_SET_DIR)/$*", false},
		"前にハイフンが続く別名は含まない":  {"x-check-set", false},
		"後ろに英字が続く別名は含まない":   {"check-sets", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, mentionsCheckSet(c.text))
		})
	}
}

func Test_makeDefs_outsideFiles(t *testing.T) {
	t.Parallel()

	t.Run("Makefile と .makefiles/ の下のほかに読み込んだ定義を返す", func(t *testing.T) {
		t.Parallel()

		d := &makeDefs{files: []string{"Makefile", ".makefiles/a.mk", "other/b.mk", ".makefilesx/c.mk"}}
		assert.Equal(t, []string{"other/b.mk", ".makefilesx/c.mk"}, d.outsideFiles())
		assert.Empty(t, (&makeDefs{files: []string{"Makefile"}}).outsideFiles())
	})
}

func Test_toolDirs(t *testing.T) {
	t.Parallel()

	t.Run("道具の名前を scripts/ からのディレクトリにする", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"scripts/a", "scripts/b-c"}, toolDirs([]string{"a", "b-c"}))
	})
}

func Test_makeDefs_readFile_forms(t *testing.T) {
	t.Parallel()

	t.Run("sinclude・代入つきの define・export の行・target ごとの変数・変数の target・:: の規則を読む", func(t *testing.T) {
		t.Parallel()

		d, err := readMakeDefs(makeRepo(t, map[string]string{
			"Makefile": "sinclude .makefiles/a.mk\n.DEFAULT_GOAL := x\nexport V\nunexport\n" +
				"define D :=\n\tbody\nendef\n" +
				"x: export SETUP = $(call RUN_SCRIPT,g/tv,)\n" +
				"$(FILE): src\n\tcp src $@\n" +
				"y:: z\n\techo y\n",
			".makefiles/a.mk": "",
		}))
		require.NoError(t, err)
		assert.Contains(t, d.files, ".makefiles/a.mk")
		assert.Equal(t, []string{"\tbody"}, d.vars["D"])
		assert.Equal(t, []string{" export SETUP = $(call RUN_SCRIPT,g/tv,)"}, d.rules["x"].targetVars)
		assert.Equal(t, []string{"src"}, d.rules["$(FILE)"].prereqs)
		assert.Equal(t, []string{"z"}, d.rules["y"].prereqs)
	})

	t.Run("解釈できない行は errMakeDefs", func(t *testing.T) {
		t.Parallel()

		_, err := readMakeDefs(makeRepo(t, map[string]string{"Makefile": "$(eval X := 1)\n"}))
		require.ErrorIs(t, err, errMakeDefs)
		assert.Contains(t, err.Error(), "解釈できない行")
	})
}

func Test_makeDefs_toolsFrom_forms(t *testing.T) {
	t.Parallel()

	t.Run("target ごとの変数・% の規則・前置きの定義の中の起動も辿る", func(t *testing.T) {
		t.Parallel()

		d, err := readMakeDefs(makeRepo(t, map[string]string{
			"Makefile": "RUN_SCRIPT = sh -c 'x'; $(call RUN_SCRIPT_HOST,g/inner,)\n" +
				"entry: ci-a\n\t@$(call RUN_SCRIPT,g/direct,)\n" +
				"entry: export V = $(call RUN_SCRIPT,g/target-var,)\n" +
				"ci-%: prep-%\n\t@$(call RUN_SCRIPT,g/pattern,)\n" +
				"prep-a:\n\t@$(call RUN_SCRIPT,g/stem-prereq,)\n" +
				"ci-%: export W = $(call RUN_SCRIPT,g/pattern-var,)\n",
		}))
		require.NoError(t, err)
		tools, err := d.toolsFrom([]string{"entry"})
		require.NoError(t, err)
		assert.Equal(t, []string{"g/direct", "g/inner", "g/pattern", "g/pattern-var", "g/stem-prereq", "g/target-var"}, tools)
	})

	for name, body := range map[string]string{
		"call の先が変数":                   "entry:\n\t@$(call RUN_SCRIPT,g/t,)\n\t@$(call $(CHECK),x)\n",
		"変数に入れた $(MAKE) を使う":           "SUB = $(MAKE) -C x\nentry:\n\t@$(call RUN_SCRIPT,g/t,)\n\t$(SUB) other\n",
		"target ごとの変数に入れた $(MAKE) を使う": "entry: SUB = $(MAKE) -C x\nentry:\n\t@$(call RUN_SCRIPT,g/t,)\n\t$(SUB) other\n",
		"波括弧の call の先が変数":              "entry:\n\t@$(call RUN_SCRIPT,g/t,)\n\t@${call $(CHECK),x}\n",
	} {
		t.Run(name+"なら errMakeDefs", func(t *testing.T) {
			t.Parallel()

			d, err := readMakeDefs(makeRepo(t, map[string]string{"Makefile": body}))
			require.NoError(t, err)
			_, err = d.toolsFrom([]string{"entry"})
			require.ErrorIs(t, err, errMakeDefs)
		})
	}
}

func Test_makeDefs_ruleFor(t *testing.T) {
	t.Parallel()

	t.Run("字面の rule に当たる % の規則を足し、字面の rule が無ければ % の規則だけを返す", func(t *testing.T) {
		t.Parallel()

		d := &makeDefs{rules: map[string]*makeRule{
			"ci-a":   {prereqs: []string{"p"}},
			"ci-%":   {prereqs: []string{"q"}},
			"%-b":    {prereqs: []string{"r"}},
			"other%": {prereqs: []string{"s"}},
		}}
		r := d.ruleFor("ci-a")
		require.NotNil(t, r)
		assert.ElementsMatch(t, []string{"p", "q"}, r.prereqs)
		r = d.ruleFor("ci-b")
		require.NotNil(t, r)
		assert.ElementsMatch(t, []string{"q", "r"}, r.prereqs)
		assert.Nil(t, d.ruleFor("nothing"))
		assert.Equal(t, []string{"p"}, d.rules["ci-a"].prereqs, "元の rule を書き換えない")
	})
}

func Test_patternMatch(t *testing.T) {
	t.Parallel()

	t.Run("% を1つ含む target の前後が当たるときだけ真", func(t *testing.T) {
		t.Parallel()
		assert.True(t, patternMatch("ci-%", "ci-apply"))
		assert.True(t, patternMatch("%.o", "a.o"))
		assert.False(t, patternMatch("ci-%", "cd-apply"))
		assert.False(t, patternMatch("ci", "ci"), "% の無い target は規則として当てない")
		assert.False(t, patternMatch("a%a", "a"), "前後が重なる短い target")
		assert.False(t, patternMatch("%-%", "a-b"), "% が2つ")
	})
}

func Test_protectedEntries(t *testing.T) {
	t.Parallel()

	t.Run("保護する入口のどれを外しても、その入口だけが起動する道具が導く集合から落ちる", func(t *testing.T) {
		t.Parallel()

		var body strings.Builder
		for _, e := range protectedEntries {
			body.WriteString(e + ":\n\t@$(call RUN_SCRIPT_HOST_ARGS,g/" + e + "-only)\n")
		}
		d, err := readMakeDefs(makeRepo(t, map[string]string{"Makefile": body.String()}))
		require.NoError(t, err)
		tools, err := d.toolsFrom(protectedEntries)
		require.NoError(t, err)
		want := make([]string, 0, len(protectedEntries))
		for _, e := range protectedEntries {
			want = append(want, "g/"+e+"-only")
		}
		assert.ElementsMatch(t, want, tools)
		assert.ElementsMatch(t, []string{
			"infra-code-gate", "resource-order-check", "layer-check", "root-check", "tf-job-lint", "policy-rego-check", "oidc-job-lint",
		}, protectedEntries, "ADR-0103 決定14 の入口")
	})
}

func Test_withStem(t *testing.T) {
	t.Parallel()

	t.Run("前提の最初の % を、当たった target の stem に置き換える", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"prep-apply", "plain", "x-apply-%"}, withStem([]string{"prep-%", "plain", "x-%-%"}, "ci-%", "ci-apply"))
		assert.Equal(t, []string{"dir/prep-a", "plain"}, withStem([]string{"prep-%", "plain"}, "%.out", "dir/a.out"), "/ の無い規則はファイル名で stem を取り、前提にディレクトリを付ける")
		assert.Equal(t, []string{"prep-a"}, withStem([]string{"prep-%"}, "dir/%.out", "dir/a.out"))
	})
}

// newMakeDefs は、空の makeDefs を返す。
func newMakeDefs() *makeDefs {
	return &makeDefs{rules: map[string]*makeRule{}, vars: map[string][]string{}}
}

func Test_makeDefs_readLines(t *testing.T) {
	t.Parallel()

	t.Run("recipe の行を直前の rule の target へ足し、変数・define・条件の行の後ろの recipe は受けない", func(t *testing.T) {
		t.Parallel()
		d := newMakeDefs()
		lines := []string{"a b: p", "\techo 1", "V = x", "\techo 2", "define D", "body", "endef", "ifeq (1,1)", "", "c:", "\techo 3"}
		require.NoError(t, d.readLines(t.TempDir(), "x.mk", []string{"x.mk"}, lines))
		assert.Equal(t, []string{"\techo 1"}, d.rules["a"].recipe)
		assert.Equal(t, []string{"\techo 1"}, d.rules["b"].recipe)
		assert.Equal(t, []string{"\techo 3"}, d.rules["c"].recipe)
		assert.Equal(t, []string{" x"}, d.vars["V"])
		assert.Equal(t, []string{"body"}, d.vars["D"])
	})

	t.Run("解釈できない行は errMakeDefs", func(t *testing.T) {
		t.Parallel()
		err := newMakeDefs().readLines(t.TempDir(), "x.mk", []string{"x.mk"}, []string{"!!!"})
		require.ErrorIs(t, err, errMakeDefs)
		assert.ErrorContains(t, err, "x.mk: 解釈できない行です: !!!")
	})

	t.Run("include の先を読めなければ、その誤りを返す", func(t *testing.T) {
		t.Parallel()
		err := newMakeDefs().readLines(t.TempDir(), "x.mk", []string{"x.mk"}, []string{"include missing.mk"})
		require.ErrorIs(t, err, errMakeDefs)
	})

	t.Run("endef の無い define は errMakeDefs", func(t *testing.T) {
		t.Parallel()
		err := newMakeDefs().readLines(t.TempDir(), "x.mk", []string{"x.mk"}, []string{"define D", "body"})
		require.ErrorIs(t, err, errMakeDefs)
	})
}

func Test_makeDefs_readIncludes(t *testing.T) {
	t.Parallel()

	t.Run("並んだ先を順に読む", func(t *testing.T) {
		t.Parallel()
		repo := makeRepo(t, map[string]string{"a.mk": "A = 1\n", "b.mk": "B = 2\n"})
		d := newMakeDefs()
		require.NoError(t, d.readIncludes(repo, "Makefile", []string{"Makefile"}, "a.mk  b.mk"))
		assert.Equal(t, []string{"a.mk", "b.mk"}, d.files)
	})

	for name, list := range map[string]string{
		"字面で決まらない先":   "$(D)/a.mk",
		"リポジトリの外を指す先": "../a.mk",
		"絶対の path の先": "/etc/a.mk",
		"実在しない先":      "missing.mk",
	} {
		t.Run(name+"は errMakeDefs", func(t *testing.T) {
			t.Parallel()
			err := newMakeDefs().readIncludes(t.TempDir(), "Makefile", []string{"Makefile"}, list)
			require.ErrorIs(t, err, errMakeDefs)
		})
	}
}

func Test_makeDefs_readDefine(t *testing.T) {
	t.Parallel()

	t.Run("本体を改行で繋いで変数へ足し、endef の行の添字を返す", func(t *testing.T) {
		t.Parallel()
		d := newMakeDefs()
		end, err := d.readDefine("x.mk", "D", []string{"define D", "a", "b", "endef", "c"}, 0)
		require.NoError(t, err)
		assert.Equal(t, 3, end)
		assert.Equal(t, []string{"a\nb"}, d.vars["D"])
	})

	t.Run("本体が空なら空の値を足す", func(t *testing.T) {
		t.Parallel()
		d := newMakeDefs()
		end, err := d.readDefine("x.mk", "D", []string{"define D", "  endef  "}, 0)
		require.NoError(t, err)
		assert.Equal(t, 1, end)
		assert.Equal(t, []string{""}, d.vars["D"])
	})

	t.Run("endef が無ければ errMakeDefs で、変数を足さない", func(t *testing.T) {
		t.Parallel()
		d := newMakeDefs()
		_, err := d.readDefine("x.mk", "D", []string{"define D", "a"}, 0)
		require.ErrorIs(t, err, errMakeDefs)
		assert.NotContains(t, d.vars, "D")
	})
}

func Test_makeDefs_addRule(t *testing.T) {
	t.Parallel()

	t.Run("前提と ; の後ろの recipe を足し、. で始まらない target を recipe の受け手として返す", func(t *testing.T) {
		t.Parallel()
		d := newMakeDefs()
		got := d.addRule("a .PHONY b: p q ; echo 1")
		assert.Equal(t, []string{"a", "b"}, got)
		assert.Equal(t, []string{"p", "q"}, d.rules["a"].prereqs)
		assert.Equal(t, []string{" echo 1"}, d.rules["b"].recipe)
		assert.NotContains(t, d.rules, ".PHONY")
	})

	t.Run("target ごとの変数は targetVars に足し、recipe の受け手を返さない", func(t *testing.T) {
		t.Parallel()
		d := newMakeDefs()
		assert.Nil(t, d.addRule("a b: V = x"))
		assert.Equal(t, []string{" V = x"}, d.rules["a"].targetVars)
		assert.Equal(t, []string{" V = x"}, d.rules["b"].targetVars)
		assert.Empty(t, d.rules["a"].recipe)
	})

	t.Run("同じ target の2度目の rule は足し合わせる", func(t *testing.T) {
		t.Parallel()
		d := newMakeDefs()
		d.addRule("a: p")
		d.addRule("a: q")
		assert.Equal(t, []string{"p", "q"}, d.rules["a"].prereqs)
	})
}

// walkDefs は、makefile の本文を読んだ makeDefs の上の makeWalk を返す。
func walkDefs(t *testing.T, makefile string) *makeWalk {
	t.Helper()
	d, err := readMakeDefs(makeRepo(t, map[string]string{"Makefile": makefile}))
	require.NoError(t, err)
	return &makeWalk{d: d, tools: map[string]bool{}, seenVars: map[string]bool{}}
}

func Test_makeWalk_walkTargets(t *testing.T) {
	t.Parallel()

	t.Run("前提・target ごとの変数・recipe の $(MAKE) の target を辿り、道具を集める", func(t *testing.T) {
		t.Parallel()
		w := walkDefs(t, "a: b\n\t$(MAKE) c\nb:\n\t@$(call RUN_SCRIPT,g/b,)\nc:\n\t@$(call RUN_SCRIPT,g/c,)\n"+
			"a: V = $(call RUN_SCRIPT,g/v,)\nfile.txt:\n")
		require.NoError(t, w.walkTargets([]string{"a", "a", "missing"}))
		assert.Equal(t, map[string]bool{"g/b": true, "g/c": true, "g/v": true}, w.tools)
	})

	t.Run("target ごとの変数が $(MAKE) を持てば errMakeDefs", func(t *testing.T) {
		t.Parallel()
		w := walkDefs(t, "a: V = $(MAKE) b\na:\n\techo\n")
		require.ErrorIs(t, w.walkTargets([]string{"a"}), errMakeDefs)
	})

	t.Run("recipe を辿れなければ、target の名前を付けて返す", func(t *testing.T) {
		t.Parallel()
		w := walkDefs(t, "a:\n\t$(call NOPE,x)\n")
		err := w.walkTargets([]string{"a"})
		require.ErrorIs(t, err, errMakeDefs)
		assert.ErrorContains(t, err, "target a")
	})
}

func Test_makeWalk_scanVar(t *testing.T) {
	t.Parallel()

	t.Run("値の $(MAKE) の target を返し、2度目は辿らない", func(t *testing.T) {
		t.Parallel()
		w := walkDefs(t, "V = $(MAKE) x\nV += $(call RUN_SCRIPT,g/v,)\n")
		got, err := w.scanVar("V")
		require.NoError(t, err)
		assert.Equal(t, []string{"x"}, got)
		assert.True(t, w.tools["g/v"])
		again, err := w.scanVar("V")
		require.NoError(t, err)
		assert.Empty(t, again)
	})

	t.Run("値を辿れなければ誤りを返す", func(t *testing.T) {
		t.Parallel()
		w := walkDefs(t, "V = $(call $(X),y)\n")
		_, err := w.scanVar("V")
		require.ErrorIs(t, err, errMakeDefs)
	})
}

func Test_makeWalk_scan(t *testing.T) {
	t.Parallel()

	t.Run("call と $(MAKE) の target を、その順に返し、変数の参照の道具を集める", func(t *testing.T) {
		t.Parallel()
		w := walkDefs(t, "C = $(MAKE) from-call\nV = $(call RUN_SCRIPT,g/v,)\n")
		got, err := w.scan("$(call C) $(V) $(MAKE) direct")
		require.NoError(t, err)
		assert.Equal(t, []string{"from-call", "direct"}, got)
		assert.True(t, w.tools["g/v"])
	})

	for name, text := range map[string]string{
		"call の先が変数":          "$(call $(X),y)",
		"定義の無い call":          "$(call NOPE)",
		"$(MAKE) を持つ変数の参照":    "$(M)",
		"字面で決まらない $(MAKE) の先": "$(MAKE) $(T)",
	} {
		t.Run(name+"なら errMakeDefs", func(t *testing.T) {
			t.Parallel()
			w := walkDefs(t, "M = $(MAKE) x\n")
			_, err := w.scan(text)
			require.ErrorIs(t, err, errMakeDefs)
		})
	}
}

func Test_makeWalk_scanCalls(t *testing.T) {
	t.Parallel()

	t.Run("前置きの call の道具を集め、前置きと定義の在る call の値を辿る", func(t *testing.T) {
		t.Parallel()
		w := walkDefs(t, "RUN_SCRIPT = $(MAKE) from-launcher\nF = $(MAKE) from-f\n")
		got, err := w.scanCalls("$(call RUN_SCRIPT, g/a ,x) $(call F,y)")
		require.NoError(t, err)
		assert.Equal(t, []string{"from-launcher", "from-f"}, got)
		assert.Equal(t, map[string]bool{"g/a": true}, w.tools)
	})

	t.Run("前置きの道具の名前が字面で決まらなければ errMakeDefs", func(t *testing.T) {
		t.Parallel()
		_, err := walkDefs(t, "").scanCalls("$(call RUN_SCRIPT,$(T),x)")
		require.ErrorIs(t, err, errMakeDefs)
	})

	t.Run("定義の無い call は errMakeDefs", func(t *testing.T) {
		t.Parallel()
		_, err := walkDefs(t, "").scanCalls("$(call NOPE,x)")
		require.ErrorIs(t, err, errMakeDefs)
	})

	t.Run("辿った値の誤りを返す", func(t *testing.T) {
		t.Parallel()
		_, err := walkDefs(t, "F = $(call NOPE)\n").scanCalls("$(call F)")
		require.ErrorIs(t, err, errMakeDefs)
	})
}

func Test_makeWalk_scanVarRefs(t *testing.T) {
	t.Parallel()

	t.Run("$(MAKE) を除く変数の値を辿り、道具を集める", func(t *testing.T) {
		t.Parallel()
		w := walkDefs(t, "V = $(call RUN_SCRIPT,g/v,)\n")
		got, err := w.scanVarRefs("$(MAKE) ${V} $(UNDEFINED)")
		require.NoError(t, err)
		assert.Empty(t, got)
		assert.Equal(t, map[string]bool{"g/v": true}, w.tools)
	})

	t.Run("値に $(MAKE) を持つ変数は errMakeDefs", func(t *testing.T) {
		t.Parallel()
		_, err := walkDefs(t, "V = $(MAKE) x\n").scanVarRefs("$(V)")
		require.ErrorIs(t, err, errMakeDefs)
	})

	t.Run("辿った値の誤りを返す", func(t *testing.T) {
		t.Parallel()
		_, err := walkDefs(t, "V = $(call NOPE)\n").scanVarRefs("$(V)")
		require.ErrorIs(t, err, errMakeDefs)
	})
}

func Test_subMakeTargets(t *testing.T) {
	t.Parallel()

	t.Run("flag と代入を除いた語を target として返す", func(t *testing.T) {
		t.Parallel()
		got, err := subMakeTargets(`$(MAKE) -s a X=1 b; ${MAKE} c`)
		require.NoError(t, err)
		assert.Equal(t, []string{"a", "b", "c"}, got)
	})

	t.Run("$(MAKE) が無ければ空", func(t *testing.T) {
		t.Parallel()
		got, err := subMakeTargets("echo make a")
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("字面で決まらない target は errMakeDefs", func(t *testing.T) {
		t.Parallel()
		_, err := subMakeTargets("$(MAKE) $(T)")
		require.ErrorIs(t, err, errMakeDefs)
	})
}

func Test_checkSetEntryJudges(t *testing.T) {
	t.Parallel()

	entry := &makeRule{recipe: []string{"\t" + checkSetLine}}

	t.Run("組が entries のどれかを含めば判定する", func(t *testing.T) {
		t.Parallel()
		got, err := checkSetEntryJudges("tf-static-check", entry, []string{"x", "layer-check"})
		require.NoError(t, err)
		assert.True(t, got)
	})

	t.Run("組が entries を含まなければ判定しない", func(t *testing.T) {
		t.Parallel()
		got, err := checkSetEntryJudges("tf-static-check", entry, []string{"x"})
		require.NoError(t, err)
		assert.False(t, got)
	})

	for name, c := range map[string]struct {
		target string
		rule   *makeRule
	}{
		"target ごとの変数が check-set を起動する": {"tf-static-check", &makeRule{targetVars: []string{"CS = check-set"}, recipe: entry.recipe}},
		"recipe が2行ある":                  {"tf-static-check", &makeRule{recipe: []string{"\t" + checkSetLine, "\techo"}}},
		"recipe が組の入口の字面でない":            {"tf-static-check", &makeRule{recipe: []string{"\t" + checkSetLine + " || true"}}},
		"target が組でない":                  {"nope", entry},
	} {
		t.Run(name+"なら errMakeDefs", func(t *testing.T) {
			t.Parallel()
			_, err := checkSetEntryJudges(c.target, c.rule, []string{"layer-check"})
			require.ErrorIs(t, err, errMakeDefs)
		})
	}
}
