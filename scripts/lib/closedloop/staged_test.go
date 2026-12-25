package closedloop

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/testenv"
)

// stagedFile は、st の checkout の、session の一時置きのパス。
func stagedFile(st Store, session string) string { return filepath.Join(st.Repo, stagedDir, session) }

func putStaged(t *testing.T, st Store, session, body string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Join(st.Repo, stagedDir), 0o700))
	require.NoError(t, os.WriteFile(stagedFile(st, session), []byte(body), 0o600))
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

// minute は、t0 から m 分のミリ秒。
func minute(m int) int64 { return t0.Add(time.Duration(m) * time.Minute).UnixMilli() }

func TestStore_stage(t *testing.T) {
	t.Parallel()
	t.Run("置き場に書けなければ checkout に一時的に置き、書けるようになった次の事象で窓へ移す", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, st.OnEvent(ev(EventSessionStart, "s1", "startup", ""), false))
		readOnly(t, st, func() {
			require.NoError(t, st.Mark("s1", "commitAt"))
			require.NoError(t, st.Mark("s1", "commitAt"))
			require.ErrorIs(t, st.Mark("s2", "commitAt"), ErrNoWindow)
		})
		assert.Empty(t, windows(t, st)[0].Marks)
		assert.FileExists(t, stagedFile(st, "s1"))
		assert.NoFileExists(t, stagedFile(st, "s2"), "窓の無い session の打刻は置かない")
		require.NoError(t, st.OnEvent(ev(EventSessionEnd, "s1", "", ""), false))
		w := windows(t, st)[0]
		assert.Len(t, w.Marks["commitAt"], 2)
		assert.NotZero(t, w.Closed)
		assert.NoFileExists(t, stagedFile(st, "s1"))
	})
	t.Run("一時置きの場所を作れなければ ErrStore", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, os.WriteFile(filepath.Join(st.Repo, "tmp"), nil, 0o600))
		require.ErrorIs(t, st.stage("s1", "commitAt", t0), ErrStore)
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
		putStaged(t, st, "s1", markLine("commitAt", minute(9))+markLine("commitAt", minute(10))+markLine("planApprovedAt", minute(15))+
			markLine("commitAt", minute(20))+markLine("commitAt", minute(99)))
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
		assert.NoFileExists(t, stagedFile(st, "s1"))
		require.NoError(t, st.Collect(), "移した後にもう1度移しても増えない")
	})
	t.Run("一時置きが無ければ何もしない", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, st.Collect())
		assert.NoDirExists(t, filepath.Join(st.Repo, stagedDir))
	})
}

func TestStore_collect(t *testing.T) {
	t.Parallel()
	t.Run("一時置きが壊れていても、事象は窓に反映する", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		putStaged(t, st, "s0", "broken\n")
		require.ErrorIs(t, st.OnEvent(ev(EventSessionStart, "s1", "startup", ""), false), ErrStore)
		assert.Len(t, windows(t, st), 1)
	})
	t.Run("置いている最中の一時置きは、次へ回す", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, st.open(ev(EventSessionStart, "s1", "startup", ""), t0))
		putStaged(t, st, "s1", markLine("commitAt", minute(1)))
		root, err := st.openStaged()
		require.NoError(t, err)
		defer func() { _ = root.Close() }()
		release, ok, err := tryStaged(root)
		require.NoError(t, err)
		require.True(t, ok)
		require.NoError(t, st.Collect())
		assert.FileExists(t, stagedFile(st, "s1"))
		release()
		require.NoError(t, st.Collect())
		assert.Len(t, windows(t, st)[0].Marks["commitAt"], 1)
	})
	t.Run("symlink の一時置きは、読まず、消さない", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, st.open(ev(EventSessionStart, "s1", "startup", ""), t0))
		file := filepath.Join(t.TempDir(), "s1")
		require.NoError(t, os.WriteFile(file, []byte(markLine("commitAt", minute(1))), 0o600))
		require.NoError(t, os.MkdirAll(filepath.Join(st.Repo, stagedDir), 0o700))
		require.NoError(t, os.Symlink(file, stagedFile(st, "s1")))
		require.NoError(t, st.Collect())
		assert.FileExists(t, file)
		assert.Empty(t, windows(t, st)[0].Marks)
	})
}

func TestStore_collectSession(t *testing.T) {
	t.Parallel()
	t.Run("解釈できない一時置きは、中身を出さずに1度だけ誤りにし、ほかの session の打刻は移す", func(t *testing.T) {
		t.Parallel()
		st := newTestStore(t)
		require.NoError(t, st.open(ev(EventSessionStart, "s1", "startup", ""), t0))
		putStaged(t, st, "s0", "secret value\n")
		putStaged(t, st, "s1", markLine("commitAt", minute(1)))
		err := st.Collect()
		require.ErrorIs(t, err, ErrStore)
		assert.NotContains(t, err.Error(), "secret")
		assert.Len(t, windows(t, st)[0].Marks["commitAt"], 1)
		require.NoError(t, st.Collect())
	})
}

func TestStore_moveMarks(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	require.NoError(t, st.open(ev(EventSessionStart, "s1", "startup", ""), t0))
	require.NoError(t, st.closeSession("s1", t0.Add(time.Minute)))
	require.NoError(t, st.moveMarks("s1", map[string][]int64{"commitAt": {minute(0) - 1, minute(0), minute(1) - 1, minute(1)}}))
	assert.Equal(t, []int64{minute(0), minute(1) - 1}, windows(t, st)[0].Marks["commitAt"], "窓は始まりを含み、終わりを含まない")
}

func TestStore_openStaged(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	outside := t.TempDir()
	file := filepath.Join(outside, "s1")
	require.NoError(t, os.WriteFile(file, []byte(markLine("commitAt", minute(1))), 0o600))
	require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(st.Repo, stagedDir)), 0o700))
	require.NoError(t, os.Symlink(outside, filepath.Join(st.Repo, stagedDir)))
	_, err := st.openStaged()
	require.ErrorIs(t, err, ErrStore, "checkout の外を指す場所は開かない")
	require.ErrorIs(t, st.Collect(), ErrStore)
	assert.FileExists(t, file)
}

func Test_tryStaged(t *testing.T) {
	t.Parallel()
	st := newTestStore(t)
	putStaged(t, st, "s1", "")
	root, err := st.openStaged()
	require.NoError(t, err)
	release, ok, err := tryStaged(root)
	require.NoError(t, err)
	require.True(t, ok)
	_, ok, err = tryStaged(root)
	require.NoError(t, err)
	assert.False(t, ok)
	release()
	require.NoError(t, root.Close())
	_, _, err = tryStaged(root)
	require.ErrorIs(t, err, ErrStore)
}
