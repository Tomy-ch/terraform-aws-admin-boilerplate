package agentrules

import (
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"mvdan.cc/sh/v3/syntax"
)

func Test_ParseCodexRules(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("コメントと複数の prefix_rule を、選択肢・justification・match まで読む", func(t *testing.T) {
			t.Parallel()
			src := strings.ReplaceAll(`# 先頭の注記
prefix_rule(
	pattern = ["git", "push", ["--force", "-f"]],
	decision = "forbidden",
	justification = "履歴を書き換えない（\"引用\"）",
	match = [["git", "push", "-f"]],
)
# 間の注記
prefix_rule(pattern = ["aws"], decision = "forbidden")
`, "\t", "    ")
			got, err := ParseCodexRules(src)
			require.NoError(t, err)
			assert.Equal(t, []CodexRule{
				{
					Pattern:       [][]string{{"git"}, {"push"}, {"--force", "-f"}},
					Decision:      "forbidden",
					Justification: `履歴を書き換えない（"引用"）`,
					Match:         [][]string{{"git", "push", "-f"}},
				},
				{Pattern: [][]string{{"aws"}}, Decision: "forbidden"},
			}, got)
		})

		t.Run("コメントだけのファイルは0件", func(t *testing.T) {
			t.Parallel()
			got, err := ParseCodexRules("# 注記だけ\n\n")
			require.NoError(t, err)
			assert.Empty(t, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		cases := map[string]string{
			"prefix_rule でない呼び出し":      `host_rule(pattern = ["x"], decision = "forbidden")`,
			"開き括弧が無い":                  `prefix_rule pattern`,
			"= の無い引数":                  `prefix_rule(pattern ["x"])`,
			"閉じていない文字列":                "prefix_rule(pattern = [\"x\n\"], decision = \"forbidden\")",
			"閉じていない list":              `prefix_rule(pattern = ["x"`,
			"閉じていない prefix_rule":       `prefix_rule(pattern = ["x"], decision = "forbidden"`,
			"文字列でも list でもない値":         `prefix_rule(pattern = x)`,
			"pattern の無い prefix_rule":  `prefix_rule(decision = "forbidden")`,
			"decision の無い prefix_rule": `prefix_rule(pattern = ["x"])`,
			"知らないキーワード引数":              `prefix_rule(pattern = ["x"], decision = "forbidden", note = "y")`,
			"外せないエスケープ":                `prefix_rule(pattern = ["\q"], decision = "forbidden")`,
		}
		for name, src := range cases {
			t.Run(name+"なら ErrCodexRules", func(t *testing.T) {
				t.Parallel()
				_, err := ParseCodexRules(src)
				require.ErrorIs(t, err, ErrCodexRules)
			})
		}

		t.Run("正常な規則の後ろが不正なら、読んだ規則を返さず不正な位置を添える", func(t *testing.T) {
			t.Parallel()
			src := "prefix_rule(pattern = [\"x\"], decision = \"forbidden\")\nprefix_rule pattern"
			got, err := ParseCodexRules(src)
			require.ErrorIs(t, err, ErrCodexRules)
			assert.Nil(t, got)
			assert.Contains(t, err.Error(), "'(' が要る位置: "+strconv.Itoa(strings.LastIndex(src, "pattern")))
		})
	})
}

func Test_assignRuleArg(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("4つのキーをそれぞれの欄へ置く", func(t *testing.T) {
			t.Parallel()
			var r CodexRule
			require.NoError(t, assignRuleArg(&r, "pattern", []any{"gh", []any{"a", "b"}}))
			require.NoError(t, assignRuleArg(&r, "decision", "forbidden"))
			require.NoError(t, assignRuleArg(&r, "justification", "理由"))
			require.NoError(t, assignRuleArg(&r, "match", []any{[]any{"gh", "a"}}))
			assert.Equal(t, CodexRule{
				Pattern:       [][]string{{"gh"}, {"a", "b"}},
				Decision:      "forbidden",
				Justification: "理由",
				Match:         [][]string{{"gh", "a"}},
			}, r)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name string
			key  string
			v    any
		}{
			{name: "pattern が list でない", key: "pattern", v: "x"},
			{name: "decision が文字列でない", key: "decision", v: []any{"x"}},
			{name: "justification が文字列でない", key: "justification", v: []any{}},
			{name: "match が list でない", key: "match", v: "x"},
			{name: "match の要素が文字列の list でない", key: "match", v: []any{"x"}},
			{name: "知らないキー", key: "note", v: "x"},
		}
		for _, tc := range cases {
			t.Run(tc.name+"なら ErrCodexRules", func(t *testing.T) {
				t.Parallel()
				var r CodexRule
				require.ErrorIs(t, assignRuleArg(&r, tc.key, tc.v), ErrCodexRules)
			})
		}
	})
}

func Test_toPattern(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("文字列は1つの選択肢、list は選択肢の並びにする", func(t *testing.T) {
			t.Parallel()
			got, ok := toPattern([]any{"make", []any{"-s", "-k"}})
			require.True(t, ok)
			assert.Equal(t, [][]string{{"make"}, {"-s", "-k"}}, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		cases := map[string]any{
			"list でない":     "make",
			"空の選択肢":        []any{[]any{}},
			"選択肢に文字列でないもの": []any{[]any{[]any{"x"}}},
		}
		for name, v := range cases {
			t.Run(name+"なら ok が false", func(t *testing.T) {
				t.Parallel()
				_, ok := toPattern(v)
				assert.False(t, ok)
			})
		}
	})
}

func Test_toStrings(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("文字列の list を並びにする", func(t *testing.T) {
			t.Parallel()
			got, ok := toStrings([]any{"a", "b"})
			require.True(t, ok)
			assert.Equal(t, []string{"a", "b"}, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("list でないか、文字列でない要素を持てば ok が false", func(t *testing.T) {
			t.Parallel()
			_, ok := toStrings("a")
			assert.False(t, ok)
			_, ok = toStrings([]any{"a", []any{}})
			assert.False(t, ok)
		})
	})
}

func Test_CodexMatches(t *testing.T) {
	t.Parallel()

	rule := CodexRule{Pattern: [][]string{{"git"}, {"push"}, {"--force", "-f"}}, Decision: "forbidden"}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name string
			argv []string
			want bool
		}{
			{name: "選択肢の1つに先頭から当たれば当たる", argv: []string{"git", "push", "-f"}, want: true},
			{name: "後ろに語が続いても当たる", argv: []string{"git", "push", "--force", "origin"}, want: true},
			{name: "位置がずれれば当たらない", argv: []string{"git", "push", "origin", "--force"}, want: false},
			{name: "pattern より短ければ当たらない", argv: []string{"git", "push"}, want: false},
			{name: "= の形は別の字句", argv: []string{"git", "push", "--force=x"}, want: false},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, tc.want, CodexMatches(rule, tc.argv))
			})
		}
	})
}

func Test_CodexVerdict(t *testing.T) {
	t.Parallel()

	rules := []CodexRule{
		{Pattern: [][]string{{"git"}, {"commit"}, {"--amend"}}, Decision: "forbidden"},
		{Pattern: [][]string{{"make"}, {"ci-trail"}}, Decision: "forbidden"},
		{Pattern: [][]string{{"ls"}}, Decision: "prompt"},
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name    string
			command string
			want    Verdict
		}{
			{name: "forbidden の rule に当たれば Forbidden", command: "git commit --amend", want: Forbidden},
			{name: "複合の後ろの起動も当てる", command: "git status && git commit --amend -m x", want: Forbidden},
			{name: "先頭の代入は外して当てる", command: "A=1 git commit --amend", want: Forbidden},
			{name: "字面で決まらない語より前で当たれば Forbidden", command: `make ci-trail RAW="$X"`, want: Forbidden},
			{name: "字面で決まらない語は字句と等しくない", command: `git "$SUB" --amend`, want: None},
			{name: "forbidden でない rule は判定に入れない", command: "ls -la", want: None},
			{name: "bash -c の中は読まない", command: "bash -c 'git commit --amend'", want: None},
			{name: "bash として読めなければ None", command: `git commit --amend "`, want: None},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, tc.want, CodexVerdict(rules, tc.command))
			})
		}

		t.Run("fixture の codex_now が、凍結した今の rules と木 S の make-targets.rules の判定と合う", func(t *testing.T) {
			t.Parallel()
			rules := append(readBaseline(t), treeMakeRules(t)...)
			for _, fx := range loadFixtures(t) {
				if fx.Tool != "Bash" {
					continue
				}
				assert.Equal(t, fx.CodexNow, CodexVerdict(rules, fx.Command), fx.Note)
			}
		})
	})
}

func Test_wordText(t *testing.T) {
	t.Parallel()

	word := func(t *testing.T, src string) *syntax.Word {
		t.Helper()
		f, err := syntax.NewParser().Parse(strings.NewReader("x "+src), "")
		require.NoError(t, err)

		return f.Stmts[0].Cmd.(*syntax.CallExpr).Args[1]
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name string
			src  string
			want string
			lit  bool
		}{
			{name: "引用の無い語", src: `abc`, want: "abc", lit: true},
			{name: "一重と二重の引用を外してつなぐ", src: `a'b c'"d"`, want: "ab cd", lit: true},
			{name: "引用の外の \\ を外す", src: `\;`, want: ";", lit: true},
			{name: "変数を含めば字面で決まらない", src: `"$X"`, want: "", lit: false},
			{name: "コマンド置換を含めば字面で決まらない", src: `a$(b)`, want: "", lit: false},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				got, lit := wordText(word(t, tc.src))
				assert.Equal(t, tc.lit, lit)
				assert.Equal(t, tc.want, got)
			})
		}
	})
}

func Test_unescapeLit(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := map[string]string{
			`abc`:  "abc",
			`a\ b`: "a b",
			`\\`:   `\`,
			`a\`:   `a\`,
		}
		for in, want := range cases {
			t.Run(in+" を外す", func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, want, unescapeLit(in))
			})
		}
	})
}
