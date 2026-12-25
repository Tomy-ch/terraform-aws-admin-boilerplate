package closedloop

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/testenv"
	"scripts/lib/xerrors"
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
	st := NewStore(repo, t.TempDir())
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
	st := NewStore("/repo", "/common")
	assert.Equal(t, "/repo", st.Repo)
	assert.Equal(t, filepath.Join("/common", "closed-loop"), st.Root)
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
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "compact", ""), false))
		assert.Len(t, windows(t, st), 1)
		require.NoError(t, st.Mark("s1", "commitAt"))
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
	t.Run("閉じた後の resume は、閉じた窓に触れず、新しい窓を開く", func(t *testing.T) {
		t.Parallel()
		for _, source := range []string{"resume", "compact"} {
			st := newTestStore(t)
			require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "startup", ""), false))
			require.NoError(t, st.OnEvent(ev(EventSessionEnd, "s1", "", ""), false))
			closed := windows(t, st)[0]
			require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", source, ""), false))
			ws := windows(t, st)
			require.Len(t, ws, 2, source)
			assert.Equal(t, closed, ws[0], source)
			assert.Zero(t, ws[1].Closed, source)
			require.NoError(t, st.Mark("s1", "commitAt"), source)
			require.NoError(t, st.OnEvent(ev(EventSessionEnd, "s1", "", ""), false))
			ws = windows(t, st)
			assert.Equal(t, closed, ws[0], source)
			assert.Len(t, ws[1].Marks["commitAt"], 1, source)
			assert.NotZero(t, ws[1].Closed, source)
		}
	})
	t.Run("SessionEnd を経ずに終わった session の resume は、開いたままの窓を続ける", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "startup", ""), false))
		opened := windows(t, st)
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "resume", ""), false))
		assert.Equal(t, opened, windows(t, st))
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
}

func TestStore_Mark(t *testing.T) {
	t.Parallel()
	t.Run("session の開いた窓に段を打刻する", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "startup", ""), false))
		require.NoError(t, st.Mark("s1", "commitAt"))
		require.NoError(t, st.Mark("s1", "commitAt"))
		ws := windows(t, st)
		require.Len(t, ws, 1)
		assert.Len(t, ws[0].Marks["commitAt"], 2)
		assert.NoDirExists(t, filepath.Join(st.Repo, "tmp"), "書けるなら一時置きを使わない")
	})
	t.Run("同じ clone で動く2つの session の打刻は、互いの窓に入らない", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "startup", ""), false))
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s2", "startup", ""), false))
		require.NoError(t, st.Mark("s1", "commitAt"))
		require.NoError(t, st.Mark("s2", "planApprovedAt"))
		ws := windows(t, st)
		require.Len(t, ws, 2)
		assert.Equal(t, []string{"commitAt"}, slices.Collect(maps.Keys(ws[0].Marks)))
		assert.Equal(t, []string{"planApprovedAt"}, slices.Collect(maps.Keys(ws[1].Marks)))
	})
	t.Run("ある checkout で開いた窓に、同じ clone の別の checkout から打刻できる", func(t *testing.T) {
		t.Parallel()
		st, other := newTestStore(t), newTestStore(t)
		other.Root = st.Root
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "startup", ""), false))
		require.NoError(t, other.Mark("s1", "commitAt"))
		assert.Len(t, windows(t, st)[0].Marks["commitAt"], 1)
	})
	t.Run("設定の一覧の外の名前は打刻しない", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "startup", ""), false))
		require.ErrorIs(t, st.Mark("s1", "mergedAt"), ErrMark)
		assert.Empty(t, windows(t, st)[0].Marks)
	})
	t.Run("窓を閉じた後の打刻は ErrNoWindow で、閉じた窓に足さない", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "startup", ""), false))
		require.NoError(t, st.OnEvent(ev(EventSessionEnd, "s1", "", ""), false))
		require.ErrorIs(t, st.Mark("s1", "commitAt"), ErrNoWindow)
		assert.Empty(t, windows(t, st)[0].Marks)
	})
	t.Run("窓の無い session、空の session、形の外の session は ErrNoWindow", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "startup", ""), false))
		for _, session := range []string{"s2", "", "../windows"} {
			require.ErrorIs(t, st.Mark(session, "commitAt"), ErrNoWindow, session)
		}
		assert.Empty(t, windows(t, st)[0].Marks)
	})
	t.Run("設定が読めなければ ErrConfig", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, os.Remove(filepath.Join(st.Repo, ConfigFile)))
		require.ErrorIs(t, st.Mark("s1", "commitAt"), ErrConfig)
	})
}

func TestStore_openWindow(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	_, err := st.openWindow("s1")
	require.ErrorIs(t, err, ErrNoWindow)
	require.NoError(t, st.open(ev(EventSessionStart, "s1", "startup", ""), t0))
	w, err := st.openWindow("s1")
	require.NoError(t, err)
	assert.Equal(t, "s1", w.SessionID)
	require.NoError(t, st.closeSession("s1", t0))
	_, err = st.openWindow("s1")
	require.ErrorIs(t, err, ErrNoWindow)
}

func Test_markLine(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "commitAt 10\n", markLine("commitAt", 10))
}

func TestStore_appendMarks(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	require.ErrorIs(t, st.appendMarks("none", "commitAt 1\n"), ErrStore)
	require.NoError(t, st.open(ev(EventSessionStart, "s1", "startup", ""), t0))
	id := windows(t, st)[0].ID
	require.NoError(t, st.appendMarks(id, "commitAt 2\n"))
	require.NoError(t, st.appendMarks(id, "commitAt 1\n"))
	assert.Equal(t, []int64{1, 2}, windows(t, st)[0].Marks["commitAt"], "前の行を残し、早い順に読む")
}

func TestStore_apply(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	require.NoError(t, st.apply(ev(EventSessionStart, "s1", "startup", ""), t0))
	assert.Equal(t, t0.UnixMilli(), windows(t, st)[0].Opened)
	require.ErrorIs(t, st.apply(ev("stop", "s1", "", ""), t0), ErrEvent)
}

func TestStore_create(t *testing.T) {
	t.Parallel()
	t.Run("窓を置き、作りかけを残さない", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, os.MkdirAll(st.Root, 0o700))
		w := Window{ID: "w20261223T101500Z-a1b2c3d4", Agent: "codex", SessionID: "s1", Opened: 5}
		require.NoError(t, st.create(w))
		got, err := st.readWindow(w.ID)
		require.NoError(t, err)
		assert.Equal(t, "codex", got.Agent)
		entries, err := os.ReadDir(st.Root)
		require.NoError(t, err)
		assert.Len(t, entries, 1)
	})
	t.Run("ロックを取らずに読む側に、meta の無い窓を見せない", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		done := make(chan error, 1)
		go func() {
			var err error
			for i := range 200 {
				err = xerrors.Join(err, st.OnEvent(ev(EventSessionStart, "s"+strconv.Itoa(i), "startup", ""), false))
			}
			done <- err
		}()
		for {
			_, err := st.Windows()
			require.NoError(t, err)
			select {
			case err := <-done:
				require.NoError(t, err)
				return
			default:
			}
		}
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
	t.Run("その session の開いた窓だけを閉じ、閉じた窓の終わりは動かさない", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, st.closeSession("none", t0))
		require.NoError(t, st.open(ev(EventSessionStart, "s1", "startup", ""), t0))
		require.NoError(t, st.open(ev(EventSessionStart, "s2", "startup", ""), t0))
		require.NoError(t, st.closeSession("s1", t0.Add(time.Minute)))
		require.NoError(t, st.closeSession("s1", t0.Add(time.Hour)))
		s1, _, err := st.sessionWindow("s1")
		require.NoError(t, err)
		assert.Equal(t, t0.Add(time.Minute).UnixMilli(), s1.Closed)
		s2, _, err := st.sessionWindow("s2")
		require.NoError(t, err)
		assert.Zero(t, s2.Closed)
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

func Test_parseMarks(t *testing.T) {
	t.Parallel()
	m, err := parseMarks(strings.NewReader("commitAt 30\nplanApprovedAt 5\ncommitAt 10\n"))
	require.NoError(t, err)
	assert.Equal(t, map[string][]int64{"commitAt": {10, 30}, "planApprovedAt": {5}}, m)
	_, err = parseMarks(strings.NewReader("commitAt 1\n" + strings.Repeat("x", bufio.MaxScanTokenSize+1)))
	require.ErrorIs(t, err, ErrStore, "読み切れない打刻を、読めた所までで返さない")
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

func Test_writeMeta(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	w := Window{ID: "w20261223T101500Z-a1b2c3d4", Agent: "codex", SessionID: "s1", Opened: 5_000}
	require.NoError(t, writeMeta(filepath.Join(st.Root, "windows", w.ID), w))
	got, err := st.readWindow(w.ID)
	require.NoError(t, err)
	assert.Equal(t, "codex", got.Agent)
	assert.Equal(t, int64(5_000), got.Opened)
}

func TestStore_readPointer(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	_, ok, err := st.readPointer("sessions/s1")
	require.NoError(t, err)
	assert.False(t, ok)
	require.NoError(t, os.MkdirAll(filepath.Join(st.Root, "sessions"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(st.Root, "sessions", "s1"), []byte("../../etc\n"), 0o600))
	_, _, err = st.readPointer("sessions/s1")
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
