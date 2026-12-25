package closedloop

import (
	"os"
	"path/filepath"
	"syscall"
	"time"

	"scripts/lib/xerrors"
)

const (
	stateWait  = 5 * time.Second
	stateRetry = 20 * time.Millisecond
)

// TryLock は、path のファイルに排他の flock を待たずに取ります。持ち主がいれば ok=false を返します。
// ロックはファイルを開いている間だけ有効で、持ち主のプロセスが落ちれば OS が外します。解放はロックを外して閉じるだけで、
// ファイルを消しません（消すと、別のプロセスが開いた同じ名前の新しいファイルのロックと並び立つ）。
func TryLock(path string) (func(), bool, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, false, unwritable(err, "ロックの置き場を作れません")
	}
	f, err := os.OpenFile(filepath.Clean(path), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, false, unwritable(err, "ロックのファイルを開けません")
	}
	return lockFile(f)
}

// unwritable は、書く権限が無い誤り（sandbox の拒否と、読み取り専用のファイルシステム）を errUnwritable に、ほかを
// ErrStore にします。
func unwritable(err error, msg string) error {
	if os.IsPermission(err) || xerrors.Is(err, syscall.EROFS) {
		return xerrors.Wrap(errUnwritable, msg)
	}
	return xerrors.Wrap(ErrStore, msg)
}

// lockFile は、開いたファイル f に TryLock のロックを取ります。取れなければ f を閉じます。
func lockFile(f *os.File) (func(), bool, error) {
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if xerrors.Is(err, syscall.EWOULDBLOCK) {
			return nil, false, nil
		}
		return nil, false, xerrors.Wrap(ErrStore, "ロックを取れません")
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, true, nil
}
