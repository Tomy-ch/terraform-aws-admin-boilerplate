// moved-check は、検査する commit（checkout した HEAD）の最初の親の木を、data として取り出します。ADR-0202 決定6 の
// moved・removed の検査（conftest/hcl/moved）が、取り出した木と HEAD の木を比べる。
//
//	moved-check base -out <dir>
//	moved-check bundle -doc <hcl-input.json> -counts <hcl-counts.json> -out <file>
//	moved-check envs -branches <branches.json> -out <file>
//
// bundle は、取り出した木の hcl-input の JSON と独立の数え（hcl-tally の hcl-counts.json）を、Conftest の data の鍵
// moved_base の下へまとめる。HEAD の木の JSON と鍵が重ならないように。envs は、デプロイブランチの宣言を lib/branchdecl で
// 読み、宣言された env を data の鍵 deploy_envs へ書く。root のディレクトリごと消えた env が宣言からも消えているかを、
// 検査が正本と同じ読み方の集合で決めるため。
//
// 親の commit は手元に在るものだけを使い、fetch しない（checkout の fetch-depth を2にして持たせる）。手元に無ければ、
// 比べる相手が無いので落とす。
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"regexp"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
	"terraform-aws-boilerplate/scripts/lib/gitenv"
	"terraform-aws-boilerplate/scripts/lib/gittree"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

var (
	errUsage  = xerrors.New("使い方: moved-check base -out <dir> | moved-check bundle -doc <file> -counts <file> -out <file> | moved-check envs -branches <file> -out <file>")
	errBundle = xerrors.New("比べる木の JSON をまとめられません")
	errEnvs   = xerrors.New("デプロイブランチの宣言から env の集合を作れません")
	errParent = xerrors.New("検査する commit の最初の親を、手元の commit として読めません")
	errGit    = xerrors.New("git が失敗しました")

	shaPattern = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)
)

var treePaths = []string{"usecases", "modules", "env"}

// gitFunc の戻り値のバイト列は Git の標準出力です。
type gitFunc func(env []string, args ...string) ([]byte, error)

func main() {
	log.SetFlags(0)

	if err := run(os.Args[1:], os.Environ(), execGit, os.Stdout); err != nil {
		log.Fatalf("❌ moved-check: %v", err)
	}
}

func run(args, environ []string, git gitFunc, out io.Writer) error {
	if len(args) > 0 && args[0] == "bundle" {
		fs := flag.NewFlagSet("bundle", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		doc := fs.String("doc", "", "")
		counts := fs.String("counts", "", "")
		target := fs.String("out", "", "")
		if err := fs.Parse(args[1:]); err != nil || fs.NArg() != 0 || *doc == "" || *counts == "" || *target == "" {
			return errUsage
		}

		return bundle(*doc, *counts, *target, out)
	}
	if len(args) > 0 && args[0] == "envs" {
		fs := flag.NewFlagSet("envs", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		branches := fs.String("branches", "", "")
		target := fs.String("out", "", "")
		if err := fs.Parse(args[1:]); err != nil || fs.NArg() != 0 || *branches == "" || *target == "" {
			return errUsage
		}

		return envs(*branches, *target, out)
	}
	if len(args) != 3 || args[0] != "base" || args[1] != "-out" || args[2] == "" {
		return errUsage
	}
	dir := args[2]

	env, err := gitenv.Env(environ)
	if err != nil {
		return xerrors.Wrap(errGit, err.Error())
	}

	sha, err := firstParent(env, git)
	if err != nil {
		return err
	}
	if _, err := git(env, "cat-file", "-e", sha+"^{commit}"); err != nil {
		return xerrors.Wrapf(errParent, "%s が手元に無い（checkout の fetch-depth を2にする）: %v", sha, err)
	}

	archive, err := git(env, append([]string{"archive", sha, "--"}, treePaths...)...)
	if err != nil {
		return xerrors.Wrapf(errGit, "git archive %s: %v", sha, err)
	}
	if err := gittree.Untar(archive, dir); err != nil {
		return err
	}

	_, err = fmt.Fprintf(out, "✅ moved-check base: 最初の親 %s の %s を %s へ取り出しました\n", sha, strings.Join(treePaths, "・"), dir)

	return xerrors.Wrap(err, "出力")
}

// firstParent は、浅い checkout でも HEAD のコミットヘッダから最初の親の SHA を読みます。親オブジェクトの有無は呼び出し側が確認します。
func firstParent(env []string, git gitFunc) (string, error) {
	raw, err := git(env, "cat-file", "-p", "HEAD")
	if err != nil {
		return "", xerrors.Wrapf(errGit, "git cat-file -p HEAD: %v", err)
	}

	sc := bufio.NewScanner(bytes.NewReader(raw))
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			break
		}
		if sha, ok := strings.CutPrefix(line, "parent "); ok {
			if !shaPattern.MatchString(sha) {
				return "", xerrors.Wrapf(errParent, "parent の行が SHA の形でない: %q", sha)
			}

			return sha, nil
		}
	}

	return "", xerrors.Wrap(errParent, "HEAD に parent の行が無い")
}

// bundle がまとめた入力の構造と件数は、conftest/hcl/moved/moved.rego が検証します。
func bundle(docPath, countsPath, outPath string, out io.Writer) error {
	var doc json.RawMessage
	if err := readJSON(docPath, &doc); err != nil {
		return err
	}
	var counts map[string]json.RawMessage
	if err := readJSON(countsPath, &counts); err != nil {
		return err
	}
	parsed, ok1 := counts["hcl_parsed_files"]
	blocks, ok2 := counts["hcl_block_counts"]
	if !ok1 || !ok2 {
		return xerrors.Wrapf(errBundle, "%s に hcl_parsed_files か hcl_block_counts がありません", countsPath)
	}
	raw, err := json.Marshal(map[string]any{"moved_base": map[string]json.RawMessage{
		"doc": doc, "hcl_parsed_files": parsed, "hcl_block_counts": blocks,
	}})
	if err != nil {
		return xerrors.Wrap(errBundle, err.Error())
	}
	if err := os.WriteFile(outPath, raw, 0o600); err != nil { //nolint:gosec // G703: make の入口が渡す、この道具の出力の置き場
		return xerrors.Wrap(errBundle, err.Error())
	}
	_, err = fmt.Fprintf(out, "✅ moved-check bundle: %s と %s を %s の moved_base へまとめました\n", docPath, countsPath, outPath)

	return xerrors.Wrap(err, "出力")
}

// envs は、branchesPath の宣言を branchdecl.Read で読み、env を持つデプロイブランチの env を、data の鍵 deploy_envs の
// 配列として outPath へ書きます。宣言が読めないか、env が1つも無ければ errEnvs です。
func envs(branchesPath, outPath string, out io.Writer) error {
	b, err := branchdecl.Read(branchesPath)
	if err != nil {
		return xerrors.Wrap(errEnvs, err.Error())
	}
	list := []string{}
	for _, d := range b.Deploy {
		if d.Env != "" {
			list = append(list, d.Env)
		}
	}
	if len(list) == 0 {
		return xerrors.Wrapf(errEnvs, "%s に env を持つデプロイブランチがありません", branchesPath)
	}
	raw, err := json.Marshal(map[string]any{"deploy_envs": list})
	if err != nil {
		return xerrors.Wrap(errEnvs, err.Error())
	}
	if err := os.WriteFile(outPath, raw, 0o600); err != nil { //nolint:gosec // G703: make の入口が渡す、この道具の出力の置き場
		return xerrors.Wrap(errEnvs, err.Error())
	}
	_, err = fmt.Fprintf(out, "✅ moved-check envs: %s の env %d 件を %s の deploy_envs へ書きました\n", branchesPath, len(list), outPath)

	return xerrors.Wrap(err, "出力")
}

func readJSON(path string, v any) error {
	raw, err := os.ReadFile(path) //nolint:gosec // G304: make の入口が渡す、この道具の出力の置き場のファイル
	if err != nil {
		return xerrors.Wrap(errBundle, err.Error())
	}
	if err := json.Unmarshal(raw, v); err != nil || raw == nil {
		return xerrors.Wrapf(errBundle, "%s を JSON として読めません", path)
	}

	return nil
}

func execGit(env []string, args ...string) ([]byte, error) {
	var stdout bytes.Buffer
	//nolint:gosec // 引数は本ファイルの固定の語と、shaPattern で確かめた SHA と、treePaths だけ
	cmd := exec.CommandContext(context.Background(), "git", args...)
	cmd.Env, cmd.Stdout, cmd.Stderr = env, &stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return nil, xerrors.Wrap(err, "git "+strings.Join(args, " "))
	}

	return stdout.Bytes(), nil
}
