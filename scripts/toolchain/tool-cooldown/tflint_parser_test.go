package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// openParser は、name の plugin block を attrs で開いた途中の状態を返す。
func openParser(name string, attrs map[string]string) *tflintParser {
	return &tflintParser{inBlock: true, name: name, attrs: attrs}
}

func Test_tflintParser_feed(t *testing.T) {
	t.Parallel()

	t.Run("空行とコメントの行は状態を変えない", func(t *testing.T) {
		t.Parallel()
		p := &tflintParser{}
		for _, line := range []string{"", "# a", "// b"} {
			require.NoError(t, p.feed(1, line))
		}
		assert.Equal(t, &tflintParser{}, p)
	})

	t.Run("/* を含む行は誤り", func(t *testing.T) {
		t.Parallel()
		err := (&tflintParser{}).feed(4, "/* plugin")
		require.ErrorIs(t, err, ErrInvalidTflint)
		assert.Contains(t, err.Error(), "4 行目")
	})

	t.Run("block の外では plugin block を開く", func(t *testing.T) {
		t.Parallel()
		p := &tflintParser{}
		require.NoError(t, p.feed(1, `plugin "aws" {`))
		assert.Equal(t, openParser("aws", map[string]string{}), p)
	})

	t.Run("block の中の } で block を閉じる", func(t *testing.T) {
		t.Parallel()
		p := openParser("terraform", map[string]string{})
		require.NoError(t, p.feed(3, "}"))
		assert.False(t, p.inBlock)
	})

	t.Run("block の中のほかの行は属性として読む", func(t *testing.T) {
		t.Parallel()
		p := openParser("aws", map[string]string{})
		require.NoError(t, p.feed(2, `version = "0.49.0"`))
		assert.Equal(t, map[string]string{"version": "0.49.0"}, p.attrs)
	})
}

func Test_tflintParser_open(t *testing.T) {
	t.Parallel()

	t.Run("plugin block の開始なら名前と空の属性で開く", func(t *testing.T) {
		t.Parallel()
		p := &tflintParser{}
		require.NoError(t, p.open(1, `plugin "aws" { # 開始`))
		assert.Equal(t, openParser("aws", map[string]string{}), p)
	})

	t.Run("plugin 以外の block は開かない", func(t *testing.T) {
		t.Parallel()
		p := &tflintParser{}
		require.NoError(t, p.open(1, "config {"))
		assert.False(t, p.inBlock)
	})

	t.Run("plugin で始まり開始の形でない行は誤り", func(t *testing.T) {
		t.Parallel()
		err := (&tflintParser{}).open(5, `plugin "aws"`)
		require.ErrorIs(t, err, ErrInvalidTflint)
		assert.Contains(t, err.Error(), "5 行目（plugin の開始）")
	})
}

func Test_tflintParser_close(t *testing.T) {
	t.Parallel()

	t.Run("検査の対象の plugin を tools へ足して閉じる", func(t *testing.T) {
		t.Parallel()
		p := openParser("aws", map[string]string{"source": "github.com/terraform-linters/r", "version": "0.49.0"})
		require.NoError(t, p.close(4))
		assert.False(t, p.inBlock)
		assert.Equal(t, []tool{{key: "github:terraform-linters/r", version: "0.49.0"}}, p.tools)
	})

	t.Run("source の無い plugin は足さずに閉じる", func(t *testing.T) {
		t.Parallel()
		p := openParser("terraform", map[string]string{"enabled": "true"})
		require.NoError(t, p.close(3))
		assert.False(t, p.inBlock)
		assert.Empty(t, p.tools)
	})

	t.Run("属性の誤りに閉じた行と plugin 名を添える", func(t *testing.T) {
		t.Parallel()
		err := openParser("aws", map[string]string{"source": "github.com/o/r"}).close(3)
		require.ErrorIs(t, err, ErrInvalidTflint)
		assert.Contains(t, err.Error(), `3 行目で閉じる plugin "aws"`)
	})
}

func Test_tflintParser_attribute(t *testing.T) {
	t.Parallel()

	t.Run("引用符の値と真偽値を属性へ足す", func(t *testing.T) {
		t.Parallel()
		p := openParser("aws", map[string]string{})
		require.NoError(t, p.attribute(2, `version = "0.49.0" # 固定`))
		require.NoError(t, p.attribute(3, "enabled = true"))
		assert.Equal(t, map[string]string{"version": "0.49.0", "enabled": ""}, p.attrs)
	})

	t.Run("属性の形でない行は誤り", func(t *testing.T) {
		t.Parallel()
		err := openParser("aws", map[string]string{}).attribute(2, "version 0.49.0")
		require.ErrorIs(t, err, ErrInvalidTflint)
		assert.Contains(t, err.Error(), `2 行目（plugin "aws" の中）`)
	})

	t.Run("重複する属性は誤り", func(t *testing.T) {
		t.Parallel()
		err := openParser("aws", map[string]string{"version": "0.49.0"}).attribute(3, `version = "0.50.0"`)
		require.ErrorIs(t, err, ErrInvalidTflint)
		assert.Contains(t, err.Error(), "version が重複しています")
	})
}
