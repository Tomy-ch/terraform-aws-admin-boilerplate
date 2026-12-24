package agentrules

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func Test_awsSecretStatic(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		got := awsSecretStatic()

		t.Run("名指しの操作ごとに global option の有無の2形を出し、書き込みは出さない", func(t *testing.T) {
			t.Parallel()
			assert.Len(t, got, 2*len(awsSecretOps))
			assert.Contains(t, got, "aws secretsmanager get-secret-value*")
			assert.Contains(t, got, "aws * secretsmanager get-secret-value*")
			assert.Contains(t, got, "aws * configure get*")
			assert.Contains(t, got, "aws * configure export-credentials*")
			assert.NotContains(t, got, "aws * create-*")
			assert.NotContains(t, got, "aws * login*")
			assert.NotContains(t, got, "aws configure")
		})

		t.Run("操作の名前と等しいときだけ止める操作は、末尾を空白 + * にする", func(t *testing.T) {
			t.Parallel()
			assert.Contains(t, got, "aws s3api get-object *")
			assert.Contains(t, got, "aws * s3api get-object *")
			assert.NotContains(t, got, "aws * s3api get-object*")
		})

		t.Run("数は所有者の決めた一覧（秘密を返す 34・書き込みの動詞 73・名指し 107・CLI の3つ）のとおり", func(t *testing.T) {
			t.Parallel()
			assert.Len(t, awsSecretOps, 34)
			assert.Len(t, awsWriteVerbs, 73)
			assert.Len(t, awsWriteOps, 107)
			assert.Len(t, awsWriteServices, 2)
			assert.Len(t, awsWriteBare, 1)
		})

		t.Run("秘密を返す操作と書き込みの名指しは重ならない", func(t *testing.T) {
			t.Parallel()
			for _, w := range awsWriteOps {
				for _, o := range awsSecretOps {
					assert.NotEqual(t, o, w)
				}
			}
		})
	})
}

func Test_awsSecret_match(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		runMatchCases(t, awsSecret{}, []matchCase{
			{name: "名指しの操作", args: "secretsmanager get-secret-value --secret-id s", hit: true, known: true},
			{name: "global option の後ろの名指しの操作", args: "--region r kms generate-data-key --key-id k", hit: true, known: true},
			{name: "名指しの操作の接頭辞", args: "ssm get-parameters-by-path --path /x", hit: true, known: true},
			{name: "等しいときだけの操作", args: "s3api get-object --bucket b", hit: true, known: true},
			{name: "等しいときだけの操作の続きの名前は当たらない", args: "s3api get-object-acl --bucket b", hit: false, known: true},
			{name: "configure get", args: "configure get aws_access_key_id", hit: true, known: true},
			{name: "ecr get-login は get-login-password も覆う", args: "ecr get-login-password", hit: true, known: true},
			{name: "書き込みは当たらない", args: "ec2 create-vpc --cidr-block x", hit: false, known: true},
			{name: "rds generate-db-auth-token は当たらない（書き込みの ask）", args: "rds generate-db-auth-token --hostname h", hit: false, known: true},
			{name: "引数の無い configure は当たらない", args: "configure", hit: false, known: true},
			{name: "サービスが字面で決まらない", args: "$SVC get-secret-value", hit: false, known: false},
		})
	})
}

func Test_awsWrite_match(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		runMatchCases(t, awsWrite{}, []matchCase{
			{name: "動詞の接頭辞", args: "ec2 create-vpc --cidr-block x", hit: true, known: true},
			{name: "global option の後ろの動詞", args: "--profile p --region r iam delete-role --role-name r", hit: true, known: true},
			{name: "ハイフンの無い動詞", args: "inspector2 enable --resource-types EC2", hit: true, known: true},
			{name: "サービスで名指した操作は別のサービスに当たらない", args: "logs start-query --log-group-name g", hit: false, known: true},
			{name: "cloudtrail start-query は当たる", args: "cloudtrail start-query --query-statement q", hit: true, known: true},
			{name: "CLI の認証", args: "sso login", hit: true, known: true},
			{name: "サービスで当てる login", args: "login --profile p", hit: true, known: true},
			{name: "引数の無い configure", args: "configure", hit: true, known: true},
			{name: "configure list は当たらない", args: "configure list", hit: false, known: true},
			{name: "configure get は秘密の側で、ここは当たらない", args: "configure get aws_access_key_id", hit: false, known: true},
			{name: "秘密を返す読み取りは当たらない", args: "secretsmanager get-secret-value --secret-id s", hit: false, known: true},
			{name: "読み取り", args: "sts get-caller-identity", hit: false, known: true},
			{name: "s3 cp はこの条件の外", args: "s3 cp f s3://b/k", hit: false, known: true},
			{name: "引数の値の接頭辞は当たらない", args: "logs filter-log-events --filter-pattern delete-y", hit: false, known: true},
			{name: "サービスだけ", args: "s3", hit: false, known: true},
			{name: "global option だけ", args: "--version", hit: false, known: true},
			{name: "サービスが字面で決まらない", args: "$SVC create-x", hit: false, known: false},
			{name: "操作が字面で決まらない", args: "ec2 $OP", hit: false, known: false},
			{name: "global option が字面で決まらない", args: "$P ec2 create-vpc", hit: false, known: false},
		})
	})
}

func Test_matchAWS(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			name      string
			args      string
			hit, know bool
		}{
			{name: "接頭辞", args: "x put-y", hit: true, know: true},
			{name: "名指し", args: "svc op-z", hit: true, know: true},
			{name: "等しいときだけの名指しの続き", args: "svc word-x", hit: false, know: true},
			{name: "操作を問わない下位コマンド", args: "auth anything", hit: true, know: true},
			{name: "引数の無いときだけの下位コマンド", args: "bare", hit: true, know: true},
			{name: "引数の在る bare は当たらない", args: "bare list", hit: false, know: true},
			{name: "空", args: "", hit: false, know: true},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				hit, known := matchAWS(args(tc.args), []string{"put-"}, []awsDenyOp{{svc: "svc", op: "op-"}, {svc: "svc", op: "word", word: true}}, []string{"auth"}, []string{"bare"})
				assert.Equal(t, tc.hit, hit)
				assert.Equal(t, tc.know, known)
			})
		}
	})
}

func Test_awsDebug_match(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		runMatchCases(t, awsDebug{}, []matchCase{
			{name: "前の --debug", args: "--debug s3 ls", hit: true, known: true},
			{name: "後ろの --debug", args: "s3 ls --debug", hit: true, known: true},
			{name: "--cli-input-json は当たらない", args: "ec2 describe-instances --cli-input-json {}", hit: false, known: true},
			{name: "字面で決まらない語があり当たらなければ決まらない", args: "s3 ls $B", hit: false, known: false},
			{name: "字面で決まらない語があっても当たれば決まる", args: "s3 ls $B --debug", hit: true, known: true},
		})
	})
}

func Test_matchAWSArg(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		eq := func(name, _ string, _ Arg) bool { return name == "--x" }
		hit, known := matchAWSArg(args("a --x=1"), eq)
		assert.True(t, hit)
		assert.True(t, known)
		hit, known = matchAWSArg(args("a b"), eq)
		assert.False(t, hit)
		assert.True(t, known)
		hit, known = matchAWSArg(args("a $B"), eq)
		assert.False(t, hit)
		assert.False(t, known)
	})
}

func Test_awsInject_match(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		runMatchCases(t, awsInject{}, []matchCase{
			{name: "--debug は当たらない", args: "--debug s3 ls", hit: false, known: true},
			{name: "--cli-input-json", args: "ec2 describe-instances --cli-input-json {}", hit: true, known: true},
			{name: "--cli-input-yaml= の形", args: "ec2 describe-instances --cli-input-yaml=x", hit: true, known: true},
			{name: "値の file://", args: "ec2 describe-instances --filters file://f.json", hit: true, known: true},
			{name: "= の値の fileb://", args: "kms decrypt --ciphertext-blob=fileb://x", hit: true, known: true},
			{name: "ふつうの読み取り", args: "s3 ls s3://b", hit: false, known: true},
			{name: "字面で決まらない語があり当たらなければ決まらない", args: "s3 ls $B", hit: false, known: false},
			{name: "字面で決まらない語があっても当たれば決まる", args: "s3 ls $B --cli-input-json {}", hit: true, known: true},
		})
	})
}

func Test_s3Upload_match(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		runMatchCases(t, s3Upload{}, []matchCase{
			{name: "cp の upload", args: "s3 cp f.txt s3://b/k", hit: true, known: true},
			{name: "cp の download", args: "s3 cp s3://b/k f.txt", hit: false, known: true},
			{name: "option を前に置いた download", args: "s3 cp --recursive s3://b/k d", hit: false, known: true},
			{name: "sync の upload", args: "s3 sync --delete d s3://b/p", hit: true, known: true},
			{name: "値を取る option の値を位置に数えない", args: "s3 sync s3://b/p d --exclude s3://x", hit: false, known: true},
			{name: "S3 から S3 は書き込み", args: "s3 cp s3://a/k s3://b/k", hit: true, known: true},
			{name: "標準入力からの upload", args: "s3 cp - s3://b/k", hit: true, known: true},
			{name: "global option の後ろ", args: "--profile p s3 cp f s3://b/k", hit: true, known: true},
			{name: "位置の引数が無ければ2つに決まらない", args: "s3 cp --recursive", hit: false, known: false},
			{name: "宛先が字面で決まらない", args: "s3 cp f $DST", hit: false, known: false},
			{name: "global option が字面で決まらない", args: "$P s3 cp f s3://b", hit: false, known: false},
			{name: "下位コマンドが無い", args: "s3", hit: false, known: true},
			{name: "引用された ./ で始まる宛先は手元（download）", args: `s3 sync s3://example/docs ./"$LOCAL_DIR`, hit: false, known: true},
			{name: "接頭辞が s3:// の宛先は upload", args: `s3 cp ./f s3://"$B`, hit: true, known: true},
			{name: "接頭辞が s3:// の途中までなら決まらない", args: `s3 cp ./f s"$X`, hit: false, known: false},
			{name: "値を取る option の値は宛先でない", args: "s3 cp s3://b/k ./d --sse-c-key s3://x", hit: false, known: true},
			{name: "位置の引数が2つに決まらなければ決まらない", args: "s3 cp a b s3://c", hit: false, known: false},
			{name: "値を取る option の別の語の値が語に分かれうるなら決まらない", args: "s3 cp --cli-binary-format $FORMAT s3://example/key ./out", hit: false, known: false},
			{name: "値を取る option の別の語の値が引用で1語なら読み飛ばす", args: `s3 cp --cli-binary-format "$FORMAT s3://example/key ./out`, hit: false, known: true},
			{name: "cp の help は向きを読まない", args: "s3 cp help", hit: false, known: true},
			{name: "sync の help は向きを読まない", args: "s3 sync help", hit: false, known: true},
			{name: "global option の値を取る option を位置に数えない", args: "s3 cp --dryrun --cli-binary-format base64 ./sample s3://example/key", hit: true, known: true},
			{name: "引用で1語に留まる --名前=値 は1語の option", args: `s3 cp --exclude="$P s3://b/k ./d`, hit: false, known: true},
			{name: "引用の無い --名前=値 は語に分かれうるので決まらない", args: "s3 cp --exclude=$P s3://b/k ./d", hit: false, known: false},
			{name: "引用の無い宛先は語に分かれうるので決まらない", args: "s3 sync s3://b/d ./$X", hit: false, known: false},
			{name: "値を取るかが分からない option が字面で決まらなければ決まらない", args: "s3 cp --$OPT s3://b/k ./d", hit: false, known: false},
		})
	})
}
