package agentrules

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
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
