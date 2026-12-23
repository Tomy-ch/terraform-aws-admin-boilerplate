// Package closedloop は、エージェントの作業の窓を、その worktree の tmp/closed-loop/ に打刻します（ADR-0703 決定3-8）。
//
// 窓の境界は hook の事象から決めます。手動の圧縮と clear だけが窓を切り替え、自動の圧縮と resume は同じ窓を続け、
// SessionEnd が閉じます。子の session（subagent、エージェントが起動した別の CLI）は窓に触れません。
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

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// Dir は、リポジトリ直下から見た打刻の置き場。
const Dir = "tmp/closed-loop"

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
	// ErrNoWindow は、打刻する窓が無いことを表します。
	ErrNoWindow = xerrors.New("開いている窓がありません")
	// ErrStore は、置き場を読み書きできないことを表します。
	ErrStore = xerrors.New("打刻の置き場を読み書きできません")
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

// Window は、1つの窓の meta と打刻です。
type Window struct {
	ID         string             `json:"id"`
	Agent      string             `json:"agent"`
	SessionID  string             `json:"session"`
	Transcript string             `json:"transcript"`
	Opened     int64              `json:"opened"`
	Closed     int64              `json:"closed"`
	Marks      map[string][]int64 `json:"-"`
}

// Store は、1つの worktree の打刻の置き場です。Now と Rand はテストが差し替えます。
type Store struct {
	Repo string
	Root string
	Now  func() time.Time
	Rand io.Reader
}

// NewStore は、リポジトリ直下 repo の置き場を返します。
func NewStore(repo string) Store {
	return Store{Repo: repo, Root: filepath.Join(repo, Dir), Now: time.Now, Rand: rand.Reader}
}

// OnEvent は、hook の事象を窓へ反映します。child が真なら（子の session）何もしません（決定5）。
func (s Store) OnEvent(ev Event, child bool) error {
	if child {
		return nil
	}
	if !slices.Contains(Agents, ev.Agent) || !sessionID.MatchString(ev.SessionID) {
		return xerrors.Wrapf(ErrEvent, "agent=%q session の形が誤り", ev.Agent)
	}
	release, err := s.lock()
	if err != nil {
		return err
	}
	defer release()
	switch ev.Kind {
	case EventSessionStart:
		return s.onStart(ev)
	case EventPreCompact:
		switch ev.Trigger {
		case "manual":
			if err := s.closeSession(ev.SessionID); err != nil {
				return err
			}
			return s.open(ev)
		case "auto":
			return nil
		default:
			return xerrors.Wrapf(ErrEvent, "pre-compact の trigger=%q", ev.Trigger)
		}
	case EventSessionEnd:
		return s.closeSession(ev.SessionID)
	default:
		return xerrors.Wrapf(ErrEvent, "事象 %q", ev.Kind)
	}
}

func (s Store) onStart(ev Event) error {
	switch ev.Source {
	case "startup", "":
		return s.open(ev)
	case "clear":
		if err := s.closeSession(ev.SessionID); err != nil {
			return err
		}
		return s.open(ev)
	case "resume", "compact":
		w, ok, err := s.sessionWindow(ev.SessionID)
		if err != nil {
			return err
		}
		if !ok {
			return s.open(ev)
		}
		w.Closed = 0
		if err := s.writeMeta(w); err != nil {
			return err
		}
		return s.writePointer("current", w.ID)
	default:
		return xerrors.Wrapf(ErrEvent, "session-start の source=%q", ev.Source)
	}
}

// Mark は、いまの窓へ段の名前 name の時刻を足します。name は設定の段の名前の一覧にあること（決定7・9）。
func (s Store) Mark(name string) error {
	cfg, err := LoadConfig(s.Repo)
	if err != nil {
		return err
	}
	if !slices.Contains(cfg.Marks, name) {
		return xerrors.Wrapf(ErrMark, "%q", name)
	}
	release, err := s.lock()
	if err != nil {
		return err
	}
	defer release()
	id, ok, err := s.readPointer("current")
	if err != nil {
		return err
	}
	if !ok {
		return ErrNoWindow
	}
	path := filepath.Join(s.Root, "windows", id, "marks")
	f, err := os.OpenFile(filepath.Clean(path), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return xerrors.Wrapf(ErrStore, "%v", err)
	}
	defer func() { _ = f.Close() }()
	if _, err := f.WriteString(name + " " + strconv.FormatInt(s.Now().Unix(), 10) + "\n"); err != nil {
		return xerrors.Wrapf(ErrStore, "%v", err)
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
		return nil, xerrors.Wrapf(ErrStore, "%v", err)
	}
	var ws []Window
	for _, e := range entries {
		if !e.IsDir() || !windowID.MatchString(e.Name()) {
			return nil, xerrors.Wrapf(ErrStore, "窓でない項目 %q があります", e.Name())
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

func (s Store) open(ev Event) error {
	b := make([]byte, 4)
	if _, err := io.ReadFull(s.Rand, b); err != nil {
		return xerrors.Wrapf(ErrStore, "識別子の乱数: %v", err)
	}
	now := s.Now().UTC()
	w := Window{
		ID:    "w" + now.Format("20060102T150405Z") + "-" + hex.EncodeToString(b),
		Agent: ev.Agent, SessionID: ev.SessionID, Transcript: ev.Transcript, Opened: now.Unix(),
	}
	if err := os.MkdirAll(filepath.Join(s.Root, "windows", w.ID), 0o700); err != nil {
		return xerrors.Wrapf(ErrStore, "%v", err)
	}
	if err := s.writeMeta(w); err != nil {
		return err
	}
	if err := s.writePointer(filepath.Join("sessions", ev.SessionID), w.ID); err != nil {
		return err
	}
	return s.writePointer("current", w.ID)
}

func (s Store) closeSession(session string) error {
	w, ok, err := s.sessionWindow(session)
	if err != nil || !ok || w.Closed != 0 {
		return err
	}
	w.Closed = s.Now().Unix()
	return s.writeMeta(w)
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
		return Window{}, xerrors.Wrapf(ErrStore, "%s: %v", id, err)
	}
	var w Window
	if err := json.Unmarshal(data, &w); err != nil || w.ID != id {
		return Window{}, xerrors.Wrapf(ErrStore, "%s の meta を読めません", id)
	}
	w.Marks, err = readMarks(filepath.Join(dir, "marks"))
	if err != nil {
		return Window{}, xerrors.Wrapf(ErrStore, "%s: %v", id, err)
	}
	return w, nil
}

func readMarks(path string) (map[string][]int64, error) {
	marks := map[string][]int64{}
	f, err := os.Open(filepath.Clean(path))
	if os.IsNotExist(err) {
		return marks, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		name, at, ok := strings.Cut(sc.Text(), " ")
		v, err := strconv.ParseInt(at, 10, 64)
		if !ok || err != nil || !markName.MatchString(name) {
			return nil, xerrors.Wrapf(ErrStore, "解釈できない打刻 %q", sc.Text())
		}
		marks[name] = append(marks[name], v)
	}
	return marks, sc.Err()
}

func (s Store) writeMeta(w Window) error {
	data, err := json.Marshal(w)
	if err != nil {
		return xerrors.Wrapf(ErrStore, "%v", err)
	}
	return WriteFile(filepath.Join(s.Root, "windows", w.ID, "meta.json"), data)
}

func (s Store) readPointer(rel string) (string, bool, error) {
	data, err := os.ReadFile(filepath.Clean(filepath.Join(s.Root, rel)))
	if os.IsNotExist(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, xerrors.Wrapf(ErrStore, "%v", err)
	}
	id := strings.TrimSpace(string(data))
	if !windowID.MatchString(id) {
		return "", false, xerrors.Wrapf(ErrStore, "%s が窓を指していません", rel)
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
		return xerrors.Wrapf(ErrStore, "%v", err)
	}
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return xerrors.Wrapf(ErrStore, "%v", err)
	}
	defer func() { _ = os.Remove(f.Name()) }()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return xerrors.Wrapf(ErrStore, "%v", err)
	}
	if err := f.Close(); err != nil {
		return xerrors.Wrapf(ErrStore, "%v", err)
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return xerrors.Wrapf(ErrStore, "%v", err)
	}
	return nil
}

// lock は、置き場の状態を変える間のロックを、短い時間だけ待って取ります。
func (s Store) lock() (func(), error) {
	deadline := s.Now().Add(stateWait)
	for {
		release, ok, err := TryLock(filepath.Join(s.Root, "state.lock"), s.Now)
		if err != nil || ok {
			return release, err
		}
		if !s.Now().Before(deadline) {
			return nil, ErrBusy
		}
		time.Sleep(stateRetry)
	}
}
