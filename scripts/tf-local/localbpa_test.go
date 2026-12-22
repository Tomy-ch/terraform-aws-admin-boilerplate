package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// v1.0.0 で削除: #141

// newBPAFlow は、admin の workload root を取り込み直す入口の偽の道具。既定の応答は、us-east-1 と us-west-2 が宣言の
// mode で update-complete、state には us-east-1 だけが在り、取り込んだ後の state は2つとも region と mode を持つ。
func newBPAFlow(t *testing.T, knobs map[string]string) *flow {
	t.Helper()
	k := map[string]string{
		stepBPADescribe + ".1.out": bpaDescribe(account, "us-east-1", bpaMode, bpaComplete),
		stepBPADescribe + ".2.out": bpaDescribe(account, "us-west-2", bpaMode, bpaComplete),
		stepBPAStateList + ".out":  "aws_x.this\n" + bpaAddress("us-east-1") + "\n",
		stepBPAShow + ".out": bpaShow(t, map[string]map[string]any{
			bpaAddress("us-east-1"): bpaValues("us-east-1", "us-east-1", bpaMode),
			bpaAddress("us-west-2"): bpaValues("us-west-2", "us-west-2", bpaMode),
		}),
	}
	for name, v := range knobs {
		k[name] = v
	}
	f := newLocalFlow(t, k)
	f.state = filepath.Join(filepath.Dir(f.state), "bpa-admin.json")
	return f
}

// bpaPrepare は、local.mk の local-bpa-reimport-<env> の、取り込み直す前の段を同じ順で起動する。
func (f *flow) bpaPrepare() error {
	steps := [][]string{
		{"ci-prepare", "-mode", ciModeLocal, "-project", "tabp", "-env", "admin", "-root", "workload",
			"-profile", "tabp-admin-breakglass", "-base", f.base, "-header", f.header, "-state", f.state},
		{"local-tree", "-state", f.state},
		{"ci-init", "-state", f.state},
	}
	for _, s := range steps {
		if err := f.step(s[0], s[1:]...); err != nil {
			return err
		}
	}
	return nil
}

// bpaReimport は、bpaPrepare の後の段を同じ順で起動し、落ちた段で止まる。
func (f *flow) bpaReimport(regions string) error {
	if err := f.step("local-bpa-check", "-state", f.state, "-regions", regions); err != nil {
		return err
	}
	if err := f.step("local-bpa-import", "-state", f.state); err != nil {
		return err
	}
	return f.step("local-bpa-show", "-state", f.state)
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

func Test_bpaRegions(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("カンマでつないだ region を順に返す", func(t *testing.T) {
			t.Parallel()
			regions, err := bpaRegions("us-west-2,us-east-1")
			require.NoError(t, err)
			assert.Equal(t, []string{"us-west-2", "us-east-1"}, regions)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, raw := range map[string]string{
			"空":         "",
			"空白だけ":      " ",
			"形の誤り":      "us-east-1,US-WEST-2",
			"空の要素":      "us-east-1,",
			"空白を含む":     "us-east-1, us-west-2",
			"重複":        "us-east-1,us-east-1",
			"引用符を含む":    "us-east-1'",
			"option の形": "-us-east-1",
		} {
			t.Run(name+"は errBPARegions で、終了コード 2", func(t *testing.T) {
				t.Parallel()
				_, err := bpaRegions(raw)
				require.ErrorIs(t, err, errBPARegions)
				assert.Equal(t, 2, exitCode(err))
			})
		}
	})
}

func Test_localBPACheckStep(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("region ごとに、その region と state の profile で読み、region を残す", func(t *testing.T) {
			t.Parallel()
			f := newBPAFlow(t, nil)
			require.NoError(t, f.bpaPrepare())
			require.NoError(t, f.step("local-bpa-check", "-state", f.state, "-regions", "us-east-1,us-west-2"))
			calls := f.callsOf(stepBPADescribe)
			require.Len(t, calls, 2)
			assert.Contains(t, calls[0], "profile=tabp-admin-breakglass region=us-east-1 ")
			assert.Contains(t, calls[1], "profile=tabp-admin-breakglass region=us-west-2 ")
			s := f.localState()
			assert.Equal(t, []string{"us-east-1", "us-west-2"}, s.BPARegions)
			assert.Contains(t, s.Done, stageBPACheck)
			assert.Contains(t, f.stdout.String(), "us-west-2: "+bpaMode+"・"+bpaComplete+"\n")
		})

		t.Run("やり直すと、前の試みの取り込みの印を外す", func(t *testing.T) {
			t.Parallel()
			f := newBPAFlow(t, map[string]string{stepBPADescribe + ".3.out": bpaDescribe(account, "us-east-1", bpaMode, bpaComplete)})
			require.NoError(t, f.bpaPrepare())
			require.NoError(t, f.step("local-bpa-check", "-state", f.state, "-regions", "us-east-1,us-west-2"))
			require.NoError(t, f.step("local-bpa-import", "-state", f.state))
			require.NoError(t, f.step("local-bpa-check", "-state", f.state, "-regions", "us-east-1"))
			s := f.localState()
			assert.NotContains(t, s.Done, stageBPAImport)
			assert.Equal(t, []string{"us-east-1"}, s.BPARegions)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("1つでも反映が終わっていなければ、region を残さずに止まり、state に触らない", func(t *testing.T) {
			t.Parallel()
			f := newBPAFlow(t, map[string]string{stepBPADescribe + ".2.out": bpaDescribe(account, "us-west-2", bpaMode, "update-in-progress")})
			require.NoError(t, f.bpaPrepare())
			err := f.bpaReimport("us-east-1,us-west-2")
			require.ErrorIs(t, err, errBPANotReady)
			assert.Equal(t, 1, exitCode(err))
			s := f.localState()
			assert.Empty(t, s.BPARegions)
			assert.NotContains(t, s.Done, stageBPACheck)
			assert.Empty(t, f.callsOf(stepBPAStateRm))
			assert.Empty(t, f.callsOf(stepBPAImport))
		})

		t.Run("前の試みで残した region と印は、失敗したやり直しで外れる", func(t *testing.T) {
			t.Parallel()
			f := newBPAFlow(t, map[string]string{stepBPADescribe + ".3.out": bpaDescribe(account, "us-east-1", "off", "default-state")})
			require.NoError(t, f.bpaPrepare())
			require.NoError(t, f.step("local-bpa-check", "-state", f.state, "-regions", "us-east-1,us-west-2"))
			require.ErrorIs(t, f.step("local-bpa-check", "-state", f.state, "-regions", "us-east-1"), errBPANotReady)
			s := f.localState()
			assert.Empty(t, s.BPARegions)
			assert.NotContains(t, s.Done, stageBPACheck)
			require.ErrorIs(t, f.step("local-bpa-import", "-state", f.state), errLocalNotReady)
		})

		t.Run("aws が落ちれば errBPAAWS で、終了コード 2", func(t *testing.T) {
			t.Parallel()
			f := newBPAFlow(t, map[string]string{stepBPADescribe + ".rc": "255"})
			require.NoError(t, f.bpaPrepare())
			err := f.step("local-bpa-check", "-state", f.state, "-regions", "us-east-1")
			require.ErrorIs(t, err, errBPAAWS)
			assert.Equal(t, 2, exitCode(err))
		})

		t.Run("REGIONS の形が誤っていれば、aws を起動しない", func(t *testing.T) {
			t.Parallel()
			f := newBPAFlow(t, nil)
			require.NoError(t, f.bpaPrepare())
			require.ErrorIs(t, f.step("local-bpa-check", "-state", f.state, "-regions", ""), errBPARegions)
			assert.Empty(t, f.callsOf(stepBPADescribe))
		})

		t.Run("init が終わっていなければ errLocalNotReady", func(t *testing.T) {
			t.Parallel()
			f := newBPAFlow(t, nil)
			require.NoError(t, f.step("ci-prepare", "-mode", ciModeLocal, "-project", "tabp", "-env", "admin", "-root", "workload",
				"-profile", "tabp-admin-breakglass", "-base", f.base, "-header", f.header, "-state", f.state))
			require.NoError(t, f.step("local-tree", "-state", f.state))
			require.ErrorIs(t, f.step("local-bpa-check", "-state", f.state, "-regions", "us-east-1"), errLocalNotReady)
			assert.Empty(t, f.callsOf(stepBPADescribe))
		})

		t.Run("作業ツリーの確認が終わっていなければ errLocalNotReady", func(t *testing.T) {
			t.Parallel()
			f := newBPAFlow(t, nil)
			require.NoError(t, f.bpaPrepare())
			f.editState(func(s *ciState) { s.Done = []string{stagePrepare, stageInit} })
			require.ErrorIs(t, f.step("local-bpa-check", "-state", f.state, "-regions", "us-east-1"), errLocalNotReady)
		})

		t.Run("手元の入口の state でなければ errLocalNotReady", func(t *testing.T) {
			t.Parallel()
			f := newBPAFlow(t, nil)
			require.NoError(t, f.bpaPrepare())
			f.editState(func(s *ciState) { s.Mode = ciModeApply })
			require.ErrorIs(t, f.step("local-bpa-check", "-state", f.state, "-regions", "us-east-1"), errLocalNotReady)
		})

		t.Run("-state が無ければ errUsage", func(t *testing.T) {
			t.Parallel()
			f := newBPAFlow(t, nil)
			require.ErrorIs(t, f.step("local-bpa-check", "-regions", "us-east-1"), errUsage)
		})
	})
}

func Test_localBPAImportStep(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("state に在る region は外してから、どの region も <region>@<region> で import する", func(t *testing.T) {
			t.Parallel()
			f := newBPAFlow(t, nil)
			require.NoError(t, f.bpaPrepare())
			require.NoError(t, f.step("local-bpa-check", "-state", f.state, "-regions", "us-east-1,us-west-2"))
			require.NoError(t, f.step("local-bpa-import", "-state", f.state))
			rm := f.callsOf(stepBPAStateRm)
			require.Len(t, rm, 1)
			assert.Contains(t, rm[0], " rm='"+bpaAddress("us-east-1")+"' ")
			imports := f.callsOf(stepBPAImport)
			require.Len(t, imports, 2)
			assert.True(t, strings.HasSuffix(imports[0], " import=-input=false -no-color '"+bpaAddress("us-east-1")+"' 'us-east-1@us-east-1'"), imports[0])
			assert.True(t, strings.HasSuffix(imports[1], " import=-input=false -no-color '"+bpaAddress("us-west-2")+"' 'us-west-2@us-west-2'"), imports[1])
			assert.Contains(t, imports[0], "profile=tabp-admin-breakglass ")
			assert.Contains(t, f.localState().Done, stageBPAImport)
		})

		t.Run("外す前と import の順に起動する", func(t *testing.T) {
			t.Parallel()
			f := newBPAFlow(t, nil)
			require.NoError(t, f.bpaPrepare())
			require.NoError(t, f.step("local-bpa-check", "-state", f.state, "-regions", "us-east-1"))
			require.NoError(t, f.step("local-bpa-import", "-state", f.state))
			var order []string
			for l := range strings.Lines(f.calls()) {
				step, _, _ := strings.Cut(l, " ")
				if strings.HasPrefix(step, "terraform-") {
					order = append(order, step)
				}
			}
			assert.Equal(t, []string{stepBPAStateList, stepBPAStateRm, stepBPAImport}, order)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("import が落ちれば止まり、印を残さない。やり直すと state に無い region は import だけをする", func(t *testing.T) {
			t.Parallel()
			f := newBPAFlow(t, map[string]string{stepBPAImport + ".rc": "1"})
			require.NoError(t, f.bpaPrepare())
			require.NoError(t, f.step("local-bpa-check", "-state", f.state, "-regions", "us-east-1"))
			err := f.step("local-bpa-import", "-state", f.state)
			require.ErrorIs(t, err, errBPATerraform)
			assert.NotContains(t, f.localState().Done, stageBPAImport)
			require.NoError(t, os.Remove(filepath.Join(f.k, stepBPAImport+".rc")))
			require.NoError(t, os.WriteFile(filepath.Join(f.k, stepBPAStateList+".2.out"), []byte("aws_x.this\n"), 0o600))
			require.NoError(t, f.step("local-bpa-import", "-state", f.state))
			assert.Len(t, f.callsOf(stepBPAStateRm), 1)
			assert.Len(t, f.callsOf(stepBPAImport), 2)
		})

		t.Run("取り込み済みでやり直した import が落ちれば、印を外し、show は terraform を起動しない", func(t *testing.T) {
			t.Parallel()
			f := newBPAFlow(t, nil)
			require.NoError(t, f.bpaPrepare())
			require.NoError(t, f.step("local-bpa-check", "-state", f.state, "-regions", "us-east-1"))
			require.NoError(t, f.step("local-bpa-import", "-state", f.state))
			require.Contains(t, f.localState().Done, stageBPAImport)
			require.NoError(t, os.WriteFile(filepath.Join(f.k, stepBPAImport+".rc"), []byte("1"), 0o600))
			require.ErrorIs(t, f.step("local-bpa-import", "-state", f.state), errBPATerraform)
			assert.NotContains(t, f.localState().Done, stageBPAImport)
			require.ErrorIs(t, f.step("local-bpa-show", "-state", f.state), errLocalNotReady)
			assert.Empty(t, f.callsOf(stepBPAShow))
		})

		t.Run("state list が落ちれば、外さずに止まる", func(t *testing.T) {
			t.Parallel()
			f := newBPAFlow(t, map[string]string{stepBPAStateList + ".rc": "1"})
			require.NoError(t, f.bpaPrepare())
			require.NoError(t, f.step("local-bpa-check", "-state", f.state, "-regions", "us-east-1"))
			require.ErrorIs(t, f.step("local-bpa-import", "-state", f.state), errBPATerraform)
			assert.Empty(t, f.callsOf(stepBPAStateRm))
			assert.Empty(t, f.callsOf(stepBPAImport))
		})

		t.Run("state rm が落ちれば、import せずに止まる", func(t *testing.T) {
			t.Parallel()
			f := newBPAFlow(t, map[string]string{stepBPAStateRm + ".rc": "1"})
			require.NoError(t, f.bpaPrepare())
			require.NoError(t, f.step("local-bpa-check", "-state", f.state, "-regions", "us-east-1"))
			require.ErrorIs(t, f.step("local-bpa-import", "-state", f.state), errBPATerraform)
			assert.Empty(t, f.callsOf(stepBPAImport))
		})

		t.Run("local-bpa-check が終わっていなければ、terraform を起動しない", func(t *testing.T) {
			t.Parallel()
			f := newBPAFlow(t, nil)
			require.NoError(t, f.bpaPrepare())
			require.ErrorIs(t, f.step("local-bpa-import", "-state", f.state), errLocalNotReady)
			assert.Empty(t, f.callsOf(stepBPAStateList))
		})

		t.Run("region が残っていなければ errLocalNotReady", func(t *testing.T) {
			t.Parallel()
			f := newBPAFlow(t, nil)
			require.NoError(t, f.bpaPrepare())
			require.NoError(t, f.step("local-bpa-check", "-state", f.state, "-regions", "us-east-1"))
			f.editState(func(s *ciState) { s.BPARegions = nil })
			require.ErrorIs(t, f.step("local-bpa-import", "-state", f.state), errLocalNotReady)
			assert.Empty(t, f.callsOf(stepBPAStateList))
		})
	})
}

func Test_localBPAShowStep(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("取り込んだ region の id・region・mode を確かめ、apply の前の確認の手順を指す", func(t *testing.T) {
			t.Parallel()
			f := newBPAFlow(t, nil)
			require.NoError(t, f.bpaPrepare())
			require.NoError(t, f.bpaReimport("us-east-1,us-west-2"))
			assert.Contains(t, f.stdout.String(), "us-west-2: id・region us-west-2、mode "+bpaMode+"\n")
			assert.Contains(t, f.stdout.String(), "docs/setup/account-baseline.md 3.3 の手順3")
			assert.NotContains(t, f.stdout.String(), "local-plan-")
			assert.Len(t, f.callsOf(stepBPAShow), 1)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, v := range map[string]map[string]any{
			"region が provider の既定のまま": bpaValues("ap-northeast-1", "us-west-2", bpaMode),
			"id が違う":                   bpaValues("us-west-2", "ap-northeast-1", bpaMode),
			"mode が違う":                 bpaValues("us-west-2", "us-west-2", "off"),
			"aws_region が違う":           {"id": "us-west-2", "region": "us-west-2", "aws_region": "ap-northeast-1", "internet_gateway_block_mode": bpaMode},
			"値が欠けている":                  {},
		} {
			t.Run(name+"なら errBPAState で、終了コード 1", func(t *testing.T) {
				t.Parallel()
				f := newBPAFlow(t, map[string]string{stepBPAShow + ".out": bpaShow(t, map[string]map[string]any{
					bpaAddress("us-east-1"): bpaValues("us-east-1", "us-east-1", bpaMode),
					bpaAddress("us-west-2"): v,
				})})
				require.NoError(t, f.bpaPrepare())
				err := f.bpaReimport("us-east-1,us-west-2")
				require.ErrorIs(t, err, errBPAState)
				assert.Equal(t, 1, exitCode(err))
			})
		}

		t.Run("region が state に無ければ errBPAState", func(t *testing.T) {
			t.Parallel()
			f := newBPAFlow(t, map[string]string{stepBPAShow + ".out": bpaShow(t, map[string]map[string]any{
				bpaAddress("us-east-1"): bpaValues("us-east-1", "us-east-1", bpaMode),
			})})
			require.NoError(t, f.bpaPrepare())
			require.ErrorIs(t, f.bpaReimport("us-east-1,us-west-2"), errBPAState)
		})

		t.Run("region が残っていなければ errLocalNotReady で、terraform を起動しない", func(t *testing.T) {
			t.Parallel()
			f := newBPAFlow(t, nil)
			require.NoError(t, f.bpaPrepare())
			require.NoError(t, f.step("local-bpa-check", "-state", f.state, "-regions", "us-east-1"))
			require.NoError(t, f.step("local-bpa-import", "-state", f.state))
			f.editState(func(s *ciState) { s.BPARegions = nil })
			require.ErrorIs(t, f.step("local-bpa-show", "-state", f.state), errLocalNotReady)
			assert.Empty(t, f.callsOf(stepBPAShow))
		})

		t.Run("taint されたままなら errBPAState", func(t *testing.T) {
			t.Parallel()
			raw := strings.Replace(bpaShow(t, map[string]map[string]any{bpaAddress("us-east-1"): bpaValues("us-east-1", "us-east-1", bpaMode)}),
				`"values":{"aws_region"`, `"tainted":true,"values":{"aws_region"`, 1)
			require.Contains(t, raw, `"tainted":true`)
			f := newBPAFlow(t, map[string]string{stepBPAShow + ".out": raw})
			require.NoError(t, f.bpaPrepare())
			require.ErrorIs(t, f.bpaReimport("us-east-1"), errBPAState)
		})

		t.Run("show の出力を読めなければ errBPAShow で、終了コード 2", func(t *testing.T) {
			t.Parallel()
			f := newBPAFlow(t, map[string]string{stepBPAShow + ".out": "not json"})
			require.NoError(t, f.bpaPrepare())
			err := f.bpaReimport("us-east-1")
			require.ErrorIs(t, err, errBPAShow)
			assert.Equal(t, 2, exitCode(err))
		})

		t.Run("show が落ちれば errBPATerraform", func(t *testing.T) {
			t.Parallel()
			f := newBPAFlow(t, map[string]string{stepBPAShow + ".rc": "1"})
			require.NoError(t, f.bpaPrepare())
			require.ErrorIs(t, f.bpaReimport("us-east-1"), errBPATerraform)
		})

		t.Run("取り込みが終わっていなければ、terraform を起動しない", func(t *testing.T) {
			t.Parallel()
			f := newBPAFlow(t, nil)
			require.NoError(t, f.bpaPrepare())
			require.NoError(t, f.step("local-bpa-check", "-state", f.state, "-regions", "us-east-1"))
			require.ErrorIs(t, f.step("local-bpa-show", "-state", f.state), errLocalNotReady)
			assert.Empty(t, f.callsOf(stepBPAShow))
		})
	})
}
