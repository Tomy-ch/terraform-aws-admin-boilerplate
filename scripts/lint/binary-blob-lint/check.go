package main

import (
	"bufio"
	"bytes"
	"context"
	"flag"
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

// runCheck は、root のリポジトリで -from と -to を commit へ解決し、範囲の commit が足した blob の先頭を読みます。実行形式が
// 在れば、すべてを w へ挙げて errFound です。commit が0件なら errNoCommits です。
func runCheck(args []string, w io.Writer, tool toolFunc, env envFunc, root string) error {
	fset := flag.NewFlagSet("binary-blob-lint check", flag.ContinueOnError)
	fset.SetOutput(w)
	from := fset.String("from", "", "範囲の起点（ベースの先端）")
	to := fset.String("to", "", "範囲の終点")
	if err := fset.Parse(args); err != nil {
		return xerrors.Wrapf(errUsage, "%v", err)
	}
	if *to == "" || fset.NArg() > 0 {
		return xerrors.Wrap(errUsage, "binary-blob-lint check -from <base> -to <head>")
	}
	if *from == "" {
		return errNoBase
	}
	e, err := env()
	if err != nil {
		return xerrors.Wrapf(errGit, "%v", err)
	}
	fromSHA, err := resolve(tool, e, root, *from)
	if err != nil {
		return err
	}
	toSHA, err := resolve(tool, e, root, *to)
	if err != nil {
		return err
	}
	commits, objects, err := listObjects(tool, e, root, fromSHA, toSHA)
	if err != nil {
		return err
	}
	if commits == 0 {
		return xerrors.Wrapf(errNoCommits, "base=%s head=%s", *from, *to)
	}
	blobs, found, err := readObjects(tool, e, root, objects)
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "検査対象: %d commit が足した %d blob (%s..%s)\n", commits, blobs, *from, *to)
	if len(found) == 0 {
		return nil
	}
	for _, f := range found {
		fmt.Fprintf(w, "  %q: %s（blob %s）\n", f.path, f.format, f.sha)
	}
	fmt.Fprintln(w, "足した commit は git log --find-object=<blob> で分かります。後の commit で外しても、blob は merge で履歴に残ります。")
	fmt.Fprintln(w, "ベースから新しいブランチを切り、最終の木だけを積み直してください。")

	return xerrors.Wrapf(errFound, "%d 件", len(found))
}

// resolve は、rev を root のリポジトリで commit の完全な sha へ解決します。解決できなければ errUnresolved です。
func resolve(tool toolFunc, env []string, root, rev string) (string, error) {
	unresolved := xerrors.Wrapf(errUnresolved, "%q", rev)
	stdin, err := gitrev.Query(rev)
	if err != nil {
		return "", unresolved
	}
	out, err := gitOutput(tool, env, root, stepResolve, stdin)
	if err != nil {
		return "", err
	}
	sha, err := gitrev.Parse(out)
	if err != nil {
		return "", unresolved
	}

	return sha, nil
}

// listObjects は、from から届かず to から届く commit の数と、その commit が足した tree と blob を返します。リポジトリが浅ければ
// errShallow、浅いかを読めないか、一覧の commit の数が数え直した数と違えば errGit です。
func listObjects(tool toolFunc, env []string, root, from, to string) (int, []object, error) {
	shallow, err := gitOutput(tool, env, root, stepShallow, "")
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
	stdin := "^" + from + "\n" + to + "\n"
	count, err := gitOutput(tool, env, root, stepCount, stdin)
	if err != nil {
		return 0, nil, err
	}
	out, err := gitOutput(tool, env, root, stepObjects, stdin)
	if err != nil {
		return 0, nil, err
	}
	commits, objects, err := parseObjects(out)
	if err != nil {
		return 0, nil, err
	}
	if want := strings.TrimSpace(count); strconv.Itoa(commits) != want {
		return 0, nil, xerrors.Wrapf(errGit, "一覧の commit は %d 件ですが、rev-list --count は %q です", commits, want)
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

// gitOutput は、root で git の段 step を stdin を渡して起動し、stdout を返します。0 でない終了コードは、stderr だけを添えた
// errGit です。
func gitOutput(tool toolFunc, env []string, root, step, stdin string) (string, error) {
	cmd := tool(context.Background(), root, env, step)
	var stdout, stderr bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(stdin), &stdout, &stderr
	code, err := toolrun.Exec(cmd)
	if err != nil {
		return "", err
	}
	if code != 0 {
		return "", xerrors.Wrapf(errGit, "git（%s）が rc=%d で終わりました: %s", step, code, strings.TrimSpace(stderr.String()))
	}

	return stdout.String(), nil
}
