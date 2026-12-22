// promotion-egress は、env を持つデプロイブランチへの昇格を、宛先の env の root が要る egress の宛先を head の木の job の
// 許可が通し、その root の先頭の apply の成功を確かめられないときは先頭の木の job の許可を減らさないときだけ受け付けます。
//
//	promotion-egress gate
//	    deploy-source-check-<env> で、Pull Request の base の commit のコードと宣言を使って走らせる。
//	    入力: GH_TOKEN・GITHUB_REPOSITORY・BASE_REF・HEAD_SHA・PR_NUMBER・RUNNER_TEMP（任意）・GITHUB_STEP_SUMMARY（任意）・
//	    GITHUB_OUTPUT（任意）
//
//	promotion-egress read --env <env> --base-sha <SHA> --head-sha <SHA>
//	    リリース線への Pull Request の互換の検査が、デプロイブランチの先頭のコードで走らせる。gate と同じ取り出しと読み取りを、
//	    基準の木（base-sha）と候補の木（head-sha）に当て、GitHub には触れない。判定（証拠・条件）は行わない。
//	    入力: RUNNER_TEMP（任意）
//
// 宣言（branches.json）と git の object は作業ディレクトリから読み、fetch しない。判定の時点のデプロイブランチの先頭の木（基準の
// 木）と head の木（候補の木）は git archive で別のディレクトリへ data として取り出し、その木のコードは実行しない。
//
// 出す行は、`promotion-egress: base_wired <true|false>`、root ごとの `promotion-egress: <root> <state> <rule> <result>`
// （state は success・not-success・running・absent、rule は A・A+B・success-required で判定に進まなかった root は -、result は
// ok・reject・unjudged。unjudged は、ほかの root の証拠で判定を打ち切り、条件を照らさなかった root）、同じ宛先の open な
// Pull Request を読んだときの `promotion-egress: open_pulls <数>`、最後に1行の `promotion-egress: verdict <accept|reject|error>`。
// GITHUB_OUTPUT には、判定まで進んだときに base_tip・apply_run_id・apply_run_attempt・base_wired・identity・workload と、root
// ごとに課した条件の identity_rule・workload_rule を書き、open な Pull Request を読んだときは open_pulls も書く。token は認証に
// だけ使い、どの出力にも書かない。
//
// 終了コードは、受け付けるときが 0、読み切ったうえで受け付けないときが 1、入力の誤りか読み切れないときが 2。make の入口を
// 通すと 1 と 2 は潰れるので、呼び手は verdict の行で分ける。
//
// read は、読めた木ごとに `promotion-egress: read <env> <base|head> <SHA> jobs <数>` を出し、最後に verdict の行を出す。読み切れれば
// accept（0）、取り出せないか読めなければ error（2）。
package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
	"terraform-aws-boilerplate/scripts/lib/cientry"
	"terraform-aws-boilerplate/scripts/lib/ghactions"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const apiRoot = "https://api.github.com"

// apiTimeout は、GitHub の REST への1回の要求の上限。budget は判定全体の上限で、出所の検査の job の timeout-minutes より短くする。
const (
	apiTimeout = 30 * time.Second
	budget     = 4 * time.Minute
)

var (
	errUsage = xerrors.New("入力が誤っています")
	errWrite = xerrors.New("出力先に書けません")
	repoName = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
)

func main() {
	log.SetFlags(0)
	g := ghactions.HTTPGetter{Client: &http.Client{Timeout: apiTimeout}, Token: os.Getenv("GH_TOKEN"), Deadline: time.Now().Add(budget)}
	os.Exit(run(os.Args[1:], os.Getenv, g, apiRoot, ".", realGit, os.Stdout))
}

func run(args []string, getenv func(string) string, g ghactions.Getter, root, dir string, git gitFunc, out io.Writer) int {
	err := dispatch(args, getenv, g, root, dir, git, out)
	if err != nil {
		fmt.Fprintf(out, "❌ promotion-egress: %v\n", err)
	}
	v := verdict(err)
	fmt.Fprintf(out, "promotion-egress: verdict %s\n", v)
	switch v {
	case "accept":
		return 0
	case "reject":
		return 1
	default:
		return 2
	}
}

// verdict は、判定の誤りから結論（accept・reject・error）を返します。reject になる誤りは isReject が決める。
func verdict(err error) string {
	switch {
	case err == nil:
		return "accept"
	case isReject(err):
		return "reject"
	default:
		return "error"
	}
}

func dispatch(args []string, getenv func(string) string, g ghactions.Getter, root, dir string, git gitFunc, out io.Writer) error {
	if len(args) == 0 {
		return xerrors.Wrap(errUsage, "subcommand（gate か read）がありません")
	}
	tmp := getenv("RUNNER_TEMP")
	if tmp == "" {
		tmp = os.TempDir()
	}
	if args[0] == "read" {
		return runRead(dir, tmp, git, args[1:], out)
	}
	if getenv("GH_TOKEN") == "" {
		return xerrors.Wrap(errUsage, "GH_TOKEN がありません")
	}
	repo := getenv("GITHUB_REPOSITORY")
	if !repoName.MatchString(repo) {
		return xerrors.Wrapf(errUsage, "GITHUB_REPOSITORY=%q", repo)
	}
	b, err := branchdecl.Read(filepath.Join(dir, branchdecl.File))
	if err != nil {
		return xerrors.Wrap(errUsage, err.Error())
	}
	a := ghactions.NewAPI(g, root, repo)
	switch args[0] {
	case "gate":
		return runGate(a, b, dir, tmp, git, args[1:], getenv, out)
	default:
		return xerrors.Wrapf(errUsage, "subcommand %q を知りません", args[0])
	}
}

// runRead は、read の引数を読み、基準の木と候補の木を gate と同じ経路で取り出して読みます。
func runRead(dir, tmp string, git gitFunc, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("read", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	env := fs.String("env", "", "宛先の env")
	baseSHA := fs.String("base-sha", "", "基準の木の commit（デプロイブランチの先頭）")
	headSHA := fs.String("head-sha", "", "候補の木の commit")
	if err := fs.Parse(args); err != nil {
		return xerrors.Wrapf(errUsage, "read: %v", err)
	}
	if fs.NArg() != 0 {
		return xerrors.Wrapf(errUsage, "read は位置の引数を取りません: %v", fs.Args())
	}
	if !cientry.ValidEnv(*env) {
		return xerrors.Wrapf(errUsage, "--env=%q を読めません", *env)
	}
	if !ghactions.FullSHA.MatchString(*baseSHA) || !ghactions.FullSHA.MatchString(*headSHA) {
		return xerrors.Wrapf(errUsage, "--base-sha=%q・--head-sha=%q は完全な SHA ではありません", *baseSHA, *headSHA)
	}
	for _, sha := range []string{*baseSHA, *headSHA} {
		typ, err := git(dir, "cat-file", "-t", sha)
		if err != nil {
			return xerrors.Wrapf(errTree, "git cat-file %s: %v", sha, err)
		}
		if strings.TrimSpace(string(typ)) != "commit" {
			return xerrors.Wrapf(errUsage, "%s は commit ではありません（%s）", sha, strings.TrimSpace(string(typ)))
		}
	}
	sides, err := readTrees(git, dir, tmp, *env, *baseSHA, *headSHA)
	for _, s := range sides {
		fmt.Fprintf(out, "promotion-egress: read %s %s %s jobs %d\n", *env, s.side, s.sha, s.jobs)
	}
	return err
}

// envOf は、宣言で branch が env を持つデプロイブランチなら、その env を返します。
func envOf(b branchdecl.Branches, branch string) (string, bool) {
	d, ok := b.DeployForBranch(branch)
	if !ok || d.Env == "" {
		return "", false
	}
	return d.Env, true
}

func runGate(a ghactions.API, b branchdecl.Branches, dir, tmp string, git gitFunc, args []string, getenv func(string) string, out io.Writer) error {
	if len(args) != 0 {
		return xerrors.Wrapf(errUsage, "gate は引数を取りません: %v", args)
	}
	pr, err := strconv.Atoi(getenv("PR_NUMBER"))
	if err != nil || pr < 1 {
		return xerrors.Wrapf(errUsage, "PR_NUMBER=%q", getenv("PR_NUMBER"))
	}
	head := getenv("HEAD_SHA")
	if !ghactions.FullSHA.MatchString(head) {
		return xerrors.Wrapf(errUsage, "HEAD_SHA=%q は完全な SHA ではありません", head)
	}
	branch := getenv("BASE_REF")
	env, ok := envOf(b, branch)
	if !ok {
		return xerrors.Wrapf(errUsage, "BASE_REF=%q は env を持つデプロイブランチではありません", branch)
	}
	o, err := gate(a, git, dir, tmp, branch, env, pr, head)
	text := report(pr, head, o)
	fmt.Fprint(out, text)
	errs := []error{err, appendFile(getenv("GITHUB_STEP_SUMMARY"), text)}
	if len(o.roots) > 0 {
		errs = append(errs, appendFile(getenv("GITHUB_OUTPUT"), outputs(o)))
	}
	return xerrors.Join(errs...)
}

// report は、受付の記録（機械の行と人の行）を組み立てます。機械の行の字面は、パッケージの説明のとおり。
func report(pr int, head string, o outcome) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "## egress の許可の受付（#%d、head %s）\n\n", pr, head)
	if o.tip != "" {
		fmt.Fprintf(&sb, "ℹ️ 基準の先頭: %s\n", o.tip)
	}
	if o.ev.run != 0 {
		fmt.Fprintf(&sb, "ℹ️ 先頭の apply: run %d・attempt %d（status %s）\n", o.ev.run, o.ev.attempt, o.ev.status)
	}
	if o.treesRead {
		fmt.Fprintf(&sb, "promotion-egress: base_wired %t\n", o.wired)
	}
	if o.pullsRead {
		fmt.Fprintf(&sb, "promotion-egress: open_pulls %d\n", o.openPulls)
	}
	for _, v := range o.roots {
		mark := "ok"
		switch {
		case len(v.reasons) > 0:
			mark = "reject"
		case v.rule == ruleNone:
			mark = "unjudged"
		}
		fmt.Fprintf(&sb, "promotion-egress: %s %s %s %s\n", v.dir, v.state, v.rule, mark)
		fmt.Fprintf(&sb, "ℹ️ %s: 証拠 %s・条件 %s・照らした job %d・要る宛先 %d\n", v.dir, v.state, v.rule, v.jobs, v.hosts)
		for _, r := range v.reasons {
			fmt.Fprintf(&sb, "❌ %s: %s\n", v.dir, r)
		}
	}
	return sb.String()
}

// outputs は、GITHUB_OUTPUT へ書く記録を組み立てます。
func outputs(o outcome) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "base_tip=%s\napply_run_id=%d\napply_run_attempt=%d\nbase_wired=%t\n", o.tip, o.ev.run, o.ev.attempt, o.wired)
	for _, v := range o.roots {
		fmt.Fprintf(&sb, "%s=%s\n%s_rule=%s\n", v.kind, v.state, v.kind, v.rule)
	}
	if o.pullsRead {
		fmt.Fprintf(&sb, "open_pulls=%d\n", o.openPulls)
	}
	return sb.String()
}

// appendFile は、path（空なら何もしない）へ text を足します。
func appendFile(path, text string) error {
	if path == "" {
		return nil
	}
	f, err := os.OpenFile(filepath.Clean(path), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return xerrors.Wrapf(errWrite, "%s: %v", path, err)
	}
	if _, err := f.WriteString(text); err != nil {
		_ = f.Close()
		return xerrors.Wrapf(errWrite, "%s: %v", path, err)
	}
	if err := f.Close(); err != nil {
		return xerrors.Wrapf(errWrite, "%s: %v", path, err)
	}
	return nil
}
