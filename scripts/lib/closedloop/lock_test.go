package closedloop

import (
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/xerrors"
)

func TestTryLock(t *testing.T) {
	t.Parallel()
	t.Run("持ち主がいれば待たずに ok=false、解放すれば取れる", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "a", "l")
		release, ok, err := TryLock(path)
		require.NoError(t, err)
		require.True(t, ok)
		_, ok, err = TryLock(path)
		require.NoError(t, err)
		assert.False(t, ok)
		release()
		release, ok, err = TryLock(path)
		require.NoError(t, err)
		require.True(t, ok)
		release()
	})
	t.Run("解放はファイルを消さず、中身の無いロックのファイルも持ち主が居なければ取れる", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "l")
		require.NoError(t, os.WriteFile(path, nil, 0o600))
		release, ok, err := TryLock(path)
		require.NoError(t, err)
		require.True(t, ok)
		release()
		assert.FileExists(t, path)
	})
	t.Run("同時に取りに行っても持ち主は1つ", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "l")
		var wg sync.WaitGroup
		var mu sync.Mutex
		var releases []func()
		for range 16 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				release, ok, err := TryLock(path)
				assert.NoError(t, err)
				if ok {
					mu.Lock()
					releases = append(releases, release)
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
		assert.Len(t, releases, 1)
		for _, r := range releases {
			r()
		}
	})
	t.Run("置き場を作れなければ ErrStore", func(t *testing.T) {
		t.Parallel()
		file := filepath.Join(t.TempDir(), "f")
		require.NoError(t, os.WriteFile(file, nil, 0o600))
		_, _, err := TryLock(filepath.Join(file, "l"))
		require.ErrorIs(t, err, ErrStore)
	})
}

func Test_lockFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "l")
	open := func() *os.File {
		f, err := os.OpenFile(filepath.Clean(path), os.O_CREATE|os.O_RDWR, 0o600)
		require.NoError(t, err)
		return f
	}
	release, ok, err := lockFile(open())
	require.NoError(t, err)
	require.True(t, ok)
	second := open()
	_, ok, err = lockFile(second)
	require.NoError(t, err)
	assert.False(t, ok)
	require.ErrorIs(t, second.Close(), os.ErrClosed, "取れなければ閉じる")
	release()
}

func Test_unwritable(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		err  error
		want bool
	}{
		"EPERM（sandbox の拒否）": {&os.PathError{Op: "open", Path: "x", Err: syscall.EPERM}, true},
		"EACCES":             {&os.PathError{Op: "open", Path: "x", Err: syscall.EACCES}, true},
		"EROFS":              {&os.PathError{Op: "open", Path: "x", Err: syscall.EROFS}, true},
		"ほかの誤り":              {&os.PathError{Op: "open", Path: "x", Err: syscall.ENOSPC}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := unwritable(tc.err, "説明")
			require.ErrorIs(t, got, ErrStore)
			assert.Equal(t, tc.want, xerrors.Is(got, errUnwritable))
		})
	}
}
