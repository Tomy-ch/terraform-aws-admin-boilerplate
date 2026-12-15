package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_runApply(t *testing.T) {
	t.Parallel()

	apply := func(t *testing.T, w *world, f applyFlags) (string, error) {
		t.Helper()
		var out bytes.Buffer
		err := runApply(context.Background(), f, w.dir, &out, w.deps())

		return out.String(), err
	}

	t.Run("承認を記録し、試行を取り、行ごとに意図・送信・結果を記録して、試行の終わりを書く", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		digest, version := w.plan(t)
		out, err := apply(t, w, w.applyFlags(digest, version))
		require.NoError(t, err)
		assert.Equal(t, "診断: service=kms; operation=ScheduleKeyDeletion\n診断: service=sns; operation=DeleteTopic\n試行 1: 送った行 2 / 2\n", out)
		assert.Equal(t, []string{"ScheduleKeyDeletion k1 7"}, w.kms.sends)
		assert.Equal(t, []string{"DeleteTopic " + testTopic}, w.sns.sends)
		assert.Equal(t, []string{
			"sandbox/e-1/manifest.json", "sandbox/e-1/approval.json", "sandbox/e-1/attempt-1/start.json",
			"sandbox/e-1/attempt-1/line-1/intent.json", "sandbox/e-1/attempt-1/line-1/result.json",
			"sandbox/e-1/attempt-1/line-2/intent.json", "sandbox/e-1/attempt-1/line-2/result.json",
			"sandbox/e-1/attempt-1/end.json",
		}, w.ledger.keys())

		var rec approvalRecord
		require.NoError(t, json.Unmarshal(w.ledger.body(t, "sandbox/e-1/approval.json"), &rec))
		ld, err := lineDigest(w.manifest(t).Lines[1])
		require.NoError(t, err)
		assert.Equal(t, approvalRecord{
			ManifestDigest: digest, VersionID: version, Environment: "sandbox-ops-apply", RunID: applyRun, Approver: "owner",
			Reconfirmations: []reconfirmation{{Line: 2, LineDigest: ld, RunID: approveRun, Approver: "owner"}},
		}, rec)
		var start attemptStartRecord
		require.NoError(t, json.Unmarshal(w.ledger.body(t, "sandbox/e-1/attempt-1/start.json"), &start))
		assert.Equal(t, attemptStartRecord{
			Attempt: 1, ManifestDigest: digest, RunID: applyRun,
			SessionARN:  "arn:aws:sts::" + testAccount + ":assumed-role/proj-sandbox-ci-ops-apply/e-1",
			AccessKeyID: "AK-proj-sandbox-ci-ops-apply", Started: "2026-12-15T00:00:00Z", CredentialExpiry: "2026-12-15T01:00:00Z",
		}, start)
		var res resultRecord
		require.NoError(t, json.Unmarshal(w.ledger.body(t, "sandbox/e-1/attempt-1/line-1/result.json"), &res))
		assert.Equal(t, resultRecord{Attempt: 1, Line: 1, Requests: 1, RequestIDs: []string{"req-kms"}, Written: "2026-12-15T00:00:00Z"}, res)
	})

	t.Run("書き込みの前の照合のどれかが違えば、承認も試行も記録せず、何も送らない", func(t *testing.T) {
		t.Parallel()

		for name, c := range map[string]struct {
			mutate func(*testing.T, *world, *applyFlags)
			want   error
		}{
			"起動の digest が違う": {func(_ *testing.T, _ *world, f *applyFlags) { f.Digest = strings.Repeat("0", 64) }, errMismatch},
			"版 ID が無い":       {func(_ *testing.T, _ *world, f *applyFlags) { f.VersionID = "v9" }, errRecord},
			"引き受けた role が期待する role と違う": {func(_ *testing.T, _ *world, f *applyFlags) {
				f.RoleARN = "arn:aws:iam::" + testAccount + ":role/proj-sandbox-ci-other"
			}, errMismatch},
			"機構の binary が違う": {nil, errMismatch},
			"制御ファイルが変わった":    {func(t *testing.T, w *world, _ *applyFlags) { w.write(t, "control.json", testControl+"\n") }, errMismatch},
			"制御ファイルの照合が変わった": {func(t *testing.T, w *world, _ *applyFlags) {
				w.write(t, "control.json", strings.Replace(testControl, `"action":"approve"`, `"action":"allow"`, 1))
			}, errMismatch},
			"region が違う": {func(_ *testing.T, _ *world, f *applyFlags) { f.Region = "us-east-1" }, errMismatch},
			"env が違う":    {func(_ *testing.T, _ *world, f *applyFlags) { f.Env = "dev" }, errRecord},
			"失効した":       {func(_ *testing.T, w *world, _ *applyFlags) { w.advance(manifestTTL) }, errManifestExpired},
			"apply の承認が無い": {func(_ *testing.T, w *world, _ *applyFlags) {
				w.github["/repos/o/r/actions/runs/"+applyRun+"/approvals"] = `[]`
			}, errNotApproved},
			"approve の行の再確認の run が無い": {func(_ *testing.T, _ *world, f *applyFlags) { f.ApproveRunID = "" }, errNotApproved},
			"再確認の run の題が行の digest を含まない": {func(_ *testing.T, w *world, _ *applyFlags) {
				w.github["/repos/o/r/actions/runs/"+approveRun] = `{"display_title":"ops-approve"}`
			}, errNotApproved},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()

				w := newWorld(t)
				digest, version := w.plan(t)
				f := w.applyFlags(digest, version)
				d := w.deps()
				if c.mutate == nil {
					d.selfDigest = func() (string, error) { return "other", nil }
				} else {
					c.mutate(t, w, &f)
				}
				err := runApply(context.Background(), f, w.dir, &bytes.Buffer{}, d)
				require.ErrorIs(t, err, c.want)
				assert.Equal(t, []string{"sandbox/e-1/manifest.json"}, w.ledger.keys())
				assert.Empty(t, w.kms.sends)
				assert.Empty(t, w.sns.sends)
			})
		}
	})

	t.Run("違う digest と版 ID の組の承認の記録が既に在れば、送らない", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		digest, version := w.plan(t)
		other, _ := canonicalJSON(approvalRecord{ManifestDigest: strings.Repeat("1", 64), VersionID: version, Environment: "sandbox-ops-apply", RunID: "9", Approver: "x"})
		_, err := ledger{api: w.ledger, bucket: testBucket}.put(context.Background(), "sandbox/e-1/approval.json", other)
		require.NoError(t, err)
		_, err = apply(t, w, w.applyFlags(digest, version))
		require.ErrorIs(t, err, errNotApproved)
		assert.Empty(t, w.kms.sends)
	})

	t.Run("試行の番号をほかの起動が先に取れば、何も送らずに errAttemptTaken", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		digest, version := w.plan(t)
		w.ledger.failPut = func(key string) error {
			if key == "sandbox/e-1/attempt-1/start.json" {
				return apiErr{code: "PreconditionFailed", status: 412}
			}

			return nil
		}
		_, err := apply(t, w, w.applyFlags(digest, version))
		require.ErrorIs(t, err, errAttemptTaken)
		assert.Empty(t, w.kms.sends)
		assert.NotContains(t, w.ledger.keys(), "sandbox/e-1/attempt-1/end.json")
	})

	t.Run("前の試行が終了も失効もしていなければ、次の試行は何も送らずに終える", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		digest, version := w.plan(t)
		w.ledger.failPut = func(key string) error {
			if strings.HasSuffix(key, "end.json") {
				return apiErr{code: "InternalError", status: 500}
			}

			return nil
		}
		_, err := apply(t, w, w.applyFlags(digest, version))
		require.ErrorIs(t, err, errRecord)
		w.ledger.failPut = nil
		sent := len(w.kms.sends)
		_, err = apply(t, w, w.applyFlags(digest, version))
		require.ErrorIs(t, err, errAttemptActive)
		assert.Len(t, w.kms.sends, sent)
	})

	t.Run("AWS が受理した後に結果を失った行は結果不明で止まり、再開は事後の状態で達成を確かめて送り直さない", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		digest, version := w.plan(t)
		w.ledger.failPut = func(key string) error {
			if strings.HasSuffix(key, "line-1/result.json") {
				return errNoResponse
			}

			return nil
		}
		_, err := apply(t, w, w.applyFlags(digest, version))
		require.ErrorIs(t, err, errResultUnknown)
		assert.Equal(t, []string{"ScheduleKeyDeletion k1 7"}, w.kms.sends)
		assert.Empty(t, w.sns.sends, "後続を止める")

		w.ledger.failPut = nil
		out, err := apply(t, w, w.applyFlags(digest, version))
		require.NoError(t, err)
		assert.Contains(t, out, "試行 2: 送った行 1 / 2")
		assert.Equal(t, []string{"ScheduleKeyDeletion k1 7"}, w.kms.sends, "副作用を重ねない")
		assert.Equal(t, []string{"DeleteTopic " + testTopic}, w.sns.sends)
		var res resultRecord
		require.NoError(t, json.Unmarshal(w.ledger.body(t, "sandbox/e-1/attempt-2/line-1/result.json"), &res))
		assert.Equal(t, resolvedByPost, res.Resolution)
	})

	t.Run("AWS がエラーを返した行は結果を記録して止まり、その manifest の再開は何も送らない", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		digest, version := w.plan(t)
		w.kms.sendErr = apiErr{code: "KMSInvalidStateException", status: 400, reqID: "req-bad"}
		_, err := apply(t, w, w.applyFlags(digest, version))
		require.ErrorIs(t, err, errAWS)
		assert.NotContains(t, err.Error(), "secret message", "AWS のエラーの文を出さない")
		assert.Contains(t, err.Error(), "code=KMSInvalidStateException")
		var res resultRecord
		require.NoError(t, json.Unmarshal(w.ledger.body(t, "sandbox/e-1/attempt-1/line-1/result.json"), &res))
		assert.Equal(t, "KMSInvalidStateException", res.ErrorCode)
		assert.Equal(t, []string{"req-bad"}, res.RequestIDs)

		w.kms.sendErr = nil
		_, err = apply(t, w, w.applyFlags(digest, version))
		require.ErrorIs(t, err, errManifestEnded)
		assert.Len(t, w.kms.sends, 1)
		assert.Empty(t, w.sns.sends)
	})

	t.Run("同じ承認で再開するとき、置かれた承認の記録を照らして使う", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		digest, version := w.plan(t)
		w.sns.sendErr = errNoResponse
		_, err := apply(t, w, w.applyFlags(digest, version))
		require.ErrorIs(t, err, errResultUnknown)
		w.sns.sendErr = nil
		_, err = apply(t, w, w.applyFlags(digest, version))
		require.ErrorIs(t, err, errReplan, "topic は消えておらず、事後の状態から達成を確かめられない")
		assert.Len(t, w.sns.sends, 1)
	})

	for name, mutate := range map[string]func(*applyFlags){
		"-digest が64桁の16進でない":    func(f *applyFlags) { f.Digest = "x" },
		"-version-id の形が違う":      func(f *applyFlags) { f.VersionID = "a b" },
		"-repository の形が違う":      func(f *applyFlags) { f.Repository = "o" },
		"-run-id が数字でない":         func(f *applyFlags) { f.RunID = "r" },
		"-approve-run-id が数字でない": func(f *applyFlags) { f.ApproveRunID = "r" },
	} {
		t.Run(name+"なら errUsage", func(t *testing.T) {
			t.Parallel()

			w := newWorld(t)
			f := w.applyFlags(strings.Repeat("0", 64), "v1")
			mutate(&f)
			_, err := apply(t, w, f)
			require.ErrorIs(t, err, errUsage)
			assert.Empty(t, w.sts.calls)
		})
	}
}

func Test_githubAPI(t *testing.T) {
	t.Parallel()

	t.Run("GITHUB_API_URL が無ければ api.github.com を根にする", func(t *testing.T) {
		t.Parallel()

		d := newWorld(t).deps()
		d.getenv = func(k string) string { return map[string]string{"GITHUB_TOKEN": "x"}[k] }
		api, err := githubAPI(d, testRepo)
		require.NoError(t, err)
		assert.Equal(t, "https://api.github.com/repos/o/r", api.Base)
	})

	for name, env := range map[string]map[string]string{
		"GITHUB_TOKEN が無い":           {"GITHUB_API_URL": "https://api.github.example"},
		"GITHUB_API_URL が https でない": {"GITHUB_API_URL": "http://api.github.example", "GITHUB_TOKEN": "x"},
		"GITHUB_API_URL が利用者を含む":     {"GITHUB_API_URL": "https://u@api.github.example", "GITHUB_TOKEN": "x"},
	} {
		t.Run(name+"なら errUsage", func(t *testing.T) {
			t.Parallel()

			d := newWorld(t).deps()
			d.getenv = func(k string) string { return env[k] }
			_, err := githubAPI(d, testRepo)
			require.ErrorIs(t, err, errUsage)
		})
	}
}

func Test_checkManifest(t *testing.T) {
	t.Parallel()

	s := session{Account: testAccount, Partition: "aws", RoleARN: applyRole}
	w := newWorld(t)
	w.plan(t)
	m := w.manifest(t)
	f := w.applyFlags("", "")
	cd := digestOf([]byte(testControl))

	t.Run("すべて一致し、失効の1ナノ秒前なら通る", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, checkManifest(m, f, s, "md", cd, testNow.Add(manifestTTL-time.Nanosecond)))
	})

	t.Run("失効の瞬間は errManifestExpired", func(t *testing.T) {
		t.Parallel()

		require.ErrorIs(t, checkManifest(m, f, s, "md", cd, testNow.Add(manifestTTL)), errManifestExpired)
	})

	for name, mutate := range map[string]func(*manifest, *applyFlags, *session){
		"実行 ID":        func(_ *manifest, f *applyFlags, _ *session) { f.ExecutionID = "e-2" },
		"リポジトリ":        func(_ *manifest, f *applyFlags, _ *session) { f.Repository = "o/x" },
		"account":      func(_ *manifest, _ *applyFlags, s *session) { s.Account = "111111111111" },
		"partition":    func(_ *manifest, _ *applyFlags, s *session) { s.Partition = "aws-cn" },
		"制御ファイルの path": func(_ *manifest, f *applyFlags, _ *session) { f.Control = "other.json" },
		"format":       func(m *manifest, _ *applyFlags, _ *session) { m.Format = 2 },
	} {
		t.Run(name+"が違えば errMismatch", func(t *testing.T) {
			t.Parallel()

			m2, f2, s2 := m, f, s
			mutate(&m2, &f2, &s2)
			require.ErrorIs(t, checkManifest(m2, f2, s2, "md", cd, testNow), errMismatch)
		})
	}

	t.Run("失効の時刻を読めなければ errManifest", func(t *testing.T) {
		t.Parallel()

		m2 := m
		m2.Expires = "x"
		require.ErrorIs(t, checkManifest(m2, f, s, "md", cd, testNow), errManifest)
	})
}

func Test_checkLines(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.plan(t)
	ctl, err := loadControl(w.dir, "control.json", testNow)
	require.NoError(t, err)
	base := w.manifest(t)
	clone := func() manifest {
		b, _ := encodeManifest(base)
		m, _ := decodeManifest(b)

		return m
	}

	t.Run("planner と制御ファイルのとおりの行は通る", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, checkLines(clone(), ctl.rules, "sandbox", testNow))
	})

	for name, c := range map[string]struct {
		mutate func(*manifest)
		want   error
	}{
		"argv が操作から生成し直したものと違う": {func(m *manifest) { m.Lines[0].Op.Args["key-id"] = "k2" }, errMismatch},
		"argv が書き込みの操作でない":      {func(m *manifest) { m.Lines[0].Argv = []string{"kms", "describe-key", "--key-id", "k1"} }, errMismatch},
		"行の番号が飛ぶ":               {func(m *manifest) { m.Lines[1].N = 3 }, errMismatch},
		"前提が planner の組むものと違う": {func(m *manifest) {
			m.Lines[0].Preconditions[0].Argv = []string{"kms", "describe-key", "--key-id", "k2"}
		}, errMismatch},
		"前提が無い":                     {func(m *manifest) { m.Lines[0].Preconditions = nil }, errMismatch},
		"前提の操作が argv と違う":           {func(m *manifest) { m.Lines[0].Preconditions[0].Op.Args["key-id"] = "k2" }, errMismatch},
		"再開の型が違う":                   {func(m *manifest) { m.Lines[0].Resume = resumeToken }, errMismatch},
		"公開の要約が違う":                  {func(m *manifest) { m.Lines[0].PublicSummary = "診断: service=kms" }, errMismatch},
		"整数の引数が int32 に収まらない":       {func(m *manifest) { setWindow(m, 1<<40) }, errMismatch},
		"照合の action が manifest と違う": {func(m *manifest) { m.Lines[1].Action = actionAllow }, errDenied},
		"照合の rule が manifest と違う":   {func(m *manifest) { m.Lines[0].Rule = "other" }, errDenied},
		"行が0件":                      {func(m *manifest) { m.Lines = nil }, errManifest},
	} {
		t.Run(name+"なら書き込みを送らない", func(t *testing.T) {
			t.Parallel()

			m := clone()
			c.mutate(&m)
			require.ErrorIs(t, checkLines(m, ctl.rules, "sandbox", testNow), c.want)
		})
	}

	t.Run("前提の読み直しが phase: apply で許されなければ errDenied", func(t *testing.T) {
		t.Parallel()

		w2 := newWorld(t)
		w2.write(t, "control.json", strings.Replace(testControl, `{"id":"reread-key","match":["kms","describe-key","--key-id","*"],"action":"allow","phase":"apply","reason":"鍵を読み直す"},`, "", 1))
		ctl2, err := loadControl(w2.dir, "control.json", testNow)
		require.NoError(t, err)
		require.ErrorIs(t, checkLines(clone(), ctl2.rules, "sandbox", testNow), errDenied)
	})
}

func setWindow(m *manifest, days float64) {
	m.Lines[0].Op.Args["pending-window-in-days"] = days
	argv, _ := generateArgv(m.Lines[0].Op)
	m.Lines[0].Argv = argv
}

func Test_storeApproval(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	digest, version := w.plan(t)
	m := w.manifest(t)
	ld, err := lineDigest(m.Lines[1])
	require.NoError(t, err)
	good := approvalRecord{
		ManifestDigest: digest, VersionID: version, Environment: "sandbox-ops-apply", RunID: applyRun, Approver: "owner",
		Reconfirmations: []reconfirmation{{Line: 2, LineDigest: ld, RunID: approveRun, Approver: "owner"}},
	}
	f := w.applyFlags(digest, version)

	t.Run("新しい記録を置く", func(t *testing.T) {
		t.Parallel()

		lg := &fakeLedger{}
		require.NoError(t, storeApproval(context.Background(), ledger{api: lg, bucket: testBucket}, good, m, f))
		assert.Equal(t, []string{"sandbox/e-1/approval.json"}, lg.keys())
	})

	t.Run("同じ組の記録が既に在れば、その記録で通る", func(t *testing.T) {
		t.Parallel()

		lg := &fakeLedger{}
		l := ledger{api: lg, bucket: testBucket}
		require.NoError(t, storeApproval(context.Background(), l, good, m, f))
		again := good
		again.RunID = "303"
		require.NoError(t, storeApproval(context.Background(), l, again, m, f))
	})

	t.Run("既に在る記録が読めなければ errNotApproved", func(t *testing.T) {
		t.Parallel()

		lg := &fakeLedger{}
		l := ledger{api: lg, bucket: testBucket}
		_, err := l.put(context.Background(), "sandbox/e-1/approval.json", []byte(`{"unknown":1}`))
		require.NoError(t, err)
		require.ErrorIs(t, storeApproval(context.Background(), l, good, m, f), errNotApproved)
	})

	t.Run("組めた記録自身が合わなければ、置かずに errNotApproved", func(t *testing.T) {
		t.Parallel()

		lg := &fakeLedger{}
		bad := good
		bad.Reconfirmations = nil
		require.ErrorIs(t, storeApproval(context.Background(), ledger{api: lg, bucket: testBucket}, bad, m, f), errNotApproved)
		assert.Empty(t, lg.keys())
	})
}

func Test_nextAttempt(t *testing.T) {
	t.Parallel()

	expiry := testNow.Add(time.Hour)
	started := func(k int) attemptLog {
		return attemptLog{Start: attemptStartRecord{Attempt: k, CredentialExpiry: expiry.Format(time.RFC3339Nano)}}
	}
	ended := started(1)
	ended.End = &attemptEndRecord{Attempt: 1}

	for name, c := range map[string]struct {
		hist []attemptLog
		now  time.Time
		want int
		err  error
	}{
		"記録が無ければ初回の 1":            {nil, testNow, 1, nil},
		"終了した試行の次":                {[]attemptLog{ended}, testNow, 2, nil},
		"終了していない試行は、失効の1ナノ秒後なら次へ": {[]attemptLog{started(1)}, expiry.Add(time.Nanosecond), 2, nil},
		"終了していない試行は、失効の瞬間はまだ送りうる": {[]attemptLog{started(1)}, expiry, 0, errAttemptActive},
		"失効の時刻を読めない試行は errRecord": {[]attemptLog{{Start: attemptStartRecord{Attempt: 1, CredentialExpiry: "x"}}}, testNow, 0, errRecord},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := nextAttempt(c.hist, c.now)
			if c.err != nil {
				require.ErrorIs(t, err, c.err)

				return
			}
			require.NoError(t, err)
			assert.Equal(t, c.want, got)
		})
	}
}

func Test_lineHistory(t *testing.T) {
	t.Parallel()

	a := func(intents []int, results map[int]string) attemptLog {
		l := attemptLog{Intents: map[int]intentRecord{}, Results: map[int]resultRecord{}}
		for _, n := range intents {
			l.Intents[n] = intentRecord{Line: n}
		}
		for n, code := range results {
			l.Results[n] = resultRecord{Line: n, ErrorCode: code}
		}

		return l
	}

	for name, c := range map[string]struct {
		hist                  []attemptLog
		done, failed, pending bool
	}{
		"記録の無い行":              {nil, false, false, false},
		"意図だけの行は pending":     {[]attemptLog{a([]int{1}, nil)}, false, false, true},
		"結果の在る行は done":        {[]attemptLog{a([]int{1}, map[int]string{1: ""})}, true, false, false},
		"後の試行で結果を得た行は done":   {[]attemptLog{a([]int{1}, nil), a([]int{1}, map[int]string{1: ""})}, true, false, false},
		"AWS のエラーの結果は failed": {[]attemptLog{a([]int{1}, map[int]string{1: "X"})}, true, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			done, failed, pending := lineHistory(c.hist, 1)
			assert.Equal(t, [3]bool{c.done, c.failed, c.pending}, [3]bool{done, failed, pending})
		})
	}
}

func Test_applyLines(t *testing.T) {
	t.Parallel()

	setup := func(t *testing.T) (*world, manifest, ledger) {
		t.Helper()
		w := newWorld(t)
		w.plan(t)

		return w, w.manifest(t), ledger{api: w.ledger, bucket: testBucket}
	}
	svc := func(w *world) services { return services{kms: w.kms, sns: w.sns} }
	pendingAt := func(n int) []attemptLog {
		return []attemptLog{{Intents: map[int]intentRecord{n: {Line: n}}, Results: map[int]resultRecord{}}}
	}

	t.Run("前提が plan の時点から変われば、その行を送らずに errPrecondition", func(t *testing.T) {
		t.Parallel()

		w, m, lg := setup(t)
		w.kms.states["k1"] = "Disabled"
		sent, err := applyLines(context.Background(), w.deps(), svc(w), lg, m, nil, 1)
		require.ErrorIs(t, err, errPrecondition)
		assert.Zero(t, sent)
		assert.Empty(t, w.kms.sends)
	})

	t.Run("書き込みの直前に失効を評価し、失効していれば送らない", func(t *testing.T) {
		t.Parallel()

		w, m, lg := setup(t)
		w.advance(manifestTTL)
		_, err := applyLines(context.Background(), w.deps(), svc(w), lg, m, nil, 1)
		require.ErrorIs(t, err, errManifestExpired)
		assert.Empty(t, w.kms.sends)
	})

	t.Run("意図を記録できなければ送らない", func(t *testing.T) {
		t.Parallel()

		w, m, lg := setup(t)
		w.ledger.failPut = func(string) error { return apiErr{code: "AccessDenied", status: 403} }
		_, err := applyLines(context.Background(), w.deps(), svc(w), lg, m, nil, 1)
		require.ErrorIs(t, err, errRecord)
		assert.Empty(t, w.kms.sends)
	})

	t.Run("replan の型の意図だけの行は、送らずに errReplan", func(t *testing.T) {
		t.Parallel()

		w, m, lg := setup(t)
		m.Lines[0].Resume = resumeReplan
		_, err := applyLines(context.Background(), w.deps(), svc(w), lg, m, pendingAt(1), 2)
		require.ErrorIs(t, err, errReplan)
		assert.Empty(t, w.kms.sends)
	})

	t.Run("token の型の意図だけの行は、前提を読み直さずに同じ要求を送り直す", func(t *testing.T) {
		t.Parallel()

		w, m, lg := setup(t)
		m.Lines[0].Resume = resumeToken
		w.kms.states["k1"] = "Disabled"
		sent, err := applyLines(context.Background(), w.deps(), svc(w), lg, m, pendingAt(1), 2)
		require.NoError(t, err)
		assert.Equal(t, 2, sent)
		assert.Equal(t, []string{"ScheduleKeyDeletion k1 7"}, w.kms.sends)
	})

	t.Run("postcondition の型の意図だけの行は、事後の状態なら送らずに結果を記録する", func(t *testing.T) {
		t.Parallel()

		w, m, lg := setup(t)
		w.kms.states["k1"] = "PendingDeletion"
		sent, err := applyLines(context.Background(), w.deps(), svc(w), lg, m, pendingAt(1), 2)
		require.NoError(t, err)
		assert.Equal(t, 1, sent)
		assert.Empty(t, w.kms.sends)
		assert.Contains(t, w.ledger.keys(), "sandbox/e-1/attempt-2/line-1/result.json")
		assert.NotContains(t, w.ledger.keys(), "sandbox/e-1/attempt-2/line-1/intent.json")
	})

	t.Run("postcondition の事後の読み取りが失敗すれば errAWS", func(t *testing.T) {
		t.Parallel()

		w, m, lg := setup(t)
		_, err := applyLines(context.Background(), w.deps(), services{kms: errKMS{apiErr{code: "AccessDeniedException", status: 400}}}, lg, m, pendingAt(1), 2)
		require.ErrorIs(t, err, errAWS)
	})

	t.Run("失効の時刻を読めない manifest は errManifest", func(t *testing.T) {
		t.Parallel()

		w, m, lg := setup(t)
		m.Expires = "x"
		_, err := applyLines(context.Background(), w.deps(), svc(w), lg, m, nil, 1)
		require.ErrorIs(t, err, errManifest)
	})
}

func Test_sendLine(t *testing.T) {
	t.Parallel()

	setup := func(t *testing.T) (*world, manifest, ledger) {
		t.Helper()
		w := newWorld(t)
		w.plan(t)

		return w, w.manifest(t), ledger{api: w.ledger, bucket: testBucket}
	}

	t.Run("応答の無い失敗は結果を記録せずに errResultUnknown", func(t *testing.T) {
		t.Parallel()

		w, m, lg := setup(t)
		w.kms.sendErr = errNoResponse
		err := sendLine(context.Background(), w.deps(), services{kms: w.kms}, lg, m, m.Lines[0], 1)
		require.ErrorIs(t, err, errResultUnknown)
		assert.Contains(t, w.ledger.keys(), "sandbox/e-1/attempt-1/line-1/intent.json")
		assert.NotContains(t, w.ledger.keys(), "sandbox/e-1/attempt-1/line-1/result.json")
	})

	t.Run("code の無い AWS のエラーは HTTP の状態を code として記録する", func(t *testing.T) {
		t.Parallel()

		w, m, lg := setup(t)
		w.kms.sendErr = apiErr{status: 503}
		err := sendLine(context.Background(), w.deps(), services{kms: w.kms}, lg, m, m.Lines[0], 1)
		require.ErrorIs(t, err, errAWS)
		var res resultRecord
		require.NoError(t, json.Unmarshal(w.ledger.body(t, "sandbox/e-1/attempt-1/line-1/result.json"), &res))
		assert.Equal(t, "HTTP503", res.ErrorCode)
		assert.Equal(t, []string{}, res.RequestIDs)
	})

	t.Run("意図の key が既に在れば送らない", func(t *testing.T) {
		t.Parallel()

		w, m, lg := setup(t)
		_, err := lg.put(context.Background(), "sandbox/e-1/attempt-1/line-1/intent.json", []byte(`{}`))
		require.NoError(t, err)
		require.ErrorIs(t, sendLine(context.Background(), w.deps(), services{kms: w.kms}, lg, m, m.Lines[0], 1), errRecordExists)
		assert.Empty(t, w.kms.sends)
	})
}
