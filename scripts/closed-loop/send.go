package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/closedloop"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// runFunc は、外部の道具（git・gh）を起動し、stdout を返します。テストが差し替えます。
type runFunc func(name string, args ...string) ([]byte, error)

// 送らずに終える理由。どれも失敗ではなく、窓は未送出のまま次の回に持ち越す（決定14・16・17）。
var (
	errNoOrigin = xerrors.New("origin が GitHub のリポジトリとして解けません")
	errNoGh     = xerrors.New("gh が無いか、認証されていません")
	errNoLabel  = xerrors.New("送り先に feedback の label がありません")
	errLocked   = xerrors.New("別の送出が走っています")
	errSend     = xerrors.New("Issue を作れません")
	errIndex    = xerrors.New("送出索引を読み書きできません")
)

// skipped は、err が送らずに終える理由（失敗でない）かを返します。
func skipped(err error) bool {
	return xerrors.Is(err, errNoOrigin) || xerrors.Is(err, errNoGh) || xerrors.Is(err, errNoLabel) || xerrors.Is(err, errLocked)
}

// 送出索引の窓の状態。sending は Issue を作る直前に書き、作った後に sent へ進める。sending のまま残った窓は、次の回に
// 作る前に既存の Issue を探す（作った後に落ちた回の二重の送出を防ぐ）。empty は打刻も発話も無く送らなかった窓。
const (
	stateSending = "sending"
	stateSent    = "sent"
	stateEmpty   = "empty"
)

const (
	indexFile = "sent.json"
	lockFile  = "send.lock"
)

type indexEntry struct {
	State string `json:"state"`
	Issue int    `json:"issue,omitempty"`
}

// githubRemote は、origin の URL のうち github.com のリポジトリを指す形。
var githubRemote = regexp.MustCompile(`^(?:https://github\.com/|git@github\.com:|ssh://git@github\.com/)([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+?)(?:\.git)?/?$`)

// originRepo は、checkout の origin だけから送り先の owner/name を決めます（決定14）。
func originRepo(run runFunc) (string, error) {
	out, err := run("git", "remote", "get-url", "origin")
	if err != nil {
		return "", xerrors.Wrap(errNoOrigin, "origin がありません")
	}
	m := githubRemote.FindStringSubmatch(strings.TrimSpace(string(out)))
	if m == nil {
		return "", errNoOrigin
	}
	return m[1], nil
}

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

// empty は、段の打刻も利用者の発話も無い窓かを返します。そういう窓は作業ではないので送らない。
func empty(s summary) bool {
	return len(s.marks) == 0 && s.counts.prompts == 0
}

// report は、送る予定の題と本文を out へ出します。gh を起動せず、索引も書きません。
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
		if empty(s) {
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

// send は、閉じて未送出の窓を origin へ Feedback Issue として送ります（決定12-17）。
func send(st closedloop.Store, cfg closedloop.Config, run runFunc, log io.Writer) error {
	release, ok, err := closedloop.TryLock(filepath.Join(st.Root, lockFile), st.Now)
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
	if _, err := run("gh", "auth", "status", "--hostname", "github.com"); err != nil {
		return errNoGh
	}
	labels, err := repoLabels(run, repo)
	if err != nil {
		return err
	}
	if !slices.Contains(labels, closedloop.BaseLabel) {
		return errNoLabel
	}
	var errs []error
	for _, w := range todo {
		if err := sendOne(st, cfg, run, repo, labels, idx, w, log); err != nil {
			errs = append(errs, err)
		}
	}
	return xerrors.Join(errs...)
}

func sendOne(st closedloop.Store, cfg closedloop.Config, run runFunc, repo string, labels []string, idx map[string]indexEntry, w closedloop.Window, log io.Writer) error {
	s := summarize(w, cfg)
	if empty(s) {
		idx[w.ID] = indexEntry{State: stateEmpty}
		return writeIndex(st.Root, idx)
	}
	title, body := render(s, cfg)
	if err := validate(title, body); err != nil {
		return xerrors.Wrapf(err, "%s", w.ID)
	}
	if idx[w.ID].State == stateSending {
		n, err := findIssue(run, repo, w.ID)
		if err != nil {
			return err
		}
		if n > 0 {
			idx[w.ID] = indexEntry{State: stateSent, Issue: n}
			return writeIndex(st.Root, idx)
		}
	}
	idx[w.ID] = indexEntry{State: stateSending}
	if err := writeIndex(st.Root, idx); err != nil {
		return err
	}
	bodyPath := filepath.Join(st.Root, "body-"+w.ID+".md")
	if err := closedloop.WriteFile(bodyPath, []byte(body)); err != nil {
		return err
	}
	defer func() { _ = os.Remove(bodyPath) }()
	args := []string{"issue", "create", "--repo", repo, "--title", title, "--body-file", bodyPath}
	for _, l := range s.labels {
		if slices.Contains(labels, l) {
			args = append(args, "--label", l)
		}
	}
	out, err := run("gh", args...)
	if err != nil {
		return xerrors.Wrapf(errSend, "%s", w.ID)
	}
	n, err := issueNumber(repo, strings.TrimSpace(string(out)))
	if err != nil {
		return err
	}
	idx[w.ID] = indexEntry{State: stateSent, Issue: n}
	fmt.Fprintf(log, "closed-loop: %s を #%d として送りました\n", w.ID, n)
	return writeIndex(st.Root, idx)
}

// repoLabels は、送り先の label の名前の一覧を読みます。
func repoLabels(run runFunc, repo string) ([]string, error) {
	out, err := run("gh", "label", "list", "--repo", repo, "--limit", "500", "--json", "name")
	if err != nil {
		return nil, xerrors.Wrap(errSend, "label の一覧を読めません")
	}
	var ls []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(out, &ls); err != nil {
		return nil, xerrors.Wrap(errSend, "label の一覧を解釈できません")
	}
	names := make([]string, len(ls))
	for i, l := range ls {
		names[i] = l.Name
	}
	return names, nil
}

// findIssue は、窓 id を本文に持つ feedback の Issue の番号を返します。無ければ 0。
func findIssue(run runFunc, repo, id string) (int, error) {
	out, err := run("gh", "issue", "list", "--repo", repo, "--state", "all", "--label", closedloop.BaseLabel,
		"--search", id+" in:body", "--json", "number")
	if err != nil {
		return 0, xerrors.Wrapf(errSend, "%s の既存の Issue を探せません", id)
	}
	var is []struct {
		Number int `json:"number"`
	}
	if err := json.Unmarshal(out, &is); err != nil {
		return 0, xerrors.Wrapf(errSend, "%s の検索の結果を解釈できません", id)
	}
	if len(is) == 0 {
		return 0, nil
	}
	return is[0].Number, nil
}

// issueNumber は、gh issue create が出す URL が送り先の Issue を指すことを確かめ、番号を返します。
func issueNumber(repo, url string) (int, error) {
	prefix := "https://github.com/" + repo + "/issues/"
	n, err := strconv.Atoi(strings.TrimPrefix(url, prefix))
	if !strings.HasPrefix(url, prefix) || err != nil || n < 1 {
		return 0, xerrors.Wrap(errSend, "作った Issue の URL を解釈できません")
	}
	return n, nil
}

func readIndex(root string) (map[string]indexEntry, error) {
	idx := map[string]indexEntry{}
	data, err := os.ReadFile(filepath.Clean(filepath.Join(root, indexFile)))
	if os.IsNotExist(err) {
		return idx, nil
	}
	if err != nil {
		return nil, xerrors.Wrapf(errIndex, "%v", err)
	}
	if err := json.Unmarshal(data, &idx); err != nil {
		return nil, xerrors.Wrap(errIndex, "解釈できません")
	}
	for id, e := range idx {
		if !closedloop.ValidWindowID(id) || !slices.Contains([]string{stateSending, stateSent, stateEmpty}, e.State) {
			return nil, xerrors.Wrapf(errIndex, "解釈できない項目 %q", id)
		}
	}
	return idx, nil
}

func writeIndex(root string, idx map[string]indexEntry) error {
	data, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		return xerrors.Wrapf(errIndex, "%v", err)
	}
	return closedloop.WriteFile(filepath.Join(root, indexFile), append(data, '\n'))
}
