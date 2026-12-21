package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/ghactions"
)

func Test_soleOpen(t *testing.T) {
	t.Parallel()

	pullsWorld := func(ps ...map[string]any) *world {
		w := okWorld(env, "develop", tipSHA)
		w.pulls = append([]map[string]any{}, ps...)
		return w
	}

	t.Run("対象だけが open で、今の head が判定する head なら数 1 で通す", func(t *testing.T) {
		t.Parallel()
		n, err := soleOpen(pullsWorld(openPull(testPR, otherTip, "develop", false)).api(), "develop", testPR, otherTip)
		require.NoError(t, err)
		assert.Equal(t, 1, n)
	})

	t.Run("対象が draft でも、ほかが無ければ通す", func(t *testing.T) {
		t.Parallel()
		n, err := soleOpen(pullsWorld(openPull(testPR, otherTip, "develop", true)).api(), "develop", testPR, otherTip)
		require.NoError(t, err)
		assert.Equal(t, 1, n)
	})

	t.Run("同じ宛先にほかの open な Pull Request が在れば、draft でも拒み、その番号を出す", func(t *testing.T) {
		t.Parallel()
		for _, draft := range []bool{false, true} {
			w := pullsWorld(openPull(testPR, otherTip, "develop", false), openPull(34, tipSHA, "develop", draft))
			n, err := soleOpen(w.api(), "develop", testPR, otherTip)
			require.ErrorIs(t, err, errNotSole, "draft=%t", draft)
			assert.Contains(t, err.Error(), "[34]")
			assert.Equal(t, 2, n, "読み切った数は出す")
		}
	})

	t.Run("対象が一覧に無ければ拒む", func(t *testing.T) {
		t.Parallel()
		n, err := soleOpen(pullsWorld(openPull(34, otherTip, "develop", false)).api(), "develop", testPR, otherTip)
		require.ErrorIs(t, err, errNotSole)
		assert.Equal(t, 1, n)
		assert.Contains(t, err.Error(), "一覧にありません", "head の違いとは分けて報せる")
		n, err = soleOpen(pullsWorld().api(), "develop", testPR, otherTip)
		require.ErrorIs(t, err, errNotSole, "一覧が空でも対象が無いので拒む")
		assert.Zero(t, n)
	})

	t.Run("対象の今の head が判定する head と違えば拒む", func(t *testing.T) {
		t.Parallel()
		n, err := soleOpen(pullsWorld(openPull(testPR, tipSHA, "develop", false)).api(), "develop", testPR, otherTip)
		require.ErrorIs(t, err, errNotSole)
		assert.Equal(t, 1, n)
	})

	t.Run("次頁が在れば、数を -1 として読めない誤り", func(t *testing.T) {
		t.Parallel()
		w := pullsWorld(openPull(testPR, otherTip, "develop", false))
		w.pullsNext = testBase + "/pulls?page=2"
		n, err := soleOpen(w.api(), "develop", testPR, otherTip)
		require.ErrorIs(t, err, ghactions.ErrAPI)
		require.NotErrorIs(t, err, errNotSole)
		assert.Equal(t, -1, n)
	})

	t.Run("一覧を読めなければ読めない誤り", func(t *testing.T) {
		t.Parallel()
		w := pullsWorld(openPull(testPR, otherTip, "develop", false))
		w.broken = map[string]bool{"/pulls": true}
		n, err := soleOpen(w.api(), "develop", testPR, otherTip)
		require.ErrorIs(t, err, ghactions.ErrAPI)
		assert.Equal(t, -1, n)
	})

	for name, p := range map[string]map[string]any{
		"base が問いの宛先と違う":    openPull(34, tipSHA, "staging", false),
		"state が open でない":  {"number": 34, "state": "closed", "head": map[string]any{"sha": tipSHA}, "base": map[string]any{"ref": "develop"}},
		"head が完全な SHA でない": openPull(34, "abc", "develop", false),
		"base の ref が無い":    {"number": 34, "state": "open", "head": map[string]any{"sha": tipSHA}, "base": map[string]any{}},
		"state が無い":         {"number": 34, "head": map[string]any{"sha": tipSHA}, "base": map[string]any{"ref": "develop"}},
		"head の sha が無い":    {"number": 34, "state": "open", "head": map[string]any{}, "base": map[string]any{"ref": "develop"}},
		"番号が無い":             {"state": "open", "head": map[string]any{"sha": tipSHA}, "base": map[string]any{"ref": "develop"}},
	} {
		t.Run("記録の "+name+"なら、数を -1 として読めない誤り", func(t *testing.T) {
			t.Parallel()
			n, err := soleOpen(pullsWorld(openPull(testPR, otherTip, "develop", false), p).api(), "develop", testPR, otherTip)
			require.ErrorIs(t, err, ghactions.ErrAPI)
			assert.Equal(t, -1, n)
		})
	}

	t.Run("同じ番号が2度現れれば、対象でもほかでも読めない誤り", func(t *testing.T) {
		t.Parallel()
		for _, n := range []int{testPR, 34} {
			w := pullsWorld(openPull(testPR, otherTip, "develop", false), openPull(n, otherTip, "develop", false), openPull(n, otherTip, "develop", false))
			got, err := soleOpen(w.api(), "develop", testPR, otherTip)
			require.ErrorIs(t, err, ghactions.ErrAPI, "#%d", n)
			assert.Equal(t, -1, got)
		}
	})
}
