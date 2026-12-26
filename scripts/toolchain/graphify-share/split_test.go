package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_decodeArtifactPages(t *testing.T) {
	t.Parallel()

	t.Run("頁をまたいで artifact をすべて返す", func(t *testing.T) {
		t.Parallel()

		out := `{"total_count":2,"artifacts":[{"id":1,"name":"a","expired":false}]}` + "\n" + `{"total_count":2,"artifacts":[{"id":7,"name":"b","expired":true}]}`
		got, err := decodeArtifactPages([]byte(out))
		require.NoError(t, err)
		assert.Equal(t, []listedArtifact{{ID: 1, Name: new("a"), Expired: new(false)}, {ID: 7, Name: new("b"), Expired: new(true)}}, got)
	})

	t.Run("総数が 0 の頁なら空を返す", func(t *testing.T) {
		t.Parallel()

		got, err := decodeArtifactPages([]byte(`{"total_count":0,"artifacts":[]}`))
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	bad := map[string]string{
		"空の応答":          ``,
		"読めない応答":        `[`,
		"総数と件数が合わない":    `{"total_count":2,"artifacts":[{"id":1,"name":"a","expired":false}]}`,
		"頁の形の崩れ":        `{"total_count":0}`,
		"正しい頁の後ろに余分な字句": `{"total_count":1,"artifacts":[{"id":7,"name":"b","expired":false}]}]`,
	}
	for name, out := range bad {
		t.Run(name+"は errBadResponse で落とす", func(t *testing.T) {
			t.Parallel()

			_, err := decodeArtifactPages([]byte(out))
			require.ErrorIs(t, err, errBadResponse)
		})
	}
}

func Test_checkArtifactPage(t *testing.T) {
	t.Parallel()

	page := func(total int, ids ...int64) artifactPage {
		arts := []listedArtifact{}
		for _, id := range ids {
			arts = append(arts, listedArtifact{ID: id, Name: new("a"), Expired: new(false)})
		}

		return artifactPage{TotalCount: &total, Artifacts: &arts}
	}

	t.Run("正しい頁なら成功し、読んだ ID を書き足す", func(t *testing.T) {
		t.Parallel()

		seen := map[int64]bool{1: true}
		require.NoError(t, checkArtifactPage(page(3, 2, 3), 3, seen))
		assert.Equal(t, map[int64]bool{1: true, 2: true, 3: true}, seen)
	})

	t.Run("最初の頁は総数を照らさない", func(t *testing.T) {
		t.Parallel()

		assert.NoError(t, checkArtifactPage(page(5, 1), -1, map[int64]bool{}))
	})

	two := 2
	bad := map[string]struct {
		page  artifactPage
		total int
		seen  map[int64]bool
	}{
		"total_count が欠ける":    {artifactPage{Artifacts: &[]listedArtifact{}}, -1, map[int64]bool{}},
		"artifacts が欠ける":      {artifactPage{TotalCount: &two}, -1, map[int64]bool{}},
		"総数が負":                {page(-1), -1, map[int64]bool{}},
		"前の頁と総数が違う":           {page(2, 1), 3, map[int64]bool{}},
		"ID の無い artifact":     {page(1, 0), -1, map[int64]bool{}},
		"名前の無い artifact":      {artifactPage{TotalCount: new(1), Artifacts: &[]listedArtifact{{ID: 1, Expired: new(false)}}}, -1, map[int64]bool{}},
		"失効の有無の無い artifact":   {artifactPage{TotalCount: new(1), Artifacts: &[]listedArtifact{{ID: 1, Name: new("a")}}}, -1, map[int64]bool{}},
		"既に読んだ ID の artifact": {page(1, 7), -1, map[int64]bool{7: true}},
	}
	for name, tc := range bad {
		t.Run(name+"は errBadResponse で落とす", func(t *testing.T) {
			t.Parallel()

			require.ErrorIs(t, checkArtifactPage(tc.page, tc.total, tc.seen), errBadResponse)
		})
	}
}
