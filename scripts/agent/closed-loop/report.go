package main

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"scripts/lib/closedloop"
	"scripts/lib/xerrors"
)

// report は、置き場のすべての窓の、送出の状態と、段の間と、所見を out へ出します。何も書かない。
func report(st closedloop.Store, cfg closedloop.Config, out io.Writer) error {
	ws, err := st.Windows()
	if err != nil {
		return err
	}
	idx, err := readIndex(st.Root)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "窓 %d件\n", len(ws))
	for _, w := range ws {
		fmt.Fprintf(out, "\n%s（%s）%s から %s: %s\n", w.ID, w.Agent, clock(w.Opened), clock(w.Closed), stateName(w, idx[w.ID]))
		for _, p := range phasesOf(w, cfg.Marks) {
			fmt.Fprintf(out, "  %s → %s: %d秒\n", p.from, p.to, p.sec)
		}
		for _, f := range findings(w, cfg.Marks) {
			fmt.Fprintf(out, "  所見: %s\n", f)
		}
	}
	return nil
}

// clock は、時刻を JST で返します。無い時刻は空です。
func clock(ms int64) string {
	if ms == 0 {
		return ""
	}
	return time.UnixMilli(ms).In(jst).Format("2006-01-02 15:04 JST")
}

// stateName は、窓の送出の状態を人の読む言葉で返します。
func stateName(w closedloop.Window, e indexEntry) string {
	switch {
	case e.State == stateSent:
		return "送出済み #" + strconv.Itoa(e.Issue)
	case e.State == stateEmpty:
		return "中身が無いので送らない"
	case e.State == stateSending:
		return "送出の途中（次の送出が確かめる）"
	case w.Closed == 0:
		return "開いている"
	}
	return "未送出"
}

// findings は、窓を指標にする前に人が見るとよい状態を返します。
func findings(w closedloop.Window, names []string) []string {
	var out []string
	if w.Closed == 0 {
		out = append(out, "閉じていない（作業中か、閉じ損ねている）")
	}
	for _, name := range names {
		if n := len(w.Marks[name]); n > 1 {
			out = append(out, fmt.Sprintf("%s が%d回打刻されている（段の間には最初の時刻を使う）", name, n))
		}
	}
	for _, p := range phasesOf(w, names) {
		if p.sec < 0 {
			out = append(out, p.from+" が "+p.to+" より後に打刻されている")
		}
	}
	return out
}

// sendDry は、send が送る予定の宛先と label の候補と題と本文を out へ出します。gh を起動せず、何も書かない。一時置きの打刻は、
// 移すと書くことになるので含まない。送り先を見ないので、label が在るかと、途中で止まった窓の Issue が既に在るかは
// 分からない。
func sendDry(st closedloop.Store, cfg closedloop.Config, run runFunc, out io.Writer) error {
	ws, err := st.Windows()
	if err != nil {
		return err
	}
	idx, err := readIndex(st.Root)
	if err != nil {
		return err
	}
	if repo, err := originRepo(run); err != nil {
		fmt.Fprintf(out, "宛先: なし（%v）\n", err)
	} else {
		fmt.Fprintf(out, "宛先: %s\n", ghRepo(repo))
	}
	n := 0
	for _, w := range pending(ws, idx) {
		if idx[w.ID].State == stateSending {
			fmt.Fprintf(out, "\n%s は前の送出が途中で止まった窓: 作った Issue が在るかを先に確かめ、在れば作らない\n", w.ID)
		}
		s := summarize(w, cfg)
		if decide(s, st.Now().Sub(time.UnixMilli(w.Closed))) != sendIt {
			continue
		}
		title, body := render(s)
		if err := validate(title, body); err != nil {
			return xerrors.Wrapf(err, "%s", w.ID)
		}
		n++
		fmt.Fprintf(out, "\n%s\nlabel の候補: %s\n", title, strings.Join(s.labels, ", "))
		fmt.Fprintf(out, "\n%s", body)
	}
	fmt.Fprintf(out, "\n送る予定の窓 %d件\n", n)
	return nil
}
