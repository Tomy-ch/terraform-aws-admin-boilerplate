# apply の role の workload の鍵の alias 操作と、log-archive の鍵の読み取りの形（deployment-identity/ADR-0201 決定13・17、
# repository-wide/ADR-0301 決定11）。apply の role に付く policy で alias 操作に当たる Allow の文は、workload の policy の、
# env の usecase の公開名の完全な alias ARN への文と、鍵の4条件を持つ鍵への文の、2つの形のどれかでなければならない。
# 自アカウントの外の鍵に届く kms:DescribeKey の Allow の文は、2つ目の読み取りの policy の、kms:RequestAlias で
# audit-evidence の公開名に限った形でなければならない。同じ Action を別の文で許して条件を迂回する形は落ちる。
# その文の有無と Resource の ID は、decl.json の instance の宣言の log_archive_account_id と照合する。
package plan.deployment_identity_workload_key_aliases

import data.plan.lib

alias_actions := {"kms:createalias", "kms:deletealias", "kms:updatealias"}

describe_actions := {"kms:describekey"}

key_conditions := {
	"Bool": {"kms:MultiRegion": "false"},
	"StringEquals": {"kms:KeyOrigin": "AWS_KMS", "kms:KeySpec": "SYMMETRIC_DEFAULT", "kms:KeyUsage": "ENCRYPT_DECRYPT"},
}

# apply の role に付く customer managed policy（決定17）の、address の最後の名前。宣言 deployment_identity.workload の policy の
# address から導くので、宣言に頁を足せば走査にも入る。
apply_kinds := {regex.replace(lib.strip_index(a), `^.*\.aws_iam_policy\.`, "") |
	some _, a in object.get(object.get(data.policy_plan, "deployment_identity", {}), "workload", {})
	is_string(a)
}

declared := {a | some a in object.get(object.get(data.policy_plan, "deployment_identity", {}), "customer_managed_policies", [])}

kind(d) := regex.replace(lib.strip_index(d.address), `^.*\.aws_iam_policy\.`, "") if {
	d.type == "aws_iam_policy"
	lib.strip_index(d.address) in declared
}

# 宣言の customer managed policy の module の prefix（module.deployment_identity.module.github_oidc.）。
module_of(address) := regex.replace(address, `aws_iam_(role_)?policy\..*$`, "")

# 同じ instance の policy: 同じ入力ファイルの、同じ module の接頭辞の下。メンバーの評価で付け替えた入力では、別の root の
# ファイルに同じ接頭辞の resource が在りうるので、ファイルでも区別する。
same_instance(r, w) if {
	r.document.path == w.document.path
	module_of(r.document.address) == module_of(w.document.address)
}

apply_policies contains r if {
	some r in lib.readable
	kind(r.document) in apply_kinds
}

apply_policies contains r if {
	some r in lib.readable
	r.document.type == "aws_iam_role_policy"
	endswith(r.document.address, `aws_iam_role_policy.this["apply"]`)
	some w in workload_policies
	same_instance(r, w)
}

workload_policies contains r if {
	some r in lib.readable
	kind(r.document) == "workload"
}

# project と env は workload の policy の名前（<project>-<env>-ci-apply-workload）から読む。project は最初の - の前。
name_parts(r) := [m[0][1], m[0][2]] if {
	m := regex.find_all_string_submatch_n(`^([a-z0-9]+)-([a-z][a-z0-9-]*)-ci-apply-workload$`, object.get(r.document.change.after, "name", ""), 1)
	count(m) == 1
}

# partition・region・アカウントは、同じ instance の2つ目の読み取りの policy の、代替の連絡先の parameter の ARN から組む。
# alias や鍵の文の ARN だけを別の region やアカウントへ変えれば、ここと一致しない。
anchors(w) := {a |
	p := name_parts(w)[0]
	some r in lib.readable
	kind(r.document) == "workload_read_2"
	same_instance(r, w)
	some s in lib.statements(r.body)
	some a in lib.as_array(object.get(s, "Resource", []))
	regex.match(sprintf(`^arn:aws[a-z-]*:ssm:[a-z0-9-]+:[0-9]{12}:parameter/%s/account-baseline/security-contact$`, [p]), a)
}

# [partition, region, account]
place(w) := [parts[1], parts[3], parts[4]] if {
	arns := anchors(w)
	count(arns) == 1
	some a in arns
	parts := split(a, ":")
}

usecase_aliases(env) := names if {
	env == "log-archive"
	names := ["audit", "audit-access-log"]
}

usecase_aliases("security") := ["sec-cloudtrail-logs", "sec-guardduty-dlq"]

usecase_aliases(env) := ["ecr"] if env in {"dev", "stg", "prd", "sandbox"}

usecase_aliases(env) := [] if not env in {"log-archive", "security", "dev", "stg", "prd", "sandbox"}

expected_alias_arns(w) := regional | east if {
	[project, env] := name_parts(w)
	[partition, region, account] := place(w)
	np := sprintf("%s-%s", [project, env])
	regional := {sprintf("arn:%s:kms:%s:%s:alias/%s-%s", [partition, region, account, np, n]) | some n in array.concat(["ops-notification"], usecase_aliases(env))}
	east := {sprintf("arn:aws:kms:us-east-1:%s:alias/%s-ops-notification-us-east-1", [account, np]) | partition == "aws"}
}

expected_key_arns(w) := {sprintf("arn:%s:kms:%s:%s:key/*", [partition, r, account]) | some r in regions} if {
	[partition, region, account] := place(w)
	regions := {region} | {"us-east-1" | partition == "aws"}
}

actions(s) := {lower(a) | some a in lib.as_array(object.get(s, "Action", []))}

touches(s, targets) if {
	s.Effect == "Allow"
	some a in lib.as_array(object.get(s, "Action", []))
	some t in targets
	regex.match(sprintf("^%s$", [lib.iam_regex(lower(a))]), t)
}

touches(s, _) if {
	s.Effect == "Allow"
	s.NotAction
}

resources(s) := {x | some x in lib.as_array(object.get(s, "Resource", []))}

# 文の Resource が、配列の重複なしでちょうど want の集合であること。
exact_resources(s, want) if {
	not s.NotResource
	rs := lib.as_array(object.get(s, "Resource", []))
	count(rs) == count(want)
	resources(s) == want
}

alias_shape(s, w) := "alias" if {
	actions(s) == alias_actions
	exact_resources(s, expected_alias_arns(w))
	not s.Condition
}

alias_shape(s, w) := "key" if {
	actions(s) == alias_actions
	exact_resources(s, expected_key_arns(w))
	object.get(s, "Condition", null) == key_conditions
}

instance_workload(r) := w if {
	some w in workload_policies
	same_instance(r, w)
}

alias_found contains {"policy": r, "statement": s} if {
	some r in apply_policies
	some s in lib.statements(r.body)
	touches(s, alias_actions)
}

deny contains msg if {
	some w in workload_policies
	not name_parts(w)
	msg := sprintf("[PLAN-WLKEYALIAS-00] %s: %s の名前から project と env を読めないので、alias の公開名を組めません", [w.document.path, w.document.address])
}

deny contains msg if {
	some w in workload_policies
	name_parts(w)
	not place(w)
	msg := sprintf("[PLAN-WLKEYALIAS-00] %s: %s と同じ instance の2つ目の読み取りの policy に、ARN を組む基準の代替の連絡先の parameter の ARN がちょうど1つありません", [w.document.path, w.document.address])
}

deny contains msg if {
	some f in alias_found
	w := instance_workload(f.policy)
	place(w)
	not placed_alias(f.statement, f.policy, w)
	msg := sprintf("[PLAN-WLKEYALIAS-01] %s: %s の Allow の文（Sid %v）が、workload の policy の alias 側（Action は kms:CreateAlias・kms:DeleteAlias・kms:UpdateAlias、Resource は %v、Condition なし）と鍵側（同じ Action、Resource は %v、Condition は %v）のどちらの形でもありません", [f.policy.document.path, f.policy.document.address, object.get(f.statement, "Sid", ""), sort([a | some a in expected_alias_arns(w)]), sort([a | some a in expected_key_arns(w)]), key_conditions])
}

placed_alias(s, r, w) if {
	kind(r.document) == "workload"
	alias_shape(s, w)
}

# log-archive の ops-ledger の2本の鍵の alias は、workload-3 の1文が、その2つの alias の完全な ARN だけに持つ（deployment-identity/ADR-0201
# 決定17・27）。鍵の側は workload の policy の鍵側の文が持つ。
placed_alias(s, r, w) if {
	kind(r.document) == "workload_3"
	name_parts(w)[1] == "log-archive"
	actions(s) == alias_actions
	exact_resources(s, ops_ledger_alias_arns(w))
	not s.Condition
}

ops_ledger_alias_arns(w) := {sprintf("arn:%s:kms:%s:%s:alias/%s-%s-%s", [partition, region, account, project, env, n]) | some n in ["ops-ledger", "ops-ledger-access-log"]} if {
	[project, env] := name_parts(w)
	[partition, region, account] := place(w)
}

# workload の policy は alias 側と鍵側の両方の形を持つ（alias 操作の文が0件でも落ちる）。
deny contains msg if {
	some w in workload_policies
	place(w)
	some want in ["alias", "key"]
	not has_alias_shape(w, want)
	msg := sprintf("[PLAN-WLKEYALIAS-02] %s: %s に、workload の鍵の alias 操作の %s 側の形の文がありません", [w.document.path, w.document.address, want])
}

has_alias_shape(w, want) if {
	some s in lib.statements(w.body)
	touches(s, alias_actions)
	alias_shape(s, w) == want
}

# 自アカウントの外の鍵に届く Resource: 別のアカウントの鍵・alias の ARN、service・region・アカウントの欄が wildcard の ARN、"*"。
# IAM は末尾の欄を省いた ARN（arn:aws:kms など）の不足の欄を wildcard として扱うので、欄が足りない ARN も届くとみる。
foreign(x, account) if x == "*"

foreign(x, account) if {
	fields := arn_fields(x)
	kms_service(fields[2])
	fields[4] != account
}

foreign(x, account) if {
	fields := arn_fields(x)
	kms_service(fields[2])
	regex.match(`[*?]`, concat(":", [fields[3], fields[4]]))
}

# ARN の6つの欄。足りない欄は "*" で埋める。
arn_fields(x) := [field(parts, i) | some i in numbers.range(0, 5)] if {
	startswith(x, "arn:")
	parts := split(x, ":")
}

field(parts, i) := parts[i] if i < count(parts)

field(parts, i) := "*" if i >= count(parts)

kms_service(svc) if regex.match(sprintf("^%s$", [lib.iam_regex(lower(svc))]), "kms")

# 同じ内容の文が配列に2つ在っても2つと数えるよう、policy の address と配列の位置で区別する。
describe_found contains {"policy": r, "statement": s, "index": i, "workload": w} if {
	some r in apply_policies
	w := instance_workload(r)
	[_, _, account] := place(w)
	some i, s in lib.statements(r.body)
	touches(s, describe_actions)
	some x in resources(s)
	foreign(x, account)
}

describe_found contains {"policy": r, "statement": s, "index": i, "workload": w} if {
	some r in apply_policies
	w := instance_workload(r)
	place(w)
	some i, s in lib.statements(r.body)
	touches(s, describe_actions)
	s.NotResource
}

# audit-evidence の保管庫の鍵と、ops-migrate の記録の鍵（deployment-identity/ADR-0201 決定27）の alias。
log_archive_condition(w) := {"StringEquals": {"kms:RequestAlias": [sprintf("alias/%s-log-archive-%s", [name_parts(w)[0], n]) | some n in ["audit", "ops-ledger"]]}}

log_archive_shape(s, r, w) if {
	kind(r.document) == "workload_read_2"
	actions(s) == describe_actions
	not s.NotResource
	[partition, region, _] := place(w)
	rs := lib.as_array(object.get(s, "Resource", []))
	count(rs) == 1
	regex.match(sprintf(`^arn:%s:kms:%s:[0-9]{12}:key/\*$`, [partition, region]), rs[0])
	object.get(s, "Condition", null) == log_archive_condition(w)
}

deny contains msg if {
	some f in describe_found
	not log_archive_shape(f.statement, f.policy, f.workload)
	msg := sprintf("[PLAN-WLKEYALIAS-03] %s: %s の Allow の文（Sid %v）が自アカウントの外の鍵に kms:DescribeKey を許しますが、2つ目の読み取りの policy の、Action が kms:DescribeKey だけで、Resource が provider の partition・region の別のアカウントの key/* の1つで、Condition が %v の形ではありません", [f.policy.document.path, f.policy.document.address, object.get(f.statement, "Sid", ""), log_archive_condition(f.workload)])
}

# 許可先は入力 log_archive_account_id の1アカウントなので、自アカウントの外の鍵に届く DescribeKey の文は instance に1つだけ。
# 形の合う文を残したまま、アカウントだけを変えた文を足すと、ここで落ちる。
describe_count(w) := count({[f.policy.document.path, f.policy.document.address, f.index] |
	some f in describe_found
	f.workload == w
})

deny contains msg if {
	some w in workload_policies
	describe_count(w) > 1
	msg := sprintf("[PLAN-WLKEYALIAS-04] %s: %s と同じ instance の apply の role の policy に、自アカウントの外の鍵に kms:DescribeKey を許す文が %d 個あります。2つ目の読み取りの policy の DescribeLogArchiveKeys の1つに限ります", [w.document.path, w.document.address, describe_count(w)])
}

# 入力 log_archive_account_id の期待値は、decl.json の instance の宣言（正規の instance は deployment_identity、メンバーは
# state_backend.instances の各項）が持つ。mock の test_plan は configuration を持たないので、module の引数は plan から読まない
# （ADR-0402 決定11）。検出できるのは、宣言した期待値と生成した権限の差までである。
declared_log_archive := lib.instance_log_archive if lib.member_form

declared_log_archive := lib.log_archive_decl(lib.instance_di_cfg) if not lib.member_form

# JSON として読めても文の配列を持たない policy（"{}" など）は、読めたとみなさない。
read_2_readable(w) if {
	some r in lib.readable
	kind(r.document) == "workload_read_2"
	same_instance(r, w)
	is_object(r.body)
	is_array(r.body.Statement)
	sts := r.body.Statement
	count(sts) > 0
	every st in sts {
		is_object(st)
	}
}

expected_describe_resource(w, id) := sprintf("arn:%s:kms:%s:%s:key/*", [partition, region, id]) if {
	[partition, region, _] := place(w)
}

# log-archive の鍵の読み取りの文の候補: 自アカウントの外の鍵に届く DescribeKey の文と、2つ目の読み取りの policy で
# kms:RequestAlias を条件に持つ DescribeKey の文（Resource が自アカウントの鍵でも数える）。policy の address と配列の位置で区別する。
la_candidates(w) := object.union(
	{[f.policy.document.path, f.policy.document.address, f.index]: f |
		some f in describe_found
		f.workload == w
	},
	la_request_alias(w),
)

la_request_alias(w) := {[r.document.path, r.document.address, i]: {"policy": r, "statement": st, "index": i, "workload": w} |
	some r in lib.readable
	kind(r.document) == "workload_read_2"
	same_instance(r, w)
	some i, st in lib.statements(r.body)
	touches(st, describe_actions)
	request_alias_condition(st)
}

request_alias_condition(st) if {
	some _, kv in object.get(st, "Condition", {})
	is_object(kv)
	some k, _ in kv
	lower(k) == "kms:requestalias"
}

la_count(w) := count(la_candidates(w))

# 中身の組（Effect・Action・Resource・Condition と置き場）で照合し、Sid は見ない。
has_expected_describe(w, id) if {
	some _, f in la_candidates(w)
	log_archive_shape(f.statement, f.policy, w)
	lib.as_array(f.statement.Resource) == [expected_describe_resource(w, id)]
}

deny contains msg if {
	some w in workload_policies
	declared_log_archive[0] == "missing"
	msg := sprintf("[PLAN-WLKEYALIAS-05] %s: %s の instance の宣言に log_archive_account_id がありません。12桁のアカウント ID か null を明示します（キーの欠落を null と扱いません）", [w.document.path, w.document.address])
}

deny contains msg if {
	some w in workload_policies
	declared_log_archive[0] == "declared"
	v := declared_log_archive[1]
	not v == null
	not valid_account_id(v)
	msg := sprintf("[PLAN-WLKEYALIAS-05] %s: %s の instance の宣言の log_archive_account_id（%v）が、12桁のアカウント ID でも null でもありません", [w.document.path, w.document.address, v])
}

valid_account_id(v) if {
	is_string(v)
	regex.match(`^[0-9]{12}$`, v)
}

deny contains msg if {
	some w in workload_policies
	declared_log_archive[0] == "declared"
	not read_2_readable(w)
	msg := sprintf("[PLAN-WLKEYALIAS-05] %s: %s と同じ instance の2つ目の読み取りの policy（-ci-apply-workload-read-2）が plan に無いか、文を読めません。読めない policy を0文と数えません", [w.document.path, w.document.address])
}

deny contains msg if {
	some w in workload_policies
	["declared", id] = declared_log_archive
	valid_account_id(id)
	read_2_readable(w)
	expected_describe_resource(w, id)
	not single_expected_describe(w, id)
	msg := sprintf("[PLAN-WLKEYALIAS-05] %s: %s の instance の宣言は log_archive_account_id が %s なので、log-archive の鍵の読み取りの文は、-ci-apply-workload-read-2 の、Effect が Allow・Action が kms:DescribeKey だけ・Resource が %s だけの1文でなければなりません（今は %d 文）", [w.document.path, w.document.address, id, expected_describe_resource(w, id), la_count(w)])
}

single_expected_describe(w, id) if {
	la_count(w) == 1
	has_expected_describe(w, id)
}

deny contains msg if {
	some w in workload_policies
	declared_log_archive == ["declared", null]
	read_2_readable(w)
	place(w)
	la_count(w) > 0
	msg := sprintf("[PLAN-WLKEYALIAS-05] %s: %s の instance の宣言は log_archive_account_id が null なので、log-archive の鍵の読み取りの文（自アカウントの外の鍵への kms:DescribeKey と、kms:RequestAlias を条件に持つ kms:DescribeKey）を置きません（今は %d 文）", [w.document.path, w.document.address, la_count(w)])
}

# 評価する instance（正規の instance と、root が入力に在るメンバーの instance）の宣言に、固定の ID と null が1件ずつ以上在ること。
# 片方が無いと、その場合の検査（05）が一度も働かないまま通る。入力に無い root の宣言は数えない。正規の instance の評価でだけ見る。
declared_log_archive_values := array.concat(
	[lib.log_archive_decl(lib.instance_di_cfg)],
	[d | some i in lib.instances; i.root != null; d := lib.member_log_archive(i)],
) if not lib.member_form

# メンバーの instance が1つも入力に無いときは数えない（その入力は plan.deployment_identity_instances の 00 が落とす）。
deny contains msg if {
	not lib.member_form
	some w in workload_policies
	some i in lib.instances
	i.root != null
	some want in ["fixed", "null"]
	not log_archive_kind_declared(want)
	msg := sprintf("[PLAN-WLKEYALIAS-06] %s: 評価する instance（正規の instance と、root が入力に在る state_backend.instances）の宣言に、log_archive_account_id が %s のものがありません。両方の場合の検査（PLAN-WLKEYALIAS-05）を働かせるため、両方を宣言し、reference に同じ入力を置きます", [w.document.path, {"fixed": "12桁のアカウント ID", "null": "null"}[want]])
}

log_archive_kind_declared("fixed") if {
	some d in declared_log_archive_values
	d[0] == "declared"
	valid_account_id(d[1])
}

log_archive_kind_declared("null") if {
	some d in declared_log_archive_values
	d == ["declared", null]
}
