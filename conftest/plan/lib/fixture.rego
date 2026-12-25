# Rego のテストが組む最小の入力。形は terraform test -json -verbose の test_plan に合わせる。
package plan.fixture

import data.plan.lib

plan(rcs) := [{"path": "p.json", "contents": {"plan_format_version": "1.2", "resource_changes": rcs}}]

doc(type, address, attr, body) := {
	"address": address,
	"type": type,
	"change": {"actions": ["create"], "after": {attr: json.marshal(body)}, "after_unknown": {}},
}

role_policy(statements) := doc("aws_iam_role_policy", "module.x.aws_iam_role_policy.this[\"plan\"]", "policy", {"Statement": statements})

allow(action) := {"Effect": "Allow", "Action": action, "Resource": "arn:aws:s3:::b"}

has(prefix, msgs) if {
	some m in msgs
	startswith(m, prefix)
}

unwritten(type) := {
	"address": sprintf("module.x.%s.this", [type]),
	"type": type,
	"change": {"actions": ["create"], "after": lib.inline_arguments[type], "after_unknown": {}},
}

unwritten_all := [unwritten(type) | some type, _ in lib.inline_arguments]

# make tf-policy が Provider の schema から取り出す一覧の代わり。宣言した引数をそのまま非推奨の一覧とする。
provider_schema := {"deprecated_arguments": {type: [arg | some arg, _ in args] | some type, args in lib.inline_arguments}}

clean(rcs) := plan(array.concat(rcs, unwritten_all))

# with で data の下の object を差し替えると、既存の値と合わさる。宣言を丸ごと組み直して置き換える。
inline_declaration(d) := object.union(object.remove(data.policy_plan, ["inline_arguments"]), {"inline_arguments": d})

# 層の宣言の inline_owned_modules を owned に差し替えた宣言（組み直す理由は inline_declaration）。
layer_decl_owning(owned) := object.union(object.remove(data.layer_decl, ["inline_owned_modules"]), {"inline_owned_modules": owned})

# kms_key_policy.provisioned を decl に差し替えた policy_plan（組み直す理由は inline_declaration）。
policy_plan_provisioning(decl) := object.union(object.remove(data.policy_plan, ["kms_key_policy"]), {"kms_key_policy": object.union(object.remove(data.policy_plan.kms_key_policy, ["provisioned"]), {"provisioned": decl})})

# 払い出しの module（decl.json の kms_key_policy.provisioned の正規の接頭辞）の3つの Bucket。PLAN-ROLE-07 と PLAN-AIO-07 は、結合した
# 入力に払い出した Bucket が無いと 00 で落ちるので、その2つを通す入力はこれを持つ。
service_bucket_names := {
	"s3": "tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an",
	"plan_output": "tabp-svc-dev-tfplan-123456789012-ap-northeast-1-an",
	"apply_output": "tabp-svc-dev-tfapply-123456789012-ap-northeast-1-an",
}

service_bucket(m, after) := {
	"address": sprintf("module.state_backend.module.service_backend[0].module.%s.aws_s3_bucket.this", [m]),
	"type": "aws_s3_bucket",
	"change": {"actions": ["create"], "after": after, "after_unknown": {}},
}

service_buckets := [service_bucket(m, {"arn": sprintf("arn:aws:s3:::%s", [n]), "bucket": n}) | some m, n in service_bucket_names]

# PLAN-ROLE-07 と PLAN-AIO-07 が共有するケース。払い出した Bucket の object に当たりうる Resource と、当たらない Resource。
service_object_resources := [
	"arn:aws:s3",
	"arn:aws:s3:",
	"arn:aws:s3::",
	"arn:aws",
	"arn:aws:s3:*",
	"arn:aws:s3:::tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an/workload/terraform.tfstate",
	"arn:aws:s3:::tabp-svc-dev-tfplan-123456789012-ap-northeast-1-an/pr/*",
	"arn:aws:s3:::tabp-svc-dev-tfapply-123456789012-ap-northeast-1-an/apply/*",
	"*",
	"arn:aws:s3:::*",
	"arn:aws:s3:::*/*",
	"arn:aws:s3:::tabp-svc-*/*",
	"arn:aws:s3:::tabp-*",
	"arn:aws:s3:::*-tfstate-*/x",
	"arn:*:s3:::tabp-svc-dev-tfplan-*",
	"arn:aws:s3:::tabp-svc-dev-tfstate-123456789012-ap-northeast-1-a?/*",
	"arn:aws:s3:::${aws:PrincipalTag/bucket}/*",
	"arn:aws:s3:::tabp-svc-${aws:PrincipalTag/env}-tfstate-123456789012-ap-northeast-1-an/x",
	"arn:${aws:partition}:s3:::tabp-svc-dev-tfapply-123456789012-ap-northeast-1-an/apply/x",
	"arn:aws:s3:::tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an${aws:username}",
]

service_object_unreached_resources := [
	"arn:aws:sqs",
	"arn:aws:kms:ap-northeast-1",
	"arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an/identity/terraform.tfstate",
	"arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an/pr/*",
	"arn:aws:s3:::tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an",
	"arn:aws:s3:::tabp-dev-*/*",
	"arn:aws:s3:::tabp-svc-stg-*/*",
	"arn:aws:s3:::tabp-svc-dev-tfstate-999999999999-*/*",
	"arn:aws:s3:::tabp-admin-tfstate-${aws:PrincipalAccount}/x",
	"arn:aws:s3:::tabp-svc-dev-tfstate-123456789012-ap-northeast-1-anx/*",
]

service_object_actions := ["s3:GetObject", "S3:PUTOBJECT", "s3:DeleteObjectVersion", "s3:GetObjectVersionTorrent", "s3:ListMultipartUploadParts", "s3:RenameObject", "s3:ObjectOwnerOverrideToBucketOwner", "s3:GetIncompleteUpload", "s3:*Annotation", "s3:GetIncomplete*", "s3:*", "*", "s3:Get*", "s3:*Object", "s3:G?tObject", "s?:GetObject", "s3:*Tagging", "s3:List*"]

service_object_unrelated_actions := ["s3:ListBucket", "s3:GetBucketPolicy", "s3:GetBucketObjectLockConfiguration", "s3:ListAllMyBuckets", "kms:Decrypt", "s3:*BucketPolicy", "iam:*"]
