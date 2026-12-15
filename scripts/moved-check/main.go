// moved-check は、検査する commit（checkout した HEAD）の最初の親の木を、data として取り出します。ADR-0202 決定6 の
// moved・removed の検査（conftest/hcl/moved）が、取り出した木と HEAD の木を比べる。
//
//	moved-check base -out <dir>
//
// 親の commit は手元に在るものだけを使い、fetch しない（checkout の fetch-depth を2にして持たせる）。手元に無ければ、
// 比べる相手が無いので落とす。
package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"regexp"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/gitenv"
	"terraform-aws-boilerplate/scripts/lib/gittree"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

var (
	errUsage = xerrors.New("使い方: moved-check base -out <dir>")
	// errParent は、検査する commit の最初の親を、手元の commit として読めないことを表します。
	errParent = xerrors.New("検査する commit の最初の親を、手元の commit として読めません")
	// errGit は、git の起動が失敗したことを表します。
	errGit = xerrors.New("git が失敗しました")

	shaPattern = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)
)

// treePaths は、比べる木の範囲。
var treePaths = []string{"usecases", "modules", "env"}

// gitFunc は、env で git を args で起動し、stdout を返します。
type gitFunc func(env []string, args ...string) ([]byte, error)

func main() {
	log.SetFlags(0)

	if err := run(os.Args[1:], os.Environ(), execGit, os.Stdout); err != nil {
		log.Fatalf("❌ moved-check: %v", err)
	}
}

func run(args, environ []string, git gitFunc, out io.Writer) error {
	if len(args) != 3 || args[0] != "base" || args[1] != "-out" || args[2] == "" {
		return errUsage
	}
	dir := args[2]

	env, err := gitenv.Env(environ)
	if err != nil {
		return xerrors.Wrap(errGit, err.Error())
	}

	sha, err := firstParent(env, git)
	if err != nil {
		return err
	}
	if _, err := git(env, "cat-file", "-e", sha+"^{commit}"); err != nil {
		return xerrors.Wrapf(errParent, "%s が手元に無い（checkout の fetch-depth を2にする）: %v", sha, err)
	}

	archive, err := git(env, append([]string{"archive", sha, "--"}, treePaths...)...)
	if err != nil {
		return xerrors.Wrapf(errGit, "git archive %s: %v", sha, err)
	}
	if err := gittree.Untar(archive, dir); err != nil {
		return err
	}

	_, err = fmt.Fprintf(out, "✅ moved-check base: 最初の親 %s の %s を %s へ取り出しました\n", sha, strings.Join(treePaths, "・"), dir)

	return xerrors.Wrap(err, "出力")
}

// firstParent は、HEAD の commit の object の、最初の parent の行の SHA を返します。浅い clone でも、commit の object は
// 親の SHA を持つ。parent の行が無い（最初の commit）か、SHA の形でなければ落とす。
func firstParent(env []string, git gitFunc) (string, error) {
	raw, err := git(env, "cat-file", "-p", "HEAD")
	if err != nil {
		return "", xerrors.Wrapf(errGit, "git cat-file -p HEAD: %v", err)
	}

	sc := bufio.NewScanner(bytes.NewReader(raw))
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			break
		}
		if sha, ok := strings.CutPrefix(line, "parent "); ok {
			if !shaPattern.MatchString(sha) {
				return "", xerrors.Wrapf(errParent, "parent の行が SHA の形でない: %q", sha)
			}

			return sha, nil
		}
	}

	return "", xerrors.Wrap(errParent, "HEAD に parent の行が無い")
}

func execGit(env []string, args ...string) ([]byte, error) {
	var stdout bytes.Buffer
	//nolint:gosec // 引数は本ファイルの固定の語と、shaPattern で確かめた SHA と、treePaths だけ
	cmd := exec.CommandContext(context.Background(), "git", args...)
	cmd.Env, cmd.Stdout, cmd.Stderr = env, &stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return nil, xerrors.Wrap(err, "git "+strings.Join(args, " "))
	}

	return stdout.Bytes(), nil
}
