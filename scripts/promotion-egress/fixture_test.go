package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
	"terraform-aws-boilerplate/scripts/lib/cientry"
	"terraform-aws-boilerplate/scripts/lib/egressdecl"
	"terraform-aws-boilerplate/scripts/lib/egressgate"
)

// tree は、取り出した木の fixture（リポジトリ直下からのパス → 本文）。宣言は egressdecl.File に、`[<header>]` ごとに
// 空行で区切った節として置く。
type tree map[string]string

// names は、env の fixture の workflow と job の名前。admin だけ workflow の名前に env を持たない（実の木と同じ）。
type names struct {
	planWF, applyWF                  string
	planID, planWL, applyID, applyWL string
}

func namesOf(env string) names {
	n := names{planWF: "terraform-plan-" + env + ".yaml", applyWF: "terraform-apply-" + env + ".yaml"}
	if env == "admin" {
		n.planWF, n.applyWF = "terraform-plan.yaml", "terraform-apply.yaml"
	}
	n.planID, n.planWL = n.planWF+":"+env+"-identity", n.planWF+":"+env+"-workload"
	n.applyID, n.applyWL = n.applyWF+":apply-"+env+"-identity", n.applyWF+":apply-"+env+"-workload"
	return n
}

func runStep(cmd string) string { return "      - name: Run\n        run: " + cmd + "\n" }

func wfJob(id string, steps ...string) string {
	return "  " + id + ":\n    runs-on: ubuntu-24.04\n    steps:\n" + strings.Join(steps, "")
}

func workflowFile(jobs ...string) string { return "name: T\n\njobs:\n" + strings.Join(jobs, "") }

const sourceStep = "      - name: Source\n        run: make deploy-source-check RUNNER_MODE=host\n"

const egressStep = "      - name: Egress\n        env:\n          GH_TOKEN: ${{ github.token }}\n          BASE_REF: ${{ github.base_ref }}\n" +
	"          HEAD_SHA: ${{ github.event.pull_request.head.sha }}\n          PR_NUMBER: ${{ github.event.pull_request.number }}\n" +
	"        run: make promotion-egress-gate RUNNER_MODE=host\n"

// gateFile は、env の deploy-gate の workflow。steps が空なら、出所の検査と受付の step を持つ（受付を起動する形）。
func gateFile(env string, steps ...string) string {
	if len(steps) == 0 {
		steps = []string{sourceStep, egressStep}
	}
	return workflowFile(strings.Replace(wfJob(egressgate.JobPrefix+env, steps...), "    steps:\n", "    permissions:\n      contents: read\n      actions: read\n      pull-requests: read\n    steps:\n", 1))
}

// ciMake は、cientry.Parse が読める ci.mk の本文を組む。entries は {種別, env, root}。
func ciMake(entries ...[3]string) string {
	var b strings.Builder
	var defined []string
	for _, e := range entries {
		if !slices.Contains(defined, e[0]) {
			defined = append(defined, e[0])
			b.WriteString("define CI_" + strings.ToUpper(e[0]) + "\nx\nendef\n")
		}
	}
	for _, e := range entries {
		target := "ci-" + e[0] + "-" + e[1] + "-" + e[2]
		k, _ := cientry.Lookup(e[0])
		role := k.Role(cientry.Root(e[2]))
		b.WriteString(".PHONY: " + target + "\n" +
			target + ": SHELL := /bin/bash\n" +
			target + ": TF_LOCAL_PROFILE := $(call CI_PROFILE," + e[1] + "," + role + ")\n" +
			target + ":\n\t@$(call CI_" + strings.ToUpper(e[0]) + "," + e[1] + "," + e[2] + ")\n")
	}
	return b.String()
}

func defaultCIMake(env string, extra ...[3]string) string {
	return ciMake(append([][3]string{{cientry.Plan, env, "identity"}, {cientry.Plan, env, "workload"}, {cientry.Apply, env, "identity"}, {cientry.Apply, env, "workload"}}, extra...)...)
}

// s0 は、受付を起動する形の基準の木。workload root は module M（型 aws_m_、宛先 m.example.com）を呼び、workload の job は
// class c（m.example.com）を持つ。M を外しても、workload root には型 aws_kms_ と宛先 kms.example.com が残る。
func s0(env string) tree {
	n := namesOf(env)
	tr := tree{
		cientry.Makefile: defaultCIMake(env),
		".github/workflows/" + n.planWF: workflowFile(
			wfJob(env+"-identity", runStep("make ci-plan-"+env+"-identity RUNNER_MODE=host")),
			wfJob(env+"-workload", runStep("make ci-plan-"+env+"-workload RUNNER_MODE=host"))),
		".github/workflows/" + n.applyWF: workflowFile(
			wfJob("apply-"+env+"-identity", runStep("make ci-apply-"+env+"-identity RUNNER_MODE=host")),
			wfJob("apply-"+env+"-workload", runStep("make ci-apply-"+env+"-workload RUNNER_MODE=host"))),
		".github/workflows/deploy-gate-" + env + ".yaml": gateFile(env),
		"env/" + env + "/identity/main.tf":               "resource \"aws_iam_role\" \"r\" {}\n",
		"env/" + env + "/main.tf":                        "resource \"aws_kms_key\" \"k\" {}\nmodule \"m\" {\n  source = \"../../modules/m\"\n}\n",
		"modules/m/main.tf":                              "resource \"aws_m_thing\" \"x\" {}\n",
		"usecases/u/main.tf":                             "locals {}\n",
		egressdecl.File:                                  "# fixture\n",
	}
	for _, s := range [][2]string{
		{"class.base", "hosts = [\"github.com\"]\nips = [\"127.0.0.1\"]"},
		{"class.idn", "hosts = [\"iam.example.com\"]"},
		{"class.wl", "hosts = [\"kms.example.com\"]"},
		{"class.c", "hosts = [\"m.example.com\"]"},
		{jobHeader(n.planID), "classes = [\"idn\"]"},
		{jobHeader(n.planWL), "classes = [\"wl\", \"c\"]"},
		{jobHeader(n.applyID), "classes = [\"idn\"]"},
		{jobHeader(n.applyWL), "classes = [\"wl\", \"c\"]"},
		{rootHeader("env/" + env + "/identity"), jobsLine(n.planID, n.applyID)},
		{rootHeader("env/" + env), jobsLine(n.planWL, n.applyWL)},
		{"type.aws_iam_", "hosts = [\"iam.example.com\"]"},
		{"type.aws_kms_", "hosts = [\"kms.example.com\"]"},
		{"type.aws_m_", "hosts = [\"m.example.com\"]"},
	} {
		tr[egressdecl.File] += "\n[" + s[0] + "]\n" + s[1] + "\n"
	}
	return tr
}

// s1 は、s0 から module M と型 aws_m_ を外した木（第一段の後）。workload の job には class c が残る。
func s1(env string) tree {
	tr := s0(env)
	tr.dropM()
	return tr
}

func jobHeader(key string) string    { return "job.\"" + key + "\"" }
func rootHeader(dir string) string   { return "root.\"" + dir + "\"" }
func jobsLine(keys ...string) string { return "jobs = [\"" + strings.Join(keys, "\", \"") + "\"]" }

func (tr tree) clone() tree {
	out := make(tree, len(tr))
	for k, v := range tr {
		out[k] = v
	}
	return out
}

// section は、宣言の節 [header] の本文を body に替えます。body が空なら節を消し、節が無ければ末尾に足す。
func (tr tree) section(header, body string) tree {
	s := tr[egressdecl.File]
	h := "\n[" + header + "]\n"
	i := strings.Index(s, h)
	switch {
	case i < 0 && body != "":
		tr[egressdecl.File] = s + h + body + "\n"
	case i >= 0:
		start := i + len(h)
		end := strings.Index(s[start:], "\n\n")
		if end < 0 {
			end = len(s) - start - 1
		}
		end += start
		if body == "" {
			tr[egressdecl.File] = s[:i] + s[end+1:]
		} else {
			tr[egressdecl.File] = s[:start] + body + s[end:]
		}
	}
	return tr
}

// dropM は、workload root から module M と型 aws_m_ を外します（job の class c は残す）。
func (tr tree) dropM() tree {
	for k := range tr {
		if strings.HasSuffix(k, "/main.tf") && strings.HasPrefix(k, "env/") && !strings.Contains(k, "/identity/") {
			tr[k] = "resource \"aws_kms_key\" \"k\" {}\n"
		}
	}
	delete(tr, "modules/m/main.tf")
	tr["modules/keep/main.tf"] = "locals {}\n"
	return tr.section("type.aws_m_", "")
}

// workloadJobs は、env の workload root の plan と apply の job の節の本文を body に替えます。
func (tr tree) workloadJobs(env, body string) tree {
	n := namesOf(env)
	return tr.section(jobHeader(n.planWL), body).section(jobHeader(n.applyWL), body)
}

func (tr tree) write(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	tr.writeTo(t, dir)
	return dir
}

func (tr tree) writeTo(t *testing.T, dir string) {
	t.Helper()
	for p, body := range tr {
		full := filepath.Join(dir, filepath.FromSlash(p))
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o750))
		require.NoError(t, os.WriteFile(full, []byte(body), 0o600))
	}
}

func factsOf(t *testing.T, tr tree, env string, base bool) treeFacts {
	t.Helper()
	f, err := readTree(tr.write(t), env, base)
	require.NoError(t, err)
	return f
}

const (
	tipSHA   = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	otherTip = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	missing  = "cccccccccccccccccccccccccccccccccccccccc"
)

// evOf は、完了した attempt の証拠（identity と workload の状態）。running を渡せば未完了の attempt。
func evOf(id, wl string) evidence {
	status := "completed"
	if id == stateRunning {
		status = "in_progress"
	}
	return evidence{tip: tipSHA, run: 500, attempt: 1, status: status, roots: map[cientry.Root]string{cientry.RootIdentity: id, cientry.RootWorkload: wl}}
}

// gitT は、dir で実の git を起動し、標準出力を返します。git の env は TestMain が外側のリポジトリから切り離す。
func gitT(t *testing.T, dir string, args ...string) string {
	t.Helper()
	full := append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false", "-c", "init.defaultBranch=main", "-c", "core.attributesFile=" + os.DevNull}, args...)
	cmd := exec.CommandContext(t.Context(), "git", full...) //nolint:gosec // テストが組んだ引数
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	return strings.TrimSpace(string(out))
}

// repo は、テストの git リポジトリ。作業ディレクトリに branches.json（追跡しない）を置く。
type repo struct {
	t   *testing.T
	dir string
}

const branchesJSON = "{\n  \"deploy\": [\n" +
	"    { \"branch\": \"admin\", \"env\": \"admin\", \"from\": [\"release/\"] },\n" +
	"    { \"branch\": \"production\", \"env\": \"prd\", \"from\": [\"release/\"], \"release_base\": true, \"after\": [\"develop\"] },\n" +
	"    { \"branch\": \"develop\", \"env\": \"dev\", \"from\": [\"release/\"] }\n" +
	"  ],\n  \"lines\": { \"release\": \"release/\", \"hotfix\": \"hotfix/\" },\n" +
	"  \"line_version\": \"v<major>.<minor>.<patch>\",\n  \"revert\": \"revert/\"\n}\n"

func newRepo(t *testing.T) *repo {
	t.Helper()
	dir := t.TempDir()
	gitT(t, dir, "init", "-q")
	// 利用者の設定の attributesFile が archive の export-ignore・export-subst に効かないよう、リポジトリの設定で外す。
	gitT(t, dir, "config", "core.attributesFile", os.DevNull)
	return &repo{t: t, dir: dir}
}

// commit は、作業ツリーを tr だけにして commit し、その SHA を返します。parent が空でなければ、先にその commit へ移る。
func (r *repo) commit(parent string, tr tree) string {
	r.t.Helper()
	if parent != "" {
		gitT(r.t, r.dir, "checkout", "-q", "--detach", parent)
	}
	root, err := os.OpenRoot(r.dir)
	require.NoError(r.t, err)
	defer func() { _ = root.Close() }()
	entries, err := os.ReadDir(r.dir)
	require.NoError(r.t, err)
	for _, e := range entries {
		if e.Name() != ".git" {
			require.NoError(r.t, root.RemoveAll(e.Name()))
		}
	}
	tr.writeTo(r.t, r.dir)
	gitT(r.t, r.dir, "add", "-A")
	gitT(r.t, r.dir, "commit", "-q", "--allow-empty", "-m", "c")
	return gitT(r.t, r.dir, "rev-parse", "HEAD")
}

// withDecl は、作業ディレクトリに branches.json を置き、そのディレクトリを返します（追跡しない）。
func (r *repo) withDecl() string {
	r.t.Helper()
	full := filepath.Join(r.dir, branchdecl.File)
	require.NoError(r.t, os.MkdirAll(filepath.Dir(full), 0o750))
	require.NoError(r.t, os.WriteFile(full, []byte(branchesJSON), 0o600))
	return r.dir
}
