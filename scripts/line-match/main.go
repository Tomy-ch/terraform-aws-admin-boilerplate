// line-match は、線への push の commit が、merge の前に gate が検査した木と同じ入力を持つかを照合します（線の照合の影の段）。
//
// 解いている問題:
//
// release 宛の Pull Request の gate と、merge の後の線の検証（ADR-0603 決定37）が、同じ木に同じ検査を2回走らせている。
// 線の検証を照合に置き換える前に、照合が成り立つ割合と、照合の証拠を実際に特定できるかを、判定を変えずに測る。
//
//   - evidence: gate の成功の後の job が、検査した commit（pull_request の merge ref の commit）・その第1親・それぞれの木の
//     OID と、run・attempt・Pull Request・base・head を JSON に書く
//   - match: 線の検証の job が、push の commit について、merge した Pull Request、その gate の run の最新の attempt、
//     証拠、木と第1親の木、再利用する検査の job の結果、定義を変える変更かを照らし、分類を JSON と判定の表に書く
//
// 木・親・差分は、どちらも GitHub の REST から読む（作業ツリーの git を起動しない）。影の段では、どちらも gate と line-gate
// の判定に使わない。match は、照合が成り立たないことを誤りにせず、分類として返す。
package main

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"terraform-aws-boilerplate/scripts/lib/ghactions"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

var (
	errUsage = xerrors.New("使い方が誤っています")
	errWrite = xerrors.New("出力先に書けません")
)

const (
	apiTimeout = 30 * time.Second
	apiBudget  = 10 * time.Minute
)

func main() {
	log.SetFlags(0)
	d := deps{getenv: os.Getenv, api: hostAPI, stdout: os.Stdout}
	if err := run(os.Args[1:], d); err != nil {
		log.Printf("❌ line-match: %v", err)
		os.Exit(1)
	}
}

// deps は、run が受ける不純な依存です。api は、REST の根とリポジトリと token から読み手を作る。
type deps struct {
	getenv func(string) string
	api    func(root, repo, token string) ghactions.API
	stdout io.Writer
}

func hostAPI(root, repo, token string) ghactions.API {
	g := ghactions.HTTPGetter{Client: &http.Client{Timeout: apiTimeout}, Token: token, Deadline: time.Now().Add(apiBudget)}
	return ghactions.NewAPI(g, root, repo)
}

func run(args []string, d deps) error {
	if len(args) == 0 {
		return xerrors.Wrap(errUsage, "line-match <evidence|match> [flags]")
	}
	switch args[0] {
	case "evidence":
		return runEvidence(args[1:], d)
	case "match":
		return runMatch(args[1:], d)
	}
	return xerrors.Wrapf(errUsage, "未知のサブコマンド %q", args[0])
}

// apiOf は、環境（GITHUB_API_URL・GITHUB_REPOSITORY・GH_TOKEN）から REST の読み手を作り、リポジトリの名前も返します。
func apiOf(d deps) (ghactions.API, string, error) {
	root, repo, token := d.getenv("GITHUB_API_URL"), d.getenv("GITHUB_REPOSITORY"), d.getenv("GH_TOKEN")
	if root == "" || repo == "" || token == "" {
		return ghactions.API{}, "", xerrors.Wrap(errUsage, "GITHUB_API_URL・GITHUB_REPOSITORY・GH_TOKEN が要ります")
	}
	return d.api(root, repo, token), repo, nil
}

// writeFile は、path へ本体を書きます。path が空なら何もしない。
func writeFile(path string, body []byte) error {
	if path == "" {
		return nil
	}
	if err := os.WriteFile(filepath.Clean(path), body, 0o600); err != nil {
		return xerrors.Wrapf(errWrite, "%s: %v", path, err)
	}
	return nil
}

// appendFile は、path へ本体を追記します（GITHUB_STEP_SUMMARY）。path が空なら何もしない。
func appendFile(path, body string) error {
	if path == "" {
		return nil
	}
	f, err := os.OpenFile(filepath.Clean(path), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return xerrors.Wrapf(errWrite, "%s: %v", path, err)
	}
	defer func() { _ = f.Close() }()
	if _, err := fmt.Fprint(f, body); err != nil {
		return xerrors.Wrapf(errWrite, "%s: %v", path, err)
	}
	return nil
}
