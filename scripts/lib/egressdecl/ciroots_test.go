package egressdecl

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"terraform-aws-boilerplate/scripts/lib/cientry"
	"terraform-aws-boilerplate/scripts/lib/workflow"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const workflowHead = "name: T\n\njobs:\n"

// testCIMake は bindingSSOT の root を実行する CI の入口。
var testCIMake = ciMakeFixture([3]string{cientry.Plan, "t", "identity"})

// ciMakeFixture は cientry.Parse が読める ci.mk の本文を組む。entries は {種別, env, root}。
// 登録簿に無い種別の role は plan にする。
func ciMakeFixture(entries ...[3]string) string {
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
		role := "plan"
		if k, ok := cientry.Lookup(e[0]); ok {
			role = k.Role(cientry.Root(e[2]))
		}
		b.WriteString(".PHONY: " + target + "\n" +
			target + ": SHELL := /bin/bash\n" +
			target + ": TF_LOCAL_PROFILE := $(call CI_PROFILE," + e[1] + "," + role + ")\n" +
			target + ":\n\t@$(call CI_" + strings.ToUpper(e[0]) + "," + e[1] + "," + e[2] + ")\n")
	}
	return b.String()
}

func bindingSSOT(t *testing.T) *Decl {
	t.Helper()
	return mustParse(t, "[job.\"a.yaml:one\"]\nclasses = []\n[job.\"a.yaml:two\"]\nclasses = []\n[root.\"env/t/identity\"]\njobs = [\"a.yaml:one\"]\n")
}

func ciWorkflow(jobID, run string) string {
	return workflowHead + "  " + jobID + ":\n    steps:\n      - name: Run\n        run: " + run + "\n"
}

func Test_Decl_CheckCIRoots(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("ジョブが実行する root と宣言が一致すれば、ジョブごとに root で Terraform を実行するかを返す", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFile(t, repo, cientry.Makefile, testCIMake)
			writeFile(t, repo, ".github/workflows/a.yaml", ciWorkflow("one", "make ci-plan-t-identity"))
			got, err := bindingSSOT(t).CheckCIRoots(repo, []string{"a.yaml"})
			require.NoError(t, err)
			assert.Equal(t, map[string]RootRuns{"a.yaml:one": {"env/t/identity": true}}, got)
		})

		t.Run("登録簿の一部の種別の入口しか持たない ci.mk も読む", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFile(t, repo, cientry.Makefile, ciMakeFixture([3]string{cientry.Unlock, "t", "identity"}))
			writeFile(t, repo, ".github/workflows/a.yaml", ciWorkflow("one", "make ci-unlock-t-identity"))
			got, err := bindingSSOT(t).CheckCIRoots(repo, []string{"a.yaml"})
			require.NoError(t, err)
			assert.Equal(t, map[string]RootRuns{"a.yaml:one": {"env/t/identity": false}}, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("リポジトリを開けなければ弾く", func(t *testing.T) {
			t.Parallel()
			_, err := bindingSSOT(t).CheckCIRoots(filepath.Join(t.TempDir(), "missing"), nil)
			require.ErrorIs(t, err, os.ErrNotExist)
		})

		t.Run("ci.mk が無ければ弾く", func(t *testing.T) {
			t.Parallel()
			_, err := bindingSSOT(t).CheckCIRoots(t.TempDir(), nil)
			require.ErrorIs(t, err, os.ErrNotExist)
		})

		t.Run("ci.mk を解釈できなければ弾く", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFile(t, repo, cientry.Makefile, "all:\n")
			_, err := bindingSSOT(t).CheckCIRoots(repo, nil)
			require.ErrorIs(t, err, cientry.ErrParse)
		})

		t.Run("ci.mk に登録簿に無い種別の入口があれば弾く", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFile(t, repo, cientry.Makefile, ciMakeFixture([3]string{cientry.Plan, "t", "identity"}, [3]string{"import", "t", "identity"}))
			writeFile(t, repo, ".github/workflows/a.yaml", ciWorkflow("one", "make ci-plan-t-identity"))
			_, err := bindingSSOT(t).CheckCIRoots(repo, []string{"a.yaml"})
			require.ErrorIs(t, err, cientry.ErrKindUnknown)
			assert.Contains(t, err.Error(), "ci-import-t-identity")
		})

		t.Run("workflow を読めなければ弾く", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFile(t, repo, cientry.Makefile, testCIMake)
			_, err := bindingSSOT(t).CheckCIRoots(repo, []string{"missing.yaml"})
			require.ErrorIs(t, err, os.ErrNotExist)
		})

		t.Run("宣言の名指すジョブが root を実行していなければ弾く", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFile(t, repo, cientry.Makefile, testCIMake)
			writeFile(t, repo, ".github/workflows/a.yaml", ciWorkflow("one", "make lint"))
			_, err := bindingSSOT(t).CheckCIRoots(repo, []string{"a.yaml"})
			require.ErrorIs(t, err, errRootJobIdle)
		})
	})
}

func Test_ciEntries(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for _, k := range cientry.Kinds() {
			if k.EnvOnly() {
				t.Run(k.Name+" の入口は root に触れないので、root を空にする", func(t *testing.T) {
					t.Parallel()
					got := ciEntries([]cientry.Entry{{Target: "ci-" + k.Name + "-t", Kind: k, Env: "t"}})
					assert.Equal(t, map[string]ciEntry{"ci-" + k.Name + "-t": {root: "", terraform: k.Terraform}}, got)
				})
				continue
			}
			t.Run(k.Name+" の入口を root のパスと、その種別が Terraform を実行するかに写す", func(t *testing.T) {
				t.Parallel()
				got := ciEntries([]cientry.Entry{
					{Target: "ci-" + k.Name + "-t-identity", Kind: k, Env: "t", Root: cientry.RootIdentity},
					{Target: "ci-" + k.Name + "-t-workload", Kind: k, Env: "t", Root: cientry.RootWorkload},
				})
				assert.Equal(t, map[string]ciEntry{
					"ci-" + k.Name + "-t-identity": {root: "env/t/identity", terraform: k.Terraform},
					"ci-" + k.Name + "-t-workload": {root: "env/t", terraform: k.Terraform},
				}, got)
			})
		}

		t.Run("入口が無ければ空を返す", func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, ciEntries(nil))
		})
	})
}

func Test_ranRoots(t *testing.T) {
	t.Parallel()

	targets := map[string]ciEntry{
		"ci-plan-t-identity":   {root: "env/t/identity", terraform: true},
		"ci-apply-t-identity":  {root: "env/t/identity", terraform: true},
		"ci-plan-t-workload":   {root: "env/t", terraform: true},
		"ci-unlock-t-identity": {root: "env/t/identity"},
		"ci-hold-t-identity":   {root: "env/t/identity", terraform: true},
		"ci-opsplan-t":         {},
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("ジョブごとに実行する root を重複なく返し、コメントの中の名前は数えない", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFile(t, repo, ".github/workflows/a.yaml", ciWorkflow("one", "make ci-plan-t-identity ci-apply-t-identity ci-plan-t-workload")+
				"      # make ci-plan-unknown\n"+
				"  two:\n    steps:\n      - name: Lint\n        run: make lint\n")
			got, err := ranRoots(openRoot(t, repo), []string{"a.yaml"}, targets)
			require.NoError(t, err)
			assert.Equal(t, map[string]RootRuns{"a.yaml:one": {"env/t/identity": true, "env/t": true}}, got)
		})

		t.Run("lock を残す入口で触れる root は Terraform を実行する root とする", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFile(t, repo, ".github/workflows/a.yaml", ciWorkflow("one", "make ci-hold-t-identity"))
			got, err := ranRoots(openRoot(t, repo), []string{"a.yaml"}, targets)
			require.NoError(t, err)
			assert.Equal(t, map[string]RootRuns{"a.yaml:one": {"env/t/identity": true}}, got)
		})

		t.Run("root に触れない入口だけを呼ぶジョブは、空の root の集合で返す", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFile(t, repo, ".github/workflows/a.yaml", ciWorkflow("one", "make ci-opsplan-t"))
			got, err := ranRoots(openRoot(t, repo), []string{"a.yaml"}, targets)
			require.NoError(t, err)
			assert.Equal(t, map[string]RootRuns{"a.yaml:one": {}}, got)
		})

		t.Run("root に触れない入口の名前を run: の外に書くだけのジョブは、空の root の集合で返さない", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFile(t, repo, ".github/workflows/a.yaml", workflowHead+"  one:\n    steps:\n      - name: Show\n        env:\n          TARGET: ci-opsplan-t\n        run: echo \"$TARGET\"\n"+
				"  two:\n    steps:\n      - name: Show\n        run: echo make ci-opsplan-t\n")
			got, err := ranRoots(openRoot(t, repo), []string{"a.yaml"}, targets)
			require.NoError(t, err)
			assert.Empty(t, got)
		})

		t.Run("root に触れない入口の名前を run: のコメントに書くだけのジョブは、空の root の集合で返さない", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFile(t, repo, ".github/workflows/a.yaml", workflowHead+"  one:\n    steps:\n      - name: Show\n        run: make --version # ci-opsplan-t\n"+
				"  two:\n    steps:\n      - name: Show\n        run: make lint ci-opsplan-t\n")
			got, err := ranRoots(openRoot(t, repo), []string{"a.yaml"}, targets)
			require.NoError(t, err)
			assert.Empty(t, got)
		})

		t.Run("root に触れない入口を oidc-job-lint の受ける形の run: で呼ぶジョブは、空の root の集合で返す", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFile(t, repo, ".github/workflows/a.yaml", workflowHead+
				"  one:\n    steps:\n      - name: Run\n        run : make ci-opsplan-t RUNNER_MODE=host\n"+
				"  two:\n    steps:\n      - run: make RUNNER_MODE=host ci-opsplan-t\n"+
				"  three:\n    steps:\n      - name: Run\n        \"run\": make -k ci-opsplan-t\n")
			got, err := ranRoots(openRoot(t, repo), []string{"a.yaml"}, targets)
			require.NoError(t, err)
			assert.Equal(t, map[string]RootRuns{"a.yaml:one": {}, "a.yaml:two": {}, "a.yaml:three": {}}, got)
		})

		t.Run("root に触れない入口と触れる入口を呼ぶジョブは、触れる root だけを返す", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFile(t, repo, ".github/workflows/a.yaml", ciWorkflow("one", "make ci-opsplan-t ci-plan-t-workload"))
			got, err := ranRoots(openRoot(t, repo), []string{"a.yaml"}, targets)
			require.NoError(t, err)
			assert.Equal(t, map[string]RootRuns{"a.yaml:one": {"env/t": true}}, got)
		})

		t.Run("ci.mk に無い lock を残す入口は未知の入口として落とす", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFile(t, repo, ".github/workflows/a.yaml", ciWorkflow("one", "make ci-hold-x"))
			_, err := ranRoots(openRoot(t, repo), []string{"a.yaml"}, targets)
			require.ErrorIs(t, err, errCITargetUnknown)
		})

		t.Run("lock の解除の入口だけで触れる root は Terraform を実行しない root とする", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFile(t, repo, ".github/workflows/a.yaml", ciWorkflow("one", "make ci-unlock-t-identity"))
			got, err := ranRoots(openRoot(t, repo), []string{"a.yaml"}, targets)
			require.NoError(t, err)
			assert.Equal(t, map[string]RootRuns{"a.yaml:one": {"env/t/identity": false}}, got)
		})

		for _, c := range []struct{ name, run string }{
			{"lock の解除の後に plan", "make ci-unlock-t-identity ci-plan-t-identity"},
			{"apply の後に lock の解除", "make ci-apply-t-identity ci-unlock-t-identity"},
		} {
			t.Run(c.name+"の入口を呼ぶジョブは、その root で Terraform を実行するとみなす", func(t *testing.T) {
				t.Parallel()
				repo := t.TempDir()
				writeFile(t, repo, ".github/workflows/a.yaml", ciWorkflow("one", c.run))
				got, err := ranRoots(openRoot(t, repo), []string{"a.yaml"}, targets)
				require.NoError(t, err)
				assert.Equal(t, map[string]RootRuns{"a.yaml:one": {"env/t/identity": true}}, got)
			})
		}

		t.Run("step の名前と、入口の名前を一部に含む別の名前は数えない", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFile(t, repo, ".github/workflows/a.yaml", workflowHead+"  one:\n    steps:\n      - name: Plan ci-plan-t-identity\n        run: make tf-ci-plan-t-identity\n")
			got, err := ranRoots(openRoot(t, repo), []string{"a.yaml"}, targets)
			require.NoError(t, err)
			assert.Empty(t, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, c := range map[string]struct{ run, token string }{
			"式で組んだ名前":       {"make ci-plan-${{ matrix.env }}-identity", ": ci-plan-（"},
			"名前に使わない字が続く名前": {"make ci-plan-t-identity_v2", ": ci-plan-t-identity_v2（"},
		} {
			t.Run(name+"を、切り詰めずに未知の入口として弾く", func(t *testing.T) {
				t.Parallel()
				repo := t.TempDir()
				writeFile(t, repo, ".github/workflows/a.yaml", ciWorkflow("one", c.run))
				_, err := ranRoots(openRoot(t, repo), []string{"a.yaml"}, targets)
				require.ErrorIs(t, err, errCITargetUnknown)
				assert.Contains(t, err.Error(), c.token)
			})
		}

		t.Run("job の外で入口を名指せば弾く", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFile(t, repo, ".github/workflows/a.yaml", "name: T\nenv:\n  TARGET: ci-plan-t-identity\n\njobs:\n"+
				strings.TrimPrefix(ciWorkflow("one", "make \"$TARGET\""), workflowHead))
			_, err := ranRoots(openRoot(t, repo), []string{"a.yaml"}, targets)
			require.ErrorIs(t, err, errCIOutsideJob)
			assert.Contains(t, err.Error(), "a.yaml 3 行目")
		})

		t.Run("ci.mk に無い入口を呼べば弾く", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFile(t, repo, ".github/workflows/a.yaml", ciWorkflow("one", "make ci-apply-t-workload"))
			_, err := ranRoots(openRoot(t, repo), []string{"a.yaml"}, targets)
			require.ErrorIs(t, err, errCITargetUnknown)
			assert.Contains(t, err.Error(), "ci-apply-t-workload")
		})
	})
}

func Test_entryTokens(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for text, want := range map[string][]string{
			"        run: make ci-plan-a-identity ci-apply-a-identity RUNNER_MODE=host": {"ci-plan-a-identity", "ci-apply-a-identity"},
			"        run: make ci-plan-${{ x }}":                                        {"ci-plan-"},
			"        run: make ci-unlock-a-identity RUNNER_MODE=host":                   {"ci-unlock-a-identity"},
			"        run: make ci-hold-a-identity RUNNER_MODE=host":                     {"ci-hold-a-identity"},
			"        run: make tf-ci-plan-a-identity lint":                              nil,
			"      - name: Plan ci-plan-a-identity":                                     nil,
			"        # make ci-plan-a-identity":                                         nil,
		} {
			t.Run(text+" から入口の名前を拾う", func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, want, entryTokens(workflow.Line{Number: 1, Text: text}))
			})
		}

		for _, k := range cientry.Kinds() {
			t.Run("登録簿の種別 "+k.Name+" の入口の名前を拾う", func(t *testing.T) {
				t.Parallel()
				want := "ci-" + k.Name + "-a-identity"
				assert.Equal(t, []string{want}, entryTokens(workflow.Line{Number: 1, Text: "        run: make " + want}))
			})
		}
	})
}

func Test_Decl_checkBindings(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("実行する root と名指しが一致すれば成功する", func(t *testing.T) {
			t.Parallel()
			assert.NoError(t, bindingSSOT(t).checkBindings(map[string]RootRuns{"a.yaml:one": {"env/t/identity": true}}))
		})

		t.Run("lock の解除だけで root に触れるジョブも、名指しが一致すれば成功する", func(t *testing.T) {
			t.Parallel()
			assert.NoError(t, bindingSSOT(t).checkBindings(map[string]RootRuns{"a.yaml:one": {"env/t/identity": false}}))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("宣言に無い root を実行するジョブを弾く", func(t *testing.T) {
			t.Parallel()
			err := bindingSSOT(t).checkBindings(map[string]RootRuns{"a.yaml:one": {"env/t/identity": true, "env/t": true}})
			require.ErrorIs(t, err, ErrRootUnbound)
			assert.Contains(t, err.Error(), "env/t を実行します")
		})

		t.Run("root を名指されていないジョブが root を実行すれば弾く", func(t *testing.T) {
			t.Parallel()
			err := bindingSSOT(t).checkBindings(map[string]RootRuns{"a.yaml:one": {"env/t/identity": true}, "a.yaml:two": {"env/t/identity": false}})
			require.ErrorIs(t, err, ErrRootUnbound)
			assert.Contains(t, err.Error(), "a.yaml:two")
		})

		t.Run("名指されたジョブが root を実行していなければ弾く", func(t *testing.T) {
			t.Parallel()
			err := bindingSSOT(t).checkBindings(map[string]RootRuns{})
			require.ErrorIs(t, err, errRootJobIdle)
			assert.Contains(t, err.Error(), "a.yaml:one")
		})
	})
}

func Test_runsEntry(t *testing.T) {
	t.Parallel()

	for text, want := range map[string]bool{
		"        run: make ci-opsplan-t RUNNER_MODE=host":   true,
		"      - run : make -k ci-opsplan-t":                true,
		`        "run": make RUNNER_MODE=host ci-opsplan-t`: true,
		"        run: make --version # ci-opsplan-t":        false,
		"        run: make ci-opsplan-t # 説明":               false,
		"        run: make lint ci-opsplan-t":               false,
		"        run: echo make ci-opsplan-t":               false,
		"        run: make ci-opsplan-tx":                   false,
		"          TARGET: make ci-opsplan-t":               false,
		"        run: make ci-opsplan-t RUNNER_MODE=docker": false,
	} {
		t.Run(text, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, runsEntry(workflow.Line{Text: text}, "ci-opsplan-t"))
		})
	}
}

func TestWorkflowFiles(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run(".yaml と .yml の workflow を整列して返し、ほかの拡張子は返さない", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			for _, name := range []string{"b.yml", "a.yaml", "c.yaml", "README.md"} {
				writeFile(t, repo, ".github/workflows/"+name, workflowHead)
			}
			got, err := WorkflowFiles(repo)
			require.NoError(t, err)
			dir := filepath.Join(repo, ".github", "workflows")
			assert.Equal(t, []string{filepath.Join(dir, "a.yaml"), filepath.Join(dir, "b.yml"), filepath.Join(dir, "c.yaml")}, got)
		})

		t.Run("workflow のディレクトリが無ければ空を返す", func(t *testing.T) {
			t.Parallel()
			got, err := WorkflowFiles(t.TempDir())
			require.NoError(t, err)
			assert.Empty(t, got)
		})
	})
}

func Test_Decl_Runners(t *testing.T) {
	t.Parallel()

	// runnerRepo は、one のジョブが plan を、two のジョブが lock の解除だけを、env/t/identity で呼ぶリポジトリ。
	runnerRepo := func(t *testing.T) string {
		t.Helper()
		repo := t.TempDir()
		writeFile(t, repo, cientry.Makefile, ciMakeFixture([3]string{cientry.Plan, "t", "identity"}, [3]string{cientry.Unlock, "t", "identity"}))
		writeFile(t, repo, ".github/workflows/a.yaml", ciWorkflow("one", "make ci-plan-t-identity"))
		writeFile(t, repo, ".github/workflows/b.yml", ciWorkflow("two", "make ci-unlock-t-identity"))
		return repo
	}
	const jobs = "[job.\"a.yaml:one\"]\nclasses = []\n[job.\"b.yml:two\"]\nclasses = []\n"

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("root ごとに、その root で Terraform を実行するジョブだけを返す", func(t *testing.T) {
			t.Parallel()
			s := mustParse(t, jobs+"[root.\"env/t/identity\"]\njobs = [\"b.yml:two\", \"a.yaml:one\"]\n")
			got, err := s.Runners(runnerRepo(t))
			require.NoError(t, err)
			assert.Equal(t, map[string][]string{"env/t/identity": {"a.yaml:one"}}, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("ジョブが実行する root を宣言が名指していなければ弾く", func(t *testing.T) {
			t.Parallel()
			s := mustParse(t, jobs+"[root.\"env/t/identity\"]\njobs = [\"a.yaml:one\"]\n")
			_, err := s.Runners(runnerRepo(t))
			require.ErrorIs(t, err, ErrRootUnbound)
			assert.Contains(t, err.Error(), "b.yml:two")
		})

		t.Run("ci.mk が無ければ弾く", func(t *testing.T) {
			t.Parallel()
			_, err := bindingSSOT(t).Runners(t.TempDir())
			require.ErrorIs(t, err, os.ErrNotExist)
		})
	})
}

func Test_CIJobs(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("入口ごとに root と種別と run: で実行するかを返し、plan と apply を区別する", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFile(t, repo, cientry.Makefile, ciMakeFixture([3]string{cientry.Plan, "t", "identity"}, [3]string{cientry.Apply, "t", "identity"}))
			writeFile(t, repo, ".github/workflows/a.yaml", workflowHead+
				"  one:\n    steps:\n      - name: Run\n        run: make ci-apply-t-identity RUNNER_MODE=host\n"+
				"  two:\n    steps:\n      - name: Run\n        env:\n          X: ci-apply-t-identity\n        run: make ci-plan-t-identity\n"+
				"  three:\n    steps:\n      - name: Run\n        run: echo none\n")
			got, err := CIJobs(repo)
			require.NoError(t, err)
			assert.Equal(t, map[string]CIJob{
				"a.yaml:one": {Name: "one", Entries: []EntryUse{{Target: "ci-apply-t-identity", Root: "env/t/identity", Kind: cientry.Apply, Run: true}}},
				"a.yaml:two": {Name: "two", Entries: []EntryUse{
					{Target: "ci-apply-t-identity", Root: "env/t/identity", Kind: cientry.Apply, Run: false},
					{Target: "ci-plan-t-identity", Root: "env/t/identity", Kind: cientry.Plan, Run: true},
				}},
			}, got)
		})

		t.Run("job の name: のリテラルを名前にする", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFile(t, repo, cientry.Makefile, ciMakeFixture([3]string{cientry.Apply, "t", "identity"}))
			writeFile(t, repo, ".github/workflows/a.yaml", workflowHead+"  one:\n    name: Apply\n    steps:\n      - name: Run\n        run: make ci-apply-t-identity\n")
			got, err := CIJobs(repo)
			require.NoError(t, err)
			assert.Equal(t, "Apply", got["a.yaml:one"].Name)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("ci.mk が無ければ弾く", func(t *testing.T) {
			t.Parallel()
			_, err := CIJobs(t.TempDir())
			require.ErrorIs(t, err, os.ErrNotExist)
		})

		t.Run("ci.mk に無い入口を名指せば弾く", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFile(t, repo, cientry.Makefile, testCIMake)
			writeFile(t, repo, ".github/workflows/a.yaml", ciWorkflow("one", "make ci-apply-t-identity"))
			_, err := CIJobs(repo)
			require.ErrorIs(t, err, errCITargetUnknown)
		})

		t.Run("job の外に入口の名前があれば弾く", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFile(t, repo, cientry.Makefile, testCIMake)
			writeFile(t, repo, ".github/workflows/a.yaml", "name: T\nenv:\n  X: ci-plan-t-identity\njobs:\n  one:\n    steps:\n      - run: echo\n")
			_, err := CIJobs(repo)
			require.ErrorIs(t, err, errCIOutsideJob)
		})
	})
}

func Test_jobNames(t *testing.T) {
	t.Parallel()

	job := func(id, body string) string { return "  " + id + ":\n" + body + "    runs-on: x\n" }
	for name, c := range map[string]struct {
		jobs string
		want map[string]string
	}{
		"name: が無ければ job id、素の name: ならその字面": {
			jobs: job("a", "") + job("b", "    name: Apply b\n"),
			want: map[string]string{"a": "a", "b": "Apply b"},
		},
		"name: のコメントは名前に含めない": {
			jobs: job("a", "    name: apply # c\n"),
			want: map[string]string{"a": "apply"},
		},
		"引用符付きの name: の値は決められない": {
			jobs: job("a", "    name: 'Apply'\n"),
			want: map[string]string{},
		},
		"name: が式なら決められない": {
			jobs: job("a", "    name: apply (${{ matrix.x }})\n"),
			want: map[string]string{},
		},
		"引用符付きのキーを持つ job は決められず、ほかの job も重なりうるので決めない": {
			jobs: job("a", "    \"name\": Other\n") + job("b", ""),
			want: map[string]string{},
		},
		"flow の mapping の job は決められない": {
			jobs: "  a: {runs-on: x, name: b}\n" + job("b", ""),
			want: map[string]string{},
		},
		"matrix を持つ job は決められない": {
			jobs: job("a", "    strategy:\n      matrix:\n        x: [1]\n"),
			want: map[string]string{},
		},
		"matrix を持たない strategy は妨げない": {
			jobs: job("a", "    strategy:\n      fail-fast: false\n"),
			want: map[string]string{"a": "a"},
		},
		"ほかの job の name: が自分の id と同じなら、どちらも決めない": {
			jobs: job("apply", "") + job("other", "    name: apply\n"),
			want: map[string]string{},
		},
		"reusable workflow の呼び出しの名前の頭に当たる名前は決めない": {
			jobs: job("notify", "    uses: ./.github/workflows/n.yaml\n") + job("a", "    name: notify / send\n") + job("b", ""),
			want: map[string]string{"b": "b"},
		},
		"name: が2つの job は決められない": {
			jobs: job("a", "    name: x\n    name: y\n"),
			want: map[string]string{},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := jobNames([]byte(workflowHead + c.jobs))
			if got == nil {
				got = map[string]string{}
			}
			assert.Equal(t, c.want, got)
		})
	}

	t.Run("YAML として読めなければ、どの job も決めない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, jobNames([]byte("jobs: [\n")))
	})
}

func Test_patternOf(t *testing.T) {
	t.Parallel()

	node := func(t *testing.T, body string) *yaml.Node {
		t.Helper()
		var doc yaml.Node
		require.NoError(t, yaml.Unmarshal([]byte(body), &doc))
		return doc.Content[0]
	}
	assert.Equal(t, jobPattern{exact: "j"}, patternOf("j", node(t, "runs-on: x\n")))
	assert.Equal(t, jobPattern{prefix: "Call / "}, patternOf("j", node(t, "name: Call\nuses: ./x.yaml\n")))
	assert.Equal(t, jobPattern{}, patternOf("j", node(t, "<<: {name: x}\n")), "merge キー")
	assert.Equal(t, jobPattern{}, patternOf("j", node(t, "name: 1\n")), "文字列でない name")
	assert.Equal(t, jobPattern{}, patternOf("j", node(t, "[1]\n")), "mapping でない job")
}

func Test_yamlValue(t *testing.T) {
	t.Parallel()

	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("a: b\nl: [1]\n"), &doc))
	assert.Equal(t, "b", yamlValue(doc.Content[0], "a").Value)
	assert.Nil(t, yamlValue(doc.Content[0], "x"))
	assert.Nil(t, yamlValue(yamlValue(doc.Content[0], "l"), "a"))
	assert.Nil(t, yamlValue(nil, "a"))
}

func TestJobNames(t *testing.T) {
	t.Parallel()

	t.Run("jobNames と同じく、名前がただ1つに決まる job だけを返す", func(t *testing.T) {
		t.Parallel()
		data := []byte("jobs:\n  a:\n    runs-on: x\n  b:\n    name: a\n    runs-on: x\n  c:\n    runs-on: x\n")
		assert.Equal(t, jobNames(data), JobNames(data))
		assert.Equal(t, map[string]string{"c": "c"}, JobNames(data))
	})
}
