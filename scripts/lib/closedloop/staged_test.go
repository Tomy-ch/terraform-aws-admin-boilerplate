package closedloop

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/testenv"
	"scripts/lib/xerrors"
)

// minute は、t0 から m 分のミリ秒。
func minute(m int) int64 { return t0.Add(time.Duration(m) * time.Minute).UnixMilli() }

func sessionDir(st Store, session string) string {
	return filepath.Join(st.Repo, "tmp/closed-loop/staged", "session.claude."+session)
}

// putStaged は、checkout from が置いた打刻を st の一時置きに書き、そのパスを返します。
func putStaged(t *testing.T, st Store, from, session, name string, ms int64) string {
	t.Helper()
	return putRaw(t, st, session, strconv.FormatInt(ms, 10)+"."+name+".0a", "-\t-\n\n"+from+"\n")
}

func putRaw(t *testing.T, st Store, session, file, body string) string {
	t.Helper()
	require.NoError(t, os.MkdirAll(sessionDir(st, session), 0o700))
	path := filepath.Join(sessionDir(st, session), file)
	require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
	return path
}

func here(t *testing.T, st Store) string {
	t.Helper()
	from, err := st.checkout()
	require.NoError(t, err)
	return from
}

// opened は、session s1 の窓を t0 に開いた置き場を返します。
func opened(t *testing.T) Store {
	t.Helper()
	st := newTestStore(t)
	require.NoError(t, st.open(ev(EventSessionStart, "s1", "startup", ""), t0))
	return st
}

// readOnly は、置き場へ書けない間だけ f を動かします。
func readOnly(t *testing.T, st Store, f func()) {
	t.Helper()
	testenv.RequireNonRoot(t, "root は読み取り専用の置き場にも書ける")
	lock := filepath.Join(st.Root, "state.lock")
	require.NoError(t, os.Chmod(lock, 0o400))
	require.NoError(t, os.Chmod(st.Root, 0o500))
	defer func() {
		require.NoError(t, os.Chmod(st.Root, 0o700))
		require.NoError(t, os.Chmod(lock, 0o600))
	}()
	f()
}

func TestStore_checkout(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	link := filepath.Join(t.TempDir(), "link")
	require.NoError(t, os.Symlink(st.Repo, link))
	other := NewStore(link, "/common")
	assert.Equal(t, here(t, st), here(t, other), "別の名前で開いても同じ字面になる")
	_, err := NewStore(filepath.Join(st.Repo, "none"), "/common").checkout()
	require.ErrorIs(t, err, ErrStore)
}

func TestStore_stage(t *testing.T) {
	t.Parallel()
	t.Run("置き場に書けなければ checkout に一時的に置き、書けるようになった次の事象で窓へ移す", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "startup", ""), false))
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s2", "startup", ""), false))
		require.NoError(t, st.OnEvent(ev(EventSessionEnd, "s2", "", ""), false))
		readOnly(t, st, func() {
			require.NoError(t, st.Mark("s1", "commitAt"))
			require.NoError(t, st.Mark("s1", "commitAt"))
			require.ErrorIs(t, st.Mark("s2", "commitAt"), ErrNoWindow)
			require.ErrorIs(t, st.Mark("s3", "commitAt"), ErrNoWindow)
		})
		assert.Empty(t, windows(t, st)[0].Marks)
		files, err := os.ReadDir(sessionDir(st, "s1"))
		require.NoError(t, err)
		require.Len(t, files, 2)
		assert.Regexp(t, `^[0-9]+\.commitAt\.[0-9a-f]{8}$`, files[0].Name())
		data, err := os.ReadFile(filepath.Join(sessionDir(st, "s1"), files[0].Name()))
		require.NoError(t, err)
		assert.Equal(t, "-\t-\n\n"+here(t, st)+"\n", string(data))
		for _, s := range []string{"s2", "s3"} {
			assert.NoDirExists(t, sessionDir(st, s), "開いた窓の無い session の打刻は置かない")
		}
		require.NoError(t, st.OnEvent(ev(EventSessionEnd, "s1", "", ""), false))
		w := windows(t, st)[0]
		assert.Len(t, w.Marks["commitAt"], 2)
		assert.NotZero(t, w.Closed)
		assert.NoDirExists(t, sessionDir(st, "s1"))
	})
	t.Run("回収と並んで置いても、打刻は1つも失われない", func(t *testing.T) {
		t.Parallel()
		st := opened(t)
		w := windows(t, st)[0]
		done := make(chan error, 1)
		go func() {
			writer := st
			writer.Rand = rand.Reader
			var err error
			for i := range 300 {
				err = xerrors.Join(err, writer.stage(w, "commitAt", t0.Add(time.Duration(i)*time.Second)))
			}
			done <- err
		}()
		for running := true; running; {
			select {
			case err := <-done:
				require.NoError(t, err)
				running = false
			default:
			}
			require.NoError(t, st.Collect())
		}
		assert.Len(t, windows(t, st)[0].Marks["commitAt"], 300)
	})
	t.Run("一時置きの場所を作れなければ ErrStore", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, os.WriteFile(filepath.Join(st.Repo, "tmp"), nil, 0o600))
		require.ErrorIs(t, st.stage(Window{Agent: "claude", SessionID: "s1"}, "commitAt", t0), ErrStore)
	})
}

func TestStore_Collect(t *testing.T) {
	t.Parallel()
	t.Run("打刻を、その時刻を含む同じ session の窓へ入れ、当たらない打刻は捨てる", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		// s1 の窓は 10〜20 と 20〜、s2 の窓は 0〜。
		require.NoError(t, st.open(ev(EventSessionStart, "s2", "startup", ""), t0))
		require.NoError(t, st.open(ev(EventSessionStart, "s1", "startup", ""), t0.Add(10*time.Minute)))
		require.NoError(t, st.switchWindow(ev(EventSessionStart, "s1", "clear", ""), t0.Add(20*time.Minute)))
		putStaged(t, st, here(t, st), "s1", "planApprovedAt", minute(15))
		for _, m := range []int{9, 10, 20, 99} {
			putStaged(t, st, here(t, st), "s1", "commitAt", minute(m))
		}
		require.NoError(t, st.Collect())
		got := map[string]map[string][]int64{}
		for _, w := range windows(t, st) {
			got[w.SessionID+" "+time.UnixMilli(w.Opened).UTC().Format("04")] = w.Marks
		}
		assert.Equal(t, map[string]map[string][]int64{
			"s2 00": {},
			"s1 10": {"commitAt": {minute(10)}, "planApprovedAt": {minute(15)}},
			"s1 20": {"commitAt": {minute(20), minute(99)}},
		}, got)
		files, err := os.ReadDir(sessionDir(st, "s1"))
		require.NoError(t, err, "開いた窓の session の場所は残す")
		assert.Empty(t, files)
		require.NoError(t, st.Collect(), "移した後にもう1度移しても増えない")
	})
	t.Run("一時置きが無ければ何もしない", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, st.Collect())
		assert.NoDirExists(t, filepath.Join(st.Repo, "tmp"))
	})
	t.Run("置き場の持ち主がいる間は移さない", func(t *testing.T) {
		t.Parallel()
		st := opened(t)
		path := putStaged(t, st, here(t, st), "s1", "commitAt", minute(1))
		release, err := st.lock()
		require.NoError(t, err)
		defer release()
		st.LockWait = time.Minute / 2
		require.ErrorIs(t, st.Collect(), ErrBusy)
		assert.FileExists(t, path)
	})
}

func TestStore_collect(t *testing.T) {
	t.Parallel()
	t.Run("tmp が同じ場所を指す別の checkout の打刻は、移さず、消さず、知らせない", func(t *testing.T) {
		t.Parallel()
		shared := t.TempDir()
		st, other := opened(t), opened(t)
		for _, s := range []Store{st, other} {
			require.NoError(t, os.Symlink(shared, filepath.Join(s.Repo, "tmp")))
		}
		mine := putStaged(t, st, here(t, st), "s1", "commitAt", minute(1))
		theirs := putStaged(t, other, here(t, other), "s1", "commitAt", minute(2))
		// 段の名前が違うリポジトリの打刻も、こちらの一覧とは照らさない。
		named := putStaged(t, other, here(t, other), "s1", "otherAt", minute(3))
		require.NoError(t, st.Collect())
		assert.Equal(t, map[string][]int64{"commitAt": {minute(1)}}, windows(t, st)[0].Marks)
		assert.NoFileExists(t, mine)
		assert.FileExists(t, theirs)
		assert.FileExists(t, named)
		require.NoError(t, os.Remove(named))
		require.NoError(t, other.Collect())
		assert.Equal(t, map[string][]int64{"commitAt": {minute(2)}}, windows(t, other)[0].Marks)
	})
	t.Run("一時置きが壊れていても、事象は窓に反映する", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		putRaw(t, st, "s0", "x", "broken")
		require.ErrorIs(t, st.OnEvent(ev(EventSessionStart, "s1", "startup", ""), false), ErrStaged)
		assert.Len(t, windows(t, st), 1)
	})
	t.Run("session の名前でないディレクトリは読まない", func(t *testing.T) {
		t.Parallel()
		st := opened(t)
		path := putStaged(t, st, here(t, st), "s1", "commitAt", minute(1))
		staged := filepath.Dir(filepath.Dir(path))
		for _, name := range []string{"session.worktree.s1", "claude.s1", "session.claude", "session.claude.a b"} {
			require.NoError(t, os.Rename(filepath.Dir(path), filepath.Join(staged, name)))
			require.NoError(t, st.Collect(), name)
			assert.FileExists(t, filepath.Join(staged, name, filepath.Base(path)))
			require.NoError(t, os.Rename(filepath.Join(staged, name), filepath.Dir(path)))
		}
	})
	t.Run("symlink の session は、たどらず、ErrStore で知らせる", func(t *testing.T) {
		t.Parallel()
		st := opened(t)
		path := putStaged(t, st, here(t, st), "s1", "commitAt", minute(1))
		elsewhere := filepath.Join(st.Repo, "tmp", "elsewhere")
		require.NoError(t, os.Rename(filepath.Dir(path), elsewhere))
		require.NoError(t, os.Symlink("../../elsewhere", filepath.Dir(path)))
		require.ErrorIs(t, st.Collect(), ErrStore)
		assert.FileExists(t, filepath.Join(elsewhere, filepath.Base(path)))
	})
}

func TestStore_newCollector(t *testing.T) {
	t.Parallel()
	st := opened(t)
	c, err := st.newCollector()
	require.NoError(t, err)
	assert.Equal(t, here(t, st), c.from)
	assert.Equal(t, []string{"planApprovedAt", "commitAt"}, c.marks)
	assert.Len(t, c.windows, 1)
	require.NoError(t, os.Remove(filepath.Join(st.Repo, ConfigFile)))
	_, err = st.newCollector()
	require.ErrorIs(t, err, ErrConfig)
}

func Test_collector_closed(t *testing.T) {
	t.Parallel()
	c := collector{windows: []Window{{SessionID: "s1", Closed: 1}, {SessionID: "s1"}, {SessionID: "s2", Closed: 1}}}
	assert.False(t, c.closed("s1"), "開いた窓が残っている")
	assert.True(t, c.closed("s2"))
	assert.False(t, c.closed("s3"), "知らない session")
}

func Test_collector_session(t *testing.T) {
	t.Parallel()
	st := opened(t)
	from := here(t, st)
	good := "-\t-\n\n" + from + "\n"
	at := strconv.FormatInt(minute(1), 10)
	putStaged(t, st, from, "s1", "commitAt", minute(1))
	kept := []string{
		putRaw(t, st, "s1", at+".commitAt.1a", ""),
		putRaw(t, st, "s1", at+".commitAt.2a", "-\t-\n\n"),
		putRaw(t, st, "s1", at+".commitAt.3a", "-\t-\n\nsecret\n"),
		putRaw(t, st, "s1", at+".commitAt.4a", good+"x\n"),
		putRaw(t, st, "s1", at+".commitAt.9a", good+"x"),
		putRaw(t, st, "s1", at+".commitAt.5a", "-\t-\n"+strings.Repeat("x", maxStagedSize)+"\n"+from+"\n"),
		putRaw(t, st, "s1", at+".mergedAt.6a", good),
		putRaw(t, st, "s1", "x.commitAt.7a", good),
		putRaw(t, st, "s1", at+"commitAt", good),
	}
	writing := putRaw(t, st, "s1", "."+at+".commitAt.8a", "-")
	err := st.Collect()
	require.ErrorIs(t, err, ErrStaged)
	assert.NotContains(t, err.Error(), "secret")
	assert.Equal(t, map[string][]int64{"commitAt": {minute(1)}}, windows(t, st)[0].Marks, "読める打刻は移す")
	for _, path := range append(kept, writing) {
		assert.FileExists(t, path, "読めない打刻と書きかけは残す")
	}
	require.ErrorIs(t, st.Collect(), ErrStaged, "残っている間は知らせる")
}

func Test_collector_move(t *testing.T) {
	t.Parallel()
	st := opened(t)
	require.NoError(t, st.closeSession("s1", t0.Add(time.Minute)))
	c, err := st.newCollector()
	require.NoError(t, err)
	for _, ms := range []int64{minute(0) - 1, minute(0), minute(1) - 1, minute(1)} {
		require.NoError(t, c.move("s1", "commitAt", ms))
		require.NoError(t, c.move("s2", "commitAt", ms))
	}
	assert.Equal(t, []int64{minute(0), minute(1) - 1}, windows(t, st)[0].Marks["commitAt"], "窓は始まりを含み、終わりを含まない")
}

func Test_stagedFrom(t *testing.T) {
	t.Parallel()
	path := t.TempDir()
	dir, err := os.OpenRoot(path)
	require.NoError(t, err)
	defer func() { _ = dir.Close() }()
	require.NoError(t, os.WriteFile(filepath.Join(path, "ok"), []byte("main\tabc\n/t.jsonl\n/repo\n"), 0o600))
	from, err := stagedFrom(dir, "ok")
	require.NoError(t, err)
	assert.Equal(t, "/repo", from)
	full := "-\t-\n" + strings.Repeat("x", maxStagedSize-len("-\t-\n\n/repo\n")) + "\n/repo\n"
	require.NoError(t, os.WriteFile(filepath.Join(path, "full"), []byte(full), 0o600))
	_, err = stagedFrom(dir, "full")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(path, "over"), []byte(full+"x"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(path, "relative"), []byte("-\t-\n\nrepo\n"), 0o600))
	require.NoError(t, os.Symlink("ok", filepath.Join(path, "link")))
	fifo := filepath.Join(path, "fifo")
	require.NoError(t, syscall.Mkfifo(fifo, 0o600))
	// 書き手が開いたまま黙っていても、待たない。
	writer, err := os.OpenFile(filepath.Clean(fifo), os.O_RDWR|syscall.O_NONBLOCK, 0)
	require.NoError(t, err)
	time.AfterFunc(10*time.Second, func() { _ = writer.Close() })
	_, err = writer.WriteString("-\t-\n\n/repo\n")
	require.NoError(t, err)
	for _, name := range []string{"over", "relative", "link", "fifo", "none"} {
		_, err := stagedFrom(dir, name)
		require.ErrorIs(t, err, ErrStaged, name)
	}
}

func TestStore_openStaged(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	_, err := st.openStaged(openDir)
	require.ErrorIs(t, err, os.ErrNotExist)
	require.NoError(t, os.MkdirAll(sessionDir(st, "s1"), 0o700))
	dir, err := st.openStaged(openDir, "session.claude.s1")
	require.NoError(t, err)
	require.NoError(t, dir.Close())
	loop := filepath.Join(st.Repo, "tmp", "closed-loop")
	require.NoError(t, os.Rename(loop, filepath.Join(st.Repo, "tmp", "moved")))
	require.NoError(t, os.Symlink("moved", loop))
	_, err = st.openStaged(openDir)
	require.ErrorIs(t, err, ErrStore, "tmp より下の symlink はたどらない")
	require.ErrorIs(t, st.Collect(), ErrStore)
}

func TestStore_place(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	require.NoError(t, st.place("session.claude.s1", "a", "x"))
	data, err := os.ReadFile(filepath.Join(sessionDir(st, "s1"), "a"))
	require.NoError(t, err)
	assert.Equal(t, "x", string(data))
	st = newTestStore(t)
	elsewhere := filepath.Join(st.Repo, "tmp", "elsewhere")
	require.NoError(t, os.MkdirAll(elsewhere, 0o700))
	require.NoError(t, os.Symlink("elsewhere", filepath.Join(st.Repo, "tmp", "closed-loop")))
	require.Error(t, st.place("session.claude.s1", "a", "x"))
	entries, err := os.ReadDir(elsewhere)
	require.NoError(t, err)
	assert.Empty(t, entries, "symlink の先には何も作らない")
}

func Test_openDir(t *testing.T) {
	t.Parallel()
	path := t.TempDir()
	parent, err := os.OpenRoot(path)
	require.NoError(t, err)
	defer func() { _ = parent.Close() }()
	require.NoError(t, os.Mkdir(filepath.Join(path, "d"), 0o700))
	require.NoError(t, os.Symlink("d", filepath.Join(path, "link")))
	require.NoError(t, os.WriteFile(filepath.Join(path, "f"), nil, 0o600))
	dir, err := openDir(parent, "d")
	require.NoError(t, err)
	require.NoError(t, dir.Close())
	for _, name := range []string{"link", "f", "none"} {
		_, err := openDir(parent, name)
		require.Error(t, err, name)
	}
}

func Test_list(t *testing.T) {
	t.Parallel()
	path := t.TempDir()
	dir, err := os.OpenRoot(path)
	require.NoError(t, err)
	defer func() { _ = dir.Close() }()
	names, err := list(dir)
	require.NoError(t, err)
	assert.Empty(t, names)
	for _, name := range []string{"b", ".writing", "a"} {
		require.NoError(t, os.WriteFile(filepath.Join(path, name), nil, 0o600))
	}
	names, err = list(dir)
	require.NoError(t, err)
	assert.Equal(t, []string{"a", "b"}, names)
	for i := range maxStaged {
		require.NoError(t, os.WriteFile(filepath.Join(path, "x"+strconv.Itoa(i)), nil, 0o600))
	}
	names, err = list(dir)
	require.ErrorIs(t, err, ErrStaged)
	assert.LessOrEqual(t, len(names), maxStaged)
	assert.NotEmpty(t, names, "読めた分は返す")
}
