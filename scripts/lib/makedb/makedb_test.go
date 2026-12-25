package makedb

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// dbText は、make -p の出力の形の、規則と変数を持つデータベース。
const dbText = "# Variables\n\n" +
	"# makefile (from `.makefiles/runner.mk', line 3)\n" +
	"RUN_SCRIPT = go run $(TOOL_FLAGS) ./$(1)\n" +
	"# `override' directive (from `.makefiles/flags.mk', line 1)\n" +
	"TOOL_FLAGS := -trimpath $(call RUN_SCRIPT,terraform/flagged)\n" +
	"# makefile (from `.makefiles/unused.mk', line 1)\n" +
	"UNUSED := x\n" +
	"# makefile (from `.makefiles/defs.mk', line 5)\n" +
	"define CHECK_BODY\n" +
	"@echo $(1)\n" +
	"endef\n" +
	"# Files\n\n" +
	"# Not a target:\n" +
	".PHONY: a b\n" +
	"#  Implicit rule search has not been done.\n\n" +
	"a: b | c\n" +
	"#  Phony target (prerequisite of .PHONY).\n" +
	"#  recipe to execute (from `.makefiles/a.mk', line 2):\n" +
	"\t@$(call RUN_SCRIPT,terraform/tf-gates)\n" +
	"\t@$(MAKE) d RUNNER_MODE=host && echo done\n\n" +
	"b:\n" +
	"#  commands to execute (from `.makefiles/b.mk', line 4):\n" +
	"\t@$(call CHECK_BODY,x)\n\n" +
	"c:\n\n" +
	"d::\n" +
	"#  recipe to execute (from `.makefiles/d.mk', line 1):\n" +
	"\t@first\n\n" +
	"d::\n" +
	"#  recipe to execute (from `.makefiles/d.mk', line 3):\n" +
	"\t@second\n\n" +
	"e:\n" +
	"#  recipe to execute (from `.makefiles/e.mk', line 1):\n" +
	"\t@true\n\n" +
	"# VPATH Search Paths\n"

func noExtra(string, []string) ([]string, error) { return nil, nil }

func TestParse(t *testing.T) {
	t.Parallel()

	t.Run("規則の前提と recipe の起点、変数の起点と値を読む", func(t *testing.T) {
		t.Parallel()
		db, err := Parse(dbText)
		require.NoError(t, err)
		assert.Equal(t, Rule{Deps: []string{"b", "c"}, File: ".makefiles/a.mk", Recipe: []string{"@$(call RUN_SCRIPT,terraform/tf-gates)", "@$(MAKE) d RUNNER_MODE=host && echo done"}}, db.Rules["a"])
		assert.Equal(t, ".makefiles/b.mk", db.Rules["b"].File)
		assert.Equal(t, Rule{Deps: []string{}}, db.Rules["c"])
		assert.Equal(t, Var{File: ".makefiles/defs.mk", Value: "@echo $(1)"}, db.Vars["CHECK_BODY"])
		assert.Equal(t, Var{File: ".makefiles/flags.mk", Value: "-trimpath $(call RUN_SCRIPT,terraform/flagged)"}, db.Vars["TOOL_FLAGS"])
		assert.Equal(t, []string{"@first", "@second"}, db.Rules["d"].Recipe)
	})

	// 読み取りが壊れて規則を1つも拾わないまま空の閉包を返すと、paths が黙って空になる。
	t.Run("規則が1つも無ければ ErrEmpty", func(t *testing.T) {
		t.Parallel()
		_, err := Parse("# Variables\nX := 1\n")
		require.ErrorIs(t, err, ErrEmpty)
	})
}

func TestDB_Reach(t *testing.T) {
	t.Parallel()
	db, err := Parse(dbText)
	require.NoError(t, err)

	t.Run("前提・$(MAKE) の入口・参照する変数（override の変数も）を辿り、recipe と値を返す", func(t *testing.T) {
		t.Parallel()
		got, err := db.Reach([]string{"a"}, noExtra)
		require.NoError(t, err)
		assert.Contains(t, got.Texts, "go run $(TOOL_FLAGS) ./$(1)")
		assert.Contains(t, got.Texts, "-trimpath $(call RUN_SCRIPT,terraform/flagged)")
		assert.Contains(t, got.Texts, "@first\n@second")
		assert.Contains(t, got.Texts, "@echo $(1)")
		assert.NotContains(t, got.Texts, "x")
	})

	t.Run("extra が返す入口も辿る", func(t *testing.T) {
		t.Parallel()
		got, err := db.Reach([]string{"d"}, func(target string, _ []string) ([]string, error) {
			if target == "d" {
				return []string{"e"}, nil
			}
			return nil, nil
		})
		require.NoError(t, err)
		assert.Equal(t, []string{"@first\n@second", "@true"}, got.Texts)
	})

	t.Run("辿る入口がデータベースに無ければ ErrUnknownTarget", func(t *testing.T) {
		t.Parallel()
		_, err := db.Reach([]string{"none"}, noExtra)
		require.ErrorIs(t, err, ErrUnknownTarget)
	})

	t.Run("extra の誤りを返す", func(t *testing.T) {
		t.Parallel()
		_, err := db.Reach([]string{"a"}, func(string, []string) ([]string, error) { return nil, ErrEmpty })
		require.ErrorIs(t, err, ErrEmpty)
	})
}

func Test_isRuleLine(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		l    string
		want bool
	}{
		"規則の行":   {"a: b", true},
		"注記":     {"# a: b", false},
		"recipe": {"\ta: b", false},
		"変数の代入":  {"A := b", false},
		"空の行":    {"", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, isRuleLine(c.l))
		})
	}
}

func Test_readVar(t *testing.T) {
	t.Parallel()

	t.Run("define の本体を endef まで読み、最後の行の位置を返す", func(t *testing.T) {
		t.Parallel()
		db := DB{Vars: map[string]Var{}}
		lines := []string{"# makefile (from `x.mk', line 1)", "define A", "l1", "l2", "endef", "z"}
		assert.Equal(t, 4, readVar(db, lines, 0))
		assert.Equal(t, Var{File: "x.mk", Value: "l1\nl2"}, db.Vars["A"])
	})

	t.Run("代入の行を読む", func(t *testing.T) {
		t.Parallel()
		db := DB{Vars: map[string]Var{}}
		assert.Equal(t, 1, readVar(db, []string{"# makefile (from `x.mk', line 1)", "override B ?= v"}, 0))
		assert.Equal(t, Var{File: "x.mk", Value: "v"}, db.Vars["B"])
	})
}

func Test_readRule(t *testing.T) {
	t.Parallel()

	t.Run("二重のコロンと順序だけの前提を読み、空の行で止める", func(t *testing.T) {
		t.Parallel()
		db := DB{Rules: map[string]Rule{}}
		lines := []string{"a:: b | c", "#  recipe to execute (from `a.mk', line 1):", "\tx", "", "d:"}
		assert.Equal(t, 3, readRule(db, lines, 0))
		assert.Equal(t, Rule{Deps: []string{"b", "c"}, File: "a.mk", Recipe: []string{"x"}}, db.Rules["a"])
	})
}

func Test_refs(t *testing.T) {
	t.Parallel()

	t.Run("$(NAME)・${NAME}・$(call NAME,...) の名前を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"A", "B", "C"}, refs("$(A) ${B} $(call C,x)"))
	})
}

func Test_makeTargets(t *testing.T) {
	t.Parallel()

	t.Run("option と代入を除き、シェルの区切りで止める", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"x", "y"}, makeTargets([]string{"@$(MAKE) -s x V=1 y && $(MAKE) -k", "@echo z"}))
	})
}

// FuzzParse は、Parse と Reach が、途切れた define や注記と recipe の境界の崩れた入力でも panic せずに返ることを見る。
func FuzzParse(f *testing.F) {
	for _, seed := range []string{dbText, "# Files\na:\n", "# makefile (from `x', line 1)\ndefine A\n", "# Files\na: a\n\t$(MAKE) a\n"} {
		f.Add(seed)
	}
	f.Fuzz(func(_ *testing.T, in string) {
		db, err := Parse(in)
		if err != nil {
			return
		}
		for name := range db.Rules {
			_, _ = db.Reach([]string{name}, noExtra)
		}
	})
}

func TestDB_Reach_doubleColon(t *testing.T) {
	t.Parallel()

	t.Run("二重のコロンの各項の前提を辿る", func(t *testing.T) {
		t.Parallel()
		db, err := Parse("# Files\n\nt:: p\n#  recipe to execute (from `x', line 1):\n\t@one\n\nt:: q\n#  recipe to execute (from `x', line 3):\n\t@two\n\np:\n#  recipe to execute (from `x', line 5):\n\t@from-p\n\nq:\n#  recipe to execute (from `x', line 7):\n\t@from-q\n\n# VPATH Search Paths\n")
		require.NoError(t, err)
		got, err := db.Reach([]string{"t"}, noExtra)
		require.NoError(t, err)
		assert.Contains(t, got.Texts, "@from-p")
		assert.Contains(t, got.Texts, "@from-q")
	})
}
