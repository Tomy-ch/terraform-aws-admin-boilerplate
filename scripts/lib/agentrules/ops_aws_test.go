package agentrules

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func Test_awsDenyStatic(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		got := awsDenyStatic()

		t.Run("動詞は1形、名指しの操作・サービス・引数の無い形は global option の有無の2形", func(t *testing.T) {
			t.Parallel()
			assert.Len(t, got, len(awsDenyVerbs)+2*(len(awsDenyOps)+len(awsDenyServices)+len(awsDenyBare)))
			assert.Contains(t, got, "aws * create-*")
			assert.Contains(t, got, "aws * enable*")
			assert.Contains(t, got, "aws secretsmanager get-secret-value*")
			assert.Contains(t, got, "aws * secretsmanager get-secret-value*")
			assert.Contains(t, got, "aws login*")
			assert.Contains(t, got, "aws * login*")
			assert.Contains(t, got, "aws configure")
			assert.Contains(t, got, "aws * configure")
		})

		t.Run("操作の名前と等しいときだけ止める操作は、末尾を空白 + * にする", func(t *testing.T) {
			t.Parallel()
			assert.Contains(t, got, "aws s3api get-object *")
			assert.Contains(t, got, "aws * s3api get-object *")
			assert.NotContains(t, got, "aws * s3api get-object*")
		})

		t.Run("向きで決まる s3 cp・sync は静的な規則に出さない", func(t *testing.T) {
			t.Parallel()
			for _, r := range got {
				assert.NotContains(t, r, "s3 cp")
				assert.NotContains(t, r, "s3 sync")
			}
		})

		t.Run("数は所有者に見せた一覧（動詞 73・名指し 141・CLI の4つ）のとおり", func(t *testing.T) {
			t.Parallel()
			assert.Len(t, awsDenyVerbs, 73)
			assert.Len(t, awsDenyOps, 141)
			assert.Len(t, awsDenyServices, 2)
			assert.Len(t, awsDenyBare, 1)
		})
	})
}

func Test_awsDenied_match(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		runMatchCases(t, awsDenied{}, []matchCase{
			{name: "動詞の接頭辞", args: "ec2 create-vpc --cidr-block x", hit: true, known: true},
			{name: "global option の後ろの動詞", args: "--profile p --region r iam delete-role --role-name r", hit: true, known: true},
			{name: "ハイフンの無い動詞", args: "inspector2 enable --resource-types EC2", hit: true, known: true},
			{name: "名指しの操作", args: "secretsmanager get-secret-value --secret-id s", hit: true, known: true},
			{name: "名指しの操作の接頭辞", args: "ssm get-parameters-by-path --path /x", hit: true, known: true},
			{name: "等しいときだけの操作", args: "s3api get-object --bucket b", hit: true, known: true},
			{name: "等しいときだけの操作の続きの名前は当たらない", args: "s3api get-object-acl --bucket b", hit: false, known: true},
			{name: "サービスで名指した操作は別のサービスに当たらない", args: "logs start-query --log-group-name g", hit: false, known: true},
			{name: "cloudtrail start-query は当たる", args: "cloudtrail start-query --query-statement q", hit: true, known: true},
			{name: "CLI の認証", args: "sso login", hit: true, known: true},
			{name: "サービスで止める login", args: "login --profile p", hit: true, known: true},
			{name: "引数の無い configure", args: "configure", hit: true, known: true},
			{name: "configure list は当たらない", args: "configure list", hit: false, known: true},
			{name: "configure get は当たる", args: "configure get aws_access_key_id", hit: true, known: true},
			{name: "読み取り", args: "sts get-caller-identity", hit: false, known: true},
			{name: "s3 cp はこの条件の外", args: "s3 cp f s3://b/k", hit: false, known: true},
			{name: "引数の値の接頭辞は当たらない（静的な規則より狭い）", args: "logs filter-log-events --filter-pattern delete-y", hit: false, known: true},
			{name: "サービスだけ", args: "s3", hit: false, known: true},
			{name: "global option だけ", args: "--version", hit: false, known: true},
			{name: "サービスが字面で決まらない", args: "$SVC create-x", hit: false, known: false},
			{name: "操作が字面で決まらない", args: "ec2 $OP", hit: false, known: false},
			{name: "global option が字面で決まらない", args: "$P ec2 create-vpc", hit: false, known: false},
		})
	})
}

func Test_awsInject_match(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		runMatchCases(t, awsInject{}, []matchCase{
			{name: "前の --debug", args: "--debug s3 ls", hit: true, known: true},
			{name: "後ろの --debug", args: "s3 ls --debug", hit: true, known: true},
			{name: "--cli-input-json", args: "ec2 describe-instances --cli-input-json {}", hit: true, known: true},
			{name: "--cli-input-yaml= の形", args: "ec2 describe-instances --cli-input-yaml=x", hit: true, known: true},
			{name: "値の file://", args: "ec2 describe-instances --filters file://f.json", hit: true, known: true},
			{name: "= の値の fileb://", args: "kms decrypt --ciphertext-blob=fileb://x", hit: true, known: true},
			{name: "ふつうの読み取り", args: "s3 ls s3://b", hit: false, known: true},
			{name: "字面で決まらない語があり当たらなければ決まらない", args: "s3 ls $B", hit: false, known: false},
			{name: "字面で決まらない語があっても当たれば決まる", args: "s3 ls $B --debug", hit: true, known: true},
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
