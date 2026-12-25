package main

import (
	"bytes"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/branchdecl"
	"scripts/lib/checksdecl"
	"scripts/lib/checktriggers"
	"scripts/lib/xerrors"
)

const branchesFixture = `{
	"deploy": [
		{ "branch": "admin", "env": "admin", "from": ["release/"] },
		{ "branch": "production", "release_base": true }
	],
	"lines": { "release": "release/", "hotfix": "hotfix/" },
	"line_version": "v<major>.<minor>.<patch>",
	"revert": "revert/"
}`

const repoDecl = `{"checks": [
	{"name": "always", "workflow": "always.yaml", "paths": [], "scope": "change", "required": true},
	{"name": "go", "workflow": "go.yaml", "paths": ["**/*.go"], "scope": "tree", "required": true}
]}`

const addedDecl = `{"checks": [
	{"name": "always", "workflow": "always.yaml", "paths": [], "scope": "change", "required": true},
	{"name": "go", "workflow": "go.yaml", "paths": ["**/*.go"], "scope": "tree", "required": true},
	{"name": "new", "workflow": "new.yaml", "paths": [], "scope": "tree", "required": true}
]}`

// newDeployHead は、同じ変更で env qa のデプロイブランチと、その env の plan の検査を足した Pull Request の木の宣言。
// base（branchesFixture・repoDecl）は qa を知らない。
var newDeployHead = map[string]string{
	branchdecl.File: strings.Replace(branchesFixture, `{ "branch": "production", "release_base": true }`, `{ "branch": "production", "release_base": true },
		{ "branch": "qa", "env": "qa", "from": ["release/"] }`, 1),
	checksdecl.File: `{"checks": [
	{"name": "always", "workflow": "always.yaml", "paths": [], "scope": "change", "required": true},
	{"name": "go", "workflow": "go.yaml", "paths": ["**/*.go"], "scope": "tree", "required": true},
	{"name": "plan-qa", "workflow": "plan-qa.yaml", "paths": ["env/**"], "scope": "tree", "required": true, "plan_env": "qa", "contexts": ["plan-qa-identity"]}
]}`,
	"env/qa/main.tf": "# x\n",
}

// fakeGit は、rev ごとの木と、rng の差分で変わったファイルを持つ偽の git。numstat が nil でなければ、--numstat は
// files の代わりにそれを返す。diff は ci-gate が組み立てる引数列だけを受け付ける。
type fakeGit struct {
	trees   map[string]map[string]string
	rng     string
	files   []string
	numstat []string
	// mb と mbErr の既定動作は fakeGit.mergeBase を参照。
	mb    string
	mbErr error
}

// mergeBase は、mb か mbErr が在ればその組を返し、どちらも無ければ base を返す。
func (f fakeGit) mergeBase(base, _ string) (string, error) {
	if f.mbErr != nil || f.mb != "" {
		return f.mb, f.mbErr
	}
	return base, nil
}

func (f fakeGit) reader() gitReader {
	return gitReader{
		mergeBase: f.mergeBase,
		show: func(rev, path string) ([]byte, error) {
			body, ok := f.trees[rev][path]
			if !ok {
				return nil, xerrors.Wrapf(errGit, "偽の git: %s:%s がありません", rev, path)
			}
			return []byte(body), nil
		},
		diff: func(args ...string) ([]byte, error) {
			var b strings.Builder
			switch {
			case slices.Equal(args, []string{"--no-renames", "--name-only", "-z", f.rng}):
				for _, p := range f.files {
					b.WriteString(p + "\x00")
				}
			case slices.Equal(args, []string{"--no-renames", "--numstat", "-z", f.rng}):
				stat := f.files
				if f.numstat != nil {
					stat = f.numstat
				}
				for _, p := range stat {
					b.WriteString("1\t0\t" + p + "\x00")
				}
			default:
				return nil, xerrors.Wrapf(errGit, "偽の git: diff %s を受け付けません", strings.Join(args, " "))
			}
			return []byte(b.String()), nil
		},
	}
}

// repoOf は、rev base の木に宣言を置き、rev head の木で files を足した偽の git を返す。base...head の差分は files。
func repoOf(declBody string, files map[string]string) fakeGit {
	base := map[string]string{checksdecl.File: declBody, branchdecl.File: branchesFixture, "README.md": "x\n"}
	head := maps.Clone(base)
	maps.Copy(head, files)
	return fakeGit{trees: map[string]map[string]string{"base": base, "head": head}, rng: "base...head", files: slices.Sorted(maps.Keys(files))}
}

// removableDecl は、repoDecl の検査 go に外してよい印を付けた宣言。
var removableDecl = strings.Replace(repoDecl, `"scope": "tree", "required": true}`, `"scope": "tree", "required": true, "removable": "使わない"}`, 1)

var removedGoHead = map[string]string{
	"a/b.go":        "package b\n",
	checksdecl.File: `{"checks": [{"name": "always", "workflow": "always.yaml", "paths": [], "scope": "change", "required": true}]}`,
}

// headRun は、rev head の pull_request の、検査 name の workflow の完了した run を返す。
func headRun(id int64, name, conclusion string) wfRun {
	r := done(id, ".github/workflows/"+name+".yaml", conclusion)
	r.HeadSHA = "head"
	return r
}

func envOf(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	base := []string{"-C", dir, "-c", "user.email=t@example.com", "-c", "user.name=t", "-c", "commit.gpgsign=false"}
	//nolint:gosec // 引数は本ファイル内のリテラルと t.TempDir のパス
	out, err := exec.CommandContext(t.Context(), "git", append(base, args...)...).CombinedOutput()
	require.NoError(t, err, "git %v: %s", args, out)
	return strings.TrimSpace(string(out))
}

func writeFile(t *testing.T, dir, rel, body string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o750))
	require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
}

// commitRepo は、t.TempDir に実物のリポジトリを作り、base の commit に files を置く。dir と base の SHA を返す。
func commitRepo(t *testing.T, files map[string]string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	for rel, body := range files {
		writeFile(t, dir, rel, body)
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "base")
	return dir, gitIn(t, dir, "rev-parse", "HEAD")
}

func Test_run(t *testing.T) {
	t.Parallel()

	prArgs := func(sub string, extra ...string) []string {
		return append([]string{sub, "--decl-rev", "base", "--base", "base", "--head", "head", "--base-ref", "release/v0.2.0"}, extra...)
	}

	pollPR := func(t *testing.T, g fakeGit, extra []string, out *bytes.Buffer, rs ...wfRun) error {
		t.Helper()
		list, _ := listSeq(t, runsQuery{headSHA: "head", event: "pull_request"}, runs(rs...))
		api, _ := fakeAPI(list)
		return runWith(prArgs("poll", extra...), g.reader(), prEnv(t, "head"), out, api, newFakeClock().clock())
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("changes は走るべき検査を GITHUB_OUTPUT へ書く", func(t *testing.T) {
			t.Parallel()
			outFile := filepath.Join(t.TempDir(), "out")
			var out bytes.Buffer
			require.NoError(t, run(prArgs("changes", "--output", outFile), repoOf(repoDecl, map[string]string{"a/b.go": "package b\n"}).reader(), envOf(nil), &out))
			got, err := os.ReadFile(outFile) //nolint:gosec // t.TempDir の下
			require.NoError(t, err)
			assert.Equal(t, "run=[\"always\",\"go\"]\n", string(got))
			assert.Contains(t, out.String(), "変更したファイル 1 件")
		})

		t.Run("changes は PR の木で足した検査を head の宣言で選び、外した検査を run に入れない", func(t *testing.T) {
			t.Parallel()
			outFile := filepath.Join(t.TempDir(), "out")
			var out bytes.Buffer
			g := repoOf(repoDecl, map[string]string{"a/b.go": "package b\n", checksdecl.File: addedDecl})
			require.NoError(t, run(prArgs("changes", "--output", outFile), g.reader(), envOf(nil), &out))
			got, err := os.ReadFile(outFile) //nolint:gosec // t.TempDir の下
			require.NoError(t, err)
			assert.Equal(t, "run=[\"always\",\"go\",\"new\"]\n", string(got))
		})

		t.Run("changes は同じ変更が足したデプロイブランチの env の plan の検査を、Pull Request の木の分岐の宣言で選ぶ", func(t *testing.T) {
			t.Parallel()
			outFile := filepath.Join(t.TempDir(), "out")
			var out bytes.Buffer
			require.NoError(t, run(prArgs("changes", "--output", outFile), repoOf(repoDecl, newDeployHead).reader(), envOf(nil), &out))
			got, err := os.ReadFile(outFile) //nolint:gosec // t.TempDir の下
			require.NoError(t, err)
			assert.Equal(t, "run=[\"always\",\"plan-qa\"]\n", string(got))
		})

		t.Run("changes は同じ変更が足した2つのデプロイブランチの env の plan の検査を、既存の検査に続けて宣言の順に両方出力する", func(t *testing.T) {
			t.Parallel()
			head := maps.Clone(newDeployHead)
			// 分岐の宣言は extra を先に置き、出力が検査の宣言の順に従うことを見る。
			head[branchdecl.File] = strings.Replace(head[branchdecl.File], `{ "branch": "qa", "env": "qa", "from": ["release/"] }`, `{ "branch": "extra", "env": "extra", "from": ["release/"] },
		{ "branch": "qa", "env": "qa", "from": ["release/"] }`, 1)
			head[checksdecl.File] = strings.Replace(head[checksdecl.File], `"contexts": ["plan-qa-identity"]}`, `"contexts": ["plan-qa-identity"]},
	{"name": "plan-extra", "workflow": "plan-extra.yaml", "paths": ["env/**"], "scope": "tree", "required": true, "plan_env": "extra", "contexts": ["plan-extra-identity"]}`, 1)
			outFile := filepath.Join(t.TempDir(), "out")
			var out bytes.Buffer
			require.NoError(t, run(prArgs("changes", "--output", outFile), repoOf(repoDecl, head).reader(), envOf(nil), &out))
			got, err := os.ReadFile(outFile) //nolint:gosec // t.TempDir の下
			require.NoError(t, err)
			assert.Equal(t, "run=[\"always\",\"plan-qa\",\"plan-extra\"]\n", string(got))
		})

		t.Run("changes は PR の木で外した検査を、当たる変更があっても run に入れない", func(t *testing.T) {
			t.Parallel()
			outFile := filepath.Join(t.TempDir(), "out")
			var out bytes.Buffer
			require.NoError(t, run(prArgs("changes", "--output", outFile), repoOf(repoDecl, removedGoHead).reader(), envOf(nil), &out))
			got, err := os.ReadFile(outFile) //nolint:gosec // t.TempDir の下
			require.NoError(t, err)
			assert.Equal(t, "run=[\"always\"]\n", string(got))
		})

		t.Run("poll は PR の木で外した検査に base で印があれば、名指して run を待たずに合格する", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			require.NoError(t, pollPR(t, repoOf(removableDecl, removedGoHead), nil, &out, headRun(1, "always", "success")))
			assert.Contains(t, out.String(), "| always | はい | はい | success（試行 1） | ✅ |")
			assert.NotContains(t, out.String(), "| go |")
			assert.Contains(t, out.String(), "⚠️ この Pull Request は検査 go を外します（base の宣言の理由: 使わない）")
		})

		t.Run("poll は走るべきでない検査の run が無ければ合格し、表を summary へ書く", func(t *testing.T) {
			t.Parallel()
			summary := filepath.Join(t.TempDir(), "summary")
			var out bytes.Buffer
			require.NoError(t, pollPR(t, repoOf(repoDecl, map[string]string{"docs/a.md": "x\n"}), []string{"--summary", summary}, &out, headRun(1, "always", "success")))
			got, err := os.ReadFile(summary) //nolint:gosec // t.TempDir の下
			require.NoError(t, err)
			assert.Contains(t, string(got), "| go | はい | いいえ | run なし | ✅ |")
		})

		t.Run("needs は宣言を読まず、needs がすべて success なら合格し、表を summary へ書く", func(t *testing.T) {
			t.Parallel()
			summary := filepath.Join(t.TempDir(), "summary")
			needs := `{"apply-dev-identity": {"result": "success"}, "apply-dev-workload": {"result": "success"}}`
			var out bytes.Buffer
			require.NoError(t, run([]string{"needs", "--summary", summary}, fakeGit{}.reader(), envOf(map[string]string{"NEEDS": needs}), &out))
			got, err := os.ReadFile(summary) //nolint:gosec // t.TempDir の下
			require.NoError(t, err)
			assert.Contains(t, string(got), "| apply-dev-workload | はい | はい | success | ✅ |")
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("poll は同じ変更が足したデプロイブランチの env の plan の検査の失敗を不合格にする", func(t *testing.T) {
			t.Parallel()
			plan := headRun(2, "", "failure")
			plan.Path = ".github/workflows/" + checktriggers.PlanWorkflow
			var out bytes.Buffer
			require.ErrorIs(t, pollPR(t, repoOf(repoDecl, newDeployHead), nil, &out, headRun(1, "always", "success"), plan), errFailed)
			assert.Contains(t, out.String(), "| plan-qa | はい | はい | failure（試行 1） | ❌ |")
		})

		for name, head := range map[string]string{
			"印の無い検査を外せば":       removedGoHead[checksdecl.File],
			"印を足すのと外すのを一緒にしても": strings.Replace(removedGoHead[checksdecl.File], `"required": true}`, `"required": true, "removable": "使わない"}`, 1),
		} {
			t.Run("poll は"+name+"問い合わせずに errRemoved で名指す", func(t *testing.T) {
				t.Parallel()
				list, n := listSeq(t, runsQuery{}, runs())
				api, _ := fakeAPI(list)
				var out bytes.Buffer
				err := runWith(prArgs("poll"), repoOf(repoDecl, map[string]string{checksdecl.File: head}).reader(), prEnv(t, "head"), &out, api, newFakeClock().clock())
				require.ErrorIs(t, err, errRemoved)
				require.ErrorContains(t, err, "go")
				assert.Contains(t, out.String(), "## gate")
				assert.Equal(t, 0, *n)
			})
		}

		t.Run("changes は Pull Request の木の分岐の宣言の JSON が壊れていれば ErrDeclaration を返し、出力を作らない", func(t *testing.T) {
			t.Parallel()
			head := maps.Clone(newDeployHead)
			head[branchdecl.File] = "{"
			outFile := filepath.Join(t.TempDir(), "out")
			var out bytes.Buffer
			require.ErrorIs(t, run(prArgs("changes", "--output", outFile), repoOf(repoDecl, head).reader(), envOf(nil), &out), branchdecl.ErrDeclaration)
			_, err := os.Stat(outFile)
			require.ErrorIs(t, err, os.ErrNotExist)
		})

		t.Run("needs は skipped の job があれば不合格", func(t *testing.T) {
			t.Parallel()
			needs := `{"apply-dev-identity": {"result": "success"}, "apply-dev-workload": {"result": "skipped"}}`
			var out bytes.Buffer
			require.ErrorIs(t, run([]string{"needs"}, fakeGit{}.reader(), envOf(map[string]string{"NEEDS": needs}), &out), errFailed)
			assert.Contains(t, out.String(), "| apply-dev-workload | はい | はい | skipped | ❌ |")
		})

		for name, raw := range map[string]string{"無い": "", "空": "{}", "JSON でない": "{", "null": "null"} {
			t.Run("needs は NEEDS が"+name+"なら誤りにする", func(t *testing.T) {
				t.Parallel()
				var out bytes.Buffer
				require.ErrorIs(t, run([]string{"needs"}, fakeGit{}.reader(), envOf(map[string]string{"NEEDS": raw}), &out), errNeeds)
			})
		}

		t.Run("needs は値が null の job を不合格にする", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			require.ErrorIs(t, run([]string{"needs"}, fakeGit{}.reader(), envOf(map[string]string{"NEEDS": `{"a": null}`}), &out), errFailed)
		})

		t.Run("needs は宣言の引数を受け取らない", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			err := run([]string{"needs", "--decl-rev", "base"}, fakeGit{}.reader(), envOf(map[string]string{"NEEDS": `{"a": {"result": "success"}}`}), &out)
			require.ErrorIs(t, err, errUsage)
		})

		t.Run("PR の木で paths と required を締めれば、その宣言で判定する", func(t *testing.T) {
			t.Parallel()
			loose := strings.Replace(repoDecl, `"scope": "tree", "required": true`, `"scope": "tree", "required": false`, 1)
			strict := strings.Replace(repoDecl, `["**/*.go"]`, `["docs/**"]`, 1)
			var out bytes.Buffer
			err := pollPR(t, repoOf(loose, map[string]string{"docs/a.md": "x\n", checksdecl.File: strict}), nil, &out, headRun(1, "always", "success"), headRun(2, "go", "failure"))
			require.ErrorIs(t, err, errFailed)
			assert.Contains(t, out.String(), "| go | はい | はい | failure（試行 1） | ❌ |")
		})

		t.Run("PR の木で paths と required を緩めても base の宣言で判定する", func(t *testing.T) {
			t.Parallel()
			g := repoOf(repoDecl, map[string]string{
				"a/b.go": "package b\n",
				checksdecl.File: `{"checks": [
	{"name": "always", "workflow": "always.yaml", "paths": [], "scope": "change", "required": true},
	{"name": "go", "workflow": "go.yaml", "paths": ["none/**"], "scope": "tree", "required": false}
]}`,
			})
			var out bytes.Buffer
			err := pollPR(t, g, nil, &out, headRun(1, "always", "success"), headRun(2, "go", "skipped"))
			require.ErrorIs(t, err, errFailed)
			assert.Contains(t, out.String(), "| go | はい | はい | skipped（試行 1） | ❌ |")
		})

		t.Run("poll は PR の木で足した検査の run が来なければ errNotStarted", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			err := pollPR(t, repoOf(repoDecl, map[string]string{checksdecl.File: addedDecl}), nil, &out, headRun(1, "always", "success"))
			require.ErrorIs(t, err, errNotStarted)
			assert.Contains(t, out.String(), "| new | はい | はい | 起動していない | ❌ |")
		})

		t.Run("poll は PR の木で足した required の検査が skipped なら不合格", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			err := pollPR(t, repoOf(repoDecl, map[string]string{checksdecl.File: addedDecl}), nil, &out, headRun(1, "always", "success"), headRun(2, "new", "skipped"))
			require.ErrorIs(t, err, errFailed)
			assert.Contains(t, out.String(), "| new | はい | はい | skipped（試行 1） | ❌ |")
		})

		t.Run("changes は PR の木の検査の宣言を読めなければ誤りにする", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			err := run(prArgs("changes", "--output", filepath.Join(t.TempDir(), "out")), repoOf(repoDecl, map[string]string{checksdecl.File: "{"}).reader(), envOf(nil), &out)
			require.ErrorIs(t, err, checksdecl.ErrDecl)
		})

		t.Run("poll は PR の木の検査の宣言を読めなければ問い合わせずに誤りにする", func(t *testing.T) {
			t.Parallel()
			list, n := listSeq(t, runsQuery{}, runs())
			api, _ := fakeAPI(list)
			err := runWith(prArgs("poll"), repoOf(repoDecl, map[string]string{checksdecl.File: "{"}).reader(), prEnv(t, "head"), &bytes.Buffer{}, api, newFakeClock().clock())
			require.ErrorIs(t, err, checksdecl.ErrDecl)
			assert.Equal(t, 0, *n)
		})

		t.Run("PR の木に検査の宣言が無ければ誤りにする", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			args := []string{"changes", "--decl-rev", "base", "--base", "base", "--head", "no-such-rev", "--base-ref", "release/v0.2.0", "--output", filepath.Join(t.TempDir(), "out")}
			require.ErrorIs(t, run(args, repoOf(repoDecl, nil).reader(), envOf(nil), &out), errGit)
		})

		t.Run("差分を取れなければ誤りにする", func(t *testing.T) {
			t.Parallel()
			g := repoOf(repoDecl, nil)
			g.rng = "other...head"
			var out bytes.Buffer
			require.ErrorIs(t, run(prArgs("changes", "--output", filepath.Join(t.TempDir(), "out")), g.reader(), envOf(nil), &out), errGit)
		})

		t.Run("changes は --output が空なら使い方の誤りにする", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			require.ErrorIs(t, run(prArgs("changes", "--output", ""), repoOf(repoDecl, nil).reader(), envOf(nil), &out), errUsage)
		})

		t.Run("poll は走るべき検査が skipped なら不合格", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			err := pollPR(t, repoOf(repoDecl, map[string]string{"a/b.go": "package b\n"}), nil, &out, headRun(1, "always", "success"), headRun(2, "go", "skipped"))
			require.ErrorIs(t, err, errFailed)
			assert.Contains(t, out.String(), "| go | はい | はい | skipped（試行 1） | ❌ |")
		})

		for _, args := range [][]string{
			{"line-poll", "--decl-rev", "head", "--event", "push", "--ref", "refs/heads/release/v0.2.0"},
			{"changes", "--decl-rev", "base", "--base", "base", "--head", "head", "--base-ref", "release/v0.2.0", "--output", "out"},
		} {
			t.Run(args[0]+" は宣言に検査が無ければ合格と区別する", func(t *testing.T) {
				t.Parallel()
				var out bytes.Buffer
				err := run(args, repoOf(`{"checks": []}`, nil).reader(), envOf(nil), &out)
				require.ErrorIs(t, err, checksdecl.ErrNoChecks)
			})
		}

		// どれも --output を付け、名前の挙がった1つの理由だけで落ちる形にする。
		for name, args := range map[string][]string{
			"サブコマンドが無い":        {},
			"未知のサブコマンド":        {"x", "--decl-rev", "base"},
			"--decl-rev が無い":   {"line-poll"},
			"--base だけが無い":     {"changes", "--decl-rev", "base", "--head", "head", "--base-ref", "release/v0.2.0", "--output", "out"},
			"--head だけが無い":     {"changes", "--decl-rev", "base", "--base", "base", "--base-ref", "release/v0.2.0", "--output", "out"},
			"--base-ref だけが無い": {"changes", "--decl-rev", "base", "--base", "base", "--head", "head", "--output", "out"},
			"未知のフラグ":           {"line-poll", "--x"},
		} {
			t.Run(name+"なら使い方の誤りにする", func(t *testing.T) {
				t.Parallel()
				var out bytes.Buffer
				require.ErrorIs(t, run(args, repoOf(repoDecl, nil).reader(), envOf(nil), &out), errUsage)
			})
		}
	})
}

func Test_readChecks(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("rev の木の検査の宣言を読む", func(t *testing.T) {
			t.Parallel()
			g := repoOf(repoDecl, map[string]string{checksdecl.File: addedDecl}).reader()
			d, err := readChecks(g, "base")
			require.NoError(t, err)
			assert.Equal(t, []string{"always", "go"}, d.Names())
			d, err = readChecks(g, "head")
			require.NoError(t, err)
			assert.Equal(t, []string{"always", "go", "new"}, d.Names())
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("rev が無ければ git の誤りにする", func(t *testing.T) {
			t.Parallel()
			_, err := readChecks(repoOf(repoDecl, nil).reader(), "no-such-rev")
			require.ErrorIs(t, err, errGit)
		})

		t.Run("宣言を解釈できなければ誤りにする", func(t *testing.T) {
			t.Parallel()
			_, err := readChecks(repoOf(repoDecl, map[string]string{checksdecl.File: `{"checks": [{"name": "a"}]}`}).reader(), "head")
			require.ErrorIs(t, err, checksdecl.ErrDecl)
			assert.Contains(t, err.Error(), "head:"+checksdecl.File)
		})

		t.Run("宣言に検査が無ければ合格と区別する", func(t *testing.T) {
			t.Parallel()
			_, err := readChecks(repoOf(repoDecl, map[string]string{checksdecl.File: `{"checks": []}`}).reader(), "head")
			require.ErrorIs(t, err, checksdecl.ErrNoChecks)
		})
	})
}

func Test_readDecls(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("rev の木から2つの宣言を読む", func(t *testing.T) {
			t.Parallel()
			d, b, err := readDecls(repoOf(repoDecl, nil).reader(), "head")
			require.NoError(t, err)
			assert.Equal(t, []string{"always", "go"}, d.Names())
			assert.True(t, b.IsLine("release/v0.2.0"))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("rev に宣言が無ければ誤りにする", func(t *testing.T) {
			t.Parallel()
			_, _, err := readDecls(repoOf(repoDecl, nil).reader(), "no-such-rev")
			require.ErrorIs(t, err, errGit)
		})

		t.Run("rev に分岐の宣言が無ければ誤りにする", func(t *testing.T) {
			t.Parallel()
			g := repoOf(repoDecl, nil)
			delete(g.trees["head"], branchdecl.File)
			_, _, err := readDecls(g.reader(), "head")
			require.ErrorIs(t, err, errGit)
		})

		t.Run("分岐の宣言を解釈できなければ誤りにする", func(t *testing.T) {
			t.Parallel()
			_, _, err := readDecls(repoOf(repoDecl, map[string]string{branchdecl.File: "{"}).reader(), "head")
			require.ErrorIs(t, err, branchdecl.ErrDeclaration)
			assert.Contains(t, err.Error(), "head:"+branchdecl.File)
		})

		t.Run("分岐の宣言が不正なら誤りにする", func(t *testing.T) {
			t.Parallel()
			_, _, err := readDecls(repoOf(repoDecl, map[string]string{branchdecl.File: strings.Replace(branchesFixture, `"release/"`, `"release"`, 1)}).reader(), "head")
			require.ErrorIs(t, err, branchdecl.ErrDeclaration)
		})

		t.Run("検査の宣言を解釈できなければ誤りにする", func(t *testing.T) {
			t.Parallel()
			_, _, err := readDecls(repoOf(repoDecl, map[string]string{checksdecl.File: "{"}).reader(), "head")
			require.ErrorIs(t, err, checksdecl.ErrDecl)
		})
	})
}

func Test_hostGit(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("show は dir のリポジトリの rev の木のファイルを返す", func(t *testing.T) {
			t.Parallel()
			dir, base := commitRepo(t, map[string]string{"README.md": "x\n"})
			got, err := hostGit(dir).show(base, "README.md")
			require.NoError(t, err)
			assert.Equal(t, "x\n", string(got))
		})

		t.Run("diff は dir のリポジトリで git diff に引数を渡す", func(t *testing.T) {
			t.Parallel()
			dir, base := commitRepo(t, map[string]string{"README.md": "x\n"})
			writeFile(t, dir, "a.txt", "a\n")
			gitIn(t, dir, "add", "-A")
			gitIn(t, dir, "commit", "-q", "-m", "head")
			got, err := hostGit(dir).diff("--name-only", base, "HEAD")
			require.NoError(t, err)
			assert.Equal(t, "a.txt\n", string(got))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("木に無い path は誤りにする", func(t *testing.T) {
			t.Parallel()
			dir, base := commitRepo(t, nil)
			_, err := hostGit(dir).show(base, "no/such")
			require.ErrorIs(t, err, errGit)
		})
	})
}

func Test_git(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("dir のリポジトリで起動し標準出力を返す", func(t *testing.T) {
			t.Parallel()
			dir, base := commitRepo(t, nil)
			out, err := git(dir, "rev-parse", "HEAD")
			require.NoError(t, err)
			assert.Equal(t, base, strings.TrimSpace(string(out)))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("失敗は標準エラーを含めて返す", func(t *testing.T) {
			t.Parallel()
			dir, _ := commitRepo(t, nil)
			_, err := git(dir, "rev-parse", "no-such-rev")
			require.ErrorIs(t, err, errGit)
			assert.Contains(t, err.Error(), "no-such-rev")
		})
	})
}

func Test_changedFiles(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("rename は旧い path の削除と新しい path の追加に分ける", func(t *testing.T) {
			t.Parallel()
			dir, base := commitRepo(t, map[string]string{"scripts/a.go": "package a\n\n// 本文\nfunc A() {}\n"})
			require.NoError(t, os.MkdirAll(filepath.Join(dir, "docs"), 0o750))
			gitIn(t, dir, "mv", "scripts/a.go", "docs/a.go.txt")
			gitIn(t, dir, "commit", "-q", "-m", "mv")

			got, err := changedFiles(hostGit(dir), base, "HEAD")
			require.NoError(t, err)
			assert.ElementsMatch(t, []string{"scripts/a.go", "docs/a.go.txt"}, got)
		})

		t.Run("2つの経路の件数が合えば変わったファイルを返す", func(t *testing.T) {
			t.Parallel()
			got, err := changedFiles(repoOf(repoDecl, map[string]string{"a.go": "", "b c.md": ""}).reader(), "base", "head")
			require.NoError(t, err)
			assert.Equal(t, []string{"a.go", "b c.md"}, got)
		})

		t.Run("差分が無ければ空を返す", func(t *testing.T) {
			t.Parallel()
			got, err := changedFiles(repoOf(repoDecl, nil).reader(), "base", "head")
			require.NoError(t, err)
			assert.Empty(t, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		// 浅い clone で merge-base が無いと、差分が取れない。空として読むと検査を省く。
		t.Run("merge-base を取れなければ誤りにする", func(t *testing.T) {
			t.Parallel()
			dir, _ := commitRepo(t, nil)
			_, err := changedFiles(hostGit(dir), "no-such-rev", "HEAD")
			require.ErrorIs(t, err, errGit)
		})

		t.Run("--name-only と --numstat の件数が違えば誤りにする", func(t *testing.T) {
			t.Parallel()
			g := repoOf(repoDecl, map[string]string{"a.go": ""})
			g.numstat = []string{"a.go", "b.go"}
			_, err := changedFiles(g.reader(), "base", "head")
			require.ErrorIs(t, err, errDiffCount)
			assert.Contains(t, err.Error(), "--name-only 1 件 / --numstat 2 件")
		})
	})
}

func Test_splitZ(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("NUL で区切り空の要素を落とす", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, []string{"a", "b c"}, splitZ([]byte("a\x00b c\x00")))
			assert.Empty(t, splitZ(nil))
		})
	})
}

func Test_writeChanges(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("既にある内容へ追記する", func(t *testing.T) {
			t.Parallel()
			p := filepath.Join(t.TempDir(), "out")
			require.NoError(t, os.WriteFile(p, []byte("x=1\n"), 0o600))
			var out bytes.Buffer
			require.NoError(t, writeChanges(p, []string{"a"}, 3, nil, &out))
			got, err := os.ReadFile(p) //nolint:gosec // t.TempDir の下
			require.NoError(t, err)
			assert.Equal(t, "x=1\nrun=[\"a\"]\n", string(got))
		})

		t.Run("走るべき検査が0件なら null ではなく空の配列を書く", func(t *testing.T) {
			t.Parallel()
			p := filepath.Join(t.TempDir(), "out")
			var out bytes.Buffer
			require.NoError(t, writeChanges(p, nil, 0, nil, &out))
			got, err := os.ReadFile(p) //nolint:gosec // t.TempDir の下
			require.NoError(t, err)
			assert.Equal(t, "run=[]\n", string(got))
			assert.Contains(t, out.String(), "走るべき検査 0 件")
		})

		t.Run("添える行を1行ずつ書く", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			require.NoError(t, writeChanges(filepath.Join(t.TempDir(), "out"), nil, 0, []string{"取り除きに関わる: いいえ"}, &out))
			assert.Contains(t, out.String(), "ℹ️ 取り除きに関わる: いいえ\n")
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("出力先が無ければ使い方の誤りにする", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			require.ErrorIs(t, writeChanges("", nil, 0, nil, &out), errUsage)
		})

		t.Run("出力先を開けなければ誤りにする", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			require.ErrorIs(t, writeChanges(filepath.Join(t.TempDir(), "no", "dir"), nil, 0, nil, &out), errWrite)
		})
	})
}

func Test_report(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("全行を書き verdict を返す", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			verdict := errFailed
			err := report("", "gate", []row{{Name: "a", Required: true, Should: true, Result: "failure"}, {Name: "b", State: stateOK, Result: "skipped"}}, verdict, &out)
			require.ErrorIs(t, err, errFailed)
			assert.Contains(t, out.String(), "| a | はい | はい | failure | ❌ |")
			assert.Contains(t, out.String(), "| b | いいえ | いいえ | skipped | - |")
		})

		t.Run("失敗の判定は summary にも表と ❌ の行を書き verdict を返す", func(t *testing.T) {
			t.Parallel()
			summary := filepath.Join(t.TempDir(), "summary.md")
			var out bytes.Buffer
			err := report(summary, "gate", []row{{Name: "a", Required: true, Should: true, Result: "failure"}}, errFailed, &out)
			require.ErrorIs(t, err, errFailed)
			raw, err := os.ReadFile(summary)
			require.NoError(t, err)
			got := string(raw)
			assert.Contains(t, got, "| 検査 | 合否に数える | 走るべき | 結果 | 判定 |\n")
			assert.Contains(t, got, "| a | はい | はい | failure | ❌ |\n")
			assert.Contains(t, got, "\n❌ "+errFailed.Error()+"\n")
			assert.Equal(t, got, out.String())
		})

		t.Run("添える行を表の前に書く", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			require.NoError(t, report("", "gate", []row{{Name: "a", State: stateOK, Result: "success"}}, nil, &out, "取り除きに関わる: いいえ"))
			assert.True(t, strings.HasPrefix(out.String(), "## gate\n\n取り除きに関わる: いいえ\n\n| 検査 |"), out.String())
			assert.Equal(t, 1, strings.Count(out.String(), "取り除きに関わる: いいえ"))
		})

		t.Run("summary が既にあれば追記し、前の内容を残す", func(t *testing.T) {
			t.Parallel()
			summary := filepath.Join(t.TempDir(), "summary.md")
			require.NoError(t, os.WriteFile(summary, []byte("prev\n"), 0o600))
			var out bytes.Buffer
			err := report(summary, "gate", []row{{Name: "a", Required: true, Should: true, Result: "failure"}}, errFailed, &out)
			require.ErrorIs(t, err, errFailed)
			raw, err := os.ReadFile(summary)
			require.NoError(t, err)
			assert.Equal(t, "prev\n"+out.String(), string(raw))
		})

		for _, title := range []string{"gate", "line-gate"} {
			t.Run(title+" の成功の判定は summary に全体を書く", func(t *testing.T) {
				t.Parallel()
				summary := filepath.Join(t.TempDir(), "summary.md")
				var out bytes.Buffer
				err := report(summary, title, []row{{Name: "a", Required: true, Should: true, State: stateOK, Result: "success"}}, nil, &out)
				require.NoError(t, err)
				raw, err := os.ReadFile(summary)
				require.NoError(t, err)
				assert.Equal(t, "## "+title+"\n\n"+
					"| 検査 | 合否に数える | 走るべき | 結果 | 判定 |\n| --- | --- | --- | --- | --- |\n"+
					"| a | はい | はい | success | ✅ |\n"+
					"\n✅ 1 件を確かめました\n", string(raw))
			})
		}
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("summary を開けなければ誤りにする", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			err := report(filepath.Join(t.TempDir(), "no", "dir"), "gate", nil, nil, &out)
			require.ErrorIs(t, err, errWrite)
			assert.NotErrorIs(t, err, errFailed)
		})
	})
}

func Test_mark(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		r    row
		want string
	}{
		"合格":              {row{Required: true, State: stateOK}, "✅"},
		"待っている":           {row{Required: true, State: statePending}, "⏳"},
		"失敗":              {row{Required: true, State: stateFailed}, "❌"},
		"起動していない":         {row{Required: true, State: stateNotMade}, "❌"},
		"状態を入れ忘れた行":       {row{Required: true}, "❌"},
		"合否に数えない検査の失敗":    {row{State: stateFailed}, "-"},
		"合否に数えない検査の合格":    {row{State: stateOK}, "-"},
		"合否に数えない検査が待っている": {row{State: statePending}, "-"},
	} {
		t.Run(name+"は "+c.want, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, mark(c.r))
		})
	}
}

func Test_resultCell(t *testing.T) {
	t.Parallel()

	t.Run("URL があれば run へのリンクにし、無ければ結果だけを書く", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "[failure（試行 1）](https://example.com/1)", resultCell(row{Result: "failure（試行 1）", URL: "https://example.com/1"}))
		assert.Equal(t, "未着", resultCell(row{Result: "未着"}))
	})
}

func Test_advice(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		r    row
		want string
	}{
		"run が失敗した":    {row{Required: true, State: stateFailed, RunID: 1}, "この gate も走り直してください"},
		"run が起動していない": {row{Required: true, State: stateNotMade}, "この gate を走り直すと合格します"},
	} {
		t.Run(name+"なら、その一手だけを案内する", func(t *testing.T) {
			t.Parallel()
			got := advice([]row{c.r, c.r})
			require.Len(t, got, 1)
			assert.Contains(t, got[0], c.want)
		})
	}

	for name, r := range map[string]row{
		"合格した検査":            {Required: true, State: stateOK, RunID: 1},
		"待っている検査":           {Required: true, State: statePending, RunID: 1},
		"合否に数えない検査の失敗":      {State: stateFailed, RunID: 1},
		"run を問い合わせない判定の失敗": {Required: true, State: stateFailed},
	} {
		t.Run(name+"には案内しない", func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, advice([]row{r}))
		})
	}
}

func Test_yesNo(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("真偽を日本語で返す", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, "はい", yesNo(true))
			assert.Equal(t, "いいえ", yesNo(false))
		})
	})
}

func Test_patchArgs(t *testing.T) {
	t.Parallel()

	t.Run("パスを引用符で囲まず、rename を分け、文脈と外部の差分と変換を使わない", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"-c", "core.quotePath=false", "diff", "--no-renames", "-U0", "--no-color", "--no-ext-diff", "--no-textconv", "--full-index", "--src-prefix=a/", "--dst-prefix=b/", "a...b"}, patchArgs("a...b"))
	})
}

// remover:replace-begin
// remover:replace-with
// = // 取り除いた後の木には取り除きの判定が無い。select の検査を省くと、取り除いた木を起点に足した select の検査が PR で走らない。
// = func Test_run_selectWithoutJudgment(t *testing.T) {
// = 	t.Parallel()
// = 	decl := `{"checks": [{"name": "removed", "workflow": "removed.yaml", "paths": [], "scope": "tree", "required": true, "select": "removal"}]}`
// = 	out := filepath.Join(t.TempDir(), "out")
// = 	var w bytes.Buffer
// = 	args := []string{"changes", "--decl-rev", "base", "--base", "base", "--head", "head", "--base-ref", "release/v0.2.0", "--output", out}
// = 	require.NoError(t, run(args, repoOf(decl, map[string]string{"docs/a.md": "x\n"}).reader(), envOf(nil), &w))
// = 	got, err := os.ReadFile(out) //nolint:gosec // t.TempDir の下
// = 	require.NoError(t, err)
// = 	assert.Equal(t, "run=[\"removed\"]\n", string(got))
// = 	// head にだけ在る select の検査も省かない。
// = 	head := `{"checks": [{"name": "always", "workflow": "always.yaml", "paths": [], "scope": "change", "required": true}, {"name": "removed", "workflow": "removed.yaml", "paths": [], "scope": "tree", "required": true, "select": "removal"}]}`
// = 	base := `{"checks": [{"name": "always", "workflow": "always.yaml", "paths": [], "scope": "change", "required": true}]}`
// = 	out2 := filepath.Join(t.TempDir(), "out")
// = 	args2 := []string{"changes", "--decl-rev", "base", "--base", "base", "--head", "head", "--base-ref", "release/v0.2.0", "--output", out2}
// = 	require.NoError(t, run(args2, repoOf(base, map[string]string{checksdecl.File: head}).reader(), envOf(nil), &w))
// = 	got2, err := os.ReadFile(out2) //nolint:gosec // t.TempDir の下
// = 	require.NoError(t, err)
// = 	assert.Equal(t, "run=[\"always\",\"removed\"]\n", string(got2))
// = }
// remover:replace-end
