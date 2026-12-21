# plan.state_backend_bucket を、env の identity root の mock の plan に掛ける（state-backend/ADR-0102）。env の入力には
# reference の package が掛からないので、判定はそちらに置いたまま呼び、root ごとに state Bucket が在ることをここで見る。
package plan.env_state_backend_bucket

import data.plan.lib
import data.plan.state_backend_bucket as sbb

namespace := "plan.env_state_backend_bucket"

# env_mock_roots はすべての root に同じ package を並べる（入力を結合して掛けるため）。state Bucket を求めるのは identity root だけである。
roots := {r |
	some r, e in object.get(data.policy_plan, "env_mock_roots", {})
	namespace in object.get(e, "namespaces", [])
	regex.match(`(^|/)identity/*$`, object.get(e, "dir", ""))
}

deny contains msg if {
	count(roots) == 0
	msg := sprintf("[PLAN-ESBB-00] 宣言 env_mock_roots に %s を掛ける identity root（dir が /identity で終わる）がありません", [namespace])
}

deny contains msg if {
	some r in roots
	files := [f | some f in input; lib.root_name(f.path) == r]
	count(files) != 1
	msg := sprintf("[PLAN-ESBB-00] 入力に root %s の plan が %d 件です（ちょうど1件を求めます）", [r, count(files)])
}

deny contains msg if {
	some r in roots
	some f in input
	lib.root_name(f.path) == r
	not has_bucket(f)
	msg := sprintf("[PLAN-ESBB-00] root %s の plan に state Bucket %v が在りません", [r, object.get(object.get(data.policy_plan, "state_backend", {}), "bucket", null)])
}

has_bucket(f) if {
	some rc in f.contents.resource_changes
	lib.strip_index(rc.address) == data.policy_plan.state_backend.bucket
}

deny contains sprintf("[PLAN-ESBB-01] %s", [m]) if some m in sbb.deny
