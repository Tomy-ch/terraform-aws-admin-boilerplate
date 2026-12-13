package main

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/replica"
	"terraform-aws-boilerplate/scripts/lib/replica/replicatest"
)

func Test_steps(t *testing.T) {
	t.Parallel()

	// 写しと正本のずれの検査なので、実物の宣言を読む（ADR-0702 決定17 の但し書き）。
	actualPath := filepath.Join("..", "replica-test", "expected", "ops-notification.json")

	t.Run("段の集合は、実物の ops-notification の宣言の probes と同じで、作る前と破棄の後の段を持たない", func(t *testing.T) {
		t.Parallel()

		decl, err := replica.ReadDeclaration(os.ReadFile, actualPath)
		require.NoError(t, err)
		require.NotEmpty(t, decl.Probes)
		assert.Empty(t, decl.PreProbes)
		assert.Empty(t, decl.PostProbes)

		assert.ElementsMatch(t, decl.Probes, slices.Collect(maps.Keys(steps())))
	})

	t.Run("テストの宣言は、実物の宣言と同じ中身", func(t *testing.T) {
		t.Parallel()

		actual, err := replica.ReadDeclaration(os.ReadFile, actualPath)
		require.NoError(t, err)

		copied, err := replica.ReadDeclaration(func(string) ([]byte, error) { return []byte(declJSON), nil }, "decl.json")
		require.NoError(t, err)

		assert.Equal(t, actual, copied)
	})

	t.Run("段は aws だけを起動し、共通の flag のほかに region だけを受ける", func(t *testing.T) {
		t.Parallel()

		s := steps()["wiring"]
		assert.Equal(t, []string{"region"}, s.Flags)
		assert.Equal(t, replica.ToolAWS, s.Tool)
		assert.Empty(t, s.When)
	})

	argv := []string{"wiring", "-decl", "decl.json", "-run", thisRun, "-work", work, "-region", region}

	for name, c := range map[string]struct {
		want   int
		edit   map[string]replicatest.Result
		record bool
	}{
		"配線が決めた形なら 0":       {0, nil, true},
		"配線が決めた形と違えば 1":     {1, map[string]replicatest.Result{eastTopicCall: {Out: topicJSON(eastTopicARN, keyARN)}}, true},
		"応答を読めなければ 2":       {2, map[string]replicatest.Result{homeTopicCall: {Out: "{}"}}, true},
		"記録が無ければ、何も起動せずに 2": {2, nil, false},
	} {
		t.Run("枠を通した wiring は、"+name+"を結果に置く", func(t *testing.T) {
			t.Parallel()

			h := newHarness(t, wiringResponses(c.edit))
			if c.record {
				h.withRecord(t, testRecord())
			}

			var out bytes.Buffer

			h.env.Stdout = &out

			assert.Equal(t, c.want, replica.Main(tool, steps(), argv, h.env))
			assert.Equal(t, string(rune('0'+c.want))+"\n", string(h.fs.Files[filepath.Join(work, replica.ResultsDir, "wiring")]))
			assertPublic(t, out.String())

			if !c.record {
				assert.Empty(t, h.aws.Calls)
			}
		})
	}
}

func Test_readReplica(t *testing.T) {
	t.Parallel()

	t.Run("run の region の鍵の ARN から partition とアカウントを、output から2つの置き場と role・policy の名前を読む", func(t *testing.T) {
		t.Parallel()

		r, err := readReplica(testRecord())
		require.NoError(t, err)
		assert.Equal(t, testReplica(), r)
	})

	t.Run("ほかの partition の鍵も読む", func(t *testing.T) {
		t.Parallel()

		rec := testRecord()
		rec.Outputs["key_arn"] = "arn:aws-us-gov:kms:" + region + ":" + account + ":key/" + keyID
		rec.Outputs["east_key_arn"] = "arn:aws-us-gov:kms:" + east + ":" + account + ":key/" + eastKeyID

		r, err := readReplica(rec)
		require.NoError(t, err)
		assert.Equal(t, "aws-us-gov", r.partition)
	})

	for name, edit := range map[string]func(rec *replica.Record){
		"run の region の鍵の ARN が無い":    func(rec *replica.Record) { delete(rec.Outputs, "key_arn") },
		"us-east-1 の鍵の ARN が無い":       func(rec *replica.Record) { delete(rec.Outputs, "east_key_arn") },
		"run の region の鍵の ID が無い":     func(rec *replica.Record) { delete(rec.Outputs, "key_id") },
		"us-east-1 の鍵の ID が無い":        func(rec *replica.Record) { delete(rec.Outputs, "east_key_id") },
		"us-east-1 の鍵の ARN が ARN でない": func(rec *replica.Record) { rec.Outputs["east_key_arn"] = "x" + eastKeyARN[3:] },
		"鍵の ARN の区切りが1つ多い":            func(rec *replica.Record) { rec.Outputs["key_arn"] = keyARN + ":x" },
		"2つの鍵の partition が空": func(rec *replica.Record) {
			rec.Outputs["key_arn"] = "arn::kms:" + region + ":" + account + ":key/" + keyID
			rec.Outputs["east_key_arn"] = "arn::kms:" + east + ":" + account + ":key/" + eastKeyID
		},
		"KMS の ARN でない": func(rec *replica.Record) {
			rec.Outputs["key_arn"] = "arn:aws:sns:" + region + ":" + account + ":key/" + keyID
		},
		"run の region の鍵が us-east-1 に在る": func(rec *replica.Record) {
			rec.Outputs["key_arn"] = "arn:aws:kms:" + east + ":" + account + ":key/" + keyID
		},
		"us-east-1 の鍵が run の region に在る": func(rec *replica.Record) {
			rec.Outputs["east_key_arn"] = "arn:aws:kms:" + region + ":" + account + ":key/" + eastKeyID
		},
		"2つの鍵のアカウントが11桁": func(rec *replica.Record) {
			rec.Outputs["key_arn"] = "arn:aws:kms:" + region + ":" + account[1:] + ":key/" + keyID
			rec.Outputs["east_key_arn"] = "arn:aws:kms:" + east + ":" + account[1:] + ":key/" + eastKeyID
		},
		"2つの鍵のアカウントが13桁": func(rec *replica.Record) {
			rec.Outputs["key_arn"] = "arn:aws:kms:" + region + ":" + account + "1:key/" + keyID
			rec.Outputs["east_key_arn"] = "arn:aws:kms:" + east + ":" + account + "1:key/" + eastKeyID
		},
		"鍵の ID が ARN と違う": func(rec *replica.Record) { rec.Outputs["east_key_id"] = keyID },
		"鍵の ID の形が違う": func(rec *replica.Record) {
			rec.Outputs["key_id"], rec.Outputs["key_arn"] = "x", "arn:aws:kms:"+region+":"+account+":key/x"
		},
		"2つの鍵のアカウントが違う": func(rec *replica.Record) {
			rec.Outputs["east_key_arn"] = "arn:aws:kms:" + east + ":222222222222:key/" + eastKeyID
		},
		"2つの鍵の partition が違う": func(rec *replica.Record) {
			rec.Outputs["east_key_arn"] = "arn:aws-cn:kms:" + east + ":" + account + ":key/" + eastKeyID
		},
		"Topic の名前が無い":                      func(rec *replica.Record) { delete(rec.Outputs, "topic_name") },
		"us-east-1 の Topic の名前が無い":          func(rec *replica.Record) { delete(rec.Outputs, "east_topic_name") },
		"schedule group の名前が無い":             func(rec *replica.Record) { delete(rec.Outputs, "group_name") },
		"us-east-1 の schedule group の名前が無い": func(rec *replica.Record) { delete(rec.Outputs, "east_group_name") },
		"schedule の名前が無い":                   func(rec *replica.Record) { delete(rec.Outputs, "schedule_name") },
		"us-east-1 の schedule の名前が無い":       func(rec *replica.Record) { delete(rec.Outputs, "east_schedule_name") },
		"心拍の role の名前が無い":                   func(rec *replica.Record) { delete(rec.Outputs, "heartbeat_role_name") },
		"channel role の名前が無い":               func(rec *replica.Record) { delete(rec.Outputs, "chat_role_name") },
		"読み取りの policy の名前が無い":               func(rec *replica.Record) { delete(rec.Outputs, "chat_policy_name") },
	} {
		t.Run(name+"なら、記録を読めないにする", func(t *testing.T) {
			t.Parallel()

			rec := testRecord()
			rec.Outputs = maps.Clone(rec.Outputs)
			edit(&rec)

			_, err := readReplica(rec)
			require.ErrorIs(t, err, replica.ErrRecord)
		})
	}
}

func Test_replicaSet_places(t *testing.T) {
	t.Parallel()

	t.Run("run の region、us-east-1 の順に置き場を返す", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, []place{homePlace(), eastPlace()}, testReplica().places())
	})
}

func Test_replicaSet_arn(t *testing.T) {
	t.Parallel()

	r := replicaSet{partition: "aws-us-gov", account: account}

	t.Run("記録の partition・アカウントと、渡した region で、service の resource の ARN を組む", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, "arn:aws-us-gov:sns:us-gov-west-1:"+account+":x", r.arn("sns", "us-gov-west-1", "x"))
	})

	t.Run("region が空なら、global な service の ARN を組む", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, "arn:aws-us-gov:iam::"+account+":role/x", r.arn("iam", "", "role/x"))
	})
}
