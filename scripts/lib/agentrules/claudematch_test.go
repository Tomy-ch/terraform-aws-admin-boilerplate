package agentrules

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_ParseClaudeRule(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("Tool(spec) を道具の名前と中身に分ける", func(t *testing.T) {
			t.Parallel()
			tool, spec, err := ParseClaudeRule("Bash(git push --force *)")
			require.NoError(t, err)
			assert.Equal(t, "Bash", tool)
			assert.Equal(t, "git push --force *", spec)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for _, rule := range []string{"Bash", "Bash()", "Bash(x", "(x)", "Bash x)"} {
			t.Run(rule+" は ErrClaudeRule", func(t *testing.T) {
				t.Parallel()
				_, _, err := ParseClaudeRule(rule)
				require.ErrorIs(t, err, ErrClaudeRule)
			})
		}
	})
}

func Test_ClaudeVerdict(t *testing.T) {
	t.Parallel()

	p := Permissions{
		Allow: []string{"Bash(rtk ls)", "Bash(rtk ls *)", "Bash(git status)"},
		Ask:   []string{"Bash(aws)", "Bash(aws *)"},
		Deny:  []string{"Bash(aws * delete-*)", "Bash(git commit --amend *)", "Edit(/mise.lock)", "形の誤り"},
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name  string
			tool  string
			input string
			want  Verdict
		}{
			{name: "deny は ask より先に決める", tool: "Bash", input: "aws iam delete-role --role-name r", want: Deny},
			{name: "deny に当たらなければ ask", tool: "Bash", input: "aws s3 ls", want: Ask},
			{name: "複合のどれか1つが deny なら deny", tool: "Bash", input: "rtk ls && git commit --amend", want: Deny},
			{name: "すべての起動が allow なら allow", tool: "Bash", input: "rtk ls -la && git status", want: Allow},
			{name: "allow に当たらない起動が1つでもあれば none", tool: "Bash", input: "rtk ls; echo x", want: None},
			{name: "Edit は path の規則で判定する", tool: "Edit", input: "mise.lock", want: Deny},
			{name: "道具の違う規則は当てない", tool: "Edit", input: "aws s3 ls", want: None},
			{name: "起動の無いコマンドは none", tool: "Bash", input: "# コメントだけ", want: None},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, tc.want, ClaudeVerdict(p, tc.tool, tc.input))
			})
		}
	})

	t.Run("複合の中の deny は、前後のどちらに ask が在っても deny", func(t *testing.T) {
		t.Parallel()
		ab := Permissions{Ask: []string{"Bash(a)"}, Deny: []string{"Bash(b)"}}
		for _, input := range []string{"a && b", "b && a"} {
			assert.Equal(t, Deny, ClaudeVerdict(ab, "Bash", input), input)
		}
	})
}

func Test_claudeRuleMatches(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name string
			rule string
			tool string
			part string
			want bool
		}{
			{name: "Bash の規則は Bash の入力に当てる", rule: "Bash(terraform apply *)", tool: "Bash", part: "terraform apply", want: true},
			{name: "Edit の規則は Edit の入力に当てる", rule: "Edit(**/.terraform.lock.hcl)", tool: "Edit", part: "a/.terraform.lock.hcl", want: true},
			{name: "道具が違えば当てない", rule: "Edit(/x)", tool: "Bash", part: "x", want: false},
			{name: "形の読めない規則は当てない", rule: "Bash terraform", tool: "Bash", part: "Bash terraform", want: false},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, tc.want, claudeRuleMatches(tc.rule, tc.tool, tc.part))
			})
		}
	})
}

func Test_bashSpecRe(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name string
			spec string
			cmd  string
			want bool
		}{
			{name: "末尾の空白 + * は後ろに何も無い形に当たる", spec: "ls *", cmd: "ls", want: true},
			{name: "末尾の空白 + * は引数つきに当たる", spec: "ls *", cmd: "ls -la", want: true},
			{name: "末尾の空白 + * は語の続きに当たらない", spec: "ls *", cmd: "lsof", want: false},
			{name: "末尾の :* は空白 + * と同じ", spec: "ls:*", cmd: "ls -la", want: true},
			{name: "* の無い規則は完全一致", spec: "git checkout production", cmd: "git checkout production -- x", want: false},
			{name: "途中の * は空白をまたぐ", spec: "aws * create-*", cmd: "aws --profile p ec2 create-vpc", want: true},
			{name: "途中の * の前後の空白は両方要る", spec: "aws * s3api get-object *", cmd: "aws s3api get-object --bucket b", want: false},
			{name: "語の途中の * は語の続きに当たる", spec: "git switch release/*", cmd: "git switch release/v1.0.0", want: true},
			{name: "末尾の空白 + * はハイフンの続きに当たらない", spec: "aws * s3api get-object *", cmd: "aws --profile p s3api get-object-acl --bucket b", want: false},
			{name: "正規表現の記号は字句として当てる", spec: "a.b *", cmd: "axb", want: false},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, tc.want, bashSpecRe(tc.spec).MatchString(tc.cmd))
			})
		}
	})
}

func Test_pathSpecMatches(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name string
			spec string
			path string
			want bool
		}{
			{name: "/ で始まれば木の直下から当てる", spec: "/mise.lock", path: "mise.lock", want: true},
			{name: "/ で始まれば深い所の同じ名前に当てない", spec: "/mise.lock", path: "a/mise.lock", want: false},
			{name: "**/ は直下にも当たる", spec: "**/.terraform.lock.hcl", path: ".terraform.lock.hcl", want: true},
			{name: "**/ は深い所にも当たる", spec: "**/.terraform.lock.hcl", path: "env/dev/.terraform.lock.hcl", want: true},
			{name: "* は / をまたがない", spec: "/.codex/rules/*.rules", path: ".codex/rules/a/b.rules", want: false},
			{name: "* は1つの段の中で当たる", spec: "/.codex/rules/*.rules", path: ".codex/rules/git.rules", want: true},
			{name: "** は / をまたぐ", spec: "/docs/**", path: "docs/a/b.md", want: true},
			{name: "? は1文字", spec: "/a?.md", path: "ab.md", want: true},
			{name: "// で始まる絶対の path は相対の path に当てない", spec: "//etc/hosts", path: "etc/hosts", want: false},
			{name: "記号は字句として当てる", spec: "/a.b", path: "axb", want: false},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, tc.want, pathSpecMatches(tc.spec, tc.path))
			})
		}
	})
}

func Test_bashParts(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name string
			cmd  string
			want []string
		}{
			{name: "複合を起動ごとに分ける", cmd: "a x && b y || c; d | e &", want: []string{"a x", "b y", "c", "d", "e"}},
			{name: "先頭の代入と redirect を除く", cmd: "A=1 B=2 terraform apply > out 2>&1", want: []string{"terraform apply"}},
			{name: "包みを剥がす", cmd: "timeout -s KILL 10 nice -n 5 nohup terraform apply", want: []string{"terraform apply"}},
			{name: "コマンド置換の中も起動に数える", cmd: "echo $(git rev-parse HEAD)", want: []string{"echo $(git rev-parse HEAD)", "git rev-parse HEAD"}},
			{name: "引用は書いたまま残す", cmd: `git commit -m "a b"`, want: []string{`git commit -m "a b"`}},
			{name: "包みだけの起動は数えない", cmd: "nohup", want: nil},
			{name: "bash として読めなければ全体を1つにする", cmd: ` terraform apply " `, want: []string{`terraform apply "`}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, tc.want, bashParts(tc.cmd))
			})
		}
	})
}

func Test_skipWrappers(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name  string
			words []string
			want  int
		}{
			{name: "包みが無ければ 0", words: []string{"git", "push"}, want: 0},
			{name: "option の無い包みは1語", words: []string{"nohup", "noglob", "builtin", "x"}, want: 3},
			{name: "command と time の -p を飛ばす", words: []string{"command", "-p", "time", "-p", "x"}, want: 4},
			{name: "timeout は option と期間を飛ばす", words: []string{"timeout", "-k", "5", "--foreground", "10", "x"}, want: 5},
			{name: "nice は -n の値を飛ばす", words: []string{"nice", "-n", "5", "x"}, want: 3},
			{name: "stdbuf は option を飛ばす", words: []string{"stdbuf", "-o", "L", "-eL", "x"}, want: 4},
			{name: "剥がさない包みで止まる", words: []string{"env", "x"}, want: 0},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, tc.want, skipWrappers(tc.words))
			})
		}
	})
}

func Test_skipOptions(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		takes := map[string]bool{"-n": true}
		cases := []struct {
			name  string
			words []string
			from  int
			want  int
		}{
			{name: "- で始まる語を飛ばす", words: []string{"x", "-a", "-b", "y"}, from: 1, want: 3},
			{name: "値を取る option は次の語も飛ばす", words: []string{"x", "-n", "5", "y"}, from: 1, want: 3},
			{name: "option が無ければ動かない", words: []string{"x", "y"}, from: 1, want: 1},
			{name: "末尾の値を取る option でも語の数を超えない", words: []string{"x", "-n"}, from: 1, want: 2},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, tc.want, skipOptions(tc.words, tc.from, takes))
			})
		}
	})
}
