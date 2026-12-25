package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"scripts/lib/tfexec"
	"scripts/lib/toolrun"
	"scripts/lib/workdir"
	"scripts/lib/xerrors"
)

type toolFunc = toolrun.Func

const (
	stepInit   = "init"
	stepPlan   = "plan"
	stepVerify = "verify"
	// stepVerifyTimeout は、上限を超えた Rego のテストを実物の opa が返す形を、canary が極小の上限で確かめる段です。
	stepVerifyTimeout = "verify-timeout"
	stepConftest      = "conftest"
	stepDeprecated    = "deprecated"
)

// canaryTestTimeout は、canary の Rego のテストのケースごとの上限です。canary が確かめるのは、通るはずの木がこの上限で
// 落ちないことと、上限を超えたテストを opa が error で返すこと（stepVerifyTimeout）で、本走査の上限（policy.mk の
// POLICY_TEST_TIMEOUT）との一致は要りません。値がずれても canary の判定は変わりません。
const canaryTestTimeout = "60s"

const (
	// layoutDeclFile と layoutLayerFile は、Conftest の配置の中の Policy の宣言と層の宣言のファイルの名前です。
	layoutDeclFile  = "data.json"
	layoutLayerFile = "layer.json"
	// conftestDataFlag は、Conftest に data の文書を渡す引数です。
	conftestDataFlag = "--data"
)

// policyInput は、reference の root と宣言の env の root が Policy の入力を出す terraform test のファイルです。
const policyInput = "tests/policy-input.tftest.hcl"

// opa と provider-schema の段は canary だけが使い、buildCase が建てた配置を読みます。Conftest の段は canary と conftest
// サブコマンド（runApply）が使い、どちらも同じ配置（rego・data.json・layer.json・out/）を建てます。Rego のテストは宣言そのもの
// （rego/decl.json・layer-decl.json）に対して走り、canary が差し替えるのは適用の段の宣言（data.json・layer.json）だけです。
// opa test は木の直下の decl.json を data の root に読むので、make の起動と同じ形になります。
func command(ctx context.Context, dir string, env []string, step string, _ ...string) *exec.Cmd {
	var cmd *exec.Cmd
	switch step {
	case stepDeprecated:
		cmd = exec.CommandContext(ctx, "provider-schema", "plan-deprecated", "-out", "out/provider-schema.json", "-list", "out/plans.txt")
	case stepInit:
		cmd = exec.CommandContext(ctx, "terraform", "init", "-backend=false", "-input=false", "-lockfile=readonly")
	case stepPlan:
		cmd = exec.CommandContext(ctx, "terraform", "test", "-filter="+policyInput, "-json", "-verbose")
	case stepVerify:
		cmd = exec.CommandContext(ctx, "opa", "test", "rego", "layer-decl.json", "-f", "json", "--timeout", canaryTestTimeout)
	case stepVerifyTimeout:
		cmd = exec.CommandContext(ctx, "opa", "test", "rego", "layer-decl.json", "-f", "json", "--timeout", "1ns")
	default:
		cmd = exec.CommandContext(ctx, "conftest", "test", "--combine", "--all-namespaces", "--no-color", "-o", "json",
			"--policy", "rego", conftestDataFlag, layoutDeclFile, conftestDataFlag, layoutLayerFile, conftestDataFlag, "out/provider-schema.json", "out/inputs")
	}
	cmd.Dir = dir
	cmd.Env = env

	return cmd
}

// root は reference の root です。name はユースケースの名前、rel は走査の基点からの相対パスです。
type root struct {
	name string
	rel  string
	path string
}

// listRoots は、<base>/usecases/*/reference のディレクトリを名前の辞書順で返します。0件なら errNoInput、
// policy-input.tftest.hcl を持たない root があれば errFailed です。
func listRoots(base string) ([]root, error) {
	entries, err := os.ReadDir(filepath.Join(base, "usecases"))
	if err != nil && !xerrors.Is(err, fs.ErrNotExist) {
		return nil, xerrors.Wrapf(errRead, "%v", err)
	}
	var roots []root
	var missing []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		rel := "usecases/" + e.Name() + "/reference"
		p := filepath.Join(base, filepath.FromSlash(rel))
		if info, err := os.Stat(p); err != nil || !info.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(p, filepath.FromSlash(policyInput))); err != nil {
			missing = append(missing, p)

			continue
		}
		roots = append(roots, root{name: e.Name(), rel: rel, path: p})
	}
	if len(missing) > 0 {
		return nil, xerrors.Wrapf(errFailed, "%s を持たない reference の root: %s", policyInput, strings.Join(missing, " "))
	}
	if len(roots) == 0 && len(missing) == 0 {
		return nil, xerrors.Wrapf(errNoInput, "Policy の入力にする reference の root が0件です（%s/usecases/*/reference）", base)
	}

	return roots, nil
}

// envMockRoot は、宣言（policy_plan.env_mock_roots）の env の root の1件です。dir は走査の基点からの相対パス、
// namespaces は、結合した env の root の入力に掛ける package です。
type envMockRoot struct {
	Dir        string   `json:"dir"`
	Namespaces []string `json:"namespaces"`
}

var envRootName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// envNamespacePrefix は、env の root の入力にだけ掛ける package の名前の接頭辞です。この接頭辞の package は reference の
// 入力に掛けず、ほかの package は env の root の入力に掛けません。
const envNamespacePrefix = "plan.env_"

// readEnvMockRoots は、Policy の宣言の policy_plan.env_mock_roots を返します。宣言が無いか空か、名前が小文字・数字・
// ハイフンでないか、dir が基点の下の相対パスでないか、namespaces が空か envNamespacePrefix で始まらない要素があれば
// errFailed です。env の root の入力は結合して掛けるので、root ごとの namespaces の集合が違っても errFailed です。宣言が
// JSON でなければ errRead です。
func readEnvMockRoots(decl []byte) (map[string]envMockRoot, error) {
	var d struct {
		PolicyPlan struct {
			EnvMockRoots map[string]envMockRoot `json:"env_mock_roots"`
		} `json:"policy_plan"`
	}
	if err := json.Unmarshal(decl, &d); err != nil {
		return nil, xerrors.Wrapf(errRead, "Policy の宣言を解釈できません: %v", err)
	}
	roots := d.PolicyPlan.EnvMockRoots
	if len(roots) == 0 {
		return nil, xerrors.Wrap(errFailed, "宣言 policy_plan.env_mock_roots が無いか空です")
	}
	for _, name := range slices.Sorted(maps.Keys(roots)) {
		r := roots[name]
		if !envRootName.MatchString(name) || r.Dir == "" || !filepath.IsLocal(filepath.FromSlash(r.Dir)) ||
			len(r.Namespaces) == 0 || slices.ContainsFunc(r.Namespaces, func(ns string) bool { return !strings.HasPrefix(ns, envNamespacePrefix) || ns == envNamespacePrefix }) {
			return nil, xerrors.Wrapf(errFailed, "宣言 policy_plan.env_mock_roots[%q] は、小文字・数字・ハイフンの名前に、基点の下の相対パスの dir と、%s で始まる package の空でない namespaces を持ちません", name, envNamespacePrefix)
		}
	}
	var first []string
	for i, name := range slices.Sorted(maps.Keys(roots)) {
		ns := slices.Sorted(slices.Values(roots[name].Namespaces))
		if len(slices.Compact(slices.Clone(ns))) != len(ns) {
			return nil, xerrors.Wrapf(errFailed, "宣言 policy_plan.env_mock_roots[%q] の namespaces が重なっています", name)
		}
		if i == 0 {
			first = ns
		} else if !slices.Equal(first, ns) {
			return nil, xerrors.Wrap(errFailed, "宣言 policy_plan.env_mock_roots の root ごとの namespaces の集合がそろいません（入力を結合して掛けるため、すべての root に同じ package を並べます）")
		}
	}

	return roots, nil
}

// listEnvRoots は、宣言の env の root を名前の辞書順で返します。reference の root と名前が重なるか、ディレクトリか
// policy-input.tftest.hcl を持たない root があれば、すべて名指して errFailed です。
func listEnvRoots(base string, decl map[string]envMockRoot, reference []root) ([]root, error) {
	var roots []root
	var bad []string
	for _, name := range slices.Sorted(maps.Keys(decl)) {
		rel := decl[name].Dir
		p := filepath.Join(base, filepath.FromSlash(rel))
		switch {
		case slices.ContainsFunc(reference, func(r root) bool { return r.name == name }):
			bad = append(bad, name+"（reference の root と名前が重なる）")
		case !fileExists(filepath.Join(p, filepath.FromSlash(policyInput))):
			bad = append(bad, name+"（"+p+" に "+policyInput+" が無い）")
		default:
			roots = append(roots, root{name: name, rel: rel, path: p})
		}
	}
	if len(bad) > 0 {
		return nil, xerrors.Wrapf(errFailed, "Policy の入力にできない env の root: %s", strings.Join(bad, " "))
	}

	return roots, nil
}

func fileExists(p string) bool {
	info, err := os.Stat(p)

	return err == nil && info.Mode().IsRegular()
}

func errorMessages(jsonl []byte) []string {
	var msgs []string
	sc := bufio.NewScanner(bytes.NewReader(jsonl))
	sc.Buffer(make([]byte, 0, 64*1024), 64*1024*1024)
	for sc.Scan() {
		var line struct {
			Level   string `json:"@level"`
			Message string `json:"@message"`
		}
		if json.Unmarshal(sc.Bytes(), &line) == nil && line.Level == "error" {
			msgs = append(msgs, line.Message)
		}
	}

	return msgs
}

// planRoots は、roots のそれぞれで Policy の入力を出す terraform test を走らせ、出力を <out>/runs/<name>.jsonl に
// 置き、一覧を <out>/plans.txt に書きます。out は呼び出し側が空にしておきます。落ちた root は最後まで走らせてから名指します。[errTool] の
// ときは、残りを起動せず plans.txt を書かずに [errTool] を返し、それまでに落ちた root は文面にだけ添えます。
func planRoots(roots []root, data, out string, w io.Writer, tool toolFunc) error {
	runs := filepath.Join(out, "runs")
	if err := os.MkdirAll(runs, 0o750); err != nil {
		return xerrors.Wrapf(err, "%s の作成", runs)
	}
	var plans, failed []string
	for _, r := range roots {
		var stdout bytes.Buffer
		cmd := tool(context.Background(), r.path, tfexec.Env(os.Environ(), "TF_DATA_DIR="+tfexec.DataDir(data, r.rel)), stepPlan)
		cmd.Stdout, cmd.Stderr = &stdout, w
		code, err := toolrun.Exec(cmd)
		if err != nil {
			if len(failed) > 0 {
				return xerrors.Wrapf(err, "%s の plan で打ち切りました（それまでに落ちた root: %s）", r.path, strings.Join(failed, " "))
			}

			return xerrors.Wrapf(err, "%s の plan で打ち切りました", r.path)
		}
		jsonl := filepath.Join(runs, r.name+jsonlExt)
		if err := os.WriteFile(jsonl, stdout.Bytes(), 0o600); err != nil {
			return xerrors.Wrapf(err, writingFormat, jsonl)
		}
		if code != 0 {
			for _, m := range errorMessages(stdout.Bytes()) {
				fmt.Fprintln(w, m)
			}
			failed = append(failed, r.path)

			continue
		}
		plans = append(plans, jsonl)
	}
	if err := os.WriteFile(filepath.Join(out, "plans.txt"), []byte(joinLines(plans)), 0o600); err != nil {
		return xerrors.Wrapf(err, writingFormat, filepath.Join(out, "plans.txt"))
	}
	if len(failed) > 0 {
		fmt.Fprintf(w, "❌ tf-policy が落ちたディレクトリ: %s\n", strings.Join(failed, " "))

		return xerrors.Wrapf(errFailed, "plan が落ちた root %d 件", len(failed))
	}

	return nil
}

type canaryFunc func(args []string, w io.Writer, tool toolFunc) error

// runPlan は、canary を走らせてから、-base の下の reference の root と、宣言（-decl の env_mock_roots）の env の root で
// planRoots を走らせます。env の root の出力は <out>/env の下に置きます。片方の root が落ちても、もう片方を走らせてから
// 両方を名指します。root はリポジトリ直下です。
func runPlan(args []string, w io.Writer, tool toolFunc, canary canaryFunc, root string) error {
	fset := flag.NewFlagSet("tf-policy plan", flag.ContinueOnError)
	fset.SetOutput(w)
	base := fset.String("base", "", "走査の基点（TF_BASE）")
	data := fset.String("data", "", "ディレクトリごとの TF_DATA_DIR を置くディレクトリ（tf-init と同じ。絶対パス）")
	out := fset.String("out", "", "出力の置き場（毎回作り直す）")
	canaryData := fset.String("canary-data", "", "canary の TF_DATA_DIR を置くディレクトリ（絶対パス）")
	canaryWork := fset.String("canary-work", "", "canary の fixture を建てるディレクトリ")
	policy := fset.String("policy", "", "Policy の木（conftest/plan）")
	planDecl := fset.String("decl", "", "Policy の宣言（conftest/plan/decl.json）")
	layerDecl := fset.String("layer", "", "層の宣言（conftest/hcl/layer/decl.json）")
	reference := fset.String("reference", "", "canary の aws の fixture に写す versions.tf と lock の root")
	if err := fset.Parse(args); err != nil {
		return xerrors.Wrapf(errUsage, "%v", err)
	}
	if *base == "" || *out == "" || !filepath.IsAbs(*data) || fset.NArg() > 0 ||
		*canaryData == "" || *canaryWork == "" || *policy == "" || *planDecl == "" || *layerDecl == "" || *reference == "" {
		return xerrors.Wrap(errUsage, "tf-policy plan -base <dir> -data <絶対パス> -out <tmp/ の下の相対パス> -canary-data <絶対パス> -canary-work <tmp/ の下の相対パス> -policy <dir> -decl <path> -layer <path> -reference <dir>")
	}
	outDir, err := workdir.Resolve(root, *out)
	if err != nil {
		return xerrors.Wrapf(errUsage, "-out %v", err)
	}
	if _, err := workdir.Resolve(root, *canaryWork); err != nil {
		return xerrors.Wrapf(errUsage, "-canary-work %v", err)
	}
	if err := canary([]string{"-data", *canaryData, "-work", *canaryWork, "-policy", *policy, "-decl", *planDecl, "-layer", *layerDecl, "-reference", *reference}, w, tool); err != nil {
		return xerrors.Wrap(err, "canary が落ちたので、本走査を行いません")
	}
	roots, err := listRoots(*base)
	if err != nil {
		return err
	}
	decl, err := os.ReadFile(filepath.Clean(*planDecl))
	if err != nil {
		return xerrors.Wrapf(errRead, subjectCauseFormat, *planDecl, err)
	}
	envDecl, err := readEnvMockRoots(decl)
	if err != nil {
		return err
	}
	envRoots, err := listEnvRoots(*base, envDecl, roots)
	if err != nil {
		return err
	}
	if _, err := workdir.Recreate(root, *out); err != nil {
		return xerrors.Wrapf(err, "%s の作り直し", outDir)
	}
	refErr := planRoots(roots, *data, outDir, w, tool)
	if xerrors.Is(refErr, errTool) {
		return refErr
	}
	envErr := planRoots(envRoots, *data, filepath.Join(outDir, "env"), w, tool)
	if xerrors.Is(envErr, errTool) {
		return envErr
	}

	return xerrors.Join(refErr, envErr)
}

func joinLines(lines []string) string {
	if len(lines) == 0 {
		return ""
	}

	return strings.Join(lines, "\n") + "\n"
}

func readLines(p string) ([]string, error) {
	raw, err := os.ReadFile(filepath.Clean(p))
	if err != nil {
		return nil, xerrors.Wrapf(errRead, subjectCauseFormat, p, err)
	}

	return slices.DeleteFunc(strings.Split(string(raw), "\n"), func(s string) bool { return s == "" }), nil
}
