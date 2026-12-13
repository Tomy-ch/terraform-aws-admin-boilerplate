package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/replica"
	"terraform-aws-boilerplate/scripts/lib/replica/replicatest"
)

func Test_wiring(t *testing.T) {
	t.Parallel()

	calls := []string{homeTopicCall, eastTopicCall, homeScheduleCall, eastScheduleCall, chatCall}

	t.Run("決めた配線なら、5つの読み取りをこの順に打ち、5つの確かめを OK にする", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t, wiringResponses(nil)).withRecord(t, testRecord())

		out, err, res := runCheck(t, h, wiring)
		require.NoError(t, err)
		require.NoError(t, res)
		assert.Equal(t, 5, strings.Count(out, "✅"))
		assert.Equal(t, calls, h.aws.Calls)

		assert.Equal(t, [][]string{
			{"sns", "get-topic-attributes", "--topic-arn", topicARN, "--region", region, "--output", "json"},
			{"sns", "get-topic-attributes", "--topic-arn", eastTopicARN, "--region", east, "--output", "json"},
			{"scheduler", "get-schedule", "--group-name=" + group, "--name=" + schedule, "--region", region, "--output", "json"},
			{"scheduler", "get-schedule", "--group-name=" + eastGroup, "--name=" + eastSchedule, "--region", east, "--output", "json"},
			{"iam", "list-attached-role-policies", "--role-name=" + chatRole, "--no-paginate", "--output", "json"},
		}, h.aws.CallArgs)
	})

	for i, call := range calls {
		t.Run(strings.Join(strings.Fields(call)[:3], " ")+" が空の標準出力で成功すれば、後の要求を打たずに判定できない", func(t *testing.T) {
			t.Parallel()

			h := newHarness(t, wiringResponses(map[string]replicatest.Result{call: {Out: ""}})).withRecord(t, testRecord())

			_, err, _ := runCheck(t, h, wiring)
			require.ErrorIs(t, err, replica.ErrResponse)
			assert.Equal(t, calls[:i+1], h.aws.Calls)
		})
	}

	t.Run("記録が無ければ、aws を起動せずに前提の欠けにする", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t, nil)

		_, err, _ := runCheck(t, h, wiring)
		require.ErrorIs(t, err, replica.ErrPrecondition)
		assert.Empty(t, h.aws.Calls)
	})

	t.Run("記録の2つの鍵のアカウントが違えば、aws を起動せずに記録を読めないにする", func(t *testing.T) {
		t.Parallel()

		rec := testRecord()
		other := "arn:aws:kms:" + east + ":222222222222:key/" + eastKeyID
		rec.Outputs["east_key_arn"] = other
		rec.Resources["kms-key"] = []string{keyARN, other}
		h := newHarness(t, nil).withRecord(t, rec)

		_, err, _ := runCheck(t, h, wiring)
		require.ErrorIs(t, err, replica.ErrRecord)
		assert.Empty(t, h.aws.Calls)
	})

	t.Run("us-east-1 の schedule が拒まれれば、後の要求を打たずに判定できない", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t, wiringResponses(map[string]replicatest.Result{eastScheduleCall: cliError("AccessDeniedException", "GetSchedule")})).withRecord(t, testRecord())

		_, err, _ := runCheck(t, h, wiring)
		require.ErrorIs(t, err, replica.ErrResponse)
		assert.Equal(t, calls[:4], h.aws.Calls)
	})

	t.Run("合わない確かめが在っても、後の確かめへ進んで NG にする", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t, wiringResponses(map[string]replicatest.Result{
			homeTopicCall: {Out: topicJSON(topicARN, eastKeyARN)},
		})).withRecord(t, testRecord())

		out, err, res := runCheck(t, h, wiring)
		require.NoError(t, err)
		require.ErrorIs(t, res, replica.ErrNG)
		assert.Equal(t, 1, strings.Count(out, "❌"))
		assert.Equal(t, 4, strings.Count(out, "✅"))
		assert.Equal(t, calls, h.aws.Calls)
	})

	t.Run("対象が無い確かめが在っても、後の確かめへ進んで NG にする", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t, wiringResponses(map[string]replicatest.Result{
			homeScheduleCall: cliError("ResourceNotFoundException", "GetSchedule"),
		})).withRecord(t, testRecord())

		out, err, res := runCheck(t, h, wiring)
		require.NoError(t, err)
		require.ErrorIs(t, res, replica.ErrNG)
		assert.Equal(t, 1, strings.Count(out, "❌"))
		assert.Equal(t, calls, h.aws.Calls)
	})
}

func Test_checkTopic(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		p    place
		call string
		arn  string
		key  string
		word string
	}{
		{homePlace(), homeTopicCall, topicARN, keyARN, "この run の Topic"},
		{eastPlace(), eastTopicCall, eastTopicARN, eastKeyARN, "この run の us-east-1 の Topic"},
	} {
		t.Run(c.p.region+" の Topic が同じ region のこの run の鍵で暗号化されていれば OK にする", func(t *testing.T) {
			t.Parallel()

			h := newHarness(t, wiringResponses(nil))

			out, err, res := runCheck(t, h, at(checkTopic, c.p))
			require.NoError(t, err)
			require.NoError(t, res)
			assert.Contains(t, out, "✅ "+c.word+" は、同じ region のこの run の鍵で暗号化されている")
			assert.Equal(t, []string{c.call}, h.aws.Calls)
		})

		other := map[string]string{keyARN: eastKeyARN, eastKeyARN: keyARN}[c.key]

		for name, r := range map[string]replicatest.Result{
			"ほかの region のこの run の鍵で暗号化されている": {Out: topicJSON(c.arn, other)},
			"鍵の ID で鍵を指す":                    {Out: topicJSON(c.arn, strings.SplitN(c.key, "/", 2)[1])},
			"AWS 管理鍵で暗号化されている":               {Out: topicJSON(c.arn, "alias/aws/sns")},
			"暗号化されていない":                      {Out: `{"Attributes":{"TopicArn":"` + c.arn + `"}}`},
		} {
			t.Run(c.p.region+" の Topic が"+name+"なら NG にする", func(t *testing.T) {
				t.Parallel()

				h := newHarness(t, wiringResponses(map[string]replicatest.Result{c.call: r}))

				out, err, res := runCheck(t, h, at(checkTopic, c.p))
				require.NoError(t, err)
				require.ErrorIs(t, res, replica.ErrNG)
				assert.Contains(t, out, "❌ "+c.word+" が、同じ region のこの run の鍵で暗号化されていない")
			})
		}

		for _, code := range []string{"NotFound", "NotFoundException"} {
			t.Run(c.p.region+" の Topic が無い（"+code+"）なら NG にする", func(t *testing.T) {
				t.Parallel()

				h := newHarness(t, wiringResponses(map[string]replicatest.Result{c.call: cliError(code, "GetTopicAttributes")}))

				out, err, res := runCheck(t, h, at(checkTopic, c.p))
				require.NoError(t, err)
				require.ErrorIs(t, res, replica.ErrNG)
				assert.Contains(t, out, "❌ "+c.word+"が無い")
			})
		}

		for name, r := range map[string]replicatest.Result{
			"JSON でない":              {Out: "x"},
			"Attributes が無い":        {Out: `{}`},
			"TopicArn だけが無い":        {Out: strings.Replace(topicJSON(c.arn, c.key), `"TopicArn":"`+c.arn+`",`, ``, 1)},
			"ほかの Topic の TopicArn":  {Out: topicJSON(c.arn+"x", c.key)},
			"ほかの region の TopicArn": {Out: topicJSON(map[string]string{topicARN: eastTopicARN, eastTopicARN: topicARN}[c.arn], c.key)},
			"同じ key が2回在る":          {Out: strings.Replace(topicJSON(c.arn, c.key), `"Owner"`, `"KmsMasterKeyId":"x","Owner"`, 1)},
			"ほかの理由で拒まれた":            cliError("AuthorizationError", "GetTopicAttributes"),
		} {
			t.Run(c.p.region+" の応答が"+name+"なら、判定できない", func(t *testing.T) {
				t.Parallel()

				h := newHarness(t, wiringResponses(map[string]replicatest.Result{c.call: r}))

				_, err, _ := runCheck(t, h, at(checkTopic, c.p))
				require.ErrorIs(t, err, replica.ErrResponse)
			})
		}
	}

	t.Run("aws を起動できなければ、その失敗を返す", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t, wiringResponses(map[string]replicatest.Result{homeTopicCall: {Err: replica.ErrAWS}}))

		_, err, _ := runCheck(t, h, at(checkTopic, homePlace()))
		require.ErrorIs(t, err, replica.ErrAWS)
	})
}

func Test_checkSchedule(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		p            place
		call         string
		g, n         string
		topic, other string
		word         string
	}{
		{homePlace(), homeScheduleCall, group, schedule, topicARN, eastTopicARN, "この run の心拍の schedule"},
		{eastPlace(), eastScheduleCall, eastGroup, eastSchedule, eastTopicARN, topicARN, "この run の us-east-1 の心拍の schedule"},
	} {
		t.Run(c.p.region+" の schedule が有効で、同じ region のこの run の Topic を心拍の role で向けば OK にする", func(t *testing.T) {
			t.Parallel()

			h := newHarness(t, wiringResponses(nil))

			out, err, res := runCheck(t, h, at(checkSchedule, c.p))
			require.NoError(t, err)
			require.NoError(t, res)
			assert.Contains(t, out, "✅ "+c.word+" は有効で、同じ region のこの run の Topic を、この run の心拍の role で向く")
			assert.Equal(t, []string{c.call}, h.aws.Calls)
		})

		for name, cc := range map[string]struct{ body, line string }{
			"無効":                     {scheduleJSON(c.g, c.n, "DISABLED", c.topic, heartbeatRoleARN), " が、有効でない"},
			"ほかの region の Topic を向く": {scheduleJSON(c.g, c.n, "ENABLED", c.other, heartbeatRoleARN), " の target が、同じ region のこの run の Topic でない"},
			"ほかの Topic を向く":          {scheduleJSON(c.g, c.n, "ENABLED", c.topic+"x", heartbeatRoleARN), " の target が、同じ region のこの run の Topic でない"},
			"ほかの role で向く":           {scheduleJSON(c.g, c.n, "ENABLED", c.topic, heartbeatRoleARN+"x"), " の target の role が、この run の心拍の role でない"},
			"ほかの partition の role で向く": {
				scheduleJSON(c.g, c.n, "ENABLED", c.topic, strings.Replace(heartbeatRoleARN, "arn:aws:", "arn:aws-cn:", 1)), " の target の role が、この run の心拍の role でない",
			},
		} {
			t.Run(c.p.region+" の schedule が"+name+"なら NG にする", func(t *testing.T) {
				t.Parallel()

				h := newHarness(t, wiringResponses(map[string]replicatest.Result{c.call: {Out: cc.body}}))

				out, err, res := runCheck(t, h, at(checkSchedule, c.p))
				require.NoError(t, err)
				require.ErrorIs(t, res, replica.ErrNG)
				assert.Equal(t, 1, strings.Count(out, "❌"))
				assert.Contains(t, out, "❌ "+c.word+cc.line)
			})
		}

		t.Run(c.p.region+" の schedule が無ければ NG にする", func(t *testing.T) {
			t.Parallel()

			h := newHarness(t, wiringResponses(map[string]replicatest.Result{c.call: cliError("ResourceNotFoundException", "GetSchedule")}))

			out, err, res := runCheck(t, h, at(checkSchedule, c.p))
			require.NoError(t, err)
			require.ErrorIs(t, res, replica.ErrNG)
			assert.Contains(t, out, "❌ "+c.word+"が無い")
		})

		ok := scheduleJSON(c.g, c.n, "ENABLED", c.topic, heartbeatRoleARN)

		for name, r := range map[string]replicatest.Result{
			"JSON でない":              {Out: "x"},
			"空の object":             {Out: `{}`},
			"同じ key が2回在る":          {Out: strings.Replace(ok, `"State":"ENABLED"`, `"State":"ENABLED","State":"ENABLED"`, 1)},
			"Name が無い":              {Out: strings.Replace(ok, `"Name":"`+c.n+`",`, ``, 1)},
			"ほかの schedule の Name":   {Out: strings.Replace(ok, `"Name":"`+c.n+`"`, `"Name":"`+c.n+`x"`, 1)},
			"GroupName が無い":         {Out: strings.Replace(ok, `"GroupName":"`+c.g+`",`, ``, 1)},
			"ほかの group の GroupName": {Out: strings.Replace(ok, `"GroupName":"`+c.g+`"`, `"GroupName":"`+c.g+`x"`, 1)},
			"State が無い":             {Out: strings.Replace(ok, `"State":"ENABLED",`, ``, 1)},
			"Target が無い":            {Out: `{"Name":"` + c.n + `","GroupName":"` + c.g + `","State":"ENABLED"}`},
			"Target の Arn が無い":      {Out: strings.Replace(ok, `"Arn":"`+c.topic+`",`, ``, 1)},
			"Target の RoleArn が無い":  {Out: strings.Replace(ok, `"RoleArn":"`+heartbeatRoleARN+`",`, ``, 1)},
			"ほかの理由で拒まれた":            cliError("AccessDeniedException", "GetSchedule"),
		} {
			t.Run(c.p.region+" の応答が"+name+"なら、判定できない", func(t *testing.T) {
				t.Parallel()

				h := newHarness(t, wiringResponses(map[string]replicatest.Result{c.call: r}))

				_, err, _ := runCheck(t, h, at(checkSchedule, c.p))
				require.ErrorIs(t, err, replica.ErrResponse)
			})
		}
	}

	t.Run("aws を起動できなければ、その失敗を返す", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t, wiringResponses(map[string]replicatest.Result{eastScheduleCall: {Err: replica.ErrAWS}}))

		_, err, _ := runCheck(t, h, at(checkSchedule, eastPlace()))
		require.ErrorIs(t, err, replica.ErrAWS)
	})
}

func Test_checkChatRole(t *testing.T) {
	t.Parallel()

	run := func(s *replica.Stage) error { return checkChatRole(s, testReplica()) }

	for name, r := range map[string]replicatest.Result{
		"この run の読み取りの policy だけが付く": {Out: attachedJSON(chatPolicyARN)},
		"続きの頁の欄が null":               {Out: strings.Replace(attachedJSON(chatPolicyARN), `"IsTruncated":false`, `"IsTruncated":false,"Marker":null`, 1)},
	} {
		t.Run(name+"なら OK にする", func(t *testing.T) {
			t.Parallel()

			h := newHarness(t, wiringResponses(map[string]replicatest.Result{chatCall: r}))

			out, err, res := runCheck(t, h, run)
			require.NoError(t, err)
			require.NoError(t, res)
			assert.Contains(t, out, "✅ この run の channel role に付く管理 policy は、この run の読み取りの policy 1つだけ")
			assert.Equal(t, []string{chatCall}, h.aws.Calls)
		})
	}

	for name, body := range map[string]string{
		"1つも付かない":                attachedJSON(),
		"ほかの policy が付く":         attachedJSON(chatPolicyARN + "x"),
		"AWS 管理の policy を足した":    attachedJSON(chatPolicyARN, "arn:aws:iam::aws:policy/ReadOnlyAccess"),
		"同じ policy が2回並ぶ":        attachedJSON(chatPolicyARN, chatPolicyARN),
		"ほかの partition の policy": attachedJSON(strings.Replace(chatPolicyARN, "arn:aws:", "arn:aws-cn:", 1)),
	} {
		t.Run("channel role に"+name+"なら NG にする", func(t *testing.T) {
			t.Parallel()

			h := newHarness(t, wiringResponses(map[string]replicatest.Result{chatCall: {Out: body}}))

			out, err, res := runCheck(t, h, run)
			require.NoError(t, err)
			require.ErrorIs(t, res, replica.ErrNG)
			assert.Contains(t, out, "❌ この run の channel role に付く管理 policy が、この run の読み取りの policy 1つだけでない")
		})
	}

	t.Run("channel role が無ければ NG にする", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t, wiringResponses(map[string]replicatest.Result{chatCall: cliError("NoSuchEntity", "ListAttachedRolePolicies")}))

		out, err, res := runCheck(t, h, run)
		require.NoError(t, err)
		require.ErrorIs(t, res, replica.ErrNG)
		assert.Contains(t, out, "❌ この run の channel roleが無い")
	})

	for name, r := range map[string]replicatest.Result{
		"JSON でない":                {Out: "x"},
		"空の object":               {Out: `{}`},
		"AttachedPolicies が無い":    {Out: `{"IsTruncated":false}`},
		"AttachedPolicies が null": {Out: `{"AttachedPolicies":null,"IsTruncated":false}`},
		"IsTruncated が無い":         {Out: `{"AttachedPolicies":[]}`},
		"続きの頁が在る":                 {Out: strings.Replace(attachedJSON(chatPolicyARN), `"IsTruncated":false`, `"IsTruncated":true`, 1)},
		"続きの頁の Marker が在る":        {Out: strings.Replace(attachedJSON(chatPolicyARN), `"IsTruncated":false`, `"IsTruncated":false,"Marker":"m"`, 1)},
		"PolicyArn の欠けた policy":   {Out: `{"AttachedPolicies":[{"PolicyName":"x"}],"IsTruncated":false}`},
		"同じ key が2回在る":            {Out: strings.Replace(attachedJSON(chatPolicyARN), `"IsTruncated":false`, `"IsTruncated":false,"IsTruncated":false`, 1)},
		"ほかの理由で拒まれた":              cliError("AccessDenied", "ListAttachedRolePolicies"),
	} {
		t.Run("応答が"+name+"なら、判定できない", func(t *testing.T) {
			t.Parallel()

			h := newHarness(t, wiringResponses(map[string]replicatest.Result{chatCall: r}))

			_, err, _ := runCheck(t, h, run)
			require.ErrorIs(t, err, replica.ErrResponse)
		})
	}

	t.Run("aws を起動できなければ、その失敗を返す", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t, wiringResponses(map[string]replicatest.Result{chatCall: {Err: replica.ErrAWS}}))

		_, err, _ := runCheck(t, h, run)
		require.ErrorIs(t, err, replica.ErrAWS)
	})
}

func Test_decode(t *testing.T) {
	t.Parallel()

	t.Run("JSON の object を読む", func(t *testing.T) {
		t.Parallel()

		var v struct{ A string }
		require.NoError(t, decode([]byte(`{"A":"x"}`), "c", &v))
		assert.Equal(t, "x", v.A)
	})

	for name, raw := range map[string]string{
		"JSON でない":         "x",
		"空":                "",
		"同じ key が2回在る":     `{"A":"x","A":"y"}`,
		"入れ子で同じ key が2回在る": `{"B":{"A":"x","A":"y"}}`,
		"型が違う":             `{"A":1}`,
	} {
		t.Run(name+"なら、読めないにする", func(t *testing.T) {
			t.Parallel()

			var v struct {
				A string
				B map[string]string
			}
			require.ErrorIs(t, decode([]byte(raw), "c", &v), replica.ErrResponse)
		})
	}
}

func Test_readFailure(t *testing.T) {
	t.Parallel()

	t.Run("対象が無い code なら NG にして、error を返さない", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t, nil)

		out, err, res := runCheck(t, h, func(s *replica.Stage) error {
			return readFailure(s, "x", &replica.Rejection{Fields: cliErrorFields(t, "NotFound")}, "NotFound")
		})
		require.NoError(t, err)
		require.ErrorIs(t, res, replica.ErrNG)
		assert.Contains(t, out, "❌ xが無い")
	})

	t.Run("ほかの code なら行を出して、判定できない", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t, nil)

		out, err, _ := runCheck(t, h, func(s *replica.Stage) error {
			return readFailure(s, "x", &replica.Rejection{Fields: cliErrorFields(t, "Throttling")}, "NotFound")
		})
		require.ErrorIs(t, err, replica.ErrResponse)
		assert.Contains(t, out, "xを読めない")
	})

	t.Run("対象が無い code を持たない読み取りは、どの code も判定できない", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t, nil)

		_, err, _ := runCheck(t, h, func(s *replica.Stage) error {
			return readFailure(s, "x", &replica.Rejection{Fields: cliErrorFields(t, "NotFound")})
		})
		require.ErrorIs(t, err, replica.ErrResponse)
	})
}

var _ = slices.Equal[[]string]
