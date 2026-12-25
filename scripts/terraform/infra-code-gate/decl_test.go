package main

import (
	"bytes"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"scripts/lib/checksdecl"
	"scripts/lib/lintreport"
	"scripts/lib/testenv"
)

func ptr[T any](v T) *T { return &v }

const testDeclPath = "conftest/hcl/infra_code/decl.json"

func writeFile(t *testing.T, p, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o750))
	require.NoError(t, os.WriteFile(p, []byte(content), 0o600))
}

const acceptedADR = "# ADR-0001: x\n\n- Status: Accepted\n\n## Why native integration cannot solve it\n\n## Inputs and outputs\n\n## Failure handling\n\n## Why business requirement changes do not require modification\n"

const declOK = `{"infra_code_decl": {` +
	`"types": {"resource.aws_s3_bucket": {"executes_code": false}, "resource.aws_lambda_function": {"executes_code": true, "path_args": ["filename"]}},` +
	`"providers": {"registry.terraform.io/hashicorp/aws": {"command_blocks": []}},` +
	`"languages": {"python": {"contexts": ["python-test"]}},` +
	`"allowlist": [` +
	`{"id": "usecases/x/internal/fn#resource.aws_lambda_function.f", "owner": "repository", "source": "usecases/x/internal/fn/src", "language": "python", "adr": "x/fn-runtime", "reasons": ["type"]},` +
	`{"id": "usecases/x#resource.aws_lambda_function.g", "owner": "external", "repository": "github.com/org/app", "reasons": ["type", "provisioner"]}` +
	`]}}`

// gateRequired は、buildRepo の木で検出の検査の paths が持たなければならない pattern と、それだけが覆う入力（違反に出る
// 名前）です。本体の一覧（codeownerTargets・runInputs ほか）から写さずに書く —— 本体から入力が1つ消えれば、ここで
// 外した pattern の違反にその入力が出なくなって落ちる。
var gateRequired = map[string][]string{
	"Makefile":                      {"Makefile"},
	".makefiles/**":                 {".makefiles/", ".makefiles/terraform/infra-code.mk", ".makefiles/terraform/hcl-input.mk", ".makefiles/gate.mk", ".makefiles/runner.mk"},
	"docker-compose.yaml":           {"docker-compose.yaml"},
	"docker/tools/Dockerfile":       {"docker/tools/Dockerfile"},
	"mise.toml":                     {"mise.toml"},
	"mise.lock":                     {"mise.lock"},
	"scripts/**":                    {"scripts/go.mod", "scripts/go.sum", "scripts/terraform/infra-code-gate/", "scripts/terraform/hcl-input/", "scripts/terraform/hcl-tally/", "scripts/workflow/tf-job-lint/", "scripts/lib/a/", "scripts/lib/b/", "scripts/lib/c/"},
	"conftest/**":                   {"conftest/hcl/", "conftest/hcl/infra_code/decl.json", "conftest/hcl/lib/", "conftest/hcl/infra_code/", "conftest/hcl/lib/fixtures/"},
	".github/settings/**":           {".github/settings/checks.json", ".github/settings/rulesets/"},
	".github/CODEOWNERS":            {".github/CODEOWNERS"},
	".github/workflows/**":          {".github/workflows/", ".github/workflows/terraform-gates.yaml", ".github/workflows/terraform-apply.yaml", ".github/workflows/terraform-unlock.yaml"},
	".github/actions/setup-mise/**": {".github/actions/setup-mise/"},
	".github/actions/go-modules/**": {".github/actions/go-modules/"},
	"usecases/**":                   {"usecases/", "usecases/x/internal/fn/src/", "usecases/x/docs/adr/"},
	"modules/**":                    {"modules/"},
	"env/**":                        {"env/"},
	"**/*.tf*":                      {"追跡している *.tf", "追跡している *.tf.json", "追跡している *.tftest.hcl", "追跡している *.tftest.json", "追跡している *.tfquery.hcl"},
	"**/.terraform*/**":             {"追跡している .terraform/ の下"},
}

// gatePathsOK は、検出の検査の paths のうち、buildRepo の木で検出が読む入力をすべて覆うものです。
var gatePathsOK = slices.Sorted(maps.Keys(gateRequired))

// checksWith は、terraform-gates.yaml を required の検査の workflow、lint.yaml を required でない検査の workflow とし、
// 検出の検査 infra-code-gate の paths を gatePaths とする検査の宣言です。
func checksWith(gatePaths []string) string {
	quoted := make([]string, len(gatePaths))
	for i, p := range gatePaths {
		quoted[i] = strconv.Quote(p)
	}
	return "{\"checks\": [\n" +
		"  {\"name\": \"terraform-gates\", \"workflow\": \"terraform-gates.yaml\", \"paths\": [], \"scope\": \"tree\", \"required\": true},\n" +
		"  {\"name\": \"infra-code-gate\", \"workflow\": \"terraform-gates.yaml\", \"paths\": [" + strings.Join(quoted, ", ") + "], \"scope\": \"tree\", \"required\": true},\n" +
		"  {\"name\": \"lint\", \"workflow\": \"lint.yaml\", \"paths\": [], \"scope\": \"change\", \"required\": false}\n" +
		"]}"
}

var checksOK = checksWith(gatePathsOK)

var gateWorkflowFixtures = map[string]string{
	"terraform-gates.yaml":  "on:\n  workflow_call:\njobs:\n  infra-code-gate:\n    steps:\n      - run: make infra-code-gate RUNNER_MODE=host\n  python-test:\n    runs-on: x\n",
	"terraform-unlock.yaml": "jobs:\n  u:\n    steps:\n      - run: make ci-unlock-admin-identity RUNNER_MODE=host\n",
	"terraform-apply.yaml":  "jobs:\n  a:\n    steps:\n      - run: |\n          make ci-apply-admin-identity RUNNER_MODE=host\n",
	"lint.yaml":             "jobs:\n  l:\n    steps:\n      # make infra-code-gate は走らせない\n      - name: make ci-apply-admin-identity の説明\n        run: make md-lint\n",
}

// goSourceFixtures は、検出の道具と、それが import するパッケージの最小の形です。lib/b はテストだけが、lib/c は
// lib/a だけが import します。
var goSourceFixtures = map[string]string{
	goModPath: "module example.com/m/scripts\n\ngo 1.22\n",
	"scripts/terraform/infra-code-gate/main.go":      "package main\n\nimport _ \"example.com/m/scripts/lib/a\"\n",
	"scripts/terraform/infra-code-gate/main_test.go": "package main\n\nimport (\n\t\"testing\"\n\n\t_ \"example.com/m/scripts/lib/b\"\n)\n",
	"scripts/terraform/hcl-input/main.go":            "package main\n",
	"scripts/terraform/hcl-tally/main.go":            "package main\n\nimport \"fmt\"\n",
	"scripts/workflow/tf-job-lint/main.go":           "package main\n",
	"scripts/lib/a/a.go":                             "package a\n\nimport _ \"example.com/m/scripts/lib/c\"\n",
	"scripts/lib/b/b.go":                             "package b\n",
	"scripts/lib/c/c.go":                             "package c\n",
}

// testDetectionTools は、makeFixtures の保護する入口が起動する道具のディレクトリです。
var testDetectionTools = []string{"scripts/terraform/hcl-input", "scripts/terraform/hcl-tally", "scripts/terraform/infra-code-gate", "scripts/workflow/tf-job-lint"}

// makeFixtures は、保護する入口を持つ起動の定義の最小の形です。入口は makeFixtures の4つの道具だけを起動する。
var makeFixtures = map[string]string{
	"Makefile":             "include .makefiles/runner.mk\ninclude .makefiles/gate.mk\n",
	".makefiles/runner.mk": "RUN_SCRIPT = sh -c 'go build ./$(1); exec ./$(1) $(2)'\n",
	".makefiles/gate.mk": "IC_BASE ?= .\nIC_ROOTS = usecases modules env\nIC_POLICY = conftest/hcl/lib conftest/hcl/infra_code\nIC_FIXTURES ?= conftest/hcl/lib/fixtures\n" +
		"HCL_VERIFY = $(call RUN_SCRIPT,terraform/hcl-tally,x)\n" +
		"infra-code-gate: infra-code-verify\n\t@$(call RUN_SCRIPT,terraform/infra-code-gate,decl)\n" +
		"infra-code-verify:\n\t$(call HCL_VERIFY,a)\n\t@$(call RUN_SCRIPT,terraform/hcl-input,x)\n" +
		"resource-order-check layer-check root-check:\n\t$(call HCL_VERIFY,b)\n" +
		"tf-job-lint policy-rego-check oidc-job-lint:\n\t@$(call RUN_SCRIPT,workflow/tf-job-lint,)\n",
}

var goTargetFixtures = []string{
	"scripts/lib/a/", "scripts/lib/b/", "scripts/lib/c/",
	"scripts/terraform/hcl-input/", "scripts/terraform/hcl-tally/", "scripts/terraform/infra-code-gate/", "scripts/workflow/tf-job-lint/",
}

var gateWorkflowTargets = []string{".github/workflows/terraform-apply.yaml", ".github/workflows/terraform-gates.yaml", ".github/workflows/terraform-unlock.yaml"}

func codeownersFor(extra ...string) string {
	var b strings.Builder
	for _, t := range append(append(append(append([]string{}, codeownerTargets...), goTargetFixtures...), gateWorkflowTargets...), extra...) {
		b.WriteString(t + " @owner\n")
	}
	return b.String()
}

func buildRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	writeFile(t, filepath.Join(repo, testDeclPath), declOK)
	writeFile(t, filepath.Join(repo, checksdecl.File), checksOK)
	writeFile(t, filepath.Join(repo, defaultCodeownersPath), codeownersFor("usecases/x/internal/fn/src"))
	writeFile(t, filepath.Join(repo, "usecases/x/internal/fn/src/handler.py"), "x")
	writeFile(t, filepath.Join(repo, "usecases/x/docs/adr/0001-fn-runtime.md"), acceptedADR)
	for name, body := range gateWorkflowFixtures {
		writeFile(t, filepath.Join(repo, ".github/workflows", name), body)
	}
	for name, body := range goSourceFixtures {
		writeFile(t, filepath.Join(repo, name), body)
	}
	for name, body := range makeFixtures {
		writeFile(t, filepath.Join(repo, name), body)
	}
	for _, target := range codeownerTargets {
		if strings.HasSuffix(target, "/") {
			require.NoError(t, os.MkdirAll(filepath.Join(repo, target), 0o750))
			continue
		}
		if _, err := os.Stat(filepath.Join(repo, target)); err != nil {
			writeFile(t, filepath.Join(repo, target), "x")
		}
	}
	return repo
}

// assertUncoveredInputs は、runDecl の出力 out が、inputs のそれぞれを検出の検査の paths が覆わない違反として持つことを確かめる。
func assertUncoveredInputs(t *testing.T, out string, inputs []string) {
	t.Helper()
	for _, in := range inputs {
		assert.Contains(t, out, "検出が読む "+in+" の変化")
	}
}

func Test_runDecl(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		repo := buildRepo(t)
		var out bytes.Buffer
		require.NoError(t, runDecl([]string{"-decl", testDeclPath}, repo, &out))
		assert.Contains(t, out.String(), "許可リスト 2 項目")
		assert.Contains(t, out.String(), fmt.Sprintf("code owner の対象 %d 件", len(codeownerTargets)+len(goTargetFixtures)+len(gateWorkflowTargets)+1))
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		tests := map[string]struct {
			mutate func(t *testing.T, repo string)
			noDecl bool
			want   error
			msg    string
		}{
			"宣言が無ければエラー": {
				mutate: func(t *testing.T, repo string) { require.NoError(t, os.Remove(filepath.Join(repo, testDeclPath))) },
				want:   os.ErrNotExist,
			},
			"検査の宣言に required の検査が無ければ0件のエラー": {
				mutate: func(t *testing.T, repo string) {
					writeFile(t, filepath.Join(repo, checksdecl.File), strings.ReplaceAll(checksOK, `"required": true`, `"required": false`))
				},
				want: errNoInput,
			},
			"検査の宣言に検査が無ければ0件のエラー": {
				mutate: func(t *testing.T, repo string) {
					writeFile(t, filepath.Join(repo, checksdecl.File), `{"checks": []}`)
				},
				want: errNoInput,
			},
			"宣言の指定が無ければ使い方のエラー": {
				mutate: func(*testing.T, string) {}, noDecl: true, want: errUsage,
			},
			"検査の宣言が無ければエラー": {
				mutate: func(t *testing.T, repo string) {
					require.NoError(t, os.Remove(filepath.Join(repo, checksdecl.File)))
				},
				want: checksdecl.ErrDecl,
			},
			"検査の宣言を解釈できなければエラー": {
				mutate: func(t *testing.T, repo string) {
					writeFile(t, filepath.Join(repo, checksdecl.File), "nope")
				},
				want: checksdecl.ErrDecl,
			},
			"required の検査の workflow のファイルが無ければエラー": {
				mutate: func(t *testing.T, repo string) {
					require.NoError(t, os.Remove(filepath.Join(repo, ".github/workflows/terraform-gates.yaml")))
				},
				want: errWorkflow,
			},
			"required の検査の workflow を解釈できなければエラー": {
				mutate: func(t *testing.T, repo string) {
					writeFile(t, filepath.Join(repo, ".github/workflows/terraform-gates.yaml"), "on: [\n")
				},
				want: errWorkflow,
			},
			"required の検査の workflow が pull_request も workflow_call も持たなければ違反": {
				mutate: func(t *testing.T, repo string) {
					writeFile(t, filepath.Join(repo, ".github/workflows/terraform-gates.yaml"), strings.Replace(gateWorkflowFixtures["terraform-gates.yaml"], "  workflow_call:\n", "  push:\n", 1))
				},
				want: errViolations,
				msg:  ".github/workflows/terraform-gates.yaml",
			},
			"検出の job が required でない検査の workflow にだけ在れば違反": {
				mutate: func(t *testing.T, repo string) {
					writeFile(t, filepath.Join(repo, ".github/workflows/terraform-gates.yaml"), "on:\n  workflow_call:\njobs:\n  python-test:\n    runs-on: x\n")
					writeFile(t, filepath.Join(repo, ".github/workflows/lint.yaml"), "on:\n  workflow_call:\njobs:\n  infra-code-gate:\n    steps:\n      - run: make infra-code-gate RUNNER_MODE=host\n")
				},
				want: errViolations,
				msg:  "required の検査の workflow に job infra-code-gate がありません",
			},
			"言語の context の job が検査の宣言の外の workflow にだけ在れば違反": {
				mutate: func(t *testing.T, repo string) {
					writeFile(t, filepath.Join(repo, ".github/workflows/terraform-gates.yaml"), "on:\n  workflow_call:\njobs:\n  infra-code-gate:\n    steps:\n      - run: make infra-code-gate RUNNER_MODE=host\n")
					writeFile(t, filepath.Join(repo, ".github/workflows/deploy-gate.yaml"), "on:\n  pull_request:\njobs:\n  python-test:\n    runs-on: x\n")
				},
				want: errViolations,
				msg:  "言語 python の context python-test が required の検査の workflow の job にありません",
			},
			"code owner の宣言が無ければエラー": {
				mutate: func(t *testing.T, repo string) {
					require.NoError(t, os.Remove(filepath.Join(repo, defaultCodeownersPath)))
				},
				want: os.ErrNotExist,
			},
			"code owner の宣言に解釈できない行があればエラー": {
				mutate: func(t *testing.T, repo string) {
					writeFile(t, filepath.Join(repo, defaultCodeownersPath), codeownersFor()+"broken-line owner-without-at\n")
				},
				want: errCodeowners,
			},
			"code owner の対象が欠ければ違反": {
				mutate: func(t *testing.T, repo string) {
					writeFile(t, filepath.Join(repo, defaultCodeownersPath), codeownersFor())
				},
				want: errViolations,
				msg:  "usecases/x/internal/fn/src に当たる行がありません",
			},
			"code owner の対象の workflow が欠ければ違反": {
				mutate: func(t *testing.T, repo string) {
					writeFile(t, filepath.Join(repo, defaultCodeownersPath), strings.Replace(codeownersFor("usecases/x/internal/fn/src"), ".github/workflows/terraform-unlock.yaml @owner\n", "", 1))
				},
				want: errViolations,
				msg:  ".github/workflows/terraform-unlock.yaml に当たる行がありません",
			},
			"code owner の対象の ruleset の宣言が欠ければ違反": {
				mutate: func(t *testing.T, repo string) {
					writeFile(t, filepath.Join(repo, defaultCodeownersPath), strings.Replace(codeownersFor("usecases/x/internal/fn/src"), ".github/settings/rulesets/ @owner\n", "", 1))
				},
				want: errViolations,
				msg:  ".github/settings/rulesets/ に当たる行がありません",
			},
			"code owner の対象の検査の宣言が欠ければ違反": {
				mutate: func(t *testing.T, repo string) {
					writeFile(t, filepath.Join(repo, defaultCodeownersPath), strings.Replace(codeownersFor("usecases/x/internal/fn/src"), ".github/settings/checks.json @owner\n", "", 1))
				},
				want: errViolations,
				msg:  ".github/settings/checks.json に当たる行がありません",
			},
			"code owner の対象の path が実在しなければ違反": {
				mutate: func(t *testing.T, repo string) {
					require.NoError(t, os.Remove(filepath.Join(repo, ".makefiles/terraform/hcl-input.mk")))
				},
				want: errViolations,
				msg:  "対象 .makefiles/terraform/hcl-input.mk が実在しません",
			},
			"検出の道具が推移的に import するパッケージの code owner が欠ければ違反": {
				mutate: func(t *testing.T, repo string) {
					writeFile(t, filepath.Join(repo, defaultCodeownersPath), strings.Replace(codeownersFor("usecases/x/internal/fn/src"), "scripts/lib/c/ @owner\n", "", 1))
				},
				want: errViolations,
				msg:  "scripts/lib/c/ に当たる行がありません",
			},
			"検出の道具のディレクトリが無ければエラー": {
				mutate: func(t *testing.T, repo string) {
					testenv.RemoveUnder(t, repo, "scripts/terraform/hcl-tally")
				},
				want: errGoSource,
			},
			"Makefile と .makefiles/ の外の make の定義を読み込めば違反": {
				mutate: func(t *testing.T, repo string) {
					writeFile(t, filepath.Join(repo, "Makefile"), makeFixtures["Makefile"]+"include other/extra.mk\n")
					writeFile(t, filepath.Join(repo, "other/extra.mk"), "")
				},
				want: errViolations,
				msg:  "other/extra.mk は Makefile と .makefiles/ の外の make の定義",
			},
			"後ろの所有者の無い行が、読み込む make の定義の覆いを外せば違反": {
				mutate: func(t *testing.T, repo string) {
					writeFile(t, filepath.Join(repo, defaultCodeownersPath), codeownersFor("usecases/x/internal/fn/src")+".makefiles/gate.mk\n")
				},
				want: errViolations,
				msg:  ".makefiles/gate.mk に最後に当たる行 .makefiles/gate.mk に所有者がありません",
			},
			"保護する入口の target が無ければエラー": {
				mutate: func(t *testing.T, repo string) {
					writeFile(t, filepath.Join(repo, ".makefiles/gate.mk"), strings.Replace(makeFixtures[".makefiles/gate.mk"], "root-check", "", 1))
				},
				want: errMakeDefs,
			},
			"保護する入口が起動する道具が CODEOWNERS に無ければ違反": {
				mutate: func(t *testing.T, repo string) {
					writeFile(t, filepath.Join(repo, ".makefiles/gate.mk"), makeFixtures[".makefiles/gate.mk"]+"\t@$(call RUN_SCRIPT,g/new-tool,)\n")
					writeFile(t, filepath.Join(repo, "scripts/g/new-tool/main.go"), "package main\n")
				},
				want: errViolations,
				msg:  "scripts/g/new-tool/ に当たる行がありません",
			},
			"検出の検査の paths がディレクトリを見本の深さまでの glob でしか覆わなければ違反": {
				mutate: func(t *testing.T, repo string) {
					paths := slices.DeleteFunc(slices.Clone(gatePathsOK), func(p string) bool { return p == "env/**" })
					writeFile(t, filepath.Join(repo, checksdecl.File), checksWith(append(paths, "env/*", "env/*/*", "env/*/*/*/*")))
				},
				want: errViolations,
				msg:  "検出が読む env/ の変化が、検査 infra-code-gate の paths のどれにも、どの深さでも当たりません",
			},
			"検出の検査の paths が構成ファイルの名前の一部だけを覆う glob なら違反": {
				mutate: func(t *testing.T, repo string) {
					paths := slices.DeleteFunc(slices.Clone(gatePathsOK), func(p string) bool { return p == "**/*.tf*" })
					writeFile(t, filepath.Join(repo, checksdecl.File), checksWith(append(paths, "**/[xP]*.tf*")))
				},
				want: errViolations,
				msg:  "検出が読む 追跡している *.tf の変化",
			},
			"検出が読む場所の基点を target ごとに上書きすればエラー": {
				mutate: func(t *testing.T, repo string) {
					writeFile(t, filepath.Join(repo, ".makefiles/gate.mk"), makeFixtures[".makefiles/gate.mk"]+"infra-code-verify: IC_BASE = alternate\n")
				},
				want: errMakeDefs,
			},
			"検出が読む場所の基点が . でなければエラー": {
				mutate: func(t *testing.T, repo string) {
					writeFile(t, filepath.Join(repo, ".makefiles/gate.mk"), strings.Replace(makeFixtures[".makefiles/gate.mk"], "IC_BASE ?= .", "IC_BASE ?= tmp/base", 1))
				},
				want: errMakeDefs,
			},
			"検出が読む場所の変数に足した root を検出の検査の paths が覆わなければ違反": {
				mutate: func(t *testing.T, repo string) {
					writeFile(t, filepath.Join(repo, ".makefiles/gate.mk"), strings.Replace(makeFixtures[".makefiles/gate.mk"], "IC_ROOTS = usecases modules env", "IC_ROOTS = usecases modules env ops", 1))
				},
				want: errViolations,
				msg:  "検出が読む ops/ の変化",
			},
			"検査の宣言に検出の検査が無ければ違反": {
				mutate: func(t *testing.T, repo string) {
					writeFile(t, filepath.Join(repo, checksdecl.File), strings.Replace(checksOK, `"name": "infra-code-gate"`, `"name": "other-gate"`, 1))
				},
				want: errViolations,
				msg:  "検査 infra-code-gate がありません",
			},
			"検出が読む場所の変数が起動の定義に無ければエラー": {
				mutate: func(t *testing.T, repo string) {
					writeFile(t, filepath.Join(repo, ".makefiles/gate.mk"), strings.Replace(makeFixtures[".makefiles/gate.mk"], "IC_POLICY = conftest/hcl/lib conftest/hcl/infra_code\n", "", 1))
				},
				want: errMakeDefs,
			},
			"ADR が Accepted でなければ違反": {
				mutate: func(t *testing.T, repo string) {
					writeFile(t, filepath.Join(repo, "usecases/x/docs/adr/0001-fn-runtime.md"), strings.Replace(acceptedADR, "Accepted", "Proposed", 1))
				},
				want: errViolations,
				msg:  "Status が Accepted ではありません",
			},
		}
		for pattern, inputs := range gateRequired {
			t.Run("検出の検査の paths から "+pattern+" を外せば、それだけが覆う入力がすべて違反", func(t *testing.T) {
				t.Parallel()
				repo := buildRepo(t)
				writeFile(t, filepath.Join(repo, checksdecl.File), checksWith(slices.DeleteFunc(slices.Clone(gatePathsOK), func(p string) bool { return p == pattern })))
				var out bytes.Buffer
				require.ErrorIs(t, runDecl([]string{"-decl", testDeclPath}, repo, &out), errViolations)
				assertUncoveredInputs(t, out.String(), inputs)
			})
		}
		for name, tt := range tests {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				repo := buildRepo(t)
				tt.mutate(t, repo)
				var out bytes.Buffer
				args := []string{"-decl", testDeclPath}
				if tt.noDecl {
					args = nil
				}
				err := runDecl(args, repo, &out)
				require.ErrorIs(t, err, tt.want)
				if tt.msg != "" {
					assert.Contains(t, out.String(), tt.msg)
				}
			})
		}
	})
}

func Test_readDeclaration(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		p := filepath.Join(t.TempDir(), "d.json")
		writeFile(t, p, declOK)
		d, err := readDeclaration(p)
		require.NoError(t, err)
		assert.Len(t, d.Types, 2)
		assert.Len(t, d.Allowlist, 2)
		assert.Equal(t, []string{"type", "provisioner"}, d.Allowlist[1].Reasons)
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		tests := map[string]struct {
			content string
			dir     bool
			want    error
		}{
			"未知のキーはエラー":                {content: `{"infra_code_decl": {"types": {"resource.a": {"executes_code": false}}, "extra": 1}}`, want: errDeclShape},
			"項目の未知のキーもエラー":             {content: `{"infra_code_decl": {"types": {"resource.a": {"executes_code": false, "x": 1}}}}`, want: errDeclShape},
			"許可リストの項目の未知のキーもエラー":       {content: `{"infra_code_decl": {"types": {"resource.a": {"executes_code": false}}, "allowlist": [{"id": "a", "reason": ["type"]}]}}`, want: errDeclShape},
			"重複したキーはエラー":               {content: `{"infra_code_decl": {"types": {"resource.a": {"executes_code": false}, "resource.a": {"executes_code": true}}}}`, want: errDuplicateKey},
			"infra_code_decl が無ければエラー": {content: `{}`, want: errDeclShape},
			"型の分類が0行なら0件のエラー":          {content: `{"infra_code_decl": {"types": {}}}`, want: errNoInput},
			"JSON として壊れていればエラー":        {content: `{"infra_code_decl": `, want: errDeclShape},
			"値の後ろの続きはエラー":              {content: `{"infra_code_decl": {"types": {"resource.a": {"executes_code": false}}}} {}`, want: errDeclShape},
			"ディレクトリを渡せばエラー":            {content: declOK, dir: true, want: errDeclShape},
		}
		for name, tt := range tests {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				p := filepath.Join(t.TempDir(), "d.json")
				writeFile(t, p, tt.content)
				if tt.dir {
					p = filepath.Dir(p)
				}
				_, err := readDeclaration(p)
				require.ErrorIs(t, err, tt.want)
			})
		}
	})
}

func Test_checkDuplicateKeys(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		content string
		want    error
	}{
		"重複が無ければ通る":        {content: `{"a": {"b": 1}, "c": [{"b": 1}, {"b": 2}]}`},
		"入れ子の重複も見つける":      {content: `{"a": {"b": 1, "b": 2}}`, want: errDuplicateKey},
		"配列の中のオブジェクトの重複も":  {content: `[{"b": 1, "b": 2}]`, want: errDuplicateKey},
		"大文字小文字だけが違うキーも重複": {content: `{"types": 1, "Types": 2}`, want: errDuplicateKey},
		"壊れた JSON はエラー":    {content: `{"a": `, want: errDeclShape},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := checkDuplicateKeys([]byte(tt.content))
			if tt.want == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, tt.want)
		})
	}
}

func Test_requiredJobs(t *testing.T) {
	t.Parallel()

	write := func(t *testing.T, checks string, workflows map[string]string) string {
		t.Helper()
		repo := t.TempDir()
		writeFile(t, filepath.Join(repo, checksdecl.File), checks)
		for name, body := range workflows {
			writeFile(t, filepath.Join(repo, gateWorkflowDir, name), body)
		}
		return repo
	}
	decl := func(required ...string) string {
		var b strings.Builder
		b.WriteString(`{"checks": [`)
		for i, w := range required {
			fmt.Fprintf(&b, `{"name": "c%d", "workflow": %q, "paths": [], "scope": "tree", "required": true}, `, i, w)
		}
		b.WriteString(`{"name": "off", "workflow": "off.yaml", "paths": [], "scope": "tree", "required": false}]}`)
		return b.String()
	}

	t.Run("required の検査の workflow の job の id を、workflow の名前の順に返す", func(t *testing.T) {
		t.Parallel()
		repo := write(t, decl("b.yaml", "a.yaml", "b.yaml"), map[string]string{
			"a.yaml":   "on: workflow_call\njobs:\n  a1:\n    runs-on: x\n",
			"b.yaml":   "on: [push, workflow_call]\njobs:\n  b1:\n    runs-on: x\n  b2:\n    runs-on: x\n",
			"off.yaml": "on: workflow_call\njobs:\n  off:\n    runs-on: x\n",
		})
		got, jobs, findings, err := requiredJobs(repo, checksdecl.File)
		require.NoError(t, err)
		assert.Empty(t, findings)
		assert.Equal(t, []string{"a1", "b1", "b2"}, jobs)
		assert.Equal(t, []string{"c0", "c1", "c2", "off"}, got.Names())
	})

	t.Run("pull_request も workflow_call も持たない workflow の job は返さず、違反を1件返す", func(t *testing.T) {
		t.Parallel()
		repo := write(t, decl("a.yaml", "b.yaml"), map[string]string{
			"a.yaml": "on:\n  push:\njobs:\n  a1:\n    runs-on: x\n",
			"b.yaml": "on:\n  pull_request:\njobs:\n  b1:\n    runs-on: x\n",
		})
		_, jobs, findings, err := requiredJobs(repo, checksdecl.File)
		require.NoError(t, err)
		assert.Equal(t, []string{"b1"}, jobs)
		require.Len(t, findings, 1)
		assert.Equal(t, ".github/workflows/a.yaml", findings[0].File)
		assert.Contains(t, findings[0].Message, "pull_request も workflow_call も持ちません")
	})

	for name, c := range map[string]struct {
		checks    string
		workflows map[string]string
		want      error
	}{
		"検査の宣言が無い":                   {"", nil, checksdecl.ErrDecl},
		"検査の宣言を解釈できない":               {"nope", nil, checksdecl.ErrDecl},
		"検査が0件":                      {`{"checks": []}`, nil, errNoInput},
		"required の検査が0件":            {decl(), map[string]string{"off.yaml": "on: workflow_call\njobs:\n  off:\n    runs-on: x\n"}, errNoInput},
		"required の検査の workflow が無い": {decl("a.yaml"), nil, errWorkflow},
		"workflow を解釈できない":           {decl("a.yaml"), map[string]string{"a.yaml": "on: [\n"}, errWorkflow},
		"jobs: が mapping でない":        {decl("a.yaml"), map[string]string{"a.yaml": "on: workflow_call\njobs: x\n"}, errWorkflow},
	} {
		t.Run(name+"ならエラー", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			if c.checks != "" {
				repo = write(t, c.checks, c.workflows)
			}
			_, _, _, err := requiredJobs(repo, checksdecl.File)
			require.ErrorIs(t, err, c.want)
		})
	}
}

func Test_workflowJobs(t *testing.T) {
	t.Parallel()

	write := func(t *testing.T, body string) string {
		t.Helper()
		repo := t.TempDir()
		writeFile(t, filepath.Join(repo, gateWorkflowDir, "a.yaml"), body)
		return repo
	}

	t.Run("pull_request か workflow_call を持てば、job の id を宣言の順に返す", func(t *testing.T) {
		t.Parallel()
		for _, on := range []string{"pull_request", "workflow_call"} {
			jobs, findings, err := workflowJobs(write(t, "on: "+on+"\njobs:\n  z:\n    runs-on: x\n  a:\n    runs-on: x\n"), "a.yaml")
			require.NoError(t, err, on)
			assert.Empty(t, findings, on)
			assert.Equal(t, []string{"z", "a"}, jobs, on)
		}
	})

	t.Run("どちらも持たなければ、job を返さずに違反を返す", func(t *testing.T) {
		t.Parallel()
		jobs, findings, err := workflowJobs(write(t, "on: push\njobs:\n  a:\n    runs-on: x\n"), "a.yaml")
		require.NoError(t, err)
		assert.Empty(t, jobs)
		assert.Equal(t, []lintreport.Finding{{
			File: ".github/workflows/a.yaml", Line: 1,
			Message: "required の検査の workflow が pull_request も workflow_call も持ちません。起動しないので、その job は必須の検査になりません",
		}}, findings)
	})

	t.Run("起動する workflow の jobs: が空の mapping なら、何も返さない", func(t *testing.T) {
		t.Parallel()
		jobs, findings, err := workflowJobs(write(t, "on: pull_request\njobs: {}\n"), "a.yaml")
		require.NoError(t, err)
		assert.Empty(t, jobs)
		assert.Empty(t, findings)
	})

	t.Run("無い・解釈できない・jobs: が mapping でないならエラー", func(t *testing.T) {
		t.Parallel()
		_, _, err := workflowJobs(t.TempDir(), "a.yaml")
		require.ErrorIs(t, err, errWorkflow)
		for _, body := range []string{"on: [\n", "on: pull_request\njobs: x\n", "on: pull_request\n", "on: push\njobs: x\n"} {
			jobs, findings, err := workflowJobs(write(t, body), "a.yaml")
			require.ErrorIs(t, err, errWorkflow, body)
			assert.Nil(t, jobs, body)
			assert.Nil(t, findings, body)
		}
	})
}

func Test_hasEvent(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		on   string
		want bool
	}{
		"単一値":        {"workflow_call", true},
		"単一値の別のイベント": {"push", false},
		"配列":         {"[push, workflow_call]", true},
		"配列に無い":      {"[push, pull_request]", false},
		"マッピング":      {"{push: {}, workflow_call: {}}", true},
		"マッピングに無い":   {"{push: {}}", false},
		"値の中の同じ名前はキーとみなさない": {"{push: workflow_call}", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var doc struct {
				On yaml.Node `yaml:"on"`
			}
			require.NoError(t, yaml.Unmarshal([]byte("on: "+c.on+"\n"), &doc))
			assert.Equal(t, c.want, hasEvent(&doc.On, "workflow_call"))
		})
	}

	t.Run("on: が無ければ含まない", func(t *testing.T) {
		t.Parallel()
		assert.False(t, hasEvent(&yaml.Node{}, "workflow_call"))
	})
}

func Test_checkDeclaration(t *testing.T) {
	t.Parallel()

	contexts := []string{"infra-code-gate", "python-test"}
	base := func() *declaration {
		return &declaration{
			Types:     map[string]typeClass{"resource.aws_lambda_function": {ExecutesCode: ptr(true), PathArgs: []string{"filename"}}},
			Languages: map[string]language{"python": {Contexts: []string{"python-test"}}},
			Allowlist: []item{{ID: "usecases/x/internal/fn#resource.aws_lambda_function.f", Owner: "repository", Source: "usecases/x/internal/fn/src", Language: "python", ADR: "x/fn-runtime"}},
		}
	}

	tests := map[string]struct {
		mutate   func(d *declaration)
		contexts []string
		want     []string
	}{
		"整った宣言は違反を返さない": {mutate: func(*declaration) {}},
		"検出の context が required に無い": {
			mutate: func(*declaration) {}, contexts: []string{"python-test"},
			want: []string{"required の検査の workflow に job infra-code-gate がありません"},
		},
		"型の分類の行の形が違う": {
			mutate: func(d *declaration) { d.Types["aws_s3_bucket"] = typeClass{ExecutesCode: ptr(false)} },
			want:   []string{`型の分類の行 "aws_s3_bucket"`},
		},
		"コードを実行させない型が引数を名指す": {
			mutate: func(d *declaration) {
				d.Types["resource.aws_s3_bucket"] = typeClass{ExecutesCode: ptr(false), PathArgs: []string{"x"}}
			},
			want: []string{"resource.aws_s3_bucket はコードを実行させないのに"},
		},
		"executes_code の無い行": {
			mutate: func(d *declaration) { d.Types["resource.aws_instance"] = typeClass{} },
			want:   []string{"型の分類の行 resource.aws_instance に executes_code がありません"},
		},
		"言語が context を持たない": {
			mutate: func(d *declaration) { d.Languages["go"] = language{} },
			want:   []string{"言語 go に lint と test の required context がありません"},
		},
		"言語の context が required に無い": {
			mutate: func(d *declaration) { d.Languages["go"] = language{Contexts: []string{"go-x"}} },
			want:   []string{"言語 go の context go-x が required の検査の workflow の job にありません"},
		},
		"識別の形が違う": {
			mutate: func(d *declaration) { d.Allowlist[0].ID = "aws_lambda_function.f" },
			want:   []string{"識別が `<module のディレクトリ>#<種別>.<型>.<名前>` の形ではありません"},
		},
		"同じ項目が2回": {
			mutate: func(d *declaration) { d.Allowlist = append(d.Allowlist, d.Allowlist[0]) },
			want:   []string{"が2回現れます"},
		},
		"本リポジトリ所有が repository を持つ": {
			mutate: func(d *declaration) { d.Allowlist[0].Repository = "github.com/o/r" },
			want:   []string{"本リポジトリ所有なのに repository を持っています"},
		},
		"本リポジトリ所有が source を欠く": {
			mutate: func(d *declaration) { d.Allowlist[0].Source = "" },
			want:   []string{"source・language・adr を要します"},
		},
		"本リポジトリ所有が language を欠く": {
			mutate: func(d *declaration) { d.Allowlist[0].Language = "" },
			want:   []string{"source・language・adr を要します"},
		},
		"provider と removed の識別は通る": {
			mutate: func(d *declaration) {
				d.Allowlist = append(d.Allowlist,
					item{ID: "env/dev#provider.kubernetes", Owner: "external", Repository: "github.com/o/r"},
					item{ID: "env/dev#provider.aws.use1", Owner: "external", Repository: "github.com/o/r"},
					item{ID: "m/tests/a.tftest.hcl#provider.aws", Owner: "external", Repository: "github.com/o/r"},
					item{ID: "m#removed.module.a.aws_s3_bucket.b", Owner: "external", Repository: "github.com/o/r"})
			},
		},
		"コードを実行させない型が本文の引数を名指す": {
			mutate: func(d *declaration) {
				d.Types["resource.aws_s3_bucket"] = typeClass{ExecutesCode: ptr(false), BodyArgs: []string{"x"}}
			},
			want: []string{"resource.aws_s3_bucket はコードを実行させないのに"},
		},
		"本リポジトリ所有が adr を欠く": {
			mutate: func(d *declaration) { d.Allowlist[0].ADR = "" },
			want:   []string{"source・language・adr を要します"},
		},
		"言語の対応に無い言語の項目": {
			mutate: func(d *declaration) { d.Allowlist[0].Language = "ruby" },
			want:   []string{"言語 ruby が言語の対応にありません"},
		},
		"番号で参照した ADR": {
			mutate: func(d *declaration) { d.Allowlist[0].ADR = "ADR-0001" },
			want:   []string{"ADR ADR-0001"},
		},
		"外部所有が source を持つ": {
			mutate: func(d *declaration) {
				d.Allowlist[0] = item{ID: d.Allowlist[0].ID, Owner: "external", Repository: "github.com/o/r", Source: "x"}
			},
			want: []string{"外部所有なのに source・language・adr のいずれかを持っています"},
		},
		"外部所有がリポジトリを欠く": {
			mutate: func(d *declaration) { d.Allowlist[0] = item{ID: d.Allowlist[0].ID, Owner: "external"} },
			want:   []string{"ソースを持つリポジトリ"},
		},
		"owner が未知": {
			mutate: func(d *declaration) { d.Allowlist[0].Owner = "partner" },
			want:   []string{`owner "partner"`},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo := buildRepo(t)
			d := base()
			tt.mutate(d)
			c := contexts
			if tt.contexts != nil {
				c = tt.contexts
			}
			got, err := checkDeclaration(repo, "d.json", d, c)
			require.NoError(t, err)
			require.Len(t, got, len(tt.want), "%v", got)
			for i, w := range tt.want {
				assert.Contains(t, got[i].Message, w)
			}
		})
	}
}

func Test_checkSource(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	writeFile(t, filepath.Join(repo, "usecases/x/internal/fn/src/handler.py"), "x")
	writeFile(t, filepath.Join(repo, "usecases/x/internal/fn/main.tf"), "x")
	writeFile(t, filepath.Join(repo, "usecases/x/internal/fn/inline.tf"), "x")
	writeFile(t, filepath.Join(repo, "usecases/x/internal/escape/src/a.py"), "x")
	require.NoError(t, os.Symlink(t.TempDir(), filepath.Join(repo, "usecases/x/internal/escape/src/out")))
	writeFile(t, filepath.Join(repo, "usecases/x/internal/inner/src/a.py"), "x")
	require.NoError(t, os.Symlink(filepath.Join(repo, "usecases/x/internal/inner/src/a.py"), filepath.Join(repo, "usecases/x/internal/inner/src/b.py")))
	require.NoError(t, os.Symlink(t.TempDir(), filepath.Join(repo, "usecases/x/internal/linked")))
	require.NoError(t, os.Symlink(repo, filepath.Join(repo, "usecases/x/internal/self")))
	require.NoError(t, os.Symlink(filepath.Join(repo, "usecases/x/internal/fn"), filepath.Join(repo, "usecases/x/internal/alias")))
	require.NoError(t, os.MkdirAll(filepath.Join(repo, "usecases/x/internal/empty/src"), 0o750))
	writeFile(t, filepath.Join(repo, "usecases/x/internal/keep/src/.gitkeep"), "")
	writeFile(t, filepath.Join(repo, "usecases/x/internal/json/src/a.tf.json"), "{}")
	writeFile(t, filepath.Join(repo, "usecases/x/internal/broken/src/a.py"), "x")
	writeFile(t, filepath.Join(repo, "usecases/x/internal/docs/src/README.md"), "x")
	writeFile(t, filepath.Join(repo, "usecases/x/internal/fn/empty.tf"), "")
	require.NoError(t, os.Symlink(filepath.Join(repo, "no-such"), filepath.Join(repo, "usecases/x/internal/broken/src/dangling")))

	tests := map[string]struct {
		src  string
		want string
	}{
		"コードだけを持つディレクトリは通る":                     {src: "usecases/x/internal/fn/src"},
		"インラインのコードを持つ宣言ファイルは通る":                 {src: "usecases/x/internal/fn/inline.tf"},
		"所在の内側を指す symlink は通る":                  {src: "usecases/x/internal/inner/src"},
		"絶対パスは落ちる":                              {src: "/etc", want: "正規化した相対パスではありません"},
		"正規化されていないパスは落ちる":                       {src: "usecases/x/../x/internal/fn/src", want: "正規化した相対パスではありません"},
		"リポジトリの外は落ちる":                           {src: "../x", want: "正規化した相対パスではありません"},
		"root そのものは落ちる":                         {src: ".", want: "正規化した相対パスではありません"},
		"ユースケースの全体は落ちる":                         {src: "usecases/x", want: "全体を指しています"},
		"module の全体は落ちる":                        {src: "usecases/x/internal/fn", want: "Terraform の構成ファイル"},
		"実在しない所在は落ちる":                           {src: "usecases/x/internal/none", want: "実在しません"},
		"所在そのものが外を指す symlink なら落ちる":             {src: "usecases/x/internal/linked", want: "リポジトリの外か root そのもの"},
		"所在が root を指す symlink なら落ちる":            {src: "usecases/x/internal/self", want: "リポジトリの外か root そのもの"},
		"部分木に外を指す symlink があれば落ちる":              {src: "usecases/x/internal/escape/src", want: "所在の外を指す symlink"},
		"所在そのものが module を指す symlink なら中を歩いて落ちる": {src: "usecases/x/internal/alias", want: "Terraform の構成ファイル usecases/x/internal/alias/main.tf"},
		"コードのファイルを1つも含まないディレクトリは落ちる":            {src: "usecases/x/internal/empty/src", want: "コードのファイルを1つも含みません"},
		"隠しファイルだけのディレクトリも落ちる":                   {src: "usecases/x/internal/keep/src", want: "コードのファイルを1つも含みません"},
		"文書だけのディレクトリも落ちる":                       {src: "usecases/x/internal/docs/src", want: "コードのファイルを1つも含みません"},
		"空のファイルは落ちる":                            {src: "usecases/x/internal/fn/empty.tf", want: "空のファイルです"},
		"JSON の構成を含めば module の全体とみなして落ちる":       {src: "usecases/x/internal/json/src", want: "Terraform の構成ファイル usecases/x/internal/json/src/a.tf.json"},
		"解決できない symlink は外を指すものとして落ちる":          {src: "usecases/x/internal/broken/src", want: "所在の外を指す symlink"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := checkSource(repo, tt.src)
			if tt.want == "" {
				assert.Empty(t, got)
				return
			}
			require.NotEmpty(t, got)
			assert.Contains(t, strings.Join(got, "\n"), tt.want)
		})
	}
}

func Test_checkADR(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	writeFile(t, filepath.Join(repo, "docs/adr/0001-ok.md"), acceptedADR)
	writeFile(t, filepath.Join(repo, "docs/adr/0002-proposed.md"), strings.Replace(acceptedADR, "Accepted", "Proposed", 1))
	writeFile(t, filepath.Join(repo, "docs/adr/0003-no-heading.md"), strings.Replace(acceptedADR, "## Inputs and outputs\n", "", 1))
	writeFile(t, filepath.Join(repo, "docs/adr/0004-fenced.md"), strings.Replace(acceptedADR, "## Inputs and outputs\n", "```\n## Inputs and outputs\n```\n", 1))
	writeFile(t, filepath.Join(repo, "docs/adr/0005-deep.md"), strings.Replace(acceptedADR, "## Inputs and outputs", "#### Inputs and outputs", 1))
	writeFile(t, filepath.Join(repo, "docs/adr/0006-no-status.md"), strings.Replace(acceptedADR, "- Status: Accepted\n", "", 1))
	writeFile(t, filepath.Join(repo, "docs/adr/0007-commented.md"), strings.Replace(acceptedADR, "## Inputs and outputs\n", "<!--\n## Inputs and outputs\n-->\n", 1))
	writeFile(t, filepath.Join(repo, "docs/adr/0008-unclosed.md"), acceptedADR+"<!-- 閉じない\n")
	writeFile(t, filepath.Join(repo, "docs/adr/0009-unclosed-proposed.md"), strings.Replace(acceptedADR, "Accepted", "Proposed", 1)+"<!--\n")

	tests := map[string]struct {
		id   string
		want []string
	}{
		"Accepted で4見出しを持てば通る":         {id: "repository-wide/ok"},
		"見出しのレベルは問わない":                 {id: "repository-wide/deep"},
		"Status 行の無い ADR は落ちる":         {id: "repository-wide/no-status", want: []string{"Status が Accepted ではありません"}},
		"HTML コメントの中の見出しは数えない":         {id: "repository-wide/commented", want: []string{"見出し「Inputs and outputs」がありません"}},
		"Accepted でなければ落ちる":            {id: "repository-wide/proposed", want: []string{"Status が Accepted ではありません"}},
		"見出しが欠ければ落ちる":                  {id: "repository-wide/no-heading", want: []string{"見出し「Inputs and outputs」がありません"}},
		"フェンスの中の見出しは数えない":              {id: "repository-wide/fenced", want: []string{"見出し「Inputs and outputs」がありません"}},
		"見出しをすべて持っても、閉じないコメントは落ちる":     {id: "repository-wide/unclosed", want: []string{"HTML コメントが閉じていません"}},
		"閉じないコメントは Status の違反と並べて報告する": {id: "repository-wide/unclosed-proposed", want: []string{"Status が Accepted ではありません", "HTML コメントが閉じていません"}},
		"実在しない ADR は落ちる":               {id: "repository-wide/none", want: []string{"identity に当たる ADR がありません"}},
		"identity の形でない参照は落ちる":         {id: "0001", want: []string{"`<scope>/<slug>` の形ではありません"}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := checkADR(repo, tt.id)
			require.NoError(t, err)
			require.Len(t, got, len(tt.want), "%v", got)
			for i, w := range tt.want {
				assert.Contains(t, got[i], w)
			}
		})
	}
}

func Test_goTargets(t *testing.T) {
	t.Parallel()

	build := func(t *testing.T, extra map[string]string) string {
		t.Helper()
		repo := t.TempDir()
		for name, body := range goSourceFixtures {
			writeFile(t, filepath.Join(repo, name), body)
		}
		for name, body := range extra {
			writeFile(t, filepath.Join(repo, name), body)
		}
		return repo
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		tests := map[string]struct {
			extra map[string]string
			want  []string
		}{
			"道具と、テストを含めて推移的に import する同じモジュールのパッケージを返す": {want: goTargetFixtures},
			"2つの経路で import されるパッケージは1度だけ返す": {
				extra: map[string]string{"scripts/lib/b/b.go": "package b\n\nimport _ \"example.com/m/scripts/lib/c\"\n"},
				want:  goTargetFixtures,
			},
			"循環する import でも終わる": {
				extra: map[string]string{"scripts/lib/c/c.go": "package c\n\nimport _ \"example.com/m/scripts/lib/a\"\n"},
				want:  goTargetFixtures,
			},
			"module のパスを接頭辞にだけ持つ import はたどらない": {
				extra: map[string]string{"scripts/terraform/hcl-input/main.go": "package main\n\nimport _ \"example.com/m/scriptsx/foo\"\n"},
				want:  goTargetFixtures,
			},
			"module の root の import は root のディレクトリをたどる": {
				extra: map[string]string{
					"scripts/terraform/hcl-input/main.go": "package main\n\nimport _ \"example.com/m/scripts\"\n",
					"scripts/root.go":                     "package scripts\n",
				},
				want: append([]string{"scripts/"}, goTargetFixtures...),
			},
		}
		for name, tt := range tests {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				got, err := goTargets(build(t, tt.extra), testDetectionTools)
				require.NoError(t, err)
				assert.Equal(t, tt.want, got)
			})
		}
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		tests := map[string]struct {
			mutate func(t *testing.T, repo string)
			msg    string
		}{
			"モジュールの宣言が無い": {
				mutate: func(t *testing.T, repo string) { require.NoError(t, os.Remove(filepath.Join(repo, goModPath))) },
				msg:    goModPath,
			},
			"import 先のディレクトリが無い": {
				mutate: func(t *testing.T, repo string) {
					testenv.RemoveUnder(t, repo, "scripts/lib/c")
				},
				msg: "scripts/lib/c",
			},
			"道具のディレクトリに Go のソースが無い": {
				mutate: func(t *testing.T, repo string) {
					require.NoError(t, os.Remove(filepath.Join(repo, "scripts/workflow/tf-job-lint/main.go")))
				},
				msg: "scripts/workflow/tf-job-lint に Go のソースがありません",
			},
			"解釈できないソース": {
				mutate: func(t *testing.T, repo string) {
					writeFile(t, filepath.Join(repo, "scripts/lib/b/b.go"), "package b\nimport (\n")
				},
				msg: "scripts/lib/b/b.go",
			},
			"module の root の import で root に Go のソースが無い": {
				mutate: func(t *testing.T, repo string) {
					writeFile(t, filepath.Join(repo, "scripts/terraform/hcl-input/main.go"), "package main\n\nimport _ \"example.com/m/scripts\"\n")
				},
				msg: "scripts に Go のソースがありません",
			},
			"道具が同じモジュールのパッケージを1つも import しない": {
				mutate: func(t *testing.T, repo string) {
					writeFile(t, filepath.Join(repo, "scripts/terraform/infra-code-gate/main.go"), "package main\n")
					writeFile(t, filepath.Join(repo, "scripts/terraform/infra-code-gate/main_test.go"), "package main\n")
				},
				msg: "module example.com/m/scripts のパッケージがありません",
			},
			"module のパスが読み違えられて import に当たらない": {
				mutate: func(t *testing.T, repo string) {
					writeFile(t, filepath.Join(repo, goModPath), "module example.com/other\n")
				},
				msg: "module example.com/other のパッケージがありません",
			},
		}
		for name, tt := range tests {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				repo := build(t, nil)
				tt.mutate(t, repo)
				got, err := goTargets(repo, testDetectionTools)
				require.ErrorIs(t, err, errGoSource)
				require.ErrorContains(t, err, tt.msg)
				assert.Nil(t, got)
			})
		}
	})

	t.Run("リポジトリのディレクトリが無ければエラー", func(t *testing.T) {
		t.Parallel()
		missing := filepath.Join(t.TempDir(), "none")
		got, err := goTargets(missing, testDetectionTools)
		require.ErrorIs(t, err, errGoSource)
		require.ErrorContains(t, err, missing)
		assert.Nil(t, got)
	})
}

func Test_modulePath(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for name, c := range map[string]struct {
			content string
			want    string
		}{
			"module 行のパスを返す":      {"// x\nmodule example.com/m/scripts\n\ngo 1.22\n", "example.com/m/scripts"},
			"引用したパスを外して返す":        {"module \"example.com/m/scripts\"\n", "example.com/m/scripts"},
			"行末のコメントを含めない":        {"module example.com/m/scripts // c\n", "example.com/m/scripts"},
			"ブロックの形の module 行も読む": {"module (\n\texample.com/m/scripts\n)\n", "example.com/m/scripts"},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				repo := t.TempDir()
				writeFile(t, filepath.Join(repo, goModPath), c.content)
				got, err := modulePath(os.DirFS(repo))
				require.NoError(t, err)
				assert.Equal(t, c.want, got)
			})
		}
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, content := range map[string]string{
			"module 行が無い":      "go 1.22\n",
			"パスの無い module 行":   "module \n",
			"パスが2つある module 行": "module a b\n",
			"宣言が無い":            "",
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				repo := t.TempDir()
				if content != "" {
					writeFile(t, filepath.Join(repo, goModPath), content)
				}
				got, err := modulePath(os.DirFS(repo))
				require.ErrorIs(t, err, errGoSource)
				require.ErrorContains(t, err, goModPath)
				assert.Empty(t, got)
			})
		}
	})
}

func Test_dirImports(t *testing.T) {
	t.Parallel()

	t.Run("直下のソースとテストの import を返し、Go でないファイルと下のディレクトリは読まない", func(t *testing.T) {
		t.Parallel()
		repo := t.TempDir()
		writeFile(t, filepath.Join(repo, "d/a.go"), "package d\n\nimport \"fmt\"\n")
		writeFile(t, filepath.Join(repo, "d/a_test.go"), "package d\n\nimport \"testing\"\n")
		writeFile(t, filepath.Join(repo, "d/README.md"), "import \"x\"")
		writeFile(t, filepath.Join(repo, "d/sub/s.go"), "package sub\n\nimport \"os\"\n")
		got, err := dirImports(os.DirFS(repo), "d")
		require.NoError(t, err)
		assert.ElementsMatch(t, []string{"fmt", "testing"}, got)
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, c := range map[string]struct {
			files map[string]string
			msg   string
		}{
			"ディレクトリが無い":  {files: map[string]string{"other/a.go": "package other\n"}, msg: "d"},
			"Go のソースが無い": {files: map[string]string{"d/README.md": "x"}, msg: "d に Go のソースがありません"},
			"x.go という名前のディレクトリはソースと数えない": {files: map[string]string{"d/x.go/a.txt": "x"}, msg: "d に Go のソースがありません"},
			"解釈できないソースがある":               {files: map[string]string{"d/a.go": "package d\nimport (\n"}, msg: "d/a.go"},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				repo := t.TempDir()
				for p, body := range c.files {
					writeFile(t, filepath.Join(repo, p), body)
				}
				got, err := dirImports(os.DirFS(repo), "d")
				require.ErrorIs(t, err, errGoSource)
				require.ErrorContains(t, err, c.msg)
				assert.Nil(t, got)
			})
		}
	})
}

func Test_ownedTargets(t *testing.T) {
	t.Parallel()

	d := &declaration{Allowlist: []item{
		{Owner: "repository", Source: "usecases/x/src"},
		{Owner: "external", Repository: "github.com/o/r"},
	}}
	got := ownedTargets(d, gateWorkflowTargets)
	assert.Equal(t, append(append(append([]string{}, codeownerTargets...), gateWorkflowTargets...), "usecases/x/src"), got)
	assert.Len(t, codeownerTargets, 13, "固定の対象を書き換えていない")
	assert.Contains(t, codeownerTargets, "docker-compose.yaml", "道具の起動を定めるファイルを code owner の対象にする")
	assert.Contains(t, codeownerTargets, "mise.toml", "道具の版を定めるファイルを code owner の対象にする")
	assert.Contains(t, codeownerTargets, "Makefile", "起動の定義の入口を code owner の対象にする")
	assert.Contains(t, codeownerTargets, ".makefiles/", "読み込む make の定義を code owner の対象にする")
	assert.Contains(t, codeownerTargets, ".github/settings/checks.json", "required の検査の宣言を code owner の対象にする")
	assert.Contains(t, codeownerTargets, ".github/settings/rulesets/", "ruleset の宣言を code owner の対象にする")
	assert.NotContains(t, codeownerTargets, "scripts/lib/adrdoc/", "検出の道具が import するパッケージは直書きせず導く")
	assert.NotContains(t, codeownerTargets, ".github/workflows/terraform-apply.yaml", "workflow は直書きせず導く")
}

func Test_gateWorkflows(t *testing.T) {
	t.Parallel()

	t.Run("検出の job か CI の入口を走らせる workflow だけを返し、run: | の本文の make も拾い、コメントと name: は数えない", func(t *testing.T) {
		t.Parallel()
		got, err := gateWorkflows(buildRepo(t))
		require.NoError(t, err)
		assert.Equal(t, gateWorkflowTargets, got)
	})

	t.Run("対象の workflow が1つも無ければ失敗する", func(t *testing.T) {
		t.Parallel()
		repo := t.TempDir()
		writeFile(t, filepath.Join(repo, ".github/workflows/lint.yaml"), gateWorkflowFixtures["lint.yaml"])
		_, err := gateWorkflows(repo)
		require.ErrorIs(t, err, errNoGateWorkflow)
	})

	t.Run("workflow のディレクトリが無ければ失敗する", func(t *testing.T) {
		t.Parallel()
		_, err := gateWorkflows(t.TempDir())
		require.ErrorIs(t, err, os.ErrNotExist)
	})

	t.Run(".yml も読み、.yaml・.yml でないファイルとディレクトリは読まない", func(t *testing.T) {
		t.Parallel()
		repo := t.TempDir()
		run := "jobs:\n  a:\n    steps:\n      - run: make ci-apply-admin-identity\n"
		writeFile(t, filepath.Join(repo, ".github/workflows/apply.yml"), run)
		writeFile(t, filepath.Join(repo, ".github/workflows/README.md"), run)
		writeFile(t, filepath.Join(repo, ".github/workflows/dir.yaml/x.yaml"), run)
		got, err := gateWorkflows(repo)
		require.NoError(t, err)
		assert.Equal(t, []string{".github/workflows/apply.yml"}, got)
	})

	t.Run("読めない workflow があれば失敗する", func(t *testing.T) {
		t.Parallel()
		repo := buildRepo(t)
		require.NoError(t, os.Symlink(filepath.Join(repo, "missing"), filepath.Join(repo, ".github/workflows/broken.yaml")))
		_, err := gateWorkflows(repo)
		require.ErrorIs(t, err, os.ErrNotExist)
	})
}

func Test_readCodeowners(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		p := filepath.Join(t.TempDir(), "CODEOWNERS")
		writeFile(t, p, "# コメント\n\n/a/ @o\nb @o/team x@example.com\nc\n")
		got, err := readCodeowners(p)
		require.NoError(t, err)
		assert.Equal(t, []ownerRule{
			{line: 3, pattern: "/a/", owners: []string{"@o"}},
			{line: 4, pattern: "b", owners: []string{"@o/team", "x@example.com"}},
			{line: 5, pattern: "c", owners: []string{}},
		}, got)
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		tests := map[string]struct {
			content string
			want    error
		}{
			"所有者の形が違う行はエラー":     {content: "a owner\n", want: errCodeowners},
			"行末のコメントもエラー":       {content: "a @o # note\n", want: errCodeowners},
			"否定のパターンはエラー":       {content: "!a @o\n", want: errCodeowners},
			"文字クラスのパターンはエラー":    {content: "a[bc] @o\n", want: errCodeowners},
			"バックスラッシュのパターンはエラー": {content: "a\\b @o\n", want: errCodeowners},
			"閉じ括弧だけのパターンもエラー":   {content: "a] @o\n", want: errCodeowners},
			"規則が0行なら0件のエラー":     {content: "# only comments\n", want: errNoInput},
		}
		for name, tt := range tests {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				p := filepath.Join(t.TempDir(), "CODEOWNERS")
				writeFile(t, p, tt.content)
				_, err := readCodeowners(p)
				require.ErrorIs(t, err, tt.want)
			})
		}
	})
}

func Test_checkCodeowners(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		rules []ownerRule
		want  []lintreport.Finding
	}{
		"対象そのものの行が最後なら通る": {
			rules: []ownerRule{{line: 1, pattern: "*", owners: []string{"@a"}}, {line: 2, pattern: "/conftest/hcl/", owners: []string{"@o"}}},
		},
		"当たる行が無い": {
			rules: []ownerRule{{line: 1, pattern: "docs/", owners: []string{"@o"}}},
			want:  []lintreport.Finding{{File: "CODEOWNERS", Line: 1, Message: "conftest/hcl/ に当たる行がありません（ADR-0103 決定14）"}},
		},
		"後ろの広い行が上書きする": {
			rules: []ownerRule{{line: 1, pattern: "conftest/hcl/", owners: []string{"@o"}}, {line: 2, pattern: "conftest/", owners: []string{"@other"}}},
			want:  []lintreport.Finding{{File: "CODEOWNERS", Line: 2, Message: "conftest/hcl/ に最後に当たる行が conftest/ です。対象そのものの行を最後に置いてください"}},
		},
		"所有者の無い行": {
			rules: []ownerRule{{line: 3, pattern: "conftest/hcl/"}},
			want:  []lintreport.Finding{{File: "CODEOWNERS", Line: 3, Message: "conftest/hcl/ の行に所有者がありません"}},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, checkCodeowners("CODEOWNERS", tt.rules, []string{"conftest/hcl/"}))
		})
	}
}

func Test_checkTargets(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		repo := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(repo, "conftest/hcl"), 0o750))
		writeFile(t, filepath.Join(repo, ".github/CODEOWNERS"), "x")
		got, err := checkTargets(repo, "CODEOWNERS", []string{"conftest/hcl/", ".github/CODEOWNERS"})
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		tests := map[string]struct {
			prepare func(t *testing.T, repo string)
			target  string
			want    string
		}{
			"ディレクトリの対象が無い": {
				prepare: func(*testing.T, string) {},
				target:  "conftest/hcl/",
				want:    "対象 conftest/hcl/ が実在しません（ADR-0103 決定14）",
			},
			"ファイルの対象が無い": {
				prepare: func(*testing.T, string) {},
				target:  ".github/CODEOWNERS",
				want:    "対象 .github/CODEOWNERS が実在しません（ADR-0103 決定14）",
			},
			"ディレクトリの対象がファイル": {
				prepare: func(t *testing.T, repo string) { writeFile(t, filepath.Join(repo, "conftest/hcl"), "x") },
				target:  "conftest/hcl/",
				want:    "対象 conftest/hcl/ はディレクトリではありません（ADR-0103 決定14）",
			},
			"ファイルの対象がディレクトリ": {
				prepare: func(t *testing.T, repo string) {
					require.NoError(t, os.MkdirAll(filepath.Join(repo, ".github/CODEOWNERS"), 0o750))
				},
				target: ".github/CODEOWNERS",
				want:   "対象 .github/CODEOWNERS は通常のファイルではありません（ADR-0103 決定14）",
			},
			"ディレクトリの対象が symlink": {
				prepare: func(t *testing.T, repo string) {
					require.NoError(t, os.MkdirAll(filepath.Join(repo, "real"), 0o750))
					require.NoError(t, os.MkdirAll(filepath.Join(repo, "conftest"), 0o750))
					require.NoError(t, os.Symlink(filepath.Join(repo, "real"), filepath.Join(repo, "conftest/hcl")))
				},
				target: "conftest/hcl/",
				want:   "対象 conftest/hcl/ はディレクトリではありません（ADR-0103 決定14）",
			},
			"ファイルの対象が symlink": {
				prepare: func(t *testing.T, repo string) {
					writeFile(t, filepath.Join(repo, "real"), "x")
					require.NoError(t, os.MkdirAll(filepath.Join(repo, ".github"), 0o750))
					require.NoError(t, os.Symlink(filepath.Join(repo, "real"), filepath.Join(repo, ".github/CODEOWNERS")))
				},
				target: ".github/CODEOWNERS",
				want:   "対象 .github/CODEOWNERS は通常のファイルではありません（ADR-0103 決定14）",
			},
		}
		for name, tt := range tests {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				repo := t.TempDir()
				tt.prepare(t, repo)
				got, err := checkTargets(repo, "CODEOWNERS", []string{tt.target})
				require.NoError(t, err)
				assert.Equal(t, []lintreport.Finding{{File: "CODEOWNERS", Line: 1, Message: tt.want}}, got)
			})
		}
	})

	t.Run("リポジトリの root を開けなければエラー", func(t *testing.T) {
		t.Parallel()
		_, err := checkTargets(filepath.Join(t.TempDir(), "missing"), "CODEOWNERS", []string{"conftest/hcl/"})
		require.ErrorIs(t, err, os.ErrNotExist)
	})

	t.Run("確かめられない対象は所見でなくエラー", func(t *testing.T) {
		t.Parallel()

		tests := map[string]func(t *testing.T, repo string){
			"親がファイル": func(t *testing.T, repo string) { writeFile(t, filepath.Join(repo, "conftest"), "x") },
			"親が root の外への symlink": func(t *testing.T, repo string) {
				outside := t.TempDir()
				require.NoError(t, os.MkdirAll(filepath.Join(outside, "hcl"), 0o750))
				require.NoError(t, os.Symlink(outside, filepath.Join(repo, "conftest")))
			},
		}
		for name, prepare := range tests {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				repo := t.TempDir()
				prepare(t, repo)
				got, err := checkTargets(repo, "CODEOWNERS", []string{"conftest/hcl/"})
				require.Error(t, err)
				require.NotErrorIs(t, err, os.ErrNotExist)
				assert.Contains(t, err.Error(), "conftest/hcl/ の確認")
				assert.Nil(t, got)
			})
		}
	})

	t.Run("固定の対象はファイルとディレクトリの両方を持つ", func(t *testing.T) {
		t.Parallel()
		require.NotEmpty(t, codeownerTargets)
		var dirs, files int
		for _, target := range codeownerTargets {
			if strings.HasSuffix(target, "/") {
				dirs++
			} else {
				files++
			}
		}
		assert.Positive(t, dirs)
		assert.Positive(t, files)
	})
}

func Test_codeownersMatch(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		pattern string
		target  string
		want    bool
	}{
		"同じパスに当たる":               {pattern: ".github/CODEOWNERS", target: ".github/CODEOWNERS", want: true},
		"先頭の / は root に固定する":     {pattern: "/conftest/hcl/", target: "conftest/hcl/", want: true},
		"祖先のディレクトリの行が当たる":        {pattern: "conftest/", target: "conftest/hcl/", want: true},
		"固定しない名前はどの深さにも当たる":      {pattern: "hcl", target: "conftest/hcl/", want: true},
		"* はすべてに当たる":             {pattern: "*", target: "a/b.json", want: true},
		"** は0段以上に当たる":           {pattern: "conftest/**/decl.json", target: "conftest/hcl/infra_code/decl.json", want: true},
		"拡張子の glob":              {pattern: "*.json", target: "conftest/hcl/infra_code/decl.json", want: true},
		"ディレクトリだけの行はファイルに当たらない":  {pattern: "infra-code.mk/", target: ".makefiles/terraform/infra-code.mk", want: false},
		"固定した行は別の深さに当たらない":       {pattern: "/hcl/", target: "conftest/hcl/", want: false},
		"別のパスには当たらない":            {pattern: "conftest/plan/", target: "conftest/hcl/", want: false},
		"子のディレクトリの行は親に当たらない":     {pattern: "conftest/hcl/", target: "conftest/", want: false},
		"dir/* は直下に当たる":          {pattern: "conftest/*", target: "conftest/README.md", want: true},
		"dir/* は孫には当たらない":        {pattern: "/scripts/*", target: "scripts/lib/adrdoc/", want: false},
		"ディレクトリだけの行はファイルの祖先に当たる": {pattern: ".makefiles/", target: ".makefiles/terraform/infra-code.mk", want: true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, codeownersMatch(tt.pattern, tt.target))
		})
	}
}

func Test_globMatch(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		pattern []string
		segs    []string
		want    bool
	}{
		"段ごとに当てる":              {pattern: []string{"a", "*.go"}, segs: []string{"a", "b.go"}, want: true},
		"段の数が違えば当たらない":         {pattern: []string{"a"}, segs: []string{"a", "b"}, want: false},
		"** は0段に当たる":           {pattern: []string{"a", "**", "c"}, segs: []string{"a", "c"}, want: true},
		"** は複数段に当たる":          {pattern: []string{"**", "c"}, segs: []string{"a", "b", "c"}, want: true},
		"壊れたパターンは当たらない":        {pattern: []string{"["}, segs: []string{"["}, want: false},
		"空のパターンは空にだけ当たる":       {pattern: nil, segs: nil, want: true},
		"空のパターンは段のある対象に当たらない":  {pattern: nil, segs: []string{"a"}, want: false},
		"対象が先に尽きれば当たらない":       {pattern: []string{"a", "b"}, segs: []string{"a"}, want: false},
		"空の対象には段のあるパターンが当たらない": {pattern: []string{"a"}, segs: nil, want: false},
		"1文字の段は同じ1文字にだけ当たる":    {pattern: []string{"a"}, segs: []string{"b"}, want: false},
		"末尾の * は1段にだけ当たる":      {pattern: []string{"a", "*"}, segs: []string{"a", "b", "c"}, want: false},
		"末尾の * は空の残りに当たらない":    {pattern: []string{"a", "*"}, segs: []string{"a"}, want: false},
		"末尾の ** は残りの全段に当たる":    {pattern: []string{"a", "**"}, segs: []string{"a", "b", "c"}, want: true},
		"末尾の ** は空の残りに当たる":     {pattern: []string{"a", "**"}, segs: []string{"a"}, want: true},
		"** だけのパターンは空の対象に当たる":  {pattern: []string{"**"}, segs: nil, want: true},
		"** の後の段が残りに無ければ当たらない": {pattern: []string{"a", "**", "a"}, segs: []string{"a"}, want: false},
		"続いた ** は1つと同じに当たる":    {pattern: []string{"**", "**", "c"}, segs: []string{"a", "c"}, want: true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, globMatch(tt.pattern, tt.segs))
		})
	}
}

func Test_within(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		root, p string
		want    bool
	}{
		"子は内側":          {root: "/a", p: "/a/b", want: true},
		"同じパスは内側":       {root: "/a", p: "/a", want: true},
		"親は外側":          {root: "/a/b", p: "/a", want: false},
		"接頭辞が同じ別名は外側":   {root: "/a", p: "/ab", want: false},
		"..で始まる名前の子は内側": {root: "/a", p: "/a/..b", want: true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, within(tt.root, tt.p))
		})
	}
}

func Test_hasSuffix(t *testing.T) {
	t.Parallel()

	assert.True(t, hasSuffix("a.tf.json", configFiles))
	assert.True(t, hasSuffix("a.tf", configFiles))
	assert.False(t, hasSuffix("a.tfvars", configFiles))
}

func Test_sortedKeys(t *testing.T) {
	t.Parallel()

	assert.Equal(t, []string{"a", "b", "c"}, sortedKeys(map[string]int{"c": 1, "a": 2, "b": 3}))
	assert.Empty(t, sortedKeys(map[string]int{}))
}

func Test_checkCovered(t *testing.T) {
	t.Parallel()

	t.Run("最後に当たる行が所有者を持てば通し、行が無いか最後の行に所有者が無ければ違反", func(t *testing.T) {
		t.Parallel()

		rules := []ownerRule{
			{pattern: "Makefile", owners: []string{"@o"}, line: 1},
			{pattern: ".makefiles/", owners: []string{"@o"}, line: 2},
			{pattern: ".makefiles/go/", line: 3},
		}
		got := checkCovered("CODEOWNERS", rules, []string{"Makefile", ".makefiles/a.mk", ".makefiles/go/test.mk", "other.mk"})
		assert.Equal(t, []lintreport.Finding{
			{File: "CODEOWNERS", Line: 3, Message: ".makefiles/go/test.mk に最後に当たる行 .makefiles/go/ に所有者がありません（ADR-0103 決定14）"},
			{File: "CODEOWNERS", Line: 1, Message: "other.mk に当たる行がありません（ADR-0103 決定14）"},
		}, got)
	})
}

func Test_typeMessages(t *testing.T) {
	t.Parallel()

	got := typeMessages(map[string]typeClass{
		"resource.ok":   {ExecutesCode: ptr(true), BodyArgs: []string{"b"}},
		"resource.args": {ExecutesCode: ptr(false), PathArgs: []string{"p"}},
		"bad key":       {},
		"resource.none": {ExecutesCode: ptr(false)},
	})
	assert.Equal(t, []string{
		`型の分類の行 "bad key" が ` + "`<種別>.<型>`" + ` の形ではありません`,
		"型の分類の行 bad key に executes_code がありません",
		"型の分類の行 resource.args はコードを実行させないのに、引数を名指しています",
	}, got)
	assert.Empty(t, typeMessages(nil))
}

func Test_languageMessages(t *testing.T) {
	t.Parallel()

	got := languageMessages(map[string]language{
		"go":     {Contexts: []string{"go-test"}},
		"python": {Contexts: []string{"python-test", "python-lint"}},
		"ruby":   {},
	}, []string{"go-test", "python-test"})
	assert.Equal(t, []string{
		"言語 python の context python-lint が required の検査の workflow の job にありません（ADR-0103 決定18）",
		"言語 ruby に lint と test の required context がありません（ADR-0103 決定18）",
	}, got)
}

func Test_allowlistMessages(t *testing.T) {
	t.Parallel()

	t.Run("識別の形・重複・owner を項目の順に見る", func(t *testing.T) {
		t.Parallel()
		d := &declaration{Allowlist: []item{
			{ID: "usecases/x#resource.aws_lambda_function.g", Owner: "external", Repository: "github.com/org/app"},
			{ID: "usecases/x#resource.aws_lambda_function.g", Owner: "external", Repository: "github.com/org/app"},
			{ID: "bad", Owner: "nobody"},
		}}
		got, err := allowlistMessages(t.TempDir(), d)
		require.NoError(t, err)
		assert.Equal(t, []string{
			"項目 usecases/x#resource.aws_lambda_function.g が2回現れます",
			`項目 "bad" の識別が ` + "`<module のディレクトリ>#<種別>.<型>.<名前>`" + ` の形ではありません`,
			`項目 bad の owner "nobody" は repository か external のどちらかです`,
		}, got)
	})

	t.Run("本リポジトリ所有の項目の ADR を読めなければ誤りを返す", func(t *testing.T) {
		t.Parallel()
		d := &declaration{Allowlist: []item{{ID: "a#resource.t.n", Owner: "repository", Source: "s", Language: "go", ADR: "x/y"}}}
		repo := t.TempDir()
		writeFile(t, filepath.Join(repo, "usecases/x/docs/adr"), "x")
		_, err := allowlistMessages(repo, d)
		require.ErrorIs(t, err, syscall.ENOTDIR)
	})
}

func Test_repositoryItemMessages(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	writeFile(t, filepath.Join(repo, "usecases/x/internal/fn/src/handler.py"), "x")
	writeFile(t, filepath.Join(repo, "usecases/x/docs/adr/0001-fn-runtime.md"), acceptedADR)
	ok := item{ID: "i", Owner: "repository", Source: "usecases/x/internal/fn/src", Language: "python", ADR: "x/fn-runtime"}
	languages := map[string]language{"python": {}}

	t.Run("揃った項目は違反なし", func(t *testing.T) {
		t.Parallel()
		got, err := repositoryItemMessages(repo, languages, ok)
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("repository を持ち source を欠けば、その2つだけを返す", func(t *testing.T) {
		t.Parallel()
		it := ok
		it.Repository, it.Source = "github.com/o/r", ""
		got, err := repositoryItemMessages(repo, languages, it)
		require.NoError(t, err)
		assert.Equal(t, []string{
			"項目 i は本リポジトリ所有なのに repository を持っています",
			"項目 i は本リポジトリ所有なので、source・language・adr を要します（ADR-0103 決定12）",
		}, got)
	})

	t.Run("所在・言語・ADR の違反に項目の識別を付けて返す", func(t *testing.T) {
		t.Parallel()
		it := ok
		it.Source, it.Language, it.ADR = "usecases/x/internal/none", "ruby", "x/none"
		got, err := repositoryItemMessages(repo, languages, it)
		require.NoError(t, err)
		require.Len(t, got, 3)
		assert.Equal(t, "項目 i: ソースの所在 usecases/x/internal/none が実在しません", got[0])
		assert.Equal(t, "項目 i の言語 ruby が言語の対応にありません（ADR-0103 決定18）", got[1])
		assert.Contains(t, got[2], "項目 i: ADR x/none")
	})

	t.Run("ADR を読めなければ誤りを返す", func(t *testing.T) {
		t.Parallel()
		broken := t.TempDir()
		writeFile(t, filepath.Join(broken, "usecases/x/internal/fn/src/handler.py"), "x")
		writeFile(t, filepath.Join(broken, "usecases/x/docs/adr"), "x")
		_, err := repositoryItemMessages(broken, languages, ok)
		require.ErrorIs(t, err, syscall.ENOTDIR)
	})
}

func Test_externalItemMessages(t *testing.T) {
	t.Parallel()

	assert.Empty(t, externalItemMessages(item{ID: "e", Repository: "github.com/org/app"}))
	assert.Equal(t, []string{
		"項目 e は外部所有なのに source・language・adr のいずれかを持っています",
		"項目 e は外部所有なので、ソースを持つリポジトリ（`<host>/<owner>/<repo>`）を要します（ADR-0103 決定12）",
	}, externalItemMessages(item{ID: "e", ADR: "x/y", Repository: "nope"}))
}

func Test_resolveSource(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	writeFile(t, filepath.Join(repo, "usecases/x/src/a.py"), "x")
	require.NoError(t, os.Symlink(t.TempDir(), filepath.Join(repo, "usecases/x/out")))
	realRepo, err := filepath.EvalSymlinks(repo)
	require.NoError(t, err)

	t.Run("リポジトリ内の所在は実体のパスを返す", func(t *testing.T) {
		t.Parallel()
		got, msg := resolveSource(repo, "usecases/x/src")
		assert.Empty(t, msg)
		assert.Equal(t, filepath.Join(realRepo, "usecases/x/src"), got)
	})

	for name, c := range map[string]struct{ src, want string }{
		"正規化されていないパス":  {"usecases/./x/src", "正規化した相対パスではありません"},
		"ユースケースの全体":    {"usecases/x", "全体を指しています"},
		"実在しない所在":      {"usecases/x/none", "実在しません"},
		"外を指す symlink": {"usecases/x/out", "リポジトリの外か root そのもの"},
	} {
		t.Run(name+"は違反の文だけを返す", func(t *testing.T) {
			t.Parallel()
			got, msg := resolveSource(repo, c.src)
			assert.Empty(t, got)
			assert.Contains(t, msg, c.want)
		})
	}
}

func Test_sourceDirMessages(t *testing.T) {
	t.Parallel()

	t.Run("コードを持ち違反の無いディレクトリは空", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "a.py"), "x")
		assert.Empty(t, sourceDirMessages(dir, "s"))
	})

	t.Run("構成ファイルを、所在からの名前で違反にする", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "sub/main.tf"), "x")
		assert.Equal(t, []string{"所在が Terraform の構成ファイル s/sub/main.tf を含みます。所在が module の全体を指しています"}, sourceDirMessages(dir, "s"))
	})

	t.Run("コードのファイルが無ければ違反", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "README.md"), "x")
		assert.Equal(t, []string{"ソースの所在 s はコードのファイルを1つも含みません"}, sourceDirMessages(dir, "s"))
	})

	t.Run("走査できなければ違反で、コードの有無は問わない", func(t *testing.T) {
		t.Parallel()
		got := sourceDirMessages(filepath.Join(t.TempDir(), "missing"), "s")
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "ソースの所在 s を走査できません")
	})
}

func Test_sourceEntry(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.py"), "x")
	writeFile(t, filepath.Join(dir, ".hidden"), "x")
	writeFile(t, filepath.Join(dir, "README.MD"), "x")
	writeFile(t, filepath.Join(dir, "main.tf.json"), "x")
	require.NoError(t, os.Mkdir(filepath.Join(dir, "sub"), 0o750))
	require.NoError(t, os.Symlink(filepath.Join(dir, "a.py"), filepath.Join(dir, "in.py")))
	require.NoError(t, os.Symlink(t.TempDir(), filepath.Join(dir, "out")))
	realDir, err := filepath.EvalSymlinks(dir)
	require.NoError(t, err)
	entries := map[string]fs.DirEntry{}
	des, err := os.ReadDir(dir)
	require.NoError(t, err)
	for _, e := range des {
		entries[e.Name()] = e
	}

	for name, c := range map[string]struct {
		entry string
		code  bool
		msg   string
	}{
		"コードのファイルは数え、違反なし":          {"a.py", true, ""},
		"隠しファイルは数えない":               {".hidden", false, ""},
		"大文字の .MD も文書として数えない":       {"README.MD", false, ""},
		"ディレクトリは数えない":               {"sub", false, ""},
		"構成ファイルは数え、違反":              {"main.tf.json", true, "所在が Terraform の構成ファイル r/main.tf.json を含みます。所在が module の全体を指しています"},
		"所在の内側を指す symlink は数え、違反なし": {"in.py", true, ""},
		"所在の外を指す symlink は違反":       {"out", true, "r/out は所在の外を指す symlink です"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			code, msg := sourceEntry(realDir, filepath.Join(realDir, c.entry), "r/"+c.entry, entries[c.entry])
			assert.Equal(t, c.code, code)
			assert.Equal(t, c.msg, msg)
		})
	}
}

func Test_moduleDirs(t *testing.T) {
	t.Parallel()

	got := moduleDirs([]string{"example.com/m", "example.com/m/lib/a", "fmt", "example.com/mx/b"}, "example.com/m", "scripts")
	assert.Equal(t, []string{"scripts", "scripts/lib/a"}, got)
	assert.Empty(t, moduleDirs([]string{"fmt"}, "example.com/m", "scripts"))
}
