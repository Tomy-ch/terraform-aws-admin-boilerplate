// Package main は、ホストの負荷を見て、pre-commit の重い検査を手元で走らせるか CI に任せるかを決めるツール。
//
//	load-band status                    帯と根拠を出す
//	load-band gate -make <make> <検査>  帯に従って、検査の make を起動するか、CI に任せる
//
// 帯の閾値、worktree の数え方、読めないときと CI の中での扱いは scripts/README.md の load-band の行が持つ。
//
// 負荷はホストのものを読むので、ツールランナーではなくホストで実行する。
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"scripts/lib/checksdecl"
	"scripts/lib/xerrors"
)

var (
	errUsage        = xerrors.New("❌ usage: load-band status | load-band gate -make <make> <検査>")
	errUnknownCheck = xerrors.New("❌ load-band が知らない検査です")
)

// check は、gate 越しにする検査の1つ。
type check struct {
	// goals は、手元で起動する make の引数。
	goals []string
	// ci は、同じ検査を PR で走らせる、.github/settings/checks.json の検査の名前。
	ci string
	// jobs が true なら、制限の帯で TF_GATES_JOBS を渡す。
	jobs bool
}

// 任せる先の、.github/settings/checks.json の検査の名前。
const (
	ciGoTest         = "go-test"
	ciTerraformGates = "terraform-gates"
	ciInfraCodeGate  = "infra-code-gate"
)

// gate の検査の名前のうち、同じ名前の make の target を起動するもの。
const (
	targetGoTest        = "go-test"
	targetInfraCodeGate = "infra-code-gate"
)

// checks は、.lefthook.yaml の pre-commit が gate 越しにする検査。
var checks = map[string]check{
	targetGoTest:           {goals: []string{targetGoTest}, ci: ciGoTest},
	"tf-validate-test":     {goals: []string{"-k", "tf-validate", "tf-test", "tf-policy", "check-plan-expected"}, ci: ciTerraformGates, jobs: true},
	"tf-lint":              {goals: []string{"tf-lint"}, ci: ciTerraformGates},
	targetInfraCodeGate:    {goals: []string{"-k", targetInfraCodeGate}, ci: ciInfraCodeGate},
	"resource-order-check": {goals: []string{"-k", "resource-order-check"}, ci: ciTerraformGates},
	"layer-check":          {goals: []string{"-k", "layer-check"}, ci: ciTerraformGates},
	"root-check":           {goals: []string{"-k", "root-check"}, ci: ciTerraformGates},
}

// deps は、run が外界から受け取るもの。
type deps struct {
	root      string
	lookupEnv func(string) (string, bool)
	load      func() (float64, error)
	cpus      int
	now       time.Time
	staged    func() ([]string, error)
	index     indexReader
	runChild  func(name string, args []string) error
	out       io.Writer
}

// measurement は、帯を決めた入力。
type measurement struct {
	load    float64
	loadErr error
	cpus    int
	active  int
	actErr  error
}

func main() {
	log.SetFlags(0)

	root, err := os.Getwd()
	if err != nil {
		log.Fatalf("%v", err)
	}

	err = run(os.Args[1:], deps{
		root:      root,
		lookupEnv: os.LookupEnv,
		load:      func() (float64, error) { return readLoad(runtime.GOOS, sysctlLoad, "/proc/loadavg") },
		cpus:      runtime.NumCPU(),
		now:       time.Now(),
		staged:    func() ([]string, error) { return stagedFiles(root) },
		index:     gitIndex{root: root},
		runChild:  runChild,
		out:       os.Stdout,
	})

	if code, ok := childExitCode(err); ok {
		os.Exit(code)
	}

	if err != nil {
		log.Fatalf("%v", err)
	}
}

// run は、args の下位コマンドを実行します。gate は子の make の失敗をそのまま返す。
func run(args []string, d deps) error {
	if len(args) == 0 {
		return errUsage
	}

	switch args[0] {
	case "status":
		if len(args) != 1 {
			return xerrors.Wrap(errUsage, strings.Join(args, " "))
		}

		m := measure(d)
		b := resolveBand(m.load, m.cpus, m.loadErr == nil)

		return printLines(d.out, fmt.Sprintf("load-band: 帯は %s です", b), reasonLine(b, m, 0))
	case "gate":
		return gate(args[1:], d)
	default:
		return xerrors.Wrap(errUsage, args[0])
	}
}

// gate は、帯に従って検査の make を起動するか、CI に任せます。CI の中では帯を見ずに起動する ——
// 任せた先が CI 自身になる経路を作らない。
func gate(args []string, d deps) error {
	fs := flag.NewFlagSet("gate", flag.ContinueOnError)
	makeBin := fs.String("make", "", "起動する make")

	if err := fs.Parse(args); err != nil {
		return xerrors.Wrap(errUsage, err.Error())
	}

	if *makeBin == "" || fs.NArg() != 1 {
		return xerrors.Wrap(errUsage, strings.Join(args, " "))
	}

	name := fs.Arg(0)

	c, ok := checks[name]
	if !ok {
		return xerrors.Wrap(errUnknownCheck, name)
	}

	goals := slices.Clone(c.goals)

	if _, inCI := d.lookupEnv("CI"); inCI {
		if err := printLines(d.out, fmt.Sprintf("load-band: CI の中なので、帯を見ずに %s を実行します", name), "reason=ci"); err != nil {
			return err
		}

		return d.runChild(*makeBin, goals)
	}

	m := measure(d)
	b := resolveBand(m.load, m.cpus, m.loadErr == nil)

	switch b {
	case bandDefer:
		return deferOrRun(name, c, *makeBin, goals, b, m, d)
	case bandLimited:
		var err error
		if goals, err = limitGoals(name, c, goals, m, d); err != nil {
			return err
		}
	default:
		if err := printLines(d.out, fmt.Sprintf("load-band: %s を手元で実行します", name), reasonLine(b, m, 0)); err != nil {
			return err
		}
	}

	return d.runChild(*makeBin, goals)
}

// limitGoals は、limited の帯で起動の前の2行を書き、子へ渡す goals を返します。並列度のつまみを持つ検査には
// TF_GATES_JOBS を足す。
func limitGoals(name string, c check, goals []string, m measurement, d deps) ([]string, error) {
	jobs := 0
	// 呼び出し元が TF_GATES_JOBS を決めているなら、それを上書きしない。
	if v, set := d.lookupEnv("TF_GATES_JOBS"); c.jobs && (!set || v == "") {
		jobs = jobsFor(m.cpus, activeOrUnknown(m))
		goals = append(goals, "TF_GATES_JOBS="+strconv.Itoa(jobs))
	}

	head := fmt.Sprintf("load-band: %s を手元で実行します（負荷は高いが、この検査の並列度は変えません）", name)
	if jobs > 0 {
		head = fmt.Sprintf("load-band: %s を手元で実行します（負荷が高いので並列度を %d に絞ります）", name, jobs)
	}

	if err := printLines(d.out, head, reasonLine(bandLimited, m, jobs)); err != nil {
		return nil, err
	}

	return goals, nil
}

// measure は、帯を決める入力を集めます。worktree の数は制限の帯の並列度にだけ使う。
func measure(d deps) measurement {
	m := measurement{cpus: d.cpus}
	m.load, m.loadErr = d.load()
	m.active, m.actErr = countActive(d.root, d.now)

	return m
}

// activeOrUnknown は、worktree の数を返します。数えられなかったなら -1。
func activeOrUnknown(m measurement) int {
	if m.actErr != nil {
		return -1
	}

	return m.active
}

// deferOrRun は、defer の帯で、検査を CI に任せるか手元で起動します。任せるのは、この commit の変更で PR の CI が
// その検査を走らせるときだけ。CI の paths の外の変更を任せると、どこでも検査されない。
func deferOrRun(name string, c check, makeBin string, goals []string, b band, m measurement, d deps) error {
	files, err := d.staged()
	if err != nil {
		if err := printLines(d.out, fmt.Sprintf("load-band: commit する変更を読めないので、負荷が高くても %s を手元で実行します", name),
			reasonLine(b, m, 0)+" staged=unknown("+err.Error()+")"); err != nil {
			return err
		}

		return d.runChild(makeBin, goals)
	}

	// 宣言そのものが動く commit では、CI は base の宣言で選び、手元は動いた宣言で照らすので、食い違う。
	if slices.Contains(files, checksdecl.File) {
		if err := printLines(d.out, fmt.Sprintf("load-band: この commit は %s を変えるので、負荷が高くても %s を手元で実行します", checksdecl.File, name),
			stagedReason(b, m, files)); err != nil {
			return err
		}

		return d.runChild(makeBin, goals)
	}

	covered, wf, err := ciCovers(d.index, c.ci, files)
	if err != nil {
		return err
	}

	if !covered {
		if err := printLines(d.out, fmt.Sprintf("load-band: この commit の変更は CI（%s）の対象外なので、負荷が高くても %s を手元で実行します", wf, name),
			stagedReason(b, m, files)); err != nil {
			return err
		}

		return d.runChild(makeBin, goals)
	}

	return printLines(d.out,
		fmt.Sprintf("load-band: %s を CI（%s）に任せました。手元では実行していません", name, wf),
		stagedReason(b, m, files))
}

// stagedReason は、根拠の行に、commit する変更の件数を添えます。
func stagedReason(b band, m measurement, files []string) string {
	return reasonLine(b, m, 0) + " staged=" + strconv.Itoa(len(files))
}

// reasonLine は、帯を決めた入力と閾値を key=value で並べた根拠の行を返します。jobs が 0 なら並列度を
// 変えていない。
func reasonLine(b band, m measurement, jobs int) string {
	reason := "load-threshold"
	load, ratio := "unknown", "unknown"

	if m.loadErr != nil {
		reason = "load-unreadable(" + m.loadErr.Error() + ")"
	} else {
		load = strconv.FormatFloat(m.load, 'g', -1, 64)
		if m.cpus > 0 {
			ratio = strconv.FormatFloat(m.load/float64(m.cpus), 'g', 4, 64)
		}
	}

	active := strconv.Itoa(m.active)
	if m.actErr != nil {
		active = "unknown(" + m.actErr.Error() + ")"
	}

	jobsText := "none"
	if jobs > 0 {
		jobsText = strconv.Itoa(jobs)
	}

	return fmt.Sprintf("reason=%s band=%s load1=%s cpus=%d ratio=%s limited_at=%g defer_at=%g active=%s window=%s jobs=%s",
		reason, b, load, m.cpus, ratio, limitedAt, deferAt, active, activeWindow, jobsText)
}

// printLines は、lines を1行ずつ out へ書きます。
func printLines(out io.Writer, lines ...string) error {
	for _, l := range lines {
		if _, err := fmt.Fprintln(out, l); err != nil {
			return xerrors.Wrap(err, "出力")
		}
	}

	return nil
}

// runChild は、name を args で起動し、標準入出力をつなぎます。
func runChild(name string, args []string) error {
	cmd := exec.CommandContext(context.Background(), name, args...) //nolint:gosec // G204: 実行先は -make の値で、手元の呼び出し元が選ぶ（make の入口は $(MAKE) を渡す）。引数は checks の固定の表と、jobsFor が整数から組んだ TF_GATES_JOBS=<n> だけ。引数を入力の文字列から選ぶようになれば外す
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr

	if err := cmd.Run(); err != nil {
		return xerrors.Wrap(err, name+" "+strings.Join(args, " "))
	}

	return nil
}

// childExitCode は、err が子の終了なら、このプロセスが返す終了コードを返します。シグナルで終わった子は、シェルの
// 慣習の 128+シグナル番号にする。
func childExitCode(err error) (int, bool) {
	var exitErr *exec.ExitError
	if !xerrors.As(err, &exitErr) {
		return 0, false
	}

	if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 128 + int(ws.Signal()), true
	}

	if code := exitErr.ExitCode(); code > 0 {
		return code, true
	}

	return 0, false
}
