# 内部の resource address の変更が、同じ変更で moved か removed を持つことの検査（ADR-0202 決定6 と検証方法）。
#
# input は検査する commit（HEAD）の木、data.moved_base は、その最初の親の木（scripts/moved-check が取り出してまとめる）。
# deny contains は行頭に置く。tf-local policy-result が行頭の deny contains を数える（README「検査」）。
package moved

import data.lib.hcl_input as hcl

# --- 入力の読み方 ---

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

# --- 宣言 ---
#
# 比べるのは usecases・modules・env の .tf の、resource と module の宣言（block の単位）。tests と reference の木は
# state を持たないので見ない。Terraform が構成として読まないファイル（configs.IsIgnoredFile）も見ない。

in_scope(path) if {
	hcl.is_tf(path)
	some top in ["usecases/", "modules/", "env/"]
	startswith(path, top)
	not contains(path, "/tests/")
	not contains(path, "/reference/")
	not ignored(base_name(path))
}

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

# --- moved と removed の from ---
#
# from は traversal の属性と添字の段で書く。添字は外して、宣言の単位にする。

from_address(e) := concat(".", array.concat([e.root], [s.name | some s in e.steps; s.kind == "attr"])) if {
	e.kind == "traversal"
	every s in e.steps {
		s.kind in {"attr", "index"}
	}
}

movers := {[hcl.dir(b.file), a] |
	some b in head.blocks
	in_scope(b.file)
	b.type in {"moved", "removed"}
	a := from_address(hcl.direct_attr(hcl.scope_of(b), "from"))
}

deny contains msg if {
	some b in head.blocks
	in_scope(b.file)
	b.type in {"moved", "removed"}
	not from_address(hcl.direct_attr(hcl.scope_of(b), "from"))
	msg := sprintf("MV102 [解けない from] %s:%d の %s の from を、属性と添字の traversal として読めません", [b.file, b.line, b.type])
}

# a を前に持つ address（a そのものか、a. で始まるもの）を from が覆う。module.m は module.m.<何か> も覆う。
covers(from, a) if from == a

covers(from, a) if startswith(a, concat("", [from, "."]))

covered_in(d, a) if {
	some [d2, f] in movers
	d2 == d
	covers(f, a)
}

# --- 呼び手 ---
#
# D の呼び手は、HEAD の木で D を source に解く module の呼び出し。HEAD に無ければ（呼び出しごと消した）、最初の親の木の
# 呼び出しを使う。Rego は再帰を持たないので、呼び手を4段まで辿る（env の root → usecase → internal → modules の3段に余裕）。

edges(doc) := {[c.dir, c.name, t] |
	some c in hcl.module_calls(doc)
	t := hcl.module_target(c.dir, c.source)
}

head_edges := edges(head)

base_edges := edges(base)

callers(d) := {[c, m] | some [c, m, t] in head_edges; t == d} if count({1 | some [_, _, t] in head_edges; t == d}) > 0

callers(d) := {[c, m] | some [c, m, t] in base_edges; t == d} if count({1 | some [_, _, t] in head_edges; t == d}) == 0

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

deny contains msg if {
	base_ok
	hcl.input_ok
	some [d, a] in gone
	not cov4(d, a)
	msg := sprintf("MV101 [移行手段が無い] %s の %s が消えましたが、それを from に名指す moved か removed が、%s にも、そのすべての呼び手（module.<呼び出し>. を前に足した address）にもありません（ADR-0202 決定6）", [d, a, d])
}
