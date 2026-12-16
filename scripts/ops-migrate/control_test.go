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
		"空の入力":                ``,
		"JSON として読めない":        `{"version":1,`,
		"最上位がオブジェクトでない":       `[]`,
		"最上位の未知の項目":           `{"version":1,"rules":[],"extra":1}`,
		"ルールの未知の項目":           `{"version":1,"rules":[{"id":"a","match":["kms","x"],"action":"deny","reason":"r","note":"n"}]}`,
		"最上位の重複した鍵":           `{"version":1,"version":1,"rules":[]}`,
		"ルールの重複した鍵":           `{"version":1,"rules":[{"id":"a","id":"a","match":["kms","x"],"action":"deny","reason":"r"}]}`,
		"version の欠け":         `{"rules":[]}`,
		"rules の欠け":           `{"version":1}`,
		"rules が null":        `{"version":1,"rules":null}`,
		"id の欠け":              `{"version":1,"rules":[{"match":["kms","x"],"action":"deny","reason":"r"}]}`,
		"match の欠け":           `{"version":1,"rules":[{"id":"a","action":"deny","reason":"r"}]}`,
		"action の欠け":          `{"version":1,"rules":[{"id":"a","match":["kms","x"],"reason":"r"}]}`,
		"reason の欠け":          `{"version":1,"rules":[{"id":"a","match":["kms","x"],"action":"deny"}]}`,
		"reason が null":       `{"version":1,"rules":[{"id":"a","match":["kms","x"],"action":"deny","reason":null}]}`,
		"値の型が違う":              `{"version":"1","rules":[]}`,
		"値の後に余分な内容がある":        `{"version":1,"rules":[]} {}`,
		"大文字小文字の違う鍵で env を消す": `{"version":1,"rules":[{"id":"a","match":["kms","x"],"action":"deny","reason":"r","env":["dev"],"ENV":null}]}`,
		"env が null":          `{"version":1,"rules":[{"id":"a","match":["kms","x"],"action":"deny","reason":"r","env":null}]}`,
		"expires が null":      `{"version":1,"rules":[{"id":"a","match":["kms","x"],"action":"deny","reason":"r","expires":null}]}`,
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

	scan := func(src string) error {
		return scanKeys(json.NewDecoder(bytes.NewReader([]byte(src))), "$", controlKeysAt)
	}

	for name, src := range map[string]string{
		"スカラー":        `1`,
		"宣言の鍵だけのファイル": `{"version":1,"rules":[{"id":"a","match":["kms","x"],"action":"deny","reason":"r","phase":"plan","env":["dev"],"expires":"e"}]}`,
		"別のルールの同じ鍵":   `{"rules":[{"id":"a"},{"id":"b"}]}`,
		"最上位でない配列":    `[1,[2]]`,
	} {
		t.Run(name+"は通る", func(t *testing.T) {
			t.Parallel()

			require.NoError(t, scan(src))
		})
	}

	for name, c := range map[string]struct{ src, msg string }{
		"最上位の重複":               {`{"version":1,"version":1}`, `$: 鍵 "version" が重複しています`},
		"ルールの重複":               {`{"rules":[{"id":"a"},{"id":"a","id":"b"}]}`, `$.rules[1]: 鍵 "id" が重複しています`},
		"大文字の ENV":             {`{"rules":[{"env":["dev"],"ENV":null}]}`, `$.rules[0]: 鍵 "ENV" は宣言の鍵ではありません`},
		"先頭だけ大文字の Env":         {`{"rules":[{"Env":["dev"]}]}`, `鍵 "Env"`},
		"大文字の Version":         {`{"Version":1}`, `$: 鍵 "Version"`},
		"最上位の未知の鍵":             {`{"extra":1}`, `鍵 "extra"`},
		"省ける項目の null（env）":     {`{"rules":[{"env":null}]}`, `$.rules[0].env: null は書けません`},
		"省ける項目の null（expires）": {`{"rules":[{"expires":null}]}`, `$.rules[0].expires: null`},
		"省ける項目の null（phase）":   {`{"rules":[{"phase":null}]}`, `$.rules[0].phase: null`},
		"必須の項目の null":          {`{"rules":[{"id":null}]}`, `$.rules[0].id: null`},
		"配列の要素の null":          {`{"rules":[{"match":["kms",null]}]}`, `$.rules[0].match[1]: null`},
		"ルールの外のオブジェクト":         {`{"version":{"a":1}}`, `$.version: オブジェクトは置けません`},
		"最上位の null":            {`null`, `$: null`},
	} {
		t.Run(name+"は errShape で位置を名指す", func(t *testing.T) {
			t.Parallel()

			err := scan(c.src)
			require.ErrorIs(t, err, errShape)
			assert.Contains(t, err.Error(), c.msg)
		})
	}

	for name, src := range map[string]string{
		"空":          ``,
		"閉じない配列":     `[1,`,
		"閉じないオブジェクト": `{"version":1`,
		"鍵の後の値が無い":   `{"version":}`,
	} {
		t.Run(name+"は errShape", func(t *testing.T) {
			t.Parallel()

			require.ErrorIs(t, scan(src), errShape)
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

func Test_controlKeysAt(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		path string
		want map[string]bool
		ok   bool
	}{
		"最上位はファイルの鍵":    {"$", controlKeys, true},
		"ルールはルールの鍵":     {"$.rules[3]", ruleKeys, true},
		"ルールの中の値は置けない":  {"$.rules[3].env", nil, false},
		"rules の値は置けない": {"$.rules", nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, ok := controlKeysAt(c.path)
			assert.Equal(t, c.ok, ok)
			assert.Equal(t, c.want, got)
		})
	}
}

func Test_readFile(t *testing.T) {
	t.Parallel()

	t.Run("ファイルの中身を読む", func(t *testing.T) {
		t.Parallel()

		dir, name := writeControl(t, soundControl)
		got, err := readFile(filepath.Join(dir, name))
		require.NoError(t, err)
		assert.Equal(t, soundControl, string(got))
	})

	for name, path := range map[string]func(t *testing.T) string{
		"無いファイル":     func(t *testing.T) string { return filepath.Join(t.TempDir(), "none.json") },
		"無いディレクトリの中": func(t *testing.T) string { return filepath.Join(t.TempDir(), "none", "c.json") },
		"ディレクトリ":     func(t *testing.T) string { return t.TempDir() },
	} {
		t.Run(name+"は errRead", func(t *testing.T) {
			t.Parallel()

			_, err := readFile(path(t))
			require.ErrorIs(t, err, errRead)
		})
	}
}
