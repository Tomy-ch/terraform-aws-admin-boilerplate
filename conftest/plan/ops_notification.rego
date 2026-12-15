# ops-notification の合成の不変条件（ops-notification/ADR-0001・0101・0102・0201、ADR-0301 決定7・12）。Topic Policy と Key Policy と
# IAM は別の module が組むので、送り手と publish する role が両方の文書で一致することを、ここで突き合わせる。
package plan.ops_notification

import data.plan.lib

decl := data.policy_plan.ops_notification

# 呼び出しの module の接頭辞から、us-east-1 の Topic を置くか（入力 notify_global_metric_alarms）への宣言。置く形と置かない形の
# 両方を見る（ops-notification/ADR-0001 決定1・保証範囲）。宣言の address は、呼び出しの接頭辞の後ろの相対の address である。
calls := object.get(decl, "calls", null)

placed(m) if calls[m].us_east_1 == true

unplaced(m) if calls[m].us_east_1 == false

common_paths := [
	["topic"], ["topic_policy"], ["key_policy"],
	["heartbeat", "role"], ["heartbeat", "policy"], ["heartbeat", "schedule_group"], ["heartbeat", "schedule"],
	["chat", "role"], ["chat", "policy"], ["chat", "attachments"], ["chat", "configuration"],
]

us_east_1_paths := [
	["us_east_1", "topic"], ["us_east_1", "topic_policy"], ["us_east_1", "key"], ["us_east_1", "alias"], ["us_east_1", "key_policy"],
	["heartbeat", "us_east_1_schedule_group"], ["heartbeat", "us_east_1_schedule"],
]

address_paths := array.concat(common_paths, us_east_1_paths)

declared_string(path) if {
	v := object.get(decl, path, null)
	is_string(v)
	v != ""
}

deny contains msg if {
	some path in address_paths
	not declared_string(path)
	msg := sprintf("[PLAN-NOTIFY-00] 宣言の policy_plan.ops_notification.%s が、空でない文字列ではありません", [concat(".", path)])
}

valid_call(m, c) if {
	is_string(m)
	startswith(m, "module.")
	endswith(m, ".")
	is_boolean(object.get(c, "us_east_1", null))
}

deny contains msg if {
	not is_object(calls)
	msg := "[PLAN-NOTIFY-00] 宣言の policy_plan.ops_notification.calls が、呼び出しの接頭辞から {\"us_east_1\": bool} への object ではありません"
}

deny contains msg if {
	some m, c in calls
	not valid_call(m, c)
	msg := sprintf("[PLAN-NOTIFY-00] 宣言の policy_plan.ops_notification.calls の %v が、module. で始まり . で終わる接頭辞から {\"us_east_1\": bool} への組ではありません", [m])
}

# 片方の形の呼び出しを失った宣言は、その形を何も見ずに通るので落とす。
deny contains msg if {
	is_object(calls)
	count({m | some m, _ in calls; placed(m)}) == 0
	msg := "[PLAN-NOTIFY-00] 宣言の policy_plan.ops_notification.calls に、us-east-1 の Topic を置く呼び出し（us_east_1 が true）がありません"
}

deny contains msg if {
	is_object(calls)
	count({m | some m, _ in calls; unplaced(m)}) == 0
	msg := "[PLAN-NOTIFY-00] 宣言の policy_plan.ops_notification.calls に、us-east-1 の Topic を置かない呼び出し（us_east_1 が false）がありません"
}

string_set(xs) if {
	is_array(xs)
	count(xs) > 0
	every x in xs {
		is_string(x)
	}
}

deny contains msg if {
	some path in [["publishers"], ["us_east_1", "publishers"], ["chat", "read_actions"]]
	not string_set(object.get(decl, path, null))
	msg := sprintf("[PLAN-NOTIFY-00] 宣言の policy_plan.ops_notification.%s が、空でない文字列の配列ではありません", [concat(".", path)])
}

# 呼び出し m の宣言の path の address。
addr(m, path) := concat("", [m, object.get(decl, path, "")]) if declared_string(path)

after(address) := c.rc.change.after if {
	some c in lib.changes
	c.rc.address == address
	is_object(c.rc.change.after)
}

expected_paths(m) := common_paths if unplaced(m)

expected_paths(m) := address_paths if placed(m)

deny contains msg if {
	some m, _ in calls
	some path in expected_paths(m)
	address := addr(m, path)
	not after(address)
	msg := sprintf("[PLAN-NOTIFY-00] 宣言の policy_plan.ops_notification.%s の %s が入力にありません。address が変わったなら宣言を直してください", [concat(".", path), address])
}

# 置かない呼び出しに、us-east-1 の構成物が1つでも残っていれば落とす（部分の欠けは上の規則が落とす）。index key を除いた
# address で比べ、宣言の index と違う instance も数える。region では見ない。provider の region が us-east-1 なら、常に置く
# Topic も us-east-1 に在る。
deny contains msg if {
	some m, _ in calls
	unplaced(m)
	some path in us_east_1_paths
	address := addr(m, path)
	some c in lib.changes
	lib.strip_index(c.rc.address) == lib.strip_index(address)
	msg := sprintf("[PLAN-NOTIFY-00] %s が入力に在ります。%s は us-east-1 の Topic を置かない呼び出しです（宣言 calls）", [c.rc.address, m])
}

# 置く条件を持つ前の呼び出し（module.us_east_1_topic）の構成物は、removed で state から外すだけにする（usecases/ops-notification の
# main.tf の removed、deployment-identity/ADR-0201 決定18）。forget の外の操作で残れば、置き方の照合の外に残るので落とす。
retired_module := "module.us_east_1_topic."

# 削除は lib.changes に載らないので、入力を直に読む。
deny contains msg if {
	some m, _ in calls
	some f in input
	some rc in f.contents.resource_changes
	startswith(rc.address, concat("", [m, retired_module]))
	not rc.change.actions == ["forget"]
	msg := sprintf("[PLAN-NOTIFY-00] %s が %v です。置く条件を持つ前の呼び出しの構成物は、removed で state から外すだけにします", [rc.address, rc.change.actions])
}

# 突き合わせに使う値。plan で決まらなければ比べられないので落とす。
common_values := [
	["topic", "arn"],
	["heartbeat", "role", "arn"], ["heartbeat", "role", "name"], ["heartbeat", "schedule_group", "arn"],
	["chat", "role", "arn"], ["chat", "policy", "arn"],
]

us_east_1_values := [["us_east_1", "topic", "arn"], ["heartbeat", "us_east_1_schedule_group", "arn"]]

expected_values(m) := common_values if unplaced(m)

expected_values(m) := array.concat(common_values, us_east_1_values) if placed(m)

value(m, path) := v if {
	address := addr(m, array.slice(path, 0, count(path) - 1))
	v := object.get(after(address), path[count(path) - 1], null)
	is_string(v)
}

deny contains msg if {
	some m, _ in calls
	some path in expected_values(m)
	address := addr(m, array.slice(path, 0, count(path) - 1))
	after(address)
	not value(m, path)
	msg := sprintf("[PLAN-NOTIFY-00] %s の %s が plan で決まりません。tests/policy-input.tftest.hcl の override_resource で与えてください", [address, path[count(path) - 1]])
}

# 読む文書。plan で決まらないか読めなければ、それを見る規則が黙るので 00 で落とす。
common_documents := [
	[["topic_policy"], "policy"], [["key_policy"], "policy"], [["heartbeat", "policy"], "policy"],
	[["chat", "policy"], "policy"], [["heartbeat", "role"], "assume_role_policy"], [["chat", "role"], "assume_role_policy"],
]

us_east_1_documents := [[["us_east_1", "topic_policy"], "policy"], [["us_east_1", "key_policy"], "policy"]]

expected_documents(m) := common_documents if unplaced(m)

expected_documents(m) := array.concat(common_documents, us_east_1_documents) if placed(m)

readable_document(address, attr) if {
	a := after(address)
	is_string(a[attr])
	json.is_valid(a[attr])
}

deny contains msg if {
	some m, _ in calls
	some p in expected_documents(m)
	address := addr(m, p[0])
	some c in lib.changes
	c.rc.address == address
	not readable_document(address, p[1])
	msg := sprintf("[PLAN-NOTIFY-00] %s の %s が plan で決まらないか、JSON の文書として読めません", [address, p[1]])
}

body(address) := b if {
	some r in lib.readable
	r.document.address == address
	b := r.body
}

topic_arn(m) := value(m, ["topic", "arn"])

us_east_1_topic_arn(m) := value(m, ["us_east_1", "topic", "arn"]) if placed(m)

account(m) := split(topic_arn(m), ":")[4]

region(m) := split(topic_arn(m), ":")[3]

# 呼び出し m が置く Topic の ARN の並び。provider の region、置くなら us-east-1 の順。
topic_arns(m) := array.concat([topic_arn(m)], [a | placed(m); a := us_east_1_topic_arn(m)])

# Topic ごとの文書と送り手。provider の region の Topic と、置く呼び出しの us-east-1 の Topic（ops-notification/ADR-0001 決定1）。
topics contains {"call": m, "arn": topic_arn(m), "topic_policy": addr(m, ["topic_policy"]), "key_policy": addr(m, ["key_policy"]), "publishers": {p | some p in decl.publishers}} if {
	some m, _ in calls
}

topics contains {"call": m, "arn": us_east_1_topic_arn(m), "topic_policy": addr(m, ["us_east_1", "topic_policy"]), "key_policy": addr(m, ["us_east_1", "key_policy"]), "publishers": {p | some p in decl.us_east_1.publishers}} if {
	some m, _ in calls
	placed(m)
}

service_principals(b) := {p |
	some s in lib.statements(b)
	s.Effect == "Allow"
	is_object(s.Principal)
	some p in lib.as_array(object.get(s.Principal, "Service", []))
}

deny contains msg if {
	some t in topics
	got := service_principals(body(t.topic_policy))
	got != t.publishers
	msg := sprintf("[PLAN-NOTIFY-01] %s の送り手 %v が、宣言の送り手 %v と一致しません（ops-notification/ADR-0101）", [t.topic_policy, sort(got), sort(t.publishers)])
}

deny contains msg if {
	some t in topics
	got := service_principals(body(t.key_policy))
	got != t.publishers
	msg := sprintf("[PLAN-NOTIFY-01] %s のサービス principal %v が、宣言の送り手 %v と一致しません。Topic Policy と Key Policy の送り手は同じにします", [t.key_policy, sort(got), sort(t.publishers)])
}

# EventBridge は aws:Source* を受けないので、Key Policy は暗号化コンテキストで Topic を限る（modules/kms）。
events_names_topic(b, arn) if {
	some s in lib.statements(b)
	s.Effect == "Allow"
	"events.amazonaws.com" in lib.as_array(object.get(object.get(s, "Principal", {}), "Service", []))
	arn in lib.limiting_values(s, "kms:encryptioncontext:aws:sns:topicarn")
}

deny contains msg if {
	some t in topics
	"events.amazonaws.com" in t.publishers
	b := body(t.key_policy)
	not events_names_topic(b, t.arn)
	msg := sprintf("[PLAN-NOTIFY-02] %s の events.amazonaws.com の文が、暗号化コンテキスト aws:sns:topicArn で Topic %s を名指しません", [t.key_policy, t.arn])
}

# IAM で Topic へ publish できる role（inline policy の Allow の Action が sns:Publish に当たり、Resource が Topic に当たる）。
role_arn_by_name := {c.rc.change.after.name: c.rc.change.after.arn |
	some c in lib.changes
	c.rc.type == "aws_iam_role"
	is_object(c.rc.change.after)
	is_string(c.rc.change.after.name)
	is_string(c.rc.change.after.arn)
}

grants_publish(s, arn) if {
	s.Effect == "Allow"
	publish_action(s)
	reaches_topic(s, arn)
}

publish_action(s) if {
	some a in lib.as_array(object.get(s, "Action", []))
	lib.iam_match(lower(a), "sns:publish")
}

publish_action(s) if {
	"NotAction" in object.keys(s)
	not excludes_publish(s)
}

excludes_publish(s) if {
	some a in lib.as_array(s.NotAction)
	lib.iam_match(lower(a), "sns:publish")
}

reaches_topic(s, arn) if {
	some res in lib.as_array(object.get(s, "Resource", []))
	lib.iam_match(res, arn)
}

reaches_topic(s, _) if "NotResource" in object.keys(s)

deny contains msg if {
	some t in topics
	some r in lib.readable
	r.document.type == "aws_iam_role_policy"
	some s in lib.statements(r.body)
	s.Effect == "Allow"
	publish_action(s)
	some res in lib.as_array(object.get(s, "Resource", []))
	lib.policy_variable(res)
	lib.iam_match(lib.policy_variable_as_wildcard(res), t.arn)
	msg := sprintf("[PLAN-NOTIFY-03] %s の Allow の Resource %s が policy 変数（${...}）を含み、Topic %s へ publish できるかが plan で決まりません。policy 変数を使わずに値を書いてください（ADR-0402 決定21）", [r.document.address, res, t.arn])
}

publishing_policies contains {"address": r.document.address, "role": object.get(c.rc.change.after, "role", null), "topic": t.arn} if {
	some t in topics
	some r in lib.readable
	r.document.type == "aws_iam_role_policy"
	some c in lib.changes
	c.rc.address == r.document.address
	some s in lib.statements(r.body)
	grants_publish(s, t.arn)
}

iam_publishers(arn) := {role_arn_by_name[p.role] | some p in publishing_policies; p.topic == arn}

# 付け先の role を入力から引けない policy を黙って数えから落とさない。
deny contains msg if {
	some p in publishing_policies
	not role_arn_by_name[p.role]
	msg := sprintf("[PLAN-NOTIFY-03] %s が Topic へ publish できるが、付け先の role %v が入力に無いか、その arn が plan で決まりません", [p.address, object.get(p, "role", null)])
}

key_publishers(t) := {a |
	some s in lib.statements(body(t.key_policy))
	s.Effect == "Allow"
	some v in lib.limiting_values(s, "kms:viaservice")
	startswith(v, "sns.")
	t.arn in lib.limiting_values(s, "kms:encryptioncontext:aws:sns:topicarn")
	some a in lib.as_array(object.get(object.get(s, "Principal", {}), "AWS", []))
}

deny contains msg if {
	some t in topics
	iam_publishers(t.arn) != key_publishers(t)
	msg := sprintf("[PLAN-NOTIFY-03] IAM で Topic へ sns:Publish を持つ role %v と、%s が SNS 経由で Topic %s に許す role %v が一致しません", [sort(iam_publishers(t.arn)), t.key_policy, t.arn, sort(key_publishers(t))])
}

trust(address) := json.unmarshal(after(address).assume_role_policy) if is_string(after(address).assume_role_policy)

# 置いた schedule group の ARN の並び。provider の region、置くなら us-east-1 の順（ops-notification/ADR-0102 決定2）。
group_arns(m) := array.concat([value(m, ["heartbeat", "schedule_group", "arn"])], [a | placed(m); a := value(m, ["heartbeat", "us_east_1_schedule_group", "arn"])])

heartbeat_trust(m) := {
	"Version": "2012-10-17",
	"Statement": [{
		"Effect": "Allow",
		"Principal": {"Service": "scheduler.amazonaws.com"},
		"Action": "sts:AssumeRole",
		"Condition": {"StringEquals": {"aws:SourceAccount": account(m), "aws:SourceArn": group_arns(m)}},
	}],
}

deny contains msg if {
	some m, _ in calls
	role := addr(m, ["heartbeat", "role"])
	after(role)
	not trust(role) == heartbeat_trust(m)
	msg := sprintf("[PLAN-NOTIFY-04] %s の信頼が、scheduler.amazonaws.com を aws:SourceAccount と、置いた schedule group の aws:SourceArn（StringEquals）で限る1文ではありません", [role])
}

chat_trust(m) := {
	"Version": "2012-10-17",
	"Statement": [{"Effect": "Allow", "Principal": {"Service": "chatbot.amazonaws.com"}, "Action": "sts:AssumeRole", "Condition": {"StringEquals": {"aws:SourceAccount": account(m)}}}],
}

deny contains msg if {
	some m, _ in calls
	role := addr(m, ["chat", "role"])
	after(role)
	not trust(role) == chat_trust(m)
	msg := sprintf("[PLAN-NOTIFY-04] %s の信頼が、chatbot.amazonaws.com を aws:SourceAccount（StringEquals）で自アカウントに限る1文ではありません", [role])
}

publish_to_topics_only(m, s) if {
	s.Effect == "Allow"
	lib.lower_all(s.Action) == ["sns:publish"]
	lib.as_array(s.Resource) == topic_arns(m)
}

deny contains msg if {
	some m, _ in calls
	policy := addr(m, ["heartbeat", "policy"])
	b := body(policy)
	some s in lib.statements(b)
	not publish_to_topics_only(m, s)
	msg := sprintf("[PLAN-NOTIFY-05] %s が、置いた Topic %v への sns:Publish の Allow だけではありません", [policy, topic_arns(m)])
}

deny contains msg if {
	some m, _ in calls
	policy := addr(m, ["heartbeat", "policy"])
	a := after(policy)
	not a.role == value(m, ["heartbeat", "role", "name"])
	msg := sprintf("[PLAN-NOTIFY-05] %s が心拍の role %s に付いていません", [policy, addr(m, ["heartbeat", "role"])])
}

schedules contains [m, addr(m, ["heartbeat", "schedule"]), topic_arn(m)] if {
	some m, _ in calls
}

schedules contains [m, addr(m, ["heartbeat", "us_east_1_schedule"]), us_east_1_topic_arn(m)] if {
	some m, _ in calls
	placed(m)
}

deny contains msg if {
	some p in schedules
	t := object.get(after(p[1]), "target", [])
	not schedule_targets_topic(p[0], t, p[2])
	msg := sprintf("[PLAN-NOTIFY-05] %s の target が、心拍の role で Topic %s を指す1つではありません", [p[1], p[2]])
}

schedule_targets_topic(m, t, arn) if {
	count(t) == 1
	t[0].arn == arn
	t[0].role_arn == value(m, ["heartbeat", "role", "arn"])
}

chat_policy_set(m) := {value(m, ["chat", "policy", "arn"])}

deny contains msg if {
	some m, _ in calls
	configuration := addr(m, ["chat", "configuration"])
	c := after(configuration)
	not {a | some a in object.get(c, "guardrail_policy_arns", [])} == chat_policy_set(m)
	msg := sprintf("[PLAN-NOTIFY-06] %s の guardrail が、読み取りの policy %s だけではありません。guardrail を省くと AdministratorAccess になります", [configuration, addr(m, ["chat", "policy"])])
}

deny contains msg if {
	some m, _ in calls
	attachments := addr(m, ["chat", "attachments"])
	a := after(attachments)
	not {p | some p in object.get(a, "policy_arns", [])} == chat_policy_set(m)
	msg := sprintf("[PLAN-NOTIFY-06] %s が channel role に付ける policy が、guardrail と同じ読み取りの policy だけではありません", [attachments])
}

deny contains msg if {
	some m, _ in calls
	attachments := addr(m, ["chat", "attachments"])
	a := after(attachments)
	not a.role_name == after(addr(m, ["chat", "role"])).name
	msg := sprintf("[PLAN-NOTIFY-06] %s が channel role %s に付いていません", [attachments, addr(m, ["chat", "role"])])
}

deny contains msg if {
	some m, _ in calls
	configuration := addr(m, ["chat", "configuration"])
	c := after(configuration)
	not {t | some t in object.get(c, "sns_topic_arns", [])} == {t | some t in topic_arns(m)}
	msg := sprintf("[PLAN-NOTIFY-06] %s が購読する Topic が、置いた Topic %v だけではありません", [configuration, topic_arns(m)])
}

deny contains msg if {
	some m, _ in calls
	configuration := addr(m, ["chat", "configuration"])
	c := after(configuration)
	not c.user_authorization_required == true
	msg := sprintf("[PLAN-NOTIFY-06] %s の user_authorization_required が true ではありません", [configuration])
}

deny contains msg if {
	some m, _ in calls
	configuration := addr(m, ["chat", "configuration"])
	c := after(configuration)
	not c.iam_role_arn == value(m, ["chat", "role", "arn"])
	msg := sprintf("[PLAN-NOTIFY-06] %s の channel role が %s ではありません", [configuration, addr(m, ["chat", "role"])])
}

read_actions := {lower(a) | some a in decl.chat.read_actions}

chat_policy_actions(policy) := {a |
	some s in lib.statements(body(policy))
	some a in lib.lower_all(object.get(s, "Action", []))
}

deny contains msg if {
	some m, _ in calls
	policy := addr(m, ["chat", "policy"])
	body(policy)
	chat_policy_actions(policy) != read_actions
	msg := sprintf("[PLAN-NOTIFY-07] %s の Action %v が、read の Action 集合 %v と一致しません（ops-notification/ADR-0201）", [policy, sort(chat_policy_actions(policy)), sort(read_actions)])
}

deny contains msg if {
	some m, _ in calls
	policy := addr(m, ["chat", "policy"])
	b := body(policy)
	some s in lib.statements(b)
	not read_statement(s)
	msg := sprintf("[PLAN-NOTIFY-07] %s が、NotAction・NotResource を使わない Allow だけではありません", [policy])
}

read_statement(s) if {
	s.Effect == "Allow"
	not "NotAction" in object.keys(s)
	not "NotResource" in object.keys(s)
}

# alarm を読む Resource は、provider の region と、us-east-1 の Topic を置く呼び出しでは us-east-1 の、このアカウントの alarm に
# 限る（ops-notification/ADR-0201 決定2）。
read_resources(policy) := {r |
	some s in lib.statements(body(policy))
	not alarm_statement(s)
	some r in lib.as_array(object.get(s, "Resource", []))
	r != "*"
}

alarm_regions(m) := {region(m)} | {"us-east-1" | placed(m)}

alarm_resources(m) := {sprintf("arn:%s:cloudwatch:%s:%s:alarm:*", [split(topic_arn(m), ":")[1], r, account(m)]) | some r in alarm_regions(m)}

deny contains msg if {
	some m, _ in calls
	policy := addr(m, ["chat", "policy"])
	extra := read_resources(policy) - alarm_resources(m)
	count(extra) > 0
	msg := sprintf("[PLAN-NOTIFY-07] %s の Resource %v が、置いた region の alarm %v の外です", [policy, sort(extra), sort(alarm_resources(m))])
}

# resource-level の権限を alarm に持つ Action（ops-notification/ADR-0201 決定2 の表の1行目）。
alarm_actions := {"cloudwatch:describealarmhistory", "cloudwatch:describealarms", "cloudwatch:listtagsforresource"}

alarm_statement(s) if {
	some a in lib.lower_all(object.get(s, "Action", []))
	a in alarm_actions
}

deny contains msg if {
	missing := alarm_actions - read_actions
	count(missing) > 0
	msg := sprintf("[PLAN-NOTIFY-07] 宣言の chat.read_actions に alarm を読む Action %v がありません", [sort(missing)])
}

deny contains msg if {
	some m, _ in calls
	policy := addr(m, ["chat", "policy"])
	b := body(policy)
	count([s | some s in lib.statements(b); alarm_statement(s)]) == 0
	msg := sprintf("[PLAN-NOTIFY-07] %s に alarm を読む文がありません", [policy])
}

# alarm を読む文は、"*" にも、置いた region のどれかが欠けた形にもしない。
deny contains msg if {
	some m, _ in calls
	policy := addr(m, ["chat", "policy"])
	some s in lib.statements(body(policy))
	alarm_statement(s)
	got := {r | some r in lib.as_array(object.get(s, "Resource", []))}
	got != alarm_resources(m)
	msg := sprintf("[PLAN-NOTIFY-07] %s の alarm を読む文の Resource %v が、置いた region の alarm %v と一致しません", [policy, sort(got), sort(alarm_resources(m))])
}

# us-east-1 の Topic・鍵・心拍は us-east-1 に置く（ops-notification/ADR-0001 決定1、repository-wide/ADR-0208 決定1）。
deny contains msg if {
	some m, _ in calls
	placed(m)
	some path in us_east_1_paths
	address := addr(m, path)
	a := after(address)
	not a.region == "us-east-1"
	msg := sprintf("[PLAN-NOTIFY-09] %s の region %v が us-east-1 ではありません", [address, object.get(a, "region", null)])
}

same_account_us_east_1(m, arn) if {
	parts := split(arn, ":")
	parts[1] == split(topic_arn(m), ":")[1]
	parts[2] == "sns"
	parts[3] == "us-east-1"
	regex.match(`^[0-9]{12}$`, parts[4])
	parts[4] == account(m)
}

deny contains msg if {
	some m, _ in calls
	placed(m)
	arn := us_east_1_topic_arn(m)
	not same_account_us_east_1(m, arn)
	msg := sprintf("[PLAN-NOTIFY-09] %s の arn %s が、provider の region の Topic と同じ partition・アカウントの us-east-1 の Topic ではありません", [addr(m, ["us_east_1", "topic"]), arn])
}

# 作る role がすべて permissions boundary を持つ（deployment-identity の apply の role が作れる role の範囲）。
deny contains msg if {
	some m, _ in calls
	some c in lib.changes
	c.rc.type == "aws_iam_role"
	startswith(lib.strip_index(c.rc.address), m)
	is_object(c.rc.change.after)
	not boundary(c.rc.change)
	msg := sprintf("[PLAN-NOTIFY-08] %s: %s が permissions boundary を持ちません", [c.path, c.rc.address])
}

boundary(change) if {
	is_string(change.after.permissions_boundary)
	change.after.permissions_boundary != ""
}
