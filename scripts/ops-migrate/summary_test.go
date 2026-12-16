package main

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"terraform-aws-boilerplate/scripts/lib/publicdiag"
)

func Test_lineSummary(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		op   operation
		want string
	}{
		"操作の名前を API の名前の形にする": {operation{Service: "kms", Operation: "schedule-key-deletion"}, "診断: service=kms; operation=ScheduleKeyDeletion"},
		"s3api の操作":       {operation{Service: "s3api", Operation: "list-object-versions"}, "診断: service=s3api; operation=ListObjectVersions"},
		"空の語を飛ばす":         {operation{Service: "sns", Operation: "delete--topic"}, "診断: service=sns; operation=DeleteTopic"},
		"文法に当たらない欄は出さない":  {operation{Service: "kms", Operation: "describe_key"}, "診断: service=kms"},
		"どの欄も文法に当たらなければ空": {operation{Service: "a/b", Operation: ""}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := lineSummary(c.op)
			assert.Equal(t, c.want, got)
			if got != "" {
				assert.True(t, publicdiag.Valid(got))
			}
		})
	}
}

func Test_publicReport(t *testing.T) {
	t.Parallel()

	t.Run("各行の要約と、照合の状態の数を出す", func(t *testing.T) {
		t.Parallel()

		m := manifest{Lines: []manifestLine{
			{PublicSummary: "診断: service=sns; operation=DeleteTopic"},
			{PublicSummary: "診断: service=kms; operation=ScheduleKeyDeletion"},
		}}
		r := verifyResult{Counts: map[verifyState]int{stateMatched: 1, stateMissingID: 2, statePending: 3, stateMultiple: 4, stateUnapproved: 5}}
		lines, masked := publicReport(m, r)
		assert.Equal(t, []string{
			"診断: service=sns; operation=DeleteTopic",
			"診断: service=kms; operation=ScheduleKeyDeletion",
			"照合: 一致=1; 要求IDの欠け=2; 照合待ち=3; 候補が複数=4; 承認行の無い要求=5",
		}, lines)
		assert.Zero(t, masked)
	})

	t.Run("文法に当たらない要約（argv・アカウント ID・エラーの文）は出さず、数を出す", func(t *testing.T) {
		t.Parallel()

		m := manifest{Lines: []manifestLine{
			{PublicSummary: "sns delete-topic --topic-arn arn:aws:sns:ap-northeast-1:123456789012:t"},
			{PublicSummary: "診断: service=sns; operation=DeleteTopic; code=123456789012"},
			{PublicSummary: ""},
			{PublicSummary: "診断: service=sns; operation=DeleteTopic"},
		}}
		lines, masked := publicReport(m, verifyResult{Counts: map[verifyState]int{}})
		assert.Equal(t, 3, masked)
		assert.Equal(t, []string{
			"診断: service=sns; operation=DeleteTopic",
			"照合: 一致=0; 要求IDの欠け=0; 照合待ち=0; 候補が複数=0; 承認行の無い要求=0",
			"伏せた要約: 3",
		}, lines)
	})
}

func Test_camelName(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{"schedule-key-deletion": "ScheduleKeyDeletion", "delete--topic": "DeleteTopic", "": ""} {
		t.Run(in+"は "+want, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, want, camelName(in))
		})
	}
}

func Test_serviceID(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{"kms": "KMS", "sns": "SNS", "s3api": "S3", "cloudtrail": "CloudTrail"} {
		t.Run(in+"は "+want, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, want, serviceID(in))
		})
	}
}
