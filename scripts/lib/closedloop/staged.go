package closedloop

import (
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"scripts/lib/xerrors"
)

// 置き場に書けない環境（エージェントの sandbox）が打刻を一時的に置く形（決定8）。打刻1つが
// tmp/closed-loop/staged/session.<エージェント>.<session>/<ミリ秒>.<段の名前>.<乱数> の1つのファイルで、中身は3行、
// 枝と commit（使わないので - ）、transcript（使わないので空）、置いた checkout の絶対パス。
const (
	stagedSession = "session."
	stagedLines   = 3
	// maxStagedSize と maxStaged は、sandbox の中から書ける場所を読む量の上限。
	maxStagedSize = 8 << 10
	maxStaged     = 1000
)

// stagedPath は、checkout の tmp から見た一時置きの場所。
var stagedPath = []string{"closed-loop", "staged"}

var stagedName = regexp.MustCompile(`^([0-9]{1,15})\.([A-Za-z][A-Za-z0-9]*)\.[0-9a-f]+$`)

// ErrStaged は、移せない一時置きが残っていることを表します。
var ErrStaged = xerrors.New("読めない打刻が一時置きに残っています")

// Collect は、この checkout に一時的に置いた打刻を、窓へ移します。
func (s Store) Collect() error {
	release, err := s.lock()
	if err != nil {
		return err
	}
	defer release()
	return s.collect()
}

// checkout は、一時置きに書く checkout の絶対パスを返します。別の名前で開いても同じ字面になるよう、symlink を解きます。
func (s Store) checkout() (string, error) {
	abs, err := filepath.Abs(s.Repo)
	if err == nil {
		abs, err = filepath.EvalSymlinks(abs)
	}
	if err != nil || strings.Contains(abs, "\n") {
		return "", xerrors.Wrap(ErrStore, "checkout の場所を得られません")
	}
	return abs, nil
}

// stage は、窓 w への打刻を checkout に一時的に置きます。
func (s Store) stage(w Window, name string, at time.Time) error {
	from, err := s.checkout()
	if err != nil {
		return err
	}
	b := make([]byte, 4)
	if _, err := io.ReadFull(s.Rand, b); err != nil {
		return xerrors.Wrap(ErrStore, "乱数を読めません")
	}
	session := stagedSession + w.Agent + "." + w.SessionID
	file := strconv.FormatInt(at.UnixMilli(), 10) + "." + name + "." + hex.EncodeToString(b)
	if err := s.place(session, file, "-\t-\n\n"+from+"\n"); err != nil {
		return xerrors.Wrap(ErrStore, "一時置きに書けません")
	}
	return nil
}

// place は、一時置きの session に、中身 body のファイル file を置きます。書きかけを読ませないよう、読む側が読み飛ばす
// 名前で書いてから置く。
func (s Store) place(session, file, body string) error {
	if err := os.MkdirAll(filepath.Join(s.Repo, "tmp"), 0o700); err != nil {
		return err
	}
	dir, err := s.openStaged(func(parent *os.Root, name string) (*os.Root, error) {
		if err := parent.Mkdir(name, 0o700); err != nil && !os.IsExist(err) {
			return nil, err
		}
		return openDir(parent, name)
	}, session)
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	if err := dir.WriteFile("."+file, []byte(body), 0o600); err != nil {
		return err
	}
	return dir.Rename("."+file, file)
}

// collect は、置き場のロックを持って呼びます。移すのは、この checkout が置いた打刻だけです。tmp が別のリポジトリと同じ
// 場所を指すことがあるので、別の checkout の打刻は触らずに残します。置いた checkout か打刻を読めないファイルも残し、
// ErrStaged で知らせます。
func (s Store) collect() error {
	root, err := s.openStaged(openDir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return xerrors.Wrap(ErrStore, "一時置きの場所を開けません")
	}
	defer func() { _ = root.Close() }()
	sessions, listErr := list(root)
	if len(sessions) == 0 {
		return listErr
	}
	c, err := s.newCollector()
	if err != nil {
		return xerrors.Join(listErr, err)
	}
	errs := []error{listErr}
	for _, name := range sessions {
		agent, session, ok := strings.Cut(strings.TrimPrefix(name, stagedSession), ".")
		if !strings.HasPrefix(name, stagedSession) || !ok || !slices.Contains(Agents, agent) || !sessionID.MatchString(session) {
			continue
		}
		dir, err := openDir(root, name)
		if err != nil {
			errs = append(errs, xerrors.Wrap(ErrStore, "一時置きの session を開けません"))
			continue
		}
		errs = append(errs, c.session(dir, session))
		_ = dir.Close()
		// 空になったときだけ消える。開いた窓の session と、この clone が知らない session は、いま打刻を置いている最中かも
		// しれないので残す。
		if c.closed(session) {
			_ = root.Remove(name)
		}
	}
	return xerrors.Join(errs...)
}

// collector は、1回の回収の間に変わらないものを持ちます。
type collector struct {
	st      Store
	from    string
	marks   []string
	windows []Window
}

func (s Store) newCollector() (collector, error) {
	from, err := s.checkout()
	if err != nil {
		return collector{}, err
	}
	cfg, err := LoadConfig(s.Repo)
	if err != nil {
		return collector{}, err
	}
	ws, err := s.Windows()
	return collector{st: s, from: from, marks: cfg.Marks, windows: ws}, err
}

// closed は、session の窓があり、そのすべてが閉じているかを返します。
func (c collector) closed(session string) bool {
	known := false
	for _, w := range c.windows {
		if w.SessionID == session {
			if w.Closed == 0 {
				return false
			}
			known = true
		}
	}
	return known
}

// session は、session の一時置き dir の打刻を移します。
func (c collector) session(dir *os.Root, session string) error {
	files, listErr := list(dir)
	if listErr != nil && !xerrors.Is(listErr, ErrStaged) {
		return listErr
	}
	bad := listErr != nil
	for _, file := range files {
		from, err := stagedFrom(dir, file)
		if err == nil && from != c.from {
			continue
		}
		m := stagedName.FindStringSubmatch(file)
		if err != nil || m == nil || !slices.Contains(c.marks, m[2]) {
			bad = true
			continue
		}
		ms, err := strconv.ParseInt(m[1], 10, 64)
		if err != nil {
			bad = true
			continue
		}
		if err := c.move(session, m[2], ms); err != nil {
			return xerrors.Join(listErr, err)
		}
		if err := dir.Remove(file); err != nil {
			return xerrors.Join(listErr, xerrors.Wrap(ErrStore, "移した一時置きを消せません"))
		}
	}
	if bad {
		return ErrStaged
	}
	return nil
}

// move は、打刻を、その時刻を含む session の窓へ入れます。当たる窓が無い打刻は捨てます。
func (c collector) move(session, name string, ms int64) error {
	for _, w := range c.windows {
		if w.SessionID == session && ms >= w.Opened && (w.Closed == 0 || ms < w.Closed) {
			return c.st.appendMarks(w.ID, markLine(name, ms))
		}
	}
	return nil
}

// stagedFrom は、一時置きのファイルに書かれた、置いた checkout の絶対パスを返します。
func stagedFrom(dir *os.Root, file string) (string, error) {
	before, err := dir.Lstat(file)
	if err != nil {
		return "", ErrStaged
	}
	// FIFO でも書き手を待たない。
	f, err := dir.OpenFile(file, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", ErrStaged
	}
	defer func() { _ = f.Close() }()
	// symlink をたどって開いたものは、調べたものと同じにならない。
	after, err := f.Stat()
	if err != nil || !after.Mode().IsRegular() || !os.SameFile(before, after) {
		return "", ErrStaged
	}
	data, err := io.ReadAll(io.LimitReader(f, maxStagedSize+1))
	if err != nil || len(data) > maxStagedSize {
		return "", ErrStaged
	}
	lines := strings.Split(string(data), "\n")
	if len(lines) != stagedLines+1 || lines[stagedLines] != "" || !filepath.IsAbs(lines[stagedLines-1]) {
		return "", ErrStaged
	}
	return lines[stagedLines-1], nil
}

// openStaged は、checkout の一時置きの下の場所 rest を、1段ずつ step で開きます。sandbox の中から書ける場所を、外で動く hook が読んで
// 消すので、tmp より下の symlink はたどりません。tmp 自身は、利用者が別の場所へ向けることがあるのでたどります。
func (s Store) openStaged(step func(*os.Root, string) (*os.Root, error), rest ...string) (*os.Root, error) {
	dir, err := os.OpenRoot(filepath.Join(s.Repo, "tmp"))
	for _, name := range append(slices.Clone(stagedPath), rest...) {
		if err != nil {
			return nil, err
		}
		parent := dir
		dir, err = step(parent, name)
		_ = parent.Close()
	}
	return dir, err
}

// openDir は、parent の直下のディレクトリ name を、symlink をたどらずに開きます。
func openDir(parent *os.Root, name string) (*os.Root, error) {
	before, err := parent.Lstat(name)
	if err != nil {
		return nil, err
	}
	dir, err := parent.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	// os.Root は parent の中を指す symlink をたどるので、開いたものが調べたものと同じかを確かめる。
	after, err := dir.Stat(".")
	if err != nil || !os.SameFile(before, after) {
		_ = dir.Close()
		return nil, xerrors.Wrap(ErrStore, "ディレクトリではありません")
	}
	return dir, nil
}

// list は、dir の直下の、書きかけでない名前を順に返します。上限の数を超えれば、読めた名前に ErrStaged を添えます。
func list(dir *os.Root) ([]string, error) {
	f, err := dir.Open(".")
	if err != nil {
		return nil, xerrors.Wrap(ErrStore, "一時置きの場所を開けません")
	}
	defer func() { _ = f.Close() }()
	names, err := f.Readdirnames(maxStaged + 1)
	if err != nil && !xerrors.Is(err, io.EOF) {
		return nil, xerrors.Wrap(ErrStore, "一時置きの一覧を読めません")
	}
	if len(names) > maxStaged {
		names, err = names[:maxStaged], ErrStaged
	} else {
		err = nil
	}
	names = slices.DeleteFunc(names, func(n string) bool { return strings.HasPrefix(n, ".") })
	slices.Sort(names)
	return names, err
}
