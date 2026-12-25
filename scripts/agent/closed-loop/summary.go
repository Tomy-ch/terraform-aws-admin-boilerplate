package main

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"scripts/lib/closedloop"
	"scripts/lib/xerrors"
)

// errTranscript は、transcript を件数へ数えられないことを表します。件数は欠測として送ります。
var errTranscript = xerrors.New("transcript を数えられません")

// counts は、窓の間に transcript に現れた件数です。known が偽なら欠測です。
type counts struct {
	known        bool
	prompts      int
	toolCalls    int
	toolFailures int
	interrupts   int
}

// summary は、1つの窓から送ってよい事実だけを集めたものです。本文や transcript の文字列を持ちません。
type summary struct {
	id      string
	agent   string
	minutes int64
	marks   map[string][]int64 // 段の名前 → 窓の開始からの分
	counts  counts
	labels  []string
}

// interruptPrefix は、利用者が作業を中断したときに transcript に残る発話の頭。
const interruptPrefix = "[Request interrupted by user"

// summarize は、閉じた窓 w を summary にします。Claude の窓だけ transcript を数え、Codex の窓は件数を欠測にします。
func summarize(w closedloop.Window, cfg closedloop.Config) summary {
	const minute = int64(time.Minute / time.Millisecond)
	s := summary{id: w.ID, agent: w.Agent, minutes: (w.Closed - w.Opened) / minute, marks: map[string][]int64{}}
	for _, name := range cfg.Marks {
		for _, at := range w.Marks[name] {
			s.marks[name] = append(s.marks[name], max(0, (at-w.Opened)/minute))
		}
	}
	if w.Agent == "claude" {
		if c, err := countTranscript(w.Transcript, time.UnixMilli(w.Opened), time.UnixMilli(w.Closed)); err == nil {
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

// transcriptLine は、Claude の transcript の1行のうち数えるのに要る欄です。
type transcriptLine struct {
	Type        string    `json:"type"`
	Timestamp   time.Time `json:"timestamp"`
	IsSidechain bool      `json:"isSidechain"`
	IsMeta      bool      `json:"isMeta"`
	Message     struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type contentBlock struct {
	Type    string `json:"type"`
	Text    string `json:"text"`
	IsError bool   `json:"is_error"`
}

// countTranscript は、path の transcript のうち [from, to) の時刻の行を数えます。subagent の行（isSidechain）は数えません。
// 解釈できない行が1つでもあれば、件数を出さずに errTranscript です。
func countTranscript(path string, from, to time.Time) (counts, error) {
	if !filepath.IsAbs(path) || filepath.Ext(path) != ".jsonl" {
		return counts{}, xerrors.Wrap(errTranscript, "transcript の場所の形が誤り")
	}
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return counts{}, xerrors.Wrapf(errTranscript, "%v", err)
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
		if err := countLine(&c, l); err != nil {
			return counts{}, err
		}
	}
	if err := sc.Err(); err != nil {
		return counts{}, xerrors.Wrapf(errTranscript, "%v", err)
	}
	return c, nil
}

// countLine は、1行を件数へ足します。content が文字列でもブロックの配列でもなければ errTranscript です。
func countLine(c *counts, l transcriptLine) error {
	if l.Type != "user" && l.Type != "assistant" {
		return nil
	}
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
	countUser(c, text, blocks)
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

// countUser は、user の行を件数へ足します。道具の結果の誤りを数え、文字列か text のブロックがあれば、割り込みの印で
// 始まるものを割り込みとして、ほかを依頼として数える。
func countUser(c *counts, text string, blocks []contentBlock) {
	prompt := text != ""
	for _, b := range blocks {
		switch b.Type {
		case "tool_result":
			if b.IsError {
				c.toolFailures++
			}
		case "text":
			text = b.Text
			prompt = true
		}
	}
	switch {
	case strings.HasPrefix(text, interruptPrefix):
		c.interrupts++
	case prompt:
		c.prompts++
	}
}
