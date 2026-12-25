package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

// repoLintFile は、部分を持つ検査 repo-lint の workflow の、scripts/workflow/actions-cutoff-lint からの位置。
const repoLintFile = "../../../.github/workflows/repo-lint.yaml"

// selectionRef は、選びの欄の式から部分の字面を取る。
var selectionRef = regexp.MustCompile(`^\$\{\{ \(needs\.select\.outputs\.run == '' \|\| contains\(fromJSON\(needs\.select\.outputs\.run\), '([^']+)'\)\) && 'selected' \|\| 'unselected' \}\}$`)

// judgeRow は、実物の RESULTS の1行。value は結果の欄の、sel は選びの欄の字面。
type judgeRow struct{ name, value, sel string }

// stepRun は、step の outcome と、出力の status（書かなければ空）。
type stepRun struct{ outcome, status string }

// repoLintJudge は、実物の repo-lint の判定の step の run と、RESULTS の行を返します。
func repoLintJudge(t *testing.T) (string, []judgeRow) {
	t.Helper()
	raw, err := os.ReadFile(repoLintFile)
	require.NoError(t, err)
	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal(raw, &doc))
	jobs := mapValue(doc.Content[0], "jobs")
	job := mapValue(jobs, "repo-lint")
	steps := mapValue(job, "steps")
	require.NotNil(t, steps)
	for _, st := range steps.Content {
		if scalar(st, "name") != judgeStep {
			continue
		}
		env := mapValue(st, "env")
		var rows []judgeRow
		for _, l := range strings.Split(scalar(env, resultsEnv), "\n") {
			if l = strings.TrimSpace(l); l == "" {
				continue
			}
			name, rest, _ := strings.Cut(l, " ")
			value, sel := splitResult(rest)
			rows = append(rows, judgeRow{name, value, sel})
		}
		return scalar(st, "run"), rows
	}
	t.Fatal("repo-lint に判定の step がありません")
	return "", nil
}

// evalSelection は、選びの欄 sel を、選びの値 input で GitHub Actions の式として評価した結果を返します。
func evalSelection(t *testing.T, sel, input string) string {
	t.Helper()
	if sel == "selected" {
		return sel
	}
	m := selectionRef.FindStringSubmatch(sel)
	require.NotNil(t, m, "選びの欄 %q を読めません", sel)
	if input == "" {
		return "selected"
	}
	var picked []string
	require.NoError(t, json.Unmarshal([]byte(input), &picked))
	if slices.Contains(picked, m[1]) {
		return "selected"
	}
	return "unselected"
}

// evalResult は、結果の欄 value を、step の outcome と出力の status で GitHub Actions の式として評価した結果を返します。
func evalResult(t *testing.T, value string, st stepRun) string {
	t.Helper()
	_, kind, ok := resultRef(value)
	require.True(t, ok, "結果の欄 %q を読めません", value)
	orMissing := func(v string) string {
		if v == "" {
			return "missing"
		}
		return v
	}
	switch kind {
	case kindStatus:
		return orMissing(st.status)
	case kindSkipStatus:
		if st.outcome == "skipped" {
			return "skipped"
		}
		return orMissing(st.status)
	case kindSkipSuccess:
		if st.outcome == "skipped" {
			return "success"
		}
	}
	return st.outcome
}

// runJudge は、実物の判定の run を、行ごとの step の結果 step と入力 input で、実物の結果の欄と選びの欄を評価して bash に
// 走らせ、終了コードが 0 かを返します。
func runJudge(t *testing.T, script string, rows []judgeRow, input string, step func(judgeRow, string) stepRun) (bool, string) {
	t.Helper()
	var b strings.Builder
	for _, r := range rows {
		sel := evalSelection(t, r.sel, input)
		b.WriteString(r.name + " " + evalResult(t, r.value, step(r, sel)) + " " + sel + "\n")
	}
	summary := filepath.Join(t.TempDir(), "summary")
	cmd := exec.CommandContext(t.Context(), "bash", "-e", "-c", script)
	cmd.Env = append(os.Environ(), "RESULTS="+b.String(), "GITHUB_STEP_SUMMARY="+summary)
	out, err := cmd.CombinedOutput()
	return err == nil, string(out)
}

// ran は、選ばれた step が走って通り（status を書く step は success を書く）、選ばれなかった step が飛んだ（status は空）
// run の結果。
func ran(_ judgeRow, sel string) stepRun {
	if sel == "selected" {
		return stepRun{"success", "success"}
	}
	return stepRun{"skipped", ""}
}

// runRaw は、実物の判定の run を、RESULTS の本文 results のまま bash に走らせ、終了コードが 0 かと出力を返します。
func runRaw(t *testing.T, script, results string) (bool, string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "bash", "-e", "-c", script)
	cmd.Env = append(os.Environ(), "RESULTS="+results, "GITHUB_STEP_SUMMARY="+filepath.Join(t.TempDir(), "summary"))
	out, err := cmd.CombinedOutput()
	return err == nil, string(out)
}

// callerWith は、.github/workflows の各 workflow で repo-lint.yaml を呼ぶ job の、with: の selected の値（無ければ空）を
// `<ファイル名>:<job id>` ごとに返します。
func callerWith(t *testing.T) map[string]string {
	t.Helper()
	entries, err := os.ReadDir("../../../.github/workflows")
	require.NoError(t, err)
	out := map[string]string{}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".yaml") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join("../../../.github/workflows", e.Name())) //nolint:gosec // リポジトリの中の固定のディレクトリ
		require.NoError(t, err)
		var doc yaml.Node
		require.NoError(t, yaml.Unmarshal(raw, &doc), e.Name())
		jobs := mapValue(doc.Content[0], "jobs")
		if jobs == nil {
			continue
		}
		for i := 1; i < len(jobs.Content); i += 2 {
			job := jobs.Content[i]
			if scalar(job, "uses") != "./.github/workflows/repo-lint.yaml" {
				continue
			}
			out[e.Name()+":"+jobs.Content[i-1].Value] = scalar(mapValue(job, "with"), "selected")
		}
	}
	return out
}

func Test_repoLintCallers(t *testing.T) {
	t.Parallel()
	got := callerWith(t)
	files := map[string]bool{}
	for key := range got {
		files[strings.SplitN(key, ":", 2)[0]] = true
	}
	require.NotEmpty(t, files, "repo-lint を呼ぶ workflow を見つけられません")
	for key, v := range got {
		assert.Empty(t, v, "%s は selected を渡さず、全部の部分を走らせる", key)
	}
	assert.Contains(t, got, "scheduled-verify.yaml:call-repo-lint")
}

// stepSelectionIDs は、workflow raw の job repo-lint の、id を持つ step のうち、入力 input と準備の成功で if: の選びが真になる
// step の id を返します。選びの式を持たない step は選ぶ。判定の step より後ろの step は、判定の対象ではないので含めない。
func stepSelectionIDs(t *testing.T, raw []byte, input string) []string {
	t.Helper()
	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal(raw, &doc))
	steps := mapValue(mapValue(mapValue(doc.Content[0], "jobs"), "repo-lint"), "steps")
	var out []string
	started := false
	for _, st := range steps.Content {
		id := scalar(st, "id")
		if id == setupID {
			started = true
			continue
		}
		if scalar(st, "name") == judgeStep {
			break
		}
		if !started || id == "" {
			continue
		}
		cond := scalar(st, "if")
		m := stepSelection.FindString(cond)
		if m != "" {
			// if: を選びの式のほかは準備の成功と取り消しの無さで真になる決まった形に限るので、選びの式だけで評価できる。
			require.Equal(t, partPrefix+m, strings.TrimPrefix(cond, guard+" && "), "step %s の if: が決まった形ではありません", id)
		}
		if m == "" || evalSelection(t, "${{ "+m+" && 'selected' || 'unselected' }}", input) == "selected" {
			out = append(out, id)
		}
	}
	return out
}

func Test_repoLintJudge_selection(t *testing.T) {
	t.Parallel()
	_, rows := repoLintJudge(t)
	require.NotEmpty(t, rows)

	t.Run("選びが空なら、検査の step の if: の選びがどれも真で、その集合が RESULTS の行と一致する", func(t *testing.T) {
		t.Parallel()
		raw, err := os.ReadFile(repoLintFile)
		require.NoError(t, err)
		ids := stepSelectionIDs(t, raw, "")
		var refs []string
		for _, r := range rows {
			ref, _, ok := resultRef(r.value)
			require.True(t, ok, r.value)
			refs = append(refs, ref)
		}
		assert.ElementsMatch(t, refs, ids)
		assert.Equal(t, []string{"clean-tree"}, stepSelectionIDs(t, raw, `["repo-lint"]`), "部分を1つも名指さない入力では、選びを持たない step だけが残る")
	})

}

func Test_stepSelectionIDs(t *testing.T) {
	t.Parallel()

	t.Run("準備の step より前と、判定の step より後ろの、id を持つ step は数えない", func(t *testing.T) {
		t.Parallel()
		src := "jobs:\n  repo-lint:\n    steps:\n      - id: before\n      - id: " + setupID + "\n      - id: one\n      - run: x\n      - name: " + judgeStep + "\n      - id: after\n"
		assert.Equal(t, []string{"one"}, stepSelectionIDs(t, []byte(src), ""))
	})
}

func Test_repoLintJudge_raw(t *testing.T) {
	t.Parallel()
	script, rows := repoLintJudge(t)
	require.NotEmpty(t, rows)

	t.Run("RESULTS が空なら落とす", func(t *testing.T) {
		t.Parallel()
		ok, out := runRaw(t, script, "\n")
		assert.False(t, ok, out)
		assert.Contains(t, out, "判定する step が1つもありません")
	})

	t.Run("選びの欄を読めない行を落とす", func(t *testing.T) {
		t.Parallel()
		ok, out := runRaw(t, script, "actions-lint success selected\nmd-lint success maybe\nclean-tree success selected\n")
		assert.False(t, ok, out)
		assert.Contains(t, out, "success でない step: md-lint")
	})

}

func Test_repoLintJudge_allSelected(t *testing.T) {
	t.Parallel()
	script, rows := repoLintJudge(t)
	require.NotEmpty(t, rows)

	t.Run("全部を走らせる呼び手（選びが空）では、どの step も選ばれる", func(t *testing.T) {
		t.Parallel()
		for _, r := range rows {
			assert.Equal(t, "selected", evalSelection(t, r.sel, ""), r.name)
		}
		ok, out := runJudge(t, script, rows, "", ran)
		assert.True(t, ok, out)
	})

	t.Run("選びが空で、1つの step でも走らなければ落とす", func(t *testing.T) {
		t.Parallel()
		for _, skip := range rows {
			ok, out := runJudge(t, script, rows, "", func(r judgeRow, sel string) stepRun {
				if r == skip {
					return stepRun{"skipped", ""}
				}
				return ran(r, sel)
			})
			assert.False(t, ok, "%s を飛ばしても緑になった: %s", skip.name, out)
		}
	})

}

func Test_repoLintJudge_partial(t *testing.T) {
	t.Parallel()
	script, rows := repoLintJudge(t)
	require.NotEmpty(t, rows)

	t.Run("選んだ部分だけが走り、他を選ばずに飛ばした run を通す", func(t *testing.T) {
		t.Parallel()
		ok, out := runJudge(t, script, rows, `["repo-lint","repo-lint:actions-lint","repo-lint:md-lint","repo-lint:hygiene"]`, ran)
		assert.True(t, ok, out)
	})

	t.Run("選びが壊れて部分が1つも選ばれなければ落とす", func(t *testing.T) {
		t.Parallel()
		ok, out := runJudge(t, script, rows, `["repo-lint"]`, ran)
		assert.False(t, ok, out)
		assert.Contains(t, out, "選ばれた部分の step が1つもありません")
	})

	t.Run("選びが空で1つの step が飛べば、その step の名前で落とす", func(t *testing.T) {
		t.Parallel()
		ok, out := runJudge(t, script, rows, "", func(r judgeRow, sel string) stepRun {
			if r.name == "tidy-check" {
				return stepRun{"skipped", ""}
			}
			return ran(r, sel)
		})
		assert.False(t, ok, out)
		assert.Contains(t, out, "success でない step: tidy-check")
	})

}

func Test_repoLintJudge_failure(t *testing.T) {
	t.Parallel()
	script, rows := repoLintJudge(t)
	require.NotEmpty(t, rows)

	t.Run("選ばれた step の失敗を落とす", func(t *testing.T) {
		t.Parallel()
		ok, out := runJudge(t, script, rows, `["repo-lint:md-lint"]`, func(r judgeRow, sel string) stepRun {
			if r.name == "adr-lint" {
				return stepRun{"failure", ""}
			}
			return ran(r, sel)
		})
		assert.False(t, ok, out)
		assert.Contains(t, out, "adr-lint")
	})

	t.Run("選ばれなかった step が skipped でも success でもなければ落とす", func(t *testing.T) {
		t.Parallel()
		ok, out := runJudge(t, script, rows, `["repo-lint:md-lint"]`, func(r judgeRow, sel string) stepRun {
			if r.name == "typos" {
				return stepRun{"failure", ""}
			}
			return ran(r, sel)
		})
		assert.False(t, ok, out)
	})

	t.Run("選ばれて走った step が status に failure を書けば、step が success でも落とす", func(t *testing.T) {
		t.Parallel()
		ok, out := runJudge(t, script, rows, "", func(r judgeRow, sel string) stepRun {
			if r.name == "docker-lint" {
				return stepRun{"success", "failure"}
			}
			return ran(r, sel)
		})
		assert.False(t, ok, out)
		assert.Contains(t, out, "docker-lint")
	})

	t.Run("選ばれて走った step が status を書かずに終われば落とす", func(t *testing.T) {
		t.Parallel()
		ok, out := runJudge(t, script, rows, "", func(r judgeRow, sel string) stepRun {
			if r.name == "docker-lint" {
				return stepRun{"success", ""}
			}
			return ran(r, sel)
		})
		assert.False(t, ok, out)
	})

}
