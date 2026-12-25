package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"scripts/lib/policyresult"
	"scripts/lib/toolrun"
	"scripts/lib/workdir"
	"scripts/lib/xerrors"
)

var packageLine = regexp.MustCompile(`(?m)^package[ \t]+([A-Za-z0-9_.]+)`)

// selectPolicy は、Policy の木から、namespaces の package の rego と、規則を持たず package が envNamespacePrefix で
// 始まらない rego（lib の共通部）を dst へ写します。
// テストの rego は写しません。並べた package の rego が1つも無ければ errFailed です。Conftest を --all-namespaces で
// 起動しても、写した package だけが評価されます。
func selectPolicy(src, dst string, namespaces []string) error {
	root, err := os.OpenRoot(src)
	if err != nil {
		return xerrors.Wrapf(errRead, subjectCauseFormat, src, err)
	}
	defer func() { _ = root.Close() }()
	found := map[string]bool{}
	err = fs.WalkDir(root.FS(), ".", func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || filepath.Ext(p) != ".rego" || strings.HasSuffix(p, "_test.rego") {
			return err
		}
		raw, err := root.ReadFile(p)
		if err != nil {
			return err
		}
		m := packageLine.FindSubmatch(raw)
		if m == nil {
			return xerrors.Newf("%s: package の行がありません", p)
		}
		pkg := string(m[1])
		shared := !strings.HasPrefix(pkg, envNamespacePrefix) && policyresult.CountRules(raw) == 0
		if !slices.Contains(namespaces, pkg) && !shared {
			return nil
		}
		found[pkg] = true

		return writeText(filepath.Join(dst, filepath.FromSlash(p)), string(raw))
	})
	if err != nil {
		return xerrors.Wrapf(errRead, subjectCauseFormat, src, err)
	}
	var missing []string
	for _, ns := range namespaces {
		if !found[ns] {
			missing = append(missing, ns)
		}
	}
	if len(missing) > 0 {
		return xerrors.Wrapf(errFailed, "Policy の木に、一覧の package の rego がありません: %s", strings.Join(missing, " "))
	}

	return nil
}

// copyInputs は、src の直下の .json を dst へ写し、件数を返します。
func copyInputs(src, dst string) (int, error) {
	entries, err := os.ReadDir(src)
	if err != nil {
		return 0, xerrors.Wrapf(errRead, subjectCauseFormat, src, err)
	}
	n := 0
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		raw, err := os.ReadFile(filepath.Clean(filepath.Join(src, e.Name())))
		if err != nil {
			return 0, xerrors.Wrapf(errRead, subjectCauseFormat, e.Name(), err)
		}
		if err := writeText(filepath.Join(dst, e.Name()), string(raw)); err != nil {
			return 0, err
		}
		n++
	}

	return n, nil
}

// applyPolicy は、dir に Conftest の配置（rego・data.json・layer.json・out/provider-schema.json・out/inputs）を建て、
// namespaces の package だけを inputs の入力に掛けて、Conftest の stdout を返します。rego は selectPolicy が写し、
// Conftest は stepConftest の固定の引数で起動します。schema が空なら空の一覧を置きます。Conftest の終了コードは捨てます。
// 入力が0件なら errNoInput、Conftest を起動できない・シグナルで終わったときは errTool です。本走査（runApply）と canary が
// 同じこの経路を通ります。
func applyPolicy(dir string, shared applyShared, namespaces []string, inputs, schema string, w io.Writer, tool toolFunc) ([]byte, error) {
	n, err := copyInputs(inputs, filepath.Join(dir, "out", "inputs"))
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, xerrors.Wrapf(errNoInput, "%s に Policy の入力が0件です", inputs)
	}
	if err := selectPolicy(shared.policy, filepath.Join(dir, "rego"), namespaces); err != nil {
		return nil, err
	}
	files := map[string]string{shared.decl: layoutDeclFile, shared.layer: layoutLayerFile}
	if schema != "" {
		files[schema] = filepath.Join("out", "provider-schema.json")
	} else if err := writeText(filepath.Join(dir, "out", "provider-schema.json"), "{}\n"); err != nil {
		return nil, err
	}
	for src, dst := range files {
		raw, err := os.ReadFile(filepath.Clean(src))
		if err != nil {
			return nil, xerrors.Wrapf(errRead, subjectCauseFormat, src, err)
		}
		if err := writeText(filepath.Join(dir, dst), string(raw)); err != nil {
			return nil, err
		}
	}
	var stdout bytes.Buffer
	cmd := tool(context.Background(), dir, os.Environ(), stepConftest)
	cmd.Stdout, cmd.Stderr = &stdout, w
	if _, err := toolrun.Exec(cmd); err != nil {
		return nil, xerrors.Wrap(err, "conftest")
	}

	return stdout.Bytes(), nil
}

// realPath は、p の symlink を解いたパスを返します。p の末尾が無ければ、在る最も深い祖先の symlink を解いて残りを
// つなぎます。どの祖先も解けなければ p をそのまま返します。
func realPath(p string) string {
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return resolved
	}
	parent := filepath.Dir(p)
	if parent == p {
		return p
	}

	return filepath.Join(realPath(parent), filepath.Base(p))
}

// absPath は、p を絶対パスにします。相対パスは root からのパスと読みます。できなければ root からのパスを返します。
func absPath(root, p string) string {
	if !filepath.IsAbs(p) {
		p = filepath.Join(root, p)
	}
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}

	return p
}

// overlaps は、root からのパス work と paths のどれかが、どちらかがもう一方を含む形で重なるかを返し、重なるなら最初のものを
// 返します。work も各パスも絶対パスにそろえ、字面のパスと symlink を解いたパスの組のどれかで重なれば、重なると読みます。
// 空のパスは見ません。
func overlaps(root, work string, paths ...string) (string, bool) {
	works := []string{absPath(root, work), realPath(absPath(root, work))}
	for _, p := range paths {
		if p == "" {
			continue
		}
		for _, w := range works {
			for _, q := range []string{absPath(root, p), realPath(absPath(root, p))} {
				if within(w, q) || within(q, w) {
					return p, true
				}
			}
		}
	}

	return "", false
}

// within は、p が dir か、その下を指すかを返します。
func within(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)

	return err == nil && (rel == "." || filepath.IsLocal(rel))
}

// canaryNamespaceA は、applyCanary の Policy の木で、すべての入力に掛ける package です。
const canaryNamespaceA = "plan.a"

// canaryRego は、applyCanary の Policy の木です。plan.lib は規則を持たない共通部、plan.env_b は env の入力にだけ掛ける
// package です。どちらの規則も、入力の bad が true のときだけ落とす。
var canaryRego = map[string]string{
	"a.rego":       "package plan.a\n\ndeny contains \"[CANARY-A] a\" if {\n\tsome f in input\n\tf.contents.bad == true\n}\n",
	"env_b.rego":   "package plan.env_b\n\ndeny contains \"[CANARY-B] b\" if {\n\tsome f in input\n\tf.contents.bad == true\n}\n",
	"a_test.rego":  "package plan.a_test\n\ntest_pass_a if true\n",
	"lib/lib.rego": "package plan.lib\n\nx := 1\n",
}

// applyCanary は、本走査の前に、applyPolicy が実物の Conftest で、一覧の package だけを評価し、違反のある入力で違反を
// 返すことを確かめます（ADR-0702 決定25）。dir の下に fixture を建てます。期待どおりでなければ errCanary です。
func applyCanary(dir string, w io.Writer, tool toolFunc) error {
	for rel, body := range canaryRego {
		if err := writeText(filepath.Join(dir, "rego", filepath.FromSlash(rel)), body); err != nil {
			return err
		}
	}
	for rel, body := range map[string]string{"decl.json": "{}\n", "layer.json": "{}\n", "ok/x.json": `{"bad":false}`, "bad/x.json": `{"bad":true}`} {
		if err := writeText(filepath.Join(dir, filepath.FromSlash(rel)), body); err != nil {
			return err
		}
	}
	cases := []struct {
		name, inputs string
		namespaces   []string
		evaluated    []string
		failures     []string
	}{
		{"ok", "ok", []string{canaryNamespaceA}, []string{canaryNamespaceA}, nil},
		{"violation", "bad", []string{canaryNamespaceA}, []string{canaryNamespaceA}, []string{"[CANARY-A] a"}},
		{"env", "bad", []string{"plan.env_b"}, []string{"plan.env_b"}, []string{"[CANARY-B] b"}},
	}
	shared := applyShared{policy: filepath.Join(dir, "rego"), decl: filepath.Join(dir, "decl.json"), layer: filepath.Join(dir, "layer.json")}
	var failed []string
	for _, c := range cases {
		out, err := applyPolicy(filepath.Join(dir, "case-"+c.name), shared, c.namespaces, filepath.Join(dir, c.inputs), "", w, tool)
		if err != nil {
			return xerrors.Wrapf(err, "conftest の canary（%s）", c.name)
		}
		entries, err := policyresult.Parse(out)
		if err != nil {
			failed = append(failed, c.name+"（結果を解釈できない）")

			continue
		}
		var evaluated, failures []string
		for _, e := range entries {
			if e.Successes+len(e.Failures) > 0 {
				evaluated = append(evaluated, e.Namespace)
			}
			for _, f := range e.Failures {
				failures = append(failures, f.Msg)
			}
		}
		slices.Sort(evaluated)
		if !slices.Equal(evaluated, c.evaluated) || !slices.Equal(failures, c.failures) {
			failed = append(failed, fmt.Sprintf("%s（評価 %v、違反 %v）", c.name, evaluated, failures))
		}
	}
	if len(failed) > 0 {
		return xerrors.Wrapf(errCanary, "conftest の canary が期待どおりでなかったケース: %s", strings.Join(failed, " "))
	}
	fmt.Fprintf(w, "✅ conftest は、一覧の package だけを評価し、違反のある入力で落ちる（%d ケース）\n", len(cases))

	return nil
}

// runApply は、tf-policy plan と extract が -run に書いた reference と env の root の入力に、それぞれの一覧
// （namespaces.txt・env/namespaces.txt）の package だけを applyPolicy で掛け、結果の JSON を -result と -env-result に
// 書きます。本走査の前に同じ起動の中で applyCanary を走らせ、落ちれば本走査を行いません。配置は -work（tmp/ の下の
// 相対パス。毎回作り直す）の下に建てます。-work が入力・結果・Policy の木・宣言を含むなら、何も消さずに errUsage です。
// 合否は結果を読む段（tf-local policy-result）が決めます。一覧が無いか入力の置き場を読めなければ errRead、一覧が空か一覧の
// package が木に無ければ errFailed、入力が0件なら errNoInput、Conftest を起動できない・シグナルで終わったときは errTool で、
// どれも結果を書きません。root はリポジトリ直下です。
func runApply(args []string, w io.Writer, tool toolFunc, root string) error {
	fset := flag.NewFlagSet("tf-policy conftest", flag.ContinueOnError)
	fset.SetOutput(w)
	run := fset.String("run", "", "tf-policy plan の -out（extract が入力と一覧を書いた置き場）")
	policy := fset.String("policy", "", "Policy の木（conftest/plan）")
	decl := fset.String("decl", "", "Policy の宣言（conftest/plan/decl.json）")
	layer := fset.String("layer", "", "層の宣言（conftest/hcl/layer/decl.json）")
	schema := fset.String("schema", "", "非推奨の書ける引数の一覧（reference の入力に掛ける）")
	work := fset.String("work", "", "Conftest の配置を建てる置き場（tmp/ の下の相対パス）")
	result := fset.String("result", "", "reference の入力の結果の JSON を書くファイル")
	envResult := fset.String("env-result", "", "env の root の入力の結果の JSON を書くファイル")
	if err := fset.Parse(args); err != nil {
		return xerrors.Wrapf(errUsage, "%v", err)
	}
	if *run == "" || *policy == "" || *decl == "" || *layer == "" || *schema == "" || *work == "" || *result == "" || *envResult == "" || fset.NArg() > 0 {
		return xerrors.Wrap(errUsage, "tf-policy conftest -run <dir> -policy <dir> -decl <path> -layer <path> -schema <path> -work <tmp/ の下の相対パス> -result <file> -env-result <file>")
	}
	if _, err := workdir.Resolve(root, *work); err != nil {
		return xerrors.Wrapf(errUsage, "-work %v", err)
	}
	targets := []applyTarget{
		{filepath.Join(*run, "inputs"), filepath.Join(*run, namespacesFile), *schema, *result, "reference"},
		{filepath.Join(*run, "env", "inputs"), filepath.Join(*run, "env", namespacesFile), "", *envResult, "env"},
	}
	if err := checkWorkOverlap(root, *work, []string{*run, *policy, *decl, *layer, *schema, *result, *envResult}, targets); err != nil {
		return err
	}
	if err := checkResultFiles(root, *result, *envResult); err != nil {
		return err
	}
	lists, err := readNamespaceLists(targets)
	if err != nil {
		return err
	}
	dir, err := workdir.Recreate(root, *work)
	if err != nil {
		return xerrors.Wrapf(err, "%s の作り直し", *work)
	}
	if err := applyCanary(filepath.Join(dir, "canary"), w, tool); err != nil {
		return xerrors.Wrap(err, "canary が落ちたので、本走査を行いません")
	}

	return applyTargets(dir, applyShared{policy: *policy, decl: *decl, layer: *layer}, targets, lists, w, tool)
}

// applyTarget は、runApply が Policy を掛ける入力の1組です。inputs は入力の置き場、namespaces は掛ける package の一覧、
// schema は非推奨の書ける引数の一覧（空なら空の一覧）、result は結果の JSON を書くファイル、name は配置の名前です。
type applyTarget struct {
	inputs, namespaces, schema, result, name string
}

// applyShared は、applyPolicy が配置へ写す policy の木と宣言と層のパスです。runApply では、すべての target に共通します。
type applyShared struct {
	policy, decl, layer string
}

// checkWorkOverlap は、-work が fixed と各 target の入力・一覧のどれかと重なれば errUsage を返します。
func checkWorkOverlap(root, work string, fixed []string, targets []applyTarget) error {
	read := slices.Clone(fixed)
	for _, t := range targets {
		read = append(read, t.inputs, t.namespaces)
	}
	if overlapping, ok := overlaps(root, work, read...); ok {
		return xerrors.Wrapf(errUsage, "-work %q と %s が重なります（作り直すと消えます）", work, overlapping)
	}

	return nil
}

// checkResultFiles は、result と envResult が同じファイルを指すか、どちらかが symlink か、置くディレクトリが無ければ
// errUsage を返します。
func checkResultFiles(root, result, envResult string) error {
	if absPath(root, result) == absPath(root, envResult) || realPath(absPath(root, result)) == realPath(absPath(root, envResult)) {
		return xerrors.Wrapf(errUsage, "-result と -env-result が同じファイル %q を指します", result)
	}
	for _, r := range []string{result, envResult} {
		if info, err := os.Lstat(r); err == nil && info.Mode()&os.ModeSymlink != 0 {
			return xerrors.Wrapf(errUsage, "結果のファイル %q が symlink です", r)
		}
		if info, err := os.Stat(filepath.Dir(r)); err != nil || !info.IsDir() {
			return xerrors.Wrapf(errUsage, "結果のファイル %q を置くディレクトリがありません", r)
		}
	}

	return nil
}

// readNamespaceLists は、各 target の一覧を読み、target の順に返します。一覧を読めなければ errRead、空なら errFailed です。
func readNamespaceLists(targets []applyTarget) ([][]string, error) {
	lists := make([][]string, len(targets))
	for i, t := range targets {
		namespaces, err := readLines(t.namespaces)
		if err != nil {
			return nil, err
		}
		if len(namespaces) == 0 {
			return nil, xerrors.Wrapf(errFailed, "%s に package が1つも並んでいません", t.namespaces)
		}
		lists[i] = namespaces
	}

	return lists, nil
}

// applyTargets は、各 target に lists の同じ位置の package を dir/<name> の配置で shared とともに applyPolicy で掛け、すべて通ってから
// 結果を各 target の result に順に書きます。評価に失敗した場合は書き込みを始めません。
func applyTargets(dir string, shared applyShared, targets []applyTarget, lists [][]string, w io.Writer, tool toolFunc) error {
	outs := make([][]byte, len(targets))
	for i, t := range targets {
		out, err := applyPolicy(filepath.Join(dir, t.name), shared, lists[i], t.inputs, t.schema, w, tool)
		if err != nil {
			return xerrors.Wrapf(err, "%s の入力", t.name)
		}
		outs[i] = out
	}
	for i, t := range targets {
		if err := os.WriteFile(filepath.Clean(t.result), outs[i], 0o600); err != nil {
			return xerrors.Wrapf(err, writingFormat, t.result)
		}
	}

	return nil
}
