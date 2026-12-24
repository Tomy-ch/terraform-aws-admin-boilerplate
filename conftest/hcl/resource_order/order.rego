# resource の作成の順序の検査。宣言した module の resource が、depends_on に宣言した resource を持つこと。
#
# 入力は scripts/terraform/hcl-input が走査の root の下から作る JSON。make が別の経路で数えた
# 構成ファイルの一覧（data.resource_order_files）と、入力が読んだファイルを突き合わせる（ADR-0702 決定15）。
package resource_order

import data.lib.hcl_input as hcl

default rules := []

rules := data.resource_order_decl.rules if is_array(data.resource_order_decl.rules)

default listed := set()

listed := {p | some p in data.resource_order_files} if is_array(data.resource_order_files)

# JSON の構成は検査が解釈しないので、数えたうえで落とす（ADR-0501 決定5、ADR-0103 決定11）。
is_tf_json(path) if endswith(path, ".tf.json")

doc := input if hcl.input_ok

read := {f.path | some f in doc.files; is_config(f.path)}

is_config(path) if hcl.is_tf(path)

is_config(path) if is_tf_json(path)

rule_keys := {"module", "resource", "after", "adr"}

# 呼び出しの規則: module の中の module の呼び出し call が、呼び出し先 target を source に持ち、入力 input に value
# （var.<名前> かその属性か、module.<名前>.<output>）をそのまま渡す。呼び出し先の resource が depends_on でその入力を参照する規則と組にして、
# 順序の識別子が呼び出し先へ届くことを見る。
call_keys := {"module", "call", "target", "input", "value", "adr"}

well_formed(r) if {
	is_object(r)
	{k | some k, _ in r} == rule_keys
	every k in rule_keys {
		is_string(r[k])
		r[k] != ""
	}
	count(split(r.resource, ".")) == 2
	count(split(r.after, ".")) == 2
}

call_rule(r) if {
	is_object(r)
	{k | some k, _ in r} == call_keys
	every k in call_keys {
		is_string(r[k])
		r[k] != ""
	}
	hcl_identifier(r.call)
	hcl_identifier(r.input)
	call_value(r.value)
}

# call_value は、呼び出しの規則の value が受ける形: var.<名前> とその属性か、呼び出し元の module の別の呼び出しの
# output（module.<名前>.<output>）か、count を持つ別の呼び出しの固定の instance の output（module.<名前>[<n>].<output>。
# n は 0 以上の整数を先頭の 0 なしで書いた字面）。
call_value(v) if {
	parts := split(v, ".")
	count(parts) >= 2
	parts[0] == "var"
	every p in array.slice(parts, 1, count(parts)) {
		hcl_identifier(p)
	}
}

call_value(v) if {
	parts := split(v, ".")
	count(parts) == 3
	parts[0] == "module"
	hcl_identifier(parts[1])
	hcl_identifier(parts[2])
}

call_value(v) if {
	m := regex.find_all_string_submatch_n(`^module\.([^.\[\]]+)\[(0|[1-9][0-9]*)\]\.([^.\[\]]+)$`, v, -1)
	count(m) == 1
	hcl_identifier(m[0][1])
	hcl_identifier(m[0][3])
}

deny contains msg if {
	some e in hcl.input_errors
	msg := sprintf("RO007 [入力の形] %s → make resource-order-check から起動する。hcl-input の出力と conftest/hcl/lib/hcl_input.rego の読む形を揃える", [e])
}

deny contains msg if {
	count(rules) == 0
	msg := "RO001 [宣言の形] data.resource_order_decl.rules が空か、配列ではありません"
}

deny contains msg if {
	some i, r in rules
	not well_formed(r)
	not call_rule(r)
	msg := sprintf("RO001 [宣言の形] rules[%d] が module / resource / after / adr の4つの空でない文字列（resource と after は <型>.<名前>。after は var.<名前> でもよい）か、module / call / target / input / value / adr の6つの空でない文字列（value は var.<名前> かその属性か、module.<名前>.<output> か、module.<名前>[<n>].<output>。n は 0 以上の整数を先頭の 0 なしで書く）を持ちません", [i])
}

deny contains msg if {
	count(listed) == 0
	msg := "RO002 [対象が0件] 走査の root に Terraform の構成ファイル（.tf と .tf.json）が1件もありません"
}

deny contains msg if {
	hcl.input_ok
	some p in listed
	not p in read
	msg := sprintf("RO002 [件数の不一致] %s を入力（hcl-input）が読んでいません", [p])
}

deny contains msg if {
	some p in read
	not p in listed
	msg := sprintf("RO002 [件数の不一致] %s は独立の走査の一覧にありません", [p])
}

deny contains msg if {
	some p in read
	is_tf_json(p)
	msg := sprintf("RO006 [未対応の入力] %s は検査が解釈しない JSON の構成です → HCL（.tf）で書く", [p])
}

module_files(module) := {p | some p in read; hcl.dir(p) == module}

deny contains msg if {
	hcl.input_ok
	some r in rules
	rule_ok(r)
	count(module_files(r.module)) == 0
	msg := sprintf("RO003 [module が無い] %s に構成ファイルがありません。module を動かしたなら resource_order の宣言を直してください", [r.module])
}

declared(module, address) := [c |
	some c in hcl.components(doc)
	c.id == sprintf("%s#resource.%s", [module, address])
]

deny contains msg if {
	hcl.input_ok
	some r in rules
	well_formed(r)
	count(module_files(r.module)) > 0
	some address in resource_addresses(r)
	n := count(declared(r.module, address))
	n != 1
	msg := sprintf("RO004 [resource が無い] %s の resource %s が %d 件です（1件を期待）。address を変えたなら resource_order の宣言を直してください", [r.module, address, n])
}

# after が var.<名前> の場合、その variable の宣言は別の RO004 が検査する。
resource_addresses(r) := {r.resource} if startswith(r.after, "var.")

resource_addresses(r) := {r.resource, r.after} if not startswith(r.after, "var.")

rule_ok(r) if well_formed(r)

rule_ok(r) if call_rule(r)

variables(module, name) := [b |
	some b in doc.blocks
	hcl.is_tf(b.file)
	hcl.dir(b.file) == module
	b.type == "variable"
	b.labels == [name]
]

deny contains msg if {
	hcl.input_ok
	some r in rules
	well_formed(r)
	count(module_files(r.module)) > 0
	startswith(r.after, "var.")
	name := substring(r.after, 4, -1)
	n := count(variables(r.module, name))
	n != 1
	msg := sprintf("RO004 [variable が無い] %s の variable %s が %d 件です（1件を期待）。入力の名前を変えたなら resource_order の宣言を直してください", [r.module, name, n])
}

# depends_on は、depends_on の tuple の要素のうち、段がすべて属性の参照の address を返す。
depends_on(s) := {a |
	e := hcl.direct_attr(s, "depends_on")
	e.kind == "tuple"
	some it in e.items
	a := hcl.address_of(it)
}

deny contains msg if {
	some r in rules
	well_formed(r)
	some c in declared(r.module, r.resource)
	not r.after in depends_on(c.scope)
	msg := sprintf("RO005 [順序] %s の %s が depends_on に %s を持ちません（%s）", [c.path, r.resource, r.after, r.adr])
}

calls(module, name) := [b |
	some b in doc.blocks
	hcl.is_tf(b.file)
	hcl.dir(b.file) == module
	b.type == "module"
	b.labels == [name]
]

deny contains msg if {
	hcl.input_ok
	some r in rules
	call_rule(r)
	count(module_files(r.module)) > 0
	n := count(calls(r.module, r.call))
	n != 1
	msg := sprintf("RO008 [呼び出しの入力] %s の module.%s が %d 件です（1件を期待）（%s）", [r.module, r.call, n, r.adr])
}

deny contains msg if {
	some r in rules
	call_rule(r)
	some b in calls(r.module, r.call)
	not calls_target(b, r)
	msg := sprintf("RO008 [呼び出しの入力] %s の module.%s の source が %s を指しません（%s）", [b.file, r.call, r.target, r.adr])
}

calls_target(b, r) if {
	e := hcl.direct_attr(hcl.scope_of(b), "source")
	hcl.module_target(r.module, hcl.literal_string(e)) == r.target
}

deny contains msg if {
	some r in rules
	call_rule(r)
	some b in calls(r.module, r.call)
	not passes_value(b, r)
	msg := sprintf("RO008 [呼び出しの入力] %s の module.%s が %s に %s をそのまま渡していません（%s）", [b.file, r.call, r.input, r.value, r.adr])
}

passes_value(b, r) if {
	e := hcl.direct_attr(hcl.scope_of(b), r.input)
	hcl.address_of(e) == r.value
}

passes_value(b, r) if {
	e := hcl.direct_attr(hcl.scope_of(b), r.input)
	call_address(e) == r.value
}

# call_address は、count を持つ呼び出しの固定の instance の output を参照する式（module.<名前>[<n>].<output>）の
# address を返す。段がちょうど「属性・添字・属性」で、添字が 0 以上の整数の数のリテラルのときだけ。文字列の添字
# （for_each の instance）、splat、変数や式の添字は受けない。RO008 の照合だけが使い、hcl.address_of は添字を
# 受けないまま残す（moved・root・depends_on の読みを広げない）。
call_address(e) := sprintf("module.%s[%d].%s", [e.steps[0].name, n, e.steps[2].name]) if {
	e.kind == "traversal"
	e.root == "module"
	count(e.steps) == 3
	e.steps[0].kind == "attr"
	e.steps[1].kind == "index"
	e.steps[2].kind == "attr"
	e.steps[1].index.form == "literal"
	n := e.steps[1].index.value
	is_number(n)
	n >= 0
	n == floor(n)
}

# hcl_identifier は、HCL の識別子（Unicode の文字か _ で始まり、文字・数字・_・- が続く）かを返す。
hcl_identifier(s) if regex.match(`^[\p{L}_][\p{L}\p{N}_-]*$`, s)
