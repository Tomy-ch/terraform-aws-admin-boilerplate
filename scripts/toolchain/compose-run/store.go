package main

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"scripts/lib/toolrun"
	"scripts/lib/xerrors"
)

const (
	lockPoll = 500 * time.Millisecond
	// lockWait は、錠を待つ上限です。キャッシュの効かないイメージの組み立て1回より長く取る。
	lockWait = 30 * time.Minute
	// pruneAfter は、prune が消すまでに、最後の起動から空ける時間です。
	pruneAfter = 14 * 24 * time.Hour
	useSuffix  = ".use"
)

var (
	errLockBusy = xerrors.New("イメージの錠を30分待っても取れません。同じイメージの docker build が動いたままでないか確かめてください")
	errLock     = xerrors.New("イメージの錠を取れません")

	recordName = regexp.MustCompile(`^([a-z][a-z0-9_-]*)\.([0-9a-f]{64})\.use$`)
)

// store は、共有のイメージごとの錠と記録の置き場です。worktree の間で同じ場所を使う。
type store struct{ dir string }

func openStore(d deps) (store, error) {
	base, err := d.cacheDir()
	if err != nil {
		return store{}, xerrors.Wrapf(errLock, "%v", err)
	}
	dir := filepath.Join(base, "tool-image")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return store{}, xerrors.Wrapf(errLock, "%v", err)
	}

	return store{dir: dir}, nil
}

func (s store) path(img image, suffix string) string {
	return filepath.Join(s.dir, img.target+"."+img.key+suffix)
}

// hold は、img の使用中の錠（共有）を取り、最後に使った時刻を記録します。
func (s store) hold(ctx context.Context, img image, d deps) (*os.File, error) {
	name := s.path(img, useSuffix)
	f, err := acquireLock(ctx, name, syscall.LOCK_SH, d)
	if err != nil {
		return nil, err
	}
	now := d.now()
	if err := os.Chtimes(name, now, now); err != nil {
		releaseLock(f)

		return nil, xerrors.Wrapf(errLock, "%v", err)
	}

	return f, nil
}

// writeOverride は、service に img を使わせる compose の上書きを書き、そのパスを返します。並行の起動が書きかけを
// 読まないよう、別の名前で書いてから置き換える。
func (s store) writeOverride(service string, img image) (string, error) {
	body := "services:\n  " + service + ":\n    image: " + img.ref() + "\n    platform: " + img.platform + "\n    pull_policy: never\n"
	f, err := os.CreateTemp(s.dir, "override.*.tmp")
	if err != nil {
		return "", xerrors.Wrapf(errLock, "%v", err)
	}
	_, werr := f.WriteString(body)
	cerr := f.Close()
	name := s.path(img, "."+service+".yaml")
	if werr == nil && cerr == nil {
		if err = os.Rename(f.Name(), name); err == nil {
			return name, nil
		}
	}
	_ = os.Remove(f.Name())

	return "", xerrors.Wrapf(errLock, "上書きのファイルを書けません: %v %v %v", werr, cerr, err)
}

// recorded は、起動が記録したイメージを、名前の順に返します。
func (s store) recorded() ([]image, error) {
	es, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, xerrors.Wrapf(errLock, "%v", err)
	}
	var out []image
	for _, e := range es {
		if m := recordName.FindStringSubmatch(e.Name()); m != nil {
			out = append(out, image{target: m[1], key: m[2]})
		}
	}

	return out, nil
}

type pruned int

const (
	pruneKept pruned = iota
	pruneRemoved
	pruneAbsent
)

// pruneOne は、img が pruneAfter 以上使われていなければ消します。最後に使った時刻は、錠を取った後に読む。錠は消す子にも
// 継がせる。この process だけが先に落ちても、消し終わるまで次の起動を待たせるためである。
func pruneOne(ctx context.Context, st store, img image, d deps) (pruned, error) {
	f, err := os.OpenFile(st.path(img, useSuffix), os.O_RDWR, 0o600)
	if err != nil {
		return pruneKept, xerrors.Wrapf(errLock, "%v", err)
	}
	defer releaseLock(f)
	if ok, err := tryLock(f, syscall.LOCK_EX); err != nil || !ok {
		return pruneKept, err
	}
	now := d.now()
	info, err := f.Stat()
	if err != nil {
		return pruneKept, xerrors.Wrapf(errLock, "%v", err)
	}
	if now.Sub(info.ModTime()) < pruneAfter {
		return pruneKept, nil
	}
	cmd := d.tool(ctx, "", runEnv(d.environ()), stepRemove, img.ref())
	cmd.ExtraFiles = []*os.File{f}
	r, err := toolrun.Run(cmd)
	if err != nil {
		return pruneKept, err
	}
	switch out := strings.ToLower(r.Combined); {
	case r.Code == 0:
		return pruneRemoved, nil
	case noSuchImage(out):
		return pruneAbsent, nil
	case strings.Contains(out, "conflict"):
		return pruneKept, nil
	}

	return pruneKept, xerrors.Wrapf(errDaemon, "%s: %s", img.ref(), strings.TrimSpace(r.Combined))
}

// tryLock は、f に how（共有か排他）の flock を待たずに掛け、取れたかを返します。
func tryLock(f *os.File, how int) (bool, error) {
	err := syscall.Flock(int(f.Fd()), how|syscall.LOCK_NB) //nolint:gosec // G115: fd は小さい非負の値
	if xerrors.Is(err, syscall.EWOULDBLOCK) {
		return false, nil
	}
	if err != nil {
		return false, xerrors.Wrapf(errLock, "%s: %v", f.Name(), err)
	}

	return true, nil
}

// acquireLock は、lock のファイルを開き、how（共有か排他）の flock を lockPoll ごとに取りに行きます。lockWait を過ぎれば、
// それ以上取りに行かず errLockBusy で戻る。錠は、その fd を持つ process がすべて閉じれば OS が外す。
func acquireLock(ctx context.Context, lock string, how int, d deps) (*os.File, error) {
	f, err := os.OpenFile(filepath.Clean(lock), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, xerrors.Wrapf(errLock, "%v", err)
	}
	deadline := d.now().Add(lockWait)
	for first := true; ; first = false {
		if ctx.Err() != nil {
			_ = f.Close()

			return nil, errInterrupted
		}
		if !first && !d.now().Before(deadline) {
			_ = f.Close()

			return nil, xerrors.Wrap(errLockBusy, lock)
		}
		ok, err := tryLock(f, how)
		if ok {
			return f, nil
		}
		if err != nil {
			_ = f.Close()

			return nil, err
		}
		d.sleep(min(lockPoll, deadline.Sub(d.now())))
	}
}

// releaseLock は、f を閉じて錠を手放します。LOCK_UN は使わない —— 錠は fd を継いだ子孫と共有しており、外すと、まだ
// 組み立てを続ける子孫がいても次の組み立てが錠を取れる。ファイルはどこでも消さない（消すと、開いたままの錠と、同じ名前で
// 作り直したファイルの錠が並び立つ）。
func releaseLock(f *os.File) {
	_ = f.Close()
}
