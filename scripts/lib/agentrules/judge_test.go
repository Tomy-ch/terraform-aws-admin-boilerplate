package agentrules

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_StrongerDecision(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("強い方を返し、同じ強さなら先の方", func(t *testing.T) {
			t.Parallel()
			a := Decision{Verdict: Ask, ID: "a"}
			b := Decision{Verdict: Deny, ID: "b"}
			c := Decision{Verdict: Ask, ID: "c"}
			assert.Equal(t, b, StrongerDecision(a, b))
			assert.Equal(t, b, StrongerDecision(b, a))
			assert.Equal(t, a, StrongerDecision(a, c))
			assert.Equal(t, a, StrongerDecision(a, Decision{}))
		})
	})
}

func Test_Judge(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name string
			tool string
			args string
			want Verdict
			id   string
		}{
			{name: "当たった行のうち強い方", tool: "aws", args: "secretsmanager get-secret-value", want: Deny, id: "aws.secret"},
			{name: "同じ強さなら表で先の行（aws.write は aws.any より先）", tool: "aws", args: "iam delete-role", want: Ask, id: "aws.write"},
			{name: "書き込みでない aws は規則なし", tool: "aws", args: "s3 ls", want: None},
			{name: "global option を除いて Pattern に当てる", tool: "terraform", args: "-chdir=x apply", want: Deny, id: "tf.apply"},
			{name: "terraform の読み取りは規則なし", tool: "terraform", args: "state list", want: None},
			{name: "terraform console は規則なし", tool: "terraform", args: "console", want: None},
			{name: "Pattern の語が字面で決まらなければ Unknown", tool: "git", args: "$SUB x", want: Deny},
			{name: "allow の行は当てない", tool: "rtk", args: "git diff", want: None},
			{name: "表に無い道具", tool: "ls", args: "-la", want: None},
			{name: "Pattern より短い", tool: "gh", args: "secret", want: None},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				got := Judge(tc.tool, args(tc.args), testCtx)
				assert.Equal(t, tc.want, got.Verdict)
				if tc.id != "" {
					assert.Equal(t, tc.id, got.ID)
					assert.NotEmpty(t, got.Reason)
				}
			})
		}

		t.Run("同じ強さなら、字面で当たった行を Unknown の行より先にする（保護ブランチの宣言を読めないときのタグ宛ての push）", func(t *testing.T) {
			t.Parallel()
			got := Judge("git", args("push origin v1.2.3"), MatchContext{BranchesUnknown: true})
			assert.Equal(t, Ask, got.Verdict)
			assert.Equal(t, "git.push.tag", got.ID)
			assert.False(t, got.Unknown)
		})
	})
}

func Test_judgeOp(t *testing.T) {
	t.Parallel()

	op := Op{ID: "x", Pattern: [][]string{{"git"}, {"push"}}, Match: gitPushMatcher{kind: pushForce}, Claude: Deny, Unknown: Deny}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name      string
			args      string
			globalsOK bool
			want      Verdict
			unknown   bool
		}{
			{name: "Pattern と条件に当たれば判定", args: "push -f", globalsOK: true, want: Deny},
			{name: "条件に当たらなければ None", args: "push origin x", globalsOK: true, want: None},
			{name: "条件の語が字面で決まらなければ Unknown", args: "push $R", globalsOK: true, want: Deny, unknown: true},
			{name: "Pattern に当たらなければ None", args: "pull -f", globalsOK: true, want: None},
			{name: "global option が字面で決まらなければ Unknown", args: "push -f", globalsOK: false, want: Deny, unknown: true},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				a := args(tc.args)
				got, unknown := judgeOp(op, a, a, tc.globalsOK, testCtx)
				assert.Equal(t, tc.want, got)
				assert.Equal(t, tc.unknown, unknown)
			})
		}

		t.Run("条件の無い行は Pattern だけで判定", func(t *testing.T) {
			t.Parallel()
			o := Op{ID: "y", Pattern: [][]string{{"git"}, {"rebase"}}, Claude: Deny, Unknown: Deny}
			a := args("rebase main")
			got, unknown := judgeOp(o, a, a, true, testCtx)
			assert.Equal(t, Deny, got)
			assert.False(t, unknown)
		})

		t.Run("Unknown の無い ask の行は、語が字面で決まらなければ規則なし", func(t *testing.T) {
			t.Parallel()
			o := Op{ID: "z", Pattern: [][]string{{"git"}, {"push"}}, Match: gitPushMatcher{kind: pushTag}, Claude: Ask}
			a := args("push $R")
			got, unknown := judgeOp(o, a, a, true, testCtx)
			assert.Equal(t, None, got)
			assert.True(t, unknown)
			a = args("push --tags")
			got, _ = judgeOp(o, a, a, true, testCtx)
			assert.Equal(t, Ask, got, "字面で当たれば ask")
		})
	})
}

func Test_contains(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("等しい語を持つか", func(t *testing.T) {
			t.Parallel()
			assert.True(t, contains([]string{"a", "b"}, "b"))
			assert.False(t, contains([]string{"a"}, "ab"))
			assert.False(t, contains(nil, ""))
		})
	})
}

func Test_Tools(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("deny か ask の行を持つ道具だけを、重複なく返す", func(t *testing.T) {
			t.Parallel()
			got := Tools()
			assert.ElementsMatch(t, []string{"git", "gh", "terraform", "aws", "rtk"}, got)
		})
	})
}

func Test_Contract(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("Generate が settings.json に書く版と同じ", func(t *testing.T) {
			t.Parallel()
			stmts, recipes := soundMake()
			out, err := Generate(stmts, recipes, testBranches)
			require.NoError(t, err)
			assert.Contains(t, out.Files[SettingsFile], "-contract "+Contract()+`"`)
		})
	})
}
