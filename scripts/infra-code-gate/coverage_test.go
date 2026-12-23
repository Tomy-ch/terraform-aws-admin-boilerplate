package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/checksdecl"
)

// gateDecl は、検出の検査の paths を paths とする検査の宣言です。
func gateDecl(paths ...string) checksdecl.Decl {
	yes := true
	return checksdecl.Decl{Checks: []checksdecl.Check{
		{Name: "terraform-gates", Workflow: "terraform-gates.yaml", Paths: []string{"usecases/**"}, Scope: checksdecl.ScopeTree, Required: &yes},
		{Name: gateCheck, Workflow: "infra-code-gate.yaml", Paths: paths, Scope: checksdecl.ScopeTree, Required: &yes},
	}}
}

func inputNames(in []checksdecl.Input) []string {
	out := make([]string, 0, len(in))
	for _, i := range in {
		out = append(out, i.Name)
	}
	return out
}

func Test_trackedInputs(t *testing.T) {
	t.Parallel()

	got := trackedInputs()
	require.Len(t, got, len(countedSuffixes)+1)
	for i, s := range countedSuffixes {
		t.Run("構成ファイル *"+s+" はどこに置いた、どの名前のものも入力にする", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, checksdecl.Input{Name: "追跡している *" + s, Kind: checksdecl.InputAnywhere, Target: s}, got[i])
		})
	}
	t.Run(".terraform はどこに置いたものの下も入力にする", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, checksdecl.Input{Name: "追跡している .terraform/ の下", Kind: checksdecl.InputAnywhereTree, Target: ".terraform"}, got[len(got)-1])
	})
}

func Test_declInputs(t *testing.T) {
	t.Parallel()

	load := func(t *testing.T, repo string) (*declaration, *makeDefs) {
		t.Helper()
		d, err := readDeclaration(filepath.Join(repo, testDeclPath))
		require.NoError(t, err)
		defs, err := readMakeDefs(repo)
		require.NoError(t, err)
		return d, defs
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		repo := buildRepo(t)
		d, defs := load(t, repo)
		got, err := declInputs(repo, d, defs, []string{"scripts/lib/a/"}, testDeclPath)
		require.NoError(t, err)
		names := inputNames(got)

		t.Run("code owner の対象をすべて入力にする（対象を足せば入力にも足される）", func(t *testing.T) {
			t.Parallel()
			for _, target := range codeownerTargets {
				assert.Contains(t, names, target)
			}
		})
		t.Run("導いた対象・渡したファイル・読み込んだ make の定義・道具を入れる宣言・workflow のディレクトリを入力にする", func(t *testing.T) {
			t.Parallel()
			for _, want := range slices.Concat([]string{"scripts/lib/a/", testDeclPath, ".github/workflows/"}, defs.files, runInputs) {
				assert.Contains(t, names, want)
			}
		})
		t.Run("本リポジトリ所有の項目のソースの所在と ADR の置き場所をディレクトリとして入力にする", func(t *testing.T) {
			t.Parallel()
			assert.Contains(t, names, "usecases/x/internal/fn/src/")
			assert.Contains(t, names, "usecases/x/docs/adr/")
		})
		t.Run("起動の定義の変数が持つディレクトリを入力にする", func(t *testing.T) {
			t.Parallel()
			for _, want := range []string{"usecases/", "modules/", "env/", "conftest/hcl/lib/", "conftest/hcl/infra_code/", "conftest/hcl/lib/fixtures/"} {
				assert.Contains(t, names, want)
			}
		})
		t.Run("count が追跡の全体から読むものを入力にする", func(t *testing.T) {
			t.Parallel()
			for _, in := range trackedInputs() {
				assert.Contains(t, got, in)
			}
		})
	})

	t.Run("ソースの所在がファイルなら、ファイルとして入力にする", func(t *testing.T) {
		t.Parallel()
		repo := buildRepo(t)
		d, defs := load(t, repo)
		d.Allowlist[0].Source = "usecases/x/internal/fn/src/handler.py"
		got, err := declInputs(repo, d, defs, nil)
		require.NoError(t, err)
		assert.Contains(t, got, checksdecl.PathInput("usecases/x/internal/fn/src/handler.py"))
	})

	t.Run("外部所有の項目と実在しないソースの所在は入力にしない", func(t *testing.T) {
		t.Parallel()
		repo := buildRepo(t)
		d, defs := load(t, repo)
		d.Allowlist = []item{
			{Owner: "external", Source: "usecases/x/internal/fn/src"},
			{Owner: "repository", Source: "usecases/x/missing", ADR: "no-scope"},
		}
		got, err := declInputs(repo, d, defs, nil)
		require.NoError(t, err)
		names := inputNames(got)
		assert.NotContains(t, names, "usecases/x/internal/fn/src/")
		assert.NotContains(t, names, "usecases/x/missing")
		assert.NotContains(t, names, "usecases/x/missing/")
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, gate := range map[string]string{
			"変数が無い":                  strings.Replace(makeFixtures[".makefiles/gate.mk"], "IC_FIXTURES ?= conftest/hcl/lib/fixtures\n", "", 1),
			"変数が変数を参照する":             strings.Replace(makeFixtures[".makefiles/gate.mk"], "IC_ROOTS = usecases modules env", "IC_ROOTS = $(TF_ROOTS)", 1),
			"変数の値が空":                 strings.Replace(makeFixtures[".makefiles/gate.mk"], "IC_POLICY = conftest/hcl/lib conftest/hcl/infra_code", "IC_POLICY =", 1),
			"基点の変数が無い":               strings.Replace(makeFixtures[".makefiles/gate.mk"], "IC_BASE ?= .\n", "", 1),
			"基点が . でない":              strings.Replace(makeFixtures[".makefiles/gate.mk"], "IC_BASE ?= .", "IC_BASE ?= tmp/base", 1),
			"基点を target ごとに上書きする":    makeFixtures[".makefiles/gate.mk"] + "infra-code-verify: IC_BASE = alternate\n",
			"root を target ごとに上書きする": makeFixtures[".makefiles/gate.mk"] + "infra-code-gate: override IC_ROOTS = other\n",
		} {
			t.Run("検出が読む場所の"+name+"ならエラー", func(t *testing.T) {
				t.Parallel()
				repo := buildRepo(t)
				writeFile(t, filepath.Join(repo, ".makefiles/gate.mk"), gate)
				d, defs := load(t, repo)
				_, err := declInputs(repo, d, defs, nil)
				require.ErrorIs(t, err, errMakeDefs)
			})
		}
	})
}

func Test_coverageFindings(t *testing.T) {
	t.Parallel()

	inputs := []checksdecl.Input{
		checksdecl.PathInput("Makefile"),
		checksdecl.PathInput("conftest/hcl/"),
		{Name: "追跡している *.tf", Kind: checksdecl.InputAnywhere, Target: ".tf"},
		{Name: "追跡している .terraform/ の下", Kind: checksdecl.InputAnywhereTree, Target: ".terraform"},
	}
	covering := []string{"Makefile", "conftest/hcl/**", "**/*.tf*", "**/.terraform*/**"}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("paths がすべての入力の見本に当たれば違反なし", func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, coverageFindings(checksdecl.File, gateDecl(covering...), inputs))
		})

		t.Run("paths が空なら常に走るので違反なし", func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, coverageFindings(checksdecl.File, gateDecl(), inputs))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, c := range map[string]struct {
			paths []string
			want  string
		}{
			"ファイルの入力に当たらない":             {[]string{"conftest/hcl/**", "**/*.tf*", "**/.terraform*/**"}, "検出が読む Makefile の変化"},
			"ディレクトリの下の深い階層に当たらない":       {[]string{"Makefile", "conftest/hcl/*", "conftest/hcl/*/*", "**/*.tf*", "**/.terraform*/**"}, "検出が読む conftest/hcl/ の変化"},
			"どこに足した構成ファイルにも当たらない":       {[]string{"Makefile", "conftest/hcl/**", "usecases/**", "**/.terraform*/**"}, "検出が読む 追跡している *.tf の変化"},
			"下の階層の .terraform の下に当たらない": {[]string{"Makefile", "conftest/hcl/**", "**/*.tf*", ".terraform/**"}, "検出が読む 追跡している .terraform/ の下 の変化"},
		} {
			t.Run(name+"なら違反", func(t *testing.T) {
				t.Parallel()
				got := coverageFindings(checksdecl.File, gateDecl(c.paths...), inputs)
				require.Len(t, got, 1)
				assert.Equal(t, checksdecl.File, got[0].File)
				assert.Contains(t, got[0].Message, c.want)
			})
		}

		t.Run("同じ入力は1度だけ報告する", func(t *testing.T) {
			t.Parallel()
			got := coverageFindings(checksdecl.File, gateDecl("conftest/hcl/**"), []checksdecl.Input{checksdecl.PathInput("Makefile"), checksdecl.PathInput("Makefile")})
			require.Len(t, got, 1)
		})

		t.Run("検査の宣言に検出の検査が無ければ違反", func(t *testing.T) {
			t.Parallel()
			d := gateDecl(covering...)
			d.Checks = d.Checks[:1]
			got := coverageFindings(checksdecl.File, d, inputs)
			require.Len(t, got, 1)
			assert.Contains(t, got[0].Message, "検査 infra-code-gate がありません")
		})
	})
}
