package main

import (
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"mvdan.cc/sh/v3/syntax"

	"terraform-aws-boilerplate/scripts/lib/agentrules"
	"terraform-aws-boilerplate/scripts/lib/shcall"
)

// parseBash は、src を bash として読んだ構文木を返します。
func parseBash(t *testing.T, src string) *syntax.File {
	t.Helper()
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(src), "")
	require.NoError(t, err)

	return f
}

// firstStmt は、src の最初の文を返します。
func firstStmt(t *testing.T, src string) *syntax.Stmt {
	t.Helper()
	f := parseBash(t, src)
	require.NotEmpty(t, f.Stmts)

	return f.Stmts[0]
}

// recorded は、走査が記録したディレクトリを、起動の位置の順に並べます。
func recorded(w cwdWalker) []string {
	var offsets []int
	for o := range w.out {
		offsets = append(offsets, o)
	}
	sort.Ints(offsets)
	out := make([]string, 0, len(offsets))
	for _, o := range offsets {
		out = append(out, w.out[o])
	}

	return out
}

func newWalker() cwdWalker { return cwdWalker{out: map[int]string{}} }

func Test_mergeDir(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "/w", mergeDir("/w", "/w"), "同じなら、そのディレクトリ")
		assert.Empty(t, mergeDir("/w", "/w/a"), "違えば決まらない")
		assert.Empty(t, mergeDir("", ""), "決まらないもの同士は決まらない")
	})
}

func Test_cwdWalker_inner(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		w := newWalker()
		arg := firstStmt(t, "echo $(cd a && x)").Cmd.(*syntax.CallExpr).Args[1]
		w.inner(arg, "/w")
		assert.Equal(t, []string{"/w", "/w/a"}, recorded(w), "コマンド置換の中を読み、中の cd はその中だけに効く")
	})
}

func Test_cwdWalker_branch(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "/w", newWalker().branch(parseBash(t, "u; v").Stmts, "/w"), "ディレクトリを変えない本文はそのまま")
		assert.Empty(t, newWalker().branch(parseBash(t, "cd a").Stmts, "/w"), "ディレクトリを変えうる本文は決まらない")
	})
}

func Test_cwdWalker_stmts(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		w := newWalker()
		ok, fail := w.stmts(parseBash(t, "cd a; x").Stmts, "/w")
		assert.Equal(t, []string{"/w", ""}, recorded(w), "2つ目の文は、前の文の2つの経路を合わせたディレクトリで走る")
		assert.Empty(t, ok)
		assert.Empty(t, fail)
	})
}

func Test_cwdWalker_stmt(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		ok, fail := newWalker().stmt(firstStmt(t, "! cd a"), "/w")
		assert.Equal(t, "/w", ok, "! は成り立ちと失敗を入れ替える")
		assert.Equal(t, "/w/a", fail)
		ok, fail = newWalker().stmt(firstStmt(t, "cd a &"), "/w")
		assert.Equal(t, []string{"/w", "/w"}, []string{ok, fail}, "& の cd は外へ及ばない")
	})
}

func Test_cwdWalker_cmd(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			src      string
			ok, fail string
		}{
			{src: "(cd a)", ok: "/w", fail: "/w"},
			{src: "{ cd a; }", ok: "/w/a", fail: "/w"},
			{src: "for i in 1; do cd a; done", ok: "", fail: ""},
			{src: "while u; do v; done", ok: "/w", fail: "/w"},
			{src: "f() { cd a; }", ok: "/w", fail: "/w"},
			{src: "time cd a", ok: "/w/a", fail: "/w"},
			{src: "[[ -n x ]]", ok: "/w", fail: "/w"},
		}
		for _, tc := range cases {
			t.Run(tc.src, func(t *testing.T) {
				t.Parallel()
				ok, fail := newWalker().cmd(firstStmt(t, tc.src).Cmd, "/w")
				assert.Equal(t, tc.ok, ok)
				assert.Equal(t, tc.fail, fail)
			})
		}
	})
}

func Test_cwdWalker_callExpr(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		w := newWalker()
		ok, fail := w.callExpr(firstStmt(t, "cd a").Cmd.(*syntax.CallExpr), "/w")
		assert.Equal(t, "/w/a", ok, "cd の成り立った経路は移った先")
		assert.Equal(t, "/w", fail)
		assert.Equal(t, []string{"/w"}, recorded(w), "最初の語の位置に走るディレクトリを記録する")

		w = newWalker()
		ok, fail = w.callExpr(firstStmt(t, "A=1").Cmd.(*syntax.CallExpr), "/w")
		assert.Equal(t, []string{"/w", "/w"}, []string{ok, fail})
		assert.Empty(t, w.out, "語の無い代入だけの文は起動を記録しない")
	})
}

func Test_cwdWalker_binary(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		ok, fail := newWalker().binary(firstStmt(t, "cd a && x").Cmd.(*syntax.BinaryCmd), "/w")
		assert.Equal(t, "/w/a", ok, "&& の右は左が成り立った経路で走る")
		assert.Empty(t, fail, "左の失敗と右の失敗は違うので決まらない")
		ok, fail = newWalker().binary(firstStmt(t, "cd a || x").Cmd.(*syntax.BinaryCmd), "/w")
		assert.Empty(t, ok)
		assert.Equal(t, "/w", fail, "|| の右は左が失敗した経路で走る")
		ok, fail = newWalker().binary(firstStmt(t, "cd a | x").Cmd.(*syntax.BinaryCmd), "/w")
		assert.Equal(t, []string{"/w", "/w"}, []string{ok, fail}, "パイプの両辺の cd は外へ及ばない")
	})
}

func Test_cwdWalker_ifClause(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "/w", newWalker().ifClause(firstStmt(t, "if t; then u; else v; fi").Cmd.(*syntax.IfClause), "/w"))
		assert.Empty(t, newWalker().ifClause(firstStmt(t, "if t; then cd a; fi").Cmd.(*syntax.IfClause), "/w"), "本文の cd")
		assert.Empty(t, newWalker().ifClause(firstStmt(t, "if t; then u; else cd a; fi").Cmd.(*syntax.IfClause), "/w"), "else の cd")
	})

	t.Run("then は条件が成り立った経路、else は失敗した経路で走る", func(t *testing.T) {
		t.Parallel()
		w := newWalker()
		w.stmts(parseBash(t, "if cd a; then x; else y; fi; z").Stmts, "/w")
		assert.Equal(t, []string{"/w", "/w/a", "/w", ""}, recorded(w), "cd・x・y・z の順")
	})
}

func Test_cwdWalker_caseClause(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "/w", newWalker().caseClause(firstStmt(t, "case x in y) u;; esac").Cmd.(*syntax.CaseClause), "/w"))
		assert.Empty(t, newWalker().caseClause(firstStmt(t, "case x in y) cd a;; esac").Cmd.(*syntax.CaseClause), "/w"))
		assert.Empty(t, newWalker().caseClause(firstStmt(t, "case x in x) u ;& y) v ;; esac").Cmd.(*syntax.CaseClause), "/w"), ";& で続く節へ進めば決まらない")
	})
}

// parsedCall は、src の最初の起動を返します。
func parsedCall(t *testing.T, src string) shcall.Call {
	t.Helper()
	calls, err := shcall.Parse(src, syntax.LangBash)
	require.NoError(t, err)
	require.NotEmpty(t, calls)

	return calls[0]
}

func Test_callWords(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		c := parsedCall(t, `x "$PWD/a" b "$Y"`)
		got := callWords(c, "/w")
		assert.Equal(t, word{text: "/w/a", prefix: "/w/a", literal: true, single: true}, got[1], "$PWD を走るディレクトリで解く")
		assert.Equal(t, word{text: "b", prefix: "b", literal: true, single: true}, got[2])
		assert.False(t, got[3].literal, "字面で決まらない語はそのまま")
		assert.True(t, got[3].single, "引用された展開は1語に留まる")

		got = callWords(c, "")
		assert.Equal(t, word{prefix: "", single: true}, got[1], "走るディレクトリが決まらなければ $PWD の語は字面で決まらない")
	})
}

func Test_resolvePWD(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		c := parsedCall(t, `x a/b "pre$PWD"`)
		w := word{text: "a/b", prefix: "a/b", literal: true, single: true}
		assert.Equal(t, w, resolvePWD(w, c.Nodes[1], "/w"), "$PWD を参照しない語はそのまま")
		assert.Equal(t, word{text: "pre/w", prefix: "pre/w", literal: true, single: true}, resolvePWD(word{literal: true, single: true}, c.Nodes[2], "/w"))
		assert.Equal(t, word{prefix: "pre", single: true}, resolvePWD(word{literal: true}, c.Nodes[2], ""), "接頭辞は $PWD より前の字面")
	})
}

func Test_guard_rtkCall(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		_, g := sGuard(t)
		assert.Equal(t, "git.push.force", g.rtkCall(ws("git push --force"), nil, g.cwd, 0).ID, "rtk の行と剥がした中身の強い方")
		assert.Equal(t, agentrules.None, g.rtkCall(ws("bypass ls"), nil, g.cwd, 0).Verdict, "後ろを起動する下位コマンドは中身で判定する")
		assert.Equal(t, agentrules.Deny, g.rtkCall(ws("bypass git rebase main"), nil, g.cwd, 0).Verdict, "包んだ中身の deny は残る")
		assert.Equal(t, agentrules.None, g.rtkCall(ws("git status"), nil, g.cwd, 0).Verdict, "allow の形は guard では当てない")
		for _, in := range []string{
			"summary terraform apply",
			"summary git push --force origin main",
			`err --shell sh "terraform apply"`,
			"test --skip-env terraform destroy",
			"bypass --skip-env make ci-apply-dev-workload",
			`run -c "aws secretsmanager get-secret-value --secret-id x"`,
			`npx -c "terraform apply"`,
			`err "git rebase main"`,
			"-v bypass terraform apply",
			"--skip-env git push --force origin x",
			"-vv bypass git rebase main",
			"--verbose run terraform apply",
			`run --command="terraform apply"`,
			`run -c "terraform apply" --shell sh`,
			`run -c "git push --force" --skip-env`,
			`npx --package foo -c "terraform apply"`,
			`npx --call "terraform apply"`,
			"run git push --force origin main -c x",
			"run terraform apply -c x",
		} {
			assert.Equal(t, agentrules.Deny, g.rtkCall(shellWords(t, in), nil, g.cwd, 0).Verdict, "rtk の option と shell の文字列を剥がした中身の deny: %s", in)
		}
		assert.Equal(t, agentrules.None, g.rtkCall(shellWords(t, `run -c "$X"`), nil, g.cwd, 0).Verdict, "shell の文字列が字面で決まらなければ判定しない")
		assert.Equal(t, agentrules.Ask, g.rtkCall(shellWords(t, "-v init -g"), nil, g.cwd, 0).Verdict, "global option の後ろの rtk init も ask")
		assert.Equal(t, agentrules.Ask, g.rtkCall(shellWords(t, "--skip-env init -g"), nil, g.cwd, 0).Verdict)
		assert.Equal(t, agentrules.None, g.rtkCall(shellWords(t, "run -c"), nil, g.cwd, 0).Verdict, "-c の値が無ければ判定する中身が無い")
	})
}

func Test_miseExec(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		got, ok := miseExec(ws("exec go@1 -- terraform apply"))
		require.True(t, ok)
		assert.Equal(t, ws("terraform apply"), got)
		got, ok = miseExec(ws("x -- make lint"))
		require.True(t, ok)
		assert.Equal(t, ws("make lint"), got)
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		for _, in := range []string{"ls", "exec go@1", "run -- x", "-- exec x", "$X -- y"} {
			_, ok := miseExec(ws(in))
			assert.False(t, ok, in)
		}
		_, ok := miseExec(nil)
		assert.False(t, ok, "語が無い")
	})
}

func Test_envValuedOption(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			in   string
			want string
		}{
			{in: "-C d x", want: "/w/d"},
			{in: "--chdir /abs x", want: "/abs"},
			{in: "-u NAME x", want: "/w"},
			{in: "-C", want: "/w"},
		}
		for _, tc := range cases {
			got, ok := envValuedOption(ws(tc.in), 0, "/w")
			assert.True(t, ok, tc.in)
			assert.Equal(t, tc.want, got, tc.in)
		}
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		_, ok := envValuedOption(ws("-C $D x"), 0, "/w")
		assert.False(t, ok, "-C の値が字面で決まらない")
	})
}

func Test_envAssignWord(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		name, w, ok := envAssignWord(word{text: "FOO=a=b", prefix: "FOO=a=b", literal: true})
		assert.True(t, ok)
		assert.Equal(t, "FOO", name)
		assert.Equal(t, word{text: "a=b", literal: true}, w, "値は最初の = の後ろ")
		name, w, ok = envAssignWord(word{prefix: "BAR=x", literal: false})
		assert.True(t, ok)
		assert.Equal(t, "BAR", name)
		assert.Equal(t, word{text: "x", literal: false}, w, "字面で決まらない値の代入")
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		for _, w := range []word{{text: "x", prefix: "x", literal: true}, {text: "-u=1", prefix: "-u=1", literal: true}, {prefix: "1A=", literal: false}} {
			_, _, ok := envAssignWord(w)
			assert.False(t, ok, w.prefix)
		}
	})
}

func Test_envOpaque(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		assert.True(t, envOpaque(word{text: "-S", literal: true}, false))
		assert.True(t, envOpaque(word{text: "--split-string=a b", literal: true}, false))
		assert.True(t, envOpaque(word{literal: false}, false), "代入でない字面で決まらない語")
		assert.False(t, envOpaque(word{literal: false}, true), "字面で決まらない値の代入")
		assert.False(t, envOpaque(word{text: "make", literal: true}, false))
	})
}

func Test_makeOption(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			in   string
			dir  string
			skip int
		}{
			{in: "-C sub x", dir: "/w/sub", skip: 1},
			{in: "--directory=/abs", dir: "/abs", skip: 0},
			{in: "-Csub", dir: "/w/sub", skip: 0},
			{in: "-I inc", dir: "/w", skip: 1},
			{in: "-j 4", dir: "/w", skip: 1},
			{in: "-j lint", dir: "/w", skip: 0},
			{in: "-s", dir: "/w", skip: 0},
		}
		for _, tc := range cases {
			dir, skip, err := makeOption(ws(tc.in), 0, "/w")
			require.NoError(t, err, tc.in)
			assert.Equal(t, tc.dir, dir, tc.in)
			assert.Equal(t, tc.skip, skip, tc.in)
		}
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		for _, in := range []string{"-C $D", "-C", "-f other.mk", "--eval=x", "-sf x"} {
			_, _, err := makeOption(ws(in), 0, "/w")
			require.ErrorIs(t, err, errMakeUnknown, in)
		}
	})
}

func Test_otherMakefile(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		for _, in := range []string{"-f", "--file", "--makefile", "--file=x", "--makefile=x", "--eval=x", "-E", "-sf", "-kE"} {
			assert.True(t, otherMakefile(in), in)
		}
		for _, in := range []string{"-s", "-k", "--keep-going", "-j", "--directory=x"} {
			assert.False(t, otherMakefile(in), in)
		}
	})
}

func Test_treeVerdicts(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		root := buildSomeTrees(t, map[string]bool{"S": true})
		info, verdicts, ok := treeVerdicts(root + "/S")
		require.True(t, ok)
		assert.Equal(t, "ai-", info.Prefix)
		assert.Equal(t, agentrules.Deny, verdicts["ci-apply-dev-workload"].Claude)
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		root := buildSomeTrees(t, map[string]bool{"B": true, "E": true})
		for _, tree := range []string{"B", "E"} {
			_, _, ok := treeVerdicts(root + "/" + tree)
			assert.False(t, ok, tree)
		}
	})
}

func Test_goalDecision(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		one := map[string]word{"IDS": {text: "1", literal: true}}
		zero := map[string]word{"IDS": {text: "0", literal: true}}
		assert.Equal(t, decMakeDeny, goalDecision(agentrules.MakeVerdict{Claude: agentrules.Deny}, nil))
		assert.Equal(t, decMakeAsk, goalDecision(agentrules.MakeVerdict{Claude: agentrules.Ask, Unmask: []string{"IDS"}}, zero))
		assert.Equal(t, decMakeUnmask, goalDecision(agentrules.MakeVerdict{Claude: agentrules.Ask, Unmask: []string{"IDS"}}, one))
		assert.Equal(t, decMakeUnmask, goalDecision(agentrules.MakeVerdict{Claude: agentrules.None, Unmask: []string{"IDS"}}, one), "規則なしでも伏せの解除は deny")
		assert.Equal(t, none, goalDecision(agentrules.MakeVerdict{}, one))
	})
}

// shellWords は、`rtk <in>` を shell として読み、rtk の後ろの語を返します（引用を解く）。
func shellWords(t *testing.T, in string) []word {
	t.Helper()
	calls, _, ok := parseShell("rtk " + in)
	require.True(t, ok)
	require.Len(t, calls, 1)

	return callWords(calls[0], "")[1:]
}

func Test_rtkInner(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		inner, script := rtkInner(shellWords(t, "--skip-env --shell sh terraform apply"))
		assert.Empty(t, script)
		require.Len(t, inner, 2, "rtk の option と --shell の値を剥がす")
		assert.Equal(t, "terraform", inner[0].text)
		_, script = rtkInner(shellWords(t, `-c "git rebase main"`))
		assert.Equal(t, "git rebase main", script, "-c の後ろの空白を含む1語は shell の文字列")
		inner, script = rtkInner(shellWords(t, "-c"))
		assert.Empty(t, inner)
		assert.Empty(t, script, "option の後ろに何も無ければ起動するものが無い")
	})
}

func Test_rtkRest(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		_, script := rtkRest(shellWords(t, `"terraform apply"`))
		assert.Equal(t, "terraform apply", script)
		inner, script := rtkRest(shellWords(t, "terraform apply"))
		assert.Empty(t, script)
		assert.Len(t, inner, 2, "複数の語はコマンドの語のまま")
		_, script = rtkRest(shellWords(t, `'terraform${IFS}apply'`))
		assert.Equal(t, "terraform${IFS}apply", script, "空白の無い字面の1語も shell の文字列（rtk は1語を sh -c で走らせる）")
		inner, script = rtkRest(shellWords(t, `"$X"`))
		assert.Empty(t, script, "字面で決まらない1語は文字列として読まない")
		assert.Len(t, inner, 1)
	})
}

func Test_rtkGlobals(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		got := rtkGlobals(shellWords(t, "-v --skip-env --verbose bypass ls"))
		require.Len(t, got, 2)
		assert.Equal(t, "bypass", got[0].text)
		assert.Len(t, rtkGlobals(shellWords(t, "git status")), 2, "option が無ければそのまま")
		assert.Len(t, rtkGlobals(shellWords(t, `"$X" -v`)), 2, "字面で決まらない語の後ろは剥がさない")
	})
}

func Test_rtkScript(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for in, want := range map[string]string{
			`-c "a b"`:              "a b",
			`--command "a b"`:       "a b",
			`--command="a b"`:       "a b",
			`--call "a b"`:          "a b",
			`--call="a b"`:          "a b",
			`--shell sh -c "a b"`:   "a b",
			`-c "a b" --shell sh`:   "a b",
			`--package foo -c "ab"`: "ab",
		} {
			got, found := rtkScript(shellWords(t, in))
			require.True(t, found, in)
			assert.Equal(t, want, got.text, in)
			assert.True(t, got.literal, in)
		}
		got, found := rtkScript(shellWords(t, `-c "$X"`))
		assert.True(t, found)
		assert.False(t, got.literal, "字面で決まらない値は literal でない")
		got, found = rtkScript(shellWords(t, "-c"))
		assert.True(t, found)
		assert.Empty(t, got.text, "値が無ければ空の文字列")
		_, found = rtkScript(shellWords(t, "terraform apply"))
		assert.False(t, found)
	})
}
