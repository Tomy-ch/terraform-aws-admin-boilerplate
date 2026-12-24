package closedloop

import (
	"bytes"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/testenv"
)

// t0 は、窓を開く時刻として直に渡す固定の時刻。
var t0 = time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)

const testConfig = `{"marks":["planApprovedAt","commitAt"],"rules":[{"signal":"toolFailures","min":1,"label":"feedback/tooling"}]}`

// clock は、呼ぶたびに1分進む時計。
type clock struct{ t time.Time }

func (c *clock) now() time.Time { c.t = c.t.Add(time.Minute); return c.t }

// newTestStore は、一時ディレクトリに設定を置いた置き場を返します。乱数は呼ぶたびに違う値を返します。
func newTestStore(t *testing.T) Store {
	t.Helper()
	repo := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(repo, ".agents/closed-loop"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(repo, ConfigFile), []byte(testConfig), 0o600))
	c := &clock{t: time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)}
	st := NewStore(repo)
	st.Now = c.now
	st.Rand = &counterReader{}
	return st
}

type counterReader struct{ n byte }

func (r *counterReader) Read(p []byte) (int, error) {
	for i := range p {
		r.n++
		p[i] = 0xa0 + r.n
	}
	return len(p), nil
}

func ev(kind, session, source, trigger string) Event {
	return Event{Kind: kind, Agent: "claude", SessionID: session, Source: source, Trigger: trigger, Transcript: "/x/t.jsonl"}
}

func windows(t *testing.T, st Store) []Window {
	t.Helper()
	ws, err := st.Windows()
	require.NoError(t, err)
	return ws
}

func TestNewStore(t *testing.T) {
	t.Parallel()
	st := NewStore("/repo")
	assert.Equal(t, "/repo", st.Repo)
	assert.Equal(t, filepath.Join("/repo", "tmp/closed-loop"), st.Root)
	assert.NotNil(t, st.Now)
	assert.NotNil(t, st.Rand)
}

func TestStore_OnEvent(t *testing.T) {
	t.Parallel()
	t.Run("startup で窓を開き、session-end で閉じる", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "startup", ""), false))
		require.NoError(t, st.OnEvent(ev(EventSessionEnd, "s1", "", ""), false))
		ws := windows(t, st)
		require.Len(t, ws, 1)
		assert.NotZero(t, ws[0].Closed)
		assert.Equal(t, "/x/t.jsonl", ws[0].Transcript)
	})
	t.Run("手動の圧縮は窓を切り替え、自動の圧縮は同じ窓を続ける", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "startup", ""), false))
		opened := windows(t, st)[0]
		require.NoError(t, st.OnEvent(ev(EventPreCompact, "s1", "", "auto"), false))
		after := windows(t, st)
		require.Len(t, after, 1, "自動の圧縮の直後")
		assert.Equal(t, opened.ID, after[0].ID)
		assert.Zero(t, after[0].Closed)
		cur, ok, err := st.readPointer("current")
		require.NoError(t, err)
		require.True(t, ok)
		assert.Equal(t, opened.ID, cur)
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "compact", ""), false))
		assert.Len(t, windows(t, st), 1)
		require.NoError(t, st.OnEvent(ev(EventPreCompact, "s1", "", "manual"), false))
		ws := windows(t, st)
		require.Len(t, ws, 2)
		assert.NotZero(t, ws[0].Closed)
		assert.Zero(t, ws[1].Closed)
	})
	t.Run("切り替えでは、閉じる窓の終わりと開く窓の始まりが同じ時刻", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "startup", ""), false))
		require.NoError(t, st.OnEvent(ev(EventPreCompact, "s1", "", "manual"), false))
		ws := windows(t, st)
		require.Len(t, ws, 2)
		assert.Equal(t, ws[0].Closed, ws[1].Opened)
	})
	t.Run("clear は窓を切り替える", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "startup", ""), false))
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "clear", ""), false))
		ws := windows(t, st)
		require.Len(t, ws, 2)
		assert.NotZero(t, ws[0].Closed)
		assert.Zero(t, ws[1].Closed)
	})
	t.Run("resume は閉じた窓を開き直して続ける", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "startup", ""), false))
		require.NoError(t, st.OnEvent(ev(EventSessionEnd, "s1", "", ""), false))
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "resume", ""), false))
		ws := windows(t, st)
		require.Len(t, ws, 1)
		assert.Zero(t, ws[0].Closed)
	})
	t.Run("知らない session の resume は窓を開く", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s9", "resume", ""), false))
		assert.Len(t, windows(t, st), 1)
	})
	t.Run("子の session はどの事象でも窓に触れない", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "startup", ""), false))
		for _, e := range []Event{
			ev(EventSessionStart, "c1", "startup", ""),
			ev(EventSessionStart, "s1", "clear", ""),
			ev(EventPreCompact, "s1", "", "manual"),
			ev(EventSessionEnd, "s1", "", ""),
		} {
			require.NoError(t, st.OnEvent(e, true))
		}
		ws := windows(t, st)
		require.Len(t, ws, 1)
		assert.Zero(t, ws[0].Closed)
	})
	t.Run("解釈できない事象は誤りで、窓を作らない", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		for _, e := range []Event{
			ev("stop", "s1", "", ""),
			ev(EventPreCompact, "s1", "", "other"),
			ev(EventSessionStart, "s1", "other", ""),
			ev(EventSessionStart, "../x", "startup", ""),
			{Kind: EventSessionStart, Agent: "gemini", SessionID: "s1", Source: "startup"},
		} {
			require.ErrorIs(t, st.OnEvent(e, false), ErrEvent)
		}
		assert.Empty(t, windows(t, st))
	})
	t.Run("同時の事象でも窓は壊れない", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		st.Now = time.Now
		st.Rand = rand.Reader
		done := make(chan error, 8)
		for i := range 8 {
			go func() { done <- st.OnEvent(ev(EventSessionStart, "s"+strings.Repeat("x", i+1), "startup", ""), false) }()
		}
		for range 8 {
			require.NoError(t, <-done)
		}
		assert.Len(t, windows(t, st), 8)
	})
}

func TestStore_onStart(t *testing.T) {
	t.Parallel()
	t.Run("source が空でも窓を開き、compact は続け、知らない source は ErrEvent", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, st.onStart(ev(EventSessionStart, "s1", "", ""), t0))
		require.NoError(t, st.onStart(ev(EventSessionStart, "s1", "compact", ""), t0))
		assert.Len(t, windows(t, st), 1)
		require.ErrorIs(t, st.onStart(ev(EventSessionStart, "s1", "fork", ""), t0), ErrEvent)
	})
	t.Run("開き直した回数は、閉じた窓を開き直すときだけ1つずつ増える", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "startup", ""), false))
		assert.Equal(t, 0, windows(t, st)[0].Resumes)
		require.NoError(t, st.OnEvent(ev(EventSessionEnd, "s1", "", ""), false))
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "resume", ""), false))
		assert.Equal(t, 1, windows(t, st)[0].Resumes)
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "resume", ""), false))
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "compact", ""), false))
		assert.Equal(t, 1, windows(t, st)[0].Resumes, "開いたままの窓への resume と compact では増えない")
		require.NoError(t, st.OnEvent(ev(EventSessionEnd, "s1", "", ""), false))
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "compact", ""), false))
		ws := windows(t, st)
		require.Len(t, ws, 1)
		assert.Equal(t, 2, ws[0].Resumes)
	})
}

func TestStore_Mark(t *testing.T) {
	t.Parallel()
	t.Run("いまの窓に段を打刻する", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "startup", ""), false))
		require.NoError(t, st.Mark("commitAt"))
		require.NoError(t, st.Mark("commitAt"))
		ws := windows(t, st)
		require.Len(t, ws, 1)
		assert.Len(t, ws[0].Marks["commitAt"], 2)
	})
	t.Run("設定の一覧の外の名前は打刻しない", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "startup", ""), false))
		require.ErrorIs(t, st.Mark("mergedAt"), ErrMark)
		assert.Empty(t, windows(t, st)[0].Marks)
	})
	t.Run("いまの窓を閉じた後の打刻は ErrNoWindow で、閉じた窓に足さない", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "startup", ""), false))
		require.NoError(t, st.OnEvent(ev(EventSessionEnd, "s1", "", ""), false))
		require.ErrorIs(t, st.Mark("commitAt"), ErrNoWindow)
		assert.Empty(t, windows(t, st)[0].Marks)
	})
	t.Run("凍結した窓へは打刻しない", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "startup", ""), false))
		require.NoError(t, st.OnEvent(ev(EventSessionEnd, "s1", "", ""), false))
		w := windows(t, st)[0]
		require.NoError(t, st.Freeze(w))
		require.NoError(t, st.writePointer("current", w.ID))
		require.ErrorIs(t, st.Mark("commitAt"), ErrNoWindow)
	})
	t.Run("窓が無ければ ErrNoWindow", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, newTestStore(t).Mark("commitAt"), ErrNoWindow)
	})
	t.Run("設定が読めなければ ErrConfig", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, os.Remove(filepath.Join(st.Repo, ConfigFile)))
		require.ErrorIs(t, st.Mark("commitAt"), ErrConfig)
	})
}

func TestStore_Freeze(t *testing.T) {
	t.Parallel()
	t.Run("閉じた窓を凍結し、resume でも開き直さない", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "startup", ""), false))
		require.NoError(t, st.OnEvent(ev(EventSessionEnd, "s1", "", ""), false))
		w := windows(t, st)[0]
		require.NoError(t, st.Freeze(w))
		assert.True(t, windows(t, st)[0].Frozen)
		require.NoError(t, st.Freeze(w), "2度目も誤りにしない")
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "resume", ""), false))
		ws := windows(t, st)
		require.Len(t, ws, 2)
		assert.NotZero(t, ws[0].Closed)
	})
	t.Run("開いている窓は ErrOpen で凍結しない", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "startup", ""), false))
		require.ErrorIs(t, st.Freeze(windows(t, st)[0]), ErrOpen)
		assert.False(t, windows(t, st)[0].Frozen)
	})
	t.Run("読んだ後に開き直されて閉じ直した窓は、閉じた時刻が同じでも ErrOpen で凍結しない", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		st.Now = func() time.Time { return t0 }
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "startup", ""), false))
		require.NoError(t, st.OnEvent(ev(EventSessionEnd, "s1", "", ""), false))
		read := windows(t, st)[0]
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "resume", ""), false))
		require.NoError(t, st.OnEvent(ev(EventSessionEnd, "s1", "", ""), false))
		now := windows(t, st)[0]
		require.Equal(t, read.Closed, now.Closed, "時計を止めたので閉じた時刻は同じ")
		assert.Equal(t, read.Resumes+1, now.Resumes)
		require.ErrorIs(t, st.Freeze(read), ErrOpen)
		assert.False(t, windows(t, st)[0].Frozen)
		require.NoError(t, st.Freeze(now))
	})
	t.Run("閉じた時刻だけが数えた時点と違えば ErrOpen で凍結しない", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "startup", ""), false))
		require.NoError(t, st.OnEvent(ev(EventSessionEnd, "s1", "", ""), false))
		w := windows(t, st)[0]
		stale := w
		stale.Closed--
		require.ErrorIs(t, st.Freeze(stale), ErrOpen)
		assert.False(t, windows(t, st)[0].Frozen)
		require.NoError(t, st.Freeze(w))
		assert.True(t, windows(t, st)[0].Frozen)
	})
	t.Run("無い窓は ErrStore", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, newTestStore(t).Freeze(Window{ID: "w20261223T101500Z-a1b2c3d4", Closed: 1}), ErrStore)
	})
}

func TestStore_switchWindow(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	require.NoError(t, st.switchWindow(ev(EventSessionStart, "s1", "clear", ""), t0))
	require.NoError(t, st.switchWindow(ev(EventSessionStart, "s1", "clear", ""), t0.Add(time.Minute)))
	ws := windows(t, st)
	require.Len(t, ws, 2)
	assert.Equal(t, t0.Add(time.Minute).UnixMilli(), ws[0].Closed)
	assert.Zero(t, ws[1].Closed)
}

func TestStore_Windows(t *testing.T) {
	t.Parallel()
	t.Run("置き場が無ければ空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, windows(t, newTestStore(t)))
	})
	t.Run("windows がディレクトリでなければ ErrStore", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, os.MkdirAll(st.Root, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(st.Root, "windows"), nil, 0o600))
		_, err := st.Windows()
		require.ErrorIs(t, err, ErrStore)
	})
	t.Run("窓でない項目は誤り", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, os.MkdirAll(filepath.Join(st.Root, "windows", "junk"), 0o700))
		_, err := st.Windows()
		require.ErrorIs(t, err, ErrStore)
	})
}

func TestValidWindowID(t *testing.T) {
	t.Parallel()
	assert.True(t, ValidWindowID("w20261223T101500Z-a1b2c3d4"))
	assert.False(t, ValidWindowID("w20261223T101500Z-a1b2c3d"))
	assert.False(t, ValidWindowID("../w20261223T101500Z-a1b2c3d4"))
}

func TestStore_open(t *testing.T) {
	t.Parallel()
	t.Run("識別子は形に当たり、12桁以上の数字の連なりを含まない", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		st.Rand = bytes.NewReader([]byte{0x12, 0x34, 0x56, 0x78})
		require.NoError(t, st.open(ev(EventSessionStart, "s1", "startup", ""), t0))
		ws := windows(t, st)
		require.Len(t, ws, 1)
		assert.True(t, ValidWindowID(ws[0].ID))
		assert.NotRegexp(t, `[0-9]{12}`, ws[0].ID)
	})
	t.Run("乱数が読めなければ誤り", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		st.Rand = bytes.NewReader(nil)
		require.ErrorIs(t, st.open(ev(EventSessionStart, "s1", "startup", ""), t0), ErrStore)
	})
}

func TestStore_closeSession(t *testing.T) {
	t.Parallel()
	t.Run("開いた窓を閉じ、いまの窓なら外す", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, st.closeSession("none", t0))
		require.NoError(t, st.open(ev(EventSessionStart, "s1", "startup", ""), t0))
		require.NoError(t, st.closeSession("s1", t0.Add(time.Minute)))
		assert.Equal(t, t0.Add(time.Minute).UnixMilli(), windows(t, st)[0].Closed)
		_, ok, err := st.readPointer("current")
		require.NoError(t, err)
		assert.False(t, ok)
		require.NoError(t, st.closeSession("s1", t0.Add(time.Hour)))
		assert.Equal(t, t0.Add(time.Minute).UnixMilli(), windows(t, st)[0].Closed, "閉じた窓の終わりは動かさない")
	})
	t.Run("いまの窓が別の session の窓なら外さない", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, st.open(ev(EventSessionStart, "s1", "startup", ""), t0))
		require.NoError(t, st.open(ev(EventSessionStart, "s2", "startup", ""), t0))
		s1, _, err := st.sessionWindow("s1")
		require.NoError(t, err)
		s2, _, err := st.sessionWindow("s2")
		require.NoError(t, err)
		require.NoError(t, st.closeSession("s1", t0.Add(time.Minute)))
		cur, ok, err := st.readPointer("current")
		require.NoError(t, err)
		require.True(t, ok)
		assert.Equal(t, s2.ID, cur)
		got1, err := st.readWindow(s1.ID)
		require.NoError(t, err)
		assert.Equal(t, t0.Add(time.Minute).UnixMilli(), got1.Closed)
		got2, err := st.readWindow(s2.ID)
		require.NoError(t, err)
		assert.Zero(t, got2.Closed)
	})
	t.Run("いまの窓が無くても閉じる", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, st.open(ev(EventSessionStart, "s1", "startup", ""), t0))
		require.NoError(t, os.Remove(filepath.Join(st.Root, "current")))
		require.NoError(t, st.closeSession("s1", t0.Add(time.Minute)))
		assert.NotZero(t, windows(t, st)[0].Closed)
	})
}

func TestStore_sessionWindow(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	_, ok, err := st.sessionWindow("s1")
	require.NoError(t, err)
	assert.False(t, ok)
	require.NoError(t, st.open(ev(EventSessionStart, "s1", "startup", ""), t0))
	w, ok, err := st.sessionWindow("s1")
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, "s1", w.SessionID)
}

func TestStore_readWindow(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	id := "w20261223T101500Z-a1b2c3d4"
	require.NoError(t, os.MkdirAll(filepath.Join(st.Root, "windows", id), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(st.Root, "windows", id, "meta.json"), []byte(`{"id":"w20261223T101500Z-ffffffff"}`), 0o600))
	_, err := st.readWindow(id)
	require.ErrorIs(t, err, ErrStore)
}

func Test_readMarks(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	m, err := readMarks(filepath.Join(dir, "none"))
	require.NoError(t, err)
	assert.Empty(t, m)
	good := filepath.Join(dir, "good")
	require.NoError(t, os.WriteFile(good, []byte("commitAt 10\ncommitAt 20\n"), 0o600))
	m, err = readMarks(good)
	require.NoError(t, err)
	assert.Equal(t, []int64{10, 20}, m["commitAt"])
	for _, body := range []string{"commitAt\n", "commitAt x\n", "../etc 1\n"} {
		bad := filepath.Join(dir, "bad")
		require.NoError(t, os.WriteFile(bad, []byte(body), 0o600))
		_, err := readMarks(bad)
		require.ErrorIs(t, err, ErrStore, body)
		assert.NotContains(t, err.Error(), "etc", "中身を出さない")
	}
}

func TestStore_writeMeta(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	w := Window{ID: "w20261223T101500Z-a1b2c3d4", Agent: "codex", SessionID: "s1", Opened: 5_000}
	require.NoError(t, st.writeMeta(w))
	got, err := st.readWindow(w.ID)
	require.NoError(t, err)
	assert.Equal(t, "codex", got.Agent)
	assert.Equal(t, int64(5_000), got.Opened)
}

func TestStore_readPointer(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	_, ok, err := st.readPointer("current")
	require.NoError(t, err)
	assert.False(t, ok)
	require.NoError(t, os.MkdirAll(st.Root, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(st.Root, "current"), []byte("../../etc\n"), 0o600))
	_, _, err = st.readPointer("current")
	require.ErrorIs(t, err, ErrStore)
}

func TestStore_writePointer(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	require.NoError(t, st.writePointer("sessions/s1", "w20261223T101500Z-a1b2c3d4"))
	id, ok, err := st.readPointer("sessions/s1")
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, "w20261223T101500Z-a1b2c3d4", id)
}

func TestWriteFile(t *testing.T) {
	t.Parallel()
	t.Run("ディレクトリを作って書き、一時ファイルを残さない", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, WriteFile(filepath.Join(dir, "a", "f"), []byte("x")))
		data, err := os.ReadFile(filepath.Join(dir, "a", "f"))
		require.NoError(t, err)
		assert.Equal(t, "x", string(data))
		entries, err := os.ReadDir(filepath.Join(dir, "a"))
		require.NoError(t, err)
		assert.Len(t, entries, 1)
	})
	t.Run("親が書けなければ誤りで、元の内容を残す", func(t *testing.T) {
		t.Parallel()
		testenv.RequireNonRoot(t, "root は読み取り専用のディレクトリにも書ける")
		dir := t.TempDir()
		path := filepath.Join(dir, "f")
		require.NoError(t, os.WriteFile(path, []byte("old"), 0o600))
		require.NoError(t, os.Chmod(dir, 0o500))
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
		require.ErrorIs(t, WriteFile(path, []byte("new")), ErrStore)
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		assert.Equal(t, "old", string(data))
	})
}

func TestStore_lock(t *testing.T) {
	t.Parallel()
	t.Run("取れたら解放でき、もう一度取れる", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		release, err := st.lock()
		require.NoError(t, err)
		release()
		release, err = st.lock()
		require.NoError(t, err)
		release()
	})
	t.Run("持ち主がいる間は時間切れで ErrBusy", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		now := time.Now()
		st.Now = func() time.Time { now = now.Add(time.Second); return now }
		release, err := st.lock()
		require.NoError(t, err)
		defer release()
		_, err = st.lock()
		require.ErrorIs(t, err, ErrBusy)
	})
	// 時計を呼ぶたびに1秒進めると、待ちの上限が w 秒なら、時計を w+1 回呼んだところで ErrBusy になる。
	for name, tc := range map[string]struct {
		wait  time.Duration
		calls int
	}{
		"LockWait を縮めれば、その上限の分だけ試して ErrBusy":   {wait: 2 * time.Second, calls: 3},
		"LockWait が0なら、既定の上限まで試して ErrBusy":     {wait: 0, calls: int(stateWait/time.Second) + 1},
		"LockWait が負なら、既定の上限まで試して ErrBusy":     {wait: -time.Second, calls: int(stateWait/time.Second) + 1},
		"LockWait が既定の上限より長ければ、既定の上限で ErrBusy": {wait: 2 * stateWait, calls: int(stateWait/time.Second) + 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := newTestStore(t)
			release, err := st.lock()
			require.NoError(t, err)
			defer release()
			now, calls := t0, 0
			st.Now = func() time.Time { calls++; now = now.Add(time.Second); return now }
			st.LockWait = tc.wait
			_, err = st.lock()
			require.ErrorIs(t, err, ErrBusy)
			assert.Equal(t, tc.calls, calls)
		})
	}
}
