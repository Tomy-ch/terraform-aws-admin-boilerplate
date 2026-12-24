package agentrules

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
)

// args は、空白で分けた字面の語の並び。`$` を含む語は字面で決まらない語にし、Prefix は `$` の前までとする。`$` の前に
// `"` を置いた語（`-x="$Y`）は、展開の後も1語に留まる語として `"` を除いて読む。
func args(s string) []Arg {
	var out []Arg
	for _, f := range strings.Fields(s) {
		if i := strings.IndexByte(f, '$'); i >= 0 {
			prefix := f[:i]
			single := strings.HasSuffix(prefix, `"`)
			out = append(out, Arg{Prefix: strings.TrimSuffix(prefix, `"`), Single: single})

			continue
		}
		out = append(out, Arg{Text: f, Literal: true, Prefix: f, Single: true})
	}

	return out
}

// testCtx は、デプロイブランチ production・develop と、線 release/・hotfix/ を持つ宣言。
var testCtx = MatchContext{Branches: branchdecl.Branches{
	Deploy: []branchdecl.DeployBranch{{Branch: "production"}, {Branch: "develop"}},
	Lines:  branchdecl.Lines{Release: "release/", Hotfix: "hotfix/"},
}}

// matchCase は、条件の1件の期待。
type matchCase struct {
	name  string
	args  string
	hit   bool
	known bool
}

func runMatchCases(t *testing.T, m Matcher, cases []matchCase) {
	t.Helper()

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			hit, known := m.match(args(tc.args), testCtx)
			assert.Equal(t, tc.hit, hit, "hit")
			assert.Equal(t, tc.known, known, "known")
		})
	}
}

func Test_MatchContext_protected(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := map[string]bool{
			"production":            true,
			"refs/heads/develop":    true,
			"release/v1.0.0":        true,
			"hotfix/v1.0.1":         true,
			"feature/x":             false,
			"origin/release/v1.0.0": false,
			"productionx":           false,
			"":                      false,
			"refs/heads/":           false,
		}
		for ref, want := range cases {
			t.Run(ref+" の判定", func(t *testing.T) {
				t.Parallel()
				got, known := testCtx.protected(ref)
				assert.True(t, known)
				assert.Equal(t, want, got)
			})
		}

		t.Run("宣言を読めなければ決まらない", func(t *testing.T) {
			t.Parallel()
			_, known := MatchContext{BranchesUnknown: true}.protected("production")
			assert.False(t, known)
		})
	})
}

func Test_StripGlobals(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name string
			tool string
			in   string
			want string
			ok   bool
		}{
			{name: "git の値を取る option と flag を除く", tool: "git", in: "-C dir --no-pager -c a=b push x", want: "push x", ok: true},
			{name: "値を付けた1文字の option と = の形を除く", tool: "git", in: "-Cdir --git-dir=x status", want: "status", ok: true},
			{name: "terraform の -chdir= を除く", tool: "terraform", in: "-chdir=env/dev apply", want: "apply", ok: true},
			{name: "aws の global option を除く", tool: "aws", in: "--profile p --debug s3 ls", want: "s3 ls", ok: true},
			{name: "gh の -R を除く", tool: "gh", in: "-R o/r workflow run", want: "workflow run", ok: true},
			{name: "知らない道具は何も除かない", tool: "make", in: "-s lint", want: "-s lint", ok: true},
			{name: "option だけなら空", tool: "git", in: "-C dir", want: "", ok: true},
			{name: "字面で決まらない語で止める", tool: "git", in: "$X push", want: " push", ok: false},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				rest, ok := StripGlobals(tc.tool, args(tc.in))
				assert.Equal(t, tc.ok, ok)
				texts := make([]string, 0, len(rest))
				for _, a := range rest {
					texts = append(texts, a.Prefix)
				}
				assert.Equal(t, tc.want, strings.Join(texts, " "))
			})
		}
	})
}

func Test_pairs(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("中身ごとに後ろに何も無い形と空白 + * の形を並べる", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, []string{"a", "a *", "b c", "b c *"}, pairs("a", "b c"))
			assert.Empty(t, pairs())
		})
	})
}

func Test_literalTexts(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("すべて字面で決まれば語を返す", func(t *testing.T) {
			t.Parallel()
			got, ok := literalTexts(args("a b"))
			assert.True(t, ok)
			assert.Equal(t, []string{"a", "b"}, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("字面で決まらない語が1つでもあれば ok が false", func(t *testing.T) {
			t.Parallel()
			_, ok := literalTexts(args("a $B"))
			assert.False(t, ok)
		})
	})
}

func Test_anyFlag_match(t *testing.T) {
	t.Parallel()

	m := anyFlag{names: []string{"-migrate-state", "-delete"}}
	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		runMatchCases(t, m, []matchCase{
			{name: "名前の option に当たる", args: "init -migrate-state", hit: true, known: true},
			{name: "= で値を付けた形に当たる", args: "init -migrate-state=true", hit: true, known: true},
			{name: "名前の続きの語に当たらない", args: "find . -deleted", hit: false, known: true},
			{name: "字面で決まらない語があっても、当たれば決まる", args: "find $D -delete", hit: true, known: true},
			{name: "字面で決まらない語があり当たらなければ決まらない", args: "find $D", hit: false, known: false},
			{name: "引用で1語に留まる = の値が字面で決まらなくても、ほかの option は候補にしない", args: `init -backend-config="$X`, hit: false, known: true},
			{name: "引用で1語に留まる = の値が字面で決まらなくても、名前が当たれば当たる", args: `init -migrate-state="$X`, hit: true, known: true},
			{name: "引用の無い = の値は語に分かれうるので決まらない", args: "init -backend-config=$X", hit: false, known: false},
		})
	})
}

func Test_parsePush(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("option・remote・refspec に分け、値を取る option の値を位置に数えない", func(t *testing.T) {
			t.Parallel()
			got, ok := parsePush(args("-C dir push -o ci.skip -u --delete origin a b"))
			assert.True(t, ok)
			assert.Equal(t, gitPush{flags: []string{"-u", "--delete"}, remote: "origin", refspecs: []string{"a", "b"}, delete: true}, got)
		})

		t.Run("-- の後ろはすべて位置の引数", func(t *testing.T) {
			t.Parallel()
			got, ok := parsePush(args("push -- origin -x"))
			assert.True(t, ok)
			assert.Equal(t, gitPush{remote: "origin", refspecs: []string{"-x"}}, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("字面で決まらない語があれば ok が false", func(t *testing.T) {
			t.Parallel()
			_, ok := parsePush(args("push origin $REF"))
			assert.False(t, ok)
			_, ok = parsePush(args("$G push"))
			assert.False(t, ok)
		})
	})
}

func Test_gitPushMatcher_match(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("力ずくの更新", func(t *testing.T) {
			t.Parallel()
			runMatchCases(t, gitPushMatcher{kind: pushForce}, []matchCase{
				{name: "後ろの --force", args: "push origin x --force", hit: true, known: true},
				{name: "= の形の --force-with-lease", args: "push --force-with-lease=x:y origin x", hit: true, known: true},
				{name: "まとめた1文字の f", args: "push -uf origin x", hit: true, known: true},
				{name: "+ の refspec", args: "push origin +x", hit: true, known: true},
				{name: "--mirror", args: "push --mirror origin", hit: true, known: true},
				{name: "ふつうの push は当たらない", args: "push -u origin x", hit: false, known: true},
				{name: "-o の値の f は force でない", args: "push -oflag -u origin feature/topic", hit: false, known: true},
				{name: "まとめた -uo の後ろの語は値", args: "push -uo force origin feature/topic", hit: false, known: true},
				{name: "字面で決まらない refspec", args: "push origin $R", hit: false, known: false},
			})
		})

		t.Run("保護ブランチ", func(t *testing.T) {
			t.Parallel()
			runMatchCases(t, gitPushMatcher{kind: pushProtected}, []matchCase{
				{name: "デプロイブランチ", args: "push origin production", hit: true, known: true},
				{name: "宛先の refs/heads/", args: "push origin HEAD:refs/heads/develop", hit: true, known: true},
				{name: "線の削除", args: "push origin --delete release/v1.0.0", hit: true, known: true},
				{name: ": で始まる削除", args: "push origin :hotfix/v1.0.1", hit: true, known: true},
				{name: "feature は当たらない", args: "push origin feature/x", hit: false, known: true},
				{name: "refspec の無い push は当たらない", args: "push", hit: false, known: true},
			})
		})

		t.Run("tag", func(t *testing.T) {
			t.Parallel()
			runMatchCases(t, gitPushMatcher{kind: pushTag}, []matchCase{
				{name: "--tags", args: "push --tags", hit: true, known: true},
				{name: "--follow-tags", args: "push --follow-tags origin x", hit: true, known: true},
				{name: "tag <名前> の形", args: "push origin tag x", hit: true, known: true},
				{name: "refs/tags/", args: "push origin refs/tags/x", hit: true, known: true},
				{name: "版の形の名前", args: "push origin v1.2.3", hit: true, known: true},
				{name: "宛先の版の形", args: "push origin HEAD:v1.2.3", hit: true, known: true},
				{name: "短い任意の名前は当たらない", args: "push origin foo", hit: false, known: true},
				{name: "線の名前は tag でない", args: "push origin release/v1.0.0", hit: false, known: true},
			})
		})

		t.Run("保護ブランチの宣言を読めなければ、宣言を要る条件だけが決まらない", func(t *testing.T) {
			t.Parallel()
			unknown := MatchContext{BranchesUnknown: true}
			hit, known := gitPushMatcher{kind: pushProtected}.match(args("push origin x"), unknown)
			assert.False(t, hit)
			assert.False(t, known)
			hit, known = gitPushMatcher{kind: pushForce}.match(args("push -f origin x"), unknown)
			assert.True(t, hit)
			assert.True(t, known)
			hit, known = gitSwitchProtected{}.match(args("switch x"), unknown)
			assert.False(t, hit)
			assert.False(t, known)
			hit, known = ghAPIWrite{}.match(args("api -X PUT repos/o/r/rulesets/1"), unknown)
			assert.True(t, hit)
			assert.True(t, known)
			hit, known = ghAPIWrite{}.match(args("api -X DELETE repos/o/r/git/refs/heads/x"), unknown)
			assert.False(t, hit)
			assert.False(t, known)
		})
	})
}

func Test_gitPullRebase_match(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		runMatchCases(t, gitPullRebase{}, []matchCase{
			{name: "--rebase", args: "pull --rebase", hit: true, known: true},
			{name: "-r", args: "pull -r origin x", hit: true, known: true},
			{name: "--rebase=merges", args: "pull --rebase=merges", hit: true, known: true},
			{name: "--rebase=false は当たらない", args: "pull --rebase=false", hit: false, known: true},
			{name: "--no-rebase は当たらない", args: "pull --no-rebase", hit: false, known: true},
			{name: "global option の後ろも読む", args: "-C d pull --rebase", hit: true, known: true},
			{name: "字面で決まらない語", args: "pull $OPT", hit: false, known: false},
			{name: "global option の値が字面で決まらなくても読む", args: "-C $D pull --rebase", hit: true, known: true},
		})
	})
}

func Test_gitAmend_match(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		runMatchCases(t, gitAmend{}, []matchCase{
			{name: "--amend", args: "commit --amend", hit: true, known: true},
			{name: "値の後ろの単独の --amend", args: "commit -m x --amend", hit: true, known: true},
			{name: "-m の値の --amend は flag でない", args: "commit -m --amend", hit: false, known: true},
			{name: "まとめた -am の値の --amend は flag でない", args: "commit -am --amend", hit: false, known: true},
			{name: "-mfoo は値を付けた形", args: "commit -mfoo --amend", hit: true, known: true},
			{name: "--message の値", args: "commit --message --amend", hit: false, known: true},
			{name: "-- の後ろは pathspec", args: "commit -- --amend", hit: false, known: true},
			{name: "--amend の無い commit", args: "commit --no-verify -m x", hit: false, known: true},
			{name: "字面で決まらない語", args: "commit $F", hit: false, known: false},
			{name: "global option の値が字面で決まらなくても読む", args: "-C $D commit", hit: false, known: true},
			{name: "global option の位置の語が字面で決まらない", args: "$G commit --amend", hit: false, known: false},
		})
	})
}

func Test_gitSwitchProtected_match(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		runMatchCases(t, gitSwitchProtected{}, []matchCase{
			{name: "switch の保護ブランチ", args: "switch production", hit: true, known: true},
			{name: "switch の線", args: "switch release/v1.0.0", hit: true, known: true},
			{name: "switch -c の名前が線の形", args: "switch -c release/v9.9.9", hit: true, known: true},
			{name: "switch --create= の名前", args: "switch --create=hotfix/x", hit: true, known: true},
			{name: "線から新しい branch を作る", args: "switch --no-track -c feature/y origin/release/v1.0.0", hit: false, known: true},
			{name: "switch の feature", args: "switch feature/x", hit: false, known: true},
			{name: "checkout の保護ブランチだけ", args: "checkout production", hit: true, known: true},
			{name: "checkout -b の名前が保護", args: "checkout -b develop", hit: true, known: true},
			{name: "checkout の -- の後ろは path", args: "checkout production -- docs/x.md", hit: false, known: true},
			{name: "checkout の位置の引数が2つは path の復元", args: "checkout production x.md", hit: false, known: true},
			{name: "worktree add の保護ブランチ", args: "worktree add ../w production", hit: true, known: true},
			{name: "worktree add -b の新しい branch", args: "worktree add -b feature/z ../w origin/release/v1.0.0", hit: false, known: true},
			{name: "worktree add --reason の値を位置に数えない", args: "worktree add --lock --reason production ../w", hit: false, known: true},
			{name: "worktree の add でない下位コマンド", args: "worktree remove ../w", hit: false, known: true},
			{name: "worktree remove の先が字面で決まらなくても当てない", args: "worktree remove $W", hit: false, known: true},
			{name: "字面で決まらない名前", args: "switch $B", hit: false, known: false},
			{name: "worktree の下位コマンドが無い", args: "worktree", hit: false, known: true},
			{name: "worktree の下位コマンドが字面で決まらない", args: `worktree "$SUB"`, hit: false, known: false},
			{name: "worktree の下位コマンドが変数で後ろに名前", args: "worktree $SUB main", hit: false, known: false},
		})
	})
}

func Test_parseGHAPI(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name string
			in   string
			want ghAPI
		}{
			{name: "method の明示の無い読み取りは GET", in: "api repos/o/r", want: ghAPI{method: "GET", endpoint: "repos/o/r", fields: map[string]string{}}},
			{name: "field が在れば POST", in: "api repos/o/r/x -f a=b -F c=d", want: ghAPI{method: "POST", endpoint: "repos/o/r/x", fields: map[string]string{"a": "b", "c": "d"}}},
			{name: "-XPUT と --method= の形", in: "api -XPUT repos/o/r", want: ghAPI{method: "PUT", endpoint: "repos/o/r", fields: map[string]string{}}},
			{name: "--method=delete を大文字にする", in: "api --method=delete repos/o/r", want: ghAPI{method: "DELETE", endpoint: "repos/o/r", fields: map[string]string{}}},
			{name: "-F の @ の値と --input は読めない入力", in: "api graphql -F query=@q --input x", want: ghAPI{method: "POST", endpoint: "graphql", fields: map[string]string{"query": "@q"}, opaque: true}},
			{name: "-f の @ はそのままの文字列", in: "api graphql -f query=@q", want: ghAPI{method: "POST", endpoint: "graphql", fields: map[string]string{"query": "@q"}}},
			{name: "-R の後ろと --paginate", in: "-R o/r api --paginate repos/o/r", want: ghAPI{method: "GET", endpoint: "repos/o/r", fields: map[string]string{}}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				got, ok := parseGHAPI(args(tc.in))
				assert.True(t, ok)
				assert.Equal(t, tc.want, got)
			})
		}
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, in := range map[string]string{
			"endpoint が無い":   "api -X POST",
			"値の無い末尾の option": "api repos/o/r -X",
			"字面で決まらない語":      "api $URL",
			"下位コマンドが無い":      "-R o/r",
		} {
			t.Run(name+"なら ok が false", func(t *testing.T) {
				t.Parallel()
				_, ok := parseGHAPI(args(in))
				assert.False(t, ok)
			})
		}
	})
}

func Test_apiPath(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			endpoint string
			segs     []string
			repo     bool
		}{
			{endpoint: "/repos/{owner}/{repo}/rulesets/1?x=y", segs: []string{"rulesets", "1"}, repo: true},
			{endpoint: "repos/o/r", segs: []string{}, repo: true},
			{endpoint: "repos/o/r/", segs: []string{}, repo: true},
			{endpoint: "user/repos", segs: []string{"user", "repos"}, repo: false},
		}
		for _, tc := range cases {
			t.Run(tc.endpoint+" を段に分ける", func(t *testing.T) {
				t.Parallel()
				segs, repo := apiPath(tc.endpoint)
				assert.Equal(t, tc.repo, repo)
				assert.Equal(t, tc.segs, segs)
			})
		}
	})
}

func Test_ghAPIWrite_match(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		runMatchCases(t, ghAPIWrite{}, []matchCase{
			{name: "ruleset の PUT", args: "api -X PUT repos/o/r/rulesets/1 --input r.json", hit: true, known: true},
			{name: "ruleset の GET", args: "api repos/o/r/rulesets/1", hit: false, known: true},
			{name: "明示の GET に field", args: "api -X GET repos/o/r/rulesets -f per_page=100", hit: false, known: true},
			{name: "environment の PUT", args: "api repos/{owner}/{repo}/environments/dev -X PUT", hit: true, known: true},
			{name: "secret の書き込み", args: "api -X PUT repos/o/r/actions/secrets/X", hit: true, known: true},
			{name: "dispatches の POST", args: "api repos/o/r/actions/workflows/1/dispatches -f ref=main", hit: true, known: true},
			{name: "workflow の enable", args: "api -X PUT repos/o/r/actions/workflows/1/enable", hit: true, known: true},
			{name: "actions/permissions", args: "api -X PUT repos/o/r/actions/permissions/workflow", hit: true, known: true},
			{name: "branch protection", args: "api -X PUT repos/o/r/branches/production/protection", hit: true, known: true},
			{name: "リポジトリそのものの PATCH", args: "api -X PATCH repos/o/r -f x=y", hit: true, known: true},
			{name: "Private Vulnerability Reporting", args: "api -X PUT repos/o/r/private-vulnerability-reporting", hit: true, known: true},
			{name: "リリースの POST", args: "api repos/o/r/releases -f tag_name=v1.0.0", hit: true, known: true},
			{name: "保護の ref の作成", args: "api repos/o/r/git/refs -f ref=refs/heads/release/v9.9.9 -f sha=x", hit: true, known: true},
			{name: "tag の ref の作成", args: "api repos/o/r/git/refs -f ref=refs/tags/v1.0.0 -f sha=x", hit: true, known: true},
			{name: "feature の ref の作成", args: "api repos/o/r/git/refs -f ref=refs/heads/feature/x -f sha=x", hit: false, known: true},
			{name: "ref の値を読めない ref の作成", args: "api repos/o/r/git/refs --input x.json", hit: false, known: false},
			{name: "保護 ref の削除", args: "api -X DELETE repos/o/r/git/refs/heads/production", hit: true, known: true},
			{name: "feature の ref の削除", args: "api -X DELETE repos/o/r/git/refs/heads/feature/x", hit: false, known: true},
			{name: "ref の名前の中の secrets は secret の API でない", args: "api -X DELETE repos/o/r/git/refs/heads/feature/secrets", hit: false, known: true},
			{name: "contents の path の中の releases は release の API でない", args: "api -X PUT repos/o/r/contents/docs/releases/x.md -f message=m", hit: false, known: true},
			{name: "environment の下の secret", args: "api -X PUT repos/o/r/environments/dev/secrets/X", hit: true, known: true},
			{name: "dependabot の secret", args: "api -X PUT repos/o/r/dependabot/secrets/X", hit: true, known: true},
			{name: "/ を含む線の名前の保護 ref", args: "api -X DELETE repos/o/r/git/refs/heads/release/v1.0.0", hit: true, known: true},
			{name: "force=true の更新", args: "api -X PATCH repos/o/r/git/refs/heads/feature/x -F force=true -f sha=y", hit: true, known: true},
			{name: "tag の ref の削除", args: "api -X DELETE repos/o/r/git/refs/tags/v1.0.0", hit: true, known: true},
			{name: "issue のコメント", args: "api repos/o/r/issues/1/comments -f body=x", hit: false, known: true},
			{name: "HEAD は読み取り", args: "api -X HEAD repos/o/r/branches", hit: false, known: true},
			{name: "ruleset への HEAD も読み取り", args: "api -X HEAD repos/o/r/rulesets/1", hit: false, known: true},
			{name: "OPTIONS は読み取り", args: "api -X OPTIONS repos/o/r/rulesets", hit: false, known: true},
			{name: "短い branches の path への書き込みで落ちない", args: "api -X POST repos/o/r/branches", hit: false, known: true},
			{name: "リポジトリの外の path", args: "api -X POST user/repos", hit: false, known: true},
			{name: "graphql はこの条件の外", args: "api graphql -f query=mutation", hit: false, known: true},
			{name: "endpoint が字面で決まらない", args: "api $URL", hit: false, known: false},
		})
	})
}

func Test_ghGraphQLMutation_match(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name  string
			argv  []Arg
			hit   bool
			known bool
		}{
			{name: "query だけ", argv: []Arg{{Text: "api", Literal: true, Prefix: "api"}, {Text: "graphql", Literal: true, Prefix: "graphql"}, {Text: "-f", Literal: true, Prefix: "-f"}, {Text: "query=query { viewer { login } }", Literal: true, Prefix: "query=query { viewer { login } }"}}, hit: false, known: true},
			{name: "mutation を含む", argv: []Arg{{Text: "api", Literal: true, Prefix: "api"}, {Text: "graphql", Literal: true, Prefix: "graphql"}, {Text: "-f", Literal: true, Prefix: "-f"}, {Text: "query=mutation { x }", Literal: true, Prefix: "query=mutation { x }"}}, hit: true, known: true},
			{name: "@file は読めない", argv: []Arg{{Text: "api", Literal: true, Prefix: "api"}, {Text: "graphql", Literal: true, Prefix: "graphql"}, {Text: "-F", Literal: true, Prefix: "-F"}, {Text: "query=@q.graphql", Literal: true, Prefix: "query=@q.graphql"}}, hit: false, known: false},
			{name: "query の field が無い", argv: []Arg{{Text: "api", Literal: true, Prefix: "api"}, {Text: "graphql", Literal: true, Prefix: "graphql"}, {Text: "-f", Literal: true, Prefix: "-f"}, {Text: "owner=o", Literal: true, Prefix: "owner=o"}}, hit: false, known: false},
			{name: "graphql でない endpoint", argv: []Arg{{Text: "api", Literal: true, Prefix: "api"}, {Text: "repos/o/r", Literal: true, Prefix: "repos/o/r"}}, hit: false, known: true},
			{name: "引数が字面で決まらない", argv: []Arg{{Text: "api", Literal: true, Prefix: "api"}, {Text: "graphql", Literal: true, Prefix: "graphql"}, {Text: "-f", Literal: true, Prefix: "-f"}, {Prefix: "query="}}, hit: false, known: false},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				hit, known := ghGraphQLMutation{}.match(tc.argv, testCtx)
				assert.Equal(t, tc.hit, hit)
				assert.Equal(t, tc.known, known)
			})
		}
	})
}

func Test_graphqlHasMutation(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name string
			doc  string
			want bool
			ok   bool
		}{
			{name: "省略の query", doc: "{ viewer { login } }", want: false, ok: true},
			{name: "名前つきの mutation", doc: "mutation M($i: X!) { addComment(input: $i) { id } }", want: true, ok: true},
			{name: "query と mutation を両方持つ", doc: "query A { a } mutation B { b }", want: true, ok: true},
			{name: "選択の中の mutation という field は操作でない", doc: "query { mutation { id } }", want: false, ok: true},
			{name: "文字列の中の mutation は読まない", doc: `query { search(q: "mutation") { id } }`, want: false, ok: true},
			{name: "ブロック文字列の中の mutation は読まない", doc: `query { search(q: """mutation""") { id } }`, want: false, ok: true},
			{name: "コメントの中の mutation は読まない", doc: "# mutation\nquery { a }", want: false, ok: true},
			{name: "mutations という名前は mutation でない", doc: "query mutations { a }", want: false, ok: true},
			{name: "閉じていないブロック文字列は読めない", doc: `query { a(q: """x) }`, want: false, ok: false},
			{name: "閉じていない文字列は読めない", doc: `query { a(q: "x) }`, want: false, ok: false},
			{name: "ブロック文字列の中の \\\"\"\" は終わりでない", doc: `query { a(q: """left\"""right""") }`, want: false, ok: true},
			{name: "ブロック文字列の中の \\\"\"\" の後に終わりが無ければ読めない", doc: `query { a(q: """left\"""right) }`, want: false, ok: false},
			{name: "エスケープを含む文字列", doc: `query { a(q: "x\"mutation") } mutation { b }`, want: true, ok: true},
			{name: "query の名前が mutation", doc: "query mutation { viewer { login } }", want: false, ok: true},
			{name: "変数の定義を持つ query の後の mutation", doc: "query A($m: Int) { a(x: $m) } mutation B { b }", want: true, ok: true},
			{name: "fragment の型の条件の中の名前は操作でない", doc: "fragment mutation on X { a } query { b }", want: false, ok: true},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				got, ok := graphqlHasMutation(tc.doc)
				assert.Equal(t, tc.ok, ok)
				assert.Equal(t, tc.want, got)
			})
		}
	})
}

func Test_isNameStart(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("英字と _ だけが名前の先頭", func(t *testing.T) {
			t.Parallel()
			for _, c := range []byte("azAZ_") {
				assert.True(t, isNameStart(c), string(c))
			}
			for _, c := range []byte("09-{ ") {
				assert.False(t, isNameStart(c), string(c))
			}
		})
	})
}

func Test_rtkOutside_match(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		runMatchCases(t, rtkOutside{}, []matchCase{
			{name: "git diff は形の中", args: "git diff", hit: false, known: true},
			{name: "git log は形の中", args: "git log --oneline", hit: false, known: true},
			{name: "ls は形の中", args: "ls -la", hit: false, known: true},
			{name: "find は形の中", args: "find . -name x", hit: false, known: true},
			{name: "git push は形の外", args: "git push", hit: true, known: true},
			{name: "git だけは形の外", args: "git", hit: true, known: true},
			{name: "下位コマンドが無ければ形の外", args: "", hit: true, known: true},
			{name: "ほかの下位コマンドは形の外", args: "summary", hit: true, known: true},
			{name: "下位コマンドが字面で決まらない", args: "$X", hit: false, known: false},
			{name: "git の下位コマンドが字面で決まらない", args: "git $X", hit: false, known: false},
		})
	})
}

func Test_restWrite(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		put := ghAPI{method: "PUT", fields: map[string]string{}}
		cases := []struct {
			name  string
			segs  string
			p     ghAPI
			hit   bool
			known bool
		}{
			{name: "リポジトリそのもの", segs: "", p: put, hit: true, known: true},
			{name: "ruleset", segs: "rulesets/1", p: put, hit: true, known: true},
			{name: "actions の secret", segs: "actions/secrets/X", p: put, hit: true, known: true},
			{name: "actions の workflow の一覧は当たらない", segs: "actions/workflows/1", p: put, hit: false, known: true},
			{name: "branch の名前の後ろの protection", segs: "branches/release/v1/protection", p: put, hit: true, known: true},
			{name: "branch の rename は当たらない", segs: "branches/x/rename", p: put, hit: false, known: true},
			{name: "branches だけ", segs: "branches", p: put, hit: false, known: true},
			{name: "git の refs でない段", segs: "git/trees/x", p: put, hit: false, known: true},
			{name: "ref の作成でない refs への書き込み", segs: "git/refs", p: put, hit: false, known: true},
			{name: "/ を含む feature の ref", segs: "git/refs/heads/feature/a/b", p: put, hit: false, known: true},
			{name: "issue", segs: "issues/1", p: put, hit: false, known: true},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				var segs []string
				if tc.segs != "" {
					segs = strings.Split(tc.segs, "/")
				}
				hit, known := restWrite(segs, tc.p, testCtx)
				assert.Equal(t, tc.hit, hit)
				assert.Equal(t, tc.known, known)
			})
		}
	})
}

func Test_blockStringEnd(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name string
			doc  string
			want int
		}{
			{name: "閉じる位置", doc: `ab"""c`, want: 2},
			{name: "逃がした3つの引用符は閉じない", doc: `a\"""b"""`, want: 6},
			{name: "閉じなければ -1", doc: `a\"""b`, want: -1},
			{name: "空", doc: ``, want: -1},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, tc.want, blockStringEnd(tc.doc, 0))
			})
		}
	})
}
