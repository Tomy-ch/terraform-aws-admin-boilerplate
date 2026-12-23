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

// fixture は、testdata/verdicts.jsonl の1件。期待は人が書き、宣言から作らない。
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
	// GuardID は、guard が deny か ask を返す件で、その判定を決める行の ID（make と読めない入力は guard の決まった ID）。
	GuardID string `json:"guard_id"`
	// GuardUnknown は、判定が行の Unknown（要る語が字面で決まらない）から来ること。
	GuardUnknown bool `json:"guard_unknown"`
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
		checkFixture(t, fx)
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
	for _, name := range []string{"git.rules", "github.rules", "local-safety.rules", "rtk.rules"} {
		b, err := os.ReadFile(filepath.Join("testdata", "codex-baseline", name))
		require.NoError(t, err)
		rules, err := ParseCodexRules(string(b))
		require.NoError(t, err, name)
		out = append(out, rules...)
	}

	return out
}

// checkFixture は、fixture の1件の形を確かめます。道具の名前・木の名前・判定の値の誤記で、検査の対象から黙って外れる行を拒む。
func checkFixture(t *testing.T, fx fixture) {
	t.Helper()

	trees := map[string]bool{"S": true, "T": true, "B": true, "E": true}
	claude := map[Verdict]bool{None: true, Allow: true, Ask: true, Deny: true}
	switch fx.Tool {
	case "Bash":
		require.NotEmpty(t, fx.Command, fx.Note)
		require.Empty(t, fx.Path, fx.Note)
		require.Contains(t, []Verdict{None, Forbidden}, fx.CodexNow, fx.Note)
		if fx.CodexAfter != "" {
			require.Contains(t, []Verdict{None, Forbidden}, fx.CodexAfter, fx.Note)
		}
	case "Edit":
		require.NotEmpty(t, fx.Path, fx.Note)
		require.Empty(t, fx.Command, fx.Note)
		require.Empty(t, fx.CodexNow, fx.Note)
		require.Empty(t, fx.GuardID, fx.Note)
	default:
		require.Failf(t, "知らない道具", "%s: %q", fx.Note, fx.Tool)
	}
	for _, v := range []Verdict{fx.ClaudeStatic, fx.Guard, fx.Combined, fx.NoGuard} {
		require.True(t, claude[v], "%s: 知らない判定 %q", fx.Note, v)
	}
	require.NotEqual(t, Allow, fx.Guard, fx.Note)
	for _, tr := range fx.Trees {
		require.True(t, trees[tr], "%s: 知らない木 %q", fx.Note, tr)
	}
	for _, tr := range []string{"T", "B", "E"} {
		if strings.Contains(fx.Command, "../"+tr) {
			require.True(t, contains(fx.Trees, tr), "%s: コマンドが指す木 %s が trees に無い", fx.Note, tr)
		}
	}
	cwdTree, _, _ := strings.Cut(fx.Cwd, "/")
	require.True(t, cwdTree == "S" || contains(fx.Trees, cwdTree), "%s: cwd の木 %q が trees に無い", fx.Note, cwdTree)
	require.Equal(t, fx.GuardID != "", fx.Guard == Deny || fx.Guard == Ask, "%s: guard_id は guard が deny か ask の件だけが持つ", fx.Note)
	require.False(t, fx.GuardUnknown && fx.GuardID == "", "%s: guard_unknown は guard_id を持つ件だけが持つ", fx.Note)
}
