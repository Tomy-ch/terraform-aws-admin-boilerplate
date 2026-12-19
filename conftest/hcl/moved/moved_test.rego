package moved

import data.lib.hcl_input as hcl

# 1つの txtar に、比較する木を base/ と head/ 以下に置く。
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
		with data.deploy_envs as ["dev"]
}

denies_counts(head_doc, base_bundle, parsed, blocks) := result if {
	result := deny with input as head_doc
		with data.moved_base as base_bundle
		with data.hcl_parsed_files as parsed
		with data.hcl_block_counts as blocks
		with data.deploy_envs as ["dev"]
}

denies_no_base(head_doc) := result if {
	result := deny with input as head_doc
		with data.hcl_parsed_files as parsed_of(head_doc)
		with data.hcl_block_counts as blocks_of(head_doc)
		with data.deploy_envs as ["dev"]
}

first_of(doc, type) := min({i | some i, b in doc.blocks; b.type == type})

denies(name) := denies_with(tree_of(fx(name), "head/"), bundle_of(tree_of(fx(name), "base/")))

with_id(msgs, id) := {m | some m in msgs; startswith(m, concat("", [id, " "]))}

ok := "MV101_allow_moved_in_module"

fixture_cases := {
	"MV002_deny_empty_base",
	"MV003_deny_env_decl_unreadable",
	"MV002_deny_root_missing",
	"MV101_allow_child_renamed_in_target",
	"MV101_allow_count_to_for_each",
	"MV101_allow_grandchild_renamed_in_target_parent",
	"MV101_allow_module_call_renamed_with_moved",
	"MV101_allow_module_dir_deleted_with_removed_call",
	"MV101_allow_module_moved_child_kept",
	"MV101_allow_module_moved_grandchild_kept",
	"MV101_allow_moved_in_caller",
	"MV101_allow_moved_in_every_caller",
	"MV101_allow_moved_in_module",
	"MV101_allow_multi_level_to_child_kept",
	"MV101_allow_reference_caller_ignored",
	"MV101_allow_removed",
	"MV101_allow_root_dir_deleted_env_retired",
	"MV101_allow_tests_and_reference_ignored",
	"MV101_allow_whole_resource_moved_with_for_each",
	"MV101_deny_ambiguous_call_target",
	"MV101_deny_indexed_moved_only",
	"MV101_deny_indexed_to_does_not_fall_back",
	"MV101_deny_module_call_renamed_without_moved",
	"MV101_deny_module_dir_named_tests",
	"MV101_deny_module_moved_child_dropped",
	"MV101_deny_module_moved_grandchild_dropped",
	"MV101_deny_moved_in_one_of_two_callers",
	"MV101_deny_moved_to_hidden_file",
	"MV101_deny_mover_only_in_excluded_file",
	"MV101_deny_multi_level_to_child_dropped",
	"MV101_deny_other_caller_source_switched",
	"MV101_deny_removed_missing",
	"MV101_deny_resource_renamed_without_moved",
	"MV101_deny_identity_root_deleted_env_declared",
	"MV101_deny_root_dir_deleted_env_declared",
	"MV101_deny_root_dir_with_tests_left",
	"MV101_deny_wrong_from_in_target_parent",
	"MV102_deny_unresolvable_from",
}

test_fixture_cases_exist if {
	every name in fixture_cases {
		count(fx(name).files) > 0
	}
	{k | some k, _ in data.fixtures; not startswith(k, "lib_")} == fixture_cases
}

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

test_MV101_allow_whole_resource_moved_with_for_each if {
	count(denies("MV101_allow_whole_resource_moved_with_for_each")) == 0
}

test_MV101_allow_module_moved_child_kept if {
	count(denies("MV101_allow_module_moved_child_kept")) == 0
}

test_MV101_allow_reference_caller_ignored if {
	count(denies("MV101_allow_reference_caller_ignored")) == 0
}

test_MV101_allow_module_moved_grandchild_kept if {
	count(denies("MV101_allow_module_moved_grandchild_kept")) == 0
}

test_MV101_allow_multi_level_to_child_kept if {
	count(denies("MV101_allow_multi_level_to_child_kept")) == 0
}

test_MV101_allow_child_renamed_in_target if {
	count(denies("MV101_allow_child_renamed_in_target")) == 0
}

test_MV101_deny_module_moved_grandchild_dropped if {
	msgs := with_id(denies("MV101_deny_module_moved_grandchild_dropped"), "MV101")
	count(msgs) == 1
	some m in msgs
	contains(m, "usecases/u/internal/i の aws_sqs_queue.a が消えました")
}

test_MV101_deny_multi_level_to_child_dropped if {
	msgs := with_id(denies("MV101_deny_multi_level_to_child_dropped"), "MV101")
	count(msgs) == 1
	some m in msgs
	contains(m, "usecases/u の aws_sqs_queue.a が消えました")
}

test_MV101_allow_grandchild_renamed_in_target_parent if {
	count(denies("MV101_allow_grandchild_renamed_in_target_parent")) == 0
}

test_MV101_deny_indexed_to_does_not_fall_back if {
	msgs := with_id(denies("MV101_deny_indexed_to_does_not_fall_back"), "MV101")
	count(msgs) == 1
	some m in msgs
	contains(m, "usecases/u の aws_sqs_queue.a が消えました")
}

test_MV101_deny_ambiguous_call_target if {
	msgs := with_id(denies("MV101_deny_ambiguous_call_target"), "MV101")
	count(msgs) == 1
	some m in msgs
	contains(m, "usecases/u/internal/i の aws_sqs_queue.a が消えました")
}

test_MV101_deny_wrong_from_in_target_parent if {
	msgs := with_id(denies("MV101_deny_wrong_from_in_target_parent"), "MV101")
	count(msgs) == 1
	some m in msgs
	contains(m, "usecases/u/internal/i の aws_sqs_queue.a が消えました")
}

test_MV101_deny_mover_only_in_excluded_file if {
	msgs := denies("MV101_deny_mover_only_in_excluded_file")
	count(msgs) == 1
	some m in msgs
	contains(m, "MV101 [移行手段が無い] usecases/u の aws_sqs_queue.a が消えました")
}

test_MV101_deny_indexed_moved_only if {
	msgs := with_id(denies("MV101_deny_indexed_moved_only"), "MV101")
	count(msgs) == 1
	some m in msgs
	contains(m, "usecases/u の aws_sqs_queue.a が消えました")
}

test_MV101_deny_module_moved_child_dropped if {
	msgs := with_id(denies("MV101_deny_module_moved_child_dropped"), "MV101")
	count(msgs) == 1
	some m in msgs
	contains(m, "usecases/u の aws_sqs_queue.a が消えました")
}

test_MV101_deny_other_caller_source_switched if {
	msgs := with_id(denies("MV101_deny_other_caller_source_switched"), "MV101")
	count(msgs) == 1
	some m in msgs
	contains(m, "usecases/u の aws_sqs_queue.a が消えました")
}

test_MV101_deny_module_dir_named_tests if {
	msgs := with_id(denies("MV101_deny_module_dir_named_tests"), "MV101")
	count(msgs) == 1
	some m in msgs
	contains(m, "usecases/u/internal/tests の aws_sqs_queue.a が消えました")
}

test_MV101_allow_module_dir_deleted_with_removed_call if {
	count(denies("MV101_allow_module_dir_deleted_with_removed_call")) == 0
}

# 宣言が同じまま instance の key だけが変わる場合は対象外。
test_MV101_allow_count_to_for_each if {
	count(denies("MV101_allow_count_to_for_each")) == 0
}

test_MV101_allow_tests_and_reference_ignored if {
	count(denies("MV101_allow_tests_and_reference_ignored")) == 0
}

test_MV101_deny_resource_renamed_without_moved if {
	denies("MV101_deny_resource_renamed_without_moved") == {"MV101 [移行手段が無い] usecases/u の aws_sqs_queue.a が消えましたが、それを from に名指す moved か removed が、usecases/u にも、そのすべての呼び手（module.<呼び出し>. を前に足した address）にもありません（ADR-0202 決定6）"}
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

test_MV102_allow_traversal_from if {
	count(with_id(denies(ok), "MV102")) == 0
}

test_MV102_deny_unresolvable_from if {
	msgs := with_id(denies("MV102_deny_unresolvable_from"), "MV102")
	count(msgs) == 1
	some m in msgs
	contains(m, "usecases/u/main.tf:2 の moved の from を、属性と添字の traversal として読めません")
}

test_MV002_allow_base_has_declarations if {
	count(with_id(denies(ok), "MV002")) == 0
}

test_MV002_deny_root_missing if {
	msgs := with_id(denies("MV002_deny_root_missing"), "MV002")
	msgs == {
		"MV002 [比べる範囲の欠け] 最初の親の木 に modules/ の .tf がありません。走査の root が欠けています",
		"MV002 [比べる範囲の欠け] HEAD の木 に modules/ の .tf がありません。走査の root が欠けています",
	}
}

test_MV002_deny_empty_base if {
	with_id(denies("MV002_deny_empty_base"), "MV002") == {"MV002 [比べる宣言が0件] 最初の親の木の usecases・modules・env に resource と module の宣言がありません。取り出しの範囲が空です"}
}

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

test_MV005_allow_head_input if {
	count(with_id(denies(ok), "MV005")) == 0
}

test_MV001_deny_undefined_base if {
	head := tree_of(fx(ok), "head/")
	denies_no_base(head) == {"MV001 [比べる木の形] 最初の親の木: data.moved_base がオブジェクトではありません → make moved-check から起動する"}
}

test_MV001_deny_base_block_count_mismatch if {
	head := tree_of(fx(ok), "head/")
	base := tree_of(fx(ok), "base/")
	b := bundle_of(base)
	some p, n in b.hcl_block_counts
	broken := object.union(b, {"hcl_block_counts": object.union(b.hcl_block_counts, {p: n + 1})})
	msgs := with_id(denies_with(head, broken), "MV001")
	count(msgs) == 1
	some m in msgs
	contains(m, "トップレベルの block を")
}

test_MV001_deny_base_module_label_count if {
	head := tree_of(fx(ok), "head/")
	base := tree_of(fx(ok), "base/")
	i := first_of(base, "module")
	broken := json.patch(base, [{"op": "replace", "path": sprintf("/blocks/%d/labels", [i]), "value": []}])
	msgs := with_id(denies_with(head, bundle_of(broken)), "MV001")
	msgs == {sprintf("MV001 [比べる木の形] 最初の親の木: %s:%d の module の label の数が違います → make moved-check から起動する", [base.blocks[i].file, base.blocks[i].line])}
}

test_MV005_deny_head_module_label_count if {
	head := tree_of(fx(ok), "head/")
	base := tree_of(fx(ok), "base/")
	i := first_of(head, "module")
	broken := json.patch(head, [{"op": "replace", "path": sprintf("/blocks/%d/labels", [i]), "value": []}])
	msgs := with_id(denies_with(broken, bundle_of(base)), "MV005")
	msgs == {sprintf("MV005 [入力の形] HEAD の木: %s:%d の module の label の数が違います → make moved-check から起動する", [head.blocks[i].file, head.blocks[i].line])}
}

test_MV005_deny_head_tally_missing_malformed_or_mismatched if {
	head := tree_of(fx(ok), "head/")
	base := bundle_of(tree_of(fx(ok), "base/"))
	parsed := parsed_of(head)
	blocks := blocks_of(head)
	some p, n in blocks
	every c in [
		[null, blocks, "hcl_parsed_files"],
		[parsed, "x", "hcl_block_counts"],
		[parsed, object.union(blocks, {p: n + 1}), "トップレベルの block を"],
		[array.concat(parsed, ["usecases/zz/main.tf"]), blocks, "を構文として読んでいません"],
	] {
		msgs := with_id(denies_counts(head, base, c[0], c[1]), "MV005")
		some m in msgs
		contains(m, c[2])
		count(with_id(denies_counts(head, base, c[0], c[1]), "MV101")) == 0
	}
}

test_MV001_deny_base_label_count if {
	head := tree_of(fx(ok), "head/")
	base := tree_of(fx(ok), "base/")
	i := first_of(base, "resource")
	broken := json.patch(base, [{"op": "replace", "path": sprintf("/blocks/%d/labels", [i]), "value": []}])
	msgs := with_id(denies_with(head, bundle_of(broken)), "MV001")
	count(msgs) == 1
	some m in msgs
	contains(m, "label の数が違います")
}

test_MV005_deny_head_label_count if {
	head := tree_of(fx(ok), "head/")
	base := tree_of(fx(ok), "base/")
	i := first_of(head, "resource")
	broken := json.patch(head, [{"op": "replace", "path": sprintf("/blocks/%d/labels", [i]), "value": []}])
	msgs := with_id(denies_with(broken, bundle_of(base)), "MV005")
	count(msgs) == 1
	some m in msgs
	contains(m, "label の数が違います")
}

test_MV005_deny_head_malformed if {
	base := bundle_of(tree_of(fx(ok), "base/"))
	msgs := denies_with({"files": "x"}, base)
	count(with_id(msgs, "MV005")) > 0
	count(with_id(msgs, "MV101")) == 0
}

test_module_names_reads_only_module_segments if {
	module_names("") == []
	module_names("module.a") == ["a"]
	module_names("module.a.module.b") == ["a", "b"]
	not module_names("aws_x.a")
	not module_names("module.a.aws_x")
}

test_plain_rejects_index_and_splat if {
	plain({"kind": "traversal", "root": "aws_x", "steps": [{"kind": "attr", "name": "a"}]}) == "aws_x.a"
	not plain({"kind": "traversal", "root": "aws_x", "steps": [{"kind": "attr", "name": "a"}, {"kind": "index", "index": "k"}]})
	resolvable({"kind": "traversal", "root": "aws_x", "steps": [{"kind": "attr", "name": "a"}, {"kind": "index", "index": "k"}]})
	not resolvable({"kind": "traversal", "root": "aws_x", "steps": [{"kind": "splat"}]})
	not resolvable({"kind": "literal", "value": "aws_x.a"})
}

test_below_is_a_strict_prefix_by_segment if {
	below("module.u", "module.u.aws_x.a")
	not below("module.u", "module.uu.aws_x.a")
	not below("module.u.aws_x.a", "module.u")
	not below("aws_x.a", "aws_x.a")
	covers("aws_x.a", "aws_x.a")
}

test_outside_state_only_directly_under_module if {
	outside_state("usecases/u/tests/a.tf")
	outside_state("usecases/u/reference/a.tf")
	outside_state("usecases/u/internal/i/tests/a.tf")
	outside_state("env/dev/tests/a.tf")
	outside_state("env/dev/identity/tests/a.tf")
	not outside_state("usecases/u/internal/tests/a.tf")
	not outside_state("usecases/u/a.tf")
}

test_hcl_lib_is_tf_used if {
	hcl.is_tf("a.tf")
}

# 退役した env の root。宣言から env が消えていれば、root のディレクトリごとの削除を移行手段なしに通す。
denies_envs(name, envs) := result if {
	result := deny with input as tree_of(fx(name), "head/")
		with data.moved_base as bundle_of(tree_of(fx(name), "base/"))
		with data.hcl_parsed_files as parsed_of(tree_of(fx(name), "head/"))
		with data.hcl_block_counts as blocks_of(tree_of(fx(name), "head/"))
		with data.deploy_envs as envs
}

denies_without_envs(name) := result if {
	result := deny with input as tree_of(fx(name), "head/")
		with data.moved_base as bundle_of(tree_of(fx(name), "base/"))
		with data.hcl_parsed_files as parsed_of(tree_of(fx(name), "head/"))
		with data.hcl_block_counts as blocks_of(tree_of(fx(name), "head/"))
}

test_MV101_allow_root_dir_deleted_env_retired if {
	count(denies_envs("MV101_allow_root_dir_deleted_env_retired", ["dev"])) == 0
}

# ディレクトリを消しただけで、宣言に env が残っていれば落とす。
test_MV101_deny_root_dir_deleted_env_declared if {
	msgs := with_id(denies_envs("MV101_deny_root_dir_deleted_env_declared", ["dev", "old"]), "MV101")
	count(msgs) == 2
	some m in msgs
	contains(m, "env/old の module.u")
	some n in msgs
	contains(n, "env/old/identity の aws_sqs_queue.id")
}

# 宣言に env が残ったまま identity root だけを消せば落とす。
test_MV101_deny_identity_root_deleted_env_declared if {
	msgs := with_id(denies_envs("MV101_deny_identity_root_deleted_env_declared", ["dev", "old"]), "MV101")
	count(msgs) == 1
	some m in msgs
	contains(m, "env/old/identity の aws_sqs_queue.id")
}

# root の下に tests のファイルが残れば、ディレクトリごと消えたと認めない。
test_MV101_deny_root_dir_with_tests_left if {
	msgs := with_id(denies_envs("MV101_deny_root_dir_with_tests_left", ["dev"]), "MV101")
	count(msgs) == 1
	some m in msgs
	contains(m, "env/old の module.u")
}

# env の集合が無いか、空か、env の形でない要素を持てば、退役と認めず、消えた root が無くても MV003 で落とす。
test_MV003_deny_env_decl_unreadable if {
	msgs := denies_without_envs("MV003_deny_env_decl_unreadable")
	count(with_id(msgs, "MV003")) == 1
	count(with_id(msgs, "MV101")) == 2
}

test_MV003_deny_env_decl_empty if {
	msgs := denies_envs("MV003_deny_env_decl_unreadable", [])
	count(with_id(msgs, "MV003")) == 1
	count(with_id(msgs, "MV101")) == 2
}

test_MV003_deny_env_decl_malformed if {
	every envs in [["dev", "old "], ["dev", ""], ["dev", 1], "dev"] {
		count(with_id(denies_envs("MV003_deny_env_decl_unreadable", envs), "MV003")) == 1
	}
}

test_MV003_deny_env_decl_empty_without_retired_root if {
	count(with_id(denies_envs(ok, []), "MV003")) == 1
}

# lib/branchdecl が受ける env の名前（ハイフンの続きと末尾を含む）は、そのまま集合として受ける。
test_MV003_allow_env_decl_branchdecl_names if {
	count(with_id(denies_envs("MV003_deny_env_decl_unreadable", ["dev", "qa--blue", "qa-"]), "MV003")) == 0
}

# 宣言から外した env なら、workload root が残っていても identity root だけを退役できる。
test_MV101_allow_identity_root_deleted_env_retired if {
	count(denies_envs("MV101_deny_identity_root_deleted_env_declared", ["dev"])) == 0
}

test_MV003_allow_env_decl_readable if {
	count(with_id(denies_envs("MV003_deny_env_decl_unreadable", ["dev", "old"]), "MV003")) == 0
}
