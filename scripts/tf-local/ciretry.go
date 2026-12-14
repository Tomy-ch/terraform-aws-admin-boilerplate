package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"terraform-aws-boilerplate/scripts/lib/cientry"
	"terraform-aws-boilerplate/scripts/lib/gitenv"
	"terraform-aws-boilerplate/scripts/lib/publicdiag"
	"terraform-aws-boilerplate/scripts/lib/toolrun"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// identity root の apply のやり直し（ADR-0601 決定17）。apply を行う role 自身の inline policy の更新の直後に、その更新で
// 許した付与だけを identity-based policy の Allow が無いことで拒まれたとき、待ってから同じ commit で plan からやり直す。
// IAM の変更は結果整合で、反映までの時間の上限は公表されていない。段は ADR-0702 決定24 に従って分ける —— ci-retry-arm
// （判定と待ち。道具を起動しない）、ci-retry-head（git）、`-retry` を付けた ci-plan・ci-policy・ci-bootstrap-close・
// ci-apply。ci-retry-arm は待ち終えた印（retryWaited）を、ci-retry-head は先頭を照らし終えた印（retryArmed）を残し、
// `-retry` の段は retryArmed があるときだけ動く。2回目の apply は1回に限り、2回目の plan の変更が
// 初回に拒まれた付与の残りに限られることを ci-apply が確かめてから行う。

const (
	// retryWait は、初回の apply の終わりから2回目の plan までの待ち。#1662 の記録（拒否の約6分半後に別の run で付与が
	// 通った）を分に切り上げた運用の値で、反映を保証しない。
	retryWait = 7 * time.Minute
	// retrySetupAllowance は、job の始まりから ci-prepare までに見込む時間。prepare の時刻から job の残りを見積もる。
	// job の始まりの時刻は job の中から読めないので、runner の準備・checkout・道具の準備・資格情報の取得に見込む上限で
	// 引く。超えたときは job の timeout が先に来うる（保証しないこと）。
	retrySetupAllowance = 8 * time.Minute
	// retryFinishReserve は、2回目の apply の後に、state の書き戻しと lock の解放、全文の upload と finish に残す時間。
	retryFinishReserve = 3 * time.Minute
	// retryMinimum は、待った後の plan・Policy・apply に最低限要る時間。足りなければやり直さない。
	retryMinimum = 5 * time.Minute
	// retryStepMinimum は、2回目の Policy・立ち上げを閉じる順序・apply を始めるのに残っているべき時間。
	retryStepMinimum = 2 * time.Minute

	retrySkipped = "skipped"
	retryWaited  = "waited"
	retryArmed   = "armed"
	retryRefused = "refused"
	retryFailed  = "failed"
	retryDone    = "retried"

	inlinePolicyType   = "aws_iam_role_policy"
	inlinePolicyName   = "apply_identity"
	attachmentType     = "aws_iam_role_policy_attachment"
	managedPolicyType  = "aws_iam_policy"
	attachAction       = "iam:AttachRolePolicy"
	policyARNKey       = "iam:PolicyARN"
	retryRecordPrefix  = "やり直し: "
	retryDenyService   = "IAM"
	retryDenyOperation = "AttachRolePolicy"
	retryDenyCode      = "AccessDenied"
	retryDenyReason    = "implicit:identity-based"

	// stepRetryHead と stepRetryRemote は、ci-retry-head が起動する git。どちらも引数を固定し、stderr は全文にだけ書く。
	stepRetryHead   = "git-rev-parse-head-retry"
	stepRetryRemote = "git-ls-remote-heads-origin"
)

var errRetryRefused = xerrors.New("❌ やり直しの条件を確かめられないので apply しません（理由は上の行）")

// retryTarget は、初回の apply で拒まれた付与1つです。PolicyARN は初回の plan で決まっていた値で、決まっていなければ
// 空にし、PolicyRef（同じ instance が参照した管理 policy の instance の address）から2回目の plan の state で引く。
type retryTarget struct {
	Address   string `json:"address"`
	Role      string `json:"role"`
	PolicyARN string `json:"policy_arn"`
	PolicyRef string `json:"policy_ref"`
}

// retryChange は、`terraform show -json` の resource_changes と resource_drift のうち、やり直しの判定が読む欄です。
type retryChange struct {
	Address         string `json:"address"`
	PreviousAddress string `json:"previous_address"`
	Mode            string `json:"mode"`
	Type            string `json:"type"`
	Change          struct {
		Actions      []string        `json:"actions"`
		Before       map[string]any  `json:"before"`
		After        map[string]any  `json:"after"`
		AfterUnknown map[string]any  `json:"after_unknown"`
		Importing    json.RawMessage `json:"importing"`
	} `json:"change"`
}

type retryStateResource struct {
	Address string         `json:"address"`
	Mode    string         `json:"mode"`
	Type    string         `json:"type"`
	Values  map[string]any `json:"values"`
}

type retryStateModule struct {
	Resources    []retryStateResource `json:"resources"`
	ChildModules []retryStateModule   `json:"child_modules"`
}

type retryConfigModule struct {
	Resources []struct {
		Address string `json:"address"`
		// Expressions は、引数ごとの式です。入れ子の block は nesting mode により配列にも object にもなるので、形を決めずに
		// 持ち、読む引数（policy_arn）だけを retryPolicyRef で解く。
		Expressions map[string]json.RawMessage `json:"expressions"`
	} `json:"resources"`
	ModuleCalls map[string]struct {
		Module retryConfigModule `json:"module"`
	} `json:"module_calls"`
}

// retryPlan は、やり直しの判定が読む plan の JSON です。
type retryPlan struct {
	ResourceChanges []retryChange `json:"resource_changes"`
	ResourceDrift   []retryChange `json:"resource_drift"`
	// ActionInvocations は、plan が起動を予定した provider の action。やり直しでは1つも許さない。
	ActionInvocations []json.RawMessage `json:"action_invocations"`
	OutputChanges     map[string]struct {
		Actions []string `json:"actions"`
	} `json:"output_changes"`
	PriorState *struct {
		Values struct {
			RootModule retryStateModule `json:"root_module"`
		} `json:"values"`
	} `json:"prior_state"`
	Configuration struct {
		RootModule retryConfigModule `json:"root_module"`
	} `json:"configuration"`
}

// applyEvents は、apply の `-json` の stream のうち、やり直しの判定が読む事実です。Index は stream の行の順。
type applyEvents struct {
	// Started と Completed は、apply_start と apply_complete の address と、その最初の行の順。
	Started   map[string]int
	Completed map[string]int
	// CompletedID は、action が create の apply_complete の address と、hook の id_value（aws_iam_policy では ARN）。置換
	// （delete と create）では create の側だけを持つ。同じ address の create が2つあれば空にする。
	CompletedID map[string]string
	// Errored は、apply_errored の address と行の順。
	Errored []indexedAddress
	// Denies は、error の診断の address と、文法に当たった欄と行の順。
	Denies []applyDeny
	// ErrorLines は、`"@level":"error"` の行を JSON を読む経路と独立に数えた数。Unparsed は読めない行の数。
	ErrorLines int
	Unparsed   int
}

type indexedAddress struct {
	Address string
	Index   int
}

type applyDeny struct {
	Address string
	Fields  map[string]string
	Index   int
}

type applyHookLine struct {
	Type       string            `json:"type"`
	Diagnostic *streamDiagnostic `json:"diagnostic"`
	Hook       *struct {
		Resource struct {
			Addr string `json:"addr"`
		} `json:"resource"`
		Action  string `json:"action"`
		IDValue string `json:"id_value"`
	} `json:"hook"`
}

// ciRetryArmStep は ci-retry-arm です。道具を起動しない。初回の apply の失敗がやり直しの条件に当たれば、初回の plan の
// JSON を残し、初回の apply の終わりから retryWait まで待って、待ち終えた印（retryWaited）を残す。当たらなければ
// 理由を記録に残して何もしない。
func ciRetryArmStep(args []string, d deps, stdout io.Writer) (string, error) {
	statePath, err := ciStepArgs("ci-retry-arm", args, d, nil)
	if err != nil {
		return "", err
	}
	s, err := loadCIState(statePath)
	if err != nil {
		return "", err
	}
	_, root, ok := cientry.SplitEnvRoot(s.Root)
	if s.Mode != ciModeApply || !ok || root != cientry.RootIdentity || s.Stage != stageApply || s.Retry != "" {
		return "やり直しの対象ではありません", nil
	}
	first, err := readInRoot(s.JSON)
	if err != nil {
		return "", xerrors.Wrap(errPlanJSON, "初回の plan を読めません")
	}
	out, err := readInRoot(s.Out)
	if err != nil || s.ApplyFrom < 0 || s.ApplyFrom > len(out) {
		return "", xerrors.Wrap(errCIState, "全文")
	}
	targets, reason := retryEligible(s, first, out[s.ApplyFrom:])
	if reason == "" {
		reason = retryBudget(s, d.now())
	}
	if reason != "" {
		s.Retry = retrySkipped
		s.Diag = append(s.Diag, retryRecordPrefix+"対象外（"+reason+"）")

		return "やり直しの対象外です（" + reason + "）", s.save(statePath)
	}
	if err := writeInRoot(s.firstJSON(), first); err != nil {
		return "", xerrors.Wrap(errCIState, "初回の plan を残せません")
	}
	s.RetryTargets = targets
	s.Diag = append(s.Diag, fmt.Sprintf("%s初回の apply で拒まれた付与 %d 件を、待ってから同じ commit で plan し直します", retryRecordPrefix, len(targets)))
	if _, err := fmt.Fprintf(stdout, "初回の apply で拒まれた付与 %d 件があります。初回の apply の終わりから %s 待ってから plan し直します\n", len(targets), retryWait); err != nil {
		return "", err
	}
	if wait := time.Unix(s.ApplyEnded, 0).Add(retryWait).Sub(d.now()); wait > 0 {
		d.sleep(wait)
	}
	s.Retry = retryWaited
	s.Stage = ""
	s.Done = []string{stagePrepare, stageInit}

	return "✅ 待ちが終わりました。plan からやり直します", s.save(statePath)
}

// ciRetryHeadStep は ci-retry-head です。git だけを起動し、待った後も起動した commit がブランチの先頭であることを確かめる。
// やり直しの印が無ければ何もしない。
func ciRetryHeadStep(args []string, d deps) (string, error) {
	statePath, err := ciStepArgs("ci-retry-head", args, d, nil)
	if err != nil {
		return "", err
	}
	s, err := loadCIState(statePath)
	if err != nil {
		return "", err
	}
	if s.Retry != retryWaited {
		return "やり直しの対象ではありません", nil
	}
	if reason := retryHeadCurrent(s, d); reason != "" {
		return "", s.refuseRetry(statePath, reason, nil)
	}
	// 照合を通ったことを残せたときだけ、`-retry` の段が開く。
	s.Retry = retryArmed

	return "✅ 起動した commit はブランチの先頭のままです", s.save(statePath)
}

// refuseRetry は、やり直しを apply の前で止めます。初回に適用された変更が実環境に残るので、失敗の種類は初回の apply の
// まま（stageApply）にし、判定に届いた失敗とする。state を書いて、errRetryRefused を返す。
func (s *ciState) refuseRetry(statePath, reason string, cause error) error {
	s.Retry = retryRefused
	s.Stage = stageApply
	s.Established = true
	s.Diag = append(s.Diag, retryRecordPrefix+"apply しません（"+reason+"）")
	err := xerrors.Wrapf(errRetryRefused, "%s", reason)
	if cause != nil {
		err = errors.Join(err, cause)
	}
	if serr := s.save(statePath); serr != nil {
		return errors.Join(err, serr)
	}

	return err
}

// retryApplyGate は、ci-apply -retry が apply の前に行う判定です。2回目の plan を初回に照らし、job の残りから apply の
// 打ち切りを決める。外れれば理由を返す。
func retryApplyGate(s ciState, now func() time.Time, limit time.Duration) (time.Duration, string) {
	first, err := readInRoot(s.firstJSON())
	if err != nil {
		return 0, "初回の plan を読めません"
	}
	second, err := readInRoot(s.JSON)
	if err != nil {
		return 0, "2回目の plan の JSON を読めません"
	}
	if reason := retryPlanCheck(first, second, s.RetryTargets); reason != "" {
		return 0, reason
	}
	if now == nil {
		return 0, "時計がありません"
	}
	left := retryDeadline(s).Sub(now())
	if left < retryStepMinimum {
		return 0, "job の残りの時間が足りません"
	}

	return min(limit, left), ""
}

// retryEligible は、初回の plan と apply の stream から、やり直しの条件を確かめます。当たれば拒まれた付与を、当たらなければ
// 理由（値を含まない固定の文）を返す。
func retryEligible(s ciState, first, stream []byte) ([]retryTarget, string) {
	if !s.Established || s.Applied {
		return nil, "初回の apply の失敗が判定に届いていません"
	}
	var plan retryPlan
	if err := json.Unmarshal(first, &plan); err != nil {
		return nil, "初回の plan を読めません"
	}
	ev := parseApplyEvents(stream)
	if ev.Unparsed > 0 || len(ev.Denies) == 0 || ev.ErrorLines != len(ev.Denies) {
		return nil, "初回の apply の error を全部は読めません"
	}
	inline, reason := retryInline(plan)
	if reason != "" {
		return nil, reason
	}
	if role, _ := inline.Change.After["role"].(string); role == "" || role != s.Profile {
		return nil, "更新した inline policy が apply を行う role のものではありません"
	}
	updated, ok := ev.Completed[inline.Address]
	if !ok {
		return nil, "自分の inline policy の更新が終わっていません"
	}
	errored := map[string]bool{}
	for _, e := range ev.Errored {
		errored[e.Address] = true
	}
	if len(errored) != len(ev.Errored) || len(ev.Errored) != len(ev.Denies) {
		return nil, "拒否と失敗した resource の数が合いません"
	}
	targets := make([]retryTarget, 0, len(ev.Denies))
	seen := map[string]bool{}
	for _, deny := range ev.Denies {
		if !retryDenyMatches(deny.Fields) {
			return nil, "付与の identity-based の拒否でない error があります"
		}
		started, ok := ev.Started[deny.Address]
		if deny.Address == "" || seen[deny.Address] || !errored[deny.Address] || !ok || started < updated || deny.Index < updated ||
			started > deny.Index || started > retryErroredIndex(ev, deny.Address) {
			return nil, "拒否の対象か順を確かめられません"
		}
		seen[deny.Address] = true
		target, reason := retryTargetOf(plan, deny.Address)
		if reason != "" {
			return nil, reason
		}
		if target.PolicyARN == "" {
			// 初回の plan で決まらない ARN は、初回の apply が記録した、参照先の管理 policy の作成の id（ARN）から取る。
			arn := ev.CompletedID[target.PolicyRef]
			if _, ok := ev.Completed[target.PolicyRef]; !ok || !strings.HasPrefix(arn, "arn:") {
				return nil, "付ける管理 policy の作成が終わっていません"
			}
			target.PolicyARN = arn
		}
		targets = append(targets, target)
	}
	for _, e := range ev.Errored {
		if e.Index < updated {
			return nil, "拒否の対象か順を確かめられません"
		}
	}
	if reason := retryAllowPrecheck(plan, inline, targets); reason != "" {
		return nil, reason
	}

	return targets, ""
}

// retryErroredIndex は、address の apply_errored の行の順を返します。無ければ -1。
func retryErroredIndex(ev applyEvents, address string) int {
	for _, e := range ev.Errored {
		if e.Address == address {
			return e.Index
		}
	}

	return -1
}

// retryAllowPrecheck は、待つ前に、拒まれた付与のすべてについて、初回の plan の inline policy の更新がその付与への
// Allow を足したものかを確かめます。更新後の文書が初回の plan で決まらなければ、初回の更新との対応を確かめられないので
// 対象外とする。
func retryAllowPrecheck(plan retryPlan, inline retryChange, targets []retryTarget) string {
	before, _ := inline.Change.Before["policy"].(string)
	after, ok := inline.Change.After["policy"].(string)
	if !ok {
		return "更新後の inline policy の文書が初回の plan で決まっていません"
	}
	if canonicalJSON(before) == canonicalJSON(after) {
		return "初回の plan が自分の inline policy の文書を変えていません"
	}
	state := map[string]retryStateResource{}
	if plan.PriorState != nil {
		collectState(plan.PriorState.Values.RootModule, state)
	}
	for _, t := range targets {
		roleARN, reason := retryRoleARN(state, t.Role)
		if reason != "" {
			return reason
		}
		if reason := retryAllowDiff(before, after, roleARN, t.PolicyARN); reason != "" {
			return reason
		}
	}

	return ""
}

// retryAllowDiff は、更新前の文書が付与を許さず、更新後の文書が許すことを確かめます。
func retryAllowDiff(before, after, roleARN, policyARN string) string {
	was, ok1 := policyAllowsAttach(before, roleARN, policyARN)
	now, ok2 := policyAllowsAttach(after, roleARN, policyARN)
	switch {
	case !ok1 || !ok2:
		return "inline policy の許可を評価できません"
	case was || !now:
		return "inline policy の更新がその付与への Allow を足したものではありません"
	default:
		return ""
	}
}

// canonicalJSON は、JSON の文書を、空白とキーの順によらない形にします。読めなければそのまま返す。
func canonicalJSON(doc string) string {
	var v any
	if err := json.Unmarshal([]byte(doc), &v); err != nil {
		return doc
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return doc
	}

	return string(raw)
}

// retryDenyMatches は、拒否の欄が、付与の identity-based policy の Allow の欠けであるかを返します。この診断は Allow が
// 本当に無い場合にも出るので、やり直しの対象にするだけで、反映の遅れと決めない。
func retryDenyMatches(fields map[string]string) bool {
	return fields["kind"] == "iam-deny" && fields["service"] == retryDenyService && fields["operation"] == retryDenyOperation &&
		fields["code"] == retryDenyCode && fields["action"] == attachAction && fields["reason"] == retryDenyReason
}

// retryInline は、初回の plan の、apply を行う role 自身の inline policy の変更を1つに決めます。
func retryInline(plan retryPlan) (retryChange, string) {
	var found []retryChange
	for _, rc := range plan.ResourceChanges {
		if rc.Mode == "managed" && rc.Type == inlinePolicyType && isInlineAddress(rc.Address) {
			found = append(found, rc)
		}
	}
	if len(found) != 1 {
		return retryChange{}, "自分の inline policy を1つに決められません"
	}
	switch strings.Join(found[0].Change.Actions, ",") {
	case "update", "create":
		return found[0], ""
	default:
		return retryChange{}, "初回の plan が自分の inline policy を変えていません"
	}
}

func isInlineAddress(address string) bool {
	suffix := inlinePolicyType + "." + inlinePolicyName

	return address == suffix || strings.HasSuffix(address, "."+suffix)
}

// retryTargetOf は、拒まれた address の初回の plan の変更から、付与先の role と付ける policy を取ります。
func retryTargetOf(plan retryPlan, address string) (retryTarget, string) {
	for _, rc := range plan.ResourceChanges {
		if rc.Address != address {
			continue
		}
		if rc.Mode != "managed" || rc.Type != attachmentType || strings.Join(rc.Change.Actions, ",") != "create" ||
			!rawNull(rc.Change.Importing) || (rc.PreviousAddress != "" && rc.PreviousAddress != rc.Address) {
			return retryTarget{}, "拒まれた resource が付与の作成ではありません"
		}
		role, ok := rc.Change.After["role"].(string)
		if !ok || role == "" {
			return retryTarget{}, "付与先の role が初回の plan で決まっていません"
		}
		target := retryTarget{Address: address, Role: role}
		if arn, ok := rc.Change.After["policy_arn"].(string); ok && arn != "" {
			target.PolicyARN = arn

			return target, ""
		}
		ref, ok := retryPolicyRef(plan, address)
		if !ok {
			return retryTarget{}, "付ける管理 policy を初回の plan の参照から決められません"
		}
		target.PolicyRef = ref

		return target, ""
	}

	return retryTarget{}, "拒まれた resource が初回の plan にありません"
}

func rawNull(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)

	return len(trimmed) == 0 || string(trimmed) == "null"
}

// retryPolicyRef は、付与の instance の policy_arn の式が参照する管理 policy の instance の address を、構成から1つに
// 決めます。参照はすべて同じ管理 policy の resource を指し、index の付いた参照はすべて同じ index でなければならない。
// index の付いた参照があればその instance を、無ければ resource の address を返す（count も for_each も持たない resource
// であることは、2回目の plan の state にその address の instance があることで確かめる）。決まらなければ false。
func retryPolicyRef(plan retryPlan, address string) (string, bool) {
	modules, resource := splitAddress(address)
	mod := plan.Configuration.RootModule
	for _, m := range modules {
		call, ok := mod.ModuleCalls[stripKey(m)]
		if !ok {
			return "", false
		}
		mod = call.Module
	}
	var refs []string
	for _, r := range mod.Resources {
		if r.Address != stripKey(resource) {
			continue
		}
		var expr struct {
			References []string `json:"references"`
		}
		if raw, ok := r.Expressions["policy_arn"]; ok {
			if err := json.Unmarshal(raw, &expr); err != nil {
				return "", false
			}
		}
		refs = expr.References
	}
	var indexed []string
	names := map[string]bool{}
	for _, ref := range refs {
		ref = strings.TrimSuffix(ref, ".arn")
		if !strings.HasPrefix(ref, managedPolicyType+".") {
			if strings.HasPrefix(ref, "each.") || strings.HasPrefix(ref, "count.") || strings.HasPrefix(ref, "var.") || strings.HasPrefix(ref, "local.") {
				return "", false
			}

			continue
		}
		name := ref
		if i := strings.IndexByte(ref, '['); i >= 0 {
			name = ref[:i]
			indexed = append(indexed, ref)
		}
		if strings.Count(name, ".") != 1 {
			return "", false
		}
		names[name] = true
	}
	if len(names) != 1 {
		return "", false
	}
	prefix := ""
	if len(modules) > 0 {
		prefix = strings.Join(modules, ".") + "."
	}
	indexed = slices.Compact(slices.Sorted(slices.Values(indexed)))
	switch len(indexed) {
	case 0:
		for name := range names {
			return prefix + name, true
		}
	case 1:
		return prefix + indexed[0], true
	}

	return "", false
}

// splitAddress は、resource の address を、module の段（`module.<name>[<key>]`）と resource の部分に分けます。
func splitAddress(address string) ([]string, string) {
	var modules []string
	rest := address
	for strings.HasPrefix(rest, "module.") {
		end := addressSegmentEnd(rest[len("module."):])
		if end < 0 {
			return modules, rest
		}
		end += len("module.")
		modules = append(modules, rest[:end])
		if end >= len(rest) || rest[end] != '.' {
			return modules, ""
		}
		rest = rest[end+1:]
	}

	return modules, rest
}

// addressSegmentEnd は、`<name>[<key>]` の段の終わり（次の `.` の位置か文字列の長さ）を返します。key の中の `.` は数えない。
func addressSegmentEnd(s string) int {
	depth, quoted := 0, false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case quoted && c == '\\':
			i++
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '[':
			depth++
		case c == ']':
			depth--
		case c == '.' && depth == 0:
			return i
		}
	}
	if depth != 0 || quoted {
		return -1
	}

	return len(s)
}

// stripKey は、段の末尾の `[<key>]` を外します。module の段は `module.` も外す。
func stripKey(segment string) string {
	segment = strings.TrimPrefix(segment, "module.")
	if i := strings.IndexByte(segment, '['); i >= 0 {
		return segment[:i]
	}

	return segment
}

// parseApplyEvents は、apply の stream から apply_complete・apply_errored・error の診断を読みます。
func parseApplyEvents(stream []byte) applyEvents {
	ev := applyEvents{Started: map[string]int{}, Completed: map[string]int{}, CompletedID: map[string]string{}}
	index := 0
	for raw := range bytes.SplitSeq(stream, []byte("\n")) {
		raw = bytes.TrimSpace(raw)
		if len(raw) == 0 {
			continue
		}
		index++
		if bytes.Contains(raw, []byte(`"@level":"error"`)) {
			ev.ErrorLines++
		}
		var l applyHookLine
		if err := json.Unmarshal(raw, &l); err != nil || l.Type == "" {
			ev.Unparsed++

			continue
		}
		switch {
		case l.Type == "apply_start" && l.Hook != nil:
			if _, ok := ev.Started[l.Hook.Resource.Addr]; !ok {
				ev.Started[l.Hook.Resource.Addr] = index
			}
		case l.Type == "apply_complete" && l.Hook != nil:
			if _, ok := ev.Completed[l.Hook.Resource.Addr]; !ok {
				ev.Completed[l.Hook.Resource.Addr] = index
			}
			if l.Hook.Action == "create" {
				if _, dup := ev.CompletedID[l.Hook.Resource.Addr]; dup {
					ev.CompletedID[l.Hook.Resource.Addr] = ""
				} else {
					ev.CompletedID[l.Hook.Resource.Addr] = l.Hook.IDValue
				}
			}
		case l.Type == "apply_errored" && l.Hook != nil:
			ev.Errored = append(ev.Errored, indexedAddress{Address: l.Hook.Resource.Addr, Index: index})
		case l.Type == "diagnostic" && l.Diagnostic != nil && l.Diagnostic.Severity == "error":
			fields := map[string]string{}
			extracted, ok := publicdiag.SDK(l.Diagnostic.Summary)
			if !ok {
				extracted, _ = publicdiag.SDK(l.Diagnostic.Detail)
			}
			for _, f := range extracted {
				fields[f.Name] = f.Value
			}
			ev.Denies = append(ev.Denies, applyDeny{Address: l.Diagnostic.Address, Fields: fields, Index: index})
		}
	}

	return ev
}

// unixNow は、やり直しの判定に残す時刻です。時計を持たない deps では 0 を返し、retryBudget はやり直さない側に倒れる。
func unixNow(d deps) int64 {
	if d.now == nil {
		return 0
	}

	return d.now().Unix()
}

// retryInProgress は、やり直しを待ち終えてから適用に届くまでの間かを返します。その間は `-retry` の段だけが動く。
func (s ciState) retryInProgress() bool {
	return s.Retry == retryWaited || s.Retry == retryArmed
}

// retryLeft は、2回目の段を始めるのに残りの時間が足りるかを返します。足りなければ理由を返す。
func retryLeft(s ciState, now func() time.Time, need time.Duration) string {
	if now == nil || retryDeadline(s).Sub(now()) < need {
		return "job の残りの時間が足りません"
	}

	return ""
}

// retryBudget は、job の残りの時間で、待ってからやり直せるかを返します。足りなければ理由を返す。
func retryBudget(s ciState, now time.Time) string {
	if s.Started == 0 || s.ApplyEnded == 0 {
		return "時刻の記録がありません"
	}
	start := time.Unix(s.ApplyEnded, 0).Add(retryWait)
	if now.After(start) {
		start = now
	}
	if start.Add(retryMinimum).After(retryDeadline(s)) {
		return "job の残りの時間が足りません"
	}

	return ""
}

// retryDeadline は、2回目の apply を終えておくべき時刻です。prepare の時刻に job の timeout を足し、prepare までと
// apply の後に要る時間を引く。
func retryDeadline(s ciState) time.Time {
	return time.Unix(s.Started, 0).Add(applyJobTimeout - retrySetupAllowance - retryFinishReserve)
}

// retryHeadCurrent は、待った後も、checkout した commit が起動したブランチの先頭であることを確かめます。Pull Request の
// 契機（sandbox）は head のブランチと head の commit を、push と手動の契機（デプロイブランチ）は起動した ref と commit を
// 比べる。リポジトリは公開なので、checkout が残した origin へ資格情報なしで ls-remote する。git の stderr は全文にだけ
// 書く。確かめられなければ理由を返す。
func retryHeadCurrent(s ciState, d deps) string {
	ref, sha := envValue(d.environ, "GITHUB_REF_NAME"), envValue(d.environ, "GITHUB_SHA")
	if envValue(d.environ, "GITHUB_EVENT_NAME") == "pull_request" {
		ref, sha = envValue(d.environ, "GITHUB_HEAD_REF"), ""
		var event struct {
			PullRequest struct {
				Head struct {
					SHA string `json:"sha"`
				} `json:"head"`
			} `json:"pull_request"`
		}
		if raw, err := d.readFile(envValue(d.environ, "GITHUB_EVENT_PATH")); err == nil && json.Unmarshal(raw, &event) == nil {
			sha = event.PullRequest.Head.SHA
		}
	}
	if ref == "" || sha == "" {
		return "起動した commit とブランチが分かりません"
	}
	env, err := gitenv.Env(d.environ)
	if err != nil {
		return "git の環境を決められません"
	}
	head, err := retryGitStep(s, d, env, stepRetryHead)
	if err != nil || strings.TrimSpace(head) != sha {
		return "checkout した commit が起動した commit と違います"
	}
	out, err := retryGitStep(s, d, env, stepRetryRemote)
	if err != nil {
		return "ブランチの先頭を読めません"
	}
	var heads []string
	for line := range strings.SplitSeq(strings.TrimSpace(out), "\n") {
		if f := strings.Fields(line); len(f) == 2 && f[1] == "refs/heads/"+ref {
			heads = append(heads, f[0])
		}
	}
	if len(heads) != 1 || heads[0] != sha {
		return "起動した commit がブランチの先頭ではなくなりました"
	}

	return ""
}

// retryGitStep は、引数を固定した git を起動して stdout を返します。stderr はリモートの自由文を含みうるので、公開される
// ログに出さず全文に足す（ADR-0602 決定13）。
func retryGitStep(s ciState, d deps, env []string, step string) (string, error) {
	var out, errOut strings.Builder
	cmd := d.tool(context.Background(), d.root, env, step)
	cmd.Stdout, cmd.Stderr = &out, &errOut
	code, err := toolrun.Exec(cmd)
	if herr := appendHidden(s, errOut.String()); herr != nil {
		return "", herr
	}
	if err != nil {
		return "", xerrors.Wrap(err, step)
	}
	if code != 0 {
		return "", xerrors.Wrapf(errRetryRefused, "%s: exit status %d", step, code)
	}

	return out.String(), nil
}

// retryPlanCheck は、2回目の plan の変更が、初回に拒まれた付与の残りに限られ、付与先と付ける policy が同じであることと、
// 自分の inline policy の更新が、その付与への Allow を足したものであることを確かめます。外れれば理由を返す。
func retryPlanCheck(first, second []byte, targets []retryTarget) string {
	var p1, p2 retryPlan
	if json.Unmarshal(first, &p1) != nil || json.Unmarshal(second, &p2) != nil || p2.PriorState == nil {
		return "plan の JSON を比べられません"
	}
	if len(p2.ResourceDrift) > 0 {
		return "2回目の plan に drift があります"
	}
	if len(p2.ActionInvocations) > 0 {
		return "2回目の plan が provider の action を起動します"
	}
	for _, oc := range p2.OutputChanges {
		if strings.Join(oc.Actions, ",") != "no-op" {
			return "2回目の plan が output を変えます"
		}
	}
	state := map[string]retryStateResource{}
	collectState(p2.PriorState.Values.RootModule, state)
	byAddress := map[string]retryTarget{}
	for _, t := range targets {
		if t.PolicyARN == "" {
			return "付ける管理 policy の ARN が決まっていません"
		}
		if t.PolicyRef != "" {
			arn, _ := state[t.PolicyRef].Values["arn"].(string)
			if state[t.PolicyRef].Type != managedPolicyType || arn != t.PolicyARN {
				return "付ける管理 policy の ARN が state と初回の apply の記録で違います"
			}
		}
		byAddress[t.Address] = t
	}
	for _, rc := range p2.ResourceChanges {
		if !rawNull(rc.Change.Importing) || (rc.PreviousAddress != "" && rc.PreviousAddress != rc.Address) {
			return "2回目の plan に import か移動があります"
		}
		actions := strings.Join(rc.Change.Actions, ",")
		switch {
		case actions == "no-op":
			continue
		case rc.Mode == "data" && actions == "read":
			continue
		}
		t, ok := byAddress[rc.Address]
		if !ok || rc.Mode != "managed" || rc.Type != attachmentType || actions != "create" {
			return "2回目の plan の変更が初回に拒まれた付与の残りに限られません"
		}
		role, _ := rc.Change.After["role"].(string)
		arn, _ := rc.Change.After["policy_arn"].(string)
		if role != t.Role || arn != t.PolicyARN {
			return "2回目の plan の付与先か付ける policy が初回と違います"
		}
	}

	return retryAllowAdded(p1, state, slices.Collect(maps.Values(byAddress)))
}

// retryAllowAdded は、初回に拒まれた付与のすべてについて、初回の plan の更新前の inline policy が付与を許さず、更新後が
// 許すことを確かめます。2回目の plan の state の文書が、初回の plan の更新後の文書と同じであることも確かめる。
func retryAllowAdded(first retryPlan, state map[string]retryStateResource, targets []retryTarget) string {
	inline, reason := retryInline(first)
	if reason != "" {
		return reason
	}
	before, _ := inline.Change.Before["policy"].(string)
	current, ok := state[inline.Address].Values["policy"].(string)
	if !ok || state[inline.Address].Type != inlinePolicyType {
		return "自分の inline policy を state から読めません"
	}
	planned, ok := inline.Change.After["policy"].(string)
	if !ok || canonicalJSON(planned) != canonicalJSON(current) {
		return "自分の inline policy が初回の plan の更新後の文書と違います"
	}
	if len(targets) == 0 {
		return "初回に拒まれた付与がありません"
	}
	for _, t := range targets {
		roleARN, reason := retryRoleARN(state, t.Role)
		if reason != "" {
			return reason
		}
		if reason := retryAllowDiff(before, current, roleARN, t.PolicyARN); reason != "" {
			return reason
		}
	}

	return ""
}

func retryRoleARN(state map[string]retryStateResource, role string) (string, string) {
	var arns []string
	for _, r := range state {
		if r.Mode == "managed" && r.Type == "aws_iam_role" && r.Values["name"] == role {
			if arn, ok := r.Values["arn"].(string); ok && arn != "" {
				arns = append(arns, arn)
			}
		}
	}
	if len(arns) != 1 {
		return "", "付与先の role の ARN を state から1つに決められません"
	}

	return arns[0], ""
}

func collectState(m retryStateModule, into map[string]retryStateResource) {
	for _, r := range m.Resources {
		into[r.Address] = r
	}
	for _, c := range m.ChildModules {
		collectState(c, into)
	}
}

// policyAllowsAttach は、identity-based policy の文書が、roleARN への policyARN の iam:AttachRolePolicy を Allow するかを
// 返します。2つ目の値は評価できたかで、NotAction・NotResource、policy の変数、iam:PolicyARN 以外の条件の鍵、否定や
// 集合の演算子を持つ文と、対象に当たりうる Deny の文があれば評価できないとする。文書が空なら許さない。
func policyAllowsAttach(doc, roleARN, policyARN string) (bool, bool) {
	if strings.TrimSpace(doc) == "" {
		return false, true
	}
	var parsed struct {
		Statement json.RawMessage `json:"Statement"`
	}
	if err := json.Unmarshal([]byte(doc), &parsed); err != nil {
		return false, false
	}
	var statements []map[string]json.RawMessage
	if err := json.Unmarshal(parsed.Statement, &statements); err != nil {
		var one map[string]json.RawMessage
		if err := json.Unmarshal(parsed.Statement, &one); err != nil {
			return false, false
		}
		statements = []map[string]json.RawMessage{one}
	}
	indeterminate, allowed := false, false
	for _, st := range statements {
		var effect string
		if json.Unmarshal(st["Effect"], &effect) != nil {
			return false, false
		}
		if effect != "Allow" && effect != "Deny" {
			return false, false
		}
		if st["NotAction"] != nil || st["NotResource"] != nil {
			indeterminate = true

			continue
		}
		actions, ok1 := stringOrList(st["Action"])
		resources, ok2 := stringOrList(st["Resource"])
		if !ok1 || !ok2 {
			return false, false
		}
		if slices.ContainsFunc(append(slices.Clone(actions), resources...), func(v string) bool { return strings.Contains(v, "${") }) {
			indeterminate = true

			continue
		}
		if !slices.ContainsFunc(actions, func(a string) bool { return iamGlob(strings.ToLower(a), strings.ToLower(attachAction)) }) ||
			!slices.ContainsFunc(resources, func(r string) bool { return iamGlob(r, roleARN) }) {
			continue
		}
		// 対象に当たりうる Deny があれば、条件を読まずに評価できないとする（許可を確定させない側）。
		if effect == "Deny" {
			indeterminate = true

			continue
		}
		match, ok := conditionAllowsPolicy(st["Condition"], policyARN)
		switch {
		case !ok:
			indeterminate = true
		case match:
			allowed = true
		}
	}
	if indeterminate {
		return false, false
	}

	return allowed, true
}

// conditionAllowsPolicy は、文の Condition が policyARN の付与で満たされるかを返します。評価できない形なら2つ目が false。
func conditionAllowsPolicy(raw json.RawMessage, policyARN string) (bool, bool) {
	if raw == nil {
		return true, true
	}
	var cond map[string]map[string]json.RawMessage
	if err := json.Unmarshal(raw, &cond); err != nil {
		return false, false
	}
	for op, keys := range cond {
		base := strings.TrimSuffix(op, "IfExists")
		glob := false
		switch base {
		case "StringEquals", "ArnEquals":
		case "StringLike", "ArnLike":
			glob = true
		default:
			return false, false
		}
		// ArnEquals も ArnLike と同じく wildcard を受ける（IAM の条件の演算子の説明）。
		glob = glob || base == "ArnEquals"
		for key, value := range keys {
			if !strings.EqualFold(key, policyARNKey) {
				return false, false
			}
			values, ok := stringOrList(value)
			if !ok {
				return false, false
			}
			hit := false
			for _, v := range values {
				if strings.Contains(v, "${") {
					return false, false
				}
				if (glob && iamGlob(v, policyARN)) || (!glob && v == policyARN) {
					hit = true
				}
			}
			if !hit {
				return false, true
			}
		}
	}

	return true, true
}

func stringOrList(raw json.RawMessage) ([]string, bool) {
	if raw == nil {
		return nil, false
	}
	var one string
	if err := json.Unmarshal(raw, &one); err == nil {
		return []string{one}, true
	}
	var list []string
	if err := json.Unmarshal(raw, &list); err != nil || len(list) == 0 {
		return nil, false
	}

	return list, true
}

// iamGlob は、IAM の `*`（0文字以上）と `?`（1文字）の照合です。
func iamGlob(pattern, value string) bool {
	p, v := 0, 0
	star, mark := -1, 0
	for v < len(value) {
		switch {
		case p < len(pattern) && (pattern[p] == '?' || pattern[p] == value[v]):
			p++
			v++
		case p < len(pattern) && pattern[p] == '*':
			star, mark = p, v
			p++
		case star >= 0:
			p = star + 1
			mark++
			v = mark
		default:
			return false
		}
	}
	for p < len(pattern) && pattern[p] == '*' {
		p++
	}

	return p == len(pattern)
}
