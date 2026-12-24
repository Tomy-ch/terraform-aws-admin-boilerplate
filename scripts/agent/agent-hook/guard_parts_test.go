package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"mvdan.cc/sh/v3/syntax"

	"scripts/lib/agentrules"
	"scripts/lib/testenv"
)

// ws は、空白で分けた語の並び。`$` で始まる語は字面で決まらない語にし、prefix は `$` の前まで。
func ws(s string) []word {
	var out []word
	for _, f := range strings.Fields(s) {
		if i := strings.IndexByte(f, '$'); i >= 0 {
			out = append(out, word{text: "", prefix: f[:i], literal: false})

			continue
		}
		out = append(out, word{text: f, prefix: f, literal: true})
	}

	return out
}

// sGuard は、テスト用の木の親と、木 S に居る guard を返します。
func sGuard(t *testing.T) (string, guard) {
	t.Helper()
	root := buildTrees(t)
	cwd := filepath.Join(root, "S")

	return root, treeGuard(root, cwd)
}

func Test_parseShell(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("bash として読む", func(t *testing.T) {
			t.Parallel()
			calls, file, ok := parseShell("a && b")
			assert.True(t, ok)
			assert.Len(t, calls, 2)
			assert.Len(t, file.Stmts, 1)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("bash でも zsh でも読めなければ ok が false", func(t *testing.T) {
			t.Parallel()
			_, _, ok := parseShell(`echo "`)
			assert.False(t, ok)
		})
	})
}

func Test_mentionsTool(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := map[string]bool{
			`terraform apply "`: true,
			`x; make y "`:       true,
			`/usr/bin/git x`:    true,
			`gitk "`:            false,
			`echo "x`:           false,
			`my-make "`:         false,
		}
		for cmd, want := range cases {
			t.Run(cmd, func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, want, mentionsTool(cmd))
			})
		}
	})
}

func Test_guard_calls(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("起動のうち強い方を返し、前置きの代入を make へ渡す", func(t *testing.T) {
			t.Parallel()
			_, g := sGuard(t)
			src := "terraform state list; IDS=1 make setup-organization-baseline-member-accounts-check"
			calls, file, ok := parseShell(src)
			require.True(t, ok)
			assert.Equal(t, decMakeUnmask, g.calls(calls, cwdMap(file, g.cwd), 0))
		})

		t.Run("hook の期限を過ぎれば、集めた判定で止め、残りの起動は判定しない", func(t *testing.T) {
			t.Parallel()
			_, g := sGuard(t)
			n := 0
			g.expired = func() bool { n++; return n > 1 }
			calls, file, ok := parseShell("git rebase x; ls")
			require.True(t, ok)
			assert.Equal(t, agentrules.Deny, g.calls(calls, cwdMap(file, g.cwd), 0).Verdict)
			n = 0
			calls, file, ok = parseShell("ls; git rebase x")
			require.True(t, ok)
			assert.Equal(t, none, g.calls(calls, cwdMap(file, g.cwd), 0))
		})

		t.Run("cwd が決まらなくても、二重引用の $PWD の語は1語のまま（値だけが決まらない）", func(t *testing.T) {
			t.Parallel()
			_, g := sGuard(t)
			calls, file, ok := parseShell(`cd "$X"; terraform init -backend-config="$PWD/config"`)
			require.True(t, ok)
			assert.Equal(t, agentrules.None, g.calls(calls, cwdMap(file, g.cwd), 0).Verdict)
		})

		t.Run("$PWD は起動の走るディレクトリで解き、決まらなければ字面で決まらない語にする", func(t *testing.T) {
			t.Parallel()
			root, g := sGuard(t)
			calls, file, ok := parseShell(`make -C "$PWD/../T" lint; cd "$X"; make -C "$PWD" setup-branch-protection-apply`)
			require.True(t, ok)
			dirs := cwdMap(file, g.cwd)
			assert.Equal(t, decMakeAsk, g.calls(calls[:1], dirs, 0))
			assert.Equal(t, none, g.calls(calls[2:], dirs, 0), "走るディレクトリが決まらなければ、どの木でも ask の名前も判定しない")
			_ = root
		})

		t.Run("$PWD は `$PWD` の字のまま読まず、走るディレクトリに置き換える（job-tools-lint の WordLiteral と違う）", func(t *testing.T) {
			t.Parallel()
			_, g := sGuard(t)
			calls, file, ok := parseShell(`make -C "$PWD" setup-branch-protection-apply`)
			require.True(t, ok)
			// 字のまま読めば -C の先は木 S の下の「$PWD」で、宣言を読めない木になり、判定しない。
			assert.Equal(t, decMakeAsk, g.calls(calls, cwdMap(file, g.cwd), 0))
		})
	})
}

func Test_guard_call(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name string
			in   string
			want agentrules.Verdict
		}{
			{name: "command の後ろ", in: "command terraform apply", want: agentrules.Deny},
			{name: "command -v は問い合わせ", in: "command -v terraform", want: agentrules.None},
			{name: "timeout の期間の後ろ", in: "timeout -s KILL 10 git rebase", want: agentrules.Deny},
			{name: "sudo の option の後ろ", in: "sudo -u x terraform destroy", want: agentrules.Deny},
			{name: "xargs の option の後ろ", in: "xargs -n 1 terraform apply", want: agentrules.Deny},
			{name: "rtk の中身", in: "rtk git push --force", want: agentrules.Deny},
			{name: "rtk run の中身", in: "rtk run terraform apply", want: agentrules.Deny},
			{name: "rtk の下位コマンドは規則なし", in: "rtk summary", want: agentrules.None},
			{name: "rtk の形の外は中身で判定する", in: "rtk git push origin x", want: agentrules.None},
			{name: "rtk で包んだ deny は中身で deny", in: "rtk git push --force origin x", want: agentrules.Deny},
			{name: "mise exec の -- の後ろ", in: "mise exec go@1 -- terraform apply", want: agentrules.Deny},
			{name: "mise の -- の無い起動は表で判定", in: "mise ls", want: agentrules.None},
			{name: "絶対パスは basename で見る", in: "/opt/bin/git rebase main", want: agentrules.Deny},
			{name: "道具が字面で決まらない", in: "$T apply", want: agentrules.None},
			{name: "表に無い道具", in: "ls -la", want: agentrules.None},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				_, g := sGuard(t)
				assert.Equal(t, tc.want, g.call(ws(tc.in), nil, g.cwd, 0).Verdict)
			})
		}

		t.Run("入れ子が上限を超えれば、中身が deny でも規則なし", func(t *testing.T) {
			t.Parallel()
			_, g := sGuard(t)
			assert.Equal(t, none, g.call(ws("git rebase main"), nil, g.cwd, maxDepth+1))
		})

		t.Run("上限ちょうどの深さは中身を判定する", func(t *testing.T) {
			t.Parallel()
			_, g := sGuard(t)
			assert.Equal(t, agentrules.Deny, g.call(ws("git rebase main"), nil, g.cwd, maxDepth).Verdict)
		})
	})
}

func Test_guard_judge(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("git は -C の先の木の保護ブランチで判定する", func(t *testing.T) {
			t.Parallel()
			root, g := sGuard(t)
			require.NoError(t, os.MkdirAll(filepath.Join(root, "T", ".github", "settings"), 0o750))
			require.NoError(t, os.WriteFile(filepath.Join(root, "T", ".github", "settings", "branches.json"),
				[]byte(`{"deploy":[{"branch":"main","env":"prd","from":["release/"],"release_base":true}],"lines":{"release":"release/","hotfix":"hotfix/"},"line_version":"v<major>.<minor>.<patch>","revert":"revert/"}`), 0o600))
			assert.Equal(t, agentrules.Deny, g.judge("git", ws("-C ../T push origin main"), g.cwd).Verdict)
			assert.Equal(t, agentrules.None, g.judge("git", ws("push origin main"), g.cwd).Verdict)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("木の branches.json が読めなければ、宣言を要る行だけが規則なしで、ほかの行はそのまま", func(t *testing.T) {
			t.Parallel()
			root, g := sGuard(t)
			require.NoError(t, os.WriteFile(filepath.Join(root, "S", ".github", "settings", "branches.json"), []byte("{"), 0o600))
			assert.Equal(t, agentrules.None, g.judge("gh", ws("pr view"), g.cwd).Verdict)
			assert.Equal(t, agentrules.None, g.judge("git", ws("push origin main"), g.cwd).Verdict)
			assert.Equal(t, agentrules.Deny, g.judge("git", ws("push -f origin x"), g.cwd).Verdict)
		})

		t.Run("走るディレクトリが決まらなければ、S の保護ブランチの宣言で照らす", func(t *testing.T) {
			t.Parallel()
			_, g := sGuard(t)
			assert.Equal(t, agentrules.None, g.judge("git", ws("push origin x"), "").Verdict)
			assert.Equal(t, agentrules.Deny, g.judge("git", ws("push origin production"), "").Verdict, "保護ブランチは S の宣言で照らす")
			assert.Equal(t, agentrules.Deny, g.judge("git", ws("rebase main"), "").Verdict)
		})
	})
}

func Test_gitDir(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			in, want string
		}{
			{in: "-C a -C b status", want: "/w/a/b"},
			{in: "-C /abs status", want: "/abs"},
			{in: "status", want: "/w"},
			{in: "-C $D status", want: "/w"},
		}
		for _, tc := range cases {
			t.Run(tc.in, func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, tc.want, gitDir(ws(tc.in), "/w"))
			})
		}
	})
}

func Test_guard_branches(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("ディレクトリが決まらなければ、S の宣言で照らす", func(t *testing.T) {
			t.Parallel()
			_, g := sGuard(t)
			b, ok := g.branches("")
			require.True(t, ok)
			want, ok := g.branches(g.cwd)
			require.True(t, ok)
			assert.Equal(t, want, b)
			assert.NotEmpty(t, b.Deploy)
		})

		t.Run("作業ディレクトリが起動元と別の木でも、ディレクトリが決まらなければ起動元の宣言で照らす", func(t *testing.T) {
			t.Parallel()
			root := buildTrees(t)
			g := treeGuard(root, filepath.Join(root, "T"))
			b, ok := g.branches("")
			require.True(t, ok)
			project, ok := g.branches(filepath.Join(root, "S"))
			require.True(t, ok)
			work, ok := g.branches(g.cwd)
			require.True(t, ok)
			require.NotEqual(t, project.DeployNames(), work.DeployNames())
			assert.Equal(t, project, b)
		})

		t.Run("木に無ければ S のものを使い、S にも無ければ空", func(t *testing.T) {
			t.Parallel()
			root, g := sGuard(t)
			b, ok := g.branches(filepath.Join(root, "E"))
			assert.True(t, ok)
			assert.NotEmpty(t, b.DeployNames())
			require.NoError(t, os.Remove(filepath.Join(root, "S", ".github", "settings", "branches.json")))
			b, ok = g.branches(filepath.Join(root, "E"))
			assert.True(t, ok)
			assert.Empty(t, b.DeployNames())
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("木が宣言を持てば、読めなくても S へ戻らない", func(t *testing.T) {
			t.Parallel()
			root, g := sGuard(t)
			decl := filepath.Join(root, "T", ".github", "settings", "branches.json")
			require.NoError(t, os.Remove(decl))
			require.NoError(t, os.MkdirAll(decl, 0o750))
			_, ok := g.branches(filepath.Join(root, "T"))
			assert.False(t, ok)
		})

		t.Run("在るかを確かめられなければ ok が false", func(t *testing.T) {
			t.Parallel()
			testenv.RequireNonRoot(t, "特権実行では読めないディレクトリも読めるため検証できない")
			root, g := sGuard(t)
			gh := filepath.Join(root, "T", ".github")
			require.NoError(t, os.MkdirAll(gh, 0o750))
			require.NoError(t, os.Chmod(gh, 0o000))
			t.Cleanup(func() { _ = os.Chmod(gh, 0o750) })
			_, ok := g.branches(filepath.Join(root, "T"))
			assert.False(t, ok)
		})

		t.Run("木の問い合わせが期限などで失敗すれば、S へ戻らず ok が false", func(t *testing.T) {
			t.Parallel()
			root, g := sGuard(t)
			g.toplevel = func(string) (string, error) { return "", errLookup }
			_, ok := g.branches(filepath.Join(root, "T"))
			assert.False(t, ok)
		})

		t.Run("cwd の木の問い合わせが失敗していれば ok が false", func(t *testing.T) {
			t.Parallel()
			_, g := sGuard(t)
			g.tree, g.treeErr = "", errLookup
			_, ok := g.branches(g.cwd)
			assert.False(t, ok)
		})

		t.Run("在るが読めなければ ok が false", func(t *testing.T) {
			t.Parallel()
			root, g := sGuard(t)
			require.NoError(t, os.WriteFile(filepath.Join(root, "S", ".github", "settings", "branches.json"), []byte(`{}`), 0o600))
			_, ok := g.branches(g.cwd)
			assert.False(t, ok)
		})
	})
}

func Test_toArgs(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("語と字面かを写す", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, []agentrules.Arg{{Text: "a", Literal: true, Prefix: "a", Single: true}, {Prefix: "-x="}}, toArgs(ws("a -x=$B")))
		})
	})
}

func Test_joinDir(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("相対は cwd から、絶対はそのまま", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, "/w/T", joinDir("/w/S", "../T"))
			assert.Equal(t, "/x", joinDir("/w", "/x/"))
			assert.Equal(t, "/x", joinDir("", "/x"))
			assert.Empty(t, joinDir("", "x"))
		})
	})
}

func Test_guard_env(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name string
			in   string
			want agentrules.Decision
		}{
			{name: "代入を後ろの make へ渡す", in: "RAW=1 make ci-trail", want: decMakeUnmask},
			{name: "-u の値を飛ばす", in: "-u X terraform apply", want: agentrules.Decision{Verdict: agentrules.Deny}},
			{name: "-C で走るディレクトリを変える", in: "-C ../T make lint", want: decMakeAsk},
			{name: "-S の後ろの deny も判定しない", in: "-S terraform apply", want: none},
			{name: "字面で決まらない語の後ろの deny も判定しない", in: "$X terraform apply", want: none},
			{name: "字面で決まらない値の代入は代入として読む", in: "RAW=$X make ci-trail", want: decMakeUnmask},
			{name: "コマンドが無ければ当てない", in: "A=1", want: none},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				_, g := sGuard(t)
				got := g.env(ws(tc.in), nil, g.cwd, 0)
				if tc.want.ID == "" {
					assert.Equal(t, tc.want.Verdict, got.Verdict)
				} else {
					assert.Equal(t, tc.want, got)
				}
			})
		}
	})
}

func Test_skipWrapper(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			tool, in, want string
			ok             bool
		}{
			{tool: "nohup", in: "git push", want: "git push", ok: true},
			{tool: "nice", in: "-n 5 git push", want: "git push", ok: true},
			{tool: "timeout", in: "--foreground 5 git push", want: "git push", ok: true},
			{tool: "xargs", in: "-I {} git push {}", want: "git push {}", ok: true},
			{tool: "command", in: "-- git push", want: "git push", ok: true},
			{tool: "command", in: "-v git", want: "", ok: false},
			{tool: "sudo", in: "-u", want: "", ok: true},
		}
		for _, tc := range cases {
			t.Run(tc.tool+" "+tc.in, func(t *testing.T) {
				t.Parallel()
				rest, ok := skipWrapper(tc.tool, ws(tc.in))
				assert.Equal(t, tc.ok, ok)
				var texts []string
				for _, w := range rest {
					texts = append(texts, w.text)
				}
				assert.Equal(t, tc.want, strings.Join(texts, " "))
			})
		}
	})
}

func Test_guard_shellC(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		mk := func(args ...word) []word { return args }
		lit := func(s string) word { return word{text: s, prefix: s, literal: true} }
		cases := []struct {
			name string
			args []word
			want agentrules.Verdict
		}{
			{name: "-c の中を判定する", args: mk(lit("-c"), lit("git rebase")), want: agentrules.Deny},
			{name: "まとめた -lc の中を判定する", args: mk(lit("-lc"), lit("terraform apply")), want: agentrules.Deny},
			{name: "-c の中の読めないコマンド", args: mk(lit("-c"), lit(`terraform "`)), want: agentrules.Deny},
			{name: "-c の中の読めない、道具の無いコマンド", args: mk(lit("-c"), lit(`echo "`)), want: agentrules.None},
			{name: "-c の中が字面で決まらなければ規則なし", args: mk(lit("-c"), word{literal: false}), want: agentrules.None},
			{name: "スクリプトの起動は読まない", args: mk(lit("x.sh")), want: agentrules.None},
			{name: "-c の後ろが無い", args: mk(lit("-c")), want: agentrules.None},
			{name: "長い option で止める", args: mk(lit("--norc"), lit("-c"), lit("git rebase")), want: agentrules.None},
			{name: "-e の後ろの -c", args: mk(lit("-e"), lit("-c"), lit("git rebase")), want: agentrules.Deny},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				_, g := sGuard(t)
				assert.Equal(t, tc.want, g.shellC(tc.args, g.cwd, 0).Verdict)
			})
		}
	})
}

func Test_makeArgs(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("ディレクトリ・代入・ゴールに分け、値を取る option を飛ばす", func(t *testing.T) {
			t.Parallel()
			dir, vars, goals, err := makeArgs(ws("-s -C a -j 4 -I inc A=1 B:=2 ./x .//y RAW=$X --directory=b -Cc z"), map[string]word{"P": {text: "p", literal: true}}, "/w")
			require.NoError(t, err)
			assert.Equal(t, "/w/a/b/c", dir)
			assert.Equal(t, []string{"x", "y", "z"}, goals)
			assert.Equal(t, word{text: "1", literal: true}, vars["A"])
			assert.Equal(t, word{text: "2", literal: true}, vars["B"])
			assert.False(t, vars["RAW"].literal)
			assert.Equal(t, "p", vars["P"].text)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for _, in := range []string{"-f x.mk lint", "--file=x lint", "-sf x lint", "$G", "-C $D lint", "-C", "--eval=x lint", "-E x lint"} {
			t.Run(in+" は errMakeUnknown", func(t *testing.T) {
				t.Parallel()
				_, _, _, err := makeArgs(ws(in), nil, "/w")
				require.ErrorIs(t, err, errMakeUnknown)
			})
		}
	})
}

func Test_isDigits(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("空でない数字の並びだけ", func(t *testing.T) {
			t.Parallel()
			assert.True(t, isDigits("42"))
			assert.False(t, isDigits(""))
			assert.False(t, isDigits("4x"))
		})
	})
}

func Test_normalizeGoal(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for in, want := range map[string]string{"./x": "x", ".//./x": "x", "x/y": "x/y", ".x": ".x"} {
			t.Run(in, func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, want, normalizeGoal(in))
			})
		}
	})
}

func Test_guard_makeCall(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name string
			in   string
			want agentrules.Decision
		}{
			{name: "deny の target", in: "ci-apply-dev-workload", want: decMakeDeny},
			{name: "ask の target", in: "setup-branch-protection-apply", want: decMakeAsk},
			{name: "静かな入口の規則なしの target", in: "ai-ci-trail", want: none},
			{name: "伏せを外す代入", in: "ci-trail RAW=1", want: decMakeUnmask},
			{name: "伏せを外さない値", in: "ci-trail RAW=0", want: none},
			{name: "ゴールのうち強い方", in: "lint ci-trail setup-branch-protection-apply", want: decMakeAsk},
			{name: "ゴールのうち強い方（deny）", in: "setup-branch-protection-apply ci-apply-dev-workload", want: decMakeDeny},
			{name: "ask と伏せを外す代入なら伏せを外す deny", in: "setup-branch-protection-apply ci-trail RAW=1", want: decMakeUnmask},
			{name: "宣言に無いゴール", in: "no-such", want: none},
			{name: "ゴールが無ければ当てない", in: "-s", want: none},
			{name: "別の Makefile は ask の名前も判定しない", in: "-f x setup-branch-protection-apply", want: none},
			{name: "Makefile の無い木は ask の名前も判定しない", in: "-C ../E setup-branch-protection-apply", want: none},
			{name: "宣言の読めない木は ask の名前も判定しない", in: "-C ../B setup-branch-protection-apply", want: none},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				_, g := sGuard(t)
				assert.Equal(t, tc.want, g.makeCall(ws(tc.in), nil, g.cwd))
			})
		}

		t.Run("include の読めない木は ask の名前も判定しない", func(t *testing.T) {
			t.Parallel()
			root, g := sGuard(t)
			require.NoError(t, os.WriteFile(filepath.Join(root, "E", "Makefile"), []byte("include missing.mk\n"), 0o600))
			assert.Equal(t, none, g.makeCall(ws("-C ../E setup-branch-protection-apply"), nil, g.cwd))
		})

		t.Run("静かな入口の無い木は ask の名前も判定しない", func(t *testing.T) {
			t.Parallel()
			root, g := sGuard(t)
			require.NoError(t, os.WriteFile(filepath.Join(root, "E", "Makefile"), []byte(".PHONY: setup-branch-protection-apply ## 書く\n"), 0o600))
			assert.Equal(t, none, g.makeCall(ws("-C ../E setup-branch-protection-apply"), nil, g.cwd))
		})
	})
}

func Test_unmasks(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			w    word
			want bool
		}{
			{w: word{text: "1", literal: true}, want: true},
			{w: word{text: "0 1", literal: true}, want: true},
			{w: word{text: "0", literal: true}, want: false},
			{w: word{text: "", literal: true}, want: false},
			{w: word{text: "11", literal: true}, want: false},
			{w: word{literal: false}, want: true},
		}
		for _, tc := range cases {
			t.Run(tc.w.text, func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, tc.want, unmasks(tc.w))
			})
		}
	})
}

func Test_guard_script(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("読めれば起動ごとに走るディレクトリで判定し、読めなければ道具の名前を見る", func(t *testing.T) {
			t.Parallel()
			_, g := sGuard(t)
			assert.Equal(t, decMakeAsk, g.script("cd ../T && make lint", g.cwd, 0))
			assert.Equal(t, decUnparsable, g.script(`make x "`, g.cwd, 0))
			assert.Equal(t, none, g.script(`echo "`, g.cwd, 0))
		})
	})
}

func Test_cwdMap(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name string
			src  string
			want []string
		}{
			{name: "&& の右は cd の成り立った先で走り、次の文では cd の失敗の経路と合わさって決まらない", src: "cd a && x; y", want: []string{"/w", "/w/a", ""}},
			{name: "|| の右は cd の失敗の経路（元のディレクトリ）で走る", src: "cd a || x; y", want: []string{"/w", "/w", ""}},
			{name: "|| の右の cd は左が成り立てば走らず、次の文で合わさって決まらない", src: "true || cd a; y", want: []string{"/w", "/w", ""}},
			{name: "|| の右の cd と左の成り立ちは、続く && の右で合わさって決まらない", src: "x || cd a && y; z", want: []string{"/w", "/w", "", ""}},
			{name: "cd しない && は元のまま", src: "x && y; z", want: []string{"/w", "/w", "/w"}},
			{name: "! は成り立ちと失敗を入れ替える", src: "! cd a || x", want: []string{"/w", "/w/a"}},
			{name: "subshell の中の cd は外へ及ばない", src: "(cd a && x); y", want: []string{"/w", "/w/a", "/w"}},
			{name: "パイプの片側の cd は及ばない", src: "cd a | x; y", want: []string{"/w", "/w", "/w"}},
			{name: "& の cd は及ばない", src: "cd a & y", want: []string{"/w", "/w"}},
			{name: "字面で決まらない cd の後ろは決まらない", src: `cd "$D"; x`, want: []string{"/w", ""}},
			{name: "引数の無い cd の後ろは決まらない", src: "cd; x", want: []string{"/w", ""}},
			{name: "分岐の中で cd すれば後ろは決まらない", src: "if t; then cd a; fi; x", want: []string{"/w", "/w", ""}},
			{name: "分岐の中で cd しなければ後ろはそのまま", src: "if t; then u; else v; fi; x", want: []string{"/w", "/w", "/w", "/w"}},
			{name: "繰り返しの中の cd", src: "for i in 1; do cd a; done; x", want: []string{"/w", ""}},
			{name: "case の中の cd", src: "case x in y) cd a;; esac; x", want: []string{"/w", ""}},
			{name: ";; で終わる節は、ほかの節へ cd を渡さない", src: "case x in x) cd a ;; y) z ;; esac", want: []string{"/w", "/w"}},
			{name: ";& で次の節へ落ちる case の後ろの節は決まらない", src: "case x in x) cd a ;& y) z ;; esac", want: []string{"/w", ""}},
			{name: ";;& で次の節を試す case の後ろの節は決まらない", src: "case x in x) u ;;& y) z ;; esac; w", want: []string{"/w", "", ""}},
			{name: "while の条件の中の cd は繰り返しで先が変わるので決まらない", src: "while cd a; do u; done; x", want: []string{"/w", "", ""}},
			{name: "コマンド置換の中の cd は外へ及ばない", src: "echo $(cd a && x); y", want: []string{"/w", "/w", "/w/a", "/w"}},
			{name: "関数の本文の cd は外へ及ばない", src: "f() { cd a; }; x", want: []string{"/w", "/w"}},
			{name: "-P と絶対の先", src: "cd -P /abs && x", want: []string{"/w", "/abs"}},
			{name: "$PWD を含む先", src: `cd "$PWD/a" && x`, want: []string{"/w", "/w/a"}},
			{name: "time の後ろ", src: "time cd a && x", want: []string{"/w", "/w/a"}},
			{name: "redirect の中のコマンド置換", src: "x > $(cd a && y)", want: []string{"/w", "/w", "/w/a"}},
			{name: "代入だけの文の中のコマンド置換", src: "export A=$(cd a && y); x", want: []string{"/w", "/w/a", "/w"}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				calls, file, ok := parseShell(tc.src)
				require.True(t, ok)
				dirs := cwdMap(file, "/w")
				got := make([]string, 0, len(calls))
				for _, c := range calls {
					got = append(got, dirs[c.Start])
				}
				assert.Equal(t, tc.want, got)
			})
		}
	})
}

func Test_afterCd(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			src, dir, want string
		}{
			{src: "cd a", dir: "/w", want: "/w/a"},
			{src: "cd -- a", dir: "/w", want: "/w/a"},
			{src: `cd "$PWD/a"`, dir: "", want: ""},
			{src: "cd ~/a", dir: "/w", want: ""},
			{src: "cd -", dir: "/w", want: ""},
			{src: "cd a b", dir: "/w", want: ""},
			{src: "cd a", dir: "", want: ""},
			{src: "cd /a", dir: "", want: "/a"},
			{src: "ls a", dir: "/w", want: "/w"},
			{src: `"$C" a`, dir: "/w", want: "/w"},
		}
		for _, tc := range cases {
			t.Run(tc.src+" @"+tc.dir, func(t *testing.T) {
				t.Parallel()
				_, file, ok := parseShell(tc.src)
				require.True(t, ok)
				assert.Equal(t, tc.want, afterCd(file.Stmts[0].Cmd.(*syntax.CallExpr).Args, tc.dir))
			})
		}
	})
}

func Test_protect(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("panic しなければ判定をそのまま返す", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, decMakeDeny, protect(func() agentrules.Decision { return decMakeDeny }))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("panic はその起動を判定しない（規則なし）", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, none, protect(func() agentrules.Decision { panic("x") }))
		})
	})
}
