package agentrules

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
	"terraform-aws-boilerplate/scripts/lib/testenv"
)

// testBranches は、デプロイブランチ2本と線2つの宣言。
var testBranches = branchdecl.Branches{
	Deploy: []branchdecl.DeployBranch{{Branch: "production"}, {Branch: "develop"}},
	Lines:  branchdecl.Lines{Release: "release/", Hotfix: "hotfix/"},
}

// smallInputs は、行を2つ、make の判定を2つ持つ入力。
func smallInputs() ClaudeInputs {
	return ClaudeInputs{
		Ops: []Op{
			{ID: "a", Pattern: [][]string{{"git"}, {"rebase"}}, Claude: Deny, Unknown: Deny, StaticFromPattern: true, Reason: "r"},
			{ID: "b", Pattern: [][]string{{"git"}, {"switch"}}, Claude: Deny, Unknown: Ask, Static: []string{"git switch {deploy}", "git switch {line}*"}, Reason: "r"},
			{ID: "c", Pattern: [][]string{{"aws"}}, Claude: Ask, Unknown: Ask, StaticFromPattern: true, Reason: "r"},
			{ID: "d", Pattern: [][]string{{"rtk"}, {"ls"}}, Claude: Allow, StaticFromPattern: true, Reason: "r"},
			{ID: "e", Pattern: [][]string{{"rm"}}, Codex: Forbidden, CodexFile: localRules, Reason: "r"},
		},
		Make:     map[string]MakeVerdict{"tag-x": {Claude: Deny}, "ci-trail": {Claude: Ask, Unmask: []string{"RAW"}}, "setup-x-check": {Claude: None, Unmask: []string{"IDS"}}},
		Prefix:   "ai-",
		Branches: testBranches,
		Hooks:    []HookRow{{Agent: AgentClaude, Event: "PreToolUse", Matcher: "Bash", Sub: "command-guard", Timeout: 10}},
	}
}

func Test_ClaudePermissions(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("行の判定ごとに静的な規則を並べ、deny と ask の make の綴りと、生成物の Edit の ask を足す。規則なしの make は出さない", checkClaudePermissionsLists)

		t.Run("fixture の claude_static が、木 S から生成した規則の判定と合う", checkClaudePermissionsFixtures)

		t.Run("同じ規則は1度だけ置く", func(t *testing.T) {
			t.Parallel()
			in := smallInputs()
			in.Ops = append(in.Ops, Op{ID: "a2", Pattern: [][]string{{"git"}, {"rebase"}}, Claude: Deny, Unknown: Deny, Static: []string{"git rebase"}, Reason: "r"})
			got, err := ClaudePermissions(in)
			require.NoError(t, err)
			n := 0
			for _, r := range got.Deny {
				if r == "Bash(git rebase)" {
					n++
				}
			}
			assert.Equal(t, 1, n)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("壊れた表は ErrTable", func(t *testing.T) {
			t.Parallel()
			in := smallInputs()
			in.Ops = append(in.Ops, in.Ops[0])
			_, err := ClaudePermissions(in)
			require.ErrorIs(t, err, ErrTable)
		})

		t.Run("同じ規則が違う判定の list に入れば ErrTable", func(t *testing.T) {
			t.Parallel()
			in := smallInputs()
			in.Ops = append(in.Ops, Op{ID: "z", Pattern: [][]string{{"aws"}}, Claude: Deny, Unknown: Deny, Static: []string{"aws"}, Reason: "r"})
			_, err := ClaudePermissions(in)
			require.ErrorIs(t, err, ErrTable)
		})
	})
}

// checkClaudePermissionsLists は、Test_ClaudePermissions の「行の判定ごとに静的な規則を並べ、deny と ask の make の綴りと、生成物の Edit の ask を足す。規則なしの make は出さない」を確かめます。
func checkClaudePermissionsLists(t *testing.T) {
	t.Parallel()
	got, err := ClaudePermissions(smallInputs())
	require.NoError(t, err)
	assert.Equal(t, []string{"Bash(rtk ls)", "Bash(rtk ls *)"}, got.Allow)
	wantAsk := []string{
		"Bash(aws)", "Bash(aws *)",
		"Bash(make ci-trail)", "Bash(make ci-trail *)", "Bash(make ai-ci-trail)", "Bash(make ai-ci-trail *)",
	}
	for _, g := range generatedPaths {
		wantAsk = append(wantAsk, "Edit("+g.rule+")")
	}
	assert.Equal(t, wantAsk, got.Ask)
	assert.Equal(t, []string{
		"Bash(git rebase)", "Bash(git rebase *)",
		"Bash(git switch production)", "Bash(git switch develop)", "Bash(git switch release/*)", "Bash(git switch hotfix/*)",
		"Bash(make tag-x)", "Bash(make tag-x *)", "Bash(make ai-tag-x)", "Bash(make ai-tag-x *)",
	}, got.Deny)
}

// checkClaudePermissionsFixtures は、Test_ClaudePermissions の「fixture の claude_static が、木 S から生成した規則の判定と合う」を確かめます。
func checkClaudePermissionsFixtures(t *testing.T) {
	t.Parallel()
	p, err := ClaudePermissions(treeClaudeInputs(t))
	require.NoError(t, err)
	for _, fx := range loadFixtures(t) {
		input := fx.Command
		if fx.Tool == "Edit" {
			input = fx.Path
		}
		assert.Equal(t, fx.ClaudeStatic, ClaudeVerdict(p, fx.Tool, input), fx.Note)
	}
}

func Test_expandPattern(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("選択肢の組み合わせを、位置の順に空白でつなぐ", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, []string{"gh secret set", "gh secret delete", "gh variable set", "gh variable delete"},
				expandPattern([][]string{{"gh"}, {"secret", "variable"}, {"set", "delete"}}))
			assert.Equal(t, []string{"aws"}, expandPattern([][]string{{"aws"}}))
		})
	})
}

func Test_expandStatic(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			spec string
			want []string
		}{
			{spec: "git switch {deploy} *", want: []string{"git switch production *", "git switch develop *"}},
			{spec: "git switch {line}*", want: []string{"git switch release/*", "git switch hotfix/*"}},
			{spec: "git rebase", want: []string{"git rebase"}},
		}
		for _, tc := range cases {
			t.Run(tc.spec+" を展開する", func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, tc.want, expandStatic(tc.spec, testBranches))
			})
		}
	})
}

func Test_ContractVersion(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		base := ContractVersion(smallInputs())

		t.Run("a から p の16文字で、同じ入力なら同じ", func(t *testing.T) {
			t.Parallel()
			assert.Regexp(t, `^[a-p]{16}$`, base)
			assert.Equal(t, base, ContractVersion(smallInputs()))
		})

		t.Run("make の判定と保護ブランチは版に入れない", func(t *testing.T) {
			t.Parallel()
			in := smallInputs()
			in.Make = nil
			in.Branches = branchdecl.Branches{}
			assert.Equal(t, base, ContractVersion(in))
		})

		changes := map[string]func(*ClaudeInputs){
			"行の判定":         func(in *ClaudeInputs) { in.Ops[0].Claude = Ask },
			"行の条件":         func(in *ClaudeInputs) { in.Ops[1].Match = anyFlag{names: []string{"-x"}} },
			"行の静的な規則":      func(in *ClaudeInputs) { in.Ops[1].Static = nil },
			"make の名指しの分類": func(in *ClaudeInputs) { in.Rules = []MakeRule{{Target: "x", Claude: Ask}} },
			"make の接頭辞の分類": func(in *ClaudeInputs) { in.Prefixes = []MakePrefix{{Prefix: "x-", Claude: Deny, Reason: "r"}} },
			"伏せを外す代入":      func(in *ClaudeInputs) { in.Unmask = map[string][]string{"x": {"RAW"}} },
			"hook の表":      func(in *ClaudeInputs) { in.Hooks = nil },
		}
		for name, change := range changes {
			t.Run(name+"が変われば版が変わる", func(t *testing.T) {
				t.Parallel()
				in := smallInputs()
				change(&in)
				assert.NotEqual(t, base, ContractVersion(in))
			})
		}
	})
}

func Test_hookCommand(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("木の直下の起動部へ下位コマンドとエージェントと契約の版を渡し、起動部が無ければ固定の1行で exit 1", func(t *testing.T) {
			t.Parallel()
			got := hookCommand(HookRow{Agent: AgentClaude, Sub: "command-guard"}, "0123abcd")
			assert.True(t, strings.HasSuffix(got, `exec sh "$d/scripts/agent-hook/launch.sh" command-guard -agent claude -contract 0123abcd`), got)
			assert.True(t, strings.HasPrefix(got, `d="${CLAUDE_PROJECT_DIR:-}"; `), got)
			assert.Contains(t, got, `[ ! -f "$d/scripts/agent-hook/launch.sh" ] || [ ! -r "$d/scripts/agent-hook/launch.sh" ]`)
			assert.Contains(t, got, "exit 1")
		})

		t.Run("Codex の行は、木の直下を session の cwd の git の作業ツリーの直下から取る", func(t *testing.T) {
			t.Parallel()
			got := hookCommand(HookRow{Agent: AgentCodex, Sub: "doc-router"}, "0123abcd")
			assert.True(t, strings.HasPrefix(got, `d=$(git rev-parse --show-toplevel 2>/dev/null) || d=''; `), got)
			assert.NotContains(t, got, "CLAUDE_PROJECT_DIR")
			assert.True(t, strings.HasSuffix(got, `exec sh "$d/scripts/agent-hook/launch.sh" doc-router -agent codex -contract 0123abcd`), got)

			root := t.TempDir()
			require.NoError(t, exec.CommandContext(t.Context(), "git", "init", "-q", root).Run())
			sub := filepath.Join(root, "a", "b")
			p := filepath.Join(root, filepath.FromSlash(launcher))
			require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o750))
			require.NoError(t, os.MkdirAll(sub, 0o750))
			require.NoError(t, os.WriteFile(p, []byte("echo \"$*\"\n"), 0o600))
			cmd := exec.CommandContext(t.Context(), "sh", "-c", got)
			cmd.Dir = sub
			out, err := cmd.Output()
			require.NoError(t, err)
			assert.Equal(t, "doc-router -agent codex -contract 0123abcd\n", string(out))

			outside := exec.CommandContext(t.Context(), "sh", "-c", got)
			outside.Dir = t.TempDir()
			var errb bytes.Buffer
			outside.Stderr = &errb
			var exit *exec.ExitError
			require.ErrorAs(t, outside.Run(), &exit)
			assert.Equal(t, 1, exit.ExitCode())
			assert.True(t, strings.HasPrefix(errb.String(), "agent-hook: "), errb.String())
		})

		t.Run("起動部を shell で走らせ、通常のファイルでないか起動できなければ固定の1行で 1、起動できれば終了値と出力を返す", func(t *testing.T) {
			t.Parallel()
			for name, tc := range map[string]struct {
				setup func(t *testing.T, p string)
				code  int
				out   string
			}{
				"起動部が終了値 2 で終わる": {setup: func(t *testing.T, p string) {
					require.NoError(t, os.WriteFile(p, []byte("#!/bin/sh\necho \"$*\"\nexit 2\n"), 0o700))
				}, code: 2, out: "command-guard -agent claude -contract x\n"},
				"起動部がディレクトリ": {setup: func(t *testing.T, p string) { require.NoError(t, os.MkdirAll(p, 0o750)) }, code: 1},
				"起動部を読めない": {setup: func(t *testing.T, p string) {
					testenv.RequireNonRoot(t, "特権実行では読めないファイルも読めるため検証できない")
					require.NoError(t, os.WriteFile(p, []byte("exit 2\n"), 0o100))
				}, code: 1},
				"実行ビットも shebang も無い起動部も sh で起動する": {setup: func(t *testing.T, p string) {
					require.NoError(t, os.WriteFile(p, []byte("echo \"$*\"\nexit 3\n"), 0o600))
				}, code: 3, out: "command-guard -agent claude -contract x\n"},
			} {
				t.Run(name, func(t *testing.T) {
					t.Parallel()
					root := t.TempDir()
					p := filepath.Join(root, filepath.FromSlash(launcher))
					require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o750))
					tc.setup(t, p)
					cmd := exec.CommandContext(t.Context(), "sh", "-c", hookCommand(HookRow{Agent: AgentClaude, Sub: "command-guard"}, "x"))
					cmd.Env = append(os.Environ(), "CLAUDE_PROJECT_DIR="+root)
					var out, errb bytes.Buffer
					cmd.Stdout, cmd.Stderr = &out, &errb
					err := cmd.Run()
					code := 0
					var exit *exec.ExitError
					if errors.As(err, &exit) {
						code = exit.ExitCode()
					}
					assert.Equal(t, tc.code, code, errb.String())
					assert.Equal(t, tc.out, out.String())
					if tc.code == 1 {
						assert.True(t, strings.HasPrefix(errb.String(), "agent-hook: "), errb.String())
						assert.NotContains(t, errb.String(), root)
					}
				})
			}
		})
	})
}

// localSettings は、settings.json を、本体の型に依らずテスト自身のキーで読んだもの（Claude Code が読むキー）。
type localSettings struct {
	Permissions struct {
		Allow []string `json:"allow"`
		Ask   []string `json:"ask"`
		Deny  []string `json:"deny"`
	} `json:"permissions"`
	Hooks map[string][]struct {
		Matcher string `json:"matcher"`
		Hooks   []struct {
			Type    string `json:"type"`
			Command string `json:"command"`
			Timeout int    `json:"timeout"`
		} `json:"hooks"`
	} `json:"hooks"`
}

// readLocalSettings は、settings.json を localSettings で読み、知らないキーを誤りにします。
func readLocalSettings(t *testing.T, s string) localSettings {
	t.Helper()
	// encoding/json は struct のキーを大文字と小文字を区別せずに読むので、キーの字面は map で先に照らす。
	var top map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(s), &top))
	assert.ElementsMatch(t, []string{"permissions", "hooks"}, keysOf(top))
	var perms map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(top["permissions"], &perms))
	for k := range perms {
		assert.Contains(t, []string{"allow", "ask", "deny"}, k)
	}
	var got localSettings
	dec := json.NewDecoder(strings.NewReader(s))
	dec.DisallowUnknownFields()
	require.NoError(t, dec.Decode(&got))

	return got
}

// assertProductionHook は、settings の hook が、本番の表の Claude の行を event ごとに表の順で1つずつ、その matcher と
// timeout で登録することを確かめます。Codex の行は置かない。
func assertProductionHook(t *testing.T, s localSettings, contract string) {
	t.Helper()
	want := map[string][]HookRow{}
	for _, h := range HookTable() {
		if h.Agent == AgentClaude {
			want[h.Event] = append(want[h.Event], h)
		}
	}
	require.Len(t, want["PreToolUse"], 2)
	require.Len(t, s.Hooks, len(want))
	for event, rows := range want {
		got := s.Hooks[event]
		require.Len(t, got, len(rows), event)
		for i, h := range rows {
			assert.Equal(t, h.Matcher, got[i].Matcher)
			require.Len(t, got[i].Hooks, 1)
			assert.Equal(t, "command", got[i].Hooks[0].Type)
			assert.Equal(t, h.Timeout, got[i].Hooks[0].Timeout)
			assert.True(t, strings.HasSuffix(got[i].Hooks[0].Command, `"$d/scripts/agent-hook/launch.sh" `+h.Sub+` -agent claude -contract `+contract), got[i].Hooks[0].Command)
		}
	}
}

// coexistHooks は、同じ event に matcher が2つ、matcher の無い同じ event に下位コマンドが2つ、Codex の行が1つの hook の表。
var coexistHooks = []HookRow{
	{Agent: AgentClaude, Event: "PreToolUse", Matcher: "Bash", Sub: "command-guard", Timeout: 10},
	{Agent: AgentClaude, Event: "PreToolUse", Matcher: "Edit|Write", Sub: "edit-guard", Timeout: 5},
	{Agent: AgentClaude, Event: "SessionStart", Sub: "session-start", Timeout: 20},
	{Agent: AgentClaude, Event: "SessionStart", Sub: "closed-loop", Timeout: 7},
	{Agent: AgentCodex, Event: "SessionEnd", Sub: "closed-loop", Timeout: 3},
}

// decodeSettings は、settings.json の中身を、知らない欄を落として読みます。
func decodeSettings(t *testing.T, s string) settingsJSON {
	t.Helper()
	var got settingsJSON
	dec := json.NewDecoder(strings.NewReader(s))
	dec.DisallowUnknownFields()
	require.NoError(t, dec.Decode(&got))

	return got
}

func Test_RenderClaude(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("木 S から生成した settings.json をテスト自身のキーで読むと、規則は fixture と合い、hook は本番の1件", checkRenderClaudeFixtures)

		t.Run("permissions と hooks だけを持ち、HTML の文字を逃がさず、末尾に改行を置く", checkRenderClaudeShape)

		t.Run("後続の hook の登録が、どれもちょうど1回ずつ在り、権限の行を変えても同じ", checkRenderClaudeHooks)
	})

	t.Run("異常系", checkRenderClaudeErrors)
}

// checkRenderClaudeShape は、Test_RenderClaude の「permissions と hooks だけを持ち、HTML の文字を逃がさず、末尾に改行を置く」を確かめます。
func checkRenderClaudeShape(t *testing.T) {
	t.Parallel()
	got, err := RenderClaude(smallInputs())
	require.NoError(t, err)
	assert.True(t, strings.HasSuffix(got, "}\n"))
	assert.Contains(t, got, `"command": "d=\"${CLAUDE_PROJECT_DIR:-}\";`)
	assert.NotContains(t, got, "\\u0026")
	assert.Contains(t, got, ">&2")
	s := decodeSettings(t, got)
	p, err := ClaudePermissions(smallInputs())
	require.NoError(t, err)
	assert.Equal(t, p, s.Permissions)
	assert.Equal(t, map[string][]hookGroup{"PreToolUse": {{
		Matcher: "Bash",
		Hooks:   []hookEntry{{Type: "command", Command: hookCommand(smallInputs().Hooks[0], ContractVersion(smallInputs())), Timeout: 10}},
	}}}, s.Hooks)
}

// checkRenderClaudeHooks は、Test_RenderClaude の「後続の hook の登録が、どれもちょうど1回ずつ在り、権限の行を変えても同じ」を確かめます。
func checkRenderClaudeHooks(t *testing.T) {
	t.Parallel()
	in := smallInputs()
	in.Hooks = coexistHooks
	first, err := RenderClaude(in)
	require.NoError(t, err)
	in.Ops = in.Ops[:1]
	in.Make = map[string]MakeVerdict{"apply-x": {Claude: Deny}}
	second, err := RenderClaude(in)
	require.NoError(t, err)
	for _, out := range []string{first, second} {
		s := decodeSettings(t, out)
		assert.Len(t, s.Hooks, 2)
		assert.Len(t, s.Hooks["PreToolUse"], 2)
		assert.Len(t, s.Hooks["SessionStart"], 2)
		assert.NotContains(t, out, "-agent codex")
		assert.NotContains(t, out, `"matcher": ""`)
		for _, h := range coexistHooks[:4] {
			n := 0
			for _, g := range s.Hooks[h.Event] {
				if g.Matcher == h.Matcher && strings.Contains(g.Hooks[0].Command, `launch.sh" `+h.Sub+` -agent claude -contract `) {
					n++
					assert.Len(t, g.Hooks, 1)
					assert.Equal(t, h.Timeout, g.Hooks[0].Timeout)
				}
			}
			assert.Equal(t, 1, n, h.Event+" "+h.Matcher+" "+h.Sub)
		}
	}
	for _, event := range []string{"PreToolUse", "SessionStart"} {
		f, g := decodeSettings(t, first).Hooks[event], decodeSettings(t, second).Hooks[event]
		require.Len(t, g, len(f))
		for i := range f {
			assert.Equal(t, f[i].Matcher, g[i].Matcher)
		}
	}
}

// checkRenderClaudeErrors は、Test_RenderClaude の「異常系」を確かめます。
func checkRenderClaudeErrors(t *testing.T) {
	t.Parallel()

	cases := map[string][]HookRow{
		"エージェント・event・matcher・下位コマンドの重複（timeout だけ違う）": {coexistHooks[2], {Agent: AgentClaude, Event: "SessionStart", Sub: "session-start", Timeout: 1}},
		"event の無い行":                    {{Agent: AgentClaude, Matcher: "Bash", Sub: "x", Timeout: 1}},
		"下位コマンドの無い行":                    {{Agent: AgentClaude, Event: "PreToolUse", Matcher: "Bash", Timeout: 1}},
		"timeout の無い行":                  {{Agent: AgentClaude, Event: "PreToolUse", Matcher: "Bash", Sub: "x"}},
		"エージェントの無い行":                    {{Event: "PreToolUse", Matcher: "Bash", Sub: "x", Timeout: 1}},
		"知らないエージェントの行":                  {{Agent: "gemini", Event: "PreToolUse", Matcher: "Bash", Sub: "x", Timeout: 1}},
		"SessionEnd の timeout が3秒を超える行": {{Agent: AgentClaude, Event: "SessionEnd", Sub: "x", Timeout: 4}},
		"Codex の行だけが壊れている":              {coexistHooks[0], {Agent: AgentCodex, Event: "PreToolUse", Matcher: "apply_patch", Timeout: 1}},
	}
	for name, hooks := range cases {
		t.Run(name+"は ErrTable", func(t *testing.T) {
			t.Parallel()
			in := smallInputs()
			in.Hooks = hooks
			_, err := RenderClaude(in)
			require.ErrorIs(t, err, ErrTable)
		})
	}

	t.Run("壊れた表は ErrTable", func(t *testing.T) {
		t.Parallel()
		in := smallInputs()
		in.Ops = nil
		_, err := RenderClaude(in)
		require.ErrorIs(t, err, ErrTable)
	})
}

// checkRenderClaudeFixtures は、Test_RenderClaude の「木 S から生成した settings.json をテスト自身のキーで読むと、規則は fixture と合い、hook は本番の1件」を確かめます。
func checkRenderClaudeFixtures(t *testing.T) {
	t.Parallel()
	in := treeClaudeInputs(t)
	out, err := RenderClaude(in)
	require.NoError(t, err)
	got := readLocalSettings(t, out)
	p := Permissions{Allow: got.Permissions.Allow, Ask: got.Permissions.Ask, Deny: got.Permissions.Deny}
	for _, fx := range loadFixtures(t) {
		input := fx.Command
		if fx.Tool == "Edit" {
			input = fx.Path
		}
		assert.Equal(t, fx.ClaudeStatic, ClaudeVerdict(p, fx.Tool, input), fx.Note)
	}
	assertProductionHook(t, got, ContractVersion(in))
}

// keysOf は、map のキーを返します。
func keysOf(m map[string]json.RawMessage) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}

	return out
}
