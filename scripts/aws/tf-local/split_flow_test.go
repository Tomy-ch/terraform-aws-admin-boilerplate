package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/tfoutput"
)

// flowOutputs は、GITHUB_STEP_SUMMARY と GITHUB_OUTPUT を一時のディレクトリに向けた deps と、その2つの path を返します。
func flowOutputs(t *testing.T) (deps, string, string) {
	t.Helper()
	dir := t.TempDir()
	summary, output := filepath.Join(dir, "summary.md"), filepath.Join(dir, "output.txt")

	return deps{environ: []string{"GITHUB_STEP_SUMMARY=" + summary, "GITHUB_OUTPUT=" + output}, stderr: &bytes.Buffer{}}, summary, output
}

// readOptional は、path の中身を返します。無ければ空文字。
func readOptional(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return ""
	}
	require.NoError(t, err)

	return string(raw)
}

// savedState は、path に保存された state の JSON を読み戻します。
func savedState(t *testing.T, path string) ciState {
	t.Helper()
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	var s ciState
	require.NoError(t, json.Unmarshal(raw, &s))

	return s
}

func Test_removeStale(t *testing.T) {
	t.Parallel()

	t.Run("在るファイルを消し、無いファイルは飛ばす", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		present := filepath.Join(dir, "out.txt")
		require.NoError(t, os.WriteFile(present, []byte("x"), 0o600))
		require.NoError(t, removeStale(present, filepath.Join(dir, "missing.json")))
		assert.NoFileExists(t, present)
	})

	t.Run("消せなければ errCIState", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		nonEmpty := filepath.Join(dir, "sub")
		require.NoError(t, os.MkdirAll(filepath.Join(nonEmpty, "child"), 0o700))
		require.ErrorIs(t, removeStale(nonEmpty), errCIState)
	})
}

func Test_ciStateKey(t *testing.T) {
	t.Parallel()

	env := []string{"GITHUB_RUN_ID=12", "GITHUB_RUN_ATTEMPT=1", "CI_PR=7"}

	t.Run("plan は Pull Request の key を返す", func(t *testing.T) {
		t.Parallel()
		got, err := ciStateKey(deps{environ: env}, ciModePlan, "admin", "admin-identity")
		require.NoError(t, err)
		assert.Equal(t, tfoutput.PrefixPR+"7/"+tfoutput.ObjectName("12", "1", "admin-identity"), got)
	})

	t.Run("apply は apply の key を返す", func(t *testing.T) {
		t.Parallel()
		got, err := ciStateKey(deps{environ: env}, ciModeApply, "admin", "admin-identity")
		require.NoError(t, err)
		assert.Equal(t, tfoutput.PrefixApply+tfoutput.ObjectName("12", "1", "admin-identity"), got)
	})

	t.Run("drift で分岐の宣言を読めなければ errDriftTarget", func(t *testing.T) {
		t.Parallel()
		_, err := ciStateKey(deps{environ: env, root: t.TempDir()}, ciModeDrift, "admin", "admin-identity")
		require.ErrorIs(t, err, errDriftTarget)
	})

	t.Run("知らない mode は空を返す", func(t *testing.T) {
		t.Parallel()
		got, err := ciStateKey(deps{environ: env}, "unknown", "admin", "admin-identity")
		require.NoError(t, err)
		assert.Empty(t, got)
	})
}

func Test_applyGate(t *testing.T) {
	t.Parallel()

	ready := func() ciState {
		return ciState{Mode: ciModeApply, Done: []string{stagePrepare, stagePolicy}}
	}

	t.Run("前の段が終わった apply は、limit をそのまま返して進む", func(t *testing.T) {
		t.Parallel()
		s := ready()
		limit, skip, err := applyGate(&s, deps{}, filepath.Join(t.TempDir(), "state.json"), applyTimeout, false)
		require.NoError(t, err)
		assert.Empty(t, skip)
		assert.Equal(t, applyTimeout, limit)
	})

	t.Run("plan の入口は errUsage", func(t *testing.T) {
		t.Parallel()
		s := ready()
		s.Mode = ciModePlan
		_, _, err := applyGate(&s, deps{}, filepath.Join(t.TempDir(), "state.json"), applyTimeout, false)
		require.ErrorIs(t, err, errUsage)
	})

	t.Run("Policy の段が終わっていなければ、理由の文を返して止める", func(t *testing.T) {
		t.Parallel()
		s := ready()
		s.Done = []string{stagePrepare}
		_, skip, err := applyGate(&s, deps{}, filepath.Join(t.TempDir(), "state.json"), applyTimeout, false)
		require.NoError(t, err)
		assert.Equal(t, "前の段が終わっていないので apply しません", skip)
	})

	t.Run("やり直しの間の state に、やり直しでない apply を当てれば errRetryRefused", func(t *testing.T) {
		t.Parallel()
		s := ready()
		s.Retry = retryArmed
		_, _, err := applyGate(&s, deps{}, filepath.Join(t.TempDir(), "state.json"), applyTimeout, false)
		require.ErrorIs(t, err, errRetryRefused)
		assert.Equal(t, retryRefused, s.Retry)
	})
}

func Test_keepApplied(t *testing.T) {
	t.Parallel()

	t.Run("終了コード 0 なら、失敗の種類を applied にした state を残す", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "state.json")
		s := ciState{Mode: ciModeApply, Stage: stageApply, Retry: retryArmed}
		require.NoError(t, keepApplied(&s, path, 0, true))
		assert.True(t, s.Applied)
		assert.Equal(t, "applied", s.Stage)
		assert.Equal(t, retryDone, s.Retry)
		saved := savedState(t, path)
		assert.True(t, saved.Applied)
		assert.Equal(t, "applied", saved.Stage)
		assert.Equal(t, retryDone, saved.Retry)
	})

	t.Run("やり直しでなければ、やり直しの状態を変えずに残す", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "state.json")
		s := ciState{Mode: ciModeApply, Stage: stageApply, Retry: retryArmed}
		require.NoError(t, keepApplied(&s, path, 0, false))
		saved := savedState(t, path)
		assert.True(t, saved.Applied)
		assert.Equal(t, "applied", saved.Stage)
		assert.Equal(t, retryArmed, saved.Retry)
	})

	t.Run("終了コードが 0 でなければ、何も変えず書かない", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "state.json")
		s := ciState{Mode: ciModeApply, Stage: stageApply}
		require.NoError(t, keepApplied(&s, path, 1, false))
		assert.False(t, s.Applied)
		assert.Equal(t, stageApply, s.Stage)
		assert.NoFileExists(t, path)
	})
}

func Test_applyDiagnose(t *testing.T) {
	t.Parallel()

	stream := `{"type":"diagnostic","diagnostic":{"severity":"error","summary":"boom"}}` + "\n"

	t.Run("apply が書いた区間だけから診断を組み、全文を返す", func(t *testing.T) {
		t.Parallel()
		out := filepath.Join(t.TempDir(), "out.txt")
		before := []byte("header\n")
		require.NoError(t, os.WriteFile(out, append(append([]byte{}, before...), stream...), 0o600))
		s := ciState{Out: out, Root: "admin-identity", Diag: []string{"初回"}}
		var w bytes.Buffer
		got, err := applyDiagnose(&s, &w, before, 1, false)
		require.NoError(t, err)
		assert.Equal(t, string(before)+stream, string(got))
		assert.NotContains(t, s.Diag, "初回", "やり直しでなければ前の診断を置き換える")
		assert.NotEmpty(t, s.Diag)
		assert.Equal(t, strings.Join(s.Diag, "\n")+"\n", w.String())
	})

	t.Run("やり直しの診断は前の記録の後に足す", func(t *testing.T) {
		t.Parallel()
		out := filepath.Join(t.TempDir(), "out.txt")
		require.NoError(t, os.WriteFile(out, []byte(stream), 0o600))
		s := ciState{Out: out, Root: "admin-identity", Diag: []string{"初回"}}
		_, err := applyDiagnose(&s, &bytes.Buffer{}, nil, 1, true)
		require.NoError(t, err)
		assert.Equal(t, "初回", s.Diag[0])
		assert.Greater(t, len(s.Diag), 1)
	})

	t.Run("全文が前の区間より短ければ errCIState", func(t *testing.T) {
		t.Parallel()
		out := filepath.Join(t.TempDir(), "out.txt")
		require.NoError(t, os.WriteFile(out, []byte("x"), 0o600))
		s := ciState{Out: out}
		_, err := applyDiagnose(&s, &bytes.Buffer{}, []byte("longer"), 1, false)
		require.ErrorIs(t, err, errCIState)
	})
}

func Test_applyFailed(t *testing.T) {
	t.Parallel()

	t.Run("打ち切りは errApplyTimeout で、失敗の種類を残す", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "state.json")
		s := ciState{Mode: ciModeApply}
		require.ErrorIs(t, applyFailed(&s, path, applyTimedOut, "timeout", false), errApplyTimeout)
		assert.Equal(t, "timeout", s.Stage)
		assert.True(t, s.Established)
		saved := savedState(t, path)
		assert.Equal(t, "timeout", saved.Stage)
		assert.True(t, saved.Established)
		assert.Empty(t, saved.Retry)
	})

	t.Run("やり直しの lock の失敗は初回の apply の失敗として残し、errApplyFailed", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "state.json")
		s := ciState{Mode: ciModeApply, Retry: retryArmed}
		require.ErrorIs(t, applyFailed(&s, path, 1, "lock", true), errApplyFailed)
		assert.Equal(t, stageApply, s.Stage)
		assert.Equal(t, retryFailed, s.Retry)
		assert.Contains(t, s.Diag, retryRecordPrefix+"2回目の apply も失敗しました")
		saved := savedState(t, path)
		assert.Equal(t, stageApply, saved.Stage)
		assert.Equal(t, retryFailed, saved.Retry)
		assert.True(t, saved.Established)
		assert.Contains(t, saved.Diag, retryRecordPrefix+"2回目の apply も失敗しました")
	})

	t.Run("やり直しの打ち切りは、打ち切りの種類のまま残し、errApplyTimeout", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "state.json")
		s := ciState{Mode: ciModeApply, Retry: retryArmed}
		require.ErrorIs(t, applyFailed(&s, path, applyTimedOut, "timeout", true), errApplyTimeout)
		saved := savedState(t, path)
		assert.Equal(t, "timeout", saved.Stage)
		assert.Equal(t, retryFailed, saved.Retry)
		assert.True(t, saved.Established)
	})
}

func Test_settleRetry(t *testing.T) {
	t.Parallel()

	t.Run("やり直しの途中で落ちた段は、初回の apply の失敗にする", func(t *testing.T) {
		t.Parallel()
		s := ciState{Retry: retryWaited, Stage: stagePlan}
		settleRetry(&s)
		assert.Equal(t, stageApply, s.Stage)
		assert.True(t, s.Established)
		assert.Equal(t, []string{retryRecordPrefix + "やり直しの途中で " + stagePlan + " の段が落ちました"}, s.Diag)
	})

	t.Run("適用に届いていれば変えない", func(t *testing.T) {
		t.Parallel()
		s := ciState{Retry: retryArmed, Applied: true, Stage: stagePlan}
		settleRetry(&s)
		assert.Equal(t, stagePlan, s.Stage)
		assert.False(t, s.Established)
	})

	t.Run("やり直しの間でなければ変えない", func(t *testing.T) {
		t.Parallel()
		s := ciState{Retry: retryDone}
		settleRetry(&s)
		assert.Empty(t, s.Stage)
	})
}

func Test_ciFinishFailure(t *testing.T) {
	t.Parallel()

	t.Run("apply の入口は failure に種類を書き、job summary に失敗の段を書く", func(t *testing.T) {
		t.Parallel()
		d, summary, output := flowOutputs(t)
		s := ciState{Mode: ciModeApply, Root: "admin-identity", Stage: stagePlan, Established: true, Done: []string{stageUpload}}
		require.ErrorIs(t, ciFinishFailure(s, d), errCIFailed)
		assert.Equal(t, "failure="+stagePlan+"\n", readOptional(t, output))
		assert.Contains(t, readOptional(t, summary), "失敗の段: "+stagePlan)
	})

	t.Run("判定に届いていなければ errCINotEstablished で、plan の入口は failure を書かない", func(t *testing.T) {
		t.Parallel()
		d, _, output := flowOutputs(t)
		s := ciState{Mode: ciModePlan, Root: "admin-identity", Stage: stageInit}
		err := ciFinishFailure(s, d)
		require.ErrorIs(t, err, errCINotEstablished)
		assert.Empty(t, readOptional(t, output))
	})
}

func Test_ciFinishSummary(t *testing.T) {
	t.Parallel()

	t.Run("apply の入口は job summary と outputs の plan を書く", func(t *testing.T) {
		t.Parallel()
		d, summary, output := flowOutputs(t)
		s := ciState{Mode: ciModeApply, Root: "admin-identity", Summary: "要約", Changes: []string{"<a>"}}
		require.NoError(t, ciFinishSummary(s, d))
		got := readOptional(t, summary)
		assert.Contains(t, got, "apply が終わりました")
		assert.Contains(t, got, "&lt;a&gt;", "変更の一覧は escape する")
		assert.Equal(t, "plan=要約\n", readOptional(t, output))
	})

	t.Run("plan の入口は outputs を書かない", func(t *testing.T) {
		t.Parallel()
		d, summary, output := flowOutputs(t)
		s := ciState{Mode: ciModePlan, Root: "admin-identity", Summary: "要約"}
		require.NoError(t, ciFinishSummary(s, d))
		got := readOptional(t, summary)
		assert.True(t, strings.HasPrefix(got, "### admin-identity\n\n要約\n\n"), got)
		assert.NotContains(t, got, "apply が終わりました")
		assert.Empty(t, readOptional(t, output))
	})

	t.Run("apply の入口で job summary を書けなければ、outputs に plan と失敗の種類 applied を書いて errCIOutput", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		output := filepath.Join(dir, "output.txt")
		d := deps{environ: []string{"GITHUB_STEP_SUMMARY=" + dir, "GITHUB_OUTPUT=" + output}, stderr: &bytes.Buffer{}}
		require.ErrorIs(t, ciFinishSummary(ciState{Mode: ciModeApply, Root: "admin-identity", Summary: "要約"}, d), errCIOutput)
		assert.Equal(t, "plan=要約\nfailure=applied\n", readOptional(t, output))
	})

	t.Run("apply の入口で outputs も書けなければ、失敗の種類を書けなかった誤りも併せて errCIOutput", func(t *testing.T) {
		t.Parallel()
		summary, output := t.TempDir(), t.TempDir()
		d := deps{environ: []string{"GITHUB_STEP_SUMMARY=" + summary, "GITHUB_OUTPUT=" + output}, stderr: &bytes.Buffer{}}
		err := ciFinishSummary(ciState{Mode: ciModeApply, Root: "admin-identity"}, d)
		require.ErrorIs(t, err, errCIOutput)
		assert.Equal(t, 1, strings.Count(err.Error(), summary), err.Error())
		assert.Equal(t, 2, strings.Count(err.Error(), output), "plan と failure=applied の追記の誤りがどちらも残る: %v", err)
	})
}
