package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

	"scripts/lib/gitrev"
	"scripts/lib/toolrun"
	"scripts/lib/xerrors"
)

// object は、範囲の commit が足した tree か blob と、それが最初に見つかったパスです。
type object struct{ sha, path string }

// finding は、実行形式の blob とその形式です。
type finding struct {
	object

	format string
}

// runBlobs は、範囲の commit が足した blob の先頭を読みます。実行形式が在れば、すべてを w へ挙げて errFound です。commit が
// 0件なら errNoCommits です。
func runBlobs(args []string, w io.Writer, tool toolFunc, env envFunc, root string) error {
	r, err := parseRange("blobs", args, w, tool, env, root)
	if err != nil {
		return err
	}
	commits, objects, err := listObjects(tool, root, r)
	if err != nil {
		return err
	}
	if commits == 0 {
		return r.noCommits()
	}
	blobs, found, err := readObjects(tool, r.env, root, objects)
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "検査対象: %d commit が足した %d blob (%s..%s)\n", commits, blobs, r.from, r.to)
	if len(found) == 0 {
		return nil
	}
	for _, f := range found {
		fmt.Fprintf(w, "  %q: %s（blob %s）\n", f.path, f.format, f.sha)
	}
	fmt.Fprintln(w, "足した commit は git log --find-object=<blob> で分かります。後の commit で外しても、blob は merge で履歴に残ります。")
	fmt.Fprintln(w, "最終の木に残っていれば取り除き、ベースから切った新しいブランチへ、その木だけを積み直してください。")

	return xerrors.Wrapf(errFound, "%d 件", len(found))
}

// listObjects は、範囲の commit の数と、その commit が足した tree と blob を返します。リポジトリが浅ければ errShallow、
// 浅いかを読めないか、一覧の commit の数が数え直した数と違えば errGit です。
func listObjects(tool toolFunc, root string, r commitRange) (int, []object, error) {
	shallow, err := gitOutput(tool, r.env, root, stepShallow, "")
	if err != nil {
		return 0, nil, err
	}
	switch answer := strings.TrimSpace(shallow); answer {
	case "false":
	case "true":
		return 0, nil, errShallow
	default:
		return 0, nil, xerrors.Wrapf(errGit, "rev-parse --is-shallow-repository の出力 %q を読めません", answer)
	}
	want, err := count(tool, stepCountAll, root, r)
	if err != nil {
		return 0, nil, err
	}
	out, err := gitOutput(tool, r.env, root, stepObjects, r.stdin())
	if err != nil {
		return 0, nil, err
	}
	commits, objects, err := parseObjects(out)
	if err != nil {
		return 0, nil, err
	}
	if commits != want {
		return 0, nil, xerrors.Wrapf(errGit, "一覧の commit は %d 件ですが、rev-list --count は %d 件です", commits, want)
	}

	return commits, objects, nil
}

// parseObjects は、git rev-list --objects の出力から、commit の数と、tree と blob の一覧を返します。commit の行は sha だけで、
// tree と blob の行は sha の後ろに空白とパス（根の tree は空）が続きます。どちらでもない行は errGit です。
func parseObjects(out string) (int, []object, error) {
	commits := 0
	var objects []object
	for line := range strings.Lines(out) {
		sha, path, named := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
		if !gitrev.IsHash(sha) {
			return 0, nil, xerrors.Wrapf(errGit, "rev-list --objects の行 %q を読めません", line)
		}
		if !named {
			commits++

			continue
		}
		objects = append(objects, object{sha: sha, path: path})
	}

	return commits, objects, nil
}

// readObjects は、objects の中身を git cat-file --batch で読み、blob の数と実行形式の blob を返します。中身は先頭だけを
// 見て捨て、溜めません。
func readObjects(tool toolFunc, env []string, root string, objects []object) (int, []finding, error) {
	if len(objects) == 0 {
		return 0, nil, nil
	}
	var stdin strings.Builder
	for _, o := range objects {
		stdin.WriteString(o.sha + "\n")
	}
	var stderr bytes.Buffer
	pr, pw := io.Pipe()
	cmd := tool(context.Background(), root, env, stepRead)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(stdin.String()), pw, &stderr

	var (
		blobs    int
		found    []finding
		parseErr error
	)
	done := make(chan struct{})
	go func() {
		defer close(done)
		blobs, found, parseErr = parseBatch(pr, objects)
		// 途中で読むのを止めると git が書き込みで止まるので、残りを捨てる。
		_, _ = io.Copy(io.Discard, pr)
	}()
	code, err := toolrun.Exec(cmd)
	_ = pw.Close()
	<-done
	if err != nil {
		return 0, nil, err
	}
	if code != 0 {
		return 0, nil, xerrors.Wrapf(errGit, "git（%s）が rc=%d で終わりました: %s", stepRead, code, strings.TrimSpace(stderr.String()))
	}

	return blobs, found, parseErr
}

// parseBatch は、git cat-file --batch（書式は `%(objectname) %(objecttype) %(objectsize)`）の出力を objects の順に読み、blob の
// 数と実行形式の blob を返します。object が欠ける、順が違う、余りが在る、途中で終わるものは errGit です。
func parseBatch(r io.Reader, objects []object) (int, []finding, error) {
	br := bufio.NewReader(r)
	blobs := 0
	var found []finding
	for _, o := range objects {
		header, err := br.ReadString('\n')
		if err != nil {
			return 0, nil, xerrors.Wrapf(errGit, "cat-file --batch の出力が %s の前で終わりました", o.sha)
		}
		kind, size, err := parseHeader(header, o.sha)
		if err != nil {
			return 0, nil, err
		}
		head, err := readHead(br, size)
		if err != nil {
			return 0, nil, xerrors.Wrapf(err, "%s", o.sha)
		}
		if kind != "blob" {
			continue
		}
		blobs++
		if format := executable(head); format != "" {
			found = append(found, finding{object: o, format: format})
		}
	}
	if _, err := br.ReadByte(); err != io.EOF {
		return 0, nil, xerrors.Wrap(errGit, "cat-file --batch の出力に余りがあります")
	}

	return blobs, found, nil
}

// parseHeader は、cat-file --batch の object の見出しから種類と長さを返します。sha が want でないか、tree と blob の見出しで
// なければ（missing を含む）errGit です。
func parseHeader(header, want string) (string, int64, error) {
	unreadable := xerrors.Wrapf(errGit, "cat-file --batch の見出し %q を %s として読めません", header, want)
	fields := strings.Fields(header)
	if len(fields) != 3 || fields[0] != want || (fields[1] != "blob" && fields[1] != "tree") {
		return "", 0, unreadable
	}
	size, err := strconv.ParseInt(fields[2], 10, 64)
	if err != nil || size < 0 {
		return "", 0, unreadable
	}

	return fields[1], size, nil
}

// readHead は、r から長さ size の中身と区切りの改行を読み進め、先頭の [headSize] までを返します。
func readHead(r *bufio.Reader, size int64) ([]byte, error) {
	truncated := xerrors.Wrap(errGit, "cat-file --batch の出力が中身の途中で終わりました")
	head := make([]byte, min(size, headSize))
	if _, err := io.ReadFull(r, head); err != nil {
		return nil, truncated
	}
	if _, err := io.CopyN(io.Discard, r, size-int64(len(head))); err != nil {
		return nil, truncated
	}
	if b, err := r.ReadByte(); err != nil || b != '\n' {
		return nil, truncated
	}

	return head, nil
}
