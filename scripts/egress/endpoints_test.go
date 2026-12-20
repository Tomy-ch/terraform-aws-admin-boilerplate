package main

import (
	"os"
	"testing"

	"terraform-aws-boilerplate/scripts/lib/egressdecl"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// endpointSSOT は class と job だけを持つ宣言に tail（root と type）を続ける。a.yaml:one の許可リストは b1.test / kms.test / s3.test。
func endpointSSOT(t *testing.T, tail string) *ssot {
	t.Helper()
	return mustParse(t, `[class.base]
hosts = ["b1.test"]

[class.aws]
hosts = ["kms.test", "s3.test"]

[job."a.yaml:one"]
classes = ["aws"]

[job."b.yaml:two"]
classes = []

[job."b.yaml:audited"]
egress_policy = "audit"
`+tail)
}

func endpointRepo(t *testing.T, body string) string {
	t.Helper()
	repo := t.TempDir()
	writeFile(t, repo, "r/main.tf", body)
	return repo
}

func openRoot(t *testing.T, dir string) *os.Root {
	t.Helper()
	r, err := os.OpenRoot(dir)
	require.NoError(t, err)
	t.Cleanup(func() { _ = r.Close() })
	return r
}

func terraformRuns(s *ssot) map[string]egressdecl.RootRuns {
	ran := map[string]egressdecl.RootRuns{}
	for _, name := range s.Roots() {
		for _, key := range s.RootJobs(name) {
			if ran[key] == nil {
				ran[key] = egressdecl.RootRuns{}
			}
			ran[key][name] = true
		}
	}
	return ran
}

func Test_ssot_checkEndpoints(t *testing.T) {
	t.Parallel()

	const rootOne = "[root.r]\njobs = [\"a.yaml:one\"]\n"

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("型が呼ぶ宛先がジョブの許可リストにあれば成功する", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, rootOne+"[type.aws_kms_]\nhosts = [\"kms.test\"]\n[type.aws_none]\nhosts = []\n")
			repo := endpointRepo(t, "resource \"aws_kms_key\" \"k\" {}\ndata \"aws_none\" \"n\" {}\n")
			assert.NoError(t, s.checkEndpoints(repo, terraformRuns(s)))
		})

		t.Run("module を辿った root の provider の region と型が呼ぶ宛先の region が一致すれば成功する", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, "[job.\"c.yaml:kms\"]\nextra = [\"kms.ap-northeast-1.amazonaws.com\"]\n"+
				"[root.r]\njobs = [\"c.yaml:kms\"]\n[type.aws_kms_]\nhosts = [\"kms.ap-northeast-1.amazonaws.com\"]\n[type.aws_none]\nhosts = []\n")
			repo := endpointRepo(t, "provider \"aws\" {\n  region = \"ap-northeast-1\"\n}\nmodule \"m\" {\n  source = \"./m\"\n}\ndata \"aws_none\" \"n\" {}\n")
			writeFile(t, repo, "r/m/main.tf", "resource \"aws_kms_key\" \"k\" {}\n")
			assert.NoError(t, s.checkEndpoints(repo, terraformRuns(s)))
		})

		t.Run("ブロックの region 引数の region の宛先を、その型の宛先として認める", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, "[job.\"c.yaml:x\"]\nextra = [\"kms.ap-northeast-1.amazonaws.com\", \"chatbot.us-west-2.amazonaws.com\"]\n"+
				"[root.r]\njobs = [\"c.yaml:x\"]\n[type.aws_kms_]\nhosts = [\"kms.ap-northeast-1.amazonaws.com\"]\n"+
				"[type.aws_chatbot_]\nhosts = [\"chatbot.us-west-2.amazonaws.com\"]\n")
			repo := endpointRepo(t, "provider \"aws\" {\n  region = \"ap-northeast-1\"\n}\nresource \"aws_kms_key\" \"k\" {}\n"+
				"resource \"aws_chatbot_slack_channel_configuration\" \"c\" {\n  region = \"us-west-2\"\n}\n")
			assert.NoError(t, s.checkEndpoints(repo, terraformRuns(s)))
		})

		t.Run("同じ type に当たる型を置く region を合わせて、type の宛先と突き合わせる", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, "[job.\"c.yaml:x\"]\nextra = [\"kms.ap-northeast-1.amazonaws.com\", \"kms.us-west-2.amazonaws.com\"]\n"+
				"[root.r]\njobs = [\"c.yaml:x\"]\n[type.aws_kms_]\nhosts = [\"kms.ap-northeast-1.amazonaws.com\", \"kms.us-west-2.amazonaws.com\"]\n")
			repo := endpointRepo(t, "provider \"aws\" {\n  region = \"ap-northeast-1\"\n}\nresource \"aws_kms_key\" \"k\" {}\n"+
				"resource \"aws_kms_alias\" \"a\" {\n  region = \"us-west-2\"\n}\n")
			assert.NoError(t, s.checkEndpoints(repo, terraformRuns(s)))
		})

		t.Run("root が型を置かない region の宛先は、その root のジョブに求めない", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, "[job.\"c.yaml:x\"]\nextra = [\"kms.ap-northeast-1.amazonaws.com\"]\n"+
				"[job.\"c.yaml:y\"]\nextra = [\"kms.ap-northeast-1.amazonaws.com\", \"kms.us-east-1.amazonaws.com\"]\n"+
				"[root.r]\njobs = [\"c.yaml:x\"]\n[root.\"r/w\"]\njobs = [\"c.yaml:y\"]\n"+
				"[type.aws_kms_]\nhosts = [\"kms.ap-northeast-1.amazonaws.com\", \"kms.us-east-1.amazonaws.com\"]\n")
			repo := endpointRepo(t, "provider \"aws\" {\n  region = \"ap-northeast-1\"\n}\nresource \"aws_kms_key\" \"k\" {}\n")
			writeFile(t, repo, "r/w/main.tf", "provider \"aws\" {\n  region = \"ap-northeast-1\"\n}\nresource \"aws_kms_key\" \"k\" {}\n"+
				"resource \"aws_kms_key\" \"u\" {\n  region = \"us-east-1\"\n}\n")
			assert.NoError(t, s.checkEndpoints(repo, terraformRuns(s)))
		})

		t.Run("global の宛先は、provider の region が別でも呼ぶ宛先として数える", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, "[job.\"c.yaml:x\"]\nextra = [\"organizations.us-east-1.amazonaws.com\"]\n"+
				"[root.r]\njobs = [\"c.yaml:x\"]\n[type.aws_organizations_]\nhosts = [\"organizations.us-east-1.amazonaws.com\"]\n")
			repo := endpointRepo(t, "provider \"aws\" {\n  region = \"ap-northeast-1\"\n}\nresource \"aws_organizations_account\" \"a\" {}\n")
			assert.NoError(t, s.checkEndpoints(repo, terraformRuns(s)))
		})

		t.Run("lock の解除だけで root に触れるジョブには、型が呼ぶ宛先を求めない", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, "[root.r]\njobs = [\"a.yaml:one\", \"b.yaml:two\"]\n[type.aws_kms_]\nhosts = [\"kms.test\"]\n")
			repo := endpointRepo(t, "resource \"aws_kms_key\" \"k\" {}\n")
			ran := map[string]egressdecl.RootRuns{"a.yaml:one": {"r": true}, "b.yaml:two": {"r": false}}
			assert.NoError(t, s.checkEndpoints(repo, ran))
		})

		t.Run("base の宛先もジョブの許可リストとして数える", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, "[root.r]\njobs = [\"a.yaml:one\", \"b.yaml:two\"]\n[type.aws_sts_]\nhosts = [\"b1.test\"]\n")
			repo := endpointRepo(t, "data \"aws_sts_x\" \"c\" {}\n")
			assert.NoError(t, s.checkEndpoints(repo, terraformRuns(s)))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("root が 1 件も無ければ弾く", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, "")
			require.ErrorIs(t, s.checkEndpoints(t.TempDir(), terraformRuns(s)), errNoRoots)
		})

		t.Run("ジョブを持たない root を弾く", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, "[root.r]\njobs = []\n[type.aws_kms_]\nhosts = [\"kms.test\"]\n")
			repo := endpointRepo(t, "resource \"aws_kms_key\" \"k\" {}\n")
			require.ErrorIs(t, s.checkEndpoints(repo, terraformRuns(s)), errRootNoJobs)
		})

		t.Run("名指すジョブのどれもが lock の解除だけで触れる root を弾く", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, rootOne+"[type.aws_kms_]\nhosts = [\"kms.test\"]\n")
			repo := endpointRepo(t, "resource \"aws_kms_key\" \"k\" {}\n")
			err := s.checkEndpoints(repo, map[string]egressdecl.RootRuns{"a.yaml:one": {"r": false}})
			require.ErrorIs(t, err, errRootNoTerraform)
			assert.Contains(t, err.Error(), "r")
		})

		t.Run("lock の解除の入口とともに plan / apply の入口も呼ぶジョブに、型が呼ぶ宛先が無ければ弾く", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, "[root.r]\njobs = [\"a.yaml:one\", \"b.yaml:two\"]\n[type.aws_kms_]\nhosts = [\"kms.test\"]\n")
			repo := endpointRepo(t, "resource \"aws_kms_key\" \"k\" {}\n")
			err := s.checkEndpoints(repo, map[string]egressdecl.RootRuns{"a.yaml:one": {"r": true}, "b.yaml:two": {"r": true}})
			require.ErrorIs(t, err, errEndpointMissing)
			assert.Contains(t, err.Error(), "kms.test → b.yaml:two")
		})

		t.Run("型が 1 件も無い root を弾く", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, rootOne)
			repo := endpointRepo(t, "locals {\n  a = 1\n}\n")
			require.ErrorIs(t, s.checkEndpoints(repo, terraformRuns(s)), egressdecl.ErrNoTypes)
		})

		t.Run("root のディレクトリが無ければ弾く", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, rootOne)
			require.ErrorIs(t, s.checkEndpoints(t.TempDir(), terraformRuns(s)), egressdecl.ErrNoTerraform)
		})

		t.Run("どの type にも当たらない型を弾く", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, rootOne+"[type.aws_kms_]\nhosts = [\"kms.test\"]\n")
			repo := endpointRepo(t, "resource \"aws_kms_key\" \"k\" {}\nresource \"aws_dynamodb_table\" \"t\" {}\n")
			err := s.checkEndpoints(repo, terraformRuns(s))
			require.ErrorIs(t, err, egressdecl.ErrTypeUnmapped)
			assert.Contains(t, err.Error(), "aws_dynamodb_table")
		})

		t.Run("型が呼ぶ宛先がジョブの許可リストに無ければ弾く", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, rootOne+"[type.aws_kms_]\nhosts = [\"kms.test\", \"kms-fips.test\"]\n")
			repo := endpointRepo(t, "resource \"aws_kms_key\" \"k\" {}\n")
			err := s.checkEndpoints(repo, terraformRuns(s))
			require.ErrorIs(t, err, errEndpointMissing)
			assert.Contains(t, err.Error(), "kms-fips.test")
		})

		t.Run("どの root の型にも当たらない type を弾く", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, rootOne+"[type.aws_kms_]\nhosts = [\"kms.test\"]\n[type.aws_s3_]\nhosts = [\"s3.test\"]\n")
			repo := endpointRepo(t, "resource \"aws_kms_key\" \"k\" {}\n")
			err := s.checkEndpoints(repo, terraformRuns(s))
			require.ErrorIs(t, err, errTypeOrphan)
			assert.Contains(t, err.Error(), "aws_s3_")
		})

		t.Run("type の宛先を許すジョブが root に名指されていなければ弾く", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, "[root.r]\njobs = [\"b.yaml:two\"]\n[type.aws_sts_]\nhosts = [\"b1.test\"]\n")
			repo := endpointRepo(t, "data \"aws_sts_x\" \"c\" {}\n")
			err := s.checkEndpoints(repo, terraformRuns(s))
			require.ErrorIs(t, err, errJobNoRoot)
			assert.Contains(t, err.Error(), "a.yaml:one")
		})

		t.Run("型が呼ぶ宛先の region が root の provider の region に無ければ弾く", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, "[job.\"c.yaml:kms\"]\nextra = [\"kms.ap-northeast-1.amazonaws.com\"]\n"+
				"[root.r]\njobs = [\"c.yaml:kms\"]\n[type.aws_kms_]\nhosts = [\"kms.ap-northeast-1.amazonaws.com\"]\n")
			repo := endpointRepo(t, "provider \"aws\" {\n  region = \"us-east-1\"\n}\nresource \"aws_kms_key\" \"k\" {}\n")
			err := s.checkEndpoints(repo, terraformRuns(s))
			require.ErrorIs(t, err, egressdecl.ErrRegionMismatch)
			assert.Contains(t, err.Error(), "root r")
		})

		t.Run("ブロックの region 引数の region に宛先が無ければ弾く", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, "[job.\"c.yaml:x\"]\nextra = [\"chatbot.ap-northeast-1.amazonaws.com\"]\n"+
				"[root.r]\njobs = [\"c.yaml:x\"]\n[type.aws_chatbot_]\nhosts = [\"chatbot.ap-northeast-1.amazonaws.com\"]\n")
			repo := endpointRepo(t, "provider \"aws\" {\n  region = \"ap-northeast-1\"\n}\n"+
				"resource \"aws_chatbot_slack_channel_configuration\" \"c\" {\n  region = \"us-west-2\"\n}\n")
			err := s.checkEndpoints(repo, terraformRuns(s))
			require.ErrorIs(t, err, egressdecl.ErrRegionMismatch)
			assert.Contains(t, err.Error(), "aws_chatbot_: us-west-2 の宛先がありません")
		})

		t.Run("同じ type に当たる別の型を置く region に宛先が無ければ弾く", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, "[job.\"c.yaml:x\"]\nextra = [\"kms.ap-northeast-1.amazonaws.com\"]\n"+
				"[root.r]\njobs = [\"c.yaml:x\"]\n[type.aws_kms_]\nhosts = [\"kms.ap-northeast-1.amazonaws.com\"]\n")
			repo := endpointRepo(t, "provider \"aws\" {\n  region = \"ap-northeast-1\"\n}\nresource \"aws_kms_key\" \"k\" {}\n"+
				"resource \"aws_kms_alias\" \"a\" {\n  region = \"us-west-2\"\n}\n")
			err := s.checkEndpoints(repo, terraformRuns(s))
			require.ErrorIs(t, err, egressdecl.ErrRegionMismatch)
			assert.Contains(t, err.Error(), "aws_kms_: us-west-2 の宛先がありません")
		})

		t.Run("root が型を置く region の宛先がジョブの許可リストに無ければ弾く", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, "[job.\"c.yaml:x\"]\nextra = [\"kms.ap-northeast-1.amazonaws.com\"]\n"+
				"[root.r]\njobs = [\"c.yaml:x\"]\n[type.aws_kms_]\nhosts = [\"kms.ap-northeast-1.amazonaws.com\", \"kms.us-east-1.amazonaws.com\"]\n")
			repo := endpointRepo(t, "provider \"aws\" {\n  region = \"ap-northeast-1\"\n}\nresource \"aws_kms_key\" \"k\" {}\n"+
				"resource \"aws_kms_key\" \"u\" {\n  region = \"us-east-1\"\n}\n")
			err := s.checkEndpoints(repo, terraformRuns(s))
			require.ErrorIs(t, err, errEndpointMissing)
			assert.Contains(t, err.Error(), "kms.us-east-1.amazonaws.com → c.yaml:x")
		})

		t.Run("どの root も型を置かない region の宛先を弾く", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, "[job.\"c.yaml:x\"]\nextra = [\"kms.ap-northeast-1.amazonaws.com\", \"kms.us-east-1.amazonaws.com\"]\n"+
				"[root.r]\njobs = [\"c.yaml:x\"]\n[type.aws_kms_]\nhosts = [\"kms.ap-northeast-1.amazonaws.com\", \"kms.us-east-1.amazonaws.com\"]\n")
			repo := endpointRepo(t, "provider \"aws\" {\n  region = \"ap-northeast-1\"\n}\nresource \"aws_kms_key\" \"k\" {}\n")
			err := s.checkEndpoints(repo, terraformRuns(s))
			require.ErrorIs(t, err, errHostUnplaced)
			assert.Contains(t, err.Error(), "aws_kms_: kms.us-east-1.amazonaws.com")
		})

		t.Run("2 つの root の和集合にも無い region の宛先を弾く", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, "[job.\"c.yaml:x\"]\nextra = [\"kms.ap-northeast-1.amazonaws.com\", \"kms.us-east-1.amazonaws.com\", \"kms.us-west-2.amazonaws.com\"]\n"+
				"[root.r]\njobs = [\"c.yaml:x\"]\n[root.\"r/w\"]\njobs = [\"c.yaml:x\"]\n"+
				"[type.aws_kms_]\nhosts = [\"kms.ap-northeast-1.amazonaws.com\", \"kms.us-east-1.amazonaws.com\", \"kms.us-west-2.amazonaws.com\"]\n")
			repo := endpointRepo(t, "provider \"aws\" {\n  region = \"ap-northeast-1\"\n}\nresource \"aws_kms_key\" \"k\" {}\n")
			writeFile(t, repo, "r/w/main.tf", "provider \"aws\" {\n  region = \"us-west-2\"\n}\nresource \"aws_kms_key\" \"k\" {}\n")
			err := s.checkEndpoints(repo, terraformRuns(s))
			require.ErrorIs(t, err, errHostUnplaced)
			assert.Contains(t, err.Error(), "aws_kms_: kms.us-east-1.amazonaws.com")
		})

		t.Run("どの root も使わない type は、宛先ではなく type の残存として弾く", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, "[job.\"c.yaml:x\"]\nextra = [\"kms.ap-northeast-1.amazonaws.com\", \"sns.us-east-1.amazonaws.com\"]\n"+
				"[root.r]\njobs = [\"c.yaml:x\"]\n[type.aws_kms_]\nhosts = [\"kms.ap-northeast-1.amazonaws.com\"]\n[type.aws_sns_]\nhosts = [\"sns.us-east-1.amazonaws.com\"]\n")
			repo := endpointRepo(t, "provider \"aws\" {\n  region = \"ap-northeast-1\"\n}\nresource \"aws_kms_key\" \"k\" {}\n")
			err := s.checkEndpoints(repo, terraformRuns(s))
			require.ErrorIs(t, err, errTypeOrphan)
			assert.NotErrorIs(t, err, errHostUnplaced)
		})

		t.Run("ブロックの region 引数がリテラルでなければ弾く", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, rootOne+"[type.aws_chatbot_]\nhosts = [\"kms.test\"]\n")
			repo := endpointRepo(t, "resource \"aws_chatbot_slack_channel_configuration\" \"c\" {\n  region = var.region\n}\n")
			require.ErrorIs(t, s.checkEndpoints(repo, terraformRuns(s)), egressdecl.ErrBlockRegion)
		})
	})
}

func Test_ssot_requireRoots(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("type の宛先を許すジョブがすべて root に名指されていれば成功する", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, "[root.r]\njobs = [\"a.yaml:one\"]\n[type.aws_kms_]\nhosts = [\"kms.test\"]\n")
			assert.NoError(t, s.requireRoots(nil))
		})

		t.Run("type の宛先を許さないジョブと audit のジョブは名指されなくてよい", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, "[root.r]\njobs = [\"a.yaml:one\"]\n[type.aws_kms_]\nhosts = [\"kms.test\"]\n")
			assert.NotContains(t, s.RootJobs("r"), "b.yaml:two")
			assert.NotContains(t, s.RootJobs("r"), "b.yaml:audited")
			assert.NoError(t, s.requireRoots(nil))
		})

		t.Run("root に触れない入口だけを呼ぶジョブは、type の宛先を許しても名指されなくてよい", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, "[root.r]\njobs = [\"b.yaml:two\"]\n[type.aws_kms_]\nhosts = [\"kms.test\"]\n")
			assert.NoError(t, s.requireRoots(map[string]egressdecl.RootRuns{"a.yaml:one": {}}))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("type の宛先を許すジョブが root に名指されていなければ弾く", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, "[root.r]\njobs = [\"b.yaml:two\"]\n[type.aws_kms_]\nhosts = [\"kms.test\"]\n")
			err := s.requireRoots(nil)
			require.ErrorIs(t, err, errJobNoRoot)
			assert.Contains(t, err.Error(), "a.yaml:one")
		})

		t.Run("root に触れる入口も呼ぶジョブは、名指されていなければ弾く", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, "[root.r]\njobs = [\"b.yaml:two\"]\n[type.aws_kms_]\nhosts = [\"kms.test\"]\n")
			err := s.requireRoots(map[string]egressdecl.RootRuns{"a.yaml:one": {"env/t": false}})
			require.ErrorIs(t, err, errJobNoRoot)
			assert.Contains(t, err.Error(), "a.yaml:one")
		})

		t.Run("wildcard で type の宛先を覆うジョブも名指しの対象になる", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, "[job.\"c.yaml:wide\"]\nextra = [\"*.ex.test\"]\n[root.r]\njobs = [\"a.yaml:one\"]\n[type.aws_kms_]\nhosts = [\"kms.ex.test\"]\n")
			err := s.requireRoots(nil)
			require.ErrorIs(t, err, errJobNoRoot)
			assert.Contains(t, err.Error(), "c.yaml:wide")
		})

		t.Run("base の宛先を type が要るなら全ジョブが名指しの対象になる", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, "[root.r]\njobs = [\"a.yaml:one\"]\n[type.aws_sts_]\nhosts = [\"b1.test\"]\n")
			require.ErrorIs(t, s.requireRoots(nil), errJobNoRoot)
		})
	})
}

func Test_ssot_requireHosts(t *testing.T) {
	t.Parallel()

	s := endpointSSOT(t, "")

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("すべてのジョブが宛先を持てば成功する", func(t *testing.T) {
			t.Parallel()
			assert.NoError(t, s.requireHosts([]string{"a.yaml:one"}, []string{"kms.test", "b1.test"}))
		})

		t.Run("audit のジョブは見ない", func(t *testing.T) {
			t.Parallel()
			assert.NoError(t, s.requireHosts([]string{"b.yaml:audited"}, []string{"kms.test"}))
		})

		t.Run("wildcard で宛先を覆うジョブは宛先を持つとみなす", func(t *testing.T) {
			t.Parallel()
			w := endpointSSOT(t, "[job.\"c.yaml:wide\"]\nextra = [\"*.ex.test\"]\n")
			assert.NoError(t, w.requireHosts([]string{"c.yaml:wide"}, []string{"kms.ex.test"}))
		})

		t.Run("宛先が空なら何も要らない", func(t *testing.T) {
			t.Parallel()
			assert.NoError(t, s.requireHosts([]string{"b.yaml:two"}, nil))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("1 つのジョブでも宛先を欠けば弾く", func(t *testing.T) {
			t.Parallel()
			err := s.requireHosts([]string{"a.yaml:one", "b.yaml:two"}, []string{"kms.test"})
			require.ErrorIs(t, err, errEndpointMissing)
			assert.Contains(t, err.Error(), "b.yaml:two")
		})
	})
}
