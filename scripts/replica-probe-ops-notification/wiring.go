package main

import (
	"encoding/json"
	"slices"

	"terraform-aws-boilerplate/scripts/lib/replica"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// wiring は、この run の2つの Topic がそれぞれ同じ region のこの run の鍵で暗号化され、2つの心拍の schedule が有効で同じ
// region のこの run の Topic を心拍の role で向き、channel role に付く管理 policy がこの run の読み取りの policy だけである
// ことを確かめます。どれも読み取り。読めない応答で止め、後の要求を打たない。
func wiring(s *replica.Stage) error {
	rec, err := s.Record()
	if err != nil {
		return err
	}

	r, err := readReplica(rec)
	if err != nil {
		return err
	}

	for _, check := range []func(*replica.Stage, replicaSet, place) error{checkTopic, checkSchedule} {
		for _, p := range r.places() {
			if err := check(s, r, p); err != nil {
				return err
			}
		}
	}

	return checkChatRole(s, r)
}

// checkTopic は、置き場 p の Topic が、同じ region のこの run の鍵で暗号化されていることを確かめます。
func checkTopic(s *replica.Stage, r replicaSet, p place) error {
	topicARN := r.arn("sns", p.region, p.topic)

	out, ae, err := replica.Try(s.Env.AWS, "sns", "get-topic-attributes", "--topic-arn", topicARN, "--region", p.region, "--output", "json")

	switch {
	case err != nil:
		return err
	case ae != nil:
		return readFailure(s, p.label+" Topic", ae, "NotFound", "NotFoundException")
	}

	var body struct {
		Attributes *struct {
			ARN *string `json:"TopicArn"`
			Key *string `json:"KmsMasterKeyId"`
		} `json:"Attributes"`
	}
	if err := decode(out, "sns get-topic-attributes", &body); err != nil {
		return err
	}

	if body.Attributes == nil || body.Attributes.ARN == nil || *body.Attributes.ARN != topicARN {
		return xerrors.Wrap(replica.ErrResponse, "sns get-topic-attributes: 名指した Topic の TopicArn でない")
	}

	if body.Attributes.Key != nil && *body.Attributes.Key == p.keyARN {
		s.Report.OK(p.label + " Topic は、同じ region のこの run の鍵で暗号化されている")
	} else {
		s.Report.Fail(p.label + " Topic が、同じ region のこの run の鍵で暗号化されていない")
	}

	return nil
}

// checkSchedule は、置き場 p の心拍の schedule が有効で、target が同じ region のこの run の Topic で、target の role が
// この run の心拍の role であることを確かめます。
func checkSchedule(s *replica.Stage, r replicaSet, p place) error {
	// schedule group と schedule の名前は `-` で始められるので、flag と1つの引数にして渡す。
	out, ae, err := replica.Try(s.Env.AWS, "scheduler", "get-schedule", "--group-name="+p.group, "--name="+p.schedule, "--region", p.region, "--output", "json")

	switch {
	case err != nil:
		return err
	case ae != nil:
		return readFailure(s, p.label+"心拍の schedule", ae, "ResourceNotFoundException")
	}

	var body struct {
		Name      *string `json:"Name"`
		GroupName *string `json:"GroupName"`
		State     *string `json:"State"`
		Target    *struct {
			ARN     *string `json:"Arn"`
			RoleARN *string `json:"RoleArn"`
		} `json:"Target"`
	}
	if err := decode(out, "scheduler get-schedule", &body); err != nil {
		return err
	}

	if body.Name == nil || *body.Name != p.schedule || body.GroupName == nil || *body.GroupName != p.group || body.State == nil ||
		body.Target == nil || body.Target.ARN == nil || body.Target.RoleARN == nil {
		return xerrors.Wrap(replica.ErrResponse, "scheduler get-schedule: 名指した schedule の Name・GroupName・State・Target の Arn と RoleArn でない")
	}

	switch {
	case *body.State != "ENABLED":
		s.Report.Fail(p.label + "心拍の schedule が、有効でない")
	case *body.Target.ARN != r.arn("sns", p.region, p.topic):
		s.Report.Fail(p.label + "心拍の schedule の target が、同じ region のこの run の Topic でない")
	case *body.Target.RoleARN != r.arn("iam", "", "role/"+r.heartbeatRole):
		s.Report.Fail(p.label + "心拍の schedule の target の role が、この run の心拍の role でない")
	default:
		s.Report.OK(p.label + "心拍の schedule は有効で、同じ region のこの run の Topic を、この run の心拍の role で向く")
	}

	return nil
}

// checkChatRole は、channel role に付く管理 policy が、この run の読み取りの policy 1つだけであることを確かめます。続きの
// 頁が在る応答は読めないとする。
func checkChatRole(s *replica.Stage, r replicaSet) error {
	// aws CLI はこの操作の頁を繋ぐので、--no-paginate で1頁だけを読み、続きの頁を IsTruncated と Marker で見分ける。
	out, ae, err := replica.Try(s.Env.AWS, "iam", "list-attached-role-policies", "--role-name="+r.chatRole, "--no-paginate", "--output", "json")

	switch {
	case err != nil:
		return err
	case ae != nil:
		return readFailure(s, "この run の channel role", ae, "NoSuchEntity")
	}

	var body struct {
		Policies *[]struct {
			ARN *string `json:"PolicyArn"`
		} `json:"AttachedPolicies"`
		Truncated *bool   `json:"IsTruncated"`
		Marker    *string `json:"Marker"`
	}
	if err := decode(out, "iam list-attached-role-policies", &body); err != nil {
		return err
	}

	if body.Policies == nil || body.Truncated == nil || *body.Truncated || body.Marker != nil {
		return xerrors.Wrap(replica.ErrResponse, "iam list-attached-role-policies: AttachedPolicies か IsTruncated が無いか、続きの頁が在る")
	}

	arns := make([]string, 0, len(*body.Policies))

	for _, p := range *body.Policies {
		if p.ARN == nil {
			return xerrors.Wrap(replica.ErrResponse, "iam list-attached-role-policies: PolicyArn の欠けた policy")
		}

		arns = append(arns, *p.ARN)
	}

	if slices.Equal(arns, []string{r.arn("iam", "", "policy/"+r.chatPolicy)}) {
		s.Report.OK("この run の channel role に付く管理 policy は、この run の読み取りの policy 1つだけ")
	} else {
		s.Report.Fail("この run の channel role に付く管理 policy が、この run の読み取りの policy 1つだけでない")
	}

	return nil
}

// decode は、aws の応答 raw を v へ読みます。JSON でないか、同じ object に同じ key が2回在れば ErrResponse にする。
func decode(raw []byte, call string, v any) error {
	if err := json.Unmarshal(raw, v); err != nil || replica.DuplicateKey(raw) {
		return xerrors.Wrap(replica.ErrResponse, call+": JSON でないか、同じ key が2回在る")
	}

	return nil
}

// readFailure は、what の読み取りの失敗 ae を、code が notFound のどれか（対象が無い）なら NG にし、ほかは判定できない
// として ErrResponse を返します。
func readFailure(s *replica.Stage, what string, ae *replica.Rejection, notFound ...string) error {
	if slices.Contains(notFound, replica.Field(ae.Fields, "code")) {
		s.Report.Fail(what+"が無い", ae.Fields...)

		return nil
	}

	s.Report.Line(what+"を読めない", ae.Fields)

	return xerrors.Wrap(replica.ErrResponse, what)
}
