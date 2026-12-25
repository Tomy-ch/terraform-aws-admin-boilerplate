package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"scripts/lib/closedloop"
	"scripts/lib/xerrors"
)

const testConfig = `{"marks":["planApprovedAt","commitAt","prOpenedAt"],"rules":[` +
	`{"signal":"toolFailures","min":1,"label":"feedback/tooling"},` +
	`{"signal":"interrupts","min":1,"label":"feedback/ai-misread"}]}`

var t0 = time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)

// twelveDigits を字面に書かないのは、秘密の走査が fixture を拾うためです。
var twelveDigits = strings.Repeat("7", 12)

// newRepo は、設定を置いた一時のリポジトリ直下と、その置き場を返します。時計は呼ぶたびに10分進みます。
func newRepo(t *testing.T) closedloop.Store {
	t.Helper()
	repo := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(repo, ".agents/closed-loop"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(repo, closedloop.ConfigFile), []byte(testConfig), 0o600))
	st := closedloop.NewStore(repo, t.TempDir())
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

// tline の at は t0 からの分。
type tline struct {
	at      int
	typ     string
	content any
	side    bool
	extra   map[string]any // 同じ名前の欄は置き換える
	drop    string         // 行から外す欄
}

// testSession は、writeTranscript の記録の session。窓の session がこれと違うと、件数は欠測になる。
const testSession = "s1"

func writeTranscript(t *testing.T, lines []tline) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), testSession+".jsonl")
	var b strings.Builder
	for _, l := range lines {
		line := map[string]any{
			"type": l.typ, "sessionId": testSession, "timestamp": t0.Add(time.Duration(l.at) * time.Minute).Format(time.RFC3339),
			"isSidechain": l.side, "message": map[string]any{"content": l.content},
		}
		maps.Copy(line, l.extra)
		delete(line, l.drop)
		data, err := json.Marshal(line)
		require.NoError(t, err)
		b.Write(append(data, '\n'))
	}
	require.NoError(t, os.WriteFile(path, []byte(b.String()), 0o600))
	return path
}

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

func closedWindow(t *testing.T, st closedloop.Store, session, transcript string) {
	t.Helper()
	at := func(m int) closedloop.Store {
		c := st
		c.Now = func() time.Time { return t0.Add(time.Duration(m) * time.Minute) }
		return c
	}
	ev := closedloop.Event{Kind: closedloop.EventSessionStart, Agent: "claude", SessionID: session, Source: "startup", Transcript: transcript}
	require.NoError(t, at(0).OnEvent(ev, false))
	require.NoError(t, at(20).Mark(session, "commitAt"))
	ev.Kind = closedloop.EventSessionEnd
	require.NoError(t, at(60).OnEvent(ev, false))
}

// fakeGH は、git と gh の偽物です。呼び出しの引数と、作った Issue の本文を記録します。
type fakeGH struct {
	mu        sync.Mutex
	calls     [][]string
	origin    string
	authFail  bool
	labels    []string
	issues    []map[string]any // findIssue が読む Issue（number と body）
	recentErr bool
	createErr bool
	createdN  int
	bodies    []string
	entered   chan struct{} // nil でなければ、gh issue create に入ったときに1度だけ知らせる
	gate      chan struct{} // nil でなければ、gh issue create はこれが閉じるまで待つ
	upstream  string        // git remote get-url upstream の応答（origin と取り違えないことを確かめる）
	recent    string        // 空でなければ、findIssue が読む Issue の応答をこの字面にする
	list      string
	listFail  bool
}

func newFake() *fakeGH {
	return &fakeGH{origin: "git@github.com:someone/downstream.git", labels: []string{"feedback", "feedback/tooling"}}
}

func (f *fakeGH) run(stdin []byte, name string, args ...string) ([]byte, error) {
	f.mu.Lock()
	f.calls = append(f.calls, append([]string{name}, args...))
	f.mu.Unlock()
	key := name + " " + strings.Join(args[:min(2, len(args))], " ")
	switch {
	case key == "git remote get-url":
		return f.remoteURL(args[2])
	case key == "gh auth status":
		if f.authFail {
			return nil, errors.New("not logged in")
		}
		return nil, nil
	case name == "gh" && args[0] == "api" && slices.Contains(args, "--paginate"):
		return f.recentIssues()
	case name == "gh" && args[0] == "api":
		return f.label(args[3])
	case key == "gh issue list" && slices.Contains(args, "--label"):
		if f.listFail {
			return nil, errors.New("list failed")
		}
		return []byte(f.list), nil
	case key == "gh issue create":
		return f.create(stdin, args)
	}
	return nil, xerrors.New("unexpected call " + strings.Join(args, " "))
}

func (f *fakeGH) remoteURL(name string) ([]byte, error) {
	remote := map[string]string{"origin": f.origin, "upstream": f.upstream}[name]
	if remote == "" {
		return nil, errors.New("no such remote")
	}
	return []byte(remote + "\n"), nil
}

// recentIssues は、Issue を探す gh api --paginate の応答。recent を決めていればそれを、そうでなければ作った Issue を
// 1行ずつの JSON で返す。
func (f *fakeGH) recentIssues() ([]byte, error) {
	if f.recentErr {
		return nil, errors.New("api failed")
	}
	if f.recent != "" {
		return []byte(f.recent), nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var b strings.Builder
	for _, i := range f.issues {
		data, err := json.Marshal(i)
		if err != nil {
			return nil, err
		}
		b.Write(append(data, '\n'))
	}
	return []byte(b.String()), nil
}

func (f *fakeGH) label(path string) ([]byte, error) {
	for _, l := range f.labels {
		if strings.HasSuffix(path, "/labels/"+url.PathEscape(l)) {
			return []byte(l + "\n"), nil
		}
	}
	return nil, errors.New("HTTP 404")
}

// create は、gh issue create の応答。gate があれば、作る前にそこで止まる。
func (f *fakeGH) create(stdin []byte, args []string) ([]byte, error) {
	if f.entered != nil {
		f.entered <- struct{}{}
	}
	if f.gate != nil {
		<-f.gate
	}
	if f.createErr {
		return nil, errors.New("create failed")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.createdN++
	n := 100 + f.createdN
	f.bodies = append(f.bodies, string(stdin))
	f.issues = append(f.issues, map[string]any{"number": n, "body": string(stdin)})
	repo := strings.TrimPrefix(flagValue(args, "--repo"), "github.com/")
	return []byte(fmt.Sprintf("https://github.com/%s/issues/%d\n", repo, n)), nil
}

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
