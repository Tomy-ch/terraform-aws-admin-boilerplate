package main

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/replica"
	"terraform-aws-boilerplate/scripts/lib/replica/replicatest"
)

func Test_steps(t *testing.T) {
	t.Parallel()

	registered := steps(fixedClock(now))

	// 写しと正本のずれの検査なので、実物の宣言を読む（ADR-0702 決定17 の但し書き）。
	t.Run("段の集合は、実物の ops-ledger の宣言の probes と同じ", func(t *testing.T) {
		t.Parallel()

		decl, err := replica.ReadDeclaration(os.ReadFile, filepath.Join("..", "replica-test", "expected", "ops-ledger.json"))
		require.NoError(t, err)
		require.NotEmpty(t, decl.Probes)

		assert.ElementsMatch(t, decl.Probes, slices.Collect(maps.Keys(registered)))
	})

	t.Run("テストの宣言は、実物の宣言と同じ中身", func(t *testing.T) {
		t.Parallel()

		actual, err := replica.ReadDeclaration(os.ReadFile, filepath.Join("..", "replica-test", "expected", "ops-ledger.json"))
		require.NoError(t, err)

		copied, err := replica.ReadDeclaration(func(string) ([]byte, error) { return []byte(declJSON), nil }, "decl.json")
		require.NoError(t, err)

		assert.Equal(t, actual, copied)
	})

	t.Run("宣言の段の順は settings・write・lock（後の段は前の段の結果を読む）", func(t *testing.T) {
		t.Parallel()

		decl, err := replica.ReadDeclaration(os.ReadFile, filepath.Join("..", "replica-test", "expected", "ops-ledger.json"))
		require.NoError(t, err)

		assert.Equal(t, []string{settingsStep, writeStep, "lock"}, decl.Probes)
	})

	t.Run("どの段も -region を受け、aws だけを起動する段として登録する", func(t *testing.T) {
		t.Parallel()

		for name, s := range registered {
			assert.Equal(t, []string{"region"}, s.Flags, name)
			assert.Equal(t, replica.ToolAWS, s.Tool, name)
		}
	})

	argv := func(step string) []string {
		return []string{step, "-decl", "decl.json", "-run", thisRun, "-work", work, "-region", region}
	}

	t.Run("枠を通して settings を呼ぶと、最初の起動へ進み、失敗を結果の 2 にする", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t, map[string]replicatest.Result{lockKey: {Err: replica.ErrAWS}}).withRecord(t, testRecord())

		var out bytes.Buffer

		h.env.Stdout = &out

		assert.Equal(t, 2, replica.Main(tool, steps(fixedClock(now)), argv("settings"), h.env))
		assert.Contains(t, out.String(), replica.ErrAWS.Error())
		assert.Equal(t, "2\n", string(h.fs.Files[filepath.Join(work, replica.ResultsDir, "settings")]))
	})

	for _, name := range []string{"settings", "write", "lock"} {
		t.Run("枠を通して "+name+" を呼ぶと、記録が無ければ何も起動せず、結果に 2 を置く", func(t *testing.T) {
			t.Parallel()

			h := newHarness(t, nil)

			assert.Equal(t, 2, replica.Main(tool, steps(fixedClock(now)), argv(name), h.env))
			assert.Equal(t, "2\n", string(h.fs.Files[filepath.Join(work, replica.ResultsDir, name)]))
			assert.Empty(t, h.aws.Calls)
		})
	}

	t.Run("枠を通した settings・write・lock は、前の段の結果を読んで、次の段の要求へ進む", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t, settingsResponses()).withRecord(t, testRecord())
		writeResponses(h)
		maps.Copy(h.aws.Responses, lockResponses())

		require.Equal(t, 0, replica.Main(tool, steps(fixedClock(now)), argv("settings"), h.env))
		require.Equal(t, 0, replica.Main(tool, steps(fixedClock(now)), argv("write"), h.env))
		require.Equal(t, 0, replica.Main(tool, steps(fixedClock(now)), argv("lock"), h.env))
		assert.Len(t, h.aws.Calls, len(wantSettingsCalls())+len(wantWriteCalls())+len(wantLockArgs()))
	})

	noSuchBucket := cliError("NoSuchBucket", "GetObjectLockConfiguration")

	for name, edit := range map[string]func(map[string]replicatest.Result){
		"settings の保持が期待と違えば": func(r map[string]replicatest.Result) {
			r[lockKey] = replicatest.Result{Out: strings.Replace(lockOK, "GOVERNANCE", "COMPLIANCE", 1)}
		},
		"Bucket が無ければ": func(r map[string]replicatest.Result) {
			for _, k := range []string{lockKey, encryptionKey, httpListKey, httpsListKey} {
				r[k] = noSuchBucket
			}
		},
	} {
		t.Run("実際の作業の directory を通して、"+name+"、settings は 1 で、write と lock は aws を起動せずに結果に 2 を置く", func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			r := settingsResponses()
			edit(r)
			h := newHarness(t, r)
			h.env.ReadFile, h.env.WriteFile, h.env.MkdirAll = os.ReadFile, os.WriteFile, os.MkdirAll

			decl := filepath.Join(dir, "decl.json")
			require.NoError(t, os.WriteFile(decl, []byte(declJSON), 0o600))
			require.NoError(t, os.WriteFile(filepath.Join(dir, replica.RecordFile), []byte(toJSON(t, testRecord())), 0o600))

			args := func(step string) []string {
				return []string{step, "-decl", decl, "-run", thisRun, "-work", dir, "-region", region}
			}

			require.Equal(t, 1, replica.Main(tool, steps(fixedClock(now)), args("settings"), h.env))

			calls := len(h.aws.Calls)

			for _, step := range []string{writeStep, "lock"} {
				assert.Equal(t, 2, replica.Main(tool, steps(fixedClock(now)), args(step), h.env), step)

				raw, err := os.ReadFile(filepath.Join(dir, replica.ResultsDir, step))
				require.NoError(t, err, step)
				assert.Equal(t, "2\n", string(raw), step)
			}

			assert.Len(t, h.aws.Calls, calls)
		})
	}

	t.Run("枠を通した settings が NG なら、write は書き込みを送らずに結果に 0 を置かない", func(t *testing.T) {
		t.Parallel()

		r := settingsResponses()
		r[lockKey] = replicatest.Result{Out: strings.Replace(lockOK, "GOVERNANCE", "COMPLIANCE", 1)}
		h := newHarness(t, r).withRecord(t, testRecord())

		require.Equal(t, 1, replica.Main(tool, steps(fixedClock(now)), argv("settings"), h.env))

		calls := len(h.aws.Calls)
		code := replica.Main(tool, steps(fixedClock(now)), argv("write"), h.env)

		assert.NotEqual(t, 0, code)
		assert.Len(t, h.aws.Calls, calls)
	})
}

func Test_readLedger(t *testing.T) {
	t.Parallel()

	t.Run("Bucket・region・2つの鍵の ARN を読む", func(t *testing.T) {
		t.Parallel()

		l, err := readLedger(testRecord())
		require.NoError(t, err)
		assert.Equal(t, testLedger(), l)
	})

	for name, edit := range map[string]func(replica.Record){
		"記録の鍵の ARN が無い":    func(r replica.Record) { delete(r.Outputs, "kms_key_arn") },
		"記録の鍵の ARN が別の ID": func(r replica.Record) { r.Outputs["kms_key_id"] = accessLogKeyID },
		"アクセスログの鍵の ARN が別の region": func(r replica.Record) {
			r.Outputs["access_log_kms_key_arn"] = strings.Replace(logKeyARN, region, "us-east-1", 1)
		},
		"2つの鍵の partition が違う": func(r replica.Record) {
			r.Outputs["access_log_kms_key_arn"] = strings.Replace(logKeyARN, "arn:aws:", "arn:aws-us-gov:", 1)
		},
		"2つの鍵のアカウントが違う": func(r replica.Record) {
			r.Outputs["access_log_kms_key_arn"] = strings.Replace(logKeyARN, account, "222222222222", 1)
		},
		"鍵の ARN が kms でない": func(r replica.Record) { r.Outputs["kms_key_arn"] = strings.Replace(ledgerKeyARN, ":kms:", ":s3:", 1) },
		"鍵の ID の形でない": func(r replica.Record) {
			r.Outputs["kms_key_id"] = "x"
			r.Outputs["kms_key_arn"] = "arn:aws:kms:" + region + ":" + account + ":key/x"
		},
		"Bucket の名前が無い": func(r replica.Record) { delete(r.Outputs, "bucket_name") },
	} {
		t.Run(name+"なら、記録を読めないにする", func(t *testing.T) {
			t.Parallel()

			rec := testRecord()
			edit(rec)

			_, err := readLedger(rec)
			require.ErrorIs(t, err, replica.ErrRecord)
		})
	}
}

func Test_passed(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		result *string
		want   bool
	}{
		"結果が 0 なら合格": {ptr("0\n"), true}, "結果が無ければ合格でない": {nil, false}, "結果が 1 なら合格でない": {ptr("1\n"), false},
		"結果が 2 なら合格でない": {ptr("2\n"), false}, "空なら合格でない": {ptr(""), false}, "数でなければ合格でない": {ptr("0x\n"), false},
		// verdict が合格と読む形は、ここも合格と読む。
		"改行の無い 0 も合格": {ptr("0"), true}, "前後に空白の在る 0 も合格": {ptr(" 0 \n"), true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			h := newHarness(t, nil)
			if c.result != nil {
				h.withResult(settingsStep, *c.result)
			}

			s, _ := newStage(t, h, stageArgs("write"))
			assert.Equal(t, c.want, passed(s, settingsStep))
		})
	}

	t.Run("ほかの段の結果は読まない", func(t *testing.T) {
		t.Parallel()

		s, _ := newStage(t, newHarness(t, nil).withResult(writeStep, "0\n"), stageArgs("lock"))
		assert.False(t, passed(s, settingsStep))
	})
}
