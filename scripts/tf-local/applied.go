package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"terraform-aws-boilerplate/scripts/lib/cientry"
	"terraform-aws-boilerplate/scripts/lib/toolrun"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// ci-applied-permissions は、管理アカウントの identity root の apply の後に、統制の policy の実際の本文と付与を、apply
// した構造と照らす段（bootstrap-check の applied-permissions）。plan の時点で作る組織の資源の ARN が決まらず、
// ci-permissions が本文の一部だけを見た分を、apply の後に照らす。apply は済んでいるので、失敗の種類は applied として revert の対象にしない（scripts/apply-revert の skipKinds）。

const (
	stageAppliedPermissions = "applied-permissions"

	// stepCIStateJSON は、apply の後の state の `terraform show -json`。
	stepCIStateJSON = "ci-state-json"
	// stepCIAppliedPermissions は bootstrap-check の applied-permissions。operand は project と region の2つ。
	stepCIAppliedPermissions = "bootstrap-check-applied-permissions"

	appliedStateFile = "state.json"
)

var (
	errCIApplied    = xerrors.New("❌ apply は済みました。CI の role の権限が、apply した構造とずれています（理由は上の行）")
	errCIAppliedRun = xerrors.New("❌ apply は済みました。CI の role の権限を apply の後に確かめられません（理由は上の行）")
)

// appliedCheckRequired は、入口が apply の後の権限の段を要ること。管理アカウントの identity root の apply の入口だけ。
func appliedCheckRequired(mode, env, root string) bool {
	return mode == ciModeApply && env == permissionsEnv && root == string(cientry.RootIdentity)
}

// failureOutput は、apply の入口の failure に書く失敗の種類。apply の後の権限の段の失敗は applied と書く。
func failureOutput(stage string) string {
	if stage == stageAppliedPermissions {
		return "applied"
	}

	return stage
}

// ciAppliedPermissionsStep は ci-applied-permissions です。apply が終わっていなければ何もしません。bootstrap-check の
// 判定の失敗（終了コード 1）は判定、ほかは確かめられなかったとして段の失敗に残します。どちらも、apply が済んでいる
// ことと、env と root を出します。
func ciAppliedPermissionsStep(args []string, d deps, stdout io.Writer) (string, error) {
	var work, decl string
	statePath, err := ciStepArgs("ci-applied-permissions", args, d, func(fs *flag.FlagSet) {
		fs.StringVar(&work, "work", "", "")
		fs.StringVar(&decl, "decl", "", "")
	})
	if err != nil {
		return "", err
	}
	if work == "" || decl == "" {
		return "", xerrors.Wrap(errUsage, "ci-applied-permissions は -work と -decl が要ります")
	}
	s, err := loadCIState(statePath)
	if err != nil {
		return "", err
	}
	if s.Mode != ciModeApply || !s.AppliedCheck {
		return "", xerrors.Wrap(errUsage, "apply の後の権限の段を要らない入口では、確かめません")
	}
	if s.Stage != "" || !s.Applied {
		return "apply が終わっていないので、apply の後の権限を確かめません", nil
	}
	if err := ciRunApplied(s, d, stdout, work, decl); err != nil {
		s.fail(stageAppliedPermissions)
		s.Established = isVerdict(err)
		if _, werr := fmt.Fprintf(stdout, "❌ %s: apply は済みました。CI の role の権限を apply した構造と照らせないか、ずれています（行の種類は上の NG の行）\n", s.Root); werr != nil {
			return "", errors.Join(err, werr)
		}
		if serr := s.save(statePath); serr != nil {
			return "", errors.Join(err, serr)
		}

		return "", err
	}
	s.done(stageAppliedPermissions)

	return "✅ apply の後の CI の role の権限が、apply した構造と一致しました", s.save(statePath)
}

// ciRunApplied は、apply の後の state を `terraform show -json` で作業ディレクトリへ書き、bootstrap-check を project と
// region の operand で1回だけ起動します。出力は12桁の数字を伏せてから出します。
func ciRunApplied(s ciState, d deps, stdout io.Writer, parent, decl string) error {
	if !tokenPattern.MatchString(s.Project) {
		return xerrors.Wrapf(errToken, "project %q", s.Project)
	}
	if !regionPattern.MatchString(s.Region) {
		return xerrors.Wrap(errRegionMalformed, s.Region)
	}
	work, cleanup, err := ciWorkUnder(d.root, parent, "applied-", d.stderr)
	if err != nil {
		return err
	}
	defer cleanup()

	var state, showErr bytes.Buffer
	show := d.tool(context.Background(), s.Dir, localEnv(d.environ, s.Profile), stepCIStateJSON)
	show.Stdout, show.Stderr = &state, &showErr
	code, err := toolrun.Exec(show)
	if err != nil || code != 0 {
		return xerrors.Wrapf(errCIAppliedRun, "terraform show -json の終了コード %d", code)
	}
	if err := os.WriteFile(filepath.Join(work, appliedStateFile), state.Bytes(), 0o600); err != nil {
		return xerrors.Wrap(errCIAppliedRun, err.Error())
	}
	if err := copyFile(decl, filepath.Join(work, "decl.json")); err != nil {
		return xerrors.Wrap(errCIAppliedRun, err.Error())
	}

	var out, errOut bytes.Buffer
	cmd := d.tool(context.Background(), work, localEnv(d.environ, s.Profile), stepCIAppliedPermissions, s.Project, s.Region)
	cmd.Stdout, cmd.Stderr = &out, &errOut
	code, err = toolrun.Exec(cmd)
	if _, werr := io.WriteString(stdout, maskDigits(out.String())); werr != nil {
		return werr
	}
	if _, werr := io.WriteString(d.stderr, maskDigits(errOut.String())); werr != nil {
		return werr
	}
	if err != nil {
		return errors.Join(errCIAppliedRun, xerrors.Wrap(err, "bootstrap-check"))
	}
	switch code {
	case 0:
		return nil
	case 1:
		return errCIApplied
	default:
		return xerrors.Wrapf(errCIAppliedRun, "bootstrap-check の終了コード %d", code)
	}
}

// appliedCommand は、bootstrap-check の applied-permissions を起動するコマンドです。bootstrap-check は make が build した
// root の tmp/bin の下のもの。operand は project と region で、option の値として `-<名前>=<値>` の1つの引数にする。
// 組み立てられなければ、起動せずに道具を起動できないとするコマンドを返す。
func appliedCommand(ctx context.Context, root string, operands []string) *exec.Cmd {
	bin, err := filepath.Abs(filepath.Join(root, bootstrapCheckBin))
	if err == nil && len(operands) != 2 {
		err = xerrors.Wrapf(errUsage, "bootstrap-check の operand は project と region の2つです（%d 個）", len(operands))
	}
	if err != nil {
		return errorCommand(ctx, err)
	}

	return exec.CommandContext(ctx, bin, "applied-permissions", "-state", appliedStateFile, "-decl", "decl.json", "-project="+operands[0], "-region="+operands[1]) //nolint:gosec // G204: 道具は root の tmp/bin の bootstrap-check、option はリテラルで、値は option の値にだけ置く。実行先・サブコマンド・option 名を入力から選ぶようになれば撤回する
}
