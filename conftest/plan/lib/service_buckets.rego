# 払い出した Bucket（state-backend/ADR-0002 決定1・2）の object に、本リポジトリの CI の role の Allow が当たりうるかの判定
# （同 決定4、repository-wide/ADR-0604 決定16）。Bucket の ARN は検査する policy からではなく、
# 払い出しの module（provisioned_module_prefixes）の下の Bucket の plan の値から取る。
package plan.lib

provisioned_bucket_modules := ["s3", "plan_output", "apply_output"]

# 払い出しの module の宣言の接頭辞（index key を除いた形）を、各 module の名前の後に index key を許す正規表現にする。
provisioned_instance_pattern(p) := concat("", ["^", regex.replace(regex.replace(p, `\.`, `\.`), `(module\\\.[a-z0-9_]+)`, `$1(\[[^\]]*\])?`)])

# 入力に在る払い出しの module の instance（ファイルと、index key を含む接頭辞）。削除だけの変更（lib.changes が除く）のほかは、
# after を持たない変更も数え、その Bucket の ARN が読めなければ 00 にする。
provisioned_instances contains {"path": c.path, "prefix": prefix} if {
	some c in changes
	is_string(c.rc.address)
	some p in provisioned_module_prefixes
	startswith(strip_index(c.rc.address), p)
	prefix := regex.find_n(provisioned_instance_pattern(p), c.rc.address, 1)[0]
}

provisioned_bucket_slots contains {"path": i.path, "head": head, "address": concat("", [head, ".aws_s3_bucket.this"])} if {
	some i in provisioned_instances
	some m in provisioned_bucket_modules
	head := concat("", [i.prefix, "module.", m])
}

# Bucket の module の後ろの index key（module.s3[0]）を許す。
slot_changes(slot) := {c |
	some c in changes
	c.path == slot.path
	c.rc.type == "aws_s3_bucket"
	startswith(c.rc.address, slot.head)
	regex.match(`^(\[[^\]]*\])?\.aws_s3_bucket\.this$`, substring(c.rc.address, count(slot.head), -1))
}

bucket_arn_of(c) := arn if {
	after := c.rc.change.after
	is_object(after)
	arn := object.get(after, "arn", null)
	is_string(arn)
	regex.match(`^arn:aws[a-z-]*:s3:::[a-z0-9][a-z0-9.-]*[a-z0-9]$`, arn)
}

provisioned_bucket_arns := {arn |
	some s in provisioned_bucket_slots
	some c in slot_changes(s)
	arn := bucket_arn_of(c)
}

# 払い出しの module の instance が在るのに、Bucket が同じファイルに無いか、ARN を plan で読めない。黙って対象から外さない。
unreadable_provisioned_buckets contains s if {
	some s in provisioned_bucket_slots
	count(slot_changes(s)) == 0
}

unreadable_provisioned_buckets contains s if {
	some s in provisioned_bucket_slots
	some c in slot_changes(s)
	not bucket_arn_of(c)
}

# 07 が照らす Bucket の ARN。メンバーの形の評価し直し（plan.deployment_identity_instances）は、付け替える前の結合した入力の
# provisioned_bucket_arns を with で渡す。付け替えた入力はほかの instance の Bucket を除くので、ほかの env の払い出し先への
# 到達を見落とすためである。
default instance_service_bucket_arns := null

service_bucket_arns := instance_service_bucket_arns if is_set(instance_service_bucket_arns)

service_bucket_arns := provisioned_bucket_arns if not is_set(instance_service_bucket_arns)

# resource type に object を持つ S3 の Action（Service Authorization Reference の Actions の表の44件と、Permission-only の
# InitiateReplication）。wildcard の Action はこの名前に当たるかで読む。
s3_object_actions := {
	"s3:abortmultipartupload", "s3:bypassgovernanceretention", "s3:deleteobject", "s3:deleteobjectannotation",
	"s3:deleteobjecttagging", "s3:deleteobjectversion", "s3:deleteobjectversionannotation", "s3:deleteobjectversiontagging",
	"s3:getincompleteupload", "s3:getobject", "s3:getobjectacl", "s3:getobjectannotation", "s3:getobjectattributes",
	"s3:getobjectlegalhold", "s3:getobjectretention", "s3:getobjecttagging", "s3:getobjecttorrent", "s3:getobjectversion",
	"s3:getobjectversionacl", "s3:getobjectversionannotation", "s3:getobjectversionannotationforreplication",
	"s3:getobjectversionattributes", "s3:getobjectversionforreplication", "s3:getobjectversiontagging",
	"s3:getobjectversiontorrent", "s3:initiatereplication", "s3:listmultipartuploadparts", "s3:listobjectannotations",
	"s3:listobjectversionannotations", "s3:objectowneroverridetobucketowner", "s3:putobject", "s3:putobjectacl",
	"s3:putobjectannotation", "s3:putobjectlegalhold", "s3:putobjectretention", "s3:putobjecttagging",
	"s3:putobjectversionacl", "s3:putobjectversionannotation", "s3:putobjectversiontagging", "s3:replicatedelete",
	"s3:replicateobject", "s3:replicateobjectannotation", "s3:replicatetags", "s3:restoreobject",
	"s3:updateobjectencryption",
}

s3_object_action(a) if a in s3_object_actions

# 一覧に無い具体名でも、Bucket の設定でない object の名前は object の操作と読む。一覧の古さで黙らない。
s3_object_action(a) if {
	not iam_wildcard(a)
	parts := split(a, ":")
	count(parts) == 2
	parts[0] == "s3"
	contains(parts[1], "object")
	not contains(parts[1], "bucket")
}

s3_object_action(a) if {
	iam_wildcard(a)
	some n in s3_object_actions
	iam_match(a, n)
}

# NotAction は、S3 のすべてを除くときだけ object の操作を持たないと読む。
excludes_all_s3(x) if lower(x) == "*"

excludes_all_s3(x) if {
	parts := split(lower(x), ":")
	count(parts) == 2
	iam_match(parts[0], "s3")
	parts[1] == "*"
}

# 文が許す S3 の object の操作（小文字）。NotAction は、S3 のすべてを除かなければ、その字面で返す。
object_actions(s) := {a | some a in lower_all(object.get(s, "Action", [])); s3_object_action(a)} | {sprintf("NotAction %v", [s.NotAction]) |
	"NotAction" in object.keys(s)
	every x in as_array(s.NotAction) {
		not excludes_all_s3(x)
	}
}

as_iam_pattern(r) := policy_variable_as_wildcard(r) if policy_variable(r)

as_iam_pattern(r) := r if not policy_variable(r)

# identity-based policy の Resource の欄が6つに足りない ARN は、足りない欄を * で補って照らされる（IAM User Guide の
# "Identify AWS resources with Amazon Resource Names (ARNs)" の Note。arn:aws:s3 は arn:aws:s3:*:*:* と同じ）。
complete_arn(p) := concat(":", array.concat(parts, ["*" | some _ in numbers.range(1, 6 - count(parts))])) if {
	startswith(p, "arn:")
	parts := split(p, ":")
	count(parts) < 6
}

complete_arn(p) := p if not incomplete_arn(p)

incomplete_arn(p) if {
	startswith(p, "arn:")
	count(split(p, ":")) < 6
}

# Resource が <Bucket の ARN>/<key> に当たりうる。policy 変数は任意の文字列と読む（repository-wide/ADR-0402 決定21）。IAM の
# * と ? は "/" と ":" も越えるので、Resource のある接頭辞が "<Bucket の ARN>/" に当たれば、残りが key のどれかに当たる。
reaches_bucket_objects(resource, bucket_arn) if {
	is_string(resource)
	p := complete_arn(as_iam_pattern(resource))
	startswith(regex.find_n(`^[^*?]*`, p, 1)[0], concat("", [bucket_arn, "/"]))
}

reaches_bucket_objects(resource, bucket_arn) if {
	is_string(resource)
	p := complete_arn(as_iam_pattern(resource))
	head := regex.find_n(`^[^*?]*`, p, 1)[0]
	objects := concat("", [bucket_arn, "/"])
	count(head) < count(p)
	startswith(objects, head)
	some k in numbers.range(count(head) + 1, count(p))
	iam_match(substring(p, 0, k), objects)
}

# NotResource の要素が Q* の形で、Q が "<Bucket の ARN>/" のある接頭辞に当たれば、その Bucket の object のすべてを除く。
excludes_bucket_objects(x, bucket_arn) if {
	is_string(x)
	not policy_variable(x)
	endswith(x, "*")
	q := substring(x, 0, count(x) - 1)
	objects := concat("", [bucket_arn, "/"])
	some k in numbers.range(0, count(objects))
	iam_match(q, substring(objects, 0, k))
}

# 文の Resource のうち、Bucket の object に当たりうるもの。NotResource は、その Bucket の object のすべてを除かなければ、その字面で返す。
object_reaching_resources(s, bucket_arn) := {r | some r in as_array(object.get(s, "Resource", [])); reaches_bucket_objects(r, bucket_arn)} | {sprintf("NotResource %v", [s.NotResource]) |
	"NotResource" in object.keys(s)
	every x in as_array(s.NotResource) {
		not excludes_bucket_objects(x, bucket_arn)
	}
}
