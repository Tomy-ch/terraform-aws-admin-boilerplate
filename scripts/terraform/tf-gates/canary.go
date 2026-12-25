package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"scripts/lib/atomicwrite"
	"scripts/lib/workdir"
	"scripts/lib/xerrors"
)

// canaryRole は、AWS Provider が非推奨とする引数を足す前の、canary の構成です。
const canaryRole = "resource \"aws_iam_role\" \"this\" {\n  name               = \"canary\"\n  assume_role_policy = \"{}\"\n%s}\n"

// canaryDeprecated は、canary が書く非推奨の引数と、その警告の位置です。
const (
	canaryDeprecated = "  managed_policy_arns = []\n"
	canaryWarning    = `usecases/x/reference/main.tf:4:25: [warning] Argument is deprecated（resource "aws_iam_role" "this"）`
)

// runValidateCanary は、実物の terraform と AWS Provider で validate と判定の全体を走らせ、非推奨の引数で落ち、
// 宣言に当たる警告と非推奨の無い構成で通ることを確かめます（ADR-0501 決定13）。Provider の版は -reference の
// lock に揃えます。抑止の宣言の detail は、canary の出力から取ります（版で文言が変わるため）。[errTool] の
// ときは、ケースの判定に畳まず [errTool] を返し、それまでに落ちたケースは文面にだけ添えます。root はリポジトリ直下です。
func runValidateCanary(args []string, w io.Writer, tool toolFunc, root string) error {
	opts, err := parseValidateCanary(args, w, root)
	if err != nil {
		return err
	}

	r := &canaryRun{w: w}
	clean, err := canaryCase(opts.workDir, "clean", opts.reference, "")
	if err != nil {
		return err
	}
	out, err := validateFixture(clean, opts.data, opts.empty, tool)
	if xerrors.Is(err, errTool) {
		return r.aborted("clean", err)
	}
	r.check("clean", err == nil && strings.Contains(out, "1 ディレクトリを validate し"), out)

	deprecated, err := canaryCase(opts.workDir, "deprecated", opts.reference, canaryDeprecated)
	if err != nil {
		return err
	}
	out, err = validateFixture(deprecated, opts.data, opts.empty, tool)
	if xerrors.Is(err, errTool) {
		return r.aborted("deprecated", err)
	}
	r.check("deprecated", xerrors.Is(err, errFailed) && strings.Contains(out, canaryWarning), out)

	if err := r.ignoredCase(opts, deprecated, tool); err != nil {
		return err
	}

	if len(r.failed) > 0 {
		return xerrors.Wrapf(errCanary, "tf-validate の canary が期待どおりでなかったケース: %s", strings.Join(r.failed, " "))
	}
	fmt.Fprintln(w, "✅ tf-validate は AWS Provider の非推奨の引数で落ち、宣言に当たる警告と非推奨の無い構成で通る")

	return nil
}

// canaryRun は、canary のケースの判定を w へ書きながら、期待どおりでなかったケースの名前を failed に順に集めます。
type canaryRun struct {
	w      io.Writer
	failed []string
}

// check は、ok でなければケース name を failed に足し、その出力 out を w へ書きます。
func (r *canaryRun) check(name string, ok bool, out string) {
	if !ok {
		r.failed = append(r.failed, name)
		fmt.Fprintf(r.w, "--- canary %s の出力:\n%s\n", name, out)
	}
}

// aborted は、ケース name で道具の誤り err が出たときに返す誤りです。それまでに落ちたケースがあれば、文面にだけ添えます。
func (r *canaryRun) aborted(name string, err error) error {
	if len(r.failed) == 0 {
		return err
	}

	return xerrors.Wrapf(err, "canary %s で打ち切りました（それまでに落ちたケース: %s）", name, strings.Join(r.failed, " "))
}

// ignoredCase は、deprecated のケースの警告の detail から抑止の宣言を書き、それを当てた validate が通るかを判定します。
// detail を取れなければケース detail を落とします。[errTool] は aborted の形で、宣言を書けなければその誤りを返します。
func (r *canaryRun) ignoredCase(opts canaryOptions, deprecated string, tool toolFunc) error {
	detail, err := onlyWarningDetail(filepath.Join(deprecated, "tmp", "tf-validate", "1.json"))
	if err != nil {
		r.check("detail", false, err.Error())

		return nil
	}
	ignore := filepath.Join(opts.workDir, "ignore-aws.yaml")
	if err := writeIgnore(ignore, detail); err != nil {
		return err
	}
	out, err := validateFixture(deprecated, opts.data, ignore, tool)
	if xerrors.Is(err, errTool) {
		return r.aborted("ignored", err)
	}
	r.check("ignored", err == nil && strings.Contains(out, "抑止 1 件"), out)

	return nil
}

// canaryOptions は、canary の引数を解いた値と、作り直した -work の下に置いた空の抑止の宣言です。
type canaryOptions struct {
	data, reference, workDir, empty string
}

// parseValidateCanary は canary の引数を解き、-work を作り直して空の抑止の宣言を置きます。引数の誤りと
// -work の不正は [errUsage] です。root はリポジトリ直下です。
func parseValidateCanary(args []string, w io.Writer, root string) (canaryOptions, error) {
	fset := flag.NewFlagSet("tf-gates validate の canary", flag.ContinueOnError)
	fset.SetOutput(w)
	data := fset.String("data", "", "TF_DATA_DIR を置くディレクトリ（絶対パス）")
	work := fset.String("work", "", "fixture を建てるディレクトリ（中身は毎回作り直す）")
	reference := fset.String("reference", "", "versions.tf と .terraform.lock.hcl を写す reference の root")
	if err := fset.Parse(args); err != nil {
		return canaryOptions{}, xerrors.Wrapf(errUsage, "%v", err)
	}
	if *data == "" || *work == "" || *reference == "" || fset.NArg() > 0 || !filepath.IsAbs(*data) {
		return canaryOptions{}, xerrors.Wrap(errUsage, "canary -data <絶対パス> -work <tmp/ の下の相対パス> -reference <dir>")
	}
	workDir, err := workdir.Recreate(root, *work)
	if xerrors.Is(err, workdir.ErrInvalid) {
		return canaryOptions{}, xerrors.Wrapf(errUsage, "-work %v", err)
	}
	if err != nil {
		return canaryOptions{}, xerrors.Wrapf(err, "-work の作り直し")
	}
	empty := filepath.Join(workDir, "ignore-empty.yaml")
	if err := writeText(empty, "warnings: []\n"); err != nil {
		return canaryOptions{}, err
	}

	return canaryOptions{data: *data, reference: *reference, workDir: workDir, empty: empty}, nil
}

func validateCanary(root string) canaryFunc {
	return func(args []string, w io.Writer, tool toolFunc) error { return runValidateCanary(args, w, tool, root) }
}

// canaryCase は、<work>/<name> に reference の版を写した root を建て、その基点を返します。
func canaryCase(work, name, reference, extra string) (string, error) {
	base := filepath.Join(work, name)
	root := filepath.Join(base, "usecases", "x", "reference")
	if err := os.MkdirAll(root, 0o750); err != nil {
		return "", xerrors.Wrapf(err, "%s の作成", root)
	}
	for _, f := range []string{"versions.tf", ".terraform.lock.hcl"} {
		raw, err := os.ReadFile(filepath.Clean(filepath.Join(reference, f)))
		if err != nil {
			return "", xerrors.Wrapf(err, "%s の読み取り", filepath.Join(reference, f))
		}
		if err := writeText(filepath.Join(root, f), string(raw)); err != nil {
			return "", err
		}
	}
	if err := writeText(filepath.Join(root, "main.tf"), fmt.Sprintf(canaryRole, extra)); err != nil {
		return "", err
	}

	return base, nil
}

// validateFixture は、base の init・validate・判定を、検査と同じ関数で走らせ、判定の出力を返します。
func validateFixture(base, data, ignore string, tool toolFunc) (string, error) {
	var out bytes.Buffer
	targets, err := requireDirs(scan{base: base, roots: []string{"usecases"}, log: &out})
	if err != nil {
		return "", err
	}
	if err := initTargets(data, targets, &out, tool, nil); err != nil {
		return out.String(), err
	}
	results := filepath.Join(base, "tmp", "tf-validate")
	if err := validateTargets(data, results, targets, 1, tool); err != nil {
		return out.String(), err
	}
	err = runResult([]string{"-base", base, "-manifest", filepath.Join(results, "manifest.tsv"), "-ignore", ignore}, &out)

	return out.String(), err
}

// onlyWarningDetail は、validate の出力の警告がちょうど1件なら、その detail を返します。
func onlyWarningDetail(p string) (string, error) {
	raw, err := os.ReadFile(filepath.Clean(p))
	if err != nil {
		return "", xerrors.Wrapf(errCanary, "%s を読めません: %v", p, err)
	}
	var out struct {
		Diagnostics []diagnostic `json:"diagnostics"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", xerrors.Wrapf(errCanary, "%s を読めません: %v", p, err)
	}
	var details []string
	for _, d := range out.Diagnostics {
		if d.Severity == "warning" {
			details = append(details, d.Detail)
		}
	}
	if len(details) != 1 {
		return "", xerrors.Wrapf(errCanary, "%s の警告が %d 件です（1件を期待）", p, len(details))
	}

	return details[0], nil
}

// writeIgnore は、canary の警告1件に当たる抑止の宣言を書きます。
func writeIgnore(p, detail string) error {
	raw, err := yaml.Marshal(ignoreFile{Warnings: &[]ignoreEntry{{
		Summary: "Argument is deprecated", Path: "usecases/x/reference/main.tf", Block: `resource "aws_iam_role" "this"`,
		Detail: detail, Occurrences: 1, Reason: "canary", Withdrawal: "canary",
	}}})
	if err != nil {
		return xerrors.Wrap(err, "抑止の宣言の組み立て")
	}

	return writeText(p, string(raw))
}

func writeText(p, body string) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return xerrors.Wrapf(err, "%s の作成", filepath.Dir(p))
	}
	if err := atomicwrite.Apply(map[string]string{p: body}, 0o600); err != nil {
		return xerrors.Wrapf(err, "%s の書き込み", p)
	}

	return nil
}
