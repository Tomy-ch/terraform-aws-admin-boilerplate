package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strconv"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// request は、受付の判定と merge の直前の照合の入力。
type request struct {
	branch string // admin のデプロイブランチ
	owner  string // 回復の承認を起動してよい所有者
	pr     int
	head   string
	base   string // gate だけ: 起動の event の base の sha
	since  string // merge-check だけ: M4 で状態を絞らずに読む run の作成の下限（RFC 3339）
}

// gate は、admin 宛の Pull Request の受付を判定します（L1・L2・L3・L1′・L4）。成功のときだけ評価した組を返す。
func gate(a api, r request) (verdict, error) {
	t, err := tip(a, r.branch)
	if err != nil {
		return verdict{}, err
	}
	if r.base != t {
		return verdict{}, xerrors.Wrapf(errLock, "L1: 起動の base %s が、今の %s の先頭 %s と違います。新しい検査から始め直してください", r.base, r.branch, t)
	}
	mode, at, err := applyState(a, r, t)
	if err != nil {
		return verdict{}, err
	}
	if err := soleOpen(a, r.branch, r.pr, r.head); err != nil {
		return verdict{}, xerrors.Wrap(err, "L3")
	}
	again, err := tip(a, r.branch)
	if err != nil {
		return verdict{}, err
	}
	if again != t {
		return verdict{}, xerrors.Wrapf(errLock, "L1′: 判定の間に %s の先頭が %s から %s へ進みました", r.branch, t, again)
	}
	return verdict{PR: r.pr, HeadSHA: r.head, BaseSHA: t, attemptRef: at.attemptRef, Mode: mode}, nil
}

// applyState は、base の apply の最新の attempt から、通常の受付か回復の受付かを決めます（L2）。
func applyState(a api, r request, base string) (string, applyAttempt, error) {
	at, err := latestApply(a, r.branch, base)
	if err != nil {
		return "", applyAttempt{}, xerrors.Wrap(err, "L2")
	}
	switch {
	case !at.Completed:
		return "", applyAttempt{}, xerrors.Wrapf(errLock, "L2: %s の apply（run %d・attempt %d）が終わっていません", base, at.RunID, at.Attempt)
	case at.Successful:
		return "normal", at, nil
	}
	ok, err := recoveryApproved(a, r.owner, at, base, r.pr, r.head)
	if err != nil {
		return "", applyAttempt{}, xerrors.Wrap(err, "L2")
	}
	if !ok {
		return "", applyAttempt{}, xerrors.Wrapf(errLock, "L2: %s の apply（run %d・attempt %d）が成功していません。同じ commit の再試行の成功か、所有者の回復の承認を待ちます", base, at.RunID, at.Attempt)
	}
	return "recovery", at, nil
}

// mergeCheck は、merge の直前に、受付で評価した組が今も成り立つかを照らします（M1〜M5）。
func mergeCheck(a api, r request) (verdict, error) {
	var p pull
	if err := a.one("/pulls/"+strconv.Itoa(r.pr), &p); err != nil {
		return verdict{}, err
	}
	if p.State != "open" || p.Draft == nil || *p.Draft || p.Base.Ref != r.branch || p.Head.SHA != r.head {
		return verdict{}, xerrors.Wrapf(errLock, "M1: #%d が、%s を宛先にする open で draft でない、head %s の Pull Request ではありません", r.pr, r.branch, r.head)
	}
	v, err := gateVerdict(a, r)
	if err != nil {
		return verdict{}, err
	}
	if v.PR != r.pr || v.HeadSHA != r.head {
		return verdict{}, xerrors.Wrapf(errLock, "M1: 受付の組（#%d、head %s）が、照らす Pull Request と違います", v.PR, v.HeadSHA)
	}
	t, err := tip(a, r.branch)
	if err != nil {
		return verdict{}, err
	}
	if t != v.BaseSHA {
		return verdict{}, xerrors.Wrapf(errLock, "M2: 受付の後に %s の先頭が %s から %s へ進みました", r.branch, v.BaseSHA, t)
	}
	if err := sameAttempt(a, r, v); err != nil {
		return verdict{}, err
	}
	if err := noActiveApply(a, r.since); err != nil {
		return verdict{}, xerrors.Wrap(err, "M4")
	}
	if err := soleOpen(a, r.branch, r.pr, r.head); err != nil {
		return verdict{}, xerrors.Wrap(err, "M5")
	}
	return v, nil
}

// sameAttempt は、受付で評価した apply の attempt が今も最新で、受付と同じ状態であることを確かめます（M3）。
func sameAttempt(a api, r request, v verdict) error {
	at, err := latestApply(a, r.branch, v.BaseSHA)
	if err != nil {
		return xerrors.Wrap(err, "M3")
	}
	if at.RunID != v.RunID || at.Attempt != v.Attempt || at.HeadSHA != v.attemptRef.HeadSHA {
		return xerrors.Wrapf(errLock, "M3: 最新の apply は run %d・attempt %d で、受付で評価した run %d・attempt %d と違います", at.RunID, at.Attempt, v.RunID, v.Attempt)
	}
	switch v.Mode {
	case "normal":
		if !at.Completed || !at.Successful {
			return xerrors.Wrapf(errLock, "M3: 受付で評価した apply（run %d・attempt %d）が成功ではありません", at.RunID, at.Attempt)
		}
	case "recovery":
		if !at.Completed || at.Successful {
			return xerrors.Wrapf(errLock, "M3: 回復の受付で評価した apply（run %d・attempt %d）の状態が変わりました", at.RunID, at.Attempt)
		}
		ok, err := recoveryApproved(a, r.owner, at, v.BaseSHA, r.pr, r.head)
		if err != nil {
			return xerrors.Wrap(err, "M3")
		}
		if !ok {
			return xerrors.Wrapf(errLock, "M3: 回復の承認が見つかりません")
		}
	default:
		return xerrors.Wrapf(errLock, "M3: 受付の mode %q を読めません", v.Mode)
	}
	return nil
}

// gateVerdict は、head の sha の gate の run のうち最も新しいものの最新の attempt で、受付の job が成功していれば、その attempt
// の artifact から受付の組を読みます。
func gateVerdict(a api, r request) (verdict, error) {
	rs, err := runs(a, gateWorkflow, url.Values{"event": {"pull_request"}, "head_sha": {r.head}})
	if err != nil {
		return verdict{}, err
	}
	var last *workflowRun
	for i := range rs {
		if rs[i].HeadSHA != r.head || rs[i].Event != "pull_request" || rs[i].RunNumber < 1 {
			return verdict{}, xerrors.Wrapf(errAPI, "head %s の受付の run %d の記録が問いと合いません", r.head, rs[i].ID)
		}
		if last == nil || rs[i].RunNumber > last.RunNumber {
			last = &rs[i]
		}
	}
	if last == nil || last.RunAttempt < 1 {
		return verdict{}, xerrors.Wrapf(errLock, "M1: head %s の受付の run がありません", r.head)
	}
	ok, err := jobSucceeded(a, last.ID, last.RunAttempt, gateJob)
	if err != nil {
		return verdict{}, err
	}
	if !ok {
		return verdict{}, xerrors.Wrapf(errLock, "M1: 受付の run %d・attempt %d の %s が成功していません", last.ID, last.RunAttempt, gateJob)
	}
	return readArtifact(a, last.ID, last.RunAttempt)
}

// jobSucceeded は、run の attempt で、name の job が success であるかを返します。name の job が2つ以上在るか、その attempt
// が問いと違えば、どれが対象かを決められないので読めない誤りにする（承認で置き換えられる不成功と区別する）。
func jobSucceeded(a api, runID int64, attempt int, name string) (bool, error) {
	var p jobsPage
	path := fmt.Sprintf("/actions/runs/%d/attempts/%d/jobs?per_page=100", runID, attempt)
	if err := a.one(path, &p); err != nil {
		return false, err
	}
	if p.TotalCount == nil || p.Jobs == nil || *p.TotalCount != len(*p.Jobs) {
		return false, xerrors.Wrapf(errAPI, "%s の job を読み切れません", path)
	}
	n, ok := 0, false
	for _, j := range *p.Jobs {
		if j.Name == "" || j.RunAttempt < 1 || j.Status == "" || (j.Status == "completed" && j.Conclusion == "") {
			return false, xerrors.Wrapf(errAPI, "%s の job の記録が欠けています", path)
		}
		if j.Name == name {
			if j.RunAttempt != attempt {
				return false, xerrors.Wrapf(errAPI, "%s の %s の attempt が %d です", path, name, j.RunAttempt)
			}
			n++
			ok = j.Status == "completed" && j.Conclusion == "success"
		}
	}
	if n > 1 {
		return false, xerrors.Wrapf(errAPI, "%s に %s が %d 件あります", path, name, n)
	}
	return n == 1 && ok, nil
}

// readArtifact は、run の attempt の受付の artifact を1つだけ読み、中の組を decode します。
func readArtifact(a api, runID int64, attempt int) (verdict, error) {
	name := artifactPrefix + strconv.Itoa(attempt)
	var list struct {
		TotalCount *int `json:"total_count"`
		Artifacts  *[]struct {
			ID          int64  `json:"id"`
			Name        string `json:"name"`
			Expired     *bool  `json:"expired"`
			WorkflowRun *struct {
				ID int64 `json:"id"`
			} `json:"workflow_run"`
		} `json:"artifacts"`
	}
	if err := a.one(fmt.Sprintf("/actions/runs/%d/artifacts?%s", runID, url.Values{"name": {name}, "per_page": {"100"}}.Encode()), &list); err != nil {
		return verdict{}, err
	}
	if list.TotalCount == nil || list.Artifacts == nil || *list.TotalCount != len(*list.Artifacts) {
		return verdict{}, xerrors.Wrapf(errAPI, "run %d の artifact の一覧を読み切れません", runID)
	}
	if len(*list.Artifacts) != 1 {
		return verdict{}, xerrors.Wrapf(errLock, "M1: run %d の artifact %s がちょうど1つではありません（%d 件）", runID, name, len(*list.Artifacts))
	}
	art := (*list.Artifacts)[0]
	if art.ID < 1 || art.Name == "" || art.Expired == nil || art.WorkflowRun == nil || art.WorkflowRun.ID < 1 {
		return verdict{}, xerrors.Wrapf(errAPI, "run %d の artifact %s の記録が欠けています", runID, name)
	}
	if art.Name != name || *art.Expired || art.WorkflowRun.ID != runID {
		return verdict{}, xerrors.Wrapf(errLock, "M1: run %d の artifact %s を使えません（期限切れか、別の run のもの）", runID, name)
	}
	body, err := a.raw(fmt.Sprintf("/actions/artifacts/%d/zip", art.ID))
	if err != nil {
		return verdict{}, err
	}
	return decodeArtifact(body)
}

// decodeArtifact は、artifact の zip から受付の組を読みます。ファイルはちょうど1つ、名前は lockFile。
func decodeArtifact(body []byte) (verdict, error) {
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return verdict{}, xerrors.Wrapf(errAPI, "artifact の zip を読めません: %v", err)
	}
	if len(zr.File) != 1 || zr.File[0].Name != lockFile {
		return verdict{}, xerrors.Wrapf(errLock, "artifact に %s だけが在るのではありません", lockFile)
	}
	f, err := zr.File[0].Open()
	if err != nil {
		return verdict{}, xerrors.Wrapf(errAPI, "%s を開けません: %v", lockFile, err)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, 1<<16))
	if err != nil {
		return verdict{}, xerrors.Wrapf(errAPI, "%s を読めません: %v", lockFile, err)
	}
	var v verdict
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		return verdict{}, xerrors.Wrapf(errLock, "%s の形が違います: %v", lockFile, err)
	}
	if v.PR < 1 || !fullSHA.MatchString(v.HeadSHA) || !fullSHA.MatchString(v.BaseSHA) || v.RunID < 1 || v.Attempt < 1 || v.attemptRef.HeadSHA != v.BaseSHA {
		return verdict{}, xerrors.Wrapf(errLock, "%s の値が欠けているか、apply の sha が base と違います", lockFile)
	}
	return v, nil
}
