package main

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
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
		"宣言のキーが無い":         `{"policy_plan": {}}`,
		"JSON として読めない":     `{`,
		"組の形が誤っている":        declJSON(`{}`, `[`+planCombo+`]`),
		"末尾に別の値がある":        soundDecl + ` x`,
		"組を持たない行のキーが無い":    strings.Replace(soundDecl, `"exception_rows_without_combos": {"S2": "G2", "S3": null},`, ``, 1),
		"組を持たない行の対応が null": strings.Replace(soundDecl, `"exception_rows_without_combos": {"S2": "G2", "S3": null},`, `"exception_rows_without_combos": null,`, 1),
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

// declOf は、健全な宣言の exception_rows と s3_object_statements を差し替える。
func declOf(t *testing.T, rows, s3 string) decl {
	t.Helper()

	d := soundDeclValue(t)
	d.ExceptionRows, d.S3ObjectStatements = nil, nil
	// 組を持たない行の対応は空にし、各ケースが差し替えた欄の誤りだけで落ちるようにする（借りる先の検めは Test_validateWithoutCombos）。
	none := map[string]*string{}
	d.ExceptionRowsWithoutCombos = &none
	require.NoError(t, json.Unmarshal([]byte(`{"exception_rows": `+rows+`, "s3_object_statements": `+s3+`}`), &d))

	return d
}

func Test_validate(t *testing.T) {
	t.Parallel()

	t.Run("組を持つ宣言は通る", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, validate(soundDeclValue(t)))
	})

	cases := map[string][2]string{
		"行の basis の ID が組を持たない": {`{"R1": [` + keyCombo + `, ` + eastCombo + `]}`, `[` + planCombo + `]`},
		"例外の組が0件":               {`{}`, `[` + planCombo + `]`},
		"S3 object の組が0件":       {`{"R1": [` + keyCombo + `]}`, `[]`},
		"ID が組を持たない":            {`{"R1": [` + keyCombo + `], "G2": []}`, `[` + planCombo + `]`},
		"ID の形が違う":              {`{"r1": [` + keyCombo + `]}`, `[` + planCombo + `]`},
		"例外の組の形が誤っている":          {`{"R1": [` + strings.Replace(keyCombo, `"condition": null`, `"condition": {}`, 1) + `]}`, `[` + planCombo + `]`},
		"S3 object の組の形が誤っている":  {`{"R1": [` + keyCombo + `]}`, `[` + strings.Replace(planCombo, `"sid": "WritePlanOutput"`, `"sid": ""`, 1) + `]`},
	}

	for name, tc := range cases {
		t.Run(name+"なら、宣言の形の誤り", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, validate(declOf(t, tc[0], tc[1])), errShape)
		})
	}
}

func Test_validateStatements(t *testing.T) {
	t.Parallel()

	t.Run("行が宣言の root と basis だけを名指せば通る", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, validateStatements(soundDeclValue(t)))
	})

	cases := map[string]func(*decl){
		"roots が空":                    func(d *decl) { d.Roots = nil },
		"statements が空":               func(d *decl) { d.Statements = nil },
		"root_values に root が無い":      func(d *decl) { delete(d.RootValues, "env-b-identity") },
		"行の roots が空":                 func(d *decl) { d.Statements[0].Roots = nil },
		"行の root が roots に無い":         func(d *decl) { d.Statements[0].Roots = []string{"env-c-identity"} },
		"行の basis が登録の無い ID":          func(d *decl) { d.Statements[0].Basis = "R9" },
		"行の群が groups_in_progress に無い": func(d *decl) { d.GroupsInProgress = nil },
	}

	for name, mutate := range cases {
		t.Run(name+"なら、宣言の形の誤り", func(t *testing.T) {
			t.Parallel()

			d := soundDeclValue(t)
			d.Statements = slices.Clone(d.Statements)
			d.RootValues = maps.Clone(d.RootValues)
			mutate(&d)
			require.ErrorIs(t, validateStatements(d), errShape)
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
		"Sid が小文字だけ":           func(c *combo) { c.Sid = "readkeys" },
		"Sid に英数字でない字を含む":      func(c *combo) { c.Sid = "Read-Keys" },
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

func Test_validateWithoutCombos(t *testing.T) {
	t.Parallel()

	t.Run("組を借りる行と、組を第4列に書く行は通る", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, validateWithoutCombos(soundDeclValue(t)))
	})

	ref := func(s string) *string { return &s }
	cases := map[string]*map[string]*string{
		"キーが無い":               nil,
		"ID の形が違う":            {"s2": nil},
		"exception_rows と重なる": {"R1": nil},
		"借りる先が宣言に無い":          {"S2": ref("X9")},
		"借りる先が組を持たない行":        {"S2": ref("S3"), "S3": nil},
	}

	for name, without := range cases {
		t.Run(name+"なら、宣言の形の誤り", func(t *testing.T) {
			t.Parallel()

			d := soundDeclValue(t)
			d.ExceptionRowsWithoutCombos = without
			require.ErrorIs(t, validateWithoutCombos(d), errShape)
			require.ErrorIs(t, validate(d), errShape)
		})
	}
}

func Test_decl_withoutCombos(t *testing.T) {
	t.Parallel()

	t.Run("宣言の対応を返し、キーの無い宣言では nil を返す", func(t *testing.T) {
		t.Parallel()

		d := soundDeclValue(t)
		assert.Equal(t, "G2", *d.withoutCombos()["S2"])
		assert.Nil(t, d.withoutCombos()["S3"])

		d.ExceptionRowsWithoutCombos = nil
		assert.Nil(t, d.withoutCombos())
	})
}
