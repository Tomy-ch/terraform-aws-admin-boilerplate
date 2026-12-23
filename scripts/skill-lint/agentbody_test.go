package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/lintreport"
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
				{file: ".claude/agents/a.md", body: []byte("---\nname: a\n---\nA\n")},
				{file: ".claude/agents/b.md", body: []byte("B\n")},
				{file: ".codex/agents/a.toml の developer_instructions", body: []byte("本文\n")},
				{file: ".codex/agents/b.toml の developer_instructions", body: []byte("一行")},
			}, got)
		})

		// 欠けは checkAgentDecl が違反として返す。ここで落とすと、同じ欠けを2つの形で報告する。
		t.Run("developer_instructions を持たないか文字列でない宣言は本文に入れない", func(t *testing.T) {
			t.Parallel()
			root := fixture(t, map[string]string{
				".claude/agents/a.md":  "A\n",
				".codex/agents/a.toml": "name = \"a\"\n",
				".codex/agents/b.toml": "developer_instructions = 1\n",
			})
			got, err := collectAgentBodies(root, pair{claude: map[string]bool{"a": true}, codex: map[string]bool{"a": true, "b": true}})
			require.NoError(t, err)
			assert.Equal(t, []agentBody{{file: ".claude/agents/a.md", body: []byte("A\n")}}, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		sentinels := map[string]pair{
			"Claude Code の側の役が0件": {claude: map[string]bool{}, codex: map[string]bool{"a": true}},
			"Codex の側の役が0件":       {claude: map[string]bool{"a": true}, codex: map[string]bool{}},
			"両方の環境で0件":            {claude: map[string]bool{}, codex: map[string]bool{}},
		}
		for name, agents := range sentinels {
			t.Run(name+"なら番兵で返す", func(t *testing.T) {
				t.Parallel()
				root := fixture(t, map[string]string{".claude/agents/a.md": "A\n", ".codex/agents/a.toml": toml})
				_, err := collectAgentBodies(root, agents)
				require.ErrorIs(t, err, errNoAgentBody)
			})
		}

		t.Run("Claude Code の役の文書が読めなければエラーを返す", func(t *testing.T) {
			t.Parallel()
			root := fixture(t, map[string]string{".codex/agents/a.toml": toml})
			_, err := collectAgentBodies(root, both)
			require.ErrorIs(t, err, os.ErrNotExist)
		})

		t.Run("Codex の役の宣言が読めなければエラーを返す", func(t *testing.T) {
			t.Parallel()
			root := fixture(t, map[string]string{".claude/agents/a.md": "A\n"})
			_, err := collectAgentBodies(root, both)
			require.ErrorIs(t, err, os.ErrNotExist)
		})

		t.Run("Codex の役の宣言が TOML として読めなければエラーを返す", func(t *testing.T) {
			t.Parallel()
			root := fixture(t, map[string]string{".claude/agents/a.md": "A\n", ".codex/agents/a.toml": "name = \n"})
			_, err := collectAgentBodies(root, both)
			require.ErrorIs(t, err, errInvalidTOML)
			assert.Contains(t, err.Error(), filepath.ToSlash(".codex/agents/a.toml"))
		})
	})
}

func Test_checkAgentBodies(t *testing.T) {
	t.Parallel()

	targets := targetSet{exact: map[string]bool{"md-lint": true, "help": true}, quietPrefix: "ai-", quietExclude: []string{"help"}}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("フェンスの外の make の参照だけを数え、違反が無ければ空を返す", func(t *testing.T) {
			t.Parallel()
			bodies := []agentBody{
				{file: "x.md", body: []byte("`make md-lint` と `make help`、`go vet`\n```sh\n`make ai-no-such`\n```\n")},
				{file: "y の developer_instructions", body: []byte("`make ai-md-lint`\n")},
			}
			findings, refs, err := checkAgentBodies(bodies, targets)
			require.NoError(t, err)
			assert.Empty(t, findings)
			assert.Equal(t, 3, refs)
		})

		t.Run("make を名指さない本文は 0 件で返し、番兵にしない", func(t *testing.T) {
			t.Parallel()
			findings, refs, err := checkAgentBodies([]agentBody{{file: "x.md", body: []byte("散文だけ\n")}}, targets)
			require.NoError(t, err)
			assert.Empty(t, findings)
			assert.Zero(t, refs)
		})

		t.Run("本文が無ければ 0 件で返す", func(t *testing.T) {
			t.Parallel()
			findings, refs, err := checkAgentBodies(nil, targets)
			require.NoError(t, err)
			assert.Empty(t, findings)
			assert.Zero(t, refs)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("綴りの誤りと対象外への接頭辞を、本文の名前と行とともに返す", func(t *testing.T) {
			t.Parallel()
			bodies := []agentBody{
				{file: "x.md", body: []byte("前置き\n`make ai-md-lnt`\n")},
				{file: "y の developer_instructions", body: []byte("`make ai-help`\n")},
			}
			findings, refs, err := checkAgentBodies(bodies, targets)
			require.NoError(t, err)
			assert.Equal(t, 2, refs)
			assert.Equal(t, []lintreport.Finding{
				{File: "x.md", Line: 2, Message: "存在しない make ターゲットを参照しています: `make ai-md-lnt`"},
				{File: "y の developer_instructions", Line: 1, Message: "静かに走らせる入口の対象外の target を接頭辞つきで呼んでいます: `make ai-help`"},
			}, findings)
		})
	})
}
