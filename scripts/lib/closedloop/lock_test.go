package closedloop

import (
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTryLock(t *testing.T) {
	t.Parallel()
	base := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	fixed := func(d time.Duration) func() time.Time { return func() time.Time { return base.Add(d) } }
	t.Run("持ち主がいれば待たずに ok=false、解放すれば取れる", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "a", "l")
		release, ok, err := TryLock(path, fixed(0))
		require.NoError(t, err)
		require.True(t, ok)
		_, ok, err = TryLock(path, fixed(time.Minute))
		require.NoError(t, err)
		assert.False(t, ok)
		release()
		release, ok, err = TryLock(path, fixed(time.Minute))
		require.NoError(t, err)
		assert.True(t, ok)
		release()
	})
	t.Run("staleAfter ちょうどのロックは取らず、それを過ぎたら取り直す", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "l")
		_, ok, err := TryLock(path, fixed(0))
		require.NoError(t, err)
		require.True(t, ok)
		_, ok, err = TryLock(path, fixed(staleAfter))
		require.NoError(t, err)
		assert.False(t, ok)
		_, ok, err = TryLock(path, fixed(staleAfter+time.Second))
		require.NoError(t, err)
		assert.True(t, ok)
	})
	t.Run("同時に取りに行っても持ち主は1つ", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "l")
		var wg sync.WaitGroup
		var mu sync.Mutex
		owners := 0
		for range 16 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, ok, err := TryLock(path, fixed(0))
				assert.NoError(t, err)
				if ok {
					mu.Lock()
					owners++
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
		assert.Equal(t, 1, owners)
	})
	t.Run("置き場を作れなければ ErrStore", func(t *testing.T) {
		t.Parallel()
		file := filepath.Join(t.TempDir(), "f")
		require.NoError(t, os.WriteFile(file, nil, 0o600))
		_, _, err := TryLock(filepath.Join(file, "l"), fixed(0))
		require.ErrorIs(t, err, ErrStore)
	})
}

func Test_stale(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	now := func() time.Time { return time.Unix(10_000, 0) }
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
		return p
	}
	assert.False(t, stale(filepath.Join(dir, "none"), now))
	assert.True(t, stale(write("junk", "x"), now))
	edge := strconv.FormatInt(10_000-int64(staleAfter/time.Second), 10)
	assert.False(t, stale(write("edge", edge), now))
	older := strconv.FormatInt(10_000-int64(staleAfter/time.Second)-1, 10)
	assert.True(t, stale(write("older", older), now))
}
