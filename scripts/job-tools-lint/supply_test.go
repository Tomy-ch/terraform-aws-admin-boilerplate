package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_runPoints(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		f := &wfFile{Path: "w.yaml", Env: map[string]string{"A": "w", "B": "w"}}
		j := &wfJob{ID: "j", Env: map[string]string{"B": "j"}, Steps: []wfStep{
			{Run: "make first"},
			{Uses: setupMiseUses, With: map[string]string{"tools": "go aqua:open-policy-agent/opa"}},
			{Uses: setupGoPrefix + "abc"},
			{Uses: setupMiseUses, With: map[string]string{"tools": "shellcheck"}, If: "always()"},
			{Uses: setupMiseUses, With: map[string]string{"tools": "typos"}, ContinueOnError: "true"},
			{Run: "make second", Env: map[string]string{"C": "s"}},
		}}
		ps, err := runPoints(f, j)
		require.NoError(t, err)
		require.Len(t, ps, 2)
		assert.Empty(t, ps[0].Supplied, "後ろの step の供給は、前の run: に届かない")
		assert.Equal(t, map[string]bool{"mise": true, "go": true, "aqua:open-policy-agent/opa": true}, ps[1].Supplied,
			"if: と continue-on-error の step は確実な供給に数えない")
		assert.Equal(t, map[string]string{"A": "w", "B": "j", "C": "s"}, ps[1].Env, "step・job・workflow の順に近いものが勝つ")
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		f := &wfFile{Path: "w.yaml"}
		j := &wfJob{Steps: []wfStep{{Uses: setupMiseUses, With: map[string]string{"tools": "${{ inputs.tools }}"}}, {Run: "make x"}}}
		_, err := runPoints(f, j)
		require.ErrorIs(t, err, errSupply)
	})
}

func Test_stepSupplies(t *testing.T) {
	t.Parallel()
	got, err := stepSupplies("w", &wfStep{Uses: setupMiseUses, With: map[string]string{"tools": " go  node "}})
	require.NoError(t, err)
	assert.Equal(t, []string{"mise", "go", "node"}, got)
	got, err = stepSupplies("w", &wfStep{Uses: setupGoPrefix + "v6"})
	require.NoError(t, err)
	assert.Equal(t, []string{"go"}, got)
	got, err = stepSupplies("w", &wfStep{Uses: "actions/checkout@x"})
	require.NoError(t, err)
	assert.Empty(t, got)
	_, err = stepSupplies("w", &wfStep{Uses: setupMiseUses, With: map[string]string{"tools": "go ${{ x }}"}})
	require.ErrorIs(t, err, errSupply)
}

func Test_certain(t *testing.T) {
	t.Parallel()
	assert.True(t, certain(&wfStep{}))
	assert.True(t, certain(&wfStep{ContinueOnError: "false"}))
	assert.False(t, certain(&wfStep{If: "success()"}))
	assert.False(t, certain(&wfStep{ContinueOnError: "true"}))
	assert.False(t, certain(&wfStep{ContinueOnError: "${{ x }}"}))
}
