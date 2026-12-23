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
// 無く送らなかった窓で、そう決めたときの窓の閉じた時刻を持つ。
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
	// Closed は、empty と決めたときの窓の閉じた時刻（ミリ秒）。resume で窓が伸びて閉じ直せば食い違うので、判定し直す。
	Closed int64 `json:"closedMs,omitempty"`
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

// pending は、閉じていて索引で sent でなく、いまの閉じた時刻で empty と決めていない窓を、識別子の順に返します。
func pending(ws []closedloop.Window, idx map[string]indexEntry) []closedloop.Window {
	var out []closedloop.Window
	for _, w := range ws {
		if w.Closed == 0 {
			continue
		}
		e := idx[w.ID]
		if e.State == stateSent || e.State == stateEmpty && e.Closed == w.Closed {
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
		if err := sd.one(w); err != nil {
			errs = append(errs, err)
		}
	}
	return xerrors.Join(errs...)
}

// one は、閉じた窓 w を1件送ります。窓を凍結するのは送ると決めた後だけで、凍結した窓は resume で伸びず新しい窓を開く
// （決定4 の但し書き）。待つ窓・empty の窓・本文が形に当たらない窓は凍結しないので、resume で同じ窓が続く。
// sending のまま残った窓は、何を送るかを決める前に、作った Issue が在るかを先に確かめる。
func (sd sender) one(w closedloop.Window) error {
	id := w.ID
	if w.Closed == 0 {
		return nil
	}
	sending := sd.idx[id].State == stateSending
	if sending {
		n, err := findIssue(sd.run, sd.repo, id)
		if err != nil {
			return err
		}
		if n > 0 {
			return sd.record(id, indexEntry{State: stateSent, Issue: n})
		}
	}
	_, v, err := sd.prepare(w)
	if err != nil {
		return err
	}
	if v != sendIt {
		if sending {
			// 一度送ると決めて作れなかった窓は、transcript が読めなくなっても empty にせず、送れるまで持ち越す。
			return nil
		}
		if v == recordEmpty {
			return sd.record(id, indexEntry{State: stateEmpty, Closed: w.Closed})
		}
		return nil
	}
	// 送ると決めてから凍結し、凍結した時点の窓で数え直す。凍結の前に resume で開き直されていれば送らない。
	w, err = sd.st.Freeze(id)
	if xerrors.Is(err, closedloop.ErrOpen) {
		return nil
	}
	if err != nil {
		return err
	}
	s, v, err := sd.prepare(w)
	if err != nil || v != sendIt {
		return err
	}
	title, body := render(s, sd.cfg)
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

// prepare は、窓 w を数えてどう扱うかを決め、送るなら本文が決まった形に当たることを確かめます（決定20）。
func (sd sender) prepare(w closedloop.Window) (summary, verdict, error) {
	s := summarize(w, sd.cfg)
	v := decide(s, sd.st.Now().Sub(time.UnixMilli(w.Closed)))
	if v != sendIt {
		return s, v, nil
	}
	if err := validate(render(s, sd.cfg)); err != nil {
		return s, v, xerrors.Wrapf(err, "%s", w.ID)
	}
	return s, v, nil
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

// findIssue は、送り先の Issue（Pull Request を除く）を頁の終わりまで読み、本文に窓 id の識別行をちょうど1行として持つ
// ものの番号を返します。手元の時計と GitHub の時刻のずれで取りこぼさないよう、時刻で絞らない。label にも頼らない（人が
// 外せる）。読み切れないか、番号の無い項目があれば、作ったかを確かめられないので errUnknown です。
func findIssue(run runFunc, repo, id string) (int, error) {
	path := "repos/" + repo + "/issues?state=all&per_page=100"
	out, err := run(nil, "gh", "api", "--hostname", ghHost, "--paginate", path,
		"--jq", ".[] | select(.pull_request == null) | {number, body}")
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
		if err != nil || i == nil || i.Number < 1 {
			return 0, xerrors.Wrapf(errUnknown, "%s: 送り先の Issue を解釈できません", id)
		}
		if i.Body == nil {
			continue
		}
		lines := strings.Split(strings.ReplaceAll(*i.Body, "\r\n", "\n"), "\n")
		if slices.Contains(lines, marker(id)) {
			return i.Number, nil
		}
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
