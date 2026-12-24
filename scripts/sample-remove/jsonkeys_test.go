package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// editorconfig-checker-disable -- raw string の fixture は埋め込んだ JSON の字下げを持つ。撤回: fixture を外部ファイルへ移したとき

const declFixture = `{
  "decl": {
    "types": {
      "a": {"x": 1},
      "b": {"x": 2},
      "c": {"x": 3}
    },
    "other": {"b": "keep"}
  }
}
`

const declWithoutB = `{
  "decl": {
    "types": {
      "a": {"x": 1},
      "c": {"x": 3}
    },
    "other": {"b": "keep"}
  }
}
`

// editorconfig-checker-enable

func Test_dropJSONKeys(t *testing.T) {
	t.Parallel()

	ds := func(keys ...jsonKey) []domain { return []domain{{name: "scan", jsonKeys: keys}} }

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("名指したキーだけを外し、ほかの字面を残して書き換えに加える", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{"d.json": declFixture})
			p := plan{writes: map[string]string{}}
			require.NoError(t, dropJSONKeys(root, ds(jsonKey{file: "d.json", object: []string{"decl", "types"}, key: "b"}), &p))
			assert.Equal(t, declWithoutB, p.writes["d.json"])
			assert.Equal(t, []string{"d.json: decl > types > b"}, p.droppedJSONKeys)
			b, err := os.ReadFile(filepath.Join(root, "d.json"))
			require.NoError(t, err)
			assert.Equal(t, declFixture, string(b), "plan を作るだけで書かない")
		})

		t.Run("同じファイルの複数のキーを1つの書き換えにまとめる", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{"d.json": declFixture})
			p := plan{writes: map[string]string{}}
			require.NoError(t, dropJSONKeys(root, ds(
				jsonKey{file: "d.json", object: []string{"decl", "types"}, key: "a"},
				jsonKey{file: "d.json", object: []string{"decl", "other"}, key: "b"},
			), &p))
			var got map[string]map[string]map[string]any
			require.NoError(t, json.Unmarshal([]byte(p.writes["d.json"]), &got))
			assert.NotContains(t, got["decl"]["types"], "a")
			assert.Empty(t, got["decl"]["other"])
			assert.Len(t, p.droppedJSONKeys, 2)
		})

		t.Run("キーを持たない manifest は何も書き換えない", func(t *testing.T) {
			t.Parallel()
			p := plan{writes: map[string]string{}}
			require.NoError(t, dropJSONKeys(t.TempDir(), ds(), &p))
			assert.Empty(t, p.writes)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for _, c := range []struct {
			name string
			key  jsonKey
			want error
		}{
			{"キーが無ければ errMissingJSONKey にする", jsonKey{file: "d.json", object: []string{"decl", "types"}, key: "z"}, errMissingJSONKey},
			{"キーを持つ object が無ければ errJSONShape にする", jsonKey{file: "d.json", object: []string{"decl", "gone"}, key: "a"}, errJSONShape},
			{"ファイルが無ければ errRead にする", jsonKey{file: "gone.json", object: []string{"decl"}, key: "a"}, errRead},
		} {
			t.Run(c.name, func(t *testing.T) {
				t.Parallel()
				root := t.TempDir()
				writeTree(t, root, map[string]string{"d.json": declFixture})
				p := plan{writes: map[string]string{}}
				require.ErrorIs(t, dropJSONKeys(root, ds(c.key), &p), c.want)
				assert.Empty(t, p.writes)
			})
		}

		t.Run("同じキーが2つあれば、外した後に残るので errStillListed にする", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{"d.json": `{"t": {"a": 1, "a": 2}}`})
			p := plan{writes: map[string]string{}}
			require.ErrorIs(t, dropJSONKeys(root, ds(jsonKey{file: "d.json", object: []string{"t"}, key: "a"}), &p), errStillListed)
		})
	})
}

func Test_keyLabel(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("object のキーの並びとキーを > で繋ぐ", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, "a > b > k", keyLabel(jsonKey{object: []string{"a", "b"}, key: "k"}))
		})
	})
}

func Test_removeMember(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for _, c := range []struct{ name, raw, key, want string }{
			{"最初の項を外す", `{"t": {"a": 1, "b": 2}}`, "a", `{"t": { "b": 2}}`},
			{"途中の項を外す", `{"t": {"a": 1, "b": 2, "c": 3}}`, "b", `{"t": {"a": 1, "c": 3}}`},
			{"最後の項を外す", `{"t": {"a": 1, "b": 2}}`, "b", `{"t": {"a": 1}}`},
			{"ただ1つの項を外す", `{"t": {"a": 1}}`, "a", `{"t": {}}`},
			{"同じ名前のキーが外側に在っても、名指した object の中だけを外す", `{"a": 0, "t": {"a": 1}}`, "a", `{"a": 0, "t": {}}`},
		} {
			t.Run(c.name, func(t *testing.T) {
				t.Parallel()
				got, err := removeMember([]byte(c.raw), []string{"t"}, c.key)
				require.NoError(t, err)
				assert.Equal(t, c.want, string(got))
				assert.True(t, json.Valid(got))
			})
		}
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("キーが無ければ errMissingJSONKey にする", func(t *testing.T) {
			t.Parallel()
			_, err := removeMember([]byte(`{"t": {"a": 1}}`), []string{"t"}, "z")
			require.ErrorIs(t, err, errMissingJSONKey)
		})

		t.Run("途中の値が object でなければ errJSONShape にする", func(t *testing.T) {
			t.Parallel()
			_, err := removeMember([]byte(`{"t": [1]}`), []string{"t"}, "a")
			require.ErrorIs(t, err, errJSONShape)
		})
	})
}

func Test_memberCut(t *testing.T) {
	t.Parallel()

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("項の位置が範囲の外なら errJSONShape にする", func(t *testing.T) {
			t.Parallel()
			_, _, err := memberCut([]byte(`{}`), nil, 0)
			require.ErrorIs(t, err, errJSONShape)
		})

		t.Run("最初の項の後に区切りが無ければ errJSONShape にする", func(t *testing.T) {
			t.Parallel()
			_, _, err := memberCut([]byte(`{"a": 1}`), []jsonMember{{key: "a", valStart: 6, valEnd: 7}, {key: "b", valStart: 7, valEnd: 7}}, 0)
			require.ErrorIs(t, err, errJSONShape)
		})
	})

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("2つ目より後の項は、前の値の後ろから自分の値の終わりまでを切る", func(t *testing.T) {
			t.Parallel()
			obj := []byte(`{"a": 1, "b": 2}`)
			ms, err := members(obj)
			require.NoError(t, err)
			from, to, err := memberCut(obj, ms, 1)
			require.NoError(t, err)
			assert.Equal(t, `, "b": 2`, string(obj[from:to]))
		})
	})
}

func Test_members(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("項のキーと値の位置を書かれた順で返す", func(t *testing.T) {
			t.Parallel()
			obj := []byte(`{"a": [1], "b": {"c": 2}}`)
			ms, err := members(obj)
			require.NoError(t, err)
			require.Len(t, ms, 2)
			assert.Equal(t, "a", ms[0].key)
			assert.Equal(t, "[1]", string(obj[ms[0].valStart:ms[0].valEnd]))
			assert.Equal(t, `{"c": 2}`, string(obj[ms[1].valStart:ms[1].valEnd]))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for _, c := range []struct{ name, raw string }{
			{"object でなければ errJSONShape にする", `[1]`},
			{"値が崩れていれば errJSONShape にする", `{"a": }`},
		} {
			t.Run(c.name, func(t *testing.T) {
				t.Parallel()
				_, err := members([]byte(c.raw))
				require.ErrorIs(t, err, errJSONShape)
			})
		}
	})
}

func Test_dropFileKeys(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("外したキーを報告に、書き換えを plan に加える", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{"d.json": declFixture})
			p := plan{writes: map[string]string{}}
			require.NoError(t, dropFileKeys(root, "d.json", []jsonKey{{file: "d.json", object: []string{"decl", "types"}, key: "b"}}, &p))
			assert.Equal(t, declWithoutB, p.writes["d.json"])
			assert.Equal(t, []string{"d.json: decl > types > b"}, p.droppedJSONKeys)
		})

		t.Run("先の段の書き換えがあれば、その上に重ねる", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{"d.json": declFixture})
			p := plan{writes: map[string]string{"d.json": `{"decl": {"types": {"b": 1, "y": 2}}}`}}
			require.NoError(t, dropFileKeys(root, "d.json", []jsonKey{{file: "d.json", object: []string{"decl", "types"}, key: "b"}}, &p))
			assert.Equal(t, `{"decl": {"types": { "y": 2}}}`, p.writes["d.json"])
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("1つでも外せなければ plan に何も加えない", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{"d.json": declFixture})
			p := plan{writes: map[string]string{}}
			err := dropFileKeys(root, "d.json", []jsonKey{
				{file: "d.json", object: []string{"decl", "types"}, key: "a"},
				{file: "d.json", object: []string{"decl", "types"}, key: "z"},
			}, &p)
			require.ErrorIs(t, err, errMissingJSONKey)
			assert.Empty(t, p.writes)
			assert.Empty(t, p.droppedJSONKeys)
		})
	})
}

func Test_plannedContent(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("書き換えがあればその字面を、無ければファイルの字面を返す", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{"a.json": "disk"})
			got, err := plannedContent(root, "a.json", &plan{writes: map[string]string{"a.json": "planned"}})
			require.NoError(t, err)
			assert.Equal(t, "planned", string(got))
			got, err = plannedContent(root, "a.json", &plan{writes: map[string]string{}})
			require.NoError(t, err)
			assert.Equal(t, "disk", string(got))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("書き換えもファイルも無ければ errRead にする", func(t *testing.T) {
			t.Parallel()
			_, err := plannedContent(t.TempDir(), "gone.json", &plan{writes: map[string]string{}})
			require.ErrorIs(t, err, errRead)
		})
	})
}
