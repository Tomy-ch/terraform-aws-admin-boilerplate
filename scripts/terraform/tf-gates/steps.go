package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"scripts/lib/misetoml"
	"scripts/lib/tfexec"
	"scripts/lib/tflock"
	"scripts/lib/toolrun"
	"scripts/lib/unitresult"
	"scripts/lib/workdir"
	"scripts/lib/xerrors"
)

type toolFunc = toolrun.Func

const (
	stepFmt          = "fmt"
	stepFmtCheck     = "fmt-check"
	stepInitReadonly = "init-readonly"
	stepValidate     = "validate"
	stepTest         = "test"
	stepLintVersion  = "lint-version"
	stepLint         = "lint"
	// stepProvidersLock は、追加の引数を platform として受けます。
	stepProvidersLock = "providers-lock"
)

func command(ctx context.Context, dir string, env []string, step string, extra ...string) *exec.Cmd {
	var cmd *exec.Cmd
	switch step {
	case stepFmt:
		cmd = exec.CommandContext(ctx, "terraform", "fmt", "-recursive")
	case stepFmtCheck:
		cmd = exec.CommandContext(ctx, "terraform", "fmt", "-check", "-diff", "-recursive")
	case stepInitReadonly:
		// lock の更新は make tf-providers-lock だけが行う。
		cmd = exec.CommandContext(ctx, "terraform", "init", "-backend=false", "-input=false", "-lockfile=readonly")
	case stepValidate:
		cmd = exec.CommandContext(ctx, "terraform", "validate", "-json")
	case stepTest:
		cmd = exec.CommandContext(ctx, "terraform", "test")
	case stepProvidersLock:
		args := make([]string, 0, 2+len(extra))
		args = append(args, "providers", "lock")
		for _, p := range extra {
			args = append(args, "-platform="+p)
		}
		cmd = exec.CommandContext(ctx, "terraform", args...) //nolint:gosec // G204: platform は tflock.Platforms の閉じた表の値だけ。道具と option はリテラル。gosec が option の値を区別できるようになれば外す
	case stepLintVersion:
		cmd = exec.CommandContext(ctx, "tflint", "--version")
	default:
		cmd = exec.CommandContext(ctx, "tflint")
	}
	cmd.Dir = dir
	cmd.Env = env

	return cmd
}

// 検出を表す終了コードです。terraform fmt -check は差分があれば 3、構文の誤りなどの診断があれば 2、TFLint は指摘が
// あれば 2 で終わり、ほかの 0 以外（flag の誤りなど）は道具が検査を成り立たせられなかったことです。どちらも公式の文書は
// 値を持ちません。値がずれても 0 以外は通しません。
var (
	detectFmtCheck = []int{2, 3}
	detectLint     = []int{2}
)

// runEach は、targets のそれぞれで step を1つずつ起動します（[runEachN] の jobs が 1）。
func runEach(name string, targets []target, w io.Writer, detect []int, cmdOf func(target) *exec.Cmd) error {
	return runEachN(name, targets, w, detect, 1, cmdOf)
}

// runEachN は、targets のそれぞれで step を同時に jobs 本まで起動し、出力を対象ごとに受けて targets の順に w へ流し、
// 落ちたディレクトリを集めて失敗にします。detect が空なら 0 以外をすべて落ちたディレクトリとし、空でなければ detect
// の値だけを落ちたディレクトリ、ほかの 0 以外を [errToolFailed] とします。[errTool] と [errToolFailed] のときと、
// 出力を w へ流せないときは、新しい対象を起動せず、起動済みの終わりを待って返します。起動済みの対象の出力は、
// 打ち切った後も targets の順に流します。打ち切った対象より前に落ちたディレクトリは文面にだけ添えます。
func runEachN(name string, targets []target, w io.Writer, detect []int, jobs int, cmdOf func(target) *exec.Cmd) error {
	_, err := runEachStatus(name, targets, w, detect, jobs, cmdOf)

	return err
}

// runEachStatus は [runEachN] と同じく走らせ、targets の順に、対象ごとの結果も返します。走って 0 で終わった対象は
// Success、落ちたディレクトリとして数えた対象は Failure、起動しなかったか、打ち切りの原因になった対象は NotRun です。
func runEachStatus(name string, targets []target, w io.Writer, detect []int, jobs int, cmdOf func(target) *exec.Cmd) ([]unitresult.Status, error) {
	run := &eachRun{
		name: name, targets: targets, w: w, detect: detect,
		results:  make([]eachOutcome, len(targets)),
		statuses: make([]unitresult.Status, len(targets)),
	}
	for i := range run.statuses {
		run.statuses[i] = unitresult.NotRun
	}
	var mu sync.Mutex
	dispatched := forEachBounded(len(targets), jobs, func(i int, stop func()) {
		r := &run.results[i]
		cmd := cmdOf(targets[i])
		cmd.Stdout, cmd.Stderr = &r.out, &r.out
		code, err := toolrun.Exec(cmd)
		if err != nil || run.notDetected(code) {
			stop()
		}
		mu.Lock()
		defer mu.Unlock()
		r.done, r.code, r.err = true, code, err
		run.emit(stop)
	})

	return run.statuses, run.finish(dispatched)
}

// eachOutcome は、1つの対象を走らせた結果です。done は走り終えたかです。
type eachOutcome struct {
	done bool
	out  bytes.Buffer
	code int
	err  error
}

// eachRun は [runEachStatus] の1回の状態です。results 以降の欄は、並行に走る間は呼び出し側の排他を持って触ります。
type eachRun struct {
	name    string
	targets []target
	w       io.Writer
	detect  []int
	results []eachOutcome
	// statuses は targets の順の判定。打ち切り（起動の失敗・検出でない終了コード・出力の失敗）の対象と、その後の対象は、
	// 並行に走り終えていても NotRun のまま残す。
	statuses []unitresult.Status
	next     int
	failed   []string
	abortErr error
	writeErr error
}

// abort は、対象 t で打ち切ったことを err に添えます。それまでに落ちたディレクトリがあれば文面に並べます。
func (r *eachRun) abort(err error, t target) error {
	if len(r.failed) > 0 {
		return xerrors.Wrapf(err, "%s: %s で打ち切りました（それまでに落ちたディレクトリ: %s）", r.name, t.path, strings.Join(r.failed, " "))
	}

	return xerrors.Wrapf(err, "%s: %s で打ち切りました", r.name, t.path)
}

// notDetected は、code が 0 でなく、検出の終了コード（detect）を指定しているのにそのどれでもないかを返します。
func (r *eachRun) notDetected(code int) bool {
	return code != 0 && len(r.detect) > 0 && !slices.Contains(r.detect, code)
}

// put は b を w へ流します。最初に流せなかったときだけ、その誤りを writeErr に残して stop を呼びます。
func (r *eachRun) put(b []byte, t target, stop func()) {
	if _, err := r.w.Write(b); err != nil && r.writeErr == nil {
		r.writeErr = xerrors.Wrapf(errTool, "%s: %s の出力を流せません: %v", r.name, t.path, err)
		stop()
	}
}

// emit は、終わった対象を targets の順に流し、判定を statuses へ、落ちたディレクトリを failed へ書きます。
func (r *eachRun) emit(stop func()) {
	for r.next < len(r.results) && r.results[r.next].done {
		o, t := &r.results[r.next], r.targets[r.next]
		r.put(o.out.Bytes(), t, stop)
		o.out = bytes.Buffer{}
		ok := r.abortErr == nil && r.writeErr == nil
		switch {
		case r.abortErr != nil:
		case o.err != nil:
			r.abortErr = r.abort(o.err, t)
		case r.notDetected(o.code):
			r.abortErr = r.abort(xerrors.Wrapf(errToolFailed, "exit status %d", o.code), t)
		case o.code != 0:
			r.put(fmt.Appendf(nil, "%s: %s: exit status %d\n", r.name, t.path, o.code), t, stop)
			r.failed = append(r.failed, t.path)
			if ok && r.writeErr == nil {
				r.statuses[r.next] = unitresult.Failure
			}
		default:
			if ok {
				r.statuses[r.next] = unitresult.Success
			}
		}
		r.next++
	}
}

// finish は、dispatched 件を起動して全部を走り終えた後の結果を返します。打ち切りと出力の失敗、結果を受けていない
// 対象、落ちたディレクトリの順に見て、どれも無ければ nil です。
func (r *eachRun) finish(dispatched int) error {
	if r.abortErr != nil || r.writeErr != nil {
		return xerrors.Join(r.abortErr, r.writeErr)
	}
	if dispatched != len(r.targets) || r.next != len(r.targets) {
		return xerrors.Wrapf(errTool, "%s: %d 件のうち %d 件しか結果を受けていません", r.name, len(r.targets), r.next)
	}
	if len(r.failed) > 0 {
		if _, err := fmt.Fprintf(r.w, "❌ %s が落ちたディレクトリ: %s\n", r.name, strings.Join(r.failed, " ")); err != nil {
			return xerrors.Wrapf(errTool, "%s: 落ちたディレクトリの報告を流せません: %v", r.name, err)
		}

		return xerrors.Wrapf(errDirsFailed, "%s: %d 件", r.name, len(r.failed))
	}

	return nil
}

// runEachUnits は [runEachStatus] で走らせ、units が空でなければ、対象ごとの結果を units へ書きます（name を段とし、
// 対象の rel を単位とする）。走らせた結果のエラーと書き込みのエラーを合わせて返します。
func runEachUnits(name, units string, targets []target, w io.Writer, detect []int, jobs int, cmdOf func(target) *exec.Cmd) error {
	statuses, err := runEachStatus(name, targets, w, detect, jobs, cmdOf)
	if units == "" {
		return err
	}

	out := make([]unitresult.Unit, len(targets))
	for i, t := range targets {
		out[i] = unitresult.Unit{Stage: name, Unit: t.rel, Status: statuses[i]}
	}

	if werr := unitresult.Write(units, out); werr != nil {
		return xerrors.Join(err, xerrors.Wrapf(errTool, "%s: 単位ごとの結果を書けません: %v", name, werr))
	}

	return err
}

// unitsFlag は、単位ごとの結果を書くファイルの flag を足します。空なら書きません。
func unitsFlag(f *flag.FlagSet, units *string) {
	f.StringVar(units, "units", "", "対象ごとの結果を書く JSON のファイル（空なら書かない）")
}

// runFmt は、root ごとに terraform fmt を起動します。fmt は root の下を再帰で見るので、ディレクトリごとには起動しません。
func runFmt(args []string, w io.Writer, tool toolFunc) error {
	var check bool
	var units string
	s, err := parseCommon("fmt", args, w, func(f *flag.FlagSet) {
		f.BoolVar(&check, "check", false, "書き換えずに、整っていなければ落とす")
		unitsFlag(f, &units)
	})
	if err != nil {
		return err
	}
	if _, err := requireDirs(s); err != nil {
		return err
	}
	name, step := "tf-fmt", stepFmt
	if check {
		name, step = "tf-fmt-check", stepFmtCheck
	}
	targets := make([]target, 0, len(s.roots))
	for _, r := range s.roots {
		p := filepath.Join(s.base, filepath.FromSlash(r))
		_, err := os.Stat(p)
		if xerrors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return xerrors.Wrapf(err, "%s", p)
		}
		targets = append(targets, target{rel: r, path: p})
	}
	env := tfexec.Env(os.Environ())

	var detect []int
	if check {
		detect = detectFmtCheck
	}

	return runEachUnits(name, units, targets, w, detect, 1, func(t target) *exec.Cmd { return tool(context.Background(), t.path, env, step) })
}

// parseData は、-data を持つサブコマンドの引数を読み、対象のディレクトリを返します。
func parseData(name string, args []string, w io.Writer, extra func(*flag.FlagSet)) (data string, targets []target, err error) {
	s, err := parseCommon(name, args, w, func(f *flag.FlagSet) {
		f.StringVar(&data, "data", "", "ディレクトリごとの TF_DATA_DIR を置くディレクトリ（絶対パス）")
		if extra != nil {
			extra(f)
		}
	})
	if err != nil {
		return "", nil, err
	}
	if !filepath.IsAbs(data) {
		return "", nil, xerrors.Wrapf(errUsage, "-data %q は絶対パスにする（terraform は相対の TF_DATA_DIR を作業ディレクトリから解く）", data)
	}
	targets, err = requireDirs(s)

	return data, targets, err
}

func runInit(args []string, w io.Writer, tool toolFunc) error {
	var providersDir, misePath string
	data, targets, err := parseData("init", args, w, func(f *flag.FlagSet) {
		f.StringVar(&providersDir, "providers", "", "provider の版の正本のディレクトリ")
		f.StringVar(&misePath, "mise", "", "lockfile_platforms を読む mise.toml")
	})
	if err != nil {
		return err
	}
	if providersDir == "" || misePath == "" {
		return xerrors.Wrap(errUsage, "tf-gates init は -providers と -mise が要ります")
	}
	c, err := loadCanonical(providersDir, misePath)
	if err != nil {
		return err
	}

	return initTargets(data, targets, w, tool, &c)
}

// initTargets は、すべてのディレクトリを -lockfile=readonly で init します。root でないディレクトリには、先に
// 正本の lock を置くか消します（[planLock]）。どれか1つでも決められなければ、何も書かず1つも起動しません。c が nil の
// ときに root でないディレクトリがあれば、同じく1つも起動しません。
func initTargets(data string, targets []target, w io.Writer, tool toolFunc, c *canonical) error {
	var plans []lockPlan
	for _, t := range targets {
		if tflock.IsRoot(t.rel) {
			continue
		}
		if c == nil {
			return xerrors.Wrapf(errUsage, "root でない %s に置く provider の版の正本がありません", t.rel)
		}
		p, err := planLock(t.path, *c)
		if err != nil {
			return err
		}
		plans = append(plans, p)
	}
	for _, p := range plans {
		if err := applyLock(p, c.content); err != nil {
			return err
		}
	}

	return runEach("tf-init", targets, w, nil, func(t target) *exec.Cmd {
		return tool(context.Background(), t.path, tfexec.Env(os.Environ(), tfDataDirEnv+tfexec.DataDir(data, t.rel)), stepInitReadonly)
	})
}

type canaryFunc func(args []string, w io.Writer, tool toolFunc) error

// runValidate は、canary を走らせてから、各ディレクトリの `terraform validate -json` の出力と stderr を -out に置き、
// 一覧（manifest.tsv）を書き直します。判定は result が持ちます。一覧に載るファイルだけが読まれます。root はリポジトリ
// 直下です。
func runValidate(args []string, w io.Writer, tool toolFunc, canary canaryFunc, root string) error {
	var out, canaryData, canaryWork, canaryReference string
	var jobs int
	data, targets, err := parseData("validate", args, w, func(f *flag.FlagSet) {
		jobsFlag(f, &jobs)
		f.StringVar(&out, "out", "", "出力と一覧を置くディレクトリ")
		f.StringVar(&canaryData, "canary-data", "", "canary の TF_DATA_DIR を置くディレクトリ（絶対パス）")
		f.StringVar(&canaryWork, "canary-work", "", "canary の fixture を建てるディレクトリ")
		f.StringVar(&canaryReference, "canary-reference", "", "canary に写す versions.tf と lock の root")
	})
	if err != nil {
		return err
	}
	if out == "" || canaryData == "" || canaryWork == "" || canaryReference == "" {
		return xerrors.Wrap(errUsage, "tf-gates validate は -out・-canary-data・-canary-work・-canary-reference が要ります")
	}
	if _, err := workdir.Resolve(root, canaryWork); err != nil {
		return xerrors.Wrapf(errUsage, "-canary-work %v", err)
	}
	if jobs, err = defaultJobs(jobs); err != nil {
		return err
	}
	if err := canary([]string{"-data", canaryData, "-work", canaryWork, "-reference", canaryReference}, w, tool); err != nil {
		return xerrors.Wrap(err, "canary が落ちたので、本走査を行いません")
	}

	return validateTargets(data, out, targets, jobs, tool)
}

// validateTargets は、各ディレクトリの validate を同時に jobs 本まで起動し、出力をディレクトリごとのファイルに置き、
// targets の順の一覧を書きます。configuration_aliases を宣言したディレクトリは、ほかのすべての validate が終わった後に
// 1つずつ起動します。validate の間だけ置く空の provider の宣言を、そのディレクトリを module として読むほかの
// 対象（reference・env の root）に読ませないためです。[errTool] のときは、新しい対象を起動せず、起動済みの終わりを
// 待って、一覧を書かないまま、targets の順で最初の [errTool] を返します。前の起動の一覧は先に消し、打ち切った後に
// 古い一覧が残らないようにします。
func validateTargets(data, out string, targets []target, jobs int, tool toolFunc) error {
	if err := os.MkdirAll(out, 0o750); err != nil {
		return xerrors.Wrapf(err, msgCreate, out)
	}
	manifestPath := filepath.Join(out, "manifest.tsv")
	if err := os.Remove(manifestPath); err != nil && !xerrors.Is(err, fs.ErrNotExist) {
		return xerrors.Wrapf(err, "%s の削除", manifestPath)
	}
	plain, stubbed, err := splitByAliases(targets)
	if err != nil {
		return err
	}
	results := make([]validateResult, len(targets))
	ran := make([]bool, len(targets))
	one := func(i int) validateResult { return validateOne(data, out, i, targets[i], tool) }
	if validateBatch(plain, jobs, one, results, ran) {
		validateBatch(stubbed, 1, one, results, ran)
	}
	if err := checkValidateRan(results, ran); err != nil {
		return err
	}
	var manifest strings.Builder
	for i, r := range results {
		fmt.Fprintf(&manifest, "%s\t%d\t%s\t%s\n", targets[i].path, r.code, r.jsonPath, r.errPath)
	}
	if err := os.WriteFile(manifestPath, []byte(manifest.String()), 0o600); err != nil {
		return xerrors.Wrapf(err, "%s の書き込み", manifestPath)
	}

	return nil
}

// splitByAliases は、targets の添字を、configuration_aliases を宣言しないもの（plain）と宣言するもの（stubbed）に
// 分けて、targets の順で返します。前の起動の空の provider の宣言が残っているか、宣言を読めなければ [errAliasStub] です。
func splitByAliases(targets []target) (plain, stubbed []int, err error) {
	for i, t := range targets {
		// 前の起動の残りは、構文が壊れていても、構成として読む前に名指す。
		if _, err := os.Lstat(filepath.Join(t.path, aliasStubFile)); err == nil {
			return nil, nil, xerrors.Wrapf(errAliasStub, "%s が既に在ります。前の起動のものなら消してください", filepath.Join(t.path, aliasStubFile))
		}
		aliases, err := configurationAliases(t.path)
		if err != nil {
			return nil, nil, xerrors.Wrapf(errAliasStub, "%s の configuration_aliases を読めません: %v", t.path, err)
		}
		if len(aliases) > 0 {
			stubbed = append(stubbed, i)
		} else {
			plain = append(plain, i)
		}
	}

	return plain, stubbed, nil
}

// validateBatch は、indices の対象を one で同時に j 本まで走らせ、結果を results へ、走らせたことを ran へ添字で
// 書きます。どれかが検査を成り立たせられなければ新しい対象を起動しません。すべてを起動し、どれも成り立ったときだけ true です。
func validateBatch(indices []int, j int, one func(i int) validateResult, results []validateResult, ran []bool) bool {
	dispatched := forEachBounded(len(indices), j, func(k int, stop func()) {
		i := indices[k]
		results[i] = one(i)
		ran[i] = true
		if results[i].err != nil {
			stop()
		}
	})
	for _, i := range indices[:dispatched] {
		if results[i].err != nil {
			return false
		}
	}

	return dispatched == len(indices)
}

// checkValidateRan は、走らせた対象のうち添字の順で最初の検査を成り立たせられなかった誤りを返します。どれも成り立ち、
// 走らせていない対象があれば [errTool] です。
func checkValidateRan(results []validateResult, ran []bool) error {
	count := 0
	for i := range results {
		if !ran[i] {
			continue
		}
		count++
		if results[i].err != nil {
			return results[i].err
		}
	}
	if count != len(results) {
		return xerrors.Wrapf(errTool, "validate: %d 件のうち %d 件しか起動していません", len(results), count)
	}

	return nil
}

// validateResult は、1つの対象の validate の終了コードと、出力を置いたファイルです。err は検査を成り立たせられなかったことです。
type validateResult struct {
	code              int
	jsonPath, errPath string
	err               error
}

// validateOne は、i 番目の対象の validate を起動し、stdout と stderr を out の下の i+1 番のファイルに置きます。
func validateOne(data, out string, i int, t target, tool toolFunc) (r validateResult) {
	r.jsonPath = filepath.Join(out, strconv.Itoa(i+1)+".json")
	r.errPath = filepath.Join(out, strconv.Itoa(i+1)+".err")
	stdout, err := os.Create(filepath.Clean(r.jsonPath))
	if err != nil {
		r.err = xerrors.Wrapf(err, msgCreate, r.jsonPath)

		return r
	}
	stderr, err := os.Create(filepath.Clean(r.errPath))
	if err != nil {
		_ = stdout.Close()
		r.err = xerrors.Wrapf(err, msgCreate, r.errPath)

		return r
	}
	remove, err := placeAliasStub(t.path)
	if err != nil {
		_ = stdout.Close()
		_ = stderr.Close()
		r.err = err

		return r
	}
	cmd := tool(context.Background(), t.path, tfexec.Env(os.Environ(), tfDataDirEnv+tfexec.DataDir(data, t.rel)), stepValidate)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	code, err := toolrun.Exec(cmd)
	_ = stdout.Close()
	_ = stderr.Close()
	removeErr := remove()
	if err != nil {
		r.err = xerrors.Wrapf(err, "%s の validate で打ち切りました", t.path)
		if removeErr != nil {
			r.err = xerrors.Wrapf(removeErr, "%v。あわせて", r.err)
		}

		return r
	}
	if removeErr != nil {
		r.err = removeErr

		return r
	}
	r.code = code

	return r
}

// msgCreate は、ファイルかディレクトリを作れなかったときの文面です（パス）。
const msgCreate = "%s の作成"

// tfDataDirEnv は、対象ごとの TF_DATA_DIR を渡す環境変数の接頭辞です。
const tfDataDirEnv = "TF_DATA_DIR="

// aliasStubFile は、validate の間だけ置く、configuration_aliases の別名ごとの空の provider の宣言のファイルです。
const aliasStubFile = "zz_tf_gates_configuration_aliases.tf"

// errAliasStub は、configuration_aliases の空の provider の宣言を置けないか、消せないときのエラーです。
var errAliasStub = xerrors.New("configuration_aliases の空の provider の宣言を置けないか、消せません")

// placeAliasStub は、dir の required_providers が configuration_aliases を宣言していれば、別名ごとの空の provider の
// 宣言を dir に置き、それを消して消えたことを確かめる関数を返します。単独の validate では、呼び手が渡す provider が
// 無いためです。宣言が無ければ何も置きません。同じ名前のファイルが在れば、宣言の有無にかかわらず、上書きせずに
// 落とします（前の起動の残りか、手で書いたファイルを消さないため）。
func placeAliasStub(dir string) (func() error, error) {
	p := filepath.Join(dir, aliasStubFile)
	if _, err := os.Lstat(p); err == nil {
		return nil, xerrors.Wrapf(errAliasStub, "%s が既に在ります。前の起動のものなら消してください", p)
	} else if !xerrors.Is(err, fs.ErrNotExist) {
		return nil, xerrors.Wrapf(errAliasStub, subjectCause, p, err)
	}
	aliases, err := configurationAliases(dir)
	if err != nil {
		return nil, xerrors.Wrapf(errAliasStub, "%s の configuration_aliases を読めません: %v", dir, err)
	}
	if len(aliases) == 0 {
		return func() error { return nil }, nil
	}
	var b strings.Builder
	for _, a := range aliases {
		local, alias, _ := strings.Cut(a, ".")
		fmt.Fprintf(&b, "provider %q {\n  alias = %q\n}\n", local, alias)
	}
	// O_EXCL で、確かめた後に現れた同じ名前のファイルを上書きしない。
	f, err := os.OpenFile(filepath.Clean(p), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, xerrors.Wrapf(errAliasStub, "%s の書き込み: %v", p, err)
	}
	remove := func() error {
		if err := os.Remove(p); err != nil {
			return xerrors.Wrapf(errAliasStub, "%s の削除: %v", p, err)
		}
		if _, err := os.Lstat(p); !xerrors.Is(err, fs.ErrNotExist) {
			return xerrors.Wrapf(errAliasStub, "%s が消えずに残っています", p)
		}

		return nil
	}
	_, werr := f.WriteString(b.String())
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		if rerr := remove(); rerr != nil {
			return nil, xerrors.Wrapf(rerr, "%s の書き込み: %v。あわせて", p, werr)
		}

		return nil, xerrors.Wrapf(errAliasStub, "%s の書き込み: %v", p, werr)
	}

	return remove, nil
}

// runTest は、*.tftest.hcl を持つディレクトリで terraform test を起動します。そうしたディレクトリが0件なら落とします。
func runTest(args []string, w io.Writer, tool toolFunc) error {
	var jobs int
	var units string
	data, targets, err := parseData("test", args, w, func(f *flag.FlagSet) {
		jobsFlag(f, &jobs)
		unitsFlag(f, &units)
	})
	if err != nil {
		return err
	}
	if jobs, err = defaultJobs(jobs); err != nil {
		return err
	}
	var tested []target
	for _, t := range targets {
		ok, err := hasTests(t.path)
		if err != nil {
			return err
		}
		if ok {
			tested = append(tested, t)
		}
	}
	if len(tested) == 0 {
		return xerrors.Wrap(errNoTargets, "*.tftest.hcl を持つディレクトリが0件です")
	}

	if err := runEachUnits("tf-test", units, tested, w, nil, jobs, func(t target) *exec.Cmd {
		return tool(context.Background(), t.path, tfexec.Env(os.Environ(), tfDataDirEnv+tfexec.DataDir(data, t.rel)), stepTest)
	}); err != nil {
		return err
	}
	fmt.Fprintf(w, "✅ tf-test: %d ディレクトリで terraform test が通りました\n", len(tested))

	return nil
}

// runLint は、置かれた AWS ruleset の版が mise.toml の宣言と同じことを確かめてから、各ディレクトリで TFLint を
// 起動します。ruleset は mise が mise.lock の照合値で取ったものを使い、TFLint には取らせません（tflint --init を
// 走らせない）。TFLint は置かれた plugin の版を確かめないので、ここで確かめます。
func runLint(args []string, w io.Writer, tool toolFunc) error {
	var config, ruleset, miseToml, units string
	s, err := parseCommon("lint", args, w, func(f *flag.FlagSet) {
		unitsFlag(f, &units)
		f.StringVar(&config, "config", "", "TFLint の設定（.tflint.hcl）")
		f.StringVar(&ruleset, "ruleset", "", "AWS ruleset の実行ファイル（"+rulesetFile+"）")
		f.StringVar(&miseToml, "mise", "", "ruleset の版を宣言する mise.toml")
	})
	if err != nil {
		return err
	}
	if config == "" || ruleset == "" || miseToml == "" {
		return xerrors.Wrap(errUsage, "tf-gates lint は -config と -ruleset と -mise が要ります")
	}
	targets, err := requireDirs(s)
	if err != nil {
		return err
	}
	config, err = filepath.Abs(config)
	if err != nil {
		return xerrors.Wrapf(err, "%s", config)
	}
	want, err := declaredRuleset(miseToml)
	if err != nil {
		return err
	}
	plugins, err := rulesetDir(ruleset)
	if err != nil {
		return err
	}
	// TFLINT_DISABLE_VERSION_CHECK は、tflint --version が上流へ最新の版を問い合わせるのを止める。
	env := tfexec.Env(os.Environ(), "TFLINT_CONFIG_FILE="+config, "TFLINT_PLUGIN_DIR="+plugins, "TFLINT_DISABLE_VERSION_CHECK=1")
	if err := checkRulesetVersion(tool, s.base, env, want); err != nil {
		return err
	}

	return runEachUnits("tf-lint", units, targets, w, detectLint, 1, func(t target) *exec.Cmd { return tool(context.Background(), t.path, env, stepLint) })
}

// rulesetKey は AWS ruleset を宣言する mise.toml のキーです。取得元を terraform-linters の org に限るのは、このキーと
// mise.lock の取得元の検査（scripts/toolchain/versions）です。
const (
	rulesetKey  = "github:terraform-linters/tflint-ruleset-aws"
	rulesetFile = "tflint-ruleset-aws"
)

// rulesetVersionRe は tflint --version が AWS ruleset の版を報告する行です。
var rulesetVersionRe = regexp.MustCompile(`(?m)^\+ ruleset\.aws \(([^)]+)\)$`)

func declaredRuleset(path string) (string, error) {
	entries, err := misetoml.ParseFile(path)
	if err != nil {
		return "", xerrors.Wrap(errRuleset, err.Error())
	}
	v, ok := misetoml.Lookup(entries, rulesetKey)
	if !ok {
		return "", xerrors.Wrapf(errRuleset, "%s に %s の宣言がありません", path, rulesetKey)
	}

	return v, nil
}

// rulesetDir は ruleset の実行ファイルを確かめ、TFLint の plugin の置き場として、それを含むディレクトリを返します。
func rulesetDir(ruleset string) (string, error) {
	if filepath.Base(ruleset) != rulesetFile {
		return "", xerrors.Wrapf(errRuleset, "%s は %s ではありません", ruleset, rulesetFile)
	}
	abs, err := filepath.Abs(ruleset)
	if err != nil {
		return "", xerrors.Wrapf(errRuleset, subjectCause, ruleset, err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", xerrors.Wrapf(errRuleset, subjectCause, abs, err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		return "", xerrors.Wrapf(errRuleset, "%s は実行できるファイルではありません", abs)
	}

	return filepath.Dir(abs), nil
}

func checkRulesetVersion(tool toolFunc, base string, env []string, want string) error {
	r, err := toolrun.Run(tool(context.Background(), base, env, stepLintVersion))
	if err != nil {
		return err
	}
	if r.Code != 0 {
		return xerrors.Wrapf(errRuleset, "tflint --version の終了コード %d: %s", r.Code, strings.TrimSpace(r.Combined))
	}
	m := rulesetVersionRe.FindAllStringSubmatch(r.Stdout, -1)
	if len(m) != 1 {
		return xerrors.Wrapf(errRuleset, "tflint --version が AWS ruleset の版を1行で報告しません: %s", strings.TrimSpace(r.Stdout))
	}
	if m[0][1] != want {
		return xerrors.Wrapf(errRuleset, "置かれた AWS ruleset は %s、mise.toml の宣言は %s です", m[0][1], want)
	}

	return nil
}
