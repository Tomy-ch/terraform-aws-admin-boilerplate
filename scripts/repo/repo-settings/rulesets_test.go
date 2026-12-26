package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/branchdecl"
	"scripts/lib/checksdecl"
	"scripts/lib/testenv"
)

// editorconfig-checker-disable -- raw string の fixture は埋め込んだ JSON の字下げを持つ。撤回: fixture を外部ファイルへ移したとき

const (
	rulesetHead = `{
  "name": "NAME",
  "target": "branch",
  "enforcement": "active",
  "conditions": {
    "ref_name": {
      "exclude": [],
      "include": [
        "INCLUDE"
      ]
    }
  },
  "rules": [
    {"type": "deletion"},
    {"type": "non_fast_forward"},
    {"type": "pull_request", "parameters": {
      "require_code_owner_review": true,
      "required_review_thread_resolution": true,
      "required_approving_review_count": 1,
      "allowed_merge_methods": ["merge"]
    }},
    {
      "type": "required_status_checks",
      "parameters": {
        "strict_required_status_checks_policy": false,
        "do_not_enforce_on_create": ON_CREATE,
        "required_status_checks": [
`
	rulesetTail = `
        ]
      }
    }
  ],
  "bypass_actors": []
}
`
)

const checksFixture = `{"checks": [
  {"name": "lint", "workflow": "lint.yaml", "paths": [], "scope": "tree", "required": true},
  {"name": "repo-settings-check", "workflow": "lint.yaml", "paths": [], "scope": "tree", "required": true},
  {"name": "plan-x", "workflow": "plan.yaml", "paths": [], "scope": "tree", "required": true, "plan_env": "x", "contexts": ["plan-x-identity", "plan-x-workload"]}
]}`

// rulesetFixture は、対象 include に contexts を required とする ruleset の宣言を、生成する区間を組み直しても変わらない形で返します。
func rulesetFixture(name, include string, onLine bool, contexts ...string) string {
	items := make([]string, 0, len(contexts))
	for _, c := range contexts {
		items = append(items, "          {\n            \"context\": \""+c+"\",\n            \"integration_id\": 15368\n          }")
	}
	head := strings.NewReplacer("NAME", name, "INCLUDE", include, "ON_CREATE", strconv.FormatBool(onLine)).Replace(rulesetHead)
	return head + strings.Join(items, ",\n") + rulesetTail
}

// editorconfig-checker-enable

var (
	releaseFile = rulesetFile("release")
	hotfixFile  = rulesetFile("hotfix")
	mainFile    = rulesetFile("main")

	mainContexts = []string{"deploy-source-check-x", "plan-x-identity", "plan-x-workload", contextLineGate}

	releaseFixture = rulesetFixture("release", "refs/heads/release/**/*", true, contextGate)
	hotfixFixture  = rulesetFixture("hotfix", "refs/heads/hotfix/**/*", true, contextGate)
	mainFixture    = rulesetFixture("main", "refs/heads/main", false, mainContexts...)
	staleRelease   = rulesetFixture("release", "refs/heads/old", true, contextGate)
	staleHotfix    = rulesetFixture("hotfix", "refs/heads/old", true, contextGate)

	releaseSpec = rulesetSpec{path: releaseFile, name: "release", role: roleLine, include: "refs/heads/release/**/*", contexts: []string{contextGate}}
	hotfixSpec  = rulesetSpec{path: hotfixFile, name: "hotfix", role: roleLine, include: "refs/heads/hotfix/**/*", contexts: []string{contextGate}}
	mainSpec    = rulesetSpec{path: mainFile, name: "main", role: roleDeploy, include: "refs/heads/main", contexts: mainContexts}
)

func lineBranches(deploy ...branchdecl.DeployBranch) branches {
	return branches{Deploy: deploy, Lines: branchdecl.Lines{Release: "release/", Hotfix: "hotfix/"}, Revert: "revert/"}
}

func Test_rulesetFile(t *testing.T) {
	t.Parallel()

	t.Run("名前に .json を付けた、rulesets/ の下のパスを返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, ".github/settings/rulesets/production.json", rulesetFile("production"))
	})
}

func specsOf(decls []rulesetDecl) []rulesetSpec {
	out := make([]rulesetSpec, 0, len(decls))
	for _, d := range decls {
		out = append(out, d.spec)
	}
	return out
}

func Test_readRulesets(t *testing.T) {
	t.Parallel()

	read := func(t *testing.T, root string) ([]rulesetDecl, error) {
		t.Helper()
		b, err := branchdecl.Read(filepath.Join(root, branchesFile))
		require.NoError(t, err)
		return readRulesets(root, b)
	}

	t.Run("線の役割、デプロイブランチの順に、今の内容と生成する区間を組み直した内容を返す", func(t *testing.T) {
		t.Parallel()
		root := writeRepo(t, staleRelease)
		writeFile(t, root, hotfixFile, staleHotfix)
		got, err := read(t, root)
		require.NoError(t, err)
		require.Equal(t, []rulesetSpec{releaseSpec, hotfixSpec, mainSpec}, specsOf(got))
		assert.Equal(t, staleRelease, string(got[0].current))
		assert.Equal(t, releaseFixture, string(got[0].rendered))
		assert.Equal(t, staleHotfix, string(got[1].current))
		assert.Equal(t, hotfixFixture, string(got[1].rendered))
		assert.Equal(t, mainFixture, string(got[2].current))
		assert.Equal(t, mainFixture, string(got[2].rendered))
	})

	cases := []struct {
		name    string
		mutate  func(t *testing.T, root string)
		wantErr error
		message string
	}{
		{"rulesets/ が無ければ、足りないファイルをすべて挙げて失敗する", func(t *testing.T, root string) {
			t.Helper()
			testenv.RemoveUnder(t, root, rulesetsDir)
		}, errMissingRuleset, strings.Join([]string{releaseFile, hotfixFile, mainFile}, ", ")},
		{"checks.json が無ければ失敗する", func(t *testing.T, root string) {
			t.Helper()
			require.NoError(t, os.Remove(filepath.Join(root, checksdecl.File)))
		}, os.ErrNotExist, checksdecl.File},
		{"checks.json を解釈できなければ失敗する", func(t *testing.T, root string) {
			t.Helper()
			writeFile(t, root, checksdecl.File, `{"checks": [{"name": "x"}]}`)
		}, checksdecl.ErrDecl, checksdecl.File},
		{"checks.json に検査が無ければ失敗する", func(t *testing.T, root string) {
			t.Helper()
			writeFile(t, root, checksdecl.File, `{"checks": []}`)
		}, checksdecl.ErrNoChecks, checksdecl.File},
		{"宣言に無い .json があれば失敗する", func(t *testing.T, root string) {
			t.Helper()
			writeFile(t, root, rulesetFile("old"), mainFixture)
		}, errStaleRuleset, rulesetFile("old")},
		{"plan_env の env にデプロイブランチが無ければ失敗する", func(t *testing.T, root string) {
			t.Helper()
			writeFile(t, root, checksdecl.File, strings.Replace(checksFixture, `"plan_env": "x"`, `"plan_env": "y"`, 1))
		}, errRulesetSpec, `"y"`},
		{"ADR-0603 を満たさない宣言があれば失敗する", func(t *testing.T, root string) {
			t.Helper()
			writeFile(t, root, hotfixFile, strings.Replace(hotfixFixture, `{"type": "deletion"},`, ``, 1))
		}, errRulesetPolicy, hotfixFile},
		{"include を定められなければ失敗する", func(t *testing.T, root string) {
			t.Helper()
			writeFile(t, root, hotfixFile, strings.Replace(hotfixFixture, `"include"`, `"included"`, 1))
		}, errRegion, hotfixFile},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := writeRepo(t, releaseFixture)
			tc.mutate(t, root)
			_, err := read(t, root)
			require.ErrorIs(t, err, tc.wantErr)
			assert.ErrorContains(t, err, tc.message)
		})
	}
}

func Test_readRulesetSources(t *testing.T) {
	t.Parallel()

	specs := []rulesetSpec{releaseSpec, hotfixSpec}

	t.Run("specs の順に内容を返す", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeFile(t, root, releaseFile, "r")
		writeFile(t, root, hotfixFile, "h")
		got, err := readRulesetSources(root, specs)
		require.NoError(t, err)
		assert.Equal(t, [][]byte{[]byte("r"), []byte("h")}, got)
	})

	t.Run("無いファイルだけを名指して失敗する", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeFile(t, root, releaseFile, "r")
		_, err := readRulesetSources(root, specs)
		require.ErrorIs(t, err, errMissingRuleset)
		assert.ErrorContains(t, err, hotfixFile+": ")
		assert.NotContains(t, err.Error(), releaseFile)
	})

	t.Run("読めないファイルは、無いとは扱わずに失敗する", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(root, releaseFile), 0o750))
		_, err := readRulesetSources(root, specs)
		require.ErrorIs(t, err, syscall.EISDIR)
		require.NotErrorIs(t, err, errMissingRuleset)
		assert.ErrorContains(t, err, releaseFile+" の読み取り")
	})
}

func Test_readChecks(t *testing.T) {
	t.Parallel()

	t.Run("checks.json を checksdecl で読む", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeFile(t, root, checksdecl.File, checksFixture)
		got, err := readChecks(root)
		require.NoError(t, err)
		assert.Equal(t, []string{"lint", pathsCheck, "plan-x"}, got.Names())
	})

	t.Run("無ければ失敗する", func(t *testing.T) {
		t.Parallel()
		_, err := readChecks(t.TempDir())
		require.ErrorIs(t, err, os.ErrNotExist)
	})

	t.Run("解釈できなければ失敗する", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeFile(t, root, checksdecl.File, `x`)
		_, err := readChecks(root)
		require.ErrorIs(t, err, checksdecl.ErrDecl)
	})
}

func Test_renderRuleset(t *testing.T) {
	t.Parallel()

	t.Run("対象と required の一覧だけを組み直し、ほかのバイトを変えない", func(t *testing.T) {
		t.Parallel()
		src := rulesetFixture("main", "refs/heads/old", false, "other")
		got, err := renderRuleset(mainSpec, []byte(src))
		require.NoError(t, err)
		assert.Equal(t, rulesetDecl{spec: mainSpec, current: []byte(src), rendered: []byte(mainFixture)}, got)
	})

	t.Run("必須でないルールも、手で書いた形のまま残す", func(t *testing.T) {
		t.Parallel()
		extra := func(src string) string {
			return mustReplace(t, src, `{"type": "deletion"},`, `{"type": "code_quality", "parameters": {"severity":"errors",  "x": [1,2]}}, {"type": "deletion"},`)
		}
		got, err := renderRuleset(mainSpec, []byte(extra(rulesetFixture("main", "refs/heads/old", false, "other"))))
		require.NoError(t, err)
		assert.Equal(t, extra(mainFixture), string(got.rendered))
	})

	t.Run("required の一覧が空でも、1行の配列でも組み直す", func(t *testing.T) {
		t.Parallel()
		for _, list := range []string{`[]`, `[{"context": "ci-gate"}]`} {
			i, j := strings.Index(releaseFixture, `"required_status_checks": [`), strings.Index(releaseFixture, "\n        ]\n")
			src := releaseFixture[:i] + `"required_status_checks": ` + list + releaseFixture[j+len("\n        ]"):]
			got, err := renderRuleset(releaseSpec, []byte(src))
			require.NoError(t, err)
			assert.Equal(t, releaseFixture, string(got.rendered))
		}
	})

	t.Run("ADR-0603 を満たさなければ失敗する", func(t *testing.T) {
		t.Parallel()
		_, err := renderRuleset(hotfixSpec, []byte(releaseFixture))
		require.ErrorIs(t, err, errRulesetPolicy)
	})

	for name, from := range map[string]string{"include": `"include"`, "required の一覧": `"required_status_checks": [`} {
		t.Run(name+"の区間を定められなければ失敗する", func(t *testing.T) {
			t.Parallel()
			src := strings.Replace(hotfixFixture, from, strings.Replace(from, `"`, `"x_`, 1), 1)
			require.NotEqual(t, hotfixFixture, src)
			_, err := renderRuleset(hotfixSpec, []byte(src))
			require.ErrorIs(t, err, errRegion)
		})
	}
}

func Test_rulesetSpecs(t *testing.T) {
	t.Parallel()

	checks, err := checksdecl.Parse([]byte(checksFixture))
	require.NoError(t, err)

	t.Run("線の役割、デプロイブランチの宣言の順に、対象と required を組む", func(t *testing.T) {
		t.Parallel()
		got, err := rulesetSpecs(lineBranches(branchdecl.DeployBranch{Branch: "main", Env: "x"}, branchdecl.DeployBranch{Branch: "b", Env: "y"}), checks)
		require.NoError(t, err)
		assert.Equal(t, []rulesetSpec{
			releaseSpec, hotfixSpec, mainSpec,
			{path: rulesetFile("b"), name: "b", role: roleDeploy, include: "refs/heads/b", contexts: []string{"deploy-source-check-y", contextLineGate}},
		}, got)
	})

	t.Run("線の対象は、役割の名前でなく宣言の接頭辞から組む", func(t *testing.T) {
		t.Parallel()
		b := lineBranches(branchdecl.DeployBranch{Branch: "main", Env: "x"})
		b.Lines.Release = "rel/"
		got, err := rulesetSpecs(b, checks)
		require.NoError(t, err)
		assert.Equal(t, "release", got[0].name)
		assert.Equal(t, "refs/heads/rel/**/*", got[0].include)
	})

	for _, role := range branchdecl.Roles() {
		t.Run("デプロイブランチの名前が線の役割 "+role+" と同じなら失敗する", func(t *testing.T) {
			t.Parallel()
			_, err := rulesetSpecs(lineBranches(branchdecl.DeployBranch{Branch: role, Env: "x"}), checks)
			require.ErrorIs(t, err, errRulesetSpec)
			assert.ErrorContains(t, err, `"`+role+`" が線の役割と同じ名前`)
		})
	}

	t.Run("2つの plan が同じ context を名指せば、ファイルを名指して失敗する", func(t *testing.T) {
		t.Parallel()
		dup, err := checksdecl.Parse([]byte(`{"checks": [
	{"name": "plan-x-a", "workflow": "a.yaml", "paths": [], "scope": "tree", "required": true, "plan_env": "x", "contexts": ["c1"]},
	{"name": "plan-x-b", "workflow": "b.yaml", "paths": [], "scope": "tree", "required": true, "plan_env": "x", "contexts": ["c1"]}
]}`))
		require.NoError(t, err)
		_, err = rulesetSpecs(lineBranches(branchdecl.DeployBranch{Branch: "main", Env: "x"}), dup)
		require.ErrorIs(t, err, errRulesetSpec)
		assert.ErrorContains(t, err, mainFile)
	})
}

func Test_checkPlanEnvs(t *testing.T) {
	t.Parallel()

	checks, err := checksdecl.Parse([]byte(checksFixture))
	require.NoError(t, err)

	t.Run("plan_env がどれもデプロイブランチの env なら通る", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, checkPlanEnvs(lineBranches(branchdecl.DeployBranch{Branch: "main", Env: "x"}), checks))
	})

	t.Run("plan_env の env にデプロイブランチが無ければ失敗する", func(t *testing.T) {
		t.Parallel()
		err := checkPlanEnvs(lineBranches(branchdecl.DeployBranch{Branch: "b", Env: "y"}), checks)
		require.ErrorIs(t, err, errRulesetSpec)
		assert.ErrorContains(t, err, `plan-x の plan_env "x"`)
	})
}

func Test_deployContexts(t *testing.T) {
	t.Parallel()

	checks, err := checksdecl.Parse([]byte(`{"checks": [
	{"name": "plan-x-a", "workflow": "a.yaml", "paths": [], "scope": "tree", "required": true, "plan_env": "x", "contexts": ["a1", "a2"]},
	{"name": "plan-y", "workflow": "y.yaml", "paths": [], "scope": "tree", "required": true, "plan_env": "y", "contexts": ["y1"]},
	{"name": "plan-x-b", "workflow": "b.yaml", "paths": [], "scope": "tree", "required": true, "plan_env": "x", "contexts": ["b1"]}
]}`))
	require.NoError(t, err)

	t.Run("その宛先の決定31 の検査、その env の plan を宣言の順、線の検証の順に並べる", func(t *testing.T) {
		t.Parallel()
		got, err := deployContexts("x", checks)
		require.NoError(t, err)
		assert.Equal(t, []string{"deploy-source-check-x", "a1", "a2", "b1", contextLineGate}, got)
	})

	// 昇格は同じ head の commit をすべての宛先へ並べて運ぶ。宛先 x の出所の検査が木の不一致で落ちても、宛先 y の成功は
	// 別の名前で報告されるので、x の required を満たさない。
	t.Run("宛先の出所の検査の context は、ほかの宛先の required に現れない", func(t *testing.T) {
		t.Parallel()
		x, err := deployContexts("x", checks)
		require.NoError(t, err)
		y, err := deployContexts("y", checks)
		require.NoError(t, err)
		assert.Contains(t, x, "deploy-source-check-x")
		assert.NotContains(t, x, "deploy-source-check-y")
		assert.NotContains(t, x, contextDeploySource, "宛先を区別しない共通の名前を required にしない")
		assert.Contains(t, y, "deploy-source-check-y")
		assert.NotContains(t, y, "deploy-source-check-x")
	})

	t.Run("plan の無い env は決定31 の検査と線の検証だけ", func(t *testing.T) {
		t.Parallel()
		got, err := deployContexts("z", checks)
		require.NoError(t, err)
		assert.Equal(t, []string{"deploy-source-check-z", contextLineGate}, got)
	})

	plan := func(name, env string, contexts ...string) string {
		return `{"name": "` + name + `", "workflow": "` + name + `.yaml", "paths": [], "scope": "tree", "required": true, "plan_env": "` + env + `", "contexts": ["` + strings.Join(contexts, `", "`) + `"]}`
	}
	for name, c := range map[string]struct {
		checks []string
		want   string
	}{
		"plan の context が出所の検査の接頭辞と同じ名前":         {[]string{plan("plan-x", "x", contextDeploySource)}, `"deploy-source-check" は、デプロイブランチの ruleset が別に required とする名前か、出所の検査の名前（deploy-source-check で始まる）です`},
		"plan の context が線の検証と同じ名前":              {[]string{plan("plan-x", "x", "a1", contextLineGate)}, "別に required とする名前か、出所の検査の名前"},
		"plan の context が宛先の出所の検査と同じ名前":          {[]string{plan("plan-x", "x", "deploy-source-check-x")}, "別に required とする名前か、出所の検査の名前"},
		"別の env の plan の context が宛先の出所の検査と同じ名前": {[]string{plan("plan-x", "x", "a1"), plan("plan-y", "y", "deploy-source-check-x")}, "plan-y の context"},
		"同じ env の2つの plan が同じ context":           {[]string{plan("plan-x-a", "x", "a1"), plan("plan-x-b", "x", "b1", "a1")}, "plan-x-a と plan-x-b が同じ context \"a1\""},
		"別の env の2つの plan が同じ context":           {[]string{plan("plan-x", "x", "a1"), plan("plan-y", "y", "a1")}, "plan-x と plan-y が同じ context \"a1\""},
		"別の env の plan の context が決定31 の検査と同じ名前": {[]string{plan("plan-x", "x", "a1"), plan("plan-y", "y", contextDeploySource)}, "plan-y の context"},
		"別の env の plan の context が線の検証と同じ名前":     {[]string{plan("plan-x", "x", "a1"), plan("plan-y", "y", contextLineGate)}, "plan-y の context"},
	} {
		t.Run(name+"なら失敗する", func(t *testing.T) {
			t.Parallel()
			d, err := checksdecl.Parse([]byte(`{"checks": [` + strings.Join(c.checks, ", ") + `]}`))
			require.NoError(t, err)
			_, err = deployContexts("x", d)
			require.ErrorIs(t, err, errRulesetSpec)
			assert.ErrorContains(t, err, c.want)
		})
	}
}

func Test_statusChecks(t *testing.T) {
	t.Parallel()

	t.Run("与えた順に、どれも GitHub Actions の報告に限る", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []statusCheck{{Context: "b", IntegrationID: 15368}, {Context: "a", IntegrationID: 15368}}, statusChecks([]string{"b", "a"}))
	})
}

func Test_checkStaleRulesets(t *testing.T) {
	t.Parallel()

	specs := []rulesetSpec{releaseSpec, hotfixSpec, mainSpec}

	t.Run("宣言のファイルだけなら通り、.json でないファイルは見ない", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		for _, p := range []string{releaseFile, hotfixFile, rulesetsDir + "/README.md"} {
			writeFile(t, root, p, "{}")
		}
		require.NoError(t, checkStaleRulesets(root, specs))
	})

	t.Run("宣言に無い .json を名指して失敗する", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeFile(t, root, releaseFile, "{}")
		writeFile(t, root, rulesetsDir+"/old.json", "{}")
		writeFile(t, root, rulesetsDir+"/other.json", "{}")
		err := checkStaleRulesets(root, specs)
		require.ErrorIs(t, err, errStaleRuleset)
		assert.ErrorContains(t, err, rulesetsDir+"/old.json, "+rulesetsDir+"/other.json")
	})

	t.Run("rulesets/ が無ければ失敗する", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, checkStaleRulesets(t.TempDir(), specs), os.ErrNotExist)
	})
}

func Test_checkCoverage(t *testing.T) {
	t.Parallel()

	protected := []string{"refs/heads/main", "refs/heads/release/**/*", "refs/heads/hotfix/**/*"}
	decl := func(spec rulesetSpec, src string) rulesetDecl { return rulesetDecl{spec: spec, rendered: []byte(src)} }
	all := []rulesetDecl{decl(releaseSpec, releaseFixture), decl(hotfixSpec, hotfixFixture), decl(mainSpec, mainFixture)}

	t.Run("対象を合わせると、順を問わず保護対象の全集合になれば通る", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, checkCoverage(all, protected))
	})

	for name, c := range map[string]struct {
		decls     []rulesetDecl
		protected []string
	}{
		"ruleset の無い保護対象があれば":       {all[:2], protected},
		"保護対象でない対象を持つ ruleset があれば": {all, protected[:2]},
		"ruleset が0件なら":             {nil, protected},
	} {
		t.Run(name+"失敗する", func(t *testing.T) {
			t.Parallel()
			err := checkCoverage(c.decls, c.protected)
			require.ErrorIs(t, err, errRulesetPolicy)
			assert.ErrorContains(t, err, "保護対象の全集合")
		})
	}

	t.Run("2つの ruleset が同じ対象を持てば、両方を名指して失敗する", func(t *testing.T) {
		t.Parallel()
		err := checkCoverage([]rulesetDecl{all[0], decl(hotfixSpec, releaseFixture), all[2]}, protected)
		require.ErrorIs(t, err, errRulesetPolicy)
		assert.ErrorContains(t, err, releaseFile+" と "+hotfixFile+" が同じ対象 refs/heads/release/**/*")
	})

	t.Run("組み直した内容を読めなければ失敗する", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, checkCoverage([]rulesetDecl{decl(releaseSpec, `x`)}, protected), errRegion)
	})
}

func Test_decodeInclude(t *testing.T) {
	t.Parallel()

	t.Run("conditions.ref_name.include を返す", func(t *testing.T) {
		t.Parallel()
		got, err := decodeInclude([]byte(hotfixFixture))
		require.NoError(t, err)
		assert.Equal(t, []string{"refs/heads/hotfix/**/*"}, got)
	})

	t.Run("JSON でなければ失敗する", func(t *testing.T) {
		t.Parallel()
		_, err := decodeInclude([]byte(`x`))
		require.ErrorIs(t, err, errRegion)
	})
}

func Test_decodeStatusChecks(t *testing.T) {
	t.Parallel()

	t.Run("required_status_checks のルールの一覧だけを返す", func(t *testing.T) {
		t.Parallel()
		got, err := decodeStatusChecks([]byte(`{"rules": [
			{"type": "other", "parameters": {"required_status_checks": [{"context": "x"}]}},
			{"type": "required_status_checks", "parameters": {"required_status_checks": [{"context": "a", "integration_id": 1}, {"context": "b"}]}}]}`))
		require.NoError(t, err)
		assert.Equal(t, []statusCheck{{Context: "a", IntegrationID: 1}, {Context: "b"}}, got)
	})

	t.Run("JSON でなければ失敗する", func(t *testing.T) {
		t.Parallel()
		_, err := decodeStatusChecks([]byte(`x`))
		require.ErrorIs(t, err, errRegion)
	})
}

func Test_sortedCopy(t *testing.T) {
	t.Parallel()

	t.Run("並べ替えた写しを返し、元を変えない", func(t *testing.T) {
		t.Parallel()
		in := []string{"b", "a"}
		assert.Equal(t, []string{"a", "b"}, sortedCopy(in))
		assert.Equal(t, []string{"b", "a"}, in)
	})
}

func Test_deploySourceContext(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "deploy-source-check-prd", deploySourceContext("prd"))
	assert.Equal(t, "deploy-source-check-log-archive", deploySourceContext("log-archive"))
}
