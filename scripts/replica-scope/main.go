// replica-scope は、実環境テストの複製（terraform-test-sandbox.yaml）を走らせる use case を選びます（ADR-0401 決定8）。
// 比べる相手は、検証が最後に成功した run の head の木で、その木と HEAD の木のあいだで、use case の資源の宣言か依存
// （resource・module・data の block、depends_on、module の source、count と for_each の有無）が変わった use case を選ぶ。
//
//	replica-scope base -sha <SHA> -out <dir>
//	replica-scope compare -base <base の hcl-input.json> -head <HEAD の hcl-input.json> -base-decls <dir> -head-decls <dir> -out <file>
//	replica-scope all -decls <dir> -out <file>
//	replica-scope pick -out <file>
//	replica-scope publish -in <file>
//
// base は、手元に在る commit の usecases・modules・期待残存の宣言を data として取り出す（fetch しない。無ければ落とす）。
// compare は、HEAD の期待残存の宣言の在る use case のうち、宣言か依存の変わった use case の名前を JSON の配列で書く。
// modules の宣言か依存が変われば、すべての use case を選ぶ。base に宣言の無い use case も選ぶ。all は、比べずにすべての
// use case を書く（手動の起動と、比べる相手を決められない起動）。どれも、読めない入力は落とし、配列を書かない。
// pick は、push の起動のとき、この workflow が同じブランチで最後に成功した run の head の SHA を、Actions の REST から読んで
// 書く（GH_TOKEN・GITHUB_EVENT_NAME・GITHUB_REPOSITORY・GITHUB_REF_NAME）。REST を読めなければ警告して空を書き（全件）、
// デフォルトブランチでないブランチへの push は落とす。publish は、選んだ配列を GITHUB_OUTPUT の targets へ書く。
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"maps"
	"os"
	"os/exec"
	"path"
	"regexp"
	"slices"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/gitenv"
	"terraform-aws-boilerplate/scripts/lib/gittree"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// declDir は、期待残存の宣言の置き場。宣言の在る use case が、複製の実環境テストを持つ use case である。
const declDir = "scripts/replica-test/expected"

var (
	errUsage = xerrors.New("使い方: replica-scope base -sha <SHA> -out <dir> | compare -base <json> -head <json> -base-decls <dir> -head-decls <dir> -out <file> | all -decls <dir> -out <file> | pick -out <file> | publish -in <file>")
	errBase  = xerrors.New("比べる相手の commit を、手元の commit として読めません")
	errGit   = xerrors.New("git が失敗しました")
	errInput = xerrors.New("比べる入力を読めません")

	shaPattern     = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)
	usecasePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)
)

// treePaths は、base が取り出す木の範囲。
var treePaths = []string{"usecases", "modules", declDir}

// gitFunc の戻り値のバイト列は Git の標準出力です。
type gitFunc func(env []string, args ...string) ([]byte, error)

func main() {
	log.SetFlags(0)

	if err := run(os.Args[1:], os.Environ(), execGit, os.Stdout); err != nil {
		log.Fatalf("❌ replica-scope: %v", err)
	}
}

func run(args, environ []string, git gitFunc, out io.Writer) error {
	if len(args) == 0 {
		return errUsage
	}

	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	values := map[string]*string{}
	for _, name := range map[string][]string{
		"base": {"sha", "out"}, "compare": {"base", "head", "base-decls", "head-decls", "out"}, "all": {"decls", "out"},
		"pick": {"out"}, "publish": {"in"},
	}[args[0]] {
		values[name] = fs.String(name, "", "")
	}

	if len(values) == 0 || fs.Parse(args[1:]) != nil || fs.NArg() != 0 {
		return errUsage
	}

	for _, v := range values {
		if *v == "" {
			return errUsage
		}
	}

	switch args[0] {
	case "base":
		return base(environ, git, *values["sha"], *values["out"], out)
	case "compare":
		return compare(*values["base"], *values["head"], *values["base-decls"], *values["head-decls"], *values["out"], out)
	case "pick":
		return pick(getenvOf(environ), httpGet(getenvOf(environ)("GH_TOKEN")), *values["out"], out)
	case "publish":
		return publish(getenvOf(environ), *values["in"], out)
	}

	usecases, err := declared(*values["decls"])
	if err != nil {
		return err
	}

	return write(*values["out"], usecases, "比べずに、すべての use case", out)
}

// getenvOf は、`名前=値` の並び environ を読む getenv を返します。
func getenvOf(environ []string) func(string) string {
	return func(name string) string {
		for _, kv := range environ {
			if k, v, ok := strings.Cut(kv, "="); ok && k == name {
				return v
			}
		}

		return ""
	}
}

// base は、手元に在る commit sha の treePaths を dir へ取り出します。
func base(environ []string, git gitFunc, sha, dir string, out io.Writer) error {
	if !shaPattern.MatchString(sha) {
		return xerrors.Wrap(errUsage, "-sha が SHA の形でない")
	}

	env, err := gitenv.Env(environ)
	if err != nil {
		return xerrors.Wrap(errGit, err.Error())
	}

	if _, err := git(env, "cat-file", "-e", sha+"^{commit}"); err != nil {
		return xerrors.Wrapf(errBase, "%s が手元に無い: %v", sha, err)
	}

	archive, err := git(env, append([]string{"archive", sha, "--"}, treePaths...)...)
	if err != nil {
		return xerrors.Wrapf(errGit, "git archive %s: %v", sha, err)
	}

	if err := gittree.Untar(archive, dir); err != nil {
		return err
	}

	_, err = fmt.Fprintf(out, "✅ replica-scope base: %s の木を %s へ取り出しました\n", sha, dir)

	return xerrors.Wrap(err, "出力")
}

// compare は、HEAD の期待残存の宣言の在る use case のうち、宣言か依存が変わったものを outPath へ書きます。
func compare(basePath, headPath, baseDecls, headDecls, outPath string, out io.Writer) error {
	baseDoc, err := readDoc(basePath)
	if err != nil {
		return err
	}

	headDoc, err := readDoc(headPath)
	if err != nil {
		return err
	}

	usecases, err := declared(headDecls)
	if err != nil {
		return err
	}

	before, err := declared(baseDecls)
	if err != nil {
		return err
	}

	bs, hs := signatures(baseDoc), signatures(headDoc)

	if !maps.Equal(bs[modulesScope], hs[modulesScope]) {
		return write(outPath, usecases, "modules の宣言か依存が変わったので、すべての use case", out)
	}

	var chosen []string

	for _, u := range usecases {
		if !slices.Contains(before, u) || !maps.Equal(bs[u], hs[u]) {
			chosen = append(chosen, u)
		}
	}

	return write(outPath, chosen, "宣言か依存の変わった use case", out)
}

// modulesScope は、signatures の、modules の下の block の鍵。
const modulesScope = "modules/"

type doc struct {
	Files *[]struct {
		Path string `json:"path"`
	} `json:"files"`
	Blocks *[]block `json:"blocks"`
}

type block struct {
	File       string   `json:"file"`
	Type       string   `json:"type"`
	Labels     []string `json:"labels"`
	Attributes []struct {
		Path   string          `json:"path"`
		Parent int             `json:"parent"`
		Expr   json.RawMessage `json:"expr"`
		Refs   []struct {
			Root  string          `json:"root"`
			Steps json.RawMessage `json:"steps"`
		} `json:"refs"`
	} `json:"attributes"`
}

// readDoc は、hcl-input の JSON を読みます。欄が欠けるか、ファイルが0件か、file と type の無い block が在れば errInput に
// する —— 種別を読めない block は signatures が数えず、両側がその形なら変化0件として成功する。
func readDoc(p string) (doc, error) {
	raw, err := os.ReadFile(p) //nolint:gosec // G304: make の入口が渡す、hcl-input の出力の置き場のファイル
	if err != nil {
		return doc{}, xerrors.Wrap(errInput, err.Error())
	}

	var d doc
	if err := json.Unmarshal(raw, &d); err != nil || d.Files == nil || d.Blocks == nil || len(*d.Files) == 0 {
		return doc{}, xerrors.Wrapf(errInput, "%s が hcl-input の JSON の形でない", p)
	}

	for i, b := range *d.Blocks {
		if b.File == "" || b.Type == "" {
			return doc{}, xerrors.Wrapf(errInput, "%s の %d 番目の block に file か type が無い", p, i)
		}
	}

	return d, nil
}

// declared は、期待残存の宣言の置き場 dir の `<use case>.json` の use case を、名前の順に返します。0件か、名前の形に
// 当たらない .json が在れば errInput にする。
func declared(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, xerrors.Wrap(errInput, err.Error())
	}

	var out []string

	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".json")
		if e.IsDir() || !ok {
			continue
		}

		if !usecasePattern.MatchString(name) {
			return nil, xerrors.Wrapf(errInput, "宣言の名前が use case の形でない: %s", e.Name())
		}

		out = append(out, name)
	}

	if len(out) == 0 {
		return nil, xerrors.Wrapf(errInput, "%s に宣言が無い", dir)
	}

	slices.Sort(out)

	return out, nil
}

// scopeOf は、ファイル f が属する比べる範囲（use case の名前か modulesScope）を返します。use case の README・docs・
// reference と、tests の下のうち複製の fixture（tests/integration/replica）でないものは、どこにも属さない。
func scopeOf(f string) (string, bool) {
	if strings.HasPrefix(f, modulesScope) {
		return modulesScope, !strings.Contains(f, "/tests/")
	}

	rest, ok := strings.CutPrefix(f, "usecases/")
	if !ok {
		return "", false
	}

	usecase, inner, ok := strings.Cut(rest, "/")
	if !ok || strings.HasPrefix(inner, "docs/") || strings.HasPrefix(inner, "reference/") {
		return "", false
	}

	if strings.HasPrefix(inner, "tests/") && !strings.HasPrefix(inner, "tests/integration/replica/") {
		return "", false
	}

	return usecase, true
}

// signatures は、範囲ごとに、resource・module・data の block の、宣言と依存の字面（block の鍵 → count と for_each の
// 有無・module の source・depends_on の参照）を返します。同じ鍵の block が複数在れば（override のファイル）、すべての
// 字面をファイルの順につなぐ —— 1つだけを残すと、元の block の変化を落とす。
func signatures(d doc) map[string]map[string]string {
	out := map[string]map[string]string{}

	for _, b := range *d.Blocks {
		if b.Type != "resource" && b.Type != "module" && b.Type != "data" {
			continue
		}

		scope, ok := scopeOf(b.File)
		if !ok {
			continue
		}

		if out[scope] == nil {
			out[scope] = map[string]string{}
		}

		key := path.Dir(b.File) + " " + b.Type + " " + strings.Join(b.Labels, ".")
		if prev, ok := out[scope][key]; ok {
			out[scope][key] = prev + " | " + signature(b)
		} else {
			out[scope][key] = signature(b)
		}
	}

	return out
}

func signature(b block) string {
	var parts []string

	for _, a := range b.Attributes {
		if a.Parent != -1 {
			continue
		}

		switch a.Path {
		case "count", "for_each":
			parts = append(parts, a.Path)
		case "source":
			if b.Type == "module" {
				parts = append(parts, "source="+string(bytes.TrimSpace(a.Expr)))
			}
		case "depends_on":
			// 段は種類・名前・添字の形と値を持つ hcl-input の字面のまま比べる（module.x[0] と module.x[1] を分ける）。
			for _, r := range a.Refs {
				parts = append(parts, "depends_on="+r.Root+string(bytes.TrimSpace(r.Steps)))
			}
		}
	}

	slices.Sort(parts)

	return strings.Join(parts, " ")
}

// write は、use case の名前の JSON の配列を outPath へ書き、何を選んだかを出します。
func write(outPath string, usecases []string, why string, out io.Writer) error {
	if usecases == nil {
		usecases = []string{}
	}

	raw, err := json.Marshal(usecases)
	if err != nil {
		return xerrors.Wrap(errInput, err.Error())
	}

	if err := os.WriteFile(outPath, append(raw, '\n'), 0o600); err != nil { //nolint:gosec // G703: make の入口が渡す、この道具の出力の置き場
		return xerrors.Wrap(errInput, err.Error())
	}

	_, err = fmt.Fprintf(out, "✅ replica-scope: %s（%d 件）: %s\n", why, len(usecases), strings.Join(usecases, " "))

	return xerrors.Wrap(err, "出力")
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
