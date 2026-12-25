package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_numstatEntry(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		tok      string
		rest     [][]byte
		wantKind fileKind
		wantSkip int
	}{
		"行の変更があるテキストは fileText":                          {"1\t0\ta", nil, fileText, 0},
		"行の変更が無いテキストは fileNone":                          {"0\t0\ta", nil, fileNone, 0},
		"バイナリは fileOpen":                                 {"-\t-\ta", nil, fileOpen, 0},
		"行の変更の無い rename は fileOpen で、path の2つの区切りを読み飛ばす": {"0\t0\t", [][]byte{[]byte("old"), []byte("new")}, fileOpen, 2},
		"行の変更のある rename は fileText で、path の2つの区切りを読み飛ばす": {"2\t1\t", [][]byte{[]byte("old"), []byte("new")}, fileText, 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			kind, skip, err := numstatEntry(c.tok, c.rest)
			require.NoError(t, err)
			assert.Equal(t, c.wantKind, kind)
			assert.Equal(t, c.wantSkip, skip)
		})
	}

	for name, c := range map[string]struct {
		tok  string
		rest [][]byte
	}{
		"列が3つでない":                 {"1\t0", nil},
		"行数の列が数でない":               {"x\t0\ta", nil},
		"rename の path の区切りが足りない": {"0\t0\t", [][]byte{[]byte("old")}},
		"rename の path が空":        {"0\t0\t", [][]byte{[]byte("old"), {}}},
	} {
		t.Run(name+"なら errNumstat を返す", func(t *testing.T) {
			t.Parallel()
			_, _, err := numstatEntry(c.tok, c.rest)
			require.ErrorIs(t, err, errNumstat)
		})
	}
}

func Test_commitTally_begin(t *testing.T) {
	t.Parallel()

	t.Run("最初の commit では何も数えない", func(t *testing.T) {
		t.Parallel()
		var c commitTally
		c.begin()
		assert.True(t, c.seen)
		assert.Equal(t, [2]int{0, 0}, [2]int{c.must, c.maybe})
	})

	t.Run("前の commit があれば、それを数えてから区別を空にする", func(t *testing.T) {
		t.Parallel()
		c := commitTally{seen: true, hasText: true}
		c.begin()
		assert.Equal(t, 1, c.must)
		assert.False(t, c.hasText)
	})
}

func Test_commitTally_mark(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		kind               fileKind
		wantText, wantOpen bool
	}{
		"fileText はテキストの変更を記す":  {fileText, true, false},
		"fileOpen は決められないことを記す": {fileOpen, false, true},
		"fileNone は何も記さない":      {fileNone, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var tally commitTally
			tally.mark(c.kind)
			assert.Equal(t, c.wantText, tally.hasText)
			assert.Equal(t, c.wantOpen, tally.hasOpen)
		})
	}
}

func Test_commitTally_flush(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		tally               commitTally
		wantMust, wantMaybe int
	}{
		"テキストの変更があれば must に数える":     {commitTally{hasText: true, hasOpen: true}, 1, 0},
		"決められないファイルだけなら maybe に数える": {commitTally{hasOpen: true}, 0, 1},
		"どちらも無ければ数えない":              {commitTally{}, 0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tally := c.tally
			tally.flush()
			assert.Equal(t, [2]int{c.wantMust, c.wantMaybe}, [2]int{tally.must, tally.maybe})
			assert.False(t, tally.hasText)
			assert.False(t, tally.hasOpen)
		})
	}
}

func Test_commitTally_result(t *testing.T) {
	t.Parallel()

	t.Run("commit が無ければ 0, 0 を返す", func(t *testing.T) {
		t.Parallel()
		c := commitTally{hasText: true}
		must, maybe := c.result()
		assert.Equal(t, [2]int{0, 0}, [2]int{must, maybe})
	})

	t.Run("最後の commit を数えて返す", func(t *testing.T) {
		t.Parallel()
		c := commitTally{seen: true, hasOpen: true, must: 2}
		must, maybe := c.result()
		assert.Equal(t, [2]int{2, 1}, [2]int{must, maybe})
	})
}
