# deployment-identity の plan の role の権限（ADR-0602 決定13、deployment-identity/ADR-0201 決定8・17）。
package plan.deployment_identity_plan_role

import data.plan.deployment_identity_bootstrap_assume as bootstrap_assume
import data.plan.lib

cfg := object.get(object.get(data.policy_plan, "deployment_identity", {}), "plan_role", {})

default target := ""

target := object.get(cfg, "policy", "")

default role := ""

role := object.get(cfg, "role", "")

read_verbs := ["get", "list", "describe", "head"]

# 入力に Bucket の resource が無いので、plan の出力の Bucket を address で引けない。名前の形で見る。
plan_output_key := `^arn:aws:s3:::[^/*?]+-tfplan-[^/*?]+/(pr|branch)/\*$`

plan_output(resource) if {
	regex.match(plan_output_key, resource)
	not lib.policy_variable(resource)
}

# plan の role に付けてよい customer managed policy の address（deployment-identity/ADR-0201 決定17）。評価している instance の
# env でない env に限った policy（lib.env_excluded）は除く。
raw_managed_policies := object.get(cfg, "managed_policies", [])

managed_policies := [p | some p in raw_managed_policies; not p in lib.env_excluded] if is_array(raw_managed_policies)

else := raw_managed_policies

well_formed_managed if {
	is_array(managed_policies)
	every p in managed_policies {
		is_string(p)
		p != ""
	}
}

allows contains {"path": r.document.path, "statement": s} if {
	some r in lib.readable
	r.document.type == "aws_iam_role_policy"
	r.document.attr == "policy"
	r.document.address == target
	some s in lib.statements(r.body)
	s.Effect == "Allow"
}

allows contains {"path": r.document.path, "statement": s} if {
	well_formed_managed
	some r in lib.readable
	r.document.type == "aws_iam_policy"
	r.document.attr == "policy"
	r.document.address in managed_policies
	some s in lib.statements(r.body)
	s.Effect == "Allow"
}

read_only(action) if {
	parts := split(action, ":")
	count(parts) == 2
	some v in read_verbs
	startswith(parts[1], v)
}

# 動詞が読み取りの形でない読み取りの Action（deployment-identity/ADR-0201 決定13）。
read_actions := object.get(cfg, "read_actions", [])

# 宣言に許す動詞。ほかの動詞の書き込みを読み取りとして通さないよう、拒む動詞ではなく許す動詞を挙げる。
declared_read_verbs := {"view", "simulate"}

read_action_shaped(x) if {
	is_string(x)
	regex.match(`^[A-Za-z0-9-]+:[A-Za-z0-9]+$`, x)
}

declared_read_verb(x) if {
	some v in declared_read_verbs
	startswith(split(lower(x), ":")[1], v)
}

declared_reads := {lower(x) | some x in read_actions; read_action_shaped(x); declared_read_verb(x)} if {
	is_array(read_actions)
} else := set()

read_only(action) if action in declared_reads

allowed_actions := {action | some a in allows; some action in lib.lower_all(object.get(a.statement, "Action", []))}

after(address) := c.rc.change.after if {
	some c in lib.changes
	c.rc.address == address
}

role_name := after(role).name

expected_managed := [object.get(after(p), "arn", null) | some p in managed_policies] if well_formed_managed

else := []

policy_name := object.get(after(target), "name", null)

# policy の resource は role を名前で指すので、名前が unknown なものはどの role に付くか読めない。
attached contains {"path": c.path, "address": c.rc.address, "type": c.rc.type, "after": c.rc.change.after, "unknown": c.rc.change.after_unknown} if {
	some c in lib.changes
	c.rc.type in {"aws_iam_role_policy", "aws_iam_role_policy_attachment", "aws_iam_role_policies_exclusive", "aws_iam_role_policy_attachments_exclusive"}
}

role_key(a) := "role_name" if endswith(a.type, "_exclusive")

role_key(a) := "role" if not endswith(a.type, "_exclusive")

on_plan_role(a) if object.get(a.after, role_key(a), null) == role_name

exclusive(type) := {a | some a in attached; a.type == type; on_plan_role(a)}

deny contains msg if {
	count({d | some d in lib.documents; d.type == "aws_iam_role_policy"; d.address == target}) == 0
	msg := sprintf("[PLAN-ROLE-00] plan の role の policy %q が入力にありません。address が変わったなら data.policy_plan.deployment_identity.plan_role を直してください", [target])
}

role_known if is_string(role_name)

deny contains msg if {
	not role_known
	msg := sprintf("[PLAN-ROLE-00] plan の role %q の名前が入力にありません。address が変わったなら data.policy_plan.deployment_identity.plan_role を直してください", [role])
}

deny contains msg if {
	not well_formed_managed
	msg := sprintf("[PLAN-ROLE-00] data.policy_plan.deployment_identity.plan_role.managed_policies が、空でない文字列の配列ではありません: %v", [managed_policies])
}

deny contains msg if {
	well_formed_managed
	some p in managed_policies
	not managed_arn_known(p)
	msg := sprintf("[PLAN-ROLE-00] plan の role に付ける policy %s が入力にないか、ARN が plan で決まっていません。address が変わったなら data.policy_plan.deployment_identity.plan_role を直してください", [p])
}

managed_arn_known(p) if is_string(after(p).arn)

deny contains msg if {
	not is_array(read_actions)
	msg := sprintf("[PLAN-ROLE-00] data.policy_plan.deployment_identity.plan_role.read_actions が配列ではありません: %v", [read_actions])
}

deny contains msg if {
	some x in read_actions
	not read_action_shaped(x)
	msg := sprintf("[PLAN-ROLE-00] data.policy_plan.deployment_identity.plan_role.read_actions の %v が、wildcard を含まない <service>:<Action> の文字列ではありません", [x])
}

deny contains msg if {
	some x in read_actions
	read_action_shaped(x)
	not declared_read_verb(x)
	msg := sprintf("[PLAN-ROLE-00] data.policy_plan.deployment_identity.plan_role.read_actions の %s の動詞が %v のどれでも始まりません。読み取りとして宣言できるのは、この動詞の Action だけです", [x, declared_read_verbs])
}

deny contains msg if {
	some x in read_actions
	read_action_shaped(x)
	not lower(x) in allowed_actions
	msg := sprintf("[PLAN-ROLE-00] data.policy_plan.deployment_identity.plan_role.read_actions の %s は、plan の role の Allow で使われていません。使わなくなったなら宣言から外してください", [x])
}

deny contains msg if {
	some a in allows
	some k in ["NotAction", "NotResource"]
	a.statement[k]
	msg := sprintf("[PLAN-ROLE-01] %s: plan の role の Allow が %s を使っています。許す Action と Resource を列挙してください", [a.path, k])
}

deny contains msg if {
	some a in allows
	some action in lib.lower_all(object.get(a.statement, "Action", []))
	action != "s3:putobject"
	not read_only(action)
	not bootstrap_read_assume(a.statement, action)
	msg := sprintf("[PLAN-ROLE-02] %s: plan の role の Allow に変更系の Action %s があります（ADR-0602 決定13）", [a.path, action])
}

# メンバーの立ち上げの読み取りの role の引き受けは、書き込みを与えない（organization-baseline/ADR-0203）。形は PLAN-ASSUME-01 が見る。
bootstrap_read_assume(s, "sts:assumerole") if {
	resources := lib.as_array(object.get(s, "Resource", []))
	count(resources) > 0
	every r in resources {
		is_string(r)
		regex.match(bootstrap_assume.bootstrap_read_role_arn, r)
	}
}

deny contains msg if {
	some a in allows
	"s3:putobject" in lib.lower_all(object.get(a.statement, "Action", []))
	some resource in lib.as_array(object.get(a.statement, "Resource", []))
	not plan_output(resource)
	msg := sprintf("[PLAN-ROLE-03] %s: plan の role の s3:PutObject の Resource %s が、plan の出力の Bucket の pr/* か branch/* ではないか、policy 変数を含みます", [a.path, resource])
}

deny contains msg if {
	some a in allows
	"s3:putobject" in lib.lower_all(object.get(a.statement, "Action", []))
	count(lib.as_array(object.get(a.statement, "Resource", []))) == 0
	msg := sprintf("[PLAN-ROLE-03] %s: plan の role の s3:PutObject に Resource がありません", [a.path])
}

# exclusive の2つは権限を足さず、宣言の外で付いた policy を外すので、ここでは見ない。
deny contains msg if {
	some a in attached
	a.type == "aws_iam_role_policy"
	on_plan_role(a)
	a.address != target
	msg := sprintf("[PLAN-ROLE-04] %s: %s が plan の role に権限を足しています。plan の role の inline policy は %s だけに置いてください", [a.path, a.address, target])
}

deny contains msg if {
	some a in attached
	a.type == "aws_iam_role_policy_attachment"
	on_plan_role(a)
	object.get(a.unknown, "policy_arn", false) != true
	not declared_attachment(a)
	msg := sprintf("[PLAN-ROLE-04] %s: %s が plan の role に付ける policy が %v のどれでもありません", [a.path, a.address, expected_managed])
}

# policy の ARN が plan で決まらないとき、expected_managed は null を持つ。null を一致と数えない。
declared_attachment(a) if {
	p := object.get(a.after, "policy_arn", null)
	is_string(p)
	p in expected_managed
}

deny contains msg if {
	some a in attached
	a.type == "aws_iam_role_policy_attachment"
	on_plan_role(a)
	object.get(a.unknown, "policy_arn", false) == true
	msg := sprintf("[PLAN-ROLE-04] %s: %s の policy_arn を plan で読めません", [a.path, a.address])
}

deny contains msg if {
	some a in attached
	object.get(a.unknown, role_key(a), false) == true
	msg := sprintf("[PLAN-ROLE-04] %s: %s がどの role に付くかを plan で読めません", [a.path, a.address])
}

deny contains msg if {
	is_string(role_name)
	some type in ["aws_iam_role_policies_exclusive", "aws_iam_role_policy_attachments_exclusive"]
	count(exclusive(type)) != 1
	msg := sprintf("[PLAN-ROLE-04] plan の role %s の %s が %d 件です（1件を期待）", [role_name, type, count(exclusive(type))])
}

deny contains msg if {
	some a in exclusive("aws_iam_role_policies_exclusive")
	object.get(a.after, "policy_names", null) != [policy_name]
	msg := sprintf("[PLAN-ROLE-04] %s: %s の policy_names が %v ではありません", [a.path, a.address, [policy_name]])
}

# policy_arns は set なので、順序を問わずに比べる。
deny contains msg if {
	some a in exclusive("aws_iam_role_policy_attachments_exclusive")
	not same_arns(object.get(a.after, "policy_arns", null))
	msg := sprintf("[PLAN-ROLE-04] %s: %s の policy_arns が %v ではありません", [a.path, a.address, expected_managed])
}

same_arns(arns) if {
	is_array(arns)
	sort(arns) == sort(expected_managed)
}

# service の名前の側の wildcard（*:GetSecretValue）は PLAN-ROLE-02 の動詞の判定を通り、どの service を許すかが読めない。
deny contains msg if {
	some a in allows
	some action in lib.lower_all(object.get(a.statement, "Action", []))
	not regex.match(`^[a-z0-9-]+:`, action)
	msg := sprintf("[PLAN-ROLE-05] %s: plan の role の Allow の Action %s の service の名前が、wildcard を含むか読めません", [a.path, action])
}

# reference の plan とメンバーの形では、root ごとの宣言（env_deployment_identity_plan_reads が照らす）の和集合の外の Action を落とす
# （deployment-identity/ADR-0201 決定8）。立ち上げの読み取りの role の引き受けは、メンバーの立ち上げの間だけ現れるので宣言の外に置く。
plan_reads := object.get(data.policy_plan, "deployment_identity_plan_reads", {})

plan_reads_policies := object.get(plan_reads, "policies", {})

plan_reads_roots := object.get(plan_reads, "roots", [])

distinct_strings(xs) if {
	is_array(xs)
	count(xs) > 0
	every x in xs { is_string(x) }
	count({x | some x in xs}) == count(xs)
}

# 宣言の形が崩れていれば、和集合は使わずに空とし、どの Action も落とす。メンバーの形は管理アカウントだけの policy を宣言から
# 外すので、address の集合の一致はここでは見ない（env の入力で PLAN-PREAD-00 が見る）。
well_formed_plan_reads if {
	distinct_strings(plan_reads_roots)
	is_object(plan_reads_policies)
	count(plan_reads_policies) > 0
	every _, vs in plan_reads_policies {
		is_array(vs)
		count(vs) > 0
		every v in vs {
			is_object(v)
			object.keys(v) == {"roots", "actions"}
			distinct_strings(v.roots)
			every r in v.roots { r in plan_reads_roots }
			distinct_strings(v.actions)
			every x in v.actions { regex.match(`^[a-z0-9-]+:[A-Za-z0-9]+$`, x) }
			count({lower(x) | some x in v.actions}) == count(v.actions)
		}
		every r in plan_reads_roots { count([v | some v in vs; r in v.roots]) <= 1 }
	}
}

declared_plan_actions := {lower(x) |
	some _, vs in plan_reads_policies
	some v in vs
	some x in v.actions
# sample:replace-begin
} | lib.sample_plan_read_action_set if well_formed_plan_reads
# sample:replace-with
# = } if well_formed_plan_reads
# sample:replace-end

else := set()

# 本リポジトリの CI の role に、払い出した Bucket の object の読み書きを与えない（state-backend/ADR-0002 決定4、repository-wide/
# ADR-0604 決定16）。判定は lib/service_buckets.rego による。
deny contains msg if {
	some a in allows
	some arn in lib.provisioned_bucket_arns
	some action in lib.object_actions(a.statement)
	some resource in lib.object_reaching_resources(a.statement, arn)
	msg := sprintf("[PLAN-ROLE-07] %s: plan の role の Allow が、払い出した Bucket %s の object に当たりうる Resource %s に、s3 の object の操作 %s を許しています（state-backend/ADR-0002 決定4）", [a.path, arn, resource, action])
}

deny contains msg if {
	some s in lib.unreadable_provisioned_buckets
	msg := sprintf("[PLAN-ROLE-00] %s: 払い出しの module の Bucket %s が同じファイルに無いか、ARN を plan で読めません。PLAN-ROLE-07 がその Bucket を照らせません", [s.path, s.address])
}

# メンバーの形の instance は、払い出しを置かないもの（state-backend/ADR-0002 決定1）も評価するので、1件以上を求めるのは結合した入力だけである。
deny contains msg if {
	not lib.member_form
	count(lib.provisioned_bucket_arns) == 0
	msg := "[PLAN-ROLE-00] 入力に払い出した Bucket がありません。PLAN-ROLE-07 が照らす対象が0件です。払い出しの module の address が変わったなら data.policy_plan.kms_key_policy.provisioned を直してください"
}

deny contains msg if {
	some a in allows
	some action in lib.lower_all(object.get(a.statement, "Action", []))
	not action in declared_plan_actions
	not bootstrap_read_assume(a.statement, action)
	msg := sprintf("[PLAN-ROLE-06] %s: plan の role の Allow の Action %s が、data.policy_plan.deployment_identity_plan_reads.policies のどの宣言にもありません", [a.path, action])
}
