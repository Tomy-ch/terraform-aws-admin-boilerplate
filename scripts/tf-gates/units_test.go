package main

import (
	"bytes"
	"context"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/toolrun/tooltest"
	"terraform-aws-boilerplate/scripts/lib/unitresult"
)

// shCmds は、名前ごとに sh -c で走らせる本文を持つ対象を作る。本文の無い対象は、起動できない道具になる。
func shCmds(t *testing.T, bodies map[string]string, names ...string) ([]target, func(target) *exec.Cmd) {
	t.Helper()
	base := t.TempDir()
	targets := make([]target, 0, len(names))
	for _, n := range names {
		targets = append(targets, target{rel: n, path: filepath.Join(base, n)})
	}

	return targets, func(tg target) *exec.Cmd {
		body, ok := bodies[tg.rel]
		if !ok {
			return tooltest.Missing(context.Background(), base, nil, stepTest)
		}

		return exec.CommandContext(context.Background(), "/bin/sh", "-c", body) //nolint:gosec // G204: 本文はテストの固定の文字列
	}
}

func Test_runEachStatus(t *testing.T) {
	t.Parallel()

	t.Run("0 で終わった対象は Success、落ちた対象は Failure を、targets の順に返す", func(t *testing.T) {
		t.Parallel()
		targets, cmdOf := shCmds(t, map[string]string{"a": "exit 0", "b": "exit 1", "c": "exit 0"}, "a", "b", "c")
		got, err := runEachStatus("tf-x", targets, &bytes.Buffer{}, nil, 1, cmdOf)
		require.ErrorIs(t, err, errDirsFailed)
		assert.Equal(t, []unitresult.Status{unitresult.Success, unitresult.Failure, unitresult.Success}, got)
	})

	t.Run("検出でない終了コードで打ち切ると、その対象と後の対象を NotRun にする", func(t *testing.T) {
		t.Parallel()
		targets, cmdOf := shCmds(t, map[string]string{"a": "exit 2", "b": "exit 9", "c": "exit 0"}, "a", "b", "c")
		got, err := runEachStatus("tf-x", targets, &bytes.Buffer{}, []int{2}, 1, cmdOf)
		require.ErrorIs(t, err, errToolFailed)
		assert.Equal(t, []unitresult.Status{unitresult.Failure, unitresult.NotRun, unitresult.NotRun}, got)
	})

	t.Run("道具を起動できなければ、その対象と後の対象を NotRun にする", func(t *testing.T) {
		t.Parallel()
		targets, cmdOf := shCmds(t, map[string]string{"a": "exit 0"}, "a", "b", "c")
		got, err := runEachStatus("tf-x", targets, &bytes.Buffer{}, nil, 1, cmdOf)
		require.ErrorIs(t, err, errTool)
		assert.Equal(t, []unitresult.Status{unitresult.Success, unitresult.NotRun, unitresult.NotRun}, got)
	})

	t.Run("後の対象が 0 で走り終えてから前の対象で打ち切っても、後の対象を NotRun にする", func(t *testing.T) {
		t.Parallel()
		d := t.TempDir()
		targets, cmdOf := shCmds(t, map[string]string{
			// b と c が印を置いて終わるまで待つ。待ちは 10 秒で切る。
			"a": "i=0; until [ -f " + d + "/b ] && [ -f " + d + "/c ] || [ $i -ge 1000 ]; do sleep 0.01; i=$((i+1)); done; sleep 0.2; exit 9",
			"b": "touch " + d + "/b", "c": "touch " + d + "/c",
		}, "a", "b", "c")
		got, err := runEachStatus("tf-x", targets, &bytes.Buffer{}, []int{2}, 3, cmdOf)
		require.ErrorIs(t, err, errToolFailed)
		assert.FileExists(t, filepath.Join(d, "b"))
		assert.FileExists(t, filepath.Join(d, "c"))
		assert.Equal(t, []unitresult.Status{unitresult.NotRun, unitresult.NotRun, unitresult.NotRun}, got)
	})

	t.Run("落ちた対象の診断行を流せなければ、その対象も NotRun にする", func(t *testing.T) {
		t.Parallel()
		targets, cmdOf := shCmds(t, map[string]string{"a": "exit 1"}, "a")
		got, err := runEachStatus("tf-x", targets, diagFailWriter{}, nil, 1, cmdOf)
		require.ErrorIs(t, err, errTool)
		assert.Equal(t, []unitresult.Status{unitresult.NotRun}, got)
	})

	t.Run("出力を流せなければ、0 で終わった対象も NotRun にする", func(t *testing.T) {
		t.Parallel()
		targets, cmdOf := shCmds(t, map[string]string{"a": "echo x", "b": "exit 0"}, "a", "b")
		got, err := runEachStatus("tf-x", targets, failWriter{}, nil, 1, cmdOf)
		require.ErrorIs(t, err, errTool)
		assert.Equal(t, []unitresult.Status{unitresult.NotRun, unitresult.NotRun}, got)
	})
}

func Test_runEachUnits(t *testing.T) {
	t.Parallel()

	t.Run("落ちた対象があっても、全対象の結果を書いてから、走らせた結果のエラーを返す", func(t *testing.T) {
		t.Parallel()
		targets, cmdOf := shCmds(t, map[string]string{"usecases/a": "exit 0", "usecases/b": "exit 1"}, "usecases/a", "usecases/b")
		units := filepath.Join(t.TempDir(), "u", "tf-test.json")
		err := runEachUnits("tf-test", units, targets, &bytes.Buffer{}, nil, 1, cmdOf)
		require.ErrorIs(t, err, errDirsFailed)
		got, rerr := unitresult.Read(units)
		require.NoError(t, rerr)
		assert.Equal(t, []unitresult.Unit{
			{Stage: "tf-test", Unit: "usecases/a", Status: unitresult.Success},
			{Stage: "tf-test", Unit: "usecases/b", Status: unitresult.Failure},
		}, got)
	})

	t.Run("units が空なら、書かずに走らせた結果のエラーだけを返す", func(t *testing.T) {
		t.Parallel()
		targets, cmdOf := shCmds(t, map[string]string{"a": "exit 1"}, "a")
		err := runEachUnits("tf-x", "", targets, &bytes.Buffer{}, nil, 1, cmdOf)
		require.ErrorIs(t, err, errDirsFailed)
		require.NotErrorIs(t, err, errTool)
	})

	t.Run("結果を書けなければ errTool を返す", func(t *testing.T) {
		t.Parallel()
		targets, cmdOf := shCmds(t, map[string]string{"a": "exit 0"}, "a")
		blocker := filepath.Join(t.TempDir(), "file")
		require.NoError(t, os.WriteFile(blocker, nil, 0o600))
		err := runEachUnits("tf-x", filepath.Join(blocker, "u.json"), targets, &bytes.Buffer{}, nil, 1, cmdOf)
		require.ErrorIs(t, err, errTool)
	})
}

func Test_unitsFlag(t *testing.T) {
	t.Parallel()

	t.Run("-units の値を受け、既定は空", func(t *testing.T) {
		t.Parallel()
		var got string
		f := flag.NewFlagSet("x", flag.ContinueOnError)
		unitsFlag(f, &got)
		require.NoError(t, f.Parse(nil))
		assert.Empty(t, got)
		require.NoError(t, f.Parse([]string{"-units", "tmp/u.json"}))
		assert.Equal(t, "tmp/u.json", got)
	})
}

func Test_validateUnits(t *testing.T) {
	t.Parallel()

	results := []dirResult{{dir: "usecases/a", valid: true}, {dir: "usecases/b", valid: false}, {dir: "usecases/c", valid: true}}

	t.Run("エラーのあるディレクトリと、抑止されない警告が現れたディレクトリを Failure にする", func(t *testing.T) {
		t.Parallel()
		got := validateUnits(results, []warning{{dirs: []string{"usecases/c"}}}, nil, nil, ".tf-validate-ignore.yaml")
		assert.Equal(t, []unitresult.Unit{
			{Stage: "tf-validate", Unit: "usecases/a", Status: unitresult.Success},
			{Stage: "tf-validate", Unit: "usecases/b", Status: unitresult.Failure},
			{Stage: "tf-validate", Unit: "usecases/c", Status: unitresult.Failure},
		}, got)
	})

	t.Run("件数の合わない抑止があれば、宣言を単位とする Failure を足す", func(t *testing.T) {
		t.Parallel()
		got := validateUnits(results[:1], nil, nil, []ignoreMismatch{{}}, ".tf-validate-ignore.yaml")
		assert.Equal(t, []unitresult.Unit{
			{Stage: "tf-validate", Unit: "usecases/a", Status: unitresult.Success},
			{Stage: "tf-validate", Unit: ".tf-validate-ignore.yaml", Status: unitresult.Failure},
		}, got)
	})

	t.Run("件数の合わない抑止に当たった警告の発生元を Failure にし、抑止の外の発生元は Success のまま", func(t *testing.T) {
		t.Parallel()
		over := ignoreEntry{Summary: "s", Path: "a.tf", Occurrences: 1}
		warnings := []warning{
			{summary: "s", path: "a.tf", dirs: []string{"usecases/a"}},
			{summary: "s", path: "a.tf", dirs: []string{"usecases/a"}},
			{summary: "t", path: "c.tf", dirs: []string{"usecases/c"}},
		}
		got := validateUnits(results, nil, warnings, []ignoreMismatch{{entry: over, matched: 2}}, ".tf-validate-ignore.yaml")
		assert.Equal(t, []unitresult.Unit{
			{Stage: "tf-validate", Unit: "usecases/a", Status: unitresult.Failure},
			{Stage: "tf-validate", Unit: "usecases/b", Status: unitresult.Failure},
			{Stage: "tf-validate", Unit: "usecases/c", Status: unitresult.Success},
			{Stage: "tf-validate", Unit: ".tf-validate-ignore.yaml", Status: unitresult.Failure},
		}, got)
	})
}

// diagFailWriter は、落ちた対象の診断行（exit status）の書き込みだけを失敗させる。
type diagFailWriter struct{}

func (diagFailWriter) Write(b []byte) (int, error) {
	if bytes.Contains(b, []byte("exit status")) {
		return 0, errWrite
	}

	return len(b), nil
}
