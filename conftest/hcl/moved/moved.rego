# ADR-0202 決定6 の検査。tf-local policy-result が規則を数えられるよう、deny contains は行頭に置く。
package moved

import data.lib.hcl_input as hcl

head := input if hcl.input_ok

default raw_base := null

raw_base := data.moved_base

base_errors := {"data.moved_base がオブジェクトではありません"} if not is_object(raw_base)

base_errors := errs if {
	is_object(raw_base)
	shape := hcl.shape_errors(object.get(raw_base, "doc", null))
	errs := shape | {e | shape == set(); some e in hcl.count_errors(raw_base.doc, object.get(raw_base, "hcl_parsed_files", null), object.get(raw_base, "hcl_block_counts", null))}
}

default base_ok := false

base_ok if base_errors == set()

base := raw_base.doc if base_ok

deny contains msg if {
	some e in hcl.input_errors
	msg := sprintf("MV005 [入力の形] HEAD の木: %s → make moved-check から起動する", [e])
}

deny contains msg if {
	some e in base_errors
	msg := sprintf("MV001 [比べる木の形] 最初の親の木: %s → make moved-check から起動する", [e])
}

# state を持たない tests・reference は対象外。ファイル名の除外は Terraform の configs.IsIgnoredFile に沿う。

tops := ["usecases/", "modules/", "env/"]

in_scope(path) if {
	hcl.is_tf(path)
	some top in tops
	startswith(path, top)
	not outside_state(path)
	not ignored(base_name(path))
}

outside_state(path) if regex.match(`^(usecases/[^/]+(/internal/[^/]+)?|modules/[^/]+(/internal/[^/]+)?|env/[^/]+(/identity)?)/(tests|reference)/`, path)

base_name(path) := parts[count(parts) - 1] if parts := split(path, "/")

ignored(name) if startswith(name, ".")

ignored(name) if endswith(name, "~")

ignored(name) if {
	startswith(name, "#")
	endswith(name, "#")
}

decl_of(b) := concat(".", b.labels) if {
	b.type == "resource"
	count(b.labels) == 2
}

decl_of(b) := concat("", ["module.", b.labels[0]]) if {
	b.type == "module"
	count(b.labels) == 1
}

decls(doc) := {[hcl.dir(b.file), decl_of(b)] |
	some b in doc.blocks
	in_scope(b.file)
	decl_of(b)
}

base_decls := decls(base)

head_decls := decls(head)

gone := base_decls - head_decls

deny contains msg if {
	base_ok
	hcl.input_ok
	count(base_decls) == 0
	msg := "MV002 [比べる宣言が0件] 最初の親の木の usecases・modules・env に resource と module の宣言がありません。取り出しの範囲が空です"
}

trees := {"最初の親の木": base, "HEAD の木": head}

deny contains msg if {
	base_ok
	hcl.input_ok
	some name, doc in trees
	some top in tops
	not present(doc, top)
	msg := sprintf("MV002 [比べる範囲の欠け] %s に %s の .tf がありません。走査の root が欠けています", [name, top])
}

present(doc, top) if {
	some f in doc.files
	startswith(f.path, top)
	in_scope(f.path)
}

# decls が拾えない label の数の崩れは、MV001 と MV005 で別に落とす。
malformed(b) if {
	b.type == "resource"
	count(b.labels) != 2
}

malformed(b) if {
	b.type == "module"
	count(b.labels) != 1
}

deny contains msg if {
	base_ok
	some b in base.blocks
	in_scope(b.file)
	malformed(b)
	msg := sprintf("MV001 [比べる木の形] 最初の親の木: %s:%d の %s の label の数が違います → make moved-check から起動する", [b.file, b.line, b.type])
}

deny contains msg if {
	hcl.input_ok
	some b in head.blocks
	in_scope(b.file)
	malformed(b)
	msg := sprintf("MV005 [入力の形] HEAD の木: %s:%d の %s の label の数が違います → make moved-check から起動する", [b.file, b.line, b.type])
}

resolvable(e) if {
	e.kind == "traversal"
	every s in e.steps {
		s.kind in {"attr", "index"}
	}
}

plain(e) := hcl.address_of(e) if resolvable(e)

to_of(b) := plain(hcl.direct_attr(hcl.scope_of(b), "to")) if b.type == "moved"

to_of(b) := "" if {
	b.type == "moved"
	not plain(hcl.direct_attr(hcl.scope_of(b), "to"))
}

to_of(b) := "" if b.type == "removed"

movers := {[hcl.dir(b.file), b.type, f, to_of(b)] |
	some b in head.blocks
	in_scope(b.file)
	b.type in {"moved", "removed"}
	f := plain(hcl.direct_attr(hcl.scope_of(b), "from"))
}

deny contains msg if {
	some b in head.blocks
	in_scope(b.file)
	b.type in {"moved", "removed"}
	not resolvable(hcl.direct_attr(hcl.scope_of(b), "from"))
	msg := sprintf("MV102 [解けない from] %s:%d の %s の from を、属性と添字の traversal として読めません", [b.file, b.line, b.type])
}

covers(from, a) if from == a

below(from, a) if startswith(a, concat("", [from, "."]))

covered_in(d, a) if {
	some [d2, _, f, _] in movers
	d2 == d
	covers(f, a)
}

covered_in(d, a) if {
	some [d2, "removed", f, _] in movers
	d2 == d
	below(f, a)
}

covered_in(d, a) if {
	some [d2, "moved", f, to] in movers
	d2 == d
	to != ""
	below(f, a)
	t0 := resolve(d, module_names(to))
	rest := split(substring(a, count(f) + 1, -1), ".")
	count(rest) >= 2
	hops := module_names(concat(".", array.slice(rest, 0, count(rest) - 2)))
	some k in numbers.range(0, count(hops))
	dk := resolve(t0, array.slice(hops, 0, k))
	kept_or_moved(dk, concat(".", array.slice(rest, 2 * k, count(rest))), k == count(hops))
}

# 宣言の存続を数えるのは、残りの module の段を辿り切った先だけ。
kept_or_moved(t, rel, true) if [t, rel] in head_decls

kept_or_moved(t, rel, _) if {
	some [t2, _, f, _] in movers
	t2 == t
	f == rel
}

module_names("") := []

module_names(path) := [segs[k] | some k in numbers.range(0, count(segs) - 1); k % 2 == 1] if {
	path != ""
	segs := split(path, ".")
	count(segs) % 2 == 0
	count({k | some k in numbers.range(0, count(segs) - 1); k % 2 == 0; segs[k] != "module"}) == 0
}

hop(d, n) := t if {
	ts := {t2 | some [c, m, t2] in head_edges; c == d; m == n}
	count(ts) == 1
	some t in ts
}

resolve(d, names) := d if count(names) == 0

resolve(d, names) := hop(d, names[0]) if count(names) == 1

resolve(d, names) := hop(hop(d, names[0]), names[1]) if count(names) == 2

resolve(d, names) := hop(hop(hop(d, names[0]), names[1]), names[2]) if count(names) == 3

resolve(d, names) := hop(hop(hop(hop(d, names[0]), names[1]), names[2]), names[3]) if count(names) == 4

# Rego では再帰できないため、env の root → usecase → internal → modules の3段に1段の余裕を持たせ、呼び手を4段まで辿る。

edges(doc) := {[c.dir, c.name, t] |
	some c in hcl.module_calls(doc)
	in_scope(c.path)
	t := hcl.module_target(c.dir, c.source)
}

head_edges := edges(head)

base_edges := edges(base)

callers(d) := {[c, m] | some [c, m, t] in base_edges; t == d}

prefixed(m, a) := concat("", ["module.", m, ".", a])

cov0(d, a) if covered_in(d, a)

cov1(d, a) if cov0(d, a)

cov1(d, a) if {
	count(callers(d)) > 0
	every call in callers(d) {
		cov0(call[0], prefixed(call[1], a))
	}
}

cov2(d, a) if cov1(d, a)

cov2(d, a) if {
	count(callers(d)) > 0
	every call in callers(d) {
		cov1(call[0], prefixed(call[1], a))
	}
}

cov3(d, a) if cov2(d, a)

cov3(d, a) if {
	count(callers(d)) > 0
	every call in callers(d) {
		cov2(call[0], prefixed(call[1], a))
	}
}

cov4(d, a) if cov3(d, a)

cov4(d, a) if {
	count(callers(d)) > 0
	every call in callers(d) {
		cov3(call[0], prefixed(call[1], a))
	}
}

# 退役した env の root。env の root のディレクトリが HEAD の木から丸ごと消え、その env がデプロイブランチの宣言
# （.github/settings/branches.json の deploy。make moved-check が scripts/terraform/moved-check envs で lib/branchdecl の読み方の
# env の集合を data の deploy_envs へ渡す）からも消えているときだけ、その root の宣言は移行手段を持たずに消えてよい。
# state はその env のアカウントと一緒に捨てる。
root_env(d) := m[0][1] if {
	m := regex.find_all_string_submatch_n(`^env/([^/]+)(/identity)?$`, d, 1)
	count(m) == 1
}

dir_present(d) if {
	some f in head.files
	startswith(f.path, concat("", [d, "/"]))
}

deploy_decl_ok if {
	is_array(data.deploy_envs)
	count(data.deploy_envs) > 0
	every e in data.deploy_envs {
		is_string(e)
		regex.match(`^[a-z0-9][a-z0-9-]*$`, e)
	}
}

declared_envs := {e | some e in data.deploy_envs} if deploy_decl_ok

root_gone(d) if {
	root_env(d)
	not dir_present(d)
}

retired_root(d) if {
	deploy_decl_ok
	root_gone(d)
	not root_env(d) in declared_envs
}

deny contains msg if {
	not deploy_decl_ok
	msg := "MV003 [env の宣言が読めない] 退役を確かめる env の集合（data.deploy_envs。.github/settings/branches.json の deploy から作る）が無いか、空か、env の形でない要素を持ちます → make moved-check から起動する"
}

deny contains msg if {
	base_ok
	hcl.input_ok
	some [d, a] in gone
	not retired_root(d)
	not cov4(d, a)
	msg := sprintf("MV101 [移行手段が無い] %s の %s が消えましたが、それを from に名指す moved か removed が、%s にも、そのすべての呼び手（module.<呼び出し>. を前に足した address）にもありません（ADR-0202 決定6）", [d, a, d])
}
