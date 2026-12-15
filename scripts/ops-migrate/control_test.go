package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_readControl(t *testing.T) {
	t.Parallel()

	t.Run("制御ファイルを読む", func(t *testing.T) {
		t.Parallel()

		dir, name := writeControl(t, soundControl)
		c, err := readControl(filepath.Join(dir, name))
		require.NoError(t, err)
		assert.Equal(t, "read-key", c.Rules[0].ID)
	})

	t.Run("ファイルが無ければ errRead", func(t *testing.T) {
		t.Parallel()

		_, err := readControl(filepath.Join(t.TempDir(), "none.json"))
		require.ErrorIs(t, err, errRead)
		assert.Contains(t, err.Error(), "none.json")
	})

	t.Run("解釈できなければ errShape", func(t *testing.T) {
		t.Parallel()

		dir, name := writeControl(t, `{`)
		_, err := readControl(filepath.Join(dir, name))
		require.ErrorIs(t, err, errShape)
	})
}

func Test_decodeControl(t *testing.T) {
	t.Parallel()

	t.Run("必須と任意の項目を読む", func(t *testing.T) {
		t.Parallel()

		c, err := decodeControl([]byte(`{"version":1,"rules":[{"id":"a","match":["sns","delete-topic","--topic-arn","*"],
			"action":"approve","reason":"r","phase":"apply","env":["sandbox"],"expires":"2027-01-01T00:00:00Z"}]}`))
		require.NoError(t, err)
		assert.Equal(t, control{Version: 1, Rules: []rule{{
			ID: "a", Match: []string{"sns", "delete-topic", "--topic-arn", "*"}, Action: "approve", Reason: "r",
			Phase: "apply", Env: []string{"sandbox"}, Expires: "2027-01-01T00:00:00Z",
		}}}, c)
	})

	t.Run("省いた env は nil で、空の配列の env は空のまま残す", func(t *testing.T) {
		t.Parallel()

		c, err := decodeControl([]byte(`{"version":1,"rules":[
			{"id":"a","match":["kms","describe-key"],"action":"deny","reason":"r"},
			{"id":"b","match":["kms","describe-key"],"action":"deny","reason":"r","env":[]}]}`))
		require.NoError(t, err)
		assert.Nil(t, c.Rules[0].Env)
		assert.NotNil(t, c.Rules[1].Env)
		assert.Empty(t, c.Rules[1].Env)
	})

	t.Run("rules が空の配列なら0件のまま読む（0件は検査が落とす）", func(t *testing.T) {
		t.Parallel()

		c, err := decodeControl([]byte(`{"version":1,"rules":[]}`))
		require.NoError(t, err)
		assert.Empty(t, c.Rules)
	})

	for name, src := range map[string]string{
		"空の入力":          ``,
		"JSON として読めない":  `{"version":1,`,
		"最上位がオブジェクトでない": `[]`,
		"最上位の未知の項目":     `{"version":1,"rules":[],"extra":1}`,
		"ルールの未知の項目":     `{"version":1,"rules":[{"id":"a","match":["kms","x"],"action":"deny","reason":"r","note":"n"}]}`,
		"最上位の重複した鍵":     `{"version":1,"version":1,"rules":[]}`,
		"ルールの重複した鍵":     `{"version":1,"rules":[{"id":"a","id":"a","match":["kms","x"],"action":"deny","reason":"r"}]}`,
		"version の欠け":   `{"rules":[]}`,
		"rules の欠け":     `{"version":1}`,
		"rules が null":  `{"version":1,"rules":null}`,
		"id の欠け":        `{"version":1,"rules":[{"match":["kms","x"],"action":"deny","reason":"r"}]}`,
		"match の欠け":     `{"version":1,"rules":[{"id":"a","action":"deny","reason":"r"}]}`,
		"action の欠け":    `{"version":1,"rules":[{"id":"a","match":["kms","x"],"reason":"r"}]}`,
		"reason の欠け":    `{"version":1,"rules":[{"id":"a","match":["kms","x"],"action":"deny"}]}`,
		"reason が null": `{"version":1,"rules":[{"id":"a","match":["kms","x"],"action":"deny","reason":null}]}`,
		"値の型が違う":        `{"version":"1","rules":[]}`,
		"値の後に余分な内容がある":  `{"version":1,"rules":[]} {}`,
	} {
		t.Run(name+"なら errShape", func(t *testing.T) {
			t.Parallel()

			_, err := decodeControl([]byte(src))
			require.ErrorIs(t, err, errShape)
		})
	}
}

func Test_scanKeys(t *testing.T) {
	t.Parallel()

	for name, src := range map[string]string{
		"スカラー":         `1`,
		"重複の無い入れ子":     `{"a":{"b":[{"c":1},{"c":2}]},"d":[1,[2]]}`,
		"別のオブジェクトの同じ鍵": `[{"a":1},{"a":2}]`,
	} {
		t.Run(name+"は通る", func(t *testing.T) {
			t.Parallel()

			require.NoError(t, scanKeys(json.NewDecoder(bytes.NewReader([]byte(src))), "$"))
		})
	}

	for name, c := range map[string]struct{ src, path string }{
		"最上位の重複":   {`{"a":1,"a":2}`, `$: 鍵 "a"`},
		"配列の中の重複":  {`{"r":[{"x":1},{"y":1,"y":2}]}`, `$.r[1]: 鍵 "y"`},
		"深い入れ子の重複": {`{"a":{"b":{"c":1,"c":1}}}`, `$.a.b: 鍵 "c"`},
	} {
		t.Run(name+"は errShape で位置を名指す", func(t *testing.T) {
			t.Parallel()

			err := scanKeys(json.NewDecoder(bytes.NewReader([]byte(c.src))), "$")
			require.ErrorIs(t, err, errShape)
			assert.Contains(t, err.Error(), c.path)
		})
	}

	for name, src := range map[string]string{
		"空":          ``,
		"閉じない配列":     `[1,`,
		"閉じないオブジェクト": `{"a":1`,
		"鍵の後の値が無い":   `{"a":}`,
	} {
		t.Run(name+"は errShape", func(t *testing.T) {
			t.Parallel()

			require.ErrorIs(t, scanKeys(json.NewDecoder(bytes.NewReader([]byte(src))), "$"), errShape)
		})
	}
}

func Test_deref(t *testing.T) {
	t.Parallel()

	t.Run("nil は空、値はそのまま", func(t *testing.T) {
		t.Parallel()

		s := "plan"
		assert.Empty(t, deref(nil))
		assert.Equal(t, "plan", deref(&s))
	})
}

func Test_derefSlice(t *testing.T) {
	t.Parallel()

	t.Run("nil は nil、空の配列は空のまま、値はそのまま", func(t *testing.T) {
		t.Parallel()

		empty, one := []string{}, []string{"dev"}
		assert.Nil(t, derefSlice(nil))
		assert.NotNil(t, derefSlice(&empty))
		assert.Equal(t, []string{"dev"}, derefSlice(&one))
	})
}
