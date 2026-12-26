package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"scripts/lib/branchdecl"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

const testDeclBody = `{"deploy": [{"branch": "main-line", "release_base": true}], "lines": {"release": "rel/", "hotfix": "fix/"}, "line_version": "v<major>.<minor>.<patch>", "revert": "revert/"}`

func repoWithDecl(t *testing.T) string {
	t.Helper()

	root := t.TempDir()
	p := filepath.Join(root, branchdecl.File)
	require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o750))
	require.NoError(t, os.WriteFile(p, []byte(testDeclBody), 0o600))

	return root
}

func fixedNow() time.Time { return time.Date(2026, 12, 23, 1, 2, 3, 0, time.UTC) }

// scriptedGH は、gh の照会ごとの応答を返す偽の gh。run download では置き場へ成果物を書く。
type scriptedGH struct {
	prs       string
	runs      string
	artifacts string
	// byRun は、照会の path ごとの artifact の一覧。無い path は、実行 42 だけに artifacts を返す。
	byRun   map[string]string
	shared  provenance
	rawProv string
	extra   bool
	cache   bool
	dlErr   error
	calls   [][]string
}

func (s *scriptedGH) run(_ context.Context, args ...string) ([]byte, error) {
	s.calls = append(s.calls, args)

	switch {
	case args[0] == "api":
		if out, ok := s.byRun[args[len(args)-1]]; ok {
			return []byte(out), nil
		}

		if args[len(args)-1] != artifactsPath(42) {
			return nil, errors.New("偽の gh: 照会した実行が違う: " + strings.Join(args, " "))
		}

		return []byte(s.artifacts), nil
	case args[0] == "pr":
		return []byte(s.prs), nil
	case args[0] == "run" && args[1] == "list":
		// 偽の実行はどれも push の起動なので、ほかの種類の照会には何も返さない。
		if !slices.Contains(args, "push") {
			return []byte("[]"), nil
		}

		return []byte(s.runs), nil
	case args[0] == "run" && args[1] == "download":
		return nil, s.download(args[len(args)-1])
	}

	return nil, nil
}

func (s *scriptedGH) download(dir string) error {
	if s.dlErr != nil {
		return s.dlErr
	}

	if s.rawProv != "" {
		if err := os.WriteFile(filepath.Join(dir, graphFile), []byte(validGraph), 0o600); err != nil {
			return err
		}

		return os.WriteFile(filepath.Join(dir, provenanceFile), []byte(s.rawProv), 0o600)
	}

	if err := writeShared(dir, []byte(graphAt(s.shared.SourceCommit)), s.shared); err != nil {
		return err
	}

	if s.cache {
		if err := os.Mkdir(filepath.Join(dir, queryCacheDir), 0o750); err != nil {
			return err
		}
	}

	if !s.extra {
		return nil
	}

	return os.WriteFile(filepath.Join(dir, "extra.sh"), []byte("x"), 0o600)
}

func artifactsPath(id int64) string {
	return "repos/o/r/actions/runs/" + strconv.FormatInt(id, 10) + "/artifacts?per_page=100"
}

// scriptedGit は、origin の URL と作業ツリーのブランチと、そのブランチの origin の追跡先（空なら無し）を返す偽の git。HEAD は
// shaA の3つ先にあり、ほかの commit は手元の履歴に無い。
func scriptedGit(branch, upstream string) commandFunc {
	return func(_ context.Context, args ...string) ([]byte, error) {
		switch args[0] {
		case "remote":
			return []byte("https://github.com/o/r.git\n"), nil
		case "branch":
			return []byte(branch + "\n"), nil
		case "for-each-ref":
			if upstream == "" {
				return nil, nil
			}

			return []byte("refs/heads/" + branch + "\t" + originPrefix + upstream + "\n"), nil
		case "rev-parse":
			if args[len(args)-1] == shaA+"^{commit}" {
				return []byte(shaA + "\n"), nil
			}

			return nil, errors.New("exit status 1")
		case "rev-list":
			if args[len(args)-1] == shaA+"...HEAD" {
				return []byte("0\t3\n"), nil
			}

			return nil, errors.New("exit status 128")
		}

		return nil, nil
	}
}

func noDownloadLeft(t *testing.T, root string) {
	t.Helper()

	entries, err := os.ReadDir(filepath.Join(root, sharedDir))
	if errors.Is(err, fs.ErrNotExist) {
		return
	}

	require.NoError(t, err)

	for _, e := range entries {
		assert.False(t, strings.HasPrefix(e.Name(), ".download-"), "一時ディレクトリを残さない: %s", e.Name())
	}
}

func calledDownload(calls [][]string) bool {
	for _, c := range calls {
		if len(c) > 1 && c[0] == "run" && c[1] == "download" {
			return true
		}
	}

	return false
}

// workflowStep は、公開の workflow の1つの step のうち、道具と突き合わせる欄である。
type workflowStep struct {
	Uses string         `yaml:"uses"`
	Run  string         `yaml:"run"`
	With map[string]any `yaml:"with"`
}

// publishWorkflow は、公開の workflow のうち、道具と突き合わせる部分である。
type publishWorkflow struct {
	On          map[string]any `yaml:"on"`
	Concurrency struct {
		Group            string `yaml:"group"`
		CancelInProgress bool   `yaml:"cancel-in-progress"`
	} `yaml:"concurrency"`
	Jobs map[string]struct {
		Steps []workflowStep `yaml:"steps"`
	} `yaml:"jobs"`
}

func readWorkflow(t *testing.T) publishWorkflow {
	t.Helper()

	data, err := os.ReadFile(filepath.Join("..", "..", "..", ".github", "workflows", workflowFile))
	require.NoError(t, err)

	var wf publishWorkflow
	require.NoError(t, yaml.Unmarshal(data, &wf))

	return wf
}

// publishStep は、公開の workflow で match に当たるただ1つの step を返します。
func publishStep(t *testing.T, wf publishWorkflow, match func(workflowStep) bool) workflowStep {
	t.Helper()

	var found []workflowStep

	for _, job := range wf.Jobs {
		for _, s := range job.Steps {
			if match(s) {
				found = append(found, s)
			}
		}
	}

	require.Len(t, found, 1)

	return found[0]
}

func envOf(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func Test_run(t *testing.T) {
	t.Parallel()

	wdOf := func(root string) func() (string, error) { return func() (string, error) { return root, nil } }

	t.Run("サブコマンドが無ければ usage", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, run(t.Context(), nil, wdOf(repoWithDecl(t)), envOf(nil), github{}, fixedNow, &bytes.Buffer{}), errUsage)
	})

	t.Run("知らないサブコマンドは usage", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, run(t.Context(), []string{"pull"}, wdOf(repoWithDecl(t)), envOf(nil), github{}, fixedNow, &bytes.Buffer{}), errUsage)
	})

	t.Run("fetch は位置引数を取らない", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, run(t.Context(), []string{"fetch", "main-line"}, wdOf(repoWithDecl(t)), envOf(nil), github{}, fixedNow, &bytes.Buffer{}), errUsage)
	})

	t.Run("宣言を読めなければ git も gh も呼ばない", func(t *testing.T) {
		t.Parallel()

		gh := &fakeCommand{}
		err := run(t.Context(), []string{"fetch"}, wdOf(t.TempDir()), envOf(nil), github{git: gh.run, gh: gh.run}, fixedNow, &bytes.Buffer{})
		require.ErrorIs(t, err, fs.ErrNotExist)
		assert.Empty(t, gh.calls)
	})

	t.Run("fetch は -branch を明示の指定として渡す", func(t *testing.T) {
		t.Parallel()

		git := &fakeCommand{out: "git@github.com:o/r.git\n"}
		err := run(t.Context(), []string{"fetch", "-branch", "feature/b"}, wdOf(repoWithDecl(t)), envOf(nil), github{git: git.run}, fixedNow, &bytes.Buffer{})
		require.ErrorIs(t, err, errNotPublishing)
		assert.Equal(t, [][]string{{"remote", "get-url", "origin"}}, git.calls, "作業ツリーのブランチを読まない")
	})

	t.Run("source-branch は位置引数を取らない", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, run(t.Context(), []string{"source-branch", "main-line"}, wdOf(repoWithDecl(t)), envOf(nil), github{}, fixedNow, &bytes.Buffer{}), errUsage)
	})

	t.Run("source-branch は取得元のブランチの名前だけを出し、実行も artifact も照会しない", func(t *testing.T) {
		t.Parallel()

		gh := &scriptedGH{prs: `[{"baseRefName":"rel/v1.0.0","isCrossRepository":false}]`}
		var out bytes.Buffer
		require.NoError(t, run(t.Context(), []string{"source-branch"}, wdOf(repoWithDecl(t)), envOf(nil), github{git: scriptedGit("feature/a", ""), gh: gh.run}, fixedNow, &out))
		assert.Equal(t, "rel/v1.0.0\n", out.String())
		require.Len(t, gh.calls, 1)
		assert.Equal(t, "pr", gh.calls[0][0])
	})

	t.Run("source-branch は明示されたブランチが公開ブランチでなければ、何も出さずに落とす", func(t *testing.T) {
		t.Parallel()

		var out bytes.Buffer
		err := run(t.Context(), []string{"source-branch", "-branch", "feature/b"}, wdOf(repoWithDecl(t)), envOf(nil), github{git: scriptedGit("feature/a", "")}, fixedNow, &out)
		require.ErrorIs(t, err, errNotPublishing)
		assert.Empty(t, out.String())
	})

	t.Run("publish へ振り分ける", func(t *testing.T) {
		t.Parallel()

		args := []string{"publish", "-graph", "g", "-out", "o", "-in", "i"}
		require.ErrorIs(t, run(t.Context(), args, wdOf(repoWithDecl(t)), envOf(nil), github{}, fixedNow, &bytes.Buffer{}), errMissingEnv)
	})

	t.Run("作業ディレクトリを取れなければ返す", func(t *testing.T) {
		t.Parallel()

		boom := errors.New("getwd")
		wd := func() (string, error) { return "", boom }
		require.ErrorIs(t, run(t.Context(), []string{"fetch"}, wd, envOf(nil), github{}, fixedNow, &bytes.Buffer{}), boom)
	})
}

func Test_branchFlags(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"指定が無ければ空":        {nil, ""},
		"空の指定は空":          {[]string{"-branch", ""}, ""},
		"-branch の値を受け取る": {[]string{"-branch", "x"}, "x"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			fs, branch := branchFlags("fetch")
			require.NoError(t, parseFlags(fs, tc.args))
			assert.Equal(t, tc.want, *branch)
		})
	}
}

func Test_parseFlags(t *testing.T) {
	t.Parallel()

	t.Run("位置引数を、サブコマンドの名前を添えて拒む", func(t *testing.T) {
		t.Parallel()

		fs, _ := branchFlags("source-branch")
		err := parseFlags(fs, []string{"x"})
		require.ErrorIs(t, err, errUsage)
		assert.Contains(t, err.Error(), "source-branch の余分な引数")
	})

	t.Run("知らないフラグを拒む", func(t *testing.T) {
		t.Parallel()

		fs, _ := branchFlags("fetch")
		fs.SetOutput(io.Discard)
		require.ErrorContains(t, parseFlags(fs, []string{"-x"}), "flag provided but not defined: -x")
	})
}

func Test_sourceBranch(t *testing.T) {
	t.Parallel()

	t.Run("照会先を origin から決めて、公開ブランチと一緒に返す", func(t *testing.T) {
		t.Parallel()

		repo, branch, err := sourceBranch(t.Context(), testDecl, "rel/v1.0.0", github{git: scriptedGit("feature/a", "")})
		require.NoError(t, err)
		assert.Equal(t, "rel/v1.0.0", branch)
		assert.Equal(t, testRepo, repo)
	})

	t.Run("origin を読めなければ落とす", func(t *testing.T) {
		t.Parallel()

		_, _, err := sourceBranch(t.Context(), testDecl, "rel/v1.0.0", github{git: (&fakeCommand{out: "/srv/r.git\n"}).run})
		require.ErrorIs(t, err, errOrigin)
	})
}

func Test_printSourceBranch(t *testing.T) {
	t.Parallel()

	t.Run("公開ブランチの名前と改行だけを書く", func(t *testing.T) {
		t.Parallel()

		var out bytes.Buffer
		require.NoError(t, printSourceBranch(t.Context(), testDecl, "rel/v1.0.0", github{git: scriptedGit("feature/a", "")}, &out))
		assert.Equal(t, "rel/v1.0.0\n", out.String())
	})

	t.Run("書き込めなければ、そのエラーを返す", func(t *testing.T) {
		t.Parallel()

		r, w := io.Pipe()
		require.NoError(t, r.Close())
		require.ErrorIs(t, printSourceBranch(t.Context(), testDecl, "rel/v1.0.0", github{git: scriptedGit("feature/a", "")}, w), io.ErrClosedPipe)
	})
}

func Test_publish(t *testing.T) {
	t.Parallel()

	decl := testDecl
	env := map[string]string{
		"GITHUB_REF": "refs/heads/rel/v1.0.0", "GITHUB_SHA": shaA, "GITHUB_RUN_ID": "42", "GITHUB_RUN_ATTEMPT": "2",
		"GITHUB_REPOSITORY": "o/r", "GITHUB_WORKFLOW_REF": "o/r/.github/workflows/" + workflowFile + "@refs/heads/rel/v1.0.0",
	}
	envWith := func(key, value string) func(string) string {
		m := maps.Clone(env)
		m[key] = value

		return envOf(m)
	}

	inputs := func(t *testing.T) (string, string, string) {
		t.Helper()

		dir := t.TempDir()
		graph := filepath.Join(dir, "graph.json")
		in := filepath.Join(dir, "graphify.in")
		require.NoError(t, os.WriteFile(graph, []byte(validGraph), 0o600))
		require.NoError(t, os.WriteFile(in, []byte("graphifyy[terraform]==0.9.130\n"), 0o600))

		return graph, in, filepath.Join(dir, "publish")
	}

	t.Run("公開ブランチの ref で知識グラフと生成元の情報を書く", func(t *testing.T) {
		t.Parallel()

		graph, in, out := inputs(t)
		require.NoError(t, publish([]string{"-graph", graph, "-out", out, "-in", in}, decl, envOf(env), fixedNow))

		got, err := readShared(out)
		require.NoError(t, err)
		assert.Equal(t, provenance{
			Version: 2, Repository: "o/r", Branch: "rel/v1.0.0", Workflow: "graphify.yaml", RunID: 42, RunAttempt: 2,
			SourceCommit: shaA, GraphCommit: shaA, GraphifyVersion: "0.9.130", GeneratedAt: "2026-12-23T01:02:03Z",
		}, got)
	})

	t.Run("公開ブランチでない ref では書かない", func(t *testing.T) {
		t.Parallel()

		graph, in, out := inputs(t)
		require.ErrorIs(t, publish([]string{"-graph", graph, "-out", out, "-in", in}, decl, envWith("GITHUB_REF", "refs/heads/feature/a"), fixedNow), errNotPublishing)
		assert.NoDirExists(t, out)
	})

	t.Run("公開ブランチと同じ名前のタグでは書かない", func(t *testing.T) {
		t.Parallel()

		graph, in, out := inputs(t)
		require.ErrorIs(t, publish([]string{"-graph", graph, "-out", out, "-in", in}, decl, envWith("GITHUB_REF", "refs/tags/rel/v1.0.0"), fixedNow), errNotBranch)
		assert.NoDirExists(t, out)
	})

	// 道具が探す workflow のファイル名と artifact の名前、publish の置き場は、workflow と make にも字面で在る。
	// 片方だけ変わると、公開は緑のまま取得だけが落ちる。
	t.Run("公開の workflow と make が道具と同じ名前と置き場を使う", func(t *testing.T) {
		t.Parallel()

		mk, err := os.ReadFile(filepath.Join("..", "..", "..", ".makefiles", "python", "tools.mk"))
		require.NoError(t, err)
		m := regexp.MustCompile(`graphify-share,publish .*-out (\S+) `).FindSubmatch(mk)
		require.NotNil(t, m, "tools.mk の graphify-publish が -out を渡していない")
		publishDir := string(m[1])

		upload := publishStep(t, readWorkflow(t), func(s workflowStep) bool { return strings.HasPrefix(s.Uses, "actions/upload-artifact@") })
		assert.Equal(t, artifactPrefix+"${{ github.run_attempt }}", upload.With["name"])
		assert.Equal(t, publishDir+"/"+graphFile+"\n"+publishDir+"/"+provenanceFile+"\n", upload.With["path"])
		assert.Equal(t, "error", upload.With["if-no-files-found"], "成果物の無い公開を緑にしない")
	})

	t.Run("公開の workflow の起動の種類が、取得が探す種類と同じで、走っている公開を取り消さない", func(t *testing.T) {
		t.Parallel()

		wf := readWorkflow(t)
		assert.ElementsMatch(t, publishEvents, slices.Collect(maps.Keys(wf.On)))
		assert.False(t, wf.Concurrency.CancelInProgress)
		assert.Equal(t, "graphify-${{ github.ref }}", wf.Concurrency.Group)
	})

	for _, key := range slices.Sorted(maps.Keys(env)) {
		t.Run(key+" が無ければ書かない", func(t *testing.T) {
			t.Parallel()

			graph, in, out := inputs(t)
			require.ErrorIs(t, publish([]string{"-graph", graph, "-out", out, "-in", in}, decl, envWith(key, ""), fixedNow), errMissingEnv)
			assert.NoDirExists(t, out)
		})
	}

	usage := map[string]func(graph, out, in string) []string{
		"-graph が欠ける": func(_, out, in string) []string { return []string{"-out", out, "-in", in} },
		"-out が欠ける":   func(graph, _, in string) []string { return []string{"-graph", graph, "-in", in} },
		"-in が欠ける":    func(graph, out, _ string) []string { return []string{"-graph", graph, "-out", out} },
		"位置引数がある": func(graph, out, in string) []string {
			return []string{"-graph", graph, "-out", out, "-in", in, "extra"}
		},
	}
	for name, args := range usage {
		t.Run(name+"なら usage", func(t *testing.T) {
			t.Parallel()

			graph, in, out := inputs(t)
			require.ErrorIs(t, publish(args(graph, out, in), decl, envOf(env), fixedNow), errUsage)
			assert.NoDirExists(t, out)
		})
	}

	t.Run("知識グラフが無ければ落とす", func(t *testing.T) {
		t.Parallel()

		_, in, out := inputs(t)
		require.ErrorIs(t, publish([]string{"-graph", filepath.Join(t.TempDir(), "none.json"), "-out", out, "-in", in}, decl, envOf(env), fixedNow), fs.ErrNotExist)
		assert.NoDirExists(t, out)
	})

	for name, tc := range map[string]struct {
		key, value string
		want       error
	}{
		"GITHUB_SHA が知識グラフの commit と違う": {"GITHUB_SHA", shaB, errMismatch},
		"GITHUB_SHA が40桁の16進でない":        {"GITHUB_SHA", "abc", errBadProvenance},
		"GITHUB_RUN_ID が数でない":           {"GITHUB_RUN_ID", "x", errBadProvenance},
		"GITHUB_RUN_ID が0":              {"GITHUB_RUN_ID", "0", errBadProvenance},
		"GITHUB_RUN_ATTEMPT が数でない":      {"GITHUB_RUN_ATTEMPT", "x", errBadProvenance},
		"GITHUB_RUN_ATTEMPT が0":         {"GITHUB_RUN_ATTEMPT", "0", errBadProvenance},
		"ほかの workflow から起動された":          {"GITHUB_WORKFLOW_REF", "o/r/.github/workflows/other.yaml@refs/heads/x", errBadProvenance},
		"GITHUB_REPOSITORY に所有者が無い":     {"GITHUB_REPOSITORY", "r", errBadProvenance},
	} {
		t.Run(name+"なら書かない", func(t *testing.T) {
			t.Parallel()

			graph, in, out := inputs(t)
			require.ErrorIs(t, publish([]string{"-graph", graph, "-out", out, "-in", in}, decl, envWith(tc.key, tc.value), fixedNow), tc.want)
			assert.NoDirExists(t, out)
		})
	}

	t.Run("知識グラフが作った commit を持たなければ書かない", func(t *testing.T) {
		t.Parallel()

		graph, in, out := inputs(t)
		require.NoError(t, os.WriteFile(graph, []byte(`{"nodes":[{"id":"a"}]}`), 0o600))
		require.ErrorIs(t, publish([]string{"-graph", graph, "-out", out, "-in", in}, decl, envOf(env), fixedNow), errBadGraph)
		assert.NoDirExists(t, out)
	})

	t.Run("graphify の要求の行が無ければ書かない", func(t *testing.T) {
		t.Parallel()

		graph, in, out := inputs(t)
		require.NoError(t, os.WriteFile(in, []byte("# 注記だけ\n"), 0o600))
		require.ErrorIs(t, publish([]string{"-graph", graph, "-out", out, "-in", in}, decl, envOf(env), fixedNow), errNoPin)
		assert.NoDirExists(t, out)
	})

	t.Run("生成時刻は UTC で書く", func(t *testing.T) {
		t.Parallel()

		graph, in, out := inputs(t)
		tokyo := func() time.Time { return time.Date(2026, 12, 23, 10, 2, 3, 0, time.FixedZone("JST", 9*60*60)) }
		require.NoError(t, publish([]string{"-graph", graph, "-out", out, "-in", in}, decl, envOf(env), tokyo))

		got, err := readShared(out)
		require.NoError(t, err)
		assert.Equal(t, "2026-12-23T01:02:03Z", got.GeneratedAt)
	})
}

func Test_fetch(t *testing.T) {
	t.Parallel()

	shared := validProv

	newGH := func(gh *scriptedGH) github {
		return github{git: scriptedGit("feature/a", ""), gh: gh.run}
	}

	t.Run("PR の base の共有グラフを artifact ごとの置き場へ取得し、取得元と問い方を出す", func(t *testing.T) {
		t.Parallel()

		root := repoWithDecl(t)
		gh := &scriptedGH{
			prs:       `[{"baseRefName":"rel/v1.0.0","isCrossRepository":false}]`,
			runs:      `[{"databaseId":42,"attempt":1,"headSha":"` + shaA + `","event":"push","headBranch":"rel/v1.0.0"}]`,
			artifacts: `{"total_count":1,"artifacts":[{"id":7,"name":"graphify-1","expired":false}]}`,
			shared:    shared,
		}
		var out bytes.Buffer
		require.NoError(t, fetch(t.Context(), root, testDecl, "", newGH(gh), &out))

		assert.FileExists(t, filepath.Join(root, sharedDir, "7", graphFile))
		assert.Equal(t, "取得元: github.com/o/r のブランチ rel/v1.0.0\n"+
			"生成元の commit: "+shaA+"\n"+
			"鮮度: 古い（手元の HEAD より前の commit。差分に関わる所はコードを読む）\n"+
			"実行: 42 の試行 1（生成 2026-12-23T00:00:00Z、graphify 0.9.130）\n"+
			"保存先: tmp/graphify/shared/7/graph.json\n"+
			"問い合わせ: make graphify-query GRAPH=tmp/graphify/shared/7/graph.json Q='問い'\n", out.String())
		for _, call := range gh.calls {
			assert.Regexp(t, `(github\.com/o/r|--hostname github\.com --paginate repos/o/r/)`, strings.Join(call, " "), "origin のリポジトリを照会する")
		}

		entries, err := os.ReadDir(filepath.Join(root, sharedDir))
		require.NoError(t, err)
		assert.Len(t, entries, 1, "一時ディレクトリを残さない")
	})

	t.Run("生成元の commit が手元の履歴に無くても取得し、鮮度を不明と出す", func(t *testing.T) {
		t.Parallel()

		root := repoWithDecl(t)
		other := shared
		other.SourceCommit, other.GraphCommit = shaB, shaB
		gh := &scriptedGH{
			runs:      `[{"databaseId":42,"attempt":1,"headSha":"` + shaB + `","event":"push","headBranch":"rel/v1.0.0"}]`,
			artifacts: `{"total_count":1,"artifacts":[{"id":7,"name":"graphify-1","expired":false}]}`,
			shared:    other,
		}
		var out bytes.Buffer
		require.NoError(t, fetch(t.Context(), root, testDecl, "rel/v1.0.0", newGH(gh), &out))
		assert.FileExists(t, filepath.Join(root, sharedDir, "7", graphFile))
		assert.Contains(t, out.String(), "生成元の commit: "+shaB+"\n鮮度: 不明（")
	})

	t.Run("成功した実行が無ければ取得しない", func(t *testing.T) {
		t.Parallel()

		root := repoWithDecl(t)
		gh := &scriptedGH{prs: `[{"baseRefName":"rel/v1.0.0","isCrossRepository":false}]`, runs: `[]`}
		require.ErrorIs(t, fetch(t.Context(), root, testDecl, "", newGH(gh), &bytes.Buffer{}), errNoRun)
		assert.False(t, calledDownload(gh.calls))
		assert.NoDirExists(t, filepath.Join(root, sharedDir))
	})

	t.Run("artifact が失効していれば取得しない", func(t *testing.T) {
		t.Parallel()

		gh := &scriptedGH{
			runs:      `[{"databaseId":42,"attempt":1,"headSha":"` + shaA + `","event":"push","headBranch":"rel/v1.0.0"}]`,
			artifacts: `{"total_count":1,"artifacts":[{"id":7,"name":"graphify-1","expired":true}]}`,
		}
		root := repoWithDecl(t)
		require.ErrorIs(t, fetch(t.Context(), root, testDecl, "rel/v1.0.0", newGH(gh), &bytes.Buffer{}), errNoRun)
		assert.False(t, calledDownload(gh.calls))
		assert.NoDirExists(t, filepath.Join(root, sharedDir))
	})

	t.Run("artifact が失効した実行を飛ばして前の実行を取得し、飛ばした実行を出す", func(t *testing.T) {
		t.Parallel()

		root := repoWithDecl(t)
		gh := &scriptedGH{
			runs: `[{"databaseId":43,"attempt":2,"headSha":"` + shaB + `","event":"push","headBranch":"rel/v1.0.0"},` +
				`{"databaseId":42,"attempt":1,"headSha":"` + shaA + `","event":"push","headBranch":"rel/v1.0.0"}]`,
			byRun:     map[string]string{artifactsPath(43): `{"total_count":1,"artifacts":[{"id":8,"name":"graphify-2","expired":true}]}`},
			artifacts: `{"total_count":1,"artifacts":[{"id":7,"name":"graphify-1","expired":false}]}`,
			shared:    shared,
		}
		var out bytes.Buffer
		require.NoError(t, fetch(t.Context(), root, testDecl, "rel/v1.0.0", newGH(gh), &out))
		assert.FileExists(t, filepath.Join(root, sharedDir, "7", graphFile))
		assert.Contains(t, out.String(), "飛ばした実行: 43 の試行 2（graphify-2 が無いか失効している）\n取得元: ")
	})

	t.Run("飛ばした実行を、新しい順にすべて、取得が落ちても出す", func(t *testing.T) {
		t.Parallel()

		run := func(id string) string {
			return `{"databaseId":` + id + `,"attempt":1,"headSha":"` + shaA + `","event":"push","headBranch":"rel/v1.0.0"}`
		}
		none := `{"total_count":0,"artifacts":[]}`
		boom := errors.New("download が落ちた")
		gh := &scriptedGH{
			runs:      `[` + run("44") + `,` + run("43") + `,` + run("42") + `]`,
			byRun:     map[string]string{artifactsPath(44): none, artifactsPath(43): none},
			artifacts: `{"total_count":1,"artifacts":[{"id":7,"name":"graphify-1","expired":false}]}`,
			dlErr:     boom,
		}
		var out bytes.Buffer
		require.ErrorIs(t, fetch(t.Context(), repoWithDecl(t), testDecl, "rel/v1.0.0", newGH(gh), &out), boom)
		assert.Equal(t, "飛ばした実行: 44 の試行 1（graphify-1 が無いか失効している）\n飛ばした実行: 43 の試行 1（graphify-1 が無いか失効している）\n", out.String())
	})

	t.Run("途中の実行の照会で落ちても、それまでに飛ばした実行を出す", func(t *testing.T) {
		t.Parallel()

		gh := &scriptedGH{
			runs: `[{"databaseId":43,"attempt":1,"headSha":"` + shaB + `","event":"push","headBranch":"rel/v1.0.0"},` +
				`{"databaseId":42,"attempt":1,"headSha":"` + shaA + `","event":"push","headBranch":"rel/v1.0.0"}]`,
			byRun:     map[string]string{artifactsPath(43): `{"total_count":0,"artifacts":[]}`},
			artifacts: `{"total_count":1,"artifacts":[{"id":7,"name":"graphify-1"}]}`,
		}
		var out bytes.Buffer
		require.ErrorIs(t, fetch(t.Context(), repoWithDecl(t), testDecl, "rel/v1.0.0", newGH(gh), &out), errBadResponse)
		assert.Equal(t, "飛ばした実行: 43 の試行 1（graphify-1 が無いか失効している）\n", out.String())
	})

	t.Run("最新の実行の照合に落ちたら、前の実行へ遡らない", func(t *testing.T) {
		t.Parallel()

		root := repoWithDecl(t)
		gh := &scriptedGH{
			runs: `[{"databaseId":43,"attempt":1,"headSha":"` + shaB + `","event":"push","headBranch":"rel/v1.0.0"},` +
				`{"databaseId":42,"attempt":1,"headSha":"` + shaA + `","event":"push","headBranch":"rel/v1.0.0"}]`,
			byRun:     map[string]string{artifactsPath(43): `{"total_count":1,"artifacts":[{"id":8,"name":"graphify-1","expired":false}]}`},
			artifacts: `{"total_count":1,"artifacts":[{"id":7,"name":"graphify-1","expired":false}]}`,
			shared:    shared,
		}
		require.ErrorIs(t, fetch(t.Context(), root, testDecl, "rel/v1.0.0", newGH(gh), &bytes.Buffer{}), errMismatch)
		assert.NoDirExists(t, filepath.Join(root, sharedDir, "7"))
		assert.NoDirExists(t, filepath.Join(root, sharedDir, "8"))
		noDownloadLeft(t, root)
	})

	mismatch := map[string]func(*provenance){
		"リポジトリ":       func(p *provenance) { p.Repository = "o/other" },
		"ブランチ":        func(p *provenance) { p.Branch = "main-line" },
		"実行の ID":      func(p *provenance) { p.RunID = 41 },
		"試行":          func(p *provenance) { p.RunAttempt = 2 },
		"生成元の commit": func(p *provenance) { p.SourceCommit, p.GraphCommit = shaB, shaB },
	}
	for name, change := range mismatch {
		t.Run(name+"が選んだ実行と違えば置かない", func(t *testing.T) {
			t.Parallel()

			root := repoWithDecl(t)
			m := shared
			change(&m)
			gh := &scriptedGH{
				runs:      `[{"databaseId":42,"attempt":1,"headSha":"` + shaA + `","event":"push","headBranch":"rel/v1.0.0"}]`,
				artifacts: `{"total_count":1,"artifacts":[{"id":7,"name":"graphify-1","expired":false}]}`,
				shared:    m,
			}
			require.ErrorIs(t, fetch(t.Context(), root, testDecl, "rel/v1.0.0", newGH(gh), &bytes.Buffer{}), errMismatch)
			assert.NoDirExists(t, filepath.Join(root, sharedDir, "7"))
			noDownloadLeft(t, root)
		})
	}

	t.Run("artifact に余分なファイルがあれば置かない", func(t *testing.T) {
		t.Parallel()

		root := repoWithDecl(t)
		gh := &scriptedGH{
			runs:      `[{"databaseId":42,"attempt":1,"headSha":"` + shaA + `","event":"push","headBranch":"rel/v1.0.0"}]`,
			artifacts: `{"total_count":1,"artifacts":[{"id":7,"name":"graphify-1","expired":false}]}`,
			shared:    shared,
			extra:     true,
		}
		require.ErrorIs(t, fetch(t.Context(), root, testDecl, "rel/v1.0.0", newGH(gh), &bytes.Buffer{}), errExtraFiles)
		assert.NoDirExists(t, filepath.Join(root, sharedDir, "7"))
		noDownloadLeft(t, root)
	})

	t.Run("artifact に問い合わせの cache のディレクトリがあっても置かない", func(t *testing.T) {
		t.Parallel()

		root := repoWithDecl(t)
		gh := &scriptedGH{
			runs:      `[{"databaseId":42,"attempt":1,"headSha":"` + shaA + `","event":"push","headBranch":"rel/v1.0.0"}]`,
			artifacts: `{"total_count":1,"artifacts":[{"id":7,"name":"graphify-1","expired":false}]}`,
			shared:    shared,
			cache:     true,
		}
		require.ErrorIs(t, fetch(t.Context(), root, testDecl, "rel/v1.0.0", newGH(gh), &bytes.Buffer{}), errExtraFiles)
		assert.NoDirExists(t, filepath.Join(root, sharedDir, "7"))
		noDownloadLeft(t, root)
	})

	okRun := `[{"databaseId":42,"attempt":1,"headSha":"` + shaA + `","event":"push","headBranch":"rel/v1.0.0"}]`
	okArt := `{"total_count":1,"artifacts":[{"id":7,"name":"graphify-1","expired":false}]}`

	listFailures := map[string]struct {
		artifacts string
		want      error
	}{
		"artifact を一意に決められなければ取得しない": {`{"total_count":2,"artifacts":[{"id":7,"name":"graphify-1","expired":false},{"id":9,"name":"graphify-1","expired":false}]}`, errAmbiguousArt},
		"artifact の一覧を読めなければ取得しない":   {`{"artifacts":[]}`, errBadResponse},
	}
	for name, tc := range listFailures {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			root := repoWithDecl(t)
			gh := &scriptedGH{runs: okRun, artifacts: tc.artifacts, shared: shared}
			require.ErrorIs(t, fetch(t.Context(), root, testDecl, "rel/v1.0.0", newGH(gh), &bytes.Buffer{}), tc.want)
			assert.False(t, calledDownload(gh.calls))
			assert.NoDirExists(t, filepath.Join(root, sharedDir))
		})
	}

	t.Run("artifact の取得の失敗をそのまま返し、一時ディレクトリを残さない", func(t *testing.T) {
		t.Parallel()

		root := repoWithDecl(t)
		boom := errors.New("download が落ちた")
		gh := &scriptedGH{runs: okRun, artifacts: okArt, dlErr: boom}
		require.ErrorIs(t, fetch(t.Context(), root, testDecl, "rel/v1.0.0", newGH(gh), &bytes.Buffer{}), boom)
		assert.NoDirExists(t, filepath.Join(root, sharedDir, "7"))
		noDownloadLeft(t, root)
	})

	t.Run("artifact の生成元の情報が壊れていれば置かない", func(t *testing.T) {
		t.Parallel()

		root := repoWithDecl(t)
		gh := &scriptedGH{runs: okRun, artifacts: okArt, rawProv: `{"version":2}`}
		require.ErrorIs(t, fetch(t.Context(), root, testDecl, "rel/v1.0.0", newGH(gh), &bytes.Buffer{}), errBadProvenance)
		assert.NoDirExists(t, filepath.Join(root, sharedDir, "7"))
		noDownloadLeft(t, root)
	})

	fields, err := provenanceFields()
	require.NoError(t, err)

	// 版と生成時刻は、独立した値と照らさない。形だけを確かめるので、形に合わない値にする。
	wrong := map[string]any{
		"version": 3, "repository": "o/other", "branch": "main-line", "workflow": "other.yaml", "runId": 41, "runAttempt": 2,
		"sourceCommit": shaB, "graphCommit": shaB, "graphifyVersion": "x", "generatedAt": "x",
		"promptPin": "x", "semanticCommit": shaA, "semanticDiffBaseCommit": shaA,
	}
	require.Equal(t, fields, slices.Sorted(maps.Keys(wrong)), "どの欄にも違う値を用意する")

	for field, value := range wrong {
		t.Run(field+" だけが違う成果物は置かない", func(t *testing.T) {
			t.Parallel()

			m := provFields(t)
			m[field] = value
			prov, err := json.Marshal(m)
			require.NoError(t, err)

			root := repoWithDecl(t)
			gh := &scriptedGH{runs: okRun, artifacts: okArt, rawProv: string(prov)}
			err = fetch(t.Context(), root, testDecl, "rel/v1.0.0", newGH(gh), &bytes.Buffer{})
			require.Error(t, err)
			assert.True(t, errors.Is(err, errBadProvenance) || errors.Is(err, errMismatch), "%v", err)
			assert.NoDirExists(t, filepath.Join(root, sharedDir, "7"))
			noDownloadLeft(t, root)
		})
	}

	t.Run("同じ artifact を取り直しても成功する", func(t *testing.T) {
		t.Parallel()

		root := repoWithDecl(t)
		gh := &scriptedGH{runs: okRun, artifacts: okArt, shared: shared}
		require.NoError(t, fetch(t.Context(), root, testDecl, "rel/v1.0.0", newGH(gh), &bytes.Buffer{}))
		require.NoError(t, fetch(t.Context(), root, testDecl, "rel/v1.0.0", newGH(gh), &bytes.Buffer{}))
		noDownloadLeft(t, root)
	})

	t.Run("置き場に違う中身があれば上書きせずに落とす", func(t *testing.T) {
		t.Parallel()

		root := repoWithDecl(t)
		target := filepath.Join(root, sharedDir, "7")
		require.NoError(t, writeShared(target, []byte(graphAt(shaB)), provAt(shaB)))

		gh := &scriptedGH{runs: okRun, artifacts: okArt, shared: shared}
		require.ErrorIs(t, fetch(t.Context(), root, testDecl, "rel/v1.0.0", newGH(gh), &bytes.Buffer{}), errStale)

		got, err := readShared(target)
		require.NoError(t, err)
		assert.Equal(t, shaB, got.SourceCommit)
		noDownloadLeft(t, root)
	})

	t.Run("PR の無いブランチは origin の追跡先の公開ブランチから取得する", func(t *testing.T) {
		t.Parallel()

		root := repoWithDecl(t)
		gh := &scriptedGH{prs: `[]`, runs: okRun, artifacts: okArt, shared: shared}
		g := github{git: scriptedGit("feature/a", "rel/v1.0.0"), gh: gh.run}
		require.NoError(t, fetch(t.Context(), root, testDecl, "", g, &bytes.Buffer{}))
		assert.FileExists(t, filepath.Join(root, sharedDir, "7", graphFile))
	})

	t.Run("origin を読めなければ何も照会しない", func(t *testing.T) {
		t.Parallel()

		gh := &scriptedGH{}
		g := github{git: (&fakeCommand{out: "/srv/git/r.git\n"}).run, gh: gh.run}
		require.ErrorIs(t, fetch(t.Context(), repoWithDecl(t), testDecl, "rel/v1.0.0", g, &bytes.Buffer{}), errOrigin)
		assert.Empty(t, gh.calls)
	})

	t.Run("取得元を決められなければ gh の実行の照会へ進まない", func(t *testing.T) {
		t.Parallel()

		gh := &scriptedGH{prs: `[]`}
		g := github{git: scriptedGit("feature/a", ""), gh: gh.run}
		require.ErrorIs(t, fetch(t.Context(), repoWithDecl(t), testDecl, "", g, &bytes.Buffer{}), errUnresolved)
		require.Len(t, gh.calls, 1)
		assert.Equal(t, "pr", gh.calls[0][0], "PR を照会したあと、実行の照会へ進まない")
	})

	t.Run("置いた生成元の情報は JSON として読み戻せる", func(t *testing.T) {
		t.Parallel()

		root := repoWithDecl(t)
		gh := &scriptedGH{
			runs:      `[{"databaseId":42,"attempt":1,"headSha":"` + shaA + `","event":"push","headBranch":"rel/v1.0.0"}]`,
			artifacts: `{"total_count":1,"artifacts":[{"id":9,"name":"graphify-1","expired":false}]}`,
			shared:    shared,
		}
		require.NoError(t, fetch(t.Context(), root, testDecl, "rel/v1.0.0", newGH(gh), &bytes.Buffer{}))

		data, err := os.ReadFile(filepath.Join(root, sharedDir, "9", provenanceFile)) //nolint:gosec // テストの一時ファイル
		require.NoError(t, err)

		var got provenance
		require.NoError(t, json.Unmarshal(data, &got))
		assert.Equal(t, shared, got)
	})
}
