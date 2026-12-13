package main

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/gitenv"
	"terraform-aws-boilerplate/scripts/lib/toolrun"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// ci-live-permissions は、管理アカウントへの昇格の plan で、直列化の promotion-lock が名指した先行する apply の版の木を
// 取り出し、その木の identity root を plan の role で plan して、その木の評価器で表の全行を CI の role の実際の本文に
// 当てる段（deployment-identity/ADR-0201 決定26 の5・6）。昇格かどうかは Pull Request の base（ci-prepare の
// -pr-base-ref）がその env のデプロイブランチかで決める。通常の昇格でこの段が通ったときだけ、権限の段は本文の決まらない policy の延期を許す。

const (
	stageLivePermissions = "live-permissions"

	// stepGitArchive は、FETCH_HEAD の木の tar を stdout へ書く。引数は固定。
	stepGitArchive = "git-archive-fetch-head"
	// stepLiveGoBuild は、取り出した木（作業ディレクトリの tree）の scripts で bootstrap-check を build し、作業ディレクトリの
	// liveBin へ書く。引数は固定。
	stepLiveGoBuild = "ci-live-go-build"
	// stepCILivePermissions は、版の木から build した bootstrap-check の live-permissions。operand は project・region・
	// run の ID・試行・版。
	stepCILivePermissions = "bootstrap-check-live-permissions"
	// stepCILiveDrift は、Pull Request の木の bootstrap-check の live-drift。operand は project と region。
	stepCILiveDrift = "bootstrap-check-live-drift"
	// stepCILiveLegacy は、導入前の版の木から build した bootstrap-check の plan-permissions。operand は project と region。
	stepCILiveLegacy = "bootstrap-check-live-legacy"

	// liveBin は、版の木から build した bootstrap-check の、作業ディレクトリの中の名前。
	liveBin = "bootstrap-check"
	// liveDecl は、作業ディレクトリから見た、版の木の宣言。
	liveDecl = "tree/conftest/plan/decl.json"

	// permissionsAllowDeferral は、権限の段の bootstrap-check に -allow-deferral を渡す operand。
	permissionsAllowDeferral = "allow-deferral"

	lockModeNormal   = "normal"
	lockModeRecovery = "recovery"
)

var (
	errCILive    = xerrors.New("❌ 先行する apply の版の表を、CI の role の実際の本文で評価すると期待と違います（理由は上の行）")
	errCILiveRun = xerrors.New("❌ 先行する apply の版の表を、CI の role の実際の本文で評価できません（理由は上の行）")
	errLockInput = xerrors.New("❌ promotion-lock の値が無いか、形が崩れているか、Pull Request の base と合いません")
	errRoute     = xerrors.New("❌ Pull Request の base から、管理アカウントへの昇格かを決められません")
)

var (
	lockRunPattern = regexp.MustCompile(`^[1-9][0-9]{0,19}$`)
	lockSHAPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// lockValues は、直列化の promotion-lock の出力（make の CI_LOCK_*）と、Pull Request の base の SHA。
type lockValues struct {
	RunID      string `json:"run_id"`
	RunAttempt string `json:"run_attempt"`
	HeadSHA    string `json:"head_sha"`
	Mode       string `json:"mode"`
	PRBaseSHA  string `json:"pr_base_sha"`
}

// present は、どれか1つでも値があること。
func (l lockValues) present() bool {
	return l != lockValues{}
}

// validate は、値の形と、版が Pull Request の base と同じことを確かめる。
func (l lockValues) validate() error {
	switch {
	case !lockRunPattern.MatchString(l.RunID) || !lockRunPattern.MatchString(l.RunAttempt):
		return xerrors.Wrap(errLockInput, "run の ID と試行は正の整数")
	case !lockSHAPattern.MatchString(l.HeadSHA) || !lockSHAPattern.MatchString(l.PRBaseSHA):
		return xerrors.Wrap(errLockInput, "版と Pull Request の base は40桁の16進")
	case l.HeadSHA != l.PRBaseSHA:
		return xerrors.Wrap(errLockInput, "promotion-lock の版が Pull Request の base と違う")
	case l.Mode != lockModeNormal && l.Mode != lockModeRecovery:
		return xerrors.Wrapf(errLockInput, "mode %q（normal か recovery）", l.Mode)
	}

	return nil
}

// lockFlags は、ci-prepare の promotion-lock の値の flag。
func lockFlags(fs *flag.FlagSet, l *lockValues) {
	fs.StringVar(&l.RunID, "lock-run-id", "", "")
	fs.StringVar(&l.RunAttempt, "lock-run-attempt", "", "")
	fs.StringVar(&l.HeadSHA, "lock-head-sha", "", "")
	fs.StringVar(&l.Mode, "lock-mode", "", "")
	fs.StringVar(&l.PRBaseSHA, "pr-base-sha", "", "")
}

// promotionRoute は、Pull Request の base の名前が昇格の宛先（デプロイブランチ）と同じかで、管理アカウントへの昇格かを決める。base が空なら
// 決めない（値の受け渡し漏れを、昇格でないものとして扱わない）。昇格なら有効な promotion-lock を要り、昇格でなければ
// promotion-lock の値を受け取らない。
func promotionRoute(baseRef, promotionRef string, lock lockValues) (bool, error) {
	if baseRef == "" {
		return false, xerrors.Wrap(errRoute, "Pull Request の base（-pr-base-ref）が空")
	}
	if baseRef != promotionRef {
		if lock.present() {
			return false, xerrors.Wrapf(errRoute, "昇格でない Pull Request（base %s）に promotion-lock の値がある", baseRef)
		}

		return false, nil
	}

	return true, lock.validate()
}

// deferralAllowed は、権限の段に延期を許すこと。通常の昇格で、先行する apply の版の評価が通ったときだけ。
func deferralAllowed(s ciState) bool {
	return s.Promotion && slices.Contains(s.Done, stageLivePermissions) && s.Lock.Mode == lockModeNormal
}

// ciLivePermissionsStep は ci-live-permissions です。昇格の plan でなければ何もしません。前の段が終わっていなければ
// 何もしません。判定の失敗（期待と違う）と、評価できない失敗を分けて段の失敗に残します。
func ciLivePermissionsStep(args []string, d deps, stdout io.Writer) (string, error) {
	var work string
	statePath, err := ciStepArgs("ci-live-permissions", args, d, func(fs *flag.FlagSet) {
		fs.StringVar(&work, "work", "", "")
	})
	if err != nil {
		return "", err
	}
	if work == "" {
		return "", xerrors.Wrap(errUsage, "ci-live-permissions は -work が要ります")
	}
	s, err := loadCIState(statePath)
	if err != nil {
		return "", err
	}
	if !s.Promotion {
		return "管理アカウントへの昇格の plan ではないので、先行する apply の版の表を評価しません", nil
	}
	if s.Stage != "" || !slices.Contains(s.Done, stagePolicy) {
		return "前の段が終わっていないので、先行する apply の版の表を評価しません", nil
	}
	if err := ciRunLive(s, d, stdout, work); err != nil {
		s.fail(stageLivePermissions)
		s.Established = isVerdict(err)
		if serr := s.save(statePath); serr != nil {
			return "", errors.Join(err, serr)
		}

		return "", err
	}
	s.done(stageLivePermissions)
	if s.Lock.Mode == lockModeRecovery {
		return "✅ 回復の昇格として、promotion-lock の対象・版・base を確かめました（先行する版の評価は免除）", s.save(statePath)
	}

	return "✅ 先行する apply の版の表が、CI の role の実際の本文で期待どおりでした", s.save(statePath)
}

// ciRunLive は、promotion-lock の値を確かめて報告し、通常の昇格なら版の木を取り出して評価します。回復の昇格は、所有者の
// 1回限りの解除で先行する版の評価を免除するので、値の確かめと報告で終わる（候補の延期は deferralAllowed が許さない）。
func ciRunLive(s ciState, d deps, stdout io.Writer, parent string) error {
	if err := s.Lock.validate(); err != nil {
		return err
	}
	if !tokenPattern.MatchString(s.Project) {
		return xerrors.Wrapf(errToken, "project %q", s.Project)
	}
	if !regionPattern.MatchString(s.Region) {
		return xerrors.Wrap(errRegionMalformed, s.Region)
	}
	if _, err := fmt.Fprintf(stdout, "# 管理アカウントへの昇格（mode %s）。先行する apply: run %s の試行 %s（版 %s）\n", s.Lock.Mode, s.Lock.RunID, s.Lock.RunAttempt, s.Lock.HeadSHA); err != nil {
		return err
	}
	if s.Lock.Mode == lockModeRecovery {
		_, err := fmt.Fprintln(stdout, "# 所有者の1回限りの回復の解除を使う。先行する版の評価を免除し、この候補には延期を許さない")

		return err
	}
	work, cleanup, err := ciWorkUnder(d.root, parent, "live-", d.stderr)
	if err != nil {
		return err
	}
	defer cleanup()
	// 版の木の root で起動する terraform と、作業ディレクトリの固定名を起動する段に、同じ置き場を渡す。
	if work, err = filepath.Abs(work); err != nil {
		return xerrors.Wrap(errCILiveRun, err.Error())
	}

	tree := filepath.Join(work, "tree")
	if err := fetchTree(d, s.Lock.HeadSHA, tree); err != nil {
		return err
	}
	rel, err := filepath.Rel(d.root, s.Dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return xerrors.Wrapf(errCILiveRun, "root のディレクトリ %s がリポジトリの外", s.Dir)
	}
	if err := livePlan(s, d, filepath.Join(tree, rel), work, filepath.Join(work, "live.json")); err != nil {
		return err
	}
	// 版の木の go.mod で build する（外の Go workspace の置き換えを受けない）。
	if err := runQuiet(d, filepath.Join(tree, "scripts"), append(slices.Clone(d.environ), "GOWORK=off"), stepLiveGoBuild); err != nil {
		return errors.Join(errCILiveRun, xerrors.Wrap(err, "版の木の評価器を build できない"))
	}
	_, err = os.Stat(filepath.Join(tree, "scripts", "bootstrap-check", "live.go"))
	switch {
	case err == nil:
		out, err := liveVerdict(runLiveTool(s, d, stdout, work, stepCILivePermissions, s.Project, s.Region, s.Lock.RunID, s.Lock.RunAttempt, s.Lock.HeadSHA))
		if err != nil {
			return err
		}

		return evaluatedAll(out)
	case errors.Is(err, os.ErrNotExist):
		return runLegacy(s, d, stdout, work)
	default:
		return xerrors.Wrapf(errCILiveRun, "版の木の評価器の有無を決められない: %v", err)
	}
}

// runLegacy は、評価器（live.go）を持たない版の木を評価します。構造の宣言（policy_structures）も無ければ導入前の版とし、
// Pull Request の木の評価器で版の plan に CI の policy と付与の変更が無いことを先に確かめてから、その版自身の
// plan-permissions を refresh した版の plan に当てる。SKIP の行は、行の評価を省いたとして通さない。
func runLegacy(s ciState, d deps, stdout io.Writer, work string) error {
	declared, err := structureDeclared(work)
	if err != nil {
		return err
	}
	if declared {
		return xerrors.Wrap(errCILiveRun, "版の木に評価器（live-permissions）が無いのに、構造の宣言（policy_structures）が在る")
	}
	if _, err := fmt.Fprintln(stdout, "# 導入前の版: 版の木に評価器も構造の宣言も無いので、その版の plan-permissions を refresh した版の plan に当てる"); err != nil {
		return err
	}
	if _, err := liveVerdict(runLiveTool(s, d, stdout, work, stepCILiveDrift, s.Project, s.Region)); err != nil {
		return err
	}
	out, err := liveVerdict(runLiveTool(s, d, stdout, work, stepCILiveLegacy, s.Project, s.Region))
	if err != nil {
		return err
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "SKIP") {
			return xerrors.Wrap(errCILiveRun, "導入前の版の評価が行を確かめずに残した（SKIP の行）")
		}
	}

	return evaluatedAll(out)
}

// resultLine は、bootstrap-check の表の評価の結果の行（plan-permissions と live-permissions に共通）。評価器は区分と
// NG の行の後に、この行を最後に1回だけ出す。
var resultLine = regexp.MustCompile(`^# 結果: ([1-9][0-9]*) 件のうち NG 0 件$`)

// evaluatedAll は、評価器の出力の最後の行が、1件以上を評価して NG が0件の結果の行で、NG と SKIP の行が無いこと。
// 終了コード 0 でも、結果の行が無い（空の出力、0件）か、結果の行と矛盾する行があれば、全行を評価して通ったとは
// 言えないので評価できないとする。
func evaluatedAll(out string) error {
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	for _, l := range lines {
		if strings.HasPrefix(l, "NG  ") || strings.HasPrefix(l, "SKIP") {
			return xerrors.Wrapf(errCILiveRun, "版の評価器が終了コード 0 で、通らない行を出した: %s", l)
		}
	}
	earlier := slices.ContainsFunc(lines[:len(lines)-1], func(l string) bool { return strings.HasPrefix(l, "# 結果:") })
	if !resultLine.MatchString(lines[len(lines)-1]) || earlier {
		return xerrors.Wrap(errCILiveRun, "版の評価器の出力の最後に、1件以上を評価して NG が0件の結果の行が1つだけある形ではない")
	}

	return nil
}

// structureDeclared は、作業ディレクトリ work の版の木の宣言（liveDecl）に policy_plan.deployment_identity.policy_structures
// が在ること。読むのは work を根とする os.Root を通し、外へ出ない。読めなければ評価できない。
func structureDeclared(work string) (bool, error) {
	root, err := os.OpenRoot(work)
	if err != nil {
		return false, xerrors.Wrapf(errCILiveRun, "作業ディレクトリを開けない: %v", err)
	}
	defer func() { _ = root.Close() }()
	raw, err := root.ReadFile(filepath.FromSlash(liveDecl))
	if err != nil {
		return false, xerrors.Wrapf(errCILiveRun, "版の木の宣言を読めない: %v", err)
	}
	var decl struct {
		PolicyPlan struct {
			DeploymentIdentity map[string]json.RawMessage `json:"deployment_identity"`
		} `json:"policy_plan"`
	}
	if err := json.Unmarshal(raw, &decl); err != nil {
		return false, xerrors.Wrapf(errCILiveRun, "版の木の宣言が JSON ではない: %v", err)
	}
	_, ok := decl.PolicyPlan.DeploymentIdentity["policy_structures"]

	return ok, nil
}

// runLiveTool は、作業ディレクトリで bootstrap-check の段を1回起動し、伏せた出力を書いて、終了コードと stdout を返します。
func runLiveTool(s ciState, d deps, stdout io.Writer, work, step string, operands ...string) (int, string, error) {
	var out, errOut bytes.Buffer
	cmd := d.tool(context.Background(), work, localEnv(d.environ, s.Profile), step, operands...)
	cmd.Stdout, cmd.Stderr = &out, &errOut
	code, err := toolrun.Exec(cmd)
	if _, werr := io.WriteString(stdout, maskDigits(out.String())); werr != nil {
		return 0, "", werr
	}
	if _, werr := io.WriteString(d.stderr, maskDigits(errOut.String())); werr != nil {
		return 0, "", werr
	}
	if err != nil {
		return 0, "", errors.Join(errCILiveRun, xerrors.Wrap(err, step))
	}

	return code, out.String(), nil
}

// liveVerdict は、bootstrap-check の終了コードを段の結果にします。1 は判定（期待と違う）、0 と 1 のほかは評価できない。
func liveVerdict(code int, out string, err error) (string, error) {
	if err != nil {
		return "", err
	}
	switch code {
	case 0:
		return out, nil
	case 1:
		return "", errCILive
	default:
		return "", xerrors.Wrapf(errCILiveRun, "bootstrap-check の終了コード %d", code)
	}
}

// fetchTree は、版を浅く fetch し、FETCH_HEAD が版であることを確かめてから、その木を dir へ取り出します。
func fetchTree(d deps, sha, dir string) error {
	env, err := gitenv.Env(d.environ)
	if err != nil {
		return xerrors.Wrap(errCILiveRun, err.Error())
	}
	if _, err := liveGit(d, env, stepGitFetch, sha+"\n"); err != nil {
		return err
	}
	head, err := liveGit(d, env, stepGitRevParse, "")
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(head)) != sha {
		return xerrors.Wrap(errCILiveRun, "fetch した commit が promotion-lock の版と違う")
	}
	archive, err := liveGit(d, env, stepGitArchive, "")
	if err != nil {
		return err
	}

	return untar(archive, dir)
}

// liveGit は git の段を起動して stdout を返します（gitStep と同じく、可変の値は stdin で渡す）。
func liveGit(d deps, env []string, step, stdin string) ([]byte, error) {
	var out bytes.Buffer
	cmd := d.tool(context.Background(), d.root, env, step)
	cmd.Stdin = strings.NewReader(stdin)
	cmd.Stdout, cmd.Stderr = &out, d.stderr
	code, err := toolrun.Exec(cmd)
	if err != nil {
		return nil, errors.Join(errCILiveRun, xerrors.Wrap(err, step))
	}
	if code != 0 {
		return nil, xerrors.Wrapf(errCILiveRun, "%s: exit status %d", step, code)
	}

	return out.Bytes(), nil
}

// untar は、git archive の tar を dir へ展開します。通常のファイルとディレクトリだけを置き、dir の外を指す名前と
// ほかの種類（symlink を含む）は落とします。書き込みは dir を根とする os.Root を通し、外へ出さない。
func untar(data []byte, dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return xerrors.Wrap(errCILiveRun, err.Error())
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return xerrors.Wrap(errCILiveRun, err.Error())
	}
	defer func() { _ = root.Close() }()

	tr := tar.NewReader(bytes.NewReader(data))
	files := 0
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return xerrors.Wrapf(errCILiveRun, "版の木の tar を読めない: %v", err)
		}
		if h.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		name := filepath.Clean(filepath.FromSlash(h.Name))
		if filepath.IsAbs(name) || name == ".." || strings.HasPrefix(name, ".."+string(filepath.Separator)) {
			return xerrors.Wrapf(errCILiveRun, "版の木の tar に外を指す名前 %q", h.Name)
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := mkdirAllIn(root, name); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := mkdirAllIn(root, filepath.Dir(name)); err != nil {
				return err
			}
			if err := writeEntry(root, name, tr, h.FileInfo().Mode().Perm()); err != nil {
				return err
			}
			files++
		default:
			return xerrors.Wrapf(errCILiveRun, "版の木の tar に通常のファイルでない %q", h.Name)
		}
	}
	if files == 0 {
		return xerrors.Wrap(errCILiveRun, "版の木の tar にファイルが無い")
	}

	return nil
}

// mkdirAllIn は、root の下に name のディレクトリを、親から順に作ります。
func mkdirAllIn(root *os.Root, name string) error {
	if name == "." {
		return nil
	}
	cur := ""
	for _, part := range strings.Split(name, string(filepath.Separator)) {
		cur = filepath.Join(cur, part)
		if err := root.Mkdir(cur, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return xerrors.Wrap(errCILiveRun, err.Error())
		}
	}

	return nil
}

// writeEntry は、root の下の name に r の中身を書きます。同じ名前を2度書かず、group と other の権限を落とす。
func writeEntry(root *os.Root, name string, r io.Reader, perm os.FileMode) error {
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm&0o700|0o600)
	if err != nil {
		return xerrors.Wrap(errCILiveRun, err.Error())
	}
	if _, err := io.Copy(f, r); err != nil {
		_ = f.Close()

		return xerrors.Wrap(errCILiveRun, err.Error())
	}

	return xerrors.Wrap(f.Close(), "close")
}

// livePlan は、版の木の root を、入口と同じ backend と plan の role で init し、lock を取らずに plan して、JSON を書きます。
// plan が失敗するか、JSON を書けなければ評価できない。
func livePlan(s ciState, d deps, dir, work, planJSON string) error {
	tfplan := filepath.Join(work, "live.tfplan")
	if err := runQuiet(d, dir, localEnv(d.environ, s.Profile, "TF_CLI_ARGS_init="+strings.Join(s.InitArgs, " ")), stepCIInit); err != nil {
		return errors.Join(errCILiveRun, err)
	}
	cmd := d.tool(context.Background(), dir, localEnv(d.environ, s.Profile, "TF_CLI_ARGS_plan=-out="+tfplan), stepCIPlanNoLock)
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	code, err := toolrun.Exec(cmd)
	if err != nil {
		return errors.Join(errCILiveRun, xerrors.Wrap(err, "plan"))
	}
	if code != 0 && code != 2 {
		return xerrors.Wrapf(errCILiveRun, "版の木の plan の終了コード %d", code)
	}
	var show bytes.Buffer
	cmd = d.tool(context.Background(), dir, localEnv(d.environ, s.Profile, "TF_CLI_ARGS_show=-json "+tfplan), stepCIShow)
	cmd.Stdout, cmd.Stderr = &show, io.Discard
	if code, err := toolrun.Exec(cmd); err != nil || code != 0 {
		return xerrors.Wrapf(errCILiveRun, "版の木の plan を JSON にできない（終了コード %d）", code)
	}

	return xerrors.Wrap(os.WriteFile(planJSON, show.Bytes(), 0o600), "版の木の plan の JSON")
}

// runQuiet は、出力を捨てて段を起動し、0 でなければ失敗にします（plan の値を出さない）。
func runQuiet(d deps, dir string, env []string, step string) error {
	cmd := d.tool(context.Background(), dir, env, step)
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	code, err := toolrun.Exec(cmd)
	if err != nil {
		return xerrors.Wrap(err, step)
	}
	if code != 0 {
		return xerrors.Newf("%s の終了コード %d", step, code)
	}

	return nil
}

// liveToolCommand は、作業ディレクトリ dir（絶対パス）の liveBin を起動するコマンドです。liveBin は ciRunLive が、
// promotion-lock の版の木から build したもの。step は stepCILivePermissions か stepCILiveLegacy で、option はリテラル、
// 値は形を確かめた値を `-<名前>=<値>` の1つの引数にして option の値にだけ置く。組み立てられなければ、起動せずに道具を
// 起動できないとするコマンドを返す。
func liveToolCommand(ctx context.Context, dir, step string, operands []string) *exec.Cmd {
	if !filepath.IsAbs(dir) {
		return errorCommand(ctx, xerrors.Newf("%s の作業ディレクトリ %q が絶対パスではない", step, dir))
	}
	bin := filepath.Join(dir, liveBin)
	switch step {
	case stepCILivePermissions:
		var v [5]string
		if len(operands) != len(v) {
			break
		}
		copy(v[:], operands)

		return exec.CommandContext(ctx, bin, "live-permissions", "-plan", "live.json", "-detail", permissionsDetail, //nolint:gosec // G204: 道具は作業ディレクトリの固定名の bootstrap-check、option はリテラルで、値は option の値にだけ置く。実行先・サブコマンド・option 名を入力から選ぶようになれば撤回する
			"-project="+v[0], "-region="+v[1], "-run-id="+v[2], "-run-attempt="+v[3], "-head-sha="+v[4])
	case stepCILiveLegacy:
		var v [2]string
		if len(operands) != len(v) {
			break
		}
		copy(v[:], operands)

		return exec.CommandContext(ctx, bin, "plan-permissions", "-plan", "live.json", "-decl", liveDecl, "-detail", permissionsDetail, //nolint:gosec // G204: 道具は作業ディレクトリの固定名の bootstrap-check、option はリテラルで、値は option の値にだけ置く。実行先・サブコマンド・option 名を入力から選ぶようになれば撤回する
			"-project="+v[0], "-region="+v[1])
	}

	return errorCommand(ctx, xerrors.Newf("%s の operand の数が違うか、知らない段（%d 個）", step, len(operands)))
}

// liveDriftCommand は、Pull Request の木の bootstrap-check（root の tmp/bin の下）の live-drift を起動するコマンドです。
// operand は project と region で、option の値にだけ置く。
func liveDriftCommand(ctx context.Context, root string, operands []string) *exec.Cmd {
	bin, err := filepath.Abs(filepath.Join(root, bootstrapCheckBin))
	if err == nil && len(operands) != 2 {
		err = xerrors.Newf("live-drift の operand は project と region の2つです（%d 個）", len(operands))
	}
	if err != nil {
		return errorCommand(ctx, err)
	}

	return exec.CommandContext(ctx, bin, "live-drift", "-plan", "live.json", "-project="+operands[0], "-region="+operands[1]) //nolint:gosec // G204: 道具は root の tmp/bin の bootstrap-check、option はリテラルで、値は option の値にだけ置く。実行先・サブコマンド・option 名を入力から選ぶようになれば撤回する
}

// errorCommand は、起動せずに道具を起動できない（toolrun.ErrTool）とするコマンドです。
func errorCommand(ctx context.Context, err error) *exec.Cmd {
	cmd := exec.CommandContext(ctx, bootstrapCheckBin)
	cmd.Err = err

	return cmd
}

// liveNote は、昇格の plan の権限の段に足す、延期の許可の行。
func liveNote(s ciState) string {
	if deferralAllowed(s) {
		return "通常の昇格で先行する apply の版の評価が通ったので、作る組織の資源の ARN の延期を許す"
	}

	return fmt.Sprintf("延期を許さない（昇格 %t、版の評価 %t、mode %q）", s.Promotion, slices.Contains(s.Done, stageLivePermissions), s.Lock.Mode)
}
