package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/lintreport"

	"scripts/lib/testenv"
)

func Test_collectAgentBodies(t *testing.T) {
	t.Parallel()

	const toml = "name = \"a\"\ndescription = \"説明\"\ndeveloper_instructions = '''\n本文\n'''\n"
	both := pair{claude: map[string]bool{"a": true}, codex: map[string]bool{"a": true}}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("Claude Code の側は文書の全体、Codex の側は developer_instructions を、名前の順に返す", func(t *testing.T) {
			t.Parallel()
			root := fixture(t, map[string]string{
				".claude/agents/b.md":  "B\n",
				".claude/agents/a.md":  "---\nname: a\n---\nA\n",
				".codex/agents/a.toml": toml,
				".codex/agents/b.toml": "name = \"b\"\ndescription = \"説明\"\ndeveloper_instructions = \"一行\"\n",
			})
			got, err := collectAgentBodies(root, pair{claude: map[string]bool{"a": true, "b": true}, codex: map[string]bool{"a": true, "b": true}})
			require.NoError(t, err)
			assert.Equal(t, []agentBody{
				{dir: claudeAgentsDir, file: ".claude/agents/a.md", body: []byte("---\nname: a\n---\nA\n")},
				{dir: claudeAgentsDir, file: ".claude/agents/b.md", body: []byte("B\n")},
				{dir: codexAgentsDir, file: ".codex/agents/a.toml の developer_instructions", body: []byte("本文\n")},
				{dir: codexAgentsDir, file: ".codex/agents/b.toml の developer_instructions", body: []byte("一行")},
			}, got)
		})

		t.Run("Claude Code の側の役の隣に訳が在れば、正本の後ろに訳の本文も返す", func(t *testing.T) {
			t.Parallel()
			root := fixture(t, map[string]string{
				".claude/agents/a.md":    "A\n",
				".claude/agents/a.ja.md": "> 訳\n",
				".codex/agents/a.toml":   toml,
			})
			got, err := collectAgentBodies(root, both)
			require.NoError(t, err)
			assert.Equal(t, []agentBody{
				{dir: claudeAgentsDir, file: ".claude/agents/a.md", body: []byte("A\n")},
				{dir: claudeAgentsDir, file: ".claude/agents/a.ja.md", body: []byte("> 訳\n")},
				{dir: codexAgentsDir, file: ".codex/agents/a.toml の developer_instructions", body: []byte("本文\n")},
			}, got)
		})

		// 欠けは checkAgentDecl が違反として返す。後ろに続く役の本文は読み続ける。
		t.Run("developer_instructions を持たないか文字列でない宣言は飛ばし、後ろの役は読む", func(t *testing.T) {
			t.Parallel()
			root := fixture(t, map[string]string{
				".claude/agents/a.md":  "A\n",
				".codex/agents/a.toml": "name = \"a\"\n",
				".codex/agents/b.toml": "developer_instructions = 1\n",
				".codex/agents/c.toml": toml,
			})
			got, err := collectAgentBodies(root, pair{claude: map[string]bool{"a": true}, codex: map[string]bool{"a": true, "b": true, "c": true}})
			require.NoError(t, err)
			assert.Equal(t, []agentBody{
				{dir: claudeAgentsDir, file: ".claude/agents/a.md", body: []byte("A\n")},
				{dir: codexAgentsDir, file: ".codex/agents/c.toml の developer_instructions", body: []byte("本文\n")},
			}, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		sentinels := map[string]struct {
			files   map[string]string
			agents  pair
			wantDir string
		}{
			"Claude Code の側の役が0件": {
				files:   map[string]string{".codex/agents/a.toml": toml},
				agents:  pair{claude: map[string]bool{}, codex: map[string]bool{"a": true}},
				wantDir: claudeAgentsDir,
			},
			"Codex の側の役が0件": {
				files:   map[string]string{".claude/agents/a.md": "A\n"},
				agents:  pair{claude: map[string]bool{"a": true}, codex: map[string]bool{}},
				wantDir: codexAgentsDir,
			},
			// 宣言は在っても、取り出せた本文が0件なら照らすものが無い。
			"Codex の側の役が在っても developer_instructions を1件も取り出せない": {
				files:   map[string]string{".claude/agents/a.md": "A\n", ".codex/agents/a.toml": "name = \"a\"\n"},
				agents:  both,
				wantDir: codexAgentsDir,
			},
		}
		for name, tt := range sentinels {
			t.Run(name+"なら、欠けた側を名指して番兵で返す", func(t *testing.T) {
				t.Parallel()
				_, err := collectAgentBodies(fixture(t, tt.files), tt.agents)
				require.ErrorIs(t, err, errNoAgentBody)
				assert.Contains(t, err.Error(), tt.wantDir+":")
			})
		}

		t.Run("Claude Code の役の文書が読めなければエラーを返す", func(t *testing.T) {
			t.Parallel()
			root := fixture(t, map[string]string{".codex/agents/a.toml": toml})
			_, err := collectAgentBodies(root, both)
			require.ErrorIs(t, err, os.ErrNotExist)
		})

		t.Run("Claude Code の役の訳が在るのに読めなければ、不在とせずに訳を名指してエラーを返す", func(t *testing.T) {
			t.Parallel()
			root := fixture(t, map[string]string{".claude/agents/a.md": "A\n", ".claude/agents/a.ja.md": "> 訳\n", ".codex/agents/a.toml": toml})
			ja := filepath.Join(root, ".claude", "agents", "a.ja.md")
			testenv.RequireNonRoot(t, "読めないファイルを root は読めてしまう")
			require.NoError(t, os.Chmod(ja, 0o000))
			t.Cleanup(func() { _ = os.Chmod(ja, 0o600) })
			_, err := collectAgentBodies(root, both)
			require.ErrorIs(t, err, os.ErrPermission)
			assert.Contains(t, err.Error(), ".claude/agents/a.ja.md")
		})

		t.Run("Codex の役の宣言が読めなければエラーを返す", func(t *testing.T) {
			t.Parallel()
			root := fixture(t, map[string]string{".claude/agents/a.md": "A\n"})
			_, err := collectAgentBodies(root, both)
			require.ErrorIs(t, err, os.ErrNotExist)
		})

		t.Run("Codex の役の宣言が TOML として読めなければ、ファイルを名指してエラーを返す", func(t *testing.T) {
			t.Parallel()
			root := fixture(t, map[string]string{".claude/agents/a.md": "A\n", ".codex/agents/a.toml": "name = \n"})
			_, err := collectAgentBodies(root, both)
			require.ErrorIs(t, err, errInvalidTOML)
			assert.Contains(t, err.Error(), ".codex/agents/a.toml")
		})
	})
}

func Test_checkAgentBodies(t *testing.T) {
	t.Parallel()

	targets := targetSet{exact: map[string]bool{"md-lint": true, "help": true}, quietPrefix: "ai-", quietExclude: []string{"help"}}
	claude := func(file, body string) agentBody {
		return agentBody{dir: claudeAgentsDir, file: file, body: []byte(body)}
	}
	codex := func(file, body string) agentBody {
		return agentBody{dir: codexAgentsDir, file: file, body: []byte(body)}
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("フェンスの外の make の参照だけを数え、違反が無ければ空を返す", func(t *testing.T) {
			t.Parallel()
			bodies := []agentBody{
				claude("x.md", "`make md-lint` と `make help`、`go vet`\n```sh\n`make ai-no-such`\n```\n"),
				codex("y の developer_instructions", "`make ai-md-lint`\n"),
			}
			findings, refs, err := checkAgentBodies(bodies, targets, codeSpans)
			require.NoError(t, err)
			assert.Empty(t, findings)
			assert.Equal(t, 3, refs)
		})

		// 照らすのは make だけ。スキルの文書の規則（スキル・パス）を役の本文へ広げない。
		t.Run("make でない名指しは違反にも件数にもしない", func(t *testing.T) {
			t.Parallel()
			bodies := []agentBody{claude("x.md", "`/no-such-skill` `.makefiles/no-such.mk` `make md-lint`\n")}
			findings, refs, err := checkAgentBodies(bodies, targets, codeSpans)
			require.NoError(t, err)
			assert.Empty(t, findings)
			assert.Equal(t, 1, refs)
		})

		t.Run("本文が無ければ 0 件で返す", func(t *testing.T) {
			t.Parallel()
			findings, refs, err := checkAgentBodies(nil, targets, codeSpans)
			require.NoError(t, err)
			assert.Empty(t, findings)
			assert.Zero(t, refs)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("綴りの誤りと対象外への接頭辞を、本文の名前と行とともにすべて返す", func(t *testing.T) {
			t.Parallel()
			bodies := []agentBody{
				claude("x.md", "前置き\n`make ai-md-lnt`\n"),
				codex("y の developer_instructions", "`make ai-help`\n`make md-lint ai-help no-such`\n"),
			}
			findings, refs, err := checkAgentBodies(bodies, targets, codeSpans)
			require.NoError(t, err)
			assert.Equal(t, 5, refs)
			assert.Equal(t, []lintreport.Finding{
				{File: "x.md", Line: 2, Message: "存在しない make ターゲットを参照しています: `make ai-md-lnt`"},
				{File: "y の developer_instructions", Line: 1, Message: "静かに走らせる入口の対象外の target を接頭辞つきで呼んでいます: `make ai-help`"},
				{File: "y の developer_instructions", Line: 2, Message: "静かに走らせる入口の対象外の target を接頭辞つきで呼んでいます: `make ai-help`"},
				{File: "y の developer_instructions", Line: 2, Message: "存在しない make ターゲットを参照しています: `make no-such`"},
			}, findings)
		})

		// 合算で数えると、もう片方の環境の参照で緑になる。
		zeroRefs := map[string]struct {
			bodies  []agentBody
			wantDir string
		}{
			"Claude Code の側": {bodies: []agentBody{claude("x.md", "散文だけ\n"), codex("y", "`make md-lint`\n")}, wantDir: claudeAgentsDir},
			"Codex の側":       {bodies: []agentBody{claude("x.md", "`make md-lint`\n"), codex("y", "`go vet`\n")}, wantDir: codexAgentsDir},
		}
		for name, tt := range zeroRefs {
			t.Run(name+"の本文から make の参照を1件も読めなければ、その側を名指して番兵で返す", func(t *testing.T) {
				t.Parallel()
				_, _, err := checkAgentBodies(tt.bodies, targets, codeSpans)
				require.ErrorIs(t, err, errNoReference)
				assert.Contains(t, err.Error(), tt.wantDir+" の役の本文")
			})
		}

		t.Run("make の参照0件の番兵でも、もう片方の環境で見つけた違反は返す", func(t *testing.T) {
			t.Parallel()
			findings, _, err := checkAgentBodies([]agentBody{claude("x.md", "散文だけ\n"), codex("y", "`make ai-help`\n")}, targets, codeSpans)
			require.ErrorIs(t, err, errNoReference)
			assert.Equal(t, []lintreport.Finding{{File: "y", Line: 1, Message: "静かに走らせる入口の対象外の target を接頭辞つきで呼んでいます: `make ai-help`"}}, findings)
		})

		t.Run("位置つきの span の抽出が lib/mdscan と食い違えば、本文と行を名指して番兵で返す", func(t *testing.T) {
			t.Parallel()
			none := func(string) []codeSpan { return nil }
			_, _, err := checkAgentBodies([]agentBody{codex("y の developer_instructions", "前置き\n`make md-lint`\n")}, targets, none)
			require.ErrorIs(t, err, errSpanMismatch)
			assert.Contains(t, err.Error(), "y の developer_instructions:2")
		})

		t.Run("span の抽出が途中の行で食い違えば、先の本文と同じ本文の先の行の違反を一緒に返す", func(t *testing.T) {
			t.Parallel()
			partial := func(line string) []codeSpan {
				if line == "`make md-lint`" {
					return nil
				}
				return codeSpans(line)
			}
			findings, _, err := checkAgentBodies([]agentBody{
				claude("x.md", "`make no-such`\n"),
				claude("y.md", "`make no-other`\n`make md-lint`\n"),
			}, targets, partial)
			require.ErrorIs(t, err, errSpanMismatch)
			require.Len(t, findings, 2)
			assert.Equal(t, "x.md", findings[0].File)
			assert.Equal(t, "y.md", findings[1].File)
		})
	})
}
