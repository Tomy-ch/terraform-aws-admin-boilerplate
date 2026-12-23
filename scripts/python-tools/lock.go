package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"

	"terraform-aws-boilerplate/scripts/lib/atomicwrite"
	"terraform-aws-boilerplate/scripts/lib/toolrun"
	"terraform-aws-boilerplate/scripts/lib/workdir"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// stagedInName は、uv に渡す宣言の写しの名前です。
const stagedInName = "requirements.in"

var (
	errLockUsage = xerrors.New("usage: python-tools lock -in <in> -out <lockfile>")
	errCompile   = xerrors.New("uv pip compile が落ちました。lockfile を書き換えません")
)

// runLock は、uv で .in から lockfile を一時ディレクトリへ作り、lock-check と同じ照合を通してから -out を置き換えます。
// 推移的な依存には供給網の窓を掛け、.in の直接の依存は窓から外す（直接の依存の窓は mise.toml に対して掛かる。ADR-0503 決定18）。
// uv か照合が落ちれば -out を書き換えない。
func runLock(ctx context.Context, args []string, d deps) error {
	fs := flag.NewFlagSet("lock", flag.ContinueOnError)
	fs.SetOutput(d.stderr)
	in := fs.String("in", "", "直接の依存を宣言する .in")
	out := fs.String("out", "", "書き出す pylock.toml")
	if err := fs.Parse(args); err != nil {
		return xerrors.Wrap(errLockUsage, err.Error())
	}
	if *in == "" || *out == "" || fs.NArg() > 0 {
		return errLockUsage
	}
	if err := checkLockfileName(*out); err != nil {
		return err
	}
	inBytes, err := os.ReadFile(filepath.Clean(*in))
	if err != nil {
		return xerrors.Wrap(err, *in)
	}
	decl, err := parseIn(inBytes)
	if err != nil {
		return xerrors.Wrap(err, *in)
	}
	_, minor, err := declaredPython(d)
	if err != nil {
		return err
	}
	wd, err := d.wd()
	if err != nil {
		return xerrors.Wrap(err, "作業ディレクトリの取得")
	}
	parent := filepath.Join(wd, "tmp")
	if err := os.MkdirAll(parent, 0o750); err != nil {
		return xerrors.Wrap(err, parent)
	}
	root, cleanup, err := workdir.Temp(parent, "python-tools-lock.")
	if err != nil {
		return xerrors.Wrap(err, "lock の一時ディレクトリ")
	}
	defer cleanup()
	// uv には読んだ宣言の写しを渡す。-in を渡すと、requirements の行を作った宣言と uv が解く宣言が、読んだ後の
	// 書き換えで食い違いうる。
	if err := writeIn(root, stagedInName, inBytes); err != nil {
		return err
	}
	staged := filepath.Join(root, filepath.Base(*out))
	// 既存の lockfile を写しておくと、uv はそこに固定された版を優先する（変わらない依存を動かさない）。
	if prev, err := os.ReadFile(filepath.Clean(*out)); err == nil {
		if err := writeIn(root, filepath.Base(*out), prev); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return xerrors.Wrap(err, *out)
	}

	now := d.now().UTC()
	stamp := now.Format(time.RFC3339)
	names := make([]string, 0, len(decl.direct))
	for name := range decl.direct {
		names = append(names, name)
	}
	sort.Strings(names)
	operands := []string{filepath.Join(root, stagedInName), staged, minor, now.Add(-window).Format(time.RFC3339)}
	for _, name := range names {
		operands = append(operands, name+"="+stamp)
	}
	cmd := d.tool(ctx, "", uvEnv(), stepCompile, operands...)
	cmd.Stdin = nil
	// uv は -o に書いた lockfile を stdout へも出す。写しは要らないので捨て、診断の stderr だけを流す。
	cmd.Stdout, cmd.Stderr = io.Discard, d.stderr
	code, err := toolrun.Exec(cmd)
	if ctx.Err() != nil {
		return errInterrupted
	}
	if err != nil {
		return xerrors.Wrap(err, "uv pip compile")
	}
	if code != 0 {
		return xerrors.Wrapf(errCompile, "exit status %d", code)
	}

	b, err := os.ReadFile(staged) //nolint:gosec // G304: 読むのはこの道具が作った一時ディレクトリの中の uv の出力だけ
	if err != nil {
		return xerrors.Wrap(err, "uv が書いた lockfile")
	}
	// 1行目に .in の宣言の正規形を書く。照合はこれと .in を比べ、extras だけの変更による lockfile のずれを捕まえる。
	b = append([]byte(requirementsLine(decl.requirements)+"\n"), b...)
	n, err := verify(b, decl, now)
	if err != nil {
		return xerrors.Wrap(err, "uv が書いた lockfile は照合を通りません。lockfile を書き換えません")
	}
	if err := atomicwrite.Apply(map[string]string{*out: string(b)}, 0o644); err != nil {
		return xerrors.Wrap(err, *out)
	}
	fmt.Fprintf(d.stderr, "✅ py-lock: %s に %d 件のパッケージを書きました（推移的な依存は %s より前の公開に限る）\n",
		*out, n, now.Add(-window).Format(time.RFC3339))

	return nil
}

// writeIn は、ディレクトリ dir の中にだけ name を b で書きます。
func writeIn(dir, name string, b []byte) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return xerrors.Wrap(err, dir)
	}
	defer func() { _ = root.Close() }()
	if err := root.WriteFile(name, b, 0o600); err != nil {
		return xerrors.Wrap(err, filepath.Join(dir, name))
	}

	return nil
}
