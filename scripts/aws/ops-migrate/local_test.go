package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_breakGlassRoleARN(t *testing.T) {
	t.Parallel()

	t.Run("break-glass の role の partition とアカウントで、project の role の ARN を組む", func(t *testing.T) {
		t.Parallel()

		got, ok := breakGlassRoleARN("arn:aws:iam::"+testAccount+":role/break-glass/other-break-glass", testProject)
		assert.True(t, ok)
		assert.Equal(t, localRole, got)
	})

	for name, arn := range map[string]string{
		"path の無い role":           "arn:aws:iam::" + testAccount + ":role/proj-break-glass",
		"別の path の role":          "arn:aws:iam::" + testAccount + ":role/ops/proj-break-glass",
		"break-glass でない名前の role": "arn:aws:iam::" + testAccount + ":role/break-glass/proj-admin",
		"空の ARN":                  "",
	} {
		t.Run(name+"なら ok が偽", func(t *testing.T) {
			t.Parallel()

			got, ok := breakGlassRoleARN(arn, testProject)
			assert.False(t, ok)
			assert.Empty(t, got)
		})
	}
}

func Test_rolePartition(t *testing.T) {
	t.Parallel()

	t.Run("CI の用途の role と break-glass の role の partition を返し、ほかの形は空", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, "aws", rolePartition(planRole))
		assert.Equal(t, "aws-us-gov", rolePartition("arn:aws-us-gov:iam::"+testAccount+":role/break-glass/proj-break-glass"))
		assert.Empty(t, rolePartition("arn:aws:iam::"+testAccount+":role/ops/proj-x"))
	})
}

func Test_checkTrigger(t *testing.T) {
	t.Parallel()

	t.Run("閉じた一覧の契機と根拠を受け、採用の試験は dev だけで受ける", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, checkTrigger(triggerSCPDenied, "event e-1", "prd"))
		require.NoError(t, checkTrigger(triggerCIUnreachable, "OIDC の provider を消した", "stg"))
		require.NoError(t, checkTrigger(triggerAdoptionTest, "使い捨ての Topic を作った", "dev"))
		require.NoError(t, checkTrigger(triggerSCPDenied, strings.Repeat("a", maxBasisBytes), "stg"), "上限ちょうどの長さの根拠")
	})

	for name, c := range map[string][3]string{
		"dev でない env の採用の試験": {triggerAdoptionTest, "根拠", "stg"},
		"知らない契機":             {"manual", "根拠", "dev"},
		"空の契機":               {"", "根拠", "dev"},
		"空白だけの根拠":            {triggerSCPDenied, " 　", "stg"},
		"制御文字を含む根拠":          {triggerSCPDenied, "a\x1b[2Jb", "stg"},
		"長すぎる根拠":             {triggerSCPDenied, strings.Repeat("a", maxBasisBytes+1), "stg"},
		"UTF-8 でない根拠":        {triggerSCPDenied, "\xff", "stg"},
	} {
		t.Run(name+"なら errTrigger", func(t *testing.T) {
			t.Parallel()

			require.ErrorIs(t, checkTrigger(c[0], c[1], c[2]), errTrigger)
		})
	}
}

func Test_openSession(t *testing.T) {
	t.Parallel()

	t.Run("手元の経路は資格情報のファイルを読み、STS も環境変数も使わない", func(t *testing.T) {
		t.Parallel()

		w := newWorldIn(t, "dev")
		cred := w.writeCredentials(t, "cred.json", "AK-L")
		s, err := openSession(context.Background(), w.localDeps(t, ""), w.dir, w.localCommon(cred))
		require.NoError(t, err)
		assert.Equal(t, "AK-L", s.AccessKeyID)
		assert.Empty(t, w.sts.calls)
	})

	t.Run("CI の経路は OIDC の token で role を引き受ける", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		s, err := openSession(context.Background(), w.deps(), w.dir, w.common(w.role("plan")))
		require.NoError(t, err)
		assert.Equal(t, "AK-proj-stg-ci-ops-plan", s.AccessKeyID)
		assert.Len(t, w.sts.calls, 1)
	})
}

func Test_localSession(t *testing.T) {
	t.Parallel()

	t.Run("break-glass の role の実行 ID の session を、読んだ時刻を開始として組む", func(t *testing.T) {
		t.Parallel()

		w := newWorldIn(t, "dev")
		cred := w.writeCredentials(t, "cred.json", "AK-L")
		s, err := localSession(context.Background(), w.localDeps(t, ""), w.dir, w.localCommon(cred))
		require.NoError(t, err)
		assert.Equal(t, localARN, s.ARN)
		assert.Equal(t, localRole, s.RoleARN)
		assert.Equal(t, testAccount, s.Account)
		assert.Equal(t, "aws", s.Partition)
		assert.Equal(t, testExecution, s.Name)
		assert.Equal(t, localAssumedID, s.AssumedRoleID)
		assert.Equal(t, testNow, s.Started)
		assert.Equal(t, testNow.Add(time.Hour), s.Expires)
		assert.Equal(t, "secret-AK-L", s.creds.SecretAccessKey)
		assert.Equal(t, "token-AK-L", s.creds.SessionToken)
	})

	for name, c := range map[string]struct {
		arn, assumedID string
	}{
		"path の違う role（別の名前）の session": {"arn:aws:sts::" + testAccount + ":assumed-role/proj-stg-ci-ops-apply/" + testExecution, localAssumedID},
		"別のアカウントの session":             {"arn:aws:sts::111111111111:assumed-role/proj-break-glass/" + testExecution, localAssumedID},
		"別の partition の session":       {"arn:aws-cn:sts::" + testAccount + ":assumed-role/proj-break-glass/" + testExecution, localAssumedID},
		"session の名前が実行 ID でない":        {"arn:aws:sts::" + testAccount + ":assumed-role/proj-break-glass/owner", localAssumedID},
		"AssumedRoleId の session が違う":  {localARN, "AROAPROJBREAKGLASS:owner"},
		"IAM user の ARN":               {"arn:aws:iam::" + testAccount + ":user/break-glass/break-glass-1", localAssumedID},
	} {
		t.Run(name+"なら errPrincipal", func(t *testing.T) {
			t.Parallel()

			w := newWorldIn(t, "dev")
			w.write(t, "cred.json", credentialJSON("AK-L", c.arn, c.assumedID, testNow.Add(time.Hour)))
			_, err := localSession(context.Background(), w.localDeps(t, ""), w.dir, w.localCommon("cred.json"))
			require.ErrorIs(t, err, errPrincipal)
		})
	}

	t.Run("STS が答えた主体がファイルの主体と違えば errPrincipal", func(t *testing.T) {
		t.Parallel()

		w := newWorldIn(t, "dev")
		w.sts.caller = &sts.GetCallerIdentityOutput{Arn: aws.String("arn:aws:sts::" + testAccount + ":assumed-role/other/" + testExecution), Account: aws.String(testAccount), UserId: aws.String(localAssumedID)}
		cred := w.writeCredentials(t, "cred.json", "AK-L")
		_, err := localSession(context.Background(), w.localDeps(t, ""), w.dir, w.localCommon(cred))
		require.ErrorIs(t, err, errPrincipal)
		assert.Equal(t, []string{"AK-L"}, w.sts.identities)
	})

	for name, body := range map[string]string{
		"失効した資格情報":         credentialJSON("AK-L", localARN, localAssumedID, testNow),
		"JSON でない":         "not json",
		"資格情報の欄が無い":        `{"AssumedRoleUser":{"AssumedRoleId":"` + localAssumedID + `","Arn":"` + localARN + `"}}`,
		"主体の欄が無い":          `{"Credentials":{"AccessKeyId":"a","SecretAccessKey":"b","SessionToken":"c","Expiration":"2026-12-15T01:00:00Z"}}`,
		"session token が空": `{"Credentials":{"AccessKeyId":"a","SecretAccessKey":"b","SessionToken":"","Expiration":"2026-12-15T01:00:00Z"},"AssumedRoleUser":{"AssumedRoleId":"` + localAssumedID + `","Arn":"` + localARN + `"}}`,
		"失効の時刻を読めない":       `{"Credentials":{"AccessKeyId":"a","SecretAccessKey":"b","SessionToken":"c","Expiration":"tomorrow"},"AssumedRoleUser":{"AssumedRoleId":"` + localAssumedID + `","Arn":"` + localARN + `"}}`,
	} {
		t.Run(name+"なら errLocalCredential", func(t *testing.T) {
			t.Parallel()

			w := newWorldIn(t, "dev")
			w.write(t, "cred.json", body)
			_, err := localSession(context.Background(), w.localDeps(t, ""), w.dir, w.localCommon("cred.json"))
			require.ErrorIs(t, err, errLocalCredential)
		})
	}
}

func Test_checkCallerIdentity(t *testing.T) {
	t.Parallel()

	s := session{ARN: localARN, Account: testAccount, AssumedRoleID: localAssumedID}
	answer := func(arn, account, userID string) *fakeSTS {
		return &fakeSTS{caller: &sts.GetCallerIdentityOutput{Arn: aws.String(arn), Account: aws.String(account), UserId: aws.String(userID)}}
	}

	t.Run("STS が答えた主体がファイルの主体と同じなら通る", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, checkCallerIdentity(context.Background(), answer(localARN, testAccount, localAssumedID), s))
	})

	for name, f := range map[string]*fakeSTS{
		"Arn が違う":     answer("arn:aws:sts::"+testAccount+":assumed-role/proj-stg-ci-ops-apply/"+testExecution, testAccount, localAssumedID),
		"Account が違う": answer(localARN, "111111111111", localAssumedID),
		"UserId が違う":  answer(localARN, testAccount, "AROAOTHER:"+testExecution),
		"欄が無い":        {caller: &sts.GetCallerIdentityOutput{}},
	} {
		t.Run(name+"なら errPrincipal", func(t *testing.T) {
			t.Parallel()

			require.ErrorIs(t, checkCallerIdentity(context.Background(), f, s), errPrincipal)
		})
	}

	t.Run("呼べないか口が無ければ errAssume", func(t *testing.T) {
		t.Parallel()

		require.ErrorIs(t, checkCallerIdentity(context.Background(), &fakeSTS{callerErr: apiErr{code: "ExpiredToken", status: 403}}, s), errAssume)
		require.ErrorIs(t, checkCallerIdentity(context.Background(), nil, s), errAssume)
	})
}

func Test_readCredentialFile(t *testing.T) {
	t.Parallel()

	t.Run("自分の 0600 の通常のファイルを読む", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "cred.json")
		require.NoError(t, os.WriteFile(path, []byte("{}"), 0o600))
		b, err := readCredentialFile(path, os.Getuid())
		require.NoError(t, err)
		assert.Equal(t, []byte("{}"), b)
	})

	t.Run("上限ちょうどの大きさのファイルを読む", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "cred.json")
		require.NoError(t, os.WriteFile(path, bytes.Repeat([]byte(" "), maxCredentialFile), 0o600))
		b, err := readCredentialFile(path, os.Getuid())
		require.NoError(t, err)
		assert.Len(t, b, maxCredentialFile)
	})

	for name, mode := range map[string]os.FileMode{"group が読める": 0o640, "other が読める": 0o604, "group が書ける": 0o620} {
		t.Run(name+"ファイルは errLocalCredential", func(t *testing.T) {
			t.Parallel()

			path := filepath.Join(t.TempDir(), "cred.json")
			require.NoError(t, os.WriteFile(path, []byte("{}"), 0o600))
			require.NoError(t, os.Chmod(path, mode))
			_, err := readCredentialFile(path, os.Getuid())
			require.ErrorIs(t, err, errLocalCredential)
		})
	}

	t.Run("所有者が自分でないファイルは errLocalCredential", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "cred.json")
		require.NoError(t, os.WriteFile(path, []byte("{}"), 0o600))
		_, err := readCredentialFile(path, os.Getuid()+1)
		require.ErrorIs(t, err, errLocalCredential)
	})

	t.Run("FIFO は待たずに errLocalCredential", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "cred.fifo")
		require.NoError(t, syscall.Mkfifo(path, 0o600))
		done := make(chan error, 1)
		go func() {
			_, err := readCredentialFile(path, os.Getuid())
			done <- err
		}()
		select {
		case err := <-done:
			require.ErrorIs(t, err, errLocalCredential)
		case <-time.After(5 * time.Second):
			t.Fatal("FIFO を開いて止まりました")
		}
	})

	t.Run("最終の要素の symlink・directory・無いファイル・大きすぎるファイルは errLocalCredential", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		target := filepath.Join(dir, "cred.json")
		require.NoError(t, os.WriteFile(target, []byte("{}"), 0o600))
		link := filepath.Join(dir, "link.json")
		require.NoError(t, os.Symlink(target, link))
		big := filepath.Join(dir, "big.json")
		require.NoError(t, os.WriteFile(big, bytes.Repeat([]byte(" "), maxCredentialFile+1), 0o600))
		for _, p := range []string{link, dir, filepath.Join(dir, "missing.json"), big} {
			_, err := readCredentialFile(p, os.Getuid())
			require.ErrorIs(t, err, errLocalCredential, p)
		}
	})
}

func Test_checkLocalPrincipal(t *testing.T) {
	t.Parallel()

	t.Run("break-glass の role の実行 ID の session の ARN の部分を返す", func(t *testing.T) {
		t.Parallel()

		got, err := checkLocalPrincipal(localARN, localAssumedID, localRole, testExecution)
		require.NoError(t, err)
		assert.Equal(t, []string{localARN, "aws", testAccount, "proj-break-glass", testExecution}, got)
	})

	t.Run("名指した role が break-glass の role の形でなければ errPrincipal", func(t *testing.T) {
		t.Parallel()

		_, err := checkLocalPrincipal(localARN, localAssumedID, "arn:aws:iam::"+testAccount+":role/proj-break-glass", testExecution)
		require.ErrorIs(t, err, errPrincipal)
	})
}

func Test_localSessionARN(t *testing.T) {
	t.Parallel()

	t.Run("manifest の break-glass の role の実行 ID の session の ARN を組み、role がアカウントと合わなければ空", func(t *testing.T) {
		t.Parallel()

		m := manifest{ExecutionID: testExecution, Account: testAccount, Partition: "aws", ExpectedRole: localRole}
		assert.Equal(t, localARN, localSessionARN(m))
		m.Account = "111111111111"
		assert.Empty(t, localSessionARN(m))
		m.Account, m.ExpectedRole = testAccount, applyRole
		assert.Empty(t, localSessionARN(m))
	})
}

func Test_freshCredential(t *testing.T) {
	t.Parallel()

	m := manifest{PlanSession: planSessionRecord{AccessKeyID: "AK-PLAN"}}
	hist := []attemptLog{{Start: attemptStartRecord{Attempt: 1, AccessKeyID: "AK-A1"}}, {Start: attemptStartRecord{Attempt: 2, AccessKeyID: "AK-A2"}}}

	t.Run("plan と前のどの試行とも違う access key を受ける", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, freshCredential(session{AccessKeyID: "AK-A3"}, m, hist))
	})

	for _, key := range []string{"AK-PLAN", "AK-A1", "AK-A2"} {
		t.Run(key+" と同じ access key は errLocalCredential", func(t *testing.T) {
			t.Parallel()

			require.ErrorIs(t, freshCredential(session{AccessKeyID: key}, m, hist), errLocalCredential)
		})
	}
}

func Test_requireTerminal(t *testing.T) {
	t.Parallel()

	t.Run("端末なら通し、端末でないか判定の口が無ければ errNotTerminal", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, requireTerminal(deps{isTerminal: func() bool { return true }}))
		require.ErrorIs(t, requireTerminal(deps{isTerminal: func() bool { return false }}), errNotTerminal)
		require.ErrorIs(t, requireTerminal(deps{}), errNotTerminal)
	})
}

func Test_newConsole(t *testing.T) {
	t.Parallel()

	t.Run("標準入力の口が無ければ、空の入力として読む", func(t *testing.T) {
		t.Parallel()

		_, err := newConsole(deps{}).ask("? ")
		require.ErrorIs(t, err, errConfirm)
	})

	t.Run("促しを標準エラーの口に出す", func(t *testing.T) {
		t.Parallel()

		var errOut bytes.Buffer
		_, err := newConsole(deps{stdin: strings.NewReader("a\n"), stderr: &errOut}).ask("? ")
		require.NoError(t, err)
		assert.Equal(t, "? ", errOut.String())
	})
}

func Test_console_ask(t *testing.T) {
	t.Parallel()

	t.Run("prompt を出し、1行を前後の空白を落として読み、改行の無い最後の行も読む", func(t *testing.T) {
		t.Parallel()

		var out bytes.Buffer
		c := newConsole(deps{stdin: strings.NewReader("  a \nb"), stderr: &out})
		got, err := c.ask("1? ")
		require.NoError(t, err)
		assert.Equal(t, "a", got)
		got, err = c.ask("2? ")
		require.NoError(t, err)
		assert.Equal(t, "b", got)
		assert.Equal(t, "1? 2? ", out.String())
		_, err = c.ask("3? ")
		require.ErrorIs(t, err, errConfirm, "入力が尽きた")
	})
}

func Test_console_confirm(t *testing.T) {
	t.Parallel()

	digest := strings.Repeat("ab", 32)

	t.Run("digest の先頭と project の名前が合えば通す", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, newConsole(deps{stdin: strings.NewReader(typed(digest))}).confirm(digest, testProject))
	})

	for name, input := range map[string]string{
		"digest の先頭が違う":  "abababababac\nproj\n",
		"digest の全体を打った": digest + "\nproj\n",
		"project の名前が違う": "abababababab\nother\n",
		"project の名前が無い": "abababababab\n",
		"何も打たない":         "",
	} {
		t.Run(name+"なら errConfirm", func(t *testing.T) {
			t.Parallel()

			require.ErrorIs(t, newConsole(deps{stdin: strings.NewReader(input)}).confirm(digest, testProject), errConfirm)
		})
	}
}

func Test_console_confirmApply(t *testing.T) {
	t.Parallel()

	digest := strings.Repeat("cd", 32)
	m := manifest{
		Env: "dev", Region: testRegion, ExecutionID: testExecution, Local: &localBasis{Trigger: triggerAdoptionTest, Basis: "使い捨ての Topic"},
		Lines: []manifestLine{{N: 1, Action: actionApprove, Argv: []string{"sns", "delete-topic", "--topic-arn", testTopic}, PublicSummary: "診断: service=sns; operation=DeleteTopic"}},
	}

	t.Run("契機・根拠・manifest の要約を出してから打ち込みを求める", func(t *testing.T) {
		t.Parallel()

		var out bytes.Buffer
		require.NoError(t, newConsole(deps{stdin: strings.NewReader(typed(digest)), stderr: &out}).confirmApply(m, digest, "v1", testProject))
		assert.Equal(t, "手元の経路の apply（ADR-0606 決定19）\n契機: adoption-test\n根拠: 使い捨ての Topic\nenv=dev region="+testRegion+
			" execution_id="+testExecution+"\nmanifest_digest="+digest+"\nmanifest_version_id=v1\n行: 1 件\n"+
			"診断: service=sns; operation=DeleteTopic\n"+
			`行 1（approve）: ["sns","delete-topic","--topic-arn","`+testTopic+`"]`+"\n"+
			"digest の先頭 12 文字を入力してください: project の名前を入力してください: ", out.String())
	})

	t.Run("CI の経路の manifest なら打ち込みを求めずに errMismatch", func(t *testing.T) {
		t.Parallel()

		ci := m
		ci.Local = nil
		var out bytes.Buffer
		require.ErrorIs(t, newConsole(deps{stdin: strings.NewReader(typed(digest)), stderr: &out}).confirmApply(ci, digest, "v1", testProject), errMismatch)
		assert.Empty(t, out.String())
	})
}

func Test_console_confirmLine(t *testing.T) {
	t.Parallel()

	l := manifestLine{N: 2, Action: actionApprove, Argv: []string{"sns", "delete-topic", "--topic-arn", testTopic}, PublicSummary: "診断: service=sns; operation=DeleteTopic"}
	ld, err := lineDigest(l)
	require.NoError(t, err)

	t.Run("行の番号・公開の要約・対象の ARN を含む argv・行の digest を出し、行の digest の先頭の打ち込みを求めて digest を返す", func(t *testing.T) {
		t.Parallel()

		var out bytes.Buffer
		got, err := newConsole(deps{stdin: strings.NewReader(typed(ld)), stderr: &out}).confirmLine(l, testProject)
		require.NoError(t, err)
		assert.Equal(t, ld, got)
		assert.True(t, strings.HasPrefix(out.String(), "行 2 は approve の行です: 診断: service=sns; operation=DeleteTopic\n"+
			`行 2（approve）: ["sns","delete-topic","--topic-arn","`+testTopic+`"]`+"\nline_digest="+ld+"\n"), out.String())
	})

	t.Run("manifest の digest を打っても errConfirm", func(t *testing.T) {
		t.Parallel()

		_, err := newConsole(deps{stdin: strings.NewReader(typed(strings.Repeat("0", 64)))}).confirmLine(l, testProject)
		require.ErrorIs(t, err, errConfirm)
	})

	t.Run("公開の文法に合わない要約は伏せて出す", func(t *testing.T) {
		t.Parallel()

		bad := l
		bad.PublicSummary = "arn:aws:sns:" + testRegion + ":" + testAccount + ":t"
		bd, err := lineDigest(bad)
		require.NoError(t, err)
		var out bytes.Buffer
		_, err = newConsole(deps{stdin: strings.NewReader(typed(bd)), stderr: &out}).confirmLine(bad, testProject)
		require.NoError(t, err)
		assert.Contains(t, out.String(), "（伏せた要約）")
		assert.NotContains(t, out.String(), "approve の行です: arn:", "伏せた要約の字面を出さない")
	})
}

func Test_localHooks(t *testing.T) {
	t.Parallel()

	l := manifestLine{N: 2, Action: actionApprove, PublicSummary: "診断: service=sns; operation=DeleteTopic"}
	ld, err := lineDigest(l)
	require.NoError(t, err)
	m := manifest{Env: "stg", ExecutionID: testExecution}

	t.Run("打ち込みが合えば、行の digest・manifest の digest と版 ID・主体・時刻の再確認を置く", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		lg := ledger{api: w.ledger, bucket: testBucket}
		h := localHooks(w.deps(), newConsole(deps{stdin: strings.NewReader(typed(ld))}), applyFlags{commonFlags: commonFlags{Project: testProject}, Digest: "d1", VersionID: "v1", StopAfter: 2}, applyContext{lg: lg, m: m, s: session{ARN: localARN}})
		assert.Equal(t, 2, h.stopAfter)
		require.NoError(t, h.confirm(context.Background(), l, 3))
		var got lineConfirmRecord
		require.NoError(t, strictJSON(w.ledger.body(t, "stg/e-1/attempt-3/line-2/confirm.json"), &got))
		assert.Equal(t, lineConfirmRecord{Attempt: 3, Line: 2, LineDigest: ld, ManifestDigest: "d1", VersionID: "v1", SessionARN: localARN, Confirmed: "2026-12-15T00:00:00Z"}, got)
	})

	t.Run("runApply で行 2 の再確認を置けなければ、行 2 の意図も結果も置かず送らずに errRecord", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		digest, version := w.localPlan(t, w.writeCredentials(t, "plan.json", "AK-PLAN"), triggerSCPDenied)
		ld2, err := lineDigest(w.manifest2(t, w.localManifestKey()).Lines[1])
		require.NoError(t, err)
		w.ledger.failPut = func(key string) error {
			if strings.HasSuffix(key, "line-2/confirm.json") {
				return apiErr{code: "InternalError", status: 500}
			}

			return nil
		}
		f := w.localApplyFlags(w.writeCredentials(t, "apply.json", "AK-A1"), digest, version)
		err = runApply(context.Background(), f, w.dir, &bytes.Buffer{}, w.localDeps(t, typed(digest)+typed(ld2)))
		require.ErrorIs(t, err, errRecord)
		assert.Len(t, w.kms.sends, 1, "行 1 は送る")
		assert.Empty(t, w.sns.sends, "行 2 は送らない")
		keys := w.ledger.keys()
		assert.Contains(t, keys, "stg/e-1/attempt-1/line-1/result.json")
		assert.NotContains(t, keys, "stg/e-1/attempt-1/line-2/intent.json")
		assert.NotContains(t, keys, "stg/e-1/attempt-1/line-2/result.json")
	})

	t.Run("打ち込みが合わなければ、何も置かずに errConfirm", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		lg := ledger{api: w.ledger, bucket: testBucket}
		h := localHooks(w.deps(), newConsole(deps{stdin: strings.NewReader("000000000000\nproj\n")}), applyFlags{commonFlags: commonFlags{Project: testProject}, Digest: "d1", VersionID: "v1", StopAfter: 0}, applyContext{lg: lg, m: m, s: session{ARN: localARN}})
		require.ErrorIs(t, h.confirm(context.Background(), l, 1), errConfirm)
		assert.Empty(t, w.ledger.keys())
	})
}

func Test_console_printArgv(t *testing.T) {
	t.Parallel()

	t.Run("行の番号と action と、要素の境界を保つ argv を1行で出す", func(t *testing.T) {
		t.Parallel()

		var out bytes.Buffer
		l := manifestLine{N: 3, Action: actionAllow, Argv: []string{"kms", "delete-alias", "--alias-name", "alias/a b"}}
		require.NoError(t, newConsole(deps{stderr: &out}).printArgv(l))
		assert.Equal(t, `行 3（allow）: ["kms","delete-alias","--alias-name","alias/a b"]`+"\n", out.String())
	})
}
