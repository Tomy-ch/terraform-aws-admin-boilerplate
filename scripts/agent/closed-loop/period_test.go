package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// jstTime は、JST の時刻 v を返します。対象の jst を使うと、それがずれても気づけない。
func jstTime(t *testing.T, v string) time.Time {
	t.Helper()
	at, err := time.Parse(time.DateTime+"Z07:00", v+"+09:00")
	require.NoError(t, err)
	return at
}

func Test_resolvePeriod(t *testing.T) {
	t.Parallel()
	// 2026-12-21 と 12-28 は月曜。
	for name, c := range map[string]struct{ from, to, now, first, last string }{
		"指定が無ければ、月曜の実行は前日までの週": {"", "", "2026-12-28 14:15:00", "2026-12-21", "2026-12-27"},
		"火曜に始まっても同じ週":          {"", "", "2026-12-29 07:00:00", "2026-12-21", "2026-12-27"},
		"日曜の最後の秒でも同じ週":         {"", "", "2027-01-03 23:59:59", "2026-12-21", "2026-12-27"},
		"月曜の最初の秒で次の週へ移る":       {"", "", "2027-01-04 00:00:00", "2026-12-28", "2027-01-03"},
		"初日だけなら実行の前日まで":        {"2026-12-01", "", "2026-12-26 09:00:00", "2026-12-01", "2026-12-25"},
		"最終日だけならその日を含む7日間":     {"", "2026-12-20", "2026-12-26 09:00:00", "2026-12-14", "2026-12-20"},
		"両方を指定すればその期間":         {"2026-12-10", "2026-12-12", "2026-12-26 09:00:00", "2026-12-10", "2026-12-12"},
		"1日だけの期間":              {"2026-12-25", "2026-12-25", "2026-12-26 00:00:00", "2026-12-25", "2026-12-25"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			// now を UTC で渡し、日を実行環境のタイムゾーンで切らないことも確かめる。
			p, err := resolvePeriod(c.from, c.to, jstTime(t, c.now).UTC())
			require.NoError(t, err)
			assert.True(t, jstTime(t, c.first+" 00:00:00").Equal(p.from), p.from)
			assert.True(t, jstTime(t, c.last+" 23:59:59").Equal(p.to), p.to)
		})
	}
	for name, c := range map[string]struct{ from, to string }{
		"最終日が当日":   {"", "2026-12-26"},
		"最終日が先の日":  {"2026-12-01", "2026-12-27"},
		"初日が当日":    {"2026-12-26", ""},
		"逆転":       {"2026-12-12", "2026-12-11"},
		"日付でない初日":  {"先週", ""},
		"実在しない最終日": {"", "2026-02-30"},
		"桁の足りない日付": {"2026-1-1", ""},
		"時刻の付いた日付": {"", "2026-12-20T00:00:00Z"},
	} {
		t.Run("受け付けない: "+name, func(t *testing.T) {
			t.Parallel()
			_, err := resolvePeriod(c.from, c.to, jstTime(t, "2026-12-26 09:00:00"))
			require.ErrorIs(t, err, errPeriod)
		})
	}
}

func Test_period_contains(t *testing.T) {
	t.Parallel()
	p, err := resolvePeriod("2026-12-21", "2026-12-27", jstTime(t, "2026-12-28 00:00:00"))
	require.NoError(t, err)
	assert.False(t, p.contains(jstTime(t, "2026-12-20 23:59:59")))
	assert.True(t, p.contains(jstTime(t, "2026-12-21 00:00:00")))
	assert.True(t, p.contains(jstTime(t, "2026-12-27 23:59:59")))
	assert.False(t, p.contains(jstTime(t, "2026-12-28 00:00:00")))
}

func Test_period_String(t *testing.T) {
	t.Parallel()
	p := period{from: jstTime(t, "2026-12-21 00:00:00"), to: jstTime(t, "2026-12-27 23:59:59")}
	assert.Equal(t, "2026-12-21 から 2026-12-27 まで（JST）", p.String())
}

func Test_parseDay(t *testing.T) {
	t.Parallel()
	d, err := parseDay("FROM", "2026-12-21")
	require.NoError(t, err)
	assert.True(t, jstTime(t, "2026-12-21 00:00:00").Equal(d), "JST の 0:00")
	_, err = parseDay("FROM", "/home/user")
	require.ErrorIs(t, err, errPeriod)
	assert.Contains(t, err.Error(), "FROM")
	assert.NotContains(t, err.Error(), "/home/user", "指定の値を出さない")
	_, err = parseDay("TO", "/home/user")
	require.ErrorIs(t, err, errPeriod)
	assert.NotContains(t, err.Error(), "/home/user", "指定の値を出さない")
}
