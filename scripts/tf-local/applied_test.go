package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_appliedCheckRequired(t *testing.T) {
	t.Parallel()

	assert.True(t, appliedCheckRequired(ciModeApply, "admin", "identity"))
	assert.False(t, appliedCheckRequired(ciModePlan, "admin", "identity"), "plan の入口は要らない")
	assert.False(t, appliedCheckRequired(ciModeApply, "dev", "identity"), "管理アカウントのほかの env は要らない")
	assert.False(t, appliedCheckRequired(ciModeApply, "admin", "workload"), "workload root は要らない")
}

func Test_failureOutput(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "applied", failureOutput(stageAppliedPermissions), "apply の後の権限の段は、apply が終わった後の失敗（revert しない）")
	assert.Equal(t, stageApply, failureOutput(stageApply))
	assert.Equal(t, stagePolicy, failureOutput(stagePolicy))
}

func Test_appliedCommand(t *testing.T) {
	t.Parallel()

	c := appliedCommand(context.Background(), "/repo", []string{"tabp", "ap-northeast-1"})
	require.NoError(t, c.Err)
	assert.Equal(t, []string{filepath.Join("/repo", bootstrapCheckBin), "applied-permissions", "-state", appliedStateFile, "-decl", "decl.json", "-project=tabp", "-region=ap-northeast-1"}, c.Args)

	for _, ops := range [][]string{{"tabp"}, {"tabp", "ap-northeast-1", "x"}} {
		require.ErrorIs(t, appliedCommand(context.Background(), "/repo", ops).Err, errUsage, "operand が2つでなければ起動しない（%d 個）", len(ops))
	}
}

func Test_ciAppliedPermissionsStep(t *testing.T) {
	t.Parallel()

	applied := func(t *testing.T, knobs map[string]string, mutate func(*ciState)) *flow {
		t.Helper()
		f := newFlow(t, knobs)
		require.NoError(t, f.step("ci-prepare", "-mode", ciModeApply, "-project", "tabp", "-env", "admin", "-root", "identity",
			"-profile", "tabp-admin-ci-apply-identity", "-base", f.base, "-header", f.header, "-state", f.state))
		s, err := loadCIState(f.state)
		require.NoError(t, err)
		require.True(t, s.AppliedCheck, "管理アカウントの identity root の apply の入口は、apply の後の権限の段を要る")
		s.Applied = true
		s.Done = append(s.Done, stageInit, stagePlan, stagePolicy, stageApply)
		if mutate != nil {
			mutate(&s)
		}
		require.NoError(t, s.save(f.state))

		return f
	}
	args := func(f *flow) []string {
		return []string{"-state", f.state, "-work", "tmp/ci-permissions", "-decl", fileWith(t, `{"policy_plan":{}}`)}
	}

	t.Run("apply の後の state を書いて bootstrap-check を1回起動し、一致なら段を終える", func(t *testing.T) {
		t.Parallel()
		f := applied(t, nil, nil)

		got, err := ciAppliedPermissionsStep(args(f), f.d, &f.stdout)

		require.NoError(t, err)
		assert.Equal(t, "✅ apply の後の CI の role の権限が、apply した構造と一致しました", got)
		assert.Equal(t, `{"values":{"root_module":{}}}`, readKnob(t, f.k, "applied.state"))
		assert.Equal(t, `{"policy_plan":{}}`, readKnob(t, f.k, "applied.decl"), "宣言を作業ディレクトリへ写して渡す")
		assert.Equal(t, "tabp ap-northeast-1\n", readKnob(t, f.k, "applied.args"), "operand は project と region の2つ")
		s, lerr := loadCIState(f.state)
		require.NoError(t, lerr)
		assert.Contains(t, s.Done, stageAppliedPermissions)
		assert.Empty(t, s.Stage)
	})

	for name, c := range map[string]struct {
		knobs       map[string]string
		want        error
		established bool
	}{
		"終了コード 1 は判定（権限がずれている）":        {map[string]string{stepCIAppliedPermissions + ".rc": "1"}, errCIApplied, true},
		"終了コード 2 は確かめられない":             {map[string]string{stepCIAppliedPermissions + ".rc": "2"}, errCIAppliedRun, false},
		"terraform show が落ちれば、確かめられない": {map[string]string{stepCIStateJSON + ".rc": "1"}, errCIAppliedRun, false},
	} {
		t.Run(name+"として段の失敗を残し、apply が済んだことを出す", func(t *testing.T) {
			t.Parallel()
			f := applied(t, c.knobs, nil)

			_, err := ciAppliedPermissionsStep(args(f), f.d, &f.stdout)

			require.ErrorIs(t, err, c.want)
			assert.Contains(t, f.stdout.String(), "admin-identity: apply は済みました。")
			s, lerr := loadCIState(f.state)
			require.NoError(t, lerr)
			assert.Equal(t, stageAppliedPermissions, s.Stage)
			assert.Equal(t, c.established, s.Established)
			assert.Equal(t, "applied", failureOutput(s.Stage), "finish が書く失敗の種類は applied")
		})
	}

	t.Run("apply が終わっていなければ、何も起動しない", func(t *testing.T) {
		t.Parallel()
		f := applied(t, nil, func(s *ciState) { s.Applied = false })

		got, err := ciAppliedPermissionsStep(args(f), f.d, &f.stdout)

		require.NoError(t, err)
		assert.Equal(t, "apply が終わっていないので、apply の後の権限を確かめません", got)
		assert.NotContains(t, f.calls(), stepCIAppliedPermissions)
		assert.NotContains(t, f.calls(), stepCIStateJSON)
	})

	t.Run("段を要らない入口では使えない", func(t *testing.T) {
		t.Parallel()
		f := applied(t, nil, func(s *ciState) { s.AppliedCheck = false })

		_, err := ciAppliedPermissionsStep(args(f), f.d, &f.stdout)

		require.ErrorIs(t, err, errUsage)
	})

	t.Run("-work か -decl が無ければ使えない", func(t *testing.T) {
		t.Parallel()
		f := applied(t, nil, nil)

		_, err := ciAppliedPermissionsStep([]string{"-state", f.state, "-work", "tmp/ci-permissions"}, f.d, &f.stdout)

		require.ErrorIs(t, err, errUsage)
	})
}

func Test_ciRunApplied(t *testing.T) {
	t.Parallel()

	tool, _ := fakeFlow(t, nil)
	d := deps{tool: tool, stderr: os.Stderr, root: t.TempDir()}

	err := ciRunApplied(ciState{Project: "Bad Project", Region: "ap-northeast-1"}, d, os.Stdout, "tmp/ci-permissions", "decl.json")
	require.ErrorIs(t, err, errToken, "project の形を確かめてから起動する")

	err = ciRunApplied(ciState{Project: "tabp", Region: "x"}, d, os.Stdout, "tmp/ci-permissions", "decl.json")
	require.ErrorIs(t, err, errRegionMalformed)
}

func Test_ciAppliedPermissions_finish(t *testing.T) {
	t.Parallel()

	t.Run("apply と upload が済み、apply の後の権限の段だけが走らなければ、finish が段で落とし failure=applied を書く", func(t *testing.T) {
		t.Parallel()
		f := newFlow(t, nil)
		f.state = filepath.Join(filepath.Dir(f.state), "admin-identity.json")
		require.NoError(t, f.step("ci-prepare", "-mode", ciModeApply, "-project", "tabp", "-env", "admin", "-root", "identity",
			"-profile", "tabp-admin-ci-apply", "-base", f.base, "-header", f.header, "-state", f.state))
		require.NoError(t, f.step("ci-init", "-state", f.state))
		_ = f.step("ci-plan", "-state", f.state)
		_ = f.step("ci-policy", "-state", f.state, "-work", "tmp/ci-policy", "-policy", f.policy, "-decl", fileWith(t, "{}"), "-layer", fileWith(t, "{}"), "-namespace", "plan.p")
		_ = f.step("ci-bootstrap-close", "-state", f.state)
		require.NoError(t, f.step("ci-apply", "-state", f.state, "-timeout", "5s"))
		require.NoError(t, f.step("ci-upload", "-state", f.state))

		err := f.step("ci-finish", "-state", f.state)

		require.ErrorIs(t, err, errCINotEstablished)
		assert.Equal(t, 2, exitCode(err))
		assert.Contains(t, err.Error(), "失敗の段: "+stageAppliedPermissions)
		assert.Contains(t, readKnob(t, filepath.Dir(f.output), "output"), "failure=applied\n")
	})

	for name, c := range map[string]struct {
		rc       string
		want     error
		wantCode int
	}{
		"bootstrap-check が 1（権限がずれている）なら、判定として終了コード 1": {"1", errCIFailed, 1},
		"bootstrap-check が 2（確かめられない）なら、判定に届かず終了コード 2": {"2", errCINotEstablished, 2},
	} {
		t.Run(name+"、failure=applied を書く", func(t *testing.T) {
			t.Parallel()
			f := newFlow(t, map[string]string{stepCIAppliedPermissions + ".rc": c.rc})

			err := f.all(ciModeApply, "identity")

			require.ErrorIs(t, err, c.want)
			assert.Equal(t, c.wantCode, exitCode(err))
			assert.Contains(t, err.Error(), "失敗の段: "+stageAppliedPermissions)
			assert.Contains(t, readKnob(t, filepath.Dir(f.output), "output"), "failure=applied\n")
			assert.Contains(t, f.calls(), stepCIStateJSON, "apply の後に state を読む")
			assert.Contains(t, f.calls(), stepCIAppliedPermissions, "bootstrap-check まで届く（state の書き込みや宣言の写しで落ちていない）")
			stepErr := map[string]error{"1": errCIApplied, "2": errCIAppliedRun}[c.rc]
			require.ErrorIs(t, f.errs["ci-applied-permissions"], stepErr, "段の失敗は bootstrap-check の終了コードから")
		})
	}
}
