package plan.env_guardduty_wiring_test

import data.plan.env_guardduty_wiring as p
import data.plan.fixture

d := data.policy_plan.guardduty_wiring

version := data.policy_plan.plan_format_version

file(root, rcs) := {"path": sprintf("tmp/tf-policy/run/env/inputs/%s.json", [root]), "contents": {"plan_format_version": version, "resource_changes": rcs}}

destination(region, arn) := {
	"address": sprintf("%s[%q]", [d.destination, region]),
	"type": "aws_guardduty_publishing_destination",
	"change": {"actions": ["create"], "after": {"region": region, "destination_arn": arn}, "after_unknown": {}},
}

ok_destinations := [destination(r, d.destination_arn) | some r in d.regions]

write_statement(condition) := {"Sid": d.statement, "Effect": "Allow", "Action": "s3:PutObject", "Resource": "arn:aws:s3:::b/*", "Condition": condition}

ok_condition := {"StringEquals": {"aws:SourceAccount": d.source_account, "aws:SourceArn": d.source_arns}}

bucket_policy(statements) := {
	"address": d.bucket_policy,
	"type": "aws_s3_bucket_policy",
	"change": {"actions": ["create"], "after": {"policy": json.marshal({"Version": "2012-10-17", "Statement": statements})}, "after_unknown": {}},
}

location := {"Sid": "AWSGuardDutyGetBucketLocation", "Effect": "Allow", "Action": "s3:GetBucketLocation", "Resource": "arn:aws:s3:::b", "Condition": ok_condition}

ok_policy := bucket_policy([location, write_statement(ok_condition)])

inputs(dests, policies) := [file(d.security_root, dests), file(d.log_archive_root, policies)]

ok := inputs(ok_destinations, [ok_policy])

test_pass_both_roots_match_the_declaration if {
	count(p.deny) == 0 with input as ok
}

test_pass_destination_being_deleted_is_not_counted if {
	gone := {"address": sprintf("%s[%q]", [d.destination, "eu-west-1"]), "type": "aws_guardduty_publishing_destination", "change": {"actions": ["delete"], "after": null, "after_unknown": {}}}
	count(p.deny) == 0 with input as inputs(array.concat(ok_destinations, [gone]), [ok_policy])
}

test_violation_security_root_missing if {
	msgs := p.deny with input as [file(d.log_archive_root, [ok_policy])]
	fixture.has(sprintf("[PLAN-GDW-00] 入力に root %s の plan が 0 件", [d.security_root]), msgs)
	count(msgs) == 1
}

test_violation_log_archive_root_missing if {
	msgs := p.deny with input as [file(d.security_root, ok_destinations)]
	fixture.has(sprintf("[PLAN-GDW-00] 入力に root %s の plan が 0 件", [d.log_archive_root]), msgs)
	count(msgs) == 1
}

test_violation_reference_input_only if {
	msgs := p.deny with input as fixture.plan([ok_policy])
	fixture.has(sprintf("[PLAN-GDW-00] 入力に root %s の plan が 0 件", [d.security_root]), msgs)
	fixture.has(sprintf("[PLAN-GDW-00] 入力に root %s の plan が 0 件", [d.log_archive_root]), msgs)
}

test_violation_root_twice if {
	msgs := p.deny with input as array.concat(ok, [file(d.security_root, ok_destinations)])
	fixture.has(sprintf("[PLAN-GDW-00] 入力に root %s の plan が 2 件", [d.security_root]), msgs)
}

test_violation_plan_format_version if {
	old := {"path": sprintf("x/%s.json", [d.security_root]), "contents": {"plan_format_version": "0.1", "resource_changes": ok_destinations}}
	msgs := p.deny with input as [old, file(d.log_archive_root, [ok_policy])]
	fixture.has(sprintf("[PLAN-GDW-00] x/%s.json: plan_format_version が ", [d.security_root]), msgs)
	not fixture.has("[PLAN-GDW-01]", msgs)
}

test_violation_declaration_malformed if {
	msgs := p.deny with input as ok with data.policy_plan.guardduty_wiring as object.remove(d, ["statement"])
	fixture.has("[PLAN-GDW-00] 宣言 guardduty_wiring・env_mock_roots・plan_format_version の形が違います", msgs)
}

test_violation_declared_root_without_the_namespace if {
	msgs := p.deny with input as ok with data.policy_plan.env_mock_roots["env-log-archive"].namespaces as []
	fixture.has("[PLAN-GDW-00] 宣言 guardduty_wiring・env_mock_roots・plan_format_version の形が違います", msgs)
}

# sample:begin
# このリポジトリの開発に使う組織の止める形（security-tooling/ADR-0104 の「このリポジトリの運用」）: 送り手の plan に書き出し先が
# 無く、受け手は止める前の detector の ID を許したまま。
test_pass_sample_no_destination_while_stopped if {
	count(p.deny) == 0 with input as inputs([], [ok_policy])
}

# 止める apply の plan（書き出し先の削除だけ）も、書き出し先の無い形として受ける。
test_pass_sample_destinations_being_deleted_while_stopped if {
	gone := [{"address": sprintf("%s[%q]", [d.destination, r]), "type": "aws_guardduty_publishing_destination", "change": {"actions": ["delete"], "after": null, "after_unknown": {}}} | some r in d.regions]
	count(p.deny) == 0 with input as inputs(gone, [ok_policy])
}

# 止める形を受けても、受け手の照合は変わらない。
test_violation_sample_no_destination_with_bucket_policy_missing if {
	msgs := p.deny with input as inputs([], [])
	fixture.has(sprintf("[PLAN-GDW-02] tmp/tf-policy/run/env/inputs/%s.json: %s が 0 件", [d.log_archive_root, d.bucket_policy]), msgs)
	count(msgs) == 1
}

# 0 件を受けるのは送り手の plan の全体で数えたときだけ。宣言の外のリージョンにだけ在る形は、宣言のリージョンのすべての欠けと
# 宣言の外のリージョンで落ちる。
test_violation_sample_destination_only_outside_declared_regions if {
	msgs := p.deny with input as inputs([destination("eu-west-1", d.destination_arn)], [ok_policy])
	every r in d.regions {
		fixture.has(sprintf("[PLAN-GDW-01] tmp/tf-policy/run/env/inputs/%s.json: リージョン %s の書き出し先（%s）が 0 件", [d.security_root, r, d.destination]), msgs)
	}
	fixture.has(sprintf("[PLAN-GDW-01] tmp/tf-policy/run/env/inputs/%s.json: %s[\"eu-west-1\"] のリージョン", [d.security_root, d.destination]), msgs)
	count(msgs) == count(d.regions) + 1
}

# 型を欠くか違う書き出し先の変更は、書き出し先の0件と読まず、address を名指して落とす。宣言の外の module の address も同じ。
test_violation_sample_destination_type_missing_or_other if {
	every rc in [
		object.remove(destination(d.regions[0], d.destination_arn), ["type"]),
		object.union(destination(d.regions[0], d.destination_arn), {"type": "aws_s3_bucket"}),
		object.remove(object.union(destination(d.regions[0], d.destination_arn), {"address": "module.other.aws_guardduty_publishing_destination.x"}), ["type"]),
		object.remove(object.union(destination(d.regions[0], d.destination_arn), {"address": "module.other.aws_guardduty_publishing_destination.this[\"stage]blue\"]"}), ["type"]),
	] {
		msgs := p.deny with input as inputs([rc], [ok_policy])
		fixture.has(sprintf("[PLAN-GDW-01] tmp/tf-policy/run/env/inputs/%s.json: %s の type が aws_guardduty_publishing_destination ではありません", [d.security_root, rc.address]), msgs)
		count(msgs) == 1
	}
}

# module の名前が書き出し先の型と同じ字面でも、resource の型の位置が違えば数えない。
test_pass_sample_module_named_like_destination_type if {
	other := {"address": "module.aws_guardduty_publishing_destination.aws_s3_bucket.logs", "type": "aws_s3_bucket", "change": {"actions": ["create"], "after": {}, "after_unknown": {}}}
	count(p.deny) == 0 with input as inputs([other], [ok_policy])
}

# 書き出し先の型を名指さない address の、ほかの型の変更は数えない。
test_pass_sample_other_type_without_destination_address if {
	other := {"address": "module.security_tooling.aws_s3_bucket.publishing_destination_x", "type": "aws_s3_bucket", "change": {"actions": ["create"], "after": {}, "after_unknown": {}}}
	count(p.deny) == 0 with input as inputs([other], [ok_policy])
}

# sample:end
test_violation_region_missing if {
	msgs := p.deny with input as inputs([destination(d.regions[0], d.destination_arn)], [ok_policy])
	fixture.has(sprintf("[PLAN-GDW-01] tmp/tf-policy/run/env/inputs/%s.json: リージョン %s の書き出し先", [d.security_root, d.regions[1]]), msgs)
	count(msgs) == 1
}

test_violation_region_not_declared if {
	msgs := p.deny with input as inputs(array.concat(ok_destinations, [destination("eu-west-1", d.destination_arn)]), [ok_policy])
	fixture.has(sprintf("[PLAN-GDW-01] tmp/tf-policy/run/env/inputs/%s.json: %s[\"eu-west-1\"] のリージョン", [d.security_root, d.destination]), msgs)
	count(msgs) == 1
}

test_violation_region_twice if {
	msgs := p.deny with input as inputs(array.concat(ok_destinations, [destination(d.regions[0], d.destination_arn)]), [ok_policy])
	fixture.has(sprintf("[PLAN-GDW-01] tmp/tf-policy/run/env/inputs/%s.json: リージョン %s の書き出し先（%s）が 2 件", [d.security_root, d.regions[0], d.destination]), msgs)
}

test_violation_destination_arn_mismatch if {
	vault := "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an"
	msgs := p.deny with input as inputs([destination(d.regions[0], d.destination_arn), destination(d.regions[1], vault)], [ok_policy])
	fixture.has(sprintf("[PLAN-GDW-01] tmp/tf-policy/run/env/inputs/%s.json: %s[%q] の destination_arn が ", [d.security_root, d.destination, d.regions[1]]), msgs)
	count(msgs) == 1
}

test_violation_destination_arn_unknown if {
	unknown := {"address": sprintf("%s[%q]", [d.destination, d.regions[0]]), "type": "aws_guardduty_publishing_destination", "change": {"actions": ["create"], "after": {"region": d.regions[0]}, "after_unknown": {"destination_arn": true}}}
	msgs := p.deny with input as inputs([unknown, destination(d.regions[1], d.destination_arn)], [ok_policy])
	fixture.has(sprintf("[PLAN-GDW-01] tmp/tf-policy/run/env/inputs/%s.json: %s[%q] の destination_arn が ", [d.security_root, d.destination, d.regions[0]]), msgs)
}

test_violation_bucket_policy_missing if {
	msgs := p.deny with input as inputs(ok_destinations, [])
	fixture.has(sprintf("[PLAN-GDW-02] tmp/tf-policy/run/env/inputs/%s.json: %s が 0 件", [d.log_archive_root, d.bucket_policy]), msgs)
	count(msgs) == 1
}

test_violation_bucket_policy_unknown if {
	unknown := {"address": d.bucket_policy, "type": "aws_s3_bucket_policy", "change": {"actions": ["create"], "after": {}, "after_unknown": {"policy": true}}}
	msgs := p.deny with input as inputs(ok_destinations, [unknown])
	fixture.has(sprintf("[PLAN-GDW-02] tmp/tf-policy/run/env/inputs/%s.json: %s の policy を読めません", [d.log_archive_root, d.bucket_policy]), msgs)
	count(msgs) == 1
}

test_violation_write_statement_missing if {
	msgs := p.deny with input as inputs(ok_destinations, [bucket_policy([location])])
	fixture.has(sprintf("[PLAN-GDW-02] tmp/tf-policy/run/env/inputs/%s.json: %s の Sid %s の文が 0 件", [d.log_archive_root, d.bucket_policy, d.statement]), msgs)
	count(msgs) == 1
}

test_violation_write_statement_twice if {
	msgs := p.deny with input as inputs(ok_destinations, [bucket_policy([location, write_statement(ok_condition), write_statement(ok_condition)])])
	fixture.has(sprintf("[PLAN-GDW-02] tmp/tf-policy/run/env/inputs/%s.json: %s の Sid %s の文が 2 件", [d.log_archive_root, d.bucket_policy, d.statement]), msgs)
}

test_violation_source_account_mismatch if {
	condition := {"StringEquals": {"aws:SourceAccount": "222222222222", "aws:SourceArn": d.source_arns}}
	msgs := p.deny with input as inputs(ok_destinations, [bucket_policy([location, write_statement(condition)])])
	fixture.has(sprintf("[PLAN-GDW-02] tmp/tf-policy/run/env/inputs/%s.json: %s の %s の StringEquals の aws:SourceAccount が ", [d.log_archive_root, d.bucket_policy, d.statement]), msgs)
	count(msgs) == 1
}

test_violation_condition_missing if {
	msgs := p.deny with input as inputs(ok_destinations, [bucket_policy([location, object.remove(write_statement(ok_condition), ["Condition"])])])
	fixture.has(sprintf("[PLAN-GDW-02] tmp/tf-policy/run/env/inputs/%s.json: %s の %s の StringEquals の aws:SourceAccount が ", [d.log_archive_root, d.bucket_policy, d.statement]), msgs)
	fixture.has(sprintf("[PLAN-GDW-02] tmp/tf-policy/run/env/inputs/%s.json: %s の %s の StringEquals の aws:SourceArn の集合 ", [d.log_archive_root, d.bucket_policy, d.statement]), msgs)
}

test_violation_extra_detector_arn if {
	extra := "arn:aws:guardduty:eu-west-1:333333333333:detector/0123456789abcdef0123456789abcdef"
	condition := {"StringEquals": {"aws:SourceAccount": d.source_account, "aws:SourceArn": array.concat(d.source_arns, [extra])}}
	msgs := p.deny with input as inputs(ok_destinations, [bucket_policy([location, write_statement(condition)])])
	fixture.has(sprintf("[PLAN-GDW-02] tmp/tf-policy/run/env/inputs/%s.json: %s の %s の StringEquals の aws:SourceArn の集合 ", [d.log_archive_root, d.bucket_policy, d.statement]), msgs)
	count(msgs) == 1
}

test_violation_swapped_detector_ids if {
	swapped := [
		replace(d.source_arns[0], regex.find_n(`detector/.*$`, d.source_arns[0], 1)[0], regex.find_n(`detector/.*$`, d.source_arns[1], 1)[0]),
		replace(d.source_arns[1], regex.find_n(`detector/.*$`, d.source_arns[1], 1)[0], regex.find_n(`detector/.*$`, d.source_arns[0], 1)[0]),
	]
	condition := {"StringEquals": {"aws:SourceAccount": d.source_account, "aws:SourceArn": swapped}}
	msgs := p.deny with input as inputs(ok_destinations, [bucket_policy([location, write_statement(condition)])])
	fixture.has(sprintf("[PLAN-GDW-02] tmp/tf-policy/run/env/inputs/%s.json: %s の %s の StringEquals の aws:SourceArn の集合 ", [d.log_archive_root, d.bucket_policy, d.statement]), msgs)
	count(msgs) == 1
}

test_violation_detector_arn_missing if {
	condition := {"StringEquals": {"aws:SourceAccount": d.source_account, "aws:SourceArn": [d.source_arns[0]]}}
	msgs := p.deny with input as inputs(ok_destinations, [bucket_policy([location, write_statement(condition)])])
	fixture.has(sprintf("[PLAN-GDW-02] tmp/tf-policy/run/env/inputs/%s.json: %s の %s の StringEquals の aws:SourceArn の集合 ", [d.log_archive_root, d.bucket_policy, d.statement]), msgs)
	count(msgs) == 1
}

test_violation_declared_plan_format_version_not_a_string if {
	msgs := p.deny with input as ok with data.policy_plan.plan_format_version as 1
	fixture.has("[PLAN-GDW-00] 宣言 guardduty_wiring・env_mock_roots・plan_format_version の形が違います", msgs)
	count(msgs) == 1
}

test_violation_resource_changes_not_an_array if {
	keyed := {"path": sprintf("x/%s.json", [d.security_root]), "contents": {"plan_format_version": version, "resource_changes": {"a": ok_destinations[0], "b": ok_destinations[1]}}}
	msgs := p.deny with input as [keyed, file(d.log_archive_root, [ok_policy])]
	fixture.has(sprintf("[PLAN-GDW-00] x/%s.json: resource_changes が配列ではありません", [d.security_root]), msgs)
	not fixture.has("[PLAN-GDW-01]", msgs)
	count(msgs) == 1
}

test_violation_destination_change_malformed if {
	broken := {"address": sprintf("%s[%q]", [d.destination, d.regions[0]]), "type": "aws_guardduty_publishing_destination", "change": {"actions": ["create"], "after": "x"}}
	msgs := p.deny with input as inputs([broken, destination(d.regions[1], d.destination_arn)], [ok_policy])
	fixture.has(sprintf("[PLAN-GDW-01] tmp/tf-policy/run/env/inputs/%s.json: リージョン %s の書き出し先", [d.security_root, d.regions[0]]), msgs)
	fixture.has(sprintf("[PLAN-GDW-01] tmp/tf-policy/run/env/inputs/%s.json: %s[%q] の destination_arn が ", [d.security_root, d.destination, d.regions[0]]), msgs)
}

test_violation_bucket_policy_change_malformed if {
	broken := {"address": d.bucket_policy, "type": "aws_s3_bucket_policy"}
	msgs := p.deny with input as inputs(ok_destinations, [broken])
	fixture.has(sprintf("[PLAN-GDW-02] tmp/tf-policy/run/env/inputs/%s.json: %s の policy を読めません", [d.log_archive_root, d.bucket_policy]), msgs)
	count(msgs) == 1
}

test_violation_destination_at_another_address if {
	other := {
		"address": sprintf("module.other.aws_guardduty_publishing_destination.this[%q]", [d.regions[0]]),
		"type": "aws_guardduty_publishing_destination",
		"change": {"actions": ["create"], "after": {"region": d.regions[0], "destination_arn": d.destination_arn}, "after_unknown": {}},
	}
	msgs := p.deny with input as inputs(array.concat(ok_destinations, [other]), [ok_policy])
	fixture.has(sprintf("[PLAN-GDW-01] tmp/tf-policy/run/env/inputs/%s.json: リージョン %s の書き出し先（%s）が 2 件", [d.security_root, d.regions[0], d.destination]), msgs)
	fixture.has(sprintf("[PLAN-GDW-01] tmp/tf-policy/run/env/inputs/%s.json: module.other.aws_guardduty_publishing_destination.this[%q] は、宣言の書き出し先の address", [d.security_root, d.regions[0]]), msgs)
}

test_violation_destination_only_at_another_address if {
	other := {
		"address": sprintf("module.other.aws_guardduty_publishing_destination.this[%q]", [d.regions[0]]),
		"type": "aws_guardduty_publishing_destination",
		"change": {"actions": ["create"], "after": {"region": d.regions[0], "destination_arn": d.destination_arn}, "after_unknown": {}},
	}
	msgs := p.deny with input as inputs([other, destination(d.regions[1], d.destination_arn)], [ok_policy])
	fixture.has(sprintf("[PLAN-GDW-01] tmp/tf-policy/run/env/inputs/%s.json: module.other.aws_guardduty_publishing_destination.this[%q] は、宣言の書き出し先の address", [d.security_root, d.regions[0]]), msgs)
	count(msgs) == 1
}

test_violation_empty_input if {
	msgs := p.deny with input as []
	fixture.has(sprintf("[PLAN-GDW-00] 入力に root %s の plan が 0 件", [d.security_root]), msgs)
	fixture.has(sprintf("[PLAN-GDW-00] 入力に root %s の plan が 0 件", [d.log_archive_root]), msgs)
	count(msgs) == 2
}

test_violation_region_unknown if {
	unknown := {"address": sprintf("%s[%q]", [d.destination, d.regions[0]]), "type": "aws_guardduty_publishing_destination", "change": {"actions": ["create"], "after": {"destination_arn": d.destination_arn}, "after_unknown": {"region": true}}}
	msgs := p.deny with input as inputs([unknown, destination(d.regions[1], d.destination_arn)], [ok_policy])
	fixture.has(sprintf("[PLAN-GDW-01] tmp/tf-policy/run/env/inputs/%s.json: リージョン %s の書き出し先", [d.security_root, d.regions[0]]), msgs)
	fixture.has(sprintf("[PLAN-GDW-01] tmp/tf-policy/run/env/inputs/%s.json: %s[%q] のリージョン null は", [d.security_root, d.destination, d.regions[0]]), msgs)
	not fixture.has("[PLAN-GDW-01] tmp/tf-policy/run/env/inputs/env-security.json: module.security_tooling.module.finding_export.aws_guardduty_publishing_destination.this[\"ap-northeast-1\"] の destination_arn", msgs)
}
