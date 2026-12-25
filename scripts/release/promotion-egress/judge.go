package main

import (
	"fmt"
	"slices"

	"scripts/lib/cientry"
	"scripts/lib/egressdecl"
	"scripts/lib/xerrors"
)

// root の証拠の状態。行 `promotion-egress: <root> <state> ...` と GITHUB_OUTPUT の値に、この字面のまま出す。
const (
	stateSuccess    = "success"     // 完了した最新の attempt に、その root の apply の job がちょうど1つ在って success
	stateNotSuccess = "not-success" // 完了した最新の attempt に、その root の apply の job がちょうど1つ在って success でない
	stateRunning    = "running"     // 最新の attempt が未完了（job は読まない）
	stateAbsent     = "absent"      // 完了した最新の attempt の job の一覧に、その root の apply の job が無い
)

// root に課した条件。
const (
	ruleA       = "A"                // 要る宛先を通す
	ruleAB      = "A+B"              // 加えて、基準の木の job の許可を減らさない
	ruleSuccess = "success-required" // 基準の木が受付を起動する形でないので、成功を要る
	ruleNone    = "-"                // 判定に進まなかった
)

var (
	errAllowA    = xerrors.New("head の木の job の許可が、基準の木がその root に要る宛先を通しません")
	errAllowB    = xerrors.New("apply の成功を確かめられない root で、head の木が基準の木の job の許可を減らしています")
	errAuditB    = xerrors.New("apply の成功を確かめられない root で、基準の木の audit の job を head の木が block にしています")
	errNotWired  = xerrors.New("基準の木が受付を起動する形でなく、両 root の apply の成功を確かめられません")
	errMergeTree = xerrors.New("基準の先頭と head の merge の結果の木が、head の木と一致しません")
	errJobAbsent = xerrors.New("完了した apply の attempt に、root の apply の job がありません")
)

// rejects は、読み切ったうえで受け付けないことを表す誤り（終了コード 1）。
var rejects = []error{errAllowA, errAllowB, errAuditB, errNotWired, errMergeTree, errNotSole}

// isReject は、err が受け付けない理由だけから成るかを返します。結合した誤りは、そのすべてが受け付けない理由のときだけ真。
func isReject(err error) bool {
	for e := err; e != nil; {
		if j, ok := e.(interface{ Unwrap() []error }); ok {
			members := j.Unwrap()
			return len(members) > 0 && !slices.ContainsFunc(members, func(m error) bool { return !isReject(m) })
		}
		if slices.Contains(rejects, e) {
			return true
		}
		u, ok := e.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		e = u.Unwrap()
	}
	return false
}

// rootKinds は、env の2つの root を判定する順。
var rootKinds = []cientry.Root{cientry.RootIdentity, cientry.RootWorkload}

// allowance は job 1つの実効の許可（宛先のドメイン）と、audit（遮断しない）か。
type allowance struct {
	hosts []string
	audit bool
}

// applyJob は、root の apply の入口を run: で実行するただ1つの job。name は REST の job の一覧に現れる名前。
type applyJob struct {
	workflow string
	id       string
	name     string
}

// rootFacts は、1つの木から読んだ root 1つの事実。required は基準の木でだけ読む。
type rootFacts struct {
	dir      string
	runners  []string
	apply    applyJob
	required []string
}

// treeFacts は、1つの木から読んだ判定の材料。wired は基準の木でだけ読む。
type treeFacts struct {
	roots   map[cientry.Root]rootFacts
	allowed map[string]allowance
	wired   bool
}

// evidence は、先頭への push の apply の唯一の run の最新の attempt と、root ごとの証拠の状態。
type evidence struct {
	tip     string
	run     int64
	attempt int
	status  string
	roots   map[cientry.Root]string
}

// rootVerdict は、root 1つの判定の記録。reasons が空でなければ受け付けない。
type rootVerdict struct {
	kind    cientry.Root
	dir     string
	state   string
	rule    string
	jobs    int
	hosts   int
	reasons []string
}

// judge は、基準の木と候補の木と証拠から、root ごとに条件を判定します。network を持たない。
//
// 完了した attempt にどちらかの root の apply の job が無ければ失敗とする。基準の木が受付を起動する形でなければ、両 root の
// 成功を要る。そうでなければ、root ごとに条件A（conditionA）を課し、成功でない root には条件B（conditionB）も課す。
func judge(base, cand treeFacts, ev evidence) ([]rootVerdict, error) {
	vs := make([]rootVerdict, 0, len(rootKinds))
	for _, k := range rootKinds {
		vs = append(vs, rootVerdict{kind: k, dir: base.roots[k].dir, state: ev.roots[k], rule: ruleNone,
			jobs: len(cand.roots[k].runners), hosts: len(base.roots[k].required)})
	}
	for i, v := range vs {
		if v.state == stateAbsent {
			vs[i].reasons = append(vs[i].reasons, fmt.Sprintf("apply の run %d・attempt %d の job の一覧に %s がありません", ev.run, ev.attempt, base.roots[v.kind].apply.name))
		}
	}
	if slices.ContainsFunc(vs, func(v rootVerdict) bool { return v.state == stateAbsent }) {
		return vs, xerrors.Wrapf(errJobAbsent, "apply の run %d・attempt %d", ev.run, ev.attempt)
	}
	var errs []error
	for i := range vs {
		v := &vs[i]
		v.rule = ruleA
		if !base.wired && v.state != stateSuccess {
			v.rule = ruleSuccess
			v.reasons = append(v.reasons, fmt.Sprintf("基準の木が受付を起動する形でなく、apply の証拠が %s です", v.state))
			errs = append(errs, xerrors.Wrapf(errNotWired, rootErrFormat, v.dir, v.state))
			continue
		}
		reasons, err := conditionA(base, cand, v.kind)
		v.reasons = append(v.reasons, reasons...)
		errs = append(errs, err)
		if v.state != stateSuccess {
			v.rule = ruleAB
			reasons, err := conditionB(base, cand, v.kind)
			v.reasons = append(v.reasons, reasons...)
			errs = append(errs, err)
		}
	}
	return vs, xerrors.Join(errs...)
}

// rootErrFormat は、判定した root のディレクトリと、拒んだ相手（job か状態）を添える形。
const rootErrFormat = "%s: %s"

// conditionA は、候補の木で root を実行する job のうち block の job が、基準の木がその root に要る宛先をすべて通すかを判定し、
// 通さない job と宛先を名指す理由を返します。
func conditionA(base, cand treeFacts, k cientry.Root) ([]string, error) {
	var reasons []string
	for _, job := range cand.roots[k].runners {
		a := cand.allowed[job]
		if a.audit {
			continue
		}
		for _, h := range base.roots[k].required {
			if !egressdecl.Covers(a.hosts, h) {
				reasons = append(reasons, fmt.Sprintf("%s が %s を通しません（条件A: 基準の木がこの root に要る宛先）", job, h))
			}
		}
	}
	if len(reasons) > 0 {
		return reasons, xerrors.Wrapf(errAllowA, "%s: %d 件", base.roots[k].dir, len(reasons))
	}
	return nil, nil
}

// conditionB は、候補の木で root を実行する block の job が、基準の木の許可を減らしていないかを判定します。基準の木でも同じ
// root を実行する job は、基準のその job の許可と比べる。そうでない job（改名・追加・別の root だけを実行していた job）は、
// 基準の木でその root を実行するすべての job の許可の和と比べる。比べる相手（同じ名前の job か、和を取る job）のどれかが
// audit なら、block の job を拒む。
// 比べるのは宛先のドメインだけで、基準の要素（ワイルドカードを含む）を候補の許可が Covers で通すかを見る。
func conditionB(base, cand treeFacts, k cientry.Root) ([]string, error) {
	var reasons []string
	var errs []error
	refs := base.roots[k].runners
	for _, job := range cand.roots[k].runners {
		a := cand.allowed[job]
		if a.audit {
			continue
		}
		compared := refs
		if slices.Contains(refs, job) {
			compared = []string{job}
		}
		ref, refAudit := unionAllowed(base, compared)
		if refAudit {
			reasons = append(reasons, fmt.Sprintf("%s が block です（条件B: 基準の木の %v に audit の job があります）", job, compared))
			errs = append(errs, xerrors.Wrapf(errAuditB, rootErrFormat, base.roots[k].dir, job))
		}
		for _, h := range ref {
			if !egressdecl.Covers(a.hosts, h) {
				reasons = append(reasons, fmt.Sprintf("%s が %s を通しません（条件B: 基準の木の %v の許可）", job, h, compared))
				errs = append(errs, xerrors.Wrapf(errAllowB, rootErrFormat, base.roots[k].dir, job))
			}
		}
	}
	return reasons, xerrors.Join(errs...)
}

// unionAllowed は、基準の木の jobs の許可の宛先の和を、重ねずに現れた順で返します。audit は、jobs のどれかが audit であること。
func unionAllowed(base treeFacts, jobs []string) ([]string, bool) {
	var hosts []string
	audit := false
	for _, r := range jobs {
		prev := base.allowed[r]
		audit = audit || prev.audit
		for _, h := range prev.hosts {
			if !slices.Contains(hosts, h) {
				hosts = append(hosts, h)
			}
		}
	}
	return hosts, audit
}
