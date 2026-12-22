package unitresult

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWrite(t *testing.T) {
	t.Parallel()

	t.Run("単位を順に保ったまま書き、Read で同じものを読み戻す", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "units", "tf-test.json")
		units := []Unit{
			{Stage: "tf-test", Unit: "usecases/finops", Status: Success},
			{Stage: "tf-test", Unit: "usecases/ops-ledger", Status: Failure},
			{Stage: "tf-test", Unit: "env/dev", Status: NotRun},
		}
		require.NoError(t, Write(path, units))
		got, err := Read(path)
		require.NoError(t, err)
		assert.Equal(t, units, got)
	})

	invalid := map[string][]Unit{
		"単位が0件":      nil,
		"段が空":        {{Unit: "u", Status: Success}},
		"単位が空":       {{Stage: "s", Status: Success}},
		"知らない状態":     {{Stage: "s", Unit: "u", Status: "skipped"}},
		"同じ段の単位が重なる": {{Stage: "s", Unit: "u", Status: Success}, {Stage: "s", Unit: "u", Status: Failure}},
	}
	for name, units := range invalid {
		t.Run(name+"なら、書かずに ErrUnits を返す", func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "u.json")
			require.ErrorIs(t, Write(path, units), ErrUnits)
			_, err := os.Stat(path)
			require.ErrorIs(t, err, fs.ErrNotExist)
		})
	}
}

func TestRead(t *testing.T) {
	t.Parallel()

	write := func(t *testing.T, body string) string {
		t.Helper()
		p := filepath.Join(t.TempDir(), "u.json")
		require.NoError(t, os.WriteFile(p, []byte(body), 0o600))

		return p
	}

	t.Run("ファイルが無ければ ErrNotExist を返す", func(t *testing.T) {
		t.Parallel()
		_, err := Read(filepath.Join(t.TempDir(), "none.json"))
		require.ErrorIs(t, err, fs.ErrNotExist)
	})

	for name, body := range map[string]string{
		"JSON でない":   `{`,
		"版が違う":       `{"version": 2, "units": [{"stage": "s", "unit": "u", "status": "success"}]}`,
		"未知のキー":      `{"version": 1, "units": [{"stage": "s", "unit": "u", "status": "success"}], "extra": 1}`,
		"単位に未知のキー":   `{"version": 1, "units": [{"stage": "s", "unit": "u", "status": "success", "extra": 1}]}`,
		"単位が0件":      `{"version": 1, "units": []}`,
		"知らない状態":     `{"version": 1, "units": [{"stage": "s", "unit": "u", "status": "skipped"}]}`,
		"後ろに余分な値を持つ": `{"version": 1, "units": [{"stage": "s", "unit": "u", "status": "success"}]}{}`,
		"同じ段の単位が重なる": `{"version": 1, "units": [{"stage": "s", "unit": "u", "status": "success"}, {"stage": "s", "unit": "u", "status": "success"}]}`,
	} {
		t.Run(name+"なら ErrUnits を返す", func(t *testing.T) {
			t.Parallel()
			_, err := Read(write(t, body))
			require.ErrorIs(t, err, ErrUnits)
		})
	}
}

func Test_check(t *testing.T) {
	t.Parallel()

	t.Run("段が違えば同じ単位の名前を許す", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, check([]Unit{{Stage: "a", Unit: "u", Status: Success}, {Stage: "b", Unit: "u", Status: Failure}}))
	})
}
