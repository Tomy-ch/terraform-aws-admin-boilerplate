package releaserecord

import (
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"scripts/lib/releasecheckdecl"
)

func file(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s)} }

// treeFS は、finops を env/admin と env/prd/identity が呼ぶ木を返す。
func treeFS() fstest.MapFS {
	return fstest.MapFS{
		"usecases/finops/main.tf":                      file(""),
		"usecases/finops/tests/unit.tftest.hcl":        file(""),
		"usecases/finops/tests/fixture/main.tf":        file(""),
		"usecases/finops/.terraform/modules/x/main.tf": file(""),
		"usecases/finops/reference/main.tf":            file(""),
		"usecases/finops/reference/policy.tftest.hcl":  file(""),
		"usecases/finops/internal/budget/variables.tf": file(""),
		"usecases/finops/docs/README.md":               file(""),
		"env/admin/main.tf":                            file(`module "finops" { source = "../../usecases/finops" }`),
		"env/admin/tests/imports.tftest.hcl":           file(""),
		"env/prd/identity/main.tf":                     file(`module "finops" { source = "../../../usecases/finops" }`),
		"usecases/other/main.tf":                       file(""),
		".github/workflows/scheduled-verify.yaml":      file("jobs:\n  call-checkov:\n    uses: ./.github/workflows/checkov.yaml\n"),
		".github/workflows/checkov.yaml":               file("jobs:\n  checkov:\n    runs-on: x\n  extra:\n    name: named\n"),
	}
}

var finopsDecl = releasecheckdecl.Decl{
	CommonChecks: []string{"checkov"},
	Usecases:     map[string]releasecheckdecl.Usecase{"finops": {Packages: []string{"plan.finops"}}},
}

func TestReadTargets(t *testing.T) {
	t.Parallel()

	t.Run("usecase の Terraform のディレクトリと、test を持つものと、呼ぶ root を数える", func(t *testing.T) {
		t.Parallel()
		got, err := ReadTargets(treeFS(), finopsDecl)
		require.NoError(t, err)
		assert.Equal(t, Targets{
			Dirs:      map[string][]string{"finops": {"usecases/finops", "usecases/finops/internal/budget", "usecases/finops/reference"}},
			TestDirs:  map[string][]string{"finops": {"usecases/finops", "usecases/finops/reference"}},
			Roots:     map[string][]string{"finops": {"env/admin", "env/prd/identity"}},
			RootTests: map[string]bool{"env/admin": true, "env/prd/identity": false},
			CheckJobs: map[string][]string{"checkov": {"checkov", "named"}},
		}, got)
	})

	t.Run("宣言の usecase のディレクトリが無ければ ErrTargets", func(t *testing.T) {
		t.Parallel()
		d := releasecheckdecl.Decl{CommonChecks: []string{"checkov"}, Usecases: map[string]releasecheckdecl.Usecase{"gone": {Packages: []string{"plan.x"}}}}
		_, err := ReadTargets(treeFS(), d)
		require.ErrorIs(t, err, ErrTargets)
	})

	t.Run("usecase の下に .tf が1つも無ければ ErrTargets", func(t *testing.T) {
		t.Parallel()
		fsys := treeFS()
		fsys["usecases/empty/README.md"] = file("")
		d := releasecheckdecl.Decl{CommonChecks: []string{"checkov"}, Usecases: map[string]releasecheckdecl.Usecase{"empty": {Packages: []string{"plan.x"}}}}
		_, err := ReadTargets(fsys, d)
		require.ErrorIs(t, err, ErrTargets)
	})

	t.Run("env に usecase の呼び出しが1つも無ければ ErrNoCalls", func(t *testing.T) {
		t.Parallel()
		fsys := fstest.MapFS{"usecases/finops/main.tf": file(""), "env/admin/main.tf": file("")}
		_, err := ReadTargets(fsys, finopsDecl)
		require.ErrorIs(t, err, releasecheckdecl.ErrNoCalls)
	})
}

func Test_terraformDirs(t *testing.T) {
	t.Parallel()

	t.Run("tests と .terraform の下を数えない", func(t *testing.T) {
		t.Parallel()
		got, err := terraformDirs(treeFS(), "usecases/finops")
		require.NoError(t, err)
		assert.Equal(t, []string{"usecases/finops", "usecases/finops/internal/budget", "usecases/finops/reference"}, got)
	})

	t.Run("根が無ければ ErrTargets", func(t *testing.T) {
		t.Parallel()
		_, err := terraformDirs(treeFS(), "usecases/none")
		require.ErrorIs(t, err, ErrTargets)
	})
}

func Test_hasTests(t *testing.T) {
	t.Parallel()

	cases := map[string]bool{
		"usecases/finops":                 true,
		"usecases/finops/reference":       true,
		"usecases/finops/internal/budget": false,
		"env/prd/identity":                false,
		"no/such/dir":                     false,
	}
	for dir, want := range cases {
		t.Run(dir+" を見る", func(t *testing.T) {
			t.Parallel()
			got, err := hasTests(treeFS(), dir)
			require.NoError(t, err)
			assert.Equal(t, want, got)
		})
	}

	t.Run("tests がディレクトリでなければ ErrTargets", func(t *testing.T) {
		t.Parallel()
		fsys := fstest.MapFS{"d/tests": file("")}
		_, err := hasTests(fsys, "d")
		require.ErrorIs(t, err, ErrTargets)
	})
}

func Test_readJobs(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"job が無い":     "on: push\n",
		"YAML でない":    "jobs: [\n",
		"job が重なっている": "jobs:\n  a:\n    name: x\n  a:\n    name: y\n",
	}
	for name, body := range cases {
		t.Run(name+"なら ErrTargets", func(t *testing.T) {
			t.Parallel()
			_, err := readJobs(fstest.MapFS{"w.yaml": file(body)}, "w.yaml")
			require.ErrorIs(t, err, ErrTargets)
		})
	}

	t.Run("無ければ ErrTargets", func(t *testing.T) {
		t.Parallel()
		_, err := readJobs(fstest.MapFS{}, "w.yaml")
		require.ErrorIs(t, err, ErrTargets)
	})
}

func Test_checkJobs(t *testing.T) {
	t.Parallel()

	t.Run("呼ばれる workflow の job の名前か id を辞書順に返す", func(t *testing.T) {
		t.Parallel()
		got, err := checkJobs(treeFS(), []string{"checkov"})
		require.NoError(t, err)
		assert.Equal(t, map[string][]string{"checkov": {"checkov", "named"}}, got)
	})

	t.Run("matrix の job は展開した名前を返す", func(t *testing.T) {
		t.Parallel()
		fsys := treeFS()
		fsys[".github/workflows/checkov.yaml"] = file("jobs:\n  r:\n    name: r (${{ matrix.shard }}/${{ strategy.job-total }})\n    strategy:\n      fail-fast: false\n      matrix:\n        shard: [1, 2]\n")
		got, err := checkJobs(fsys, []string{"checkov"})
		require.NoError(t, err)
		assert.Equal(t, map[string][]string{"checkov": {"r (1/2)", "r (2/2)"}}, got)
	})

	t.Run("2つの job が同じ名前になれば ErrTargets", func(t *testing.T) {
		t.Parallel()
		fsys := treeFS()
		fsys[".github/workflows/checkov.yaml"] = file("jobs:\n  r:\n    name: r (${{ matrix.shard }}/${{ strategy.job-total }})\n    strategy:\n      matrix:\n        shard: [1, 2]\n  other:\n    name: r (1/2)\n")
		_, err := checkJobs(fsys, []string{"checkov"})
		require.ErrorIs(t, err, ErrTargets)
	})

	t.Run("検査を呼ぶ job が無ければ ErrTargets", func(t *testing.T) {
		t.Parallel()
		_, err := checkJobs(treeFS(), []string{"kics"})
		require.ErrorIs(t, err, ErrTargets)
	})

	t.Run("リポジトリの外の workflow を呼べば ErrTargets", func(t *testing.T) {
		t.Parallel()
		fsys := treeFS()
		fsys[VerifyWorkflow] = file("jobs:\n  call-checkov:\n    uses: o/r/.github/workflows/checkov.yaml@main\n")
		_, err := checkJobs(fsys, []string{"checkov"})
		require.ErrorIs(t, err, ErrTargets)
	})

	t.Run("scheduled-verify が無ければ ErrTargets", func(t *testing.T) {
		t.Parallel()
		fsys := treeFS()
		delete(fsys, VerifyWorkflow)
		_, err := checkJobs(fsys, []string{"checkov"})
		require.ErrorIs(t, err, ErrTargets)
	})
}

func Test_jobNames(t *testing.T) {
	t.Parallel()

	node := func(t *testing.T, src string) *yaml.Node {
		t.Helper()
		var doc yaml.Node
		require.NoError(t, yaml.Unmarshal([]byte(src), &doc))
		return doc.Content[0]
	}

	t.Run("matrix が無ければ名前か id を1つ返す", func(t *testing.T) {
		t.Parallel()
		got, err := jobNames("w", "j", "", nil)
		require.NoError(t, err)
		assert.Equal(t, []string{"j"}, got)
		got, err = jobNames("w", "j", "named", nil)
		require.NoError(t, err)
		assert.Equal(t, []string{"named"}, got)
	})

	t.Run("名前の式を展開ごとの値と job の数で置き換える", func(t *testing.T) {
		t.Parallel()
		got, err := jobNames("w", "j", "r (${{ matrix.shard }}/${{strategy.job-total}})", node(t, "shard: [1, 2]\n"))
		require.NoError(t, err)
		assert.Equal(t, []string{"r (1/2)", "r (2/2)"}, got)
	})

	t.Run("名前が無ければ、キーの順の値を括弧に並べる", func(t *testing.T) {
		t.Parallel()
		got, err := jobNames("w", "j", "", node(t, "a: [1, 2]\nb: [x]\n"))
		require.NoError(t, err)
		assert.Equal(t, []string{"j (1, x)", "j (2, x)"}, got)
	})

	bad := map[string]struct{ name, matrix string }{
		"include を持つ": {"", "a: [1]\ninclude:\n  - a: 2\n"},
		"exclude を持つ": {"", "a: [1, 2]\nexclude:\n  - a: 2\n"},
		"式の matrix":   {"", "${{ fromJSON(x) }}\n"},
		"列が式":         {"", "a: ${{ fromJSON(x) }}\n"},
		"列の値が式":       {"", "a: [1, '${{ x }}']\n"},
		"空の列":         {"", "a: []\n"},
		"名前が matrix に無いキーを指す": {"r (${{ matrix.b }})", "a: [1]\n"},
		"名前に置き換えられない式がある":     {"r (${{ github.ref }})", "a: [1]\n"},
		"展開すると名前が重なる":         {"r", "a: [1, 2]\n"},
		"列の値が小数":              {"", "a: [1.0, 2.0]\n"},
		"列の値が真偽値":             {"", "a: [true, false]\n"},
	}
	for name, c := range bad {
		t.Run(name+"なら ErrTargets", func(t *testing.T) {
			t.Parallel()
			_, err := jobNames("w", "j", c.name, node(t, c.matrix))
			require.ErrorIs(t, err, ErrTargets)
		})
	}

	t.Run("matrix が無いのに名前に式があれば ErrTargets", func(t *testing.T) {
		t.Parallel()
		_, err := jobNames("w", "j", "r (${{ matrix.a }})", nil)
		require.ErrorIs(t, err, ErrTargets)
	})
}

// matrixNode は、src の YAML の最上位の node を返す。
func matrixNode(t *testing.T, src string) *yaml.Node {
	t.Helper()
	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(src), &doc))
	return doc.Content[0]
}

func Test_plainJobName(t *testing.T) {
	t.Parallel()

	t.Run("名前が無ければ id を返す", func(t *testing.T) {
		t.Parallel()
		got, err := plainJobName("w", "j", "")
		require.NoError(t, err)
		assert.Equal(t, []string{"j"}, got)
	})

	t.Run("名前が在れば名前を返す", func(t *testing.T) {
		t.Parallel()
		got, err := plainJobName("w", "j", "named")
		require.NoError(t, err)
		assert.Equal(t, []string{"named"}, got)
	})

	t.Run("式を持つ名前は ErrTargets", func(t *testing.T) {
		t.Parallel()
		_, err := plainJobName("w", "j", "x ${{ github.ref }}")
		require.ErrorIs(t, err, ErrTargets)
	})
}

func Test_matrixValues(t *testing.T) {
	t.Parallel()

	t.Run("キーを書かれた順に、値の字面の列とともに返す", func(t *testing.T) {
		t.Parallel()
		keys, values, err := matrixValues("w", "j", matrixNode(t, "os: [linux, mac]\nshard: [1, 2]\n"))
		require.NoError(t, err)
		assert.Equal(t, []string{"os", "shard"}, keys)
		assert.Equal(t, map[string][]string{"os": {"linux", "mac"}, "shard": {"1", "2"}}, values)
	})

	for name, src := range map[string]string{
		"include":    "include: [{a: 1}]\n",
		"exclude":    "a: [1]\nexclude: [{a: 1}]\n",
		"空の列":        "a: []\n",
		"列でない値":      "a: 1\n",
		"小数":         "a: [1.5]\n",
		"真偽値":        "a: [true]\n",
		"式の値":        "a: ['${{ x }}']\n",
		"mapping の値": "a: [{b: 1}]\n",
	} {
		t.Run(name+"は ErrTargets", func(t *testing.T) {
			t.Parallel()
			_, _, err := matrixValues("w", "j", matrixNode(t, src))
			require.ErrorIs(t, err, ErrTargets)
		})
	}
}

func Test_matrixCombos(t *testing.T) {
	t.Parallel()

	t.Run("前のキーほど外側に回して組み合わせる", func(t *testing.T) {
		t.Parallel()
		got := matrixCombos([]string{"a", "b"}, map[string][]string{"a": {"1", "2"}, "b": {"x", "y"}})
		assert.Equal(t, [][]string{{"1", "x"}, {"1", "y"}, {"2", "x"}, {"2", "y"}}, got)
	})

	t.Run("キーが無ければ空の展開を1つ返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, [][]string{{}}, matrixCombos(nil, nil))
	})
}

func Test_expandJobName(t *testing.T) {
	t.Parallel()

	keys := []string{"os", "shard"}
	combo := []string{"linux", "2"}

	t.Run("名前が無ければ id と値を並べる", func(t *testing.T) {
		t.Parallel()
		got, err := expandJobName("w", "j", "", keys, combo, "4")
		require.NoError(t, err)
		assert.Equal(t, "j (linux, 2)", got)
	})

	t.Run("matrix の値と job の数を置き換える", func(t *testing.T) {
		t.Parallel()
		got, err := expandJobName("w", "j", "r ${{ matrix.os }} ${{matrix.shard}}/${{ strategy.job-total }}", keys, combo, "4")
		require.NoError(t, err)
		assert.Equal(t, "r linux 2/4", got)
	})

	t.Run("matrix に無いキーは ErrTargets", func(t *testing.T) {
		t.Parallel()
		_, err := expandJobName("w", "j", "r ${{ matrix.arch }}", keys, combo, "4")
		require.ErrorIs(t, err, ErrTargets)
		assert.Contains(t, err.Error(), "w の j の名前が matrix に無いキー arch を指します")
	})

	t.Run("置き換えられない式は ErrTargets", func(t *testing.T) {
		t.Parallel()
		_, err := expandJobName("w", "j", "r ${{ github.ref }}", keys, combo, "4")
		require.ErrorIs(t, err, ErrTargets)
	})
}

func Test_calledWorkflow(t *testing.T) {
	t.Parallel()

	verify := func(t *testing.T, src string) workflowJobs {
		t.Helper()
		var w workflowJobs
		require.NoError(t, yaml.Unmarshal([]byte(src), &w))
		return w
	}

	t.Run("call-<検査> が呼ぶリポジトリの中の workflow の位置を返す", func(t *testing.T) {
		t.Parallel()
		got, err := calledWorkflow(verify(t, "jobs:\n  call-checkov:\n    uses: ./.github/workflows/checkov.yaml\n"), "checkov")
		require.NoError(t, err)
		assert.Equal(t, ".github/workflows/checkov.yaml", got)
	})

	t.Run("呼び出しの job が無ければ ErrTargets", func(t *testing.T) {
		t.Parallel()
		_, err := calledWorkflow(verify(t, "jobs:\n  call-checkov:\n    uses: ./.github/workflows/checkov.yaml\n"), "kics")
		require.ErrorIs(t, err, ErrTargets)
	})

	for name, uses := range map[string]string{
		"リポジトリの外の workflow": "o/r/.github/workflows/checkov.yaml@main",
		"workflows の外のファイル": "./scripts/checkov.yaml",
	} {
		t.Run(name+"は ErrTargets", func(t *testing.T) {
			t.Parallel()
			_, err := calledWorkflow(verify(t, "jobs:\n  call-checkov:\n    uses: "+uses+"\n"), "checkov")
			require.ErrorIs(t, err, ErrTargets)
		})
	}
}

func Test_workflowJobNames(t *testing.T) {
	t.Parallel()

	t.Run("job の名前を辞書順で返す", func(t *testing.T) {
		t.Parallel()
		got, err := workflowJobNames(treeFS(), ".github/workflows/checkov.yaml")
		require.NoError(t, err)
		assert.Equal(t, []string{"checkov", "named"}, got)
	})

	t.Run("matrix の job を展開する", func(t *testing.T) {
		t.Parallel()
		fsys := treeFS()
		fsys[".github/workflows/checkov.yaml"] = file("jobs:\n  r:\n    strategy:\n      matrix:\n        shard: [2, 1]\n")
		got, err := workflowJobNames(fsys, ".github/workflows/checkov.yaml")
		require.NoError(t, err)
		assert.Equal(t, []string{"r (1)", "r (2)"}, got)
	})

	t.Run("2つの job が同じ名前になれば ErrTargets", func(t *testing.T) {
		t.Parallel()
		fsys := treeFS()
		fsys[".github/workflows/checkov.yaml"] = file("jobs:\n  a:\n    name: x\n  b:\n    name: x\n")
		_, err := workflowJobNames(fsys, ".github/workflows/checkov.yaml")
		require.ErrorIs(t, err, ErrTargets)
	})

	t.Run("名前を決められなければ ErrTargets", func(t *testing.T) {
		t.Parallel()
		fsys := treeFS()
		fsys[".github/workflows/checkov.yaml"] = file("jobs:\n  a:\n    name: ${{ github.ref }}\n")
		_, err := workflowJobNames(fsys, ".github/workflows/checkov.yaml")
		require.ErrorIs(t, err, ErrTargets)
	})

	t.Run("workflow が無ければ ErrTargets", func(t *testing.T) {
		t.Parallel()
		_, err := workflowJobNames(treeFS(), ".github/workflows/absent.yaml")
		require.ErrorIs(t, err, ErrTargets)
	})
}
