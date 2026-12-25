package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"html"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"scripts/lib/bootstrapclose"
	"scripts/lib/branchdecl"
	"scripts/lib/checksdecl"
	"scripts/lib/cientry"
	"scripts/lib/policyresult"
	"scripts/lib/tfoutput"
	"scripts/lib/toolrun"
	"scripts/lib/workdir"
	"scripts/lib/xerrors"
)

// CI の plan と apply の入口の段（ci.mk の CI_PLAN と CI_APPLY）。段ごとに起動する道具は ADR-0702 決定3・24 に従い、
// 下に並べる。段の間の値は state のファイル（所有者だけが読める）が運ぶ。
//
//	ci-prepare は aws だけを起動し、init の値・出力の Bucket・key を求め、全文の1行目を書く。
//	ci-init は terraform init、ci-plan は terraform plan と show、ci-apply は terraform apply を起動する。init・plan・apply は
//	`-json` の stream を全文に書き、show は人の読む差分を全文に足す。
//	ci-policy は conftest を起動し、plan に入口の名前空間の Policy を掛ける。
//	ci-permissions は bootstrap-check を起動し、identity root の plan の CI の role の文書を、bootstrap の手順書の
//	permissions と同じ表で simulate にかける。管理アカウントの identity root の plan の入口でだけ要る段で、要るかは
//	ci-prepare が入口の値から決めて state に残す（permissionsRequired）。
//	ci-bootstrap-close は道具を起動せず、identity root の plan を、管理アカウントの identity root の removed block と
//	メンバーの identity root の import block に照らす（lib/bootstrapclose。ADR-0604 決定6）。identity root の plan の入口と
//	apply の入口で要る段で、要るかは ci-prepare が state に残す（closeRequired）。
//	ci-bootstrap-close-vpc は aws だけを起動し、メンバーの identity root の plan の入口で、その env を手放す removed block が
//	在るとき、集合のすべてのリージョンの既定の VPC を読む（closevpc.go。ADR-0604 決定6）。
//	ci-upload は aws だけを起動し、全文を出力の Bucket に置く。
//	ci-finish は道具を起動せず、job summary と GITHUB_OUTPUT を書いて、state の判定で終わる。
//
// prepare と init が落ちれば、make はそこで止まる（全文はランナーの外に出さない）。それより後の段は make の `-` で
// 続き、前の段の失敗を state で知って何もしない。upload は必ず走り、finish が最後に落とす。全文は公開される
// ログに出さない。ログと job summary へは、終了コード・件数・key・SHA-256・版 ID と、許可の文法に当たる診断の行
// （scripts/lib/publicdiag）だけを出す。aws CLI の stderr も文法に当たる欄だけを出す（ADR-0602 決定13）。
// plan と apply の段の失敗の種類（state の stage）は scripts/aws/apply-revert の revertKinds と skipKinds が読む。
// drift の入口（CI_DRIFT）の段は cidrift.go が持ち、prepare・init・plan・upload はここの段を使う。

const (
	stepCIInit       = "ci-terraform-init"
	stepCIPlanNoLock = "ci-terraform-plan-nolock"
	stepCIPlanLock   = "ci-terraform-plan"
	stepCIShow       = "ci-terraform-show"
	stepCIShowText   = "ci-terraform-show-text"
	stepCIApply      = "ci-terraform-apply"
	stepCIConftest   = "ci-conftest"
	stepCIPutObject  = "s3api-put-object"
	// stepCIPermissions は bootstrap-check の plan-permissions。operand は project と region の2つ。
	stepCIPermissions = "bootstrap-check-plan-permissions"
	// bootstrapCheckBin は、make が build する bootstrap-check の置き場（リポジトリ直下からの相対パス）。
	bootstrapCheckBin = "tmp/bin/bootstrap-check"
	permissionsDetail = "detail.txt"
	// permissionsEnv は、権限の段が要る env。bootstrap-check の名前は <project>-admin を前提にし、admin を表す共有の宣言は無い。
	permissionsEnv = "admin"

	ciModePlan  = "plan"
	ciModeApply = "apply"

	stagePrepare     = "prepare"
	stageInit        = "init"
	stagePlan        = "plan"
	stagePolicy      = "policy"
	stageApply       = "apply"
	stageUpload      = "upload"
	stagePermissions = "permissions"
	stageClose       = "bootstrap-close"
	stageCloseVPC    = "bootstrap-close-vpc"

	// applyTimeout は、apply を SIGINT で打ち切るまでの時間。apply の job の timeout-minutes（applyJobTimeout）より、
	// init・plan と、打ち切りの後に terraform が state を書いて lock を外し、全文を置くまでの分だけ短くする。job の
	// timeout が先に来ると全文を置けない。
	applyTimeout = 20 * time.Minute
)

var (
	errCIState           = xerrors.New("❌ CI の入口の state を読めません")
	errCIInit            = xerrors.New("❌ init が失敗しました。全文はランナーの外に出しません")
	errCIHeader          = xerrors.New("❌ plan した commit の行を読めません")
	errCIPolicy          = xerrors.New("❌ Policy を通りません（理由は上の行）")
	errCIUpload          = xerrors.New("❌ 全文を出力の Bucket に置けません")
	errCIUnfinish        = xerrors.New("❌ 終わっていない段があります")
	errCINotEstablished  = xerrors.New("❌ 失敗した段が判定まで届いていません（道具を起動できない、値を決められないなど）")
	errCIFailed          = xerrors.New("❌ 全文は上の key にあります")
	errCIPermissions     = xerrors.New("❌ CI の role の権限が表と一致しません（理由は上の行）")
	errCIPermissionsRun  = xerrors.New("❌ CI の role の権限を評価できません（理由は上の行）")
	errPermissionsDetail = xerrors.New("bootstrap-check の aws の error の文を全文へ足せません")
	errCIOutput          = xerrors.New("❌ job summary か GITHUB_OUTPUT に書けません")
)

// ciState は、段の間で運ぶ値です。アカウント ID を含むので、所有者だけが読める権限で書きます。
type ciState struct {
	Mode        string   `json:"mode"`
	Project     string   `json:"project"`
	Root        string   `json:"root"`
	Dir         string   `json:"dir"`
	Profile     string   `json:"profile"`
	Region      string   `json:"region"`
	Account     string   `json:"account"`
	InitArgs    []string `json:"init_args"`
	OutBucket   string   `json:"out_bucket"`
	Key         string   `json:"key"`
	Out         string   `json:"out"`
	JSON        string   `json:"json"`
	TFPlan      string   `json:"tfplan"`
	Done        []string `json:"done"`
	Permissions bool     `json:"permissions"`
	Close       bool     `json:"close"`
	// CloseTargets は、メンバーの plan の入口で ci-bootstrap-close が数えた、その env を手放す removed block の数です。
	CloseTargets *int `json:"close_targets"`
	// AppliedCheck は、入口が apply の後の権限の段（applied.go）を要ること。
	AppliedCheck bool `json:"applied_check"`
	// Promotion は、入口が管理アカウントへの昇格の plan で、先行する apply の版の評価の段（live.go）を要ること。Lock は
	// その promotion-lock の値。
	Promotion bool       `json:"promotion"`
	Lock      lockValues `json:"lock"`
	// Stage は失敗した段の種類。空なら失敗していない。
	Stage string `json:"stage"`
	// Established は、Stage の失敗が対象について否と言えた判定であることです。無ければ成り立たない側に倒します。
	Established bool   `json:"established"`
	Applied     bool   `json:"applied"`
	Summary     string `json:"summary"`
	// Changes は、変わる resource の address と操作の一覧。値は持たない（planChanges）。
	Changes []string `json:"changes"`
	// Diag は、plan か apply の stream から導いた、公開する診断の行（diagReport）。
	Diag    []string `json:"diag"`
	SHA     string   `json:"sha"`
	Version string   `json:"version"`
	// PlanChanged は、plan の終了コードが 2（宣言との差がある）だったことです。
	PlanChanged bool `json:"plan_changed"`
	// 以下は drift の入口だけが使う。Overlap は plan の前か後に lock があったこと、Drift は項目（値は持たない）、
	// Count は項目の address の数。Digest は itemsDigest。
	Overlap bool        `json:"overlap"`
	Verdict string      `json:"verdict"`
	Drift   []driftItem `json:"drift"`
	Count   int         `json:"count"`
	Digest  string      `json:"digest"`
	// BPARegions は、VPC BPA を取り込み直す入口で、確かめの段（ci-reimport-check）が残した region。
	BPARegions []string `json:"bpa_regions"`
	// IdentityTargets は、管理アカウントの identity root で taint を外す入口の、ci-reimport-targets が残した対象。
	IdentityTargets []identityTarget `json:"identity_targets"`
	// 以下は apply の入口のやり直し（ciretry.go）が使う。Started は prepare の時刻、ApplyFrom は直前の apply の stream が
	// 全文の中で始まる位置、ApplyEnded は直前の apply が終わった時刻。Retry はやり直しの状態（retrySkipped・retryWaited・
	// retryArmed・retryRefused・retryFailed・retryDone）、RetryEvidence は ci-retry-arm が確かめたやり直しの根拠。
	Started       int64         `json:"started"`
	ApplyFrom     int           `json:"apply_from"`
	ApplyEnded    int64         `json:"apply_ended"`
	Retry         string        `json:"retry"`
	RetryEvidence retryEvidence `json:"retry_evidence"`
}

// firstJSON は、やり直しの間、初回の plan の JSON を残す置き場です。
func (s ciState) firstJSON() string {
	if s.JSON == "" {
		return ""
	}

	return s.JSON + ".first"
}

var ciModes = []string{ciModePlan, ciModeApply, ciModeHold, ciModeReimport, ciModeDrift}

func loadCIState(path string) (ciState, error) {
	raw, err := readInRoot(path)
	if err != nil {
		return ciState{}, xerrors.Wrap(errCIState, err.Error())
	}
	var s ciState
	if err := json.Unmarshal(raw, &s); err != nil || !slices.Contains(ciModes, s.Mode) || s.Dir == "" || s.Out == "" {
		return ciState{}, xerrors.Wrap(errCIState, path)
	}

	return s, nil
}

// readInRoot は、path をそのディレクトリの外へ出ない形で読みます（名前空間から組んだ名前を含むため）。
func readInRoot(path string) ([]byte, error) {
	r, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()

	return r.ReadFile(filepath.Base(path))
}

// openInRoot は、path を所有者だけが読める権限で、そのディレクトリの外へ出ない形で開きます。
func openInRoot(path string, flag int) (*os.File, error) {
	r, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()

	return r.OpenFile(filepath.Base(path), flag, 0o600)
}

func (s ciState) save(path string) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return xerrors.Wrap(errCIState, err.Error())
	}

	return xerrors.Wrap(writeFileAtomic(path, raw), "state")
}

func (s *ciState) done(step string) {
	if !slices.Contains(s.Done, step) {
		s.Done = append(s.Done, step)
	}
}

func isVerdict(err error) bool {
	return exitCode(err) == 1
}

// fail は失敗の種類を残します。先に残した種類を上書きしません。
func (s *ciState) fail(stage string) {
	if s.Stage == "" {
		s.Stage = stage
	}
}

// remove は、段の間のファイルを消します。全文はアカウント ID を含むので残さない。
func (s ciState) remove() {
	for _, p := range []string{s.Out, s.JSON, s.TFPlan} {
		if p != "" {
			_ = os.Remove(p)
		}
	}
	// 初回の plan の写しは、plan の JSON と同じディレクトリの外へ出ない形で消す。
	if first := s.firstJSON(); first != "" {
		if r, err := os.OpenRoot(filepath.Dir(first)); err == nil {
			_ = r.Remove(filepath.Base(first))
			_ = r.Close()
		}
	}
}

// writeFailure は、apply の入口の失敗の種類を GITHUB_OUTPUT の failure に書きます。GITHUB_OUTPUT が無ければ書きません。
func writeFailure(environ []string, stage string) error {
	return appendGitHub(envValue(environ, "GITHUB_OUTPUT"), fmt.Sprintf("failure=%s\n", stage))
}

func appendGitHub(path, text string) error {
	if path == "" {
		return nil
	}
	f, err := os.OpenFile(filepath.Clean(path), os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return xerrors.Wrap(errCIOutput, err.Error())
	}
	if _, err := f.WriteString(text); err != nil {
		_ = f.Close()

		return xerrors.Wrap(errCIOutput, err.Error())
	}

	return xerrors.Wrap(f.Close(), "GitHub のファイル")
}

// ciStatePaths は、state のファイルの名前から、全文・plan の JSON・plan のファイルの置き場を決めます。
func ciStatePaths(state string) (string, string, string) {
	base := strings.TrimSuffix(state, ".json")

	return base + ".txt", base + ".plan.json", base + ".tfplan"
}

// ciOutputBucketKind は、出力の Bucket の種類です。plan の全文と identity root の apply の全文は plan の出力の
// Bucket、ほかの root の apply の全文は apply の出力の Bucket に置く（.github/workflows/README.md の「apply の job」）。
func ciOutputBucketKind(mode, root string) string {
	if mode == ciModeApply && root == "workload" {
		return tfoutput.BucketApply
	}

	return tfoutput.BucketPlan
}

// ciPrepareStep は ci-prepare です。値を決められなければ state を書かず、apply の入口なら failure に prepare を書く。
func ciPrepareStep(args []string, d deps, stdout io.Writer) (string, error) {
	fs := flag.NewFlagSet("ci-prepare", flag.ContinueOnError)
	fs.SetOutput(d.stderr)
	mode := fs.String("mode", "", "")
	project := fs.String("project", "", "")
	env := fs.String("env", "", "")
	root := fs.String("root", "", "")
	profile := fs.String("profile", "", "")
	base := fs.String("base", "", "")
	header := fs.String("header", "", "")
	statePath := fs.String("state", "", "")
	var lock lockValues
	lockFlags(fs, &lock)
	prBaseRef := fs.String("pr-base-ref", "", "")
	byRoute := fs.Bool("promotion-route", false, "")
	if err := fs.Parse(args); err != nil {
		return "", xerrors.Wrap(errUsage, err.Error())
	}
	if !slices.Contains(ciModes, *mode) || *project == "" || *profile == "" || *base == "" ||
		*header == "" || *statePath == "" || fs.NArg() > 0 {
		return "", errUsage
	}
	// terraform は root のディレクトリで起動するので、plan のファイルの置き場は絶対パスで渡す。
	abs, err := filepath.Abs(*statePath)
	if err != nil {
		return "", xerrors.Wrap(errCIState, err.Error())
	}
	// 権限の段を要る入口（管理アカウントの identity root の plan）は、-promotion-route を必ず受け、Pull Request の base が
	// その env のデプロイブランチかで昇格かを決める。昇格なら先行する apply の版の評価の段を要る。引数がまとめて欠けた
	// 入口を、昇格でないものとして通さない。state を書く前に決める。
	promotion := false
	switch {
	case !*byRoute && (lock.present() || *prBaseRef != ""):
		return "", xerrors.Wrap(errUsage, "promotion-lock の値と -pr-base-ref は、-promotion-route を渡す入口にだけ渡せます")
	case *byRoute != permissionsRequired(*mode, *env, *root):
		return "", xerrors.Wrap(errUsage, "-promotion-route は、権限の段を要る入口（管理アカウントの identity root の plan）にだけ、必ず渡します")
	case *byRoute:
		ref, err := deployBranch(d.root, *env)
		if err != nil {
			return "", errors.Join(errRoute, err)
		}
		if promotion, err = promotionRoute(*prBaseRef, ref, lock); err != nil {
			return "", err
		}
	}
	s, err := ciPrepareState(d, stdout, prepareTarget{mode: *mode, project: *project, env: *env, root: *root, profile: *profile}, *base, *header, abs)
	if err != nil {
		s.remove()
		if *mode == ciModeApply {
			if werr := writeFailure(d.environ, stagePrepare); werr != nil {
				return "", errors.Join(err, werr)
			}
		}

		return "", err
	}
	if promotion {
		s.Promotion, s.Lock = true, lock
		if err := s.save(abs); err != nil {
			return "", err
		}
	}

	return "✅ " + s.Root + " の init の値と全文の置き場を決めました", nil
}

// removeStale は、前の起動が残した paths を消します。無いものは飛ばし、消せなければ errCIState です。
func removeStale(paths ...string) error {
	for _, p := range paths {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return xerrors.Wrap(errCIState, err.Error())
		}
	}

	return nil
}

// ciStateKey は、入口 mode の state の root（<env>-<root>）の全文を置く S3 の key を返します。drift の plan はデプロイ
// ブランチの木の plan なので、保護ブランチの plan の key（branch/）に置く。知らない mode なら空です。
func ciStateKey(d deps, mode, env, stateRoot string) (string, error) {
	run, attempt := envValue(d.environ, "GITHUB_RUN_ID"), envValue(d.environ, "GITHUB_RUN_ATTEMPT")
	switch mode {
	case ciModePlan:
		return planKey(envValue(d.environ, "CI_PR"), "", run, attempt, stateRoot)
	case ciModeDrift:
		branch, err := deployBranch(d.root, env)
		if err != nil {
			return "", err
		}

		return planKey("", branch, run, attempt, stateRoot)
	case ciModeApply:
		return applyKey(run, attempt, stateRoot)
	}

	return "", nil
}

// prepareTarget は、ci-prepare が整える1つの job が何（mode）をどの root に対して、どの project と profile で行うかです。
type prepareTarget struct {
	mode, project, env, root, profile string
}

func ciPrepareState(d deps, stdout io.Writer, target prepareTarget, base, header, statePath string) (ciState, error) {
	out, jsonPath, tfplan := ciStatePaths(statePath)
	s := ciState{Mode: target.mode, Project: target.project, Root: target.env + "-" + target.root, Profile: target.profile,
		Out: out, JSON: jsonPath, TFPlan: tfplan,
		Permissions:  permissionsRequired(target.mode, target.env, target.root),
		AppliedCheck: appliedCheckRequired(target.mode, target.env, target.root),
		Started:      unixNow(d)}
	if err := ciPrepareClose(d, &s, target.root); err != nil {
		return s, err
	}
	if err := ciRemovePrevious(d, s); err != nil {
		return s, err
	}
	dir, err := localRoot(base, target.env, target.root)
	if err != nil {
		return s, err
	}
	s.Dir = dir
	if s.Key, err = ciStateKey(d, target.mode, target.env, s.Root); err != nil {
		return s, err
	}
	if err := ciWriteHeader(d, stdout, out, header); err != nil {
		return s, err
	}
	if s.Region, err = rootRegion(dir, d.readFile); err != nil {
		return s, err
	}
	// state の保存は、aws を起動した一時ディレクトリを消すより先に行う（defer の cleanup は save の後に走る）。
	work, cleanup, err := workdir.Temp(filepath.Dir(out), "prepare-")
	if err != nil {
		return s, xerrors.Wrap(errCIState, err.Error())
	}
	defer cleanup()
	if err := ciResolveBackend(d, &s, work, target.env, target.root); err != nil {
		return s, err
	}
	s.done(stagePrepare)

	return s, s.save(statePath)
}

// ciPrepareClose は、s.Close（立ち上げを閉じる順序の段を要るか）を決めます。identity root の apply だけが root の宣言を
// 読み、読めなければその誤りを返す。
func ciPrepareClose(d deps, s *ciState, root string) error {
	if s.Mode != ciModeApply || root != string(cientry.RootIdentity) {
		s.Close = closeRequired(s.Mode, root, "")

		return nil
	}
	decl, err := readCloseDecl(d.root)
	if err != nil {
		return err
	}
	s.Close = closeRequired(s.Mode, root, decl.ManagementEnv)

	return nil
}

// ciRemovePrevious は、前の起動が残した全文・JSON・plan のファイルと、権限の段を要るなら前の bootstrap-check を消します。
// 消せなければ errCIState です。
func ciRemovePrevious(d deps, s ciState) error {
	if err := removeStale(s.Out, s.JSON, s.TFPlan); err != nil {
		return err
	}
	// 権限の段は、この後に make が build する bootstrap-check を起動する。build が落ちたときに前の build を起動しない。
	if s.Permissions {
		if err := os.Remove(filepath.Join(d.root, bootstrapCheckBin)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return xerrors.Wrapf(errCIState, "前の bootstrap-check を消せません: %v", err)
		}
	}

	return nil
}

// ciWriteHeader は、header の1行を全文 out の先頭に書き、stdout にも出します。header を読めないか空なら errCIHeader、
// out を書けなければ errCIState です。
func ciWriteHeader(d deps, stdout io.Writer, out, header string) error {
	line, err := d.readFile(header)
	if err != nil || strings.TrimSpace(string(line)) == "" {
		return errCIHeader
	}
	text := strings.TrimSpace(string(line)) + "\n"
	if err := os.MkdirAll(filepath.Dir(out), 0o700); err != nil {
		return xerrors.Wrap(errCIState, err.Error())
	}
	if err := os.WriteFile(filepath.Clean(out), []byte(text), 0o600); err != nil {
		return xerrors.Wrap(errCIState, err.Error())
	}
	if _, err := io.WriteString(stdout, text); err != nil {
		return err
	}

	return nil
}

// ciResolveBackend は、作業ディレクトリ work で s.Region と s.Profile の資格情報の aws を起動し、s.Account・s.OutBucket・
// s.InitArgs を決めます。work は消さない。
func ciResolveBackend(d deps, s *ciState, work, env, root string) error {
	awsEnv := localEnv(d.environ, s.Profile, "AWS_REGION="+s.Region)
	identity, err := ciRunTool(d.tool, work, awsEnv, stepCallerIdentity, d.stderr)
	if err != nil {
		return err
	}
	s.Account, err = accountOf(strings.TrimSpace(string(identity)))
	if err != nil {
		return err
	}
	bucket, err := ciBuckets(s, env, root)
	if err != nil {
		return err
	}
	aliases, err := ciRunTool(d.tool, work, awsEnv, stepListAliases, d.stderr)
	if err != nil {
		return err
	}
	input, err := json.Marshal(map[string]string{"Bucket": bucket, "ExpectedBucketOwner": s.Account})
	if err != nil {
		return xerrors.Wrap(err, inputFile)
	}
	if err := os.WriteFile(filepath.Join(work, inputFile), input, 0o600); err != nil {
		return xerrors.Wrap(err, inputFile)
	}
	encryption, err := ciRunTool(d.tool, work, awsEnv, stepBucketEncrypt, d.stderr)
	if err != nil {
		return err
	}
	kms, err := stateKey(s.Project, env, s.Region, s.Account, aliases, encryption, missingFail)
	if err != nil {
		return err
	}
	s.InitArgs = []string{"-backend-config=bucket=" + bucket, kms}

	return nil
}

// ciBuckets は、state の bucket の名前を返し、全文を置く入口なら s.OutBucket に全文の bucket の名前を入れます。hold と
// reimport の入口は全文の bucket を持たない。
func ciBuckets(s *ciState, env, root string) (string, error) {
	bucket, err := bucketName(s.Project, env, tfoutput.BucketState, s.Account, s.Region)
	if err != nil {
		return "", err
	}
	if s.Mode != ciModeHold && s.Mode != ciModeReimport {
		if s.OutBucket, err = bucketName(s.Project, env, ciOutputBucketKind(s.Mode, root), s.Account, s.Region); err != nil {
			return "", err
		}
	}

	return bucket, nil
}

func ciStepArgs(name string, args []string, d deps, more func(*flag.FlagSet)) (string, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(d.stderr)
	statePath := fs.String("state", "", "")
	if more != nil {
		more(fs)
	}
	if err := fs.Parse(args); err != nil {
		return "", xerrors.Wrap(errUsage, err.Error())
	}
	if *statePath == "" || fs.NArg() > 0 {
		return "", errUsage
	}

	return *statePath, nil
}

func appendOut(s ciState) (*os.File, error) {
	f, err := openInRoot(s.Out, os.O_WRONLY|os.O_APPEND)

	return f, xerrors.Wrap(err, "全文")
}

// ciInitStep は ci-init です。init の出力は全文にだけ書きます。落ちれば全文を消し、apply の入口なら failure に
// prepare を書きます。
func ciInitStep(args []string, d deps) (string, error) {
	statePath, err := ciStepArgs("ci-init", args, d, nil)
	if err != nil {
		return "", err
	}
	s, err := loadCIState(statePath)
	if err != nil {
		return "", err
	}
	if err := ciRunInit(s, d); err != nil {
		s.remove()
		if s.Mode == ciModeApply {
			if werr := writeFailure(d.environ, stagePrepare); werr != nil {
				return "", errors.Join(err, werr)
			}
		}

		return "", err
	}
	s.done(stageInit)

	return "✅ init が終わりました", s.save(statePath)
}

func ciRunInit(s ciState, d deps) error {
	if !slices.Contains(s.Done, stagePrepare) || len(s.InitArgs) == 0 {
		return xerrors.Wrap(errCIState, "prepare が終わっていません")
	}
	f, err := appendOut(s)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	before, err := readInRoot(s.Out)
	if err != nil {
		return xerrors.Wrap(err, "全文")
	}
	cmd := d.tool(context.Background(), s.Dir, localEnv(d.environ, s.Profile, "TF_CLI_ARGS_init="+strings.Join(s.InitArgs, " ")), stepCIInit)
	cmd.Stdout, cmd.Stderr = f, f
	code, err := toolrun.Exec(cmd)
	if err != nil {
		return xerrors.Wrap(err, "init")
	}
	if code != 0 {
		// init の失敗では全文を置かないので、診断の行だけが手がかりになる。
		if out, rerr := readInRoot(s.Out); rerr == nil && len(out) >= len(before) {
			if werr := writeLines(d.stderr, diagReport(readStream(out[len(before):]), code)); werr != nil {
				return errors.Join(xerrors.Wrapf(errCIInit, "exit status %d", code), werr)
			}
		}

		return xerrors.Wrapf(errCIInit, "exit status %d", code)
	}

	return nil
}

// failureKind は、plan か apply の段の失敗の種類を返します。plan と apply は state の lock を取るので、終了コード 1 で
// 全文が lock の取得の失敗を述べていれば lock とする。
// apply は、0 なら applied（apply は終わり、それより後の失敗は commit の中身に依らない）、打ち切りなら timeout とする。
func failureKind(step string, code int, out []byte) string {
	switch {
	case step == stageApply && code == 0:
		return "applied"
	case step == stageApply && code == applyTimedOut:
		return "timeout"
	case code == 1 && bytes.Contains(out, []byte(lockError)):
		return "lock"
	}

	return step
}

// ciPlanStep は ci-plan です。lock の扱いは登録簿の種別が持つ。apply の入口の plan は lock を取る —— ADR-0604
// 決定8 の plan は plan の job の plan である。plan が失敗しても show を試し、判定は planSummary が持つ。
func ciPlanStep(args []string, d deps, stdout io.Writer) (string, error) {
	var retry bool
	statePath, err := ciStepArgs("ci-plan", args, d, func(fs *flag.FlagSet) {
		fs.BoolVar(&retry, "retry", false, "")
	})
	if err != nil {
		return "", err
	}
	s, err := loadCIState(statePath)
	if err != nil {
		return "", err
	}
	if retry && s.Retry != retryArmed {
		return "やり直しの対象ではないので plan しません", nil
	}
	if !retry && s.retryInProgress() {
		return "やり直しの間は -retry の段だけが plan します", nil
	}
	if s.Stage != "" || !slices.Contains(s.Done, stageInit) {
		return "前の段が終わっていないので plan しません", nil
	}
	var firstDiag []string
	if retry {
		if reason := retryLeft(s, d.now, retryMinimum); reason != "" {
			return "", s.refuseRetry(statePath, reason, nil)
		}
		firstDiag = append(slices.Clone(s.Diag), retryRecordPrefix+"以下の plan の要約と変わる resource の一覧は2回目の plan のもの")
	}
	summary, err := ciRunPlan(&s, d, stdout)
	if retry {
		s.Diag = append(firstDiag, s.Diag...)
	}
	if err != nil && retry {
		return "", s.refuseRetry(statePath, "2回目の plan が失敗しました", err)
	}
	if err != nil {
		s.Established = isVerdict(err)
		if serr := s.save(statePath); serr != nil {
			return "", errors.Join(err, serr)
		}

		return "", err
	}
	s.Summary = summary
	s.done(stagePlan)

	return summary, s.save(statePath)
}

func ciRunPlan(s *ciState, d deps, stdout io.Writer) (string, error) {
	s.fail(stagePlan)
	f, err := appendOut(*s)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	// lock を取らない種別（plan の入口）は -lock=false で plan する（ADR-0604 決定8）。
	step := stepCIPlanLock
	if k, ok := cientry.Lookup(s.Mode); ok && k.Lock == cientry.LockSkip {
		step = stepCIPlanNoLock
	}
	// 診断は plan が書いた区間の stream だけから読む（全文には先に init の stream がある）。
	before, err := readInRoot(s.Out)
	if err != nil {
		return "", xerrors.Wrap(err, "全文")
	}
	cmd := d.tool(context.Background(), s.Dir, localEnv(d.environ, s.Profile, "TF_CLI_ARGS_plan=-out="+s.TFPlan), step)
	cmd.Stdout, cmd.Stderr = f, f
	code, err := toolrun.Exec(cmd)
	if err != nil {
		return "", xerrors.Wrap(err, "plan")
	}
	if _, err := fmt.Fprintf(stdout, "plan の終了コード: %d\n", code); err != nil {
		return "", err
	}
	// plan の stream は plan の終わりで決まる。show の stderr が全文に足される前に読む。
	out, err := readInRoot(s.Out)
	if err != nil || len(out) < len(before) {
		return "", xerrors.Wrap(errCIState, "全文")
	}
	stream := readStream(out[len(before):])
	show, err := openInRoot(s.JSON, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return "", xerrors.Wrap(err, "plan の JSON")
	}
	cmd = d.tool(context.Background(), s.Dir, localEnv(d.environ, s.Profile, "TF_CLI_ARGS_show=-json "+s.TFPlan), stepCIShow)
	cmd.Stdout, cmd.Stderr = show, f
	_ = cmd.Run()
	if err := show.Close(); err != nil {
		return "", xerrors.Wrap(err, "plan の JSON")
	}
	// plan の終了コード 2 は変更があることで、失敗ではない。
	failed := code
	if code == 2 {
		failed = 0
	}
	s.Diag = diagReport(stream, failed)
	if err := writeLines(stdout, s.Diag); err != nil {
		return "", err
	}
	// 人の読む差分は stream に無いので、全文に足す。plan が失敗して tfplan が無ければ、show の失敗が全文に残るだけである。
	// TF_CLI_ARGS_show は既存の引数の前へ入るので、-no-color も plan のファイルより前に置く。
	cmd = d.tool(context.Background(), s.Dir, localEnv(d.environ, s.Profile, "TF_CLI_ARGS_show=-no-color "+s.TFPlan), stepCIShowText)
	cmd.Stdout, cmd.Stderr = f, f
	if err := cmd.Run(); err != nil && code != 1 {
		if _, werr := io.WriteString(stdout, "⚠️ 人の読む差分を全文に足せません\n"); werr != nil {
			return "", werr
		}
	}
	s.Stage = ""
	s.fail(failureKind(stagePlan, code, out))
	if code == 1 {
		return "", errPlanFailed
	}
	s.PlanChanged = code == 2
	data, err := readInRoot(s.JSON)
	if err != nil {
		return "", xerrors.Wrap(errPlanJSON, "ファイルを読めません")
	}
	summary, err := planSummary(strconv.Itoa(code), data)
	if err != nil {
		return "", err
	}
	changes, err := planChanges(data, stream)
	if err != nil {
		return "", err
	}
	// drift の入口は address を公開されるログに出さず、job summary にだけ書く（ci-finish）。
	if s.Mode != ciModeDrift {
		if _, err := io.WriteString(stdout, changeList(changes)); err != nil {
			return "", err
		}
	}
	s.Changes = changes
	s.Stage = ""

	return summary, nil
}

func changeList(changes []string) string {
	if len(changes) == 0 {
		return "変わる resource はありません\n"
	}

	return fmt.Sprintf("変わる resource（%d 件）:\n  %s\n", len(changes), strings.Join(changes, "\n  "))
}

// ciPolicyStep は ci-policy です。入口の名前空間の Policy を1つずつ plan に掛け、違反か評価の欠けがあれば失敗します。
// conftest は作業ディレクトリへ写した Policy の木・宣言・plan に対して、固定の引数で1回だけ起動し、名前空間ごとの
// 判定は policyresult が持つ。rego のファイルは名前空間から `plan.` を除いた名前である。作業ディレクトリ（-work）は
// リポジトリの中に置く —— mise の shim は作業ディレクトリから mise.toml を探して版を決める。
func ciPolicyStep(args []string, d deps, stdout io.Writer) (string, error) {
	var policy, decl, layer, work string
	var namespaces stringList
	var retry bool
	statePath, err := ciStepArgs("ci-policy", args, d, func(fs *flag.FlagSet) {
		fs.BoolVar(&retry, "retry", false, "")
		fs.StringVar(&work, "work", "", "")
		fs.StringVar(&policy, "policy", "", "")
		fs.StringVar(&decl, "decl", "", "")
		fs.StringVar(&layer, "layer", "", "")
		fs.Var(&namespaces, "namespace", "")
	})
	if err != nil {
		return "", err
	}
	if work == "" || policy == "" || decl == "" || layer == "" || len(namespaces) == 0 {
		return "", xerrors.Wrap(errUsage, "ci-policy は -work・-policy・-decl・-layer と1つ以上の -namespace が要ります")
	}
	s, err := loadCIState(statePath)
	if err != nil {
		return "", err
	}
	if retry && s.Retry != retryArmed {
		return "やり直しの対象ではないので Policy を掛けません", nil
	}
	if !retry && s.retryInProgress() {
		return "やり直しの間は -retry の段だけが Policy を掛けます", nil
	}
	if s.Stage != "" || !slices.Contains(s.Done, stagePlan) {
		return "前の段が終わっていないので Policy を掛けません", nil
	}
	if retry {
		if reason := retryLeft(s, d.now, retryStepMinimum); reason != "" {
			return "", s.refuseRetry(statePath, reason, nil)
		}
	}
	if err := ciRunPolicy(s, d, stdout, work, policySet{dir: policy, decl: decl, layer: layer, namespaces: namespaces}); err != nil {
		if retry {
			return "", s.refuseRetry(statePath, "2回目の plan が Policy を通りません", err)
		}
		s.fail(stagePolicy)
		s.Established = isVerdict(err)
		if serr := s.save(statePath); serr != nil {
			return "", errors.Join(err, serr)
		}

		return "", err
	}
	s.done(stagePolicy)

	return fmt.Sprintf("✅ %d 個の名前空間の Policy を通りました", len(namespaces)), s.save(statePath)
}

type stringList []string

func (l *stringList) String() string { return strings.Join(*l, " ") }

func (l *stringList) Set(v string) error {
	*l = append(*l, v)

	return nil
}

const policyInputDir = "input"

// pathErrFormat は、読めないファイルの path と誤りを並べる誤りの詳細の形。
const pathErrFormat = "%s: %v"

// policySet は、plan に掛ける Policy の1組です。rego の木 dir、それが読む宣言 decl と layer、評価する名前空間を持ちます。
type policySet struct {
	dir, decl, layer string
	namespaces       []string
}

func ciRunPolicy(s ciState, d deps, stdout io.Writer, parent string, policy policySet) error {
	work, cleanup, err := ciWorkUnder(d.root, parent, "policy-", d.stderr)
	if err != nil {
		return err
	}
	defer cleanup()
	if err := copyTree(policy.dir, filepath.Join(work, "rego")); err != nil {
		return xerrors.Wrap(errPolicyRules, err.Error())
	}
	// plan は input の下へ root の名前で置く。Policy は入力のファイル名から root を読む（stateful_protection の
	// 許可の宣言、state_backend の instances）。
	if !rootPattern.MatchString(s.Root) {
		return xerrors.Wrap(errPolicyJSON, "root の名前 "+strconv.Quote(s.Root))
	}
	if err := os.Mkdir(filepath.Join(work, policyInputDir), 0o700); err != nil {
		return xerrors.Wrap(errPolicyJSON, err.Error())
	}
	for src, dst := range map[string]string{policy.decl: "decl.json", policy.layer: "layer.json", s.JSON: filepath.Join(policyInputDir, s.Root+".json")} {
		if err := copyFile(src, filepath.Join(work, dst)); err != nil {
			return xerrors.Wrap(errPolicyJSON, err.Error())
		}
	}
	var result, conftestErr bytes.Buffer
	cmd := d.tool(context.Background(), work, localEnv(d.environ, s.Profile), stepCIConftest)
	cmd.Stdout, cmd.Stderr = &result, &conftestErr
	// 違反があれば conftest は非ゼロで終わる。判定は結果の JSON で行う。
	_, runErr := toolrun.Exec(cmd)
	entries, parseErr := policyresult.Parse(result.Bytes())
	// conftest の stderr と違反の文は plan の値を含みうるので、全文へ置く。ログへは規則の ID と件数、stderr の行数だけを
	// 出す（ADR-0602 決定13）。
	if err := appendHidden(s, conftestErr.String()+policyMessages(entries)); err != nil {
		return err
	}
	if trimmed := strings.TrimSpace(conftestErr.String()); trimmed != "" {
		n := strings.Count(trimmed, "\n")
		if _, err := fmt.Fprintf(stdout, "conftest の stderr（%d 行）は全文にあります\n", n+1); err != nil {
			return err
		}
	}
	if runErr != nil {
		return xerrors.Wrap(runErr, "conftest")
	}
	if parseErr != nil {
		return parseErr
	}
	var failed []string
	var unestablished []error
	for _, ns := range policy.namespaces {
		rego, err := readInRoot(filepath.Join(policy.dir, strings.TrimPrefix(ns, "plan.")+".rego"))
		if err != nil {
			return xerrors.Wrapf(errPolicyRules, "%s の rego を読めません", ns)
		}
		n := policyresult.CountRules(rego)
		if n == 0 {
			return xerrors.Wrapf(errPolicyRules, "%s に deny contains が1つもありません", ns)
		}
		mine := slices.DeleteFunc(slices.Clone(entries), func(e policyresult.Entry) bool { return e.Namespace != ns })
		line, err := policyresult.Judge(map[string]int{ns: n}, mine)
		if err != nil {
			// ほかの理由（評価の欠け・件数の食い違い）の文は名前空間と件数だけを持つので、そのまま出す。
			text := err.Error()
			if xerrors.Is(err, policyresult.ErrViolation) {
				text = policyresult.ErrViolation.Error() + "\n" + strings.Join(policyLines(mine), "\n")
			}
			if _, werr := fmt.Fprintln(stdout, text); werr != nil {
				return werr
			}
			failed = append(failed, ns)
			if !xerrors.Is(err, policyresult.ErrViolation) {
				unestablished = append(unestablished, xerrors.Wrap(err, ns))
			}

			continue
		}
		if _, err := fmt.Fprintln(stdout, line); err != nil {
			return err
		}
	}
	// 評価が0件・件数の食い違いなど、違反のほかの理由で落ちた名前空間が1つでもあれば、Policy を評価できなかった
	// ことになる（ADR-0702 決定13）。ほかの名前空間に違反があっても評価できなかった側を優先し、違反だけのときに
	// 限って判定（errCIPolicy）にする。
	if len(unestablished) > 0 {
		return xerrors.Wrapf(errors.Join(unestablished...), "Policy を評価できません（%s）", strings.Join(failed, " "))
	}
	if len(failed) > 0 {
		return xerrors.Wrap(errCIPolicy, strings.Join(failed, " "))
	}

	return nil
}

func copyFile(src, dst string) error {
	raw, err := readInRoot(src)
	if err != nil {
		return err
	}

	return writeInRoot(dst, raw)
}

// writeInRoot は、path を所有者だけが読める権限で、そのディレクトリの外へ出ない形で書きます。
func writeInRoot(path string, data []byte) error {
	f, err := openInRoot(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()

		return err
	}

	return f.Close()
}

// copyTree は、src の木を下の階層ごと dst へ写します。テストの rego（*_test.rego）は写しません —— reference の
// tf-policy の写しと揃え、テストの規則を Conftest の評価に入れない。
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !e.IsDir() && strings.HasSuffix(e.Name(), "_test.rego") {
			return nil
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if e.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o700)
		}

		return copyFile(path, filepath.Join(dst, rel))
	})
}

// permissionsRequired は、入口が権限の段を要ること。plan の role の資格情報で、管理アカウントの identity root の plan の
// 文書に掛ける。
func permissionsRequired(mode, env, root string) bool {
	return mode == ciModePlan && env == permissionsEnv && root == string(cientry.RootIdentity)
}

// ciPermissionsStep は ci-permissions です。前の段が終わっていなければ何もしません。bootstrap-check の判定の失敗
// （終了コード 1）は判定、ほかは評価できなかったとして段の失敗に残します。
func ciPermissionsStep(args []string, d deps, stdout io.Writer) (string, error) {
	var work, decl string
	statePath, err := ciStepArgs("ci-permissions", args, d, func(fs *flag.FlagSet) {
		fs.StringVar(&work, "work", "", "")
		fs.StringVar(&decl, "decl", "", "")
	})
	if err != nil {
		return "", err
	}
	if work == "" || decl == "" {
		return "", xerrors.Wrap(errUsage, "ci-permissions は -work と -decl が要ります")
	}
	s, err := loadCIState(statePath)
	if err != nil {
		return "", err
	}
	if !s.Permissions {
		return "", xerrors.Wrap(errUsage, "権限の段を要らない入口では、権限を評価しません")
	}
	if s.Stage != "" || !slices.Contains(s.Done, stagePolicy) {
		return "前の段が終わっていないので権限を評価しません", nil
	}
	if err := ciRunPermissions(s, d, stdout, work, decl); err != nil {
		s.fail(stagePermissions)
		s.Established = isVerdict(err)
		if serr := s.save(statePath); serr != nil {
			return "", errors.Join(err, serr)
		}

		return "", err
	}
	s.done(stagePermissions)

	return "✅ CI の role の権限が表と一致しました", s.save(statePath)
}

// ciRunPermissions は、plan の JSON と Policy Test の宣言（policy_structures の宣言を bootstrap-check が読む）を作業ディレクトリへ
// 写し、bootstrap-check を project と region の operand で
// 1回だけ起動します。bootstrap-check の出力は、12桁の数字を伏せてから stdout と stderr へ
// 出します（bootstrap-check も伏せる。二重の守り）。bootstrap-check が書いた aws の error の文は全文へ足し、ログには
// 在ることだけを出します（ADR-0602 決定13）。起動できない・シグナルで終わったときは評価できなかったとし、その文を
// 全文へ足せないときは、一致なら評価できなかった、不一致ならその判定に足します。
func ciRunPermissions(s ciState, d deps, stdout io.Writer, parent, decl string) error {
	if !tokenPattern.MatchString(s.Project) {
		return xerrors.Wrapf(errToken, "project %q", s.Project)
	}
	if !regionPattern.MatchString(s.Region) {
		return xerrors.Wrap(errRegionMalformed, s.Region)
	}
	work, cleanup, err := ciWorkUnder(d.root, parent, "permissions-", d.stderr)
	if err != nil {
		return err
	}
	defer cleanup()
	for _, c := range [][2]string{{s.JSON, "plan.json"}, {decl, "decl.json"}} {
		if err := copyFile(c[0], filepath.Join(work, c[1])); err != nil {
			return xerrors.Wrap(errCIPermissionsRun, err.Error())
		}
	}
	var out, errOut bytes.Buffer
	operands := []string{s.Project, s.Region}
	if s.Promotion {
		if _, werr := fmt.Fprintln(stdout, "# "+liveNote(s)); werr != nil {
			return werr
		}
	}
	if deferralAllowed(s) {
		operands = append(operands, permissionsAllowDeferral)
	}
	cmd := d.tool(context.Background(), work, localEnv(d.environ, s.Profile), stepCIPermissions, operands...)
	cmd.Stdout, cmd.Stderr = &out, &errOut
	code, err := toolrun.Exec(cmd)
	if _, werr := io.WriteString(stdout, maskDigits(out.String())); werr != nil {
		return werr
	}
	if _, werr := io.WriteString(d.stderr, maskDigits(errOut.String())); werr != nil {
		return werr
	}
	derr := appendPermissionsDetail(s, filepath.Join(work, permissionsDetail), stdout)
	if err != nil {
		return errors.Join(errCIPermissionsRun, xerrors.Wrap(err, "bootstrap-check"), derr)
	}
	switch code {
	case 0:
		if derr != nil {
			return errors.Join(errCIPermissionsRun, derr)
		}
		return nil
	case 1:
		return errors.Join(errCIPermissions, derr)
	default:
		return errors.Join(xerrors.Wrapf(errCIPermissionsRun, "bootstrap-check の終了コード %d", code), derr)
	}
}

// maskDigits は、12桁の数字（アカウント ID）を伏せます。
func maskDigits(s string) string {
	return twelveDigits.ReplaceAllString(s, "<account>")
}

// closeRequired は、入口が立ち上げを閉じる順序の段（ADR-0604 決定6）を要ること。identity root の plan の入口と apply の
// 入口で要る。apply の入口は、当てる直前の plan を判定する —— Pull Request の plan の後の state の変化を見る場所である。
// management が空なら
// 要らない —— apply の入口では、ciPrepareState が root の宣言を読めずに先に落ちる。
func closeRequired(mode, root, management string) bool {
	if root != string(cientry.RootIdentity) {
		return false
	}
	switch mode {
	case ciModePlan:
		return true
	case ciModeApply:
		return management != ""
	}

	return false
}

// readCloseDecl は、リポジトリ直下の root の宣言（管理アカウントの env と bootstrap のユースケース）を読みます。
func readCloseDecl(root string) (bootstrapclose.Decl, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return bootstrapclose.Decl{}, xerrors.Wrapf(bootstrapclose.ErrInput, "リポジトリ直下: %v", err)
	}
	defer func() { _ = r.Close() }()
	raw, err := fs.ReadFile(r.FS(), bootstrapclose.DeclFile)
	if err != nil {
		return bootstrapclose.Decl{}, xerrors.Wrapf(bootstrapclose.ErrInput, pathErrFormat, bootstrapclose.DeclFile, err)
	}

	return bootstrapclose.ParseDecl(raw)
}

// ciBootstrapCloseStep は ci-bootstrap-close です。前の段が終わっていなければ何もしません。順序の判定の失敗は判定、
// 入力を読めない失敗は判定に届いていないとして段の失敗に残します。木はリポジトリ直下（d.root）から読む。
func ciBootstrapCloseStep(args []string, d deps, stdout io.Writer) (string, error) {
	var retry bool
	statePath, err := ciStepArgs("ci-bootstrap-close", args, d, func(fs *flag.FlagSet) {
		fs.BoolVar(&retry, "retry", false, "")
	})
	if err != nil {
		return "", err
	}
	s, err := loadCIState(statePath)
	if err != nil {
		return "", err
	}
	if !s.Close {
		return "", xerrors.Wrap(errUsage, "立ち上げを閉じる順序の段を要らない入口では、判定しません")
	}
	if retry && s.Retry != retryArmed {
		return "やり直しの対象ではないので立ち上げを閉じる順序を判定しません", nil
	}
	if !retry && s.retryInProgress() {
		return "やり直しの間は -retry の段だけが立ち上げを閉じる順序を判定します", nil
	}
	if s.Stage != "" || !slices.Contains(s.Done, stagePolicy) || (s.Permissions && !slices.Contains(s.Done, stagePermissions)) {
		return "前の段が終わっていないので立ち上げを閉じる順序を判定しません", nil
	}
	if retry {
		if reason := retryLeft(s, d.now, retryStepMinimum); reason != "" {
			return "", s.refuseRetry(statePath, reason, nil)
		}
	}
	msg, targets, err := ciRunBootstrapClose(s, d, stdout)
	if err != nil && retry {
		return "", s.refuseRetry(statePath, "2回目の plan が立ち上げを閉じる順序を通りません", err)
	}
	if err != nil {
		s.fail(stageClose)
		s.Established = isVerdict(err)
		if serr := s.save(statePath); serr != nil {
			return "", errors.Join(err, serr)
		}

		return "", err
	}
	// 既定の VPC の段（ci-bootstrap-close-vpc）は plan の入口だけが持つので、apply の入口では数を残さない。
	if s.Mode == ciModePlan {
		s.CloseTargets = &targets
	}
	s.done(stageClose)

	return msg, s.save(statePath)
}

// ciRunBootstrapClose は、立ち上げを閉じる順序を判定し、メンバーの plan の入口ではその env を手放す removed block の数も
// 返します（管理アカウントの入口では 0）。
func ciRunBootstrapClose(s ciState, d deps, stdout io.Writer) (string, int, error) {
	env, _, ok := cientry.SplitEnvRoot(s.Root)
	if !ok {
		return "", 0, xerrors.Wrapf(errCIState, "root の名前 %q", s.Root)
	}
	// 木は、ほかの読み取りと同じく root の外へ出ない形で読む。
	r, err := os.OpenRoot(d.root)
	if err != nil {
		return "", 0, xerrors.Wrapf(bootstrapclose.ErrInput, "リポジトリ直下: %v", err)
	}
	defer func() { _ = r.Close() }()
	fsys := r.FS()
	raw, err := fs.ReadFile(fsys, bootstrapclose.DeclFile)
	if err != nil {
		return "", 0, xerrors.Wrapf(bootstrapclose.ErrInput, pathErrFormat, bootstrapclose.DeclFile, err)
	}
	decl, err := bootstrapclose.ParseDecl(raw)
	if err != nil {
		return "", 0, err
	}
	plan, err := readInRoot(s.JSON)
	if err != nil {
		return "", 0, xerrors.Wrap(bootstrapclose.ErrInput, "plan の JSON を読めません")
	}
	if env == decl.ManagementEnv && s.Mode == ciModeApply {
		// 当てる直前の plan では、削除と移動だけを見る。取り込みと順序は、同じ木の Pull Request の plan の入口が見たので、
		// removed block も読まない。
		lines, err := bootstrapclose.CheckMemberDelete(plan, decl)
		if werr := writeLines(stdout, lines); werr != nil {
			return "", 0, errors.Join(err, werr)
		}
		if err != nil {
			return "", 0, err
		}

		return "✅ 当てる直前の plan に、メンバーの bootstrap の構成物の削除と移動はありません", 0, nil
	}
	targets, files, err := bootstrapclose.Read(fsys, decl)
	if err != nil {
		return "", 0, err
	}
	var lines []string
	all := len(targets)
	member := 0
	switch env {
	case decl.ManagementEnv:
		// 取り込みの書き漏れは、手放す前から見る。手放した後、書き漏れた resource はどちらの state にも無くなる。
		lines, err = bootstrapclose.CheckImports(fsys, plan, decl)
		if err == nil {
			var more []string
			more, err = bootstrapclose.CheckMemberDelete(plan, decl)
			lines = append(lines, more...)
		}
		if err == nil {
			var more []string
			more, err = ciCloseManagement(fsys, d.root, targets)
			lines = append(lines, more...)
		}
	default:
		lines, err = bootstrapclose.CheckFirstImport(plan, decl)
		if err == nil {
			targets = bootstrapclose.ForEnv(targets, env)
			member = len(targets)
			var more []string
			more, err = bootstrapclose.CheckMember(plan, s.PlanChanged, env, targets)
			lines = append(lines, more...)
		}
	}
	if werr := writeLines(stdout, lines); werr != nil {
		return "", 0, errors.Join(err, werr)
	}
	if err != nil {
		return "", 0, err
	}
	if len(targets) == 0 {
		return fmt.Sprintf("✅ %s を手放す removed block はありません（%s の identity root の .tf %d 件、removed block %d 件を読みました）", env, decl.ManagementEnv, files, all), member, nil
	}

	return fmt.Sprintf("✅ 立ち上げを閉じる順序を満たします（removed block %d 件）", len(targets)), member, nil
}

func ciCloseManagement(fsys fs.FS, root string, targets []bootstrapclose.Target) ([]string, error) {
	if len(targets) == 0 {
		return nil, nil
	}
	raw, err := fs.ReadFile(fsys, checksdecl.File)
	if err != nil {
		return nil, xerrors.Wrapf(bootstrapclose.ErrInput, pathErrFormat, checksdecl.File, err)
	}
	checks, err := checksdecl.Parse(raw)
	if err != nil {
		return nil, errors.Join(bootstrapclose.ErrInput, err)
	}
	entries, err := cientry.ParseRepo(root)
	if err != nil {
		return nil, errors.Join(bootstrapclose.ErrInput, err)
	}
	branches, err := branchdecl.Read(filepath.Join(root, branchdecl.File))
	if err != nil {
		return nil, errors.Join(bootstrapclose.ErrInput, err)
	}

	return bootstrapclose.CheckManagement(targets, checks, entries, branches)
}

// ciApplyStep は ci-apply です。Policy を通った plan だけを apply し（ADR-0601 決定6、ADR-0604 決定11）、limit を
// 過ぎれば SIGINT を送って打ち切る。SIGINT を受けた terraform は state を書いて lock を外してから止まる。
func ciApplyStep(args []string, d deps, stdout io.Writer) (string, error) {
	var limit time.Duration
	var retry bool
	statePath, err := ciStepArgs("ci-apply", args, d, func(fs *flag.FlagSet) {
		fs.DurationVar(&limit, "timeout", applyTimeout, "")
		fs.BoolVar(&retry, "retry", false, "")
	})
	if err != nil {
		return "", err
	}
	if limit <= 0 {
		return "", xerrors.Wrap(errUsage, "ci-apply は正の -timeout が要ります")
	}
	s, err := loadCIState(statePath)
	if err != nil {
		return "", err
	}
	limit, skip, err := applyGate(&s, d, statePath, limit, retry)
	if skip != "" || err != nil {
		return skip, err
	}
	s.fail(stageApply)
	if err := s.save(statePath); err != nil {
		return "", err
	}
	// 診断は apply が書いた区間の stream だけから読む。
	before, err := readInRoot(s.Out)
	if err != nil {
		return "", xerrors.Wrap(err, "全文")
	}
	s.ApplyFrom = len(before)
	code, err := ciRunApply(s, d, limit)
	if err != nil {
		return "", err
	}
	s.ApplyEnded = unixNow(d)
	if err := keepApplied(&s, statePath, code, retry); err != nil {
		return "", err
	}
	if _, err := fmt.Fprintf(stdout, "apply の終了コード: %d\n", code); err != nil {
		return "", err
	}
	out, err := applyDiagnose(&s, stdout, before, code, retry)
	if err != nil {
		return "", err
	}
	s.Stage = ""
	if kind := failureKind(stageApply, code, out); kind != "applied" {
		return "", applyFailed(&s, statePath, code, kind, retry)
	}
	s.Applied = true
	s.done(stageApply)
	if retry {
		s.Retry = retryDone
		s.Diag = append(s.Diag, retryRecordPrefix+"2回目の apply が終わりました（初回の apply の失敗から回復）")
	}

	return "✅ apply が終わりました", s.save(statePath)
}

// applyGate は、ci-apply が apply を始める前の判定です。apply しないときは、その理由の文 skip か誤りを返す。やり直しの
// apply（retry）なら、job の残りから決めた打ち切りを返し、そうでなければ limit をそのまま返す。
func applyGate(s *ciState, d deps, statePath string, limit time.Duration, retry bool) (time.Duration, string, error) {
	if s.Mode != ciModeApply {
		return limit, "", xerrors.Wrap(errUsage, "plan の入口は apply しません")
	}
	if retry && s.Retry != retryArmed {
		return limit, "やり直しの対象ではないので apply しません", nil
	}
	// やり直しの間の state に、部分集合の検査を通らない apply を当てない。
	if !retry && s.retryInProgress() {
		return limit, "", s.refuseRetry(statePath, "やり直しの state に、やり直しでない apply を当てません", nil)
	}
	// 立ち上げを閉じる順序の段を要る入口は、その判定を通った plan だけを当てる（ADR-0604 決定6）。
	if s.Stage != "" || !slices.Contains(s.Done, stagePolicy) || (s.Close && !slices.Contains(s.Done, stageClose)) {
		return limit, "前の段が終わっていないので apply しません", nil
	}
	if !retry {
		return limit, "", nil
	}
	limit, reason := retryApplyGate(*s, d.now, limit)
	if reason != "" {
		return limit, "", s.refuseRetry(statePath, reason, nil)
	}

	return limit, "", nil
}

// keepApplied は、apply の終了コード code が 0 なら、失敗の種類を applied にした state を statePath に先に残します。
// 0 の後に記録や出力で落ちても、適用は終わっている（revert しない）。
func keepApplied(s *ciState, statePath string, code int, retry bool) error {
	if code != 0 {
		return nil
	}
	s.Applied = true
	s.Stage = ""
	s.fail("applied")
	if retry {
		s.Retry = retryDone
	}

	return s.save(statePath)
}

// applyDiagnose は、全文のうち apply が書いた区間（before の後）から診断を組み、s.Diag に置いて stdout に書き、全文を
// 返します。やり直しの apply（retry）の診断は、初回と2回目の plan の記録の後に足す（job summary に両方を残す）。
func applyDiagnose(s *ciState, stdout io.Writer, before []byte, code int, retry bool) ([]byte, error) {
	out, err := readInRoot(s.Out)
	if err != nil || len(out) < len(before) {
		return nil, xerrors.Wrap(errCIState, "全文")
	}
	stream := readStream(out[len(before):])
	diag := diagReport(stream, code)
	if env, _, ok := cientry.SplitEnvRoot(s.Root); ok {
		diag = append(diag, bpaRecovery(stream, env)...)
	}
	if retry {
		s.Diag = append(s.Diag, diag...)
	} else {
		s.Diag = diag
	}

	return out, writeLines(stdout, diag)
}

// applyFailed は、失敗の種類 kind で落ちた apply の state を statePath に残し、apply の失敗を返します。打ち切り（code が
// applyTimedOut）は errApplyTimeout、ほかは errApplyFailed。
func applyFailed(s *ciState, statePath string, code int, kind string, retry bool) error {
	// やり直しの apply は初回の apply の後なので、lock で落ちても初回の apply の失敗として残す（打ち切りはそのまま）。
	if retry && kind != "timeout" {
		kind = stageApply
	}
	s.fail(kind)
	s.Established = true
	if retry {
		s.Retry = retryFailed
		s.Diag = append(s.Diag, retryRecordPrefix+"2回目の apply も失敗しました")
	}
	if serr := s.save(statePath); serr != nil {
		return serr
	}
	if code == applyTimedOut {
		return errApplyTimeout
	}

	return xerrors.Wrapf(errApplyFailed, "終了コード %d", code)
}

// waitCode は、Start した道具の Wait の結果を終了コードに分けます。シグナルで終わった・待てなかったときは
// toolrun.ErrTool です（toolrun.Exec と同じ分類）。
func waitCode(err error) (int, error) {
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0, nil
	case errors.As(err, &exit) && exit.ExitCode() >= 0:
		return exit.ExitCode(), nil
	default:
		return 0, xerrors.Wrapf(toolrun.ErrTool, "%v", err)
	}
}

func ciRunApply(s ciState, d deps, limit time.Duration) (int, error) {
	f, err := appendOut(s)
	if err != nil {
		return 0, err
	}
	defer func() { _ = f.Close() }()
	cmd := d.tool(context.Background(), s.Dir, localEnv(d.environ, s.Profile, "TF_CLI_ARGS_apply=-input=false -no-color -json "+s.TFPlan), stepCIApply)
	cmd.Stdout, cmd.Stderr = f, f
	if err := cmd.Start(); err != nil {
		return 0, xerrors.Wrapf(toolrun.ErrTool, "apply: %v", err)
	}
	interrupted, waitErr := waitWithLimit(cmd.Wait, limit, func() error { return cmd.Process.Signal(os.Interrupt) })

	return applyCode(interrupted, waitErr)
}

// waitWithLimit は、wait で道具の終わりを待ち、limit を過ぎたら interrupt で割り込みます。割り込みを届けたか（interrupt が
// nil を返したか）と、wait の結果を返す。timer がまだ走っていなければ止めて、届けていないと読む。走り出していれば、その
// interrupt の結果を受け取ってから返す。割り込みで終わった wait が、届けた結果を返す前に戻っても取りこぼさない。wait が
// 戻った後に走り出した timer は、終わったプロセスへの送信に失敗するので、届けたと読まない。
func waitWithLimit(wait func() error, limit time.Duration, interrupt func() error) (bool, error) {
	fired := make(chan bool, 1)
	timer := time.AfterFunc(limit, func() { fired <- interrupt() == nil })
	waitErr := wait()
	if timer.Stop() {
		return false, waitErr
	}

	return <-fired, waitErr
}

// applyCode は、apply の Wait の結果を終了コードにします。打ち切りの割り込みを届けたうえで 0 以外で終わったとき
// （割り込みで終われば終了コードは -1）だけ applyTimedOut を返す。Wait が戻ってから timer を止めるまでに発火しても、
// 0 で終わった apply を timeout（revert の対象）に読み替えない。終わり方を読めない Wait の失敗は道具の失敗とする。
func applyCode(interrupted bool, waitErr error) (int, error) {
	if exit := (*exec.ExitError)(nil); interrupted && errors.As(waitErr, &exit) {
		return applyTimedOut, nil
	}
	code, err := waitCode(waitErr)
	if err != nil {
		return 0, xerrors.Wrapf(err, "apply")
	}

	return code, nil
}

// ciUploadStep は ci-upload です。prepare が終わっていれば、前の段の成否に関わらず全文を置きます。S3 は SHA-256 を
// 突き合わせ、違えば書き込みを拒む。apply が終わった後に置けなければ、失敗の種類は upload である。
func ciUploadStep(args []string, d deps, stdout io.Writer) (string, error) {
	statePath, err := ciStepArgs("ci-upload", args, d, nil)
	if err != nil {
		return "", err
	}
	s, err := loadCIState(statePath)
	if err != nil {
		return "", err
	}
	if err := ciRunUpload(&s, d, stdout); err != nil {
		s.fail(stageUpload)
		// 先の段の失敗が残っていれば、その判定を上書きしない。
		if s.Stage == stageUpload {
			s.Established = isVerdict(err)
		}
		if serr := s.save(statePath); serr != nil {
			return "", errors.Join(err, serr)
		}

		return "", err
	}
	s.done(stageUpload)

	return "全文の版 ID: " + s.Version, s.save(statePath)
}

func ciRunUpload(s *ciState, d deps, stdout io.Writer) error {
	sha, err := fileSHA256(s.Out, os.ReadFile)
	if err != nil {
		return xerrors.Wrap(errCIUpload, err.Error())
	}
	s.SHA = sha
	if _, err := fmt.Fprintf(stdout, "全文: key=%s sha256=%s\n", s.Key, sha); err != nil {
		return err
	}
	work, cleanup, err := workdir.Temp("", "tf-local-upload-")
	if err != nil {
		return xerrors.Wrap(errCIUpload, err.Error())
	}
	defer cleanup()
	if err := copyFile(s.Out, filepath.Join(work, "body.txt")); err != nil {
		return xerrors.Wrap(errCIUpload, err.Error())
	}
	input, err := json.Marshal(map[string]string{"Bucket": s.OutBucket, "Key": s.Key, "ChecksumSHA256": sha, "ExpectedBucketOwner": s.Account})
	if err != nil {
		return xerrors.Wrap(errCIUpload, err.Error())
	}
	if err := writeInRoot(filepath.Join(work, inputFile), input); err != nil {
		return xerrors.Wrap(errCIUpload, err.Error())
	}
	out, err := ciRunTool(d.tool, work, localEnv(d.environ, s.Profile, "AWS_REGION="+s.Region), stepCIPutObject, d.stderr)
	if err != nil {
		return xerrors.Wrap(errCIUpload, err.Error())
	}
	var resp struct {
		VersionID string `json:"VersionId"`
	}
	if err := json.Unmarshal(out, &resp); err != nil || resp.VersionID == "" {
		return xerrors.Wrap(errCIUpload, "応答に版 ID がありません")
	}
	s.Version = resp.VersionID

	return nil
}

// ciRequired は、入口ごとに終わっていなければならない段です。権限の段を要る入口（Permissions）と立ち上げを閉じる順序の
// 段を要る入口（Close）は、その段も要る。
func ciRequired(s ciState) []string {
	steps := []string{stagePrepare, stageInit, stagePlan, stagePolicy}
	if s.Promotion {
		steps = append(steps, stageLivePermissions)
	}
	if s.Permissions {
		steps = append(steps, stagePermissions)
	}
	if s.Close {
		steps = append(steps, stageClose)
	}
	// 明示的な0のほかは、段が要るものとして扱う（ci-bootstrap-close-vpc は数の無い state と負の数を拒む）。
	if s.Mode == ciModePlan && s.Close && (s.CloseTargets == nil || *s.CloseTargets != 0) {
		steps = append(steps, stageCloseVPC)
	}
	if s.Mode == ciModeApply {
		steps = append(steps, stageApply)
	}
	if s.Mode == ciModeApply && s.AppliedCheck {
		steps = append(steps, stageAppliedPermissions)
	}

	return append(steps, stageUpload)
}

// ciFinishStep は ci-finish です。失敗した段があれば、診断の節を job summary に書き、apply の入口は failure にその種類を
// 書いて落ちる。すべての段が終わっていれば job summary を書き、apply の入口は outputs の plan に要約を書く。それらを
// 書けなければ、apply の入口の失敗の種類は applied である。全文・plan の JSON・plan のファイルは消す。
func ciFinishStep(args []string, d deps) (string, error) {
	statePath, err := ciStepArgs("ci-finish", args, d, nil)
	if err != nil {
		return "", err
	}
	s, err := loadCIState(statePath)
	if err != nil {
		return "", err
	}
	defer s.remove()
	if s.Mode == ciModeDrift {
		return ciFinishDrift(s, d)
	}
	settleRetry(&s)
	for _, step := range ciRequired(s) {
		if !slices.Contains(s.Done, step) {
			s.fail(step)
		}
	}
	if s.Stage != "" {
		return "", ciFinishFailure(s, d)
	}
	if err := ciFinishSummary(s, d); err != nil {
		return "", err
	}

	return "✅ " + s.Root + " の " + s.Mode + " が終わりました", nil
}

// settleRetry は、やり直しを開いたまま適用に届かずに終わった s を、後の段の失敗（全文の upload を含む）に関わらず、
// 初回の apply の失敗にします。初回に適用された変更が実環境に残るので、revert の判定はそれを読む。
func settleRetry(s *ciState) {
	if !s.retryInProgress() || s.Applied {
		return
	}
	if s.Stage != "" && s.Stage != stageApply {
		s.Diag = append(s.Diag, retryRecordPrefix+"やり直しの途中で "+s.Stage+" の段が落ちました")
	}
	s.Stage = stageApply
	s.Established = true
}

// ciFinishFailure は、段 s.Stage で落ちた plan と apply の入口の失敗を返します。apply の入口は failure にその種類を書き、
// 失敗の経路でも job summary に診断を書く。job summary に書けなくても、失敗の種類と終了コードは変えない。
func ciFinishFailure(s ciState, d deps) error {
	err := errCIUnfinish
	if slices.Contains(s.Done, stageUpload) {
		err = errCIFailed
	}
	// 判定に届いていなければ、判定の sentinel を連鎖に残さない（残すと終了コードが 1 になる）。
	if !s.Established {
		err = xerrors.Wrapf(errCINotEstablished, "%v", err)
	}
	if s.Mode == ciModeApply {
		if werr := writeFailure(d.environ, failureOutput(s.Stage)); werr != nil {
			return errors.Join(err, werr)
		}
	}
	failed := fmt.Sprintf("### %s\n\n失敗の段: %s\n\n%s", s.Root, s.Stage, diagSection(s.Diag))
	if s.Key != "" && slices.Contains(s.Done, stageUpload) {
		failed += fmt.Sprintf("- key: `%s`\n- sha256: `%s`\n- 版 ID: `%s`\n", s.Key, s.SHA, s.Version)
	}
	if werr := appendGitHub(envValue(d.environ, "GITHUB_STEP_SUMMARY"), failed); werr != nil {
		_, _ = fmt.Fprintln(d.stderr, "⚠️ job summary に書けません")
	}

	return xerrors.Wrapf(err, "失敗の段: %s", s.Stage)
}

// ciFinishSummary は、すべての段が終わった s の job summary を書き、apply の入口は outputs の plan に要約を書きます。
// apply の入口でそれらを書けなければ、失敗の種類を applied にする。
func ciFinishSummary(s ciState, d deps) error {
	done := ""
	if s.Mode == ciModeApply {
		done = "apply が終わりました\n\n"
	}
	list := ""
	if len(s.Changes) > 0 {
		list = "<pre>\n" + html.EscapeString(strings.Join(s.Changes, "\n")) + "\n</pre>\n\n"
	}
	summary := fmt.Sprintf("### %s\n\n%s\n\n%s%s%s- key: `%s`\n- sha256: `%s`\n- 版 ID: `%s`\n", s.Root, s.Summary, list, diagSection(s.Diag), done, s.Key, s.SHA, s.Version)
	err := appendGitHub(envValue(d.environ, "GITHUB_STEP_SUMMARY"), summary)
	if s.Mode != ciModeApply {
		return err
	}
	err = errors.Join(err, appendGitHub(envValue(d.environ, "GITHUB_OUTPUT"), "plan="+s.Summary+"\n"))
	if err != nil {
		if werr := writeFailure(d.environ, "applied"); werr != nil {
			err = errors.Join(err, werr)
		}
	}

	return err
}
