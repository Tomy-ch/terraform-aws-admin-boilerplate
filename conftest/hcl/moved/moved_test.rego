package moved

import data.lib.hcl_input as hcl

# fixture は1つの txtar に、比べる2つの木を base/ と head/ の接頭辞で置く。split が接頭辞で分けて外す。
fx(name) := data.fixtures[name]

strip(p, prefix) := substring(p, count(prefix), -1)

tree_of(doc, prefix) := {
	"files": [object.union(f, {"path": strip(f.path, prefix)}) | some f in doc.files; startswith(f.path, prefix)],
	"blocks": [object.union(b, {"file": strip(b.file, prefix)}) | some b in doc.blocks; startswith(b.file, prefix)],
}

parsed_of(doc) := [f.path | some f in doc.files; f.parsed]

blocks_of(doc) := {p: count([b | some b in doc.blocks; b.file == p]) | some p in parsed_of(doc)}

bundle_of(doc) := {"doc": doc, "hcl_parsed_files": parsed_of(doc), "hcl_block_counts": blocks_of(doc)}

denies_with(head_doc, base_bundle) := result if {
	result := deny with input as head_doc
		with data.moved_base as base_bundle
		with data.hcl_parsed_files as parsed_of(head_doc)
		with data.hcl_block_counts as blocks_of(head_doc)
}

denies(name) := denies_with(tree_of(fx(name), "head/"), bundle_of(tree_of(fx(name), "base/")))

with_id(msgs, id) := {m | some m in msgs; startswith(m, concat("", [id, " "]))}

ok := "MV101_allow_moved_in_module"

# fixture_cases は fixtures の txtar のケース名すべて。欠けるか空なら、それを使うテストが空振りしないよう、ここで落とす。
fixture_cases := {
	"MV101_allow_moved_in_module",
	"MV101_deny_resource_renamed_without_moved",
	"MV101_allow_moved_in_caller",
	"MV101_deny_moved_in_one_of_two_callers",
	"MV101_allow_moved_in_every_caller",
	"MV101_deny_module_call_renamed_without_moved",
	"MV101_allow_module_call_renamed_with_moved",
	"MV101_allow_removed",
	"MV101_deny_removed_missing",
	"MV101_allow_moved_with_index",
	"MV101_allow_module_dir_deleted_with_removed_call",
	"MV101_allow_count_to_for_each",
	"MV101_allow_tests_and_reference_ignored",
	"MV101_deny_moved_to_hidden_file",
	"MV102_deny_unresolvable_from",
	"MV002_deny_empty_base",
}

test_fixture_cases_exist if {
	every name in fixture_cases {
		count(fx(name).files) > 0
	}
	{k | some k, _ in data.fixtures; not startswith(k, "lib_")} == fixture_cases
}

# --- MV101 ---

test_MV101_allow_moved_in_module if {
	count(denies("MV101_allow_moved_in_module")) == 0
}

test_MV101_allow_moved_in_caller if {
	count(denies("MV101_allow_moved_in_caller")) == 0
}

test_MV101_allow_moved_in_every_caller if {
	count(denies("MV101_allow_moved_in_every_caller")) == 0
}

test_MV101_allow_module_call_renamed_with_moved if {
	count(denies("MV101_allow_module_call_renamed_with_moved")) == 0
}

test_MV101_allow_removed if {
	count(denies("MV101_allow_removed")) == 0
}

test_MV101_allow_moved_with_index if {
	count(denies("MV101_allow_moved_with_index")) == 0
}

test_MV101_allow_module_dir_deleted_with_removed_call if {
	count(denies("MV101_allow_module_dir_deleted_with_removed_call")) == 0
}

# 見ないもの: 宣言が同じで instance の key だけが変わる（count から for_each）。
test_MV101_allow_count_to_for_each if {
	count(denies("MV101_allow_count_to_for_each")) == 0
}

test_MV101_allow_tests_and_reference_ignored if {
	count(denies("MV101_allow_tests_and_reference_ignored")) == 0
}

test_MV101_deny_resource_renamed_without_moved if {
	with_id(denies("MV101_deny_resource_renamed_without_moved"), "MV101") == {"MV101 [移行手段が無い] usecases/u の aws_sqs_queue.a が消えましたが、それを from に名指す moved か removed が、usecases/u にも、そのすべての呼び手（module.<呼び出し>. を前に足した address）にもありません（ADR-0202 決定6）"}
}

test_MV101_deny_moved_in_one_of_two_callers if {
	msgs := with_id(denies("MV101_deny_moved_in_one_of_two_callers"), "MV101")
	count(msgs) == 1
	some m in msgs
	contains(m, "usecases/u の aws_sqs_queue.a が消えました")
}

test_MV101_deny_module_call_renamed_without_moved if {
	msgs := with_id(denies("MV101_deny_module_call_renamed_without_moved"), "MV101")
	count(msgs) == 1
	some m in msgs
	contains(m, "env/dev の module.u が消えました")
}

test_MV101_deny_removed_missing if {
	msgs := with_id(denies("MV101_deny_removed_missing"), "MV101")
	count(msgs) == 1
	some m in msgs
	contains(m, "usecases/u の aws_sqs_queue.a が消えました")
}

test_MV101_deny_moved_to_hidden_file if {
	msgs := with_id(denies("MV101_deny_moved_to_hidden_file"), "MV101")
	count(msgs) == 1
	some m in msgs
	contains(m, "usecases/u の aws_sqs_queue.a が消えました")
}

# --- MV102 ---

test_MV102_allow_traversal_from if {
	count(with_id(denies(ok), "MV102")) == 0
}

test_MV102_deny_unresolvable_from if {
	msgs := with_id(denies("MV102_deny_unresolvable_from"), "MV102")
	count(msgs) == 1
	some m in msgs
	contains(m, "usecases/u/main.tf:2 の moved の from を、属性と添字の traversal として読めません")
}

# --- MV002 ---

test_MV002_allow_base_has_declarations if {
	count(with_id(denies(ok), "MV002")) == 0
}

test_MV002_deny_empty_base if {
	with_id(denies("MV002_deny_empty_base"), "MV002") == {"MV002 [比べる宣言が0件] 最初の親の木の usecases・modules・env に resource と module の宣言がありません。取り出しの範囲が空です"}
}

# --- MV001 ---

test_MV001_allow_bundled_base if {
	count(with_id(denies(ok), "MV001")) == 0
}

test_MV001_deny_base_missing_or_malformed if {
	head := tree_of(fx(ok), "head/")
	base := tree_of(fx(ok), "base/")
	every b in [
		null,
		[],
		{"doc": base},
		{"doc": "x", "hcl_parsed_files": [], "hcl_block_counts": {}},
		object.union(bundle_of(base), {"hcl_parsed_files": []}),
	] {
		count(with_id(denies_with(head, b), "MV001")) > 0
		count(with_id(denies_with(head, b), "MV101")) == 0
	}
}

# --- MV005 ---

test_MV005_allow_head_input if {
	count(with_id(denies(ok), "MV005")) == 0
}

test_MV005_deny_head_malformed if {
	base := bundle_of(tree_of(fx(ok), "base/"))
	msgs := denies_with({"files": "x"}, base)
	count(with_id(msgs, "MV005")) > 0
	count(with_id(msgs, "MV101")) == 0
}

# --- from_address ---

test_from_address_drops_index_and_rejects_splat if {
	from_address({"kind": "traversal", "root": "aws_x", "steps": [{"kind": "attr", "name": "a"}, {"kind": "index", "index": "k"}]}) == "aws_x.a"
	not from_address({"kind": "traversal", "root": "aws_x", "steps": [{"kind": "splat"}]})
	not from_address({"kind": "literal", "value": "aws_x.a"})
}

test_covers_prefix_but_not_partial_name if {
	covers("module.u", "module.u.aws_x.a")
	covers("aws_x.a", "aws_x.a")
	not covers("module.u", "module.uu.aws_x.a")
	not covers("module.u.aws_x.a", "module.u")
}

test_hcl_lib_is_tf_used if {
	hcl.is_tf("a.tf")
}
