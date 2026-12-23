package agentrules

import (
	"bufio"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
	"terraform-aws-boilerplate/scripts/lib/makedecl"
)

// fixture は、testdata/verdicts.jsonl の1件。期待は人が書き、宣言から作らない（列の意味は付録 A.1）。
type fixture struct {
	Note         string   `json:"note"`
	Tool         string   `json:"tool"`
	Command      string   `json:"command"`
	Path         string   `json:"path"`
	Cwd          string   `json:"cwd"`
	Trees        []string `json:"trees"`
	CodexNow     Verdict  `json:"codex_now"`
	CodexAfter   Verdict  `json:"codex_after"`
	ClaudeStatic Verdict  `json:"claude_static"`
	Guard        Verdict  `json:"guard"`
	Combined     Verdict  `json:"combined"`
	NoGuard      Verdict  `json:"no_guard"`
}

// codexAfter は、生成した rules での期待。codex_after の無い件は codex_now と同じ。
func (f fixture) codexAfter() Verdict {
	if f.CodexAfter == "" {
		return f.CodexNow
	}

	return f.CodexAfter
}

// loadFixtures は、testdata/verdicts.jsonl を読みます。知らない欄は落とす。
func loadFixtures(t *testing.T) []fixture {
	t.Helper()

	f, err := os.Open(filepath.Join("testdata", "verdicts.jsonl"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = f.Close() })

	var out []fixture
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		dec := json.NewDecoder(strings.NewReader(sc.Text()))
		dec.DisallowUnknownFields()
		var fx fixture
		require.NoError(t, dec.Decode(&fx), sc.Text())
		out = append(out, fx)
	}
	require.NoError(t, sc.Err())
	require.NotEmpty(t, out)

	return out
}

// buildTrees は、testdata/trees の木と、Makefile の無い木 E を t.TempDir() に建て、その親を返します。
func buildTrees(t *testing.T) string {
	t.Helper()

	root := t.TempDir()
	src := filepath.Join("testdata", "trees")
	require.NoError(t, filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		dst := filepath.Join(root, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o750)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}

		return os.WriteFile(dst, b, 0o600)
	}))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "E"), 0o750))

	return root
}

// treeMakeRules は、テスト用の木 S の宣言から生成した make-targets.rules を読みます。
func treeMakeRules(t *testing.T) []CodexRule {
	t.Helper()

	stmts, err := makedecl.Read(filepath.Join(buildTrees(t), "S"))
	require.NoError(t, err)
	info, err := ReadMake(stmts)
	require.NoError(t, err)
	forbidden, err := ForbiddenTargets(info)
	require.NoError(t, err)
	rules, err := ParseCodexRules(RenderMakeTargets(forbidden, info.Prefix))
	require.NoError(t, err)

	return rules
}

// treeClaudeInputs は、テスト用の木 S の宣言と branches.json から、Claude の設定を作る入力を組みます。ask の名指しと
// 伏せを外す代入は、本物の名指しのうち S が宣言するものだけに絞る。
func treeClaudeInputs(t *testing.T) ClaudeInputs {
	t.Helper()

	root := filepath.Join(buildTrees(t), "S")
	stmts, err := makedecl.Read(root)
	require.NoError(t, err)
	recipes, err := makedecl.Recipes(root)
	require.NoError(t, err)
	branches, err := branchdecl.Read(filepath.Join(root, branchdecl.File))
	require.NoError(t, err)
	info, err := ReadMake(stmts)
	require.NoError(t, err)
	declared := map[string]bool{}
	for _, tg := range info.targets {
		declared[tg.name] = true
	}
	var asks []AskTarget
	for _, a := range AskTargets() {
		if declared[a.Target] {
			asks = append(asks, a)
		}
	}
	unmask := map[string][]string{}
	for k, v := range UnmaskVars() {
		if declared[k] {
			unmask[k] = v
		}
	}
	verdicts, err := MakeVerdicts(info, recipes, asks, unmask)
	require.NoError(t, err)

	return ClaudeInputs{
		Ops: ops, Make: verdicts, Prefix: info.Prefix, Branches: branches, Asks: asks, Unmask: unmask, Hooks: hookTable,
	}
}

// readBaseline は、testdata/codex-baseline の凍結した Codex の rules をすべて読みます。
func readBaseline(t *testing.T) []CodexRule {
	t.Helper()

	var out []CodexRule
	for _, name := range []string{"git.rules", "github.rules", "local-safety.rules"} {
		b, err := os.ReadFile(filepath.Join("testdata", "codex-baseline", name))
		require.NoError(t, err)
		rules, err := ParseCodexRules(string(b))
		require.NoError(t, err, name)
		out = append(out, rules...)
	}

	return out
}
