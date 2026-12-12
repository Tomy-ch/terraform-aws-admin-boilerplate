// sandbox-reuse は、sandbox の apply の workflow の照合の job で、Pull Request の head の commit について、ADR-0601 決定4 の
// 信頼できる成功（同じ完全な SHA の木を sandbox へ実際に apply し、その後に CI が sandbox への apply を始めていないもの）を
// 探す。読むのは Actions の記録だけである（deployment の status が指す job、その run の attempt と job の一覧、apply の
// step の名前が持つ Pull Request の番号の Pull Request）。check の名前は読まない。
//
// 結果は GITHUB_OUTPUT へ書く。decision は apply の job が読む指示で、observed は照合の結果（reuse・none・unreadable）。
// reuseEnabled が偽の間は観察だけで、decision は常に apply である。そのとき記録を読み切れなくても失敗にせず、observed に
// unreadable と書く。reuseEnabled が真なら、成功元を特定したときだけ decision を reuse にし、読み切れなければ失敗する。
//
// 入力は環境変数で受ける: GH_TOKEN・GITHUB_REPOSITORY・GITHUB_REPOSITORY_ID・HEAD_SHA・GITHUB_OUTPUT・GITHUB_STEP_SUMMARY。
// 宣言（branches.json）は作業ディレクトリ（Pull Request の base の commit）から読む。
//
// 終了コードは、照合を終えたときが 0、入力が誤っているか読み切れない（reuseEnabled が真のとき）ときが 1。
package main

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// reuseEnabled は、照合の結果で apply を省くか。偽の間は観察だけで、常に apply する（.github/workflows/README.md の
// 「sandbox の apply の job」の移行）。
const reuseEnabled = false

const apiRoot = "https://api.github.com"

var (
	errUsage = xerrors.New("入力が誤っています")
	errWrite = xerrors.New("出力先に書けません")
)

func main() {
	log.SetFlags(0)
	g := httpGetter{client: &http.Client{Timeout: apiTimeout}, token: os.Getenv("GH_TOKEN"), deadline: time.Now().Add(budget)}
	if err := run(os.Getenv, g, apiRoot, ".", reuseEnabled, os.Stdout); err != nil {
		log.Printf("❌ sandbox-reuse: %v", err)
		os.Exit(1)
	}
}

func run(getenv func(string) string, g getter, root, dir string, enabled bool, out io.Writer) error {
	in, output, summary, err := readInput(getenv, dir)
	if err != nil {
		return err
	}
	a := api{g: g, base: root + "/repos/" + in.repo}
	res, verr := verify(a, in)
	lines := decide(res, verr, enabled)
	if verr != nil && enabled {
		_ = write(summary, render(lines, res.reason, verr), out)
		return verr
	}
	if err := writeOutput(output, lines); err != nil {
		return err
	}
	return write(summary, render(lines, res.reason, verr), out)
}

// readInput は、環境変数と宣言から照合の入力を読みます。
func readInput(getenv func(string) string, dir string) (input, string, string, error) {
	repo, idText, sha := getenv("GITHUB_REPOSITORY"), getenv("GITHUB_REPOSITORY_ID"), getenv("HEAD_SHA")
	output, summary := getenv("GITHUB_OUTPUT"), getenv("GITHUB_STEP_SUMMARY")
	if getenv("GH_TOKEN") == "" {
		return input{}, "", "", xerrors.Wrap(errUsage, "GH_TOKEN がありません")
	}
	if strings.Count(repo, "/") != 1 || strings.HasPrefix(repo, "/") || strings.HasSuffix(repo, "/") {
		return input{}, "", "", xerrors.Wrapf(errUsage, "GITHUB_REPOSITORY=%q", repo)
	}
	id, err := strconv.ParseInt(idText, 10, 64)
	if err != nil || id <= 0 {
		return input{}, "", "", xerrors.Wrapf(errUsage, "GITHUB_REPOSITORY_ID=%q", idText)
	}
	if !fullSHA.MatchString(sha) {
		return input{}, "", "", xerrors.Wrapf(errUsage, "HEAD_SHA=%q は完全な SHA ではありません", sha)
	}
	if output == "" {
		return input{}, "", "", xerrors.Wrap(errUsage, "GITHUB_OUTPUT がありません")
	}
	b, err := branchdecl.Read(filepath.Join(dir, branchdecl.File))
	if err != nil {
		return input{}, "", "", err
	}
	return input{repo: repo, repoID: id, headSHA: sha, branches: b}, output, summary, nil
}

// decide は、照合の結果を GITHUB_OUTPUT の行にします。
func decide(res outcome, verr error, enabled bool) []string {
	switch {
	case verr != nil:
		return []string{"decision=apply", "observed=unreadable"}
	case !res.found:
		return []string{"decision=apply", "observed=none"}
	}
	decision := "apply"
	if enabled {
		decision = "reuse"
	}
	s := res.src
	return []string{
		"decision=" + decision,
		"observed=reuse",
		fmt.Sprintf("source-run=%d", s.runID),
		fmt.Sprintf("source-attempt=%d", s.attempt),
		"source-sha=" + s.sha,
		fmt.Sprintf("source-pr=%d", s.pr),
		fmt.Sprintf("source-identity-job=%d", s.identity),
		fmt.Sprintf("source-workload-job=%d", s.workload),
	}
}

// render は、照合の結果の要約を組みます。値は出力と同じ行と、成功が無い理由か読めない理由である。
func render(lines []string, reason string, verr error) string {
	var b strings.Builder
	b.WriteString("## sandbox の apply の照合\n\n")
	for _, l := range lines {
		fmt.Fprintf(&b, "- `%s`\n", l)
	}
	switch {
	case verr != nil:
		fmt.Fprintf(&b, "\n⚠️ 記録を読み切れません: %v\n", verr)
	case reason != "":
		fmt.Fprintf(&b, "\nℹ️ 有効な成功はありません: %s\n", reason)
	}
	return b.String()
}

func writeOutput(path string, lines []string) error {
	f, err := os.OpenFile(filepath.Clean(path), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return xerrors.Wrapf(errWrite, "%s: %v", path, err)
	}
	defer func() { _ = f.Close() }()
	for _, l := range lines {
		if _, err := fmt.Fprintln(f, l); err != nil {
			return xerrors.Wrapf(errWrite, "%s: %v", path, err)
		}
	}
	return nil
}

// write は、要約を out と summary（空でなければ）へ書きます。
func write(summary, text string, out io.Writer) error {
	fmt.Fprint(out, text)
	if summary == "" {
		return nil
	}
	f, err := os.OpenFile(filepath.Clean(summary), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return xerrors.Wrapf(errWrite, "%s: %v", summary, err)
	}
	defer func() { _ = f.Close() }()
	if _, err := fmt.Fprint(f, text); err != nil {
		return xerrors.Wrapf(errWrite, "%s: %v", summary, err)
	}
	return nil
}
