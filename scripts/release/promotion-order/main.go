// promotion-order は、prd のデプロイブランチへの昇格を、先行のデプロイブランチ（develop か staging）がその head を先に
// apply できたときだけ受け付けます。
//
//	promotion-order gate
//	    deploy-source-check-prd で、Pull Request の base の commit のコードと宣言を使って走らせる。
//	    入力: GH_TOKEN・GITHUB_REPOSITORY・BASE_REF・HEAD_SHA・PR_NUMBER・GITHUB_STEP_SUMMARY（任意）・GITHUB_OUTPUT（任意）
//
//	promotion-order check --pr <番号> --head <SHA>
//	    merge の前に、今の応答で同じ判定を行う。Pull Request が open で、宛先が先行を持つデプロイブランチで、head が
//	    指定の SHA であることも確かめる。入力: GH_TOKEN・GITHUB_REPOSITORY
//
//	promotion-order contract
//	    リリース線への Pull Request の互換の検査が、デプロイブランチの先頭のコードで走らせる。宣言で先行を持つデプロイブランチ
//	    ごとに、受付が先行の apply を探す workflow と job の名前を `promotion-order: contract <宛先> <先行> <workflow> <job>` の行で
//	    出す。先行は作業ディレクトリの branches.json から決める（GitHub の認証と workflow のファイルは要らない）。入力: 無し
//
// 宣言（branches.json）と先行の apply の workflow の有無は作業ディレクトリから読む。先行ごとに
// `promotion-order: <branch> <ok|absent|running|failed|unknown>` の行を出し、Pull Request が問いと合わないときは
// `promotion-order: pr mismatch` を出す。最後に `promotion-order: verdict <accept|wait|stop|error>` を1行出す（accept は
// 受け付ける、wait は先行のどれかが absent か running、stop は先行がすべて failed か pr mismatch、error はそれ以外の失敗）。
// これらの形の行は merge のスクリプトが読むので、字面を変えない。make の入口を通すと終了コードは 0 と 2 に潰れるので、
// 呼び手は verdict の行で分ける。終了コードは、受け付けるときが 0、まだ受け付けない（すべて読めた）ときが 1、入力が
// 誤っているか、成立した先行が無く読み切れない先行があるときが 2。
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

	"scripts/lib/branchdecl"
	"scripts/lib/ghactions"
	"scripts/lib/xerrors"
)

const apiRoot = "https://api.github.com"

// apiTimeout は、GitHub の REST への1回の要求の上限。budget は判定全体の上限で、出所の検査の job の timeout-minutes より短くする。
const (
	apiTimeout = 30 * time.Second
	budget     = 4 * time.Minute
)

var (
	errWrite = xerrors.New("出力先に書けません")
	repoName = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
)

func main() {
	log.SetFlags(0)
	g := ghactions.HTTPGetter{Client: &http.Client{Timeout: apiTimeout}, Token: os.Getenv("GH_TOKEN"), Deadline: time.Now().Add(budget)}
	os.Exit(run(os.Args[1:], os.Getenv, g, apiRoot, ".", os.Stdout))
}

func run(args []string, getenv func(string) string, g ghactions.Getter, root, dir string, out io.Writer) int {
	var buf strings.Builder
	err := dispatch(args, getenv, g, root, dir, io.MultiWriter(out, &buf))
	if err != nil {
		fmt.Fprintf(out, "❌ promotion-order: %v\n", err)
	}
	fmt.Fprintf(out, "promotion-order: verdict %s\n", verdict(err, buf.String()))
	switch {
	case err == nil:
		return 0
	case xerrors.Is(err, errOrder):
		return 1
	default:
		return 2
	}
}

// verdict は、判定の誤りと、出した先行ごとの行から、merge のスクリプトが読む結論を返します。
func verdict(err error, lines string) string {
	switch {
	case err == nil:
		return "accept"
	case !xerrors.Is(err, errOrder):
		return "error"
	case strings.Contains(lines, "promotion-order: pr mismatch\n"):
		return "stop"
	}
	for _, line := range strings.Split(lines, "\n") {
		f := strings.Fields(line)
		if len(f) == 3 && f[0] == "promotion-order:" && (f[2] == stateAbsent || f[2] == stateRunning) {
			return "wait"
		}
	}
	return "stop"
}

func dispatch(args []string, getenv func(string) string, g ghactions.Getter, root, dir string, out io.Writer) error {
	if len(args) == 0 {
		return xerrors.Wrap(errUsage, "subcommand（gate・check・contract）がありません")
	}
	if args[0] == "contract" {
		return runContract(dir, args[1:], out)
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
		return runGate(a, b, dir, args[1:], getenv, out)
	case "check":
		return runCheck(a, b, dir, args[1:], out)
	default:
		return xerrors.Wrapf(errUsage, "subcommand %q を知りません", args[0])
	}
}

// runContract は、先行を持つデプロイブランチごとに、受付が先行の apply を探す workflow と job の名前を出します。先行を持つ
// デプロイブランチが1つも無ければ誤り（照らすものが0件の契約を、互換の検査に成功と読ませない）。
func runContract(dir string, args []string, out io.Writer) error {
	if len(args) != 0 {
		return xerrors.Wrapf(errUsage, "contract は引数を取りません: %v", args)
	}
	b, err := branchdecl.Read(filepath.Join(dir, branchdecl.File))
	if err != nil {
		return xerrors.Wrap(errUsage, err.Error())
	}
	n := 0
	for _, base := range b.DeployNames() {
		if d, _ := b.DeployForBranch(base); len(d.After) == 0 {
			continue
		}
		ps, err := predecessorsOf(b, base)
		if err != nil {
			return err
		}
		for _, p := range ps {
			for _, j := range p.jobs {
				fmt.Fprintf(out, "promotion-order: contract %s %s %s %s\n", base, p.branch, p.workflow, j)
				n++
			}
		}
	}
	if n == 0 {
		return xerrors.Wrap(errUsage, "宣言に先行を持つデプロイブランチがありません")
	}
	return nil
}

func runGate(a ghactions.API, b branchdecl.Branches, dir string, args []string, getenv func(string) string, out io.Writer) error {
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
	ps, err := predecessors(b, getenv("BASE_REF"), dir)
	if err != nil {
		return err
	}
	ok, rs, err := decide(a, ps, head)
	text := report(pr, head, ok, rs, err)
	fmt.Fprint(out, text)
	if werr := appendFile(getenv("GITHUB_STEP_SUMMARY"), text); werr != nil && err == nil {
		return werr
	}
	if err != nil {
		return err
	}
	return appendFile(getenv("GITHUB_OUTPUT"), fmt.Sprintf("predecessor=%s\npredecessor_tip=%s\napply_run_id=%d\napply_run_attempt=%d\n", ok.branch, ok.tip, ok.run, ok.attempt))
}

func runCheck(a ghactions.API, b branchdecl.Branches, dir string, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	pr := fs.Int("pr", 0, "")
	head := fs.String("head", "", "")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || *pr < 1 || !ghactions.FullSHA.MatchString(*head) {
		return xerrors.Wrapf(errUsage, "check --pr <番号> --head <完全な SHA>: %v", args)
	}
	var p struct {
		State string `json:"state"`
		Head  struct {
			SHA string `json:"sha"`
		} `json:"head"`
		Base struct {
			Ref string `json:"ref"`
		} `json:"base"`
	}
	if err := a.One("/pulls/"+strconv.Itoa(*pr), &p); err != nil {
		return err
	}
	if p.State == "" || !ghactions.FullSHA.MatchString(p.Head.SHA) || p.Base.Ref == "" {
		return xerrors.Wrapf(ghactions.ErrAPI, "#%d の state・head・base を読めません（state %q、head %q、base %q）", *pr, p.State, p.Head.SHA, p.Base.Ref)
	}
	if d, ok := b.DeployForBranch(p.Base.Ref); p.State != "open" || p.Head.SHA != *head || !ok || len(d.After) == 0 {
		fmt.Fprintln(out, "promotion-order: pr mismatch")
		return xerrors.Wrapf(errOrder, "#%d が、先行を持つデプロイブランチを宛先にする open な、head %s の Pull Request ではありません（state %q、base %q、head %q）", *pr, *head, p.State, p.Base.Ref, p.Head.SHA)
	}
	ps, err := predecessors(b, p.Base.Ref, dir)
	if err != nil {
		return err
	}
	ok, rs, err := decide(a, ps, *head)
	fmt.Fprint(out, report(*pr, *head, ok, rs, err))
	return err
}

// report は、先行ごとの機械の行と人の行を組み立てます。機械の行の字面は、パッケージの説明のとおり。
func report(pr int, head string, ok result, rs []result, err error) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "## prd への昇格の受付（#%d、head %s）\n\n", pr, head)
	for _, r := range rs {
		fmt.Fprintf(&sb, "promotion-order: %s %s\n", r.branch, r.state)
		if r.reason != "" {
			fmt.Fprintf(&sb, "ℹ️ %s: %s\n", r.branch, r.reason)
		}
	}
	if err == nil {
		fmt.Fprintf(&sb, "✅ %s の先頭 %s の apply（run %d・attempt %d）で受け付けます\n", ok.branch, ok.tip, ok.run, ok.attempt)
	}
	return sb.String()
}

// pathErrFormat は、書けなかったパスと、その理由を添える形。
const pathErrFormat = "%s: %v"

// appendFile は、path（空なら何もしない）へ text を足します。
func appendFile(path, text string) error {
	if path == "" {
		return nil
	}
	f, err := os.OpenFile(filepath.Clean(path), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return xerrors.Wrapf(errWrite, pathErrFormat, path, err)
	}
	if _, err := f.WriteString(text); err != nil {
		_ = f.Close()
		return xerrors.Wrapf(errWrite, pathErrFormat, path, err)
	}
	if err := f.Close(); err != nil {
		return xerrors.Wrapf(errWrite, pathErrFormat, path, err)
	}
	return nil
}
