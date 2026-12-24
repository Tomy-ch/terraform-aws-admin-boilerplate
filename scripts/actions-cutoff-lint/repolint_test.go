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

// repoLintFile は、部分を持つ検査 repo-lint の workflow の、scripts/actions-cutoff-lint からの位置。
const repoLintFile = "../../.github/workflows/repo-lint.yaml"

// selectionRef は、選びの欄の式から部分の字面を取る。
var selectionRef = regexp.MustCompile(`^\$\{\{ \(inputs\.selected == '' \|\| contains\(fromJSON\(inputs\.selected\), '([^']+)'\)\) && 'selected' \|\| 'unselected' \}\}$`)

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

// evalSelection は、選びの欄 sel を、入力 selected の値 input で GitHub Actions の式として評価した結果を返します。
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

func Test_repoLintJudge(t *testing.T) {
	t.Parallel()
	script, rows := repoLintJudge(t)
	require.NotEmpty(t, rows)

	t.Run("全部を走らせる呼び手（入力が空）では、どの step も選ばれる", func(t *testing.T) {
		t.Parallel()
		// gate でない呼び手は selected を渡さず、pr-gate は changes が落ちると空を渡す。
		for _, r := range rows {
			assert.Equal(t, "selected", evalSelection(t, r.sel, ""), r.name)
		}
		ok, out := runJudge(t, script, rows, "", ran)
		assert.True(t, ok, out)
	})

	t.Run("入力が空で、1つの step でも走らなければ落とす", func(t *testing.T) {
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
