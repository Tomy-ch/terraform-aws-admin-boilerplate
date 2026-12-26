package main

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/branchdecl"
	"scripts/lib/checkcallers"
	"scripts/lib/checksdecl"
	"scripts/lib/gomodules"
	"scripts/lib/requiredchecks"
	"scripts/lib/testenv"
	"scripts/lib/xerrors"
)

func TestMain(m *testing.M) {
	os.Exit(testenv.RunGitIsolated(m))
}

func writeFixture(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		path := filepath.Join(root, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
	}
	return root
}

var errListFixture = xerrors.New("一覧を得られません")

// editorconfig-checker-disable -- raw string の fixture は埋め込んだ YAML / シェルの字下げを持つ。撤回: fixture を外部ファイルへ移したとき

var treeDecl = checksdecl.Decl{Checks: []checksdecl.Check{
	{Name: "a", Workflow: "a.yaml", Scope: checksdecl.ScopeTree, Required: boolPtr(true)},
	{Name: "b", Workflow: "b.yaml", Paths: []string{"x/**", ".github/workflows/b.yaml"}, Scope: checksdecl.ScopeChange, Required: boolPtr(true)},
}}

var treeBranches = branchdecl.Branches{
	Deploy: []branchdecl.DeployBranch{{Branch: "admin", Env: "admin", From: []string{"release/"}}},
	Lines:  branchdecl.Lines{Release: "release/", Hotfix: "hotfix/"},
}

// validTree は、すべての不変条件を満たす最小の木。ケースは、ここから1か所だけを差し替える。
func validTree() map[string]string {
	return map[string]string{
		"branches.json": `{"deploy": [{"branch": "admin", "env": "admin", "from": ["release/"]}, {"branch": "main", "release_base": true}],
  "lines": {"release": "release/", "hotfix": "hotfix/"}, "line_version": "v<major>.<minor>.<patch>", "revert": "revert/"}`,
		"rulesets/release.json": `{"rules": [{"type": "required_status_checks", "parameters": {"required_status_checks": [{"context": "ci-gate"}]}}]}`,
		"rulesets/hotfix.json":  `{"rules": [{"type": "required_status_checks", "parameters": {"required_status_checks": [{"context": "ci-gate"}]}}]}`,
		"rulesets/admin.json":   `{"rules": [{"type": "required_status_checks", "parameters": {"required_status_checks": [{"context": "deploy-source-check-admin"}, {"context": "line-gate"}]}}]}`,
		"checks.json": `{"checks": [
  {"name": "a", "workflow": "a.yaml", "paths": [], "scope": "tree", "required": true},
  {"name": "b", "workflow": "b.yaml", "paths": ["x/**", ".github/workflows/b.yaml"], "scope": "change", "required": true}
]}`,
		"wf/ci-gate.yaml":     strings.Replace(pollGateSrc, "edited]\n", "edited]\n    branches: # branch-set: gate\n      - 'main'\n", 1),
		"wf/line-verify.yaml": strings.Replace(lineVerifySrc, "  push:\n", "  push:\n    branches: # branch-set: lines\n      - 'release/**'\n      - 'hotfix/**'\n", 1),
		"wf/scheduled-verify.yaml": `on:
  workflow_dispatch:
jobs:
  # check-callers:begin jobs
  call-a:
    uses: ./.github/workflows/a.yaml
    permissions:
      contents: read
  # check-callers:end
`,
		"wf/deploy-gate-admin.yaml": `on:
  pull_request:
    types: [opened, synchronize, reopened, edited, ready_for_review, converted_to_draft]
    branches: # branch-set: deploy-env:admin
      - 'admin'
jobs:
  deploy-source-check-admin:
    runs-on: x
    permissions:
      contents: read
      actions: read
      pull-requests: read
    outputs:
      pr: ${{ steps.promotion-lock.outputs.pr }}
      head-sha: ${{ steps.promotion-lock.outputs.head_sha }}
      base-sha: ${{ steps.promotion-lock.outputs.base_sha }}
      apply-run-id: ${{ steps.promotion-lock.outputs.apply_run_id }}
      apply-run-attempt: ${{ steps.promotion-lock.outputs.apply_run_attempt }}
      apply-head-sha: ${{ steps.promotion-lock.outputs.apply_head_sha }}
      mode: ${{ steps.promotion-lock.outputs.mode }}
    steps:
      - uses: actions/checkout@0000000000000000000000000000000000000000
        with:
          ref: ${{ github.event.pull_request.base.sha }}
      - env:
          GH_TOKEN: ${{ github.token }}
          BASE_REF: ${{ github.base_ref }}
          BASE_SHA: ${{ github.event.pull_request.base.sha }}
          HEAD_SHA: ${{ github.event.pull_request.head.sha }}
          DEFAULT_BRANCH: ${{ github.event.repository.default_branch }}
        run: make deploy-source-check RUNNER_MODE=host
      - id: promotion-lock
        env:
          PROMOTION_LOCK_FILE: out/promotion-lock.json
        run: make promotion-lock-gate RUNNER_MODE=host
      - uses: actions/upload-artifact@0000000000000000000000000000000000000000
        with:
          name: promotion-lock-${{ github.run_attempt }}
          path: out/promotion-lock.json
          if-no-files-found: error
      - env:
          GH_TOKEN: ${{ github.token }}
          BASE_REF: ${{ github.base_ref }}
          HEAD_SHA: ${{ github.event.pull_request.head.sha }}
          PR_NUMBER: ${{ github.event.pull_request.number }}
        run: make promotion-egress-gate RUNNER_MODE=host
`,
		"wf/a.yaml": withTriggers(treeDecl, treeBranches, "a.yaml", "on:\n  workflow_call:\njobs:\n  a:\n    runs-on: x\n    permissions:\n      contents: read\n"),
		"wf/b.yaml": withTriggers(treeDecl, treeBranches, "b.yaml", "on:\n  workflow_call:\njobs:\n  b:\n    runs-on: x\n    permissions:\n      contents: read\n"),
	}
}

// editorconfig-checker-enable

func treeWith(files map[string]string) map[string]string {
	tree := validTree()
	for k, v := range files {
		if v == "" {
			delete(tree, k)
			continue
		}
		tree[k] = v
	}
	return tree
}

// withCallers は、tree の checks.json と呼ばれる workflow から、check-callers の区間を make check-callers-apply と同じに
// 作り直した tree を返す。作れない木は fixture の誤りなので panic にする。
func withCallers(tree map[string]string) map[string]string {
	d, err := checksdecl.Parse([]byte(tree["checks.json"]))
	if err != nil {
		panic(err)
	}
	read := func(w string) ([]byte, error) {
		s, ok := tree["wf/"+w]
		if !ok {
			return nil, os.ErrNotExist
		}
		return []byte(s), nil
	}
	for _, tg := range checkcallers.Targets() {
		if !tg.Applies(d) {
			continue
		}
		r, err := checkcallers.Render(tg, d, read)
		if err != nil {
			panic(err)
		}
		out, err := checkcallers.Replace([]byte(tree["wf/"+tg.File]), r)
		if err != nil {
			panic(err)
		}
		tree["wf/"+tg.File] = string(out)
	}
	return tree
}

// editorconfig-checker-disable -- raw string の fixture は埋め込んだ YAML の字下げを持つ。撤回: fixture を外部ファイルへ移したとき

// planJudgeTree は、validTree に env admin の plan の検査（context は plan-admin-identity）を足し、その判定の job が
// 判定の step より前に downloadStep を inline で持つ木を返す。go-modules の action は置かない。
func planJudgeTree() map[string]string {
	tree := validTree()
	tree["checks.json"] = `{"checks": [
  {"name": "a", "workflow": "a.yaml", "paths": [], "scope": "tree", "required": true},
  {"name": "b", "workflow": "b.yaml", "paths": ["x/**", ".github/workflows/b.yaml"], "scope": "change", "required": true},
  {"name": "terraform-plan-admin", "workflow": "terraform-plan-admin.yaml", "paths": [], "scope": "tree", "required": true, "plan_env": "admin", "contexts": ["plan-admin-identity"]}
]}`
	d := checksdecl.Decl{Checks: append(slices.Clone(treeDecl.Checks), checksdecl.Check{
		Name: "terraform-plan-admin", Workflow: "terraform-plan-admin.yaml", Scope: checksdecl.ScopeTree, Required: boolPtr(true), PlanEnv: "admin", Contexts: []string{"plan-admin-identity"},
	})}
	tree["wf/terraform-plan-admin.yaml"] = "on:\n  workflow_call:\njobs:\n  p:\n    runs-on: x\n    permissions:\n      contents: read\n"
	tree["wf/plan-gate.yaml"] = withTriggers(d, treeBranches, "plan-gate.yaml", strings.NewReplacer("  pull_request:\n", "", "p1", "terraform-plan-admin",
		"      id-token: write\n", "", "    secrets:\n      TOKEN: ${{ secrets.TOKEN }}\n", "").Replace(planSrc))
	tree["wf/deploy-gate-admin.yaml"] += `  run-plan-admin-identity:
    needs: deploy-source-check-admin
    runs-on: x
    steps:
      - run: make ci-plan-admin-identity RUNNER_MODE=host
  plan-admin-identity:
    needs: [run-plan-admin-identity]
    if: ${{ always() }}
    runs-on: x
    permissions:
      contents: read
    steps:
` + downloadStep + `      - name: Judge the identity plan
        env:
          NEEDS: ${{ toJSON(needs) }}
        run: make ci-needs-judge RUNNER_MODE=host
`
	return withCallers(tree)
}

// editorconfig-checker-enable

var goModulesAction = "runs:\n  using: composite\n  steps:" + strings.ReplaceAll("\n"+strings.TrimSuffix(downloadStep, "\n"), "\n  ", "\n") + "\n"

func treeFiles() ([]string, error) {
	return []string{"x/a.go", "y.md", ".github/workflows/b.yaml"}, nil
}

func runArgs(root string) []string {
	return []string{
		"-rulesets", filepath.Join(root, "rulesets"),
		"-checks", filepath.Join(root, "checks.json"),
		"-branches", filepath.Join(root, "branches.json"),
		"-workflows", filepath.Join(root, "wf"),
	}
}

// literalTreeCheck と literalChangeCheck は、validTree の a.yaml と b.yaml を手で書いたもの。生成器（lib/checktriggers）から
// 作ると、生成と照合が一緒に退化したときに期待値も追従して、照合が何も落とさなくなったことに気付けない。
const literalTreeCheck = "on:\n" +
	"  # check-triggers:begin\n" +
	"  pull_request:\n" +
	"    types: [opened, synchronize, reopened]\n" +
	"    branches:\n      - 'release/**'\n      - 'hotfix/**'\n" +
	"  push:\n" +
	"    branches:\n      - 'release/**'\n      - 'hotfix/**'\n" +
	"  # check-triggers:end\n" +
	"  workflow_call:\n" +
	"\n" +
	"name: X\n" +
	"# check-triggers-title:begin\n" +
	"run-name: ${{ github.event.pull_request && format('pr={0} base={1} action={2}', github.event.pull_request.number, github.base_ref, github.event.action) || github.workflow }}\n" +
	"# check-triggers-title:end\n" +
	"# check-triggers-concurrency:begin\n" +
	"concurrency:\n" +
	"  group: a-${{ github.workflow }}-${{ (github.event_name == 'pull_request' || github.event_name == 'push') && github.ref || github.run_id }}\n" +
	"  cancel-in-progress: true\n" +
	"# check-triggers-concurrency:end\n" +
	"jobs:\n  a:\n    runs-on: x\n    permissions:\n      contents: read\n"

const literalChangeCheck = "on:\n" +
	"  # check-triggers:begin\n" +
	"  pull_request:\n" +
	"    types: [opened, synchronize, reopened]\n" +
	"    branches:\n      - 'release/**'\n      - 'hotfix/**'\n" +
	"    paths:\n      - 'x'\n      - 'x/**'\n      - '.github/workflows/b.yaml'\n" +
	"  # check-triggers:end\n" +
	"  workflow_call:\n" +
	"\n" +
	"name: X\n" +
	"# check-triggers-title:begin\n" +
	"run-name: ${{ github.event.pull_request && format('pr={0} base={1} action={2}', github.event.pull_request.number, github.base_ref, github.event.action) || github.workflow }}\n" +
	"# check-triggers-title:end\n" +
	"# check-triggers-concurrency:begin\n" +
	"concurrency:\n" +
	"  group: b-${{ github.workflow }}-${{ (github.event_name == 'pull_request' || github.event_name == 'push') && github.ref || github.run_id }}\n" +
	"  cancel-in-progress: true\n" +
	"# check-triggers-concurrency:end\n" +
	"jobs:\n  b:\n    runs-on: x\n    permissions:\n      contents: read\n"

func Test_run(t *testing.T) {
	t.Parallel()

	t.Run("手で書いた検査と線の検証", func(t *testing.T) {
		t.Parallel()

		lineVerify := validTree()["wf/line-verify.yaml"]
		check := func(t *testing.T, file, src string) (string, error) {
			t.Helper()
			files := map[string]string{"wf/a.yaml": literalTreeCheck, "wf/b.yaml": literalChangeCheck}
			files[file] = src
			var out bytes.Buffer
			err := run(runArgs(writeFixture(t, treeWith(files))), treeFiles, &out)
			return out.String(), err
		}

		t.Run("決めた形なら通る", func(t *testing.T) {
			t.Parallel()
			out, err := check(t, "wf/line-verify.yaml", lineVerify)
			require.NoError(t, err, out)
		})

		const generated = "起動条件か題か concurrency が、検査の宣言から生成したものと違います"
		for name, c := range map[string]struct{ file, src, from, to string }{
			"木の検査の push が無い":              {"wf/a.yaml", literalTreeCheck, "  push:\n    branches:\n      - 'release/**'\n      - 'hotfix/**'\n", ""},
			"木の検査の push を path で絞る":       {"wf/a.yaml", literalTreeCheck, "  push:\n", "  push:\n    paths:\n      - 'x/**'\n"},
			"木の検査の push が片方の線だけ":          {"wf/a.yaml", literalTreeCheck, "      - 'hotfix/**'\n  # check-triggers:end\n", "  # check-triggers:end\n"},
			"木の検査の後の run が前の run を取り消さない": {"wf/a.yaml", literalTreeCheck, "cancel-in-progress: true", "cancel-in-progress: false"},
			"題が Pull Request の番号を示さない":    {"wf/b.yaml", literalChangeCheck, "pr={0} base={1}", "base={1}"},
			"差分で選ぶ検査の paths が無い":          {"wf/b.yaml", literalChangeCheck, "    paths:\n      - 'x'\n      - 'x/**'\n      - '.github/workflows/b.yaml'\n", ""},
			"差分で選ぶ検査の paths が1つ足りない":      {"wf/b.yaml", literalChangeCheck, "      - 'x/**'\n", ""},
			"差分で選ぶ検査が線への push でも起動する":     {"wf/b.yaml", literalChangeCheck, "  # check-triggers:end\n", "  push:\n    branches:\n      - 'release/**'\n      - 'hotfix/**'\n  # check-triggers:end\n"},
		} {
			t.Run(name+"なら、その workflow を名指して落ちる", func(t *testing.T) {
				t.Parallel()
				require.Contains(t, c.src, c.from)
				out, err := check(t, c.file, strings.Replace(c.src, c.from, c.to, 1))
				require.ErrorIs(t, err, errViolations)
				assert.Contains(t, out, "1 件の不整合")
				assert.Contains(t, out, "/"+c.file+"\n    :2  "+generated)
			})
		}

		t.Run("差分で選ぶ検査の job が Pull Request へ書く権限を持てば、その行を名指して落ちる", func(t *testing.T) {
			t.Parallel()
			before, _, found := strings.Cut(literalChangeCheck, "    permissions:\n")
			require.True(t, found)
			line := strings.Count(before, "\n") + 1
			out, err := check(t, "wf/b.yaml", strings.Replace(literalChangeCheck, "      contents: read\n", "      contents: read\n      pull-requests: write\n", 1))
			require.ErrorIs(t, err, errViolations)
			assert.Contains(t, out, fmt.Sprintf("/wf/b.yaml\n    :%d  検査の workflow の job `b` が `pull-requests: write` を持っています", line))
		})

		for name, c := range map[string]struct{ from, to, want string }{
			"push を path で絞る":        {"  push:\n", "  push:\n    paths:\n      - 'x/**'\n", "line-verify.yaml の push が線（release/**・hotfix/**）を path で絞らずに含みません"},
			"後の run が前の run を取り消さない": {"cancel-in-progress: true", "cancel-in-progress: false", "concurrency は `group: line-verify-${{ github.ref }}` と `cancel-in-progress: true` だけにします"},
			"YAML が壊れている":            {"on:\n", "on: [\n", "workflow を解釈できません"},
		} {
			t.Run("線の検証の"+name+"なら、その workflow を名指して落ちる", func(t *testing.T) {
				t.Parallel()
				require.Contains(t, lineVerify, c.from)
				out, err := check(t, "wf/line-verify.yaml", strings.Replace(lineVerify, c.from, c.to, 1))
				require.ErrorIs(t, err, errViolations)
				_, after, found := strings.Cut(out, "/wf/line-verify.yaml\n")
				require.True(t, found, out)
				assert.Contains(t, after, c.want)
			})
		}
	})

	t.Run("code scanning の既定ブランチの更新", func(t *testing.T) {
		t.Parallel()

		t.Run("線への push で送れる形の、木の検査の workflow は通る", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			require.NoError(t, run(runArgs(writeFixture(t, scanTree(nil))), treeFiles, &out), out.String())
		})

		t.Run("起動が schedule と workflow_dispatch だけの SARIF を送る workflow は、線への push で起動しなくても通る", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			require.NoError(t, run(runArgs(writeFixture(t, scanTree(map[string]string{"wf/w.yaml": "on:\n  schedule:\n    - cron: '0 0 * * 1'\n  workflow_dispatch:\njobs:\n  w:\n    runs-on: x\n    permissions:\n      security-events: write\n    steps:\n      - uses: github/codeql-action/upload-sarif@0123456789abcdef0123456789abcdef01234567\n"}))), treeFiles, &out), out.String())
		})

		for name, c := range map[string]struct {
			files map[string]string
			want  string
		}{
			"自身の push から片方の線を外す": {
				map[string]string{"wf/a.yaml": strings.Replace(scanTree(nil)["wf/a.yaml"], "  push:\n    branches:\n      - 'release/**'\n      - 'hotfix/**'\n", "  push:\n    branches:\n      - 'release/**'\n", 1)},
				"\n    :8  " + scanPrefix + "a.yaml は SARIF を送る step を持ちますが、自身の push が線（release/**・hotfix/**）を path で絞らずに含みません",
			},
			"送る job から security-events: write を外す": {
				map[string]string{"wf/a.yaml": strings.Replace(scanTree(nil)["wf/a.yaml"], "security-events: write", "contents: read", 1)},
				"/wf/a.yaml\n    :21  " + scanPrefix + "SARIF を送る step を持つ job `a` の実効の permissions",
			},
			"送る step の if: を許した形の外にする": {
				map[string]string{"wf/a.yaml": strings.Replace(scanTree(nil)["wf/a.yaml"], "if: always()", "if: ${{ false }}", 1)},
				"/wf/a.yaml\n    :27  " + scanPrefix + "job `a` の SARIF を送る step の if: が、許した形",
			},
			"線への push で起動しない workflow が送る composite action を使う": {
				map[string]string{
					"actions/up/action.yaml": "runs:\n  using: composite\n  steps:\n    - uses: github/codeql-action/upload-sarif@v4\n",
					"wf/b.yaml":              withTriggers(treeDecl, treeBranches, "b.yaml", "on:\n  workflow_call:\njobs:\n  b:\n    runs-on: x\n    steps:\n      - uses: ./.github/actions/up\n"),
				},
				"/wf/b.yaml\n    :1  " + scanPrefix + "b.yaml は SARIF を送る step を持ちますが",
			},
			"木の検査の workflow の送る composite action の中の送る step を if: false にする": {
				map[string]string{
					"actions/up/action.yaml": "runs:\n  using: composite\n  steps:\n    - if: ${{ false }}\n      uses: github/codeql-action/upload-sarif@v4\n",
					"wf/a.yaml":              strings.Replace(scanTree(nil)["wf/a.yaml"], "uses: github/codeql-action/upload-sarif@0123456789abcdef0123456789abcdef01234567", "uses: ./.github/actions/up", 1),
				},
				"/actions/up/action.yaml\n    :4  " + scanPrefix + "composite action `.github/actions/up` の、SARIF の送信へ至る step の if: が、許した形",
			},
			"送る step の失敗をどの起動でも許す": {
				map[string]string{"wf/a.yaml": strings.Replace(scanTree(nil)["wf/a.yaml"], "if: always()\n", "if: always()\n        continue-on-error: true\n", 1)},
				"/wf/a.yaml\n    :28  " + scanPrefix + "job `a` の SARIF を送る step の continue-on-error が",
			},
			"検査の本体を Pull Request に限る": {
				map[string]string{"wf/a.yaml": strings.Replace(scanTree(nil)["wf/a.yaml"], "      - run: make scan\n", "      - run: make scan\n        if: github.event_name == 'pull_request'\n", 1)},
				"/wf/a.yaml\n    :21  検査の workflow の job `a` に、検査の本体になる step",
			},
			"schedule と workflow_dispatch に repository_dispatch を足した SARIF を送る workflow が、線への push で起動しない": {
				map[string]string{"wf/w.yaml": strings.Replace("on:\n  schedule:\n    - cron: '0 0 * * 1'\n  workflow_dispatch:\njobs:\n  w:\n    runs-on: x\n    permissions:\n      security-events: write\n    steps:\n      - uses: github/codeql-action/upload-sarif@0123456789abcdef0123456789abcdef01234567\n", "  workflow_dispatch:\n", "  workflow_dispatch:\n  repository_dispatch:\n", 1)},
				"/wf/w.yaml\n    :1  " + scanPrefix + "w.yaml は SARIF を送る step を持ちますが",
			},
			"起動が空のマッピングの SARIF を送る workflow が、線への push で起動しない": {
				map[string]string{"wf/w.yaml": "on: {}\njobs:\n  w:\n    runs-on: x\n    permissions:\n      security-events: write\n    steps:\n      - uses: github/codeql-action/upload-sarif@0123456789abcdef0123456789abcdef01234567\n"},
				"/wf/w.yaml\n    :1  " + scanPrefix + "w.yaml は SARIF を送る step を持ちますが",
			},
		} {
			t.Run(name+"と、ファイルと行を名指して落ちる", func(t *testing.T) {
				t.Parallel()
				var out bytes.Buffer
				require.ErrorIs(t, run(runArgs(writeFixture(t, scanTree(c.files))), treeFiles, &out), errViolations)
				assert.Contains(t, out.String(), c.want)
			})
		}

		t.Run("composite action の定義が読めなければ、判定せずに errActions で落ちる", func(t *testing.T) {
			t.Parallel()
			root := writeFixture(t, scanTree(map[string]string{"actions/up/action.yaml": "runs: [\n"}))
			require.ErrorIs(t, run(runArgs(root), treeFiles, &bytes.Buffer{}), errActions)
		})
	})

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("admin の受付の配線から draft の切り替えの起動を外すと、入口が違反として落ちる", func(t *testing.T) {
			t.Parallel()
			tree := validTree()
			tree["wf/deploy-gate-admin.yaml"] = strings.Replace(tree["wf/deploy-gate-admin.yaml"], ", converted_to_draft", "", 1)
			root := writeFixture(t, tree)
			var out bytes.Buffer
			require.ErrorIs(t, run(runArgs(root), treeFiles, &out), errViolations)
			assert.Contains(t, out.String(), "（無いもの: converted_to_draft）")
		})

		t.Run("宣言と workflow が一致すれば件数を出して通る", func(t *testing.T) {
			t.Parallel()
			root := writeFixture(t, validTree())
			var out bytes.Buffer
			require.NoError(t, run(runArgs(root), treeFiles, &out))
			assert.Contains(t, out.String(), "ruleset の required context 4 件、検査 2 件と workflow 6 件")
		})

		t.Run("go-modules の action が在れば、plan の判定の job は判定の step より前に正本と同じ download の step を持てる", func(t *testing.T) {
			t.Parallel()
			tree := planJudgeTree()
			tree["actions/go-modules/action.yaml"] = goModulesAction
			var out bytes.Buffer
			require.NoError(t, run(runArgs(writeFixture(t, tree)), treeFiles, &out), out.String())
			assert.Contains(t, out.String(), "検査 3 件と workflow 8 件")
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("go-modules の action が在るのに読めなければ、判定せずに読めないで落ちる", func(t *testing.T) {
			t.Parallel()
			root := writeFixture(t, treeWith(map[string]string{"actions/go-modules/action.yaml": "runs: [\n"}))
			require.ErrorIs(t, run(runArgs(root), treeFiles, &bytes.Buffer{}), gomodules.ErrUnreadable)
		})

		t.Run("go-modules の action の正本が環境を替える形を持てば、判定せずに落ちる", func(t *testing.T) {
			t.Parallel()
			action := "runs:\n  using: composite\n  steps:\n    - name: Download Go modules\n      shell: bash\n      run: |\n        GOWORK=off go -C scripts mod download\n        echo X=1 >> \"$GITHUB_ENV\"\n"
			root := writeFixture(t, treeWith(map[string]string{"actions/go-modules/action.yaml": action}))
			require.ErrorIs(t, run(runArgs(root), treeFiles, &bytes.Buffer{}), gomodules.ErrUnsafe)
		})

		t.Run("go-modules の action が無ければ、plan の判定の job の download の step も run: として落ちる", func(t *testing.T) {
			t.Parallel()
			tree := planJudgeTree()
			src := tree["wf/deploy-gate-admin.yaml"]
			at := strings.Index(src, downloadStep) + strings.Index(downloadStep, "        run: |")
			var out bytes.Buffer
			require.ErrorIs(t, run(runArgs(writeFixture(t, tree)), treeFiles, &out), errViolations)
			assert.Contains(t, out.String(), fmt.Sprintf(":%d  job `plan-admin-identity` の判定の step より前の step に run: を置けません", strings.Count(src[:at], "\n")+1))
		})

		t.Run("違反は件数とともに、ファイルの順に並べて落ちる", func(t *testing.T) {
			t.Parallel()
			root := writeFixture(t, treeWith(map[string]string{
				"wf/b.yaml": "on:\n  pull_request:\n  workflow_call:\njobs:\n  b:\n    runs-on: x\n    permissions:\n      contents: read\n",
				"wf/a.yaml": "on:\n  pull_request:\n  workflow_call:\njobs:\n  a:\n    runs-on: x\n    permissions:\n      contents: read\n",
			}))
			var out bytes.Buffer
			err := run(runArgs(root), treeFiles, &out)
			require.Error(t, err)
			assert.Contains(t, out.String(), "2 件の不整合")
			assert.Less(t, strings.Index(out.String(), "a.yaml"), strings.Index(out.String(), "b.yaml"))
		})

		legacy := `{"rules": [{"type": "required_status_checks", "parameters": {"required_status_checks": [{"context": "a"}]}}]}`
		for name, c := range map[string]struct {
			files map[string]string
			want  string
		}{
			"検査の workflow が、印の外で pull_request で起動する": {
				map[string]string{"wf/a.yaml": "on:\n  pull_request:\n  workflow_call:\njobs:\n  a:\n    runs-on: x\n    permissions:\n      contents: read\n"},
				"生成した起動条件を読めません",
			},
			"呼ばれる workflow の job が if: x を持つ": {
				map[string]string{"wf/a.yaml": "on:\n  workflow_call:\njobs:\n  a:\n    if: x\n    runs-on: x\n"},
				"job `a` の if: が always() ではありません",
			},
			"古い単一の ruleset の宣言が木に在っても、検査の workflow が、印の外で pull_request で起動する": {
				map[string]string{
					"branch-protection.json":                  legacy,
					".github/settings/branch-protection.json": legacy,
					"wf/a.yaml": "on:\n  pull_request:\n  workflow_call:\njobs:\n  a:\n    if: github.event_name == 'pull_request'\n    runs-on: x\n",
				},
				"生成した起動条件を読めません",
			},
			"デプロイブランチの ruleset の context の workflow の types が edited を欠く": {
				map[string]string{"wf/deploy-gate-admin.yaml": "on:\n  pull_request:\n    types: [opened, synchronize, reopened]\n    branches: # branch-set: deploy-env:admin\n      - 'admin'\njobs:\n  deploy-source-check-admin:\n    runs-on: x\n"},
				"（無いもの: edited）",
			},
		} {
			t.Run(name+"なら落ちる", func(t *testing.T) {
				t.Parallel()
				root := writeFixture(t, treeWith(c.files))
				var out bytes.Buffer
				require.ErrorIs(t, run(runArgs(root), treeFiles, &out), errViolations)
				assert.Contains(t, out.String(), c.want)
			})
		}

		t.Run("ci-gate.yaml が無ければ落ちる", func(t *testing.T) {
			t.Parallel()
			root := writeFixture(t, treeWith(map[string]string{"wf/ci-gate.yaml": ""}))
			var out bytes.Buffer
			require.ErrorIs(t, run(runArgs(root), treeFiles, &out), errViolations)
			assert.Contains(t, out.String(), "ci-gate.yaml がありません")
		})

		// 入口が新しい検査を呼ばなくなっても、関数を直接呼ぶテストは緑のままである。
		t.Run("出所の検査の step の BASE_REF が Pull Request の base でなければ、入口で落ちる", func(t *testing.T) {
			t.Parallel()
			tree := validTree()
			tree["wf/deploy-gate-admin.yaml"] = strings.Replace(tree["wf/deploy-gate-admin.yaml"], "BASE_REF: ${{ github.base_ref }}", "BASE_REF: develop", 1)
			var out bytes.Buffer
			require.ErrorIs(t, run(runArgs(writeFixture(t, tree)), treeFiles, &out), errViolations)
			assert.Contains(t, out.String(), "出所の検査の job `deploy-source-check-admin` の `make deploy-source-check RUNNER_MODE=host` の step の env は")
		})

		t.Run("Pull Request の workflow の plan の本体に宣言の context が無ければ、入口で落ちる", func(t *testing.T) {
			t.Parallel()
			tree := treeWith(map[string]string{"wf/extra.yaml": "on:\n  pull_request:\njobs:\n  extra-plan:\n    runs-on: x\n    steps:\n      - run: make ci-plan-dev-workload RUNNER_MODE=host\n"})
			var out bytes.Buffer
			require.ErrorIs(t, run(runArgs(writeFixture(t, tree)), treeFiles, &out), errViolations)
			assert.Contains(t, out.String(), "job `extra-plan` は Pull Request で make ci-plan-dev-workload を走らせますが")
		})

		t.Run("線の ruleset の違反は、-rulesets のディレクトリの、その線のファイルへ報告する", func(t *testing.T) {
			t.Parallel()
			root := writeFixture(t, treeWith(map[string]string{
				"rulesets/hotfix.json": `{"rules": [{"type": "required_status_checks", "parameters": {"required_status_checks": [{"context": "ci-gate"}, {"context": "build"}]}}]}`,
				"wf/ci.yaml":           "on:\n  pull_request:\njobs:\n  build:\n    runs-on: x\n",
			}))
			var out bytes.Buffer
			require.ErrorIs(t, run(runArgs(root), treeFiles, &out), errViolations)
			assert.Contains(t, out.String(), "2 件の不整合", "ci.yaml が宣言に無いまま線への Pull Request で起動することも挙げる")
			assert.Contains(t, out.String(), "  "+filepath.Join(root, "rulesets", "hotfix.json")+"\n")
			assert.Contains(t, out.String(), "（実際: [ci-gate, build]）")
		})

		for _, name := range []string{"release.json", "hotfix.json"} {
			t.Run("線の役割の ruleset の "+name+" が無ければ、そのファイルの違反として落ちる", func(t *testing.T) {
				t.Parallel()
				root := writeFixture(t, treeWith(map[string]string{"rulesets/" + name: ""}))
				var out bytes.Buffer
				require.ErrorIs(t, run(runArgs(root), treeFiles, &out), errViolations)
				assert.Contains(t, out.String(), "1 件の不整合")
				assert.Contains(t, out.String(), "  "+filepath.Join(root, "rulesets", name)+"\n")
			})
		}

		t.Run("線の役割にもデプロイブランチにも無い名前の ruleset があれば落ちる", func(t *testing.T) {
			t.Parallel()
			root := writeFixture(t, treeWith(map[string]string{"rulesets/common.json": `{"rules": [{"type": "required_status_checks", "parameters": {"required_status_checks": [{"context": "ci-gate"}]}}]}`}))
			var out bytes.Buffer
			require.ErrorIs(t, run(runArgs(root), treeFiles, &out), errViolations)
			assert.Contains(t, out.String(), "ruleset common.json の名前が、線の役割")
		})

		t.Run("検査の paths の pattern が木のどのファイルにも当たらなければ落ちる", func(t *testing.T) {
			t.Parallel()
			root := writeFixture(t, validTree())
			var out bytes.Buffer
			require.ErrorIs(t, run(runArgs(root), func() ([]string, error) { return []string{"y.md", ".github/workflows/b.yaml"}, nil }, &out), errViolations)
			assert.Contains(t, out.String(), "1 件の不整合")
			assert.Contains(t, out.String(), "検査 `b` の paths の `x/**` が、リポジトリの木のどのファイルにも当たりません")
		})

		t.Run("木のファイルの一覧を得られなければ落ちる", func(t *testing.T) {
			t.Parallel()
			root := writeFixture(t, validTree())
			require.ErrorIs(t, run(runArgs(root), func() ([]string, error) { return nil, errListFixture }, &bytes.Buffer{}), errListFixture)
		})

		t.Run("解釈できない workflow は違反として報告する", func(t *testing.T) {
			t.Parallel()
			root := writeFixture(t, treeWith(map[string]string{"wf/broken.yaml": "on: [\n"}))
			var out bytes.Buffer
			require.ErrorIs(t, run(runArgs(root), treeFiles, &out), errViolations)
			assert.Contains(t, out.String(), "workflow を解釈できません")
		})
	})

	t.Run("退化した入力", func(t *testing.T) {
		t.Parallel()

		for name, c := range map[string]struct {
			files map[string]string
			want  error
		}{
			"rulesets/ が無ければ読めない":               {map[string]string{"rulesets/release.json": "", "rulesets/hotfix.json": "", "rulesets/admin.json": ""}, requiredchecks.ErrRead},
			"rulesets/ が空なら0件":                  {map[string]string{"rulesets/release.json": "", "rulesets/hotfix.json": "", "rulesets/admin.json": "", "rulesets/README.md": "x"}, requiredchecks.ErrNone},
			"required を持たない ruleset が1つでもあれば0件": {map[string]string{"rulesets/hotfix.json": `{"rules": [{"type": "deletion"}]}`}, requiredchecks.ErrNone},
			"checks.json が無ければ読めない":             {map[string]string{"checks.json": ""}, checksdecl.ErrDecl},
			"checks.json を解釈できなければ読めない":         {map[string]string{"checks.json": "nope"}, checksdecl.ErrDecl},
			"検査が0件なら0件":                         {map[string]string{"checks.json": `{"checks": []}`}, checksdecl.ErrNoChecks},
			"線の検証の検査が0件なら0件":                    {map[string]string{"checks.json": `{"checks": [{"name": "b", "workflow": "b.yaml", "paths": [], "scope": "change", "required": true}]}`}, checksdecl.ErrNoChecks},
			// 宛先ごとの印の集合は branches.json で展開する。読めないまま通すと、起動先と required の宛先を照らさない。
			"branches.json を解釈できなければ読めない": {map[string]string{"branches.json": "nope"}, branchdecl.ErrDeclaration},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				root := writeFixture(t, treeWith(c.files))
				require.ErrorIs(t, run(runArgs(root), treeFiles, &bytes.Buffer{}), c.want)
			})
		}

		t.Run("branches.json が無ければ成功で返らない", func(t *testing.T) {
			t.Parallel()
			root := writeFixture(t, treeWith(map[string]string{"branches.json": ""}))
			require.ErrorIs(t, run(runArgs(root), treeFiles, &bytes.Buffer{}), fs.ErrNotExist)
		})

		t.Run("木のファイルが0件なら0件", func(t *testing.T) {
			t.Parallel()
			root := writeFixture(t, validTree())
			require.ErrorIs(t, run(runArgs(root), func() ([]string, error) { return nil, nil }, &bytes.Buffer{}), errNoFiles)
		})

		t.Run("呼ばれる workflow がすべて解釈できなければ、成功で返らない", func(t *testing.T) {
			t.Parallel()
			root := writeFixture(t, treeWith(map[string]string{"wf/a.yaml": "on: [\n", "wf/b.yaml": "on: [\n"}))
			var out bytes.Buffer
			require.ErrorIs(t, run(runArgs(root), treeFiles, &out), errViolations)
			assert.Contains(t, out.String(), "2 件の不整合")
			assert.Contains(t, out.String(), "workflow を解釈できません")
		})

		t.Run("workflow のディレクトリが無ければ落ちる", func(t *testing.T) {
			t.Parallel()
			root := writeFixture(t, validTree())
			args := runArgs(root)
			args[len(args)-1] = filepath.Join(root, "missing")
			require.Error(t, run(args, treeFiles, &bytes.Buffer{}))
		})
	})
}

func Test_gitLsFiles(t *testing.T) {
	t.Parallel()

	t.Run("追跡されているファイルだけを root からの path で返す", func(t *testing.T) {
		t.Parallel()
		root := writeFixture(t, map[string]string{"a.txt": "a", "dir/b.txt": "b", "untracked.txt": "u"})
		for _, args := range [][]string{{"init", "-q"}, {"add", "a.txt", "dir/b.txt"}} {
			require.NoError(t, exec.CommandContext(t.Context(), "git", append([]string{"-C", root}, args...)...).Run())
		}
		got, err := gitLsFiles(root)
		require.NoError(t, err)
		assert.Equal(t, []string{"a.txt", "dir/b.txt"}, got)
	})

	t.Run("リポジトリでなければ番兵で返す", func(t *testing.T) {
		t.Parallel()
		_, err := gitLsFiles(t.TempDir())
		require.ErrorIs(t, err, errLsFiles)
	})
}

func Test_pathFindings(t *testing.T) {
	t.Parallel()

	check := func(name string, paths ...string) checksdecl.Check { return checksdecl.Check{Name: name, Paths: paths} }
	files := []string{"scripts/a/b.go", "mise.toml"}

	t.Run("どの pattern もどれかのファイルに当たり、paths が空の検査は見なければ違反0件", func(t *testing.T) {
		t.Parallel()
		decl := checksdecl.Decl{Checks: []checksdecl.Check{check("a", "scripts/**", "**/*.go", "mise.toml"), check("always")}}
		assert.Empty(t, pathFindings(decl, "checks.json", files))
		assert.Empty(t, pathFindings(checksdecl.Decl{Checks: []checksdecl.Check{check("always")}}, "checks.json", nil))
	})

	t.Run("当たらない pattern ごとに、検査と pattern を名指して宣言へ報告する", func(t *testing.T) {
		t.Parallel()
		decl := checksdecl.Decl{Checks: []checksdecl.Check{check("a", "mise.toml", "env/**"), check("b", "docs/*.md")}}
		got := pathFindings(decl, "checks.json", files)
		require.Len(t, got, 2)
		assert.Equal(t, "checks.json", got[0].File)
		assert.Contains(t, got[0].Message, "検査 `a` の paths の `env/**`")
		assert.Contains(t, got[1].Message, "検査 `b` の paths の `docs/*.md`")
	})
}

func Test_readWorkflows(t *testing.T) {
	t.Parallel()

	t.Run("yaml と yml を拾い、それ以外を落とす", func(t *testing.T) {
		t.Parallel()
		root := writeFixture(t, map[string]string{
			"wf/a.yaml": "x", "wf/b.yml": "y", "wf/README.md": "z",
		})
		got, err := readWorkflows(filepath.Join(root, "wf"))
		require.NoError(t, err)
		require.Len(t, got, 2)
		assert.Contains(t, got[0].File, "a.yaml")
	})

	t.Run("サブディレクトリは対象にしない", func(t *testing.T) {
		t.Parallel()
		root := writeFixture(t, map[string]string{"wf/a.yaml": "x", "wf/sub/b.yaml": "y"})
		got, err := readWorkflows(filepath.Join(root, "wf"))
		require.NoError(t, err)
		assert.Len(t, got, 1)
	})

	t.Run("在るのに読めない workflow があればエラー", func(t *testing.T) {
		t.Parallel()
		root := writeFixture(t, map[string]string{"wf/a.yaml": "x"})
		require.NoError(t, os.Symlink("missing.yaml", filepath.Join(root, "wf", "b.yaml")))
		_, err := readWorkflows(filepath.Join(root, "wf"))
		require.ErrorIs(t, err, fs.ErrNotExist)
	})

	t.Run("ディレクトリが無ければエラー", func(t *testing.T) {
		t.Parallel()
		_, err := readWorkflows(filepath.Join(t.TempDir(), "missing"))
		require.Error(t, err)
	})
}
