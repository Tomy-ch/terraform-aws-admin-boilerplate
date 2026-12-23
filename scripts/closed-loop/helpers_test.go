package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/closedloop"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const testConfig = `{"marks":["planApprovedAt","commitAt","prOpenedAt"],"rules":[` +
	`{"signal":"toolFailures","min":1,"label":"feedback/tooling"},` +
	`{"signal":"interrupts","min":1,"label":"feedback/ai-misread"}]}`

var t0 = time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)

// twelveDigits は、アカウントの識別子と同じ桁数の数字の連なり。字面に書かないのは、秘密の走査が fixture を拾うためです。
var twelveDigits = strings.Repeat("7", 12)

// newRepo は、設定を置いた一時のリポジトリ直下と、その置き場を返します。時計は呼ぶたびに10分進みます。
func newRepo(t *testing.T) closedloop.Store {
	t.Helper()
	repo := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(repo, ".agents/closed-loop"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(repo, closedloop.ConfigFile), []byte(testConfig), 0o600))
	st := closedloop.NewStore(repo)
	var mu sync.Mutex
	now := t0
	st.Now = func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		now = now.Add(10 * time.Minute)
		return now
	}
	st.Rand = rand.Reader
	return st
}

func loadConfig(t *testing.T, st closedloop.Store) closedloop.Config {
	t.Helper()
	cfg, err := closedloop.LoadConfig(st.Repo)
	require.NoError(t, err)
	return cfg
}

// transcriptLines は、Claude の transcript の行の一覧を組みます。at は t0 からの分。
type tline struct {
	at      int
	typ     string
	content any
	side    bool
}

func writeTranscript(t *testing.T, lines []tline) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "session.jsonl")
	var b strings.Builder
	for _, l := range lines {
		data, err := json.Marshal(map[string]any{
			"type": l.typ, "timestamp": t0.Add(time.Duration(l.at) * time.Minute).Format(time.RFC3339),
			"isSidechain": l.side, "message": map[string]any{"content": l.content},
		})
		require.NoError(t, err)
		b.Write(append(data, '\n'))
	}
	require.NoError(t, os.WriteFile(path, []byte(b.String()), 0o600))
	return path
}

// workTranscript は、発話2件・ツールの呼び出し2件・失敗1件・中断1件を持つ transcript。
func workTranscript(t *testing.T) string {
	t.Helper()
	return writeTranscript(t, []tline{
		{at: 11, typ: "user", content: "secret prompt text /home/user/project " + twelveDigits},
		{at: 12, typ: "assistant", content: []map[string]any{{"type": "tool_use"}, {"type": "tool_use"}}},
		{at: 13, typ: "user", content: []map[string]any{{"type": "tool_result", "is_error": true}, {"type": "tool_result"}}},
		{at: 14, typ: "user", content: []map[string]any{{"type": "text", "text": "[Request interrupted by user]"}}},
		{at: 15, typ: "user", content: []map[string]any{{"type": "text", "text": "next"}}},
	})
}

// closedWindow は、t0 に開き、20分に commitAt を打刻し、60分に閉じた窓を置き場に作ります。
func closedWindow(t *testing.T, st closedloop.Store, session, transcript string) {
	t.Helper()
	at := func(m int) closedloop.Store {
		c := st
		c.Now = func() time.Time { return t0.Add(time.Duration(m) * time.Minute) }
		return c
	}
	ev := closedloop.Event{Kind: closedloop.EventSessionStart, Agent: "claude", SessionID: session, Source: "startup", Transcript: transcript}
	require.NoError(t, at(0).OnEvent(ev, false))
	require.NoError(t, at(20).Mark("commitAt"))
	ev.Kind = closedloop.EventSessionEnd
	require.NoError(t, at(60).OnEvent(ev, false))
}

// fakeGH は、git と gh の偽物です。呼び出しの引数を記録します。
type fakeGH struct {
	mu        sync.Mutex
	calls     [][]string
	origin    string
	authFail  bool
	labels    []string
	existing  int
	createErr bool
	created   int
	delay     time.Duration
	list      string // weekly が読む gh issue list の応答
	listFail  bool
}

func newFake() *fakeGH {
	return &fakeGH{origin: "git@github.com:someone/downstream.git", labels: []string{"feedback", "feedback/tooling"}}
}

func (f *fakeGH) run(name string, args ...string) ([]byte, error) {
	f.mu.Lock()
	f.calls = append(f.calls, append([]string{name}, args...))
	f.mu.Unlock()
	key := name + " " + strings.Join(args[:min(2, len(args))], " ")
	switch key {
	case "git remote get-url":
		if f.origin == "" {
			return nil, errors.New("no origin")
		}
		return []byte(f.origin + "\n"), nil
	case "gh auth status":
		if f.authFail {
			return nil, errors.New("not logged in")
		}
		return nil, nil
	case "gh label list":
		ls := make([]map[string]string, len(f.labels))
		for i, l := range f.labels {
			ls[i] = map[string]string{"name": l}
		}
		return json.Marshal(ls)
	case "gh issue list":
		if slices.Contains(args, "--limit") {
			if f.listFail {
				return nil, errors.New("list failed")
			}
			return []byte(f.list), nil
		}
		if f.existing > 0 {
			return []byte(fmt.Sprintf(`[{"number":%d}]`, f.existing)), nil
		}
		return []byte(`[]`), nil
	case "gh issue create":
		time.Sleep(f.delay)
		if f.createErr {
			return nil, errors.New("create failed")
		}
		f.mu.Lock()
		f.created++
		n := 100 + f.created
		f.mu.Unlock()
		return []byte(fmt.Sprintf("https://github.com/%s/issues/%d\n", flagValue(args, "--repo"), n)), nil
	}
	return nil, xerrors.New("unexpected call " + strings.Join(args, " "))
}

// creates は、gh issue create の呼び出しの引数の一覧を返します。
func (f *fakeGH) creates() [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out [][]string
	for _, c := range f.calls {
		if len(c) > 2 && c[0] == "gh" && c[1] == "issue" && c[2] == "create" {
			out = append(out, c)
		}
	}
	return out
}

// repos は、gh の呼び出しが --repo に渡した値の一覧を返します。
func (f *fakeGH) repos() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.calls {
		if c[0] == "gh" && slices.Contains(c, "--repo") {
			out = append(out, flagValue(c, "--repo"))
		}
	}
	return out
}

func flagValue(args []string, flag string) string {
	for i, a := range args {
		if a == flag && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func indexOf(t *testing.T, st closedloop.Store) map[string]indexEntry {
	t.Helper()
	idx, err := readIndex(st.Root)
	require.NoError(t, err)
	return idx
}
