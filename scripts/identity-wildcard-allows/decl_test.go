package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_loadDecl(t *testing.T) {
	t.Parallel()

	t.Run("宣言を読み、ID ごとの組と S3 object の組を返す", func(t *testing.T) {
		t.Parallel()

		d, err := loadDecl(writeRepo(t, soundDecl, soundADR))
		require.NoError(t, err)
		assert.Len(t, d.ExceptionRows["R1"], 2)
		assert.Equal(t, "WritePlanOutput", d.S3ObjectStatements[0].Sid)
	})

	for name, body := range map[string]string{
		"宣言のキーが無い":     `{"policy_plan": {}}`,
		"JSON として読めない": `{`,
		"組の形が誤っている":    declJSON(`{}`, `[`+planCombo+`]`),
	} {
		t.Run(name+"なら、宣言の形の誤り", func(t *testing.T) {
			t.Parallel()

			_, err := loadDecl(writeRepo(t, body, soundADR))
			require.ErrorIs(t, err, errShape)
		})
	}

	t.Run("宣言のファイルが無ければ、読み込みの誤り", func(t *testing.T) {
		t.Parallel()

		root := writeRepo(t, soundDecl, soundADR)
		require.NoError(t, os.Remove(filepath.Join(root, filepath.FromSlash(declPath))))

		_, err := loadDecl(root)
		require.ErrorIs(t, err, os.ErrNotExist)
	})
}

func declOf(t *testing.T, rows, s3 string) decl {
	t.Helper()

	var d decl
	require.NoError(t, json.Unmarshal([]byte(`{"exception_rows": `+rows+`, "s3_object_statements": `+s3+`}`), &d))

	return d
}

func Test_validate(t *testing.T) {
	t.Parallel()

	t.Run("組を持つ宣言は通る", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, validate(declOf(t, `{"R1": [`+keyCombo+`]}`, `[`+planCombo+`]`)))
	})

	cases := map[string][2]string{
		"例外の組が0件":              {`{}`, `[` + planCombo + `]`},
		"S3 object の組が0件":      {`{"R1": [` + keyCombo + `]}`, `[]`},
		"ID が組を持たない":           {`{"R1": [` + keyCombo + `], "G2": []}`, `[` + planCombo + `]`},
		"ID の形が違う":             {`{"r1": [` + keyCombo + `]}`, `[` + planCombo + `]`},
		"例外の組の形が誤っている":         {`{"R1": [` + strings.Replace(keyCombo, `"condition": null`, `"condition": {}`, 1) + `]}`, `[` + planCombo + `]`},
		"S3 object の組の形が誤っている": {`{"R1": [` + keyCombo + `]}`, `[` + strings.Replace(planCombo, `"sid": "WritePlanOutput"`, `"sid": ""`, 1) + `]`},
	}

	for name, tc := range cases {
		t.Run(name+"なら、宣言の形の誤り", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, validate(declOf(t, tc[0], tc[1])), errShape)
		})
	}
}

func Test_validateCombo(t *testing.T) {
	t.Parallel()

	sound := combo{Address: "a", Sid: "S", Actions: []string{"x:A"}, Resources: []string{"r"}, Condition: json.RawMessage(" null ")}

	t.Run("欄がそろい condition が null なら通る", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, validateCombo(sound))
	})

	cases := map[string]func(*combo){
		"address が空":           func(c *combo) { c.Address = "" },
		"sid が空":               func(c *combo) { c.Sid = "" },
		"actions が空":           func(c *combo) { c.Actions = nil },
		"resources が空":         func(c *combo) { c.Resources = nil },
		"condition が欠ける":       func(c *combo) { c.Condition = nil },
		"condition が空の object": func(c *combo) { c.Condition = json.RawMessage(`{}`) },
	}

	for name, mutate := range cases {
		t.Run(name+"なら、宣言の形の誤り", func(t *testing.T) {
			t.Parallel()

			c := sound
			mutate(&c)
			require.ErrorIs(t, validateCombo(c), errShape)
		})
	}
}
