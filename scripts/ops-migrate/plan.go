package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"time"

	"terraform-aws-boilerplate/scripts/lib/publicdiag"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// manifestTTL は、plan の作成から manifest の失効までの長さです。
const manifestTTL = 24 * time.Hour

var (
	repositoryPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	commitPattern     = regexp.MustCompile(`^[0-9a-f]{40}$`)
	regionFlagPattern = regexp.MustCompile(`^[a-z]{2}(?:-gov)?-[a-z]+-[0-9]$`)
	bucketPattern     = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
	// versionIDPattern は、公開の出力と起動の入力へ渡す S3 の版 ID の形です。
	versionIDPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,1000}$`)
)

// commonFlags は、plan・apply・verify が共に受ける値です。
type commonFlags struct {
	Env         string
	ExecutionID string
	Control     string
	Bucket      string
	Region      string
	RoleARN     string
}

// planFlags は、plan の起動の値です。ApplyRoleARN は、apply を実行する role（manifest の期待する role）です。
type planFlags struct {
	commonFlags
	Migration    string
	ApplyRoleARN string
	Repository   string
	Commit       string
}

// validate は、共通の値の形を確かめます。
func (f commonFlags) validate() error {
	switch {
	case !recordEnvPattern.MatchString(f.Env):
		return xerrors.Wrapf(errUsage, "-env %q の形が誤っています", f.Env)
	case !executionPattern.MatchString(f.ExecutionID) || !sessionNamePattern.MatchString(f.ExecutionID):
		return xerrors.Wrapf(errUsage, "-execution-id %q の形が誤っています", f.ExecutionID)
	case f.Control == "":
		return xerrors.Wrap(errUsage, "-control がありません")
	case !bucketPattern.MatchString(f.Bucket):
		return xerrors.Wrapf(errUsage, "-ledger-bucket %q の形が誤っています", f.Bucket)
	case !regionFlagPattern.MatchString(f.Region):
		return xerrors.Wrapf(errUsage, "-region %q の形が誤っています", f.Region)
	case !roleARNPattern.MatchString(f.RoleARN):
		return xerrors.Wrapf(errUsage, "-role-arn %q の形が誤っています", f.RoleARN)
	}

	return nil
}

// loadedControl は、読んで検査した制御ファイルです。
type loadedControl struct {
	rules  []compiledRule
	digest string
}

// loadControl は、制御ファイルを読み、静的な検査（ADR-0606 決定9-11）を掛け、照合に使える形と digest を返します。
// 検査が落ちれば errViolation です。
func loadControl(workdir, path string, now time.Time) (loadedControl, error) {
	file := path
	if !filepath.IsAbs(file) {
		file = filepath.Join(workdir, file)
	}
	src, err := readFile(file)
	if err != nil {
		return loadedControl{}, xerrors.Wrapf(err, "%s", path)
	}
	c, err := decodeControl(src)
	if err != nil {
		return loadedControl{}, xerrors.Wrapf(err, "%s", path)
	}
	findings, _, err := checkControl(c, now)
	if err != nil {
		return loadedControl{}, xerrors.Wrapf(err, "%s", path)
	}
	if len(findings) > 0 {
		return loadedControl{}, xerrors.Wrapf(errViolation, "%s: %d 件（ops-migrate check で確かめる）", path, len(findings))
	}
	rules := make([]compiledRule, 0, len(c.Rules))
	for _, r := range c.Rules {
		cr, err := compileRule(r)
		if err != nil {
			return loadedControl{}, err
		}
		rules = append(rules, cr)
	}
	sum := sha256.Sum256(src)

	return loadedControl{rules: rules, digest: hex.EncodeToString(sum[:])}, nil
}

// planLines は、移行のファイルの行から manifest の行を組みます（plan の planner）。各行の書き込みは phase: apply の
// ルールに allow か approve で当たり、前提の読み取りは phase: plan と phase: apply の両方で allow に当たらなければ
// errDenied です（plan が読み、apply が書き込みの直前に読み直す）。前提の期待は観測で埋める。
func planLines(ctx context.Context, svc services, rules []compiledRule, mig migration, env string, now time.Time) ([]manifestLine, error) {
	lines := make([]manifestLine, 0, len(mig.Lines))
	for i, argv := range mig.Lines {
		n := i + 1
		op, err := parseLine(argv)
		if err != nil {
			return nil, xerrors.Wrapf(err, "行 %d", n)
		}
		d := decide(rules, argv, phaseApply, env, now)
		if d.Action != actionAllow && d.Action != actionApprove {
			return nil, xerrors.Wrapf(errDenied, "行 %d: apply の段で許されません（%s）", n, d.Cause)
		}
		g, ok := guards[[2]string{op.Service, op.Operation}]
		if !ok {
			return nil, xerrors.Wrapf(errUnknownOp, "行 %d: 前提を組めない操作です", n)
		}
		read := g.read(op.Args)
		readArgv, err := generateArgv(read)
		if err != nil {
			return nil, xerrors.Wrapf(err, "行 %d の前提", n)
		}
		for _, phase := range []string{phasePlan, phaseApply} {
			if rd := decide(rules, readArgv, phase, env, now); rd.Action != actionAllow {
				return nil, xerrors.Wrapf(errDenied, "行 %d の前提の読み取り: phase: %s で許されません（%s）", n, phase, rd.Cause)
			}
		}
		observed, err := observe(ctx, svc, read)
		if err != nil {
			return nil, xerrors.Wrapf(err, "行 %d の前提の読み取り", n)
		}
		if !g.ready(observed) {
			return nil, xerrors.Wrapf(errPrecondition, "行 %d: 対象が書き込める状態ではありません（%s）", n, observed)
		}

		lines = append(lines, manifestLine{
			N: n, Op: op, Argv: argv,
			Preconditions: []precondition{{Op: read, Argv: readArgv, Expect: observed}},
			Action:        d.Action, Rule: d.Rule, Counts: d.Counts,
			Resume: opCatalog[[2]string{op.Service, op.Operation}].resume, PublicSummary: lineSummary(op),
		})
	}

	return lines, nil
}

// runPlan は、読み取りだけを行い、manifest を証跡の Bucket に `If-None-Match: *` で置き、版 ID で読み直して、digest と
// 版 ID を出します（ADR-0606 決定3-5・12・16）。
func runPlan(ctx context.Context, f planFlags, workdir string, out io.Writer, d deps) error {
	switch {
	case f.Migration == "":
		return xerrors.Wrap(errUsage, "-migration がありません")
	case !roleARNPattern.MatchString(f.ApplyRoleARN):
		return xerrors.Wrapf(errUsage, "-apply-role-arn %q の形が誤っています", f.ApplyRoleARN)
	case !repositoryPattern.MatchString(f.Repository):
		return xerrors.Wrapf(errUsage, "-repository %q の形が誤っています", f.Repository)
	case !commitPattern.MatchString(f.Commit):
		return xerrors.Wrapf(errUsage, "-commit %q は40桁の16進ではありません", f.Commit)
	}

	now := d.now()
	ctl, err := loadControl(workdir, f.Control, now)
	if err != nil {
		return err
	}
	migFile := f.Migration
	if !filepath.IsAbs(migFile) {
		migFile = filepath.Join(workdir, migFile)
	}
	src, err := readFile(migFile)
	if err != nil {
		return xerrors.Wrapf(err, "%s", f.Migration)
	}
	mig, err := decodeMigration(src)
	if err != nil {
		return xerrors.Wrapf(err, "%s", f.Migration)
	}
	mechanism, err := d.selfDigest()
	if err != nil {
		return xerrors.Wrapf(errRead, "機構の binary の digest を取れません: %v", err)
	}

	s, err := assumeRole(ctx, d, f.Region, f.RoleARN, f.ExecutionID)
	if err != nil {
		return err
	}
	svc := d.services(f.Region, s)
	lines, err := planLines(ctx, svc, ctl.rules, mig, f.Env, now)
	if err != nil {
		return err
	}
	blob := sha256.Sum256(src)
	m := manifest{
		Format: manifestFormat, ExecutionID: f.ExecutionID, Repository: f.Repository, Commit: f.Commit,
		MigrationPath: f.Migration, MigrationBlob: "sha256:" + hex.EncodeToString(blob[:]),
		Env: f.Env, Account: s.Account, Partition: s.Partition, Region: f.Region, ExpectedRole: f.ApplyRoleARN,
		MechanismDigest: mechanism, ControlPath: f.Control, ControlDigest: ctl.digest,
		Created: now.UTC().Format(time.RFC3339), Expires: now.Add(manifestTTL).UTC().Format(time.RFC3339),
		PlanSession: planSessionRecord{
			SessionARN: s.ARN, AccessKeyID: s.AccessKeyID,
			Started: s.Started.UTC().Format(time.RFC3339Nano), CredentialExpiry: s.Expires.UTC().Format(time.RFC3339Nano),
		},
		Lines: lines,
	}
	body, err := encodeManifest(m)
	if err != nil {
		return err
	}
	key, err := recordKey(recordManifest, f.Env, f.ExecutionID, 0, 0)
	if err != nil {
		return err
	}
	version, err := ledger{api: svc.ledger, bucket: f.Bucket}.put(ctx, key, body)
	if err != nil {
		return err
	}
	if !versionIDPattern.MatchString(version) {
		return xerrors.Wrap(errRecord, "版 ID の形が公開の出力の形に合いません")
	}

	printSummaries(out, lines)
	fmt.Fprintf(out, "manifest_digest=%s\n", digestOf(body))
	fmt.Fprintf(out, "manifest_version_id=%s\n", version)

	return nil
}

// printSummaries は、各行の公開してよい要約を出し、publicdiag の文法に合わない要約は伏せて数だけを出します。
func printSummaries(out io.Writer, lines []manifestLine) {
	masked := 0
	for _, l := range lines {
		if !publicdiag.Valid(l.PublicSummary) {
			masked++

			continue
		}
		fmt.Fprintln(out, l.PublicSummary)
	}
	if masked > 0 {
		fmt.Fprintf(out, "伏せた要約: %d\n", masked)
	}
}
