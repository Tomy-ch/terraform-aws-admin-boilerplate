package main

import (
	"maps"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	retireCaller     = "arn:aws:sts::111111111111:assumed-role/tabp-break-glass/s"
	retireAlias      = "alias/tabp-dev-ops-notification-us-east-1"
	retireGetGroup   = "scheduler get-schedule-group --name tabp-dev-ops-us-east-1"
	retireDescribe   = "kms describe-key --key-id " + retireAlias
	retireGetTopic   = "sns get-topic-attributes --topic-arn " + opsUSTopicARN
	retireGetHome    = "sns get-topic-attributes --topic-arn " + opsTopicARN
	retireDelTopic   = "sns delete-topic --topic-arn " + opsUSTopicARN
	retireSchedule   = "kms schedule-key-deletion --key-id k1 --pending-window-in-days 30"
	retireDelAlias   = "kms delete-alias --alias-name " + retireAlias
	retireNotFoundKM = "An error occurred (NotFoundException) when calling the DescribeKey operation"
)

// retireFiles は、dev の root が us-east-1 の Topic を置かない形。
func retireFiles() map[string]string {
	files := opsFiles()
	files[opsEnvPath] = opsEnvMainTF("false")
	files[path.Join(testUsecase, opsEnvRoots, "dev", "providers.tf")] = "provider \"aws\" {\n  region = \"" + testRegion + "\"\n}\n"

	return files
}

// withProfile は、世界の応答の key に、profile ごとの client が付ける --profile を足す。
func retireWithProfile(f *fakeAWS, profile string) *fakeAWS {
	m := make(map[string]awsResult, len(f.responses))
	for k, v := range f.responses {
		m[k+" --profile "+profile] = v
	}

	f.responses = m

	return f
}

const retireKeyARN = "arn:aws:kms:us-east-1:111111111111:key/k1"

func retireKeyJSON(state, manager string) awsResult {
	return ok(`{"KeyMetadata":{"KeyId":"k1","Arn":"` + retireKeyARN + `","KeyState":"` + state + `","KeyManager":"` + manager + `"}}`)
}

func retireTopicJSON(key string) awsResult {
	return ok(`{"Attributes":{"TopicArn":"` + opsUSTopicARN + `","KmsMasterKeyId":"` + key + `"}}`)
}

// retireWorld は、CI の apply が済み（schedule group が無く、Chatbot は provider の region の Topic だけを購読する）、
// us-east-1 の Topic と alias と有効な鍵が残る、break-glass の role のセッションの世界。over で応答を差し替える。
func retireWorld(t *testing.T, over map[string]awsResult) *fakeAWS {
	t.Helper()

	cfg := testChatConfig()
	cfg.SnsTopicArns = []string{opsTopicARN}

	m := map[string]awsResult{
		retireGetHome:   topicAttributes(opsTopicARN),
		retireGetGroup:  fail(t, "An error occurred (ResourceNotFoundException) when calling the GetScheduleGroup operation"),
		describeChats:   chatsJSON(cfg),
		retireGetTopic:  retireTopicJSON(retireKeyARN),
		describeOrg:     ok(`{"Organization":{"Id":"` + auditOrgID + `","MasterAccountId":"` + auditAdmin + `"}}`),
		accountIDsParam: accountIDsOf(t, `{"dev":"111111111111","stg":"222222222222"}`),
		retireDescribe:  retireKeyJSON("Enabled", "CUSTOMER"),
		retireDelTopic:  ok("{}"),
		retireSchedule:  ok(`{"KeyId":"k1"}`),
		retireDelAlias:  ok(""),
	}
	maps.Copy(m, callerResult("111111111111", retireCaller))
	maps.Copy(m, over)

	return newFakeAWS(t, m)
}

func retireClient(f *fakeAWS) *client {
	return testClient(f, "sns delete-topic", "kms schedule-key-deletion", "kms delete-alias")
}

func retireOptions(apply bool) options {
	o := opsOptions(retireFiles())
	o.apply = apply

	return o
}

func Test_retireOpsUsEast1(t *testing.T) {
	t.Parallel()

	t.Run("-apply が無ければ、対象を読んで出し、書かない", func(t *testing.T) {
		t.Parallel()

		f := retireWorld(t, nil)
		term, out := tty("")
		require.NoError(t, retireOpsUsEast1(retireOptions(false), retireClient(f), term))
		assert.Empty(t, f.writes())
		assert.Contains(t, out.String(), "  Topic tabp-dev-ops-notification-us-east-1: 在る\n")
		assert.Contains(t, out.String(), "  alias "+retireAlias+": 在る\n")
		assert.Contains(t, out.String(), "  鍵（Topic の暗号化の鍵）: 状態 Enabled\n")
		assert.Contains(t, out.String(), "書きません")
	})

	t.Run("-apply なら、確認の後に鍵の削除の予約・Topic・alias の順に書き、どれも us-east-1 に送る", func(t *testing.T) {
		t.Parallel()

		f := retireWorld(t, nil)
		term, out := tty("tabp\n")
		require.NoError(t, retireOpsUsEast1(retireOptions(true), retireClient(f), term))
		assert.Equal(t, []string{retireSchedule, retireDelTopic, retireDelAlias}, f.writes())
		assert.Contains(t, out.String(), "✅ env dev の us-east-1 の Topic・alias・鍵の削除の予約を済ませました")

		for _, c := range f.calls {
			if op(c) == "sns delete-topic" || op(c) == "kms schedule-key-deletion" || op(c) == "kms delete-alias" {
				assert.Equal(t, "us-east-1", lastRegion(c))
			}
		}
	})

	t.Run("alias が無ければ、Topic の暗号化の鍵を引いて予約し、alias を消さない", func(t *testing.T) {
		t.Parallel()

		f := retireWorld(t, map[string]awsResult{
			retireDescribe: fail(t, retireNotFoundKM),
			"kms describe-key --key-id " + retireKeyARN: retireKeyJSON("Enabled", "CUSTOMER"),
		})
		term, _ := tty("tabp\n")
		require.NoError(t, retireOpsUsEast1(retireOptions(true), retireClient(f), term))
		assert.Equal(t, []string{retireSchedule, retireDelTopic}, f.writes())
	})

	t.Run("alias が Topic の暗号化の鍵と別の鍵を指せば errPrecondition で書かない", func(t *testing.T) {
		t.Parallel()

		f := retireWorld(t, map[string]awsResult{retireGetTopic: retireTopicJSON("arn:aws:kms:us-east-1:111111111111:key/other")})
		term, _ := tty("tabp\n")
		require.ErrorIs(t, retireOpsUsEast1(retireOptions(true), retireClient(f), term), errPrecondition)
		assert.Empty(t, f.writes())
	})

	t.Run("Topic の応答に鍵の ARN が無ければ errAWSResponse で書かない", func(t *testing.T) {
		t.Parallel()

		f := retireWorld(t, map[string]awsResult{retireGetTopic: topicAttributes(opsUSTopicARN)})
		term, _ := tty("tabp\n")
		require.ErrorIs(t, retireOpsUsEast1(retireOptions(true), retireClient(f), term), errAWSResponse)
		assert.Empty(t, f.writes())
	})

	t.Run("資格情報のアカウントが組織の env のアカウントでなければ errPrecondition で書かない", func(t *testing.T) {
		t.Parallel()

		for name, ids := range map[string]string{
			"別の env のアカウント": `{"dev":"222222222222","stg":"111111111111"}`,
			"env が一覧に無い":    `{"stg":"111111111111"}`,
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()

				f := retireWorld(t, map[string]awsResult{accountIDsParam: accountIDsOf(t, ids)})
				term, _ := tty("tabp\n")
				require.ErrorIs(t, retireOpsUsEast1(retireOptions(true), retireClient(f), term), errPrecondition)
				assert.Empty(t, f.writes())
			})
		}
	})

	t.Run("Chatbot の構成の SnsTopicArns が無ければ errAWSResponse で書かない", func(t *testing.T) {
		t.Parallel()

		cfg := testChatConfig()
		cfg.SnsTopicArns = nil
		f := retireWorld(t, map[string]awsResult{describeChats: chatsJSON(cfg)})
		term, _ := tty("tabp\n")
		require.ErrorIs(t, retireOpsUsEast1(retireOptions(true), retireClient(f), term), errAWSResponse)
		assert.Empty(t, f.writes())
	})

	t.Run("鍵が削除の待ちなら予約を書かず、残りだけを消す", func(t *testing.T) {
		t.Parallel()

		f := retireWorld(t, map[string]awsResult{
			retireGetTopic: fail(t, "An error occurred (NotFound) when calling the GetTopicAttributes operation"),
			retireDescribe: retireKeyJSON("PendingDeletion", "CUSTOMER"),
		})
		term, _ := tty("tabp\n")
		require.NoError(t, retireOpsUsEast1(retireOptions(true), retireClient(f), term))
		assert.Equal(t, []string{retireDelAlias}, f.writes())
	})

	t.Run("Topic も alias も無ければ、確認を求めずに書かない", func(t *testing.T) {
		t.Parallel()

		f := retireWorld(t, map[string]awsResult{
			retireGetTopic: fail(t, "An error occurred (NotFound) when calling the GetTopicAttributes operation"),
			retireDescribe: fail(t, retireNotFoundKM),
		})
		term, out := tty("")
		require.NoError(t, retireOpsUsEast1(retireOptions(true), retireClient(f), term))
		assert.Empty(t, f.writes())
		assert.Contains(t, out.String(), "✅ Topic と alias はありません")
	})

	t.Run("確認の入力が project の名前でなければ errNotConfirmed で書かない", func(t *testing.T) {
		t.Parallel()

		f := retireWorld(t, nil)
		term, _ := tty("other\n")
		require.ErrorIs(t, retireOpsUsEast1(retireOptions(true), retireClient(f), term), errNotConfirmed)
		assert.Empty(t, f.writes())
	})

	t.Run("env の root が us-east-1 の Topic を置くなら、aws を起動せずに errPrecondition", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, nil)
		o := opsOptions(opsFiles())
		o.apply = true
		term, _ := tty("")
		require.ErrorIs(t, retireOpsUsEast1(o, retireClient(f), term), errPrecondition)
		assert.Empty(t, f.calls)
	})

	t.Run("資格情報が break-glass の role でなければ errPrecondition で書かない", func(t *testing.T) {
		t.Parallel()

		for name, arn := range map[string]string{
			"別の role":              roleCaller,
			"別のアカウントの break-glass": "arn:aws:sts::222222222222:assumed-role/tabp-break-glass/s",
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()

				f := retireWorld(t, nil)
				f.responses["sts get-caller-identity"] = ok(`{"Account":"111111111111","Arn":"` + arn + `"}`)
				term, _ := tty("tabp\n")
				err := retireOpsUsEast1(retireOptions(true), retireClient(f), term)
				require.Error(t, err)
				assert.Empty(t, f.writes())
			})
		}
	})

	for name, over := range map[string]func(t *testing.T) map[string]awsResult{
		"provider の region の Topic が無ければ（別のアカウント）": func(t *testing.T) map[string]awsResult {
			return map[string]awsResult{retireGetHome: fail(t, "An error occurred (NotFound) when calling the GetTopicAttributes operation")}
		},
		"us-east-1 の schedule group が在れば（CI の apply が先）": func(*testing.T) map[string]awsResult {
			return map[string]awsResult{retireGetGroup: ok(`{"Name":"tabp-dev-ops-us-east-1"}`)}
		},
		"Chatbot が us-east-1 の Topic を購読していれば": func(*testing.T) map[string]awsResult {
			return map[string]awsResult{describeChats: chatsJSON(testChatConfig())}
		},
	} {
		t.Run(name+" errPrecondition で書かない", func(t *testing.T) {
			t.Parallel()

			f := retireWorld(t, over(t))
			term, _ := tty("tabp\n")
			require.ErrorIs(t, retireOpsUsEast1(retireOptions(true), retireClient(f), term), errPrecondition)
			assert.Empty(t, f.writes())
		})
	}

	t.Run("alias の参照先が customer managed でなければ errAWSResponse で書かない", func(t *testing.T) {
		t.Parallel()

		f := retireWorld(t, map[string]awsResult{retireDescribe: retireKeyJSON("Enabled", "AWS")})
		term, _ := tty("tabp\n")
		require.ErrorIs(t, retireOpsUsEast1(retireOptions(true), retireClient(f), term), errAWSResponse)
		assert.Empty(t, f.writes())
	})

	t.Run("鍵を読む aws が NotFound 以外で落ちれば失敗して書かない", func(t *testing.T) {
		t.Parallel()

		f := retireWorld(t, map[string]awsResult{retireDescribe: fail(t, "An error occurred (AccessDeniedException)")})
		term, _ := tty("tabp\n")
		require.ErrorIs(t, retireOpsUsEast1(retireOptions(true), retireClient(f), term), errAWSFailed)
		assert.Empty(t, f.writes())
	})

	t.Run("鍵の予約が落ちれば、Topic と alias に進まない", func(t *testing.T) {
		t.Parallel()

		f := retireWorld(t, map[string]awsResult{retireSchedule: fail(t, "An error occurred (AccessDeniedException)")})
		term, _ := tty("tabp\n")
		require.ErrorIs(t, retireOpsUsEast1(retireOptions(true), retireClient(f), term), errAWSFailed)
		assert.Equal(t, []string{retireSchedule}, f.writes())
	})

	// alias が無い状態で鍵の予約が落ちても、Topic が残るので、やり直しが Topic から鍵を引いて予約する。
	t.Run("alias の無い状態で鍵の予約が落ちれば、やり直しで予約してから Topic を消す", func(t *testing.T) {
		t.Parallel()

		over := map[string]awsResult{
			retireDescribe: fail(t, retireNotFoundKM),
			"kms describe-key --key-id " + retireKeyARN: retireKeyJSON("Enabled", "CUSTOMER"),
			retireSchedule: fail(t, "An error occurred (AccessDeniedException)"),
		}
		first := retireWorld(t, over)
		term, _ := tty("tabp\n")
		require.ErrorIs(t, retireOpsUsEast1(retireOptions(true), retireClient(first), term), errAWSFailed)
		assert.Equal(t, []string{retireSchedule}, first.writes())

		over[retireSchedule] = ok(`{"KeyId":"k1"}`)
		again := retireWorld(t, over)
		term, _ = tty("tabp\n")
		require.NoError(t, retireOpsUsEast1(retireOptions(true), retireClient(again), term))
		assert.Equal(t, []string{retireSchedule, retireDelTopic}, again.writes())
	})

	t.Run("Topic を消す書き込みが落ちれば alias に進まず、やり直しは予約を繰り返さない", func(t *testing.T) {
		t.Parallel()

		f := retireWorld(t, map[string]awsResult{retireDelTopic: fail(t, "An error occurred (AuthorizationError)")})
		term, _ := tty("tabp\n")
		require.ErrorIs(t, retireOpsUsEast1(retireOptions(true), retireClient(f), term), errAWSFailed)
		assert.Equal(t, []string{retireSchedule, retireDelTopic}, f.writes())

		again := retireWorld(t, map[string]awsResult{retireDescribe: retireKeyJSON("PendingDeletion", "CUSTOMER")})
		term, _ = tty("tabp\n")
		require.NoError(t, retireOpsUsEast1(retireOptions(true), retireClient(again), term))
		assert.Equal(t, []string{retireDelTopic, retireDelAlias}, again.writes())
	})
}

func Test_retireOpsUsEast1_deletedKey(t *testing.T) {
	t.Parallel()

	// 予約の後の待ちを過ぎて鍵が消えていても、残った Topic を消せる。
	f := retireWorld(t, map[string]awsResult{
		retireDescribe: fail(t, retireNotFoundKM),
		"kms describe-key --key-id " + retireKeyARN: fail(t, retireNotFoundKM),
	})
	term, _ := tty("tabp\n")
	require.NoError(t, retireOpsUsEast1(retireOptions(true), retireClient(f), term))
	assert.Equal(t, []string{retireDelTopic}, f.writes())
}

func Test_parseRetirePairs(t *testing.T) {
	t.Parallel()

	t.Run("env と profile の組を並びの順に読む", func(t *testing.T) {
		t.Parallel()

		got, err := parseRetirePairs(" dev=bg-dev  stg=bg-stg ")
		require.NoError(t, err)
		assert.Equal(t, []retirePair{{"dev", "bg-dev"}, {"stg", "bg-stg"}}, got)
	})

	for name, s := range map[string]string{
		"空":            "",
		"空白だけ":         "   ",
		"= が無い":        "dev",
		"env が空":       "=bg",
		"profile が空":   "dev=",
		"= が2つ":        "dev=bg =stg=bg",
		"env の形に当たらない": "Dev=bg",
		"env の重なり":     "dev=a dev=b",
	} {
		t.Run(name+"なら errUsage", func(t *testing.T) {
			t.Parallel()

			_, err := parseRetirePairs(s)
			require.ErrorIs(t, err, errUsage)
		})
	}
}

func Test_retireOpsUsEast1All(t *testing.T) {
	t.Parallel()

	t.Run("組ごとに env の region と profile の client で回り、主体を出してから撤去する", func(t *testing.T) {
		t.Parallel()

		f := retireWithProfile(retireWorld(t, nil), "bg-dev")
		o := retireOptions(true)
		o.env, o.profiles = "", "dev=bg-dev"
		term, out := tty("tabp\n")
		require.NoError(t, retireOpsUsEast1All(o, retireClient(f), term))
		assert.Equal(t, []string{retireSchedule + " --profile bg-dev", retireDelTopic + " --profile bg-dev", retireDelAlias + " --profile bg-dev"}, f.writes())
		assert.Contains(t, out.String(), "# 書き込む先: profile bg-dev、region "+testRegion)
	})

	t.Run("2組を、それぞれの env の region と profile で、並びの順に回る", func(t *testing.T) {
		t.Parallel()

		dev := retireWithProfile(retireWorld(t, nil), "bg-dev")
		stg := retireWithProfile(retireWorld(t, nil), "bg-stg")
		maps.Copy(dev.responses, stg.responses)
		dev.responses[strings.Replace(accountIDsParam, testRegion, "eu-west-1", 1)+" --profile bg-stg"] = accountIDsOf(t, `{"dev":"111111111111","stg":"222222222222"}`)

		files := retireFiles()
		files[path.Join(testUsecase, opsEnvRoots, "stg", opsEnvMainFile)] = opsEnvMainTF("false")
		files[path.Join(testUsecase, opsEnvRoots, "stg", "providers.tf")] = "provider \"aws\" {\n  region = \"eu-west-1\"\n}\n"

		o := opsOptions(files)
		o.apply, o.env, o.profiles = true, "", "dev=bg-dev stg=bg-stg"
		term, _ := tty("tabp\ntabp\n")
		err := retireOpsUsEast1All(o, retireClient(dev), term)

		// stg の世界は dev のアカウントと名前で組まれているので、stg はアカウントの照合で止まる。dev を書き終えてから
		// stg に進み、stg の client が stg の region と profile で起動したことを見る。
		require.ErrorIs(t, err, errPrecondition)
		assert.Equal(t, []string{retireSchedule + " --profile bg-dev", retireDelTopic + " --profile bg-dev", retireDelAlias + " --profile bg-dev"}, dev.writes())

		// stg の組の、env の region に送るべき読み取り（主体・組織・アカウントの ID の一覧）は、すべて stg の region に送る。
		envOps := map[string]bool{"sts get-caller-identity": true, "organizations describe-organization": true, "ssm get-parameter": true}
		stgSeen := map[string]bool{}

		for _, c := range dev.calls {
			if !envOps[op(c)] {
				continue
			}

			switch {
			case slices.Contains(c, "bg-stg"):
				stgSeen[op(c)] = true
				assert.Equal(t, "eu-west-1", lastRegion(c), "%v", c)
			case slices.Contains(c, "bg-dev"):
				assert.Equal(t, testRegion, lastRegion(c), "%v", c)
			}
		}

		assert.Equal(t, envOps, stgSeen)
	})

	t.Run("並びの組の形の誤りは、aws を起動する前に errUsage", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, nil)
		o := retireOptions(true)
		o.env, o.profiles = "", "dev=bg-dev bad"
		term, _ := tty("")
		require.ErrorIs(t, retireOpsUsEast1All(o, retireClient(f), term), errUsage)
		assert.Empty(t, f.calls)
	})

	t.Run("env の root の region を読めなければ、aws を起動する前に errDeclShape", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, nil)
		o := retireOptions(true)
		o.env, o.profiles = "", "dev=bg-dev stg=bg-stg"
		term, _ := tty("")
		require.ErrorIs(t, retireOpsUsEast1All(o, retireClient(f), term), errDeclShape)
		assert.Empty(t, f.calls)
	})
}

func Test_parseArgs_retire(t *testing.T) {
	t.Parallel()

	base := []string{"ops-us-east-1-retire", "-project", "tabp", "-usecase", testUsecase, "-profiles", "dev=bg-dev"}

	t.Run("-profiles だけで受ける", func(t *testing.T) {
		t.Parallel()

		_, _, err := parseArgs(base)
		require.NoError(t, err)
	})

	for _, extra := range [][]string{{"-region="}, {"-env="}, {"-region", testRegion}, {"-env", "dev"}} {
		t.Run(strings.Join(extra, " ")+" を渡せば errUsage", func(t *testing.T) {
			t.Parallel()

			_, _, err := parseArgs(append(slices.Clone(base), extra...))
			require.ErrorIs(t, err, errUsage)
		})
	}

	t.Run("-profiles が無ければ errUsage", func(t *testing.T) {
		t.Parallel()

		_, _, err := parseArgs(base[:5])
		require.ErrorIs(t, err, errUsage)
	})
}

var retireCallerAcct = auditCaller{account: "111111111111", partition: "aws"}

func Test_presence(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "在る", presence(true))
	assert.Equal(t, "無い", presence(false))
}

func Test_requireBreakGlass(t *testing.T) {
	t.Parallel()

	t.Run("そのアカウントの <project>-break-glass のセッションなら通す", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, callerResult("111111111111", retireCaller))
		require.NoError(t, requireBreakGlass(opsOptions(retireFiles()), testClient(f), retireCallerAcct))
	})

	for name, arn := range map[string]string{
		"別の role":              roleCaller,
		"別のアカウントの break-glass": "arn:aws:sts::222222222222:assumed-role/tabp-break-glass/s",
		"名前の接頭辞だけが合う role":     "arn:aws:sts::111111111111:assumed-role/tabp-break-glass-x/s",
	} {
		t.Run(name+"なら errPrecondition", func(t *testing.T) {
			t.Parallel()

			f := newFakeAWS(t, callerResult("111111111111", arn))
			require.ErrorIs(t, requireBreakGlass(opsOptions(retireFiles()), testClient(f), retireCallerAcct), errPrecondition)
		})
	}

	t.Run("読めなければ errAWSFailed", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{"sts get-caller-identity": fail(t, "An error occurred (ExpiredToken)")})
		require.ErrorIs(t, requireBreakGlass(opsOptions(retireFiles()), testClient(f), retireCallerAcct), errAWSFailed)
	})
}

func Test_requireEnvAccount(t *testing.T) {
	t.Parallel()

	world := func(t *testing.T, ids string) *fakeAWS {
		t.Helper()

		return newFakeAWS(t, map[string]awsResult{
			describeOrg:     ok(`{"Organization":{"Id":"` + auditOrgID + `","MasterAccountId":"` + auditAdmin + `"}}`),
			accountIDsParam: accountIDsOf(t, ids),
		})
	}

	t.Run("env のアカウントが資格情報のアカウントなら通す", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, requireEnvAccount(opsOptions(retireFiles()), testClient(world(t, `{"dev":"111111111111"}`)), retireCallerAcct))
	})

	for name, ids := range map[string]string{"別のアカウント": `{"dev":"222222222222"}`, "env が無い": `{"stg":"111111111111"}`} {
		t.Run(name+"なら errPrecondition", func(t *testing.T) {
			t.Parallel()

			require.ErrorIs(t, requireEnvAccount(opsOptions(retireFiles()), testClient(world(t, ids)), retireCallerAcct), errPrecondition)
		})
	}

	t.Run("アカウントの ID の一覧を読めなければ errAWSFailed", func(t *testing.T) {
		t.Parallel()

		f := world(t, `{"dev":"111111111111"}`)
		f.responses[accountIDsParam] = fail(t, "An error occurred (AccessDeniedException)")
		require.ErrorIs(t, requireEnvAccount(opsOptions(retireFiles()), testClient(f), retireCallerAcct), errAWSFailed)
	})

	t.Run("組織を読めなければ errAWSFailed", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{describeOrg: fail(t, "An error occurred (AccessDeniedException)")})
		require.ErrorIs(t, requireEnvAccount(opsOptions(retireFiles()), testClient(f), retireCallerAcct), errAWSFailed)
	})
}

func Test_requireApplied(t *testing.T) {
	t.Parallel()

	shape := func(t *testing.T) opsShape {
		t.Helper()

		s, err := readOpsShape(opsOptions(retireFiles()))
		require.NoError(t, err)

		return s
	}

	world := func(t *testing.T, over map[string]awsResult) *fakeAWS {
		t.Helper()

		cfg := testChatConfig()
		cfg.SnsTopicArns = []string{opsTopicARN}
		m := map[string]awsResult{
			retireGetGroup: fail(t, "An error occurred (ResourceNotFoundException) when calling the GetScheduleGroup operation"),
			describeChats:  chatsJSON(cfg),
		}
		maps.Copy(m, over)

		return newFakeAWS(t, m)
	}

	t.Run("schedule group が無く、Chatbot が us-east-1 の Topic を購読していなければ通す", func(t *testing.T) {
		t.Parallel()

		f := world(t, nil)
		require.NoError(t, requireApplied(testClient(f), shape(t), opsUSTopicARN))

		for _, c := range f.calls {
			if op(c) == "scheduler get-schedule-group" {
				assert.Equal(t, "us-east-1", lastRegion(c))
			}
		}
	})

	t.Run("us-east-1 の Topic が購読の2件目でも errPrecondition", func(t *testing.T) {
		t.Parallel()

		cfg := testChatConfig()
		cfg.SnsTopicArns = []string{opsTopicARN, opsUSTopicARN}
		f := world(t, map[string]awsResult{describeChats: chatsJSON(cfg)})
		require.ErrorIs(t, requireApplied(testClient(f), shape(t), opsUSTopicARN), errPrecondition)
	})

	t.Run("Chatbot の構成を読めなければ errAWSFailed", func(t *testing.T) {
		t.Parallel()

		f := world(t, map[string]awsResult{describeChats: fail(t, "An error occurred (AccessDeniedException)")})
		require.ErrorIs(t, requireApplied(testClient(f), shape(t), opsUSTopicARN), errAWSFailed)
	})

	t.Run("schedule group が在れば errPrecondition", func(t *testing.T) {
		t.Parallel()

		f := world(t, map[string]awsResult{retireGetGroup: ok(`{"Name":"tabp-dev-ops-us-east-1"}`)})
		require.ErrorIs(t, requireApplied(testClient(f), shape(t), opsUSTopicARN), errPrecondition)
	})

	t.Run("schedule group を NotFound のほかで読めなければ errAWSFailed", func(t *testing.T) {
		t.Parallel()

		f := world(t, map[string]awsResult{retireGetGroup: fail(t, "An error occurred (AccessDeniedException)")})
		require.ErrorIs(t, requireApplied(testClient(f), shape(t), opsUSTopicARN), errAWSFailed)
	})

	t.Run("Chatbot が us-east-1 の Topic を購読していれば errPrecondition", func(t *testing.T) {
		t.Parallel()

		f := world(t, map[string]awsResult{describeChats: chatsJSON(testChatConfig())})
		require.ErrorIs(t, requireApplied(testClient(f), shape(t), opsUSTopicARN), errPrecondition)
	})

	t.Run("Chatbot の構成の SnsTopicArns が無ければ errAWSResponse", func(t *testing.T) {
		t.Parallel()

		cfg := testChatConfig()
		cfg.SnsTopicArns = nil
		f := world(t, map[string]awsResult{describeChats: chatsJSON(cfg)})
		require.ErrorIs(t, requireApplied(testClient(f), shape(t), opsUSTopicARN), errAWSResponse)
	})
}

func Test_usEast1Topic(t *testing.T) {
	t.Parallel()

	t.Run("在れば、Topic の暗号化の鍵の ARN を返す", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{retireGetTopic: retireTopicJSON(retireKeyARN)})
		found, key, err := usEast1Topic(testClient(f), opsUSTopicARN)
		require.NoError(t, err)
		assert.True(t, found)
		assert.Equal(t, retireKeyARN, key)

		for _, c := range f.calls {
			assert.Equal(t, "us-east-1", lastRegion(c))
		}
	})

	t.Run("NotFound なら無い", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{retireGetTopic: fail(t, "An error occurred (NotFound) when calling the GetTopicAttributes operation")})
		found, key, err := usEast1Topic(testClient(f), opsUSTopicARN)
		require.NoError(t, err)
		assert.False(t, found)
		assert.Empty(t, key)
	})

	for name, r := range map[string]awsResult{
		"TopicArn が違う":           ok(`{"Attributes":{"TopicArn":"` + opsTopicARN + `","KmsMasterKeyId":"` + retireKeyARN + `"}}`),
		"KmsMasterKeyId が無い":     topicAttributes(opsUSTopicARN),
		"KmsMasterKeyId が alias": retireTopicJSON("alias/x"),
	} {
		t.Run(name+"なら errAWSResponse", func(t *testing.T) {
			t.Parallel()

			f := newFakeAWS(t, map[string]awsResult{retireGetTopic: r})
			_, _, err := usEast1Topic(testClient(f), opsUSTopicARN)
			require.ErrorIs(t, err, errAWSResponse)
		})
	}

	t.Run("NotFound のほかの失敗は errAWSFailed", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{retireGetTopic: fail(t, "An error occurred (AuthorizationError)")})
		_, _, err := usEast1Topic(testClient(f), opsUSTopicARN)
		require.ErrorIs(t, err, errAWSFailed)
	})
}

func Test_usEast1Key(t *testing.T) {
	t.Parallel()

	t.Run("alias の参照先の鍵を返す", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{retireDescribe: retireKeyJSON("Enabled", "CUSTOMER")})
		key, found, err := usEast1Key(testClient(f), retireAlias)
		require.NoError(t, err)
		assert.True(t, found)
		assert.Equal(t, retireKey{id: "k1", arn: retireKeyARN, state: "Enabled"}, key)
	})

	t.Run("alias が無ければ無い", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{retireDescribe: fail(t, retireNotFoundKM)})
		_, found, err := usEast1Key(testClient(f), retireAlias)
		require.NoError(t, err)
		assert.False(t, found)
	})
}

func Test_describeRetireKey(t *testing.T) {
	t.Parallel()

	byARN := "kms describe-key --key-id " + retireKeyARN

	t.Run("customer managed の鍵を読み、ID・ARN・状態を返す", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{byARN: retireKeyJSON("PendingDeletion", "CUSTOMER")})
		key, found, err := describeRetireKey(testClient(f), retireKeyARN)
		require.NoError(t, err)
		assert.True(t, found)
		assert.Equal(t, retireKey{id: "k1", arn: retireKeyARN, state: "PendingDeletion"}, key)

		for _, c := range f.calls {
			assert.Equal(t, "us-east-1", lastRegion(c))
		}
	})

	t.Run("NotFound なら無い", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{byARN: fail(t, retireNotFoundKM)})
		_, found, err := describeRetireKey(testClient(f), retireKeyARN)
		require.NoError(t, err)
		assert.False(t, found)
	})

	for name, r := range map[string]awsResult{
		"AWS managed の鍵": retireKeyJSON("Enabled", "AWS"),
		"Arn が無い":        ok(`{"KeyMetadata":{"KeyId":"k1","KeyState":"Enabled","KeyManager":"CUSTOMER"}}`),
		"状態が無い":          ok(`{"KeyMetadata":{"KeyId":"k1","Arn":"` + retireKeyARN + `","KeyManager":"CUSTOMER"}}`),
		"KeyId が無い":      ok(`{"KeyMetadata":{"Arn":"` + retireKeyARN + `","KeyState":"Enabled","KeyManager":"CUSTOMER"}}`),
	} {
		t.Run(name+"なら errAWSResponse", func(t *testing.T) {
			t.Parallel()

			f := newFakeAWS(t, map[string]awsResult{byARN: r})
			_, _, err := describeRetireKey(testClient(f), retireKeyARN)
			require.ErrorIs(t, err, errAWSResponse)
		})
	}

	t.Run("NotFound のほかの失敗は errAWSFailed", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{byARN: fail(t, "An error occurred (AccessDeniedException)")})
		_, _, err := describeRetireKey(testClient(f), retireKeyARN)
		require.ErrorIs(t, err, errAWSFailed)
	})
}
