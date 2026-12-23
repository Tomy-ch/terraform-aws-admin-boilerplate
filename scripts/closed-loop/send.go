package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"terraform-aws-boilerplate/scripts/lib/closedloop"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// runFunc は、外部の道具（git・gh）を、stdin を渡して起動し、stdout を返します。テストが差し替えます。
type runFunc func(stdin []byte, name string, args ...string) ([]byte, error)

// 送らずに終える理由。どれも失敗ではなく、窓は未送出のまま次の回に持ち越す（決定14・16・17）。
var (
	errNoOrigin = xerrors.New("origin が GitHub のリポジトリとして解けません")
	errNoGh     = xerrors.New("gh が無いか、認証されていません")
	errNoLabel  = xerrors.New("送り先に feedback の label がありません")
	errLocked   = xerrors.New("別の送出が走っています")
	errSend     = xerrors.New("Issue を作れません")
	errUnknown  = xerrors.New("前の回に Issue を作ったかを確かめられません")
	errIndex    = xerrors.New("送出索引を読み書きできません")
)

// skipped は、err が送らずに終える理由（失敗でない）かを返します。
func skipped(err error) bool {
	return xerrors.Is(err, errNoOrigin) || xerrors.Is(err, errNoGh) || xerrors.Is(err, errNoLabel) || xerrors.Is(err, errLocked)
}

// 送出索引の窓の状態。sending は Issue を作る直前に書き、作った後に sent へ進める。sending のまま残った窓は、作った後に
// 落ちた回かもしれないので、次の回に作る前に送り先の最近の Issue を本文の識別行の完全一致で探す。empty は打刻も活動も
// 無く送らなかった窓。
const (
	stateSending = "sending"
	stateSent    = "sent"
	stateEmpty   = "empty"
)

const (
	indexFile = "sent.json"
	lockFile  = "send.lock"
	// ghHost は、送り先のホスト。gh の --repo と --hostname にいつも明示し、GH_HOST などの環境で宛先が変わらないようにする。
	ghHost = "github.com"
	// retryWindow は、打刻が無く transcript を読めない Claude の窓を、次の回まで待つ間。過ぎたら送らずに empty とする。
	retryWindow = 7 * 24 * time.Hour
)

type indexEntry struct {
	State string `json:"state"`
	Issue int    `json:"issue,omitempty"`
}

// githubRemote は、origin の URL のうち github.com のリポジトリを指す形。
var githubRemote = regexp.MustCompile(`^(?:https://github\.com/|git@github\.com:|ssh://git@github\.com/)([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+?)(?:\.git)?/?$`)

// originRepo は、checkout の origin だけから送り先の owner/name を決めます（決定14）。
func originRepo(run runFunc) (string, error) {
	out, err := run(nil, "git", "remote", "get-url", "origin")
	if err != nil {
		return "", xerrors.Wrap(errNoOrigin, "origin がありません")
	}
	m := githubRemote.FindStringSubmatch(strings.TrimSpace(string(out)))
	if m == nil {
		return "", errNoOrigin
	}
	return m[1], nil
}

// ghRepo は、gh の --repo に渡す、ホストを含む送り先です。
func ghRepo(repo string) string { return ghHost + "/" + repo }

// pending は、閉じていて索引で sent・empty でない窓を、識別子の順に返します。
func pending(ws []closedloop.Window, idx map[string]indexEntry) []closedloop.Window {
	var out []closedloop.Window
	for _, w := range ws {
		if w.Closed == 0 {
			continue
		}
		if st := idx[w.ID].State; st == stateSent || st == stateEmpty {
			continue
		}
		out = append(out, w)
	}
	return out
}

// verdict は、窓を送るか・送らずに empty と記録するか・次の回まで待つかです。
type verdict int

const (
	sendIt verdict = iota
	recordEmpty
	retryLater
)

// decide は、summary をどう扱うかを決めます。打刻が無く件数が分かって活動も無い窓は empty。打刻が無く Claude の
// transcript を読めなかった窓は、閉じてから retryWindow の間は次の回まで待ち、過ぎたら empty。Codex の窓は件数を
// 数えないので、打刻が無ければ empty。
func decide(s summary, sinceClose time.Duration) verdict {
	if len(s.marks) > 0 {
		return sendIt
	}
	if s.counts.known {
		if s.counts.prompts+s.counts.toolFailures+s.counts.interrupts > 0 {
			return sendIt
		}
		return recordEmpty
	}
	if s.agent == "claude" && sinceClose < retryWindow {
		return retryLater
	}
	return recordEmpty
}

// report は、送る予定の題と本文を out へ出します。gh を起動せず、索引も窓の凍結も書きません。
func report(st closedloop.Store, cfg closedloop.Config, out io.Writer) error {
	ws, err := st.Windows()
	if err != nil {
		return err
	}
	idx, err := readIndex(st.Root)
	if err != nil {
		return err
	}
	for _, w := range pending(ws, idx) {
		s := summarize(w, cfg)
		if decide(s, st.Now().Sub(time.UnixMilli(w.Closed))) != sendIt {
			continue
		}
		title, body := render(s, cfg)
		if err := validate(title, body); err != nil {
			return xerrors.Wrapf(err, "%s", w.ID)
		}
		fmt.Fprintf(out, "%s\n\n%s\n", title, body)
	}
	return nil
}

// sender は、1回の送出の宛先と状態です。
type sender struct {
	st     closedloop.Store
	cfg    closedloop.Config
	run    runFunc
	repo   string
	labels []string // 送り先に在る、付けてよい label
	idx    map[string]indexEntry
	log    io.Writer
}

// send は、閉じて未送出の窓を origin へ Feedback Issue として送ります（決定12-17）。
func send(st closedloop.Store, cfg closedloop.Config, run runFunc, log io.Writer) error {
	release, ok, err := closedloop.TryLock(filepath.Join(st.Root, lockFile))
	if err != nil {
		return err
	}
	if !ok {
		return errLocked
	}
	defer release()
	ws, err := st.Windows()
	if err != nil {
		return err
	}
	idx, err := readIndex(st.Root)
	if err != nil {
		return err
	}
	todo := pending(ws, idx)
	if len(todo) == 0 {
		return nil
	}
	repo, err := originRepo(run)
	if err != nil {
		return err
	}
	if _, err := run(nil, "gh", "auth", "status", "--hostname", ghHost); err != nil {
		return errNoGh
	}
	labels := existingLabels(run, repo, cfg)
	if !slices.Contains(labels, closedloop.BaseLabel) {
		return errNoLabel
	}
	sd := sender{st: st, cfg: cfg, run: run, repo: repo, labels: labels, idx: idx, log: log}
	var errs []error
	for _, w := range todo {
		if err := sd.one(w.ID); err != nil {
			errs = append(errs, err)
		}
	}
	return xerrors.Join(errs...)
}

// one は、窓 id を凍結してから1件送ります。凍結した後の窓は resume で伸びないので、送った本文と窓が食い違わない。
// sending のまま残った窓は、何を送るかを決める前に、作った Issue が在るかを先に確かめる。
func (sd sender) one(id string) error {
	w, err := sd.st.Freeze(id)
	if xerrors.Is(err, closedloop.ErrOpen) {
		return nil
	}
	if err != nil {
		return err
	}
	if sd.idx[id].State == stateSending {
		n, err := findIssue(sd.run, sd.repo, id, w.Closed)
		if err != nil {
			return err
		}
		if n > 0 {
			return sd.record(id, indexEntry{State: stateSent, Issue: n})
		}
	}
	s := summarize(w, sd.cfg)
	switch decide(s, sd.st.Now().Sub(time.UnixMilli(w.Closed))) {
	case recordEmpty:
		return sd.record(id, indexEntry{State: stateEmpty})
	case retryLater:
		return nil
	}
	title, body := render(s, sd.cfg)
	if err := validate(title, body); err != nil {
		return xerrors.Wrapf(err, "%s", id)
	}
	if err := sd.record(id, indexEntry{State: stateSending}); err != nil {
		return err
	}
	args := []string{"issue", "create", "--repo", ghRepo(sd.repo), "--title", title, "--body-file", "-"}
	for _, l := range s.labels {
		if slices.Contains(sd.labels, l) {
			args = append(args, "--label", l)
		}
	}
	out, err := sd.run([]byte(body), "gh", args...)
	if err != nil {
		return xerrors.Wrapf(errSend, "%s", id)
	}
	n, err := issueNumber(sd.repo, strings.TrimSpace(string(out)))
	if err != nil {
		return xerrors.Wrapf(err, "%s", id)
	}
	fmt.Fprintf(sd.log, "closed-loop: %s を #%d として送りました\n", id, n)
	return sd.record(id, indexEntry{State: stateSent, Issue: n})
}

func (sd sender) record(id string, e indexEntry) error {
	sd.idx[id] = e
	return writeIndex(sd.st.Root, sd.idx)
}

// existingLabels は、BaseLabel と分類の規則の label のうち、送り先に在るものを名前で1つずつ確かめて返します。確かめられない
// label は無いものとして扱う（付けずに送るか、BaseLabel なら送らない）。
func existingLabels(run runFunc, repo string, cfg closedloop.Config) []string {
	names := []string{closedloop.BaseLabel}
	for _, r := range cfg.Rules {
		if !slices.Contains(names, r.Label) {
			names = append(names, r.Label)
		}
	}
	var out []string
	for _, n := range names {
		path := "repos/" + repo + "/labels/" + url.PathEscape(n)
		if _, err := run(nil, "gh", "api", "--hostname", ghHost, path, "--jq", ".name"); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// marker は、窓 id の Issue の本文の先頭の識別行です。
func marker(id string) string { return "<!-- closed-loop window=" + id + " -->" }

// findIssue は、窓が閉じた時刻より後に更新された送り先の Issue をすべて読み、本文に窓 id の識別行をちょうど1行として
// 持つものの番号を返します。窓の Issue は窓が閉じた後に作るので、この範囲に必ず入る。label には頼らない（人が外せる）。
// 読み切れないか、一致した Issue の番号が無ければ、作ったかを確かめられないので errUnknown です。
func findIssue(run runFunc, repo, id string, closedMs int64) (int, error) {
	since := time.UnixMilli(closedMs).UTC().Format(time.RFC3339)
	path := "repos/" + repo + "/issues?state=all&per_page=100&since=" + url.QueryEscape(since)
	out, err := run(nil, "gh", "api", "--hostname", ghHost, "--paginate", path, "--jq", ".[] | {number, body}")
	if err != nil {
		return 0, xerrors.Wrapf(errUnknown, "%s: 送り先の Issue を読めません", id)
	}
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var i *struct {
			Number int     `json:"number"`
			Body   *string `json:"body"`
		}
		err := dec.Decode(&i)
		if err == io.EOF {
			return 0, nil
		}
		if err != nil || i == nil {
			return 0, xerrors.Wrapf(errUnknown, "%s: 送り先の Issue を解釈できません", id)
		}
		if i.Body == nil {
			continue
		}
		lines := strings.Split(strings.ReplaceAll(*i.Body, "\r\n", "\n"), "\n")
		if !slices.Contains(lines, marker(id)) {
			continue
		}
		if i.Number < 1 {
			return 0, xerrors.Wrapf(errUnknown, "%s: 見つけた Issue の番号がありません", id)
		}
		return i.Number, nil
	}
}

// issueNumber は、gh issue create が出す URL が送り先の Issue を指すことを確かめ、番号を返します。
func issueNumber(repo, u string) (int, error) {
	prefix := "https://" + ghHost + "/" + repo + "/issues/"
	n, err := strconv.Atoi(strings.TrimPrefix(u, prefix))
	if !strings.HasPrefix(u, prefix) || err != nil || n < 1 {
		return 0, xerrors.Wrap(errSend, "作った Issue の URL を解釈できません")
	}
	return n, nil
}

// readIndex は送出索引を読みます。解釈できない項目は、中身を出さずに誤りにします。
func readIndex(root string) (map[string]indexEntry, error) {
	data, err := os.ReadFile(filepath.Clean(filepath.Join(root, indexFile)))
	if os.IsNotExist(err) {
		return map[string]indexEntry{}, nil
	}
	if err != nil {
		return nil, xerrors.Wrap(errIndex, "読めません")
	}
	var idx map[string]indexEntry
	if err := json.Unmarshal(data, &idx); err != nil || idx == nil {
		return nil, xerrors.Wrap(errIndex, "オブジェクトとして解釈できません")
	}
	for id, e := range idx {
		if !closedloop.ValidWindowID(id) || !slices.Contains([]string{stateSending, stateSent, stateEmpty}, e.State) {
			return nil, xerrors.Wrap(errIndex, "解釈できない項目があります")
		}
	}
	return idx, nil
}

func writeIndex(root string, idx map[string]indexEntry) error {
	data, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		return xerrors.Wrap(errIndex, "組めません")
	}
	return closedloop.WriteFile(filepath.Join(root, indexFile), append(data, '\n'))
}
