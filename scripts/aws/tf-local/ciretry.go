package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"math/big"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"

	"scripts/lib/cientry"
	"scripts/lib/gitenv"
	"scripts/lib/publicdiag"
	"scripts/lib/toolrun"
	"scripts/lib/xerrors"
)

// identity root の apply のやり直し（ADR-0601 決定17）。apply を行う role 自身の権限の変更 —— inline policy の作成・更新、
// 管理 policy の新規の付与、付いている customer managed policy の本文の更新 —— が Allow を足した要求だけが、その変更の
// 完了の後に始まった操作で identity-based policy の Allow が無いことにより拒まれたとき、待ってから同じ commit で plan から
// やり直す。IAM の変更は結果整合で、反映までの時間の上限は公表されていない。段は ADR-0702 決定24 に従って分ける ——
// ci-retry-arm（判定と待ち。道具を起動しない）、ci-retry-head（git）、`-retry` を付けた ci-plan・ci-policy・
// ci-bootstrap-close・ci-apply。ci-retry-arm は待ち終えた印（retryWaited）を、ci-retry-head は先頭を照らし終えた印
// （retryArmed）を残し、`-retry` の段は retryArmed があるときだけ動く。2回目の apply は1回に限り、2回目の plan の書き込みが
// 初回に完了していない作成と更新の部分集合で、初回に決まっていた値を保つことを ci-apply が確かめてから行う。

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
	attachmentType     = "aws_iam_role_policy_attachment"
	exclusiveType      = "aws_iam_role_policy_attachments_exclusive"
	managedPolicyType  = "aws_iam_policy"
	roleType           = "aws_iam_role"
	keyType            = "aws_kms_key"
	keyPolicyType      = "aws_kms_key_policy"
	attachAction       = "iam:AttachRolePolicy"
	createRoleAction   = "iam:CreateRole"
	createPolicyAction = "iam:CreatePolicy"
	policyARNKey       = "iam:PolicyARN"
	boundaryKey        = "iam:PermissionsBoundary"
	retryRecordPrefix  = "やり直し: "
	retryDenyService   = "IAM"
	retryDenyStatus    = "403"
	retryDenyCode      = "AccessDenied"
	retryDenyReason    = "implicit:identity-based"

	// grantInline・grantAttach・grantPolicy は、retryGrant の種類 —— 自分の inline policy の作成・更新、自分への管理 policy
	// の新規の付与、自分に付いている管理 policy の本文の更新。
	grantInline = "inline"
	grantAttach = "attach"
	grantPolicy = "policy"

	// stepRetryHead と stepRetryRemote は、ci-retry-head が起動する git。どちらも引数を固定し、stderr は全文にだけ書く。
	stepRetryHead   = "git-rev-parse-head-retry"
	stepRetryRemote = "git-ls-remote-heads-origin"

	// firstPlanUnreadable と jobTimeShort は、やり直さない理由（と誤りの詳細）の固定の文。
	firstPlanUnreadable = "初回の plan を読めません"
	jobTimeShort        = "job の残りの時間が足りません"
	// modulePrefix は、resource の address の module の区切りの頭。
	modulePrefix = "module."
)

var errRetryRefused = xerrors.New("❌ やり直しの条件を確かめられないので apply しません（理由は上の行）")

// retryEvidence は、ci-retry-arm が初回の plan と apply の stream から確かめた、やり直しの根拠です。2回目の plan の照合
// （retryPlanCheck）が読む。
type retryEvidence struct {
	// Grants は、初回の plan の、apply を行う role の権限の変更のすべて。
	Grants []retryGrant `json:"grants"`
	// Denials は、初回の apply で拒まれた操作。
	Denials []retryDenial `json:"denials"`
	// Pending は、初回の plan の作成と更新のうち、初回の apply が着手しなかったものと拒まれたものの address。
	Pending []string `json:"pending"`
	// Created は、初回の plan で作る管理 policy のうち、完了の記録が plan に合うものの address と ARN（retryCreated）。
	Created map[string]string `json:"created"`
	// Completed は、初回の plan の作成と更新のうち、同じ操作の完了の記録がちょうど1つあるものの address（retryCompleted）。
	Completed []string `json:"completed"`
}

// retryGrant は、apply を行う role の権限の変更1つです。Address は完了を数える resource instance（inline policy・付与・
// 管理 policy）、Policy は本文を持つ管理 policy の instance で、inline policy では空。Before は変更前にその role へ効いて
// いた本文で、作成と新規の付与では空。Done は初回の apply の完了の行の順で、完了が1回でなければ -1。
type retryGrant struct {
	Kind      string `json:"kind"`
	Address   string `json:"address"`
	Role      string `json:"role"`
	Policy    string `json:"policy"`
	PolicyARN string `json:"policy_arn"`
	Before    string `json:"before"`
	After     string `json:"after"`
	Done      int    `json:"-"`
}

// retryRequest は、拒まれた要求の Action・対象の resource の ARN と、許可の条件に使う鍵1つとその値です。
type retryRequest struct {
	Action         string `json:"action"`
	Resource       string `json:"resource"`
	ConditionKey   string `json:"condition_key"`
	ConditionValue string `json:"condition_value"`
}

// retryDenial は、初回の apply で拒まれた操作1つです。TargetRole は、付与の付与先の role の名前（role の作成では空）。
// ValueRef は、条件の値が初回の plan で決まらず、構成の参照から結んだ管理 policy の instance。Grant は、その要求への
// Allow を足し、拒まれた操作の開始より前に完了した権限の変更の Address。
type retryDenial struct {
	Address    string       `json:"address"`
	Request    retryRequest `json:"request"`
	TargetRole string       `json:"target_role"`
	ValueRef   string       `json:"value_ref"`
	Grant      string       `json:"grant"`
}

// retryOperation は、やり直しが扱う拒否の Action の、SDK の operation、拒まれる resource の型、条件の値を持つ引数と
// 条件の鍵です。Key が空の Action は、条件の値を要求に持たない。その要求に当たる文が Condition を持てば、許可を評価できない
// ものとして扱う（conditionAllows）。
type retryOperation struct {
	Operation, Type, Attr, Key string
}

var retryOperations = map[string]retryOperation{
	attachAction:       {Operation: "AttachRolePolicy", Type: attachmentType, Attr: "policy_arn", Key: policyARNKey},
	createRoleAction:   {Operation: "CreateRole", Type: roleType, Attr: "permissions_boundary", Key: boundaryKey},
	createPolicyAction: {Operation: "CreatePolicy", Type: managedPolicyType},
}

// retryChange は、`terraform show -json` の resource_changes と resource_drift のうち、やり直しの判定が読む欄です。
type retryChange struct {
	Address         string `json:"address"`
	PreviousAddress string `json:"previous_address"`
	Mode            string `json:"mode"`
	Type            string `json:"type"`
	Change          struct {
		Actions []string       `json:"actions"`
		Before  map[string]any `json:"before"`
		After   map[string]any `json:"after"`
		// AfterUnknown は、after の未確定の位置。object 全体が未確定なら true になる。
		AfterUnknown any             `json:"after_unknown"`
		Importing    json.RawMessage `json:"importing"`
	} `json:"change"`
}

// actions は、変更の actions を `,` でつないだものです。
func (rc retryChange) actions() string {
	return strings.Join(rc.Change.Actions, ",")
}

// moved は、import か移動を伴う変更かを返します。
func (rc retryChange) moved() bool {
	return !rawNull(rc.Change.Importing) || (rc.PreviousAddress != "" && rc.PreviousAddress != rc.Address)
}

// unknownAt は、after の最上位の attr が未確定かを返します。
func (rc retryChange) unknownAt(attr string) bool {
	if rc.Change.AfterUnknown == true {
		return true
	}
	m, ok := rc.Change.AfterUnknown.(map[string]any)

	return ok && m[attr] == true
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
		// 持ち、読む引数（policy_arn・permissions_boundary）だけを retryPolicyRef で解く。
		Expressions map[string]json.RawMessage `json:"expressions"`
	} `json:"resources"`
	ModuleCalls map[string]struct {
		// Source は、module の source。手元の path（`./`・`../`）だけを、HCL を読む場所として辿る。
		Source string            `json:"source"`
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
	// dir は、plan を取った root のディレクトリ。構成の式を同じ commit の HCL で確かめるときに、module の source を辿る起点。
	dir string
}

// change は、address の resource_changes の変更を返します。
func (p retryPlan) change(address string) (retryChange, bool) {
	for _, rc := range p.ResourceChanges {
		if rc.Address == address {
			return rc, true
		}
	}

	return retryChange{}, false
}

// state は、prior_state の resource を address ごとに返します。prior_state が無ければ空。
func (p retryPlan) state() map[string]retryStateResource {
	state := map[string]retryStateResource{}
	if p.PriorState != nil {
		collectState(p.PriorState.Values.RootModule, state)
	}

	return state
}

// applyEvents は、apply の `-json` の stream のうち、やり直しの判定が読む事実です。
type applyEvents struct {
	// Started・Completed・Errored は、apply_start・apply_complete・apply_errored の hook の address ごとの行。
	Started   map[string][]applyHook
	Completed map[string][]applyHook
	Errored   map[string][]applyHook
	// Denies は、error の診断の address と、文法に当たった欄と行の順。
	Denies []applyDeny
	// ErrorLines は、`"@level":"error"` の行を JSON を読む経路と独立に数えた数。Unparsed は読めない行の数。
	ErrorLines int
	Unparsed   int
}

// applyHook は、hook の行1つの action と id_value と、stream の行の順（Index）です。
type applyHook struct {
	Action string
	ID     string
	Index  int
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

// hookOnce は、hooks のうち action のものが1つだけなら、それを返します。
func hookOnce(hooks []applyHook, action string) (applyHook, bool) {
	var found []applyHook
	for _, h := range hooks {
		if h.Action == action {
			found = append(found, h)
		}
	}
	if len(found) != 1 {
		return applyHook{}, false
	}

	return found[0], true
}

// retryCreated は、初回の plan で管理 policy を作る変更（作成か置換）のうち、完了の記録が plan の actions に合う
// （retryCreateRecord）ものの address と、作成の完了の id_value（ARN）を返します。
func retryCreated(plan retryPlan, ev applyEvents) map[string]string {
	ids := map[string]string{}
	for _, rc := range plan.ResourceChanges {
		if !retryCreatesPolicy(rc) {
			continue
		}
		if h, ok := retryCreateRecord(rc, ev.Completed[rc.Address]); ok && strings.HasPrefix(h.ID, "arn:") {
			ids[rc.Address] = h.ID
		}
	}

	return ids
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
		return "", xerrors.Wrap(errPlanJSON, firstPlanUnreadable)
	}
	out, err := readInRoot(s.Out)
	if err != nil || s.ApplyFrom < 0 || s.ApplyFrom > len(out) {
		return "", xerrors.Wrap(errCIState, "全文")
	}
	evidence, reason := retryEligible(s, first, out[s.ApplyFrom:])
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
	s.RetryEvidence = evidence
	s.Diag = append(s.Diag, fmt.Sprintf("%s初回の apply で拒まれた操作 %d 件を、待ってから同じ commit で plan し直します", retryRecordPrefix, len(evidence.Denials)))
	if _, err := fmt.Fprintf(stdout, "初回の apply で拒まれた操作 %d 件があります。初回の apply の終わりから %s 待ってから plan し直します\n", len(evidence.Denials), retryWait); err != nil {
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
		return 0, firstPlanUnreadable
	}
	second, err := readInRoot(s.JSON)
	if err != nil {
		return 0, "2回目の plan の JSON を読めません"
	}
	if reason := retryPlanCheck(first, second, s.RetryEvidence, s.Dir); reason != "" {
		return 0, reason
	}
	if now == nil {
		return 0, "時計がありません"
	}
	left := retryDeadline(s).Sub(now())
	if left < retryStepMinimum {
		return 0, jobTimeShort
	}

	return min(limit, left), ""
}

// retryEligible は、初回の plan と apply の stream から、やり直しの条件を確かめます。当たれば根拠を、当たらなければ
// 理由（値を含まない固定の文）を返す。
func retryEligible(s ciState, first, stream []byte) (retryEvidence, string) {
	if !s.Established || s.Applied {
		return retryEvidence{}, "初回の apply の失敗が判定に届いていません"
	}
	var plan retryPlan
	if err := json.Unmarshal(first, &plan); err != nil {
		return retryEvidence{}, firstPlanUnreadable
	}
	plan.dir = s.Dir
	ev := parseApplyEvents(stream)
	if ev.Unparsed > 0 || len(ev.Denies) == 0 || ev.ErrorLines != len(ev.Denies) {
		return retryEvidence{}, "初回の apply の error を全部は読めません"
	}
	state := plan.state()
	grants, reason := retryGrants(plan, state, ev, s.Profile)
	if reason != "" {
		return retryEvidence{}, reason
	}
	if len(ev.Errored) != len(ev.Denies) {
		return retryEvidence{}, "拒否と失敗した resource の数が合いません"
	}
	evidence := retryEvidence{Grants: grants, Created: retryCreated(plan, ev)}
	denied := map[string]bool{}
	for _, deny := range ev.Denies {
		if deny.Address == "" || denied[deny.Address] {
			return retryEvidence{}, "拒否の対象か順を確かめられません"
		}
		denied[deny.Address] = true
		d, reason := retryDenialOf(plan, state, ev, s.Profile, grants, deny)
		if reason != "" {
			return retryEvidence{}, reason
		}
		evidence.Denials = append(evidence.Denials, d)
	}
	evidence.Pending = retryPending(plan, ev, denied)
	evidence.Completed = retryCompleted(plan, ev)

	return evidence, ""
}

// retryGrants は、初回の plan から、apply を行う role（profile）の権限の変更をすべて集め、初回の apply の完了の行の順を
// 付けます。その role の権限に触れる変更の本文を初回の plan で読めなければ理由を返し、1つも無ければ理由を返す。
func retryGrants(plan retryPlan, state map[string]retryStateResource, ev applyEvents, profile string) ([]retryGrant, string) {
	var grants []retryGrant
	for _, rc := range plan.ResourceChanges {
		if rc.Mode != "managed" || rc.moved() || profile == "" {
			continue
		}
		var (
			g      retryGrant
			ok     bool
			reason string
		)
		switch rc.Type {
		case inlinePolicyType:
			g, ok, reason = retryInlineGrant(rc, profile)
		case attachmentType:
			g, ok, reason = retryAttachGrant(plan, state, ev, rc, profile)
		case managedPolicyType:
			g, ok, reason = retryPolicyGrant(plan, state, rc, profile)
		}
		if reason != "" {
			return nil, reason
		}
		if !ok {
			continue
		}
		g.Done = -1
		if h, done := hookOnce(ev.Completed[g.Address], rc.actions()); done {
			g.Done = h.Index
		}
		grants = append(grants, g)
	}
	if len(grants) == 0 {
		return nil, "初回の plan が apply を行う role の権限を変えていません"
	}

	return grants, ""
}

// retryInlineGrant は、profile の role の inline policy の作成か、本文を変える更新を、権限の変更にします。
func retryInlineGrant(rc retryChange, profile string) (retryGrant, bool, string) {
	role, _ := rc.Change.After["role"].(string)
	action := rc.actions()
	if role != profile || (action != "create" && action != "update") {
		return retryGrant{}, false, ""
	}
	after, ok := rc.Change.After["policy"].(string)
	if !ok {
		return retryGrant{}, false, "apply を行う role の inline policy の文書が初回の plan で決まっていません"
	}
	before := ""
	if action == "update" {
		before, _ = rc.Change.Before["policy"].(string)
	}
	if canonicalJSON(before) == canonicalJSON(after) {
		return retryGrant{}, false, ""
	}

	return retryGrant{Kind: grantInline, Address: rc.Address, Role: role, Before: before, After: after}, true, ""
}

// retryAttachGrant は、profile の role への管理 policy の付与の作成のうち、初回の apply で完了したものを、権限の変更に
// します。完了していない付与は Allow を足していないので変更にしない（拒まれた付与は、拒まれた要求として照らす）。付ける
// policy は、ARN が初回の plan で決まっていれば prior_state のその ARN の管理 policy（初回に変えないもの）、決まって
// いなければ構成の参照から結んだ、初回に作る管理 policy の instance で、ARN は付与の完了より前の作成の完了の id_value から
// 取る。初回の prior_state で既に付いている組は、付与の前からその ARN の管理 policy の本文が効いていたので、prior_state の
// その本文を変更前の本文にする（読めなければ理由を返す）。完了の記録が矛盾すれば理由を返す。
func retryAttachGrant(plan retryPlan, state map[string]retryStateResource, ev applyEvents, rc retryChange, profile string) (retryGrant, bool, string) {
	role, _ := rc.Change.After["role"].(string)
	if role != profile || rc.actions() != "create" || len(ev.Completed[rc.Address]) == 0 {
		return retryGrant{}, false, ""
	}
	done, once := hookOnce(ev.Completed[rc.Address], "create")
	if !once || len(ev.Completed[rc.Address]) != 1 {
		return retryGrant{}, false, "自分への付与の完了の記録が矛盾します"
	}
	g := retryGrant{Kind: grantAttach, Address: rc.Address, Role: role}
	if arn, ok := rc.Change.After["policy_arn"].(string); ok && arn != "" {
		return retryAttachKnown(plan, state, g, arn)
	}

	return retryAttachCreated(plan, state, ev, rc, g, done.Index)
}

// retryAttachKnown は、ARN arn が初回の plan で決まっている付与 g に、prior_state のその ARN の管理 policy（初回に変えない
// もの）の本文を付けます（retryAttachGrant）。管理 policy を1つに決められないか、初回に変えるなら理由を返す。
func retryAttachKnown(plan retryPlan, state map[string]retryStateResource, g retryGrant, arn string) (retryGrant, bool, string) {
	policies := retryPoliciesByARN(state, arn)
	if len(policies) != 1 {
		return retryGrant{}, false, "自分に付ける管理 policy の本文を初回の plan から決められません"
	}
	doc, ok := state[policies[0]].Values["policy"].(string)
	if c, changed := plan.change(policies[0]); !ok || (changed && c.actions() != "no-op") {
		return retryGrant{}, false, "自分に付ける管理 policy の本文を初回の plan から決められません"
	}
	g.Policy, g.PolicyARN, g.After = policies[0], arn, doc

	return retryAttachedBefore(state, g)
}

// retryAttachCreated は、ARN が初回の plan で決まっていない付与 g（変更 rc）に、構成の参照から結んだ、初回に作る管理
// policy の文書と、付与の完了（記録の位置 doneIndex）より前の作成の完了の ARN を付けます（retryAttachGrant）。参照を
// 結べないか、文書が決まっていないか、完了の記録が合わなければ理由を返す。
func retryAttachCreated(plan retryPlan, state map[string]retryStateResource, ev applyEvents, rc retryChange, g retryGrant, doneIndex int) (retryGrant, bool, string) {
	ref, ok := retryPolicyRef(plan, rc.Address, "policy_arn")
	c, found := plan.change(ref)
	if !rc.unknownAt("policy_arn") || !ok || !found || !retryCreatesPolicy(c) {
		return retryGrant{}, false, "自分に付ける管理 policy を初回の plan の参照から決められません"
	}
	doc, ok := c.Change.After["policy"].(string)
	if !ok {
		return retryGrant{}, false, "自分に付ける管理 policy の文書が初回の plan で決まっていません"
	}
	created, ok := retryCreateRecord(c, ev.Completed[ref])
	if !ok || !strings.HasPrefix(created.ID, "arn:") || created.Index > doneIndex {
		return retryGrant{}, false, "自分への付与の完了の記録が、付ける管理 policy の作成の完了の記録と合いません"
	}
	g.Policy, g.PolicyARN, g.After = ref, created.ID, doc

	return retryAttachedBefore(state, g)
}

// retryAttachedBefore は、付与 g の role と ARN の組が初回の prior_state に既にあれば、prior_state のその ARN の管理 policy
// の本文を g の変更前の本文にします。組があるのに本文を1つに決められないか、本文が空なら理由を返す。
func retryAttachedBefore(state map[string]retryStateResource, g retryGrant) (retryGrant, bool, string) {
	if len(roleHasPolicy(state, g.Role, g.PolicyARN)) == 0 {
		return g, true, ""
	}
	policies := retryPoliciesByARN(state, g.PolicyARN)
	if len(policies) != 1 {
		return retryGrant{}, false, "既に付いている管理 policy の変更前の本文を決められません"
	}
	before, ok := state[policies[0]].Values["policy"].(string)
	if !ok || strings.TrimSpace(before) == "" {
		return retryGrant{}, false, "既に付いている管理 policy の変更前の本文を決められません"
	}
	g.Before = before

	return g, true, ""
}

// retryCreateRecord は、管理 policy を作る初回の plan の変更 c と、その address の完了の記録から、作成の完了の記録を返します。
// 作成は作成の完了1つだけ、削除が先の置換は削除と作成の完了がこの順に1つずつ、作成が先の置換は作成の完了と、続く削除の
// 完了（初回の apply が届いていなければ無い）に限る。外れれば false。
func retryCreateRecord(c retryChange, hooks []applyHook) (applyHook, bool) {
	got := make([]string, 0, len(hooks))
	for _, h := range hooks {
		got = append(got, h.Action)
	}
	switch c.actions() {
	case "create":
		if slices.Equal(got, []string{"create"}) {
			return hooks[0], true
		}
	case "delete,create":
		if slices.Equal(got, []string{"delete", "create"}) {
			return hooks[1], true
		}
	case "create,delete":
		if slices.Equal(got, []string{"create"}) || slices.Equal(got, []string{"create", "delete"}) {
			return hooks[0], true
		}
	}

	return applyHook{}, false
}

// retryCreatesPolicy は、初回の plan の変更 c が管理 policy を作るもの（作成か置換）かを返します。
func retryCreatesPolicy(c retryChange) bool {
	switch c.actions() {
	case "create", "delete,create", "create,delete":
		return c.Mode == "managed" && c.Type == managedPolicyType
	default:
		return false
	}
}

// retryPolicyGrant は、prior_state で profile の role に付いている customer managed policy の、本文を変える更新を、権限の
// 変更にします。付与を外す plan、名前やタグだけの更新は変更にしない。
func retryPolicyGrant(plan retryPlan, state map[string]retryStateResource, rc retryChange, profile string) (retryGrant, bool, string) {
	arn, _ := rc.Change.Before["arn"].(string)
	if rc.actions() != "update" || arn == "" || !retryAttachmentKept(plan, state, profile, arn) {
		return retryGrant{}, false, ""
	}
	if after, ok := rc.Change.After["arn"].(string); ok && after != arn {
		return retryGrant{}, false, ""
	}
	after, ok := rc.Change.After["policy"].(string)
	if !ok {
		return retryGrant{}, false, "自分に付いている管理 policy の文書が初回の plan で決まっていません"
	}
	before, _ := rc.Change.Before["policy"].(string)
	if canonicalJSON(before) == canonicalJSON(after) {
		return retryGrant{}, false, ""
	}

	return retryGrant{Kind: grantPolicy, Address: rc.Address, Role: profile, Policy: rc.Address, PolicyARN: arn, Before: before, After: after}, true, ""
}

// retryAttachmentKept は、prior_state で role に arn を付けている resource のどれかが、初回の plan でもその組を保つかを
// 返します。付けている resource が無ければ false。
func retryAttachmentKept(plan retryPlan, state map[string]retryStateResource, role, arn string) bool {
	for _, address := range roleHasPolicy(state, role, arn) {
		c, changed := plan.change(address)
		switch {
		case !changed || c.actions() == "no-op":
			return true
		case c.Type == exclusiveType && c.actions() == "update" && c.Change.After["role_name"] == role && listHas(c.Change.After["policy_arns"], arn):
			return true
		}
	}

	return false
}

// roleHasPolicy は、state で role に arn を付けている resource（付与と、付与の一覧を排他に持つもの）の address を返します。
func roleHasPolicy(state map[string]retryStateResource, role, arn string) []string {
	var found []string
	for address, r := range state {
		if r.Mode != "managed" || role == "" || arn == "" {
			continue
		}
		switch {
		case r.Type == attachmentType && r.Values["role"] == role && r.Values["policy_arn"] == arn,
			r.Type == exclusiveType && r.Values["role_name"] == role && listHas(r.Values["policy_arns"], arn):
			found = append(found, address)
		}
	}
	slices.Sort(found)

	return found
}

// retryPoliciesByARN は、state の、ARN が arn の管理 policy の address を返します。
func retryPoliciesByARN(state map[string]retryStateResource, arn string) []string {
	var found []string
	for address, r := range state {
		if r.Mode == "managed" && r.Type == managedPolicyType && r.Values["arn"] == arn {
			found = append(found, address)
		}
	}
	slices.Sort(found)

	return found
}

// listHas は、JSON の配列 v が文字列 s を持つかを返します。
func listHas(v any, s string) bool {
	list, _ := v.([]any)

	return slices.Contains(list, any(s))
}

// retryDenialOf は、拒否の診断1つを、初回の plan の1つの作成と、その要求に結びます。開始と失敗の行が1つずつで完了の行が
// 無く、その要求が、権限の変更の前にはどれにも許されず、完了した権限の変更の後の本文のどれにも当たりうる Deny や評価
// できない文が無く、拒まれた操作の開始より前に完了した変更の後の本文に許されることを確かめる。外れれば理由を返す。
func retryDenialOf(plan retryPlan, state map[string]retryStateResource, ev applyEvents, profile string, grants []retryGrant, deny applyDeny) (retryDenial, string) {
	op, ok := retryOperations[deny.Fields["action"]]
	if !ok || !retryDenyMatches(deny.Fields) {
		return retryDenial{}, "扱える操作の、identity-based policy の Allow の欠けによる拒否でない error があります"
	}
	rc, start, reason := retryDeniedCreate(plan, ev, deny, op)
	if reason != "" {
		return retryDenial{}, reason
	}
	req, ref, reason := retryRequestOf(plan, state, ev, profile, rc, deny.Fields["action"], start)
	if reason != "" {
		return retryDenial{}, reason
	}
	if reason := retryNotAllowedBefore(grants, req); reason != "" {
		return retryDenial{}, reason
	}
	// 完了した変更の後の本文は、完了の順によらずすべて評価する。どれかに当たりうる Deny か評価できない文があれば止める。
	if !retryGrantsEvaluable(grants, req) {
		return retryDenial{}, "変更後の policy の許可を評価できません"
	}
	d := retryDenial{Address: deny.Address, Request: req, ValueRef: ref}
	if op.Type == attachmentType {
		d.TargetRole, _ = rc.Change.After["role"].(string)
	}
	grant, ok := retryFirstAllowing(grants, req, start)
	if !ok {
		return retryDenial{}, "拒まれた操作の開始より前に、その要求への Allow を足した権限の変更が完了していません"
	}
	d.Grant = grant

	return d, ""
}

// retryDeniedCreate は、拒否 deny の resource の初回の plan の変更と、その作成の開始の記録の位置を返します。開始と失敗の
// 行が1つずつで完了の行が無く、拒否と失敗が開始の後にあり、変更が拒まれた操作 op に当たる作成であることを確かめ、外れれば
// 理由を返す。
func retryDeniedCreate(plan retryPlan, ev applyEvents, deny applyDeny, op retryOperation) (retryChange, int, string) {
	start, started := hookOnce(ev.Started[deny.Address], "create")
	errored := ev.Errored[deny.Address]
	if !started || len(ev.Started[deny.Address]) != 1 || len(errored) != 1 || len(ev.Completed[deny.Address]) != 0 ||
		errored[0].Index < start.Index || deny.Index < start.Index {
		return retryChange{}, 0, "拒否の対象か順を確かめられません"
	}
	rc, ok := plan.change(deny.Address)
	if !ok || rc.Mode != "managed" || rc.Type != op.Type || rc.actions() != "create" || rc.moved() {
		return retryChange{}, 0, "拒まれた resource が、拒まれた操作に当たる作成ではありません"
	}

	return rc, start.Index, ""
}

// retryGrantsEvaluable は、完了した権限の変更（Done が 0 以上）の後の本文のすべてで、要求 req の許可を評価できるかを
// 返します。
func retryGrantsEvaluable(grants []retryGrant, req retryRequest) bool {
	return !slices.ContainsFunc(grants, func(g retryGrant) bool {
		_, ok := policyAllows(g.After, req)

		return g.Done >= 0 && !ok
	})
}

// retryFirstAllowing は、記録の位置 start より前に完了した権限の変更のうち、後の本文が要求 req を許す、完了の最も早い
// 変更の address を返します。無ければ偽です。
func retryFirstAllowing(grants []retryGrant, req retryRequest, start int) (string, bool) {
	ordered := slices.SortedFunc(slices.Values(grants), func(a, b retryGrant) int { return cmp.Compare(a.Done, b.Done) })
	for _, g := range ordered {
		if allowed, _ := policyAllows(g.After, req); g.Done >= 0 && g.Done < start && allowed {
			return g.Address, true
		}
	}

	return "", false
}

// retryRequestOf は、拒まれた作成 rc の要求を、初回の plan と apply の記録から決めます。条件の値が初回の plan で
// 決まらなければ、構成の参照から結んだ管理 policy の instance の、操作の開始より前の作成（置換の作成の側を含む）の完了の
// id_value を取り、その
// instance を2つ目の値で返す。対象の resource の ARN は、付与では prior_state の付与先の role の ARN、role の作成では
// apply を行う role の ARN のアカウントと、作る role の path と名前から組む。決められなければ理由を返す。
func retryRequestOf(plan retryPlan, state map[string]retryStateResource, ev applyEvents, profile string, rc retryChange, action string, start int) (retryRequest, string, string) {
	op := retryOperations[action]
	req := retryRequest{Action: action, ConditionKey: op.Key}
	ref := ""
	switch v, ok := rc.Change.After[op.Attr].(string); {
	case op.Key == "":
	case ok && v != "":
		req.ConditionValue = v
	default:
		var bound bool
		ref, bound = retryPolicyRef(plan, rc.Address, op.Attr)
		c, found := plan.change(ref)
		h, done := retryCreateRecord(c, ev.Completed[ref])
		if !rc.unknownAt(op.Attr) || !bound || !found || !retryCreatesPolicy(c) || !done ||
			!strings.HasPrefix(h.ID, "arn:") || h.Index > start {
			return retryRequest{}, "", "条件の値を初回の plan と apply の記録から決められません"
		}
		req.ConditionValue = h.ID
	}
	switch op.Type {
	case attachmentType:
		role, _ := rc.Change.After["role"].(string)
		arn, reason := retryRoleARN(state, role)
		if reason != "" {
			return retryRequest{}, "", reason
		}
		req.Resource = arn
	case roleType:
		arn, ok := retryOwnAccountARN(state, profile, rc, "role")
		if !ok {
			return retryRequest{}, "", "作る role の ARN を初回の plan で決められません"
		}
		req.Resource = arn
	case managedPolicyType:
		arn, ok := retryOwnAccountARN(state, profile, rc, "policy")
		if !ok {
			return retryRequest{}, "", "作る管理 policy の ARN を初回の plan で決められません"
		}
		req.Resource = arn
	}

	return req, ref, ""
}

// retryOwnAccountARN は、apply を行う role（profile）と同じアカウントに rc が作る role か policy（kind）の ARN を返します。
// 初回の plan から決められなければ2つ目が false。
func retryOwnAccountARN(state map[string]retryStateResource, profile string, rc retryChange, kind string) (string, bool) {
	name, _ := rc.Change.After["name"].(string)
	path, _ := rc.Change.After["path"].(string)
	own, reason := retryRoleARN(state, profile)
	i := strings.Index(own, ":role/")
	if reason != "" || i < 0 || name == "" || !strings.HasPrefix(path, "/") || !strings.HasSuffix(path, "/") {
		return "", false
	}

	return own[:i] + ":" + kind + path + name, true
}

// retryNotAllowedBefore は、要求が、どの権限の変更の前の本文にも許されていなかったことを確かめます。外れれば理由を返す。
func retryNotAllowedBefore(grants []retryGrant, req retryRequest) string {
	for _, g := range grants {
		was, ok := policyAllows(g.Before, req)
		if !ok {
			return "変更前の policy の許可を評価できません"
		}
		if was {
			return "拒まれた操作は、権限の変更の前から許されています"
		}
	}

	return ""
}

// retryPending は、初回の plan の作成と更新のうち、初回の apply が完了しなかったもの —— 着手しなかったものと拒まれたもの
// （denied）—— の address を返します。2回目の plan が書き込んでよいのはこれだけ。
func retryPending(plan retryPlan, ev applyEvents, denied map[string]bool) []string {
	var pending []string
	for _, rc := range plan.ResourceChanges {
		action := rc.actions()
		if rc.Mode != "managed" || (action != "create" && action != "update") || len(ev.Completed[rc.Address]) != 0 {
			continue
		}
		untouched := len(ev.Started[rc.Address]) == 0 && len(ev.Errored[rc.Address]) == 0
		if denied[rc.Address] || untouched {
			pending = append(pending, rc.Address)
		}
	}

	return pending
}

// retryCompleted は、初回の plan の作成と更新のうち、初回の apply にその操作の完了の記録がちょうど1つあり、ほかの操作の
// 完了の記録を持たないものの address を返します。drift を初回の apply の書き込みで説明するときの、完了の根拠。
func retryCompleted(plan retryPlan, ev applyEvents) []string {
	var done []string
	for _, rc := range plan.ResourceChanges {
		action := rc.actions()
		if rc.Mode != "managed" || (action != "create" && action != "update") || len(ev.Completed[rc.Address]) != 1 {
			continue
		}
		if _, once := hookOnce(ev.Completed[rc.Address], action); once {
			done = append(done, rc.Address)
		}
	}

	return done
}

// canonicalJSON は、JSON の文書を、空白とキーの順と数の書き方（1 と 1.0）によらない形にします。数は丸めずに値で比べる。
// 読めないか、値の後に続きがあればそのまま返す。
func canonicalJSON(doc string) string {
	dec := json.NewDecoder(strings.NewReader(doc))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return doc
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return doc
	}
	v, ok := canonicalNumbers(v)
	if !ok {
		return doc
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return doc
	}

	return string(raw)
}

// canonicalNumbers は、v の中の数（json.Number）を、値の同じ数が同じ字面になる10進の形に置き換えます。読めない数が
// あれば false を返す。
func canonicalNumbers(v any) (any, bool) {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			c, ok := canonicalNumbers(e)
			if !ok {
				return nil, false
			}
			x[k] = c
		}
	case []any:
		for i, e := range x {
			c, ok := canonicalNumbers(e)
			if !ok {
				return nil, false
			}
			x[i] = c
		}
	case json.Number:
		r, ok := new(big.Rat).SetString(string(x))
		if !ok {
			return nil, false
		}
		if r.IsInt() {
			return json.Number(r.RatString()), true
		}
		// JSON の数は有限の10進なので、分母の桁数の4倍の桁で割り切れる（分母は 2 と 5 の冪の積）。
		f := strings.TrimRight(r.FloatString(4*len(r.Denom().String())+1), "0")

		return json.Number(f), true
	}

	return v, true
}

// retryDenyMatches は、拒否の欄が、やり直しが扱う Action の、identity-based policy の Allow の欠けによる 403 であり、SDK の
// operation が Action に対応するかを返します。この診断は Allow が本当に無い場合にも出るので、やり直しの対象にするだけで、
// 反映の遅れと決めない。
func retryDenyMatches(fields map[string]string) bool {
	op, ok := retryOperations[fields["action"]]

	return ok && fields["kind"] == "iam-deny" && fields["service"] == retryDenyService && fields["operation"] == op.Operation &&
		fields["status"] == retryDenyStatus && fields["code"] == retryDenyCode && fields["reason"] == retryDenyReason
}

func rawNull(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)

	return len(trimmed) == 0 || string(trimmed) == "null"
}

// retryPolicyRef は、instance の address の attr の式が参照する管理 policy の instance の address を、構成から1つに
// 決めます。参照はすべて同じ管理 policy の resource を指し、index の付いた参照はすべて同じ index でなければならない。
// index の付いた参照があればその instance を、`each.key` が並べば同じ module の、address と同じ key の instance を、
// どちらも無ければ resource の address を候補にする（count も for_each も持たない resource であることは、2回目の plan の
// state にその address の instance があることで確かめる）。構成の参照は関数の適用を落とすので、候補は同じ commit の HCL で
// attr の式が直接の参照（retryDirectRef）であり、同じ instance を指すときだけ返す。決まらなければ false。
func retryPolicyRef(plan retryPlan, address, attr string) (string, bool) {
	exprs, dir, ok := retryConfigResource(plan, address)
	if !ok {
		return "", false
	}
	modules, resource := splitAddress(address)
	var expr struct {
		References []string `json:"references"`
	}
	if raw, ok := exprs[attr]; ok {
		if err := json.Unmarshal(raw, &expr); err != nil {
			return "", false
		}
	}
	names, indexed, eachKey, ok := policyRefNames(expr.References)
	if !ok || len(names) != 1 {
		return "", false
	}
	name := slices.Collect(maps.Keys(names))[0]
	indexed = slices.Compact(slices.Sorted(slices.Values(indexed)))
	key := ""
	if i := strings.IndexByte(resource, '['); i >= 0 && strings.HasPrefix(resource[i:], `["`) {
		key = resource[i:]
	}
	candidate, ok := policyRefCandidate(name, indexed, eachKey, key)
	if !ok {
		return "", false
	}
	if direct, ok := retryDirectRef(dir, resource, attr, key); !ok || direct != candidate {
		return "", false
	}
	if len(modules) > 0 {
		return strings.Join(modules, ".") + "." + candidate, true
	}

	return candidate, true
}

// policyRefNames は、構成の参照 refs のうち管理 policy の resource の名前（index を落とした `aws_iam_policy.<name>`）の
// 集合と、index の付いた参照と、`each.key` を含むかを返します。each・count・var・local の参照か、module を挟む名前を
// 含めば false。
func policyRefNames(refs []string) (names map[string]bool, indexed []string, eachKey, ok bool) {
	names = map[string]bool{}
	for _, ref := range refs {
		ref = strings.TrimSuffix(ref, ".arn")
		if ref == "each.key" {
			eachKey = true

			continue
		}
		if !strings.HasPrefix(ref, managedPolicyType+".") {
			if strings.HasPrefix(ref, "each.") || strings.HasPrefix(ref, "count.") || strings.HasPrefix(ref, "var.") || strings.HasPrefix(ref, "local.") {
				return nil, nil, false, false
			}

			continue
		}
		name := ref
		if i := strings.IndexByte(ref, '['); i >= 0 {
			name = ref[:i]
			indexed = append(indexed, ref)
		}
		if strings.Count(name, ".") != 1 {
			return nil, nil, false, false
		}
		names[name] = true
	}

	return names, indexed, eachKey, true
}

// policyRefCandidate は、管理 policy の名前 name と index の付いた参照 indexed から、参照する instance の候補を返します。
// for_each の instance の key（`["<key>"]` の形の key）は eachKey のときに使い、index の付いた参照と並べば決めない。
// 決まらなければ false。
func policyRefCandidate(name string, indexed []string, eachKey bool, key string) (string, bool) {
	switch {
	case eachKey:
		if len(indexed) > 0 || key == "" {
			return "", false
		}

		return name + key, true
	case len(indexed) == 0:
		return name, true
	case len(indexed) == 1:
		return indexed[0], true
	}

	return "", false
}

// retryConfigResource は、instance の address の resource の、構成の引数ごとの式と、その module の HCL のディレクトリを
// 返します。ディレクトリは plan を取った root から module の手元の source を辿ったもので、辿れなければ空。構成に resource
// が無いか、その式（expressions）を読めなければ false。
func retryConfigResource(plan retryPlan, address string) (map[string]json.RawMessage, string, bool) {
	modules, resource := splitAddress(address)
	mod := plan.Configuration.RootModule
	dir := plan.dir
	for _, m := range modules {
		call, ok := mod.ModuleCalls[stripKey(m)]
		if !ok {
			return nil, "", false
		}
		if dir != "" && (strings.HasPrefix(call.Source, "./") || strings.HasPrefix(call.Source, "../")) {
			dir = filepath.Join(dir, call.Source)
		} else {
			dir = ""
		}
		mod = call.Module
	}
	var found []map[string]json.RawMessage
	for _, r := range mod.Resources {
		if r.Address == stripKey(resource) {
			found = append(found, r.Expressions)
		}
	}
	// expressions が欠けるか null の resource は、どの引数を構成で書いたかを読めないので、見つからない扱いにする。
	if len(found) != 1 || found[0] == nil {
		return nil, "", false
	}

	return found[0], dir, true
}

// retryDirectRef は、dir の HCL の、resource の block の attr の式が、管理 policy の instance の `arn` への直接の参照で
// あれば、その instance（`aws_iam_policy.<name>`、`[<数か文字列>]` か `[each.key]` の index を含む）を返します。`each.key`
// の index は、resource の instance の key（key）に置き換える。ディレクトリを読めない、block が1つでない、式が関数・演算・
// template を含むときは false。
func retryDirectRef(dir, resource, attr, key string) (string, bool) {
	typ, name, ok := strings.Cut(stripKey(resource), ".")
	if dir == "" || !ok {
		return "", false
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", false
	}
	defer func() { _ = root.Close() }()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return "", false
	}
	blocks := 0
	var expr hclsyntax.Expression
	for _, e := range entries {
		n, x, ok := configResourceAttr(root, e, typ, name, attr)
		if !ok {
			return "", false
		}
		blocks += n
		if x != nil {
			expr = x
		}
	}
	if blocks != 1 || expr == nil {
		return "", false
	}

	return directPolicyARN(expr, key)
}

// configResourceAttr は、module のディレクトリ root の項目 e が構成のファイルなら、その resource の block（type が typ、
// 名前が name）の数と、その最後の attr の式を返します。構成として読まない名前と .tf でないファイルは 0 件です。構成として
// 読めない項目か、読めないか解釈できないファイルなら false。
func configResourceAttr(root *os.Root, e fs.DirEntry, typ, name, attr string) (int, hclsyntax.Expression, bool) {
	if terraformIgnores(e.Name()) {
		return 0, nil, true
	}
	if retryUnreadableConfig(e) {
		return 0, nil, false
	}
	if !strings.HasSuffix(e.Name(), ".tf") {
		return 0, nil, true
	}
	src, err := root.ReadFile(e.Name())
	if err != nil {
		return 0, nil, false
	}
	file, diags := hclsyntax.ParseConfig(src, e.Name(), hcl.InitialPos)
	if diags.HasErrors() {
		return 0, nil, false
	}
	body, ok := file.Body.(*hclsyntax.Body)
	if !ok {
		return 0, nil, false
	}
	blocks := 0
	var expr hclsyntax.Expression
	for _, b := range body.Blocks {
		if b.Type != "resource" || len(b.Labels) != 2 || b.Labels[0] != typ || b.Labels[1] != name {
			continue
		}
		blocks++
		if a, ok := b.Body.Attributes[attr]; ok {
			expr = a.Expr
		}
	}

	return blocks, expr, true
}

// terraformIgnores は、Terraform が module のディレクトリで構成として読まない名前（先頭が `.`、末尾が `~`、`#` で囲んだ
// もの）かを返します。
func terraformIgnores(name string) bool {
	return strings.HasPrefix(name, ".") || strings.HasSuffix(name, "~") || (strings.HasPrefix(name, "#") && strings.HasSuffix(name, "#"))
}

// retryUnreadableConfig は、module のディレクトリの項目 e が、retryDirectRef が読まないのに Terraform が構成として読む
// ファイル —— JSON の構成（`.tf.json`）、override のファイル、通常のファイルでない `.tf` —— かを返します。
func retryUnreadableConfig(e fs.DirEntry) bool {
	name := e.Name()
	base, isTF := strings.CutSuffix(name, ".tf")
	if strings.HasSuffix(name, ".tf.json") {
		return true
	}
	if !isTF {
		return false
	}

	return !e.Type().IsRegular() || base == "override" || strings.HasSuffix(base, "_override")
}

// directPolicyARN は、式が `aws_iam_policy.<name>.arn`、`aws_iam_policy.<name>[<数か文字列>].arn`、
// `aws_iam_policy.<name>[each.key].arn` のどれかなら、参照する instance を返します。each.key は key に置き換え、key が
// 空なら false。
func directPolicyARN(expr hclsyntax.Expression, key string) (string, bool) {
	switch e := expr.(type) {
	case *hclsyntax.ScopeTraversalExpr:
		return scopePolicyARN(e.Traversal)
	case *hclsyntax.RelativeTraversalExpr:
		return eachPolicyARN(e, key)
	}

	return "", false
}

// scopePolicyARN は、traversal t が `aws_iam_policy.<name>.arn` か `aws_iam_policy.<name>[<数か文字列>].arn` なら、
// 参照する instance を返します（directPolicyARN）。
func scopePolicyARN(t hcl.Traversal) (string, bool) {
	if len(t) != 3 && len(t) != 4 {
		return "", false
	}
	ref, ok := policyTraversal(t[:2])
	if last, isAttr := t[len(t)-1].(hcl.TraverseAttr); !ok || !isAttr || last.Name != "arn" {
		return "", false
	}
	if len(t) == 3 {
		return ref, true
	}
	suffix, ok := literalIndex(t[2])
	if !ok {
		return "", false
	}

	return ref + suffix, true
}

// literalIndex は、traverser が負でない整数か文字列の literal の index なら、その `[<数>]` か `["<文字列>"]` の形を
// 返します。
func literalIndex(tr hcl.Traverser) (string, bool) {
	idx, ok := tr.(hcl.TraverseIndex)
	if !ok || !idx.Key.IsKnown() || idx.Key.IsNull() {
		return "", false
	}
	switch idx.Key.Type() {
	case cty.Number:
		n, acc := idx.Key.AsBigFloat().Int64()
		if acc != big.Exact || n < 0 {
			return "", false
		}

		return "[" + strconv.FormatInt(n, 10) + "]", true
	case cty.String:
		return "[" + strconv.Quote(idx.Key.AsString()) + "]", true
	}

	return "", false
}

// eachPolicyARN は、式 e が `aws_iam_policy.<name>[each.key].arn` なら、each.key を key に置き換えた instance を返します
// （directPolicyARN）。key が空なら false。
func eachPolicyARN(e *hclsyntax.RelativeTraversalExpr, key string) (string, bool) {
	ix, ok := e.Source.(*hclsyntax.IndexExpr)
	if !ok || len(e.Traversal) != 1 || key == "" {
		return "", false
	}
	last, isAttr := e.Traversal[0].(hcl.TraverseAttr)
	coll, isColl := ix.Collection.(*hclsyntax.ScopeTraversalExpr)
	each, isEach := ix.Key.(*hclsyntax.ScopeTraversalExpr)
	if !isAttr || last.Name != "arn" || !isColl || !isEach || len(each.Traversal) != 2 || each.Traversal.RootName() != "each" {
		return "", false
	}
	if k, ok := each.Traversal[1].(hcl.TraverseAttr); !ok || k.Name != "key" {
		return "", false
	}
	if ref, ok := policyTraversal(coll.Traversal); ok && len(coll.Traversal) == 2 {
		return ref + key, true
	}

	return "", false
}

// policyTraversal は、traversal の先頭2段が `aws_iam_policy.<name>` なら、それを返します。
func policyTraversal(t hcl.Traversal) (string, bool) {
	if len(t) < 2 || t.RootName() != managedPolicyType {
		return "", false
	}
	name, ok := t[1].(hcl.TraverseAttr)
	if !ok {
		return "", false
	}

	return managedPolicyType + "." + name.Name, true
}

// splitAddress は、resource の address を、module の段（`module.<name>[<key>]`）と resource の部分に分けます。
func splitAddress(address string) ([]string, string) {
	var modules []string
	rest := address
	for strings.HasPrefix(rest, modulePrefix) {
		end := addressSegmentEnd(rest[len(modulePrefix):])
		if end < 0 {
			return modules, rest
		}
		end += len(modulePrefix)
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
	segment = strings.TrimPrefix(segment, modulePrefix)
	if i := strings.IndexByte(segment, '['); i >= 0 {
		return segment[:i]
	}

	return segment
}

// parseApplyEvents は、apply の stream から apply_start・apply_complete・apply_errored・error の診断を読みます。
func parseApplyEvents(stream []byte) applyEvents {
	ev := applyEvents{Started: map[string][]applyHook{}, Completed: map[string][]applyHook{}, Errored: map[string][]applyHook{}}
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
		ev.add(l, index)
	}

	return ev
}

// add は、stream の index 番目の行 l が、apply の hook の行か error の診断なら、ev に足します。
func (ev *applyEvents) add(l applyHookLine, index int) {
	var into map[string][]applyHook
	switch {
	case l.Type == "apply_start" && l.Hook != nil:
		into = ev.Started
	case l.Type == "apply_complete" && l.Hook != nil:
		into = ev.Completed
	case l.Type == "apply_errored" && l.Hook != nil:
		into = ev.Errored
	case l.Type == "diagnostic" && l.Diagnostic != nil && l.Diagnostic.Severity == "error":
		ev.Denies = append(ev.Denies, applyDeny{Address: l.Diagnostic.Address, Fields: diagnosticFields(l.Diagnostic.Summary, l.Diagnostic.Detail), Index: index})
	}
	if into != nil {
		address := l.Hook.Resource.Addr
		into[address] = append(into[address], applyHook{Action: l.Hook.Action, ID: l.Hook.IDValue, Index: index})
	}
}

// diagnosticFields は、診断の summary（読めなければ detail）から取り出した SDK の error の項目を、名前ごとの値で返します。
func diagnosticFields(summary, detail string) map[string]string {
	fields := map[string]string{}
	extracted, ok := publicdiag.SDK(summary)
	if !ok {
		extracted, _ = publicdiag.SDK(detail)
	}
	for _, f := range extracted {
		fields[f.Name] = f.Value
	}

	return fields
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
		return jobTimeShort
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
		return jobTimeShort
	}

	return ""
}

// retryDeadline は、2回目の apply を終えておくべき時刻です。prepare の時刻に job の timeout を足し、prepare までと
// apply の後に要る時間を引く。
func retryDeadline(s ciState) time.Time {
	return time.Unix(s.Started, 0).Add(applyJobTimeout - retrySetupAllowance - retryFinishReserve)
}

// retryHeadCurrent は、待った後も、checkout した commit が起動したブランチの先頭であることを確かめます。起動した ref と
// commit を比べる。リポジトリは公開なので、checkout が残した origin へ資格情報なしで ls-remote する。git の stderr は全文に
// だけ書く。確かめられなければ理由を返す。
func retryHeadCurrent(s ciState, d deps) string {
	ref, sha := envValue(d.environ, "GITHUB_REF_NAME"), envValue(d.environ, "GITHUB_SHA")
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

// retryPlanCheck は、2回目の plan を初回の plan と根拠（ev）に照らします。2回目の plan の state で、拒まれた要求への Allow
// を足した権限の変更が効いていることと、書き込みが初回に完了していない作成と更新の部分集合で、初回に決まっていた値を
// 保つことを確かめる。dir は plan を取った root のディレクトリ。外れれば理由を返す。
func retryPlanCheck(first, second []byte, ev retryEvidence, dir string) string {
	var p1, p2 retryPlan
	if json.Unmarshal(first, &p1) != nil || json.Unmarshal(second, &p2) != nil || p2.PriorState == nil {
		return "plan の JSON を比べられません"
	}
	p1.dir = dir
	state := p2.state()
	if reason := retryDriftExplained(p1, p2.ResourceDrift, ev, state); reason != "" {
		return reason
	}
	if len(p2.ActionInvocations) > 0 {
		return "2回目の plan が provider の action を起動します"
	}
	for _, oc := range p2.OutputChanges {
		if strings.Join(oc.Actions, ",") != "no-op" {
			return "2回目の plan が output を変えます"
		}
	}
	if reason := retryAllowInEffect(state, ev); reason != "" {
		return reason
	}

	return retryWritesPending(p1, p2, ev, state)
}

// retryDriftExplained は、retryCopyDrift で説明できない drift の address（key を伏せる）と変わった最上位の属性の名前を、
// 値を出さずに理由として返します。すべて説明できれば空を返す。
func retryDriftExplained(p1 retryPlan, drift []retryChange, ev retryEvidence, state map[string]retryStateResource) string {
	var unexplained []string
	for _, rc := range drift {
		attrs := retryChangedAttrs(rc.Change.Before, rc.Change.After)
		if !retryCopyDrift(p1, rc, attrs, ev, state) {
			address := publicdiag.MaskAddress(rc.Address, addressKey)
			if retryIdentifier.MatchString(address) {
				address = "<伏せた address>"
			}
			unexplained = append(unexplained, fmt.Sprintf("%s（%s）", address, strings.Join(retryPublicAttrs(attrs), "・")))
		}
	}
	if len(unexplained) > 0 {
		return "2回目の plan に、初回の apply の書き込みで説明できない drift があります: " + strings.Join(unexplained, "、")
	}

	return ""
}

// retryIdentifier は、公開されるログに出さない識別子（12桁の数字と、メールアドレスの @）の形です。
var retryIdentifier = regexp.MustCompile(`[0-9]{12}|@`)

// retryPublicAttrs は、属性の名前のうち schema の属性の名前の形でないものと、識別子を含むものを伏せます（公開される
// ログに出す）。
func retryPublicAttrs(attrs []string) []string {
	out := make([]string, 0, len(attrs))
	for _, a := range attrs {
		if !attrPattern.MatchString(a) || retryIdentifier.MatchString(a) {
			a = "<伏せた属性>"
		}
		out = append(out, a)
	}

	return out
}

// retryChangedAttrs は、before と after で値の違う最上位の属性の名前を、名前の順に返します。
func retryChangedAttrs(before, after map[string]any) []string {
	var attrs []string
	for k := range before {
		if v, ok := after[k]; !ok || !reflect.DeepEqual(before[k], v) {
			attrs = append(attrs, k)
		}
	}
	for k := range after {
		if _, ok := before[k]; !ok {
			attrs = append(attrs, k)
		}
	}
	slices.Sort(attrs)

	return attrs
}

// retryCopyDrift は、drift の rc が、初回に完了した書き込みの写しか、初回に作成を完了した resource の空の tags の表し方の
// 違いとして許せるものかを返します（ADR-0601 決定17）。
func retryCopyDrift(p1 retryPlan, rc retryChange, attrs []string, ev retryEvidence, state map[string]retryStateResource) bool {
	if rc.Mode != "managed" || rc.actions() != "update" || len(attrs) == 0 || rc.moved() {
		return false
	}
	switch rc.Type {
	case roleType:
		return retryOwnRoleDrift(p1, rc, attrs, ev, state)
	case exclusiveType:
		return retryExclusiveCopyDrift(p1, rc, attrs, ev, state)
	case managedPolicyType:
		return retryPolicyCopyDrift(p1, rc, attrs, ev, state)
	case keyType:
		return retryKeyPolicyCopyDrift(p1, rc, attrs, ev)
	}

	return false
}

// retryOwnRoleDrift は、drift の rc が、初回に完了した IAM の書き込みが role の計算された属性に写っただけのものかを返します。
// tags は、初回に作成を完了した role の空の表し方の違い（retryCreatedTagsDrift）に限る。
func retryOwnRoleDrift(p1 retryPlan, rc retryChange, attrs []string, ev retryEvidence, state map[string]retryStateResource) bool {
	if rc.Mode != "managed" || rc.Type != roleType || rc.actions() != "update" || len(attrs) == 0 || rc.moved() {
		return false
	}
	role, _ := rc.Change.Before["name"].(string)
	if role == "" || rc.Change.After["name"] != role {
		return false
	}
	inline, attached, ok := retryDoneRoleWrites(p1, ev, state, role)
	if !ok {
		return false
	}
	for _, attr := range attrs {
		var explained bool
		switch attr {
		case "inline_policy":
			explained = retryInlineDriftExplained(rc.Change.Before[attr], rc.Change.After[attr], inline)
		case "managed_policy_arns":
			explained = retryAttachDriftExplained(rc.Change.Before[attr], rc.Change.After[attr], attached)
		case "tags":
			explained = retryCreatedTagsDrift(p1, rc, ev)
		}
		if !explained {
			return false
		}
	}

	return true
}

// retryExclusiveCopyDrift は、一覧を排他的に持つ resource（aws_iam_role_policy_attachments_exclusive）の drift の rc が、
// 初回に完了した同じ role への付与の作成が policy_arns に写っただけのものかを返します。ARN を減らさず、1つ以上増え、増えた
// ARN がどれもその付与の ARN であることを求める。
func retryExclusiveCopyDrift(p1 retryPlan, rc retryChange, attrs []string, ev retryEvidence, state map[string]retryStateResource) bool {
	role, _ := rc.Change.Before["role_name"].(string)
	if role == "" || rc.Change.After["role_name"] != role || !slices.Equal(attrs, []string{"policy_arns"}) {
		return false
	}
	before, okB := retryStringSet(rc.Change.Before["policy_arns"])
	after, okA := retryStringSet(rc.Change.After["policy_arns"])
	if !okB || !okA || subsetOf(after, before) {
		return false
	}
	_, attached, ok := retryDoneRoleWrites(p1, ev, state, role)

	return ok && retryAttachDriftExplained(rc.Change.Before["policy_arns"], rc.Change.After["policy_arns"], attached)
}

// retryPolicyCopyDrift は、管理 policy の attachment_count と、空の tags の表し方の違いを照らします。付与の数は、管理外の付与の
// 入れ替わりを数で見分けられないため、0 からの増加に限る（ADR-0601 決定17）。
func retryPolicyCopyDrift(p1 retryPlan, rc retryChange, attrs []string, ev retryEvidence, state map[string]retryStateResource) bool {
	arn, _ := rc.Change.Before["arn"].(string)
	if arn == "" || rc.Change.After["arn"] != arn {
		return false
	}
	for _, attr := range attrs {
		var explained bool
		switch attr {
		case "attachment_count":
			n, ok := retryDoneAttachCount(p1, ev, state, arn)
			explained = ok && retryCreatedHere(p1, ev, rc.Address) && retryCountDriftExplained(rc.Change.Before[attr], rc.Change.After[attr], n)
		case "tags":
			explained = retryCreatedTagsDrift(p1, rc, ev)
		}
		if !explained {
			return false
		}
	}

	return true
}

// retryDoneAttachCount は、初回に作成を完了した arn の付与の付け先の role を、重なりを除いて数えます。完了した付与に更新が
// あるか、付与の role と ARN を2回目の plan の state で照らせなければ false を返す。
func retryDoneAttachCount(p1 retryPlan, ev retryEvidence, state map[string]retryStateResource, arn string) (int, bool) {
	roles := map[any]bool{}
	for _, rc := range p1.ResourceChanges {
		actions := rc.actions()
		if rc.Mode != "managed" || rc.Type != attachmentType || (actions != "create" && actions != "update") || !slices.Contains(ev.Completed, rc.Address) {
			continue
		}
		got, ok := retryDoneAttachARN(p1, ev, rc)
		r := state[rc.Address]
		if actions != "create" || !ok || r.Type != attachmentType || r.Values["role"] != rc.Change.After["role"] || r.Values["policy_arn"] != got {
			return 0, false
		}
		if got == arn {
			roles[rc.Change.After["role"]] = true
		}
	}

	return len(roles), true
}

func retryCountDriftExplained(before, after any, n int) bool {
	b, okB := before.(float64)
	a, okA := after.(float64)

	return okB && okA && n > 0 && b == 0 && a == float64(n)
}

// retryKeyPolicyCopyDrift は、鍵（aws_kms_key）の drift の rc が、初回に完了したその鍵の Key Policy（aws_kms_key_policy）の
// 作成・更新が policy に写っただけのものかを返します。変わった属性は policy だけで、その本文が、完了した Key Policy の
// 初回の plan の変更後の本文と、値として同じであることを求める。
func retryKeyPolicyCopyDrift(p1 retryPlan, rc retryChange, attrs []string, ev retryEvidence) bool {
	id, _ := rc.Change.Before["key_id"].(string)
	arn, _ := rc.Change.Before["arn"].(string)
	doc, ok := rc.Change.After["policy"].(string)
	if id == "" || arn == "" || rc.Change.After["key_id"] != id || rc.Change.After["arn"] != arn || !slices.Equal(attrs, []string{"policy"}) || !ok || !retryJSONObject(doc) {
		return false
	}
	want, ok := retryDoneKeyPolicy(p1, ev, id, arn)

	return ok && canonicalJSON(doc) == want
}

// retryDoneKeyPolicy は、鍵の ID か ARN を指す、初回に完了した Key Policy の変更がちょうど1つで、変更後の本文を JSON の
// object として読めるとき、その本文を正規化して返します。それ以外は false を返す。
func retryDoneKeyPolicy(p1 retryPlan, ev retryEvidence, id, arn string) (string, bool) {
	var docs []string
	for _, rc := range p1.ResourceChanges {
		actions := rc.actions()
		if rc.Mode != "managed" || rc.Type != keyPolicyType || (actions != "create" && actions != "update") || !slices.Contains(ev.Completed, rc.Address) {
			continue
		}
		if key := rc.Change.After["key_id"]; key != id && key != arn {
			continue
		}
		doc, ok := rc.Change.After["policy"].(string)
		if !ok || !retryJSONObject(doc) {
			return "", false
		}
		docs = append(docs, canonicalJSON(doc))
	}
	if len(docs) != 1 {
		return "", false
	}

	return docs[0], true
}

// retryCreatedTagsDrift は、rc の resource の作成が初回に完了し、前後の tags がどちらも空（null か空の map）なら真を返します。
func retryCreatedTagsDrift(p1 retryPlan, rc retryChange, ev retryEvidence) bool {
	return retryCreatedHere(p1, ev, rc.Address) && retryEmptyTags(rc.Change.Before["tags"]) && retryEmptyTags(rc.Change.After["tags"])
}

func retryCreatedHere(p1 retryPlan, ev retryEvidence, address string) bool {
	c, ok := p1.change(address)

	return ok && c.actions() == "create" && slices.Contains(ev.Completed, address)
}

// retryEmptyTags は、tags の値が null か空の map かを返します。
func retryEmptyTags(v any) bool {
	if v == nil {
		return true
	}
	m, ok := v.(map[string]any)

	return ok && len(m) == 0
}

// retryDoneRoleWrites は、初回の plan の作成と更新のうち初回に完了したもの（ev.Completed）から、role への inline policy の
// 名前と変更後の本文（正規化した JSON）と、role への付与の作成の ARN を集めます。付与の role と ARN は初回の plan の値で
// 決め、ARN が初回に決まっていなければ構成の参照が結ぶ管理 policy の、初回の apply の作成の記録（ev.Created）で決める。
// どちらも2回目の plan の state の付与と同じであることを確かめる。完了した書き込みの値をこうして決められなければ false を返す。
func retryDoneRoleWrites(p1 retryPlan, ev retryEvidence, state map[string]retryStateResource, role string) (map[string]string, map[string]bool, bool) {
	w := retryRoleWrites{role: role, inline: map[string]string{}, attached: map[string]bool{}}
	for _, rc := range p1.ResourceChanges {
		actions := rc.actions()
		if rc.Mode != "managed" || (actions != "create" && actions != "update") || !slices.Contains(ev.Completed, rc.Address) {
			continue
		}
		if rc.Change.After["role"] != role {
			continue
		}
		if !w.add(p1, ev, state, rc) {
			return nil, nil, false
		}
	}

	return w.inline, w.attached, true
}

// retryRoleWrites は、role への初回に完了した書き込みの集まりです（retryDoneRoleWrites）。inline は inline policy の名前
// から正規化した変更後の本文へ、attached は付与の作成の ARN の集合。
type retryRoleWrites struct {
	role     string
	inline   map[string]string
	attached map[string]bool
}

// add は、role への初回に完了した作成か更新 rc が、inline policy か付与なら集まりへ足します。値を決められないか、付与が
// 作成でないか2回目の plan の state の付与と違えば false を返す。
func (w retryRoleWrites) add(p1 retryPlan, ev retryEvidence, state map[string]retryStateResource, rc retryChange) bool {
	switch rc.Type {
	case inlinePolicyType:
		name, okName := rc.Change.After["name"].(string)
		doc, okDoc := rc.Change.After["policy"].(string)
		if !okName || !okDoc || name == "" || !retryJSONObject(doc) {
			return false
		}
		w.inline[name] = canonicalJSON(doc)
	case attachmentType:
		arn, ok := retryDoneAttachARN(p1, ev, rc)
		r := state[rc.Address]
		if rc.actions() != "create" || !ok || r.Type != attachmentType || r.Values["role"] != w.role || r.Values["policy_arn"] != arn {
			return false
		}
		w.attached[arn] = true
	}

	return true
}

// retryDoneAttachARN は、初回に完了した付与 rc の ARN を、初回の plan の値か、初回の構成の参照が結ぶ管理 policy の
// 作成の記録から決めます。
func retryDoneAttachARN(p1 retryPlan, ev retryEvidence, rc retryChange) (string, bool) {
	if arn, ok := rc.Change.After["policy_arn"].(string); ok && arn != "" {
		return arn, true
	}
	if !rc.unknownAt("policy_arn") {
		return "", false
	}
	ref, ok := retryPolicyRef(p1, rc.Address, "policy_arn")
	arn := ev.Created[ref]

	return arn, ok && arn != ""
}

// retryJSONObject は、doc が JSON の object として読めるかを返します。
func retryJSONObject(doc string) bool {
	var m map[string]any

	return json.Unmarshal([]byte(doc), &m) == nil && m != nil
}

// retryInlineDriftExplained は、role の inline_policy の before から after への変化が、要素を減らさず、変わった要素が
// どれも初回に完了した inline policy（名前から変更後の本文への対応）と同じ名前・同じ本文かを返します。
func retryInlineDriftExplained(before, after any, done map[string]string) bool {
	b, okB := retryInlineEntries(before)
	a, okA := retryInlineEntries(after)
	if !okB || !okA {
		return false
	}
	for name := range b {
		if _, ok := a[name]; !ok {
			return false
		}
	}
	for name, doc := range a {
		if was, ok := b[name]; ok && was == doc {
			continue
		}
		if want, ok := done[name]; !ok || want != doc {
			return false
		}
	}

	return true
}

// retryInlineEntries は、role の inline_policy の値を、名前から正規化した本文への対応にします。null は空、名前の重複と、
// 要素が name と policy のほかの鍵を持つか本文が JSON の object でない読めない形は false を返す。
func retryInlineEntries(v any) (map[string]string, bool) {
	out := map[string]string{}
	if v == nil {
		return out, true
	}
	items, ok := v.([]any)
	if !ok {
		return nil, false
	}
	for _, it := range items {
		m, ok := it.(map[string]any)
		name, okName := m["name"].(string)
		doc, okDoc := m["policy"].(string)
		if !ok || len(m) != 2 || !okName || !okDoc || name == "" || !retryJSONObject(doc) {
			return nil, false
		}
		if _, dup := out[name]; dup {
			return nil, false
		}
		out[name] = canonicalJSON(doc)
	}

	return out, true
}

// retryAttachDriftExplained は、role の managed_policy_arns の before から after への変化が、ARN を減らさず、増えた ARN が
// どれも初回に完了した付与のものかを返します。
func retryAttachDriftExplained(before, after any, done map[string]bool) bool {
	b, okB := retryStringSet(before)
	a, okA := retryStringSet(after)
	if !okB || !okA {
		return false
	}
	for arn := range b {
		if !a[arn] {
			return false
		}
	}
	for arn := range a {
		if !b[arn] && !done[arn] {
			return false
		}
	}

	return true
}

// retryStringSet は、文字列の配列（null は空）を集合にします。文字列でない要素と空の文字列は false を返す。
func retryStringSet(v any) (map[string]bool, bool) {
	out := map[string]bool{}
	if v == nil {
		return out, true
	}
	items, ok := v.([]any)
	if !ok {
		return nil, false
	}
	for _, it := range items {
		s, ok := it.(string)
		if !ok || s == "" {
			return nil, false
		}
		out[s] = true
	}

	return out, true
}

// retryAllowInEffect は、拒まれた操作のすべてについて、Allow を足した権限の変更が2回目の plan の state で効いていて、
// 要求がどの変更の前の本文にも許されず、2回目に書き込まない変更（ev.Pending に無いもの）の後の本文のどれにも当たりうる
// Deny や評価できない文が無く、Allow を足した変更の後の本文に許されることを確かめます。2回目に書き込まない変更は、どれも
// state で効いていることを確かめる。付与の付与先の ARN は state から引き直して初回と比べ、条件の値を参照から結んだ拒否は、
// その管理 policy の state の ARN が初回の apply の作成の記録と同じであることも確かめる。外れれば理由を返す。
func retryAllowInEffect(state map[string]retryStateResource, ev retryEvidence) string {
	if len(ev.Denials) == 0 {
		return "初回に拒まれた操作がありません"
	}
	grants, effective, reason := retryEffectiveGrants(state, ev)
	if reason != "" {
		return reason
	}
	for _, d := range ev.Denials {
		if reason := retryDenialInEffect(state, ev, grants, effective, d); reason != "" {
			return reason
		}
	}

	return ""
}

// retryEffectiveGrants は、権限の変更を address ごとに返し、2回目に書き込まない変更（ev.Pending に無いもの）が、どれも
// 2回目の plan の state で効いていることを確かめて、それらを2つ目の値で返します。外れれば理由を返す。
func retryEffectiveGrants(state map[string]retryStateResource, ev retryEvidence) (map[string]retryGrant, []retryGrant, string) {
	grants := map[string]retryGrant{}
	var effective []retryGrant
	for _, g := range ev.Grants {
		grants[g.Address] = g
		if slices.Contains(ev.Pending, g.Address) {
			continue
		}
		if reason := retryGrantInEffect(state, g); reason != "" {
			return nil, nil, reason
		}
		effective = append(effective, g)
	}

	return grants, effective, ""
}

// retryDenialInEffect は、拒まれた操作 d について、Allow を足した権限の変更が2回目の plan の state で効いていることを
// 確かめます（retryAllowInEffect）。effective は2回目に書き込まない変更。外れれば理由を返す。
func retryDenialInEffect(state map[string]retryStateResource, ev retryEvidence, grants map[string]retryGrant, effective []retryGrant, d retryDenial) string {
	g, ok := grants[d.Grant]
	if !ok || slices.Contains(ev.Pending, g.Address) {
		return "拒まれた操作への Allow を足した権限の変更の記録がありません"
	}
	if reason := retryTargetKept(state, g, d); reason != "" {
		return reason
	}
	if !retryValueRefKept(state, ev, d) {
		return "条件の値の管理 policy の ARN が、state と初回の apply の記録で違います"
	}
	if reason := retryNotAllowedBefore(ev.Grants, d.Request); reason != "" {
		return reason
	}
	if slices.ContainsFunc(effective, func(e retryGrant) bool { _, ok := policyAllows(e.After, d.Request); return !ok }) {
		return "変更後の policy の許可を評価できません"
	}
	if allowed, ok := policyAllows(g.After, d.Request); !ok || !allowed {
		return "権限の変更が、拒まれた操作への Allow を足したものではありません"
	}

	return ""
}

// retryValueRefKept は、条件の値を参照から結んだ拒否 d について、その管理 policy の state の ARN が、条件の値と初回の
// apply の作成の記録に同じかを返します。参照から結んでいない拒否は真です。
func retryValueRefKept(state map[string]retryStateResource, ev retryEvidence, d retryDenial) bool {
	if d.ValueRef == "" {
		return true
	}
	ref := state[d.ValueRef]
	arn, _ := ref.Values["arn"].(string)

	return ref.Type == managedPolicyType && arn != "" && arn == d.Request.ConditionValue && ev.Created[d.ValueRef] == arn
}

// retryTargetKept は、2回目の plan の state で、付与先の role の ARN が初回と同じであること、または作る role か管理 policy の
// ARN が apply を行う role（g.Role）と同じアカウントのものであることを確かめます。外れれば理由を返す。
func retryTargetKept(state map[string]retryStateResource, g retryGrant, d retryDenial) string {
	switch d.Request.Action {
	case attachAction:
		if arn, reason := retryRoleARN(state, d.TargetRole); reason != "" || d.TargetRole == "" || arn != d.Request.Resource {
			return "付与先の role の ARN が、state と初回に許可を確かめたもので違います"
		}
	case createRoleAction:
		if !retryOwnAccount(state, g.Role, d.Request.Resource, "role") {
			return "作る role の ARN が、state の apply を行う role のアカウントと違います"
		}
	case createPolicyAction:
		if !retryOwnAccount(state, g.Role, d.Request.Resource, "policy") {
			return "作る管理 policy の ARN が、state の apply を行う role のアカウントと違います"
		}
	default:
		return "拒まれた操作の Action を扱えません"
	}

	return ""
}

// retryOwnAccount の kind には role か policy を渡します。
func retryOwnAccount(state map[string]retryStateResource, role, arn, kind string) bool {
	own, reason := retryRoleARN(state, role)
	i := strings.Index(own, ":role/")

	return reason == "" && i >= 0 && strings.HasPrefix(arn, own[:i]+":"+kind+"/")
}

// retryGrantInEffect は、権限の変更 g の後の本文と、その role への適用が、2回目の plan の state にあることを確かめます。
// 外れれば理由を返す。
func retryGrantInEffect(state map[string]retryStateResource, g retryGrant) string {
	if g.Kind == grantInline {
		r := state[g.Address]
		doc, ok := r.Values["policy"].(string)
		if r.Type != inlinePolicyType || r.Values["role"] != g.Role || !ok || canonicalJSON(doc) != canonicalJSON(g.After) {
			return "自分の inline policy が state で初回の plan の変更後の文書と違います"
		}

		return ""
	}
	if g.Kind != grantAttach && g.Kind != grantPolicy {
		return "権限の変更の種類が分かりません"
	}
	p := state[g.Policy]
	doc, ok := p.Values["policy"].(string)
	if p.Type != managedPolicyType || g.PolicyARN == "" || p.Values["arn"] != g.PolicyARN || !ok || canonicalJSON(doc) != canonicalJSON(g.After) {
		return "自分に付ける管理 policy が state で初回の plan の変更後の文書と違います"
	}
	a := state[g.Address]
	if g.Kind == grantAttach && (a.Type != attachmentType || a.Values["role"] != g.Role || a.Values["policy_arn"] != g.PolicyARN) {
		return "自分への管理 policy の付与が state にありません"
	}
	if g.Kind == grantPolicy && len(roleHasPolicy(state, g.Role, g.PolicyARN)) == 0 {
		return "自分への管理 policy の付与が state にありません"
	}

	return ""
}

// retryWritesPending は、2回目の plan の書き込みが、初回の plan の、初回に完了していない作成と更新（ev.Pending）の同じ
// instance・同じ型・同じ操作に限られ、値を初回から保つことを確かめます。import・移動・削除・置換・手放しを許さない。
// 外れれば理由を返す。
func retryWritesPending(p1, p2 retryPlan, ev retryEvidence, state map[string]retryStateResource) string {
	pending := map[string]bool{}
	for _, address := range ev.Pending {
		pending[address] = true
	}
	for _, rc := range p2.ResourceChanges {
		if rc.moved() {
			return "2回目の plan に import か移動があります"
		}
		actions := rc.actions()
		switch {
		case actions == "no-op":
			continue
		case rc.Mode == "data" && actions == "read":
			continue
		}
		rc1, ok := p1.change(rc.Address)
		if !ok || !pending[rc.Address] || rc.Mode != "managed" || rc.Type != rc1.Type || actions != rc1.actions() || (actions != "create" && actions != "update") {
			return "2回目の plan の変更が初回に完了していない作成と更新に限られません"
		}
		if reason := retryValuesKept(p1, ev, state, rc1, rc); reason != "" {
			return reason
		}
	}

	return ""
}

// retryValuesKept は、2回目の plan の変更 rc2 が、初回の plan の同じ instance の変更 rc1 の値を保つことを確かめます。
// 初回に決まっていた値（null と鍵の有無と構造を含む）は同じで、未確定に戻らない。初回に未確定だった最上位の値は、初回の
// 構成の参照が結ぶ管理 policy の、初回の apply の作成の記録と2回目の plan の state の ARN に一致するものに限る。構成に式を
// 持つ位置（書き込みの入力。入れ子の block の中の引数を含む）は2回目に未確定を残さず（retryConfiguredUnknown）、式を
// 持たない位置（provider が決める値）だけが両方で未確定でよい。
// 更新は同じ id を指し、初回に書き換えなかった位置を書き換えない。外れれば理由を返す。
func retryValuesKept(p1 retryPlan, ev retryEvidence, state map[string]retryStateResource, rc1, rc2 retryChange) string {
	u1, ok1 := rc1.Change.AfterUnknown.(map[string]any)
	u2, ok2 := rc2.Change.AfterUnknown.(map[string]any)
	if (!ok1 && rc1.Change.AfterUnknown != nil && rc1.Change.AfterUnknown != false) || (!ok2 && rc2.Change.AfterUnknown != nil && rc2.Change.AfterUnknown != false) {
		return "未確定の値の位置を読めません"
	}
	exprs, _, found := retryConfigResource(p1, rc1.Address)
	if !found {
		return "書き込む resource の構成を初回の plan から読めません"
	}
	keys := unionKeys(rc1.Change.Before, rc1.Change.After, rc2.Change.Before, rc2.Change.After, u1, u2)
	for _, k := range keys {
		expr, configured := exprs[k]
		_, in1 := rc1.Change.After[k]
		_, in2 := rc2.Change.After[k]
		switch unknown1, unknown2 := u1[k] == true, u2[k] == true; {
		case configured && retryConfiguredUnknown(expr, u2[k], false):
			return "2回目の plan に、構成の書き込みの値で決まらないものがあります"
		case unknown1 && unknown2:
		case unknown1:
			if !retryUnknownResolved(p1, ev, state, rc1.Address, k, rc2.Change.After[k]) {
				return "初回に決まっていなかった値を、初回の参照と apply の記録に照らせません"
			}
		case in1 != in2 && !unknown2, !retryValueEqual(rc1.Change.After[k], u1[k], rc2.Change.After[k], u2[k]):
			return "初回に決まっていた値が2回目の plan で変わります"
		}
	}

	return retryUpdateKept(rc1, rc2)
}

// retryUnknownResolved は、初回に未確定だった address の最上位の値 k の2回目の値 got が、初回の構成の参照が結ぶ管理
// policy の、初回の apply の作成の記録と2回目の plan の state の ARN に一致するかを返します。
func retryUnknownResolved(p1 retryPlan, ev retryEvidence, state map[string]retryStateResource, address, k string, got any) bool {
	ref, ok := retryPolicyRef(p1, address, k)
	arn, _ := state[ref].Values["arn"].(string)

	return ok && arn != "" && state[ref].Type == managedPolicyType && ev.Created[ref] == arn && got == arn
}

// retryUpdateKept は、初回の変更 rc1 が更新なら、2回目の変更 rc2 が同じ id を指し、初回に書き換えなかった位置を書き換え
// ないことを確かめます。外れれば理由を返す。
func retryUpdateKept(rc1, rc2 retryChange) string {
	if rc1.actions() != "update" {
		return ""
	}
	if !reflect.DeepEqual(rc1.Change.Before["id"], rc2.Change.Before["id"]) {
		return "2回目の plan の更新の対象が初回と違います"
	}
	changed1, changed2 := map[string]bool{}, map[string]bool{}
	retryChangedPaths(rc1.Change.Before, rc1.Change.After, rc1.Change.AfterUnknown, "", changed1)
	retryChangedPaths(rc2.Change.Before, rc2.Change.After, rc2.Change.AfterUnknown, "", changed2)
	for path := range changed2 {
		if !retryPathCovered(path, changed1) {
			return "2回目の plan の更新が、初回に書き換えなかった位置を書き換えます"
		}
	}

	return ""
}

// retryBlocksUnknown は、block の配列の構成 blocks と未確定の位置 u について、u の各要素の未確定を、どの構成の要素の式とも
// 照らし、どれかで当たるかを返します（retryConfiguredUnknown）。u が配列でないか、要素の数が違えば当たる。
func retryBlocksUnknown(blocks []json.RawMessage, u any) bool {
	items, ok := u.([]any)
	if !ok || len(items) != len(blocks) {
		return true
	}
	for _, item := range items {
		if slices.ContainsFunc(blocks, func(b json.RawMessage) bool { return retryConfiguredUnknown(b, item, true) }) {
			return true
		}
	}

	return false
}

// retryConfiguredUnknown は、構成の式 expr（引数の式か、入れ子の block の引数ごとの式）で書いた位置のうち、未確定の位置 u
// で未確定のものがあるかを返します。block は、配列の要素か、block の中の値として現れたときだけ block と読む（block が
// true）。引数の式（`constant_value` か `references` を持つ object）はその下のどこかが未確定なら当たる。中身の無い object は、
// 配列の要素なら引数を書いていない block、それ以外なら式を書いた引数（関数だけの式も同じ形になる）と区別できないので、
// 未確定が残る限り当たる。block は式を書いた子の鍵だけを辿る。block の配列は set でも順が plan と一致する保証が無いので、
// 要素を添字で対応させず、after の各要素の未確定を、どの構成の要素の式とも照らし、どれかで当たれば当たる。要素の数が違う、
// 形を読めない式、block 全体の未確定は、未確定が残る限り当たる側に倒す。
func retryConfiguredUnknown(expr json.RawMessage, u any, block bool) bool {
	if !retryHasUnknown(u) {
		return false
	}
	var blocks []json.RawMessage
	if json.Unmarshal(expr, &blocks) == nil && blocks != nil {
		return retryBlocksUnknown(blocks, u)
	}
	var object map[string]json.RawMessage
	if json.Unmarshal(expr, &object) != nil || object == nil {
		return true
	}
	_, constant := object["constant_value"]
	_, references := object["references"]
	children, isMap := u.(map[string]any)
	if constant || references || !isMap || (len(object) == 0 && !block) {
		return true
	}
	for k, child := range children {
		if sub, ok := object[k]; ok && retryConfiguredUnknown(sub, child, false) {
			return true
		}
	}

	return false
}

// retryHasUnknown は、未確定の位置 u のどこかに未確定があるかを返します。
func retryHasUnknown(u any) bool {
	switch v := u.(type) {
	case bool:
		return v
	case map[string]any:
		for _, c := range v {
			if retryHasUnknown(c) {
				return true
			}
		}
	case []any:
		for _, c := range v {
			if retryHasUnknown(c) {
				return true
			}
		}
	}

	return false
}

// retryChangedPaths は、before から after への変更の位置を、path（鍵と添字を `/` でつなぎ、鍵の `~` と `/` を `~0` と
// `~1` にしたもの）の集合 into に集めます。未確定の位置と、鍵の有無の違いも変更に数える。配列は添字で対応させ、長さが
// 違えば増えた位置か減った位置の添字を変更にする。型の違う値は、その位置全体を変更にする。
func retryChangedPaths(before, after, unknown any, path string, into map[string]bool) {
	if unknown == true {
		into[path] = true

		return
	}
	b, isBMap := before.(map[string]any)
	a, isAMap := after.(map[string]any)
	if isBMap && isAMap {
		retryChangedMapPaths(b, a, unknown, path, into)

		return
	}
	bl, isBList := before.([]any)
	al, isAList := after.([]any)
	if isBList && isAList {
		retryChangedListPaths(bl, al, unknown, path, into)

		return
	}
	if !reflect.DeepEqual(before, after) || retryHasUnknown(unknown) {
		into[path] = true
	}
}

// retryChangedMapPaths は、object の before から after への変更の位置を into に集めます（retryChangedPaths）。鍵の有無の
// 違いは、その鍵が未確定でなければ変更にする。
func retryChangedMapPaths(b, a map[string]any, unknown any, path string, into map[string]bool) {
	escape := strings.NewReplacer("~", "~0", "/", "~1")
	um, _ := unknown.(map[string]any)
	for _, k := range unionKeys(b, a, um) {
		child := path + "/" + escape.Replace(k)
		_, inB := b[k]
		_, inA := a[k]
		if inB != inA && unknownChild(unknown, k) != true {
			into[child] = true

			continue
		}
		retryChangedPaths(b[k], a[k], unknownChild(unknown, k), child, into)
	}
}

// retryChangedListPaths は、配列の before から after への変更の位置を into に集めます（retryChangedPaths）。共通の長さは
// 添字ごとに比べ、増えた位置と減った位置はそれぞれの添字を変更にする。
func retryChangedListPaths(bl, al []any, unknown any, path string, into map[string]bool) {
	common := min(len(bl), len(al))
	after := al[:common]
	for i, b := range bl[:common] {
		retryChangedPaths(b, after[i], unknownItem(unknown, i), path+"/"+strconv.Itoa(i), into)
	}
	for i := common; i < max(len(bl), len(al)); i++ {
		into[path+"/"+strconv.Itoa(i)] = true
	}
}

// retryPathCovered は、path か、その祖先の位置が changed にあるかを返します。
func retryPathCovered(path string, changed map[string]bool) bool {
	for {
		if changed[path] {
			return true
		}
		i := strings.LastIndexByte(path, '/')
		if i < 0 {
			return false
		}
		path = path[:i]
	}
}

// retryValueEqual は、初回の値 a1（未確定の位置 u1）と2回目の値 a2（u2）が同じかを返します。未確定は両方で同じ位置に
// あるときだけ同じとし、入れ子の object は値と未確定の位置の両方の鍵を、鍵の有無を含めて比べ、配列は要素ごとに比べる。
func retryValueEqual(a1, u1, a2, u2 any) bool {
	if u1 == true || u2 == true {
		return u1 == true && u2 == true
	}
	switch v1 := a1.(type) {
	case map[string]any:
		v2, ok := a2.(map[string]any)

		return ok && retryMapEqual(v1, u1, v2, u2)
	case []any:
		v2, ok := a2.([]any)

		return ok && retryListEqual(v1, u1, v2, u2)
	default:
		return reflect.DeepEqual(a1, a2) && !retryHasUnknown(u1) && !retryHasUnknown(u2)
	}
}

// retryMapEqual は、object の v1（未確定の位置 u1）と v2（u2）が同じかを返します（retryValueEqual）。値と未確定の位置の
// 両方の鍵を、鍵の有無を含めて比べる。
func retryMapEqual(v1 map[string]any, u1 any, v2 map[string]any, u2 any) bool {
	m1, _ := u1.(map[string]any)
	m2, _ := u2.(map[string]any)
	for _, k := range unionKeys(v1, v2, m1, m2) {
		c1, c2 := unknownChild(u1, k), unknownChild(u2, k)
		_, in1 := v1[k]
		_, in2 := v2[k]
		if (in1 != in2 && c1 != true && c2 != true) || !retryValueEqual(v1[k], c1, v2[k], c2) {
			return false
		}
	}

	return true
}

// retryListEqual は、配列の v1（未確定の位置 u1）と v2（u2）が、同じ長さで要素ごとに同じかを返します（retryValueEqual）。
func retryListEqual(v1 []any, u1 any, v2 []any, u2 any) bool {
	if len(v1) != len(v2) {
		return false
	}
	for i := range v1 {
		if !retryValueEqual(v1[i], unknownItem(u1, i), v2[i], unknownItem(u2, i)) {
			return false
		}
	}

	return true
}

// unknownChild は、未確定の位置 u の、object の鍵 k の位置を返します。
func unknownChild(u any, k string) any {
	if m, ok := u.(map[string]any); ok {
		return m[k]
	}

	return nil
}

// unknownItem は、未確定の位置 u の、配列の i 番目の位置を返します。
func unknownItem(u any, i int) any {
	if l, ok := u.([]any); ok && i < len(l) {
		return l[i]
	}

	return nil
}

// unionKeys は、object の鍵の和を順に並べて返します。
func unionKeys(objects ...map[string]any) []string {
	keys := map[string]bool{}
	for _, m := range objects {
		for k := range m {
			keys[k] = true
		}
	}

	return slices.Sorted(maps.Keys(keys))
}

func retryRoleARN(state map[string]retryStateResource, role string) (string, string) {
	var arns []string
	for _, r := range state {
		if r.Mode == "managed" && r.Type == roleType && r.Values["name"] == role {
			if arn, ok := r.Values["arn"].(string); ok && arn != "" {
				arns = append(arns, arn)
			}
		}
	}
	if len(arns) != 1 {
		return "", "role の ARN を state から1つに決められません"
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

// policyAllows は、identity-based policy の文書が、要求 req を Allow するかを返します。2つ目の値は評価できたかで、
// NotAction・NotResource、policy の変数、要求の条件の鍵以外の条件の鍵、否定や集合の演算子を持つ文と、要求に当たりうる
// Deny の文があれば評価できないとする。Action と Resource が要求に当たらない文の条件は読まない。文書が空なら許さない。
func policyAllows(doc string, req retryRequest) (bool, bool) {
	if strings.TrimSpace(doc) == "" {
		return false, true
	}
	statements, ok := policyStatements(doc)
	if !ok {
		return false, false
	}
	indeterminate, allowed := false, false
	for _, st := range statements {
		match, determinate, ok := statementAllows(st, req)
		if !ok {
			return false, false
		}
		indeterminate = indeterminate || !determinate
		allowed = allowed || match
	}
	if indeterminate {
		return false, false
	}

	return allowed, true
}

// policyStatements は、policy の文書の Statement を、文の配列（1つの文の object は1要素の配列）で返します。読めなければ
// false。
func policyStatements(doc string) ([]map[string]json.RawMessage, bool) {
	var parsed struct {
		Statement json.RawMessage `json:"Statement"`
	}
	if err := json.Unmarshal([]byte(doc), &parsed); err != nil {
		return nil, false
	}
	var statements []map[string]json.RawMessage
	if err := json.Unmarshal(parsed.Statement, &statements); err == nil {
		return statements, true
	}
	var one map[string]json.RawMessage
	if err := json.Unmarshal(parsed.Statement, &one); err != nil {
		return nil, false
	}

	return []map[string]json.RawMessage{one}, true
}

// statementAllows は、文 st が要求 req を Allow するか（match）と、評価できたか（determinate）を返します（policyAllows）。
// 要求に当たりうる Deny は、条件を読まずに評価できないとする（許可を確定させない側）。Effect・Action・Resource を読めなければ
// ok が偽です。
func statementAllows(st map[string]json.RawMessage, req retryRequest) (match, determinate, ok bool) {
	var effect string
	if json.Unmarshal(st["Effect"], &effect) != nil || (effect != "Allow" && effect != "Deny") {
		return false, false, false
	}
	if st["NotAction"] != nil || st["NotResource"] != nil {
		return false, false, true
	}
	actions, ok1 := stringOrList(st["Action"])
	resources, ok2 := stringOrList(st["Resource"])
	if !ok1 || !ok2 {
		return false, false, false
	}
	if slices.ContainsFunc(append(slices.Clone(actions), resources...), func(v string) bool { return strings.Contains(v, "${") }) {
		return false, false, true
	}
	if !statementTargets(actions, resources, req) {
		return false, true, true
	}
	if effect == "Deny" {
		return false, false, true
	}
	match, determinate = conditionAllows(st["Condition"], req)

	return match && determinate, determinate, true
}

// statementTargets は、文の Action と Resource のどちらにも、要求 req の操作と resource に当たる値があるかを返します。
func statementTargets(actions, resources []string, req retryRequest) bool {
	return slices.ContainsFunc(actions, func(a string) bool { return iamGlob(strings.ToLower(a), strings.ToLower(req.Action)) }) &&
		slices.ContainsFunc(resources, func(r string) bool { return iamGlob(r, req.Resource) })
}

// conditionAllows は、文の Condition が要求 req の条件の値で満たされるかを返します。評価できない形なら2つ目が false。
func conditionAllows(raw json.RawMessage, req retryRequest) (bool, bool) {
	if raw == nil {
		return true, true
	}
	if req.ConditionKey == "" {
		return false, false
	}
	var cond map[string]map[string]json.RawMessage
	if err := json.Unmarshal(raw, &cond); err != nil {
		return false, false
	}
	for op, keys := range cond {
		if match, ok := conditionOpAllows(op, keys, req); !match || !ok {
			return match, ok
		}
	}

	return true, true
}

// conditionOpAllows は、条件の演算子 op の鍵と値 keys が、要求 req の条件の値で満たされるかを返します（conditionAllows）。
// 評価できない演算子・鍵・値なら2つ目が false。
func conditionOpAllows(op string, keys map[string]json.RawMessage, req retryRequest) (bool, bool) {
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
		if req.ConditionKey == "" || !strings.EqualFold(key, req.ConditionKey) {
			return false, false
		}
		values, ok := stringOrList(value)
		if !ok {
			return false, false
		}
		hit, ok := conditionValuesHit(values, glob, req.ConditionValue)
		if !ok || !hit {
			return false, ok
		}
	}

	return true, true
}

// conditionValuesHit は、条件の値 values のどれかが、要求の条件の値 want に当たるかを返します。glob なら wildcard で照らす。
// policy の変数を含む値があれば2つ目が false。
func conditionValuesHit(values []string, glob bool, want string) (bool, bool) {
	hit := false
	for _, v := range values {
		if strings.Contains(v, "${") {
			return false, false
		}
		if (glob && iamGlob(v, want)) || (!glob && v == want) {
			hit = true
		}
	}

	return hit, true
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
