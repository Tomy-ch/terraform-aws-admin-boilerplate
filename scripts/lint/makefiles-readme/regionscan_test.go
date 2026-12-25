package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	beginGo = "<!-- BEGIN_MAKE_TARGETS go/ -->"
	endGo   = "<!-- END_MAKE_TARGETS go/ -->"
)

// goSection は、「領域ごとの節」の `go/` の節の中にいる状態を返します。
func goSection(lines []string) *regionScan {
	return &regionScan{lines: lines, done: map[string]bool{}, inArea: true, sectionKey: "go/"}
}

func Test_regionScan_line(t *testing.T) {
	t.Parallel()

	t.Run("コードフェンスの中の印の候補は errMarker を返す", func(t *testing.T) {
		t.Parallel()

		s := goSection(nil)
		require.ErrorIs(t, s.line(0, beginGo, true), errMarker)
	})

	t.Run("コードフェンスの外の見出しは節を進める", func(t *testing.T) {
		t.Parallel()

		s := goSection(nil)
		require.NoError(t, s.line(0, "## 別", false))
		assert.False(t, s.inArea)
		assert.Empty(t, s.sectionKey)
	})

	t.Run("コードフェンスの中の見出しは節を進めない", func(t *testing.T) {
		t.Parallel()

		s := goSection(nil)
		require.NoError(t, s.line(0, "## 別", true))
		assert.True(t, s.inArea)
		assert.Equal(t, "go/", s.sectionKey)
	})

	t.Run("印の候補の無い散文は何もしない", func(t *testing.T) {
		t.Parallel()

		s := goSection(nil)
		require.NoError(t, s.line(0, "散文", false))
		assert.Nil(t, s.open)
	})

	t.Run("印は区間を開く", func(t *testing.T) {
		t.Parallel()

		s := goSection(nil)
		require.NoError(t, s.line(3, beginGo, false))
		assert.Equal(t, &region{key: "go/", begin: 3}, s.open)
	})
}

func Test_regionScan_heading(t *testing.T) {
	t.Parallel()

	t.Run("見出しの行の印の候補は errMarker を返す", func(t *testing.T) {
		t.Parallel()

		s := goSection(nil)
		require.ErrorIs(t, s.heading(0, "## "+beginGo, "##", beginGo, true), errMarker)
	})

	t.Run("区間が開いたままの見出しは errRegion を返す", func(t *testing.T) {
		t.Parallel()

		s := goSection(nil)
		s.open = &region{key: "go/"}
		require.ErrorIs(t, s.heading(0, "### 直下", "###", rootHeading, false), errRegion)
	})

	t.Run("`###` の見出しは節のディレクトリを読む", func(t *testing.T) {
		t.Parallel()

		s := goSection(nil)
		require.NoError(t, s.heading(0, "### 直下", "###", rootHeading, false))
		assert.Equal(t, rootKey, s.sectionKey)
		assert.True(t, s.inArea)
	})

	t.Run("「領域ごとの節」の `##` の見出しは領域に入り、節を空にする", func(t *testing.T) {
		t.Parallel()

		s := &regionScan{done: map[string]bool{}, sectionKey: "go/"}
		require.NoError(t, s.heading(0, "## "+areaHeading, "##", areaHeading, false))
		assert.True(t, s.inArea)
		assert.Empty(t, s.sectionKey)
	})

	t.Run("ほかの `#` の見出しは領域を出る", func(t *testing.T) {
		t.Parallel()

		s := goSection(nil)
		require.NoError(t, s.heading(0, "# "+areaHeading, "#", areaHeading, false))
		assert.False(t, s.inArea)
		assert.Empty(t, s.sectionKey)
	})
}

func Test_regionScan_marker(t *testing.T) {
	t.Parallel()

	t.Run("BEGIN と END の対は、区間を regions に足して閉じる", func(t *testing.T) {
		t.Parallel()

		lines := []string{beginGo, endGo}
		s := goSection(lines)
		require.NoError(t, s.marker(0, beginGo))
		require.NoError(t, s.marker(1, endGo))
		assert.Equal(t, []region{{key: "go/", begin: 0, end: 1}}, s.regions)
		assert.True(t, s.done["go/"])
		assert.Nil(t, s.open)
	})

	t.Run("印の形に当たらなければ errMarker を返す", func(t *testing.T) {
		t.Parallel()

		require.ErrorIs(t, goSection(nil).marker(0, "<!-- BEGIN_MAKE_TARGETS -->"), errMarker)
	})

	t.Run("領域の外の印は errRegion を返す", func(t *testing.T) {
		t.Parallel()

		s := goSection(nil)
		s.inArea = false
		err := s.marker(2, beginGo)
		require.ErrorIs(t, err, errRegion)
		assert.True(t, strings.HasPrefix(err.Error(), "3 行目: 区間 go/ が「"+areaHeading+"」の `###` の節の外にあります"), err.Error())
	})

	t.Run("見出しの対応しない節の印は errRegion を返す", func(t *testing.T) {
		t.Parallel()

		s := goSection(nil)
		s.sectionKey = "docker/"
		err := s.marker(2, beginGo)
		require.ErrorIs(t, err, errRegion)
		assert.True(t, strings.HasPrefix(err.Error(), "3 行目: 区間 go/ が、見出しの対応する節 docker/ の中にあります"), err.Error())
	})

	t.Run("入れ子の BEGIN は errRegion を返す", func(t *testing.T) {
		t.Parallel()

		s := goSection(nil)
		s.open = &region{key: "go/"}
		err := s.marker(1, beginGo)
		require.ErrorIs(t, err, errRegion)
		assert.True(t, strings.HasPrefix(err.Error(), "2 行目: 区間 go/ の BEGIN が入れ子です"), err.Error())
	})

	t.Run("同じディレクトリの2つ目の区間は errRegion を返す", func(t *testing.T) {
		t.Parallel()

		s := goSection(nil)
		s.done["go/"] = true
		err := s.marker(2, beginGo)
		require.ErrorIs(t, err, errRegion)
		assert.True(t, strings.HasPrefix(err.Error(), "3 行目: 区間 go/ が2つ目です"), err.Error())
	})

	t.Run("BEGIN の無い END は errRegion を返す", func(t *testing.T) {
		t.Parallel()

		err := goSection(nil).marker(2, endGo)
		require.ErrorIs(t, err, errRegion)
		assert.True(t, strings.HasPrefix(err.Error(), "3 行目: 区間 go/ の END に対応する BEGIN がありません"), err.Error())
	})

	t.Run("生成の形でない中身を閉じる END は errRegion を返し、区間を足さない", func(t *testing.T) {
		t.Parallel()

		lines := []string{beginGo, "人の散文", endGo}
		s := goSection(lines)
		require.NoError(t, s.marker(0, beginGo))
		err := s.marker(2, endGo)
		require.ErrorIs(t, err, errRegion)
		assert.ErrorContains(t, err, "区間 go/ の中身が生成した表の見出しで始まりません")
		assert.Empty(t, s.regions)
	})
}
