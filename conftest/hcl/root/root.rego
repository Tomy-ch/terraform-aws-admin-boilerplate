# root の構成と backend 設定の不変条件の検査（ADR-0604 決定2-4・7・8 と検証方法）と、1つの env の workload root だけが
# 呼ぶと決めた usecase の呼び出し元の検査。
#
# deny contains は行頭に置く。tf-local policy-result が行頭の deny contains を数える（README の「検査」）。
package root

import data.lib.hcl_input as hcl

# --- 入力の読み方 ---
#
# 入力は scripts/terraform/hcl-input が走査の root の下から作る JSON で、その形に触れるのは、この節と
# lib.hcl_input だけである（README「HCL の読み方」）。崩れた入力の上では、それを読む規則を評価しない。

doc := input if hcl.input_ok

is_tf_json(path) if endswith(path, ".tf.json")

is_config(path) if hcl.is_tf(path)

is_config(path) if is_tf_json(path)

read := {f.path | some f in doc.files; is_config(f.path)}

tf_paths := {f.path | some f in doc.files; f.parsed; hcl.is_tf(f.path)}

dirs := {hcl.dir(p) | some p in tf_paths}

base_name(path) := parts[count(parts) - 1] if {
	parts := split(path, "/")
}

module_calls := hcl.module_calls(doc)

module_count(path) := hcl.module_count(doc, path)

backends := hcl.backends(doc)

cloud_blocks := hcl.cloud_blocks(doc)

literal(e) if hcl.is_literal(e)

has_attr(b, name) if name in object.keys(b.attrs)

# --- root の分類（ADR-0604 決定5） ---
#
# 2つの位置の外の root の検出は oidc-job-lint が持つ（README「root の決め方」）。

root_kind(d) := "identity" if regex.match(`^env/[^/]+/identity$`, d)

root_kind(d) := "workload" if regex.match(`^env/[^/]+$`, d)

env_of(d) := split(d, "/")[1]

roots := {d | some d in dirs; root_kind(d)}

usecase_of(t) := split(t, "/")[1] if regex.match(`^usecases/[^/]+$`, t)

expected_key := {"identity": "identity/terraform.tfstate", "workload": "workload/terraform.tfstate"}

# --- 宣言 ---

default decl := {}

# data.root_decl が無いときも RT001 で落とすため、無ければ null に読む。
default raw_decl := null

raw_decl := data.root_decl

decl := raw_decl if is_object(raw_decl)

management_env := object.get(decl, "management_env", null)

declared := object.get(decl, "usecases", null)

bound := object.get(decl, "workload_bound", null)

required := object.get(decl, "required_callers", null)

provisioning := object.get(decl, "service_provisioning", null)

global_alarms := object.get(decl, "global_metric_alarms", null)

uncalled := object.get(decl, "uncalled_usecases", null)

provisioning_envs := {e | some e in provisioning.envs} if {
	is_object(provisioning)
	is_array(provisioning.envs)
}

artifact_kinds := {"bootstrap", "control"}

default listed := set()

listed := {p | some p in data.root_files} if is_array(data.root_files)

default module_counts := {}

module_counts := data.root_module_counts if is_object(data.root_module_counts)

deny contains msg if {
	some e in hcl.input_errors
	msg := sprintf("RT005 [入力の形] %s → make root-check から起動する。hcl-input の出力と conftest/hcl/lib/hcl_input.rego の読む形を揃える", [e])
}

deny contains msg if {
	not is_object(raw_decl)
	msg := "RT001 [宣言の形] data.root_decl がオブジェクトではありません"
}

deny contains msg if {
	is_object(raw_decl)
	some k, _ in decl
	not k in {"management_env", "usecases", "workload_bound", "required_callers", "shared_locals", "local_arguments", "retired_envs", "service_provisioning", "global_metric_alarms", "uncalled_usecases"}
	msg := sprintf("RT001 [宣言の形] data.root_decl が未知の鍵 %s を持ちます（management_env と usecases と workload_bound と required_callers と shared_locals と local_arguments と retired_envs と service_provisioning と global_metric_alarms と uncalled_usecases だけ）", [k])
}

deny contains msg if {
	is_object(raw_decl)
	not env_token(management_env)
	msg := "RT001 [宣言の形] data.root_decl.management_env が env の名前（英小文字・数字・ハイフン）ではありません"
}

env_token(s) if {
	is_string(s)
	regex.match(`^[a-z0-9]+(-[a-z0-9]+)*$`, s)
}

# shared_locals は、同じ字面を持つべき local の組の配列。組は、2つ以上の root のディレクトリと、local の名前から値の種類への対応。
# 値の種類は env（env の名前の文字列）と env_list（重複の無い env の名前の文字列の空でない配列。順序も見る）と name_list（重複の
# 無い論理名の文字列の配列。空でよく、順序も見る。論理名は小文字・数字・ハイフンの20文字以内）。
shared_locals := object.get(decl, "shared_locals", null)

shared_kinds := {"env", "env_list", "name_list"}

shared_group_ok(g) if {
	is_object(g)
	{k | some k, _ in g} == {"dirs", "names"}
	is_array(g.dirs)
	count(g.dirs) >= 2
	count({d | some d in g.dirs}) == count(g.dirs)
	every d in g.dirs {
		root_kind(d)
	}
	is_object(g.names)
	count(g.names) > 0
	every _, v in g.names {
		v in shared_kinds
	}
}

shared_locals_ok if {
	is_array(shared_locals)
	count(shared_locals) > 0
	every g in shared_locals {
		shared_group_ok(g)
	}
}

# local_arguments（任意）は、root の module の引数に local をそのまま渡すべき組の空でない配列。組は、2つ以上でなくてよい root のディレクトリ
# （dirs）と、module の名前（module）と、引数の名前（argument）と、渡す local の名前（local）。shared_locals が同じ字面を見る
# local を、引数が変換も除外もせずに受けることを RT302 が見る。
local_arguments := object.get(decl, "local_arguments", [])

local_arguments_given if "local_arguments" in object.keys(decl)

local_argument_ok(g) if {
	is_object(g)
	{k | some k, _ in g} == {"dirs", "module", "argument", "local"}
	is_array(g.dirs)
	count(g.dirs) > 0
	count({d | some d in g.dirs}) == count(g.dirs)
	every d in g.dirs {
		root_kind(d)
	}
	every k in ["module", "argument", "local"] {
		is_string(g[k])
		regex.match(`^[a-z][a-z0-9_]*$`, g[k])
	}
}

local_arguments_ok if not local_arguments_given

local_arguments_ok if {
	local_arguments_given
	is_array(local_arguments)
	count(local_arguments) > 0
	every g in local_arguments {
		local_argument_ok(g)
	}
}

# retired_envs は、上位の root（superset）と部分集合の root（subset）が同じ名前（name）で持つ、外す env の一覧の組と、
# どちらの一覧にも置けない env（protected_envs）。宣言に無ければ RT303 は何も見ない。
retired_decl := object.get(decl, "retired_envs", null)

retired_decl_ok if {
	is_object(retired_decl)
	object.keys(retired_decl) == {"superset", "subset", "name", "protected_envs", "source"}
	root_kind(retired_decl.superset)
	root_kind(retired_decl.subset)
	retired_decl.superset != retired_decl.subset
	is_string(retired_decl.name)
	regex.match(`^[a-z][a-z0-9_]*$`, retired_decl.name)
	is_array(retired_decl.protected_envs)
	every e in retired_decl.protected_envs {
		env_token(e)
	}
	is_object(retired_decl.source)
	object.keys(retired_decl.source) == {"type", "name", "attribute"}
	every _, v in retired_decl.source {
		is_string(v)
		regex.match(`^[a-z][a-z0-9_]*$`, v)
	}
}

deny contains msg if {
	is_object(raw_decl)
	"retired_envs" in object.keys(decl)
	not retired_decl_ok
	msg := "RT001 [宣言の形] data.root_decl.retired_envs が、superset と subset（違う2つの root のディレクトリ）と name（local の名前）と protected_envs（env の名前の配列）と source（共有の一覧の data source の type・name と、その JSON を持つ attribute）だけを持つオブジェクトではありません"
}

deny contains msg if {
	is_object(raw_decl)
	not local_arguments_ok
	msg := "RT001 [宣言の形] data.root_decl.local_arguments が、空でない配列ではないか、その組が dirs（重複の無い root のディレクトリの空でない配列）と module・argument・local（英小文字で始まる英小文字・数字・_ の名前）だけを持つオブジェクトではありません"
}

deny contains msg if {
	is_object(raw_decl)
	not shared_locals_ok
	msg := "RT001 [宣言の形] data.root_decl.shared_locals が無いか、空でない配列ではないか、その組が dirs（2つ以上の重複の無い root のディレクトリ）と names（local の名前から env か env_list か name_list への空でない対応）だけを持つオブジェクトではありません"
}

deny contains msg if {
	is_object(raw_decl)
	not is_object(declared)
	msg := "RT001 [宣言の形] data.root_decl.usecases がオブジェクトではありません"
}

deny contains msg if {
	is_object(declared)
	some u, kind in declared
	not kind in artifact_kinds
	msg := sprintf("RT001 [宣言の形] usecases.%s が bootstrap と control のどちらでもありません", [u])
}

deny contains msg if {
	is_object(declared)
	not "bootstrap" in {kind | some _, kind in declared}
	msg := "RT001 [宣言の形] data.root_decl.usecases に bootstrap の usecase が1つもありません"
}

deny contains msg if {
	is_object(raw_decl)
	not is_object(bound)
	msg := "RT001 [宣言の形] data.root_decl.workload_bound がオブジェクトではありません"
}

# 空の宣言は RT105 を黙って何も見なくする。
deny contains msg if {
	is_object(bound)
	count(bound) == 0
	msg := "RT001 [宣言の形] data.root_decl.workload_bound が空です"
}

deny contains msg if {
	is_object(bound)
	some u, e in bound
	not env_token(e)
	msg := sprintf("RT001 [宣言の形] workload_bound.%s が env の名前（英小文字・数字・ハイフン）ではありません", [u])
}

# identity root が呼ぶ usecase は workload root に縛れない。縛ると RT103 と RT105 が同じ呼び出しを両側から落とす。
deny contains msg if {
	is_object(bound)
	is_object(declared)
	some u, _ in bound
	u in object.keys(declared)
	msg := sprintf("RT001 [宣言の形] %s を usecases と workload_bound の両方に宣言しています", [u])
}

deny contains msg if {
	is_object(raw_decl)
	not is_object(required)
	msg := "RT001 [宣言の形] data.root_decl.required_callers がオブジェクトではありません"
}

deny contains msg if {
	is_object(required)
	count(required) == 0
	msg := "RT001 [宣言の形] data.root_decl.required_callers が空です"
}

deny contains msg if {
	is_object(required)
	some u, v in required
	not except_ok(v)
	msg := sprintf("RT001 [宣言の形] required_callers.%s が、except（重複の無い env の名前の配列）だけを持つオブジェクトではありません", [u])
}

# 二重宣言すると、同じ usecase の呼び出しを RT103 が禁じ、RT106 が求める。
deny contains msg if {
	is_object(required)
	is_object(declared)
	some u, _ in required
	u in object.keys(declared)
	msg := sprintf("RT001 [宣言の形] %s を usecases と required_callers の両方に宣言しています", [u])
}

# workload_bound の env のほかの workload root にも求めると、RT105 と RT106 のどちらかが必ず落ちる。
deny contains msg if {
	hcl.input_ok
	is_object(required)
	is_object(bound)
	some u, v in required
	except_ok(v)
	env := bound[u]
	some d in required_roots(v)
	env_of(d) != env
	msg := sprintf("RT001 [宣言の形] required_callers.%s が env/%s を求めますが、workload_bound は %s を env/%s だけに縛ります（except に足すか、どちらかの宣言を直す）", [u, env_of(d), u, env])
}

except_ok(v) if {
	is_object(v)
	object.keys(v) == {"except"}
	is_array(v.except)
	count({e | some e in v.except}) == count(v.except)
	every e in v.except {
		env_token(e)
	}
}

# 払い出す env の根拠は deployment-identity/ADR-0003 決定9 と state-backend/ADR-0002 決定10。
deny contains msg if {
	is_object(raw_decl)
	not is_object(provisioning)
	msg := "RT001 [宣言の形] data.root_decl.service_provisioning が無いか、オブジェクトではありません"
}

deny contains msg if {
	is_object(provisioning)
	object.keys(provisioning) != {"envs", "backend", "identity"}
	msg := "RT001 [宣言の形] service_provisioning の鍵が envs・backend・identity ではありません"
}

deny contains msg if {
	is_object(provisioning)
	not provisioning_envs_ok
	msg := "RT001 [宣言の形] service_provisioning.envs が、env の名前の重複の無い空でない配列ではありません"
}

provisioning_envs_ok if {
	is_array(provisioning.envs)
	count(provisioning.envs) > 0
	count(provisioning.envs) == count(provisioning_envs)
	every e in provisioning.envs {
		env_token(e)
	}
}

deny contains msg if {
	is_object(provisioning)
	some k in ["backend", "identity"]
	not object.get(declared, object.get(provisioning, k, null), null) == "bootstrap"
	msg := sprintf("RT001 [宣言の形] service_provisioning.%s が usecases の bootstrap の usecase ではありません", [k])
}

deny contains msg if {
	is_object(provisioning)
	provisioning.backend == provisioning.identity
	msg := "RT001 [宣言の形] service_provisioning の backend と identity が同じ usecase です"
}

# us-east-1 にしか出ない metric の alarm を持つ usecase と、その通知先を置くかを受ける usecase の入力（ops-notification/ADR-0001 決定1）。
deny contains msg if {
	is_object(raw_decl)
	not global_alarms_ok
	msg := "RT001 [宣言の形] data.root_decl.global_metric_alarms が、notifier（required_callers の usecase）と input（英小文字で始まる英小文字・数字・_ の名前）と usecases（notifier を含まない、重複の無い usecase の名前の空でない配列）だけを持つオブジェクトではありません"
}

global_alarms_ok if {
	is_object(global_alarms)
	object.keys(global_alarms) == {"notifier", "input", "usecases"}
	is_object(required)
	is_string(global_alarms.notifier)
	required[global_alarms.notifier]
	is_string(global_alarms.input)
	regex.match(`^[a-z][a-z0-9_]*$`, global_alarms.input)
	is_array(global_alarms.usecases)
	count(global_alarms.usecases) > 0
	count(global_alarms.usecases) == count({u | some u in global_alarms.usecases})
	every u in global_alarms.usecases {
		is_string(u)
		regex.match(`^[a-z0-9-]+$`, u)
		u != global_alarms.notifier
	}
}

# workload root が呼ばない usecase（空の配列でよい）。消すと RT108 が何も見ないまま通るので、無いときも落とす。
deny contains msg if {
	is_object(raw_decl)
	not uncalled_ok
	msg := "RT001 [宣言の形] data.root_decl.uncalled_usecases が、重複の無い usecase の名前（英小文字・数字・ハイフン）の配列ではありません"
}

uncalled_ok if {
	is_array(uncalled)
	count(uncalled) == count({u | some u in uncalled})
	every u in uncalled {
		is_string(u)
		regex.match(`^[a-z0-9-]+$`, u)
	}
}

# --- 対象と件数 ---

deny contains msg if {
	count(listed) == 0
	msg := "RT002 [対象が0件] 走査の root に Terraform の構成ファイル（.tf と .tf.json）が1件もありません"
}

deny contains msg if {
	hcl.input_ok
	count(listed) > 0
	count(roots) == 0
	msg := "RT002 [root が0件] env/<env>/ にも env/<env>/identity/ にも .tf がありません"
}

deny contains msg if {
	hcl.input_ok
	some p in listed
	not p in read
	msg := sprintf("RT002 [件数の不一致] %s を入力（hcl-input）が読んでいません", [p])
}

deny contains msg if {
	some p in read
	not p in listed
	msg := sprintf("RT002 [件数の不一致] %s は独立の走査の一覧にありません", [p])
}

deny contains msg if {
	some p in tf_paths
	module_count(p) != object.get(module_counts, p, -1)
	msg := sprintf("RT002 [件数の不一致] %s の module block を %d 件読みましたが、独立の走査は %v 件です", [p, module_count(p), object.get(module_counts, p, "数えていない")])
}

deny contains msg if {
	some p in read
	is_tf_json(p)
	msg := sprintf("RT003 [未対応の入力] %s は検査が解釈しない JSON の構成です → HCL（.tf）で書く", [p])
}

deny contains msg if {
	some p in tf_paths
	root_kind(hcl.dir(p))
	override_file(base_name(p))
	msg := sprintf("RT003 [未対応の入力] %s は root の構成を上書きする override のファイルです。検査は上書きを合成しません → 元のファイルに書く", [p])
}

override_file(name) if name == "override.tf"

override_file(name) if endswith(name, "_override.tf")

deny contains msg if {
	hcl.input_ok
	is_object(declared)
	some u, _ in declared
	not concat("/", ["usecases", u]) in dirs
	msg := sprintf("RT004 [宣言が実体を指さない] usecases.%s を宣言していますが、usecases/%s に .tf がありません", [u, u])
}

deny contains msg if {
	hcl.input_ok
	env_token(management_env)
	not sprintf("env/%s/identity", [management_env]) in dirs
	msg := sprintf("RT004 [宣言が実体を指さない] management_env の %s の identity root（env/%s/identity）に .tf がありません", [management_env, management_env])
}

deny contains msg if {
	hcl.input_ok
	is_object(bound)
	some u, _ in bound
	not concat("/", ["usecases", u]) in dirs
	msg := sprintf("RT004 [宣言が実体を指さない] workload_bound.%s を宣言していますが、usecases/%s に .tf がありません", [u, u])
}

deny contains msg if {
	hcl.input_ok
	is_object(bound)
	some u, e in bound
	env_token(e)
	not concat("/", ["env", e]) in dirs
	msg := sprintf("RT004 [宣言が実体を指さない] workload_bound.%s の workload root（env/%s）に .tf がありません", [u, e])
}

deny contains msg if {
	hcl.input_ok
	is_object(required)
	some u, _ in required
	not concat("/", ["usecases", u]) in dirs
	msg := sprintf("RT004 [宣言が実体を指さない] required_callers.%s を宣言していますが、usecases/%s に .tf がありません", [u, u])
}

deny contains msg if {
	hcl.input_ok
	is_object(required)
	some u, v in required
	except_ok(v)
	some e in v.except
	not concat("/", ["env", e]) in dirs
	msg := sprintf("RT004 [宣言が実体を指さない] required_callers.%s.except の %s の workload root（env/%s）に .tf がありません", [u, e, e])
}

deny contains msg if {
	hcl.input_ok
	provisioning_envs_ok
	some e in provisioning.envs
	not concat("/", ["env", e, "identity"]) in dirs
	msg := sprintf("RT004 [宣言が実体を指さない] service_provisioning.envs の %s の identity root（env/%s/identity）に .tf がありません", [e, e])
}

# --- root が呼ぶ usecase（ADR-0604 決定3・4） ---

root_calls := [c | some c in module_calls; root_kind(c.dir)]

deny contains msg if {
	some c in root_calls
	not hcl.module_target(c.dir, c.source)
	msg := sprintf("RT104 [source が解けない] %s の module.%s の source が、走査の root の中を指す相対パスのリテラルではありません。呼ぶ先を判定できません", [c.path, c.name])
}

deny contains msg if {
	some c in root_calls
	root_kind(c.dir) == "identity"
	t := hcl.module_target(c.dir, c.source)
	not declared_kind(t)
	msg := sprintf("RT101 [identity root が呼ぶ先] %s の module.%s が %s を呼びます。identity root が呼べるのは、bootstrap か統制の構成物を持つと宣言した usecase だけです（ADR-0604 決定3）→ workload root（env/%s/）から呼ぶ", [c.path, c.name, t, env_of(c.dir)])
}

deny contains msg if {
	some c in root_calls
	root_kind(c.dir) == "identity"
	env_of(c.dir) != management_env
	t := hcl.module_target(c.dir, c.source)
	declared_kind(t) == "control"
	msg := sprintf("RT102 [統制の usecase] %s の module.%s が統制の構成物を持つ %s を呼びます。呼べるのは管理アカウント（%v）の identity root だけです（ADR-0604 決定3）", [c.path, c.name, t, management_env])
}

deny contains msg if {
	some c in root_calls
	root_kind(c.dir) == "workload"
	t := hcl.module_target(c.dir, c.source)
	kind := declared_kind(t)
	msg := sprintf("RT103 [workload root が呼ぶ先] %s の module.%s が %s の構成物を持つ %s を呼びます（ADR-0604 決定4）→ identity root（env/%s/identity/）から呼ぶ", [c.path, c.name, kind, t, env_of(c.dir)])
}

declared_kind(t) := declared[usecase_of(t)] if is_object(declared)

# --- 1つの env の workload root だけが呼ぶ usecase（宣言 workload_bound） ---
#
# identity root からの呼び出しは、workload_bound の usecase が usecases に無いこと（RT001）により RT101 が落とす。

deny contains msg if {
	some c in root_calls
	root_kind(c.dir) == "workload"
	t := hcl.module_target(c.dir, c.source)
	env := bound_env(t)
	env_of(c.dir) != env
	msg := sprintf("RT105 [呼べる workload root] %s の module.%s が %s を呼びます。呼べるのは env/%s/ の workload root だけです（宣言 workload_bound）", [c.path, c.name, t, env])
}

bound_env(t) := bound[usecase_of(t)] if is_object(bound)

# --- すべての workload root が呼ぶ usecase（宣言 required_callers） ---
#
# count・for_each は、評価後に0個になりうるため、呼び出し件数とは別に検査する。

required_roots(v) := {d | some d in roots; root_kind(d) == "workload"; not env_of(d) in {e | some e in v.except}}

required_calls(d, u) := [c | some c in root_calls; c.dir == d; not terraform_ignored(base_name(c.path)); usecase_of(hcl.module_target(c.dir, c.source)) == u]

# Terraform が構成として読まないファイル（configs.IsIgnoredFile）の呼び出しは、在っても実際には呼ばれない。
terraform_ignored(name) if startswith(name, ".")

terraform_ignored(name) if endswith(name, "~")

terraform_ignored(name) if {
	startswith(name, "#")
	endswith(name, "#")
}

deny contains msg if {
	hcl.input_ok
	is_object(required)
	some u, v in required
	except_ok(v)
	some d in required_roots(v)
	n := count(required_calls(d, u))
	n != 1
	msg := sprintf("RT106 [求める呼び出し] %s が usecases/%s を %d 回呼びます（ちょうど1回を期待。宣言 required_callers）", [d, u, n])
}

deny contains msg if {
	hcl.input_ok
	is_object(required)
	some u, v in required
	except_ok(v)
	some d in required_roots(v)
	some c in required_calls(d, u)
	some a in ["count", "for_each"]
	hcl.direct_attr(call_scope(c), a)
	msg := sprintf("RT106 [求める呼び出し] %s の module.%s が usecases/%s を %s つきで呼びます。評価の後に0個になりうるので、無条件に呼ぶ", [c.path, c.name, u, a])
}

deny contains msg if {
	hcl.input_ok
	is_object(required)
	some u, v in required
	except_ok(v)
	count(required_roots(v)) == 0
	msg := sprintf("RT106 [求める呼び出し] required_callers.%s が見る workload root が0件です（except がすべてを外しているか、workload root が無い）", [u])
}

# --- backend（ADR-0604 決定7・8） ---

deny contains msg if {
	some d in roots
	n := count([b | some b in backends; b.dir == d])
	n != 1
	msg := sprintf("RT201 [backend の数] root %s の backend が %d 件です（1件を期待）→ %s/backend.tf に backend \"s3\" を1つ置く", [d, n, d])
}

deny contains msg if {
	some b in backends
	root_kind(b.dir)
	b.path != sprintf("%s/backend.tf", [b.dir])
	msg := sprintf("RT201 [backend の置き場] %s が backend を持ちます → %s/backend.tf に置く", [b.path, b.dir])
}

deny contains msg if {
	some b in backends
	root_kind(b.dir)
	b.type != "s3"
	msg := sprintf("RT201 [backend の種類] %s の backend が %s です（s3 を期待）", [b.path, b.type])
}

deny contains msg if {
	some c in cloud_blocks
	root_kind(c.dir)
	msg := sprintf("RT201 [cloud block] %s が terraform の cloud block を持ちます。state は S3 backend に置きます（ADR-0604 決定7）", [c.path])
}

root_s3 := [b | some b in backends; root_kind(b.dir); b.type == "s3"]

deny contains msg if {
	some b in root_s3
	want := expected_key[root_kind(b.dir)]
	not literal_equals(b.attrs, "key", want)
	msg := sprintf("RT202 [backend の key] %s の key が %s のリテラルではありません（ADR-0604 決定7）", [b.path, want])
}

literal_equals(attrs, name, want) if {
	literal(attrs[name])
	attrs[name].value == want
}

deny contains msg if {
	some b in root_s3
	not literal_equals(b.attrs, "use_lockfile", true)
	msg := sprintf("RT203 [lock file] %s の use_lockfile が真偽値のリテラル true ではありません（ADR-0604 決定8）", [b.path])
}

deny contains msg if {
	some b in root_s3
	not literal_equals(b.attrs, "encrypt", true)
	msg := sprintf("RT204 [暗号化] %s の encrypt が真偽値のリテラル true ではありません（ADR-0604 決定7）", [b.path])
}

deny contains msg if {
	some b in root_s3
	has_attr(b, "dynamodb_table")
	msg := sprintf("RT205 [DynamoDB の lock] %s が dynamodb_table を持ちます。lock は lock file で取ります（ADR-0604 決定8）→ dynamodb_table を消す", [b.path])
}

deny contains msg if {
	some b in root_s3
	has_attr(b, "kms_key_id")
	msg := sprintf("RT206 [鍵の書き方] %s が kms_key_id を書きます → 書かず、init の -backend-config で渡す（ADR-0604 決定7。make の init が state の鍵と照合した値を渡す）", [b.path])
}

# --- root の間の locals の一致（deployment-identity/ADR-0201 決定13・15） ---
#
# 宣言 shared_locals の各 root のトップレベルの locals に、各名前がちょうど1つ、リテラルで在り、値の種類に合い、どの root
# でも同じ字面であること。参照や関数の呼び出しを含む値は、中身を読まずにリテラルでないものとして落とす。

shared_defs(d, n) := [a | some [d2, a] in hcl.local_attrs(doc); d2 == d; a.path == n]

shared_value(d, n) := shared_defs(d, n)[0].expr.value if {
	count(shared_defs(d, n)) == 1
	hcl.is_literal(shared_defs(d, n)[0].expr)
}

shared_valid(d, n, kind) if shared_kind_ok(kind, shared_value(d, n))

shared_kind_ok("env", v) if env_token(v)

shared_kind_ok("env_list", v) if {
	is_array(v)
	count(v) > 0
	every x in v {
		env_token(x)
	}
	count({x | some x in v}) == count(v)
}

shared_kind_ok("name_list", v) if {
	is_array(v)
	every x in v {
		env_token(x)
		count(x) <= 20
	}
	count({x | some x in v}) == count(v)
}

deny contains msg if {
	hcl.input_ok
	shared_locals_ok
	some g in shared_locals
	some d in g.dirs
	some n, _ in g.names
	count(shared_defs(d, n)) != 1
	msg := sprintf("RT301 [root の間の locals] %s の locals に %s がちょうど1つではありません（%d 個）（宣言 shared_locals）", [d, n, count(shared_defs(d, n))])
}

deny contains msg if {
	hcl.input_ok
	shared_locals_ok
	some g in shared_locals
	some d in g.dirs
	some n, kind in g.names
	count(shared_defs(d, n)) == 1
	not shared_valid(d, n, kind)
	msg := sprintf("RT301 [root の間の locals] %s の local.%s が、%s のリテラル（env は env の名前の文字列、env_list は重複の無い env の名前の空でない配列、name_list は重複の無い20文字以内の論理名の配列）ではありません", [d, n, kind])
}

deny contains msg if {
	hcl.input_ok
	shared_locals_ok
	some g in shared_locals
	some n, kind in g.names
	some d1 in g.dirs
	some d2 in g.dirs
	d1 < d2
	shared_kind_ok(kind, shared_value(d1, n))
	shared_kind_ok(kind, shared_value(d2, n))
	shared_value(d1, n) != shared_value(d2, n)
	msg := sprintf("RT301 [root の間の locals] local.%s の字面が %s（%v）と %s（%v）で違います（宣言 shared_locals）", [n, d1, shared_value(d1, n), d2, shared_value(d2, n)])
}

# --- root の module の引数への local の受け渡し（deployment-identity/ADR-0201 決定13） ---
#
# 宣言 local_arguments の各 root に、名前が module の module block がちょうど1つ在り、その引数 argument がちょうど1つで、式が
# `local.<local>` の参照そのもの（添字・関数・変換を含まない）であること。

argument_modules(d, m) := [b | some b in hcl.tf_blocks(doc, "module"); hcl.dir(b.file) == d; b.labels == [m]]

argument_defs(b, a) := [x | some x in b.attributes; x.parent == -1; x.path == a]

deny contains msg if {
	hcl.input_ok
	local_arguments_ok
	some g in local_arguments
	some d in g.dirs
	count(argument_modules(d, g.module)) != 1
	msg := sprintf("RT302 [module の引数の local] %s に module \"%s\" がちょうど1つではありません（%d 個）（宣言 local_arguments）", [d, g.module, count(argument_modules(d, g.module))])
}

deny contains msg if {
	hcl.input_ok
	local_arguments_ok
	some g in local_arguments
	some d in g.dirs
	[b] := argument_modules(d, g.module)
	defs := argument_defs(b, g.argument)
	not local_reference(defs, g.local)
	msg := sprintf("RT302 [module の引数の local] %s の module \"%s\" の引数 %s が、local.%s をそのまま渡す式ではありません（宣言 local_arguments）", [d, g.module, g.argument, g.local])
}

local_reference(defs, l) if {
	[x] := defs
	x.expr.kind == "traversal"
	x.expr.root == "local"
	x.expr.steps == [{"kind": "attr", "name": l}]
}

# --- 2つの root の、外す env の一覧の包含（deployment-identity/ADR-0201 決定15） ---
#
# 宣言 retired_envs の2つの root のトップレベルの locals に、name がちょうど1つ、重複の無い env の名前の配列（空でもよい）の
# リテラルで在り、protected_envs の env を含まず、subset の root の一覧が superset の root の一覧の部分集合であること。

retired_roots := {"superset": retired_decl.superset, "subset": retired_decl.subset} if retired_decl_ok

retired_value(d) := shared_value(d, retired_decl.name)

# 外す env の名前は、scripts/aws/setup が読む env の名前と同じ形（英小文字で始まる）に限る。数字だけの値（アカウントの ID）を
# 受けず、形の違う値はメッセージに出さない。
retired_env(x) if {
	is_string(x)
	regex.match(`^[a-z][a-z0-9-]{0,31}$`, x)
}

retired_valid(d) if {
	v := retired_value(d)
	is_array(v)
	every x in v {
		retired_env(x)
	}
	count({x | some x in v}) == count(v)
}

deny contains msg if {
	hcl.input_ok
	some _, d in retired_roots
	count(shared_defs(d, retired_decl.name)) != 1
	msg := sprintf("RT303 [外す env の一覧] %s の locals に %s がちょうど1つではありません（%d 個）（宣言 retired_envs）", [d, retired_decl.name, count(shared_defs(d, retired_decl.name))])
}

deny contains msg if {
	hcl.input_ok
	some _, d in retired_roots
	count(shared_defs(d, retired_decl.name)) == 1
	not retired_valid(d)
	msg := sprintf("RT303 [外す env の一覧] %s の local.%s が、重複の無い env の名前の配列（空でもよい）のリテラルではありません", [d, retired_decl.name])
}

deny contains msg if {
	hcl.input_ok
	some _, d in retired_roots
	retired_valid(d)
	some e in retired_value(d)
	e in retired_decl.protected_envs
	msg := sprintf("RT303 [外す env の一覧] %s の local.%s が、外せない env %s を含みます（宣言 retired_envs.protected_envs）", [d, retired_decl.name, e])
}

deny contains msg if {
	hcl.input_ok
	retired_valid(retired_roots.superset)
	retired_valid(retired_roots.subset)
	extra := {e | some e in retired_value(retired_roots.subset)} - {e | some e in retired_value(retired_roots.superset)}
	count(extra) > 0
	msg := sprintf("RT303 [外す env の一覧] %s の local.%s の %v が、%s の同じ local に無い（部分集合ではない）。上位の root から先に外します", [retired_roots.subset, retired_decl.name, sort(extra), retired_roots.superset])
}

# 2つの root の、共有の一覧の data source（宣言 retired_envs.source）は、ちょうど1つで、ちょうど1つの lifecycle の中にちょうど1つの
# postcondition を持ち、その condition が alltrue([for <v> in local.<name> : contains(keys(jsondecode(self.<attribute>)), <v>)]) の式の木
# （反復変数は1つで、if・キー・`...` を持たない）で、参照が local.<name> と self.<attribute> だけであること（外す env が共有の一覧に
# 在ることを plan で見る）。

retired_source_blocks(d) := [b |
	some b in hcl.tf_blocks(doc, "data")
	hcl.dir(b.file) == d
	b.labels == [retired_decl.source.type, retired_decl.source.name]
]

retired_source_label := sprintf("data.%s.%s", [retired_decl.source.type, retired_decl.source.name])

ref_address(r) := concat(".", array.concat([r.root], [s.name | some s in r.steps; s.kind == "attr"])) if {
	every s in r.steps {
		s.kind == "attr"
	}
}

retired_condition_ok(b) if {
	lifecycles := [i | some i, n in b.blocks; n.type == "lifecycle"; n.parent == -1]
	count(lifecycles) == 1
	count([n | some n in b.blocks; n.type == "lifecycle"]) == 1
	posts := [j | some j, n in b.blocks; n.type == "postcondition"; n.parent == lifecycles[0]]
	count(posts) == 1
	count([n | some n in b.blocks; n.type == "postcondition"]) == 1
	conds := [a | some a in b.attributes; a.parent == posts[0]; a.path == "lifecycle.postcondition.condition"]
	count(conds) == 1
	e := conds[0].expr
	e.kind == "call"
	e.name == "alltrue"
	e.expand == false
	count(e.args) == 1
	retired_for_ok(e.args[0])
	every r in conds[0].refs {
		not r.filter
	}
	{ref_address(r) | some r in conds[0].refs} == {concat(".", ["local", retired_decl.name]), concat(".", ["self", retired_decl.source.attribute])}
	count(conds[0].refs) == count({ref_address(r) | some r in conds[0].refs})
}

retired_for_ok(f) if {
	f.kind == "for"
	f.key_var == ""
	f.key == null
	f.cond == null
	f.group == false
	f.collection == {"kind": "traversal", "root": "local", "steps": [{"kind": "attr", "name": retired_decl.name}]}
	f.value == {"kind": "call", "name": "contains", "expand": false, "args": [
		{"kind": "call", "name": "keys", "expand": false, "args": [{"kind": "call", "name": "jsondecode", "expand": false, "args": [{"kind": "traversal", "root": "self", "steps": [{"kind": "attr", "name": retired_decl.source.attribute}]}]}]},
		{"kind": "traversal", "root": f.value_var, "steps": []},
	]}
}

deny contains msg if {
	hcl.input_ok
	some _, d in retired_roots
	n := count(retired_source_blocks(d))
	n != 1
	msg := sprintf("RT303 [外す env の一覧] %s に %s がちょうど1つではありません（%d 個）（宣言 retired_envs.source）", [d, retired_source_label, n])
}

deny contains msg if {
	hcl.input_ok
	some _, d in retired_roots
	blocks := retired_source_blocks(d)
	count(blocks) == 1
	not retired_condition_ok(blocks[0])
	msg := sprintf("RT303 [外す env の一覧] %s の %s が、ちょうど1つの lifecycle の中のちょうど1つの postcondition で、alltrue([for e in local.%s : contains(keys(jsondecode(self.%s)), e)]) の形の、local.%s と self.%s だけを参照する condition を持ちません", [d, retired_source_label, retired_decl.name, retired_decl.source.attribute, retired_decl.name, retired_decl.source.attribute])
}

# --- サービス基盤のリポジトリへの払い出し（deployment-identity/ADR-0003 決定9） ---
#
# identity root が渡す provision_service は、参照や関数呼び出しを含まず、宣言の env では true、ほかでは false に評価される値を求める。

provisioning_usecases := {provisioning.backend, provisioning.identity} if provisioning_envs_ok

provisioning_calls := [c |
	some c in root_calls
	root_kind(c.dir) == "identity"
	t := hcl.module_target(c.dir, c.source)
	usecase_of(t) in provisioning_usecases
]

deny contains msg if {
	some c in provisioning_calls
	want := env_of(c.dir) in provisioning_envs
	not provision_literal(c, want)
	msg := sprintf("RT401 [払い出しの真偽値] %s の module.%s の provision_service が、参照や関数の呼び出しを含まない %v ではありません（宣言 service_provisioning.envs）", [c.path, c.name, want])
}

provision_literal(c, want) if {
	e := hcl.direct_attr(call_scope(c), "provision_service")
	hcl.is_literal(e)
	e.value == want
}

call_scope(c) := hcl.scope_of(b) if {
	some b in hcl.doc.blocks
	b.type == "module"
	b.file == c.path
	b.labels == [c.name]
}

# 呼び出しが欠けると、RT401 はその usecase の真偽値を照合できない。
deny contains msg if {
	hcl.input_ok
	provisioning_envs_ok
	some d in roots
	root_kind(d) == "identity"
	some u in ["backend", "identity"]
	n := count([c | some c in provisioning_calls; c.dir == d; usecase_of(hcl.module_target(c.dir, c.source)) == provisioning[u]])
	n != 1
	msg := sprintf("RT402 [払い出しの名前の出所] %s が %s を %d 回呼びます（1回を期待）", [d, provisioning[u], n])
}

service_refs := {
	"identity": {"bucket_names": "service_bucket_names", "key_alias_names": "service_key_alias_names"},
	"backend": {"provisioning_grant": "service_provisioning_grant"},
}

other_side := {"identity": "backend", "backend": "identity"}

deny contains msg if {
	some c in provisioning_calls
	env_of(c.dir) in provisioning_envs
	some side, refs in service_refs
	usecase_of(hcl.module_target(c.dir, c.source)) == provisioning[side]
	some item, output in refs
	not service_item_from(c, item, output, other_side[side])
	msg := sprintf("RT402 [払い出しの名前の出所] %s の module.%s の service.%s が、同じ root の %s の出力 %s のただ1つの参照ではありません", [c.path, c.name, item, provisioning[other_side[side]], output])
}

deny contains msg if {
	some c in provisioning_calls
	env_of(c.dir) in provisioning_envs
	e := hcl.direct_attr(call_scope(c), "service")
	e.kind == "object"
	some it in e.items
	not hcl.literal_string(it.key)
	msg := sprintf("RT402 [払い出しの名前の出所] %s の module.%s の service が、リテラルでない key を持ちます（名前の出所を判定できません）", [c.path, c.name])
}

service_item_from(c, item, output, side) if {
	e := hcl.direct_attr(call_scope(c), "service")
	e.kind == "object"
	values := [it.value | some it in e.items; hcl.literal_string(it.key) == item]
	count(values) == 1
	some b in provisioning_calls
	b.dir == c.dir
	usecase_of(hcl.module_target(b.dir, b.source)) == provisioning[side]
	hcl.address_of(values[0]) == concat(".", ["module", b.name, output])
}

# --- us-east-1 にしか出ない metric の alarm の通知先（ops-notification/ADR-0001 決定1） ---
#
# 通知先を置く usecase の呼び出しは、宣言の usecase のどれかを同じ workload root が呼ぶときだけ true を、ほかでは false を、参照や
# 関数呼び出しを含まないリテラルで渡す。入力を渡さない呼び出しも落とす（宣言の input の名前が実体とずれたとき、どの呼び出しも
# 照らさずに通らないように）。

global_alarm_root(d) if {
	some c in root_calls
	c.dir == d
	not terraform_ignored(base_name(c.path))
	usecase_of(hcl.module_target(c.dir, c.source)) in {u | some u in global_alarms.usecases}
}

deny contains msg if {
	hcl.input_ok
	global_alarms_ok
	some c in root_calls
	root_kind(c.dir) == "workload"
	not terraform_ignored(base_name(c.path))
	usecase_of(hcl.module_target(c.dir, c.source)) == global_alarms.notifier
	want := global_alarm_root_value(c.dir)
	not global_alarm_literal(c, want)
	msg := sprintf("RT107 [global の metric の alarm の通知先] %s の module.%s の %s が、参照や関数の呼び出しを含まない %v ではありません（%s が %v のどれかを呼ぶかで決まる。宣言 global_metric_alarms）", [c.path, c.name, global_alarms.input, want, c.dir, sort(global_alarms.usecases)])
}

# --- workload root が呼ばない usecase ---
#
# 宣言 uncalled_usecases の usecase を、workload root が呼ばない。Terraform が構成として読まないファイルの呼び出しは数えない。

deny contains msg if {
	hcl.input_ok
	uncalled_ok
	some c in root_calls
	root_kind(c.dir) == "workload"
	not terraform_ignored(base_name(c.path))
	u := usecase_of(hcl.module_target(c.dir, c.source))
	u in {x | some x in uncalled}
	msg := sprintf("RT108 [呼ばない usecase] %s の module.%s が %s を呼びます（宣言 uncalled_usecases）", [c.path, c.name, u])
}

# このリポジトリの workload root は us-east-1 の通知先を置かない（true を渡さない）。宣言 global_metric_alarms の usecase が
# uncalled_usecases から抜けると、その usecase を呼ぶ root に RT107 が true を求めて通るので、抜けを落とす。
deny contains msg if {
	global_alarms_ok
	uncalled_ok
	some u in global_alarms.usecases
	not u in {x | some x in uncalled}
	msg := sprintf("RT108 [呼ばない usecase] 宣言 global_metric_alarms の usecases の %s が、uncalled_usecases にありません", [u])
}

default global_alarm_root_value(_) := false

global_alarm_root_value(d) if global_alarm_root(d)

global_alarm_literal(c, want) if {
	e := hcl.direct_attr(call_scope(c), global_alarms.input)
	hcl.is_literal(e)
	e.value == want
}
