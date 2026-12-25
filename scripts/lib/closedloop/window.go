// Package closedloop は、エージェントの作業の窓を、clone に1つの置き場（git の共通ディレクトリの下の closed-loop/）に
// 打刻します（ADR-0703 決定3-8）。
//
// 窓の境界は hook の事象から決めます。手動の圧縮と clear は窓を切り替え、自動の圧縮は同じ窓を続け、SessionEnd が閉じます。
// 閉じた窓は開き直しません。閉じた後の resume は新しい窓を開き、開いたままの窓の resume はその窓を続けます。子の session
// （subagent、エージェントが起動した別の CLI）は窓に触れません。打刻は、それを動かした session の開いた窓へ入ります。
package closedloop

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"scripts/lib/workdir"
	"scripts/lib/xerrors"
)

// Dir は、git の共通ディレクトリから見た打刻の置き場。
const Dir = "closed-loop"

// 事象の種類（hook の名前）。
const (
	EventSessionStart = "session-start"
	EventPreCompact   = "pre-compact"
	EventSessionEnd   = "session-end"
)

// Agents は、窓を開けるエージェントの閉じた一覧。
var Agents = []string{"claude", "codex"}

var (
	// ErrEvent は、事象・エージェント・session の識別子が解釈できないことを表します。
	ErrEvent = xerrors.New("hook の事象を解釈できません")
	// ErrMark は、閉じた一覧の外の段の名前を表します。
	ErrMark = xerrors.New("段の名前が一覧にありません")
	// ErrNoWindow は、打刻する開いた窓が無いことを表します。
	ErrNoWindow = xerrors.New("開いている窓がありません")
	// ErrStore は、置き場を読み書きできないことを表します。
	ErrStore = xerrors.New("打刻の置き場を読み書きできません")
	// errUnwritable は、置き場に書く権限が無いことを表します。ErrStore でもある。
	errUnwritable = xerrors.Wrap(ErrStore, "書く権限がありません")
	// ErrBusy は、置き場のロックを時間内に取れないことを表します。
	ErrBusy = xerrors.New("打刻の置き場のロックを取れません")

	// windowID は窓の識別子の形。数字の連なりは高々8桁で、12桁の数字を含まない（決定6）。
	windowID  = regexp.MustCompile(`^w[0-9]{8}T[0-9]{6}Z-[0-9a-f]{8}$`)
	sessionID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)
	markName  = regexp.MustCompile(`^[a-z][A-Za-z]{0,62}At$`)
)

// Event は、hook の JSON から窓の判定に要る欄だけを写したものです。
type Event struct {
	Kind       string // EventSessionStart・EventPreCompact・EventSessionEnd
	Agent      string // Agents のどれか
	SessionID  string
	Source     string // session-start の startup・resume・clear・compact
	Trigger    string // pre-compact の manual・auto
	Transcript string // 送らない。手元で件数を数えるときだけ読む
}

// Window は、1つの窓の meta と打刻です。時刻は Unix のミリ秒で、窓は [Opened, Closed) の半開区間です。
type Window struct {
	ID         string `json:"id"`
	Agent      string `json:"agent"`
	SessionID  string `json:"session"`
	Transcript string `json:"transcript"`
	Opened     int64  `json:"openedMs"`
	Closed     int64  `json:"closedMs"`
	// Marks は、段の名前ごとの時刻。早い順。
	Marks map[string][]int64 `json:"-"`
}

// Store は、clone に1つの打刻の置き場です。Repo は設定と一時置きを持つ checkout の直下。Now と Rand はテストが差し替えます。
type Store struct {
	Repo string
	Root string
	Now  func() time.Time
	Rand io.Reader
	// LockWait は、置き場のロックを待つ上限を縮める値（0 以下か既定の上限以上なら既定の上限）。期限の短い hook が、
	// ロックの待ちで打ち切られないために縮める。ロックを取った後の書き込みは縮めない。
	LockWait time.Duration
}

// NewStore は、checkout の直下 repo と git の共通ディレクトリ common の置き場を返します。
func NewStore(repo, common string) Store {
	return Store{Repo: repo, Root: filepath.Join(common, Dir), Now: time.Now, Rand: rand.Reader}
}

// OnEvent は、hook の事象を窓へ反映します。child が真なら（子の session）何もしません（決定5）。切り替えでは、閉じる窓の
// 終わりと開く窓の始まりに同じ時刻を使います。
func (s Store) OnEvent(ev Event, child bool) error {
	if child {
		return nil
	}
	if !slices.Contains(Agents, ev.Agent) || !sessionID.MatchString(ev.SessionID) {
		return xerrors.Wrapf(ErrEvent, "agent=%q か session の形が誤り", ev.Agent)
	}
	release, err := s.lock()
	if err != nil {
		return err
	}
	defer release()
	now := s.Now().UTC()
	return xerrors.Join(s.collect(), s.apply(ev, now))
}

func (s Store) apply(ev Event, now time.Time) error {
	switch ev.Kind {
	case EventSessionStart:
		return s.onStart(ev, now)
	case EventPreCompact:
		switch ev.Trigger {
		case "manual":
			return s.switchWindow(ev, now)
		case "auto":
			return nil
		default:
			return xerrors.Wrapf(ErrEvent, "pre-compact の trigger=%q", ev.Trigger)
		}
	case EventSessionEnd:
		return s.closeSession(ev.SessionID, now)
	default:
		return xerrors.Wrapf(ErrEvent, "事象 %q", ev.Kind)
	}
}

func (s Store) onStart(ev Event, now time.Time) error {
	switch ev.Source {
	case "startup", "":
		return s.open(ev, now)
	case "clear":
		return s.switchWindow(ev, now)
	case "resume", "compact":
		w, ok, err := s.sessionWindow(ev.SessionID)
		if err != nil {
			return err
		}
		if !ok || w.Closed != 0 {
			return s.open(ev, now)
		}
		return nil
	default:
		return xerrors.Wrapf(ErrEvent, "session-start の source=%q", ev.Source)
	}
}

func (s Store) switchWindow(ev Event, now time.Time) error {
	if err := s.closeSession(ev.SessionID, now); err != nil {
		return err
	}
	return s.open(ev, now)
}

// Mark は、session の開いた窓へ段の名前 name の時刻を足します。name は設定の段の名前の一覧にあること（決定7・9）。session に
// 開いた窓が無ければ ErrNoWindow です。置き場に書けない環境では、この checkout に一時的に置きます（決定8）。
func (s Store) Mark(session, name string) error {
	cfg, err := LoadConfig(s.Repo)
	if err != nil {
		return err
	}
	if !slices.Contains(cfg.Marks, name) {
		return xerrors.Wrapf(ErrMark, "%q", name)
	}
	if !sessionID.MatchString(session) {
		return ErrNoWindow
	}
	at := s.Now()
	release, err := s.lock()
	if xerrors.Is(err, errUnwritable) {
		// 書けなくても読めるので、窓の無い session の打刻は置かない。
		if _, err := s.openWindow(session); err != nil {
			return err
		}
		return s.stage(session, name, at)
	}
	if err != nil {
		return err
	}
	defer release()
	w, err := s.openWindow(session)
	if err != nil {
		return err
	}
	return s.appendMarks(w.ID, markLine(name, at.UnixMilli()))
}

// openWindow は、session の開いた窓を返します。無ければ ErrNoWindow です。
func (s Store) openWindow(session string) (Window, error) {
	w, ok, err := s.sessionWindow(session)
	if err != nil {
		return Window{}, err
	}
	if !ok || w.Closed != 0 {
		return Window{}, ErrNoWindow
	}
	return w, nil
}

func markLine(name string, ms int64) string { return name + " " + strconv.FormatInt(ms, 10) + "\n" }

func (s Store) appendMarks(id, lines string) error {
	path := filepath.Join(s.Root, "windows", id, "marks")
	f, err := os.OpenFile(filepath.Clean(path), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return xerrors.Wrap(ErrStore, "打刻のファイルを開けません")
	}
	defer func() { _ = f.Close() }()
	if _, err := f.WriteString(lines); err != nil {
		return xerrors.Wrap(ErrStore, "打刻を書けません")
	}
	return nil
}

// Windows は、置き場のすべての窓を識別子の順に返します。置き場が無ければ空です。
func (s Store) Windows() ([]Window, error) {
	entries, err := os.ReadDir(filepath.Join(s.Root, "windows"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, xerrors.Wrap(ErrStore, "窓の一覧を読めません")
	}
	var ws []Window
	for _, e := range entries {
		if !e.IsDir() || !windowID.MatchString(e.Name()) {
			return nil, xerrors.Wrap(ErrStore, "窓でない項目があります")
		}
		w, err := s.readWindow(e.Name())
		if err != nil {
			return nil, err
		}
		ws = append(ws, w)
	}
	return ws, nil
}

// ValidWindowID は、id が窓の識別子の形かを返します。
func ValidWindowID(id string) bool { return windowID.MatchString(id) }

func (s Store) open(ev Event, now time.Time) error {
	b := make([]byte, 4)
	if _, err := io.ReadFull(s.Rand, b); err != nil {
		return xerrors.Wrap(ErrStore, "識別子の乱数を読めません")
	}
	w := Window{
		ID:    "w" + now.Format("20060102T150405Z") + "-" + hex.EncodeToString(b),
		Agent: ev.Agent, SessionID: ev.SessionID, Transcript: ev.Transcript, Opened: now.UnixMilli(),
	}
	if err := s.create(w); err != nil {
		return err
	}
	return s.writePointer(filepath.Join("sessions", ev.SessionID), w.ID)
}

// create は、meta を書き終えた窓を windows/ に置きます。Windows はロックを取らずに読むので、meta の無い窓を見せない。
func (s Store) create(w Window) error {
	if err := os.MkdirAll(filepath.Join(s.Root, "windows"), 0o700); err != nil {
		return xerrors.Wrap(ErrStore, "窓の置き場を作れません")
	}
	tmp, cleanup, err := workdir.Temp(s.Root, ".window-*")
	if err != nil {
		return xerrors.Wrap(ErrStore, "窓の置き場を作れません")
	}
	defer cleanup()
	if err := writeMeta(tmp, w); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(s.Root, "windows", w.ID)); err != nil {
		return xerrors.Wrap(ErrStore, "窓を置けません")
	}
	return nil
}

// closeSession は、session の開いた窓を now で閉じます。
func (s Store) closeSession(session string, now time.Time) error {
	w, ok, err := s.sessionWindow(session)
	if err != nil || !ok || w.Closed != 0 {
		return err
	}
	w.Closed = now.UnixMilli()
	return writeMeta(filepath.Join(s.Root, "windows", w.ID), w)
}

func (s Store) sessionWindow(session string) (Window, bool, error) {
	id, ok, err := s.readPointer(filepath.Join("sessions", session))
	if err != nil || !ok {
		return Window{}, false, err
	}
	w, err := s.readWindow(id)
	if err != nil {
		return Window{}, false, err
	}
	return w, true, nil
}

func (s Store) readWindow(id string) (Window, error) {
	dir := filepath.Join(s.Root, "windows", id)
	data, err := os.ReadFile(filepath.Clean(filepath.Join(dir, "meta.json")))
	if err != nil {
		return Window{}, xerrors.Wrapf(ErrStore, "%s の meta を読めません", id)
	}
	var w Window
	if err := json.Unmarshal(data, &w); err != nil || w.ID != id {
		return Window{}, xerrors.Wrapf(ErrStore, "%s の meta を解釈できません", id)
	}
	w.Marks, err = readMarks(filepath.Join(dir, "marks"))
	if err != nil {
		return Window{}, xerrors.Wrapf(err, "%s", id)
	}
	return w, nil
}

func readMarks(path string) (map[string][]int64, error) {
	f, err := os.Open(filepath.Clean(path))
	if os.IsNotExist(err) {
		return map[string][]int64{}, nil
	}
	if err != nil {
		return nil, xerrors.Wrap(ErrStore, "打刻を読めません")
	}
	defer func() { _ = f.Close() }()
	return parseMarks(f)
}

// parseMarks は打刻の行を読み、段ごとに早い順に並べます。一時置きから移した行は、後から打った行より後ろに在りうる。
// 解釈できない行は、中身を出さずに行の番号で誤りにします。
func parseMarks(r io.Reader) (map[string][]int64, error) {
	marks := map[string][]int64{}
	sc := bufio.NewScanner(r)
	for n := 1; sc.Scan(); n++ {
		name, at, ok := strings.Cut(sc.Text(), " ")
		v, err := strconv.ParseInt(at, 10, 64)
		if !ok || err != nil || !markName.MatchString(name) {
			return nil, xerrors.Wrapf(ErrStore, "打刻の %d 行目を解釈できません", n)
		}
		marks[name] = append(marks[name], v)
	}
	if sc.Err() != nil {
		return nil, xerrors.Wrap(ErrStore, "打刻を読み切れません")
	}
	for _, at := range marks {
		slices.Sort(at)
	}
	return marks, nil
}

func writeMeta(dir string, w Window) error {
	data, err := json.Marshal(w)
	if err != nil {
		return xerrors.Wrap(ErrStore, "meta を組めません")
	}
	return WriteFile(filepath.Join(dir, "meta.json"), data)
}

func (s Store) readPointer(rel string) (string, bool, error) {
	data, err := os.ReadFile(filepath.Clean(filepath.Join(s.Root, rel)))
	if os.IsNotExist(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, xerrors.Wrap(ErrStore, "窓の参照を読めません")
	}
	id := strings.TrimSpace(string(data))
	if !windowID.MatchString(id) {
		return "", false, xerrors.Wrap(ErrStore, "窓の参照が窓を指していません")
	}
	return id, true, nil
}

func (s Store) writePointer(rel, id string) error {
	return WriteFile(filepath.Join(s.Root, rel), []byte(id+"\n"))
}

// WriteFile は、同じディレクトリの一時ファイルへ書いてから rename します。読み手が書きかけを読まないためです。
func WriteFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return xerrors.Wrap(ErrStore, "置き場を作れません")
	}
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return xerrors.Wrap(ErrStore, "一時ファイルを作れません")
	}
	defer func() { _ = os.Remove(f.Name()) }()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return xerrors.Wrap(ErrStore, "一時ファイルに書けません")
	}
	if err := f.Close(); err != nil {
		return xerrors.Wrap(ErrStore, "一時ファイルを閉じられません")
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return xerrors.Wrap(ErrStore, "書いたファイルを置けません")
	}
	return nil
}

// lock は、置き場の状態を変える間のロックを、短い時間だけ待って取ります。
func (s Store) lock() (func(), error) {
	return s.waitLock(func() (func(), bool, error) { return TryLock(filepath.Join(s.Root, "state.lock")) })
}

func (s Store) waitLock(try func() (func(), bool, error)) (func(), error) {
	wait := stateWait
	if s.LockWait > 0 && s.LockWait < stateWait {
		wait = s.LockWait
	}
	deadline := s.Now().Add(wait)
	for {
		release, ok, err := try()
		if err != nil || ok {
			return release, err
		}
		if !s.Now().Before(deadline) {
			return nil, ErrBusy
		}
		time.Sleep(stateRetry)
	}
}
