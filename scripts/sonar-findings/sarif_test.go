package main

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_sarifJSON(t *testing.T) {
	t.Parallel()

	t.Run("重大度を level へ写し、rule を重ねずに並べ、行の無い所見と位置の無い所見も書く", func(t *testing.T) {
		t.Parallel()
		got, err := sarifJSON([]finding{
			{rule: "go:S3776", message: "a", severity: sevBlocker, file: "x.go", line: 4},
			{rule: "go:S3776", message: "b", severity: sevHigh, file: "x.go", line: 9},
			{rule: "go:S1", message: "c", severity: sevMedium, file: "y.go"},
			{rule: "go:S0", message: "d", severity: sevLow},
			{rule: "go:S0", message: "e", severity: sevInfo},
		})
		require.NoError(t, err)
		var doc sarifLog
		require.NoError(t, json.Unmarshal(got, &doc))
		assert.Equal(t, "2.1.0", doc.Version)
		require.Len(t, doc.Runs, 1)
		assert.Equal(t, "SonarCloud", doc.Runs[0].Tool.Driver.Name)
		assert.Equal(t, []sarifRule{{ID: "go:S0"}, {ID: "go:S1"}, {ID: "go:S3776"}}, doc.Runs[0].Tool.Driver.Rules)
		levels := make([]string, 0, len(doc.Runs[0].Results))
		for _, r := range doc.Runs[0].Results {
			levels = append(levels, r.Level)
		}
		assert.Equal(t, []string{"error", "error", "warning", "note", "note"}, levels)
		res := doc.Runs[0].Results
		require.Len(t, res[0].Locations, 1)
		assert.Equal(t, "x.go", res[0].Locations[0].PhysicalLocation.ArtifactLocation.URI)
		assert.Equal(t, &sarifRegion{StartLine: 4}, res[0].Locations[0].PhysicalLocation.Region)
		require.Len(t, res[2].Locations, 1)
		assert.Nil(t, res[2].Locations[0].PhysicalLocation.Region)
		assert.Empty(t, res[3].Locations)
		assert.Equal(t, "d", res[3].Message.Text)

		var raw map[string]any
		require.NoError(t, json.Unmarshal(got, &raw))
		ids := []any{}
		for _, r := range raw["runs"].([]any)[0].(map[string]any)["results"].([]any) {
			ids = append(ids, r.(map[string]any)["ruleId"])
		}
		assert.Equal(t, []any{"go:S3776", "go:S3776", "go:S1", "go:S0", "go:S0"}, ids)
	})

	t.Run("ファイル名の # と ? を escape して書く", func(t *testing.T) {
		t.Parallel()
		got, err := sarifJSON([]finding{{rule: "r", message: "m", severity: sevLow, file: "docs/a#b?.md", line: 1}})
		require.NoError(t, err)
		assert.Contains(t, string(got), `"uri": "docs/a%23b%3F.md"`)
	})

	t.Run("所見0件でも results を空の配列で書く", func(t *testing.T) {
		t.Parallel()
		got, err := sarifJSON(nil)
		require.NoError(t, err)
		var raw map[string]any
		require.NoError(t, json.Unmarshal(got, &raw))
		run := raw["runs"].([]any)[0].(map[string]any)
		assert.Equal(t, []any{}, run["results"])
		assert.Equal(t, []any{}, run["tool"].(map[string]any)["driver"].(map[string]any)["rules"])
	})
}

func Test_relURI(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct{ in, want string }{
		"区切りを保ち、そのままでよい要素は変えない": {"scripts/a/main.go", "scripts/a/main.go"},
		"# と ? と空白を escape する":  {"a b/c#d?.go", "a%20b/c%23d%3F.go"},
		"先頭の要素の : をスキームと読ませない":  {"a:b.go", "a%3Ab.go"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, relURI(c.in))
		})
	}
}
