package main

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"scripts/lib/toolrun"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const liveSHA = "0123456789abcdef0123456789abcdef01234567"

func goodLock() lockValues {
	return lockValues{RunID: "42", RunAttempt: "1", HeadSHA: liveSHA, Mode: lockModeNormal, PRBaseSHA: liveSHA}
}

func Test_lockValues_present(t *testing.T) {
	t.Parallel()

	assert.False(t, lockValues{}.present())
	assert.True(t, lockValues{Mode: lockModeNormal}.present(), "1つでも値があれば在る")
}

func Test_lockValues_validate(t *testing.T) {
	t.Parallel()

	require.NoError(t, goodLock().validate())

	recovery := goodLock()
	recovery.Mode = lockModeRecovery
	require.NoError(t, recovery.validate(), "回復の昇格も、対象・版・base の形を確かめる")

	for name, mutate := range map[string]func(*lockValues){
		"run の ID が無い":            func(l *lockValues) { l.RunID = "" },
		"試行が数字でない":                func(l *lockValues) { l.RunAttempt = "x" },
		"版が短い":                    func(l *lockValues) { l.HeadSHA = "0123" },
		"Pull Request の base が無い": func(l *lockValues) { l.PRBaseSHA = "" },
		"版が Pull Request の base と違う": func(l *lockValues) {
			l.PRBaseSHA = strings.Repeat("a", 40)
		},
		"mode が無い":    func(l *lockValues) { l.Mode = "" },
		"mode が知らない値": func(l *lockValues) { l.Mode = "force" },
	} {
		t.Run(name+"なら errLockInput", func(t *testing.T) {
			t.Parallel()

			l := goodLock()
			mutate(&l)
			require.ErrorIs(t, l.validate(), errLockInput)
		})
	}
}

func Test_lockFlags(t *testing.T) {
	t.Parallel()

	fs := flag.NewFlagSet("x", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	var l lockValues

	lockFlags(fs, &l)
	require.NoError(t, fs.Parse([]string{"-lock-run-id", "42", "-lock-run-attempt", "1", "-lock-head-sha", liveSHA, "-lock-mode", "normal", "-pr-base-sha", liveSHA}))
	assert.Equal(t, goodLock(), l)
}

func Test_promotionRoute(t *testing.T) {
	t.Parallel()

	t.Run("base が昇格の宛先なら、有効な promotion-lock を要る昇格", func(t *testing.T) {
		t.Parallel()

		promotion, err := promotionRoute("admin", "admin", goodLock())
		require.NoError(t, err)
		assert.True(t, promotion)

		_, err = promotionRoute("admin", "admin", lockValues{})
		require.ErrorIs(t, err, errLockInput, "昇格で promotion-lock が無ければ落とす")

		bad := goodLock()
		bad.Mode = "skip"
		_, err = promotionRoute("admin", "admin", bad)
		require.ErrorIs(t, err, errLockInput, "知らない mode は落とす")
	})

	t.Run("base が別の線なら、昇格でない", func(t *testing.T) {
		t.Parallel()

		promotion, err := promotionRoute("release/v0.2.0", "admin", lockValues{})
		require.NoError(t, err)
		assert.False(t, promotion)

		_, err = promotionRoute("release/v0.2.0", "admin", goodLock())
		require.ErrorIs(t, err, errRoute, "昇格でない Pull Request に promotion-lock の値があれば落とす")
	})

	t.Run("base が空なら、昇格でないとして扱わずに落とす", func(t *testing.T) {
		t.Parallel()

		_, err := promotionRoute("", "admin", lockValues{})
		require.ErrorIs(t, err, errRoute)
	})
}

func Test_deferralAllowed(t *testing.T) {
	t.Parallel()

	ok := ciState{Promotion: true, Lock: goodLock(), Done: []string{stageLivePermissions}}
	assert.True(t, deferralAllowed(ok))

	for name, mutate := range map[string]func(*ciState){
		"昇格の plan でない":    func(s *ciState) { s.Promotion = false },
		"版の評価が終わっていない":    func(s *ciState) { s.Done = nil },
		"mode が recovery": func(s *ciState) { s.Lock.Mode = lockModeRecovery },
		"mode が空":         func(s *ciState) { s.Lock.Mode = "" },
	} {
		t.Run(name+"なら許さない", func(t *testing.T) {
			t.Parallel()

			s := ok
			s.Done = append([]string(nil), ok.Done...)
			mutate(&s)
			assert.False(t, deferralAllowed(s))
		})
	}
}

func Test_liveNote(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "通常の昇格で先行する apply の版の評価が通ったので、作る組織の資源の ARN の延期を許す",
		liveNote(ciState{Promotion: true, Lock: goodLock(), Done: []string{stageLivePermissions}}))
	assert.Equal(t, `延期を許さない（昇格 true、版の評価 true、mode "recovery"）`,
		liveNote(ciState{Promotion: true, Lock: lockValues{Mode: lockModeRecovery}, Done: []string{stageLivePermissions}}))
}

func Test_liveToolCommand(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	c := liveToolCommand(ctx, "/w", stepCILivePermissions, []string{"tabp", "ap-northeast-1", "42", "1", liveSHA})
	require.NoError(t, c.Err)
	assert.Equal(t, []string{"/w/bootstrap-check", "live-permissions", "-plan", "live.json", "-detail", permissionsDetail,
		"-project=tabp", "-region=ap-northeast-1", "-run-id=42", "-run-attempt=1", "-head-sha=" + liveSHA}, c.Args, "実行先は作業ディレクトリの固定名")

	c = liveToolCommand(ctx, "/w", stepCILiveLegacy, []string{"tabp", "ap-northeast-1"})
	require.NoError(t, c.Err)
	assert.Equal(t, []string{"/w/bootstrap-check", "plan-permissions", "-plan", "live.json", "-decl", liveDecl, "-detail", permissionsDetail,
		"-project=tabp", "-region=ap-northeast-1"}, c.Args, "宣言は版の木のもの")

	for name, tc := range map[string]struct {
		dir, step string
		operands  []string
	}{
		"作業ディレクトリが相対":              {"w", stepCILivePermissions, []string{"tabp", "ap-northeast-1", "42", "1", liveSHA}},
		"live-permissions の値が足りない": {"/w", stepCILivePermissions, []string{"tabp", "ap-northeast-1"}},
		"導入前の評価の値が多い":              {"/w", stepCILiveLegacy, []string{"tabp", "ap-northeast-1", "x"}},
		"知らない段":                    {"/w", stepCIPermissions, []string{"tabp", "ap-northeast-1"}},
	} {
		t.Run(name+"なら起動しない", func(t *testing.T) {
			t.Parallel()

			c := liveToolCommand(ctx, tc.dir, tc.step, tc.operands)
			require.Error(t, c.Err, "組み立ての時点で拒む")
			_, err := toolrun.Exec(c)
			require.ErrorIs(t, err, toolrun.ErrTool)
		})
	}
}

func Test_liveDriftCommand(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	c := liveDriftCommand(context.Background(), root, []string{"tabp", "ap-northeast-1"})
	require.NoError(t, c.Err)
	assert.Equal(t, []string{filepath.Join(root, bootstrapCheckBin), "live-drift", "-plan", "live.json", "-project=tabp", "-region=ap-northeast-1"}, c.Args,
		"実行先は Pull Request の木（root）の tmp/bin")

	bad := liveDriftCommand(context.Background(), root, []string{"tabp"})
	require.Error(t, bad.Err, "operand が2つでなければ組み立ての時点で拒む")
	_, err := toolrun.Exec(bad)
	require.ErrorIs(t, err, toolrun.ErrTool)
}

func Test_errorCommand(t *testing.T) {
	t.Parallel()

	c := errorCommand(context.Background(), errors.New("組み立てられない"))

	_, err := toolrun.Exec(c)
	require.ErrorIs(t, err, toolrun.ErrTool, "起動せずに道具を起動できないとする")
	assert.ErrorContains(t, err, "組み立てられない", "組み立てられない理由を残す")
}

// tarOf は、名前と中身（空なら directory、"->" で始まれば symlink）の tar。
func tarOf(t *testing.T, entries ...[2]string) string {
	t.Helper()

	var b bytes.Buffer

	w := tar.NewWriter(&b)
	for _, e := range entries {
		h := &tar.Header{Name: e[0], Mode: 0o644, Typeflag: tar.TypeReg, Size: int64(len(e[1]))}

		switch {
		case e[1] == "":
			h.Typeflag, h.Size, h.Mode = tar.TypeDir, 0, 0o755
		case strings.HasPrefix(e[1], "->"):
			h.Typeflag, h.Size, h.Linkname = tar.TypeSymlink, 0, strings.TrimPrefix(e[1], "->")
		}

		require.NoError(t, w.WriteHeader(h))

		if h.Typeflag == tar.TypeReg {
			_, err := w.Write([]byte(e[1]))
			require.NoError(t, err)
		}
	}

	require.NoError(t, w.Close())

	return b.String()
}

func Test_untar(t *testing.T) {
	t.Parallel()

	t.Run("directory と通常のファイルを置く", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		require.NoError(t, untar([]byte(tarOf(t, [2]string{"env/", ""}, [2]string{"env/a.tf", "x"})), dir))
		raw, err := os.ReadFile(filepath.Join(dir, "env", "a.tf"))
		require.NoError(t, err)
		assert.Equal(t, "x", string(raw))
	})

	for name, data := range map[string]func(t *testing.T) string{
		"外を指す名前":      func(t *testing.T) string { return tarOf(t, [2]string{"../x", "y"}) },
		"symlink":     func(t *testing.T) string { return tarOf(t, [2]string{"a", "->/etc/passwd"}) },
		"ファイルが無い":     func(t *testing.T) string { return tarOf(t, [2]string{"env/", ""}) },
		"tar として読めない": func(*testing.T) string { return "not a tar" },
	} {
		t.Run(name+"なら落とす", func(t *testing.T) {
			t.Parallel()

			require.ErrorIs(t, untar([]byte(data(t)), t.TempDir()), errCILiveRun)
		})
	}
}

// liveDeps は、root の下に env/admin/identity を持つ deps と、その root のディレクトリ。
func liveDeps(t *testing.T, knobs map[string]string) (deps, string, string) {
	t.Helper()

	tool, k := fakeFlow(t, knobs)
	root := t.TempDir()
	dir := filepath.Join(root, "env", "admin", "identity")
	require.NoError(t, os.MkdirAll(dir, 0o700))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "tmp", "bin"), 0o700))

	return deps{readFile: os.ReadFile, environ: []string{"PATH=/usr/bin:/bin", "HOME=" + root}, now: time.Now, tool: tool, stderr: io.Discard, root: root}, dir, k
}

func liveState(dir string) ciState {
	return ciState{Mode: ciModePlan, Project: "tabp", Region: "ap-northeast-1", Dir: dir, Out: filepath.Join(dir, "out.txt"), Profile: "tabp-admin-ci-plan", InitArgs: []string{"-backend-config=x"},
		Permissions: true, Promotion: true, Lock: goodLock(), Done: []string{stagePrepare, stageInit, stagePlan, stagePolicy}}
}

const (
	treePost = iota
	treePre
	treeBroken
	treePostFlat
	treeNoChecker
)

func treeKnobs(t *testing.T, kind int) map[string]string {
	t.Helper()

	declared := `{"policy_plan":{"deployment_identity":{"policy_structures":{"structure":"s","policies":{}}}}}`
	entries := [][2]string{{"env/admin/identity/main.tf", "x"}, {"scripts/aws/bootstrap-check/main.go", "package main"}}

	switch kind {
	case treePost:
		entries = append(entries, [2]string{"scripts/aws/bootstrap-check/live.go", "package main"}, [2]string{"conftest/plan/decl.json", declared})
	case treePre:
		entries = append(entries, [2]string{"conftest/plan/decl.json", `{"policy_plan":{"deployment_identity":{}}}`})
	case treeBroken:
		entries = append(entries, [2]string{"conftest/plan/decl.json", declared})
	case treeNoChecker:
		entries = [][2]string{{"env/admin/identity/main.tf", "x"}, {"conftest/plan/decl.json", declared}}
	case treePostFlat:
		entries = [][2]string{{"env/admin/identity/main.tf", "x"}, {"scripts/bootstrap-check/main.go", "package main"},
			{"scripts/bootstrap-check/live.go", "package main"}, {"conftest/plan/decl.json", declared}}
	}

	return map[string]string{stepGitRevParse + ".out": liveSHA + "\n", stepGitArchive + ".out": tarOf(t, entries...),
		stepCILivePermissions + ".out": liveResult, stepCILiveLegacy + ".out": liveResult}
}

const liveResult = "# S3 と IAM: ok 3 件、NG 0 件\n# 結果: 3 件のうち NG 0 件\n"

func Test_liveGit(t *testing.T) {
	t.Parallel()

	d, _, k := liveDeps(t, map[string]string{stepGitRevParse + ".out": "x\n"})

	out, err := liveGit(d, nil, stepGitRevParse, "in\n")
	require.NoError(t, err)
	assert.Equal(t, "x\n", string(out))
	assert.Equal(t, "in\n", readKnob(t, k, stepGitRevParse+".stdin"), "可変の値は stdin で渡す")

	d, _, _ = liveDeps(t, map[string]string{stepGitFetch + ".rc": "128"})
	_, err = liveGit(d, nil, stepGitFetch, liveSHA+"\n")
	require.ErrorIs(t, err, errCILiveRun)
}

func Test_fetchTree(t *testing.T) {
	t.Parallel()

	t.Run("版を stdin で fetch し、FETCH_HEAD が版なら木を取り出す", func(t *testing.T) {
		t.Parallel()

		d, _, k := liveDeps(t, treeKnobs(t, treePre))
		dst := filepath.Join(t.TempDir(), "tree")

		require.NoError(t, fetchTree(d, liveSHA, dst))
		assert.Equal(t, liveSHA+"\n", readKnob(t, k, stepGitFetch+".stdin"))
		assert.FileExists(t, filepath.Join(dst, "env", "admin", "identity", "main.tf"))
	})

	t.Run("FETCH_HEAD が版と違えば取り出さない", func(t *testing.T) {
		t.Parallel()

		knobs := treeKnobs(t, treePre)
		knobs[stepGitRevParse+".out"] = strings.Repeat("b", 40) + "\n"
		d, _, k := liveDeps(t, knobs)

		require.ErrorIs(t, fetchTree(d, liveSHA, filepath.Join(t.TempDir(), "tree")), errCILiveRun)
		assert.Empty(t, readKnob(t, k, stepGitArchive+".n"), "archive を起動しない")
	})
}

func Test_runQuiet(t *testing.T) {
	t.Parallel()

	d, dir, _ := liveDeps(t, nil)
	require.NoError(t, runQuiet(d, dir, nil, stepCIInit))

	d, dir, _ = liveDeps(t, map[string]string{stepCIInit + ".rc": "1"})
	require.Error(t, runQuiet(d, dir, nil, stepCIInit))
}

func Test_bootstrapCheckDir(t *testing.T) {
	t.Parallel()
	mk := func(t *testing.T, dirs ...string) string {
		t.Helper()
		tree := t.TempDir()
		for _, d := range dirs {
			require.NoError(t, os.MkdirAll(filepath.Join(tree, "scripts", filepath.FromSlash(d)), 0o750))
		}
		return tree
	}

	t.Run("区分の下の置き場を、平らな置き場より先に返す", func(t *testing.T) {
		t.Parallel()
		dir, err := bootstrapCheckDir(mk(t, "aws/bootstrap-check", "bootstrap-check"))
		require.NoError(t, err)
		assert.Equal(t, "aws/bootstrap-check", dir)
	})

	t.Run("区分へ分ける前の木では、平らな置き場を返す", func(t *testing.T) {
		t.Parallel()
		dir, err := bootstrapCheckDir(mk(t, "bootstrap-check"))
		require.NoError(t, err)
		assert.Equal(t, "bootstrap-check", dir)
	})

	t.Run("ディレクトリでないものは置き場と数えない", func(t *testing.T) {
		t.Parallel()
		tree := mk(t, "aws")
		require.NoError(t, os.WriteFile(filepath.Join(tree, "scripts", "aws", "bootstrap-check"), nil, 0o600))
		_, err := bootstrapCheckDir(tree)
		require.ErrorIs(t, err, errCILiveRun)
	})

	t.Run("どの候補も無ければ errCILiveRun", func(t *testing.T) {
		t.Parallel()
		_, err := bootstrapCheckDir(mk(t))
		require.ErrorIs(t, err, errCILiveRun)
		require.ErrorIs(t, err, errNoChecker)
	})
}

func Test_livePlan(t *testing.T) {
	t.Parallel()

	t.Run("入口と同じ backend で init し、lock を取らずに plan して JSON を書く", func(t *testing.T) {
		t.Parallel()

		d, dir, k := liveDeps(t, nil)
		work := t.TempDir()
		out := filepath.Join(work, "live.json")

		require.NoError(t, livePlan(liveState(dir), d, dir, work, out))
		calls := readKnob(t, k, "calls.log")
		assert.Contains(t, calls, stepCIInit+" identity profile=tabp-admin-ci-plan")
		assert.Contains(t, calls, "init=-backend-config=x")
		assert.Contains(t, calls, stepCIPlanNoLock+" identity")
		assert.FileExists(t, out)
	})

	for name, knobs := range map[string]map[string]string{
		"init が落ちる": {stepCIInit + ".rc": "1"},
		"plan が落ちる": {stepCIPlanNoLock + ".rc": "1"},
		"show が落ちる": {stepCIShow + ".rc": "1"},
	} {
		t.Run(name+"なら評価できない", func(t *testing.T) {
			t.Parallel()

			d, dir, _ := liveDeps(t, knobs)
			work := t.TempDir()

			require.ErrorIs(t, livePlan(liveState(dir), d, dir, work, filepath.Join(work, "live.json")), errCILiveRun)
		})
	}
}

func stepsOf(t *testing.T, k string) []string {
	t.Helper()

	var out []string
	for _, l := range strings.Split(strings.TrimSpace(readKnob(t, k, "calls.log")), "\n") {
		if name, _, _ := strings.Cut(l, " "); name != "" {
			out = append(out, name)
		}
	}

	return out
}

func Test_ciRunLive(t *testing.T) {
	t.Parallel()

	t.Run("導入後の版は、版の木で build した評価器の live-permissions に、版の plan と promotion-lock の値を渡す", func(t *testing.T) {
		t.Parallel()

		d, dir, k := liveDeps(t, treeKnobs(t, treePost))

		var out bytes.Buffer

		require.NoError(t, ciRunLive(liveState(dir), d, &out, "tmp/ci-live"))
		assert.Equal(t, "tabp ap-northeast-1 42 1 "+liveSHA+"\n", readKnob(t, k, "live.args"))
		assert.NotEmpty(t, readKnob(t, k, "live.plan"), "版の木の plan の JSON を渡す")
		assert.Equal(t, []string{stepGitFetch, stepGitRevParse, stepGitArchive, stepCIInit, stepCIPlanNoLock, stepCIShow, stepLiveGoBuild, stepCILivePermissions}, stepsOf(t, k),
			"fetch した commit を確かめてから取り出し、plan の後に版の木で build して評価する")
		assert.Contains(t, readKnob(t, k, "build.env"), "GOWORK=off\n", "版の木の go.mod で build する")
		assert.Equal(t, "scripts\n", readKnob(t, k, "build.pwd"), "版の木の scripts で build する")
		assert.Equal(t, "ci-live-go-build aws/bootstrap-check\n", readKnob(t, k, "build.args"), "区分の下の置き場の package を build する")
		assert.Equal(t, "built-from-tree\n", readKnob(t, k, "live.bin"), "版の木から build した評価器を起動する")
		assert.Contains(t, out.String(), "# 管理アカウントへの昇格（mode normal）。先行する apply: run 42 の試行 1（版 "+liveSHA+"）\n")
	})

	t.Run("区分へ分ける前の版の木は、平らな置き場の評価器を build して live-permissions で評価する", func(t *testing.T) {
		t.Parallel()

		d, dir, k := liveDeps(t, treeKnobs(t, treePostFlat))

		require.NoError(t, ciRunLive(liveState(dir), d, io.Discard, "tmp/ci-live"))
		assert.Equal(t, "ci-live-go-build bootstrap-check\n", readKnob(t, k, "build.args"))
		assert.Equal(t, []string{stepGitFetch, stepGitRevParse, stepGitArchive, stepCIInit, stepCIPlanNoLock, stepCIShow, stepLiveGoBuild, stepCILivePermissions}, stepsOf(t, k),
			"平らな置き場の live.go を見て、導入後の版として評価する")
	})

	t.Run("リポジトリ直下と root のディレクトリが相対パスでも（入口の root は .）、作業ディレクトリを絶対パスにして評価する", func(t *testing.T) {
		t.Parallel()

		d, dir, k := liveDeps(t, treeKnobs(t, treePost))
		cwd, err := os.Getwd()
		require.NoError(t, err)
		rel, err := filepath.Rel(cwd, d.root)
		require.NoError(t, err)
		relDir, err := filepath.Rel(cwd, dir)
		require.NoError(t, err)
		d.root = rel

		require.NoError(t, ciRunLive(liveState(relDir), d, io.Discard, "tmp/ci-live"))
		pwd := strings.TrimSpace(readKnob(t, k, "live.pwd"))
		assert.True(t, filepath.IsAbs(pwd), "評価器を絶対パスの作業ディレクトリで起動する: %s", pwd)
		assert.Contains(t, readKnob(t, k, "calls.log"), "plan=-out=/", "版の木の root で起動する plan に、絶対パスの置き場を渡す")
	})

	t.Run("導入前の版は、Pull Request の木の評価器で変更が無いことを先に確かめ、版の木の plan-permissions で評価する", func(t *testing.T) {
		t.Parallel()

		d, dir, k := liveDeps(t, treeKnobs(t, treePre))

		var out bytes.Buffer

		require.NoError(t, ciRunLive(liveState(dir), d, &out, "tmp/ci-live"))
		assert.Equal(t, []string{stepGitFetch, stepGitRevParse, stepGitArchive, stepCIInit, stepCIPlanNoLock, stepCIShow, stepLiveGoBuild, stepCILiveDrift, stepCILiveLegacy}, stepsOf(t, k),
			"変更の確かめが、版の評価より先に走る")
		assert.Equal(t, "tabp ap-northeast-1\n", readKnob(t, k, "drift.args"))
		assert.Equal(t, "tabp ap-northeast-1\n", readKnob(t, k, "legacy.args"))
		assert.JSONEq(t, `{"policy_plan":{"deployment_identity":{}}}`, readKnob(t, k, "legacy.decl"), "宣言は版の木のもの")
		assert.Equal(t, readKnob(t, k, "drift.plan"), readKnob(t, k, "legacy.plan"), "変更を確かめた plan と同じ plan を評価する")
		assert.Empty(t, readKnob(t, k, "live.args"), "live-permissions を起動しない")
		assert.Equal(t, "built-from-tree\n", readKnob(t, k, "legacy.bin"), "版の木から build した評価器を起動する")
		assert.Contains(t, out.String(), "# 導入前の版: ")
	})

	t.Run("導入前の版で、版の plan に CI の変更があれば、版の評価に進まずに落ちる", func(t *testing.T) {
		t.Parallel()

		knobs := treeKnobs(t, treePre)
		knobs[stepCILiveDrift+".rc"] = "1"
		d, dir, k := liveDeps(t, knobs)

		require.ErrorIs(t, ciRunLive(liveState(dir), d, io.Discard, "tmp/ci-live"), errCILive)
		assert.Empty(t, readKnob(t, k, stepCILiveLegacy+".n"), "版の plan-permissions を起動しない")
	})

	t.Run("導入前の版の評価に SKIP の行があれば、終了コードが 0 でも落ちる", func(t *testing.T) {
		t.Parallel()

		knobs := treeKnobs(t, treePre)
		knobs[stepCILiveLegacy+".out"] = "# S3 と IAM: ok 3 件、NG 0 件\nSKIP  plan: 3 行を確かめない（x）\n# 結果: 3 件のうち NG 0 件\n"
		d, dir, _ := liveDeps(t, knobs)

		require.ErrorIs(t, ciRunLive(liveState(dir), d, io.Discard, "tmp/ci-live"), errCILiveRun)
	})

	for name, tc := range map[string]struct {
		kind int
		step string
		out  string
	}{
		"導入前の版の評価器が何も出さない":    {treePre, stepCILiveLegacy, ""},
		"導入前の版の評価器が0件の結果を出す":  {treePre, stepCILiveLegacy, "# 結果: 0 件のうち NG 0 件\n"},
		"導入後の版の評価器が結果の行を出さない": {treePost, stepCILivePermissions, "# 版の plan に、CI の policy と付与の変更は無い\n"},
	} {
		t.Run(name+"なら、終了コードが 0 でも評価できないとする", func(t *testing.T) {
			t.Parallel()

			knobs := treeKnobs(t, tc.kind)
			knobs[tc.step+".out"] = tc.out
			if tc.out == "" {
				knobs[tc.step+".out"] = "\x00"
			}
			d, dir, _ := liveDeps(t, knobs)

			require.ErrorIs(t, ciRunLive(liveState(dir), d, io.Discard, "tmp/ci-live"), errCILiveRun)
		})
	}

	t.Run("評価器が無いのに構造の宣言が在る版は、導入前の版として扱わずに落ちる", func(t *testing.T) {
		t.Parallel()

		d, dir, k := liveDeps(t, treeKnobs(t, treeBroken))

		require.ErrorIs(t, ciRunLive(liveState(dir), d, io.Discard, "tmp/ci-live"), errCILiveRun)
		assert.Empty(t, readKnob(t, k, stepCILiveDrift+".n"))
		assert.Empty(t, readKnob(t, k, stepCILiveLegacy+".n"))
	})

	t.Run("版の木に評価器の置き場が無ければ、build も評価もせずに昇格を拒む", func(t *testing.T) {
		t.Parallel()

		d, dir, k := liveDeps(t, treeKnobs(t, treeNoChecker))

		err := ciRunLive(liveState(dir), d, io.Discard, "tmp/ci-live")
		require.ErrorIs(t, err, errCILiveRun)
		require.ErrorIs(t, err, errNoChecker, "置き場を探して落ちた")
		assert.Equal(t, []string{stepGitFetch, stepGitRevParse, stepGitArchive, stepCIInit, stepCIPlanNoLock, stepCIShow}, stepsOf(t, k),
			"版の plan まで済ませてから置き場を探し、build も評価も起動しない")
	})

	t.Run("回復の昇格は、promotion-lock を確かめて報告し、版の木を取り出さない", func(t *testing.T) {
		t.Parallel()

		d, dir, k := liveDeps(t, treeKnobs(t, treePost))
		s := liveState(dir)
		s.Lock.Mode = lockModeRecovery

		var out bytes.Buffer

		require.NoError(t, ciRunLive(s, d, &out, "tmp/ci-live"))
		assert.Empty(t, readKnob(t, k, "calls.log"))
		assert.Contains(t, out.String(), "# 管理アカウントへの昇格（mode recovery）。先行する apply: run 42 の試行 1（版 "+liveSHA+"）\n")
		assert.Contains(t, out.String(), "# 所有者の1回限りの回復の解除を使う。")
	})

	for name, tc := range map[string]struct {
		kind  int
		knobs map[string]string
		want  error
	}{
		"導入後の評価器が 1（期待と違う）":   {treePost, map[string]string{stepCILivePermissions + ".rc": "1"}, errCILive},
		"導入後の評価器が 2（評価できない）":  {treePost, map[string]string{stepCILivePermissions + ".rc": "2"}, errCILiveRun},
		"導入後の版の build が落ちる":   {treePost, map[string]string{stepLiveGoBuild + ".rc": "1"}, errCILiveRun},
		"導入前の版の build が落ちる":   {treePre, map[string]string{stepLiveGoBuild + ".rc": "1"}, errCILiveRun},
		"導入前の版の評価が 1（期待と違う）":  {treePre, map[string]string{stepCILiveLegacy + ".rc": "1"}, errCILive},
		"導入前の版の評価が 2（評価できない）": {treePre, map[string]string{stepCILiveLegacy + ".rc": "2"}, errCILiveRun},
		"変更の確かめが 2（評価できない）":   {treePre, map[string]string{stepCILiveDrift + ".rc": "2"}, errCILiveRun},
	} {
		t.Run(name+"なら、その失敗を返す", func(t *testing.T) {
			t.Parallel()

			knobs := treeKnobs(t, tc.kind)
			for key, v := range tc.knobs {
				knobs[key] = v
			}
			d, dir, _ := liveDeps(t, knobs)

			require.ErrorIs(t, ciRunLive(liveState(dir), d, io.Discard, "tmp/ci-live"), tc.want)
		})
	}

	t.Run("promotion-lock の値が崩れていれば、何も起動しない", func(t *testing.T) {
		t.Parallel()

		d, dir, k := liveDeps(t, treeKnobs(t, treePre))
		s := liveState(dir)
		s.Lock.PRBaseSHA = strings.Repeat("c", 40)

		require.ErrorIs(t, ciRunLive(s, d, io.Discard, "tmp/ci-live"), errLockInput)
		assert.Empty(t, readKnob(t, k, "calls.log"))
	})

	t.Run("root のディレクトリがリポジトリの外なら評価しない", func(t *testing.T) {
		t.Parallel()

		d, _, _ := liveDeps(t, treeKnobs(t, treePre))

		require.ErrorIs(t, ciRunLive(liveState(t.TempDir()), d, io.Discard, "tmp/ci-live"), errCILiveRun)
	})
}

func Test_runLegacy(t *testing.T) {
	t.Parallel()

	setup := func(t *testing.T, decl string, knobs map[string]string) (deps, string, string) {
		t.Helper()

		d, dir, k := liveDeps(t, knobs)
		work := t.TempDir()
		if decl != "" {
			require.NoError(t, os.MkdirAll(filepath.Join(work, "tree", "conftest", "plan"), 0o700))
			require.NoError(t, os.WriteFile(filepath.Join(work, filepath.FromSlash(liveDecl)), []byte(decl), 0o600))
		}
		require.NoError(t, os.WriteFile(filepath.Join(work, "live.json"), []byte(`{}`), 0o600))
		_ = dir

		return d, work, k
	}

	t.Run("宣言を読めなければ評価できない", func(t *testing.T) {
		t.Parallel()

		d, work, k := setup(t, "", nil)

		require.ErrorIs(t, runLegacy(liveState(work), d, io.Discard, work), errCILiveRun)
		assert.Empty(t, readKnob(t, k, "calls.log"))
	})

	t.Run("変更が無く、版の評価が通れば通す", func(t *testing.T) {
		t.Parallel()

		d, work, k := setup(t, `{"policy_plan":{"deployment_identity":{}}}`, map[string]string{stepCILiveLegacy + ".out": liveResult})

		require.NoError(t, runLegacy(liveState(work), d, io.Discard, work))
		assert.Equal(t, []string{stepCILiveDrift, stepCILiveLegacy}, stepsOf(t, k))
	})
}

func Test_structureDeclared(t *testing.T) {
	t.Parallel()

	work := func(t *testing.T, body string) string {
		t.Helper()

		w := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(w, "tree", "conftest", "plan"), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(w, filepath.FromSlash(liveDecl)), []byte(body), 0o600))

		return w
	}

	got, err := structureDeclared(work(t, `{"policy_plan":{"deployment_identity":{"policy_structures":{}}}}`))
	require.NoError(t, err)
	assert.True(t, got, "空の宣言も在るとする")

	got, err = structureDeclared(work(t, `{"policy_plan":{"deployment_identity":{"other":1}}}`))
	require.NoError(t, err)
	assert.False(t, got)

	_, err = structureDeclared(work(t, `not json`))
	require.ErrorIs(t, err, errCILiveRun)

	_, err = structureDeclared(t.TempDir())
	require.ErrorIs(t, err, errCILiveRun, "宣言が無ければ評価できない")
}

func Test_runLiveTool(t *testing.T) {
	t.Parallel()

	d, dir, _ := liveDeps(t, map[string]string{stepCILiveDrift + ".out": "line 123456789012\n", stepCILiveDrift + ".rc": "1"})

	var out bytes.Buffer

	code, raw, err := runLiveTool(liveState(dir), d, &out, dir, stepCILiveDrift, "tabp", "ap-northeast-1")

	require.NoError(t, err)
	assert.Equal(t, 1, code)
	assert.Equal(t, "line 123456789012\n", raw)
	assert.NotContains(t, out.String(), "123456789012", "書き出す出力は12桁の数字を伏せる")
}

func Test_liveVerdict(t *testing.T) {
	t.Parallel()

	out, err := liveVerdict(0, "x", nil)
	require.NoError(t, err)
	assert.Equal(t, "x", out)

	_, err = liveVerdict(1, "", nil)
	require.ErrorIs(t, err, errCILive)

	_, err = liveVerdict(2, "", nil)
	require.ErrorIs(t, err, errCILiveRun)

	want := errors.New("x")
	_, err = liveVerdict(0, "", want)
	require.ErrorIs(t, err, want, "起動の失敗はそのまま返す")
}

func Test_ciLivePermissionsStep(t *testing.T) {
	t.Parallel()

	setup := func(t *testing.T, mutate func(*ciState)) (deps, string, string) {
		t.Helper()

		d, dir, k := liveDeps(t, treeKnobs(t, treePre))
		s := liveState(dir)
		if mutate != nil {
			mutate(&s)
		}
		statePath := filepath.Join(d.root, "tmp", "ci-plan", "admin-identity.json")
		require.NoError(t, os.MkdirAll(filepath.Dir(statePath), 0o700))
		require.NoError(t, s.save(statePath))

		return d, statePath, k
	}

	t.Run("通れば段を終える", func(t *testing.T) {
		t.Parallel()

		d, statePath, _ := setup(t, nil)

		got, err := ciLivePermissionsStep([]string{"-state", statePath, "-work", "tmp/ci-live"}, d, io.Discard)

		require.NoError(t, err)
		assert.Equal(t, "✅ 先行する apply の版の表が、CI の role の実際の本文で期待どおりでした", got)
		s, lerr := loadCIState(statePath)
		require.NoError(t, lerr)
		assert.Contains(t, s.Done, stageLivePermissions)
	})

	t.Run("昇格の plan でなければ何も起動しない", func(t *testing.T) {
		t.Parallel()

		d, statePath, k := setup(t, func(s *ciState) { s.Promotion = false })

		got, err := ciLivePermissionsStep([]string{"-state", statePath, "-work", "tmp/ci-live"}, d, io.Discard)

		require.NoError(t, err)
		assert.Equal(t, "管理アカウントへの昇格の plan ではないので、先行する apply の版の表を評価しません", got)
		assert.Empty(t, readKnob(t, k, "calls.log"))
	})

	t.Run("回復の昇格は、promotion-lock を確かめて段を終え、延期を許さない", func(t *testing.T) {
		t.Parallel()

		d, statePath, k := setup(t, func(s *ciState) { s.Lock.Mode = lockModeRecovery })

		got, err := ciLivePermissionsStep([]string{"-state", statePath, "-work", "tmp/ci-live"}, d, io.Discard)

		require.NoError(t, err)
		assert.Equal(t, "✅ 回復の昇格として、promotion-lock の対象・版・base を確かめました（先行する版の評価は免除）", got)
		assert.Empty(t, readKnob(t, k, "calls.log"))
		s, lerr := loadCIState(statePath)
		require.NoError(t, lerr)
		assert.Contains(t, s.Done, stageLivePermissions)
		assert.False(t, deferralAllowed(s))
	})

	t.Run("Policy の段が終わっていなければ何も起動しない", func(t *testing.T) {
		t.Parallel()

		d, statePath, k := setup(t, func(s *ciState) { s.Done = []string{stagePrepare} })

		_, err := ciLivePermissionsStep([]string{"-state", statePath, "-work", "tmp/ci-live"}, d, io.Discard)

		require.NoError(t, err)
		assert.Empty(t, readKnob(t, k, "calls.log"))
	})

	for name, tc := range map[string]struct {
		mutate      func(*ciState)
		knobs       map[string]string
		want        error
		established bool
	}{
		"判定（期待と違う）":             {nil, map[string]string{stepCILivePermissions + ".rc": "1"}, errCILive, true},
		"評価できない":                {nil, map[string]string{stepCILivePermissions + ".rc": "2"}, errCILiveRun, false},
		"promotion-lock が崩れている": {func(s *ciState) { s.Lock.Mode = "" }, nil, errLockInput, false},
	} {
		t.Run(name+"なら段の失敗を残す", func(t *testing.T) {
			t.Parallel()

			d, dir, _ := liveDeps(t, func() map[string]string {
				knobs := treeKnobs(t, treePost)
				for key, v := range tc.knobs {
					knobs[key] = v
				}

				return knobs
			}())
			s := liveState(dir)
			if tc.mutate != nil {
				tc.mutate(&s)
			}
			statePath := filepath.Join(d.root, "tmp", "ci-plan", "admin-identity.json")
			require.NoError(t, os.MkdirAll(filepath.Dir(statePath), 0o700))
			require.NoError(t, s.save(statePath))

			_, err := ciLivePermissionsStep([]string{"-state", statePath, "-work", "tmp/ci-live"}, d, io.Discard)

			require.ErrorIs(t, err, tc.want)
			got, lerr := loadCIState(statePath)
			require.NoError(t, lerr)
			assert.Equal(t, stageLivePermissions, got.Stage)
			assert.Equal(t, tc.established, got.Established)
		})
	}

	t.Run("-work が無ければ使えない", func(t *testing.T) {
		t.Parallel()

		d, statePath, _ := setup(t, nil)

		_, err := ciLivePermissionsStep([]string{"-state", statePath}, d, io.Discard)
		require.ErrorIs(t, err, errUsage)
	})
}

// make の入口と同じ順で段を起動し、deployment-identity/ADR-0201 決定23 の6を確かめる。
func Test_ciLivePermissions_finish(t *testing.T) {
	t.Parallel()

	lockArgs := func(mode string) []string {
		return []string{"-lock-run-id", "42", "-lock-run-attempt", "1", "-lock-head-sha", liveSHA, "-lock-mode", mode, "-pr-base-sha", liveSHA}
	}
	steps := func(t *testing.T, f *flow, base string, live bool, extra ...string) error {
		t.Helper()

		require.NoError(t, f.step("ci-prepare", append([]string{"-mode", ciModePlan, "-project", "tabp", "-env", "admin", "-root", "identity",
			"-profile", "tabp-admin-ci-plan", "-base", f.base, "-header", f.header, "-state", f.state, "-promotion-route", "-pr-base-ref", base}, extra...)...))
		require.NoError(t, f.step("ci-init", "-state", f.state))
		_ = f.step("ci-plan", "-state", f.state)
		_ = f.step("ci-policy", "-state", f.state, "-work", "tmp/ci-policy", "-policy", f.policy, "-decl", fileWith(t, "{}"), "-layer", fileWith(t, "{}"), "-namespace", "plan.p")
		if live {
			_ = f.step("ci-live-permissions", "-state", f.state, "-work", "tmp/ci-live")
		}
		_ = f.step("ci-permissions", "-state", f.state, "-work", "tmp/ci-permissions", "-decl", fileWith(t, `{}`))
		_ = f.step("ci-bootstrap-close", "-state", f.state)
		_ = f.step("ci-upload", "-state", f.state)

		return f.step("ci-finish", "-state", f.state)
	}

	t.Run("通常の昇格で先行する版の評価の段が走らなければ、権限の段が延期なしで通っても finish が落とす", func(t *testing.T) {
		t.Parallel()
		f := newFlow(t, nil)

		err := steps(t, f, "admin", false, lockArgs(lockModeNormal)...)

		require.ErrorIs(t, err, errCINotEstablished)
		assert.Equal(t, 2, exitCode(err))
		assert.Contains(t, err.Error(), "失敗の段: "+stageLivePermissions)
		assert.Equal(t, "tabp ap-northeast-1\n", readKnob(t, f.k, "permissions.args"), "延期を許さずに権限の段を起動する")
	})

	t.Run("回復の昇格は、先行する版の評価を免除して finish まで通り、権限の段に延期を許さない", func(t *testing.T) {
		t.Parallel()
		f := newFlow(t, nil)

		require.NoError(t, steps(t, f, "admin", true, lockArgs(lockModeRecovery)...))
		assert.Equal(t, "tabp ap-northeast-1\n", readKnob(t, f.k, "permissions.args"))
		assert.NotContains(t, f.calls(), stepGitFetch, "版の木を取り出さない")
	})

	t.Run("昇格でない plan は、先行する版の評価の段を要らず、権限の段に延期を許さない", func(t *testing.T) {
		t.Parallel()
		f := newFlow(t, nil)

		require.NoError(t, steps(t, f, "release/v0.2.0", true))
		assert.Equal(t, "tabp ap-northeast-1\n", readKnob(t, f.k, "permissions.args"))
	})
}

func Test_ciPrepareStep_lock(t *testing.T) {
	t.Parallel()

	lockArgs := []string{"-lock-run-id", "42", "-lock-run-attempt", "1", "-lock-head-sha", liveSHA, "-lock-mode", "normal", "-pr-base-sha", liveSHA}
	prepare := func(f *flow, root string, extra ...string) error {
		return f.step("ci-prepare", append([]string{"-mode", ciModePlan, "-project", "tabp", "-env", "admin", "-root", root,
			"-profile", "tabp-admin-ci-plan", "-base", f.base, "-header", f.header, "-state", f.state}, extra...)...)
	}

	t.Run("昇格の宛先への Pull Request なら、promotion-lock を残し、版の評価の段を要る", func(t *testing.T) {
		t.Parallel()
		f := newFlow(t, nil)

		require.NoError(t, prepare(f, "identity", append([]string{"-pr-base-ref", "admin", "-promotion-route"}, lockArgs...)...))
		s, err := loadCIState(f.state)
		require.NoError(t, err)
		assert.True(t, s.Promotion)
		assert.Equal(t, goodLock(), s.Lock)
		assert.Contains(t, ciRequired(s), stageLivePermissions)
	})

	t.Run("リリース線への Pull Request なら、昇格ではなく、版の評価の段を要らない", func(t *testing.T) {
		t.Parallel()
		f := newFlow(t, nil)

		require.NoError(t, prepare(f, "identity", "-pr-base-ref", "release/v0.2.0", "-promotion-route", "-lock-run-id", "", "-lock-mode", ""))
		s, err := loadCIState(f.state)
		require.NoError(t, err)
		assert.False(t, s.Promotion)
		assert.NotContains(t, ciRequired(s), stageLivePermissions)
	})

	for name, tc := range map[string]struct {
		root  string
		extra []string
		want  error
	}{
		"昇格で promotion-lock が無い":           {"identity", []string{"-pr-base-ref", "admin", "-promotion-route"}, errLockInput},
		"Pull Request の base が空":           {"identity", append([]string{"-pr-base-ref", "", "-promotion-route"}, lockArgs...), errRoute},
		"昇格でないのに promotion-lock がある":       {"identity", append([]string{"-pr-base-ref", "release/v0.2.0", "-promotion-route"}, lockArgs...), errRoute},
		"昇格の経路を決めない入口に promotion-lock がある": {"identity", lockArgs, errUsage},
		"権限の段を要らない入口に昇格の経路":                {"workload", append([]string{"-pr-base-ref", "admin", "-promotion-route"}, lockArgs...), errUsage},
	} {
		t.Run(name+"なら prepare が落ち、state を残さない", func(t *testing.T) {
			t.Parallel()
			f := newFlow(t, nil)

			require.ErrorIs(t, prepare(f, tc.root, tc.extra...), tc.want)
			assert.NoFileExists(t, f.state)
		})
	}

	t.Run("通常の昇格で版の評価が通れば、権限の段は bootstrap-check に延期を許す", func(t *testing.T) {
		t.Parallel()
		f := newFlow(t, nil)
		require.NoError(t, prepare(f, "identity", append([]string{"-pr-base-ref", "admin", "-promotion-route"}, lockArgs...)...))
		s, err := loadCIState(f.state)
		require.NoError(t, err)
		s.Done = append(s.Done, stageInit, stagePlan, stagePolicy, stageLivePermissions)
		require.NoError(t, s.save(f.state))
		require.NoError(t, os.WriteFile(s.JSON, []byte(`{}`), 0o600))

		require.NoError(t, f.step("ci-permissions", "-state", f.state, "-work", "tmp/ci-permissions", "-decl", fileWith(t, `{}`)))
		assert.Equal(t, "tabp ap-northeast-1 "+permissionsAllowDeferral+"\n", readKnob(t, f.k, "permissions.args"))
	})
}

func Test_evaluatedAll(t *testing.T) {
	t.Parallel()

	require.NoError(t, evaluatedAll(liveResult))
	require.NoError(t, evaluatedAll("# 結果: 1 件のうち NG 0 件\n"), "1件ちょうどは評価した")
	require.NoError(t, evaluatedAll("# 評価器の確認: 落ちるべき文書が NG になった\n# S3 と IAM: ok 3 件、NG 0 件\n# 結果: 3 件のうち NG 0 件\n"),
		"見出しと区分の行の NG の文字は通す")

	for name, out := range map[string]string{
		"空の出力":            "",
		"0件の結果":           "# 結果: 0 件のうち NG 0 件\n",
		"NG のある結果":        "# 結果: 3 件のうち NG 1 件\n",
		"行の途中の結果の文":       "x # 結果: 3 件のうち NG 0 件\n",
		"結果の行の後ろに続き":      "# 結果: 3 件のうち NG 0 件 x\n",
		"成功の結果の後に NG の結果": "# 結果: 3 件のうち NG 0 件\n# 結果: 3 件のうち NG 1 件\n",
		"結果の行が最後でない":      "# 結果: 3 件のうち NG 0 件\n# S3 と IAM: ok 3 件、NG 0 件\n",
		"結果の行が2つ":         "# 結果: 3 件のうち NG 0 件\n# 結果: 3 件のうち NG 0 件\n",
		"NG の結果の後に成功の結果":  "# 結果: 3 件のうち NG 1 件\n# 結果: 3 件のうち NG 0 件\n",
		"0件の結果の後に成功の結果":   "# 結果: 0 件のうち NG 0 件\n# 結果: 3 件のうち NG 0 件\n",
		"NG の明細と成功の結果":    "NG  plan: s3:GetObject が allowed\n# 結果: 3 件のうち NG 0 件\n",
		"SKIP の行と成功の結果":   "SKIP  plan: 3 行を確かめない\n# 結果: 3 件のうち NG 0 件\n",
	} {
		t.Run(name+"なら評価できない", func(t *testing.T) {
			t.Parallel()

			require.ErrorIs(t, evaluatedAll(out), errCILiveRun)
		})
	}
}
