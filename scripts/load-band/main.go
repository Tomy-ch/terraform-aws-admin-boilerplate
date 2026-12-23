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
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

var (
	errUsage           = xerrors.New("❌ usage: load-band status | load-band gate -make <make> <検査>")
	errUnknownCheck    = xerrors.New("❌ load-band が知らない検査です")
	errWorkflowMissing = xerrors.New("❌ 任せる先の workflow がありません。CI に任せずに止めます")
)

// check は、gate 越しにする検査の1つ。
type check struct {
	// goals は、手元で起動する make の引数。
	goals []string
	// workflow は、同じ検査を PR で走らせる `.github/workflows/` のファイル名。
	workflow string
	// jobs が true なら、制限の帯で TF_GATES_JOBS を渡す。
	jobs bool
}

// checks は、.lefthook.yaml の pre-commit が gate 越しにする検査。
var checks = map[string]check{
	"go-test":              {goals: []string{"go-test"}, workflow: "go-test.yaml"},
	"tf-validate-test":     {goals: []string{"-k", "tf-validate", "tf-test", "tf-policy", "check-plan-expected"}, workflow: "terraform-gates.yaml", jobs: true},
	"tf-lint":              {goals: []string{"tf-lint"}, workflow: "terraform-gates.yaml"},
	"infra-code-gate":      {goals: []string{"-k", "infra-code-gate"}, workflow: "terraform-gates.yaml"},
	"resource-order-check": {goals: []string{"-k", "resource-order-check"}, workflow: "terraform-gates.yaml"},
	"layer-check":          {goals: []string{"-k", "layer-check"}, workflow: "terraform-gates.yaml"},
	"root-check":           {goals: []string{"-k", "root-check"}, workflow: "terraform-gates.yaml"},
}

// deps は、run が外界から受け取るもの。
type deps struct {
	root      string
	lookupEnv func(string) (string, bool)
	load      func() (float64, error)
	cpus      int
	now       time.Time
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
		runChild:  runChild,
		out:       os.Stdout,
	})

	var exitErr *exec.ExitError
	if xerrors.As(err, &exitErr) && exitErr.ExitCode() > 0 {
		os.Exit(exitErr.ExitCode())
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
		wf := filepath.Join(d.root, ".github", "workflows", c.workflow)
		if _, err := os.Stat(wf); err != nil {
			return xerrors.Wrap(xerrors.Wrap(errWorkflowMissing, wf), err.Error())
		}

		return printLines(d.out,
			fmt.Sprintf("load-band: %s を CI（%s）に任せました。手元では実行していません", name, c.workflow),
			reasonLine(b, m, 0))
	case bandLimited:
		jobs := 0
		if c.jobs {
			jobs = jobsFor(m.cpus, activeOrUnknown(m))
			goals = append(goals, "TF_GATES_JOBS="+strconv.Itoa(jobs))
		}

		if err := printLines(d.out, fmt.Sprintf("load-band: %s を手元で実行します（負荷が高いので並列度を絞ります）", name), reasonLine(b, m, jobs)); err != nil {
			return err
		}
	default:
		if err := printLines(d.out, fmt.Sprintf("load-band: %s を手元で実行します", name), reasonLine(b, m, 0)); err != nil {
			return err
		}
	}

	return d.runChild(*makeBin, goals)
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
	cmd := exec.CommandContext(context.Background(), name, args...) //nolint:gosec // G204: 実行先は make の入口が渡す $(MAKE)、引数は checks の固定の表と、jobsFor が整数から組んだ TF_GATES_JOBS=<n> だけ。実行先か引数を入力の文字列から選ぶようになれば外す
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr

	if err := cmd.Run(); err != nil {
		return xerrors.Wrap(err, name+" "+strings.Join(args, " "))
	}

	return nil
}
