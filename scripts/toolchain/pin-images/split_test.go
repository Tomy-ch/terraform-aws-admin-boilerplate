package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_expandAlts(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("候補ごとに前後を付けて、候補の順に返す", func(t *testing.T) {
			t.Parallel()

			got, err := expandAlts("a.", []string{"yml", "yaml"}, "")

			require.NoError(t, err)
			assert.Equal(t, []string{"a.yml", "a.yaml"}, got)
		})

		t.Run("後ろに残る波括弧も展開する", func(t *testing.T) {
			t.Parallel()

			got, err := expandAlts("", []string{"a", "b"}, "/{c,d}")

			require.NoError(t, err)
			assert.Equal(t, []string{"a/c", "a/d", "b/c", "b/d"}, got)
		})

		t.Run("候補が無ければ空を返す", func(t *testing.T) {
			t.Parallel()

			got, err := expandAlts("a", nil, "b")

			require.NoError(t, err)
			assert.Empty(t, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("展開した候補の波括弧の対応が取れなければ弾く", func(t *testing.T) {
			t.Parallel()

			_, err := expandAlts("", []string{"a"}, "}")

			require.ErrorIs(t, err, errHookConfig)
			require.ErrorContains(t, err, braceMismatch+"a}")
		})
	})
}
