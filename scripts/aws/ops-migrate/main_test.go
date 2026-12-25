package main

import (
	"bytes"
	"context"
	"flag"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/xerrors"
)

var testNow = time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)

const soundControl = `{"version":1,"rules":[
{"id":"read-key","match":["kms","describe-key","--key-id","*"],"action":"allow","reason":"鍵の状態を読む"}
]}`

func fixedDeps() deps {
	return deps{now: func() time.Time { return testNow }}
}

func writeControl(t *testing.T, body string) (dir, name string) {
	t.Helper()

	dir = t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "control.json"), []byte(body), 0o600))

	return dir, "control.json"
}

func Test_run(t *testing.T) {
	t.Parallel()

	t.Run("通る制御ファイルは 0 で、stderr に何も書かない", func(t *testing.T) {
		t.Parallel()

		dir, name := writeControl(t, soundControl)
		var out, errOut bytes.Buffer
		assert.Equal(t, 0, run(context.Background(), []string{"check", "-control", name}, &out, &errOut, dir, fixedDeps()))
		assert.Contains(t, out.String(), "ルール 1 件を検査しました")
		assert.Empty(t, errOut.String())
	})

	t.Run("違反は 1 で、stderr に1行で書く", func(t *testing.T) {
		t.Parallel()

		dir, name := writeControl(t, `{"version":1,"rules":[{"id":"a","match":["kms","describe-key","--key-id","*"],"action":"allow","reason":""}]}`)
		var out, errOut bytes.Buffer
		assert.Equal(t, 1, run(context.Background(), []string{"check", "-control", name}, &out, &errOut, dir, fixedDeps()))
		assert.Contains(t, errOut.String(), "❌ ops-migrate: control.json: 1 件: 制御ファイルの検査が落ちました")
	})

	t.Run("plan・apply・verify の失敗は、入力の値を含めない公開の形で出す", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		w.write(t, "ops/migration.json", `{"version":1,"basis":{"removed_by":1},"lines":[["sns","delete-topic","--topic-arn","file://AKIASECRETVALUE"]]}`)
		var out, errOut bytes.Buffer
		code := run(context.Background(), []string{"plan", "-env", "stg", "-execution-id", "e-1", "-control", "control.json",
			"-ledger-bucket", testBucket, "-region", testRegion, "-role-arn", planRole, "-regions", testRegion, "-allowed-regions-file", "regions.tf", "-migration", "ops/migration.json",
			"-apply-role-arn", applyRole, "-repository", testRepo, "-commit", testCommit}, &out, &errOut, w.dir, w.deps())
		assert.Equal(t, 2, code)
		assert.Equal(t, "❌ ops-migrate: "+errBuiltin.Error()+"（行 1）\n", errOut.String())
		assert.Empty(t, out.String())
	})

	t.Run("使い方の誤りは 2", func(t *testing.T) {
		t.Parallel()

		var out, errOut bytes.Buffer
		assert.Equal(t, 2, run(context.Background(), nil, &out, &errOut, t.TempDir(), fixedDeps()))
		assert.Contains(t, errOut.String(), errUsage.Error())
	})
}

// ledgerArgs は、経路（local）の正しい値が揃った subcommand の起動の引数に、-ledger-bucket の bucket を足したものです。
func ledgerArgs(t *testing.T, w *world, sub string, local bool, bucket string) []string {
	t.Helper()
	args := []string{sub, "-env", "stg", "-execution-id", testExecution, "-control", "control.json", "-region", testRegion, "-ledger-bucket", bucket}
	key := testManifestKey
	if local {
		args = append(args, "-role-arn", localRole, "-local", w.writeCredentials(t, "cred-"+sub+".json", "AK-"+sub), "-project", testProject)
		key = "stg/" + localAssumedID + "/manifest.json"
	} else {
		args = append(args, "-role-arn", w.role(map[string]string{"plan": "plan", "apply": "apply", "verify": "verify"}[sub]))
	}
	switch sub {
	case "plan":
		args = append(args, "-regions", testRegion, "-allowed-regions-file", "regions.tf", "-migration", "ops/migration.json",
			"-apply-role-arn", args[slices.Index(args, "-role-arn")+1], "-repository", testRepo, "-commit", testCommit, "-trigger", triggerSCPDenied, "-trigger-basis", "x")
		if !local {
			args = args[:len(args)-4]
		}
	case "apply":
		args = append(args, "-manifest-key", key, "-digest", strings.Repeat("0", 64), "-version-id", "v1", "-repository", testRepo)
		if !local {
			args = append(args, "-run-id", applyRun)
		}
	case "verify":
		args = append(args, "-manifest-key", key, "-ledger-key-arn", ledgerKey)
	}

	return args
}

// stopArgs は、ほかの引数が揃った apply の起動に、試験の停止の指定 stop（nil なら省略）を足した引数です。local が偽なら
// CI の経路の引数にする。
func stopArgs(local bool, stop []string) []string {
	args := []string{"apply", "-env", "dev", "-execution-id", "e-1", "-control", "c", "-region", testRegion,
		"-digest", strings.Repeat("0", 64), "-version-id", "v1", "-repository", testRepo}
	if local {
		args = append(args, "-ledger-bucket", testLocalBucket, "-role-arn", localRole, "-local", "c.json", "-project", testProject, "-manifest-key", "dev/"+localAssumedID+"/manifest.json")
	} else {
		args = append(args, "-ledger-bucket", testBucket, "-role-arn", "arn:aws:iam::"+testAccount+":role/proj-dev-ci-ops-apply", "-run-id", applyRun, "-manifest-key", "dev/AROAPROJDEVCIOPSPLAN:e-1/manifest.json")
	}

	return append(args, stop...)
}

// assertPrincipalStage は、dispatch の誤り err が、経路（local）の資格情報の主体の確かめの段で落ちたものであることを
// 確かめます。CI の経路は role を引き受けに行き、手元の経路は資格情報のファイルの session で主体を確かめる。
func assertPrincipalStage(t *testing.T, w *world, err error, sub string, local bool) {
	t.Helper()

	code := "IDPCommunicationError"
	if local {
		code = "ExpiredToken"
		assert.Empty(t, w.sts.calls, "手元の経路は role を引き受けない")
		assert.Equal(t, []string{"AK-" + sub}, w.sts.identities, "資格情報のファイルの session で主体を確かめた")
	} else {
		assert.Len(t, w.sts.calls, 1, "CI の経路は role を引き受けに行った")
		assert.Empty(t, w.sts.identities)
	}
	assert.Contains(t, publicError(err), "code="+code)
}

func Test_dispatch(t *testing.T) {
	t.Parallel()

	for name, args := range map[string][]string{
		"サブコマンドが無い":         nil,
		"知らないサブコマンド":        {"delete"},
		"plan の共通の値が無い":     {"plan", "-migration", "m.json"},
		"apply の env の形が違う": {"apply", "-env", "Dev", "-execution-id", "e-1", "-control", "c", "-ledger-bucket", testBucket, "-region", testRegion, "-role-arn", applyRole},
		"verify の余分な位置の引数":  {"verify", "-env", "stg", "-execution-id", "e-1", "-control", "c", "-ledger-bucket", testBucket, "-region", testRegion, "-role-arn", verifyRole, "x"},
		"verify の猶予が時間でない":  {"verify", "-lag", "x"},
		"知らない flag":         {"check", "-no-such-flag"},
		"-control が無い":      {"check"},
		"-control が空":       {"check", "-control", ""},
		"余分な位置の引数が在る":       {"check", "-control", "a.json", "b.json"},
	} {
		t.Run(name+"なら errUsage", func(t *testing.T) {
			t.Parallel()

			require.ErrorIs(t, dispatch(context.Background(), args, &bytes.Buffer{}, t.TempDir(), fixedDeps()), errUsage)
		})
	}

	for _, sub := range []string{"plan", "apply", "verify"} {
		for name, c := range map[string]struct {
			local  bool
			bucket string
		}{
			"CI の経路に手元の経路の Bucket":  {false, testLocalBucket},
			"手元の経路に CI の経路の Bucket": {true, testBucket},
			"CI の経路に任意の名前":          {false, "my-bucket"},
			"手元の経路に接尾辞の付いた名前":       {true, testLocalBucket + "-x"},
			"CI の経路に ops-ledgerx":   {false, "proj-log-archive-ops-ledgerx-" + testLogArchive + "-" + testRegion + "-an"},
		} {
			t.Run(sub+" の"+name+"は、STS にも S3 にも触れずに errUsage", func(t *testing.T) {
				t.Parallel()

				w := newWorld(t)
				d := w.localDeps(t, "")
				d.getenv = w.deps().getenv
				err := dispatch(context.Background(), ledgerArgs(t, w, sub, c.local, c.bucket), &bytes.Buffer{}, w.dir, d)
				require.ErrorIs(t, err, errUsage)
				assert.Empty(t, w.sts.calls)
				assert.Empty(t, w.sts.identities)
				assert.Empty(t, w.ledger.keys())
				assert.Zero(t, w.ledger.gets+w.ledger.lists)
			})
		}
	}

	for _, sub := range []string{"plan", "apply", "verify"} {
		for name, local := range map[string]bool{"CI の経路": false, "手元の経路": true} {
			t.Run(sub+" の"+name+"の正規の Bucket の名前は、引数の検査を通って資格情報の主体の確かめまで進み、S3 に触れない", func(t *testing.T) {
				t.Parallel()

				// 次の段（CI は AssumeRoleWithWebIdentity、手元は GetCallerIdentity）を、この例に固有のエラーで落とす。
				w := newWorld(t)
				w.sts.err = apiErr{code: "IDPCommunicationError", status: 400}
				w.sts.callerErr = apiErr{code: "ExpiredToken", status: 403}
				d := w.localDeps(t, "")
				d.getenv = w.deps().getenv
				bucket := testBucket
				if local {
					bucket = testLocalBucket
				}
				err := dispatch(context.Background(), ledgerArgs(t, w, sub, local, bucket), &bytes.Buffer{}, w.dir, d)
				require.ErrorIs(t, err, errAssume)
				assertPrincipalStage(t, w, err, sub, local)
				assert.Empty(t, w.ledger.keys())
				assert.Zero(t, w.ledger.gets+w.ledger.lists)
			})
		}
	}

	for name, c := range map[string]struct {
		args []string
		want error
	}{
		"CI の経路での指定は errUsage":        {stopArgs(false, []string{"-stop-after-accept", "1"}), errUsage},
		"数でない値は errUsage":             {stopArgs(true, []string{"-stop-after-accept", "x"}), errUsage},
		"明示した 0 は errUsage":           {stopArgs(true, []string{"-stop-after-accept", "0"}), errUsage},
		"省略は使い方の誤りにならず、端末の確認まで進む":     {stopArgs(true, nil), errNotTerminal},
		"正の行の番号は使い方の誤りにならず、端末の確認まで進む": {stopArgs(true, []string{"-stop-after-accept", "1"}), errNotTerminal},
	} {
		t.Run("試験の停止の指定の"+name, func(t *testing.T) {
			t.Parallel()

			require.ErrorIs(t, dispatch(context.Background(), c.args, &bytes.Buffer{}, t.TempDir(), fixedDeps()), c.want)
		})
	}

	t.Run("plan・apply・verify は flag の値を各段へ渡す", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		common := []string{"-env", "stg", "-execution-id", "e-1", "-control", "control.json", "-ledger-bucket", testBucket, "-region", testRegion}
		var out bytes.Buffer
		require.NoError(t, dispatch(context.Background(), append(append([]string{"plan"}, common...), "-role-arn", planRole,
			"-regions", testRegion, "-allowed-regions-file", "regions.tf", "-migration", "ops/migration.json", "-apply-role-arn", applyRole, "-repository", testRepo, "-commit", testCommit), &out, w.dir, w.deps()))
		w.approveTitle(t)
		digest := digestOf(w.ledger.body(t, testManifestKey))
		assert.Contains(t, out.String(), "manifest_key="+testManifestKey+"\nmanifest_digest="+digest+"\nmanifest_version_id=v1\n")
		require.NoError(t, dispatch(context.Background(), append(append([]string{"apply"}, common...), "-role-arn", applyRole,
			"-manifest-key", testManifestKey, "-digest", digest, "-version-id", "v1", "-repository", testRepo, "-run-id", applyRun, "-approve-run-id", approveRun), &out, w.dir, w.deps()))
		assert.Len(t, w.kms.sends, 1)
		w.advance(time.Minute)
		err := dispatch(context.Background(), append(append([]string{"verify"}, common...), "-role-arn", verifyRole, "-manifest-key", testManifestKey, "-lag", "1m", "-ledger-key-arn", ledgerKey), &out, w.dir, w.deps())
		require.ErrorIs(t, err, errTrail, "-lag の1分を待ち終えて plan の要求が0件")
	})

	t.Run("check は作業ディレクトリから相対の path を読む", func(t *testing.T) {
		t.Parallel()

		dir, name := writeControl(t, soundControl)
		require.NoError(t, dispatch(context.Background(), []string{"check", "-control", name}, &bytes.Buffer{}, dir, fixedDeps()))
	})
}

func Test_exitCode(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		err  error
		want int
	}{
		"成功は 0":           {nil, 0},
		"違反は 1":           {xerrors.Wrap(errViolation, "x"), 1},
		"canary の不成立は 1":  {xerrors.Wrap(errCanary, "x"), 1},
		"使い方の誤りは 2":       {xerrors.Wrap(errUsage, "x"), 2},
		"読めない入力は 2":       {xerrors.Wrap(errRead, "x"), 2},
		"解釈できない制御ファイルは 2": {xerrors.Wrap(errShape, "x"), 2},
		"ルール0件は 2":        {xerrors.Wrap(errNoRules, "x"), 2},
		"照合の所見は 1":        {xerrors.Wrap(errVerifyFindings, "x"), 1},
		"結果不明の停止は 3":      {xerrors.Wrap(errResultUnknown, "x"), 3},
		"試験の停止は 3":        {xerrors.Wrap(errTestStop, "x"), 3},
		"確認の打ち込みの不一致は 2":  {xerrors.Wrap(errConfirm, "x"), 2},
		"照合待ちは 4":         {xerrors.Wrap(errVerifyPending, "x"), 4},
		"AWS のエラーは 2":     {xerrors.Wrap(errAWS, "x"), 2},
		"承認の欠けは 2":        {xerrors.Wrap(errNotApproved, "x"), 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, c.want, exitCode(c.err))
		})
	}
}

func Test_selfDigest(t *testing.T) {
	t.Parallel()

	t.Run("実行している binary の SHA-256 を返す", func(t *testing.T) {
		t.Parallel()

		got, err := selfDigest()
		require.NoError(t, err)
		exe, err := os.Executable()
		require.NoError(t, err)
		b, err := os.ReadFile(exe)
		require.NoError(t, err)
		assert.Equal(t, digestOf(b), got)
	})
}

func Test_publicError(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		err  error
		want string
	}{
		"sentinel の文だけを出し、入力の値を出さない":            {xerrors.Wrapf(errBuiltin, "値 %q", "AKIASECRETVALUE"), errBuiltin.Error()},
		"行の番号を添える":                              {atLine(2, xerrors.Wrap(errPrecondition, "x")), errPrecondition.Error() + "（行 2）"},
		"具体的な sentinel を選ぶ":                     {xerrors.Wrap(xerrors.Wrap(errResultUnknown, "x"), errRecord.Error()), errResultUnknown.Error()},
		"publicdiag の診断を添える":                    {atLine(1, awsError(errAWS, "KMS", "DeleteAlias", apiErr{code: "NotFoundException", status: 400})), errAWS.Error() + "（行 1） 診断: kind=api-error; service=KMS; operation=DeleteAlias; status=400; code=NotFoundException"},
		"知らない誤りは定型の文":                           {xerrors.New("AKIASECRETVALUE"), "失敗しました"},
		"dev の approve の行の拒否は理由を出し、ルールの名前を出さない": {atLine(2, xerrors.Wrapf(errMergeApprove, "approve のルール %q に当たります", "AKIASECRETVALUE")), errMergeApprove.Error() + "（行 2）"},
		"approve の行の拒否を、承認の欠けより先に選ぶ":            {xerrors.Join(errNotApproved, errMergeApprove), errMergeApprove.Error()},
		"試験の停止は行の番号を添え、資格情報のファイルの path を出さない":   {atLine(1, xerrors.Wrapf(errTestStop, "%s", "AKIASECRETVALUE")), errTestStop.Error() + "（行 1）"},
		"手元の資格情報の誤りは sentinel の文だけを出す":          {xerrors.Wrapf(errLocalCredential, "%s", "AKIASECRETVALUE"), errLocalCredential.Error()},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := publicError(c.err)
			assert.Equal(t, c.want, got)
			assert.NotContains(t, got, "AKIASECRETVALUE")
		})
	}

	t.Run("文法に合わない診断は出さない", func(t *testing.T) {
		t.Parallel()

		got := publicError(diagError{line: "診断: code=" + testAccount, err: errAWS})
		assert.Equal(t, errAWS.Error(), got)
	})
}

func Test_lineError_Error(t *testing.T) {
	t.Parallel()

	t.Run("行の番号と包んだ誤りの文", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, "行 3: "+errDenied.Error(), lineError{n: 3, err: errDenied}.Error())
	})
}

func Test_lineError_Unwrap(t *testing.T) {
	t.Parallel()

	t.Run("包んだ誤りを返す", func(t *testing.T) {
		t.Parallel()

		require.ErrorIs(t, lineError{n: 3, err: errDenied}.Unwrap(), errDenied)
	})
}

func Test_atLine(t *testing.T) {
	t.Parallel()

	t.Run("行の番号を持ち、sentinel を辿れる", func(t *testing.T) {
		t.Parallel()

		err := atLine(4, xerrors.Wrap(errReplan, "x"))
		require.ErrorIs(t, err, errReplan)
		var le lineError
		require.ErrorAs(t, err, &le)
		assert.Equal(t, 4, le.n)
	})
}

func Test_commonFlagsOn(t *testing.T) {
	t.Parallel()

	t.Run("共通の flag を読む", func(t *testing.T) {
		t.Parallel()

		fs := flag.NewFlagSet("x", flag.ContinueOnError)
		var c commonFlags
		commonFlagsOn(fs, &c)
		require.NoError(t, fs.Parse([]string{"-env", "stg", "-execution-id", "e-1", "-control", "c", "-ledger-bucket", "b", "-region", "r", "-role-arn", "a", "-local", "l", "-project", "p"}))
		assert.Equal(t, commonFlags{Env: "stg", ExecutionID: "e-1", Control: "c", Bucket: "b", Region: "r", RoleARN: "a", Local: "l", Project: "p"}, c)
	})
}

func Test_parseFlags(t *testing.T) {
	t.Parallel()

	newFS := func() (*flag.FlagSet, *commonFlags) {
		fs := flag.NewFlagSet("x", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		var c commonFlags
		commonFlagsOn(fs, &c)

		return fs, &c
	}
	ok := []string{"-env", "stg", "-execution-id", "e-1", "-control", "c", "-ledger-bucket", testBucket, "-region", testRegion, "-role-arn", planRole}

	t.Run("形の合う flag は通る", func(t *testing.T) {
		t.Parallel()

		fs, c := newFS()
		require.NoError(t, parseFlags(fs, ok, c, true))
	})

	for name, c := range map[string]struct {
		args     []string
		validate bool
	}{
		"知らない flag": {[]string{"-x"}, false},
		"余分な位置の引数":  {append(slices.Clone(ok), "extra"), false},
		"形の誤った共通の値": {[]string{"-env", "Dev"}, true},
	} {
		t.Run(name+"は errUsage", func(t *testing.T) {
			t.Parallel()

			fs, cf := newFS()
			require.ErrorIs(t, parseFlags(fs, c.args, cf, c.validate), errUsage)
		})
	}
}
