package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"scripts/lib/policyresult"
	"scripts/lib/xerrors"
)

// undeclared は、宣言が provider_format_version を持たないときに出す値です。
const undeclared = "（宣言に無い）"

const (
	// jsonlExt は、terraform test -json の出力を置くファイルの拡張子です。
	jsonlExt = ".jsonl"
	// namespacesFile は、入力に掛ける package の一覧のファイルの名前です。
	namespacesFile = "namespaces.txt"
)

// declaredFormat は、Policy の宣言の policy_plan.provider_format_version を返します。
func declaredFormat(decl []byte) (string, error) {
	var d struct {
		PolicyPlan struct {
			ProviderFormatVersion *string `json:"provider_format_version"`
		} `json:"policy_plan"`
	}
	if err := json.Unmarshal(decl, &d); err != nil {
		return "", xerrors.Wrapf(errRead, "Policy の宣言を解釈できません: %v", err)
	}
	if d.PolicyPlan.ProviderFormatVersion == nil {
		return undeclared, nil
	}

	return *d.PolicyPlan.ProviderFormatVersion, nil
}

// extractPlan は、terraform test -json の出力からちょうど1件の test_plan を取り出し、provider_schemas を除いた
// plan を返します。test_plan が1件でないか、provider_format_version が want でなければ失敗します。
func extractPlan(name string, jsonl []byte, want string) ([]byte, error) {
	var plans []map[string]json.RawMessage
	sc := bufio.NewScanner(bytes.NewReader(jsonl))
	sc.Buffer(make([]byte, 0, 64*1024), 256*1024*1024)
	for sc.Scan() {
		var line struct {
			Type     string                     `json:"type"`
			TestPlan map[string]json.RawMessage `json:"test_plan"`
		}
		if err := json.Unmarshal(sc.Bytes(), &line); err != nil {
			return nil, xerrors.Wrapf(errFailed, "%s: terraform test の出力を解釈できません: %v", name, err)
		}
		if line.Type == "test_plan" {
			plans = append(plans, line.TestPlan)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, xerrors.Wrapf(errFailed, subjectCauseFormat, name, err)
	}
	if len(plans) != 1 {
		return nil, xerrors.Wrapf(errFailed, "%s: test_plan が %d 件です（1件を期待）", name, len(plans))
	}
	got := "（無い）"
	if raw, ok := plans[0]["provider_format_version"]; ok {
		if err := json.Unmarshal(raw, &got); err != nil {
			return nil, xerrors.Wrapf(errFailed, "%s: provider_format_version を読めません", name)
		}
	}
	if got != want {
		return nil, xerrors.Wrapf(errFailed, "%s: test_plan の provider_format_version が %s で、宣言の %s ではありません（Provider の schema の形が変わった可能性があります）", name, got, want)
	}
	delete(plans[0], "provider_schemas")
	out, err := json.Marshal(plans[0])
	if err != nil {
		return nil, xerrors.Wrapf(errFailed, subjectCauseFormat, name, err)
	}

	return out, nil
}

// extractAll は、plans.txt の各 jsonl から Policy の入力を <out>/inputs/<name>.json に書き、件数を返します。
// 落ちた root は最後まで見てから名指します。入力が0件なら errNoInput です。
func extractAll(out, want string, w io.Writer) (int, error) {
	jsonls, err := readLines(filepath.Join(out, "plans.txt"))
	if err != nil {
		return 0, err
	}

	return extractList(out, jsonls, want, w)
}

// extractList は、jsonls の各 jsonl から Policy の入力を <out>/inputs/<name>.json に書き、件数を返します（extractAll と
// 同じ判定）。
func extractList(out string, jsonls []string, want string, w io.Writer) (int, error) {
	inputs := filepath.Join(out, "inputs")
	if err := os.MkdirAll(inputs, 0o750); err != nil {
		return 0, xerrors.Wrapf(err, "%s の作成", inputs)
	}
	var failed []string
	n := 0
	for _, p := range jsonls {
		name := strings.TrimSuffix(filepath.Base(p), jsonlExt)
		raw, err := os.ReadFile(filepath.Clean(p))
		if err != nil {
			return 0, xerrors.Wrapf(errRead, subjectCauseFormat, p, err)
		}
		plan, err := extractPlan(name, raw, want)
		if err != nil {
			fmt.Fprintf(w, "❌ %v\n", err)
			failed = append(failed, name)

			continue
		}
		if err := os.WriteFile(filepath.Join(inputs, name+".json"), plan, 0o600); err != nil {
			return 0, xerrors.Wrapf(err, writingFormat, name)
		}
		n++
	}
	if len(failed) > 0 {
		fmt.Fprintf(w, "❌ tf-policy が落ちたディレクトリ: %s\n", strings.Join(failed, " "))

		return n, xerrors.Wrapf(errFailed, "Policy の入力を取り出せない root %d 件", len(failed))
	}
	if n == 0 {
		return 0, xerrors.Wrap(errNoInput, "Policy の入力が0件です（reference の root から test_plan を1件も得られませんでした）")
	}

	return n, nil
}

// extractEnv は、宣言の root ごとに、この起動の <out>/env/runs の下の通常のファイルが一覧にちょうど1行ずつあり、入力の
// 置き場に宣言に無い .json が無いことを確かめてから、その一覧の入力を <out>/env/inputs に書きます。違えば、名指して入力を
// 書かずに errFailed です。
func extractEnv(out, want string, decl map[string]envMockRoot, w io.Writer) (int, error) {
	dir := filepath.Join(out, "env")
	listed, err := readLines(filepath.Join(dir, "plans.txt"))
	if err != nil {
		return 0, err
	}
	bad := listedEnvProblems(dir, listed, decl)
	stray, err := strayEnvInputs(dir, decl)
	if err != nil {
		return 0, err
	}
	bad = append(bad, stray...)
	if len(bad) > 0 {
		return 0, xerrors.Wrapf(errFailed, "宣言の env の root の Policy の入力がそろいません（%s）", strings.Join(bad, " "))
	}
	n, err := extractList(dir, listed, want, w)
	if err != nil {
		return n, err
	}
	if n != len(decl) {
		return n, xerrors.Wrapf(errFailed, "宣言の env の root の Policy の入力がそろいません（%d 件、宣言 %d 件）", n, len(decl))
	}

	return n, nil
}

// listedEnvProblems は、一覧 listed のうち、宣言の root の dir/runs/<name>.jsonl の通常のファイルでない行と、一覧にちょうど
// 1行ずつでない宣言の root を、その順に名指して返します。宣言の root は名前の辞書順です。
func listedEnvProblems(dir string, listed []string, decl map[string]envMockRoot) []string {
	seen := map[string]int{}
	var bad []string
	for _, p := range listed {
		name := strings.TrimSuffix(filepath.Base(p), jsonlExt)
		if _, ok := decl[name]; !ok || filepath.Clean(p) != filepath.Join(dir, "runs", name+jsonlExt) || !regularFile(p) {
			bad = append(bad, p+"（宣言の root の、この起動の出力ではない）")

			continue
		}
		seen[name]++
	}
	for _, name := range slices.Sorted(maps.Keys(decl)) {
		if seen[name] != 1 {
			bad = append(bad, fmt.Sprintf("%s（一覧に %d 件）", name, seen[name]))
		}
	}

	return bad
}

// strayEnvInputs は、入力の置き場 dir/inputs に残った、宣言に無い root の .json を名指して返します。置き場が無ければ
// 空で、読めなければ errRead です。
func strayEnvInputs(dir string, decl map[string]envMockRoot) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(dir, "inputs"))
	if err != nil && !os.IsNotExist(err) {
		return nil, xerrors.Wrapf(errRead, "%v", err)
	}
	var stray []string
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".json")
		if _, declared := decl[name]; ok && !declared {
			stray = append(stray, e.Name()+"（入力の置き場に残った、宣言に無い入力）")
		}
	}

	return stray, nil
}

// regularFile は、p が symlink でない通常のファイルかを返します。
func regularFile(p string) bool {
	info, err := os.Lstat(p)

	return err == nil && info.Mode().IsRegular()
}

// writeNamespaces は、reference の入力に掛ける package（policy の木の規則を持つ package のうち、envNamespacePrefix で
// 始まらないもの）を <out>/namespaces.txt に、env の root に掛ける package を <out>/env/namespaces.txt に書きます。
// env の root に掛ける package が規則を持たないか、envNamespacePrefix で始まる package がどの env の root にも掛からなければ
// errFailed です。
func writeNamespaces(out, policy string, decl map[string]envMockRoot) error {
	rules, err := policyresult.Rules(policy, os.ReadFile)
	if err != nil {
		return xerrors.Wrapf(errRead, "%v", err)
	}
	env := map[string]bool{}
	for _, r := range decl {
		for _, ns := range r.Namespaces {
			if rules[ns] == 0 {
				return xerrors.Wrapf(errFailed, "env の root に掛ける %s に deny contains がありません", ns)
			}
			env[ns] = true
		}
	}
	for ns := range rules {
		if strings.HasPrefix(ns, envNamespacePrefix) && !env[ns] {
			return xerrors.Wrapf(errFailed, "%s はどの env の root にも掛かりません（宣言 env_mock_roots の namespaces に無い）", ns)
		}
	}
	ref := referenceNamespaces(rules)
	if len(ref) == 0 {
		return xerrors.Wrap(errFailed, "reference の入力に掛ける package が0件です")
	}
	if err := os.WriteFile(filepath.Join(out, namespacesFile), []byte(joinLines(ref)), 0o600); err != nil {
		return xerrors.Wrapf(err, writingFormat, filepath.Join(out, namespacesFile))
	}
	p := filepath.Join(out, "env", namespacesFile)
	if err := os.WriteFile(p, []byte(joinLines(slices.Sorted(maps.Keys(env)))), 0o600); err != nil {
		return xerrors.Wrapf(err, writingFormat, p)
	}

	return nil
}

// referenceNamespaces は、rules の package のうち envNamespacePrefix で始まらないもの（reference の入力に掛ける package）を
// 辞書順で返します。
func referenceNamespaces(rules map[string]int) []string {
	return slices.DeleteFunc(slices.Sorted(maps.Keys(rules)), func(ns string) bool { return strings.HasPrefix(ns, envNamespacePrefix) })
}

func runExtract(args []string, w io.Writer) error {
	fset := flag.NewFlagSet("tf-policy extract", flag.ContinueOnError)
	fset.SetOutput(w)
	out := fset.String("out", "", "tf-policy plan の -out")
	declPath := fset.String("decl", "", "Policy の宣言（provider_format_version と env_mock_roots を読む）")
	policy := fset.String("policy", "", "Policy の木（conftest/plan）")
	if err := fset.Parse(args); err != nil {
		return xerrors.Wrapf(errUsage, "%v", err)
	}
	if *out == "" || *declPath == "" || *policy == "" || fset.NArg() > 0 {
		return xerrors.Wrap(errUsage, "tf-policy extract -out <dir> -decl <path> -policy <dir>")
	}
	decl, err := os.ReadFile(filepath.Clean(*declPath))
	if err != nil {
		return xerrors.Wrapf(errRead, subjectCauseFormat, *declPath, err)
	}
	want, err := declaredFormat(decl)
	if err != nil {
		return err
	}
	envDecl, err := readEnvMockRoots(decl)
	if err != nil {
		return err
	}
	n, refErr := extractAll(*out, want, w)
	m, envErr := extractEnv(*out, want, envDecl, w)
	if err := xerrors.Join(refErr, envErr); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(*out, "env"), 0o750); err != nil {
		return xerrors.Wrapf(err, "%s の作成", filepath.Join(*out, "env"))
	}
	if err := writeNamespaces(*out, *policy, envDecl); err != nil {
		return err
	}
	fmt.Fprintf(w, "✅ Policy の入力 %d 件（reference の root ごとの plan）と、env の root の入力 %d 件\n", n, m)

	return nil
}
