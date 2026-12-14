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
	dvVpc     = "vpc-0123456789abcdef0"
	dvIgw     = "igw-0123456789abcdef0"
	dvSubnetA = "subnet-0aaaaaaaaaaaaaaa1"
	dvSubnetB = "subnet-0bbbbbbbbbbbbbbb2"
	dvByVpc   = "Name=vpc-id,Values=" + dvVpc

	// 読み取りの引数は、本体の dependencyQueries から組まずに書き切る（フィルタの取り違えを fixture が追わないように）。
	describeVpcs = "ec2 describe-vpcs --filters Name=is-default,Values=true"
	dvSubnets    = "ec2 describe-subnets --filters " + dvByVpc
	dvIgws       = "ec2 describe-internet-gateways --filters Name=attachment.vpc-id,Values=" + dvVpc
	dvRoutes     = "ec2 describe-route-tables --filters " + dvByVpc
	dvEnis       = "ec2 describe-network-interfaces --filters " + dvByVpc
	dvInstances  = "ec2 describe-instances --filters " + dvByVpc + " Name=instance-state-name,Values=pending,running,shutting-down,stopping,stopped"
	dvEndpoints  = "ec2 describe-vpc-endpoints --filters " + dvByVpc
	dvNats       = "ec2 describe-nat-gateways --filter " + dvByVpc
	dvPeerReq    = "ec2 describe-vpc-peering-connections --filters Name=requester-vpc-info.vpc-id,Values=" + dvVpc
	dvPeerAcc    = "ec2 describe-vpc-peering-connections --filters Name=accepter-vpc-info.vpc-id,Values=" + dvVpc
	dvSgs        = "ec2 describe-security-groups --filters " + dvByVpc
	dvAcls       = "ec2 describe-network-acls --filters " + dvByVpc + " Name=default,Values=false"
	dvVgws       = "ec2 describe-vpn-gateways --filters Name=attachment.vpc-id,Values=" + dvVpc
	dvTgws       = "ec2 describe-transit-gateway-vpc-attachments --filters " + dvByVpc
	dvEigws      = "ec2 describe-egress-only-internet-gateways"
	dvFlowLogs   = "ec2 describe-flow-logs --filter Name=resource-id,Values=" + dvVpc
	dvDeleteVpc  = "ec2 delete-vpc --vpc-id " + dvVpc
	dvAccount    = "account get-account-information"

	dvMainRT = `{"Associations":[{"Main":true}],"Routes":[{"DestinationCidrBlock":"172.31.0.0/16","GatewayId":"local"},{"DestinationCidrBlock":"0.0.0.0/0","GatewayId":"` + dvIgw + `"}]}`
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
	return map[string]awsResult{
		describeVpcs: ok(`{"Vpcs":[{"VpcId":"` + dvVpc + `"}]}`),
		dvSubnets:    ok(`{"Subnets":[{"SubnetId":"` + dvSubnetB + `","DefaultForAz":true},{"SubnetId":"` + dvSubnetA + `","DefaultForAz":true}]}`),
		dvIgws:       ok(`{"InternetGateways":[{"InternetGatewayId":"` + dvIgw + `"}]}`),
		dvRoutes:     ok(`{"RouteTables":[` + dvMainRT + `]}`),
		dvEnis:       ok(`{"NetworkInterfaces":[]}`),
		dvInstances:  ok(`{"Reservations":[]}`),
		dvEndpoints:  ok(`{"VpcEndpoints":[]}`),
		dvNats:       ok(`{"NatGateways":[]}`),
		dvPeerReq:    ok(`{"VpcPeeringConnections":[]}`),
		dvPeerAcc:    ok(`{"VpcPeeringConnections":[]}`),
		dvSgs:        ok(`{"SecurityGroups":[{"GroupName":"default"}]}`),
		dvAcls:       ok(`{"NetworkAcls":[]}`),
		dvVgws:       ok(`{"VpnGateways":[]}`),
		dvTgws:       ok(`{"TransitGatewayVpcAttachments":[]}`),
		dvEigws:      ok(`{"EgressOnlyInternetGateways":[{"Attachments":[{"VpcId":"vpc-other"}]}]}`),
		dvFlowLogs:   ok(`{"FlowLogs":[]}`),
	}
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

// dvWrites は、dvClean の既定の VPC を消す書き込みの引数の列（順）。subnet は ID の順。
func dvWrites() []string {
	return []string{
		"ec2 delete-subnet --subnet-id " + dvSubnetA,
		"ec2 delete-subnet --subnet-id " + dvSubnetB,
		"ec2 detach-internet-gateway --internet-gateway-id " + dvIgw + " --vpc-id " + dvVpc,
		"ec2 delete-internet-gateway --internet-gateway-id " + dvIgw,
		dvDeleteVpc,
	}
}

// writesOf は、書き込みの呼び出しを「引数の列 @region」で返す。
func writesOf(f *fakeAWS) []string {
	var out []string

	for _, c := range f.calls {
		b := stripCommon(c)
		if !isRead(nil, b) {
			out = append(out, strings.Join(b, " ")+" @"+c[len(c)-1])
		}
	}

	return out
}

func dvAt(region string, writes ...string) []string {
	out := make([]string, 0, len(writes))
	for _, w := range writes {
		out = append(out, w+" @"+region)
	}

	return out
}

// dvMember は、資格情報が ACTIVE の tabp-dev のアカウントのものである読み取り。
func dvMember() map[string]awsResult {
	m := callerResult("111111111111", roleCaller)
	m[dvAccount] = ok(`{"AccountName":"tabp-dev","AccountState":"ACTIVE"}`)

	return m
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

	t.Run("依存の無い既定の VPC なら、消す subnet（ID の順）と IGW を返し、blockers が空", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, dvClean())
		got, err := readDefaultVpc(testClient(f), testRegion)
		require.NoError(t, err)
		assert.Equal(t, defaultVpc{region: testRegion, vpc: dvVpc, subnets: []string{dvSubnetA, dvSubnetB}, igw: dvIgw}, got)
	})

	for name, tc := range map[string]struct {
		extra map[string]awsResult
		want  string
	}{
		"ENI":                      {map[string]awsResult{dvEnis: ok(`{"NetworkInterfaces":[{},{}]}`)}, "ENI 2"},
		"instance":                 {map[string]awsResult{dvInstances: ok(`{"Reservations":[{"Instances":[{},{}]},{"Instances":[{}]}]}`)}, "instance 3"},
		"VPC endpoint":             {map[string]awsResult{dvEndpoints: ok(`{"VpcEndpoints":[{"State":"available"},{"State":"deleted"}]}`)}, "VPC endpoint 1"},
		"NAT gateway":              {map[string]awsResult{dvNats: ok(`{"NatGateways":[{"State":"available"}]}`)}, "NAT gateway 1"},
		"受け側だけの peering":           {map[string]awsResult{dvPeerAcc: ok(`{"VpcPeeringConnections":[{"Status":{"Code":"active"}},{"Status":{"Code":"rejected"}}]}`)}, "peering（受け側） 1"},
		"既定でない security group":     {map[string]awsResult{dvSgs: ok(`{"SecurityGroups":[{"GroupName":"default"},{"GroupName":"app"}]}`)}, "既定でない security group 1"},
		"既定でない network ACL":        {map[string]awsResult{dvAcls: ok(`{"NetworkAcls":[{}]}`)}, "既定でない network ACL 1"},
		"VPN gateway の接続":          {map[string]awsResult{dvVgws: ok(`{"VpnGateways":[{"State":"available"}]}`)}, "VPN gateway の接続 1"},
		"Transit Gateway の接続":      {map[string]awsResult{dvTgws: ok(`{"TransitGatewayVpcAttachments":[{"State":"available"},{"State":"deleted"}]}`)}, "Transit Gateway の接続 1"},
		"この VPC の egress-only IGW": {map[string]awsResult{dvEigws: ok(`{"EgressOnlyInternetGateways":[{"Attachments":[{"VpcId":"vpc-other"}]},{"Attachments":[{"VpcId":"` + dvVpc + `"}]}]}`)}, "egress-only IGW 1"},
		"flow log":                 {map[string]awsResult{dvFlowLogs: ok(`{"FlowLogs":[{}]}`)}, "flow log 1"},
		"既定でない subnet":             {map[string]awsResult{dvSubnets: ok(`{"Subnets":[{"SubnetId":"` + dvSubnetA + `","DefaultForAz":true},{"SubnetId":"subnet-0c","DefaultForAz":false}]}`)}, "既定でない subnet 1"},
		"関連付けの無い経路表":               {map[string]awsResult{dvRoutes: ok(`{"RouteTables":[` + dvMainRT + `,{"Associations":[],"Routes":[]}]}`)}, "main でない経路表 1"},
		"main の経路表のほかの経路":          {map[string]awsResult{dvRoutes: ok(`{"RouteTables":[{"Associations":[{"Main":true}],"Routes":[{"GatewayId":"local"},{"DestinationCidrBlock":"10.0.0.0/8","GatewayId":"tgw-0123"}]}]}`)}, "main の経路表の、local と既定の経路のほかの経路 1"},
		"2つの IGW":                  {map[string]awsResult{dvIgws: ok(`{"InternetGateways":[{"InternetGatewayId":"` + dvIgw + `"},{"InternetGatewayId":"igw-0222"}]}`)}, "IGW（1つでないか ID が読めない） 2"},
	} {
		t.Run(name+" が在れば blockers に足し、消せない", func(t *testing.T) {
			t.Parallel()

			f := newFakeAWS(t, dvMerge(dvClean(), tc.extra))
			got, err := readDefaultVpc(testClient(f), testRegion)
			require.NoError(t, err)
			assert.Contains(t, got.blockers, tc.want)
			assert.False(t, got.deletable())
		})
	}

	for name, resp := range map[string]map[string]awsResult{
		"既定の VPC が2つ":                  {describeVpcs: ok(`{"Vpcs":[{"VpcId":"vpc-1"},{"VpcId":"vpc-2"}]}`)},
		"Vpcs の無い応答":                   {describeVpcs: ok(`{}`)},
		"Subnets の無い応答":                dvMerge(dvClean(), map[string]awsResult{dvSubnets: ok(`{}`)}),
		"InternetGateways の無い応答":       dvMerge(dvClean(), map[string]awsResult{dvIgws: ok(`{"InternetGateways":null}`)}),
		"RouteTables の無い応答":            dvMerge(dvClean(), map[string]awsResult{dvRoutes: ok(`{}`)}),
		"main の経路表の Routes の無い応答":      dvMerge(dvClean(), map[string]awsResult{dvRoutes: ok(`{"RouteTables":[{"Associations":[{"Main":true}]}]}`)}),
		"main の経路表の Routes が null の応答": dvMerge(dvClean(), map[string]awsResult{dvRoutes: ok(`{"RouteTables":[{"Associations":[{"Main":true}],"Routes":null}]}`)}),
		"main の経路表の無い応答":               dvMerge(dvClean(), map[string]awsResult{dvRoutes: ok(`{"RouteTables":[{"Associations":[],"Routes":[]}]}`)}),
		"依存の配列の無い応答":                   dvMerge(dvClean(), map[string]awsResult{dvFlowLogs: ok(`{}`)}),
	} {
		t.Run(name+"は、無いと読まずに errAWSResponse", func(t *testing.T) {
			t.Parallel()

			f := newFakeAWS(t, resp)
			_, err := readDefaultVpc(testClient(f), testRegion)
			require.ErrorIs(t, err, errAWSResponse)
		})
	}

	t.Run("既定の VPC の読み取りの拒否は、無いと読まずに errAWSFailed", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{describeVpcs: fail(t, "An error occurred (UnauthorizedOperation) with an explicit deny")})
		_, err := readDefaultVpc(testClient(f), testRegion)
		require.ErrorIs(t, err, errAWSFailed)
	})

	t.Run("依存の読み取りの拒否は errAWSFailed", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, dvMerge(dvClean(), map[string]awsResult{dvTgws: fail(t, "An error occurred (UnauthorizedOperation)")}))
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

	t.Run("読み取りの引数が、書き切った期待と一致し、どれも読み取り", func(t *testing.T) {
		t.Parallel()

		var got []string

		for _, q := range dependencyQueries(dvVpc) {
			assert.True(t, isRead(nil, q.args), q.what)
			got = append(got, strings.Join(q.args, " "))
		}

		assert.Equal(t, []string{dvEnis, dvInstances, dvEndpoints, dvNats, dvPeerReq, dvPeerAcc, dvSgs, dvAcls, dvVgws, dvTgws, dvEigws, dvFlowLogs}, got)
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

	t.Run("vpcIn が在れば、その配列の VpcId が vpc の要素だけを数える", func(t *testing.T) {
		t.Parallel()

		e := dependencyQuery{what: "e", args: []string{"ec2", "describe-egress-only-internet-gateways"}, key: "EgressOnlyInternetGateways", vpcIn: "Attachments", vpc: dvVpc}
		f := newFakeAWS(t, map[string]awsResult{"ec2 describe-egress-only-internet-gateways": ok(`{"EgressOnlyInternetGateways":[{"Attachments":[{"VpcId":"` + dvVpc + `"}]},{"Attachments":[]},{}]}`)})
		n, err := countItems(testClient(f), testRegion, e)
		require.NoError(t, err)
		assert.Equal(t, 1, n)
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

func Test_vpcAttached(t *testing.T) {
	t.Parallel()

	t.Run("field の配列のどれかの VpcId が vpc なら真", func(t *testing.T) {
		t.Parallel()
		assert.True(t, vpcAttached(map[string]any{"A": []any{map[string]any{"VpcId": "x"}, map[string]any{"VpcId": dvVpc}}}, "A", dvVpc))
	})

	t.Run("無いか、配列でないか、一致しなければ偽", func(t *testing.T) {
		t.Parallel()
		assert.False(t, vpcAttached(map[string]any{}, "A", dvVpc))
		assert.False(t, vpcAttached(map[string]any{"A": "x"}, "A", dvVpc))
		assert.False(t, vpcAttached(map[string]any{"A": []any{"x", map[string]any{"VpcId": "y"}}}, "A", dvVpc))
	})
}

func Test_routeTableCounts(t *testing.T) {
	t.Parallel()

	t.Run("main の経路表が local と IGW への既定の経路だけなら 0 と 0", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, dvClean())
		nonMain, extra, err := routeTableCounts(testClient(f), testRegion, dvVpc, dvIgw)
		require.NoError(t, err)
		assert.Zero(t, nonMain)
		assert.Zero(t, extra)
	})

	t.Run("関連付けの無い表と main でない関連付けの表を数え、IGW の無いときの既定の経路と IPv6 の経路を数える", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{dvRoutes: ok(`{"RouteTables":[` +
			`{"Associations":[{"Main":true}],"Routes":[{"GatewayId":"local"},{"DestinationCidrBlock":"0.0.0.0/0","GatewayId":"` + dvIgw + `"},{"DestinationIpv6CidrBlock":"::/0","GatewayId":"` + dvIgw + `"}]},` +
			`{"Associations":[],"Routes":[]},{"Associations":[{"Main":false}]}]}`)})
		nonMain, extra, err := routeTableCounts(testClient(f), testRegion, dvVpc, "")
		require.NoError(t, err)
		assert.Equal(t, 2, nonMain)
		assert.Equal(t, 2, extra)
	})

	t.Run("main の経路表が2つなら errAWSResponse", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{dvRoutes: ok(`{"RouteTables":[` + dvMainRT + `,` + dvMainRT + `]}`)})
		_, _, err := routeTableCounts(testClient(f), testRegion, dvVpc, dvIgw)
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

func Test_requireDefaultVpcAccount(t *testing.T) {
	t.Parallel()

	t.Run("メンバーの env なら、ACTIVE の <project>-<env> のアカウントであることを確かめて partition を返す", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, dvMember())
		got, err := requireDefaultVpcAccount(dvOptions(), testClient(f))
		require.NoError(t, err)
		assert.Equal(t, "aws", got)
	})

	t.Run("ENV と違うアカウントの資格情報なら errPrecondition で、EC2 を読まない", func(t *testing.T) {
		t.Parallel()

		m := dvMember()
		m[dvAccount] = ok(`{"AccountName":"tabp-prd","AccountState":"ACTIVE"}`)
		f := newFakeAWS(t, m)
		_, err := requireDefaultVpcAccount(dvOptions(), testClient(f))
		require.ErrorIs(t, err, errPrecondition)
	})

	t.Run("admin なら、資格情報が組織の管理アカウントのものであることを確かめる", func(t *testing.T) {
		t.Parallel()

		m := callerResult("111111111111", "arn:aws:sts::111111111111:assumed-role/r/s")
		m["organizations describe-organization"] = ok(`{"Organization":{"Id":"o-x","MasterAccountId":"111111111111"}}`)
		o := dvOptions()
		o.env = "admin"
		got, err := requireDefaultVpcAccount(o, testClient(newFakeAWS(t, m)))
		require.NoError(t, err)
		assert.Equal(t, "aws", got)
	})

	t.Run("admin で管理アカウントでなければ errPrecondition", func(t *testing.T) {
		t.Parallel()

		m := callerResult("111111111111", "arn:aws:sts::111111111111:assumed-role/r/s")
		m["organizations describe-organization"] = ok(`{"Organization":{"Id":"o-x","MasterAccountId":"222222222222"}}`)
		o := dvOptions()
		o.env = "admin"
		_, err := requireDefaultVpcAccount(o, testClient(newFakeAWS(t, m)))
		require.ErrorIs(t, err, errPrecondition)
	})
}

// dvWorld は、集合の2つのリージョンの両方に依存の無い既定の VPC が在る世界。ap-northeast-1 は dvClean、us-east-1 は
// us-east-1 の ID の既定の VPC を持つ。delete-vpc の後は、そのリージョンの既定の VPC が無くなる。byRegion で応答を足す。
func dvWorld(t *testing.T, byRegion map[string]map[string]awsResult) (*fakeAWS, *client) {
	t.Helper()

	m := dvMerge(dvMember(), map[string]awsResult{})
	for _, w := range dvWrites() {
		m[w] = ok(`{}`)
	}

	east := dvEast()
	for _, w := range dvEastWrites() {
		m[w] = ok(`{}`)
	}

	f := newFakeAWS(t, m)

	tokyo := dvMerge(dvClean(), byRegion["ap-northeast-1"])
	useast := dvMerge(east, byRegion["us-east-1"])

	gone := map[string]awsResult{describeVpcs: ok(`{"Vpcs":[]}`)}
	state := map[string]bool{}

	aws := func(args ...string) awsResult {
		region := args[len(args)-1]
		key := strings.Join(stripCommon(args), " ")

		if !isRead(nil, stripCommon(args)) {
			r := f.fn()(args...)
			if r.err == nil && strings.HasPrefix(key, "ec2 delete-vpc") {
				state[region] = true
			}

			return r
		}

		f.mu.Lock()
		f.calls = append(f.calls, args)
		f.mu.Unlock()

		table := tokyo
		if region == "us-east-1" {
			table = useast
		}

		if state[region] {
			if r, ok := gone[key]; ok {
				return r
			}
		}

		if r, ok := table[key]; ok {
			return r
		}

		return f.fn()(args...)
	}

	return f, &client{aws: aws, region: testRegion, writes: defaultVpcWrites}
}

const (
	dvEastVpc = "vpc-0eeeeeeeeeeeeeee1"
	dvEastIgw = "igw-0eeeeeeeeeeeeeee1"
	dvEastSub = "subnet-0eeeeeeeeeeeeee1"
)

// dvEast は、us-east-1 の、依存の無い既定の VPC（既定の subnet 1つ、IGW 1つ）の読み取り。
func dvEast() map[string]awsResult {
	m := map[string]awsResult{}

	for k, v := range dvClean() {
		m[strings.ReplaceAll(k, dvVpc, dvEastVpc)] = v
	}

	m[describeVpcs] = ok(`{"Vpcs":[{"VpcId":"` + dvEastVpc + `"}]}`)
	m[strings.ReplaceAll(dvSubnets, dvVpc, dvEastVpc)] = ok(`{"Subnets":[{"SubnetId":"` + dvEastSub + `","DefaultForAz":true}]}`)
	m[strings.ReplaceAll(dvIgws, dvVpc, dvEastVpc)] = ok(`{"InternetGateways":[{"InternetGatewayId":"` + dvEastIgw + `"}]}`)
	m[strings.ReplaceAll(dvRoutes, dvVpc, dvEastVpc)] = ok(`{"RouteTables":[` + strings.ReplaceAll(dvMainRT, dvIgw, dvEastIgw) + `]}`)

	return m
}

func dvEastWrites() []string {
	return []string{
		"ec2 delete-subnet --subnet-id " + dvEastSub,
		"ec2 detach-internet-gateway --internet-gateway-id " + dvEastIgw + " --vpc-id " + dvEastVpc,
		"ec2 delete-internet-gateway --internet-gateway-id " + dvEastIgw,
		"ec2 delete-vpc --vpc-id " + dvEastVpc,
	}
}

func Test_deleteDefaultVpcs(t *testing.T) {
	t.Parallel()

	t.Run("-apply が無ければ、読み取りの結果を出すだけで書かない", func(t *testing.T) {
		t.Parallel()

		f, c := dvWorld(t, nil)
		term, out := tty("")
		require.NoError(t, deleteDefaultVpcs(dvOptions(), c, term))
		assert.Contains(t, out.String(), "  ap-northeast-1: 消す（既定の subnet 2・IGW 1）")
		assert.Contains(t, out.String(), "  us-east-1: 消す（既定の subnet 1・IGW 1）")
		assert.Contains(t, out.String(), "確かめだけです（書きません）。消す 2 リージョン、書かない 0 リージョン、読めない 0 リージョン")
		assert.Empty(t, writesOf(f))
	})

	t.Run("-apply があれば、打ち込みの後に、リージョンごとにその宛先へ subnet・IGW・VPC の順に消し、読み直して確かめる", func(t *testing.T) {
		t.Parallel()

		f, c := dvWorld(t, nil)
		o := dvOptions()
		o.apply = true
		term, out := tty(testProject + "\n")
		require.NoError(t, deleteDefaultVpcs(o, c, term))
		assert.Equal(t, append(dvAt("ap-northeast-1", dvWrites()...), dvAt("us-east-1", dvEastWrites()...)...), writesOf(f))
		assert.Contains(t, out.String(), "✅ ap-northeast-1: 消した後に既定の VPC が無い")
		assert.Contains(t, out.String(), "✅ us-east-1: 消した後に既定の VPC が無い")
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

	t.Run("依存の在るリージョンは書かず、ほかを消してから errNG", func(t *testing.T) {
		t.Parallel()

		f, c := dvWorld(t, map[string]map[string]awsResult{"ap-northeast-1": {dvEnis: ok(`{"NetworkInterfaces":[{}]}`)}})
		o := dvOptions()
		o.apply = true
		term, out := tty(testProject + "\n")
		require.ErrorIs(t, deleteDefaultVpcs(o, c, term), errNG)
		assert.Contains(t, out.String(), "  ap-northeast-1: 書かない（ENI 1）")
		assert.Contains(t, out.String(), "❌ 依存の在るリージョンが 1（書いていない）")
		assert.Equal(t, dvAt("us-east-1", dvEastWrites()...), writesOf(f))
	})

	t.Run("消すものが無く依存の在るリージョンが在れば、打ち込みを求めずに errNG", func(t *testing.T) {
		t.Parallel()

		f, c := dvWorld(t, map[string]map[string]awsResult{
			"ap-northeast-1": {dvEnis: ok(`{"NetworkInterfaces":[{}]}`)},
			"us-east-1":      {describeVpcs: ok(`{"Vpcs":[]}`)},
		})
		o := dvOptions()
		o.apply = true
		term, out := tty("")
		require.ErrorIs(t, deleteDefaultVpcs(o, c, term), errNG)
		assert.Contains(t, out.String(), "消すリージョンはありません")
		assert.Empty(t, writesOf(f))
	})

	t.Run("読めないリージョンには書かず、ほかを消してから errNG", func(t *testing.T) {
		t.Parallel()

		f, c := dvWorld(t, map[string]map[string]awsResult{"us-east-1": {describeVpcs: fail(t, "An error occurred (UnauthorizedOperation) with an explicit deny")}})
		o := dvOptions()
		o.apply = true
		term, out := tty(testProject + "\n")
		require.ErrorIs(t, deleteDefaultVpcs(o, c, term), errNG)
		assert.Contains(t, out.String(), "❌ us-east-1: 読めない")
		assert.Contains(t, out.String(), "❌ 読めないリージョンが 1（書いていない）")
		assert.Equal(t, dvAt("ap-northeast-1", dvWrites()...), writesOf(f))
	})

	t.Run("-apply が無くても、読めないか依存の在るリージョンが在れば errNG", func(t *testing.T) {
		t.Parallel()

		f, c := dvWorld(t, map[string]map[string]awsResult{"us-east-1": {describeVpcs: fail(t, "An error occurred (UnauthorizedOperation)")}})
		term, _ := tty("")
		require.ErrorIs(t, deleteDefaultVpcs(dvOptions(), c, term), errNG)
		assert.Empty(t, writesOf(f))
	})

	t.Run("1つ目のリージョンの書き込みが失敗したら、残りのリージョンに書かずに errNG", func(t *testing.T) {
		t.Parallel()

		f, c := dvWorld(t, nil)
		f.responses["ec2 delete-subnet --subnet-id "+dvSubnetB] = fail(t, "An error occurred (DependencyViolation)")
		o := dvOptions()
		o.apply = true
		term, out := tty(testProject + "\n")
		require.ErrorIs(t, deleteDefaultVpcs(o, c, term), errNG)
		assert.Equal(t, dvAt("ap-northeast-1", dvWrites()[:2]...), writesOf(f))
		assert.Contains(t, out.String(), "  残り: us-east-1")
	})

	t.Run("ENV と違うアカウントの資格情報なら errPrecondition で、EC2 を読まない", func(t *testing.T) {
		t.Parallel()

		m := dvMember()
		m[dvAccount] = ok(`{"AccountName":"tabp-prd","AccountState":"ACTIVE"}`)
		f := newFakeAWS(t, m)
		term, _ := tty("")
		require.ErrorIs(t, deleteDefaultVpcs(dvOptions(), testClient(f), term), errPrecondition)
		assert.NotContains(t, f.joined(), describeVpcs)
	})

	t.Run("集合を持たない partition なら errDeclShape で、EC2 を読まない", func(t *testing.T) {
		t.Parallel()

		m := callerResult("111111111111", "arn:aws-cn:sts::111111111111:assumed-role/r/s")
		m[dvAccount] = ok(`{"AccountName":"tabp-dev","AccountState":"ACTIVE"}`)
		f := newFakeAWS(t, m)
		term, _ := tty("")
		require.ErrorIs(t, deleteDefaultVpcs(dvOptions(), testClient(f), term), errDeclShape)
		assert.NotContains(t, f.joined(), describeVpcs)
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
		assert.Equal(t, dvAt(testRegion, dvWrites()...), writesOf(f))
	})

	t.Run("読み直すと依存が増えていれば、書かずに NG", func(t *testing.T) {
		t.Parallel()

		f, c := dvWorld(t, map[string]map[string]awsResult{"ap-northeast-1": {dvEnis: ok(`{"NetworkInterfaces":[{}]}`)}})

		var out bytes.Buffer

		r := newReport(&out, "t")
		require.NoError(t, removeDefaultVpc(c, r, d))
		require.ErrorIs(t, r.result(), errNG)
		assert.Contains(t, out.String(), "書く直前に読み直すと変わっている（書かない（ENI 1））")
		assert.Empty(t, writesOf(f))
	})

	t.Run("読み直すと既定の subnet が変わっていれば、書かずに NG", func(t *testing.T) {
		t.Parallel()

		f, c := dvWorld(t, map[string]map[string]awsResult{"ap-northeast-1": {dvSubnets: ok(`{"Subnets":[{"SubnetId":"` + dvSubnetA + `","DefaultForAz":true}]}`)}})

		var out bytes.Buffer

		r := newReport(&out, "t")
		require.NoError(t, removeDefaultVpc(c, r, d))
		require.ErrorIs(t, r.result(), errNG)
		assert.Empty(t, writesOf(f))
	})

	t.Run("IGW を外した後の削除が失敗したら、残りを書かずに、外した IGW の ID を出して errNG", func(t *testing.T) {
		t.Parallel()

		f, c := dvWorld(t, nil)
		f.responses["ec2 delete-internet-gateway --internet-gateway-id "+dvIgw] = fail(t, "An error occurred (InternalError)")

		var out bytes.Buffer

		r := newReport(&out, "t")
		require.ErrorIs(t, removeDefaultVpc(c, r, d), errNG)
		assert.Equal(t, dvAt(testRegion, dvWrites()[:4]...), writesOf(f))
		assert.Contains(t, out.String(), "外した IGW "+dvIgw+" が残っている")
	})

	t.Run("消した後にも既定の VPC が読めれば NG", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, dvClean())
		for _, w := range dvWrites() {
			f.responses[w] = ok(`{}`)
		}

		var out bytes.Buffer

		r := newReport(&out, "t")
		require.NoError(t, removeDefaultVpc(testClient(f, defaultVpcWrites...), r, d))
		require.ErrorIs(t, r.result(), errNG)
		assert.Contains(t, out.String(), "❌ ap-northeast-1: 消した後に既定の VPC が無い")
	})
}
