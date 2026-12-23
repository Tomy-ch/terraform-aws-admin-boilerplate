package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"terraform-aws-boilerplate/scripts/lib/publicdiag"
	"terraform-aws-boilerplate/scripts/lib/toolrun"
	"terraform-aws-boilerplate/scripts/lib/toolrun/tooltest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func bpaDescribe(acct, region, mode, state string) string {
	return `{"VpcBlockPublicAccessOptions":{"AwsAccountId":"` + acct + `","AwsRegion":"` + region +
		`","State":"` + state + `","InternetGatewayBlockMode":"` + mode + `","ManagedBy":"account"}}`
}

// bpaShow は、region ごとの VPC BPA を module の入れ子の下に持つ `terraform show -json` の state。tainted の address は taint されている。
func bpaShow(t *testing.T, values map[string]map[string]any, tainted ...string) string {
	t.Helper()
	var resources []map[string]any
	for addr, v := range values {
		r := map[string]any{"address": addr, "values": v}
		if slices.Contains(tainted, addr) {
			r["tainted"] = true
		}
		resources = append(resources, r)
	}
	raw, err := json.Marshal(map[string]any{"values": map[string]any{"root_module": map[string]any{
		"resources":     []any{map[string]any{"address": "aws_x.this", "values": map[string]any{"id": "x"}}},
		"child_modules": []any{map[string]any{"child_modules": []any{map[string]any{"resources": resources}}}},
	}}})
	require.NoError(t, err)
	return string(raw)
}

func bpaValues(region, id, mode string) map[string]any {
	return map[string]any{"id": id, "region": region, "aws_region": id, "internet_gateway_block_mode": mode}
}

func Test_bpaAddress(t *testing.T) {
	t.Parallel()

	t.Run("region を key にした address を組む", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, `module.account_baseline.module.regional_controls.aws_vpc_block_public_access_options.this["us-east-1"]`, bpaAddress("us-east-1"))
	})

	t.Run("address の module と resource の名前が、env の root と account-baseline の宣言と一致する", func(t *testing.T) {
		t.Parallel()
		require.NotEmpty(t, reimportEnvs)
		for _, env := range reimportEnvs {
			tf, err := os.ReadFile(filepath.Join("..", "..", "env", env, "main.tf"))
			require.NoError(t, err)
			assert.Regexp(t, `(?m)^module "account_baseline" \{\n\s+source\s+= "\.\./\.\./usecases/account-baseline"`, string(tf), env)
		}
		uc, err := os.ReadFile(filepath.Join("..", "..", "usecases", "account-baseline", "main.tf"))
		require.NoError(t, err)
		assert.Regexp(t, `(?m)^module "regional_controls" \{\n\s+source\s+= "\./internal/regional-controls"`, string(uc))
		rc, err := os.ReadFile(filepath.Join("..", "..", "usecases", "account-baseline", "internal", "regional-controls", "main.tf"))
		require.NoError(t, err)
		assert.Regexp(t, `(?m)^resource "aws_vpc_block_public_access_options" "this" \{\n\s+for_each\s+= var\.regions\n\n\s+region\s+= each\.key\n`, string(rc))
		assert.Regexp(t, regexp.MustCompile(`internet_gateway_block_mode = "`+bpaMode+`"`), string(rc))
	})
}

func Test_bpaReady(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("アカウントと region が合い、宣言の mode で update-complete なら通す", func(t *testing.T) {
			t.Parallel()
			require.NoError(t, bpaReady([]byte(bpaDescribe(account, "us-east-1", bpaMode, bpaComplete)), account, "us-east-1"))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, c := range map[string]struct {
			raw  string
			want error
			code int
		}{
			"反映の途中":         {bpaDescribe(account, "us-east-1", bpaMode, "update-in-progress"), errBPANotReady, 1},
			"default-state": {bpaDescribe(account, "us-east-1", "off", "default-state"), errBPANotReady, 1},
			"mode が違う":      {bpaDescribe(account, "us-east-1", "block-ingress", bpaComplete), errBPANotReady, 1},
			"別の region の応答": {bpaDescribe(account, "us-west-2", bpaMode, bpaComplete), errBPAAWS, 2},
			"別のアカウントの応答":    {bpaDescribe("111111111111", "us-east-1", bpaMode, bpaComplete), errBPAAWS, 2},
			"JSON でない":      {"not json", errBPAAWS, 2},
			"options が無い":   {`{}`, errBPAAWS, 2},
			"空":             {"", errBPAAWS, 2},
		} {
			t.Run(name+"なら止める", func(t *testing.T) {
				t.Parallel()
				err := bpaReady([]byte(c.raw), account, "us-east-1")
				require.ErrorIs(t, err, c.want)
				assert.Equal(t, c.code, exitCode(err))
			})
		}

		t.Run("応答の値は文に出さず、宣言と違う欄の名前だけを出す", func(t *testing.T) {
			t.Parallel()
			err := bpaReady([]byte(bpaDescribe(account, "us-east-1", "MARK-MODE", "MARK-STATE")), account, "us-east-1")
			require.ErrorIs(t, err, errBPANotReady)
			assert.Contains(t, err.Error(), "us-east-1: mode・状態 が宣言と違います")
			assert.NotContains(t, err.Error(), "MARK-")
		})
	})
}

func Test_bpaCLIArgs(t *testing.T) {
	t.Parallel()

	t.Run("値を単引用符で囲み、空白でつなぐ", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, `'a["x"]' 'x@x'`, bpaCLIArgs(`a["x"]`, "x@x"))
	})
}

func Test_bpaTerraform(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("root で state の profile と region、足した環境で起動し、stdout を返す", func(t *testing.T) {
			t.Parallel()
			f := newReimportFlow(t, nil)
			s := reimportedState(t, f)
			out, err := bpaTerraform(f.d, s, stepBPAStateRm, "TF_CLI_ARGS_state_rm='a'")
			require.NoError(t, err)
			assert.Empty(t, out)
			calls := f.callsOf(stepBPAStateRm)
			require.Len(t, calls, 1)
			require.NotEmpty(t, s.Region)
			assert.Contains(t, calls[0], stepBPAStateRm+" "+filepath.Base(s.Dir)+" profile=tabp-admin-ci-apply region="+s.Region+" ")
			assert.Contains(t, calls[0], " rm='a' ")
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("非ゼロで終われば errBPATerraform で、終了コード 2", func(t *testing.T) {
			t.Parallel()
			f := newReimportFlow(t, map[string]string{stepBPAStateList + ".rc": "1"})
			_, err := bpaTerraform(f.d, reimportedState(t, f), stepBPAStateList)
			require.ErrorIs(t, err, errBPATerraform)
			assert.Equal(t, 2, exitCode(err))
		})

		t.Run("起動できなければ ErrTool", func(t *testing.T) {
			t.Parallel()
			_, err := bpaTerraform(deps{tool: tooltest.Missing, stderr: &bytes.Buffer{}}, ciState{Dir: t.TempDir()}, stepBPAStateList)
			require.ErrorIs(t, err, toolrun.ErrTool)
		})
	})
}

func Test_bpaShowValues(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("入れ子の module の resource まで address ごとに返す", func(t *testing.T) {
			t.Parallel()
			values, err := bpaShowValues([]byte(bpaShow(t, map[string]map[string]any{bpaAddress("us-east-1"): bpaValues("us-east-1", "us-east-1", bpaMode)})))
			require.NoError(t, err)
			assert.Equal(t, bpaShown{Values: bpaValues("us-east-1", "us-east-1", bpaMode)}, values[bpaAddress("us-east-1")])
			assert.Equal(t, bpaShown{Values: map[string]any{"id": "x"}}, values["aws_x.this"])
		})

		t.Run("tainted を読む", func(t *testing.T) {
			t.Parallel()
			values, err := bpaShowValues([]byte(`{"values":{"root_module":{"resources":[{"address":"a.b","tainted":true,"values":{}}]}}}`))
			require.NoError(t, err)
			assert.True(t, values["a.b"].Tainted)
		})

		t.Run("resource の無い state は空で返す", func(t *testing.T) {
			t.Parallel()
			values, err := bpaShowValues([]byte(`{"values":{"root_module":{}}}`))
			require.NoError(t, err)
			assert.Empty(t, values)
		})

		t.Run("values の無い state（resource が1つも無い）は空で返す", func(t *testing.T) {
			t.Parallel()
			values, err := bpaShowValues([]byte(`{"format_version":"1.0"}`))
			require.NoError(t, err)
			assert.Empty(t, values)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, raw := range map[string]string{
			"JSON でない":     "x",
			"null":         "null",
			"module の形が違う": `{"values":{"root_module":{"resources":"x"}}}`,
			"入れ子の形が違う":     `{"values":{"root_module":{"child_modules":[{"resources":1}]}}}`,
		} {
			t.Run(name+"なら errBPAState", func(t *testing.T) {
				t.Parallel()
				_, err := bpaShowValues([]byte(raw))
				require.ErrorIs(t, err, errBPAShow)
				assert.Equal(t, 2, exitCode(err))
			})
		}
	})
}

func bpaDiag(region string) streamDiagnostic {
	return streamDiagnostic{Severity: "error", Address: bpaAddress(region),
		Summary: "waiting for VPC Block Public Access Options (" + region + ") create",
		Detail:  "unexpected state 'default-state', wanted target 'update-complete'. last error: Default State"}
}

func Test_bpaDefaultState(t *testing.T) {
	t.Parallel()

	t.Run("summary の region を返す", func(t *testing.T) {
		t.Parallel()
		region, ok := bpaDefaultState(bpaDiag("us-west-2"))
		assert.True(t, ok)
		assert.Equal(t, "us-west-2", region)
	})

	for name, fn := range map[string]func(*streamDiagnostic){
		"別の型の address": func(d *streamDiagnostic) { d.Address = "aws_x.this" },
		"update の待ち": func(d *streamDiagnostic) {
			d.Summary = "waiting for VPC Block Public Access Options (us-west-2) update"
		},
		"待ちの打ち切り": func(d *streamDiagnostic) { d.Detail = "timeout while waiting for state to become 'update-complete'" },
		"summary の region の形が違う": func(d *streamDiagnostic) {
			d.Summary = "waiting for VPC Block Public Access Options (111111111111) create"
		},
		"summary の region が region の文法に当たらない": func(d *streamDiagnostic) {
			d.Summary = "waiting for VPC Block Public Access Options (us-foo-bar-1) create"
		},
		"detail が空": func(d *streamDiagnostic) { d.Detail = "" },
	} {
		t.Run(name+"なら当たらない", func(t *testing.T) {
			t.Parallel()
			d := bpaDiag("us-west-2")
			fn(&d)
			_, ok := bpaDefaultState(d)
			assert.False(t, ok)
		})
	}
}

func Test_bpaRecovery(t *testing.T) {
	t.Parallel()

	t.Run("region を並べ替え、重複を除いて、env の取り込み直しの workflow を名指す", func(t *testing.T) {
		t.Parallel()
		lines := bpaRecovery(streamDiag{BPARegions: []string{"us-west-2", "us-east-1", "us-west-2"}}, "log-archive")
		require.Len(t, lines, 1)
		assert.Contains(t, lines[0], ".github/workflows/terraform-reimport-log-archive.yaml を起動して region us-east-1,us-west-2 の")
		assert.Contains(t, lines[0], "apply を走らせ直さない")
		assert.False(t, publicdiag.Valid(lines[0]), "診断の行の文法とは別の行として出す")
	})

	t.Run("管理アカウントの workflow は env の接尾辞を持たない", func(t *testing.T) {
		t.Parallel()
		lines := bpaRecovery(streamDiag{BPARegions: []string{"us-east-1"}}, "admin")
		require.Len(t, lines, 1)
		assert.Contains(t, lines[0], ".github/workflows/terraform-reimport.yaml を起動して")
	})

	t.Run("入口の無い env では、入口を名指さずに手順書を指す", func(t *testing.T) {
		t.Parallel()
		lines := bpaRecovery(streamDiag{BPARegions: []string{"us-east-1"}}, "qa")
		require.Len(t, lines, 1)
		assert.NotContains(t, lines[0], "terraform-reimport")
		assert.Contains(t, lines[0], "env qa には取り込み直しの入口が無い")
		assert.Contains(t, lines[0], "docs/setup/account-baseline.md 3.3")
	})

	t.Run("該当の診断が無ければ何も足さない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, bpaRecovery(streamDiag{}, "admin"))
	})
}

// 写しと正本のずれを検出する検査は、正本の実物を読んでよい（ADR-0702 決定17）。
func Test_reimportEnvs(t *testing.T) {
	t.Parallel()

	t.Run("入口を持つとする env は、ci.mk が取り込み直しの入口を持つ env と一致する", func(t *testing.T) {
		t.Parallel()
		mk, err := os.ReadFile(filepath.Join("..", "..", ".makefiles", "terraform", "operation", "ci.mk"))
		require.NoError(t, err)
		var envs []string
		for _, m := range regexp.MustCompile(`(?m)^ci-reimport-([a-z-]+)-workload:\n\t@\$\(call CI_REIMPORT,([a-z-]+),workload\)$`).FindAllStringSubmatch(string(mk), -1) {
			assert.Equal(t, m[1], m[2], "入口の名前と、取り込み直す env が違う")
			envs = append(envs, m[1])
		}
		require.NotEmpty(t, envs, "ci.mk から入口を1つも読めない")
		identity := regexp.MustCompile(`(?m)^ci-reimport-([a-z-]+)-identity:\n\t@\$\(call CI_REIMPORT,([a-z-]+),identity\)$`).FindAllStringSubmatch(string(mk), -1)
		require.Len(t, identity, 1, "identity root の入口は1つだけ")
		assert.Equal(t, []string{"admin", "admin"}, identity[0][1:], "identity root の入口は管理アカウントだけ")
		assert.Equal(t, identityRecoveryRoot, identity[0][2]+"-identity")
		// 入口の名前はレシピの書式と別に数え、上の形で読めない入口を残さない。
		names := regexp.MustCompile(`(?m)^ci-reimport-[a-z-]+:$`).FindAllString(string(mk), -1)
		assert.Len(t, names, len(envs)+len(identity), "ci.mk に、上の形で読めない入口がある")
		assert.ElementsMatch(t, envs, reimportEnvs)
		// identity root の段は宣言を読むので、CI_REIMPORT の targets と import の段は正本の宣言を渡す。
		body := regexp.MustCompile(`(?s)\ndefine CI_REIMPORT\n(.*?)\nendef\n`).FindStringSubmatch(string(mk))
		require.NotNil(t, body, "ci.mk に CI_REIMPORT の定義が無い")
		for _, stage := range []string{"ci-reimport-targets", "ci-reimport-import"} {
			// make の行頭の印（@・-）の有無にかかわらず数え、印を外した写しの行も2回目として拾う。
			calls := regexp.MustCompile(`(?m)^[-@]*\$\(call TF_LOCAL,`+stage+` .*$`).FindAllString(body[1], -1)
			require.Len(t, calls, 1, stage)
			assert.Equal(t, `@$(call TF_LOCAL,`+stage+` -state "$(call CI_STATE,$(1),$(2))" -decl $(POLICY_PLAN_DECL))`, calls[0])
		}
	})

	t.Run("管理アカウントの identity root の workflow は、apply-identity の environment で、その入口だけをちょうど1回走らせる", func(t *testing.T) {
		t.Parallel()
		raw, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "terraform-reimport-admin-identity.yaml"))
		require.NoError(t, err)
		run := regexp.MustCompile(`(?m)^\s+(?:-\s+)?run:\s*make (ci-reimport-[a-z-]+) RUNNER_MODE=host\s*$`)
		var got []string
		for _, m := range run.FindAllStringSubmatch(string(raw), -1) {
			got = append(got, m[1])
		}
		assert.Equal(t, []string{"ci-reimport-admin-identity"}, got)
		assert.Regexp(t, `(?m)^\s+environment: admin-apply-identity$`, string(raw))
		assert.Regexp(t, `(?m)^\s+run: make ci-aws-credentials CI_ENV=admin CI_ROLE=apply-identity RUNNER_MODE=host$`, string(raw))
		assert.NotRegexp(t, `(?m)^\s+environment: admin-apply$`, string(raw))
	})

	t.Run("env ごとに、名指す workflow が在り、run: の行でその env の入口だけをちょうど1回走らせる", func(t *testing.T) {
		t.Parallel()
		run := regexp.MustCompile(`(?m)^\s+(?:-\s+)?run:\s*make (ci-reimport-[a-z-]+) RUNNER_MODE=host\s*$`)
		for _, env := range reimportEnvs {
			raw, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", reimportWorkflow(env)))
			require.NoError(t, err, env)
			var got []string
			for _, m := range run.FindAllStringSubmatch(string(raw), -1) {
				got = append(got, m[1])
			}
			assert.Equal(t, []string{"ci-reimport-" + env + "-workload"}, got, env)
		}
	})

	t.Run("CI_REIMPORT は prepare と init の後に、取り込み直しの4段を順に、同じ state で起動する", func(t *testing.T) {
		t.Parallel()
		mk, err := os.ReadFile(filepath.Join("..", "..", ".makefiles", "terraform", "operation", "ci.mk"))
		require.NoError(t, err)
		body := regexp.MustCompile(`(?s)\ndefine CI_REIMPORT\n(.*?)\nendef\n`).FindStringSubmatch(string(mk))
		require.NotNil(t, body, "ci.mk に CI_REIMPORT がありません")
		var steps []string
		for _, m := range regexp.MustCompile(`(?m)^@\$\(call TF_LOCAL,([a-z-]+) .*-state "\$\(call CI_STATE,\$\(1\),\$\(2\)\)"`).FindAllStringSubmatch(body[1], -1) {
			steps = append(steps, m[1])
		}
		assert.Equal(t, []string{"ci-prepare", "ci-init", "ci-reimport-targets", "ci-reimport-check", "ci-reimport-import", "ci-reimport-show"}, steps)
		assert.Contains(t, body[1], "ci-prepare -mode reimport ")
	})
}

func Test_bpaTaintedRegions(t *testing.T) {
	t.Parallel()

	t.Run("taint された VPC BPA の instance の region だけを、並べて返す", func(t *testing.T) {
		t.Parallel()
		values := map[string]bpaShown{
			bpaAddress("us-west-2"):       {Tainted: true},
			bpaAddress("us-east-1"):       {Tainted: true},
			bpaAddress("eu-west-1"):       {},
			"module.x.aws_s3_bucket.this": {Tainted: true},
			`module.other.aws_vpc_block_public_access_options.this["ap-northeast-1"]`:                        {Tainted: true},
			`module.account_baseline.module.regional_controls.aws_vpc_block_public_access_options.this["x"]`: {Tainted: true},
		}
		got, err := bpaTaintedRegions(values)
		require.NoError(t, err)
		assert.Equal(t, []string{"us-east-1", "us-west-2"}, got)
	})

	t.Run("taint が無ければ空", func(t *testing.T) {
		t.Parallel()
		got, err := bpaTaintedRegions(map[string]bpaShown{bpaAddress("us-east-1"): {}})
		require.NoError(t, err)
		assert.Empty(t, got)
		got, err = bpaTaintedRegions(nil)
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("公開の文法に当たらない region の key があれば、値を出さずに件数で失敗する", func(t *testing.T) {
		t.Parallel()
		odd := "us-mark-secret-east-1"
		require.Regexp(t, bpaAddressPattern, bpaAddress(odd), "address の形には当たるが region の文法に当たらない key を作る")
		require.False(t, publicdiag.IsRegion(odd))
		got, err := bpaTaintedRegions(map[string]bpaShown{bpaAddress(odd): {Tainted: true}, bpaAddress("us-east-1"): {Tainted: true}})
		require.ErrorIs(t, err, errBPAState)
		assert.Nil(t, got)
		assert.Contains(t, err.Error(), "1 件の key を region として読めません")
		assert.NotContains(t, err.Error(), "mark")
	})
}

func newReimportFlowTainted(t *testing.T) string {
	t.Helper()
	return bpaShow(t, map[string]map[string]any{
		bpaAddress("us-east-1"): bpaValues("us-east-1", "ap-northeast-1", bpaMode),
		bpaAddress("us-west-2"): bpaValues("us-west-2", "ap-northeast-1", bpaMode),
		bpaAddress("eu-west-1"): bpaValues("eu-west-1", "eu-west-1", bpaMode),
	}, bpaAddress("us-east-1"), bpaAddress("us-west-2"))
}

// newReimportFlow は、admin の workload root の取り込み直しの入口の偽の道具。既定の応答は、取り込む前の state で
// us-east-1 と us-west-2 が taint され（show の1回目と、取り込みの前の確かめ直しの2回目）、AWS 側は2つとも宣言の mode で
// update-complete、取り込んだ後の state（3回目）は2つとも region と mode を持つ。
func newReimportFlow(t *testing.T, knobs map[string]string) *flow {
	t.Helper()
	tainted := newReimportFlowTainted(t)
	k := map[string]string{
		stepBPADescribe + ".1.out": bpaDescribe(account, "us-east-1", bpaMode, bpaComplete),
		stepBPADescribe + ".2.out": bpaDescribe(account, "us-west-2", bpaMode, bpaComplete),
		stepBPAStateList + ".out":  "aws_x.this\n" + bpaAddress("us-east-1") + "\n" + bpaAddress("us-west-2") + "\n",
		stepBPAShow + ".1.out":     tainted,
		stepBPAShow + ".2.out":     tainted,
		stepBPAShow + ".3.out": bpaShow(t, map[string]map[string]any{
			bpaAddress("us-east-1"): bpaValues("us-east-1", "us-east-1", bpaMode),
			bpaAddress("us-west-2"): bpaValues("us-west-2", "us-west-2", bpaMode),
		}),
	}
	for name, v := range knobs {
		k[name] = v
	}
	f := newFlow(t, k)
	f.state = filepath.Join(filepath.Dir(f.state), "admin-workload.json")
	return f
}

func (f *flow) callsOf(step string) []string {
	var lines []string
	for l := range strings.Lines(f.calls()) {
		if strings.HasPrefix(l, step+" ") {
			lines = append(lines, strings.TrimSuffix(l, "\n"))
		}
	}
	return lines
}

// reimportPrepare は、ci.mk の CI_REIMPORT の、取り込み直す前の段を同じ順で起動する。
func (f *flow) reimportPrepare() error {
	steps := [][]string{
		{"ci-prepare", "-mode", ciModeReimport, "-project", "tabp", "-env", "admin", "-root", "workload",
			"-profile", "tabp-admin-ci-apply", "-base", f.base, "-header", f.header, "-state", f.state},
		{"ci-init", "-state", f.state},
	}
	for _, s := range steps {
		if err := f.step(s[0], s[1:]...); err != nil {
			return err
		}
	}
	return nil
}

// reimport は、reimportPrepare の後の段を ci.mk と同じ順で起動し、落ちた段で止まる。
func (f *flow) reimport() error {
	for _, step := range []string{"ci-reimport-targets", "ci-reimport-check", "ci-reimport-import", "ci-reimport-show"} {
		if err := f.step(step, "-state", f.state); err != nil {
			return err
		}
	}
	return nil
}

func (f *flow) ciState() ciState {
	f.t.Helper()
	s, err := loadCIState(f.state)
	require.NoError(f.t, err)
	return s
}

// emptyShow は、taint された対象の無い state。
func emptyShow(t *testing.T) string {
	t.Helper()
	return bpaShow(t, map[string]map[string]any{bpaAddress("us-east-1"): bpaValues("us-east-1", "us-east-1", bpaMode)})
}

func Test_ciReimportTargetsStep(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("taint された region を state から求めて残し、AWS は読まない", func(t *testing.T) {
			t.Parallel()
			f := newReimportFlow(t, nil)
			require.NoError(t, f.reimportPrepare())
			require.NoError(t, f.step("ci-reimport-targets", "-state", f.state))
			s := f.ciState()
			assert.Equal(t, []string{"us-east-1", "us-west-2"}, s.BPARegions)
			assert.Contains(t, s.Done, stageReimportTargets)
			assert.Len(t, f.callsOf(stepBPAShow), 1)
			assert.Empty(t, f.callsOf(stepBPADescribe), "terraform だけを起動する")
			assert.Contains(t, f.stdout.String(), "us-west-2: taint されています\n")
		})

		t.Run("taint が無ければ region を空で残す", func(t *testing.T) {
			t.Parallel()
			f := newReimportFlow(t, map[string]string{stepBPAShow + ".1.out": emptyShow(t)})
			require.NoError(t, f.reimportPrepare())
			require.NoError(t, f.step("ci-reimport-targets", "-state", f.state))
			s := f.ciState()
			assert.Empty(t, s.BPARegions)
			assert.Contains(t, s.Done, stageReimportTargets)
			assert.Contains(t, f.stdout.String(), "taint された VPC Block Public Access は state にありません")
		})

		t.Run("やり直すと、前の試みの確かめと取り込みの印と region を外す", func(t *testing.T) {
			t.Parallel()
			f := newReimportFlow(t, map[string]string{stepBPAShow + ".4.out": emptyShow(t)})
			require.NoError(t, f.reimportPrepare())
			require.NoError(t, f.reimport())
			require.NoError(t, f.step("ci-reimport-targets", "-state", f.state))
			s := f.ciState()
			assert.NotContains(t, s.Done, stageReimportCheck)
			assert.NotContains(t, s.Done, stageReimportImport)
			assert.Empty(t, s.BPARegions)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("show を読めなければ止まる", func(t *testing.T) {
			t.Parallel()
			f := newReimportFlow(t, map[string]string{stepBPAShow + ".1.out": "x"})
			require.NoError(t, f.reimportPrepare())
			require.ErrorIs(t, f.step("ci-reimport-targets", "-state", f.state), errBPAShow)
			assert.NotContains(t, f.ciState().Done, stageReimportTargets)
		})

		for name, rc := range map[string]string{"show が落ちれば止まり": "1", "show が通っても": "0"} {
			t.Run(name+"、terraform の stderr を公開の面へ出さずにランナーの全文へ置く", func(t *testing.T) {
				t.Parallel()
				const mark = "MARK-TF-STDERR"
				f := newReimportFlow(t, map[string]string{stepBPAShow + ".1.rc": rc, stepBPAShow + ".stderr": "arn:aws:iam::" + account + ":role/" + mark + "\n"})
				require.NoError(t, f.reimportPrepare())
				err := f.step("ci-reimport-targets", "-state", f.state)
				if rc == "1" {
					require.ErrorIs(t, err, errBPATerraform)
					assert.NotContains(t, err.Error(), mark)
				} else {
					require.NoError(t, err)
				}
				assert.NotContains(t, f.d.stderr.(*bytes.Buffer).String(), mark)
				assert.NotContains(t, f.stdout.String(), mark)
				raw, rerr := os.ReadFile(f.ciState().Out)
				require.NoError(t, rerr)
				assert.Contains(t, string(raw), "role/"+mark+"\n")
			})
		}

		t.Run("init の前には動かない", func(t *testing.T) {
			t.Parallel()
			f := newReimportFlow(t, nil)
			require.NoError(t, f.step("ci-prepare", "-mode", ciModeReimport, "-project", "tabp", "-env", "admin", "-root", "workload",
				"-profile", "tabp-admin-ci-apply", "-base", f.base, "-header", f.header, "-state", f.state))
			require.ErrorIs(t, f.step("ci-reimport-targets", "-state", f.state), errReimportNotReady)
			assert.Empty(t, f.callsOf(stepBPAShow))
		})

		t.Run("ほかの入口の state では動かない", func(t *testing.T) {
			t.Parallel()
			f := newReimportFlow(t, nil)
			require.NoError(t, f.step("ci-prepare", "-mode", ciModeHold, "-project", "tabp", "-env", "admin", "-root", "workload",
				"-profile", "tabp-admin-ci-apply", "-base", f.base, "-header", f.header, "-state", f.state))
			require.NoError(t, f.step("ci-init", "-state", f.state))
			err := f.step("ci-reimport-targets", "-state", f.state)
			require.ErrorIs(t, err, errReimportNotReady)
			assert.Contains(t, err.Error(), "hold の入口")
			assert.Empty(t, f.callsOf(stepBPAShow))
		})

		t.Run("引数の誤りは使い方の誤り", func(t *testing.T) {
			t.Parallel()
			f := newReimportFlow(t, nil)
			require.ErrorIs(t, f.step("ci-reimport-targets"), errUsage)
			require.ErrorIs(t, f.step("ci-reimport-targets", "-state", f.state, "x"), errUsage)
		})
	})
}

func Test_ciReimportCheckStep(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("region ごとにその region と state の profile で読み、確かめの印を残す。terraform は起動しない", func(t *testing.T) {
			t.Parallel()
			f := newReimportFlow(t, nil)
			require.NoError(t, f.reimportPrepare())
			require.NoError(t, f.step("ci-reimport-targets", "-state", f.state))
			require.NoError(t, f.step("ci-reimport-check", "-state", f.state))
			calls := f.callsOf(stepBPADescribe)
			require.Len(t, calls, 2)
			assert.Contains(t, calls[0], "profile=tabp-admin-ci-apply region=us-east-1 ")
			assert.Contains(t, calls[1], "profile=tabp-admin-ci-apply region=us-west-2 ")
			assert.Contains(t, f.ciState().Done, stageReimportCheck)
			assert.Len(t, f.callsOf(stepBPAShow), 1, "確かめの段は terraform を起動しない")
			assert.Empty(t, f.callsOf(stepBPAStateRm))
			assert.Contains(t, f.stdout.String(), "us-west-2: "+bpaMode+"・"+bpaComplete+"\n")
		})

		t.Run("対象が無ければ AWS を読まずに印を残す", func(t *testing.T) {
			t.Parallel()
			f := newReimportFlow(t, map[string]string{stepBPAShow + ".1.out": emptyShow(t)})
			require.NoError(t, f.reimportPrepare())
			require.NoError(t, f.step("ci-reimport-targets", "-state", f.state))
			require.NoError(t, f.step("ci-reimport-check", "-state", f.state))
			assert.Empty(t, f.callsOf(stepBPADescribe))
			assert.Contains(t, f.ciState().Done, stageReimportCheck)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, c := range map[string]struct {
			second string
			want   error
		}{
			"mode が宣言と違う":         {bpaDescribe(account, "us-west-2", "block-ingress", bpaComplete), errBPANotReady},
			"update-complete でない": {bpaDescribe(account, "us-west-2", bpaMode, "update-in-progress"), errBPANotReady},
			"別のアカウントの応答":          {bpaDescribe("999999999999", "us-west-2", bpaMode, bpaComplete), errBPAAWS},
			"応答を読めない":             {"x", errBPAAWS},
		} {
			t.Run(name+"なら、state に触らずに止まる", func(t *testing.T) {
				t.Parallel()
				f := newReimportFlow(t, map[string]string{stepBPADescribe + ".2.out": c.second})
				require.NoError(t, f.reimportPrepare())
				err := f.reimport()
				require.ErrorIs(t, err, c.want)
				assert.Equal(t, f.errs["ci-reimport-check"], err)
				assert.Empty(t, f.callsOf(stepBPAStateList))
				assert.Empty(t, f.callsOf(stepBPAStateRm))
				assert.Empty(t, f.callsOf(stepBPAImport))
				assert.NotContains(t, f.ciState().Done, stageReimportCheck)
			})
		}

		t.Run("mode が宣言と違えば終了コード 1、読めなければ 2", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, 1, exitCode(errBPANotReady))
			assert.Equal(t, 2, exitCode(errBPAAWS))
		})

		t.Run("aws が落ちれば、stderr を公開のログへそのまま出さない", func(t *testing.T) {
			t.Parallel()
			f := newReimportFlow(t, map[string]string{stepBPADescribe + ".1.rc": "254",
				stepBPADescribe + ".stderr": "An error occurred (AccessDenied) when calling the DescribeVpcBlockPublicAccessOptions operation: User: arn:aws:sts::" + account + ":assumed-role/x/y is not authorized\n"})
			require.NoError(t, f.reimportPrepare())
			require.NoError(t, f.step("ci-reimport-targets", "-state", f.state))
			stderr := f.d.stderr.(*bytes.Buffer)
			stderr.Reset()
			err := f.step("ci-reimport-check", "-state", f.state)
			require.ErrorIs(t, err, errBPAAWS)
			assert.NotContains(t, err.Error(), account)
			assert.NotContains(t, f.stdout.String(), account)
			lines := strings.Split(strings.TrimSpace(stderr.String()), "\n")
			require.Len(t, lines, 1, "公開の stderr は診断の1行だけ")
			assert.True(t, publicdiag.Valid(lines[0]), lines[0])
		})

		t.Run("対象を求める段の前には動かない", func(t *testing.T) {
			t.Parallel()
			f := newReimportFlow(t, nil)
			require.NoError(t, f.reimportPrepare())
			require.ErrorIs(t, f.step("ci-reimport-check", "-state", f.state), errReimportNotReady)
			assert.Empty(t, f.callsOf(stepBPADescribe))
		})
	})
}

func Test_ciReimportImportStep(t *testing.T) {
	t.Parallel()

	ready := func(t *testing.T, knobs map[string]string) *flow {
		t.Helper()
		f := newReimportFlow(t, knobs)
		require.NoError(t, f.reimportPrepare())
		require.NoError(t, f.step("ci-reimport-targets", "-state", f.state))
		require.NoError(t, f.step("ci-reimport-check", "-state", f.state))
		return f
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("taint を確かめ直してから、region ごとに state から外して region@region で import する", func(t *testing.T) {
			t.Parallel()
			f := ready(t, nil)
			require.NoError(t, f.step("ci-reimport-import", "-state", f.state))
			assert.Len(t, f.callsOf(stepBPAShow), 2, "取り込みの前に taint を確かめ直す")
			rm := f.callsOf(stepBPAStateRm)
			imp := f.callsOf(stepBPAImport)
			require.Len(t, rm, 2)
			require.Len(t, imp, 2)
			assert.Contains(t, rm[0], " rm="+bpaCLIArgs(bpaAddress("us-east-1"))+" ")
			assert.Contains(t, imp[0], " import=-input=false -no-color "+bpaCLIArgs(bpaAddress("us-east-1"), "us-east-1@us-east-1"))
			assert.Contains(t, imp[1], bpaCLIArgs(bpaAddress("us-west-2"), "us-west-2@us-west-2"))
			assert.Contains(t, imp[0], "profile=tabp-admin-ci-apply ")
			assert.Contains(t, f.ciState().Done, stageReimportImport)
		})

		t.Run("state に無い region は import だけをする", func(t *testing.T) {
			t.Parallel()
			f := ready(t, map[string]string{stepBPAStateList + ".out": "aws_x.this\n" + bpaAddress("us-east-1") + "\n"})
			require.NoError(t, f.step("ci-reimport-import", "-state", f.state))
			assert.Len(t, f.callsOf(stepBPAStateRm), 1)
			assert.Len(t, f.callsOf(stepBPAImport), 2)
		})

		t.Run("確かめ直しの show の後に、region ごとに list → rm → import を順に1回ずつ走らせる", func(t *testing.T) {
			t.Parallel()
			f := ready(t, nil)
			before := len(strings.Split(strings.TrimSpace(f.calls()), "\n"))
			require.NoError(t, f.step("ci-reimport-import", "-state", f.state))
			lines := strings.Split(strings.TrimSpace(f.calls()), "\n")[before:]
			var got []string
			for _, l := range lines {
				step, _, _ := strings.Cut(l, " ")
				switch step {
				case stepBPAStateRm:
					step += " " + l[strings.Index(l, " rm=")+4:strings.Index(l, " import=")]
				case stepBPAImport:
					step += " " + l[strings.Index(l, " import=")+8:]
				}
				got = append(got, step)
			}
			assert.Equal(t, []string{
				stepBPAShow,
				stepBPAStateList, stepBPAStateRm + " " + bpaCLIArgs(bpaAddress("us-east-1")), stepBPAImport + " -input=false -no-color " + bpaCLIArgs(bpaAddress("us-east-1"), "us-east-1@us-east-1"),
				stepBPAStateList, stepBPAStateRm + " " + bpaCLIArgs(bpaAddress("us-west-2")), stepBPAImport + " -input=false -no-color " + bpaCLIArgs(bpaAddress("us-west-2"), "us-west-2@us-west-2"),
			}, got)
		})

		t.Run("対象が無ければ terraform を起動せずに終わる", func(t *testing.T) {
			t.Parallel()
			f := newReimportFlow(t, map[string]string{stepBPAShow + ".1.out": emptyShow(t)})
			require.NoError(t, f.reimportPrepare())
			require.NoError(t, f.reimport())
			assert.Len(t, f.callsOf(stepBPAShow), 1, "確かめ直しと、取り込んだ後の show を起動しない")
			assert.Empty(t, f.callsOf(stepBPADescribe))
			assert.Empty(t, f.callsOf(stepBPAStateList))
			assert.Empty(t, f.callsOf(stepBPAStateRm))
			assert.Empty(t, f.callsOf(stepBPAImport))
			assert.Contains(t, f.stdout.String(), "取り込み直す対象はありません")
			assert.Contains(t, f.stdout.String(), "取り込み直した対象はありません")
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("取り込んだ後のやり直しで、確かめの段が落ちれば、前の試みの印で次の段へ進まない", func(t *testing.T) {
			t.Parallel()
			f := newReimportFlow(t, map[string]string{
				stepBPAShow + ".4.out":     newReimportFlowTainted(t),
				stepBPADescribe + ".3.out": bpaDescribe(account, "us-east-1", "off", bpaComplete),
			})
			require.NoError(t, f.reimportPrepare())
			require.NoError(t, f.reimport())
			require.NoError(t, f.step("ci-reimport-targets", "-state", f.state))
			require.ErrorIs(t, f.step("ci-reimport-check", "-state", f.state), errBPANotReady)
			s := f.ciState()
			assert.NotContains(t, s.Done, stageReimportCheck)
			assert.NotContains(t, s.Done, stageReimportImport)
			before := len(f.callsOf(stepBPAStateRm))
			require.ErrorIs(t, f.step("ci-reimport-import", "-state", f.state), errReimportNotReady)
			require.ErrorIs(t, f.step("ci-reimport-show", "-state", f.state), errReimportNotReady)
			assert.Len(t, f.callsOf(stepBPAStateRm), before, "前の試みの確かめで state を変えない")
		})

		t.Run("取り込んだ後のやり直しで、対象を求める段が落ちれば、前の試みの印を残さない", func(t *testing.T) {
			t.Parallel()
			f := newReimportFlow(t, map[string]string{stepBPAShow + ".4.rc": "1"})
			require.NoError(t, f.reimportPrepare())
			require.NoError(t, f.reimport())
			require.ErrorIs(t, f.step("ci-reimport-targets", "-state", f.state), errBPATerraform)
			s := f.ciState()
			assert.NotContains(t, s.Done, stageReimportTargets)
			assert.NotContains(t, s.Done, stageReimportCheck)
			assert.NotContains(t, s.Done, stageReimportImport)
			assert.Empty(t, s.BPARegions)
			require.ErrorIs(t, f.step("ci-reimport-check", "-state", f.state), errReimportNotReady)
		})

		for name, again := range map[string]func(t *testing.T) string{
			"確かめた後に taint が外れた": emptyShow,
			"確かめた後に taint が増えた": func(t *testing.T) string {
				return bpaShow(t, map[string]map[string]any{
					bpaAddress("us-east-1"): bpaValues("us-east-1", "x", bpaMode),
					bpaAddress("eu-west-1"): bpaValues("eu-west-1", "x", bpaMode),
				}, bpaAddress("us-east-1"), bpaAddress("eu-west-1"))
			},
			"確かめた後に taint の region が入れ替わった（件数は同じ）": func(t *testing.T) string {
				return bpaShow(t, map[string]map[string]any{
					bpaAddress("us-east-1"): bpaValues("us-east-1", "x", bpaMode),
					bpaAddress("us-west-2"): bpaValues("us-west-2", "x", bpaMode),
					bpaAddress("eu-west-1"): bpaValues("eu-west-1", "x", bpaMode),
				}, bpaAddress("us-east-1"), bpaAddress("us-west-2"), bpaAddress("eu-west-1"))
			},
		} {
			t.Run(name+"なら、state を変えずに止まる", func(t *testing.T) {
				t.Parallel()
				f := ready(t, map[string]string{stepBPAShow + ".2.out": again(t)})
				err := f.step("ci-reimport-import", "-state", f.state)
				require.ErrorIs(t, err, errBPAMoved)
				assert.Equal(t, 1, exitCode(err))
				assert.Empty(t, f.callsOf(stepBPAStateList))
				assert.Empty(t, f.callsOf(stepBPAStateRm))
				assert.Empty(t, f.callsOf(stepBPAImport))
				assert.NotContains(t, f.ciState().Done, stageReimportImport)
			})
		}

		t.Run("確かめの前には動かない", func(t *testing.T) {
			t.Parallel()
			f := newReimportFlow(t, nil)
			require.NoError(t, f.reimportPrepare())
			require.NoError(t, f.step("ci-reimport-targets", "-state", f.state))
			require.ErrorIs(t, f.step("ci-reimport-import", "-state", f.state), errReimportNotReady)
			assert.Len(t, f.callsOf(stepBPAShow), 1)
		})

		t.Run("import が落ちれば止まり、取り込みの印を残さない", func(t *testing.T) {
			t.Parallel()
			f := ready(t, map[string]string{stepBPAImport + ".rc": "1"})
			require.ErrorIs(t, f.step("ci-reimport-import", "-state", f.state), errBPATerraform)
			assert.NotContains(t, f.ciState().Done, stageReimportImport)
			assert.Len(t, f.callsOf(stepBPAImport), 1, "落ちた region の後へ進まない")
		})

		t.Run("state rm が落ちれば import しない", func(t *testing.T) {
			t.Parallel()
			f := ready(t, map[string]string{stepBPAStateRm + ".rc": "1"})
			require.ErrorIs(t, f.step("ci-reimport-import", "-state", f.state), errBPATerraform)
			assert.Empty(t, f.callsOf(stepBPAImport))
		})
	})
}

func Test_ciReimportShowStep(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("取り込んだ region のそれぞれが region と宣言の mode を持てば、plan での確かめを促して終わる", func(t *testing.T) {
			t.Parallel()
			f := newReimportFlow(t, nil)
			require.NoError(t, f.reimportPrepare())
			require.NoError(t, f.reimport())
			assert.Len(t, f.callsOf(stepBPAShow), 3)
			assert.Contains(t, f.stdout.String(), "us-west-2: id・region us-west-2、mode "+bpaMode+"\n")
			assert.Contains(t, f.stdout.String(), "docs/setup/account-baseline.md 3.3")
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, c := range map[string]struct {
			after string
			field string
		}{
			"region が既定のリージョンのまま": {bpaShow(t, map[string]map[string]any{
				bpaAddress("us-east-1"): bpaValues("us-east-1", "us-east-1", bpaMode),
				bpaAddress("us-west-2"): bpaValues("us-west-2", "ap-northeast-1", bpaMode),
			}), "id・aws_region"},
			"mode が宣言と違う": {bpaShow(t, map[string]map[string]any{
				bpaAddress("us-east-1"): bpaValues("us-east-1", "us-east-1", bpaMode),
				bpaAddress("us-west-2"): bpaValues("us-west-2", "us-west-2", "off"),
			}), "internet_gateway_block_mode"},
			"state に無い": {bpaShow(t, map[string]map[string]any{
				bpaAddress("us-east-1"): bpaValues("us-east-1", "us-east-1", bpaMode),
			}), "state にありません"},
			"taint されたまま": {bpaShow(t, map[string]map[string]any{
				bpaAddress("us-east-1"): bpaValues("us-east-1", "us-east-1", bpaMode),
				bpaAddress("us-west-2"): bpaValues("us-west-2", "us-west-2", bpaMode),
			}, bpaAddress("us-west-2")), "taint されたまま"},
		} {
			t.Run(name+"なら errBPAState で、値は出さずに欄を名指す", func(t *testing.T) {
				t.Parallel()
				f := newReimportFlow(t, map[string]string{stepBPAShow + ".3.out": c.after})
				require.NoError(t, f.reimportPrepare())
				err := f.reimport()
				require.ErrorIs(t, err, errBPAState)
				assert.Equal(t, 1, exitCode(err))
				assert.Contains(t, err.Error(), c.field)
				assert.NotContains(t, err.Error(), "ap-northeast-1", "値を出さない")
				assert.NotContains(t, err.Error(), " off")
			})
		}

		t.Run("取り込みの前には動かない", func(t *testing.T) {
			t.Parallel()
			f := newReimportFlow(t, nil)
			require.NoError(t, f.reimportPrepare())
			require.NoError(t, f.step("ci-reimport-targets", "-state", f.state))
			require.NoError(t, f.step("ci-reimport-check", "-state", f.state))
			require.ErrorIs(t, f.step("ci-reimport-show", "-state", f.state), errReimportNotReady)
			assert.Len(t, f.callsOf(stepBPAShow), 1)
		})
	})
}

func Test_ciPrepare_reimport(t *testing.T) {
	t.Parallel()

	t.Run("取り込み直しの入口は全文の置き場の Bucket を決めず、init まで進める", func(t *testing.T) {
		t.Parallel()
		f := newReimportFlow(t, nil)
		require.NoError(t, f.reimportPrepare())
		s := f.ciState()
		assert.Equal(t, ciModeReimport, s.Mode)
		assert.Empty(t, s.OutBucket)
		assert.Contains(t, s.Done, stageInit)
		assert.True(t, strings.HasSuffix(s.Root, "-workload"))
	})
}

// reimportedState は、取り込み直しの入口の prepare と init を終えた state。
func reimportedState(t *testing.T, f *flow) ciState {
	t.Helper()
	require.NoError(t, f.reimportPrepare())
	return f.ciState()
}

func Test_bpaCheckRegions(t *testing.T) {
	t.Parallel()

	t.Run("region ごとにその region で読み、宣言どおりなら行を出す", func(t *testing.T) {
		t.Parallel()
		f := newReimportFlow(t, nil)
		var out bytes.Buffer
		require.NoError(t, bpaCheckRegions(f.d, reimportedState(t, f), []string{"us-east-1", "us-west-2"}, &out))
		assert.Equal(t, "us-east-1: "+bpaMode+"・"+bpaComplete+"\nus-west-2: "+bpaMode+"・"+bpaComplete+"\n", out.String())
		assert.Len(t, f.callsOf(stepBPADescribe), 2)
	})

	t.Run("region が無ければ AWS を読まない", func(t *testing.T) {
		t.Parallel()
		f := newReimportFlow(t, nil)
		require.NoError(t, bpaCheckRegions(f.d, reimportedState(t, f), nil, &bytes.Buffer{}))
		assert.Empty(t, f.callsOf(stepBPADescribe))
	})

	t.Run("1つ目が宣言どおりでなければ、2つ目を読まずに止まる", func(t *testing.T) {
		t.Parallel()
		f := newReimportFlow(t, map[string]string{stepBPADescribe + ".1.out": bpaDescribe(account, "us-east-1", "off", bpaComplete)})
		require.ErrorIs(t, bpaCheckRegions(f.d, reimportedState(t, f), []string{"us-east-1", "us-west-2"}, &bytes.Buffer{}), errBPANotReady)
		assert.Len(t, f.callsOf(stepBPADescribe), 1)
	})

	t.Run("aws が落ちれば errBPAAWS。stderr の生の文は出さない", func(t *testing.T) {
		t.Parallel()
		f := newReimportFlow(t, map[string]string{stepBPADescribe + ".1.rc": "254", stepBPADescribe + ".stderr": "raw-aws-error\n"})
		require.ErrorIs(t, bpaCheckRegions(f.d, reimportedState(t, f), []string{"us-east-1"}, &bytes.Buffer{}), errBPAAWS)
		assert.NotContains(t, f.d.stderr.(*bytes.Buffer).String(), "raw-aws-error")
	})
}

func Test_bpaRunAWS(t *testing.T) {
	t.Parallel()

	t.Run("CI の入口は、失敗の stderr を許可の文法の1行に置き換える", func(t *testing.T) {
		t.Parallel()
		f := newReimportFlow(t, map[string]string{stepBPADescribe + ".1.rc": "254", stepBPADescribe + ".stderr": "raw-aws-error\n"})
		_, err := bpaRunAWS(f.d, reimportedState(t, f), t.TempDir(), "us-east-1", stepBPADescribe)
		require.Error(t, err)
		assert.NotContains(t, f.d.stderr.(*bytes.Buffer).String(), "raw-aws-error")
		assert.Contains(t, f.d.stderr.(*bytes.Buffer).String(), "masked=1")
	})

	t.Run("region を AWS_REGION に渡す", func(t *testing.T) {
		t.Parallel()
		f := newReimportFlow(t, nil)
		_, err := bpaRunAWS(f.d, reimportedState(t, f), t.TempDir(), "us-west-2", stepBPADescribe)
		require.NoError(t, err)
		assert.Contains(t, f.callsOf(stepBPADescribe)[0], "region=us-west-2 ")
	})
}

func Test_appendPrivate(t *testing.T) {
	t.Parallel()

	t.Run("ランナーの全文に足し、空なら何もしない", func(t *testing.T) {
		t.Parallel()
		f := newReimportFlow(t, nil)
		st := reimportedState(t, f)
		before, err := os.ReadFile(st.Out)
		require.NoError(t, err)
		require.NoError(t, appendPrivate(st, nil))
		require.NoError(t, appendPrivate(st, []byte("private-line\n")))
		after, err := os.ReadFile(st.Out)
		require.NoError(t, err)
		assert.Equal(t, string(before)+"private-line\n", string(after))
	})

	t.Run("全文を開けなければ失敗する", func(t *testing.T) {
		t.Parallel()
		require.Error(t, appendPrivate(ciState{Out: filepath.Join(t.TempDir(), "missing", "x.txt")}, []byte("x")))
	})
}

func Test_bpaImportRegions(t *testing.T) {
	t.Parallel()

	t.Run("region ごとに state を引き、在れば外してから import する", func(t *testing.T) {
		t.Parallel()
		f := newReimportFlow(t, map[string]string{stepBPAStateList + ".out": "aws_x.this\n" + bpaAddress("us-west-2") + "\n"})
		var out bytes.Buffer
		require.NoError(t, bpaImportRegions(f.d, reimportedState(t, f), []string{"us-east-1", "us-west-2"}, &out))
		assert.Len(t, f.callsOf(stepBPAStateList), 2)
		rm := f.callsOf(stepBPAStateRm)
		require.Len(t, rm, 1, "state に無い us-east-1 は外さない")
		assert.Contains(t, rm[0], bpaCLIArgs(bpaAddress("us-west-2")))
		assert.Len(t, f.callsOf(stepBPAImport), 2)
		assert.Equal(t, "us-east-1: 取り込み直しました\nus-west-2: 取り込み直しました\n", out.String())
	})

	t.Run("外す前に taint が同じ region に付いていることを確かめ直す", func(t *testing.T) {
		t.Parallel()
		f := newReimportFlow(t, nil)
		require.NoError(t, bpaImportRegions(f.d, reimportedState(t, f), []string{"us-east-1", "us-west-2"}, &bytes.Buffer{}))
		assert.Len(t, f.callsOf(stepBPAShow), 1)
		assert.Len(t, f.callsOf(stepBPAImport), 2)
	})

	t.Run("taint の region が違えば errBPAMoved", func(t *testing.T) {
		t.Parallel()
		f := newReimportFlow(t, nil)
		require.ErrorIs(t, bpaImportRegions(f.d, reimportedState(t, f), []string{"us-east-1"}, &bytes.Buffer{}), errBPAMoved)
		assert.Empty(t, f.callsOf(stepBPAStateRm))
	})

	t.Run("state を引けなければ外しも取り込みもしない", func(t *testing.T) {
		t.Parallel()
		f := newReimportFlow(t, map[string]string{stepBPAStateList + ".rc": "1"})
		require.ErrorIs(t, bpaImportRegions(f.d, reimportedState(t, f), []string{"us-east-1", "us-west-2"}, &bytes.Buffer{}), errBPATerraform)
		assert.Empty(t, f.callsOf(stepBPAStateRm))
		assert.Empty(t, f.callsOf(stepBPAImport))
	})
}

func Test_bpaVerifyRegions(t *testing.T) {
	t.Parallel()

	shown := func(t *testing.T, id string) map[string]string {
		return map[string]string{stepBPAShow + ".1.out": bpaShow(t, map[string]map[string]any{bpaAddress("us-east-1"): bpaValues("us-east-1", id, bpaMode)})}
	}

	t.Run("region ごとの id・region・aws_region・mode が宣言どおりなら行を出す", func(t *testing.T) {
		t.Parallel()
		f := newReimportFlow(t, shown(t, "us-east-1"))
		var out bytes.Buffer
		require.NoError(t, bpaVerifyRegions(f.d, reimportedState(t, f), []string{"us-east-1"}, &out))
		assert.Equal(t, "us-east-1: id・region us-east-1、mode "+bpaMode+"\n", out.String())
	})

	t.Run("aws_region が既定のリージョンのままなら errBPAState で、違う欄だけを名指す", func(t *testing.T) {
		t.Parallel()
		f := newReimportFlow(t, shown(t, "ap-northeast-1"))
		err := bpaVerifyRegions(f.d, reimportedState(t, f), []string{"us-east-1"}, &bytes.Buffer{})
		require.ErrorIs(t, err, errBPAState)
		assert.Contains(t, err.Error(), "us-east-1: id・aws_region が宣言と違います")
	})

	for name, v := range map[string]map[string]any{
		"region だけが provider の既定のまま": bpaValues("ap-northeast-1", "us-east-1", bpaMode),
		"id だけが違う":                   {"id": "ap-northeast-1", "region": "us-east-1", "aws_region": "us-east-1", "internet_gateway_block_mode": bpaMode},
		"mode が違う":                   bpaValues("us-east-1", "us-east-1", "off"),
		"aws_region が違う":             {"id": "us-east-1", "region": "us-east-1", "aws_region": "ap-northeast-1", "internet_gateway_block_mode": bpaMode},
		"値が欠けている":                    {},
	} {
		t.Run(name+"なら errBPAState で、終了コード 1", func(t *testing.T) {
			t.Parallel()
			f := newReimportFlow(t, map[string]string{stepBPAShow + ".1.out": bpaShow(t, map[string]map[string]any{bpaAddress("us-east-1"): v})})
			err := bpaVerifyRegions(f.d, reimportedState(t, f), []string{"us-east-1"}, &bytes.Buffer{})
			require.ErrorIs(t, err, errBPAState)
			assert.Equal(t, 1, exitCode(err))
		})
	}

	t.Run("region が state に無ければ errBPAState", func(t *testing.T) {
		t.Parallel()
		f := newReimportFlow(t, map[string]string{stepBPAShow + ".1.out": bpaShow(t, map[string]map[string]any{bpaAddress("us-west-2"): bpaValues("us-west-2", "us-west-2", bpaMode)})})
		require.ErrorIs(t, bpaVerifyRegions(f.d, reimportedState(t, f), []string{"us-east-1"}, &bytes.Buffer{}), errBPAState)
	})

	t.Run("show を読めなければ errBPAShow", func(t *testing.T) {
		t.Parallel()
		f := newReimportFlow(t, map[string]string{stepBPAShow + ".1.out": "x"})
		require.ErrorIs(t, bpaVerifyRegions(f.d, reimportedState(t, f), []string{"us-east-1"}, &bytes.Buffer{}), errBPAShow)
	})
}

func Test_reimportReady(t *testing.T) {
	t.Parallel()

	ok := ciState{Mode: ciModeReimport, Done: []string{stagePrepare, stageInit}}
	assert.NoError(t, reimportReady(ok, stagePrepare, stageInit))

	for name, c := range map[string]struct {
		s    ciState
		want string
	}{
		"ほかの入口の state": {ciState{Mode: ciModeApply, Done: []string{stagePrepare, stageInit}}, "apply の入口"},
		"失敗した段がある":     {ciState{Mode: ciModeReimport, Stage: stageInit, Done: []string{stagePrepare, stageInit}}, "init の段が失敗"},
		"要る段が終わっていない":  {ciState{Mode: ciModeReimport, Done: []string{stagePrepare}}, "init の段が終わっていません"},
	} {
		t.Run(name+"なら errReimportNotReady", func(t *testing.T) {
			t.Parallel()
			err := reimportReady(c.s, stagePrepare, stageInit)
			require.ErrorIs(t, err, errReimportNotReady)
			assert.Contains(t, err.Error(), c.want)
			assert.Equal(t, 2, exitCode(err))
		})
	}
}

func Test_reimportWorkflow(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "terraform-reimport.yaml", reimportWorkflow("admin"))
	assert.Equal(t, "terraform-reimport-dev.yaml", reimportWorkflow("dev"))
	assert.Equal(t, "terraform-reimport-log-archive.yaml", reimportWorkflow("log-archive"))
}
