// promotion-lock は、admin のデプロイブランチへの昇格を1件ずつ受け付けます（ADR-0603 決定40〜42、ADR-0601
// 決定19）。
//
//	promotion-lock gate
//	    deploy-source-check-admin で、Pull Request の base の commit のコードを使って走らせる。受付が通ると、評価した組を
//	    GITHUB_OUTPUT と PROMOTION_LOCK_FILE に書く。後者は workflow が artifact として保存する。
//	    入力: GH_TOKEN・GITHUB_REPOSITORY・BASE_REF・BASE_SHA・HEAD_SHA・PR_NUMBER・GITHUB_OUTPUT・PROMOTION_LOCK_FILE・
//	    GITHUB_STEP_SUMMARY（任意）
//
//	promotion-lock merge-check --pr <番号> --head <SHA>
//	    admin への merge の直前に、受付の組が今も成り立つかを照らす。入力: GH_TOKEN・GITHUB_REPOSITORY
//
//	promotion-lock contract
//	    リリース線への Pull Request の互換の検査が、デプロイブランチの先頭のコードで走らせる。受付が GitHub で探す workflow・
//	    job・artifact・run-name の形と、gate が GITHUB_OUTPUT へ書く鍵を、`promotion-lock: contract <種類> <workflow> <値>` の
//	    行で出す。種類は job（job の名前）・artifact-file（artifact の中のファイル）・artifact-name（upload の name の式）・
//	    run-name（承認の workflow の run-name の式）・output（鍵）。値は行の残り全体で、空白を含みうる。GitHub にも宣言にも
//	    触れない。入力: 無し
//
// 宣言（branches.json と .github/CODEOWNERS）は作業ディレクトリから読む。終了コードは、受け付けるときが 0、受け付けない
// ときが 1、入力が誤っているか読み切れないときが 2。
package main

import (
	"bufio"
	"encoding/json"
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

const (
	apiRoot       = "https://api.github.com"
	codeownersRel = ".github/CODEOWNERS"
)

// activeWindow は、M4 で状態を絞らずに読む apply の run の作成の幅。GitHub の文書の workflow の run の実行の上限に合わせた
// 値で、上限が実際にこの値であることは確かめていない。それより前に作られた run の再実行は、状態ごとの問いだけが拾う
// （ADR-0603 の保証範囲の「保証しないこと」）。
const activeWindow = 35 * 24 * time.Hour

// apiTimeout は、GitHub の REST への1回の要求の上限。budget は判定全体の上限で、出所の検査の job の timeout-minutes より短くする。
const (
	apiTimeout = 30 * time.Second
	budget     = 4 * time.Minute
)

var (
	errUsage = xerrors.New("入力が誤っています")
	errWrite = xerrors.New("出力先に書けません")
	// ownerToken は、CODEOWNERS の所有者の欄（team を含まない個人）。
	ownerToken = regexp.MustCompile(`^@([A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?)$`)
	repoName   = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
)

func main() {
	log.SetFlags(0)
	g := ghactions.HTTPGetter{Client: &http.Client{Timeout: apiTimeout}, Token: os.Getenv("GH_TOKEN"), Deadline: time.Now().Add(budget)}
	os.Exit(run(os.Args[1:], os.Getenv, g, apiRoot, ".", time.Now, os.Stdout))
}

func run(args []string, getenv func(string) string, g getter, root, dir string, now func() time.Time, out io.Writer) int {
	err := dispatch(args, getenv, g, root, dir, now, out)
	switch {
	case err == nil:
		return 0
	case xerrors.Is(err, errLock):
		fmt.Fprintf(out, "❌ promotion-lock: %v\n", err)
		return 1
	default:
		fmt.Fprintf(out, "❌ promotion-lock: %v\n", err)
		return 2
	}
}

func dispatch(args []string, getenv func(string) string, g getter, root, dir string, now func() time.Time, out io.Writer) error {
	if len(args) == 0 {
		return xerrors.Wrap(errUsage, "subcommand（gate・merge-check・contract）がありません")
	}
	if args[0] == "contract" {
		return runContract(args[1:], out)
	}
	if getenv("GH_TOKEN") == "" {
		return xerrors.Wrap(errUsage, "GH_TOKEN がありません")
	}
	repo := getenv("GITHUB_REPOSITORY")
	if !repoName.MatchString(repo) {
		return xerrors.Wrapf(errUsage, "GITHUB_REPOSITORY=%q", repo)
	}
	branch, owner, err := declarations(dir)
	if err != nil {
		return err
	}
	a := ghactions.NewAPI(g, root, repo)
	switch args[0] {
	case "gate":
		return runGate(a, args[1:], getenv, branch, owner, out)
	case "merge-check":
		return runMergeCheck(a, args[1:], branch, owner, now, out)
	default:
		return xerrors.Wrapf(errUsage, "subcommand %q を知りません", args[0])
	}
}

// declarations は、admin のデプロイブランチの名前と、CODEOWNERS のただ1人の所有者を読みます。
func declarations(dir string) (string, string, error) {
	b, err := branchdecl.Read(filepath.Join(dir, branchdecl.File))
	if err != nil {
		return "", "", err
	}
	d, ok := b.DeployForEnv(lockEnv)
	if !ok {
		return "", "", xerrors.Wrapf(errUsage, "%s に env %s のデプロイブランチがありません", branchdecl.File, lockEnv)
	}
	owner, err := soleOwner(filepath.Join(dir, codeownersRel))
	if err != nil {
		return "", "", err
	}
	return d.Branch, owner, nil
}

// pathErrFormat は、読めないか書けないパスと、その理由を添える形。
const pathErrFormat = "%s: %v"

// soleOwner は、CODEOWNERS の所有者の欄がすべて同じ1人の個人であるとき、その login を返します。
func soleOwner(path string) (string, error) {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return "", xerrors.Wrapf(errUsage, pathErrFormat, path, err)
	}
	defer func() { _ = f.Close() }()
	owners := map[string]bool{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) == 0 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		if len(fields) < 2 {
			return "", xerrors.Wrapf(errUsage, "%s: 所有者の無い行があります: %q", path, sc.Text())
		}
		for _, o := range fields[1:] {
			m := ownerToken.FindStringSubmatch(o)
			if m == nil {
				return "", xerrors.Wrapf(errUsage, "%s: 個人の所有者でない欄 %q があります", path, o)
			}
			owners[m[1]] = true
		}
	}
	if err := sc.Err(); err != nil {
		return "", xerrors.Wrapf(errUsage, pathErrFormat, path, err)
	}
	if len(owners) != 1 {
		return "", xerrors.Wrapf(errUsage, "%s の所有者が1人ではありません（%d 人）", path, len(owners))
	}
	for o := range owners {
		return o, nil
	}
	return "", nil
}

func runGate(a api, args []string, getenv func(string) string, branch, owner string, out io.Writer) error {
	if len(args) != 0 {
		return xerrors.Wrapf(errUsage, "gate は引数を取りません: %v", args)
	}
	if getenv("BASE_REF") != branch {
		return xerrors.Wrapf(errUsage, "BASE_REF=%q は %s ではありません", getenv("BASE_REF"), branch)
	}
	pr, err := strconv.Atoi(getenv("PR_NUMBER"))
	if err != nil || pr < 1 {
		return xerrors.Wrapf(errUsage, "PR_NUMBER=%q", getenv("PR_NUMBER"))
	}
	base, head := getenv("BASE_SHA"), getenv("HEAD_SHA")
	if !fullSHA.MatchString(base) || !fullSHA.MatchString(head) {
		return xerrors.Wrapf(errUsage, "BASE_SHA=%q・HEAD_SHA=%q は完全な SHA ではありません", base, head)
	}
	output, file := getenv("GITHUB_OUTPUT"), getenv("PROMOTION_LOCK_FILE")
	if output == "" || file == "" {
		return xerrors.Wrap(errUsage, "GITHUB_OUTPUT と PROMOTION_LOCK_FILE が要ります")
	}
	v, err := gate(a, request{branch: branch, owner: owner, pr: pr, head: head, base: base})
	if err != nil {
		_ = appendFile(getenv("GITHUB_STEP_SUMMARY"), fmt.Sprintf("## admin への昇格の受付\n\n❌ %v\n", err))
		return err
	}
	data, err := json.Marshal(v)
	if err != nil {
		return xerrors.Wrapf(errWrite, "受付の組: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(filepath.Clean(file)), 0o750); err != nil {
		return xerrors.Wrapf(errWrite, pathErrFormat, file, err)
	}
	if err := os.WriteFile(filepath.Clean(file), append(data, '\n'), 0o600); err != nil {
		return xerrors.Wrapf(errWrite, pathErrFormat, file, err)
	}
	lines := outputLines(v)
	if err := appendFile(output, strings.Join(lines, "\n")+"\n"); err != nil {
		return err
	}
	text := "## admin への昇格の受付\n\n" + "- `" + strings.Join(lines, "`\n- `") + "`\n"
	fmt.Fprint(out, text)
	return appendFile(getenv("GITHUB_STEP_SUMMARY"), text)
}

func runMergeCheck(a api, args []string, branch, owner string, now func() time.Time, out io.Writer) error {
	fs := flag.NewFlagSet("merge-check", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	pr := fs.Int("pr", 0, "")
	head := fs.String("head", "", "")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || *pr < 1 || !fullSHA.MatchString(*head) {
		return xerrors.Wrapf(errUsage, "merge-check --pr <番号> --head <完全な SHA>: %v", args)
	}
	since := now().Add(-activeWindow).UTC().Format(time.RFC3339)
	v, err := mergeCheck(a, request{branch: branch, owner: owner, pr: *pr, head: *head, since: since})
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "✅ promotion-lock: #%d を merge してよい（%s）\n", v.PR, strings.Join(outputLines(v), " "))
	return nil
}

// runContract は、受付が GitHub で探す workflow・job・artifact・run-name の形と、gate が GITHUB_OUTPUT へ書く鍵を、
// `promotion-lock: contract <種類> ...` の行で出します。GitHub にも木にも触れない。
func runContract(args []string, out io.Writer) error {
	if len(args) != 0 {
		return xerrors.Wrapf(errUsage, "contract は引数を取りません: %v", args)
	}
	for _, line := range contractLines() {
		fmt.Fprintf(out, "promotion-lock: contract %s\n", line)
	}
	return nil
}

// contractLines は、runContract が出す行の本体。output の鍵は outputLines から取り、gate が書く鍵と別に持たない。
func contractLines() []string {
	lines := make([]string, 0, len(applyJobs)+4)
	for _, j := range applyJobs {
		lines = append(lines, "job "+applyWorkflow+" "+j)
	}
	lines = append(lines, "job "+gateWorkflow+" "+gateJob,
		"artifact-file "+gateWorkflow+" "+lockFile,
		"artifact-name "+gateWorkflow+" "+artifactNameExpr,
		"run-name "+recoveryWorkflow+" "+recoveryRunName)
	for _, kv := range outputLines(verdict{}) {
		k, _, _ := strings.Cut(kv, "=")
		lines = append(lines, "output "+gateWorkflow+" "+k)
	}
	return lines
}

func outputLines(v verdict) []string {
	return []string{
		fmt.Sprintf("pr=%d", v.PR),
		"head_sha=" + v.HeadSHA,
		"base_sha=" + v.BaseSHA,
		fmt.Sprintf("apply_run_id=%d", v.RunID),
		fmt.Sprintf("apply_run_attempt=%d", v.Attempt),
		"apply_head_sha=" + v.attemptRef.HeadSHA,
		"mode=" + v.Mode,
	}
}

// appendFile は、path（空なら何もしない）へ text を足します。
func appendFile(path, text string) error {
	if path == "" {
		return nil
	}
	f, err := os.OpenFile(filepath.Clean(path), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return xerrors.Wrapf(errWrite, pathErrFormat, path, err)
	}
	defer func() { _ = f.Close() }()
	if _, err := fmt.Fprint(f, text); err != nil {
		return xerrors.Wrapf(errWrite, pathErrFormat, path, err)
	}
	return nil
}
