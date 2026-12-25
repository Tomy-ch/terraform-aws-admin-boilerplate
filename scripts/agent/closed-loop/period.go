package main

import (
	"time"

	"scripts/lib/xerrors"
)

// errPeriod は、週次の期間の指定が誤っていることを表します。
var errPeriod = xerrors.New("期間の指定が誤っています")

// jst は、日を切るタイムゾーン。実行環境の TZ に従うと、同じ指定が環境によって別の期間を指す。
var jst = time.FixedZone("JST", 9*60*60)

// week は、既定の期間の日数。
const week = 7

// period は、集計の期間です。from は初日の 0:00:00、to は最終日の 23:59:59 で、両端を含みます（GitHub の時刻は秒単位）。
type period struct {
	from time.Time
	to   time.Time
}

func (p period) contains(t time.Time) bool { return !t.Before(p.from) && !t.After(p.to) }

func (p period) String() string {
	return p.from.Format(time.DateOnly) + " から " + p.to.Format(time.DateOnly) + " まで（JST）"
}

// resolvePeriod は、from と to（YYYY-MM-DD。空なら指定なし）から期間を決めます。どちらも無ければ、now の時点で直近に
// 完了した月曜から日曜。from だけなら now の前日まで、to だけならその日を含む7日間。最終日が完了していない期間と、
// 逆転した期間は errPeriod です。
func resolvePeriod(from, to string, now time.Time) (period, error) {
	n := now.In(jst)
	today := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, jst)
	last := today.AddDate(0, 0, -1)
	if from == "" && to == "" {
		sinceMonday := (int(today.Weekday()) + week - int(time.Monday)) % week
		last = last.AddDate(0, 0, -sinceMonday)
	}
	if to != "" {
		d, err := parseDay("TO", to)
		if err != nil {
			return period{}, err
		}
		last = d
	}
	if !last.Before(today) {
		return period{}, xerrors.Wrap(errPeriod, "最終日は完了した日にしてください")
	}
	first := last.AddDate(0, 0, 1-week)
	if from != "" {
		d, err := parseDay("FROM", from)
		if err != nil {
			return period{}, err
		}
		first = d
	}
	if first.After(last) {
		return period{}, xerrors.Wrap(errPeriod, "初日が最終日より後です")
	}
	return period{from: first, to: last.AddDate(0, 0, 1).Add(-time.Second)}, nil
}

// parseDay は、誤りに指定の値を含めません。週次の出力は Job Summary に載る。
func parseDay(name, v string) (time.Time, error) {
	d, err := time.ParseInLocation(time.DateOnly, v, jst)
	if err != nil {
		return time.Time{}, xerrors.Wrapf(errPeriod, "%s は YYYY-MM-DD の実在する日にしてください", name)
	}
	return d, nil
}
