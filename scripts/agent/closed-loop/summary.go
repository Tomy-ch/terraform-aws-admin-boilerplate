package main

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"scripts/lib/closedloop"
	"scripts/lib/xerrors"
)

// errTranscript は、transcript を件数へ数えられないことを表します。件数は欠測として送ります。
var errTranscript = xerrors.New("transcript を数えられません")

// counts は、known が偽なら欠測です。
type counts struct {
	known        bool
	prompts      int
	toolCalls    int
	toolFailures int
	interrupts   int
}

// summary は、1つの窓から送ってよい事実だけを集めたものです。本文や transcript の文字列を持ちません。
type summary struct {
	id     string
	agent  string
	opened int64 // epoch 秒
	closed int64
	marked bool // 開いた時刻と閉じた時刻のほかに、段の打刻がある
	phases []phase
	counts counts
	labels []string
}

// phase は、並びで隣り合う、打刻のある段の間です。sec は、打刻が前後していれば負になります。
type phase struct {
	from string
	to   string
	sec  int64
}

// phasesOf は、窓 w の段の間を、開いた時刻、names の並び、閉じた時刻の順に返します。段の時刻は最初の打刻を使い、打刻の無い
// 段は飛ばす。時刻の順に並べ直さないのは、前後した打刻を短い作業に見せないため。
func phasesOf(w closedloop.Window, names []string) []phase {
	var out []phase
	from, at := "openedAt", epochSec(w.Opened)
	add := func(name string, ms int64) {
		sec := epochSec(ms)
		out = append(out, phase{from: from, to: name, sec: sec - at})
		from, at = name, sec
	}
	for _, name := range names {
		if ms := w.Marks[name]; len(ms) > 0 {
			add(name, slices.Min(ms))
		}
	}
	if w.Closed != 0 {
		add("closedAt", w.Closed)
	}
	return out
}

func epochSec(ms int64) int64 { return time.UnixMilli(ms).Unix() }

// interruptPrefix は、利用者が作業を中断したときに transcript に残る発話の頭。
const interruptPrefix = "[Request interrupted by user"

// typedSources は、人が入力したことを示す promptSource の値。
var typedSources = []string{"typed", "suggestion_accepted", "queued"}

// injectedMarkers と injectedPrefixes は、人が打った文でないことを示す目印。出所の欄を持たない行では、前者は文のどこかに、
// 後者は文の頭に在れば当たる。出所が人の行では、どちらも文の頭だけを見る。
var (
	injectedMarkers = []string{
		"<task-notification>", "<local-command-caveat>", "<command-name>", "<system-reminder>",
		"This session is being continued from a previous conversation",
	}
	injectedPrefixes = []string{
		"<command-message>", "<bash-input>", "<bash-stdout>", "<bash-stderr>", "<local-command-stdout>", "<local-command-stderr>",
		"[Subagent hand-back]", "Another Claude session sent a message:",
	}
)

// summarize は、閉じた窓 w を summary にします。Claude の窓だけ transcript を数え、Codex の窓は件数を欠測にします。
func summarize(w closedloop.Window, cfg closedloop.Config) summary {
	s := summary{id: w.ID, agent: w.Agent, opened: epochSec(w.Opened), closed: epochSec(w.Closed), phases: phasesOf(w, cfg.Marks)}
	s.marked = len(s.phases) > 1
	if w.Agent == "claude" {
		if c, err := countTranscript(w.Transcript, w.SessionID, time.UnixMilli(w.Opened), time.UnixMilli(w.Closed)); err == nil {
			s.counts = c
		}
	}
	s.labels = classify(s.counts, cfg.Rules)
	return s
}

// classify は、規則に当たる分類の label を、BaseLabel を先頭にして返します（決定18）。
func classify(c counts, rules []closedloop.Rule) []string {
	labels := []string{closedloop.BaseLabel}
	if !c.known {
		return labels
	}
	for _, r := range rules {
		v := map[string]int{"toolFailures": c.toolFailures, "interrupts": c.interrupts}[r.Signal]
		if v >= r.Min && !slices.Contains(labels, r.Label) {
			labels = append(labels, r.Label)
		}
	}
	return labels
}

type transcriptLine struct {
	Type             string    `json:"type"`
	SessionID        string    `json:"sessionId"`
	Timestamp        time.Time `json:"timestamp"`
	IsSidechain      bool      `json:"isSidechain"`
	IsMeta           bool      `json:"isMeta"`
	IsCompactSummary bool      `json:"isCompactSummary"`
	PromptSource     string    `json:"promptSource"`
	Origin           struct {
		Kind string `json:"kind"`
	} `json:"origin"`
	Message struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type contentBlock struct {
	Type    string `json:"type"`
	Text    string `json:"text"`
	IsError bool   `json:"is_error"`
}

// countTranscript は、session の記録 path のうち [from, to) の時刻の user と assistant の行を数えます。subagent の行と
// isMeta の行は数えません。記録を開けないか、解釈できない行か、数える行に別の session の行が1つでもあれば errTranscript です。
// 行の cwd は照らさない。1つの session は複数の worktree で作業するので、照らすとその分が落ちる。
func countTranscript(path, session string, from, to time.Time) (counts, error) {
	f, err := openTranscript(path, session)
	if err != nil {
		return counts{}, err
	}
	defer func() { _ = f.Close() }()
	c := counts{known: true}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		var l transcriptLine
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			return counts{}, xerrors.Wrap(errTranscript, "解釈できない行があります")
		}
		if l.IsSidechain || l.IsMeta || l.Timestamp.Before(from) || !l.Timestamp.Before(to) {
			continue
		}
		if l.Type != "user" && l.Type != "assistant" {
			continue
		}
		if l.SessionID != session {
			return counts{}, xerrors.Wrap(errTranscript, "別の session の行があります")
		}
		if err := countLine(&c, l); err != nil {
			return counts{}, err
		}
	}
	if err := sc.Err(); err != nil {
		return counts{}, xerrors.Wrapf(errTranscript, "%v", err)
	}
	return c, nil
}

// openTranscript は、名前が session の記録の形で、symlink でない通常ファイルの path を開きます。通常ファイルかは開いた物で
// 確かめる。O_NONBLOCK は、名前付きパイプを開くときに書き手を待たないため。
func openTranscript(path, session string) (*os.File, error) {
	if !filepath.IsAbs(path) || filepath.Base(path) != session+".jsonl" {
		return nil, xerrors.Wrap(errTranscript, "transcript の場所の形が誤り")
	}
	f, err := os.OpenFile(filepath.Clean(path), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, xerrors.Wrapf(errTranscript, "%v", err)
	}
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		_ = f.Close()
		return nil, xerrors.Wrap(errTranscript, "transcript が通常ファイルでない")
	}
	return f, nil
}

// countLine は、user か assistant の1行を件数へ足します。content が文字列でもブロックの配列でもなければ errTranscript です。
func countLine(c *counts, l transcriptLine) error {
	text, blocks, err := lineContent(l)
	if err != nil {
		return err
	}
	if l.Type == "assistant" {
		for _, b := range blocks {
			if b.Type == "tool_use" {
				c.toolCalls++
			}
		}
		return nil
	}
	countUser(c, l, text, blocks)
	return nil
}

// lineContent は、行の content を、文字列ならその文字列として、そうでなければブロックの配列として返します。content が
// 無いか、どちらとしても読めなければ errTranscript です。
func lineContent(l transcriptLine) (string, []contentBlock, error) {
	var text string
	var blocks []contentBlock
	if raw := strings.TrimSpace(string(l.Message.Content)); raw == "" || raw == "null" {
		return "", nil, xerrors.Wrap(errTranscript, "content の無い行があります")
	}
	if json.Unmarshal(l.Message.Content, &text) == nil {
		return text, nil, nil
	}
	if err := json.Unmarshal(l.Message.Content, &blocks); err != nil {
		return "", nil, xerrors.Wrap(errTranscript, "content を解釈できない行があります")
	}
	return "", blocks, nil
}

// countUser は、user の行を件数へ足します。道具の結果の誤りはブロックごとに数える。最後の文が割り込みの印で
// 始まれば割り込み1件、そうでなく人が打った空でない文が在れば発話1件。
func countUser(c *counts, l transcriptLine, text string, blocks []contentBlock) {
	texts := []string{text}
	for _, b := range blocks {
		switch b.Type {
		case "tool_result":
			if b.IsError {
				c.toolFailures++
			}
		case "text":
			texts = append(texts, b.Text)
		}
	}
	switch {
	case strings.HasPrefix(texts[len(texts)-1], interruptPrefix):
		c.interrupts++
	case slices.ContainsFunc(texts, func(s string) bool { return s != "" && humanText(l, s) }):
		c.prompts++
	}
}

// humanText は、行 l の空でない文 text を人が打ったかを返します。知らない出所は人としない。スラッシュコマンドの行も出所は人に
// なるので、出所が人でも、目印で始まる文は除く。
func humanText(l transcriptLine, text string) bool {
	if l.IsCompactSummary {
		return false
	}
	head := strings.TrimSpace(text)
	starts := func(m string) bool { return strings.HasPrefix(head, m) }
	if slices.ContainsFunc(injectedPrefixes, starts) || slices.ContainsFunc(injectedMarkers, starts) {
		return false
	}
	switch {
	case l.Origin.Kind != "":
		return l.Origin.Kind == "human"
	case l.PromptSource != "":
		return slices.Contains(typedSources, l.PromptSource)
	}
	return !slices.ContainsFunc(injectedMarkers, func(m string) bool { return strings.Contains(text, m) })
}
