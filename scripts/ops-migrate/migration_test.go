package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_decodeMigration(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		src  string
		want basis
	}{
		"state から外した Pull Request を根拠にする": {`{"version":1,"basis":{"removed_by":12},"lines":[["sns","delete-topic","--topic-arn","t"]]}`, basis{RemovedBy: 12}},
		"Terraform が作らない理由を根拠にする":         {`{"version":1,"basis":{"unmanaged_reason":"既定の VPC"},"lines":[["sns","delete-topic","--topic-arn","t"]]}`, basis{UnmanagedReason: "既定の VPC"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := decodeMigration([]byte(c.src))
			require.NoError(t, err)
			assert.Equal(t, c.want, got.Basis)
			assert.Equal(t, [][]string{{"sns", "delete-topic", "--topic-arn", "t"}}, got.Lines)
		})
	}

	for name, src := range map[string]string{
		"根拠が無い":               `{"version":1,"basis":{},"lines":[["a","b"]]}`,
		"根拠の理由が空白だけ":          `{"version":1,"basis":{"unmanaged_reason":" "},"lines":[["a","b"]]}`,
		"根拠を両方持つ":             `{"version":1,"basis":{"removed_by":1,"unmanaged_reason":"r"},"lines":[["a","b"]]}`,
		"負の Pull Request と理由": `{"version":1,"basis":{"removed_by":-1,"unmanaged_reason":"r"},"lines":[["a","b"]]}`,
		"basis の欄が無い":         `{"version":1,"lines":[["a","b"]]}`,
		"行が0件":                `{"version":1,"basis":{"removed_by":1},"lines":[]}`,
		"version が違う":         `{"version":2,"basis":{"removed_by":1},"lines":[["a","b"]]}`,
		"未知の鍵":                `{"version":1,"basis":{"removed_by":1},"lines":[["a","b"]],"x":1}`,
		"basis の未知の鍵":         `{"version":1,"basis":{"removed_by":1,"pr":2},"lines":[["a","b"]]}`,
		"重複した鍵":               `{"version":1,"version":1,"basis":{"removed_by":1},"lines":[["a","b"]]}`,
		"大文字の鍵":               `{"Version":1,"basis":{"removed_by":1},"lines":[["a","b"]]}`,
		"null の行":             `{"version":1,"basis":{"removed_by":1},"lines":[null]}`,
		"行の中のオブジェクト":          `{"version":1,"basis":{"removed_by":1},"lines":[[{"a":1}]]}`,
		"値の後の余分な内容":           `{"version":1,"basis":{"removed_by":1},"lines":[["a","b"]]} {}`,
		"JSON でない":            `x`,
	} {
		t.Run(name+"は errMigration", func(t *testing.T) {
			t.Parallel()

			_, err := decodeMigration([]byte(src))
			require.ErrorIs(t, err, errMigration)
		})
	}
}

func Test_parseLine(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		argv []string
		want operation
	}{
		"文字列の引数":   {[]string{"sns", "delete-topic", "--topic-arn", "t"}, operation{"sns", "delete-topic", map[string]any{"topic-arn": "t"}}},
		"整数の引数":    {[]string{"kms", "schedule-key-deletion", "--key-id", "k", "--pending-window-in-days", "7"}, operation{"kms", "schedule-key-deletion", map[string]any{"key-id": "k", "pending-window-in-days": 7}}},
		"省ける引数を省く": {[]string{"kms", "schedule-key-deletion", "--key-id", "k"}, operation{"kms", "schedule-key-deletion", map[string]any{"key-id": "k"}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := parseLine(c.argv)
			require.NoError(t, err)
			assert.Equal(t, c.want, got)
		})
	}

	for name, c := range map[string]struct {
		argv []string
		want error
	}{
		"サービスと操作が無い":        {[]string{"kms"}, errBuiltin},
		"一覧に無い操作":           {[]string{"kms", "create-key"}, errUnknownOp},
		"読み取りの操作":           {[]string{"kms", "describe-key", "--key-id", "k"}, errMigration},
		"option の順が名前の順でない": {[]string{"kms", "schedule-key-deletion", "--pending-window-in-days", "7", "--key-id", "k"}, errMigration},
		"整数の先頭の0":           {[]string{"kms", "schedule-key-deletion", "--key-id", "k", "--pending-window-in-days", "07"}, errOpArgs},
		"整数でない値":            {[]string{"kms", "schedule-key-deletion", "--key-id", "k", "--pending-window-in-days", "x"}, errOpArgs},
		"宣言に無い option":      {[]string{"sns", "delete-topic", "--topic-arn", "t", "--force", "y"}, errOpArgs},
		"-- の無い option":     {[]string{"sns", "delete-topic", "topic-arn", "t"}, errOpArgs},
		"値の無い option":       {[]string{"sns", "delete-topic", "--topic-arn"}, errOpArgs},
		"必須の option が無い":    {[]string{"sns", "delete-topic"}, errOpArgs},
		"重複した option":       {[]string{"sns", "delete-topic", "--topic-arn", "t", "--topic-arn", "t"}, errBuiltin},
		"= の形の option":      {[]string{"sns", "delete-topic", "--topic-arn=t"}, errBuiltin},
		"外から読ませる値":          {[]string{"sns", "delete-topic", "--topic-arn", "file://t"}, errBuiltin},
		"グローバルの option":     {[]string{"sns", "delete-topic", "--topic-arn", "t", "--region", "us-east-1"}, errBuiltin},
	} {
		t.Run(name+"を拒む", func(t *testing.T) {
			t.Parallel()

			_, err := parseLine(c.argv)
			require.ErrorIs(t, err, c.want)
		})
	}
}
