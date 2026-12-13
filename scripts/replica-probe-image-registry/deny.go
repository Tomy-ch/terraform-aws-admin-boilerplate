package main

import (
	"terraform-aws-boilerplate/scripts/lib/replica"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// residentProbe は、role 名の接尾辞。名前の条件は deny を参照。
const residentProbe = "-sandbox-replica-probe"

// residentRepositoryProbe は、repository 名の接尾辞。名前の条件は deny を参照。
const residentRepositoryProbe = "-sandbox/replica-probe"

// deny は、検証の role の常駐への Deny（deployment-identity/ADR-0201 決定23）が実際の要求で効くことを確かめます。
// 常駐の名前の形の repository の lifecycle policy の読み取りと role の読み取りが identity-based policy の明示の Deny で
// 拒まれ、対照としてこの run の repository と push の role への同じ要求が通ること。常駐の Deny が除く
// ecr:DescribeRepositories は、常駐の名前の形を指定した要求が、identity-based policy に許す文が無いことで拒まれること
// （名前を指定しない一覧の成否は、残存の照合の正の対照が見る）。どの要求も読み取り。常駐側は、実在を前提にせず、
// role は <常駐の project>-…、repository は <常駐の project>-<env>/<論理名> の形に組み立てる。
func deny(s *replica.Stage) error {
	r, err := replicaOf(s)
	if err != nil {
		return err
	}

	resident, own := s.Args.Resident, r.repositories[0]
	lifecycle := func(name string) []string {
		return []string{"ecr", "get-lifecycle-policy", "--repository-name", name, "--region", r.region, "--output", "json"}
	}
	role := func(name string) []string {
		return []string{"iam", "get-role", "--role-name", name, "--output", "json"}
	}

	for _, c := range []struct {
		what          string
		resident, own []string
	}{
		{"repository の ecr:GetLifecyclePolicy の要求", lifecycle(resident + residentRepositoryProbe), lifecycle(own.name)},
		{"role の iam:GetRole の要求", role(resident + residentProbe), role(own.publisher)},
	} {
		if err := expectDenied(s, "常駐の名前の形の "+c.what, replica.IdentityDeny, true, c.resident...); err != nil {
			return err
		}

		if _, _, err := s.Report.ExpectAllowed(s.Env.AWS, "この run の "+c.what, c.own...); err != nil {
			return err
		}
	}

	return expectNamedNotAllowed(s, r, resident+residentRepositoryProbe)
}

// describeAction は、名前を指定した describe-repositories の要求の Action。
const describeAction = "ecr:DescribeRepositories"

// expectNamedNotAllowed は、常駐の名前の形を1つ指定した describe-repositories が、identity-based policy に許す文が無い
// ことで拒まれることを確かめます。成功・認可を通った後の RepositoryNotFoundException・明示の Deny は NG にする（明示の
// Deny の応答では、許す文が無いことを立証できない）。拒否の理由か Action を識別できない AccessDenied とほかの失敗は、
// 判定できないので ErrResponse にする。
func expectNamedNotAllowed(s *replica.Stage, r replicaSet, name string) error {
	const what = "常駐の名前の形を指定した repository の describe-repositories の要求"

	_, ae, err := replica.Try(s.Env.AWS, "ecr", "describe-repositories", "--repository-names", name, "--region", r.region, "--output", "json")
	if err != nil {
		return err
	}

	if ae == nil {
		s.Report.Fail(what + "が、拒まれなかった")

		return nil
	}

	code := replica.Field(ae.Fields, "code")
	denied := (code == "AccessDenied" || code == "AccessDeniedException") && replica.Field(ae.Fields, "action") == describeAction

	switch {
	case code == "RepositoryNotFoundException":
		s.Report.Fail(what+"が、認可を通った（拒まれなかった）", ae.Fields...)
	case denied && replica.ExplicitDeny(ae.Fields, "explicit:"):
		s.Report.Fail(what+"が、明示の Deny で拒まれた（許す文が無いことを立証できない）", ae.Fields...)
	case denied && replica.Field(ae.Fields, "reason") == "implicit:identity-based":
		s.Report.OK(what+"が、identity-based policy に許す文が無いことで拒まれた", ae.Fields...)
	default:
		s.Report.Line(what+"の失敗の理由を識別できない", ae.Fields)

		return xerrors.Wrap(replica.ErrResponse, "ecr describe-repositories")
	}

	return nil
}
