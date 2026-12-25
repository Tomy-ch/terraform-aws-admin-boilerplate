package main

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"scripts/lib/xerrors"
)

// vpcIDFilter は、ec2 の describe 系の --filters で VPC を絞る値の接頭辞。
const vpcIDFilter = "Name=vpc-id,Values="

// 既定の VPC の一度だけの削除（account-baseline/ADR-0105 決定2、repository-wide/ADR-0601 決定11 の例外）。
const (
	// regionalControlsSource は、ADR-0209 の集合のリージョンを regions に受ける module の source。削除の対象の
	// リージョンは、この module が受ける集合と同じにする（account-baseline/ADR-0105 決定1）。
	regionalControlsSource = "./internal/regional-controls"

	ec2DeleteSubnet          = "ec2 delete-subnet"
	ec2DetachInternetGateway = "ec2 detach-internet-gateway"
	ec2DeleteInternetGateway = "ec2 delete-internet-gateway"
	ec2DeleteVpc             = "ec2 delete-vpc"
)

// defaultVpcWrites は、この入口が起動してよい書き込みの操作。既定の subnet・IGW・既定の VPC の削除だけで、作成は持たない。
var defaultVpcWrites = []string{ec2DeleteSubnet, ec2DetachInternetGateway, ec2DeleteInternetGateway, ec2DeleteVpc}

// defaultVpc は、1つのリージョンの既定の VPC の読み取りの結果。vpc が空なら既定の VPC は無い。subnets と igw は消す対象で、
// blockers は消さない理由（依存の数）。
type defaultVpc struct {
	region   string
	vpc      string
	subnets  []string
	igw      string
	blockers []string
}

// deletable は、既定の VPC が在り、依存が無いか。
func (d defaultVpc) deletable() bool {
	return d.vpc != "" && len(d.blockers) == 0
}

// readDefaultVpcRegions は、-usecase の main.tf の、source が regionalControlsSource の module の regions が引く集合のうち、
// partition のものを返す。-env が variable "env" の許す env でなければ errEnvName、集合に partition が無ければ errDeclShape。
func readDefaultVpcRegions(o options, partition string) ([]string, error) {
	variables, err := parseFile(o.readFile, path.Join(o.usecase, abVariablesFile))
	if err != nil {
		return nil, err
	}

	if err := requireEnv(variables, o.env); err != nil {
		return nil, err
	}

	body, err := parseFile(o.readFile, path.Join(o.usecase, abMainFile))
	if err != nil {
		return nil, err
	}

	module, err := moduleBySource(body, regionalControlsSource)
	if err != nil {
		return nil, err
	}

	sets, err := moduleRegions(o, body, module, "regions")
	if err != nil {
		return nil, err
	}

	regions, ok := sets[partition]
	if !ok {
		return nil, xerrors.Wrap(errDeclShape, "partition "+partition+" に既定で有効なリージョンの集合がありません")
	}

	return slices.Sorted(slices.Values(regions)), nil
}

// readDefaultVpc は、region の既定の VPC と、その中の依存を数える。既定の VPC が2つ以上か、応答が読めなければ error。
// 依存は、dependencyQueries の読み取りと、既定でない subnet・2つ目からの IGW・main でない経路表（関連付けの無いものを含む）と、
// main の経路表の local と既定の経路（IGW へ）のほかの経路である。
func readDefaultVpc(c *client, region string) (defaultVpc, error) {
	d := defaultVpc{region: region}

	var vpcs struct {
		Vpcs *[]struct {
			VpcID string `json:"VpcId"`
		} `json:"Vpcs"`
	}

	if err := c.readIn(region, &vpcs, "ec2", "describe-vpcs", flagFilters, "Name=is-default,Values=true"); err != nil {
		return d, err
	}

	switch {
	case vpcs.Vpcs == nil:
		return d, xerrors.Wrap(errAWSResponse, "ec2 describe-vpcs（"+region+"）: Vpcs がありません")
	case len(*vpcs.Vpcs) == 0:
		return d, nil
	case len(*vpcs.Vpcs) > 1 || (*vpcs.Vpcs)[0].VpcID == "":
		return d, xerrors.Wrap(errAWSResponse, "ec2 describe-vpcs（"+region+"）: 既定の VPC が1つではないか、VpcId がありません")
	}

	d.vpc = (*vpcs.Vpcs)[0].VpcID
	byVpc := vpcIDFilter + d.vpc

	var subnets struct {
		Subnets *[]struct {
			SubnetID     string `json:"SubnetId"`
			DefaultForAz bool   `json:"DefaultForAz"`
		} `json:"Subnets"`
	}

	if err := c.readIn(region, &subnets, "ec2", "describe-subnets", flagFilters, byVpc); err != nil {
		return d, err
	}

	if subnets.Subnets == nil {
		return d, xerrors.Wrap(errAWSResponse, "ec2 describe-subnets（"+region+"）: Subnets がありません")
	}

	others := 0

	for _, s := range *subnets.Subnets {
		if s.DefaultForAz && s.SubnetID != "" {
			d.subnets = append(d.subnets, s.SubnetID)
		} else {
			others++
		}
	}

	slices.Sort(d.subnets)
	d.count(others, "既定でない subnet")

	var igws struct {
		InternetGateways *[]struct {
			InternetGatewayID string `json:"InternetGatewayId"`
		} `json:"InternetGateways"`
	}

	if err := c.readIn(region, &igws, "ec2", "describe-internet-gateways", flagFilters, "Name=attachment.vpc-id,Values="+d.vpc); err != nil {
		return d, err
	}

	if igws.InternetGateways == nil {
		return d, xerrors.Wrap(errAWSResponse, "ec2 describe-internet-gateways（"+region+"）: InternetGateways がありません")
	}

	switch n := len(*igws.InternetGateways); {
	case n == 1 && (*igws.InternetGateways)[0].InternetGatewayID != "":
		d.igw = (*igws.InternetGateways)[0].InternetGatewayID
	case n > 0:
		d.count(n, "IGW（1つでないか ID が読めない）")
	}

	for _, q := range dependencyQueries(d.vpc) {
		n, err := countItems(c, region, q)
		if err != nil {
			return d, err
		}

		d.count(n, q.what)
	}

	// flow log は VPC と、消す既定の subnet のそれぞれに付きうる。
	flow := dependencyQuery{what: "flow log", args: []string{"ec2", "describe-flow-logs", "--filter", "Name=resource-id,Values=" + strings.Join(append([]string{d.vpc}, d.subnets...), ",")}, key: "FlowLogs"}

	n, err := countItems(c, region, flow)
	if err != nil {
		return d, err
	}

	d.count(n, flow.what)

	nonMain, extra, err := routeTableCounts(c, region, d.vpc, d.igw)
	if err != nil {
		return d, err
	}

	d.count(nonMain, "main でない経路表")
	d.count(extra, "main の経路表の、local と既定の経路のほかの経路")

	return d, nil
}

// count は、n が正なら blockers に「what n」を足す。
func (d *defaultVpc) count(n int, what string) {
	if n > 0 {
		d.blockers = append(d.blockers, fmt.Sprintf("%s %d", what, n))
	}
}

// dependencyQuery は、依存を数える1つの読み取り。key は応答の配列の名前、skip は数えない要素の条件（key の要素の
// field が値のどれか）。vpcIn が空でなければ、要素の vpcIn の配列のどれかの VpcId が vpc のときだけ数える（VPC で絞れない
// 読み取り）。
type dependencyQuery struct {
	what  string
	args  []string
	key   string
	field string
	skip  []string
	vpcIn string
	vpc   string
}

// dependencyQueries は、vpc の依存を数える読み取りの一覧。
func dependencyQueries(vpc string) []dependencyQuery {
	byVpc := vpcIDFilter + vpc

	return []dependencyQuery{
		{what: "ENI", args: []string{"ec2", "describe-network-interfaces", flagFilters, byVpc}, key: "NetworkInterfaces"},
		{what: "instance", args: []string{"ec2", "describe-instances", flagFilters, byVpc, "Name=instance-state-name,Values=pending,running,shutting-down,stopping,stopped"}, key: "Reservations"},
		{what: "VPC endpoint", args: []string{"ec2", "describe-vpc-endpoints", flagFilters, byVpc}, key: "VpcEndpoints", field: "State", skip: []string{"deleted"}},
		{what: "NAT gateway", args: []string{"ec2", "describe-nat-gateways", "--filter", byVpc}, key: "NatGateways", field: "State", skip: []string{"deleted"}},
		{what: "peering（要求側）", args: []string{"ec2", "describe-vpc-peering-connections", flagFilters, "Name=requester-vpc-info.vpc-id,Values=" + vpc}, key: "VpcPeeringConnections", field: "Status.Code", skip: []string{"deleted", "rejected", "failed", "expired"}},
		{what: "peering（受け側）", args: []string{"ec2", "describe-vpc-peering-connections", flagFilters, "Name=accepter-vpc-info.vpc-id,Values=" + vpc}, key: "VpcPeeringConnections", field: "Status.Code", skip: []string{"deleted", "rejected", "failed", "expired"}},
		{what: "既定でない security group", args: []string{"ec2", "describe-security-groups", flagFilters, byVpc}, key: "SecurityGroups", field: "GroupName", skip: []string{"default"}},
		{what: "既定でない network ACL", args: []string{"ec2", "describe-network-acls", flagFilters, byVpc, "Name=default,Values=false"}, key: "NetworkAcls"},
		{what: "VPN gateway の接続", args: []string{"ec2", "describe-vpn-gateways", flagFilters, "Name=attachment.vpc-id,Values=" + vpc}, key: "VpnGateways", field: "State", skip: []string{"deleted"}},
		{what: "Transit Gateway の接続", args: []string{"ec2", "describe-transit-gateway-vpc-attachments", flagFilters, byVpc}, key: "TransitGatewayVpcAttachments", field: "State", skip: []string{"deleted", "failed", "rejected"}},
		{what: "egress-only IGW", args: []string{"ec2", "describe-egress-only-internet-gateways"}, key: "EgressOnlyInternetGateways", vpcIn: "Attachments", vpc: vpc},
	}
}

// countItems は、q の読み取りの応答の q.key の配列の要素のうち、skip に当たらないものを数える。配列が無ければ error。
// instance は Reservations の中の Instances を数える。
func countItems(c *client, region string, q dependencyQuery) (int, error) {
	var res map[string]any

	if err := c.readIn(region, &res, q.args...); err != nil {
		return 0, err
	}

	what := "aws " + op(q.args) + "（" + region + "）: "

	items, ok := res[q.key].([]any)
	if !ok {
		return 0, xerrors.Wrap(errAWSResponse, what+q.key+" がありません")
	}

	n := 0

	for _, it := range items {
		m, ok := it.(map[string]any)
		if !ok {
			return 0, xerrors.Wrap(errAWSResponse, what+q.key+" の要素が object ではありません")
		}

		k, err := q.countOf(m, what)
		if err != nil {
			return 0, err
		}

		n += k
	}

	return n, nil
}

// countOf は、応答の配列の要素 m が数に足す数を返す。Reservations なら中の Instances の数、skip に当たるか vpc に
// 付いていなければ 0、ほかは 1。読めない要素は、what を頭にした errAWSResponse。
func (q dependencyQuery) countOf(m map[string]any, what string) (int, error) {
	if q.key == "Reservations" {
		inst, ok := m["Instances"].([]any)
		if !ok {
			return 0, xerrors.Wrap(errAWSResponse, what+"Instances がありません")
		}

		return len(inst), nil
	}

	if q.field != "" && slices.Contains(q.skip, nestedString(m, q.field)) {
		return 0, nil
	}

	if q.vpcIn == "" {
		return 1, nil
	}

	attached, ok := vpcAttached(m, q.vpcIn, q.vpc)
	if !ok {
		return 0, xerrors.Wrap(errAWSResponse, what+q.vpcIn+" の VpcId を読めない要素があります")
	}

	if !attached {
		return 0, nil
	}

	return 1, nil
}

// nestedString は、m の "a.b" の形の field の文字列。無ければ空。
func nestedString(m map[string]any, field string) string {
	var cur any = m

	for _, k := range strings.Split(field, ".") {
		obj, ok := cur.(map[string]any)
		if !ok {
			return ""
		}

		cur = obj[k]
	}

	s, _ := cur.(string)

	return s
}

// vpcAttached は、m の field の配列のどれかの要素の VpcId が vpc か。field が配列でないか、要素が object でないか、VpcId が
// 空でない文字列でなければ、2つ目が偽（所属を判定できない）。
func vpcAttached(m map[string]any, field, vpc string) (bool, bool) {
	list, ok := m[field].([]any)
	if !ok {
		return false, false
	}

	found := false

	for _, x := range list {
		a, ok := x.(map[string]any)
		if !ok {
			return false, false
		}

		id, ok := a["VpcId"].(string)
		if !ok || id == "" {
			return false, false
		}

		found = found || id == vpc
	}

	return found, true
}

// routeTableCounts は、vpc の経路表のうち、main の関連付けを持たないもの（関連付けの無いものを含む）の数と、main の経路表の
// 経路のうち local の経路と、宛先 0.0.0.0/0 で igw へ向かう経路のほかの数を返す。main の経路表が1つでないか、経路表か
// main の経路表の Routes が読めなければ error。
func routeTableCounts(c *client, region, vpc, igw string) (int, int, error) {
	var res struct {
		RouteTables *[]struct {
			Associations []struct {
				Main bool `json:"Main"`
			} `json:"Associations"`
			Routes *[]struct {
				DestinationCidrBlock     string `json:"DestinationCidrBlock"`
				DestinationIpv6CidrBlock string `json:"DestinationIpv6CidrBlock"`
				DestinationPrefixListID  string `json:"DestinationPrefixListId"`
				GatewayID                string `json:"GatewayId"`
			} `json:"Routes"`
		} `json:"RouteTables"`
	}

	if err := c.readIn(region, &res, "ec2", "describe-route-tables", flagFilters, vpcIDFilter+vpc); err != nil {
		return 0, 0, err
	}

	what := "ec2 describe-route-tables（" + region + "）"
	if res.RouteTables == nil {
		return 0, 0, xerrors.Wrap(errAWSResponse, what+": RouteTables がありません")
	}

	nonMain, mains, extra := 0, 0, 0

	for _, rt := range *res.RouteTables {
		if !slices.ContainsFunc(rt.Associations, func(a struct {
			Main bool `json:"Main"`
		}) bool {
			return a.Main
		}) {
			nonMain++

			continue
		}

		mains++

		if rt.Routes == nil {
			return 0, 0, xerrors.Wrap(errAWSResponse, what+": main の経路表の Routes がありません")
		}

		for _, r := range *rt.Routes {
			switch {
			case r.GatewayID == "local":
			case igw != "" && r.GatewayID == igw && r.DestinationCidrBlock == "0.0.0.0/0" && r.DestinationIpv6CidrBlock == "" && r.DestinationPrefixListID == "":
			default:
				extra++
			}
		}
	}

	if mains != 1 {
		return 0, 0, xerrors.Wrap(errAWSResponse, what+": main の経路表が1つではありません")
	}

	return nonMain, extra, nil
}

// describeDefaultVpc は、d の1行の説明。
func describeDefaultVpc(d defaultVpc) string {
	switch {
	case d.vpc == "":
		return "無い"
	case len(d.blockers) > 0:
		return "書かない（" + strings.Join(d.blockers, "、") + "）"
	default:
		igw := 0
		if d.igw != "" {
			igw = 1
		}

		return fmt.Sprintf("消す（既定の subnet %d・IGW %d）", len(d.subnets), igw)
	}
}

// deleteDefaultVpcs は、-env のアカウントの、ADR-0209 の集合のリージョンの既定の VPC を読み、依存の無いものだけを消す
// （account-baseline/ADR-0105 決定2）。-apply が無ければ、読み取りの結果を出すだけで書かない。-apply があれば、project の
// 名前の打ち込みを受けてから、リージョンごとに読み直して同じなら消し、消した後を読み直して無いことを確かめる。
// 読めないリージョンと依存の在るリージョンには書かない。
func deleteDefaultVpcs(o options, c *client, t *terminal) error {
	partition, err := requireDefaultVpcAccount(o, c)
	if err != nil {
		return err
	}

	regions, err := readDefaultVpcRegions(o, partition)
	if err != nil {
		return err
	}

	fmt.Fprintf(t.out, "env %s のアカウントの既定の VPC（%d リージョン）\n", o.env, len(regions))

	var pending []defaultVpc

	unreadable, blocked := 0, 0

	for _, region := range regions {
		d, err := readDefaultVpc(c, region)
		if err != nil {
			fmt.Fprintf(t.out, "❌ %s: 読めない（%s）。書かない\n", region, quietAWS("読み取り", err).Error())

			unreadable++

			continue
		}

		fmt.Fprintf(t.out, "  %s: %s\n", region, describeDefaultVpc(d))

		switch {
		case d.deletable():
			pending = append(pending, d)
		case d.vpc != "":
			blocked++
		}
	}

	if !o.apply {
		fmt.Fprintf(t.out, "確かめだけです（書きません）。消す %d リージョン、書かない %d リージョン、読めない %d リージョン。消すなら -apply を付けて打ち直します\n", len(pending), blocked, unreadable)

		if unreadable+blocked > 0 {
			return errNG
		}

		return nil
	}

	if len(pending) == 0 {
		fmt.Fprintln(t.out, "消すリージョンはありません")

		if unreadable+blocked > 0 {
			return errNG
		}

		return nil
	}

	fmt.Fprintf(t.out, "「消す」の %d リージョンの既定の VPC を、既定の subnet と IGW ごと消します（作り直しても同じ ID には戻りません）\n", len(pending))

	if err := t.confirm(o.project); err != nil {
		return err
	}

	r := newReport(t.out, "既定の VPC を消す（env "+o.env+"）")

	for i, d := range pending {
		if err := removeDefaultVpc(c, r, d); err != nil {
			for _, rest := range pending[i+1:] {
				fmt.Fprintf(r.w, "  残り: %s\n", rest.region)
			}

			return err
		}
	}

	if unreadable > 0 {
		r.ng(fmt.Sprintf("読めないリージョンが %d（書いていない）", unreadable))
	}

	if blocked > 0 {
		r.ng(fmt.Sprintf("依存の在るリージョンが %d（書いていない）", blocked))
	}

	return r.result()
}

// requireDefaultVpcAccount は、資格情報のアカウントが、組織の管理アカウントが共有するアカウントの ID の一覧（admin は管理
// アカウント）の -env の ID と同じことを確かめ、partition を返す。違うか、一覧に -env が無ければ errPrecondition、一覧で2つの
// env が同じアカウントに解ければ errAWSResponse（別のアカウントの既定の VPC を消さない）。
func requireDefaultVpcAccount(o options, c *client) (string, error) {
	var caller struct {
		Account string `json:"Account"`
		Arn     string `json:"Arn"`
	}

	if err := c.read(&caller, "sts", "get-caller-identity"); err != nil {
		return "", quietAWS("sts get-caller-identity", err)
	}

	p := strings.Split(caller.Arn, ":")
	if !accountID.MatchString(caller.Account) || len(p) < 6 || p[0] != "arn" || p[1] == "" {
		return "", xerrors.Wrap(errAWSResponse, "sts get-caller-identity: Account か、ARN の partition を読めません")
	}

	org, err := readOrgIdentity(c)
	if err != nil {
		return "", err
	}

	ids, err := readAccountIDs(c, p[1], o.project, org.management)
	if err != nil {
		return "", err
	}

	// 2つの env が同じアカウントに解けると、別の env の資格情報で照合が通る。
	if _, err := memberEnvsByID(ids, org.management); err != nil {
		return "", err
	}

	want, ok := ids[o.env]
	if !ok {
		return "", xerrors.Wrap(errPrecondition, "共有のアカウントの ID の一覧に、env "+o.env+" がありません")
	}

	if caller.Account != want {
		return "", xerrors.Wrap(errPrecondition, "資格情報のアカウントは、共有の一覧の env "+o.env+" のアカウントではありません。そのアカウントの profile を渡してください")
	}

	return p[1], nil
}

// removeDefaultVpc は、d.region を読み直し、同じ既定の VPC で依存が無いままなら、既定の subnet・IGW（外してから）・既定の
// VPC を順に消し、読み直して無いことを確かめる。読み直しで変わっていれば書かずに NG を出す。中断は error を返し、書き込みの
// 失敗は NG を出して error を返す（以後のリージョンに書かない）。
func removeDefaultVpc(c *client, r *report, d defaultVpc) error {
	now, err := readDefaultVpc(c, d.region)
	if err != nil {
		r.ng(d.region + ": 書く直前に読めない（" + quietAWS("読み取り", err).Error() + "）。書かない")

		return nil
	}

	if now.vpc != d.vpc || !now.deletable() || !slices.Equal(now.subnets, d.subnets) || now.igw != d.igw {
		r.ng(d.region + ": 書く直前に読み直すと変わっている（" + describeDefaultVpc(now) + "）。書かない")

		return nil
	}

	writes := make([][]string, 0, len(d.subnets)+3)
	for _, s := range d.subnets {
		writes = append(writes, []string{"ec2", "delete-subnet", "--subnet-id", s})
	}

	if d.igw != "" {
		writes = append(writes,
			[]string{"ec2", "detach-internet-gateway", "--internet-gateway-id", d.igw, "--vpc-id", d.vpc},
			[]string{"ec2", "delete-internet-gateway", "--internet-gateway-id", d.igw})
	}

	writes = append(writes, []string{"ec2", "delete-vpc", "--vpc-id", d.vpc})

	for _, w := range writes {
		if err := c.writeIn(d.region, w...); err != nil {
			if xerrors.Is(err, errInterrupted) {
				return err
			}

			msg := d.region + ": " + op(w) + " が失敗（" + quietAWS(op(w), err).Error() + "）。make setup-account-baseline-default-vpc-check で残りを確かめる"
			if op(w) == ec2DeleteInternetGateway {
				// 外した IGW は、既定の VPC を手掛かりに読み直しても見つからない。ID を出して、人が消せるようにする。
				msg += "。外した IGW が残っている（ID は空白を除いて " + splitID(d.igw) + "）"
			}

			r.ng(msg)

			return errNG
		}
	}

	after, err := readDefaultVpc(c, d.region)
	if err != nil {
		r.ng(d.region + ": 消した後を読めない（" + quietAWS("読み取り", err).Error() + "）")

		return nil
	}

	r.check(after.vpc == "", d.region+": 消した後に既定の VPC が無い")

	return nil
}

// splitID は、id の後半を空白で2つに分ける。出力は12桁の数字を伏せるので、16進の部分が12桁の数字を含みうる ID を、伏せられない
// 長さに割って出す。
func splitID(id string) string {
	prefix, rest, ok := strings.Cut(id, "-")
	if !ok || len(rest) < 2 {
		return id
	}

	half := len(rest) / 2

	return prefix + "-" + rest[:half] + " " + rest[half:]
}
