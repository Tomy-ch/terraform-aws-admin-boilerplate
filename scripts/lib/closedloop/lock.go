package closedloop

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const (
	// staleAfter を過ぎたロックは、持ち主が落ちたものとして取り直す。送出の1回はこれより十分に短い。
	staleAfter = 30 * time.Minute
	stateWait  = 5 * time.Second
	stateRetry = 20 * time.Millisecond
)

// TryLock は、path を O_EXCL で作ってロックを取ります。既に在れば待たずに ok=false を返します。
// staleAfter より古いロックは消してから取り直します。
func TryLock(path string, now func() time.Time) (func(), bool, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, false, xerrors.Wrapf(ErrStore, "%v", err)
	}
	for range 2 {
		f, err := os.OpenFile(filepath.Clean(path), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_, werr := f.WriteString(strconv.FormatInt(now().Unix(), 10) + "\n")
			cerr := f.Close()
			if werr != nil || cerr != nil {
				_ = os.Remove(path)
				return nil, false, xerrors.Wrapf(ErrStore, "ロックを書けません")
			}
			return func() { _ = os.Remove(path) }, true, nil
		}
		if !os.IsExist(err) {
			return nil, false, xerrors.Wrapf(ErrStore, "%v", err)
		}
		if !stale(path, now) {
			return nil, false, nil
		}
		_ = os.Remove(path)
	}
	return nil, false, nil
}

// stale は、ロックの時刻が staleAfter より古いかを返します。読めない中身は古いとみなします（書きかけで落ちたロック）。
func stale(path string, now func() time.Time) bool {
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return false
	}
	at, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
	if err != nil {
		return true
	}
	return now().Sub(time.Unix(at, 0)) > staleAfter
}
