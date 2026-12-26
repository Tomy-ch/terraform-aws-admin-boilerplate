package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"scripts/lib/gitenv"
	"scripts/lib/gitrev"
	"scripts/lib/toolrun"
	"scripts/lib/xerrors"
)

// pushLineFields は、git が pre-push の stdin へ渡す1行の欄の数です（`<local ref> <local oid> <remote ref> <remote oid>`）。
const pushLineFields = 4

type pushRef struct{ name, oid string }

// runPushRefs は、git が pre-push の stdin へ渡した ref のそれぞれについて、送る commit がどれも走査の範囲に入るか、origin へ
// 公開済みかを確かめます。範囲の走査（gitleaks-range・trufflehog-range）の終点は HEAD なので、HEAD から届かない commit の push は、
// 走査が見ないまま通ります。ref の削除は送る commit が無いので数えません。0件（手で起動した、送るものが無い）は通し、件数を
// 出します。
func runPushRefs(args []string, log io.Writer, r runner) error {
	if len(args) > 0 {
		return xerrors.Wrap(errUsage, "secret-scan push-refs は引数を取りません")
	}
	refs, deleted, err := readPushRefs(r.stdin)
	if err != nil {
		return err
	}
	env, err := gitenv.Env(r.environ)
	if err != nil {
		return err
	}
	var unscanned []string
	for _, ref := range refs {
		n, err := unscannedCommits(r, env, ref)
		if err != nil {
			return err
		}
		if n > 0 {
			unscanned = append(unscanned, fmt.Sprintf("%s（%d commit）", ref.name, n))
		}
	}
	if len(unscanned) > 0 {
		return xerrors.Wrapf(errUnscanned, "%s。その branch へ switch してから push してください", strings.Join(unscanned, ", "))
	}
	if len(refs) == 0 {
		fmt.Fprintf(log, "✅ push-refs: 確かめる commit はありません（push する ref 0 件、削除 %d 件）\n", deleted)

		return nil
	}
	fmt.Fprintf(log, "✅ push-refs: push する ref %d 件（ほかに削除 %d 件）の commit は、どれも走査の範囲か公開済みです\n", len(refs), deleted)

	return nil
}

// readPushRefs は、pre-push の stdin を読み、送る ref と、削除する ref の数を返します。local ref は `HEAD@{1 day ago}` のように
// 空白を含みうるので、欄は行の末尾から数えます。区切りは空白1つだけです（ref の名前は全角の空白を含みうる）。欄が足りないか、oid が object 名でなければ errInput です。
func readPushRefs(in io.Reader) (refs []pushRef, deleted int, err error) {
	if in == nil {
		return nil, 0, nil
	}
	s := bufio.NewScanner(in)
	for s.Scan() {
		f := strings.Split(s.Text(), " ")
		if len(f) < pushLineFields {
			return nil, 0, xerrors.Wrapf(errInput, "pre-push の stdin の行 %q の欄が %d 個より少ないです", s.Text(), pushLineFields)
		}
		i := len(f) - pushLineFields + 1
		ref := pushRef{name: strings.Join(f[:i], " "), oid: f[i]}
		if !gitrev.IsHash(ref.oid) || !gitrev.IsHash(f[len(f)-1]) {
			return nil, 0, xerrors.Wrapf(errInput, "pre-push の stdin の行 %q の oid が object 名ではありません", s.Text())
		}
		if strings.Trim(ref.oid, "0") == "" {
			deleted++

			continue
		}
		refs = append(refs, ref)
	}
	if err := s.Err(); err != nil {
		return nil, 0, xerrors.Wrapf(errInput, "pre-push の stdin: %v", err)
	}

	return refs, deleted, nil
}

// unscannedCommits は、ref から届き、HEAD からも origin の追跡 ref からも届かない commit の数を返します。先に commit へ解決するのは、
// git rev-list が blob や tree を渡されても 0 件・終了コード 0 を返すためです。commit に行き着かなければ errPushRef です。
func unscannedCommits(r runner, env []string, ref pushRef) (int, error) {
	sha, err := resolveFrom(r, env, r.root, ref.oid)
	if errors.Is(err, errFromUnresolved) {
		return 0, xerrors.Wrapf(errPushRef, "%s（%s）", ref.name, ref.oid)
	}
	if err != nil {
		return 0, err
	}
	out, err := gitOutput(r, env, r.root, stepUnscanned, sha, "")
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil || n < 0 {
		return 0, xerrors.Wrapf(toolrun.ErrTool, "git rev-list --count の出力 %q が数ではありません", out)
	}

	return n, nil
}
