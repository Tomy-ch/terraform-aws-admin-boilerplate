package main

import (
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

// commitRange は、commit へ解決した範囲と、git へ渡す env です。from と to は利用者が渡した rev のままです。
type commitRange struct {
	from, to       string
	fromSHA, toSHA string
	env            []string
}

// stdin は、起点から届かず終点から届く commit を、git rev-list --stdin の形で表します。
func (r commitRange) stdin() string { return "^" + r.fromSHA + "\n" + r.toSHA + "\n" }

// noCommits は、範囲の commit が0件であることを、渡された rev を添えて返します。
func (r commitRange) noCommits() error {
	return xerrors.Wrapf(errNoCommits, "base=%s head=%s", r.from, r.to)
}

// runCheck は、範囲の merge でない commit を数えて w へ出します。0件は errNoCommits です。-allow-empty が在れば、両端が commit へ
// 解決できた範囲の0件を、件数を出したうえで errEmptyRange にします。
func runCheck(args []string, w io.Writer, tool toolFunc, env envFunc, root string) error {
	var allowEmpty bool
	r, err := parseRange("check", args, w, tool, env, root, func(f *flag.FlagSet) {
		f.BoolVar(&allowEmpty, "allow-empty", false, "両端が解決できた範囲の0件を、失敗と分けた終了コードで返す（push の前の検査）")
	})
	if err != nil {
		return err
	}
	n, err := count(tool, stepCount, root, r)
	if err != nil {
		return err
	}
	if n == 0 && !allowEmpty {
		return r.noCommits()
	}
	fmt.Fprintf(w, "検査対象: %d commit (%s..%s)\n", n, r.from, r.to)
	if n == 0 {
		return errEmptyRange
	}

	return nil
}

// parseRange は、サブコマンド name の引数 -from と -to を読み、root のリポジトリで commit へ解決します。extra は、サブコマンドだけの
// flag を足します。
func parseRange(name string, args []string, w io.Writer, tool toolFunc, env envFunc, root string, extra ...func(*flag.FlagSet)) (commitRange, error) {
	fset := flag.NewFlagSet("commit-range "+name, flag.ContinueOnError)
	fset.SetOutput(w)
	from := fset.String("from", "", "範囲の起点（ベースの先端）")
	to := fset.String("to", "", "範囲の終点")
	for _, add := range extra {
		add(fset)
	}
	if err := fset.Parse(args); err != nil {
		return commitRange{}, xerrors.Wrapf(errUsage, "%v", err)
	}
	if *to == "" || fset.NArg() > 0 {
		return commitRange{}, xerrors.Wrapf(errUsage, "commit-range %s -from <base> -to <head>", name)
	}
	if *from == "" {
		return commitRange{}, errNoBase
	}
	e, err := env()
	if err != nil {
		return commitRange{}, xerrors.Wrapf(errGit, "%v", err)
	}
	fromSHA, err := resolve(tool, e, root, *from)
	if err != nil {
		return commitRange{}, err
	}
	toSHA, err := resolve(tool, e, root, *to)
	if err != nil {
		return commitRange{}, err
	}

	return commitRange{from: *from, to: *to, fromSHA: fromSHA, toSHA: toSHA, env: e}, nil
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

// count は、範囲の commit を段 step（stepCount は merge を除き、stepCountAll は含める）で数えます。出力が 0 以上の整数で
// なければ errGit です。
func count(tool toolFunc, step, root string, r commitRange) (int, error) {
	out, err := gitOutput(tool, r.env, root, step, r.stdin())
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil || n < 0 {
		return 0, xerrors.Wrapf(errGit, "rev-list --count の出力 %q が数ではありません", out)
	}

	return n, nil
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
