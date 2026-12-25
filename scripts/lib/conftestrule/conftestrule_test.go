package conftestrule

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// parsed は、次の rego の `opa parse --format json --json-include locations,-comments` の出力を縮めたものです。
//
//	3: 字下げした deny_x contains、5: default deny_y、7-9: バッククォートの文字列の中の行頭の deny_z、
//	11-14: 本体のローカル変数 deny_w、16: deny_r.a（参照の頭）、18: warn、20: violation_x_y、
//	22: denylist、24: warning、26: deny_
const parsed = `{"package":{"path":[{"type":"var","value":"data"}]},"rules":[` +
	`{"head":{"ref":[{"type":"var","value":"deny_x"}],"location":{"row":3}}},` +
	`{"head":{"ref":[{"type":"var","value":"deny_y"}],"location":{"row":5}}},` +
	`{"head":{"ref":[{"type":"var","value":"x"}],"location":{"row":7}}},` +
	`{"head":{"ref":[{"type":"var","value":"test_a"}],"location":{"row":11}}},` +
	`{"head":{"ref":[{"type":"var","value":"deny_r"},{"type":"string","value":"a"}],"location":{"row":16}}},` +
	`{"head":{"ref":[{"type":"var","value":"warn"}],"location":{"row":18}}},` +
	`{"head":{"ref":[{"type":"var","value":"violation_x_y"}],"location":{"row":20}}},` +
	`{"head":{"ref":[{"type":"var","value":"denylist"}],"location":{"row":22}}},` +
	`{"head":{"ref":[{"type":"var","value":"warning"}],"location":{"row":24}}},` +
	`{"head":{"ref":[{"type":"var","value":"deny_"}],"location":{"row":26}}}]}`

func TestRows(t *testing.T) {
	t.Parallel()

	t.Run("トップレベルの規則のうち、Conftest の判定の名前のものの行だけを返す", func(t *testing.T) {
		t.Parallel()
		got, err := Rows([]byte(parsed))
		require.NoError(t, err)
		assert.Equal(t, []int{3, 5, 16, 18, 20}, got)
	})

	t.Run("当たる名前が無ければ空で返す", func(t *testing.T) {
		t.Parallel()
		got, err := Rows([]byte(`{"package":{},"rules":[{"head":{"ref":[{"type":"var","value":"test_x"}],"location":{"row":3}}}]}`))
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	for name, c := range map[string]struct {
		in   string
		want string
	}{
		"空の出力":        {"", "unexpected end of JSON input"},
		"JSON でない":    {"x", "invalid character"},
		"構文の誤り":       {`{"errors":[{"message":"unexpected assign token","location":{"row":3}}]}`, "3 行: unexpected assign token"},
		"package が無い": {`{"rules":[{"head":{"ref":[{"type":"var","value":"x"}],"location":{"row":1}}}]}`, "package がありません"},
		"規則が0件":       {`{"package":{},"rules":[]}`, "規則が1つもありません"},
		"名前の無い規則":     {`{"package":{},"rules":[{"head":{"ref":[],"location":{"row":1}}}]}`, "1 番目の規則の名前か位置がありません"},
		"位置の無い規則":     {`{"package":{},"rules":[{"head":{"ref":[{"type":"var","value":"deny_x"}]}}]}`, "1 番目の規則の名前か位置がありません"},
		"行が0の規則":      {`{"package":{},"rules":[{"head":{"ref":[{"type":"var","value":"deny_x"}],"location":{"row":0}}}]}`, "1 番目の規則の名前か位置がありません"},
		"名前が文字列でない規則": {`{"package":{},"rules":[{"head":{"ref":[{"type":"var","value":42}],"location":{"row":1}}}]}`, "1 番目の規則の名前（参照の頭）が空でない変数ではありません"},
		"名前が空の規則":     {`{"package":{},"rules":[{"head":{"ref":[{"type":"var","value":""}],"location":{"row":1}}}]}`, "1 番目の規則の名前（参照の頭）が空でない変数ではありません"},
		"頭が変数でない規則":   {`{"package":{},"rules":[{"head":{"ref":[{"type":"string","value":"deny_x"}],"location":{"row":1}}}]}`, "1 番目の規則の名前（参照の頭）が空でない変数ではありません"},
	} {
		t.Run(name+"なら ErrParse", func(t *testing.T) {
			t.Parallel()
			_, err := Rows([]byte(c.in))
			require.ErrorIs(t, err, ErrParse)
			assert.ErrorContains(t, err, c.want)
		})
	}
}

func Test_errorMessages(t *testing.T) {
	t.Parallel()

	t.Run("各々の誤りを行と文でつなぎ、位置の無い誤りの行は 0 にする", func(t *testing.T) {
		t.Parallel()
		var m module
		require.NoError(t, json.Unmarshal([]byte(`{"errors":[{"message":"a","location":{"row":3}},{"message":"b"}]}`), &m))
		assert.Equal(t, "3 行: a; 0 行: b", errorMessages(m))
	})
}

func Test_matchingRows(t *testing.T) {
	t.Parallel()

	t.Run("判定の名前の規則の行だけを返す", func(t *testing.T) {
		t.Parallel()
		var m module
		require.NoError(t, json.Unmarshal([]byte(parsed), &m))
		got, err := matchingRows(m)
		require.NoError(t, err)
		assert.Equal(t, []int{3, 5, 16, 18, 20}, got)
	})

	t.Run("2番目の規則が位置を欠けば ErrParse", func(t *testing.T) {
		t.Parallel()
		var m module
		require.NoError(t, json.Unmarshal([]byte(`{"rules":[{"head":{"ref":[{"type":"var","value":"deny_x"}],"location":{"row":1}}},{"head":{"ref":[{"type":"var","value":"deny_y"}]}}]}`), &m))
		_, err := matchingRows(m)
		require.ErrorIs(t, err, ErrParse)
		assert.ErrorContains(t, err, "2 番目の規則の名前か位置がありません")
	})
}
