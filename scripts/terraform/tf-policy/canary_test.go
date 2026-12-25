package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/regotest"
	"scripts/lib/xerrors"

	"scripts/lib/toolrun/tooltest"
)

const layerWithNulls = `{"layer_decl": {"attachments": {
	"aws_s3_bucket_acl": {"parent_arguments": {"aws_s3_bucket": {"acl": null, "grant": "x"}}},
	"aws_s3_bucket_website_configuration": {"parent_arguments": {"aws_s3_bucket": {"website": null}}}},
	"unrelated_deprecated_arguments": {"aws_s3_bucket": {"policy": {"unwritten": null}, "region": {"unwritten": "x"}}}}}`

const (
	policyOK     = "package plan.p\n\ndeny contains msg if {\n\tfalse\n\tmsg := \"[PLAN-IAM-01] x\"\n}\n"
	policyTestOK = "package plan.p_test\n\ntest_violation_x if { \"[PLAN-IAM-01]\" }\n\ntest_pass_x if true\n"
)

func policyTree(t *testing.T) string {
	t.Helper()
	files := map[string]string{"iam_action_wildcard.rego": policyOK, "iam_action_wildcard_test.rego": policyTestOK, "lib/input.rego": "package plan.lib\n"}
	for _, pat := range canaryExcluded {
		files[filepath.Base(pat[:len(pat)-len("*.rego")])+"x.rego"] = "package plan.excluded\n"
	}
	return tree(t, files)
}

func Test_canaryCases(t *testing.T) {
	t.Parallel()

	t.Run("通るケースと落ちるケースを持ち、名前は重ならない", func(t *testing.T) {
		t.Parallel()
		cases := canaryCases(t.TempDir(), []byte(layerWithNulls), "    acl = null")
		names := map[string]bool{}
		pass := 0
		for _, c := range cases {
			assert.False(t, names[c.name], c.name)
			names[c.name] = true
			assert.NotEmpty(t, c.pattern, c.name)
			if c.pass {
				pass++
			}
		}
		assert.Equal(t, 2, pass, "ok と aws-unwritten")
		assert.Len(t, cases, 14)
	})

	t.Run("上限を超えたテストの落ち方は、そのケースだけが極小の上限で確かめる", func(t *testing.T) {
		t.Parallel()
		var timed []string
		for _, c := range canaryCases(t.TempDir(), []byte(layerWithNulls), "    acl = null") {
			if c.timeout {
				timed = append(timed, c.name+" "+c.pattern)
			}
		}
		assert.Equal(t, []string{"test-timeout eval_cancel_error"}, timed)
	})
}

func Test_dig(t *testing.T) {
	t.Parallel()

	t.Run("入れ子の map をたどる", func(t *testing.T) {
		t.Parallel()
		d := map[string]any{"a": map[string]any{"b": map[string]any{"c": 1}}}
		got, ok := dig(d, "a", "b")
		require.True(t, ok)
		assert.Equal(t, map[string]any{"c": 1}, got)
		_, ok = dig(d, "a", "x")
		assert.False(t, ok)
	})
}

func Test_awsNullValues(t *testing.T) {
	t.Parallel()

	t.Run("親の引数で null のものと、書かないときの値が null の非推奨の引数を並べる", func(t *testing.T) {
		t.Parallel()
		got, err := awsNullValues([]byte(layerWithNulls))
		require.NoError(t, err)
		assert.Equal(t, "    acl = null\n    policy = null\n    website = null", got)
	})

	t.Run("0件なら errCanary", func(t *testing.T) {
		t.Parallel()
		_, err := awsNullValues([]byte(`{"layer_decl": {}}`))
		require.ErrorIs(t, err, errCanary)
	})

	t.Run("JSON でなければ errRead", func(t *testing.T) {
		t.Parallel()
		_, err := awsNullValues([]byte("x"))
		require.ErrorIs(t, err, errRead)
	})
}

func Test_copyPolicy(t *testing.T) {
	t.Parallel()

	t.Run("木を写し、外すパターンに当たる直下の rego だけを外す", func(t *testing.T) {
		t.Parallel()
		src := policyTree(t)
		require.NoError(t, writeText(filepath.Join(src, "lib", "finops_helper.rego"), "package plan.lib\n"))
		dst := filepath.Join(t.TempDir(), "rego")
		require.NoError(t, copyPolicy(src, dst))
		assert.FileExists(t, filepath.Join(dst, "iam_action_wildcard.rego"))
		assert.FileExists(t, filepath.Join(dst, "lib", "finops_helper.rego"), "下の階層は外さない")
		assert.NoFileExists(t, filepath.Join(dst, "account_baselinex.rego"))
	})

	t.Run("package が plan.env_ で始まる rego は、置き場に依らずテストも含めて外す", func(t *testing.T) {
		t.Parallel()
		src := policyTree(t)
		require.NoError(t, writeText(filepath.Join(src, "lib", "wiring.rego"), "package plan.env_wiring\n\ndeny contains \"x\" if false\n"))
		require.NoError(t, writeText(filepath.Join(src, "wiring_test.rego"), "package plan.env_wiring_test\n\ntest_pass_x if true\n"))
		dst := filepath.Join(t.TempDir(), "rego")
		require.NoError(t, copyPolicy(src, dst))
		assert.NoFileExists(t, filepath.Join(dst, "lib", "wiring.rego"))
		assert.NoFileExists(t, filepath.Join(dst, "wiring_test.rego"))
		assert.FileExists(t, filepath.Join(dst, "iam_action_wildcard.rego"))
	})

	t.Run("当たらないパターンがあれば errCanary", func(t *testing.T) {
		t.Parallel()
		src := tree(t, map[string]string{"iam_action_wildcard.rego": policyOK})
		err := copyPolicy(src, filepath.Join(t.TempDir(), "rego"))
		require.ErrorIs(t, err, errCanary)
		assert.Contains(t, err.Error(), "account_baseline*.rego")
	})

	t.Run("木が無ければ errRead", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, copyPolicy(filepath.Join(t.TempDir(), "none"), t.TempDir()), errRead)
	})
}

func Test_buildCase(t *testing.T) {
	t.Parallel()

	t.Run("宣言と構成と書き換えを置く", func(t *testing.T) {
		t.Parallel()
		dir := filepath.Join(t.TempDir(), "c")
		c := canaryCase{name: "x", main: "m", data: func(d map[string]any) { d["extra"] = true }, extra: func(c string) error {
			return writeText(filepath.Join(c, "marker"), "")
		}}
		require.NoError(t, buildCase(dir, policyTree(t), []byte("D"), []byte("L"), c))
		assert.Equal(t, "D", readText(t, filepath.Join(dir, "rego", "decl.json")), "Rego のテストの宣言は、make と同じく木の直下に置く")
		assert.Equal(t, "L", readText(t, filepath.Join(dir, "layer-decl.json")))
		assert.Equal(t, canaryLayer+"\n", readText(t, filepath.Join(dir, "layer.json")))
		var data map[string]any
		require.NoError(t, json.Unmarshal([]byte(readText(t, filepath.Join(dir, "data.json"))), &data))
		assert.Equal(t, true, data["extra"])
		assert.Equal(t, "m\n", readText(t, filepath.Join(dir, "base/usecases/x/reference/main.tf")))
		assert.Equal(t, canaryPolicyInput, readText(t, filepath.Join(dir, "base/usecases/x/reference/tests/policy-input.tftest.hcl")))
		assert.FileExists(t, filepath.Join(dir, "marker"))
	})

	t.Run("層の宣言を差し替える", func(t *testing.T) {
		t.Parallel()
		dir := filepath.Join(t.TempDir(), "c")
		c := canaryCase{name: "x", main: "m", layer: func(map[string]any) []byte { return []byte("{}") }}
		require.NoError(t, buildCase(dir, policyTree(t), nil, nil, c))
		assert.Equal(t, "{}\n", readText(t, filepath.Join(dir, "layer.json")))
	})
}

// chainDir は、policyChain が読む配置を、偽の道具の出力（<段>.out）とともに建てる。
func chainDir(t *testing.T, verify, plan, conftest string) string {
	t.Helper()
	files := map[string]string{
		"rego/p.rego": policyOK, "rego/p_test.rego": policyTestOK,
		"rego/decl.json": "{}", "layer-decl.json": "{}", "data.json": `{"policy_plan":{"provider_format_version":"1.0"}}`,
		"layer.json": `{"layer":1}`, "out/provider-schema.json": `{"schema":1}`,
		"base/usecases/x/reference/tests/policy-input.tftest.hcl": "", "base/usecases/x/reference/plan.out": plan,
		"verify.out": verify, "apply/conftest.out": conftest,
	}
	return tree(t, files)
}

func Test_policyChain(t *testing.T) {
	t.Parallel()

	const verifyOK = `[{"package":"data.plan.p_test","name":"test_violation_x","duration":1},{"package":"data.plan.p_test","name":"test_pass_x","duration":1}]`
	const resultOK = `[{"filename":"Combined","namespace":"plan.p","successes":1}]`

	t.Run("段を順に走らせ、評価の数が宣言と合えば通る", func(t *testing.T) {
		t.Parallel()
		dir := chainDir(t, verifyOK, planOK, resultOK)
		tool, calls := fakeTool(t)
		out, err := policyChain(dir, "/d", stepVerify, tool, map[string][]byte{})
		require.NoError(t, err, out)
		assert.Contains(t, out, "✅ plan.p: 規則 1 件を評価し、違反はありません")
		root := filepath.Join(dir, "base/usecases/x/reference")
		assert.Equal(t, []string{dir + " verify ", root + " init /d/usecases__x__reference", root + " plan /d/usecases__x__reference", dir + " deprecated ", filepath.Join(dir, "apply") + " conftest "}, calls())
		assert.FileExists(t, filepath.Join(dir, "out", "inputs", "x.json"))
		assert.FileExists(t, filepath.Join(dir, "apply", "out", "inputs", "x.json"), "本走査と同じ配置に入力を写す")
		assert.FileExists(t, filepath.Join(dir, "apply", "rego", "p.rego"))
		assert.NoFileExists(t, filepath.Join(dir, "apply", "rego", "p_test.rego"), "テストの rego は写さない")
		assert.Equal(t, `{"policy_plan":{"provider_format_version":"1.0"}}`, readText(t, filepath.Join(dir, "apply", "data.json")))
		assert.Equal(t, `{"layer":1}`, readText(t, filepath.Join(dir, "apply", "layer.json")))
		assert.Equal(t, `{"schema":1}`, readText(t, filepath.Join(dir, "apply", "out", "provider-schema.json")), "非推奨の引数の一覧を渡す")
	})

	t.Run("同じ Rego の木と宣言と上限なら opa test を1回だけ起動する", func(t *testing.T) {
		t.Parallel()
		verified := map[string][]byte{}
		tool, calls := fakeTool(t)
		for range 2 {
			dir := chainDir(t, verifyOK, planOK, resultOK)
			_, err := policyChain(dir, "/d", stepVerify, tool, verified)
			require.NoError(t, err)
		}
		assert.Equal(t, 1, countCalls(calls(), "verify "))
	})

	for name, c := range map[string]struct {
		verify, plan, conftest, failStep, want string
	}{
		"Rego のテストが落ちる":          {verify: `[{"package":"data.plan.p_test","name":"test_pass_x","duration":1},{"package":"data.plan.p_test","name":"test_violation_x","fail":true}]`, plan: planOK, conftest: resultOK, want: "Rego のテストが落ちました"},
		"Rego のテストが上限を超える":       {verify: `[{"package":"data.plan.p_test","name":"test_pass_x","duration":1},{"package":"data.plan.p_test","name":"test_violation_x","error":{"code":"eval_cancel_error","message":"context deadline exceeded"}}]`, plan: planOK, conftest: resultOK, want: "plan.p_test.test_violation_x: eval_cancel_error"},
		"init が落ちる":              {verify: verifyOK, plan: planOK, conftest: resultOK, failStep: "init", want: "の init"},
		"plan が落ちる":              {verify: verifyOK, plan: planOK, conftest: resultOK, failStep: "plan", want: "tf-policy が落ちたディレクトリ"},
		"test_plan が2件":          {verify: verifyOK, plan: planOK + planOK, conftest: resultOK, want: "test_plan が 2 件"},
		"非推奨の引数を取り出せない":          {verify: verifyOK, plan: planOK, conftest: resultOK, failStep: "deprecated", want: "非推奨の引数を取り出せません"},
		"Conftest の結果が JSON でない": {verify: verifyOK, plan: planOK, conftest: "x", want: "conftest の結果を解釈できません"},
		"違反がある":                  {verify: verifyOK, plan: planOK, conftest: `[{"namespace":"plan.p","failures":[{"msg":"[PLAN-IAM-01] v"}]}]`, want: "[PLAN-IAM-01] v"},
		"評価されない名前空間":             {verify: verifyOK, plan: planOK, conftest: `[{"namespace":"plan.p","successes":0}]`, want: "plan.p: ❌ 名前空間の規則が1つも評価されていません"},
	} {
		t.Run(name+"なら落ちる", func(t *testing.T) {
			t.Parallel()
			dir := chainDir(t, c.verify, c.plan, c.conftest)
			markFailStep(t, dir, c.failStep)
			tool, _ := fakeTool(t)
			out, err := policyChain(dir, "/d", stepVerify, tool, map[string][]byte{})
			require.Error(t, err)
			assert.Contains(t, out+err.Error(), c.want)
		})
	}

	for step, before := range map[string][]string{
		stepVerify:     nil,
		stepInit:       {stepVerify},
		stepDeprecated: {stepVerify, stepInit, stepPlan},
		stepConftest:   {stepVerify, stepInit, stepPlan, stepDeprecated},
	} {
		t.Run(step+" を起動できなければ、後の段を起動せずに errTool", func(t *testing.T) {
			t.Parallel()
			dir := chainDir(t, verifyOK, planOK, resultOK)
			fake, calls := fakeTool(t)
			tool := missingWhere(fake, func(_, s string) bool { return s == step })
			verified := map[string][]byte{}
			_, err := policyChain(dir, "/d", stepVerify, tool, verified)
			require.ErrorIs(t, err, errTool)
			require.NotErrorIs(t, err, errFailed)
			assert.Equal(t, 2, exitCode(err))
			assert.Equal(t, before, startedSteps(calls()))
			if step == stepVerify {
				assert.Empty(t, verified, "起動できなかった verify の結果を持ち回らない")
			}
		})
	}

	t.Run("init がシグナルで終われば errTool", func(t *testing.T) {
		t.Parallel()
		dir := chainDir(t, verifyOK, planOK, resultOK)
		f := tooltest.New(t)
		f.Set(stepVerify, "out", verifyOK)
		f.Set(stepInit, "kill", "")
		_, err := policyChain(dir, "/d", stepVerify, f.Tool(), map[string][]byte{})
		require.ErrorIs(t, err, errTool)
		assert.Contains(t, err.Error(), "がシグナルで終わりました")
	})

	rcTool := func(t *testing.T) *tooltest.Fake {
		t.Helper()
		f := tooltest.New(t)
		f.Set(stepVerify, "out", verifyOK)
		f.Set(stepVerify, "rc", "1")
		f.Set(stepPlan, "out", planOK)
		f.Set(stepConftest, "out", resultOK)
		f.Set(stepConftest, "rc", "1")
		return f
	}

	t.Run("対照: verify と conftest の 0 以外の終了コードは捨てて結果を読む", func(t *testing.T) {
		t.Parallel()
		out, err := policyChain(chainDir(t, verifyOK, planOK, resultOK), "/d", stepVerify, rcTool(t).Tool(), map[string][]byte{})
		require.NoError(t, err, out)
	})

	for _, step := range []string{stepInit, stepDeprecated} {
		t.Run("対照: "+step+" の 0 以外の終了コードは errFailed で終了コードは 1", func(t *testing.T) {
			t.Parallel()
			f := rcTool(t)
			f.Set(step, "rc", "1")
			_, err := policyChain(chainDir(t, verifyOK, planOK, resultOK), "/d", stepVerify, f.Tool(), map[string][]byte{})
			require.ErrorIs(t, err, errFailed)
			require.NotErrorIs(t, err, errTool)
			assert.Equal(t, 1, exitCode(err))
		})
	}

	t.Run("Policy の形が崩れていれば Conftest を起動せずに落ちる", func(t *testing.T) {
		t.Parallel()
		dir := chainDir(t, verifyOK, planOK, resultOK)
		require.NoError(t, appendText(filepath.Join(dir, "rego", "p.rego"), "\nwarn contains \"w\" if false\n"))
		tool, calls := fakeTool(t)
		out, err := policyChain(dir, "/d", stepVerify, tool, map[string][]byte{})
		require.ErrorIs(t, err, errFailed)
		assert.Contains(t, out, "deny contains 以外の形")
		assert.Empty(t, calls())
	})
}

func Test_verifyKey(t *testing.T) {
	t.Parallel()

	t.Run("Rego か宣言の中身か段が変われば鍵が変わる", func(t *testing.T) {
		t.Parallel()
		dir := tree(t, map[string]string{"rego/decl.json": "a", "layer-decl.json": "b"})
		files := []regotest.File{{Rel: "p.rego", Src: "x"}}
		k1, err := verifyKey(dir, stepVerify, files)
		require.NoError(t, err)
		again, err := verifyKey(dir, stepVerify, files)
		require.NoError(t, err)
		assert.Equal(t, k1, again, "対照: 同じ入力なら同じ鍵")
		k2, err := verifyKey(dir, stepVerify, []regotest.File{{Rel: "p.rego", Src: "y"}})
		require.NoError(t, err)
		k4, err := verifyKey(dir, stepVerifyTimeout, files)
		require.NoError(t, err)
		require.NoError(t, writeText(filepath.Join(dir, "rego", "decl.json"), "c"))
		k3, err := verifyKey(dir, stepVerify, files)
		require.NoError(t, err)
		assert.NotEqual(t, k1, k2)
		assert.NotEqual(t, k1, k3)
		assert.NotEqual(t, k1, k4, "段の違うケースは結果を持ち回らない")
	})

	t.Run("宣言が無ければ errRead", func(t *testing.T) {
		t.Parallel()
		_, err := verifyKey(t.TempDir(), stepVerify, nil)
		require.ErrorIs(t, err, errRead)
	})
}

func Test_runCanary(t *testing.T) {
	t.Parallel()

	argsWith := canaryArgsWith
	args := func(t *testing.T) []string {
		t.Helper()
		return argsWith(t, "tmp/w")
	}

	t.Run("期待どおりでないケースを名指して errCanary", func(t *testing.T) {
		t.Parallel()
		tool, _ := fakeTool(t)
		var out bytes.Buffer
		err := runCanary(args(t), &out, tool, tree(t, nil))
		require.ErrorIs(t, err, errCanary)
		assert.Contains(t, err.Error(), "ok ")
		assert.Contains(t, out.String(), "--- canary ok の出力")
	})

	t.Run("上限を超えたテストのケースだけを、極小の上限の段で opa test にかける", func(t *testing.T) {
		t.Parallel()
		tool, calls := fakeTool(t)
		require.ErrorIs(t, runCanary(args(t), &bytes.Buffer{}, tool, tree(t, nil)), errCanary, "偽の道具では canary が成り立たない")
		timed, normal := stepDirs(calls(), stepVerifyTimeout), stepDirs(calls(), stepVerify)
		assert.Equal(t, []string{"test-timeout"}, timed)
		assert.NotContains(t, normal, "test-timeout")
		assert.Contains(t, normal, "ok", "対照: ほかのケースは本走査と同じ上限の段で走る")
	})

	t.Run("道具を起動できなければ、ケースの不成立に畳まずに errTool で終了コードは 2", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		err := runCanary(args(t), &out, tooltest.Missing, tree(t, nil))
		require.ErrorIs(t, err, errTool)
		require.NotErrorIs(t, err, errCanary)
		assert.Equal(t, 2, exitCode(err))
		assert.NotContains(t, out.String(), "--- canary")
		assert.NotContains(t, err.Error(), "それまでに落ちたケース", "最初のケースで打ち切れば、名指す先のケースは無い")
	})

	t.Run("落ちることを期待するケースで道具を起動できなくても、期待どおりに落ちたと数えずに errTool", func(t *testing.T) {
		t.Parallel()
		fake, _ := fakeTool(t)
		tool := missingWhere(fake, func(d, step string) bool { return step == stepVerify && filepath.Base(d) == "failing-rego-test" })
		var out bytes.Buffer
		err := runCanary(args(t), &out, tool, tree(t, nil))
		require.ErrorIs(t, err, errTool)
		require.NotErrorIs(t, err, errCanary)
		assert.Equal(t, 2, exitCode(err))
		assert.Contains(t, out.String(), "--- canary ok の出力", "先のケースは偽の道具で期待どおりでない")
		assert.Contains(t, err.Error(), "canary failing-rego-test で打ち切りました（それまでに落ちたケース: ok ")
	})

	t.Run("層の宣言から null の値を組めなければ errCanary", func(t *testing.T) {
		t.Parallel()
		a := args(t)
		layer := filepath.Join(t.TempDir(), "layer.json")
		require.NoError(t, os.WriteFile(layer, []byte(`{"layer_decl":{}}`), 0o600))
		a[9] = layer
		tool, calls := fakeTool(t)
		require.ErrorIs(t, runCanary(a, &bytes.Buffer{}, tool, tree(t, nil)), errCanary)
		assert.Empty(t, calls())
	})

	t.Run("宣言を読めなければ errRead", func(t *testing.T) {
		t.Parallel()
		a := args(t)
		a[7] = filepath.Join(t.TempDir(), "none")
		tool, _ := fakeTool(t)
		require.ErrorIs(t, runCanary(a, &bytes.Buffer{}, tool, tree(t, nil)), errRead)
	})

	t.Run("引数の誤りは errUsage", func(t *testing.T) {
		t.Parallel()
		tool, _ := fakeTool(t)
		require.ErrorIs(t, runCanary([]string{"-data", "rel"}, &bytes.Buffer{}, tool, tree(t, nil)), errUsage)
	})

	t.Run("-work が tmp/ の下の相対パスでなければ、何も消さず道具も起動せずに、-work を名指す errUsage で終了コードは 2", func(t *testing.T) {
		t.Parallel()
		for _, work := range []string{
			"", ".", "tmp", "tmp/", "tmp/.", "<root>/keep", "keep", "tmp/../keep", "../x", "TMP/x",
			"tmp/out", "tmp/out/w", "tmp/self",
		} {
			t.Run(work, func(t *testing.T) {
				t.Parallel()
				assertCanaryWorkRejected(t, work)
			})
		}
	})

	t.Run("-work を2度渡せば後の値を使う", func(t *testing.T) {
		t.Parallel()
		world, root, _ := workWorld(t)
		before := snapshot(t, world)
		tool, calls := fakeTool(t)
		err := runCanary(append(argsWith(t, "tmp/c/work"), "-work", "../x"), &bytes.Buffer{}, tool, root)
		require.ErrorIs(t, err, errUsage)
		assert.Contains(t, err.Error(), `-work "../x"`)
		assert.Empty(t, calls())
		assert.Equal(t, before, snapshot(t, world))

		require.ErrorIs(t, runCanary(append(argsWith(t, "../x"), "-work", "tmp/c/work"), &bytes.Buffer{}, tool, root), errCanary)
		assert.DirExists(t, filepath.Join(root, "tmp", "c", "work", "ok"))
	})

	t.Run("-work だけを作り直し、tmp/ 自身・兄弟・tmp/ の外を残す", func(t *testing.T) {
		t.Parallel()
		for _, work := range []string{"tmp/c/work", "./tmp/c/work"} {
			t.Run(work, func(t *testing.T) {
				t.Parallel()
				world, root, _ := workWorld(t)
				before := snapshot(t, world)
				tool, calls := fakeTool(t)
				require.ErrorIs(t, runCanary(argsWith(t, work), &bytes.Buffer{}, tool, root), errCanary, "偽の道具では期待どおりにならない")
				after := snapshot(t, world)
				assertUnchangedOutside(t, before, after, filepath.Join("root", "tmp", "c", "work"))
				assert.NotContains(t, after, filepath.Join("root", "tmp", "c", "work", "old"), "前回の中身は消す")
				require.NotEmpty(t, calls())
				assert.True(t, strings.HasPrefix(calls()[0], filepath.Join(root, "tmp", "c", "work")+string(filepath.Separator)), "道具は絶対パスの fixture で起動する: %s", calls()[0])
			})
		}
	})

	t.Run("root が相対パスでも、道具は絶対パスの fixture で起動する", func(t *testing.T) {
		t.Parallel()
		_, root, _ := workWorld(t)
		cwd, err := os.Getwd()
		require.NoError(t, err)
		rel, err := filepath.Rel(cwd, root)
		require.NoError(t, err)
		require.False(t, filepath.IsAbs(rel))
		fake, _ := fakeTool(t)
		var dirs []string
		tool := func(ctx context.Context, d string, env []string, step string, _ ...string) *exec.Cmd {
			dirs = append(dirs, d)
			return fake(ctx, d, env, step)
		}
		require.ErrorIs(t, runCanary(argsWith(t, "tmp/c/work"), &bytes.Buffer{}, tool, rel), errCanary)
		require.NotEmpty(t, dirs)
		for _, d := range dirs {
			assert.True(t, filepath.IsAbs(d), d)
			assert.True(t, strings.HasPrefix(d, filepath.Join(root, "tmp", "c", "work")+string(filepath.Separator)), d)
		}
	})

	t.Run("root に tmp/ が無ければ作って建てる", func(t *testing.T) {
		t.Parallel()
		root := tree(t, map[string]string{"keep/f": "keep"})
		tool, _ := fakeTool(t)
		require.ErrorIs(t, runCanary(argsWith(t, "tmp/c/work"), &bytes.Buffer{}, tool, root), errCanary)
		assert.DirExists(t, filepath.Join(root, "tmp", "c", "work", "ok"))
		assert.FileExists(t, filepath.Join(root, "keep", "f"))
	})

	git := func(t *testing.T, dir string, args ...string) {
		t.Helper()
		c := exec.CommandContext(t.Context(), "git", append([]string{"-c", "core.hooksPath=/dev/null"}, args...)...)
		c.Dir = dir
		out, err := c.CombinedOutput()
		require.NoError(t, err, string(out))
	}

	t.Run("tmp/ 自身が git の追跡している外への symlink なら使い方の誤りで、先を消さない", func(t *testing.T) {
		t.Parallel()
		world := tree(t, map[string]string{"root/keep/f": "keep", "elsewhere/c/work/old": "old", "elsewhere/stale.txt": "stale"})
		root, elsewhere := filepath.Join(world, "root"), filepath.Join(world, "elsewhere")
		require.NoError(t, os.Symlink(elsewhere, filepath.Join(root, "tmp")))
		git(t, root, "init", "-q")
		git(t, root, "add", "tmp")
		before := snapshot(t, elsewhere)
		tool, calls := fakeTool(t)
		err := runCanary(argsWith(t, "tmp/c/work"), &bytes.Buffer{}, tool, root)
		require.ErrorIs(t, err, errUsage)
		assert.Equal(t, 2, exitCode(err))
		assert.Empty(t, calls())
		assert.Equal(t, before, snapshot(t, elsewhere))
	})

	t.Run("tmp/ 自身が git の追跡していない外への symlink なら、その先を tmp/ として建て、先の兄弟を残す", func(t *testing.T) {
		t.Parallel()
		world := tree(t, map[string]string{"root/keep/f": "keep", "elsewhere/c/data/f": "data", "elsewhere/stale.txt": "stale"})
		root, elsewhere := filepath.Join(world, "root"), filepath.Join(world, "elsewhere")
		require.NoError(t, os.Symlink(elsewhere, filepath.Join(root, "tmp")))
		git(t, root, "init", "-q")
		tool, _ := fakeTool(t)
		require.ErrorIs(t, runCanary(argsWith(t, "tmp/c/work"), &bytes.Buffer{}, tool, root), errCanary, "偽の道具では期待どおりにならない")
		assert.DirExists(t, filepath.Join(elsewhere, "c", "work", "ok"))
		assert.FileExists(t, filepath.Join(elsewhere, "c", "data", "f"))
		assert.FileExists(t, filepath.Join(elsewhere, "stale.txt"))
		assert.FileExists(t, filepath.Join(root, "keep", "f"))
	})
}

func Test_planCanary(t *testing.T) {
	t.Parallel()

	t.Run("root を runCanary へ渡す", func(t *testing.T) {
		t.Parallel()
		ref := tree(t, map[string]string{"versions.tf": "", ".terraform.lock.hcl": "", "decl.json": "{}", "layer.json": layerWithNulls})
		args := func(work string) []string {
			return []string{"-data", t.TempDir(), "-work", work, "-policy", policyTree(t),
				"-decl", filepath.Join(ref, "decl.json"), "-layer", filepath.Join(ref, "layer.json"), "-reference", ref}
		}
		world, root, _ := workWorld(t)
		before := snapshot(t, world)
		tool, calls := fakeTool(t)
		require.ErrorIs(t, planCanary(root)(args("tmp/out/w"), &bytes.Buffer{}, tool), errUsage, "root の tmp/out は外を指す")
		assert.Empty(t, calls())
		assert.Equal(t, before, snapshot(t, world))

		require.ErrorIs(t, planCanary(root)(args("tmp/c/work"), &bytes.Buffer{}, tool), errCanary)
		assert.DirExists(t, filepath.Join(root, "tmp", "c", "work", "ok"))
	})
}

func Test_writeText(t *testing.T) {
	t.Parallel()

	t.Run("親を作って書き、親がファイルなら失敗する", func(t *testing.T) {
		t.Parallel()
		p := filepath.Join(t.TempDir(), "a", "b")
		require.NoError(t, writeText(p, "x"))
		assert.Equal(t, "x", readText(t, p))
		require.Error(t, writeText(filepath.Join(p, "c"), "x"))
	})
}

func Test_appendText(t *testing.T) {
	t.Parallel()

	t.Run("末尾に足し、無ければ失敗する", func(t *testing.T) {
		t.Parallel()
		p := filepath.Join(tree(t, map[string]string{"f": "a"}), "f")
		require.NoError(t, appendText(p, "b"))
		assert.Equal(t, "ab", readText(t, p))
		require.Error(t, appendText(filepath.Join(t.TempDir(), "none"), "b"))
	})
}

// canaryArgsWith は、-work を work にした runCanary の引数を、一時ディレクトリの宣言と Policy の木で組む。
func canaryArgsWith(t *testing.T, work string) []string {
	t.Helper()
	ref := tree(t, map[string]string{"versions.tf": "", ".terraform.lock.hcl": "", "decl.json": "{}", "layer.json": layerWithNulls})
	return []string{"-data", t.TempDir(), "-work", work, "-policy", policyTree(t),
		"-decl", filepath.Join(ref, "decl.json"), "-layer", filepath.Join(ref, "layer.json"), "-reference", ref}
}

// markFailStep は、偽の道具の段 step が落ちるように、その段の作業ディレクトリへ fail-<段> を置く。step が空なら何も置かない。
func markFailStep(t *testing.T, dir, step string) {
	t.Helper()
	if step == "" {
		return
	}
	target := dir
	if step == stepInit || step == stepPlan {
		target = filepath.Join(dir, "base/usecases/x/reference")
	}
	require.NoError(t, writeText(filepath.Join(target, "fail-"+step), ""))
}

// assertCanaryWorkRejected は、-work が work の runCanary が、何も消さず道具も起動せずに、-work を名指す errUsage で終了
// コード 2 を返すことを確かめる。work が "<root>/keep" なら root の下の keep の絶対パスに読み替える。
func assertCanaryWorkRejected(t *testing.T, work string) {
	t.Helper()
	world, root, _ := workWorld(t)
	if work == "<root>/keep" {
		work = filepath.Join(root, "keep")
	}
	before := snapshot(t, world)
	tool, calls := fakeTool(t)
	err := runCanary(canaryArgsWith(t, work), &bytes.Buffer{}, tool, root)
	require.ErrorIs(t, err, errUsage)
	assert.Equal(t, 2, exitCode(err))
	if work != "" {
		assert.Contains(t, err.Error(), fmt.Sprintf("-work %q", work))
	}
	assert.Empty(t, calls())
	assert.Equal(t, before, snapshot(t, world))
}

func Test_canaryRun_runCases(t *testing.T) {
	t.Parallel()

	newRun := func(t *testing.T) canaryRun {
		t.Helper()
		return canaryRun{work: t.TempDir(), policy: policyTree(t), data: "/d", planDecl: []byte("{}"), layerDecl: []byte("{}")}
	}
	cases := []canaryCase{{name: "a", pattern: "<<a>>", main: canaryOK}, {name: "b", pattern: "<<b>>", main: canaryOK, timeout: true}}

	t.Run("期待どおりでないケースを順に名指し、その出力を書く", func(t *testing.T) {
		t.Parallel()
		tool, calls := fakeTool(t)
		var w bytes.Buffer
		failed, err := newRun(t).runCases(cases, &w, tool)
		require.NoError(t, err)
		assert.Equal(t, []string{"a", "b"}, failed)
		assert.Contains(t, w.String(), "--- canary a の出力")
		assert.Equal(t, []string{"a"}, stepDirs(calls(), stepVerify))
		assert.Equal(t, []string{"b"}, stepDirs(calls(), stepVerifyTimeout), "段の違うケースは opa test を持ち回らない")
	})

	t.Run("道具を起動できなければ、残りを走らせずに、それまでに落ちたケースを添えて errTool", func(t *testing.T) {
		t.Parallel()
		fake, calls := fakeTool(t)
		tool := missingWhere(fake, func(d, _ string) bool { return filepath.Base(d) == "b" })
		_, err := newRun(t).runCases(append(cases, canaryCase{name: "c", main: canaryOK, timeout: true}), &bytes.Buffer{}, tool)
		require.ErrorIs(t, err, errTool)
		assert.Contains(t, err.Error(), "canary b で打ち切りました（それまでに落ちたケース: a）")
		assert.NotContains(t, stepDirs(calls(), stepVerifyTimeout), "c")
	})

	t.Run("fixture を建てられなければ、ケースを名指して失敗する", func(t *testing.T) {
		t.Parallel()
		r := newRun(t)
		r.policy = filepath.Join(t.TempDir(), "none")
		tool, calls := fakeTool(t)
		_, err := r.runCases(cases, &bytes.Buffer{}, tool)
		require.ErrorIs(t, err, errRead)
		assert.Contains(t, err.Error(), "a の fixture")
		assert.Empty(t, calls())
	})
}

func Test_abortedCanary(t *testing.T) {
	t.Parallel()

	t.Run("落ちたケースが無ければ誤りをそのまま返す", func(t *testing.T) {
		t.Parallel()
		cause := xerrors.Wrap(errTool, "x")
		assert.Equal(t, cause, abortedCanary(cause, "a", nil))
	})

	t.Run("落ちたケースがあれば、打ち切ったケースとともに添える", func(t *testing.T) {
		t.Parallel()
		err := abortedCanary(xerrors.Wrap(errTool, "x"), "c", []string{"a", "b"})
		require.ErrorIs(t, err, errTool)
		assert.Contains(t, err.Error(), "canary c で打ち切りました（それまでに落ちたケース: a b）")
	})
}

func Test_canaryCase_verifyStep(t *testing.T) {
	t.Parallel()

	t.Run("timeout のケースは極小の上限の段、ほかは通常の段を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, stepVerifyTimeout, canaryCase{timeout: true}.verifyStep())
		assert.Equal(t, stepVerify, canaryCase{}.verifyStep())
	})
}

func Test_canaryCase_matches(t *testing.T) {
	t.Parallel()

	fail := xerrors.Wrap(errFailed, "x")
	for name, c := range map[string]struct {
		pass bool
		out  string
		err  error
		want bool
	}{
		"通るケースが通り、文が現れる":  {pass: true, out: "ok x", want: true},
		"通るケースが落ちる":       {pass: true, out: "ok x", err: fail},
		"通るケースで文が現れない":    {pass: true, out: "ok"},
		"落ちるケースが落ち、文が現れる": {out: "ng x", err: fail, want: true},
		"落ちるケースが通る":       {out: "ng x"},
		"落ちるケースで文が現れない":   {out: "ng", err: fail},
	} {
		t.Run(name+"なら期待どおりかを返す", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, canaryCase{pass: c.pass, pattern: "x"}.matches(c.out, c.err))
		})
	}
}

func Test_excludedPattern(t *testing.T) {
	t.Parallel()

	t.Run("木の直下で当たる名前なら最初のパターンを返す", func(t *testing.T) {
		t.Parallel()
		got, ok := excludedPattern("finops_budget.rego")
		require.True(t, ok)
		assert.Equal(t, "finops*.rego", got)
	})

	t.Run("木の直下でなければ当たらない", func(t *testing.T) {
		t.Parallel()
		_, ok := excludedPattern("lib/finops_budget.rego")
		assert.False(t, ok)
	})

	t.Run("どのパターンにも当たらなければ false", func(t *testing.T) {
		t.Parallel()
		_, ok := excludedPattern("iam_action_wildcard.rego")
		assert.False(t, ok)
	})
}

func Test_envPolicy(t *testing.T) {
	t.Parallel()

	t.Run("package が plan.env_ で始まるかを返す", func(t *testing.T) {
		t.Parallel()
		assert.True(t, envPolicy([]byte("package plan.env_x\n")))
		assert.False(t, envPolicy([]byte("package plan.a\n")))
		assert.False(t, envPolicy([]byte("deny contains \"x\" if false\n")), "package の行が無ければ false")
	})
}
