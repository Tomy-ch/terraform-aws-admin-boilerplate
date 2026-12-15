package main

import (
	"maps"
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

	return files
}

func retireKeyJSON(state, manager string) awsResult {
	return ok(`{"KeyMetadata":{"KeyId":"k1","KeyState":"` + state + `","KeyManager":"` + manager + `"}}`)
}

// retireWorld は、CI の apply が済み（schedule group が無く、Chatbot は provider の region の Topic だけを購読する）、
// us-east-1 の Topic と alias と有効な鍵が残る、break-glass の role のセッションの世界。over で応答を差し替える。
func retireWorld(t *testing.T, over map[string]awsResult) *fakeAWS {
	t.Helper()

	cfg := testChatConfig()
	cfg.SnsTopicArns = []string{opsTopicARN}

	m := map[string]awsResult{
		retireGetHome:  topicAttributes(opsTopicARN),
		retireGetGroup: fail(t, "An error occurred (ResourceNotFoundException) when calling the GetScheduleGroup operation"),
		describeChats:  chatsJSON(cfg),
		retireGetTopic: topicAttributes(opsUSTopicARN),
		retireDescribe: retireKeyJSON("Enabled", "CUSTOMER"),
		retireDelTopic: ok("{}"),
		retireSchedule: ok(`{"KeyId":"k1"}`),
		retireDelAlias: ok(""),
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
		assert.Contains(t, out.String(), "  鍵（alias の参照先）: 状態 Enabled\n")
		assert.Contains(t, out.String(), "書きません")
	})

	t.Run("-apply なら、確認の後に Topic・鍵の削除の予約・alias の順に書き、どれも us-east-1 に送る", func(t *testing.T) {
		t.Parallel()

		f := retireWorld(t, nil)
		term, out := tty("tabp\n")
		require.NoError(t, retireOpsUsEast1(retireOptions(true), retireClient(f), term))
		assert.Equal(t, []string{retireDelTopic, retireSchedule, retireDelAlias}, f.writes())
		assert.Contains(t, out.String(), "✅ env dev の us-east-1 の Topic と alias を消し、鍵の削除を予約しました")

		for _, c := range f.calls {
			if op(c) == "sns delete-topic" || op(c) == "kms schedule-key-deletion" || op(c) == "kms delete-alias" {
				assert.Equal(t, "us-east-1", lastRegion(c))
			}
		}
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

	t.Run("Topic を消す書き込みが落ちれば、鍵と alias に進まない", func(t *testing.T) {
		t.Parallel()

		f := retireWorld(t, map[string]awsResult{retireDelTopic: fail(t, "An error occurred (AuthorizationError)")})
		term, _ := tty("tabp\n")
		require.ErrorIs(t, retireOpsUsEast1(retireOptions(true), retireClient(f), term), errAWSFailed)
		assert.Equal(t, []string{retireDelTopic}, f.writes())
	})
}
