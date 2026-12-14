package main

import (
	"bytes"
	"path"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	dvMainTF = `module "default_regions" {
	source = "../../modules/default-regions"

	home_region = data.aws_region.current.region
}

module "regional_controls" {
	source = "./internal/regional-controls"

	regions = module.default_regions.by_partition[data.aws_partition.current.partition]
}
`
	dvVpc         = "vpc-0123456789abcdef0"
	dvIgw         = "igw-0123456789abcdef0"
	dvSubnetA     = "subnet-0aaaaaaaaaaaaaaa1"
	dvSubnetB     = "subnet-0bbbbbbbbbbbbbbb2"
	describeVpcs  = "ec2 describe-vpcs --filters Name=is-default,Values=true"
	dvByVpc       = "Name=vpc-id,Values=" + dvVpc
	dvSubnetsRead = "ec2 describe-subnets --filters " + dvByVpc
	dvIgwRead     = "ec2 describe-internet-gateways --filters Name=attachment.vpc-id,Values=" + dvVpc
	dvMainRead    = "ec2 describe-route-tables --filters " + dvByVpc + " Name=association.main,Values=true"
	dvDeleteVpc   = "ec2 delete-vpc --vpc-id " + dvVpc
)

func dvFiles() map[string]string {
	return map[string]string{
		path.Join(testUsecase, abVariablesFile): abVariablesTF,
		path.Join(testUsecase, abMainFile):      dvMainTF,
		abRegionsPath:                           abRegionsTF,
	}
}

func dvOptions() options {
	return abOptions(dvFiles())
}

// dvClean は、依存の無い既定の VPC（既定の subnet 2つ、IGW 1つ、main の経路表は local と IGW への既定の経路）の読み取り。
func dvClean() map[string]awsResult {
	m := map[string]awsResult{
		describeVpcs:  ok(`{"Vpcs":[{"VpcId":"` + dvVpc + `"}]}`),
		dvSubnetsRead: ok(`{"Subnets":[{"SubnetId":"` + dvSubnetA + `","DefaultForAz":true},{"SubnetId":"` + dvSubnetB + `","DefaultForAz":true}]}`),
		dvIgwRead:     ok(`{"InternetGateways":[{"InternetGatewayId":"` + dvIgw + `"}]}`),
		dvMainRead:    ok(`{"RouteTables":[{"Routes":[{"DestinationCidrBlock":"172.31.0.0/16","GatewayId":"local"},{"DestinationCidrBlock":"0.0.0.0/0","GatewayId":"` + dvIgw + `"}]}]}`),
	}

	for _, q := range dependencyQueries(dvVpc) {
		m[strings.Join(q.args, " ")] = ok(`{"` + q.key + `":[]}`)
	}

	return m
}

func dvMerge(m map[string]awsResult, extra map[string]awsResult) map[string]awsResult {
	out := map[string]awsResult{}

	for k, v := range m {
		out[k] = v
	}

	for k, v := range extra {
		out[k] = v
	}

	return out
}

func dvQuery(t *testing.T, what string) string {
	t.Helper()

	for _, q := range dependencyQueries(dvVpc) {
		if q.what == what {
			return strings.Join(q.args, " ")
		}
	}

	t.Fatalf("依存の読み取り %s がありません", what)

	return ""
}

// dvWrites は、dvClean の既定の VPC を消す書き込みの引数の列（順）。
func dvWrites() []string {
	return []string{
		"ec2 delete-subnet --subnet-id " + dvSubnetA,
		"ec2 delete-subnet --subnet-id " + dvSubnetB,
		"ec2 detach-internet-gateway --internet-gateway-id " + dvIgw + " --vpc-id " + dvVpc,
		"ec2 delete-internet-gateway --internet-gateway-id " + dvIgw,
		dvDeleteVpc,
	}
}

func writesOf(f *fakeAWS) []string {
	var out []string

	for _, c := range f.calls {
		b := stripCommon(c)
		if !isRead(nil, b) {
			out = append(out, strings.Join(b, " "))
		}
	}

	return out
}

func Test_readDefaultVpcRegions(t *testing.T) {
	t.Parallel()

	t.Run("regional_controls の regions が引く集合の、partition のリージョンを整列して返す", func(t *testing.T) {
		t.Parallel()

		got, err := readDefaultVpcRegions(dvOptions(), "aws")
		require.NoError(t, err)
		assert.Equal(t, []string{"ap-northeast-1", "us-east-1"}, got)
	})

	t.Run("集合に無い partition なら errDeclShape", func(t *testing.T) {
		t.Parallel()

		_, err := readDefaultVpcRegions(dvOptions(), "aws-cn")
		require.ErrorIs(t, err, errDeclShape)
	})

	t.Run("regional_controls の module が無ければ errDeclShape", func(t *testing.T) {
		t.Parallel()

		_, err := readDefaultVpcRegions(abOptions(abFiles()), "aws")
		require.ErrorIs(t, err, errDeclShape)
	})

	t.Run("variable env の許さない env なら errEnvName", func(t *testing.T) {
		t.Parallel()

		o := dvOptions()
		o.env = "qa"
		_, err := readDefaultVpcRegions(o, "aws")
		require.ErrorIs(t, err, errEnvName)
	})
}

func Test_readDefaultVpc(t *testing.T) {
	t.Parallel()

	t.Run("既定の VPC が無ければ vpc が空で、依存を読まない", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{describeVpcs: ok(`{"Vpcs":[]}`)})
		got, err := readDefaultVpc(testClient(f), testRegion)
		require.NoError(t, err)
		assert.Equal(t, defaultVpc{region: testRegion}, got)
		assert.Len(t, f.calls, 1)
	})

	t.Run("依存の無い既定の VPC なら、消す subnet と IGW を返し、blockers が空", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, dvClean())
		got, err := readDefaultVpc(testClient(f), testRegion)
		require.NoError(t, err)
		assert.Equal(t, defaultVpc{region: testRegion, vpc: dvVpc, subnets: []string{dvSubnetA, dvSubnetB}, igw: dvIgw}, got)
	})

	t.Run("依存のそれぞれを数えて blockers に足す", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, dvMerge(dvClean(), map[string]awsResult{
			dvQuery(t, "ENI"):                  ok(`{"NetworkInterfaces":[{},{}]}`),
			dvQuery(t, "instance"):             ok(`{"Reservations":[{"Instances":[{},{}]},{"Instances":[{}]}]}`),
			dvQuery(t, "VPC endpoint"):         ok(`{"VpcEndpoints":[{"State":"available"},{"State":"deleted"}]}`),
			dvQuery(t, "peering（要求側）"):         ok(`{"VpcPeeringConnections":[{"Status":{"Code":"active"}},{"Status":{"Code":"deleted"}}]}`),
			dvQuery(t, "既定でない security group"): ok(`{"SecurityGroups":[{"GroupName":"default"},{"GroupName":"app"}]}`),
			dvSubnetsRead:                      ok(`{"Subnets":[{"SubnetId":"` + dvSubnetA + `","DefaultForAz":true},{"SubnetId":"subnet-0ccccccccccccccc3","DefaultForAz":false}]}`),
			dvMainRead:                         ok(`{"RouteTables":[{"Routes":[{"GatewayId":"local"},{"DestinationCidrBlock":"10.0.0.0/8","GatewayId":"tgw-0123"}]}]}`),
		}))
		got, err := readDefaultVpc(testClient(f), testRegion)
		require.NoError(t, err)
		assert.Equal(t, []string{
			"既定でない subnet 1", "ENI 2", "instance 3", "VPC endpoint 1", "peering（要求側） 1", "既定でない security group 1",
			"main の経路表の、local と既定の経路のほかの経路 1",
		}, got.blockers)
		assert.False(t, got.deletable())
	})

	t.Run("IGW が2つなら blockers に足し、消す IGW を持たない", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, dvMerge(dvClean(), map[string]awsResult{
			dvIgwRead: ok(`{"InternetGateways":[{"InternetGatewayId":"` + dvIgw + `"},{"InternetGatewayId":"igw-0222"}]}`),
		}))
		got, err := readDefaultVpc(testClient(f), testRegion)
		require.NoError(t, err)
		assert.Empty(t, got.igw)
		assert.Contains(t, got.blockers, "IGW（1つでないか ID が読めない） 2")
	})

	t.Run("既定の VPC が2つなら errAWSResponse", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{describeVpcs: ok(`{"Vpcs":[{"VpcId":"vpc-1"},{"VpcId":"vpc-2"}]}`)})
		_, err := readDefaultVpc(testClient(f), testRegion)
		require.ErrorIs(t, err, errAWSResponse)
	})

	t.Run("Vpcs の無い応答は、無いと読まずに errAWSResponse", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{describeVpcs: ok(`{}`)})
		_, err := readDefaultVpc(testClient(f), testRegion)
		require.ErrorIs(t, err, errAWSResponse)
	})

	t.Run("拒否は、無いと読まずに errAWSFailed", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{describeVpcs: fail(t, "An error occurred (UnauthorizedOperation) with an explicit deny")})
		_, err := readDefaultVpc(testClient(f), testRegion)
		require.ErrorIs(t, err, errAWSFailed)
	})

	t.Run("依存の読み取りの拒否は errAWSFailed", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, dvMerge(dvClean(), map[string]awsResult{dvQuery(t, "ENI"): fail(t, "An error occurred (UnauthorizedOperation)")}))
		_, err := readDefaultVpc(testClient(f), testRegion)
		require.ErrorIs(t, err, errAWSFailed)
	})
}

func Test_defaultVpc_deletable(t *testing.T) {
	t.Parallel()

	t.Run("既定の VPC が在り依存が無ければ真", func(t *testing.T) {
		t.Parallel()
		assert.True(t, defaultVpc{vpc: dvVpc}.deletable())
	})

	t.Run("既定の VPC が無ければ偽", func(t *testing.T) {
		t.Parallel()
		assert.False(t, defaultVpc{}.deletable())
	})

	t.Run("依存が在れば偽", func(t *testing.T) {
		t.Parallel()
		assert.False(t, defaultVpc{vpc: dvVpc, blockers: []string{"ENI 1"}}.deletable())
	})
}

func Test_defaultVpc_count(t *testing.T) {
	t.Parallel()

	t.Run("正の数なら名前と数を足し、0 なら足さない", func(t *testing.T) {
		t.Parallel()

		d := defaultVpc{}
		d.count(0, "ENI")
		d.count(2, "instance")
		assert.Equal(t, []string{"instance 2"}, d.blockers)
	})
}

func Test_dependencyQueries(t *testing.T) {
	t.Parallel()

	t.Run("どの読み取りも vpc の ID で限り、名前が重ならない", func(t *testing.T) {
		t.Parallel()

		seen := map[string]bool{}

		for _, q := range dependencyQueries(dvVpc) {
			assert.Contains(t, strings.Join(q.args, " "), dvVpc, q.what)
			assert.False(t, seen[q.what], q.what)
			assert.True(t, isRead(nil, q.args), q.what)
			seen[q.what] = true
		}

		assert.Len(t, seen, 9)
	})
}

func Test_countItems(t *testing.T) {
	t.Parallel()

	q := dependencyQuery{what: "x", args: []string{"ec2", "describe-vpc-endpoints"}, key: "VpcEndpoints", field: "State", skip: []string{"deleted"}}

	t.Run("skip に当たる要素を数えない", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{"ec2 describe-vpc-endpoints": ok(`{"VpcEndpoints":[{"State":"available"},{"State":"deleted"},{}]}`)})
		n, err := countItems(testClient(f), testRegion, q)
		require.NoError(t, err)
		assert.Equal(t, 2, n)
	})

	t.Run("Reservations は中の Instances を数える", func(t *testing.T) {
		t.Parallel()

		r := dependencyQuery{what: "i", args: []string{"ec2", "describe-instances"}, key: "Reservations"}
		f := newFakeAWS(t, map[string]awsResult{"ec2 describe-instances": ok(`{"Reservations":[{"Instances":[{},{}]},{"Instances":[]}]}`)})
		n, err := countItems(testClient(f), testRegion, r)
		require.NoError(t, err)
		assert.Equal(t, 2, n)
	})

	t.Run("配列の無い応答は、0 と読まずに errAWSResponse", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{"ec2 describe-vpc-endpoints": ok(`{}`)})
		_, err := countItems(testClient(f), testRegion, q)
		require.ErrorIs(t, err, errAWSResponse)
	})

	t.Run("object でない要素は errAWSResponse", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{"ec2 describe-vpc-endpoints": ok(`{"VpcEndpoints":["x"]}`)})
		_, err := countItems(testClient(f), testRegion, q)
		require.ErrorIs(t, err, errAWSResponse)
	})

	t.Run("Instances の無い Reservations は errAWSResponse", func(t *testing.T) {
		t.Parallel()

		r := dependencyQuery{what: "i", args: []string{"ec2", "describe-instances"}, key: "Reservations"}
		f := newFakeAWS(t, map[string]awsResult{"ec2 describe-instances": ok(`{"Reservations":[{}]}`)})
		_, err := countItems(testClient(f), testRegion, r)
		require.ErrorIs(t, err, errAWSResponse)
	})
}

func Test_nestedString(t *testing.T) {
	t.Parallel()

	m := map[string]any{"Status": map[string]any{"Code": "active"}, "State": "deleted", "N": 1.0}

	t.Run("点で区切った field の文字列を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "active", nestedString(m, "Status.Code"))
		assert.Equal(t, "deleted", nestedString(m, "State"))
	})

	t.Run("無いか文字列でなければ空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, nestedString(m, "Status.Missing"))
		assert.Empty(t, nestedString(m, "State.Code"))
		assert.Empty(t, nestedString(m, "N"))
	})
}

func Test_extraMainRoutes(t *testing.T) {
	t.Parallel()

	t.Run("local と IGW への既定の経路だけなら 0", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, dvClean())
		n, err := extraMainRoutes(testClient(f), testRegion, dvVpc, dvIgw)
		require.NoError(t, err)
		assert.Zero(t, n)
	})

	t.Run("ほかの宛先か、IGW の無いときの既定の経路は数える", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{dvMainRead: ok(`{"RouteTables":[{"Routes":[{"GatewayId":"local"},{"DestinationCidrBlock":"0.0.0.0/0","GatewayId":"` + dvIgw + `"},{"DestinationIpv6CidrBlock":"::/0","GatewayId":"` + dvIgw + `"}]}]}`)})
		n, err := extraMainRoutes(testClient(f), testRegion, dvVpc, "")
		require.NoError(t, err)
		assert.Equal(t, 2, n)
	})

	t.Run("main の経路表が1つでなければ errAWSResponse", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{dvMainRead: ok(`{"RouteTables":[]}`)})
		_, err := extraMainRoutes(testClient(f), testRegion, dvVpc, dvIgw)
		require.ErrorIs(t, err, errAWSResponse)
	})
}

func Test_describeDefaultVpc(t *testing.T) {
	t.Parallel()

	t.Run("無い・書かない・消すを出す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "無い", describeDefaultVpc(defaultVpc{}))
		assert.Equal(t, "書かない（ENI 1、instance 2）", describeDefaultVpc(defaultVpc{vpc: dvVpc, blockers: []string{"ENI 1", "instance 2"}}))
		assert.Equal(t, "消す（既定の subnet 2・IGW 1）", describeDefaultVpc(defaultVpc{vpc: dvVpc, subnets: []string{dvSubnetA, dvSubnetB}, igw: dvIgw}))
		assert.Equal(t, "消す（既定の subnet 0・IGW 0）", describeDefaultVpc(defaultVpc{vpc: dvVpc}))
	})
}

// dvWorld は、集合の2つのリージョンのうち、ap-northeast-1 に依存の無い既定の VPC が在り、us-east-1 には無い世界。
// delete-vpc の後は ap-northeast-1 の既定の VPC が無くなる。
func dvWorld(t *testing.T, extra map[string]awsResult) (*fakeAWS, *client) {
	t.Helper()

	m := dvMerge(callerResult("111111111111", roleCaller), dvClean())
	for _, w := range dvWrites() {
		m[w] = ok(`{}`)
	}

	for k, v := range extra {
		m[k] = v
	}

	f := newFakeAWS(t, m)
	f.onWrite(dvDeleteVpc, map[string]awsResult{describeVpcs: ok(`{"Vpcs":[]}`)})

	c := &client{aws: regional(f, map[string]map[string]awsResult{"us-east-1": {describeVpcs: ok(`{"Vpcs":[]}`)}}), region: testRegion, writes: defaultVpcWrites}

	return f, c
}

func Test_deleteDefaultVpcs(t *testing.T) {
	t.Parallel()

	t.Run("-apply が無ければ、読み取りの結果を出すだけで書かない", func(t *testing.T) {
		t.Parallel()

		f, c := dvWorld(t, nil)
		term, out := tty("")
		require.NoError(t, deleteDefaultVpcs(dvOptions(), c, term))
		assert.Contains(t, out.String(), "  ap-northeast-1: 消す（既定の subnet 2・IGW 1）")
		assert.Contains(t, out.String(), "  us-east-1: 無い")
		assert.Contains(t, out.String(), "確かめだけです（書きません）。消す 1 リージョン、読めない 0 リージョン")
		assert.Empty(t, writesOf(f))
	})

	t.Run("-apply があれば、打ち込みの後に subnet・IGW・VPC の順に消し、読み直して無いことを確かめる", func(t *testing.T) {
		t.Parallel()

		f, c := dvWorld(t, nil)
		o := dvOptions()
		o.apply = true
		term, out := tty(testProject + "\n")
		require.NoError(t, deleteDefaultVpcs(o, c, term))
		assert.Equal(t, dvWrites(), writesOf(f))
		assert.Contains(t, out.String(), "✅ ap-northeast-1: 消した後に既定の VPC が無い")
	})

	t.Run("打ち込みが project と違えば errNotConfirmed で、書かない", func(t *testing.T) {
		t.Parallel()

		f, c := dvWorld(t, nil)
		o := dvOptions()
		o.apply = true
		term, _ := tty("other\n")
		require.ErrorIs(t, deleteDefaultVpcs(o, c, term), errNotConfirmed)
		assert.Empty(t, writesOf(f))
	})

	t.Run("依存の在るリージョンは書かず、消すものが無ければ打ち込みを求めない", func(t *testing.T) {
		t.Parallel()

		f, c := dvWorld(t, map[string]awsResult{dvQuery(t, "ENI"): ok(`{"NetworkInterfaces":[{}]}`)})
		o := dvOptions()
		o.apply = true
		term, out := tty("")
		require.NoError(t, deleteDefaultVpcs(o, c, term))
		assert.Contains(t, out.String(), "  ap-northeast-1: 書かない（ENI 1）")
		assert.Contains(t, out.String(), "消すリージョンはありません")
		assert.Empty(t, writesOf(f))
	})

	t.Run("読めないリージョンが在れば、ほかを消しても errNG", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, dvMerge(dvMerge(callerResult("111111111111", roleCaller), dvClean()), map[string]awsResult{}))
		for _, w := range dvWrites() {
			f.responses[w] = ok(`{}`)
		}

		f.onWrite(dvDeleteVpc, map[string]awsResult{describeVpcs: ok(`{"Vpcs":[]}`)})
		c := &client{aws: regional(f, map[string]map[string]awsResult{"us-east-1": {describeVpcs: fail(t, "An error occurred (UnauthorizedOperation) with an explicit deny")}}), region: testRegion, writes: defaultVpcWrites}
		o := dvOptions()
		o.apply = true
		term, out := tty(testProject + "\n")
		require.ErrorIs(t, deleteDefaultVpcs(o, c, term), errNG)
		assert.Contains(t, out.String(), "❌ us-east-1: 読めない")
		assert.Contains(t, out.String(), "❌ 読めないリージョンが 1（書いていない）")
		assert.Equal(t, dvWrites(), writesOf(f))
	})

	t.Run("-apply が無くても、読めないリージョンが在れば errNG", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, dvMerge(callerResult("111111111111", roleCaller), dvClean()))
		c := &client{aws: regional(f, map[string]map[string]awsResult{"us-east-1": {describeVpcs: fail(t, "An error occurred (UnauthorizedOperation)")}}), region: testRegion}
		term, _ := tty("")
		require.ErrorIs(t, deleteDefaultVpcs(dvOptions(), c, term), errNG)
		assert.Empty(t, writesOf(f))
	})

	t.Run("集合を持たない partition なら errDeclShape で、EC2 を読まない", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, callerResult("111111111111", "arn:aws-cn:sts::111111111111:assumed-role/r/s"))
		term, _ := tty("")
		require.ErrorIs(t, deleteDefaultVpcs(dvOptions(), testClient(f), term), errDeclShape)
		assert.NotContains(t, f.joined(), "describe-vpcs")
	})
}

func Test_removeDefaultVpc(t *testing.T) {
	t.Parallel()

	d := defaultVpc{region: testRegion, vpc: dvVpc, subnets: []string{dvSubnetA, dvSubnetB}, igw: dvIgw}

	t.Run("読み直して同じなら消し、消した後を確かめる", func(t *testing.T) {
		t.Parallel()

		f, c := dvWorld(t, nil)

		var out bytes.Buffer

		r := newReport(&out, "t")
		require.NoError(t, removeDefaultVpc(c, r, d))
		require.NoError(t, r.result())
		assert.Equal(t, dvWrites(), writesOf(f))
	})

	t.Run("読み直すと依存が増えていれば、書かずに NG", func(t *testing.T) {
		t.Parallel()

		f, c := dvWorld(t, map[string]awsResult{dvQuery(t, "ENI"): ok(`{"NetworkInterfaces":[{}]}`)})

		var out bytes.Buffer

		r := newReport(&out, "t")
		require.NoError(t, removeDefaultVpc(c, r, d))
		require.ErrorIs(t, r.result(), errNG)
		assert.Contains(t, out.String(), "書く直前に読み直すと変わっている（書かない（ENI 1））")
		assert.Empty(t, writesOf(f))
	})

	t.Run("読み直すと既定の subnet が変わっていれば、書かずに NG", func(t *testing.T) {
		t.Parallel()

		f, c := dvWorld(t, map[string]awsResult{dvSubnetsRead: ok(`{"Subnets":[{"SubnetId":"` + dvSubnetA + `","DefaultForAz":true}]}`)})

		var out bytes.Buffer

		r := newReport(&out, "t")
		require.NoError(t, removeDefaultVpc(c, r, d))
		require.ErrorIs(t, r.result(), errNG)
		assert.Empty(t, writesOf(f))
	})

	t.Run("書き込みが失敗したら、残りを書かずに NG と errNG", func(t *testing.T) {
		t.Parallel()

		f, c := dvWorld(t, map[string]awsResult{"ec2 delete-subnet --subnet-id " + dvSubnetB: fail(t, "An error occurred (DependencyViolation)")})

		var out bytes.Buffer

		r := newReport(&out, "t")
		require.ErrorIs(t, removeDefaultVpc(c, r, d), errNG)
		assert.Equal(t, dvWrites()[:2], writesOf(f))
		assert.Contains(t, out.String(), "❌ ap-northeast-1: ec2 delete-subnet が失敗")
	})

	t.Run("消した後にも既定の VPC が読めれば NG", func(t *testing.T) {
		t.Parallel()

		f, c := dvWorld(t, nil)
		f.onWrite(dvDeleteVpc, map[string]awsResult{})

		var out bytes.Buffer

		r := newReport(&out, "t")
		require.NoError(t, removeDefaultVpc(c, r, d))
		require.ErrorIs(t, r.result(), errNG)
		assert.Contains(t, out.String(), "❌ ap-northeast-1: 消した後に既定の VPC が無い")
	})
}
