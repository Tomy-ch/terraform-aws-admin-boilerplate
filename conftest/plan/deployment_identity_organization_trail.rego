# CI の plan と apply の role に付く Allow が組織の trail に許す範囲を、Sid や Condition で絞らずに検査する
# （deployment-identity/ADR-0201 決定13・17・18）。管理アカウントの ID は plan.deployment_identity_instances が渡す。
package plan.deployment_identity_organization_trail

import data.plan.lib

di := object.get(data.policy_plan, "deployment_identity", {})

cfg := object.get(di, "organization_trail", null)

wl := object.get(di, "workload", {})

well_formed if {
	is_object(cfg)
	object.keys(cfg) == {"region", "name"}
	is_string(cfg.region)
	regex.match(`^[a-z]{2}(-[a-z]+)+-[0-9]+$`, cfg.region)
	is_string(cfg.name)
	regex.match(`^[a-z][a-z0-9-]*-organization$`, cfg.name)
}

policy_keys := {
	"policy", "read_policy", "read_policy_2", "policy_2", "policy_3", "security_tooling", "security_tooling_read",
	"audit_evidence", "image_registry", "image_registry_read",
}

workload_addresses := {a | some k in policy_keys; a := object.get(wl, k, null); is_string(a)}

scanned[address] := k if {
	some k in policy_keys
	address := object.get(wl, k, null)
	is_string(address)
}

scanned[address] := "apply_inline" if {
	address := object.get(object.get(di, "apply_role", {}), "policy", null)
	is_string(address)
}

scanned[address] := "plan_inline" if {
	address := object.get(object.get(di, "plan_role", {}), "policy", null)
	is_string(address)
}

scanned[address] := "plan_managed" if {
	some address in object.get(object.get(di, "plan_role", {}), "managed_policies", [])
	is_string(address)
	not address in workload_addresses
}

placement := {
	"cloudtrail:createtrail": "security_tooling",
	"cloudtrail:startlogging": "security_tooling",
	"cloudtrail:updatetrail": "security_tooling",
	"cloudtrail:gettrailstatus": "security_tooling_read",
	"cloudtrail:listtags": "security_tooling_read",
}

describe_placement := {"cloudtrail:describetrails": "security_tooling_read"}

denied_actions := {
	"cloudtrail:stoplogging", "cloudtrail:deletetrail", "cloudtrail:puteventselectors", "cloudtrail:putinsightselectors",
	"cloudtrail:addtags", "cloudtrail:removetags",
}

doc(address) := r if {
	some r in lib.readable
	r.document.address == address
}

after(address) := c.rc.change.after if {
	some c in lib.changes
	c.rc.address == address
}

allows contains {"key": k, "address": address, "s": s} if {
	some address, k in scanned
	r := doc(address)
	some s in lib.statements(r.body)
	s.Effect == "Allow"
}

# instance_env と instance_management_account の既定は null で、型の検査が文字列との比較を拒むので、表記で読む。
security if sprintf("%v", [lib.instance_env]) == "security"

management := sprintf("%v", [lib.instance_management_account])

partition := parts[0][1] if {
	parts := regex.find_all_string_submatch_n(`^arn:(aws[a-z-]*):iam::[0-9]{12}:policy/`, object.get(after(wl.security_tooling), "arn", ""), 1)
	count(parts) == 1
}

owner_arn := sprintf("arn:%s:cloudtrail:%s:%s:trail/%s", [partition, cfg.region, management, cfg.name]) if {
	well_formed
	regex.match(`^[0-9]{12}$`, management)
}

create_arn := sprintf("arn:%s:cloudtrail:%s:*:trail/%s", [partition, cfg.region, cfg.name]) if well_formed

default owner_shown := "（組めない）"

owner_shown := owner_arn

default create_shown := "（組めない）"

create_shown := create_arn

allowed_resource(t) := create_arn if t == "cloudtrail:createtrail"

allowed_resource(t) := owner_arn if {
	placement[t]
	t != "cloudtrail:createtrail"
}

covers(s, t) if {
	some a in lib.lower_all(object.get(s, "Action", []))
	lib.iam_match(a, t)
}

covers(s, t) if {
	object.get(s, "NotAction", null) != null
	every a in lib.lower_all(s.NotAction) {
		not lib.iam_match(a, t)
	}
}

resource_ok(s, t) if {
	object.get(s, "NotResource", null) == null
	rs := lib.as_array(object.get(s, "Resource", []))
	count(rs) > 0
	every r in rs {
		r == allowed_resource(t)
	}
}

organization_trails := [a |
	some c in lib.changes
	c.rc.type == "aws_cloudtrail"
	a := object.get(c.rc.change, "after", {})
	object.get(a, "is_organization_trail", false) == true
]

# Log Group の ARN で region を代える前提: CloudTrail の配送先の Log Group は trail の home の region に在る。
trail_region(t) := t.region if is_string(object.get(t, "region", null))

trail_region(t) := parts[0][1] if {
	not is_string(object.get(t, "region", null))
	parts := regex.find_all_string_submatch_n(`^arn:aws[a-z-]*:logs:([a-z0-9-]+):[0-9]{12}:log-group:[^:]+:\*$`, object.get(t, "cloud_watch_logs_group_arn", ""), 1)
	count(parts) == 1
}

shown_region(t) := r if {
	r := trail_region(t)
} else := "（読めない）"

trail_matches(t) if {
	object.get(t, "name", null) == cfg.name
	trail_region(t) == cfg.region
}

# --- PLAN-DIOT-00 ---

deny contains msg if {
	not well_formed
	msg := "[PLAN-DIOT-00] data.policy_plan.deployment_identity.organization_trail が、region（AWS のリージョンの名前）と name（<project>-organization）だけを持つ object ではありません"
}

deny contains msg if {
	well_formed
	count(organization_trails) != 1
	msg := sprintf("[PLAN-DIOT-00] 入力に、組織の trail（is_organization_trail が true の aws_cloudtrail）がちょうど1つありません（%d）", [count(organization_trails)])
}

deny contains msg if {
	well_formed
	some t in organization_trails
	not trail_matches(t)
	msg := sprintf("[PLAN-DIOT-00] 入力の組織の trail（name %v、home の region %v。region が plan で決まらなければ cloud_watch_logs_group_arn から読む）が、宣言 organization_trail（name %s、region %s）と一致しないか、region を読めません", [object.get(t, "name", null), shown_region(t), cfg.name, cfg.region])
}

deny contains msg if {
	security
	not is_string(object.get(wl, "security_tooling", null))
	msg := "[PLAN-DIOT-00] data.policy_plan.deployment_identity.workload.security_tooling がありません"
}

deny contains msg if {
	security
	well_formed
	not regex.match(`^[0-9]{12}$`, management)
	msg := sprintf("[PLAN-DIOT-00] env が security の instance の評価に、管理アカウントの ID（lib.instance_management_account）が12桁の数字で渡されていません（%s）", [management])
}

deny contains msg if {
	security
	is_string(object.get(wl, "security_tooling", null))
	not partition
	msg := sprintf("[PLAN-DIOT-00] %s の ARN が plan で決まっていないか、IAM の policy の ARN ではありません。partition を決められません", [wl.security_tooling])
}

deny contains msg if {
	some address, _ in scanned
	after(address)
	not doc(address)
	msg := sprintf("[PLAN-DIOT-00] %s の文書が plan で決まっていないか、JSON として読めません。読めない文書の Allow は見られません", [address])
}

# --- PLAN-DIOT-01: 許す Action と Resource ---

deny contains msg if {
	some x in allows
	some t in denied_actions
	covers(x.s, t)
	msg := sprintf("[PLAN-DIOT-01] %s の Allow が %s を許しています。trail の削除・logging の停止・selector と tag の書き込みは与えません（deployment-identity/ADR-0201 決定18）", [x.address, t])
}

deny contains msg if {
	not security
	some x in allows
	some t, _ in object.union(placement, describe_placement)
	covers(x.s, t)
	msg := sprintf("[PLAN-DIOT-01] %s の Allow が %s を許しています。組織の trail の権限は、env が security の instance にだけ置きます（deployment-identity/ADR-0201 決定13）", [x.address, t])
}

deny contains msg if {
	security
	some x in allows
	some t, _ in placement
	covers(x.s, t)
	not resource_ok(x.s, t)
	msg := sprintf("[PLAN-DIOT-01] %s の Allow が %s を %v に許しています。StartLogging・UpdateTrail・GetTrailStatus・ListTags は管理アカウントの組織の trail（%s）、CreateTrail は %s に限ってください（deployment-identity/ADR-0201 決定13）", [x.address, t, object.get(x.s, "Resource", object.get(x.s, "NotResource", null)), owner_shown, create_shown])
}

# --- PLAN-DIOT-02: 文と policy の分け方 ---

deny contains msg if {
	security
	some x in allows
	some t, k in object.union(placement, describe_placement)
	covers(x.s, t)
	x.key != k
	msg := sprintf("[PLAN-DIOT-02] %s の Allow が %s を許しています。この Action は %v にだけ置きます（deployment-identity/ADR-0201 決定13・17）", [x.address, t, object.get(wl, k, k)])
}

deny contains msg if {
	some x in allows
	covers(x.s, "cloudtrail:createtrail")
	lib.lower_all(object.get(x.s, "Action", [])) != ["cloudtrail:createtrail"]
	msg := sprintf("[PLAN-DIOT-02] %s の CreateTrail を許す Allow が、CreateTrail だけを Action に持つ作成専用の文ではありません（deployment-identity/ADR-0201 決定13）", [x.address])
}

deny contains msg if {
	some x in allows
	covers(x.s, "cloudtrail:describetrails")
	lib.lower_all(object.get(x.s, "Action", [])) != ["cloudtrail:describetrails"]
	msg := sprintf("[PLAN-DIOT-02] %s の DescribeTrails を許す Allow が、DescribeTrails だけを Action に持つ文ではありません（deployment-identity/ADR-0201 決定13）", [x.address])
}

# --- PLAN-DIOT-03: 在るべき文 ---

required := {
	"security_tooling": [
		{"actions": ["cloudtrail:createtrail"], "resource": create_arn},
		{"actions": ["cloudtrail:startlogging", "cloudtrail:updatetrail"], "resource": owner_arn},
	],
	"security_tooling_read": [
		{"actions": ["cloudtrail:gettrailstatus", "cloudtrail:listtags"], "resource": owner_arn},
		{"actions": ["cloudtrail:describetrails"], "resource": "*"},
	],
}

deny contains msg if {
	security
	some k, wants in required
	some want in wants
	not present(k, want)
	msg := sprintf("[PLAN-DIOT-03] %v に、Action %v だけを %s に許す、Condition の無い Allow がありません（deployment-identity/ADR-0201 決定13）", [object.get(wl, k, k), want.actions, want.resource])
}

present(k, want) if {
	some x in allows
	x.key == k
	sort(lib.lower_all(object.get(x.s, "Action", []))) == want.actions
	lib.as_array(object.get(x.s, "Resource", [])) == [want.resource]
	object.get(x.s, "Condition", null) == null
	object.get(x.s, "NotResource", null) == null
}
