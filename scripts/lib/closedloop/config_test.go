package closedloop

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadConfig(t *testing.T) {
	t.Parallel()
	write := func(t *testing.T, body string) string {
		t.Helper()
		repo := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(repo, ".agents/closed-loop"), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(repo, ConfigFile), []byte(body), 0o600))
		return repo
	}
	t.Run("正しい設定を読む", func(t *testing.T) {
		t.Parallel()
		c, err := LoadConfig(write(t, testConfig))
		require.NoError(t, err)
		assert.Equal(t, []string{"planApprovedAt", "commitAt"}, c.Marks)
		assert.Equal(t, []Rule{{Signal: "toolFailures", Min: 1, Label: "feedback/tooling"}}, c.Rules)
	})
	t.Run("無いか解釈できない設定は ErrConfig", func(t *testing.T) {
		t.Parallel()
		_, err := LoadConfig(t.TempDir())
		require.ErrorIs(t, err, ErrConfig)
		for _, body := range []string{
			`{`,
			`{"marks":["commitAt"],"rules":[{"signal":"toolFailures","min":1,"label":"feedback/x"}],"extra":1}`,
		} {
			_, err := LoadConfig(write(t, body))
			require.ErrorIs(t, err, ErrConfig, body)
		}
	})
}

func TestConfig_validate(t *testing.T) {
	t.Parallel()
	ok := Rule{Signal: "toolFailures", Min: 1, Label: "feedback/tooling"}
	require.NoError(t, Config{Marks: []string{"commitAt"}, Rules: []Rule{ok}}.validate())
	for name, c := range map[string]Config{
		"段が空":         {Rules: []Rule{ok}},
		"規則が空":        {Marks: []string{"commitAt"}},
		"段の形":         {Marks: []string{"commit"}, Rules: []Rule{ok}},
		"段の重複":        {Marks: []string{"commitAt", "commitAt"}, Rules: []Rule{ok}},
		"知らない件数":      {Marks: []string{"commitAt"}, Rules: []Rule{{Signal: "x", Min: 1, Label: "feedback/a"}}},
		"min が0":      {Marks: []string{"commitAt"}, Rules: []Rule{{Signal: "interrupts", Min: 0, Label: "feedback/a"}}},
		"feedback の外": {Marks: []string{"commitAt"}, Rules: []Rule{{Signal: "interrupts", Min: 1, Label: "bug"}}},
		"分類の無い label": {Marks: []string{"commitAt"}, Rules: []Rule{{Signal: "interrupts", Min: 1, Label: "feedback"}}},
	} {
		t.Run(name+"は ErrConfig", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, c.validate(), ErrConfig)
		})
	}
}
