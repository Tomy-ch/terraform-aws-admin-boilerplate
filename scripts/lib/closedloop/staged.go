package closedloop

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"scripts/lib/xerrors"
)

const (
	// stagedDir は、置き場に書けない環境（エージェントの sandbox）が打刻を一時的に置く、checkout 直下から見た場所（決定8）。
	// session ごとに1つのファイルを持つ。
	stagedDir  = "tmp/closed-loop/staged"
	stagedLock = ".lock"
)

// Collect は、この checkout に一時的に置いた打刻を、窓へ移します。
func (s Store) Collect() error {
	release, err := s.lock()
	if err != nil {
		return err
	}
	defer release()
	return s.collect()
}

// stage は、session の打刻を checkout に一時的に置きます。
func (s Store) stage(session, name string, at time.Time) error {
	if err := os.MkdirAll(filepath.Join(s.Repo, stagedDir), 0o700); err != nil {
		return xerrors.Wrap(ErrStore, "一時置きの場所を作れません")
	}
	root, err := s.openStaged()
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	release, err := s.waitLock(func() (func(), bool, error) { return tryStaged(root) })
	if err != nil {
		return err
	}
	defer release()
	f, err := root.OpenFile(session, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return xerrors.Wrap(ErrStore, "一時置きのファイルを開けません")
	}
	defer func() { _ = f.Close() }()
	if _, err := f.WriteString(markLine(name, at.UnixMilli())); err != nil {
		return xerrors.Wrap(ErrStore, "一時置きに書けません")
	}
	return nil
}

// collect は、置き場のロックを持って呼びます。打刻は、その時刻を含む同じ session の窓へ入れ、当たる窓が無い打刻は捨てます。
// 解釈できないファイルは、残すと毎回失敗するので、消してから誤りを返します。
func (s Store) collect() error {
	if _, err := os.Lstat(filepath.Join(s.Repo, stagedDir)); os.IsNotExist(err) {
		return nil
	}
	root, err := s.openStaged()
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	release, ok, err := tryStaged(root)
	if err != nil || !ok {
		// 打刻を置いている最中なら、次の hook か送出が移す。
		return err
	}
	defer release()
	dir, err := root.Open(".")
	if err != nil {
		return xerrors.Wrap(ErrStore, "一時置きの場所を開けません")
	}
	defer func() { _ = dir.Close() }()
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return xerrors.Wrap(ErrStore, "一時置きの一覧を読めません")
	}
	var errs []error
	for _, e := range entries {
		if e.Type().IsRegular() && sessionID.MatchString(e.Name()) {
			errs = append(errs, s.collectSession(root, e.Name()))
		}
	}
	return xerrors.Join(errs...)
}

func (s Store) collectSession(root *os.Root, session string) error {
	f, err := root.Open(session)
	if err != nil {
		return xerrors.Wrap(ErrStore, "一時置きのファイルを開けません")
	}
	marks, parseErr := parseMarks(f)
	_ = f.Close()
	if parseErr == nil {
		if err := s.moveMarks(session, marks); err != nil {
			return err
		}
	}
	if err := root.Remove(session); err != nil {
		return xerrors.Wrap(ErrStore, "移した一時置きを消せません")
	}
	return parseErr
}

func (s Store) moveMarks(session string, marks map[string][]int64) error {
	ws, err := s.Windows()
	if err != nil {
		return err
	}
	for _, w := range ws {
		if w.SessionID != session {
			continue
		}
		var lines strings.Builder
		for name, at := range marks {
			for _, ms := range at {
				if ms >= w.Opened && (w.Closed == 0 || ms < w.Closed) {
					lines.WriteString(markLine(name, ms))
				}
			}
		}
		if lines.Len() == 0 {
			continue
		}
		if err := s.appendMarks(w.ID, lines.String()); err != nil {
			return err
		}
	}
	return nil
}

// openStaged は、一時置きの場所を開きます。sandbox の中から書ける場所を、外で動く hook が読んで消すので、symlink で
// checkout の外へ出る道を os.Root で閉じる。
func (s Store) openStaged() (*os.Root, error) {
	repo, err := os.OpenRoot(s.Repo)
	if err != nil {
		return nil, xerrors.Wrap(ErrStore, "checkout を開けません")
	}
	defer func() { _ = repo.Close() }()
	root, err := repo.OpenRoot(stagedDir)
	if err != nil {
		return nil, xerrors.Wrap(ErrStore, "一時置きの場所を開けません")
	}
	return root, nil
}

func tryStaged(root *os.Root) (func(), bool, error) {
	f, err := root.OpenFile(stagedLock, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, false, xerrors.Wrap(ErrStore, "一時置きのロックを開けません")
	}
	return lockFile(f)
}
